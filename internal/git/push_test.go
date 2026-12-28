package git

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestOnePush: one place in all of roads runs git push, and one of each step calls it.
func TestOnePush(t *testing.T) {
	var runs, calls []string
	top := filepath.Join("..", "..")
	err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".bin" || d.Name() == "tools" || d.Name() == "lab") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		name, _ := filepath.Rel(top, p)
		name = filepath.ToSlash(name)
		if strings.Contains(strings.NewReplacer(`Name: "push"`, "", `(c, "push"`, "").Replace(string(b)), `"push", `) { // the name of a command of ours is none
			runs = append(runs, name)
		}
		for range strings.Count(string(b), "git.Push(") {
			calls = append(calls, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"internal/git/push.go"}; !slices.Equal(runs, want) {
		t.Errorf("git push is run in %q", runs)
	}
	if want := []string{"internal/public/push.go", "internal/release/tag.go"}; !slices.Equal(calls, want) {
		t.Errorf("git.Push is called in %q", calls)
	}
}

// TestPush: a push says where to, under which lease and what, or is none.
func TestPush(t *testing.T) {
	root, do := repository(t)
	other := t.TempDir()
	do("init", "-q", "--bare", other)
	const ref = "refs/heads/trunk"
	head := func() string {
		s, err := Run(root, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := head()
	for _, c := range [][3]string{{"", ref + ":", first + ":" + ref}, {other, "", first + ":" + ref}} {
		if err := Push(root, c[0], c[1], c[2]); err == nil || !strings.Contains(err.Error(), "where to") {
			t.Errorf("%q: %v", c, err)
		}
	}
	if err := Push(root, other, ref+":"); err == nil || !strings.Contains(err.Error(), "where to") {
		t.Errorf("nothing was named: %v", err)
	}
	for _, from := range []string{"", "HEAD", "trunk", ref, first[:12], "+" + first, first + "^{commit}", strings.ToUpper(first[:39]) + "A", first[:39] + "g", first + first[:23], first + first} {
		if err := Push(root, other, ref+":", first+":"+ref, from+":refs/heads/x"); err == nil || !strings.Contains(err.Error(), "whole id") {
			t.Errorf("from %q: %v", from, err)
		}
	}
	for _, what := range []string{first, first + ":", ":" + ref} {
		if err := Push(root, other, ref+":", what); err == nil || !strings.Contains(err.Error(), "whole id") {
			t.Errorf("%q: %v", what, err)
		}
	}
	if err := Push(root, other, ref+":", first+":"+ref); err != nil {
		t.Fatal(err)
	}
	do("commit", "-q", "--allow-empty", "-m", "2")
	if err := Push(root, other, ref+":", head()+":"+ref); err == nil || !strings.HasPrefix(err.Error(), "git push: ") || strings.Contains(err.Error(), "deprecated") {
		t.Errorf("somebody was there before: %v", err)
	}
}

// TestFixPush: a push that GitHub refuses for the account's address has a next step of its own.
func TestFixPush(t *testing.T) {
	for said, own := range map[string]bool{"remote: error: GH007: Your push would publish a private email address.": true, " ! [remote rejected] x -> x (push declined due to email privacy restrictions)": true, "stale info": false} {
		if fix := FixPush(errors.New(said), "again"); strings.Contains(fix, "git config user.email with the no-reply address") != own || (fix == "again") == own {
			t.Errorf("%s: %s", said, fix)
		}
	}
	if FixPush(nil, "again") != "again" {
		t.Error("no error has a fix")
	}
}

// TestPushAway: a ref is taken away only under a lease that says what it was, trunk never, and each lease of several holds.
func TestPushAway(t *testing.T) {
	root, do := repository(t)
	other := t.TempDir()
	do("init", "-q", "--bare", other)
	const trunk, x = "refs/heads/trunk", "refs/heads/x"
	id := func() string {
		s, err := Run(root, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := id()
	do("commit", "-q", "--allow-empty", "-m", "2")
	second := id()
	if err := Push(root, other, trunk+": "+x+":", first+":"+trunk, first+":"+x); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][2]string{{trunk + ":" + first, x}, {trunk + ":" + first + " " + x + ":", x}, {trunk + ":" + first + " " + x + ":" + first[:12], x},
		{trunk + ":" + first + " " + x + "y:" + first, x}, {x + ":" + first + " " + trunk + ":" + first, trunk}} {
		if err := Push(root, other, v[0], ":"+v[1]); err == nil || !strings.Contains(err.Error(), "whole id") {
			t.Errorf("%s away under %q: %v", v[1], v[0], err)
		}
	}
	for _, to := range []string{"trunk", "heads/trunk", "refs/heads/Trunk", "refs/heads//trunk", "refs/heads/./trunk", "refs/heads/x/../trunk", "refs/heads/trunk/", "refs/heads/", "HEAD", "x", "heads/x",
		"refs/tags/v1", "tags/v1", "v1", "refs/tags/x", "refs/remotes/origin/x", "refs/x"} {
		if err := Push(root, other, to+":"+first, ":"+to); err == nil || !strings.Contains(err.Error(), "whole id") {
			t.Errorf("%s away: %v", to, err)
		}
	}
	at := func() string {
		s, err := Run(other, "for-each-ref", "--format=%(refname) %(objectname)")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	was := at()
	for _, lease := range []string{trunk + ":" + second + " " + x + ":" + first, trunk + ":" + first + " " + x + ":" + second} {
		if err := Push(root, other, lease, second+":"+trunk, ":"+x); err == nil || at() != was {
			t.Errorf("a lease that is not so: %q: %v\n%s", lease, err, at())
		}
	}
	if err := Push(root, other, trunk+":"+first+" "+x+":"+first, second+":"+trunk, ":"+x); err != nil || at() != trunk+" "+second {
		t.Errorf("%v\n%s", err, at())
	}
}

// TestPushHooks: no hook of the clone runs, be it a file or a setting: it could push, or refuse, or say what nobody should hear.
func TestPushHooks(t *testing.T) {
	root, do := repository(t)
	other, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	do("init", "-q", "--bare", other)
	do("config", "hook.x.command", "touch '"+ran+"'; exit 1; #")
	do("config", "--add", "hook.x.event", "pre-push")
	first, err := Run(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := Run(root, "push", other, "HEAD:refs/heads/x"); err == nil {
		t.Skipf("this git has no hooks by its settings: %s", out)
	}
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}
	if err := Push(root, other, "refs/heads/trunk:", first+":refs/heads/trunk"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a hook has run")
	}
}

// TestPushNamed: what is sent is the object of that id, in either format, whatever branch, tag or replacement has its name.
func TestPushNamed(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		_, do := repository(t)
		root, other := t.TempDir(), t.TempDir()
		do("init", "-q", "--object-format="+format, "-b", "trunk", root)
		do("init", "-q", "--object-format="+format, "--bare", other)
		do("-C", root, "commit", "-q", "--allow-empty", "-m", "good")
		do("-C", root, "tag", "-am", "v1", "v1")
		do("-C", root, "commit", "-q", "--allow-empty", "-m", "bad")
		id := func(at, rev string) string {
			s, err := Run(at, "rev-parse", "--verify", rev)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		good, tag := id(root, "HEAD~1"), id(root, "refs/tags/v1")
		for _, x := range []string{good, tag} {
			for _, name := range []string{"refs/tags/", "refs/heads/", "refs/remotes/", "refs/"} {
				do("-C", root, "update-ref", name+x, "HEAD")
			}
		}
		do("-C", root, "replace", good, "HEAD")
		if err := Push(root, other, "refs/heads/trunk:", tag+":refs/tags/v1", good+":refs/heads/trunk"); err != nil {
			t.Fatal(err)
		}
		if at, to := id(other, "refs/heads/trunk"), id(other, "refs/tags/v1"); at != good || to != tag {
			t.Errorf("%s: trunk is %s and the tag %s, not %s and %s", format, at, to, good, tag)
		}
	}
}

// TestShadowed: a ref that git, or a person, would take for an object or for trunk is told; what only looks a little like one is not.
func TestShadowed(t *testing.T) {
	root, do := repository(t)
	id, err := Run(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	do("commit", "-q", "--allow-empty", "-m", "2")
	for _, ref := range []string{"refs/heads/x/" + id, "refs/remotes/origin/trunk", "refs/remotes/origin/" + id, "refs/tags/" + id[:39], "refs/tags/" + id + "0", "refs/tags/g" + id[1:],
		"refs/notes/trunk", "refs/heads/tags/trunk", "refs/replace/" + id} {
		do("update-ref", ref, "HEAD")
	}
	if err := Shadowed(root); err != nil {
		t.Error(err)
	}
	for _, ref := range []string{"refs/heads/" + id, "refs/tags/" + id, "refs/tags/" + strings.ToUpper(id), "refs/remotes/" + id, "refs/remotes/" + id + "/HEAD", "refs/" + id,
		"refs/tags/" + id + id[:24], "refs/tags/trunk", "refs/trunk", "refs/remotes/trunk"} {
		do("update-ref", ref, "HEAD")
		if err := Shadowed(root); err == nil || !strings.Contains(err.Error(), ref) {
			t.Errorf("%s: %v", ref, err)
		}
		do("update-ref", "-d", ref)
	}
	if err := Shadowed(root + "/none"); err == nil {
		t.Error("git was not asked")
	}
}
