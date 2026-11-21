// @ts-check
import { todos, Priority, RpcError } from "/_still/rpc.js";

const list = /** @type {HTMLUListElement} */ (document.querySelector("#list"));
const form = /** @type {HTMLFormElement} */ (document.querySelector("#add"));
const search = /** @type {HTMLInputElement} */ (document.querySelector("#search"));
const error = /** @type {HTMLElement} */ (document.querySelector("#error"));
const stats = /** @type {HTMLElement} */ (document.querySelector("#stats"));

const priorityName = Object.fromEntries(Object.entries(Priority).map(([name, value]) => [value, name]));

async function render() {
  const items = await todos.search({ query: search.value || null });
  list.replaceChildren(...items.map((todo) => {
    const li = document.createElement("li");
    li.className = todo.done ? "done" : "";
    li.innerHTML = `<label><input type="checkbox" ${todo.done ? "checked" : ""}> <span></span></label>
      <em class="p-${priorityName[todo.priority]}">${priorityName[todo.priority]}</em><button aria-label="Delete">×</button>`;
    /** @type {HTMLElement} */ (li.querySelector("span")).textContent = todo.title;
    /** @type {HTMLElement} */ (li.querySelector("input")).onchange = async () => {
      const result = await todos.toggle({ id: todo.id });
      if (result.err) error.textContent = `No todo with id ${result.err.id}`;
      render();
    };
    /** @type {HTMLElement} */ (li.querySelector("button")).onclick = async () => {
      await todos.remove({ id: todo.id });
      render();
    };
    return li;
  }));
  const s = await todos.stats();
  stats.textContent = `${s.open} open of ${s.total}`;
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const data = new FormData(form);
  const priority = Priority[/** @type {keyof typeof Priority} */ (data.get("priority"))];
  const result = await todos.add({ todo: { title: String(data.get("title")), priority, note: null } });
  if (result.err) {
    error.textContent = `${result.err.field}: ${result.err.message}`;
  } else {
    error.textContent = "";
    form.reset();
  }
  render();
});

search.oninput = () => render();

render().catch((e) => {
  error.textContent = e instanceof RpcError ? `RPC failed (${e.status}): ${e.message}` : String(e);
});
