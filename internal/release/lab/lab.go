// Package lab makes what a release needs, for tests alone: a library with an origin beside it, keys that nobody has, a GitHub that is a few
// files, and a module proxy with a checksum log on this machine. Nothing it does leaves the machine or outlives the test.
package lab

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/develroads/roads/internal/alone"
)

const (
	Module = "github.com/example/lib"
	Mail   = "lib@example.com" // who signs, and whose address may be public
)

// Main is for TestMain: called by the name gh, the test's own program is GitHub.
func Main(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "gh" {
		os.Exit(github(os.Getenv("LAB_GITHUB"), os.Args[1:]))
	}
	alone.Shut()
	done := temporary()
	code := apart(m)
	if made != "" {
		os.RemoveAll(made)
	}
	os.Exit(max(code, done()))
}

// temporary gives these tests, and all that they start, a temporary directory of their own. done takes it away, and is 1 where roads has left
// something in it: what is made of a private repository does not outlive its run.
func temporary() (done func() int) {
	const mine = "LAB_TEMPORARY"
	if os.Getenv(mine) != "" {
		return func() int { return 0 }
	}
	dir, err := os.MkdirTemp("", "lab")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	for _, k := range []string{mine, "TMPDIR", "TMP", "TEMP"} {
		os.Setenv(k, dir)
	}
	return func() int {
		left, _ := filepath.Glob(filepath.Join(dir, "roads*"))
		os.RemoveAll(dir)
		if len(left) > 0 {
			fmt.Printf("left in the temporary directory: %q\n", left)
			return 1
		}
		return 0
	}
}

// apart runs each test in a process of its own, as many at a time as GOMAXPROCS says, 4 at most: a test here has this process's directory and
// environment for itself, so t.Parallel cannot be had. Where one core or one test is asked for, or a part of a test, all is as ever.
func apart(m *testing.M) int {
	flag.Parse()
	set := func(name string) string { return flag.Lookup("test." + name).Value.String() }
	workers := min(4, runtime.GOMAXPROCS(0))
	if workers < 2 || os.Getenv("LAB_PART") != "" || strings.Contains(set("run"), "/") || set("fuzz")+set("bench")+set("list")+set("coverprofile")+set("skip") != "" {
		return m.Run()
	}
	me, err := os.Executable()
	if err != nil {
		return m.Run()
	}
	os.Setenv("LAB_PART", "1")
	list, err := exec.Command(me, "-test.list", or(set("run"), ".")).Output()
	names := strings.Fields(string(list))
	if err != nil || len(names) < 2 {
		os.Unsetenv("LAB_PART")
		return m.Run()
	}
	if made, err = os.MkdirTemp("", "lab"); err == nil {
		os.Setenv("LAB_MADE", made)
	}
	args := slices.DeleteFunc(slices.Clone(os.Args[1:]), func(a string) bool { return strings.HasPrefix(a, "-test.testlogfile") })
	code := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan string)
	for range workers {
		wg.Go(func() {
			for name := range jobs {
				cmd := exec.Command(me, append(slices.Clone(args), "-test.run", "^"+name+"$")...)
				cmd.Env = append(cmd.Environ(), "GOMAXPROCS=1")
				out, err := cmd.CombinedOutput()
				mu.Lock()
				if err != nil {
					code = 1
					fmt.Printf("%s: %v\n", name, err)
				}
				if err != nil || set("v") != "false" {
					os.Stdout.Write(out)
				}
				mu.Unlock()
			}
		})
	}
	for _, name := range names {
		jobs <- name
	}
	close(jobs)
	wg.Wait()
	fmt.Printf("%d tests, each by itself, %d at a time\n", len(names), workers)
	return code
}

func exists(name string) bool { _, err := os.Stat(name); return err == nil }

