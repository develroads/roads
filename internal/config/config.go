// Package config reads roads.json, a repository's own settings (docs/roads-json.md). It is strict: a field nobody reads would be a
// rule somebody believes in.
package config

import (
	"bytes"
	_ "embed"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Source is this file: what roads remembers as passed was passed by these rules.
//
//go:embed config.go
var Source string

// Name is the file, at the repository's top.
const Name = "roads.json"

// Config is what a repository says of itself.
type Config struct {
	Module  string   // the Go module, "github.com/develroads/roads"
	Scopes  []string // what a commit and a branch may name
	Library []string // the paths whose change asks for a changeset; never empty: "." where the file says nothing
	Gates   []Gate   // what a release has to pass, in the file's order
	Land    []string // the names of those that a branch has to pass before it lands
	Program *Program // what a stranger runs of it; nil where the file names none
	NoPage  bool     // a release has no page on GitHub
}

// Gate is one thing a release has to pass. One of Command, Campaign and Record is set.
type Gate struct {
	Name     string
	Command  []string      // it runs, at the repository's top
	Campaign time.Duration // each fuzz target of the module runs for so long
	Record   string        // a file with a measurement of this code, made elsewhere
}

// Program is what a stranger builds, once the module is released.
type Program struct {
	Package string   // its directory in the module: "." or "examples/hello"
	Args    []string // what it is called with
	Prints  string   // a line it has to print
}

// Fault is one thing wrong with the file, and its line.
type Fault struct {
	Line int
	What string
}

func (f *Fault) Error() string { return fmt.Sprintf("%s:%d: %s", Name, f.Line, f.What) }

// ErrNone is that there is no roads.json.
var ErrNone = errors.New("no " + Name)

// Load finds roads.json in dir or above it, up to the repository's top, and reads it. root is where it stands.
func Load(dir string) (root string, c Config, err error) {
	at, err := filepath.Abs(dir)
	if err != nil {
		return "", c, err
	}
	for {
		b, err := os.ReadFile(filepath.Join(at, Name))
		if err == nil {
			c, err = Read(b)
			return at, c, err
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", c, err
		}
		_, noGit := os.Lstat(filepath.Join(at, ".git"))
		up := filepath.Dir(at)
		if noGit == nil || up == at {
			return "", c, fmt.Errorf("%w in %s", ErrNone, at)
		}
		at = up
	}
}

// The fields roads knows, of the file and of the objects in it.
var (
	fields        = []string{"module", "scopes", "library", "gates", "land", "program", "page"}
	gateFields    = []string{"name", "command", "campaign", "record"}
	programFields = []string{"package", "args", "prints"}
)

// Read reads the file's bytes. The error joins every *Fault, in the file's order.
func Read(b []byte) (Config, error) {
	r := reader{src: b, dec: jsontext.NewDecoder(bytes.NewReader(b), jsontext.AllowDuplicateNames(true))}
	c := r.config()
	if len(r.faults) > 0 {
		return Config{}, errors.Join(r.faults...)
	}
	if c.Library == nil {
		c.Library = []string{"."}
	}
	return c, nil
}

type reader struct {
	src    []byte
	dec    *jsontext.Decoder
	faults []error
}

func (r *reader) line(offset int64) int {
	return 1 + bytes.Count(r.src[:min(int(offset), len(r.src))], []byte("\n"))
}

// fault notes a fault where the decoder stands: just behind the token or value it read, and so on its line.
func (r *reader) fault(format string, a ...any) {
	r.faults = append(r.faults, &Fault{r.line(r.dec.InputOffset()), fmt.Sprintf(format, a...)})
}

// broken notes that the text is no JSON; nothing can be read after it.
func (r *reader) broken(err error) {
	if se, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		r.faults = append(r.faults, &Fault{r.line(se.ByteOffset), fmt.Sprintf("not JSON: %v", se.Err)})
		return
	}
	// all else that a reader of bytes in memory can say
	r.faults = append(r.faults, &Fault{r.line(int64(len(r.src))), "not JSON: it ends too early"})
}

