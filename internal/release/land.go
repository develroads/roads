package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/docs"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// Merge is the variable without which trunk does not move. It stops accidents. It is not the approval.
const Merge = "ROADS_MERGE_APPROVED"

const (
	trunkRef = "refs/heads/" + git.Trunk
	madeRef  = "refs/roads/land/" // and the branch's name: the commit that is to land, so that git keeps it
	asked    = "refs/heads/land/" // at origin, and the branch's name: where GitHub looks at that commit
)

// Landing is what a landing is asked for.
type Landing struct {
	Branch  string        // "": the one that is checked out
	Message string        // "": the branch's own
	Limit   time.Duration // how long the gates may take together, and GitHub after them
}

// Landed is what a landing did.
type Landed struct {
	Branch  string      `json:"branch"`
	Tip     string      `json:"tip"`     // the branch's last commit
	Commit  string      `json:"commit"`  // what lands, "" where none was made
	Message string      `json:"message"` // its message, or the draft of one
	Draft   string      `json:"draft"`   // the file that holds the draft, "" where none is needed
	Log     string      `json:"log"`     // what the gates print, for who looks on
	Gates   []GateState `json:"gates"`
	There   bool        `json:"there"` // origin's trunk has it, whatever became of the one here
	Landed  bool        `json:"landed"`
	Removed bool        `json:"removed"` // the branch and its worktree
	Notes   []string    `json:"notes"`   // what else is to be known
}

func (d *Landed) note(format string, a ...any) {
	d.Notes = append(d.Notes, hush(fmt.Sprintf(format, a...)))
}

// pause is where a test stops a landing.
var pause = func(string) {}

// The times of a landing; a test has less of it.
var (
	beat = 30 * time.Second // between two lines that say how long a gate has run
	poll = 20 * time.Second // between two questions to GitHub

	start = 2 * time.Minute // how long GitHub may take to begin a workflow that is there
)

// Land brings a branch into trunk as one commit: made on top of trunk apart from every checkout, passed by the gates, shown to GitHub where
// there is an origin, and only then trunk, moved to that very commit. What was begun before is gone on with.
func (r Repo) Land(l Landing) (d Landed, ps Problems) {
	d.Notes, d.Gates = []string{}, []GateState{}
	uninjected()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	p := r.begin(&d, &ps, l.Branch)
	if len(ps) > 0 {
		return d, ps
	}
	if before := r.before(p); before != "" {
		d.Commit, p.commit = before, before
		if r.lost(&ps, p, landing{p.tip, before, p.branch}); len(ps) > 0 {
			return d, ps
		}
		d.Message, _ = git.Raw(r.Root, "log", "-1", "--encoding=UTF-8", "--format=%B", before)
		return d, r.finish(ctx, &d, p)
	}
	common, err := r.clone()
	if ps.failed(err, "git status") {
		return d, ps
	}
	dir := filepath.Join(common, "roads", "land")
	if ps.failed(os.MkdirAll(dir, 0o755), "git status") {
		return d, ps
	}
	file := filepath.Join(dir, asFile(p.branch))

	s := r.squash(&ps, p, l.Message)
	d.Message = s.message
	if len(ps) == 0 && s.draft {
		d.Draft = r.draft(&ps, file+".txt", s.message)
		ps.tell("finish it, and then: roads land "+quoted(p.branch)+" --message "+quoted(d.Draft), "%d commits become one, and what it says is for a person to write: a draft is made", s.steps)
	}
	if len(ps) > 0 {
		return d, ps
	}
	p.commit = r.make(&ps, p, s)
	d.Commit = p.commit
	if len(ps) > 0 {
		return d, ps
	}
	if r.lent(&d, &ps, p); len(ps) > 0 {
		return d, ps
	}
	done := r.turn(ctx, &ps, p.branch) // another landing may be writing there
	r.room(&ps, p)
	done()
	if len(ps) > 0 {
		return d, ps
	}
	pause("made")

	d.Log = file + ".log"
	log, err := os.Create(d.Log)
	if ps.failed(err, "see what is wrong with that file") {
		return d, ps
	}
	defer log.Close()
	r.Say = &shown{to: []io.Writer{r.Say, log}}
	d.Gates = r.judge(ctx, &d, &ps, p, l.Limit)
	if len(ps) > 0 {
		return d, ps
	}
	pause("passed")
	if merging(&ps, p.branch); len(ps) > 0 {
		return d, ps
	}
	if p.to != "" {
		p.asks = true
		if _, ps = r.send(p); len(ps) > 0 {
			return d, ps
		}
		pause("shown")
		p.asks = false
		if ps = r.wait(ctx, p, l.Limit); len(ps) > 0 {
			return d, ps
		}
		pause("green")
	}
	if ctx.Err() != nil {
		ps.tell("run it again: it goes on where it was", "stopped before %s was moved: %v", git.Trunk, context.Cause(ctx))
		return d, ps
	}
	// noted first: who comes after a kill finds by it that the branch has landed, once trunk holds that commit
	if ps.failed(r.noted(p), "see what is wrong with that file") {
		return d, ps
	}
	pause("noted")
	if p.to != "" {
		if _, ps = r.send(p); len(ps) > 0 {
			return d, ps
		}
		pause("sent")
	}
	return d, r.finish(ctx, &d, p)
}

// merging wants the variable, which is on the command alone that lands.
func merging(ps *Problems, branch string) {
	if os.Getenv(Merge) != "1" {
		ps.tell(Merge+"=1 before this command alone, by who may land it. The variable stops accidents, it is no approval. What has passed is not run again",
			"%s has not landed: %s is not 1", branch, Merge)
	}
}

// ref is what a ref has here, "" where it is not there. It is taken whole: git would find a tag, or another branch, by a shorter name.
func (r Repo) ref(name string) string {
	id, err := git.Run(r.Root, "show-ref", "--verify", "--hash", name)
	if err != nil {
		return ""
	}
	return id
}

// holds is whether the commit new has old among its ancestors, or is it.
func (r Repo) holds(new, old string) bool {
	_, err := git.Run(r.Root, "merge-base", "--is-ancestor", old, new)
	return err == nil
}

