package codec

import (
	"errors"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// nest builds an object nested n levels deep: n=2 gives {"a":{}}.
func nest(n int) string {
	return strings.Repeat(`{"a":`, n-1) + "{}" + strings.Repeat("}", n-1)
}

// codeOf returns the error code of err, or "" if it isn't one of ours.
func codeOf(err error) string {
	if e, ok := errors.AsType[*util.Error](err); ok {
		return e.Code
	}
	return ""
}

// T-COD-04: bodies that must be refused.
func TestValidateRejects(t *testing.T) {
	bad := map[string]string{
		"empty":             ``,
		"only spaces":       `   `,
		"array":             `[1,2]`,
		"number":            `42`,
		"string":            `"hi"`,
		"not JSON":          `{name: John}`,
		"cut short":         `{"a":1`,
		"duplicate name":    `{"a":1,"a":2}`,
		"invalid UTF-8":     "{\"a\":\"\xff\"}",
		"trailing garbage":  `{"a":1} x`,
		"two objects":       `{"a":1}{"b":2}`,
		"33 levels deep":    nest(33),
		"deep inside array": `{"a":[` + nest(32) + `]}`,
	}
	for name, body := range bad {
		if err := Validate([]byte(body)); codeOf(err) != "INVALID_JSON" {
			t.Errorf("%s: want INVALID_JSON, got %v", name, err)
		}
	}
}

func TestValidateAccepts(t *testing.T) {
	good := map[string]string{
		"simple":          `{"id":"42","name":"John"}`,
		"empty object":    `{}`,
		"spaces around":   " \n {\"a\": 1} \n ",
		"32 levels deep":  nest(32),
		"all value kinds": `{"s":"x","n":-1.5e3,"t":true,"f":false,"z":null,"o":{"k":[1,{}]}}`,
	}
	for name, body := range good {
		if err := Validate([]byte(body)); err != nil {
			t.Errorf("%s: should be accepted, got %v", name, err)
		}
	}
}

// T-COD-03: the canonical text of each kind of JSON value.
func TestCanonical(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{`34`, "34", true},
		{`34.0`, "34", true},
		{`3.4e1`, "34", true},
		{`-0`, "0", true},
		{`-0.0`, "0", true},
		{`1.50`, "1.5", true},
		{`-12.25`, "-12.25", true},
		{`1e21`, "1000000000000000000000", true},
		{`1e400`, "", false}, // too big for a float64: no canonical text
		{`"John"`, "John", true},
		{`"AB"`, "AB", true}, // escapes are decoded
		{`""`, "", true},
		{`true`, "true", true},
		{`false`, "false", true},
		{`null`, "null", true},
		{`{"a":1}`, "", false},
		{`[1,2]`, "", false},
	}
	for _, tt := range tests {
		got, ok := Canonical([]byte(tt.raw))
		if got != tt.want || ok != tt.ok {
			t.Errorf("Canonical(%s) = %q, %v; want %q, %v", tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}

// T-COD-04: what Intake keeps.
func TestIntake(t *testing.T) {
	rec, err := Intake([]byte(`{ "b" : 1 , "a" : 1.50, "n": {"x": [1, 2]}, "s": "A" }`))
	if err != nil {
		t.Fatal(err)
	}

	// Spaces are gone, but field order and the way numbers and strings
	// were written stay exactly as sent.
	if want := `{"b":1,"a":1.50,"n":{"x":[1,2]},"s":"A"}`; string(rec.Raw) != want {
		t.Errorf("Raw = %s, want %s", rec.Raw, want)
	}

	// Fields holds the canonical text of each top-level value that has one.
	want := map[string]string{"b": "1", "a": "1.5", "s": "A"}
	if len(rec.Fields) != len(want) {
		t.Errorf("Fields = %v, want %v", rec.Fields, want)
	}
	for k, v := range want {
		if rec.Fields[k] != v {
			t.Errorf("Fields[%q] = %q, want %q", k, rec.Fields[k], v)
		}
	}
}

func TestIntakeRejectsBadJSON(t *testing.T) {
	if _, err := Intake([]byte(`{"a":1,"a":2}`)); codeOf(err) != "INVALID_JSON" {
		t.Errorf("want INVALID_JSON, got %v", err)
	}
}

// Fields gives the canonical text of only the fields asked for.
func TestFields(t *testing.T) {
	raw := []byte(`{"id":"42","age":34.0,"tags":["a"],"name":"John","x":null}`)
	got, err := Fields(raw, map[string]bool{"age": true, "name": true, "tags": true, "missing": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["age"] != "34" || got["name"] != "John" {
		t.Errorf("Fields = %v, want age 34 and name John only", got)
	}

	if _, err := Fields([]byte(`{"id":`), map[string]bool{"id": true}); err == nil {
		t.Error("broken JSON gave no error")
	}
	if _, err := Fields([]byte(`[1]`), map[string]bool{"id": true}); err == nil {
		t.Error("an array gave no error")
	}
}
