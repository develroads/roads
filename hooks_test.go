package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// checkout is a copy of this repository's files with a history of its own, its hooks installed, and stands in it.
func checkout(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("NOT TESTED on Windows: the hooks need a POSIX sh")
	}
	free(t)
	out, err := exec.Command("git", "ls-files", "-z", "-co", "--exclude-standard").Output()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for f := range strings.SplitSeq(strings.Trim(string(out), "\x00"), "\x00") {
		b, err := os.ReadFile(f)
		if os.IsNotExist(err) {
			continue // taken away, and not yet committed
		}
		st, err2 := os.Stat(f)
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		to := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, b, st.Mode()); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	must(t, "git", "init", "-q", "-b", "trunk")
	must(t, "git", "add", ".")
	must(t, "git", "commit", "-qm", "chore: begin")
	must(t, ".githooks/install")
	must(t, ".githooks/install") // again is no harm
}

// TestHooks: git itself, with the hooks installed, refuses a message and a branch that roads refuses, and takes good ones.
func TestHooks(t *testing.T) {
	checkout(t)
	refused := func(words string, args ...string) {
		t.Helper()
		if out, err := run(t, "git", args...); err == nil || !strings.Contains(out, words) {
			t.Errorf("git %v: %v, wanted %q\n%s", args, err, words, out)
		}
	}
	must(t, "git", "checkout", "-qb", "work")
	put(t, "x", "x")
	must(t, "git", "add", "x")
	refused("roads branch: refused: work", "commit", "-m", "chore(repo): a thing")
	must(t, "git", "branch", "-m", "fix/repo/xxx-a-thing")
	refused("roads commit: refused: a thing", "commit", "-m", "a thing")
	must(t, "git", "commit", "-m", "chore(repo): a thing")
	must(t, "git", "checkout", "-q", "trunk")
	refused("a merge on trunk", "merge", "--no-ff", "-m", "chore(repo): a thing", "fix/repo/xxx-a-thing")
	must(t, "git", "merge", "--abort")

	// as git stores it: -m keeps a line that an editor's message would lose
	must(t, "git", "checkout", "-q", "fix/repo/xxx-a-thing")
	must(t, "git", "add", "-A")
	refused("who or what helped", "commit", "--allow-empty", "-m", "chore(repo): a row\n\n# Co-Authored-By: X <x@example.com>")
	refused("is no <type>", "commit", "--allow-empty", "-m", "# WIP Nonsense.\nchore(repo): a row")
	must(t, "git", "config", "core.editor", "sh -c 'printf \"chore(repo): a row\\n\\n# Co-Authored-By: x\\n\" >\"$1\"' -")
	must(t, "git", "commit", "--allow-empty", "-v")
	if out, _ := run(t, "git", "log", "-1", "--format=%B"); strings.TrimSpace(out) != "chore(repo): a row" {
		t.Errorf("stored: %q", out)
	}
	// roads's own exit codes come through: 2 is a line nobody understood
	if out, err := run(t, ".githooks/commit-msg", ""); exit(err) != 1 {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := run(t, ".githooks/roads", "comit"); exit(err) != 2 {
		t.Errorf("%v\n%s", err, out)
	}

	put(t, ".git/hooks/pre-push", "x")
	must(t, ".githooks/install")
	must(t, "git", "config", "core.hooksPath", "elsewhere")
	if out, err := run(t, ".githooks/install"); err == nil || !strings.Contains(out, "core.hooksPath is set to 'elsewhere'") {
		t.Errorf("hooks that git does not read: %v\n%s", err, out)
	}
	must(t, "git", "config", "--unset", "core.hooksPath")
	put(t, ".git/hooks/commit-msg", "#!/bin/sh\n# another's\n")
	if out, err := run(t, ".githooks/install"); err == nil || !strings.Contains(out, "left as it is") {
		t.Errorf("another's hook: %v\n%s", err, out)
	}
}

func exit(err error) int {
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return ee.ExitCode()
	}
	return -1
}

// TestOldCheckout: a worktree from before the hooks commits as it did, and is told; trunk is guarded there all the same.
func TestOldCheckout(t *testing.T) {
	checkout(t)
	must(t, "git", "checkout", "-q", "--orphan", "old")
	must(t, "git", "rm", "-rq", "--cached", ".")
	put(t, "x", "x")
	must(t, "git", "add", "x")
	must(t, "git", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "before all this")
	must(t, "git", "checkout", "-qf", "trunk")
	must(t, "git", "worktree", "add", "-q", "wt", "old")
	t.Chdir("wt")
	out, err := run(t, "git", "commit", "--allow-empty", "-m", "Any words.")
	if err != nil || !strings.Contains(out, "older than the hooks: commit-msg checked nothing") || !strings.Contains(out, "pre-commit checked nothing") {
		t.Errorf("%v\n%s", err, out)
	}
	t.Setenv("CLAUDECODE", "1")
	if out, err := run(t, "git", "update-ref", "refs/heads/trunk", "HEAD"); err == nil || !strings.Contains(out, "never moves trunk") {
		t.Errorf("trunk moved: %v\n%s", err, out)
	}
}

