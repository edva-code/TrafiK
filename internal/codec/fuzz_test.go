package codec

import (
	"bytes"
	"errors"
	"strconv"
	"testing"

	"encoding/json/jsontext"

	"github.com/edva-code/TrafiK/internal/util"
)

// Fuzz tests feed in lots of random input to find crashes. A normal
// `go test` only runs the example inputs given with f.Add; to really fuzz,
// run e.g. `go test ./internal/codec -fuzz FuzzIntake -fuzztime 60s`.

// T-COD-F1: no body can crash Intake. Any error is one of ours (so the API
// answers 400, not 500), and a stored record reads back the same.
func FuzzIntake(f *testing.F) {
	for _, s := range []string{
		`{"id":"42","name":"John"}`, `{}`, `{"a":{"b":[1,2,{"c":null}]}}`,
		`{"a":1,"a":2}`, `[1]`, `{"n":1e400}`, `{"s":"é😀"}`, ` {"x" : 1.50 } `,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		rec, err := Intake(body)
		if err != nil {
			if _, ok := errors.AsType[*util.Error](err); !ok {
				t.Fatalf("error is not a *util.Error: %v", err)
			}
			return
		}
		again, err := Intake(rec.Raw)
		if err != nil {
			t.Fatalf("stored form %s was refused: %v", rec.Raw, err)
		}
		if !bytes.Equal(again.Raw, rec.Raw) {
			t.Fatalf("stored form changed: %s -> %s", rec.Raw, again.Raw)
		}
	})
}

// The canonical text of a number must stand for exactly the same float64.
func FuzzCanonicalNumber(f *testing.F) {
	for _, s := range []string{"0", "-0", "34.0", "3.4e1", "1e21", "1e-7", "123456789.123456789", "1e400"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if jsontext.Value(s).Kind() != jsontext.KindNumber || !jsontext.Value(s).IsValid() {
			return // only valid JSON numbers are interesting here
		}
		text, ok := Canonical(jsontext.Value(s))
		if !ok {
			return
		}
		want, _ := strconv.ParseFloat(s, 64)
		got, err := strconv.ParseFloat(text, 64)
		if err != nil || got != want {
			t.Fatalf("%s -> %q, which reads back as %v, not %v", s, text, got, want)
		}
	})
}

// No byte string can crash DecodeEntry, and what it returns adds up.
func FuzzDecodeEntry(f *testing.F) {
	f.Add(EncodeEntry("42", []byte(`{"id":"42"}`)))
	f.Add([]byte{})
	f.Add(make([]byte, 10))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := DecodeEntry(b)
		if err != nil {
			return
		}
		if 10+len(e.Key)+len(e.Payload) != len(b) {
			t.Fatalf("parts don't add up: key %d + payload %d + 10 != %d", len(e.Key), len(e.Payload), len(b))
		}
	})
}
