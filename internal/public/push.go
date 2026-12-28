package public

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/git"
)

// Approved is the variable without which nothing is pushed: the first twelve characters of the commit. It stops accidents. It is not the
// approval.
const Approved = "ROADS_PUBLIC_APPROVED"

// Pushed is a push, or what it would be.
type Pushed struct {
	Commit  string   `json:"commit"`
	Remote  string   `json:"remote"` // the address
	Steps   []string `json:"steps"`
	Done    bool     `json:"done"`
	Looked  Looked   `json:"leaks"`
	Commits int      `json:"new_commits"`
}

var githubRE = regexp.MustCompile(`^(?:https://github\.com/|ssh://git@github\.com/|git@github\.com:)([^/]+/[^/]+?)(?:\.git)?/?$`)

// GitHub is whether url is the module's repository on GitHub.
func GitHub(module, url string) bool {
	host, owner, name, err := home(module)
	m := githubRE.FindStringSubmatch(url)
	return err == nil && host == "github.com" && m != nil && strings.EqualFold(m[1], owner+"/"+name)
}

// Push takes trunk to the public repository, and nothing beside it: no tag, no other branch. It looks for leaks and at the addresses itself,
// now and for this very commit: there is no older answer to be wrong. say is told all it will do before it does it.
func (r Repo) Push(say func(Pushed)) (p Pushed, ps Problems) {
	p.Looked.Findings = []*Finding{}
	k := r.begin(&ps, false)
	if k == nil {
		return p, ps
	}
	defer func() { k.hide(ps) }()
	var err error
	if p.Commit, err = k.at.commit("refs/heads/" + git.Trunk); ps.failed(err, "git switch "+git.Trunk) {
		return p, ps
	}
	if k.private == "" {
		ps.tell("roads public build makes one that knows it; in another clone of the public repository: git config --local "+privateKey+" <its directory>",
			"of which private repository this is the public one is not known, so nobody can tell what of it is in here. The private repository itself is never pushed")
	}
	old := k.origin(&ps, &p)
	if len(ps) == 0 {
		p.Commits = k.count(&ps, old, p.Commit)
	}

	p.Looked, err = k.leaks(p.Commit)
	if !r.Shown {
		k.hideFinds(p.Looked.Findings)
	}
	ps.failed(err, "mend that and run it again: nothing is known until all of it was seen")
	if n := len(p.Looked.Findings); n > 0 {
		ps.tell("roads public leaks "+git.Trunk+" tells them", "%d finds of what may not be public", n)
	}
	all, err := k.addresses(p.Commit)
	ps.failed(err, fixCommits)
	if n := len(slices.DeleteFunc(all, func(a Addressed) bool { return a.Public })); n > 0 {
		ps.tell("roads public addresses "+git.Trunk+" tells them", "%d addresses that may not be public", n)
	}

	word := p.Commit[:12]
	if p.Remote != "" {
		p.Steps = []string{
			fmt.Sprintf("push the commit %s, with %d commits that are not there yet, as %s to %s", word, p.Commits, git.Trunk, p.Remote),
			"push no tag and no other branch",
			"ask " + p.Remote + " whether it has exactly that",
		}
	}
	if os.Getenv(Approved) != word {
		ps.tell("a maintainer's own word for this push first, asked for this time; then "+Approved+"="+word+" before this command alone. The variable stops accidents, it is no approval",
			"%s does not say %s", Approved, word)
	}
	say(p)
	if len(ps) > 0 {
		return p, ps
	}
	// The lease holds the remote to what was seen above: it changes nothing if somebody was there meanwhile.
	ref := "refs/heads/" + git.Trunk
	if err := git.Push(r.Root, p.Remote, ref+":"+old, p.Commit+":"+ref); k.crooked(&ps, err) || ps.failed(err, git.FixPush(err, "see what is there: git ls-remote "+p.Remote)) {
		return p, ps
	}
	has, err := k.at.refs(p.Remote)
	if ps.failed(err, "see what is there: git ls-remote "+p.Remote) {
		return p, ps
	}
	if has[ref] != p.Commit {
		ps.tell("see what is there: git ls-remote "+p.Remote, "it was pushed, and the remote has something else")
		return p, ps
	}
	p.Done = true
	return p, ps
}

