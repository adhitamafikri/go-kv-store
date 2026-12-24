# Stage 6 — Segments

Current implementation reference; earlier stage guides retain their historical
record layouts. The current header is still the 13-byte Stage 5 CRC format.

## Ownership

```text
DB                         public API and error wrapping
 +-> Engine                index, segment set, active ID/size, rotation
       +-> Segment         one private file handle and ID
             +-> record    header parsing, encoding/decoding, CRC
```

`DB` holds only `*engine.Engine`. Index entries contain `Segment uint32`,
`FileOffset int64` (the value's byte offset), and `ValueSize int64`.
Segment IDs come from filenames, not record bytes.

## Current signatures

```go
// internal/engine
NewEngine(dbDir string, maxSegmentSize int64) (*Engine, error)
Recover(engine *Engine) (*Engine, error)
(*Engine).Get(key []byte) ([]byte, error)
(*Engine).Put(key, value []byte) error
(*Engine).Delete(key []byte) error
(*Engine).Close() error

// internal/segment
Name(id uint32) string
Open(dir string, id uint32, flag int) (*Segment, error)
(*Segment).ReadAt(b []byte, offset int64) (int, error)
(*Segment).Append(b []byte) (int, error)
(*Segment).Size() (int64, error)
(*Segment).Truncate(size int64) error
(*Segment).Close() error
(*Segment).Scan(visit func(*record.Record, int64) error) (int64, error)
```

These are API summaries, not a compilable Go source block.
`Recover(*os.File)` and the temporary name `RecoverNew` are obsolete.

## Opening and recovery

- Zero maximum size selects 64 MiB. An empty directory gets `000001.data`.
- Discovery uses `filepath.Glob`; numeric IDs are parsed from matched names.
- Existing older segments open read-only; the newest opens read/write + append.
- `Recover` sorts map keys numerically: Go maps do not preserve discovery order.
- Each `Scan` starts at offset zero and validates a file's prefix. Its callback
  receives each decoded record and **record-start offset**. The engine applies
  puts/tombstones to its shared index, capturing the current segment ID.
- `Scan` returns the **valid-prefix end offset**. Recovery truncates only the
  active segment and updates its tracked size after successful truncation.
- Read, callback, and truncation errors propagate. Initialization failure closes
  handles already opened. A new empty segment needs no replay.

`ReadAt` wraps filesystem errors; use `errors.Is` for EOF through that wrapper.
`Scan` currently uses the private file directly, so its EOF comparison is direct.
Decoded slices share the record buffer; callback consumers must account for that.

## Append and rotation

Both puts and tombstones use this sequence:

```text
encode record
  -> active nonempty AND size + encoded length > limit?
       yes: open next ID, register it, switch active ID, reset size to 0
       no:  keep current handle
  -> append using selected handle
  -> update index (put) or remove entry (tombstone)
  -> advance tracked size after successful append
```

An oversized single record is allowed in an empty segment. Old handles stay
available for reads; a rotated-out handle is not currently reopened read-only
during the same session, but subsequent appends target the active handle.
Names use `%06d.data` (six digits minimum); that padding does not guarantee
lexical/numeric agreement once IDs exceed six digits.

`Delete` currently appends even for a missing key. Empty values remain ordinary
puts, not deletions. `Close` attempts every segment and joins errors.
`kv.ErrNotFound` and `kv.ErrEmptyKey` alias the engine sentinels.

## Verification and limits

```sh
go test -count=1 ./...
go vet ./...
```

Course tests cover rotation, file sizes, overwrites/deletion after restart,
and the zero-size default. Passing tests do not prove all edge cases.
There is no synchronization, format migration, fixed allocation cap, or `Sync`
durability policy. Failed-append recovery within a session remains deferred.

Course: [Stage 6](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-6).
Previous: [Stage 5 — Crash recovery](stage-05-crash-recovery.md).
