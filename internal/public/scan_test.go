package public

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// A path of a home, in two pieces: this file is to be public itself.
const homes, windows = "/Us" + "ers", "C:\\Us" + "ers"

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func deflated(s string) string {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

func gzipped(s string, name string) string {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Name = name
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

func zipped(comment string, files ...string) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	w.SetComment(comment)
	for i := 0; i < len(files); i += 2 {
		f, _ := w.Create(files[i])
		f.Write([]byte(files[i+1]))
	}
	w.Close()
	return b.String()
}

func tarred(h tar.Header, s string) string {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	h.Size, h.Mode = int64(len(s)), 0o644
	w.WriteHeader(&h)
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

func scanOf(t testing.TB) *scanner {
	return &scanner{l: lists(t), owner: "birds", repo: "kite",
		gone: []gone{{"docs/plans.md", false, false}, {"plans.md", true, false}, {"notes", false, true}}}
}

func scanned(s *scanner, file, content string) []*Finding {
	s.begin(file, "0123456789abcdef")
	s.content([]byte(content), "100644")
	return s.end()
}

func TestText(t *testing.T) {
	s := scanOf(t)
	long := b64("some words before it, then kestrel stands here, and after it many more words that make it long")
	for _, c := range []struct {
		text string
		want []string
	}{
		{"a kestrel", []string{"name f.md:1 kestrel [names.txt:2]"}},
		{"\n\nKes-\ntrel, KESTREL", []string{"name f.md:3 kestrel x2 [names.txt:2]"}},
		{"myKestrelApp moor_hen", []string{"name f.md:1 kestrel [names.txt:2]", "name f.md:1 moorhen [names.txt:3]"}},
		{"k\u00e9str\u011bl", []string{"name f.md:1 kestrel [names.txt:2]"}},
		{"ke\u0301strel kes\u200btrel", []string{"name f.md:1 kestrel x2 [names.txt:2]"}},
		{"\uff2bestrel", []string{"name f.md:1 kestrel [names.txt:2]"}},
		{"k%65strel", []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{"k%2565strel", []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\u0065strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\u{65}strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\u000065strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\U00000065strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\x65strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{`k\145strel`, []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},
		{"&#107;estrel", []string{"name f.md:1 kestrel [names.txt:2] (escaped)"}},

		{"a quoll", []string{"name f.md:1 quoll [names.txt:4]"}},
		{"theQuoll quoll_x aQuollB", []string{"name f.md:1 quoll x3 [names.txt:4]"}},
		{"ABCQuoll quo\u0301ll", []string{"name f.md:1 quoll x2 [names.txt:4]"}},
		{"qu\u200boll", []string{"name f.md:1 quoll [names.txt:4]"}},
		{"\u010dquoll quoll\u010d", []string{"name f.md:1 quoll x2 [names.txt:4]"}},
		{"quolls squoll qu-oll", nil},
		{"quoll1 2quoll x3quoll4", []string{"name f.md:1 quoll x3 [names.txt:4]"}},
		{"a <b title='kestrel'>quo</b >ll", []string{"name f.md:1 kestrel [names.txt:2]", "name f.md:1 quoll [names.txt:4] (between tags)"}},

		{"\n" + b64("see kestrel now"), []string{"name f.md:2 kestrel [names.txt:2] (in base64)"}},
		{"x" + b64("the kes-trel"), []string{"name f.md:1 kestrel [names.txt:2] (in base64)"}},
		{b64(b64("the kestrel is here")), []string{"name f.md:1 kestrel [names.txt:2] (in base64, in base64)"}},
		{b64("\xff\xfekestrel\x00\x01"), []string{"name f.md:1 kestrel [names.txt:2] (in base64)"}},
		{strings.NewReplacer("+", "-", "/", "_").Replace(b64("\xfb\xef\xbe\xff\xff\xff kestrel")), []string{"name f.md:1 kestrel [names.txt:2] (in base64)"}},
		{"\nx: " + long[:45] + "\n" + long[45:] + " z", []string{"name f.md:2 kestrel [names.txt:2] (in base64)"}},
		{"\n  \"" + long[:42] + "\",\n  \"" + long[42:70] + "\",\n  \"" + long[70:] + "\"\n", []string{"name f.md:2 kestrel [names.txt:2] (in base64)"}},
		{"// " + long[:42] + "\n// " + long[42:] + "\n", []string{"name f.md:1 kestrel [names.txt:2] (in base64)"}},
		{hex.EncodeToString([]byte("a kestrel")), []string{"name f.md:1 kestrel [names.txt:2] (in hex)"}},
		{"a" + hex.EncodeToString([]byte("a kestrel")), []string{"name f.md:1 kestrel [names.txt:2] (in hex)"}},
		{"6b 65 73 74 72 65 6c", []string{"name f.md:1 kestrel [names.txt:2] (in hex)"}},
		{"0x6b, 0x65, 0x73, 0x74, 0x72, 0x65, 0x6C", []string{"name f.md:1 kestrel [names.txt:2] (in hex)"}},
		{b64(deflated(strings.Repeat("a kestrel ", 9))), []string{"compressed f.md:1 (in base64)", "name f.md:1 kestrel x9 [names.txt:2] (in base64, in zlib)"}},

		{"\n" + homes + "/x/y", []string{"path f.md:2 " + strings.ToLower(homes) + "/x"}},
		{`\/Us` + `ers\/x`, []string{"path f.md:1 " + strings.ToLower(homes) + "/x (escaped)"}},
		{windows + `\x`, []string{"path f.md:1 " + strings.ToLower(windows) + `\x`}},
		{"~/Code/x $HOME/src", []string{"path f.md:1 ~/code", "path f.md:1 $home/src"}},
		{homes + "/" + strings.Repeat("x", 99), []string{"path f.md:1 " + strings.ToLower(homes) + "/" + strings.Repeat("x", 33)}},
		{b64("at " + homes + "/x"), []string{"path f.md:1 " + strings.ToLower(homes) + "/x (in base64)"}},
		{"/tmp/session-501/ /home/ x/users", []string{"path f.md:1 /tmp/session-501"}},

		{"A.Person@Home.example", []string{"user f.md:1 " + personal, "address f.md:1 " + personal}},
		{"\nI am Somebody9, SOMEBODY9; 1+somebody9@users.noreply.github.com", []string{"user f.md:2 somebody9 x2"}},
		{b64("I am somebody9"), []string{"user f.md:1 somebody9 (in base64)"}},
		{"somebody9@users.noreply.github.com", nil},
		{"\nx@y.example", []string{"address f.md:2 x@y.example"}},
		{"x&#64;y.example", []string{"address f.md:1 x@y.example (escaped)"}},
		{"fine@public.example, other@public.example", []string{"address f.md:1 other@public.example"}}, // of the list
		{"x@y", nil},

		{"ssh 10.1.2.3 http://build.lan/x", []string{"host f.md:1 10.1.2.3", "host f.md:1 build.lan"}},
		{"version 10.1.2.3, x.internal", []string{"host f.md:1 10.1.2.3", "host f.md:1 x.internal"}},
		{"172.16.0.1 100.64.0.1 169.254.1.1 fd12:3456::1 fe80::1", []string{"host f.md:1 172.16.0.1", "host f.md:1 100.64.0.1", "host f.md:1 169.254.1.1", "host f.md:1 fd12:3456::1", "host f.md:1 fe80::1"}},
		{"at http://Build.local.", []string{"host f.md:1 build.local"}},
		{"1.10.1.2.3 10.1.2.3.4 172.32.0.1 100.128.0.1 ab:fd12:3456::1", nil},
		{"time.Local x.local() settings.local.json .env.local", nil},
		{"host: Zmaj.local", []string{"host f.md:1 zmaj.local"}},
		{"HOST=Birds-MacBook-Pro.local ZMAJ.LOCAL Birds-MacBook-Pro.Local", []string{"host f.md:1 birds-macbook-pro.local x2", "host f.md:1 zmaj.local"}},
		{"Zmaj.home.arpa zmaj.tail1.TS.net http://Zmaj.Local", []string{"host f.md:1 zmaj.home.arpa", "host f.md:1 zmaj.tail1.ts.net", "host f.md:1 zmaj.local"}},
		{"DateTimeKind.Local net.Internal State.local.x Storage.local()", nil},
		{"github.com/birds/other", []string{"repository f.md:1 birds/other"}},
		{"github.com/birds/kite/x birds/kite.git birds/*, lovebirds/x", nil},
		{"\nin docs/plans.md, my plans.md", []string{"not-shipped f.md:2 docs/plans.md", "not-shipped f.md:2 plans.md"}},
		{"floorplans.md footnotes_x notes notes-x", []string{"not-shipped f.md:1 notes"}},

		{"a\x1b[1m\n\x00\x00", []string{"unreadable f.md:1 1b", "unreadable f.md:2 00 x2"}},
		{"tabs\tand\r\nform\ffeeds", nil},
		{"nothing to see: 100% fine \\ &amp; 0x12", nil},
	} {
		found(t, fmt.Sprintf("%.60q", c.text), scanned(s, "f.md", c.text), c.want...)
	}
	s.begin("commit x", "")
	s.text("by fine@public.example, x@y.example", "", 1, 0)
	found(t, "a message", s.end(), "address commit x:1 x@y.example")
}

// TestMany: a file that is nothing but finds is told of, and does not take for ever.
func TestMany(t *testing.T) {
	var b strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&b, "a%d@y.example kestrel\n", i)
	}
	all := scanned(scanOf(t), "f.md", b.String())
	if len(all) != maxFinds+1 || all[0].Count != 20000 || all[maxFinds].Kind != "too-big" {
		t.Errorf("%d finds, the last %+v", len(all), all[len(all)-1])
	}
}

func chunk(kind, c string) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(c)))
	b = append(append(b, kind...), c...)
	return string(binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE([]byte(kind+c))))
}

