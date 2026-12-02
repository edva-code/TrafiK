package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage/storagetest"
	"github.com/edva-code/TrafiK/internal/util"
)

// record turns JSON text into a Record, failing the test if it's not valid.
func record(t *testing.T, body string) codec.Record {
	t.Helper()
	rec, err := codec.Intake([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// code returns the error code of err, or "" if it isn't one of ours.
func code(err error) string {
	if e, ok := errors.AsType[*util.Error](err); ok {
		return e.Code
	}
	return ""
}

// counts returns a collection's record count and entry bytes.
func counts(t *testing.T, db *DB, name string) (uint64, uint64) {
	t.Helper()
	var n, b uint64
	db.View(ctx, func(v *View) error {
		coll, err := v.Collection(name)
		if err != nil {
			t.Fatal(err)
		}
		n, b = coll.RecordCount, coll.EntryBytes
		return nil
	})
	return n, b
}

const example = `{"id":"42","name":"John","surname":"Doe","age":34}`

// A record reads back byte for byte, and the counters match.
func TestInsertAndGet(t *testing.T) {
	db := openTest(t, 0)
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Insert(ctx, "people", record(t, example)); err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(ctx, "people", "42")
	if err != nil || string(got) != example {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if n, b := counts(t, db, "people"); n != 1 || b != 62 {
		t.Errorf("counters %d records, %d bytes; want 1, 62", n, b)
	}

	if _, err := db.Get(ctx, "people", "43"); code(err) != "NO_RECORD" {
		t.Errorf("missing record: %v", err)
	}
	if _, err := db.Get(ctx, "nope", "42"); code(err) != "NO_COLLECTION" {
		t.Errorf("missing collection: %v", err)
	}
}

// T-IDX-02: 42 and "42" are the same key, so the second is a duplicate; a
// record without its key is refused. Neither changes the counters.
func TestInsertKeyRules(t *testing.T) {
	db := openTest(t, 0)
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Insert(ctx, "people", record(t, `{"id":42}`)); err != nil {
		t.Fatal(err)
	}
	if err := db.Insert(ctx, "people", record(t, `{"id":"42"}`)); code(err) != "DUPLICATE_KEY" {
		t.Errorf(`"42" after 42: %v, want DUPLICATE_KEY`, err)
	}
	if err := db.Insert(ctx, "people", record(t, `{"name":"x"}`)); code(err) != "MISSING_KEY" {
		t.Errorf("no id: %v, want MISSING_KEY", err)
	}
	if n, b := counts(t, db, "people"); n != 1 || b != 10+2+9 {
		t.Errorf("counters %d records, %d bytes; want 1, 21", n, b)
	}
	if got, _ := db.Get(ctx, "people", "42"); string(got) != `{"id":42}` {
		t.Errorf("Get = %q", got)
	}
}

// T-IDX-05 through the engine: replace and delete keep the counters right,
// and a deleted record is gone.
func TestReplaceAndDelete(t *testing.T) {
	db := openTest(t, 0)
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	db.Insert(ctx, "people", record(t, `{"id":"a","v":1}`))
	db.Insert(ctx, "people", record(t, `{"id":"b","v":1}`))

	if err := db.Replace(ctx, "people", record(t, `{"id":"a","v":100}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Get(ctx, "people", "a"); string(got) != `{"id":"a","v":100}` {
		t.Errorf("after replace: %q", got)
	}
	if n, b := counts(t, db, "people"); n != 2 || b != 2*(10+1+16)+2 {
		t.Errorf("counters %d records, %d bytes; want 2, 56", n, b)
	}

	if err := db.Delete(ctx, "people", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, "people", "a"); code(err) != "NO_RECORD" {
		t.Errorf("deleted record: %v", err)
	}
	if n, b := counts(t, db, "people"); n != 1 || b != 10+1+16 {
		t.Errorf("counters %d records, %d bytes; want 1, 27", n, b)
	}

	if err := db.Delete(ctx, "people", "a"); code(err) != "NO_RECORD" {
		t.Errorf("deleting twice: %v", err)
	}
	if err := db.Replace(ctx, "people", record(t, `{"id":"zz"}`)); code(err) != "NO_RECORD" {
		t.Errorf("replacing a missing record: %v", err)
	}
	if n, _ := counts(t, db, "people"); n != 1 {
		t.Errorf("failed writes changed the count to %d", n)
	}
}

// Records read back the same after a clean close, and after a crash.
func TestRecordsSurviveReopenAndCrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	db.CreateCollection(ctx, "people", "", 0)
	db.Insert(ctx, "people", record(t, example))
	db.Close()

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.Get(ctx, "people", "42"); err != nil || string(got) != example {
		t.Errorf("after reopen: %q, %v", got, err)
	}
	db.Insert(ctx, "people", record(t, `{"id":"43"}`))
	db.Delete(ctx, "people", "42")
	crash(db)

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, err := db.Get(ctx, "people", "43"); err != nil || string(got) != `{"id":"43"}` {
		t.Errorf("after crash: %q, %v", got, err)
	}
	if _, err := db.Get(ctx, "people", "42"); code(err) != "NO_RECORD" {
		t.Errorf("deleted record came back after crash: %v", err)
	}
	if n, b := counts(t, db, "people"); n != 1 || b != 10+2+11 {
		t.Errorf("counters after crash: %d records, %d bytes; want 1, 23", n, b)
	}
}

// fillPeople puts count records into a new collection, 1,000 per write.
func fillPeople(t *testing.T, db *DB, name string, count int, bucketCount uint32) {
	t.Helper()
	if _, err := db.CreateCollection(ctx, name, "", bucketCount); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < count; start += 1000 {
		err := db.Update(ctx, func(tx *Tx) error {
			for i := start; i < min(start+1000, count); i++ {
				rec, err := codec.Intake(fmt.Appendf(nil, `{"id":"k%d","v":%d}`, i, i))
				if err != nil {
					return err
				}
				if err := tx.Insert(name, rec); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// T-IDX-03: a lookup reads the same number of pages with 1,000 records as
// with 100,000, when the bucket count grows with the data so chains stay
// one page long.
func TestLookupCostDoesNotGrow(t *testing.T) {
	if testing.Short() {
		t.Skip("inserts 100,000 records")
	}
	db := openTest(t, 0)
	fillPeople(t, db, "small", 1000, 64)
	fillPeople(t, db, "large", 100000, 4096)

	reads := func(name, key string) int {
		var n int
		db.View(ctx, func(v *View) error {
			c, _ := v.Collection(name)
			tr := &storagetest.Tracer{Src: v}
			if _, ok, err := index.Find(tr, buckets(c), key); !ok || err != nil {
				t.Errorf("%s/%s: found %v, %v", name, key, ok, err)
			}
			n = len(tr.Reads)
			return nil
		})
		return n
	}
	for i := 0; i < 1000; i += 37 {
		small := reads("small", fmt.Sprint("k", i))
		large := reads("large", fmt.Sprint("k", i*100))
		if small != 1 || large != 1 {
			t.Errorf("lookup read %d pages at 1k records and %d at 100k; want 1 and 1", small, large)
		}
	}
}