func or(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

// made is the directory of the lab that all others are copies of, once there is one: LAB_MADE names it to the processes of apart.
var made string

// github answers from dir: runs (the checks of a commit), workflows, jobs (of any run), visibility, page (as JSON, once it is made), broken (what a create says instead), blind (a view).
func github(dir string, args []string) int {
	in, _ := io.ReadAll(os.Stdin)
	log, err := os.OpenFile(filepath.Join(dir, "asked"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Fprintf(log, "%s\n", strings.Join(args, " "))
	log.Close()
	commit, run := "", ""
	// none is what is said of a thing that no file is there for. A file NAME.fails is what gh says on stderr instead of an answer, but for an empty one.
	next := func(name string) { // NAME.next is what it says from the next question on
		for at := filepath.Join(dir, name); exists(at + ".next"); at += ".next" {
			os.Rename(at+".next", at)
		}
	}
	say := func(name, none string) int {
		b, err := os.ReadFile(filepath.Join(dir, name+".fails"))
		if next(name + ".fails"); err == nil && len(b) > 0 {
			os.Stderr.Write(b)
			return 1
		}
		b, err = os.ReadFile(filepath.Join(dir, name))
		switch {
		case err != nil && none == "":
			fmt.Fprintln(os.Stderr, "release not found")
			return 1
		case err != nil:
			b = []byte(none + "\n")
		}
		next(name)
		os.Stdout.WriteString(strings.NewReplacer("THE COMMIT", commit, "THE RUN", run).Replace(string(b)))
		return 0
	}
	switch args[0] + " " + args[1] {
	case "repo view":
		return say("visibility", "")
	case "release view":
		return say("page", "")
	case "api rate_limit":
		return say("rate", `{"limit":5000,"remaining":4995,"used":5}`)
	case "release create":
		if b, err := os.ReadFile(filepath.Join(dir, "broken")); err == nil {
			os.Stderr.Write(b)
			return 1
		}
		body, _ := json.Marshal(string(in))
		os.WriteFile(filepath.Join(dir, "page"), fmt.Appendf(nil, `{"url":"https://github.com/example/lib/releases/tag/%s","tagName":"%s","isDraft":false,"isPrerelease":false,"body":%s}`, args[2], args[2], body), 0o644)
		os.WriteFile(filepath.Join(dir, "notes"), in, 0o644)
		return say("page", "")
	}
	what := args[len(args)-1]
	if _, of, is := strings.Cut(what, "/actions/runs?per_page=100&head_sha="); is {
		commit = of
		return say("workflows", "")
	}
	if _, of, is := strings.Cut(what, "/actions/runs/"); is {
		run, _, _ = strings.Cut(of, "/")
		return say("jobs", strings.TrimSuffix(Jobs("completed", "success"), "\n"))
	}
	_, what, _ = strings.Cut(what, "/commits/")
	commit, what, _ = strings.Cut(what, "/")
	switch what {
	case "check-runs?per_page=100":
		return say("runs", "")
	case "status?per_page=100":
		return say("statuses", `{"state":"pending","statuses":[],"sha":"THE COMMIT","total_count":0}`)
	case "pulls?per_page=100":
		return say("pulls", "[]")
	}
	fmt.Fprintln(os.Stderr, "this lab does not know the question")
	return 1
}

var (
	fetch   sync.Once
	missing string
)

// pinned is this repository's directory of tools.
func pinned() string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", "..", "tools")
}

// Lab is the library's checkout, and what stands around it.
type Lab struct {
	*testing.T
	Dir, Origin, GitHub string
	top                 string
}

// New makes one, stands in it, and frees the test of this machine's settings and of what a hook around it has set. The library has a
// changeset for its first release, and is pushed.
func New(t *testing.T) *Lab {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("NOT TESTED on Windows: a release is made on a maintainer's machine, and this one has no signer")
	}
	alone.Free(t)
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Setenv("LAB_ORIGIN", filepath.Join(top, "origin.git"))
	l := &Lab{T: t, top: top, Dir: filepath.Join(top, "lib"), Origin: filepath.Join(top, "origin.git"), GitHub: filepath.Join(top, "github")}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": filepath.Join(top, "gitconfig"), "GIT_CONFIG_NOSYSTEM": "1", "LAB_GITHUB": l.GitHub,
		"PATH": filepath.Join(top, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		// nothing is asked of anybody: a request that is made after all fails
		"GOENV": "off", "GOPROXY": "off", "GOSUMDB": "off", "GOPRIVATE": "", "GONOPROXY": "", "GONOSUMDB": "", "GOFLAGS": "",
	} {
		t.Setenv(k, v)
	}
	// what Go keeps of a checksum log, under GOPATH, is not to be the machine's; its modules are, or nothing could be built
	cache, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOMODCACHE", strings.TrimSpace(string(cache)))
	fetch.Do(func() {
		if os.Getenv("LAB_PART") != "" && exists(filepath.Join(os.Getenv("LAB_MADE"), "lab")) {
			return // another test of this run has seen to it
		}
		// what the lab's tools need has to be there: nothing is asked for here
		cmd := exec.Command("go", "mod", "download")
		cmd.Dir = pinned()
		if out, err := cmd.CombinedOutput(); err != nil {
			missing = fmt.Sprintf("%v\n%s", err, out)
		}
	})
	if missing != "" {
		t.Fatal("the tools of tools/go.mod are not on this machine. First: scripts/fetch\n" + missing)
	}
	t.Setenv("GOPATH", filepath.Join(top, "go"))
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"bin", "github", "lib", "at/example"} {
		os.MkdirAll(filepath.Join(top, d), 0o755)
	}
	t.Chdir(l.Dir)
	// what git asks of github.com by ssh is answered here, by the origin of this lab, whatever a test sets PATH to
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh")
	t.Setenv("GIT_SSH_COMMAND", "'"+filepath.Join(top, "bin", "ssh")+"'")
	if l.copied() {
		return l
	}
	if err := os.Symlink(me, filepath.Join(top, "bin", "gh")); err != nil {
		t.Fatal(err)
	}
	l.Put(filepath.Join(top, "bin", "ssh"), "#!/bin/sh\nfor c; do :; done\ncd \"$(dirname \"$0\")/../at\" && eval \"$c\"\n")
	if err := errors.Join(os.Chmod(filepath.Join(top, "bin", "ssh"), 0o755), os.Symlink("../../origin.git", filepath.Join(top, "at", "example", "lib.git"))); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"key", "other"} {
		l.run(top, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", k, "-f", filepath.Join(top, k))
	}
	l.settings()
	l.Git("init", "-q", "--bare", l.Origin)
	l.Git("init", "-q")
	l.Git("remote", "add", "origin", "git@github.com:example/lib.git")

	l.Put("go.mod", "module "+Module+"\n\ngo 1.27\n")
	l.Put("lib.go", "// Package lib says hello.\npackage lib\n\n// Hello says it.\nfunc Hello() string { return \"hello\" }\n")
	l.Put("examples/hello/main.go", "package main\n\nimport \""+Module+"\"\n\nfunc main() { println(lib.Hello()); print(\"\"); say(lib.Hello()) }\n")
	l.Put("examples/hello/say.go", "package main\n\nimport \"os\"\n\nfunc say(s string) { os.Stdout.WriteString(\"it says\\n\" + s + \"\\n\") }\n")
	l.Put("LICENSE", "MIT\n")
	l.Put("CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n")
	l.Put(".changes/release.md", "The first words.\n")
	pub, err := os.ReadFile(filepath.Join(top, "key.pub"))
	if err != nil {
		t.Fatal(err)
	}
	l.Put("docs/release-signers", "# who may sign\n"+Mail+" namespaces=\"git\" "+string(pub))
	l.Settings(`{"name": "vet", "command": ["go", "vet", "./..."]}`, "")
	l.tools(false)
	l.GitHubSays("runs", Runs("completed", "success"))
	l.GitHubSays("workflows", Workflows("completed", "success"))
	l.GitHubSays("visibility", "PUBLIC\n")
	l.Commit("feat: a library that says hello")
	l.Git("push", "-q", "origin", "trunk")
	l.keep()
	return l
}

