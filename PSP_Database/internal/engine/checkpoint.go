package engine

import "github.com/edva-code/TrafiK/internal/util/faultpoint"

// DefaultCheckpointBytes is how big the log may grow before its pages are
// written into the database file.
const DefaultCheckpointBytes = 16 << 20

// checkpoint writes every changed page into the database file, then empties
// the log. Call it while holding the write lock.
//
// The order matters: the log is only emptied once the pages are safely on
// the disk, so if we crash anywhere in between, the log still has
// everything and the next start repairs it. If any step fails we stop the
// program for the same reason.
func (db *DB) checkpoint() {
	if err := db.pager.WriteDirty(); err != nil {
		fatal("checkpoint: could not write pages", err)
	}
	db.syncFile()
	faultpoint.Hit("ckpt.after-data-sync")

	// The header goes last: it says up to where the log is now in the file.
	h := db.pager.Header()
	h.LastCheckpoint = db.nextLSN - 1
	if err := db.pager.WriteHeader(h); err != nil {
		fatal("checkpoint: could not write the header", err)
	}
	db.syncFile()

	if err := db.log.Reset(); err != nil {
		fatal("checkpoint: could not empty the log", err)
	}
	faultpoint.Hit("ckpt.after-truncate")
	db.pager.ClearDirty()
}

// syncFile flushes the database file to the disk, or stops the program if
// that fails.
func (db *DB) syncFile() {
	if db.opts.NoSync {
		return
	}
	if err := db.pager.Sync(); err != nil {
		fatal("could not flush the database file", err)
	}
}
