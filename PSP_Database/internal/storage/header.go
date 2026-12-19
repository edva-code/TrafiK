package storage

import (
	"encoding/binary"
	"fmt"

	"github.com/edva-code/TrafiK/internal/util"
)

// Page 0 of the database file holds the file header: what kind of file this
// is, how big the pages are, how many there are, and so on. Only the first
// 39 bytes are used; the rest of page 0 is zeros.
const (
	Magic           = "PSPDB000" // the first 8 bytes of every database file
	FormatVersion   = 1
	DefaultPageSize = 4096
	MinPageSize     = 512
	MaxPageSize     = 65536
	HeaderSize      = 39
)

// Where each header field starts (in bytes from the start of page 0).
const (
	hdrMagic          = 0  // 8 bytes
	hdrVersion        = 8  // 2 bytes
	hdrPageSize       = 10 // 4 bytes
	hdrPageCount      = 14 // 4 bytes
	hdrCatalogRoot    = 18 // 4 bytes
	hdrFreeListRoot   = 22 // 4 bytes
	hdrCleanShutdown  = 26 // 1 byte
	hdrLastCheckpoint = 27 // 8 bytes
	hdrChecksum       = 35 // 4 bytes
)

// Header is the file header, decoded.
type Header struct {
	FormatVersion  uint16
	PageSize       uint32 // bytes per page
	PageCount      uint32 // pages that belong to the database
	CatalogRoot    uint32 // first page of the list of collections
	FreeListRoot   uint32 // always 0: we don't keep a free list
	CleanShutdown  bool   // was the database closed properly last time?
	LastCheckpoint uint64 // number of the last log entry already in the file
}

// NewHeader is the header of a brand-new database: page 0 (this header)
// and page 1 (an empty list of collections).
func NewHeader(pageSize uint32) Header {
	return Header{
		FormatVersion: FormatVersion,
		PageSize:      pageSize,
		PageCount:     2,
		CatalogRoot:   1,
		CleanShutdown: true,
	}
}

// CheckPageSize says whether n is an allowed page size: a power of two
// from 512 to 65536.
func CheckPageSize(n uint32) error {
	// A power of two has exactly one bit set, so n & (n-1) is zero.
	if n < MinPageSize || n > MaxPageSize || n&(n-1) != 0 {
		return fmt.Errorf("page size %d is not allowed: use a power of two from %d to %d", n, MinPageSize, MaxPageSize)
	}
	return nil
}

// Encode returns a whole page 0 with the header written in and its
// checksum filled in.
func (h Header) Encode() []byte {
	b := make([]byte, h.PageSize)
	le := binary.LittleEndian
	copy(b[hdrMagic:], Magic)
	le.PutUint16(b[hdrVersion:], h.FormatVersion)
	le.PutUint32(b[hdrPageSize:], h.PageSize)
	le.PutUint32(b[hdrPageCount:], h.PageCount)
	le.PutUint32(b[hdrCatalogRoot:], h.CatalogRoot)
	le.PutUint32(b[hdrFreeListRoot:], h.FreeListRoot)
	if h.CleanShutdown {
		b[hdrCleanShutdown] = 1
	}
	le.PutUint64(b[hdrLastCheckpoint:], h.LastCheckpoint)
	le.PutUint32(b[hdrChecksum:], util.HeaderChecksum(b))
	return b
}

// DecodeHeader reads the header from the start of page 0 and checks that
// it's a header we can use. It only needs the first 39 bytes.
func DecodeHeader(b []byte) (Header, error) {
	if len(b) < HeaderSize {
		return Header{}, fmt.Errorf("file is too short to have a header (%d bytes)", len(b))
	}
	if string(b[hdrMagic:hdrMagic+8]) != Magic {
		return Header{}, fmt.Errorf("not a TrafiK database: it doesn't start with %q", Magic)
	}
	le := binary.LittleEndian
	if le.Uint32(b[hdrChecksum:]) != util.HeaderChecksum(b) {
		return Header{}, fmt.Errorf("the header checksum does not match: the header is damaged")
	}
	h := Header{
		FormatVersion:  le.Uint16(b[hdrVersion:]),
		PageSize:       le.Uint32(b[hdrPageSize:]),
		PageCount:      le.Uint32(b[hdrPageCount:]),
		CatalogRoot:    le.Uint32(b[hdrCatalogRoot:]),
		FreeListRoot:   le.Uint32(b[hdrFreeListRoot:]),
		CleanShutdown:  b[hdrCleanShutdown] == 1,
		LastCheckpoint: le.Uint64(b[hdrLastCheckpoint:]),
	}
	if h.FormatVersion != FormatVersion {
		return Header{}, fmt.Errorf("format version %d is not supported (only %d)", h.FormatVersion, FormatVersion)
	}
	if err := CheckPageSize(h.PageSize); err != nil {
		return Header{}, err
	}
	return h, nil
}
