package release

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/text"
)

// parcel is one thing that leaves: a version's tag, its page, or a branch that lands (land.go). Two that are not equal say that something has changed on the way.
type parcel struct {
	v          changes.Version
	name       string // the tag's
	tag        string // the tag's object, "" where there is none yet
	commit     string
	tagger     string // name <address>
	text       string // the tag's message, or the page
	to         string // the address that origin is pushed to
	page, bare bool   // it is the page; there will be none
	branch     string // it lands: whose commit this is, "" for a version
	tip, base  string // what the branch and trunk were when the commit was made
	asks       bool   // it goes to where GitHub looks at it, and not to trunk yet
	there      bool   // origin has the version's tag: none is made, and no word asked for
}

// send is the only way out of this machine: a tag, a page and a landing leave here and nowhere else. Whatever was found before, all of it is asked again
// here: a maintainer's word; the commit, its text, its check and its signers; origin's address, trunk and tags; GitHub's checks; the tag's text
// and signature, by today's date. One ref can change at origin, the tag's, and only as long as trunk there is that commit. Of a landing: the
// word, both branches, the commit, its gates and GitHub's answer; what changes at origin is trunk, and only as long as it is what the commit
// was made on, and the branch it was looked at on. What it says at the end is what origin or GitHub then has. at is "" where it is not there.
func (r Repo) send(p parcel) (at string, ps Problems) {
	look := r.ready
	switch {
	case p.page:
		look = r.out
	case p.branch != "":
		look = func(ps *Problems, _ changes.Version) parcel { return r.landable(ps, p) }
	}
	now := look(&ps, p.v)
	if p.branch != "" {
		merging(&ps, p.branch)
	} else {
		approved(&ps, p.name, "what leaves")
	}
	if len(ps) == 0 && (now != p || p.tag == "" && p.branch == "") {
		ps.tell("see what is new, and run it again", "%s is no longer what it was when this run looked first", p.name)
	}
	if len(ps) > 0 {
		return "", ps
	}
	if p.page {
		repo, _ := home(r.Conf.Module)
		_, err := r.gh(p.text, "release", "create", p.name, "--repo", repo, "--verify-tag", "--title", p.name, "--notes-file", "-")
		return r.paged(p, err)
	}
	was, err := r.remote(p.to)
	if ps.failed(err, "git ls-remote origin") {
		return "", ps
	}
	trunk := "refs/heads/" + git.Trunk // is pushed as it is, which changes nothing: it holds the lease
	lease, refs := trunk+":"+p.commit, []string{p.tag + ":refs/tags/" + p.name, p.commit + ":" + trunk}
	if p.branch != "" {
		if lease, refs, err = r.refs(p); ps.failed(err, "git ls-remote origin") {
			return "", ps
		}
	}
	err = git.Push(r.Root, p.to, lease, refs...)
	if p.branch != "" {
		return r.arrived(p, err)
	}
	return r.landed(p, was, err)
}

// ByHand checks a version's signature with git alone, in a clone.
func ByHand(name string) string {
	return "git -c gpg.ssh.allowedSignersFile=" + signers + " verify-tag " + name
}

// landed is what origin has after a push, whatever the push said: the line may have dropped once the tag was there.
func (r Repo) landed(p parcel, was remote, pushed error) (at string, ps Problems) {
	now, err := r.remote(p.to)
	if err != nil {
		ps.tell("roads release tag "+p.name+", once origin answers: it says whether the tag is out, and goes on if it is not. Until then keep the tag that is here",
			"it is not known whether origin has %s: it was asked after the push, and gave no answer: %v", p.name, errors.Join(pushed, err))
		return "", ps
	}
	if now.tags[p.name] != p.tag || now.tags[p.name+"^{}"] != p.commit {
		if pushed == nil {
			pushed = errors.New("origin has " + or(now.tags[p.name], "none"))
		}
		ps.tell(git.FixPush(pushed, "run this again: it goes on with that tag"),
			"%s is signed here, and not pushed: %v", p.name, pushed)
		return "", ps
	}
	for tag, id := range now.tags {
		if tag != p.name && tag != p.name+"^{}" && was.tags[tag] != id {
			ps.tell("find out who put it there: nothing of this run did. Then, for the page: roads release page "+p.name, "origin got the tag %s beside %s", tag, p.name)
		}
	}
	return p.to, ps
}

