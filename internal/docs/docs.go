// Package docs holds specs and investigations to their form (docs/papers.md): their names, their states, their links, and the headings of a spec
// that is to be approved. They stand beside the code, in docs/specs and docs/research, or in a repository of their own, a directory a project.
// Of every other page it reads the links.
package docs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Finding is one thing wrong, where, and what to do about it.
type Finding struct {
	File string // below the root, with /
	Line int
	What string
	Fix  string
}

// kind is one of the two directories.
type kind struct {
	dir, one, field string // dir: below the root
	states          []string
}

var kinds = []kind{
	{Specs, "spec", "Status", []string{"proposed", "approved", "building", "built", "dropped", "overtaken"}},
	{"docs/research", "investigation", "State", []string{"open", "answered", "overtaken"}},
}

// Specs is where a repository keeps its specs beside its code.
const Specs = "docs/specs"

// ErrNone is that there is nothing to check: a check that saw nothing must not pass.
var ErrNone = errors.New("no page to read: no .md at the top, and none in docs")

// IsPaper is whether a file of docs/specs, by its name, is a spec.
func IsPaper(name string) bool { return paperRE.MatchString(name) }

// Beside is whether the repository keeps its specs beside its code. A commit asks it: one directory is read, and nothing in it.
func Beside(root string) bool {
	names, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(Specs)))
	return slices.ContainsFunc(names, func(e fs.DirEntry) bool { return IsPaper(e.Name()) })
}

var (
	paperRE = regexp.MustCompile(`^\d+-.*\.md$`)
	nameRE  = regexp.MustCompile(`^(\d+)-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	// whereRE is a place a reader can go to: a paper by its number, an issue, a link, a name between backticks, a version, a decision.
	whereRE     = regexp.MustCompile(`(?i)\b(spec|investigation|step|decision)s? ([a-z0-9-]+/)?[0-9§]|\bdecisions?\b.*\d{4}-\d\d-\d\d|#[1-9]\d*|\]\([^)]+\)|` + "`[^`]+`" + `|\bv\d+\.\d+\.\d+`)
	commitRE    = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
	overtakenRE = regexp.MustCompile(`^overtaken by \[?(\d+)`)
	headingRE   = regexp.MustCompile(`^## +(?:\d+\.? +)?(.*)$`)
	linkRE      = regexp.MustCompile(`\]\(\s*(<[^<>]*>|[^\s()]*(?:\([^\s()]*\)[^\s()]*)*)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	linkDefRE   = regexp.MustCompile(`(?m)^ {0,3}\[[^\]]+\]:[ \t]*\n?[ \t]*(<[^<>]*>|\S+)`)
	tagRE       = regexp.MustCompile(`(?i)<(?:a|img|source|video)\s(?:[^<>]*\s)?(?:href|src)\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+)`)
	schemeRE    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

// headings are a spec's, in this order; Status is its state line.
var headings = []string{"Summary", "Why", "Goals", "Design", "Gates", "Steps", "Open questions", "Sources", "Log"}

// Read is how much a check has read.
type Read struct{ Papers, Pages int }

// Check reads the papers below root, and the links of the other pages: those at the top and in docs. Where no Go module is at the top, and no
// paper's directory in docs, it is a repository of papers: every directory at its top is a project's, with specs and research of its own.
func Check(root string) (n Read, all []Finding, err error) {
	c := checker{root: root, names: map[string][]string{}, papers: map[string]bool{}}
	top, err := os.ReadDir(root)
	if err != nil {
		return n, nil, err
	}
	projects := []string{"docs"}
	if !c.is("go.mod") && !c.is(kinds[0].dir) && !c.is(kinds[1].dir) {
		projects = nil
		for _, e := range top {
			if e.IsDir() && e.Name()[0] != '.' && e.Name() != installed {
				projects = append(projects, e.Name())
			}
		}
	}
	for _, p := range projects {
		for _, k := range kinds {
			k.dir = p + "/" + path.Base(k.dir)
			if err := c.dir(k); err != nil {
				return n, nil, err
			}
		}
	}
	for _, e := range top {
		if !e.IsDir() {
			err = errors.Join(err, c.page(e.Name()))
		}
	}
	for _, p := range projects {
		err = errors.Join(err, c.pages(p))
	}
	if n = (Read{len(c.papers), c.others}); err == nil && n == (Read{}) {
		err = ErrNone
	}
	return n, c.all, err
}

type checker struct {
	root   string
	papers map[string]bool // those that were read
	others int             // the pages that are none
	all    []Finding
	names  map[string][]string // a directory's entries, as they are written: a Mac opens any case, GitHub does not
}

func (c *checker) is(name string) bool {
	_, err := os.Lstat(filepath.Join(c.root, filepath.FromSlash(name)))
	return err == nil
}

// installed is where npm and its like put what others wrote: nobody here mends a link of theirs.
const installed = "node_modules"

// pages reads every page in a directory and below it.
func (c *checker) pages(dir string) error {
	err := fs.WalkDir(os.DirFS(c.root), dir, func(name string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == installed:
			return fs.SkipDir
		case e.IsDir():
			return nil
		}
		return c.page(name)
	})
	if errors.Is(err, fs.ErrNotExist) { // docs, where there is none
		return nil
	}
	return err
}

// page reads the links of a file that is Markdown, and no paper.
func (c *checker) page(name string) error {
	if !strings.HasSuffix(strings.ToLower(name), ".md") || c.papers[name] {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(name)))
	if err == nil {
		c.others++
		c.follow(name, read(string(b)))
	}
	return err
}

func (c *checker) dir(k kind) error {
	entries, err := os.ReadDir(filepath.Join(c.root, filepath.FromSlash(k.dir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	first := map[int]string{} // who has the number
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") || e.Name() == "README.md" {
			continue
		}
		file := k.dir + "/" + e.Name()
		c.papers[file] = true
		if m := nameRE.FindStringSubmatch(e.Name()); m == nil {
			c.tell(file, 1, "the name is no NNNN-slug.md", "four digits, then lowercase words with dashes: "+k.dir+"/0001-flex-grid.md")
		} else {
			n, err := strconv.Atoi(m[1])
			if len(m[1]) != 4 || err != nil || n == 0 {
				c.tell(file, 1, fmt.Sprintf("the number %s has not four digits, counted from 0001", m[1]), "rename it, and every link to it in the same commit")
			}
			if old, twice := first[n]; twice {
				c.tell(file, 1, fmt.Sprintf("the number %04d is used twice: %s has it", n, old), "give the newer one the next free number")
			} else {
				first[n] = file
			}
		}
		b, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(file)))
		if err != nil {
			return err
		}
		c.paper(k, file, read(string(b)))
	}
	return nil
}

func (c *checker) tell(file string, line int, what, fix string) {
	c.all = append(c.all, Finding{file, line, what, fix})
}

// text is a paper's lines, and for each whether it is code between fences.
type text struct {
	lines []string
	code  []bool
}

func read(s string) (t text) {
	fence := ""
	for l := range strings.SplitSeq(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		trim := strings.TrimLeft(l, " ")
		run := trim[:len(trim)-len(strings.TrimLeft(trim, "`"))]
		if run == "" {
			run = trim[:len(trim)-len(strings.TrimLeft(trim, "~"))]
		}
		code := fence != ""
		switch {
		case fence == "" && len(run) >= 3:
			fence, code = run, true
		case fence != "" && strings.HasPrefix(run, fence) && strings.TrimSpace(trim[len(run):]) == "":
			fence = ""
		}
		t.lines, t.code = append(t.lines, l), append(t.code, code)
	}
	return t
}

