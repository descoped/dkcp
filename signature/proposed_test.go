package signature

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// proposed is the directory of the vectors this package proposes for the upstream suite. They are in the upstream
// formats, with a _note member that names the finding each one pins.
const proposed = "../conformance/proposed/vectors/signature"

// proposedEnvelopeReasons gives the reason this package reports for each proposed envelope vector, and "" for a
// well-formed one.
var proposedEnvelopeReasons = map[string]Reason{
	"valid-duplicate-name-inside-ignored-member":                    "",
	"malformed-duplicate-member-escaped-name":                       ReasonEnvelopeDuplicateMember,
	"malformed-additional-signatures-duplicate-member-escaped-name": ReasonEnvelopeDuplicateMember,
	"malformed-lone-surrogate-key-id":                               ReasonEnvelopeLoneSurrogate,
	"valid-additional-signatures-empty-under-non-eddsa-top":         "",
	"valid-nesting-depth-32":                                        "",
	"malformed-nesting-depth-20000":                                 ReasonEnvelopeNotJSON,
}

// findingOf returns the finding a _note names, such as "SG3". Every proposed vector must name one.
func findingOf(t *testing.T, name, note string) string {
	t.Helper()
	rest, found := strings.CutPrefix(note, "Finding ")
	id, _, _ := strings.Cut(rest, " ")
	if !found || !strings.HasPrefix(id, "SG") {
		t.Errorf("%s: the _note does not start with the finding it pins: %q", name, note)
	}
	return id
}

// nestingDepth returns the deepest nesting of arrays and objects in a JSON text that has no bracket inside a
// string, which holds for the proposed vectors.
func nestingDepth(raw []byte) int {
	depth, deepest := 0, 0
	for _, c := range raw {
		switch c {
		case '{', '[':
			depth++
			deepest = max(deepest, depth)
		case '}', ']':
			depth--
		}
	}
	return deepest
}

// TestConformanceProposedEnvelopeVectors runs the proposed envelope vectors: 7 of 7. Beyond the expected result it
// checks what each vector says about itself, so that the file can be offered upstream as it is.
func TestConformanceProposedEnvelopeVectors(t *testing.T) {
	var file struct {
		SchemaNote string `json:"$schema_note"`
		Note       string `json:"_note"`
		Generated  string `json:"generated"`
		RFC        string `json:"rfc"`
		Vectors    []struct {
			envelopeVector
			Finding string `json:"_note"`
		} `json:"vectors"`
	}
	readJSON(t, proposed+"/envelope-strict-parsing.json", &file)
	if file.Note == "" {
		t.Error("the file has no _note")
	}
	const total = 7
	wantPerFinding := map[string]int{"SG3": 3, "SG4": 1, "SG5": 1, "SG6": 2}
	message, _ := eddsaVectorMessages(t)
	passed := 0
	perFinding := map[string]int{}
	seen := map[string]bool{}
	for _, v := range file.Vectors {
		if seen[v.Name] {
			t.Errorf("%s: the name is used twice", v.Name)
		}
		seen[v.Name] = true
		perFinding[findingOf(t, v.Name, v.Finding)]++
		wantReason, known := proposedEnvelopeReasons[v.Name]
		if !known {
			t.Errorf("%s: the vector is not in proposedEnvelopeReasons", v.Name)
			continue
		}
		// Each case is decided by the rule it names: none is too large or badly encoded.
		raw := v.bytes(t)
		if len(raw) > MaxEnvelopeSize || !utf8.Valid(raw) {
			t.Errorf("%s: the file is over the size limit or not UTF-8", v.Name)
			continue
		}
		if v.Rule == nil || v.Note == "" {
			t.Errorf("%s: the vector has no rule or no note", v.Name)
			continue
		}
		if !checkEnvelopeVector(t, v.envelopeVector, wantReason) {
			continue
		}
		ok := true
		switch v.Name {
		case "valid-duplicate-name-inside-ignored-member", "valid-nesting-depth-32":
			// An ignored member does not change the result: the envelope is the baseline's and verifies as it.
			if result := Verify(message, raw); !result.Verified || len(result.Candidates) != 1 ||
				result.Candidates[0].KeyID != "conformance-key-1" || result.Candidates[0].PublicKey != goodKey {
				t.Errorf("%s: Verify = %+v", v.Name, result)
				ok = false
			}
		case "valid-additional-signatures-empty-under-non-eddsa-top":
			// The envelope carries the key and signature of upstream's kcp-valid, and has one candidate.
			result := Verify(decodeBase64(t, v.Name, selfTestHybridMessage), raw)
			if !result.Verified || len(result.Candidates) != 1 || result.Candidates[0].Algorithm != MLDSA65Ed25519 {
				t.Errorf("%s: Verify = %+v", v.Name, result)
				ok = false
			}
		}
		wantDepth := map[string]int{"valid-nesting-depth-32": 32, "malformed-nesting-depth-20000": 20001}
		if want, has := wantDepth[v.Name]; has && nestingDepth(raw) != want {
			t.Errorf("%s: the nesting depth is %d, want %d", v.Name, nestingDepth(raw), want)
			ok = false
		}
		if ok {
			passed++
		}
	}
	for name := range proposedEnvelopeReasons {
		if !seen[name] {
			t.Errorf("%s is in proposedEnvelopeReasons and not in the vector file", name)
		}
	}
	for finding, want := range wantPerFinding {
		if perFinding[finding] != want {
			t.Errorf("finding %s has %d vectors, want %d", finding, perFinding[finding], want)
		}
	}
	t.Logf("proposed envelope vectors: %d of %d passed", passed, len(file.Vectors))
	if len(file.Vectors) != total || passed != total {
		t.Fatalf("proposed envelope vectors: %d of %d passed, want %d of %d", passed, len(file.Vectors), total, total)
	}
}

// TestConformanceProposedEdDSAVectors runs the proposed Ed25519 vectors: 2 of 2. They are the two inputs on which
// libraries differ, and the expected results are the ones this package gives with the standard library.
func TestConformanceProposedEdDSAVectors(t *testing.T) {
	var file struct {
		SchemaNote string `json:"$schema_note"`
		Note       string `json:"_note"`
		Generated  string `json:"generated"`
		RFC        string `json:"rfc"`
		Vectors    []struct {
			signatureVector
			Finding string `json:"_note"`
		} `json:"vectors"`
	}
	readJSON(t, proposed+"/eddsa-edge-cases.json", &file)
	if file.Note == "" {
		t.Error("the file has no _note")
	}
	const total = 2
	wantExpect := map[string]string{"eddsa-small-order-public-key": "valid", "eddsa-non-canonical-s": "invalid"}
	passed := 0
	for _, v := range file.Vectors {
		if findingOf(t, v.Name, v.Finding) != "SG7" {
			t.Errorf("%s: the vector does not name finding SG7", v.Name)
			continue
		}
		if want, known := wantExpect[v.Name]; !known || v.Expect != want || v.Source == "" {
			t.Errorf("%s: expectation %q, want %q and a source", v.Name, v.Expect, want)
			continue
		}
		if checkEdDSAVector(t, v.signatureVector) {
			passed++
		}
	}
	t.Logf("proposed EdDSA vectors: %d of %d passed", passed, len(file.Vectors))
	if len(file.Vectors) != total || passed != total {
		t.Fatalf("proposed EdDSA vectors: %d of %d passed, want %d of %d", passed, len(file.Vectors), total, total)
	}
}
