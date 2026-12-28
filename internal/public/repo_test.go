package public

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBuild(t *testing.T) {
	l := newLab(t)
	r := l.repo(l.priv)
	b, ps := r.Build(l.order())
	wants(t, "a good order", ps)
	if !b.Done || b.Files != 3 || b.Kept != 4 || b.Date != "2026-12-24T09:00:00Z" || b.From != l.git(l.priv, "rev-parse", "HEAD") {
		t.Errorf("%+v", b)
	}
	slices.Sort(b.Left)
	if got := strings.Join(b.Left, " "); got != ".public-exclude CLAUDE.md docs/plans.md notes/ideas.md" {
		t.Error(got)
	}
	const by = "Some Body <" + noreply + "> 1798102800 +0000"
	if got, want := l.git(l.pub, "cat-file", "commit", b.Commit), "tree "+b.Tree+"\nauthor "+by+"\ncommitter "+by+"\n\nchore: begin in public"; got != want {
		t.Errorf("%s\nnot\n%s", got, want)
	}
	if got := l.git(l.pub, "ls-files", "-s"); strings.Count(got, "\n") != 2 || !strings.Contains(got, "100755") {
		t.Error(got)
	}
	if got := l.git(l.pub, "status", "--porcelain"); got != "" {
		t.Error(got)
	}
	if got := l.git(l.pub, "for-each-ref", "--format=%(refname)"); got != "refs/heads/trunk" {
		t.Error(got)
	}
	// Nothing of the private repository but the three files is in there.
	if got := l.git(l.pub, "count-objects", "-v"); !strings.Contains(got, "count: 6\n") && !strings.Contains(got, "in-pack: 6\n") {
		t.Error(got)
	}
	if got := l.git(l.pub, "config", "user.email"); got != noreply {
		t.Error(got)
	}

	// The same order, the same commit, wherever and whenever; another date, another.
	o := l.order()
	o.Dir = l.top + "/again"
	t.Setenv("TZ", "Asia/Tokyo")
	t.Setenv("GIT_AUTHOR_DATE", "2001-01-01T00:00:00Z")
	again, ps := r.Build(o)
	wants(t, "again", ps)
	if again.Commit != b.Commit {
		t.Errorf("%s, then %s", b.Commit, again.Commit)
	}
	o.Dir, o.Date = l.top+"/later", day.Add(time.Second)
	later, ps := r.Build(o)
	wants(t, "later", ps)
	if later.Commit == b.Commit || later.Tree != b.Tree {
		t.Errorf("%+v", later)
	}
}

