// The generated client: `dope gen` writes it to src/gen/ from rpc/*.ard.
import { notes } from "./gen/rpc";

const out = document.getElementById("stats")!;
notes.watch_stats({}, (stats) => {
  out.textContent = `${stats.total} notes, ${stats.pinned} pinned`;
});
