package index_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/util"
)

// insert adds one record in its own write and returns the entry size.
func insert(db *engine.DB, b index.Buckets, key, payload string) (int, error) {
	var n int
	err := db.Update(ctx, func(tx *engine.Tx) error {
		var err error
		n, err = index.Insert(tx, b, key, []byte(payload))
		return err
	})
	return n, err
}

// code returns the error code of err, or "" if it isn't one of ours.
func code(err error) string {
	if e, ok := errors.AsType[*util.Error](err); ok {
		return e.Code
	}
	return ""
}

// The worked example: a 62-byte entry in slot 0 of bucket page 35.
func TestInsertWorkedExample(t *testing.T) {
	db, b := setup(t, 4096, 64)
	n, err := insert(db, b, exampleKey, exampleJSON)
	if err != nil || n != 62 {
		t.Fatalf("Insert = %d, %v; want 62", n, err)
	}
	db.View(ctx, func(v *engine.View) error {
		p, err := v.Get(b.Base + 35)
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := p.Entry(0); !ok || len(e) != 62 || p.DataStart() != 4034 {
			t.Errorf("slot 0 is %d bytes, dataStart %d; want 62, 4034", len(e), p.DataStart())
		}
		return nil
	})
	if got, ok, _ := find(t, db, b, exampleKey); !ok || string(got) != exampleJSON {
		t.Errorf("Find = %q, %v", got, ok)
	}
}

// T-IDX-02: the same key twice is refused, and the refused write changes nothing.
func TestInsertDuplicate(t *testing.T) {
	db, b := setup(t, 4096, 64)
	if _, err := insert(db, b, "42", `{"id":42,"v":1}`); err != nil {
		t.Fatal(err)
	}
	_, err := insert(db, b, "42", `{"id":"42","v":2}`)
	if code(err) != "DUPLICATE_KEY" {
		t.Fatalf("second insert: %v, want DUPLICATE_KEY", err)
	}
	if got, _, _ := find(t, db, b, "42"); string(got) != `{"id":42,"v":1}` {
		t.Errorf("record changed to %q", got)
	}
	if keys, _ := scanAll(t, db, b); len(keys) != 1 {
		t.Errorf("%d records, want 1", len(keys))
	}
}

// T-IDX-04: with a single bucket the chain grows page by page, and every
// record can still be found.
func TestChainGrows(t *testing.T) {
	db, b := setup(t, 512, 1)
	const count = 200
	for i := range count {
		key := fmt.Sprint("key-", i)
		if _, err := insert(db, b, key, fmt.Sprintf(`{"id":%q,"pad":"%s"}`, key, strings.Repeat("x", 40))); err != nil {
			t.Fatal(err)
		}
	}
	for i := range count {
		if _, ok, _ := find(t, db, b, fmt.Sprint("key-", i)); !ok {
			t.Fatalf("key-%d not found", i)
		}
	}
	keys, reads := scanAll(t, db, b)
	if len(keys) != count {
		t.Errorf("scan found %d records, want %d", len(keys), count)
	}
	// About 7 entries of ~70 bytes fit on a 512-byte page.
	if len(reads) < count/8 {
		t.Errorf("chain is only %d pages long", len(reads))
	}
}

// T-STO-10: the biggest entry that fits an empty page (pageSize - 26) is
// accepted; one byte more is 413 RECORD_TOO_LARGE.
func TestRecordSizeLimit(t *testing.T) {
	db, b := setup(t, 512, 1)
	payload := strings.Repeat("x", 512-26-10-1) // 10-byte entry head, 1-byte key
	n, err := insert(db, b, "a", payload)
	if err != nil || n != 512-26 {
		t.Fatalf("biggest record: %d, %v", n, err)
	}
	_, err = insert(db, b, "b", payload+"x")
	if code(err) != "RECORD_TOO_LARGE" {
		t.Errorf("one byte more: %v, want RECORD_TOO_LARGE", err)
	}
	if e, ok := errors.AsType[*util.Error](err); !ok || e.Status != 413 {
		t.Errorf("status: %v, want 413", err)
	}
}
