package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

var ctx = context.Background()

func openTest(t *testing.T, pageSize uint32) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"), Options{PageSize: pageSize, NoSync: true})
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