// TestBuildPaths: whatever a file is called, it is the same file there; but one that would leave the checkout is refused.
func TestBuildPaths(t *testing.T) {
	l := newLab(t)
	odd := []string{`a "b" \c.md`, "a\tb\nc.md", "\u010d \u00e9.md", " x ", "docs/#.md"}
	if runtime.GOOS == "windows" {
		t.Log("NOT TESTED on Windows: quotes, a backslash, a tab, a line's end, and a space at the end of a file's name, which it cannot have")
		odd = []string{"a 'b'.md", "a;b.md", "\u010d \u00e9.md", " x", "docs/#.md"}
	}
	for _, f := range odd {
		l.put(l.priv+"/"+f, f)
	}
	from := l.commit(l.priv, "chore: x")
	b, ps := l.repo(l.priv).Build(l.order())
	wants(t, "odd names", ps)
	if b.Files != 8 {
		t.Errorf("%+v", b)
	}
	l.git(l.priv, "clean", "-qfd")
	blob := l.git(l.priv, "rev-parse", "HEAD:README.md")
	tree := func(entries string) string {
		cmd := exec.Command("git", "-C", l.priv, "mktree")
		cmd.Stdin = strings.NewReader(entries)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	all := l.git(l.priv, "ls-tree", from) + "\n"
	for _, name := range []string{".GIT", ".."} {
		bad := tree(all + "040000 tree " + tree("100644 blob "+blob+"\tconfig\n") + "\t" + name + "\n")
		o := l.order()
		o.Dir, o.From = l.top+"/bad", l.git(l.priv, "commit-tree", "-m", "x", bad)
		b, ps := l.repo(l.priv).Build(o)
		wants(t, name, ps, "a path that leaves the checkout")
		if b.Done {
			t.Error(name)
		}
	}
}

// TestBuildHooked: git's variables of a hook lead nobody elsewhere.
func TestBuildHooked(t *testing.T) {
	l := newLab(t)
	l.git(l.top, "init", "-q", l.top+"/other")
	t.Setenv("GIT_DIR", l.top+"/other/.git")
	l.put(l.top+"/template/hooks/pre-push", "#!/bin/sh\n")
	t.Setenv("GIT_TEMPLATE_DIR", l.top+"/template")
	b, ps := l.repo(l.priv).Build(l.order())
	wants(t, "in a hook", ps)
	if _, err := os.Stat(l.pub + "/.git/hooks"); !b.Done || err == nil {
		t.Error("not done, or with somebody's hooks")
	}
}

func TestBuildRefuses(t *testing.T) {
	l := newLab(t)
	no := func(name string, change func(o *Order), words ...string) {
		t.Helper()
		o := l.order()
		change(&o)
		b, ps := l.repo(l.priv).Build(o)
		wants(t, name, ps, words...)
		if _, err := os.Stat(l.pub); b.Done || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: something was made", name)
		}
	}
	same := func(*Order) {}
	l.put(l.priv+"/new", "x")
	no("a file that is not committed", same, "1 files that are not committed")
	l.put(l.priv+"/README.md", "x")
	no("two", same, "2 files that are not committed")
	l.git(l.priv, "checkout", "-q", "README.md")
	os.Remove(l.priv + "/new")

	no("no such commit", func(o *Order) { o.From = "none" }, "there is no such commit")
	no("an option for a commit", func(o *Order) { o.From = "--all" }, "there is no such commit")
	no("a message", func(o *Order) { o.Message = "Begin" }, "the message: ")
	no("inside the repository", func(o *Order) { o.Dir = l.priv + "/x" }, "inside a repository")
	no("inside another", func(o *Order) { l.git(l.top, "init", "-q", l.top+"/other"); o.Dir = l.top + "/other/x" }, "inside a repository")
	no("nowhere", func(o *Order) { o.Dir = l.top + "/a/b" }, "is not there")
	no("a file", func(o *Order) { l.put(l.top+"/f", ""); o.Dir = l.top + "/f" }, "it is none")
	no("not empty", func(o *Order) { o.Dir = l.list }, "not empty")

	l.put(l.list+"/addresses.txt", "fine@public.example\n")
	no("no name", same, "does not say whose name")
	l.put(l.list+"/addresses.txt", "Some Body <"+personal+">\n")
	no("the personal address", same, "one of the private repository's commits")
	l.put(l.list+"/addresses.txt", someAddresses)
	l.put(l.list+"/names.txt", "")
	no("no names", same, "names.txt has no name")
	l.put(l.list+"/names.txt", someNames)

	was := l.git(l.priv, "rev-parse", "HEAD")
	commit := func(file, s string) {
		l.put(l.priv+"/"+file, s)
		l.commit(l.priv, "chore: x")
	}
	back := func() { l.git(l.priv, "reset", "-q", "--hard", was) }
	commit(".public-exclude", "docs/plans.md\ndocs/none.md\nno\n../x\n./notes/\n")
	no("lines that name nothing", same, ".public-exclude:2 names nothing", ".public-exclude:3 names nothing", ".public-exclude:4: no path", ".public-exclude:5: no path")
	commit(".public-exclude", "docs/\nREADME.md\nnotes/\nrun\n")
	no("nothing left", same, "nothing is left")
	os.Remove(l.priv + "/.public-exclude")
	l.commit(l.priv, "chore: x")
	no("no list", same, "there is no .public-exclude")
	back()
	if err := os.Symlink("README.md", l.priv+"/link"); err != nil {
		t.Skip(err)
	}
	l.commit(l.priv, "chore: x")
	no("a link", same, "link is no plain file")
	back()
	l.git(l.priv, "update-index", "--add", "--cacheinfo", "160000,"+was+",kestrel")
	l.git(l.priv, "commit", "-qm", "chore: x")
	_, ps := l.repo(l.priv).Build(l.order())
	wants(t, "a private name, shown", ps, "files that are not committed", "kestrel is no plain file")
	hide := l.repo(l.priv)
	hide.Shown, hide.Told = false, false
	_, ps = hide.Build(l.order())
	wants(t, "a private name, hidden", ps, "files that are not committed", "a private name, which is not said here")
	l.git(l.priv, "reset", "-q", "--hard", was)

	r := l.repo(l.priv)
	r.Conf.Module = "birds.example/kite"
	_, ps = r.Build(l.order())
	wants(t, "no repository's module", ps, "is not the module at the top")

	l.built()
	o := l.order()
	o.Dir = l.top + "/more"
	l.put(l.pub+"/.public-exclude", "# none\n")
	l.commit(l.pub, "chore: x")
	_, ps = l.repo(l.pub).Build(o)
	wants(t, "of the public one", ps, "a public repository already")

	l.git(l.top, "clone", "-q", "--depth=1", "file://"+l.priv, l.top+"/shallow")
	_, ps = l.repo(l.top + "/shallow").Build(o)
	wants(t, "a shallow clone", ps, "this clone is shallow")
}

