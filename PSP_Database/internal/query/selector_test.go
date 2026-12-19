package query

import (
	"slices"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

// bucketOf is where key lives in a collection with 64 buckets.
func bucketOf(key string) uint32 {
	return util.Bucket(util.FNV1a64([]byte(key)), 64)
}

func selector(t *testing.T, q string) *Selector {
	t.Helper()
	n, err := Parse(q)
	if err != nil {
		t.Fatal(err)
	}
	return NewSelector(n)
}

// T-QRY-03: which plan each shape of query gets, with "id" as the key.
func TestPlan(t *testing.T) {
	both := []uint32{bucketOf("1"), bucketOf("42")}
	slices.Sort(both)
	tests := []struct {
		q       string
		plan    string
		buckets []uint32
	}{
		{"id=42", PlanPrimaryIndex, []uint32{35}}, // the worked example
		{"id=42&name=John", PlanPrimaryIndex, []uint32{35}},
		{"name=John&id=42", PlanPrimaryIndex, []uint32{35}},
		{"id=1|id=42", PlanPrimaryIndex, both},
		{"id=42|id=42&age=3", PlanPrimaryIndex, []uint32{35}}, // same bucket only once
		{"(id=1|id=42)&name=John", PlanPrimaryIndex, both},
		{"id=1|name=John", PlanFullScan, nil},
		{"name=John", PlanFullScan, nil},
		{"ID=42", PlanFullScan, nil},                              // field names are case-sensitive
		{"id=42.0", PlanPrimaryIndex, []uint32{bucketOf("42.0")}}, // hashed as written
	}
	for _, tt := range tests {
		buckets, plan := selector(t, tt.q).Plan("id", 64)
		if plan != tt.plan || !slices.Equal(buckets, tt.buckets) {
			t.Errorf("%s: %s %v, want %s %v", tt.q, plan, buckets, tt.plan, tt.buckets)
		}
	}

	if buckets, plan := NewSelector(nil).Plan("id", 64); plan != PlanFullScan || buckets != nil {
		t.Errorf("no query: %s %v", plan, buckets)
	}
}

// T-QRY-05: values are compared with the field's canonical text.
func TestMatch(t *testing.T) {
	tests := []struct {
		q, record string
		want      bool
	}{
		{"age=34", `{"age":34}`, true},
		{"age=34", `{"age":34.0}`, true},
		{"age=34", `{"age":"34"}`, true},
		{"age=34", `{"age":3.4e1}`, true},
		{"age=34.0", `{"age":34}`, false}, // the query value is not canonicalised
		{"age=34.0", `{"age":"34.0"}`, true},
		{"name=john", `{"name":"John"}`, false}, // case-sensitive
		{"name=John Smith", `{"name":"John Smith"}`, true},
		{"name=", `{"name":""}`, true},
		{"name=", `{"age":1}`, false}, // a missing field never matches
		{"x=null", `{"x":null}`, true},
		{"x=true", `{"x":true}`, true},
		{"tags=a", `{"tags":["a"]}`, false}, // arrays never match
		{"a=1&b=2", `{"a":1,"b":2}`, true},
		{"a=1&b=2", `{"a":1,"b":3}`, false},
		{"a=9|b=2", `{"a":1,"b":2}`, true},
		{"(a=9|b=2)&c=3", `{"a":1,"b":2}`, false},
	}
	for _, tt := range tests {
		got, err := selector(t, tt.q).Match([]byte(tt.record))
		if err != nil || got != tt.want {
			t.Errorf("%s on %s: %v, %v; want %v", tt.q, tt.record, got, err, tt.want)
		}
	}

	if ok, _ := NewSelector(nil).Match([]byte(`{}`)); !ok {
		t.Error("no query should match every record")
	}
}
