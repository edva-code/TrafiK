package catalog

// Collection describes one collection.
type Collection struct {
	ID           uint16
	Name         string
	PrimaryField string
	BucketBase   uint32 // first bucket page
	BucketCount  uint32
	RecordCount  uint64
	EntryBytes   uint64

	// The catalog pages that hold this collection's two records. We keep the
	// page, not the slot: slot numbers change when a page is compacted.
	collPage uint32
	idxPage  uint32
}
