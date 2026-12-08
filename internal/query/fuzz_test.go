package query

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// T-QRY-F1: no query text can crash the parser. Errors are always
// QUERY_SYNTAX with a position inside the text, and a parsed query printed
// and parsed again gives the same tree.
//
// To really fuzz: go test ./internal/query -fuzz FuzzParse -fuzztime 60s
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"a=1", "a=1&b=2|c=3", "(a=1|b=2)&c=3", "name=John Smith", "a=", "((a=1))",
		"", "a = 1", "a.b=1", `a=\x`, "(a=1", "a=1)", "|", "a=1&&b=2", "é=1",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := Parse(s)
		if err != nil {
			e, ok := errors.AsType[*util.Error](err)
			if !ok || e.Code != "QUERY_SYNTAX" {
				t.Fatalf("error is not QUERY_SYNTAX: %v", err)
			}
			if pos := errorPos(t, e.Msg); pos < 0 || pos > len(s) {
				t.Fatalf("position %d is outside the %d-byte query", pos, len(s))
			}
			return
		}
		again, err := Parse(Print(n))
		if err != nil {
			t.Fatalf("printed form %q was refused: %v", Print(n), err)
		}
		if !reflect.DeepEqual(again, n) {
			t.Fatalf("%q -> %q gave a different tree", s, Print(n))
		}
	})
}

// errorPos reads N back out of a message ending in "at position N".
func errorPos(t *testing.T, msg string) int {
	_, after, found := strings.Cut(msg, " at position ")
	pos, err := strconv.Atoi(after)
	if !found || err != nil {
		t.Fatalf("no position in %q", msg)
	}
	return pos
}
