// Package grammar holds a commit's message and a branch's name to our rules (CONTRIBUTING.md). It is given bytes and settings and asks nobody:
// what git knows (is this trunk, is there a changeset) is its caller's to add.
package grammar

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/develroads/roads/internal/text"
)

// Types are the types of a commit and of a branch.
var Types = []string{"feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore"}

// MaxSubject is the most characters a subject has.
const MaxSubject = 72

// Problem is one thing wrong, and what to do about it.
type Problem struct {
	Line int // of the message, from 1; 0 where it is no line's
	What string
	Fix  string
}

// Kind is what a message is, by the subject git writes.
type Kind uint8

const (
	Change Kind = iota // a change of ours: all the rules hold
	Merge
	Revert // Revert "…", Reapply "…"
	Fixup  // fixup!, squash!, amend!: folded into another before it lands
)

// RefKind is what a reference points to.
type RefKind uint8

const (
	Spec RefKind = iota
	Refs
	Fixes
)

// Ref is a footer that says where a change comes from. Spec: 005 and Spec: 0005 are the same one.
type Ref struct {
	Kind RefKind
	Of   string // the project of a spec that is kept elsewhere, "" for one of this repository
	N    int
}

// String is the footer as we write it: a spec's number with four digits.
func (r Ref) String() string {
	switch r.Kind {
	case Spec:
		if r.Of != "" {
			return fmt.Sprintf("Spec: %s/%04d", r.Of, r.N)
		}
		return fmt.Sprintf("Spec: %04d", r.N)
	case Refs:
		return fmt.Sprintf("Refs: #%d", r.N)
	}
	return fmt.Sprintf("Fixes: #%d", r.N)
}

// Message is a commit's message, read.
type Message struct {
	Kind    Kind
	Subject string
	Type    string
	Scope   string // "" where there is none
	Breaks  bool   // by its ! or its footer
	Refs    []Ref
	Credits []string // the lines that name who or what helped
	Footers []string // the last paragraph, a footer each, where it is one of footers
}

// Rules are what a repository and the moment add.
type Rules struct {
	Scopes      []string
	Papers      bool // the repository has its specs beside the code: a change names its own
	Contributor bool // the message is a contributor's: who and what helped may be named
	Merging     bool // git is making a merge, whatever the subject says
	Cleaning    Cleaning
}

// Cleaning is what git will do to a message after its hook has seen it. The zero value is a message as it is stored, where nothing more is
// taken away.
type Cleaning struct {
	Comment  string // how a line begins that git leaves out; "" where it leaves none out
	Scissors string // what stands before the scissors on their line; "" where there can be none
	Edited   bool   // a person had it in an editor, so git may have written into it
	Cuts     bool   // git is known to cut at the scissors
	Verbatim bool   // git takes away nothing at all, not even blanks at a line's end
}

