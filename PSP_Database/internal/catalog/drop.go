package catalog

import (
	"encoding/binary"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Drop removes a collection as part of the write tx. Its two catalog
// records are deleted; its bucket pages are simply no longer used (space
// isn't reused, which is fine for this project).
func (cat *Catalog) Drop(tx storage.Tx, name string) error {
	c, ok := cat.byName[name]
	if !ok {
		return util.ErrNoCollection(name)
	}
	if err := deleteRecord(tx, c.collPage, typeCollection, c.ID); err != nil {
		return err
	}
	if err := deleteRecord(tx, c.idxPage, typeIndex, c.ID); err != nil {
		return err
	}
	tx.OnCommit(func() { delete(cat.byName, name) })
	return nil
}

// deleteRecord deletes one record from a catalog page, and tidies the page
// up once most of it is deleted records.
func deleteRecord(tx storage.Tx, pageID uint32, typ uint8, collID uint16) error {
	p, err := tx.Writable(pageID)
	if err != nil {
		return err
	}
	slot, _, err := findRecord(p, typ, collID)
	if err != nil {
		return err
	}
	p.Delete(slot)
	if p.NeedsCompaction() {
		p.Compact()
	}
	return nil
}

// AddCounts changes a collection's record count and entry bytes by the
// given amounts (negative to go down), in the same write as the records
// themselves, so the counts always match the data.
func (cat *Catalog) AddCounts(tx storage.Tx, name string, dRecords, dBytes int64) error {
	c, ok := cat.byName[name]
	if !ok {
		return util.ErrNoCollection(name)
	}
	if err := addToField(tx, c.collPage, typeCollection, c.ID, offRecordCount, dRecords); err != nil {
		return err
	}
	if err := addToField(tx, c.idxPage, typeIndex, c.ID, offEntryBytes, dBytes); err != nil {
		return err
	}
	tx.OnCommit(func() {
		c.RecordCount = uint64(int64(c.RecordCount) + dRecords)
		c.EntryBytes = uint64(int64(c.EntryBytes) + dBytes)
	})
	return nil
}

// addToField adds d to the u64 at offset off in a record. Records have a
// fixed size, so it's changed right where it is.
func addToField(tx storage.Tx, pageID uint32, typ uint8, collID uint16, off int, d int64) error {
	p, err := tx.Writable(pageID)
	if err != nil {
		return err
	}
	_, rec, err := findRecord(p, typ, collID)
	if err != nil {
		return err
	}
	n := int64(binary.LittleEndian.Uint64(rec[off:])) + d
	binary.LittleEndian.PutUint64(rec[off:], uint64(n))
	return nil
}
