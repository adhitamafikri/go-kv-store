# Stage 5 — Crash recovery

Recover the valid prefix of an append-only log, rebuild its index, and remove
invalid trailing bytes so future writes remain reachable after restart.

This guide describes the current single-file, sequential implementation in
`internal/record`, `internal/engine`, and `db.go`.

## 1. Record format and checksum coverage

```text
Relative ranges (end excluded):

 [0,4)     [4,5)    [5,9)       [9,13)      [13,13+k)  [13+k,13+k+v)
+----------+--------+------------+------------+------------+------------+
| CRC32    | kind   | key length | val length | key bytes  | val bytes  |
| 4 bytes  | 1 byte | 4 bytes    | 4 bytes    | k bytes    | v bytes    |
+----------+--------+------------+------------+------------+------------+
<---------------- header: 13 bytes ---------->
           <---------------- CRC32 input ---------------------------->
```

Lengths and the stored CRC are big-endian `uint32` values. CRC covers **all bytes
after its own field**, including kind and lengths, not just the value.

```text
Encode:
  reserve CRC slot -> fill kind/lengths -> append key/value
       -> ChecksumIEEE(encoded[4:]) -> PutUint32(encoded[0:4], checksum)

Decode:
  check header -> kind -> lengths -> record boundaries
       -> ChecksumIEEE(input[4:recordEnd])
       -> compare with Uint32(input[0:4])
            match    -> return Record
            mismatch -> error wrapping ErrCorrupt
```

Boundary checks come before slicing. Lengths must be widened before addition:
`uint64(kLen) + uint64(vLen)`, not `uint64(kLen + vLen)`.

CRC32 is a 32-bit error-detection checksum, not cryptographic authentication.
Different byte sequences can have the same checksum.

## 2. Single-pass recovery

Dependencies point downward, avoiding an import cycle:

```text
kv.Open
   |
   v
engine.Recover(*os.File)
   +-> record.Decode
   +-> keydir.IndexType
   +-> os / io
```

`engine` does not import the root `kv` package or accept `*kv.DB`.
It returns the rebuilt index, recovered end offset, and error.

```text
Open
 |
 +-> MkdirAll -> OpenFile(read/write, create, append)
 +-> Recover(file)
 |     |
 |     +-> Stat once; empty index; offset = 0
 |     |
 |     +-> LOOP: ReadAt(13-byte header, offset)
 |     |     |
 |     |     +-> EOF, including partial header ------> stop scan
 |     |     +-> other read error ------------------> return error
 |     |     |
 |     |     +-> decode kLen [5:9], vLen [9:13]
 |     |     +-> size = 13 + uint64(kLen) + uint64(vLen)
 |     |     +-> remaining = original fileSize - offset
 |     |     +-> size > remaining? -----------------> stop scan
 |     |     |
 |     |     +-> allocate buffer; ReadAt full record
 |     |     +-> read error ------------------------> return error
 |     |     +-> record.Decode(buffer)
 |     |     |     corrupt -------------------------> stop scan
 |     |     |     other error ---------------------> return error
 |     |     |
 |     |     +-> valid put: update index
 |     |     +-> valid tombstone: remove index entry
 |     |     +-> offset += record size; repeat
 |     |
 |     +-> Truncate(offset); check error
 |     +-> return index, offset, nil
 |
 +-> recovery error: close file; return wrapped error
 +-> success: construct DB using index and recovered size
```

There is one forward traversal for both validation and index rebuilding.
The implementation still reads each header twice: once to determine size,
and again as part of its full-record read. It no longer scans the entire log
a second time to construct the index.

The remaining-file check prevents a short garbage tail from requesting a huge
allocation. It is **not** a separate record-size cap: a very large file could
still contain a large declared record that fits.

## 3. Why stop at the first invalid record?

Consider three puts with eight-byte keys and three-byte values:
each occupies `13 + 8 + 3 = 24` bytes.

```text
offset     0                24               48               72
           | valid put A    | corrupt put B  | later put C    |
           +----------------+----------------+----------------+
index      A included         B excluded       C excluded
lastGood                    24
```

Even if C appears decodable, the course requires discarding the first invalid
record **and everything after it in that file**. Recovery does not resynchronize
or cherry-pick later records. Valid earlier state remains, including any earlier
value for the key whose latest record was corrupted.

A torn record may fail its length check before CRC comparison. A byte flip can
leave lengths valid but fail the checksum. Both stop replay.

## 4. Truncate before allowing new appends

```text
Without truncation:
  [valid prefix][bad tail][new put]
                ^
  next Open stops here and never reaches the new put

With Truncate(lastGood):
  [valid prefix]
                ^
                new file end

Next append:
  [valid prefix][new put]
  next Open can validate and replay both
```

`file.Truncate(offset)` keeps `[0,offset)` without copying it.
Only validated records advance `offset`, so after successful truncation,
**offset equals file size**. `Open` uses it to calculate later append/value
positions. `O_APPEND` places new writes at the actual file end.

## 5. Recognizing corruption through error wrapping

```text
fmt.Errorf("%w: decode: checksum mismatch ...", ErrCorrupt)

returned wrapper
    |
    +-- Unwrap() --> record.ErrCorrupt

err == record.ErrCorrupt            -> false for the wrapper
errors.Is(err, record.ErrCorrupt)   -> true
```

`%w` preserves the wrapped error value. `%v` would include only its printed text.
Recovery can therefore identify corruption without matching arbitrary strings,
while preserving useful details for diagnostics.

Do not treat every error as corruption. A permission or device error should
propagate rather than silently cause data removal. The current code handles
header EOF as a scan boundary and propagates full-record read errors.

## 6. Verification

Course recovery tests in `recovery_test.go` exercise:

- Last record cut off mid-write.
- Garbage appended after valid records.
- A flipped value byte.
- New writes after recovery surviving another restart.

Record tests separately check exact encoded bytes, valid decoding, unknown
kinds, short headers, truncated values, and checksum mismatch. Corrupt decoder
results are checked using `errors.Is`.

```sh
make test_stage_05
go test -count=1 ./...
go vet ./...
```

Use [the fixture generator](../scripts/README.md) for independent expected
bytes. Fixtures remain fixed Go literals; tests do not need Python at runtime.

## 7. Deliberate limits

- `Write` returning an error does not terminate the process. A failed put or
  tombstone append can leave partial bytes while the in-memory state remains
  unchanged. Continuing writes in the same session is not made safe here.
  Rollback or refusing writes until reopening is deferred beyond this stage.
- Recovery runs during `Open`, not automatically after each failed write.
- No `Sync` is called: successful writes are not a promise of power-loss
  durability. Checksum verification and truncation do not replace persistence
  guarantees.
- There is no format migration, fixed maximum record size, segment rotation,
  or concurrency protection yet. Stage 4's nine-byte headers are incompatible
  with this thirteen-byte format.

Course: [Stage 5 — Crash recovery](https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe#stage-5).
Previous: [Stage 4 — Tombstones](stage-04-tombstones.md).
