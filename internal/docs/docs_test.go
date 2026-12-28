package docs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, s := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	spec  = "docs/specs/0001-one.md"
	paper = "docs/research/0001-one.md"
	whole = "# Spec 0001: one\n\nStatus: proposed, 2026-01-01\n\n## 0. Summary\n\n## 1. Why, and what for\n\n## Goals and what it is not\n\n## Design\n\n## Gates\n\n## Steps\n\n## Open questions\n\n## Sources\n\n## Log\n"
)

// TestCheck: each fault, planted alone, is told with its file and line, and nothing else is.
func TestCheck(t *testing.T) {
	built := func(state string) map[string]string {
		return map[string]string{spec: "# One\n\nStatus: " + state + "\n"}
	}
	known := func(state string) map[string]string {
		return map[string]string{paper: "# One\n\nState: " + state + "\n"}
	}
	linked := func(s string) map[string]string {
		return map[string]string{spec: "Status: building\n\n" + s + "\n", "docs/a b.md": "", "docs/Guide.md": "", "README.md": "", "docs/research/README.md": "[x](../Guide.md)"}
	}
	for name, tc := range map[string]struct {
		files map[string]string
		want  []string // "file:line: words"
	}{
		"a whole spec":         {map[string]string{spec: whole}, nil},
		"both count from 0001": {map[string]string{spec: whole, paper: "State: open\n"}, nil},
		"other files":          {map[string]string{spec: whole, "docs/specs/README.md": "x", "docs/specs/raw.csv": "x", "docs/specs/old/x.md": "x", "docs/specs/0009-dir.md/x": "x"}, nil},

		"three digits":   {map[string]string{"docs/specs/001-one.md": whole}, []string{"docs/specs/001-one.md:1: 001 has not four digits"}},
		"zero":           {map[string]string{"docs/specs/0000-one.md": whole}, []string{"docs/specs/0000-one.md:1: 0000 has not four digits"}},
		"no number":      {map[string]string{"docs/specs/one.md": whole}, []string{"docs/specs/one.md:1: no NNNN-slug.md"}},
		"a capital":      {map[string]string{"docs/specs/0001-One.md": whole}, []string{"docs/specs/0001-One.md:1: no NNNN-slug.md"}},
		"a shouting end": {map[string]string{"docs/specs/0001-one.MD": whole}, []string{"docs/specs/0001-one.MD:1: no NNNN-slug.md"}},
		"used twice":     {map[string]string{spec: whole, "docs/specs/0001-two.md": whole}, []string{"docs/specs/0001-two.md:1: 0001 is used twice: docs/specs/0001-one.md"}},

		"no state":                {map[string]string{spec: "# One\n\n## Summary\n\nStatus: built\n"}, []string{spec + ":1: no line Status:"}},
		"a state in code":         {map[string]string{paper: "# One\n```\nState: open\n```\n"}, []string{paper + ":1: no line State:"}},
		"a heading in code first": {map[string]string{paper: "```\n## x\n```\n\nState: open\n"}, nil},
		"the other's word":        {map[string]string{paper: "Status: open\n"}, []string{paper + ":1: no line State:"}},
		"no such state":           {built("done"), []string{spec + `:3: no such state: "done"`}},
		"an investigation's":      {built("answered by spec 0002"), []string{spec + `:3: no such state: "answered"`}},
		"an empty state":          {built(""), []string{spec + `:3: no such state: ""`}},
		"a capital state":         {built("Built in `x`"), []string{spec + `:3: no such state: "Built"`}},
		"building":                {built("building since 2026-12-24"), nil},
		"built, where":            {built("built 2026-12-24, in #12"), nil},
		"built, a commit":         {built("built 2026-12-24, 73c0cc1"), nil},
		"built, a version":        {built("**built**, v0.1.0"), nil},
		"built, a line below":     {built("built 2026-12-24,\nsee [it](../../docs)"), nil},
		"built, no word":          {built("built 2026-12-24, all of it"), []string{spec + ":3: built, and it does not say where"}},
		"built, a number":         {built("built 20261224, 1a, defaced"), []string{spec + ":3: built, and it does not say where"}},
		"answered, by what":       {known("*answered* 2026-12-24, by spec 0001 §2. Asked: x"), nil},
		"answered, a call":        {known("answered by the maintainer's decision of 2026-12-24"), nil},
		"answered alone":          {known("*answered* 2026-12-24. Asked: is it added?"), []string{paper + ":3: answered, and it does not say where"}},
		"dropped, and why":        {built("dropped 2026-12-24: too slow"), nil},
		"dropped alone":           {built("dropped 2026-12-24."), []string{spec + ":3: dropped, and it does not say why"}},
		"overtaken":               {map[string]string{paper: "State: overtaken by 0002\n", "docs/research/0002-two.md": "State: open\n"}, nil},
		"overtaken, by none":      {known("overtaken by 0002"), []string{paper + ":3: overtaken by 0002, and there is no other"}},
		"overtaken by itself":     {known("overtaken by 0001"), []string{paper + ":3: overtaken by 0001, and there is no other"}},
		"overtaken alone":         {known("overtaken"), []string{paper + ":3: does not say by which"}},

		"no gates":           {map[string]string{spec: strings.Replace(whole, "## Gates", "## Gate", 1)}, []string{spec + ":1: lacks the headings Gates"}},
		"a heading in code":  {map[string]string{spec: strings.Replace(whole, "## Log", "```\n## Log\n```", 1)}, []string{spec + ":1: lacks the headings Log"}},
		"out of order":       {map[string]string{spec: strings.Replace(strings.Replace(whole, "## Design", "## x", 1), "## Steps", "## Steps\n\n## Design", 1)}, []string{spec + ":13: \"Gates\" stands above \"Design\"", spec + ":15: \"Steps\" stands above \"Design\""}},
		"approved, no steps": {map[string]string{spec: strings.Replace(strings.Replace(whole, "proposed", "approved", 1), "## Steps", "", 1)}, []string{spec + ":1: lacks the headings Steps"}},

		"links that live":    {linked("[a](../Guide.md) [b](<../a b.md>) [c](../a%20b.md#x) ![d](../../README.md \"t\") [e](/README.md) [e](../Guide.md?plain=1) [f](.) [g](#x) [h](https://x.y/z.md) [i](mailto:a@b.c) `[j](no.md)` ``[k](`no.md)``\n\n[l]: ../Guide.md\n\n```\n[m](no.md)\n```"), nil},
		"dead":               {linked("x\n[a](../Guide.md) and [b](no.md)"), []string{spec + `:4: a dead link: "no.md"`}},
		"links to elsewhere": {linked("[a](//example.com/x) <a href=\"https://x.y\">b</a> <img alt=x src='../Guide.md'> a `` alone, `[b](no.md)` and\n`code that\n[c](no.md) goes on`"), nil},
		"dead, wrapped":      {linked("x\n[a](\n  no.md)"), []string{spec + `:5: a dead link: "no.md"`}},
		"dead, a tag":        {linked("<p>\n<img width=\"9\"\nsrc=\"no.png\"> <a href=no.md>"), []string{spec + `:5: a dead link: "no.png"`, spec + `:5: a dead link: "no.md"`}},
		"dead, a tick alone": {linked("a `` b ` [a](no.md) ``` c"), []string{spec + `:3: a dead link: "no.md"`}},
		"dead, after ticks":  {linked("x ```<img src=\"no.md\">"), []string{spec + `:3: a dead link: "no.md"`}},
		"the way out":        {linked("[a](../../..)"), []string{spec + ":3: out of the repository"}},
		"dead, a picture":    {linked("![a](no.png)"), []string{spec + `:3: a dead link: "no.png"`}},
		"dead, below":        {linked("[a]: no.md"), []string{spec + `:3: a dead link: "no.md"`}},
		"dead, its case":     {linked("[a](../guide.md)"), []string{spec + `:3: a dead link: "../guide.md"`}},
		"a file's child":     {linked("[a](../Guide.md/x)"), []string{spec + ":3: a dead link"}},
		"no path":            {linked("[a]()"), []string{spec + ":3: a dead link"}},
		"out of here":        {linked("[a](../../../x/README.md)"), []string{spec + ":3: out of the repository"}},
		"after a fence":      {linked("~~~~\n~~~\n~~~~\n[a](no.md)"), []string{spec + ":6: a dead link"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, tc.files)
			_, all, err := Check(root)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range all {
				got = append(got, fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.What))
				if f.Fix == "" {
					t.Errorf("%s, and no word of what to do", f.What)
				}
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			for i, w := range tc.want {
				at := strings.SplitN(w, ": ", 2)
				if !strings.HasPrefix(got[i], at[0]+": ") || !strings.Contains(got[i], at[1]) {
					t.Errorf("got %q, want %q", got[i], w)
				}
			}
		})
	}
}

