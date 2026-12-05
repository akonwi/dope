import { useEffect, useState, type FormEvent } from "react";
import { notes, RpcError, type Notes } from "./gen/rpc";
import { Link, navigate, usePath } from "./router";

// Every note, kept current by a live subscription (rpc/notes.ard `watch`).
function useNotes(): Notes.Note[] | null {
  const [all, setAll] = useState<Notes.Note[] | null>(null);
  useEffect(() => notes.watch({}, setAll), []);
  return all;
}

export function App() {
  const path = usePath();
  const all = useNotes();
  const match = /^\/notes\/(\d+)$/.exec(path);
  return (
    <main>
      <h1>notes</h1>
      <p className="sub">
        React, bundled by dope · <a href="/server/">server-rendered version</a> · <a href="/stats/">stats</a>
      </p>
      {all === null ? <p>Loading…</p> : match ? <Detail id={Number(match[1])} all={all} /> : <List all={all} />}
    </main>
  );
}

function List({ all }: { all: Notes.Note[] }) {
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const result = await notes.add({ text });
    if (result.err !== undefined) {
      setError(result.err.message);
    } else {
      setText("");
      setError("");
    }
  };
  return (
    <>
      <form onSubmit={submit}>
        <input value={text} onChange={(event) => setText(event.target.value)} placeholder="Write a note" aria-label="Note" />
        <button>Add</button>
      </form>
      <p id="error" role="alert">{error}</p>
      <ul id="list">
        {all.map((note) => (
          <li key={note.id} className={note.pinned ? "pinned" : ""}>
            <Link to={`/notes/${note.id}`}>{note.text}</Link>
            <button onClick={() => notes.toggle_pin({ id: note.id }).catch(report)}>{note.pinned ? "Unpin" : "Pin"}</button>
          </li>
        ))}
      </ul>
      <footer id="count">{all.length} notes</footer>
    </>
  );
}

function Detail({ id, all }: { id: number; all: Notes.Note[] }) {
  const note = all.find((n) => n.id === id);
  if (note === undefined) {
    return (
      <p id="detail">
        No note {id}. <Link to="/">All notes</Link>
      </p>
    );
  }
  return (
    <section id="detail">
      <h2>{note.text}</h2>
      <p>{note.pinned ? "Pinned" : "Not pinned"}</p>
      <button
        onClick={async () => {
          await notes.remove({ id });
          navigate("/");
        }}
      >
        Delete
      </button>{" "}
      <Link to="/">All notes</Link>
    </section>
  );
}

function report(error: unknown) {
  console.error(error instanceof RpcError ? `RPC failed (${error.status}): ${error.message}` : error);
}
