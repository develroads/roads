package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/develroads/iskra"

	"github.com/develroads/roads/internal/alone"
	"github.com/develroads/roads/internal/changes"
)

func TestTable(t *testing.T) {
	for _, p := range iskra.Lint(&root) {
		t.Error(p)
	}
	for _, c := range root.Subs {
		if c.Name == "change" && !slices.Equal(c.Args[0].Enum, append(slices.Clone(changes.Kinds), "none")) {
			t.Errorf("the kinds of the table and of the changesets differ: %v", c.Args[0].Enum)
		}
	}
}

// TestImports: roads is built on the standard library and iskra, and on nothing else.
func TestImports(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-test", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./...")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for p := range strings.FieldsSeq(string(out)) {
			n++
			p = strings.Trim(p, "[]")
			if p != "github.com/develroads/roads" && !strings.HasPrefix(p, "github.com/develroads/roads/") && p != "github.com/develroads/roads.test" &&
				p != "github.com/develroads/iskra" && !strings.HasPrefix(p, "github.com/develroads/iskra/") {
				t.Errorf("%s: %s is imported", goos, p)
			}
		}
		if n < 5 {
			t.Errorf("%s: only %d packages were seen", goos, n)
		}
	}
}

// free frees the test of what a git hook around it has set, and of this machine's settings of git.
func free(t *testing.T) {
	t.Helper()
	alone.Free(t)
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com"} {
		t.Setenv(k, v)
	}
}

// inside stops a test that does not stand in a temporary directory: what it does next would be done to a repository that is somebody's.
func inside(t *testing.T) {
	t.Helper()
	at, err := os.Getwd()
	temp, err2 := filepath.EvalSymlinks(os.TempDir())
	if err = errors.Join(err, err2); err == nil {
		at, err = filepath.EvalSymlinks(at)
	}
	if err != nil || !strings.HasPrefix(at, temp+string(filepath.Separator)) || strings.HasPrefix(at+"/", home+"/") {
		t.Fatalf("the test stands in %s, outside its temporary directory: %v", at, err)
	}
}

// home is where these tests begin: this repository, or a copy of it.
var home, _ = os.Getwd()

