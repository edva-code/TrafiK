package storage

import (
	"bytes"
	"fmt"
	"testing"
)

// T-STO-05: entries of different sizes are packed with no gaps, and each
// one can be found straight from its slot number.
func TestInsertPacksEntries(t *testing.T) {
	p := NewPage(1, TypeBucket, 4096)
	var entries [][]byte
	for i := range 20 {
		e := bytes.Repeat([]byte{byte('a' + i)}, 1+i*13) // 1, 14, 27, ... bytes
		slot, err := p.Insert(e)
		if err != nil {
			t.Fatal(err)
		}
		if slot != i {
			t.Fatalf("entry %d got slot %d", i, slot)
		}
		entries = append(entries, e)
	}

	total := 0
	for i, want := range entries {
		got, live := p.Entry(i)
		if !live || !bytes.Equal(got, want) {
			t.Errorf("entry %d: got %q, want %q", i, got, want)
		}
		total += len(want)
	}
	if used := 4096 - int(p.DataStart()); used != total {
		t.Errorf("entries use %d bytes, but their lengths add up to %d: there's padding", used, total)
	}
	if want := int(p.DataStart()) - (21 + 5*20); p.Free() != want {
		t.Errorf("Free() = %d, want %d", p.Free(), want)
	}
}

// T-STO-06: an entry fits when it and its 5-byte slot fit, and not one byte more.
func TestFitsAtTheExactBoundary(t *testing.T) {
	p := NewPage(1, TypeBucket, 512)
	free := p.Free() // 512 - 21 = 491

	if !p.Fits(free - 5) {
		t.Errorf("an entry of free-5 = %d bytes should fit", free-5)
	}
	if p.Fits(free - 4) {
		t.Errorf("an entry of free-4 = %d bytes should not fit", free-4)
	}
	if _, err := p.Insert(make([]byte, free-4)); err == nil {
		t.Error("Insert should refuse an entry that doesn't fit")
	}
	if _, err := p.Insert(make([]byte, free-5)); err != nil {
		t.Errorf("Insert of exactly free-5 bytes failed: %v", err)
	}
	if p.Free() != 0 {
		t.Errorf("page should be exactly full, Free() = %d", p.Free())
	}
}

func TestEmptyPage(t *testing.T) {
	p := NewPage(1, TypeBucket, 4096)
	if p.DataStart() != 4096 || p.SlotCount() != 0 || p.Free() != 4096-21 {
		t.Errorf("empty page: dataStart %d, slots %d, free %d", p.DataStart(), p.SlotCount(), p.Free())
	}
	if _, live := p.Entry(0); live {
		t.Error("an empty page has no entry 0")
	}
	if p.NeedsCompaction() {
		t.Error("an empty page never needs compaction")
	}
	before := bytes.Clone(p.Buf)
	p.Compact()
	if !bytes.Equal(p.Buf, before) {
		t.Error("compacting an empty page changed it")
	}
	if _, err := p.Insert(nil); err == nil {
		t.Error("an empty entry should be refused")
	}
}

// The biggest page, with the biggest entry: offsets still fit in 16 bits.
func TestBiggestPageAndEntry(t *testing.T) {
	p := NewPage(1, TypeBucket, 65536)
	e := bytes.Repeat([]byte{'x'}, 65536-26)
	if _, err := p.Insert(e); err != nil {
		t.Fatal(err)
	}
	got, live := p.Entry(0)
	if !live || !bytes.Equal(got, e) {
		t.Error("the biggest entry didn't come back intact")
	}
}

