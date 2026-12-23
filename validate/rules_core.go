package validate

import (
	"fmt"
	"unicode/utf8"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/manifest"
)

// Limits the specification sets on a unit.
const (
	maxTriggers       = 20
	maxTriggerLength  = 60 // in Unicode code points (finding P8)
	maxAliasesPerUnit = 100
)

// checkRoot applies the rules for the root fields (SPEC §3.1, §6, §7).
func checkRoot(c *checker) {
	m := c.m
	root := atBlock(m.Block)

	if project, ok := m.Project.Get(); !ok || project == "" {
		c.errorf(diag.ProjectMissing, at(m.Project).or(root), "project", "the project field is absent or empty")
	}

	switch {
	case !m.Units.IsSet():
		c.errorf(diag.UnitsMissing, at(m.Units).or(root), "units", "the units field is absent or is not a list")
	case len(c.units) == 0:
		c.errorf(diag.UnitsEmpty, at(m.Units), "units", "the units list is empty; a manifest declares at least one unit")
	}

	// Any version is processed with the rules implemented here; an unknown
	// or absent one is only reported (finding S2).
	if version, ok := m.KCPVersion.Get(); !ok {
		c.warnf(diag.KCPVersionMissing, at(m.KCPVersion).or(root), "kcp_version",
			"kcp_version is not declared; the manifest is read as version %s", SpecVersion)
	} else if !versionKnown(version) {
		c.warnf(diag.KCPVersionUnknown, at(m.KCPVersion), "kcp_version",
			"unknown kcp_version %q; the manifest is read with the rules of version %s", version, SpecVersion)
	}

	if version, ok := m.Version.Get(); ok && !isSemver(version) {
		c.warnf(diag.VersionNotSemver, at(m.Version), "version",
			"version %q is not a Semantic Versioning 2.0.0 version such as 1.2.0", version)
	}
	c.date(m.Updated, "updated")

	if mode, ok := m.Indexing.Get(); ok {
		c.oneOf(mode.Mode, indexingModes, diag.UnknownIndexingMode, "indexing")
	}
	if hints, ok := m.Hints.Get(); ok {
		if entry, ok := hints.RecommendedEntryPoint.Get(); ok && !c.hasUnit(entry) {
			c.warnf(diag.DanglingReference, at(hints.RecommendedEntryPoint), "hints.recommended_entry_point",
				"recommended_entry_point names the unknown unit %q", entry)
		}
	}
}

// date warns when a set field is not a calendar date written YYYY-MM-DD
// (SPEC §4.1.1).
func (c *checker) date(o manifest.Opt[string], path string) {
	if value, ok := o.Get(); ok && !isDate(value) {
		c.warnf(diag.InvalidDate, at(o), path, "%q is not a date in the form YYYY-MM-DD", value)
	}
}