// paged is the page that GitHub has after it was made, whatever gh said of that.
func (r Repo) paged(p parcel, made error) (at string, ps Problems) {
	at, err := r.there(p)
	again := "Once that is mended: " + Approved + "=" + p.name + " roads release page " + p.name
	switch {
	case err != nil:
		ps.tell(p.name+" is out. "+again+": it finds the page, or makes it", "it is not known whether GitHub has the page of %s: %v", p.name, errors.Join(made, err))
	case at == "" && made == nil:
		ps.tell(p.name+" is out, and has no page. "+again, "GitHub took the page, and has none")
	case at == "":
		ps.failed(made, p.name+" is out, and has no page. "+again)
	}
	return at, ps
}

// there is the address of the version's page, "" where there is none. One that is not of this version, that not everybody sees, or that has
// other words than ours is an error.
func (r Repo) there(p parcel) (at string, err error) {
	repo, err := home(r.Conf.Module)
	if err != nil {
		return "", err
	}
	out, no := r.hub("release", "view", p.name, "--repo", repo, "--json", "url,tagName,isDraft,isPrerelease,body")
	if no != nil {
		if no.none && strings.Contains(no.Error(), "release not found") {
			return "", nil
		}
		return "", fmt.Errorf("%w\n%s", no.error, no.fix)
	}
	var is struct {
		URL        string `json:"url"`
		Tag        string `json:"tagName"`
		Draft      bool   `json:"isDraft"`
		Prerelease bool   `json:"isPrerelease"`
		Body       string `json:"body"`
	}
	if err := json.Unmarshal([]byte(out), &is); err != nil {
		return "", fmt.Errorf("gh release view: %w", err)
	}
	other := strings.TrimSpace(strings.ReplaceAll(is.Body, "\r\n", "\n")) != strings.TrimSpace(p.text)
	if is.Tag != p.name || is.Draft || is.Prerelease || other || !strings.EqualFold(is.URL, "https://github.com/"+repo+"/releases/tag/"+p.name) {
		return "", fmt.Errorf("GitHub has a page that is not this one: %s, of the tag %s, a draft: %t, a prerelease: %t, with other words: %t",
			is.URL, is.Tag, is.Draft, is.Prerelease, other)
	}
	return is.URL, nil
}

// approved wants the variable to name this very version.
func approved(ps *Problems, v, does string) {
	if os.Getenv(Approved) != v {
		ps.tell("a maintainer's own word for "+v+" first, asked for this time; then "+Approved+"="+v+" before this command alone. The variable stops accidents, it is no approval",
			"%s cannot be taken back, and %s does not say %s", does, Approved, v)
	}
}

// committed is this repository with the settings of its last commit, whatever the file in the checkout says.
func (r Repo) committed() (Repo, error) {
	b, err := git.Raw(r.Root, "cat-file", "blob", "HEAD:"+config.Name)
	if err == nil {
		r.Conf, err = config.Read([]byte(b))
	}
	return r, err
}

// Tagged is what a tag did, or would do.
type Tagged struct {
	Version string   `json:"version"`
	Commit  string   `json:"commit"`
	Tagger  string   `json:"tagger"`
	Steps   []string `json:"steps"`
	Done    int      `json:"done"` // how many of the steps
	Page    string   `json:"page"` // its address, "" where there is none
}

