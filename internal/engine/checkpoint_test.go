package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/wal"
)

// scratchPage returns page 2, where tests put their data, adding it the
// first time. (Page 1 is the catalog, so it can't hold test bytes.)
func scratchPage(tx *Tx) (*storage.Page, error) {
	if tx.hdr.PageCount == 2 {
		return tx.Alloc(storage.TypeBucket)
	}
	return tx.Writable(2)
}

// insert adds one small entry to the scratch page, in its own write.
func insert(t *testing.T, db *DB, b []byte) {
	t.Helper()
	err := db.Update(ctx, func(tx *Tx) error {
		p, err := scratchPage(tx)
		if err != nil {
			return err
		}
		_, err = p.Insert(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// T-WAL-07: once the log passes the limit, a checkpoint empties it, so the
// log and the dirty table never grow past the limit plus one write.
func TestCheckpointKeepsLogSmall(t *testing.T) {
	dir := t.TempDir()
	db, err := openReady(filepath.Join(dir, "test.db"), Options{NoSync: true, CheckpointBytes: 8 << 10})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	walPath := filepath.Join(dir, "test.db.wal")
	checkpoints := 0
	for i := range 50 {
		insert(t, db, []byte{byte(i)})
		info, _ := os.Stat(walPath)
		if info.Size() == wal.HeaderSize {
			checkpoints++
		}
		// One write is a page plus a commit: about 4 KiB.
		if info.Size() > 8<<10+5<<10 {
			t.Fatalf("log is %d bytes", info.Size())
		}
		if db.pager.DirtyCount() > 3 {
			t.Fatalf("%d pages waiting in memory", db.pager.DirtyCount())
		}
	}
	if checkpoints == 0 {
		t.Fatal("no checkpoint happened")
	}
	if h := db.pager.Header(); h.LastCheckpoint == 0 || h.LastCheckpoint >= db.nextLSN {
		t.Errorf("lastCheckpoint %d, next LSN %d", h.LastCheckpoint, db.nextLSN)
	}
}

// After a checkpoint the file holds every page, and the log only its header.
func TestCheckpointWritesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	insert(t, db, []byte("saved"))
	db.Update(ctx, func(tx *Tx) error {
		_, err := tx.Alloc(storage.TypeBucket)
		return err
	})
	db.mu.Lock()
	db.checkpoint()
	db.mu.Unlock()
	if db.log.Size() != wal.HeaderSize {
		t.Errorf("log is %d bytes after a checkpoint", db.log.Size())
	}
	db.Close()

	// Read the file on its own: everything must be there.
	p, err := storage.Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Header().PageCount != 4 {
		t.Errorf("pageCount %d, want 4", p.Header().PageCount)
	}
	page, err := p.Get(2)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := page.Entry(0); string(b) != "saved" {
		t.Errorf("page 2 holds %q", b)
	}
	if _, err := p.Get(3); err != nil {
		t.Errorf("new page: %v", err)
	}
}
