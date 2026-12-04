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

// Headers: an object, or a function per call, which may be async.
configure({ headers: { "X-Client-Version": "4" } });
configure({ headers: () => ({ Authorization: "Bearer token" }) });
configure({ headers: async () => ({ Authorization: "Bearer token" }) });
configure({ headers: undefined });
// @ts-expect-error: header values are strings
configure({ headers: { "X-Retries": 3 } });