// Tag signs v and sends the tag, and then its page.
func (r Repo) Tag(v changes.Version) (t Tagged, ps Problems) {
	t.Version = "v" + v.String()
	r, err := r.committed()
	if ps.failed(err, "commit it") {
		return t, ps
	}
	if !r.Conf.NoPage {
		if !r.secret(&ps, r.Conf.Module) {
			ps[len(ps)-1].Fix += `. If it stays private: "page": false in ` + config.Name + ", landed before the release: the signed tag is all of it then"
			return t, ps
		}
	}
	r.line("== this asks origin and, by gh, github.com")
	p := r.ready(&ps, v)
	t.Commit, t.Tagger = p.commit, address(p.tagger)
	step := "sign the tag " + p.name + " on " + p.commit + ", as " + p.tagger
	if p.tag != "" {
		step = "go on with the tag " + p.name + " that was signed here before"
	}
	t.Steps = []string{step, "push it to origin. From then on it is public for good, wherever the repository is"}
	if !p.bare {
		t.Steps = append(t.Steps, "make its page on GitHub, from the changelog")
	}
	if p.there {
		t.Steps = []string{}
		return t, ps
	}
	approved(&ps, p.name, "a tag that is pushed")
	if len(ps) > 0 {
		return t, ps
	}
	if p.tag == "" {
		if p.tag = r.sign(&ps, p); p.tag == "" {
			return t, ps
		}
	}
	t.Done++
	at, ps := r.send(p)
	if at != "" {
		t.Done++
	}
	if len(ps) > 0 || p.bare {
		return t, ps
	}
	made, ps := r.Page(v)
	t.Page, t.Done = made.Page, t.Done+made.Done
	return t, ps
}

// ready is all that has to hold before v's tag may leave, asked of the last commit, of origin and of GitHub as they are now.
func (r Repo) ready(ps *Problems, v changes.Version) (p parcel) {
	p = parcel{v: v, name: "v" + v.String(), bare: r.Conf.NoPage, to: r.origin(ps)}
	r.clean(ps)
	s, done, err := r.fresh()
	defer done()
	if ps.failed(err, "git status") {
		return p
	}
	first := len(*ps) // what is said from here on is of a version that is not out yet
	section, prev := s.section(ps, v)
	p.text = path.Base(r.Conf.Module) + " " + p.name + "\n\n" + section
	allowed := r.allowed(ps, "HEAD")
	asked := false // whether origin has said which tags it has
	if p.to != "" {
		if o, err := r.remote(p.to); !ps.failed(err, "git ls-remote origin") {
			asked = true
			p.commit = r.onTrunk(ps, o)
			if o.tags[p.name] != "" {
				p.there = true
				said := (*ps)[first:]
				*ps = (*ps)[:first]
				r.isOut(ps, p, o, allowed, said)
				return p
			}
			follows(ps, o, v, prev)
		}
	}
	p.tagger = r.addresses(ps, allowed)
	if id, err := git.Run(r.Root, "rev-parse", "-q", "--verify", "refs/tags/"+p.name); err == nil {
		p.tag = id
		if err := r.exact(p, allowed); err != nil {
			fix := "git tag -d " + p.name + ", once you know where it is from: origin has none of that name"
			at, wrong, unknown := r.right(p, id, allowed)
			switch { // only what is wrong, and is not out, is taken away
			case !asked || unknown != nil:
				fix = "leave it until it is known whether origin has it, and whether it is right"
			case wrong == nil:
				fix = fmt.Sprintf("it is right, of the commit %.12s: %s has gone on since, and origin has no such tag. A maintainer pushes that very one: git push origin refs/tags/%s", at, git.Trunk, p.name)
			}
			ps.tell(fix, "there is a tag %s here that is not the one roads would make: %s", p.name, err)
		}
	}
	tree, check, err := r.checked(v)
	if !ps.failed(err, "git status") && !r.remembered(check) {
		ps.tell("roads release check "+p.name, "nothing remembers that %s was checked on exactly this tree, %.12s, with this toolchain and this roads", p.name, tree)
	}
	if p.commit != "" {
		_, now := r.looked(p.commit, git.Trunk, "mend it on a branch: this version is prepared again")
		*ps = append(*ps, now...)
	}
	return p
}

