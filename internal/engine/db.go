package engine

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/util/faultpoint"
	"github.com/edva-code/TrafiK/internal/wal"
)

// Options are the settings for opening a database.
type Options struct {
	PageSize        uint32     // only used when the database is created; 0 = default
	CheckpointBytes int64      // log size that triggers a checkpoint; 0 = default
	NoSync          bool       // skip flushing to disk; for fast tests only
	Hooks           *wal.Hooks // make log writes fail; tests only
}

// DB is an open database.
//
// One lock guards everything: many reads may hold it at once, but a write
// holds it alone. The lock is only taken inside View and Update, so nobody
// can forget to release it.
type DB struct {
	mu      sync.RWMutex
	path    string
	pager   *storage.Pager
	log     *wal.Log
	nextLSN uint64 // number for the next log entry
	opts    Options
	ready   atomic.Bool // false while the database is still starting up
}

// Open opens (or creates) the database at path.
func Open(path string, o Options) (*DB, error) {
	pager, err := storage.Open(path, o.PageSize)
	if err != nil {
		return nil, err
	}
	// Start with an empty log next to the database. Reading back an old
	// log after a crash comes later, with recovery.
	log, err := wal.Create(path+".wal", pager.Header().PageSize, wal.Options{NoSync: o.NoSync, Hooks: o.Hooks})
	if err != nil {
		pager.Close()
		return nil, err
	}
	if o.CheckpointBytes == 0 {
		o.CheckpointBytes = DefaultCheckpointBytes
	}
	db := &DB{path: path, pager: pager, log: log, opts: o}
	db.nextLSN = pager.Header().LastCheckpoint + 1

	// Mark the database as in use. Only Close sets the flag back, so if
	// we find it unset at the next start, we know we crashed.
	h := pager.Header()
	h.CleanShutdown = false
	if err := pager.WriteHeader(h); err != nil {
		db.Close()
		return nil, err
	}
	db.syncFile()

	db.ready.Store(true)
	return db, nil
}

// fatal stops the program. It's used when the disk fails in a way we can't
// undo: carrying on could lose or mix up data. Nothing that was confirmed
// is lost, because the next start repairs the database from the log.
func fatal(msg string, err error) {
	slog.Error(msg+"; stopping, restart to recover", "err", err)
	os.Exit(1)
}

// Ready reports whether the database has finished starting up.
func (db *DB) Ready() bool { return db.ready.Load() }

// View runs fn as a read. Other reads may run at the same time; writes wait.
func (db *DB) View(ctx context.Context, fn func(v *View) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.mu.RLock()
	defer db.mu.RUnlock() // deferred, so a panic in fn still unlocks
	return fn(&View{db: db})
}

// Update runs fn as a write, with nothing else running. If fn returns nil
// its changes are committed; if it returns an error (or panics) they are
// thrown away and the database is exactly as before.
func (db *DB) Update(ctx context.Context, fn func(tx *Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.mu.Lock()
	defer db.mu.Unlock()

	tx := newTx(db)
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.commit(); err != nil {
		return err
	}
	if db.log.Size() >= db.opts.CheckpointBytes {
		db.checkpoint()
	}
	return nil
}

// Close closes the database. Waits for running reads and writes to finish.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.pager == nil {
		return nil // already closed
	}
	err := db.shutdown()
	err = errors.Join(err, db.pager.Close()) // also releases the file lock
	db.pager = nil
	db.ready.Store(false)
	return err
}

// shutdown leaves the database as a single, complete file: everything is
// written into it, it's marked as cleanly closed, and the log is deleted.
func (db *DB) shutdown() error {
	db.checkpoint()
	faultpoint.Hit("close.before-clean-flag")

	h := db.pager.Header()
	h.CleanShutdown = true
	if err := db.pager.WriteHeader(h); err != nil {
		return err
	}
	db.syncFile()

	if err := db.log.Close(); err != nil {
		return err
	}
	if err := os.Remove(db.path + ".wal"); err != nil {
		return err
	}
	return util.SyncDir(filepath.Dir(db.path))
}

// View is a read in progress. It's only valid inside the View call.
type View struct {
	db *DB
}

// Get returns page id. Don't change it.
func (v *View) Get(id uint32) (*storage.Page, error) {
	return v.db.pager.Get(id)
}

// Header returns the database header as of this read.
func (v *View) Header() storage.Header {
	return v.db.pager.Header()
}

// View can be handed to anything that just reads pages.
var _ storage.PageSource = (*View)(nil)
