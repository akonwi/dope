# 0003: Define RPC Procedures by Convention and Type the Client from the Compiler

## Status

Accepted. Amended by [0020](./0020-name-wire-types-by-module-namespace.md), which names wire types by their module's namespace.

## Context

Browser code needs to call server functions with the same types the server uses ([0002](./0002-build-apps-as-one-binary-on-dram.md)). Two questions follow: how a function becomes callable, and where the client's types come from.

For types, the options were:

- generate the client from the checked Ard program, through the compiler's checker and AIR (Ard ADR 0002);
- reflect over the Go structs Ard generates;
- declare schemas explicitly, in the style of zod or tRPC.

Only the first keeps Ard's types exact. The checked program has every signature, struct fields with their normalized `#json` metadata (Ard ADR 0064), enum discriminants, generic instances, and module paths. Generated Go loses some of that, and explicit schemas repeat what the types already say.

The compiler is a Go module (`github.com/akonwi/ard/compiler`), so a Go program can link it. Its `checker` and `air` packages are compiler internals with no stability promise.

## Decision

### Procedures by convention

Every public top-level function in `rpc/<module>.ard` is a procedure at `POST /_rpc/<module>.<function>`. There is no registration code or annotation. Methods, tests, `main`, private functions, and nested functions are not procedures, and neither are files ending in `_test.ard`.

- Arguments are a JSON object keyed by parameter name. Results are `{"ok": value}`; a function returning `T!E` replies `{"err": error}` for its error ([0004](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)).
- A parameter typed `dram::Request` or `&mut dram::Response` is injected by the generated handler, not sent by the client.
- A function returning `live::Watch<T>` is a subscription instead, served as a GET event stream ([0006](./0006-push-live-updates-through-in-process-hubs.md)).

### Generated from the checked program

`dope gen` loads the app's rpc modules with the Ard compiler, linked into the CLI as a library, and lowers them to AIR. From AIR it writes:

- `gen/rpc.ard`: argument structs, an argument schema ([0005](./0005-check-rpc-arguments-against-their-ard-types.md)), and a `register(app)` function that adds every procedure's route and serves the client at `/_dope/rpc.js` (types at `/_dope/rpc.d.ts`);
- `gen/client/rpc.js`: an ES module with one namespace per module and one method per procedure;
- `gen/client/rpc.d.ts`: its TypeScript declarations.

`dope build`, `dope dev`, and `dope export` run generation first. Signatures that can't cross the wire fail generation with a message naming the procedure and parameter.

The compiler module is pinned in the CLI's `go.mod`. Commands that run the installed `ard` check that it satisfies dope's minimum Ard version ([0009](./0009-release-the-cli-and-library-under-one-version.md)).

## Alternatives Considered

- **Reflection over generated Go.** Loses Ard-level information (enum names, `Maybe` versus a zero value, module identity) and ties the client to code-generation details.
- **Explicit schemas.** Repeat every type by hand and can drift from the code they describe.
- **An OpenAPI document as the source of truth.** Not adopted. An OpenAPI file or generated API docs could be another output of the same signatures later.

## Consequences

- The client's types are the server's types; renaming a field or changing a parameter is a TypeScript error in browser code after the next `dope gen`.
- Every public function in `rpc/` is reachable over HTTP. Helpers there must be `private`, or live in another module.
- `gen/` is generated output and isn't committed.
- The CLI depends on compiler internals. A new Ard release can require generator changes before dope supports it, which is why the compiler is pinned.

## Related

- [docs/rpc.md](../rpc.md)
- [docs/internals.md](../internals.md)
- [Ard ADR 0002: Use AIR as the Backend Boundary](https://github.com/akonwi/ard/blob/main/docs/adrs/0002-use-air-as-backend-boundary.md)
- [Ard ADR 0064: Add JSON struct-field attributes](https://github.com/akonwi/ard/blob/main/docs/adrs/0064-add-json-struct-field-attributes.md)
