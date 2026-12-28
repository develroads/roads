// Package release takes a repository of ours from its changesets to a version that anybody can check (docs/releasing.md). It asks git, go,
// gh and the tools pinned in the repository's tools/go.mod, and decides on what they say.
//
// Every part answers with all that is wrong at once, and changes nothing before it knows that nothing is.
package release

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// Approved is the variable without which nothing leaves the machine. It stops accidents. It is not the approval.
const Approved = "ROADS_RELEASE_APPROVED"

const (
	signers = "docs/release-signers" // who may sign, each line an address and a key: ssh-keygen(1), ALLOWED SIGNERS
	logName = "CHANGELOG.md"
)

// Problem is one thing that stops a release, and what to do about it.
type Problem = grammar.Problem

// Repo is the repository to be released.
type Repo struct {
	Root   string
	Conf   config.Config
	Say    io.Writer // what the gates and the tools print while they run
	Public Public
	git    string   // git's own directory of the clone this one was made of; "": it is one itself
	on     string   // the tree of trunk that this commit is to land on; "": it does not land
	mine   *os.File // what is locked while it is this landing's turn
}

// Problems gathers what is wrong.
type Problems []Problem

func (ps *Problems) tell(fix, what string, a ...any) {
	*ps = append(*ps, Problem{What: hush(fmt.Sprintf(what, a...)), Fix: hush(fix)})
}

// failed tells an error, where there is one.
func (ps *Problems) failed(err error, fix string) bool {
	if err != nil {
		ps.tell(fix, "%s", err)
	}
	return err != nil
}

func (r Repo) changes() changes.Repo {
	return changes.Repo{Root: r.Root, Module: r.Conf.Module, Library: r.Conf.Library}
}

var majorRE = regexp.MustCompile(`^v[2-9]\d*$|^v1\d+$`)

// home is the module's repository on GitHub, "owner/name".
func home(module string) (string, error) {
	part := strings.Split(module, "/")
	if len(part) == 4 && majorRE.MatchString(part[3]) {
		part = part[:3]
	}
	if len(part) != 3 || part[0] != "github.com" {
		return "", fmt.Errorf("%s is not the module at the top of a repository on GitHub, and roads releases no other", module)
	}
	return part[1] + "/" + part[2], nil
}

var originRE = regexp.MustCompile(`^(?:https://github\.com/|ssh://git@github\.com/|git@github\.com:)([^/]+/[^/]+?)(?:\.git)?/?$`)

// uninjected takes away what leads git from its environment: a git around this command, or its shell, may set anything by it, and for every git that
// is to come.
func uninjected() {
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); git.Led(k) {
			os.Unsetenv(k)
		}
	}
}

// origin holds what git calls origin to the module's own repository: a tag that is pushed elsewhere, such as to the private archive of what
// is public now, cannot be taken back either. It gives the address that a push goes to, once git's rules have rewritten it; nothing is asked
// of origin, or sent to it, but by that address.
func (r Repo) origin(ps *Problems) (url string) {
	uninjected()
	want, err := home(r.Conf.Module)
	if ps.failed(err, "mend \"module\" in "+config.Name) {
		return ""
	}
	const fix = "release from a clone of https://github.com/"
	to, err := git.Run(r.Root, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		ps.tell("git remote add origin https://github.com/"+want, "there is no origin")
		return ""
	}
	for u := range strings.Lines(to) {
		u = strings.TrimSpace(u)
		if m := originRE.FindStringSubmatch(u); m == nil || !strings.EqualFold(m[1], want) {
			ps.tell(fix+want, "origin is %s, and %s is at github.com/%s", u, r.Conf.Module, want)
			return ""
		}
	}
	if strings.Contains(to, "\n") {
		ps.tell("git config --unset-all remote.origin.pushurl", "origin has more than one address to push to: %s", strings.Fields(to))
		return ""
	}
	if err := git.Straight(r.Root, to); err != nil {
		if c, is := errors.AsType[*git.Crooked](err); is {
			ps.tell(c.Fix(), "git is set to lead what is for %s elsewhere: %s = %s", to, c.Key, c.Value)
		} else {
			ps.failed(err, "git config --list")
		}
		return ""
	}
	return to
}

func (r Repo) clean(ps *Problems) {
	s, err := r.changed(nil)
	if !ps.failed(err, "git status") && s != "" {
		ps.tell("commit it, or take it away", "the checkout has what is not committed:\n%s", s)
	}
	ps.failed(git.Shadowed(r.Root), git.FixShadow)
}

// remote is what origin has, asked now.
type remote struct {
	trunk string
	tags  map[string]string // a tag's own object, and under "v1.2.3^{}" the commit of a tag that is signed
	last  *changes.Version  // the newest release
}

