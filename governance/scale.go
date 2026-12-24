package governance

import "slices"

// RankNone is the rank of no authority. It is below every level of every
// scale. A level that is not on the scale has this rank, so a value that
// cannot be read never grants.
const RankNone = -1

// standardLevels is the fixed scale of SPEC §3.13, lowest first.
var standardLevels = []string{"observe", "explain", "suggest", "prepare", "commit"}

// Scale is an authority_level_scale: level names in ascending order. The
// zero value is an undeclared scale, on which no level is known.
type Scale struct {
	levels  []string
	rank    map[string]int
	problem Code
}

// NewScale reads a declared authority_level_scale, lowest level first. A nil
// slice means the manifest declares no scale; an empty one means it declares
// an empty scale. Names are compared as exact strings.
//
// A scale that is undeclared, empty, over MaxScaleLevels, or that holds an
// empty or repeated name is unusable: Problem names why, and every level has
// RankNone on it.
func NewScale(levels []string) Scale {
	switch {
	case levels == nil:
		return Scale{problem: CodeScaleUndeclared}
	case len(levels) == 0:
		return Scale{problem: CodeScaleEmpty}
	case len(levels) > MaxScaleLevels:
		return Scale{problem: CodeScaleTooLong}
	}
	rank := make(map[string]int, len(levels))
	for i, name := range levels {
		if name == "" {
			return Scale{problem: CodeScaleInvalidLevel}
		}
		if _, dup := rank[name]; dup {
			return Scale{problem: CodeScaleDuplicateLevel}
		}
		rank[name] = i
	}
	return Scale{levels: slices.Clone(levels), rank: rank}
}

// StandardScale returns the fixed scale of SPEC §3.13: observe, explain,
// suggest, prepare, commit.
func StandardScale() Scale { return NewScale(standardLevels) }

// Problem returns why the scale is unusable, or "" when it is usable.
func (s Scale) Problem() Code {
	if s.rank == nil && s.problem == "" {
		return CodeScaleUndeclared
	}
	return s.problem
}

// Usable reports whether levels can be ranked on the scale.
func (s Scale) Usable() bool { return s.Problem() == "" }

// Standard reports whether the scale is exactly the fixed scale of §3.13.
// The capping table of §3.13 is defined for those five names only.
func (s Scale) Standard() bool { return slices.Equal(s.levels, standardLevels) }

// Levels returns the level names, lowest first. It is nil for an unusable
// scale.
func (s Scale) Levels() []string { return slices.Clone(s.levels) }

// equal reports whether two scales are the same: the same names in the same
// order, or unusable for the same reason.
func (s Scale) equal(other Scale) bool {
	return s.Problem() == other.Problem() && slices.Equal(s.levels, other.levels)
}

// Rank returns the position of a level, 0 for the lowest. It returns
// RankNone for a name that is not on the scale and for every name on an
// unusable scale.
func (s Scale) Rank(level string) int {
	if r, ok := s.rank[level]; ok {
		return r
	}
	return RankNone
}

// Name returns the level at a rank, or "" when the rank is not on the scale.
func (s Scale) Name(rank int) string {
	if rank < 0 || rank >= len(s.levels) {
		return ""
	}
	return s.levels[rank]
}

// Compare orders two level names as ceilings: negative when a is below b,
// zero when they rank equal, positive when a is above b. A name that is not
// on the scale ranks below every level; two such names rank equal.
func (s Scale) Compare(a, b string) int { return s.Rank(a) - s.Rank(b) }

// Check returns what a validator reports about the scale: the Problem of an
// unusable scale as an error, or CodeScaleNonStandard as a warning for a
// usable scale that differs from the fixed one. An undeclared scale is not
// reported here: it is an error only when a level is declared, which
// Evaluate reports.
func (s Scale) Check() []Diagnostic {
	switch p := s.Problem(); {
	case p == CodeScaleUndeclared:
		return nil
	case p != "":
		return []Diagnostic{{Code: p, Severity: SeverityError}}
	case !s.Standard():
		return []Diagnostic{{Code: CodeScaleNonStandard, Severity: SeverityWarning}}
	}
	return nil
}
