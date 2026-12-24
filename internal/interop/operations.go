package interop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// The operations that ask an implementation for one function's answer. A command-line tool does not print these
// answers, so a small probe program calls the function in the reference package (see probes/).
const (
	// OpValues: what the fields of a manifest parsed to.
	OpValues Operation = "values"
	// OpSignature: the verification of an envelope against the bytes of a manifest.
	OpSignature Operation = "signature"
	// OpDigest: the digest of the content a unit path names (SPEC §4.21.1).
	OpDigest Operation = "digest"
	// OpComposition: the units and the include states of a composed manifest (SPEC §3.11).
	OpComposition Operation = "composition"
)

// Operations lists every operation, in the order of the report.
var Operations = []Operation{OpValidate, OpValues, OpQuery, OpSignature, OpDigest, OpComposition}

// A Prober answers the operations above, for many inputs in one call. A method returns ErrUnsupported when the
// implementation has no such function.
type Prober interface {
	Values(ctx context.Context, manifests []string) ([]ValuesOutcome, error)
	Signatures(ctx context.Context, cases []SignatureCase) ([]SignatureOutcome, error)
	Digests(ctx context.Context, cases []DigestCase) ([]DigestOutcome, error)
	Compositions(ctx context.Context, cases []CompositionCase) ([]CompositionOutcome, error)
}

// ValuesOutcome is what the fields of one manifest parsed to.
type ValuesOutcome struct {
	// ParseError is true when the parser refused the manifest; there are no values then.
	ParseError bool `json:"parse_error"`
	// Values maps a dotted path (units.0.scope) to the value. A field that reads as not declared is absent, and
	// so is an empty list: the reference models use an empty list for a list that was not written.
	Values map[string]any `json:"values,omitempty"`
}

// The fields whose values are compared, by the names of the specification. They are the scalars and lists that
// every model has, and the nested fields that other parts of the specification compute with.
var (
	rootFields = []string{"kcp_version", "project", "version", "updated", "language"}
	unitFields = []string{
		"id", "aliases", "path", "kind", "intent", "scope", "audience", "triggers", "format", "content_type", "language",
		"validated", "update_frequency", "depends_on", "supersedes", "deprecated", "access", "auth_scope", "sensitivity",
		"requires_capabilities", "not_for", "not_for_strict", "load_eligible", "authority_level",
		"temporal.valid_from", "temporal.valid_until", "temporal.superseded_by",
		"content_hash.algorithm", "content_hash.value", "freshness_policy.max_age_days",
		"delegation.max_depth", "discovery.verification_status", "discovery.confidence",
		"hints.token_estimate", "hints.summary_unit",
	}
	relationshipFields = []string{"from", "to", "type"}
)

// pickValues reads the compared fields out of a manifest given as plain maps and lists.
func pickValues(m map[string]any) map[string]any {
	out := map[string]any{}
	pick := func(from any, prefix string, fields []string) {
		for _, field := range fields {
			cur := from
			for _, hop := range strings.Split(field, ".") {
				block, _ := cur.(map[string]any)
				cur = block[hop]
			}
			if v := reflect.ValueOf(cur); cur == nil || v.Kind() == reflect.Slice && v.Len() == 0 {
				continue
			}
			out[prefix+field] = cur
		}
	}
	pick(m, "", rootFields)
	for _, list := range []struct {
		name   string
		fields []string
	}{{"units", unitFields}, {"relationships", relationshipFields}} {
		entries, _ := m[list.name].([]any)
		for i, e := range entries {
			pick(e, list.name+"."+strconv.Itoa(i)+".", list.fields)
		}
	}
	return out
}

// The three results of verifying an envelope.
const (
	SignatureVerified  = "verified"
	SignatureFailed    = "failed"
	SignatureMalformed = "malformed"
)

// A SignatureCase is an envelope and the bytes it is said to sign.
type SignatureCase struct {
	// Name identifies the case; Input is the file it comes from.
	Name, Input        string
	Manifest, Envelope []byte
}

// SignatureOutcome is the result of verifying one envelope.
type SignatureOutcome struct {
	Result string `json:"result"`
	// Reason is the implementation's own code or text for a result that is not "verified". It is not compared.
	Reason string `json:"reason,omitempty"`
	// Candidates lists the signatures of a verified envelope in envelope order, each as
	// "<position> <key id> <algorithm> <status>".
	Candidates []string `json:"candidates,omitempty"`
}

// A DigestCase asks for the digest of Path under the directory Dir.
type DigestCase struct {
	Name, Input, Dir, Path, Algorithm string
}

// DigestOutcome is a digest in lower-case hexadecimal, or the reason there is none.
type DigestOutcome struct {
	Digest string `json:"digest,omitempty"`
	Error  string `json:"error,omitempty"`
}

// A CompositionCase is a manifest with includes. Dir is absolute, Entry relative to it.
type CompositionCase struct {
	Name, Input, Dir, Entry string
}

