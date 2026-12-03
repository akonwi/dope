package main

// The long-running processes dope starts (the app under dope dev and
// dope export, the frontend's dev server, and its package install) must
// not outlive dope. When dope exits normally it stops them itself; when it
// is killed with SIGKILL or crashes, startOwned has arranged for them to be
// stopped anyway:
//
//   - Linux: the kernel sends them SIGTERM (Pdeathsig) when dope dies
//     (children_linux.go).
//   - Other Unix systems, such as macOS: a watchdog process sends them
//     SIGTERM, then SIGKILL (watchdog_unix.go).
//
// SIGTERM is what dope sends on a normal stop: the app shuts down
// gracefully, and run.mjs closes Vite. dope's own connections to them died
// with dope, so there is nothing left to drain.
//
// startOwned(cmd) starts cmd like cmd.Start. Call release once cmd.Wait has
// returned.