func (r Repo) remote(url string) (o remote, err error) {
	if url == "" {
		return o, errors.New("origin was not asked: it is not the module's own repository")
	}
	out, err := r.remotely(url, "refs/heads/"+git.Trunk, "refs/tags/*")
	if err != nil {
		return o, err
	}
	o.tags = map[string]string{}
	for l := range strings.Lines(out) {
		hash, ref, _ := strings.Cut(strings.TrimSpace(l), "\t")
		if ref == "refs/heads/"+git.Trunk { // git gives every ref that ends so
			o.trunk = hash
		}
		tag, isTag := strings.CutPrefix(ref, "refs/tags/")
		if !isTag {
			continue
		}
		o.tags[tag] = hash
		if v, err := changes.ParseVersion(tag); err == nil && tag[0] == 'v' && (o.last == nil || slices.Compare(v[:], o.last[:]) > 0) {
			o.last = &v
		}
	}
	return o, nil
}

// onTrunk wants the checkout to be trunk, and trunk to be origin's.
func (r Repo) onTrunk(ps *Problems, o remote) (head string) {
	head, err := git.Run(r.Root, "rev-parse", "HEAD")
	if ps.failed(err, "git status") {
		return ""
	}
	at, err := git.Branch(r.Root)
	if !ps.failed(err, "git status") && at != git.Trunk {
		ps.tell("git switch "+git.Trunk, "this checkout is on %s, and a release begins and ends on %s", or(at, "no branch"), git.Trunk)
	} else if head != o.trunk {
		ps.tell("git pull --ff-only, or push what is reviewed", "%s here is %.12s, and origin's is %s", git.Trunk, head, or(o.trunk[:min(12, len(o.trunk))], "not there"))
	}
	return head
}

// follows wants the newest release of origin to be prev, the one the changelog has below v.
func follows(ps *Problems, o remote, v changes.Version, prev *changes.Version) {
	const fix = "one of the two is not this repository's; a public repository that began anew begins its changelog anew"
	switch {
	case o.last != nil && *o.last == v: // told by who asks for a version that is out
	case prev == nil && o.last != nil:
		ps.tell(fix, "%s has no release below v%s, and origin has v%s", logName, v, *o.last)
	case prev != nil && (o.last == nil || *o.last != *prev):
		has := "none"
		if o.last != nil {
			has = "v" + o.last.String()
		}
		ps.tell(fix, "%s has v%s below v%s, and origin's newest release is %s", logName, *prev, v, has)
	}
}

