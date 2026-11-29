package catalog

import (
	"fmt"

	"github.com/edva-code/TrafiK/internal/util"
)

const (
	DefaultPrimaryField = "id"
	DefaultBucketCount  = 64
	MaxBucketCount      = 1 << 24 // 16,777,216
	MaxCollections      = 4096
)

// These names are taken by the HTTP API's own paths.
var reserved = map[string]bool{"collections": true, "health": true, "stats": true}

// ValidateName checks a collection name: 1–64 letters, digits, '_' or '-',
// and not one of the reserved names.
func ValidateName(name string) error {
	if len(name) < 1 || len(name) > 64 {
		return util.ErrInvalidName("a collection name must be 1 to 64 characters")
	}
	for _, c := range name {
		if !isWordChar(c) && c != '-' {
			return util.ErrInvalidName(fmt.Sprintf("%q: only letters, digits, '_' and '-' are allowed", name))
		}
	}
	if reserved[name] {
		return util.ErrInvalidName(fmt.Sprintf("%q is a reserved name", name))
	}
	return nil
}

// ValidatePrimaryField checks the name of the key field: 1–255 letters,
// digits or '_'. Queries can only name fields like that, so any other key
// field could never be searched by.
func ValidatePrimaryField(f string) error {
	if len(f) < 1 || len(f) > 255 {
		return util.ErrInvalidName("the primary field must be 1 to 255 characters")
	}
	for _, c := range f {
		if !isWordChar(c) {
			return util.ErrInvalidName(fmt.Sprintf("primary field %q: only letters, digits and '_' are allowed", f))
		}
	}
	return nil
}

// ValidateBucketCount checks the number of buckets asked for.
func ValidateBucketCount(n int64) error {
	if n < 1 || n > MaxBucketCount {
		return util.ErrInvalidParameter(fmt.Sprintf("bucketCount must be between 1 and %d", MaxBucketCount))
	}
	return nil
}

func isWordChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
