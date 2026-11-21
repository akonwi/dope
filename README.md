# still

A spike of a full-stack web framework for [Ard](https://ard.run): an Ard
backend on [Dram](../dram), a generated, fully typed RPC client for the
browser, and the whole site embedded into one binary.

## How it works

```
rpc/*.ard ──► still gen ──► gen/rpc.ard          (Ard: decode, dispatch, serve client)
                       └──► gen/client/rpc.js    (browser ES module, no build step)
                            gen/client/rpc.d.ts  (TypeScript types)
public/  ──► embed::fs ──┐
gen/     ──► embed::fs ──┴► ard build ──► one binary
```

- Every public top-level function in `rpc/<module>.ard` becomes
  `POST /_rpc/<module>.<function>`.
- `still gen` loads the app with the Ard compiler (`checker` + `air`), so the
  client's types come from the real checked signatures, not annotations.
- `still::serve_static` serves an embedded `public/` for every unmatched GET.
- `gen/rpc.ard` serves the client at `/_still/rpc.js` (and `.d.ts`).

## Ard → wire → TypeScript

| Ard | JSON | TypeScript |
|---|---|---|
| `Int`, `Float` | number | `number` |
| `Str`, `Bool` | string, boolean | `string`, `boolean` |
| `[T]`, `[Str: V]` | array, object | `T[]`, `Record<string, V>` |
| `T?` | value or `null` | `T \| null` |
| `#json(omit: none)` field | absent when none | `field?: T` |
| struct | object (honors `#json`) | `interface` |
| enum | integer discriminant | `0 \| 1 \| 2` + a `const` name map |
| union (output only) | active member, untagged | `A \| B` |
| fn returning `T!E` | `{"ok": T}` or `{"err": E}` | `{ ok: T } \| { err: E }` (narrowable) |
| fn returning `T` / `Void` | `{"ok": T}` / `{"ok": null}` | `Promise<T>` / `Promise<void>` |

Arguments are sent by name: `todos.toggle({ id: 3 })`. Parameters typed
`dram::Request` or `&mut dram::Response` are injected, not sent. Malformed
calls (bad JSON, wrong types, missing arguments) return 400 and the client
throws `RpcError`; domain errors are values in `err`.

## Try it

```sh
(cd cmd/still && go build -o ../../bin/still .)
./bin/still gen examples/todos
(cd examples/todos && ard build main.ard --out ../../bin/todos)
./bin/todos   # http://localhost:8091
```

Type-check the frontend against the generated types (`examples/todos/tsconfig.json`
maps `/_still/rpc.js` to `gen/client/rpc.d.ts`):

```sh
cd examples/todos && tsc -p .
```

## Spike findings

- **Compiler as a library works.** `checker` + `air.LowerModulesWithOptions`
  gives exact signatures, ordered struct fields, normalized `#json` metadata,
  enum discriminants, and union members. The generator uses a synthetic entry
  program importing every rpc module, so it runs before `main.ard` (which
  imports the generated code) can check.
- AIR lists closures as module functions (`anon_func_*`); the checker's public
  symbol table filters them out.
- Dependency modules lower under `_pkg_<hash>/<name>`, so generated Ard cannot
  name dependency types yet (rejected for parameters; fine in outputs).
- `air.Module.Types` is incomplete (root module, enums); select types by
  `TypeInfo.ModulePath` instead. Draft issue: `/tmp/ardsig/issue-draft.md`.
- Ard unions and `Result` values encode but don't decode, so they're rejected
  as parameters. Enums encode as integers.
- Argument structs give every field a `?` type, so generated code needs no zero
  values and missing arguments are detected after decoding.

## Not built yet

- `still build` / `still dev` (gen → build in one step; dev mode serving from
  disk, rebuild on change).
- Hypermedia pages: Ard-rendered HTML with Datastar-style SSE patches.
- Static prerendering of pages at build time.
- Vite/SPA integration, streaming (SSE) procedures, generic struct types,
  dependency types as parameters, stricter decoding (unknown fields).
