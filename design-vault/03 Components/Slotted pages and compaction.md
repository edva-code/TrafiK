---
tags: [component]
packages: [internal/storage]
requirements: [M2, M3]
---
# Slotted pages and compaction

## Layout recap (§6.7)
```
0        21             21+5·slotCount        dataStart              pageSize
| header | slot0 slot1 … | ……… free space ……… | entryK … entry1 entry0 |
```
- Slot = `offset u16 | length u16 | flags u8` (bit 0 = deleted).
- Free = `dataStart − (21 + 5·slotCount)`. An entry of `n` bytes fits iff `n + 5 ≤ free`.
- Entries are packed back-to-back from the end ⇒ no padding (M2). Lookup by slot number is `21 + 5·i` ⇒ O(1).
- Slot numbers are page-local and may change on compaction; nothing outside the page stores them.

> [!check] Spec check (step 0.2, 8 Dec)
> Checked against §6.7: the slot (5 B: `offset u16`, `length u16`, `flags u8` with bit 0 = deleted), the free-space formula, the fit test `n + 5 ≤ free`, the 70 % compaction trigger and the record entry (`keyHash u64` at 0, `keyLength u16` at 8, key at 10, then payload) all match. The spec's `keyLength` is u16, while the vault caps keys at 255 B; that cap comes from the §6.5 key rule (1–255 B string), so it is not a conflict.

## Operations (all on a working-set copy, never on a published page)
| Op | Steps | Cost |
|---|---|---|
| `Insert(entry)` | check fit → `dataStart -= n` → copy bytes → append slot `{dataStart, n, 0}` → `slotCount++` | O(n) bytes |
| `Get(i)` | read slot i → if deleted return "absent" → `Buf[off:off+len]` (a subslice, read-only) | O(1) |
| `Delete(i)` | set flag bit 0, `tombstoneCount++` (bytes stay) | O(1), M3 "delete returns without rewriting the page" |
| `NeedsCompaction()` | `tombstoneCount*10 ≥ slotCount*7` (integer math, no floats) and `slotCount > 0` | — |
| `Compact()` | new zeroed buffer, re-insert live entries in slot order, reset `tombstoneCount=0`, keep header fields `pageId/pageType/overflowNext` | O(page) |
| `Iterate(fn)` | walk slots 0..slotCount-1, skip deleted | O(slots) |

### When compaction runs
1. After a delete makes `NeedsCompaction()` true (M3 rule) — in the same Tx.
2. **Also** before giving up on an insert: if the page doesn't fit `n` but has tombstones, compact and retry. Cheap win, keeps files small.

### Overflow pages emptied by compaction
If a compacted page is an **overflow** page with zero live entries, unlink it: predecessor's `overflowNext = this.overflowNext`. The page becomes an orphan (no free list in scope; documented). A **bucket** page is never unlinked (§6.7).

## Deleting several entries of one page (DELETE with a query)
Never compact while iterating a page. Per page: evaluate every live slot first, tombstone all matches on the working copy, **then** check `NeedsCompaction()` once. When walking a chain and an overflow page may be unlinked, read its `overflowNext` before unlinking and keep the predecessor's id.

## Decode validation (every page read from disk, and in `FuzzPageDecode`)
CRC proves the bytes are what was written; these checks prove they make sense, so a bug or a crafted file can't cause an out-of-range slice:
- `pageType` ∈ {1, 2, 4} for pages we read (3, 5 known but unused ⇒ error if met where data is expected)
- `21 + 5·slotCount ≤ dataStart ≤ pageSize`; `tombstoneCount ≤ slotCount`
- `overflowNext == 0` or `0 < overflowNext < pageCount` and ≠ own id
- every slot: `dataStart ≤ offset`, `offset + length ≤ pageSize`, `length ≥ 1`
- record entry: `length ≥ 10`, `10 + keyLength ≤ length`, `1 ≤ keyLength ≤ 255`
- chain walks stop with a corruption error after `pageCount` hops (cycle guard)

## Updates (PUT)
Same key ⇒ same bucket chain. Implementation: find the old entry, `Delete` it, then `Insert` the new entry with the normal "first page in chain with room" rule. All inside one Tx, so a crash leaves either old or new, never both (T-IDX-05, T-MOD-01).

## Edge cases to test
- Empty page: `dataStart == pageSize`, `slotCount == 0`, compaction is a no-op.
- Entry exactly filling the page (`n + 5 == free`).
- 512-byte page with max-size record (`512 − 26 = 486` bytes entry).
- 64 KiB page: offsets up to 65535 still fit `u16` (entry is always smaller than the page).
- Compaction preserves every live record's bytes exactly (compare by key + payload).

Tests: T-STO-05..T-STO-10, fuzz `FuzzPageDecode` (random bytes must give an error, never a panic or out-of-range slice).
