// Package setup writes what is the same in every repository of ours, and later brings it up to date (docs/setting-up.md): the hooks, the
// forms, the workflows, the common pages. It writes files and nothing else: no hook is installed, nothing is committed, nobody is asked
// but, once, for roads itself: whom GOPROXY names on this machine.
//
// Which text is roads's and which the repository's own is told by tools/roads/written: the hash of each file as roads last wrote it. A file
// that has another one now was changed here, by somebody's will, and is not touched.
package setup

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// Problem is one thing in the way, and what to do about it.
type Problem = grammar.Problem

//go:embed all:files
var files embed.FS

const (
	written = "tools/roads/written"
	pin     = "tools/roads/go.mod"
	tools   = "tools/go.mod" // what a release calls, apart from what the module needs
	self    = "github.com/develroads/roads"
	below   = "\n<!-- roads writes what is above."
)

// exclude says which files of a private repository stay private (docs/going-public.md): which they are, only the repository knows.
const exclude = ".public-exclude"

// excludes is how that file begins. It stands in no file of files: a public repository is built without any file of that name, and this one was.
const excludes = "# What stays private when this repository goes public (roads public build): a file or a directory/ a line, and each has to be there.\n" +
	"# Private names never stand here: they are in lists outside every repository, by default in ~/.config/roads/private.\n"

// begun are the files that roads only begins: from then on they are the repository's.
var begun = []string{config.Name, "go.mod", "CHANGELOG.md", exclude, tools, pin, "tools/roads/go.sum"}

// Change is what becomes of a file.
type Change struct {
	File string `json:"file"`
	What string `json:"what"` // new, update, taken, own, gone, same
	Diff string `json:"diff"` // "" where nothing differs, and of a new file
	why  string
	text string
	exec bool
	hash string // what is noted of it; "": nothing
}

// Why is a word more on a file that is not touched.
func (c Change) Why() string { return c.why }

// Ask is what is asked of init and sync.
type Ask struct {
	Sync   bool
	Module string   // for a repository with neither roads.json nor go.mod
	Roads  string   // the version that is pinned
	Take   []string // files of the repository's own that are to be roads's again
	Dry    bool
	Say    io.Writer // whom it asks, before it does; nil: nobody is told
}

// Done is what was written, or would be.
type Done struct {
	Root    string   `json:"root"`
	Changes []Change `json:"changes"`
	Written bool     `json:"written"`
	Notes   []string `json:"notes"`
}

// Drifted is whether anything differs from what roads would write.
func (d Done) Drifted() bool {
	return slices.ContainsFunc(d.Changes, func(c Change) bool { return c.What == "new" || c.What == "update" || c.What == "taken" })
}

type maker struct {
	Ask
	root string
	at   *os.Root // no link leads what is written out of the repository
	conf config.Config
	was  map[string]string // what is noted: a file's hash when roads wrote it
	ps   []Problem
}

func (m *maker) tell(fix, what string, a ...any) {
	m.ps = append(m.ps, Problem{What: fmt.Sprintf(what, a...), Fix: fix})
}

func (m *maker) failed(err error, fix string) bool {
	if err != nil {
		m.tell(fix, "%s", err)
	}
	return err != nil
}

// Run does it in the directory dir, which is the repository's top. show is given all that will change before the first file is written.
func Run(dir string, ask Ask, show func(Done)) (d Done, ps []Problem) {
	d.Changes, d.Notes = []Change{}, []string{}
	m := maker{Ask: ask}
	fresh := m.top(dir)
	d.Root = m.root
	if len(m.ps) > 0 {
		return d, m.ps
	}
	at, err := os.OpenRoot(m.root)
	if m.failed(err, "see what is wrong with the directory") {
		return d, m.ps
	}
	defer at.Close()
	m.at = at
	m.noted()
	texts := m.texts()
	if len(m.ps) > 0 {
		return d, m.ps
	}
	for _, f := range ask.Take {
		if _, ours := texts[f]; !ours || slices.Contains(begun, f) {
			m.tell("one of those that roads init and roads sync name", "%s is none of roads's files", f)
		}
	}
	names := make([]string, 0, len(texts))
	for f := range texts {
		names = append(names, f)
	}
	slices.Sort(names)
	for _, f := range names {
		if c := m.look(f, texts[f]); c.What != "" {
			d.Changes = append(d.Changes, c)
		}
	}
	d.Notes = m.notes(texts)
	if len(m.ps) > 0 {
		return d, m.ps
	}
	show(d)
	if ask.Dry {
		return d, nil
	}
	if fresh {
		if _, err := git.Run(m.root, "init", "-q", "-b", git.Trunk); m.failed(err, "git init -b "+git.Trunk) {
			return d, m.ps
		}
	}
	if m.failed(m.write(d.Changes), "mend that and run it again: what is written stays, and is found") {
		return d, m.ps
	}
	d.Written = true
	return d, nil
}

