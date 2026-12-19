---
tags: [architecture, seams]
status: draft (step 0.3), waiting for agreement
updated: 2026-12-08
---
# Interfaces (the frozen seams)

This note lists, package by package from the bottom up, every name and shape another package is allowed to depend on. It contains shapes only; the bodies live in the component notes. Once all three of us have ticked [[#Agreement]], a change to anything here needs a PR that a second person reviews (step 0.3).

**Proposals.** Writing the seams down showed five places where the plan as written either does not compile or leaks a lower layer upward. They are marked **(P1)** to **(P5)** and explained in [[#Seam review]]. Agreeing to this note means agreeing to them, and step 0.6 then reads its allowed edges from the [[#Dependency direction|dependency table]] at the bottom.

---

## `util` (stdlib only)
```go
type Error struct { Status int; Code, Msg string }
func (e *Error) Error() string
// One constructor per code. Status in brackets.
ErrQuerySyntax(pos int, msg string)   // 400 QUERY_SYNTAX, msg ends "at position N"
ErrInvalidJSON(msg string)            // 400 INVALID_JSON
ErrMissingKey(field string)           // 400 MISSING_KEY
ErrInvalidKey(msg string)             // 400 INVALID_KEY      (§6.5)
ErrInvalidName(msg string)            // 400 INVALID_NAME     (§6.10, §7)
ErrMissingQuery()                     // 400 MISSING_QUERY
ErrNoCollection(name string)          // 404 NO_COLLECTION
ErrNoRecord(key string)               // 404 NO_RECORD
ErrDuplicateKey(key string)           // 409 DUPLICATE_KEY
ErrAlreadyExists(what string)         // 409 ALREADY_EXISTS
ErrRecordTooLarge(msg string)         // 413 RECORD_TOO_LARGE (record, or body over 256 KiB)
ErrInternal(msg string)               // 500 INTERNAL
ErrCorrupt(msg string)                // 500 INTERNAL, message starts "corrupt database: "
ErrRecovering()                       // 503 RECOVERING
ErrLimitReached(msg string)           // 507 LIMIT_REACHED
ErrMethodNotAllowed(method string)    // 405 METHOD_NOT_ALLOWED
// Codes not named yet (open question in [[00 Home]]); placeholders until agreed:
ErrUnsupportedMediaType(got string)   // 415 UNSUPPORTED_MEDIA_TYPE ?
ErrNotImplemented(what string)        // 501 NOT_IMPLEMENTED ?
ErrNotFound(path string)              // 404 NOT_FOUND ?  (unknown path)
ErrInvalidParameter(msg string)       // 400 INVALID_PARAMETER ?  (limit/offset/bucketCount, dropping the primary index)

PageChecksum(page []byte) uint32       // bytes 17–20 counted as zero, buffer not modified
HeaderChecksum(page0 []byte) uint32    // bytes 0–34
WALEntryChecksum(head []byte, payload []byte) uint32 // bytes 0–16 + payload
FNV1a64(b []byte) uint64
Bucket(hash uint64, bucketCount uint32) uint32
LockFile(f *os.File, path string) error
faultpoint.Hit(name string)
```

## `codec` (→ util)
```go
type Record struct {
    Raw    []byte            // compact JSON as stored: original field order and number text
    Fields map[string]string // top-level member → canonical text (only members that have one)
}
Validate(body []byte) error
Intake(body []byte) (Record, error)
Canonical(raw jsontext.Value) (text string, ok bool)
PrimaryKey(rec Record, field string) (string, error)

type Entry struct { Hash uint64; Key string; Payload []byte }
EncodeEntry(key string, payload []byte) []byte
DecodeEntry(b []byte) (Entry, error)
MaxEntry(pageSize uint32) int          // pageSize − 26
```

## `wal` (→ util)
`wal` sits below `storage`, so it cannot use `storage.Page` **(P4)**.
```go
type Image struct { ID uint32; Buf []byte }
type Options struct { NoSync bool; Hooks *Hooks }   // Hooks: FailNextWrite, FailNextSync (tests only, nil in production)
Create(path string, pageSize uint32, o Options) (*Log, error)
Open(path string, pageSize uint32, o Options) (*Log, error)
(*Log) Append(firstLSN uint64, images []Image) (lastLSN uint64, err error) // errors.Is(err, ErrFatal) ⇒ log and exit
(*Log) Sync() error
(*Log) Reset() error
(*Log) Size() int64
(*Log) Close() error
var ErrFatal error

type Result struct { Replayed, Skipped, Discarded int; LastLSN uint64 }
Replay(path string, pageSize uint32, lastCheckpoint uint64,
       apply func(id uint32, image []byte) error) (Result, error)
```

## `storage` (→ wal, codec, util)
```go
const ( TypeCatalog = 1; TypeBucket = 2; TypeSecondary = 3; TypeOverflow = 4; TypeFreeList = 5 )

type Header struct {
    FormatVersion uint16
    PageSize, PageCount, CatalogRoot, FreeListRoot uint32
    CleanShutdown bool
    LastCheckpoint uint64
}

type Page struct { ID uint32; Buf []byte }  // read-only once published (invariant 1)
NewPage(id uint32, pageType uint8, pageSize uint32) *Page
(*Page) PageType() uint8; SlotCount() uint16; TombstoneCount() uint16
(*Page) DataStart() uint32; OverflowNext() uint32; SetOverflowNext(uint32)
(*Page) Seal(); VerifyChecksum() error; Clone() *Page
(*Page) Free() int; Fits(n int) bool; Insert(entry []byte) (slot int, err error)
(*Page) Entry(i int) (b []byte, live bool); Iterate(fn func(i int, b []byte) error) error
(*Page) Delete(i int); NeedsCompaction() bool; LiveBytes() int; Compact()
Validate(p *Page, expectedID, pageCount uint32) error

// (P2) The two seams catalog, index and the 0.7 fake build on.
type PageSource interface {
    Get(id uint32) (*Page, error)                         // never writable
}
type Tx interface {
    PageSource
    Writable(id uint32) (*Page, error)                    // copy into the working set on first use
    Alloc(pageType uint8) (*Page, error)                  // id = pageCount, pageCount++
    PreformatRun(n uint32, pageType uint8) (base uint32, err error) // must come before any Alloc in the Tx
    OnCommit(fn func())                                   // (P3) runs after publish; dropped on error
}

// Pager: used by engine only.
Open(path string, pageSizeFlag uint32) (*Pager, error)
(*Pager) Header() Header
(*Pager) Get(id uint32) (*Page, error)
(*Pager) Publish(pages []*Page, h Header)
(*Pager) WriteDirty() error; WriteHeader(h Header) error; Sync() error
(*Pager) Close() error
```
`storage/storagetest.Mem` (step 0.7) implements `PageSource` and `Tx`.

## `catalog` (→ storage, codec, util)
```go
type Collection struct {
    ID uint16; Name, PrimaryField string
    BucketBase, BucketCount uint32
    RecordCount, EntryBytes uint64
    // unexported: catalog page ids of its two records (never slot numbers)
}
type Catalog struct { /* byName map, unexported */ }

Load(src storage.PageSource, catalogRoot uint32) (*Catalog, error)
(*Catalog) Lookup(name string) (Collection, error)          // NO_COLLECTION
(*Catalog) List() []Collection
(*Catalog) Create(tx storage.Tx, name, primaryField string, bucketCount uint32) (Collection, error)
(*Catalog) Drop(tx storage.Tx, name string) error
(*Catalog) AddCounts(tx storage.Tx, name string, dRecords, dBytes int64) error
ValidateName(name string) error; ValidatePrimaryField(f string) error; ValidateBucketCount(n int64) error
```
All in-memory changes are registered with `tx.OnCommit`, so a failed request leaves the map unchanged.

## `index` (→ storage, codec, util)
`index` takes a location, not a `catalog.Collection`, so it does not depend on `catalog` **(P5)**.
```go
type Loc struct { BucketBase, BucketCount uint32 }

Find(src storage.PageSource, l Loc, key string) (payload []byte, found bool, err error)
Insert(tx storage.Tx, l Loc, key string, payload []byte) (entryBytes int, err error) // DUPLICATE_KEY, RECORD_TOO_LARGE
Delete(tx storage.Tx, l Loc, key string) (entryBytes int, err error)
Replace(tx storage.Tx, l Loc, key string, payload []byte) (deltaBytes int, err error) // NO_RECORD
ScanBucket(src storage.PageSource, l Loc, b uint32, fn func(e codec.Entry) error) error
ScanAll(src storage.PageSource, l Loc, fn func(e codec.Entry) error) error
DeleteMatching(tx storage.Tx, l Loc, buckets []uint32, // nil = all buckets
               match func(payload []byte) (bool, error)) (n int, bytes int, err error)
```

## `engine` (→ catalog, index, storage, wal, codec, util)
```go
type Options struct {
    PageSize        uint32        // only used when creating
    CheckpointBytes int64         // default 16 MiB
    NoSync          bool          // tests only
    DemoReadDelay   time.Duration // S1 demo
    SerializeReads  bool          // S1 negative control
    Hooks           *wal.Hooks    // tests only
}
Open(path string, o Options) (*DB, error)   // lock + page 0 only; not ready yet
(*DB) Recover(ctx context.Context) error
(*DB) Ready() bool
(*DB) View(ctx context.Context, fn func(v *View) error) error
(*DB) Update(ctx context.Context, fn func(tx *Tx) error) error
(*DB) Stats(ctx context.Context) (Stats, error)
(*DB) Close() error

// *View implements storage.PageSource; *Tx implements storage.Tx.
(*View) Collection(name string) (catalog.Collection, error)
(*Tx)   Collection(name string) (catalog.Collection, error)

// (P1) What a query has to give the engine. query implements it, engine never imports query.
type Selector interface {
    Plan(primaryField string, bucketCount uint32) (buckets []uint32, plan string) // nil = all; called under the lock
    Match(payload []byte) (bool, error)
}
type QueryResult struct { Total int; Plan string; Records [][]byte } // subslices of published pages: read-only

// CRUD
(*DB) CreateCollection(ctx, name, primaryField string, bucketCount uint32) (catalog.Collection, error)
(*DB) DropCollection(ctx, name string) error
(*DB) ListCollections(ctx) ([]catalog.Collection, error)
(*DB) Insert(ctx, coll string, rec codec.Record) (key string, err error)
(*DB) Replace(ctx, coll string, rec codec.Record) error
(*DB) Get(ctx, coll, key string) ([]byte, error)
(*DB) Query(ctx, coll string, s Selector, offset, limit int) (QueryResult, error) // checks ctx every 64 pages
(*DB) DeleteWhere(ctx, coll string, s Selector) (deleted int, err error)

type Stats struct {
    PageSize, PageCount uint32; CacheHitRate float64; CheckpointPending bool
    ReadersActive, ReadersMax int64
    Collections []CollectionStats // name, records, pages, tombstones, loadFactor
}
```

## `query` (→ codec, util)
```go
type Node interface{ /* sealed */ }
type Or  struct { Children []Node }
type And struct { Children []Node }
type Eq  struct { Field, Value string }
Parse(s string) (Node, error)        // QUERY_SYNTAX with position
Print(n Node) string
NewSelector(n Node) *Selector        // nil Node = match all; satisfies engine.Selector
```

## `api` (→ engine, query, codec, util) and `cmd/trafikd`
```go
api.New(db *engine.DB, log *slog.Logger) http.Handler
```

---

## Seam review
This answers step 0.3's question: which seams leak a lower layer upward, and which make a layer hard to test alone.

| # | Problem in the plan as written | Fix in this note | What it changes |
|---|---|---|---|
| **P1** | `engine.Query(…, ast)` and `engine.DeleteWhere(coll, ast)` make `engine` import `query`, while `query` imports `engine` to read through a `View`. **Go refuses import cycles**, so this would not compile. | `engine` defines a small `Selector` interface (buckets + match). `query` implements it without importing `engine`; Go interfaces need no import. The scan, paging and ctx loop moves into `engine.Query`, and the page-level delete loop into `index.DeleteMatching`. | `query` drops to → codec, util. It becomes pure and testable with no engine. Step 45 builds the selector and `engine.Query`; step 46 builds `index.DeleteMatching` and `engine.DeleteWhere`. `Plan` runs under the lock, so a collection dropped and recreated with another `bucketCount` can't get a stale plan. |
| **P2** | `catalog` and `index` take a `Tx`, but `engine.Tx` lives above them, and the 0.7 fake needs something to implement. | `PageSource` and `Tx` are interfaces in `storage`. `engine.View`, `engine.Tx` and `storagetest.Mem` implement them. | 0.7 and steps 32–37 test without the engine, as planned. |
| **P3** | The catalog's in-memory "delta" must be applied after commit, but `catalog` can't see `engine`'s commit. | `Tx.OnCommit(fn)`: engine runs the callbacks after publish and drops them on error. | "A failed request changes nothing" holds for the map too, with no catalog-specific code in engine. |
| **P4** | `wal` is below `storage`, so `wal.Append` can't take `*storage.Page`. | `wal.Image{ID, Buf}`. | none; engine converts. |
| **P5** | `index` would need `catalog.Collection` for `bucketBase`/`bucketCount`, adding an edge not in the package table. | `index.Loc{BucketBase, BucketCount}`. | Keeps `index` → storage, codec, util. |

**Accepted leaks** (known, kept on purpose):
- `Tx.PreformatRun` lets `catalog` write pages straight to the file (ADR-11). Contract: only before any `Alloc` in the same Tx, otherwise it returns an error.
- `QueryResult.Records` and `Find`'s payload are subslices of published pages. They are valid after unlock because published pages never change (invariant 1); callers must never modify them.
- Test hooks travel through `engine.Options.Hooks`; they are nil in production.

## Dependency direction
For step 0.6. This changes the [[Architecture overview]] table in two rows (`query`, `catalog`/`index` explicit `util`).

| Package | May import |
|---|---|
| `cmd/trafikd` | api, engine |
| `api` | engine, query, codec, util |
| `query` | codec, util **(was: engine, codec)** |
| `engine` | catalog, index, storage, wal, codec, util |
| `catalog` | storage, codec, util |
| `index` | storage, codec, util |
| `storage` | wal, codec, util |
| `wal` | util |
| `codec` | util |
| `util` | stdlib only |

## Agreement
- [ ] SD (storage & durability)
- [ ] DI (data & indexing)
- [ ] IQ (interface & quality)
- [ ] Unnamed error codes settled (open question in [[00 Home]])

Once all are ticked: update the `query` row in [[Architecture overview]], and the wording of steps 45 and 46 in [[Step-by-step build plan]].
