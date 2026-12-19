---
tags: [diagram, s1]
---
# Lock state machine

## Database lock (`DB.mu`, Go RWMutex semantics)

```mermaid
stateDiagram-v2
    [*] --> Idle

    Idle --> Reading : RLock (n = 1)
    Reading --> Reading : RLock (n + 1), no writer waiting
    Reading --> Reading : RUnlock (n - 1, n > 0)
    Reading --> Idle : last RUnlock (n = 0)

    Idle --> Writing : Lock
    Reading --> WriterWaiting : Lock called while n > 0
    WriterWaiting --> WriterWaiting : RUnlock (n - 1), new RLock calls BLOCK
    WriterWaiting --> Writing : last reader leaves (n = 0)

    Writing --> Checkpointing : WAL >= checkpoint-bytes
    Checkpointing --> Writing : dirty pages flushed, WAL reset
    Writing --> Idle : Unlock, no one waiting
    Writing --> Reading : Unlock, queued readers admitted together
    Writing --> Writing : Unlock, next queued writer

    note right of Reading
        Many readers at once.
        Shared: dirty map (read-only),
        LRU (own mutex), atomics.
    end note
    note right of WriterWaiting
        Writer preference:
        prevents writer starvation.
    end note
```

## Database lifecycle

```mermaid
stateDiagram-v2
    [*] --> Opening : trafikd -db X.db
    Opening --> Refused : flock busy / bad magic / bad version / bad CRC
    Opening --> Recovering : cleanShutdown = 0
    Opening --> Ready : cleanShutdown = 1 (drop stale WAL)
    Recovering --> Ready : replay done, checkpoint, set cleanShutdown = 0
    Recovering --> Refused : WAL header invalid
    Ready --> Closing : SIGINT / SIGTERM
    Closing --> Closed : Shutdown HTTP, Lock, checkpoint, cleanShutdown = 1, delete WAL, unlock
    Refused --> [*]
    Closed --> [*]

    note right of Recovering
        API answers 503 RECOVERING
    end note
```
