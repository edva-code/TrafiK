package util

// FNV1a64 turns some bytes (like a record's key) into a big number, the hash.
// The same bytes always give the same number, and different bytes almost
// always give different ones. We use the hash to decide which bucket page a
// record goes in, so we can find it again later without searching.
//
// How it works: start from a fixed number, then for each byte mix the byte
// in (XOR) and multiply by a fixed prime. Numbers bigger than 64 bits just
// wrap around, which is what Go's uint64 does anyway.
func FNV1a64(b []byte) uint64 {
	h := uint64(0xcbf29ce484222325)
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	return h
}

// Bucket picks which of a collection's buckets a hash belongs to: the
// remainder after dividing by the number of buckets, so it's always between
// 0 and bucketCount-1. bucketCount must not be 0 (collections always have
// at least one bucket).
func Bucket(hash uint64, bucketCount uint32) uint32 {
	return uint32(hash % uint64(bucketCount))
}
