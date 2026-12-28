package public

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// What an independent review found in the commands themselves, and the faults that no test saw then.

func (l *lab) script(file, s string) {
	l.t.Helper()
	l.put(file, "#!/bin/sh\n"+s)
	if err := os.Chmod(file, 0o755); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) id(rev string) string { return l.git(l.pub, "rev-parse", rev) }

// TestLeaksSubmodule: no setting hides a submodule, and none hides what is not committed from build.
func TestLeaksSubmodule(t *testing.T) {
	l := newLooker(t)
	other := l.git(l.priv, "rev-parse", "HEAD")
	l.git(l.pub, "update-index", "--add", "--cacheinfo", "160000,"+other+",vendor/moorhen")
	l.git(l.pub, "commit", "-qm", "fix: x")
	l.git(l.pub, "config", "diff.ignoreSubmodules", "all")
	l.put(l.pub+"/.gitmodules", "[submodule \"z\"]\n\tpath = vendor/moorhen\n\turl = ./z\n\tignore = all\n")
	l.see("a submodule that is to be ignored", "name vendor/moorhen moorhen [names.txt:3] (in the file's name)", "no-file vendor/moorhen")
}

// TestLeaksEncoding: words that are not UTF-8 are told, whatever git says of them.
func TestLeaksEncoding(t *testing.T) {
	l := newLooker(t)
	l.put(l.top+"/m", "fix: k\xe9strel is a customer\n")
	l.git(l.pub, "-c", "i18n.commitEncoding=ISO-8859-1", "commit", "-q", "--allow-empty", "-F", l.top+"/m")
	c := "commit " + short(l.lab)
	l.see("a message", "unreadable "+c, "name "+c+" kestrel [names.txt:2] (in Latin-1)", "unreadable "+c)
	l.put(l.top+"/who", "[user]\n\tname = K\xe9strel\n") // no argument on Windows has such a byte
	l.git(l.pub, "-c", "i18n.commitEncoding=ISO-8859-1", "-c", "include.path="+l.top+"/who", "commit", "-q", "--allow-empty", "-m", "fix: x")
	c = "commit " + short(l.lab)
	l.see("an author", "unreadable "+c, "name "+c+" kestrel x2 [names.txt:2] (in Latin-1)", "unreadable "+c)
	l.git(l.pub, "-c", "i18n.commitEncoding=ISO-8859-1", "commit", "-q", "--allow-empty", "-m", "fix: x")
	l.see("an encoding, and plain words", "unreadable commit "+short(l.lab))
}

// TestLeaksNames: a private name is not told by the name of a file, however that is written, where nobody at a terminal reads it.
func TestLeaksNames(t *testing.T) {
	l := newLooker(t)
	for _, f := range []string{strings.TrimRight(b64("kestrel plan"), "=") + ".md", "%6bestrel.md", personal + ".txt", "jane@customer.example.eml", "docs/plans.md"} {
		l.put(l.pub+"/"+f, "x\n")
	}
	l.commit(l.pub, "fix: x")
	r := l.repo(l.pub)
	r.Shown = false
	got, ps := r.Leaks("HEAD")
	wants(t, "names of files", ps)
	for _, f := range got.Findings {
		if !strings.HasPrefix(f.File, "file ") || f.Text != "" {
			t.Errorf("%+v", f)
		}
	}
	if len(got.Findings) != 7 {
		t.Errorf("%q", finds(got.Findings))
	}
	if g := l.see2("HEAD"); !slices.Contains(g, "address jane@customer.example.eml jane@customer.example.eml (in the file's name)") {
		t.Errorf("%q", g)
	}
}

func (l *looker) see2(rev string) []string {
	l.t.Helper()
	got, ps := l.repo(l.pub).Leaks(rev)
	wants(l.t, rev, ps)
	return finds(got.Findings)
}

// TestTold: what is found and what is wrong go to two streams, and each is judged by itself.
func TestTold(t *testing.T) {
	l := newLab(t)
	l.git(l.priv, "update-index", "--add", "--cacheinfo", "160000,"+l.git(l.priv, "rev-parse", "HEAD")+",kestrel")
	l.git(l.priv, "commit", "-qm", "chore: x")
	r := l.repo(l.priv)
	r.Told = false
	_, ps := r.Build(l.order())
	wants(t, "only what is found is shown", ps, "files that are not committed", "a private name, which is not said here")
	r.Shown, r.Told = false, true
	_, ps = r.Build(l.order())
	wants(t, "only what is wrong is shown", ps, "files that are not committed", "kestrel is no plain file")
}

