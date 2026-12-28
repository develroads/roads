// Package public takes a private repository of ours to a public one that tells nothing private: a clean commit of its own (Build), what may
// not be in it (Leaks, Addresses), and the push (Push). How it goes: docs/going-public.md.
//
// Every part answers with all that is wrong at once, and changes nothing before it knows that nothing is. The names that must not become
// public are in a list outside the repository. They are never in an error, in JSON or in a log.
package public

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// Problem is one thing that stops a step, and what to do about it.
type Problem = grammar.Problem

// Problems gathers what is wrong.
type Problems []Problem

func (ps *Problems) tell(fix, what string, a ...any) {
	*ps = append(*ps, Problem{What: fmt.Sprintf(what, a...), Fix: fix})
}

func (ps *Problems) failed(err error, fix string) bool {
	if err != nil {
		ps.tell(fix, "%s", err)
	}
	return err != nil
}

// Repo is the repository that is looked at: the private one, or the public one that Build made of it.
type Repo struct {
	Root string
	Conf config.Config
	// Secrets looks for secrets in the files of a directory: Gitleaks.
	Secrets func(dir string) ([]Secret, error)
	// Expected is whether a remote's address is the module's public repository: GitHub.
	Expected func(module, url string) bool
	// Shown is whether a person at a terminal, and nobody else, sees what is found: then private names stand in it. Told is the same of what
	// is wrong, which goes to another stream.
	Shown, Told bool
}

const (
	// ExcludeFile is the list, at the private repository's top, of what stays there.
	ExcludeFile = ".public-exclude"

	privateKey = "roads.private" // in the public repository's own settings of git, which no push takes along: where the private one is
	fixLists   = "docs/going-public.md of github.com/develroads/roads says what the private lists hold and where they are"
)

// never are what stays private in every repository, listed or not, in capitals or not: a tool's own files (docs/going-public.md).
var never = []string{"claude.md", "claude.local.md", ".claude/", ExcludeFile}

var majorRE = regexp.MustCompile(`^v[1-9]\d*$`)

// home is the module's repository, "github.com/owner/name", in three parts.
func home(module string) (host, owner, name string, err error) {
	part := strings.Split(module, "/")
	if len(part) == 4 && majorRE.MatchString(part[3]) {
		part = part[:3]
	}
	if len(part) != 3 {
		return "", "", "", fmt.Errorf("%s is not the module at the top of a repository", module)
	}
	return part[0], part[1], part[2], nil
}

// look is what is known of a repository before it is looked through.
type look struct {
	r           Repo
	at          repo
	private     repo // "" where nothing says of which private one it is
	lists       *Lists
	owner, name string
	home        string
	listed      []string // the lines of the list of what stays private, and those of never that are there
	gone        []gone
	out         func(file string) bool // does this file stay private
	short       []string               // names of this machine and its user that are too short to be looked for
}

// begin reads the lists, and what is private from the private repository: the one that this one was made of, or this one where building.
func (r Repo) begin(ps *Problems, building bool) (k *look) {
	k = &look{r: r, at: repo(r.Root), out: func(string) bool { return false }}
	host, owner, name, err := home(r.Conf.Module)
	if ps.failed(err, `mend "module" in `+config.Name) {
		return nil
	}
	k.owner, k.name, k.home = owner, name, host+"/"+owner+"/"+name
	k.lists, err = load(r.Root, name)
	if ps.failed(err, fixLists) {
		return nil
	}
	if shallow, err := k.at.run("rev-parse", "--is-shallow-repository"); ps.failed(err, "git status") {
		return nil
	} else if shallow != "false" {
		ps.tell("git fetch --unshallow", "this clone is shallow: what is below its last commits cannot be looked at")
		return nil
	}
	if ps.failed(git.Shadowed(r.Root), git.FixShadow) {
		return nil
	}
	link, _ := k.at.run("config", "--local", "--get", privateKey)
	source := k.at
	if link != "" {
		k.private = repo(link)
		source = k.private
		if _, err := source.run("rev-parse", "--git-dir"); err != nil || within(r.Root, link) {
			ps.tell("git config --local "+privateKey+" <its directory>", "the private repository that git's setting %s names is not there", privateKey)
			return nil
		}
		if within(link, mustPlace()) {
			ps.tell(fixLists, "the lists are inside the private repository: what is private would go with it")
			return nil
		}
	}
	ps.failed(k.own(source, building || k.private != ""), "git log")
	if k.private != "" {
		head, err := source.commit("HEAD")
		if ps.failed(err, "commit something in the private repository") {
			return nil
		}
		files, err := source.tree(head)
		if ps.failed(err, "git status") {
			return nil
		}
		left, ok := k.excluded(ps, source, files)
		if !ok {
			return nil
		}
		k.gone = k.goneNames(files, left)
	}
	if len(*ps) > 0 {
		return nil
	}
	return k
}

