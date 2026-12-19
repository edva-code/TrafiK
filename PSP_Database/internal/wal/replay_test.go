package wal

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// replayAll replays path and returns the images it applied, in order.
func replayAll(t *testing.T, path string, lastCheckpoint uint64) ([]Image, Result) {
	t.Helper()
	var got []Image
	res, err := Replay(path, ps, lastCheckpoint, func(id uint32, b []byte) error {
		got = append(got, Image{ID: id, Buf: b})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, res
}

// T-WAL-02: images with no commit, or a commit with the wrong count, are
// not applied.
func TestIncompleteGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.wal")
	img := bytes.Repeat([]byte{1}, ps)

	// A good group, then a group whose commit says 3 images but has 1.
	b := encodeHeader(ps)
	b = appendEntry(b, 1, 2, TypeImage, img)
	b = appendEntry(b, 2, 0, TypeCommit, []byte{1, 0, 0, 0})
	b = appendEntry(b, 3, 2, TypeImage, img)
	b = appendEntry(b, 4, 0, TypeCommit, []byte{3, 0, 0, 0})
	os.WriteFile(path, b, 0o644)
	if got, res := replayAll(t, path, 0); len(got) != 1 || res != (Result{Replayed: 1, Discarded: 1, LastLSN: 2}) {
		t.Errorf("wrong count: %d images, %+v", len(got), res)
	}

	// Images with no commit at the end.
	b = appendEntry(b, 5, 2, TypeImage, img)
	os.WriteFile(path, b, 0o644)
	if got, res := replayAll(t, path, 0); len(got) != 1 || res.Discarded != 2 {
		t.Errorf("no commit: %d images, %+v", len(got), res)
	}
}

// T-WAL-10: old entries left after the tail are never applied, and groups
// already checkpointed are skipped.
func TestStaleEntriesAndCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.wal")
	img := bytes.Repeat([]byte{1}, ps)
	b := encodeHeader(ps)
	b = appendEntry(b, 1, 2, TypeImage, img)
	b = appendEntry(b, 2, 0, TypeCommit, []byte{1, 0, 0, 0})
	b = appendEntry(b, 3, 3, TypeImage, img)
	b = appendEntry(b, 4, 0, TypeCommit, []byte{1, 0, 0, 0})
	// A valid-looking group, but its numbers don't follow on from 4.
	b = appendEntry(b, 10, 9, TypeImage, img)
	b = appendEntry(b, 11, 0, TypeCommit, []byte{1, 0, 0, 0})
	os.WriteFile(path, b, 0o644)

	got, res := replayAll(t, path, 0)
	if len(got) != 2 || res != (Result{Replayed: 2, LastLSN: 4}) {
		t.Errorf("stale group: %d images, %+v", len(got), res)
	}

	got, res = replayAll(t, path, 2) // the first group is already in the database
	if len(got) != 1 || got[0].ID != 3 || res != (Result{Replayed: 1, Skipped: 1, LastLSN: 4}) {
		t.Errorf("after checkpoint: %d images, %+v", len(got), res)
	}
}

func TestMissingOrShortLog(t *testing.T) {
	dir := t.TempDir()
	if _, res := replayAll(t, filepath.Join(dir, "none.wal"), 0); res != (Result{}) {
		t.Errorf("missing log: %+v", res)
	}
	short := filepath.Join(dir, "short.wal")
	os.WriteFile(short, []byte("PSPW"), 0o644)
	if _, res := replayAll(t, short, 0); res != (Result{}) {
		t.Errorf("short log: %+v", res)
	}
	wrong := filepath.Join(dir, "wrong.wal")
	os.WriteFile(wrong, []byte("NOTAWAL!\x00\x02\x00\x00"), 0o644)
	if _, err := Replay(wrong, ps, 0, nil); err == nil {
		t.Error("a file with the wrong magic was accepted")
	}
}

// T-WAL-F1: any bytes at all after a good header. Replay must not panic,
// and may only apply whole, checked images.
func FuzzWALReader(f *testing.F) {
	img := bytes.Repeat([]byte{1}, ps)
	var seed []byte
	seed = appendEntry(seed, 1, 2, TypeImage, img)
	seed = appendEntry(seed, 2, 0, TypeCommit, []byte{1, 0, 0, 0})
	f.Add(seed)
	f.Add(seed[:30])
	f.Add([]byte{})

	path := filepath.Join(f.TempDir(), "fuzz.wal")
	f.Fuzz(func(t *testing.T, body []byte) {
		os.WriteFile(path, append(encodeHeader(ps), body...), 0o644)
		images := 0
		res, err := Replay(path, ps, 0, func(id uint32, b []byte) error {
			if len(b) != ps {
				t.Fatalf("applied an image of %d bytes", len(b))
			}
			images++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		// Each group needs at least a commit entry, so the counts are bounded
		// by the size of the log.
		if groups := res.Replayed + res.Discarded; groups*EntryHeadSize > len(body) {
			t.Fatalf("%d groups from %d bytes", groups, len(body))
		}
		if images > 0 && res.Replayed == 0 {
			t.Fatal("images applied without a complete group")
		}
	})
}
