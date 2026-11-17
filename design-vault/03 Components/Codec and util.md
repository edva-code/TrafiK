---
tags: [component]
packages: [internal/codec, internal/util]
requirements: [M1, M2, M4, M6, NFR-5.5]
---
# Codec and util

The bottom of the stack. Pure functions, no I/O (except `flock`), easiest to test first, so start here.

## util
| Piece | Design | Tests |
|---|---|---|
| CRC-32 | `crc32.ChecksumIEEE`. Page checksum = CRC of the whole page **with bytes 17–20 zeroed** (§6.7). Header checksum = CRC of bytes 0–34. WAL entry = CRC of bytes 0–16 + payload. Write one helper per case so the "which bytes" rule lives in one place. | T-COD-02 |
| FNV-1a 64 | `fnv.New64a()` over the canonical text bytes. Bucket = `hash % bucketCount`, page = `bucketBase + bucket`. | T-COD-01 (golden: `"42"` → `0x07EE7E07B4B19223` → bucket 35 of 64; `"Doe"` → `0xE0B75919922BCEE3`) |
| Errors | `type Error struct { Status int; Code, Msg string }` plus constructors per §7.4 row (`ErrDuplicateKey(key)`, `ErrQuerySyntax(pos, msg)`, …). Lower layers return these; `api` maps with `errors.AsType`. Anything else ⇒ `500 INTERNAL`. | T-API-02 |
| Fault points | `faultpoint.Hit(name string)`: no-op unless `TRAFIK_CRASH_AT=name` is set, then `os.Exit(137)` *without* running deferred code. Named points listed in [[Crash test matrix]]. Zero cost in production: check an `atomic.Bool` "enabled" first. | T-WAL-06 |
| File lock | `syscall.Flock(int(f.Fd()), syscall.LOCK_EX\|syscall.LOCK_NB)`. `EWOULDBLOCK` ⇒ fail open with "database X is already open in another process". Released automatically when the process dies. | T-STO-11 |

## codec
### Little-endian helpers
Use `binary.LittleEndian.PutUint16/32/64` and `Uint16/32/64` with **explicit offsets from the §6.7 tables**. Define the offsets once as constants (`hdrPageSize = 10`, `pgSlotCount = 5`, …). A golden test writes a header/page and compares bytes to a hand-written hex fixture in `testdata/`.

### JSON intake (insert / update body)
Pipeline, all before taking any DB lock:
1. Read body through `http.MaxBytesReader(256 KiB)` ⇒ 413.
2. Validate with `jsontext.Decoder` token by token:
   - top-level must be an object ⇒ else `400 INVALID JSON`
   - track depth, > 32 ⇒ `400 INVALID JSON`
   - duplicate names: v2 rejects by default ⇒ `400 INVALID JSON`
   - invalid UTF-8: v2 rejects by default ⇒ `400 INVALID JSON`
3. Produce the stored form: compact (no whitespace), original field order, numbers as written. `jsontext.Value.Compact()` does exactly this.
4. Extract top-level scalar fields into a small `map[string]string` of **canonical text** (only what the query/primary key needs; nested objects/arrays have none).

### Canonical text (§6.5)
| JSON | Canonical |
|---|---|
| string | the string |
| number | `strconv.ParseFloat(text, 64)` then `strconv.FormatFloat(f, 'f', -1, 64)`; map `-0` → `0` |
| true/false/null | `true` / `false` / `null` |
| object/array | none (never matches) |

`34.0` → `34`, `3.4e1` → `34`, `-0` → `0`, `1e21` → `1000000000000000000000`. A number outside float64 range (`1e400`, `ParseFloat` returns `ErrRange`/±Inf) has **no canonical text** (never matches). As a primary key it is `400 INVALID KEY`. Test table: T-COD-03.

### Primary key rule (§6.5)
- missing ⇒ `400 MISSING KEY`
- string of 1–255 bytes, or a number that is whole and `|n| ≤ 2^53` ⇒ key = canonical text
- anything else (object, array, bool, null, fraction, too long) ⇒ `400 INVALID KEY`
- `42` and `"42"` are the same key ⇒ second insert is `409 DUPLICATE KEY`. T-COD-05.

### Record entry encoding (primary bucket / overflow page entry)
`keyHash u64 | keyLength u16 | key bytes | payload (compact JSON)`. Entry length = `10 + len(key) + len(payload)`. Max record = largest entry that fits an empty page: `pageSize − 21 − 5`. Bigger ⇒ `413 RECORD TOO LARGE` (T-STO-10).

## Fuzz targets
- `FuzzValidateJSON` — must never panic; accepted output must re-validate identically (round trip).
- `FuzzCanonicalNumber` — canonical text parses back to the same float.