func mustPlace() string { dir, _, _ := place(); return dir }

// Who runs this, and where: a test has others.
var (
	whoami   = user.Current
	machines = named
)

// modelRE is a name that thousands of machines have as they come: it tells of nobody, and stands in many a text.
var modelRE = regexp.MustCompile(`(?i)^(localhost|linux|archlinux|server|desktop|runner|(macbook|i?mac|ubuntu|debian|fedora|raspberrypi)([ -](pro|air|neo|mini|studio))?([ -]\(?\d+\)?)?)$`)

// Where a machine's names are; a test has others.
var scutil, hostname = "/usr/sbin/scutil", "/etc/hostname"

// named are the names that somebody gave this machine. What os.Hostname says is, on a Mac and on many a Linux, what the network of the moment calls it:
// another in each place, so that one run found what the next did not. It counts only where nothing else has a name.
func named() (all []string) {
	host := func(s string) { // behind the first dot is where it stands
		s, _, _ = strings.Cut(strings.TrimSpace(s), ".")
		all = append(all, s)
	}
	if out, err := exec.Command(scutil, "--get", "ComputerName").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if all = append(all, s); !strings.ContainsAny(s, " \t") { // words that somebody chose, with any dots; but one word may be a host's name
			host(s)
		}
	}
	for _, k := range []string{"LocalHostName", "HostName"} {
		if out, err := exec.Command(scutil, "--get", k).Output(); err == nil {
			host(string(out))
		}
	}
	if b, err := os.ReadFile(hostname); err == nil {
		host(string(b))
	}
	if h, err := os.Hostname(); err == nil && len(all) == 0 {
		host(h)
	}
	return all
}

// own gathers what names this machine's user: the account, the machine, and the addresses that the commits and tags of source carry: all of
// the private repository's, whatever the list says; where it is not known whether source is that, those that are not on the list.
func (k *look) own(source repo, private bool) error {
	add := func(s string) {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" && !strings.HasSuffix(s, "@users.noreply.github.com") && !slices.Contains(k.lists.own, s) {
			k.lists.own = append(k.lists.own, s)
		}
	}
	short := func(s string) { // it stands in too many words to be looked for everywhere; =name in the list finds it as a word of its own
		s = strings.ToLower(s)
		listed := slices.ContainsFunc(k.lists.names.all, func(n name) bool { return strings.EqualFold(n.said, s) })
		if s != "" && !listed && !slices.Contains(k.short, s) {
			k.short = append(k.short, s)
		}
	}
	if u, err := whoami(); err == nil {
		n := u.Username[strings.LastIndexByte(u.Username, '\\')+1:] // a domain stands before it on Windows
		switch {
		case n == "root":
		case utf8.RuneCountInString(n) > 2:
			add(n)
		default:
			short(n)
		}
	}
	for _, h := range machines() {
		switch {
		case modelRE.MatchString(h):
		case utf8.RuneCountInString(h) > 4:
			add(strings.ReplaceAll(h, "’", "'")) // a Mac writes the curly one by itself, and who tells of it the straight one
			add(strings.ReplaceAll(h, "'", "’"))
		default:
			short(h)
		}
	}
	all, err := source.lines("log", "--all", "--format=%ae%n%ce")
	if err != nil {
		return err
	}
	tags, err := source.lines("for-each-ref", "--format=%(taggeremail:trim)", "refs/tags")
	if err != nil {
		return err
	}
	mail, _ := source.run("config", "user.email")
	for _, a := range slices.Concat(all, tags, []string{mail}) {
		if strings.Contains(a, "@") && (private || !slices.Contains(k.lists.allowed, strings.ToLower(a))) {
			add(a)
		}
	}
	slices.SortFunc(k.lists.own, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
	return nil
}

func isOf(file, entry string) bool {
	return file == entry || strings.HasSuffix(entry, "/") && strings.HasPrefix(file, entry)
}

// stays is whether file stays private wherever it is: a tool's own, at the top or below it.
func stays(file string) bool {
	file = strings.ToLower(file)
	for _, n := range never {
		if isOf(file, n) || strings.Contains("/"+file, "/"+n) && (strings.HasSuffix(n, "/") || strings.HasSuffix(file, "/"+n)) {
			return true
		}
	}
	return false
}

