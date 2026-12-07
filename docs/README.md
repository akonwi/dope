# dope documentation

A dope app is an [Ard](https://ard.run) program that serves HTTP with
[Dram](https://github.com/akonwi/dram). Use dope to render pages on the server,
call Ard procedures from browser code, or serve a bundled frontend from the
same binary. You can also export pages that don't need a running server.

If you're deciding how to build a page, start with Concepts. If you have Ard
and want to run an app, go straight to Getting started. Use the guides for
individual tasks and Reference to look up a signature, flag, or default.

## Start

- [Concepts](concepts.md): how the server, pages, procedures, and browser fit together.
- [Getting started](getting-started.md): build a scorekeeper and keep two tabs in sync.

## Guides

- [Typed RPC](rpc.md): expose Ard functions and call them with the generated client.
- [HTML and Datastar](html-datastar.md): render a page and patch it after a request.
- [Live updates](live.md): notify open pages and subscribe to typed values.
- [Frontends](frontend.md): serve a Vite bundle alongside Ard routes.
- [Static export](static-export.md): deploy pages and assets without running an app server.
- [Security and authentication](security-auth.md): guard writes, configure CORS, and check sessions.
- [Production](production.md): run the binary, cache files, and configure shutdown.

## Reference

- [API reference](api.md): types, functions, and methods in the Ard library.
- [CLI](cli.md): commands, flags, and environment variables.
- [Internals](internals.md): code generation and tooling for contributors.
- [Architecture decisions](internals.md#decision-records): the rationale and trade-offs behind the design.
