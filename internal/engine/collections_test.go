package engine

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage/storagetest"
	"github.com/edva-code/TrafiK/internal/util"
)

func TestCreateAndList(t *testing.T) {
	db := openTest(t, 0)
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateCollection(ctx, "cars", "plate", 8); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateCollection(ctx, "cars", "", 0); err == nil {
		t.Error("created cars twice")
	}

	list, err := db.ListCollections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "cars" || list[0].PrimaryField != "plate" || list[1].Name != "people" {
		t.Errorf("list: %+v", list)
	}
	db.View(ctx, func(v *View) error {
		if _, err := v.Collection("people"); err != nil {
			t.Error(err)
		}
		if _, err := v.Collection("nope"); err == nil {
			t.Error("found a collection that doesn't exist")
		}
		return nil
	})
}

// Collections are still there after the database is closed and opened again.
func TestCollectionsSurviveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	made, _ := db.CreateCollection(ctx, "people", "", 16)
	db.Close()

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.View(ctx, func(v *View) error {
		got, err := v.Collection("people")
		if err != nil || got != made {
			t.Errorf("after reopen: %+v, %v; want %+v", got, err, made)
		}
		return nil
	})
}

func TestDropCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	db.CreateCollection(ctx, "people", "", 1)
	db.CreateCollection(ctx, "cars", "", 1)
	if err := db.DropCollection(ctx, "people"); err != nil {
		t.Fatal(err)
	}
	if err := db.DropCollection(ctx, "people"); err == nil {
		t.Error("dropped people twice")
	}
	db.Close()

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if list, _ := db.ListCollections(ctx); len(list) != 1 || list[0].Name != "cars" {
		t.Errorf("after reopen: %+v", list)
	}
}

// T-CAT-01: creates and drops survive a crash too, not just a clean close.
func TestCollectionsSurviveCrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	db.CreateCollection(ctx, "people", "", 4)
	db.CreateCollection(ctx, "cars", "plate", 4)
	db.DropCollection(ctx, "people")
	db.CreateCollection(ctx, "bikes", "", 4)
	crash(db)

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list, _ := db.ListCollections(ctx)
	if len(list) != 2 || list[0].Name != "bikes" || list[1].Name != "cars" || list[1].PrimaryField != "plate" {
		t.Errorf("after crash: %+v", list)
	}
}

// T-CAT-04: 4,096 collections fit; the next one is refused with 507.
// Small pages and one bucket each keep it quick.
func TestCollectionLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("creates 4,096 collections")
	}
	db := openTest(t, 512)
	for i := range 4096 {
		if _, err := db.CreateCollection(ctx, fmt.Sprintf("c%d", i), "", 1); err != nil {
			t.Fatalf("collection %d: %v", i, err)
		}
	}
	_, err := db.CreateCollection(ctx, "one-too-many", "", 1)
	if e, ok := err.(*util.Error); !ok || e.Status != 507 {
		t.Errorf("got %v, want 507 LIMIT_REACHED", err)
	}
}

// T-CAT-07: a collection with many buckets doesn't hold them in memory.
func TestBigCollectionMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 128 MiB")
	}
	db := openTest(t, 512)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	c, err := db.CreateCollection(ctx, "big", "", 262144)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 4<<20 {
		t.Errorf("create allocated %d bytes, want under 4 MiB", grew)
	}
	if c.BucketCount != 262144 {
		t.Errorf("created %+v", c)
	}
}

// T-CAT-02: two collections with the same keys and field names don't mix,
// and reading all of A touches only A's pages.
func TestCollectionsStayApart(t *testing.T) {
	db := openTest(t, 0)
	a, _ := db.CreateCollection(ctx, "a", "", 8)
	b, _ := db.CreateCollection(ctx, "b", "", 8)
	for i := range 50 {
		db.Insert(ctx, "a", record(t, fmt.Sprintf(`{"id":%d,"from":"a"}`, i)))
		db.Insert(ctx, "b", record(t, fmt.Sprintf(`{"id":%d,"from":"b"}`, i)))
	}
	if got, _ := db.Get(ctx, "a", "7"); string(got) != `{"id":7,"from":"a"}` {
		t.Errorf("a/7 = %q", got)
	}

	var tr *storagetest.Tracer
	seen := 0
	err := db.View(ctx, func(v *View) error {
		tr = &storagetest.Tracer{Src: v}
		return index.ScanAll(tr, buckets(a), func(e codec.Entry) error {
			seen++
			if string(e.Payload) != fmt.Sprintf(`{"id":%s,"from":"a"}`, e.Key) {
				t.Errorf("scan of a gave %q", e.Payload)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 50 {
		t.Errorf("scan of a gave %d records, want 50", seen)
	}
	// 50 small records in 8 buckets need no overflow pages, so every page
	// read must be one of a's bucket pages.
	for _, id := range tr.Reads {
		if id < a.BucketBase || id >= a.BucketBase+a.BucketCount {
			t.Errorf("reading a touched page %d (a has %d-%d, b starts at %d)",
				id, a.BucketBase, a.BucketBase+a.BucketCount-1, b.BucketBase)
		}
	}
}
