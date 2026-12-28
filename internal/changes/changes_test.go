package changes

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

const empty = "# Changelog\n\nWords.\n\n## [Unreleased]\n"

func put(t *testing.T, root, name, s string) {
	t.Helper()
	p := filepath.Join(root, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// of is a repository at root, all of it the library.
func of(root string) Repo {
	return Repo{Root: root, Module: "github.com/develroads/iskra", Library: []string{"."}}
}

const repo = "https://github.com/develroads/iskra"

func get(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestReleases: three releases after one another, from the files alone: versions, sections, links, notes, and no changeset left.
func TestReleases(t *testing.T) {
	root := t.TempDir()
	put(t, root, logName, empty)
	put(t, root, ".changes/README.md", "stays")
	put(t, root, ".changes/release.md", "The first.\n\n### Added\n\n- All of it.\n")
	do := func(want, day string) {
		t.Helper()
		if _, err := of(root).Prepare(want, day); err != nil {
			t.Fatal(err)
		}
		if left, _ := filepath.Glob(filepath.Join(root, dir, "*")); len(left) != 1 {
			t.Fatalf("left: %v", left)
		}
	}
	do("", "2026-01-01")
	if _, err := of(root).Add("fixed", false, "A bug: gone.\nMore of it.\n\nAnd more."); err != nil {
		t.Fatal(err)
	}
	do("", "2026-01-02")
	of(root).Add("fixed", false, "Later.")
	of(root).Add("changed", false, "Small.")
	of(root).Add("changed", true, "`F` takes two.")
	of(root).Add("none", false, "nobody sees this")
	do("", "2026-01-03")
	want := `# Changelog

Words.

## [Unreleased]

` + noneYet + `

## [0.2.0] - 2026-01-03

### Changed

- **Breaking:** ` + "`F`" + ` takes two.
- Small.

### Fixed

- Later.

## [0.1.1] - 2026-01-02

### Fixed

- A bug: gone.
  More of it.

  And more.

## [0.1.0] - 2026-01-01

The first.

### Added

- All of it.

[Unreleased]: ` + repo + `/compare/v0.2.0...trunk
[0.2.0]: ` + repo + `/compare/v0.1.1...v0.2.0
[0.1.1]: ` + repo + `/compare/v0.1.0...v0.1.1
[0.1.0]: ` + repo + `/releases/tag/v0.1.0
`
	log := get(t, root, logName)
	if log != want {
		t.Errorf("got\n%s\nwant\n%s", log, want)
	}
	for v, want := range map[Version]string{{0, 1, 0}: "The first.\n\n### Added\n\n- All of it.\n",
		{0, 2, 0}: "### Changed\n\n- **Breaking:** `F` takes two.\n- Small.\n\n### Fixed\n\n- Later.\n"} {
		if s, err := Notes(log, v); err != nil || s != want {
			t.Errorf("notes of %s: %q, %v", v, s, err)
		}
	}
	if v, ok, err := Previous(log, Version{0, 2, 0}); v != (Version{0, 1, 1}) || !ok || err != nil {
		t.Errorf("before 0.2.0: %s, %v, %v", v, ok, err)
	}
	if _, _, err := Previous(log, Version{0, 1, 1}); err == nil {
		t.Error("0.1.1 is taken for the newest")
	}
	if _, ok, err := Previous(empty+"\n## [0.1.0] - 2026-01-01\n", Version{0, 1, 0}); ok || err != nil {
		t.Error("before the first there is one")
	}
	if _, err := Notes(log, Version{9, 0, 0}); err == nil {
		t.Error("notes of a version that is not there")
	}
	if _, err := of(root).Prepare("", "2026-01-04"); err == nil {
		t.Error("a release of nothing")
	}
	if get(t, root, logName) != log {
		t.Error("a refused release changed the log")
	}
}

// TestLogKept: a withdrawn release still counts, and nothing written by hand is lost without a word.
func TestLogKept(t *testing.T) {
	const old = "## [0.1.0] - 2026-01-01\n\nx\n"
	log := empty + "\n## [0.1.1] - 2026-01-02 [YANKED]\n\nbad\n\n" + old
	if v, _ := Last(log); v != (Version{0, 1, 1}) {
		t.Errorf("the last is %s", v)
	}
	out, err := of("").insert(log, Version{0, 1, 2}, "## [0.1.2] - 2026-01-03\n")
	if err != nil || !strings.Contains(out, "[YANKED]\n\nbad\n\n"+old) {
		t.Errorf("%v\n%s", err, out)
	}
	for _, log := range []string{empty + "\nBy hand.\n\n" + old, empty + "\n## 0.1.1\n\n" + old, old + "\n" + empty, "# Changelog\n"} {
		if out, err := of("").insert(log, Version{0, 1, 2}, "## [0.1.2] - 2026-01-03\n"); err == nil {
			t.Errorf("taken:\n%s\nas\n%s", log, out)
		}
	}
}

func TestNext(t *testing.T) {
	c := func(kind string, breaking bool) Change { return Change{Kind: kind, Breaking: breaking} }
	for _, v := range []struct {
		from string
		all  []Change
		want string
	}{
		{"0.3.4", []Change{c("fixed", false), c("none", false)}, "0.3.5"}, {"0.3.4", []Change{c("security", false)}, "0.3.5"},
		{"0.3.4", []Change{c("fixed", false), c("added", false)}, "0.4.0"}, {"0.3.4", []Change{c("fixed", true)}, "0.4.0"},
		{"0.3.4", []Change{c("deprecated", false)}, "0.4.0"}, {"1.3.4", []Change{c("deprecated", false)}, "1.4.0"},
		{"1.3.4", []Change{c("changed", false)}, "1.3.5"}, {"1.3.4", []Change{c("changed", true)}, ""}, {"1.3.4", []Change{c("removed", true)}, ""},
		{"0.3.4", []Change{c("none", false)}, ""}, {"0.3.4", nil, ""},
	} {
		from, _ := ParseVersion(v.from)
		got, err := of("").next(from, true, v.all)
		if (err != nil) != (v.want == "") || err == nil && got.String() != v.want {
			t.Errorf("after %s with %v: %s, %v; want %q", v.from, v.all, got, err, v.want)
		}
	}
}

// TestVersionAsked: a version that is asked for may be higher than what the changesets need, not lower.
func TestVersionAsked(t *testing.T) {
	root := t.TempDir()
	put(t, root, logName, empty+"\n## [0.3.0] - 2026-01-01\n")
	of(root).Add("added", false, "x")
	for want, ok := range map[string]bool{"": true, "v0.4.0": true, "0.5.0": false, "v1.0.0": true, "v0.3.1": false, "v0.3.0": false, "v2.0.0": false, "v0.4.1": false, "v0.6.0": false, "v1.1.0": false, "v0.4": false, "v0.4.0-rc.1": false, "v00.4.0": false} {
		if _, _, _, err := of(root).Next(want, "2026-01-02"); (err == nil) != ok {
			t.Errorf("%q: %v", want, err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, s := range []string{"", "words", "---\nkind: added\n---\n", "---\nkind: new\n---\nx", "---\nbreaking: true\n---\nx", "---\nkind: added\nbreaking: yes\n---\nx",
		"---\nkind: added\nkind: fixed\n---\nx", "---\nkind: none\nbreaking: true\n---\nx", "---\nkind: added\nwho: me\n---\nx", "---\nkind: added\n---\nx\n## [9.9.9] - 2026-01-01",
		"---\nkind: added\n---\nsee [it](../docs/guide.md)", "---\nkind: added\n---\nx\x1b[31m", "---\nkind: added\n---\nx\x00", "---\nkind: added\n---\nx\xff", "---\nkind: added\n---\nx\u202e"} {
		if _, err := parse("f", s); err == nil {
			t.Errorf("taken: %q", s)
		}
	}
	if c, err := parse("f", "---\r\nkind: added\r\n---\r\n\r\nx\r\n"); err != nil || c.Text != "x" {
		t.Errorf("CRLF: %q, %v", c.Text, err)
	}
	root := t.TempDir()
	put(t, root, ".changes/x.txt", "---\nkind: added\n---\nx")
	if _, _, err := of(root).Load(); err == nil {
		t.Error("a file that is no .md was passed over")
	}
	os.Remove(filepath.Join(root, ".changes/x.txt"))
	for _, s := range []string{"a\x1b[31m", "a\n## [9.9.9] - 2026-01-01", "see [it](../docs/guide.md)"} {
		put(t, root, ".changes/release.md", s)
		if _, _, err := of(root).Load(); err == nil {
			t.Errorf("the release's own words: %q", s)
		}
	}
	first, err := of(root).Add("fixed", false, "One thing.")
	if err != nil {
		t.Fatal(err)
	}
	if second, err := of(root).Add("fixed", false, "One thing?"); err != nil || second == first || !strings.Contains(get(t, root, first), "One thing.") {
		t.Errorf("%s was written over: %s, %v", first, second, err)
	}
}

// repository is an empty one, with a git that no setting of this machine reaches.
func repository(t *testing.T) (root string, do func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	alone.Free(t)
	root = t.TempDir()
	do = func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	do("init", "-q", "-b", "trunk")
	return root, do
}

// TestCheck: in a real repository, the library's files want a changeset, committed or not; tests, tools and papers want none.
func TestCheck(t *testing.T) {
	root, do := repository(t)
	want := func(ok bool, what string) {
		t.Helper()
		if s, err := of(root).Check("trunk"); err != nil || (len(s.Missing) == 0) != ok {
			t.Errorf("%s: %v, %v", what, s.Missing, err)
		}
	}
	put(t, root, "a.go", "package a")
	put(t, root, ".changes/old.md", "---\nkind: fixed\n---\nx\n")
	do("add", "-A")
	do("commit", "-qm", "1")
	want(true, "trunk itself")
	do("checkout", "-qb", "step")
	for _, f := range []string{"a_test.go", "tools/x.go", "ui/testdata/p/main.go", "README.md"} {
		put(t, root, f, "x")
	}
	want(true, "tests, tools, a paper")
	put(t, root, "ui/b.go", "package ui")
	want(false, "a new file of the library")
	do("add", "-A")
	do("commit", "-qm", "2")
	want(false, "the same, committed")
	os.Remove(filepath.Join(root, ".changes/old.md"))
	want(false, "another's changeset taken away is none")
	put(t, root, ".changes/old.md", "---\nkind: fixed\n---\nxy\n")
	want(false, "another's changeset edited is none")
	do("update-ref", "refs/remotes/origin/trunk", "trunk")
	do("checkout", "-qb", "upstream", "trunk")
	put(t, root, "u.go", "package a")
	put(t, root, ".changes/theirs.md", "---\nkind: fixed\n---\nx\n")
	do("add", "u.go", ".changes/theirs.md")
	do("commit", "-qm", "theirs")
	do("update-ref", "refs/remotes/origin/trunk", "upstream")
	put(t, root, "a.go", "package a // mine")
	want(false, "theirs, on origin's trunk and not yet on this one, is not mine")
	do("checkout", "-q", "a.go")
	do("checkout", "-q", "step")
	if _, err := of(root).Add("none", false, "no one sees it"); err != nil {
		t.Fatal(err)
	}
	want(true, "with a changeset")
	do("add", ".changes")
	do("commit", "-qm", "3")
	want(true, "with a changeset, committed")
	if _, err := of(root).Check("nowhere"); err == nil {
		t.Error("a base that is not there passed")
	}
}

// TestBreaks: only a changeset that is new here, is in the commit, and says that it breaks, tells of a break.
func TestBreaks(t *testing.T) {
	root, do := repository(t)
	const breaks = "---\nkind: changed\nbreaking: true\n---\n\nWords enough to be known again by git, wherever they are moved.\n"
	put(t, root, ".changes/old.md", breaks)
	do("add", ".")
	do("commit", "-qm", "1")
	do("checkout", "-qb", "step")
	want := func(ok bool, what string) {
		t.Helper()
		if got, err := of(root).Breaks("trunk"); err != nil || got != ok {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	want(false, "another's, from before")
	do("mv", ".changes/old.md", ".changes/other.md")
	want(false, "another's, renamed")
	if s, err := of(root).Check("trunk"); err != nil || len(s.Missing) > 0 {
		t.Error(s, err)
	}
	put(t, root, "a.go", "package a")
	do("add", "a.go")
	if s, err := of(root).Check("trunk"); err != nil || len(s.Missing) != 1 {
		t.Errorf("another's, renamed, is taken for a new one: %v, %v", s, err)
	}
	put(t, root, ".changes/new.md", "---\nkind: changed\n---\nx\n")
	do("add", ".")
	want(false, "one that breaks nothing")
	put(t, root, ".changes/new.md", "---\nkind: removed\n---\nx\n")
	want(false, "what the checkout alone says")
	put(t, root, ".changes/š gone.md", "---\nkind: removed\n---\nx\n")
	want(false, "one git does not know")
	do("add", ".changes/š gone.md")
	want(true, "what is removed breaks")
	os.Remove(filepath.Join(root, ".changes/š gone.md"))
	want(true, "it is in the commit, and gone from the checkout")
	put(t, root, ".changes/x.txt", "---\nkind: removed\n---\nunlike\n")
	put(t, root, ".changes/README.md", "---\nkind: removed\n---\nunlike any other\n")
	put(t, root, ".changes/release.md", "words")
	put(t, root, ".changes/bad.md", "x")
	do("rm", "-qf", ".changes/š gone.md")
	do("add", ".changes/README.md", ".changes/release.md", ".changes/x.txt")
	want(false, "neither the README nor the release's words are a changeset")
	do("add", ".changes/bad.md")
	if _, err := of(root).Breaks("trunk"); err == nil {
		t.Error("one that cannot be read passed")
	}
}

// TestNoSet: a README and the release's own words are no changeset for a library that changed.
func TestNoSet(t *testing.T) {
	root, do := repository(t)
	put(t, root, "README.md", "x")
	do("add", ".")
	do("commit", "-qm", "1")
	do("checkout", "-qb", "step")
	put(t, root, "š a.go", "package a")
	put(t, root, ".changes/README.md", "x")
	put(t, root, ".changes/release.md", "x")
	if s, err := of(root).Check("trunk"); err != nil || !slices.Equal(s.Missing, []string{"š a.go"}) {
		t.Errorf("%q, %v", s.Missing, err)
	}
}

// TestUnused: a path of the library that holds none of its files would ask for nothing, for ever.
func TestUnused(t *testing.T) {
	root, _ := repository(t)
	put(t, root, "a.go", "package a")
	put(t, root, "docs/x.md", "x")
	put(t, root, "go.mod", "x")
	put(t, root, "ui/b.go", "package ui")
	r := of(root)
	r.Library = []string{"ui", "iu", "docs", "*.go", "go.mod"}
	if _, err := r.Check("trunk"); err == nil {
		t.Error("no trunk, and it passed")
	}
	if s, _ := r.Check("trunk"); !slices.Equal(s.Unused, []string{"iu", "docs", "go.mod"}) {
		t.Errorf("%q", s.Unused)
	}
	bare, _ := repository(t)
	if s, _ := (Repo{Root: bare, Library: []string{"."}}).Check("trunk"); len(s.Unused) > 0 {
		t.Error("a repository that has no Go yet is refused for it")
	}
}

// TestLibrary: whose change asks for a changeset, by the paths of roads.json.
func TestLibrary(t *testing.T) {
	for _, v := range []struct {
		paths, file string
		want        bool
	}{
		{".", "a.go", true}, {".", "ui/b.go", true}, {".", "a_test.go", false}, {".", "tools/x.go", false}, {".", "ui/testdata/m.go", false}, {".", "README.md", false},
		{"ui", "ui/b.go", true}, {"ui", "ui/deep/b.go", true}, {"ui", "uix/b.go", false}, {"ui", "a.go", false}, {"ui", "go.mod", true},
		{"*.go", "a.go", true}, {"*.go", "oracle/o.go", false}, {"*.go ui", "ui/b.go", true},
	} {
		if got := (Repo{Library: strings.Fields(v.paths)}).IsLibrary(v.file); got != v.want {
			t.Errorf("%s with %s: %v", v.file, v.paths, got)
		}
	}
}

// TestIskrasLog: the sentence iskra's own tool wrote under Unreleased is ours to take away; anything more is not.
func TestIskrasLog(t *testing.T) {
	was := "What is not released yet is in [.changes](.changes), a file a change; `moon run iskra:release-status` shows it as one."
	if _, err := of("").insert(empty+"\n"+was+"\n", Version{0, 1, 0}, "## [0.1.0] - 2026-01-01\n"); err != nil {
		t.Error(err)
	}
	if _, err := of("").insert(empty+"\n"+was+"\nAnd by hand.\n", Version{0, 1, 0}, "## [0.1.0] - 2026-01-01\n"); err == nil {
		t.Error("words by hand were lost")
	}
}

// FuzzParse: a changeset that is taken prints as one entry of the changelog, and never ends the section it stands in.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"---\nkind: added\n---\nx", "---\r\nkind: removed\r\nbreaking: false\r\n---\r\n\r\na\r\n\r\nb", "---\nkind: fixed\n---\n[a](https://b)\n## x", "---\n---\n", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := parse("f", s)
		if err != nil {
			return
		}
		sec := section(Version{1, 2, 3}, "2026-01-02", "", []Change{c})
		if n := len(headRE.FindAllString(sec, -1)); n != 1 {
			t.Errorf("%d headings:\n%s", n, sec)
		}
		if c.Kind == "removed" && !c.Breaking {
			t.Error("what is removed breaks")
		}
	})
}
