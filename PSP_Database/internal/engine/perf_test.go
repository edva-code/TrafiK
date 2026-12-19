package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/edva-code/TrafiK/internal/query"
)

// T-PRF-01 and T-PRF-02: 100,000 records of about 1 KB, with real fsync.
// Takes a minute or two, so it only runs when asked:
//
//	TRAFIK_PERF=1 go test -run TestPerformance -v ./internal/engine
//
// Run it without -race and on a Linux path (not /mnt/c in WSL).
func TestPerformance(t *testing.T) {
	if os.Getenv("TRAFIK_PERF") == "" {
		t.Skip("set TRAFIK_PERF=1 to run")
	}
	const n = 100_000
	path := filepath.Join(t.TempDir(), "perf.db")
	db, err := openReady(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Enough buckets that chains stay short at 100k records (about 1.5 pages each).
	if _, err := db.CreateCollection(ctx, "people", "", 16384); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 1000)

	// Durable inserts: each is acknowledged only after its fsync.
	writes := make([]time.Duration, n)
	start := time.Now()
	for i := range n {
		rec := record(t, fmt.Sprintf(`{"id":"%d","pad":"%s"}`, i, pad))
		t0 := time.Now()
		if err := db.Insert(ctx, "people", rec); err != nil {
			t.Fatal(err)
		}
		writes[i] = time.Since(t0)
	}
	insertTime := time.Since(start)

	// Primary key lookups.
	reads := make([]time.Duration, n)
	for i := range n {
		t0 := time.Now()
		if _, err := db.Get(ctx, "people", fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
		reads[i] = time.Since(t0)
	}

	// Full scan: a query on a field that isn't the key reads every record.
	sel, _ := query.Parse("pad=none")
	_, bytes := counts(t, db, "people")
	t0 := time.Now()
	if _, err := db.Query(ctx, "people", query.NewSelector(sel), 0, 1); err != nil {
		t.Fatal(err)
	}
	scan := time.Since(t0)

	// T-PRF-02: open after a clean close.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t0 = time.Now()
	db, err = openReady(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	open := time.Since(t0)
	db.Close()

	pct := func(d []time.Duration, p int) time.Duration {
		slices.Sort(d)
		return d[len(d)*p/100]
	}
	t.Logf("records:              %d × ~1 KB", n)
	t.Logf("durable inserts:      %.0f /s  (p50 %v, p99 %v)", n/insertTime.Seconds(), pct(writes, 50), pct(writes, 99))
	t.Logf("primary key lookup:   p50 %v, p99 %v", pct(reads, 50), pct(reads, 99))
	t.Logf("full scan:            %.0f MB/s  (%d MB in %v)", float64(bytes)/1e6/scan.Seconds(), bytes/1e6, scan)
	t.Logf("open after clean close: %v", open)
	if open > 50*time.Millisecond {
		t.Errorf("clean open took %v, want under 50 ms", open)
	}
}
