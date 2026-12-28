package release

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/git"
)

// The tools a release calls. The repository pins them, in tools/go.mod.
const (
	apidiff     = "golang.org/x/exp/cmd/apidiff"
	gorelease   = "golang.org/x/exp/cmd/gorelease"
	govulncheck = "golang.org/x/vuln/cmd/govulncheck"
)

// beginTools is what comes before a tool is asked for where there is no tools/go.mod: without the file Go puts the tool into the module's own.
func (r Repo) beginTools() string {
	if _, err := os.Stat(filepath.Join(r.Root, "tools", "go.mod")); err == nil {
		return ""
	}
	return "mkdir -p tools && go -C tools mod init " + r.Conf.Module + "/tools, and only then "
}

// tool is where Go has built one of them.
func (r Repo) tool(ps *Problems, env []string, name string) (file string, ok bool) {
	if _, err := os.Stat(filepath.Join(r.Root, "tools", "go.mod")); err != nil { // Go would look above it, and put tools into the module's own
		ps.tell(r.beginTools()+"go -C tools get -tool "+apidiff+" "+gorelease+" "+govulncheck, "%s cannot be had: there is no tools/go.mod", path.Base(name))
		return "", false
	}
	out, err := command(r.Root, env, "", "go", "-C", "tools", "tool", "-n", name)
	if err != nil {
		ps.tell("go -C tools get -tool "+name+"@latest, and go -C tools mod tidy", "%s cannot be had from tools/go.mod: %s", path.Base(name), err)
	}
	return strings.TrimSpace(out), err == nil
}

// download is what go mod download -json says.
type download struct {
	Version, Dir, Sum, Error string
	Origin                   struct{ Hash string }
}

