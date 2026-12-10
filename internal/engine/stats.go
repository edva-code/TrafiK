package engine

import (
	"context"

	"github.com/edva-code/TrafiK/internal/index"
	"github.com/edva-code/TrafiK/internal/storage"
)

// Stats is a consistent snapshot of database and collection usage.
type Stats struct {
	PageSize          uint32
	PageCount         uint32
	CheckpointPending bool
	ReadersActive     int64
	ReadersMax        int64
	Collections       []CollectionStats
}

// CollectionStats describes usage by one collection.
type CollectionStats struct {
	Name       string
	Records    uint64
	Pages      uint64
	Tombstones uint64
	LoadFactor float64
}

// Stats returns database usage while holding a read lock.
func (db *DB) Stats(ctx context.Context) (Stats, error) {
	var stats Stats
	err := db.View(ctx, func(v *View) error {
		header := v.Header()
		stats.PageSize = header.PageSize
		stats.PageCount = header.PageCount
		stats.CheckpointPending = db.pager.DirtyCount() > 0
		stats.ReadersActive = db.readersActive.Load()
		stats.ReadersMax = db.readersMax.Load()
		collections := db.catalog.List()
		stats.Collections = make([]CollectionStats, 0, len(collections))
		for _, c := range collections {
			pages, tombstones, err := index.CountPages(v, buckets(c))
			if err != nil {
				return err
			}
			stats.Collections = append(stats.Collections, CollectionStats{
				Name:       c.Name,
				Records:    c.RecordCount,
				Pages:      pages,
				Tombstones: tombstones,
				LoadFactor: float64(c.EntryBytes) /
					(float64(c.BucketCount) * float64(header.PageSize-storage.PageHeaderSize)),
			})
		}
		return nil
	})
	return stats, err
}
