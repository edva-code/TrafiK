package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/query"
)

// Steps 54–55: the crash matrix (T-WAL-06) and the torn log tail.
//
// The parent writes a baseline and closes cleanly. A child copy of the test
// binary then reopens the database, runs one "victim" write and is killed at
// a fault point (exit 137, no defers, no close). The parent reopens, which
// runs recovery, and checks the result.

// The baseline: ids 1–5; 4 and 5 share group "b" so one DELETE removes two.
var baseline = map[string]string{
	"1": `{"id":"1","group":"a"}`,
	"2": `{"id":"2","group":"a"}`,
	"3": `{"id":"3","group":"a"}`,
	"4": `{"id":"4","group":"b"}`,
	"5": `{"id":"5","group":"b"}`,
}

const victimRecord = `{"id":"v","group":"c"}`

// TestCrashChild runs the victim. It only does something as a child of runCrash.
func TestCrashChild(t *testing.T) {
	path := os.Getenv("TRAFIK_DB")
	if path == "" {
		t.Skip("only runs as the child of TestCrash")
	}
	db, err := openReady(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	switch victim := os.Getenv("TRAFIK_VICTIM"); victim {
	case "insert":
		err = db.Insert(ctx, "people", record(t, victimRecord))
	case "delete":
		n, _ := query.Parse("group=b")
		_, err = db.DeleteWhere(ctx, "people", query.NewSelector(n))
	case "create":
		_, err = db.CreateCollection(ctx, "victim", "", 0)
	default:
		t.Fatalf("unknown victim %q", victim)
	}
	if err != nil {
		t.Fatal(err)
	}
	// No Close: returning without one is a crash right after the reply.
}

// runCrash writes the baseline, lets a child run victim and die at point,
// then reopens the database in this process. An empty point is a dry run.
func runCrash(t *testing.T, point, victim string) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateCollection(ctx, "people", "", 0); err != nil {
		t.Fatal(err)
	}
	for _, body := range baseline {
		if err := db.Insert(ctx, "people", record(t, body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$")
	cmd.Env = append(os.Environ(), "TRAFIK_CRASH_AT="+point, "TRAFIK_DB="+path, "TRAFIK_VICTIM="+victim)
	out, err := cmd.CombinedOutput()
	want := 137
	if point == "" {
		want = 0
	}
	if cmd.ProcessState == nil {
		t.Fatalf("child did not start: %v", err)
	}
	if got := cmd.ProcessState.ExitCode(); got != want {
		t.Fatalf("child exited with %d (%v), want %d:\n%s", got, err, want, out)
	}

	db, err = openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatalf("reopen after crash: %v", err)
	}
	return db
}

// victimState says whether the victim's write survived: "present", "absent"
// or "partial" (which is never allowed).
func victimState(t *testing.T, db *DB, victim string) string {
	t.Helper()
	switch victim {
	case "insert":
		if _, err := db.Get(ctx, "people", "v"); err == nil {
			return "present"
		}
		return "absent"
	case "delete":
		_, err4 := db.Get(ctx, "people", "4")
		_, err5 := db.Get(ctx, "people", "5")
		switch {
		case err4 != nil && err5 != nil:
			return "present" // the delete happened
		case err4 == nil && err5 == nil:
			return "absent"
		}
		return "partial"
	case "create":
		if _, err := db.Query(ctx, "victim", query.NewSelector(nil), 0, 1); err == nil {
			return "present"
		}
		return "absent"
	}
	t.Fatalf("unknown victim %q", victim)
	return ""
}

// checkInvariants runs the checks that hold after every case: baseline
// records read back unchanged (except those the delete victim removed), the
// record count matches a full scan, every scanned record is found by key,
// and a clean close leaves exactly one file.
func checkInvariants(t *testing.T, db *DB, deleted bool) {
	t.Helper()
	for id, want := range baseline {
		got, err := db.Get(ctx, "people", id)
		if deleted && (id == "4" || id == "5") {
			continue
		}
		if err != nil || string(got) != want {
			t.Errorf("baseline %s: got %q, %v; want %s", id, got, err, want)
		}
	}

	res, err := db.Query(ctx, "people", query.NewSelector(nil), 0, MaxLimit)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := counts(t, db, "people"); n != uint64(res.Total) {
		t.Errorf("recordCount %d, full scan finds %d", n, res.Total)
	}
	for _, rec := range res.Records {
		key, _ := codec.PrimaryKey(record(t, string(rec)), "id")
		if _, err := db.Get(ctx, "people", key); err != nil {
			t.Errorf("scanned record %s not found by key: %v", rec, err)
		}
	}

	path := db.path
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".wal"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("log still there after a clean close: %v", err)
	}
}

func TestCrash(t *testing.T) {
	if testing.Short() {
		t.Skip("starts child processes")
	}
	rows := []struct {
		point string
		want  string // "present", "absent" or "either"
	}{
		{"", "present"}, // dry run: the child just exits after the reply
		{"tx.before-wal", "absent"},
		{"wal.after-write", "either"},
		{"wal.after-sync", "present"},
		{"tx.after-publish", "present"},
	}
	for _, row := range rows {
		for _, victim := range []string{"insert", "delete", "create"} {
			t.Run(fmt.Sprintf("%s/%s", row.point, victim), func(t *testing.T) {
				db := runCrash(t, row.point, victim)
				got := victimState(t, db, victim)
				if got == "partial" || (row.want != "either" && got != row.want) {
					t.Errorf("victim is %s, want %s", got, row.want)
				}
				checkInvariants(t, db, victim == "delete" && got == "present")
			})
		}
	}
}

// Cut the log at every byte offset: recovery keeps exactly the commit
// groups that end at or before the cut.
func TestTornTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.db")
	o := Options{PageSize: 512, NoSync: true}
	db, err := openReady(path, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateCollection(ctx, "people", "", 1); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Three inserts, one group each; remember where each group ends.
	db, err = openReady(path, o)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"1", "2", "3"}
	var ends []int64
	for _, id := range ids {
		if err := db.Insert(ctx, "people", record(t, `{"id":"`+id+`"}`)); err != nil {
			t.Fatal(err)
		}
		ends = append(ends, db.log.Size())
	}
	crash(db)

	file, _ := os.ReadFile(path)
	log, _ := os.ReadFile(path + ".wal")
	if int64(len(log)) != ends[len(ends)-1] {
		t.Fatalf("log is %d bytes, last group ends at %d", len(log), ends[len(ends)-1])
	}

	for cut := range len(log) + 1 {
		os.WriteFile(path, file, 0o644)
		os.WriteFile(path+".wal", log[:cut], 0o644)
		db, err := openReady(path, o)
		if err != nil {
			t.Fatalf("cut at %d: %v", cut, err)
		}
		for i, id := range ids {
			_, err := db.Get(ctx, "people", id)
			if want := ends[i] <= int64(cut); (err == nil) != want {
				t.Fatalf("cut at %d: record %s present=%v, want %v", cut, id, err == nil, want)
			}
		}
		crash(db) // leave the files as they are for the next cut
	}
}
