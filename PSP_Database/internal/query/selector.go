package query

import (
	"slices"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/util"
)

// The two ways a query can be answered, as shown in the response's "plan".
const (
	PlanFullScan     = "full-scan"     // read every bucket of the collection
	PlanPrimaryIndex = "primary-index" // read only the buckets the key can be in
)

// Selector is a parsed query ready to run: it says which buckets to read
// (Plan) and whether a record matches (Match). The engine uses it without
// knowing anything about the query language.
type Selector struct {
	node   Node            // nil means "every record"
	fields map[string]bool // the fields the query looks at
}

// NewSelector makes a Selector for a parsed query. A nil query matches
// every record.
func NewSelector(n Node) *Selector {
	s := &Selector{node: n, fields: make(map[string]bool)}
	collectFields(n, s.fields)
	return s
}

func collectFields(n Node, into map[string]bool) {
	switch n := n.(type) {
	case Eq:
		into[n.Field] = true
	case And:
		for _, c := range n.Children {
			collectFields(c, into)
		}
	case Or:
		for _, c := range n.Children {
			collectFields(c, into)
		}
	}
}

// Plan says which buckets to read: a sorted list with no repeats, or nil
// for all of them. It can use the index when every record that could match
// must have a known key: the query is key=v, or an And with a key=v in it,
// or an Or where every branch is like that.
//
// The value is hashed exactly as written (not canonicalised), the same way
// Match compares it, so the index and a full scan always find the same
// records.
func (s *Selector) Plan(primaryField string, bucketCount uint32) ([]uint32, string) {
	if s.node == nil {
		return nil, PlanFullScan
	}
	buckets, ok := bucketsFor(s.node, primaryField, bucketCount)
	if !ok {
		return nil, PlanFullScan
	}
	slices.Sort(buckets)
	return slices.Compact(buckets), PlanPrimaryIndex
}

// bucketsFor returns the buckets every match of n must be in, and false if
// a match could be anywhere.
func bucketsFor(n Node, primaryField string, bucketCount uint32) ([]uint32, bool) {
	switch n := n.(type) {
	case Eq:
		if n.Field != primaryField {
			return nil, false
		}
		return []uint32{util.Bucket(util.FNV1a64([]byte(n.Value)), bucketCount)}, true
	case And:
		// A match must pass every child, so any child that knows its
		// buckets is enough.
		for _, c := range n.Children {
			if b, ok := bucketsFor(c, primaryField, bucketCount); ok {
				return b, true
			}
		}
	case Or:
		// A match can come from any child, so all of them must know.
		var all []uint32
		for _, c := range n.Children {
			b, ok := bucketsFor(c, primaryField, bucketCount)
			if !ok {
				return nil, false
			}
			all = append(all, b...)
		}
		return all, true
	}
	return nil, false
}

// Match says whether a stored record (its JSON) matches the query.
func (s *Selector) Match(payload []byte) (bool, error) {
	if s.node == nil {
		return true, nil
	}
	fields, err := codec.Fields(payload, s.fields)
	if err != nil {
		return false, err
	}
	return matches(s.node, fields), nil
}

// matches checks n against a record's fields. A field the record doesn't
// have never matches, not even field= with an empty value.
func matches(n Node, fields map[string]string) bool {
	switch n := n.(type) {
	case Eq:
		v, ok := fields[n.Field]
		return ok && v == n.Value
	case And:
		for _, c := range n.Children {
			if !matches(c, fields) {
				return false
			}
		}
		return true
	case Or:
		for _, c := range n.Children {
			if matches(c, fields) {
				return true
			}
		}
	}
	return false
}