// copied makes this lab a copy of the first one. A machine's place is in its gitconfig alone, which is written anew.
func (l *Lab) copied() bool {
	l.Helper()
	from := filepath.Join(or(os.Getenv("LAB_MADE"), made), "lab")
	if !exists(from) {
		return false
	}
	l.run(l.top, "cp", "-Rp", from+"/.", l.top)
	l.settings()
	return true
}

// settings writes what git finds set. It keeps no house behind our back: a lock of that came and went while a lab was copied.
func (l *Lab) settings() {
	l.Put(filepath.Join(l.top, "gitconfig"), "[maintenance]\n\tauto = false\n[user]\n\tname = lib\n\temail = "+Mail+"\n\tsigningKey = "+filepath.Join(l.top, "key.pub")+
		"\n[init]\n\tdefaultBranch = trunk\n[gpg]\n\tformat = ssh\n")
}

// keep makes this one the first. Two that come at once both try, and one name is made once.
func (l *Lab) keep() {
	l.Helper()
	dir := os.Getenv("LAB_MADE")
	if dir == "" {
		if made == "" {
			var err error
			if made, err = os.MkdirTemp("", "lab"); err != nil {
				l.Fatal(err)
			}
		}
		dir = made
	}
	part, err := os.MkdirTemp(dir, "part")
	if err != nil {
		l.Fatal(err)
	}
	l.run(l.top, "cp", "-Rp", l.top+"/.", part)
	os.Rename(part, filepath.Join(dir, "lab")) // where another was first, it stays with the rest
}

