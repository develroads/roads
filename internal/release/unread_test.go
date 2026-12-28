package release

import (
	"os"
	"testing"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/release/lab"
)

// TestUnread: a Markdown file beside the code does not make a fuzz target run again that opens no file; where it may open one, or that is not known, it
// does. Every other file does, always: each case here has both.
func TestUnread(t *testing.T) {
	l := lab.New(t)
	keyed := func(name string) string {
		t.Helper()
		l.Commit("chore: x")
		r := at(l)
		files, err := r.files()
		must(t, err)
		jobs, _, err := r.campaign(nil, config.Gate{Campaign: 1}, files, "chain")
		if err != nil || len(jobs) != 1 {
			t.Fatalf("%s: %+v, %v", name, jobs, err)
		}
		return jobs[0].key
	}
	const (
		osi  = "\"os\""
		b    = "\"github.com/example/lib/b\""
		blib = "package b\n\nimport \"os\"\n\ntype T struct{ F func() }\n\nfunc (T) Load() { os.ReadFile(\"x\") }\n\ntype L interface{ Load() }\n\nfunc New() L { return T{} }\n\nvar D L\n\nfunc Set() { D = New() }\n\nfunc Load() { T{}.Load() }\n\nfunc G[X L](x X) { x.Load() }\n\nfunc Calm() {}\n"
	)
	for _, v := range []struct {
		name, imports, body string
		more                map[string]string
		opens               bool
	}{
		{name: "nothing"},
		{name: "what opens nothing", imports: osi + "\n\"strings\"\n\"path/filepath\"\n\"syscall\"", body: `strings.ToLower(filepath.Dir(os.Getenv("X"))); os.Exit(os.Getpid()); syscall.Getpid()`},
		{name: "its name", imports: osi, body: `os.ReadFile("README.md")`, opens: true},
		{name: "another name", imports: osi, body: `os.ReadFile("x")`, opens: true},
		{name: "an ending", imports: osi, body: `os.ReadFile(t.Name() + "-golden.md")`, opens: true},
		{name: "pieces", imports: osi, body: `os.ReadFile("READ" + "ME.m" + "d")`, opens: true},
		{name: "a pattern of fmt", imports: osi + "\n\"fmt\"", body: `os.Open(fmt.Sprintf("case%d", 1))`, opens: true},
		{name: "another ending", imports: osi + "\n\"path/filepath\"", body: `os.ReadFile("x.txt"); os.Open(filepath.Join("testdata", s+".m4")); os.ReadFile("X.TXT"); os.ReadFile("x.mdx")`},
		{name: "a directory with an ending", imports: osi, body: `os.DirFS("x.d")`, opens: true},
		{name: "a name that something else has here too", imports: "\"strings\"", body: `strings.ToLower(s)`, more: map[string]string{"a/o_test.go": "package a\n\nimport \"os\"\n\nfunc ToLower() { os.ReadFile(\"x\") }\n"}},
		{name: "another ending, by a call", imports: osi, body: `os.ReadFile(func() string { os.Open(s); return "x" }() + ".txt")`, opens: true},
		{name: "no ending", imports: osi, body: `os.ReadFile("x.txt/" + s)`, opens: true},
		{name: "in a list", imports: osi + "\n\"path/filepath\"", body: `os.ReadFile(filepath.Join([]string{"x.txt", s}...))`, opens: true},
		{name: "joined by an ending", imports: osi + "\n\"strings\"", body: `os.ReadFile(strings.Join([]string{"x", s}, ".txt"))`, opens: true},
		{name: "in capitals", imports: osi, body: `os.ReadFile("x.MD")`, opens: true},
		{name: "written in another way", imports: osi, body: `os.WriteFile("x.txt", nil, 0o644)`, opens: true},
		{name: "another's Open", imports: b, body: `b.Open("x.txt")`, more: map[string]string{"b/b.go": "package b\n\nimport \"os\"\n\nfunc Open(s string) { os.Open(\"README\") }\n"}, opens: true},
		{name: "the environment", imports: osi, body: `os.ReadFile(os.Getenv("X"))`, opens: true},
		{name: "the arguments", imports: osi, body: `os.ReadFile(os.Args[1])`, opens: true},
		{name: "the fuzzed value", imports: osi, body: `os.Open(s)`, opens: true},
		{name: "a function that is kept", imports: osi, body: `x := os.DirFS; x(".")`, opens: true},
		{name: "it lists", imports: osi, body: `os.ReadDir(".")`, opens: true},
		{name: "a pattern", imports: "\"path/filepath\"", body: `filepath.Glob("*")`, opens: true},
		{name: "a template", imports: "\"text/template\"", body: `template.New("x").ParseFiles(s)`, opens: true},
		{name: "a program", imports: "\"os/exec\"", body: `exec.Command("x").Run()`, opens: true},
		{name: "the system", imports: "\"syscall\"", body: `syscall.Open(s, 0, 0)`, opens: true},
		{name: "the system's number", imports: "\"syscall\"", body: `syscall.Syscall(syscall.SYS_EXECVE, 0, 0, 0)`, opens: true},
		{name: "what is built in", imports: "\"embed\"\n\"io/fs\"", body: `fs.ReadFile(embed.FS{}, s)`},
		{name: "named without a package", imports: ". \"strings\"", body: `ToLower(s)`, opens: true},
		{name: "another test", more: map[string]string{"a/o_test.go": "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestReadme(t *testing.T) { os.ReadFile(\"README.md\") }\n"}},
		{name: "TestMain", more: map[string]string{"a/o_test.go": "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) { os.ReadFile(\"x\"); m.Run() }\n"}, opens: true},
		{name: "an init", more: map[string]string{"a/o_test.go": "package a\n\nimport \"os\"\n\nfunc init() { os.ReadFile(\"x\") }\n"}, opens: true},
		{name: "a variable's value", more: map[string]string{"a/o_test.go": "package a\n\nimport \"os\"\n\nvar _, _ = os.ReadFile(\"x\")\n"}, opens: true},
		{name: "a helper", body: `help()`, more: map[string]string{"a/o_test.go": "package a\n\nimport \"os\"\n\nfunc help() { os.ReadFile(\"x\") }\n"}, opens: true},
		{name: "not in Go", body: `low()`, more: map[string]string{"a/o_test.go": "package a\n\nfunc low()\n", "a/x.s": "\n"}, opens: true},
		{name: "C", more: map[string]string{"b/b.go": blib + "\nvar c = 1\n", "b/c.go": "package b\n\nimport \"C\"\n"}, imports: b, body: `b.Calm()`, opens: true},
		{name: "another package's calm one", imports: b, body: `b.Calm()`, more: map[string]string{"b/b.go": blib}},
		{name: "its tests", imports: b, body: `b.Calm()`, more: map[string]string{"b/b.go": blib, "b/b_test.go": "package b\n\nimport \"os\"\n\nfunc init() { os.ReadDir(\".\") }\n"}},
		{name: "its init", imports: b, body: `b.Calm()`, more: map[string]string{"b/b.go": blib + "\nfunc init() { Load() }\n"}, opens: true},
		{name: "its variable's value", imports: b, body: `b.Calm()`, more: map[string]string{"b/b.go": blib + "\nvar _ = func() int { Load(); return 1 }()\n"}, opens: true},
		{name: "its function", imports: b, body: `b.Load()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "its method, kept", imports: b, body: `g := b.T{}.Load; g()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "its type in another", imports: b, body: `type w struct{ b.T }; w{}.Load()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "its type in another's declaration", imports: b, body: `w{}.Load()`, more: map[string]string{"b/b.go": blib, "a/o_test.go": "package a\n\nimport \"github.com/example/lib/b\"\n\ntype w struct{ b.T }\n"}, opens: true},
		{name: "its interface", imports: b, body: `b.New().Load()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "its variable, set elsewhere", imports: b, body: `b.Set(); b.D.Load()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "its generic one", imports: b, body: `b.G(b.T{})`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "by reflection", imports: b + "\n\"reflect\"", body: `reflect.ValueOf(b.T{}).MethodByName("Load").Call(nil)`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "a name that is not there", imports: b, body: `b.None()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "by another name", imports: "c " + b, body: `c.Load()`, more: map[string]string{"b/b.go": blib}, opens: true},
		{name: "a package unlike its directory", imports: b, body: `other.Load()`, more: map[string]string{"b/b.go": "package other\n\nimport \"os\"\n\nfunc Load() { os.ReadFile(\"x\") }\n"}, opens: true},
		{name: "beside a file of another package", imports: b, body: `b.Load()`, more: map[string]string{"b/b.go": blib, "b/zz.go": "//go:build ignore\n\npackage gen\n"}, opens: true},
		{name: "another system's file", imports: b, body: `b.X()`, more: map[string]string{"b/b.go": blib, "b/x_unix.go": "package b\n\nfunc X() { Load() }\n"}, opens: true},
	} {
		l.Git("rm", "-rfq", "--ignore-unmatch", "a", "b")
		l.Put("a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc FuzzOne(f *testing.F) { f.Fuzz(func(t *testing.T, s string) { one(t, s) }) }\n")
		l.Put("a/one_test.go", "package a\n\nimport (\n\"testing\"\n"+v.imports+"\n)\n\nfunc one(t *testing.T, s string) { "+v.body+" }\n")
		for name, s := range v.more {
			l.Put(name, s)
		}
		counted(l, keyed, "a", v.name, v.opens)
	}

	// The tests of a package may stand outside of it, and it may have another name than its directory.
	for calls, opens := range map[string]bool{"kit.Load()": true, "kit.Calm()": false} {
		l.Git("rm", "-rfq", "--ignore-unmatch", "a", "b", "go-kit")
		l.Put("go-kit/a.go", "package kit\n\nimport \"os\"\n\nfunc Load() { os.ReadFile(\"x\") }\n\nfunc Calm() {}\n")
		l.Put("go-kit/a_test.go", "package kit_test\n\nimport (\n\t\"testing\"\n\n\t\"github.com/example/lib/go-kit\"\n)\n\nfunc FuzzOne(f *testing.F) { f.Fuzz(func(t *testing.T, s string) { "+calls+" }) }\n")
		counted(l, keyed, "go-kit", calls, opens)
	}
	// Where nothing is opened a Markdown file still counts that is testdata, or embedded; and so does a module in a folder of this one.
	for _, f := range []string{"n/n.go", "n/x.txt", "go-kit/testdata/x.md", "go-kit/testdata/fuzz/FuzzOne/x.md", "go-kit/e.md"} {
		l.Put("go-kit/a.go", "package kit\n\nimport (\n\t_ \"embed\"\n\n\t_ \"example.com/n\"\n)\n\n//go:embed e.md\nvar s string\n\nfunc Load() {}\n\nfunc Calm() {}\n")
		l.Put("go.mod", "module github.com/example/lib\n\ngo 1.27\n\nrequire example.com/n v0.0.0\n\nreplace example.com/n => ./n\n")
		l.Put("n/go.mod", "module example.com/n\n\ngo 1.27\n")
		l.Put("n/n.go", "package n\n")
		l.Put("go-kit/e.md", "x\n")
		l.Put(f, "package n\n")
		was := keyed(f)
		l.Put(f, "package n\n\n// more\n")
		if keyed(f) == was {
			t.Errorf("%s does not count", f)
		}
	}

	// A link's name is not what it leads to, on any system: git has it here, whatever the disk has.
	l.Git("rm", "-rfq", "--ignore-unmatch", "go-kit")
	l.Put("a/a_test.go", "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc FuzzOne(f *testing.F) { f.Fuzz(func(t *testing.T, s string) { os.ReadFile(\"x.txt\") }) }\n")
	counted(l, keyed, "a", "without a link", false)
	must(t, os.Symlink("README.md", "a/x.txt"))
	counted(l, keyed, "a", "a link", true)
}

// counted changes a Markdown file in dir, which counts where the target opens files, and another file, which always does.
func counted(l *lab.Lab, keyed func(string) string, dir, name string, opens bool) {
	l.Helper()
	l.Put(dir+"/README.md", "x\n")
	l.Put(dir+"/notes.txt", "x\n")
	was := keyed(name)
	l.Put(dir+"/README.md", "y\n")
	now := keyed(name)
	if (now != was) != opens {
		l.Errorf("%s: README.md counts: %t", name, !opens)
	}
	l.Put(dir+"/notes.txt", "y\n")
	if keyed(name) == now {
		l.Errorf("%s: notes.txt does not count", name)
	}
}