// top wants dir to be a repository's top, or no repository yet; fresh is the second.
func (m *maker) top(dir string) (fresh bool) {
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if m.failed(err, "stand in the repository's top") {
		return false
	}
	m.root = abs
	if _, err := git.Run(abs, "rev-parse", "--git-dir"); err != nil {
		if home, err := os.UserHomeDir(); err == nil {
			if home, err = filepath.EvalSymlinks(home); err == nil && home == abs {
				m.tell("make a directory for it, and stand in that", "%s is your home, and no repository", abs)
			}
		}
		if m.Sync {
			m.tell("roads init", "%s is no repository", abs)
		}
		return true
	}
	at, err := git.Run(abs, "rev-parse", "--show-toplevel")
	if m.failed(err, "stand in a checkout") {
		return false
	}
	if at, err = filepath.EvalSymlinks(filepath.FromSlash(at)); err == nil && at != abs {
		m.tell("cd "+at, "%s is inside a repository, and not its top", abs)
	}
	return false
}

var notedRE = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)

// noted reads what roads wrote here before.
func (m *maker) noted() {
	m.was = map[string]string{}
	b, err := m.at.ReadFile(written)
	if errors.Is(err, fs.ErrNotExist) {
		if m.Sync {
			m.tell("roads init", "there is no %s: roads has not written here, or nobody can tell which files are its own", written)
		}
		return
	}
	if m.failed(err, "see what is wrong with that file") {
		return
	}
	was, wrong := read(b)
	if wrong != "" {
		m.tell("git log -p "+written+": put it back as roads wrote it", "%s: %s", written, wrong)
		return
	}
	m.was = was
}

// read gives the hash of each file, and what is wrong where not every line is understood: a merge's marks, or another hand, could make a file
// of the repository's own look like roads's.
func read(b []byte) (was map[string]string, wrong string) {
	was = map[string]string{}
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimRight(l, "\r\n"); l == "" || l[0] == '#' {
			continue
		}
		n := notedRE.FindStringSubmatch(l)
		if n == nil {
			return nil, fmt.Sprintf("this line is not understood: %q", l)
		}
		if old, twice := was[n[2]]; twice && old != n[1] {
			return nil, n[2] + " is there twice"
		}
		was[n[2]] = n[1]
	}
	return was, ""
}

// settings are roads.json's, or those that it begins with. text is what is to be written then.
func (m *maker) settings() (text string) {
	b, err := m.at.ReadFile(config.Name)
	if err == nil {
		m.conf, err = config.Read(b)
		if !m.failed(err, "mend it: docs/roads-json.md of github.com/develroads/roads") && m.Module != "" && m.Module != m.conf.Module {
			m.tell("mend "+config.Name+", or leave the argument out", "%s says %s, and not %s", config.Name, m.conf.Module, m.Module)
		}
		return ""
	}
	if !errors.Is(err, fs.ErrNotExist) || m.Sync {
		m.tell("roads init writes one", "%s: %v", config.Name, err)
		return ""
	}
	module := m.Module
	if b, err := m.at.ReadFile("go.mod"); err == nil {
		is := ""
		if f := regexp.MustCompile(`(?m)^module[ \t]+"?([^\s"]+)`).FindSubmatch(b); f != nil {
			is = string(f[1])
		}
		if module != "" && module != is {
			m.tell("leave the argument out, or mend go.mod", "go.mod says %s, and not %s", is, module)
			return ""
		}
		module = is
	}
	if module == "" {
		m.tell("roads init github.com/develroads/x", "there is neither a %s nor a go.mod, and no module is named", config.Name)
		return ""
	}
	gates := `    {"name": "vet", "command": ["go", "vet", "./..."]},
    {"name": "test", "command": ["go", "test", "-race", "./..."]}
  ],
  "land": ["vet", "test"]`
	if b, err := m.at.ReadFile("moon.yml"); err == nil && regexp.MustCompile(`(?m)^ +check-full:`).Match(b) {
		gates = `    {"name": "check-full", "command": ["moon", "run", ":check-full"]}
  ],
  "land": ["check-full"]`
	}
	name, _ := json.Marshal(module)
	text = "{\n  \"module\": " + string(name) + ",\n  \"scopes\": [\"repo\"],\n  \"gates\": [\n" + gates + "\n}\n"
	m.conf, err = config.Read([]byte(text))
	m.failed(err, "name another module")
	return text
}