// excluded are the files of a commit of the private repository that stay there. Each line of the list has to name one.
func (k *look) excluded(ps *Problems, source repo, files []entry) (left map[string]bool, ok bool) {
	at := slices.IndexFunc(files, func(e entry) bool { return e.file == ExcludeFile })
	if at < 0 {
		ps.tell("make it at the private repository's top, and commit it: a file or a directory/ a line, or only # nothing, where all may be public",
			"there is no %s in the private repository's commit: what stays private is not known", ExcludeFile)
		return nil, false
	}
	var text string
	err := source.objects([]string{files[at].object}, func(_ int, o object) error { text = string(o.b); return nil })
	if ps.failed(err, "git fsck") {
		return nil, false
	}
	left = map[string]bool{}
	ok = true
	err = entries(ExcludeFile, text, func(line int, e string) {
		if !filepath.IsLocal(strings.TrimSuffix(e, "/")) || path.Clean(e) != strings.TrimSuffix(e, "/") {
			ps.tell("a file, or a directory with / at its end, from the repository's top", "%s:%d: no path below the top", ExcludeFile, line)
			ok = false
			return
		}
		k.listed = append(k.listed, e)
		if !slices.ContainsFunc(files, func(f entry) bool { return isOf(f.file, e) }) {
			ps.tell("mend the line, or take it out: a file that was renamed would become public", "%s:%d names nothing that the commit has", ExcludeFile, line)
			ok = false
		}
	})
	if ps.failed(err, "write it as UTF-8, as every other file here") {
		return nil, false
	}
	k.out = func(f string) bool {
		return stays(f) || slices.ContainsFunc(k.listed, func(e string) bool { return isOf(f, e) })
	}
	for _, f := range files {
		if k.out(f.file) {
			left[f.file] = true
		}
	}
	return left, ok
}

// goneNames are how a text may name what stays private: by its path, by the line of the list, and by its name alone where no public file
// has the same and it is no common word. The longest come first.
func (k *look) goneNames(files []entry, left map[string]bool) (all []gone) {
	ships := map[string]bool{}
	for _, f := range files {
		if !left[f.file] {
			ships[path.Base(f.file)] = true
		}
	}
	for _, e := range k.listed {
		if dir, is := strings.CutSuffix(e, "/"); is {
			all = append(all, gone{dir, false, true})
		}
	}
	for f := range left {
		all = append(all, gone{f, false, false})
		if b := path.Base(f); b != f && !ships[b] && strings.Contains(strings.TrimLeft(b, "."), ".") {
			all = append(all, gone{b, true, false})
		}
	}
	slices.SortFunc(all, func(a, b gone) int {
		if len(a.s) != len(b.s) {
			return len(b.s) - len(a.s)
		}
		return strings.Compare(a.s, b.s)
	})
	return slices.Compact(all)
}

// Looked is what Leaks saw, and what it found.
type Looked struct {
	Dir      string     `json:"dir"` // the repository's top, from ~; "" where its own name is private and nobody at a terminal reads it
	Commit   string     `json:"commit"`
	Commits  int        `json:"commits"`
	Files    int        `json:"files"` // contents, each once
	Tags     int        `json:"tags"`
	Names    int        `json:"names"` // how many private names were looked for
	Short    int        `json:"short"` // names of this machine and its user that are too short to be looked for everywhere, and are not on the list
	Linked   bool       `json:"linked"`
	Findings []*Finding `json:"findings"`
}

const (
	fixCommits = "commit something first"
	workers    = 3
)

// Leaks looks through everything that a push of rev would make public: each file as each commit has it, also what a later commit takes
// away, the files' names, messages, authors, and the tags on those commits; and the links of rev's Markdown.
func (r Repo) Leaks(rev string) (Looked, Problems) {
	var ps Problems
	k := r.begin(&ps, false)
	if k == nil {
		return Looked{Findings: []*Finding{}}, ps
	}
	l, err := k.leaks(rev)
	l.Dir, l.Short = r.Root, len(k.short)
	if home, _ := os.UserHomeDir(); home != "" && within(home, r.Root) {
		if rel, err := filepath.Rel(real(home), real(r.Root)); err == nil {
			l.Dir = "~/" + filepath.ToSlash(rel)
		}
	}
	if !r.Shown && k.tells(l.Dir) {
		l.Dir = ""
	}
	if !r.Shown {
		k.hideFinds(l.Findings)
	}
	ps.failed(err, "mend that and run it again: nothing is known until all of it was seen")
	k.hide(ps)
	return l, ps
}

