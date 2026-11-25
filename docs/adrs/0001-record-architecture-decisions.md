# 0001: Record Architecture Decisions

## Status

Accepted

## Context

dope spans an Ard library (`dope`, `dope/html`, `dope/datastar`, `dope/live`, `dope/markdown`), a Go CLI that links the Ard compiler, generated code in every app, and a browser client. Many of its choices are not visible from the code alone: why procedures are found by convention, why unions can't cross the wire, why Dram is pinned by commit. Some of them depend on decisions recorded elsewhere, in Ard's and Dram's ADRs.

Without a decision log, contributors have to reconstruct that reasoning from commits and old conversations, and decisions get revisited without their original context.

## Decision

Use Architecture Decision Records (ADRs) for significant decisions that affect dope's architecture, public API, wire format, generated code, CLI behavior, or long-term conventions.

ADRs live in `docs/adrs/` and use sequential filenames:

```text
NNNN-short-title.md
```

Each ADR uses this structure:

- `# NNNN: Title`
- `## Status`
- `## Context`
- `## Decision`
- `## Consequences`
- `## Related`

`## Alternatives Considered` and `## Non-goals` may be added where they help.

The statuses are `Proposed`, `Accepted`, `Superseded`, and `Deprecated`. Accepted ADRs are historical records. A later decision amends or supersedes an earlier ADR instead of rewriting it. An amending ADR's status says so with a relative link, for example `Accepted. Amends [0005](./0005-check-rpc-arguments-against-their-ard-types.md).`, and the amended ADR's status points back to it.

Decisions made in Ard or Dram are linked, not repeated.

## Consequences

- Durable decisions and their rationale have one discoverable home.
- Contributors add an ADR when a change establishes or revises architecture, public API, the wire format, or a long-lived convention. Implementation details that don't change those don't need one.
- Guides describe how dope works today. Design notes in [docs/internals.md](../internals.md) link to the ADRs behind them.
- The log needs light maintenance as decisions are amended, superseded, or deprecated.

## Related

- [Ard ADR 0001: Record Architecture Decisions](https://github.com/akonwi/ard/blob/main/docs/adrs/0001-record-architecture-decisions.md)
- [Dram ADR 0001: Record Architecture Decisions](https://github.com/akonwi/dram/blob/main/docs/adrs/0001-record-architecture-decisions.md)
- [CONTRIBUTING.md](../../CONTRIBUTING.md)
