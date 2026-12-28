package public

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestLoad: without a list nothing is ever said to be clean, and what the lists hold is in no error.
func TestLoad(t *testing.T) {
	root := t.TempDir()
	see := func(name string, words ...string) *Lists {
		t.Helper()
		l, err := load(root, "kite")
		got := []string{}
		if err != nil {
			got = strings.Split(err.Error(), "\n")
		}
		good := len(got) == len(words)
		for i := range min(len(got), len(words)) {
			good = good && strings.Contains(got[i], words[i])
		}
		if !good {
			t.Errorf("%s: %q, wanted %q", name, got, words)
		}
		if err != nil && (strings.Contains(err.Error(), "kestrel") || strings.Contains(err.Error(), root)) {
			t.Errorf("%s: it tells what is private: %v", name, err)
		}
		return l
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(PlaceVar, "")
	see("nothing", Place+"/names.txt is missing", Place+"/addresses.txt is missing")
	t.Setenv(PlaceVar, "lists")
	see("a relative place", PlaceVar+" is no absolute path")

	dir := t.TempDir()
	put := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(PlaceVar, dir)
	put("names.txt", "# kestrel\n!kestrel\n\n")
	put("addresses.txt", "# x@y.example\n")
	see("empty lists", "names.txt has no name in it", "addresses.txt has no address in it")
	put("names.txt", "kestrel\nk-e\n=ab\n")
	put("addresses.txt", "a@b.example\nkestrel\nKestrel <kestrel>\n")
	see("bad lines", "names.txt:2: fewer than three", "names.txt:3: fewer than three", "addresses.txt:2: neither", "addresses.txt:3: neither")
	put("names.txt", someNames)
	put("addresses.txt", someAddresses)
	if l := see("good"); l.Names() != 3 || l.author != "Some Body <"+noreply+">" || len(l.allowed) != 2 || len(l.accepted) != 0 {
		t.Errorf("%+v", l)
	}
	put("names.txt", "emu\n")
	see("a short name")
	put("names.txt", "# x\r\nemu\r\n")
	see("lines as Windows ends them")
	put("names.txt", someNames)
	put("kite.accept.txt", "name docs/*.md kestrel 2\n# x\nname a kestrel\nkestrel * * 1\nname * * 0\nname * * kestrel\nname [ * 1\nname a kestrel 1 more\nimage a.png * 1\nimage a.png 0123\n")
	see("bad finds, by their lines", "kite.accept.txt:3: a line is", "kite.accept.txt:4: there is no such kind", "kite.accept.txt:5: the count", "kite.accept.txt:6: the count", "kite.accept.txt:7: the file is no pattern", "kite.accept.txt:8: a line is", "kite.accept.txt:9: what nobody can read", "kite.accept.txt:10: what nobody can read")
	put("kite.accept.txt", "name docs/*.md kestrel 2\n")
	if l := see("a good find"); len(l.accepted) != 1 {
		t.Errorf("%+v", l.accepted)
	}
	put("kite.accept.txt", "")
	os.Remove(filepath.Join(dir, "kite.accept.txt"))
	if err := os.Mkdir(filepath.Join(dir, "kite.accept.txt"), 0o700); err != nil {
		t.Fatal(err)
	}
	see("finds that are a directory", "kite.accept.txt cannot be read")

	root = filepath.Dir(dir)
	see("inside the repository", "is inside the repository")
	root = t.TempDir()
	if err := os.Symlink(dir, filepath.Join(root, "x")); err != nil {
		t.Skip(err)
	}
	root, dir = dir, filepath.Join(root, "x", "none")
	t.Setenv(PlaceVar, dir)
	see("inside by a link", "is inside the repository")
}

func TestAccepts(t *testing.T) {
	l := &Lists{}
	hash := strings.Repeat("0123456789", 4)
	if err := l.readAccepted("x", "name docs/*.md kestrel 2\nimage pics/ "+hash+"\naddress * x@y.example 1\npath a/ a_b 3\npath b a_b 3\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		f    Finding
		want bool
	}{
		{Finding{Kind: "name", File: "docs/a.md", Text: "kestrel", Count: 2}, true},
		{Finding{Kind: "name", File: "docs/a.md", Text: "kestrel", Count: 3}, false},
		{Finding{Kind: "name", File: "docs/a.md", Text: "moorhen", Count: 2}, false},
		{Finding{Kind: "name", File: "docs/a/b.md", Text: "kestrel", Count: 2}, false},
		{Finding{Kind: "path", File: "docs/a.md", Text: "kestrel", Count: 2}, false},
		{Finding{Kind: "name", File: "docs/a.md", Text: "kestrel", Count: 1}, false},
		{Finding{Kind: "image", File: "pics/a/b.png", Object: hash, Count: 9}, true},
		{Finding{Kind: "image", File: "pics2/b.png", Object: hash}, false},
		{Finding{Kind: "image", File: "pics/b.png", Object: hash[1:] + "0", Count: 1}, false},
		{Finding{Kind: "unreadable", File: "pics/b.png", Object: hash, Count: 1}, false},
		{Finding{Kind: "address", File: "a/b", Text: "x@y.example", Count: 1}, true},
		{Finding{Kind: "path", File: "a/x", Text: "a  b", Count: 3}, true},
		{Finding{Kind: "path", File: "a/x", Why: "a b", Count: 3}, true},
		{Finding{Kind: "path", File: "b", Text: "a b", Count: 3}, true},
		{Finding{Kind: "path", File: "bc", Text: "a b", Count: 3}, false},
		{Finding{Kind: "path", File: "a.md.txt", Text: "a b", Count: 3}, false},
	} {
		if got := l.accepts(&c.f); got != c.want {
			t.Errorf("%+v: %v", c.f, got)
		}
	}
}

// TestProves: a name that would not be found in every form is refused, by its line, before anything is looked at.
func TestProves(t *testing.T) {
	l := &Lists{}
	if err := l.readNames("kestrel\nmoorhen\n"); err != nil {
		t.Fatal(err)
	}
	if err := l.prove(); err != nil {
		t.Error(err)
	}
	l.names.all[1].s = "moorhem"
	if err := l.prove(); err == nil || !strings.HasPrefix(err.Error(), "names.txt:2: planted in a text as it stands") {
		t.Error(err)
	}
}

// TestLoadProves: a list whose names are found in every form is taken, in any script, written with letters and marks or with letters that have them; and the
// names are found in both.
func TestLoadProves(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ROADS_PRIVATE", dir)
	one := []string{"\u041d\u0438\u043a\u043e\u043b\u0430\u0439", "\u039d\u03af\u03ba\u03bf\u03c2", "\u0395\u03bb\u03ad\u03bd\u03b7\u03c2-\u03a0\u03b1\u03c0\u03b1\u03b4\u03ac\u03ba\u03b7", "\uae40\ucca0\uc218", "\u304c\u304e\u3050", "=\u0986\u09a4\u09cb\u09b7", "kestrel"}
	two := []string{"\u041d\u0438\u043a\u043e\u043b\u0430\u0438\u0306", "\u039d\u03b9\u0301\u03ba\u03bf\u03c2", "\u0395\u03bb\u03b5\u0301\u03bd\u03b7\u03c2-\u03a0\u03b1\u03c0\u03b1\u03b4\u03b1\u0301\u03ba\u03b7", "\u1100\u1175\u11b7\u110e\u1165\u11af\u1109\u116e",
		"\u304b\u3099\u304d\u3099\u304f\u3099", "=\u0986\u09a4\u09c7\u09be\u09b7", "kestrel"}
	for _, list := range [][]string{one, two} {
		for f, s := range map[string]string{"names.txt": strings.Join(list, "\n") + "\n", "addresses.txt": someAddresses} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		l, err := load(t.TempDir(), "kite")
		if err != nil {
			t.Fatal(err)
		}
		for i, n := range slices.Concat(one, two) {
			n = strings.TrimPrefix(n, "=")
			for _, text := range []string{n, strings.ToUpper(n), base64.StdEncoding.EncodeToString(utf16LE(n)), base64.StdEncoding.EncodeToString(utf16LE("is " + n))} {
				s := &scanner{l: l}
				s.begin("", "")
				s.text("a "+text+" b", "", 1, 0)
				if !slices.ContainsFunc(s.order, func(f *Finding) bool { return f.Kind == "name" && f.List == fmt.Sprintf("names.txt:%d", i%len(one)+1) }) {
					t.Errorf("list of %q: %q is not found", list[0], text)
				}
			}
		}
	}
}

// TestLoadRefuses: a list that does not prove itself is none.
func TestLoadRefuses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ROADS_PRIVATE", dir)
	for f, s := range map[string]string{"names.txt": "kestrel\n", "addresses.txt": someAddresses} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defer func(was func(*Lists) error) { proof = was }(proof)
	proof = func(l *Lists) error { return fmt.Errorf("%d not found", l.Names()) }
	if _, err := load(t.TempDir(), "kite"); err == nil || err.Error() != "1 not found" {
		t.Error(err)
	}
}

