package index

import (
	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Delete removes the record stored under key, as part of the write tx, and
// returns the size of its entry (to take off entryBytes). No such record
// gives 404 NO_RECORD.
//
// The page is then tidied up as removeSlots describes.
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

	n, _, err := removeSlots(tx, at, prev, []int{slot})
	return n, err
}

// DeleteMatching deletes every record in one bucket for which match says
// yes, as part of the write tx. It returns how many it deleted and the
// total size of their entries.
//
// It goes page by page: all the matches on a page are deleted together,
// and then the page is tidied up once.
func DeleteMatching(tx storage.Tx, b Buckets, bucket uint32, match func(payload []byte) (bool, error)) (count, size int, err error) {
	var prev uint32 // the page before this one that is still in the chain
	err = chain(tx, b.Base+bucket, func(p *storage.Page) (bool, error) {
		var slots []int
		err := p.Iterate(func(slot int, raw []byte) error {
			e, err := codec.DecodeEntry(raw)
			if err != nil {
				return err
			}
			ok, err := match(e.Payload)
			if ok {
				slots = append(slots, slot)
			}
			return err
		})
		if err != nil {
			return true, err
		}

		unlinked := false
		if len(slots) > 0 {
			n, gone, err := removeSlots(tx, p.ID, prev, slots)
			if err != nil {
				return true, err
			}
			count += len(slots)
			size += n
			unlinked = gone
		}
		if !unlinked {
			prev = p.ID
		}
		return false, nil
	})
	return count, size, err
}

// removeSlots deletes some entries from page id and returns their total
// size. The page is compacted once most of it is deleted. If it's an
// overflow page left empty, it's taken out of the chain (unlinked is true):
// prev, the page before it, is pointed past it. The bucket page always
// stays, because the chain starts there.
func removeSlots(tx storage.Tx, id, prev uint32, slots []int) (size int, unlinked bool, err error) {
	p, err := tx.Writable(id)
	if err != nil {
		return 0, false, err
	}
	for _, s := range slots {
		entry, _ := p.Entry(s)
		size += len(entry)
		p.Delete(s)
	}
	if p.NeedsCompaction() {
		p.Compact()
	}

	empty := p.SlotCount() == p.TombstoneCount()
	if p.PageType() != storage.TypeOverflow || !empty {
		return size, false, nil
	}
	// The page itself is simply no longer used: we don't keep a list of
	// free pages.
	pp, err := tx.Writable(prev)
	if err != nil {
		return 0, false, err
	}
	pp.SetOverflowNext(p.OverflowNext())
	return size, true, nil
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
