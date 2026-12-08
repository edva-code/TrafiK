package query

import (
	"reflect"
	"testing"
)

func TestPrint(t *testing.T) {
	a, b, c := Eq{"a", "1"}, Eq{"b", "2"}, Eq{"c", "3"}
	tests := []struct {
		tree Node
		want string
	}{
		{a, "a=1"},
		{Eq{"name", ""}, "name="},
		{Eq{"name", "John Smith"}, "name=John Smith"},
		{And{[]Node{a, b}}, "a=1&b=2"},
		{Or{[]Node{a, b, c}}, "a=1|b=2|c=3"},
		{Or{[]Node{And{[]Node{a, b}}, c}}, "a=1&b=2|c=3"},
		{And{[]Node{Or{[]Node{a, b}}, c}}, "(a=1|b=2)&c=3"},
		{And{[]Node{a, Or{[]Node{b, And{[]Node{a, c}}}}}}, "a=1&(b=2|a=1&c=3)"},
	}
	for _, tt := range tests {
		if got := Print(tt.tree); got != tt.want {
			t.Errorf("Print(%v) = %q, want %q", tt.tree, got, tt.want)
		}
	}
}

func TestFlatten(t *testing.T) {
	a, b, c, d := Eq{"a", "1"}, Eq{"b", "2"}, Eq{"c", "3"}, Eq{"d", "4"}
	tests := []struct{ in, want Node }{
		{a, a},
		{Or{[]Node{Or{[]Node{a, b}}, c}}, Or{[]Node{a, b, c}}},
		{And{[]Node{a, And{[]Node{b, And{[]Node{c, d}}}}}}, And{[]Node{a, b, c, d}}},
		// An And inside an Or is a different kind, so it stays.
		{Or{[]Node{And{[]Node{a, b}}, Or{[]Node{c, d}}}}, Or{[]Node{And{[]Node{a, b}}, c, d}}},
	}
	for _, tt := range tests {
		if got := flatten(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("flatten(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
