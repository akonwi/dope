// @ts-check
import { todos, Todos, RpcError } from "/_dope/rpc.js";

const list = /** @type {HTMLUListElement} */ (document.querySelector("#list"));
const form = /** @type {HTMLFormElement} */ (document.querySelector("#add"));
const search = /** @type {HTMLInputElement} */ (document.querySelector("#search"));
const error = /** @type {HTMLElement} */ (document.querySelector("#error"));
const stats = /** @type {HTMLElement} */ (document.querySelector("#stats"));

const priorityName = Object.fromEntries(Object.entries(Todos.Priority).map(([name, value]) => [value, name]));
const report = (/** @type {unknown} */ e) => {
  error.textContent = e instanceof RpcError ? `RPC failed (${e.status}): ${e.message}` : String(e);
};

/** @param {import("/_dope/rpc.js").Todos.Todo[]} items */
function renderList(items) {
  list.replaceChildren(...items.map((todo) => {
    const li = document.createElement("li");
    li.className = todo.done ? "done" : "";
    li.innerHTML = `<label><input type="checkbox" ${todo.done ? "checked" : ""}> <span></span></label>
      <em class="p-${priorityName[todo.priority]}">${priorityName[todo.priority]}</em><button aria-label="Delete">×</button>`;
    /** @type {HTMLElement} */ (li.querySelector("span")).textContent = todo.title;
    /** @type {HTMLElement} */ (li.querySelector("input")).onchange = async () => {
      const result = await todos.toggle({ id: todo.id });
      if (result.err) error.textContent = `No todo with id ${result.err.id}`;
    };
    /** @type {HTMLElement} */ (li.querySelector("button")).onclick = () => todos.remove({ id: todo.id }).catch(report);
    return li;
  }));
}

// Live data: the server pushes fresh values after every change, from any tab.
todos.watch_stats({}, (s) => { stats.textContent = `${s.open} open of ${s.total}`; }, { onError: report });

let stopSearch = todos.watch_search({ query: null }, renderList, { onError: report });
search.oninput = () => {
  stopSearch();
  stopSearch = todos.watch_search({ query: search.value || null }, renderList, { onError: report });
};

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const data = new FormData(form);
  const priority = Todos.Priority[/** @type {keyof typeof Todos.Priority} */ (data.get("priority"))];
  try {
    const result = await todos.add({ todo: { title: String(data.get("title")), priority, note: null } });
    if (result.err) {
      error.textContent = `${result.err.field}: ${result.err.message}`;
    } else {
      error.textContent = "";
      form.reset();
    }
  } catch (e) {
    report(e);
  }
});
