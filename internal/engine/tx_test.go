package engine

import (
	"errors"
	"math"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/wal"
)

// Step 20: changing a Writable page never changes what readers see.
func TestWritableIsACopy(t *testing.T) {
	db := openTest(t, 0)

	var before *storage.Page
	db.View(ctx, func(v *View) error {
		var err error
		before, err = v.Get(1)
		return err
	})
	saved := string(before.Buf)

	db.Update(ctx, func(tx *Tx) error {
		p, err := tx.Writable(1)
		if err != nil {
			return err
		}
		if _, err := p.Insert([]byte("hello")); err != nil {
			return err
		}
		// Within the write, Get sees our change.
		again, _ := tx.Get(1)
		if again.SlotCount() != 1 {
			t.Error("the write doesn't see its own change")
		}
		// Asking again gives the same copy, not a fresh one.
		if p2, _ := tx.Writable(1); p2 != p {
			t.Error("Writable gave a second copy")
		}
		// The page a reader got earlier is untouched.
		if string(before.Buf) != saved {
			t.Error("the reader's page changed")
		}
		return errors.New("give up")
	})

	db.View(ctx, func(v *View) error {
		p, _ := v.Get(1)
		if p.SlotCount() != 0 {
			t.Error("a failed write is visible")
		}
		return nil
	})
}

// Step 20: a failed write leaves header and dirty table as they were.
func TestFailedUpdateChangesNothing(t *testing.T) {
	db := openTest(t, 0)
	hdr := db.pager.Header()

	err := db.Update(ctx, func(tx *Tx) error {
		tx.Alloc(storage.TypeBucket)
		tx.Alloc(storage.TypeBucket)
		p, _ := tx.Writable(1)
		p.Insert([]byte("x"))
		tx.OnCommit(func() { t.Error("OnCommit ran for a failed write") })
		return errors.New("give up")
	})
	if err == nil || err.Error() != "give up" {
		t.Fatalf("Update returned %v, want fn's error", err)
	}
	if db.pager.Header() != hdr {
		t.Errorf("header changed: %+v -> %+v", hdr, db.pager.Header())
	}
	if gets, reads := db.pager.Stats(); gets == 0 || reads != gets {
		// Every Get went to the file, so nothing sits in the dirty table.
		t.Errorf("a page reached the dirty table (gets %d, file reads %d)", gets, reads)
	}
}

