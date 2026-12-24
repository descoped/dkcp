package author

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// IndexDir is the directory of the index files, relative to the manifest.
const IndexDir = ".kcp/index"

// The limits of an index file. A file over one of them is refused.
const (
	// MaxIndexBytes is the largest index file.
	MaxIndexBytes = 64 << 20
	// MaxIndexUnits is the most vectors in an index.
	MaxIndexUnits = 20_000
	// MaxDimensions is the longest vector.
	MaxDimensions = 8192
	// MaxIndexTextChars is how much of the text of a unit is embedded, in
	// Unicode code points. It keeps a text with a long summary inside the input
	// limit of the usual embedding models (8,192 tokens).
	MaxIndexTextChars = 8000
)

// indexFormat is the first member of an index file. It tells a file of this
// package from any other JSON file.
const indexFormat = "dkcp-index/1"

// The codes of an index file.
const (
	// CodeIndexInvalid: the file is not an index written by "dkcp index", or
	// contains an invalid value: an unknown field, two embeddings for one unit,
	// embeddings of different lengths, a non-finite number, or an embedding of
	// zeros. No embedding of the file is used.
	CodeIndexInvalid Code = "index_invalid"
	// CodeIndexTooLarge: the index exceeds 64 MiB (MaxIndexBytes) or 20,000
	// embeddings (MaxIndexUnits).
	CodeIndexTooLarge Code = "index_too_large"
	// CodeIndexModelDiffers: the index was created with another provider or
	// model than the configured one, or the model now returns embeddings of
	// another length. Embeddings of two models are not comparable.
	CodeIndexModelDiffers Code = "index_model_differs"
)

// IndexError says why an index cannot be used.
type IndexError struct {
	// Code is CodeIndexInvalid, CodeIndexTooLarge or CodeIndexModelDiffers.
	Code Code
	// Message explains the reason for people.
	Message string
}

func (e *IndexError) Error() string { return fmt.Sprintf("author: index (%s): %s", e.Code, e.Message) }

func indexError(code Code, format string, args ...any) error {
	return &IndexError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Index holds the vector of each unit of a manifest for one embedding model.
// As a file it is untrusted input: ParseIndex checks all of it, and a caller
// uses a vector only while the digest of the unit's text is still the same.
type Index struct {
	// Provider and Model are what made the vectors. They are compared with the
	// configuration and never replace it: a file must not decide where a
	// question is sent.
	Provider, Model string
	// Dimensions is the length of every vector.
	Dimensions int
	// Entries are the vectors, one for a unit.
	Entries []IndexEntry
}

// IndexEntry is the vector of one unit.
type IndexEntry struct {
	// ID is the id of the unit.
	ID string `json:"id"`
	// TextSHA256 is the digest of the text that was embedded (TextDigest).
	TextSHA256 string `json:"text_sha256"`
	// Vector is what the model gave for the text.
	Vector Vector `json:"vector"`
}

// Vector is an embedding. In JSON it is a list of numbers, and nothing else is
// read as one.
type Vector []float32

// UnmarshalJSONFrom implements json.UnmarshalerFrom. A plain slice would take
// null as 0.
func (v *Vector) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if token.Kind() != jsontext.KindBeginArray {
		return errors.New("an embedding is not a list")
	}
	*v = nil
	for {
		token, err := dec.ReadToken()
		switch {
		case err != nil:
			return err
		case token.Kind() == jsontext.KindEndArray:
			return nil
		case token.Kind() != jsontext.KindNumber:
			return errors.New("an embedding contains a value that is not a number")
		case len(*v) == MaxDimensions:
			return fmt.Errorf("an embedding has more than %d dimensions", MaxDimensions)
		}
		number, err := token.Float32()
		if err != nil {
			return errors.New("an embedding contains a number that is not finite")
		}
		*v = append(*v, number)
	}
}

// problem says what is wrong with a vector, or "".
func (v Vector) problem() string {
	switch {
	case len(v) == 0:
		return "is empty"
	case len(v) > MaxDimensions:
		return fmt.Sprintf("has more than %d dimensions", MaxDimensions)
	}
	zero := true
	for _, number := range v {
		if math.IsNaN(float64(number)) || math.IsInf(float64(number), 0) {
			return "contains a number that is not finite"
		}
		zero = zero && number == 0
	}
	if zero {
		return "contains only zeros"
	}
	return ""
}

