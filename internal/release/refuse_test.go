package release

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	out "github.com/develroads/roads/internal/alone"
	"github.com/develroads/roads/internal/release/lab"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// passed takes the lab to where nothing but a maintainer's word is missing for a tag, without the minutes of a check: that is only remembered.
func passed(l *lab.Lab, v string) {
	l.Helper()
	p := prepare(l, "")
	l.Land(p.Branch, "chore(repo): release "+v)
	believe(l, v)
}

func believe(l *lab.Lab, v string) {
	l.Helper()
	r := at(l)
	_, name, err := r.checked(version(l.T, v))
	must(l.T, err)
	must(l.T, r.remember(name, "believed"))
}

func branches(l *lab.Lab) string {
	return l.Git("for-each-ref", "--format=%(refname:short)", "refs/heads")
}

func TestPrepareRefuses(t *testing.T) {
	l := lab.New(t)
	no := func(want string, words ...string) {
		t.Helper()
		_, ps := at(l).Prepare(want, false)
		wants(t, "prepare "+want, ps, words...)
		if s := branches(l); s != "trunk" {
			t.Errorf("left: %s", s)
		}
		if _, err := os.Stat(l.Dir + "-wt/release-v0.1.0"); err == nil {
			t.Error("a worktree is left")
		}
	}
	l.Put("x", "")
	no("", "not committed:\n?? x")
	l.Commit("chore: x")
	no("", "and origin's is")
	l.Git("push", "-q", "origin", "trunk")
	l.Git("checkout", "-q", "--detach")
	no("", "on no branch")
	l.Git("checkout", "-q", "trunk")
	no("v0.0.9", "too low")
	l.Git("push", "-q", "origin", "trunk:refs/tags/v0.1.0")
	no("", "origin has v0.1.0 already")
	l.Git("push", "-q", "origin", "trunk:refs/tags/v0.3.0", "trunk:refs/tags/v0.10.0", ":refs/tags/v0.1.0")
	no("", "has no release below v0.1.0, and origin has v0.10.0")
	l.Git("push", "-q", "origin", ":refs/tags/v0.3.0", ":refs/tags/v0.10.0")

	// one that git stops halfway is taken back
	hook := filepath.Join(l.Dir, ".git", "hooks", "commit-msg")
	l.Put(hook, "#!/bin/sh\necho no such words >&2\nexit 1\n")
	must(t, os.Chmod(hook, 0o755))
	no("", "no such words")
	must(t, os.Remove(hook))

	p, ps := at(l).Prepare("", true)
	wants(t, "dry", ps)
	if p.Done || p.Version != "v0.1.0" || !strings.Contains(p.Section, "The first words.") || branches(l) != "trunk" {
		t.Errorf("%+v", p)
	}
	prepare(l, "")
	_, ps = at(l).Prepare("", false)
	wants(t, "again", ps, "v0.1.0 was prepared before")
	l.Git("worktree", "remove", l.Dir+"-wt/release-v0.1.0")
	_, ps = at(l).Prepare("", false)
	wants(t, "again, the branch", ps, "git branch -D chore/repo/xxx-release-v0-1-0")
	l.Git("branch", "-D", "chore/repo/xxx-release-v0-1-0")
	must(t, os.MkdirAll(l.Dir+"-wt/release-v0.1.0", 0o755))
	_, ps = at(l).Prepare("", false)
	wants(t, "again, the directory", ps, "was prepared before")
	must(t, os.Remove(l.Dir+"-wt/release-v0.1.0"))

	r := at(l)
	r.Conf.Scopes = []string{"ui"}
	p, ps = r.Prepare("", true)
	wants(t, "no scope repo", ps)
	if p.Branch != "chore/ui/xxx-release-v0-1-0" {
		t.Error(p.Branch)
	}
	must(t, os.RemoveAll(l.Origin))
	_, ps = at(l).Prepare("", false)
	wants(t, "no origin", ps, "ls-remote")
}

// TestOrigin: a release goes to the module's own repository, and nowhere else.
func TestOrigin(t *testing.T) {
	l := lab.New(t)
	see := func(name string, words ...string) {
		t.Helper()
		var ps Problems
		at(l).origin(&ps)
		wants(t, name, ps, words...)
	}
	see("as it is")
	for _, url := range []string{"git@github.com:example/lib.git", "ssh://git@github.com/Example/lib", "https://github.com/example/lib/"} {
		l.Git("config", "remote.origin.url", url)
		see(url)
	}
	for _, url := range []string{"git@github.com:example/lib-archive.git", "https://github.com.example.org/example/lib", "https://github.com/example/lib/x", "../lib"} {
		l.Git("config", "remote.origin.url", url)
		see(url, "origin is "+url)
	}
	l.Git("config", "remote.origin.url", "https://github.com/example/lib")
	l.Git("config", "remote.origin.pushurl", "https://github.com/example/archive")
	see("a push elsewhere", "origin is https://github.com/example/archive")
	l.Git("config", "remote.origin.pushurl", "https://github.com/example/lib")
	l.Git("config", "--add", "remote.origin.pushurl", "git@github.com:example/lib")
	see("two", "more than one address")
	l.Git("remote", "remove", "origin")
	see("none", "there is no origin")
	r := at(l)
	for module, want := range map[string]string{"github.com/a/b": "a/b", "github.com/a/b/v2": "a/b", "github.com/a/b/v12": "a/b",
		"github.com/a/b/v1": "", "github.com/a/b/c": "", "example.com/a/b": "", "github.com/a": ""} {
		if got, err := home(module); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", module, got, err)
		}
	}
	r.Conf.Module = "example.com/a/b"
	var ps Problems
	r.origin(&ps)
	wants(t, "elsewhere", ps, "roads releases no other")
}

