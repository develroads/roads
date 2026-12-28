package release

import (
	"embed"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/release/lab"
)

// What a review did to get something out that nobody had checked, or to have it said that something was proven which was not.

// nothingOut wants no tag at origin and no page.
func nothingOut(l *lab.Lab) {
	l.Helper()
	if s := l.Git("ls-remote", l.Origin, "refs/tags/*"); s != "" || strings.Contains(l.Asked("asked"), "release create") {
		l.Errorf("it is out: %q\n%s", s, l.Asked("asked"))
	}
}

func words(ps Problems) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.What + " => " + p.Fix + "\n")
	}
	return b.String()
}

// refused wants a problem with those words, among others.
func refused(t *testing.T, name string, ps Problems, all ...string) {
	t.Helper()
	for _, w := range all {
		if !strings.Contains(words(ps), w) {
			t.Errorf("%s: %q is not told:\n%s", name, w, words(ps))
		}
	}
}

// TestHandTag: a tag that is here already is taken only if it is the one that would be made: its words, its people, its commit, its key.
func TestHandTag(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	const good = "lib v0.1.0\n\nThe first words.\n"
	for _, v := range []struct{ name, mail, who, message, at, key string }{
		{"words", lab.Mail, "lib", "secret host db.internal", "HEAD", "key"},
		{"more words", lab.Mail, "lib", good + "db.internal\n", "HEAD", "key"},
		{"address", "private@home.example", "lib", good, "HEAD", "key"},
		{"name", lab.Mail, "Secret Name", good, "HEAD", "key"},
		{"commit", lab.Mail, "lib", good, "HEAD~1", "key"},
		{"key", lab.Mail, "lib", good, "HEAD", "other"},
	} {
		l.Key(v.key)
		l.Git("-c", "user.email="+v.mail, "-c", "user.name="+v.who, "tag", "-s", "--cleanup=verbatim", "-m", v.message, "v0.1.0", v.at)
		l.Key("key")
		_, ps := tag(l, "v0.1.0")
		refused(t, v.name, ps, "there is a tag v0.1.0 here")
		nothingOut(l)
		l.Git("tag", "-d", "v0.1.0")
	}
	l.Git("tag", "-s", "--cleanup=verbatim", "-m", good, "v0.1.0")
	own := l.Git("rev-parse", "refs/tags/v0.1.0")
	done, ps := tag(l, "v0.1.0")
	wants(t, "the very same", ps)
	if done.Done != 3 || l.Git("rev-parse", "refs/tags/v0.1.0") != own {
		t.Errorf("%+v", done)
	}
}

// TestOnlyThat: whatever git is set to, one tag goes out.
func TestOnlyThat(t *testing.T) {
	l := lab.New(t)
	l.Git("tag", "-a", "-m", "never checked", "v9.9.9")
	l.Git("tag", "-a", "-m", "private", "customer-acme")
	passed(l, "v0.1.0")
	l.Git("config", "--global", "push.followTags", "true")
	l.Git("config", "--global", "push.pushOption", "ci.skip")
	l.Git("config", "--global", "push.gpgSign", "true")
	t.Setenv("GIT_COMMITTER_DATE", "2001-01-01T00:00:00Z")
	hook := filepath.Join(l.Dir, ".git", "hooks", "pre-push")
	l.Put(hook, "#!/bin/sh\nexec git push -q --no-verify '"+l.Origin+"' refs/tags/customer-acme\n")
	must(t, os.Chmod(hook, 0o755))
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	if s := l.Git("-C", l.Origin, "tag"); s != "v0.1.0" {
		t.Errorf("origin has %q", s)
	}
	if s := l.Git("for-each-ref", "--format=%(taggerdate:format:%Y)", "refs/tags/v0.1.0"); s == "2001" {
		t.Error("the tag has the date of this shell")
	}
}

// TestBeside: what came to origin beside the tag is told.
func TestBeside(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	hook := filepath.Join(l.Origin, "hooks", "post-receive")
	l.Put(hook, "#!/bin/sh\ngit update-ref refs/tags/extra refs/heads/trunk\n")
	must(t, os.Chmod(hook, 0o755))
	_, ps := tag(l, "v0.1.0")
	refused(t, "beside", ps, "extra")
}

