# 0007: Build HTML with Named-Argument Element Functions

## Status

Accepted

## Context

Pages and Datastar patches are rendered by the same Ard functions ([0002](./0002-build-apps-as-one-binary-on-dram.md)), so dope needs a way to write HTML in Ard that is safe by default and reads well at the size of a real page.

Ard shapes what such an API can look like:

- There are no default parameters or variadics. Nullable parameters work as optional named arguments: callers omit any, pass them in any order, and pass plain values, which are wrapped (Ard ADR 0041).
- `select`, `type`, and `for` are keywords, even as argument labels.
- A bare `match` can't be a list element. In parentheses it parses, but `ard format` refuses to format the file.
- A union such as `type Node = Str | Html` works as a parameter type, but lists aren't covariant: `[Html]` isn't a `[Node]`.

The first version had positional helpers for single attributes. It was replaced by the API below. In that redesign, two further changes were proposed and declined by the user: accepting `Str | Html` children so `h::text` could go, and Datastar-specific named arguments such as `on_click:` in place of `attrs: [ds::on(...)]`.

## Decision

`dope/html` (imported as `h`) has one function per common element, taking only optional named arguments.

- Every element takes `children`, `text` (escaped, rendered before `children`), `id`, `class` (left out when empty), `title`, `role`, `style`, `hidden`, `aria_label`, and `attrs` for anything else.
- Elements with their own attributes take them by name: `a(href:, target:, rel:)`, `input(type_:, name:, value:, checked:, ...)`, and so on. Keywords get a trailing underscore: `h::select_`, `type_:`, `for_:`.
- Boolean attributes render only when true.
- `h::el(tag, ...)` and `h::void_el(tag, ...)` cover any other element.
- Text is escaped. `h::text` makes a text node; `h::raw` inserts trusted markup without escaping.
- `attrs` takes `h::Attr` values from `h::attr`, `h::flag`, `h::aria`, and the Datastar helpers in `dope/datastar` (`ds::on`, `ds::bind`, `ds::show`, ...). Datastar stays in `attrs`.
- Conditionals have helpers so they don't need a `match` in a list: `h::classes`, `h::attr_if`, `h::when`, and `h::each` for lists.
- `h::document` builds the page shell; `h::fragment` joins nodes.

## Alternatives Considered

- **`Str | Html` children, removing `h::text`.** Declined by the user; `h::text` stays.
- **Named Datastar arguments (`on_click:`, `show:`).** Declined by the user; Datastar attributes stay in `attrs`.
- **Positional single-attribute helpers.** The original API, replaced by named arguments.

## Consequences

- Text and attribute values are HTML-escaped unless an app uses `h::raw` (or builds `h::Html` directly), so data can't inject markup. Escaping doesn't validate URLs, styles, or Datastar expressions; those must come from trusted values.
- Adding an attribute to an element is an additive change to its signature.
- Datastar is one set of attribute helpers among others; `dope/html` doesn't depend on it.
- Attribute names passed to `h::attr` and the Datastar helpers are written as given, not escaped. They should come from code, not from user input.

## Related

- [docs/html-datastar.md](../html-datastar.md)
- [Ard ADR 0041: Use Nullable Parameter Call Sugar](https://github.com/akonwi/ard/blob/main/docs/adrs/0041-use-nullable-parameter-call-sugar.md)
