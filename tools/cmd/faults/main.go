// faults plants every fault of a list, one at a time, in copies of the repository, and wants a test to fail for each. A check whose
// absence no test sees is no check. It runs in the repository's top:
//
//	faults [-v] [-part K/N] [-since] [-all] LIST [TEXT]    all of them, or those whose file or change holds TEXT; -v prints each one's diff; -part: every
//	                                       Nth, from the Kth on, so that N runs side by side are the whole; -since: those alone that what
//	                                       differs from trunk may touch, and how many are left out is said. -all: every test, to its end
//
// The list is a file of
//
//	calls FILE NAMES PACKAGE [TESTS]    each call that stands alone, to a function of NAMES (a|b), is taken out by itself
//	file FILE PACKAGE [TESTS]           those that follow are in FILE, and PACKAGE's tests (those that match TESTS) have to see them
//	- what is there, once, over one or more lines
//	+ what comes in its place; none: it is taken out
//	= why no test can see it: it is equivalent, and has to pass
//
// A fault counts as planted when diff shows it, and as caught when the tests were built and one failed. The tests have to pass without it, and
// that is seen before the first is planted. One whose tests run out of time is NOT JUDGED: a busy machine is no test that sees it.
//
// Tests cost more than builds, so the test that caught a fault the last time (caught.go) is run first, alone. If it fails, the fault is caught, now. If it
// does not, for whatever reason, all of TESTS are run, and they alone say survived. An equivalent one has them all run every time.
//
// A test that has said an error has failed: it is stopped there (early.go), and so is all that it began. Before each run the copy is as it was at first
// (clean.go).
//
// What these two shorten is not the whole truth. -all, which does neither and asks go test alone how it ended, sees three things that a run without it
// does not, and calls caught:
//   - an error that a test expects of a test binary which it starts, on the stdout that the two share, if it comes only with the fault
//   - a TestMain that ends with 0 whatever failed, so that go test passes
//   - a fault that a test sees only when it runs alone, and not with the others of its group
//
// It takes hours, and no gate asks for it. A person runs it, moon run :faults-whole, before the first release and after a change of what the three hang on:
// this program, a TestMain, or a test that starts its own binary. With TEXT it is quick enough to ask of a single fault that was caught in a way that looks odd.
//
// What it builds goes into caches of its own (cache.go), never into the machine's: nobody ever builds a planted fault again.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// workers are at most 4 copies, each with one of the cores that GOMAXPROCS leaves.
var workers = min(4, runtime.GOMAXPROCS(0))

type fault struct {
	file, pkg, tests string
	old, new         string
	at               int // where old stands; -1: where it stands alone
	same             string
}

func (f fault) name() string {
	return fmt.Sprintf("%s: %s => %s", f.file, strings.Join(strings.Fields(f.old), " "), strings.Join(strings.Fields(f.new), " "))
}

func read(list string) (all []fault, err error) {
	b, err := os.ReadFile(list)
	if err != nil {
		return nil, err
	}
	return parse(list, b, false)
}

// parse reads a list. An old one may name calls that are no more: they are none.
func parse(list string, b []byte, old bool) (all []fault, err error) {
	var in, f fault
	var last byte
	done := func() {
		if f.old != "" {
			f.old, f.new = strings.TrimSuffix(f.old, "\n"), strings.TrimSuffix(f.new, "\n")
			all = append(all, f)
		}
		f, last = in, 0
	}
	for i, l := range strings.Split(string(b), "\n") {
		bad := func(what string) error { return fmt.Errorf("%s:%d: %s: %q", list, i+1, what, l) }
		w := strings.Fields(l)
		switch {
		case len(w) == 0 || l[0] == '#':
			done()
		case w[0] == "file" && (len(w) == 3 || len(w) == 4):
			done()
			in = fault{file: w[1], pkg: w[2], tests: strings.Join(w[3:], ""), at: -1}
			f = in
		case w[0] == "calls" && (len(w) == 4 || len(w) == 5):
			done()
			c, err := calls(w[1], strings.Split(w[2], "|"))
			if err != nil && !old {
				return nil, err
			}
			if len(c) == 0 && !old {
				return nil, bad("no such call")
			}
			for _, c := range c {
				c.pkg, c.tests = w[3], strings.Join(w[4:], "")
				all = append(all, c)
			}
		case in.file != "" && len(l) > 1 && l[1] == ' ' && strings.IndexByte("-+=", l[0]) >= 0:
			if l[0] == '-' && last != '-' {
				done()
			}
			last = l[0]
			switch l[0] {
			case '-':
				f.old += l[2:] + "\n"
			case '+':
				f.new += l[2:] + "\n"
			case '=':
				f.same += l[2:]
			}
			if f.old == "" {
				return nil, bad("nothing is taken out before it")
			}
		default:
			return nil, bad("no line of a list")
		}
	}
	done()
	return all, nil
}

