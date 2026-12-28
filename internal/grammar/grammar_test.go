package grammar

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/develroads/roads/internal/alone"
	"github.com/develroads/roads/internal/text"
)

func TestMain(m *testing.M) { alone.Main(m) }

var scopes = []string{"repo", "ui", "gf256"}

// words are the problems as "line: what".
func words(ps []Problem) (out []string) {
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%d: %s", p.Line, p.What))
	}
	return out
}

// want holds the problems to those named, in this order and no more: each is a line and a part of what is said.
func want(t *testing.T, ps []Problem, want ...string) {
	t.Helper()
	got := words(ps)
	if len(got) != len(want) {
		t.Errorf("got %q, want %q", got, want)
		return
	}
	for i, w := range want {
		line, what, _ := strings.Cut(w, ": ")
		if !strings.HasPrefix(got[i], line+": ") || !strings.Contains(got[i], what) {
			t.Errorf("got %q, want %q", got[i], w)
		}
		if ps[i].Fix == "" {
			t.Errorf("%q, and no word of what to do", got[i])
		}
	}
}

func TestCommit(t *testing.T) {
	const ref = "\n\nSpec: 0001\n"
	for name, tc := range map[string]struct {
		msg  string
		want []string
	}{
		"with a spec":              {"feat(ui): add a tree\n\nWhy.\n\nSpec: 0001\n", nil},
		"three digits":             {"feat(ui): add a tree\n\nSpec: 001", nil},
		"with an issue":            {"feat(ui): add a tree\n\nRefs: #42", nil},
		"that it fixes":            {"refactor(ui): one tree\n\nFixes: #42", nil},
		"no scope":                 {"fix: the build on Windows", nil},
		"a scope with a digit":     {"fix(gf256): the table", nil},
		"a fix that says it all":   {"fix(ui): a key typed while a dialog closes", nil},
		"a test alone":             {"test(ui): the tree's last row", nil},
		"docs":                     {"docs: how a release goes", nil},
		"CRLF":                     {"feat(ui): add a tree\r\n\r\nSpec: 0001\r\n", nil},
		"72, with marks upon them": {"fix(ui): " + strings.Repeat("s\u030c", 63), nil},
		"a cherry-pick":            {"feat(ui): a tree\n\nSpec: 0001\n(cherry picked from commit 0123456)", nil},
		"a folded reference":       {"feat(ui): a tree\n\nSpec:\n 0001", nil},
		"prose like a footer":      {"fix(ui): a key\n\nFixes: the key is lost\nwhen a dialog closes.\n\nSpec: 0001", nil},
		"72 characters, not bytes": {"fix(ui): " + strings.Repeat("š", 63), nil},
		"code first":               {"fix(ui): `Tree` keeps its mark", nil},
		"a word that fixes":        {"fix(ui): a key\n\nFixes the thing, spec or not.\n", nil},

		"no form":              {"Added a tree", []string{"1: is no <type>"}},
		"no such type":         {"feature(ui): add a tree", []string{`1: no such type: "feature"`}},
		"a type's case":        {"Fix(ui): a tree", []string{`1: no such type: "Fix"`}},
		"no such scope":        {"fix(tree): a row", []string{`1: no such scope: "tree"`}},
		"an empty scope":       {"fix(): a row", []string{`1: no such scope: ""`}},
		"an open scope":        {"fix(ui: a row", []string{"1: bracket is not closed"}},
		"no space":             {"fix(ui):a row", []string{"1: one space"}},
		"two spaces":           {"fix(ui):  a row", []string{"1: one space"}},
		"no summary":           {"fix(ui): ", []string{"1: has no summary"}},
		"a capital":            {"fix(ui): A row", []string{"1: begins with a capital"}},
		"a capital, not ASCII": {"fix(ui): Šuma", []string{"1: begins with a capital"}},
		"a period":             {"fix(ui): a row.", []string{"1: ends with a period"}},
		"73 characters":        {"fix(ui): " + strings.Repeat("š", 64), []string{"1: 73 characters"}},
		"no empty line":        {"fix(ui): a row\nand why", []string{"2: under the subject is not empty"}},
		"an escape":            {"fix(ui): a row\n\n\x1b[31mred", []string{"3: nobody can see: U+001B"}},
		"turned around":        {"fix(ui): a row \u202Ex", []string{"1: nobody can see: U+202E"}},
		"a BOM":                {"\ufefffix(ui): a row", []string{"1: nobody can see: U+FEFF", "1: no such type"}},
		"no width":             {"fix(ui): a\u200brow", []string{"1: nobody can see: U+200B"}},
		"not UTF-8":            {"fix(ui): a row\n\n\xff", []string{"3: not UTF-8"}},

		"feat, no reference":     {"feat(ui): add a tree", []string{"0: a feat says where it comes from"}},
		"perf, no reference":     {"perf(ui): a tree\n\nBench: 3 ns -> 2 ns", []string{"0: a perf says where it comes from"}},
		"refactor, no reference": {"refactor(ui): a tree", []string{"0: a refactor says where it comes from"}},
		"two digits":             {"feat(ui): add a tree\n\nSpec: 01", []string{"3: cannot be read: Spec: 01"}},
		"five digits":            {"feat(ui): add a tree\n\nSpec: 00001", []string{"3: cannot be read"}},
		"spec zero":              {"feat(ui): add a tree\n\nSpec: 0000", []string{"3: cannot be read"}},
		"a spec's step":          {"feat(ui): add a tree\n\nSpec: 0001 R1", []string{"3: cannot be read"}},
		"lowercase":              {"feat(ui): add a tree\n\nspec: 0001", []string{"3: cannot be read"}},
		"an issue without #":     {"fix(ui): a tree\n\nFixes: 42", []string{"3: cannot be read"}},
		"two in a line":          {"fix(ui): a tree\n\nRefs: #4, #5", []string{"3: cannot be read"}},
		"no colon":               {"feat(ui): a tree\n\nFixes #42", []string{"3: without its colon"}},

		"perf, no numbers":   {"perf(ui): a tree" + ref, []string{"0: a perf has its numbers"}},
		"perf, words":        {"perf(ui): a tree\n\nBench: slow -> fast\nSpec: 0001", []string{"3: a perf has its numbers"}},
		"perf, one number":   {"perf(ui): a tree\n\nBench: 140 ns\nSpec: 0001", []string{"3: a perf has its numbers"}},
		"perf, with numbers": {"perf(ui): a tree\n\nBench: 210 ns -> 140 ns (M5 Pro)\nSpec: 0001", nil},

		"a break":               {"feat(ui)!: rows by ID\n\nBREAKING CHANGE: `ID` is asked for.\nSpec: 0001", nil},
		"a break, below":        {"feat(ui)!: rows by ID\n\nBREAKING CHANGE:\nask for `ID`,\nand keep it.\nSpec: 0001", nil},
		"a break, folded":       {"feat(ui)!: rows by ID\n\nSpec: 0001\nBREAKING CHANGE:\n  ask for `ID`", nil},
		"a break, too early":    {"feat(ui)!: rows by ID\n\nBREAKING CHANGE: x\n\nSpec: 0001", []string{"3: BREAKING CHANGE, and not in the last"}},
		"a reference, early":    {"feat(ui): a tree\n\nSpec: 0001\n\nAnd why.", []string{"3: a reference, and not in the last"}},
		"a reference in prose":  {"feat(ui): a tree\n\nWhy.\nSpec: 0001", []string{"4: a reference, and not in the last"}},
		"a break, no scope":     {"fix!: rows by ID\n\nBREAKING-CHANGE: `ID` is asked for.", nil},
		"! alone":               {"feat(ui)!: rows by ID" + ref, []string{"0: a ! in the subject, and no line"}},
		"BREAKING alone":        {"feat(ui): rows by ID\n\nBREAKING CHANGE: x\nSpec: 0001", []string{"3: no ! in the subject"}},
		"breaking, small":       {"feat(ui)!: rows by ID\n\nBreaking change: x\nSpec: 0001", []string{"3: does not say what breaks"}},
		"breaking, and no word": {"feat(ui)!: rows by ID\n\nBREAKING CHANGE:\nSpec: 0001", []string{"3: does not say what breaks"}},

		"attribution":            {"fix(ui): a row\n\nCo-Authored-By: A <a@example.com>", []string{"3: who or what helped"}},
		"attribution, small":     {"fix(ui): a row\n\nassisted-by: A tool", []string{"3: who or what helped"}},
		"attribution, moved in":  {"fix(ui): a row\n\n  Generated-By : A tool", []string{"3: who or what helped"}},
		"attribution, a robot":   {"fix(ui): a row\n\n🤖 Generated with [A tool](https://example.com)", []string{"3: who or what helped"}},
		"attribution, a link":    {"fix(ui): a row\n\nGenerated with [A tool](https://example.com)", []string{"3: who or what helped"}},
		"attribution, a key":     {"fix(ui): a row\n\nMade-By: A\nGenerated-with: B", []string{"3: who or what helped", "4: who or what helped"}},
		"attribution, a face":    {"fix(ui): a row\n\n🤖 did it", []string{"3: who or what helped"}},
		"perf, a small key":      {"perf(ui): a tree\n\nbench: 2 ns -> 1 ns\nSpec: 0001", []string{"3: a perf has its numbers"}},
		"attribution, developed": {"fix(ui): a row\n\nCo-Developed-By: A", []string{"3: who or what helped"}},
		"attribution, made with": {"fix(ui): a row\n\nMade-with: Cursor", []string{"3: who or what helped"}},
		"attribution, an item":   {"fix(ui): a row\n\n- Co-Authored-By: A", []string{"3: who or what helped"}},
		"attribution, as stored": {"fix(ui): a row\n\n# Co-Authored-By: A", []string{"3: who or what helped"}},
		"attribution, no link":   {"fix(ui): a row\n\nGenerated with Claude Code", []string{"3: who or what helped"}},
		"attribution, said":      {"fix(ui): a row\n\nWhy. This was written with the help of Copilot.", []string{"3: who or what helped"}},
		"attribution, by Cursor": {"fix(ui): a row\n\nMade by Cursor, mostly.", []string{"3: who or what helped"}},
		"attribution, an AI":     {"fix(ui): a row\n\nGenerated by an AI", []string{"3: who or what helped"}},
		"honest, go generate":    {"fix(ui): a row\n\nthe table generated with go generate", nil},
		"honest, a cursor":       {"fix(ui): a row\n\nThe escapes generated by cursor moves, and a call made with Cursor.Move.", nil},
		"honest, a review":       {"fix(ui): a row\n\nReviewed-by: A", nil},
		"honest, a code":         {"fix(ui): a row\n\nMade with aim, built with airflow.", nil},
		"attribution, a session": {"fix(ui): a row\n\nClaude-Session: https://example.com", []string{"3: who or what helped"}},
		"generated, in words":    {"fix(ui): a row\n\nThe table is\ngenerated with go run ./gen now.", nil},

		"a merge":            {"Merge branch 'trunk' into feat/ui/0005-flex-grid", nil},
		"a pull":             {"Merge remote-tracking branch 'origin/trunk'", nil},
		"no merge of git's":  {"Merge the two trees", []string{"1: is no <type>"}},
		"a revert":           {"Revert \"feat(ui): add a tree that has a very long name and so is past the seventy-two characters\"\n\nThis reverts commit 0123456.", nil},
		"a revert, credited": {"Revert \"feat(ui): add a tree\"\n\nCo-Authored-By: A", []string{"3: who or what helped"}},
		"a merged tag":       {"Merge tag 'v0.1.0' into x", nil},
		"revert, in words":   {"Revert the tree", []string{"1: is no <type>"}},
		"a fixup":            {"fixup! feat(ui): add a tree", nil},
		"a squash":           {"squash! feat(ui): add a tree", nil},
		"no fixup":           {"fixup the tree", []string{"1: is no <type>"}},
		"all at once": {"Feat(tree)!: Added it.\nand more\nSpec: 1\nCo-Authored-By: A", []string{`1: type: "Feat"`, `1: scope: "tree"`,
			"1: capital", "1: period", "2: not empty", "4: helped", "0: no line that says what breaks"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, ps := Commit([]byte(tc.msg), Rules{Scopes: scopes, Papers: true})
			want(t, ps, tc.want...)
		})
	}
}

