package public

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

// TestAlike: every way of writing a letter that alike.go knows is read as that letter, and what is none stays none.
func TestAlike(t *testing.T) {
	for _, s := range []string{"\U0001d410\U0001d42e\U0001d428\U0001d425\U0001d425", "\u24c6\u24e4\u24de\u24db\u24db", "\U0001f140\U0001f144\U0001f13e\U0001f13b\U0001f13b",
		"\U0001f160\U0001f164\U0001f15e\U0001f15b\U0001f15b", "\U0001f180\U0001f184\U0001f17e\U0001f17b\U0001f17b", "\U0001f1f6\U0001f1fa\U0001f1f4\U0001f1f1\U0001f1f1",
		"\uff31\uff55\uff4f\uff4c\uff4c", "\U0001cce6\U0001ccea\U0001cce4\U0001cce1\U0001cce1", "q\u1d1co\u029f\u029f", "\u051bu\u03bfll", "QU\u041eLL", "qu\u1ecdl\u0142", "q\u20ddu\u0301o\u200dll", "qu\u115fo\u1160l\u17b4l\u17b5\u2800\uffa0"} {
		var f folded
		f.fold(s, -1)
		if string(f.b) != "quoll" || bytes.LastIndexByte(f.gap, apart) != 0 {
			t.Errorf("%q is read as %q, %v", s, f.b, f.gap)
		}
	}
	for s, want := range map[string]string{"\U0001d7ce\U0001d7d9\U0001d7ff": "019", "\u00c6\u0153\u00df\u0149\ufb03": "aeoessnffi", "\u674e \u0416": "\u674e\u0436", "\uff01\u2013\u20ac": "", "\u2167": "\u2177"} {
		var f folded
		f.fold(s, -1)
		if string(f.b) != want {
			t.Errorf("%q is read as %q, not %q", s, f.b, want)
		}
	}
	// One text in the two ways that Unicode has for it, a letter or a letter and its mark, and a small letter that a word ends in.
	for one, two := range map[string]string{"\u0439\u0419": "\u0438\u0306\u0418\u0306", "\u0457": "\u0456\u0308", "\u03ad\u03ae": "\u03b5\u0301\u03b7\u0301", "\u1f04": "\u03b1\u0313\u0301",
		"\uae40\ucca0\uac00\ud7a3": "\u1100\u1175\u11b7\u110e\u1165\u11af\u1100\u1161\u1112\u1175\u11c2", "\u304c\u30d1": "\u304b\u3099\u30cf\u309a", "\u0958": "\u0915\u093c",
		"\u0622": "\u0627\u0653", "\ufb2a": "\u05e9\u05c1", "\u09a4\u09cb\u09a4": "\u09a4\u09c7\u09be\u09a4", "\u0b94": "\u0b92\u0bd7", "\uf9e1": "\u674e", "\u01e3": "\u00e6\u0304",
		"\u03bd\u03af\u03ba\u03bf\u03c2": "\u039d\u0399\u039a\u039f\u03a3", "\u03d0\u03d1\u03f0": "\u0392\u0398\u039a", "\U00016d6a": "\U00016d63\U00016d67\U00016d67"} {
		var f, g folded
		f.fold(one, -1)
		g.fold(two, -1)
		if string(f.b) != string(g.b) || len(f.b) == 0 || bytes.LastIndexByte(f.gap, apart) != 0 || bytes.LastIndexByte(g.gap, apart) != 0 {
			t.Errorf("%q is read as %q, and %q as %q", one, f.b, two, g.b)
		}
	}
	var f folded // where a letter becomes two, the place in the text is still the right one
	if at := f.fold("\u00c6\u00c6 x", 4); at != 5 || string(f.b) != "aeae" {
		t.Errorf("%d, %q", at, f.b)
	}
}

// TestEscapes: escapes in escapes, up to the limit; what is beyond it is told.
func TestEscapes(t *testing.T) {
	s := scanOf(t)
	kinds := func(text string) (all []string) {
		for _, f := range scanned(s, "f.md", text) {
			all = append(all, f.Kind)
		}
		return all
	}
	e := "%6bestrel"
	for n := 1; n <= maxLayers; n++ {
		if got := kinds(e); len(got) != 1 || got[0] != "name" {
			t.Errorf("%d layers: %q", n, got)
		}
		e = strings.Replace(e, "%", "%25", 1)
	}
	if got := kinds(e); len(got) != 1 || got[0] != "too-big" {
		t.Errorf("one more: %q", got)
	}
	found(t, "CSS keeps the lines", scanned(s, "f.css", "\\61\n\\62\n\\6b estrel"), "name f.css:3 kestrel [names.txt:2] (escaped)")
	found(t, "a soft end of a line", scanned(s, "f.eml", "qu=\noll qu=\r\noll"), "name f.eml:1 quoll x2 [names.txt:4] (escaped)")
	found(t, "a tag over lines", scanned(s, "f.html", "<a\nb>\nkes<b>trel"), "name f.html:3 kestrel [names.txt:2] (between tags)")
}

