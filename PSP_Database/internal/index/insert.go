package index

import (
	"fmt"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Insert adds a record under key, as part of the write tx. It returns the
// size of the new entry, which the caller adds to the collection's
// entryBytes counter.
//
// It walks the whole chain, both to make sure the key isn't there already
// and to find the first page with room. If no page has room, a new
// overflow page is added to the end of the chain.
func Insert(tx storage.Tx, b Buckets, key string, payload []byte) (int, error) {
	hash := util.FNV1a64([]byte(key))
	first := b.page(hash)
	entry := codec.EncodeEntry(key, payload)
	n := len(entry)

	p, err := tx.Get(first)
	if err != nil {
		return 0, err
	}
	if limit := codec.MaxEntry(uint32(len(p.Buf))); n > limit {
		return 0, util.ErrRecordTooLarge(fmt.Sprintf("the record takes %d bytes, the limit is %d", n, limit))
	}

	var target, last uint32 // first page with room, and the chain's last page
	err = chain(tx, first, func(p *storage.Page) (bool, error) {
		slot, _, err := findIn(p, hash, key)
		if err != nil {
			return true, err
		}
		if slot >= 0 {
			return true, util.ErrDuplicateKey(key)
		}
		if target == 0 && p.FitsAfterCompact(n) {
			target = p.ID
		}
		last = p.ID
		return false, nil
	})
	if err != nil {
		return 0, err
	}

	if target == 0 {
		// Every page is full: start a new one and link it from the last.
		np, err := tx.Alloc(storage.TypeOverflow)
		if err != nil {
			return 0, err
		}
		lp, err := tx.Writable(last)
		if err != nil {
			return 0, err
		}
		lp.SetOverflowNext(np.ID)
		target = np.ID
	}

	p, err = tx.Writable(target)
	if err != nil {
		return 0, err
	}
	if !p.Fits(n) {
		p.Compact()
	}
	if _, err := p.Insert(entry); err != nil {
		return 0, err
	}
	return n, nil
}
