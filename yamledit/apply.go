package yamledit

import (
	"bytes"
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
// Whatever Apply returns, [Parse] accepts. A result over [MaxBytes], or one
// nested deeper than Parse reads, is refused with [CodeTooLarge] or
// [CodeTooDeep] when the edits are planned, before it is built.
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

// Check plans the edits, each by itself, and returns the refusal of the
// first that cannot be made: the errors Apply gives for the file, the path,
// the node and the value of one edit. It writes nothing and does not read
// the whole file, so a caller with many edits can find the ones to leave out
// before it applies the rest.
//
// Edits that pass can still be refused together: whether they touch the same
// bytes, and the size and the structure of the result, only Apply can say.
func (f *File) Check(edits ...Edit) error {
	for _, e := range edits {
		if _, err := e.plan(f); err != nil {
			return err
		}
	}
	return nil
}

func (f *File) apply(edits []Edit) ([]byte, *Error) {
	plans := make([]*plan, 0, len(edits))
	size := len(f.src)
	for _, e := range edits {
		p, err := e.plan(f)
		if err != nil {
			return nil, err
		}
		// The size is followed plan by plan, so that the text of many
		// edits is never held when the result could not be returned.
		if size += p.growth(); size > MaxBytes {
			return nil, tooLarge().at(e.path.String())
		}
		plans = append(plans, p)
	}
	return f.run(plans)
}

// growth returns how many bytes the plan adds to the file. It may be
// negative. A shared splice is left out: it is applied once however many
// plans carry it, and it is a byte or two. The exact size is checked again
// when the splices are put together.
func (p *plan) growth() int {
	n := 0
	for _, s := range p.splices {
		if !s.shared {
			n += len(s.text) - (s.end - s.start)
		}
	}
	return n
}

func tooLarge() *Error {
	return refuse(CodeTooLarge, "the result would be larger than 8 MiB")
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
	shared := map[splice]bool{}
	for _, p := range plans {
		for _, s := range p.splices {
			if s.shared {
				if shared[s] {
					continue
				}
				shared[s] = true
			}
			s.seq = len(splices)
			splices = append(splices, s)
		}
	}
	splices, err := f.joinDeletes(splices)
	if err != nil {
		return nil, nil, err
	}
	sort.SliceStable(splices, func(i, j int) bool {
		a, b := splices[i], splices[j]
		if a.start != b.start {
			return a.start < b.start
		}
		// At one offset, the value of a key that had none comes first: it
		// ends the line of the key. Then insertions come before a
		// replacement, and the insertion into the deeper container first.
		if a.fills != b.fills {
			return a.fills
		}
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
	// Parse refuses more than MaxBytes, and what Apply returns must parse.
	// The size is known from the splices, before a byte is written.
	size := len(f.src)
	for _, s := range splices {
		size += len(s.text) - (s.end - s.start)
	}
	if size > MaxBytes {
		return nil, nil, tooLarge()
	}
	out := make([]byte, 0, size)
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
	root, err := accepts(out)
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