// checkUnits applies the rules for the fields of each unit that need no
// other unit (SPEC §4, §7).
func checkUnits(c *checker) {
	seen := map[string]int{}
	c.eachUnit(func(i int, u *manifest.Unit, path string) {
		here := atBlock(u.Block)

		// Required fields. A value of the wrong type is not declared, so it
		// counts as missing (finding P1).
		id, hasID := u.ID.Get()
		if !hasID || id == "" {
			c.errorf(diag.UnitIDMissing, at(u.ID).or(here), path+".id", "the unit has no id")
		} else {
			if !isLocalID(id) {
				c.warnf(diag.UnitIDPattern, at(u.ID), path+".id",
					"the id %q may contain only lowercase letters, digits, dots and hyphens", id)
			}
			if first, dup := seen[id]; dup {
				c.warnf(diag.DuplicateUnitID, at(u.ID), path+".id",
					"the id %q is already used by units[%d]; the first unit wins", id, first)
			} else {
				seen[id] = i
			}
		}
		if p, ok := u.Path.Get(); !ok || p == "" {
			c.errorf(diag.UnitPathMissing, at(u.Path).or(here), path+".path", "the unit has no path")
		}
		if intent, ok := u.Intent.Get(); !ok || intent == "" {
			c.errorf(diag.UnitIntentMissing, at(u.Intent).or(here), path+".intent", "the unit has no intent")
		}
		if audience, ok := u.Audience.Get(); !ok {
			c.errorf(diag.UnitAudienceMissing, at(u.Audience).or(here), path+".audience",
				"the unit has no audience, or it is not a list")
		} else {
			if len(audience) == 0 {
				c.warnf(diag.UnitAudienceEmpty, at(u.Audience), path+".audience",
					"the audience list is empty; it names one or more audiences")
			}
			for _, a := range audience {
				if !contains(audiences, a) {
					c.warnf(diag.UnknownAudience, at(u.Audience), path+".audience",
						"unknown audience value %q; known values are %s", a, list(audiences))
				}
			}
		}

		// Scope. The fixtures settle the contradiction between §7 and §8: an
		// absent scope takes the default, a scope that is written must be
		// one of the three values (finding P4).
		switch scope, ok := u.Scope.Get(); {
		case u.Scope.IsAbsent():
			c.infof(diag.UnitScopeDefaulted, here, path+".scope",
				"the unit declares no scope; %q applies", manifest.ScopeGlobal)
		case !ok:
			c.errorf(diag.UnitScopeInvalid, at(u.Scope), path+".scope", "the scope is not text")
		case !contains(scopes, scope):
			c.errorf(diag.UnitScopeInvalid, at(u.Scope), path+".scope",
				"the scope %q must be one of %s", scope, list(scopes))
		}

		c.oneOf(u.Kind, kinds, diag.UnknownKind, path+".kind")
		c.oneOf(u.Format, formats, diag.UnknownFormat, path+".format")
		c.oneOf(u.UpdateFrequency, updateFrequencies, diag.UnknownUpdateFrequency, path+".update_frequency")
		if indexing, ok := u.Indexing.Get(); ok {
			c.oneOf(indexing.Mode, indexingModes, diag.UnknownIndexingMode, path+".indexing")
		}
		c.date(u.Validated, path+".validated")

		checkTriggers(c, u, path)
		checkHintValues(c, u, path)
		checkContentStructure(c, u, path)
		checkContentHash(c, u, path)

		if u.NotForStrict.IsSet() && len(u.NotFor.Value()) == 0 {
			c.warnf(diag.NotForStrictWithoutNotFor, at(u.NotForStrict), path+".not_for_strict",
				"not_for_strict has no effect: the unit declares no not_for entries")
		}
	})
	checkAliases(c)
}

func checkTriggers(c *checker, u *manifest.Unit, path string) {
	triggers, ok := u.Triggers.Get()
	if !ok {
		return
	}
	if len(triggers) > maxTriggers {
		c.warnf(diag.TooManyTriggers, at(u.Triggers), path+".triggers",
			"the unit declares %d triggers; those after the first %d are ignored", len(triggers), maxTriggers)
	}
	for j, trigger := range triggers {
		if n := utf8.RuneCountInString(trigger); n > maxTriggerLength {
			c.warnf(diag.TriggerTooLong, at(u.Triggers), fmt.Sprintf("%s.triggers[%d]", path, j),
				"the trigger is %d characters long; it is cut to %d", n, maxTriggerLength)
		}
	}
}

// checkAliases applies SPEC §4.2a: the pattern of an alias, and a collision
// with an id or with another alias anywhere in the manifest.
func checkAliases(c *checker) {
	owner := map[string]string{} // alias -> id of the unit that declared it first
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		aliases, ok := u.Aliases.Get()
		if !ok {
			return
		}
		if len(aliases) > maxAliasesPerUnit {
			c.warnf(diag.TooManyAliases, at(u.Aliases), path+".aliases",
				"the unit declares %d aliases; the recommended limit is %d", len(aliases), maxAliasesPerUnit)
		}
		for j, alias := range aliases {
			aliasPath := fmt.Sprintf("%s.aliases[%d]", path, j)
			if !isAlias(alias) {
				c.warnf(diag.AliasPattern, at(u.Aliases), aliasPath,
					"the alias %q must start with a lowercase letter or digit and contain only lowercase letters, digits, dots, underscores and hyphens", alias)
			}
			if c.hasUnit(alias) {
				c.warnf(diag.AliasCollision, at(u.Aliases), aliasPath,
					"the alias %q is also the id of a unit; the id wins", alias)
			} else if first, taken := owner[alias]; taken {
				c.warnf(diag.AliasCollision, at(u.Aliases), aliasPath,
					"the alias %q is already declared by unit %q; the first declaration wins", alias, first)
			} else {
				owner[alias] = u.ID.Value()
			}
		}
	})
}

