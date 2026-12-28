// Package goproxy knows whom Go asks for a module.
package goproxy

import "strings"

// List are those of a GOPROXY's list that Go comes to, as it calls them itself: it reads from the left, and nothing after the first off or direct
// counts. Neither of the two is among them.
func List(list string) (all []string) {
	for p := range strings.FieldsFuncSeq(list, func(c rune) bool { return c == ',' || c == '|' }) {
		switch p = strings.TrimSpace(p); {
		case p == "":
			continue
		case p == "off" || p == "direct":
			return all
		case strings.ContainsAny(p, ".:/") && !strings.Contains(p, ":/") && p[0] != '/':
			p = "https://" + p // as Go reads a name alone
		}
		all = append(all, strings.TrimSuffix(p, "/"))
	}
	return all
}