// TestAccepted: who has looked at a file has accepted that content, and no later one; and a find as often as it is there.
func TestAccepted(t *testing.T) {
	l := newLooker(t)
	l.put(l.pub+"/a.pdf", "%PDF-1.4\n%\xe2\xe3\xcf\xd3\nnothing")
	l.put(l.pub+"/b.md", "kestrel kestrel")
	l.commit(l.pub, "fix: x")
	l.put(l.list+"/kite.accept.txt", "unreadable *.pdf "+l.id("HEAD:a.pdf")+"\nname b.md kestrel 2\n")
	if g := l.see2("HEAD"); len(g) != 0 {
		t.Errorf("%q", g)
	}
	l.put(l.pub+"/a.pdf", "%PDF-1.4\n%\xe2\xe3\xcf\xd3\nsomething")
	l.commit(l.pub, "fix: x")
	l.put(l.pub+"/b.md", "a kestrel")
	l.commit(l.pub, "fix: x")
	l.see("another content, and one less", "unreadable a.pdf", "unreadable a.pdf", "name b.md:1 kestrel [names.txt:2]")
}

// TestLeaksChanged: what a commit changes is looked at like what it brings, on every side of a merge, and as it is pushed.
func TestLeaksChanged(t *testing.T) {
	l := newLooker(t)
	l.put(l.pub+"/README.md", "# Kite\n\na kestrel\n")
	l.commit(l.pub, "fix: x")
	l.see("a file that was there", "name README.md:3 kestrel [names.txt:2]")

	l.git(l.pub, "switch", "-qc", "side")
	l.commit(l.pub, "fix: as the kestrel does")
	side := short(l.lab)
	l.git(l.pub, "switch", "-q", "trunk")
	l.git(l.pub, "merge", "-q", "--no-ff", "-m", "Merge side", "side")
	l.see("the other side of a merge", "name commit "+side+":1 kestrel [names.txt:2]")
	l.git(l.pub, "branch", "-qD", "side")

	bad := l.commit(l.pub, "fix: as the kestrel does")
	l.commit(l.pub, "fix: x")
	l.put(l.pub+"/.git/info/grafts", l.id("HEAD")+"\n")
	l.see("a history that is cut here", "name commit "+bad[:12]+":1 kestrel [names.txt:2]")
	os.Remove(l.pub + "/.git/info/grafts")

	l.commit(l.pub, "fix: as the kestrel does")
	bad = short(l.lab)
	t.Setenv("GIT_NAMESPACE", "elsewhere")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "roads.private")
	t.Setenv("GIT_CONFIG_VALUE_0", "/nowhere")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'roads.private'='/nowhere'")
	r := l.repo(l.pub)
	got, ps := r.Leaks("trunk")
	wants(t, "git's variables", ps)
	found(t, "git's variables", got.Findings, "name commit "+bad+":1 kestrel [names.txt:2]")
	for _, e := range repo(l.pub).cmd("status").Env {
		if strings.HasPrefix(e, "GIT_CONFIG_C") || strings.HasPrefix(e, "GIT_CONFIG_K") || strings.HasPrefix(e, "GIT_CONFIG_V") || strings.HasPrefix(e, "GIT_CONFIG_P") || strings.HasPrefix(e, "GIT_NAMESPACE") {
			t.Errorf("git gets %s", e)
		}
	}
}

// TestLeaksLong: what is longer than is read is told, and never passed over.
func TestLeaksLong(t *testing.T) {
	l := newLooker(t)
	was := maxFile
	defer func() { maxFile = was }()
	maxFile = 1000
	l.put(l.pub+"/a.md", strings.Repeat("a kestrel\n", 100)+"x")
	l.put(l.pub+"/b.md", strings.Repeat("a", 1000))
	l.commit(l.pub, "fix: x")
	l.see("a long file", "too-big a.md")
	l.put(l.priv+"/a.md", strings.Repeat("a", 1001))
	l.commit(l.priv, "chore: x")
	o := l.order()
	o.Dir = l.top + "/more"
	_, ps := l.repo(l.priv).Build(o)
	wants(t, "a long file to build with", ps, "a.md is larger than is read")
}

