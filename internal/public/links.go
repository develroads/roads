package public

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

var (
	linkRE    = regexp.MustCompile(`(?m)\]\(\s*<?([^)\s>]+)>?(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*\)|^\s{0,3}\[[^\]]+\]:\s+<?([^\s>]+)|\b(?:href|src)\s*=\s*["']?([^"'\s>]+)`)
	idRE      = regexp.MustCompile(`\b(?:id|name)=["']([^"']+)["']`)
	headingRE = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
	inHeadRE  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	codeRE    = regexp.MustCompile("`[^`\n]*`")
	schemeRE  = regexp.MustCompile(`^(?i:[a-z][a-z0-9+.-]*:|//)`)
)

// prose is a Markdown text without its fenced blocks, whose lines stay, empty.
func prose(s string) string {
	var b strings.Builder
	fence := ""
	for l := range strings.Lines(s) {
		at := strings.TrimLeft(l, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(at, fence) {
				fence = ""
			}
			b.WriteByte('\n')
		case strings.HasPrefix(at, "```"), strings.HasPrefix(at, "~~~"):
			fence = at[:3]
			b.WriteByte('\n')
		default:
			b.WriteString(l)
		}
	}
	return b.String()
}

// anchors are the ids GitHub gives the headings of a Markdown text, and those it sets itself.
func anchors(text string) map[string]bool {
	ids, seen := map[string]bool{}, map[string]int{}
	for _, m := range idRE.FindAllStringSubmatch(text, -1) {
		ids[strings.ToLower(m[1])] = true
	}
	for l := range strings.Lines(prose(text)) {
		m := headingRE.FindStringSubmatch(strings.TrimRight(l, "\r\n"))
		if m == nil {
			continue
		}
		h := strings.Map(func(r rune) rune {
			switch {
			case r == ' ':
				return '-'
			case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.M, r):
				return r
			}
			return -1
		}, strings.ToLower(inHeadRE.ReplaceAllString(m[1], "$1")))
		id := h
		if seen[h] > 0 {
			id = fmt.Sprintf("%s-%d", h, seen[h])
		}
		ids[id] = true
		seen[h]++
	}
	return ids
}

// links holds the links of a tree's Markdown to its files and headings. texts are its Markdown files, is whether there is such a file or
// directory, home the repository's place in links to itself: "github.com/develroads/roads".
func links(texts map[string]string, is func(string) bool, home string, dead func(file, to string, line int)) {
	ids := map[string]map[string]bool{}
	for f, s := range texts {
		ids[f] = anchors(s)
	}
	hub := regexp.MustCompile(`^(?i:https://` + regexp.QuoteMeta(home) + `)/(?:blob|tree|raw)/[^/]+/(.*)`)
	for f, s := range texts {
		s = codeRE.ReplaceAllString(prose(s), "``")
		for _, m := range linkRE.FindAllStringSubmatchIndex(s, -1) {
			to := ""
			for k := 2; k < len(m); k += 2 {
				if m[k] >= 0 {
					to = html.UnescapeString(s[m[k]:m[k+1]])
				}
			}
			from := path.Dir(f)
			rest := to
			if h := hub.FindStringSubmatch(to); h != nil {
				from, rest = ".", h[1]
			} else if schemeRE.MatchString(to) {
				continue
			}
			file, frag, _ := strings.Cut(rest, "#")
			if u, err := url.PathUnescape(file); err == nil {
				file = u
			}
			if u, err := url.PathUnescape(frag); err == nil {
				frag = u
			}
			at := f
			if file != "" || from == "." && rest != to {
				at = path.Join(from, file)
			}
			known, md := ids[at]
			if !is(at) || frag != "" && md && !known[strings.ToLower(frag)] {
				dead(f, to, 1+strings.Count(s[:m[0]], "\n"))
			}
		}
	}
}
