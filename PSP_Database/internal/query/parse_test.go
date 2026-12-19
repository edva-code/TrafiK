package query

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// T-QRY-01: precedence, parentheses and empty values.
func TestParse(t *testing.T) {
	a, b, c := Eq{"a", "1"}, Eq{"b", "2"}, Eq{"c", "3"}
	tests := []struct {
		in   string
		want Node
	}{
		{"a=1", a},
		{"name=", Eq{"name", ""}},
		{"name=John Smith", Eq{"name", "John Smith"}},
		{"name= John ", Eq{"name", " John "}},
		{"s=é😀", Eq{"s", "é😀"}},
		{"a=1&b=2", And{[]Node{a, b}}},
		{"a=1|b=2|c=3", Or{[]Node{a, b, c}}},
		{"a=1&b=2|c=3", Or{[]Node{And{[]Node{a, b}}, c}}},
		{"a=1|b=2&c=3", Or{[]Node{a, And{[]Node{b, c}}}}},
		{"(a=1|b=2)&c=3", And{[]Node{Or{[]Node{a, b}}, c}}},
		{"((a=1))", a},
		{"(a=1|b=2)|c=3", Or{[]Node{a, b, c}}},
		{"a=1&(b=2&c=3)", And{[]Node{a, b, c}}},
		{"a=&b=", And{[]Node{Eq{"a", ""}, Eq{"b", ""}}}},
	}
	for _, tt := range tests {
		got, err := Parse(tt.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", tt.in, err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Parse(%q) = %#v, want %#v", tt.in, got, tt.want)
		}
	}
}

// Printing a parsed query and parsing it again gives the same tree.
func TestParsePrintRoundTrip(t *testing.T) {
	for _, s := range []string{"a=1", "a=1&b=2|c=3", "(a=1|b=2)&c=3", "x=&(y=1|z=2&w=3)|v=a b"} {
		first, err := Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse(Print(first))
		if err != nil || !reflect.DeepEqual(again, first) {
			t.Errorf("%q -> %q -> %#v, %v", s, Print(first), again, err)
		}
	}
}

// T-QRY-02: every mistake is QUERY_SYNTAX and points at the right byte.
func TestParseErrors(t *testing.T) {
	deep := strings.Repeat("(", 65) + "a=1" + strings.Repeat(")", 65)
	tests := []struct {
		in   string
		pos  int
		says string
	}{
		{"", 0, "expected a field name"},
		{"=1", 0, "expected a field name"},
		{"name = John", 4, "expected '='"},
		{" name=John", 0, "expected a field name"},
		{"a=1&", 4, "expected a field name"},
		{"a=1|&b=2", 4, "expected a field name"},
		{"(a=1", 4, "expected ')'"},
		{"a=1)", 3, "unexpected ')'"},
		{"a=1=2", 3, "unexpected '='"},
		{"a.b=1", 1, "dotted field names are not supported"},
		{`a\b=1`, 1, "escapes"},
		{`a=x\y`, 3, "escapes"},
		{strings.Repeat("f", 256) + "=1", 0, "longer than 255"},
		{deep, 64, "parentheses"},
		{"a=" + strings.Repeat("x", 8191), 8192, "longer than 8192"},
	}
	for _, tt := range tests {
		_, err := Parse(tt.in)
		e, ok := errors.AsType[*util.Error](err)
		if !ok || e.Code != "QUERY_SYNTAX" {
			t.Errorf("Parse(%.20q) = %v, want QUERY_SYNTAX", tt.in, err)
			continue
		}
		if !strings.Contains(e.Msg, tt.says) || !strings.HasSuffix(e.Msg, fmt.Sprintf(" at position %d", tt.pos)) {
			t.Errorf("Parse(%.20q): %q, want %q at position %d", tt.in, e.Msg, tt.says, tt.pos)
		}
	}
}

// The limits themselves are allowed.
func TestParseAtTheLimits(t *testing.T) {
	ok := []string{
		strings.Repeat("(", 64) + "a=1" + strings.Repeat(")", 64),
		strings.Repeat("f", 255) + "=1",
		"a=" + strings.Repeat("x", 8190),
	}
	for _, s := range ok {
		if _, err := Parse(s); err != nil {
			t.Errorf("Parse(%.20q...): %v", s, err)
		}
	}
}