func TestFiles(t *testing.T) {
	s := scanOf(t)
	png := pngSign + chunk("IHDR", "\x00\x00\x00\x02\x00\x00\x00\x02\x08\x00\x00\x00\x00") + chunk("IDAT", deflated("\x00ab\x00cd")) + chunk("IEND", "")
	utf := func(o binary.AppendByteOrder, s string) (b string) {
		for _, u := range utf16.Encode([]rune(s)) {
			b += string(o.AppendUint16(nil, u))
		}
		return b
	}
	bz2, err := base64.StdEncoding.DecodeString("QlpoOTFBWSZTWWngjtQAAACRgEAAIgwcACAAMQwIIaNqaJgyKeLuSKcKEg08EdqA")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, file, content string
		want                []string
	}{
		{"a name in a file's name", "a/Kestrel.txt", "x", []string{"name a/Kestrel.txt kestrel [names.txt:2] (in the file's name)"}},
		{"an address in a file's name", "x@y.example", "x", []string{"address x@y.example x@y.example (in the file's name)"}},
		{"a PNG", "x.png", png, []string{"image x.png"}},
		{"a PNG with a name", "x.png", png + "the kestrel", []string{"image x.png", "name x.png kestrel [names.txt:2] (in the image)"}},
		{"a short path, which every picture may hold by chance", "x.png", png + "~/src", []string{"image x.png"}},
		{"a PNG by another name", "x.md", png, []string{"image x.md"}},
		{"a JPEG by another name", "x", jpegSign + "\x00", []string{"image x"}},
		{"a GIF by another name", "x", "GIF89a\x01\x00\x80", []string{"image x"}},
		{"text by the name of a JPEG", "x.JPEG", "x", []string{"image x.JPEG"}},
		{"a drawing", "x.svg", "<svg>\n<text>k&#101;strel</text></svg>", []string{"image x.svg", "name x.svg:2 kestrel [names.txt:2] (in the image, escaped)"}},
		{"RTF", "x", "{\\rtf1 x}", []string{"unreadable x"}},
		{"PostScript", "x", "%!PS", []string{"unreadable x"}},
		{"a cipher", "x.md", "\n\n-----BEGIN PGP " + "MESSAGE-----\n", []string{"unreadable x.md"}},
		{"another", "x.md", "a\n-----BEGIN AGE " + "ENCRYPTED FILE-----\n", []string{"unreadable x.md"}},
		{"a third", "x.yml", "a: $ANSIBLE_" + "VAULT;1.1", []string{"unreadable x.yml"}},
		{"of LFS, and not", "x.md", "a " + pointer, nil},

		{"a zip", "x.zip", zipped("", "a.txt", "nothing"), []string{"archive x.zip"}},
		{"a zip of finds", "x.zip", zipped("of kestrel", "kestrel.txt", "x", "b", homes+"/x and moor-hen"),
			[]string{"archive x.zip", "name x.zip moorhen [names.txt:3] (in a zip)", "path x.zip " + strings.ToLower(homes) + "/x (in a zip)", "name x.zip kestrel x3 [names.txt:2]"}},
		{"a zip that ends", "x.zip", "PK\x03\x04\x14\x00\x00\x00", []string{"unreadable x.zip:1 03", "unreadable x.zip:1 04", "unreadable x.zip:1 14", "unreadable x.zip:1 00 x3", "archive x.zip", "unreadable x.zip"}},
		{"a zip in a zip", "x.zip", zipped("", "a.zip", zipped("", "b", strings.Repeat("the kes-trel ", 9))),
			[]string{"archive x.zip x2", "name x.zip kestrel x9 [names.txt:2] (in a zip, in a zip)"}},
		{"images in a zip", "x.zip", zipped("", "a.png", png, "d.jpg", jpegSign), []string{"archive x.zip", "image x.zip x2 (in a zip)"}},
		{"a gzip", "x.gz", gzipped("kestrel, kestrel", "moor-hen"), []string{"archive x.gz", "name x.gz moorhen [names.txt:3] (in a gzip's head)", "name x.gz kestrel x2 [names.txt:2] (in a gzip)"}},
		{"a gzip that ends", "x.gz", gzipped("kestrel, kestrel", "")[:20], []string{"archive x.gz", "unreadable x.gz"}},
		{"a tar", "x.tar", tarred(tar.Header{Name: "a", Uname: "moor-hen"}, "a kes-trel\xff"), []string{"archive x.tar", "name x.tar moorhen [names.txt:3] (in a tar)", "name x.tar kestrel [names.txt:2] (in a tar)"}},
		{"a tar in a gzip", "x.tgz", gzipped(tarred(tar.Header{Name: "a"}, "a kes-trel"), ""), []string{"archive x.tgz x2", "name x.tgz kestrel [names.txt:2] (in a gzip)"}},
		{"a bzip2", "x.bz2", string(bz2), []string{"archive x.bz2", "name x.bz2 kestrel [names.txt:2] (in a bzip2)"}},
		{"zlib", "x.z", deflated(strings.Repeat("kestrel", 9)), []string{"name x.z kestrel x9 [names.txt:2] (in zlib)"}},
		{"an image by its first letters alone", "x.bin", "GIF89a and more", []string{"image x.bin"}},
		{"another image", "x.gif", "GIF89a\x01\x00\x01\x00\x80", []string{"image x.gif"}},
		{"a program", "x.bin", "\x7fELF\xff\x00kestrel\x00" + homes + "/x\x00", []string{"unreadable x.bin", "name x.bin kestrel [names.txt:2]", "path x.bin " + strings.ToLower(homes) + "/x"}},
		{"what is too short for a text", "x.bin", "\xff\x01x@y.ab\x01", []string{"unreadable x.bin"}},
		{"UTF-16", "x.txt", "\xff\xfe" + utf(binary.LittleEndian, "a kes-trel"), []string{"unreadable x.txt", "name x.txt kestrel [names.txt:2] (in UTF-16)"}},
	} {
		found(t, c.name, scanned(s, c.file, c.content), c.want...)
	}
	s.begin("x", "")
	s.content([]byte(homes+"/x"), "120000")
	found(t, "a link", s.end(), "no-file x", "path x "+strings.ToLower(homes)+"/x (in what it leads to)")
}