// checkHintValues applies the rules for the hints of one unit that need no
// other unit (SPEC §4.10). Nothing in hints makes a manifest invalid.
func checkHintValues(c *checker, u *manifest.Unit, path string) {
	hints, ok := u.Hints.Get()
	if !ok {
		return
	}
	path += ".hints"
	c.oneOf(hints.TokenEstimateMethod, estimateMethods, diag.UnknownHintValue, path+".token_estimate_method")
	c.oneOf(hints.LoadStrategy, loadStrategies, diag.UnknownHintValue, path+".load_strategy")
	c.oneOf(hints.Priority, priorities, diag.UnknownHintValue, path+".priority")
	c.oneOf(hints.Density, hintDensities, diag.UnknownHintValue, path+".density")
	for name, value := range map[string]manifest.Opt[int64]{
		"token_estimate": hints.TokenEstimate, "size_bytes": hints.SizeBytes, "chunk_count": hints.ChunkCount,
		"chunk_index": hints.ChunkIndex, "total_chunks": hints.TotalChunks,
	} {
		if n, ok := value.Get(); ok && n < 0 {
			c.warnf(diag.NegativeValue, at(value), path+"."+name, "%s is %d; it cannot be negative", name, n)
		}
	}
	if hints.SummaryAvailable.Or(false) && !hints.SummaryUnit.IsSet() {
		c.warnf(diag.SummaryUnitMissing, at(hints.SummaryAvailable), path+".summary_unit",
			"summary_available is true but no summary_unit is named")
	}
	index, hasIndex := hints.ChunkIndex.Get()
	total, hasTotal := hints.TotalChunks.Get()
	if hasIndex && hasTotal && index > total {
		c.warnf(diag.ChunkIndexOutOfRange, at(hints.ChunkIndex), path+".chunk_index",
			"chunk_index %d is greater than total_chunks %d", index, total)
	}
}

func checkContentStructure(c *checker, u *manifest.Unit, path string) {
	structure, ok := u.ContentStructure.Get()
	if !ok {
		return
	}
	path += ".content_structure"
	c.oneOf(structure.Primary, modalities, diag.UnknownContentStructureValue, path+".primary")
	c.oneOf(structure.Density, structureDensities, diag.UnknownContentStructureValue, path+".density")
	for j, value := range structure.Contains.Value() {
		if !contains(modalities, value) {
			c.warnf(diag.UnknownContentStructureValue, at(structure.Contains), fmt.Sprintf("%s.contains[%d]", path, j),
				"unknown value %q; known values are %s", value, list(modalities))
		}
	}
}

// checkContentHash checks the shape of a declared hash (SPEC §4.21). Whether
// the hash matches the content is a file system rule.
func checkContentHash(c *checker, u *manifest.Unit, path string) {
	if u.ContentHash.IsInvalid() {
		c.errorf(diag.ContentHashMalformed, at(u.ContentHash), path+".content_hash",
			"content_hash must be a mapping with algorithm and value")
		return
	}
	hash, ok := u.ContentHash.Get()
	if !ok {
		return
	}
	path += ".content_hash"
	algorithm, hasAlgorithm := hash.Algorithm.Get()
	value, hasValue := hash.Value.Get()
	switch {
	case !hasAlgorithm || !hasValue:
		c.errorf(diag.ContentHashMalformed, atBlock(hash.Block), path,
			"content_hash needs both algorithm and value")
		return
	case !contains(hashAlgorithms, algorithm):
		c.errorf(diag.ContentHashAlgorithm, at(hash.Algorithm), path+".algorithm",
			"the algorithm %q must be one of %s", algorithm, list(hashAlgorithms))
		return
	case !isHex(value):
		c.errorf(diag.ContentHashMalformed, at(hash.Value), path+".value",
			"the value is not a hexadecimal digest")
		return
	}
	// A wrong length cannot match any content, but upstream's fixture for a
	// valid hash carries 65 digits, so it is a warning here.
	if want := hexDigits[algorithm]; len(value) != want {
		c.warnf(diag.ContentHashLength, at(hash.Value), path+".value",
			"a %s digest has %d hexadecimal digits; the value has %d", algorithm, want, len(value))
	}
}

