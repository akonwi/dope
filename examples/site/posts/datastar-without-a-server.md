---
title: Datastar without a server
date: 2026-11-09
summary: Signals, data-show, and data-bind work on a static host. Only backend actions need the binary.
tags: datastar, static
---
The filter box on the home page is pure Datastar: a `$q` signal bound to an
input, and a `data-show` expression on every post.

- No backend action is involved, so it works from a CDN.
- `still export` warns about pages that *do* call the server.
