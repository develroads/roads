package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/develroads/iskra"
	"github.com/develroads/iskra/term"

	"github.com/develroads/roads/internal/changes"
	"github.com/develroads/roads/internal/config"
	"github.com/develroads/roads/internal/docs"
	"github.com/develroads/roads/internal/git"
	"github.com/develroads/roads/internal/grammar"
)

// maxMessage is the longest message that is read: git's own with a diff below it (commit -v) are far under it.
const maxMessage = 16 << 20

var stdin io.Reader = os.Stdin

// refused answers a line that iskra refused, as JSON where the line asked for JSON before it went wrong.
func refused(c *iskra.Ctx) int {
	if c.Mode() == iskra.JSON {
		c.ErrOut.Write(iskra.AppendErrorJSON(nil, c))
	} else {
		c.ErrOut.Write(iskra.AppendError(nil, c))
	}
	return 2
}

// fail says why a command could not do its work.
func fail(c *iskra.Ctx, code string, err error, fix string) int {
	c.ErrOut.Write(iskra.AppendFault(nil, c, iskra.Why{Code: code, Message: safe(err.Error()), Fix: fix}))
	return 1
}

const mendSettings = "mend it; docs/roads-json.md of github.com/develroads/roads says what it may hold"

// settings are the repository's; ok is false where they cannot be read, which is then told.
func settings(c *iskra.Ctx) (root string, conf config.Config, ok bool) {
	root, conf, err := config.Load(".")
	if err != nil {
		fix := mendSettings
		if errors.Is(err, config.ErrNone) {
			fix = `write one at the repository's top: {"module": "github.com/develroads/x", "scopes": ["repo"]}`
		}
		fail(c, "settings", err, fix)
	}
	return root, conf, err == nil
}

// safe is s with nothing in it that moves a terminal's cursor; its lines stay lines.
func safe(s string) string { return string(term.AppendSafeString(nil, s, term.Tab|term.Newline)) }

func runCommit(c *iskra.Ctx) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	b, err := message(commit.file)
	if err != nil {
		return fail(c, "input", err, "roads commit <file>, or - for standard input")
	}
	merging, err := git.Merging(root)
	if err != nil {
		return fail(c, "git", err, "git status")
	}
	clean, err := cleaning(root, b)
	if err != nil {
		return fail(c, "git", err, "git config --list")
	}
	m, ps := grammar.Commit(b, grammar.Rules{Scopes: conf.Scopes, Papers: docs.Beside(root), Contributor: commit.contributor || os.Getenv("ROADS_CONTRIBUTOR") == "1", Merging: merging, Cleaning: clean})
	if m.Kind == grammar.Merge || m.Kind == grammar.Fixup {
		at, err := git.Branch(root)
		if err != nil {
			return fail(c, "git", err, "git status")
		}
		if at == git.Trunk && m.Kind == grammar.Merge {
			ps = append(ps, grammar.Problem{What: "a merge on trunk, which is a straight line: one commit a branch", Fix: "git merge --abort, then git merge --squash <branch>"})
		} else if at == git.Trunk {
			ps = append(ps, grammar.Problem{What: "a fixup on trunk, where nothing is folded any more", Fix: "make it a commit of its own"})
		}
	}
	if m.Breaks {
		told, err := changes.Repo{Root: root, Module: conf.Module, Library: conf.Library}.Breaks(git.Trunk)
		if err != nil {
			ps = append(ps, grammar.Problem{What: "something breaks, and whether a changeset says so cannot be told: " + err.Error(), Fix: "mend that first"})
		} else if !told {
			ps = append(ps, grammar.Problem{What: "something breaks, and no new changeset in this commit or before it on the branch says so",
				Fix: "roads change --breaking changed '<what breaks, and what to do about it>', and git add it"})
		}
	}
	return answer(c, "subject", m.Subject, ps)
}

