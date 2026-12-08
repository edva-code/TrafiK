package index_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/index"
)

func remove(db *engine.DB, b index.Buckets, key string) (int, error) {
	var n int
	err := db.Update(ctx, func(tx *engine.Tx) error {
		var err error
		n, err = index.Delete(tx, b, key)
		return err
	})
	return n, err
}

func replace(db *engine.DB, b index.Buckets, key, payload string) (int, error) {
	var n int
	err := db.Update(ctx, func(tx *engine.Tx) error {
		var err error
		n, err = index.Replace(tx, b, key, []byte(payload))
		return err
	})
	return n, err
}

// keysOn returns the keys stored on one page.
func keysOn(t *testing.T, db *engine.DB, pageID uint32) []string {
	t.Helper()
	var keys []string
	db.View(ctx, func(v *engine.View) error {
		p, err := v.Get(pageID)
		if err != nil {
			t.Fatal(err)
		}
		return p.Iterate(func(_ int, raw []byte) error {
			e, err := codec.DecodeEntry(raw)
			keys = append(keys, e.Key)
			return err
		})
	})
	return keys
}

// fill inserts records into a single-bucket collection until its chain is
// pages long.
func fill(t *testing.T, db *engine.DB, b index.Buckets, pages int) {
	t.Helper()
	for i := 0; ; i++ {
		if _, err := insert(db, b, fmt.Sprint("key-", i), `{"pad":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`); err != nil {
			t.Fatal(err)
		}
		if _, reads := scanAll(t, db, b); len(reads) == pages+1 {
			// One too many: take the last record out again.
			if _, err := remove(db, b, fmt.Sprint("key-", i)); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}

// T-IDX-05: a replaced record reads back new, a deleted one is gone, and
// neither a lookup nor a scan ever returns a deleted record.
func TestDeleteAndReplace(t *testing.T) {
	db, b := setup(t, 4096, 4)
	for _, k := range []string{"a", "b", "c"} {
		if _, err := insert(db, b, k, `{"v":1}`); err != nil {
			t.Fatal(err)
		}
	}

	d, err := replace(db, b, "b", `{"v":22}`)
	if err != nil || d != 1 {
		t.Errorf("Replace = %d, %v; want 1 byte more", d, err)
	}
	if got, _, _ := find(t, db, b, "b"); string(got) != `{"v":22}` {
		t.Errorf("after replace: %q", got)
	}

	n, err := remove(db, b, "a")
	if err != nil || n != 10+1+7 {
		t.Errorf("Delete = %d, %v; want 18", n, err)
	}
	if _, ok, _ := find(t, db, b, "a"); ok {
		t.Error("found a deleted record")
	}
	keys, _ := scanAll(t, db, b)
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"b", "c"}) {
		t.Errorf("scan gives %v", keys)
	}

	if _, err := remove(db, b, "a"); code(err) != "NO_RECORD" {
		t.Errorf("deleting twice: %v", err)
	}
	if _, err := replace(db, b, "zzz", `{}`); code(err) != "NO_RECORD" {
		t.Errorf("replacing a missing record: %v", err)
	}
}

// Space freed by a delete is used again before the chain grows.
func TestInsertReusesDeletedSpace(t *testing.T) {
	db, b := setup(t, 512, 1)
	fill(t, db, b, 1)
	_, before := scanAll(t, db, b)

	if _, err := remove(db, b, "key-0"); err != nil {
		t.Fatal(err)
	}
	if _, err := insert(db, b, "key-x", `{"pad":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`); err != nil {
		t.Fatal(err)
	}
	if _, after := scanAll(t, db, b); !slices.Equal(after, before) {
		t.Errorf("chain went from %v to %v", before, after)
	}
}

// T-STO-09: an overflow page that is emptied is unlinked from its chain,
// but the bucket page is never unlinked, even when it's empty.
func TestEmptyPagesInTheChain(t *testing.T) {
	db, b := setup(t, 512, 1)
	fill(t, db, b, 3)
	_, chain := scanAll(t, db, b)
	first, middle, last := chain[0], chain[1], chain[2]

	for _, k := range keysOn(t, db, middle) {
		if _, err := remove(db, b, k); err != nil {
			t.Fatal(err)
		}
	}
	if _, got := scanAll(t, db, b); !slices.Equal(got, []uint32{first, last}) {
		t.Errorf("after emptying the middle page the chain is %v, want %v", got, []uint32{first, last})
	}

	for _, k := range keysOn(t, db, first) {
		if _, err := remove(db, b, k); err != nil {
			t.Fatal(err)
		}
	}
	keys, got := scanAll(t, db, b)
	if !slices.Equal(got, []uint32{first, last}) {
		t.Errorf("after emptying the bucket page the chain is %v, want %v", got, []uint32{first, last})
	}
	if len(keys) == 0 {
		t.Error("records on the last page were lost")
	}
	for _, k := range keys {
		if _, ok, _ := find(t, db, b, k); !ok {
			t.Errorf("%s can't be found any more", k)
		}
	}
}

// deleteWhere deletes, in one write, every record of a single-bucket
// collection for which gone(its "n" field) is true.
func deleteWhere(t *testing.T, db *engine.DB, b index.Buckets, gone func(n int) bool) (int, int) {
	t.Helper()
	var count, size int
	err := db.Update(ctx, func(tx *engine.Tx) error {
		var err error
		count, size, err = index.DeleteMatching(tx, b, 0, func(payload []byte) (bool, error) {
			f, err := codec.Fields(payload, map[string]bool{"n": true})
			if err != nil {
				return false, err
			}
			n, _ := strconv.Atoi(f["n"])
			return gone(n), nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return count, size
}

// Deleting many records at once, across a chain of pages.
func TestDeleteMatching(t *testing.T) {
	db, b := setup(t, 512, 1)
	oddBytes := 0
	for i := range 60 {
		payload := fmt.Sprintf(`{"n":%d,"pad":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`, i)
		n, err := insert(db, b, fmt.Sprint("key-", i), payload)
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 1 {
			oddBytes += n
		}
	}
	_, before := scanAll(t, db, b)

	count, size := deleteWhere(t, db, b, func(n int) bool { return n%2 == 1 })
	if count != 30 {
		t.Errorf("deleted %d, want 30", count)
	}
	if size != oddBytes {
		t.Errorf("deleted %d bytes, want %d", size, oddBytes)
	}
	keys, _ := scanAll(t, db, b)
	if len(keys) != 30 {
		t.Errorf("%d records left, want 30", len(keys))
	}
	for i := 0; i < 60; i += 2 {
		if _, ok, _ := find(t, db, b, fmt.Sprint("key-", i)); !ok {
			t.Errorf("key-%d is gone", i)
		}
	}

	// Deleting the rest empties every overflow page, so they all leave the
	// chain; only the bucket page is left.
	count, _ = deleteWhere(t, db, b, func(int) bool { return true })
	keys, after := scanAll(t, db, b)
	if count != 30 || len(keys) != 0 || !slices.Equal(after, before[:1]) {
		t.Errorf("deleted %d, left %d records on pages %v", count, len(keys), after)
	}
}
