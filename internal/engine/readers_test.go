package engine

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/edva-code/TrafiK/internal/query"
)

// S1: reads run at the same time.

const readers = 16

// openPeople opens a database with a few records to scan.
func openPeople(t *testing.T, o Options) *DB {
	t.Helper()
	o.NoSync = true
	db, err := openReady(filepath.Join(t.TempDir(), "x.db"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	for _, body := range baseline {
		if err := db.Insert(ctx, "people", record(t, body)); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// rendezvous starts 16 full scans, each of which waits inside its read lock
// until all 16 are inside. It reports whether they all got in before the
// timeout; if reads were one at a time, the first would wait forever.
func rendezvous(t *testing.T, db *DB, timeout time.Duration) bool {
	var arrived, done sync.WaitGroup
	arrived.Add(readers)
	allIn := make(chan struct{})
	db.onReadLocked = func() {
		arrived.Done()
		<-allIn
	}
	for range readers {
		done.Go(func() {
			if _, err := db.Query(ctx, "people", query.NewSelector(nil), 0, 10); err != nil {
				t.Error(err)
			}
		})
	}

	inside := make(chan struct{})
	go func() { arrived.Wait(); close(inside) }()
	ok := true
	select {
	case <-inside:
	case <-time.After(timeout):
		ok = false
	}
	close(allIn) // let everyone finish, either way
	done.Wait()
	return ok
}

// T-CON-01: 16 readers hold the read lock at once.
func TestReadersRendezvous(t *testing.T) {
	db := openPeople(t, Options{})
	if !rendezvous(t, db, 5*time.Second) {
		t.Fatal("16 reads were not all inside at the same time")
	}
	if got := db.readersMax.Load(); got < readers {
		t.Errorf("readersMax %d, want at least %d", got, readers)
	}
}

// Negative control: with reads one at a time the rendezvous never happens.
func TestReadersRendezvousSerialized(t *testing.T) {
	db := openPeople(t, Options{SerializeReads: true})
	if rendezvous(t, db, 300*time.Millisecond) {
		t.Fatal("serialized reads all got in at once")
	}
}

// T-CON-06: 16 reads that each take delay finish in about one delay, not 16.
func TestReadersOverlapInTime(t *testing.T) {
	const delay = 100 * time.Millisecond
	db := openPeople(t, Options{DemoReadDelay: delay})
	start := time.Now()
	var wg sync.WaitGroup
	for range readers {
		wg.Go(func() {
			if _, err := db.Query(ctx, "people", query.NewSelector(nil), 0, 10); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if wall := time.Since(start); wall >= 4*delay {
		t.Errorf("16 reads of %v took %v, want under %v", delay, wall, 4*delay)
	}
}
