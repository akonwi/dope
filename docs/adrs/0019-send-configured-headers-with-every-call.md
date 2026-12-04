# 0019: Send Configured Headers with Every Call

## Status

Accepted

## Context

The generated client took request headers only per call, in `{ signal, headers }`. An app that authenticates by header, such as `Authorization: Bearer <token>`, had to pass them to every call, or wrap `fetch` and give it to `configure({ fetch })`, which also had to keep the client's `Content-Type`.

Subscriptions use `EventSource` ([0006](./0006-push-live-updates-through-in-process-hubs.md)), which can't send request headers at all. It reconnects by itself and the server re-sends the current value on every connect, which is why dope uses it. It does send cookies, with `withCredentials` across origins ([0016](./0016-call-rpc-across-origins-with-drams-cors.md)).

## Decision

- **`configure({ headers })`** sets headers for every call. It takes an object, or a function the client calls before each call, which may return a promise, so a token can be refreshed. The type is exported as `HeadersOption`.
- **Order.** A call's headers are the client's `Content-Type: application/json`, then the configured headers, then the call's own `headers`, each replacing the earlier ones by name without regard to case. The init passes them as a plain object with lowercase names, as before, so a custom `fetch` can read them.
- **Replacing.** Like every `configure` option, `headers` replaces the previous value when given and is kept when left out; `configure({ headers: undefined })` removes it.
- **Failures.** If the function throws or rejects, the call throws `RpcError` with status 0 and sends nothing, as for a network failure.
- **Subscriptions are unchanged.** Neither configured nor per-call headers apply to them, nor to the probe that reports why one was refused, which must be refused the way the stream was. The guides say that cookies are how subscriptions are authenticated, and that watch arguments, which are in the URL, must not carry secrets such as tokens.

## Alternatives Considered

- **A fetch-based event-stream reader for subscriptions**, used when headers are configured. It would carry headers, but would reimplement `EventSource`'s reconnection and its handling of the server's keepalives in the client. Left out until an app needs header-authenticated subscriptions.
- **Only an object.** Simpler, but a refreshed token would need another `configure` call before it expires.
- **Merging successive `configure({ headers })` calls.** Removing one header would then need a special value; replacing matches the other options.

## Consequences

- Apps that authenticate by header configure it once.
- Subscriptions of such apps still need a cookie to know the user.
- Across origins, configured headers that aren't CORS-safelisted, such as `Authorization`, are preflighted. Dram's `app.cors(...)` allows any requested header unless its `headers` option lists them.

## Related

- [docs/rpc.md](../rpc.md#request-headers)
- [docs/live.md](../live.md#typed-subscriptions)
- [docs/security-auth.md](../security-auth.md#authentication)
- [0016: Call RPC Across Origins with Dram's CORS](./0016-call-rpc-across-origins-with-drams-cors.md)