// calls finds the statements that are nothing but a call to one of names, plain or a method.
func calls(file string, names []string) (all []fault, err error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	fs := token.NewFileSet()
	tree, err := parser.ParseFile(fs, file, src, 0)
	if err != nil {
		return nil, err
	}
	ast.Inspect(tree, func(n ast.Node) bool {
		s, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		c, ok := s.X.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := ""
		switch f := c.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			name = f.Sel.Name
		}
		if slices.Contains(names, name) {
			from, to := fs.Position(s.Pos()).Offset, fs.Position(s.End()).Offset
			old := string(src[from:to])
			// it stays in the text, so that what it names is still used
			all = append(all, fault{file: file, old: old, new: "if len(os_never) > 0 { " + old + " }", at: from})
		}
		return true
	})
	return all, nil
}

// command is a program for the copy in dir, in its directory at.
func command(dir, at, name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Dir = at
	cmd.Env = append(os.Environ(), "GOMAXPROCS=1", "LC_ALL=C")
	if _, err := os.Stat(cacheOf(dir)); err == nil {
		cmd.Env = append(cmd.Env, "GOCACHE="+cacheOf(dir))
	}
	return cmd
}

// sh runs it.
func sh(dir, at, name string, args ...string) (string, int, error) {
	out, err := command(dir, at, name, args...).CombinedOutput()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return string(out), ee.ExitCode(), nil
	}
	return string(out), 0, err
}

// limit is for one fault's tests. Far more than they need: what runs into it was not judged.
const limit = "600s"

// module is where pkg's own module is in dir, and pkg from there: the tools are another one than the root.
func module(dir, pkg string) (at, rel string) {
	for up := filepath.Clean(pkg); up != "."; up = filepath.Dir(up) {
		if _, err := os.Stat(filepath.Join(dir, up, "go.mod")); err == nil {
			rel, _ := filepath.Rel(up, pkg)
			return filepath.Join(dir, up), "./" + filepath.ToSlash(rel)
		}
	}
	return dir, pkg
}

// test runs f's tests, to the end or, early, to the first error of one.
func test(dir string, f fault, limit string, early bool) (out, said string, code int, err error) {
	at, pkg := module(dir, f.pkg)
	args := []string{"-count=1", "-p", "1", "-failfast", "-vet=off", "-timeout=" + limit, "-ldflags=-s -w"}
	if f.tests != "" {
		args = append(args, "-run", f.tests)
	}
	return watched(dir, at, early, append(args, pkg)...)
}

// parted are the names of a list's TESTS: between each | that is in no brackets.
func parted(tests string) []string {
	deep := 0
	return strings.FieldsFunc(tests, func(r rune) bool {
		if r == '(' {
			deep++
		} else if r == ')' {
			deep--
		}
		return r == '|' && deep == 0
	})
}