// checkReferences applies the rules for references from one unit to
// another: depends_on, the summary and chunk hints, and supersedes.
func checkReferences(c *checker) {
	graph := c.m.Dependencies()
	for _, edge := range graph.Dangling {
		c.unit = edge.From
		u := &c.units[edge.Unit]
		c.warnf(diag.DanglingDependsOn, at(u.DependsOn), fmt.Sprintf("units[%d].depends_on[%d]", edge.Unit, edge.Index),
			"depends_on names the unknown unit %q; the entry is ignored", edge.To)
	}
	// A cycle is not an error: the specification defines the recovery, and
	// the notice says which entry was dropped (finding P2).
	for _, edge := range graph.Dropped {
		c.unit = edge.From
		u := &c.units[edge.Unit]
		c.infof(diag.DependsOnCycle, at(u.DependsOn), fmt.Sprintf("units[%d].depends_on[%d]", edge.Unit, edge.Index),
			"depends_on %q closes a dependency cycle; the entry is dropped", edge.To)
	}
	c.unit = ""

	// A unit has a successor when another unit names it in supersedes, or a
	// relationship of type supersedes points at it. The specification
	// mentions only the first form; the second states the same fact.
	superseded := map[string]bool{}
	for i := range c.units {
		if target, ok := c.units[i].Supersedes.Get(); ok {
			superseded[target] = true
		}
	}
	for _, r := range c.m.Relationships.Value() {
		if r.Type.Value() == "supersedes" && r.To.IsSet() {
			superseded[r.To.Value()] = true
		}
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if id, ok := u.ID.Get(); ok && u.IsDeprecated() && !superseded[id] {
			c.warnf(diag.DeprecatedWithoutSuccessor, at(u.Deprecated), path+".deprecated",
				"the unit is deprecated but no unit declares supersedes: %s", id)
		}
		hints, ok := u.Hints.Get()
		if !ok {
			return
		}
		path += ".hints"
		if target, ok := hints.SummaryUnit.Get(); ok && !c.hasUnit(target) {
			c.warnf(diag.DanglingReference, at(hints.SummaryUnit), path+".summary_unit",
				"summary_unit names the unknown unit %q", target)
		}
		if target, ok := hints.SummaryOf.Get(); ok {
			switch original := c.unitByID(target); {
			case original == nil:
				c.warnf(diag.DanglingReference, at(hints.SummaryOf), path+".summary_of",
					"summary_of names the unknown unit %q", target)
			case !original.Hints.Value().SummaryAvailable.Or(false):
				c.warnf(diag.SummaryNotAnnounced, at(hints.SummaryOf), path+".summary_of",
					"summary_of names unit %q, which does not declare summary_available: true", target)
			}
		}
		if target, ok := hints.ChunkOf.Get(); ok && !c.hasUnit(target) {
			c.warnf(diag.DanglingReference, at(hints.ChunkOf), path+".chunk_of",
				"chunk_of names the unknown unit %q", target)
		}
	})
}

// checkRelationships applies SPEC §5: both ends of a relationship are units
// of this manifest and the type is one of the vocabulary. A relationship
// that fails either rule is ignored by a consumer.
func checkRelationships(c *checker) {
	for i, r := range c.m.Relationships.Value() {
		path := fmt.Sprintf("relationships[%d]", i)
		here := atBlock(r.Block)
		for name, end := range map[string]manifest.Opt[string]{"from": r.From, "to": r.To} {
			if !c.required(end, here, path+"."+name) {
				continue
			}
			if !c.hasUnit(end.Value()) {
				c.warnf(diag.DanglingRelationship, at(end), path+"."+name,
					"the relationship names the unknown unit %q; it is ignored", end.Value())
			}
		}
		if c.required(r.Type, here, path+".type") {
			c.oneOf(r.Type, relationshipTypes, diag.UnknownRelationshipType, path+".type")
		}
	}
}

