# 0011: Scaffold Apps with `dope new`

## Status

Accepted

## Context

Starting an app by hand takes several steps that are easy to get wrong: an `ard.toml` with the dope release that matches the CLI ([0009](./0009-release-the-cli-and-library-under-one-version.md)), Dram at the same source and commit as that release ([0010](./0010-pin-dram-by-commit-and-share-one-dram-source.md)), an entry point that registers the generated RPC layer and serves `public/`, a `tsconfig.json` that maps `/_dope/rpc.js` to the generated types, and a `.gitignore` for generated output.

## Decision

`dope new <dir> [--name NAME] [--local DOPE-DIR] [--no-git]` creates an app from one template, embedded in the CLI (`cmd/dope/templates/app`).

- **Target.** `<dir>` must be missing or empty.
- **Name.** The Ard package name is the directory's name with `-` as `_`, or `--name`. It must be a valid lowercase identifier and not `dope`, `dram`, or `ard`.
- **Template.** A counter app showing both styles: a Datastar page kept live with `live::stream`, an rpc module with a `live::Watch` subscription, and a type-checked browser script using the generated client, plus `tsconfig.json`, `.gitignore`, and a README. Generated Ard is run through Ard's formatter.
- **Dependencies.** `ard add github.com/akonwi/dope@v<CLI version>`, then `ard add` of the Dram source and commit from that dope's `ard.toml`, so `ard.toml` and `ard.lock` match the CLI. The Ard requirement comes from the same manifest.
- **`--local DOPE-DIR`** depends on a dope checkout by path instead of the tag, for working on dope itself or on an untagged version. Its version must match the CLI, and its Dram pin and Ard requirement apply.
- **Generation.** `dope gen` runs once, so the app builds and editors see the generated types.
- **Git.** `git init` without a commit, skipped with `--no-git`, inside an existing work tree, or when `git` isn't installed.
- **All or nothing.** The app is assembled in a temporary sibling directory and renamed into place only when every step succeeded. A failure removes that directory and leaves `<dir>` as it was.

## Consequences

- A new app starts on a consistent set of versions, and builds with `dope dev` straight away.
- `dope new` needs network access to fetch dope and Dram (except dope with `--local`), and an installed Ard that satisfies dope's requirement.
- A dope release must exist as a fetchable `v<version>` tag before its CLI can scaffold without `--local`.
- There is one template.

## Related

- [docs/cli.md](../cli.md#dope-new)
- [README.md](../../README.md#quick-start)