// TestLeaksWho: the user, the machine, and whoever stands in the private repository's commits, tags and settings are looked for without a list.
func TestLeaksWho(t *testing.T) {
	l := newLab(t)
	l.git(l.priv, "-c", "user.email=tagger@home.example", "tag", "-am", "x", "v1")
	l.git(l.priv, "config", "user.email", "settings@home.example")
	wasUser, wasHost := whoami, machines
	defer func() { whoami, machines = wasUser, wasHost }()
	name, host := `CORP\Birdy`, "nestling"
	whoami = func() (*user.User, error) { return &user.User{Username: name}, nil }
	more := []string{"MacBook Pro", "macbook-pro-2", "Linux", "archlinux", "server", "Desktop", "runner", "Dr. Finch’s Mac", "Rob's Box"}
	machines = func() []string { return append(more[:len(more):len(more)], host) }
	l.built()
	first := l.id("HEAD")
	l.put(l.pub+"/a.md", "birdy\nNestling\ntagger@home.example\nsettings@home.example\n"+personal+"\nroot, box, ab, localhost, macbook pro, MacBook-Pro-2\n"+
		"a linux server, archlinux, a desktop, the runner\nDr. Finch's Mac\ndr. finch’s mac\nRob’s Box, rob's box\nDr. Finch\n")
	l.commit(l.pub, "fix: x")
	see := func(short int, want ...string) {
		t.Helper()
		got, ps := l.repo(l.pub).Leaks("HEAD")
		wants(t, "who", ps)
		if got.Short != short {
			t.Errorf("%d names are told to be too short, and not %d", got.Short, short)
		}
		found(t, "who", slices.DeleteFunc(got.Findings, func(f *Finding) bool { return f.Kind != "user" }), want...)
	}
	mails := []string{"user a.md:5 " + personal, "user a.md:4 settings@home.example", "user a.md:3 tagger@home.example",
		"user a.md:9 dr. finch’s mac", "user a.md:8 dr. finch's mac", "user a.md:10 rob’s box", "user a.md:10 rob's box"}
	see(0, append(mails, "user a.md:2 nestling", "user a.md:1 birdy")...)
	name, host = "root", "bóxy" // four letters
	see(1, mails...)
	name, host = "ab", "Moor"
	see(2, mails...)
	name, host = "ab", "localhost"
	see(1, mails...)
	name, host = "root", "Wren"
	l.put(l.list+"/names.txt", someNames+"\n=wren\n")
	see(0, mails...)
	l.git(l.pub, "reset", "-q", "--hard", first)
}

// TestLeaksPublished: what the project publishes of itself is no find where a name of this machine or its user is a part of it: who has the repository,
// and who is on the list of public addresses. Elsewhere the same name is one, and an address of the private commits is one wherever it stands.
func TestLeaksPublished(t *testing.T) {
	l := newLab(t)
	wasUser, wasHost := whoami, machines
	defer func() { whoami, machines = wasUser, wasHost }()
	l.put(l.list+"/addresses.txt", "Wren Owl <wren9@public.example>\n1+wren9@users.noreply.github.com\n"+personal+"\n")
	l.built()
	l.put(l.pub+"/a.md", "by Wren Owl, wren9@public.example, 1+wren9@users.noreply.github.com\n"+personal+"\nssh wren9@x\nmy bird\nwren owls\nwren\ngithub.com/birds/kite\na wrenWren Owl\n")
	l.commit(l.pub, "fix: x")
	see := func(name, host string, want ...string) {
		t.Helper()
		whoami = func() (*user.User, error) { return &user.User{Username: name}, nil }
		machines = func() []string { return []string{host} }
		got, ps := l.repo(l.pub).Leaks("HEAD")
		wants(t, "published", ps)
		found(t, name+" at "+host, slices.DeleteFunc(got.Findings, func(f *Finding) bool { return f.Kind != "user" && f.Kind != "address" }), want...)
	}
	first, last := "user a.md:2 "+personal, "address a.md:2 "+personal // an address of the private commits, as both
	see("birds", "nestling", first, last)                              // the module is github.com/birds/kite
	see("bird", "birds", first, "user a.md:4 bird", last)
	see("wren9", "nestling", first, "user a.md:3 wren9", last)
	see("wren", "wren owl", first, "user a.md:3 wren x3", last)
	see("nobody", "birds-mac", first, last)
	if got, ps := l.repo(l.pub).Addresses(""); len(ps) > 0 || len(got) != 1 {
		t.Errorf("%+v %v", got, ps)
	}
}