// TestTheCommit: what is checked is the commit, whatever lies in the checkout and whatever git was told not to say of it.
func TestTheCommit(t *testing.T) {
	for _, how := range []string{"ignored", "showUntrackedFiles", "assume-unchanged", "replace", "settings", "changelog"} {
		t.Run(how, func(t *testing.T) {
			l := lab.New(t)
			// the commit's own program says what it should not
			const bad = "// Package lib says hello.\npackage lib\n\nvar word = \"nothing\"\n\n// Hello says it.\nfunc Hello() string { return word }\n"
			const mends = "package lib\n\nfunc init() { word = \"hello\" }\n"
			l.Put(".gitignore", "*_gen.go\n")
			if how == "settings" { // the code is good, and its gate says no
				l.Settings(`{"name": "never", "command": ["false"]}`, "")
			} else {
				l.Put("lib.go", bad)
			}
			l.Commit("feat: says nothing")
			l.Git("push", "-q", l.Origin, "trunk")
			p := prepare(l, "")
			l.Land(p.Branch, "chore(repo): release v0.1.0")
			switch how {
			case "ignored":
				l.Put("word_gen.go", mends)
			case "showUntrackedFiles":
				l.Git("config", "status.showUntrackedFiles", "no")
				l.Put("mends.go", mends)
			case "assume-unchanged":
				l.Git("update-index", "--assume-unchanged", "lib.go")
				l.Put("lib.go", strings.Replace(bad, "nothing", "hello", 1))
			case "replace":
				head := l.Git("rev-parse", "HEAD")
				l.Put("lib.go", strings.Replace(bad, "nothing", "hello", 1))
				l.Git("commit", "-qam", "chore: x")
				other := l.Git("rev-parse", "HEAD")
				l.Git("reset", "-q", "--soft", head)
				l.Git("replace", head, other)
			case "settings":
				l.Git("update-index", "--assume-unchanged", "roads.json")
				l.Settings(`{"name": "never", "command": ["true"]}`, "")
			case "changelog":
				l.Git("update-index", "--assume-unchanged", "CHANGELOG.md")
				b, err := os.ReadFile("CHANGELOG.md")
				must(t, err)
				l.Put("CHANGELOG.md", strings.Replace(string(b), "The first words.", "Other words.", 1))
			}
			_, ps := at(l).Check(version(t, "v0.1.0"))
			if len(ps) == 0 {
				t.Error("checked, and good")
			}
			done, ps := tag(l, "v0.1.0")
			if len(ps) == 0 || done.Done != 0 {
				t.Errorf("tagged: %+v", done)
			}
			nothingOut(l)
			if how == "changelog" {
				believe(l, "v0.1.0")
				tag(l, "v0.1.0")
				if s := l.Asked("notes") + l.Git("cat-file", "tag", "v0.1.0"); !strings.Contains(s, "The first") || strings.Contains(s, "Other") {
					t.Errorf("what is not committed is out: %q", s)
				}
			}
		})
	}
}

// TestSurroundings: neither a workspace above the checkout nor a variable of this shell decides what a gate says.
func TestSurroundings(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "test", "command": ["go", "test", "./..."]}, {"name": "env", "command": ["sh", "env.sh"]}`, "")
	l.Put("lib_test.go", "package lib\n\nimport (\n\t\"testing\"\n\n\t\"example.com/dep\"\n)\n\nfunc TestX(t *testing.T) { _ = dep.V }\n")
	l.Put("env.sh", "test -z \"$FUZZTIME$GOFLAGS$GIT_AUTHOR_NAME$(git config x.y)\" && test \"$GIT_CONFIG_NOSYSTEM\" = 1\n")
	// one of the repository's own as well: who uses the module has none
	l.Put("dep/go.mod", "module example.com/dep\n\ngo 1.27\n")
	l.Put("dep/dep.go", "package dep\n\nconst V = 1\n")
	l.Put("go.work", "go 1.27\n\nuse .\nuse ./dep\n")
	l.Commit("feat: x")
	l.Git("push", "-q", l.Origin, "trunk")
	top := filepath.Dir(l.Dir)
	l.Put(filepath.Join(top, "dep", "go.mod"), "module example.com/dep\n\ngo 1.27\n")
	l.Put(filepath.Join(top, "dep", "dep.go"), "package dep\n\nconst V = 2\n")
	l.Put(filepath.Join(top, "go.work"), "go 1.27\n\nuse ./lib\nuse ./dep\n")
	p := prepare(l, "")
	l.Land(p.Branch, "chore(repo): release v0.1.0")
	t.Setenv("FUZZTIME", "1s")
	t.Setenv("GOFLAGS", "-count=1")
	t.Setenv("GIT_AUTHOR_NAME", "x")
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	must(t, err)
	t.Setenv("GOCACHE", strings.TrimSpace(string(cache)))
	home := another(t) // git's settings are there, where nobody names another place
	l.Put(filepath.Join(home, ".gitconfig"), "[x]\n\ty = z\n")
	_, ps := at(l).Check(version(t, "v0.1.0"))
	wants(t, "a workspace, and what is set here", ps, "gate test: ")
}

// another makes a home for the rest of the test. go stays the one that runs this: where it is a version manager's, that one looks for it at home.
// And it counts nothing there: its counting goes on behind it, and would write while the directory is taken away.
func another(t *testing.T) (home string) {
	t.Helper()
	root, err := exec.Command("go", "env", "GOROOT").Output()
	must(t, err)
	t.Setenv("PATH", filepath.Join(strings.TrimSpace(string(root)), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	home = t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{"Library/Application Support", ".config"} {
		must(t, os.MkdirAll(filepath.Join(home, d, "go", "telemetry"), 0o755))
		must(t, os.WriteFile(filepath.Join(home, d, "go", "telemetry", "mode"), []byte("off"), 0o644))
	}
	return home
}

// TestToken: what stands before the @ of an address is shown to nobody.
func TestToken(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "x", "command": ["sh", "say.sh"]}`, "")
	l.Put("say.sh", "echo from https://bob:ghp_SECRET@github.com/x\nexit 1\n")
	l.Commit("chore: x")
	l.Git("push", "-q", l.Origin, "trunk")
	passed(l, "v0.1.0")
	var said strings.Builder
	r := at(l)
	r.Say = &said
	_, ps := r.Check(version(t, "v0.1.0"))
	if !strings.Contains(said.String(), "from https://") || strings.Contains(said.String()+words(ps), "SECRET") {
		t.Errorf("%s\n%s", said.String(), words(ps))
	}
	for _, url := range []string{"https://bob:ghp_SECRET@github.com/example/lib.git", "https://ghp_SECRET@example.org/x"} {
		l.Git("config", "remote.origin.url", url)
		_, ps = tag(l, "v0.1.0")
		if len(ps) == 0 || strings.Contains(words(ps), "SECRET") {
			t.Errorf("%s", words(ps))
		}
	}
}

