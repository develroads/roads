package git

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

// repository is one with a commit on trunk, away from every setting of this machine; the test stands in it.
func repository(t *testing.T) (root string, do func(args ...string)) {
	t.Helper()
	alone.Free(t)
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
	root = t.TempDir()
	t.Chdir(root)
	do = func(args ...string) {
		t.Helper()
		if at, err := os.Getwd(); err != nil || !strings.HasPrefix(at, root) {
			t.Fatalf("the test stands in %s, outside its own directory: %v", at, err)
		}
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	do("init", "-q", "-b", "trunk")
	do("commit", "-q", "--allow-empty", "-m", "1")
	return root, do
}

func touch(t *testing.T, name, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPatience: another machine that never answers is not waited for without an end.
func TestPatience(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer time.AfterFunc(20*time.Second, func() { l.Close() }).Stop() // so that a fault ends too
	defer l.Close()
	alone.Local(t) // git has another program for it, which outlives git
	was := patience
	patience = time.Second
	defer func() { patience = was }()
	began := time.Now()
	if out, err := Run(t.TempDir(), "ls-remote", "http://"+l.Addr().String()+"/x"); err == nil || !strings.Contains(err.Error(), "git ls-remote: no answer in 1s") || time.Since(began) > 18*time.Second {
		t.Errorf("%q, %v, after %s", out, err, time.Since(began))
	}
}

func TestBranch(t *testing.T) {
	root, do := repository(t)
	do("tag", "trunk") // git's short name of the branch is now heads/trunk
	if b, err := Branch(root); b != "trunk" || err != nil {
		t.Errorf("%q, %v", b, err)
	}
	do("checkout", "-q", "--detach")
	if b, err := Branch(root); b != "" || err != nil {
		t.Errorf("%q, %v", b, err)
	}
	if _, err := Branch(t.TempDir()); err == nil {
		t.Error("no repository, and no error")
	}
}

func TestMerging(t *testing.T) {
	root, _ := repository(t)
	want := func(ok bool, what string) {
		t.Helper()
		if got, err := Merging(root); got != ok || err != nil {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	want(false, "at rest")
	touch(t, "abs/MERGE_HEAD", "x")
	t.Setenv("GIT_DIR", filepath.Join(root, "abs"))
	want(true, "a hook in a worktree")
	touch(t, "sub/rel/MERGE_HEAD", "x")
	t.Chdir("sub")
	t.Setenv("GIT_DIR", "rel")
	want(true, "from where git stands")
	os.Unsetenv("GIT_DIR")
	t.Chdir("rel")
	touch(t, filepath.Join(root, ".git/MERGE_HEAD"), "x")
	want(true, "the checkout itself")
	root = filepath.Join(root, "wt")
	touch(t, filepath.Join(root, ".git"), "gitdir: ../abs\n")
	want(true, "a worktree with a relative path")
	touch(t, filepath.Join(root, ".git"), "gitdir: "+filepath.Join(filepath.Dir(root), "abs")+"\n")
	want(true, "a worktree")
	touch(t, filepath.Join(root, ".git"), "gitdir: ../none\n")
	want(false, "a worktree at rest")
}

func TestCleaning(t *testing.T) {
	root, do := repository(t)
	want := func(w Cleanup) {
		t.Helper()
		if got, err := Cleaning(root); got != w || err != nil {
			t.Errorf("%+v, %v; want %+v", got, err, w)
		}
	}
	want(Cleanup{Comment: "#"})
	do("config", "core.commentChar", ";")
	do("config", "commit.cleanup", "scissors")
	do("config", "commit.verbose", "2")
	want(Cleanup{Comment: ";", Mode: "scissors", Verbose: true})
	do("config", "core.commentString", "//")
	do("config", "commit.verbose", "off")
	want(Cleanup{Comment: "//", Mode: "scissors"})
	touch(t, ".git/config", "[commit]\nverbose\n")
	want(Cleanup{Comment: "#", Verbose: true})
	touch(t, ".git/config", "[commit\n")
	if _, err := Cleaning(root); err == nil {
		t.Error("settings git cannot read, and no error")
	}
}

// TestMergeBase: of a trunk here and origin's, the newer counts, whichever it is.
func TestMergeBase(t *testing.T) {
	root, do := repository(t)
	at := func() string {
		s, err := Run(root, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	old := at()
	do("commit", "-q", "--allow-empty", "-m", "2")
	newer := at()
	do("checkout", "-qb", "step")
	for _, v := range [][2]string{{old, newer}, {newer, old}} {
		do("update-ref", "refs/heads/trunk", v[0])
		do("update-ref", "refs/remotes/origin/trunk", v[1])
		if got, err := MergeBase(root, "trunk"); got != newer || err != nil {
			t.Errorf("%v: %s, %v", v, got, err)
		}
	}
	if _, err := MergeBase(root, "none"); err == nil {
		t.Error("nothing in common, and no error")
	}
}

func TestList(t *testing.T) {
	root, do := repository(t)
	if all, err := List(root, "ls-files", "-z"); len(all) != 0 || err != nil {
		t.Errorf("%q, %v", all, err)
	}
	names := []string{" a ", "tab\there", "š"}
	if runtime.GOOS == "windows" {
		t.Log("NOT TESTED on Windows: a tab in a file's name, and a space at its end, which it cannot have")
		names[0], names[1] = " a", "tab here"
	}
	for _, n := range names {
		touch(t, n, "x")
	}
	do("add", ".")
	if all, err := List(root, "ls-files", "-z"); !slices.Equal(all, names) || err != nil {
		t.Errorf("%q, %v", all, err)
	}
}
