---
title: The guest filesystem
description: "What the engine sees: how paths resolve, which locations are synthetic, which syscalls are supported, and what the bridge does not implement."
date: 2026-08-02
tags: [reference, vfs, filesystem, paths]
authors: [Matt Cockayne <matt@phpboyscout.uk>]
---

# The guest filesystem

Every path in a job spec is resolved by afmpeg's filesystem bridge, not by the host operating
system. This page is the contract: what resolves where, which locations are synthetic, and which
operations are simply not implemented. It describes the default WebAssembly backend; the native one
[treats some paths differently](#how-the-native-backend-differs).

Why it is built this way is in [the vfs bridge](../explanation/components/vfs-bridge.md).

## How a path resolves

The `afero.Fs` you pass to `Run`/`RunJob`/`Probe`/`Frames` is mounted at the guest's root.

- **Relative and absolute paths are the same path.** Every name is cleaned to an absolute form
  before it is matched or resolved, so `in/clip.mp4`, `./in/clip.mp4` and `/in/clip.mp4` all
  reach the same file.
- **Everything resolves against your filesystem**, except the synthetic locations below.
- **The host filesystem is never touched.** The bridge calls methods on the injected `afero.Fs`
  and nothing else. There is no `os` call and no preopened host directory. With a `MemMapFs`,
  a guest write resolves entirely in RAM.
- **Directories are not created for you.** Your filesystem's own semantics apply; `MemMapFs`
  creates parents implicitly, `OsFs` does not.
- **A path that climbs above the root is refused**: `../clip.mp4` fails to open.

## How the native backend differs

The native backend hands each name to your `afero.Fs` as the job wrote it, with no cleaning and no
synthetic locations. What a name can reach is up to the filesystem you pass:

| You pass | Name in the job | WebAssembly | Native |
|---|---|---|---|
| a job folder, `NewBasePathFs(NewOsFs(), "/srv/job")` | `clip.mp4` or `/clip.mp4` | the file in the folder | the same |
| | `../other.mp4`, or a full path outside | refused | refused |
| the whole disk, `NewOsFs()` | `/home/me/clip.mp4` | refused | **opens that file** |
| | `../other.mp4` | refused | **opens the file above your working directory** |
| any | an output under `/tmp` | refused, because it would be discarded | written to `/tmp` in your filesystem |

!!! warning "Don't give the whole disk to a job whose names come from someone else"
    A native job given `afero.NewOsFs()` can reach any file your process can, by its full path or
    with `../`. A service that takes file names from strangers should pass only that job's folder:
    `afero.NewBasePathFs(afero.NewOsFs(), jobDir)`, or a [job folder](#a-folder-links-cant-lead-out-of) if
    the files come from strangers too.

To use full paths on both backends, pass `afero.NewBasePathFs(afero.NewOsFs(), "/")`. That is still the
whole disk, so the warning applies. A path under `/tmp` is the exception: on the WebAssembly backend
it is always the job's own private `/tmp`, never the machine's.

### Links on a disk filesystem

A job can't create a link or ask whether a name is one, but the filesystem you pass may follow it. Both
`afero.OsFs` and `afero.BasePathFs` over it do, on both backends:

- An input that is a link reads the file it points to, in or out of the job folder.
- An output that is a link is written to the file it points to, if the engine writes that format in
  place. An HLS playlist is written under a temporary name and renamed, so it replaces the link and
  the file the link pointed to doesn't change.
- A linked folder in the middle of a path is followed too.

So `BasePathFs` decides what a **name** can reach, not what a link can. If other people's files go into
the folder, open it as a [job folder](#a-folder-links-cant-lead-out-of) instead. An in-memory filesystem,
`afero.NewMemMapFs()`, has no links.

### Pipes on a disk filesystem

`OsFs` and `BasePathFs` open a named pipe like any other file, so a job can read from one. Opening it waits
until something opens the other end, and a deadline on the context doesn't end that wait. Pass a job a pipe
only if you know something is using the other end. A [job folder](#a-folder-links-cant-lead-out-of) refuses
pipes.

### A folder links can't lead out of

`OpenJobFolder` opens a folder on disk and refuses any link in it that leads somewhere else, on both
backends. It also refuses anything that isn't a file or a folder. Use it for a folder that other people's files go into, such as an unpacked archive:

```go
folder, err := afmpeg.OpenJobFolder("/srv/job")
if err != nil {
	return err
}
defer folder.Close()

result, err := runtime.RunJob(ctx, folder, job)
```

| In the job folder | Reading it | Writing to it |
|---|---|---|
| a file | works | works |
| a relative link to something inside the folder | works | works |
| a relative link that leads out | refused | refused, and nothing is created there |
| a link written as a full path, even one that points back inside | refused | refused |
| a linked folder that leads out, in the middle of a path | refused | refused |
| a name that leads out, such as `../other.mp4` | refused | refused |
| a named pipe, a socket or a device | refused | refused |

An output that the engine renames into place, such as an HLS playlist, replaces a link of that name with
a file in the folder.

!!! warning "A job can succeed without a file that was refused"
    If the engine can finish without the file, the job succeeds and nothing tells you about the
    refusal. For example, an image sequence ends at the first image that can't be opened, so the output is
    shorter.

A job fails if a file it writes was refused, whatever the engine reports, or if it failed after any file was
refused. The error is [`ErrNotRegularFile`](../explanation/components/errors.md#errnotregularfile) for a
pipe, a socket or a device, and
[`ErrOutsideJobFolder`](../explanation/components/errors.md#erroutsidejobfolder) for the rest. A job
on a folder that is already closed fails with an error that matches `os.ErrClosed`.

To tell whether a name was refused, the WebAssembly backend calls `Stat` with any `../` name a job uses, on
whatever filesystem you pass. The answer changes nothing unless a job folder refuses the name.

A job folder doesn't protect against:

- **Hard links.** A hard link is the file itself under another name, so nothing can tell that it also has
  a name outside. Whatever unpacks an archive should refuse hard links to files outside it.
- **Another disk or folder mounted inside the job folder.** Its files count as inside.
- **What is in the files.** A damaged or hostile media file is the engine's concern.
- **Other jobs and programs.** Anything else on the machine can still write to the folder, and the folder
  has no size limit. [`WithOutputLimit`](runtime-options.md#output-withoutputlimit) sets one for a job.

## Synthetic locations

The WebAssembly backend serves these itself. The native backend has none of them.

| Path | Backed by | Present |
|---|---|---|
| `/tmp` (and everything under it) | a separate, private in-memory filesystem | always |
| `/dev/null` | a discard sink: writes succeed and vanish, reads report EOF | always |
| `/dev/urandom` | the host's `crypto/rand` | always |
| `/dev/random` | the same source as `/dev/urandom`, non-blocking | always |
| `/dev/afmpeg-progress` | a write-only device feeding the progress reporter | **only while `WithProgress` is active** |

Consequences worth knowing before you go looking for a file:

- **Guest scratch writes do not appear in your filesystem, and you cannot read them back.**
  `/tmp` is isolated on purpose, so a muxer's temporary file cannot collide with your output,
  but a fresh in-memory filesystem is created for each invocation and there is no public option to
  supply your own or to inspect it afterwards. Anything you need to keep must be written to a
  path outside `/tmp`. A job whose output is under it is refused with
  [`ErrScratchOutput`](../explanation/components/errors.md#errscratchoutput).
- **A file you place at `/dev/null`, `/dev/urandom` or `/dev/random` is unreachable.** The
  overlay always wins.
- **`/dev/afmpeg-progress` is conditional**, which is what stops it shadowing a real file: with
  no progress channel attached, the path resolves against your filesystem like any other name.
- **`/dev/urandom` is load-bearing, not a convenience.** Without it the Matroska muxer hangs
  forever during initialisation. It is served unconditionally for that reason.

## Supported operations

| Operation | Behaviour |
|---|---|
| open | Access mode plus `O_APPEND`, `O_CREAT`, `O_EXCL`, `O_TRUNC`, `O_SYNC`. `O_DIRECTORY`, `O_NOFOLLOW`, `O_NONBLOCK`, `O_DSYNC` and `O_RSYNC` have no afero equivalent and are dropped. |
| read / write | At the current offset. A zero-length request short-circuits to `(0, nil)`. |
| pread / pwrite | At an absolute offset, leaving the file offset alone. This is the path the MP4 muxer uses to patch the `moov` atom under `+faststart`. |
| seek | All three whences; anything else is `EINVAL`. Backward seek on a file open for writing is supported and tested, because it is the case the whole design turns on. |
| truncate | Resizes the file. |
| sync / datasync | Both map to the afero file's `Sync`; afero has no data-only flush. |
| stat / lstat | Identical: both describe the file a link points to, never the link. |
| mkdir, rename, unlink, rmdir | POSIX-faithful: unlinking a directory is `EISDIR`, rmdir on a non-directory is `ENOTDIR`. |

Two conventions the guest depends on:

- **EOF is `n == 0` with no error**, matching POSIX `read` rather than Go's `io.EOF`.
- **Errors are mapped to real errnos.** An afero `*os.PathError` becomes the `ENOENT`, `EEXIST`
  or `EISDIR` the guest would see on a real filesystem, so libav's error handling behaves
  normally.

## What is not implemented

These return `ENOSYS` to the guest:

| Operation | Consequence |
|---|---|
| `chmod` | Permission changes are ignored; the modes on your `afero.Fs` are whatever you set. |
| `link`, `symlink`, `readlink` | A job can't create or read a link. One already on disk is [followed](#links-on-a-disk-filesystem). |
| `utimens` | Timestamps cannot be set. |

There is also no networking of any kind. See [Limitations](limitations.md#what-afmpeg-cannot-do-at-all).

## Metadata the bridge cannot report faithfully

`stat` is synthesised from an `fs.FileInfo`, which does not carry everything a real one does:

| Field | Reported as |
|---|---|
| link count | always `1`, the POSIX minimum; afero backends do not track links |
| inode number | always `0` |
| access, modification and change time | all three mirror the modification time |

Nothing in libav depends on these, but a consumer inspecting them should not read meaning into
them.

## Renaming across the `/tmp` boundary

A rename resolves **both** names against the backend the *source* path belongs to. Within your
filesystem, or within `/tmp`, that is exactly right. A rename from `/tmp` to one of your paths
(or the reverse) is not a move between the two filesystems and will not put the file where the
name suggests. Nothing afmpeg emits does this; it is worth knowing if you drive the engine with
a hand-written job spec.

## See also

- [The vfs bridge](../explanation/components/vfs-bridge.md): why it works this way
- [Run over an in-memory filesystem](../how-to/run-in-memory.md)
- [Limitations](limitations.md)