// TestLeaksOneWord: a name of one word is anybody's. Only its address beside it says that it is the listed one, and of the owner's only the module's path.
func TestLeaksOneWord(t *testing.T) {
	l := newLab(t)
	wasUser, wasHost := whoami, machines
	defer func() { whoami, machines = wasUser, wasHost }()
	machines = func() []string { return []string{"nestling"} }
	l.put(l.list+"/addresses.txt", "Wren <wren9@public.example>\n")
	l.built()
	l.put(l.pub+"/a.md", "Wren <wren9@public.example>\nssh wren@buildhost\nby Wren\ngithub.com/birds/kite github.com:birds/kite.git birds/kite github.com/birds github.com:birds/nest\nssh birds@buildhost\nbirds\n")
	l.commit(l.pub, "fix: x")
	for name, want := range map[string]string{"wren": "user a.md:2 wren x2", "birds": "user a.md:5 birds x2"} {
		whoami = func() (*user.User, error) { return &user.User{Username: name}, nil }
		got, ps := l.repo(l.pub).Leaks("HEAD")
		wants(t, name, ps)
		found(t, name, slices.DeleteFunc(got.Findings, func(f *Finding) bool { return f.Kind != "user" }), want)
	}
}

// TestHide: the home directory is in no problem.
func TestHide(t *testing.T) {
	l := newLab(t)
	t.Setenv("HOME", l.top)
	t.Setenv("USERPROFILE", filepath.FromSlash(l.top))
	l.built()
	ps := Problems{{What: "cannot read " + l.top + "/x", Fix: "see to it"}, {What: "x", Fix: "ask the kestrel"}, {What: "or " + filepath.FromSlash(l.top) + "x", Fix: "y"}}
	r := l.repo(l.pub)
	r.Told = false
	k := r.begin(&Problems{}, false)
	k.hide(ps)
	if ps[0].What != "cannot read ~/x" || ps[2].What != "or ~x" || strings.Contains(ps[1].Fix, "kestrel") {
		t.Errorf("%+v", ps)
	}
}

// TestBuildAnywhere: whatever this machine's git is set to, the same commit comes out, and nothing of its runs.
func TestBuildAnywhere(t *testing.T) {
	l := newLab(t)
	b, ps := l.repo(l.priv).Build(l.order())
	wants(t, "here", ps)
	l.script(l.top+"/hooks/reference-transaction", "touch '"+l.top+"/ran'\n")
	l.put(l.top+"/attributes", "*.md filter=evil\n")
	for i, c := range []string{"[core]\n autocrlf = true\n eol = crlf\n safecrlf = true\n", "[commit]\n gpgsign = true\n[i18n]\n commitEncoding = ISO-8859-1\n[init]\n defaultBranch = x\n",
		"[core]\n hooksPath = " + l.top + "/hooks\n fsmonitor = touch " + l.top + "/ran\n", "[core]\n attributesFile = " + l.top + "/attributes\n[filter \"evil\"]\n smudge = \"touch " + l.top + "/ran; cat\"\n"} {
		l.put(l.top+"/config", c)
		t.Setenv("GIT_CONFIG_GLOBAL", l.top+"/config")
		o := l.order()
		o.Dir = l.top + "/b" + itoa(i)
		again, ps := l.repo(l.priv).Build(o)
		wants(t, c, ps)
		if again.Commit != b.Commit {
			t.Errorf("%s: another commit", c)
		}
		if _, err := os.Stat(l.top + "/ran"); err == nil && i < 3 { // a filter runs where files are written, and changes nothing that is committed
			t.Errorf("%s: something of it ran", c)
		}
	}
}