// checkTemporal applies SPEC §4.22 to the effective validity window of each
// unit.
func checkTemporal(c *checker) {
	if root, ok := c.m.Temporal.Get(); ok {
		c.moment(root.ValidFrom, "temporal.valid_from")
		c.moment(root.ValidUntil, "temporal.valid_until")
		c.moment(root.RecordedAt, "temporal.recorded_at")
	}
	// A reference in the form prefix:id points into an included manifest and
	// cannot be checked without it.
	composed := len(c.m.Composition.Value().Includes.Value()) > 0

	successor := make([]int, len(c.units)) // index of the unit that supersedes, or -1
	c.eachUnit(func(i int, u *manifest.Unit, path string) {
		successor[i] = -1
		path += ".temporal"
		if own, ok := u.Temporal.Get(); ok {
			c.moment(own.ValidFrom, path+".valid_from")
			c.moment(own.ValidUntil, path+".valid_until")
			c.moment(own.RecordedAt, path+".recorded_at")
		}
		window := c.m.EffectiveTemporal(u)
		here := atBlock(window.Block).or(atBlock(u.Block))
		c.window(window.ValidFrom, window.ValidUntil, window.SupersededBy.IsSet(), here, path)

		target, ok := window.SupersededBy.Get()
		if !ok {
			return
		}
		if next, known := c.byID[target]; known {
			successor[i] = next
		} else if !composed || !hasPrefix(target) {
			c.warnf(diag.DanglingReference, at(window.SupersededBy).or(here), path+".superseded_by",
				"superseded_by names the unknown unit %q", target)
		}
	})

	for _, i := range cycleStarts(successor) {
		u := &c.units[i]
		c.unit = u.ID.Value()
		window := c.m.EffectiveTemporal(u)
		c.errorf(diag.TemporalSupersededCycle, at(window.SupersededBy).or(atBlock(u.Block)),
			fmt.Sprintf("units[%d].temporal.superseded_by", i),
			"the superseded_by chain from unit %q leads back to itself", u.ID.Value())
	}
	c.unit = ""
}

// moment warns when a set temporal field is not an ISO 8601 date or
// datetime.
func (c *checker) moment(o manifest.Opt[string], path string) {
	if value, ok := o.Get(); ok {
		if _, valid := parseMoment(value); !valid {
			c.warnf(diag.InvalidDate, at(o), path, "%q is not an ISO 8601 date or datetime", value)
		}
	}
}

// window applies the two warnings on a validity window: an empty window and
// a window that has ended with no successor named.
func (c *checker) window(from, until manifest.Opt[string], hasSuccessor bool, here pos, path string) {
	end, hasEnd := parseMoment(until.Value())
	if !until.IsSet() || !hasEnd {
		return
	}
	if start, ok := parseMoment(from.Value()); from.IsSet() && ok && end.end.Before(start.start) {
		c.warnf(diag.TemporalWindowEmpty, at(until).or(here), path+".valid_until",
			"valid_until %s is earlier than valid_from %s; the window is empty", until.Value(), from.Value())
	}
	if !c.opts.Now.IsZero() && end.end.Before(c.opts.Now) && !hasSuccessor {
		c.warnf(diag.TemporalExpired, at(until).or(here), path+".valid_until",
			"valid_until %s is in the past and no superseded_by is set", until.Value())
	}
}

func hasPrefix(id string) bool {
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			return true
		}
	}
	return false
}

