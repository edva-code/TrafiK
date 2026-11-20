package codec

import (
	"strings"
	"testing"
)

// T-COD-05: which values can be a primary key, and what the key becomes.
func TestPrimaryKey(t *testing.T) {
	tests := []struct {
		body string
		want string // the key, or the error code
	}{
		// Numbers and strings that mean the same thing give the same key.
		{`{"id":42}`, "42"},
		{`{"id":42.0}`, "42"},
		{`{"id":4.2e1}`, "42"},
		{`{"id":"42"}`, "42"},
		{`{"id":-7}`, "-7"},
		{`{"id":"John Smith"}`, "John Smith"},
		{`{"id":"` + strings.Repeat("x", 255) + `"}`, strings.Repeat("x", 255)},
		{`{"id":9007199254740992}`, "9007199254740992"}, // 2^53, the biggest allowed

		{`{"name":"x"}`, "MISSING_KEY"},
		{`{"id":9007199254740994}`, "INVALID_KEY"}, // 2^53 + 2
		{`{"id":4.5}`, "INVALID_KEY"},
		{`{"id":1e400}`, "INVALID_KEY"},
		{`{"id":""}`, "INVALID_KEY"},
		{`{"id":"` + strings.Repeat("x", 256) + `"}`, "INVALID_KEY"},
		{`{"id":true}`, "INVALID_KEY"},
		{`{"id":null}`, "INVALID_KEY"},
		{`{"id":{"a":1}}`, "INVALID_KEY"},
		{`{"id":[1]}`, "INVALID_KEY"},
	}
	for _, tt := range tests {
		rec, err := Intake([]byte(tt.body))
		if err != nil {
			t.Fatalf("%s: %v", tt.body, err)
		}
		key, err := PrimaryKey(rec, "id")
		got := key
		if err != nil {
			got = codeOf(err)
		}
		if got != tt.want {
			t.Errorf("%.40s: got %q, want %q (err %v)", tt.body, got, tt.want, err)
		}
	}
}
