package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

const good = `{
  "module": "github.com/develroads/roads",
  "scopes": ["repo", "gf256", "two-words"],
  "library": ["*.go", "ui"],
  "gates": [
    {"name": "quiet", "record": "docs/numbers/quiet.txt"},
    {"name": "fuzz", "campaign": "10m"},
    {"name": "full", "command": ["moon", "run", "-c", "4", "-c", ":check-full"]}
  ],
  "land": ["full"],
  "program": {"package": "examples/hello", "args": ["-n", "-n", ""], "prints": "hello, 10"},
  "page": false
}
`

func TestRead(t *testing.T) {
	c, err := Read([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.Module != "github.com/develroads/roads" || !slices.Equal(c.Scopes, []string{"repo", "gf256", "two-words"}) || !slices.Equal(c.Library, []string{"*.go", "ui"}) {
		t.Errorf("%+v", c)
	}
	want := []Gate{{Name: "quiet", Record: "docs/numbers/quiet.txt"}, {Name: "fuzz", Campaign: 10 * time.Minute},
		{Name: "full", Command: []string{"moon", "run", "-c", "4", "-c", ":check-full"}}}
	if !reflect.DeepEqual(c.Gates, want) || !slices.Equal(c.Land, []string{"full"}) || !c.NoPage || !reflect.DeepEqual(c.Program, &Program{"examples/hello", []string{"-n", "-n", ""}, "hello, 10"}) {
		t.Errorf("%+v, %+v", c, c.Program)
	}
	c, err = Read([]byte(`{"module": "a.b/c", "scopes": ["x"]}`))
	if err != nil || !slices.Equal(c.Library, []string{"."}) || c.NoPage || c.Gates != nil || c.Program != nil {
		t.Errorf("without library: %+v, %v", c, err)
	}
}

// TestRefuses: each fault is told with its line, and with a word that says which fault it is.
func TestRefuses(t *testing.T) {
	const m, s = `"module": "a.b/c"`, `"scopes": ["x"]`
	gate := func(in string) string { return "{" + m + "," + s + ",\n\"gates\": [{" + in + "}]}" }
	program := func(in string) string { return "{" + m + "," + s + ",\n\"program\": {" + in + "}}" }
	for name, tc := range map[string]struct {
		in   string
		want []string // "line: words", in this order, and no more
	}{
		"nothing":             {"", []string{"1: not JSON"}},
		"no JSON":             {"{\n" + m + ",\n" + s + ",\n}", []string{"3: not JSON"}},
		"cut off":             {"{\n" + m + ",\n", []string{"3: not JSON"}},
		"cut, no object":      {"\n[1,", []string{"2: not JSON"}},
		"cut, a value":        {"{\n\"module\":", []string{"2: not JSON"}},
		"cut, in a wrong one": {"{\n\"module\": {\"a\": ", []string{`2: "module" is a string`, "2: not JSON"}},
		"cut, unknown":        {"{\n\"x\": [1,", []string{`2: no such field: "x"`, "2: not JSON"}},
		"cut, a list":         {"{\n\"scopes\": [\"x\",", []string{"2: not JSON"}},
		"cut, a list's end":   {"{\n\"scopes\": [\"x\"", []string{"2: not JSON"}},
		"cut, a list's list":  {"{\n\"scopes\": [[1,", []string{"2: a list is in it", "2: not JSON"}},
		"cut, no list":        {"{\n\"scopes\": {\"a\": 1", []string{"2: not JSON"}},
		"wrong end of all":    {"{" + m + "," + s + "\n]", []string{"2: not JSON"}},
		"wrong end of list":   {"{\n\"scopes\": [\"x\"}", []string{"2: not JSON"}},
		"more, no JSON":       {"{" + m + "," + s + "}\nx", []string{"2: not JSON"}},
		"a comment":           {"{\n// x\n" + m + "}", []string{"2: not JSON"}},
		"no object":           {"\n[]", []string{"2: one object"}},
		"more after":          {"{" + m + "," + s + "}\n{}", []string{"2: after the object"}},
		"unknown":             {"{\n" + m + ",\n" + s + ",\n\"scope\": 1}", []string{`4: no such field: "scope"`}},
		"another case":        {"{" + m + ",\n" + s + ",\n\"Module\": \"x\"}", []string{`3: no such field: "Module"`}},
		"twice":               {"{" + m + ",\n" + s + ",\n" + m + "}", []string{`3: "module" is there twice`}},
		"a comma more":        {"{" + m + ",\n" + s + ",\n}", []string{"2: not JSON"}},
		"a list's comma":      {"{" + m + ",\n\"scopes\": [\"x\",]}", []string{"2: not JSON"}},
		"module, no host":     {"{\n\"module\": \"roads/x\",\n" + s + "}", []string{"2: a module path"}},
		"module, a host":      {"{\n\"module\": \"github.com\",\n" + s + "}", []string{"2: a module path"}},
		"missing":             {"{\n}", []string{`2: "module" is missing`, `2: "scopes" is missing`}},
		"module, a number":    {"{\n\"module\": 7,\n" + s + "}", []string{`2: "module" is a string, not a number`}},
		"module, an object":   {"{\n\"module\": {\"a\": [1]},\n" + s + "}", []string{`2: "module" is a string, not an object`}},
		"module, an address":  {"{\n\"module\": \"https://a.b/c\",\n" + s + "}", []string{"2: a module path"}},
		"module, a word":      {"{\n\"module\": \"roads\",\n" + s + "}", []string{"2: a module path"}},
		"scopes, a string":    {"{" + m + ",\n\"scopes\": \"x\"}", []string{`2: "scopes" is a list of strings, not a string`}},
		"scopes, none":        {"{" + m + ",\n\"scopes\": []}", []string{`2: "scopes" is empty`}},
		"scopes, mixed":       {"{" + m + ",\n\"scopes\": [\"x\",\n1,\n[2], null]}", []string{"3: a number is in it", "4: a list is in it", "4: null is in it"}},
		"scopes, a capital":   {"{" + m + ",\n\"scopes\": [\"UI\"]}", []string{"2: a scope is lowercase"}},
		"scopes, a pattern":   {"{" + m + ",\n\"scopes\": [\"a|b\", \"-a\"]}", []string{"2: a scope is lowercase", "2: a scope is lowercase"}},
		"scopes, twice":       {"{" + m + ",\n\"scopes\": [\"x\",\n\"x\"]}", []string{`3: "x" is in "scopes" twice`}},
		"module, not clean":   {"{\n\"module\": \"a.b//c\",\n" + s + "}", []string{"2: a module path"}},
		"module, a blank":     {"{\n\"module\": \"a.b/c d\",\n" + s + "}", []string{"2: a module path"}},
		"library, Windows":    {"{" + m + "," + s + ",\n\"library\": [\"a\\\\b\", \"c:x\", \"a\\nb\"]}", []string{"2: a path", "2: a path", "2: a path"}},
		"library, not clean":  {"{" + m + "," + s + ",\n\"library\": [\"ui/../x\", \"\", \"..\"]}", []string{"2: a path", "2: a path", "2: a path"}},
		"library, outside":    {"{" + m + "," + s + ",\n\"library\": [\"../x\", \"/x\", \"ui/\", \"[\"]}", []string{"2: a path", "2: a path", "2: a path", "2: a path"}},
		"library, null":       {"{" + m + "," + s + ",\n\"library\": null}", []string{`2: "library" is a list of strings, not null`}},
		"page, a string":      {"{" + m + "," + s + ",\n\"page\": \"none\"}", []string{`2: "page" is true or false, not a string`}},
		"page, cut":           {"{" + m + "," + s + ",\n\"page\": tru}", []string{"2: not JSON"}},
		"gates, an object":    {"{" + m + "," + s + ",\n\"gates\": {}}", []string{`2: "gates" is a list of objects, not an object`}},
		"gates, none":         {"{" + m + "," + s + ",\n\"gates\": []}", []string{`2: "gates" is empty`}},
		"gates, a string":     {"{" + m + "," + s + ",\n\"gates\": [\"x\",\n{\"name\": \"a\", \"record\": \"b\"}]}", []string{`2: "gates" is a list of objects, not a string`}},
		"gates, cut":          {"{" + m + "," + s + ",\n\"gates\": [{\"name\": \"a\"", []string{"2: not JSON"}},
		"gates, cut early":    {"{" + m + "," + s + ",\n\"gates\": [", []string{"2: not JSON"}},
		"gates, cut in one":   {"{" + m + "," + s + ",\n\"gates\": [tru", []string{"2: not JSON"}},
		"a gate, cut":         {"{" + m + "," + s + ",\n\"gates\": [{\"name\": \"a", []string{"2: not JSON"}},
		"a gate, wrong":       {gate(`"name": "A", "command": ["x", ""]`), []string{"2: a gate's name is lowercase", "2: a word of a command is empty"}},
		"a gate, unknown":     {gate(`"name": "a", "command": ["x"], "when": "minor"`), []string{`2: no such field: "when"; there are name, command`}},
		"a gate, no name":     {gate(`"command": ["x"]`), []string{`2: "name" is missing in a gate`}},
		"a gate, no kind":     {gate(`"name": "a"`), []string{"2: a gate has one of command, campaign, record, and this has 0"}},
		"land, no such gate":  {"{" + m + "," + s + ",\n\"land\": [\"a\"]}", []string{`2: "land" names "a", and "gates" has none of that name`}},
		"land, another gate":  {"{" + m + "," + s + ",\n\"gates\": [{\"name\": \"b\", \"command\": [\"x\"]}],\n\"land\": [\"a\"]}", []string{`3: "land" names "a", and "gates" has none of that name`}},
		"land, wrong":         {"{" + m + "," + s + ",\n\"land\": [\"A\"]}", []string{"2: a gate's name is lowercase", `2: "land" names "A"`}},
		"land, no list":       {"{" + m + "," + s + ",\n\"land\": \"a\"}", []string{`2: "land" is a list of strings, not a string`}},
		"a gate, two kinds":   {gate(`"name": "a", "command": ["x"], "record": "x"`), []string{"2: and this has 2"}},
		"a gate, no string":   {gate(`"name": 7, "campaign": 10`), []string{`2: "name" is a string, not a number`, `2: "campaign" is a string, not a number`}},
		"a gate, no time":     {gate(`"name": "a", "campaign": "100x"`), []string{`2: "campaign" is how long`}},
		"a gate, no while":    {gate(`"name": "a", "campaign": "10ms"`), []string{`2: "campaign" is how long`}},
		"a gate, outside":     {gate(`"name": "a", "record": "../x"`), []string{`2: "record" is a file`}},
		"a gate, a pattern":   {gate(`"name": "a", "record": "raw/*"`), []string{`2: "record" is a file`}},
		"gates, the same":     {gate(`"name": "a", "record": "x"}, {"name": "a", "record": "y"`), []string{`2: two gates have the name "a"`}},
		"program, a string":   {"{" + m + "," + s + ",\n\"program\": \".\"}", []string{`2: "program" is an object, not a string`}},
		"program, empty":      {program(``), []string{`2: "package" is missing in "program"`, `2: "prints" is missing in "program"`}},
		"program, cut":        {"{" + m + "," + s + ",\n\"program\": {", []string{"2: not JSON"}},
		"program, outside":    {program(`"package": "../x", "prints": "x"`), []string{`2: "package" is the program's directory`}},
		"program, all":        {program(`"package": "./...", "prints": "x"`), []string{`2: "package" is the program's directory`}},
		"program, any":        {program(`"package": "cmd/...", "prints": "x"`), []string{`2: "package" is the program's directory`}},
		"program, a pattern":  {program(`"package": "cmd/*", "prints": "x"`), []string{`2: "package" is the program's directory`}},
		"program, two lines":  {program(`"package": ".", "prints": "x\ny"`), []string{`2: "prints" is one whole line`}},
		"program, silent":     {program(`"package": ".", "prints": ""`), []string{`2: "prints" is one whole line`}},
		"program, blanks":     {program(`"package": ".", "prints": " x"`), []string{`2: "prints" is one whole line`}},
		"all at once":         {"{\n\"module\": 7,\n\"scopes\": [\"X\"],\n\"scope\": true\n}", []string{"2: ", "3: ", "4: no such field"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Read([]byte(tc.in))
			if err == nil {
				t.Fatal("taken")
			}
			got := strings.Split(err.Error(), "\n")
			if len(got) != len(tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			for i, w := range tc.want {
				line, words, _ := strings.Cut(w, ": ")
				if !strings.HasPrefix(got[i], Name+":"+line+": ") || !strings.Contains(got[i], words) {
					t.Errorf("got %q, want %q", got[i], w)
				}
			}
		})
	}
}

// TestPrivateNames: a field roads does not know is refused, with the word on private names, and what is in it is not repeated.
func TestPrivateNames(t *testing.T) {
	for _, name := range []string{"private", "privateNames", "names", "forbidden", "leaks", "SECRETS", "deny-list"} {
		_, err := Read([]byte(`{"module": "a.b/c", "scopes": ["x"], "` + name + `": ["host-of-ours"]}`))
		if err == nil || !strings.Contains(err.Error(), "Private names never belong") || strings.Contains(err.Error(), "host-of-ours") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLoad(t *testing.T) {
	none := make(chan error, 1)
	go func(dir string) {
		_, _, err := Load(dir)
		none <- err
	}(t.TempDir())
	select {
	case err := <-none:
		if !errors.Is(err, ErrNone) {
			t.Errorf("no repository at all: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no repository at all: it looks above the top for ever")
	}
	top := t.TempDir()
	repo := filepath.Join(top, "repo")
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(good), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(top, Name)) // another's, above the repository
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(deep); !errors.Is(err, ErrNone) {
		t.Errorf("a file from above the repository was read: %v", err)
	}
	write(filepath.Join(repo, Name))
	if root, c, err := Load(deep); err != nil || root != repo || c.Module == "" {
		t.Errorf("%s, %+v, %v", root, c, err)
	}
}

func FuzzRead(f *testing.F) {
	for _, s := range []string{good, "", "{", `{"module":{"a":[1,{}]},"scopes":[[["x"]],"x","x"],"private":["a"]}`, `{"library":[1]} x`, "{\"scopes\":[\"\\ud800\"]}", `{"gates":[{"name":1,"command":[]},[],{"campaign":"1s"}],"program":{"args":[""]},"page":tru}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := Read(b)
		if err != nil {
			for _, e := range err.(interface{ Unwrap() []error }).Unwrap() {
				if ft, ok := errors.AsType[*Fault](e); !ok || ft.Line < 1 || ft.Line > 1+strings.Count(string(b), "\n") {
					t.Errorf("no line of the file: %v", e)
				}
			}
			return
		}
		if c.Module == "" || len(c.Scopes) == 0 || len(c.Library) == 0 {
			t.Errorf("taken with a hole: %+v", c)
		}
		for _, g := range c.Gates {
			kinds := 0
			for _, has := range []bool{len(g.Command) > 0, g.Campaign > 0, g.Record != ""} {
				if has {
					kinds++
				}
			}
			if g.Name == "" || kinds != 1 {
				t.Errorf("gate %+v", g)
			}
		}
		if p := c.Program; p != nil && (p.Package == "" || p.Prints == "") {
			t.Errorf("program %+v", p)
		}
		for _, s := range c.Scopes {
			if !nameOK(s) {
				t.Errorf("scope %q", s)
			}
		}
	})
}
