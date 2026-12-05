// Compile-time checks of when the generated client lets arguments be left
// out; `tsc -p .` checks this file, nothing runs it.
import { todos, Todos } from "/_dope/rpc.js";

type Stats = Todos.Stats;
type Todo = Todos.Todo;

// No parameters, or only optional ones: no arguments needed.
export const stats: Promise<Stats> = todos.stats();
export const all: Promise<Todo[]> = todos.search();
export const some: Promise<Todo[]> = todos.search({ query: "milk" });
export const signal = todos.search(undefined, { signal: new AbortController().signal });

// A required parameter: the arguments are too.
// @ts-expect-error: toggle needs { id }
todos.toggle();
// @ts-expect-error: toggle needs { id }
todos.toggle({});

// Subscriptions take undefined for no arguments, since onValue follows.
todos.watch_stats(undefined, (value: Stats) => value.open)();
todos.watch_search(undefined, (value: Todo[]) => value.length)();
todos.watch_search({ query: null }, (value: Todo[]) => value.length)();
// @ts-expect-error: onValue is required
todos.watch_search(undefined);
