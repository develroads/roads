package setup

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/develroads/roads/internal/alone"
	"github.com/develroads/roads/internal/config"
)

func TestMain(m *testing.M) { alone.Main(m) }

const version = "v0.0.1"

// top is this repository's.
func top(t *testing.T) string {
	t.Helper()
	at, err := filepath.Abs("../..")
	must(t, err)
	return at
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// place makes an empty directory and stands in it, free of this machine's settings and of a hook around the test. Go asks a proxy made of files, which
// has this very roads as v0.0.1; what it fetches it keeps in the directory beside.
func place(t *testing.T) (dir string) {
	t.Helper()
	repo := top(t)
	alone.Free(t)
	out, err := exec.Command("git", "-C", repo, "ls-files", "-z", "-co", "--exclude-standard").Output()
	must(t, err)
	mods, err := exec.Command("go", "env", "GOMODCACHE").Output()
	must(t, err)
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	at := filepath.Join(base, "proxy", self, "@v")
	must(t, os.MkdirAll(at, 0o755))
	f, err := os.Create(filepath.Join(at, version+".zip"))
	must(t, err)
	z := zip.NewWriter(f)
	for name := range strings.SplitSeq(strings.Trim(string(out), "\x00"), "\x00") {
		b, err := os.ReadFile(filepath.Join(repo, name))
		if strings.HasPrefix(name, "tools/") || os.IsNotExist(err) { // another module, or taken away
			continue
		}
		must(t, err)
		w, err := z.Create(self + "@" + version + "/" + name)
		must(t, err)
		w.Write(b)
	}
	must(t, z.Close())
	must(t, f.Close())
	mod, err := os.ReadFile(filepath.Join(repo, "go.mod"))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(at, version+".mod"), mod, 0o644))
	must(t, os.WriteFile(filepath.Join(at, version+".info"), []byte(`{"Version":"`+version+`"}`), 0o644))
	proxies := fileURL(filepath.Join(base, "proxy")) + "," + fileURL(filepath.Join(strings.TrimSpace(string(mods)), "cache", "download"))
	for k, v := range map[string]string{"GOPROXY": proxies, "GOSUMDB": "off", "GOPRIVATE": "", "GONOPROXY": "", "GONOSUMDB": "", "GOENV": "off", "GOFLAGS": "-modcacherw", "GOWORK": "off",
		"GOMODCACHE": filepath.Join(base, "mod"), "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com", "GIT_CEILING_DIRECTORIES": base} {
		t.Setenv(k, v)
	}
	kept(t, filepath.Join(base, "mod"))
	dir = filepath.Join(base, "x")
	must(t, os.Mkdir(dir, 0o755))
	t.Chdir(dir)
	return dir
}

// fileURL is a directory as GOPROXY has it: file:///C:/x too.
func fileURL(dir string) string {
	return "file:///" + strings.TrimPrefix(filepath.ToSlash(dir), "/")
}

// windows is whether a part of a test is left out there, and says so by name.
func windows(t *testing.T, what string) bool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Log("NOT TESTED on Windows: " + what)
	}
	return runtime.GOOS == "windows"
}

const (
	scripts = "the hooks: outside of git there is no sh to be counted on"
	modes   = "what may be done with a file: it has no mode there"
)

// kept is where Go keeps modules, which it makes read-only: the test's end takes them away.
func kept(t *testing.T, dir string) string {
	t.Cleanup(func() {
		filepath.WalkDir(dir, func(name string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(name, 0o755)
			}
			return nil
		})
	})
	return dir
}