func TestCheckRefuses(t *testing.T) {
	l := lab.New(t)
	var told strings.Builder
	see := func(name string, words ...string) {
		t.Helper()
		r := at(l)
		told.Reset()
		r.Say = &told
		_, ps := r.Check(version(t, "v0.1.0"))
		wants(t, name, ps, words...)
	}
	set := func(gates string) {
		t.Helper()
		l.Settings(gates, "")
		l.Commit("chore: gates")
	}
	see("not prepared", "changesets are left", "v0.1.0 is not the newest")
	p := prepare(l, "")
	t.Chdir(p.Dir)
	l.Put("x", "")
	see("dirty", "not committed")
	must(t, os.Remove("x"))

	l.Put("roads.json", `{"module": "github.com/example/lib2", "scopes": ["repo"]}`)
	l.Put("go.mod", "module github.com/example/lib\n\ngo 1.27.1\n\ntool (\n\texample.com/x/cmd/y\n\tgithub.com/example/lib/examples/hello\n)\n\nrequire example.com/x v0.1.0\n\nreplace example.com/x => ./x\n")
	l.Commit("chore: all wrong")
	see("all wrong", "go.mod is of github.com/example/lib, and roads.json of github.com/example/lib2", "go 1.27.1, and would force",
		"go.mod names the tool example.com/x/cmd/y, and what that needs would be asked of everybody", "replaces example.com/x",
		"no gate is named", "no program is named")
	l.Git("reset", "-q", "--hard", "HEAD^")

	// a record
	set(`{"name": "quiet", "record": "raw.txt"}`)
	see("no record", "gate quiet: raw.txt is not committed")
	l.Put("raw.txt", "10 ns/op\n")
	l.Commit("chore: raw")
	see("a silent one", "does not say which code it measured")
	s, ps := at(l).Status()
	wants(t, "status", ps)
	l.Put("raw.txt", "code: "+s.Code+"\n10 ns/op\ncode: 0123\n")
	l.Commit("chore: raw")
	see("half an old one", "is of other code (0123)")
	l.Put("raw.txt", "code: "+s.Code+"\n10 ns/op\n")
	l.Commit("chore: raw")
	see("a good one")
	l.Put("lib_test.go", "package lib\n")
	l.Commit("chore: a test")
	see("a good one, and a test more")
	l.Put("lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"hello\" }\n")
	l.Commit("chore: other code")
	see("of older code", "is of other code")

	// a command
	set(`{"name": "bad", "command": ["git", "no-such-thing"]}, {"name": "gone", "command": ["no-such-program"]}, {"name": "good", "command": ["git", "status"]}`)
	see("commands", "gate bad: git no-such-thing: exit status 1", "gate gone: no-such-program")
	set(`{"name": "writes", "command": ["cp", "go.mod", "copy"]}, {"name": "good", "command": ["git", "status"]}`)
	see("one that writes", "gate writes: cp go.mod copy: the code changed while it was checked: ?? copy")
	if _, err := os.Stat("copy"); err == nil {
		t.Error("a gate writes into the checkout")
	}
	// what git ignores is nothing that changed, and the next gate does not find it
	l.Put(".gitignore", "copy\n")
	set(`{"name": "writes", "command": ["cp", "go.mod", "copy"]}, {"name": "finds", "command": ["test", "!", "-e", "copy"]}`)
	see("one that leaves something")
	set(`{"name": "commits", "command": ["git", "-c", "user.name=x", "-c", "user.email=x", "commit", "-q", "--allow-empty", "-m", "x"]}`)
	see("the same tree in another commit")
	set(`{"name": "commits", "command": ["git", "-c", "user.name=x", "-c", "user.email=x", "revert", "--no-edit", "HEAD"]}`)
	see("one that commits", "changed while it was checked: another commit")

	// the stranger's program, and what the tools say
	set(`{"name": "good", "command": ["git", "status"]}`)
	good, err := os.ReadFile("roads.json")
	must(t, err)
	l.Put("roads.json", strings.Replace(string(good), `"prints": "hello"`, `"prints": "hell"`, 1))
	l.Commit("chore: other words")
	see("other words", `does not print "hell", but:`+"\nit says\nhello")
	l.Put("roads.json", strings.Replace(string(good), "examples/hello", "nowhere", 1))
	l.Commit("chore: no program")
	see("no program", "nowhere")
	l.Put("roads.json", string(good))
	l.Put("vulnerable", "")
	l.Commit("chore: a fault")
	see("govulncheck", "GO-2026-0001 is called")
	if !strings.Contains(told.String(), "== govulncheck, which asks https://vuln.go.dev\n") {
		t.Errorf("whom govulncheck asks is not told:\n%s", &told)
	}
	t.Setenv("GOVULNDB", "file:///nowhere")
	if see("govulncheck, elsewhere", "GO-2026-0001 is called"); !strings.Contains(told.String(), "== govulncheck, which asks file:///nowhere\n") {
		t.Errorf("whom govulncheck asks is not told:\n%s", &told)
	}
	l.Put("tools/go.mod", "module github.com/example/lib/tools\n\ngo 1.27\n")
	l.Commit("chore: no tools")
	see("no tools", "gorelease cannot be had from tools/go.mod", "govulncheck cannot be had")
	l.Git("rm", "-q", "tools/go.mod")
	l.Commit("chore: no module for the tools")
	see("nowhere for tools", "gorelease cannot be had: there is no tools/go.mod => mkdir -p tools && go -C tools mod init github.com/example/lib/tools, and only then go -C tools get -tool ", "govulncheck cannot be had: there is no tools/go.mod")
	mod, err := os.ReadFile("go.mod")
	must(t, err)
	l.Put("go.mod", string(mod)+"\ntool example.com/x/cmd/y\n")
	l.Commit("chore: the trap")
	_, ps = at(l).Check(version(t, "v0.1.0"))
	refused(t, "a tool, and nowhere for it", ps, "go.mod names the tool example.com/x/cmd/y", "It belongs in tools/go.mod: mkdir -p tools && go -C tools mod init github.com/example/lib/tools, and only then go -C tools get -tool example.com/x/cmd/y")
}

// otherGo has Go say something else of itself, by one of its settings' names.
func otherGo(l *lab.Lab, name string) {
	l.Helper()
	wrap(l, "go", `if [ "$1 $2" = "env GOVERSION" ]; then for k; do [ $k = env ] || { [ $k = `+name+` ] && echo other || "$real" env $k; }; done; exit; fi`)
}

// TestRemembered: what has passed is not run again for the same code, and is for other code.
func TestRemembered(t *testing.T) {
	l := lab.New(t)
	count := filepath.Join(t.TempDir(), "count")
	l.Put("count.sh", "echo x >> '"+count+"'\n")
	l.Settings(`{"name": "count", "command": ["sh", "count.sh"]}`, "")
	l.Commit("chore: count")
	l.Git("push", "-q", "origin", "trunk")
	p := prepare(l, "")
	t.Chdir(p.Dir)
	ran := func(want int) {
		t.Helper()
		if b, _ := os.ReadFile(count); bytes.Count(b, []byte("x")) != want {
			t.Errorf("ran %d times, not %d", bytes.Count(b, []byte("x")), want)
		}
	}
	check(l, "v0.1.0")
	check(l, "v0.1.0")
	ran(1)
	l.Put("README.md", "x")
	l.Commit("docs: x")
	check(l, "v0.1.0")
	ran(2)
	t.Setenv("GOFLAGS", "-count=1") // no gate gets it
	check(l, "v0.1.0")
	ran(2)
	otherGo(l, "GOVERSION")
	check(l, "v0.1.0")
	ran(3)
}