// isOut tells of a version whose tag origin has: that it is out, wherever trunk is by now, or what is wrong with it. said is what was found of a version that is
// still to come: it is no fault of one that is out.
func (r Repo) isOut(ps *Problems, p parcel, o remote, allowed string, said Problems) {
	if p.commit != o.trunk {
		ps.tell("git switch "+git.Trunk+" && git pull --ff-only, and run it again: only then can it be told whether the version is out as it should be",
			"origin has a tag %s, of the commit %.12s, and this checkout is not where origin's %s is", p.name, o.tags[p.name+"^{}"], git.Trunk)
		return
	}
	id := o.tags[p.name]
	if _, err := git.Run(r.Root, "cat-file", "-e", id); err != nil { // no ref is made of it here
		_, err = git.Run(r.Root, "-c", "core.hooksPath="+os.DevNull, "-c", "maintenance.auto=false", "-c", "gc.auto=0", "fetch", "-q", "--no-tags", "--no-write-fetch-head", p.to, "refs/tags/"+p.name)
		if ps.failed(err, "run it again once origin answers") {
			return
		}
	}
	at, wrong, err := r.right(p, id, allowed)
	switch {
	case ps.failed(err, "run it again: whether origin's tag is right is not known"):
	case wrong != nil:
		*ps = append(*ps, said...)
		ps.tell("a tag is never moved: mend it in the next version", "origin has a tag %s that is not as it should be: %v", p.name, wrong)
	default:
		is, fix := "this commit", "go on with roads release page "+p.name+", then roads release verify "+p.name
		if at != p.commit {
			is = fmt.Sprintf("the commit %.12s, which %s has gone on from", at, git.Trunk)
		}
		if p.bare {
			fix = "nothing is left to do: " + config.Name + ` has "page": false, and the tag is the whole release. Who may read the repository checks it so: ` + ByHand(p.name)
		}
		ps.tell(fix, "%s is out already, and is %s", p.name, is)
	}
}

// right is the commit of the version's tag with that id, and what is wrong with it, whether trunk has gone on since or not: it has to be signed, its commit on
// trunk, and that commit's own changelog has the version as its newest, in the tag's words, with no changeset left.
func (r Repo) right(p parcel, id, allowed string) (commit string, wrong, err error) {
	is, wrong := r.signed(id, p.name, allowed)
	if wrong != nil {
		return "", wrong, nil
	}
	first, _, _ := strings.Cut(is, "\n")
	_, words, _ := strings.Cut(is, "\n\n")
	commit = strings.TrimPrefix(first, "object ")
	if _, err := git.Run(r.Root, "merge-base", "--is-ancestor", commit, "HEAD"); err != nil {
		return "", fmt.Errorf("its commit %.12s is not on %s", commit, git.Trunk), nil
	}
	s, done, err := r.at(commit)
	defer done()
	if err != nil {
		return "", nil, err
	}
	var ps Problems
	section, _ := s.section(&ps, p.v)
	if len(ps) > 0 {
		return "", errors.New("at its commit " + ps[0].What), nil
	}
	if words != path.Base(r.Conf.Module)+" "+p.name+"\n\n"+section {
		return "", fmt.Errorf("it says something else than the changelog of its commit:\n%s", head(words)), nil
	}
	return commit, nil, nil
}

// sign makes the tag, looks at what was made, and gives its object. One that is not as it must be is taken away again.
func (r Repo) sign(ps *Problems, p parcel) string {
	ref := "refs/tags/" + p.name
	_, err := command(r.Root, append(os.Environ(), "GIT_COMMITTER_DATE="), p.text, // it is dated now
		"git", "-c", "core.hooksPath="+os.DevNull, "-c", "gpg.format=ssh", "tag", "-s", "--cleanup=verbatim", "-F", "-", p.name, p.commit+"^{commit}")
	id, none := git.Run(r.Root, "rev-parse", "-q", "--verify", ref)
	switch {
	case err != nil && none == nil:
		ps.tell("run this again: it looks at that tag, or at origin's", "%s was made here by another run, while this one signed it too. This one pushed nothing", p.name)
		return ""
	case err != nil:
		ps.failed(err, "nothing was pushed, and no tag is left; mend that and run it again")
		return ""
	}
	p.tag = id
	if err := r.exact(p, r.allowed(ps, p.commit)); err != nil {
		fix := "nothing was pushed, and the tag is taken away again. Sign with a key that " + signers + " gives to " + address(p.tagger)
		if _, err := git.Run(r.Root, "-c", "core.hooksPath="+os.DevNull, "update-ref", "-d", ref, id); err != nil {
			fix = "nothing was pushed. Take the tag away: git tag -d " + p.name
		}
		ps.tell(fix, "%s", err)
		return ""
	}
	return id
}

