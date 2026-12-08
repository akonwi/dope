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

## Deploy

[dope.akonwi.io](https://dope.akonwi.io/) is hosted at the domain root on
GitHub Pages. The [Pages workflow](../.github/workflows/site.yml) exports
`site/` using the dope release pinned in `site/ard.toml`, checks links and
`dist/CNAME`, and deploys the artifact. It runs on pushes to `main` that
change the site, docs, or workflow; it can also be dispatched manually.

One-time setup (requires repository admin and Cloudflare access):

1. In [Settings → Pages](https://github.com/akonwi/dope/settings/pages), set
   **Source** to **GitHub Actions**. Do this before pushing the workflow to
   `main`; otherwise the deploy job will fail until Pages is enabled.
2. In Cloudflare DNS for `akonwi.io`, add a **CNAME** named `dope` pointing
   to `akonwi.github.io`. Use **DNS only** (grey cloud) so GitHub can issue
   the TLS certificate.
3. After the first deploy, set **Custom domain** to `dope.akonwi.io` in
   Pages settings. GitHub Pages ignores the exported `CNAME` when deploying
   with Actions. Enable **Enforce HTTPS** once the certificate is ready.
4. Set the website in the repository's **About** section to
   [https://dope.akonwi.io/](https://dope.akonwi.io/).
