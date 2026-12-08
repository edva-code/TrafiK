package query

import (
	"reflect"
	"testing"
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
