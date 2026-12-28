package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
)

// GateState is a gate, and whether it was passed for what is committed here.
type GateState struct {
	Name string   `json:"name"`
	Kind string   `json:"kind"` // "command", "campaign", "record"
	Done bool     `json:"done"`
	Left []string `json:"left"` // what is still to be run: the command, or each fuzz target
	Why  string   `json:"why"`  // what is wrong with a record
	Not  []string `json:"not"`  // the fuzz targets that this system does not build, and so nobody runs here
	jobs []job
}

// job is one thing to run, and the name under which it is remembered.
type job struct {
	key, what string
	args      []string
	also      string // another name under which it may be remembered
}

// file is one of the last commit's.
type file struct{ mode, hash, path string }

// files are the last commit's: what is checked is what is committed, never what lies about.
func (r Repo) files() (all []file, err error) {
	list, err := git.List(r.Root, "ls-tree", "-r", "-z", "HEAD")
	for _, l := range list {
		meta, name, _ := strings.Cut(l, "\t")
		w := strings.Fields(meta) // mode, type, hash
		if len(w) != 3 {
			return nil, fmt.Errorf("git ls-tree: not understood: %q", l)
		}
		all = append(all, file{w[0], w[2], name})
	}
	return all, err
}

// key is one name for all of parts.
func key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d %s\n", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// some is a key of those files that are wanted.
func some(files []file, want func(name string) bool) string {
	var parts []string
	for _, f := range files {
		if want(f.path) {
			parts = append(parts, f.mode, f.hash, f.path)
		}
	}
	return key(parts...)
}

// code is the library as it is committed, with what it embeds here and the sums of what it needs: what a measurement says that it measured.
func (r Repo) code(env []string, files []file) (string, error) {
	embedded := map[string]bool{"go.sum": true}
	var all []goPackage
	if slices.ContainsFunc(files, func(f file) bool { return f.path == "go.mod" }) {
		var err error
		if all, err = r.list(env, "./..."); err != nil {
			return "", err
		}
	}
	for _, p := range all {
		dir, err := r.below(p.Dir)
		if err != nil {
			return "", err
		}
		for _, e := range p.EmbedFiles {
			embedded[path.Join(dir, e)] = r.changes().IsLibrary(path.Join(dir, "x.go"))
		}
	}
	return some(files, func(f string) bool { return embedded[f] || r.changes().IsLibrary(f) }), nil
}

// source is roads itself, as far as it decides what is passed.
//
//go:embed api.go decides.go fresh.go gates.go github.go land.go proc_unix.go proc_windows.go release.go tag.go turn.go unread.go verify.go words.go
var source embed.FS

// toolchain is what else a run depends on: Go, and the rules of this roads. The rest of a gate's surroundings is made by plain.
func (r Repo) toolchain(env []string) (string, error) {
	parts := []string{changes.Source, config.Source}
	all, err := source.ReadDir(".")
	for _, f := range all {
		b, err2 := source.ReadFile(f.Name())
		parts, err = append(parts, string(b)), errors.Join(err, err2)
	}
	chain, err2 := command(r.Root, env, "", "go", "env", "GOVERSION", "GOOS", "GOARCH", "GOEXPERIMENT", "CGO_ENABLED")
	return key(append(parts, chain)...), errors.Join(err, err2)
}

// memory is the file that says a thing was passed. It is beside git's own files: not committed, and the same in every worktree.
func (r Repo) memory(key string) (string, error) {
	common, err := r.clone()
	return filepath.Join(common, "roads", "release", key), err
}

func (r Repo) remembered(key string) bool {
	name, err := r.memory(key)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(name)
	return err == nil && strings.HasPrefix(string(b), "passed "+key+"\n")
}

func (r Repo) remember(key, what string) error {
	name, err := r.memory(key)
	if err != nil {
		return err
	}
	return errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte("passed "+key+"\n"+what+"\n"+time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644))
}

