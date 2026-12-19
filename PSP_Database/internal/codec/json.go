package codec

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"

	"encoding/json/jsontext"

	"github.com/edva-code/TrafiK/internal/util"
)

// maxDepth is how deeply objects and arrays may be nested inside a record.
// The record itself counts as level 1.
const maxDepth = 32

// Record is a record as we store it, plus what we need to search it.
type Record struct {
	// Raw is the JSON exactly as sent, minus extra spaces and newlines.
	// Field order and the way numbers were written (1.50, 3e2) are kept.
	Raw []byte

	// Fields maps each top-level field name to its canonical text, the form
	// queries compare against. Objects and arrays have none, so they're left out.
	Fields map[string]string

	// kinds remembers what type each top-level field was (string, number, ...),
	// because the primary key rules depend on it.
	kinds map[string]jsontext.Kind
}

// Validate checks that body is one JSON object we're willing to store. Any
// problem gives 400 INVALID_JSON.
//
// It walks the JSON one token at a time ({, "name", 42, }, ...). That lets
// us check the nesting depth as we go. The decoder itself already refuses
// repeated field names and broken UTF-8.
func Validate(body []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(body))

	first, err := dec.ReadToken()
	if err == io.EOF {
		return util.ErrInvalidJSON("the body is empty")
	}
	if err != nil {
		return util.ErrInvalidJSON(err.Error())
	}
	if first.Kind() != jsontext.KindBeginObject {
		return util.ErrInvalidJSON("a record must be a JSON object")
	}

	// StackDepth is how many objects/arrays we're inside right now. When it
	// drops back to 0, we've read the closing } of the record.
	for dec.StackDepth() > 0 {
		if _, err := dec.ReadToken(); err != nil {
			return util.ErrInvalidJSON(err.Error())
		}
		if dec.StackDepth() > maxDepth {
			return util.ErrInvalidJSON(fmt.Sprintf("nested more than %d levels deep", maxDepth))
		}
	}

	// Nothing may follow the record, apart from spaces.
	if _, err := dec.ReadToken(); err != io.EOF {
		return util.ErrInvalidJSON("unexpected data after the JSON object")
	}
	return nil
}

// Intake turns a request body into a Record: it validates it, strips the
// extra spaces, and works out the canonical text of each top-level field.
func Intake(body []byte) (Record, error) {
	if err := Validate(body); err != nil {
		return Record{}, err
	}

	raw := jsontext.Value(bytes.Clone(body))
	if err := raw.Compact(); err != nil {
		return Record{}, util.ErrInvalidJSON(err.Error())
	}

	rec := Record{
		Raw:    raw,
		Fields: make(map[string]string),
		kinds:  make(map[string]jsontext.Kind),
	}

	err := eachField(raw, func(name string, value jsontext.Value) {
		rec.kinds[name] = value.Kind()
		if text, ok := Canonical(value); ok {
			rec.Fields[name] = text
		}
	})
	if err != nil {
		return Record{}, util.ErrInvalidJSON(err.Error())
	}
	return rec, nil
}

// Fields reads the canonical text of just the named top-level fields of a
// stored record, which is all a query needs to check it. Fields that are
// missing, or are objects or arrays, are left out.
func Fields(raw []byte, names map[string]bool) (map[string]string, error) {
	out := make(map[string]string, len(names))
	err := eachField(raw, func(name string, value jsontext.Value) {
		if !names[name] {
			return
		}
		if text, ok := Canonical(value); ok {
			out[name] = text
		}
	})
	if err != nil {
		return nil, util.ErrCorrupt("stored record is not valid JSON: " + err.Error())
	}
	return out, nil
}

// eachField calls fn with the name and value of each top-level field of a
// JSON object. It doesn't look inside the values, which keeps it quick.
func eachField(raw []byte, fn func(name string, value jsontext.Value)) error {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	first, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if first.Kind() != jsontext.KindBeginObject {
		return errors.New("not a JSON object")
	}
	for dec.PeekKind() != jsontext.KindEndObject {
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}
		name := tok.String() // copy it now: the token is gone after the next read
		value, err := dec.ReadValue()
		if err != nil {
			return err
		}
		fn(name, value)
	}
	return nil
}

// Canonical gives the text we compare a JSON value by, so that values that
// mean the same thing match: 34, 34.0 and 3.4e1 all become "34".
//
//	string           -> the string itself, with escapes like A decoded
//	number           -> the shortest plain decimal for its float64 value
//	true/false/null  -> "true", "false", "null"
//	object/array     -> none (ok is false); they never match a query
//
// A number too big for a float64 (like 1e400) also has none.
func Canonical(raw jsontext.Value) (text string, ok bool) {
	switch raw.Kind() {
	case jsontext.KindString:
		s, err := jsontext.AppendUnquote(nil, raw)
		return string(s), err == nil
	case jsontext.KindNumber:
		return canonicalNumber(string(raw))
	case jsontext.KindTrue:
		return "true", true
	case jsontext.KindFalse:
		return "false", true
	case jsontext.KindNull:
		return "null", true
	}
	return "", false
}

func canonicalNumber(s string) (string, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if errors.Is(err, strconv.ErrRange) && (f > 1 || f < -1) {
		return "", false // too big: ParseFloat gave us infinity
	}
	if f == 0 {
		return "0", true // so that -0 and 0 are the same
	}
	// 'f' means never use exponents (1e21 -> 1000000000000000000000),
	// -1 means use as few digits as it takes to get the same float back.
	return strconv.FormatFloat(f, 'f', -1, 64), true
}
