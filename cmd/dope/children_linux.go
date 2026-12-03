package main

import (
	"os/exec"
	"runtime"
	"sync"
	"syscall"
)

// startOwned sets Pdeathsig, so the kernel sends the child SIGTERM when
// dope dies.
func startOwned(cmd *exec.Cmd) (release func(), err error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
	done := make(chan error, 1)
	spawner() <- func() { done <- cmd.Start() }
	return func() {}, <-done
}

// Pdeathsig fires when the thread that started the child exits, not the
// process. Go may end a thread while dope runs (one a goroutine locked and
// didn't unlock), so children are started on a thread that lives as long
// as dope: one locked to a goroutine that never returns.
var spawner = sync.OnceValue(func() chan<- func() {
	starts := make(chan func())
	go func() {
		runtime.LockOSThread()
		for start := range starts {
			start()
		}
	}()
	return starts
})