// TestBuildFails: what was begun is taken away again.
func TestBuildFails(t *testing.T) {
	l := newLab(t)
	blob := l.git(l.priv, "rev-parse", "HEAD:README.md")
	if err := os.Remove(l.priv + "/.git/objects/" + blob[:2] + "/" + blob[2:]); err != nil {
		t.Fatal(err)
	}
	b, ps := l.repo(l.priv).Build(l.order())
	wants(t, "a broken repository", ps, "taken away again")
	if _, err := os.Stat(l.pub); b.Done || err == nil {
		t.Error("something is left")
	}
}

// looker is a public repository that was built, and what is found in it; after each look it is again as it was built.
type looker struct {
	*lab
	first string
}

func newLooker(t *testing.T) *looker {
	t.Helper()
	l := newLab(t)
	l.built()
	return &looker{l, l.git(l.pub, "rev-parse", "HEAD")}
}

func (l *looker) see(name string, want ...string) Looked {
	l.t.Helper()
	got, ps := l.repo(l.pub).Leaks("HEAD")
	wants(l.t, name, ps)
	found(l.t, name, got.Findings, want...)
	l.git(l.pub, "reset", "-q", "--hard", l.first)
	return got
}

func (l *looker) hidden(name string, want ...string) {
	l.t.Helper()
	r := l.repo(l.pub)
	r.Shown, r.Told = false, false
	got, ps := r.Leaks("HEAD")
	wants(l.t, name, ps)
	found(l.t, name+", hidden", got.Findings, want...)
}

func TestLeaksFiles(t *testing.T) {
	l := newLooker(t)
	if g := l.see("what was built"); g.Commits != 1 || g.Files != 3 || g.Names != 3 || !g.Linked || g.Commit != l.first {
		t.Errorf("%+v", g)
	}

	l.put(l.pub+"/a.md", "a kestrel\n")
	c := l.commit(l.pub, "fix: x")
	l.git(l.pub, "revert", "--no-edit", "HEAD")
	g := l.see("what a later commit takes away", "name a.md:1 kestrel [names.txt:2]")
	if g.Commits != 3 || g.Findings[0].Commit != c {
		t.Errorf("%+v", g)
	}
}

func TestLeaksMessages(t *testing.T) {
	l := newLooker(t)
	l.commit(l.pub, "fix: as the kestrel does\n\nby "+personal)
	l.see("a message", "name commit "+short(l.lab)+":1 kestrel [names.txt:2]", "user commit "+short(l.lab)+":3 "+personal, "address commit "+short(l.lab)+":3 "+personal)
	l.commit(l.pub, "fix: x", "-c", "user.name=Moorhen")
	l.see("a name of an author", "name commit "+short(l.lab)+" moorhen x2 [names.txt:3] (in its head)")
	l.commit(l.pub, "fix: x", "-c", "user.email=strange")
	l.see("an address that is none", "address commit "+short(l.lab)+" strange x2")
}

func TestLeaksPrivate(t *testing.T) {
	l := newLooker(t)
	l.put(l.pub+"/a.md", "see docs/plans.md, notes/ and [it](none.md)\n")
	l.commit(l.pub, "fix: x")
	l.see("what stays private", "not-shipped a.md:1 docs/plans.md", "not-shipped a.md:1 notes", "dead-link a.md:1 none.md")
	l.put(l.pub+"/docs/plans.md", "x\n")
	l.put(l.pub+"/a/CLAUDE.md", "x\n")
	l.put(l.pub+"/a/.claude/x", "x\n")
	l.commit(l.pub, "fix: x")
	l.see("private files", "private-file a/.claude/x", "private-file a/CLAUDE.md", "not-shipped a/CLAUDE.md CLAUDE.md (in the file's name)", "private-file docs/plans.md", "not-shipped docs/plans.md docs/plans.md (in the file's name)")
}

func TestLeaksMerge(t *testing.T) {
	l := newLooker(t)
	// A merge brings what neither side has.
	l.git(l.pub, "switch", "-qc", "side")
	l.put(l.pub+"/b.md", "x\n")
	l.commit(l.pub, "fix: x")
	l.git(l.pub, "switch", "-q", "trunk")
	l.put(l.pub+"/c.md", "x\n")
	l.commit(l.pub, "fix: x")
	l.git(l.pub, "merge", "-q", "--no-commit", "side")
	l.put(l.pub+"/c.md", "a moorhen\n")
	l.commit(l.pub, "fix: x")
	l.see("a merge", "name c.md:1 moorhen [names.txt:3]")
	l.git(l.pub, "branch", "-qD", "side")
}

