# dope site

This dope app serves the landing page and renders [docs/](../docs/README.md)
with goldmark at request time. The Markdown is the only copy. The page list
and navigation order are in [docs.ard](docs.ard). Relative links between
listed pages become site URLs; links to source files and ADRs go to GitHub.

## Preview and export

Use the `dope` release pinned in [ard.toml](ard.toml) and install [Bun](https://bun.sh)
for server-side code highlighting. From this directory:

```sh
bun install --frozen-lockfile
dope dev                   # http://localhost:3000; reload to read Markdown edits
dope export                # replaces ./dist with files for a static host
python3 check/links.py     # checks local assets, links, and heading fragments
```

The app reads Markdown from `..` or from `DOPE_DOCS_ROOT` when set. Run the
binary from `site/` if you use `dope build` instead of `dope dev`. Restart after
editing the highlighter. The exported site needs neither Bun nor client-side
JavaScript. The export may report that docs pages need the server: it matches
RPC URLs and Datastar actions in displayed code as well as in live markup.

The design uses [Mica v0.16.0](https://github.com/akonwi/mica/tree/v0.16.0)
with Ard's light and dark colors. [Shiki](https://shiki.style) uses Ard's
TextMate grammar and code palettes (with contrast adjustments) from the
[Ard website](https://github.com/akonwi/ard/tree/main/website).
