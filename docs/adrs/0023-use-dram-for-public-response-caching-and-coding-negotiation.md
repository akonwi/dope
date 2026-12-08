# 0023: Use Dram for Public Response Caching and Coding Negotiation

## Status

Accepted.

## Context

Public pages can avoid repeated rendering and encoding, but only Dram knows
which route matched and which representation it will deliver.

## Decision

Use Dram's `public_cache`, `cached_get`, and `compress(encodings:)` directly.
Dope does not add a page marker, storage layer, or compression API.
`dope::listen` keeps its automatic gzip policy. An app that configures its
own compression passes `compress: false` to leave its policy in place.

## Consequences

Page handlers opt in through `Cache-Control: public` and a cached GET route.
Dram still runs middleware on hits and selects the representation after
middleware. Dope and the app must resolve the same Dram package.

## Related

- [0010: Pin Dram by Commit and Share One Dram Source](0010-pin-dram-by-commit-and-share-one-dram-source.md)
- [Production guide](../production.md#public-response-caching)