func TestLeaksTags(t *testing.T) {
	l := newLooker(t)
	// Tags.
	l.git(l.pub, "tag", "kestrel")
	l.git(l.pub, "-c", "user.email="+personal, "tag", "-am", "a moorhen", "v1")
	l.git(l.pub, "tag", "-am", "x", "v2", "v1")
	l.git(l.pub, "tag", "-d", "v1")
	l.git(l.pub, "update-ref", "refs/tags/moor-hen", l.git(l.pub, "rev-parse", "v2"))
	l.see("an annotated tag by another name", "name tag kestrel kestrel [names.txt:2]", "name tag moor-hen moorhen [names.txt:3]",
		"name tag moor-hen moorhen x2 [names.txt:3]", "user tag moor-hen "+personal+" (in its head)", "address tag moor-hen "+personal+" (in its head)",
		"user tag v2 "+personal+" (in its head)", "address tag v2 "+personal+" (in its head)", "name tag v2:1 moorhen [names.txt:3]")
	l.git(l.pub, "tag", "-d", "moor-hen")
	l.see("tags", "name tag kestrel kestrel [names.txt:2]", "user tag v2 "+personal+" (in its head)", "address tag v2 "+personal+" (in its head)", "name tag v2:1 moorhen [names.txt:3]")
	l.hidden("tags", "name tag "+l.first[:12]+" [names.txt:2]", "user tag v2 (in its head)", "address tag v2 (in its head)", "name tag v2:1 [names.txt:3]")
	l.git(l.pub, "tag", "-d", "v2", "kestrel")
}

func TestLeaksHidden(t *testing.T) {
	l := newLooker(t)
	// A file whose name is private is told by its hash.
	l.put(l.pub+"/kestrel.md", "x\n")
	l.commit(l.pub, "fix: x")
	blob := l.git(l.pub, "rev-parse", "HEAD:kestrel.md")
	l.hidden("a private name of a file", "name file "+blob[:12]+" [names.txt:2] (in the file's name)")
	l.see("a private name of a file", "name kestrel.md kestrel [names.txt:2] (in the file's name)")
}

func TestLeaksHistory(t *testing.T) {
	l := newLooker(t)
	// The private repository's own commits.
	l.git(l.pub, "fetch", "-q", l.priv, "trunk")
	l.git(l.pub, "reset", "-q", "--hard", "FETCH_HEAD")
	got, ps := l.repo(l.pub).Leaks("HEAD")
	wants(t, "the private history", ps)
	if !slices.ContainsFunc(got.Findings, func(f *Finding) bool { return f.Kind == "private-commit" && f.Commit == got.Commit }) {
		t.Errorf("the private history: %q", finds(got.Findings))
	}
	l.git(l.pub, "reset", "-q", "--hard", l.first)
}

func TestLeaksReplaced(t *testing.T) {
	l := newLooker(t)
	// A replaced object is not what is pushed.
	l.put(l.pub+"/a.md", "a kestrel\n")
	bad := l.commit(l.pub, "fix: x")
	l.git(l.pub, "replace", bad, l.first)
	l.see("a replaced commit", "name a.md:1 kestrel [names.txt:2]")
	l.git(l.pub, "replace", "-d", bad)
	var said strings.Builder
	cmd := repo(l.pub).cmd("log", "-1")
	if cmd.Stderr = &said; cmd.Run() != nil || said.String() != "" { // of the empty file of grafts that stands for any other
		t.Errorf("git has advice for us: %s", &said)
	}
}

func TestLeaksSecrets(t *testing.T) {
	l := newLooker(t)
	l.secret = "Just so."
	l.see("a secret", "secret docs/guide.md:7 some-key")
	l.commit(l.pub, "fix: x\n\nJust so.")
	l.see("a secret in a message", "secret commit "+l.git(l.pub, "rev-parse", "HEAD")[:12]+":7 some-key", "secret docs/guide.md:7 some-key")
	l.put(l.pub+"/x.gz", gzipped(strings.Repeat("Just so. ", 20), ""))
	l.put(l.pub+"/a.yml", "Just so.\n")
	l.commit(l.pub, "fix: x")
	l.see("secrets", "archive x.gz", "secret a.yml:7 some-key", "secret docs/guide.md:7 some-key", "secret x.gz some-key (in a gzip)")
	l.put(l.list+"/kite.accept.txt", "secret docs/guide.md some-key 1\ndead-link a.md none.md 1\nname b.md kestrel 1\n")
	l.put(l.pub+"/a.md", "[x](none.md)\n")
	l.put(l.pub+"/b.md", "a kestrel\n")
	l.commit(l.pub, "fix: x")
	l.see("what is known")
}

func short(l *lab) string { return l.git(l.pub, "rev-parse", "HEAD")[:12] }