// dot is the inner product in float64. The conversion of each product keeps a
// compiler from fusing it with the addition, which would round differently on
// some processors.
func (v Vector) dot(w Vector) float64 {
	sum := 0.0
	for i := range v {
		sum += float64(float64(v[i]) * float64(w[i]))
	}
	return sum
}

func (v Vector) norm() float64 { return math.Sqrt(v.dot(v)) }

// indexFile is the JSON of an index.
type indexFile struct {
	Format     string       `json:"format"`
	Provider   string       `json:"provider"`
	Model      string       `json:"model"`
	Dimensions int          `json:"dimensions"`
	Units      []IndexEntry `json:"units"`
}

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ParseIndex reads an index file. The error is an *IndexError. The message
// repeats no more of the file than the place of what is wrong.
func ParseIndex(data []byte) (*Index, error) {
	if len(data) > MaxIndexBytes {
		return nil, indexError(CodeIndexTooLarge, "the file exceeds %d bytes", MaxIndexBytes)
	}
	var file indexFile
	if err := json.Unmarshal(data, &file, json.RejectUnknownMembers(true)); err != nil {
		var syntax *jsontext.SyntacticError
		var semantic *json.SemanticError
		at := int64(0)
		if errors.As(err, &syntax) {
			at = syntax.ByteOffset
		} else if errors.As(err, &semantic) {
			at = semantic.ByteOffset
		}
		return nil, indexError(CodeIndexInvalid, "the file is not a valid index (error at byte %d)", at)
	}
	switch {
	case file.Format != indexFormat:
		return nil, indexError(CodeIndexInvalid, "the format of the file is not %s", indexFormat)
	case file.Provider == "" || file.Model == "":
		return nil, indexError(CodeIndexInvalid, "the file does not specify its provider and model")
	case file.Units == nil:
		return nil, indexError(CodeIndexInvalid, "the file has no list of units")
	}
	x := &Index{Provider: file.Provider, Model: file.Model, Dimensions: file.Dimensions, Entries: file.Units}
	if err := x.check(); err != nil {
		return nil, err
	}
	return x, nil
}

// check holds for an index that is read and for one that is written.
func (x *Index) check() error {
	if len(x.Entries) > MaxIndexUnits {
		return indexError(CodeIndexTooLarge, "the index has more than %d embeddings", MaxIndexUnits)
	}
	if x.Dimensions < 1 || x.Dimensions > MaxDimensions {
		return indexError(CodeIndexInvalid, "dimensions must be between 1 and %d", MaxDimensions)
	}
	seen := make(map[string]bool, len(x.Entries))
	for i := range x.Entries {
		e := &x.Entries[i]
		problem := e.Vector.problem()
		switch {
		case e.ID == "":
			problem = "has no id"
		case seen[e.ID]:
			problem = "has a duplicate id"
		case !hexDigest.MatchString(e.TextSHA256):
			problem = "has no valid SHA-256 digest of its text"
		case problem != "":
			problem = "has an embedding that " + problem
		case len(e.Vector) != x.Dimensions:
			problem = fmt.Sprintf("has an embedding with %d dimensions; expected %d", len(e.Vector), x.Dimensions)
		}
		if problem != "" {
			return indexError(CodeIndexInvalid, "units[%d] %s", i, problem)
		}
		seen[e.ID] = true
	}
	return nil
}

