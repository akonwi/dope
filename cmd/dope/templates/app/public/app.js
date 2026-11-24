// @ts-check
// The generated client for rpc/*.ard (`dope gen` writes it to gen/client/;
// the app serves it at /_dope/rpc.js). Types: gen/client/rpc.d.ts.
import { counter, RpcError } from "/_dope/rpc.js";

const count = /** @type {HTMLElement} */ (document.querySelector("#rpc-count"));
const decrement = /** @type {HTMLButtonElement} */ (document.querySelector("#decrement"));

const report = (/** @type {unknown} */ e) => {
  console.error(e instanceof RpcError ? `RPC failed (${e.status}): ${e.message}` : e);
};

// A live subscription: the server pushes the count now and after every change.
counter.watch({}, (value) => { count.textContent = String(value); }, { onError: report });

// A one-shot call; the watch above shows the result.
decrement.onclick = () => counter.increment({ by: -1 }).catch(report);
