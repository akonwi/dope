//go:build unix && !linux

package main

import "os/exec"

// startOwned lists the child with the watchdog, which stops it if dope
// dies.
func startOwned(cmd *exec.Cmd) (release func(), err error) {
	ensureWatchdog() // before the child exists, to list it at once
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	watch('+', pid)
	return func() { watch('-', pid) }, nil
}
