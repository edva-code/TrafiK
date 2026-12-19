package engine

import (
	"bytes"
	"context"

	"github.com/edva-code/TrafiK/internal/catalog"
	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/util"
)

// buckets says where a collection's records live.
func buckets(c catalog.Collection) index.Buckets {
	return index.Buckets{Base: c.BucketBase, Count: c.BucketCount}
}

// Insert adds a record to a collection.
func (db *DB) Insert(ctx context.Context, name string, rec codec.Record) error {
	return db.Update(ctx, func(tx *Tx) error {
		return tx.Insert(name, rec)
	})
}

// Get returns the record stored under key in a collection.
func (db *DB) Get(ctx context.Context, name, key string) ([]byte, error) {
	var rec []byte
	err := db.View(ctx, func(v *View) error {
		var err error
		rec, err = v.Record(name, key)
		return err
	})
	return rec, err
}

// Replace swaps the stored record that has the same key as rec for rec.
func (db *DB) Replace(ctx context.Context, name string, rec codec.Record) error {
	return db.Update(ctx, func(tx *Tx) error {
		return tx.Replace(name, rec)
	})
}

// Delete removes the record stored under key in a collection.
func (db *DB) Delete(ctx context.Context, name, key string) error {
	return db.Update(ctx, func(tx *Tx) error {
		return tx.Delete(name, key)
	})
}

// keyOf finds the collection and the key of a record headed for it. The
// key is the record's primary field.
func (tx *Tx) keyOf(name string, rec codec.Record) (catalog.Collection, string, error) {
	c, err := tx.Collection(name)
	if err != nil {
		return c, "", err
	}
	key, err := codec.PrimaryKey(rec, c.PrimaryField)
	return c, key, err
}

// The writes below change the collection's counters in the same write as
// the records, so the counters always match the records.

// Insert adds a record as part of this write.
func (tx *Tx) Insert(name string, rec codec.Record) error {
	c, key, err := tx.keyOf(name, rec)
	if err != nil {
		return err
	}
	n, err := index.Insert(tx, buckets(c), key, rec.Raw)
	if err != nil {
		return err
	}
	return tx.db.catalog.AddCounts(tx, name, 1, int64(n))
}

// Replace swaps a record for rec as part of this write.
func (tx *Tx) Replace(name string, rec codec.Record) error {
	c, key, err := tx.keyOf(name, rec)
	if err != nil {
		return err
	}
	d, err := index.Replace(tx, buckets(c), key, rec.Raw)
	if err != nil {
		return err
	}
	return tx.db.catalog.AddCounts(tx, name, 0, int64(d))
}

// Delete removes a record as part of this write.
func (tx *Tx) Delete(name, key string) error {
	c, err := tx.Collection(name)
	if err != nil {
		return err
	}
	n, err := index.Delete(tx, buckets(c), key)
	if err != nil {
		return err
	}
	return tx.db.catalog.AddCounts(tx, name, -1, -int64(n))
}

// Record returns the record stored under key, as this read sees it. The
// bytes are a copy, so they can be kept after the read ends.
func (v *View) Record(name, key string) ([]byte, error) {
	c, err := v.Collection(name)
	if err != nil {
		return nil, err
	}
	rec, ok, err := index.Find(v, buckets(c), key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, util.ErrNoRecord(key)
	}
	return bytes.Clone(rec), nil
}