// refs are what the repository at this address has, asked now.
func (r repo) refs(url string) (map[string]string, error) {
	out, err := r.lines("ls-remote", url)
	if err != nil {
		return nil, err
	}
	has := map[string]string{}
	for _, l := range out {
		hash, ref, ok := strings.Cut(l, "\t")
		if !ok {
			return nil, errors.New("git ls-remote: its answer is not understood")
		}
		has[ref] = hash
	}
	return has, nil
}

// remote is the address of the module's public repository, wherever git's settings lead; "" is none.
func (k *look) remote(ps *Problems) (url string) {
	const fix = "git remote set-url origin, with the public repository's address, and no pushurl beside it"
	for _, args := range [][]string{{"--all"}, {"--push", "--all"}} {
		urls, err := k.at.lines(append(append([]string{"remote", "get-url"}, args...), "origin")...)
		if err != nil {
			ps.tell("git remote add origin https://"+k.home+".git", "there is no origin")
			return ""
		}
		if len(urls) != 1 {
			ps.tell(fix, "origin has %d addresses, and a push would go to all", len(urls))
			return ""
		}
		if !k.r.Expected(k.r.Conf.Module, urls[0]) {
			ps.tell(fix, "origin leads elsewhere than to https://%s", k.home)
			return ""
		}
		url = urls[0]
	}
	if err := git.Straight(k.r.Root, url); k.crooked(ps, err) || ps.failed(err, "git config --list") {
		return ""
	}
	return url
}

// origin wants the remote to be the module's public repository, and to hold nothing but what is known here. old is its trunk.
func (k *look) origin(ps *Problems, p *Pushed) (old string) {
	if p.Remote = k.remote(ps); p.Remote == "" {
		return ""
	}
	has, err := k.at.refs(p.Remote)
	if ps.failed(err, "make the repository first, empty and private; it is a maintainer's to do") {
		return ""
	}
	mine := map[string]string{}
	tags, err := k.at.lines("for-each-ref", "--merged="+p.Commit, "--format=%(objectname) %(refname)", "refs/tags")
	if ps.failed(err, "git tag") {
		return ""
	}
	for _, t := range tags {
		hash, ref, _ := strings.Cut(t, " ")
		mine[ref] = hash
	}
	old = has["refs/heads/"+git.Trunk]
	n := 0
	for ref, hash := range has {
		if strings.HasSuffix(ref, "^{}") { // the commit of the tag, which is there by itself
			continue
		}
		if ref != "refs/heads/"+git.Trunk && mine[ref] != hash && (ref != "HEAD" || hash != old) {
			n++
		}
	}
	if n > 0 {
		ps.tell("git ls-remote origin shows them. If it is the old, private repository under its former name, stop: that one is renamed first", "origin holds %d branches or tags that are not known here", n)
	}
	if old != "" && old != p.Commit {
		if _, err := k.at.run("merge-base", "--is-ancestor", old, p.Commit); err != nil {
			ps.tell("git fetch origin, and look: it is another history, or somebody pushed", "origin's %s is no commit below this one", git.Trunk)
		}
	}
	if old == p.Commit {
		ps.tell("nothing is left to do", "origin has this commit already")
	}
	return old
}

// crooked tells of a setting that leads a push elsewhere, where err is one.
func (k *look) crooked(ps *Problems, err error) bool {
	c, is := errors.AsType[*git.Crooked](err)
	if is {
		ps.tell(c.Fix(), "git is set to lead what is for origin elsewhere, or to send more")
	}
	return is
}

func (k *look) count(ps *Problems, old, commit string) int {
	args := []string{"rev-list", commit}
	if old != "" {
		args = append(args, "^"+old)
	}
	new, err := k.at.lines(args...)
	ps.failed(err, "git log")
	return len(new)
}
