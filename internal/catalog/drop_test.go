package catalog_test

import (
	"fmt"
	"testing"

	"github.com/edva-code/TrafiK/internal/catalog"
	"github.com/edva-code/TrafiK/internal/engine"
)

func drop(db *engine.DB, cat *catalog.Catalog, name string) error {
	return db.Update(ctx, func(tx *engine.Tx) error { return cat.Drop(tx, name) })
}

func addCounts(db *engine.DB, cat *catalog.Catalog, name string, dRecords, dBytes int64) error {
	return db.Update(ctx, func(tx *engine.Tx) error { return cat.AddCounts(tx, name, dRecords, dBytes) })
}

// reload reads the catalog again from its pages, as a restart would.
func reload(t *testing.T, db *engine.DB) *catalog.Catalog {
	t.Helper()
	var cat *catalog.Catalog
	err := db.View(ctx, func(v *engine.View) error {
		var err error
		cat, err = catalog.Load(v, v.Header().CatalogRoot)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// T-CAT-06: fill a catalog page, drop most collections so the page gets
// compacted (slots move), then update the counters of those left. Each
// update must hit its own record.
func TestDropCompactsAndCountersStillRight(t *testing.T) {
	db, cat := openDB(t, 0)
	for i := range 6 { // 6 collections = 12 records = one full page at 4 KiB
		if _, err := create(db, cat, fmt.Sprintf("c%d", i), 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"c0", "c2", "c3", "c4", "c5"} {
		if err := drop(db, cat, name); err != nil {
			t.Fatal(err)
		}
	}
	db.View(ctx, func(v *engine.View) error {
		p, _ := v.Get(v.Header().CatalogRoot)
		// Compacting happens once 9 of the 12 slots are deleted; after
		// that only a few slots are left. c1's two records are still live.
		if p.SlotCount() >= 12 || p.SlotCount()-p.TombstoneCount() != 2 {
			t.Errorf("page not compacted: %d slots, %d deleted", p.SlotCount(), p.TombstoneCount())
		}
		return nil
	})

	// New collections reuse the lowest free ids.
	a, _ := create(db, cat, "a", 1)
	b, _ := create(db, cat, "b", 1)
	if a.ID != 0 || b.ID != 2 {
		t.Errorf("new ids %d and %d, want 0 and 2", a.ID, b.ID)
	}

	addCounts(db, cat, "c1", 5, 500)
	addCounts(db, cat, "a", 2, 20)
	addCounts(db, cat, "c1", -1, -100)

	want := map[string][2]uint64{"c1": {4, 400}, "a": {2, 20}, "b": {0, 0}}
	for _, check := range []*catalog.Catalog{cat, reload(t, db)} {
		list := check.List()
		if len(list) != 3 {
			t.Fatalf("collections: %+v", list)
		}
		for _, c := range list {
			if w := want[c.Name]; c.RecordCount != w[0] || c.EntryBytes != w[1] {
				t.Errorf("%s: %d records, %d bytes; want %v", c.Name, c.RecordCount, c.EntryBytes, w)
			}
		}
	}
}

func TestDropMissingAndFailedDrop(t *testing.T) {
	db, cat := openDB(t, 0)
	if err := drop(db, cat, "nope"); err == nil {
		t.Error("dropped a collection that doesn't exist")
	}
	create(db, cat, "people", 1)
	db.Update(ctx, func(tx *engine.Tx) error {
		cat.Drop(tx, "people")
		cat.AddCounts(tx, "people", 1, 1)
		return fmt.Errorf("give up")
	})
	if c, err := cat.Lookup("people"); err != nil || c.RecordCount != 0 {
		t.Errorf("a failed write changed the catalog: %+v, %v", c, err)
	}
	if len(reload(t, db).List()) != 1 {
		t.Error("a failed drop reached the pages")
	}
}
