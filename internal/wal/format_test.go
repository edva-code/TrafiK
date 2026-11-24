package wal

import (
	"bytes"
	"hash/crc32"
	"slices"
	"testing"
)

const ps = 512 // small pages keep the logs small

// T-WAL-01: the exact bytes of the header and of a commit entry.
func TestGoldenBytes(t *testing.T) {
	want := []byte{'P', 'S', 'P', 'W', 'A', 'L', '0', '0', 0x00, 0x10, 0x00, 0x00} // page size 4096
	if got := encodeHeader(4096); !bytes.Equal(got, want) {
		t.Errorf("header\n got %x\nwant %x", got, want)
	}

	got := appendEntry(nil, 7, 0, TypeCommit, []byte{3, 0, 0, 0})
	want = []byte{
		7, 0, 0, 0, 0, 0, 0, 0, // byte 0: lsn 7
		0, 0, 0, 0, // byte 8: pageId 0
		2,          // byte 12: type commit
		4, 0, 0, 0, // byte 13: payloadLen 4
		0, 0, 0, 0, // byte 17: checksum, filled in below
		3, 0, 0, 0, // byte 21: payload, 3 images
	}
	// The checksum covers the 17 bytes before it, then the payload.
	crc := crc32.ChecksumIEEE(append(slices.Clone(want[:17]), want[21:]...))
	want[17], want[18], want[19], want[20] = byte(crc), byte(crc>>8), byte(crc>>16), byte(crc>>24)
	if !bytes.Equal(got, want) {
		t.Errorf("commit entry\n got %x\nwant %x", got, want)
	}
}