// TestNeverStale: whatever changes in the sources, and however old it says it is, no hook judges by the program from before.
func TestNeverStale(t *testing.T) {
	checkout(t)
	says := func(want string) {
		t.Helper()
		out, err := run(t, ".githooks/roads", "branch", "x")
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("%v: not judged by %q\n%s", err, want, out)
		}
	}
	program := func() os.FileInfo {
		t.Helper()
		st, err := os.Stat(".bin/hook/roads")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	const file = "internal/grammar/grammar.go"
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	const was, is = "the name has not three parts", "the name has got no three parts"
	says(was)
	built := program()
	says(was)
	if !os.SameFile(built, program()) {
		t.Error("nothing changed, and it was built again")
	}
	t.Setenv("GOFLAGS", "'-ldflags=-s -w'") // the shell reads this back
	says(was)
	built = program()
	if says(was); !os.SameFile(built, program()) {
		t.Error("nothing but a quote is in it, and it was built again")
	}
	os.Unsetenv("GOFLAGS")
	change := func(b []byte) {
		t.Helper()
		if err := errors.Join(os.WriteFile(file, b, 0o644), os.Chtimes(file, st.ModTime(), st.ModTime().Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	change(bytes.Replace(src, []byte(was), []byte(is), 1)) // and it says it is an hour older than the program
	says(is)
	change(src)
	says(was)
	put(t, "internal/grammar/more.go", "package grammar\n\nfunc init() { Types = []string{\"other\"} }\n")
	says(was)
	if out, _ := run(t, ".githooks/roads", "branch", "feat/repo/0001-a-thing"); !strings.Contains(out, "one of other") {
		t.Errorf("a source that is new was not seen\n%s", out)
	}
	change([]byte("package grammar\n\nfunc broken("))
	if out, err := run(t, ".githooks/roads", "branch", "feat/repo/0001-a-thing"); err == nil || !strings.Contains(out, "grammar.go:3") {
		t.Errorf("sources that do not build, and an answer all the same: %v\n%s", err, out)
	}
	change(src)
	built = program()
	for _, f := range []string{"go.mod", "go.sum", ".prototools"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		put(t, f, string(b)+"\n")
		says(was)
		if now := program(); os.SameFile(built, now) {
			t.Errorf("%s changed, and nothing was built", f)
		} else {
			built = now
		}
	}
	// another go, first on PATH
	top, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	put(t, "other/go", "#!/bin/sh\nexec '"+real+"' \"$@\"\n")
	if err := os.Chmod("other/go", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(top, "other")+":"+os.Getenv("PATH"))
	says(was)
	if os.SameFile(built, program()) {
		t.Error("the toolchain changed, and nothing was built")
	}
	// a source that changes while the program is built from it
	put(t, "other/go", "#!/bin/sh\n'"+real+"' \"$@\" || exit\nsed 's/"+was+"/"+is+"/' "+file+" >more && cat more >"+file+"\n")
	says(was)
	says(is)
	change(src)
	put(t, "other/go", "#!/bin/sh\nexec '"+real+"' \"$@\"\n")
	says(was)
	// a program that is not the one that was vouched for
	if err := os.WriteFile(".bin/hook/other", []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(".bin/hook/other", ".bin/hook/roads"); err != nil {
		t.Fatal(err)
	}
	says(was)
}

// TestSources: the hook looks at every file the program is built from.
func TestSources(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("NOT TESTED on Windows: the hooks need a POSIX sh")
	}
	out, err := exec.Command(".githooks/roads", "--sources").Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := strings.Fields(string(out))
	const each = "{{range $.%s}}{{$.Dir}}/{{.}}\n{{end}}"
	files := ""
	for _, kind := range []string{"GoFiles", "IgnoredGoFiles", "EmbedFiles", "SFiles", "CFiles", "HFiles"} {
		files += strings.Replace(each, "%s", kind, 1)
	}
	list, err := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if .Main}}"+files+"{{end}}{{end}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	top, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for f := range strings.FieldsSeq(string(list)) {
		n++
		rel, err := filepath.Rel(top, f)
		if err != nil || !slices.Contains(seen, filepath.ToSlash(rel)) {
			t.Errorf("%s is built in, and the hook does not look at it", f)
		}
	}
	if n < 5 {
		t.Errorf("only %d sources were seen", n)
	}
}

// TestTrunkGuard: a session moves trunk by no way, but with the word for it; what leaves trunk where it is passes, and so does a maintainer.
func TestTrunkGuard(t *testing.T) {
	checkout(t)
	must(t, "git", "checkout", "-qb", "fix/repo/xxx-a-thing")
	put(t, "x", "x")
	must(t, "git", "add", "x")
	t.Setenv("CLAUDECODE", "1")
	must(t, "git", "commit", "-qm", "chore(repo): a thing")
	trunk := func() string {
		out, err := run(t, "git", "rev-parse", "trunk")
		if err != nil {
			t.Fatal(out)
		}
		return out
	}
	was := trunk()
	for _, args := range [][]string{
		{"branch", "-f", "trunk", "HEAD"}, {"update-ref", "refs/heads/trunk", "HEAD"}, {"branch", "-D", "trunk"},
		{"update-ref", "-d", "refs/heads/trunk", strings.TrimSpace(was)}, // names its old value, as packing does
		{"push", "-q", ".", "HEAD:trunk"}, {"fetch", "-q", ".", "HEAD:trunk"},
	} {
		if out, err := run(t, "git", args...); err == nil || !strings.Contains(out, "never moves trunk") {
			t.Errorf("git %v: %v\n%s", args, err, out)
		}
	}
	must(t, "git", "checkout", "-q", "trunk")
	for _, args := range [][]string{{"merge", "-q", "--ff-only", "fix/repo/xxx-a-thing"}, {"reset", "-q", "--hard", "fix/repo/xxx-a-thing"}, {"commit", "-q", "--allow-empty", "-m", "chore: x"}} {
		if out, err := run(t, "git", args...); err == nil || !strings.Contains(out, "never moves trunk") {
			t.Errorf("git %v: %v\n%s", args, err, out)
		}
	}
	must(t, "git", "reset", "-q", "--hard", "trunk")
	must(t, "git", "pack-refs", "--all")
	if out, err := run(t, "git", "update-ref", "refs/heads/trunk", "fix/repo/xxx-a-thing", strings.TrimSpace(was)); err == nil {
		t.Errorf("trunk, packed, moved by its value\n%s", out)
	}
	if out, err := run(t, "git", "update-ref", "-d", "refs/heads/trunk", strings.TrimSpace(was)); err == nil {
		t.Errorf("trunk, packed, was taken away by its value\n%s", out)
	}
	if now := trunk(); now != was {
		t.Fatalf("trunk moved: %s to %s", was, now)
	}
	t.Setenv("ROADS_MERGE_APPROVED", "1")
	must(t, "git", "merge", "-q", "--ff-only", "fix/repo/xxx-a-thing")
	os.Unsetenv("ROADS_MERGE_APPROVED")
	os.Unsetenv("CLAUDECODE")
	must(t, "git", "commit", "-q", "--allow-empty", "-m", "chore: a maintainer's own")
}

// BenchmarkHook is what a commit waits for in commit-msg: roads built, by go run and by go tool, beside a shell hook ($ROADS_SHELL_HOOK).
func BenchmarkHook(b *testing.B) {
	d := b.TempDir()
	bin, msg := filepath.Join(d, "roads.exe"), filepath.Join(d, "msg")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		b.Fatalf("%v\n%s", err, out)
	}
	if err := os.WriteFile(msg, []byte("feat(repo): add a thing\n\nWhy it is there.\n\nSpec: 001\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	// go tool, by a go.mod that names roads, here in roads itself: what another repository's module of tools adds is not in it
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		b.Fatal(err)
	}
	sum, err := os.ReadFile("go.sum")
	if err != nil {
		b.Fatal(err)
	}
	tool := filepath.Join(d, "tool.mod")
	if err := errors.Join(os.WriteFile(tool, append(mod, "\ntool github.com/develroads/roads\n"...), 0o644), os.WriteFile(filepath.Join(d, "tool.sum"), sum, 0o644)); err != nil {
		b.Fatal(err)
	}
	run := func(name string, args ...string) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if out, err := exec.Command(args[0], append(args[1:], msg)...).CombinedOutput(); err != nil {
					b.Fatalf("%v\n%s", err, out)
				}
			}
		})
	}
	run("built", bin, "commit")
	run("hook", ".githooks/commit-msg")
	run("gorun", "go", "run", ".", "commit")
	run("gotool", "go", "tool", "-modfile="+tool, "roads", "commit")
	if sh := os.Getenv("ROADS_SHELL_HOOK"); sh != "" {
		run("shell", sh)
	}
}

// TestStandingElsewhere: .githooks/roads is for the repository where one stands; from outside of any, for its own.
func TestStandingElsewhere(t *testing.T) {
	checkout(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	must(t, "git", "init", "-q", other)
	bare := t.TempDir()
	must(t, "git", "init", "-q", "--bare", bare)
	put(t, "README.md", "[a](gone.md)\n")
	for at, want := range map[string]string{".git": "a .git directory are none", bare: "a bare repository", other: "no page to read", t.TempDir(): "README.md:1: a dead link", ".": "README.md:1: a dead link", "docs": "README.md:1: a dead link"} {
		if out, _ := run(t, "sh", "-c", "cd '"+at+"' && '"+dir+"/.githooks/roads' docs"); !strings.Contains(out, want) {
			t.Errorf("%s: wanted %q\n%s", at, want, out)
		}
	}
}