// TestLedElsewhere: git's rules for addresses lead a push elsewhere than a fetch.
func TestLedElsewhere(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	url := l.Git("config", "remote.origin.url")
	other := filepath.Join(filepath.Dir(l.Dir), "archive.git")
	l.Git("init", "-q", "--bare", other)
	l.Git("push", "-q", other, "trunk")
	for _, rule := range []string{"pushInsteadOf", "insteadOf"} {
		l.Git("config", "--global", "url."+other+"."+rule, url)
		_, ps := tag(l, "v0.1.0")
		refused(t, rule, ps, "archive.git")
		if s := l.Git("-C", other, "tag"); s != "" {
			t.Errorf("the archive has %q", s)
		}
		nothingOut(l)
		l.Git("config", "--global", "--remove-section", "url."+other)
	}
}

// TestLedOn: a rule leads to GitHub's address, and another one from there to somewhere else.
func TestLedOn(t *testing.T) {
	l := lab.New(t)
	const there = "https://github.com/example/lib.git"
	l.Git("config", "--global", "url."+there+".insteadOf", l.Git("config", "remote.origin.url"))
	var ps Problems
	if at(l).origin(&ps); len(ps) > 0 {
		t.Error(words(ps))
	}
	l.Git("config", "--global", "url."+l.Origin+".insteadOf", there)
	at(l).origin(&ps)
	wants(t, "led on", ps, "lead what is for "+there+" elsewhere: url."+l.Origin)
}

// TestSettingsHere: a tag goes by the settings of its commit.
func TestSettingsHere(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	l.Git("update-index", "--assume-unchanged", "roads.json")
	l.Settings(`{"name": "x", "command": ["x"]}`, `, "page": false`)
	done, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	if len(done.Steps) != 3 || done.Done != 3 {
		t.Errorf("%+v", done)
	}
}

// TestSeen: nothing that a reader cannot see gets into a tag or a page, and no link that leads nowhere.
func TestSeen(t *testing.T) {
	l := lab.New(t)
	p := prepare(l, "")
	l.Land(p.Branch, "chore(repo): release v0.1.0")
	b, err := os.ReadFile("CHANGELOG.md")
	must(t, err)
	for _, v := range []struct{ put, says string }{
		{"\x1b[31mfirst", "U+001B"}, {"\u202efirst", "U+202E"}, {"\x07first", "U+0007"}, {"[x](docs/private.md)", "docs/private.md"},
	} {
		l.Put("CHANGELOG.md", strings.Replace(string(b), "first", v.put, 1))
		l.Commit("chore: hand")
		l.Git("push", "-q", l.Origin, "trunk")
		believe(l, "v0.1.0")
		_, ps := at(l).Check(version(t, "v0.1.0"))
		refused(t, "check", ps, v.says)
		_, ps = tag(l, "v0.1.0")
		refused(t, "tag", ps, v.says)
		nothingOut(l)
	}
	l.Put("CHANGELOG.md", string(b))
	l.Commit("chore: hand")
	l.Git("push", "-q", l.Origin, "trunk")
	believe(l, "v0.1.0")
	l.Git("config", "--global", "user.name", "lib\u202e")
	_, ps := tag(l, "v0.1.0")
	refused(t, "the tagger", ps, "U+202E")
	nothingOut(l)
}

