package util

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// openDB makes (or reopens) the test database file, failing the test on error.
func openDB(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestLockFileTwiceInOneProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")

	// A flock lock belongs to one opened file, not to the whole process, so
	// two separate opens in the same test act like two different programs.
	first := openDB(t, path)
	if err := LockFile(first, path); err != nil {
		t.Fatalf("first lock failed: %v", err)
	}

	second := openDB(t, path)
	defer second.Close()
	err := LockFile(second, path)
	want := "database " + path + " is already open in another process"
	if err == nil || err.Error() != want {
		t.Fatalf("second lock: got %v, want %q", err, want)
	}

	// Closing the first file lets go of the lock.
	first.Close()
	if err := LockFile(second, path); err != nil {
		t.Errorf("lock should be free after closing the first file, got: %v", err)
	}
}

func TestLockFileFromAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	f := openDB(t, path)
	defer f.Close()
	if err := LockFile(f, path); err != nil {
		t.Fatal(err)
	}

	// Start a second copy of this test binary that tries to lock the same file.
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockChild$")
	cmd.Env = append(os.Environ(), "FLOCK_CHILD_DB="+path)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "is already open in another process") {
		t.Errorf("the other process should have been refused, its output was:\n%s", out)
	}
}

// TestLockChild only does something when started by the test above.
func TestLockChild(t *testing.T) {
	path := os.Getenv("FLOCK_CHILD_DB")
	if path == "" {
		t.Skip("only runs as the child of TestLockFileFromAnotherProcess")
	}
	f := openDB(t, path)
	defer f.Close()
	if err := LockFile(f, path); err != nil {
		t.Fatal(err) // prints the message for the parent to read
	}
}
