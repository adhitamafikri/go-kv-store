# Stage 8 — Concurrency

Current implementation reference. Record format, segment layout and merge
sequence are unchanged from [Stage 7](stage-07-merge.md).

## Goal

The DB must be safe to use from many goroutines at once:

- concurrent `Get`/`Put` with no data races;
- for a hot key written by many goroutines, the in-memory winner matches what
  replay gives after a restart;
- a merge running alongside writes loses no writes.

## One lock in the engine

```go
type Engine struct {
	// ...
	mu sync.RWMutex // guards index, segments, activeSegment, activeSegmentSize
}
```

| Method | Lock | Why |
|---|---|---|
| `Get` | `RLock` | reads `index`, then `segments` |
| `Put`, `Delete` | `Lock` | append, rotate, update `index` and active size |
| `Merge` | `Lock` | rewrites and replaces all four fields |
| `Close` | `Lock` | closes every segment |
| `NewEngine`, `Recover` | none | the engine is not shared until `NewEngine` returns it |

`RLock` is shared: many readers at once. `Lock` is exclusive: one writer and
no readers. Each method locks first and unlocks with `defer`, so every return
path, including errors, releases the lock.

## Append and index update in one critical section

```text
Without one lock:                 With one lock:
  Put A: append A                   Put A: append A, index -> A
  Put B: append B                   Put B: append B, index -> B
  Put B: index -> B
  Put A: index -> A                 file order == index order
file says B is last, memory says A
```

Replay after a restart takes the last record in the file. If the append and
the index update are separate steps, memory and replay can disagree.
`ConcurrentWritesSameKey` checks exactly that.

## Not reentrant: `getValue`

`sync.RWMutex` is not reentrant. `Merge` holds `Lock`, so calling `Get`
(which takes `RLock`) would deadlock. The read logic lives in an unexported
helper that assumes the caller holds the lock:

```text
Get       -> RLock -> getValue
Merge     -> Lock  -> getValue (per live key)
```

`getValue` returns `ErrNotFound` unwrapped and describes only its own step on
read errors; `Get` returns `ErrNotFound` as-is and wraps other errors as
`engine: get: %w`. A read failure is never reported as a missing key.

## Merge while writing

Before the lock, a `Put` during `Merge` updated the old index and old active
segment; the switch then replaced the index with merge's snapshot and cleanup
deleted the file holding the write (`Get("k000") = "seed", want "final"`).
Now `Merge` holds `Lock` for its whole run, so writes wait and land in the
fresh active segment afterwards.

Trade-off: every `Get` and `Put` waits for the whole merge. Shortening the
merge's lock hold is the course's stretch goal; not attempted.

## Verification

```sh
make test-race          # go test -race -count=1 ./...
go test -race -count=3 ./...
go vet ./...
gofmt -l .
```

All passed (Stages 1–8). `make test_stage_08` does not pass `-race`; without
the race detector, concurrency tests can pass by luck. `-count=1` disables the
test cache so the detector actually runs. Passing tests do not prove the
absence of races, only that none occurred in these runs.

## Known limits

- `Merge` blocks all reads and writes for its duration.
- Still open from Stage 7: a failed merge leaves old segments frozen and
  partial output on disk; old files are removed in random map order.
- Operations after `Close` are undefined (no `ErrClosed`).

Course: [Stage 8](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-8).
Previous: [Stage 7 — Merge and compaction](stage-07-merge.md).