// Commit reads a message, judges what git will store of it, and tells all that is wrong with it at once.
func Commit(b []byte, rules Rules) (m Message, problems []Problem) {
	tell := func(line int, what, fix string) { problems = append(problems, Problem{line, what, fix}) }
	lines, doubt := rules.Cleaning.clean(b)
	if doubt > 0 {
		tell(doubt, "a scissors line: git may keep what is below it, or not, and that cannot be told from here", "take the line out, and what is below it")
	}
	for _, l := range lines {
		if _, r, found := text.Hidden(l.text); found && r == utf8.RuneError {
			tell(l.n, "bytes that are not UTF-8", "write the message in UTF-8")
		} else if found {
			tell(l.n, fmt.Sprintf("a character nobody can see: %U", r), "take it out")
		}
	}
	if len(lines) == 0 {
		tell(0, "the message is empty", "<type>(<scope>): <summary>")
		return m, problems
	}
	head, rest := lines[0], lines[1:]
	m.Subject = head.text
	m.Kind = kindOf(head.text)
	if rules.Merging {
		m.Kind = Merge
	}

	f := read(rest)
	m.Refs, m.Breaks, m.Footers = f.refs, f.breaks > 0, f.all
	for i, l := range rest {
		if !credits(l.text) {
			continue
		}
		credit := strings.TrimSpace(l.text)
		for _, more := range rest[i+1:] {
			if !folded(more.text) || credits(more.text) {
				break
			}
			credit += " " + strings.TrimSpace(more.text)
		}
		m.Credits = append(m.Credits, credit)
		if !rules.Contributor {
			tell(l.n, "a line that names who or what helped: "+credit,
				"take it out: our own commits have none. On a contributor's commit it stays: --contributor, or ROADS_CONTRIBUTOR=1")
		}
	}
	if m.Kind != Change {
		return m, sorted(problems)
	}

	bang := m.subject(head, rules.Scopes, tell)
	m.Breaks = m.Breaks || bang
	if len(rest) > 0 && strings.TrimSpace(rest[0].text) != "" {
		tell(rest[0].n, "the line under the subject is not empty", "leave one line empty between the subject and the body")
	}
	problems = append(problems, f.problems...)
	const together = "footers stand together in the last paragraph, with nothing else in it"
	switch {
	case bang && f.breaks == 0 && !f.breakTold:
		if f.strayBreak > 0 {
			tell(f.strayBreak, "BREAKING CHANGE, and not in the last paragraph", together)
		} else {
			tell(0, "a ! in the subject, and no line that says what breaks", "add to the last lines: BREAKING CHANGE: <what breaks, and what to do about it>")
		}
	case !bang && f.breaks > 0:
		tell(f.breaks, "BREAKING CHANGE, and no ! in the subject", "put a ! before the colon: "+example(m.Type, m.Scope, true))
	}
	if !rules.Papers {
		if slices.Contains([]string{"feat", "fix", "perf", "refactor"}, m.Type) && len(f.refs) == 0 && !f.refTold && !f.prose {
			tell(0, "a "+m.Type+" says why, and this one does not", "a sentence or two under the subject, after an empty line; or a last line that names the issue: Fixes: #42 or Refs: #42")
		}
	} else if slices.Contains([]string{"feat", "perf", "refactor"}, m.Type) && len(f.refs) == 0 && !f.refTold {
		if f.strayRef > 0 {
			tell(f.strayRef, "a reference, and not in the last paragraph", together)
		} else {
			tell(0, "a "+m.Type+" says where it comes from, and this one does not", "add a last paragraph: Spec: 0001, Refs: #42 or Fixes: #42")
		}
	}
	if m.Type == "perf" && !f.bench {
		tell(f.benchLine, "a perf has its numbers: Bench: <before> -> <after>", "both from one run, the machine named: Bench: 210 ns -> 140 ns (M5 Pro)")
	}
	return m, sorted(problems)
}

// sorted puts them in the message's order, those of no line last.
func sorted(ps []Problem) []Problem {
	slices.SortStableFunc(ps, func(a, b Problem) int {
		if (a.Line == 0) != (b.Line == 0) {
			return b.Line - a.Line
		}
		return a.Line - b.Line
	})
	return ps
}

type line struct {
	n    int
	text string
}

// scissors is what git writes above the diff of commit -v.
const scissors = "------------------------ >8 ------------------------"

// clean does what git will. doubt is the line of scissors of which nobody can say whether git cuts there; all is then kept, and judged.
func (c Cleaning) clean(b []byte) (out []line, doubt int) {
	var all []line
	for l := range bytes.SplitSeq(b, []byte("\n")) {
		t := string(l)
		if !c.Verbatim {
			t = strings.TrimRight(t, " \t\r\v\f")
		}
		all = append(all, line{len(all) + 1, t})
	}
	if c.Scissors != "" {
		if i := slices.IndexFunc(all, func(l line) bool { return l.text == c.Scissors+" "+scissors }); i >= 0 {
			if c.Cuts || c.Edited && c.isDiff(all[i+1:]) {
				all = all[:i]
			} else {
				doubt = all[i].n
			}
		}
	}
	for _, l := range all {
		if c.Comment == "" || !strings.HasPrefix(l.text, c.Comment) {
			out = append(out, l)
		}
	}
	if !c.Verbatim {
		for len(out) > 0 && out[0].text == "" {
			out = out[1:]
		}
	}
	for len(out) > 0 && out[len(out)-1].text == "" {
		out = out[:len(out)-1]
	}
	return out, doubt
}