func (c *checker) paper(k kind, file string, t text) {
	state := c.state(k, file, t)
	if k.field == "Status" && (state == "proposed" || state == "approved") {
		c.headings(file, t)
	}
	c.follow(file, t)
}

// follow holds the links of a text to what is there.
func (c *checker) follow(file string, t text) {
	for i := 0; i < len(t.lines); i++ { // a paragraph at a time: a link may go on in the next line
		start := i
		for i < len(t.lines) && !t.code[i] && strings.TrimSpace(t.lines[i]) != "" {
			i++
		}
		for _, l := range links(strings.Join(t.lines[start:i], "\n")) {
			c.link(file, start+1+l.line, l.to)
		}
	}
}

// state reads the state line, which stands above the first heading of the second order, and may go on over several lines.
func (c *checker) state(k kind, file string, t text) string {
	at := 0
	for i, l := range t.lines {
		if strings.HasPrefix(l, "## ") && !t.code[i] {
			break
		}
		if strings.HasPrefix(l, k.field+":") && !t.code[i] {
			at = i + 1
			break
		}
	}
	list := strings.Join(k.states, ", ")
	if at == 0 {
		c.tell(file, 1, "no line "+k.field+": above the first heading", k.field+": one of "+list)
		return ""
	}
	said := t.lines[at-1][len(k.field)+1:]
	for _, l := range t.lines[at:] {
		if strings.TrimSpace(l) == "" {
			break
		}
		said += " " + l
	}
	said = strings.TrimSpace(strings.ReplaceAll(said, "*", ""))
	word, rest := said, ""
	if i := strings.IndexFunc(said, func(r rune) bool { return r < 'a' || r > 'z' }); i >= 0 {
		word, rest = said[:i], said[i:]
	}
	if !slices.Contains(k.states, word) {
		first, _, _ := strings.Cut(said, " ")
		c.tell(file, at, fmt.Sprintf("no such state: %q", first), "one of "+list)
		return ""
	}
	switch word {
	case "answered", "built":
		if !whereRE.MatchString(rest) && !slices.ContainsFunc(commitRE.FindAllString(rest, -1), isCommit) {
			c.tell(file, at, word+", and it does not say where", "name what holds it: a spec by its number, an issue, a file, a version or a link")
		}
	case "dropped":
		if strings.Trim(rest, " .,:;-0123456789") == "" {
			c.tell(file, at, "dropped, and it does not say why", "add the reason")
		}
	case "overtaken":
		m := overtakenRE.FindStringSubmatch(said)
		if m == nil {
			c.tell(file, at, "overtaken, and it does not say by which", "overtaken by NNNN")
			break
		}
		names, err := c.entries(k.dir)
		if n := m[1] + "-"; err != nil || strings.HasPrefix(path.Base(file), n) || !slices.ContainsFunc(names, func(s string) bool { return strings.HasPrefix(s, n) }) {
			c.tell(file, at, "overtaken by "+m[1]+", and there is no other "+k.one+" of that number", "the number of the one that holds now")
		}
	}
	return word
}

