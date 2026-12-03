//go:build unix

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// The watchdog is dope itself, started with $DOPE_WATCHDOG set. It reads
// "+PID" and "-PID" lines from a pipe whose other end only dope holds, and
// when the pipe closes (dope has exited, however it ended) it stops the
// processes still listed. On a normal exit dope has stopped and unlisted
// them already, so the watchdog just exits.
const watchdogEnv = "DOPE_WATCHDOG"

// watchdogGrace is how long the watchdog waits after SIGTERM before
// SIGKILL, as dope does on a normal stop.
const watchdogGrace = 2 * time.Second

// runWatchdog is the watchdog's main.
func runWatchdog() {
	// It has its own process group, out of reach of the terminal's Ctrl-C
	// and SIGHUP, and ignores the signals that stop dope (`pkill dope`
	// matches it too): it exits once dope has.
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	pids := map[int]bool{}
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		line := lines.Text()
		if len(line) < 2 {
			continue
		}
		pid, err := strconv.Atoi(line[1:])
		if err != nil || pid <= 0 {
			continue
		}
		switch line[0] {
		case '+':
			pids[pid] = true
		case '-':
			delete(pids, pid)
		}
	}
	for pid := range pids {
		syscall.Kill(pid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(watchdogGrace)
	for len(pids) > 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		for pid := range pids {
			if syscall.Kill(pid, 0) == syscall.ESRCH {
				delete(pids, pid)
			}
		}
	}
	for pid := range pids {
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

var watchdog struct {
	once sync.Once
	mu   sync.Mutex
	pipe *os.File // nil when the watchdog didn't start
}

// ensureWatchdog starts the watchdog the first time. Without one, dope
// still runs, but its children outlive it if it's killed.
func ensureWatchdog() {
	watchdog.once.Do(func() {
		pipe, err := startWatchdog()
		if err != nil {
			fmt.Fprintf(os.Stderr, "dope: can't start the watchdog that stops dope's processes if dope is killed: %v\n", err)
			return
		}
		watchdog.pipe = pipe
	})
}

// watch lists (op '+') or unlists (op '-') a child with the watchdog.
//
// Two windows remain, each a pipe write long: a child started but not
// yet listed when dope dies is left running, and a child reaped but not
// yet unlisted is signalled by PID, which the system could have given to
// another process in between.
func watch(op byte, pid int) {
	ensureWatchdog()
	watchdog.mu.Lock()
	defer watchdog.mu.Unlock()
	if watchdog.pipe != nil {
		fmt.Fprintf(watchdog.pipe, "%c%d\n", op, pid)
	}
}

// startWatchdog starts the watchdog and returns the end of its pipe that
// dope writes. Go opens the pipe close-on-exec, so no other child inherits
// it and keeps it open.
func startWatchdog() (*os.File, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cmd := exec.Command(exe)
	cmd.Args = []string{exe, "watchdog"} // for ps; $DOPE_WATCHDOG selects the mode
	cmd.Env = append(os.Environ(), watchdogEnv+"=1")
	cmd.Stdin = r
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		w.Close()
		return nil, err
	}
	go func() {
		// It exits only when dope has, unless something went wrong.
		err := cmd.Wait()
		fmt.Fprintf(os.Stderr, "dope: the watchdog that stops dope's processes if dope is killed exited: %v\n", err)
	}()
	return w, nil
}
