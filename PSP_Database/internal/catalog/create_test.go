package catalog_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/catalog"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

var ctx = context.Background()

// openDB opens a fresh database and loads its (empty) catalog.
func openDB(t *testing.T, pageSize uint32) (*engine.DB, *catalog.Catalog) {
	t.Helper()
	db, err := engine.Open(filepath.Join(t.TempDir(), "test.db"), engine.Options{PageSize: pageSize, NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	var cat *catalog.Catalog
	db.View(ctx, func(v *engine.View) error {
		cat, err = catalog.Load(v, v.Header().CatalogRoot)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, cat
}

func create(db *engine.DB, cat *catalog.Catalog, name string, bucketCount uint32) (catalog.Collection, error) {
	var c catalog.Collection
	err := db.Update(ctx, func(tx *engine.Tx) error {
		var err error
		c, err = cat.Create(tx, name, "", bucketCount)
		return err
	})
	return c, err
}

func TestCreate(t *testing.T) {
	db, cat := openDB(t, 0)
	c, err := create(db, cat, "people", 0)
	if err != nil {
		t.Fatal(err)
	}
	// A new database has pages 0 and 1, so the buckets start at page 2.
	if c.BucketBase != 2 || c.BucketCount != 64 || c.PrimaryField != "id" || c.ID != 0 {
		t.Errorf("created %+v", c)
	}
	got, err := cat.Lookup("people")
	if err != nil || got != c {
		t.Errorf("lookup: %+v, %v", got, err)
	}

	// The second one's buckets come after the first one's.
	c2, err := create(db, cat, "cars", 8)
	if err != nil {
		t.Fatal(err)
	}
	if c2.BucketBase != 66 || c2.ID != 1 {
		t.Errorf("second: %+v", c2)
	}
	db.View(ctx, func(v *engine.View) error {
		if n := v.Header().PageCount; n != 74 {
			t.Errorf("pageCount %d, want 74", n)
		}
		return nil
	})
}

// A create that fails changes nothing, in memory or on disk.
func TestFailedCreateChangesNothing(t *testing.T) {
	db, cat := openDB(t, 0)
	create(db, cat, "people", 0)
	var before storage.Header
	db.View(ctx, func(v *engine.View) error { before = v.Header(); return nil })

	for _, name := range []string{"people", "bad name", "stats"} {
		if _, err := create(db, cat, name, 0); err == nil {
			t.Errorf("%q: created", name)
		}
	}
	_, err := create(db, cat, "x", catalog.MaxBucketCount+1)
	if e, ok := err.(*util.Error); !ok || e.Status != 400 {
		t.Errorf("too many buckets: %v", err)
	}
	// Even a failure after the buckets were written leaves nothing behind.
	db.Update(ctx, func(tx *engine.Tx) error {
		cat.Create(tx, "late", "", 4)
		return fmt.Errorf("give up")
	})

	if len(cat.List()) != 1 {
		t.Errorf("collections: %+v", cat.List())
	}
	db.View(ctx, func(v *engine.View) error {
		if v.Header() != before {
			t.Errorf("header changed: %+v -> %+v", before, v.Header())
		}
		return nil
	})
}

// When the first catalog page is full, a second one is linked after it,
// and loading the catalog again finds every collection.
func TestCreateFillsCatalogPage(t *testing.T) {
	db, cat := openDB(t, 0)
	for i := range 13 {
		if _, err := create(db, cat, fmt.Sprintf("c%d", i), 1); err != nil {
			t.Fatal(err)
		}
	}
	db.View(ctx, func(v *engine.View) error {
		p, _ := v.Get(v.Header().CatalogRoot)
		if p.OverflowNext() == 0 {
			t.Error("13 collections fit on one catalog page")
		}
		again, err := catalog.Load(v, v.Header().CatalogRoot)
		if err != nil {
			t.Fatal(err)
		}
		if len(again.List()) != 13 {
			t.Errorf("reloaded %d collections, want 13", len(again.List()))
		}
		return nil
	})
}
