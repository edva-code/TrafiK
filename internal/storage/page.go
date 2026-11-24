package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/edva-code/TrafiK/internal/util"
)

// Page types: what a page holds.
const (
	TypeCatalog   uint8 = 1 // the list of collections
	TypeBucket    uint8 = 2 // records, grouped by the hash of their key
	TypeSecondary uint8 = 3 // not used: we don't build secondary indexes
	TypeOverflow  uint8 = 4 // more records, when a bucket page is full
	TypeFreeList  uint8 = 5 // not used: we don't keep a free list
)

// Every page except page 0 starts with this 21-byte header.
const PageHeaderSize = 21

// Where each page header field starts.
const (
	pgID           = 0  // 4 bytes: the page's own number, to catch misplaced pages
	pgType         = 4  // 1 byte
	pgSlotCount    = 5  // 2 bytes: slots in the directory, deleted ones included
	pgTombstones   = 7  // 2 bytes: how many of those are deleted
	pgDataStart    = 9  // 4 bytes: where the entries begin (they fill from the end)
	pgOverflowNext = 13 // 4 bytes: next page in the chain, 0 if none
	pgChecksum     = 17 // 4 bytes
)

// Page is one page of the database, in memory.
//
// Once a page has been handed out to readers it must never change, because
// readers use it without any lock. A writer that wants to change a page
// makes a Clone first and changes that.
type Page struct {
	ID  uint32
	Buf []byte // exactly one page long
}

// NewPage makes an empty page. With no entries yet, dataStart is the end
// of the page.
func NewPage(id uint32, pageType uint8, pageSize uint32) *Page {
	p := &Page{ID: id, Buf: make([]byte, pageSize)}
	binary.LittleEndian.PutUint32(p.Buf[pgID:], id)
	p.Buf[pgType] = pageType
	p.setDataStart(int(pageSize))
	return p
}

// Clone makes a copy that can be changed without touching the original.
func (p *Page) Clone() *Page {
	return &Page{ID: p.ID, Buf: bytes.Clone(p.Buf)}
}

// Seal stores the page's checksum. Call it last, after every change, just
// before the page is written out.
func (p *Page) Seal() {
	binary.LittleEndian.PutUint32(p.Buf[pgChecksum:], util.PageChecksum(p.Buf))
}

// VerifyChecksum checks the page against its stored checksum, to catch
// pages damaged on disk.
func (p *Page) VerifyChecksum() error {
	if binary.LittleEndian.Uint32(p.Buf[pgChecksum:]) != util.PageChecksum(p.Buf) {
		return util.ErrCorrupt(fmt.Sprintf("page %d: checksum does not match", p.ID))
	}
	return nil
}

// Reading the header fields.

func (p *Page) storedID() uint32       { return binary.LittleEndian.Uint32(p.Buf[pgID:]) }
func (p *Page) PageType() uint8        { return p.Buf[pgType] }
func (p *Page) SlotCount() uint16      { return binary.LittleEndian.Uint16(p.Buf[pgSlotCount:]) }
func (p *Page) TombstoneCount() uint16 { return binary.LittleEndian.Uint16(p.Buf[pgTombstones:]) }
func (p *Page) DataStart() uint32      { return binary.LittleEndian.Uint32(p.Buf[pgDataStart:]) }
func (p *Page) OverflowNext() uint32   { return binary.LittleEndian.Uint32(p.Buf[pgOverflowNext:]) }

// SetOverflowNext links this page to the next page in its chain (0 = none).
func (p *Page) SetOverflowNext(id uint32) {
	binary.LittleEndian.PutUint32(p.Buf[pgOverflowNext:], id)
}

// The other fields only change through Insert, Delete and Compact.

func (p *Page) setID(id uint32)    { binary.LittleEndian.PutUint32(p.Buf[pgID:], id) }
func (p *Page) setSlotCount(n int) { binary.LittleEndian.PutUint16(p.Buf[pgSlotCount:], uint16(n)) }
func (p *Page) setTombstones(n int) {
	binary.LittleEndian.PutUint16(p.Buf[pgTombstones:], uint16(n))
}
func (p *Page) setDataStart(n int) { binary.LittleEndian.PutUint32(p.Buf[pgDataStart:], uint32(n)) }
