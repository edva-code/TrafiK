// Package storagetest has helpers for tests that read pages.
package storagetest

import "github.com/edva-code/TrafiK/internal/storage"

// Tracer wraps a PageSource and writes down every page read through it, so
// a test can check how many pages a lookup read, and which ones.
type Tracer struct {
	Src   storage.PageSource
	Reads []uint32
}

func (t *Tracer) Get(id uint32) (*storage.Page, error) {
	t.Reads = append(t.Reads, id)
	return t.Src.Get(id)
}
