package index

import (
	"encoding/binary"
	"fmt"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Buckets says where a collection's bucket pages are: Count pages in a
// row, starting at Base.
type Buckets struct {
	Base  uint32
	Count uint32
}

// page returns the bucket page a key with this hash belongs on.
func (b Buckets) page(hash uint64) uint32 {
	return b.Base + util.Bucket(hash, b.Count)
}

// maxChain is how many pages one chain may have before we decide it's
// broken. Without it, a loop in the links would make us go round forever.
const maxChain = 1 << 20

// chain calls fn for each page of a bucket's chain: the bucket page first,
// then its overflow pages in order. fn returns true to stop early.
func chain(src storage.PageSource, first uint32, fn func(p *storage.Page) (bool, error)) error {
	id := first
	for hops := 0; id != 0; hops++ {
		if hops == maxChain {
			return util.ErrCorrupt(fmt.Sprintf("the chain from page %d never ends", first))
		}
		p, err := src.Get(id)
		if err != nil {
			return err
		}
		want := storage.TypeOverflow
		if hops == 0 {
			want = storage.TypeBucket
		}
		if p.PageType() != want {
			return util.ErrCorrupt(fmt.Sprintf("page %d in the chain from page %d has type %d", id, first, p.PageType()))
		}
		stop, err := fn(p)
		if stop || err != nil {
			return err
		}
		id = p.OverflowNext()
	}
	return nil
}

// findIn looks for key on one page. It returns the slot and the payload,
// or slot -1 if the key isn't there.
//
// Every entry starts with the key's hash, so we compare those 8 bytes
// first and only look at the key itself when they match.
func findIn(p *storage.Page, hash uint64, key string) (int, []byte, error) {
	for i := range int(p.SlotCount()) {
		raw, ok := p.Entry(i)
		if !ok || len(raw) < 8 || binary.LittleEndian.Uint64(raw) != hash {
			continue
		}
		e, err := codec.DecodeEntry(raw)
		if err != nil {
			return -1, nil, err
		}
		if e.Key == key {
			return i, e.Payload, nil
		}
	}
	return -1, nil, nil
}

// Find returns the payload stored under key, and false if there's none.
// The payload points into the page, so copy it before keeping it.
func Find(src storage.PageSource, b Buckets, key string) ([]byte, bool, error) {
	hash := util.FNV1a64([]byte(key))
	var payload []byte
	found := false
	err := chain(src, b.page(hash), func(p *storage.Page) (bool, error) {
		slot, pl, err := findIn(p, hash, key)
		if slot >= 0 {
			payload, found = pl, true
		}
		return found, err
	})
	return payload, found, err
}

// ScanBucket calls fn for every record in one bucket, in chain order and
// then slot order. It stops at the first error fn returns, and returns it.
func ScanBucket(src storage.PageSource, b Buckets, bucket uint32, fn func(e codec.Entry) error) error {
	return chain(src, b.Base+bucket, func(p *storage.Page) (bool, error) {
		err := p.Iterate(func(_ int, raw []byte) error {
			e, err := codec.DecodeEntry(raw)
			if err != nil {
				return err
			}
			return fn(e)
		})
		return false, err
	})
}

// ScanAll calls fn for every record in the collection, bucket by bucket.
// This is the "full scan" a query falls back to when it can't use the key.
func ScanAll(src storage.PageSource, b Buckets, fn func(e codec.Entry) error) error {
	for bucket := range b.Count {
		if err := ScanBucket(src, b, bucket, fn); err != nil {
			return err
		}
	}
	return nil
}

// CountPages counts the number of pages and tombstones in a collection's
// buckets. It does not count outside pages.
func CountPages(src storage.PageSource, b Buckets) (pages, tombstones uint64, err error) {
	for bucket := range b.Count {
		err = chain(src, b.Base+bucket, func(p *storage.Page) (bool, error) {
			pages++
			tombstones += uint64(p.TombstoneCount())
			return false, nil
		})
		if err != nil {
			return 0, 0, err
		}
	}
	return pages, tombstones, nil
}
