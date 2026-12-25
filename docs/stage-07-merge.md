# Stage 7 — Merge and compaction

Current implementation reference. The record header is still the 13-byte
Stage 5 CRC format; segment ownership is unchanged from
[Stage 6](stage-06-segments.md).

## Goal

`Merge` rewrites only live keys into new segments, then removes every old
segment. Overwritten values and deleted keys are dropped, so the data shrinks.
Reads work immediately after a merge, deleted keys stay deleted, and writes
after a merge win, including after restart. Merging again works.

## Current signatures

```go
// root package kv
(*DB).Merge() error            // wraps as "kv: merge: %w"

// internal/engine
(*Engine).Merge() error

// internal/segment
(*Segment).Freeze()            // Append refuses writes afterwards
```

These are API summaries, not a compilable Go source block.
`(*DB).MergeContext` still returns "not implemented" (Stage 10).

## ID layout

Replay goes in ID order and a later record wins, so every new file must sort
after the files it replaces.

```text
Before:  000001  000002  000003            (000003 = old active)
Merge:   000001  000002  000003 | 000004  000005 | 000006
                  old, frozen     merged output    fresh active
After:                            000004  000005   000006
```

- Merged segments start at old active ID + 1.
- A fresh, empty active segment is opened after the last merged segment.
  New writes go there, never into merged output.
- With no live keys, there is one empty merged segment and the fresh active
  segment after it.

## Merge sequence

```text
freeze every current segment (no more appends)
open first merged segment, register it in newSegments
for each live key in e.index:
  read value via Get (index lookup + ReadAt)
  encode a full KindRecord
  size + len(encoded) > maxSegmentSize?
    yes: open next ID, register it, size = 0
  append, then newIndex[key] = {merged ID, size + 13 + len(key), value size}
open fresh active segment, register it
switch:  e.segments, e.activeSegment, e.activeSegmentSize = 0, e.index
cleanup: close and os.Remove every old segment, errors.Join the failures
```

- `ValueSize` is the value only. Rotation compares the **encoded record** size
  against the limit.
- The new index is built in a temporary map and only replaces `e.index` in the
  switch. Nothing in the switch can fail.
- Old files are removed only after the merged output is fully written and the
  engine has switched to it, so a cleanup failure cannot leave the index
  pointing at deleted files.
- Tombstones are not copied. That is safe only because every older file that
  could hold an earlier put for the key is removed.
- Frozen means no appends, not no reads: merge reads from the frozen segments.

## Verification

```sh
make test_stage_07
go test -count=1 -race ./...
go vet ./...
gofmt -l .
```

All passed at `453a6ed` (Stages 1–7). Course tests cover the ≥5× shrink,
deleted keys after merge and restart, writes after merge, and merging twice.
Passing tests do not prove all edge cases.

## Known limits

- **Failed merge:** an error mid-loop returns without closing or removing the
  merged segments already written. The old segments stay frozen, so later
  `Put`/`Delete` calls fail until the DB is reopened. Stage 10 requires partial
  output to be removed on cancellation.
- **Crash during cleanup:** old files are removed in map order (random). If a
  file holding a tombstone is removed before an older file holding that key's
  put, a crash in between could bring the deleted key back on restart.
  Removing old files in ascending ID order would avoid this.
- **Oversized record:** unlike `Put`, merge rotates even when the current
  merged segment is empty, which can leave an empty merged file.
- No synchronization (Stage 8) and no `Sync` durability policy.

Course: [Stage 7](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-7).
Previous: [Stage 6 — Segments](stage-06-segments.md).