var major = regexp.MustCompile(`/v\d+$`)

// texts are all files as roads would write them.
func (m *maker) texts() map[string]string {
	settings := m.settings()
	repo, onGitHub := strings.CutPrefix(major.ReplaceAllString(m.conf.Module, ""), "github.com/")
	if len(m.ps) == 0 && (!onGitHub || strings.Count(repo, "/") != 1) {
		m.tell("name the module at the top of a repository on GitHub", "%s is none, and the forms and links are GitHub's", m.conf.Module)
	}
	if len(m.ps) > 0 {
		return nil
	}
	all := map[string]string{}
	steps, moon := m.gates()
	with := strings.NewReplacer("@NAME@", path.Base(repo), "@REPO@", repo, "@GATES@\n", steps, "@SETUP@\n", moon, "@PRIVATE@", private(repo))
	err := fs.WalkDir(files, "files", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := files.ReadFile(name)
		all[strings.TrimPrefix(name, "files/")] = with.Replace(string(b))
		return err
	})
	m.failed(err, "take another roads")
	if settings != "" {
		all[config.Name] = settings
	}
	all["go.mod"] = "module " + m.conf.Module + "\n\ngo 1.27\n"
	all[tools] = "module " + m.conf.Module + "/tools\n\ngo 1.27\n"
	all[exclude] = excludes
	if m.Sync {
		for _, f := range begun {
			delete(all, f)
		}
		return all
	}
	if _, err := m.at.Lstat(pin); errors.Is(err, fs.ErrNotExist) {
		mod, sum := m.pinned()
		all[pin], all["tools/roads/go.sum"] = mod, sum
	}
	return all
}

// gates are those of a landing, as steps of a workflow, and what sets their tools up: the actions pinned by commit.
func (m *maker) gates() (steps, setup string) {
	moon := false
	for _, g := range m.conf.Gates {
		if !slices.Contains(m.conf.Land, g.Name) || len(g.Command) == 0 {
			continue
		}
		moon = moon || g.Command[0] == "moon"
		var w []string
		for _, a := range g.Command {
			if !plainWord.MatchString(a) {
				a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
			}
			w = append(w, a)
		}
		line, _ := json.Marshal(strings.Join(w, " ")) // a string of JSON is one of YAML
		if plainLine.MatchString(strings.Join(w, " ")) {
			line = []byte(strings.Join(w, " "))
		}
		steps += "      - run: " + string(line) + "\n"
	}
	if moon {
		return steps, `      - uses: moonrepo/setup-toolchain@966619d7b96f9e64b8b672ae3e1f70dc3aeb6dfc # v0.6.5
        with:
          auto-install: true
`
	}
	return steps, `      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version-file: go.mod
          cache: false # what one run leaves is no part of another
`
}

var (
	plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)
	plainLine = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_./=@%+, :-]*$`)
)

// pinned is tools/roads as go makes it: roads at that version, in a module of its own, with the sums of all it needs.
func (m *maker) pinned() (mod, sum string) {
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`).MatchString(m.Roads) {
		m.tell("roads init --roads v0.1.0, or v0.0.0-<time>-<commit>", "which roads is to be pinned is not known: this one is %s", or(m.Roads, "of no version"))
		return "", ""
	}
	dir, err := os.MkdirTemp("", "roads")
	if m.failed(err, "see what is wrong with the temporary directory") {
		return "", ""
	}
	defer os.RemoveAll(dir)
	err = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+m.conf.Module+"/tools/roads\n\ngo 1.27\n"), 0o644)
	if err == nil {
		if m.Say != nil {
			fmt.Fprintf(m.Say, "== this asks for %s %s and what it needs, as GOPROXY says\n", self, m.Roads)
		}
		cmd := exec.Command("go", "get", "-tool", self+"@"+m.Roads)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=", "PWD="+dir) // GOPRIVATE and its like hold as this machine has them
		if out, err2 := cmd.CombinedOutput(); err2 != nil {
			err = fmt.Errorf("go get -tool %s@%s: %w\n%s", self, m.Roads, err2, strings.TrimSpace(string(out)))
		}
	}
	var a, b []byte
	if err == nil {
		var err2 error
		a, err = os.ReadFile(filepath.Join(dir, "go.mod"))
		b, err2 = os.ReadFile(filepath.Join(dir, "go.sum"))
		err = errors.Join(err, err2)
	}
	m.failed(err, "nothing was written. Is that version there, and may you read that repository?")
	return string(a), string(b)
}

