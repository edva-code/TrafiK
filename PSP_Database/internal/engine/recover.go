package engine

import (
	"log/slog"
	"time"

	"github.com/edva-code/TrafiK/internal/wal"
)

// replay repairs the database after a crash: every complete write in the
// log is copied into the file. Writes that never finished are left out.
//
// Doing it twice is harmless, since each log entry is a whole page: if we
// crash half way, the next start just does it again.
func (db *DB) replay() error {
	start := time.Now()
	h := db.pager.Header()
	res, err := wal.Replay(db.path+".wal", h.PageSize, h.LastCheckpoint, db.pager.WritePage)
	if err != nil {
		return err
	}
	db.syncFile()

	// The log may have held a newer page 0 (with more pages, say), so read
	// the header again from the file.
	if err := db.pager.ReloadHeader(); err != nil {
		return err
	}
	h = db.pager.Header()
	if res.LastLSN > h.LastCheckpoint {
		// Everything up to here is in the file now.
		h.LastCheckpoint = res.LastLSN
		if err := db.pager.WriteHeader(h); err != nil {
			return err
		}
		db.syncFile()
	}

	slog.Info("recovery", "replayed", res.Replayed, "skipped", res.Skipped,
		"discarded", res.Discarded, "ms", time.Since(start).Milliseconds())
	return nil
}
