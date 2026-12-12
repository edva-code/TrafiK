package engine

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/edva-code/TrafiK/internal/catalog"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/util/faultpoint"
	"github.com/edva-code/TrafiK/internal/wal"
)

// Options are the settings for opening a database.
type Options struct {
	PageSize        uint32        // only used when the database is created; 0 = default
	CheckpointBytes int64         // log size that triggers a checkpoint; 0 = default
	DemoReadDelay   time.Duration // add a delay to reads; tests only
	SerializeReads  bool          // take the write lock for reads; tests only
	NoSync          bool          // skip flushing to disk; for fast tests only
	Hooks           *wal.Hooks    // make log writes fail; tests only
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
	catalog *catalog.Catalog // the collections; changes only when a write commits
	nextLSN uint64           // number for the next log entry
	opts    Options
	ready   atomic.Bool // false while the database is still starting up

	readersActive atomic.Int64
	readersMax    atomic.Int64
	onReadLocked  func() // tests only: runs inside every read, after the lock is taken
}

// Open opens (or creates) the database at path. It only locks the file and
// checks its header: call Recover next to make it ready to use.
func Open(path string, o Options) (*DB, error) {
	pager, err := storage.Open(path, o.PageSize)
	if err != nil {
		return nil, err
	}
	if o.CheckpointBytes == 0 {
		o.CheckpointBytes = DefaultCheckpointBytes
	}
	return &DB{path: path, pager: pager, opts: o}, nil
}

// Recover gets the database ready. If the last run crashed, it first
// repairs the file from the log. Then it starts a fresh log and marks the
// database as in use. Until it's done, reads and writes are refused.
func (db *DB) Recover(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	h := db.pager.Header()
	if !h.CleanShutdown {
		if err := db.replay(); err != nil {
			return err
		}
		h = db.pager.Header()
	}

	// After a clean close there's normally no log; if one was left behind
	// anyway, everything in it is already in the file. Create replaces it.
	faultpoint.Hit("open.before-wal-create")
	log, err := wal.Create(db.path+".wal", h.PageSize, wal.Options{NoSync: db.opts.NoSync, Hooks: db.opts.Hooks})
	if err != nil {
		return err
	}
	db.log = log

	// Mark the database as in use. Only Close sets the flag back, so if
	// we find it unset at the next start, we know we crashed.
	h.CleanShutdown = false
	if err := db.pager.WriteHeader(h); err != nil {
		return err
	}
	db.syncFile()

	cat, err := catalog.Load(&View{db: db}, h.CatalogRoot)
	if err != nil {
		return err
	}
	db.catalog = cat

	db.nextLSN = h.LastCheckpoint + 1
	db.ready.Store(true)
	return nil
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

// check says whether a request may start.
func (db *DB) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !db.Ready() {
		return util.ErrRecovering()
	}
	return nil
}

// View runs fn as a read. Other reads may run at the same time unless
// SerializeReads is set; writes wait.
func (db *DB) View(ctx context.Context, fn func(v *View) error) error {
	if err := db.check(ctx); err != nil {
		return err
	}
	if db.opts.SerializeReads {
		db.mu.Lock()
		defer db.mu.Unlock()
	} else {
		db.mu.RLock()
		defer db.mu.RUnlock() // deferred, so a panic in fn still unlocks
	}
	active := db.readersActive.Add(1)
	defer db.readersActive.Add(-1)
	for max := db.readersMax.Load(); active > max; max = db.readersMax.Load() {
		if db.readersMax.CompareAndSwap(max, active) {
			break
		}
	}
	if db.onReadLocked != nil {
		db.onReadLocked()
	}
	if delay := db.opts.DemoReadDelay; delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fn(&View{db: db})
}

// Update runs fn as a write, with nothing else running. If fn returns nil
// its changes are committed; if it returns an error (or panics) they are
// thrown away and the database is exactly as before.
func (db *DB) Update(ctx context.Context, fn func(tx *Tx) error) error {
	if err := db.check(ctx); err != nil {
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
	var err error
	if db.log != nil { // nothing to shut down if Recover never ran
		err = db.shutdown()
	}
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
