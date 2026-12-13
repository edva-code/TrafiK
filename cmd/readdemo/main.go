// Command readdemo sends many read requests at the same time to show that
// the server answers them in parallel (requirement S1).
//
// Start the server with a read delay so the reads are long enough to see:
//
//	trafikd -db demo.db -demo-read-delay=200ms
//	readdemo
//
// Phase 1: 16 full-scan reads at once; the timeline shows them overlapping.
// Phase 2: the same reads plus one write that deletes 100 records. The write
// runs alone, and every read sees a total that is a multiple of 100, so no
// read ever sees the delete half done.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var server string

func main() {
	flag.StringVar(&server, "addr", "http://127.0.0.1:7070", "server address")
	n := flag.Int("readers", 16, "reads to run at once")
	records := flag.Int("records", 1000, "records to seed (a multiple of 100)")
	flag.Parse()
	if *records < 100 || *records%100 != 0 {
		fmt.Fprintln(os.Stderr, "-records must be a positive multiple of 100")
		os.Exit(2)
	}
	if *n < 1 {
		fmt.Fprintln(os.Stderr, "-readers must be at least 1")
		os.Exit(2)
	}
	if err := run(*n, *records); err != nil {
		fmt.Fprintln(os.Stderr, "readdemo:", err)
		os.Exit(1)
	}
}

func run(n, records int) error {
	if err := seed(records); err != nil {
		return err
	}

	fmt.Printf("Phase 1: %d reads at once\n", n)
	spans, err := race(n, false)
	if err != nil {
		return err
	}
	print(spans)
	var stats struct{ ReadersMax int }
	if err := call("GET", "/stats", nil, &stats); err != nil {
		return err
	}
	fmt.Printf("server /stats readersMax: %d\n\n", stats.ReadersMax)

	fmt.Printf("Phase 2: %d reads and 1 write deleting 100 records\n", n)
	spans, err = race(n, true)
	if err != nil {
		return err
	}
	print(spans)
	for _, s := range spans {
		if !s.write && s.total%100 != 0 {
			return fmt.Errorf("a read saw %d records: the delete was seen half done", s.total)
		}
	}
	fmt.Println("every read saw a multiple of 100 records: no half-done write was seen")
	return nil
}

// seed creates the people collection and inserts ids 0..records-1, 100 per
// group. Records that already exist are left as they are, so a run after
// phase 2 puts the deleted group back.
func seed(records int) error {
	call("POST", "/collections", map[string]string{"name": "people"}, nil) // fine if it exists
	for i := range records {
		rec := map[string]string{"id": fmt.Sprint(i), "group": fmt.Sprint("g", i/100)}
		if err := call("POST", "/people", rec, nil); err != nil && !strings.Contains(err.Error(), "409") {
			return err
		}
	}
	return nil
}

type span struct {
	start, end time.Duration
	write      bool
	total      int
}

// race runs n full-scan reads at once, plus one delete halfway through if
// withWrite is set, and returns when each started and ended.
func race(n int, withWrite bool) ([]span, error) {
	size := n
	if withWrite {
		size++
	}
	spans := make([]span, size) // full length up front: no append while goroutines read spans
	errs := make(chan error, n+1)
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := range n {
		if withWrite && i == n/2 {
			spans[n].write = true
			wg.Go(func() {
				s := &spans[n]
				s.start = time.Since(t0)
				errs <- call("DELETE", "/people?query=group%3Dg0", nil, nil)
				s.end = time.Since(t0)
			})
			time.Sleep(10 * time.Millisecond) // let the write queue before the rest of the reads
		}
		wg.Go(func() {
			s := &spans[i]
			s.start = time.Since(t0)
			var res struct{ Total int }
			errs <- call("GET", "/people?limit=1", nil, &res)
			s.end = time.Since(t0)
			s.total = res.Total
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return spans, nil
}

// print draws one bar per request on a shared time axis and sums them up.
func print(spans []span) {
	const width = 60
	var wall, sum time.Duration
	for _, s := range spans {
		wall = max(wall, s.end)
		sum += s.end - s.start
	}
	for i, s := range spans {
		from := int(int64(width) * int64(s.start) / int64(wall))
		to := max(from+1, int(int64(width)*int64(s.end)/int64(wall)))
		name, mark, note := fmt.Sprintf("reader %2d", i), "■", fmt.Sprintf("total %d", s.total)
		if s.write {
			name, mark, note = "writer   ", "W", "delete group g0"
		}
		bar := strings.Repeat(" ", from) + strings.Repeat(mark, to-from) + strings.Repeat(" ", width-to)
		fmt.Printf("%s |%s| %4d ms  %s\n", name, bar, (s.end - s.start).Milliseconds(), note)
	}
	fmt.Printf("max overlapping (client side): %d\n", maxOverlap(spans))
	fmt.Printf("wall time %d ms vs sum of durations %d ms  ->  %.1fx parallel\n",
		wall.Milliseconds(), sum.Milliseconds(), float64(sum)/float64(wall))
}

// maxOverlap is the most requests in flight at any one moment.
func maxOverlap(spans []span) int {
	most := 0
	for _, a := range spans {
		n := 0
		for _, b := range spans {
			if b.start <= a.start && a.start < b.end {
				n++
			}
		}
		most = max(most, n)
	}
	return most
}

// call sends one request and decodes the JSON reply into out, if given.
func call(method, path string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(method, server+path, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
