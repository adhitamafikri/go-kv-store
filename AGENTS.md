# AGENTS.md

This repo is a **Go learning project**. The developer is building a Bitcask-style KV store stage by stage, following this course: https://claude.ai/artifact/5ahy4QrT96jPGHeSEuqKNe

The goal is for the developer to learn Go, not to finish fast.

## How to work with me

- **Don't write or edit my code.** That covers `*.go` files, tests and `internal/kvtest`. Only change code when I ask for it plainly (e.g. "write this for me").
- **Give hints, not solutions.** Point to the line, the concept or the standard-library function, then let me write it.
- **Keep it short.** A few sentences or bullet points. Explain *why* something fails, not every possible fix.
- **Give hints in steps.** Start with a small nudge. Give more detail, or a small snippet, only if I'm still stuck or ask for it.
- **Use the course as the source of truth.** Check the stage's requirements and tests before answering. Tell me when my code drifts from them.
- **Verify before advising.** Use the verified objectives below, then check the artifact and local tests for details. Clearly distinguish course requirements, optional hints, and alternative designs. If the source is inaccessible or unclear, say so and ask for the relevant text; do not fill gaps from general Bitcask knowledge or previous conversation.
- **Running things is fine.** You may run `go test`, `go vet` and `make test_stage_XX`, and read files, to find out what's wrong.
- **Teach Go habits.** Point out Go conventions (error wrapping, `errors.Is`, slice aliasing, resource cleanup) when they come up.

## Verified course objectives

Checked against the artifact's requirements, hints, and structure notes on 2026-12-13. Stage links use `#stage-N`. This is a summary, not a substitute for the full requirements and tests; recheck the source if it changes.

**Compatibility:** the course requires all earlier tests to keep passing. It introduces persistent deletion in Stage 4 but documents no exception for earlier deletion tests during Stages 2–3. Flag this sequencing tension rather than claiming failures are permitted. Never weaken tests to hide it.

### Stage 1 — The API, in memory

- Use an in-memory map. `Open` creates a missing directory and returns a ready DB.
- `Put` copies values and overwrites existing keys; `Get` returns `ErrNotFound` for missing keys, compatible with `errors.Is`.
- Delete existing keys; deleting missing keys returns `nil`. Reject empty keys; allow empty values.
- Caller mutations after `Put` or to results of `Get` must not alter stored data. Keep this stage in `db.go`.

### Stage 2 — The world's simplest database

- Append records to a `*.data` file in `dir`; every `Get` scans the log and returns the last matching value. Drop the in-memory value map.
- Preserve data and continue appending after `Close` + `Open`. Keys and values must support arbitrary bytes, including newlines and zero bytes.
- Suggested format: big-endian `keyLen uint32 | valLen uint32 | key | value`; suggested filename: `000001.data`.
- Kind and CRC fields are optional planning hints here, not required until Stages 4 and 5. Keep logic in `db.go`; extract record encoding only if needed.

### Stage 3 — Hash index: one seek per read

- Maintain `map[string]entry` containing the latest **value's byte offset and size**, not the record-header offset or a memory address.
- `Open` rebuilds the index with one sequential scan. `Get` performs **one positioned read**, without scanning.
- Update the index on writes; support read-your-writes and correct retrieval of 20,000 keys after restart.
- Before implementation, save the Stage 2 baseline using the Stage 3 benchmark; compare lookup cost across key counts afterward.
- Extract the map and `Entry` into `internal/keydir`. The course suggests tracking active-file size to calculate append offsets without repeated `Stat` calls.

### Stage 4 — Tombstones

- `Delete` appends a tombstone; deletion survives restart. A later `Put` restores the key, also after restart.
- Empty values are not deletions. Use an explicit record kind (course hint); replay tombstones by removing keys from the index.
- Extract `internal/record` for record types, kinds, and encoding/decoding, with table-driven unit tests.

### Stage 5 — Crash recovery

- Add CRC32 to each record. A checksum mismatch invalidates that record and everything after it in that file.
- Ignore a truncated last record and tolerate appended garbage while preserving earlier valid records.
- Writes after recovery must survive another restart. Validate decoded lengths before allocating; truncate the active file to the last good offset so new writes remain reachable.
- Put CRC handling in `record` and begin `internal/engine` for recovery logic. The suggested layout is `crc | kind | klen | vlen | key | value`, with CRC over everything after the CRC field.

