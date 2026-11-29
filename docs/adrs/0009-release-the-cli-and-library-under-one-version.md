# 0009: Release the CLI and Library Under One Version

## Status

Accepted

## Context

dope ships as two parts that must agree. The Ard library holds the runtime side (`dope::decode_args`, `dope::require_json`, `live::serve`, ...), and the Go CLI generates `gen/rpc.ard`, which calls it. A CLI generating calls into a library of another release can fail to build or misbehave.

The CLI also links the Ard compiler as a Go library to read the app's types ([0003](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)), while `ard build` runs the separately installed `ard` binary. The two can differ. The compiler's `checker` and `air` packages carry no stability promise, and the compiler became importable as a Go module, `github.com/akonwi/ard/compiler`, in Ard 0.49.0.

Ard manifests have no version field, and path dependencies lock no version, so the library's version can't come from Ard's package metadata.

## Decision

### One dope version

The library and the CLI share one version: `current` in `version.ard`, readable from Ard as `dope/version::current`. A Go package at the repository root embeds `version.ard` and the library's `ard.toml`, and the CLI reads both from there, so neither value is repeated in Go.

`dope gen`, `build`, `dev`, and `export` resolve the app's dependencies and refuse to run when any dope library in them, direct or transitive, from Git or a path, has a different version or none. `dope new` adds the library at the tag `v<CLI version>` ([0011](./0011-scaffold-apps-with-dope-new.md)).

### A minimum Ard version

The library's `ard.toml` declares the oldest Ard it supports (`ard = ">= 0.49.0"` when this was decided). `build`, `dev`, `export`, and `new` run `ard version` on the installed `ard` (or `$DOPE_ARD`) and refuse an older one. Newer versions are allowed. A development build of Ard (`dev`) is accepted, as Ard's own check does.

### A pinned compiler

The CLI requires a released compiler module in `cmd/dope/go.mod` (`github.com/akonwi/ard/compiler v0.49.0` when this was decided), with no `replace`.

`dope version` prints the dope version and the Ard requirement.

## Consequences

- An app can't silently mix a CLI and a library from different releases; the error says which versions differ.
- Every release that changes generated code or the library's runtime API is one version for both.
- The installed `ard` may be newer than the compiler the CLI links. Moving the minimum, or the pinned compiler, is a dope release.
- dope versions follow the library's Git tags (`vX.Y.Z`). A tag must match `version.ard` at that commit.

## Related

- [docs/cli.md](../cli.md#versions-and-compatibility)
- [docs/internals.md](../internals.md)
- [0010: Pin Dram by Commit and Share One Dram Source](./0010-pin-dram-by-commit-and-share-one-dram-source.md)