// isDiff is whether what stands below the scissors is all git's own: its comments and a diff. A line somebody typed there is neither.
func (c Cleaning) isDiff(below []line) bool {
	for _, l := range below {
		if l.text != "" && !strings.HasPrefix(l.text, c.Scissors) && !diffRE.MatchString(l.text) {
			return false
		}
	}
	return true
}

var diffRE = regexp.MustCompile(`^([-+ @\\]|(diff|index|new|deleted|old|similarity|dissimilarity|rename|copy|Submodule) |Binary files )`)

var merges = []string{"Merge branch ", "Merge branches ", "Merge commit ", "Merge commits ", "Merge tag ", "Merge remote-tracking ", "Merge pull request "}

func kindOf(subject string) Kind {
	starts := func(p string) bool { return strings.HasPrefix(subject, p) }
	switch {
	case slices.ContainsFunc(merges, starts):
		return Merge
	case starts(`Revert "`), starts(`Reapply "`):
		return Revert
	case starts("fixup! "), starts("squash! "), starts("amend! "):
		return Fixup
	}
	return Change
}

// subject reads <type>(<scope>)!: <summary>.
func (m *Message) subject(l line, scopes []string, tell func(int, string, string)) (bang bool) {
	form := "write " + example("", "", false)
	head, summary, ok := strings.Cut(l.text, ":")
	if n := text.Seen(l.text); n > MaxSubject {
		tell(l.n, fmt.Sprintf("the subject has %d characters, and %d is the most", n, MaxSubject), "say less here, and the rest in the body")
	}
	if !ok {
		tell(l.n, "the subject is no <type>(<scope>): <summary>", form)
		return false
	}
	head, bang = strings.CutSuffix(head, "!")
	typ, scope, scoped := strings.Cut(head, "(")
	if scoped {
		if scope, ok = strings.CutSuffix(scope, ")"); !ok {
			tell(l.n, "the scope's bracket is not closed right before the colon", form)
			scoped = false
		}
	}
	if slices.Contains(Types, typ) {
		m.Type = typ
	} else {
		tell(l.n, fmt.Sprintf("no such type: %q", typ), "one of "+strings.Join(Types, ", "))
	}
	if scoped {
		if slices.Contains(scopes, scope) {
			m.Scope = scope
		} else {
			tell(l.n, fmt.Sprintf("no such scope: %q", scope), "one of "+strings.Join(scopes, ", ")+"; or no brackets, for the whole repository")
		}
	}
	words, ok := strings.CutPrefix(summary, " ")
	first, _ := utf8.DecodeRuneInString(words)
	switch {
	case strings.TrimSpace(words) == "":
		tell(l.n, "the subject has no summary", form)
		return bang
	case !ok || unicode.IsSpace(first):
		tell(l.n, "between the colon and the summary stands one space", form)
	case unicode.IsUpper(first):
		tell(l.n, "the summary begins with a capital", "begin it lowercase, as an order: add, not Added")
	}
	if strings.HasSuffix(words, ".") {
		tell(l.n, "the summary ends with a period", "take it off")
	}
	return bang
}

func example(typ, scope string, bang bool) string {
	if typ == "" {
		return "<type>(<scope>): <summary>, such as: fix(ui): keep a key typed while a dialog closes"
	}
	if scope != "" {
		typ += "(" + scope + ")"
	}
	if bang {
		typ += "!"
	}
	return typ + ": <summary>"
}