func (r *reader) config() (c Config) {
	if k := r.dec.PeekKind(); k != '{' {
		v, err := r.dec.ReadValue()
		if err != nil {
			r.broken(err)
			return c
		}
		r.fault("the file is one object, { … }, not %s", kind(v.Kind()))
		return c
	}
	seen, ok := r.object(fields, func(name string) (ok bool) {
		switch name {
		case "module":
			c.Module, ok = r.module()
		case "scopes":
			c.Scopes, ok = r.list(name, true, "a scope is lowercase letters and digits, with dashes between: %q", nameOK)
		case "library":
			c.Library, ok = r.list(name, true, "a path of the library is a directory or a pattern below the top, with /: %q", pathOK)
		case "gates":
			c.Gates, ok = r.gates()
		case "land":
			c.Land, ok = r.list(name, true, "a gate's name is lowercase letters and digits, with dashes between: %q", nameOK)
		case "program":
			c.Program, ok = r.program()
		case "page":
			var page bool
			page, ok = r.page()
			c.NoPage = !page
		}
		return ok
	})
	if !ok {
		return c
	}
	r.missing(seen, "", "module", "scopes")
	for _, name := range c.Land {
		if !slices.ContainsFunc(c.Gates, func(g Gate) bool { return g.Name == name }) {
			r.fault(`"land" names %q, and "gates" has none of that name`, name)
		}
	}
	if _, err := r.dec.ReadToken(); !errors.Is(err, io.EOF) {
		if err != nil {
			r.broken(err)
		} else {
			r.fault("something stands after the object")
		}
	}
	return c
}

// object reads the object the decoder stands before, of the fields known; each is read by field. What is unknown or there twice is told and
// passed over. It is false, as field is, where the text is no JSON and reading ends.
func (r *reader) object(known []string, field func(name string) bool) (seen map[string]bool, ok bool) {
	r.dec.ReadToken() // PeekKind has seen it; were it no JSON, the next read would say so
	seen = map[string]bool{}
	for r.dec.PeekKind() != '}' {
		tok, err := r.dec.ReadToken()
		if err != nil {
			r.broken(err)
			return seen, false
		}
		name := tok.String()
		told := len(r.faults)
		switch {
		case !slices.Contains(known, name):
			r.fault("no such field: %q; there are %s. Private names never belong in this file", name, strings.Join(known, ", "))
		case seen[name]:
			r.fault("%q is there twice", name)
		}
		seen[name] = true
		if len(r.faults) > told {
			if err := r.dec.SkipValue(); err != nil {
				r.broken(err)
				return seen, false
			}
		} else if !field(name) {
			return seen, false
		}
	}
	r.dec.ReadToken() // as above
	return seen, true
}

func (r *reader) missing(seen map[string]bool, of string, names ...string) {
	for _, name := range names {
		if !seen[name] {
			r.fault("%q is missing%s", name, of)
		}
	}
}

// gates, program, page and str are false where the text is no JSON and reading ends.
func (r *reader) gates() (all []Gate, ok bool) {
	if r.dec.PeekKind() != '[' {
		return nil, r.wrong(`"gates" is a list of objects`)
	}
	r.dec.ReadToken() // PeekKind has seen it
	for r.dec.PeekKind() != ']' {
		if r.dec.PeekKind() != '{' {
			if !r.wrong(`"gates" is a list of objects`) {
				return nil, false
			}
			continue
		}
		var g Gate
		seen, ok := r.object(gateFields, func(name string) (ok bool) {
			switch name {
			case "name":
				ok = r.str(name, func(s string) {
					if g.Name = s; !nameOK(s) {
						r.fault("a gate's name is lowercase letters and digits, with dashes between: %q", s)
					}
					if slices.ContainsFunc(all, func(o Gate) bool { return o.Name == s }) {
						r.fault("two gates have the name %q", s)
					}
				})
			case "command":
				g.Command, ok = r.list(name, false, "a word of a command is empty: %q", func(s string) bool { return s != "" })
			case "campaign":
				ok = r.str(name, func(s string) {
					var err error
					if g.Campaign, err = time.ParseDuration(s); err != nil || g.Campaign < time.Second {
						r.fault(`"campaign" is how long each target is fuzzed, such as 10m, not %q`, s)
					}
				})
			case "record":
				ok = r.str(name, func(s string) {
					if g.Record = s; !pathOK(s) || strings.ContainsAny(s, "*?[") {
						r.fault(`"record" is a file below the top, with /: %q`, s)
					}
				})
			}
			return ok
		})
		if !ok {
			return nil, false
		}
		r.missing(seen, " in a gate", "name")
		n := 0
		for _, kind := range gateFields[1:] {
			if seen[kind] {
				n++
			}
		}
		if n != 1 {
			r.fault("a gate has one of %s, and this has %d", strings.Join(gateFields[1:], ", "), n)
		}
		all = append(all, g)
	}
	r.dec.ReadToken() // as above
	if len(all) == 0 {
		r.fault(`"gates" is empty`)
	}
	return all, true
}