// TestCleaned: a message is judged as git will store it, and refused where nobody can tell what that is.
func TestCleaned(t *testing.T) {
	const good, diff = "fix(ui): a key\n", "# Do not modify\ndiff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-Spec: 7\n+Co-Authored-By: x\n\\ No newline\n"
	cut := "# " + scissors + "\n"
	edited := Cleaning{Comment: "#", Scissors: "#", Edited: true}
	kept := Cleaning{Scissors: "#"} // -m
	semi := Cleaning{Comment: ";;", Scissors: ";;", Edited: true}
	always := Cleaning{Scissors: "#", Cuts: true}
	for name, tc := range map[string]struct {
		msg   string
		clean Cleaning
		want  []string
	}{
		"git's comments":         {"\n" + good + "# Please enter\n#\tCo-Authored-By: x\n", edited, nil},
		"a squash's":             {"# This is a combination of 2 commits.\n" + good, edited, nil},
		"only comments":          {"\n# x\n", edited, []string{"0: is empty"}},
		"a reference as comment": {"feat(ui): a tree\n\n# Spec: 0001", edited, []string{"0: a feat says where"}},
		"-m keeps a credit":      {good + "\n# Co-Authored-By: X <x@example.com>", kept, []string{"3: who or what helped"}},
		"-m keeps a first line":  {"# WIP Nonsense.\n" + good, kept, []string{"1: is no <type>", "2: not empty"}},
		"another comment":        {good + ";; Please enter\n", semi, nil},
		"another, and # is text": {good + "\n#4 is the one.\n;; x\n", semi, nil},
		"commit -v":              {good + cut + diff, edited, nil},
		"commit -v, another":     {good + ";; " + scissors + "\ndiff --git a/x b/x\n", semi, nil},
		"typed below the diff":   {good + cut + diff + "Co-Authored-By: x\n", edited, []string{"2: a scissors line", "4: not empty", "10: helped", "12: helped"}},
		"typed scissors":         {good + "\n" + cut + "Co-Authored-By: x\n", edited, []string{"3: a scissors line", "4: helped"}},
		"scissors by -m":         {good + "\n" + cut + "below\n", kept, []string{"3: a scissors line"}},
		"a diff by -m":           {good + "\n" + cut + diff, kept, []string{"3: a scissors line", "11: a line that names who or what helped"}},
		"other scissors":         {good + "\nx " + scissors + "\nbelow\n", edited, nil},
		"stored, a blank before": {good + "\n " + scissors + "\nbelow\n", Cleaning{}, nil},
		"scissors that cut":      {good + "\n" + cut + "Co-Authored-By: x\n", always, nil},
		"stored scissors":        {good + "\n" + cut + "below\n", Cleaning{}, nil},
		"verbatim, a blank":      {"\n" + good, Cleaning{Verbatim: true}, []string{"1: is no <type>", "2: not empty"}},
		"verbatim, a return":     {"fix(ui): a key\r\n", Cleaning{Verbatim: true}, []string{"1: U+000D"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, ps := Commit([]byte(tc.msg), Rules{Scopes: scopes, Papers: true, Cleaning: tc.clean})
			want(t, ps, tc.want...)
		})
	}
}

