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

## Updates (PUT)
Same key ⇒ same bucket chain. Implementation: find the old entry, `Delete` it, then `Insert` the new entry with the normal "first page in chain with room" rule. All inside one Tx, so a crash leaves either old or new, never both (T-IDX-05, T-MOD-01).

## Edge cases to test
- Empty page: `dataStart == pageSize`, `slotCount == 0`, compaction is a no-op.
- Entry exactly filling the page (`n + 5 == free`).
- 512-byte page with max-size record (`512 − 26 = 486` bytes entry).
- 64 KiB page: offsets up to 65535 still fit `u16` (entry is always smaller than the page).
- Compaction preserves every live record's bytes exactly (compare by key + payload).

Tests: T-STO-05..T-STO-10, fuzz `FuzzPageDecode` (random bytes must give an error, never a panic or out-of-range slice).
