package public

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Finding is one thing that may not become public. Text is what was found, or the name of the file that is told of, and may itself be
// private: it is shown to a person at a terminal and to nobody else.
type Finding struct {
	Kind   string `json:"kind"`
	Commit string `json:"commit"` // the first that has it; "" for what is not in one
	File   string `json:"file"`   // or "commit <hash>", "tag <name>"; Hidden puts the object's hash where the name itself is private
	Line   int    `json:"line"`   // 0: not known
	How    string `json:"how"`    // what hid it: "in base64"
	List   string `json:"list"`   // the private name's place: "names.txt:12"
	Why    string `json:"why"`
	Count  int    `json:"count"`
	Object string `json:"object"` // the hash of what holds it
	Text   string `json:"-"`
}

// what names the find in the list of chance finds.
func (f *Finding) what() string {
	s := f.Text
	if s == "" {
		s = f.Why
	}
	return strings.Join(strings.Fields(s), "_")
}

// Unread is whether it says that nobody has read this: then the hash is what accepts it.
func (f *Finding) Unread() bool { return slices.Contains(opaque, f.Kind) }

// kinds are the kinds of finds, each with what is wrong about it.
var kinds = map[string]string{
	"name":           "a private name",
	"path":           "a path of somebody's machine",
	"user":           "the name of this machine's user, the machine's, or an address of the private repository's commits",
	"address":        "an address that is not on the list of public ones",
	"host":           "a host of a private network",
	"repository":     "another repository of the same owner, which may be private",
	"not-shipped":    "the name of a file that stays in the private repository",
	"private-file":   "a file that stays in the private repository",
	"private-commit": "a commit of the private repository",
	"dead-link":      "a link to a file or a heading that is not there",
	"secret":         "a secret, by gitleaks",
	"no-file":        "a link of the file system or a submodule, and no plain file",
	"unreadable":     "no text that can be read to its end",
	"image":          "a picture, and what else is in its file: a person has to look",
	"archive":        "an archive: what it holds was read, what may stand between its parts was not",
	"compressed":     "compressed data inside a text",
	"too-big":        "more than is read",
}

var maxFile = int64(64 << 20) // the longest file that is read; a test has a shorter one

const (
	maxUnpack = 128 << 20 // what may come out of one file, all in all
	maxDepth  = 4         // an archive in an archive, or base64 in base64
	maxLayers = 8         // of escapes, one in another
	maxFinds  = 200       // in one file
	longText  = 40        // how much of a find is shown
)

// The paths are looked for in lowercase text.
var (
	pathRE = regexp.MustCompile(`/(?:users|home)/[a-z0-9._-]+|[a-z]:[\\/]+users[\\/]+[a-z0-9._-]+|-users-[a-z0-9]+|/root/|/volumes/` +
		`|/private/(?:tmp|var)/|/var/folders/|\bscratchpad\b|/tmp/[a-z]+-\d+\b` +
		`|(?:~|\$home|\$\{home\})/(?:code|desktop|documents|downloads|library|projects|src|work)\b`)
	pathHas = []string{"/users/", "/home/", "users", "/root/", "/volumes/", "/private/", "/var/folders/", "scratchpad", "/tmp/", "~/", "$home/", "${home}/"}
	emailRE = regexp.MustCompile(`[a-z0-9._%+-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}`)
	hostRE  = regexp.MustCompile(`(//|@|\bssh )?\b(?:([a-z0-9][a-z0-9_.-]*\.(?:local|lan|internal|intranet|home\.arpa|ts\.net))|(` +
		`(?:10\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01])|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])|169\.254)\.\d{1,3}\.\d{1,3}|(?:fd[0-9a-f]{2}|fe80):[0-9a-f:]*:[0-9a-f:]*))\b`)
	hostHas  = []string{".local", ".lan", ".internal", ".intranet", ".home.arpa", ".ts.net", "10.", "192.168.", "172.", "100.", "169.254.", "fd", "fe80:"}
	emailHas = []string{"@"}
	repoRE   = regexp.MustCompile(`[a-z0-9_-]+`)
)

