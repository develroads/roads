package release

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A fuzz target that passed is run again where a file beside its code changed, whatever file that is. The one that may be left out is Markdown that is neither
// embedded nor testdata, so that a mended sentence does not cost hours: where nothing that can run with the target opens a file, but for those whose names
// end, as written there, in something else. What can run is followed by its names: the target, TestMain, every init and every variable's value, and what
// those name, in the packages of this module and of others; of Go's own only what is called. Too much is followed rather than too little: a name stands for all
// that has it, and a type for all of its methods. Where it is not known what something is, it opens files.

// program is what a target's program is made of, but for Go's own packages.
type program struct {
	pkgs  map[string]goPackage // by the import path
	own   string               // the target's directory: its tests are part of the program
	seen  map[string]*parsed   // by the directory
	odd   bool                 // it has C in it
	links bool                 // the repository has links, whose names are not what they lead to
}

// parsed is a directory's code: what it declares, by name, with a type's methods under the type.
type parsed struct {
	decls map[string][]decl
	roots []decl // what runs whoever calls
}

// decl is one declaration, and the packages that its file imports, by the name each has there.
type decl struct {
	node    ast.Node
	dir     string
	imports map[string]string
}

func newProgram(deps []goPackage, own string) (*program, error) {
	p := &program{pkgs: map[string]goPackage{}, own: own, seen: map[string]*parsed{}}
	for _, d := range deps {
		if at, _, _ := strings.Cut(d.ImportPath, " "); !d.Standard && !strings.HasSuffix(at, ".test") { // the last is made by go
			p.pkgs[at] = d
		}
	}
	for _, d := range p.pkgs {
		if err := p.parse(d.Dir); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// parse reads the code in dir: every file, also those of other systems, which can only make more names.
func (p *program) parse(dir string) error {
	if p.seen[dir] != nil {
		return nil
	}
	is := &parsed{decls: map[string][]decl{}}
	p.seen[dir] = is
	names, err := sources(dir, dir == p.own)
	if err != nil {
		return err
	}
	for _, name := range names {
		tree, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		imports := map[string]string{}
		for _, i := range tree.Imports {
			at, _ := strconv.Unquote(i.Path.Value)
			as := path.Base(at)
			if strings.TrimLeft(as, "v0123456789") == "" { // math/rand/v2
				as = path.Base(path.Dir(at))
			}
			if d, is := p.pkgs[at]; is { // go list knows what it calls itself, whatever its directory is called
				as = d.Name
			}
			if i.Name != nil {
				as = i.Name.Name
			}
			imports[as] = at
			p.odd = p.odd || at == "C"
		}
		for _, d := range tree.Decls {
			is.add(d, func(n ast.Node) decl { return decl{n, dir, imports} })
		}
	}
	return nil
}

func (p *parsed) add(d ast.Decl, in func(ast.Node) decl) {
	name := func(id *ast.Ident, n ast.Node) { p.decls[id.Name] = append(p.decls[id.Name], in(n)) }
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			name(d.Name, d)
			break
		}
		ast.Inspect(d.Recv, func(n ast.Node) bool { // a method runs only where there is a value of its type
			if id, is := n.(*ast.Ident); is {
				name(id, d)
			}
			return true
		})
	case *ast.GenDecl:
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				name(s.Name, s)
			case *ast.ValueSpec:
				for _, id := range s.Names {
					name(id, s)
				}
				if d.Tok == token.VAR && len(s.Values) > 0 {
					p.roots = append(p.roots, in(s))
				}
			}
		}
	}
}

