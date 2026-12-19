package util

import "testing"

func TestSyncDir(t *testing.T) {
	if err := SyncDir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := SyncDir("/does/not/exist"); err == nil {
		t.Error("a missing folder gave no error")
	}
}