// private are the modules that the workflows name to no proxy and no checksum log, which keep every name that they are asked for: those of who has the
// repository. Which of them are private is not known here.
func private(repo string) string {
	owner, _, _ := strings.Cut(repo, "/")
	return "github.com/" + owner + "/*"
}

func or(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

// parted is a file's text in two: roads's, and what is the repository's own under the line that says so.
func parted(s string) (ours, theirs string) {
	if i := strings.Index(s, below); i >= 0 {
		if n := strings.IndexByte(s[i+1:], '\n'); n >= 0 {
			return s[:i+1+n+1], s[i+1+n+1:]
		}
	}
	return s, ""
}

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// look says what becomes of a file. What is empty: nothing, and nothing is to be told.
func (m *maker) look(name, text string) (c Change) {
	c = Change{File: name, text: text, exec: strings.HasPrefix(name, ".githooks/"), hash: hash(text)}
	once := slices.Contains(begun, name)
	if once {
		c.hash = ""
	}
	st, err := m.at.Lstat(name)
	was, wrote := m.was[name]
	if errors.Is(err, fs.ErrNotExist) {
		if m.Sync && (wrote || m.known(name)) {
			c.What, c.hash, c.why = "gone", was, "it was taken away here, and stays away; roads init brings it back"
			return c
		}
		c.What = "new"
		return c
	}
	if m.failed(err, "see what is wrong with that file") {
		return Change{}
	}
	if once {
		return Change{} // it has begun, and is the repository's
	}
	c.hash = was
	if !st.Mode().IsRegular() {
		c.What, c.why = "own", "it is no plain file"
		return c
	}
	b, err := m.at.ReadFile(name)
	if m.failed(err, "see what is wrong with that file") {
		return Change{}
	}
	now := strings.ReplaceAll(string(b), "\r\n", "\n") // as git may have written it on Windows
	ours, theirs := parted(now)
	switch {
	case ours == text:
		c.hash = hash(text)
		if c.What = "same"; c.exec && st.Mode()&0o100 == 0 && os.PathSeparator == '/' {
			c.What, c.text, c.why = "update", text+theirs, "it is not executable"
		}
		return c
	case wrote && hash(ours) == was:
		c.What = "update"
	case slices.Contains(m.Take, name):
		if c.What = "taken"; !m.kept(name) {
			m.tell("git add it and commit it first", "%s is not committed as it is, and would be lost", name)
		}
	default:
		c.What, c.why = "own", "it was changed here, and is left as it is"
		if !wrote {
			c.why = "it was here before roads, and is left as it is"
		}
	}
	// what roads has now it had already when it wrote the file: there is nothing new to look at
	if c.What != "own" || !m.Sync || was != hash(text) {
		c.Diff = m.diff(name, now, text+theirs)
	}
	if c.What != "own" {
		c.hash, c.text = hash(text), text+theirs
	} else if m.Sync && c.Diff != "" {
		c.why += "; roads has another text since"
	}
	return c
}

// known is whether git ever had such a file here: one that is not there then was taken away.
func (m *maker) known(name string) bool {
	s, err := git.Run(m.root, "log", "-1", "--format=%H", "HEAD", "--", name)
	return err == nil && s != ""
}

// kept is whether the last commit has the file as it is. git status is not enough: it says nothing of a file that it was told to overlook.
func (m *maker) kept(name string) bool {
	is, err := git.Run(m.root, "ls-tree", "--format=%(objectmode) %(objectname)", "HEAD", "--", name)
	now, err2 := git.Run(m.root, "hash-object", "--", name)
	st, err3 := m.at.Lstat(name)
	s, err4 := git.Run(m.root, "status", "--porcelain", "--", name)
	if errors.Join(err, err2, err3, err4) != nil || s != "" {
		return false
	}
	mode, id, _ := strings.Cut(is, " ")
	return id == now && (os.PathSeparator != '/' || (mode == "100755") == (st.Mode()&0o100 != 0))
}

func (m *maker) diff(name, a, b string) string {
	dir, err := os.MkdirTemp("", "roads")
	if m.failed(err, "see what is wrong with the temporary directory") {
		return ""
	}
	defer os.RemoveAll(dir)
	err = errors.Join(os.WriteFile(filepath.Join(dir, "a"), []byte(a), 0o600), os.WriteFile(filepath.Join(dir, "b"), []byte(b), 0o600))
	cmd := exec.Command("git", "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "a", "b")
	cmd.Dir = dir
	out, err2 := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err2); ok && exit.ExitCode() == 1 {
		err2 = nil // they differ
	}
	m.failed(errors.Join(err, err2), "git diff --no-index")
	_, hunks, _ := bytes.Cut(out, []byte("\n@@"))
	return "--- " + name + ", as it is\n+++ " + name + ", as roads has it\n@@" + string(hunks)
}

// write writes what is new or updated, and then notes it: a run that is killed in between finds its own files, and notes them.
func (m *maker) write(all []Change) error {
	note := "# What roads wrote, and the hash of its text. A file that has another one was changed here, and roads sync leaves it alone.\n# Written by roads: not to be edited, but for a merge, where both sides' lines stay and roads init mends them.\n"
	for _, c := range all {
		if c.hash != "" {
			note += c.hash + "  " + c.File + "\n"
		}
	}
	var way []error
	for _, c := range append(all[:len(all):len(all)], Change{File: written, What: "new", text: note}) {
		if c.What == "new" || c.What == "update" || c.What == "taken" {
			way = append(way, m.spare(c.File, c.text))
		}
	}
	if err := errors.Join(way...); err != nil {
		return err
	}
	for _, c := range all {
		if c.What == "new" || c.What == "update" || c.What == "taken" {
			mode := fs.FileMode(0o644)
			if c.exec {
				mode = 0o755
			}
			if err := m.put(c.File, c.text, mode); err != nil {
				return err
			}
			pause(c.File)
		}
	}
	if b, err := m.at.ReadFile(written); err == nil && string(b) == note {
		return nil
	}
	return m.put(written, note, 0o644)
}

// pause is where a test kills it.
var pause = func(string) {}

// more is what the name of a file has more until it is written.
const more = ".roads-new"

// spare wants that name to be free, or to hold what a run of roads that was killed has begun to write there: nobody loses that.
func (m *maker) spare(name, text string) error {
	st, err := m.at.Lstat(name + more)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && st.Mode().IsRegular() {
		b, err := m.at.ReadFile(name + more)
		_, tracked := git.Run(m.root, "ls-files", "--error-unmatch", "--", name+more)
		if err == nil && tracked != nil && strings.HasPrefix(text, string(b)) {
			return m.at.Remove(name + more)
		}
	}
	return fmt.Errorf("%s is in the way: roads writes there first, and this is not its own. Give it another name", name+more)
}

// put writes a file whole or not at all. What may be done with one that is there stays, but for a hook, which has to run.
func (m *maker) put(name, text string, mode fs.FileMode) error {
	if err := m.at.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	if st, err := m.at.Lstat(name); err == nil {
		mode = st.Mode().Perm() | mode&0o111
	}
	f, err := m.at.OpenFile(name+more, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close(), m.at.Chmod(name+more, mode), m.at.Rename(name+more, name))
}

// notes are what is left for a person.
func (m *maker) notes(texts map[string]string) (all []string) {
	note := func(format string, a ...any) { all = append(all, fmt.Sprintf(format, a...)) }
	if m.Sync {
		return []string{}
	}
	var none []string
	for _, f := range []string{"README.md", "LICENSE", "CODE_OF_CONDUCT.md", "docs/release-signers"} {
		if _, err := m.at.Lstat(f); errors.Is(err, fs.ErrNotExist) {
			none = append(none, f)
		}
	}
	if len(none) > 0 {
		note("not written, and yours to write: %s", strings.Join(none, ", "))
	}
	if texts[config.Name] != "" {
		note("%s begins with one scope, repo, and gates that fit any Go module: they are yours to name", config.Name)
	} else if len(m.conf.Land) == 0 {
		note(`%s has no "land": the names of the gates that a branch has to pass. Until then roads land refuses, and the workflow asks little`, config.Name)
	}
	if at, err := git.Branch(m.root); err == nil && at != "" && at != git.Trunk {
		if _, err := git.Run(m.root, "show-ref", "--verify", "-q", "refs/heads/"+git.Trunk); err != nil {
			note("there is no %s here, which everything lands on: git branch -m %s %s", git.Trunk, at, git.Trunk)
		}
	}
	note("nothing is switched on: the hooks are git's after .githooks/install, once a clone; the workflows and forms work once they are on GitHub")
	return all
}
