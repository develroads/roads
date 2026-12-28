package public

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/develroads/roads/internal/text"
)

// Where the private lists are: a directory outside every repository that is looked at. Nothing of them is ever in a message of an error.
const (
	PlaceVar = "ROADS_PRIVATE"
	Place    = "~/.config/roads/private"

	namesFile     = "names.txt"
	addressesFile = "addresses.txt"
	acceptFile    = ".accept.txt" // after the repository's name
)

// Lists are what must not become public, and what may although it looks like it.
type Lists struct {
	names    names
	own      []string // lowercase: this machine's user, and the addresses of the private repository's commits
	allowed  []string // lowercase: addresses that may be public
	people   []string // lowercase: the names that stand with them; one of a single word with its address, for alone it is anybody's
	author   string   // who the clean commit is by, "Name <address>"; "" where the list names nobody
	accepted []accept
}

// accept is one line of the list of chance finds.
type accept struct {
	kind, file, what string // what is the content's hash for a kind of opaque
	n                int
}

// Names is how many private names are looked for.
func (l *Lists) Names() int { return len(l.names.all) }

// place is the directory of the lists. It says so with ~, never with whose home it is.
func place() (dir, said string, err error) {
	if dir = os.Getenv(PlaceVar); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", "", fmt.Errorf("%s is no absolute path", PlaceVar)
		}
		return dir, "$" + PlaceVar, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", errors.New("this user has no home directory, and " + PlaceVar + " is not set")
	}
	return filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(Place, "~/"))), Place, nil
}

// load reads the lists for the repository name, whose checkout is root.
func load(root, name string) (*Lists, error) {
	dir, said, err := place()
	if err != nil {
		return nil, err
	}
	if within(root, dir) {
		return nil, fmt.Errorf("%s is inside the repository: what is private would go with it", said)
	}
	read := func(file string) (string, error) {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			why := "cannot be read"
			if errors.Is(err, os.ErrNotExist) {
				why = "is missing"
			}
			return "", fmt.Errorf("%s/%s %s: without it nothing is looked for", said, file, why)
		}
		return string(b), nil
	}
	l := &Lists{}
	ns, err := read(namesFile)
	if err == nil {
		err = l.readNames(ns)
	}
	as, err2 := read(addressesFile)
	if err2 == nil {
		err2 = l.readAddresses(as)
	}
	var err3 error
	b, errA := os.ReadFile(filepath.Join(dir, name+acceptFile))
	if errA == nil {
		err3 = l.readAccepted(name+acceptFile, string(b))
	} else if !errors.Is(errA, os.ErrNotExist) {
		err3 = fmt.Errorf("%s/%s%s cannot be read", said, name, acceptFile)
	}
	if err = errors.Join(err, err2, err3); err == nil {
		err = proof(l)
	}
	return l, err
}

// proof is prove; a test has one that fails, since no name is known that would.
var proof = (*Lists).prove