// allowed are the lines of who may sign, as that commit has them.
func (r Repo) allowed(ps *Problems, rev string) string {
	s, err := git.Raw(r.Root, "cat-file", "blob", rev+":"+signers)
	if err != nil {
		ps.tell("write it, a line for each who releases: ADDRESS namespaces=\"git\" ssh-ed25519 AAAA…", "%s is not committed: who may sign a release is not said", signers)
	}
	return s
}

// address is the one in "name <address>".
func address(who string) string {
	_, rest, _ := strings.Cut(who, "<")
	a, _, _ := strings.Cut(rest, ">")
	return a
}

// addresses holds the tagger and the commit's people to the addresses of signers: whatever stands in a tag is public for good.
func (r Repo) addresses(ps *Problems, allowed string) (tagger string) {
	var public []string
	for l := range strings.Lines(allowed) {
		if w := strings.Fields(l); len(w) > 0 && w[0][0] != '#' {
			public = append(public, strings.Split(w[0], ",")...)
		}
	}
	ident, err := git.Run(r.Root, "var", "GIT_COMMITTER_IDENT")
	if !ps.failed(err, "git config user.email") {
		tagger = ident[:strings.LastIndexByte(ident, '>')+1]
		if !slices.Contains(public, address(tagger)) {
			ps.tell("git config --local user.email with one that is in it", "the tag would carry the address %s, which is not one of %s", address(tagger), signers)
		}
		if _, r, found := text.Hidden(tagger); found {
			ps.tell("git config user.name", "the tagger's name has a character nobody can see, or bytes that are not UTF-8: %U", r)
		}
	}
	people, err := git.Run(r.Root, "log", "-1", "--format=%ae%n%ce")
	ps.failed(err, "git log")
	for _, a := range slices.Compact(strings.Fields(people)) {
		if !slices.Contains(public, a) {
			ps.tell("if it may be public, add it there; if not, this commit must not be tagged", "the commit carries the address %s, which is not one of %s", a, signers)
		}
	}
	return tagger
}

// exact wants the tag to be, to the byte, the one that is made for p: its date and its signature alone are its own.
func (r Repo) exact(p parcel, allowed string) error {
	is, err := r.signed(p.tag, p.name, allowed)
	if err != nil {
		return err
	}
	want := "object " + p.commit + "\ntype commit\ntag " + p.name + "\ntagger " + p.tagger + " "
	rest, ok := strings.CutPrefix(is, want)
	_, words, _ := strings.Cut(rest, "\n\n")
	if !ok {
		return fmt.Errorf("it is of another commit or by somebody else:\n%s", head(is))
	}
	if words != p.text {
		return fmt.Errorf("it says something else:\n%s", head(words))
	}
	return nil
}

