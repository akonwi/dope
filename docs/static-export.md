# Static export and Markdown

`dope export` turns an app into a folder of files for any static host.
`dope/markdown` renders Markdown content. Together they cover blogs,
documentation, and other sites that need no server at request time, written
as an ordinary dope app.

- [Exporting](#exporting)
- [Routes and links](#routes-and-links)
- [What works on a static host](#what-works-on-a-static-host)
- [Not-found pages](#not-found-pages)
- [Markdown](#markdown)
- [Example](#example)

## Exporting

```sh
dope export                 # the app in the current directory, into ./dist
dope export --out public_html --route /drafts/preview
```

`dope export` builds the app, runs it on a free loopback port, and crawls it
over HTTP from `/`, every file in `public/`, and each `--route`. Every
response is written where a static host serves it:

```text
/                 -> index.html
/posts/hello      -> posts/hello/index.html   (HTML without an extension)
/posts/           -> posts/index.html
/feed.xml         -> feed.xml
/style.css        -> style.css
(HTML 404 page)   -> 404.html
```

The output directory is deleted and recreated, so point `--out` only at a
directory the export owns. The command prints the number of pages and files
written.

Pages are rendered by the same Ard functions the binary serves.
`dope::exporting()` is true while the app runs under `dope export`, for the
rare page that should differ.

## Routes and links

The crawler follows links that are relative or start with `/`, found with
simple patterns rather than a parser:

- HTML: double-quoted `href`, `src`, and `srcset` attributes;
- CSS: `url(...)` and `@import "..."`;
- JavaScript: `import ... from "./..."` or `"/..."`, and `import("...")` with
  such a path.

Links with a scheme or host, even to the app's own origin, aren't followed.
A parameterized route such as `/posts/:slug` is exported for every slug some
page links to. There is no list of routes to maintain.

- A page nothing links to in those forms, or one reached only by a form or
  script, needs `--route PATH`.
- Query strings are ignored: `/search?q=x` is fetched as `/search`.
- Any crawled path that doesn't answer 200 is a broken link. The export
  lists each one, with the page that links to it, and fails.

## What works on a static host

Client-side Datastar works: signals, `data-show`, `data-bind`, `data-text`,
and other attributes that don't call the server. Datastar backend actions
(`@get`, `@post`, ...), the RPC client, and live updates need the server. The
export still writes pages that use them, and lists them after the crawl:

```text
needs the server (won't work on a static host):
  /todos: Datastar backend actions, RPC client
```

Static hosts set their own response headers, so configure security headers
and caching there; dope's ([production](production.md)) apply only to the
binary.

## Not-found pages

`dope::mount_static(app, public, not_found: handler)` renders `handler` with
status 404 for paths that are neither routes nor files. A route can render it
too, for a missing slug:

```ard
use dope
use dram

fn not_found(request: dram::Request, response: &mut dram::Response) {
  dope::page(response, layout("Not found", [], [h::h1(text: "Not found")]))
}

// main.ard
dope::mount_static(app, public, not_found: pages::not_found)

// a route
app.get("/posts/:slug", fn(request: dram::Request, response: &mut dram::Response) {
  match content::find(request.param("slug").or("")) {
    post => dope::page(response, post_page(post)),
    _ => {
      not_found(request, response)
      response.status = 404
    },
  }
})
```

When the app answers unknown paths with an HTML 404, the export writes it to
`404.html`, which most static hosts serve for missing paths.

## Markdown

```ard
use dope/markdown
```

- `markdown::parse(source)` splits frontmatter from the body and returns a
  `markdown::Document` with `meta: [Str: Str]` and `body: Str`.
  `doc.get(key, fallback)` reads a value.
- `markdown::render(markdown)` renders CommonMark as `h::Html`, ready to use
  as a child. If rendering fails, it returns a `<p class="markdown-error">`
  with the message.
- `markdown::to_html(markdown)` returns the HTML as a `Str!Str`.

Frontmatter is `key: value` lines between `---` fences at the start of the
file. Values are trimmed and may be quoted. It is not YAML: there are no
lists or nesting, so split lists yourself:

```markdown
---
title: Hello, dope
date: 2026-11-02
tags: dope, ard
---
dope renders pages with **plain Ard functions**.
```

Rendering uses [goldmark](https://github.com/yuin/goldmark) through dope's
own `go.mod`, so apps need no Go setup. Raw HTML in Markdown is dropped, so
Markdown can't inject markup.

Content is usually embedded, so the binary and the export carry it:

```ard
use ard/embed
use dope/markdown

let posts_dir = embed::fs(["posts"])

fn post(slug: Str) markdown::Document? {
  match posts_dir.read_text("posts/{slug}.md") {
    ok(source) => Maybe::new(markdown::parse(source)),
    err => Maybe::new(),
  }
}
```

## Example

[examples/site](../examples/site) is a small blog: embedded Markdown posts,
tag pages, an RSS feed, a custom 404, and a client-side filter that works on a
static host.

```sh
dope export examples/site --out dist
python3 -m http.server -d dist 8000
```
