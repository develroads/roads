package public

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// Built is a public repository that begins with one commit.
type Built struct {
	From   string   `json:"from"`   // the private repository's commit
	Commit string   `json:"commit"` // the public one
	Tree   string   `json:"tree"`
	Author string   `json:"author"`
	Date   string   `json:"date"`
	Files  int      `json:"files"`
	Left   []string `json:"-"` // what stays private
	Kept   int      `json:"kept_private"`
	Done   bool     `json:"done"`
}

// Order is what to build.
type Order struct {
	From    string // a commit of the private repository
	Dir     string // where to: not there, or empty, and in no repository
	Date    time.Time
	Message string
}

// Build makes a new repository in o.Dir with one commit: the files of o.From without what stays private, by the public address. The same
// order gives the same commit. No object of the private repository but the files' contents goes there.
func (r Repo) Build(o Order) (b Built, ps Problems) {
	k := r.begin(&ps, true)
	if k == nil {
		return b, ps
	}
	defer func() { k.hide(ps) }()
	if k.private != "" {
		ps.tell("run it in the private repository", "this is a public repository already")
	}
	if dirty, err := k.at.run("status", "--porcelain", "--untracked-files=normal"); !ps.failed(err, "git status") && dirty != "" {
		ps.tell("commit it, or take it away", "the checkout has %d files that are not committed: what is built is a commit, and not what stands here", 1+strings.Count(dirty, "\n"))
	}
	if k.lists.author == "" {
		ps.tell("write Name <address> in its first line", "%s does not say whose name the public commit has", addressesFile)
	} else if _, a := addressOf(k.lists.author); !k.lists.public(a) {
		ps.tell("take GitHub's no-reply address: Settings, Emails", "the address of the public commit is one of the private repository's commits")
	}
	for _, p := range second(grammar.Commit([]byte(o.Message+"\n"), grammar.Rules{Scopes: r.Conf.Scopes})) {
		ps.tell(p.Fix, "the message: %s", p.What)
	}
	dir := outside(&ps, o.Dir)
	var files []entry
	var err error
	if b.From, err = k.at.commit(o.From); !ps.failed(err, "git log") {
		if files, err = k.at.tree(b.From); ps.failed(err, "git fsck") {
			return b, ps
		}
		left, ok := k.excluded(&ps, k.at, files)
		if ok {
			files = slices.DeleteFunc(files, func(f entry) bool {
				if left[f.file] {
					b.Left = append(b.Left, f.file)
				}
				return left[f.file]
			})
			b.Kept, b.Files = len(b.Left), len(files)
			for _, f := range files {
				if f.mode != "100644" && f.mode != "100755" {
					ps.tell("put a file there, or name it in "+ExcludeFile, "%s is no plain file: a link of the file system, or a submodule", f.file)
				} else if !filepath.IsLocal(f.file) || slices.ContainsFunc(strings.Split(f.file, "/"), func(p string) bool { return strings.EqualFold(p, ".git") }) {
					ps.tell("git fsck", "a path that leaves the checkout")
				}
			}
			if len(files) == 0 {
				ps.tell("mend "+ExcludeFile, "nothing is left to be public")
			}
		}
	}
	if len(ps) > 0 {
		return b, ps
	}
	b.Author, b.Date = k.lists.author, o.Date.UTC().Format(time.RFC3339)
	if err := k.make(o, dir, files, &b); err != nil {
		ps.failed(errors.Join(err, os.RemoveAll(dir)), "mend that and run it again: what it had begun is taken away again")
		return b, ps
	}
	b.Done = true
	return b, ps
}

func second[A, B any](_ A, b B) B { return b }

