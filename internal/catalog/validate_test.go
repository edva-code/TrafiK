package catalog

import (
	"strings"
	"testing"
)

// T-CAT-03
func TestValidateName(t *testing.T) {
	good := []string{"people", "a", "My_Coll-2", strings.Repeat("x", 64), "Stats"}
	bad := []string{"", strings.Repeat("x", 65), "has space", "dot.name", "ünï", "collections", "health", "stats"}
	for _, n := range good {
		if err := ValidateName(n); err != nil {
			t.Errorf("%q refused: %v", n, err)
		}
	}
	for _, n := range bad {
		if err := ValidateName(n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestValidatePrimaryField(t *testing.T) {
	good := []string{"id", "user_id", "X9", strings.Repeat("f", 255)}
	bad := []string{"", strings.Repeat("f", 256), "user-id", "a.b", "a b"}
	for _, f := range good {
		if err := ValidatePrimaryField(f); err != nil {
			t.Errorf("%q refused: %v", f, err)
		}
	}
	for _, f := range bad {
		if err := ValidatePrimaryField(f); err == nil {
			t.Errorf("%q accepted", f)
		}
	}
}

func TestValidateBucketCount(t *testing.T) {
	for _, n := range []int64{1, 64, 1 << 24} {
		if err := ValidateBucketCount(n); err != nil {
			t.Errorf("%d refused", n)
		}
	}
	for _, n := range []int64{0, -1, 1<<24 + 1} {
		if err := ValidateBucketCount(n); err == nil {
			t.Errorf("%d accepted", n)
		}
	}
}
