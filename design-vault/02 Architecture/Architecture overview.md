---
tags: [architecture]
---
# Architecture overview

## Shape
- **One process, one file, one writer at a time, many readers.** `trafikd` opens `X.db` (and `X.db.wal` while running), takes an exclusive `flock`, recovers if needed, then serves HTTP.
- **Layered packages, dependencies point down only** (§6.1, NFR 5.5). The storage engine is fully usable and testable with no HTTP server.
- **Engine API is the seam.** Everything above `engine` speaks in collections, records and predicates; everything below speaks in pages.

![[Component diagram]]

## Packages
We follow §6.1 but add an `engine` package as the single owner of the database lock and transactions, because the spec's packages don't say *who* coordinates a request across catalog + index + storage + wal. Having one place makes S1 a one-file concern.

| Package | Owns | Depends on | Area owner (scope PDF) |
|---|---|---|---|
| `cmd/trafikd` | flags, signal handling, wiring | `api`, `engine` | interface & quality |
| `internal/api` | HTTP routing, body limits, JSON envelopes, error→status mapping, request log | `query`, `engine` | interface & quality |
| `internal/query` | parser, AST, planner, executor (filter + paging) | `engine` (read view), `codec` | interface & quality |
| `internal/engine` | `DB`: open/close, **RWMutex**, `View`/`Update` transactions, checkpoint trigger, stats | `catalog`, `index`, `storage`, `wal` | storage & durability |
| `internal/catalog` | collection metadata, in-memory map, catalog pages | `storage`, `codec` | data & indexing |
| `internal/index` | FNV bucket selection, chain walk, insert/find/delete record in bucket | `storage`, `codec` | data & indexing |
| `internal/storage` | file header, page format, pager (ReadAt/WriteAt), dirty table, optional LRU, slotted page ops, compaction, allocation | `wal`, `codec`, `util` | storage & durability |
| `internal/wal` | log file format, append commit group + fsync, reader/replay, truncate | `util` | storage & durability |
| `internal/codec` | LE helpers, JSON validation/compaction, canonical text, primary-key rules | `util` | data & indexing |
| `internal/util` | CRC-32, FNV-1a, error type with codes, `faultpoint` hook, `flock` wrapper | stdlib only | data & indexing |

> [!note] Why `wal` is *below* `storage`
> §6.1 puts `wal` under `storage` so "no page write can bypass it". We keep that: only the pager's `Commit` and `Checkpoint` write pages, and both go through `wal` first.

## The six invariants (pin these to the wall)
1. **Published pages are immutable.** A `*Page` reachable from the dirty table or cache is never modified. A writer copies it into its working set first (copy-on-write). This is what lets readers run without page locks.
2. **WAL before data.** No byte reaches a page of `X.db` whose id is below the committed `pageCount` unless the commit group containing that page image has been `fsync`ed to `X.db.wal`. The single deliberate exception is *pre-formatting* a new collection's bucket run at ids ≥ `pageCount` (ADR-11): those bytes are not part of the database until the commit that raises `pageCount`, so a crash leaves them as ignored trailing bytes (§6.7: "later bytes in the file are ignored").
3. **Ack after fsync.** The HTTP response for a write is sent only after `wal.Append` returned from `fsync` (M8, NFR 5.2).
4. **All file I/O is positional.** Only `ReadAt`/`WriteAt` (pread/pwrite) on the db file. No `Seek`, no `Read`, no `Write` on it. The shared file offset then does not exist as shared state.
5. **One lock decides who runs.** Readers hold `db.mu.RLock()` for the whole request; a writer holds `db.mu.Lock()` from planning to after publish (and checkpoint, if triggered). Nothing else blocks across I/O.
6. **Fail-stop after the log.** If anything goes wrong once a commit group has started reaching the WAL and cannot be cleanly rolled back (append error whose truncate fails, any `fsync` error, a panic between fsync and publish, any checkpoint I/O error), the DB enters the **poisoned** state: every later request gets `500 INTERNAL`, the process logs and exits non-zero, and the next start recovers from the WAL. An `fsync` is never retried (ADR-12). Otherwise memory and log disagree, and the next checkpoint would truncate acknowledged data away.

