---
tags: [diagram]
---
# Write path sequence

`POST /people {"id":"42",...}`. Only one of these runs at a time; while it runs, no reader runs.

```mermaid
sequenceDiagram
    autonumber
    actor C as Client
    participant A as api
    participant E as engine (DB.mu)
    participant T as Tx (working set)
    participant I as index
    participant P as pager
    participant W as wal
    participant WF as X.db.wal

    C->>A: POST /people + JSON
    A->>A: MaxBytesReader 256 KiB, Content-Type, JSON v2 validate, extract key
    Note over A: 400 / 413 / 415 returned here, no lock taken
    A->>E: Update(fn)
    E->>E: mu.Lock() waits for active readers to drain
    E->>T: new Tx (copy of header, empty working set)
    T->>I: Insert(key, entry)
    I->>T: Get chain pages
    alt duplicate key
        I-->>T: 409 DUPLICATE_KEY
        T-->>E: error, working set discarded
        E->>E: mu.Unlock()
        E-->>A: 409
    else page in chain has room
        I->>T: Writable(page) copy-on-write, insert slot
    else chain full
        I->>T: Alloc(overflow), link from last page, insert
        Note over T: page 0 joins working set (pageCount++)
    end
    T->>T: Writable(catalog page): recordCount++, entryBytes+=n
    T->>P: seal pages (CRC-32)
    T->>W: Append(images..., commit{count})
    W->>WF: one write()
    W->>WF: fsync
    Note over W,WF: durable from here (M8)
    T->>P: Publish(working set) into dirty table
    T->>E: apply catalog delta in memory
    opt WAL size >= checkpoint-bytes
        E->>P: Checkpoint (WriteAt dirty pages, fsync db, header, truncate WAL)
    end
    E->>E: mu.Unlock()
    E-->>A: ok
    A-->>C: 201 inserted 1, primaryKey "42"
```

DELETE with a query is the same shape: plan inside the Tx, tombstone every match, compact pages that cross 70 %, one commit group for all of it (atomic, NFR 5.2).
