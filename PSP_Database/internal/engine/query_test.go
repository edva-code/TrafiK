package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/query"
)

// run parses q and runs it on a collection.
func run(t *testing.T, db *DB, name, q string, offset, limit int) (QueryResult, error) {
	t.Helper()
	var n query.Node
	if q != "" {
		var err error
		if n, err = query.Parse(q); err != nil {
			t.Fatal(err)
		}
	}
	return db.Query(ctx, name, query.NewSelector(n), offset, limit)
}

// T-QRY-04: limit and offset page through the matches, and total counts
// them all.
func TestQueryPaging(t *testing.T) {
	db := openTest(t, 0)
	fillPeople(t, db, "people", 250, 16)

	for _, limit := range []int{0, -1, MaxLimit + 1} {
		if _, err := run(t, db, "people", "", 0, limit); code(err) != "INVALID_PARAMETER" {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
	if _, err := run(t, db, "people", "", -1, 10); code(err) != "INVALID_PARAMETER" {
		t.Errorf("offset -1: %v", err)
	}

	all, err := run(t, db, "people", "", 0, MaxLimit)
	if err != nil || all.Total != 250 || len(all.Records) != 250 || all.Plan != "full-scan" {
		t.Fatalf("everything: total %d, %d records, plan %s, %v", all.Total, len(all.Records), all.Plan, err)
	}
	// Pages of 100 put back together give the same list in the same order.
	var paged [][]byte
	for offset := 0; offset < 300; offset += 100 {
		res, err := run(t, db, "people", "", offset, 100)
		if err != nil || res.Total != 250 {
			t.Fatalf("offset %d: total %d, %v", offset, res.Total, err)
		}
		paged = append(paged, res.Records...)
	}
	if !slices.EqualFunc(paged, all.Records, slices.Equal) {
		t.Error("pages put together differ from the full list")
	}

	res, err := run(t, db, "people", "", 1000, 100)
	if err != nil || res.Total != 250 || len(res.Records) != 0 {
		t.Errorf("offset past the end: total %d, %d records, %v", res.Total, len(res.Records), err)
	}
	if _, err := run(t, db, "nope", "", 0, 10); code(err) != "NO_COLLECTION" {
		t.Errorf("missing collection: %v", err)
	}
}

// T-QRY-05 through the engine, and the plan each query got.
func TestQueryMatches(t *testing.T) {
	db := openTest(t, 0)
	db.CreateCollection(ctx, "people", "", 8)
	for i, r := range []string{
		`{"id":1,"age":34}`, `{"id":2,"age":34.0}`, `{"id":3,"age":"34"}`,
		`{"id":4,"age":35}`, `{"id":5,"name":"x"}`, `{"id":6,"age":"34.0"}`,
	} {
		if err := db.Insert(ctx, "people", record(t, r)); err != nil {
			t.Fatal(i, err)
		}
	}
	tests := []struct {
		q     string
		total int
		plan  string
	}{
		{"age=34", 3, "full-scan"},
		{"age=34.0", 1, "full-scan"},
		{"age=", 0, "full-scan"},
		{"id=4", 1, "primary-index"},
		{"id=4&age=34", 0, "primary-index"},
		{"id=1|id=2|id=5", 3, "primary-index"},
		{"id=1|age=35", 2, "full-scan"},
	}
	for _, tt := range tests {
		res, err := run(t, db, "people", tt.q, 0, 100)
		if err != nil || res.Total != tt.total || res.Plan != tt.plan {
			t.Errorf("%s: total %d plan %s (%v); want %d %s", tt.q, res.Total, res.Plan, err, tt.total, tt.plan)
		}
	}
}

// A cancelled request stops the scan within 64 page reads.
func TestQueryStopsWhenCancelled(t *testing.T) {
	db := openTest(t, 0)
	fillPeople(t, db, "people", 10, 4)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	db.View(ctx, func(v *View) error {
		src := &ctxSource{ctx: cancelled, src: v}
		for i := 1; i < 64; i++ {
			if _, err := src.Get(1); err != nil {
				t.Fatalf("read %d failed early: %v", i, err)
			}
		}
		if _, err := src.Get(1); err != context.Canceled {
			t.Errorf("read 64: %v, want context.Canceled", err)
		}
		return nil
	})
	if _, err := db.Query(cancelled, "people", query.NewSelector(nil), 0, 10); err == nil {
		t.Error("a query with a cancelled context ran")
	}
}

// deleteWhere parses q and deletes what it matches.
func deleteWhere(t *testing.T, db *DB, name, q string) int {
	t.Helper()
	n, err := query.Parse(q)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := db.DeleteWhere(ctx, name, query.NewSelector(n))
	if err != nil {
		t.Fatal(err)
	}
	return deleted
}

// A delete matching 500 records spread over many pages removes exactly
// those, and the counters follow.
func TestDeleteWhere(t *testing.T) {
	db := openTest(t, 0)
	db.CreateCollection(ctx, "people", "", 16)
	err := db.Update(ctx, func(tx *Tx) error {
		for i := range 2000 {
			body := fmt.Sprintf(`{"id":%d,"group":%d,"pad":"xxxxxxxxxxxxxxxxxxxxxxxx"}`, i, i%4)
			if err := tx.Insert("people", record(t, body)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if n := deleteWhere(t, db, "people", "group=1"); n != 500 {
		t.Errorf("deleted %d, want 500", n)
	}
	if res, _ := run(t, db, "people", "group=1", 0, 10); res.Total != 0 {
		t.Errorf("%d matches left", res.Total)
	}
	all, _ := run(t, db, "people", "", 0, MaxLimit)
	if all.Total != 1500 {
		t.Errorf("%d records left, want 1500", all.Total)
	}
	for i := range 2000 {
		_, err := db.Get(ctx, "people", fmt.Sprint(i))
		if gone := i%4 == 1; gone != (code(err) == "NO_RECORD") {
			t.Fatalf("record %d: %v", i, err)
		}
	}

	// The counters match what's really there.
	bytes := 0
	for _, r := range all.Records {
		key, _ := codec.PrimaryKey(record(t, string(r)), "id")
		bytes += 10 + len(key) + len(r)
	}
	if n, b := counts(t, db, "people"); n != 1500 || b != uint64(bytes) {
		t.Errorf("counters %d records, %d bytes; want 1500, %d", n, b, bytes)
	}

	if n := deleteWhere(t, db, "people", "id=0|id=4|id=1"); n != 2 {
		t.Errorf("deleting by key: %d, want 2 (id 1 was already gone)", n)
	}
	if n := deleteWhere(t, db, "people", "group=9"); n != 0 {
		t.Errorf("deleted %d with no matches", n)
	}
}