// TestCampaign: a fuzz target is asked for again when what it is built from changed, and only then.
func TestCampaign(t *testing.T) {
	l := lab.New(t)
	const target = "package %\n\nimport \"testing\"\n\nfunc Fuzz@(f *testing.F) { f.Fuzz(func(t *testing.T, b []byte) { if len(b) > 0 && b[0] == '!' { t.Error() } }) }\n"
	fuzz := func(dir, pkg, name string) {
		l.Put(dir+"/"+strings.ToLower(name)+"_test.go", strings.NewReplacer("%", pkg, "@", name).Replace(target))
	}
	fuzz("a", "a", "One")
	fuzz("a", "a", "Two")
	fuzz("b", "b_test", "Three")
	l.Put("a/a.go", "package a\n")
	l.Put("b/b.go", "package b\n\nimport _ \"github.com/example/lib/c\"\n")
	l.Put("c/c.go", "package c\n\nimport \"embed\"\n\n//go:embed data/x\nvar X embed.FS\n")
	l.Put("c/data/x", "x")
	l.Put("a/other_test.go", "package a\n\nfunc Fuzzy() {}\n\ntype T int\n\nfunc (T) FuzzNot(x int) {}\n")
	l.Settings(`{"name": "fuzz", "campaign": "1s"}`, "")
	l.Commit("chore: fuzz")
	left := func(name string, want ...string) {
		t.Helper()
		s, ps := at(l).Status()
		wants(t, name, ps)
		if !slices.Equal(s.Gates[0].Left, want) || s.Gates[0].Done != (len(want) == 0) {
			t.Errorf("%s: %+v, not %q", name, s.Gates[0], want)
		}
		for _, j := range s.Gates[0].jobs { // now it is passed
			must(t, at(l).remember(j.key, j.what))
		}
	}
	change := func(file, s string, want ...string) {
		t.Helper()
		l.Put(file, s)
		l.Commit("chore: " + file)
		left(file, want...)
	}
	all := []string{"a FuzzOne", "a FuzzTwo", "b FuzzThree"}
	left("at first", all...)
	left("then")
	change("README.md", "x")
	change("lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"hello\" }\n")
	change("c/c_test.go", "package c\n")
	change("c/testdata/x", "x")
	change("c/c.go", "package c\n\nimport \"embed\"\n\n// X is x.\n//\n//go:embed data/x\nvar X embed.FS\n", "b FuzzThree")
	change("c/data/x", "y", "b FuzzThree")
	change("a/a.go", "// Package a is.\npackage a\n", "a FuzzOne", "a FuzzTwo")
	change("a/more_test.go", "package a\n", "a FuzzOne", "a FuzzTwo")
	change("a/testdata/words", "x", "a FuzzOne", "a FuzzTwo")
	change("a/testdata/fuzz/FuzzOne/x", "go test fuzz v1\n[]byte(\"x\")\n", "a FuzzOne")
	change("go.mod", "module github.com/example/lib\n\ngo 1.26\n", all...)
	change("go.sum", "", all...)
	otherGo(l, "GOVERSION")
	left("another Go", all...)
	r := at(l)
	r.Conf.Gates[0].Campaign *= 2
	if s, _ := r.Status(); len(s.Gates[0].Left) != 3 {
		t.Errorf("a longer one: %+v", s.Gates[0])
	}

	l.Git("rm", "-qr", "a", "b")
	l.Commit("chore: none")
	_, ps := at(l).Status()
	wants(t, "none", ps, "has no fuzz target")
}

