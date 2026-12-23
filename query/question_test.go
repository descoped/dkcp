package query

import (
	"encoding/json"
	"os"
	"reflect"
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
			got := SplitQuestion(v.Text)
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
// and ends with a character that is not trimmed, and appears once; and
// splitting the terms joined by spaces gives the same terms.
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
	}
	for _, text := range texts {
		checkSplit(t, text)
	}
}

func checkSplit(t *testing.T, text string) {
	t.Helper()
	terms := SplitQuestion(text)
	seen := map[string]bool{}
	for _, term := range terms {
		if term == "" {
			t.Errorf("%+q: an empty term", text)
			continue
		}
		if !utf8.ValidString(term) {
			t.Errorf("%+q: the term %+q is not valid UTF-8", text, term)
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
	again := SplitQuestion(strings.Join(terms, " "))
	if len(terms) != len(again) {
		t.Errorf("%+q: splitting the joined terms gives %+q, not %+q", text, again, terms)
		return
	}
	for i := range terms {
		if terms[i] != again[i] {
			t.Errorf("%+q: splitting the joined terms gives %+q, not %+q", text, again, terms)
			return
		}
	}
}

// FuzzSplitQuestion checks the same properties on arbitrary text.
func FuzzSplitQuestion(f *testing.F) {
	for _, seed := range []string{"How do I deploy?", "", "a\u0301 B", "\xff", "x\u200by", "«a» (b) c++"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4096 {
			return
		}
		checkSplit(t, text)
	})
}
