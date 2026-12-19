package codec

import (
	"math"
	"strconv"

	"encoding/json/jsontext"

	"github.com/edva-code/TrafiK/internal/util"
)

// maxWholeNumber is 2^53: above it a float64 can't hold every whole number,
// so two different keys could end up looking the same.
const maxWholeNumber = 1 << 53

// PrimaryKey finds a record's key: the canonical text of its primary field.
// The field must be a string of 1 to 255 bytes, or a whole number no bigger
// than 2^53. Because we use the canonical text, the number 42 and the
// string "42" are the same key.
func PrimaryKey(rec Record, field string) (string, error) {
	kind, present := rec.kinds[field]
	if !present {
		return "", util.ErrMissingKey(field)
	}
	text, hasText := rec.Fields[field]

	switch kind {
	case jsontext.KindString:
		if len(text) >= 1 && len(text) <= 255 {
			return text, nil
		}
	case jsontext.KindNumber:
		if hasText {
			f, _ := strconv.ParseFloat(text, 64)
			if f == math.Trunc(f) && math.Abs(f) <= maxWholeNumber {
				return text, nil
			}
		}
	}
	return "", util.ErrInvalidKey("the key must be a string of 1 to 255 bytes or a whole number up to 2^53")
}