// begin finds the branch and trunk, and all that stands in the way before anything is made.
func (r Repo) begin(d *Landed, ps *Problems, branch string) (p parcel) {
	if branch == "" {
		var err error
		if branch, err = git.Branch(r.Root); ps.failed(err, "git status") {
			return p
		}
	}
	d.Branch = branch
	if shows(ps, "the branch's name", branch, "git branch -m"); strings.ContainsFunc(branch, unicode.IsSpace) { // where a push begins and ends a blank divides
		ps.tell("git branch -m", "the branch's name has a blank in it: %q", branch)
	}
	if len(*ps) > 0 {
		return p
	}
	if branch == "" || branch == git.Trunk {
		ps.tell("roads land <branch>", "this checkout is on %s, and no other branch is named", or(branch, "no branch"))
		return p
	}
	p = parcel{branch: branch, name: branch, tip: r.ref("refs/heads/" + branch), base: r.ref(trunkRef)}
	d.Tip = p.tip
	if p.tip == "" {
		where := ""
		for _, l := range r.landings() {
			if l.branch == branch && r.ref(trunkRef) != "" && r.holds(trunkRef, l.commit) {
				where = ". One of that name has landed, as " + l.commit
			}
		}
		ps.tell("git branch", "there is no branch %s here%s", branch, where)
	}
	if p.base == "" {
		ps.tell("git branch "+git.Trunk+" origin/"+git.Trunk, "there is no %s here", git.Trunk)
	}
	remotes, err := git.Run(r.Root, "remote")
	if ps.failed(err, "git remote") || len(*ps) > 0 {
		return p
	}
	if slices.Contains(strings.Fields(remotes), "origin") {
		here := p.base
		if p.to = r.origin(ps); p.to == "" {
			return p
		}
		r.line("== this asks origin, %s, and by gh github.com", p.to)
		const there = "refs/remotes/origin/" + git.Trunk
		if _, err := command(r.Root, nil, "", "git", "-c", "core.hooksPath="+os.DevNull, "fetch", "-q", "--no-tags", p.to, "+"+trunkRef+":"+there); ps.failed(err, "git fetch origin") {
			return p
		}
		if p.base = r.ref(there); !r.holds(p.base, here) {
			ps.tell("push what was reviewed, or take it back: git log origin/"+git.Trunk+".."+git.Trunk, "%s here has what origin's has not", git.Trunk)
		}
	} else {
		d.note("there is no origin: %s moves here alone", git.Trunk)
	}
	r.whole(ps, branch)
	return p
}

// checkout is a worktree, as git lists them.
type checkout struct {
	dir, branch  string // branch: with refs/heads/, "" where there is none
	main, locked bool
}

func (r Repo) checkouts() (all []checkout, err error) {
	list, err := git.List(r.Root, "worktree", "list", "--porcelain", "-z")
	for _, l := range list {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "worktree":
			all = append(all, checkout{dir: v, main: len(all) == 0})
		case "branch":
			all[len(all)-1].branch = v
		case "locked":
			all[len(all)-1].locked = true
		}
	}
	// one whose directory was taken away holds nothing. Where it is locked, or what it stood in is not there either, a disk may be away.
	return slices.DeleteFunc(all, func(c checkout) bool {
		_, err := os.Stat(c.dir)
		_, above := os.Stat(filepath.Dir(c.dir))
		return errors.Is(err, os.ErrNotExist) && !c.locked && above == nil
	}), err
}

// gone is whether a checkout that is listed is not there.
func (c checkout) gone() bool { _, err := os.Stat(c.dir); return err != nil }

