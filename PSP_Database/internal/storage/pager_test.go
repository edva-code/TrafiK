package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edva-code/TrafiK/internal/util"
)

func openPager(t *testing.T, path string, pageSize uint32) *Pager {
	t.Helper()
	p, err := Open(path, pageSize)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func isCorrupt(err error) bool {
	e, ok := errors.AsType[*util.Error](err)
	return ok && e.Code == "INTERNAL" && strings.Contains(e.Msg, "corrupt")
}

// A new file gets a header and an empty catalog page, and nothing else.
func TestOpenCreatesNewDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 0)
	defer p.Close()

	if h := p.Header(); h != NewHeader(DefaultPageSize) {
		t.Errorf("header = %+v, want %+v", h, NewHeader(DefaultPageSize))
	}
	if info, _ := os.Stat(path); info.Size() != 2*DefaultPageSize {
		t.Errorf("file is %d bytes, want 2 pages", info.Size())
	}

	catalog, err := p.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.PageType() != TypeCatalog || catalog.SlotCount() != 0 || catalog.DataStart() != DefaultPageSize {
		t.Errorf("page 1 is not an empty catalog page: type %d, slots %d", catalog.PageType(), catalog.SlotCount())
	}
	if _, err := p.Get(0); err != nil {
		t.Errorf("reading page 0: %v", err)
	}
}

// T-STO-01 (part): an 8 KiB database reopens without saying the size again,
// and a different size is refused.
func TestReopenKeepsPageSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	openPager(t, path, 8192).Close()

	p := openPager(t, path, 0)
	if p.Header().PageSize != 8192 {
		t.Errorf("reopened with page size %d, want 8192", p.Header().PageSize)
	}
	p.Close()

	if _, err := Open(path, 4096); err == nil || !strings.Contains(err.Error(), "8192") {
		t.Errorf("a different -page-size should be refused, got %v", err)
	}
}

func TestOpenRefusesBadPageSize(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "x.db"), 1000); err == nil {
		t.Error("page size 1000 should be refused")
	}
}

// T-STO-11: while one pager has the file open, a second one is refused.
func TestSecondOpenIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 0)
	defer p.Close()

	if _, err := Open(path, 0); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Errorf("second open: got %v", err)
	}
}

// T-STO-04 (part): files that aren't a working database are refused, and
// never wiped.
func TestOpenRefusesBadFiles(t *testing.T) {
	dir := t.TempDir()
	notDB := filepath.Join(dir, "notes.txt")
	os.WriteFile(notDB, []byte("hello, this is not a database"), 0o644)
	half := filepath.Join(dir, "half.db")
	os.WriteFile(half, make([]byte, 4096), 0o644) // all zeros: creation never finished

	for _, path := range []string{notDB, half} {
		before, _ := os.ReadFile(path)
		_, err := Open(path, 0)
		if err == nil || !strings.Contains(err.Error(), "delete it") {
			t.Errorf("%s: want a refusal that suggests deleting it, got %v", filepath.Base(path), err)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("%s: the file was changed", filepath.Base(path))
		}
	}
}

// T-STO-04 (part): a damaged page on disk is reported as corruption.
func TestGetFindsDamagedPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 512)
	defer p.Close()

	// Damage one byte of page 1 behind the pager's back.
	f, _ := os.OpenFile(path, os.O_RDWR, 0)
	f.WriteAt([]byte{0xFF}, 512+300)
	if _, err := p.Get(1); !isCorrupt(err) {
		t.Errorf("flipped byte: want a corruption error, got %v", err)
	}

	// A perfectly good page, but stored in the wrong place.
	wrong := NewPage(5, TypeCatalog, 512)
	wrong.Seal()
	f.WriteAt(wrong.Buf, 512)
	f.Close()
	if _, err := p.Get(1); !isCorrupt(err) {
		t.Errorf("wrong page id: want a corruption error, got %v", err)
	}

	if _, err := p.Get(2); !isCorrupt(err) {
		t.Errorf("page past the end: want a corruption error, got %v", err)
	}
}

// After Publish, Get returns the new page straight from memory.
func TestPublishThenGet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 512)
	defer p.Close()

	page := NewPage(2, TypeBucket, 512)
	page.Insert([]byte("hello"))
	page.Seal()
	h := p.Header()
	h.PageCount = 3
	p.Publish([]*Page{page}, h)

	_, readsBefore := p.Stats()
	got, err := p.Get(2)
	if err != nil {
		t.Fatal(err)
	}
	if got != page {
		t.Error("Get should return the published page itself")
	}
	if _, readsAfter := p.Stats(); readsAfter != readsBefore {
		t.Error("Get went to the file for a page that's in memory")
	}
	if p.Header().PageCount != 3 {
		t.Error("Publish didn't update the header")
	}
	if info, _ := os.Stat(path); info.Size() != 2*512 {
		t.Error("Publish wrote to the file; that only happens at a checkpoint")
	}
}

// Preformat writes healthy empty pages past the end, without changing the
// header.
func TestPreformat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 512)
	defer p.Close()

	if err := p.Preformat(2, 5000, TypeBucket); err != nil { // over 1 MiB, so more than one chunk
		t.Fatal(err)
	}
	if p.Header().PageCount != 2 {
		t.Error("Preformat changed the header")
	}
	h := p.Header()
	h.PageCount = 5002
	p.Publish(nil, h)
	for _, id := range []uint32{2, 2047, 2048, 5001} {
		page, err := p.Get(id) // checks the checksum and the id
		if err != nil {
			t.Fatalf("page %d: %v", id, err)
		}
		if page.PageType() != TypeBucket || page.SlotCount() != 0 {
			t.Errorf("page %d is not an empty bucket page", id)
		}
	}
}

// WriteDirty and WriteHeader put published pages into the file, so a fresh
// Open sees them.
func TestWriteDirtyAndHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	p := openPager(t, path, 512)

	page := NewPage(2, TypeBucket, 512)
	page.Insert([]byte("hello"))
	page.Seal()
	h := p.Header()
	h.PageCount = 3
	h.LastCheckpoint = 9
	p.Publish([]*Page{page, {ID: 0, Buf: h.Encode()}}, h)
	if p.DirtyCount() != 2 {
		t.Fatalf("dirty count %d, want 2", p.DirtyCount())
	}

	if err := p.WriteDirty(); err != nil {
		t.Fatal(err)
	}
	if err := p.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	p.ClearDirty()
	if p.DirtyCount() != 0 {
		t.Error("dirty table not empty")
	}
	p.Close()

	p = openPager(t, path, 0)
	defer p.Close()
	if p.Header() != h {
		t.Errorf("header %+v, want %+v", p.Header(), h)
	}
	got, err := p.Get(2)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := got.Entry(0); string(b) != "hello" {
		t.Errorf("page 2 holds %q", b)
	}
}
