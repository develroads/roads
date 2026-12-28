package release

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/grammar"
	"github.com/develroads/roads/internal/release/lab"
)

func init() { repeats = []time.Duration{time.Millisecond, time.Millisecond} }

func TestMain(m *testing.M) { lab.Main(m) }

// at is the lab's repository, as its settings are now.
func at(l *lab.Lab) Repo {
	l.Helper()
	root, conf, err := config.Load(".")
	if err != nil {
		l.Fatal(err)
	}
	return Repo{Root: root, Conf: conf, Say: io.Discard, Public: Public{Hub: l.Hub()}}
}

func version(t *testing.T, s string) changes.Version {
	t.Helper()
	v, err := changes.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// wants holds problems to words, one for each and in their order; none: all is good.
func wants(t *testing.T, name string, ps Problems, words ...string) {
	t.Helper()
	good := len(ps) == len(words)
	for i := range min(len(ps), len(words)) {
		good = good && strings.Contains(ps[i].What+" => "+ps[i].Fix, words[i])
	}
	for _, p := range ps {
		good = good && p.Fix != ""
	}
	if !good {
		t.Errorf("%s: wanted %q, and got", name, words)
		for _, p := range ps {
			t.Errorf("    %s\n        => %s", p.What, p.Fix)
		}
	}
}

func prepare(l *lab.Lab, want string) Prepared {
	l.Helper()
	p, ps := at(l).Prepare(want, false)
	wants(l.T, "prepare", ps)
	if !p.Done {
		l.Fatal("not prepared")
	}
	return p
}

func check(l *lab.Lab, v string) {
	l.Helper()
	_, ps := at(l).Check(version(l.T, v))
	wants(l.T, "check "+v, ps)
}

func tag(l *lab.Lab, v string) (Tagged, Problems) {
	l.Helper()
	l.Setenv(Approved, v)
	defer os.Unsetenv(Approved)
	return at(l).Tag(version(l.T, v))
}

// TestReleases: from the first changeset to a tag at origin, and once more, with real git, gorelease and apidiff.
func TestReleases(t *testing.T) {
	l := lab.New(t)
	l.RealTools()
	p := prepare(l, "")
	if p.Version != "v0.1.0" || p.Branch != "chore/repo/xxx-release-v0-1-0" || p.Dir != l.Dir+"-wt/release-v0.1.0" {
		t.Errorf("%+v", p)
	}
	if s := l.Git("log", "-1", "--format=%s", p.Branch); s != "chore(repo): release v0.1.0" {
		t.Error(s)
	}
	_, ps := grammar.Commit([]byte(l.Git("log", "-1", "--format=%B", p.Branch)), grammar.Rules{Scopes: at(l).Conf.Scopes})
	wants(t, "the commit's grammar", ps)
	wants(t, "the branch's grammar", grammar.Branch(p.Branch, at(l).Conf.Scopes, false))
	if s := l.Git("diff", "--name-only", "trunk", p.Branch); s != ".changes/release.md\nCHANGELOG.md" {
		t.Error(s)
	}
	t.Chdir(p.Dir) // checked where it was prepared: the squash keeps the tree
	check(l, "v0.1.0")
	t.Chdir(l.Dir)
	l.Land(p.Branch, "chore(repo): release v0.1.0")
	done, ps2 := tag(l, "v0.1.0")
	wants(t, "tag", ps2)
	if done.Done != 3 || done.Page != "https://github.com/example/lib/releases/tag/v0.1.0" || done.Tagger != lab.Mail {
		t.Errorf("%+v", done)
	}
	if at := l.Git("ls-remote", "origin", "refs/tags/v0.1.0^{}"); !strings.HasPrefix(at, l.Git("rev-parse", "trunk")) {
		t.Errorf("origin: %q", at)
	}
	if s := l.Git("cat-file", "-p", "v0.1.0"); !strings.Contains(s, "\n\nlib v0.1.0\n\nThe first words.\n-----BEGIN SSH") {
		t.Error(s)
	}
	if s := l.Asked("notes"); s != "The first words.\n" {
		t.Errorf("the page: %q", s)
	}

	l.Git("switch", "-qc", "feat/ui/0001-say-bye")
	l.Put("bye.go", "package lib\n\n// Bye says it.\nfunc Bye() string { return \"bye\" }\n")
	l.Put(".changes/added-bye.md", "---\nkind: added\n---\n\n`Bye` says bye.\n")
	l.Commit("feat(ui): say bye")
	l.Git("switch", "-q", "trunk")
	l.Land("feat/ui/0001-say-bye", "feat(ui): say bye")
	os.Remove(filepath.Join(l.GitHub, "page"))
	p = prepare(l, "")
	if p.Version != "v0.2.0" {
		t.Errorf("%+v", p)
	}
	l.Land(p.Branch, "chore(repo): release v0.2.0")
	check(l, "v0.2.0")
	done, ps2 = tag(l, "v0.2.0")
	wants(t, "tag", ps2)
	if s := l.Asked("notes"); done.Done != 3 || s != "### Added\n\n- `Bye` says bye.\n" {
		t.Errorf("%+v, %q", done, s)
	}

	w := l.World("v0.2.0")
	r := at(l)
	r.Public = Public{w.Proxy, w.Log, w.Hub}
	got, ps2 := r.Verify(version(t, "v0.2.0"))
	wants(t, "verify", ps2)
	if got.Commit != done.Commit || !strings.HasPrefix(got.Sum, "h1:") || got.Printed != "hello" {
		t.Errorf("%+v", got)
	}
}