// TestLimits: what unpacks to more than is read is told, and takes neither the memory nor the time.
func TestLimits(t *testing.T) {
	s := scanOf(t)
	inside := func(b string) []*Finding {
		s.begin("x", "")
		s.left = 1 << 16
		s.unpack([]byte(b), "", 0)
		return s.end()
	}
	bomb := strings.Repeat("a", 1<<20)
	found(t, "a gzip", inside(gzipped(bomb, "")), "archive x", "too-big x")
	found(t, "a zip", inside(zipped("", "a", bomb, "kestrel", "")), "archive x", "too-big x")
	found(t, "a tar", inside(tarred(tar.Header{Name: "a"}, bomb)), "archive x", "too-big x")
	many := []string{}
	for i := range 2000 {
		many = append(many, fmt.Sprint(i), "")
	}
	found(t, "a zip of many files", inside(zipped("", many...)), "archive x", "too-big x")
	deep := "x"
	for range 8 {
		deep = gzipped(deep, "")
	}
	all := inside(deep)
	if len(all) == 0 || all[len(all)-1].Kind != "too-big" {
		t.Errorf("an archive in an archive: %q", finds(all))
	}
}

// TestKept: what gitleaks is given: a text as it is, of all else the text in it, and what was unpacked.
func TestKept(t *testing.T) {
	var got []string
	s := scanOf(t)
	s.secrets = func(file, object, how string, line int, b []byte) {
		got = append(got, fmt.Sprintf("%s %.4s %s: %s", file, object, how, b))
	}
	scanned(s, "a", "plain")
	scanned(s, "x.gz", gzipped("inside it", ""))
	scanned(s, "b", "\xff\x00\x01some text\x02\x03more")
	scanned(s, "c.png", pngSign+"\x00\xffwords in it\x00")
	want := []string{"a 0123 : plain", "x.gz 0123 in a gzip: inside it", "x.gz 0123 : inside it", "b 0123 : some text\n", "c.png 0123 : words in it\n"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("%q, not %q", got[i], want[i])
		}
	}
}