// TestBuildCase: names that only differ by capitals are two; and a tool's own file is one however it is written.
func TestBuildCase(t *testing.T) {
	l := newLab(t)
	l.put(l.priv+"/sub/claude.md", "x\n")
	l.put(l.priv+"/a/.Claude/x", "x\n")
	l.commit(l.priv, "chore: x")
	b, ps := l.repo(l.priv).Build(l.order())
	wants(t, "small letters", ps)
	if b.Files != 3 || b.Kept != 6 {
		t.Errorf("%+v", b)
	}
	l.put(l.pub+"/x/Claude.MD", "x\n")
	l.commit(l.pub, "fix: x")
	got, ps := l.repo(l.pub).Leaks("HEAD")
	wants(t, "small letters there", ps)
	if !slices.Contains(finds(got.Findings), "private-file x/Claude.MD") {
		t.Errorf("%q", finds(got.Findings))
	}

	cmd := exec.Command("git", "-C", l.priv, "mktree")
	cmd.Stdin = strings.NewReader(l.git(l.priv, "ls-tree", "HEAD") + "\n040000 tree " + l.git(l.priv, "rev-parse", "HEAD:notes") + "\tDocs\n")
	tree, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	o := l.order()
	o.From, o.Dir = l.git(l.priv, "commit-tree", "-m", "x", strings.TrimSpace(string(tree))), l.top+"/two"
	l.put(l.top+"/case", "[core]\n\tignoreCase = true\n") // as git sets it by itself on a Mac and on Windows
	t.Setenv("GIT_CONFIG_GLOBAL", l.top+"/case")
	b, ps = l.repo(l.priv).Build(o)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	wants(t, "Docs beside docs", ps)
	if got := l.git(o.Dir, "ls-tree", "-r", "--name-only", b.Commit); got != "Docs/ideas.md\nREADME.md\ndocs/guide.md\nrun" {
		t.Error(got)
	}

	// The list itself has to be plain text: a line that is not read as one would let its file go out.
	l.put(l.priv+"/.public-exclude", "# ours\rdocs/plans.md\rnotes/\r")
	l.commit(l.priv, "chore: x")
	o = l.order()
	o.Dir = l.top + "/more"
	_, ps = l.repo(l.priv).Build(o)
	wants(t, "a list with other line ends", ps, ".public-exclude:1: not plain UTF-8")
	l.git(l.priv, "reset", "-q", "--hard", "HEAD~1")
	l.git(l.priv, "config", "status.showUntrackedFiles", "no")
	l.put(l.priv+"/new", "x")
	_, ps = l.repo(l.priv).Build(o)
	wants(t, "what git is told not to show", ps, "1 files that are not committed")
}

// TestShadowed: a branch and a tag that have the commit's id for a name are refused by all that looks, and those that come after the look change nothing.
func TestShadowed(t *testing.T) {
	p := newPusher(t)
	p.word()
	good := p.head()
	p.put(p.pub+"/x.md", "the kestrel deal\n")
	p.git(p.pub, "add", "-A")
	bad := p.git(p.pub, "commit-tree", "-p", "HEAD", "-m", "fix: x", p.git(p.pub, "write-tree"))
	p.git(p.pub, "reset", "-q", "--hard")
	for _, name := range []string{"refs/tags/" + good, "refs/heads/" + good, "refs/tags/trunk"} {
		p.git(p.pub, "update-ref", name, bad)
		p.push(name, name)
		_, ps := p.r.Leaks("trunk")
		wants(t, name, ps, name)
		_, ps = p.r.Addresses("trunk")
		wants(t, name, ps, name)
		p.git(p.pub, "update-ref", "-d", name)
	}
	got, ps := p.r.Push(func(Pushed) {
		p.git(p.pub, "update-ref", "refs/tags/"+good, bad)
		p.git(p.pub, "update-ref", "refs/heads/"+good, bad)
		p.git(p.pub, "replace", good, bad)
	})
	wants(t, "after the look", ps)
	if refs := p.git(p.bare, "for-each-ref", "--format=%(objectname) %(refname)"); !got.Done || refs != good+" refs/heads/trunk" {
		t.Errorf("done %v, and there is %s, not %s", got.Done, refs, good)
	}
	p.git(p.priv, "tag", "trunk", "HEAD")
	_, ps = p.repo(p.priv).Build(p.order())
	wants(t, "build", ps, "refs/tags/trunk")
}

