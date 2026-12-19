package codec

import (
	"encoding/binary"
	"fmt"

	"github.com/edva-code/TrafiK/internal/util"
)

// How a record is laid out inside a page (an "entry"):
//
//	bytes 0-7    hash of the key, so most non-matches are skipped quickly
//	bytes 8-9    key length
//	then         the key
//	then         the JSON, up to the end of the entry
//
// Numbers are little-endian, as everywhere in the file.
const entryHeadSize = 10

// Entry is one decoded record entry.
type Entry struct {
	Hash    uint64
	Key     string
	Payload []byte // points into the page, so don't change it
}

// EncodeEntry builds the entry bytes for a record. The key comes from
// PrimaryKey, so it's always 1 to 255 bytes.
func EncodeEntry(key string, payload []byte) []byte {
	b := make([]byte, entryHeadSize+len(key)+len(payload))
	binary.LittleEndian.PutUint64(b[0:], util.FNV1a64([]byte(key)))
	binary.LittleEndian.PutUint16(b[8:], uint16(len(key)))
	copy(b[entryHeadSize:], key)
	copy(b[entryHeadSize+len(key):], payload)
	return b
}

// DecodeEntry reads an entry back. It checks every length first, so a
// damaged entry gives an error instead of reading past the end.
func DecodeEntry(b []byte) (Entry, error) {
	if len(b) < entryHeadSize {
		return Entry{}, util.ErrCorrupt(fmt.Sprintf("entry is only %d bytes", len(b)))
	}
	keyLen := int(binary.LittleEndian.Uint16(b[8:]))
	if keyLen < 1 || keyLen > 255 || entryHeadSize+keyLen > len(b) {
		return Entry{}, util.ErrCorrupt(fmt.Sprintf("entry has a bad key length %d", keyLen))
	}
	return Entry{
		Hash:    binary.LittleEndian.Uint64(b[0:]),
		Key:     string(b[entryHeadSize : entryHeadSize+keyLen]),
		Payload: b[entryHeadSize+keyLen:],
	}, nil
}

// MaxEntry is the biggest entry that fits in an empty page: the page minus
// its 21-byte header and the 5-byte slot the entry needs. A bigger record is
// refused with 413 RECORD_TOO_LARGE.
func MaxEntry(pageSize uint32) int {
	return int(pageSize) - 21 - 5
}
