# Changelog

## [v0.22.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.22.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.21.0...v0.22.0)

### Notes

- A folder opened with "OpenJobFolder" now refuses named pipes, sockets and devices as well as links that lead out. A job that needed one returns the new "ErrNotRegularFile". Jobs on any other filesystem behave as before.

### Features

- open only files and folders in a job folder ([e83daa9](https://gitlab.com/phpboyscout/afmpeg/-/commit/e83daa9d7a2efff933de0f2f094a86254cf20158))

## [v0.21.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.21.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.20.1...v0.21.0)

### Notes

- New "OpenJobFolder" opens a folder on disk for jobs and refuses any link in it that leads outside, for reading and for writing. Use it for a folder that other people's files go into. A job that needed a refused file returns "ErrOutsideJobFolder", and one that can finish without an input it was refused still succeeds. A refused output always fails the job. Jobs on any other filesystem behave as before.

### Features

- open a job folder that links can't lead out of ([a97b2cb](https://gitlab.com/phpboyscout/afmpeg/-/commit/a97b2cb8e39c225c610c8db1f1f4a623552852e5))

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing-openpgp to v0.3.0 ([d16df14](https://gitlab.com/phpboyscout/afmpeg/-/commit/d16df14d9ab128fb6f59f228c9e8e1a311b4582a))

## [v0.20.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.20.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.20.0...v0.20.1)

### Notes

- The message of the error from a failed download no longer includes the query, user name or password of an address. `errors.Is` still finds the cause of a failed connection or a cancelled download.

- On the native backend, a job that is cancelled or passes its deadline now returns the context's error, as on WebAssembly. It used to return a "Result" with a negative "ExitCode" and no error, so code that checks for that must check the error instead. Cancelling also stops anything the driver started. A driver that something else kills still returns a "Result", and its log now says by which signal. On macOS, Ctrl-C no longer reaches the driver, so handle the signal, cancel the context and wait for "Run" to return.

- A path, filter or option that contains a NUL character is now an error, which shows the value with the character escaped.

### Bug Fixes

- **fetch**: leave the full URL out of download errors ([373d2bb](https://gitlab.com/phpboyscout/afmpeg/-/commit/373d2bb470bee003c2436e8aa1e9f3eea249beac))
- **native**: end a job cleanly when something goes wrong around it ([b355ac9](https://gitlab.com/phpboyscout/afmpeg/-/commit/b355ac9fa543a959e18cdfd58448a48006b52051))
- refuse a NUL character in a job ([f6575fd](https://gitlab.com/phpboyscout/afmpeg/-/commit/f6575fd6ecd87fd9efa3af2fbea0fb18f1782844))

## [v0.20.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.20.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.19.3...v0.20.0)

### Notes

- "native.NewFromRelease" returns an error if its cache directory, or any directory on the way to it, belongs to another user or can be written by one. It does so before it downloads anything. A directory that root owns is accepted. Above the cache, so is a sticky one, such as "/tmp", and one open only to its owner's private group. The message names the directory. To fix it, set "XDG_CACHE_HOME" to a directory of your own. If you can't, as in some containers, and you trust every user who can write there, pass "afmpeg.WithReleaseSharedDriverCache()", which is off by default.

- The native driver no longer receives your process's whole environment. It gets variables starting "AFMPEG_", "LD_" or "MALLOC_", and "GLIBC_TUNABLES", "TZ" and "TZDIR". Use "native.WithInheritedEnv" to pass others by name.

- One job can now write at most 64 GiB, and returns "ErrOutputTooLarge" past that. "WithOutputLimit" changes the limit, and should be set below your free memory if jobs write to an in-memory filesystem. On the native backend a job can also hold at most 256 files open at once, which "native.WithSessionLimit" changes. "Configure" applies native options to a backend that came from "native.NewFromRelease".

- "Result.Stderr" now holds at most 1 MiB. A longer log keeps its start and its end, with a line between them saying how much was dropped. "WithLogLimit" changes the limit, and "WithLogLimit(0)" removes it. A result over 64 MiB returns "ErrResultTooLarge", which "WithResultLimit" changes the same way.

- On the WebAssembly backend, a job whose output is under "/tmp" now returns "ErrScratchOutput" before it starts. It used to report success and discard the file. The native backend still writes to "/tmp" in the filesystem you pass.

### Features

- **native**: give the driver only the environment it needs ([57bb937](https://gitlab.com/phpboyscout/afmpeg/-/commit/57bb937ed035e84d1890447d26302258d9b1aed7))
- bound how much of the host one job can use ([ce99bb6](https://gitlab.com/phpboyscout/afmpeg/-/commit/ce99bb691152d5ca7f56f4886052c78d00d234e7))
- bound the log and result a job can return ([51d3b3a](https://gitlab.com/phpboyscout/afmpeg/-/commit/51d3b3ae9210da11db1fa1d66fcb2d2c80005cdd))

### Bug Fixes

- **deps**: update go modules ([3bd8e92](https://gitlab.com/phpboyscout/afmpeg/-/commit/3bd8e92294ee71053612d50cd4f02eb403a4edb6))
- **native**: refuse a driver cache that another user controls ([7ab4bf9](https://gitlab.com/phpboyscout/afmpeg/-/commit/7ab4bf9e3b2192b687f24f97b2d62029790388c9))
- refuse a WebAssembly job whose output would be thrown away ([e00215d](https://gitlab.com/phpboyscout/afmpeg/-/commit/e00215d418a6fa83a3c540b7781b6cac4cffbada))
- **fetch**: don't cache a download that isn't a module ([4b6e422](https://gitlab.com/phpboyscout/afmpeg/-/commit/4b6e422fe40f9cebb5db6a2c604241dde45a8469))
- **native**: let callers that start together all run the driver ([918d4f7](https://gitlab.com/phpboyscout/afmpeg/-/commit/918d4f7355b9b87ce39aad26e711289703061124))

## [v0.19.3](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.19.3)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.19.2...v0.19.3)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing-openpgp to v0.2.1 ([c75036e](https://gitlab.com/phpboyscout/afmpeg/-/commit/c75036e1fee651fe6e5f34e6b45850a8b5a9d24f))

## [v0.19.2](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.19.2)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.19.1...v0.19.2)

### Bug Fixes

- **fetch**: write the module cache owner-only ([345cd08](https://gitlab.com/phpboyscout/afmpeg/-/commit/345cd080fdccdf66499b98e95367ef4d11a08ed4))

## [v0.19.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.19.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.19.0...v0.19.1)

### Bug Fixes

- **deps**: update module golang.org/x/image to v0.49.0 ([80bbef8](https://gitlab.com/phpboyscout/afmpeg/-/commit/80bbef8dd52bf3f272168e3ef1df909f6ce7eeff))

## [v0.19.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.19.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.18.0...v0.19.0)

### Notes

- Signature errors from WithModuleRelease, FetchReleaseAsset and native.NewFromRelease now come from gitlab.com/phpboyscout/go/signing-openpgp/verify. Match ErrSignatureInvalid and ErrKeyResolverMismatch there, or require go/signing v0.16.0 or later, whose errors alias them; against an earlier go/signing, errors.Is no longer matches. Verification is also stricter: a user ID packet in the signature is refused, and every signature packet must use SHA-256, SHA-384, SHA-512, SHA3-256 or SHA3-512, so a SHA-224 signature is now refused.

- `Output.FrameRate` (and `FrameRate(rate)`) holds an output at a constant frame rate with the audio kept in sync. This release emits job-spec vocabulary v11, so it needs ffmpeg-wasi `n9.0.1-10` or later: `New` refuses an older engine, so move any pinned `WithModuleRelease` or `native.NewFromRelease` tag to `n9.0.1-10`.

### Features

- **command**: set a constant output frame rate with Output.FrameRate ([4f779f8](https://gitlab.com/phpboyscout/afmpeg/-/commit/4f779f89134e3895e971da92851216975e34cdfa))

### Bug Fixes

- **deps**: update module github.com/spf13/afero to v1.16.1 ([19abc0f](https://gitlab.com/phpboyscout/afmpeg/-/commit/19abc0f399ed49878967a25d0c476f1f9c7b6b75))
- **deps**: update go modules ([c601e8b](https://gitlab.com/phpboyscout/afmpeg/-/commit/c601e8b30fe42ca323651cd7ec736391ea2d807c))
- **deps**: verify with go/signing-openpgp, which go/signing v0.16 points to ([810a9c4](https://gitlab.com/phpboyscout/afmpeg/-/commit/810a9c4422380cf3c597167853235bafefbbcb13))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.16.0 ([f08fc7b](https://gitlab.com/phpboyscout/afmpeg/-/commit/f08fc7b72b2dd6d218385db5c7c714188d1fc58d))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.15.2 ([b5c74fd](https://gitlab.com/phpboyscout/afmpeg/-/commit/b5c74fde2b433e21078a2649878c04de2618f686))

## [v0.18.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.18.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.17.0...v0.18.0)

### Notes

- The native backend now also warns, once, when the driver doesn't report whether it was sandboxed, as a driver older than the sandbox doesn't. Treat such runs as unconfined; `Sandbox.Confined()` already reports them as not confined.

### Features

- **native**: warn when the driver doesn't report its sandbox state ([b86027e](https://gitlab.com/phpboyscout/afmpeg/-/commit/b86027effe973f7572fa5af333b142928e80e6da))

### Bug Fixes

- **native**: word the unknown-state warning for a driver never asked ([0156af4](https://gitlab.com/phpboyscout/afmpeg/-/commit/0156af449faa87d534893243a7315a2682f1e9f2))

### Performance Improvements

- **native**: back off a sandbox query that keeps failing ([18d73f6](https://gitlab.com/phpboyscout/afmpeg/-/commit/18d73f61ccd504781e01af6e58d71eb36ac61963))

## [v0.17.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.17.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.6...v0.17.0)

### Notes

- The native backend now reports whether the driver was sandboxed: `Backend.Sandbox(ctx)` before a job, and a `Sandbox` field on `Result`, `Probe` and `FramesResult` after each one. On a host without Landlock the driver still runs, but unconfined, and afmpeg logs a warning the first time it happens. If your code must not let a job read host disk, check `Sandbox.Confined()` and act on it, because afmpeg will not stop the job for you.

### Features

- **native**: report the driver's sandbox state, and warn when it ran unconfined ([6c6ec6b](https://gitlab.com/phpboyscout/afmpeg/-/commit/6c6ec6b02dccebe67f0199ea0d385ba2810ccd0a))
- **afmpeg**: say what confinement each run had, in Result.Sandbox ([91eae6c](https://gitlab.com/phpboyscout/afmpeg/-/commit/91eae6c70b2b8094231c1116a765b0f630cad4af))

## [v0.16.6](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.6)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.5...v0.16.6)

### Bug Fixes

- **deps**: update go modules ([5e75844](https://gitlab.com/phpboyscout/afmpeg/-/commit/5e75844062340cfd26065cce729598711685f42a))

## [v0.16.5](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.5)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.4...v0.16.5)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.15.0 ([53d3d42](https://gitlab.com/phpboyscout/afmpeg/-/commit/53d3d42a09ffbfc4158bcc0ec0542120dfca14b3))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.13.0 ([eac1298](https://gitlab.com/phpboyscout/afmpeg/-/commit/eac1298fa5fa5c23a118ba7e6e8246779bf301d3))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.12.0 ([a3fab27](https://gitlab.com/phpboyscout/afmpeg/-/commit/a3fab27402de23109d65d5c8c98adea149cd83af))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.11.4 ([6b35b99](https://gitlab.com/phpboyscout/afmpeg/-/commit/6b35b991ce1602fead40ce8cdd7235bbd6fca332))
- **deps**: update go modules ([20fcebf](https://gitlab.com/phpboyscout/afmpeg/-/commit/20fcebf819f314ff2bef7ba83db5b0891c87535d))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.11.3 ([94610d3](https://gitlab.com/phpboyscout/afmpeg/-/commit/94610d3dd1e9bd7e2fe2cff133302316b3f8d771))

## [v0.16.4](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.4)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.3...v0.16.4)

### Bug Fixes

- **deps**: take go/signing v0.11.2 ([e8d67c1](https://gitlab.com/phpboyscout/afmpeg/-/commit/e8d67c154ac4c3a721e938d36caf309a40a84c2a))
- **deps**: update phpboyscout modules ([623d9ef](https://gitlab.com/phpboyscout/afmpeg/-/commit/623d9ef3e1968b50f8be1996cd0d61342066805e))

## [v0.16.3](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.3)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.2...v0.16.3)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.11.0 ([85b3baf](https://gitlab.com/phpboyscout/afmpeg/-/commit/85b3baf09bdd98a81fa945e9f0ee651aa84ea3b8))

## [v0.16.2](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.2)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.1...v0.16.2)

### Notes

- WithModuleRelease and native.NewFromRelease now refuse a release whose signed provenance names a different tag from the one requested, returning ErrProvenanceMismatch. This applies to WithReleaseBundleDir too, so an offline bundle must be loaded under its own tag.

- Download errors from WithModuleURL, WithModuleRelease and native.NewFromRelease now name the URL that failed (query string removed), for example `afmpeg: download https://pkg.phpboyscout.uk/ffmpeg-wasi/n9.0.1-8/checksums.txt: unexpected status 404 Not Found`, instead of always saying `afmpeg: download module`. Code matching on the old text needs updating.

- WithModuleRelease and native.NewFromRelease now fetch from https://pkg.phpboyscout.uk/ffmpeg-wasi by default. It holds every engine release; the GitLab package registry stopped at n9.0.1-6, so engines from n9.0.1-8 onward could not be loaded without WithReleaseBaseURL.

- Releases are announced to the estate's release feed and to Discord.

### Bug Fixes

- **deps**: take signing@v0.10.1 ([9566486](https://gitlab.com/phpboyscout/afmpeg/-/commit/9566486ce8cc1a9418af2bc9847e988a82f1b3da))
- **release**: bind a verified release to the tag that was requested ([06b5054](https://gitlab.com/phpboyscout/afmpeg/-/commit/06b5054ec17a24b0229664282860eb0fa7df52c1))
- **fetch**: name the file that failed to download ([db1f5f8](https://gitlab.com/phpboyscout/afmpeg/-/commit/db1f5f853ff6496cf5cab6179789c56cc275acd8))
- **release**: fetch engine releases from the release store ([f370cb7](https://gitlab.com/phpboyscout/afmpeg/-/commit/f370cb76256529f3e6e9e2f2f258dd667e0d37e7))
- **deps**: update module golang.org/x/image to v0.47.0 ([93f6822](https://gitlab.com/phpboyscout/afmpeg/-/commit/93f6822aee4fda9b80657e97946a89f21484f24e))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.10.0 ([f37e716](https://gitlab.com/phpboyscout/afmpeg/-/commit/f37e716417d2c4931549ab739107ffb9f502986f))

## [v0.16.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.16.0...v0.16.1)

### Bug Fixes

- **deps**: update module golang.org/x/image to v0.46.0 ([43c0b59](https://gitlab.com/phpboyscout/afmpeg/-/commit/43c0b59ee5b9c727ee3bf87c9656cb22ec5d1997))
- **deps**: update go modules ([a637898](https://gitlab.com/phpboyscout/afmpeg/-/commit/a6378986495d74643064e96f967a9976bee8a789))

### Performance Improvements

- **ci**: read the coverage profile go-test already produced ([fa9a0c6](https://gitlab.com/phpboyscout/afmpeg/-/commit/fa9a0c63ebd7bb10737d48ba566350d2555a81e1))

## [v0.16.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.16.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.15.1...v0.16.0)

### Features

- **command**: address an encoder option to one encoder ([94615c7](https://gitlab.com/phpboyscout/afmpeg/-/commit/94615c703c24b3b46f9fb1b496fae81661710239))

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.8.1 ([9bdc5e4](https://gitlab.com/phpboyscout/afmpeg/-/commit/9bdc5e4e41dec4f7e044fd27f3986ca84366b7b9))

## [v0.15.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.15.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.15.0...v0.15.1)

### Bug Fixes

- **ci**: stop the coverage gate passing without measuring anything ([860dc15](https://gitlab.com/phpboyscout/afmpeg/-/commit/860dc158af1a16e7d166eb73e4f322a999c10c14))

## [v0.15.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.15.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.14.0...v0.15.0)

### Features

- **native**: serve IPC protocol v2 — Move, Exists, and a Read that can fail ([c4e5e7b](https://gitlab.com/phpboyscout/afmpeg/-/commit/c4e5e7b673233baa0bc57e7a707011072622c114))

### Bug Fixes

- **native**: split serveConn, and cover the frames v2 added ([23eb87e](https://gitlab.com/phpboyscout/afmpeg/-/commit/23eb87e5f6cef2dbb59508672d88ab3c8322868b))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.8.0 ([f18cb6e](https://gitlab.com/phpboyscout/afmpeg/-/commit/f18cb6ef30488b4610fc9ad2073d0777f6528298))
- **deps**: update module gitlab.com/phpboyscout/go/errors to v0.3.0 ([404be5a](https://gitlab.com/phpboyscout/afmpeg/-/commit/404be5a1207bc0257bf36e5efdb11824ed7dac4c))

## [v0.14.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.14.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.13.2...v0.14.0)

### Features

- **ci**: announce releases to Discord ([277572a](https://gitlab.com/phpboyscout/afmpeg/-/commit/277572a8352c549ca9e71dbe17d8b5ac91b10d39))

### Bug Fixes

- **deps**: update module golang.org/x/image to v0.45.0 [security] ([3e09450](https://gitlab.com/phpboyscout/afmpeg/-/commit/3e09450826fb6d690097e77565f6a0dc150a1121))
- **deps**: require go 1.26.6 for the stdlib advisories ([98d8a20](https://gitlab.com/phpboyscout/afmpeg/-/commit/98d8a20b841d2cbcc53f1148654b1baf730d6218))
- **ci**: bump the cicd components to v0.36.0 for Go 1.26.6 ([21a1165](https://gitlab.com/phpboyscout/afmpeg/-/commit/21a11656713bb1516411aca9426f8a974255f76f))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.6.2 ([358ee91](https://gitlab.com/phpboyscout/afmpeg/-/commit/358ee910424ac4ea8579e8e59361d82feaaec065))

## [v0.13.2](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.13.2)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.13.1...v0.13.2)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/errors to v0.2.0 ([7ff1c9c](https://gitlab.com/phpboyscout/afmpeg/-/commit/7ff1c9cd799a3fa4d16cc7a623400f6f70c3491a))

## [v0.13.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.13.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.13.0...v0.13.1)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.6.1 ([2da34d7](https://gitlab.com/phpboyscout/afmpeg/-/commit/2da34d75ce1fda9b8c79e9f0cf26ccc86c5fc707))

## [v0.13.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.13.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.12.0...v0.13.0)

### Features

- adopt gitlab.com/phpboyscout/go/errors ([bb9b94d](https://gitlab.com/phpboyscout/afmpeg/-/commit/bb9b94d1cc1bc400aa50760235fb74169856441f))
- **progress**: prefer engine-derived Fraction over saturated byte ratio ([fce4b6c](https://gitlab.com/phpboyscout/afmpeg/-/commit/fce4b6c9e0f35ef103f302dd84df4094d2c1e37a))

### Bug Fixes

- **deps**: update module github.com/cucumber/godog to v0.16.0 ([f875646](https://gitlab.com/phpboyscout/afmpeg/-/commit/f875646093d1219377732b2aa6f0dceaafd3329a))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.5.0 ([1690781](https://gitlab.com/phpboyscout/afmpeg/-/commit/1690781009c5d4c11a7499195115d0f942aabb65))
- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.4.0 ([0e81328](https://gitlab.com/phpboyscout/afmpeg/-/commit/0e81328f65a72fd2a33516eb03294f1aeaa6782f))

## [v0.12.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.12.0)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.11.2...v0.12.0)

### Features

- **keys**: rotate trust anchors to the v2 dual-trust set ([607d747](https://gitlab.com/phpboyscout/afmpeg/-/commit/607d747137034eca0174d70457f2cba3fba7e297))

## [v0.11.2](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.11.2)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.11.1...v0.11.2)

### Bug Fixes

- **deps**: update module gitlab.com/phpboyscout/go/signing to v0.2.2 ([68b60c3](https://gitlab.com/phpboyscout/afmpeg/-/commit/68b60c3f04e0e8be2e51d13ea01f78bbd113ef4a))

## [v0.11.1](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.11.1)

[Compare to previous version](https://gitlab.com/phpboyscout/afmpeg/-/compare/v0.11.0...v0.11.1)

### Bug Fixes

- guard workflow dedup rule so release tag pipelines fire ([1da6211](https://gitlab.com/phpboyscout/afmpeg/-/commit/1da62117bb849dcb17a655469edb1deed05f36ac))

## [v0.11.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.11.0)

### Features

- **progress**: surface engine progress over /dev/afmpeg-progress (0032 phase B)

### Bug Fixes

- **deps**: update gomod-weekly

## [v0.10.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.10.0)

### Features

- **afmpeg**: live job progress via WithProgress (spec 0031 phase A)

## [v0.9.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.9.0)

### Features

- ProcessResult.Analysis — structured analysis-filter output

## [v0.8.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.8.0)

### Features

- ProfileFull — native.NewFromRelease selects the full (HEVC/AV1) driver
- native.NewFromRelease honours WithReleaseProfile (intermediate driver)
- native.NewFromRelease — certified native driver acquisition (0028)
- native backend IPC host (pkg/afmpeg/native, 0028 Unit 3)
- export the Backend seam + WithBackend option (0028 Unit 2)

## [v0.7.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.7.0)

### Features

- certified acquisition of the intermediate profile

### Bug Fixes

- list all five module options in the ErrNoModule message

## [v0.6.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.6.0)

### Features

- **0019**: subtitle streams — Output.SubtitleCodec + round-trips
- **0019**: text/subtitle burn-in tests + meson toolchain spec (0029)
- **0020**: metadata & chapters — Probe/Output model + round-trip
- **0021**: frames op — typed FrameJob emitter + Runtime.Frames

### Bug Fixes

- review hardening — context-aware Run, safe Close, ProbeInput, validation

## [v0.5.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.5.0)

### Features

- **0018**: LGPL external encoders — round-trip tests + EH runtime feature
- **afmpeg**: container muxer selection & format options (spec 0015)
- **afmpeg**: input options, forced formats & indexed selection (spec 0024)
- **afmpeg**: seeking & time ranges vocabulary (spec 0014)
- **afmpeg**: stream copy, bitstream filters & concat vocabulary (spec 0013)
- **afmpeg**: gate the job-spec vocabulary version with a New() preflight
- **afmpeg**: cap guest memory and bound invocation time (spec 0027)
- **afmpeg**: WKD cross-check on certified release verification (spec 0011)
- **afmpeg**: verify releases via gitlab.com/phpboyscout/signing (OpenPGP)
- **afmpeg**: WithModuleRelease — signed, verified release acquisition (0010)

### Bug Fixes

- **vfs**: serve /dev/urandom so entropy-seeded muxers don't hang

## [v0.4.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.4.0)

### Features

- **afmpeg**: job-spec only — fix Probe transport, remove the CLI path

## [v0.3.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.3.0)

### Features

- **afmpeg**: Command.JobSpec() — generic ffmpeg-wasi job-spec emitter
- **afmpeg**: expose Result.Stdout + validate the ffmpeg-wasi seam
- **afmpeg**: WithModuleURL — download + cache the wasm module

### Bug Fixes

- **afmpeg**: probe via `ffmpeg -i` stderr, not ffprobe args

## [v0.2.0](https://gitlab.com/phpboyscout/afmpeg/-/releases/v0.2.0)

### Features

- **afmpeg**: load real ffmpeg.wasm — env setjmp/longjmp + core features
- **afmpeg**: general ffmpeg command builder (spec 0005)
- **afmpeg**: runtime New/Run/Probe over the vfs bridge (spec 0004)
- **vfs**: afero ↔ wazero sys.FS bridge (spec 0003)

### Bug Fixes

- **ci**: add the pinned docs toolchain lock file
