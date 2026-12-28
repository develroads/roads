package release

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/goproxy"
)

// Public is where everybody's Go asks: a proxy and a checksum log, by GOPROXY's and GOSUMDB's own words. Go itself does the asking, and
// checks the log's signature and its tree.
// Hub is where a stranger's git finds repositories, "" is GitHub.
type Public struct{ Proxy, Log, Hub string }

// Go is what a Go that nobody has set up asks.
var Go = Public{"https://proxy.golang.org", "sum.golang.org", github}

const github = "https://github.com/"

// env is a stranger's: nothing of this machine's settings, which may well pass by the proxy, and all that Go keeps in a directory of its own.
func (p Public) env(dir string) []string {
	return append(append(plain(), ways()...), "GOPROXY="+p.Proxy, "GOSUMDB="+p.Log, "GOPATH="+dir, "GOFLAGS=-modcacherw")
}

// ways are what this shell says of the ways out: by which proxy, and over which protocols. Who has shut them has shut them for roads too.
func ways() (env []string) {
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy", "GIT_ALLOW_PROTOCOL", "GOVULNDB"} {
		if v, set := os.LookupEnv(k); set {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// shut is an error where this shell lets git not ask the hub: then nothing else asks it either.
func (p Public) shut() error {
	hub := or(p.Hub, github)
	scheme, _, _ := strings.Cut(hub, ":")
	if may, set := os.LookupEnv("GIT_ALLOW_PROTOCOL"); set && !slices.Contains(strings.Split(may, ":"), scheme) {
		return fmt.Errorf("GIT_ALLOW_PROTOCOL is %q here, and does not let %s be asked", may, hub)
	}
	return nil
}

// Verified is a version as a stranger gets it.
type Verified struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Sum     string `json:"sum"`
	Printed string `json:"printed"`
}

// Verify asks for v as a stranger would, and holds what comes to our own tree. Nobody is asked where this machine's settings say that the module is
// private or that the proxy is shut; and nobody but origin and GitHub before the module is known to be public.
func (r Repo) Verify(v changes.Version) (got Verified, ps Problems) {
	got.Version = "v" + v.String()
	r.open(&ps)
	if !r.secret(&ps, r.Conf.Module) {
		ps[len(ps)-1].Fix += ". If it stays private, its tag is checked by hand: " + ByHand(got.Version)
	}
	if len(ps) > 0 {
		return got, ps
	}
	r.line("== this asks origin, %s and, by gh, github.com; and once the module is seen to be public %s and %s", or(r.Public.Hub, github), r.Public.Proxy, r.Public.Log)
	if r.Conf.Program == nil {
		ps.tell(`"program" in `+config.Name, "no program is named that a stranger can build")
	}
	p := r.out(&ps, v)
	commit := p.commit
	r.public(&ps, got.Version)
	if len(ps) == 0 {
		r.seen(&ps, p)
	}
	if len(ps) > 0 {
		return got, ps
	}
	dir, err := os.MkdirTemp("", "roads")
	if ps.failed(err, "") {
		return got, ps
	}
	defer os.RemoveAll(dir)

	ours, err := r.ours(filepath.Join(dir, "ours"))
	if ps.failed(err, "go env") {
		return got, ps
	}
	own, err := r.fetch(dir, ours, got.Version)
	if ps.failed(err, "Go cannot make a module of the tag: the next version mends and retracts it") {
		return got, ps
	}
	env := r.Public.env(filepath.Join(dir, "theirs"))
	r.line("== asking %s and %s for %s, for as long as %s", r.Public.Proxy, r.Public.Log, got.Version, patience)
	theirs, err := r.fetch(dir, env, got.Version)
	if ps.failed(err, "a version just pushed may take a minute, and half an hour where somebody asked for it before. SECURITY ERROR is another matter: tell the maintainers at once") {
		return got, ps
	}
	r.compare(&ps, got.Version, commit, own, theirs)
	if len(ps) > 0 {
		return got, ps
	}
	got.Commit, got.Sum = theirs.Origin.Hash, theirs.Sum
	r.line("== building its program as a stranger does, in an empty module cache")
	got.Printed = r.stranger(&ps, filepath.Join(dir, "stranger"), env, got.Version)
	return got, ps
}

// compare holds what everybody gets to what we made.
func (r Repo) compare(ps *Problems, version, commit string, own, theirs download) {
	const fix = "do not use it, and tell the maintainers at once: what the world gets is not what we made"
	if theirs.Version != version {
		ps.tell(fix, "the proxy answers with %s, not %s", theirs.Version, version)
	}
	if theirs.Origin.Hash != commit {
		ps.tell(fix, "the proxy has %s from the commit %s, and our tag is of %s", version, or(theirs.Origin.Hash, "it does not say"), commit)
	}
	if own.Sum == "" || theirs.Sum != own.Sum {
		ps.tell(fix, "Go's checksum log has %s for %s, and our own tree is %s", theirs.Sum, version, own.Sum)
	}
}

// stranger builds the program in a module of a stranger's, and runs it.
func (r Repo) stranger(ps *Problems, dir string, env []string, version string) (printed string) {
	p := r.Conf.Program
	pkg := path.Join(r.Conf.Module, p.Package)
	var out string
	err := os.Mkdir(dir, 0o755)
	for _, args := range [][]string{{"mod", "init", "example.com/stranger"}, {"get", pkg + "@" + version}, append([]string{"run", pkg}, p.Args...)} {
		if err == nil {
			out, err = command(dir, env, "", "go", args...)
		}
	}
	if !ps.failed(err, "a stranger cannot build it: mend it in the next version") && !prints(out, p.Prints) {
		ps.tell("mend it in the next version", "a stranger's %s does not print %q, but:\n%s", pkg, p.Prints, head(out))
		return ""
	}
	return p.Prints
}

// open wants this machine's Go to be one that asks the proxy and the log which verify is about: who has shut them, or uses others, has said so.
func (r Repo) open(ps *Problems) {
	out, err := command(r.Root, nil, "", "go", "env", "GOPROXY", "GOSUMDB")
	if ps.failed(err, "go env") {
		return
	}
	proxy, log, _ := strings.Cut(strings.TrimSuffix(out, "\n"), "\n")
	const fix = "what verify asks is what everybody's Go asks, and nothing was asked. To let it, before this command alone: "
	if !slices.Contains(goproxy.List(proxy), r.Public.Proxy) {
		ps.tell(fix+"GOPROXY="+r.Public.Proxy, "GOPROXY is %q here, and does not let %s be asked", proxy, r.Public.Proxy)
	}
	if log != r.Public.Log {
		ps.tell(fix+"GOSUMDB="+quoted(r.Public.Log), "GOSUMDB is %q here, and not %s", log, r.Public.Log)
	}
	ps.failed(r.Public.shut(), fix+"env -u GIT_ALLOW_PROTOCOL")
}

// secret wants none of names to be private by this machine's settings, and says whether that is so.
func (r Repo) secret(ps *Problems, names ...string) (none bool) {
	out, err := command(r.Root, nil, "", "go", "env", "GOPRIVATE", "GONOPROXY", "GONOSUMDB")
	if ps.failed(err, "go env") {
		return false
	}
	none = true
	private := strings.Join(strings.Fields(out), ",")
	for _, name := range names {
		if matches(private, name) {
			none = false
			ps.tell("if it is public now, name the private ones one by one: go env -w GOPRIVATE=…", "GOPRIVATE says that %s is private, and what is asked keeps every name it is asked for", name)
		}
	}
	return none
}

// seen wants a stranger's git, with no login and nothing of this machine's settings, to find the tag at GitHub. gh's word alone is not enough: it is
// what a program of that name on PATH says, or a login that sees more than others do.
func (r Repo) seen(ps *Problems, p parcel) {
	repo, err := home(r.Conf.Module)
	dir, err2 := os.MkdirTemp("", "roads")
	if ps.failed(errors.Join(err, err2), "git status") {
		return
	}
	defer os.RemoveAll(dir)
	env := append(append(plain(), ways()...), "HOME="+dir, "USERPROFILE="+dir, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "GIT_ASKPASS=true", "SSH_ASKPASS=true")
	at := or(r.Public.Hub, github) + repo + ".git"
	out, err := reading(func() (string, error) { return command(dir, env, "", "git", "ls-remote", at, "refs/tags/"+p.name) })
	if err == nil && strings.TrimSpace(out) != p.tag+"\trefs/tags/"+p.name {
		err = fmt.Errorf("it has %s there, and our tag is %s", or(strings.TrimSpace(out), "none"), p.tag)
	}
	if err != nil {
		ps.tell("a module that is not public has no stranger: nothing was asked of Go's proxy or its checksum log", "without a login %s is not seen at %s: %v", p.name, at, err)
	}
}

// public wants the module to be public, by GitHub's word, and nothing it needs to be private by this machine's settings. The proxy
// keeps every name it is asked for.
func (r Repo) public(ps *Problems, version string) {
	require, err := r.requires("refs/tags/" + version)
	if ps.failed(err, "git show "+version+":go.mod") {
		return
	}
	r.secret(ps, require...)
	repo, err := home(r.Conf.Module)
	if err != nil {
		return // origin has told
	}
	seen, err := r.asks("repo", "view", repo, "--json", "visibility", "--jq", ".visibility")
	if err == nil && strings.TrimSpace(seen) != "PUBLIC" {
		err = errors.New(repo + " is " + or(strings.TrimSpace(seen), "not known") + " on GitHub")
	}
	ps.failed(err, "a module that is not public has no stranger: nothing was asked of Go's proxy or its checksum log. Its tag is checked by hand: "+ByHand(version))
}

// requires are the modules that go.mod of that commit names.
func (r Repo) requires(rev string) (all []string, err error) {
	mod, err := git.Raw(r.Root, "cat-file", "blob", rev+":go.mod")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "roads")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	name := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(name, []byte(mod), 0o644); err != nil {
		return nil, err
	}
	out, err := command(dir, nil, "", "go", "mod", "edit", "-json", name)
	var m struct{ Require []struct{ Path string } }
	if err == nil {
		err = json.Unmarshal([]byte(out), &m)
	}
	for _, q := range m.Require {
		all = append(all, q.Path)
	}
	return all, err
}

// matches is whether Go takes a module for one of a list of patterns: each is held to as many of the path's parts as it has itself.
func matches(patterns, module string) bool {
	part := strings.Split(module, "/")
	for p := range strings.SplitSeq(patterns, ",") {
		p = strings.TrimSuffix(p, "/")
		n := strings.Count(p, "/") + 1
		if n > len(part) {
			continue
		}
		if ok, _ := path.Match(p, strings.Join(part[:n], "/")); ok {
			return true
		}
	}
	return false
}