// CompositionOutcome is a composed manifest, reduced to what both sides report.
type CompositionOutcome struct {
	// Error is the reason the composition was refused; Units is then empty.
	Error string `json:"error,omitempty"`
	// Includes are the include entries of the entry manifest, each as "<source> <state>".
	Includes []string `json:"includes"`
	// Units are the ids of the units of the composed manifest, in order.
	Units []string `json:"units"`
}

// SignedDir holds manifests signed by dkcp and by the reference tool, so that each side verifies what the other
// wrote. The private keys were not kept.
const SignedDir = DataDir + "/signed"

// SignatureCases lists the envelopes the harness verifies: the upstream signature and envelope vectors, the
// signed manifests of the upstream serving fixtures and of the corpus, and the pairs of SignedDir.
func SignatureCases(root string) ([]SignatureCase, error) {
	var cases []SignatureCase
	read := func(rel string) ([]byte, error) {
		return readBounded(filepath.Join(root, filepath.FromSlash(rel)), maxInputFile)
	}
	for _, name := range []string{"eddsa", "ml-dsa-65-ed25519"} {
		rel := "conformance/upstream/vectors/signature/" + name + ".json"
		data, err := read(rel)
		if err != nil {
			return nil, err
		}
		var file struct {
			Vectors []struct {
				Name      string `json:"name"`
				Algorithm string `json:"algorithm"`
				Message   []byte `json:"message_b64"`
				PublicKey string `json:"public_key"`
				Signature string `json:"signature"`
			} `json:"vectors"`
		}
		if err := json.Unmarshal(data, &file); err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		for _, v := range file.Vectors {
			// A vector is one signature. In an envelope of its own it reaches the public function of both sides.
			env, err := json.Marshal(map[string]string{
				"key_id": "vector", "algorithm": v.Algorithm, "public_key": v.PublicKey, "signature": v.Signature,
			})
			if err != nil {
				return nil, err
			}
			cases = append(cases, SignatureCase{Name: name + "/" + v.Name, Input: rel, Manifest: v.Message, Envelope: env})
		}
	}

	rel := "conformance/upstream/vectors/envelope/strict-parsing.json"
	data, err := read(rel)
	if err != nil {
		return nil, err
	}
	var file struct {
		Vectors []struct {
			Name     string `json:"name"`
			Envelope string `json:"sig_file_base64"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	// The envelopes of this file are mutations of the one of the fixture clean-signed.
	signed, err := read(FixturesDir + "/serving/clean-signed/knowledge.yaml")
	if err != nil {
		return nil, err
	}
	for _, v := range file.Vectors {
		env, err := base64.StdEncoding.DecodeString(v.Envelope)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", rel, v.Name, err)
		}
		cases = append(cases, SignatureCase{Name: "envelope/" + v.Name, Input: rel, Manifest: signed, Envelope: env})
	}

	for _, dir := range []struct{ rel, prefix string }{
		{FixturesDir + "/serving", "serving"}, {CorpusDir, "corpus"}, {SignedDir, "signed"},
	} {
		base := filepath.Join(root, filepath.FromSlash(dir.rel))
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml.sig") {
				return err
			}
			rel, err := filepath.Rel(root, strings.TrimSuffix(p, ".sig"))
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			c := SignatureCase{Name: dir.prefix + "/" + path.Base(path.Dir(rel)), Input: rel}
			if c.Manifest, err = read(rel); err != nil {
				return err
			}
			if c.Envelope, err = read(rel + ".sig"); err != nil {
				return err
			}
			cases = append(cases, c)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(cases, func(a, b SignatureCase) int { return strings.Compare(a.Name, b.Name) })
	return cases, nil
}

const digestVectors = "conformance/proposed/vectors/content-hash/content-hash.json"

// DigestCases lists the content-hash vectors that ask for a digest of ordinary content: files and directories,
// no symbolic link and no path that leaves the directory. A vector that describes its own small tree gets it
// written under scratch.
func DigestCases(root, scratch string) ([]DigestCase, error) {
	data, err := readBounded(filepath.Join(root, filepath.FromSlash(digestVectors)), maxInputFile)
	if err != nil {
		return nil, err
	}
	var file struct {
		Vectors []struct {
			Name      string `json:"name"`
			Path      string `json:"path"`
			Algorithm string `json:"algorithm"`
			Expect    string `json:"expect"`
			Files     []struct {
				Path      string  `json:"path"`
				Content   string  `json:"content"`
				Symlink   *string `json:"symlink"`
				Directory bool    `json:"directory"`
			} `json:"files"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", digestVectors, err)
	}
	var cases []DigestCase
vectors:
	for _, v := range file.Vectors {
		if v.Expect == "error" {
			continue
		}
		c := DigestCase{
			Name: v.Name, Input: digestVectors, Path: v.Path, Algorithm: v.Algorithm,
			Dir: filepath.Join(root, filepath.FromSlash(path.Dir(digestVectors)), "tree"),
		}
		if len(v.Files) > 0 {
			for _, f := range v.Files {
				if f.Symlink != nil {
					continue vectors
				}
			}
			c.Dir = filepath.Join(scratch, v.Name)
			for _, f := range v.Files {
				target := filepath.Join(c.Dir, filepath.FromSlash(f.Path))
				if f.Directory {
					err = os.MkdirAll(target, 0o755)
				} else {
					err = writeFile(target, []byte(f.Content))
				}
				if err != nil {
					return nil, err
				}
			}
		}
		cases = append(cases, c)
	}
	slices.SortFunc(cases, func(a, b DigestCase) int { return strings.Compare(a.Name, b.Name) })
	return cases, nil
}

const compositionDir = "conformance/proposed/composition"

// NotAskedCompositions are the proposed composition cases that are not part of the comparison, each with the
// reason. The harness gives the reference tools ordinary inputs, and it makes no network connection.
var NotAskedCompositions = map[string]string{
	"attestation-other-key-set-refused":                 "the refusal is about a root requirement, which the compared output does not show",
	"attestation-other-providers-refused":               "the refusal is about a root requirement, which the compared output does not show",
	"attestation-required-by-a-manifest-in-the-middle":  "the refusal is about a root requirement, which the compared output does not show",
	"attestation-requirement-lost":                      "the refusal is about a root requirement, which the compared output does not show",
	"attestation-same-statement-kept":                   "the case is about a root requirement, which the compared output does not show",
	"ceiling-stated-sensitivity-before-root-compliance": "the case is about a sensitivity ceiling, which the compared output does not show",
	"ceiling-stated-sensitivity-before-root-visibility": "the case is about a sensitivity ceiling, which the compared output does not show",
	"ceiling-unreadable-sensitivity-stays-unknown":      "the case is about a sensitivity ceiling, which the compared output does not show",
	"external-dependency-of-an-override-dropped":        "the case is about external_depends_on, which the compared output does not show",
	"governing-manifest-not-carried":                    "the case is about a warning, which the compared output does not show",
	"included-file-without-project-refused":             "the included file is no manifest, which is not an ordinary input",
	"included-file-without-units-refused":               "the included file is no manifest, which is not an ordinary input",
	"integrity-failed-include-kept-as-pointer":          "the case sets an option of dkcp",
	"integrity-failed-include-not-kept-without-prefix":  "the case sets an option of dkcp",
	"integrity-one-pin-fails":                           "the case has an include with contradicting pins, which is not an ordinary input",
	"integrity-unreadable-pin-fails":                    "the case has a malformed pin, which is not an ordinary input",
	"override-gives-a-scope-and-steps":                  "the case is about a warning, which the compared output does not show",
	"override-removes-a-successor":                      "the case is about a warning, which the compared output does not show",
	"override-removes-a-withdrawal":                     "the case is about a warning, which the compared output does not show",
	"override-replaces-an-unreadable-exclusion":         "the case has a value of the wrong type, which is not an ordinary input",
	"override-visibility-lowers-the-ceiling":            "the case is about a sensitivity ceiling, which the compared output does not show",
	"override-with-an-unreadable-description-ignored":   "the case has a value of the wrong type, which is not an ordinary input",
	"override-with-an-unreadable-limit-refused":         "the case has a value of the wrong type, which is not an ordinary input",
	"path-with-a-colon-stays-a-file":                    "the path has a colon, which is not an ordinary input",
	"remote-source-not-fetched":                         "the source is a URL, and the harness makes no network connection",
	"root-statements-of-a-manifest-in-the-middle":       "the case is about a warning, which the compared output does not show",
	"source-leaves-the-root":                            "the source is outside the directory of the case",
	"unit-that-is-no-mapping-refused":                   "the case has a value of the wrong type, which is not an ordinary input",
}

// CompositionCases lists the proposed composition cases, less those of NotAskedCompositions. The upstream suite
// has no composition fixture (finding K1).
func CompositionCases(root string) ([]CompositionCase, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(compositionDir)))
	if err != nil {
		return nil, err
	}
	var cases []CompositionCase
	left := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, skip := NotAskedCompositions[e.Name()]; skip {
			left[e.Name()] = true
			continue
		}
		dir := path.Join(compositionDir, e.Name())
		data, err := readBounded(filepath.Join(root, filepath.FromSlash(dir), "expected.json"), maxInputFile)
		if err != nil {
			return nil, err
		}
		var exp struct {
			Entry string `json:"entry"`
		}
		if err := json.Unmarshal(data, &exp); err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if exp.Entry == "" {
			exp.Entry = "knowledge.yaml"
		}
		cases = append(cases, CompositionCase{
			Name: e.Name(), Input: path.Join(dir, exp.Entry),
			Dir: filepath.Join(root, filepath.FromSlash(dir)), Entry: exp.Entry,
		})
	}
	for name := range NotAskedCompositions {
		if !left[name] {
			return nil, fmt.Errorf("%s: no case %s, which NotAskedCompositions names", compositionDir, name)
		}
	}
	return cases, nil
}
