package catalog

import (
	"bytes"
	"strings"
	"testing"
)

func TestCollectionRecordBytes(t *testing.T) {
	b, err := encodeCollection(Collection{ID: 0x0102, Name: "people", PrimaryField: "id", RecordCount: 5})
	if err != nil {
		t.Fatal(err)
	}
	want := make([]byte, CollectionRecordSize)
	want[0] = 1                   // byte 0: recordType collection
	want[1], want[2] = 0x02, 0x01 // byte 1: collectionId
	copy(want[3:], "people")      // byte 3: name
	copy(want[67:], "id")         // byte 67: primaryField
	want[322] = 5                 // byte 322: recordCount
	if !bytes.Equal(b, want) {
		t.Errorf("got  %x\nwant %x", b, want)
	}
}

func TestIndexRecordBytes(t *testing.T) {
	b, err := encodeIndex(Collection{ID: 7, PrimaryField: "id", BucketBase: 2, BucketCount: 64, EntryBytes: 300})
	if err != nil {
		t.Fatal(err)
	}
	want := make([]byte, IndexRecordSize)
	want[0] = 2                       // byte 0: recordType index
	want[1] = 7                       // byte 1: collectionId
	want[3] = 0                       // byte 3: indexId
	copy(want[4:], "id")              // byte 4: field
	want[259] = 2                     // byte 259: bucketBase
	want[263] = 64                    // byte 263: bucketCount
	want[267], want[268] = 0x2C, 0x01 // byte 267: entryBytes 300
	want[275] = 1                     // byte 275: isPrimary
	if !bytes.Equal(b, want) {
		t.Errorf("got  %x\nwant %x", b, want)
	}
}

// The longest allowed names survive a round trip unchanged.
func TestRecordRoundTrip(t *testing.T) {
	c := Collection{
		ID: 4095, Name: strings.Repeat("n", 64), PrimaryField: strings.Repeat("f", 255),
		RecordCount: 1 << 40, BucketBase: 99, BucketCount: 1 << 24, EntryBytes: 1 << 50,
	}
	b, _ := encodeCollection(c)
	got, err := decodeCollection(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != c.ID || got.Name != c.Name || got.PrimaryField != c.PrimaryField || got.RecordCount != c.RecordCount {
		t.Errorf("collection: got %+v", got)
	}

	b, _ = encodeIndex(c)
	idx, err := decodeIndex(b)
	if err != nil {
		t.Fatal(err)
	}
	want := indexRecord{collID: c.ID, field: c.PrimaryField, bucketBase: 99, bucketCount: 1 << 24, entryBytes: 1 << 50, primary: true}
	if idx != want {
		t.Errorf("index: got %+v", idx)
	}
}

// A name that's too long is refused, never cut short.
func TestTooLongName(t *testing.T) {
	if _, err := encodeCollection(Collection{Name: strings.Repeat("n", 65)}); err == nil {
		t.Error("65-byte name accepted")
	}
	if _, err := encodeIndex(Collection{PrimaryField: strings.Repeat("f", 256)}); err == nil {
		t.Error("256-byte field accepted")
	}
}

func TestDecodeRefusesWrongRecord(t *testing.T) {
	coll, _ := encodeCollection(Collection{Name: "a"})
	idx, _ := encodeIndex(Collection{})
	if _, err := decodeCollection(idx); err == nil {
		t.Error("index record decoded as a collection")
	}
	if _, err := decodeIndex(coll); err == nil {
		t.Error("collection record decoded as an index")
	}
}
