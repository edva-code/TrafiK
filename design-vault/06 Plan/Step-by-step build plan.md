---
tags: [plan]
updated: 2026-12-08
---
# Step-by-step build plan

Every step is one sitting of focused work by one person and ends in something that can be reviewed and tested on its own. Do the steps in number order within a track; the **Needs** line says which steps of other tracks must be merged first. A step is finished only when everything under **Done when** passes with `go test -race` on Linux and a second member has reviewed it ([[Implementation plan]] § Review checklist).

Design details are not repeated here: each step links the note that specifies it. Test IDs: [[Test strategy]]. Fault points: [[Crash test matrix]].

**Owners:** **SD** storage & durability · **DI** data & indexing · **IQ** interface & quality · **ALL** whole team. Owners below include both 8 Dec rebalances: SD does 1, 2, 5 because the pager is their first user; DI does the S1 proof (58–61) and the benchmark (66) because SD is busiest in the last days (ADR-21). IQ does 4 (fault points) and 14 (page validation), because IQ has slack while waiting for the engine and SD is on the critical path (ADR-22).

The **Needs** lines are checked against the day-by-day order in [[Way of working]]: a step never needs something scheduled after it. Where a step is built in two parts, it says which part needs what. Steps that would otherwise wait for SD's engine (32, 33, 36, 37, 45) are developed and tested against the in-memory fake of step 0.7 and switched to the real `Tx` once step 21 is merged.

---

## Phase 0 — Before any code

### 0.1 · ALL · Development environment
The repo stays where it is (`C:\Users\<you>\Code\TrafiK`). Nobody moves it into Linux and nobody works in a separate Linux shell: Linux commands run **from the normal PowerShell/VS Code terminal in the repo folder**, prefixed with `wsl`. WSL starts in the same folder automatically (as `/mnt/c/Users/<you>/Code/TrafiK`). Windows is only the editor; every build and test runs on Linux, because the project is Linux-only (`syscall.Flock` does not compile on Windows).
- **Make (once per machine):**
  1. WSL2 with Ubuntu: `wsl -l -v` must show `Ubuntu … 2`; if it's missing, run `wsl --install -d Ubuntu`.
  2. In Ubuntu, install Go 1.27.4 from the official linux-amd64 tarball into `/usr/local/go`, and add `export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin` to `~/.profile`.
  3. In Ubuntu, run `sudo apt install build-essential`: `go test -race` needs cgo and gcc on Linux.
  4. Line endings: `.gitattributes` with `* text=auto eol=lf` (added in 0.4). Otherwise Windows checkouts get CRLF and `gofmt -l` reports every file.
  5. VS Code: `.vscode/settings.json` with `"go.toolsEnvVars": {"GOOS": "linux"}`, so the editor checks the code as Linux code and doesn't flag `syscall.Flock`.
- **How to run things** (from the repo folder in PowerShell; `bash -lc` loads `~/.profile`, so `go` is found):
  - `wsl bash -lc "go test -race ./..."`
  - `wsl bash -lc "go vet ./... && gofmt -l ."`
  - `wsl bash -lc "go run ./cmd/trafikd -db ~/trafik-data/people.db"`, then `curl` from Windows against `127.0.0.1:7070` (WSL2 forwards localhost).
  - Optional: save these as VS Code tasks (`.vscode/tasks.json`) to run them from the command palette.
- **Where database files live:** manual runs and the demo keep the db under `~/trafik-data/` (Linux filesystem), **never under `/mnt/c`**, because `flock` and `fsync` are not reliable on the Windows mount. Tests are already safe: `t.TempDir()` is under `/tmp` inside Linux. The Windows `go` install is not used for this project.
- **JSON v2 check (do this first, it decides step 6):** `wsl bash -lc "go doc encoding/json/jsontext.Decoder"`. If it prints the type, v2 is usable as is. If it says the package is not found, v2 is still behind an experiment flag in this Go version: set `GOEXPERIMENT=jsonv2` in `~/.profile` **and** in the CI job's `env:`, and note it in the README.
- **Done when:** in the repo folder, `wsl bash -lc "go version && pwd"` prints `go1.27.4 linux/amd64` and `/mnt/c/.../TrafiK`, `wsl bash -lc "go test -race ./..."` runs (no tests yet is fine), and the JSON v2 check above is answered.

### 0.2 · ALL · Spec check
- **Make:** `PSP_database.pdf` is already in the repo and Q1–Q3 are answered (ADR-17..19). Compare its §6.7, §6.9, §6.10 and §7.4 tables field by field with [[Pager and file format]], [[WAL, checkpoints and recovery]], [[Catalog and collections]] and [[Requirements traceability]] (§7 checklist). Read the PDF, not copied text: copying drops underscores (`QUERY_SYNTAX`, names with `_`).
- **Done when:** every offset table in the vault has been ticked against the spec.

### 0.3 · ALL · Freeze the seams
- **Make:** a vault note `Interfaces` listing, as names and shapes only: `util.Error` and every §7.4 constructor; `storage.Page`, `storage.Header`; `PageSource { Get }`; `Tx { Get, Writable, Alloc, PreformatRun }`; `engine.Options { PageSize, CheckpointBytes, NoSync, test hooks }`; `engine.DB { Open, Recover, View, Update, Stats, Close, Ready }`; engine CRUD (`CreateCollection`, `DropCollection`, `ListCollections`, `Insert`, `Replace`, `Get`, `Query`, `DeleteWhere`); `wal.Log { Create/Open, Append, Sync, Reset, Size, Replay }`.
- **Done when:** all three members agree; later changes go through review.

