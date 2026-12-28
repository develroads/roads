package text

import (
	"testing"

	"github.com/develroads/roads/internal/alone"
)

func TestMain(m *testing.M) { alone.Main(m) }

func TestHidden(t *testing.T) {
	for name, s := range map[string]string{
		"escape": "a\x1b[m", "NUL": "a\x00", "DEL": "a\x7f", "C1": "a\u009b", "return": "a\rb", "not UTF-8": "a\xff", "cut short": "a\xc5",
		"override": "a\u202e", "isolate": "a\u2066", "isolate's end": "a\u2069", "no width": "a\u200b", "BOM": "\ufeffa", "soft hyphen": "a\u00ad",
		"word joiner": "a\u2060", "tag": "a\U000e0041", "line separator": "a\u2028", "paragraph separator": "a\u2029", "Hangul filler": "a\u3164",
	} {
		if _, _, found := Hidden(s); !found {
			t.Errorf("%s is seen", name)
		}
	}
	for _, s := range []string{"", "a\tb\nc", "šđčćž Шума", "می\u200cخواهم", "👩\u200d💻", "e\u0301", "a \ufffd that is written"} {
		if _, r, found := Hidden(s); found {
			t.Errorf("%q: %U is hidden", s, r)
		}
	}
	if at, r, _ := Hidden("šx\u200b"); at != 3 || r != '\u200b' {
		t.Errorf("%d, %U", at, r)
	}
}

func TestSeen(t *testing.T) {
	for s, n := range map[string]int{"": 0, "suma": 4, "šuma": 4, "s\u030cuma": 4, "👩\u200d💻": 2, "a\u200cb": 2, "म\u0941": 1} {
		if got := Seen(s); got != n {
			t.Errorf("%q: %d, not %d", s, got, n)
		}
	}
}
