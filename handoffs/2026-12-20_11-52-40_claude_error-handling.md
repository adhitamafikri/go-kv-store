# Handoff: error-handling consistency review

> Historical checkpoint. Context note added 2026-12-22: the header-parser
> refactor and Stage 6 segment extraction have since been implemented.
> `Recover(*os.File)` is now `Recover(*Engine) (*Engine, error)`, with per-file
> validation in `Segment.Scan`. See [current reference](../docs/stage-06-segments.md).
> The original observations below describe the checkpoint, not today's code.

- **Written:** 2026-12-20 11:52:40 +07:00
- **Author:** Claude Code (overwatch/reviewer session; the primary mentor is the Opencode session "Course phase goals")
- **Branch:** `main`, up to date with `origin/main`
- **Latest commit:** `f8f48a4` feat(stage 5): complete single-pass recovery and document crash handling
- **Uncommitted work:** none, apart from this handoff file

## Current stage and goal

- Stage 5 (crash recovery) is complete: all four course requirements are met (see "Verified" below).
- **Current goal:** make error creation and wrapping follow one consistent pattern before Stage 6 (segments), which adds more file I/O and therefore more error paths.
- Not a course requirement. It's a Go-habits cleanup the developer asked for, and it touches the course's server contract (see the last row of the table).

## Agreed rule set (proposed by Claude; the developer has not yet confirmed it in code)

1. **Sentinels** (errors callers check with `errors.Is`): `errors.New("pkg: what happened")`. Add one only when a caller needs to branch on it: `ErrNotFound`, `ErrEmptyKey`, `ErrCorrupt`.
2. **Wrapping:** `fmt.Errorf("pkg: op: step: %w", err)`.
   - `op` is the exported function being run (`open`, `get`, `put`, `delete`, `close`, `recover`, `decode`).
   - `step` is the action that failed, plus data that identifies it (such as an offset).
   - **`%w` always goes last.**
3. Don't repeat what the wrapped error already says (`os` errors already include the operation and path). Never write "failed" or "error".

Target error chain example:

```text
kv: open: engine: recover: read header at offset 26: read tmp/.../000001.data: input/output error
```

## Places that break the rules (as of `f8f48a4`)

| Where | Now | Breaks |
|---|---|---|
| `db.go:36` | `kv: engine recovery:` | rule 2: the operation is `open` |
| `internal/engine/engine.go:21` | `engine: file stat:` | rule 2: missing `recover` |
| `internal/engine/engine.go:31, 44` | `engine: record: read …` | rule 2: `record` is the wrong package |
| `internal/engine/engine.go:52` | `…at offset: %d:` | a stray colon |
| `internal/engine/engine.go:75` | `engine: truncation failed:` | rules 2 and 3 |
| `internal/record/record.go:52–79` | `"%w: decode: …"` | rule 2: `%w` isn't last |
| `db.go:64` | wraps `os.ErrInvalid` as "append record" | misleading; consider a sentinel such as `ErrClosed` (a design decision for the developer) |
| `server/server.go:22` | `"kv: Server closed"` | **drift from the course:** its contract says `errors.New("server: closed")` |

Side findings: `engine.go:52` and `engine.go:64` can't be reached (`Decode` only returns `ErrCorrupt` errors and rejects unknown kinds itself).

Changing these messages shouldn't break tests: corruption is checked with `errors.Is(err, record.ErrCorrupt)`, and the stage tests compare against sentinels. **This hasn't been verified after any change**, because no changes have been made yet.

## Verified on 2026-12-20 (at `f8f48a4`)

- `go vet ./...`: clean.
- `go test -count=1 ./...`: all pass, including Stages 1–5 and `internal/record`.
- `gofmt -l .`: lists `internal/engine/engine.go`, which isn't formatted.
- The course's Stage 5 requirements were checked against the artifact text (read 2026-12-18): CRC32 over the bytes after the CRC, stopping at the first invalid record, ignoring torn writes and garbage at the end, validating lengths before allocating, and truncating so that later writes survive.

## Other open Stage 5 review items (already passed to the mentor by the developer)

1. `Decode` checks the kind before the CRC, so a record with a valid CRC but an unknown kind is treated as corrupt and **truncated**. That's a design question.
2. `engine.Recover` hard-codes `header[5:9]` and `header[9:13]`, so the header layout lives in two packages. Suggest a size helper in `record` before Stage 6 extracts `internal/segment`.
3. No `Sync` after `Truncate` (also listed in `docs/stage-05-crash-recovery.md` under "Deliberate limits").

## Next small learning step

The developer applies the rule set to the table above, with the mentor's help, then asks for a re-review. Rerun `gofmt -l .`, `go vet ./...`, and `go test -count=1 ./...`.

## Workflow reminders

- This is a hints-first learning repo: don't edit `*.go` files unless the developer asks plainly.
- Don't commit or push unless asked.
- When resuming, check this handoff against the current files and `git log` first; line numbers will move.