func (r *reader) program() (*Program, bool) {
	if r.dec.PeekKind() != '{' {
		return nil, r.wrong(`"program" is an object`)
	}
	p := &Program{}
	seen, ok := r.object(programFields, func(name string) (ok bool) {
		switch name {
		case "package":
			ok = r.str(name, func(s string) {
				if p.Package = s; !pathOK(s) || strings.ContainsAny(s, "*?[ ") || strings.Contains(s, "...") {
					r.fault(`"package" is the program's directory below the top, or ".": %q`, s)
				}
			})
		case "args":
			p.Args, ok = r.list(name, false, "%q", func(string) bool { return true })
		case "prints":
			ok = r.str(name, func(s string) {
				if p.Prints = s; strings.TrimSpace(s) != s || s == "" || strings.Contains(s, "\n") {
					r.fault(`"prints" is one whole line that the program prints, without the blanks around it: %q`, s)
				}
			})
		}
		return ok
	})
	if ok {
		r.missing(seen, ` in "program"`, "package", "prints")
	}
	return p, ok
}

func (r *reader) page() (page, ok bool) {
	if k := r.dec.PeekKind(); k != 't' && k != 'f' {
		return true, r.wrong(`"page" is true or false`)
	}
	tok, err := r.dec.ReadToken()
	if err != nil { // PeekKind knows by the first letter alone
		r.broken(err)
		return true, false
	}
	return tok.Bool(), true
}

// str reads a string and gives it to take; what is none is told and passed over.
func (r *reader) str(name string, take func(string)) bool {
	if r.dec.PeekKind() != '"' {
		return r.wrong(fmt.Sprintf("%q is a string", name))
	}
	tok, err := r.dec.ReadToken()
	if err != nil {
		r.broken(err)
		return false
	}
	take(tok.String())
	return true
}

// wrong passes over a value that is not what it should be, and tells it.
func (r *reader) wrong(is string) bool {
	v, err := r.dec.ReadValue()
	if err != nil {
		r.broken(err)
		return false
	}
	r.fault("%s, not %s", is, kind(v.Kind()))
	return true
}

// module and list are false where the text is no JSON and reading ends.
func (r *reader) module() (string, bool) {
	v, err := r.dec.ReadToken()
	if err != nil {
		r.broken(err)
		return "", false
	}
	if v.Kind() != '"' {
		r.fault(`"module" is a string, not %s`, kind(v.Kind()))
		return "", v.Kind() != '{' && v.Kind() != '[' || r.leave()
	}
	s := v.String()
	host, rest, _ := strings.Cut(s, "/")
	if !strings.Contains(host, ".") || rest == "" || strings.ContainsAny(s, " \t\n\\:") || path.Clean(s) != s {
		r.fault(`"module" is a module path such as github.com/develroads/roads, not %q`, s)
	}
	return s, true
}

// leave reads to the end of the object or list just entered.
func (r *reader) leave() bool {
	for depth := r.dec.StackDepth(); r.dec.StackDepth() >= depth; {
		if _, err := r.dec.ReadToken(); err != nil {
			r.broken(err)
			return false
		}
	}
	return true
}

func (r *reader) list(name string, once bool, wrong string, good func(string) bool) (out []string, ok bool) {
	if r.dec.PeekKind() != '[' {
		return nil, r.wrong(fmt.Sprintf("%q is a list of strings", name))
	}
	r.dec.ReadToken() // as above
	for r.dec.PeekKind() != ']' {
		v, err := r.dec.ReadToken()
		if err != nil {
			r.broken(err)
			return nil, false
		}
		if v.Kind() != '"' {
			r.fault("%q is a list of strings, and %s is in it", name, kind(v.Kind()))
			if (v.Kind() == '{' || v.Kind() == '[') && !r.leave() {
				return nil, false
			}
			continue
		}
		s := v.String()
		if !good(s) {
			r.fault(wrong, s)
		}
		if once && slices.Contains(out, s) {
			r.fault("%q is in %q twice", s, name)
		}
		out = append(out, s)
	}
	r.dec.ReadToken() // as above
	if len(out) == 0 {
		r.fault("%q is empty", name)
	}
	return out, true
}

func kind(k jsontext.Kind) string {
	switch k {
	case 'n':
		return "null"
	case 't', 'f':
		return "true or false"
	case '"':
		return "a string"
	case '0':
		return "a number"
	case '{':
		return "an object"
	}
	return "a list"
}

// nameOK is whether s is lowercase words with dashes between: a scope, a gate's name.
func nameOK(s string) bool {
	for w := range strings.SplitSeq(s, "-") {
		if w == "" || strings.Trim(w, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
			return false
		}
	}
	return true
}

func pathOK(s string) bool {
	_, err := path.Match(s, "x")
	return err == nil && s != "" && !strings.ContainsAny(s, "\\:\n") && path.Clean(s) == s && s[0] != '/' && s != ".." && !strings.HasPrefix(s, "../")
}
