---
tags: [component]
packages: [internal/index]
requirements: [M4, M2, M3, NFR-5.1]
---
# Primary hash index

The primary index *is* the record storage: bucket pages hold the records (§6.8).

## Addressing
`h = FNV1a64(canonicalKey)`, `b = h % bucketCount`, first page = `bucketBase + b`, then follow `overflowNext` until 0.
Each record entry starts with `keyHash`, so non-matching entries are skipped by comparing 8 bytes before comparing key bytes.

## Operations (all take a `PageSource` so the same code works in a read `View` and a write `Tx`)
| Op | Algorithm | Pages read |
|---|---|---|
| `Find(key)` | walk chain; for each live slot with equal `keyHash` and equal key bytes ⇒ return | 1 + chain length |
| `Insert(key, payload)` | walk **whole** chain: (a) duplicate ⇒ `409 DUPLICATE KEY`; (b) remember first page where `n+5 ≤ free` (or where compaction would make room). If none ⇒ `Alloc(overflow)`, link from last page. Insert into chosen page (copy-on-write). | 1 + chain |
| `Delete(key)` | Find (keeping the predecessor page id) ⇒ tombstone in a working copy ⇒ compact if ≥ 70% ⇒ unlink if empty overflow (predecessor becomes writable too) | 1 + chain |
| `Replace(key, payload)` | Find (absent ⇒ `404 NO RECORD`) ⇒ Delete ⇒ Insert | 1 + chain |
| `ScanBucket(b, fn)` | iterate live entries across the chain | chain |
| `ScanAll(fn)` | `for b in 0..bucketCount-1: ScanBucket(b)` — the `full-scan` plan | all pages of the collection |

Since bucket count is fixed (scope M4), a heavily loaded collection gets long chains. That's expected and visible in `/stats` load factor. Tell users to pass a larger `bucketCount` at create.

## Constant-page lookup proof (M4 acceptance)
T-IDX-03: insert 1k then 100k records into collections with bucket counts sized so chains stay ≈ 1 page; count `pager.Get` calls for `Find`: must be equal (= 1 + chain length) at both sizes.

## `PageSource` interface (shape)
`Get(id) (*Page, error)` for reads; `Tx` additionally offers `Writable(id) (*Page, error)` (copy into working set on first write) and `Alloc(type)`. The index never knows whether it's in a read or write context, and **reads never get a writable page**, which enforces invariant 1 at compile time.

Tests: T-IDX-01..05, golden worked example from §6.8 (`id "42"` lands in `bucketBase+35` with 64 buckets, entry length 62).
