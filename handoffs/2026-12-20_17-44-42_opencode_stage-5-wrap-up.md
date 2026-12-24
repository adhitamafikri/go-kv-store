# Handoff — Stage 5 complete; prepare Stage 6

> Historical checkpoint. Context note added 2026-12-22: Stage 6 rotation and
> segment extraction have since been implemented. Recovery is now
> `Recover(*Engine) (*Engine, error)` using `Segment.Scan`; only the active
> segment is truncated. See [current reference](../docs/stage-06-segments.md).
> Git state and verification below remain the original checkpoint's history.

- **Written:** 2026-12-20T17:44:42+07:00
- **Harness:** opencode; primary mentor session: “Course phase goals”.
- **Git:** `main`, aligned with `origin/main`; latest commit `5f16e0e` — standardize error context and wrapping.

## Verified current state

- Stage 5 implements CRC32, valid-prefix recovery, length checks before allocation, truncation, and writes surviving another restart. Recovery rebuilds the index in one pass.
- Format: `[CRC:4][kind:1][keyLen:4][valueLen:4][key][value]`; CRC covers everything after its field.
- `internal/record/record.go`: new `Header` and `ParseHeader`; lengths stay `uint32`, derived boundaries/size use `uint64`. Both `Decode` and `internal/engine/engine.go` reuse it. Parser errors are checked and wrapped using the actual `err`.
- Developer learned `%w` preserves error identity, `errors.Is` searches wrapped sentinels, and successful `Truncate(offset)` makes offset the recovered size.
- Error cleanup committed: package/operation context, `%w` last. `ErrCorrupt` classification remains unchanged.

## Work not committed

- Modified: `AGENTS.md` (handoff conventions), `NOTES.md` (post-course review checklist), `internal/record/record.go`, `internal/engine/engine.go` (header-parser refactor).
- Untracked: `handoffs/`, including the earlier Claude review and this file.
- No commit/push requested for this handoff. Preserve all user/reviewer work.

## Verification run for this handoff

- `go test -count=1 ./...`: all 34 tests passed.
- `go vet ./...`: clean.
- `gofmt -l internal/record/record.go internal/engine/engine.go`: no output.
- Direct `ParseHeader` tests do **not** exist; developer explicitly deferred valid/short/max-length cases. Full course not freshly fetched for this handoff; use verified objectives in `AGENTS.md`, then recheck artifact/tests for Stage 6 details.

## Deferred / next

- Post-course decisions are in `NOTES.md`: unknown-kind compatibility vs truncation, Sync/durability, failed-appends within a session (Put and Delete), closed-DB contract, allocation caps. Not missing Stage 5 requirements.
- Next small step: read Stage 6 requirements/tests before coding. Verified summary: rotate before exceeding `MaxFileSize`, allow oversized records in empty segments, identify segments in index entries, lexically ordered filenames, default zero size, and truncate only the newest segment during recovery. Extract per-file operations into `internal/segment`; engine owns segment set.
- Existing recovery truncates its supplied file; do not apply it unchanged to every segment.
- No known Stage 5 blocker; passing tests are not a production durability guarantee.

## Workflow

Hints first, concise steps. Do not edit Go code/tests unless plainly asked. This handoff is context, not implementation authorization. On resume, verify Git/files against this checkpoint. Do not commit or push unless requested.