// scanner looks through one thing: a file as one commit has it, a message, a tag. It is used by one goroutine.
type scanner struct {
	l       *Lists
	owner   string   // lowercase, "develroads": its other repositories are told of
	repo    string   // lowercase, this one
	gone    []gone   // files that stay private
	known   []string // lowercase, what the project publishes of itself: a name of this machine or its user that is a part of it tells nothing more
	mail    bool     // addresses are looked for
	file    string
	object  string // the hash of what is looked through
	found   map[string]*Finding
	order   []*Finding
	counts  map[string]int
	left    int                                                // what may still be unpacked
	secrets func(file, object, how string, line int, b []byte) // takes all that is read, for gitleaks; nil: nobody does
	f       folded
}

// gone is how a file that stays private may be named in a text.
type gone struct {
	s             string
	before, after bool // no letter, digit, _ or - stands there
}

func (s *scanner) begin(file, object string) {
	s.file, s.object, s.found, s.order, s.counts, s.left = file, object, map[string]*Finding{}, nil, nil, maxUnpack
}

// end is what was found, but for what is known to be chance.
func (s *scanner) end() (all []*Finding) {
	for k, f := range s.found {
		f.Count = s.counts[k]
	}
	for _, f := range s.order {
		if !s.l.accepts(f) {
			all = append(all, f)
		}
	}
	return all
}

// most does each of ways, which read the same thing in other forms, and counts of each find as many as the way that had the most.
func (s *scanner) most(ways ...func()) {
	outer := s.counts
	var best map[string]int
	for _, way := range ways {
		s.counts = nil
		way()
		if best == nil {
			best = s.counts
			continue
		}
		for k, n := range s.counts {
			best[k] = max(best[k], n)
		}
	}
	if s.counts = outer; outer == nil {
		s.counts = best
		return
	}
	for k, n := range best {
		outer[k] += n
	}
}

// tell notes a find. line gives its line, 0 where there is none; it is asked once, since it counts them from the top.
func (s *scanner) tell(kind, text, why, list, how string, line func() int) {
	if len(text) > longText {
		text = text[:longText]
	}
	if why == "" {
		why = kinds[kind]
	}
	k := kind + "\x00" + text + "\x00" + why + "\x00" + list
	if s.found[k] == nil {
		if len(s.order) >= maxFinds {
			kind, text, why, list, line = "too-big", "", "more finds than are told", "", nil
			k = kind
		}
		if s.found[k] == nil {
			f := &Finding{Kind: kind, File: s.file, How: how, List: list, Why: why, Text: text, Object: s.object}
			if line != nil {
				f.Line = line()
			}
			s.found[k] = f
			s.order = append(s.order, f)
		}
	}
	if s.counts == nil {
		s.counts = map[string]int{}
	}
	s.counts[k]++
}

// text looks through a text as it stands, then with its escapes undone, and in what base64 and hex in it hold. first is the number of its
// first line, 0 where it has none.
func (s *scanner) text(t, how string, first, depth int) {
	line := func(of string, at int) int {
		if first == 0 {
			return 0
		}
		return first + strings.Count(of[:at], "\n")
	}
	ways := []func(){}
	look := func(t, how string) {
		ways = append(ways, func() {
			s.plain(t, how, line)
			if depth < maxDepth {
				s.encoded(t, how, line, depth)
			} else if deeper(t) {
				s.tell("too-big", "", "text in more layers of base64 or hex than are read", "", how, nil)
			}
		})
	}
	look(t, how)
	if u := tagRE.ReplaceAllStringFunc(t, lineEnds); len(u) != len(t) {
		ways = append(ways, func() { s.named(u, join(how, "between tags"), false, 0, line) })
	}
	escaped := join(how, "escaped")
	if u := otherEscapes(t); u != t {
		look(u, escaped)
	}
	for i := 0; ; i++ {
		u := unescape(t)
		if u == t {
			break
		}
		if t = u; i == maxLayers {
			s.tell("too-big", "", "text in more layers of escapes than are read", "", how, nil)
			break
		}
		look(t, escaped)
	}
	s.most(ways...)
}

