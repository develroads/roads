package goproxy

import (
	"strings"
	"testing"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

func TestList(t *testing.T) {
	for list, want := range map[string]string{
		"": "", "off": "", "direct": "", "https://a.example,direct": "https://a.example", "off,https://a.example": "", "off|https://a.example": "",
		"direct,https://a.example": "", "direct|https://a.example": "", " off ,https://a.example": "", "https://b.example,off,https://a.example": "https://b.example",
		"https://b.example|https://a.example,direct": "https://b.example https://a.example", ",, a.example/x/": "https://a.example/x",
		"file:///x,http://127.0.0.1:1": "file:///x http://127.0.0.1:1", "offer.example,/x": "https://offer.example /x",
	} {
		if got := strings.Join(List(list), " "); got != want {
			t.Errorf("%q: %q, want %q", list, got, want)
		}
	}
}
