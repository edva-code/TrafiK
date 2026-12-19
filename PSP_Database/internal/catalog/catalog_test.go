package catalog

import (
	"testing"

	"github.com/edva-code/TrafiK/internal/storage"
	"github.com/edva-code/TrafiK/internal/util"
)

// pages is a tiny in-memory PageSource for tests.
type pages map[uint32]*storage.Page

func (m pages) Get(id uint32) (*storage.Page, error) {
	if p, ok := m[id]; ok {
		return p, nil
	}
	return nil, util.ErrCorrupt("no such page")
}

// catalogPage makes a catalog page holding the given records.
func catalogPage(t *testing.T, id, next uint32, records ...[]byte) *storage.Page {
	t.Helper()
	p := storage.NewPage(id, storage.TypeCatalog, 4096)
	for _, r := range records {
		if _, err := p.Insert(r); err != nil {
			t.Fatal(err)
		}
	}
	p.SetOverflowNext(next)
	return p
}

func records(t *testing.T, c Collection) (coll, idx []byte) {
	t.Helper()
	coll, err := encodeCollection(c)
	if err != nil {
		t.Fatal(err)
	}
	idx, err = encodeIndex(c)
	if err != nil {
		t.Fatal(err)
	}
	return coll, idx
}

func TestLoadTwoPages(t *testing.T) {
	people := Collection{ID: 0, Name: "people", PrimaryField: "id", BucketBase: 3, BucketCount: 64, RecordCount: 2, EntryBytes: 90}
	cars := Collection{ID: 1, Name: "cars", PrimaryField: "plate", BucketBase: 67, BucketCount: 8}
	pc, pi := records(t, people)
	cc, ci := records(t, cars)
	// people's index record sits on the second page, apart from its collection record.
	src := pages{
		1: catalogPage(t, 1, 2, pc, cc),
		2: catalogPage(t, 2, 0, ci, pi),
	}

	cat, err := Load(src, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cat.Lookup("people")
	people.collPage, people.idxPage = 1, 2
	if err != nil || got != people {
		t.Errorf("people: %+v, %v", got, err)
	}
	if list := cat.List(); len(list) != 2 || list[0].Name != "cars" || list[1].Name != "people" {
		t.Errorf("list: %+v", list)
	}
	if cat.tail != 2 {
		t.Errorf("tail %d, want 2", cat.tail)
	}
	if _, err := cat.Lookup("nope"); err == nil {
		t.Error("found a collection that doesn't exist")
	}
}

func TestLoadEmpty(t *testing.T) {
	cat, err := Load(pages{1: catalogPage(t, 1, 0)}, 1)
	if err != nil || len(cat.List()) != 0 {
		t.Errorf("empty catalog: %v, %v", cat, err)
	}
}

func TestLoadRefusesBrokenCatalog(t *testing.T) {
	a, ai := records(t, Collection{ID: 0, Name: "a"})
	b, bi := records(t, Collection{ID: 1, Name: "a"}) // same name as a
	c, _ := records(t, Collection{ID: 0, Name: "c"})  // same id as a

	cases := map[string]pages{
		"collection without index": {1: catalogPage(t, 1, 0, a)},
		"index without collection": {1: catalogPage(t, 1, 0, ai)},
		"two with one name":        {1: catalogPage(t, 1, 0, a, ai, b, bi)},
		"two with one id":          {1: catalogPage(t, 1, 0, a, ai, c)},
		"pages loop":               {1: catalogPage(t, 1, 2, a, ai), 2: catalogPage(t, 2, 1)},
		"unknown record":           {1: catalogPage(t, 1, 0, []byte{9, 9, 9})},
	}
	for name, src := range cases {
		if _, err := Load(src, 1); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
