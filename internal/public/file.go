package public

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func itoa(n int) string { return strconv.Itoa(n) }

const (
	pngSign  = "\x89PNG\r\n\x1a\n"
	jpegSign = "\xff\xd8\xff"
)

// imageExts are the files that a person looks at: nothing here can.
var imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".icns", ".bmp", ".tif", ".tiff", ".avif", ".heic", ".svg"}

func isImage(b []byte) bool {
	return bytes.HasPrefix(b, []byte(pngSign)) || bytes.HasPrefix(b, []byte(jpegSign)) || bytes.HasPrefix(b, []byte("GIF8"))
}

// others are texts that hold what is not read here, by a sign within their first bytes, or anywhere.
var others = []struct {
	sign   string
	within int
	why    string
}{
	{"version https://git-lfs.github.com/spec/", 0, "a pointer of Git LFS: the file itself is somewhere else"},
	{"%PDF-", 1 << 10, "a PDF"}, {"%!PS", 1 << 10, "PostScript"}, {`{\rtf`, 0, "RTF"},
	{"-----BEGIN PGP " + "MESSAGE", 1 << 30, "a cipher"}, {"-----BEGIN AGE " + "ENCRYPTED", 1 << 30, "a cipher"}, {"$ANSIBLE_" + "VAULT;", 1 << 30, "a cipher"},
}

// content looks through a file of this name and mode.
func (s *scanner) content(b []byte, mode string) {
	s.text(s.file, "in the file's name", 0, 0)
	if mode != "100644" && mode != "100755" {
		s.tell("no-file", "", "", "", "", nil)
		s.text(string(b), "in what it leads to", 0, 0) // a link's content is where it leads
		return
	}
	if slices.Contains(imageExts, strings.ToLower(path.Ext(s.file))) || isImage(b) {
		s.tell("image", "", "", "", "", nil)
		if utf8.Valid(b) { // SVG
			s.text(string(b), "in the image", 1, 0)
		} else {
			s.bytes(b, "in the image", 5, 0) // four letters stand in every picture
		}
		s.keep(b, "")
		return
	}
	for _, o := range others {
		if bytes.Contains(b[:min(len(b), o.within+len(o.sign))], []byte(o.sign)) {
			s.tell("unreadable", "", o.why, "", "", nil)
		}
	}
	if utf8.Valid(b) {
		s.controls(string(b))
		s.most(func() { s.text(string(b), "", 1, 0) }, func() {
			if packed(b) { // an archive's first bytes may be good UTF-8
				s.unpack(b, "", 0)
			}
		})
		s.keep(b, "")
		return
	}
	s.most(func() {
		if !s.unpack(b, "", 0) {
			s.tell("unreadable", "", "", "", "", nil)
		}
	}, func() { s.bytes(b, "", 0, 0) })
	s.keep(b, "")
}

// controls tells of control characters in a text.
func (s *scanner) controls(t string) {
	for i := range len(t) {
		if c := t[i]; c < ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f' || c == 0x7f {
			s.tell("unreadable", hex.EncodeToString([]byte{c}), "a control character in a text", "", "", func() int { return 1 + strings.Count(t[:i], "\n") })
		}
	}
}

// keep hands over what is read to who looks for secrets: a text as it is, of all else what is text in it, since gitleaks passes over what
// begins as a program or an archive does.
func (s *scanner) keep(b []byte, how string) {
	if s.secrets == nil {
		return
	}
	if !utf8.Valid(b) {
		var t []byte
		stretches(string(b), 8, func(p string) { t = append(append(t, p...), '\n') })
		b = t
	}
	s.secrets(s.file, s.object, how, 0, b)
}

// packed is whether b begins as an archive or compressed data does.
func packed(b []byte) bool {
	for _, sign := range []string{"PK\x03\x04", "PK\x05\x06", pngSign[:4], jpegSign, "\x1f\x8b\x08", "BZh", "\x28\xb5\x2f\xfd", "Rar!", "\xfd7zXZ\x00", "7z\xbc\xaf\x27\x1c"} {
		if bytes.HasPrefix(b, []byte(sign)) {
			return true
		}
	}
	if len(b) > 8 && b[0]&15 == 8 && (int(b[0])<<8|int(b[1]))%31 == 0 {
		r, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return false
		}
		n, err := io.CopyN(io.Discard, r, 1<<16)
		return n > 8 && (err == nil || errors.Is(err, io.EOF) || len(b) > 64)
	}
	return false
}