func run(t *testing.T, name string, args ...string) (string, error) {
	t.Helper()
	inside(t)
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func must(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := run(t, name, args...); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func put(t *testing.T, name, s string) {
	t.Helper()
	inside(t)
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repository makes one with a commit on trunk, and stands in it.
func repository(t *testing.T) {
	t.Helper()
	free(t)
	t.Chdir(t.TempDir())
	must(t, "git", "init", "-q", "-b", "trunk")
	put(t, "roads.json", `{"module": "github.com/develroads/x", "scopes": ["repo", "ui"]}`)
	must(t, "git", "add", ".")
	must(t, "git", "commit", "-qm", "chore: begin")
}

// papers makes one that has its specs beside its code.
func papers(t *testing.T) {
	t.Helper()
	repository(t)
	put(t, "docs/specs/0001-one.md", "Status: building\n")
	must(t, "git", "add", ".")
	must(t, "git", "commit", "-qm", "docs: a spec")
}

// roads runs a line in this process.
func roads(in string, args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	stdin = strings.NewReader(in)
	code = iskra.Main(&root, args, &iskra.Ctx{Out: &o, ErrOut: &e})
	return code, o.String(), e.String()
}

// says runs a line and holds it to an exit code and to words it prints, on either stream; words that begin with ! may not be there.
func says(t *testing.T, code int, in, line string, words ...string) {
	t.Helper()
	got, out, errOut := roads(in, strings.Fields(line)...)
	if got != code {
		t.Errorf("roads %s: exit %d, not %d\n%s%s", line, got, code, out, errOut)
	}
	for _, w := range words {
		w, not := strings.CutPrefix(w, "!")
		if strings.Contains(out+errOut, w) == not {
			t.Errorf("roads %s: %q, wanted: %v\n%s%s", line, w, !not, out, errOut)
		}
	}
	if code == 0 && errOut != "" {
		t.Errorf("roads %s: good, and says %q", line, errOut)
	}
}

func TestCommitCommand(t *testing.T) {
	papers(t)
	const good = "feat(ui): add a tree\n\nSpec: 0001\n"
	put(t, "msg", good)
	put(t, "sub/x", "")
	says(t, 0, "", "commit msg")
	if _, out, errOut := roads("", "commit", "msg"); out+errOut != "" {
		t.Errorf("a good message is no news: %q", out+errOut)
	}
	says(t, 1, "feat(tree): Add a tree\n", "commit -", `line 1: no such scope: "tree"`, "one of repo, ui", "a capital", "where it comes from")
	says(t, 1, "fix(ui): x\x1b]0;y\a\n", "commit -", "U+001B", "!\x1b")
	says(t, 1, "", "commit nowhere", "nowhere", "try: ")
	says(t, 2, "", "commit", "<file> is needed")
	credit := "fix(ui): a row\n\nCo-Authored-By: A <a@example.com>\n"
	says(t, 1, credit, "commit -", "our own commits have none")
	says(t, 0, credit, "commit --contributor -")
	says(t, 1, "fix(ui): a row\n\n# Co-Authored-By: A\n", "commit -", "our own commits have none") // as git has stored it
	t.Setenv("ROADS_CONTRIBUTOR", "1")
	says(t, 0, credit, "commit -")
	t.Chdir("sub")
	says(t, 0, good, "commit -")

	stdin = endless{}
	var said bytes.Buffer
	if code := iskra.Main(&root, []string{"commit", "-"}, &iskra.Ctx{Out: new(bytes.Buffer), ErrOut: &said}); code != 1 || !strings.Contains(said.String(), "longer than 16 MB") {
		t.Errorf("a message without end: %d, %.200s", code, said.String())
	}
}

type endless struct{}

func (endless) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'x'
	}
	return len(b), nil
}

// TestStored: the message is judged as git will store it, by git's own settings and by whether a person had it in an editor.
func TestStored(t *testing.T) {
	papers(t)
	const cut = "# ------------------------ >8 ------------------------\n"
	for _, v := range []struct {
		name, msg string
		set       []string // name, value
		noEditor  bool
		code      int
	}{
		{"an editor's comments", "fix(ui): a row\n\n# Co-Authored-By: x\n", nil, false, 0},
		{"-m keeps them", "fix(ui): a row\n\n# Co-Authored-By: x\n", nil, true, 1},
		{"-m, set to strip", "fix(ui): a row\n\n# Co-Authored-By: x\n", []string{"commit.cleanup", "strip"}, true, 0},
		{"an editor, set to keep", "# x\nfix(ui): a row\n", []string{"commit.cleanup", "whitespace"}, false, 1},
		{"another comment", "fix(ui): a row\n; x\n", []string{"core.commentChar", ";"}, false, 0},
		{"a longer one", "fix(ui): a row\n// x\n", []string{"core.commentString", "//"}, false, 0},
		{"auto", "fix(ui): a row\n\n# is text: Co-Authored-By\n; Please enter\n;\n", []string{"core.commentChar", "auto"}, false, 0},
		{"auto, and a diff", "fix(ui): a row\n\n#4 is Co-Authored-By: x\n; Please enter\n; ------------------------ >8 ------------------------\n+x\n#x\n", []string{"core.commentChar", "auto"}, false, 1},
		{"set to default", "fix(ui): a row\n# x\n", []string{"commit.cleanup", "default"}, false, 0},
		{"auto, nothing written", "fix(ui): a row\n# x\n", []string{"core.commentChar", "auto"}, false, 0},
		{"scissors that are typed", "fix(ui): a row\n\n" + cut + "x\n", nil, false, 1},
		{"scissors, set", "fix(ui): a row\n\n" + cut + "x\n", []string{"commit.cleanup", "scissors"}, false, 0},
		{"scissors, set, and -m", "fix(ui): a row\n\n" + cut + "x\n", []string{"commit.cleanup", "scissors"}, true, 1},
		{"verbose, set", "fix(ui): a row\n\n" + cut + "x\n", []string{"commit.verbose", "true"}, true, 0},
		{"verbose, set off", "fix(ui): a row\n\n" + cut + "x\n", []string{"commit.verbose", "false"}, true, 1},
		{"verbatim", "\nfix(ui): a row\n", []string{"commit.cleanup", "verbatim"}, false, 1},
	} {
		put(t, "msg", v.msg)
		t.Setenv("GIT_EDITOR", "vi")
		if v.noEditor {
			t.Setenv("GIT_EDITOR", ":")
		}
		if v.set != nil {
			must(t, "git", append([]string{"config"}, v.set...)...)
		}
		if code, _, errOut := roads("", "commit", "msg"); code != v.code {
			t.Errorf("%s: exit %d, not %d\n%s", v.name, code, v.code, errOut)
		}
		if v.set != nil {
			must(t, "git", "config", "--unset", v.set[0])
		}
	}
}

// TestSafe: nothing that came from outside reaches the terminal but as text.
func TestSafe(t *testing.T) {
	repository(t)
	esc, linked := odd(t)
	says(t, 1, "fix(ui): a row\n\nCo-Authored-By: "+esc+"\n", "commit -", "Co-Authored-By: ?[31m", "!\x1b")
	says(t, 1, "", "commit no"+esc+"where", "no?[31mwhere", "!\x1b")
	put(t, "docs/specs/0001-"+esc+".md", "Status: building\n")
	says(t, 1, "", "docs", "0001-?[31m.md:1:", "!\x1b", "!\u202e")
	put(t, "docs/specs/0001-"+esc+"2.md", "Status: building\n\n[a](0001-"+linked+"%5B31M.MD)\n")
	says(t, 1, "", "docs", "it is written 0001-?[31m.md", "!\x1b")
	must(t, "git", "checkout", "-qb", "work")
	put(t, "a"+esc+".go", "package a")
	says(t, 1, "", "changes", "a?[31m.go", "!\x1b", "!\u202e")
	if _, _, errOut := roads("", "commit", "no\u202ewhere", "--json"); !strings.Contains(errOut, "no?where") {
		t.Errorf("%q", errOut)
	}
	put(t, "roads.json", `{"module": "github.com/develroads/x", "scopes": ["ui"], "library": ["ui\u001b]0"]}`)
	says(t, 1, "", "changes", "ui?]0", "!\x1b")
}

// odd is what no terminal may be given, for a file's name: an escape, or on Windows, whose names have none, a sign that turns the text around. linked is how
// a link has its first character.
func odd(t *testing.T) (esc, linked string) {
	if runtime.GOOS == "windows" {
		t.Log("NOT TESTED on Windows: an escape in a file's name, which it cannot have")
		return "\u202e[31m", "%E2%80%AE"
	}
	return "\x1b[31m", "%1B"
}

// TestStraight: trunk takes no merge and no fixup, however they are named; a branch takes both.
func TestStraight(t *testing.T) {
	papers(t)
	const merge, fixup, ours = "Merge branch 'x'\n", "fixup! fix(ui): a row\n", "fix(ui): a row\n"
	says(t, 1, merge, "commit -", "a merge on trunk", "--squash")
	says(t, 1, fixup, "commit -", "a fixup on trunk")
	says(t, 0, "Revert \"fix(ui): a row\"\n\nThis reverts commit 0123456.\n", "commit -")
	must(t, "git", "checkout", "-qb", "fix/ui/xxx-a-row")
	says(t, 0, merge, "commit -")
	says(t, 0, fixup, "commit -")
	put(t, "a", "a")
	must(t, "git", "add", "a")
	must(t, "git", "commit", "-qm", ours)
	must(t, "git", "checkout", "-q", "trunk")
	says(t, 0, ours, "commit -")
	must(t, "git", "merge", "-q", "--no-ff", "--no-commit", "fix/ui/xxx-a-row")
	says(t, 1, ours, "commit -", "a merge on trunk")
	t.Setenv("GIT_DIR", ".git") // as git calls its hooks
	says(t, 1, ours, "commit -", "a merge on trunk")
	os.Unsetenv("GIT_DIR")
	must(t, "git", "merge", "--abort")

	must(t, "git", "worktree", "add", "-q", "wt", "fix/ui/xxx-a-row") // whose .git is a file
	put(t, "b", "b")
	must(t, "git", "add", "b")
	must(t, "git", "commit", "-qm", "fix: b")
	t.Chdir("wt")
	must(t, "git", "merge", "-q", "--no-commit", "--no-ff", "trunk")
	says(t, 0, "words of one's own\n", "commit -")
}

// TestBreak: a break is told in the subject, in a footer and in a changeset of this very branch.
func TestBreak(t *testing.T) {
	papers(t)
	const msg = "feat(ui)!: rows by ID\n\nBREAKING CHANGE: `ID` is asked for.\nSpec: 0001\n"
	put(t, ".changes/old.md", "---\nkind: removed\n---\n\nx\n")
	must(t, "git", "add", ".changes")
	must(t, "git", "commit", "-qm", "fix: x")
	must(t, "git", "checkout", "-qb", "feat/ui/0001-rows-by-id")
	says(t, 1, msg, "commit -", "no new changeset in this commit", "roads change --breaking")
	says(t, 0, "", "change changed A row has an ID")
	says(t, 1, msg, "commit -", "no new changeset in this commit")
	says(t, 0, "", "change --breaking changed ID is asked for")
	says(t, 1, msg, "commit -", "git add it")
	must(t, "git", "add", ".")
	says(t, 0, msg, "commit -")
	must(t, "git", "rm", "-qf", ".changes/changed-id-is-asked-for.md")
	for _, git := range []string{"Merge branch 'x'", "fixup! fix(ui): x", "Revert \"fix(ui): x\""} {
		says(t, 1, git+"\n\nBREAKING CHANGE: x\n", "commit -", "no new changeset in this commit")
	}
	put(t, ".changes/bad.md", "x")
	must(t, "git", "add", ".")
	says(t, 1, msg, "commit -", "cannot be told", "bad.md")
}

func TestBranchCommand(t *testing.T) {
	papers(t)
	says(t, 0, "", "branch")
	says(t, 0, "", "branch feat/ui/0001-a-tree")
	says(t, 1, "", "branch feat/tree/xxx-tree", `no such scope: "tree"`, "xxx is neither", "two to four words")
	must(t, "git", "checkout", "-qb", "work")
	says(t, 1, "", "branch", "refused: work", "three parts")
	must(t, "git", "checkout", "-q", "--detach")
	says(t, 0, "", "branch")
}

func TestChangeCommands(t *testing.T) {
	repository(t)
	must(t, "git", "checkout", "-qb", "fix/ui/xxx-a-row")
	says(t, 0, "", "changes", "0 unreleased")
	put(t, "a.go", "package a")
	says(t, 1, "", "changes", "without a changeset: a.go", "roads change <kind>")
	says(t, 1, "", "changes --base nowhere", "no commit is common")
	says(t, 0, "", "change --dry-run fixed A row is kept.", "not written: .changes/fixed-a-row-is-kept.md", "kind: fixed")
	if _, err := os.Stat(".changes"); err == nil {
		t.Error("--dry-run wrote")
	}
	// a flag counts on either side of the kind, and none becomes text
	says(t, 0, "", "change fixed --breaking A row is kept.", ".changes/fixed-a-row-is-kept.md")
	says(t, 0, "", "change --breaking fixed A row is kept.", ".changes/fixed-a-row-is-kept-2.md")
	for _, f := range []string{".changes/fixed-a-row-is-kept.md", ".changes/fixed-a-row-is-kept-2.md"} {
		if b, err := os.ReadFile(f); err != nil || string(b) != "---\nkind: fixed\nbreaking: true\n---\n\nA row is kept.\n" {
			t.Errorf("%s: %q, %v", f, b, err)
		}
	}
	says(t, 2, "", "change fixed --braking x", "no such flag: --braking", "did you mean --breaking?")
	says(t, 2, "", "change fixed", "<text> is needed")
	says(t, 2, "", "change mended x", "refused: mended", "one of added, changed, deprecated, removed, fixed, security, none")
	says(t, 1, "", "change --breaking none x", "cannot be breaking")
	says(t, 0, "", "changes", "2 unreleased, all read")
	put(t, ".changes/x.txt", "")
	says(t, 1, "", "changes", "x.txt: only .md")
}

func TestDocsCommand(t *testing.T) {
	repository(t)
	says(t, 1, "", "docs", "no page to read", "README.md")
	put(t, "README.md", "# x\n")
	says(t, 0, "", "docs", "docs: 0 papers and the links of 1 other pages read, nothing wrong")
	put(t, "docs/research/0001-one.md", "State: open\n")
	says(t, 0, "", "docs", "docs: 1 papers and the links of 1 other pages read, nothing wrong")
	put(t, "docs/research/0001-two.md", "State: answered\n\n[x](no.md)\n")
	says(t, 1, "", "docs", "docs/research/0001-two.md:1: the number 0001 is used twice", "0001-two.md:1: answered, and", `0001-two.md:3: a dead link: "no.md"`)
	must(t, "git", "rm", "-qf", "roads.json")
	must(t, "git", "clean", "-fdq")
	put(t, "x/specs/0001-one.md", "Status: building\n") // a repository of papers says nothing of itself
	t.Chdir("x")
	says(t, 0, "", "docs", "docs: 1 papers and")
	t.Chdir(t.TempDir())
	says(t, 1, "", "docs", "not a git repository")
}

// TestNoPapers: where no spec stands beside the code, a stranger's change needs a sentence, and a branch no number.
func TestNoPapers(t *testing.T) {
	repository(t)
	says(t, 1, "feat(ui): a tree\n", "commit -", "a feat says why", "Fixes: #42", "!Spec")
	says(t, 0, "feat(ui): a tree\n\nRows were flat.\n", "commit -")
	says(t, 0, "", "branch feat/ui/a-tree")
	put(t, "docs/specs/0001-one.md", "")
	says(t, 1, "feat(ui): a tree\n\nRows were flat.\n", "commit -", "where it comes from")
	says(t, 1, "", "branch feat/ui/a-tree", `"a" is no spec`)
}

// TestSettings: without good settings nothing passes.
func TestSettings(t *testing.T) {
	repository(t)
	for _, s := range []string{`{"module": "a.b/c",` + "\n" + `"scope": ["ui"]}`, ""} {
		if s == "" {
			os.Remove("roads.json")
		} else {
			put(t, "roads.json", s)
		}
		for _, line := range []string{"commit -", "branch", "change fixed x", "changes", "docs"} {
			if s == "" && line == "docs" { // it needs none
				says(t, 1, "", line, "no page to read")
			} else if s == "" {
				says(t, 1, "fix: x", line, "no roads.json in ")
			} else {
				says(t, 1, "fix: x", line, "roads.json:2: no such field")
			}
		}
	}
}

// TestJSON: with --json every answer is one value on stdout, and a refusal says the same as the exit code.
func TestJSON(t *testing.T) {
	repository(t)
	must(t, "git", "checkout", "-qb", "work")
	put(t, "a.go", "package a")
	put(t, "docs/specs/0001-one.md", "x \"quoted\"\n[a](\"n\\o.md)\n")
	read := func(code int, in string, args ...string) map[string]any {
		t.Helper()
		got, out, errOut := roads(in, append(args, "--json")...)
		m := map[string]any{}
		if err := json.Unmarshal([]byte(out), &m); err != nil || got != code || errOut != "" {
			t.Fatalf("%v: exit %d, %v\n%s%s", args, got, err, out, errOut)
		}
		return m
	}
	n := func(v any) int { return len(v.([]any)) }
	if m := read(1, "fix(\"\x1b): x\n", "commit", "-"); m["ok"] != false || m["subject"] != "fix(\"\x1b): x" || n(m["problems"]) != 2 {
		t.Error(m)
	}
	if m := read(0, "fix: x\n", "commit", "-"); m["ok"] != true || n(m["problems"]) != 0 {
		t.Error(m)
	}
	if m := read(1, "", "branch"); m["branch"] != "work" || n(m["problems"]) != 1 {
		t.Error(m)
	}
	if m := read(1, "", "changes"); m["ok"] != false || n(m["missing"]) != 1 {
		t.Error(m)
	}
	if m := read(1, "", "docs"); m["papers"] != 1.0 || n(m["findings"]) != 2 {
		t.Error(m)
	}
	if m := read(0, "", "change", "fixed", "x", "--dry-run"); m["file"] != ".changes/fixed-x.md" || m["written"] != false {
		t.Error(m)
	}
	if m := read(0, "", "change", "fixed", "x"); m["written"] != true {
		t.Error(m)
	}
	for _, line := range []string{"commit nowhere --json", "commit --json"} { // what went wrong is JSON too, where the errors go
		_, _, errOut := roads("", strings.Fields(line)...)
		var m struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(errOut), &m); err != nil || m.Error.Code == "" || m.Error.Message == "" {
			t.Errorf("%s: %v\n%s", line, err, errOut)
		}
	}
}