func TestLeaksRefuses(t *testing.T) {
	l := newLab(t)
	l.built()
	no := func(name, rev string, r Repo, words ...string) {
		t.Helper()
		got, ps := r.Leaks(rev)
		wants(t, name, ps, words...)
		if len(got.Findings) != 0 {
			t.Errorf("%s: %q", name, finds(got.Findings))
		}
	}
	r := l.repo(l.pub)
	no("no commit", "none", r, "no such commit")
	r.Secrets = func(string) ([]Secret, error) { return nil, errors.New("gitleaks is ill") }
	no("no gitleaks", "HEAD", r, "gitleaks is ill")
	r.Secrets = func(string) ([]Secret, error) { return nil, nil }
	no("a gitleaks that is blind", "HEAD", r, "did not find the secret that was planted")
	for _, file := range []string{"99", "-1", "x"} {
		r.Secrets = func(string) ([]Secret, error) { return []Secret{{"planted", "planted", 1}, {"a", file, 1}}, nil }
		no("a gitleaks that saw another file", "HEAD", r, "a file that it was not given")
	}
	r = l.repo(l.pub)
	l.git(l.top, "init", "-q", "-b", "trunk", l.top+"/empty")
	l.git(l.top+"/empty", "-c", "user.name=x", "-c", "user.email="+noreply, "commit", "-q", "--allow-empty", "-m", "x")
	no("no file", "HEAD", l.repo(l.top+"/empty"), "nothing was looked at")

	os.Rename(l.list+"/names.txt", l.list+"/away")
	no("no names", "HEAD", r, "names.txt is missing")
	os.Rename(l.list+"/away", l.list+"/names.txt")
	t.Setenv(PlaceVar, l.priv+"/lists")
	l.put(l.priv+"/lists/names.txt", someNames)
	l.put(l.priv+"/lists/addresses.txt", someAddresses)
	no("lists in the private repository", "HEAD", r, "inside the private repository")
	t.Setenv(PlaceVar, l.list)

	l.git(l.pub, "config", "roads.private", l.top+"/none")
	no("the private repository is gone", "HEAD", r, "is not there")
	l.git(l.pub, "config", "roads.private", l.pub)
	no("it is its own private one", "HEAD", r, "is not there")
	l.git(l.pub, "config", "roads.private", l.priv)
	l.put(l.priv+"/.public-exclude", "none\n")
	l.commit(l.priv, "chore: x")
	no("a list that names nothing", "HEAD", r, ".public-exclude:1 names nothing")
	os.Remove(l.priv + "/.public-exclude")
	l.commit(l.priv, "chore: x")
	no("no list", "HEAD", r, "there is no .public-exclude")

	l.git(l.pub, "config", "--unset", "roads.private")
	got, ps := r.Leaks("HEAD")
	wants(t, "not linked", ps)
	if got.Linked {
		t.Error("linked to nothing")
	}
}

func TestAddresses(t *testing.T) {
	l := newLab(t)
	l.built()
	r := l.repo(l.pub)
	got, ps := r.Addresses("")
	wants(t, "what was built", ps)
	if len(got) != 1 || got[0] != (Addressed{noreply, 2, "commit " + short(l), true}) {
		t.Errorf("%+v", got)
	}
	l.git(l.pub, "switch", "-qc", "side")
	l.commit(l.pub, "fix: x", "-c", "user.email="+personal)
	l.git(l.pub, "switch", "-q", "trunk")
	got, ps = r.Addresses("")
	wants(t, "another branch", ps, "2 times, first in commit ")
	if len(got) != 2 || got[1].Address != personal || got[1].Public {
		t.Errorf("%+v", got)
	}
	r.Shown, r.Told = false, false
	got, _ = r.Addresses("")
	if len(got) != 2 || got[0].Address != noreply || got[1].Address != "" {
		t.Errorf("%+v", got)
	}
	l.git(l.pub, "-c", "user.email=x@y.example", "tag", "-am", "x", "v0", "side")
	l.git(l.pub, "switch", "-q", "side")
	_, ps = r.Addresses("trunk")
	wants(t, "trunk alone", ps)
	l.git(l.pub, "switch", "-q", "trunk")
	l.git(l.pub, "-c", "user.email=x@y.example", "tag", "-am", "x", "v1")
	_, ps = r.Addresses("trunk")
	wants(t, "a tag", ps, "1 times, first in tag "+l.git(l.pub, "rev-parse", "v1")[:12])
	l.git(l.pub, "tag", "-d", "v1")
	l.commit(l.pub, "fix: x", "-c", "user.email=")
	_, ps = r.Addresses("trunk")
	wants(t, "no address", ps, "2 times")
	_, ps = r.Addresses("none")
	wants(t, "no such commit", ps, "no such commit")
	l.git(l.top, "init", "-q", l.top+"/empty")
	_, ps = l.repo(l.top + "/empty").Addresses("")
	wants(t, "an empty repository", ps, "nothing was looked at")
	l.put(l.list+"/addresses.txt", "")
	_, ps = r.Addresses("")
	wants(t, "no list", ps, "has no address in it")
}

