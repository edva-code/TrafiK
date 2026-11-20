package util

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// LockFile makes sure only one program at a time uses a database file. It
// asks the operating system for an exclusive lock on the open file. If another
// program already holds it, we fail straight away with a clear message instead
// of waiting.
//
// The lock goes away by itself when the file is closed or the program dies,
// even in a crash, so a stale lock can never be left behind.
func LockFile(f *os.File, path string) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return fmt.Errorf("database %s is already open in another process", path)
	}
	if err != nil {
		return fmt.Errorf("lock %s: %w", path, err)
	}
	return nil
}