func TestMessage(t *testing.T) {
	m, ps := Commit([]byte("feat(ui)!: rows by ID\n\nBREAKING CHANGE: x\nSpec: 005\nRefs: #7\nFixes: #8\nCo-Authored-By: A\n <a@example.com>\nAssisted-by: B"), Rules{Scopes: scopes, Papers: true, Contributor: true})
	want(t, ps)
	if m.Kind != Change || m.Type != "feat" || m.Scope != "ui" || !m.Breaks || !slices.Equal(m.Credits, []string{"Co-Authored-By: A <a@example.com>", "Assisted-by: B"}) {
		t.Errorf("%+v", m)
	}
	four, _ := Commit([]byte("fix: x\n\nSpec: 0005"), Rules{})
	if !slices.Equal(m.Refs, []Ref{{Spec, "", 5}, {Refs, "", 7}, {Fixes, "", 8}}) || m.Refs[0] != four.Refs[0] || m.Refs[0].String() != "Spec: 0005" || m.Refs[2].String() != "Fixes: #8" {
		t.Errorf("%v", m.Refs)
	}
	for msg, kind := range map[string]Kind{"Merge branch 'x'": Merge, "Merge branches 'x' and 'y'": Merge, "Merge commit 'x'": Merge, "Merge commits 'x' and 'y'": Merge,
		"Merge remote-tracking branch 'x'": Merge, "Merge pull request #1 from x/y": Merge, "Revert \"x\"": Revert, "Reapply \"x\"": Revert, "amend! x": Fixup, "fix: x": Change} {
		if m, _ := Commit([]byte(msg), Rules{}); m.Kind != kind {
			t.Errorf("%q is %d", msg, m.Kind)
		}
	}
	m, _ = Commit([]byte("feat: x\n\nCo-Authored-By: A\nand more.\n\nMade-with: B\n Assisted-by: C\n\nBREAKING CHANGE: x"), Rules{Contributor: true})
	if !m.Breaks || !slices.Equal(m.Credits, []string{"Co-Authored-By: A", "Made-with: B", "Assisted-by: C"}) {
		t.Errorf("%+v", m)
	}
	// a merge with words of one's own is a merge
	if m, ps := Commit([]byte("feat(ui): add a tree"), Rules{Merging: true}); m.Kind != Merge || len(ps) > 0 {
		t.Errorf("%+v, %v", m, ps)
	}
}