// ours is an environment in which Go takes this module from this very clone, by the way it would take it from GitHub, and asks no proxy and
// no checksum log for it. cache is a module cache of its own: what lay in the machine's could be of a tag that was made anew.
func (r Repo) ours(cache string) (env []string, err error) {
	repo, err := home(r.Conf.Module)
	common, err2 := r.clone()
	env, err3 := r.env()
	private, err4 := command(r.Root, nil, "", "go", "env", "GONOPROXY", "GONOSUMDB")
	if err := errors.Join(err, err2, err3, err4); err != nil {
		return nil, err
	}
	noProxy, noSum, _ := strings.Cut(strings.TrimSuffix(private, "\n"), "\n")
	return append(env,
		"GOMODCACHE="+cache, "GOFLAGS=-modcacherw",
		"GONOPROXY="+r.Conf.Module+","+noProxy, "GONOSUMDB="+r.Conf.Module+","+noSum,
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url."+filepath.ToSlash(common)+".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/"+repo), nil
}

// fetch asks Go for a version of the module, in env.
func (r Repo) fetch(dir string, env []string, version string) (d download, err error) {
	out, err := command(dir, env, "", "go", "mod", "download", "-json", r.Conf.Module+"@"+version)
	if err2 := json.Unmarshal([]byte(out), &d); err == nil {
		err = err2
	} else if d.Error != "" {
		err = errors.New(d.Error)
	}
	return d, err
}

// base fetches, from url, the tag of the last release and gives the environment that has it.
func (r Repo) base(dir, url string, prev *changes.Version) (env []string, err error) {
	env, err = r.ours(filepath.Join(dir, "mod"))
	common, err2 := r.clone()
	err = errors.Join(err, err2)
	if prev != nil && err == nil { // without force: a tag here that is not origin's is a refusal of git's
		tag := "refs/tags/v" + prev.String()
		_, err = git.Run(common, "fetch", "--no-tags", url, tag+":"+tag)
	}
	return env, err
}

// module holds go.mod to what the users of v have to live with.
func (r Repo) module(ps *Problems, env []string, v changes.Version) {
	out, err := command(r.Root, env, "", "go", "mod", "edit", "-json")
	var m struct {
		Module  struct{ Path string }
		Go      string
		Tool    []struct{ Path string }
		Replace []struct{ Old struct{ Path string } }
		Retract []struct{ Low, High string }
	}
	if err == nil {
		err = json.Unmarshal([]byte(out), &m)
	}
	if ps.failed(err, "mend go.mod") {
		return
	}
	if m.Module.Path != r.Conf.Module {
		ps.tell("mend the wrong one", "go.mod is of %s, and roads.json of %s", m.Module.Path, r.Conf.Module)
	}
	if strings.Count(m.Go, ".") > 1 {
		ps.tell("go mod edit -go="+m.Go[:strings.LastIndexByte(m.Go, '.')], "go.mod asks for go %s, and would force that patch on everybody who uses the module", m.Go)
	}
	for _, x := range m.Tool {
		if x.Path != m.Module.Path && !strings.HasPrefix(x.Path, m.Module.Path+"/") { // one of its own needs nothing more
			ps.tell("go mod edit -droptool="+x.Path+" && go mod tidy. It belongs in tools/go.mod: "+r.beginTools()+"go -C tools get -tool "+x.Path,
				"go.mod names the tool %s, and what that needs would be asked of everybody who uses the module", x.Path)
		}
	}
	for _, x := range m.Replace {
		ps.tell("require a version that is there", "go.mod replaces %s, which holds here and for nobody else", x.Old.Path)
	}
	for _, x := range m.Retract {
		if above(v, x.Low) >= 0 && above(v, x.High) <= 0 {
			ps.tell("retract what is out already, and release what mends it", "go.mod of v%s retracts v%s itself: [%s, %s]", v, v, x.Low, x.High)
		}
	}
}

// above is where v is to a version of go.mod's: 1, 0 or -1. One before a release, v1.2.3-rc.1, is below it.
func above(v changes.Version, bound string) int {
	bound, _, _ = strings.Cut(bound, "+")
	bound, pre, _ := strings.Cut(bound, "-")
	b, err := changes.ParseVersion(bound)
	c := slices.Compare(v[:], b[:])
	if err == nil && c == 0 && pre != "" {
		return 1
	}
	return c
}

// api holds what apidiff finds between the last release and this checkout to the changelog's section for v: every name that came, went or
// changed is told of, and the version allows it.
func (r Repo) api(ps *Problems, url string, v changes.Version, prev *changes.Version, section string) {
	if prev == nil {
		return // nobody has anything yet
	}
	dir, err := os.MkdirTemp("", "roads")
	if ps.failed(err, "") {
		return
	}
	defer os.RemoveAll(dir)
	here, err := r.env()
	if ps.failed(err, "go env") {
		return
	}
	tool, ok := r.tool(ps, here, apidiff)
	if !ok {
		return
	}
	r.line("== apidiff: v%s from origin, and what it needs as this machine's Go is set up", prev)
	export := filepath.Join(dir, "export")
	out, err := func() (string, error) {
		env, err := r.base(dir, url, prev)
		if err != nil {
			return "", err
		}
		old, err := r.fetch(dir, env, "v"+prev.String())
		if err != nil {
			return "", err
		}
		if _, err := command(old.Dir, env, "", tool, "-m", "-w", export, r.Conf.Module); err != nil {
			return "", err
		}
		return command(r.Root, here, "", tool, "-m", export, r.Conf.Module)
	}()
	if ps.failed(err, "the API could not be compared with v"+prev.String()) {
		return
	}
	judge(ps, out, v, *prev, section)
}

var (
	lastWordRE = regexp.MustCompile(`[\pL\pN_-]+$`)
	entryRE    = regexp.MustCompile(`(?m)^(- |#)`)
)

// judge reads apidiff's words.
func judge(ps *Problems, diff string, v, prev changes.Version, section string) {
	breaking := ""
	at := entryRE.FindAllStringIndex(section, -1)
	for i, a := range at {
		end := len(section)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		if s := section[a[0]:end]; strings.HasPrefix(s, "- **Breaking:** ") {
			breaking += s
		}
	}
	breaks, told := false, section
	for l := range strings.Lines(diff) {
		l = strings.TrimSpace(l)
		if strings.HasSuffix(l, "hanges:") {
			if breaks = strings.HasPrefix(l, "Incompatible"); breaks {
				told = breaking
			} else {
				told = section
			}
			continue
		}
		change, ok := strings.CutPrefix(l, "- ")
		if !ok {
			continue
		}
		subject, _, _ := strings.Cut(change, ": ")
		name := lastWordRE.FindString(subject)
		named, err := regexp.MatchString(`(^|[^\pL\pN_-])`+regexp.QuoteMeta(name)+`($|[^\pL\pN_-])`, told)
		switch {
		case err != nil || name == "":
			ps.tell("compare them by hand, and tell roads", "apidiff says what roads does not understand: %s", l)
		case breaks && !named:
			ps.tell("roads change --breaking changed '…', with the name in it, or keep what v"+prev.String()+" had",
				"this breaks who uses v%s, and no Breaking entry names %s: %s", prev, name, change)
		case !breaks && !named:
			ps.tell("roads change added '…', with the name in it, or do not export it", "this is new since v%s, and the changelog does not name %s: %s", prev, name, change)
		}
		switch {
		case breaks && (prev[0] > 0 || v[2] != 0):
			ps.tell("before v1.0.0 a new minor version may break something; after it only a new module path", "v%s may not break anything: %s", v, change)
		case v[2] != 0:
			ps.tell("a minor version: roads change added '…' makes it one", "v%s is a patch, and may not add anything: %s", v, change)
		}
	}
}

// tools asks gorelease and govulncheck, whose words are printed as they are.
func (r Repo) tools(ps *Problems, url string, v changes.Version, prev *changes.Version) {
	dir, err := os.MkdirTemp("", "roads")
	if ps.failed(err, "") {
		return
	}
	defer os.RemoveAll(dir)
	env, err := r.base(dir, url, prev)
	if ps.failed(err, "git fetch origin") {
		return
	}
	here, err := r.env()
	if ps.failed(err, "go env") {
		return
	}
	base := "none"
	if prev != nil {
		base = "v" + prev.String()
	}
	for _, t := range []struct {
		name string
		env  []string
		args []string
	}{
		{gorelease, env, []string{"-base=" + base, "-version=v" + v.String()}},
		{govulncheck, here, []string{"./..."}},
	} {
		file, ok := r.tool(ps, here, t.name)
		if !ok {
			continue
		}
		name := path.Base(t.name)
		if name == "govulncheck" {
			r.line("== govulncheck, which asks %s", or(os.Getenv("GOVULNDB"), "https://vuln.go.dev"))
		} else {
			r.line("== %s, which asks the proxies that this machine's Go does", name)
		}
		out, err := command(r.Root, t.env, "", file, t.args...)
		fmt.Fprint(r.Say, hush(out))
		if err != nil {
			ps.tell("mend what "+name+" names", "%s", head(err.Error()))
		}
	}
}