// wrap puts a program before the real one on PATH: script sees its arguments, and "$real" is the real one.
func wrap(l *lab.Lab, name, script string) {
	l.Helper()
	real, err := exec.LookPath(name)
	must(l.T, err)
	bin := l.TempDir()
	l.Put(filepath.Join(bin, name), "#!/bin/sh\nreal='"+real+"'\n"+script+"\nexec \"$real\" \"$@\"\n")
	must(l.T, os.Chmod(filepath.Join(bin, name), 0o755))
	l.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestTrunkMoves: origin's trunk moves away while the key is asked for, and once more after the last question, when the push begins.
func TestTrunkMoves(t *testing.T) {
	for _, when := range []string{"sign", "push"} {
		t.Run(when, func(t *testing.T) {
			l := lab.New(t)
			passed(l, "v0.1.0")
			away := "git --git-dir='" + l.Origin + "' update-ref refs/heads/trunk refs/heads/trunk~1"
			if when == "sign" {
				wrap(l, "ssh-keygen", "case \"$*\" in *'-Y sign'*) "+away+";; esac")
			} else {
				wrap(l, "git", "case \"$*\" in *' push '*) \"$real\" "+strings.TrimPrefix(away, "git ")+";; esac")
			}
			_, ps := tag(l, "v0.1.0")
			if len(ps) == 0 {
				t.Error("tagged what is not on trunk")
			}
			nothingOut(l)
			if s := l.Git("ls-remote", l.Origin, "refs/heads/trunk"); !strings.HasPrefix(s, l.Git("rev-parse", "HEAD~1")) {
				t.Errorf("trunk was moved: %s", s)
			}
		})
	}
}

// TestShadowed: a branch and a tag that have the commit's id or the tag's for a name, or trunk's, are refused before anything is made; those that come when
// all was looked at change nothing of what leaves.
func TestShadowed(t *testing.T) {
	l := lab.New(t)
	head := l.Git("rev-parse", "HEAD")
	l.Git("tag", "trunk", "HEAD")
	if _, ps := at(l).Prepare("", false); len(ps) != 1 || !strings.Contains(ps[0].What, "refs/tags/trunk") {
		t.Errorf("prepare: %+v", ps)
	}
	l.Git("tag", "-d", "trunk")
	passed(l, "v0.1.0")
	good := l.Git("rev-parse", "HEAD")
	if head == good {
		t.Fatal("no other commit to be taken for it")
	}
	for _, name := range []string{"refs/tags/", "refs/heads/"} {
		l.Git("update-ref", name+good, head)
		_, ps := tag(l, "v0.1.0")
		refused(t, name, ps, name+good)
		_, ps = at(l).Check(version(t, "v0.1.0"))
		refused(t, name, ps, name+good)
		l.Git("update-ref", "-d", name+good)
	}
	nothingOut(l)
	shadow := func(at string) (Tagged, Problems) {
		wrap(l, "git", `case "$*" in *'`+at+`'*)
	for id in `+good+` $("$real" rev-parse -q --verify refs/tags/v0.1.0); do
		for at in tags heads; do "$real" update-ref refs/$at/$id `+head+`; done
	done;; esac`)
		return tag(l, "v0.1.0")
	}
	_, ps := shadow(" tag -s ")
	refused(t, "while it is signed", ps, good)
	nothingOut(l)
	if at := l.Git("rev-parse", "refs/tags/v0.1.0^{commit}"); at != good {
		t.Errorf("the tag is of %s, not of %s", at, good)
	}
	for _, name := range []string{"refs/tags/", "refs/heads/"} {
		l.Git("update-ref", "-d", name+good)
	}
	done, ps := shadow(" push ")
	if done.Done == 0 {
		t.Errorf("%+v, %+v", done, ps)
	}
	if l.Git("rev-parse", "refs/tags/"+l.Git("rev-parse", "refs/tags/v0.1.0")) != head {
		t.Error("no shadow came")
	}
	refs := l.Git("ls-remote", l.Origin)
	for _, want := range []string{good + "\trefs/heads/trunk", good + "\trefs/tags/v0.1.0^{}", l.Git("rev-parse", "refs/tags/v0.1.0") + "\trefs/tags/v0.1.0\n"} {
		if !strings.Contains(refs, want) {
			t.Errorf("no %q in\n%s", want, refs)
		}
	}
}

// TestPageThere: a page that is there is this release's page only if it says so, is public, and has our words.
func TestPageThere(t *testing.T) {
	l := lab.New(t)
	l.Put(".changes/release.md", "The first words.\nAnd more.\n")
	l.Commit("chore: words")
	l.Git("push", "-q", l.Origin, "trunk")
	passed(l, "v0.1.0")
	for name, page := range map[string]string{
		"a draft":       `{"url":"https://github.com/example/lib/releases/tag/v0.1.0","tagName":"v0.1.0","isDraft":true,"isPrerelease":false,"body":"The first words.\nAnd more.\n"}`,
		"another's":     `{"url":"https://github.com/example/lib/releases/tag/v0.1.0","tagName":"v0.0.9","isDraft":false,"isPrerelease":false,"body":"The first words.\nAnd more.\n"}`,
		"other words":   `{"url":"https://github.com/example/lib/releases/tag/v0.1.0","tagName":"v0.1.0","isDraft":false,"isPrerelease":false,"body":"x"}`,
		"elsewhere":     `{"url":"https://github.com/example/other/releases/tag/v0.1.0","tagName":"v0.1.0","isDraft":false,"isPrerelease":false,"body":"The first words.\nAnd more.\n"}`,
		"a prerelease":  `{"url":"https://github.com/example/lib/releases/tag/v0.1.0","tagName":"v0.1.0","isDraft":false,"isPrerelease":true,"body":"The first words.\nAnd more."}`,
		"no page of it": `https://github.com/example/lib/releases/tag/v0.1.0`,
	} {
		l.GitHubSays("page", page)
		var done Tagged
		var ps Problems
		if l.Git("ls-remote", l.Origin, "refs/tags/v0.1.0") == "" {
			done, ps = tag(l, "v0.1.0")
		} else {
			t.Setenv(Approved, "v0.1.0")
			done, ps = at(l).Page(version(t, "v0.1.0"))
		}
		if len(ps) != 1 || done.Page != "" || done.Done == len(done.Steps) {
			t.Errorf("%s: %+v\n%s", name, done, words(ps))
		}
	}
	l.GitHubSays("page", `{"url":"https://github.com/example/lib/releases/tag/v0.1.0","tagName":"v0.1.0","isDraft":false,"isPrerelease":false,"body":"The first words.\r\nAnd more.\r\n"}`)
	done, ps := at(l).Page(version(t, "v0.1.0"))
	wants(t, "ours", ps)
	if done.Done != 1 || strings.Contains(l.Asked("asked"), "release create") {
		t.Errorf("%+v", done)
	}
}

// TestExpired: a key is judged by the day it is used, not by the day that a tag gives itself.
func TestExpired(t *testing.T) {
	l := lab.New(t)
	b, err := os.ReadFile("docs/release-signers")
	must(t, err)
	l.Put("docs/release-signers", strings.Replace(string(b), "namespaces=\"git\"", "namespaces=\"git\",valid-before=\"20250101\"", 1))
	l.Commit("chore: expired")
	l.Git("push", "-q", l.Origin, "trunk")
	passed(l, "v0.1.0")
	for _, date := range []string{"", "2024-06-01T00:00:00Z"} {
		if date != "" {
			t.Setenv("GIT_COMMITTER_DATE", date)
		}
		_, ps := tag(l, "v0.1.0")
		if len(ps) == 0 {
			t.Errorf("signed with an expired key, dated %q", date)
		}
		nothingOut(l)
	}
}

// TestOwnKey: the key of one does not sign for the address of another.
func TestOwnKey(t *testing.T) {
	l := lab.New(t)
	b, err := os.ReadFile("docs/release-signers")
	must(t, err)
	o, err := os.ReadFile(filepath.Join(filepath.Dir(l.Dir), "other.pub"))
	must(t, err)
	l.Put("docs/release-signers", string(b)+"second@example.com namespaces=\"git\" "+string(o))
	l.Commit("chore: two")
	l.Git("push", "-q", l.Origin, "trunk")
	passed(l, "v0.1.0")
	l.Key("other")
	_, ps := tag(l, "v0.1.0")
	if len(ps) == 0 {
		t.Error("signed for another")
	}
	nothingOut(l)
}

// TestCode: a measurement is of assembly and of embedded files too.
func TestCode(t *testing.T) {
	l := lab.New(t)
	l.Put("table.go", "package lib\n\nimport _ \"embed\"\n\n//go:embed data/table.bin\nvar table []byte\n")
	was := ""
	for _, step := range []struct {
		file, text string
		same       bool
	}{
		{"data/table.bin", "one", false}, {"add_arm64.s", "// one\n", false}, {"add_arm64.s", "// two\n", false}, {"data/table.bin", "two", false},
		{"go.sum", "", false}, {"data/other.bin", "x", true}, {"README.md", "x", true}, {"lib_test.go", "package lib\n", true},
		{"testdata/x.go", "package x\n", true}, {"tools/x.go", "package x\n", true},
	} {
		l.Put(step.file, step.text)
		l.Commit("chore: x")
		s, ps := at(l).Status()
		wants(t, "status", ps)
		if (s.Code == was) != step.same {
			t.Errorf("%s: %q: the code is the same: %v", step.file, step.text, s.Code == was)
		}
		was = s.Code
	}
}

// TestSuccessor: the changelog may not pass versions over, nor go back.
func TestSuccessor(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	b, err := os.ReadFile("CHANGELOG.md")
	must(t, err)
	for v, good := range map[string]bool{"0.0.9": false, "0.1.0": false, "0.1.1": true, "0.1.2": false, "0.2.0": true, "0.3.0": false, "1.0.0": true, "1.0.1": false, "2.0.0": false} {
		l.Put("CHANGELOG.md", strings.Replace(string(b), "## [0.1.0]", "## ["+v+"] - 2026-01-02\n\nhand\n\n## [0.1.0]", 1))
		l.Commit("chore: " + v)
		_, ps := at(l).Check(version(t, "v"+v))
		if strings.Contains(words(ps), "does not come after") == good {
			t.Errorf("%s: %s", v, words(ps))
		}
	}
}

// TestMajor: a second major version is refused, and never offered as v0.1.0.
func TestMajor(t *testing.T) {
	l := lab.New(t)
	b, err := os.ReadFile("roads.json")
	must(t, err)
	l.Put("roads.json", strings.Replace(string(b), "example/lib\"", "example/lib/v2\"", 1))
	l.Put("go.mod", "module github.com/example/lib/v2\n\ngo 1.27\n")
	l.Commit("feat: v2")
	l.Git("push", "-q", l.Origin, "trunk")
	p, ps := at(l).Prepare("", false)
	refused(t, "prepare", ps, "cannot release a second major version yet")
	if p.Done || p.Version != "" {
		t.Errorf("%+v", p)
	}
	s, ps := at(l).Status()
	refused(t, "status", ps, "cannot release a second major version yet")
	if s.Version != "" {
		t.Errorf("%+v", s)
	}
}

// TestRetracts: a version that says of itself that nobody should use it.
func TestRetracts(t *testing.T) {
	l := lab.New(t)
	p := prepare(l, "")
	t.Chdir(p.Dir)
	for retract, bad := range map[string]bool{"[v0.0.0, v99.0.0]": true, "v0.1.0": true, "[v0.0.1, v0.1.0-rc.1]": false, "[v0.1.1, v0.3.0]": false, "v0.0.9": false} {
		l.Put("go.mod", "module github.com/example/lib\n\ngo 1.27\n\nretract "+retract+" // oops\n")
		l.Commit("fix: x")
		_, ps := at(l).Check(version(t, "v0.1.0"))
		if strings.Contains(words(ps), "retracts v0.1.0 itself") != bad {
			t.Errorf("%s: %s", retract, words(ps))
		}
	}
}

// TestLocked: git locks a worktree while it makes it, and leaves the lock where it is killed; the advice is still good.
func TestLocked(t *testing.T) {
	l := lab.New(t)
	p := prepare(l, "")
	l.Git("worktree", "lock", "--reason", "initializing", p.Dir)
	_, ps := at(l).Prepare("", false)
	follow(l, ps)
	prepare(l, "")
}

// follow does what the only problem says to do.
func follow(l *lab.Lab, ps Problems) {
	l.Helper()
	if len(ps) != 1 {
		l.Fatal(words(ps))
	}
	_, advice, _ := strings.Cut(ps[0].Fix, "wanted: ")
	out, err := exec.Command("sh", "-c", advice).CombinedOutput()
	if err != nil {
		l.Errorf("%s: %v\n%s", advice, err, out)
	}
}

// TestSlow: a proxy that never answers is waited for, and not for ever.
func TestSlow(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	black := make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-black }))
	defer srv.Close()
	defer close(black)
	was := patience
	patience = 6 * time.Second
	defer func() { patience = was }()
	var said strings.Builder
	r := at(l)
	r.Say, r.Public.Proxy, r.Public.Log = &said, srv.URL, "off"
	t.Setenv("GOPROXY", srv.URL)
	began := time.Now()
	_, ps = r.Verify(version(t, "v0.1.0"))
	refused(t, "slow", ps, "no answer in 6s")
	if time.Since(began) > 30*time.Second || !strings.Contains(said.String(), srv.URL) {
		t.Errorf("%s, and said %q", time.Since(began), said.String())
	}
}