### 0.4 · IQ · Repo clean-up and skeleton
- **Make:** keep `hello.go` as it is; add `.gitattributes` (`* text=auto eol=lf`); fix `.gitignore` (remove the stray line; add `/trafikd`, `*.db`, `*.db.wal`, `*.test`, `*.out`, `design-vault/.obsidian/workspace*.json`); trim `README.md` to title, description and a "Build & run" placeholder. Create the directories from [[Go project layout]] with a `doc.go` package comment in each `internal/*` package and an empty `main` in `cmd/trafikd` and `cmd/readdemo`.
- **Done when:** `wsl bash -lc "go build ./... && go vet ./..."` passes from the repo folder.

### 0.5 · IQ · CI workflow
- **Make:** `.github/workflows/ci.yml` (ubuntu-latest, `setup-go` from `go.mod`): `go vet ./...` → `gofmt -l .` must be empty → `go test -race -count=1 ./...` → `go test -run TestCrash -count=1 ./internal/engine` → `go build ./cmd/...`. Until code exists, the crash step is allowed to find no tests.
- **Done when:** running the same commands locally in WSL passes; CI goes green the first time the team pushes.

### 0.6 · IQ · Dependency-direction test
- **Make:** a test that runs `go list -deps` for every `internal/*` package and fails if a package imports one above it. Allowed edges come from the package table in [[Architecture overview]].
- **Done when:** the test passes on the skeleton and fails if you temporarily make `util` import `storage`.

### 0.7 · DI · In-memory page source for tests
- **Needs:** 13, 0.3
- **Make:** a small test-helper package `internal/storage/storagetest` with a `Mem` type: a `map[uint32]*storage.Page` plus a header copy, implementing the `PageSource` and `Tx` shapes frozen in 0.3 (`Get`, `Writable` that copies on first use, `Alloc`, `PreformatRun`). No file, no lock, no WAL. It exists so catalog, index and executor work can start before the real engine (steps 19–21) is merged.
- **Done when:** a page changed through `Writable` is not changed in what an earlier `Get` returned; `Alloc` grows `pageCount`. Once step 21 is merged, the catalog and index tests also run against the real engine (one extra subtest each), so the fake can never hide a mismatch.

---

## Phase 1 — Foundations (`util`, `codec`)

### 1 · SD · CRC helpers
- **Needs:** 0.4 · **Spec:** [[Codec and util]]
- **Make:** `util` functions, one per rule: page checksum (whole page with bytes 17–20 treated as zero, *without* modifying the buffer), header checksum (bytes 0–34), WAL entry checksum (bytes 0–16 + payload). All use `crc32.ChecksumIEEE`/`crc32.Update`.
- **Done when:** T-COD-02 golden values pass; computing a page checksum leaves the input bytes unchanged.

### 2 · SD · FNV-1a and bucket choice
- **Needs:** 1
- **Make:** `FNV1a64(b []byte) uint64` and `Bucket(hash, bucketCount) uint32`.
- **Done when:** T-COD-01: `"42"` → `0x07EE7E07B4B19223` → bucket 35/64; `"Doe"` → `0xE0B75919922BCEE3`.

### 3 · DI · Error type
- **Needs:** 0.3
- **Make:** `util.Error{Status, Code, Msg}` with `Error()`; one constructor per §7.4 row (QUERY_SYNTAX with position, INVALID_JSON, MISSING_KEY, INVALID_KEY, INVALID_NAME, MISSING_QUERY, NO_COLLECTION, NO_RECORD, DUPLICATE_KEY, ALREADY_EXISTS, RECORD_TOO_LARGE, INTERNAL, RECOVERING, LIMIT_REACHED, 415, METHOD_NOT_ALLOWED); `ErrCorrupt(msg)` mapping to 500 INTERNAL.
- **Done when:** a table test checks status + code of every constructor, and `errors.AsType[*util.Error]` finds each one through `fmt.Errorf("...: %w", err)`.

### 4 · IQ · Fault points
- **Needs:** 0.4
- **Make:** `util/faultpoint`: at package init read `TRAFIK_CRASH_AT`; if set, store the name and flip an `atomic.Bool`. `Hit(name)` returns at once when disabled; when the name matches it calls `os.Exit(137)`.
- **Done when:** a test re-runs its own binary as a child with `TRAFIK_CRASH_AT=x`: the child calling `Hit("x")` exits 137 and a deferred file write never happens; `Hit("y")` does nothing.

### 5 · SD · File lock
- **Needs:** 3
- **Make:** `util.LockFile(f *os.File, path string) error` using `syscall.Flock(fd, LOCK_EX|LOCK_NB)`. `EWOULDBLOCK` ⇒ error "database <path> is already open in another process".
- **Done when:** in-process: two separate `os.Open`s of one file → the second lock fails with that message (flock locks belong to the open file description, so this works within one process); a child-process variant fails the same way; closing the first file frees the lock.

### 6 · DI · JSON intake, part 1: validation
- **Needs:** 3 · **Spec:** [[Codec and util]] § JSON intake
- **Make:** `codec.Validate(body []byte)` with `jsontext.Decoder`, token by token: first token must be `{`; track depth with `StackDepth()`, > 32 ⇒ INVALID_JSON; duplicate names and invalid UTF-8 are rejected by the decoder's defaults ⇒ INVALID_JSON; trailing data after the object ⇒ INVALID_JSON; empty body ⇒ INVALID_JSON.
- **Done when:** T-COD-04 rejection cases pass (duplicate name, depth 33 rejected but 32 accepted, invalid UTF-8, array/number/string top level, trailing garbage).