// gates are those of roads.json, in its order, each held to what is remembered.
func (r Repo) gates(ps *Problems, env []string, files []file, code string) (all []GateState) {
	chain, err := r.toolchain(env)
	if ps.failed(err, "go env") {
		return nil
	}
	tree := some(files, func(string) bool { return true })
	for _, g := range r.Conf.Gates {
		s := GateState{Name: g.Name}
		switch {
		case g.Record != "":
			s.Kind = "record"
			s.Why = r.record(g.Record, files, code)
			s.Done = s.Why == ""
		case g.Campaign > 0:
			s.Kind = "campaign"
			s.jobs, s.Not, err = r.campaign(env, g, files, chain)
			if ps.failed(err, "go vet ./...") {
				continue
			}
			if len(s.jobs) == 0 {
				ps.tell("write a Fuzz function, or take the gate out of "+config.Name, "gate %s: the module has no fuzz target", g.Name)
				continue
			}
		default:
			s.Kind = "command"
			j := job{key: key(append([]string{"command", tree, chain}, g.Command...)...), what: strings.Join(g.Command, " "), args: g.Command}
			if r.on != "" { // a command may ask what differs from trunk: what it found then holds for that trunk, and a release's check for any
				j.key, j.also = key("on", r.on, j.key), j.key
			}
			s.jobs = []job{j}
		}
		if g.Record == "" {
			s.jobs = slices.DeleteFunc(s.jobs, func(j job) bool { return r.remembered(j.key) || j.also != "" && r.remembered(j.also) })
			for _, j := range s.jobs {
				s.Left = append(s.Left, j.what)
			}
			s.Done = len(s.jobs) == 0
		}
		all = append(all, s)
	}
	return all
}

// record says what is wrong with a file of raw numbers: it says which code it measured, on lines of their own, "code: " and what
// roads release status calls the code.
func (r Repo) record(name string, files []file, now string) string {
	if !slices.ContainsFunc(files, func(f file) bool { return f.path == name }) {
		return name + " is not committed"
	}
	text, err := git.Raw(r.Root, "cat-file", "blob", "HEAD:"+name)
	if err != nil {
		return err.Error()
	}
	n := 0
	for l := range strings.Lines(text) {
		of, is := strings.CutPrefix(strings.TrimSpace(l), "code: ")
		if !is {
			continue
		}
		if n++; of != now {
			return fmt.Sprintf("%s is of other code (%.12s), and this is %.12s", name, of, now)
		}
	}
	if n == 0 {
		return name + " does not say which code it measured"
	}
	return ""
}

// goPackage is what go list says of a package.
type goPackage struct {
	ImportPath, Name, Dir                       string
	Standard                                    bool
	TestGoFiles, XTestGoFiles                   []string
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
}

func (r Repo) list(env []string, args ...string) (all []goPackage, err error) {
	out, err := command(r.Root, env, "", "go", append([]string{"list",
		"-json=ImportPath,Name,Dir,Standard,TestGoFiles,XTestGoFiles,EmbedFiles,TestEmbedFiles,XTestEmbedFiles"}, args...)...)
	if err != nil {
		return nil, err
	}
	for dec := jsontext.NewDecoder(strings.NewReader(out)); ; {
		var p goPackage
		if err := json.UnmarshalDecode(dec, &p); errors.Is(err, io.EOF) {
			return all, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		all = append(all, p)
	}
}

// campaign finds the module's fuzz targets. Each is remembered by its own package, tests, testdata and seeds, by the packages of this module
// it is built from, by every file beside those, but for Markdown that it cannot read, by what go.mod and go.sum name, and by the toolchain.
func (r Repo) campaign(env []string, g config.Gate, files []file, chain string) (jobs []job, not []string, err error) {
	all, err := r.list(env, "./...")
	if err != nil {
		return nil, nil, err
	}
	built := map[string]bool{}
	for _, p := range all {
		var targets []string
		for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
			dir, err := r.below(p.Dir)
			t, err2 := fuzzers(filepath.Join(p.Dir, name))
			if err := errors.Join(err, err2); err != nil {
				return nil, nil, err
			}
			built[path.Join(dir, name)] = true
			targets = append(targets, t...)
		}
		if len(targets) == 0 {
			continue
		}
		deps, err := r.list(env, "-deps", "-test", p.ImportPath)
		if err != nil {
			return nil, nil, err
		}
		own, err := r.below(p.Dir)
		if err != nil {
			return nil, nil, err
		}
		dirs, embedded := map[string]bool{}, map[string]bool{"go.mod": true, "go.sum": true}
		for _, d := range deps {
			dir, err := r.below(d.Dir)
			if d.Standard || err != nil || strings.HasSuffix(d.ImportPath, ".test") { // of others, by go.sum; the last is made by go, in its cache
				continue
			}
			dirs[dir] = true
			for _, e := range slices.Concat(d.EmbedFiles, d.TestEmbedFiles, d.XTestEmbedFiles) {
				embedded[path.Join(dir, e)] = true
			}
		}
		program, err := newProgram(deps, p.Dir)
		if err != nil {
			return nil, nil, err
		}
		program.links = slices.ContainsFunc(files, func(f file) bool { return f.mode == "120000" })
		for _, target := range targets {
			opens := program.opens(target)
			code := some(files, func(f string) bool {
				if in, mine := strings.CutPrefix(f, path.Join(own, "testdata")+"/"); mine {
					other, seeds := strings.CutPrefix(in, "fuzz/")
					return !seeds || strings.HasPrefix(other, target+"/")
				}
				dir := path.Dir(f)
				return embedded[f] || dirs[dir] && (dir == own || !strings.HasSuffix(f, "_test.go")) && (opens || !strings.EqualFold(path.Ext(f), ".md"))
			})
			// -parallel 4: the default takes every core
			args := []string{"go", "test", "-run", "^$", "-fuzz", "^" + target + "$", "-fuzztime", g.Campaign.String(), "-parallel", "4", p.ImportPath}
			jobs = append(jobs, job{key: key(append([]string{"campaign", code, chain}, args...)...), what: strings.TrimPrefix(p.ImportPath, r.Conf.Module+"/") + " " + target, args: args})
		}
	}
	for _, f := range files {
		if built[f.path] || !strings.HasSuffix(f.path, "_test.go") || !reached(files, path.Dir(f.path)) {
			continue
		}
		t, err := fuzzers(filepath.Join(r.Root, filepath.FromSlash(f.path)))
		if err != nil {
			return nil, nil, err
		}
		for _, target := range t {
			not = append(not, f.path+" "+target)
		}
	}
	return jobs, not, nil
}

