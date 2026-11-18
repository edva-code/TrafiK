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
- LSNs are **contiguous** (`lsn = previous + 1`), one per entry, continuing from header `lastCheckpoint`. After open, `nextLSN = max(lastCheckpoint, last LSN replayed) + 1`.
- The log is written with `WriteAt` at a tracked end offset (not `O_APPEND`), so a failed append can be rolled back by `Truncate(offset)`.
- `Reset()` = `Truncate(headerSize)` + `Sync()`. It must truncate, not just rewind: stale entries past the new tail must not exist.
- Creating the WAL: write header, `Sync()`, fsync the parent directory.

> [!check] Spec check (step 0.2, 8 Dec)
> Checked against §6.7 and §6.9. Log header offsets are 0 magic and 8 `pageSize` (12 B). Entry offsets are 0 `lsn`, 8 `pageId`, 12 `entryType`, 13 `payloadLen`, 17 `checksum`, 21 payload. The checksum covers bytes 0–16 plus the payload. These all match. The §6.9 rules also match: images first, then a commit entry carrying the image count, flush, then answer; recovery stops at the first short or bad entry; LSNs continue from `lastCheckpoint`. The vault deviates in two places. It is stricter: LSNs are contiguous, where the spec only requires them to be always increasing. It is also no-steal: the spec additionally allows writing a dirty page when it is evicted from the cache ([[Scope and deltas]], M9).

## Commit group (one per write request)
1. Tx has working set `{pageId → *Page}` (always includes the catalog page with updated `recordCount`/`entryBytes`, plus page 0 if `pageCount` changed).
2. **Seal** every page: compute and store its page CRC (page 0: header CRC).
3. Write the images, then the commit entry, at the tracked end offset. Writing in chunks is fine (e.g. ≤ 1 MiB per `WriteAt`): atomicity comes from the commit entry being last plus its count check, not from a single syscall, and chunking avoids doubling memory for big DELETEs (`faultpoint "wal.before-write"` before the first byte / `"wal.after-write"` after the commit entry).
   - **Any write error** ⇒ `Truncate(groupStartOffset)` + `Sync()` and return the error (the request fails, nothing acked). If the truncate or its sync fails ⇒ log and exit (invariant 6). Without this, a torn group followed by later good groups would hide them from recovery, because replay stops at the first bad entry.
4. `f.Sync()` (`faultpoint "wal.after-sync"`). Only now is the write durable. **`Sync` error ⇒ log and exit**, never retried.
5. Return to Tx ⇒ Publish ⇒ respond.

Single-writer means no group-commit batching is needed. Throughput target 1,000 writes/s depends on the device's fsync latency; we report it, we don't promise it.

## Checkpoint
Trigger: after a commit when WAL size ≥ `-checkpoint-bytes` (default 16 MiB), and on clean close. Runs under the exclusive lock (ADR-04).
1. `WriteAt` all dirty pages except page 0 to `X.db` (sorted by id) — `faultpoint "ckpt.mid-write"` after half.
2. `X.db.Sync()` — `faultpoint "ckpt.after-data-sync"`.
3. Write page 0 from the in-memory header (current `pageCount`, `lastCheckpoint = last LSN`, `cleanShutdown = 0`), sync.
4. `wal.Reset()`: truncate to header, sync — `faultpoint "ckpt.after-truncate"`.
5. Clear dirty table.

Any error in 1–4 ⇒ log and exit; never continue to the next step.

Order matters: the log is emptied **only after** the data is on the device, so a crash anywhere in 1–4 is repaired by replaying the still-present log. A torn page in `X.db` is overwritten by its logged image.

## Startup / recovery
See [[Recovery sequence]].
1. `flock`; read & verify header (magic, version, CRC). Fail ⇒ refuse with clear message.
2. `cleanShutdown == 1` ⇒ delete any leftover WAL (it is redundant), go to 6.
3. Else open the WAL:
   - **missing, or shorter than its header** ⇒ empty log (a crash can happen between setting `cleanShutdown = 0` and creating the WAL, or mid-way through writing its header). Not an error.
   - full header with wrong magic or page size ⇒ refuse.
   - Read entries sequentially; stop at the first entry that is short, fails its checksum, has an unknown type, a `payloadLen` that doesn't match its type, or an LSN ≠ previous + 1 (torn tail / stale bytes).
   - Buffer images of the current group; on a commit entry whose count matches, **apply** the group (WriteAt each image), else discard. Groups whose commit LSN ≤ header `lastCheckpoint` are already in the file (crash between checkpoint steps 3 and 4) and are skipped; replaying them would also be harmless.
   - Count `replayed`, `skipped` and `discarded` groups.
4. Sync `X.db`. **Re-read and re-verify page 0**, because replay may have written a page 0 image with a larger `pageCount`. Write page 0 with `lastCheckpoint = last replayed LSN`, sync, then reset the WAL. Crash here ⇒ re-run is fine: images are whole pages ⇒ replay is idempotent.
5. Log `slog.Info("recovery", "replayed", n, "skipped", s, "discarded", m, "ms", t)` (NFR 5.5).
6. **Create the WAL first** (header, sync, dir sync) if it doesn't exist, **then** set `cleanShutdown = 0`, write + sync header. Load catalog. State ⇒ Ready.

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

Tests: T-WAL-01..11, fuzz `FuzzWALReader`, the full [[Crash test matrix]].
