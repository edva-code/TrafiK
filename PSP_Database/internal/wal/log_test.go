package wal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// page makes a page image filled with one byte, so groups are easy to tell apart.
func page(id uint32, fill byte) Image {
	return Image{ID: id, Buf: bytes.Repeat([]byte{fill}, ps)}
}

func newLog(t *testing.T, o Options) (*Log, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db.wal")
	l, err := Create(path, ps, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, path
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// T-WAL-01: changing any single byte of a group makes it not count.
func TestAnyChangedByteIsCaught(t *testing.T) {
	l, path := newLog(t, Options{NoSync: true})
	if _, err := l.Append(1, []Image{page(5, 0xAA)}); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(path)

	for i := HeaderSize; i < len(good); i++ {
		bad := slices.Clone(good)
		bad[i] ^= 0x01
		os.WriteFile(path, bad, 0o644)
		if _, res := replayAll(t, path, 0); res.Replayed != 0 {
			t.Fatalf("byte %d changed, but the group was still applied", i)
		}
	}
}

// Three appends give numbers that follow on, and replay gives back exactly
// what was written.
func TestAppendAndReplay(t *testing.T) {
	l, path := newLog(t, Options{})
	groups := [][]Image{
		{page(2, 1)},
		{page(3, 2), page(4, 3)},
		{page(2, 4), page(5, 5), page(6, 6)},
	}
	next := uint64(1)
	for _, g := range groups {
		last, err := l.Append(next, g)
		if err != nil {
			t.Fatal(err)
		}
		if want := next + uint64(len(g)); last != want {
			t.Errorf("Append from %d returned %d, want %d", next, last, want)
		}
		next = last + 1
		if err := l.Sync(); err != nil {
			t.Fatal(err)
		}
	}

	got, res := replayAll(t, path, 0)
	if res != (Result{Replayed: 3, LastLSN: 9}) {
		t.Errorf("result %+v", res)
	}
	want := slices.Concat(groups...)
	if len(got) != len(want) {
		t.Fatalf("got %d images, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || !bytes.Equal(got[i].Buf, want[i].Buf) {
			t.Errorf("image %d differs", i)
		}
	}
}

// A failed write is undone: the file is as long as before, and the next
// append still works.
func TestFailedWriteRollsBack(t *testing.T) {
	for _, big := range []bool{false, true} {
		hooks := &Hooks{}
		l, path := newLog(t, Options{NoSync: true, Hooks: hooks})
		l.Append(1, []Image{page(2, 1)})
		before := fileSize(t, path)

		group := []Image{page(3, 2), page(4, 3)}
		if big {
			// Over 1 MiB, so it's written in more than one go.
			for i := range 2100 {
				group = append(group, page(uint32(10+i), 9))
			}
		}
		hooks.FailNextWrite = true
		if _, err := l.Append(3, group); err == nil || errors.Is(err, ErrFatal) {
			t.Fatalf("got %v, want a plain error", err)
		}
		if after := fileSize(t, path); after != before || l.Size() != before {
			t.Errorf("big=%v: size %d (Size() %d) after a failed write, want %d", big, after, l.Size(), before)
		}

		if _, err := l.Append(3, []Image{page(7, 7)}); err != nil {
			t.Fatal(err)
		}
		got, res := replayAll(t, path, 0)
		if res.Replayed != 2 || len(got) != 2 || got[1].ID != 7 {
			t.Errorf("big=%v: after a failed write, replay gave %+v", big, res)
		}
	}
}

func TestFailedSync(t *testing.T) {
	hooks := &Hooks{FailNextSync: true}
	l, _ := newLog(t, Options{Hooks: hooks})
	if err := l.Sync(); err == nil {
		t.Error("Sync didn't fail")
	}
	if err := l.Sync(); err != nil {
		t.Errorf("the hook fired twice: %v", err)
	}
}

func TestReset(t *testing.T) {
	l, path := newLog(t, Options{})
	l.Append(1, []Image{page(2, 1)})
	if err := l.Reset(); err != nil {
		t.Fatal(err)
	}
	if l.Size() != HeaderSize || fileSize(t, path) != HeaderSize {
		t.Errorf("after Reset: Size %d, file %d; want %d", l.Size(), fileSize(t, path), HeaderSize)
	}
	if _, res := replayAll(t, path, 0); res != (Result{}) {
		t.Errorf("replay after Reset: %+v", res)
	}
}

func TestOpen(t *testing.T) {
	l, path := newLog(t, Options{NoSync: true})
	l.Append(1, []Image{page(2, 1)})
	l.Close()

	if _, err := Open(path, 4096, Options{}); err == nil {
		t.Error("opened a log with the wrong page size")
	}
	l2, err := Open(path, ps, Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	l2.Append(3, []Image{page(3, 2)}) // goes after the first group
	if _, res := replayAll(t, path, 0); res.Replayed != 2 {
		t.Errorf("replay after reopen: %+v", res)
	}
}

// T-WAL-03: cut a 3-group log off at every byte. Replay must always give
// back whole groups from the start, never part of one.
func TestTruncateEverywhere(t *testing.T) {
	l, path := newLog(t, Options{NoSync: true})
	groups := [][]Image{{page(2, 1)}, {page(3, 2), page(4, 3)}, {page(5, 4), page(6, 5), page(7, 6)}}
	lsn := uint64(1)
	for _, g := range groups {
		last, _ := l.Append(lsn, g)
		lsn = last + 1
	}
	full, _ := os.ReadFile(path)
	cut := filepath.Join(t.TempDir(), "cut.wal")

	for n := 0; n <= len(full); n++ {
		os.WriteFile(cut, full[:n], 0o644)
		got, res := replayAll(t, cut, 0)

		// Whatever came back must equal the first res.Replayed groups.
		want := slices.Concat(groups[:res.Replayed]...)
		if len(got) != len(want) {
			t.Fatalf("cut at %d: %d images, want %d", n, len(got), len(want))
		}
		for i := range want {
			if got[i].ID != want[i].ID || !bytes.Equal(got[i].Buf, want[i].Buf) {
				t.Fatalf("cut at %d: image %d differs", n, i)
			}
		}
	}
	if _, res := replayAll(t, path, 0); res.Replayed != 3 {
		t.Errorf("the whole log gave %+v", res)
	}
}