// reached is whether ./... looks into a directory: not where another module begins, nor where Go never looks.
func reached(files []file, dir string) bool {
	for ; dir != "."; dir = path.Dir(dir) {
		if name := path.Base(dir); name == "testdata" || name == "vendor" || name[0] == '.' || name[0] == '_' ||
			slices.ContainsFunc(files, func(f file) bool { return f.path == dir+"/go.mod" }) {
			return false
		}
	}
	return true
}

// below is a directory of go's as git names it.
func (r Repo) below(dir string) (string, error) {
	rel, err := filepath.Rel(r.Root, dir)
	if err == nil && !filepath.IsLocal(rel) {
		err = fmt.Errorf("%s is not below %s", dir, r.Root)
	}
	return filepath.ToSlash(rel), err
}

// fuzzers are the fuzz targets of a test file.
func fuzzers(name string) (all []string, err error) {
	tree, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	for _, d := range tree.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && strings.HasPrefix(f.Name.Name, "Fuzz") && len(f.Type.Params.List) == 1 {
			all = append(all, f.Name.Name)
		}
	}
	return all, nil
}

// Checked is what a check found.
type Checked struct {
	Version string      `json:"version"`
	Tree    string      `json:"tree"`
	Gates   []GateState `json:"gates"`
}

// checked is the name under which a whole check is remembered: the version, the tree and the toolchain.
func (r Repo) checked(v changes.Version) (tree, name string, err error) {
	tree, err = git.Run(r.Root, "rev-parse", "HEAD^{tree}")
	env, err2 := r.env()
	chain, err3 := r.toolchain(env)
	return tree, key("check", v.String(), tree, chain), errors.Join(err, err2, err3)
}

// Check runs what is not remembered, the cheap first, and remembers the whole for exactly this version and tree. It looks at the last commit
// in a clone of its own, and only asks whether the checkout has more.
func (r Repo) Check(v changes.Version) (c Checked, ps Problems) {
	c.Version = "v" + v.String()
	r.clean(&ps)
	home := r
	r, done, err := home.fresh()
	defer done()
	if ps.failed(err, "commit it: only what is committed is checked") {
		return c, ps
	}
	env, err := r.env()
	if ps.failed(err, "go env") {
		return c, ps
	}
	section, prev := r.section(&ps, v)
	r.module(&ps, env, v)
	if len(r.Conf.Gates) == 0 {
		ps.tell(`"gates" in `+config.Name+": docs/roads-json.md of github.com/develroads/roads", "no gate is named, and what was not looked at does not pass")
	}
	if r.Conf.Program == nil {
		ps.tell(`"program" in `+config.Name+": docs/roads-json.md of github.com/develroads/roads", "no program is named that a stranger can build, and so nothing would prove that one can")
	}
	tree, name, err := r.checked(v)
	if ps.failed(err, "git status") {
		return c, ps
	}
	c.Tree = tree
	files, err := r.files()
	if ps.failed(err, "git status") {
		return c, ps
	}
	code, err := r.code(env, files)
	if ps.failed(err, "go list ./...") {
		return c, ps
	}
	c.Gates = r.gates(&ps, env, files, code)
	for _, g := range c.Gates {
		if g.Why != "" {
			ps.tell("measure again. The raw file names the code on a line of its own: code: "+code, "gate %s: %s", g.Name, g.Why)
		}
	}
	if len(ps) > 0 {
		return c, ps
	}

	if prev != nil {
		url := home.origin(&ps)
		if len(ps) > 0 {
			return c, ps
		}
		r.api(&ps, url, v, prev, section)
		r.tools(&ps, url, v, prev)
	} else {
		r.tools(&ps, "", v, prev)
	}
	r.program(&ps, env)
	if len(ps) > 0 {
		return c, ps
	}
	if !r.run(context.Background(), &ps, env, c.Gates, tree, home.Root) {
		return c, ps
	}
	if len(ps) == 0 {
		ps.failed(errors.Join(r.remember(name, "check "+c.Version+" "+tree)), "check again")
	}
	return c, ps
}