// TestFuzzed: the campaign is really run; an input that it finds stops the release, and stays.
func TestFuzzed(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "fuzz", "campaign": "1s"}`, "")
	l.Put("lib_test.go", "package lib\n\nimport \"testing\"\n\nfunc FuzzLen(f *testing.F) {\n\tf.Fuzz(func(t *testing.T, b []byte) {\n\t\tif len(b) > 1000000 {\n\t\t\tt.Error()\n\t\t}\n\t})\n}\n")
	l.Commit("chore: fuzz")
	l.Git("push", "-q", "origin", "trunk")
	t.Chdir(prepare(l, "").Dir)
	var said bytes.Buffer
	r := at(l)
	r.Say = &said
	c, ps := r.Check(version(t, "v0.1.0"))
	wants(t, "fuzz", ps)
	if !strings.Contains(said.String(), "fuzz: elapsed: 1s") || !slices.Contains(c.Gates[0].jobs[0].args, "-parallel") || !c.Gates[0].Done || len(c.Gates[0].Left) != 0 {
		t.Errorf("%+v\n%s", c, said.String())
	}
	l.Put("lib_test.go", "package lib\n\nimport \"testing\"\n\nfunc FuzzLen(f *testing.F) {\n\tf.Fuzz(func(t *testing.T, b []byte) {\n\t\tif len(b) > 3 {\n\t\t\tt.Error()\n\t\t}\n\t})\n}\n")
	l.Commit("chore: a fault")
	_, ps = at(l).Check(version(t, "v0.1.0"))
	wants(t, "an input", ps, "changed while it was checked: ?? testdata/")
	if in, _ := filepath.Glob("testdata/fuzz/FuzzLen/*"); len(in) != 1 {
		t.Errorf("the input: %v", in)
	}
}

func TestTagRefuses(t *testing.T) {
	l := lab.New(t)
	none := func() {
		t.Helper()
		if s := l.Git("tag") + l.Git("ls-remote", "--tags", "origin"); s != "" {
			t.Errorf("a tag is there: %s", s)
		}
	}
	no := func(name string, words ...string) {
		t.Helper()
		done, ps := tag(l, "v0.1.0")
		wants(t, name, ps, words...)
		if done.Done != 0 {
			t.Errorf("%s: %+v", name, done)
		}
		none()
	}
	no("not prepared", "changesets are left", "not the newest", "nothing remembers")
	passed(l, "v0.1.0")

	for _, word := range []string{"", "1", "v0.1.1"} { // a maintainer's word is for a version
		t.Setenv(Approved, word)
		plan, ps := at(l).Tag(version(t, "v0.1.0"))
		wants(t, "the word "+word, ps, "ROADS_RELEASE_APPROVED does not say v0.1.0 => a maintainer's own word for v0.1.0 first")
		if plan.Done != 0 || len(plan.Steps) != 3 || !strings.HasPrefix(plan.Steps[0], "sign the tag v0.1.0 on "+l.Git("rev-parse", "HEAD")+", as lib <"+lab.Mail+">") {
			t.Errorf("%+v", plan)
		}
		none()
	}
	os.Unsetenv(Approved)

	l.Put("x", "")
	no("dirty", "not committed")
	must(t, os.Remove("x"))
	l.Put(".changes/late.md", "---\nkind: fixed\n---\n\nx\n")
	l.Commit("fix: late")
	l.Git("push", "-q", "origin", "trunk")
	no("a late changeset", "changesets are left", "nothing remembers")
	l.Git("reset", "-q", "--hard", "HEAD^")
	l.Git("push", "-qf", "origin", "trunk")
	l.Git("switch", "-qc", "elsewhere")
	no("a branch", "this checkout is on elsewhere")
	l.Git("switch", "-q", "trunk")

	for _, v := range []struct{ name, runs, words string }{
		{"running", lab.Runs("completed", "success", "in_progress", ""), `"check 1" is not done: in_progress`},
		{"queued", lab.Runs("queued", "", "completed", "success"), `"check 0" is not done: queued`},
		{"red", lab.Runs("completed", "failure", "completed", "success"), `"check 0" is not green: failure`},
		{"on the second page", strings.ReplaceAll(lab.Runs("completed", "success")+strings.Replace(lab.Runs("completed", "cancelled"), "2000", "2001", 1), `:1,`, `:2,`), `not green: cancelled`},
		{"none", lab.Runs(), "has no good check"},
		{"none that ran", lab.Runs("completed", "skipped", "completed", "neutral"), "has no good check"},
		{"not JSON", "{", "unexpected EOF"},
	} {
		l.GitHubSays("runs", v.runs)
		no(v.name, v.words)
	}
	if s := l.Asked("asked"); !strings.Contains(s, "api --paginate repos/example/lib/commits/"+l.Git("rev-parse", "HEAD")+"/check-runs") {
		t.Error(s)
	}
	must(t, os.Remove(filepath.Join(l.GitHub, "runs")))
	no("GitHub is not there", "release not found")
	l.GitHubSays("runs", lab.Runs("completed", "skipped", "completed", "success", "completed", "neutral"))
	l.GitHubSays("workflows", strings.ReplaceAll(lab.Workflows("completed", "success"), "check.yml", "codeql.yml"))
	no("only another workflow", "has no .github/workflows/check.yml")
	l.GitHubSays("workflows", lab.Workflows("completed", "success"))

	may, err := os.ReadFile("docs/release-signers")
	must(t, err)
	// who signs, and the addresses that become public with it
	l.Key("other")
	no("another key", "no key that docs/release-signers gives to lib@example.com today signed v0.1.0")
	l.Git("config", "--global", "--unset", "user.signingKey")
	no("no key", "nothing was pushed, and no tag is left")
	l.Key("key")
	l.Git("config", "--global", "user.email", "home@example.com")
	no("the tagger's address", "the tag would carry the address home@example.com")
	l.Git("commit", "-q", "--amend", "--no-edit", "--reset-author")
	l.Git("push", "-qf", "origin", "trunk")
	l.Git("config", "--global", "user.email", lab.Mail)
	no("the commit's address", "the commit carries the address home@example.com")
	l.Git("commit", "-q", "--amend", "--no-edit", "--author", "x <y@example.com>")
	l.Git("push", "-qf", "origin", "trunk")
	no("the author's address", "the commit carries the address y@example.com")
	l.Git("-c", "user.email=home@example.com", "commit", "-q", "--amend", "--no-edit", "--author", "lib <"+lab.Mail+">")
	l.Git("push", "-qf", "origin", "trunk")
	no("the committer's address", "the commit carries the address home@example.com")
	l.Git("rm", "-q", "docs/release-signers")
	l.Git("commit", "-q", "--amend", "--no-edit", "--reset-author")
	l.Git("push", "-qf", "origin", "trunk")
	no("no signers", "docs/release-signers is not committed", "the tag would carry", "the commit carries", "nothing remembers")
	l.Put("docs/release-signers", string(may))
	l.Commit("chore: signers")
	l.Git("push", "-q", "origin", "trunk")
	believe(l, "v0.1.0")

	// a key that is found to be wrong only once it has signed: the setting names no public half
	l.Git("config", "--global", "user.signingKey", filepath.Join(t.TempDir(), "none"))
	no("no such key", "nothing was pushed, and no tag is left")
	private, err := os.ReadFile(filepath.Join(filepath.Dir(l.Dir), "other"))
	must(t, err)
	alone := filepath.Join(t.TempDir(), "alone")
	must(t, os.WriteFile(alone, private, 0o600))
	l.Git("config", "--global", "user.signingKey", alone)
	no("a stranger's key", "no key that docs/release-signers gives to")
	l.Key("key")

	// what lies at origin
	l.Git("push", "-q", "origin", "HEAD~1:refs/tags/v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "another's tag", ps, "origin has a tag v0.1.0 that is not as it should be: v0.1.0 is no signed tag")
	l.Git("push", "-q", "origin", ":refs/tags/v0.1.0", "HEAD~1:refs/tags/v1.0.0")
	_, ps = tag(l, "v0.1.0")
	wants(t, "a release the changelog does not know", ps, "and origin has v1.0.0")
	l.Git("push", "-q", "origin", ":refs/tags/v1.0.0")
	l.Git("tag", "v0.1.0", "HEAD~1")
	_, ps = tag(l, "v0.1.0")
	wants(t, "a tag here", ps, "there is a tag v0.1.0 here that is not the one roads would make: v0.1.0 is no signed tag")
	l.Git("tag", "-d", "v0.1.0")
	l.Git("tag", "-s", "-m", "x", "v0.1.0", "HEAD~1")
	_, ps = tag(l, "v0.1.0")
	wants(t, "a signed tag here", ps, "it is of another commit")
	l.Git("tag", "-d", "v0.1.0")
	l.Key("other")
	l.Git("tag", "-s", "-m", "x", "v0.1.0")
	l.Key("key")
	_, ps = tag(l, "v0.1.0")
	wants(t, "a stranger's tag here", ps, "would make: no key that docs/release-signers gives to")
	l.Git("tag", "-d", "v0.1.0")

	l.Git("commit", "-q", "--allow-empty", "-m", "chore: x")
	no("ahead", "and origin's is")
}

// TestHalfway: a push that fails is gone on with, and a page that fails is made by its own command.
func TestHalfway(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	hook := filepath.Join(l.Origin, "hooks", "pre-receive")
	l.Put(hook, "#!/bin/sh\nexit 1\n")
	must(t, os.Chmod(hook, 0o755))
	done, ps := tag(l, "v0.1.0")
	wants(t, "no push", ps, "v0.1.0 is signed here, and not pushed")
	own := l.Git("rev-parse", "refs/tags/v0.1.0")
	if done.Done != 1 {
		t.Errorf("%+v", done)
	}
	l.Put(hook, hides)
	_, ps = tag(l, "v0.1.0")
	wants(t, "an address that is hidden", ps, "=> the newest commit has an address that its account on GitHub hides")
	must(t, os.Remove(hook))
	l.GitHubSays("broken", "HTTP 500")
	done, ps = tag(l, "v0.1.0")
	wants(t, "no page", ps, "HTTP 500")
	if done.Done != 2 || !strings.HasPrefix(done.Steps[0], "go on with the tag") || l.Git("rev-parse", "refs/tags/v0.1.0") != own {
		t.Errorf("%+v", done)
	}
	_, ps = tag(l, "v0.1.0")
	wants(t, "once more", ps, "v0.1.0 is out already, and is this commit => go on with roads release page v0.1.0")
	must(t, os.Remove(filepath.Join(l.GitHub, "broken")))

	// the page is of the version as it was tagged, whatever the checkout has by now
	l.Put("CHANGELOG.md", "# Changelog\n")
	l.Commit("chore: other words")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "no word", ps, Approved+" does not say v0.1.0")
	t.Setenv(Approved, "v0.1.0")
	l.GitHubSays("page.fails", "HTTP 502")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "no answer", ps, "HTTP 502")
	must(t, os.Remove(filepath.Join(l.GitHub, "page.fails")))
	for range 2 {
		done, ps = at(l).Page(version(t, "v0.1.0"))
		wants(t, "page", ps)
		if done.Done != 1 || done.Page != "https://github.com/example/lib/releases/tag/v0.1.0" || l.Asked("notes") != "The first words.\n" {
			t.Errorf("%+v", done)
		}
	}
	if n := strings.Count(l.Asked("asked"), "release create v0.1.0 --repo example/lib --verify-tag"); n != 2 { // one failed
		t.Errorf("made %d times", n)
	}
	l.Settings(`{"name": "x", "command": ["x"]}`, `, "page": false`)
	l.Commit("chore: no page")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "no page is wanted", ps, "says that a release has no page")
	t.Setenv(Approved, "v0.2.0")
	_, ps = at(l).Page(version(t, "v0.2.0"))
	wants(t, "not out", ps, "a release has no page", "refs/tags/v0.2.0")
}

// TestDropped: the line drops once origin has taken the tag. That is no failure, and nothing is asked twice.
func TestDropped(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "x", "command": ["true"]}`, `, "page": false`)
	l.Commit("chore: no page")
	l.Git("push", "-q", "origin", "trunk")
	passed(l, "v0.1.0")
	wrap(l, "git", `case "$*" in *' push '*) "$real" "$@"; exit 1;; esac`)
	done, ps := tag(l, "v0.1.0")
	wants(t, "dropped", ps)
	if done.Done != 2 || len(done.Steps) != 2 || done.Page != "" || strings.Contains(l.Asked("asked"), "release") {
		t.Errorf("%+v", done)
	}
	// and there is a way on from each refusal: none leads to a page that is refused
	const hand = "git -c gpg.ssh.allowedSignersFile=docs/release-signers verify-tag v0.1.0"
	_, ps = tag(l, "v0.1.0")
	wants(t, "again", ps, "v0.1.0 is out already, and is this commit => nothing is left to do: roads.json has \"page\": false, and the tag is the whole release. Who may read the repository checks it so: "+hand)
	l.Git("-c", "gpg.ssh.allowedSignersFile=docs/release-signers", "verify-tag", "v0.1.0")
	t.Setenv(Approved, "v0.1.0")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "a page", ps, "a release has no page => nothing is left to do once the tag is out")
	w := l.World("v0.1.0")
	l.GitHubSays("visibility", "PRIVATE\n")
	r := at(l)
	r.Public = Public{w.Proxy, w.Log, w.Hub}
	_, ps = r.Verify(version(t, "v0.1.0"))
	if !strings.Contains(words(ps), "Its tag is checked by hand: "+hand) {
		t.Error(words(ps))
	}
	t.Setenv("GOPRIVATE", "github.com/example")
	_, ps = r.Verify(version(t, "v0.1.0"))
	if !strings.Contains(words(ps), "If it stays private, its tag is checked by hand: "+hand) {
		t.Error(words(ps))
	}
}

