package engine

import (
	"errors"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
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
