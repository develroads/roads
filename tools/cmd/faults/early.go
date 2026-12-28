package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A test that has said t.Error has failed, whatever it does after that, and the matrix of a slow one goes on for a minute. So a run over a planted fault
// is stopped there. It is testing itself that marks what t.Error says (go test -json, OutputType), and not the words: what a test logs or prints is
// none, and a run without a fault that has one and passes stops the whole.

// event is a line of go test -json.
type event struct {
	Action, Test, Output, OutputType string
}

var saidRE = regexp.MustCompile(`^\s*\S+\.go:\d+: `)

// failed is whether e is a test's t.Error or t.Fatal, and whose.
func (e event) failed() (test string, ok bool) {
	test, _, _ = strings.Cut(e.Test, "/")
	return test, e.Action == "output" && e.OutputType == "error" && test != "" && saidRE.MatchString(e.Output)
}

// rest is how long what follows the first line of an error may take to come: it is written at once.
const rest = 100 * time.Millisecond

// watched runs go test -json with args for the copy in dir, and gives what go test would print. early: it ends at the first t.Error, with all that it began.
// said is the test that has said it, "" where none has.
func watched(dir, at string, early bool, args ...string) (out, said string, code int, err error) {
	cmd := command(dir, at, "go", append([]string{"test", "-json"}, args...)...)
	temp := dir + ".tmp" // a test that is stopped does not take away what it made
	if err := os.MkdirAll(temp, 0o755); err != nil {
		return "", "", 0, err
	}
	cmd.Env = append(cmd.Env, "TMPDIR="+temp)
	cmd.WaitDelay = time.Second
	from, to, err := os.Pipe()
	if err != nil {
		return "", "", 0, err
	}
	defer from.Close()
	cmd.Stdout, cmd.Stderr = to, to
	stop, err := begin(cmd)
	to.Close()
	if err != nil {
		return "", "", 0, err
	}
	var all []event
	passed := map[string]bool{}
	stopped := false
	for r := bufio.NewReader(from); ; {
		l, err := r.ReadString('\n')
		var e event
		if json.Unmarshal([]byte(l), &e) != nil || e.Action == "" { // go's own words
			e = event{Output: l}
		}
		if all = append(all, e); e.Action == "pass" || e.Action == "skip" {
			passed[e.Test] = true
		}
		if test, ok := e.failed(); ok && said == "" {
			if said = test; early {
				stopped = true
				time.AfterFunc(rest, stop)
			}
		}
		if err != nil {
			if err != io.EOF {
				stop()
				return "", "", 0, errors.Join(err, cmd.Wait())
			}
			break
		}
	}
	err = cmd.Wait()
	stop() // what it left behind, and the end of the list of those that run
	if err2 := cleared(temp); err2 != nil {
		return "", "", 0, err2
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		code, err = ee.ExitCode(), nil
	}
	var b strings.Builder
	for _, e := range all {
		if top, _, _ := strings.Cut(e.Test, "/"); top == "" || !passed[top] { // of one that passes go test says nothing
			b.WriteString(e.Output)
		}
	}
	if stopped {
		if !strings.Contains(b.String(), "\n--- FAIL: "+said+" (") {
			fmt.Fprintf(&b, "\n--- FAIL: %s (stopped at its first error)\n", said)
		}
		code = 1
	}
	return b.String(), said, code, err
}

var running struct {
	sync.Mutex
	groups map[int]bool
}

// begin starts cmd as a group of its own. stop ends all of that group, once.
func begin(cmd *exec.Cmd) (stop func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	running.Lock()
	defer running.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	if running.groups == nil {
		running.groups = map[int]bool{}
	}
	running.groups[pid] = true
	return func() {
		running.Lock()
		defer running.Unlock()
		if running.groups[pid] {
			syscall.Kill(-pid, syscall.SIGKILL)
			delete(running.groups, pid)
		}
	}, nil
}

// stopAll ends every group that runs, and lets none begin: the terminal's own signal does not reach them.
func stopAll() {
	running.Lock()
	for pid := range running.groups {
		syscall.Kill(-pid, syscall.SIGKILL)
	}
}

// cleared takes dir away, with what a stopped test has shut.
func cleared(dir string) error {
	err := os.RemoveAll(dir)
	for range 20 {
		if err == nil {
			return nil
		}
		filepath.WalkDir(dir, func(path string, e fs.DirEntry, _ error) error {
			if e != nil && e.IsDir() {
				os.Chmod(path, 0o700)
			}
			return nil
		})
		time.Sleep(rest / 2) // one that ends may still write
		err = os.RemoveAll(dir)
	}
	return err
}