// hide takes the words of a problem away where they hold a private name, and nobody at a terminal reads them.
func (k *look) hide(ps Problems) {
	home, _ := os.UserHomeDir()
	for i := range ps {
		if home != "" {
			ps[i].What = strings.ReplaceAll(strings.ReplaceAll(ps[i].What, home, "~"), filepath.ToSlash(home), "~") // git writes C:/Users/… for C:\Users\…
		}
		if !k.r.Told && k.tells(ps[i].What+"\n"+ps[i].Fix, "name", "user", "address", "not-shipped") {
			ps[i] = Problem{What: "something is wrong with what has a private name, which is not said here", Fix: "run it at a terminal"}
		}
	}
}

// tells is whether a text has a find of one of kinds in it, however it is written; of any kind where none is given.
func (k *look) tells(s string, kinds ...string) bool {
	c := k.scanner(nil)
	c.mail = true
	c.begin("", "")
	c.text(s, "", 0, 0)
	return slices.ContainsFunc(c.order, func(f *Finding) bool { return len(kinds) == 0 || slices.Contains(kinds, f.Kind) })
}

func (k *look) scanner(secrets func(file, object, how string, line int, b []byte)) *scanner {
	owner := strings.ToLower(k.owner)
	repo := strings.ToLower(k.name)
	host, _, _ := strings.Cut(strings.ToLower(k.home), "/")
	// the owner is known where the module's address has it, and nowhere else: whose account here is named so is told of
	known := append(k.lists.published(), host+"/"+owner, host+":"+owner, owner+"/"+repo)
	return &scanner{l: k.lists, owner: owner, repo: repo, gone: k.gone, known: known, secrets: secrets}
}

// unit is one thing for a scanner.
type unit struct {
	entry
	tag bool
}

func (k *look) leaks(rev string) (l Looked, err error) {
	l.Findings, l.Names, l.Linked = []*Finding{}, k.lists.Names(), k.private != ""
	if l.Commit, err = k.at.commit(rev); err != nil {
		return l, err
	}
	commits, err := k.at.lines("rev-list", "--reverse", "--topo-order", l.Commit)
	if err != nil {
		return l, err
	}
	files, err := k.at.changed(commits)
	if err != nil {
		return l, err
	}
	tags, err := k.at.tags("--merged=" + l.Commit)
	if err != nil {
		return l, err
	}
	l.Commits, l.Files, l.Tags = len(commits), len(files), len(tags)
	if len(files) == 0 {
		return l, errors.New("the commit has no file: nothing was looked at")
	}

	dir, done, err := temporary()
	if err != nil {
		return l, err
	}
	defer done()
	keep, err := newKeep(dir)
	if err != nil {
		return l, err
	}

	var all []unit
	for _, c := range commits {
		all = append(all, unit{entry: entry{commit: c, object: c, file: "commit " + c[:12]}})
	}
	for _, t := range tags {
		all = append(all, unit{entry: t, tag: true})
	}
	for _, f := range files {
		all = append(all, unit{entry: f})
	}
	hashes, at := []string{}, []int{}
	for i, u := range all {
		if u.mode != "name" && u.mode != "160000" {
			hashes, at = append(hashes, u.object), append(at, i)
		}
	}

	found := make([][]*Finding, len(all))
	jobs := make(chan func(*scanner))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			s := k.scanner(keep.add)
			for job := range jobs {
				job(s)
			}
		})
	}
	do := func(i int, o object) { jobs <- func(s *scanner) { found[i] = k.scan(s, all[i], o) } }
	for i, u := range all {
		if u.mode == "name" || u.mode == "160000" {
			do(i, object{})
		}
	}
	err = k.at.objects(hashes, func(i int, o object) error { do(at[i], o); return nil })
	close(jobs)
	wg.Wait()
	if err != nil {
		return l, err
	}
	for _, f := range found {
		l.Findings = append(l.Findings, f...)
	}
	secrets, err := k.secrets(keep)
	if err != nil {
		return l, err
	}
	l.Findings = append(l.Findings, secrets...)
	more, err := k.others(l.Commit, commits)
	if err != nil {
		return l, err
	}
	l.Findings = append(l.Findings, more...)
	return l, nil
}

