# Static export

`dope export` turns an app into a folder of files for any static host. It
covers blogs, documentation, and other sites that need no server at request
time, written as an ordinary dope app. Start with Exporting to build a
`dist/` directory. Read Routes and links when the crawler misses a page or
reports a broken link.

- [Exporting](#exporting)
- [Routes and links](#routes-and-links)
- [Trailing slashes](#trailing-slashes)
- [What works on a static host](#what-works-on-a-static-host)
- [Not-found pages](#not-found-pages)
- [Frontends](#frontends)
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
/posts/hello/     -> posts/hello/index.html
/posts/hello      -> posts/hello/index.html   (HTML without an extension)
/tags/node.js     -> tags/node.js/index.html  (HTML with another extension)
/tags/C%23/       -> tags/C#/index.html       (escapes decoded in the file name)
/posts/           -> posts/index.html
/feed.xml         -> feed.xml
/style.css        -> style.css
(HTML 404 page)   -> 404.html
```

HTML at a path whose extension isn't `.html` or `.htm`, such as a tag page
`/tags/node.js`, is written as a folder, because a host would serve a file
`node.js` as JavaScript. The export lists those paths. Hosts redirect
`/tags/node.js` to `/tags/node.js/`, so link to that form.

URLs are requested from the app exactly as escaped, so `/tags/C%23/` reaches
the tag `C#` and `/search/a%3Fb` the path `/search/a?b`. Only the file name is
decoded, as a static host decodes the URL to find it: `tags/C#/index.html`.
Spellings of one path, such as `/café/`, `/caf%C3%A9/`, and `/caf%c3%a9/`, are
one page. A URL with an escaped slash inside a segment, such as `/files/a%2Fb`,
fails the export, since no file name can hold a `/`.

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
  script, needs `--route PATH`. Like a link, `PATH` is a URL: `--route
  /tags/C%23/`.
- Query strings are ignored: `/search?q=x` is fetched as `/search`.
- A page reached through a redirect is crawled at the URL it was redirected
  to, so its relative links resolve as in a browser. Redirects to another
  host aren't followed; the export lists them.
- Any crawled path that doesn't answer 200 is a broken link. The export
  lists each one, with the page that links to it, and fails.
- Two URLs that are written to the same file, such as `/x/` and
  `/x/index.html`, are fine when the app answers both with the same content.
  When the content differs, such as separate routes for `/x` and `/x/`, or
  `/a.b` and `/a.b/`, the export lists both URLs and the file, and fails.

## Trailing slashes

Static hosts serve `posts/hello/index.html` at `/posts/hello/` and redirect
`/posts/hello` to it. Register such pages with the trailing slash, as
`/posts/:slug/`, and link to that form. The app then serves the same URLs as
the host: Dram redirects `/posts/hello` to `/posts/hello/` with a 308 that
keeps the query (see [production](production.md#trailing-slashes)). A route
without the slash still exports, but relative links on the page resolve
differently on the host, under `/posts/hello/`.

When a crawled link redirects only by a trailing slash, the export writes the
page once, under the form the app registered, so `/x` and `/x/` give one
`x/index.html`. Routes for both `/x` and `/x/` that render different pages
can't both be exported, and fail the export. Any other redirect within the app, such as `/old` to `/new`,
is written at both paths, so `/old` still works on the host.

## What works on a static host

Client-side Datastar works: signals, `data-show`, `data-bind`, `data-text`,
and other attributes that don't call the server. Datastar backend actions
(`@get`, `@post`, ...), the RPC client, and live updates need the server. The
export still writes pages that use them, and lists them after the crawl:

```text
needs the server (won't work on a static host):
  /todos: Datastar backend actions, RPC client
```

For HTML pages, the warning checks Datastar expressions in `data-*`
attributes and RPC client loads in scripts and module preloads. Displayed
code samples are ignored. The warning does not detect every possible
server call.

Static hosts set their own response headers, so configure security headers
and caching there; dope's ([production](production.md)) apply only to the
binary.

## Not-found pages

`dope::mount_static(app, public, not_found: handler)` renders `handler` with
status 404 for paths that are neither routes nor files. A route can render it
too, for a missing slug:

For example, define the handler in `pages.ard`:

```ard
use dope
use dope/html as h
use dram

fn not_found(request: dram::Request, response: &mut dram::Response) {
  dope::page(response, h::document("Not found", body: [h::h1(text: "Not found")]))
}
```

In `main`, with your app's `pages` module imported, pass the handler when
you [mount the embed](production.md#static-files-and-caching):

```ard
dope::mount_static(app, public, not_found: pages::not_found)
```

To reuse it in a matched route, call `not_found(request, response)` and
then set `response.status = 404`. The mount does this for unmatched paths;
a matched route is responsible for its own status. See the post route in
[examples/site/pages.ard](../examples/site/pages.ard).

When the app answers unknown paths with an HTML 404, the export writes it to
`404.html`, which most static hosts serve for missing paths. The export
renders that page once, for a made-up path, and the host serves the same file
for every missing URL. Don't show `request.path` on it: the page would name
the made-up path, not the one the visitor asked for.

## Frontends

With a frontend in `web/` ([frontends](frontend.md)), `dope export` bundles
it first, then crawls every file in `web/dist` too, since chunks a script
loads aren't links the crawler follows. Bundled scripts that call procedures
are listed as needing the server.

The binary serves a page for client-side routes such as `/admin/users/7`;
a static host doesn't. Configure the host to rewrite those paths to the
page's `index.html`, or link only to the pages' own URLs.

## Markdown

dope has no Markdown module: the app picks a renderer and calls it from its
own code. [goldmark](https://github.com/yuin/goldmark) works directly from
Ard. Add it to the app's `go.mod`, next to `ard.toml`:

```sh
go mod init myapp                         # once; the module path can be anything
go get github.com/yuin/goldmark@latest
go mod download github.com/yuin/goldmark  # records its hash in go.sum
```

Commit `go.mod` and `go.sum`. `dope build`, `dope dev`, and `dope export`
build with the versions they pin. Don't run `go mod tidy` unless the app has
Go files under `ffi/` that import goldmark: Ard code doesn't count as an
import, so tidy drops the requirement.

```ard
use dope/html as h
use go:bytes
use go:github.com/yuin/goldmark

fn render(markdown: Str) h::Html {
  let out = &mut bytes::Buffer{}
  match goldmark::Convert(markdown.bytes(), out) {
    ok => h::raw(out.String()),
    err(error) => h::p(class: "markdown-error", text: error.error()),
  }
}
```

goldmark's defaults are CommonMark with raw HTML dropped, so Markdown can't
inject markup. Anything more is the app's choice:

- **GFM** (tables, strikethrough, autolinks, task lists): build a converter
  with `goldmark::New(goldmark::WithExtensions(extension::GFM))`, importing
  `go:github.com/yuin/goldmark/extension`, and call its `Convert`.
- **Trusted HTML**: `html.WithUnsafe()` from goldmark's `renderer/html`
  keeps raw HTML. Ard can't call it directly, so return the configured
  converter from a small Go file in the app's `ffi/`, imported as
  `use go:myapp/ffi` (replace `myapp` with the module path in `go.mod`).
  Only use it for Markdown you wrote:

  ```go
  // ffi/markdown.go
  package ffi

  import (
  	"github.com/yuin/goldmark"
  	"github.com/yuin/goldmark/extension"
  	"github.com/yuin/goldmark/renderer/html"
  )

  func Trusted() goldmark.Markdown {
  	return goldmark.New(
  		goldmark.WithExtensions(extension.GFM),
  		goldmark.WithRendererOptions(html.WithUnsafe()),
  	)
  }
  ```

- **Front matter**: split it from the body yourself, or use a YAML library
  the same way.

Content is usually embedded, so the binary and the export carry it:

```ard
use ard/embed

let posts_dir = embed::fs(["posts"])

fn post_source(slug: Str) Str? {
  match posts_dir.read_text("posts/{slug}.md") {
    ok(source) => Maybe::new(source),
    err => Maybe::new(),
  }
}
```

[examples/site/markdown.ard](../examples/site/markdown.ard) uses default
goldmark rendering and simple `key: value` front matter.

## Example

[examples/site](../examples/site) is a small blog: embedded Markdown posts,
tag pages, an RSS feed, a custom 404, and a client-side filter that works on a
static host.

```sh
dope export examples/site --out dist
python3 -m http.server -d dist 8000
```
