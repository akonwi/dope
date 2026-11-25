# 0008: Export Static Sites by Crawling the App

## Status

Accepted. Amended by [0015](./0015-leave-markdown-to-apps.md), which removes `dope/markdown`.

## Context

Some sites built with dope need no server at request time: blogs, documentation, landing pages. They should be written the same way as server apps, with routes, `dope/html` pages, and `public/` files ([0002](./0002-build-apps-as-one-binary-on-dram.md)), and published to any static host. Content-driven sites also need Markdown.

A Go module required by a dependency package's own `go.mod` is available to that package's Ard code, so a Go Markdown library can be used from dope without FFI glue in apps.

## Decision

### `dope export`

`dope export [app-dir] [--out DIR] [--route PATH]...` builds the app, runs it on a loopback port with `DOPE_EXPORT=1`, and crawls it over HTTP. It starts from `/`, every file under `public/`, and each `--route`, and follows relative and root-relative links in HTML (double-quoted `href`, `src`, `srcset`), CSS (`url()`, `@import`), and JavaScript imports, found with regular expressions. Each response is written where a static host serves it:

```text
/              -> index.html
/posts/hello   -> posts/hello/index.html   (HTML without an extension)
/feed.xml      -> feed.xml
```

- An HTML 404 page, if the app renders one for unknown paths, is written to `404.html`.
- A crawled path that doesn't answer 200 fails the export, which lists each broken link and the page that links to it.
- Pages that call the server (Datastar backend actions or the RPC client) are written but listed as needing the server.
- The output directory (default `dist`) is replaced.
- `dope::exporting()` lets the app tell when it is being exported. Compression is off during export ([0012](./0012-make-dope-listen-production-ready-by-default.md)).

### `dope/markdown`

- `markdown::parse` splits simple frontmatter (`key: value` lines between `---` fences) from the body. It is not a YAML parser.
- `markdown::render` returns CommonMark as `html::Html`, rendered with [goldmark](https://github.com/yuin/goldmark), a dependency of dope's `go.mod`. Raw HTML in the source is dropped, so Markdown can't inject markup. `markdown::to_html` returns the HTML string or an error.

## Consequences

- A static site is an ordinary dope app; it can also be deployed as a binary.
- Parameterized routes (`/posts/:slug`) are exported by following links, with no route enumeration API. Pages reachable only by a form, script, or query string need `--route`, and query strings aren't part of the output paths.
- Client-only Datastar (signals, `data-show`, `data-bind`) works on a static host; backend actions don't.
- Apps get Markdown without any Go setup of their own. dope's `go.mod` gains a third-party dependency.
- Headers such as security headers and cache policy are the static host's job after export.

## Related

- [docs/static-export.md](../static-export.md)
- [docs/cli.md](../cli.md#dope-export)
