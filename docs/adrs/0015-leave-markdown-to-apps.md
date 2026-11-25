# 0015: Leave Markdown to Apps

## Status

Accepted. Amends [0008](./0008-export-static-sites-by-crawling-the-app.md).

## Context

[0008](./0008-export-static-sites-by-crawling-the-app.md) added `dope/markdown` next to `dope export`: `markdown::parse` for `key: value` front matter, and `markdown::render`/`markdown::to_html`, which wrap goldmark's defaults with raw HTML dropped. dope's `go.mod` required goldmark so apps would need no Go setup. The module was written for examples/site, before any real app used dope.

The first real app, a blog, used the module and worked around it at every turn:

- **Trusted HTML.** The posts are the author's own and embed gists with `<div>` and `<script>`. `dope/markdown` drops raw HTML with no way to keep it, so the blog swaps each HTML block for a placeholder before rendering and puts it back afterwards.
- **GFM.** Tables, strikethrough, and autolinks need goldmark's GFM extension, which the module doesn't enable or expose.
- **Front matter.** Posts list tags in YAML lists. `markdown::parse` reads only `key: value` lines, so the blog parses lists itself.

Each fix would be an option on dope's API that mirrors one of goldmark's (trusted HTML, extensions, a real front-matter format), and the next app would need another. None of it is about serving pages, building one binary, or exporting a site. Meanwhile an app can use goldmark directly: Ard honors a `go.mod` next to the app's `ard.toml` and builds with the versions it pins, and `goldmark::Convert`, `goldmark::New`, and `extension::GFM` work from Ard code. Only `html.WithUnsafe()` needs a few lines of Go in the app's `ffi/`, because Ard can't represent its return type.

## Decision

Remove `dope/markdown`. Apps render Markdown themselves, with goldmark or any other library, through their own `go.mod`.

- `markdown.ard` is deleted, and dope's `go.mod` no longer requires goldmark. dope requires no third-party Go modules.
- examples/site owns a small `markdown.ard`: the same `key: value` front-matter split and goldmark's defaults with raw HTML dropped, with goldmark in the example's own `go.mod`. Its pages are unchanged.
- [docs/static-export.md](../static-export.md#markdown) shows how to add goldmark to an app, render with it, and choose GFM or trusted HTML.

`dope export` is unchanged. The rest of [0008](./0008-export-static-sites-by-crawling-the-app.md) stands.

## Alternatives Considered

- **Keep the module and add options** for trusted HTML, GFM, and YAML front matter. Rejected for now: it grows a wrapper around goldmark's options, sets the goldmark version for apps that don't pin their own, and adds a YAML dependency, for a need apps can meet with a few lines of their own.
- **Keep it as is, as a starter.** Rejected: the first real app outgrew it at once, and a framework module that apps must work around isn't a good default to show.

## Consequences

- Breaking for apps that import `dope/markdown`. They copy the old behavior (about 60 lines, as in examples/site's `markdown.ard`) or switch to goldmark directly, and add a `go.mod` with goldmark. The next release is v0.3.0.
- Apps choose their Markdown library, version, extensions, and whether raw HTML is trusted. Safety is the app's setting: goldmark's defaults drop raw HTML, `html.WithUnsafe()` doesn't.
- An app that renders Markdown needs Go tooling (`go mod init`, `go get`, `go mod download`) once. Apps without Markdown are unaffected.
- dope's `go.mod` has no requirements, so dope adds no Go modules to apps' builds.

## Future Direction

dope may later have a feature for Markdown files as pages, where a directory of Markdown becomes routes in the app. That would be a design about pages and routing rather than a renderer wrapper, and would get its own ADR. It is a possibility, not a commitment.

## Related

- [0008: Export Static Sites by Crawling the App](./0008-export-static-sites-by-crawling-the-app.md)
- [docs/static-export.md](../static-export.md#markdown)
- [examples/site/markdown.ard](../../examples/site/markdown.ard)
