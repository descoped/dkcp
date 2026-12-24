package conformance_test

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

const authoredVectors = "proposed/vectors/sync/authored.json"

// The number of vectors the file holds. A test that reads fewer has lost
// cases.
const wantAuthoredVectors = 10

// TestConformanceProposedAuthored runs the proposed vectors about what a tool
// declares when it adds a summary or changes the search terms of a unit
// (findings SY14 and SY15): the units after the change are the ones listed,
// with every field.
func TestConformanceProposedAuthored(t *testing.T) {
	data, err := os.ReadFile(authoredVectors)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Name     string    `json:"name"`
			Manifest string    `json:"manifest"`
			Now      time.Time `json:"now"`
			Summary  *struct {
				Unit    string `json:"unit"`
				Content string `json:"content"`
			} `json:"summary"`
			Tuning *struct {
				Unit     string   `json:"unit"`
				Triggers []string `json:"triggers"`
				NotFor   []string `json:"not_for"`
			} `json:"tuning"`
			Units       any `json:"units"`
			Diagnostics []struct {
				Code     string `json:"code"`
				Severity string `json:"severity"`
				Unit     string `json:"unit"`
			} `json:"diagnostics"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			m, _ := manifest.Parse([]byte(v.Manifest), document.Limits{})
			at := func(id string) int {
				i := slices.IndexFunc(m.Units.Value(), func(u manifest.Unit) bool { return u.ID.Value() == id })
				if i < 0 {
					t.Fatalf("no unit %q", id)
				}
				return i
			}
			var p *sync.Plan
			var err error
			switch {
			case v.Summary != nil && v.Tuning == nil:
				p, err = sync.NewSummaries([]byte(v.Manifest), v.Now, []sync.Summarized{{Unit: at(v.Summary.Unit), Content: []byte(v.Summary.Content)}})
			case v.Tuning != nil && v.Summary == nil:
				p, err = sync.NewTuning([]byte(v.Manifest), v.Now, []sync.Drafted{{Unit: at(v.Tuning.Unit),
					Fields: manifest.Unit{Triggers: manifest.Some(v.Tuning.Triggers), NotFor: manifest.Some(v.Tuning.NotFor)}}})
			default:
				t.Fatal("a vector has a summary or a tuning")
			}
			if err != nil {
				t.Fatal(err)
			}
			out, err := p.Apply()
			if err != nil {
				t.Fatal(err)
			}
			doc, _ := document.Parse(out, document.Limits{})
			if got, want := indented(t, doc.Root().Get("units").Value()), indented(t, v.Units); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
			var got, want []string
			for _, d := range p.Diagnostics() {
				got = append(got, fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit))
			}
			for _, d := range v.Diagnostics {
				want = append(want, fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit))
			}
			if !slices.Equal(got, want) {
				t.Errorf("diagnostics\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
			}
		})
	}
	if len(file.Vectors) != wantAuthoredVectors {
		t.Fatalf("ran %d vectors, want %d", len(file.Vectors), wantAuthoredVectors)
	}
}

// indented is a value as JSON, with the members of a mapping in one order.
func indented(t *testing.T, v any) string {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