// tagRE is a tag or a comment of HTML, which parts no word that a reader sees.
var tagRE = regexp.MustCompile(`<[/!]?[a-zA-Z-][^<>]*>`)

func lineEnds(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) }

// deeper is whether base64 or hex in t holds text: what is not looked for any more is told.
func deeper(t string) bool {
	text := func(b []byte) bool { return len(b) > 8 && utf8.Valid(b) && bytes.IndexFunc(b, unicode.IsControl) < 0 }
	for i := 0; i < len(t); i++ {
		from := i
		for i < len(t) && in64(t[i]) {
			i++
		}
		b, _ := base64.RawStdEncoding.DecodeString(from64.Replace(t[from:i]))
		h, _ := hex.DecodeString(t[from:i])
		if text(b) || text(h) {
			return true
		}
	}
	return false
}

func join(how, more string) string {
	if how == "" {
		return more
	}
	return how + ", " + more
}

func (s *scanner) named(t, how string, raw bool, least int, line func(string, int) int) {
	s.l.names.find(&s.f, t, raw, func(n *name, at int) {
		if len(n.s) < least {
			return
		}
		var where func() int
		if line != nil {
			where = func() int {
				var again folded
				return line(t, again.fold(t, at))
			}
		}
		s.tell("name", n.s, "", n.place(), how, where)
	})
}

// tool is roads itself: every repository of ours names it, in what roads writes there.
const tool = "develroads/roads"

func (s *scanner) plain(t, how string, line func(string, int) int) {
	s.named(t, how, false, 0, line)
	low := strings.ToLower(t)
	s.lower(low, how, 0, line)
	if s.owner != "" {
		for at := range all(low, s.owner+"/") {
			rest := low[at+len(s.owner)+1:]
			if m := repoRE.FindStringIndex(rest); m != nil && m[0] == 0 && rest[:m[1]] != s.repo && s.owner+"/"+rest[:m[1]] != tool && (at == 0 || !wordy(low[at-1])) {
				s.tell("repository", s.owner+"/"+rest[:m[1]], "", "", how, func() int { return line(low, at) })
			}
		}
	}
	var told [][2]int // a path is not told again by its last part
	for _, g := range s.gone {
		for at := range all(t, g.s) {
			end := at + len(g.s)
			if slices.ContainsFunc(told, func(o [2]int) bool { return o[0] <= at && end <= o[1] }) {
				continue
			}
			if (!g.before || at == 0 || !wordy(t[at-1])) && (!g.after || end == len(t) || !wordy(t[end])) {
				if len(told) < maxFinds {
					told = append(told, [2]int{at, end})
				}
				s.tell("not-shipped", g.s, "", "", how, func() int { return line(t, at) })
			}
		}
	}
	for m := range matches(hostRE, low, hostHas) {
		from, to := max(m[4], m[6]), max(m[5], m[7])
		if m[2] < 0 && m[4] >= 0 && inCode(t, low, from, to) || m[6] >= 0 && inNumber(low, from, to) {
			continue
		}
		s.tell("host", low[from:to], "", "", how, func() int { return line(low, from) })
	}
	for m := range matches(emailRE, low, emailHas) {
		from, to := m[0], m[1]
		a := low[from:to]
		if s.l.public(a) {
			continue
		}
		s.tell("address", a, "", "", how, func() int { return line(low, from) })
	}
}

