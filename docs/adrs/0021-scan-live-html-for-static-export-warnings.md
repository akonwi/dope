# 0021: Scan Live HTML for Static Export Warnings

## Status

Accepted. Amends the warning behavior in [0008](0008-export-static-sites-by-crawling-the-app.md).

## Context

Scanning the entire HTML response for Datastar expressions and RPC URLs
flags documentation that merely shows those strings in code samples.

## Decision

Parse HTML with `golang.org/x/net/html` in the CLI. Look for Datastar actions
in `data-*` attributes and for RPC client URLs in script sources, inline
module imports, and module preloads. Ignore page text and inert templates.
Leave link crawling and JavaScript-file handling unchanged.

## Consequences

Documentation can show live markup and imports without triggering warnings
when rendered as text. The warning is still best-effort, not a guarantee that
arbitrary JavaScript works without a server. Apps do not gain a dependency.
