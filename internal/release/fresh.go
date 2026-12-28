package release

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/develroads/iskra/term"

	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/git"
)

// noReplace: a commit is what its hash says, whatever git replace has put in its place.
const noReplace = "GIT_NO_REPLACE_OBJECTS=1"

// patience is how long any one program but a gate may take: a proxy, a key or GitHub that never answers does not hold a release for ever.
var patience = 10 * time.Minute

// command is a program run in dir. env is all it finds set; nil: what this process has. What it prints on stderr is in the error.
func command(dir string, env []string, in string, name string, args ...string) (string, error) {
	return holding(nil, dir, env, in, name, args...)
}

// holding is command, where the program holds a landing's turn as well: it may outlive this process.
func holding(turn *os.File, dir string, env []string, in string, name string, args ...string) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), patience)
	defer stop()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdin, cmd.WaitDelay = dir, strings.NewReader(in), 5*time.Second
	if env == nil {
		env = cmd.Environ()
	}
	cmd.Env = append(env[:len(env):len(env)], noReplace, "GIT_OPTIONAL_LOCKS=0", "PWD="+dir) // who only looks locks nobody out
	if turn != nil {
		hold(cmd, turn)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil { // it is done, and has left one behind that goes on, as git does with its housekeeping
		err = nil
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer in %s: %w", patience, err)
	}
	if err != nil {
		said := strings.TrimSpace(errOut.String() + "\n" + out.String())
		err = fmt.Errorf("%s %s: %w\n%s", filepath.Base(name), args[0], err, said)
	}
	return out.String(), err
}

// passed on to a gate: where things are, and how many cores there are. The rest of this shell stays out.
var passedOn = []string{"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "GOMAXPROCS",
	"USERPROFILE", "APPDATA", "LOCALAPPDATA", "SYSTEMROOT", "TEMP", "TMP", "PATHEXT", "COMSPEC"}

// asked of Go, and passed on: where it keeps things, whom it asks, and which names it keeps from them. go.sum holds what comes of it.
var goPlaces = []string{"GOPATH", "GOMODCACHE", "GOCACHE", "GOPROXY", "GOSUMDB", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOINSECURE"}

// plain is all that a gate, a tool or a program finds set: no setting of this shell, of git or of Go changes what it says.
func plain() (env []string) {
	for _, k := range passedOn {
		if v, set := os.LookupEnv(k); set {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "GOENV=off", "GOWORK=off", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", noReplace)
}

// env is plain, and Go's places of this machine.
func (r Repo) env() ([]string, error) {
	out, err := command(r.Root, nil, "", "go", append([]string{"env"}, goPlaces...)...)
	env := append(plain(), ways()...)
	for i, v := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if i < len(goPlaces) {
			env = append(env, goPlaces[i]+"="+v)
		}
	}
	return env, err
}

// clone is where this repository's refs, its origin and roads' memory are: git's own directory, the same for every worktree.
func (r Repo) clone() (string, error) {
	if r.git != "" {
		return r.git, nil
	}
	return git.Run(r.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// fresh is the last commit, as at has it.
func (r Repo) fresh() (s Repo, done func(), err error) {
	head, err := git.Run(r.Root, "rev-parse", "HEAD")
	if err != nil {
		return s, func() {}, err
	}
	return r.at(head)
}

// at is a commit in a clone made for this alone: nothing lies there that is not committed, git has no settings there, and what it
// was told to overlook here it does not know of. Its settings are the commit's.
func (r Repo) at(commit string) (s Repo, done func(), err error) {
	done = func() {}
	common, err := r.clone()
	dir, err2 := os.MkdirTemp("", "roads")
	if err := errors.Join(err, err2); err != nil {
		return s, done, err
	}
	done = func() { os.RemoveAll(dir) }
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return s, done, err
	}
	s = Repo{Root: filepath.Join(dir, filepath.Base(r.Conf.Module)), Say: r.Say, Public: r.Public, git: common}
	// Nothing in it names the repository that it is of: no remote, no alternates, no log of where it came from. A gate that pushes, or that keeps
	// something beside git's files, does it here. A file that another git takes away meanwhile ends a clone: it is made again then.
	for range 3 {
		if _, err = command(dir, plain(), "", "git", "clone", "-q", "--no-checkout", "-c", "core.logAllRefUpdates=false", "--", common, s.Root); err == nil {
			break
		}
		os.RemoveAll(s.Root)
	}
	if _, err2 := os.Lstat(filepath.Join(common, "shallow")); err == nil && err2 == nil { // of a clone that is cut off, git copies only what a branch or tag has
		_, err = command(s.Root, plain(), "", "git", "-c", "protocol.version=2", "fetch", "-q", "--no-tags", "--no-write-fetch-head", "--update-shallow", "origin", commit)
	}
	for _, do := range [][]string{{"remote", "remove", "origin"}, {"checkout", "-q", "--detach", commit + "^{commit}"}} {
		if err == nil {
			_, err = command(s.Root, plain(), "", "git", do...)
		}
	}
	if err == nil {
		_, s.Conf, err = config.Load(s.Root)
	}
	return s, done, err
}

// changed is what differs from the last commit, ignored files aside.
func (r Repo) changed(env []string) (string, error) {
	out, err := command(r.Root, env, "", "git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
	return strings.TrimRight(out, "\n"), err
}

// sweep takes away what a gate has left that git ignores: the next one does not find it.
func (r Repo) sweep() error {
	_, err := command(r.Root, plain(), "", "git", "clean", "-ffdxq")
	return err
}

var userRE = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s]*@`)

// hush takes out what stands before the @ of an address: it may be a token.
func hush(s string) string { return userRE.ReplaceAllString(s, "$1***@") }

// line is a line of our own: nothing in it moves a terminal's cursor.
func (r Repo) line(format string, a ...any) {
	fmt.Fprintln(r.Say, string(term.AppendSafeString(nil, hush(fmt.Sprintf(format, a...)), term.Tab)))
}

// hushed prints a gate's own words, a line at a time: a token may come in two pieces.
type hushed struct {
	to   io.Writer
	rest []byte
	full bool // it said that the disk is
	lost bool // it asked for the remote that the clone does not have
}

// noSpace is what a program says that found the disk full, whatever its exit code is then: a script may pass over it.
var noSpace = regexp.MustCompile(`(?i)no space left on device|not enough space on the disk`)

// noOrigin is what git says where a remote is asked for in a clone that has none.
var noOrigin = regexp.MustCompile(`'origin' does not appear to be a git repository|No such remote:? '?origin'?|No configured push destination`)

// longest is as much of a line as is waited for.
const longest = 1 << 20

func (h *hushed) Write(b []byte) (int, error) {
	h.rest = append(h.rest, b...)
	h.full = h.full || noSpace.Match(h.rest)
	h.lost = h.lost || noOrigin.Match(h.rest)
	if i := bytes.LastIndexAny(h.rest, "\r\n"); i >= 0 {
		io.WriteString(h.to, hush(string(h.rest[:i+1])))
		h.rest = append(h.rest[:0], h.rest[i+1:]...)
	} else if len(h.rest) > longest {
		h.end()
	}
	return len(b), nil
}

func (h *hushed) end() {
	io.WriteString(h.to, hush(string(h.rest)))
	h.rest = h.rest[:0]
}
