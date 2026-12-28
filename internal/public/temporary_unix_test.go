//go:build unix

package public

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTemporary: nothing that was read stays in a file, however a run ends.
func TestTemporary(t *testing.T) {
	if d := os.Getenv("ROADS_TEST_ENDS"); d != "" { // the run that is ended
		dir, _, err := temporary()
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(dir+"/x", []byte("kestrel"), 0o600)
		fmt.Println("ready")
		time.Sleep(time.Minute)
	}
	l := newLooker(t)
	temp := l.top + "/temp"
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	left := func() (all []string) {
		es, _ := os.ReadDir(temp)
		for _, e := range es {
			all = append(all, e.Name())
		}
		return all
	}
	r := l.repo(l.pub)
	r.Secrets = func(dir string) ([]Secret, error) {
		for _, d := range []string{dir, filepath.Dir(dir)} {
			if st, err := os.Stat(d); err != nil || st.Mode().Perm() != 0o700 {
				t.Errorf("%v, %v", st.Mode(), err)
			}
		}
		if st, err := os.Stat(dir + "/0"); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%v, %v", st.Mode(), err)
		}
		return nil, errors.New("gitleaks is ill")
	}
	_, ps := r.Leaks("HEAD")
	wants(t, "a run that fails", ps, "gitleaks is ill")
	if got := left(); got != nil {
		t.Errorf("a run leaves %q", got)
	}
	run := func(s os.Signal) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTemporary$")
		cmd.Env = append(os.Environ(), "ROADS_TEST_ENDS=1")
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		out.Read(make([]byte, 6))
		if got := left(); len(got) != 1 {
			t.Errorf("%v: it had %q", s, got)
		}
		cmd.Process.Signal(s)
		cmd.Wait()
		if c := cmd.ProcessState.ExitCode(); s == syscall.SIGTERM && c != 143 {
			t.Errorf("%v: exit code %d", s, c)
		}
	}
	for _, s := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		run(s)
		if got := left(); got != nil {
			t.Errorf("%v leaves %q", s, got)
		}
	}
	run(os.Kill)
	if got := left(); len(got) != 1 {
		t.Fatalf("a kill leaves %q", got)
	}
	// What the next run takes away is that, and nothing else.
	gone := left()[0]
	mine := fmt.Sprintf("%s%d-1", tempName, os.Getpid())
	number := strings.Split(gone, "-")[2]
	mark, err := os.ReadFile(temp + "/" + gone + "/" + markName)
	if err != nil || !strings.Contains(string(mark), number) || !strings.Contains(string(mark), time.Now().UTC().Format("2006-01-02T")) {
		t.Errorf("the mark says %q, %v", mark, err)
	}
	keep := []string{tempName + number + "-file", tempName + number + "-link"}
	l.put(temp+"/"+keep[0], "")
	l.put(l.top+"/target/x", "")
	l.put(l.top+"/target/"+markName, string(mark))
	os.Symlink(l.top+"/target", temp+"/"+keep[1])
	for name, says := range map[string]string{mine: strings.Replace(string(mark), number, fmt.Sprint(os.Getpid()), 1), "other-" + number: string(mark), number + "-1": string(mark),
		tempName + "x-1": string(mark), tempName + "20261224-my-notes": "", tempName + number + "-my-notes": "", tempName + number + "-empty": "\n", tempName + number + "-more": string(mark) + "x",
		tempName + number + "-before": "x" + string(mark), tempName + "1" + number + "-another": string(mark), tempName + number + "-undated": "process " + number + "\n"} {
		keep = append(keep, name)
		l.put(temp+"/"+name+"/notes", "mine")
		if says != "" {
			l.put(temp+"/"+name+"/"+markName, says)
		}
	}
	keep = append(keep, tempName+number+"-led", tempName+number+"-dir")
	l.put(temp+"/"+keep[len(keep)-2]+"/x", "")
	os.Symlink(l.top+"/target/"+markName, temp+"/"+keep[len(keep)-2]+"/"+markName)
	l.put(temp+"/"+keep[len(keep)-1]+"/"+markName+"/x", "")
	dir, done, err := temporary()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keep)
	if got := slices.DeleteFunc(left(), func(n string) bool { return n == filepath.Base(dir) }); !slices.Equal(got, keep) {
		t.Errorf("left are %q, not %q", got, keep)
	}
	if _, err := os.Stat(l.top + "/target/x"); err != nil {
		t.Error(err)
	}
	done()
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Error("it is still there")
	}
	c := make(chan os.Signal, 1) // after done a signal does what it did before
	signal.Notify(c, syscall.SIGTERM)
	defer signal.Stop(c)
	syscall.Kill(os.Getpid(), syscall.SIGTERM)
	<-c
}