// TestPulls: what GitHub makes of a pull request by itself is looked at too: it carries the account's own address, where the account does not hide that.
func TestPulls(t *testing.T) {
	l := newLab(t)
	l.built()
	r := l.repo(l.pub)
	see := func(name string, words ...string) []Addressed {
		t.Helper()
		was, there := l.git(l.pub, "for-each-ref"), l.git(l.bare, "for-each-ref")
		got, ps := r.Pulls()
		wants(t, name, ps, words...)
		if l.git(l.pub, "for-each-ref") != was || l.git(l.bare, "for-each-ref") != there {
			t.Errorf("%s: something was changed", name)
		}
		return got
	}
	if got := see("nothing there"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	l.git(l.pub, "push", "-q", "origin", "trunk")
	l.git(l.pub, "switch", "-qc", "side")
	l.commit(l.pub, "fix: x")
	l.git(l.pub, "push", "-q", "origin", "side:refs/pull/7/head", "side:refs/heads/side")
	l.commit(l.pub, "fix: y")
	l.git(l.pub, "push", "-q", "origin", "side:refs/pull/x") // no pull request has such a name
	l.git(l.pub, "reset", "-q", "--hard", "HEAD~1")
	if got := see("a clean one"); len(got) != 1 || !got[0].Public || got[0].Count != 2 || !strings.HasPrefix(got[0].First, "pull request 7, commit ") {
		t.Errorf("%+v", got) // and trunk's own commit is not among them
	}
	l.git(l.pub, "switch", "-qc", "merge", "trunk")
	l.commit(l.pub, "fix: another")
	const account = "real.person@account.example"
	l.git(l.pub, "-c", "user.email="+account, "merge", "-q", "--no-ff", "-m", "Merge", "side")
	merge := l.git(l.pub, "rev-parse", "HEAD")
	l.git(l.pub, "push", "-q", "origin", "merge:refs/pull/7/merge")
	const byGitHub = "committer.email=noreply@github.com"
	l.git(l.pub, "-c", byGitHub, "commit", "-q", "--amend", "--no-edit", "--reset-author")
	l.git(l.pub, "push", "-q", "origin", "HEAD:refs/pull/8/merge", "HEAD:refs/pull/9/head")
	if got := see("made by GitHub", "2 times, first in pull request 7, commit "); slices.ContainsFunc(got, func(a Addressed) bool { return a.Address == github }) {
		t.Errorf("%+v", got)
	}
	if got, ps := r.Addresses("merge"); !slices.ContainsFunc(got, func(a Addressed) bool { return a.Address == github && !a.Public }) || len(ps) != 1 {
		t.Errorf("on a branch of ours: %+v %v", got, ps)
	}
	l.git(l.pub, "-c", "author.email="+github, "commit", "-q", "--amend", "--no-edit", "--reset-author")
	l.git(l.pub, "push", "-q", "origin", "HEAD:refs/pull/10/head")
	if got, _ := r.Pulls(); !slices.ContainsFunc(got, func(a Addressed) bool { return a.Address == github && !a.Public && a.Count == 1 }) {
		t.Errorf("as an author: %+v", got)
	}
	l.git(l.pub, "push", "-q", "origin", ":refs/pull/8/merge", ":refs/pull/9/head", ":refs/pull/10/head")
	l.git(l.pub, "switch", "-q", "trunk")
	l.git(l.pub, "branch", "-D", "merge", "side")
	const word = "can be fetched from origin, 2 times, first in pull request 7, commit "
	if got := see("GitHub's own merge", word+merge[:12]+" => if it is one of ours: https://github.com/settings/emails"); !slices.ContainsFunc(got, func(a Addressed) bool { return a.Address == account && !a.Public }) {
		t.Errorf("%+v", got)
	}
	r.Shown, r.Told = false, false
	if got := see("in a log", word); slices.ContainsFunc(got, func(a Addressed) bool { return a.Address == account }) {
		t.Errorf("%+v", got)
	}
	r.Shown, r.Told = true, true
	l.git(l.pub, "remote", "set-url", "origin", l.priv)
	see("elsewhere", "origin leads elsewhere")
	l.git(l.pub, "remote", "remove", "origin")
	see("no origin", "there is no origin")
	l.git(l.pub, "remote", "add", "origin", l.bare)
	if err := os.Rename(l.bare, l.bare+".away"); err != nil {
		t.Fatal(err)
	}
	if got, ps := r.Pulls(); len(ps) != 1 || !strings.Contains(ps[0].Fix, "once origin answers") || len(got) != 0 {
		t.Errorf("no answer: %+v %v", got, ps)
	}
}

// pusher is a public repository that was built, and its pushes, each held to its problems; what is refused changes nothing there.
type pusher struct {
	*lab
	r    Repo
	said Pushed
}

func newPusher(t *testing.T) *pusher {
	t.Helper()
	l := newLab(t)
	l.built()
	return &pusher{lab: l, r: l.repo(l.pub)}
}

func (p *pusher) head() string { return p.git(p.pub, "rev-parse", "HEAD") }
func (p *pusher) word()        { p.t.Setenv(Approved, p.head()[:12]) }

func (p *pusher) push(name string, words ...string) Pushed {
	p.t.Helper()
	before := p.git(p.bare, "for-each-ref")
	got, ps := p.r.Push(func(s Pushed) { p.said = s })
	wants(p.t, name, ps, words...)
	if (len(words) == 0) != got.Done {
		p.t.Errorf("%s: done: %v", name, got.Done)
	}
	if len(words) > 0 && p.git(p.bare, "for-each-ref") != before {
		p.t.Errorf("%s: something arrived", name)
	}
	return got
}

func TestPushWord(t *testing.T) {
	p := newPusher(t)
	got := p.push("no word", "a maintainer's own word")
	if len(got.Steps) != 3 || !strings.Contains(got.Steps[0], p.head()[:12]+", with 1 commits that are not there yet, as trunk to "+p.bare) {
		t.Errorf("%q", got.Steps)
	}
	for _, w := range []string{"1", p.head(), p.head()[:11]} {
		t.Setenv(Approved, w)
		p.push("the word "+w, "does not say "+p.head()[:12])
	}
	p.word()
	p.git(p.pub, "tag", "-am", "x", "v9")
	p.git(p.pub, "config", "push.followTags", "true")
	p.git(p.pub, "branch", "side")
	p.push("the first")
	if len(p.said.Steps) != 3 {
		t.Errorf("it did not say what it would do: %+v", p.said)
	}
	if got := p.git(p.bare, "for-each-ref", "--format=%(refname) %(objectname)"); got != "refs/heads/trunk "+p.head() {
		t.Error(got)
	}
	p.push("again", "origin has this commit already")
	p.commit(p.pub, "fix: a change")
	p.push("the word of another commit", "does not say")
	p.word()
	if got := p.push("the second"); got.Commits != 1 {
		t.Errorf("%+v", got)
	}
}

func TestPushFinds(t *testing.T) {
	p := newPusher(t)
	first := p.head()
	p.put(p.pub+"/a.md", "a kestrel\n")
	p.commit(p.pub, "fix: x")
	p.git(p.pub, "revert", "--no-edit", "HEAD")
	p.word()
	p.push("a find that is taken away", "1 finds of what may not be public")
	p.git(p.pub, "reset", "-q", "--hard", first)
	p.commit(p.pub, "fix: x", "-c", "user.email=strange")
	p.word()
	p.put(p.list+"/kite.accept.txt", "address * strange 2\n")
	p.push("an address", "1 addresses that may not be public")
	p.git(p.pub, "reset", "-q", "--hard", first)
	p.r.Secrets = func(string) ([]Secret, error) { return nil, errors.New("gitleaks is ill") }
	p.word()
	p.push("no gitleaks", "gitleaks is ill")
	p.git(p.pub, "config", "--unset", "roads.private")
	p.r = p.repo(p.pub)
	p.push("of nobody knows what", "of which private repository")
	p.git(p.pub, "config", "roads.private", p.priv)
	p.git(p.pub, "switch", "-qc", "x")
	p.git(p.pub, "branch", "-D", "trunk")
	p.push("no trunk", "no such commit")
}

func TestPushThere(t *testing.T) {
	p := newPusher(t)
	first := p.head()
	p.git(p.pub, "push", "-q", "origin", "trunk", "trunk:refs/heads/other")
	p.commit(p.pub, "fix: x")
	p.word()
	p.push("another branch there", "origin holds 1 branches or tags")
	p.git(p.bare, "update-ref", "-d", "refs/heads/other")
	p.git(p.bare, "update-ref", "refs/tags/v1", first)
	p.push("another tag there", "origin holds 1 branches or tags")
	p.git(p.pub, "tag", "v1", p.head())
	p.push("another tag of that name", "origin holds 1 branches or tags")
	p.git(p.pub, "tag", "-f", "v1", first)
	p.git(p.pub, "tag", "-am", "x", "v2", first)
	p.git(p.pub, "push", "-q", "origin", "v2")
	p.push("the same tags")
	p.git(p.pub, "reset", "-q", "--hard", first)
	p.commit(p.pub, "fix: another")
	p.word()
	p.push("another history", "origin's trunk is no commit below this one")
}

func TestPushWhere(t *testing.T) {
	p := newPusher(t)
	p.word()
	other := p.top + "/else.git"
	p.git(p.top, "init", "-q", "--bare", other)
	p.git(p.pub, "config", "remote.origin.pushurl", other)
	p.push("a pushurl", "origin leads elsewhere")
	p.git(p.pub, "config", "--unset", "remote.origin.pushurl")
	p.git(p.pub, "config", "url."+other+".pushInsteadOf", p.bare)
	p.push("git's settings lead elsewhere", "origin leads elsewhere")
	p.git(p.pub, "config", "--remove-section", "url."+other)
	p.git(p.pub, "remote", "set-url", "--add", "origin", other)
	p.push("two", "origin has 2 addresses")
	p.git(p.pub, "remote", "remove", "origin")
	p.push("no origin", "there is no origin")
	p.git(p.pub, "remote", "add", "origin", p.top+"/none.git")
	p.r.Expected = func(string, string) bool { return true }
	p.push("a repository that is not there", "git ls-remote")
	p.r = p.repo(p.pub)
	p.git(p.pub, "remote", "set-url", "origin", p.bare)

	hook := func(name, s string) {
		p.put(p.bare+"/hooks/"+name, "#!/bin/sh\n"+s)
		os.Chmod(p.bare+"/hooks/"+name, 0o755)
	}
	hook("pre-receive", "echo no such luck >&2\nexit 1\n")
	p.push("refused there", "no such luck")
	hook("pre-receive", "echo 'error: GH007: Your push would publish a private email address.' >&2\nexit 1\n")
	p.push("an address that is hidden", "=> the newest commit has an address that its account on GitHub hides")
	os.Remove(p.bare + "/hooks/pre-receive")
	hook("post-receive", "git update-ref -d refs/heads/trunk\n")
	p.push("gone again", "the remote has something else")
}

// TestLease: somebody who pushes between the look and the push is not run over.
func TestLease(t *testing.T) {
	l := newLab(t)
	l.built()
	t.Setenv(Approved, short(l))
	other := l.git(l.priv, "rev-parse", "HEAD")
	p, ps := l.repo(l.pub).Push(func(Pushed) { l.git(l.priv, "push", "-q", l.bare, other+":refs/heads/trunk") })
	wants(t, "a race", ps, "git push")
	if p.Done || l.git(l.bare, "rev-parse", "trunk") != other {
		t.Error("it was run over")
	}
}

func TestGitHub(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/birds/kite": true, "https://github.com/Birds/Kite.git": true, "git@github.com:birds/kite.git": true, "ssh://git@github.com/birds/kite": true,
		"https://github.com/birds/kite-archive": false, "https://github.com/other/kite": false, "https://github.com.example/birds/kite": false,
		"https://example.com/github.com/birds/kite": false, "http://github.com/birds/kite": false, "https://x@github.com/birds/kite": false, "": false,
	} {
		if GitHub("github.com/birds/kite", url) != want {
			t.Errorf("%s: %v", url, !want)
		}
	}
	if !GitHub("github.com/birds/kite/v2", "https://github.com/birds/kite") || GitHub("example.com/birds/kite", "https://github.com/birds/kite") || GitHub("github.com/birds/kite/x", "https://github.com/birds/kite") {
		t.Error("the module's repository")
	}
}

func TestDate(t *testing.T) {
	for s, want := range map[string]string{"2026-12-24": "2026-12-24T00:00:00Z", "2026-12-24T10:00:00+01:00": "2026-12-24T09:00:00Z", "24.12.2026": "", "": "", "1960-01-01": ""} {
		got, err := ParseDate(s)
		if (err == nil) != (want != "") || err == nil && got.UTC().Format(time.RFC3339) != want {
			t.Errorf("%s: %v, %v", s, got, err)
		}
	}
}

func FuzzObject(f *testing.F) {
	f.Add("tree x\nauthor A <a@b> 1 +0000\ncommitter <> \n\nmessage")
	f.Add("author >x<\nauthor <\ntagger  <a>")
	f.Fuzz(func(t *testing.T, s string) {
		headers(s, func(k, v string) {
			if k == "" {
				t.Fatal("a header without a name")
			}
			if n, a, ok := person(v); ok && !strings.Contains(v, "<"+a+">") || !ok && n+a != "" {
				t.Fatalf("%q: %q %q", v, n, a)
			}
		})
	})
}
