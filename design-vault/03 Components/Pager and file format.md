---
tags: [component]
packages: [internal/storage]
requirements: [M1, M8, NFR-5.4, NFR-5.5, S1]
---
# Pager and file format

The pager is the only thing that touches `X.db`. Every other component asks it for pages by id.

## File format (exactly §6.7)
See [[Page layout]] for the drawn version.

**Page 0 – file header**
| Off | Field | Type | Our rule |
|---|---|---|---|
| 0 | magic | char[8] | `"PSPDB000"`, else refuse to open |
| 8 | formatVersion | u16 | `1`, else refuse |
| 10 | pageSize | u32 | power of two, 512..65536, else refuse (create: reject flag) |
| 14 | pageCount | u32 | pages that belong to the db; later bytes in the file are ignored |
| 18 | catalogRoot | u32 | `1` at creation |
| 22 | freeListRoot | u32 | always `0` (no free list in scope) |
| 26 | cleanShutdown | u8 | `0` while running, `1` after orderly close |
| 27 | lastCheckpoint | u64 | LSN of last checkpoint |
| 35 | headerChecksum | u32 | CRC-32 of bytes 0–34 |
| 39 | reserved | — | zeros to page end |

**Other pages – 21-byte header**: `pageId u32 | pageType u8 | slotCount u16 | tombstoneCount u16 | dataStart u32 | overflowNext u32 | checksum u32`, then slot directory at byte 21. See [[Slotted pages and compaction]].

Page types used: 1 catalog, 2 primary bucket, 4 overflow. (3 secondary and 5 free list are never written; decoder accepts them as "known but unused".)

> [!check] Spec check (step 0.2, 8 Dec)
> Both tables were checked field by field against `PSP_database.pdf` §6.7 (offsets, widths, order, sizes 39 B + reserved and 21 B), and they match. The page checksum is the CRC of the whole page with bytes 17–20 counted as zero (see [[Codec and util]]). The vault's only deviation is `freeListRoot` always being 0 (no free list, see [[Scope and deltas]]).

## In-memory types (shape, not code)
- `Page` — `{ ID uint32; Buf []byte }` where `len(Buf) == pageSize`. Accessor methods read/write header fields at fixed offsets. **Once published, `Buf` is read-only** (invariant 1).
- `Header` — decoded page 0 fields. The engine keeps the *current* header in memory; a `Tx` gets a copy and may bump `pageCount`.
- `Pager` — `{ f *os.File; pageSize uint32; dirty map[uint32]*Page; cache *LRU (optional); stats }`.

## Pager operations
| Op | Who calls it | Lock held by caller | Behaviour |
|---|---|---|---|
| `Open(path, pageSizeFlag)` | `engine.Open` | — | `OpenFile(O_RDWR\|O_CREATE, 0644)`, **then `flock`** (lock before looking at the contents, so two processes can't both initialise). If size == 0 ⇒ *initialise*: write page 0 + page 1 (empty catalog page) in one `WriteAt`, fsync file **and parent directory**. Else read page 0, verify magic/version/size/CRC. A non-empty file with an invalid header is refused ("corrupt or incompletely created; if you just created it, delete it"); never auto-delete. If `-page-size` was given and differs from the file's ⇒ refuse with a clear message. |
| `Get(id) (*Page, error)` | readers and Tx | RLock or Lock | `id ≥ pageCount` ⇒ error. Look up **dirty table** → **LRU** → `f.ReadAt(buf, id*pageSize)` (short read / `io.EOF` ⇒ corruption), verify `pageId` field and CRC, then **structural validation** (see [[Slotted pages and compaction]] § Decode validation) ⇒ corruption error if anything is wrong. Insert clean page into LRU. |
| `Publish(pages)` | `Tx.Commit` after WAL fsync | Lock | Put each page into dirty table (replacing pointer). Drop any LRU copy of the same id. |
| `Checkpoint()` | engine | Lock | `WriteAt` every dirty page **except page 0** (sorted by id for sequential I/O), `f.Sync()`, then write page 0 from the *in-memory* header with `lastCheckpoint = last LSN` and sync, then `wal.Reset()`, then move dirty pages into LRU / drop them. Any I/O error ⇒ poisoned (invariant 6); the WAL is never reset after a failed step. |
| `Close()` | engine | Lock | Checkpoint, set `cleanShutdown=1`, write + sync header, delete WAL, fsync dir, unlock file. |

### Who reads the dirty table concurrently?
Readers (under RLock) read the `dirty` map; only `Publish`/`Checkpoint` write it and they run under the exclusive lock. A Go map is safe for **concurrent reads with no writer**, and the RWMutex guarantees there's no writer while readers run. So the dirty map needs **no extra mutex**. The LRU is different: a *read* (hit) mutates recency, so it needs its own mutex; see [[Page cache]].

## Allocation (no free list)
`Tx.Alloc(type)` = take `hdr.pageCount`, increment it in the tx's header copy, create a zeroed page in the working set with `dataStart = pageSize`. Page 0 joins the working set so the new `pageCount` is logged in the same commit group (§6.9).

`Tx.PreformatRun(n, type)` for a new collection's bucket pages is **different** (ADR-11), because `bucketCount` may be up to 16,777,216 (64 GiB at 4 KiB) and must not go through the working set or the WAL:
1. `base = tx.hdr.pageCount`; check `base + n ≤ 2^32 − 1` else `507 LIMIT_REACHED`.
2. Stream empty, sealed bucket pages (`pageId`, type 2, `dataStart = pageSize`, CRC) to `X.db` at ids `base … base+n−1` with `WriteAt` in chunks (e.g. 1 MiB); memory stays O(chunk).
3. `f.Sync()` the db file (`faultpoint "create.after-preformat"`).
4. `tx.hdr.pageCount += n`; page 0 joins the working set. Only the normal commit (catalog page + page 0) makes the run part of the database.
A crash or error before the commit leaves bytes at ids ≥ the durable `pageCount`, which are ignored and later overwritten. Pre-formatted pages are clean (on disk), so they never enter the dirty table. Pre-format must run **before** any `Alloc` in the same Tx so the ids don't overlap.

Limit: `pageCount` is u32 ⇒ 16 TiB at 4 KiB. Overflow ⇒ `507 LIMIT_REACHED`.

New pages exist only in the working set / dirty table until checkpoint, so the file may be *shorter* than `pageCount × pageSize` while running. That's fine: `Get` always checks the dirty table first. At checkpoint `WriteAt` extends the file.

## Startup cost (NFR 5.1: < 50 ms clean open)
Clean open reads page 0 and the catalog chain only. No scan.

## Concurrency notes (S1)
- `os.File.ReadAt` is documented safe for concurrent use; each call is a `pread`. Two readers missing the same page both read it; harmless (optional: `singleflight`-style dedupe, not worth it).
- Buffers returned by `ReadAt` are fresh allocations per miss, owned by the new `*Page`. Use a `sync.Pool` only for *scratch* buffers, never for published pages.
- Stats counters (`reads`, `hits`, `misses`) are `atomic.Uint64`.

## Tests
T-STO-01 (one file, header fields, reopen with non-default size), T-STO-02 (size bounds), T-STO-03 (golden bytes), T-STO-04 (CRC/pageId mismatch refused), T-STO-11 (second process refused), T-PRF-02 (clean open time), T-CON-05 (concurrent misses).
