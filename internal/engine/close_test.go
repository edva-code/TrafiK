package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edva-code/TrafiK/internal/storage"
)

// T-WAL-05 and T-STO-01: after Close there is one file left, marked as
// cleanly closed, and it holds every write.
func TestCloseLeavesOneFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	db, err := openReady(path, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".wal"); err != nil {
		t.Fatalf("no log while open: %v", err)
	}
	insert(t, db, []byte("kept"))

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}

	files, _ := os.ReadDir(dir)
	if len(files) != 1 || files[0].Name() != "test.db" {
		t.Errorf("files after close: %v", files)
	}
	p, err := storage.Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !p.Header().CleanShutdown {
		t.Error("not marked as cleanly closed")
	}
	page, _ := p.Get(2)
	if b, _ := page.Entry(0); string(b) != "kept" {
		t.Errorf("page 2 holds %q", b)
	}
}

// While the database is open, the file says it's in use.
func TestOpenMarksInUse(t *testing.T) {
	db := openTest(t, 0)
	if db.pager.Header().CleanShutdown {
		t.Error("an open database is marked as cleanly closed")
	}
}
