---
tags: [component]
packages: [internal/query]
requirements: [M6, M3, NFR-5.1, NFR-5.2, S1]
---
# Query language and planner

## Grammar we implement (§7.1 minus escapes and dotted fields, per scope)
```
query      = orExpr
orExpr     = andExpr ( "|" andExpr )*
andExpr    = term ( "&" term )*
term       = "(" orExpr ")" | comparison
comparison = field "=" value
field      = 1*( ALPHA / DIGIT / "_" )          ; ≤ 255 bytes
value      = *( any char except & | ( ) = \ )   ; may be empty
```
`&` binds tighter than `|`. A `\` or a `.` in a field ⇒ `400 QUERY_SYNTAX` with a message saying "not supported" (so it's a clear diagnostic rather than a silent mismatch).

## Parser
Hand-written **recursive descent**, one function per rule, over the URL-decoded string (`r.URL.Query().Get("query")` already decodes).

> [!warning] Raw `&` in the URL
> `GET /people?query=a=1&b=2` is split by the URL parser into `query=a=1` and `b=2`, giving **silently wrong results**. Clients must send `%26` (and `%7C` for `|` is safest). The API therefore rejects any URL parameter other than `query`, `limit`, `offset`, and repeated ones, with `400 QUERY_SYNTAX` and the hint "encode & as %26" (T-API-10). Track a byte position; every error is `ErrQuerySyntax(pos, "expected '=' after field")` etc. ⇒ `{"code":"QUERY_SYNTAX","message":"… at position 18"}`.
Limits (to satisfy "no input may crash"): max length 8 KiB, max nesting depth 64, iterative where cheap.

AST: `Or{Children}`, `And{Children}`, `Eq{Field, Value}`. Flatten nested same-type nodes after parsing.

## Planner (two plans in our scope)
| Shape | Plan | `plan` string |
|---|---|---|
| no query | full scan | `full-scan` |
| `Eq{primaryField, v}` | one bucket chain | `primary-index` |
| `And{…, Eq{primaryField, v}, …}` | that bucket chain, other clauses filtered in memory | `primary-index` |
| `Or{…}` where **every** branch has a primary-field equality | the set of their buckets, visited **once each in ascending bucket order**, full predicate evaluated per record | `primary-index` |
| anything else | all buckets of the collection | `full-scan` |

An `And` with two *different* primary values can short-circuit to "no results" (nice extra, not required).

**Why buckets, not keys, for `Or`:** visiting each distinct bucket once and filtering with the whole predicate needs no dedupe, and returns records in the **same order a full scan would** (bucket, then chain, then slot). So `offset`/`limit` paging gives the same pages whichever plan is chosen. Test T-QRY-06.

**Index/scan equivalence rule:** the primary-index plan must return exactly what a full scan would. It holds because the bucket is chosen by hashing the query value's text, and the filter compares that same text with the record's canonical key text. Query values are not canonicalised (ADR-17), so `id=42.0` hashes `42.0` and finds nothing under both plans, which is exactly what equivalence requires.

## Executor
Input: plan + predicate + `limit` (default 100, 1..10,000 else 400) + `offset` (default 0, ≥ 0).
1. Iterate candidates from the plan.
2. For each live record: decode only the top-level fields needed by the predicate, compute canonical text, evaluate the full predicate (index narrows, doesn't prove).
3. `total++` for every match; keep it only if `offset ≤ total-1 < offset+limit`.
4. RUnlock, then write the response. The kept records can be subslices of page buffers: published pages are immutable (invariant 1), so they stay valid after unlock and nothing is copied. (If you ever add buffer reuse for pages, copy here instead.)

Order is bucket order then slot order ⇒ stable for an unchanged collection (spec §7.2).

## DELETE with query
Runs the same planner **inside the write Tx** (so the set of matches can't change between "find" and "delete"). Missing query ⇒ `400 MISSING_QUERY`. All matches deleted in one commit group ⇒ atomic (NFR 5.2). Page-by-page rule: mark all matches on a page, then compact once (see [[Slotted pages and compaction]]). A DELETE matching most of a big collection puts every touched page in the working set, so memory is bounded by **checkpoint threshold + largest single request** (documented in README).

## S1 relevance
Parsing and planning need no lock. Execution runs under RLock and only calls `PageSource.Get`. No package-level mutable state in `query` (no shared buffers, no caches) ⇒ safe to run 10+ at once.

Tests: T-QRY-01..05, fuzz `FuzzParse` (never panics, error positions within input length, `parse(print(ast)) == ast`).
