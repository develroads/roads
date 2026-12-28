package public

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/develroads/roads/internal/git"
)

// repo is a repository, asked by git. A hook runs with git's variables set for its own repository, which would lead every question there:
// they are taken out. What replaces an object, or cuts the history, is not seen either: it does not go with a push.
type repo string

func (r repo) cmd(args ...string) *exec.Cmd {
	// no hook runs, and no watcher of files: they are programs that somebody else's settings name
	cmd := exec.Command("git", append([]string{"-C", string(r), "-c", "advice.graftFileDeprecated=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = append(git.Unled(os.Environ()), "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// raw is what git printed, given in.
func (r repo) raw(in io.Reader, args ...string) (string, error) {
	cmd := r.cmd(args...)
	cmd.Stdin = in
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if said := strings.TrimSpace(errOut.String()); said != "" {
			err = errors.New(said)
		}
		for args[0] == "-c" {
			args = args[2:]
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.String(), nil
}

func (r repo) run(args ...string) (string, error) {
	out, err := r.raw(nil, args...)
	return strings.TrimSpace(out), err
}

// lines is what git printed, by lines; no line is none.
func (r repo) lines(args ...string) ([]string, error) {
	out, err := r.run(args...)
	if out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), err
}

// commit is the whole hash of what rev names.
func (r repo) commit(rev string) (string, error) {
	h, err := r.run("rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", errors.New("there is no such commit here")
	}
	return h, nil
}

// entry is a file as a tree has it.
type entry struct {
	commit, mode, object, file string
}

// tree are the files of a commit.
func (r repo) tree(commit string) (all []entry, err error) {
	out, err := r.raw(nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	for e := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if e == "" {
			continue
		}
		meta, file, ok := strings.Cut(e, "\t")
		w := strings.Fields(meta)
		if !ok || len(w) != 3 {
			return nil, errors.New("git ls-tree: its answer is not understood")
		}
		all = append(all, entry{commit, w[0], w[2], file})
	}
	return all, nil
}

// tags are the repository's: their objects, and with the mode "name" those that are a name and no more. A tag of a tag brings that one too.
func (r repo) tags(which ...string) (all []entry, err error) {
	out, err := r.lines(append([]string{"for-each-ref", "--format=%(objectname) %(objecttype) %(refname:strip=2)", "refs/tags"}, which...)...)
	if err != nil {
		return nil, err
	}
	for _, l := range out {
		w := strings.SplitN(l, " ", 3)
		t := entry{object: w[0], file: "tag " + w[2]}
		if w[1] != "tag" {
			t.mode = "name"
			all = append(all, t)
			continue
		}
		for kind := "tag"; kind == "tag"; {
			all = append(all, t)
			raw, err := r.run("cat-file", "tag", t.object)
			if err != nil {
				return nil, err
			}
			kind = ""
			headers(raw, func(k, v string) {
				switch k {
				case "object":
					t.object = v
				case "type":
					kind = v
				}
			})
		}
	}
	return all, nil
}

// changed are the files that commits bring, each content of each name once, with the first commit that has it.
func (r repo) changed(commits []string) (all []entry, err error) {
	out, err := r.raw(strings.NewReader(strings.Join(commits, "\n")+"\n"), "diff-tree", "--stdin", "--root", "-r", "-m", "-z", "--diff-filter=d", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	seen := map[entry]bool{}
	commit := ""
	part := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(part); i++ {
		p := part[i]
		if p == "" && len(part) == 1 {
			break
		}
		// "<hash>" or, of a merge, "<hash> (from <parent>)" begins a commit
		if !strings.HasPrefix(p, ":") {
			commit, _, _ = strings.Cut(strings.TrimSpace(p), " ")
			continue
		}
		w := strings.Fields(p)
		if i++; len(w) != 5 || i == len(part) || commit == "" {
			return nil, errors.New("git diff-tree: its answer is not understood")
		}
		e := entry{"", w[1], w[3], part[i]}
		if !seen[e] {
			seen[e] = true
			e.commit = commit
			all = append(all, e)
		}
	}
	return all, nil
}

// object is one that git gave: its bytes, or tooBig where there are more than are read.
type object struct {
	kind   string
	b      []byte
	tooBig bool
}

// objects gives the objects of hashes, in their order, one after the other.
func (r repo) objects(hashes []string, each func(i int, o object) error) error {
	if len(hashes) == 0 {
		return nil
	}
	cmd := r.cmd("cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(hashes, "\n") + "\n")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	in := bufio.NewReaderSize(out, 1<<16)
	err = func() error {
		for i, h := range hashes {
			head, err := in.ReadString('\n')
			w := strings.Fields(head)
			if err != nil || len(w) != 3 || w[0] != h {
				return fmt.Errorf("git cat-file: %.12s cannot be read", h)
			}
			n, err := strconv.ParseInt(w[2], 10, 64)
			if err != nil || n < 0 {
				return fmt.Errorf("git cat-file: %.12s has no size", h)
			}
			o := object{kind: w[1], tooBig: n > maxFile}
			if o.tooBig {
				_, err = io.CopyN(io.Discard, in, n)
			} else {
				o.b = make([]byte, n)
				_, err = io.ReadFull(in, o.b)
			}
			if err == nil {
				_, err = in.Discard(1)
			}
			if err != nil {
				return fmt.Errorf("git cat-file: %.12s ends early", h)
			}
			if err := each(i, o); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	return cmd.Wait()
}

// person is who an author's, committer's or tagger's line of an object names: "Name <address> 1700000000 +0000".
func person(l string) (name, address string, ok bool) {
	from, to := strings.LastIndexByte(l, '<'), strings.LastIndexByte(l, '>')
	if from < 0 || to < from {
		return "", "", false
	}
	return strings.TrimSpace(l[:from]), l[from+1 : to], true
}

// headers gives the first line of each header of a commit or a tag.
func headers(raw string, each func(key, value string)) {
	head, _, _ := strings.Cut(raw, "\n\n")
	for l := range strings.SplitSeq(head, "\n") {
		if k, v, ok := strings.Cut(l, " "); ok && k != "" {
			each(k, v)
		}
	}
}