// listed wants PACKAGE to have a test for each of the names that the faults' tests have; "" is the whole package.
func listed(dir, pkg string, tests ...string) error {
	at, rel := module(dir, pkg)
	out, code, err := sh(dir, at, "go", "test", "-list", ".", rel)
	if err != nil || code != 0 {
		return fmt.Errorf("%s: its tests cannot be listed: %v\n%s", pkg, err, out)
	}
	for _, t := range parted(strings.Join(tests, "|")) {
		top, _, _ := strings.Cut(t, "/") // a subtest is not listed
		re, err := regexp.Compile(top)
		if err != nil || !slices.ContainsFunc(strings.Fields(out), func(name string) bool {
			return (strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Fuzz")) && re.MatchString(name)
		}) {
			return errors.Join(err, fmt.Errorf("%s has no test %s", pkg, t))
		}
	}
	return nil
}

// everything is what all faults depend on: the tool and its script, what the packages are built with, and the tools that tests call. The list is none
// of it: what is new in it is planted, and what is not is as it was.
func everything(file string) bool {
	return slices.Contains([]string{"scripts/faults", "go.mod", "go.sum", ".prototools", "tools/go.mod", "tools/go.sum"}, file) ||
		strings.HasPrefix(file, "tools/cmd/faults/") && !strings.HasSuffix(file, "_test.go")
}

// touched are those of all that a changed file may touch: the file itself, or a package that has one or is built from one that has, be it
// the fault's or its tests'; and those that old, trunk's list, does not have. deps has what each package's tests are built from, by directory, itself
// among them.
func touched(all, old []fault, changed []string, deps map[string][]string) []fault {
	had := map[fault]bool{}
	for _, f := range old {
		had[f] = true
	}
	dirs := map[string]bool{}
	for _, f := range changed {
		if everything(f) {
			return all
		}
		dir := filepath.Dir(f)
		for ; dir != "." && deps[dir] == nil; dir = filepath.Dir(dir) { // testdata, and what is in no package, is of the one above
		}
		dirs[dir] = true
	}
	hit := func(dir string) bool { return slices.ContainsFunc(deps[dir], func(d string) bool { return dirs[d] }) }
	return slices.DeleteFunc(slices.Clone(all), func(f fault) bool {
		return had[f] && !slices.Contains(changed, f.file) && !hit(filepath.Dir(f.file)) && !hit(filepath.Clean(f.pkg))
	})
}

// since is touched, by what git and go say of the repository here.
func since(list string, all []fault) ([]fault, error) {
	line := func(name string, args ...string) ([]string, error) {
		out, err := exec.Command(name, args...).Output()
		if err != nil {
			err = fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}
		return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' || r == 0 }), err
	}
	base, err := line("git", "rev-parse", "-q", "--verify", "refs/heads/trunk")
	if err != nil {
		if base, err = line("git", "rev-parse", "-q", "--verify", "refs/remotes/origin/trunk"); err != nil {
			return nil, err
		}
	}
	changed, err := line("git", "diff", "-z", "--name-only", "--no-renames", base[0])
	more, err2 := line("git", "ls-files", "-z", "-o", "--exclude-standard")
	top, err3 := os.Getwd()
	pkgs, err4 := line("go", "list", "./...")
	if err := errors.Join(err, err2, err3, err4); err != nil {
		return nil, err
	}
	changed = slices.DeleteFunc(append(changed, more...), func(f string) bool { return f == filepath.ToSlash(filepath.Clean(list)) }) // what is new in it is known
	var old []fault
	if b, err := exec.Command("git", "show", base[0]+":./"+filepath.ToSlash(list)).Output(); err == nil { // where trunk has none, all of it is new
		if old, err = parse(list, b, true); err != nil {
			return nil, err
		}
	}
	deps := map[string][]string{}
	var dirs []string // of another module go list says nothing here, and nothing here is built from it: each is its own
	for _, f := range all {
		dirs = append(dirs, f.pkg)
	}
	for _, f := range changed {
		dirs = append(dirs, filepath.Dir(f))
	}
	for _, d := range dirs {
		if at, _ := module(".", d); at != "." {
			deps[filepath.Clean(d)] = []string{filepath.Clean(d)}
		}
	}
	for _, p := range pkgs {
		dirs, err := line("go", "list", "-deps", "-test", "-f", "{{if not .Standard}}{{.Dir}}{{end}}", p)
		own, err2 := line("go", "list", "-f", "{{.Dir}}", p)
		if err := errors.Join(err, err2); err != nil {
			return nil, err
		}
		below := func(dir string) string { rel, _ := filepath.Rel(top, dir); return rel }
		for _, d := range dirs {
			deps[below(own[0])] = append(deps[below(own[0])], below(d))
		}
	}
	return touched(all, old, changed, deps), nil
}

// judge is what a run of tests says of the fault that is planted.
func judge(out string, code int, err error) (result string, _ error) {
	switch {
	case err != nil:
		return "", err
	case strings.Contains(out, "no space left on device"):
		return "", errors.New("NOT JUDGED: the disk is full")
	case strings.Contains(out, "[build failed]") || strings.Contains(out, "[setup failed]"):
		return "", errors.New("it does not build:\n" + out)
	case strings.Contains(out, "panic: test timed out"):
		return "", errors.New("NOT JUDGED: its tests did not end in " + limit)
	case code == 0:
		return "survived", nil
	case !strings.Contains(out, "--- FAIL") && !strings.Contains(out, "panic:"):
		return "", errors.New("the tests failed, and no test did:\n" + out)
	case strings.Contains(out, "panic:"):
		return "caught by a panic", nil
	}
	return "caught", nil
}

// plant tells what the tests say of f, and by which. ask is the test to run first, "" where none is known. early: a run ends at its first error.
func plant(clean, dir string, f fault, ask string, early bool) (diff, result, by string, err error) {
	out, code := "", 0
	if ask != "" {
		one := f
		one.tests = "^" + ask + "$"
		if diff, out, code, err = try(clean, dir, one, early); diff == "" {
			return "", "", "", err
		}
		if result, _ = judge(out, code, err); result == "survived" {
			result = "" // nor is anything else that it says a verdict
		}
	}
	if result == "" {
		diff, out, code, err = try(clean, dir, f, early)
		if result, err = judge(out, code, err); err != nil {
			return diff, "", "", err
		}
	}
	if result == "caught" && f.same != "" { // which test, and why: it may be one that fails by itself now and then
		diff += "\n" + out
	}
	return diff, result, first(out), nil
}

// try puts f into the copy in dir, which is as clean before, sees by diff that it is there, runs its tests and takes it out again. No diff: it was
// not there, and nothing ran.
func try(clean, dir string, f fault, early bool) (diff, out string, code int, err error) {
	if err := fresh(clean, dir); err != nil {
		return "", "", 0, err
	}
	path := filepath.Join(dir, f.file)
	src, err := os.ReadFile(path)
	if err != nil {
		return "", "", 0, err
	}
	at := f.at
	if at < 0 {
		if n := bytes.Count(src, []byte(f.old)); n != 1 {
			return "", "", 0, fmt.Errorf("what is to be taken out is there %d times", n)
		}
		at = bytes.Index(src, []byte(f.old))
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", "", 0, err
	}
	sick := string(src[:at]) + f.new + string(src[at+len(f.old):])
	if f.at >= 0 {
		sick += "\nvar os_never string\n"
	}
	was := path + ".was"
	if err := os.WriteFile(was, src, 0o644); err != nil {
		return "", "", 0, err
	}
	if err := os.WriteFile(path, []byte(sick), st.Mode()); err != nil {
		return "", "", 0, err
	}
	defer func() { err = errors.Join(err, os.Remove(was), os.WriteFile(path, src, st.Mode())) }()
	diff, code, err = sh(dir, dir, "diff", "-u", was, path)
	if err != nil {
		return "", "", 0, err
	}
	if code != 1 || !strings.Contains(diff, "\n-") && !strings.Contains(diff, "\n+") {
		return "", "", 0, errors.New("diff does not show it")
	}
	out, _, code, err = test(dir, f, limit, early)
	return diff, out, code, err
}

// copyTo makes a copy of the repository's files, as a repository of its own.
func copyTo(dir string) error {
	out, err := exec.Command("git", "ls-files", "-z", "-co", "--exclude-standard").Output()
	if err != nil {
		return err
	}
	for f := range strings.SplitSeq(strings.Trim(string(out), "\x00"), "\x00") {
		st, err := os.Stat(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		to := filepath.Join(dir, f)
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, b, st.Mode())); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "trunk"}, {"add", "."}} {
		if out, code, err := sh(dir, dir, "git", args...); err != nil || code != 0 {
			return fmt.Errorf("git %v: %v\n%s", args, err, out)
		}
	}
	return nil
}

