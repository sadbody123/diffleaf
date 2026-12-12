package dataset

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
)

// Windows scanners can briefly hold newly written files without delete
// sharing. Retry only those access/sharing errors, and only while the output
// remains absent. Never remove or replace an existing evidence package.
func publishDirectory(stage, output string) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
			return errors.New("output already exists or cannot be inspected; choose a new directory")
		}
		err := os.Rename(stage, output)
		if err == nil || !transientPublishError(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func transientPublishError(err error) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	var code syscall.Errno
	if !errors.As(err, &code) {
		return false
	}
	// ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION, ERROR_LOCK_VIOLATION.
	return code == 5 || code == 32 || code == 33
}