// TestLineOf: a find has the line that a reader sees it in, whatever is escaped before it.
func TestLineOf(t *testing.T) {
	s := scanOf(t)
	for _, end := range []string{"\\n", "%0A", "%0a", "\\x0a", "\\012", "\\u000a", "\\u{a}", "\\U0000000a", "&#10;", "&#xa;", "&NewLine;", "=0A", "\\a "} {
		s.begin("x.md", "")
		s.content([]byte("one"+end+end+"\ntwo"+end+" kestr%65l"), "100644")
		all := s.end()
		if len(all) != 1 || all[0].Line != 2 {
			t.Errorf("%q: %+v", end, all)
		}
	}
}

func FuzzContent(f *testing.F) {
	for _, c := range []string{"a kestrel", b64("see kestrel now"), "\\u{6b}%6b&#107;", "\\x", "%", "\\u00", "0x6b 0x", zipped("c", "a", "b"), gzipped("x", "n"),
		tarred(tar.Header{Name: "a"}, "b"), deflated("kestrel, kestrel"), pngSign + chunk("IEND", ""), u16("a kestrel"), "=6b\\6b ",
		b64(strings.Repeat("a", 40)) + "\n" + b64("b"), "birds/x@y.z docs/plans.md", "0@0%0A0@0.AA0"} {
		f.Add([]byte(c), uint8(len(c)))
	}
	s := scanOf(f)
	f.Fuzz(func(t *testing.T, b []byte, which uint8) {
		file := []string{"x.md", "x.png", "x.jpg", "x"}[which%4]
		s.begin(file, "")
		s.left = 1 << 20
		s.content(b, "100644")
		all := s.end()
		if len(s.order) > maxFinds+1 {
			t.Fatalf("%d finds", len(s.order))
		}
		lines := 1 + bytes.Count(b, []byte("\n"))
		for _, f := range all {
			if f.Count < 1 || f.Line < 0 || f.Line > lines || len(f.Text) > longText || f.Why == "" {
				t.Fatalf("%+v", f)
			}
		}
		// A name in a text is found whatever stands around it, but for a letter that goes on.
		s.begin("x.md", "")
		s.content([]byte("the kestrel\n\n"+strings.ToValidUTF8(string(b), "")), "100644")
		if all := s.end(); !slices.ContainsFunc(all, func(f *Finding) bool { return f.Text == "kestrel" }) && !strings.ContainsAny(string(b), "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x0b\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f\x7f") {
			t.Fatalf("the name is not found: %q", finds(all))
		}
	})
}

// BenchmarkContent: how much text is looked through in a second.
func BenchmarkContent(b *testing.B) {
	src, err := os.ReadFile("scan.go")
	if err != nil {
		b.Fatal(err)
	}
	s := scanOf(b)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		scanned(s, "scan.go", string(src))
	}
}