// errMuch is that more came out than is read.
var errMuch = errors.New("too much")

// inflate reads all of r, within what is left for this file.
func (s *scanner) inflate(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(s.left)+1))
	if len(b) > s.left {
		s.left = 0
		return nil, errMuch
	}
	s.left -= len(b)
	return b, err
}

// unpack looks into an archive or compressed data; false where b is none that it knows. What it cannot read to the end it tells.
func (s *scanner) unpack(b []byte, how string, depth int) bool {
	bad := func(kind string, err error) {
		switch {
		case errors.Is(err, errMuch):
			s.tell("too-big", "", "more comes out of it than is read", "", how, nil)
		case err != nil:
			s.tell("unreadable", "", kind+" that cannot be read to its end", "", how, nil)
		}
	}
	if depth > maxDepth {
		s.tell("too-big", "", "an archive in an archive, deeper than is read", "", how, nil)
		return true
	}
	stream := func(kind string, open func(io.Reader) (io.Reader, error)) {
		r, err := open(bytes.NewReader(b))
		var out []byte
		if err == nil {
			out, err = s.inflate(r)
		}
		bad(kind, err)
		if g, ok := r.(*gzip.Reader); ok && g.Name+g.Comment+string(g.Extra) != "" {
			s.inner([]byte(g.Name+"\n"+g.Comment+"\n"+string(g.Extra)), join(how, "in "+kind+"'s head"), depth)
		}
		s.inner(out, join(how, "in "+kind), depth)
	}
	has := func(sign string) bool { return bytes.HasPrefix(b, []byte(sign)) }
	switch {
	case has("PK\x03\x04"), has("PK\x05\x06"):
		s.tell("archive", "", "", "", how, nil)
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		bad("a zip", err)
		if err != nil {
			return true
		}
		how := join(how, "in a zip") // what it says beside its files stands in its bytes, which are read as they are too
		for _, f := range z.File {
			if s.left -= 64 + len(f.Name) + len(f.Comment) + len(f.Extra); s.left < 0 {
				s.left = 0
				bad("a zip", errMuch)
				break
			}
			r, err := f.Open()
			var out []byte
			if err == nil && f.Flags&1 != 0 {
				err = errors.New("encrypted")
			}
			if err == nil {
				out, err = s.inflate(r)
			}
			bad("a file in a zip", err)
			s.inner(out, how, depth)
			if errors.Is(err, errMuch) {
				break
			}
		}
	case has("\x1f\x8b\x08"):
		s.tell("archive", "", "", "", how, nil)
		stream("a gzip", func(r io.Reader) (io.Reader, error) {
			g, err := gzip.NewReader(r)
			if err != nil {
				return nil, err
			}
			return g, nil
		})
	case has("BZh"):
		s.tell("archive", "", "", "", how, nil)
		stream("a bzip2", func(r io.Reader) (io.Reader, error) { return bzip2.NewReader(r), nil })
	case len(b) > 262 && string(b[257:262]) == "ustar":
		s.tell("archive", "", "", "", how, nil)
		how := join(how, "in a tar")
		for r := tar.NewReader(bytes.NewReader(b)); ; {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			var out []byte
			if err == nil {
				s.inner([]byte(h.Name+"\n"+h.Linkname+"\n"+h.Uname+"\n"+h.Gname), how, depth)
				out, err = s.inflate(r)
			}
			bad("a tar", err)
			s.inner(out, how, depth)
			if err != nil {
				break
			}
		}
	case isImage(b):
		s.tell("image", "", "", "", how, nil)
	case packed(b) && b[0]&15 == 8:
		stream("zlib", func(r io.Reader) (io.Reader, error) { return zlib.NewReader(r) })
	default:
		return false
	}
	return true
}

// inner looks through what came out of something.
func (s *scanner) inner(b []byte, how string, depth int) {
	if len(b) == 0 {
		return
	}
	s.most(func() {
		if utf8.Valid(b) {
			s.text(string(b), how, 0, min(depth, maxDepth-1))
		} else {
			s.bytes(b, how, 0, min(depth, maxDepth-1))
		}
		s.keep(b, how)
	}, func() { s.unpack(b, how, depth+1) })
}
