package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// Catalog is the list of collections, kept in memory. It's read once at
// start-up from the catalog pages, a chain of pages starting at the root.
//
// Reads may use it at the same time; it only changes when a write commits.
type Catalog struct {
	byName map[string]*Collection
	root   uint32 // first catalog page
	tail   uint32 // last catalog page: new records go here
}

// Load reads every collection from the catalog pages.
func Load(src storage.PageSource, root uint32) (*Catalog, error) {
	colls := map[uint16]*Collection{}
	indexes := map[uint16]indexRecord{}
	idxPages := map[uint16]uint32{}
	seen := map[uint32]bool{}

	tail := root
	for id := root; id != 0; {
		if seen[id] {
			return nil, util.ErrCorrupt(fmt.Sprintf("catalog pages loop back to page %d", id))
		}
		seen[id] = true
		page, err := src.Get(id)
		if err != nil {
			return nil, err
		}
		err = page.Iterate(func(_ int, b []byte) error {
			switch {
			case len(b) > 0 && b[0] == typeCollection:
				c, err := decodeCollection(b)
				if err != nil {
					return err
				}
				if colls[c.ID] != nil {
					return util.ErrCorrupt(fmt.Sprintf("two collections with id %d", c.ID))
				}
				c.collPage = id
				colls[c.ID] = &c
			case len(b) > 0 && b[0] == typeIndex:
				r, err := decodeIndex(b)
				if err != nil {
					return err
				}
				if _, dup := indexes[r.collID]; dup || !r.primary {
					return util.ErrCorrupt(fmt.Sprintf("unexpected index record for collection %d", r.collID))
				}
				indexes[r.collID] = r
				idxPages[r.collID] = id
			default:
				return util.ErrCorrupt(fmt.Sprintf("unknown record on catalog page %d", id))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		tail = id
		id = page.OverflowNext()
	}

	// Every collection must have its index record, and the other way round.
	if len(indexes) != len(colls) {
		return nil, util.ErrCorrupt("collection and index records don't pair up")
	}
	cat := &Catalog{byName: map[string]*Collection{}, root: root, tail: tail}
	for id, c := range colls {
		r, ok := indexes[id]
		if !ok {
			return nil, util.ErrCorrupt(fmt.Sprintf("collection %q has no index record", c.Name))
		}
		if cat.byName[c.Name] != nil {
			return nil, util.ErrCorrupt(fmt.Sprintf("two collections named %q", c.Name))
		}
		c.BucketBase, c.BucketCount, c.EntryBytes = r.bucketBase, r.bucketCount, r.entryBytes
		c.idxPage = idxPages[id]
		cat.byName[c.Name] = c
	}
	return cat, nil
}

// Lookup finds a collection by name.
func (cat *Catalog) Lookup(name string) (Collection, error) {
	c, ok := cat.byName[name]
	if !ok {
		return Collection{}, util.ErrNoCollection(name)
	}
	return *c, nil
}

// List returns every collection, sorted by name.
func (cat *Catalog) List() []Collection {
	list := make([]Collection, 0, len(cat.byName))
	for _, c := range cat.byName {
		list = append(list, *c)
	}
	slices.SortFunc(list, func(a, b Collection) int { return strings.Compare(a.Name, b.Name) })
	return list
}