// inCode is whether a name like a host's is a part of something else: a field or a method (time.Local, x.local()), a file (settings.local.json). A Mac
// has capitals in its name, but before the dot, or everywhere: Birds-MacBook-Pro.local.
func inCode(t, low string, from, to int) bool {
	if from > 0 && low[from-1] == '.' {
		return true
	}
	if len(t) == len(low) {
		n := t[from:to]
		if end := strings.LastIndexByte(n, '.'); n[end:] != low[from+end:to] && n != strings.ToUpper(n) && !strings.Contains(n, "-") {
			return true
		}
	}
	rest := low[to:]
	return strings.HasPrefix(rest, "(") || len(rest) > 1 && rest[0] == '.' && wordy(rest[1])
}

// inNumber is whether numbers like a host's address go on, before or behind it.
func inNumber(low string, from, to int) bool {
	rest := low[to:]
	return from > 0 && (low[from-1] == '.' || low[from-1] == ':' && low[from] == 'f') || len(rest) > 1 && rest[0] == '.' && digit(rest[1])
}

// matches gives what re finds in the lines of s that have one of has, with its groups: no match goes over a line's end, and most lines have none.
func matches(re *regexp.Regexp, s string, has []string) func(func([]int) bool) {
	var begins []int
	for _, h := range has {
		for at := 0; ; {
			i := strings.Index(s[at:], h)
			if i < 0 {
				break
			}
			at += i
			begins = append(begins, strings.LastIndexByte(s[:at], '\n')+1)
			end := strings.IndexByte(s[at:], '\n')
			if end < 0 {
				break
			}
			at += end
		}
	}
	slices.Sort(begins)
	return func(yield func([]int) bool) {
		for _, b := range slices.Compact(begins) {
			l, _ := lineFrom(s, b)
			for _, m := range re.FindAllStringSubmatchIndex(l, -1) {
				for i := range m {
					if m[i] >= 0 {
						m[i] += b
					}
				}
				if !yield(m) {
					return
				}
			}
		}
	}
}

// lower looks for paths and for this machine's user, in lowercase text or bytes.
func (s *scanner) lower(low, how string, least int, line func(string, int) int) {
	for m := range matches(pathRE, low, pathHas) {
		from, to := m[0], m[1]
		if to-from < least {
			continue
		}
		var where func() int
		if line != nil {
			where = func() int { return line(low, from) }
		}
		s.tell("path", low[from:to], "", "", how, where)
	}
	if !s.l.isOwn(low) {
		return
	}
	told := noreplyRE.FindAllStringIndex(low, -1) // the same name may be in one of these; and what is told whole is not told by its parts
	known := func(at, end int) bool {
		return slices.ContainsFunc(s.known, func(p string) bool { // in as much as p can cover both ends from
			from, to := max(0, end-len(p)), min(len(low), at+len(p))
			return from < to && strings.Contains(low[from:to], p)
		})
	}
	for _, o := range s.l.own { // the longest first
		for at := range all(low, o) {
			end := at + len(o)
			if slices.ContainsFunc(told, func(t []int) bool { return t[0] <= at && end <= t[1] }) || known(at, end) {
				continue
			}
			if len(told) < maxFinds {
				told = append(told, []int{at, end})
			}
			var where func() int
			if line != nil {
				where = func() int { return line(low, at) }
			}
			s.tell("user", o, "", "", how, where)
		}
	}
}

// all gives every place of sub in s.
func all(s, sub string) func(func(int) bool) {
	return func(yield func(int) bool) {
		for at := 0; ; at++ {
			i := strings.Index(s[at:], sub)
			if i < 0 || !yield(at+i) {
				return
			}
			at += i
		}
	}
}

func wordy(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// bytes looks through what is no text: names in one piece, paths, and every stretch of it that is text. least is how long a name or a path
// has to be, where there is so much that short ones stand in it by chance.
func (s *scanner) bytes(b []byte, how string, least, depth int) {
	t := string(b)
	low := make([]byte, len(b)) // not strings.ToLower: a byte is a byte here
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		low[i] = c
	}
	s.most(func() {
		s.named(t, how, true, least, nil)
		s.lower(string(low), how, least+2*min(least, 1), nil)
	}, func() {
		if depth < maxDepth {
			stretches(t, 8, func(part string) { s.text(part, how, 0, depth+1) })
		}
	}, func() {
		if depth < maxDepth {
			s.wide(b, join(how, "in UTF-16"), least, depth)
		}
	})
}

