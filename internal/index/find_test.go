package index_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/storage/storagetest"
)

var ctx = context.Background()

// The record from the worked example in the spec (§6.8).
const (
	exampleKey  = "42"
	exampleJSON = `{"id":"42","name":"John","surname":"Doe","age":34}`
)

// setup opens a fresh database with one collection and returns where its
// buckets are.
func setup(t *testing.T, pageSize, bucketCount uint32) (*engine.DB, index.Buckets) {
	t.Helper()
	db, err := engine.Open(filepath.Join(t.TempDir(), "test.db"), engine.Options{PageSize: pageSize, NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCollection(ctx, "people", "", bucketCount)
	if err != nil {
		t.Fatal(err)
	}
	return db, index.Buckets{Base: c.BucketBase, Count: c.BucketCount}
}

// find looks up key in a read, and also returns the pages it read.
func find(t *testing.T, db *engine.DB, b index.Buckets, key string) ([]byte, bool, []uint32) {
	t.Helper()
	var payload []byte
	var found bool
	var reads []uint32
	err := db.View(ctx, func(v *engine.View) error {
		tr := &storagetest.Tracer{Src: v}
		pl, ok, err := index.Find(tr, b, key)
		payload, found, reads = slices.Clone(pl), ok, tr.Reads
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload, found, reads
}

// place puts an entry straight onto a page, without going through the index.
func place(t *testing.T, db *engine.DB, pageID uint32, key, payload string) {
	t.Helper()
	err := db.Update(ctx, func(tx *engine.Tx) error {
		p, err := tx.Writable(pageID)
		if err != nil {
			return err
		}
		_, err = p.Insert(codec.EncodeEntry(key, []byte(payload)))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// T-IDX-01: key "42" with 64 buckets belongs on bucket page 35, and a
// lookup reads that page and nothing else.
func TestFindReadsOnePage(t *testing.T) {
	db, b := setup(t, 4096, 64)
	place(t, db, b.Base+35, "7", `{"id":"7"}`) // another key on the same page
	place(t, db, b.Base+35, exampleKey, exampleJSON)

	got, ok, reads := find(t, db, b, exampleKey)
	if !ok || string(got) != exampleJSON {
		t.Fatalf("Find = %q, %v", got, ok)
	}
	if !slices.Equal(reads, []uint32{b.Base + 35}) {
		t.Errorf("read pages %v, want only %d", reads, b.Base+35)
	}

	if _, ok, _ := find(t, db, b, "43"); ok {
		t.Error("found a key that was never stored")
	}
}

// A lookup follows the chain into overflow pages.
func TestFindFollowsChain(t *testing.T) {
	db, b := setup(t, 4096, 64)
	var over uint32
	err := db.Update(ctx, func(tx *engine.Tx) error {
		p, err := tx.Alloc(storage.TypeOverflow)
		if err != nil {
			return err
		}
		over = p.ID
		first, err := tx.Writable(b.Base + 35)
		if err != nil {
			return err
		}
		first.SetOverflowNext(over)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	place(t, db, over, exampleKey, exampleJSON)

	got, ok, reads := find(t, db, b, exampleKey)
	if !ok || string(got) != exampleJSON {
		t.Fatalf("Find = %q, %v", got, ok)
	}
	if !slices.Equal(reads, []uint32{b.Base + 35, over}) {
		t.Errorf("read pages %v", reads)
	}
}

// A chain that links to a page of the wrong type is refused.
func TestFindRefusesBrokenChain(t *testing.T) {
	db, b := setup(t, 4096, 64)
	err := db.Update(ctx, func(tx *engine.Tx) error {
		p, err := tx.Writable(b.Base + 35)
		if err != nil {
			return err
		}
		p.SetOverflowNext(b.Base + 1) // a bucket page, not an overflow page
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.View(ctx, func(v *engine.View) error {
		_, _, err := index.Find(v, b, exampleKey)
		return err
	})
	if err == nil {
		t.Error("followed a link to a bucket page")
	}
}
