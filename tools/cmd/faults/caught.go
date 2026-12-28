package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// memory is which test caught each fault the last time, in git's own directory, for every worktree of this clone. It says which test to ask first, and
// nothing else: caught is what a test says now, and what no test says anything of has had its whole group asked.
//
// It has a line for each, "<the fault's hash> <the test>", and the last one of a fault holds.
type memory struct {
	file string // "": nothing is remembered
	mu   sync.Mutex
	by   map[string]string
}

// key is a fault wherever it stands in its file.
func (f fault) key() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q %q", f.file, f.pkg, f.tests, f.old, f.new)))[:32]
}

var rememberedRE = regexp.MustCompile(`^([0-9a-f]{32}) ((?:Test|Fuzz)[\pL\pN_]*)$`)

// remembered reads it, and writes it anew where it has lines that hold no more.
func remembered(file string) (*memory, error) {
	m := &memory{file: file, by: map[string]string{}}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return m, os.MkdirAll(filepath.Dir(file), 0o755)
	}
	n := 0
	for l := range strings.Lines(string(b)) {
		n++
		if w := rememberedRE.FindStringSubmatch(strings.TrimSuffix(l, "\n")); w != nil {
			m.by[w[1]] = w[2]
		}
	}
	if err == nil && n > len(m.by) {
		var all []string
		for k, t := range m.by {
			all = append(all, k+" "+t+"\n")
		}
		slices.Sort(all)
		more := fmt.Sprintf("%s.%d", file, os.Getpid())
		err = errors.Join(os.WriteFile(more, []byte(strings.Join(all, "")), 0o644), os.Rename(more, file))
	}
	return m, err
}

func (m *memory) of(f fault) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.by[f.key()]
}

// note is told at once, a line in one write: a run that is stopped keeps what it has learnt, and two at a time do not mix.
func (m *memory) note(f fault, test string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.file == "" || test == "" || m.by[f.key()] == test {
		return nil
	}
	m.by[f.key()] = test
	to, err := os.OpenFile(m.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(to, "%s %s\n", f.key(), test)
	return errors.Join(err, to.Close())
}

// where is the memory of the repository that the tool runs in.
func where() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	return filepath.Join(strings.TrimSuffix(string(out), "\n"), "faults", "caught"), nil
}

// among is whether a test of that name is one of those that tests says: they alone are seen to pass without a fault.
func among(name, tests string) bool {
	return tests == "" || slices.ContainsFunc(parted(tests), func(t string) bool {
		top, _, sub := strings.Cut(t, "/")
		re, err := regexp.Compile(top)
		return !sub && err == nil && re.MatchString(name) // one part of a test is not the test
	})
}

// alone gives those of names, tests of pkg, that pass by themselves in dir, where no fault is: one that needs another before it fails alone whatever is
// planted, and would call every fault caught.
func alone(dir, pkg string, names []string) (good []string, err error) {
	at, pkg := module(dir, pkg)
	bin := dir + ".alone.test" // beside the copy, not in it: a test may look at all that is there
	defer os.Remove(bin)
	out, code, err := sh(dir, at, "go", "test", "-c", "-vet=off", "-ldflags=-s -w", "-o", bin, pkg)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("%s: its tests cannot be built: %v\n%s", pkg, err, out)
	}
	for _, name := range names {
		out, code, err := sh(dir, filepath.Join(at, pkg), bin, "-test.count=1", "-test.timeout="+limit, "-test.v", "-test.run=^"+name+"$")
		if err != nil {
			return nil, err
		}
		if code == 0 && strings.Contains(out, "\n--- PASS: "+name+" ") {
			good = append(good, name)
		}
	}
	return good, nil
}

var failedRE = regexp.MustCompile(`(?m)^--- FAIL: ([^/\s]+)\S* \(`)

// first is the test that failed first, as go test tells it: the whole one, not its part.
func first(out string) string {
	if m := failedRE.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}