// TestPushAttacks: a push goes to the address that was looked at, with the commit that was looked at, and nothing beside it.
func TestPushAttacks(t *testing.T) {
	const good = ""
	for _, c := range []struct {
		name string
		do   func(p *pusher, evil string) (race func())
		want string
	}{
		{"origin leads elsewhere after the look", func(p *pusher, evil string) func() {
			return func() { p.git(p.pub, "remote", "set-url", "origin", evil) }
		}, good},
		{"a pushurl after the look", func(p *pusher, evil string) func() {
			return func() { p.git(p.pub, "remote", "set-url", "--add", "--push", "origin", evil) }
		}, good},
		{"a rule after the look", func(p *pusher, evil string) func() {
			return func() { p.git(p.pub, "config", "url."+evil+".insteadOf", p.bare) }
		}, "git is set to lead"},
		{"a rule for pushes, beside a pushurl", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote.origin.pushurl", p.bare)
			p.git(p.pub, "config", "url."+evil+".pushInsteadOf", p.bare)
			return nil
		}, "git is set to lead"},
		{"a rule that fits every address", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote.origin.pushurl", p.bare)
			p.git(p.pub, "config", "url."+evil+"/.pushInsteadOf", "")
			return nil
		}, "git is set to lead"},
		{"a remote by the name of the address", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote."+p.bare+".pushurl", evil)
			return nil
		}, "git is set to lead"},
		{"another helper", func(p *pusher, evil string) func() { p.git(p.pub, "config", "remote.origin.vcs", "evil"); return nil }, good},
		{"another program there", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote.origin.receivepack", "git-receive-pack '"+evil+"' #")
			return nil
		}, good},
		{"a mirror", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote.origin.mirror", "true")
			return nil
		}, good},
		{"more to push", func(p *pusher, evil string) func() {
			p.git(p.pub, "config", "remote.origin.push", "+refs/heads/*:refs/heads/*")
			return nil
		}, good},
		{"matching branches", func(p *pusher, evil string) func() { p.git(p.pub, "config", "push.default", "matching"); return nil }, good},
		{"a hook that pushes more", func(p *pusher, evil string) func() {
			p.script(p.pub+"/.git/hooks/pre-push", "[ -n \"$IN\" ] && exit 0\nIN=1 git push -q origin side\n")
			return nil
		}, good},
		{"a hook elsewhere", func(p *pusher, evil string) func() {
			p.script(p.top+"/hooks/pre-push", "[ -n \"$IN\" ] && exit 0\nIN=1 git push -q origin side\n")
			p.git(p.pub, "config", "core.hooksPath", p.top+"/hooks")
			return nil
		}, good},
		{"the shell's settings", func(p *pusher, evil string) func() {
			t.Setenv("GIT_CONFIG_COUNT", "1")
			t.Setenv("GIT_CONFIG_KEY_0", "remote.origin.pushurl")
			t.Setenv("GIT_CONFIG_VALUE_0", evil)
			return nil
		}, good},
		{"words for the other side", func(p *pusher, evil string) func() {
			p.git(p.bare, "config", "receive.advertisePushOptions", "true")
			p.script(p.bare+"/hooks/pre-receive", "[ \"${GIT_PUSH_OPTION_COUNT:-0}\" = 0 ]\n")
			p.git(p.pub, "config", "push.pushOption", "kestrel")
			return nil
		}, good},
		{"a signature", func(p *pusher, evil string) func() { p.git(p.pub, "config", "push.gpgSign", "true"); return nil }, good},
		{"another commit after the look", func(p *pusher, evil string) func() { return func() { p.commit(p.pub, "fix: as the kestrel does") } }, good},
		{"a pull request there", func(p *pusher, evil string) func() {
			p.git(p.bare, "fetch", "-q", p.priv, "trunk:refs/pull/1/head")
			return nil
		}, "origin holds 1 branches or tags"},
		{"another HEAD there", func(p *pusher, evil string) func() {
			p.git(p.bare, "fetch", "-q", p.priv, "trunk")
			p.git(p.bare, "update-ref", "--no-deref", "HEAD", "FETCH_HEAD")
			return nil
		}, "origin holds 1 branches or tags"},
		{"a signed tag there", func(p *pusher, evil string) func() {
			p.git(p.pub, "tag", "-am", "x", "v1")
			p.git(p.pub, "push", "-q", "origin", "v1")
			p.git(p.pub, "tag", "-d", "v1")
			p.git(p.pub, "tag", "-am", "y", "v1")
			return nil
		}, "origin holds 1 branches or tags"},
		{"trunk is moved there at once", func(p *pusher, evil string) func() {
			p.git(p.bare, "fetch", "-q", p.priv, "trunk:refs/kept")
			p.script(p.bare+"/hooks/post-receive", "git update-ref refs/heads/trunk refs/kept\ngit update-ref -d refs/kept\n")
			p.git(p.bare, "config", "transfer.hideRefs", "refs/kept")
			return nil
		}, "the remote has something else"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPusher(t)
			evil := p.top + "/evil.git"
			p.git(p.top, "init", "-q", "--bare", "-b", "trunk", evil)
			p.git(p.pub, "update-ref", "refs/heads/side", p.git(p.pub, "commit-tree", "-m", "kestrel", "HEAD^{tree}"))
			p.word()
			head := p.head()
			race := c.do(p, evil)
			got, ps := p.r.Push(func(Pushed) {
				if race != nil {
					race()
				}
			})
			there := p.git(p.bare, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads")
			if c.want == good {
				wants(t, c.name, ps)
				if !got.Done || there != "refs/heads/trunk "+head {
					t.Errorf("done: %v, %q", got.Done, there)
				}
			} else {
				wants(t, c.name, ps, c.want)
				if got.Done || there != "" && !strings.HasSuffix(c.want, "else") {
					t.Errorf("done: %v, %q", got.Done, there)
				}
			}
			if s := p.git(evil, "for-each-ref"); s != "" {
				t.Errorf("it went to %q", s)
			}
		})
	}
}

