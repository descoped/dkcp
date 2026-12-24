package eval

import (
	"fmt"
	"reflect"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/yamledit"
)

// emptyFile is a file without a case, which [Append] starts from when there is
// no file yet.
const emptyFile = `# The questions that "dkcp eval" asks of the manifest, and the units that should answer them.
# x-dkcp-review marks a case that a model wrote and no person has confirmed. To confirm a case, delete that line.
cases: []
`

// Append adds cases at the end of a file of cases and returns the new content
// of the file and what it reads as. Every other byte stays as it is, comments
// included. An empty data is a file that does not exist yet.
//
// The result is read again by [Parse] and must be the cases there were and the
// new ones, so whatever Append returns, "dkcp eval" reads. That refuses a new
// case with an id that is taken, too. Whether the units exist is not known
// here: [Run] checks it.
//
// The error is an *InvalidError: with the diagnostics of Parse, or with
// diag.EvalNotEditable when the file is right and cannot be edited exactly.
func Append(data []byte, cases []Case) ([]byte, *Suite, error) {
	want := &Suite{}
	if len(data) == 0 {
		data = []byte(emptyFile)
		if len(cases) == 0 {
			// A file without a case is one that Parse refuses.
			_, ds := Parse(data)
			return nil, nil, &InvalidError{Diagnostics: ds}
		}
	} else {
		read, ds := Parse(data)
		if read == nil {
			return nil, nil, &InvalidError{Diagnostics: ds}
		}
		want = read
		if len(cases) == 0 {
			return data, read, nil
		}
	}
	notEditable := func(format string, args ...any) error {
		return &InvalidError{Diagnostics: []diag.Diagnostic{{Code: diag.EvalNotEditable, Severity: diag.SeverityError, Path: "cases",
			Message: diag.Clip(fmt.Sprintf(format, args...), 2*diag.MaxValueLength)}}}
	}
	file, err := yamledit.Parse(data)
	if err != nil {
		return nil, nil, notEditable("the file cannot be edited exactly: %v", err)
	}
	edits := make([]yamledit.Edit, len(cases))
	for i := range cases {
		c := &cases[i]
		fields := []yamledit.Field{yamledit.F("id", yamledit.String(c.ID)), yamledit.F("question", yamledit.String(c.Question))}
		for _, list := range []struct {
			name string
			refs []UnitRef
		}{{"expect", c.Expect}, {"not_expect", c.NotExpect}} {
			if len(list.refs) > 0 {
				fields = append(fields, yamledit.F(list.name, yamledit.Strings(ids(list.refs)...)))
			}
		}
		if c.Draft {
			fields = append(fields, yamledit.F(ReviewField, yamledit.String(ReviewDraft)))
		}
		edits[i] = yamledit.Append(yamledit.Path{yamledit.Key("cases")}, yamledit.Map(fields...))
	}
	// The first case is added alone: in an empty list every case would replace
	// the same bytes.
	out, err := file.Apply(edits[0])
	if err == nil && len(edits) > 1 {
		if file, err = yamledit.Parse(out); err == nil {
			out, err = file.Apply(edits[1:]...)
		}
	}
	if err != nil {
		return nil, nil, notEditable("the cases cannot be added to the file: %v", err)
	}
	got, ds := Parse(out)
	if got == nil {
		return nil, nil, &InvalidError{Diagnostics: ds}
	}
	want = &Suite{Cases: append(want.Cases[:len(want.Cases):len(want.Cases)], cases...)}
	if !reflect.DeepEqual(plain(got), plain(want)) {
		return nil, nil, notEditable("the file with the new cases does not read as the cases it should have")
	}
	return out, got, nil
}

func ids(refs []UnitRef) []string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref.ID
	}
	return out
}

// plainCase is a case without its positions, which move when a case is added.
type plainCase struct {
	id, question      string
	expect, notExpect []string
	draft             bool
}

func plain(s *Suite) []plainCase {
	out := make([]plainCase, len(s.Cases))
	for i := range s.Cases {
		c := &s.Cases[i]
		out[i] = plainCase{c.ID, c.Question, ids(c.Expect), ids(c.NotExpect), c.Draft}
	}
	return out
}
