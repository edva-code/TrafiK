---
tags: [diagram]
---
# Recovery sequence

```mermaid
sequenceDiagram
    autonumber
    actor O as Operator
    participant E as engine
    participant P as pager
    participant W as wal
    participant DB as X.db
    participant WF as X.db.wal

    O->>E: trafikd -db X.db
    E->>P: Open
    P->>DB: flock(LOCK_EX or LOCK_NB)
    alt already locked
        P-->>O: exit: database in use by another process
    end
    P->>DB: ReadAt page 0
    P->>P: check magic PSPDB000, version 1, pageSize, header CRC
    alt cleanShutdown == 1
        E->>WF: delete leftover WAL if present
    else cleanShutdown == 0
        E->>W: open, check PSPWAL00 + pageSize
        loop entries until short read or bad checksum
            W->>WF: read entry
            alt page image
                W->>W: buffer image in current group
            else commit entry, count matches
                W->>DB: WriteAt every image of the group
            end
        end
        W->>W: discard trailing incomplete group
        E->>DB: fsync
        E->>WF: truncate to header + fsync
        E->>E: slog recovery replayed=N discarded=M
    end
    E->>DB: header cleanShutdown = 0, fsync
    E->>P: load catalog chain into memory
    E-->>O: ready (API stops returning 503)
```
