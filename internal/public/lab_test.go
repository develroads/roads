package public

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/alone"
	"github.com/develroads/roads/internal/config"
)

func TestMain(m *testing.M) { alone.Main(m) }

// The names here are invented. Somebody's real list never comes near a test.
const (
	someNames     = "# birds\nkestrel\nmoorhen\n=quoll\n\n!ordinary\n"
	someAddresses = "Some Body <1+some-body@users.noreply.github.com>\nfine@public.example\n"
	personal      = "a.person@home.example"
	noreply       = "1+some-body@users.noreply.github.com"
)

// lab is a private repository, the lists beside it, and a bare one that stands for the public repository.
type lab struct {
	t                          *testing.T
	top, priv, pub, bare, list string
	secret                     string // a text whose file fakes gitleaks' only find
}

func newLab(t *testing.T) *lab {
	t.Helper()
	alone.Free(t)
	top := filepath.ToSlash(real(t.TempDir())) // git and these tests write a path with / on every system
	l := &lab{t: t, top: top, priv: top + "/priv", pub: top + "/pub", bare: top + "/bare.git", list: top + "/lists"}
	t.Setenv(PlaceVar, l.list)
	l.put(l.list+"/names.txt", someNames)
	l.put(l.list+"/addresses.txt", someAddresses)
	l.git(top, "init", "-q", "-b", "trunk", l.priv)
	l.git(top, "init", "-q", "-b", "trunk", "--bare", l.bare)
	l.git(l.priv, "config", "user.name", "Some Body")
	l.git(l.priv, "config", "user.email", personal)
	l.put(l.priv+"/README.md", "# Kite\n\nSee [the guide](docs/guide.md#how-to).\n")
	l.put(l.priv+"/docs/guide.md", "# Guide\n\n## How to\n\nJust so.\n")
	l.put(l.priv+"/docs/plans.md", "What we think.\n")
	l.put(l.priv+"/notes/ideas.md", "x\n")
	l.put(l.priv+"/CLAUDE.md", "x\n")
	l.put(l.priv+"/run", "#!/bin/sh\n")
	if err := os.Chmod(l.priv+"/run", 0o755); err != nil {
		t.Fatal(err)
	}
	l.put(l.priv+"/.public-exclude", "# ours\ndocs/plans.md\nnotes/\n")
	l.git(l.priv, "add", "-A")
	l.git(l.priv, "update-index", "--chmod=+x", "run") // on Windows no file has a mode
	l.commit(l.priv, "chore: begin")
	return l
}

// inside stops a test that would write, or run git, anywhere but in its lab.
func (l *lab) inside(at string) {
	l.t.Helper()
	if p := filepath.ToSlash(filepath.Clean(at)); p != l.top && !strings.HasPrefix(p, l.top+"/") {
		l.t.Fatalf("%s is outside the lab", at)
	}
}

func (l *lab) put(file, s string) {
	l.t.Helper()
	l.inside(file)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) git(dir string, args ...string) string {
	l.t.Helper()
	l.inside(dir)
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		l.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (l *lab) commit(dir, message string, opt ...string) string {
	l.t.Helper()
	l.git(dir, "add", "-A")
	l.git(dir, append(opt, "commit", "-q", "--allow-empty", "-m", message)...)
	return l.git(dir, "rev-parse", "HEAD")
}

func (l *lab) repo(root string) Repo {
	return Repo{Root: root, Conf: config.Config{Module: "github.com/birds/kite", Scopes: []string{"repo"}},
		Shown: true, Told: true,
		Secrets: func(dir string) ([]Secret, error) {
			all := []Secret{{"planted", "planted", 1}}
			files, err := os.ReadDir(dir)
			for _, f := range files {
				if b, _ := os.ReadFile(dir + "/" + f.Name()); l.secret != "" && strings.Contains(string(b), l.secret) {
					all = append(all, Secret{"some-key", f.Name(), 7})
				}
			}
			return all, err
		},
		Expected: func(_, url string) bool { return url == l.bare },
	}
}

var day = time.Date(2026, 12, 24, 10, 0, 0, 0, time.FixedZone("there", 3600))

func (l *lab) order() Order {
	return Order{From: "trunk", Dir: l.pub, Date: day, Message: "chore: begin in public"}
}

// built makes the public repository, and leads its origin to the bare one.
func (l *lab) built() {
	l.t.Helper()
	b, ps := l.repo(l.priv).Build(l.order())
	if len(ps) > 0 || !b.Done {
		l.t.Fatalf("not built: %v", ps)
	}
	l.git(l.pub, "remote", "add", "origin", l.bare)
}

// wants holds problems to words, one for each and in their order.
func wants(t *testing.T, name string, ps Problems, words ...string) {
	t.Helper()
	good := len(ps) == len(words)
	for i := range min(len(ps), len(words)) {
		good = good && strings.Contains(ps[i].What+" => "+ps[i].Fix, words[i])
	}
	if !good {
		t.Errorf("%s: wanted %q, and got", name, words)
		for _, p := range ps {
			t.Errorf("    %s => %s", p.What, p.Fix)
		}
	}
}

// finds are findings in short: "kind file:line text xN [list] (how)", but for what is empty.
func finds(all []*Finding) (out []string) {
	for _, f := range all {
		s := f.Kind + " " + f.File
		if f.Line > 0 {
			s += ":" + itoa(f.Line)
		}
		if f.Text != "" {
			s += " " + f.Text
		}
		if f.Count != 1 {
			s += " x" + itoa(f.Count)
		}
		if f.List != "" {
			s += " [" + f.List + "]"
		}
		if f.How != "" {
			s += " (" + f.How + ")"
		}
		out = append(out, s)
	}
	return out
}

func found(t *testing.T, name string, all []*Finding, want ...string) {
	t.Helper()
	if got := finds(all); !slices.Equal(got, want) {
		t.Errorf("%s: found\n    %s\nwanted\n    %s", name, strings.Join(got, "\n    "), strings.Join(want, "\n    "))
	}
}

// lists are the invented ones, without a directory.
func lists(t testing.TB) *Lists {
	l := &Lists{own: []string{personal, "somebody9"}}
	if err := l.readNames(someNames); err != nil {
		t.Fatal(err)
	}
	if err := l.readAddresses(someAddresses); err != nil {
		t.Fatal(err)
	}
	return l
}
