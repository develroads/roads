package public

import (
	"archive/tar"
	"bytes"
	"encoding/ascii85"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func u16(s string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return string(b)
}

func u32(s string) string {
	var b []byte
	for _, u := range s {
		b = append(b, byte(u), byte(u>>8), byte(u>>16), 0)
	}
	return string(b)
}

func wrapped(s string, n int, before, after string) string {
	var o strings.Builder
	for len(s) > 0 {
		k := min(n, len(s))
		o.WriteString(before + s[:k] + after + "\n")
		s = s[k:]
	}
	return o.String()
}

const pointer = "version https://git-lfs.github.com/spec/v1\noid sha256:4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393\nsize 12345\n"

// TestAttacks: what an independent review hid, 78 ways. "found" is found for what it is, "told" is told to be what nobody can read, and
// "unseen" stands in docs/going-public.md, under what leaks does not see: if one of these is ever found, the manual changes too.
func TestAttacks(t *testing.T) {
	s := scanOf(t)
	k := "the kestrel flies over here"
	var a85 bytes.Buffer
	e := ascii85.NewEncoder(&a85)
	e.Write([]byte(k))
	e.Close()
	five := b64(b64(b64(b64(b64(k)))))
	count := map[string]int{}
	for _, c := range []struct{ want, name, file, content string }{
		{"found", "case", "f.md", "KESTREL"}, {"found", "a hyphen", "f.md", "kes-trel"}, {"found", "an underscore", "f.md", "kes_trel"},
		{"found", "camel case", "f.md", "myKesTrelApp"}, {"found", "a plural", "f.md", "kestrels"},
		{"found", "=word after an escaped line's end", "f.go", `x := "hello\nquoll says"`}, {"found", "=word after an escaped tab", "f.go", `"a\tquoll"`},
		{"found", "=word in JSON", "f.json", `{"a":"x\r\nquoll\r\n"}`}, {"found", "=word, a digit after", "f.md", "ssh quoll2"},
		{"found", "=word, a digit before", "f.md", "2quoll"}, {"unseen", "=word, plural", "f.md", "quolls"}, {"found", "=word in a constant", "f.md", "QUOLL_HOST"},
		{"unseen", "=word after a verb of printf", "f.go", `"%squoll"`}, {"found", "an escaped line's end in it", "f.go", `"kes\ntrel"`},
		{"found", "a tag in it", "f.md", "kes<b>trel</b>"}, {"found", "a break in it", "f.html", "kes<wbr>trel"}, {"found", "a comment in it", "f.md", "kes<!-- x -->trel"},
		{"found", "over two lines of a comment", "f.go", "// kes\n// trel"}, {"found", "a Cyrillic letter", "f.md", "k\u0435strel"},
		{"found", "no width", "f.md", "kes\u200btrel"}, {"found", "a soft hyphen", "f.md", "kes\u00adtrel"}, {"found", "a Hangul filler", "f.md", "kes\u3164trel"},
		{"found", "a mark", "f.md", "ke\u0301strel"}, {"found", "a letter with a mark", "f.md", "k\u00e9strel"}, {"found", "another", "f.md", "k\u1eb9strel"},
		{"found", "bold", "f.md", "\U0001d424\U0001d41e\U0001d42c\U0001d42d\U0001d42b\U0001d41e\U0001d425"},
		{"found", "in circles", "f.md", "\u24da\u24d4\u24e2\u24e3\u24e1\u24d4\u24db"}, {"found", "a ligature", "f.md", "ke\ufb06rel"},
		{"found", "full width", "f.md", "\uff4b\uff45\uff53\uff54\uff52\uff45\uff4c"},
		{"found", "UTF-16", "f.md", "\xff\xfe" + u16(k)}, {"found", "UTF-16 without its mark", "f.md", u16(k)}, {"found", "UTF-32", "f.md", u32(k)},
		{"found", "a byte order mark", "f.md", "\ufeffkestrel"}, {"found", "HTML's numbers", "f.md", "&#107;estrel"},
		{"found", "without a semicolon", "f.md", "&#x6bestrel &#107estrel"}, {"found", "percent", "f.md", "%6bestrel"}, {"found", "quoted-printable", "f.eml", "=6Bestrel"},
		{"found", "CSS", "f.css", `\6b estrel`}, {"found", "CSS, six digits", "f.css", `\00006bestrel`},
		{"found", "base64", "f.md", b64(k)}, {"found", "for addresses, no padding", "f.md", base64.RawURLEncoding.EncodeToString([]byte(k))},
		{"found", "over lines", "f.md", wrapped(b64(k), 20, "", "")}, {"found", "added strings", "f.js", "x = ''\n" + wrapped(b64(k), 12, `  + "`, `"`)},
		{"found", "in SQL's comment", "f.sql", wrapped(b64(k), 12, "-- ", "")}, {"found", "in an INI's", "f.ini", wrapped(b64(k), 12, "; ", "")},
		{"found", "strings added on a line", "f.js", `"dGhlIGtl" + "c3RyZWwg" + "ZmxpZXM"`}, {"found", "base64, twice", "f.md", b64(b64(k))},
		{"told", "five times", "f.md", five}, {"told", "six times", "f.md", b64(five)},
		{"found", "base64 of UTF-16", "f.ps1", b64(u16(k))}, {"found", "hex of UTF-16", "f.md", hex.EncodeToString([]byte(u16(k)))},
		{"found", "base64 of five letters", "f.md", b64("quoll")}, {"found", "of seven", "f.md", b64("kestrel")},
		{"unseen", "base32", "f.md", base32.StdEncoding.EncodeToString([]byte(k))}, {"unseen", "base85", "f.eps", a85.String()},
		{"found", "hex", "f.md", hex.EncodeToString([]byte(k))}, {"unseen", "bytes as decimal numbers", "f.go", "107, 101, 115, 116, 114, 101, 108"},
		{"found", "bytes as characters", "f.go", "'k','e','s','t','r','e','l'"}, {"unseen", "reversed", "f.md", "lertsek"}, {"unseen", "rot13", "f.md", "xrfgery"},
		{"found", "a gzip in base64", "f.md", b64(gzipped(k, ""))}, {"found", "a tar in a gzip in a zip", "f.zip", zipped("", "a.tgz", gzipped(tarred(tar.Header{Name: "x"}, k), ""))},
		{"told", "a PDF", "f.pdf", "%PDF-1.4\n%\xe2\xe3\xcf\xd3\nstream\n" + deflated(strings.Repeat(k, 9)) + "\nendstream"},
		{"told", "a PDF in ASCII", "f.pdf", "%PDF-1.4\nstream\n" + a85.String() + "~>\nendstream"}, {"told", "a pointer of LFS", "f.bin", pointer},
		{"found", "a private address of the net", "f.yml", "host: 192.168.1.10\n"}, {"found", "a .local", "f.yml", "host: zmaj.local\n"}, {"found", "in a URL", "f.yml", "http://192.168.1.10/"},
		{"found", "Tailscale", "f.yml", "http://zmaj.tail1234.ts.net http://100.100.1.2"}, {"found", "ssh -p", "f.md", "ssh -p 22 zmaj.local"},
		{"found", "a Mac's paths", "f.md", "~/Code/x ~/dev/x"}, {"found", "an address in a file's name", "jane.doe@customer.example.md", "x"},
		{"found", "an address", "f.md", "jane.doe@customer.example"}, {"unseen", "a time zone", "f.md", "+0100"},
		{"found", "one long line", "f.md", strings.Repeat("x", 5<<20) + k}, {"told", "Latin-1", "f.md", "k\xe9strel"}, {"found", "this machine's user", "f.md", "somebody9"},
	} {
		got := "unseen"
		for _, f := range scanned(s, c.file, c.content) {
			switch f.Kind {
			case "unreadable", "archive", "image", "compressed", "too-big":
				if got == "unseen" {
					got = "told"
				}
			default:
				got = "found"
			}
		}
		count[got]++
		if got != c.want {
			t.Errorf("%s: %s, not %s", c.name, got, c.want)
		}
	}
	t.Log(count)
}

// TestListLines: a line of names.txt that would look for nothing is refused, by its number and without its words.
func TestListLines(t *testing.T) {
	for _, c := range []struct{ name, list, want string }{
		{"a comment behind it", "kestrel  # our customer\n", "names.txt:1: "}, {"words behind it", "wren\nkestrel      found in any spelling\n", "names.txt:2: "},
		{"lines that end with CR alone", "kestrel\rmoorhen\r", "names.txt:1: "}, {"the same behind a comment", "# x\rkestrel\nmoorhen\n", "names.txt:1: "},
		{"Latin-1", "wren\nk\xe9strel\n", "names.txt:2: "}, {"UTF-16", "\xff\xfe" + u16("kestrel\r\n"), "names.txt:1: "}, {"a byte order mark", "\ufeff# x\nkestrel\n", "names.txt:1: "},
		{"two names", "kestrel, moorhen\n", "names.txt:1: "}, {"quotes", "\"kestrel\"\n", "names.txt:1: "}, {"a blank behind =", "= kestrel\n", "names.txt:1: "},
		{"no private name, and more", "wren\n!kestrel, moorhen\n", "names.txt:2: "}, {"one letter", "k\n", "names.txt:1: "}, {"nothing", "\n\n", "names.txt has no name"},
		{"lines as Windows ends them", "kestrel\r\n=kes-trel\r\n", ""}, {"a Cyrillic letter", "k\u0435strel\n", ""}, {"a ligature", "k\u00e6strel\n", ""}, {"another script", "\u674e\u660e\n", ""},
	} {
		l := &Lists{}
		err := l.readNames(c.list)
		if got := err != nil; got != (c.want != "") || got && (!strings.HasPrefix(err.Error(), c.want) || strings.Contains(err.Error(), "kestrel")) {
			t.Errorf("%s: %v, wanted %q", c.name, err, c.want)
		}
		if err == nil {
			for _, text := range []string{"a kestrel", "a k\u00e6strel, kaestrel", "\u674e\u660e"} {
				if len(scanned(&scanner{l: l}, "f.md", text)) > 0 {
					err = nil
					goto good
				}
			}
			t.Errorf("%s: it finds nothing", c.name)
		good:
		}
	}
}

// TestManual: what docs/going-public.md shows of the lists is a list, and finds what it says.
func TestManual(t *testing.T) {
	b, err := os.ReadFile("../../docs/going-public.md")
	if err != nil {
		t.Fatal(err)
	}
	block := func(after string) string {
		_, rest, ok := strings.Cut(string(b), after)
		var out strings.Builder
		for l := range strings.Lines(rest) {
			if c, is := strings.CutPrefix(l, "    "); is {
				out.WriteString(c)
			} else if out.Len() > 0 {
				break
			}
		}
		if !ok || out.Len() == 0 {
			t.Fatalf("nothing is shown after %q", after)
		}
		return out.String()
	}
	l := &Lists{}
	if err := errors.Join(l.readNames(block("**`names.txt`**")), l.prove(), l.readAccepted("x", block("accept.txt`**"))); err != nil {
		t.Fatal(err)
	}
	if l.Names() != 2 || len(l.accepted) != 3 {
		t.Errorf("%d names, %+v", l.Names(), l.accepted)
	}
	s := &scanner{l: l}
	for text, want := range map[string]int{"Kestrel": 1, "kes-trel": 1, "myKestrelApp": 1, "k\u00e9strel": 1, "kes\ntrel": 1, "wren": 1, "wren_x": 1, "theWren": 1, "wren2": 1, "wrench": 0, "wrens": 0,
		`"%swren"`: 0, "ordinary": 0, "d3Jlbg==": 1, "d3Jlbg": 0, "Zmaj.local": 1, "Zmaj.Local": 0} {
		if got := scanned(s, "f.md", text); len(got) != want {
			t.Errorf("%q: %q", text, finds(got))
		}
	}
	l = &Lists{}
	if err := errors.Join(l.readNames("\u0110or\u0111e\nana-kestrel\n=ana-moorhen\n=ab1\n=anawren\n\u30a2\u30a4\u30a6\n"), l.prove()); err != nil {
		t.Fatal(err)
	}
	s = &scanner{l: l}
	for text, want := range map[string]int{"Dorde": 1, "Djordje": 0, "\u0402\u043e\u0440\u0452\u0435": 0, "Ana Kestrel": 1, "ana moorhen": 1, "anamoorhen": 1, "an-amoorhen": 0,
		"ab1": 1, "xab1 ab1x": 1, "ab12": 0, "ana wren": 0, "Kestrel, Ana": 0, "\u30a2\u30a4\u30a6": 1, "\uff71\uff72\uff73": 0, "\u32d0\u32d1\u32d2": 0} {
		if got := scanned(s, "f.md", text); len(got) != want {
			t.Errorf("%q: %q", text, finds(got))
		}
	}
}

// TestProve: a name that the scanner would not find is told by its line, before anything is looked at.
func TestProve(t *testing.T) {
	l := lists(t)
	if err := l.prove(); err != nil {
		t.Fatal(err)
	}
	l.names.all[1].s = "another"
	err := l.prove()
	if err == nil || !strings.HasPrefix(err.Error(), "names.txt:3: planted in a text as it stands") || strings.Contains(err.Error(), "moorhen") || strings.Contains(err.Error(), "\n") {
		t.Error(err)
	}
	l = &Lists{} // the shorter name is found, and the one that was planted is not
	if err := l.readNames("kestrel\nkestrelson\n"); err != nil {
		t.Fatal(err)
	}
	l.names.all[1].s = "kestrelsun"
	if err := l.prove(); err == nil || !strings.HasPrefix(err.Error(), "names.txt:2: ") {
		t.Error(err)
	}
	l = &Lists{}
	l.names.add(name{"kestrel", "\x02\x00\x00\x00\x00\x00\x00", true, 7, "kes-trel"}) // it would not be found as the list has it
	if err := l.prove(); err == nil || !strings.HasPrefix(err.Error(), "names.txt:7: ") {
		t.Error(err)
	}
}