// wide looks through what may be UTF-16 or UTF-32: its bytes without those that are none, and as UTF-16 of either order.
func (s *scanner) wide(b []byte, how string, least, depth int) {
	marked := bytes.HasPrefix(b, []byte("\xff\xfe")) || bytes.HasPrefix(b, []byte("\xfe\xff"))
	none := bytes.Count(b, []byte{0})
	ways := []func(){}
	if none > 0 {
		ways = append(ways, func() { s.bytes(bytes.ReplaceAll(b, []byte{0}, nil), how, least, depth) })
	}
	like := marked || none*4 > len(b)
	if like || s.l.names.other { // only another script than ours has no zeros there: then only its names are looked for
		for _, o := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
			u := make([]uint16, len(b)/2)
			for i := range u {
				u[i] = o.Uint16(b[2*i:])
			}
			ways = append(ways, func() {
				if t := string(utf16.Decode(u)); like {
					s.text(t, how, 0, depth+1)
				} else {
					s.named(t, how, true, least, nil)
				}
			})
		}
	}
	s.most(ways...)
}

// stretches gives the parts of s that are text, n bytes or longer.
func stretches(s string, n int, each func(string)) {
	from := 0
	for i := 0; i <= len(s); {
		r, size := utf8.RuneError, 1
		if i < len(s) {
			r, size = utf8.DecodeRuneInString(s[i:])
		}
		if r == utf8.RuneError && size == 1 || r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0x7f {
			if i-from >= n {
				each(s[from:i])
			}
			from = i + 1
		}
		i += size
	}
}

// hexed is the letter of that number. A line's end is a blank, as \n is: no text gets more lines by what is undone in it, and a find keeps its own.
func hexed(s string) (n rune, ok bool) {
	for _, c := range []byte(s) {
		switch {
		case c >= '0' && c <= '9':
			n = n<<4 | rune(c-'0')
		case c|0x20 >= 'a' && c|0x20 <= 'f':
			n = n<<4 | rune(c|0x20-'a'+10)
		default:
			return 0, false
		}
	}
	return inLine(n), s != ""
}

func inLine(n rune) rune {
	if n == '\n' {
		return ' '
	}
	return n
}

// unescape undoes one layer of \/ \x2f \057 \u002f \u{2f} \U0000002f, %2f and &#47;. A line's end or a tab that is written \n is a blank.
func unescape(s string) string {
	if strings.IndexByte(s, '\\') >= 0 {
		s = backslashes(s)
	}
	if strings.IndexByte(s, '%') >= 0 {
		b := make([]byte, 0, len(s))
		for i := 0; i < len(s); i++ {
			if s[i] == '%' && i+2 < len(s) {
				if n, ok := hexed(s[i+1 : i+3]); ok {
					b, i = append(b, byte(n)), i+2
					continue
				}
			}
			b = append(b, s[i])
		}
		s = string(b)
	}
	if strings.IndexByte(s, '&') < 0 {
		return s
	}
	was := strings.Split(s, "\n")
	for i, l := range was {
		was[i] = strings.ReplaceAll(html.UnescapeString(l), "\n", " ")
	}
	return strings.Join(was, "\n")
}

