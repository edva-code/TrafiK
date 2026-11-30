package catalog

import (
	"encoding/binary"
	"fmt"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Each collection is stored as two fixed-size records on catalog pages.
//
// The collection record (330 bytes):
//
//	0    recordType    u8   1
//	1    collectionId  u16
//	3    name          64 bytes, padded with zeros
//	67   primaryField  255 bytes, padded with zeros
//	322  recordCount   u64
//
// The index record (276 bytes), for the collection's primary index:
//
//	0    recordType    u8   2
//	1    collectionId  u16
//	3    indexId       u8   always 0
//	4    field         255 bytes, padded with zeros
//	259  bucketBase    u32  first bucket page
//	263  bucketCount   u32
//	267  entryBytes    u64  total size of the collection's entries
//	275  isPrimary     u8   always 1
const (
	CollectionRecordSize = 330
	IndexRecordSize      = 276

	typeCollection = 1
	typeIndex      = 2

	offRecordCount = 322
	offEntryBytes  = 267
)

// indexRecord is a decoded index record.
type indexRecord struct {
	collID      uint16
	field       string
	bucketBase  uint32
	bucketCount uint32
	entryBytes  uint64
	primary     bool
}

func encodeCollection(c Collection) ([]byte, error) {
	b := make([]byte, CollectionRecordSize)
	b[0] = typeCollection
	binary.LittleEndian.PutUint16(b[1:], c.ID)
	if err := putName(b[3:67], c.Name); err != nil {
		return nil, err
	}
	if err := putName(b[67:322], c.PrimaryField); err != nil {
		return nil, err
	}
	binary.LittleEndian.PutUint64(b[offRecordCount:], c.RecordCount)
	return b, nil
}

func decodeCollection(b []byte) (Collection, error) {
	if len(b) != CollectionRecordSize || b[0] != typeCollection {
		return Collection{}, util.ErrCorrupt("bad collection record")
	}
	return Collection{
		ID:           binary.LittleEndian.Uint16(b[1:]),
		Name:         getName(b[3:67]),
		PrimaryField: getName(b[67:322]),
		RecordCount:  binary.LittleEndian.Uint64(b[offRecordCount:]),
	}, nil
}

// encodeIndex makes the primary index record of c.
func encodeIndex(c Collection) ([]byte, error) {
	b := make([]byte, IndexRecordSize)
	b[0] = typeIndex
	binary.LittleEndian.PutUint16(b[1:], c.ID)
	b[3] = 0 // indexId
	if err := putName(b[4:259], c.PrimaryField); err != nil {
		return nil, err
	}
	binary.LittleEndian.PutUint32(b[259:], c.BucketBase)
	binary.LittleEndian.PutUint32(b[263:], c.BucketCount)
	binary.LittleEndian.PutUint64(b[offEntryBytes:], c.EntryBytes)
	b[275] = 1 // isPrimary
	return b, nil
}

func decodeIndex(b []byte) (indexRecord, error) {
	if len(b) != IndexRecordSize || b[0] != typeIndex {
		return indexRecord{}, util.ErrCorrupt("bad index record")
	}
	return indexRecord{
		collID:      binary.LittleEndian.Uint16(b[1:]),
		field:       getName(b[4:259]),
		bucketBase:  binary.LittleEndian.Uint32(b[259:]),
		bucketCount: binary.LittleEndian.Uint32(b[263:]),
		entryBytes:  binary.LittleEndian.Uint64(b[offEntryBytes:]),
		primary:     b[275] == 1,
	}, nil
}

// findRecord finds the live record of the given type and collection on a
// catalog page. On a writable page, the returned bytes can be changed in
// place to update the record.
func findRecord(p *storage.Page, typ uint8, collID uint16) (slot int, rec []byte, err error) {
	for i := range int(p.SlotCount()) {
		b, live := p.Entry(i)
		if live && len(b) >= 3 && b[0] == typ && binary.LittleEndian.Uint16(b[1:]) == collID {
			return i, b, nil
		}
	}
	return 0, nil, util.ErrCorrupt(fmt.Sprintf("catalog page %d has no record for collection %d", p.ID, collID))
}

// putName writes s into dst, padded with zeros. A name that doesn't fit is
// an error: cutting it short would silently store a different name.
func putName(dst []byte, s string) error {
	if len(s) > len(dst) {
		return util.ErrInvalidName(fmt.Sprintf("%q is longer than %d bytes", s, len(dst)))
	}
	copy(dst, s)
	return nil
}

// getName reads a zero-padded name: everything up to the first zero.
func getName(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