// TestPushAsksNobody: a setting for the address is seen before the address is used at all.
func TestPushAsksNobody(t *testing.T) {
	p := newPusher(t)
	p.script(p.top+"/other", "touch '"+p.top+"/asked'\nexec git-upload-pack \"$@\"\n")
	at := "file://" + p.bare // git takes no path for a remote's name
	p.r.Expected = func(_, url string) bool { return url == at }
	p.git(p.pub, "remote", "set-url", "origin", at)
	p.git(p.pub, "config", "remote."+at+".uploadpack", p.top+"/other")
	p.word()
	p.push("another program tells what is there", "git is set to lead")
	if _, err := os.Stat(p.top + "/asked"); err == nil {
		t.Error("it was asked")
	}
}

// TestPushSubmodules: git looks after no submodule's own push.
func TestPushSubmodules(t *testing.T) {
	p := newPusher(t)
	other := p.git(p.priv, "rev-parse", "HEAD")
	p.git(p.top, "clone", "-q", p.priv, p.pub+"/sub")
	p.put(p.pub+"/.gitmodules", "[submodule \"sub\"]\n\tpath = sub\n\turl = ./sub\n")
	p.git(p.pub, "add", ".gitmodules", "sub")
	p.git(p.pub, "commit", "-qm", "fix: x")
	p.git(p.pub+"/sub", "checkout", "-q", "-b", "x")
	p.put(p.pub+"/sub/y", "y")
	p.git(p.pub+"/sub", "add", "y")
	p.git(p.pub+"/sub", "-c", "user.name=x", "-c", "user.email=x@y.example", "commit", "-qm", "x")
	p.git(p.pub, "add", "sub")
	p.git(p.pub, "commit", "-qm", "fix: x")
	p.put(p.list+"/kite.accept.txt", "no-file sub "+other+"\nno-file sub "+p.git(p.pub, "rev-parse", "HEAD:sub")+"\n")
	p.git(p.pub, "config", "push.recurseSubmodules", "check")
	p.word()
	p.push("a submodule that is accepted, and pushed nowhere")
}

// TestGitleaksCalled: how gitleaks is called, by a go that writes that down.
func TestGitleaksCalled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("NOT TESTED on Windows: a script cannot stand for go.exe there")
	}
	l := newLab(t)
	sum := leaksSum
	l.script(l.top+"/bin/go", `echo "$PWD|$GOFLAGS|$GOWORK|$*" >> '`+l.top+`/calls'
case $1 in
mod) echo '{"Sum": "'"$SUM"'"}' ;;
*) while [ "$1" != --report-path ]; do shift; done; echo '[]' > "$2" ;;
esac
`)
	t.Setenv("PATH", l.top+"/bin:"+os.Getenv("PATH"))
	t.Setenv("GOFLAGS", "-mod=vendor")
	t.Setenv("GOWORK", l.top+"/go.work") // off already where a gate runs this
	t.Setenv("SUM", sum)
	dir := l.top + "/kept/all"
	l.put(dir+"/0", "x")
	if _, err := Gitleaks(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(l.top + "/calls")
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")
	own, _, _ := strings.Cut(calls[0], "|")
	at := leaksModule + "@" + leaksVersion
	want := []string{own + "||off|mod download -json " + at,
		own + "||off|run " + at + " dir --config " + own + "/conf.toml --gitleaks-ignore-path " + own + " --ignore-gitleaks-allow --redact=100 --no-banner --no-color" +
			" --log-level error --max-decode-depth 5 --exit-code 0 --report-format json --report-path " + own + "/report.json " + dir}
	if !slices.Equal(calls, want) || filepath.Dir(own) != l.top+"/kept" {
		t.Errorf("%q\nnot\n%q", calls, want)
	}
	os.Remove(l.top + "/calls")
	t.Setenv("SUM", "h1:another")
	if _, err := Gitleaks(dir); err == nil || !strings.Contains(err.Error(), "its hash is another") {
		t.Error(err)
	}
	if b, _ := os.ReadFile(l.top + "/calls"); strings.Contains(string(b), "|run ") {
		t.Error("another gitleaks was run")
	}
}