## Request lifecycle
### Read (`GET /{collection}?query=…`)
1. `api` validates params, parses query (no lock needed: pure CPU).
2. `engine.View(func(v *View) error)` takes **RLock**.
3. `catalog.Lookup(name)` from memory → 404 if missing.
4. `query.Plan` → `primary-index` (one bucket chain) or `full-scan` (all bucket chains of the collection).
5. Pages fetched through `pager.Get(id)`: dirty table → LRU (optional) → `ReadAt` + CRC check.
6. Records decoded, tombstones skipped, predicate checked in memory, `total` counted, `offset`/`limit` applied.
7. RUnlock, render envelope. Details: [[Read path sequence]].

### Write (`POST`/`PUT`/`DELETE /{collection}`, collection DDL)
1. `api` validates body (size, content type, JSON) before taking any lock.
2. `engine.Update(func(tx *Tx) error)` takes **Lock** (waits for in-flight readers to finish; new readers queue behind it).
3. Work happens on `tx`: page reads go *working set → dirty table → cache → file*; modifications create private copies.
4. Any error ⇒ drop the working set; nothing changed (§7.4 "a failed request changes nothing").
5. Commit: seal pages (CRC), `wal.Append(images…, commit)` + `fsync`, publish working set into dirty table, apply catalog delta in memory.
6. If WAL size ≥ threshold ⇒ checkpoint while still holding Lock.
7. Unlock, respond. Details: [[Write path sequence]].

## Process lifecycle
`Opening → (Recovering) → Ready → Closing → Closed` (+ `Poisoned`, terminal). Startup order is fixed (ADR-14):
1. Open/create `X.db` and take the `flock` **before** binding the port, so a second process fails with "already open", not "address in use" (T-STO-11).
2. Verify page 0 (magic, version, page size, header CRC). Failures exit immediately.
3. Bind the listener and start serving; the ready gate answers `503 RECOVERING` (only `/health` answers 200).
4. Run recovery (if `cleanShutdown == 0`), load the catalog, then set `ready`.

While `Recovering` the API returns `503 RECOVERING`. On SIGINT/SIGTERM: `http.Server.Shutdown` drains requests, then `db.Close()` takes Lock, checkpoints, sets `cleanShutdown=1`, fsyncs, deletes the WAL, releases `flock`. See [[Recovery sequence]] and [[Lock state machine]].

## Technology choices (Go 1.27)
| Need | Choice | Note |
|---|---|---|
| HTTP routing | `net/http` `ServeMux` method+wildcard patterns (`"GET /{collection}"`) | Literal paths (`/collections`, `/health`, `/stats`) win over `/{collection}` by specificity. |
| JSON | `encoding/json/v2` + `encoding/json/jsontext` (GA in 1.27) | v2 **rejects duplicate member names by default** → spec rule for free. `jsontext` gives token streaming to enforce depth ≤ 32 and to compact while keeping field order and number text. |
| Binary format | `encoding/binary.LittleEndian` (`PutUint32`, `AppendUint64`…) | No `binary.Read` with structs: explicit offsets match §6.7 tables. |
| Checksums / hash | `hash/crc32` (`crc32.ChecksumIEEE`), `hash/fnv` (`fnv.New64a`) | IEEE = poly 0xEDB88320, matches §6.7. |
| Locking | `sync.RWMutex` (db), `sync.Mutex` (cache), `sync/atomic` typed values (stats) | Go's RWMutex blocks new readers once a writer waits ⇒ no writer starvation. |
| File lock | `syscall.Flock(fd, LOCK_EX\|LOCK_NB)` | Linux-only now; no third-party dep needed. `gofrs/flock` still fine if already in use. |
| Durability | `(*os.File).Sync()` (fsync) | Used on WAL every commit, on db file at checkpoint. |
| Logging | `log/slog` JSON handler | One line per request with `plan`; recovery summary line. |
| Errors | own `util.Error{Status, Code, Msg}`; `errors.AsType[*util.Error](err)` (Go 1.26) at the API edge | |
| Tests | `testing`, fuzzing, `-race`, `b.Loop`, `t.ArtifactDir` (1.26) for demo outputs, `goroutineleak` profile (GA in 1.27) to catch leaked goroutines | |

See also: [[Go project layout]] · [[Decision log]]