// opens is whether something that can run with that fuzz target opens a file, lists a directory or starts a program, or may do so for all that is known.
func (p *program) opens(target string) bool {
	todo := slices.Concat(p.seen[p.own].decls[target], p.seen[p.own].decls["TestMain"])
	for _, is := range p.seen {
		todo = slices.Concat(todo, is.roots, is.decls["init"])
	}
	found := p.odd
	done := map[ast.Node]bool{}
	for len(todo) > 0 && !found {
		d := todo[len(todo)-1]
		if todo = todo[:len(todo)-1]; done[d.node] {
			continue
		}
		done[d.node] = true
		if f, is := d.node.(*ast.FuncDecl); is && f.Body == nil || d.imports["."] != "" {
			found = true // it is written in another language, or names things without saying where they are from
		}
		var visit func(ast.Node) bool
		visit = func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if f, is := n.Fun.(*ast.SelectorExpr); is && !p.links && len(n.Args) == 1 && (f.Sel.Name == "ReadFile" || f.Sel.Name == "Open") {
					if x, is := f.X.(*ast.Ident); is && d.imports[x.Name] == "os" && otherRE.MatchString(end(n.Args[0], d.imports)) { // whatever it is, it is no Markdown
						ast.Inspect(n.Args[0], visit)
						return false
					}
				}
			case *ast.Ident:
				todo = append(todo, p.seen[d.dir].decls[n.Name]...)
			case *ast.SelectorExpr:
				from := ""
				if x, is := n.X.(*ast.Ident); is {
					from = d.imports[x.Name]
				}
				if of, is := p.pkgs[from]; is {
					there := p.seen[of.Dir].decls[n.Sel.Name]
					todo = append(todo, there...)
					found = found || len(there) == 0 // a variable has the package's name here, or it is not understood
				} else {
					found = found || opener(from, n.Sel.Name)
				}
				ast.Inspect(n.X, visit) // and not the name behind it: a method comes with its type
				return false
			}
			return true
		}
		ast.Inspect(d.node, visit)
	}
	return found
}

// end is what a file's name surely ends in, "" where that is not written there.
func end(n ast.Expr, imports map[string]string) string {
	switch n := n.(type) {
	case *ast.BasicLit:
		s, _ := strconv.Unquote(n.Value)
		return s
	case *ast.BinaryExpr:
		return end(n.Y, imports)
	case *ast.CallExpr:
		if f, is := n.Fun.(*ast.SelectorExpr); is && f.Sel.Name == "Join" && len(n.Args) > 0 {
			if x, is := f.X.(*ast.Ident); is && path.Base(imports[x.Name]) == "filepath" { // that of strings ends otherwise
				return end(n.Args[len(n.Args)-1], imports)
			}
		}
	}
	return ""
}

var (
	otherRE = regexp.MustCompile(`(?i)\.(?:[a-ln-z0-9]\w*|m|m[a-ce-z0-9]\w*|md\w+)$`) // an ending that is not .md
	// what os has that opens nothing. Whatever is not here does, for all that is known.
	calmRE = regexp.MustCompile(`^(?:Args|Exit|File|FileInfo|FileMode|(?:Lookup|Get|Set|Unset|Expand|Clear)[Ee]nv|Environ|Get[pug]+id|Signal|Interrupt|Kill|Std\w+|Err\w+|Is\w+|O_\w+|Mode\w+|\w+Error|\w+Separator|DevNull|TempDir)$`)
	// of the rest of Go's own packages, what opens a file that it is told the name of, or finds one
	opensRE = regexp.MustCompile(`(?i)open|file|glob|walk|readdir|parsedir|exec|fork|spawn|clone|creat|startprocess|loadx509`)
	// packages in which all that is called may do so
	allOpen = []string{"go/build", "go/importer", "net/http", "net/http/cgi", "os/exec", "plugin"}
)

// opener is whether that name of one of Go's own packages opens files, or a method of anything, where from is "": those of a template.
func opener(from, name string) bool {
	switch from {
	case "":
		return name == "ParseFiles" || name == "ParseGlob"
	case "os":
		return !calmRE.MatchString(name)
	case "io/fs", "embed": // they read what they are given, and that comes from one of the others, or is in the program
		return false
	}
	return slices.Contains(allOpen, from) || opensRE.MatchString(name)
}

// sources are the Go files in dir, with its tests or without.
func sources(dir string, tests bool) (names []string, err error) {
	all, err := os.ReadDir(dir)
	for _, e := range all {
		if n := e.Name(); strings.HasSuffix(n, ".go") && (tests || !strings.HasSuffix(n, "_test.go")) {
			names = append(names, filepath.Join(dir, n))
		}
	}
	return names, err
}
