---
title: Hello, still
date: 2026-11-02
summary: A full-stack framework where the backend is Ard and the output is one binary — or a folder of static files.
tags: still, ard
---
still renders pages with **plain Ard functions**. The same functions serve
requests from a single binary, or get crawled into static files by
`still export`.

```ard
fn post_page(post: content::Post) h::Html {
  layout(post.title, [markdown::render(post.body)])
}
```

Nothing here needs a server once exported.
