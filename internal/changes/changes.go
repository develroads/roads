// Package changes keeps the changesets of .changes/, a file a change, and makes a release's section of CHANGELOG.md from them.
// It was iskra's tools/cmd/changes.
package changes

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/text"
)

const (
	dir       = ".changes"
	introName = "release.md" // the release's own words above its lists: optional
	logName   = "CHANGELOG.md"
	noneYet   = "What is not released yet is in [.changes](.changes), a file a change."
)

// Source is this file: what roads remembers as passed was passed by these rules.
//
//go:embed changes.go
var Source string

// Repo is a repository, as its roads.json tells of it.
type Repo struct {
	Root    string
	Module  string   // its home is https://Module
	Library []string // directories, or patterns of path.Match: "." is all of it
}

func (r Repo) url() string { return "https://" + r.Module }

// Kinds are the sections of Keep a Changelog, in the order they are printed.
var Kinds = []string{"added", "changed", "deprecated", "removed", "fixed", "security"}

// Change is a changeset, read.
type Change struct {
	File, Kind, Text string
	Breaking         bool
}

// Version is a released version, or one to be.
type Version [3]int

// String is X.Y.Z, without the v of its tag.
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

var versionRE = regexp.MustCompile(`^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$`)

// ParseVersion reads vX.Y.Z; the v may be missing.
func ParseVersion(s string) (v Version, err error) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return v, fmt.Errorf("%q is no version: vX.Y.Z", s)
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, nil
}

// parse reads a changeset: lines "key: value" between two lines of ---, then its text.
func parse(file, s string) (Change, error) {
	c := Change{File: file}
	bad := func(f string, a ...any) (Change, error) {
		return c, fmt.Errorf("%s: %s", file, fmt.Sprintf(f, a...))
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if at, r, found := text.Hidden(s); found {
		return bad("line %d has a character nobody can see, or bytes that are not UTF-8: %U", 1+strings.Count(s[:at], "\n"), r)
	}
	head, ok := strings.CutPrefix(s, "---\n")
	head, body, ok2 := strings.Cut(head, "\n---\n")
	if !ok || !ok2 {
		return bad("it begins with ---, kind: KIND, ---")
	}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(head, "\n") {
		k, v, _ := strings.Cut(line, ":")
		v = strings.TrimSpace(v)
		if seen[k] {
			return bad("%s is there twice", k)
		}
		seen[k] = true
		switch k {
		case "kind":
			if v != "none" && !slices.Contains(Kinds, v) {
				return bad("kind %q is none of %s, none", v, strings.Join(Kinds, ", "))
			}
			c.Kind = v
		case "breaking":
			if v != "true" && v != "false" {
				return bad("breaking is true or false, not %q", v)
			}
			c.Breaking = v == "true"
		default:
			return bad("%q is neither kind nor breaking", line)
		}
	}
	c.Text = strings.TrimSpace(body)
	switch {
	case c.Kind == "":
		return bad("it has no kind")
	case c.Text == "":
		return bad("it says nothing")
	case c.Kind == "none" && c.Breaking:
		return bad("what breaks is told: kind none cannot be breaking")
	}
	if c.Kind == "removed" {
		c.Breaking = true
	}
	return c, errors.Join(noHeads(file, c.Text, "#"), noLinks(file, c.Text))
}

// noHeads refuses a line that would end the section the text is printed in.
func noHeads(file, text string, heads ...string) error {
	for line := range strings.SplitSeq(text, "\n") {
		for _, h := range heads {
			if strings.HasPrefix(line, h) {
				return fmt.Errorf("%s: a line may not begin with %q: %q", file, h, line)
			}
		}
	}
	return nil
}

var linkTo = regexp.MustCompile(`\]\(([^)]*)\)`)

// noLinks refuses a link that is good here alone: the text is read in the changelog, in the tag and on the release's page.
func noLinks(file, text string) error {
	for _, m := range linkTo.FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(m[1], "https://") {
			return fmt.Errorf("%s: %q leads nowhere from the release's page: a whole https address, or the path between backticks", file, m[1])
		}
	}
	return nil
}