// TestTagBehind: a clone that is behind is told so, and nothing is said of a tag that it cannot judge.
func TestTagBehind(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	l.Git("tag", "-d", "v0.1.0")
	l.Git("reset", "-q", "--hard", "HEAD~1")
	_, ps = tag(l, "v0.1.0")
	if s := words(ps); strings.Contains(s, "of another commit") || !strings.Contains(s, "origin has a tag v0.1.0, of the commit "+l.Git("rev-parse", "origin/trunk")[:12]+", and this checkout is not where origin's trunk is") {
		t.Error(s)
	}
}

// TestSigned: a tag is good by its name, its object and its signature.
func TestSigned(t *testing.T) {
	l := lab.New(t)
	allowed, err := os.ReadFile("docs/release-signers")
	must(t, err)
	see := func(name, words string) {
		t.Helper()
		_, err := at(l).signed("refs/tags/"+name, name, string(allowed))
		if words == "" && err != nil || words != "" && (err == nil || !strings.Contains(err.Error(), words)) {
			t.Errorf("%s: %v, not %q", name, err, words)
		}
	}
	l.Git("tag", "-s", "-m", "x", "v0.1.0")
	see("v0.1.0", "")
	l.Git("update-ref", "refs/tags/v0.2.0", "refs/tags/v0.1.0")
	see("v0.2.0", "not of the name v0.2.0")
	l.Git("tag", "v0.3.0")
	see("v0.3.0", "is no signed tag")
	l.Git("tag", "-a", "-m", "x", "v0.4.0")
	see("v0.4.0", "has no SSH signature")
	l.Git("tag", "-s", "-m", "x", "v0.5.0", "HEAD^{tree}")
	see("v0.5.0", "not of a commit")
	l.Put("x", strings.Replace(strings.Replace(l.Git("cat-file", "tag", "v0.1.0"), "tag v0.1.0", "tag v0.7.0", 1), "\n\n", "\nmore than there is to know\n\n", 1)+"\n")
	l.Git("update-ref", "refs/tags/v0.7.0", l.Git("hash-object", "--literally", "-t", "tag", "-w", "x"))
	see("v0.7.0", "not of the name")
	l.Key("other")
	l.Git("tag", "-s", "-m", "x", "v0.6.0")
	see("v0.6.0", "no key that docs/release-signers gives to lib@example.com today signed v0.6.0")
	// signed well, and then again by another kind of key: git looks at the last one
	l.Put("x", l.Git("cat-file", "tag", "v0.1.0")+"\n-----BEGIN PGP SIGNATURE-----\n\nx\n-----END PGP SIGNATURE-----\n")
	l.Git("update-ref", "refs/tags/v0.1.0", l.Git("hash-object", "-t", "tag", "-w", "x"))
	see("v0.1.0", "has no SSH signature")
}

