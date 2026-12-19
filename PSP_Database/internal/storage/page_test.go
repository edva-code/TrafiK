package storage

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// T-STO-03: the 21-byte page header, written out by hand from the spec.
func TestPageHeaderGoldenBytes(t *testing.T) {
	p := NewPage(7, TypeBucket, 512)
	p.SetOverflowNext(9)
	p.Seal()

	want := []byte{
		7, 0, 0, 0, // byte 0: pageId = 7
		2,    // byte 4: pageType = primary bucket
		0, 0, // byte 5: slotCount = 0
		0, 0, // byte 7: tombstoneCount = 0
		0, 2, 0, 0, // byte 9: dataStart = 512 (empty page)
		9, 0, 0, 0, // byte 13: overflowNext = 9
		0, 0, 0, 0, // byte 17: checksum, filled in below
	}
	whole := append(bytes.Clone(want), make([]byte, 512-21)...)
	binary.LittleEndian.PutUint32(want[17:], crc32.ChecksumIEEE(whole)) // checksum field counted as 0

	if !bytes.Equal(p.Buf[:21], want) {
		t.Errorf("page header\n got %x\nwant %x", p.Buf[:21], want)
	}
	if p.PageType() != TypeBucket || p.SlotCount() != 0 || p.DataStart() != 512 || p.OverflowNext() != 9 {
		t.Errorf("getters disagree with the bytes: %+v", p)
	}
}

// Flipping any single byte of a sealed page must be noticed.
func TestVerifyChecksumCatchesEveryByte(t *testing.T) {
	p := NewPage(3, TypeOverflow, 512)
	p.Insert([]byte("some entry bytes"))
	p.Seal()
	if err := p.VerifyChecksum(); err != nil {
		t.Fatalf("freshly sealed page fails: %v", err)
	}
	for i := range p.Buf {
		p.Buf[i] ^= 0x01
		if p.VerifyChecksum() == nil {
			t.Fatalf("flipping byte %d was not noticed", i)
		}
		p.Buf[i] ^= 0x01
	}
}

func TestClone(t *testing.T) {
	p := NewPage(4, TypeBucket, 512)
	c := p.Clone()
	c.Buf[100] = 0xFF
	if p.Buf[100] != 0 {
		t.Error("changing the clone changed the original")
	}
}
