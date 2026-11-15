---
tags: [component]
packages: [internal/wal, internal/storage, internal/engine]
requirements: [M8, M9, NFR-5.2, NFR-5.5]
---
# WAL, checkpoints and recovery

## Log file (`X.db.wal`)
- Header: `magic "PSPWAL00" | pageSize u32`. Mismatch ⇒ refuse open.
- Entry: `lsn u64 | pageId u32 | entryType u8 | payloadLen u32 | checksum u32 | payload`.
  - type 1 page image: `pageId` = page, payload = full page (`pageSize` bytes).
  - type 2 commit: `pageId = 0`, payload = `u32` count of images in this group.
  - checksum = CRC-32 of bytes 0–16 + payload.
- LSNs strictly increase, continuing from header `lastCheckpoint`.

## Commit group (one per write request)
1. Tx has working set `{pageId → *Page}` (always includes the catalog page with updated `recordCount`/`entryBytes`, plus page 0 if `pageCount` changed).
2. **Seal** every page: compute and store its page CRC (page 0: header CRC).
3. Encode all images + commit entry into **one buffer**, one `Write` call (`faultpoint "wal.before-write"` / `"wal.after-write"`).
4. `f.Sync()` (`faultpoint "wal.after-sync"`). Only now is the write durable.
5. Return to Tx ⇒ Publish ⇒ respond.

Single-writer means no group-commit batching is needed. Throughput target 1,000 writes/s depends on the device's fsync latency; we report it, we don't promise it.

## Checkpoint
Trigger: after a commit when WAL size ≥ `-checkpoint-bytes` (default 16 MiB), and on clean close. Runs under the exclusive lock (ADR-04).
1. `WriteAt` all dirty pages to `X.db` (sorted by id) — `faultpoint "ckpt.mid-write"` after half.
2. `X.db.Sync()` — `faultpoint "ckpt.after-data-sync"`.
3. Write header with `lastCheckpoint = last LSN`, sync.
4. `wal.Reset()`: truncate to header, sync — `faultpoint "ckpt.after-truncate"`.
5. Clear dirty table.

Order matters: the log is emptied **only after** the data is on the device, so a crash anywhere in 1–4 is repaired by replaying the still-present log. A torn page in `X.db` is overwritten by its logged image.

## Startup / recovery
See [[Recovery sequence]].
1. `flock`; read & verify header (magic, version, CRC). Fail ⇒ refuse with clear message.
2. `cleanShutdown == 1` ⇒ delete any leftover WAL (it is redundant), go to 6.
3. Else open WAL, verify its header. Read entries sequentially:
   - stop at the first entry that is short or fails its checksum (torn tail);
   - buffer images of the current group; on a commit entry whose count matches, **apply** the group (WriteAt each image), else discard.
   - Count `replayed` and `discarded` groups.
4. Sync `X.db`, reset WAL. (Same as a checkpoint.) Crash here ⇒ re-run is fine: images are whole pages ⇒ replay is idempotent.
5. Log `slog.Info("recovery", "replayed", n, "discarded", m, "ms", t)` (NFR 5.5).
6. Set `cleanShutdown = 0`, write + sync header. Load catalog. State ⇒ Ready.

While 1–6 run the API answers `503 RECOVERING` (atomic `ready` flag).

## Why the tests can trust this
- Every acknowledged write had its commit entry fsynced ⇒ replayed.
- A write killed before its WAL bytes reached the OS has no commit entry ⇒ discarded.
- Partial groups are impossible to apply (count check).
- Atomicity of multi-record DELETE: one Tx = one group.

## Configuration
| Flag | Default | Meaning |
|---|---|---|
| `-checkpoint-bytes` | 16 MiB | WAL size that triggers a checkpoint |
| `-no-sync` | false | **test-only** speed switch for unit tests that don't test durability; never in demo/bench |

Tests: T-WAL-01..08, fuzz `FuzzWALReader`, the full [[Crash test matrix]].
