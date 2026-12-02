package index_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/storage/storagetest"
)

// scanAll returns the keys ScanAll gives, in order, and the pages it read.
func scanAll(t *testing.T, db *engine.DB, b index.Buckets) ([]string, []uint32) {
	t.Helper()
	var keys []string
	var reads []uint32
	err := db.View(ctx, func(v *engine.View) error {
		tr := &storagetest.Tracer{Src: v}
		err := index.ScanAll(tr, b, func(e codec.Entry) error {
			keys = append(keys, e.Key)
			return nil
		})
		reads = tr.Reads
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return keys, reads
}

// Records come back bucket by bucket, then along the chain, then in slot
// order, and every page of the collection is read once.
func TestScanOrder(t *testing.T) {
	db, b := setup(t, 4096, 4)
	var over uint32
	err := db.Update(ctx, func(tx *engine.Tx) error {
		p, err := tx.Alloc(storage.TypeOverflow)
		if err != nil {
			return err
		}
		over = p.ID
		first, err := tx.Writable(b.Base + 1)
		if err != nil {
			return err
		}
		first.SetOverflowNext(over)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The index would put these keys elsewhere; the scan doesn't care.
	place(t, db, over, "e", `{}`)
	place(t, db, b.Base+3, "f", `{}`)
	place(t, db, b.Base+1, "c", `{}`)
	place(t, db, b.Base+1, "d", `{}`)
	place(t, db, b.Base, "a", `{}`)
	place(t, db, b.Base, "b", `{}`)

	keys, reads := scanAll(t, db, b)
	if want := []string{"a", "b", "c", "d", "e", "f"}; !slices.Equal(keys, want) {
		t.Errorf("keys %v, want %v", keys, want)
	}
	if want := []uint32{b.Base, b.Base + 1, over, b.Base + 2, b.Base + 3}; !slices.Equal(reads, want) {
		t.Errorf("read pages %v, want %v", reads, want)
	}
}

// An error from fn stops the scan and comes back out.
func TestScanStops(t *testing.T) {
	db, b := setup(t, 4096, 4)
	place(t, db, b.Base, "a", `{}`)
	place(t, db, b.Base+2, "b", `{}`)

	stop := errors.New("stop")
	seen := 0
	err := db.View(ctx, func(v *engine.View) error {
		return index.ScanAll(v, b, func(codec.Entry) error {
			seen++
			return stop
		})
	})
	if err != stop || seen != 1 {
		t.Errorf("err %v after %d records, want stop after 1", err, seen)
	}
}