// footers are what the last paragraph says, where it is one of footers.
type footers struct {
	all        []string
	refs       []Ref
	refTold    bool // one was tried and is told to be wrong
	prose      bool // something stands between the subject and them
	strayRef   int  // the line of a good one that stands elsewhere
	breaks     int  // the line of the first good BREAKING CHANGE
	breakTold  bool
	strayBreak int
	bench      bool
	benchLine  int // of one that is no Bench
	problems   []Problem
}

var (
	footerRE = regexp.MustCompile(`^([A-Za-z0-9-]+|(?i:breaking change))[ \t]*:`)
	breakRE  = regexp.MustCompile(`^(?i:breaking[ -]change)[ \t]*:`)
	pickedRE = regexp.MustCompile(`^\(cherry picked from commit [0-9a-f]+\)$`) // git's own, and no footer's end
	strayRE  = regexp.MustCompile(`^(Spec: ([a-z0-9-]+/)?\d{3,4}|(Refs|Fixes): #[1-9]\d{0,8})$`)
	noColon  = regexp.MustCompile(`(?i)^(spec|refs|fixes|closes) #?\d+$`)
	specRE   = regexp.MustCompile(`^([a-z0-9]+(-[a-z0-9]+)*/)?\d{3,4}$`) // of another repository: roads/0001
	issueRE  = regexp.MustCompile(`^#[1-9]\d{0,8}$`)
	benchRE  = regexp.MustCompile(`\d.* -> .*\d`)
)

func folded(s string) bool { return s != "" && (s[0] == ' ' || s[0] == '\t') }

// read reads the last paragraph as git does its trailers: a line that begins with a blank goes on with the one above. Text after BREAKING
// CHANGE may go on without one. A paragraph with any other line in it is prose, whatever its lines begin with.
func read(rest []line) (f footers) {
	start := 0
	for i, l := range rest {
		if l.text == "" {
			start = i + 1
		}
	}
	var all []line
	for _, l := range rest[start:] {
		last := len(all) - 1
		switch {
		case footerRE.MatchString(l.text), noColon.MatchString(l.text), pickedRE.MatchString(l.text):
			all = append(all, l)
		case last >= 0 && (folded(l.text) || breakRE.MatchString(all[last].text)):
			all[last].text += " " + strings.TrimSpace(l.text)
		default:
			all, start = nil, len(rest)
		}
		if start == len(rest) {
			break
		}
	}
	for _, l := range all {
		if footerRE.MatchString(l.text) || pickedRE.MatchString(l.text) { // one without a colon is wrong, and none
			f.all = append(f.all, l.text)
		}
		f.footer(l)
	}
	for _, l := range rest[:start] {
		f.prose = f.prose || l.text != "" && !credits(l.text)
		if f.strayRef == 0 && strayRE.MatchString(l.text) {
			f.strayRef = l.n
		}
		if f.strayBreak == 0 && breakRE.MatchString(l.text) {
			f.strayBreak = l.n
		}
	}
	return f
}

func (f *footers) footer(l line) {
	wrong := func(what, fix string) { f.problems = append(f.problems, Problem{l.n, what, fix}) }
	if noColon.MatchString(l.text) {
		f.refTold = true
		wrong("a reference without its colon: "+l.text, "Spec: 0001, Refs: #42 or Fixes: #42")
		return
	}
	key, value, _ := strings.Cut(l.text, ":")
	value = strings.TrimSpace(value)
	ref := func(kind RefKind, name string, re *regexp.Regexp, fix string) {
		of, number, elsewhere := strings.Cut(value, "/")
		if !elsewhere {
			of, number = "", value
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(number, "#"))
		if key != name || !re.MatchString(value) || n == 0 {
			f.refTold = true
			wrong("a reference that cannot be read: "+l.text, fix)
			return
		}
		f.refs = append(f.refs, Ref{kind, of, n})
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "spec":
		ref(Spec, "Spec", specRE, "the spec's number, of four digits, one a line: Spec: 0001, or Spec: <project>/0001 for one that is kept elsewhere")
	case "refs":
		ref(Refs, "Refs", issueRE, "one issue a line: Refs: #42")
	case "fixes":
		ref(Fixes, "Fixes", issueRE, "one issue a line: Fixes: #42")
	case "bench":
		if key == "Bench" && benchRE.MatchString(value) {
			f.bench = true
		} else {
			f.benchLine = l.n
		}
	case "breaking change", "breaking-change":
		if key != strings.ToUpper(key) || value == "" {
			f.breakTold = true
			wrong("this does not say what breaks: "+l.text, "in capitals, and with words: BREAKING CHANGE: <what breaks, and what to do about it>")
		} else if f.breaks == 0 {
			f.breaks = l.n
		}
	}
}