// cleaning is what git will do to the message once its hook is done. A hook is told that no editor was opened by GIT_EDITOR=: (git's
// hooks.c and commit.c); then the message is kept but for its blanks, and lines of comment are text. What was given to git on the command
// line, such as --cleanup, no hook is told. Standard input is a message as git has stored it.
func cleaning(root string, message []byte) (c grammar.Cleaning, err error) {
	if commit.file == "-" {
		return c, nil
	}
	set, err := git.Cleaning(root)
	if err != nil {
		return c, err
	}
	comment := set.Comment
	if comment == "auto" { // the one git took is at the head of what it wrote last
		comment = "#"
		above, _, _ := strings.Cut(string(message), " ------------------------ >8 ---")
		last := strings.TrimSpace(above[strings.LastIndexByte(strings.TrimRight(above, " \r\n"), '\n')+1:])
		if last != "" && strings.Contains("#;@!$%^&|:", last[:1]) {
			comment = last[:1]
		}
	}
	c.Edited = os.Getenv("GIT_EDITOR") != ":"
	c.Scissors = comment
	c.Verbatim = set.Mode == "verbatim"
	c.Cuts = set.Verbose || set.Mode == "scissors" && c.Edited
	if set.Mode == "strip" || (set.Mode == "" || set.Mode == "default") && c.Edited {
		c.Comment = comment
	}
	return c, nil
}

func message(file string) ([]byte, error) {
	in := stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		in = f
	}
	b, err := io.ReadAll(io.LimitReader(in, maxMessage+1))
	if err == nil && len(b) > maxMessage {
		err = fmt.Errorf("the message is longer than %d MB", maxMessage>>20)
	}
	return b, err
}

func runBranch(c *iskra.Ctx) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	name := branch.name
	if name == "" {
		var err error
		if name, err = git.Branch(root); err != nil {
			return fail(c, "git", err, "git status")
		}
		if name == "" { // a rebase, a bisect: there is no name to hold to anything
			return answer(c, "branch", "", nil)
		}
	}
	if name == git.Trunk {
		return answer(c, "branch", name, nil)
	}
	return answer(c, "branch", name, grammar.Branch(name, conf.Scopes, docs.Beside(root)))
}

// answer tells what is wrong with a message or a name, called what in JSON. Nothing wrong is nothing said: a hook runs at every commit.
func answer(c *iskra.Ctx, what, name string, ps []grammar.Problem) int {
	code := 0
	if len(ps) > 0 {
		code = 1
	}
	if c.Mode() == iskra.JSON {
		b := append(strconv.AppendBool([]byte(`{"ok":`), code == 0), `,"`+what+`":`...)
		b = append(iskra.AppendJSONString(b, name), `,"problems":[`...)
		for i, p := range ps {
			if i > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendInt(append(b, `{"line":`...), int64(p.Line), 10)
			b = iskra.AppendJSONString(append(b, `,"what":`...), p.What)
			b = append(iskra.AppendJSONString(append(b, `,"fix":`...), p.Fix), '}')
		}
		c.Out.Write(append(b, "]}\n"...))
		return code
	}
	if code == 0 {
		return 0
	}
	tell(c, "refused", name, ps)
	return code
}

// tell writes what is wrong with name, each with what to do about it.
func tell(c *iskra.Ctx, how, name string, ps []grammar.Problem) {
	b := append(c.AppendPath(nil), ": "+how...)
	if name != "" {
		b = append(b, ": "+safe(name)...)
	}
	b = append(b, '\n')
	for _, p := range ps {
		b = append(b, "  "...)
		if p.Line > 0 {
			b = append(strconv.AppendInt(append(b, "line "...), int64(p.Line), 10), ": "...)
		}
		b = append(b, strings.ReplaceAll(safe(p.What), "\n", "\n  | ")+"\n    "+safe(p.Fix)+"\n"...)
	}
	c.ErrOut.Write(b)
}