func TestVerifyRefuses(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	w := l.World("v0.1.0")
	var told strings.Builder
	see := func(name string, words ...string) {
		t.Helper()
		w.Asked()
		r := at(l)
		told.Reset()
		r.Say = &told
		r.Public = Public{w.Proxy, w.Log, w.Hub}
		got, ps := r.Verify(version(t, "v0.1.0"))
		wants(t, name, ps, words...)
		if len(words) > 0 && got.Printed != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	unasked := func() {
		t.Helper()
		if all := w.Asked(); len(all) > 0 {
			t.Errorf("the proxy was asked: %q", all)
		}
	}
	see("as it is")
	if want := "== this asks origin, " + w.Hub + " and, by gh, github.com; and once the module is seen to be public " + w.Proxy; !strings.HasPrefix(told.String(), want) {
		t.Errorf("whom it asks is not told first:\n%s", &told)
	}
	if all := w.Asked(); !slices.Contains(all, "lookup/github.com/example/lib@v0.1.0") {
		t.Errorf("the log was not asked: %q", all)
	}

	// what is private is not told to anybody
	for _, v := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"} {
		t.Setenv(v, "example.org/*,github.com/example/*")
		see(v, "GOPRIVATE says that github.com/example/lib is private")
		unasked()
		t.Setenv(v, "")
	}
	l.GitHubSays("visibility", "PRIVATE\n")
	see("private", "example/lib is PRIVATE on GitHub")
	unasked()
	must(t, os.Remove(filepath.Join(l.GitHub, "visibility")))
	see("unknown", "release not found")
	unasked()
	l.GitHubSays("visibility", "\n")
	see("silent", "example/lib is not known on GitHub")
	unasked()
	l.GitHubSays("visibility", "PUBLIC\nPRIVATE\n")
	see("two answers", "example/lib is PUBLIC\nPRIVATE on GitHub")
	unasked()
	l.GitHubSays("visibility", "PUBLIC\n")

	// a way out that somebody has shut, or one of their own; the module is public by everybody's word
	shut := [][2]string{{"GOSUMDB", "off"}, {"GOSUMDB", "sum.example https://bob:SECRET@log.example"}}
	for _, v := range []string{"off", "http://bob:SECRET@proxy.example", "off," + w.Proxy, "off|" + w.Proxy, "direct," + w.Proxy} { // Go reads no further
		shut = append(shut, [2]string{"GOPROXY", v})
	}
	for _, kv := range shut {
		k, v := kv[0], kv[1]
		was, before := os.Getenv(k), l.Asked("asked")
		os.Setenv(k, v)
		see(k+"="+v, k+" is \"")
		var said strings.Builder
		r := at(l)
		r.Say, r.Public = &said, Public{w.Proxy, w.Log, w.Hub}
		if _, ps := r.Verify(version(t, "v0.1.0")); said.Len() > 0 || strings.Contains(words(ps), "SECRET") {
			t.Errorf("%s: %s%s", k, &said, words(ps))
		}
		unasked()
		if l.Asked("asked") != before {
			t.Errorf("%s: gh was asked", k)
		}
		os.Setenv(k, was)
	}
	// gh says that it is public, and a stranger does not see it
	hub, top := w.Hub, filepath.Join(filepath.Dir(l.Dir), "at", "strangers")
	w.Hub = "file://" + top + "/"
	see("a gh that lies", "without a login v0.1.0 is not seen at "+w.Hub+"example/lib.git")
	unasked()
	l.Git("clone", "-q", "--bare", l.Origin, top+"/example/lib.git")
	see("as strangers see it")
	w.Asked()
	l.Git("-C", top+"/example/lib.git", "tag", "-d", "v0.1.0")
	see("without the tag", "it has none there")
	unasked()
	l.Git("-C", top+"/example/lib.git", "tag", "v0.1.0", "trunk")
	see("another tag of that name", "it has "+l.Git("rev-parse", "trunk")+"\trefs/tags/v0.1.0 there, and our tag is "+l.Git("rev-parse", "v0.1.0"))
	unasked()
	w.Hub = hub

	// a proxy or a log that has something else
	other := strings.Repeat("0123", 10)
	w.Lie(func(name string, b []byte) []byte {
		if strings.HasSuffix(name, ".info") {
			return bytes.ReplaceAll(b, []byte(l.Git("rev-parse", "v0.1.0^{commit}")), []byte(other))
		}
		return b
	})
	see("another commit", "the proxy has v0.1.0 from the commit "+other)
	w.Lie(func(name string, b []byte) []byte {
		if strings.HasSuffix(name, ".info") {
			return []byte(`{"Version":"v0.1.0","Time":"2026-01-01T00:00:00Z"}`)
		}
		return b
	})
	see("no commit", "from the commit it does not say")
	w.Lie(func(name string, b []byte) []byte {
		if name == "log" {
			return bytes.Replace(b, []byte("h1:"), []byte("h1:A"), 1)
		}
		return b
	})
	see("another hash in the log", "SECURITY ERROR")
	w.Lie(func(name string, b []byte) []byte {
		if strings.HasSuffix(name, ".info") {
			return nil
		}
		return b
	})
	see("not there", "404 Not Found")
	w.Lie(nil)

	r := at(l)
	r.Public = Public{w.Proxy, w.Log, w.Hub}
	r.Conf.Program.Prints = "bye"
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "prints", ps, `does not print "bye"`)
	r.Conf.Program.Package = "nowhere"
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "does not build", ps, "nowhere")
	r.Conf.Program = nil
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "no program", ps, "no program is named")

	// the tag here, origin's, and whose they are
	l.Put("lib.go", "package lib\n\n// Hello says it.\nfunc Hello() string { return \"hello\" }\n")
	l.Commit("chore: other code")
	l.Git("push", "-q", "origin", "trunk")
	l.Git("tag", "-f", "-s", "-m", "x", "v0.1.0", "HEAD")
	see("moved here", "would clobber existing tag")
	unasked()
	l.Git("push", "-qf", "origin", "v0.1.0")
	// it is signed and on trunk: only the proxy and the log, which keep what they saw, can tell
	see("moved at both", "the proxy has v0.1.0 from the commit", "Go's checksum log has h1:")
	l.Git("switch", "-q", "--detach")
	l.Git("commit", "-q", "--allow-empty", "-m", "chore: aside")
	l.Git("tag", "-f", "-s", "-m", "x", "v0.1.0")
	l.Git("push", "-qf", "origin", "v0.1.0")
	see("off trunk", "which is not on origin's trunk")
	unasked()
	l.Git("switch", "-q", "trunk")
	l.Git("tag", "-f", "-s", "-m", "x", "v0.1.0", "HEAD")
	l.Git("push", "-qf", "origin", "v0.1.0", "trunk")
	l.Git("-C", l.Origin, "update-ref", "refs/heads/trunk", "refs/heads/trunk~1")
	see("trunk went back", "which is not on origin's trunk")
	l.Git("push", "-q", "origin", "trunk")
	l.Key("other")
	l.Git("tag", "-f", "-s", "-m", "x", "v0.1.0")
	l.Git("push", "-qf", "origin", "v0.1.0")
	see("a stranger's", "no key that docs/release-signers gives to")
	unasked()
	see("a stranger's", "find out who made it")
	// that this clone names the stranger is nothing: origin's trunk does not
	pub, err := os.ReadFile(filepath.Join(filepath.Dir(l.Dir), "other.pub"))
	must(t, err)
	l.Put("docs/release-signers", lab.Mail+" "+string(pub))
	l.Commit("chore: who may")
	see("a stranger's, named here", "no key that docs/release-signers gives to")
	unasked()
}

// TestCompare: a hash that is not our own tree's, though the proxy and the log agree on it.
func TestCompare(t *testing.T) {
	good := download{Version: "v0.1.0", Sum: "h1:a"}
	good.Origin.Hash = "c"
	see := func(name string, own, theirs download, words ...string) {
		t.Helper()
		var ps Problems
		Repo{}.compare(&ps, "v0.1.0", "c", own, theirs)
		wants(t, name, ps, words...)
	}
	see("good", good, good)
	bad := good
	bad.Sum = "h1:b"
	see("another hash", good, bad, "Go's checksum log has h1:b for v0.1.0, and our own tree is h1:a")
	see("no hash", download{}, download{Version: "v0.1.0", Origin: good.Origin}, "our own tree is ")
	bad = good
	bad.Version = "v0.1.1"
	see("another version", good, bad, "answers with v0.1.1")
}

// TestPrivateNeeds: a public module that needs a private one is not verified: the proxy would be asked for that name.
func TestPrivateNeeds(t *testing.T) {
	l := lab.New(t)
	l.Put("go.mod", "module github.com/example/lib\n\ngo 1.27\n\nrequire example.org/secret/x v0.1.0\n\nrequire example.org/z v0.1.0\n")
	l.Commit("chore: a need")
	l.Git("tag", "v0.1.0")
	t.Setenv("GOPRIVATE", "example.org/secret")
	var ps Problems
	at(l).public(&ps, "v0.1.0")
	wants(t, "a private need", ps, "example.org/secret/x is private")
}

func TestMatches(t *testing.T) {
	for _, v := range []struct {
		patterns, module string
		want             bool
	}{
		{"github.com/develroads/*", "github.com/develroads/roads", true},
		{"github.com/develroads/*", "github.com/develroads/roads/v2", true},
		{"github.com/develroads", "github.com/develroads/roads", true},
		{"a.b/c,github.com/develroads/", "github.com/develroads/roads", true},
		{"github.com/develroads/road", "github.com/develroads/roads", false},
		{"github.com/develroads/roads/x", "github.com/develroads/roads", false},
		{"*.example.com", "git.example.com/x", true},
		{"", "a.b/c", false},
		{",", "a.b/c", false},
	} {
		if got := matches(v.patterns, v.module); got != v.want {
			t.Errorf("%q, %s: %v", v.patterns, v.module, got)
		}
	}
}

func TestStatus(t *testing.T) {
	l := lab.New(t)
	see := func(state, v, section string) {
		t.Helper()
		s, ps := at(l).Status()
		wants(t, "status", ps)
		if s.State != state || s.Version != v || !strings.Contains(s.Section, section) || len(s.Gates) != 1 || s.Code == "" {
			t.Errorf("%+v, not %s %s %q", s, state, v, section)
		}
	}
	see("changes", "v0.1.0", "The first words.")
	passed(l, "v0.1.0")
	see("prepared", "v0.1.0", "The first words.")
	l.Put(".changes/fixed-y.md", "---\nkind: fixed\n---\n\ny\n")
	see("changes", "v0.1.1", "- y")
	must(t, os.Remove(".changes/fixed-y.md"))
	l.Git("tag", "v0.1.0")
	see("nothing", "", "")
	l.Put(".changes/none-x.md", "---\nkind: none\n---\n\nx\n")
	see("nothing", "", "")
	l.Put(".changes/fixed-x.md", "---\nkind: fixed\n---\n\nx\n")
	see("changes", "v0.1.1", "- x")
	l.Put(".changes/bad.md", "x")
	_, ps := at(l).Status()
	wants(t, "a bad changeset", ps, ".changes/bad.md")
	must(t, os.Remove("CHANGELOG.md"))
	_, ps = at(l).Status()
	wants(t, "no changelog", ps, "CHANGELOG.md")
}

