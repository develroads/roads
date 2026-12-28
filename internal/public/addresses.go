package public

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/git"
)

// Addressed is an address of the history, how often it is there, and the first commit or tag that carries it.
type Addressed struct {
	Address string `json:"address"` // "" where it is private and is not shown
	Count   int    `json:"count"`
	First   string `json:"first"`
	Public  bool   `json:"public"`
}

// Addresses are those of every author, committer and tagger: of rev and the tags on its commits, or, where rev is "", of all branches and
// tags. What may not be public is a problem.
func (r Repo) Addresses(rev string) ([]Addressed, Problems) {
	var ps Problems
	k := r.begin(&ps, false)
	if k == nil {
		return []Addressed{}, ps
	}
	all, err := k.addresses(rev)
	ps.failed(err, fixCommits)
	for i, a := range all {
		if !a.Public {
			if !r.Shown {
				all[i].Address = ""
			}
			ps.tell("before the first push, make the commit anew: roads public build, or git commit --amend --reset-author; or, if it may be public, put it on the list ("+addressesFile+")",
				"an address that may not be public, %d times, first in %s", a.Count, a.First)
		}
	}
	k.hide(ps)
	return all, ps
}

func (k *look) addresses(rev string) (all []Addressed, err error) {
	all = []Addressed{}
	which, tagged := []string{"--branches", "--tags", "HEAD"}, []string{}
	if rev != "" {
		c, err := k.at.commit(rev)
		if err != nil {
			return all, err
		}
		which, tagged = []string{c}, []string{"--merged=" + c}
	} else if _, err := k.at.commit("HEAD"); err != nil {
		which = which[:2]
	}
	add := func(a, first string) {
		if i := slices.IndexFunc(all, func(o Addressed) bool { return o.Address == a }); i >= 0 {
			all[i].Count++
			return
		}
		all = append(all, Addressed{a, 1, first, k.lists.public(a)})
	}
	commits, err := k.at.lines(append(append([]string{"rev-list", "--reverse", "--topo-order"}, which...), "--")...)
	if err != nil {
		return all, err
	}
	if len(commits) == 0 {
		return all, errors.New("there is no commit: nothing was looked at")
	}
	first := make([]string, len(commits))
	for i, c := range commits {
		first[i] = "commit " + c[:12]
	}
	if err := k.at.people(commits, func(i int, _, a string) { add(a, first[i]) }); err != nil {
		return all, err
	}
	tags, err := k.at.tags(tagged...)
	if err != nil {
		return all, err
	}
	var hashes, names []string
	for _, t := range tags {
		if t.mode != "name" {
			hashes, names = append(hashes, t.object), append(names, "tag "+t.object[:12])
		}
	}
	return all, k.at.people(hashes, func(i int, _, a string) { add(a, names[i]) })
}

// people gives the address of everybody whom these commits and tags name, with the place of the hash and as what they are named: author, committer, tagger.
func (r repo) people(hashes []string, each func(i int, as, address string)) error {
	return r.objects(hashes, func(i int, o object) error {
		n := 0
		headers(string(o.b), func(key, v string) {
			if key == "author" || key == "committer" || key == "tagger" {
				_, a, _ := person(v)
				each(i, key, a)
				n++
			}
		})
		if n == 0 && o.kind == "commit" {
			return errors.New("a commit without an author")
		}
		return nil
	})
}

// Unseen is what no command here can know: gh would need a login that may read the account, and none is asked for.
const Unseen = "Not seen from here, and for a person to look at before the first pull request in public: https://github.com/settings/emails, \"Keep my email addresses private\" and " +
	"\"Block command line pushes that expose my email\". The second looks at the newest commit of a push alone. Without the first GitHub writes the account's own address into the merge commit that it makes of every pull request, and anybody can fetch that"

// github is the committer of every commit that GitHub makes itself: the merge of a pull request, an edit in the browser. It is nobody's address, and in a pull
// request it says nothing but that. As an author or a tagger GitHub does not write it, so somebody has set it. And on our own branches it is told of too:
// roads land makes every commit of trunk here, so one that GitHub made came in past it.
const github = "noreply@github.com"

var pullRE = regexp.MustCompile(`^refs/pull/(\d+)/(?:head|merge)$`)

// Pulls are the addresses in the pull requests that the public repository on GitHub has, and trunk there has not: what was sent, and the merge that GitHub makes
// of each by itself, in the name of the account. They are fetched into a directory that does not stay, their commits alone where the other side can do that.
func (r Repo) Pulls() ([]Addressed, Problems) {
	var ps Problems
	all := []Addressed{}
	k := r.begin(&ps, false)
	if k == nil {
		return all, ps
	}
	defer func() { k.hide(ps) }()
	url := k.remote(&ps)
	if url == "" {
		return all, ps
	}
	const again = "run it again once origin answers"
	has, err := k.at.refs(url)
	if ps.failed(err, again) || !slices.ContainsFunc(slices.Collect(maps.Keys(has)), pullRE.MatchString) {
		return all, ps
	}
	dir, done, err := temporary()
	if ps.failed(err, "see what is wrong with the temporary directory") {
		return all, ps
	}
	defer done()
	at := repo(dir)
	refs := []string{"+refs/pull/*:refs/pull/*"}
	trunk := "refs/heads/" + git.Trunk
	args := []string{"log", "--source", "--format=%H %S", "--glob=refs/pull/*"}
	if has[trunk] != "" {
		refs, args = append(refs, "+"+trunk+":"+trunk), append(args, "--not", trunk)
	}
	if _, err = at.run("init", "-q", "--bare", "--template="); err == nil {
		_, err = at.run(append([]string{"-c", "maintenance.auto=false", "-c", "gc.auto=0", "fetch", "-q", "--no-tags", "--no-write-fetch-head", "--filter=tree:0", url}, refs...)...)
	}
	if ps.failed(err, again) {
		return all, ps
	}
	lines, err := at.lines(args...)
	if ps.failed(err, again) {
		return all, ps
	}
	var hashes, first []string
	for _, l := range lines {
		hash, ref, _ := strings.Cut(l, " ")
		m := pullRE.FindStringSubmatch(ref)
		if m == nil { // nothing else is at GitHub under that name
			continue
		}
		hashes, first = append(hashes, hash), append(first, "pull request "+m[1]+", commit "+hash[:12])
	}
	err = at.people(hashes, func(i int, as, a string) {
		if as == "committer" && strings.EqualFold(a, github) {
			return
		}
		if j := slices.IndexFunc(all, func(o Addressed) bool { return o.Address == a }); j >= 0 {
			all[j].Count++
			return
		}
		all = append(all, Addressed{a, 1, first[i], k.lists.public(a)})
	})
	ps.failed(err, again)
	for i, a := range all {
		if !a.Public {
			if !r.Shown {
				all[i].Address = ""
			}
			ps.tell("if it is one of ours: https://github.com/settings/emails, \"Keep my email addresses private\"; and it is out, for GitHub alone can take away what a pull request holds. A contributor's own, which they sent there themselves, goes on the list ("+addressesFile+")",
				"an address that may not be public can be fetched from origin, %d times, first in %s", a.Count, a.First)
		}
	}
	return all, ps
}

// addressOf is the address in "Name <address>".
func addressOf(author string) (name, address string) {
	name, address, _ = strings.Cut(strings.TrimSuffix(author, ">"), " <")
	return name, address
}
