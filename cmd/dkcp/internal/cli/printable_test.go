package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// What printable returns holds no byte and no character that acts on a
// terminal, and text without any is returned as it is.
func TestPrintable(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain text", "how do I deploy?", "how do I deploy?"},
		{"text beyond ASCII", "blåbær-🫐 日本語 עברית", "blåbær-🫐 日本語 עברית"},
		{"a backslash stays", `C:\x1b`, `C:\x1b`},
		{"empty", "", ""},

		{"escape", "red\x1b[31m", `red\x1b[31m`},
		{"line feed and tab", "a\nb\tc", `a\x0ab\x09c`},
		{"carriage return", "safe\rEVIL", `safe\x0dEVIL`},
		{"NUL and DEL", "a\x00b\x7fc", `a\x00b\x7fc`},
		{"bell", "unit\x07bell", `unit\x07bell`},
		{"C1 next line, encoded", "a\u0085b", `a\x85b`},
		{"C1 control sequence introducer, encoded", "a\u009b31mb", `a\x9b31mb`},

		// Not valid UTF-8: every such byte is written out. A terminal in an
		// 8-bit character set reads 0x9b as the control sequence introducer.
		{"raw 0x9b", "a\x9b31mb", `a\x9b31mb`},
		{"lone continuation byte", "a\x80b", `a\x80b`},
		{"lone lead byte at the end", "a\xc3", `a\xc3`},
		{"truncated three-byte sequence", "a\xe2\x82", `a\xe2\x82`},
		{"overlong encoding of NUL", "a\xc0\x80b", `a\xc0\x80b`},
		{"overlong encoding of escape", "a\xc0\x9bb", `a\xc0\x9bb`},
		{"overlong encoding of slash", "a\xe0\x80\xafb", `a\xe0\x80\xafb`},
		{"surrogate half", "a\xed\xa0\x80b", `a\xed\xa0\x80b`},
		{"beyond U+10FFFF", "a\xf4\x90\x80\x80b", `a\xf4\x90\x80\x80b`},
		{"0xff", "a\xffb", `a\xffb`},
		{"invalid bytes around valid text", "\xffø\xfe", `\xffø\xfe`},

		// Characters that reorder or hide the text around them.
		{"right-to-left override", "safe\u202egnp.exe", `safe\u{202e}gnp.exe`},
		{"embeddings and pop", "\u202a\u202b\u202c\u202d", `\u{202a}\u{202b}\u{202c}\u{202d}`},
		{"isolates", "\u2066\u2067\u2068\u2069", `\u{2066}\u{2067}\u{2068}\u{2069}`},
		{"line and paragraph separator", "a\u2028b\u2029c", `a\u{2028}b\u{2029}c`},
		// The neighbours of the ranges are ordinary characters.
		{"neighbours", "\u2027\u202f\u00a0", "\u2027\u202f\u00a0"},
		{"directional marks", "a\u200e\u200f\u061cb", `a\u{200e}\u{200f}\u{061c}b`},
		{"zero width space, byte order mark and soft hyphen", "a\u200b\ufeff\u00adb", `a\u{200b}\u{feff}\u{00ad}b`},
		{"tag characters", "a\U000e0001\U000e0041b", `a\u{e0001}\u{e0041}b`},
		{"characters shown as nothing", "a\u034f\u3164\u2065b", `a\u{034f}\u{3164}\u{2065}b`},
		{"variation selectors", "a\ufe00\U000e0100\u180bb", `a\u{fe00}\u{e0100}\u{180b}b`},
		{"the text and emoji selectors stay", "\u2764\ufe0f \u2764\ufe0e", "\u2764\ufe0f \u2764\ufe0e"},
		{"joiners stay", "\U0001f469\u200d\U0001f467 \u0645\u06cc\u200c\u062e", "\U0001f469\u200d\U0001f467 \u0645\u06cc\u200c\u062e"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := printable(tc.in)
			if got != tc.want {
				t.Errorf("printable(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("printable(%q) is not valid UTF-8: %q", tc.in, got)
			}
			for _, r := range got {
				if isControl(r) || isReordering(r) {
					t.Errorf("printable(%q) holds %U", tc.in, r)
				}
			}
		})
	}
}

// Every byte value alone, and after a lead byte, comes out harmless.
func TestPrintableOfEveryByte(t *testing.T) {
	for b := 0; b < 256; b++ {
		for _, in := range []string{string([]byte{byte(b)}), string([]byte{0xe2, byte(b)}), string([]byte{byte(b), 0x9b})} {
			got := printable(in)
			if !utf8.ValidString(got) {
				t.Fatalf("printable(%q) is not valid UTF-8: %q", in, got)
			}
			for _, r := range got {
				if isControl(r) || isReordering(r) {
					t.Fatalf("printable(%q) holds %U", in, r)
				}
			}
		}
	}
}

// JSON output keeps its meaning and holds no character that acts on a
// terminal: the ones encoding/json leaves alone are written as escapes.
func TestTerminalSafeJSON(t *testing.T) {
	in := map[string]string{
		"c1":    "a\u009b31mb\u0085",
		"del":   "a\x7fb",
		"bidi":  "safe\u202egnp.exe\u2066x\u2069",
		"seps":  "a\u2028b\u2029c",
		"tags":  "a\U000e0001\U000e0041b\u200b",
		"plain": "blåbær-🫐 <&> \\ \"quoted\"",
		"c0":    "a\x1b[31m\nb",
	}
	text, err := marshalJSON(in, "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range string(text) {
		if (isControl(r) && r != '\n') || isReordering(r) {
			t.Errorf("the JSON holds %U: %q", r, text)
		}
	}
	var back map[string]string
	if err := json.Unmarshal(text, &back); err != nil {
		t.Fatalf("the JSON does not parse: %v\n%s", err, text)
	}
	for k, v := range in {
		if back[k] != v {
			t.Errorf("%s: read back %q, want %q", k, back[k], v)
		}
	}
	for _, want := range []string{`\u009b`, `\u0085`, `\u007f`, `\u202e`, `\u2066`, `blåbær-🫐 <&>`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the JSON lacks %s:\n%s", want, text)
		}
	}
	// Text without such characters is the encoder's output, byte for byte.
	plain, err := marshalJSON(map[string]string{"k": "blåbær-🫐"}, "")
	if err != nil || string(plain) != "{\"k\":\"blåbær-🫐\"}\n" {
		t.Errorf("plain JSON %q, %v", plain, err)
	}
}