// TestAPI: what came, went or changed is named, or there is no release.
func TestAPI(t *testing.T) {
	l := lab.New(t)
	l.RealTools()
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	step := func(code, kind, words string) {
		t.Helper()
		l.Put("lib.go", "package lib\n\n"+code+"\n")
		l.Put(".changes/x.md", "---\n"+kind+"\n---\n\n"+words+"\n")
		l.Commit("feat(ui): x")
		l.Git("push", "-q", "origin", "trunk")
	}
	see := func(name string, words ...string) {
		t.Helper()
		var told strings.Builder
		r := at(l)
		r.Say = &told
		_, ps := r.Prepare("", true)
		wants(t, name, ps, words...)
		if want := "== this asks origin, " + r.origin(new(Problems)) + "\n== apidiff: v0.1.0 from origin, "; !strings.HasPrefix(told.String(), want) {
			t.Errorf("%s: whom it asks:\n%s", name, &told)
		}
	}
	const hello = "func Hello() string { return \"hello\" }\n"
	step(hello+"func Bye() {}", "kind: fixed", "x")
	see("untold, in a patch", "the changelog does not name Bye: Bye: added", "v0.1.1 is a patch, and may not add anything: Bye: added")
	step(hello+"func Bye() {}", "kind: added", "Something for a goodbye: Byes.")
	see("untold", "the changelog does not name Bye")
	step(hello+"func Bye() {}", "kind: added", "`Bye` says it.")
	see("told")
	step("func Hello(...int) string { return \"hello\" }", "kind: changed", "`Hello` takes a number.")
	see("a break not called one", "no Breaking entry names Hello", "v0.1.1 may not break anything")
	step("func Hello(...int) string { return \"hello\" }", "kind: changed\nbreaking: true", "`Hello` takes a number.")
	see("a break")

	// a tag here that is not origin's compares with something else
	l.Git("tag", "-f", "-s", "-m", "x", "v0.1.0", "HEAD")
	see("a moved tag", "would clobber existing tag")
}

func TestJudge(t *testing.T) {
	const section = "Words of Intro.\n\n### Added\n\n- `New` and\n  `ui.Tree`.\n\n### Changed\n\n- **Breaking:** `F` takes two,\n  and T.M none.\n- `Small` is small.\n"
	see := func(name, diff, v, prev string, words ...string) {
		t.Helper()
		var ps Problems
		judge(&ps, diff, version(t, v), version(t, prev), section)
		wants(t, name, ps, words...)
	}
	const bad, good = "Incompatible changes:\n", "Compatible changes:\n"
	see("nothing", "", "v0.1.1", "v0.1.0")
	see("told", bad+"- F: changed from func() to func(int)\n- T.M: removed\n"+good+"- (*T).New: added\n- ./ui.Tree: added\n- package github.com/a/b/Intro: added\n", "v0.2.0", "v0.1.0")
	see("told elsewhere", bad+"- Small: removed\n- New: removed\n", "v0.2.0", "v0.1.0", "no Breaking entry names Small", "no Breaking entry names New")
	see("untold", good+"- Ne: added\n- Newer: added\n", "v0.2.0", "v0.1.0", "does not name Ne:", "does not name Newer:")
	see("a word's end", good+"- ew: added\n", "v0.2.0", "v0.1.0", "does not name ew:")
	see("an addition in a patch", good+"- New: added\n", "v0.1.1", "v0.1.0", "v0.1.1 is a patch")
	see("a break in a patch", bad+"- F: removed\n", "v0.1.1", "v0.1.0", "v0.1.1 may not break anything")
	see("a break after v1", bad+"- F: removed\n", "v1.1.0", "v1.0.0", "v1.1.0 may not break anything")
	see("a break in v1.0.0", bad+"- F: removed\n", "v1.0.0", "v0.1.0")
	see("not understood", good+"- ???: added\n", "v0.2.0", "v0.1.0", "does not understand")
}

// TestNotFollowing: the release below this one has to be origin's newest, by the changelog's word and by origin's.
func TestNotFollowing(t *testing.T) {
	one, two := version(t, "v0.1.0"), version(t, "v0.2.0")
	for _, v := range []struct {
		name  string
		last  string
		prev  bool
		words []string
	}{
		{"the first", "", false, nil},
		{"the next", "v0.1.0", true, nil},
		{"it is out", "v0.2.0", true, nil},
		{"origin has none", "", true, []string{"has v0.1.0 below v0.2.0, and origin's newest release is none"}},
		{"origin has a newer", "v0.1.5", true, []string{"origin's newest release is v0.1.5"}},
		{"the changelog has none", "v0.1.0", false, []string{"no release below v0.2.0, and origin has v0.1.0"}},
	} {
		var o remote
		if v.last != "" {
			last := version(t, v.last)
			o.last = &last
		}
		var ps Problems
		if v.prev {
			follows(&ps, o, two, &one)
		} else {
			follows(&ps, o, two, nil)
		}
		wants(t, v.name, ps, v.words...)
	}
}

// TestShutPage: no page is made, and GitHub is not asked, where this machine says that the module is private or that nothing is to go out.
func TestShutPage(t *testing.T) {
	l := lab.New(t)
	ask := func(name, want string) {
		t.Helper()
		var told strings.Builder
		r := at(l)
		r.Say = &told
		_, ps := r.Page(version(t, "v0.1.0"))
		if wants(t, name, ps, want); told.Len() > 0 {
			t.Errorf("%s: %s", name, &told)
		}
		t.Setenv(Approved, "v0.1.0")
		if _, ps = at(l).Tag(version(t, "v0.1.0")); !strings.Contains(words(ps), want) {
			t.Errorf("%s: %s", name, words(ps))
		}
		if s := l.Asked("asked"); s != "" {
			t.Errorf("%s: gh was asked: %s", name, s)
		}
	}
	t.Setenv("GOPRIVATE", "github.com/example")
	ask("private", "GOPRIVATE says that github.com/example/lib is private")
	t.Setenv(Approved, "v0.1.0")
	if _, ps := at(l).Tag(version(t, "v0.1.0")); len(ps) != 1 || !strings.Contains(ps[0].Fix, `If it stays private: "page": false in roads.json`) {
		t.Error(ps)
	}
	l.Settings(`{"name": "good", "command": ["git", "status"]}`, `, "page": false`) // then GitHub is asked for nothing that a private module could not have
	l.Commit("chore: no page")
	if _, ps := at(l).Tag(version(t, "v0.1.0")); strings.Contains(words(ps), "GOPRIVATE") || !strings.Contains(words(ps), "changesets are left") {
		t.Error(words(ps))
	}
	must(t, os.Remove(filepath.Join(l.GitHub, "asked")))
	t.Setenv("GOPRIVATE", "")
	r := at(l)
	r.Public.Hub = "" // the real one, over https, and the lab lets no git out by that
	if _, err := r.gh("", "repo", "view"); err == nil || !strings.Contains(err.Error(), "does not let https://github.com/ be asked") || l.Asked("asked") != "" {
		t.Error(err)
	}
}

