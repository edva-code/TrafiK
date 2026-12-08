package engine

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/edva-code/TrafiK/internal/query"
)

// fullScan runs a query without the index, whatever its shape.
type fullScan struct{ *query.Selector }

func (fullScan) Plan(string, uint32) ([]uint32, string) { return nil, "full-scan" }

// randomQuery builds a random query over the fields id, a and b. Leaves
// are mostly on id, so many queries can use the index.
func randomQuery(r *rand.Rand, depth int) query.Node {
	if depth == 0 || r.IntN(3) == 0 {
		switch r.IntN(4) {
		case 0:
			return query.Eq{Field: "a", Value: fmt.Sprint(r.IntN(6))}
		case 1:
			return query.Eq{Field: "b", Value: []string{"x", "y", "z", ""}[r.IntN(4)]}
		}
		// Mostly keys that exist (even ones are numbers, odd ones strings
		// starting with s), sometimes ones that don't or that are written
		// in a non-canonical way.
		i := r.IntN(300)
		v := fmt.Sprint(i)
		if i%2 == 1 {
			v = fmt.Sprint("s", i)
		}
		if r.IntN(4) == 0 {
			v = []string{"1.0", "007", "-0", "s2", "999"}[r.IntN(5)]
		}
		return query.Eq{Field: "id", Value: v}
	}
	children := make([]query.Node, 2+r.IntN(3))
	for i := range children {
		children[i] = randomQuery(r, depth-1)
	}
	if r.IntN(2) == 0 {
		return query.And{Children: children}
	}
	return query.Or{Children: children}
}

// T-QRY-06: for random queries, the primary-index plan returns exactly what
// a full scan returns, in the same order, and pages the same way.
func TestPlansAgree(t *testing.T) {
	db := openTest(t, 0)
	db.CreateCollection(ctx, "people", "", 32)
	r := rand.New(rand.NewPCG(1, 2))
	err := db.Update(ctx, func(tx *Tx) error {
		for i := range 300 {
			id := fmt.Sprint(i)
			if i%2 == 1 {
				id = fmt.Sprintf(`"s%d"`, i)
			}
			body := fmt.Sprintf(`{"id":%s,"a":%d,"b":%q}`, id, r.IntN(6), []string{"x", "y", "z", ""}[r.IntN(4)])
			if err := tx.Insert("people", record(t, body)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	indexed, found := 0, 0 // queries that used the index, and those that found something
	for range 500 {
		// Going through the printer and parser makes sure the tree is one
		// the parser could have made.
		n, err := query.Parse(query.Print(randomQuery(r, 3)))
		if err != nil {
			t.Fatal(err)
		}
		s := query.NewSelector(n)
		for _, limit := range []int{MaxLimit, 3} {
			got, err := db.Query(ctx, "people", s, 1, limit)
			if err != nil {
				t.Fatal(err)
			}
			want, err := db.Query(ctx, "people", fullScan{s}, 1, limit)
			if err != nil {
				t.Fatal(err)
			}
			if got.Total != want.Total || !slices.EqualFunc(got.Records, want.Records, slices.Equal) {
				t.Fatalf("%s (limit %d): %s found %d, full scan found %d", query.Print(n), limit, got.Plan, got.Total, want.Total)
			}
			if got.Plan == "primary-index" && limit == 3 {
				indexed++
				if got.Total > 0 {
					found++
				}
			}
		}
	}
	// Make sure the test really compared the two plans often enough.
	if indexed < 100 || found < 30 {
		t.Errorf("only %d of 500 queries used the index, %d of them found records", indexed, found)
	}
	t.Logf("%d queries used the index, %d of them found records", indexed, found)
}
