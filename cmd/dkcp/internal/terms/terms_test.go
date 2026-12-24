package terms

import (
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/query"
)

func TestOf(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, tt := range []struct {
		name     string
		question *string
		explicit []string
		words    []string
		scorer   string
		code     string
	}{
		{"a question", text("deploy database"), nil, []string{"deploy", "database"}, query.ScorerGuarded, ""},
		{"explicit terms", nil, []string{"Deploy it"}, []string{"Deploy it"}, query.ScorerBaseline, ""},
		{"an empty term is left out", nil, []string{"", "deploy"}, []string{"deploy"}, query.ScorerBaseline, ""},
		{"explicit terms before the question", text("database"), []string{"deploy"}, []string{"deploy"}, query.ScorerBaseline, ""},
		{"neither", nil, nil, nil, query.ScorerBaseline, ""},
		{"an empty question", text(""), nil, nil, "", CodeNoSearchTerm},
		{"a question of punctuation", text(" ?! "), nil, nil, "", CodeNoSearchTerm},
		{"empty terms only", nil, []string{"", ""}, nil, "", CodeNoSearchTerm},
		{"a question over the limit", text(strings.Repeat("a", query.MaxQuestionBytes+1)), nil, nil, "", query.CodeQuestionTooLong},
	} {
		t.Run(tt.name, func(t *testing.T) {
			words, scorer, refused := Of(tt.question, tt.explicit)
			code := ""
			if refused != nil {
				code = refused.Code
			}
			if !slices.Equal(words, tt.words) || scorer != tt.scorer || code != tt.code {
				t.Errorf("Of = %q, %q, %q; want %q, %q, %q", words, scorer, code, tt.words, tt.scorer, tt.code)
			}
		})
	}
}
