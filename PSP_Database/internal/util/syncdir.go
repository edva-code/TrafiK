package util

import "os"

// SyncDir flushes a folder to the disk. After creating or deleting a file,
// the file's name lives in the folder, so the folder must be flushed too or
// a crash could lose the change.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
