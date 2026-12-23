package query

import (
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// The number of vectors in question-terms.json. A change means the file
// changed; never adjust the number to make the test pass.
const wantQuestionVectors = 29

// TestConformanceProposedQuestionTerms reads the proposed vectors for the
// step from a question in free text to terms (finding Q12) and checks
// SplitQuestion against each. The expected terms were derived by hand.
func TestConformanceProposedQuestionTerms(t *testing.T) {
	data, err := os.ReadFile("../conformance/proposed/vectors/question-terms.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Note    string `json:"_note"`
		Finding string `json:"finding"`
		Vectors []struct {
			Name  string   `json:"name"`
			Note  string   `json:"note"`
			Text  string   `json:"text"`
			Terms []string `json:"terms"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Finding != "Q12" || !strings.Contains(file.Note, "Q12") {
		t.Errorf("the file does not name finding Q12")
	}
	names := map[string]bool{}
	for _, v := range file.Vectors {
		if v.Name == "" || v.Note == "" {
			t.Errorf("a vector lacks a name or a note: %+v", v)
		}
		if names[v.Name] {
			t.Errorf("the name %q is used twice", v.Name)
		}
		names[v.Name] = true
		t.Run(v.Name, func(t *testing.T) {
			got, refused := SplitQuestion(v.Text)
			if refused != nil {
				t.Fatalf("SplitQuestion(%+q) is refused: %v", v.Text, refused)
			}
			if len(got) == 0 && len(v.Terms) == 0 {
				return
			}
			if !reflect.DeepEqual(got, v.Terms) {
				t.Errorf("SplitQuestion(%+q)\n got %+q\nwant %+q", v.Text, got, v.Terms)
			}
		})
	}
	if len(file.Vectors) != wantQuestionVectors {
		t.Errorf("ran %d vectors, want %d", len(file.Vectors), wantQuestionVectors)
	}
}

// TestSplitQuestionTermsAreStable checks the properties every result has,
// whatever the text: each term is in normal form, has no white space, starts
// and ends with a character that is not trimmed, and appears once; splitting
// the terms joined by spaces gives the same terms; and Run accepts them.
func TestSplitQuestionTermsAreStable(t *testing.T) {
	texts := []string{
		"How do I deploy?",
		"  A  a  Å  å  ",
		"«Kundeservice», (kundeservice) og KUNDESERVICE!",
		"\u00a0\u3000x\u2028y\u2029z\u0085w",
		"J\u030C \u01F0",
		"\xff\xfe broken \xc3 bytes",
		strings.Repeat("word ", 500),
		strings.Repeat("?", 1000),
		strings.Repeat("x", MaxQuestionBytes),
	}
	for _, text := range texts {
		checkSplit(t, text)
	}
}

// checkSplit checks one text: a refusal has one of the four codes and no
// terms, and terms that are returned have the properties above.
func checkSplit(t *testing.T, text string) {
	t.Helper()
	terms, refused := SplitQuestion(text)
	if refused != nil {
		switch refused.Code {
		case CodeQuestionTooLong, CodeQuestionInvalid, CodeTooManyTerms, CodeTermTooLong:
		default:
			t.Errorf("%+q: refused with the code %q", text, refused.Code)
		}
		if terms != nil {
			t.Errorf("%+q: refused, and terms are returned", text)
		}
		if refused.Code == CodeQuestionTooLong != (len(text) > MaxQuestionBytes) {
			t.Errorf("%+q: %d bytes, code %s", text, len(text), refused.Code)
		}
		return
	}
	if len(terms) > MaxTerms {
		t.Errorf("%+q: %d terms", text, len(terms))
	}
	seen := map[string]bool{}
	for _, term := range terms {
		if term == "" {
			t.Errorf("%+q: an empty term", text)
			continue
		}
		if !utf8.ValidString(term) {
			t.Errorf("%+q: the term %+q is not valid UTF-8", text, term)
		}
		if utf8.RuneCountInString(term) > MaxTermLength {
			t.Errorf("%+q: a term of %d code points", text, utf8.RuneCountInString(term))
		}
		if Normalize(term) != term {
			t.Errorf("%+q: the term %+q is not in normal form", text, term)
		}
		if strings.IndexFunc(term, unicode.IsSpace) >= 0 {
			t.Errorf("%+q: the term %+q has white space", text, term)
		}
		first, _ := utf8.DecodeRuneInString(term)
		last, _ := utf8.DecodeLastRuneInString(term)
		if isPunctuation(first) || isPunctuation(last) {
			t.Errorf("%+q: the term %+q starts or ends with punctuation", text, term)
		}
		if seen[term] {
			t.Errorf("%+q: the term %+q appears twice", text, term)
		}
		seen[term] = true
	}
	// What SplitQuestion returns, Run accepts.
	if _, err := (&Request{Terms: terms, Scorer: ScorerGuarded, Now: testNow}).check(); err != nil {
		t.Errorf("%+q: Run refuses the terms: %v", text, err)
	}
	// Normal form can be longer than the text, so the joined terms may be
	// over the limit on the text; the round trip is checked when they are
	// not.
	joined := strings.Join(terms, " ")
	if len(joined) > MaxQuestionBytes {
		return
	}
	again, refused := SplitQuestion(joined)
	if refused != nil || !equal(terms, again) {
		t.Errorf("%+q: splitting the joined terms gives %+q (%v), not %+q", text, again, refused, terms)
	}
}

// TestSplitQuestionBounds is one case per bound, at the bound and one past
// it. A text over a bound is refused with a code; it is never cut.
func TestSplitQuestionBounds(t *testing.T) {
	words := func(n int) string {
		var b strings.Builder
		for i := range n {
			b.WriteString("w" + strconv.Itoa(i) + " ")
		}
		return b.String()
	}
	cases := []struct {
		name, text string
		code       string // "" when the text is accepted
		terms      int
	}{
		{"the longest text", strings.Repeat("ab ", MaxQuestionBytes/3) + "ab", "", 1},
		{"one byte over", strings.Repeat("ab ", MaxQuestionBytes/3) + "abc", CodeQuestionTooLong, 0},
		{"far over, and nothing is read", strings.Repeat("\xff", 1<<20), CodeQuestionTooLong, 0},
		{"the bound is in bytes, not characters", strings.Repeat("å", MaxQuestionBytes/2+1), CodeQuestionTooLong, 0},
		{"the most terms", words(MaxTerms), "", MaxTerms},
		{"one term over", words(MaxTerms + 1), CodeTooManyTerms, 0},
		{"repeated words are one term", strings.Repeat("Deploy deploy ", MaxTerms+1), "", 1},
		{"words of punctuation are no terms", strings.Repeat("?! ", 2*MaxTerms) + words(MaxTerms), "", MaxTerms},
		{"the longest term", strings.Repeat("x", MaxTermLength), "", 1},
		{"one character over", strings.Repeat("x", MaxTermLength+1), CodeTermTooLong, 0},
		{"the length is in code points", strings.Repeat("å", MaxTermLength), "", 1},
		{"trimmed punctuation does not count", "(" + strings.Repeat("x", MaxTermLength) + ")?", "", 1},
		{"a long word after 64 terms: the first bound that is met", words(MaxTerms) + strings.Repeat("x", MaxTermLength+1), CodeTermTooLong, 0},
		{"not UTF-8", "deploy \xff", CodeQuestionInvalid, 0},
		{"a cut multi-byte character", "deploy \xc3", CodeQuestionInvalid, 0},
		{"a surrogate half in UTF-8", "deploy \xed\xa0\x80", CodeQuestionInvalid, 0},
		{"empty", "", "", 0},
		{"only punctuation", "?!", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			terms, refused := SplitQuestion(tc.text)
			code := ""
			if refused != nil {
				code = refused.Code
			}
			if code != tc.code || len(terms) != tc.terms {
				t.Fatalf("code %q with %d terms, want %q with %d", code, len(terms), tc.code, tc.terms)
			}
			if refused != nil && terms != nil {
				t.Error("a refusal returns terms")
			}
			checkSplit(t, tc.text)
		})
	}
}

// TestSplitQuestionNormalFormCanGrow pins why the limit on a term is checked
// on the normal form: a character can be longer in normal form than as
// written, and the count Run makes is of the normal form.
func TestSplitQuestionNormalFormCanGrow(t *testing.T) {
	// U+0958 (DEVANAGARI LETTER QA) is excluded from composition: its
	// normal form is the two code points U+0915 U+093C.
	terms := split(t, "\u0958")
	if len(terms) != 1 || utf8.RuneCountInString(terms[0]) != 2 {
		t.Fatalf("%+q", terms)
	}
	if _, refused := SplitQuestion(strings.Repeat("\u0958", MaxTermLength/2)); refused != nil {
		t.Errorf("%d code points in normal form are refused: %v", MaxTermLength, refused)
	}
	_, refused := SplitQuestion(strings.Repeat("\u0958", MaxTermLength/2+1))
	if refused == nil || refused.Code != CodeTermTooLong {
		t.Errorf("%d code points in normal form: %v", MaxTermLength+2, refused)
	}
}

// FuzzSplitQuestion checks the same properties on arbitrary text.
func FuzzSplitQuestion(f *testing.F) {
	for _, seed := range []string{"How do I deploy?", "", "a\u0301 B", "\xff", "x\u200by", "«a» (b) c++",
		strings.Repeat("a b c d e f g h ", 9), strings.Repeat("x", 300), "\u0958\u0958"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		checkSplit(t, text)
	})
}