// cycleStarts finds the cycles in a graph where each node has at most one
// successor (-1 for none). It returns, for each cycle, the lowest index on
// it, in ascending order.
func cycleStarts(successor []int) []int {
	const (
		unvisited = iota
		onPath
		done
	)
	state := make([]uint8, len(successor))
	var starts []int
	for start := range successor {
		if state[start] != unvisited {
			continue
		}
		var path []int
		node := start
		for node >= 0 && state[node] == unvisited {
			state[node] = onPath
			path = append(path, node)
			node = successor[node]
		}
		if node >= 0 && state[node] == onPath {
			lowest := node
			for next := successor[node]; next != node; next = successor[next] {
				lowest = min(lowest, next)
			}
			starts = append(starts, lowest)
		}
		for _, n := range path {
			state[n] = done
		}
	}
	// Starts are found in ascending order of the first node walked, which is
	// not always the lowest node of the cycle.
	for i := 1; i < len(starts); i++ {
		for j := i; j > 0 && starts[j] < starts[j-1]; j-- {
			starts[j], starts[j-1] = starts[j-1], starts[j]
		}
	}
	return starts
}

// checkDiscovery applies SPEC §4.18 to the effective discovery block of each
// unit.
func checkDiscovery(c *checker) {
	if root, ok := c.m.Discovery.Get(); ok {
		c.discoveryValues(root, "discovery")
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		path += ".discovery"
		if own, ok := u.Discovery.Get(); ok {
			c.discoveryValues(own, path)
		}
		if !u.Discovery.IsSet() && !c.m.Discovery.IsSet() {
			return
		}
		d := c.m.EffectiveDiscovery(u)
		here := atBlock(d.Block).or(atBlock(u.Block))
		status := d.VerificationStatus.Value()
		confidence, hasConfidence := d.Confidence.Get()

		switch status {
		case "rumored":
			// The fixtures make this an error where §7 lists a warning
			// (finding P3). "MUST declare" is read literally: a rumoured
			// unit with no confidence takes the default of 1.0 and breaks
			// the rule too.
			if !hasConfidence {
				c.errorf(diag.RumoredConfidenceCeiling, at(d.VerificationStatus).or(here), path+".confidence",
					"a rumored unit must declare a confidence below 0.5; none is declared")
			} else if confidence >= 0.5 {
				c.errorf(diag.RumoredConfidenceCeiling, at(d.Confidence).or(here), path+".confidence",
					"a rumored unit must declare a confidence below 0.5, got %v", confidence)
			}
		case "declared":
			if hasConfidence && (confidence < 0.5 || confidence >= 0.8) {
				c.warnf(diag.ConfidenceOutsideBand, at(d.Confidence).or(here), path+".confidence",
					"a declared unit should have a confidence from 0.5 up to 0.8, got %v", confidence)
			}
		case "verified":
			if hasConfidence && confidence < 0.8 {
				c.warnf(diag.ConfidenceOutsideBand, at(d.Confidence).or(here), path+".confidence",
					"a verified unit should have a confidence of 0.8 or more, got %v", confidence)
			}
			if !d.VerifiedBy.IsSet() {
				c.warnf(diag.VerifiedWithoutVerifiedBy, at(d.VerificationStatus).or(here), path+".verified_by",
					"the unit is verified but verified_by does not say by whom")
			}
		}
		if d.VerifiedAt.IsSet() && (status == "rumored" || status == "declared" || status == "observed") {
			c.warnf(diag.VerifiedAtUnexpected, at(d.VerifiedAt).or(here), path+".verified_at",
				"verified_at is set but the verification_status is %s", status)
		}
		if target, ok := d.ContradictedBy.Get(); ok && !c.hasUnit(target) {
			c.warnf(diag.DanglingReference, at(d.ContradictedBy).or(here), path+".contradicted_by",
				"contradicted_by names the unknown unit %q", target)
		}
	})
}

// discoveryValues checks the values of one written discovery block.
func (c *checker) discoveryValues(d manifest.Discovery, path string) {
	c.oneOf(d.VerificationStatus, verificationStatuses, diag.UnknownVerificationStatus, path+".verification_status")
	c.oneOf(d.Source, discoverySources, diag.UnknownDiscoverySource, path+".source")
	c.moment(d.ObservedAt, path+".observed_at")
	c.moment(d.VerifiedAt, path+".verified_at")
	if confidence, ok := d.Confidence.Get(); ok && (confidence < 0 || confidence > 1) {
		c.warnf(diag.ConfidenceOutOfRange, at(d.Confidence), path+".confidence",
			"confidence %v is outside the range 0.0 to 1.0", confidence)
	}
}

