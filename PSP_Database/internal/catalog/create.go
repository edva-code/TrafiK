package catalog

import (
	"fmt"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Create adds a new collection as part of the write tx. An empty
// primaryField or a bucketCount of 0 means the default.
//
// The catalog in memory only changes once tx commits, so a failed write
// leaves it as it was.
func (cat *Catalog) Create(tx storage.Tx, name, primaryField string, bucketCount uint32) (Collection, error) {
	if primaryField == "" {
		primaryField = DefaultPrimaryField
	}
	if bucketCount == 0 {
		bucketCount = DefaultBucketCount
	}
	if err := ValidateName(name); err != nil {
		return Collection{}, err
	}
	if err := ValidatePrimaryField(primaryField); err != nil {
		return Collection{}, err
	}
	if err := ValidateBucketCount(int64(bucketCount)); err != nil {
		return Collection{}, err
	}
	if cat.byName[name] != nil {
		return Collection{}, util.ErrAlreadyExists(fmt.Sprintf("collection %q", name))
	}
	if len(cat.byName) >= MaxCollections {
		return Collection{}, util.ErrLimitReached(fmt.Sprintf("there can be at most %d collections", MaxCollections))
	}

	c := Collection{ID: cat.freeID(), Name: name, PrimaryField: primaryField, BucketCount: bucketCount}

	// The empty bucket pages go straight to the file; there may be millions.
	base, err := tx.PreformatRun(bucketCount, storage.TypeBucket)
	if err != nil {
		return Collection{}, err
	}
	c.BucketBase = base

	coll, err := encodeCollection(c)
	if err != nil {
		return Collection{}, err
	}
	idx, err := encodeIndex(c)
	if err != nil {
		return Collection{}, err
	}
	tail := cat.tail
	if c.collPage, err = addRecord(tx, &tail, coll); err != nil {
		return Collection{}, err
	}
	if c.idxPage, err = addRecord(tx, &tail, idx); err != nil {
		return Collection{}, err
	}

	tx.OnCommit(func() {
		cat.byName[name] = &c
		cat.tail = tail
	})
	return c, nil
}

// addRecord puts rec on the last catalog page. If it's full, a new catalog
// page is added and linked after it, and becomes the last one. It returns
// the page the record went on.
func addRecord(tx storage.Tx, tail *uint32, rec []byte) (uint32, error) {
	p, err := tx.Writable(*tail)
	if err != nil {
		return 0, err
	}
	if !p.Fits(len(rec)) {
		next, err := tx.Alloc(storage.TypeCatalog)
		if err != nil {
			return 0, err
		}
		p.SetOverflowNext(next.ID)
		p = next
		*tail = next.ID
	}
	if _, err := p.Insert(rec); err != nil {
		return 0, err
	}
	return p.ID, nil
}

// freeID returns the lowest id no collection uses. Ids of dropped
// collections get reused, so they never run out.
func (cat *Catalog) freeID() uint16 {
	used := map[uint16]bool{}
	for _, c := range cat.byName {
		used[c.ID] = true
	}
	id := uint16(0)
	for used[id] {
		id++
	}
	return id
}