### 7 · DI · Canonical text
- **Needs:** 3
- **Make:** `codec.Canonical(kind, raw)`: string ⇒ the decoded string; number ⇒ `ParseFloat` then `FormatFloat(f,'f',-1,64)`, `-0` ⇒ `0`, range error ⇒ *no canonical text*; `true`/`false`/`null` ⇒ literal; object/array ⇒ none.
- **Done when:** T-COD-03 table: `34.0`, `3.4e1` → `34`; `-0` → `0`; `1e21` → `1000000000000000000000`; `1e400` → none; booleans/null; object/array none.

### 8 · DI · JSON intake, part 2: compact and extract
- **Needs:** 6, 7
- **Make:** `codec.Intake(body) (Record, error)` = Validate → compact bytes (no whitespace, original field order and number text) → map of top-level member name → canonical text (only for members that have one). Record also keeps the compact bytes.
- **Done when:** T-COD-04 keep-cases pass: `{"b":1, "a":1.50}` compacts to `{"b":1,"a":1.50}`; nested values stay byte-identical; escaped strings in the map are decoded (`"A"` → `A`).

### 9 · DI · Primary key rules
- **Needs:** 8
- **Make:** `codec.PrimaryKey(rec, field) (string, error)`: missing ⇒ MISSING_KEY; string 1–255 bytes ⇒ itself; number that is whole with |n| ≤ 2^53 ⇒ canonical text; anything else (bool, null, object, array, fraction, out of range, empty or > 255 B string) ⇒ INVALID_KEY.
- **Done when:** T-COD-05, including that `42`, `42.0`, `4.2e1` and `"42"` all give key `42`, and `2^53+2` is rejected.

### 10 · DI · Record entry encoding
- **Needs:** 2 · **Spec:** [[Codec and util]] § Record entry
- **Make:** `EncodeEntry(key, payload)` = `keyHash u64 | keyLength u16 | key | payload` (little-endian); `DecodeEntry(b)` with bounds checks (length ≥ 10, `1 ≤ keyLength ≤ 255`, `10 + keyLength ≤ len`); `MaxEntry(pageSize) = pageSize − 26`.
- **Done when:** the §6.8 worked example gives a 62-byte entry with the right hash; truncated or lying inputs return errors, never panic.

### 11 · DI · Codec fuzz targets
- **Needs:** 8, 10
- **Make:** `FuzzValidateJSON` (never panics; accepted input re-validates to identical compact bytes), `FuzzCanonicalNumber` (canonical text parses back to the same float), `FuzzDecodeEntry` (no panic). Seed corpora under `testdata/fuzz`.
- **Done when:** T-COD-F1 seeds pass in `go test`; each target runs locally for 60 s with no failure.

---

## Phase 2 — Pages (`storage`)

### 12 · SD · File header codec
- **Needs:** 1 · **Spec:** [[Pager and file format]]
- **Make:** offset constants for page 0; `Header` struct; encode (zero-fills reserved bytes, writes header CRC) and decode + verify (magic `PSPDB000`, version 1, page size a power of two in 512..65536, CRC). Each failure has its own clear message.
- **Done when:** T-STO-02 (256, 511, 513, 131072 rejected; 512, 4096, 65536 accepted); golden header bytes vs `testdata/header.hex` (part of T-STO-03); editing byte 0, 8 or 35 is refused (part of T-STO-04).

### 13 · SD · Page header and checksum
- **Needs:** 12
- **Make:** page-header offset constants; `Page{ID, Buf}` with getters/setters for each header field; `NewPage(id, type, pageSize)` (`dataStart = pageSize`); `Seal()` (stores the checksum); `VerifyChecksum()`.
- **Done when:** golden page bytes vs `testdata/page.hex` (rest of T-STO-03); flipping any single byte of a sealed page fails verification.

### 14 · IQ · Page decode validation
- **Needs:** 18 (done Wed 16; until then `Get` runs on checksums alone) · **Spec:** [[Slotted pages and compaction]] § Decode validation
- **Make:** `Validate(page, expectedID, pageCount)` checking pageId, type, slot directory bounds, dataStart, tombstoneCount, overflowNext range, every slot's offset/length. Returns `ErrCorrupt` with what failed. Call it from the pager's `Get`, right after the checksum check.
- **Done when:** a table test breaks each rule once; a page with the wrong pageId on disk ⇒ `ErrCorrupt` through `Get` (rest of T-STO-04); `FuzzPageDecode` (T-STO-F1) on random buffers never panics.