// Runs is GitHub's answer on a commit's checks, one each status and conclusion.
func Runs(states ...string) string {
	var all []string
	for i := 0; i+1 < len(states); i += 2 {
		all = append(all, fmt.Sprintf(`{"id":%d,"name":"check %d","head_sha":"THE COMMIT","status":%q,"conclusion":%q}`, 2000+i/2, i/2, states[i], states[i+1]))
	}
	return fmt.Sprintf(`{"total_count":%d,"check_runs":[%s]}`, len(all), strings.Join(all, ",")) + "\n"
}

// Workflows is GitHub's answer on the workflows of the commit it is asked for, one each status and conclusion: the first is check.yml's.
func Workflows(states ...string) string {
	var all []string
	for i := 0; i+1 < len(states); i += 2 {
		file := "check"
		if i > 0 {
			file = "other"
		}
		all = append(all, fmt.Sprintf(`{"id":%d,"name":"workflow %d","path":".github/workflows/%s.yml","event":"push","head_sha":"THE COMMIT","status":%q,"conclusion":%q}`, 1000+i/2, i/2, file, states[i], states[i+1]))
	}
	return fmt.Sprintf(`{"total_count":%d,"workflow_runs":[%s]}`, len(all), strings.Join(all, ",")) + "\n"
}

// Jobs is GitHub's answer on the jobs of the run it is asked for, one each status and conclusion.
func Jobs(states ...string) string {
	var all []string
	for i := 0; i+1 < len(states); i += 2 {
		all = append(all, fmt.Sprintf(`{"id":%d,"run_id":THE RUN,"name":"job %d","head_sha":"THE COMMIT","status":%q,"conclusion":%q}`, 3000+i/2, i/2, states[i], states[i+1]))
	}
	return fmt.Sprintf(`{"total_count":%d,"jobs":[%s]}`, len(all), strings.Join(all, ",")) + "\n"
}

// Settings writes roads.json with those gates, and more after them.
func (l *Lab) Settings(gates, more string) {
	l.Helper()
	l.Put("roads.json", `{"module": "`+Module+`", "scopes": ["repo", "ui"], "gates": [`+gates+`],
"program": {"package": "examples/hello", "prints": "hello"}`+more+"}\n")
}