// TestAcceptedLines: a line that would accept nothing, or more than was looked at, is refused.
func TestAcceptedLines(t *testing.T) {
	hash := strings.Repeat("0123456789", 4)
	for line, want := range map[string]string{
		"image a " + hash: "", "image a " + hash + hash[:24]: "", "name a b 1": "", "nam a b 1": "no such kind", "image a " + hash + " 1": "KIND FILE HASH",
		"image a": "KIND FILE HASH", "image a " + hash[:12]: "the whole hash", "image a " + hash[:39] + "g": "the whole hash", "image a *": "the whole hash",
		"name a b": "KIND FILE WHAT COUNT", "name a b 1 2": "KIND FILE WHAT COUNT", "name a b 0": "a number", "name a b -1": "a number", "name a b *": "a number", "name [a b 1": "no pattern",
	} {
		l := &Lists{}
		err := l.readAccepted("x", "\n"+line+"\n")
		if (err == nil) != (want == "") || len(l.accepted) == 0 != (err != nil) || err != nil && (!strings.HasPrefix(err.Error(), "x:2: ") || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, %d accepted", line, err, len(l.accepted))
		}
	}
}

func TestPublicAddress(t *testing.T) {
	l := lists(t)
	l.allowed = append(l.allowed, personal)
	for a, want := range map[string]bool{noreply: true, "Else@users.noreply.github.com": true, "Fine@public.example": true, "x@public.example": false, "": false,
		personal: false, "x@users.noreply.github.com.example": false, "x y@users.noreply.github.com": false} {
		if l.public(a) != want {
			t.Errorf("%q: %v", a, !want)
		}
	}
}

func FuzzLists(f *testing.F) {
	f.Add(someNames)
	f.Add(someAddresses)
	f.Add("name a b 1\nname * * *")
	f.Fuzz(func(t *testing.T, s string) {
		var l Lists
		if err := l.readNames(s); (err == nil) != (l.Names() > 0) && err == nil {
			t.Fatal("no name, and no error")
		}
		for _, n := range l.names.all {
			hit := false
			l.names.find(&folded{}, "x "+n.s+" x", false, func(o *name, _ int) { hit = hit || o.s == n.s })
			if !hit {
				t.Fatalf("%q is not found", n.s)
			}
		}
		if err := l.readAddresses(s); err == nil && len(l.allowed) == 0 {
			t.Fatal("no address, and no error")
		}
		if l.author != "" && strings.ContainsAny(l.author, "\n\r\x00") {
			t.Fatalf("%q", l.author)
		}
		_ = l.readAccepted("x", s)
		l.accepts(&Finding{Kind: "name", File: "a"})
	})
}
