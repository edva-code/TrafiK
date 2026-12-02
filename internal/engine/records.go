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

// Insert adds a record as part of this write. Its key is the record's
// primary field. The collection's counters change in the same write, so
// they always match the records.
func (tx *Tx) Insert(name string, rec codec.Record) error {
	c, err := tx.Collection(name)
	if err != nil {
		return err
	}
	key, err := codec.PrimaryKey(rec, c.PrimaryField)
	if err != nil {
		return err
	}
	n, err := index.Insert(tx, buckets(c), key, rec.Raw)
	if err != nil {
		return err
	}
	return tx.db.catalog.AddCounts(tx, name, 1, int64(n))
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
