// Compile-time checks of the generated client's configure(); `tsc -p .`
// checks this file, nothing runs it.
import { configure } from "/_dope/rpc.js";

configure({ baseUrl: "https://api.example.com/_rpc", credentials: "include" });
configure({ credentials: "same-origin" });
configure({ credentials: "omit", fetch: (input, init) => fetch(input, init) });
configure({});

// @ts-expect-error: credentials is a RequestCredentials value
configure({ credentials: "always" });

// @ts-expect-error: withCredentials is EventSource's; the client derives it from credentials
configure({ withCredentials: true });