// sh runs a program in the test's own directory, and nowhere else.
func sh(t *testing.T, dir, name string, args ...string) (string, error) {
	t.Helper()
	if at, err := os.Getwd(); err != nil || at != dir || !strings.Contains(dir, "Test") {
		t.Fatalf("the test stands in %s, and not in its own %s: %v", at, dir, err)
	}
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func do(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	out, err := sh(t, dir, name, args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func put(t *testing.T, name, s string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(name), 0o755))
	must(t, os.WriteFile(name, []byte(s), 0o644))
}

func get(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	must(t, err)
	return string(b)
}

func good(t *testing.T, ask Ask) Done {
	t.Helper()
	d, ps := Run(".", ask, func(Done) {})
	for _, p := range ps {
		t.Fatalf("%s => %s", p.What, p.Fix)
	}
	return d
}

func bad(t *testing.T, name string, ask Ask, words ...string) {
	t.Helper()
	d, ps := Run(".", ask, func(Done) { t.Errorf("%s: it was shown", name) })
	ok := len(ps) == len(words) && !d.Written
	for i := range min(len(ps), len(words)) {
		ok = ok && strings.Contains(ps[i].What+" => "+ps[i].Fix, words[i]) && ps[i].Fix != ""
	}
	if !ok {
		t.Errorf("%s: wanted %q, and got %+v", name, words, ps)
	}
}

// became is what a run did to each file, but for those that are as they were.
func became(d Done) string {
	var all []string
	for _, c := range d.Changes {
		if c.What != "same" {
			all = append(all, c.What+" "+c.File)
		}
	}
	return strings.Join(all, "\n")
}

var x = Ask{Module: "github.com/example/x", Roads: version}

// TestEmpty: an empty folder becomes a repository in which all of it works: the hooks hold a branch and a message with the roads that is pinned there.
func TestEmpty(t *testing.T) {
	dir := place(t)
	d := good(t, x)
	for _, f := range []string{"roads.json", "go.mod", "CHANGELOG.md", ".public-exclude", "CONTRIBUTING.md", "SECURITY.md", ".changes/README.md", "docs/numbers/README.md",
		"tools/go.mod", "tools/roads/go.mod", "tools/roads/go.sum", ".githooks/commit-msg", ".githooks/pre-commit", ".githooks/reference-transaction", ".githooks/install", ".githooks/roads",
		".github/ISSUE_TEMPLATE/fault.yml", ".github/ISSUE_TEMPLATE/proposal.yml", ".github/ISSUE_TEMPLATE/config.yml", ".github/pull_request_template.md", ".github/workflows/check.yml", ".github/workflows/weekly.yml"} {
		if !slices.ContainsFunc(d.Changes, func(c Change) bool { return c.File == f && c.What == "new" }) {
			t.Errorf("%s is not written", f)
		}
		if s := get(t, f); s == "" || regexp.MustCompile(`@[A-Z]+@`).MatchString(s) || strings.Contains(s, "](../blob/") { // leaks would call that a dead link
			t.Errorf("%s: %q", f, s)
		}
	}
	if s := get(t, "tools/roads/go.mod"); !strings.Contains(s, "module github.com/example/x/tools/roads\n") || !strings.Contains(s, "tool github.com/develroads/roads\n") || strings.Contains(s, "replace") || !strings.Contains(s, "roads "+version) {
		t.Error(s)
	}
	if s := strings.TrimSpace(do(t, dir, "go", "-C", "tools", "env", "GOMOD")); s != filepath.Join(dir, "tools", "go.mod") { // or a tool goes to the module itself
		t.Errorf("a tool that is asked for in tools goes to %s", s)
	}
	if _, conf, err := config.Load("."); err != nil || conf.Module != x.Module || !slices.Equal(conf.Land, []string{"vet", "test"}) {
		t.Errorf("%v: %+v", err, conf)
	}
	if s := do(t, dir, "git", "symbolic-ref", "HEAD"); s != "refs/heads/trunk\n" {
		t.Error(s)
	}
	if hooks, _ := filepath.Glob(".git/hooks/*[a-z]"); slices.ContainsFunc(hooks, func(h string) bool { return !strings.HasSuffix(h, ".sample") }) {
		t.Errorf("a hook is installed: %s", hooks)
	}

	hooks := !windows(t, scripts)
	if hooks {
		do(t, dir, ".githooks/install")
	}
	do(t, dir, "git", "add", "-A")
	if out, err := sh(t, dir, "git", "commit", "-m", "Began."); hooks && (err == nil || !strings.Contains(out, "no <type>(<scope>)")) {
		t.Errorf("%v\n%s", err, out)
	}
	do(t, dir, "git", "commit", "--allow-empty", "-qm", "chore: begin")
	do(t, dir, "git", "switch", "-qc", "mine")
	if out, err := sh(t, dir, "git", "commit", "--allow-empty", "-m", "chore: x"); hooks && (err == nil || !strings.Contains(out, "has not three parts")) {
		t.Errorf("%v\n%s", err, out)
	}
	do(t, dir, "git", "switch", "-q", "trunk")
	if s := do(t, dir, "git", "status", "--porcelain"); s != "" {
		t.Errorf("a hook leaves\n%s", s)
	}
	if s := do(t, dir, "go", "tool", "-modfile=tools/roads/go.mod", "roads", "changes"); !strings.Contains(s, "0 unreleased") {
		t.Error(s)
	}

	// and again: nothing is new
	d = good(t, Ask{Sync: true})
	if d.Drifted() || became(d) != "" || do(t, dir, "git", "status", "--porcelain") != "" {
		t.Error(became(d))
	}
	if d = good(t, x); d.Drifted() || do(t, dir, "git", "status", "--porcelain") != "" {
		t.Error(became(d))
	}
	put(t, "tools/go.mod", get(t, "tools/go.mod")+"\n// a tool of ours\n") // from the first day on it is the repository's
	for _, ask := range []Ask{{Sync: true}, x} {
		if d = good(t, ask); became(d) != "" || !strings.HasSuffix(get(t, "tools/go.mod"), "// a tool of ours\n") {
			t.Error(became(d))
		}
	}
}

// TestOld: in a repository that has files of these names they are shown, and left as they are; one that is asked for is taken, once git has it.
func TestOld(t *testing.T) {
	dir := place(t)
	do(t, dir, "git", "init", "-q", "-b", "main")
	put(t, "go.mod", "module github.com/example/old/v2 // it is\n\ngo 1.27\n")
	put(t, "moon.yml", "tasks:\n  check-full:\n    deps: ['check']\n")
	put(t, "CONTRIBUTING.md", "Ask first.\n")
	put(t, "CHANGELOG.md", "# Mine\n")
	put(t, ".githooks/install", "#!/bin/sh\necho mine\n")
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "commit", "-qm", "x")
	put(t, ".githooks/pre-commit", "#!/bin/sh\necho mine too\n")
	ask := Ask{Roads: version}
	dry := ask
	dry.Dry = true
	if d := good(t, dry); d.Written || do(t, dir, "git", "status", "--porcelain") != "?? .githooks/pre-commit\n" || !d.Drifted() {
		t.Errorf("a dry run wrote: %+v", d)
	}
	ask.Take = []string{".githooks/pre-commit"}
	bad(t, "not committed", ask, ".githooks/pre-commit is not committed as it is, and would be lost")
	put(t, ".githooks/install", "#!/bin/sh\necho mine, and more\n")
	ask.Take = []string{".githooks/install"}
	bad(t, "changed since", ask, ".githooks/install is not committed as it is, and would be lost")
	do(t, dir, "git", "checkout", "-q", ".githooks/install")
	ask.Take = []string{"moon.yml", "CHANGELOG.md"}
	bad(t, "not ours", ask, "moon.yml is none of roads's files", "CHANGELOG.md is none of roads's files")
	ask.Take = []string{".githooks/install"}
	shown := ""
	d, ps := Run(".", ask, func(d Done) {
		for _, c := range d.Changes {
			shown += c.What + " " + c.File + "\n" + c.Diff
		}
		if get(t, ".githooks/install") != "#!/bin/sh\necho mine\n" {
			t.Error("it is written before it is shown")
		}
	})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if get(t, "CONTRIBUTING.md") != "Ask first.\n" || get(t, "CHANGELOG.md") != "# Mine\n" || get(t, ".githooks/pre-commit") != "#!/bin/sh\necho mine too\n" || !strings.Contains(get(t, ".githooks/install"), "example/old's git hooks") {
		t.Error("the wrong files are written")
	}
	for _, w := range []string{"own CONTRIBUTING.md\n--- CONTRIBUTING.md, as it is\n+++ CONTRIBUTING.md, as roads has it\n@@", "-Ask first.", "own .githooks/pre-commit\n", "taken .githooks/install\n---", "-echo mine\n"} {
		if !strings.Contains(shown, w) {
			t.Errorf("not shown: %q\n%s", w, shown)
		}
	}
	if s := get(t, "roads.json"); !strings.Contains(s, `"github.com/example/old/v2"`) || !strings.Contains(s, `["moon", "run", ":check-full"]`) {
		t.Error(s)
	}
	if s := get(t, ".github/workflows/check.yml"); !strings.Contains(s, "      - run: moon run :check-full\n") || !strings.Contains(s, "moonrepo/setup-toolchain@") || strings.Contains(s, "actions/setup-go") {
		t.Error(s)
	}
	if s := strings.Join(d.Notes, "\n"); !strings.Contains(s, "git branch -m main trunk") || !strings.Contains(s, "README.md, LICENSE") || !strings.Contains(s, "one scope, repo") || !strings.Contains(s, "nothing is switched on") {
		t.Error(s)
	}
	if s := get(t, written); strings.Contains(s, "CONTRIBUTING.md") || strings.Contains(s, "pre-commit") || strings.Contains(s, "CHANGELOG.md") || !strings.Contains(s, ".githooks/install") {
		t.Errorf("what is noted as roads's:\n%s", s)
	}
	if d := good(t, Ask{Sync: true}); became(d) != "own .githooks/pre-commit\nown CONTRIBUTING.md" {
		t.Error(became(d))
	}
}

