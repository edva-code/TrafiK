package util

import (
	"bytes"
	"hash/crc32"
	"testing"
)

// The idea in every test: work out the answer the slow, obvious way
// (make a copy, zero some bytes, join pieces together), and check that
// our function gets the same number.

// testBytes makes n bytes of made-up data. No two bytes next to each other
// are the same, so if a function looks at the wrong bytes it gets caught.
func testBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + 3)
	}
	return b
}

// There are a few kinds of CRC. This makes sure we use the usual one:
// its checksum of "123456789" is always 0xCBF43926.
func TestCRCIsIEEE(t *testing.T) {
	if got := crc32.ChecksumIEEE([]byte("123456789")); got != 0xCBF43926 {
		t.Fatalf("CRC-32 of 123456789 = %#08x, want 0xcbf43926", got)
	}
}

func TestPageChecksum(t *testing.T) {
	page := testBytes(512)
	before := bytes.Clone(page)

	// The obvious way: copy the page, zero bytes 17-20, take the checksum.
	zeroed := bytes.Clone(page)
	copy(zeroed[17:21], []byte{0, 0, 0, 0})
	want := crc32.ChecksumIEEE(zeroed)

	if got := PageChecksum(page); got != want {
		t.Errorf("PageChecksum = %#08x, want %#08x", got, want)
	}
	if !bytes.Equal(page, before) {
		t.Error("PageChecksum changed the page bytes")
	}

	// Whatever is already in bytes 17-20 shouldn't change the answer.
	page[17], page[20] = 0xAA, 0x55
	if got := PageChecksum(page); got != want {
		t.Error("PageChecksum depends on the old value of bytes 17-20")
	}

	// But changing any other byte should.
	page[0]++
	if PageChecksum(page) == want {
		t.Error("changing byte 0 did not change PageChecksum")
	}
}

func TestHeaderChecksum(t *testing.T) {
	page0 := testBytes(512)
	want := crc32.ChecksumIEEE(page0[:35])

	if got := HeaderChecksum(page0); got != want {
		t.Errorf("HeaderChecksum = %#08x, want %#08x", got, want)
	}

	// Bytes after the header don't count, so changing them changes nothing.
	page0[35]++
	page0[400]++
	if got := HeaderChecksum(page0); got != want {
		t.Error("HeaderChecksum depends on bytes after 34")
	}
}

func TestWALEntryChecksum(t *testing.T) {
	head := testBytes(21)
	payload := []byte("page image or commit count")

	// The obvious way: glue the first 17 header bytes and the data together.
	joined := append(bytes.Clone(head[:17]), payload...)
	want := crc32.ChecksumIEEE(joined)

	if got := WALEntryChecksum(head, payload); got != want {
		t.Errorf("WALEntryChecksum = %#08x, want %#08x", got, want)
	}

	// The checksum's own bytes (17-20) don't count.
	head[18]++
	if got := WALEntryChecksum(head, payload); got != want {
		t.Error("WALEntryChecksum depends on bytes 17-20")
	}
}