// outside wants a directory that is empty or not there, and in no repository.
func outside(ps *Problems, dir string) string {
	const fix = "a new directory, outside every repository"
	at, err := filepath.Abs(dir)
	if ps.failed(err, fix) {
		return ""
	}
	at = real(at)
	st, err := os.Stat(at) // first: of a file Windows says that there is no such directory
	if has, err2 := os.ReadDir(at); err2 == nil && len(has) > 0 {
		ps.tell(fix, "the directory is not empty")
	} else if err2 != nil && (err == nil && !st.IsDir() || !errors.Is(err2, os.ErrNotExist)) {
		ps.tell(fix, "there is something with the directory's name, and it is none")
	}
	up := filepath.Dir(at)
	if st, err := os.Stat(up); err != nil || !st.IsDir() {
		ps.tell("make it first", "the directory that is to hold it is not there")
		return at
	}
	if _, err := repo(up).run("rev-parse", "--git-dir"); err == nil {
		ps.tell(fix, "the directory is inside a repository")
	}
	return at
}

// make writes the repository.
func (k *look) make(o Order, dir string, files []entry, b *Built) error {
	format, err := k.at.run("rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	to := repo(dir)
	if _, err := to.run("init", "-q", "--template=", "--object-format="+format, "-b", git.Trunk); err != nil {
		return err
	}
	who, mail := addressOf(b.Author)
	for _, kv := range [][2]string{{"user.name", who}, {"user.email", mail}, {privateKey, k.r.Root}} {
		if _, err := to.run("config", "--local", kv[0], kv[1]); err != nil {
			return err
		}
	}
	// git reads the whole commit as one stream: no checkout, no index and no filter comes between.
	var in bytes.Buffer
	in.WriteString("feature done\n")
	hashes := make([]string, len(files))
	for i, f := range files {
		hashes[i] = f.object
	}
	if err := k.at.objects(hashes, func(i int, ob object) error {
		if ob.tooBig {
			return fmt.Errorf("%s is larger than is read", files[i].file)
		}
		fmt.Fprintf(&in, "blob\nmark :%d\ndata %d\n", i+1, len(ob.b))
		in.Write(ob.b)
		return in.WriteByte('\n')
	}); err != nil {
		return err
	}
	by := fmt.Sprintf("%s %d +0000", b.Author, o.Date.Unix())
	message := strings.TrimSpace(o.Message) + "\n"
	fmt.Fprintf(&in, "commit refs/heads/%s\nauthor %s\ncommitter %s\ndata %d\n%s", git.Trunk, by, by, len(message), message)
	for i, f := range files {
		fmt.Fprintf(&in, "M %s :%d %s\n", f.mode, i+1, quoted(f.file))
	}
	in.WriteString("\ndone\n")
	if _, err := to.raw(&in, "-c", "core.ignoreCase=false", "fast-import", "--quiet", "--done", "--date-format=raw"); err != nil {
		return err
	}
	if _, err := to.run("reset", "-q", "--hard", "refs/heads/"+git.Trunk); err != nil {
		return err
	}
	if b.Commit, err = to.commit("refs/heads/" + git.Trunk); err != nil {
		return err
	}
	if b.Tree, err = to.run("rev-parse", b.Commit+"^{tree}"); err != nil {
		return err
	}
	made, err := to.tree(b.Commit)
	if err != nil {
		return err
	}
	same := func(a, b entry) bool { return a.file == b.file && a.mode == b.mode && a.object == b.object }
	if !slices.EqualFunc(made, files, same) {
		return errors.New("what was built is not what was to be built")
	}
	return nil
}

// quoted is a path as git's fast-import reads it.
func quoted(p string) string {
	b := []byte{'"'}
	for _, c := range []byte(p) {
		if c < ' ' || c == '"' || c == '\\' || c >= 0x7f {
			b = append(b, '\\', '0'+c>>6, '0'+c>>3&7, '0'+c&7)
		} else {
			b = append(b, c)
		}
	}
	return string(append(b, '"'))
}

// ParseDate reads a day, or a moment as RFC 3339 writes it.
func ParseDate(s string) (time.Time, error) {
	for _, form := range []string{time.DateOnly, time.RFC3339} {
		if t, err := time.Parse(form, s); err == nil && t.Unix() > 0 {
			return t, nil
		}
	}
	return time.Time{}, errors.New(strconv.Quote(s) + " is neither a day, 2026-12-24, nor a moment, 2026-12-24T10:00:00Z")
}