// TestWays: what this shell says of the ways out is said to Go, to its tools and to a stranger's too.
func TestWays(t *testing.T) {
	l := lab.New(t)
	t.Setenv("GOVULNDB", "file:///nowhere")
	env, err := at(l).env()
	must(t, err)
	for name, env := range map[string][]string{"env": env, "a stranger's": Go.env("x")} {
		all := []string{"GOVULNDB", "GIT_ALLOW_PROTOCOL"}
		for _, way := range []string{"HTTP", "HTTPS", "ALL", "NO"} {
			all = append(all, way+"_PROXY", strings.ToLower(way+"_PROXY"))
		}
		for _, k := range all {
			if !slices.Contains(env, k+"="+os.Getenv(k)) || os.Getenv(k) == "" {
				t.Errorf("%s has not %s", name, k)
			}
		}
	}
}

// TestNoLogin: verify's own look at the tag is a stranger's. Nothing that this shell, this home or the directory above the temporary one has can show it
// a repository that others do not see, and nobody is asked for a password.
func TestNoLogin(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	v := version(t, "v0.1.0")
	r := at(l)
	look := func(name string, words ...string) {
		t.Helper()
		var ps Problems
		p := r.out(&ps, v)
		wants(t, name, ps)
		r.seen(&ps, p)
		wants(t, name, ps, words...)
	}
	look("as strangers see it")
	real := r.Public.Hub
	r.Public.Hub = "file://" + filepath.ToSlash(t.TempDir()) + "/"
	const no = "without a login v0.1.0 is not seen at file://"
	look("nobody sees it", no)
	key := "url." + real + ".insteadOf"

	l.Git("config", "--global", key, r.Public.Hub)
	look("by this home's settings", no)
	l.Git("config", "--global", "--unset", key)

	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", key)
	t.Setenv("GIT_CONFIG_VALUE_0", r.Public.Hub)
	look("by this shell's", no)
	os.Unsetenv("GIT_CONFIG_COUNT")

	above := t.TempDir()
	l.Git("init", "-q", above)
	l.Git("-C", above, "config", key, r.Public.Hub)
	temp := os.Getenv("TMPDIR")
	t.Setenv("TMPDIR", above)
	look("by a repository's that is above", no)
	t.Setenv("TMPDIR", temp)

	r.Public.Hub = real
	has := filepath.Join(t.TempDir(), "env")
	wrap(l, "git", `case "$1" in ls-remote) case "$2" in file:*) env >'`+has+`' ;; esac ;; esac`)
	for _, k := range []string{"GIT_ASKPASS", "SSH_ASKPASS", "GH_TOKEN", "GITHUB_TOKEN"} {
		t.Setenv(k, "mine")
	}
	look("with all of them set")
	b, err := os.ReadFile(has)
	must(t, err)
	env := strings.Split(string(b), "\n")
	for _, kv := range []string{"GIT_ASKPASS=true", "SSH_ASKPASS=true", "GIT_TERMINAL_PROMPT=0"} {
		if !slices.Contains(env, kv) {
			t.Errorf("%s is not set", kv)
		}
	}
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); v == "mine" || (k == "HOME" || k == "USERPROFILE") && v == os.Getenv(k) {
			t.Errorf("it has this shell's %s", k)
		}
	}
}

// TestVerifyShut: where git may ask nobody, nobody is asked by any other way.
func TestVerifyShut(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	w := l.World("v0.1.0")
	out.Closed(t)
	var said strings.Builder
	r := at(l)
	r.Say, r.Public = &said, Public{w.Proxy, w.Log, w.Hub}
	w.Asked()
	before := l.Asked("asked")
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "shut", ps, `GIT_ALLOW_PROTOCOL is "none" here, and does not let `)
	if all := w.Asked(); len(all) > 0 || said.Len() > 0 || l.Asked("asked") != before {
		t.Errorf("%q\n%s", all, &said)
	}
}

// TestTagLater: a version that is out is out, wherever trunk has gone on to. Only a tag that is wrong, and is not at origin, is one to take away.
func TestTagLater(t *testing.T) {
	const gone, name = "tag -d", "refs/tags/v0.1.0"
	l := lab.New(t)
	see := func(what string, words ...string) {
		t.Helper()
		before := l.Git("for-each-ref")
		_, ps := tag(l, "v0.1.0")
		if wants(t, what, ps, words...); l.Git("for-each-ref") != before {
			t.Errorf("%s: a ref was made", what)
		}
	}
	early := l.Git("rev-parse", "HEAD") // its changelog has no such version yet
	passed(l, "v0.1.0")
	release := l.Git("rev-parse", "HEAD")
	l.Git("tag", "-s", "--cleanup=verbatim", "-m", "lib v0.1.0\n\nThe first words.\n", "v0.1.0")
	good := l.Git("rev-parse", name)
	l.Put("x.md", "x\n")
	l.Put(".changes/more.md", "---\nkind: fixed\n---\n\nMore.\n")
	l.Commit("fix: more")
	l.Git("push", "-q", "origin", "trunk")

	_, ps := tag(l, "v0.1.0")
	if s := words(ps); strings.Contains(s, gone) || !strings.Contains(s, "it is right, of the commit "+release[:12]+": trunk has gone on since, and origin has no such tag. A maintainer pushes that very one: git push origin "+name) {
		t.Errorf("right, and not pushed:\n%s", s)
	}
	must(t, os.Rename(l.Origin, l.Origin+".away"))
	_, ps = tag(l, "v0.1.0")
	if s := words(ps); strings.Contains(s, gone) || !strings.Contains(s, "leave it until it is known") {
		t.Errorf("origin is away:\n%s", s)
	}
	must(t, os.Rename(l.Origin+".away", l.Origin))
	l.Git("push", "-q", "origin", name)
	out := "v0.1.0 is out already, and is the commit " + release[:12] + ", which trunk has gone on from => go on with roads release page v0.1.0"
	see("out", out)
	d, ps := at(l).Tag(version(t, "v0.1.0"))
	if wants(t, "no word is asked for", ps, out); len(d.Steps) != 0 {
		t.Errorf("%+v", d)
	}
	l.Git("tag", "-d", "v0.1.0")
	l.Git("prune", "--expire=now")
	see("out, and not here", out)

	// what origin has, and is wrong
	for _, v := range []struct{ what, key, message, at, word string }{
		{"other words", "key", "lib v0.1.0\n\nOther words.\n", release, "it says something else than the changelog of its commit"},
		{"before the release", "key", "lib v0.1.0\n\nThe first words.\n", early, "at its commit changesets are left"},
		{"a stranger's", "other", "lib v0.1.0\n\nThe first words.\n", release, "no key that docs/release-signers gives to"},
		{"not of trunk", "key", "lib v0.1.0\n\nThe first words.\n", l.Git("commit-tree", "-m", "x", release+"^{tree}"), "is not on trunk"},
	} {
		l.Key(v.key)
		l.Git("tag", "-s", "--cleanup=verbatim", "-m", v.message, "v0.1.0", v.at)
		l.Key("key")
		l.Git("push", "-qf", "origin", name)
		_, ps := tag(l, "v0.1.0")
		if s := words(ps); strings.Contains(s, gone) || !strings.Contains(s, "changesets are left in .changes") || !strings.Contains(s, "origin has a tag v0.1.0 that is not as it should be: ") || !strings.Contains(s, v.word) {
			t.Errorf("%s:\n%s", v.what, s)
		}
		l.Git("tag", "-d", "v0.1.0")
	}
	l.Git("update-ref", name, good) // the right one is here, and origin's is another
	_, ps = tag(l, "v0.1.0")
	if s := words(ps); strings.Contains(s, gone) {
		t.Error(s)
	}
}
