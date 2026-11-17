---
tags: [component]
packages: [internal/catalog]
requirements: [M7, M4, NFR-5.4, NFR-5.1]
---
# Catalog and collections

## On disk (§6.7, §6.10)
Catalog pages (type 1) chained from `catalogRoot` via `overflowNext`. Each slot holds one fixed-size record:
- **Collection** (330 B): `recordType=1 | collectionId u16 | name char[64] | primaryField char[255] | recordCount u64`
- **Index** (276 B): `recordType=2 | collectionId u16 | indexId u8 | field char[255] | bucketBase u32 | bucketCount u32 | entryBytes u64 | isPrimary u8`

Every collection has exactly one index record with `isPrimary=1, indexId=0`. Names are zero-padded, never truncated: too long ⇒ `400 INVALID_NAME`.

> [!check] Spec check (step 0.2, 8 Dec)
> Checked against §6.7 and §6.10. Collection record offsets are 0 `recordType`, 1 `collectionId`, 3 `name`, 67 `primaryField`, 322 `recordCount` = 330 B. Index record offsets are 0, 1, 3 `indexId`, 4 `field`, 259 `bucketBase`, 263 `bucketCount`, 267 `entryBytes`, 275 `isPrimary` = 276 B. Both match. Zero padding with no terminator, `INVALID_NAME`, and counters updated in the same commit group also match.
> **Interpretation:** §6.10 says catalog pages are "chained from `catalogRoot`" but doesn't name the link field, and §6.7 describes `overflowNext` only for bucket, overflow and free-list pages. We use `overflowNext` for the catalog chain because it is the only next-page field.

## In memory
`Catalog { byName map[string]*Collection }`, `Collection { ID, Name, PrimaryField, RecordCount, BucketBase, BucketCount, EntryBytes, loc: {collPage, idxPage} }`.

> [!warning] Store the catalog **page**, never the slot
> Slot numbers change when a catalog page is compacted (after drops, M3 rule), so a cached slot would make the next counter update overwrite another collection's record. Keep only the page id, and find the slot by scanning that page for `(recordType, collectionId)`. A catalog page holds at most 12 records at 4 KiB (1 at 512 B), so the scan is trivial. Records never move between pages, because compaction is in-page. Catalog pages are never unlinked.

**Collection ids.** `collectionId` is u16 and not persisted as a counter. On create, pick the **lowest id not used by a live collection** (≤ 4,096 live ⇒ always found). A "max + 1" counter would overflow after enough create/drop cycles.
Loaded once at open by walking the chain. Readers use it under RLock; only writers (Lock) change it.

### Changing the catalog safely
A Tx never edits the live `Collection` structs directly. It records a **delta** (`created`, `dropped`, `counters[id] += …`) and rewrites the affected catalog slot bytes in its working-set copy of the catalog page. On successful commit the engine applies the delta to the in-memory catalog. On error the delta is dropped ⇒ "failed request changes nothing". Fixed-size records mean counters are updated by overwriting in place in the copy (no slot moves).

## Operations
| Op | Steps | Errors |
|---|---|---|
| Create | validate name (1–64 chars `[A-Za-z0-9_-]`, not `collections`/`health`/`stats`), primaryField (1–255 B, default `id`; **must match the query field grammar `[A-Za-z0-9_]+`**, otherwise the key could never be queried and `primary-index` never used — confirm against spec, Q3), bucketCount (1..16,777,216, default 64); check not exists; check < 4,096 collections; `PreformatRun(bucketCount)` bucket pages (type 2, empty, written straight to the file, see [[Pager and file format]] § Allocation); add 2 catalog records (new catalog page via `Alloc` if full) | 400 INVALID_NAME, 409 ALREADY_EXISTS, 507 LIMIT_REACHED |
| List | iterate map | — |
| Drop | tombstone both catalog slots (compact catalog page per M3 rule); remove from map on commit. Bucket/overflow pages orphaned (scope M7) | 404 NO_COLLECTION |
| Lookup | map read | 404 NO_COLLECTION |

Note `bucketCount=16,777,216` at 4 KiB = 64 GiB of empty pages on create. Allowed by spec. This is exactly why bucket pages are pre-formatted on disk and not logged (ADR-11): logging them would need 64 GiB of WAL and memory. Reject with 507 if `pageCount + bucketCount` would exceed the u32 page limit. Create holds the exclusive lock for the whole pre-format (seconds to minutes for huge counts); documented.

## Isolation between collections (M7)
Pages of collection A are reachable only from A's bucket range and A's chains. Planner only walks A's pages. **Test T-CAT-02** wraps the pager with a page-read tracer and asserts every page read for a query on A is in A's set.

## Counters
`recordCount` (+1 insert, −k delete) and `entryBytes` (+/− entry size) updated in the same commit group as the data change (§6.10). Load factor = `entryBytes / (bucketCount × (pageSize − 21))`; `/stats` warns above 0.8 (no rebuild, scope M4).
