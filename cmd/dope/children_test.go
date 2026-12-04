//go:build unix

package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The tests start the test binary as a stand-in for dope, chosen by
// $DOPE_TEST_HELPER, then kill it.
const helperEnv = "DOPE_TEST_HELPER"

func TestMain(m *testing.M) {
	switch {
	case os.Getenv(watchdogEnv) == "1":
		runWatchdog()
		os.Exit(0)
	case os.Getenv(helperEnv) == "main": // dope itself
		main()
		os.Exit(0)
	case os.Getenv(helperEnv) == "owned":
		helperOwned()
	case os.Getenv(helperEnv) == "watchdog":
		helperWatchdog()
	case os.Getenv(helperEnv) == "app":
		helperApp()
	}
	os.Exit(m.Run())
}

// helperOwned starts `sleep` with startOwned, prints its pid, and waits to
// be killed.
func helperOwned() {
	cmd := exec.Command("sleep", "60")
	if _, err := startOwned(cmd); err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	fmt.Println(cmd.Process.Pid)
	time.Sleep(time.Hour)
}

// helperWatchdog lists two children with the watchdog: one that ignores
// SIGTERM, and one it unlists again. It prints their pids and waits to be
// killed.
func helperWatchdog() {
	stubborn := exec.Command("sh", "-c", "trap '' TERM; exec sleep 60")
	released := exec.Command("sleep", "60")
	for _, cmd := range []*exec.Cmd{stubborn, released} {
		if err := cmd.Start(); err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		watch('+', cmd.Process.Pid)
	}
	watch('-', released.Process.Pid)
	fmt.Println(stubborn.Process.Pid, released.Process.Pid)
	time.Sleep(time.Hour)
}

// startHelper starts the test binary in a helper mode and returns it with
// the first line it prints.
func startHelper(t *testing.T, mode string) (*exec.Cmd, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || strings.HasPrefix(line, "error:") {
		t.Fatalf("helper %s: %q, %v", mode, line, err)
	}
	return cmd, strings.TrimSpace(line)
}

// alive reports whether pid is a running process (not gone, not a zombie).
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// waitGone fails unless every pid has exited within timeout.
func waitGone(t *testing.T, timeout time.Duration, pids ...int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var left []int
		for _, pid := range pids {
			if alive(pid) {
				left = append(left, pid)
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, pid := range left {
				syscall.Kill(pid, syscall.SIGKILL)
			}
			t.Fatalf("still running %s after dope died: %v", timeout, left)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func killHelper(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
}

// A child started with startOwned is stopped when dope is killed.
func TestOwnedChildStopsWhenDopeIsKilled(t *testing.T) {
	helper, line := startHelper(t, "owned")
	child, _ := strconv.Atoi(line)
	if !alive(child) {
		t.Fatalf("child %d isn't running", child)
	}
	killHelper(t, helper)
	waitGone(t, 5*time.Second, child)
}

// The watchdog (used where there's no Pdeathsig, as on macOS) stops listed
// children when dope is killed, with SIGKILL if SIGTERM doesn't, and
// leaves unlisted ones alone.
func TestWatchdogStopsListedChildren(t *testing.T) {
	helper, line := startHelper(t, "watchdog")
	var stubborn, released int
	if _, err := fmt.Sscan(line, &stubborn, &released); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	t.Cleanup(func() { syscall.Kill(stubborn, syscall.SIGKILL); syscall.Kill(released, syscall.SIGKILL) })
	killHelper(t, helper)
	waitGone(t, watchdogGrace+3*time.Second, stubborn)
	if !alive(released) {
		t.Errorf("the watchdog stopped unlisted child %d", released)
	}
}

// dope dev's app and Vite are stopped when dope dev is killed with SIGKILL,
// and still stopped gracefully when it gets SIGTERM.
func TestDevStopsChildren(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the examples")
	}
	for _, tool := range []string{ardBinary(), "pgrep"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	t.Run("notes/SIGKILL", func(t *testing.T) {
		notes := filepath.Join("..", "..", "examples", "notes")
		if _, err := exec.LookPath("bun"); err != nil {
			t.Skip("needs bun")
		}
		if _, err := os.Stat(filepath.Join(notes, "web", "node_modules")); err != nil {
			t.Skip("install examples/notes/web first, e.g. by running dope dev on it")
		}
		dope, port, children := startDev(t, notes)
		if len(children) < 2 {
			t.Fatalf("want the app and Vite, got children %v", children)
		}
		killHelper(t, dope)
		waitGone(t, 5*time.Second, children...)
		// The next dope dev can take the port.
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
	})
	t.Run("todos/SIGTERM", func(t *testing.T) {
		dope, _, children := startDev(t, filepath.Join("..", "..", "examples", "todos"))
		if len(children) < 1 {
			t.Fatal("no app child")
		}
		dope.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- dope.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("dope dev exited with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("dope dev didn't exit within 10s of SIGTERM")
		}
		for _, pid := range children {
			if alive(pid) {
				syscall.Kill(pid, syscall.SIGKILL)
				t.Errorf("child %d outlived dope dev", pid)
			}
		}
	})
}

// startDev runs dope dev on dir and waits until the app answers. It
// returns dope, its port, and the pids of its children.
func startDev(t *testing.T, dir string) (*exec.Cmd, int, []int) {
	t.Helper()
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "dev", dir, "--port", strconv.Itoa(port))
	// dope dev's temporary directory outlives a SIGKILL; put it in the
	// test's.
	cmd.Env = append(os.Environ(), helperEnv+"=main", "TMPDIR="+t.TempDir())
	var out lockedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	// Children that outlive dope keep its output open; don't wait on them.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Logf("dope dev output:\n%s", out.String())
		}
	})
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	// A request made during the first build can be held until dope dev's
	// 30s timeout; ask again instead.
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s didn't answer 200: %v", url, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	listed, err := exec.Command("pgrep", "-P", strconv.Itoa(cmd.Process.Pid)).Output()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	var children []int
	for _, field := range strings.Fields(string(listed)) {
		pid, _ := strconv.Atoi(field)
		children = append(children, pid)
	}
	return cmd, port, children
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
