package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// Nothing works between Open and Recover.
func TestNotReadyBeforeRecover(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"), Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Ready() {
		t.Error("ready before Recover")
	}
	err = db.Update(ctx, func(tx *Tx) error { return nil })
	if e, ok := err.(*util.Error); !ok || e.Code != "RECOVERING" {
		t.Errorf("got %v, want RECOVERING", err)
	}
}

// Open, write, close, open again: the write is still there.
func TestReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	insert(t, db, []byte("still here"))
	db.Close()

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkEntry(t, db, 0, "still here")
}

// A log left next to a cleanly closed database is not replayed.
func TestStaleLogIgnoredAfterCleanClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, _ := openReady(path, Options{NoSync: true})
	db.Close()
	os.WriteFile(path+".wal", []byte("left over from somewhere"), 0o644)

	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.log.Size() != 12 {
		t.Errorf("the old log was kept: %d bytes", db.log.Size())
	}
}

// checkEntry checks that entry i of page 1 holds want.
func checkEntry(t *testing.T, db *DB, i int, want string) {
	t.Helper()
	db.View(ctx, func(v *View) error {
		p, err := v.Get(1)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := p.Entry(i); string(b) != want {
			t.Errorf("entry %d of page 1 is %q, want %q", i, b, want)
		}
		return nil
	})
}
