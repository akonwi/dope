# 0010: Pin Dram by Commit and Share One Dram Source

## Status

Accepted

## Context

dope's API and the code `dope gen` writes take Dram types: `dope::listen(app: &mut dram::App, ...)`, handlers with `dram::Request` and `&mut dram::Response`. The app creates the `dram::App` and passes it in, so the app and dope must use the same Dram package.

Ard identifies a dependency by its source (Ard ADR 0025). Two sources for Dram, such as a Git URL and a path checkout, or two different URLs, are two packages, and their `App` types don't match: switching an example's Dram to a path dependency made it fail to type-check (`&mut App` against dope's `&mut dram::App`). Ard keeps one commit per Git source in a project, so an app and dope that use the same source also use the same commit.

Dram has no release tags. Tagging Dram was considered, and the user chose to keep pinning a commit.

## Decision

- dope's `ard.toml` depends on Dram by Git URL and commit: `dram = { git = "https://github.com/akonwi/dram.git", commit = "..." }`. `ard.lock` is committed.
- Apps use the same Git source and commit as the dope release they use. `dope new` reads both from the `ard.toml` of the dope library it installs and runs `ard add` with them ([0011](./0011-scaffold-apps-with-dope-new.md)).
- The examples in this repository depend on dope by path (`../..`) and on Dram from the same Git source and commit as dope, not from a path checkout.
- Moving to a new Dram commit is a dope change that updates the root and every example together.

## Alternatives Considered

- **Tagging Dram and pinning a tag.** Considered; the commit pin was kept.
- **Path dependencies on a Dram checkout** for the examples. They make a second Dram package, which doesn't type-check against dope.

## Consequences

- An app gets the Dram features of the dope release it uses, and the documentation for that Dram commit applies.
- Upgrading Dram independently of dope isn't supported. Moving the app's Dram to another commit moves dope's too, to a commit that release wasn't tested with.
- Working on Dram and dope together means pushing Dram and moving dope's pin, rather than pointing dope at a local checkout.

## Related

- [docs/cli.md](../cli.md#adding-dope-to-an-existing-app)
- [0009: Release the CLI and Library Under One Version](./0009-release-the-cli-and-library-under-one-version.md)
- [Ard ADR 0025: Use a Lockfile-Backed Dependency Cache](https://github.com/akonwi/ard/blob/main/docs/adrs/0025-use-lockfile-backed-dependency-cache.md)