// TestRuns: base64 is found wherever it begins, in either alphabet, and hex too; what is in more layers than are read is told if it is text.
func TestRuns(t *testing.T) {
	s := scanOf(t)
	for _, before := range []string{"", "x", "xy", "xyz"} {
		found(t, "after "+before, scanned(s, "f.md", before+b64("a kestrel is")), "name f.md:1 kestrel [names.txt:2] (in base64)")
	}
	for _, text := range []string{"\xfb\xef\xbe kestrel", "\xff\xff\xff kestrel"} {
		found(t, "for addresses", scanned(s, "f.md", base64.RawURLEncoding.EncodeToString([]byte(text))), "name f.md:1 kestrel [names.txt:2] (in base64)")
	}
	found(t, "four letters", scanned(s, "f.md", b64("quol")+" "+b64("emu")), []string{}...)
	wrap := func(times int, in string) string {
		for range times {
			in = b64(in)
		}
		return in
	}
	deep := "too-big f.md:1 (in base64, in base64, in base64, in base64)"
	found(t, "text, too deep", scanned(s, "f.md", wrap(5, "nothing at all")), deep)
	found(t, "hex, too deep", scanned(s, "f.md", wrap(4, hex.EncodeToString([]byte("nothing at all")))), deep)
	found(t, "short, too deep", scanned(s, "f.md", wrap(5, "nothing")))
	found(t, "no text, too deep", scanned(s, "f.md", wrap(5, "\xff\xfe\xfd nothing at all")))
	found(t, "control characters, too deep", scanned(s, "f.md", wrap(5, "\x01\x02\x03 nothing at all")))
	found(t, "big-endian UTF-16 with a mark", scanned(s, "x", "\xfe\xff\x00k\x00\xe9\x00s\x00t\x00r\x00e\x00l"), "unreadable x", "name x kestrel [names.txt:2] (in UTF-16)")
	found(t, "Cyrillic UTF-16 with a mark", scanned(s, "x", "\xff\xfe"+u16("\u043a\u0435\u0455\u0442\u0280\u0435\u04cf")), "unreadable x", "name x kestrel [names.txt:2] (in UTF-16)")
	found(t, "UTF-32, a word of its own", scanned(s, "x", "\xff\x00\x00\x00q\x00\x00\x00u\x00\x00\x00o\x00\x00\x00l\x00\x00\x00l\x00\x00\x00"), "unreadable x", "name x quoll [names.txt:4] (in UTF-16)")
	found(t, "short, among bytes", scanned(s, "x", "\xff\x01/ro"+"ot/\x01quoll\u00e9\x01"), "unreadable x", "name x quoll [names.txt:4]", "path x /ro"+"ot/")
	found(t, "UTF-16 without a mark", scanned(s, "x", "\x00\xff"+u16("k\u00e9strel is")), "unreadable x", "name x kestrel [names.txt:2] (in UTF-16)")
}

// TestPacked: what an archive cannot give, or says beside its files.
func TestPacked(t *testing.T) {
	s := scanOf(t)
	z := []byte(zipped("", "a", "x"))
	z[6] |= 1
	z[bytes.Index(z, []byte("PK\x01\x02"))+8] |= 1
	found(t, "a cipher in a zip", scanned(s, "x.zip", string(z)), "archive x.zip", "unreadable x.zip")
	inner := zipped("k\u00e9strel", "quoll", "x")
	found(t, "what a zip in a zip says", scanned(s, "x.zip", zipped("", "a", inner)), "archive x.zip x2", "name x.zip quoll x2 [names.txt:4] (in a zip)",
		"name x.zip kestrel [names.txt:2] (in a zip)")
	found(t, "an SVG", scanned(s, "x.svg", "<svg>\n<text>k\\u0065strel k\u00e9strel</text></svg>"), "image x.svg", "name x.svg:2 kestrel x2 [names.txt:2] (in the image)")
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Comment, w.Extra = "a kestrel", []byte("a moorhen")
	w.Write([]byte("x"))
	w.Close()
	found(t, "what a gzip says", scanned(s, "x.gz", b.String()), "archive x.gz", "name x.gz kestrel [names.txt:2] (in a gzip's head)", "name x.gz moorhen [names.txt:3] (in a gzip's head)")
	found(t, "a picture in base64", scanned(s, "x.md", "data:"+b64(jpegSign+"\x00\x01\x02")), "compressed x.md:1 (in base64)", "image x.md:1 (in base64)")
	found(t, "a GIF in a zip", scanned(s, "x.zip", zipped("", "a", "GIF89a")), "archive x.zip", "image x.zip (in a zip)")
	found(t, "a head far down", scanned(s, "x.md", strings.Repeat("a\n", 1<<10)+"%PDF-1.4 "+"{\\rtf"))
}