// under is what git is in the middle of in a checkout, as far as it has to do with the branch: it is on it, or will move it when it ends. The branch
// may be checked out nowhere meanwhile. It is asked of git's own directory for that checkout, which is there also where the checkout is not.
func (r Repo) under(c checkout, branch string) (string, error) {
	at, err := r.clone()
	if err != nil {
		return "", err
	}
	if !c.main {
		all, _ := filepath.Glob(filepath.Join(at, "worktrees", "*", "gitdir"))
		i := slices.IndexFunc(all, func(f string) bool {
			b, _ := os.ReadFile(f)
			to := strings.TrimSpace(string(b))
			if !filepath.IsAbs(to) {
				to = filepath.Join(filepath.Dir(f), to)
			}
			return filepath.Dir(filepath.Clean(to)) == filepath.Clean(filepath.FromSlash(c.dir))
		})
		if i < 0 {
			return "", fmt.Errorf("git has no directory for the worktree %s", c.dir)
		}
		at = filepath.Dir(all[i])
	}
	for _, v := range []struct{ file, what string }{{"rebase-merge", "a rebase"}, {"rebase-apply", "a rebase or git am"}, {"BISECT_LOG", "a bisect"},
		{"MERGE_HEAD", "a merge"}, {"CHERRY_PICK_HEAD", "a cherry-pick"}, {"REVERT_HEAD", "a revert"}, {"sequencer", "a cherry-pick or a revert"}} {
		if _, err := os.Lstat(filepath.Join(at, v.file)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if c.branch == "refs/heads/"+branch {
			return v.what, nil
		}
		for _, f := range []string{v.file + "/head-name", v.file + "/update-refs", "BISECT_START"} { // whose it is, where it is checked out nowhere
			b, _ := os.ReadFile(filepath.Join(at, f))
			for l := range strings.Lines(string(b)) {
				if strings.TrimPrefix(strings.TrimSpace(l), "refs/heads/") == branch {
					return v.what, nil
				}
			}
		}
	}
	return "", nil
}

// whole wants all that is in the branch's worktree to be in the branch: what is forgotten there would not land, and nobody would see it. It wants
// no ref either that git would take for a commit or for trunk.
func (r Repo) whole(ps *Problems, branch string) {
	ps.failed(git.Shadowed(r.Root), git.FixShadow)
	all, err := r.checkouts()
	ps.failed(err, "git worktree list")
	for _, c := range all {
		what, err := r.under(c, branch)
		if !ps.failed(err, "git worktree list") && what != "" {
			ps.tell("end it there: git status says how", "%s is in the middle of %s in %s", branch, what, c.dir)
		}
		if c.branch != "refs/heads/"+branch {
			continue
		}
		if c.gone() {
			ps.tell("bring it back: a disk may be away. If it is gone for good: git worktree unlock "+quoted(c.dir)+"; git worktree prune", "%s is checked out in %s, which is not there: what is not committed in it cannot be seen", branch, c.dir)
			continue
		}
		left, err := Repo{Root: c.dir}.changed(nil)
		if !ps.failed(err, "git status") && left != "" {
			ps.tell("commit it, or take it away", "%s has what is not committed, and would not land:\n%s", c.dir, left)
		}
		hidden, err := overlooked(c.dir)
		if !ps.failed(err, "git status") && len(hidden) > 0 {
			ps.tell("git update-index --no-assume-unchanged --no-skip-worktree <file>, and see git status", "in %s git is told to overlook what has changed: %s", c.dir, strings.Join(hidden, ", "))
		}
	}
}

// lent wants the commits of submodules that the branch brings to be there for others too. One that only the branch's worktree has goes with it, and
// trunk names then what nobody can fetch.
func (r Repo) lent(d *Landed, ps *Problems, p parcel) {
	list, err := git.List(r.Root, "diff-tree", "-r", "-z", "--no-renames", "--ignore-submodules=none", p.base, p.commit)
	all, err2 := r.checkouts()
	if ps.failed(errors.Join(err, err2), "git diff-tree") {
		return
	}
	i := slices.IndexFunc(all, func(c checkout) bool { return c.branch == "refs/heads/"+p.branch })
	for ; len(list) > 1; list = list[2:] {
		w, name := strings.Fields(list[0]), list[1] // :MODE MODE HASH HASH X
		if len(w) != 5 || w[1] != "160000" {
			continue
		}
		id, seen := w[3], ""
		if i >= 0 {
			sub := filepath.Join(all[i].dir, name)
			_, none := os.Lstat(filepath.Join(sub, ".git"))
			cut, err := git.Run(sub, "rev-parse", "--is-shallow-repository")
			if none == nil && err == nil && cut == "false" {
				if seen, err = git.Run(sub, "for-each-ref", "--count=1", "--format=seen", "--contains="+id, "refs/remotes", "refs/tags"); err == nil && seen == "" {
					ps.tell("git -C "+quoted(sub)+" push, to a branch there, and run it again", "the submodule %s is to be at %.12s, and no branch of its remote and no tag has that: it is in the branch's worktree alone, and nobody could fetch it", name, id)
					continue
				}
			}
		}
		if seen == "" {
			d.note("whether others can fetch the commit %.12s of the submodule %s is not known: it is not checked out whole beside the branch", id, name)
		}
	}
}

// overlooked are the files that differ from what is committed, and of which git was told not to say so.
func overlooked(dir string) (all []string, err error) {
	list, err := git.List(dir, "ls-files", "-v", "-z")
	for _, l := range list {
		tag, name, _ := strings.Cut(l, " ")
		if tag != "S" && tag == strings.ToUpper(tag) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil && tag == "S" { // a sparse checkout has no such file
			continue
		}
		all = append(all, name)
	}
	if err != nil || len(all) == 0 {
		return nil, err
	}
	differs, err := unlike(dir, "HEAD") // by what they hold, by whether they may be run, and by what they are
	return slices.DeleteFunc(all, func(name string) bool { return !slices.Contains(differs, name) }), err
}

// landing is a line of what is noted: the branch's last commit, and what it landed as.
type landing struct{ tip, commit, branch string }

var landingRE = regexp.MustCompile(`^([0-9a-f]{40,64}) ([0-9a-f]{40,64}) (\S+)$`)

func (r Repo) landings() (all []landing) {
	name, err := r.memory("../landed")
	b, err2 := os.ReadFile(name)
	if err != nil || err2 != nil {
		return nil // none has landed
	}
	for l := range strings.Lines(string(b)) {
		if m := landingRE.FindStringSubmatch(strings.TrimSuffix(l, "\n")); m != nil { // a line that a kill has cut is none
			all = append(all, landing{m[1], m[2], m[3]})
		}
	}
	return all
}

// noted is told before trunk moves. A line whose commit trunk does not hold says nothing.
func (r Repo) noted(p parcel) error {
	name, err := r.memory("../landed")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\n" + p.tip + " " + p.commit + " " + p.branch + "\n") // on a line of its own, whatever stands above
	return errors.Join(err, f.Close())
}

// before is the commit that this very branch has landed as, "" where it has not.
func (r Repo) before(p parcel) string {
	for _, l := range r.landings() {
		if l.tip == p.tip && l.branch == p.branch && r.holds(p.base, l.commit) {
			return l.commit
		}
	}
	return ""
}

// lost tells it where trunk has not, or not for certain, all that a landing brought: it holds the commit for ever, also when what that did was
// taken back since. What to do then is for a person to say.
func (r Repo) lost(ps *Problems, p parcel, l landing) {
	there, err := r.hasAll(p.base, l.commit)
	if ps.failed(err, "git show "+l.commit) || there {
		return
	}
	from, err := git.Run(r.Root, "merge-base", l.commit+"^1", l.tip)
	if ps.failed(err, "git show "+l.commit) {
		return
	}
	other := "If nothing of it is to land: git branch -D " + quoted(p.branch)
	if l.tip != p.tip {
		other = fmt.Sprintf("Or, to land without it: git rebase --onto %s %.12s", git.Trunk, l.tip)
	}
	ps.tell(fmt.Sprintf("see git log %.12s..%s. Then, where the branch is checked out, to land it again: git rebase --onto %s %.12s. %s", l.commit, git.Trunk, git.Trunk, from, other),
		"%s has landed as %.12s, and %s has not all of that now: it was taken back, or changed since", l.branch, l.commit, git.Trunk)
}

// hasAll is whether trunk has all that a commit did: to do it once more changes nothing.
func (r Repo) hasAll(trunk, commit string) (bool, error) {
	if trunk == commit {
		return true, nil
	}
	is, err := git.Run(r.Root, "rev-parse", trunk+"^{tree}")
	if err != nil {
		return false, err
	}
	tree, _, err := r.merged(commit+"^1", trunk, commit)
	return err == nil && tree == is, err // no tree: the same lines were changed since
}

// merged is the tree of two commits brought together, since from, or since they parted where from is "". Where they have changed the same lines
// there is none, but the files. It is done in a place without settings: a merge driver of this clone could leave out what one of the two has,
// and nobody would see it. What .gitattributes says is trunk's.
func (r Repo) merged(from, trunk, commit string) (tree string, files []string, err error) {
	common, err := r.clone()
	format, err2 := git.Run(r.Root, "rev-parse", "--show-object-format")
	dir, err3 := os.MkdirTemp("", "roads")
	if err := errors.Join(err, err2, err3); err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(dir)
	if _, err = command(dir, plain(), "", "git", "init", "-q", "--bare", "--object-format="+format); err != nil {
		return "", nil, err
	}
	env := append(plain(), "GIT_OBJECT_DIRECTORY="+filepath.Join(common, "objects"))
	cut := filepath.Join(common, "shallow")
	if _, err := os.Lstat(cut); err == nil {
		env = append(env, "GIT_SHALLOW_FILE="+cut)
	}
	args := []string{"--attr-source=" + trunk + "^{tree}", "merge-tree", "--write-tree", "-z", "--name-only", "--no-messages"}
	if from != "" {
		args = append(args, "--merge-base="+from+"^{commit}")
	}
	out, err := command(dir, env, "", "git", append(args, trunk+"^{commit}", commit+"^{commit}")...)
	all := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 && len(all) > 1 {
		return "", all[1:], nil
	}
	return all[0], nil, err
}

// step is a commit of the branch.
type step struct {
	name, mail, when, text string
	m                      grammar.Message
}

// squashed is the commit that is to be.
type squashed struct {
	tree, message string
	name, mail    string // whose it is
	when          string
	steps         int
	draft         bool // the message is to be finished
}

// squash works out the commit. text is its message, "" where the branch's own is wanted.
func (r Repo) squash(ps *Problems, p parcel, text string) (s squashed) {
	from, err := git.Run(r.Root, "merge-base", p.base, p.tip)
	if cut, _ := git.Run(r.Root, "rev-parse", "--is-shallow-repository"); err != nil && cut == "true" {
		ps.tell("git fetch --unshallow, and run it again", "this clone is shallow, and is cut off above the commit where %s left %s: what the branch changes cannot be told", p.branch, git.Trunk)
		return s
	}
	if err != nil {
		ps.tell("is it a branch of this repository?", "%s and %s have no commit in common", p.branch, git.Trunk)
		return s
	}
	usual := from
	for _, l := range r.landings() { // it is built on a branch that has landed: what that one brought is no part of it, as long as trunk has it
		if l.tip == p.tip || !r.holds(p.base, l.commit) || !r.holds(p.tip, l.tip) || !r.holds(l.tip, usual) {
			continue
		}
		if r.lost(ps, p, l); len(*ps) > 0 {
			return s
		}
		if r.holds(l.tip, from) {
			from = l.tip
		}
	}
	since := ""
	if from != usual {
		since = from
	}
	list, err := git.List(r.Root, "log", "-z", "--reverse", "--topo-order", "--no-merges", "--encoding=UTF-8", "--date=raw",
		"--format=%an%n%ae%n%ad%n%B", from+".."+p.tip, "^"+p.base)
	if ps.failed(err, "git log") {
		return s
	}
	var steps []step
	for _, l := range list {
		w := strings.SplitN(l, "\n", 4)
		if len(w) != 4 {
			ps.tell("git log", "git log: not understood: %q", l)
			return s
		}
		one := step{name: w[0], mail: w[1], when: w[2], text: w[3]}
		one.m, _ = grammar.Commit([]byte(one.text), grammar.Rules{Contributor: true})
		steps = append(steps, one)
		shows(ps, "whose commit it is, on the branch", one.name+" <"+one.mail+">", "git rebase -i, and there: git commit --amend --author='<name> <address>'")
	}
	if len(*ps) > 0 {
		return s
	}
	s.tree, list, err = r.merged(since, p.base, p.tip)
	if ps.failed(err, "git merge-tree") {
		return s
	} else if len(list) > 0 {
		how := "git rebase " + git.Trunk
		if from != usual {
			how = "git rebase --onto " + git.Trunk + " " + from[:12]
		}
		ps.tell("bring it up to date where it is checked out, and run it again: "+how, "%s and %s have changed the same lines: %s",
			p.branch, git.Trunk, strings.Join(list, ", "))
		return s
	}
	if is, err := git.Run(r.Root, "rev-parse", p.base+"^{tree}"); ps.failed(err, "git show "+git.Trunk) || is == s.tree {
		if err == nil {
			ps.tell("git branch -D "+quoted(p.branch)+", if that is so", "%s holds nothing that %s has not", p.branch, git.Trunk)
		}
		return s
	}
	if len(steps) == 0 {
		ps.tell(fmt.Sprintf("make a commit of it, where the branch is checked out: git reset --soft %.12s, and git commit", from), "what %s changes is in a merge alone, and no commit says what it is", p.branch)
		return s
	}
	conf, err := r.settingsOf(s.tree)
	if ps.failed(err, "commit it on the branch") {
		return s
	}
	specs, err := git.List(r.Root, "ls-tree", "-z", "--name-only", s.tree+":"+docs.Specs) // none: the directory is not there
	wording(ps, &s, steps, r.house(), p.branch, text, conf, err == nil && slices.ContainsFunc(specs, docs.IsPaper))
	return s
}

// settingsOf are the settings that a commit or a tree has.
func (r Repo) settingsOf(tree string) (c config.Config, err error) {
	b, err := git.Raw(r.Root, "cat-file", "blob", tree+":"+config.Name)
	if err == nil {
		c, err = config.Read([]byte(b))
	}
	return c, err
}

// make makes the commit, or takes the one that an earlier run has made: GitHub's answer is for that one alone.
func (r Repo) make(ps *Problems, p parcel, s squashed) string {
	me, err := git.Run(r.Root, "var", "GIT_COMMITTER_IDENT")
	if ps.failed(err, "git config user.email") {
		return ""
	}
	me = me[:strings.LastIndexByte(me, '>')+1]
	if shows(ps, "who lands it", me, "git config user.name, and user.email"); len(*ps) > 0 {
		return ""
	}
	const form = "--format=%T%n%P%n%an%n%ae%n%ad%n%cn <%ce>%n%B"
	want := strings.Join([]string{s.tree, p.base, s.name, s.mail, s.when, me, s.message}, "\n")
	ref := madeRef + p.branch
	old := r.ref(ref)
	if old != "" {
		if is, err := git.Raw(r.Root, "log", "-1", "--date=raw", "--encoding=UTF-8", form, old); err == nil && strings.TrimRight(is, "\n") == strings.TrimRight(want, "\n") {
			return old
		}
	}
	args := []string{"commit-tree", s.tree, "-p", p.base + "^{commit}"}
	if sign, _ := git.Run(r.Root, "config", "--type=bool", "commit.gpgSign"); sign == "true" { // git commit would, and commit-tree does not
		args = append(args, "-S")
	}
	env := append(os.Environ(), "GIT_AUTHOR_NAME="+s.name, "GIT_AUTHOR_EMAIL="+s.mail, "GIT_AUTHOR_DATE=@"+s.when, "GIT_COMMITTER_DATE=")
	id, err := command(r.Root, env, s.message, "git", args...)
	if ps.failed(err, "nothing was changed; mend that and run it again") {
		return ""
	}
	id = strings.TrimSpace(id)
	_, err = git.Run(r.Root, "update-ref", ref, id)
	ps.failed(err, "nothing was changed; mend that and run it again")
	return id
}

// room wants trunk's checkout to be able to follow: git writes over nothing that is not committed there, and that is better known before the
// gates have run than after. half are the files that a landing that was killed there has written, and that git does not know of: they are the
// commit's, to the byte.
func (r Repo) room(ps *Problems, p parcel) (half []string) {
	here := r.ref(trunkRef)
	all, err := r.checkouts()
	if ps.failed(err, "git worktree list") {
		return nil
	}
	all = slices.DeleteFunc(all, func(c checkout) bool { return c.branch != trunkRef })
	if len(all) == 0 {
		return nil
	}
	dir := all[0].dir
	if len(all) > 1 {
		ps.tell("git worktree list: one of them is enough", "%s is checked out twice, and only one can be moved with it", git.Trunk)
		return nil
	}
	if all[0].gone() {
		ps.tell("bring it back: a disk may be away. If it is gone for good: git worktree unlock "+quoted(dir)+"; git worktree prune", "%s is checked out in %s, which is not there", git.Trunk, dir)
		return nil
	}
	if lock, err := idle(dir); ps.failed(err, "git status") {
		return nil
	} else if lock != "" {
		ps.tell("see whether a git, an editor or another program is at work in "+quoted(dir)+". If none is: rm "+quoted(lock)+", and run it again: what git had written by then is known, and gone on with",
			"%s is there: a git that writes in %s, where %s is checked out, or one that was killed", lock, dir, git.Trunk)
		return nil
	}
	names := func(args ...string) []string {
		list, err2 := git.List(dir, append([]string{"diff", "-z", "--name-only", "--no-renames", "--no-ext-diff", "--ignore-submodules=none"}, args...)...)
		err = errors.Join(err, err2)
		return list
	}
	touched, fresh, gone := names(here, p.commit), names("--diff-filter=A", here, p.commit), names("--diff-filter=D", here, p.commit)
	dirty, err2 := git.List(dir, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=no", "--ignore-submodules=none")
	if ps.failed(errors.Join(err, err2), "git status") {
		return nil
	}
	var found, stands []string // stands: what is in the way for certain
	for _, d := range dirty {
		if name := d[3:]; slices.Contains(touched, name) {
			found = append(found, name)
		}
	}
	for _, name := range fresh {
		st, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if _, tracked := git.Run(dir, "ls-files", "--error-unmatch", "--", ":(top,literal)"+name); tracked != nil {
			found = append(found, name)
		} else if err == nil && st.IsDir() { // a directory becomes a file or a link
			own, err := git.List(dir, "ls-files", "-z", "-o", "--", ":(top,literal)"+name)
			if ps.failed(err, "git ls-files") {
				return nil
			}
			stands = append(stands, own...)
		}
	}
	if len(found)+len(stands) == 0 {
		return nil
	}
	differs, err := unlike(dir, p.commit)
	notCommits, notHeres := names("--cached", p.commit), names("--cached", here)
	if ps.failed(err, "git status") {
		return nil
	}
	for _, name := range found {
		_, err := os.Lstat(filepath.Join(dir, name))
		switch {
		case slices.Contains(differs, name) || slices.Contains(gone, name) && !errors.Is(err, os.ErrNotExist):
			stands = append(stands, name)
		case !slices.Contains(notCommits, name): // git has it already
		case !slices.Contains(notHeres, name):
			half = append(half, name)
		default:
			stands = append(stands, name)
		}
	}
	if len(stands) > 0 {
		all := quoted(stands...)
		ps.tell("commit it on a branch, or take it away. If a landing was killed while it wrote there, see git -C "+quoted(dir)+" diff -- "+all+", and git -C "+quoted(dir)+" restore -- "+all+" puts back what "+git.Trunk+" has",
			"%s, where %s is checked out, has of its own what this would write over: %s", dir, git.Trunk, strings.Join(stands, ", "))
	}
	return half
}

// settle is how long a git that writes in trunk's checkout is waited for: one that only commits is done by then.
var settle = 2 * time.Second

// nap is the pause between two looks at that lock.
var nap = time.Sleep

// idle is the lock of a git that writes in a checkout, "" where there is none, or none any more.
func idle(dir string) (lock string, err error) {
	if lock, err = git.Run(dir, "rev-parse", "--path-format=absolute", "--git-path", "index.lock"); err != nil {
		return "", err
	}
	for begun := time.Now(); ; nap(20 * time.Millisecond) {
		if _, err := os.Lstat(lock); errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if time.Since(begun) > settle {
			return lock, nil
		}
	}
}

// unlike are the files of a commit that are others in a checkout, or not there, whatever git has noted of them.
func unlike(dir, commit string) ([]string, error) {
	temp, err := os.MkdirTemp("", "roads")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	env := append(os.Environ(), "GIT_INDEX_FILE="+filepath.Join(temp, "index"))
	if _, err = command(dir, env, "", "git", "read-tree", commit+"^{tree}"); err != nil {
		return nil, err
	}
	out, err := command(dir, env, "", "git", "diff", "-z", "--name-only", "--no-renames", "--no-ext-diff", "--ignore-submodules=none")
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), err
}

// asFile is a branch's name as a file's. No branch has two dots together, so that no two have one file: the draft of another is somebody's work.
func asFile(branch string) string { return strings.ReplaceAll(branch, "/", "..") }

// quoted are words as a shell has to be given them.
func quoted(words ...string) string {
	all := slices.Clone(words)
	for i, w := range all {
		if !bareRE.MatchString(w) {
			all[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return strings.Join(all, " ")
}

var bareRE = regexp.MustCompile(`^[A-Za-z0-9_./@%+:-][A-Za-z0-9_./@%+=:,-]*$`)

// apart is the commit in a clone of its own, where trunk is what it lands on, and the gates are those of a landing.
func (r Repo) apart(p parcel) (s Repo, done func(), err error) {
	if s, done, err = r.at(p.commit); err != nil {
		return s, done, err
	}
	for _, ref := range []string{trunkRef, "refs/remotes/origin/" + git.Trunk} {
		if _, err := command(s.Root, plain(), "", "git", "update-ref", ref, p.base); err != nil {
			return s, done, err
		}
	}
	s.on, err = git.Run(s.Root, "rev-parse", p.base+"^{tree}")
	s.Conf.Gates = slices.DeleteFunc(s.Conf.Gates, func(g config.Gate) bool { return !slices.Contains(s.Conf.Land, g.Name) })
	return s, done, err
}

// stand is where the commit's gates stand.
func (s Repo) stand(ps *Problems) (env []string, all []GateState) {
	env, err := s.env()
	files, err2 := s.files()
	if ps.failed(errors.Join(err, err2), "go env") {
		return nil, nil
	}
	code, err := s.code(env, files)
	if ps.failed(err, "go list ./...") {
		return nil, nil
	}
	if len(s.Conf.Gates) == 0 {
		ps.tell(`"land" in `+config.Name+": the names of the gates that a branch has to pass", "no gate is named for a landing, and what was not looked at does not pass")
	}
	all = s.gates(ps, env, files, code)
	for _, g := range all {
		if g.Why != "" {
			ps.tell("measure again. The raw file names the code on a line of its own: code: "+code, "gate %s: %s", g.Name, g.Why)
		}
	}
	return env, all
}

// judge runs the gates on the commit, those that are not remembered.
func (r Repo) judge(ctx context.Context, d *Landed, ps *Problems, p parcel, limit time.Duration) (all []GateState) {
	s, done, err := r.apart(p)
	defer done()
	if ps.failed(err, "git status") {
		return nil
	}
	told, err := s.changes().Check(git.Trunk)
	if !ps.failed(err, "mend what is named") && len(told.Missing) > 0 {
		ps.tell("on the branch: roads change <kind> '<what a user has to know>', or none with the reason", "the library changes without a changeset: %s", strings.Join(told.Missing, ", "))
	}
	breaks, err := s.changes().Breaks(git.Trunk)
	m, _ := grammar.Commit([]byte(d.Message), grammar.Rules{Contributor: true})
	switch {
	case ps.failed(err, "mend what is named"):
	case breaks && !m.Breaks:
		ps.tell("a ! before the colon, and a last line BREAKING CHANGE: <what breaks, and what to do about it>", "a changeset says that something breaks, and the message does not")
	case m.Breaks && !breaks:
		ps.tell("on the branch: roads change --breaking changed '<what breaks, and what to do about it>'", "the message says that something breaks, and no new changeset does")
	}
	if was, err := r.settingsOf(p.base); err == nil && len(was.Land) > 0 {
		if a, b := asks(was), asks(s.Conf); a != b {
			d.note("the branch itself changes what a landing asks, from %s to %s", a, b)
		}
	}
	made, err := r.decides(p.base, p.commit)
	if err != nil {
		d.note("whether the branch changes what the gates are made of is not known: %v", err)
	} else if len(made) > 0 {
		d.note("the gates run as the branch has them, and it changes what they are made of: %s. Read that before their word is taken", strings.Join(made, ", "))
	}
	env, all := s.stand(ps)
	if len(*ps) > 0 {
		return all
	}
	tree, err := git.Run(s.Root, "rev-parse", "HEAD^{tree}")
	if ps.failed(err, "git status") {
		return all
	}
	r.line("%s: %.12s on %s %.12s. To look on: tail -f %s", p.branch, p.commit, git.Trunk, p.base, quoted(d.Log))
	for _, g := range all {
		if g.Done {
			d.note("gate %s was passed before, for this very tree, and is not run again", g.Name)
			r.line("== %s: passed before, for this very tree: not run again", g.Name)
		}
	}
	ctx, stop := context.WithTimeoutCause(ctx, limit, fmt.Errorf("no end in %s (--limit)", limit))
	defer stop()
	begun := time.Now()
	quiet := make(chan struct{})
	var beats sync.WaitGroup
	beats.Go(func() {
		for t := time.NewTicker(beat); ; {
			select {
			case <-quiet:
				t.Stop()
				return
			case <-t.C:
				r.line("== %s so far", time.Since(begun).Round(time.Second))
			}
		}
	})
	s.run(ctx, ps, env, all, tree, r.Root)
	close(quiet)
	beats.Wait()
	return all
}

// asks is what a landing asks, in words.
func asks(c config.Config) string {
	var all []string
	for _, g := range c.Gates {
		if slices.Contains(c.Land, g.Name) {
			all = append(all, fmt.Sprintf("%s (%s%s%s)", g.Name, strings.Join(g.Command, " "), g.Record, map[bool]string{true: g.Campaign.String()}[g.Campaign > 0]))
		}
	}
	return or(strings.Join(all, ", "), "nothing")
}

// shown is what a gate prints, here and in the file that others look at. Two may write at once.
type shown struct {
	mu sync.Mutex
	to []io.Writer
}

func (s *shown) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.to {
		w.Write(b) // a terminal that is gone, or a full disk, is no gate's fault
	}
	return len(b), nil
}

// landable is all that has to hold before a landing may leave, or trunk move: asked anew, and given as it is now.
func (r Repo) landable(ps *Problems, was parcel) (p parcel) {
	p = was
	p.tip, p.base, p.commit = r.ref("refs/heads/"+was.branch), r.ref(trunkRef), r.ref(madeRef+was.branch)
	if was.to != "" {
		ps.failed(r.Public.shut(), "GitHub has to be asked for its checks once this is pushed. To let it: env -u GIT_ALLOW_PROTOCOL before this command alone")
		p.to = r.origin(ps)
		o, err := r.remote(p.to)
		ps.failed(err, "git ls-remote origin")
		p.base = o.trunk
	}
	if p.tip != was.tip {
		ps.tell("run it again, for what is there now", "%s has moved since, from %.12s to %.12s", was.branch, was.tip, or(p.tip, "nothing"))
	}
	if p.base != was.base {
		ps.tell("run it again: the commit is made anew on top of it, and checked anew", "%s has moved since, from %.12s to %.12s", git.Trunk, was.base, or(p.base, "nothing"))
	}
	if p.commit != was.commit {
		ps.tell("run it again", "another run has made another commit of %s since", was.branch)
	}
	r.whole(ps, was.branch)
	done := r.turn(context.Background(), ps, was.branch)
	r.room(ps, was)
	done()
	s, gone, err := r.apart(was)
	defer gone()
	if ps.failed(err, "git status") {
		return p
	}
	_, all := s.stand(ps)
	for _, g := range all {
		if !g.Done && g.Why == "" {
			ps.tell("run it again", "nothing remembers that %.12s has passed %s", was.commit, g.Name)
		}
	}
	if was.to != "" && !was.asks {
		if _, now := r.looked(was.commit, "land/"+was.branch, mended); len(now) > 0 {
			*ps = append(*ps, now...)
		}
	}
	return p
}

// refs are what a landing changes at origin, and what has to be there until then. land/… is ours alone, and goes when trunk has the commit.
func (r Repo) refs(p parcel) (lease string, refs []string, err error) {
	ref := asked + p.branch
	out, err := r.remotely(p.to, ref)
	there, _, _ := strings.Cut(out, "\t")
	lease = trunkRef + ":" + p.base
	switch {
	case p.asks:
		return lease + " " + ref + ":" + there, []string{p.base + ":" + trunkRef, p.commit + ":" + ref}, err // trunk is pushed as it is: it holds the lease
	case there == p.commit:
		return lease + " " + ref + ":" + there, []string{p.commit + ":" + trunkRef, ":" + ref}, err
	}
	return lease, []string{p.commit + ":" + trunkRef}, err
}

// arrived is what origin has after a push, whatever the push said.
func (r Repo) arrived(p parcel, pushed error) (at string, ps Problems) {
	ref := trunkRef
	if p.asks {
		ref = asked + p.branch
	}
	name := strings.TrimPrefix(ref, "refs/heads/")
	out, err := r.remotely(p.to, ref)
	there, _, _ := strings.Cut(out, "\t")
	switch {
	case err != nil:
		ps.tell("run it again, once origin answers: it finds out, and goes on", "it is not known whether origin's %s is %.12s: it was asked after the push, and gave no answer: %v",
			name, p.commit, errors.Join(pushed, err))
	case there != p.commit:
		if pushed == nil {
			pushed = errors.New("git said nothing")
		}
		ps.tell(git.FixPush(pushed, "run it again: it goes on where it was"), "origin's %s is %.12s, and not %.12s: %v", name, or(there, "not there"), p.commit, pushed)
	default:
		return p.to, nil
	}
	return "", ps
}

// mended is what to do about a branch that is red on GitHub.
const mended = "mend it on the branch, and run it again"

// wait waits for GitHub's answer. One that is not good ends it at once, unless something else is still open: all is told together then. What waiting
// does not mend ends it at once too; what it may mend is said when it is first seen, and not after hours.
func (r Repo) wait(ctx context.Context, p parcel, limit time.Duration) Problems {
	ctx, stop := context.WithTimeoutCause(ctx, limit, fmt.Errorf("no end in %s (--limit)", limit))
	defer stop()
	r.line("== GitHub: waiting for the checks of %.12s", p.commit)
	var none time.Time // since when the workflow has not begun
	said := ""
	for begun := time.Now(); ; {
		at, ps := r.looked(p.commit, "land/"+p.branch, mended)
		switch {
		case at == settled:
			return ps
		case at != unbegun:
			none = time.Time{}
		case none.IsZero():
			none = time.Now()
		case time.Since(none) > start:
			return ps
		}
		now := ps[0].What + ". It is asked again"
		if at == unbegun {
			now = fmt.Sprintf("%s has not begun yet. It is waited for, %s at most", checkFile, start)
		}
		if now != said {
			r.line("== GitHub: %s", now)
			said = now
		}
		select {
		case <-ctx.Done():
			ps.tell("run it again: it goes on with that commit, and waits again", "GitHub was not waited for any longer: %v", context.Cause(ctx))
			return ps
		case <-time.After(poll):
			r.line("== GitHub: %s so far", time.Since(begun).Round(time.Second))
		}
	}
}

// finish moves trunk here, where it has not moved, and takes away what is not needed any more.
func (r Repo) finish(ctx context.Context, d *Landed, p parcel) (ps Problems) {
	d.There = p.to != ""
	done := r.turn(ctx, &ps, p.branch)
	defer done()
	if len(ps) == 0 {
		r.move(&ps, p)
	}
	if len(ps) > 0 {
		if d.There {
			ps[0].What += fmt.Sprintf(". Origin's %s has %.12s: it has landed there", git.Trunk, p.commit)
		}
		return ps
	}
	d.Landed = true
	pause("moved")
	r.tidy(d, p)
	if d.There {
		r.pulls(d, p)
	}
	return ps
}

// move is the only thing here that moves trunk: forward, to that commit, from what the commit was made on.
func (r Repo) move(ps *Problems, p parcel) {
	here := r.ref(trunkRef)
	if r.holds(here, p.commit) {
		return
	}
	merging(ps, p.branch)
	if p.to == "" {
		r.landable(ps, p)
	}
	if len(*ps) > 0 {
		return
	}
	half := r.room(ps, p)
	if p.to != "" { // origin's has moved: this one follows
		if !r.holds(p.commit, here) {
			ps.tell("git log "+p.commit+".."+git.Trunk, "%s here has what %.12s has not", git.Trunk, p.commit)
		}
	}
	all, err := r.checkouts()
	if ps.failed(err, "git worktree list"); len(*ps) > 0 {
		return
	}
	// the hooks of this clone run: its guard of trunk is asked as well
	if i := slices.IndexFunc(all, func(c checkout) bool { return c.branch == trunkRef }); i >= 0 {
		if len(half) > 0 {
			_, err = command(all[i].dir, nil, strings.Join(half, "\x00"), "git", "--literal-pathspecs", "add", "-f", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
			if ps.failed(err, "mend that and run it again: it goes on where it was") {
				return
			}
		}
		// its housekeeping would go on for long, and hold the turn
		_, err = holding(r.mine, all[i].dir, nil, "", "git", "-c", "maintenance.auto=false", "-c", "gc.auto=0", "merge", "-q", "--ff-only", "--no-squash", "--no-autostash", "--no-overwrite-ignore", p.commit+"^{commit}")
	} else {
		_, err = git.Run(r.Root, "update-ref", "-m", "roads land "+p.branch, trunkRef, p.commit, here)
	}
	if now := r.ref(trunkRef); !r.holds(now, p.commit) {
		if err == nil {
			err = errors.New("git said nothing")
		}
		ps.tell("mend that and run it again: it goes on where it was", "%s has not moved here: %v", git.Trunk, err)
	}
}

// made anew by whoever needs it: a worktree that has nothing else that git ignores can go
var anew = regexp.MustCompile(`(^|/)(\.bin/|\.moon/cache/|\.moon/docker/|\.DS_Store|node_modules/)$`)

// tidy takes away the branch, its worktree and what this landing kept, as long as nothing in them is lost: what is not in the commit that landed
// stays, and is told.
func (r Repo) tidy(d *Landed, p parcel) {
	ref := "refs/heads/" + p.branch
	if common, err := r.clone(); err == nil {
		os.Remove(filepath.Join(common, "roads", "land", asFile(p.branch)+".txt"))
	}
	if made := r.ref(madeRef + p.branch); made != "" {
		git.Run(r.Root, "update-ref", "-d", madeRef+p.branch, made)
	}
	drop := "git branch -D " + quoted(p.branch)
	keep := func(format string, a ...any) { d.note("%s stays: "+format, append([]any{p.branch}, a...)...) }
	if now := r.ref(ref); now == "" { // another run of the same landing was here
		d.Removed = true
		return
	} else if now != p.tip {
		keep("it has moved since, to %.12s, and that has not landed", now)
		return
	}
	all, err := r.checkouts()
	if err != nil {
		keep("%v", err)
		return
	}
	here, _ := os.Getwd()
	here, _ = filepath.EvalSymlinks(here)
	for _, c := range all {
		if c.branch != ref {
			if what, err := r.under(c, p.branch); err != nil || what != "" {
				keep("it is in the middle of %s in %s", or(what, fmt.Sprint(err)), c.dir)
				return
			}
			continue
		}
		dir, err := filepath.EvalSymlinks(c.dir)
		how := "git -C " + quoted(all[0].dir) + " worktree remove " + quoted(c.dir) + " && git -C " + quoted(all[0].dir) + " " + drop
		in, err2 := filepath.Rel(dir, here)
		left, err3 := r.lies(c.dir)
		what, err4 := r.under(c, p.branch)
		switch err := errors.Join(err, err2, err3, err4); {
		case c.gone():
			keep("its worktree %s is not there: a disk may be away", c.dir)
		case err != nil:
			keep("%v", err)
		case c.main:
			keep("it is checked out in the main worktree: git switch %s && %s", git.Trunk, drop)
		case what != "":
			keep("it is in the middle of %s in %s", what, c.dir)
		case c.locked:
			keep("its worktree %s is locked", c.dir)
		case len(left) > 0:
			keep("in its worktree %s lies what git does not keep: %s", c.dir, strings.Join(left, ", "))
		case filepath.IsLocal(in):
			keep("this command stands in its worktree. From elsewhere: %s", how)
		default:
			if _, err := git.Run(r.Root, "worktree", "remove", c.dir); err != nil {
				keep("%v", err)
				break
			}
			pause("worktree")
			continue
		}
		return
	}
	if _, err := git.Run(r.Root, "update-ref", "-d", ref, p.tip); err != nil {
		keep("%v", err)
		return
	}
	pause("branch")
	git.Run(r.Root, "config", "--local", "--remove-section", "branch."+p.branch) // where it followed one of origin's
	d.Removed = true
	if p.to != "" {
		if out, err := r.remotely(p.to, ref); err == nil && out != "" {
			d.note("origin still has the branch: git push origin --delete %s", quoted(p.branch))
		}
	}
	for _, line := range r.above(p) {
		d.note("%s was built on it. Where it is checked out: git rebase --onto %s %.12s", line, git.Trunk, p.tip)
	}
}

// lies is what a worktree has that no commit has, but for what is made anew.
func (r Repo) lies(dir string) (left []string, err error) {
	list, err := git.List(dir, "status", "--porcelain", "-z", "--no-renames", "--ignored", "--untracked-files=normal")
	for _, l := range list {
		if name := l[3:]; l[:2] != "!!" || !anew.MatchString(name) {
			left = append(left, name)
		}
	}
	hidden, err2 := overlooked(dir)
	return append(left, hidden...), errors.Join(err, err2)
}

// above are the branches that were built on this one.
func (r Repo) above(p parcel) []string {
	out, err := git.Run(r.Root, "for-each-ref", "--format=%(refname:lstrip=2)", "--contains", p.tip, "refs/heads")
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(strings.Fields(out), func(b string) bool { return b == p.branch || b == git.Trunk })
}
