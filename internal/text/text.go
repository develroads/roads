// Package text knows what a reader sees of a line, and what hides from one.
package text

import (
	"unicode"
	"unicode/utf8"
)

const (
	zwnj = '\u200c' // Persian and others need it between letters
	zwj  = '\u200d' // and so do they this one, and emoji
)

// Hidden finds the first thing in s that a reader cannot see: a control character, one that joins, turns or tags the text around it, a
// line's end that is none of ours, or bytes that are not UTF-8 (what is then "bytes that are not UTF-8"). Tabs and line feeds are seen.
func Hidden(s string) (at int, r rune, found bool) {
	for i, r := range s {
		if r == utf8.RuneError {
			if _, n := utf8.DecodeRuneInString(s[i:]); n == 1 {
				return i, r, true
			}
		}
		switch {
		case r == '\t', r == '\n', r == zwnj, r == zwj:
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp), r == '\u3164':
			return i, r, true
		}
	}
	return 0, 0, false
}

// Seen counts the characters of s as a reader does: a mark that sits on a letter is no character of its own.
func Seen(s string) (n int) {
	for _, r := range s {
		if !unicode.Is(unicode.M, r) && r != zwj && r != zwnj {
			n++
		}
	}
	return n
}
