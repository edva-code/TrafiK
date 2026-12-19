package engine

import (
	"context"

	"github.com/edva-code/TrafiK/internal/catalog"
)

// CreateCollection adds a collection. An empty primaryField or a
// bucketCount of 0 means the default.
func (db *DB) CreateCollection(ctx context.Context, name, primaryField string, bucketCount uint32) (catalog.Collection, error) {
	var c catalog.Collection
	err := db.Update(ctx, func(tx *Tx) error {
		var err error
		c, err = db.catalog.Create(tx, name, primaryField, bucketCount)
		return err
	})
	return c, err
}

// DropCollection removes a collection.
func (db *DB) DropCollection(ctx context.Context, name string) error {
	return db.Update(ctx, func(tx *Tx) error {
		return db.catalog.Drop(tx, name)
	})
}

// ListCollections returns every collection, sorted by name.
func (db *DB) ListCollections(ctx context.Context) ([]catalog.Collection, error) {
	var list []catalog.Collection
	err := db.View(ctx, func(v *View) error {
		list = db.catalog.List()
		return nil
	})
	return list, err
}

// Collection finds a collection by name, as this read sees it.
func (v *View) Collection(name string) (catalog.Collection, error) {
	return v.db.catalog.Lookup(name)
}

// Collection finds a collection by name, as this write sees it.
func (tx *Tx) Collection(name string) (catalog.Collection, error) {
	return tx.db.catalog.Lookup(name)
}
