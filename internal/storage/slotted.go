package storage

import (
	"encoding/binary"
	"fmt"
)

// How records sit inside a page:
//
//	| header (21) | slot 0 | slot 1 | ... -> free space <- ... | entry 1 | entry 0 |
//
// The slot directory grows forward from byte 21; the entries grow backward
// from the end of the page. dataStart is where the newest entry begins.
// Each slot is 5 bytes: where its entry starts (2), its length (2) and a
// flags byte whose lowest bit means "deleted".
//
// A slot number only means something inside its page, and it can change
// when the page is compacted, so nothing outside the page should keep one.
const SlotSize = 5

const flagDeleted = 1

func slotAt(i int) int { return PageHeaderSize + SlotSize*i }

func (p *Page) slot(i int) (offset, length int, deleted bool) {
	s := p.Buf[slotAt(i):]
	return int(binary.LittleEndian.Uint16(s[0:])), int(binary.LittleEndian.Uint16(s[2:])), s[4]&flagDeleted != 0
}

func (p *Page) setSlot(i, offset, length int, flags byte) {
	s := p.Buf[slotAt(i):]
	binary.LittleEndian.PutUint16(s[0:], uint16(offset))
	binary.LittleEndian.PutUint16(s[2:], uint16(length))
	s[4] = flags
}

// Free is the number of unused bytes between the slot directory and the entries.
func (p *Page) Free() int {
	return int(p.DataStart()) - slotAt(int(p.SlotCount()))
}

// Fits says whether an entry of n bytes fits: it needs n bytes for itself
// plus 5 for its slot.
func (p *Page) Fits(n int) bool {
	return n+SlotSize <= p.Free()
}

// FitsAfterCompact says whether an entry of n bytes would fit once Compact
// has cleared out the deleted entries. When Fits is false but this is
// true, compact the page first and then insert.
func (p *Page) FitsAfterCompact(n int) bool {
	live := int(p.SlotCount()) - int(p.TombstoneCount())
	free := len(p.Buf) - slotAt(live) - p.LiveBytes()
	return n+SlotSize <= free
}

// Insert adds an entry and returns its slot number. Check Fits first; this
// returns an error if it doesn't fit.
func (p *Page) Insert(entry []byte) (int, error) {
	n := len(entry)
	if n == 0 || !p.Fits(n) {
		return 0, fmt.Errorf("page %d has no room for a %d-byte entry (%d bytes free)", p.ID, n, p.Free())
	}
	start := int(p.DataStart()) - n
	copy(p.Buf[start:], entry)
	i := int(p.SlotCount())
	p.setSlot(i, start, n, 0)
	p.setSlotCount(i + 1)
	p.setDataStart(start)
	return i, nil
}

// Entry returns entry i, and false if there's no such entry or it's deleted.
// The bytes point straight into the page, so don't change them.
func (p *Page) Entry(i int) ([]byte, bool) {
	if i < 0 || i >= int(p.SlotCount()) {
		return nil, false
	}
	off, n, deleted := p.slot(i)
	if deleted {
		return nil, false
	}
	// The third number caps the slice, so an append on it can't write
	// over the next entry.
	return p.Buf[off : off+n : off+n], true
}

// Iterate calls fn for every entry that isn't deleted, in slot order.
// It stops early if fn returns an error, and returns that error.
func (p *Page) Iterate(fn func(slot int, entry []byte) error) error {
	for i := range int(p.SlotCount()) {
		if e, ok := p.Entry(i); ok {
			if err := fn(i, e); err != nil {
				return err
			}
		}
	}
	return nil
}

// Delete marks entry i as deleted. The bytes stay where they are until the
// page is compacted, so deleting is quick. Deleting a missing or already
// deleted entry does nothing.
func (p *Page) Delete(i int) {
	if _, ok := p.Entry(i); !ok {
		return
	}
	off, n, _ := p.slot(i)
	p.setSlot(i, off, n, flagDeleted)
	p.setTombstones(int(p.TombstoneCount()) + 1)
}

// NeedsCompaction says whether at least 70% of the slots are deleted.
// (Written as tombstones*10 >= slots*7 to avoid fractions.)
func (p *Page) NeedsCompaction() bool {
	slots, dead := int(p.SlotCount()), int(p.TombstoneCount())
	return slots > 0 && dead*10 >= slots*7
}

// LiveBytes is the total size of the entries that aren't deleted.
func (p *Page) LiveBytes() int {
	total := 0
	p.Iterate(func(_ int, e []byte) error { total += len(e); return nil })
	return total
}

// Compact tidies the page: it rebuilds it with only the live entries, packed
// together again, so the space of deleted ones is free. Entries keep their
// order but get new slot numbers. The page's id, type and overflow link stay.
func (p *Page) Compact() {
	fresh := NewPage(p.ID, p.PageType(), uint32(len(p.Buf)))
	fresh.SetOverflowNext(p.OverflowNext())
	p.Iterate(func(_ int, e []byte) error {
		_, err := fresh.Insert(e) // always fits: it fitted before, with less room
		return err
	})
	p.Buf = fresh.Buf
}
