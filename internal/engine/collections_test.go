package engine

import (
	"path/filepath"
	"testing"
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
