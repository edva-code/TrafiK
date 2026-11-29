package engine

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/storage"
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

// checkEntry checks that entry i of the scratch page holds want.
func checkEntry(t *testing.T, db *DB, i int, want string) {
	t.Helper()
	db.View(ctx, func(v *View) error {
		p, err := v.Get(2)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := p.Entry(i); string(b) != want {
			t.Errorf("entry %d of page 2 is %q, want %q", i, b, want)
		}
		return nil
	})
}

// crash closes the files without the clean shutdown, as if the program
// had been killed.
func crash(db *DB) {
	db.log.Close()
	db.pager.Close()
	db.pager = nil
}

// Writes that only reached the log come back after a crash, including a
// page that was only added in the log.
func TestRecoverAfterCrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	insert(t, db, []byte("one"))
	insert(t, db, []byte("two"))
	db.Update(ctx, func(tx *Tx) error {
		_, err := tx.Alloc(storage.TypeBucket)
		return err
	})
	crash(db)

	// The recovery log line has the counts (T-WAL-08).
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	db, err = openReady(path, Options{NoSync: true})
	slog.SetDefault(old)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if !strings.Contains(logged.String(), "replayed=3 skipped=0 discarded=0") {
		t.Errorf("log line: %s", logged.String())
	}
	checkEntry(t, db, 0, "one")
	checkEntry(t, db, 1, "two")
	if h := db.pager.Header(); h.PageCount != 4 || h.LastCheckpoint != 8 || db.nextLSN != 9 {
		t.Errorf("after recovery: pageCount %d, lastCheckpoint %d, next LSN %d", h.PageCount, h.LastCheckpoint, db.nextLSN)
	}
}

// T-WAL-04: recovering twice gives the same file as recovering once.
func TestRecoverTwiceSameAsOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	db, _ := openReady(path, Options{NoSync: true})
	insert(t, db, []byte("one"))
	insert(t, db, []byte("two"))
	crash(db)

	// Make a copy of the crashed database.
	copyPath := filepath.Join(dir, "copy.db")
	for _, ext := range []string{"", ".wal"} {
		b, _ := os.ReadFile(path + ext)
		os.WriteFile(copyPath+ext, b, 0o644)
	}

	// Once: a normal recovery.
	db, _ = openReady(path, Options{NoSync: true})
	db.Close()

	// Twice: replay, crash before finishing, then a normal recovery.
	db, _ = Open(copyPath, Options{NoSync: true})
	if err := db.replay(); err != nil {
		t.Fatal(err)
	}
	db.pager.Close()
	db, _ = openReady(copyPath, Options{NoSync: true})
	db.Close()

	once, _ := os.ReadFile(path)
	twice, _ := os.ReadFile(copyPath)
	if !bytes.Equal(once, twice) {
		t.Error("recovering twice gave a different file")
	}
}

// T-WAL-09: a missing or cut-short log after a crash is just an empty log.
func TestRecoverWithoutLog(t *testing.T) {
	for _, log := range []string{"", "PSPW"} {
		path := filepath.Join(t.TempDir(), "test.db")
		db, _ := openReady(path, Options{NoSync: true})
		crash(db)
		os.Remove(path + ".wal")
		if log != "" {
			os.WriteFile(path+".wal", []byte(log), 0o644)
		}

		db, err := openReady(path, Options{NoSync: true})
		if err != nil {
			t.Fatalf("log %q: %v", log, err)
		}
		insert(t, db, []byte("works"))
		db.Close()
	}
}