// TestNoPapers: where no spec stands beside the code, a change says why in its own words or by an issue, and a branch needs no number.
func TestNoPapers(t *testing.T) {
	for msg, wants := range map[string][]string{
		"feat(ui): a tree\n\nRows were flat.":                        nil,
		"fix(ui): a key\n\nFixes: #42":                               nil,
		"fix(ui): a key\n\nRefs: #42":                                nil,
		"refactor(ui): a tree\n\nSpec: roads/0001":                   nil,
		"refactor(ui): a tree\n\nSpec: two-words/001":                nil,
		"docs: how a release goes":                                   nil,
		"test(ui): the tree's last row":                              nil,
		"chore: tidy":                                                nil,
		"feat(ui): a tree":                                           {"0: a feat says why"},
		"fix(ui): a key":                                             {"0: a fix says why"},
		"refactor(ui): a tree":                                       {"0: a refactor says why"},
		"perf(ui): a tree\n\nBench: 3 ns -> 2 ns":                    {"0: a perf says why"},
		"perf(ui): a tree\n\nLess is copied.\n\nBench: 3 ns -> 2 ns": nil,
		"fix(ui): a key\n\nCo-authored-by: A":                        {"3: helped", "0: a fix says why"},
		"fix(ui): a key\n\n- Co-authored-by: A":                      {"3: helped", "0: a fix says why"},
		"feat(ui): a tree\n\nSpec: 0001":                             nil,
		"docs: a page\n\nSpec: 005":                                  nil,
		"feat(ui): a tree\n\nSpec: Roads/0001":                       {"3: cannot be read"},
		"feat(ui): a tree\n\nSpec: a/b/0001":                         {"3: cannot be read"},
		"feat(ui): a tree\n\nSpec: roads/0000":                       {"3: cannot be read"},
		"feat(ui): a tree\n\nSpec: roads/1":                          {"3: cannot be read"},
		"feat(ui): a tree\n\nFixes: a/42":                            {"3: cannot be read"},
	} {
		_, ps := Commit([]byte(msg), Rules{Scopes: scopes})
		want(t, ps, wants...)
	}
	m, ps := Commit([]byte("feat(ui): a tree\n\nSpec: roads/001"), Rules{Scopes: scopes, Papers: true})
	if want(t, ps); len(m.Refs) != 1 || m.Refs[0].String() != "Spec: roads/0001" {
		t.Errorf("%v", m.Refs)
	}
	_, ps = Commit([]byte("feat(ui): a tree\n\nSpec: roads/0001\n\nWhy."), Rules{Scopes: scopes, Papers: true})
	want(t, ps, "3: a reference, and not in the last")

	for name, wants := range map[string][]string{
		"feat/ui/flex-grid":      nil,
		"fix/ui/lost-key-in-ui":  nil,
		"fix/ui/i42-lost-key":    nil,
		"feat/ui/0005-flex-grid": nil,
		"feat/ui/xxx-flex-grid":  nil,
		"feat/ui/grid":           {`0: "grid" is not two to four words`},
		"feat/ui/a-b-c-d-e":      {"0: is not two to four words"},
		"feat/ui/i42-grid":       {`0: "grid" is not two to four words`},
		"feat/ui/0000-flex-grid": {`0: "0000" is no spec`},
		"flex-grid":              {"0: three parts"},
	} {
		want(t, Branch(name, scopes, false), wants...)
	}
	if ps := Branch("x", scopes, false); !strings.Contains(ps[0].Fix, "feat/ui/flex-grid;") {
		t.Error(ps[0].Fix)
	}
}