// signed wants a tag object of that name, on a commit, with an SSH signature by a key that allowed gives to the tagger's address, today: the
// tag's own date is only what somebody wrote. It gives what is signed.
func (r Repo) signed(id, name, allowed string) (is string, err error) {
	all, err := git.Raw(r.Root, "cat-file", "tag", id)
	if err != nil {
		return "", fmt.Errorf("%s is no signed tag: %w", name, err)
	}
	top, _, _ := strings.Cut(all, "\n\n")
	lines := strings.Split(top, "\n")
	if len(lines) != 4 || lines[1] != "type commit" || lines[2] != "tag "+name {
		return "", fmt.Errorf("the tag object is not of the name %s, or not of a commit", name)
	}
	// a signature of another kind may stand behind a good one
	i := strings.LastIndex(all, "\n-----BEGIN ") + 1
	if !strings.HasPrefix(all[i:], "-----BEGIN SSH SIGNATURE-----\n") {
		return "", fmt.Errorf("%s has no SSH signature", name)
	}
	dir, err := os.MkdirTemp("", "roads")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	err = errors.Join(os.WriteFile(dir+"/may", []byte(allowed), 0o600), os.WriteFile(dir+"/sig", []byte(all[i:]), 0o600))
	if err == nil {
		_, err = command(dir, nil, all[:i], "ssh-keygen", "-Y", "verify", "-f", "may", "-I", address(lines[3]), "-n", "git", "-s", "sig")
	}
	if err != nil {
		return "", fmt.Errorf("no key that %s gives to %s today signed %s: %w", signers, address(lines[3]), name, err)
	}
	return all[:i], nil
}

// Page makes the page of a version that is out, or finds it there.
func (r Repo) Page(v changes.Version) (t Tagged, ps Problems) {
	t.Version = "v" + v.String()
	t.Steps = []string{"make the page of " + t.Version + " on GitHub, from the changelog it was tagged with"}
	r, err := r.committed()
	if ps.failed(err, "commit it") {
		return t, ps
	}
	if r.Conf.NoPage {
		ps.tell(`nothing is left to do once the tag is out. For a page after all: "page": true, landed, and run it again`, "%s says that a release has no page", config.Name)
	}
	if !r.secret(&ps, r.Conf.Module) {
		return t, ps
	}
	r.line("== this asks origin and, by gh, github.com")
	p := r.out(&ps, v)
	t.Commit = p.commit
	if len(ps) > 0 {
		return t, ps
	}
	t.Page, err = r.there(p)
	if ps.failed(err, "look at it on GitHub: roads writes over nobody's page. Once that is mended: "+Approved+"="+p.name+" roads release page "+p.name) {
		return t, ps
	}
	if t.Page == "" {
		t.Page, ps = r.send(p)
	}
	if t.Page != "" {
		t.Done = 1
	}
	return t, ps
}

// out is all that has to hold of a version that is out: origin's tag is signed by one whom origin's trunk names, and is on that trunk. The
// page is what the changelog of that very commit says.
func (r Repo) out(ps *Problems, v changes.Version) (p parcel) {
	p = parcel{v: v, name: "v" + v.String(), page: true, to: r.origin(ps)}
	if p.to == "" {
		return p
	}
	// without force for the tag: one here that is not origin's is a refusal of git's
	const there = "refs/remotes/origin/" + git.Trunk
	ref := "refs/tags/" + p.name
	_, err := git.Run(r.Root, "-c", "core.hooksPath="+os.DevNull, "fetch", "--no-tags", p.to, "+refs/heads/"+git.Trunk+":"+there, ref+":"+ref)
	if ps.failed(err, "is it pushed? If the tag here is another than origin's, one of them was moved: find out which before anything else") {
		return p
	}
	p.tag, err = git.Run(r.Root, "rev-parse", ref)
	commit, err2 := git.Run(r.Root, "rev-parse", ref+"^{commit}")
	if ps.failed(errors.Join(err, err2), "git show "+p.name) {
		return p
	}
	_, err = r.signed(p.tag, p.name, r.allowed(ps, there))
	ps.failed(err, "find out who made it. If it is not ours: the maintainers, at once; GitHub's rules for v* tags; and a new version that retracts it")
	p.commit = commit
	if _, err := git.Run(r.Root, "merge-base", "--is-ancestor", commit, there); err != nil {
		ps.tell("find out how it came there; the next version retracts it", "%s is of the commit %.12s, which is not on origin's %s", p.name, commit, git.Trunk)
	}
	log, err := git.Raw(r.Root, "cat-file", "blob", commit+":"+logName)
	if !ps.failed(err, "git show "+p.name) {
		p.text, err = changes.Notes(log, v)
		ps.failed(err, "write the page by hand")
	}
	return p
}
