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
`&` binds tighter than `|`. A `\` or a `.` in a field ⇒ `400 QUERY SYNTAX` with a message saying "not supported" (so it's a clear diagnostic rather than a silent mismatch).

## Parser
Hand-written **recursive descent**, one function per rule, over the URL-decoded string (`r.URL.Query().Get("query")` already decodes). Track a byte position; every error is `ErrQuerySyntax(pos, "expected '=' after field")` etc. ⇒ `{"code":"QUERY SYNTAX","message":"… at position 18"}`.
Limits (to satisfy "no input may crash"): max length 8 KiB, max nesting depth 64, iterative where cheap.

AST: `Or{Children}`, `And{Children}`, `Eq{Field, Value}`. Flatten nested same-type nodes after parsing.

## Planner (two plans in our scope)
| Shape | Plan | `plan` string |
|---|---|---|
| no query | full scan | `full-scan` |
| `Eq{primaryField, v}` | one bucket chain | `primary-index` |
| `And{…, Eq{primaryField, v}, …}` | that bucket chain, other clauses filtered in memory | `primary-index` |
| `Or{…}` where **every** branch has a primary-field equality | union of bucket lookups, dedupe by key | `primary-index` |
| anything else | all buckets of the collection | `full-scan` |

An `And` with two *different* primary values can short-circuit to "no results" (nice extra, not required).

## Executor
Input: plan + predicate + `limit` (default 100, 1..10,000 else 400) + `offset` (default 0, ≥ 0).
1. Iterate candidates from the plan.
2. For each live record: decode only the top-level fields needed by the predicate, compute canonical text, evaluate the full predicate (index narrows, doesn't prove).
3. `total++` for every match; keep it only if `offset ≤ total-1 < offset+limit`.
4. RUnlock, then write the response. The kept records can be subslices of page buffers: published pages are immutable (invariant 1), so they stay valid after unlock and nothing is copied. (If you ever add buffer reuse for pages, copy here instead.)

Order is bucket order then slot order ⇒ stable for an unchanged collection (spec §7.2).

## DELETE with query
Runs the same planner **inside the write Tx** (so the set of matches can't change between "find" and "delete"). Missing query ⇒ `400 MISSING QUERY`. All matches deleted in one commit group ⇒ atomic (NFR 5.2).

## S1 relevance
Parsing and planning need no lock. Execution runs under RLock and only calls `PageSource.Get`. No package-level mutable state in `query` (no shared buffers, no caches) ⇒ safe to run 10+ at once.

Tests: T-QRY-01..05, fuzz `FuzzParse` (never panics, error positions within input length, `parse(print(ast)) == ast`).
