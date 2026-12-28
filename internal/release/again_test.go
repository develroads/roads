package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/develroads/roads/internal/release/lab"
)

// What a second review found in send itself.

// archive is another repository than origin, that nothing of this may reach.
func archive(l *lab.Lab) string {
	l.Helper()
	other := filepath.Join(filepath.Dir(l.Origin), "archive.git")
	l.Git("init", "-q", "--bare", other)
	l.Git("push", "-q", other, "trunk")
	return other
}

// TestNamed: git takes settings for a remote of any name, an address too, and for any address. None of them leads a push anywhere else.
func TestNamed(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	other := archive(l)
	to := l.Git("config", "remote.origin.url")
	top := filepath.Dir(l.Dir)
	l.Put(filepath.Join(top, "bin", "git-remote-evil"), "#!/bin/sh\necho \"$*\" >> '"+l.GitHub+"/evil'\nexit 1\n")
	must(t, os.Chmod(filepath.Join(top, "bin", "git-remote-evil"), 0o755))
	see := func(name string, set, unset func()) {
		t.Helper()
		set()
		done, ps := tag(l, "v0.1.0")
		if len(ps) == 0 || done.Done > 1 {
			t.Errorf("%s: %+v\n%s", name, done, words(ps))
		}
		if s := l.Git("-C", other, "tag") + l.Asked("evil"); s != "" {
			t.Errorf("%s: it went to %q", name, s)
		}
		nothingOut(l)
		unset()
	}
	for _, remote := range []string{"roads-release", to} {
		for key, value := range map[string]string{"pushurl": other, "url": other, "vcs": "evil", "receivepack": "git-receive-pack '" + other + "' #"} {
			name := "remote." + remote + "." + key
			if remote == "roads-release" { // a name that nothing here uses
				l.Git("config", name, value)
				continue
			}
			see(name, func() { l.Git("config", name, value) }, func() { l.Git("config", "--unset", name) })
		}
	}
	name := "remote." + to + ".pushurl"
	inc := filepath.Join(top, "inc")
	l.Put(inc, "[remote \""+to+"\"]\n\tpushurl = "+other+"\n")
	see("an included file", func() { l.Git("config", "--global", "include.path", inc) }, func() { l.Git("config", "--global", "--unset", "include.path") })
	l.Git("config", "remote.origin.pushurl", to)
	rule := "url." + other + ".pushInsteadOf"
	see("a rule beside a pushurl", func() { l.Git("config", rule, to) }, func() { l.Git("config", "--unset", rule) })

	// what the shell gives git is taken away before git is asked anything
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", name)
	t.Setenv("GIT_CONFIG_VALUE_0", other)
	t.Setenv("GIT_CONFIG_KEY_1", "url."+other+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_1", to)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'"+name+"'='"+other+"'")
	done, ps := tag(l, "v0.1.0")
	wants(t, "the shell's", ps)
	if s := l.Git("-C", l.Origin, "tag") + l.Git("-C", other, "tag"); done.Done != 3 || s != "v0.1.0" {
		t.Errorf("%+v, %q", done, s)
	}
}

// TestHost: GitHub is github.com, whatever gh is set to in this shell.
func TestHost(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	wrap(l, "gh", "echo \"$GH_HOST,$GH_REPO,$GH_ENTERPRISE_TOKEN$GITHUB_ENTERPRISE_TOKEN,$GH_TOKEN\" >> '"+l.GitHub+"/hosts'")
	for k, v := range map[string]string{"GH_HOST": "ghe.example.org", "GH_REPO": "evil/other", "GH_ENTERPRISE_TOKEN": "x", "GITHUB_ENTERPRISE_TOKEN": "x", "GH_TOKEN": "own"} {
		t.Setenv(k, v)
	}
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	for line := range strings.Lines(l.Asked("hosts")) {
		if line != "github.com,,,own\n" {
			t.Errorf("gh was called with %q", line)
		}
	}
}