// older makes a file what an older roads would have written, and noted.
func older(t *testing.T, name, text string) {
	t.Helper()
	s := get(t, written)
	ours, _ := parted(get(t, name))
	if !strings.Contains(s, hash(ours)+"  "+name) {
		t.Fatalf("%s is not noted", name)
	}
	old, _ := parted(text)
	put(t, written, strings.Replace(s, hash(ours), hash(old), 1))
	put(t, name, text)
}

// TestSync: what roads wrote is brought up to date; what was changed or taken away here is not touched, and what stands below the line is kept.
func TestSync(t *testing.T) {
	dir := place(t)
	bad(t, "nothing here", Ask{Sync: true}, "is no repository")
	do(t, dir, "git", "init", "-q")
	bad(t, "nothing written", Ask{Sync: true}, "there is no tools/roads/written", "roads.json")
	must(t, os.RemoveAll(".git"))
	good(t, x)
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "rm", "-q", "--cached", ".github/pull_request_template.md")
	do(t, dir, "git", "commit", "-qm", "chore: begin")
	first := get(t, "SECURITY.md")

	older(t, "SECURITY.md", "# Older\n"+first[strings.Index(first, below):]+"\nOur own words.\n")
	older(t, ".githooks/commit-msg", "#!/bin/sh\nolder\n")
	older(t, ".github/ISSUE_TEMPLATE/fault.yml", "older\n")
	put(t, ".github/ISSUE_TEMPLATE/fault.yml", "mine\n")
	put(t, ".changes/README.md", "mine\n")
	put(t, "CONTRIBUTING.md", get(t, "CONTRIBUTING.md")+"\nMore of ours.\n")
	put(t, "docs/numbers/README.md", strings.ReplaceAll(get(t, "docs/numbers/README.md"), "\n", "\r\n"))
	must(t, os.Remove(".github/workflows/weekly.yml"))
	must(t, os.Remove("CHANGELOG.md"))
	must(t, os.Chmod(".githooks/install", 0o644))
	s := get(t, written)
	i := strings.Index(s, ".github/pull_request_template.md") // one that roads has only now
	put(t, written, s[:strings.LastIndex(s[:i], "\n")+1]+s[i+len(".github/pull_request_template.md\n"):])
	must(t, os.Remove(".github/pull_request_template.md"))
	do(t, dir, "git", "add", "-A")

	want := strings.Join([]string{"own .changes/README.md", "update .githooks/commit-msg", "update .githooks/install", "own .github/ISSUE_TEMPLATE/fault.yml", "new .github/pull_request_template.md", "gone .github/workflows/weekly.yml", "update SECURITY.md"}, "\n")
	if windows(t, modes) {
		want = strings.Replace(want, "update .githooks/install\n", "", 1)
	}
	d := good(t, Ask{Sync: true, Dry: true})
	if became(d) != want || !d.Drifted() || get(t, ".githooks/commit-msg") != "#!/bin/sh\nolder\n" {
		t.Errorf("%s\nwanted\n%s", became(d), want)
	}
	d = good(t, Ask{Sync: true})
	if became(d) != want || !d.Written {
		t.Errorf("%s\nwanted\n%s", became(d), want)
	}
	for _, c := range d.Changes {
		differs := c.File == "SECURITY.md" || c.File == ".githooks/commit-msg" || c.File == ".github/ISSUE_TEMPLATE/fault.yml"
		if (c.Diff != "") != differs {
			t.Errorf("%s: %s", c.File, c.Diff)
		}
		if c.File == ".github/ISSUE_TEMPLATE/fault.yml" && !strings.Contains(c.Why(), "roads has another text since") || c.File == ".changes/README.md" && strings.Contains(c.Why(), "since") {
			t.Error(c.Why())
		}
	}
	if get(t, "SECURITY.md") != first+"\nOur own words.\n" || get(t, ".github/ISSUE_TEMPLATE/fault.yml") != "mine\n" || get(t, ".changes/README.md") != "mine\n" ||
		!strings.HasSuffix(get(t, "CONTRIBUTING.md"), "\nMore of ours.\n") || !strings.Contains(get(t, ".githooks/commit-msg"), "tools/roads pins") {
		t.Error("the wrong files are written")
	}
	if st, err := os.Stat(".githooks/install"); err != nil || st.Mode()&0o111 == 0 && !windows(t, modes) {
		t.Error("the hook is not executable")
	}
	if _, err := os.Stat(".github/workflows/weekly.yml"); err == nil {
		t.Error("what was taken away is back")
	}
	if d = good(t, Ask{Sync: true}); d.Drifted() {
		t.Error(became(d))
	}
	if d = good(t, x); became(d) != "own .changes/README.md\nown .github/ISSUE_TEMPLATE/fault.yml\nnew .github/workflows/weekly.yml\nnew CHANGELOG.md" {
		t.Error(became(d)) // init brings back what is gone
	}

	// roads.json decides what the workflow asks
	put(t, "roads.json", `{"module": "github.com/example/x", "scopes": ["repo"], "gates": [{"name": "a", "command": ["sh", "-c", "it's: $x"]}, {"name": "b", "command": ["not-this"]}], "land": ["a"]}`)
	if d = good(t, Ask{Sync: true}); !strings.Contains(became(d), "update .github/workflows/check.yml") || !strings.Contains(get(t, ".github/workflows/check.yml"), `      - run: "sh -c 'it'\\''s: $x'"`+"\n") ||
		strings.Contains(get(t, ".github/workflows/check.yml"), "not-this") {
		t.Errorf("%s\n%s", became(d), get(t, ".github/workflows/check.yml"))
	}
}

