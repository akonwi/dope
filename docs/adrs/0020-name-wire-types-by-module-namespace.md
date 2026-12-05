# 0020: Name Wire Types by Module Namespace

## Status

Accepted. Amends [0003](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md) and [0004](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md).

## Context

The generated client declared every struct and enum under its bare Ard name (`Todo`, `Priority`), in one scope for the whole app. When two types had the same name, the one reached later was prefixed with its module path (`GeometryUnitsUnit`). Which one came later depended on the order of procedures and modules, so reordering procedures or adding a module could rename a TypeScript type that browser code imported. Apps kept names stable by renaming or centralizing shared types.

Ard names a type by its module (`todos::Todo`), and wire types often live outside `rpc/`, in modules shared with pages (`models/views.ard`), or in dependency packages.

## Decision

- **Every wire type is in its module's namespace.** The `.d.ts` declares `export declare namespace Todos { export interface Todo … }`, and types are used as `Todos.Todo`, including generic instances (`Shapes.Page<Shapes.Shape>`).
- **The namespace** is the module's path within the app, without a leading `rpc/`, in PascalCase: `rpc/todos.ard` and `todos.ard` are both `Todos`, `models/views.ard` is `ModelsViews`. A dependency's module is named by the path the app imports it by (`geometry/units` is `GeometryUnits`), and a module of a package the app doesn't depend on directly by its path within that package.
- **Enums are values too.** A namespace that has enums is also a frozen object in `rpc.js`, so code reads `Todos.Priority.high`. A namespace with only types has no value; under `verbatimModuleSyntax` it is imported with `import { type ModelsViews }`.
- **Clashes fail generation** instead of renaming. Modules that share a namespace may not both define a type of one name, and a namespace may not take a name the client already exports (`RpcError`, `CallOptions`, `WatchOptions`, `HeadersOption`, `Unsubscribe`, `configure`, or a procedure group), nor a generic struct's type parameter. The error names both types.
- Procedure groups (`todos.add(...)`), the wire format, the argument schema, and `gen/rpc.ard` are unchanged: this is a change to TypeScript and JavaScript names only.

## Alternatives Considered

- **Flat prefixed names** (`TodosTodo`, `TodosPriority.high`). No namespaces and plain `import type`, but every name stutters and apps alias them back.
- **Types under each procedure group** (`todos.Todo`, `todos.Priority.high`). Neat for types in rpc modules, but types from other modules and packages would need objects of their own that have no procedures, and procedures and enums would share one set of names.
- **Keep bare names and fail on any clash.** Stable, but apps would still rename types to avoid clashes that Ard's modules already resolve.

## Consequences

- A type's TypeScript name depends only on its module and Ard name. Reordering procedures or adding modules never renames one.
- Breaking: every app that imports type or enum names changes its imports (`import { todos, Todos }`, `Todos.Todo`). Apps can alias names they use often (`type Todo = Todos.Todo`). Released as 0.5.0.
- `todos` (procedures) and `Todos` (types) differ only in case.

## Related

- [docs/rpc.md](../rpc.md#typescript-names)
- [docs/internals.md](../internals.md#code-generation)