func run(args []string, to io.Writer) error {
	flags := flag.NewFlagSet("faults", flag.ContinueOnError)
	verbose := flags.Bool("v", false, "print each fault's diff")
	recent := flags.Bool("since", false, "only what differs from trunk may touch")
	part := flags.String("part", "1/1", "K/N: every Nth fault, from the Kth on")
	whole := flags.Bool("all", false, "all of a fault's tests, each to its end, whatever is remembered")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var k, n int
	if _, err := fmt.Sscanf(*part, "%d/%d", &k, &n); err != nil || k < 1 || k > n {
		return fmt.Errorf("-part %s: K/N, K from 1 to N", *part)
	}
	all, err := read(flags.Arg(0))
	if err != nil {
		return err
	}
	before := len(all)
	if *recent {
		if all, err = since(flags.Arg(0), all); err != nil {
			return err
		}
	}
	if left := before - len(all); left > 0 {
		fmt.Fprintf(to, "faults: %d of %d LEFT OUT: nothing that they or their tests are built from differs from trunk; without -since all are planted\n", left, before)
		if len(all) == 0 {
			return nil
		}
	}
	if want := flags.Arg(1); want != "" {
		all = slices.DeleteFunc(all, func(f fault) bool { return !strings.Contains(f.name(), want) })
	}
	at, left := 0, len(all)
	all = slices.DeleteFunc(all, func(fault) bool { at++; return (at-1)%n != k-1 })
	if len(all) == 0 && *recent && left > 0 { // a small change has fewer than there are parts
		fmt.Fprintf(to, "faults: none of the %d left is in part %s\n", left, *part)
		return nil
	}
	if len(all) == 0 {
		return errors.New("no fault to plant")
	}
	file, err := where()
	if err != nil {
		return err
	}
	known, err := remembered(file)
	if err != nil {
		return err
	}
	sweep(os.TempDir())
	top, err := place(os.TempDir())
	if err != nil {
		return err
	}
	defer remove(top)
	defer onSignal(func() { stopAll(); remove(top) })()
	warm := filepath.Join(top, "warm")
	if err := os.Mkdir(warm, 0o755); err != nil {
		return err
	}
	if begun != "" {
		if err := linked(begun, warm); err != nil {
			return err
		}
	}

	jobs := make(chan func(dir string))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	wrong := func(err error) { // told at once: the whole may take an hour
		fmt.Fprintln(to, err)
		errs = append(errs, err)
	}
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		wrong(err)
	}
	clean := filepath.Join(top, "clean")
	if err := copyTo(clean); err != nil {
		return err
	}
	for i := range workers {
		dir := filepath.Join(top, fmt.Sprint(i))
		if err := errors.Join(copied(clean, dir), os.Symlink(warm, cacheOf(dir))); err != nil {
			return err
		}
		wg.Go(func() {
			for job := range jobs {
				job(dir)
			}
		})
	}
	// each package, by all the tests that a fault of it wants
	want := map[string][]string{}
	for _, f := range all {
		if !slices.Contains(want[f.pkg], f.tests) {
			want[f.pkg] = append(want[f.pkg], f.tests)
		}
	}
	// built once for all, before each builds the same beside the others; what does not build is told below
	sh(filepath.Join(top, "0"), filepath.Join(top, "0"), "go", append([]string{"test", "-count=1", "-p", fmt.Sprint(workers), "-vet=off", "-ldflags=-s -w", "-run", "^$"}, slices.DeleteFunc(slices.Sorted(maps.Keys(want)), func(p string) bool { at, _ := module(".", p); return at != "." })...)...)
	// the tests that caught them the last time, each seen to pass by itself first
	ask := map[string][]string{}
	if !*whole {
		for _, f := range all {
			if t := known.of(f); t != "" && !slices.Contains(ask[f.pkg], t) {
				ask[f.pkg] = append(ask[f.pkg], t)
			}
		}
	}
	good := map[string]bool{}
	var green sync.WaitGroup
	for pkg, tests := range want {
		green.Add(1)
		jobs <- func(dir string) {
			defer green.Done()
			if err := listed(dir, pkg, tests...); err != nil {
				fail(err)
			}
		}
		for part := range slices.Chunk(tests, 1+len(tests)/workers) {
			f := fault{pkg: pkg, tests: strings.Join(part, "|")}
			if slices.Contains(tests, "") { // all of the package's
				f.tests = ""
			}
			green.Add(1)
			jobs <- func(dir string) {
				defer green.Done()
				out, said, code, err := test(dir, f, "30m", false)
				if err != nil || code != 0 {
					fail(fmt.Errorf("without a fault, %s %s: %v\n%s", pkg, f.tests, err, out))
				} else if said != "" { // nothing that it says could be believed
					fail(fmt.Errorf("without a fault, %s: %s says an error, and passes", pkg, said))
				}
			}
			if f.tests == "" {
				break
			}
		}
	}
	if green.Wait(); len(errs) == 0 {
		for pkg, names := range ask {
			for part := range slices.Chunk(names, 1+len(names)/workers) {
				green.Add(1)
				jobs <- func(dir string) {
					defer green.Done()
					can, err := alone(dir, pkg, part)
					if err != nil {
						fail(err)
					}
					mu.Lock()
					defer mu.Unlock()
					for _, t := range can {
						good[pkg+" "+t] = true
					}
				}
			}
		}
	}
	if green.Wait(); len(errs) > 0 {
		close(jobs)
		wg.Wait()
		return errors.New("nothing was planted: the tests have to pass without a fault first")
	}
	size, err := sizeOf(warm)
	for i := range workers {
		err = errors.Join(err, renew(warm, filepath.Join(top, fmt.Sprint(i))))
	}
	if err != nil {
		close(jobs)
		wg.Wait()
		return err
	}
	caught, same, hits := 0, 0, 0
	for _, f := range all {
		jobs <- func(dir string) {
			first := known.of(f) // and seen to pass with the others: one of the fault's own TESTS
			if !good[f.pkg+" "+first] || !among(first, f.tests) {
				first = ""
			}
			diff, result, by, err := plant(clean, dir, f, first, !*whole)
			if err2 := bound(warm, dir, size+most); err2 != nil {
				err = errors.Join(err, err2)
			}
			mu.Lock()
			defer mu.Unlock()
			if result == "caught by a panic" { // it counts, and is named: a test that says what is wrong is better
				fmt.Fprintf(to, "%s: %s\n", result, f.name())
				result = "caught"
			}
			if *verbose {
				fmt.Fprintf(to, "%s: %s (%s)\n%s\n", result, f.name(), by, diff)
			}
			if err == nil && result == "caught" && f.same == "" {
				err = known.note(f, by)
			}
			if first != "" && by == first {
				hits++
			}
			switch {
			case err != nil:
				wrong(fmt.Errorf("NOT PLANTED %s: %w", f.name(), err))
			case result == "caught" && f.same != "":
				wrong(fmt.Errorf("NOT EQUIVALENT, a test sees it: %s\n%s", f.name(), diff))
			case result == "caught":
				caught++
			case f.same != "":
				same++
				fmt.Fprintf(to, "equivalent: %s\n    %s\n", f.name(), f.same)
			default:
				wrong(fmt.Errorf("SURVIVED %s", f.name()))
			}
		}
	}
	close(jobs)
	wg.Wait()
	fmt.Fprintf(to, "faults: %d planted, %d caught, %d equivalent, %d wrong; %d by the test that was asked first, the others by all of theirs\n", len(all), caught, same, len(errs), hits)
	if len(errs) > 0 {
		return errors.New("not every fault is seen")
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