// TestNotLost: nothing that no commit has is written over, by whatever name or setting it is out of git's sight.
func TestNotLost(t *testing.T) {
	dir := place(t)
	do(t, dir, "git", "init", "-q")
	put(t, "SECURITY.md", "mine\n")
	put(t, ".github/ISSUE_TEMPLATE/fault.yml", "mine\n")
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "commit", "-qm", "x")
	take := Ask{Module: x.Module, Roads: version, Take: []string{"SECURITY.md"}}
	for _, how := range []string{"assume-unchanged", "skip-worktree"} {
		do(t, dir, "git", "update-index", "--"+how, "SECURITY.md")
		put(t, "SECURITY.md", "mine, and an hour of work\n")
		bad(t, how, take, "SECURITY.md is not committed as it is, and would be lost")
		put(t, "SECURITY.md", "mine\n")
		if must(t, os.Chmod("SECURITY.md", 0o755)); !windows(t, modes) {
			bad(t, how+", what may be done with it", take, "SECURITY.md is not committed as it is, and would be lost")
		}
		must(t, os.Chmod("SECURITY.md", 0o644))
		do(t, dir, "git", "update-index", "--no-"+how, "SECURITY.md")
	}
	put(t, "SECURITY.md", "mine, staged\n")
	do(t, dir, "git", "add", "SECURITY.md")
	put(t, "SECURITY.md", "mine\n")
	bad(t, "staged", take, "SECURITY.md is not committed as it is, and would be lost")
	do(t, dir, "git", "reset", "-q")

	// what stands where roads writes first
	begins := string(first(t, "files/CONTRIBUTING.md")[:10])
	put(t, "empty", "")
	for name, do2 := range map[string]func(string){
		"another's":   func(n string) { put(t, n, "somebody's\n") },
		"a directory": func(n string) { must(t, os.MkdirAll(n+"/x", 0o755)) },
		"a link": func(n string) { // to a text that roads might have begun
			to, err := filepath.Rel(filepath.Dir(n), "empty")
			must(t, err)
			must(t, os.Symlink(to, n))
		},
		"it is tracked": func(n string) { put(t, n, begins); do(t, dir, "git", "add", n) },
	} {
		for _, f := range []string{"CONTRIBUTING.md", written} {
			if name == "it is tracked" && f == written {
				continue
			}
			must(t, os.MkdirAll(filepath.Dir(f), 0o755))
			do2(f + ".roads-new")
			_, ps := Run(".", x, func(Done) {})
			if len(ps) != 1 || !strings.Contains(ps[0].What, f+".roads-new is in the way") {
				t.Errorf("%s: %v", name, ps)
			}
			if _, err := os.Lstat(f + ".roads-new"); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if _, err := os.Stat("roads.json"); err == nil {
				t.Errorf("%s: something is written", name)
			}
			do(t, dir, "git", "reset", "-q")
			must(t, os.RemoveAll(f+".roads-new"))
		}
	}
	put(t, "CONTRIBUTING.md.roads-new", begins) // of a run that was killed
	good(t, x)
	if _, err := os.Stat("CONTRIBUTING.md.roads-new"); err == nil {
		t.Error("it is left")
	}

	// what may be done with a file is its owner's
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "commit", "-qm", "y")
	older(t, "CONTRIBUTING.md", "older\n"+get(t, "CONTRIBUTING.md")[strings.Index(get(t, "CONTRIBUTING.md"), below):])
	must(t, os.Chmod("CONTRIBUTING.md", 0o700))
	must(t, os.Chmod(".githooks/install", 0o600))
	good(t, Ask{Sync: true})
	for f, want := range map[string]os.FileMode{"CONTRIBUTING.md": 0o700, ".githooks/install": 0o711} {
		if st, err := os.Stat(f); err != nil || st.Mode().Perm() != want && !windows(t, modes) || strings.HasPrefix(get(t, f), "older") {
			t.Errorf("%s: %v %v", f, st.Mode(), err)
		}
	}

	// one that was here before roads, and is taken away: sync says so, also once that is committed
	for _, how := range []string{"taken away", "and committed"} {
		os.Remove("SECURITY.md")
		if how != "taken away" {
			do(t, dir, "git", "add", "-A")
			do(t, dir, "git", "commit", "-qm", "z")
		}
		if d := good(t, Ask{Sync: true}); !strings.Contains(became(d), "gone SECURITY.md") {
			t.Errorf("%s: %s", how, became(d))
		}
		if _, err := os.Stat("SECURITY.md"); err == nil {
			t.Errorf("%s: it is back", how)
		}
	}
	if d := good(t, x); !strings.Contains(became(d), "new SECURITY.md") {
		t.Error(became(d))
	}
}

// TestShellsGo: which roads is pinned is asked of Go without what this shell has set for other modules; and what is as it was is not written again.
func TestShellsGo(t *testing.T) {
	dir := place(t)
	put(t, filepath.Join(dir, "..", "other.mod"), "module x\n\ngo 1.27\n")
	t.Setenv("GOWORK", "bad.work") // which Go refuses, whatever is in it
	t.Setenv("GOFLAGS", "")
	good(t, x)
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-modfile="+filepath.Join(dir, "..", "other.mod"))
	must(t, os.RemoveAll("tools"))
	good(t, x)
	t.Setenv("GOFLAGS", "-modcacherw")
	old := time.Unix(1000000000, 0)
	must(t, os.Chtimes(written, old, old))
	good(t, Ask{Sync: true})
	if st, err := os.Stat(written); err != nil || !st.ModTime().Equal(old) {
		t.Errorf("it is written again: %v %v", st.ModTime(), err)
	}
	if os.Getuid() > 0 { // who may read all sees nothing of it
		must(t, os.Chmod("SECURITY.md", 0))
		bad(t, "it cannot be read", Ask{Sync: true}, "SECURITY.md")
	}
}

func first(t *testing.T, name string) []byte {
	t.Helper()
	b, err := files.ReadFile(name)
	must(t, err)
	return b
}

