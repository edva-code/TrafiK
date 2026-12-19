package storage

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// T-STO-02: page sizes must be a power of two from 512 to 65536.
func TestCheckPageSize(t *testing.T) {
	for _, n := range []uint32{512, 1024, 4096, 65536} {
		if err := CheckPageSize(n); err != nil {
			t.Errorf("%d should be accepted: %v", n, err)
		}
	}
	for _, n := range []uint32{0, 256, 511, 513, 1000, 131072} {
		if CheckPageSize(n) == nil {
			t.Errorf("%d should be refused", n)
		}
	}
}

// T-STO-03: the header bytes, written out by hand from the spec's table,
// so a mistake in an offset in header.go can't hide.
func TestHeaderGoldenBytes(t *testing.T) {
	h := Header{
		FormatVersion:  1,
		PageSize:       4096,
		PageCount:      5,
		CatalogRoot:    1,
		FreeListRoot:   0,
		CleanShutdown:  true,
		LastCheckpoint: 0x0102030405060708,
	}
	want := []byte{
		'P', 'S', 'P', 'D', 'B', '0', '0', '0', // byte 0: magic
		1, 0, // byte 8: formatVersion = 1
		0x00, 0x10, 0, 0, // byte 10: pageSize = 4096
		5, 0, 0, 0, // byte 14: pageCount = 5
		1, 0, 0, 0, // byte 18: catalogRoot = 1
		0, 0, 0, 0, // byte 22: freeListRoot = 0
		1,                      // byte 26: cleanShutdown = yes
		8, 7, 6, 5, 4, 3, 2, 1, // byte 27: lastCheckpoint
	}
	want = binary.LittleEndian.AppendUint32(want, crc32.ChecksumIEEE(want)) // 35 checksum

	page0 := h.Encode()
	if len(page0) != 4096 {
		t.Fatalf("page 0 is %d bytes, want 4096", len(page0))
	}
	if !bytes.Equal(page0[:39], want) {
		t.Errorf("header bytes\n got %x\nwant %x", page0[:39], want)
	}
	if !bytes.Equal(page0[39:], make([]byte, 4096-39)) {
		t.Error("the rest of page 0 should be zeros")
	}

	got, err := DecodeHeader(page0)
	if err != nil {
		t.Fatal(err)
	}
	if got != h {
		t.Errorf("decoded %+v, want %+v", got, h)
	}
}

// T-STO-04: a damaged or foreign header is refused, each with its own reason.
func TestDecodeHeaderRefuses(t *testing.T) {
	good := NewHeader(4096).Encode()

	damage := func(at int) []byte {
		b := bytes.Clone(good)
		b[at]++
		return b
	}
	withVersion := NewHeader(4096)
	withVersion.FormatVersion = 2
	withSize := NewHeader(4096)
	withSize.PageSize = 1000

	tests := map[string]struct {
		b    []byte
		want string
	}{
		"byte 0 (magic)":     {damage(0), "not a TrafiK database"},
		"byte 8 (version)":   {damage(8), "checksum"},
		"byte 35 (checksum)": {damage(35), "checksum"},
		"too short":          {good[:20], "too short"},
		"version 2":          {withVersion.Encode(), "format version 2"},
		"page size 1000":     {withSize.Encode(), "page size 1000"},
	}
	for name, tt := range tests {
		_, err := DecodeHeader(tt.b)
		if err == nil || !bytes.Contains([]byte(err.Error()), []byte(tt.want)) {
			t.Errorf("%s: want an error mentioning %q, got %v", name, tt.want, err)
		}
	}
}
