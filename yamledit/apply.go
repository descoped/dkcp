package yamledit

import (
	"bytes"
	"slices"
	"sort"

	yaml "go.yaml.in/yaml/v4"
)

// Apply makes the edits and returns the new bytes. The File itself does not
// change.
//
// Every edit is planned against the original positions and the splices are
// applied back to front, so they do not disturb each other. Two edits that
// touch the same bytes are refused with [CodeOverlap].
//
// The result is then checked: it is parsed again and must have the original
// structure with the intended changes and nothing else; it must end with a
// line break exactly when the original did; and it may not have more lines
// with trailing white space or a line ending the original does not use. If
// any check fails, Apply returns an error with [CodeVerificationFailed] and
// no bytes. Every error is an [*Error] with a stable code.
func (f *File) Apply(edits ...Edit) ([]byte, error) {
	out, err := f.apply(edits)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (f *File) apply(edits []Edit) ([]byte, *Error) {
	plans := make([]*plan, 0, len(edits))
	for _, e := range edits {
		p, err := e.plan(f)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return f.run(plans)
}

// run splices the planned edits into the original bytes and verifies the result.
func (f *File) run(plans []*plan) ([]byte, *Error) {
	out, _, err := f.runParsed(plans)
	return out, err
}

// runParsed is run that also returns the root of the result as the re-parse
// check decoded it, or nil when no byte changed.
func (f *File) runParsed(plans []*plan) ([]byte, *yaml.Node, *Error) {
	md := &model{of: map[*yaml.Node]*mnode{}}
	md.root = buildModel(f.root, md.of)
	var splices []splice
	for _, p := range plans {
		for _, s := range p.splices {
			if s.shared && slices.ContainsFunc(splices, func(o splice) bool {
				return o.shared && o.start == s.start && o.end == s.end && o.text == s.text
			}) {
				continue
			}
			s.seq = len(splices)
			splices = append(splices, s)
		}
	}
	sort.SliceStable(splices, func(i, j int) bool {
		a, b := splices[i], splices[j]
		if a.start != b.start {
			return a.start < b.start
		}
		// At one offset, insertions come before a replacement, and the
		// insertion into the deeper container comes first.
		if ai, bi := a.end == a.start, b.end == b.start; ai != bi {
			return ai
		}
		if a.depth != b.depth {
			return a.depth > b.depth
		}
		return a.seq < b.seq
	})
	for i := 1; i < len(splices); i++ {
		if splices[i-1].end > splices[i].start {
			return nil, nil, refuse(CodeOverlap, "two edits change the same bytes")
		}
	}
	// The mutations run only after the overlap check: an edit inside a node
	// that another edit replaces has been refused by then.
	for _, p := range plans {
		if err := p.mutate(md); err != nil {
			return nil, nil, err
		}
	}
	if err := md.settle(); err != nil {
		return nil, nil, err
	}
	if len(splices) == 0 {
		return bytes.Clone(f.src), nil, nil // nothing to write: the original stands
	}
	var out []byte
	prev := 0
	for _, s := range splices {
		out = append(out, f.src[prev:s.start]...)
		out = append(out, s.text...)
		prev = s.end
	}
	out = append(out, f.src[prev:]...)
	root, err := f.verify(out, md.root)
	if err != nil {
		return nil, nil, err
	}
	return out, root, nil
}

// verify is the re-parse check. It is the last word on every edit: whatever
// the planner got wrong shows up here as a refusal, not as written bytes.
func (f *File) verify(out []byte, want *mnode) (*yaml.Node, *Error) {
	failed := func(detail string) (*yaml.Node, *Error) { return nil, refuse(CodeVerificationFailed, detail) }
	root, err := load(out)
	if err != nil {
		return failed("the result does not parse: " + err.Error())
	}
	if d := diff(want, buildModel(root, nil), ""); d != "" {
		return failed("the result differs from the intended structure at " + d)
	}
	if len(f.src) > 0 && endsWithBreak(f.src) != endsWithBreak(out) {
		return failed("the final line break changed")
	}
	if trailingSpaceLines(out) > trailingSpaceLines(f.src) {
		return failed("the edit would introduce trailing white space")
	}
	lf, crlf := countBreaks(f.src)
	outLF, outCRLF := countBreaks(out)
	if (crlf > 0 && lf == 0 && outLF > 0) || (lf > 0 && crlf == 0 && outCRLF > 0) {
		return failed("the edit would introduce another line ending")
	}
	return root, nil
}

func endsWithBreak(b []byte) bool { return len(b) > 0 && b[len(b)-1] == '\n' }

// trailingSpaceLines counts the lines that end in a space or a tab.
func trailingSpaceLines(b []byte) int {
	n := 0
	for i, c := range b {
		if c != '\n' && i != len(b)-1 {
			continue
		}
		j := i
		if c == '\n' {
			j--
			if j >= 0 && b[j] == '\r' {
				j--
			}
		}
		if j >= 0 && isBlank(b[j]) {
			n++
		}
	}
	return n
}

// countBreaks counts the LF and the CRLF line endings.
func countBreaks(b []byte) (lf, crlf int) {
	crlf = bytes.Count(b, []byte("\r\n"))
	return bytes.Count(b, []byte("\n")) - crlf, crlf
}