### 15 · SD · Slotted page, part 1: insert and read
- **Needs:** 13
- **Make:** `Free()`, `Fits(n)` (`n + 5 ≤ free`), `Insert(entry)`, `Entry(i) (bytes, live)` returning a read-only subslice, `Iterate(fn)` skipping deleted slots.
- **Done when:** T-STO-05 (mixed sizes, `Σ lengths == pageSize − dataStart`, no padding); T-STO-06 (entry of exactly `free − 5` fits, one byte more doesn't); empty page edge cases; 64 KiB page with a max-size entry.

### 16 · SD · Slotted page, part 2: delete and compact
- **Needs:** 15
- **Make:** `Delete(i)` (flag bit 0, `tombstoneCount++`, bytes untouched); `NeedsCompaction()` (`tombstones*10 ≥ slots*7` and `slots > 0`); `LiveBytes()`; `Compact()` (rebuild into a new buffer, live entries in slot order, keep pageId/type/overflowNext, tombstones = 0).
- **Done when:** T-STO-07; T-STO-08 (compacts at 70 %, not at 69 %; live entries byte-identical; free space grows).

### 17 · SD · Pager, part 1: open and create
- **Needs:** 5, 12, 13 · **Spec:** [[Pager and file format]] § Pager operations
- **Make:** `storage.Open(path, pageSizeFlag)`: `OpenFile(O_RDWR|O_CREATE, 0644)` → `LockFile` → if size 0, initialise (page 0 + empty sealed catalog page 1, one `WriteAt`, `Sync`, fsync parent directory) → else read and verify page 0; non-empty invalid file refused with "corrupt or incompletely created"; a `-page-size` flag that disagrees with the file ⇒ refused. Close releases the lock.
- **Done when:** a new file has the right header and page 1; reopening an 8 KiB db without the flag works (part of T-STO-01); a second opener fails at once (T-STO-11).

### 18 · SD · Pager, part 2: Get, dirty table, Publish
- **Needs:** 13, 17
- **Make:** in-memory current header; dirty table `map[uint32]*Page`; `Get(id)`: `id ≥ pageCount` ⇒ error, dirty table, otherwise fresh buffer + `ReadAt` (short read ⇒ corrupt) + checksum (step 14 adds `Validate` here later); `Publish(pages, newHeader)`; read/miss counters as `atomic.Uint64`. No `Seek`/`Read`/`Write` anywhere.
- **Done when:** a page with a broken checksum on disk ⇒ `ErrCorrupt`; `Get` after `Publish` returns the new page without touching the file.

---

## Phase 3 — Engine core (`engine`)

### 19 · SD · DB, View, Update
- **Needs:** 18 · **Spec:** [[Concurrency and locking]]
- **Make:** `engine.Options`; `engine.Open(path, opts)` = storage open + header check only (no recovery yet); `DB.mu sync.RWMutex`; `View(ctx, fn)` (RLock, defer RUnlock); `Update(ctx, fn)` (Lock, new Tx, run fn, commit or drop, defer Unlock); `View` satisfies `PageSource`; `ready` and `poisoned` as `atomic.Bool`.
- **Done when:** a panic inside `fn` still releases the lock (a following `Update` doesn't hang).

### 20 · SD · Tx working set
- **Needs:** 19
- **Make:** Tx holds a header copy and a `map[uint32]*Page` working set. `Get` (working set → pager); `Writable(id)` (copy into the working set on first use); `Alloc(type)` (`id = hdr.pageCount`, `pageCount++`, new empty page, page 0 joins the working set); `pageCount` overflow ⇒ LIMIT_REACHED.
- **Done when:** changing a `Writable` page never changes the bytes `View` sees before commit; an `Update` that returns an error leaves header and dirty table unchanged.

### 21 · SD · Pre-format and in-memory commit
- **Needs:** 20 · **Spec:** [[Pager and file format]] § Allocation
- **Make:** `PreformatRun(n, type)`: refuse if this Tx already called `Alloc`; check `pageCount + n ≤ 2^32 − 1`; stream sealed empty pages with `WriteAt` in chunks of ≤ 1 MiB; `Sync`; `faultpoint.Hit("create.after-preformat")`; `hdr.pageCount += n`, page 0 joins the working set. In-memory commit: seal every working-set page (page 0 through the header encoder) → `Publish` → swap header. Leave a clearly marked spot between seal and publish where step 25 inserts the WAL.
- **Done when:** a 262,144-page pre-format at 512 B pages keeps heap growth below a few MiB (`runtime.ReadMemStats` before/after); `PreformatRun` after `Alloc` returns an error; committed pages are readable through `View`.

---

## Phase 4 — Write-ahead log (`wal`)

### 22 · SD · WAL formats
- **Needs:** 1 · **Spec:** [[WAL, checkpoints and recovery]]
- **Make:** log header (`PSPWAL00`, pageSize) and entry encode/decode (lsn, pageId, type, payloadLen, checksum, payload), with type 1 requiring `payloadLen == pageSize` and type 2 requiring 4.
- **Done when:** T-WAL-01 golden bytes; a one-byte change in header or payload fails the checksum.

### 23 · SD · WAL writer
- **Needs:** 22
- **Make:** `wal.Create` (header, `Sync`, fsync parent dir) and `wal.Open`; `Append(images, firstLSN)` writing images then the commit entry with `WriteAt` at the tracked end offset in chunks; on any write error ⇒ `Truncate(groupStart)` + `Sync` and return the error, and if that also fails return an error marked *fatal*; `Sync` (skipped when `NoSync`); `Reset` = `Truncate(headerSize)` + `Sync`; `Size()`. Fault points `wal.before-write`, `wal.after-write`, `wal.after-sync`. A test hook that makes the next `WriteAt` or `Sync` fail.
- **Done when:** after a forced mid-group write error the file length equals the length before the call; three appends produce contiguous LSNs.

### 24 · SD · WAL reader and replay
- **Needs:** 23
- **Make:** `Replay(apply func(id, image) error, lastCheckpoint) Result`: stop at short entry, bad checksum, unknown type, wrong payloadLen, or LSN ≠ previous + 1; buffer one group; on a commit whose count matches, apply it unless its LSN ≤ `lastCheckpoint` (count as skipped); otherwise discard. Return replayed/skipped/discarded counts and last LSN. Missing file or file shorter than its header ⇒ empty result.
- **Done when:** T-WAL-02, T-WAL-03 (truncate a 3-group log at every byte offset ⇒ always a prefix of whole groups), T-WAL-10, `FuzzWALReader` (T-WAL-F1).

---

## Phase 5 — Durability in the engine

### 25 · SD · Durable commit and poisoning
- **Needs:** 21, 24
- **Make:** commit = seal → `faultpoint "tx.before-wal"` → `Append` → `Sync` → publish → apply catalog delta → `faultpoint "tx.after-publish"`. A fatal append error, a `Sync` error, or a panic after `Sync` started ⇒ set `poisoned`, log it, return INTERNAL. Every `View`/`Update` checks `poisoned` first.
- **Done when:** T-WAL-11 (append error rolled back and the next write still works; `Sync` error ⇒ every following call fails INTERNAL).

### 26 · SD · Checkpoint
- **Needs:** 25
- **Make:** `checkpoint()` under the writer's lock: write dirty pages except page 0, sorted by id (`faultpoint "ckpt.mid-write"` after half) → `Sync` (`"ckpt.after-data-sync"`) → page 0 from the in-memory header with `lastCheckpoint` = last LSN → `Sync` → `Reset` (`"ckpt.after-truncate"`) → clear dirty table. Any error ⇒ poisoned. Called at the end of `Update` when `wal.Size() ≥ CheckpointBytes`.
- **Done when:** T-WAL-07 (dirty table never exceeds the threshold plus one request); after a checkpoint the file holds every page and the WAL holds only its header.

### 27 · SD · Clean close
- **Needs:** 26
- **Make:** `Close()`: Lock → checkpoint → `faultpoint "close.before-clean-flag"` → `cleanShutdown = 1` → write + `Sync` page 0 → delete WAL → fsync dir → release lock → close files. Calling it twice is harmless.
- **Done when:** T-WAL-05; T-STO-01 (after close there is exactly one file).

### 28 · SD · Open, part 1: two-phase open and clean start
- **Needs:** 27 · **Spec:** [[Recovery sequence]], ADR-13/14
- **Make:** split open into `engine.Open` (lock + verify page 0, returns a DB that is not ready) and `DB.Recover()`. Clean path in `Recover`: `cleanShutdown == 1` ⇒ delete leftover WAL → create new WAL (`faultpoint "open.before-wal-create"` before it) → `cleanShutdown = 0`, write + `Sync` → `nextLSN = lastCheckpoint + 1` → load catalog (a stub until step 33) → `ready = true`.
- **Done when:** open → write → close → open → read returns the data; a stale WAL beside a clean db is deleted.

### 29 · SD · Open, part 2: recovery
- **Needs:** 28
- **Make:** unclean path: `Replay` with `WriteAt` as apply (`faultpoint "recovery.mid-replay"` after the first applied group) → `Sync` → re-read and verify page 0 → write page 0 with `lastCheckpoint` = last LSN → `Sync` → `Reset` the WAL, or create it if missing → `cleanShutdown = 0`, `Sync` → `nextLSN` → `slog.Info("recovery", replayed, skipped, discarded, ms)`.
- **Done when:** T-WAL-04 (recover twice == once), T-WAL-08, T-WAL-09; a db whose pageCount grew only in the WAL reopens with the larger pageCount.

---

## Phase 6 — Catalog (`catalog`)

### 30 · DI · Catalog record codec
- **Needs:** 10, 15 · **Spec:** [[Catalog and collections]]
- **Make:** encode/decode for the 330-byte collection record and the 276-byte index record (zero-padded names; decode stops at the first zero; a name that doesn't fit is an error, never truncated).
- **Done when:** golden bytes for both; round trip of a 64-character name and a 255-byte primary field.

### 31 · DI · Name and parameter validation
- **Needs:** 3
- **Make:** collection name (1–64 chars of `[A-Za-z0-9_-]`, not `collections`/`health`/`stats`), primaryField (`[A-Za-z0-9_]{1,255}`, ADR-19, default `id`), bucketCount (1..16,777,216, default 64) ⇒ INVALID_NAME / 400 for bad numbers.
- **Done when:** T-CAT-03.

### 32 · DI · Catalog load
- **Needs:** 30; 18 for the real pager (tests can start on the 0.7 fake)
- **Make:** walk the catalog chain from `catalogRoot` (with a cycle guard), pair each collection record with its `isPrimary` index record by `collectionId`, build `byName` holding the catalog **page id** of each record. A collection without an index record, or a duplicate id or name ⇒ `ErrCorrupt`.
- **Done when:** loading a hand-built two-page catalog gives the expected map; a broken pairing is refused.

### 33 · DI · Create collection
- **Needs:** 31, 32; tests on the 0.7 fake first, then on the real `Tx` once 21 is merged
- **Make:** inside a Tx: validate → exists ⇒ ALREADY_EXISTS → 4,096 live ⇒ LIMIT_REACHED → lowest free `collectionId` → `PreformatRun(bucketCount, bucket)` → insert both records into the last catalog page that has room, or `Alloc` a new catalog page linked from the chain's last page → delta "created". Connect the catalog load to `Recover`.
- **Done when:** create → list shows it with the right `bucketBase`; a failed create (e.g. duplicate) changes nothing; creating 13 collections at 4 KiB uses a second catalog page.

### 34 · DI · Drop collection and counters
- **Needs:** 33
- **Make:** helper "find slot on page X by (recordType, collectionId)"; drop = tombstone both records → compact the page if the M3 rule says so → delta "dropped" (orphaned pages documented). Counter helper: overwrite `recordCount`/`entryBytes` in the record on a `Writable` catalog page.
- **Done when:** T-CAT-06 (drop 9 of 12 on one page, then counter updates hit the right records, also after reopen).

### 35 · DI · Catalog tests
- **Needs:** 34, 29
- **Make:** T-CAT-01 (create/list/drop survive close+reopen and an unclean stop), insert → close → reopen → `Get` returns identical bytes (moved here from step 40, because it needs the WAL), T-CAT-04 (4,096 at 512 B pages with bucketCount 1, the 4,097th ⇒ 507), T-CAT-07 (large bucketCount memory bound; ids reused lowest-first).
- **Done when:** all three pass.

---

## Phase 7 — Primary index (`index`)

### 36 · DI · Find and scans
- **Needs:** 10, 16, 0.7 (the real `Tx` of step 20 replaces the fake once merged) · **Spec:** [[Primary hash index]]
- **Make:** `Find(src, coll, key)` walking the chain (hash compare first, then key bytes) with a hop limit; `ScanBucket`, `ScanAll` in bucket → chain → slot order. Shared test helper: page-read tracer wrapping a `PageSource`.
- **Done when:** T-IDX-01 (the worked example lands in `bucketBase + 35`).

### 37 · DI · Insert
- **Needs:** 36
- **Make:** walk the whole chain: duplicate ⇒ DUPLICATE_KEY; remember the first page where the entry fits, or would fit after compaction; none ⇒ `Alloc` an overflow page and link it from the last page; compact first if needed; insert. Entry > `MaxEntry` ⇒ RECORD_TOO_LARGE. Return the entry size for `entryBytes`.
- **Done when:** T-IDX-02; T-IDX-04 (bucketCount 1, chain grows, all keys findable); T-STO-10 (`pageSize − 26` accepted, one more byte ⇒ 413).

### 38 · DI · Delete and replace
- **Needs:** 37
- **Make:** `Delete` (keep the predecessor while walking; tombstone; compact by rule; an overflow page left empty is unlinked through its predecessor); `Replace` (Find, absent ⇒ NO_RECORD; Delete; Insert; return the size difference).
- **Done when:** T-IDX-05; T-STO-09 (emptied overflow unlinked, bucket page never unlinked).

### 39 · DI · Engine CRUD, part 1
- **Needs:** 33, 37
- **Make:** engine methods `CreateCollection`, `ListCollections` (in `View`), `Insert` (takes the codec `Record`, gets the key, calls the index, updates counters in the same Tx).
- **Done when:** insert, then `Find` in a later `View` returns identical bytes; `recordCount` and `entryBytes` match reality. (No reopen yet: that needs the WAL.)

### 40 · DI · Engine CRUD, part 2
- **Needs:** 34, 38, 39 (not 35: the reopen check moved to step 35, so `PUT`/`DELETE` over HTTP don't wait for the WAL)
- **Make:** `DropCollection`, `Replace`, `Get(key)`; tests T-IDX-03 (same number of page reads for a lookup at 1k and 100k records, using the tracer) and T-CAT-02 (a query on A reads only A's pages).
- **Done when:** both tests pass.

---

## Phase 8 — Query (`query`)

### 41 · IQ · AST and printer
- **Needs:** 3 · **Spec:** [[Query language and planner]]
- **Make:** node types `Or`, `And`, `Eq{Field, Value}`; a printer producing valid query text (adds parentheses where needed); flatten nested same-type nodes.
- **Done when:** printing hand-built trees gives the expected strings.

### 42 · IQ · Parser
- **Needs:** 41
- **Make:** recursive descent per the grammar, tracking the byte position; errors via the QUERY_SYNTAX constructor with position; max length 8 KiB, max depth 64; `\` or `.` in a field ⇒ "not supported"; whitespace is not skipped: a space after a field is QUERY_SYNTAX, inside a value it is literal (ADR-18).
- **Done when:** T-QRY-01 (precedence, parentheses, empty value), T-QRY-02 (positions).

### 43 · IQ · Parser fuzzing
- **Needs:** 42
- **Make:** `FuzzParse`: never panics, error position within the input length, `parse(print(ast))` equals `ast`.
- **Done when:** T-QRY-F1 seeds pass; 60 s local run clean.

### 44 · IQ · Planner
- **Needs:** 42, 2
- **Make:** `Plan(ast, coll)` ⇒ full scan, or primary-index with a sorted, de-duplicated list of buckets (Eq; And containing a primary Eq; Or whose every branch has one). Hash the query value exactly as written; it is not canonicalised (ADR-17).
- **Done when:** T-QRY-03 table, one row per AST shape.

### 45 · IQ · Executor
- **Needs:** 44, 36 (develop and test on the 0.7 fake); 39 to add the engine method `Query`
- **Make:** under a `View`: visit the plan's buckets (or all buckets), decode live entries, `codec.Intake`-style extraction of only the needed top-level fields, evaluate the whole predicate, count `total`, keep `offset ≤ i < offset+limit` as subslices; check `ctx.Err()` every 64 pages. Engine method `Query`.
- **Done when:** T-QRY-04, T-QRY-05.

### 46 · IQ · Delete by query and plan equivalence
- **Needs:** 45
- **Make:** engine `DeleteWhere(coll, ast)` inside `Update`: plan → per page, collect matches, tombstone them on the `Writable` copy, then compact/unlink once → counters → one commit. Test T-QRY-06: random data and random queries, primary-index result list (order included) equals a forced full scan.
- **Done when:** T-QRY-06; a DELETE matching 500 records across many pages leaves exactly the others.

---

## Phase 9 — HTTP (`api`, `cmd/trafikd`)

### 47 · IQ · Router, errors, envelopes
- **Needs:** 3, 0.3 · **Spec:** [[HTTP API]]
- **Make:** `ServeMux` with all 12 patterns pointing at stub handlers; `writeError` (any non-`util.Error` ⇒ 500 INTERNAL); `writeJSON`; catch-all `/` ⇒ JSON 404; wrapper rewriting the mux's 405 to JSON while keeping `Allow`.
- **Done when:** unknown path ⇒ JSON 404; `PATCH /people` ⇒ JSON 405 with `Allow`.

### 48 · IQ · Middleware
- **Needs:** 47
- **Make:** recover (500 + stack in the log); ready/poison gate (503 RECOVERING except `/health`; 500 when poisoned); request log (status capture, per-request struct for `plan`/`matched`, one `slog` line); body limit 256 KiB ⇒ 413; media type via `mime.ParseMediaType` ⇒ 415; strict URL parameters (`query`, `limit`, `offset`, once each).
- **Done when:** T-API-03, T-API-05, T-API-07, T-API-10 against stub handlers.

### 49 · IQ · Collection handlers
- **Needs:** 47, 48, 39 for `POST`/`GET /collections` (Mon 14); 40 for `DELETE /collections/{name}` (Tue 15). The handlers plug into the middleware built in step 48.
- **Make:** `POST /collections`, `GET /collections`, `DELETE /collections/{name}`, `GET …/indexes` (primary only), `POST …/indexes` ⇒ 501, `DELETE …/indexes/{field}` ⇒ 400 if primary, else 501. Exact §7.3 envelopes.
- **Done when:** happy paths and every error code of these routes.

### 50 · IQ · Record handlers
- **Needs:** 49, 45 for `POST`/`GET` (Mon 14); 40 and 46 for `PUT`/`DELETE` (Tue 15).
- **Make:** `POST /{collection}` (intake before the lock ⇒ insert ⇒ 201 with `inserted`, `primaryKey`), `GET /{collection}` (parse + limit/offset before the lock ⇒ `Query` ⇒ read envelope with `plan`), `PUT` (replace), `DELETE` (missing query ⇒ MISSING_QUERY ⇒ `DeleteWhere`). Records written as stored bytes.
- **Done when:** T-API-04 and the record part of T-API-01.

### 51 · IQ · Health and stats
- **Needs:** 50
- **Make:** `/health` (no lock); `/stats` under `View`: pageSize, pageCount, checkpointPending, per collection records, pages and tombstones (walk the chains), loadFactor + warning above 0.8, readersActive, readersMax.
- **Done when:** rest of T-API-01; the load-factor warning appears for a deliberately overfilled collection.

### 52 · IQ · Full API test pass
- **Needs:** 51
- **Make:** T-API-02 (reach every §7.4 code over HTTP) and T-API-06 (64 simultaneous connections all answered) with `httptest` and a real engine in `t.TempDir()`.
- **Done when:** both pass under `-race`.

### 53 · IQ · `trafikd` main
- **Needs:** minimal version (Mon 14): 50 (`-db`, `-addr`, open, serve only). Full version (Thu 17): 52, 29.
- **Make:** flags (`-db` required, `-addr` 127.0.0.1:7070, `-page-size`, `-checkpoint-bytes`, `-cache-bytes`, `-demo-read-delay`, `-serialize-reads`); JSON `slog`; order: `engine.Open` (exit 1 with the message on failure) → `net.Listen` → serve → `db.Recover()` in a goroutine; startup warning about the bind address; `signal.NotifyContext` → `Shutdown(10s)` → cancel `BaseContext` → `db.Close()`.
- **Done when:** T-API-08, T-API-09; manual smoke test in WSL with `curl`: create, insert, query, kill -9, restart, data still there.

---

## Phase 10 — Crash safety proof

### 54 · SD · Crash harness
- **Needs:** 46, 29 · **Spec:** [[Crash test matrix]]
- **Make:** `TestCrashChild` (reads `TRAFIK_CRASH_AT`, `TRAFIK_DB`, `TRAFIK_VICTIM`; opens; writes a fixed baseline; runs the victim); parent `runCrash(point, victim)` (expects exit 137, reopens in-process); `checkInvariants` (all four post-case checks from the matrix).
- **Done when:** a dry run with no fault point set passes the invariant checker.

### 55 · SD · Crash matrix, part 1
- **Needs:** 54
- **Make:** table rows FP1–FP4 × victims {insert, multi-record delete, collection create} with the expected outcome per row (FP2 = all or nothing).
- **Done when:** all rows pass.

### 56 · SD · Crash matrix, part 2
- **Needs:** 55
- **Make:** FP5–FP11 rows (FP8 runs recovery as the child and crashes it).
- **Done when:** all rows pass, plus T-CAT-05 checks after each.

### 57 · SD · Corruption cases
- **Needs:** 54 for the torn-tail case (never cut); 56 for the rest
- **Make:** torn tail at every offset (end to end, through the engine), flipped checksum in group 2 of 3, torn data page after FP5, wrong WAL page size, bad magic/version/header CRC, WAL shorter than its header, stale entries after the tail, fsync failure ⇒ poisoned.
- **Done when:** every case gives the expected result; T-WAL-06 complete.

---

## Phase 11 — Concurrent readers (S1)

### 58 · DI · Reader instrumentation
- **Needs:** 19 · **Spec:** [[Concurrency and locking]]
- **Make:** in `View`: `readersActive.Add(1)`, CAS loop for `readersMax`, `defer readersActive.Add(-1)`; `onReadLocked` test hook; `SerializeReads` option (View takes Lock); `DemoReadDelay` option (sleep inside the read section). `readers_active` field in the request log.
- **Done when:** `/stats` shows both gauges; options are off by default.

### 59 · DI · Rendezvous proof
- **Needs:** 58, 45
- **Make:** T-CON-01 exactly as in [[Concurrent readers demo]] §1, 16 readers doing real full-scan queries, 5 s timeout; negative control with `SerializeReads` expected to time out (as a subtest that asserts the timeout).
- **Done when:** the positive test passes and the negative control times out as expected.

### 60 · DI · Visibility and fairness
- **Needs:** 59
- **Make:** T-CON-02 (batches of 100 via one `Update`; HTTP variant with delete by `batch=k`); T-CON-03 (16 readers looping, 50 writes finish within a bound).
- **Done when:** both pass under `-race`.

### 61 · DI · Stress test
- **Needs:** 60
- **Make:** T-CON-04: 16 readers + 1–4 writers doing random operations for 30 s (shorter with `-short`, which CI uses), then compare against a model kept by the writers.
- **Done when:** passes under `-race` with no data race reported.

### 62 · IQ · Demo client, part 1
- **Needs:** 53, 58
- **Make:** `cmd/readdemo`: seed `people` with N records unless present; 16 goroutines each time one HTTP full-scan read with monotonic start/end; print the ASCII timeline, max overlap, `/stats` readersMax, wall time vs sum of durations.
- **Done when:** against a local `trafikd -demo-read-delay=200ms` it reports 16 overlapping.

### 63 · IQ · Demo client, part 2
- **Needs:** 62
- **Make:** phase 2 (16 readers + 1 writer deleting 100 records; each reader prints `total`, always a multiple of 100); T-CON-06 as a test that runs the server in-process and asserts wall time < 4 × delay; write the timeline to `t.ArtifactDir()`.
- **Done when:** T-CON-06 passes; both phases print correctly.

---

## Phase 12 — Hardening and delivery

### 64 · IQ · Model-based test
- **Needs:** 57
- **Make:** T-MOD-01: fixed seed + one random seed, 10k ops (insert, replace, delete, query, close/reopen, child-process crash) on 512 B pages with 2 buckets, compared to a `map[string][]byte` after every step. Print the seed on failure.
- **Done when:** passes with both seeds.

### 65 · ALL · Fuzz runs
- **Needs:** 11, 14, 24, 43
- **Make:** run each fuzz target for 10 minutes in WSL; fix every finding and add the failing input to the corpus.
- **Done when:** all targets run 10 minutes clean.

### 66 · DI · Benchmarks
- **Needs:** 53
- **Make:** T-PRF-01 (100k × ~1 KB records: durable inserts/s, PK lookup p50/p99, full-scan MB/s, writes/s) and T-PRF-02 (clean open < 50 ms), run on a Linux path without `-race`. Write the numbers and machine details into the README.
- **Done when:** the README table is filled in.

### 67 · IQ · README
- **Needs:** 53
- **Make:** build/run in WSL, flags, endpoints with examples (including `%26` in queries), limits table, what is simplified (from [[Scope and deltas]]), bind warning, 501 index endpoints, memory bound (checkpoint threshold + largest request), latency of huge `bucketCount` creates, how to run tests, crash tests and the demo.
- **Done when:** a member who didn't write it follows it from a clean clone and everything works.

### 68 · SD · Optional clean-page LRU, part 1 (cut-line item 1)
- **Needs:** 18 · **Spec:** [[Page cache]]
- **Make:** LRU (`container/list` + map, own `sync.Mutex` only around map/list operations, byte budget from `-cache-bytes`); `Get` miss path inserts; `Publish` removes the id.
- **Done when:** T-CON-05; LRU order unit test.

### 69 · SD · Optional clean-page LRU, part 2
- **Needs:** 68
- **Make:** checkpoint moves flushed pages into the LRU; `cacheHitRate` in `/stats`; rerun the benchmarks.
- **Done when:** all earlier tests still pass; hit rate shows in `/stats`.

### 70 · ALL · Final verification and demo rehearsal
- **Needs:** all of the above that were not cut
- **Make:** walk [[Requirements traceability]] row by row and confirm each listed test is green; run the full CI command list in WSL; rehearse the demo with the checklist in [[Concurrent readers demo]] (no `-race` build, seeded db on a Linux path, negative control ready).
- **Done when:** every in-scope row is green and the demo runs twice in a row without surprises.

---

## If time runs short
Cut in this order: steps 68–69 (LRU) → the long fuzz runs in 65 (keep the seeds) → 64 (model test) → 61 (stress) → 56 (FP5–FP11) → all of 57 except the torn-tail case.
**Never cut:** 25–29 (WAL + recovery), 54–55 + the torn-tail case of 57 (that is exactly what the scope PDF promised for M9: kill before/after commit + torn log tail), 59 (S1 rendezvous proof), 63 (S1 demo).
Day-by-day sequencing of these steps (walking skeleton first), and the dates by which to start cutting: [[Way of working]]. What to ask the AI and how commits look for each step: [[Prompt guide]].