func TestBranch(t *testing.T) {
	for name, wants := range map[string][]string{
		"feat/ui/0005-flex-grid":        nil,
		"feat/ui/005-flex-grid":         nil,
		"fix/ui/i42-lost-key":           nil,
		"fix/ui/xxx-lost-key-in-dialog": nil,
		"perf/gf256/xxx-the-table":      nil,
		"feat/ui/xxx-flex-grid":         {"0: xxx is neither"},
		"flex-grid":                     {"0: three parts"},
		"feat/ui/x/0005-flex-grid":      {"0: three parts"},
		"spec/005-flex-grid":            {"0: three parts"},
		"feature/ui/0005-flex-grid":     {`0: no such type: "feature"`},
		"feat/tree/0005-flex-grid":      {`0: no such scope: "tree"`},
		"feat//0005-flex-grid":          {`0: no such scope: ""`},
		"feat/ui/05-flex-grid":          {`0: "05" is no spec`},
		"feat/ui/0000-flex-grid":        {`0: "0000" is no spec`},
		"feat/ui/i0-flex-grid":          {`0: "i0" is no spec`},
		"feat/ui/flex-grid-one":         {`0: "flex" is no spec`},
		"feat/ui/0005-grid":             {`0: "grid" is not two to four words`},
		"feat/ui/0005-a-b-c-d-e":        {"0: is not two to four words"},
		"feat/ui/0005-Flex-grid":        {"0: is not two to four words"},
		"feat/ui/0005":                  {`0: "" is not two to four words`},
		"Feat/tree/5-grid":              {"0: type", "0: scope", "0: is no spec", "0: words"},
	} {
		t.Run(strings.ReplaceAll(name, "/", "|"), func(t *testing.T) { want(t, Branch(name, scopes, true), wants...) })
	}
}