func or(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

// before is the name of the release before, "" where there is none.
func before(prev *changes.Version) string {
	if prev == nil {
		return ""
	}
	return "v" + prev.String()
}

// section is v's own of the changelog, and the release before it. It wants v to be the newest, and no changeset left.
func (r Repo) section(ps *Problems, v changes.Version) (text string, prev *changes.Version) {
	all, intro, err := r.changes().Load()
	ps.failed(err, "mend what is named")
	if len(all) > 0 || intro != "" {
		ps.tell("prepare the release again, with them: roads release prepare", "changesets are left in .changes, and v%s does not tell of them", v)
	}
	b, err := os.ReadFile(filepath.Join(r.Root, logName))
	if ps.failed(err, "roads release prepare") {
		return "", nil
	}
	old, has, err := changes.Previous(string(b), v)
	if ps.failed(err, "roads release prepare writes its section, on a branch that then lands on "+git.Trunk) {
		return "", nil
	}
	if has {
		prev = &old
	}
	if !changes.Succeeds(prev, v) {
		ps.tell("roads release prepare names the next one", "v%s does not come after %s: a version is the next patch, the next minor, or v1.0.0 after a v0", v, or(before(prev), "nothing"))
	}
	text, err = changes.Notes(string(b), v)
	ps.failed(err, "mend "+logName+": these words go into the tag and onto the page, and stay there")
	return text, prev
}

// Prepared is a release that waits on its branch, or would.
type Prepared struct {
	Version string `json:"version"`
	Branch  string `json:"branch"`
	Dir     string `json:"dir"`
	Section string `json:"section"`
	Done    bool   `json:"done"`
}

// Prepare makes the release's branch, in a worktree of its own, with one commit: the section of the changelog, and no changeset. want may be
// "". Where dry is set nothing is made.
func (r Repo) Prepare(want string, dry bool) (p Prepared, ps Problems) {
	url := r.origin(&ps)
	r.clean(&ps)
	if url == "" {
		return p, ps
	}
	r.line("== this asks origin, %s", url)
	o, err := r.remote(url)
	if ps.failed(err, "git ls-remote origin") {
		return p, ps
	}
	head := r.onTrunk(&ps, o)
	day := time.Now().UTC().Format(time.DateOnly)
	v, section, log, err := r.changes().Next(want, day)
	if ps.failed(err, "roads release status; roads change adds a changeset") {
		return p, ps
	}
	name := "v" + v.String()
	var prev *changes.Version
	if old, released := changes.Last(log); released {
		prev = &old
	}
	if o.tags[name] != "" {
		ps.tell("git pull --ff-only", "origin has %s already", name)
	}
	follows(&ps, o, v, prev)

	scope := "repo"
	if !slices.Contains(r.Conf.Scopes, scope) {
		scope = r.Conf.Scopes[0]
	}
	common, err := r.clone()
	if ps.failed(err, "git status") {
		return p, ps
	}
	p = Prepared{Version: name, Section: section, Branch: "chore/" + scope + "/xxx-release-" + strings.ReplaceAll(name, ".", "-"),
		Dir: filepath.Join(filepath.Dir(common)+"-wt", "release-"+name)}
	_, noBranch := git.Run(r.Root, "rev-parse", "-q", "--verify", "refs/heads/"+p.Branch)
	_, noDir := os.Lstat(p.Dir)
	if noBranch == nil || noDir == nil {
		ps.tell(fmt.Sprintf("to begin again, once nothing in it is wanted: git worktree remove -f -f %s; git worktree prune; git branch -D %s", quoted(p.Dir), quoted(p.Branch)),
			"%s was prepared before: %s, %s", name, p.Branch, p.Dir)
	}
	if len(ps) > 0 {
		return p, ps // the API is asked last: it takes seconds, and needs what is above
	}
	s, done, err := r.fresh()
	defer done()
	if ps.failed(err, "git status") {
		return p, ps
	}
	s.api(&ps, url, v, prev, section)
	if len(ps) > 0 || dry {
		return p, ps
	}

	message := "chore(" + scope + "): release " + name + "\n"
	made := func() error {
		if _, err := git.Run(r.Root, "worktree", "add", "-q", "-b", p.Branch, p.Dir, head+"^{commit}"); err != nil {
			return err
		}
		if _, err := (changes.Repo{Root: p.Dir, Module: r.Conf.Module, Library: r.Conf.Library}).Prepare(want, day); err != nil {
			return err
		}
		if _, err := git.Run(p.Dir, "add", "--", logName, ".changes"); err != nil {
			return err
		}
		_, err := command(p.Dir, nil, message, "git", "commit", "-q", "-F", "-")
		return err
	}
	if err := made(); err != nil {
		_, one := git.Run(r.Root, "worktree", "remove", "-f", "-f", p.Dir)
		_, two := git.Run(r.Root, "branch", "-D", p.Branch)
		fix := "mend that and run it again: the branch and the worktree it had begun are taken away again"
		if one != nil || two != nil {
			fix = "mend that, and see what is left: " + p.Dir + ", " + p.Branch
		}
		ps.tell(fix, "%s", err)
		return p, ps
	}
	p.Done = true
	return p, ps
}

// Status is where the next release stands.
type Status struct {
	State   string      `json:"state"` // "nothing", "changes": changesets wait, "prepared": the changelog has a version with no tag here
	Version string      `json:"version"`
	Section string      `json:"section"`
	Code    string      `json:"code"`
	Gates   []GateState `json:"gates"`
}

// Status asks nobody but this checkout, and its last commit.
func (r Repo) Status() (s Status, ps Problems) {
	b, err := os.ReadFile(filepath.Join(r.Root, logName))
	if ps.failed(err, "begin one, with a line ## [Unreleased]") {
		return s, ps
	}
	all, intro, err := r.changes().Load()
	if ps.failed(err, "mend what is named") {
		return s, ps
	}
	s.State = "nothing"
	last, released := changes.Last(string(b))
	_, untagged := git.Run(r.Root, "rev-parse", "-q", "--verify", "refs/tags/v"+last.String())
	switch {
	case released && untagged != nil && len(all) == 0 && intro == "":
		s.State, s.Version = "prepared", "v"+last.String()
		s.Section, err = changes.Notes(string(b), last)
		ps.failed(err, "mend "+logName)
	case intro != "" || slices.ContainsFunc(all, func(c changes.Change) bool { return c.Kind != "none" }):
		v, section, _, err := r.changes().Next("", time.Now().UTC().Format(time.DateOnly))
		if !ps.failed(err, "that is a maintainer's to decide") {
			s.State, s.Version, s.Section = "changes", "v"+v.String(), section
		}
	}
	files, err := r.files()
	if ps.failed(err, "git status") {
		return s, ps
	}
	env, err := r.env()
	if ps.failed(err, "go env") {
		return s, ps
	}
	if s.Code, err = r.code(env, files); ps.failed(err, "go list ./...") {
		return s, ps
	}
	s.Gates = r.gates(&ps, env, files, s.Code)
	return s, ps
}

var errChanged = errors.New("the code changed while it was checked")