// tools pins what a check calls, as this repository does. A govulncheck of the lab's own knows one fault, a file named vulnerable. Where
// real is not asked for, gorelease only looks at how it is called, and apidiff fails: a second of each check, which only who compares two releases needs.
func (l *Lab) tools(real bool) {
	l.Helper()
	mod, err := os.ReadFile(filepath.Join(pinned(), "go.mod"))
	sum, err2 := os.ReadFile(filepath.Join(pinned(), "go.sum"))
	if err := errors.Join(err, err2); err != nil {
		l.Fatal(err)
	}
	replace := "\nreplace golang.org/x/vuln => ./vuln\n"
	if !real {
		replace += "\nreplace golang.org/x/exp => ./exp\n"
		l.Put("tools/exp/go.mod", "module golang.org/x/exp\n\ngo 1.27\n")
		l.Put("tools/exp/cmd/gorelease/main.go", "package main\n\nimport (\n\t\"os\"\n\t\"regexp\"\n)\n\nfunc main() {\n\tif len(os.Args) != 3 || !regexp.MustCompile(`^-version=v\\d+\\.\\d+\\.\\d+$`).MatchString(os.Args[2]) {\n\t\tprintln(\"asked in another way than gorelease is\")\n\t\tos.Exit(2)\n\t}\n}\n")
		l.Put("tools/exp/cmd/apidiff/main.go", "package main\n\nimport \"os\"\n\nfunc main() {\n\tprintln(\"this lab has no apidiff: l.RealTools()\")\n\tos.Exit(1)\n}\n")
	}
	l.Put("tools/go.mod", strings.Replace(string(mod), "github.com/develroads/roads/tools", Module+"/tools", 1)+replace)
	l.Put("tools/go.sum", string(sum))
	l.Put("tools/vuln/go.mod", "module golang.org/x/vuln\n\ngo 1.27\n")
	l.Put("tools/vuln/cmd/govulncheck/main.go", "package main\n\nimport \"os\"\n\nfunc main() {\n\tif len(os.Args) != 2 || os.Args[1] != \"./...\" {\n\t\tprintln(\"not all of it\")\n\t\tos.Exit(3)\n\t}\n\tif _, err := os.Stat(\"vulnerable\"); err == nil {\n"+
		"\t\tprintln(\"GO-2026-0001 is called\")\n\t\tos.Exit(3)\n\t}\n}\n")
}

// RealTools gives the library the real gorelease and apidiff, and pushes that.
func (l *Lab) RealTools() {
	l.Helper()
	l.tools(true)
	l.Commit("chore: the real tools")
	l.Git("push", "-q", "origin", "trunk")
}

// inside stops the test where it stands anywhere but in its lab: what it does next would be done to a repository that is somebody's.
func (l *Lab) inside() {
	l.Helper()
	if at, err := os.Getwd(); err != nil || at != l.top && !strings.HasPrefix(at, l.top+string(filepath.Separator)) {
		l.Fatalf("the test stands in %s, outside its lab: %v", at, err)
	}
}

func (l *Lab) run(dir, name string, args ...string) string {
	l.Helper()
	l.inside()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		l.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Git runs git where the test stands.
func (l *Lab) Git(args ...string) string { l.Helper(); return l.run("", "git", args...) }

// Put writes a file.
func (l *Lab) Put(name, s string) {
	l.Helper()
	l.inside()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		l.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
		l.Fatal(err)
	}
}

// GitHubSays sets one of its answers.
func (l *Lab) GitHubSays(name, s string) { l.Helper(); l.Put(filepath.Join(l.GitHub, name), s) }

// Asked is what GitHub was asked, or was given: "asked", "notes".
func (l *Lab) Asked(name string) string {
	b, _ := os.ReadFile(filepath.Join(l.GitHub, name))
	return string(b)
}

// Key makes git sign with "key", which may, or "other", which may not.
func (l *Lab) Key(name string) {
	l.Helper()
	l.Git("config", "--global", "user.signingKey", filepath.Join(l.top, name+".pub"))
}

// Commit commits all there is.
func (l *Lab) Commit(subject string) {
	l.Helper()
	l.Git("add", "-A")
	l.Git("commit", "-q", "-m", subject)
}

