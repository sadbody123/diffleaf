package dataset

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPublishDirectoryWaitsForWindowsFileHandle(t *testing.T) {
	root := t.TempDir()
	stage, output := filepath.Join(root, "stage"), filepath.Join(root, "published")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "evidence.txt"), []byte("original source"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := syscall.UTF16PtrFromString(filepath.Join(stage, "evidence.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// Model a scanner's file handle without delete sharing while it reads a
	// newly written member. Windows then refuses to rename its parent directory.
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stage, output); err == nil {
		syscall.CloseHandle(handle)
		t.Fatal("test fixture did not prevent an immediate directory rename")
	}
	closed := make(chan error, 1)
	go func() {
		time.Sleep(75 * time.Millisecond)
		closed <- syscall.CloseHandle(handle)
	}()
	if err := publishDirectory(stage, output); err != nil {
		t.Fatal(err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(output, "evidence.txt"))
	if err != nil || string(raw) != "original source" {
		t.Fatal("publication changed source bytes", err)
	}
}

func TestPublishDirectoryPreservesExistingEmptyOutput(t *testing.T) {
	root := t.TempDir()
	stage, output := filepath.Join(root, "stage"), filepath.Join(root, "published")
	for _, path := range []string{stage, output} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := publishDirectory(stage, output); err == nil {
		t.Fatal("existing empty package directory was replaced")
	}
	if _, err := os.Stat(stage); err != nil {
		t.Fatal("failed publication consumed the staged evidence", err)
	}
}
