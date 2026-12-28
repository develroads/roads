package public

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func deadOf(texts map[string]string, more ...string) (out []string) {
	is := func(p string) bool {
		_, md := texts[p]
		return md || p == "." || slices.Contains(more, p)
	}
	links(texts, is, "github.com/birds/kite", func(file, to string, line int) { out = append(out, fmt.Sprintf("%s:%d %s", file, line, to)) })
	slices.Sort(out)
	return out
}

func TestLinks(t *testing.T) {
	other := "# One\n\n## A `b` & c_d\n\n## One\n\n```\n# not one\n```\n### [Linked](x) ###\n<a id=\"Set\"></a>\n"
	for _, c := range []struct{ text, want string }{
		{"[x](b.md)", ""},
		{"\n[x](none.md)", "2 none.md"},
		{"[x](none.md \"t\") [x](<none2.md>)", "1 none.md|1 none2.md"},
		{"[x](../README.md) [x](/x.md)", "1 /x.md"},
		{"[x]: none.md", "1 none.md"},
		{"<a href=\"none.md\"> <img src=none.png>", "1 none.md|1 none.png"},
		{"[x](b.md#one) [x](b.md#one-1) [x](b.md#a-b--c_d) [x](b.md#linked) [x](b.md#set)", ""},
		{"[x](b.md#not-one) [x](b.md#one-2)", "1 b.md#not-one|1 b.md#one-2"},
		{"# Here\n[x](#here) [x](#there)", "2 #there"},
		{"[x](pic.png#none) [x](dir) [x](a%20b.png)", ""},
		{"[x](https://github.com/birds/kite/blob/trunk/docs/b.md#one) [x](https://github.com/birds/kite/tree/trunk/)", ""},
		{"[x](https://github.com/birds/kite/blob/trunk/no.md) [x](https://github.com/birds/kite/blob/trunk/docs/b.md#no)",
			"1 https://github.com/birds/kite/blob/trunk/docs/b.md#no|1 https://github.com/birds/kite/blob/trunk/no.md"},
		{"[x](https://a.example/none) [x](mailto:x) [x](//a.example)", ""},
		{"`[x](none.md)`\n```\n[x](none.md)\n```\n~~~ sh\n[x](none.md)\n~~~\n[x](none.md)", "8 none.md"},
	} {
		got := deadOf(map[string]string{"docs/a.md": c.text, "docs/b.md": other, "README.md": ""}, "docs/pic.png", "docs/dir", "docs/a b.png")
		want := []string{}
		for w := range strings.SplitSeq(c.want, "|") {
			if w != "" {
				want = append(want, "docs/a.md:"+w)
			}
		}
		if !slices.Equal(got, append(want, "docs/b.md:10 x")) {
			t.Errorf("%q: %q, not %q", c.text, got, want)
		}
	}
}

func FuzzLinks(f *testing.F) {
	f.Add("[x](b.md#a) `c`\n```\n# x\n```\n# A\n[y]: <z> \n<a href='x' id=q>")
	f.Add("[x](https://github.com/birds/kite/blob/x/%2e%2e/%zz#%zz)")
	f.Fuzz(func(t *testing.T, s string) {
		for _, d := range deadOf(map[string]string{"a.md": s}) {
			if !strings.HasPrefix(d, "a.md:") {
				t.Fatal(d)
			}
		}
	})
}
