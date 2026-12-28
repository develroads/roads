package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, name, s string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(s), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func there(name string) bool { _, err := os.Lstat(name); return err == nil }

// TestBound: a cache that is too large begins anew from the warm one, which stays as it is, and one that is not is left.
func TestBound(t *testing.T) {
	top := t.TempDir()
	warm, dir := filepath.Join(top, "warm"), filepath.Join(top, "0")
	write(t, warm+"/ab/std", "12345")
	if err := os.Symlink(warm, cacheOf(dir)); err != nil {
		t.Fatal(err)
	}
	if err := renew(warm, dir); err != nil {
		t.Fatal(err)
	}
	write(t, cacheOf(dir)+"/ab/fault", "123")
	for max, stays := range map[int64]bool{8: true, 7: false} {
		write(t, cacheOf(dir)+"/ab/fault", "123")
		if err := bound(warm, dir, max); err != nil || there(cacheOf(dir)+"/ab/fault") != stays || !there(cacheOf(dir)+"/ab/std") || there(warm+"/ab/fault") {
			t.Errorf("%d: %v", max, err)
		}
	}
	if n, err := sizeOf(warm); n != 5 || err != nil {
		t.Error(n, err)
	}
	if err := bound(warm, top+"/none", 1); err == nil {
		t.Error("no cache at all")
	}
}

// TestOwnCache: what a copy builds goes into its cache, and not into the machine's.
func TestOwnCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "0")
	write(t, dir+"/x", "")
	machine, _, err := sh(dir, dir, "go", "env", "GOCACHE")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cacheOf(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if s, _, err := sh(dir, dir, "go", "env", "GOCACHE"); err != nil || strings.TrimSpace(s) != cacheOf(dir) || s == machine {
		t.Errorf("%q, %v", s, err)
	}
}

// TestSweep: what a killed run has left goes; what runs, what is another machine's and what has no marker of ours stays.
func TestSweep(t *testing.T) {
	temp := t.TempDir()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	ended := exec.Command("go", "version")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	gone := ended.Process.Pid
	for name, s := range map[string]string{"faults1": fmt.Sprintln(gone, host), "faults2": fmt.Sprintln(gone, "x"+host), "faults3": "", "other1": fmt.Sprintln(gone, host)} {
		write(t, filepath.Join(temp, name, marker), s)
	}
	write(t, temp+"/faults1/0.cache/ab/x", "x")
	if err := os.Chmod(temp+"/faults1/0.cache/ab", 0); err != nil { // as a test that was stopped leaves it
		t.Fatal(err)
	}
	write(t, temp+"/faults4/x", "x")
	// what came back after its directory was taken away: no marker, and the name says whose it was
	back, young, runs := fmt.Sprintf("faults-a-b-%d-17", gone), fmt.Sprintf("faults-a-b-%d-18", gone), fmt.Sprintf("faults-a-b-%d-19", os.Getpid())
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{back, young, runs, "faults4"} {
		write(t, filepath.Join(temp, name, "x"), "x")
		if name != young {
			if err := os.Chtimes(filepath.Join(temp, name), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	mine, err := place(temp)
	if err != nil {
		t.Fatal(err)
	}
	sweep(temp)
	for name, stays := range map[string]bool{"faults1": false, "faults2": true, "faults3": true, "faults4": true, "other1": true, filepath.Base(mine): true, back: false, young: true, runs: true} {
		if there(filepath.Join(temp, name)) != stays {
			t.Errorf("%s: %v", name, !stays)
		}
	}
	if w := namedRE.FindStringSubmatch(filepath.Base(mine)); w == nil || w[1] != fmt.Sprint(os.Getpid()) || !strings.HasPrefix(filepath.Base(mine), "faults-faults-") {
		t.Errorf("%s says neither whose it is nor by which process", mine)
	}
	if err := remove(mine); err != nil || there(mine) {
		t.Error(err)
	}
}