// TestNothing: a repository without a page does not pass as one whose pages are good.
func TestNothing(t *testing.T) {
	for _, files := range []map[string]string{{"go.mod": ""}, {"x/y.txt": ""}, {"go.mod": "", "docs/x.txt": "", "x/README.md": ""}, {".x/README.md": ""}} {
		root := t.TempDir()
		put(t, root, files)
		if n, _, err := Check(root); n != (Read{}) || !errors.Is(err, ErrNone) {
			t.Errorf("%v: %+v, %v", files, n, err)
		}
	}
	if _, _, err := Check(filepath.Join(t.TempDir(), "x")); err == nil {
		t.Error("what is not there is read")
	}
}

// TestPages: where no paper stands beside the code the links of the pages are read all the same; and where there is no code each directory is a
// project's, with numbers of its own.
func TestPages(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		n     Read
		want  []string
	}{
		"no papers": {map[string]string{"go.mod": "", "README.md": "[a](docs/x.md) [b](no.md)", "docs/x.md": "[a](deep/y.md)", "docs/deep/y.md": "\n[a](no.md)", "x/z.md": "[a](no.md)", "x.go": "", "x/specs/1.md": "",
			"docs/node_modules/a/README.md": "[a](no.md)", "docs/deep/node_modules/README.md": "[a](no.md)"},
			Read{0, 3}, []string{`README.md:1: a dead link: "no.md"`, `docs/deep/y.md:2: a dead link: "no.md"`}},
		"no docs": {map[string]string{"go.mod": "", "README.MD": "x"}, Read{0, 1}, nil},
		"papers beside the code, and pages": {map[string]string{"go.mod": "", spec: whole, "docs/x.md": "[a](specs/0001-one.md)", "docs/specs/README.md": "[a](no.md)"},
			Read{1, 2}, []string{`docs/specs/README.md:1: a dead link: "no.md"`}},
		"specs alone, in docs":  {map[string]string{spec: whole, "x/specs/1.md": ""}, Read{1, 0}, nil},
		"papers alone, in docs": {map[string]string{paper: "State: open\n", "x/specs/1.md": ""}, Read{1, 0}, nil},
		"a repository of papers": {map[string]string{"README.md": "[a](one/specs)", "one/specs/0001-a.md": whole, "two/specs/0001-b.md": whole, "two/research/0001-c.md": "State: answered, by spec one/0001\n", "two/decisions.md": "[a](specs/0001-b.md)",
			".x/specs/1.md": "", "node_modules/specs/1.md": "", "node_modules/a.md": "[a](no.md)", "one/node_modules/a.md": "[a](no.md)"}, Read{3, 2}, nil},
		"its faults": {map[string]string{"one/specs/0001-a.md": whole, "one/specs/0001-b.md": whole, "two/research/1.md": "State: open\n", "two/decisions.md": "[a](no.md)", "three/specs/0001-a.md": "Status: overtaken by 0002\n",
			"one/specs/0002-c.md": whole}, Read{5, 1}, []string{"one/specs/0001-b.md:1: the number 0001 is used twice: one/specs/0001-a.md has it", "three/specs/0001-a.md:1: overtaken by 0002, and there is no other",
			"two/research/1.md:1: the name is no NNNN-slug.md", `two/decisions.md:1: a dead link: "no.md"`}},
	} {
		root := t.TempDir()
		put(t, root, tc.files)
		n, all, err := Check(root)
		var got []string
		for _, f := range all {
			got = append(got, fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.What))
		}
		if err != nil || n != tc.n || len(got) != len(tc.want) {
			t.Errorf("%s: %+v, %v, %q", name, n, err, got)
			continue
		}
		for i, w := range tc.want {
			if !strings.HasPrefix(got[i], w) {
				t.Errorf("%s: got %q, want %q", name, got[i], w)
			}
		}
	}
}

// TestBeside: a directory with a page about specs has none.
func TestBeside(t *testing.T) {
	for file, want := range map[string]bool{"docs/specs/README.md": false, "docs/research/0001-a.md": false, "docs/x.md": false, "docs/specs/001-a.md": true, spec: true} {
		root := t.TempDir()
		put(t, root, map[string]string{file: ""})
		if Beside(root) != want {
			t.Errorf("%s: %v", file, !want)
		}
	}
}

func FuzzPaper(f *testing.F) {
	for _, s := range []string{whole, "State: overtaken by [0001](x)", "Status: built `", "Status:\n[a](<>) [b](a(b)c)\n[c]: <", "```\n[a](b)", "[a](%zz)", "Status: approved\n## Log\n## 1. why"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, k := range kinds {
			c := checker{root: ".", papers: map[string]bool{}, names: map[string][]string{".": {"docs"}, "docs": {"specs"}, "docs/specs": {"0001-one.md"}, "docs/research": nil}}
			c.paper(k, k.dir+"/0001-one.md", read(s))
			for _, x := range c.all {
				if x.Line < 1 || x.Line > 1+strings.Count(s, "\n") || x.What == "" || x.Fix == "" {
					t.Errorf("%+v", x)
				}
			}
		}
	})
}
