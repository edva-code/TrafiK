package storage

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/util/faultpoint"
)

// Pager is the only thing that touches the database file. Everything else
// asks it for pages by number.
//
// Changed pages don't go to the file straight away. They wait in memory in
// the "dirty" table (they're already safe in the log by then), and a
// checkpoint writes them out later. So Get always looks there first.
//
// Locking is the engine's job: many readers may call Get at once, but
// Publish only runs when no reader is active. Under that rule the dirty map
// needs no lock of its own, because Go maps are safe to read from many
// goroutines as long as nobody writes at the same time.
type Pager struct {
	f     *os.File
	path  string
	hdr   Header
	dirty map[uint32]*Page

	gets      atomic.Uint64 // pages asked for
	fileReads atomic.Uint64 // of those, how many had to be read from the file
}

// Open opens the database at path, creating it if the file is new or empty.
//
// pageSize is the -page-size flag: 0 means "not given". It's used when
// creating the database (default 4096). For an existing database it may be
// left out; if it is given, it must match the file.
func Open(path string, pageSize uint32) (*Pager, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	// Lock before looking inside, so two programs can't both decide the
	// file is new and set it up at the same time.
	if err := util.LockFile(f, path); err != nil {
		f.Close()
		return nil, err
	}

	info, err := f.Stat()
	var hdr Header
	switch {
	case err != nil:
	case info.Size() == 0:
		hdr, err = create(f, path, pageSize)
	default:
		hdr, err = readHeader(f, path, pageSize)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Pager{f: f, path: path, hdr: hdr, dirty: make(map[uint32]*Page)}, nil
}

// create sets up a new database: page 0 (the header) and page 1 (an empty
// list of collections), written in one go and flushed to the disk.
func create(f *os.File, path string, pageSize uint32) (Header, error) {
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if err := CheckPageSize(pageSize); err != nil {
		return Header{}, err
	}
	hdr := NewHeader(pageSize)
	catalog := NewPage(1, TypeCatalog, pageSize)
	catalog.Seal()

	if _, err := f.WriteAt(append(hdr.Encode(), catalog.Buf...), 0); err != nil {
		return Header{}, err
	}
	if err := f.Sync(); err != nil {
		return Header{}, err
	}
	// Also flush the folder, so the new file's name itself survives a crash.
	return hdr, util.SyncDir(filepath.Dir(path))
}

// readHeader reads and checks the header of an existing database. A file we
// can't read is never changed or deleted: the user decides what to do.
func readHeader(f *os.File, path string, pageSize uint32) (Header, error) {
	buf := make([]byte, HeaderSize)
	n, _ := f.ReadAt(buf, 0)
	hdr, err := DecodeHeader(buf[:n])
	if err != nil {
		return Header{}, fmt.Errorf("%s is corrupt or was not fully created (%v); if you just created it, delete it", path, err)
	}
	if pageSize != 0 && pageSize != hdr.PageSize {
		return Header{}, fmt.Errorf("%s uses %d-byte pages, but -page-size %d was given", path, hdr.PageSize, pageSize)
	}
	return hdr, nil
}

// Header returns a copy of the current header.
func (p *Pager) Header() Header { return p.hdr }

// Get returns page id. It checks memory first, then reads the file, and
// checks that what it read is a healthy page with the right number.
// Don't change the returned page; Clone it first.
func (p *Pager) Get(id uint32) (*Page, error) {
	p.gets.Add(1)
	if id >= p.hdr.PageCount {
		return nil, util.ErrCorrupt(fmt.Sprintf("page %d is past the end of the database (%d pages)", id, p.hdr.PageCount))
	}
	if page, ok := p.dirty[id]; ok {
		return page, nil
	}

	p.fileReads.Add(1)
	size := int64(p.hdr.PageSize)
	buf := make([]byte, size) // a fresh buffer each time: pages are never shared or reused
	n, err := p.f.ReadAt(buf, int64(id)*size)
	if n < len(buf) {
		if err == nil || errors.Is(err, io.EOF) {
			return nil, util.ErrCorrupt(fmt.Sprintf("page %d is missing from the file", id))
		}
		return nil, fmt.Errorf("read page %d: %w", id, err)
	}

	page := &Page{ID: id, Buf: buf}
	if id == 0 {
		// Page 0 is the header, which has its own layout and checksum.
		if _, err := DecodeHeader(buf); err != nil {
			return nil, util.ErrCorrupt("page 0: " + err.Error())
		}
		return page, nil
	}
	if err := page.VerifyChecksum(); err != nil {
		return nil, err
	}
	if page.storedID() != id {
		return nil, util.ErrCorrupt(fmt.Sprintf("page %d holds page %d: it's in the wrong place", id, page.storedID()))
	}
	return page, nil
}

// Publish makes a finished write visible: its pages go into the dirty table
// and its header becomes the current one. The engine calls it once the
// write is safely in the log, and only while no reader is active.
func (p *Pager) Publish(pages []*Page, h Header) {
	for _, page := range pages {
		p.dirty[page.ID] = page
	}
	p.hdr = h
}

// Preformat writes n empty, sealed pages of the given type straight to the
// file, starting at page id base. It's used to set up a new collection's
// buckets, which may be millions of pages, so it writes them in chunks of
// about 1 MiB and never holds more than one chunk in memory.
//
// It doesn't change the header: the pages only become part of the database
// once the write that made them commits. Until then they're just bytes past
// the end that nothing reads.
func (p *Pager) Preformat(base, n uint32, pageType uint8) error {
	size := int(p.hdr.PageSize)
	perChunk := max(1, (1<<20)/size)
	chunk := make([]byte, perChunk*size)
	empty := NewPage(0, pageType, p.hdr.PageSize)

	for done := uint32(0); done < n; {
		count := min(uint32(perChunk), n-done)
		for i := range count {
			// Reuse the chunk buffer: copy in an empty page, give it its id
			// and seal it.
			page := &Page{ID: base + done + i, Buf: chunk[int(i)*size : int(i+1)*size]}
			copy(page.Buf, empty.Buf)
			page.setID(page.ID)
			page.Seal()
		}
		off := int64(base+done) * int64(size)
		if _, err := p.f.WriteAt(chunk[:int(count)*size], off); err != nil {
			return err
		}
		done += count
	}
	return nil
}

// Sync flushes everything written to the file onto the disk.
func (p *Pager) Sync() error { return p.f.Sync() }

// WriteDirty writes every page in the dirty table to the file, in page
// order. Page 0 is left out: the header is written last, on its own, with
// WriteHeader. It doesn't flush; call Sync after.
func (p *Pager) WriteDirty() error {
	ids := slices.Sorted(maps.Keys(p.dirty))
	size := int64(p.hdr.PageSize)
	for i, id := range ids {
		if i == len(ids)/2 {
			faultpoint.Hit("ckpt.mid-write")
		}
		if id == 0 {
			continue
		}
		if _, err := p.f.WriteAt(p.dirty[id].Buf, int64(id)*size); err != nil {
			return err
		}
	}
	return nil
}

// WriteHeader writes h as page 0 and makes it the current header. It
// doesn't flush; call Sync after.
func (p *Pager) WriteHeader(h Header) error {
	if _, err := p.f.WriteAt(h.Encode(), 0); err != nil {
		return err
	}
	p.hdr = h
	delete(p.dirty, 0) // the file now has the newest page 0
	return nil
}

// WritePage writes one page image straight into the file. Recovery uses it
// to copy pages from the log back into the database.
func (p *Pager) WritePage(id uint32, buf []byte) error {
	_, err := p.f.WriteAt(buf, int64(id)*int64(p.hdr.PageSize))
	return err
}

// ReloadHeader reads page 0 from the file again and checks it. Needed after
// recovery, which may have written a newer page 0.
func (p *Pager) ReloadHeader() error {
	buf := make([]byte, HeaderSize)
	if _, err := p.f.ReadAt(buf, 0); err != nil {
		return err
	}
	h, err := DecodeHeader(buf)
	if err != nil {
		return util.ErrCorrupt("page 0: " + err.Error())
	}
	p.hdr = h
	return nil
}

// ClearDirty empties the dirty table, once its pages are safely in the file.
func (p *Pager) ClearDirty() { clear(p.dirty) }

// DirtyCount is how many pages are waiting in memory to be written.
func (p *Pager) DirtyCount() int { return len(p.dirty) }

// Stats returns how many pages were asked for, and how many of those had
// to be read from the file.
func (p *Pager) Stats() (gets, fileReads uint64) {
	return p.gets.Load(), p.fileReads.Load()
}

// Close closes the file, which also releases the lock.
func (p *Pager) Close() error {
	return p.f.Close()
}