// Land brings a branch in as roads does: one commit on trunk, pushed.
func (l *Lab) Land(branch, subject string) {
	l.Helper()
	l.Git("merge", "-q", "--squash", branch)
	l.Git("commit", "-q", "-m", subject)
	l.Git("push", "-q", "origin", "trunk")
}

// World is a proxy and a checksum log that have one version of the library, as Go makes it of the origin.
type World struct {
	Proxy, Log, Hub string

	mu    sync.Mutex // one request at a time, and the test beside them
	lie   func(name string, b []byte) []byte
	asked []string
}

// Lie changes what the proxy, or the log (by the name "log"), says; nil: nothing.
func (w *World) Lie(lie func(name string, b []byte) []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lie = lie
}

// Asked is what both were asked since the last call.
func (w *World) Asked() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	all := w.asked
	w.asked = nil
	return all
}

// Hub is where a stranger's git finds the library, in place of GitHub.
func (l *Lab) Hub() string { return "file://" + filepath.ToSlash(l.top) + "/at/" }

// World serves that version, once origin has it.
func (l *Lab) World(version string) *World {
	l.Helper()
	cache := l.TempDir()
	cmd := exec.Command("go", "mod", "download", Module+"@"+version)
	cmd.Dir = cache
	cmd.Env = append(cmd.Environ(), "GOMODCACHE="+cache, "GONOPROXY="+Module, "GONOSUMDB="+Module, "GOFLAGS=-modcacherw", "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url."+l.Origin+".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/lib")
	if out, err := cmd.CombinedOutput(); err != nil {
		l.Fatalf("%v\n%s", err, out)
	}
	files := filepath.Join(cache, "cache", "download")
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(files, filepath.FromSlash(name)))
		if err != nil {
			return nil
		}
		return b
	}
	w := &World{}
	lie := func(name string, b []byte) []byte {
		if w.lie != nil {
			return w.lie(name, b)
		}
		return b
	}
	at := Module + "/@v/" + version
	h1 := func(b []byte) string { h := sha256.Sum256(b); return "h1:" + base64.StdEncoding.EncodeToString(h[:]) }

	name := version + ".sum.lab" // Go keeps what it saw of each log, by its name
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		l.Fatal(err)
	}
	id := append([]byte{1}, pub...) // 1: Ed25519
	hash := sha256.Sum256(append([]byte(name+"\n"), id...))
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		p := strings.TrimPrefix(q.URL.Path, "/")
		w.mu.Lock()
		defer w.mu.Unlock()
		w.asked = append(w.asked, p)
		mod := sha256.Sum256(read(at + ".mod"))
		zip := strings.TrimSpace(string(read(at + ".ziphash")))
		record := lie("log", fmt.Appendf(nil, "%s %s %s\n%s %s/go.mod %s\n", Module, version, zip, Module, version, h1(fmt.Appendf(nil, "%x  go.mod\n", mod))))
		leaf := sha256.Sum256(append([]byte{0}, record...)) // a tree of one record is that record's hash
		var b []byte
		switch {
		case p == "lookup/"+Module+"@"+version:
			tree := "go.sum database tree\n1\n" + base64.StdEncoding.EncodeToString(leaf[:]) + "\n"
			sig := append(hash[:4:4], ed25519.Sign(priv, []byte(tree))...)
			b = fmt.Appendf(nil, "0\n%s\n%s\n— %s %s\n", record, tree, name, base64.StdEncoding.EncodeToString(sig))
		case p == "tile/8/0/000.p/1":
			b = leaf[:]
		default:
			b = lie(p, read(p))
		}
		if b == nil {
			http.NotFound(rw, q)
			return
		}
		rw.Write(b)
	}))
	l.Cleanup(srv.Close)
	w.Proxy = srv.URL
	w.Log = fmt.Sprintf("%s+%x+%s %s", name, hash[:4], base64.StdEncoding.EncodeToString(id), srv.URL)
	w.Hub = l.Hub()
	l.Setenv("GOPROXY", w.Proxy+",direct") // who has these set as everybody has
	l.Setenv("GOSUMDB", w.Log)
	return w
}
