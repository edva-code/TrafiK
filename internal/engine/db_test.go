package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/edva-code/TrafiK/internal/wal"
)

var ctx = context.Background()

// openReady opens the database and recovers it, ready to use.
func openReady(path string, o Options) (*DB, error) {
	db, err := Open(path, o)
	if err != nil {
		return nil, err
	}
	if err := db.Recover(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func openTest(t *testing.T, pageSize uint32) *DB {
	t.Helper()
	db, err := openReady(filepath.Join(t.TempDir(), "test.db"), Options{PageSize: pageSize, NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Step 19: a panic inside a write must still release the lock, or every
// later request would hang.
func TestPanicReleasesLock(t *testing.T) {
	db := openTest(t, 0)

	func() {
		defer func() { recover() }()
		db.Update(ctx, func(tx *Tx) error { panic("boom") })
	}()
	func() {
		defer func() { recover() }()
		db.View(ctx, func(v *View) error { panic("boom") })
	}()

	done := make(chan struct{})
	go func() {
		db.Update(ctx, func(tx *Tx) error { return nil })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Update hangs: the lock was not released after a panic")
	}
}

func TestCancelledContextRunsNothing(t *testing.T) {
	db := openTest(t, 0)
	c, cancel := context.WithCancel(ctx)
	cancel()
	ran := false
	if err := db.Update(c, func(tx *Tx) error { ran = true; return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	if ran {
		t.Fatal("fn ran with a cancelled context")
	}
}

// Step 25: if the log can't be flushed, the process stops with exit code 1.
// The test runs itself again as a child process, because the child exits.
func TestSyncErrorExits(t *testing.T) {
	if dir := os.Getenv("TRAFIK_CHILD_DIR"); dir != "" {
		syncErrorChild(dir)
		return
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSyncErrorExits$")
	cmd.Env = append(os.Environ(), "TRAFIK_CHILD_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 1 {
		t.Fatalf("child: %v, want exit code 1\n%s", err, out)
	}

	// The three writes that were confirmed are all there after a restart.
	db, err := openReady(filepath.Join(dir, "test.db"), Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, want := range []string{"a", "b", "c"} {
		checkEntry(t, db, i, want)
	}
}

// syncErrorChild makes three writes, then one whose flush fails.
func syncErrorChild(dir string) {
	hooks := &wal.Hooks{}
	db, err := openReady(filepath.Join(dir, "test.db"), Options{Hooks: hooks})
	if err != nil {
		panic(err)
	}
	for i := range 4 {
		hooks.FailNextSync = i == 3
		db.Update(ctx, func(tx *Tx) error {
			p, _ := scratchPage(tx)
			_, err := p.Insert([]byte{byte('a' + i)})
			return err
		})
	}
	os.Exit(0) // not reached if the last write stopped the process
}
