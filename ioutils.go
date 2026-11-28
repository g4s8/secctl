package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
)

type TmpFile struct {
	path string
}

func NewTmpFile(suffix string) (*TmpFile, error) {
	name := fmt.Sprintf("k8s-secret-editor-%s", suffix)
	p := path.Join(os.TempDir(), name)
	f, err := os.Create(p)
	if err != nil {
		return nil, fmt.Errorf("error creating temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return nil, fmt.Errorf("error closing temp file: %w", err)
	}
	// Set restrictive permissions to protect sensitive secret data
	if err := os.Chmod(p, 0o600); err != nil {
		_ = os.Remove(p)
		return nil, fmt.Errorf("error setting file permissions: %w", err)
	}

	return &TmpFile{path: p}, nil
}

func (t *TmpFile) Write(data []byte) error {
	f, err := os.OpenFile(t.path, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("error opening temp file for writing: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("error writing to temp file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("error syncing temp file: %w", err)
	}
	return nil
}

func (t *TmpFile) Read() ([]byte, error) {
	f, err := os.Open(t.path)
	if err != nil {
		return nil, fmt.Errorf("error opening temp file for reading: %w", err)
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("error reading from temp file: %w", err)
	}
	return data, nil
}

func (t *TmpFile) OpenEditor(editor interface{ Open(filePath string) error }) error {
	if err := editor.Open(t.path); err != nil {
		return fmt.Errorf("error opening editor: %w", err)
	}
	return nil
}

func (t *TmpFile) Close() error {
	var errs []error
	if err := t.shred(3); err != nil {
		errs = append(errs, fmt.Errorf("shred temp file %s: %w", t.path, err))
	}
	if err := os.Remove(t.path); err != nil {
		errs = append(errs, fmt.Errorf("error removing temp file %s: %w", t.path, err))
	}
	return errors.Join(errs...)
}

func (t *TmpFile) shred(iterations int) (err error) {
	f, err := os.OpenFile(t.path, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("open temp file: %w", err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close temp file: %w", closeErr))
		}
	}()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat temp file: %w", err)
	}
	return overwriteFile(f, info.Size(), iterations)
}

func overwriteFile(f interface {
	io.WriteSeeker
	Sync() error
}, size int64, iterations int,
) error {
	for range iterations {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("seek temp file: %w", err)
		}
		if _, err := io.CopyN(f, rand.Reader, size); err != nil {
			return fmt.Errorf("overwrite temp file: %w", err)
		}
		if err := f.Sync(); err != nil {
			return fmt.Errorf("sync temp file data: %w", err)
		}
	}
	return nil
}
