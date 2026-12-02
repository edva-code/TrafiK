package index

import (
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Delete removes the record stored under key, as part of the write tx, and
// returns the size of its entry (to take off entryBytes). No such record
// gives 404 NO_RECORD.
//
// The entry is only marked as deleted; the page is compacted once most of
// it is deleted. An overflow page left empty is taken out of the chain.
// The bucket page always stays, because the chain starts there.
func Delete(tx storage.Tx, b Buckets, key string) (int, error) {
	hash := util.FNV1a64([]byte(key))
	var prev, at uint32 // the page holding the record, and the one before it
	slot := -1
	err := chain(tx, b.page(hash), func(p *storage.Page) (bool, error) {
		s, _, err := findIn(p, hash, key)
		if s >= 0 {
			at, slot = p.ID, s
		} else {
			prev = p.ID
		}
		return s >= 0, err
	})
	if err != nil {
		return 0, err
	}
	if slot < 0 {
		return 0, util.ErrNoRecord(key)
	}

	p, err := tx.Writable(at)
	if err != nil {
		return 0, err
	}
	entry, _ := p.Entry(slot)
	n := len(entry)
	p.Delete(slot)
	if p.NeedsCompaction() {
		p.Compact()
	}

	empty := p.SlotCount() == p.TombstoneCount()
	if p.PageType() == storage.TypeOverflow && empty {
		// Point the page before it past it. The page itself is simply no
		// longer used: we don't keep a list of free pages.
		pp, err := tx.Writable(prev)
		if err != nil {
			return 0, err
		}
		pp.SetOverflowNext(p.OverflowNext())
	}
	return n, nil
}

// Replace swaps the record stored under key for a new one, as part of the
// write tx. It returns how much bigger the new entry is (negative if it's
// smaller). No such record gives 404 NO_RECORD.
//
// Both happen in the same write, so a crash leaves either the old record
// or the new one, never both and never neither.
func Replace(tx storage.Tx, b Buckets, key string, payload []byte) (int, error) {
	old, err := Delete(tx, b, key)
	if err != nil {
		return 0, err
	}
	n, err := Insert(tx, b, key, payload)
	if err != nil {
		return 0, err
	}
	return n - old, nil
}
