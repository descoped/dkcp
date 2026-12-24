package diag

import (
	"fmt"
	"math"
	"slices"
)

// MinLimit is the smallest limit a Collector accepts: one diagnostic and the
// notice that others were left out.
const MinLimit = 2

// Collector gathers the diagnostics of one stage and keeps their number
// bounded. A hostile manifest can provoke a diagnostic per node, so a stage
// without a bound would turn a small file into a large result.
//
// The limit is the largest number of diagnostics Diagnostics returns, the
// notice included. When more are added, the first limit-1 are kept, the rest
// are counted, and the last entry is a notice with the code
// diagnostics_truncated that says how many are not listed. If any added
// diagnostic is an error, an error is among those kept, so whether the
// manifest is valid never depends on the limit. Which diagnostics are kept
// depends only on the order they were added in.
type Collector struct {
	limit   int
	kept    []Diagnostic
	omitted int
	// firstError is the index in kept of the first error, or -1.
	firstError int
}

// NewCollector returns a Collector with the given limit. A limit below
// MinLimit is raised to it.
func NewCollector(limit int) *Collector {
	if limit < MinLimit {
		limit = MinLimit
	}
	return &Collector{limit: limit, firstError: -1}
}

// Full reports whether a diagnostic added now would not be listed, unless it
// is the first error. A rule checks it before it does work whose only result
// is a diagnostic, such as building a message or a path.
func (c *Collector) Full() bool { return c.omitted > 0 || len(c.kept) >= c.limit }

// Accepts reports whether a diagnostic of the given severity added now would
// be listed: there is room, or it is the first error.
func (c *Collector) Accepts(s Severity) bool {
	return !c.Full() || (s == SeverityError && c.firstError < 0)
}

// Add adds one diagnostic.
func (c *Collector) Add(d Diagnostic) {
	isError := d.Severity == SeverityError
	if !c.Full() {
		if isError && c.firstError < 0 {
			c.firstError = len(c.kept)
		}
		c.kept = append(c.kept, d)
		return
	}
	c.reserveNotice()
	if isError && c.firstError < 0 {
		// The first error takes the place of the last diagnostic kept.
		c.kept[len(c.kept)-1] = d
		c.firstError = len(c.kept) - 1
	}
	c.omit(1)
}

// AddNotice adds a diagnostic about the run as a whole, such as "not every
// file was checked", which a reader must see to read the rest of the list
// right. When the list is full it takes the place of the last diagnostic
// kept that is not the first error. So it is listed whenever the limit is 3
// or more; with a limit of 2 the first error comes before it. A rule adds
// its notice after everything else: a later notice, or a first error that
// comes after it, can take its place.
func (c *Collector) AddNotice(d Diagnostic) {
	if !c.Full() {
		c.Add(d)
		return
	}
	c.reserveNotice()
	victim := len(c.kept) - 1
	if victim == c.firstError {
		victim--
	}
	if victim >= 0 {
		c.kept[victim] = d
		if d.Severity == SeverityError && (c.firstError < 0 || victim < c.firstError) {
			c.firstError = victim
		}
	}
	c.omit(1) // the diagnostic replaced, or d itself when there was no place
}

// Omit counts n diagnostics as not listed without building them. It is for a
// rule that knows how many more it would report once the Collector is full.
// The caller must add an error itself when Accepts(SeverityError) is true.
func (c *Collector) Omit(n int) {
	if n <= 0 {
		return
	}
	c.reserveNotice()
	c.omit(n)
}

// omit adds n, which is positive, to the count of diagnostics not listed.
// The count stops at the largest int: a rule may omit the product of two
// counts at a time, and a count that wrapped to a negative number would
// make the Collector read as not full.
func (c *Collector) omit(n int) {
	if n > math.MaxInt-c.omitted {
		c.omitted = math.MaxInt
		return
	}
	c.omitted += n
}

// reserveNotice makes room for the notice the first time something is left
// out: when the list is filled to the limit, its last entry that is not the
// first error is dropped and counted.
func (c *Collector) reserveNotice() {
	if c.omitted > 0 || len(c.kept) < c.limit {
		return
	}
	victim := len(c.kept) - 1
	if victim == c.firstError {
		victim--
	}
	c.kept = append(c.kept[:victim], c.kept[victim+1:]...)
	if c.firstError > victim {
		c.firstError--
	}
	c.omit(1)
}

// Sort orders the kept diagnostics by source position, as Sort does.
func (c *Collector) Sort() {
	Sort(c.kept)
	c.firstError = -1
	for i, d := range c.kept {
		if d.Severity == SeverityError {
			c.firstError = i
			break
		}
	}
}

// Diagnostics returns the kept diagnostics in their current order, followed
// by the notice when any were left out. It returns nil when there are none.
func (c *Collector) Diagnostics() []Diagnostic {
	if c.omitted == 0 {
		return c.kept
	}
	out := make([]Diagnostic, 0, len(c.kept)+1)
	out = append(out, c.kept...)
	return append(out, truncated(c.omitted))
}

func truncated(omitted int) Diagnostic {
	return Diagnostic{
		Code:     DiagnosticsTruncated,
		Severity: SeverityInfo,
		Message:  fmt.Sprintf("%d more diagnostics are not listed", omitted),
	}
}

// Truncated reports whether a diagnostic was left out because the Collector
// was full.
func (c *Collector) Truncated() bool { return c.omitted > 0 }

// Shortened returns at most limit diagnostics, the notice of what is not
// listed included, in their current order. It is for a list that is shown
// after the answer was worked out from all of them.
//
// What is left out depends on the severity first and the place second: the
// infos go before the warnings, and the warnings before the errors. The
// notice that files were not checked goes last but for one error, so with a
// limit of 3 or more it is always listed. A limit below MinLimit is raised
// to it.
func (c *Collector) Shortened(limit int) []Diagnostic {
	limit = max(limit, MinLimit)
	if c.omitted == 0 && len(c.kept) <= limit {
		return slices.Clone(c.kept)
	}
	order := make([]int, len(c.kept))
	ranks := make([]int, len(c.kept))
	firstError := true
	for i, d := range c.kept {
		order[i] = i
		switch {
		case d.Code == FileChecksSkipped:
			ranks[i] = 1
		case d.Severity == SeverityError && firstError:
			ranks[i], firstError = 0, false
		case d.Severity == SeverityError:
			ranks[i] = 2
		case d.Severity == SeverityWarning:
			ranks[i] = 3
		default:
			ranks[i] = 4
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return ranks[a] - ranks[b] })
	order = order[:min(limit-1, len(order))]
	slices.Sort(order)
	out := make([]Diagnostic, 0, len(order)+1)
	for _, i := range order {
		out = append(out, c.kept[i])
	}
	omitted := len(c.kept) - len(order)
	if omitted > math.MaxInt-c.omitted {
		return append(out, truncated(math.MaxInt))
	}
	return append(out, truncated(omitted+c.omitted))
}