// run runs what is left of the gates, in the clone r, and remembers what passed. It is false where the clone is no longer that tree, which ends
// it. What failed, was stopped, or said that the disk is full has not passed, whatever its exit code is.
func (r Repo) run(ctx context.Context, ps *Problems, env []string, gates []GateState, tree, home string) bool {
	for i := range gates {
		g := &gates[i]
		for _, j := range g.jobs {
			r.line("== %s: %s", g.Name, j.what)
			say := &hushed{to: r.Say}
			cmd := gate(ctx, j.args)
			cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = r.Root, append(env[:len(env):len(env)], "PWD="+r.Root), say, say
			err := errors.Join(r.sweep(), cmd.Run())
			say.end()
			if ctx.Err() != nil {
				err = errors.Join(context.Cause(ctx), err)
			} else if err == nil && say.full {
				err = errors.New("it ended well, and said that the disk is full: that is no answer")
			}
			if changed := r.same(tree); changed != nil {
				err = errors.Join(err, r.keep(home))
				ps.tell("see what it wrote. An input that failed a fuzz target is a test now, brought here: commit it with what mends it",
					"gate %s: %s: %s", g.Name, j.what, errors.Join(err, changed))
				return false
			}
			if err == nil {
				err = r.remember(j.key, g.Name+": "+j.what)
			}
			if err != nil {
				fix := "mend it and check again; what has passed is remembered, as long as its code is the same"
				if say.lost {
					fix = "it asked for origin, and the clone that a gate runs in has none, on purpose: nothing a gate does is to leave it. Let it ask for " + git.Trunk + "; what needs origin itself is for a workflow on GitHub. Then check again"
				}
				ps.tell(fix, "gate %s: %s: %s", g.Name, j.what, err)
				continue
			}
			g.Left = slices.DeleteFunc(g.Left, func(s string) bool { return s == j.what })
		}
		g.Done = g.Done || len(g.Left) == 0
	}
	return true
}

// keep brings the inputs that failed a fuzz target to the checkout: this clone goes away.
func (r Repo) keep(to string) error {
	out, err := command(r.Root, plain(), "", "git", "ls-files", "-z", "-o", "--", ":(glob)**/testdata/fuzz/**")
	for name := range strings.SplitSeq(out, "\x00") {
		if name == "" {
			continue
		}
		b, err2 := os.ReadFile(filepath.Join(r.Root, name))
		at := filepath.Join(to, name)
		if err = errors.Join(err, err2); err == nil {
			err = errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, b, 0o644))
		}
	}
	return err
}

// same is whether the clone is still that tree, and nothing beside it.
func (r Repo) same(tree string) error {
	now, err := git.Run(r.Root, "rev-parse", "HEAD^{tree}")
	left, err2 := r.changed(plain())
	if err := errors.Join(err, err2); err != nil {
		return err
	}
	if now != tree || left != "" {
		return fmt.Errorf("%w: %s", errChanged, or(left, "another commit"))
	}
	return nil
}

// program runs the stranger's program from this commit, before anybody else can.
func (r Repo) program(ps *Problems, env []string) {
	p := r.Conf.Program
	out, err := command(r.Root, env, "", "go", append([]string{"run", "./" + p.Package}, p.Args...)...)
	if !ps.failed(err, "go run ./"+p.Package) && !prints(out, p.Prints) {
		ps.tell(`mend the program, or "prints" in `+config.Name, "%s does not print %q, but:\n%s", p.Package, p.Prints, head(out))
	}
}

func prints(out, line string) bool {
	for l := range strings.Lines(out) {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

// head is as much of an output as helps.
func head(s string) string {
	const most = 2000
	if s = strings.TrimSpace(s); len(s) > most {
		s = string(bytes.ToValidUTF8([]byte(s[:most]), nil)) + "\n…"
	}
	return s
}