// isCommit is whether what looks like a hash is one, and neither a number nor a word such as "defaced".
func isCommit(s string) bool {
	return strings.ContainsAny(s, "0123456789") && strings.ContainsAny(s, "abcdef")
}

func (c *checker) headings(file string, t text) {
	at, last := 0, ""
	line := map[string]int{}
	for i, l := range t.lines {
		m := headingRE.FindStringSubmatch(l)
		if m == nil || t.code[i] {
			continue
		}
		for _, h := range headings {
			if rest, ok := cutFold(m[1], h); ok && line[h] == 0 && (rest == "" || strings.ContainsRune(" ,:", rune(rest[0]))) {
				line[h] = i + 1
			}
		}
	}
	var none []string
	for _, h := range headings {
		switch n := line[h]; {
		case n == 0:
			none = append(none, h)
		case n < at:
			c.tell(file, n, fmt.Sprintf("the heading %q stands above %q", h, last), "the order is "+strings.Join(headings, ", "))
		default:
			at, last = n, h
		}
	}
	if len(none) > 0 {
		c.tell(file, 1, "a spec to be approved lacks the headings "+strings.Join(none, ", "), "add them, in this order: "+strings.Join(headings, ", ")+". One with nothing to say says why")
	}
}

func cutFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	return s[len(prefix):], true
}

type target struct {
	line int // of the paragraph, from 0
	to   string
}

// links are a paragraph's links, pictures and tags too; what stands between backticks is none.
func links(p string) (all []target) {
	b := []byte(p)
	for i := 0; i < len(p); { // code is blotted out, and the lines stay where they are
		if p[i] != '`' {
			i++
			continue
		}
		run := p[i : i+len(p[i:])-len(strings.TrimLeft(p[i:], "`"))]
		end := closing(p[i+len(run):], run)
		if end < 0 { // backticks that nothing closes are text
			i += len(run)
			continue
		}
		for stop := i + 2*len(run) + end; i < stop; i++ {
			if b[i] != '\n' {
				b[i] = 'x'
			}
		}
	}
	for _, re := range []*regexp.Regexp{linkRE, linkDefRE, tagRE} {
		for _, m := range re.FindAllSubmatchIndex(b, -1) {
			all = append(all, target{bytes.Count(b[:m[2]], []byte("\n")), strings.Trim(string(b[m[2]:m[3]]), "<>\"'")})
		}
	}
	slices.SortStableFunc(all, func(a, b target) int { return a.line - b.line })
	return all
}

// closing is where the run of backticks comes again, neither longer nor shorter; -1: nowhere.
func closing(s, run string) int {
	for i := 0; i < len(s); i++ {
		if n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`")); n == len(run) {
			return i
		} else if n > 0 {
			i += n - 1
		}
	}
	return -1
}

func (c *checker) link(file string, line int, to string) {
	if schemeRE.MatchString(to) || strings.HasPrefix(to, "//") || strings.HasPrefix(to, "#") {
		return
	}
	told := fmt.Sprintf("a dead link: %q", to)
	to, _, _ = strings.Cut(to, "#")
	to, _, _ = strings.Cut(to, "?")
	name, err := url.PathUnescape(to)
	if err != nil || name == "" {
		c.tell(file, line, told, "a path from this file's directory")
		return
	}
	at := path.Join(path.Dir(file), name)
	if name[0] == '/' { // from the repository's top, as GitHub reads it
		at = path.Clean(name[1:])
	}
	if at == ".." || strings.HasPrefix(at, "../") {
		c.tell(file, line, "a link out of the repository: "+strconv.Quote(to), "who reads it has this repository alone: an https address, or the name without a link")
		return
	}
	for dir, rest := ".", at; rest != "" && rest != "."; {
		var one string
		one, rest, _ = strings.Cut(rest, "/")
		names, err := c.entries(dir)
		if err != nil || !slices.Contains(names, one) {
			fix := "mend the path, or take the link away"
			if i := slices.IndexFunc(names, func(s string) bool { return strings.EqualFold(s, one) }); i >= 0 {
				fix = "it is written " + names[i]
			}
			c.tell(file, line, told, fix)
			return
		}
		dir = path.Join(dir, one)
	}
}

func (c *checker) entries(dir string) ([]string, error) {
	if names, ok := c.names[dir]; ok {
		return names, nil
	}
	f, err := os.Open(filepath.Join(c.root, filepath.FromSlash(dir)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err == nil {
		c.names[dir] = names
	}
	return names, err
}