// Encode returns the file, with one line for each unit. The same index always
// gives the same bytes.
func (x *Index) Encode() ([]byte, error) {
	if err := x.check(); err != nil {
		return nil, err
	}
	head, err := json.Marshal(indexFile{Format: indexFormat, Provider: x.Provider, Model: x.Model, Dimensions: x.Dimensions, Units: []IndexEntry{}})
	if err != nil {
		return nil, fmt.Errorf("author: encode the index: %w", err)
	}
	var out bytes.Buffer
	out.Write(bytes.TrimSuffix(head, []byte("]}")))
	for i := range x.Entries {
		line, err := json.Marshal(x.Entries[i])
		if err != nil {
			return nil, fmt.Errorf("author: encode the index: %w", err)
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteByte('\n')
		out.Write(line)
	}
	out.WriteString("\n]}\n")
	if out.Len() > MaxIndexBytes {
		return nil, indexError(CodeIndexTooLarge, "the file would exceed %d bytes", MaxIndexBytes)
	}
	return out.Bytes(), nil
}

// MadeWith refuses an index of another provider or model.
func (x *Index) MadeWith(provider, model string) error {
	if x.Provider != provider || x.Model != model {
		return indexError(CodeIndexModelDiffers, "the index is not from the provider %s and the model %s", provider, model)
	}
	return nil
}

// Baseline is the mean cosine similarity of two different units of the index,
// and the cut-off for a question: a unit is similar to a question when it is no
// less so than two units of the manifest are to each other on average.
//
// A fixed number would not do. Vectors of a language model lie in a narrow
// cone, so two texts about nothing in common have a similarity well above 0, and
// how far depends on the model. The mean similarity of random pairs measures
// that (Ethayarajh, EMNLP 2019, who subtracts it), and the index has the pairs.
//
// ok is false with fewer than two units: there is no pair.
func (x *Index) Baseline() (mean float64, ok bool) {
	n := float64(len(x.Entries))
	if n < 2 {
		return 0, false
	}
	// For vectors of length 1 the square of their sum is n plus every pair
	// twice, which takes one pass in place of one for each pair.
	sum := make([]float64, x.Dimensions)
	for i := range x.Entries {
		v := x.Entries[i].Vector
		norm := v.norm()
		for d := range v {
			sum[d] += float64(v[d]) / norm
		}
	}
	square := 0.0
	for _, s := range sum {
		square += float64(s * s)
	}
	return clampCosine((square - n) / (n * (n - 1))), true
}

// Similarities returns the cosine similarity of a question to each unit.
func (x *Index) Similarities(question Vector) (map[string]float64, error) {
	if len(question) != x.Dimensions {
		return nil, indexError(CodeIndexModelDiffers, "the embedding of the query has %d dimensions; the index has %d", len(question), x.Dimensions)
	}
	if problem := question.problem(); problem != "" {
		return nil, indexError(CodeIndexInvalid, "the embedding of the query %s", problem)
	}
	norm := question.norm()
	out := make(map[string]float64, len(x.Entries))
	for i := range x.Entries {
		e := &x.Entries[i]
		out[e.ID] = clampCosine(question.dot(e.Vector) / float64(norm*e.Vector.norm()))
	}
	return out, nil
}

func clampCosine(v float64) float64 { return max(-1, min(1, v)) }

var plainModel = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

// IndexPath returns the path of the index file for a model, relative to the
// manifest. A model name is no file name: it can have a slash or a colon, and
// some file systems take two letter cases as one. Such a name gets a digest, so
// two models never share a file.
func IndexPath(provider, model string) string {
	name := provider + "-" + model
	if !plainModel.MatchString(name) {
		clean := strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
				return r
			case r >= 'A' && r <= 'Z':
				return r + 'a' - 'A'
			}
			return '_'
		}, name)
		sum := sha256.Sum256([]byte(provider + "\x00" + model))
		name = clean[:min(len(clean), 60)] + "-" + hex.EncodeToString(sum[:6])
	}
	return IndexDir + "/" + name + ".json"
}

// IndexText returns the text of a unit that is embedded: the intent, the
// triggers and, when there is one, the summary, cut at MaxIndexTextChars. It is
// "" for a unit that has none of them.
func IndexText(intent string, triggers []string, summary string) string {
	var parts []string
	for _, part := range []string{intent, strings.Join(triggers, ", "), summary} {
		if part = strings.TrimSpace(strings.ToValidUTF8(part, "\uFFFD")); part != "" {
			parts = append(parts, part)
		}
	}
	text := strings.Join(parts, "\n\n")
	if utf8.RuneCountInString(text) > MaxIndexTextChars {
		text = strings.TrimSpace(string([]rune(text)[:MaxIndexTextChars]))
	}
	return text
}

// TextDigest is the hex SHA-256 of a text, as an index has it.
func TextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
