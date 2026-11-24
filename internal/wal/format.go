package wal

import (
	"encoding/binary"
	"errors"

	"github.com/edva-code/TrafiK/internal/util"
)

// The log file starts with a 12-byte header:
//
//	0  magic "PSPWAL00"
//	8  page size (u32)
const (
	Magic      = "PSPWAL00"
	HeaderSize = 12
)

// Then come entries. Each has a 21-byte head and then its payload:
//
//	0   lsn         u64  entry number, each one is the previous + 1
//	8   pageId      u32  which page (0 for a commit)
//	12  entryType   u8   1 = page image, 2 = commit
//	13  payloadLen  u32
//	17  checksum    u32  of bytes 0–16 plus the payload
//	21  payload
//
// A page image's payload is the whole page. A commit's payload is a u32: how
// many images came before it in the same group. A group only counts once
// its commit is there and the count matches.
const (
	EntryHeadSize = 21
	TypeImage     = 1
	TypeCommit    = 2
)

// Image is one page to log: its id and its bytes.
type Image struct {
	ID  uint32
	Buf []byte
}

func encodeHeader(pageSize uint32) []byte {
	b := make([]byte, HeaderSize)
	copy(b, Magic)
	binary.LittleEndian.PutUint32(b[8:], pageSize)
	return b
}

// checkHeader checks a log's header. b must be HeaderSize long.
func checkHeader(b []byte, pageSize uint32) error {
	if string(b[:8]) != Magic {
		return errors.New("not a TrafiK log file")
	}
	if got := binary.LittleEndian.Uint32(b[8:]); got != pageSize {
		return errors.New("log was written with a different page size")
	}
	return nil
}

// appendEntry adds one encoded entry to dst.
func appendEntry(dst []byte, lsn uint64, pageID uint32, typ uint8, payload []byte) []byte {
	start := len(dst)
	dst = binary.LittleEndian.AppendUint64(dst, lsn)
	dst = binary.LittleEndian.AppendUint32(dst, pageID)
	dst = append(dst, typ)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(payload)))
	dst = binary.LittleEndian.AppendUint32(dst, util.WALEntryChecksum(dst[start:], payload))
	return append(dst, payload...)
}

// entryHead is a decoded entry head.
type entryHead struct {
	lsn        uint64
	pageID     uint32
	typ        uint8
	payloadLen uint32
	checksum   uint32
}

func decodeHead(b []byte) entryHead {
	return entryHead{
		lsn:        binary.LittleEndian.Uint64(b[0:]),
		pageID:     binary.LittleEndian.Uint32(b[8:]),
		typ:        b[12],
		payloadLen: binary.LittleEndian.Uint32(b[13:]),
		checksum:   binary.LittleEndian.Uint32(b[17:]),
	}
}

// wantLen says how long the payload of this type must be. 0 means the type
// is unknown.
func wantLen(typ uint8, pageSize uint32) uint32 {
	switch typ {
	case TypeImage:
		return pageSize
	case TypeCommit:
		return 4
	}
	return 0
}