func backslashes(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' || i+1 == len(s) {
			b = append(b, s[i])
			i++
			continue
		}
		rest := s[i+2:]
		digits := func(n int) (rune, bool) {
			if len(rest) < n {
				return 0, false
			}
			return hexed(rest[:n])
		}
		n, used, ok := rune(0), 0, false
		switch c := s[i+1]; {
		case c == '/':
			n, ok = '/', true
		case strings.IndexByte("abfnrtv", c) >= 0:
			n, ok = ' ', true
		case c == 'x':
			n, ok = digits(2)
			used = 2
		case c == 'u' && strings.HasPrefix(rest, "{"):
			used = strings.IndexByte(rest[:min(len(rest), 10)], '}') + 1
			if used > 2 {
				n, ok = hexed(rest[1 : used-1])
			}
		case c == 'u':
			if n, ok = digits(4); ok && n == 0 { // six digits, as CSS has them
				if m, more := digits(6); more {
					n, used = m, 6
					break
				}
			}
			used = 4
		case c == 'U':
			n, ok = digits(8)
			used = 8
		case c >= '0' && c <= '3' && len(rest) >= 2 && rest[0]|7 == '7' && rest[1]|7 == '7':
			n, used, ok = inLine(rune(c-'0')<<6|rune(rest[0]-'0')<<3|rune(rest[1]-'0')), 2, true
		}
		switch {
		case !ok:
			b = append(b, '\\')
			i++
			continue
		case s[i+1] == 'x' || s[i+1] <= '3' && s[i+1] != '/':
			b = append(b, byte(n)) // a byte, perhaps of a longer letter
		default:
			b = utf8.AppendRune(b, n)
		}
		i += 2 + used
	}
	return string(b)
}

var (
	cssRE       = regexp.MustCompile(`\\([0-9a-fA-F]{1,6})[ \t\n\f]?`)
	printableRE = regexp.MustCompile(`=[0-9a-fA-F]{2}|=\r?\n`)
)

// otherEscapes undoes those that would be read as something else where a text has none of them: CSS's (\6b ) and quoted-printable's (=6B).
func otherEscapes(s string) string {
	if strings.IndexByte(s, '\\') >= 0 {
		s = cssRE.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := hexed(strings.TrimRight(m[1:], " \t\n\f"))
			return string(n) + lineEnds(m)
		})
	}
	if strings.IndexByte(s, '=') >= 0 {
		s = printableRE.ReplaceAllStringFunc(s, func(m string) string {
			if n, ok := hexed(m[1:]); ok {
				return string([]byte{byte(n)})
			}
			return ""
		})
	}
	return s
}

// in64 is whether c may stand in base64, of either alphabet.
func in64(c byte) bool { return wordy(c) || c == '+' || c == '/' }

// lineRE is a line that is nothing but a piece of base64, in a string, a list or a comment.
var lineRE = regexp.MustCompile("^\\s*(?:[^\\w\\s\"'`]{1,3}\\s+)?[\"'`]?([A-Za-z0-9+/_-]{2,}={0,2})[\"'`]?\\s*[,;+\\\\)]*\\s*$")

// glueRE is what stands between two strings that a program puts together.
var glueRE = regexp.MustCompile("[\"'`][\\s+.,&\\\\]*[\"'`]")

// encoded looks through what base64 and hex in t hold: as it stands, and with lines put together that go on.
func (s *scanner) encoded(t, how string, line func(string, int) int, depth int) {
	runs := func(b []byte, at int) {
		s.runs64(string(b), how, func(string, int) int { return line(t, at) }, depth)
	}
	ways := []func(){func() { s.runs64(t, how, line, depth) }}
	if strings.IndexByte(t, '\n') >= 0 {
		ways = append(ways, func() { cutRuns(t, runs) }, func() { bareLines(t, runs) })
	}
	if u := glueRE.ReplaceAllString(t, ""); u != t {
		ways = append(ways, func() { s.runs64(u, how, func(string, int) int { return 0 }, depth) })
	}
	s.most(ways...)
}

func lineFrom(t string, from int) (l string, next int) {
	if n := strings.IndexByte(t[from:], '\n'); n >= 0 {
		return strings.TrimSuffix(t[from:from+n], "\r"), from + n + 1
	}
	return t[from:], len(t)
}

