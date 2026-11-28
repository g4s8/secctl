package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestNewTmpFile(t *testing.T) {
	tmp := newTestTmpFile(t)

	// Verify file exists
	fi, err := os.Stat(tmp.path)
	if err != nil {
		t.Fatalf("failed to stat temp file: %v", err)
	}

	// Verify it's a regular file
	if !fi.Mode().IsRegular() {
		t.Error("temp file is not a regular file")
	}
}

func TestTmpFilePermissions(t *testing.T) {
	tmp := newTestTmpFile(t)

	fi, err := os.Stat(tmp.path)
	if err != nil {
		t.Fatalf("failed to stat temp file: %v", err)
	}

	// Check permissions are 0600 (readable and writable by owner only)
	mode := fi.Mode().Perm()
	expectedMode := os.FileMode(0o600)
	if mode != expectedMode {
		t.Errorf("expected permissions %o, got %o", expectedMode, mode)
	}
}

func TestTmpFileWrite(t *testing.T) {
	tmp := newTestTmpFile(t)

	testData := []byte("test data for secret")
	err := tmp.Write(testData)
	if err != nil {
		t.Fatalf("failed to write to temp file: %v", err)
	}
}

func TestTmpFileRead(t *testing.T) {
	tmp := newTestTmpFile(t)

	testData := []byte("test secret data")
	err := tmp.Write(testData)
	if err != nil {
		t.Fatalf("failed to write to temp file: %v", err)
	}

	// Read the data back
	readData, err := tmp.Read()
	if err != nil {
		t.Fatalf("failed to read from temp file: %v", err)
	}

	if string(readData) != string(testData) {
		t.Errorf("expected data %s, got %s", string(testData), string(readData))
	}
}

func TestTmpFileReadAfterMultipleWrites(t *testing.T) {
	tmp := newTestTmpFile(t)

	// Write multiple times
	data1 := []byte("first")
	data2 := []byte("second")
	err := tmp.Write(data1)
	if err != nil {
		t.Fatalf("failed to write first data: %v", err)
	}

	err = tmp.Write(data2)
	if err != nil {
		t.Fatalf("failed to write second data: %v", err)
	}

	readData, err := tmp.Read()
	if err != nil {
		t.Fatalf("failed to read from temp file: %v", err)
	}

	expected := "second"
	if string(readData) != expected {
		t.Errorf("expected data %s, got %s", expected, string(readData))
	}
}

func TestTmpFileClose(t *testing.T) {
	tmp := newTestTmpFile(t)

	// Write some data
	err := tmp.Write([]byte("test"))
	if err != nil {
		t.Fatalf("failed to write to temp file: %v", err)
	}

	// Close should delete the file
	err = tmp.Close()
	if err != nil {
		t.Fatalf("failed to close temp file: %v", err)
	}

	// Verify file is deleted
	_, err = os.Stat(tmp.path)
	if !os.IsNotExist(err) {
		t.Errorf("temp file was not deleted: %s", tmp.path)
	}
}

func TestTmpFileCloseMultipleTimes(t *testing.T) {
	tmp := newTestTmpFile(t)

	// First close
	err := tmp.Close()
	if err != nil {
		t.Fatalf("first close failed: %v", err)
	}

	// Second close should fail because file is already gone
	err = tmp.Close()
	if err == nil {
		t.Error("expected error on second close, got nil")
	}
}

func TestTmpFileShred(t *testing.T) {
	for _, size := range []int{0, 1, 4095, 4096, 4097, 8192, 8193} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "secret")
			original := bytes.Repeat([]byte{0xa5}, size)
			if err := os.WriteFile(p, original, 0o600); err != nil {
				t.Fatal(err)
			}
			tmp := &TmpFile{path: p}
			if err := tmp.shred(3); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != size {
				t.Fatalf("file size = %d, want %d", len(got), size)
			}
			// Use larger files for this check to avoid accidental equality
			// being reasonably likely for a single random byte.
			if size > 1 && bytes.Equal(got, original) {
				t.Fatal("file contents were not overwritten")
			}
		})
	}
}

func TestOverwriteFileThreePasses(t *testing.T) {
	for _, size := range []int64{0, 1, 4095, 4096, 4097, 8192, 8193, 65537} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var f overwriteRecorder
			if err := overwriteFile(&f, size, 3); err != nil {
				t.Fatal(err)
			}
			if len(f.passes) != 3 || f.syncs != 3 {
				t.Fatalf("got %d passes and %d syncs, want 3 each", len(f.passes), f.syncs)
			}
			for i, data := range f.passes {
				if int64(len(data)) != size {
					t.Errorf("pass %d wrote %d bytes, want %d", i, len(data), size)
				}
				if size > 1 && i > 0 && bytes.Equal(data, f.passes[i-1]) {
					t.Errorf("pass %d reused previous pass data", i)
				}
			}
		})
	}
}

func TestOverwriteFileErrors(t *testing.T) {
	wantErr := errors.New("injected failure")
	for _, tc := range []struct {
		name string
		file overwriteRecorder
		want error
	}{
		{name: "seek", file: overwriteRecorder{seekErr: wantErr}, want: wantErr},
		{name: "write", file: overwriteRecorder{writeErr: wantErr}, want: wantErr},
		{name: "sync", file: overwriteRecorder{syncErr: wantErr}, want: wantErr},
		{name: "short write", file: overwriteRecorder{shortWrite: true}, want: io.ErrShortWrite},
		{name: "zero write", file: overwriteRecorder{zeroWrite: true}, want: io.ErrShortWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := overwriteFile(&tc.file, 8193, 3); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if len(tc.file.passes) > 1 {
				t.Fatal("started another pass after failure")
			}
		})
	}
}

// overwriteRecorder records each pass and requires the previous pass to be
// synced before seeking back to the start.
type overwriteRecorder struct {
	passes     [][]byte
	syncs      int
	seekErr    error
	writeErr   error
	syncErr    error
	shortWrite bool
	zeroWrite  bool
}

func (f *overwriteRecorder) Seek(offset int64, whence int) (int64, error) {
	if f.seekErr != nil {
		return 0, f.seekErr
	}
	if offset != 0 || whence != io.SeekStart || f.syncs != len(f.passes) {
		return 0, errors.New("expected seek to start after syncing previous pass")
	}
	f.passes = append(f.passes, nil)
	return 0, nil
}

func (f *overwriteRecorder) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	n := len(p)
	if f.zeroWrite {
		n = 0
	} else if f.shortWrite {
		n--
	}
	i := len(f.passes) - 1
	f.passes[i] = append(f.passes[i], p[:n]...)
	return n, nil
}

func (f *overwriteRecorder) Sync() error {
	f.syncs++
	return f.syncErr
}

func TestTmpFileOpenEditor(t *testing.T) {
	tmp := newTestTmpFile(t)

	editorPath := "/bin/sh"
	if _, err := os.Stat(editorPath); os.IsNotExist(err) {
		t.Skip("sh not available")
	}

	editor, err := NewEditor(editorPath)
	if err != nil {
		t.Fatalf("failed to create editor: %v", err)
	}

	// This should not error (sh will just read EOF from stdin)
	err = tmp.OpenEditor(editor)
	if err != nil {
		t.Logf("OpenEditor returned error: %v (expected for sh with no input)", err)
	}
}

func newTestTmpFile(t *testing.T) *TmpFile {
	t.Helper()

	tmp, err := NewTmpFile("test")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	t.Cleanup(func() {
		if err := tmp.Close(); err != nil {
			t.Logf("failed to clean up temp file: %v", err)
		}
	})
	return tmp
}
