package author

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

func testIndex() *Index {
	return &Index{Provider: "openai", Model: "m", Dimensions: 2, Entries: []IndexEntry{
		{ID: "a", TextSHA256: TextDigest("a"), Vector: Vector{1, 0}},
		{ID: "b", TextSHA256: TextDigest("b"), Vector: Vector{0.6, 0.8}},
	}}
}

func wantIndexError(t *testing.T, what string, err error, code Code) {
	t.Helper()
	var e *IndexError
	if !errors.As(err, &e) || e.Code != code {
		t.Errorf("%s: %v, want %s", what, err, code)
	}
}

// TestIndexFileRoundTrip: what is written is what is read, and the same index
// gives the same bytes.
func TestIndexFileRoundTrip(t *testing.T) {
	data, err := testIndex().Encode()
	if err != nil {
		t.Fatal(err)
	}
	x, err := ParseIndex(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	again, err := x.Encode()
	if err != nil || !bytes.Equal(data, again) {
		t.Errorf("%v\n%s\n%s", err, data, again)
	}
	empty := &Index{Provider: "p", Model: "m", Dimensions: 2}
	if data, err = empty.Encode(); err != nil {
		t.Fatal(err)
	}
	if x, err = ParseIndex(data); err != nil || len(x.Entries) != 0 {
		t.Errorf("%v %+v", err, x)
	}
}

// TestParseIndexRefuses has one case for each rule about an index file, which is
// untrusted input. The message repeats nothing of the file.
func TestParseIndexRefuses(t *testing.T) {
	good, _ := testIndex().Encode()
	digest := TextDigest("a")
	for name, change := range map[string][2]string{
		"another format":           {"dkcp-index/1", "dkcp-index/2"},
		"no format":                {`"format":"dkcp-index/1",`, ""},
		"no provider":              {`"openai"`, `""`},
		"no model":                 {`"model":"m",`, ""},
		"an unknown member":        {`"model":"m"`, `"model":"m","secret-x":1`},
		"an unknown unit member":   {`"id":"a"`, `"id":"a","secret-x":1`},
		"a member twice":           {`"model":"m"`, `"model":"m","model":"m"`},
		"an id twice":              {`"id":"b"`, `"id":"a"`},
		"no id":                    {`"id":"b"`, `"id":""`},
		"no digest":                {digest, ""},
		"a digest in upper case":   {digest, strings.ToUpper(digest)},
		"dimensions that differ":   {`"dimensions":2`, `"dimensions":3`},
		"no dimensions":            {`"dimensions":2`, `"dimensions":0`},
		"too many dimensions":      {`"dimensions":2`, `"dimensions":8193`},
		"a shorter vector":         {"[1,0]", "[1]"},
		"a longer vector":          {"[1,0]", "[1,0,0]"},
		"an empty vector":          {"[1,0]", "[]"},
		"a vector of zeros":        {"[1,0]", "[0,-0]"},
		"a number that overflows":  {"[1,0]", "[1e39,0]"},
		"a number that vanishes":   {"[1,0]", "[1e-60,0]"},
		"null in a vector":         {"[1,0]", "[1,null]"},
		"text in a vector":         {"[1,0]", `[1,"NaN"]`},
		"NaN":                      {"[1,0]", "[1,NaN]"},
		"a list in a vector":       {"[1,0]", "[1,[0]]"},
		"null as a vector":         {"[1,0]", "null"},
		"something after the file": {"\n]}\n", "\n]}{}"},
		"a file that ends early":   {"\n]}\n", ""},
	} {
		bad := strings.Replace(string(good), change[0], change[1], 1)
		if bad == string(good) {
			t.Fatalf("%s changes nothing", name)
		}
		_, err := ParseIndex([]byte(bad))
		wantIndexError(t, name, err, CodeIndexInvalid)
		if strings.Contains(err.Error(), "secret-x") {
			t.Errorf("%s: the message repeats the file: %v", name, err)
		}
	}
	for _, text := range []string{"", "null", "{}", "[]", `{"format":"dkcp-index/1","provider":"p","model":"m","dimensions":2,"units":null}`} {
		_, err := ParseIndex([]byte(text))
		wantIndexError(t, text, err, CodeIndexInvalid)
	}
	_, err := ParseIndex(make([]byte, MaxIndexBytes+1))
	wantIndexError(t, "a large file", err, CodeIndexTooLarge)
	_, err = ParseIndex([]byte(`{"format":"dkcp-index/1","provider":"p","model":"m","dimensions":1,"units":[` + strings.Repeat(`{"id":"","text_sha256":"","vector":[1]},`, MaxIndexUnits) + `{"id":"","text_sha256":"","vector":[1]}]}`))
	wantIndexError(t, "many units", err, CodeIndexTooLarge)
	long := strings.Replace(string(good), "[1,0]", "["+strings.Repeat("1,", MaxDimensions)+"1]", 1)
	_, err = ParseIndex([]byte(long))
	wantIndexError(t, "a very long vector", err, CodeIndexInvalid)

	wantIndexError(t, "another model", testIndex().MadeWith("openai", "m2"), CodeIndexModelDiffers)
	wantIndexError(t, "another provider", testIndex().MadeWith("gemini", "m"), CodeIndexModelDiffers)
	if err := testIndex().MadeWith("openai", "m"); err != nil {
		t.Error(err)
	}
}

func FuzzParseIndex(f *testing.F) {
	good, _ := testIndex().Encode()
	f.Add(good)
	f.Fuzz(func(t *testing.T, data []byte) {
		x, err := ParseIndex(data)
		if err != nil {
			return
		}
		if _, err := x.Encode(); err != nil {
			t.Fatalf("an index that was read cannot be written: %v", err)
		}
		if mean, ok := x.Baseline(); ok && !(mean >= -1 && mean <= 1) {
			t.Fatalf("baseline %v", mean)
		}
		if len(x.Entries) > 0 {
			similarities, err := x.Similarities(x.Entries[0].Vector)
			for id, v := range similarities {
				if !(v >= -1 && v <= 1) {
					t.Fatalf("%q: similarity %v", id, v)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestBaseline compares the one pass with the mean over every pair.
func TestBaseline(t *testing.T) {
	x := &Index{Dimensions: 3, Entries: []IndexEntry{{Vector: Vector{1, 0, 0}}, {Vector: Vector{3, 4, 0}}, {Vector: Vector{0, 2, 1}}, {Vector: Vector{-1, 0, 5}}}}
	sum, pairs := 0.0, 0.0
	for i := range x.Entries {
		for j := range i {
			v, w := x.Entries[i].Vector, x.Entries[j].Vector
			sum, pairs = sum+v.dot(w)/(v.norm()*w.norm()), pairs+1
		}
	}
	if mean, ok := x.Baseline(); !ok || math.Abs(mean-sum/pairs) > 1e-12 {
		t.Errorf("%v %v, want %v", mean, ok, sum/pairs)
	}
	x.Entries = x.Entries[:1]
	if _, ok := x.Baseline(); ok {
		t.Error("one unit has no pair")
	}
}

func TestSimilarities(t *testing.T) {
	got, err := testIndex().Similarities(Vector{2, 0})
	if err != nil || got["a"] != 1 || math.Abs(got["b"]-0.6) > 1e-7 {
		t.Errorf("%v %v", got, err)
	}
	_, err = testIndex().Similarities(Vector{1, 0, 0})
	wantIndexError(t, "another length", err, CodeIndexModelDiffers)
	_, err = testIndex().Similarities(Vector{0, 0})
	wantIndexError(t, "zeros", err, CodeIndexInvalid)
}

// TestIndexPath: a model name gives a plain file name, and two models never the
// same one, also where a file system knows no letter case.
func TestIndexPath(t *testing.T) {
	if got := IndexPath("openai", "text-embedding-3-small"); got != ".kcp/index/openai-text-embedding-3-small.json" {
		t.Error(got)
	}
	seen := map[string]string{}
	for _, model := range []string{"a/b", "a:b", "a_b", "A_b", "../../x", "x", "", "é", strings.Repeat("m", 300), strings.Repeat("m", 301), "a b"} {
		got := IndexPath("p", model)
		name := strings.TrimPrefix(got, IndexDir+"/")
		if strings.ContainsAny(name, `/\: `) || name != strings.ToLower(name) || len(name) > 120 || strings.HasPrefix(name, ".") {
			t.Errorf("%q: %q", model, got)
		}
		if other, taken := seen[got]; taken {
			t.Errorf("%q and %q share %s", model, other, got)
		}
		seen[got] = model
	}
}

func TestIndexText(t *testing.T) {
	for _, tc := range []struct {
		intent, summary, want string
		triggers              []string
	}{
		{"How?", "Short.\n", "How?\n\na, b\n\nShort.", []string{"a", "b"}},
		{" How? ", " ", "How?", nil},
		{"", "", "", nil},
		{"\xffx", "", "\uFFFDx", nil},
	} {
		if got := IndexText(tc.intent, tc.triggers, tc.summary); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
	if got := IndexText("é", nil, strings.Repeat("é", MaxIndexTextChars)); len([]rune(got)) != MaxIndexTextChars {
		t.Errorf("%d characters", len([]rune(got)))
	}
}
