package storage

// PageSource is anything you can read pages from. A read (engine.View) and a
// write (engine.Tx) both are, so code that only reads can take either.
type PageSource interface {
	// Get returns page id. The page must not be changed.
	Get(id uint32) (*Page, error)
}

// Tx is a write in progress. Changes stay private to the Tx until it
// commits; if the write fails they are simply thrown away.
type Tx interface {
	PageSource

	// Writable returns a private copy of page id that may be changed.
	// Asking again for the same id gives the same copy.
	Writable(id uint32) (*Page, error)

	// Alloc adds a new empty page at the end of the database.
	Alloc(pageType uint8) (*Page, error)

	// PreformatRun writes n empty pages straight to the file and returns
	// the first one's id. It's for a new collection's buckets, which can be
	// far too many to keep in memory. It must come before any Alloc.
	PreformatRun(n uint32, pageType uint8) (base uint32, err error)

	// OnCommit runs fn after the write has been committed. If the write
	// fails, fn never runs.
	OnCommit(fn func())
}
