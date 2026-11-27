package engine

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/util/faultpoint"
	"github.com/edva-code/TrafiK/internal/wal"
)

// Tx is a write in progress. It's only valid inside the Update call.
//
// Nothing it does is seen by anyone else until it commits. It keeps its own
// copy of the header and of every page it changes (the "working set").
// Pages are never changed in place: Writable hands out a copy. That way, if
// the write fails, we just forget the copies.
type Tx struct {
	db       *DB
	hdr      storage.Header           // our copy; becomes the real header on commit
	pages    map[uint32]*storage.Page // pages this write changed or added
	hdrDirty bool                     // hdr changed, so page 0 must be written too
	alloced  bool                     // Alloc was called (PreformatRun must come before)
	onCommit []func()
}

func newTx(db *DB) *Tx {
	return &Tx{
		db:    db,
		hdr:   db.pager.Header(),
		pages: make(map[uint32]*storage.Page),
	}
}

// Get returns page id as this write sees it: our copy if we changed it,
// otherwise the committed page.
func (tx *Tx) Get(id uint32) (*storage.Page, error) {
	if p, ok := tx.pages[id]; ok {
		return p, nil
	}
	return tx.db.pager.Get(id)
}

// Writable returns a copy of page id that this write may change.
func (tx *Tx) Writable(id uint32) (*storage.Page, error) {
	if id == 0 {
		// Page 0 is built from the header at commit; change tx.hdr instead.
		return nil, util.ErrInternal("page 0 is the header and can't be changed directly")
	}
	if p, ok := tx.pages[id]; ok {
		return p, nil
	}
	p, err := tx.db.pager.Get(id)
	if err != nil {
		return nil, err
	}
	p = p.Clone()
	tx.pages[id] = p
	return p, nil
}

// Alloc adds a new empty page at the end of the database.
func (tx *Tx) Alloc(pageType uint8) (*storage.Page, error) {
	if tx.hdr.PageCount == math.MaxUint32 {
		return nil, util.ErrLimitReached("the database has reached its maximum number of pages")
	}
	id := tx.hdr.PageCount
	tx.hdr.PageCount++
	tx.hdrDirty = true
	tx.alloced = true

	p := storage.NewPage(id, pageType, tx.hdr.PageSize)
	tx.pages[id] = p
	return p, nil
}

// PreformatRun writes n empty pages straight to the file, after the current
// last page, and returns the first one's id.
//
// They skip the working set because there can be millions of them. They're
// safe to write early: until this write commits, they sit past the end of
// the database and nothing reads them. If we crash first, they're just
// overwritten later.
func (tx *Tx) PreformatRun(n uint32, pageType uint8) (uint32, error) {
	if tx.alloced {
		// Alloc'd pages would get the same ids as the run.
		return 0, util.ErrInternal("PreformatRun must come before Alloc in the same write")
	}
	base := tx.hdr.PageCount
	if uint64(base)+uint64(n) > math.MaxUint32 {
		return 0, util.ErrLimitReached(fmt.Sprintf("%d more pages would not fit in the database", n))
	}
	if err := tx.db.pager.Preformat(base, n, pageType); err != nil {
		return 0, err
	}
	if !tx.db.opts.NoSync {
		if err := tx.db.pager.Sync(); err != nil {
			return 0, err
		}
	}
	faultpoint.Hit("create.after-preformat")

	tx.hdr.PageCount += n
	tx.hdrDirty = true
	return base, nil
}

// OnCommit runs fn once this write has committed. Used to update things
// kept in memory (like the list of collections) only when the write worked.
func (tx *Tx) OnCommit(fn func()) {
	tx.onCommit = append(tx.onCommit, fn)
}

// commit makes the write's changes the real ones.
func (tx *Tx) commit() error {
	if len(tx.pages) == 0 && !tx.hdrDirty {
		return nil // nothing changed
	}

	// Seal every page, so each carries its own checksum. Sorted by id just
	// so the order is always the same.
	pages := make([]*storage.Page, 0, len(tx.pages)+1)
	for _, id := range slices.Sorted(maps.Keys(tx.pages)) {
		p := tx.pages[id]
		p.Seal()
		pages = append(pages, p)
	}
	if tx.hdrDirty {
		pages = append(pages, &storage.Page{ID: 0, Buf: tx.hdr.Encode()})
	}

	// Write the pages to the log and flush it. Only after that is the write
	// safe from a crash, so only then may anyone see it.
	images := make([]wal.Image, len(pages))
	for i, p := range pages {
		images[i] = wal.Image{ID: p.ID, Buf: p.Buf}
	}
	faultpoint.Hit("tx.before-wal")
	last, err := tx.db.log.Append(tx.db.nextLSN, images)
	if errors.Is(err, wal.ErrFatal) {
		fatal("could not undo a failed log write", err)
	}
	if err != nil {
		return err // undone: the log is as it was, so we can carry on
	}
	if err := tx.db.log.Sync(); err != nil {
		// We can't tell what reached the disk, so we can't carry on safely.
		fatal("could not flush the log", err)
	}
	tx.db.nextLSN = last + 1

	tx.db.pager.Publish(pages, tx.hdr)
	for _, fn := range tx.onCommit {
		fn()
	}
	faultpoint.Hit("tx.after-publish")
	return nil
}

// A Tx can be handed to anything that writes pages.
var _ storage.Tx = (*Tx)(nil)