func TestRefuses(t *testing.T) {
	dir := place(t)
	bad(t, "no module", Ask{Roads: version}, "no module is named")
	bad(t, "not GitHub's", Ask{Module: "example.org/x/y", Roads: version}, "example.org/x/y is none")
	bad(t, "not the top", Ask{Module: "github.com/a/b/c", Roads: version}, "github.com/a/b/c is none")
	bad(t, "no name", Ask{Module: "x y", Roads: version}, `"module" is a module path`)
	bad(t, "no version", Ask{Module: x.Module, Roads: "(devel)"}, "which roads is to be pinned is not known: this one is (devel)")
	bad(t, "dirty", Ask{Module: x.Module, Roads: "v0.0.1+dirty"}, "which roads is to be pinned")
	bad(t, "not there", Ask{Module: x.Module, Roads: "v0.0.2"}, "go get -tool github.com/develroads/roads@v0.0.2")
	if all, err := os.ReadDir("."); err != nil || len(all) > 0 {
		t.Errorf("something is written: %v %v", all, err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	bad(t, "home", x, "is your home")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	put(t, "go.mod", "module github.com/example/y\n")
	bad(t, "another module", x, "go.mod says github.com/example/y, and not github.com/example/x")
	must(t, os.Remove("go.mod"))
	good(t, x)
	bad(t, "another module", Ask{Module: "github.com/example/y"}, "roads.json says github.com/example/x, and not github.com/example/y")
	must(t, os.Mkdir("sub", 0o755))
	t.Chdir("sub")
	bad(t, "below the top", Ask{Sync: true}, "is inside a repository, and not its top => cd "+dir)
	t.Chdir(dir)

	s := get(t, written)
	for name, v := range map[string][2]string{
		"a merge's marks": {"<<<<<<< ours\n", "not understood"},
		"twice":           {strings.Repeat("0", 64) + "  SECURITY.md\n", "SECURITY.md is there twice"},
	} {
		put(t, written, s+v[0])
		bad(t, name, Ask{Sync: true}, v[1])
	}
	put(t, written, s)
	must(t, os.Remove("roads.json"))
	bad(t, "no settings", Ask{Sync: true}, "roads.json")
}

// TestLinks: a link leads nothing out of the repository, and is not written through.
func TestLinks(t *testing.T) {
	place(t)
	out := t.TempDir()
	put(t, out+"/SECURITY.md", "elsewhere\n")
	must(t, os.Symlink(out+"/SECURITY.md", "SECURITY.md"))
	d := good(t, x)
	if !strings.Contains(became(d), "own SECURITY.md") || get(t, out+"/SECURITY.md") != "elsewhere\n" {
		t.Error(became(d))
	}
	must(t, os.RemoveAll(".github"))
	must(t, os.Symlink(out, ".github"))
	if _, ps := Run(".", x, func(Done) {}); len(ps) == 0 {
		t.Error("it is written through a link")
	}
	if all, err := os.ReadDir(out); err != nil || len(all) != 1 {
		t.Errorf("%v %v", all, err)
	}
}

// TestKilled: a run that ends at any file is gone on with by the next, and none of roads's own files is taken for the repository's.
func TestKilled(t *testing.T) {
	place(t)
	good(t, x)
	was := get(t, written)
	n := len(good(t, x).Changes)
	for stop := 1; stop <= n; stop += 4 {
		for _, f := range []string{".changes", ".githooks", ".github", "docs", "CONTRIBUTING.md", "SECURITY.md", "CHANGELOG.md", "roads.json", written} {
			must(t, os.RemoveAll(f))
		}
		i := 0
		pause = func(string) {
			if i++; i == stop {
				panic("killed")
			}
		}
		func() {
			defer func() { recover() }()
			Run(".", x, func(Done) {})
		}()
		pause = func(string) {}
		if d := good(t, x); strings.Contains(became(d), "own") || get(t, written) != was {
			t.Errorf("%d: %s", stop, became(d))
		}
	}
}

// TestSameHooks: this repository's own hooks are the ones that roads writes, but for what runs roads, which here is built from its sources.
func TestSameHooks(t *testing.T) {
	for _, f := range []string{"install", "reference-transaction", "commit-msg", "pre-commit"} {
		b, err := files.ReadFile("files/.githooks/" + f)
		must(t, err)
		own := strings.ReplaceAll(get(t, "../../.githooks/"+f), " (moon run :hooks)", "")
		code := func(s string) string {
			return regexp.MustCompile(`(?m)^#[^!].*\n`).ReplaceAllString(strings.ReplaceAll(s, "@REPO@", "develroads/roads"), "")
		}
		if code(own) != code(string(b)) {
			t.Errorf(".githooks/%s is another here", f)
		}
	}
}

// TestPinned: every action is named by its commit, no job may write, and none keeps a cache.
func TestPinned(t *testing.T) {
	uses := regexp.MustCompile(`(?m)^\s*- uses: (.*)$`)
	pin := regexp.MustCompile(`^[\w-]+/[\w-]+@[0-9a-f]{40} # v\d+\.\d+\.\d+$`)
	n := 0
	for _, command := range []string{"go", "moon"} {
		m := maker{conf: config.Config{Gates: []config.Gate{{Name: "a", Command: []string{command}}}, Land: []string{"a"}}}
		_, setup := m.gates()
		for _, f := range []string{"check", "weekly"} {
			b, err := files.ReadFile("files/.github/workflows/" + f + ".yml")
			must(t, err)
			s := strings.ReplaceAll(string(b), "@SETUP@\n", setup)
			for _, u := range uses.FindAllStringSubmatch(s, -1) {
				if n++; !pin.MatchString(u[1]) {
					t.Errorf("%s: %s", f, u[1])
				}
			}
			if !strings.Contains(s, "\npermissions:\n  contents: read\n\n") || strings.Contains(s, "write\n") || strings.Contains(s, "cache: true") || strings.Count(s, "persist-credentials: false") != strings.Count(s, "actions/checkout@") {
				t.Errorf("%s may do more than read", f)
			}
		}
	}
	if n != 12 {
		t.Errorf("%d actions seen", n)
	}
}

// TestWorkflowAsks: GitHub's machine vets and tests in every case, asks for a changeset, and names no module of the repository's owner to a proxy; trunk is not looked at twice.
func TestWorkflowAsks(t *testing.T) {
	for module, names := range map[string]string{"github.com/example/x": "github.com/example/*", "github.com/develroads/x/v2": "github.com/develroads/*"} {
		t.Run(module, func(t *testing.T) {
			place(t)
			good(t, Ask{Module: module, Roads: version})
			runs := regexp.MustCompile(`(?m)^ +- run: (.*)$`)
			for f, want := range map[string]string{"check": "go tool -modfile=tools/roads/go.mod roads changes|go vet ./...|go test -race ./...|go vet ./...|go test ./...", "weekly": "go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./..."} {
				s := get(t, ".github/workflows/"+f+".yml")
				var all []string
				for _, r := range runs.FindAllStringSubmatch(s, -1) {
					all = append(all, r[1])
				}
				if strings.Join(all, "|") != want {
					t.Errorf("%s: %s runs %q", module, f, all)
				}
				if !strings.Contains(s, "\nenv:\n  GOPRIVATE: '"+names+"'\n") {
					t.Errorf("%s: %s names what is private to a proxy:\n%s", module, f, s)
				}
			}
			s := get(t, ".github/workflows/check.yml")
			if !strings.Contains(s, "\n  push:\n    branches: ['land/**'] #") || !strings.Contains(s, "\n  pull_request:\n") || !strings.Contains(s, "\n  workflow_dispatch:") {
				t.Errorf("it is run by something else:\n%s", s)
			}
			if steps := strings.Split(s, "\n  systems:\n"); len(steps) != 2 || strings.Contains(steps[1], "roads changes") || !strings.Contains(steps[0], "fetch-depth: 0 #") {
				t.Errorf("a changeset is asked for once, where all of the history is:\n%s", s)
			}
		})
	}
}

// TestOwn: roads lives by its own files. What it writes elsewhere stands here as it would write it, but for the hooks, which build roads from the sources
// beside them, and for the check, whose jobs are its own: there every action is one of those that roads pins, and nothing may write.
func TestOwn(t *testing.T) {
	own := []string{".changes/README.md", ".githooks/commit-msg", ".githooks/install", ".githooks/pre-commit", ".githooks/roads", ".github/workflows/check.yml"}
	d, ps := Run(top(t), Ask{Sync: true, Dry: true}, func(Done) {})
	if len(ps) > 0 {
		t.Fatalf("%+v", ps)
	}
	var other []string
	for _, c := range d.Changes {
		if c.What != "same" {
			other = append(other, c.File)
		}
	}
	if slices.Sort(other); !slices.Equal(other, own) {
		t.Errorf("another text than roads would write: %q\nand not %q", other, own)
	}
	b, err := files.ReadFile("files/.github/workflows/check.yml")
	must(t, err)
	uses := regexp.MustCompile(`uses: \S+@[0-9a-f]{40} # v\S+`)
	pins := append(uses.FindAllString(string(b), -1), uses.FindAllString(get(t, "setup.go"), -1)...)
	check := get(t, "../../.github/workflows/check.yml")
	if n := strings.Count(check, "uses:"); n == 0 || n != len(uses.FindAllString(check, -1)) {
		t.Error("an action is not pinned by its commit")
	}
	for _, one := range uses.FindAllString(check, -1) {
		if !slices.Contains(pins, one) {
			t.Errorf("not what roads pins: %s", one)
		}
	}
	if on, _, _ := strings.Cut(string(b), "permissions:"); !strings.Contains(check, on[strings.Index(on, "name: check"):]+"permissions:\n  contents: read\n\n") || strings.Count(check, "permissions:") != 1 {
		t.Error("it begins otherwise than the one that roads writes, or may do more")
	}
	if n := strings.Count(check, "actions/checkout@"); n != strings.Count(check, "persist-credentials: false") {
		t.Error("a checkout keeps the token")
	}
	if !strings.Contains(check, "moon run :${{ github.event_name == 'workflow_dispatch' && 'faults-all' || 'faults' }} -- -part ") {
		t.Error("by hand, on trunk, nothing differs from trunk: all faults have to be planted there")
	}
}

// TestForms: GitHub shows no form whose YAML it cannot read, and says so to nobody. No reader of YAML is at hand: what is held is the one trap
// these files have, a mapping between braces, where each part needs its key, and a sign in a value its quotes.
func TestForms(t *testing.T) {
	quoted := regexp.MustCompile(`'[^']*'|"[^"]*"`)
	part := regexp.MustCompile(`^\s*[a-z_]+: [\w. -]+$`)
	n := 0
	for _, f := range []string{"config", "fault", "proposal"} {
		b, err := files.ReadFile("files/.github/ISSUE_TEMPLATE/" + f + ".yml")
		must(t, err)
		for l := range strings.Lines(string(b)) {
			_, in, is := strings.Cut(strings.TrimSpace(quoted.ReplaceAllString(l, "x")), ": {")
			if !is {
				continue
			}
			in, closed := strings.CutSuffix(in, "}")
			for p := range strings.SplitSeq(in, ",") {
				if n++; !closed || !part.MatchString(p) || strings.Count(p, ": ") != 1 {
					t.Errorf("%s: %q in %s", f, p, l)
				}
			}
		}
	}
	if n < 10 {
		t.Errorf("only %d parts were seen", n)
	}
}

// FuzzNoted: what is read back of tools/roads/written is in it, word by word, and a line that is not understood gives nothing at all.
func FuzzNoted(f *testing.F) {
	h := strings.Repeat("0a", 32)
	f.Add([]byte("# roads's\n" + h + "  SECURITY.md\n"))
	f.Add([]byte("<<<<<<< HEAD\n" + h + "  a\r\n" + h + "  a\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		was, wrong := read(b)
		if wrong != "" && was != nil {
			t.Errorf("%q, and still %v", wrong, was)
		}
		for name, hash := range was {
			if !bytes.Contains(b, []byte(hash+"  "+name)) || len(hash) != 64 {
				t.Errorf("%q %q is not there", hash, name)
			}
		}
	})
}

// FuzzParted: a file's two parts are the file, and roads's ends with a line's end where there is a second.
func FuzzParted(f *testing.F) {
	f.Add("a" + below + " -->\nours\n")
	f.Add(below)
	f.Fuzz(func(t *testing.T, s string) {
		ours, theirs := parted(s)
		if ours+theirs != s || theirs != "" && !strings.HasSuffix(ours, "\n") {
			t.Errorf("%q, %q", ours, theirs)
		}
		if again, _ := parted(ours); again != ours {
			t.Errorf("%q is parted again: %q", ours, again)
		}
	})
}

// TestWithout: who cannot have roads is told so and commits all the same; the hooks ask again on another day, and who calls it by hand at once.
func TestWithout(t *testing.T) {
	if windows(t, scripts) {
		t.Skip()
	}
	dir := place(t)
	good(t, x)
	do(t, dir, ".githooks/install")
	do(t, dir, "git", "add", "-A")
	proxy := os.Getenv("GOPROXY")
	t.Setenv("GOMODCACHE", kept(t, t.TempDir()))
	t.Setenv("GOPROXY", "off")
	commit := func(want string) {
		t.Helper()
		out, err := sh(t, dir, "git", "commit", "--allow-empty", "-m", "No form at all.")
		if err != nil || !strings.Contains(out, "no hook checks this commit") || !strings.Contains(out, want) || strings.Count(out, "roads is not") != 1 {
			t.Errorf("%v, wanted %q\n%s", err, want, out)
		}
	}
	commit("disabled by GOPROXY=off")
	commit("asked for today already")
	out, err := sh(t, dir, ".githooks/roads", "changes")
	if exit, is := errors.AsType[*exec.ExitError](err); !is || exit.ExitCode() != 69 || !strings.Contains(out, "roads is not to be had here") || !strings.Contains(out, "GOPROXY=off") {
		t.Errorf("%v\n%s", err, out)
	}
	none, _ := filepath.Glob(".git/roads/bin/*.none")
	if len(none) != 1 {
		t.Fatal(none)
	}
	t.Setenv("GOPROXY", proxy)
	commit("asked for today already")
	old := time.Now().Add(-50 * time.Hour)
	must(t, os.Chtimes(none[0], old, old))
	if out, err := sh(t, dir, "git", "commit", "--allow-empty", "-m", "No form at all."); err == nil || !strings.Contains(out, "no <type>(<scope>)") {
		t.Errorf("another day: %v\n%s", err, out)
	}
	if left, _ := filepath.Glob(".git/roads/bin/*.none"); len(left) > 0 {
		t.Error(left)
	}
}

// TestCannotBuild: only who has no network or no right to roads is let by. Whatever else keeps it from being built stops the commit, in Go's own words,
// and leaves no word that would let the next one by.
func TestCannotBuild(t *testing.T) {
	if windows(t, scripts) {
		t.Skip()
	}
	dir := place(t)
	good(t, x)
	do(t, dir, ".githooks/install")
	do(t, dir, "git", "add", "-A")
	none := func() bool { all, _ := filepath.Glob(".git/roads/bin/*"); return len(all) == 0 }
	commit := func() (string, error) { return sh(t, dir, "git", "commit", "--allow-empty", "-m", "No form at all.") }
	stops := func(name string, words ...string) {
		t.Helper()
		for _, args := range [][]string{{"git", "commit", "--allow-empty", "-m", "No form at all."}, {".githooks/roads", "changes"}} {
			out, err := sh(t, dir, args[0], args[1:]...)
			if exit, is := errors.AsType[*exec.ExitError](err); !is || exit.ExitCode() != 1 || strings.Contains(out, "not to be had") {
				t.Errorf("%s: %v: %v\n%s", name, args, err, out)
			}
			for _, w := range words {
				if !strings.Contains(out, w) {
					t.Errorf("%s: %v: wanted %q\n%s", name, args, w, out)
				}
			}
		}
		if !none() {
			t.Errorf("%s: something is left for the next one", name)
		}
	}

	// Go itself says these
	for name, v := range map[string]struct {
		file, old, new string
		words          []string
	}{
		"a broken go.mod":     {pin, "module ", "modul ", []string{"✗ roads cannot be built here", "errors parsing", "unknown directive: modul"}},
		"another sum":         {"tools/roads/go.sum", self + " " + version + " h1:", self + " " + version + " h1:A", []string{"✗ roads cannot be built here", "checksum mismatch", "SECURITY ERROR"}},
		"a Go that is needed": {pin, "\ngo 1.27", "\ngo 1.99.7 // 1.27", []string{"✗ roads needs Go 1.99.7", "or newer, and go1."}},
	} {
		was := get(t, v.file)
		put(t, v.file, strings.Replace(was, v.old, v.new, 1))
		stops(name, v.words...)
		if name == "a Go that is needed" {
			t.Setenv("GOTOOLCHAIN", "auto") // it would be fetched, and nobody may be asked
			stops(name+", shut", v.words...)
			files := os.Getenv("GOPROXY")
			t.Setenv("GOPROXY", "http://127.0.0.1:9") // this machine, and nobody there
			stops(name+", no network", v.words...)
			t.Setenv("GOPROXY", files)
			t.Setenv("GOTOOLCHAIN", "local")
			stops(name+", local", v.words...)
			if out, _ := commit(); strings.Count(out, "\n") != 2 {
				t.Errorf("more than its line, and that it builds:\n%s", out)
			}
		}
		put(t, v.file, was)
	}

	// and these it would: a program in its place
	real, err := exec.LookPath("go")
	must(t, err)
	at := filepath.Join(t.TempDir(), "bin")
	says := func(script string) {
		t.Helper()
		put(t, at+"/go", "#!/bin/sh\ncase \" $* \" in *\" build \"*) ;; *) exec '"+real+"' \"$@\" ;; esac\n"+script)
		must(t, os.Chmod(at+"/go", 0o755))
	}
	t.Setenv("PATH", at+string(os.PathListSeparator)+os.Getenv("PATH"))
	const wants = "go: " + self + "@v0.1.0: "
	for _, said := range []string{
		"# " + self + "\n../mod/x/main.go:3:1: syntax error: non-declaration statement outside function body",
		"# " + self + "\n../mod/x/main.go:3:1: undefined: timeout\ngo: dial tcp: connection refused",
		"verifying " + self + "@v0.1.0: checksum mismatch\n\tdownloaded: h1:a=\n\tgo.sum:     h1:b=\n\nSECURITY ERROR\nThis download does NOT match an earlier download recorded in go.sum.",
		"go: " + self + "@v0.1.0: Get \"https://proxy.example/x\": dial tcp: connection refused\nverifying x: checksum mismatch",
		"go: writing x: no space left on the disk\ngo: dial tcp: i/o timeout",
		wants + "git fetch -f origin: exit status 128:\n\tfatal: write error: No space left on device\n\tfatal: Could not read from remote repository.",
		wants + "git fetch -f origin: exit status 128:\n\terror: file write error: Disk quota exceeded\n\tfatal: Could not read from remote repository.",
		wants + "git init --bare: exit status 128:\n\tfatal: cannot mkdir x: Read-only file system\nfatal: Could not read from remote repository.",
		wants + "git fetch: exit status 128:\n\terror: Input/output error\n\tfatal: Could not read from remote repository.",
		wants + "git fetch: fork/exec /usr/bin/git: too many open files\ngo: dial tcp: i/o timeout",
		wants + "git fetch: fork/exec /usr/bin/git: Cannot allocate memory\ngo: dial tcp: i/o timeout",
		"go: github.com/develroads/iskra@v0.1.0: reading https://proxy.example/x: 404 Not Found",
		"go: github.com/develroads/iskra@v0.1.0: reading https://proxy.example/x: 410 Gone",
		wants + "reading https://proxy.example/x: 410 Gone\n\tserver response: not found: " + self + "@v0.1.0: invalid version: unknown revision v0.1.0",
		wants + "invalid version: unknown revision v0.1.0\ngo: dial tcp: i/o timeout",
		wants + "invalid version: unknown revision v0.1.0",
		"go: missing go.sum entry for module providing package " + self,
		"open /x: permission denied",
		"",
	} {
		says("cat >&2 <<'.'\n" + said + "\n.\nexit 1\n")
		last := said[strings.LastIndexByte(said, '\n')+1:]
		stops(said, "✗ roads cannot be built here", last)
	}
	for _, said := range []string{
		wants + "Get \"https://proxy.example/x\": dial tcp: lookup proxy.example: no such host",
		wants + "invalid version: git ls-remote -q https://github.com/develroads/roads in /x: exit status 128:\n\tfatal: could not read Username for 'https://github.com': terminal prompts disabled",
		wants + "git ls-remote -q origin: exit status 128:\n\tfatal: unable to access 'https://github.com/develroads/roads/': Could not resolve host: github.com",
		wants + "git ls-remote -q origin: exit status 128:\n\tremote: Repository not found.",
		wants + "git ls-remote -q origin: exit status 128:\n\tgit@github.com: Permission denied (publickey).",
		wants + "git ls-remote -q origin: exit status 128:\n\tERROR: Repository not found.\n\tfatal: Could not read from remote repository.",
		wants + "reading https://proxy.example/x: 404 Not Found\n\tserver response: not found: git ls-remote: exit status 128:\n\tfatal: could not read Username for 'https://github.com': terminal prompts disabled",
	} {
		says("cat >&2 <<'.'\ngo: downloading " + self + " v0.1.0\n" + said + "\n.\nexit 1\n")
		out, err := commit()
		if first, _, _ := strings.Cut(said, "\n"); err != nil || !strings.Contains(out, "no hook checks this commit") || !strings.Contains(out, "  ("+first) || none() {
			t.Errorf("%s: %v\n%s", said, err, out)
		}
		// GitHub does not tell a stranger which it is, so neither do we
		if two := strings.Contains(out, "is private and not yours to read, or tools/roads/go.mod names one that is not there"); two != (strings.Contains(strings.ToLower(said), "repository not found") || strings.Contains(said, "Username")) {
			t.Errorf("%s: which of the two it may be: %v\n%s", said, two, out)
		}
		must(t, os.RemoveAll(".git/roads"))
	}

	// a shim with no Go behind it
	put(t, at+"/go", "#!/bin/sh\necho no version is set >&2\nexit 1\n")
	if out, err := commit(); err != nil || !strings.Contains(out, "no go on PATH to build it with") {
		t.Errorf("a shim: %v\n%s", err, out)
	}

	put(t, at+"/go", "#!/bin/sh\n[ \"$PWD\" = / ] && exit\necho 1.99 cannot be resolved >&2\nexit 1\n") // it has one, and not for here
	stops("a shim that has another", "✗ roads cannot be built here", "1.99 cannot be resolved")

	// a build that is still going, or was killed, is no word that roads is not to be had
	says("ls '" + dir + "/.git/roads/bin' | grep none >'" + dir + "/seen'\nkill -9 $PPID\n")
	if out, err := commit(); err == nil || get(t, "seen") != "" {
		t.Errorf("%v\n%s%s", err, out, get(t, "seen"))
	}
	says("exec '" + real + "' \"$@\"\n")
	if out, err := commit(); err == nil || !strings.Contains(out, "no <type>(<scope>)") {
		t.Errorf("after one that was killed: %v\n%s", err, out)
	}
}

// TestAsks: init, and the hook that builds roads, ask whom GOPROXY names, and say so before they do; they ask for roads and what it needs and for nothing of
// the repository's own; and what GOPRIVATE names no proxy and no checksum log is told, be it roads itself.
func TestAsks(t *testing.T) {
	dir := place(t)
	files := os.Getenv("GOPROXY")
	good(t, x)
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "commit", "-qm", "chore: begin")
	var mu sync.Mutex
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked += q.URL.Path + "\n"
		http.NotFound(w, q)
	}))
	defer srv.Close()
	names := func() string { // since it was asked last
		mu.Lock()
		defer mu.Unlock()
		defer func() { asked = "" }()
		return asked
	}
	log := "sum.golang.org " + srv.URL // that log's key, asked for here
	for _, v := range []struct {
		proxy, private, log string
		good, asks          bool
	}{
		{files, "", "off", true, false},
		{srv.URL + "," + files, "", "off", true, true},
		{srv.URL + "," + files, "github.com/example/*", "off", true, true},
		{files, "", log, false, true},
		{files, "the log alone: github.com/develroads/*", log, true, false},
		{srv.URL + "," + files, "github.com/develroads/*", log, false, false}, // git is asked, which may ask nobody here
		{"off," + srv.URL, "", log, false, false},
	} {
		name := v.proxy + " " + v.private + " " + v.log
		t.Setenv("GOPROXY", v.proxy)
		past, unnoted := v.private, v.private
		if to, is := strings.CutPrefix(v.private, "the log alone: "); is {
			past, unnoted = "none", to
		}
		t.Setenv("GOPRIVATE", unnoted)
		t.Setenv("GONOPROXY", past) // these two have the last word, and place has set them
		t.Setenv("GONOSUMDB", unnoted)
		t.Setenv("GOSUMDB", v.log)
		for _, by := range []string{"init", "the hook"} {
			if by == "the hook" && windows(t, scripts) {
				continue
			}
			t.Setenv("GOMODCACHE", kept(t, t.TempDir()))
			must(t, os.RemoveAll(".git/roads"))
			names()
			var out string
			passed, asks := v.good, v.asks
			if by == "init" {
				must(t, os.RemoveAll("tools/roads"))
				var said strings.Builder
				ask := x
				ask.Say = &said
				_, ps := Run(".", ask, func(Done) {})
				if out = said.String(); (len(ps) == 0) != passed || strings.Count(out, "\n") != 1 {
					t.Errorf("init, %s: %s%+v", name, out, ps)
				}
				do(t, dir, "git", "checkout", "-q", "--", "tools/roads")
			} else {
				if v.log != "off" && v.private == "" && v.proxy == files { // go.sum has the sums: the log is not asked
					passed, asks = true, false
				}
				var err error
				if out, err = sh(t, dir, ".githooks/roads", "changes"); (err == nil) != passed || strings.Index(out, "as GOPROXY says") > strings.Index(out+"✗", "✗") {
					t.Errorf("the hook, %s: %v\n%s", name, err, out)
				}
			}
			if !strings.Contains(out, "as GOPROXY says") {
				t.Errorf("%s, %s: whom it asks is not said:\n%s", by, name, out)
			}
			if all := names(); (all != "") != asks || strings.Contains(all, "example") {
				t.Errorf("%s, %s: asked:\n%s", by, name, all)
			}
		}
	}
}

