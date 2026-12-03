//go:build !unix

package main

import "os/exec"

// startOwned only starts the child: on Windows, a child dope doesn't stop
// itself outlives it.
func startOwned(cmd *exec.Cmd) (release func(), err error) {
	return func() {}, cmd.Start()
}

const watchdogEnv = "DOPE_WATCHDOG"

func runWatchdog() {}