func runChange(c *iskra.Ctx) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	text := strings.Join(change.text, " ")
	var file string
	var err error
	if change.dryRun {
		var s string
		if file, s, err = changes.New(change.kind, change.breaking, text); err == nil && c.Mode() != iskra.JSON {
			fmt.Fprint(c.Out, "not written: .changes/"+file+".md\n\n"+safe(s))
		}
		file = ".changes/" + file + ".md"
	} else {
		file, err = changes.Repo{Root: root, Module: conf.Module, Library: conf.Library}.Add(change.kind, change.breaking, text)
		if err == nil && c.Mode() != iskra.JSON {
			fmt.Fprintln(c.Out, "written, to be edited at will: "+file)
		}
	}
	if err != nil {
		return fail(c, "input", err, "roads change --help")
	}
	if c.Mode() == iskra.JSON {
		b := append(iskra.AppendJSONString([]byte(`{"file":`), file), `,"written":`...)
		c.Out.Write(append(strconv.AppendBool(b, !change.dryRun), "}\n"...))
	}
	return 0
}

func runChanges(c *iskra.Ctx) int {
	root, conf, ok := settings(c)
	if !ok {
		return 1
	}
	s, err := changes.Repo{Root: root, Module: conf.Module, Library: conf.Library}.Check(changesBase)
	if err != nil {
		return fail(c, "input", err, "mend what is named")
	}
	if len(s.Unused) > 0 {
		return fail(c, "settings", fmt.Errorf(`"library" in %s names what holds no Go file of the library: %s`, config.Name, strings.Join(s.Unused, ", ")),
			"mend the path, or take it out")
	}
	code := 0
	if len(s.Missing) > 0 {
		code = 1
	}
	switch {
	case c.Mode() == iskra.JSON:
		b := strconv.AppendBool([]byte(`{"ok":`), code == 0)
		b = append(strconv.AppendInt(append(b, `,"unreleased":`...), int64(len(s.All)), 10), `,"missing":[`...)
		for i, f := range s.Missing {
			if i > 0 {
				b = append(b, ',')
			}
			b = iskra.AppendJSONString(b, f)
		}
		c.Out.Write(append(b, "]}\n"...))
	case code != 0:
		fmt.Fprintf(c.ErrOut, "roads changes: the library changes without a changeset: %s\n    roads change <kind> '<what a user has to know>'; the kinds: %s, or none with the reason\n",
			safe(strings.Join(s.Missing, ", ")), strings.Join(changes.Kinds, ", "))
	default:
		fmt.Fprintf(c.Out, "changes: %d unreleased, all read\n", len(s.All))
	}
	return code
}

func runDocs(c *iskra.Ctx) int {
	root, _, err := config.Load(".")
	if errors.Is(err, config.ErrNone) { // a repository of papers has none
		if root, err = git.Run(".", "rev-parse", "--show-toplevel"); err != nil {
			return fail(c, "git", err, "git status")
		}
	} else if err != nil {
		return fail(c, "settings", err, mendSettings)
	}
	n, all, err := docs.Check(root)
	if err != nil {
		return fail(c, "docs", err, "write a README.md; papers are docs/specs/0001-<slug>.md and docs/research/0001-<slug>.md")
	}
	code := 0
	if len(all) > 0 {
		code = 1
	}
	if c.Mode() == iskra.JSON {
		b := strconv.AppendBool([]byte(`{"ok":`), code == 0)
		b = strconv.AppendInt(append(b, `,"papers":`...), int64(n.Papers), 10)
		b = append(strconv.AppendInt(append(b, `,"pages":`...), int64(n.Pages), 10), `,"findings":[`...)
		for i, f := range all {
			if i > 0 {
				b = append(b, ',')
			}
			b = iskra.AppendJSONString(append(b, `{"file":`...), f.File)
			b = strconv.AppendInt(append(b, `,"line":`...), int64(f.Line), 10)
			b = iskra.AppendJSONString(append(b, `,"what":`...), f.What)
			b = append(iskra.AppendJSONString(append(b, `,"fix":`...), f.Fix), '}')
		}
		c.Out.Write(append(b, "]}\n"...))
		return code
	}
	for _, f := range all {
		fmt.Fprintf(c.Out, "%s:%d: %s\n    %s\n", safe(f.File), f.Line, safe(f.What), safe(f.Fix))
	}
	if code == 0 {
		fmt.Fprintf(c.Out, "docs: %d papers and the links of %d other pages read, nothing wrong\n", n.Papers, n.Pages)
	}
	return code
}