// TestNamed: the names of the machine are those that somebody gave it, and never none.
func TestNamed(t *testing.T) {
	if len(named()) == 0 {
		t.Fatal("this machine has no name")
	}
	was, wasFile := scutil, hostname
	defer func() { scutil, hostname = was, wasFile }()
	dir := t.TempDir()
	scutil, hostname = dir+"/scutil", dir+"/hostname"
	here, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	here, _, _ = strings.Cut(here, ".")
	see := func(want ...string) {
		t.Helper()
		if got := named(); !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	see(here)
	if err := os.WriteFile(hostname, []byte("wren.home\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	see("wren")
	if runtime.GOOS == "windows" {
		t.Skip("NOT TESTED on Windows: scutil, which is a Mac's")
	}
	// as a Mac's says it: a line, and an error for one that is not set
	script := "#!/bin/sh\n[ $1 = --get ] || exit 1\ncase $2 in\nComputerName) echo \"Dr. Finch’s Mac\" ;;\nLocalHostName) echo Dr-Finchs-Mac ;;\n"
	if err := errors.Join(os.Remove(hostname), os.WriteFile(scutil, []byte(script+"*) exit 1 ;;\nesac\n"), 0o755)); err != nil {
		t.Fatal(err)
	}
	see("Dr. Finch’s Mac", "Dr-Finchs-Mac")
	if err := os.WriteFile(scutil, []byte(script+"HostName) echo finch.nest.example ;;\nesac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	see("Dr. Finch’s Mac", "Dr-Finchs-Mac", "finch")
	if err := os.WriteFile(scutil, []byte("#!/bin/sh\n[ $2 = ComputerName ] && echo finch.nest\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	see("finch.nest", "finch")
}

// TestLeaksWhere: which of the two repositories was looked through is said; and where its path has a private name, only to a person.
func TestLeaksWhere(t *testing.T) {
	l := newLab(t)
	l.built()
	t.Setenv("HOME", l.top)
	t.Setenv("USERPROFILE", l.top)
	for _, shown := range []bool{true, false} {
		for root, want := range map[string]string{l.pub: "~/pub", l.priv: "~/priv"} {
			r := l.repo(root)
			r.Shown = shown
			if got, _ := r.Leaks("HEAD"); got.Dir != want {
				t.Errorf("%q, want %q", got.Dir, want)
			}
		}
	}
	at := l.top + "/kestrel"
	l.git(l.top, "clone", "-q", l.pub, at)
	for shown, want := range map[bool]string{true: "~/kestrel", false: ""} {
		r := l.repo(at)
		r.Shown = shown
		if got, _ := r.Leaks("HEAD"); got.Dir != want {
			t.Errorf("%q, want %q", got.Dir, want)
		}
	}
	t.Setenv("HOME", l.top+"/elsewhere")
	t.Setenv("USERPROFILE", l.top+"/elsewhere")
	if got, _ := l.repo(l.pub).Leaks("HEAD"); got.Dir != l.pub {
		t.Errorf("%q", got.Dir)
	}
}

// TestLeaksTool: the address of roads, which roads itself writes into every repository, is no find; another of the same owner is.
func TestLeaksTool(t *testing.T) {
	s := &scanner{l: lists(t), owner: "develroads", repo: "kite"}
	s.begin("a.md", "")
	s.text("github.com/develroads/roads and develroads/Roads, develroads/kite; github.com/develroads/road and develroads/roads-x", "", 1, 0)
	var got []string
	for _, f := range s.end() {
		if f.Kind == "repository" {
			got = append(got, f.Text)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"develroads/road", "develroads/roads-x"}) {
		t.Errorf("%q", got)
	}
}
