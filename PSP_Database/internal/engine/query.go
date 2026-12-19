package engine

import (
	"context"
	"fmt"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Selector is what a query has to give the engine: which buckets to read
// (nil for all) and whether a record matches. The query package provides
// it, so the engine doesn't need to know the query language.
type Selector interface {
	Plan(primaryField string, bucketCount uint32) (buckets []uint32, plan string)
	Match(payload []byte) (bool, error)
}

// QueryResult is one page of a query's matches.
type QueryResult struct {
	Total   int      // how many records match in all
	Plan    string   // "primary-index" or "full-scan"
	Records [][]byte // the matches from offset on, at most limit of them
}

// MaxLimit is the most records one query may return.
const MaxLimit = 10000

// Query returns the records of a collection that match s, skipping the
// first offset matches and returning at most limit.
//
// Records come in bucket order, then chain order, then slot order, so the
// same query on an unchanged collection always pages the same way.
// Records point into published pages, which never change, so they stay
// valid after the read ends; don't change them.
func (db *DB) Query(ctx context.Context, name string, s Selector, offset, limit int) (QueryResult, error) {
	if limit < 1 || limit > MaxLimit {
		return QueryResult{}, util.ErrInvalidParameter(fmt.Sprintf("limit must be between 1 and %d", MaxLimit))
	}
	if offset < 0 {
		return QueryResult{}, util.ErrInvalidParameter("offset must not be negative")
	}

	var res QueryResult
	err := db.View(ctx, func(v *View) error {
		c, err := v.Collection(name)
		if err != nil {
			return err
		}
		// Planned under the lock, so the collection can't change under us.
		list, plan := s.Plan(c.PrimaryField, c.BucketCount)
		res.Plan = plan
		src := &ctxSource{ctx: ctx, src: v}
		return eachBucket(list, c.BucketCount, func(bucket uint32) error {
			return index.ScanBucket(src, buckets(c), bucket, func(e codec.Entry) error {
				ok, err := s.Match(e.Payload)
				if err != nil || !ok {
					return err
				}
				if res.Total >= offset && res.Total < offset+limit {
					res.Records = append(res.Records, e.Payload)
				}
				res.Total++
				return nil
			})
		})
	})
	if err != nil {
		return QueryResult{}, err
	}
	return res, nil
}

// DeleteWhere deletes every record of a collection that matches s and
// returns how many it deleted. It's all one write: if anything fails,
// nothing is deleted. The matches are found inside the write, so no other
// write can change them in between.
func (db *DB) DeleteWhere(ctx context.Context, name string, s Selector) (int, error) {
	deleted := 0
	err := db.Update(ctx, func(tx *Tx) error {
		c, err := tx.Collection(name)
		if err != nil {
			return err
		}
		list, _ := s.Plan(c.PrimaryField, c.BucketCount)
		size := 0
		err = eachBucket(list, c.BucketCount, func(bucket uint32) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, sz, err := index.DeleteMatching(tx, buckets(c), bucket, s.Match)
			deleted += n
			size += sz
			return err
		})
		if err != nil || deleted == 0 {
			return err
		}
		return tx.db.catalog.AddCounts(tx, name, -int64(deleted), -int64(size))
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// eachBucket calls fn for each bucket in list, or for every bucket if
// list is nil.
func eachBucket(list []uint32, count uint32, fn func(bucket uint32) error) error {
	if list == nil {
		for b := range count {
			if err := fn(b); err != nil {
				return err
			}
		}
		return nil
	}
	for _, b := range list {
		if err := fn(b); err != nil {
			return err
		}
	}
	return nil
}

// ctxSource reads pages from src, and every 64 pages checks whether the
// request was cancelled, so a long scan stops soon after the client goes.
type ctxSource struct {
	ctx   context.Context
	src   storage.PageSource
	reads int
}

func (c *ctxSource) Get(id uint32) (*storage.Page, error) {
	c.reads++
	if c.reads%64 == 0 {
		if err := c.ctx.Err(); err != nil {
			return nil, err
		}
	}
	return c.src.Get(id)
}
