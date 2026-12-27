---
title: Error catalogue
description: The exported sentinel errors afmpeg returns, and the error-handling convention.
date: 2026-06-26
tags: [explanation, errors]
authors: [Matt Cockayne <matt@phpboyscout.uk>]
---

# Error catalogue

afmpeg standardises on a single error library, [`cockroachdb/errors`](https://github.com/cockroachdb/errors),
for creation and wrapping, with user-facing hints where useful. Every **exported
sentinel error** (`var ErrX = errors.New(...)` in `pkg/`) is documented here; this is
enforced advisorily by `scripts/lint-docs-errors.sh` (the `just check` target), which
fails if a sentinel in `pkg/` is missing from this page.

## Sentinels

### `ErrNoModule`

Returned by `afmpeg.New` when no wasm module source is configured. The GPL
`ffmpeg.wasm` is never embedded (spec 0004 D-C), so one of `WithModuleRelease`,
`WithModuleURL`, `WithModuleFile`, `WithModuleBytes`, or `WithModuleFS` is
mandatory. Callers match with `errors.Is(err, afmpeg.ErrNoModule)`.

### `ErrChecksumMismatch`

Returned when a module's bytes do not match the expected SHA-256: either a
`WithModuleURL` + `WithSHA256` download, or a `WithModuleRelease` module or
`provenance.json` whose digest disagrees with the signed `checksums.txt`. The bytes
are rejected rather than executed. Callers match with
`errors.Is(err, afmpeg.ErrChecksumMismatch)`.

### `ErrProvenanceMismatch`

Returned by `WithModuleRelease` when a verified release's `provenance.json` does not
name the requested variant/profile; its signature and checksums are valid, but the
`variants` entry is absent or points at a different module file. The module is not
run. Callers match with `errors.Is(err, afmpeg.ErrProvenanceMismatch)`.

### `ErrScratchOutput`

Returned by the WebAssembly backend, before a job starts, when its output is under `/tmp`.
[`/tmp` is private to the job](../../reference/guest-filesystem.md#synthetic-locations) there and
discarded when it ends, so the job would report success and keep nothing. It covers an output's `Path`, a
frames job's `Path` and the `hls_segment_filename` option. Write to another path instead. The native
backend writes to `/tmp` in the filesystem you pass, so it doesn't return this.

### `ErrOutsideJobFolder`

Returned for a job on a folder opened with `OpenJobFolder`, when the job needed a file outside the folder,
whether a link leads there or the name itself does, such as `../other.mp4`. The message gives the name the job used, and never where the link points. If the engine
ran to its end, the `Result` from `Run` and `RunJob` still carries its log. A cancelled job has no log, and
its error matches both this and the context's error.

A refused output always fails the job. A refused input fails it only if the engine couldn't finish without
the file. [The guest filesystem](../../reference/guest-filesystem.md#a-folder-links-cant-lead-out-of) lists
what is refused.

### `ErrNotRegularFile`

Returned for a job on a folder opened with `OpenJobFolder`, when the job needed something in it that is
neither a file nor a folder: a named pipe, a socket or a device. A pipe is refused at once, whether or not
anything has its other end open. The message gives the name the job used. When it fails the job, and what
the `Result` holds, is the same as for [`ErrOutsideJobFolder`](#erroutsidejobfolder).

### `ErrResultTooLarge`

Returned by `Run`, `RunJob`, `Probe` and `Frames` when the engine's result passes the
`WithResultLimit` limit. Shortened JSON can't be parsed, so there is no `Result` to look at.

### `ErrOutputTooLarge`

Returned by `Run`, `RunJob` and `Frames` when a job writes more than the `WithOutputLimit`
limit. Whatever it had written stays in your filesystem.

## Convention

- A **non-zero ffmpeg exit is not a Go error by itself**: `Run` returns a `Result`
  carrying the exit code + stderr tail, and a nil error. Host-side failures (module
  instantiation, the vfs bridge, context cancellation) return a non-nil error. A consumer
  that prefers an error on failure inspects `Result.ExitCode` and wraps it with the
  stderr tail itself.
- Wrap, don't reformat: `errors.Wrap`/`Wrapf` to add context; reserve sentinels for
  conditions callers branch on.

## Errors that are not sentinels

Plenty of failures are unwrapped messages rather than matchable sentinels: an unknown variant or
profile, a module that will not compile, an engine too old for the job spec, a job spec whose
`Duration` and `End` conflict. Those are listed with their exact text and their cause in
[runtime options](../../reference/runtime-options.md#errors-new-can-return) and the
[command reference](../../reference/command.md#what-commandjobspec-rejects). Match on a sentinel
where one exists; treat the rest as messages for a human.
