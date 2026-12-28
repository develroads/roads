package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// small is a repository with a package of four tests, each of which notes in the file seen that it ran. A sees nothing. B and C want one to be 1; C
// only where B ran before it, and it fails alone, whatever is planted. D wants two to be 2.
type small struct {
	*testing.T
	seen, memory string
}

func newSmall(t *testing.T, list string) *small {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.HasPrefix(k, "GIT_") && k != "GIT_ALLOW_PROTOCOL" {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if begun == "" { // the standard library, built once for all the runs
		if begun, err = os.MkdirTemp("", "faults-test"); err != nil {
			t.Fatal(err)
		}
		write(t, "go.mod", "module x\n\ngo 1.27\n")
		write(t, "x_test.go", "package x\n\nimport (\n\t_ \"os\"\n\t_ \"testing\"\n)\n")
		cmd := exec.Command("go", "test", "-vet=off", "-ldflags=-s -w", ".")
		cmd.Env = append(os.Environ(), "GOCACHE="+begun)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	t.Setenv("TMPDIR", t.TempDir())
	s := &small{t, filepath.Join(t.TempDir(), "seen"), filepath.Join(dir, ".git", "faults", "caught")}
	t.Setenv("SEEN", s.seen)
	workers = 1
	write(t, "go.mod", "module x\n\ngo 1.27\n")
	write(t, "x.go", "package x\n\nconst (\n\tone = 1\n\ttwo = 2\n\tthree = 3\n)\n")
	write(t, "x_test.go", `package x

import (
	"os"
	"testing"
)

var before bool

func ran(t *testing.T) {
	f, err := os.OpenFile(os.Getenv("SEEN"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(t.Name() + "\n")
	f.Close()
}

func TestA(t *testing.T) { ran(t) }

func TestB(t *testing.T) {
	ran(t)
	if before = true; one != 1 {
		t.Error("one")
	}
}

func TestC(t *testing.T) {
	if ran(t); !before || one != 1 {
		t.Error("C")
	}
}

func TestD(t *testing.T) {
	if ran(t); two != 2 {
		t.Error("two")
	}
}
`)
	write(t, "list", list)
	for _, args := range [][]string{{"init", "-q", "-b", "trunk"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	return s
}

// run is what the tool says and which tests ran, and whether every fault was seen.
func (s *small) run(args ...string) (said string, ran []string, good bool) {
	s.Helper()
	os.Remove(s.seen)
	var out strings.Builder
	err := run(append(args, "list"), &out)
	b, _ := os.ReadFile(s.seen)
	return out.String(), strings.Fields(string(b)), err == nil
}

// remembers makes the memory say that test caught the fault the last time.
func (s *small) remembers(f fault, test string) {
	s.Helper()
	os.MkdirAll(filepath.Dir(s.memory), 0o755)
	write(s.T, s.memory, f.key()+" "+test+"\n")
}

func (s *small) one() fault {
	s.Helper()
	all, err := read("list")
	if err != nil || len(all) != 1 {
		s.Fatal(all, err)
	}
	return all[0]
}

var group = []string{"TestA", "TestB", "TestC", "TestD"}

// TestAskedFirst: the test that caught a fault is asked first from then on, and no other is; and a fault that it does not see any more has all asked.
func TestAskedFirst(t *testing.T) {
	s := newSmall(t, "file x.go .\n- two = 2\n+ two = 3\n")
	said, ran, good := s.run()
	if !good || !strings.Contains(said, "1 caught") || !strings.Contains(said, "; 0 by the test") || !slices.Equal(ran, append(slices.Clone(group), group...)) {
		t.Errorf("%v\n%s", ran, said)
	}
	if b, _ := os.ReadFile(s.memory); string(b) != s.one().key()+" TestD\n" {
		t.Errorf("remembered: %s", b)
	}
	said, ran, good = s.run()
	if !good || !strings.Contains(said, "1 caught") || !strings.Contains(said, "; 1 by the test") || !slices.Equal(ran, append(slices.Clone(group), "TestD", "TestD")) {
		t.Errorf("%v\n%s", ran, said)
	}
	if said, ran, good = s.run("-all"); !good || !strings.Contains(said, "; 0 by the test") || len(ran) != 8 {
		t.Errorf("-all: %v\n%s", ran, said)
	}
	s.remembers(s.one(), "TestB")
	said, ran, good = s.run()
	if !good || !strings.Contains(said, "; 0 by the test") || !slices.Equal(ran, slices.Concat(group, []string{"TestB", "TestB"}, group)) {
		t.Errorf("one that does not see it: %v\n%s", ran, said)
	}
	if b, _ := os.ReadFile(s.memory); !strings.HasSuffix(string(b), s.one().key()+" TestD\n") {
		t.Errorf("remembered: %s", b)
	}
}

// TestNeverCaught: whatever is remembered, a fault that no test sees now has survived.
func TestNeverCaught(t *testing.T) {
	s := newSmall(t, "file x.go .\n- three = 3\n+ three = 4\n")
	for _, test := range append(slices.Clone(group), "TestGone") { // C fails alone, without a fault too
		s.remembers(s.one(), test)
		if said, ran, good := s.run(); good || !strings.Contains(said, "SURVIVED x.go: three = 3 => three = 4") || !strings.Contains(said, " 0 caught") || !slices.Equal(ran[len(ran)-4:], group) {
			t.Errorf("%s: %v\n%s", test, ran, said)
		}
	}
	// one that is not of the fault's own TESTS was not seen to pass with them, and is not theirs
	write(t, "list", "file x.go . TestA|TestB/one\n- two = 2\n+ two = 3\n")
	for _, test := range []string{"TestD", "TestB"} {
		s.remembers(s.one(), test)
		if said, ran, good := s.run(); good || !strings.Contains(said, "SURVIVED") || !slices.Equal(ran[len(ran)-2:], group[:2]) {
			t.Errorf("%s: %v\n%s", test, ran, said)
		}
	}
	// what does not build is no more caught by one test than by all
	write(t, "list", "file x.go .\n- two = 2\n+ two = \"2\"\n")
	s.remembers(s.one(), "TestD")
	if said, _, good := s.run(); good || !strings.Contains(said, "it does not build") || !strings.Contains(said, " 0 caught") {
		t.Error(said)
	}
	// and one that is said to be equivalent is held to all of them
	write(t, "list", "file x.go .\n- two = 2\n+ two = 3\n= so it is said\n")
	s.remembers(s.one(), "TestA")
	if said, ran, good := s.run(); good || !strings.Contains(said, "NOT EQUIVALENT") || !slices.Equal(ran[len(ran)-4:], group) {
		t.Errorf("%v\n%s", ran, said)
	}
}

// TestAmong: a test is one of a fault's TESTS as a whole, or it is none.
func TestAmong(t *testing.T) {
	for tests, want := range map[string]bool{"": true, "TestB": true, "TestA|B$": true, "Test(A|B)": true, "TestA": false, "^B": false, "TestB/one": false, "TestA|TestB/(one|two)": false, "(": false} {
		if among("TestB", tests) != want {
			t.Errorf("%q: %v", tests, !want)
		}
	}
}

// TestJudge: caught is a test that failed, and nothing else that goes wrong.
func TestJudge(t *testing.T) {
	const failed = "--- FAIL: TestX (0.00s)\n"
	for name, v := range map[string]struct {
		out         string
		code        int
		want, words string
	}{
		"failed": {failed, 1, "caught", ""}, "a panic": {"panic: x\n", 1, "caught by a panic", ""}, "a run that passed": {failed, 0, "survived", ""},
		"the disk": {failed + "no space left on device", 1, "", "the disk is full"}, "no build": {failed + "FAIL x [build failed]", 1, "", "does not build"},
		"no setup": {failed + "FAIL x [setup failed]", 1, "", "does not build"}, "the time": {"panic: test timed out after 600s\n" + failed, 1, "", "did not end"},
		"no test": {"ok  x", 1, "", "no test did"},
	} {
		got, err := judge(v.out, v.code, nil)
		if got != v.want || (err == nil) != (v.words == "") || err != nil && !strings.Contains(err.Error(), v.words) {
			t.Errorf("%s: %q, and an error: %v", name, got, err != nil) // the words themselves would be read by the tool that runs this
		}
	}
}

// TestRemembered: what is no line of ours is none, the last one of a fault holds, and what holds no more goes.
func TestRemembered(t *testing.T) {
	file := filepath.Join(t.TempDir(), "deep", "caught")
	m, err := remembered(file)
	if err != nil {
		t.Fatal(err)
	}
	a, b := fault{file: "a", old: "x", at: 7}, fault{file: "b", old: "x"}
	for _, test := range []string{"TestOne", "TestOne", "", "TestTwo"} {
		if err := m.note(a, test); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := os.ReadFile(file); strings.Count(string(s), "\n") != 2 {
		t.Errorf("%s", s)
	}
	was, _ := os.ReadFile(file)
	write(t, file, string(was)+b.key()+" FuzzB\n"+b.key()+" TestX$|.*\nx\n"+b.key()+" -exec\n")
	if m, err = remembered(file); err != nil || len(m.by) != 2 || m.of(b) != "FuzzB" {
		t.Errorf("%v %v", m.by, err)
	}
	if a.at = 9; m.of(a) != "TestTwo" {
		t.Errorf("elsewhere in its file: %q", m.of(a))
	}
	if s, _ := os.ReadFile(file); strings.Count(string(s), "\n") != 2 {
		t.Errorf("%s", s)
	}
	if first("x: exit status 1\n    x_test.go:1: --- FAIL: TestSaid (0.01s)\n--- FAIL: TestX (0.01s)\n    --- FAIL: TestX/sub (0.00s)\n--- FAIL: TestY (0.01s)\n") != "TestX" || first("--- FAIL: TestX/sub (0.00s)\n") != "TestX" || first("ok") != "" {
		t.Error("the first that failed")
	}
}

// TestSinceList: of a list that changed, what is new in it is planted, in another module too, and nothing else.
func TestSinceList(t *testing.T) {
	const list = "file x.go .\n- two = 2\n+ two = 3\n"
	s := newSmall(t, list)
	if said, _, good := s.run("-since"); !good || !strings.Contains(said, "1 of 1 LEFT OUT") {
		t.Error(said)
	}
	write(t, "list", list+"- one = 1\n+ one = 3\n")
	if said, _, good := s.run("-since"); !good || !strings.Contains(said, "1 of 2 LEFT OUT") || !strings.Contains(said, "1 planted, 1 caught") {
		t.Error(said)
	}
	if said, _, good := s.run("-since", "-part", "2/2"); !good || !strings.Contains(said, "1 of 2 LEFT OUT") || !strings.Contains(said, "none of the 1 left is in part 2/2") {
		t.Error(said)
	}
	var said strings.Builder
	if err := run([]string{"-since", "list", "nowhere"}, &said); err == nil { // a word written wrong is no small change
		t.Error(said.String())
	}
	if said, _, good := s.run("-part", "3/3"); good {
		t.Error(said)
	}
	write(t, "list", list+"\nfile deep/tool/y.go ./deep/tool\n- y = 1\n+ y = 2\n")
	write(t, "deep/go.mod", "module x/deep\n\ngo 1.27\n")
	write(t, "deep/tool/y.go", "package tool\n\nconst y = 1\n")
	write(t, "deep/tool/y_test.go", "package tool\n\nimport \"testing\"\n\nfunc TestY(t *testing.T) {\n\tif y != 1 {\n\t\tt.Error()\n\t}\n}\n")
	for range 2 {
		if said, _, good := s.run("-since"); !good || !strings.Contains(said, "1 of 2 LEFT OUT") || !strings.Contains(said, "1 planted, 1 caught") {
			t.Error(said)
		}
	}
	if said, _, _ := s.run(); !strings.Contains(said, "2 planted, 2 caught, 0 equivalent, 0 wrong; 1 by") {
		t.Error(said)
	}
}

// TestEarly: a planted fault's run ends at the first thing that a test says is wrong, with all that the test began, and what it had made is taken away.
// What it logs or prints is nothing of the kind, and a run without a fault goes on to its end.
func TestEarly(t *testing.T) {
	s := newSmall(t, "file x.go . TestSlow\n- two = 2\n+ two = 3\n")
	write(t, "slow_test.go", `package x

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSlow(t *testing.T) {
	ran(t)
	t.Log("x_test.go:1: an error")
	fmt.Println("    x_test.go:1: an error\\n--- FAIL: TestSlow (0.00s)")
	if two == 2 {
		return
	}
	shut := t.TempDir()
	os.WriteFile(shut+"/x", nil, 0o644)
	os.Chmod(shut, 0)
	cmd := exec.Command("sh", "-c", "sleep 3; echo late >> $SEEN")
	cmd.Start()
	t.Run("sub", func(t *testing.T) { t.Error("two") })
	time.Sleep(time.Minute)
	os.WriteFile(os.Getenv("SEEN"), []byte("the end"), 0o644)
}
`)
	begun := time.Now()
	said, ran, good := s.run("-v")
	if !good || !strings.Contains(said, "1 caught") || !strings.Contains(said, "(TestSlow)") || !slices.Equal(ran, []string{"TestSlow", "TestSlow"}) || time.Since(begun) > 50*time.Second {
		t.Errorf("%v\n%s", ran, said)
	}
	time.Sleep(3 * time.Second)
	if b, _ := os.ReadFile(s.seen); strings.Contains(string(b), "late") {
		t.Error("what the test began goes on")
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
}

// TestNoError: what is not marked by testing itself is no failure, and a test that marks one and passes is not believed at all.
func TestNoError(t *testing.T) {
	good := event{"output", "TestX/sub", "        x_test.go:7: no\n", "error"}
	if test, ok := good.failed(); !ok || test != "TestX" {
		t.Error(test, ok)
	}
	for _, e := range []event{
		{"output", "TestX", "    x_test.go:7: no\n", ""}, {"output", "TestX", "    x_test.go:7: no\n", "error-continue"}, {"output", "", "    x_test.go:7: no\n", "error"},
		{"output", "TestX", "no\n", "error"}, {"build-output", "TestX", "    x_test.go:7: no\n", "error"},
	} {
		if _, ok := e.failed(); ok {
			t.Errorf("%+v", e)
		}
	}
	s := newSmall(t, "file x.go . TestLies\n- two = 2\n+ two = 3\n")
	write(t, "lies_test.go", "package x\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc TestLies(t *testing.T) { fmt.Print(\"\\x0f    x_test.go:1: no\\x0e\\n\") }\n")
	if said, _, good := s.run(); good || !strings.Contains(said, "TestLies says an error, and passes") || strings.Contains(said, "planted, ") {
		t.Error(said)
	}
}

// TestLogged: what a test that passes logs is not read as what the run says of itself.
func TestLogged(t *testing.T) {
	s := newSmall(t, "file x.go .\n- two = 2\n+ two = 3\n")
	write(t, "a_test.go", "package x\n\nimport \"testing\"\n\nfunc TestLogs(t *testing.T) { t.Log(\"[build failed]\") }\n")
	if said, _, good := s.run(); !good || !strings.Contains(said, "1 caught") {
		t.Error("what a test logs was read as go's own words")
	}
}

// TestStopAll: a run that is stopped ends the tests that run, which the terminal's signal does not reach, and begins no other.
func TestStopAll(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	stop, err := begin(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopAll()
	err = cmd.Wait()
	running.Unlock()
	if stop(); err == nil || err.Error() != "signal: killed" || len(running.groups) > 0 {
		t.Error(err, running.groups)
	}
}

// TestSpoilt: what a stopped test has not put back is not there for the next fault, nor for the same one's other tests.
func TestSpoilt(t *testing.T) {
	s := newSmall(t, "file x.go . TestSpoils\n- two = 2\n+ two = 3\n\nfile x.go . TestSound\n- three = 3\n+ three = 4\n")
	write(t, "y.go", "package x\n\nconst sound = 1\n")
	write(t, "y_test.go", `package x

import (
	"os"
	"testing"
	"time"
)

func TestSpoils(t *testing.T) {
	was, _ := os.ReadFile("y.go")
	if two != 2 {
		os.WriteFile("y.go", []byte("package x\n\nconst sound = 2\n"), 0o644)
		os.WriteFile("more", nil, 0o644)
		t.Error("two")
		time.Sleep(time.Minute)
	}
	os.WriteFile("y.go", was, 0o644)
}

func TestSound(t *testing.T) {
	if _, err := os.Stat("more"); sound != 1 || err == nil {
		t.Error("not sound")
	}
}
`)
	if said, _, good := s.run(); good || !strings.Contains(said, "2 planted, 1 caught, 0 equivalent, 1 wrong") || !strings.Contains(said, "SURVIVED x.go: three = 3") {
		t.Error(said)
	}
}

// TestFresh: a copy is made anew where a byte, a mode, a link or a file is another one, and only there.
func TestFresh(t *testing.T) {
	top := t.TempDir()
	clean, dir := top+"/clean", top+"/0"
	write(t, clean+"/a/b", "1")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(clean+"/a/b", 0o755))
	must(os.Symlink("a/b", clean+"/link"))
	must(copied(clean, dir))
	for name, do := range map[string]func() error{
		"a byte": func() error { return os.WriteFile(dir+"/a/b", []byte("2"), 0o755) }, "a mode": func() error { return os.Chmod(dir+"/a/b", 0o644) },
		"a link": func() error { return errors.Join(os.Remove(dir+"/link"), os.Symlink("a", dir+"/link")) }, "gone": func() error { return os.Remove(dir + "/a/b") },
		"more": func() error { return os.WriteFile(dir+"/a/c", nil, 0o644) }, "shut": func() error { return os.Chmod(dir+"/a", 0) },
	} {
		if must(do()); alike(clean, dir) {
			t.Errorf("%s: alike", name)
		}
		if must(fresh(clean, dir)); !alike(clean, dir) {
			t.Errorf("%s: not made anew", name)
		}
	}
	long := time.Unix(1e9, 0) // a file made anew has the time of now; its number on the disk may be that of the one before it
	must(os.Chtimes(dir+"/a/b", long, long))
	must(fresh(clean, dir))
	if is, err := os.Stat(dir + "/a/b"); err != nil || !is.ModTime().Equal(long) {
		t.Error("one that is as it was is made anew")
	}
}

// TestWholeTruth: the three things that a short run calls caught, as the tool says of itself, survive -all, which believes go test alone.
func TestWholeTruth(t *testing.T) {
	for name, v := range map[string]struct{ tests, asked, src string }{
		"a child": {"TestParent", "", `
func TestParent(t *testing.T) {
	if two != 2 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestChild$", "-test.v=test2json")
		cmd.Env, cmd.Stdout = append(os.Environ(), "CHILD=1"), os.Stdout
		cmd.Run()
	}
}

func TestChild(t *testing.T) {
	if os.Getenv("CHILD") != "" {
		t.Error("as it should")
	}
}
`},
		"a TestMain": {"TestD", "", `
var _ = exec.Command

func TestMain(m *testing.M) { m.Run(); os.Exit(0) }
`},
		"alone": {"TestB|TestLone", "TestLone", `
var _, _ = exec.Command, os.Exit

func TestLone(t *testing.T) {
	if two != 2 && !before {
		t.Error("two")
	}
}
`},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSmall(t, "file x.go . "+v.tests+"\n- two = 2\n+ two = 3\n")
			write(t, "z_test.go", "package x\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"testing\"\n)\n"+v.src)
			if v.asked != "" {
				s.remembers(s.one(), v.asked)
			}
			if said, _, _ := s.run(); !strings.Contains(said, " 1 caught") {
				t.Errorf("it is seen now, and the tool says that it is not:\n%s", said)
			}
			if said, _, good := s.run("-all"); good || !strings.Contains(said, "SURVIVED") || !strings.Contains(said, " 0 caught") {
				t.Errorf("-all: %s", said)
			}
		})
	}
}

// TestNotCleared: where the directory of a stopped test cannot be taken away the fault was not judged, and the run says so.
func TestNotCleared(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nothing is shut for root")
	}
	s := newSmall(t, "file x.go . TestShuts\n- two = 2\n+ two = 3\n")
	write(t, "shut_test.go", `package x

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShuts(t *testing.T) {
	if two != 2 {
		os.WriteFile(os.Getenv("SEEN"), []byte(filepath.Dir(os.TempDir())), 0o644)
		os.Chmod(filepath.Dir(os.TempDir()), 0o500)
		t.Error("two")
	}
}
`)
	said, ran, good := s.run()
	for _, dir := range ran {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Error(err)
		}
	}
	if good || !strings.Contains(said, "NOT PLANTED") || !strings.Contains(said, "permission denied") || !strings.Contains(said, " 0 caught") {
		t.Error(said)
	}
	if len(ran) != 1 {
		t.Errorf("which directory: %q", ran)
	}
}