// checkAccess applies the rules for access, sensitivity, visibility and
// authority (SPEC §4.11, §4.12, §4.16, §4.17).
func checkAccess(c *checker) {
	if visibility, ok := c.m.Visibility.Get(); ok {
		c.visibility(visibility, "visibility")
	}
	if authority, ok := c.m.Authority.Get(); ok {
		c.authority(authority, "authority")
	}

	gated := false
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		c.oneOf(u.Access, accessLevels, diag.UnknownAccess, path+".access")
		c.oneOf(u.Sensitivity, sensitivities, diag.UnknownSensitivity, path+".sensitivity")
		// An unknown access level is read as restricted, so it needs an
		// auth block like any other level that is not public.
		access := u.EffectiveAccess()
		if access != manifest.AccessPublic {
			gated = true
		}
		if u.AuthScope.IsSet() && access != manifest.AccessRestricted {
			c.warnf(diag.AuthScopeWithoutRestricted, at(u.AuthScope), path+".auth_scope",
				"auth_scope has no meaning unless access is restricted; access is %s", access)
		}
		if visibility, ok := u.Visibility.Get(); ok {
			c.visibility(visibility, path+".visibility")
		}
		if authority, ok := u.Authority.Get(); ok {
			c.authority(authority, path+".authority")
		}
	})

	if !gated {
		return
	}
	root := atBlock(c.m.Block)
	auth, ok := c.m.Auth.Get()
	if !ok {
		// Not in the specification's list of warnings; upstream's fixture
		// level3/valid-with-payment expects it.
		c.warnf(diag.AuthBlockMissing, root, "auth",
			"units with access authenticated or restricted exist, but the manifest declares no auth block")
		return
	}
	methods := auth.Methods.Value()
	onlyNone := len(methods) > 0
	for _, method := range methods {
		if method.Type.Value() != "none" {
			onlyNone = false
		}
	}
	if onlyNone {
		c.warnf(diag.AuthOnlyNone, at(auth.Methods).or(root), "auth.methods",
			`units with access authenticated or restricted exist, but the only auth method is "none"`)
	}
}

func (c *checker) visibility(v manifest.Visibility, path string) {
	c.oneOf(v.Default, sensitivities, diag.UnknownSensitivity, path+".default")
	for j, condition := range v.Conditions.Value() {
		conditionPath := fmt.Sprintf("%s.conditions[%d]", path, j)
		if !condition.When.IsSet() || !condition.Then.IsSet() {
			c.warnf(diag.VisibilityConditionIncomplete, atBlock(condition.Block), conditionPath,
				"a visibility condition needs both when and then")
		}
		if then, ok := condition.Then.Get(); ok {
			c.oneOf(then.Sensitivity, sensitivities, diag.UnknownSensitivity, conditionPath+".then.sensitivity")
			if authority, ok := then.Authority.Get(); ok {
				c.authority(authority, conditionPath+".then.authority")
			}
		}
	}
}

// authority warns about a permission value outside the vocabulary, on the
// five actions of the specification and on custom actions alike. A consumer
// treats such a value as denied.
func (c *checker) authority(a manifest.Authority, path string) {
	for name, value := range map[string]manifest.Opt[string]{
		"read": a.Read, "summarize": a.Summarize, "modify": a.Modify,
		"share_externally": a.ShareExternally, "execute": a.Execute,
	} {
		c.oneOf(value, permissions, diag.UnknownAuthorityValue, path+"."+name)
	}
	for name, node := range a.Extra {
		if !contains(permissions, node.Text) {
			c.warnf(diag.UnknownAuthorityValue, pos{node.Line, node.Column}, path+"."+name,
				"unknown value for the action %q; known values are %s", name, list(permissions))
		}
	}
}