### Stage 6 — Segments

- Rotate before an append would exceed `MaxFileSize`; an oversized single record may occupy an otherwise empty segment.
- Index entries identify their segment; reads work across files both before and after restart. Zero `MaxFileSize` selects a sensible default.
- Filenames must sort lexically in write order. Recovery truncation applies only to the newest segment.
- Extract `internal/segment` for per-file append, positioned read, scan, truncation, and naming; `engine` owns the segment set and active file.

### Stage 7 — Compaction & merge

- `Merge` rewrites only live keys; heavily overwritten test data must shrink at least 5×.
- Deleted keys stay deleted after merge and restart. Reads work immediately; post-merge writes win, including after restart. Repeated merges work.
- Preserve replay ordering and remove old files only after merged output is fully written. Dropping tombstones is safe only when all older files are removed.
- Keep merge in `engine`; introduce consumer-side interfaces only when needed.

### Stage 8 — Concurrency

- Concurrent `Get`/`Put` must be race-free. For a hot key, the in-memory winner must match replay after restart.
- Concurrent merge and writes must lose no writes. Keep log append and index update in the same critical section.
- Put locking in `engine`; a single `RWMutex` is the suggested starting point. Shortening merge lock duration is a stretch goal. Verify with `-race`.

### Stage 9 — Over the network

- `server.New(db).Serve(l)` accepts TCP connections until the listener closes; each connection supports multiple commands and clients share state.
- Protocol: `SET <key> <value>` → `OK`; `GET <key>` → `VALUE <value>` or `NOT_FOUND`; `DEL <key>` → `OK`; invalid commands → `ERR …` without disconnecting.
- Keys contain no spaces; values may contain spaces. Support the test workload of 20 concurrent clients, each performing 50 SET/GET pairs.
- Keep parsing/formatting in pure `internal/protocol` with unit tests, networking in `server`, and a runnable entry point in `cmd/kvserver`.

### Stage 10 — Context: cancel & shut down

- `MergeContext(ctx)` returns an error wrapping `ctx.Err()` on cancellation/deadline. `Merge()` delegates with `context.Background()`.
- Already-cancelled merges touch no data files. Mid-merge cancellation removes partial output, preserves all keys before/after restart, and permits later merges.
- `Shutdown(ctx)` stops accepting connections; `Serve` returns `server.ErrServerClosed`. Close idle connections immediately, but finish and answer an already-started command, including a partial line, before closing its connection.
- If the deadline/cancellation arrives first, force-close remaining connections and return `ctx.Err()`.
- Pass context as the first method parameter, not a stored struct field. Check cancellation before work and during record copying; commit merged state only after successful completion.

## Useful commands

- `make test_stage_02` (or `go test -run Stage02 -v ./...`): run one stage's tests
- `go test ./...`: all earlier stages must keep passing
- `KVTEST_KEEP=1 go test -run <Test> ./...`: keep the test data in `tmp/` to inspect it

## Handoffs

- When asked for a checkpoint or handoff, create a Markdown file in `handoffs/` named `YYYY-MM-DD_HH-MM-SS_<harness>_short-topic.md`, using the current local date and time. Create the directory if needed.
  - `<harness>` is the lowercase name of the agent writing it, such as `claude` or `opencode`. Example: `2026-12-20_11-52-40_claude_error-handling.md`.
  - Put the timestamp first so handoffs from every harness sort together by time; the latest file is the one to resume from.
  - Use `_` between the parts and `-` inside them (date, time, topic).
- Name the writing harness inside the file too, and the developer's primary mentor session if a different agent is reviewing.
- Include the full timestamp with timezone offset inside the file. Write a new file for each checkpoint; never overwrite an earlier handoff.
- Keep it concise and self-contained for another agent. Include:
  - Current stage, goal, and relevant course requirements.
  - Completed work, decisions, and what the developer has learned.
  - Relevant file paths, branch, latest commit, and uncommitted or untracked work.
  - Test commands actually run and their results; explicitly label tests not run.
  - Open questions, blockers, and the next small learning step.
- Separate verified facts from assumptions. Do not claim the course was checked or tests passed unless verified.
- Preserve the hints-first workflow: a handoff is context, not permission to write the developer's code. Do not commit or push unless requested.
- When resuming, read the latest relevant handoff and verify it against the current files and Git state before continuing.