// T-STO-07: deleting only marks the slot; the bytes stay where they were.
func TestDelete(t *testing.T) {
	p := NewPage(1, TypeBucket, 4096)
	p.Insert([]byte("first"))
	p.Insert([]byte("second"))
	before := bytes.Clone(p.Buf[p.DataStart():])

	p.Delete(0)
	if _, live := p.Entry(0); live {
		t.Error("deleted entry is still returned")
	}
	if got, live := p.Entry(1); !live || string(got) != "second" {
		t.Error("deleting entry 0 broke entry 1")
	}
	if p.TombstoneCount() != 1 || p.SlotCount() != 2 {
		t.Errorf("tombstones %d, slots %d; want 1, 2", p.TombstoneCount(), p.SlotCount())
	}
	if !bytes.Equal(p.Buf[p.DataStart():], before) {
		t.Error("Delete moved or changed entry bytes")
	}

	p.Delete(0)  // again: no double counting
	p.Delete(99) // no such slot: nothing happens
	if p.TombstoneCount() != 1 {
		t.Errorf("tombstones = %d after repeat deletes, want 1", p.TombstoneCount())
	}

	var seen []string
	p.Iterate(func(i int, e []byte) error {
		seen = append(seen, fmt.Sprintf("%d:%s", i, e))
		return nil
	})
	if len(seen) != 1 || seen[0] != "1:second" {
		t.Errorf("Iterate saw %v, want [1:second]", seen)
	}
}

// T-STO-08: compaction is due at 70% deleted, not at 69%, and keeps
// every live entry exactly.
func TestCompaction(t *testing.T) {
	p := NewPage(5, TypeOverflow, 4096)
	p.SetOverflowNext(12)
	for i := range 100 {
		p.Insert(fmt.Appendf(nil, "entry-%03d", i))
	}
	for i := range 69 {
		p.Delete(i * 100 / 69) // spread the deletes out
	}
	if p.NeedsCompaction() {
		t.Error("69 of 100 deleted: compaction is not due yet")
	}
	var victim int
	for i := range 100 {
		if _, live := p.Entry(i); live {
			victim = i
			break
		}
	}
	p.Delete(victim)
	if !p.NeedsCompaction() {
		t.Error("70 of 100 deleted: compaction is due")
	}

	// Remember the live entries, compact, and compare.
	var live []string
	p.Iterate(func(_ int, e []byte) error { live = append(live, string(e)); return nil })
	freeBefore := p.Free()
	liveBytes := p.LiveBytes()

	p.Compact()

	var after []string
	p.Iterate(func(_ int, e []byte) error { after = append(after, string(e)); return nil })
	if fmt.Sprint(after) != fmt.Sprint(live) {
		t.Errorf("live entries changed:\n before %v\n after  %v", live, after)
	}
	if p.SlotCount() != 30 || p.TombstoneCount() != 0 {
		t.Errorf("after compaction: slots %d, tombstones %d; want 30, 0", p.SlotCount(), p.TombstoneCount())
	}
	if p.Free() <= freeBefore {
		t.Errorf("free space should grow: %d -> %d", freeBefore, p.Free())
	}
	if p.LiveBytes() != liveBytes || 4096-int(p.DataStart()) != liveBytes {
		t.Error("compacted page has gaps or lost bytes")
	}
	if p.ID != 5 || p.PageType() != TypeOverflow || p.OverflowNext() != 12 {
		t.Error("compaction lost the page id, type or overflow link")
	}
	if p.NeedsCompaction() {
		t.Error("a freshly compacted page doesn't need compaction")
	}
}

// A full page with deleted entries has room again once it's compacted.
func TestFitsAfterCompact(t *testing.T) {
	p := NewPage(1, TypeBucket, 512)
	for range 7 {
		p.Insert(make([]byte, 60)) // 7 * (60+5) = 455 of the 491 bytes
	}
	if p.Fits(60) || !p.FitsAfterCompact(30) {
		t.Fatal("a full page with nothing deleted: wrong answer")
	}
	if p.FitsAfterCompact(60) {
		t.Error("nothing is deleted, so compaction can't make room for 60 bytes")
	}

	p.Delete(2)
	if p.Fits(60) {
		t.Error("deleting alone doesn't free any room")
	}
	if !p.FitsAfterCompact(60) {
		t.Error("after compaction there is room for 60 bytes")
	}
	if p.FitsAfterCompact(61 + 36) {
		t.Error("only 60+5+36 bytes come free")
	}
	p.Compact()
	if !p.Fits(60) || p.Fits(61+36) {
		t.Error("FitsAfterCompact did not match the compacted page")
	}
}
