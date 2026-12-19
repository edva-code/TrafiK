# TrafiK
Software Design Project for Vilnius University: a small non-relational database server written in Go.

One process, one database file, JSON documents over HTTP. Every write goes to a write-ahead log and is flushed to disk before the reply, so a crash never loses an acknowledged write. Reads run in parallel; writes run one at a time.

## Build and run (Linux or WSL)
Needs Go 1.27 (the version in `go.mod`). In WSL keep the repo and the database on the Linux side (for example `~/TrafiK`), not under `/mnt/c`, where file access and fsync are much slower.

```sh
go build -o trafikd ./cmd/trafikd
./trafikd -db trafik.db
```

The file is created on first start. Ctrl+C shuts down cleanly: everything is written into the file and the log is removed, so a stopped database is exactly one file. A second process opening the same file is refused.

| Flag | Default | Meaning |
|---|---|---|
| `-db` | (required) | database file path |
| `-addr` | `127.0.0.1:7070` | HTTP bind address |
| `-page-size` | 4096 | page size for a **new** database: a power of two, 512 B to 64 KiB |
| `-checkpoint-bytes` | 16777216 | log size that triggers a checkpoint |
| `-demo-read-delay` | 0 | sleep inside every read (for the S1 demo only) |
| `-serialize-reads` | false | reads take the exclusive lock (the demo's "before" case) |

> **Security:** there is no authentication. The server binds to loopback by default; don't bind it to a public address.

## Using it
Requests with a body need `Content-Type: application/json`.

```sh
B=http://127.0.0.1:7070
J='Content-Type: application/json'

# collections (primaryField defaults to "id", bucketCount to 64)
curl -XPOST $B/collections -H "$J" -d '{"name":"people"}'
curl $B/collections
curl -XDELETE $B/collections/people

# records
curl -XPOST $B/people -H "$J" -d '{"id":"42","name":"John","age":34}'   # insert
curl -XPUT  $B/people -H "$J" -d '{"id":"42","name":"Johnny","age":35}' # replace by key
curl "$B/people?query=id=42"                                           # plan: primary-index
curl "$B/people?query=(name=John|name=Ann)&limit=10&offset=0"          # plan: full-scan
curl -XDELETE "$B/people?query=name=Ann"                               # deletes every match, atomically

# operations
curl $B/health
curl $B/stats
```

**Write `&` inside a query as `%26`**: `?query=age=34%26name=Ann`. A bare `&` ends the `query` parameter, and the rest is rejected as an unknown URL parameter.

Queries support `field=value`, `&` (and), `|` (or) and parentheses. A query that names only the primary key uses the index; anything else scans the whole collection. Results come in pages (`limit` 1–10000, default 100) with `total` and `plan` in the reply.

`GET /collections/{name}/indexes` lists the primary index. Creating or dropping secondary indexes returns **501 Not Implemented**.

## Limits
| Limit | Value |
|---|---|
| Request body | 256 KiB |
| Record size | must fit in one page (about 4 KB at the default page size) |
| Collection name | 1–64 letters, digits, `_` or `-`; not `collections`, `health` or `stats` |
| Collections | 4096 |
| `bucketCount` | 1 to 16,777,216, fixed at creation |
| Query | 8192 bytes, field names up to 255 bytes, parentheses nested up to 64 |
| `limit` | 1–10000 |

**Memory:** changed pages stay in memory until a checkpoint, so memory is bounded by `-checkpoint-bytes` (16 MiB) plus the largest single request. Clean pages are read from the file (the OS caches them).

**Big `bucketCount`:** all bucket pages are written when the collection is created. 16,777,216 buckets at 4 KiB pages is 64 GiB of disk, written before the reply, so pick a bucket count close to the number of records you expect divided by the records per page.

## What is simplified
Relative to the specification (details in `design-vault/01 Scope/Scope and deltas.md`):
- **No secondary indexes** (M5): the index endpoints return 501.
- **Fixed bucket count** (M4): no automatic rebuild when the index fills; `/stats` warns when the load factor passes 0.8.
- **Queries** (M6): no backslash escapes, no dotted nested fields.
- **Dropped collections** (M7): their pages are not reused, so the file doesn't shrink.
- **Write-ahead log** (M9): changed pages stay in memory until a checkpoint; crash tests cover a kill before and after the commit and a torn log tail.
- **Linux only** (M10).
- `/stats` has no cache hit rate (there is no page cache).

## Tests
```sh
go vet ./...
go test -race -count=1 ./...           # everything, as CI runs it
go test -run TestCrash -v ./internal/engine   # crash matrix: kill at 4 points × 3 kinds of write
go test -run TestTornTail ./internal/engine   # log cut at every byte offset
go test -run TestReaders -v ./internal/engine # S1: 16 reads inside the lock at once
```

The crash tests restart the test binary as a child process and stop it with `os.Exit(137)` at a chosen point (like `kill -9`), then reopen the database and check that every acknowledged write is there and nothing is half done.

## Concurrent readers demo (S1)
```sh
./trafikd -db demo.db -demo-read-delay=200ms
go run ./cmd/readdemo            # in a second terminal
```
Phase 1 runs 16 reads at once and prints their timeline: they finish in about 200 ms, not 16 × 200 ms. Phase 2 adds a write that deletes 100 records; every read sees a total that is a multiple of 100, so no read sees the delete half done. For the "before" case, restart the server with `-serialize-reads` too.

## Performance
100,000 records of about 1 KB in one collection (16384 buckets), every insert acknowledged only after its fsync:

| Measure | Result | Spec target |
|---|---|---|
| Durable inserts | 893 /s (p50 0.89 ms, p99 4.4 ms) | 1000 /s, p99 < 5 ms |
| Primary key lookup | p50 7.6 µs, p99 42 µs | p99 < 1 ms |
| Full scan | 124 MB/s | 200 MB/s |
| Open after clean close | 2.0 ms | < 50 ms |

Machine: AMD Ryzen 5 220 (12 threads), 29 GiB RAM, KIOXIA NVMe SSD, btrfs, Linux 7.3, Go 1.27.4. Measured in the engine, without HTTP. Durable write speed depends mostly on how fast the disk can fsync.

To reproduce (about 2 minutes; `TMPDIR` must be on a real disk, not tmpfs, or fsync costs nothing):
```sh
mkdir -p ~/perf && TMPDIR=~/perf TRAFIK_PERF=1 go test -run TestPerformance -v ./internal/engine
```
