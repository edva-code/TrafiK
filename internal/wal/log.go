package wal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/edva-code/TrafiK/internal/util/faultpoint"
)

// ErrFatal marks an error after which the log can't be trusted any more:
// a failed write could not be undone. The engine must stop the process;
// the next start repairs everything from what is safely in the log.
var ErrFatal = errors.New("write-ahead log is broken")

// Hooks let tests make the next write or flush fail. Nil in real use.
type Hooks struct {
	FailNextWrite bool // the next write stops half way and fails
	FailNextSync  bool // the next flush fails
}

// Options for opening a log.
type Options struct {
	NoSync bool   // skip flushing to disk; for fast tests only
	Hooks  *Hooks // tests only
}

// Log is the write-ahead log file. Every write goes here (and is flushed)
// before it changes the database, so a crash can always be repaired.
type Log struct {
	f        *os.File
	pageSize uint32
	end      int64 // where the next entry goes
	o        Options
}

// Create makes a new, empty log at path (replacing any old one) and makes
// sure it's on the disk.
func Create(path string, pageSize uint32, o Options) (*Log, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	l := &Log{f: f, pageSize: pageSize, end: HeaderSize, o: o}
	if _, err := f.WriteAt(encodeHeader(pageSize), 0); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	// Flush the folder too, so the file's name survives a crash.
	if err := syncDir(filepath.Dir(path)); err != nil {
		f.Close()
		return nil, err
	}
	return l, nil
}

// Open opens an existing log. New entries go after the ones already there.
func Open(path string, pageSize uint32, o Options) (*Log, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	head := make([]byte, HeaderSize)
	if _, err := io.ReadFull(io.NewSectionReader(f, 0, HeaderSize), head); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: log header is missing", path)
	}
	if err := checkHeader(head, pageSize); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Log{f: f, pageSize: pageSize, end: info.Size(), o: o}, nil
}

// Append writes one group: every image, then a commit entry saying how many
// images there were. Entries are numbered from firstLSN up; it returns the
// commit's number. It doesn't flush: call Sync for that.
//
// If a write fails, the file is cut back to where the group started, so a
// half-written group never sits in front of later good ones. If even that
// fails, the error wraps ErrFatal.
func (l *Log) Append(firstLSN uint64, images []Image) (uint64, error) {
	start := l.end
	lsn := firstLSN
	faultpoint.Hit("wal.before-write")

	// Write in chunks of about 1 MiB, so a huge group doesn't need a huge
	// buffer.
	buf := make([]byte, 0, 1<<20)
	for _, img := range images {
		buf = appendEntry(buf, lsn, img.ID, TypeImage, img.Buf)
		lsn++
		if len(buf) >= 1<<20 {
			if err := l.write(buf); err != nil {
				return 0, l.rollback(start, err)
			}
			buf = buf[:0]
		}
	}
	count := binary.LittleEndian.AppendUint32(nil, uint32(len(images)))
	buf = appendEntry(buf, lsn, 0, TypeCommit, count)
	if err := l.write(buf); err != nil {
		return 0, l.rollback(start, err)
	}

	faultpoint.Hit("wal.after-write")
	return lsn, nil
}

// write puts b at the end of the log.
func (l *Log) write(b []byte) error {
	if h := l.o.Hooks; h != nil && h.FailNextWrite {
		h.FailNextWrite = false
		l.f.WriteAt(b[:len(b)/2], l.end) // a torn write: only half gets there
		return errors.New("test hook: write failed")
	}
	if _, err := l.f.WriteAt(b, l.end); err != nil {
		return err
	}
	l.end += int64(len(b))
	return nil
}

// rollback cuts the file back to start after a failed write.
func (l *Log) rollback(start int64, cause error) error {
	if err := l.f.Truncate(start); err != nil {
		return fmt.Errorf("%w: %v (after: %v)", ErrFatal, err, cause)
	}
	if err := l.f.Sync(); err != nil {
		return fmt.Errorf("%w: %v (after: %v)", ErrFatal, err, cause)
	}
	l.end = start
	return cause
}

// Sync flushes the log to the disk. Only after this is a write safe.
func (l *Log) Sync() error {
	if h := l.o.Hooks; h != nil && h.FailNextSync {
		h.FailNextSync = false
		return errors.New("test hook: sync failed")
	}
	if !l.o.NoSync {
		if err := l.f.Sync(); err != nil {
			return err
		}
	}
	faultpoint.Hit("wal.after-sync")
	return nil
}

// Reset empties the log, keeping only its header. Used after a checkpoint,
// when everything in it is safely in the database file.
func (l *Log) Reset() error {
	if err := l.f.Truncate(HeaderSize); err != nil {
		return err
	}
	l.end = HeaderSize
	if l.o.NoSync {
		return nil
	}
	return l.f.Sync()
}

// Size is the log's length in bytes.
func (l *Log) Size() int64 { return l.end }

// Close closes the file.
func (l *Log) Close() error { return l.f.Close() }

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