// A credit is a trailer's key, or a sentence that says a tool made this. The tools go by name, since "generated with go generate" is an
// honest sentence; those whose name is a word (Cursor) are written with their capital.
var (
	creditKey  = regexp.MustCompile(`(?i)^(co-authored-by|co-developed-by|assisted-by|generated-by|generated-with|made-by|made-with|claude-session)\s*:`)
	creditLink = regexp.MustCompile(`(?i)^(generated|made|written|created|built) (with|by|using) \[`)
	creditSaid = regexp.MustCompile(`\b(?i:generated|co-authored|authored|assisted|made|written|created|built) (?i:with|by|using) (?i:the help of |help from )?\[?` +
		`((?i:claude|anthropic|openai|chatgpt|github copilot|windsurf|an ai|ai)|Copilot|Cursor|Codex|Gemini|Devin|Aider)([\s,;:)\]!]|\.?$|\.\s)`)
)

// credits is whether a line names who or what helped, also as an item of a list or behind a picture.
func credits(s string) bool {
	bare := strings.TrimLeftFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '`' && r != '"' })
	return strings.HasPrefix(strings.TrimSpace(s), "🤖") || creditKey.MatchString(bare) || creditLink.MatchString(bare) || creditSaid.MatchString(s)
}

var (
	branchRef = regexp.MustCompile(`^(xxx|i[1-9]\d{0,8}|\d{3,4})$`)
	slugRE    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+){1,3}$`)
)

// Branch tells all that is wrong with a branch's name. papers is whether the repository has its specs beside the code: a number is asked for
// there alone.
func Branch(name string, scopes []string, papers bool) (problems []Problem) {
	tell := func(what, fix string) { problems = append(problems, Problem{0, what, fix}) }
	form := "<type>/<scope>/<two to four words>, such as feat/ui/flex-grid; an issue's number may stand before them: fix/ui/i42-lost-key"
	if papers {
		form = "<type>/<scope>/<NNNN or i42 or xxx>-<two to four words>, such as feat/ui/0005-flex-grid"
	}
	part := strings.Split(name, "/")
	if len(part) != 3 {
		tell("the name has not three parts", form)
		return problems
	}
	if !slices.Contains(Types, part[0]) {
		tell(fmt.Sprintf("no such type: %q", part[0]), "one of "+strings.Join(Types, ", "))
	}
	if !slices.Contains(scopes, part[1]) {
		tell(fmt.Sprintf("no such scope: %q", part[1]), "one of "+strings.Join(scopes, ", "))
	}
	ref, slug, _ := strings.Cut(part[2], "-")
	switch {
	case !papers && !branchRef.MatchString(ref):
		slug = part[2]
	case !branchRef.MatchString(ref) || strings.Trim(ref, "0") == "":
		tell(fmt.Sprintf("%q is no spec and no issue", ref), "the spec's number (0005), i and the issue's (i42), or xxx for neither")
	case papers && ref == "xxx" && part[0] == "feat":
		tell("a feat comes from a spec or an issue, and xxx is neither", "name it: 0005 or i42")
	}
	if !slugRE.MatchString(slug) {
		tell(fmt.Sprintf("%q is not two to four words", slug), "lowercase letters and digits, dashes between: flex-grid")
	}
	return problems
}
