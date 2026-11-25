# 0014: Validate HTML Names and Encode Datastar Action URLs

## Status

Accepted. Amends [0007](./0007-build-html-with-named-argument-element-functions.md).

## Context

`dope/html` escapes text and attribute values ([0007](./0007-build-html-with-named-argument-element-functions.md)). A review of what it didn't cover found three gaps:

- **Action URLs.** `ds::get`, `ds::post`, `ds::put`, `ds::patch`, and `ds::delete` return `@get('<url>')`, an expression Datastar compiles to JavaScript. `query:` was URL-encoded, but the URL itself was inserted as given. A path segment from user data containing `'` or `\` ended the string literal, and the rest of the segment ran as script. HTML-escaping the attribute doesn't help: the browser decodes the attribute before Datastar reads it.
- **Names.** `h::attr`, `h::flag`, `h::aria`, the Datastar attribute helpers, and `h::el` / `h::void_el` wrote attribute names and tags as given. 0007 recorded that they must come from code; nothing enforced it, so a name such as `x onload=...` or a tag such as `script><img` wrote markup.
- **`Html.value`.** Ard has no private fields, so `h::Html{value: ...}` is a public way to build unescaped markup, and dope read `.value` directly in several places.

dope already panics on programmer errors that would otherwise produce bad output, and Dram panics on invalid cookie input.

## Decision

### Action URLs are encoded for their quotes

The action helpers percent-encode, in the URL before `query:` is appended, every character that could end or break a single-quoted JavaScript string: `'` (`%27`), `\` (`%5C`), control characters (`%0A`, `%0D`, ...), and U+2028 and U+2029, as UTF-8. Every other character, including `%`, is left alone, so the URL names the same resource and existing `%XX` escapes aren't encoded twice. `query:` keys and values are still URL-encoded.

### Names are validated, and an invalid one panics

- A tag (`h::el`, `h::void_el`) is an ASCII letter followed by ASCII letters, digits, and `-`.
- An attribute name (`h::attr`, `h::flag`, `h::aria`, and the Datastar helpers built on them) is not empty and has no whitespace, control characters, `"`, `'`, `<`, `>`, `/`, or `=`, following the HTML syntax for attribute names. Names such as `data-on:click__debounce.500ms`, `data-bind:x`, and `aria-busy` are valid.

The check runs when the attribute or element is built, so the panic's stack points at the caller. Rendering checks attribute names again, so an `h::Attr` built directly is covered too. The empty name stays the sentinel for `h::none()` and renders nothing; only `attr` and `flag` reject it. The panic message names the value, for example `dope/html: invalid attribute name "a b"`.

### `Html` stays public, with `to_str()`

`h::Html{value: ...}` stays public and documented: it is as explicit as `h::raw`, and the guides say the two are the same. `Html` gains `to_str()`, which returns the markup. dope's own code reads markup through it, and the guides recommend it. Because Ard uses a struct's `to_str()` for string interpolation, `"{html}"` also gives the markup.

### Datastar expressions stay code

The expressions passed to `ds::on`, `ds::show`, `ds::text`, `ds::class`, `ds::attr`, `ds::init`, and `ds::effect` are JavaScript by design and are not escaped or checked. User data reaches them as signals, as text, or through `query:`.

## Alternatives Considered

- **Drop invalid attributes instead of panicking.** Rejected: a dropped attribute fails silently, possibly as a missing guard or a broken binding, while a panic finds the bug on the first render.
- **Seal `Html` as a Go type in `ffi/`.** Ard has no private fields, and a public struct can't have a field of a private type. A Go type with an unexported field would make unescaped markup reachable only through `h::raw`, but it is a breaking change and routes every render through Go. Rejected for now.

## Consequences

- An action URL built from user data can't run script. It is still requested as given, so a URL taken whole from user data can name any route, or another origin.
- A bad tag or attribute name is a panic on first render, not markup. Apps that build names from data must validate them first.
- Constructing `h::Html` directly remains a way to insert unescaped markup, as `h::raw` is.
- `to_str()` is additive; `.value` still works.

## Related

- [docs/html-datastar.md](../html-datastar.md#escaping)
- [docs/security-auth.md](../security-auth.md#escaping)