// scan looks through one thing.
func (k *look) scan(s *scanner, u unit, o object) []*Finding {
	s.begin(u.file, u.object)
	switch {
	case u.mode == "name":
		s.text(u.file, "", 0, 0)
	case o.tooBig:
		s.tell("too-big", "", "", "", "", nil)
	case u.mode != "": // a file; an example of an address has to be known as one, wherever it is
		if k.private != "" && k.out(u.file) {
			s.tell("private-file", "", "", "", "", nil)
		}
		s.content(o.b, u.mode)
	default:
		if u.tag {
			s.text(u.file, "", 0, 0)
		}
		raw := string(o.b)
		if !utf8.ValidString(raw) {
			s.tell("unreadable", "", "words in another encoding than UTF-8", "", "", nil)
			latin := make([]rune, len(raw)) // most likely this one
			for i := range len(raw) {
				latin[i] = rune(raw[i])
			}
			s.named(string(latin), "in Latin-1", false, 0, nil)
		}
		head, message, _ := strings.Cut(strings.ToValidUTF8(raw, "\uFFFD"), "\n\n")
		s.text(head, "in its head", 0, 0)
		s.text(message, "", 1, 0)
		s.keep(o.b, "")
		headers(raw, func(key, v string) {
			if !slices.Contains(headerOK, key) {
				s.tell("unreadable", "", "a part of a head that is not known here: another encoding, or a tag inside a commit", "", "", nil)
			}
			if key != "author" && key != "committer" && key != "tagger" {
				return
			}
			if _, a, ok := person(v); !ok || !k.lists.public(a) && !emailRE.MatchString(strings.ToLower(a)) { // of the others text has told
				s.tell("address", a, "", "", "", nil)
			}
		})
	}
	all := s.end()
	for _, f := range all {
		f.Commit = u.commit
	}
	return all
}

// headerOK are the parts of a commit's or a tag's head that say nothing more than text has looked through.
var headerOK = []string{"tree", "parent", "author", "committer", "gpgsig", "gpgsig-sha256", "object", "type", "tag", "tagger"}

// others are what only the whole of it tells: links that lead nowhere, commits that are the private repository's.
func (k *look) others(tip string, commits []string) (all []*Finding, err error) {
	tell := func(f Finding) {
		f.Why, f.Count = kinds[f.Kind], 1
		if !k.lists.accepts(&f) {
			all = append(all, &f)
		}
	}
	if k.private != "" {
		out, err := k.private.raw(strings.NewReader(strings.Join(commits, "\n")+"\n"), "cat-file", "--batch-check=%(objecttype)")
		if err != nil {
			return nil, err
		}
		i := 0
		for l := range strings.Lines(out) {
			if strings.TrimSpace(l) == "commit" && i < len(commits) {
				tell(Finding{Kind: "private-commit", Commit: commits[i], Object: commits[i], File: "commit " + commits[i][:12]})
			}
			i++
		}
	}
	files, err := k.at.tree(tip)
	if err != nil {
		return nil, err
	}
	is, texts := map[string]bool{".": true}, map[string]string{}
	var md []entry
	for _, f := range files {
		for p := f.file; p != "."; p = path.Dir(p) {
			is[p] = true
		}
		if strings.HasSuffix(f.file, ".md") && f.mode != "160000" {
			md = append(md, f)
		}
	}
	hashes := make([]string, len(md))
	blob := map[string]string{}
	for i, f := range md {
		hashes[i], blob[f.file] = f.object, f.object
	}
	if err := k.at.objects(hashes, func(i int, o object) error { texts[md[i].file] = string(o.b); return nil }); err != nil {
		return nil, err
	}
	var dead []Finding
	links(texts, func(p string) bool { return is[p] }, k.home, func(file, to string, line int) {
		dead = append(dead, Finding{Kind: "dead-link", Commit: tip, File: file, Line: line, Text: to, Object: blob[file]})
	})
	slices.SortFunc(dead, func(a, b Finding) int { return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line)) })
	for _, f := range dead {
		tell(f)
	}
	return all, nil
}

// hideFinds takes out of findings what may be shown to a person at a terminal alone: what was found, and a name of a file or a tag that has a
// find in it, however it is written.
func (k *look) hideFinds(all []*Finding) {
	private := map[string]bool{}
	for _, f := range all {
		f.Text = ""
		if strings.HasPrefix(f.File, "commit ") && f.Commit == f.Object {
			continue
		}
		p, known := private[f.File]
		if !known {
			p = k.tells(f.File)
			private[f.File] = p
		}
		if p {
			what := "file"
			if strings.HasPrefix(f.File, "tag ") && f.Commit == "" {
				what = "tag"
			}
			f.File = fmt.Sprintf("%s %.12s", what, f.Object)
		}
	}
}