// Step 21: a committed write can be read back, including page 0.
func TestCommitIsVisible(t *testing.T) {
	db := openTest(t, 0)
	var newID uint32
	committed := false

	err := db.Update(ctx, func(tx *Tx) error {
		p, err := tx.Alloc(storage.TypeBucket)
		if err != nil {
			return err
		}
		newID = p.ID
		p.Insert([]byte("new page"))
		cat, _ := tx.Writable(1)
		cat.Insert([]byte("catalog"))
		tx.OnCommit(func() { committed = true })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		t.Error("OnCommit did not run")
	}

	db.View(ctx, func(v *View) error {
		if v.Header().PageCount != 3 || newID != 2 {
			t.Errorf("pageCount %d, new id %d; want 3 and 2", v.Header().PageCount, newID)
		}
		for id, want := range map[uint32]string{1: "catalog", 2: "new page"} {
			p, err := v.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.VerifyChecksum(); err != nil {
				t.Errorf("page %d not sealed: %v", id, err)
			}
			if b, _ := p.Entry(0); string(b) != want {
				t.Errorf("page %d holds %q, want %q", id, b, want)
			}
		}
		// Page 0 now says 3 pages too.
		p0, err := v.Get(0)
		if err != nil {
			t.Fatal(err)
		}
		if h, _ := storage.DecodeHeader(p0.Buf); h.PageCount != 3 {
			t.Errorf("page 0 says %d pages, want 3", h.PageCount)
		}
		return nil
	})
}

func TestAllocLimit(t *testing.T) {
	db := openTest(t, 0)
	db.Update(ctx, func(tx *Tx) error {
		tx.hdr.PageCount = math.MaxUint32
		_, err := tx.Alloc(storage.TypeBucket)
		if e, ok := errors.AsType[*util.Error](err); !ok || e.Code != "LIMIT_REACHED" {
			t.Errorf("got %v, want LIMIT_REACHED", err)
		}
		if _, err := tx.PreformatRun(1, storage.TypeBucket); err == nil {
			t.Error("PreformatRun past the limit worked")
		}
		return errors.New("don't commit")
	})
}

func TestPreformatAfterAllocRefused(t *testing.T) {
	db := openTest(t, 0)
	db.Update(ctx, func(tx *Tx) error {
		tx.Alloc(storage.TypeBucket)
		if _, err := tx.PreformatRun(4, storage.TypeBucket); err == nil {
			t.Error("PreformatRun after Alloc worked")
		}
		return errors.New("don't commit")
	})
}

func TestPreformatPagesReadable(t *testing.T) {
	db := openTest(t, 0)
	var base uint32
	err := db.Update(ctx, func(tx *Tx) error {
		var err error
		base, err = tx.PreformatRun(10, storage.TypeBucket)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if base != 2 {
		t.Errorf("base %d, want 2", base)
	}
	db.View(ctx, func(v *View) error {
		for id := base; id < base+10; id++ {
			p, err := v.Get(id) // checks checksum and id
			if err != nil {
				t.Fatal(err)
			}
			if p.PageType() != storage.TypeBucket || p.SlotCount() != 0 {
				t.Errorf("page %d is not an empty bucket page", id)
			}
		}
		return nil
	})
}

// Step 21: 262,144 pages (128 MiB) must not be held in memory.
func TestPreformatMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 128 MiB")
	}
	db := openTest(t, 512)
	const n = 262144

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	err := db.Update(ctx, func(tx *Tx) error {
		_, err := tx.PreformatRun(n, storage.TypeBucket)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	if grew := after.TotalAlloc - before.TotalAlloc; grew > 4<<20 {
		t.Errorf("pre-format allocated %d bytes, want under 4 MiB", grew)
	}
	if got := db.pager.Header().PageCount; got != 2+n {
		t.Errorf("pageCount %d, want %d", got, 2+n)
	}
}

// Step 25: a committed write is in the log, as one complete group.
func TestCommitGoesToLog(t *testing.T) {
	dir := t.TempDir()
	db, err := openReady(filepath.Join(dir, "test.db"), Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for range 2 {
		err := db.Update(ctx, func(tx *Tx) error {
			p, _ := tx.Writable(1)
			_, err := p.Insert([]byte("hello"))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	var ids []uint32
	res, err := wal.Replay(filepath.Join(dir, "test.db.wal"), storage.DefaultPageSize, 0, func(id uint32, b []byte) error {
		ids = append(ids, id)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Two writes, each one image of page 1 and then the commit: LSNs 1–4.
	if res.Replayed != 2 || res.LastLSN != 4 || len(ids) != 2 || ids[0] != 1 {
		t.Errorf("log holds %+v, pages %v", res, ids)
	}
}

// Step 25: if the log write fails, the write fails and nothing changes.
func TestFailedLogWrite(t *testing.T) {
	hooks := &wal.Hooks{}
	db, err := openReady(filepath.Join(t.TempDir(), "test.db"), Options{NoSync: true, Hooks: hooks})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	insert := func() error {
		return db.Update(ctx, func(tx *Tx) error {
			p, _ := tx.Writable(1)
			_, err := p.Insert([]byte("hello"))
			return err
		})
	}
	hooks.FailNextWrite = true
	if err := insert(); err == nil {
		t.Fatal("the write worked even though the log failed")
	}
	if err := insert(); err != nil {
		t.Fatalf("the next write failed too: %v", err)
	}
	db.View(ctx, func(v *View) error {
		if p, _ := v.Get(1); p.SlotCount() != 1 {
			t.Errorf("page 1 has %d entries, want 1", p.SlotCount())
		}
		return nil
	})
}
