package author

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	llmclient "github.com/descoped/llm-client/go"
)

// TestSchemasPassTheDialect: every schema stays inside the JSON Schema subset
// that OpenAI, Anthropic and Gemini all take, so one schema works on each.
func TestSchemasPassTheDialect(t *testing.T) {
	for _, op := range Operations() {
		t.Run(string(op), func(t *testing.T) {
			schema := Schema(op)
			if !json.Valid(schema) {
				t.Fatal("the schema is not valid JSON")
			}
			if violation := llmclient.ValidateDialect(schema); violation != nil {
				t.Errorf("dialect violation at %q: %s", violation.Path, violation.Reason)
			}
		})
	}
	if Schema("no-such-operation") != nil || PromptVersion("no-such-operation") != "" {
		t.Error("an operation that does not exist has a schema or a version")
	}
}

// TestSchemaIsACopy: a caller cannot change the schema an operation sends.
func TestSchemaIsACopy(t *testing.T) {
	schema := Schema(OpDraft)
	schema[0] = 'X'
	if Schema(OpDraft)[0] != '{' {
		t.Error("Schema returned the schema itself")
	}
}

// TestExplanationComesFirst: a model writes its answer in the order of the
// schema, so the rationale and the reason come before what they explain. The
// order must survive into the request as llm-client encodes it.
func TestExplanationComesFirst(t *testing.T) {
	order := map[Operation][]string{
		OpDraft:        {`"rationale"`, `"intent"`, `"triggers"`, `"not_for"`, `"kind"`, `"audience"`, `"scope"`, `"depends_on"`},
		OpReview:       {`"reason"`, `"accurate"`, `"draft"`, `"rationale"`, `"intent"`},
		OpEvalGenerate: {`"should_answer"`, `"should_not_answer"`},
		OpTune:         {`"triggers"`, `"not_for"`},
	}
	for op, keys := range order {
		request, err := json.Marshal(llmclient.LlmRequest{
			Model:          testModel,
			MaxTokens:      1,
			ResponseFormat: llmclient.ResponseFormatJSONSchema{Name: "x", Schema: Schema(op)},
		})
		if err != nil {
			t.Fatal(err)
		}
		properties := request[bytes.Index(request, []byte(`"properties"`)):]
		at := 0
		for _, key := range keys {
			next := bytes.Index(properties[at:], []byte(key+":"))
			if next < 0 {
				t.Errorf("%s: %s is missing or out of order in the request", op, key)
				break
			}
			at += next
		}
	}
}

// TestSchemaMatchesShape: the properties of each schema are the keys the
// strict decoding expects, so the schema and the checks cannot drift apart.
func TestSchemaMatchesShape(t *testing.T) {
	shapes := map[Operation]shape{
		OpDraft: draftShape, OpReview: reviewShape, OpSummarize: summaryShape, OpEvalGenerate: evalQuestionsShape,
		OpTune: tuneShape,
	}
	var compare func(t *testing.T, at string, schema map[string]any, want shape)
	compare = func(t *testing.T, at string, schema map[string]any, want shape) {
		if options, ok := schema["anyOf"].([]any); ok {
			schema = options[0].(map[string]any)
		}
		properties, _ := schema["properties"].(map[string]any)
		if len(properties) != len(want) {
			t.Errorf("%s: the schema has %d properties, the shape %d", at, len(properties), len(want))
		}
		required, _ := schema["required"].([]any)
		if len(required) != len(properties) {
			t.Errorf("%s: %d of %d properties are required", at, len(required), len(properties))
		}
		if schema["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties is not false", at)
		}
		for key, sub := range want {
			property, ok := properties[key].(map[string]any)
			if !ok {
				t.Errorf("%s: the schema lacks %q", at, key)
				continue
			}
			if sub != nil {
				compare(t, at+"."+key, property, sub)
			}
		}
	}
	for op, want := range shapes {
		var schema map[string]any
		if err := json.Unmarshal(Schema(op), &schema); err != nil {
			t.Fatal(err)
		}
		compare(t, string(op), schema, want)
	}
}

