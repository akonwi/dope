# 0016: Call RPC Across Origins with Dram's CORS

## Status

Accepted. Amends [0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md).

## Context

[0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md) relied on browsers refusing cross-origin JSON requests: a cross-origin `fetch` with `Content-Type: application/json` needs a CORS preflight, "which dope doesn't grant". dope had no way to grant one, so a frontend on another origin, such as `https://app.example.com` in front of `https://api.example.com` or a separate dev server, couldn't use the generated client. Writing CORS as Dram middleware didn't work well: preflights hit the router's 404 and 405 before middleware, authentication middleware rejected them, and Dram's own error responses missed the headers.

[Dram ADR 0010](https://github.com/akonwi/dram/blob/main/docs/adrs/0010-add-cors.md) added `app.cors(...)`. Dram answers preflights before routing, middleware, and cross-origin request protection, and puts CORS headers on every response at delivery. Origins allowed with `credentials: true` are also trusted by the cross-origin check; others aren't, and `"*"` never is.

The generated client sent every request with the browser's default credentials mode, `same-origin`. Cross-origin calls then carry no cookies, and its `EventSource` subscriptions are opened without `withCredentials`, so a cookie session didn't reach the server.

## Decision

- **Dram configures CORS.** An app calls `app.cors(...)` before `dope::listen`. `dope::listen` gets no CORS option, as it has none for security headers or cross-origin protection ([0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md)). dope adds nothing to Dram's policy, and the generated routes don't change: preflights never reach them, and the JSON content-type guard still applies to every call.
- **The client takes `credentials`.** `configure({ credentials })` accepts a `RequestCredentials` value (`"omit"`, `"same-origin"`, `"include"`).
  - It is passed in the init of every `fetch` the client makes: calls and the probe that reports why a subscription was refused. A custom `fetch` receives it there.
  - Subscriptions open with `new EventSource(url, { withCredentials: credentials === "include" })`. `EventSource` has no other modes, so `"omit"` still sends cookies to the page's own origin.
  - Unset, the client leaves `credentials` out of the init, so the browser default (`same-origin`) applies, and a custom `fetch` that merges its own defaults keeps them.

## Consequences

- A frontend on another origin uses the generated client with `app.cors(origins: [...], credentials: true)` on the server and `configure({ baseUrl: "https://api.example.com/_rpc", credentials: "include" })` in the browser. Procedures and subscriptions don't change.
- A grant with credentials lets the allowed origins call every procedure and read every subscription as the signed-in user: Dram's cross-origin check trusts them, and the JSON content-type guard doesn't stop a preflighted call. Apps must allow only origins they trust.
- Origins allowed without credentials can read subscriptions but get Dram's 403 on procedure calls unless they are also in `trusted_origins`.
- Cross-site cookies need `SameSite=None; Secure`, and browsers that block third-party cookies may still withhold them. Different ports of one host are one site, so `Lax` cookies work in development.
- `examples/todos` enables CORS for one origin when `TODOS_CORS_ORIGIN` is set, for its end-to-end test (`e2e/cors.mjs`). It is off otherwise.

## Related

- [docs/security-auth.md](../security-auth.md#cross-origin-clients-cors)
- [docs/rpc.md](../rpc.md#calling-from-another-origin)
- [0006: Push Live Updates Through In-Process Hubs](./0006-push-live-updates-through-in-process-hubs.md)
- [0013: Layer CSRF Guards on Dram's Secure Defaults](./0013-layer-csrf-guards-on-drams-secure-defaults.md)
- [Dram ADR 0010: Add CORS](https://github.com/akonwi/dram/blob/main/docs/adrs/0010-add-cors.md)
- [Fetch Standard: `RequestCredentials`](https://fetch.spec.whatwg.org/#requestcredentials)
