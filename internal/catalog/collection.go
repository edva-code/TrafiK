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
}
