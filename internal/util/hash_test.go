package util

import (
	"hash/fnv"
	"testing"
)

// The spec gives these two hashes as test values (T-COD-01).
func TestFNV1a64SpecValues(t *testing.T) {
	tests := []struct {
		in   string
		want uint64
	}{
		{"42", 0x07EE7E07B4B19223},
		{"Doe", 0xE0B75919922BCEE3},
	}
	for _, tt := range tests {
		if got := FNV1a64([]byte(tt.in)); got != tt.want {
			t.Errorf("FNV1a64(%q) = %#016x, want %#016x", tt.in, got, tt.want)
		}
	}
}

// Go's standard library has the same hash, so our version must agree with
// it on any input, including an empty one.
func TestFNV1a64MatchesStdlib(t *testing.T) {
	for _, s := range []string{"", "a", "John", "address.city", "Vilnius\x00\xff"} {
		h := fnv.New64a()
		h.Write([]byte(s))
		if got, want := FNV1a64([]byte(s)), h.Sum64(); got != want {
			t.Errorf("FNV1a64(%q) = %#016x, stdlib says %#016x", s, got, want)
		}
	}
}

// The spec's worked example: key "42" in a collection with 64 buckets
// lands in bucket 35.
func TestBucket(t *testing.T) {
	if got := Bucket(FNV1a64([]byte("42")), 64); got != 35 {
		t.Errorf("bucket of \"42\" with 64 buckets = %d, want 35", got)
	}

	// With one bucket everything goes to bucket 0, and the result is
	// always smaller than the bucket count.
	if got := Bucket(0xFFFFFFFFFFFFFFFF, 1); got != 0 {
		t.Errorf("Bucket(max, 1) = %d, want 0", got)
	}
	if got := Bucket(0xFFFFFFFFFFFFFFFF, 16_777_216); got >= 16_777_216 {
		t.Errorf("Bucket(max, 16777216) = %d, should be below the count", got)
	}
}
