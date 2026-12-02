# notes

A dope app with a bundled React frontend in [web/](web/), next to a
server-rendered Datastar page. Both stay in sync through one rpc module.

- `/`: React ([web/src/App.tsx](web/src/App.tsx)), with client-side routes
  such as `/notes/3`, and a live subscription through the generated client.
- `/stats/`: a second page in plain TypeScript ([web/stats/](web/stats/)).
- `/server/`: the same notes rendered in Ard ([pages.ard](pages.ard)) and
  kept live with `live::stream`.

```sh
dope dev examples/notes --port 8095     # http://localhost:8095
dope build examples/notes --out /tmp/notes
```

The first `dev` or `build` installs web/'s packages with bun (from
`web/bun.lock`). See [the frontend guide](../../docs/frontend.md).

Browser tests (Playwright, from a directory where `playwright` resolves):

```sh
bun examples/notes/e2e/app.mjs          # against dope dev or the binary (DOPE_URL)
bun examples/notes/e2e/dev.mjs          # the dev loop: HMR, rebuilds, errors (dope dev)
DOPE_BIN=/tmp/notes DOPE_PORT=8195 bun examples/notes/e2e/production.mjs
```