// TestWhichRepository: .githooks/roads is for the repository where one stands, also in a directory of it; from outside of any, for its own.
func TestWhichRepository(t *testing.T) {
	if windows(t, scripts) {
		t.Skip()
	}
	dir := place(t)
	good(t, x)
	do(t, dir, "git", "add", "-A")
	do(t, dir, "git", "commit", "-qm", "chore: begin")
	other := t.TempDir()
	do(t, dir, "git", "init", "-q", other)
	bare := t.TempDir()
	do(t, dir, "git", "init", "-q", "--bare", bare)
	must(t, os.Mkdir(other+"/deep", 0o755))
	must(t, os.WriteFile(other+"/README.md", []byte("[a](gone.md)\n"), 0o644))
	for at, want := range map[string]string{other: "README.md:1: a dead link", other + "/deep": "README.md:1: a dead link", t.TempDir(): "nothing wrong", dir: "nothing wrong", dir + "/docs": "nothing wrong",
		dir + "/.git": "a .git directory are none", other + "/.git/refs": "a .git directory are none", bare: "a bare repository"} {
		if out, _ := sh(t, dir, "sh", "-c", "cd '"+at+"' && '"+dir+"/.githooks/roads' docs"); !strings.Contains(out, want) {
			t.Errorf("%s: wanted %q\n%s", at, want, out)
		}
	}
}
