package public

import (
	"strings"
	"unicode/utf8"
)

// What stands before a letter in folded text.
const (
	joined = iota // the letter before it, of the same word
	begins        // a word may begin here, as in aName
	apart         // something that is no letter and no digit
)

// folded is a text's letters and digits alone, lowercase and without marks.
type folded struct {
	b   []byte
	gap []byte // for each byte of b, what stands before it
}

// fold folds s. Where stop is not negative it ends before byte stop of the result, and gives that byte's place in s. Marks and characters
// that nobody sees do not part a word.
func (f *folded) fold(s string, stop int) int {
	f.b, f.gap = f.b[:0], f.gap[:0]
	gap := byte(apart)
	var last rune // the character before, in ASCII's letters and digits, or another letter
	for i := 0; i < len(s); {
		r, n, low, unseen := rune(s[i]), 1, "", false
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			low = s[i : i+1]
		case r >= 'A' && r <= 'Z':
			low = at(small, r-'A')
			next := byte(0)
			if i+1 < len(s) {
				next = s[i+1]
			}
			if last >= 'a' && last <= 'z' || last >= 'A' && last <= 'Z' && next >= 'a' && next <= 'z' {
				gap = max(gap, begins)
			}
		case r >= utf8.RuneSelf:
			r, n = utf8.DecodeRuneInString(s[i:])
			low, unseen = plainly(r)
			gap = max(gap, begins)
		}
		if unseen {
			i += n
			continue
		}
		if last >= utf8.RuneSelf {
			gap = max(gap, begins)
		}
		i += n
		if low == "" {
			gap, last = apart, 0
			continue
		}
		if stop >= 0 && len(f.b) >= stop {
			return i - n
		}
		f.b = append(f.b, low...)
		f.gap = append(f.gap, gap)
		for len(f.gap) < len(f.b) {
			f.gap = append(f.gap, joined)
		}
		gap, last = joined, r
	}
	return len(s)
}

// name is one of the private names.
type name struct {
	s     string // folded
	gap   string // what stands before each of its letters in the list
	whole bool   // a word of its own, not a part of another
	line  int    // in names.txt
	said  string // as the list has it
}

// names are all of them, found by their first two bytes.
type names struct {
	all   []name
	begun [1 << 16]bool // is there a name with these two bytes at its beginning
	at    map[uint16][]int
	other bool // one of them is not in ASCII
}

func two(b []byte) uint16 { return uint16(b[0])<<8 | uint16(b[1]) }

func (ns *names) add(n name) {
	if ns.at == nil {
		ns.at = map[uint16][]int{}
	}
	k := two([]byte(n.s))
	ns.begun[k] = true
	ns.other = ns.other || strings.IndexFunc(n.said, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0
	ns.at[k] = append(ns.at[k], len(ns.all))
	ns.all = append(ns.all, n)
}

// find gives every private name in s, and where. In bytes that are no text a name has to stand in one piece.
func (ns *names) find(f *folded, s string, raw bool, tell func(n *name, at int)) {
	f.fold(s, -1)
	for i := 0; i+1 < len(f.b); i++ {
		if !ns.begun[two(f.b[i:])] {
			continue
		}
		for _, k := range ns.at[two(f.b[i:])] {
			n := &ns.all[k]
			end := i + len(n.s)
			if end > len(f.b) || string(f.b[i:end]) != n.s {
				continue
			}
			if (raw || n.whole) && !n.asListed(f.gap[i:end]) {
				continue
			}
			if n.whole && (f.goesOn(i) || f.goesOn(end)) {
				continue
			}
			tell(n, i)
		}
	}
}

// asListed is whether nothing parts the name's letters but where the list has something between them.
func (n *name) asListed(gap []byte) bool {
	for i := 1; i < len(gap); i++ {
		if gap[i] == apart && n.gap[i] != apart {
			return false
		}
	}
	return true
}

// goesOn is whether a word goes on over the place i: a digit beside a letter does not make it another word.
func (f *folded) goesOn(i int) bool {
	return i < len(f.b) && f.gap[i] == joined && (i == 0 || digit(f.b[i-1]) == digit(f.b[i]))
}