// cutRuns puts together base64 that a line's end cuts after forty characters or more.
func cutRuns(t string, each func(b []byte, at int)) {
	var b []byte
	at := 0
	for from := 0; from < len(t); {
		l, next := lineFrom(t, from)
		head, tail := 0, len(l)
		for head < len(l) && (in64(l[head]) || l[head] == '=') {
			head++
		}
		for tail > 0 && in64(l[tail-1]) {
			tail--
		}
		goes := len(l)-tail >= 40 && next < len(t) && (in64(t[next]) || t[next] == '=')
		if len(b) > 0 {
			if b = append(b, l[:head]...); !goes || head < len(l) {
				each(b, at)
				b = b[:0]
			}
		}
		if goes && (len(b) == 0) {
			b, at = append(b, l[tail:]...), from
		}
		from = next
	}
}

// bareLines puts together lines that are nothing but a piece of base64 each.
func bareLines(t string, each func(b []byte, at int)) {
	var b []byte
	at, n := 0, 0
	end := func() {
		if n > 1 {
			each(b, at)
		}
		b, n = b[:0], 0
	}
	for from := 0; from < len(t); {
		l, next := lineFrom(t, from)
		var m []string
		if len(l) >= 4 && len(l) < 1<<12 {
			m = lineRE.FindStringSubmatch(l)
		}
		if m == nil {
			end()
		} else {
			if n == 0 {
				at = from
			}
			b = append(b, m[1]...)
			n++
		}
		from = next
	}
	end()
}

// from64 makes the alphabet that addresses have the usual one.
var from64 = strings.NewReplacer("-", "+", "_", "/")

// runs64 decodes every run of base64 and of hex in t. Where base64 begins is not known, so each of its four beginnings is tried.
func (s *scanner) runs64(t, how string, line func(string, int) int, depth int) {
	for i := 0; i < len(t); i++ {
		if !in64(t[i]) {
			continue
		}
		from := i
		for i < len(t) && in64(t[i]) {
			i++
		}
		if i-from < 8 && (i-from < 6 || i == len(t) || t[i] != '=') {
			continue
		}
		run := []byte(from64.Replace(t[from:i]))
		for k := range 4 {
			u := run[k:]
			b := make([]byte, base64.RawStdEncoding.DecodedLen(len(u)))
			n, _ := base64.RawStdEncoding.Decode(b, u) // what a cut one still holds
			s.decoded(b[:n], join(how, "in base64"), func() int { return line(t, from) }, depth)
		}
	}
	for i := 0; i+8 <= len(t); i++ {
		if n, end := hexRun(t[i:]); n != nil {
			s.decoded(n, join(how, "in hex"), func() int { return line(t, i) }, depth)
			if odd, _ := hexRun(t[i+1:]); odd != nil {
				s.decoded(odd, join(how, "in hex"), func() int { return line(t, i) }, depth)
			}
			i += end - 1
		}
	}
}

// hexRun reads four bytes or more in hex at the beginning of s: 6b6573, 6b 65 73, 6b:65:73, 0x6b, 0x65.
func hexRun(s string) (b []byte, end int) {
	var two [1]byte
	for i := 0; ; {
		at := i
		if strings.HasPrefix(s[i:], "0x") {
			i += 2
		}
		if i+2 > len(s) {
			break
		}
		if _, err := hex.Decode(two[:], []byte{s[i], s[i+1]}); err != nil {
			if at == 0 || i == at {
				break
			}
			if _, err := hex.Decode(two[:], []byte{s[at], s[at+1]}); err != nil {
				break
			}
		}
		b = append(b, two[0])
		i += 2
		for n := 0; n < 2 && i < len(s) && (s[i] == ' ' || s[i] == ':' || s[i] == ','); n++ {
			i++
		}
		end = i
	}
	if len(b) < 4 {
		return nil, 0
	}
	return b, end
}

func (s *scanner) decoded(b []byte, how string, line func() int, depth int) {
	was := len(s.order)
	s.most(func() {
		if packed(b) {
			s.tell("compressed", "", "", "", how, line)
			s.unpack(b, how, depth+1)
		}
	}, func() { s.bytes(b, how, 0, depth) })
	for _, f := range s.order[was:] {
		if f.Line == 0 {
			f.Line = line()
		}
	}
}