// TestElsewhere: a fuzz target that is not run here is named.
func TestElsewhere(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "fuzz", "campaign": "1s"}`, "")
	const f = "package lib\n\nimport \"testing\"\n\nfunc Fuzz%s(f *testing.F) {}\n"
	l.Put("a_test.go", fmt.Sprintf(f, "One"))
	l.Put("b_test.go", "//go:build !"+hereOS()+"\n\n"+fmt.Sprintf(f, "Other"))
	l.Put("only/c_test.go", "//go:build !"+hereOS()+"\n\n"+fmt.Sprintf(f, "Alone"))
	l.Put("testdata/d_test.go", fmt.Sprintf(f, "Not"))
	l.Put("other/go.mod", "module example.com/other\n")
	l.Put("other/x/e_test.go", fmt.Sprintf(f, "Theirs"))
	l.Commit("chore: x")
	s, ps := at(l).Status()
	wants(t, "status", ps)
	if g := s.Gates[0]; !slices.Equal(g.Not, []string{"b_test.go FuzzOther", "only/c_test.go FuzzAlone"}) || len(g.Left) != 1 {
		t.Errorf("%+v", g)
	}
}

func hereOS() string {
	return map[bool]string{true: "linux", false: "darwin"}[os.PathSeparator == '/' && exists("/proc/self")]
}

func exists(name string) bool { _, err := os.Stat(name); return err == nil }

// TestGateWords: what roads.json holds is printed as text.
func TestGateWords(t *testing.T) {
	l := lab.New(t)
	l.Settings(`{"name": "x", "command": ["true", "\u001b]0;owned\u0007\u001b[2J", "https://a:SECRET@x"]}`, "")
	l.Commit("chore: x")
	l.Git("push", "-q", l.Origin, "trunk")
	t.Chdir(prepare(l, "").Dir)
	var said strings.Builder
	r := at(l)
	r.Say = &said
	_, ps := r.Check(version(t, "v0.1.0"))
	wants(t, "check", ps)
	if !strings.Contains(said.String(), "owned") || strings.ContainsAny(said.String(), "\x1b\x07") || strings.Contains(said.String(), "SECRET") {
		t.Errorf("%q", said.String())
	}
}

// TestTwo: of two runs at once one tag comes out, one page, and the other run says how it is.
func TestTwo(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	me, err := os.Executable()
	must(t, err)
	var run [2]*exec.Cmd
	var out [2]strings.Builder
	for i := range run {
		run[i] = exec.Command(me, "-test.run", "^TestChild$")
		run[i].Env = append(os.Environ(), "LAB_CHILD=tag", Approved+"=v0.1.0")
		run[i].Stdout, run[i].Stderr = &out[i], &out[i]
		must(t, run[i].Start())
	}
	for i := range run {
		run[i].Wait()
		if s := out[i].String(); strings.Contains(s, "no tag is left") || !strings.Contains(s, "child: ") {
			t.Errorf("%d: %s", i, s)
		}
	}
	if s := l.Git("-C", l.Origin, "tag"); s != "v0.1.0" {
		t.Errorf("origin: %q\n%s\n%s", s, out[0].String(), out[1].String())
	}
}

// TestChild is no test: another run of roads, that TestTwo and TestKilled start.
func TestChild(t *testing.T) {
	var ps Problems
	r := func() Repo { return at(&lab.Lab{T: t, Dir: ".", Origin: os.Getenv("LAB_ORIGIN")}) }
	switch os.Getenv("LAB_CHILD") {
	case "":
		t.Skip("started by others alone")
	case "prepare":
		_, ps = r().Prepare("", false)
	case "tag":
		_, ps = r().Tag(version(t, "v0.1.0"))
	}
	fmt.Println("child: " + words(ps))
}

// TestKilledPreparing and the three after it: kill -9 anywhere, and what is told next leads to one tag and one page.
func TestKilledPreparing(t *testing.T) {
	killed(t, "prepare", [2]string{"git", "worktree add"}, [2]string{"git", "commit -q"})
}
func TestKilledSigning(t *testing.T) { killed(t, "tag", [2]string{"git", "tag -s"}) }
func TestKilledPushing(t *testing.T) { killed(t, "tag", [2]string{"git", " push "}) }
func TestKilledPaging(t *testing.T)  { killed(t, "tag", [2]string{"gh", "release create"}) }

func killed(t *testing.T, what string, where ...[2]string) {
	for _, k := range where {
		for _, when := range []string{"before", "after"} {
			t.Run(k[1]+" "+when, func(t *testing.T) {
				l := lab.New(t)
				if what == "tag" {
					passed(l, "v0.1.0")
				}
				path := os.Getenv("PATH")
				did := ""
				if when == "after" {
					did = "\"$real\" \"$@\"; "
				}
				wrap(l, k[0], "case \"$*\" in *'"+k[1]+"'*) "+did+"kill -9 $PPID; exit 9;; esac")
				me, err := os.Executable()
				must(t, err)
				child := exec.Command(me, "-test.run", "^TestChild$")
				child.Env = append(os.Environ(), "LAB_CHILD="+what, Approved+"=v0.1.0", "TMPDIR="+t.TempDir()) // what it was at stays there
				if out, err := child.CombinedOutput(); err == nil || !strings.Contains(err.Error(), "killed") {
					t.Fatalf("not killed: %v\n%s", err, out)
				}
				t.Setenv("PATH", path)
				if what == "prepare" {
					if p, ps := at(l).Prepare("", false); !p.Done {
						follow(l, ps)
						prepare(l, "")
					}
					return
				}
				done, ps := tag(l, "v0.1.0")
				if done.Done != 3 {
					refused(t, "again", ps, "is out already, and is this commit")
					t.Setenv(Approved, "v0.1.0")
					done, ps = at(l).Page(version(t, "v0.1.0"))
					wants(t, "page", ps)
					if done.Done != 1 {
						t.Errorf("%+v", done)
					}
				}
				if s := l.Git("-C", l.Origin, "tag"); s != "v0.1.0" || !strings.Contains(l.Asked("notes"), "The first words.") {
					t.Errorf("origin %q, notes %q", s, l.Asked("notes"))
				}
			})
		}
	}
}

// TestNames: a branch and a file with the tag's name, and tags that are no versions, confuse nobody.
func TestNames(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	l.Git("branch", "v0.1.0", "HEAD~1")
	l.Git("push", "-q", l.Origin, "refs/heads/v0.1.0", "trunk:refs/tags/v00.5.0", "trunk:refs/tags/v0.5", "trunk:refs/tags/v0.2.0-rc.1", "trunk:refs/tags/9.0.0",
		"HEAD~1:refs/heads/x/refs/heads/trunk")
	l.Put(".git/info/exclude", "v0.1.0\n")
	l.Put("v0.1.0", "x")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	if s := l.Git("ls-remote", l.Origin, "refs/tags/v0.1.0^{}"); !strings.HasPrefix(s, l.Git("rev-parse", "HEAD")) {
		t.Error(s)
	}
	w := l.World("v0.1.0")
	r := at(l)
	r.Public.Proxy, r.Public.Log = w.Proxy, w.Log
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "verify", ps)
}

// TestPlainTag: a tag of ours at origin that nobody signed is not "out already".
func TestPlainTag(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	l.Git("push", "-q", l.Origin, "trunk:refs/tags/v0.1.0")
	_, ps := tag(l, "v0.1.0")
	refused(t, "tag", ps, "a tag is never moved")
	t.Setenv(Approved, "v0.1.0")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	refused(t, "page", ps, "is no signed tag")
	if strings.Contains(l.Asked("asked"), "release create") {
		t.Error("a page of it")
	}
}

// TestCheckKey: a check is remembered for its version, its tree, its Go and this roads; and one that failed is not.
func TestCheckKey(t *testing.T) {
	l := lab.New(t)
	seen := map[string]string{}
	other := func(name, v string) {
		t.Helper()
		_, k, err := at(l).checked(version(t, v))
		must(t, err)
		if was, there := seen[k]; there {
			t.Errorf("%s: remembered as %s", name, was)
		}
		seen[k] = name
	}
	other("as it is", "v0.1.0")
	other("another version", "v0.2.0")
	path := os.Getenv("PATH")
	for _, name := range []string{"GOVERSION", "GOOS", "GOARCH", "GOEXPERIMENT", "CGO_ENABLED"} {
		otherGo(l, name)
		other("another "+name, "v0.1.0")
		t.Setenv("PATH", path)
	}
	for _, s := range []*string{&changes.Source, &config.Source} {
		was := *s
		*s += "\n"
		other("another roads", "v0.1.0")
		*s = was
	}
	own := source
	source = embed.FS{}
	other("another release package", "v0.1.0")
	source = own
	l.Put("x", "")
	l.Commit("chore: x")
	other("another tree", "v0.1.0")

	if key("a", "bc") == key("ab", "c") || some([]file{{"100644", "0", "x"}}, always) == some([]file{{"100755", "0", "x"}}, always) {
		t.Error("two keys that are one")
	}
	l.Settings(`{"name": "never", "command": ["false"]}`, "")
	l.Commit("chore: never")
	l.Git("push", "-q", "origin", "trunk")
	p := prepare(l, "")
	l.Land(p.Branch, "chore(repo): release v0.1.0")
	for range 2 {
		_, ps := at(l).Check(version(t, "v0.1.0"))
		wants(t, "check", ps, "gate never: false: exit status 1")
	}
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps, "nothing remembers that v0.1.0 was checked")
}

func always(string) bool { return true }

// TestSource: every file that decides is in the key.
func TestSource(t *testing.T) {
	all, err := source.ReadDir(".")
	must(t, err)
	here, err := filepath.Glob("*.go")
	must(t, err)
	for _, f := range here {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		if !slices.ContainsFunc(all, func(d os.DirEntry) bool { return d.Name() == f }) {
			t.Errorf("%s is not embedded", f)
		}
	}
}

// TestNoForce: a tag that comes to origin in the last moment stays what it is.
func TestNoForce(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	l.Git("config", "--global", "gpg.format", "openpgp") // a machine that signs its commits otherwise
	wrap(l, "git", "case \"$*\" in *' push '*) \"$real\" --git-dir='"+l.Origin+"' tag v0.1.0 trunk~1;; esac")
	done, ps := tag(l, "v0.1.0")
	wants(t, "another's", ps, "is signed here, and not pushed")
	if s := l.Git("-C", l.Origin, "rev-parse", "v0.1.0"); s != l.Git("rev-parse", "HEAD~1") || done.Done != 1 {
		t.Errorf("%s, %+v", s, done)
	}
}

// TestWordTaken: the word is asked for again where it counts, and so is everything else.
func TestWordTaken(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	r := at(l)
	var ps Problems
	p := r.ready(&ps, version(t, "v0.1.0"))
	wants(t, "ready", ps)
	send := func(name string, p parcel, words ...string) {
		t.Helper()
		at, ps := r.send(p)
		wants(t, name, ps, words...)
		if at != "" {
			t.Errorf("%s: %s", name, at)
		}
		nothingOut(l)
	}
	send("no word, no tag", p, "does not say v0.1.0")
	t.Setenv(Approved, "v0.1.0")
	send("no tag", p, "no longer what it was")
	p.tag = r.sign(&ps, p)
	wants(t, "sign", ps)
	os.Unsetenv(Approved)
	send("no word", p, "does not say v0.1.0")
	t.Setenv(Approved, "v0.1.0")
	other := p
	other.text = "x"
	send("other words", other, "no longer what it was")
	l.GitHubSays("runs", lab.Runs("completed", "failure"))
	send("red by now", p, "is not green", "has no good check")
	l.GitHubSays("runs", lab.Runs("completed", "success"))
	l.Put("docs/release-signers", "x@example.com ssh-ed25519 AAAA\n")
	l.Commit("chore: signers")
	send("signers by now", p, "trunk here is", "the tag would carry", "the commit carries", "would make", "nothing remembers")
	page := p
	page.page = true
	send("a page of what is not out", page, "find remote ref refs/tags/v0.1.0")
}

// TestStrangersGo: what go env -w has set on this machine is nothing to a stranger, nor to a gate.
func TestStrangersGo(t *testing.T) {
	l := lab.New(t)
	real, err := exec.Command("go", "env", "GOCACHE").Output()
	must(t, err)
	cache := strings.TrimSpace(string(real))
	passed(l, "v0.1.0")
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	home := another(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GOENV", "")
	t.Setenv("GOCACHE", cache)
	for _, d := range []string{"Library/Caches", ".cache"} { // what is built stays warm: a stranger's default is below HOME
		must(t, os.MkdirAll(filepath.Join(home, d), 0o755))
		must(t, os.Symlink(cache, filepath.Join(home, d, "go-build")))
	}
	for _, d := range []string{"Library/Application Support", ".config"} {
		l.Put(filepath.Join(home, d, "go", "env"), "GOOS=plan9\n")
	}
	w := l.World("v0.1.0")
	r := at(l)
	r.Public = Public{w.Proxy, w.Log, w.Hub}
	_, ps = r.Verify(version(t, "v0.1.0"))
	wants(t, "verify", ps)
	check(l, "v0.1.0")
}

// TestHushed: a token that comes in two pieces, and one with no line's end.
func TestHushed(t *testing.T) {
	var b strings.Builder
	h := &hushed{to: &b}
	for _, s := range []string{"a https://bob:se", "cret@x/y\r", "b\nhttps://", "tok@x"} {
		fmt.Fprint(h, s)
		if strings.HasSuffix(s, "\r") && b.Len() == 0 {
			t.Error("a line that is written over is held back")
		}
	}
	var ps Problems
	ps.tell("git push https://a:SECRET@x", "https://a:SECRET@x")
	if s := words(ps); strings.Contains(s, "SECRET") {
		t.Error(s)
	}
	h.end()
	if s := b.String(); s != "a https://***@x/y\rb\nhttps://***@x" {
		t.Errorf("%q", s)
	}
	b.Reset()
	fmt.Fprint(h, strings.Repeat("x", longest+1))
	if b.Len() != longest+1 {
		t.Error("a line without an end is held for ever")
	}
	for s, want := range map[string]string{"ssh://git@github.com/a": "ssh://***@github.com/a", "https://a:b@c@d/e": "https://***@d/e",
		"a@b.c https://x/y@z": "a@b.c https://x/y@z", "https://x y@z": "https://x y@z"} {
		if got := hush(s); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}

// TestTwoSign: another run made the tag while this one asked for its key.
func TestTwoSign(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	wrap(l, "git", "case \"$*\" in *'tag -s'*) \"$real\" tag -a -m x v0.1.0;; esac")
	done, ps := tag(l, "v0.1.0")
	wants(t, "beaten", ps, "was made here by another run")
	if done.Done != 0 {
		t.Errorf("%+v", done)
	}
	nothingOut(l)
}

// TestSubmodule: what git was told to overlook in a submodule is told all the same.
func TestSubmodule(t *testing.T) {
	l := lab.New(t)
	l.Git("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", l.Origin, "sub")
	l.Git("config", "diff.ignoreSubmodules", "all")
	l.Git("commit", "-qm", "chore: sub")
	l.Put("sub/x", "")
	var ps Problems
	at(l).clean(&ps)
	wants(t, "a submodule", ps, "sub")
}