// prove hides every name of the list in a few texts, and wants the scanner to find it there: a line that finds nothing is no line of a list,
// and would be taken for a clean repository.
func (l *Lists) prove() error {
	var errs []error
	for _, n := range l.names.all {
		in := "here " + n.said + " is"
		for _, form := range [][2]string{{"as it stands", in}, {"in capitals", strings.ToUpper(in)}, {"behind an escaped line's end", `"x\n` + n.said + `\n"`},
			{"in base64", base64.StdEncoding.EncodeToString([]byte(in))}, {"in hex", hex.EncodeToString([]byte(in))},
			{"in base64 of UTF-16", base64.StdEncoding.EncodeToString(utf16LE(in))}} {
			s := &scanner{l: l}
			s.begin("", "")
			s.text(form[1], "", 1, 0)
			if !slices.ContainsFunc(s.order, func(f *Finding) bool { return f.Kind == "name" && f.List == n.place() }) {
				errs = append(errs, fmt.Errorf("%s: planted in a text %s, it is not found: the line would look for nothing", n.place(), form[0]))
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (n *name) place() string { return namesFile + ":" + strconv.Itoa(n.line) }

func utf16LE(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// within is whether dir is root or below it, wherever links lead.
func within(root, dir string) bool {
	rel, err := filepath.Rel(real(root), real(dir))
	return err == nil && filepath.IsLocal(rel)
}

// real is p without links, as far as p exists.
func real(p string) string {
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	up := filepath.Dir(p)
	if up == p {
		return p
	}
	return filepath.Join(real(up), filepath.Base(p))
}

// entries are a list's lines with something in them, and their numbers. A list that is not plain text, or whose lines end in another way, is
// an error: a part of it would be read as something else, or not at all.
func entries(file, s string, each func(line int, l string)) error {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if i, _, found := text.Hidden(s); found {
		return fmt.Errorf("%s:%d: not plain UTF-8 with lines that end in a line feed: a character that nobody sees, or another encoding", file, 1+strings.Count(s[:i], "\n"))
	}
	n := 0
	for l := range strings.Lines(s) {
		n++
		if l = strings.TrimSpace(l); l != "" && l[0] != '#' {
			each(n, l)
		}
	}
	return nil
}

// nameRE is a line of names.txt.
var nameRE = regexp.MustCompile(`^([=!]?)([\pL\pN](?:[\pL\pN\pM._-]*[\pL\pN\pM])?)$`)

// readNames reads the names: one a line and nothing behind it, found in any spelling; =name is found only as a word of its own; !name says that
// a name was thought of and is no private one.
func (l *Lists) readNames(s string) error {
	var errs []error
	var f folded
	err := entries(namesFile, s, func(line int, e string) {
		m := nameRE.FindStringSubmatch(e)
		if m == nil {
			errs = append(errs, fmt.Errorf("%s:%d: a line is one name, letters and digits with - _ or . between them, and nothing behind it: this one would look for nothing",
				namesFile, line))
			return
		}
		if m[1] == "!" {
			return
		}
		f.fold(m[2], -1)
		if len(f.b) < 3 {
			errs = append(errs, fmt.Errorf("%s:%d: fewer than three letters would be found everywhere", namesFile, line))
			return
		}
		l.names.add(name{string(f.b), string(f.gap), m[1] == "=", line, m[2]})
	})
	if errs = append(errs, err); len(l.names.all) == 0 {
		errs = append(errs, errors.New(namesFile+" has no name in it: nothing would be looked for"))
	}
	return errors.Join(errs...)
}

var (
	addressRE = regexp.MustCompile(`^[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}$`)
	authorRE  = regexp.MustCompile(`^([^<>\pC]*[^<>\pC ]) <([^<>\s]+)>$`)
	noreplyRE = regexp.MustCompile(`[a-z0-9._+-]+@users\.noreply\.github\.com`)
)

// readAddresses reads the addresses that may be public, one a line, alone or as "Name <address>". The first of the second kind is who the
// clean commit is by.
func (l *Lists) readAddresses(s string) error {
	var errs []error
	err := entries(addressesFile, s, func(line int, e string) {
		a := e
		m := authorRE.FindStringSubmatch(e)
		if m != nil {
			a = m[2]
		}
		if a = strings.ToLower(a); !addressRE.MatchString(a) {
			errs = append(errs, fmt.Errorf("%s:%d: neither an address nor Name <address>", addressesFile, line))
			return
		}
		l.allowed = append(l.allowed, a)
		if m != nil {
			name := strings.ToLower(m[1])
			if !strings.Contains(name, " ") {
				name += " <" + a
			}
			l.people = append(l.people, name)
			if l.author == "" {
				l.author = e
			}
		}
	})
	if errs = append(errs, err); len(l.allowed) == 0 {
		errs = append(errs, errors.New(addressesFile+" has no address in it: none could be public"))
	}
	return errors.Join(errs...)
}

// opaque are the kinds of finds that say: nobody has read this. A person who has looked at one accepts its content, by the hash, and no other.
var opaque = []string{"unreadable", "archive", "compressed", "image", "too-big", "no-file"}

var hashRE = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// readAccepted reads the chance finds, as leaks shows them on a terminal: KIND FILE WHAT COUNT, a blank in WHAT written _ and COUNT exactly how
// often it is there; of a kind of opaque KIND FILE HASH. FILE is a pattern (path.Match), or a directory with its / at the end.
func (l *Lists) readAccepted(file, s string) error {
	var errs []error
	err := entries(file, s, func(line int, e string) {
		bad := func(why string) { errs = append(errs, fmt.Errorf("%s:%d: %s", file, line, why)) }
		w := strings.Fields(e)
		if _, known := kinds[w[0]]; !known {
			bad("there is no such kind of find")
			return
		}
		if slices.Contains(opaque, w[0]) {
			if len(w) != 3 || !hashRE.MatchString(w[2]) {
				bad("what nobody can read is accepted by its content, after a person has looked at it: KIND FILE HASH, the whole hash that leaks gives")
				return
			}
			w = append(w, "1")
		}
		if len(w) != 4 {
			bad("a line is KIND FILE WHAT COUNT")
			return
		}
		n, err := strconv.Atoi(w[3])
		if err != nil || n < 1 {
			bad("the count is a number: how often it is there")
		} else if _, err := path.Match(w[1], ""); err != nil {
			bad("the file is no pattern")
		} else {
			l.accepted = append(l.accepted, accept{w[0], w[1], w[2], n})
		}
	})
	return errors.Join(append(errs, err)...)
}

// accepts is whether a find is one of those that are known to be chance.
func (l *Lists) accepts(f *Finding) bool {
	for _, a := range l.accepted {
		if a.kind != f.Kind {
			continue
		}
		if f.Unread() {
			if a.what != f.Object {
				continue
			}
		} else if a.n != f.Count || a.what != f.what() {
			continue
		}
		if ok, _ := path.Match(a.file, f.File); ok || a.file == "*" || strings.HasSuffix(a.file, "/") && strings.HasPrefix(f.File, a.file) {
			return true
		}
	}
	return false
}

// isOwn is whether s, in lowercase, holds what names this machine's user.
func (l *Lists) isOwn(s string) bool {
	return slices.ContainsFunc(l.own, func(o string) bool { return strings.Contains(s, o) })
}

// published are the addresses that may be public, and the names they are listed with, in lowercase.
func (l *Lists) published() []string {
	return append(slices.DeleteFunc(slices.Clone(l.allowed), func(a string) bool { return !l.public(a) }), l.people...)
}

// public is whether an address may be: GitHub's no-reply ones, and those of the list that are not on the private repository's commits.
func (l *Lists) public(address string) bool {
	a := strings.ToLower(address)
	if m := noreplyRE.FindString(a); m != "" && m == a {
		return true
	}
	for _, ok := range l.allowed {
		if a == ok {
			return !slices.Contains(l.own, a)
		}
	}
	return false
}