// FuzzCommit: whatever the bytes, no message is taken that a reader of the log could not trust.
func FuzzCommit(f *testing.F) {
	for _, s := range []string{"feat(ui)!: rows\n\nBREAKING CHANGE: x\nSpec: 0001", "\ufefffix: x\r\n", "perf(ui): x\n\nBench: 1 -> 2\nRefs: #1", "# x\n\nMerge branch 'x'", "a(b)!:\n:", "(:", "!:", "fix(ui)):  x.", "Spec #1\n🤖", "\xff\n# " + scissors} {
		f.Add([]byte(s), false, uint8(len(s)))
	}
	f.Fuzz(func(t *testing.T, b []byte, contributor bool, clean uint8) {
		c := Cleaning{Edited: clean&1 != 0, Cuts: clean&2 != 0, Verbatim: clean&4 != 0, Comment: []string{"", "#"}[clean>>3&1], Scissors: []string{"", "#"}[clean>>4&1]}
		m, ps := Commit(b, Rules{Scopes: scopes, Papers: true, Contributor: contributor, Cleaning: c})
		for i, p := range ps {
			if p.Line < 0 || p.Line > 1+strings.Count(string(b), "\n") || p.What == "" || p.Fix == "" {
				t.Errorf("%+v", p)
			}
			if i > 0 && p.Line != 0 && (ps[i-1].Line == 0 || ps[i-1].Line > p.Line) {
				t.Errorf("out of order: %v", words(ps))
			}
		}
		if len(ps) > 0 {
			return
		}
		if !utf8.ValidString(m.Subject) || strings.ContainsAny(m.Subject, "\x1b\r\n") || !contributor && len(m.Credits) > 0 {
			t.Errorf("taken: %+v", m)
		}
		if m.Kind == Change && (!slices.Contains(Types, m.Type) || m.Scope != "" && !slices.Contains(scopes, m.Scope) || text.Seen(m.Subject) > MaxSubject ||
			!strings.HasPrefix(m.Subject, m.Type) || m.Type == "feat" && len(m.Refs) == 0) {
			t.Errorf("taken: %+v", m)
		}
	})
}

