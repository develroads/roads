package public

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSweep: on every system the directory of a run that is no more goes with the next run, and that of one that still runs stays.
func TestSweep(t *testing.T) {
	if os.Getenv("ROADS_TEST_WAITS") != "" { // the other run
		os.Stdin.Read(make([]byte, 1))
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSweep$")
	cmd.Env = append(os.Environ(), "ROADS_TEST_WAITS=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	dir := filepath.Join(temp, tempName+itoa(cmd.Process.Pid)+"-1")
	mark := "roads public made this: process " + itoa(cmd.Process.Pid) + ", since 2026-12-24T10:00:00Z\n"
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, markName), []byte(mark), 0o600); err != nil {
		t.Fatal(err)
	}
	sweep(temp)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a run that goes on has lost its files: %v", err)
	}
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	sweep(temp)
	if _, err := os.Stat(dir); err == nil {
		t.Error("what a run that is no more has left is still there")
	}

	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	own, done, err := temporary()
	if err != nil || !strings.HasPrefix(own, os.TempDir()) {
		t.Fatalf("%s, %v", own, err)
	}
	done()
	if _, err := os.Stat(own); err == nil || len(left(t, temp)) > 0 { // for the system's own user Windows has a place of its own, whatever TMP says
		t.Errorf("a run leaves %q", left(t, temp))
	}
}

func left(t *testing.T, dir string) (all []string) {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		all = append(all, e.Name())
	}
	return all
}