// Load reads them all, by name, and the release's own words. The error joins what is wrong with each.
func (r Repo) Load() (all []Change, intro string, err error) {
	files, err := os.ReadDir(filepath.Join(r.Root, dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	var errs []error
	for _, f := range files {
		if f.Name() == "README.md" {
			continue
		}
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
			errs = append(errs, fmt.Errorf("%s/%s: only .md files belong here", dir, f.Name()))
			continue
		}
		b, err := os.ReadFile(filepath.Join(r.Root, dir, f.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if f.Name() == introName {
			intro = strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
			if _, r, found := text.Hidden(intro); found {
				errs = append(errs, fmt.Errorf("%s/%s: a character nobody can see, or bytes that are not UTF-8: %U", dir, introName, r))
			}
			errs = append(errs, noHeads(dir+"/"+introName, intro, "# ", "## ", "["), noLinks(dir+"/"+introName, intro))
			continue
		}
		c, err := parse(dir+"/"+f.Name(), string(b))
		errs = append(errs, err)
		all = append(all, c)
	}
	return all, intro, errors.Join(errs...)
}

var sectionRE = regexp.MustCompile(`(?m)^## \[(\d+\.\d+\.\d+)\] - \d{4}-\d\d-\d\d(?: \[YANKED\])?$`)

// headRE is any heading of the sections' kind: one that is not a section's is a fault, never passed over.
var headRE = regexp.MustCompile(`(?m)^##(?:[^#].*)?$`)

// Last is the newest release the changelog tells of.
func Last(log string) (v Version, ok bool) {
	m := sectionRE.FindStringSubmatch(log)
	if m == nil {
		return v, false
	}
	v, err := ParseVersion(m[1])
	return v, err == nil
}

// Previous is the release before v in the changelog, if there is one; v has to be the newest.
func Previous(log string, v Version) (old Version, ok bool, err error) {
	m := sectionRE.FindAllStringSubmatch(log, 2)
	if len(m) == 0 || m[0][1] != v.String() {
		return old, false, fmt.Errorf("v%s is not the newest release of %s", v, logName)
	}
	if len(m) == 1 {
		return old, false, nil
	}
	old, err = ParseVersion(m[1][1])
	return old, err == nil, err
}

// Succeeds is whether v may be the release after prev, nil: the first. It is the next patch, the next minor, or v1.0.0 after a v0.
func Succeeds(prev *Version, v Version) bool {
	var p Version
	if prev != nil {
		p = *prev
	}
	return prev != nil && v == Version{p[0], p[1], p[2] + 1} || v == Version{p[0], p[1] + 1, 0} || p[0] == 0 && v == Version{1, 0, 0}
}

var majorRE = regexp.MustCompile(`/v\d+$`)

// next is the version after v that semantic versioning asks for. Before 1.0.0 what breaks is a minor, as what is added.
func (r Repo) next(v Version, released bool, all []Change) (Version, error) {
	if majorRE.MatchString(r.Module) {
		return v, fmt.Errorf("roads cannot release a second major version yet, and %s is one", r.Module)
	}
	if !released {
		return Version{0, 1, 0}, nil
	}
	breaks, minor, patch := false, false, false
	for _, c := range all {
		switch {
		case c.Kind == "none":
		case c.Breaking:
			breaks = true
		case c.Kind == "added" || c.Kind == "deprecated":
			minor = true
		default:
			patch = true
		}
	}
	switch {
	case breaks && v[0] > 0:
		return v, fmt.Errorf("a change breaks the API of v%s: Go wants a new module path, %s/v%d, and a maintainer's word", v, r.Module, v[0]+1)
	case breaks || minor:
		return Version{v[0], v[1] + 1, 0}, nil
	case patch:
		return Version{v[0], v[1], v[2] + 1}, nil
	}
	return v, errors.New("nothing to release: no changeset says more than none")
}

// section is the changelog's text for v.
func section(v Version, date, intro string, all []Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## [%s] - %s\n", v, date)
	if intro != "" {
		b.WriteString("\n" + intro + "\n")
	}
	for _, kind := range Kinds {
		first := true
		for _, breaking := range []bool{true, false} {
			for _, c := range all {
				if c.Kind != kind || c.Breaking != breaking {
					continue
				}
				if first {
					fmt.Fprintf(&b, "\n### %s%s\n\n", strings.ToUpper(kind[:1]), kind[1:])
					first = false
				}
				text := strings.ReplaceAll(c.Text, "\n", "\n  ")
				text = strings.ReplaceAll(text, "\n  \n", "\n\n")
				if breaking {
					text = "**Breaking:** " + text
				}
				b.WriteString("- " + text + "\n")
			}
		}
	}
	return b.String()
}

var linkRE = regexp.MustCompile(`(?m)^\[(Unreleased|\d+\.\d+\.\d+)\]: .*\n?`)

// isNoneYet is whether what stands under Unreleased is our own sentence, or the longer one that iskra's tool wrote.
func isNoneYet(s string) bool {
	return strings.HasPrefix(s, strings.TrimSuffix(noneYet, ".")) && !strings.Contains(s, "\n")
}

// insert puts v's section under Unreleased, and its link among those at the end.
func (r Repo) insert(log string, v Version, sec string) (string, error) {
	links := linkRE.FindAllString(log, -1)
	log = strings.TrimSpace(linkRE.ReplaceAllString(log, "")) + "\n"
	i := strings.Index(log, "## [Unreleased]\n")
	if i < 0 {
		return "", errors.New(logName + ": no line ## [Unreleased]")
	}
	for _, h := range headRE.FindAllString(log, -1) {
		if h != "## [Unreleased]" && !sectionRE.MatchString(h) {
			return "", fmt.Errorf("%s: %q is no release: ## [X.Y.Z] - YYYY-MM-DD", logName, h)
		}
	}
	old, released := Last(log)
	under, rest := log[i+len("## [Unreleased]\n"):], ""
	if m := sectionRE.FindStringIndex(log); m != nil {
		if m[0] < i {
			return "", errors.New(logName + ": Unreleased is not above the releases")
		}
		under, rest = log[i+len("## [Unreleased]\n"):m[0]], "\n"+log[m[0]:]
	}
	if u := strings.TrimSpace(under); u != "" && !isNoneYet(u) {
		return "", fmt.Errorf("%s: what is under Unreleased would be lost; it belongs in %s: %q", logName, dir, u)
	}
	link := fmt.Sprintf("[%s]: %s/releases/tag/v%s\n", v, r.url(), v)
	if released {
		link = fmt.Sprintf("[%s]: %s/compare/v%s...v%s\n", v, r.url(), old, v)
	}
	out := log[:i] + "## [Unreleased]\n\n" + noneYet + "\n\n" + strings.TrimRight(sec, "\n") + "\n" + rest
	out += fmt.Sprintf("\n[Unreleased]: %s/compare/v%s...trunk\n", r.url(), v) + link
	for _, l := range links {
		if !strings.HasPrefix(l, "[Unreleased]") {
			out += strings.TrimRight(l, "\n") + "\n"
		}
	}
	return out, nil
}

// Notes is v's section without its heading: what the tag and the release's page say. Who mended it by hand is held to what a changeset is.
func Notes(log string, v Version) (string, error) {
	for _, m := range sectionRE.FindAllStringSubmatchIndex(log, -1) {
		if log[m[2]:m[3]] != v.String() {
			continue
		}
		own := log[m[1]:]
		if n := sectionRE.FindStringIndex(own); n != nil {
			own = own[:n[0]]
		}
		own = strings.TrimSpace(linkRE.ReplaceAllString(own, "")) + "\n"
		at := fmt.Sprintf("%s, v%s", logName, v)
		if _, r, found := text.Hidden(own); found {
			return "", fmt.Errorf("%s: a character nobody can see, or bytes that are not UTF-8: %U", at, r)
		}
		return own, noLinks(at, own)
	}
	return "", fmt.Errorf("%s has no section for v%s", logName, v)
}

// sources are what Go builds a package from: https://pkg.go.dev/cmd/go, File types.
var sources = []string{".go", ".s", ".S", ".sx", ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx", ".f", ".F", ".for", ".f90",
	".syso", ".swig", ".swigcxx"}

// IsLibrary is whether a change of the file is one that who uses the module gets.
func (r Repo) IsLibrary(file string) bool {
	if file == "go.mod" {
		return true
	}
	if !slices.Contains(sources, path.Ext(file)) || strings.HasSuffix(file, "_test.go") || strings.HasPrefix(file, "tools/") ||
		slices.Contains(strings.Split(file, "/"), "testdata") {
		return false
	}
	return slices.ContainsFunc(r.Library, func(p string) bool {
		ok, _ := path.Match(p, file)
		return ok || p == "." || strings.HasPrefix(file, p+"/")
	})
}

// isSet is whether a file is a changeset, by its place.
func isSet(f string) bool {
	return strings.HasPrefix(f, dir+"/") && strings.HasSuffix(f, ".md") && f != dir+"/README.md" && f != dir+"/"+introName
}

// Status is what Check found.
type Status struct {
	All     []Change
	Missing []string // the library's files that changed with no new changeset beside them
	Unused  []string // the library's paths in roads.json that hold no file of it: nothing below them would ever ask for a changeset
}

// Check reads every changeset, and looks for one where the library differs from base, committed or not. One of another's, edited, renamed
// or taken away, is none.
func (r Repo) Check(base string) (s Status, err error) {
	if s.All, _, err = r.Load(); err != nil {
		return s, err
	}
	files, err := git.List(r.Root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return s, err
	}
	for _, p := range r.Library {
		one := Repo{Library: []string{p}}
		if p != "." && !slices.ContainsFunc(files, func(f string) bool { return f != "go.mod" && one.IsLibrary(f) }) {
			s.Unused = append(s.Unused, p)
		}
	}
	from, err := git.MergeBase(r.Root, base)
	if err != nil {
		return s, err
	}
	changed, err := git.List(r.Root, "diff", "-z", "--name-only", "--no-renames", from)
	if err != nil {
		return s, err
	}
	added, err := git.List(r.Root, "diff", "-z", "--name-only", "-M", "--diff-filter=A", from, "--", dir)
	if err != nil {
		return s, err
	}
	others, err := git.List(r.Root, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil || slices.ContainsFunc(append(added, others...), isSet) {
		return s, err
	}
	for _, f := range append(changed, others...) {
		if r.IsLibrary(f) {
			s.Missing = append(s.Missing, f)
		}
	}
	return s, nil
}

// Breaks is whether the commit that is being made, or one before it since base, holds a new changeset that says something breaks. It
// reads git's index: what lies in the checkout and is not in the commit says nothing to who gets the commit.
func (r Repo) Breaks(base string) (bool, error) {
	from, err := git.MergeBase(r.Root, base)
	if err != nil {
		return false, err
	}
	added, err := git.List(r.Root, "diff", "-z", "--cached", "--name-only", "-M", "--diff-filter=A", from, "--", dir)
	if err != nil {
		return false, err
	}
	breaks := false
	var errs []error
	for _, f := range added {
		if !isSet(f) {
			continue
		}
		s, err := git.Raw(r.Root, "cat-file", "blob", ":"+f)
		if err != nil {
			return false, err
		}
		c, err := parse(f, s)
		errs = append(errs, err)
		breaks = breaks || c.Breaking
	}
	return breaks, errors.Join(errs...)
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// New makes a changeset's text, and the name it asks for. An empty kind, one that is none of Kinds, or a text that cannot be printed is refused.
func New(kind string, breaking bool, text string) (name, s string, err error) {
	s = "---\nkind: " + kind + "\n"
	if breaking {
		s += "breaking: true\n"
	}
	s += "---\n\n" + strings.TrimSpace(text) + "\n"
	if _, err := parse("the changeset", s); err != nil {
		return "", "", err
	}
	words := strings.Fields(notSlug.ReplaceAllString(strings.ToLower(text), " "))
	return strings.Join(append([]string{kind}, words[:min(len(words), 5)]...), "-"), s, nil
}

// Add writes a changeset and gives its path below the root. One of the same name is left as it is.
func (r Repo) Add(kind string, breaking bool, text string) (file string, err error) {
	name, s, err := New(kind, breaking, text)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(r.Root, dir), 0o755); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		file := dir + "/" + name + ".md"
		if n > 1 {
			file = dir + "/" + name + "-" + strconv.Itoa(n) + ".md"
		}
		f, err := os.OpenFile(filepath.Join(r.Root, file), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(s)
		return file, errors.Join(err, f.Close())
	}
}

// Next is the next version and its section, and the changelog as it is; want, where it is given, may only be higher.
func (r Repo) Next(want, date string) (v Version, sec, log string, err error) {
	all, intro, err := r.Load()
	if err != nil {
		return v, "", "", err
	}
	b, err := os.ReadFile(filepath.Join(r.Root, logName))
	if err != nil {
		return v, "", "", err
	}
	log = string(b)
	old, released := Last(log)
	if !released && intro == "" && len(all) == 0 {
		return v, "", "", errors.New("nothing to release")
	}
	if v, err = r.next(old, released, all); err != nil {
		return v, "", "", err
	}
	if want != "" {
		w, err := ParseVersion(want)
		if err != nil {
			return v, "", "", err
		}
		if slices.Compare(w[:], v[:]) < 0 {
			return v, "", "", fmt.Errorf("the changesets ask for v%s: v%s is too low", v, w)
		}
		if w != v && w != (Version{old[0], old[1] + 1, 0}) && (old[0] > 0 || w != Version{1, 0, 0}) {
			return v, "", "", fmt.Errorf("v%s passes versions over: v%s, the next minor, or v1.0.0 after a v0", w, v)
		}
		v = w
	}
	return v, section(v, date, intro, all), log, nil
}

// Prepare writes the next version's section into the changelog and takes the changesets away.
func (r Repo) Prepare(want, date string) (Version, error) {
	v, sec, log, err := r.Next(want, date)
	if err != nil {
		return v, err
	}
	out, err := r.insert(log, v, sec)
	if err != nil {
		return v, err
	}
	if err := os.WriteFile(filepath.Join(r.Root, logName), []byte(out), 0o644); err != nil {
		return v, err
	}
	files, err := filepath.Glob(filepath.Join(r.Root, dir, "*.md"))
	if err != nil {
		return v, err
	}
	for _, f := range files {
		if filepath.Base(f) != "README.md" {
			if err := os.Remove(f); err != nil {
				return v, err
			}
		}
	}
	return v, nil
}