func FuzzBranch(f *testing.F) {
	for _, s := range []string{"feat/ui/0005-flex-grid", "fix/ui/i42-a-b", "//", "feat/ui/-", "feat/ui/xxx-a-b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(Branch(s, scopes, false)) == 0 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-/") != "" {
			t.Errorf("taken: %q", s)
		}
	})
}

func BenchmarkCommit(b *testing.B) {
	msg := []byte("feat(ui): add a tree\n\nRows that open and close, and why they do.\n\nSpec: 0001\n")
	b.ReportAllocs()
	for b.Loop() {
		Commit(msg, Rules{Scopes: scopes, Papers: true})
	}
}

// TestFooters: the last paragraph is given as it stands, a folded one whole, where it is one of footers.
func TestFooters(t *testing.T) {
	for in, want := range map[string][]string{
		"feat: x\n\nWhy.\n\nSpec: 005\nReviewed-by: A\n  <a@example.com>\nBREAKING CHANGE: all\nof it": {"Spec: 005", "Reviewed-by: A <a@example.com>", "BREAKING CHANGE: all of it"},
		"feat: x\n\nSpec: 0005\n\nand more": nil,
		"feat: x\n\nSpec 0005\nFixes: #7":   {"Fixes: #7"},
		"feat: x":                           nil,
	} {
		if m, _ := Commit([]byte(in), Rules{}); !slices.Equal(m.Footers, want) {
			t.Errorf("%q: %q", in, m.Footers)
		}
	}
}