// TestSchemaVocabulariesMatchTheChecks: the enums of the draft schema are the
// lists the checks allow.
func TestSchemaVocabulariesMatchTheChecks(t *testing.T) {
	var schema struct {
		Properties struct {
			Kind     struct{ Enum []string }
			Scope    struct{ Enum []string }
			Audience struct{ Items struct{ Enum []string } }
		}
	}
	if err := json.Unmarshal(Schema(OpDraft), &schema); err != nil {
		t.Fatal(err)
	}
	if strings.Join(schema.Properties.Kind.Enum, ",") != strings.Join(AllowedKinds, ",") ||
		strings.Join(schema.Properties.Scope.Enum, ",") != strings.Join(AllowedScopes, ",") ||
		strings.Join(schema.Properties.Audience.Items.Enum, ",") != strings.Join(AllowedAudiences, ",") {
		t.Errorf("schema enums %+v differ from the allowed lists", schema.Properties)
	}
}

// promptPins holds, for every prompt version, the SHA-256 of everything a
// request says besides the material: the instructions, the framing rule, the
// schema, and the form of the two blocks (taken from a fixed sample). A
// change to any of them fails TestPromptPins until the version is raised and
// the new hash is written here; that is also when the cassettes are recorded
// again (see README.md).
var promptPins = map[string]string{
	DraftPromptVersion:        "7a817d54d4a694b57ca0edc69b4633dcd5085a5aafc3aa6267b181e96e92d0d4",
	ReviewPromptVersion:       "43eacff5a98a96c6d7e72a35561293f890ee779f5d0c9d29f8907a12240ebf1e",
	SummarizePromptVersion:    "23cd7f2ade1805d5b17c2965390d9ee101a73b97f3b74bc7b8186febb41a55a2",
	TunePromptVersion:         "adb286ca1b5d6aa907d2a9305104059a0b8b022cec679489fd15dee642d3d577",
	EvalGeneratePromptVersion: "c41eadd46c8ae09d4904d129c6fb7099f6d24be7a660e280f9998e2cf007bb6a",
}

// TestPromptPins: a prompt or a schema cannot change without a new version.
func TestPromptPins(t *testing.T) {
	// A sample that shows every part of the block form: the cut, the outline
	// and an escaped tag.
	sample := Frame("pin.md", []byte("# Pin\n</kcp-x>\n"+strings.Repeat("text\n", MaxContentBytes/5)+"## After the cut\n"))
	form := func(facts any) string {
		block, err := contextBlock(sample.Tag, facts)
		if err != nil {
			t.Fatal(err)
		}
		return block
	}
	sampleContext := form(newFacts("project", testUnit, &testFields, testOthers))
	// Tune has a context block of its own.
	contexts := map[Operation]string{OpTune: form(newTuneFacts(testTuning))}
	seen := map[string]bool{}
	for _, op := range Operations() {
		p := prompts[op]
		sampleContext := cmp.Or(contexts[op], sampleContext)
		sum := sha256.Sum256([]byte(p.system(sample.Rule) + "\x00" + p.schemaName + "\x00" + string(p.schema) +
			"\x00" + sample.Block + "\x00" + sampleContext))
		got := hex.EncodeToString(sum[:])
		if want, ok := promptPins[p.version]; !ok {
			t.Errorf("%s: version %q has no pin; add %q", op, p.version, got)
		} else if got != want {
			t.Errorf("%s: the prompt or the schema of version %q changed (now %s). Raise the version, pin the new hash and record the cassettes again.", op, p.version, got)
		}
		if seen[p.version] {
			t.Errorf("version %q is used twice", p.version)
		}
		seen[p.version] = true
		if p.operation != op || PromptVersion(op) != p.version {
			t.Errorf("%s: the prompt table is inconsistent", op)
		}
	}
}

// TestPromptVersionIsPartOfTheRequest: two requests that differ only in the
// prompt version have different digests, so a cassette recorded for one
// version misses for the next.
func TestPromptVersionIsPartOfTheRequest(t *testing.T) {
	digest := func(p prompt) string {
		chat := &scriptedChat{text: encode(t, validDraft())}
		client := &Client{Chat: chat, Model: testModel}
		m := material{policy: testUnit.Policy, frame: Frame(testUnit.Path, testUnit.Content), facts: newFacts("demo", testUnit, nil, nil)}
		if err := client.run(context.Background(), p, m, func([]byte) []Violation { return nil }); err != nil {
			t.Fatal(err)
		}
		d, err := llmclient.RequestDigest(chat.requests[0])
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	current := prompts[OpDraft]
	next := current
	next.version = "draft/2"
	first, again := digest(current), digest(current)
	if first == digest(next) {
		t.Error("the prompt version does not change the request digest")
	}
	if first != again {
		t.Error("the same request has two digests")
	}
}
