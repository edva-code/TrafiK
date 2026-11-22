package codec

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// The spec's worked example (§6.8): this record with key "42" is a 62-byte
// entry, and its key hashes to 0x07EE7E07B4B19223.
func TestEncodeEntryWorkedExample(t *testing.T) {
	payload := []byte(`{"id":"42","name":"John","surname":"Doe","age":34}`)
	if len(payload) != 50 {
		t.Fatalf("example JSON should be 50 bytes, is %d", len(payload))
	}

	e := EncodeEntry("42", payload)
	if len(e) != 62 {
		t.Fatalf("entry is %d bytes, want 62", len(e))
	}
	if h := binary.LittleEndian.Uint64(e[0:8]); h != 0x07EE7E07B4B19223 {
		t.Errorf("keyHash = %#016x, want 0x07ee7e07b4b19223", h)
	}
	if n := binary.LittleEndian.Uint16(e[8:10]); n != 2 {
		t.Errorf("keyLength = %d, want 2", n)
	}
	if string(e[10:12]) != "42" || !bytes.Equal(e[12:], payload) {
		t.Errorf("key or payload in the wrong place: %q", e)
	}

	got, err := DecodeEntry(e)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hash != 0x07EE7E07B4B19223 || got.Key != "42" || !bytes.Equal(got.Payload, payload) {
		t.Errorf("DecodeEntry gave %+v", got)
	}
}

// Damaged entries must give an error, never a crash.
func TestDecodeEntryRejectsBadInput(t *testing.T) {
	good := EncodeEntry("42", []byte(`{}`))

	tooLongKey := bytes.Clone(good)
	binary.LittleEndian.PutUint16(tooLongKey[8:], 200) // says 200, but there are only 4 bytes after

	zeroKey := bytes.Clone(good)
	binary.LittleEndian.PutUint16(zeroKey[8:], 0)

	hugeKey := make([]byte, 10+300)
	binary.LittleEndian.PutUint16(hugeKey[8:], 300) // fits, but keys are at most 255 bytes

	for name, b := range map[string][]byte{
		"empty":             nil,
		"shorter than head": good[:9],
		"key runs past end": tooLongKey,
		"empty key":         zeroKey,
		"key over 255":      hugeKey,
	} {
		if _, err := DecodeEntry(b); err == nil {
			t.Errorf("%s: should be refused", name)
		}
	}
}

func TestMaxEntry(t *testing.T) {
	// A page has a 21-byte header and each entry needs a 5-byte slot.
	if got := MaxEntry(4096); got != 4070 {
		t.Errorf("MaxEntry(4096) = %d, want 4070", got)
	}
	if got := MaxEntry(512); got != 486 {
		t.Errorf("MaxEntry(512) = %d, want 486", got)
	}
}