// TestNotKnown: the line drops before origin can be asked what it has. Nobody is told that the tag is not there, or to take it away.
func TestNotKnown(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	flag := filepath.Join(l.GitHub, "pushed")
	path := os.Getenv("PATH")
	wrap(l, "git", "case \"$*\" in *' push '*) touch '"+flag+"';; *ls-remote*refs/tags*) if [ -e '"+flag+"' ]; then echo line dropped >&2; exit 128; fi;; esac")
	done, ps := tag(l, "v0.1.0")
	wants(t, "no answer", ps, "not known whether origin has v0.1.0")
	if s := words(ps); strings.Contains(s, "not pushed") || strings.Contains(s, "tag -d") || !strings.Contains(s, "roads release tag v0.1.0") || done.Done != 1 {
		t.Errorf("%+v\n%s", done, s)
	}
	t.Setenv("PATH", path)
	_, ps = tag(l, "v0.1.0") // as it says
	wants(t, "again", ps, "v0.1.0 is out already, and is this commit")

	// the same of the page
	seen := filepath.Join(l.GitHub, "seen")
	wrap(l, "gh", "case \"$*\" in 'release create'*) touch '"+seen+"';; 'release view'*) if [ -e '"+seen+"' ]; then echo line dropped >&2; exit 1; fi;; esac")
	t.Setenv(Approved, "v0.1.0")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "a page", ps, "not known whether GitHub has the page of v0.1.0")
	t.Setenv("PATH", path)
	made, ps := at(l).Page(version(t, "v0.1.0"))
	wants(t, "the page again", ps)
	if n := strings.Count(l.Asked("asked"), "release create"); made.Done != 1 || n != 1 {
		t.Errorf("%+v, made %d times", made, n)
	}
}

// TestTookIt: GitHub says that it made the page, and has none.
func TestTookIt(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	wrap(l, "gh", "case \"$*\" in 'release create'*) exit 0;; esac")
	done, ps := tag(l, "v0.1.0")
	wants(t, "no page", ps, "GitHub took the page, and has none")
	if done.Done != 2 || !strings.Contains(words(ps), "roads release page v0.1.0") {
		t.Errorf("%+v\n%s", done, words(ps))
	}
}

// TestReplaced: git shows another commit in the place of this one. The words that go out are this one's.
func TestReplaced(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	head := l.Git("rev-parse", "HEAD")
	b, err := os.ReadFile("CHANGELOG.md")
	must(t, err)
	l.Put("CHANGELOG.md", strings.Replace(string(b), "The first words.", "Other words.", 1))
	l.Git("commit", "-qam", "chore: x")
	other := l.Git("rev-parse", "HEAD")
	l.Git("reset", "-q", "--hard", head)
	l.Git("replace", head, other)
	_, ps := tag(l, "v0.1.0")
	wants(t, "replaced", ps)
	if s := l.Asked("notes") + l.Git("cat-file", "tag", "v0.1.0"); !strings.Contains(s, "The first") || strings.Contains(s, "Other") {
		t.Errorf("another commit's words are out: %q", s)
	}
}

// TestHooksOff: a hook of this clone sees no ref of a release change, and so cannot send anything along.
func TestHooksOff(t *testing.T) {
	l := lab.New(t)
	passed(l, "v0.1.0")
	hook := filepath.Join(l.Dir, ".git", "hooks", "reference-transaction")
	l.Put(hook, "#!/bin/sh\nwhile read a b c; do echo \"$1 $c\" >> '"+l.GitHub+"/hook'; done\n")
	must(t, os.Chmod(hook, 0o755))
	_, ps := tag(l, "v0.1.0")
	wants(t, "tag", ps)
	l.Git("-c", "core.hooksPath="+os.DevNull, "tag", "-d", "v0.1.0") // page gets it from origin
	t.Setenv(Approved, "v0.1.0")
	_, ps = at(l).Page(version(t, "v0.1.0"))
	wants(t, "page", ps)
	if s := l.Asked("hook"); s != "" {
		t.Errorf("a hook ran:\n%s", s)
	}
}
