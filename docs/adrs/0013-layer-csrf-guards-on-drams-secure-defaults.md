# 0013: Layer CSRF Guards on Dram's Secure Defaults

## Status

Accepted. Amended by [0016](./0016-call-rpc-across-origins-with-drams-cors.md), which allows CORS through Dram.

## Context

A dope app changes state through three kinds of routes: generated RPC procedures (POST), Datastar actions (POST, PUT, PATCH, DELETE), and the app's own forms and handlers. All of them can be targets of cross-site request forgery: another site causing a signed-in user's browser to send a request.

dope first guarded its own routes. Generated RPC handlers accepted only `Content-Type: application/json`, and Datastar routes could require the `Datastar-Request` header. Neither guard covered ordinary routes, such as the login and logout forms in dope's authentication example. For security headers, `dope::listen` registered Dram's header middleware by default. As middleware registered last, it missed responses that application middleware finished itself, and it overrode an application's own policy.

Dram ADR 0008 then made both protections Dram defaults, applied at delivery to every response and every route: security headers, and rejecting cross-origin requests with unsafe methods based on `Sec-Fetch-Site` and `Origin`.

Separately, `dope dev` shows build errors, including source, in the browser.

## Decision

### Dram's defaults are the first layer

dope relies on Dram ADR 0008 for security headers and cross-origin protection, in `dope dev` as in production. `dope::listen` no longer registers header middleware and has no option for it. Apps configure both on the app before `listen` (`app.security_headers(...)`, `app.cross_origin_protection(...)`, `group.allow_cross_origin()`).

### dope's guards are a second layer

- **RPC procedures** accept only a single `Content-Type` whose media type is `application/json` (any case, parameters allowed). Anything else is `415 {"error": ...}` before decoding. A cross-site `<form>` can't send that type, and a cross-origin `fetch` with it needs a CORS preflight, which dope doesn't grant.
- **Datastar actions** that change state call `ds::require_datastar(request, response)`, which replies 403 unless the request has the `Datastar-Request` header that Datastar's actions send. `ds::is_datastar` is the check without the reply. The `dope new` template and the examples guard their state-changing routes this way.
- **Subscriptions and other GETs** have no guard beyond Dram's, because `EventSource` can't set headers. Watch procedures and GET routes must not change state ([0006](./0006-push-live-updates-through-in-process-hubs.md)).

### Development exposure

`dope dev` listens on `127.0.0.1` unless `--host` says otherwise (an empty host is rejected), because its error pages show source. The app behind the dev proxy, and the app `dope export` runs, always listen on `127.0.0.1`.

## Consequences

- A forged cross-site request to any state-changing route is rejected by Dram; a dope RPC or guarded Datastar route also rejects it if Dram's check is disabled or an origin is trusted.
- Non-browser clients (curl, tests, servers) pass Dram's check but must send `Content-Type: application/json` to RPC procedures.
- Datastar routes are only guarded if the app calls `ds::require_datastar`; it's a convention, not automatic.
- An app that adds CORS must allow only origins it trusts, since a CORS grant lifts the content-type guard for those origins.
- Exposing `dope dev` to a network is an explicit choice.

## Related

- [docs/security-auth.md](../security-auth.md)
- [Dram ADR 0007: Add Cookie, Redirect, and Security Header Helpers](https://github.com/akonwi/dram/blob/main/docs/adrs/0007-add-cookie-redirect-and-security-header-helpers.md)
- [Dram ADR 0008: Secure Responses and Requests by Default](https://github.com/akonwi/dram/blob/main/docs/adrs/0008-secure-responses-and-requests-by-default.md)
