package validate

import (
	"sort"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/internal/semver"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// maxAliasesPerUnit is the recommended limit on the aliases of a unit. The
// limits on triggers are manifest.MaxTriggers and manifest.MaxTriggerLength.
const maxAliasesPerUnit = 100

// checkRoot applies the rules for the root fields (SPEC §3.1, §6, §7).
func checkRoot(c *checker) {
	m := c.m
	root := atBlock(m.Block)

	for _, d := range m.Missing() {
		c.errorf(d.Code, pos{d.Line, d.Column}, field(d.Path), "%s", d.Message)
	}
	// An empty mapping in the list is a unit with no id, which is an error;
	// an entry that is not a mapping at all declares no more than that. A list
	// with no readable entry is reported above.
	if len(c.units) > 0 {
		c.malformedEntries(m.Units, field("units"), "a unit is a mapping with id, path and intent")
	}

	// Any version is processed with the rules implemented here; an unknown
	// or absent one is only reported (finding S2).
	if version, ok := m.KCPVersion.Get(); !ok {
		c.warnf(diag.KCPVersionMissing, at(m.KCPVersion).or(root), field("kcp_version"),
			"kcp_version is not declared; the manifest is read as version %s", SpecVersion)
	} else if !versionKnown(version) {
		c.warnf(diag.KCPVersionUnknown, at(m.KCPVersion), field("kcp_version"),
			"unknown kcp_version %q; the manifest is read with the rules of version %s", version, SpecVersion)
	}

	if version, ok := m.Version.Get(); ok && !semver.Valid(version) {
		c.warnf(diag.VersionNotSemver, at(m.Version), field("version"),
			"version %q is not a Semantic Versioning 2.0.0 version such as 1.2.0", version)
	}
	c.date(m.Updated, field("updated"))

	if indexing, ok := m.Indexing.Get(); ok {
		c.indexing(indexing, field("indexing"))
	}
	if hints, ok := m.Hints.Get(); ok {
		if entry, ok := hints.RecommendedEntryPoint.Get(); ok && !c.hasUnit(entry) &&
			!c.maybeIncluded(entry, at(hints.RecommendedEntryPoint), field("hints.recommended_entry_point")) {
			c.warnf(diag.DanglingReference, at(hints.RecommendedEntryPoint), field("hints.recommended_entry_point"),
				"recommended_entry_point names the unknown unit %q", entry)
		}
	}
}

// date warns when a set field is not a calendar date written YYYY-MM-DD
// (SPEC §4.1.1).
func (c *checker) date(o manifest.Opt[string], path loc) {
	if value, ok := o.Get(); ok && !isDate(value) {
		c.warnf(diag.InvalidDate, at(o), path, "%q is not a date in the form YYYY-MM-DD", value)
	}
}

// notInFuture warns when a set date is later than tomorrow. Nobody has
// confirmed the content on a day that has not come, and the age of the unit
// would be negative until then (SPEC §15.7). A date has no time zone, so the
// author's today can be tomorrow in UTC. Without a clock nothing is said.
func (c *checker) notInFuture(o manifest.Opt[string], path loc) {
	value, ok := o.Get()
	if !ok || !isDate(value) {
		return
	}
	date, err := temporal.ParseBound(value)
	if err != nil {
		return
	}
	if age, ok := temporal.AgeDays(date, temporal.Day(c.opts.Now)); ok && age < -1 {
		c.warnf(diag.ValidatedInFuture, at(o), path, "%q is %d days ahead; validated is a day on which a person confirmed the content", value, -age)
	}
}

// malformedEntries reports the entries of a list that were left out when
// the manifest was read because they were not of the type the list holds.
//
// It is for a list whose entries are mappings with a required field: there
// an empty mapping is already an error, and an entry that is not a mapping
// cannot be less of one. Without this rule such an entry would escape every
// rule for the list, because no rule ever sees it.
//
// A list whose rule already reports a value that is no list, such as steps
// (playbook_without_steps), is checked with this one. Any other is checked
// with malformed.
func (c *checker) malformedEntries(list interface {
	Dropped() int
	Pos() (line, column int)
}, path loc, want string) {
	if n := list.Dropped(); n > 0 {
		line, column := list.Pos()
		c.errorf(diag.ListEntryMalformed, pos{line, column}, path,
			"%d of the entries of the list could not be read; %s", n, want)
	}
}

// malformed reports a block or a list that limits, or that says where units
// come from, when the whole value is of the wrong type, and else the entries
// malformedEntries reports. With nothing read, less is known of the limit than
// with one entry lost, so the first is no less an error than the second.
func (c *checker) malformed(value interface {
	IsInvalid() bool
	Dropped() int
	Pos() (line, column int)
}, path loc, want string) {
	if value.IsInvalid() {
		line, column := value.Pos()
		c.errorf(diag.ListEntryMalformed, pos{line, column}, path, "the value could not be read; %s", want)
		return
	}
	c.malformedEntries(value, path, want)
}

// indexing checks a written indexing value (SPEC §4.6c). The field limits,
// so a value that cannot be read is not ignored: it reads as none, and the
// author is told.
func (c *checker) indexing(x manifest.Indexing, path loc) {
	c.oneOf(x.Mode, indexingModes, diag.UnknownIndexingMode, path)
	for i, permission := range x.Deny.Value() {
		if c.full(diag.SeverityWarning) {
			break
		}
		if !manifest.IsIndexingPermission(permission) {
			c.warnf(diag.UnknownIndexingMode, at(x.Deny), path.field("deny").item(i),
				"unknown permission %q in a deny list; the indexing value is read as none", permission)
		}
	}
}

// checkUnits applies the rules for the fields of each unit that need no
// other unit (SPEC §4, §7).
func checkUnits(c *checker) {
	seen := map[string]int{}
	c.eachUnit(func(i int, u *manifest.Unit, path loc) {
		here := atBlock(u.Block)

		// Required fields. A value of the wrong type is not declared, so it
		// counts as missing (finding P1).
		id, hasID := u.ID.Get()
		if !hasID || blank(id) {
			c.errorf(diag.UnitIDMissing, at(u.ID).or(here), path.field("id"), "the unit has no id")
		} else {
			if !isLocalID(id) && !(c.opts.QualifiedIDs && isQualifiedID(id)) {
				c.warnf(diag.UnitIDPattern, at(u.ID), path.field("id"),
					"the id %q may contain only lowercase letters, digits, dots and hyphens", id)
			}
			if first, dup := seen[id]; dup {
				c.warnf(diag.DuplicateUnitID, at(u.ID), path.field("id"),
					"the id %q is already used by units[%d]; the first unit wins", id, first)
			} else {
				seen[id] = i
			}
		}
		if p, ok := u.Path.Get(); !ok || blank(p) {
			c.errorf(diag.UnitPathMissing, at(u.Path).or(here), path.field("path"), "the unit has no path")
		}
		if intent, ok := u.Intent.Get(); !ok || blank(intent) {
			c.errorf(diag.UnitIntentMissing, at(u.Intent).or(here), path.field("intent"), "the unit has no intent")
		}
		if audience, ok := u.Audience.Get(); !ok {
			c.errorf(diag.UnitAudienceMissing, at(u.Audience).or(here), path.field("audience"),
				"the unit has no audience, or it is not a list")
		} else {
			if len(audience) == 0 {
				c.warnf(diag.UnitAudienceEmpty, at(u.Audience), path.field("audience"),
					"the audience list is empty; it names one or more audiences")
			}
			for j, a := range audience {
				if !contains(audiences, a) {
					c.warnf(diag.UnknownAudience, at(u.Audience), path.field("audience").item(j),
						"unknown audience value %q; known values are %s", a, list(audiences))
				}
			}
			c.repeatedNames(u.Audience, path.field("audience"))
		}

		// Scope. The fixtures settle the contradiction between §7 and §8: an
		// absent scope takes the default, a scope that is written must be
		// one of the three values (finding P4).
		switch scope, ok := u.Scope.Get(); {
		case u.Scope.IsAbsent():
			c.infof(diag.UnitScopeDefaulted, here, path.field("scope"),
				"the unit declares no scope; %q applies", manifest.ScopeGlobal)
		case !ok:
			c.errorf(diag.UnitScopeInvalid, at(u.Scope), path.field("scope"), "the scope is not text")
		case !contains(scopes, scope):
			c.errorf(diag.UnitScopeInvalid, at(u.Scope), path.field("scope"),
				"the scope %q must be one of %s", scope, list(scopes))
		}

		c.oneOf(u.Kind, kinds, diag.UnknownKind, path.field("kind"))
		c.oneOf(u.Format, formats, diag.UnknownFormat, path.field("format"))
		c.oneOf(u.UpdateFrequency, updateFrequencies, diag.UnknownUpdateFrequency, path.field("update_frequency"))
		if indexing, ok := u.Indexing.Get(); ok {
			c.indexing(indexing, path.field("indexing"))
		}
		c.date(u.Validated, path.field("validated"))
		c.notInFuture(u.Validated, path.field("validated"))
		c.repeatedNames(u.DependsOn, path.field("depends_on"))

		checkTriggers(c, u, path)
		checkHintValues(c, u, path)
		checkContentStructure(c, u, path)
		checkContentHash(c, u, path)

		if u.NotForStrict.IsSet() && len(u.NotFor.Value()) == 0 {
			c.warnf(diag.NotForStrictWithoutNotFor, at(u.NotForStrict), path.field("not_for_strict"),
				"not_for_strict has no effect: the unit declares no not_for entries")
		}
	})
	checkAliases(c)
}

// repeatedNames reports each entry of a list of names that an earlier entry
// already gives (finding A11). Names are compared exactly: an id and an
// audience are case sensitive.
func (c *checker) repeatedNames(names manifest.Opt[[]string], path loc) {
	list := names.Value()
	if len(list) < 2 {
		return
	}
	first := make(map[string]int, len(list))
	for i, name := range list {
		if earlier, repeated := first[name]; repeated {
			c.warnf(diag.ListEntryDuplicate, at(names), path.item(i),
				"%q is already in the list, at index %d", name, earlier)
			continue
		}
		first[name] = i
	}
}

// checkTriggers reports every entry of the list as written that a consumer
// cuts or leaves out (manifest.Unit.EffectiveTriggers). The two limits are
// in the specification (SPEC §4.9, §7); an empty trigger and a repeated one
// are finding A2, which the specification does not rule on yet, so those
// two stay warnings under Options.Strict.
//
// One exception: too_many_triggers counts the list as written, as SPEC §4.9
// does ("more than 20"), while a consumer counts what remains. A list of 21
// entries with one repeat gets the warning although a consumer loses no
// trigger to the limit (finding P8).
func checkTriggers(c *checker, u *manifest.Unit, path loc) {
	triggers, ok := u.Triggers.Get()
	if !ok {
		return
	}
	if len(triggers) > manifest.MaxTriggers {
		c.warnf(diag.TooManyTriggers, at(u.Triggers), path.field("triggers"),
			"the unit declares %d triggers; a consumer reads the first %d that are not empty and not repeated",
			len(triggers), manifest.MaxTriggers)
	}
	first := make(map[string]int, min(len(triggers), manifest.MaxTriggers))
	for j, trigger := range triggers {
		if longerThan(trigger, manifest.MaxTriggerLength) {
			c.warnf(diag.TriggerTooLong, at(u.Triggers), path.field("triggers").item(j),
				"the trigger is longer than %d characters; a consumer reads the first %d",
				manifest.MaxTriggerLength, manifest.MaxTriggerLength)
		}
		key := manifest.TriggerKey(trigger)
		if key == "" {
			c.warnf(diag.TriggerEmpty, at(u.Triggers), path.field("triggers").item(j),
				"the trigger is empty; a consumer leaves it out")
			continue
		}
		if earlier, repeated := first[key]; repeated {
			c.warnf(diag.TriggerDuplicate, at(u.Triggers), path.field("triggers").item(j),
				"the trigger is the same as triggers[%d] without regard to letter case and Unicode normalization form; a consumer reads the first of the two",
				earlier)
			continue
		}
		first[key] = j
	}
}

// longerThan reports whether s has more than n Unicode code points. The
// length in bytes settles most cases, so the text is counted only when it
// is between n and 4n bytes long: a trigger of any length costs at most 4n
// steps.
func longerThan(s string, n int) bool {
	if len(s) <= n {
		return false
	}
	return len(s) > utf8.UTFMax*n || utf8.RuneCountInString(s) > n
}

// checkAliases applies SPEC §4.2a: the pattern of an alias, and a collision
// with an id or with another alias anywhere in the manifest.
func checkAliases(c *checker) {
	owner := map[string]string{} // alias -> id of the unit that declared it first
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		aliases, ok := u.Aliases.Get()
		if !ok {
			return
		}
		if len(aliases) > maxAliasesPerUnit {
			c.warnf(diag.TooManyAliases, at(u.Aliases), path.field("aliases"),
				"the unit declares %d aliases; the recommended limit is %d", len(aliases), maxAliasesPerUnit)
		}
		for j, alias := range aliases {
			aliasPath := path.field("aliases").item(j)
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
func checkHintValues(c *checker, u *manifest.Unit, path loc) {
	hints, ok := u.Hints.Get()
	if !ok {
		return
	}
	path = path.field("hints")
	c.oneOf(hints.TokenEstimateMethod, estimateMethods, diag.UnknownHintValue, path.field("token_estimate_method"))
	c.oneOf(hints.LoadStrategy, loadStrategies, diag.UnknownHintValue, path.field("load_strategy"))
	c.oneOf(hints.Priority, priorities, diag.UnknownHintValue, path.field("priority"))
	c.oneOf(hints.Density, hintDensities, diag.UnknownHintValue, path.field("density"))
	for _, count := range []struct {
		name  string
		value manifest.Opt[int64]
	}{
		{"token_estimate", hints.TokenEstimate}, {"size_bytes", hints.SizeBytes}, {"chunk_count", hints.ChunkCount},
		{"chunk_index", hints.ChunkIndex}, {"total_chunks", hints.TotalChunks},
	} {
		if n, ok := count.value.Get(); ok && n < 0 {
			c.warnf(diag.NegativeValue, at(count.value), path.field(count.name), "%s is %d; it cannot be negative", count.name, n)
		}
	}
	if hints.SummaryAvailable.Or(false) && !hints.SummaryUnit.IsSet() {
		c.warnf(diag.SummaryUnitMissing, at(hints.SummaryAvailable), path.field("summary_unit"),
			"summary_available is true but no summary_unit is named")
	}
	index, hasIndex := hints.ChunkIndex.Get()
	total, hasTotal := hints.TotalChunks.Get()
	if hasIndex && hasTotal && index > total {
		c.warnf(diag.ChunkIndexOutOfRange, at(hints.ChunkIndex), path.field("chunk_index"),
			"chunk_index %d is greater than total_chunks %d", index, total)
	}
}

func checkContentStructure(c *checker, u *manifest.Unit, path loc) {
	structure, ok := u.ContentStructure.Get()
	if !ok {
		return
	}
	path = path.field("content_structure")
	c.oneOf(structure.Primary, modalities, diag.UnknownContentStructureValue, path.field("primary"))
	c.oneOf(structure.Density, structureDensities, diag.UnknownContentStructureValue, path.field("density"))
	for j, value := range structure.Contains.Value() {
		if !contains(modalities, value) {
			c.warnf(diag.UnknownContentStructureValue, at(structure.Contains), path.field("contains").item(j),
				"unknown value %q; known values are %s", value, list(modalities))
		}
	}
}

// checkContentHash checks the shape of a declared hash (SPEC §4.21). Whether
// the hash matches the content is a file system rule.
func checkContentHash(c *checker, u *manifest.Unit, path loc) {
	if u.ContentHash.IsInvalid() {
		c.errorf(diag.ContentHashMalformed, at(u.ContentHash), path.field("content_hash"),
			"content_hash must be a mapping with algorithm and value")
		return
	}
	hash, ok := u.ContentHash.Get()
	if !ok {
		return
	}
	path = path.field("content_hash")
	algorithm, hasAlgorithm := hash.Algorithm.Get()
	value, hasValue := hash.Value.Get()
	switch {
	case !hasAlgorithm || !hasValue:
		c.errorf(diag.ContentHashMalformed, atBlock(hash.Block), path,
			"content_hash needs both algorithm and value")
		return
	case !contains(hashAlgorithms, algorithm):
		c.errorf(diag.ContentHashAlgorithm, at(hash.Algorithm), path.field("algorithm"),
			"the algorithm %q must be one of %s", algorithm, list(hashAlgorithms))
		return
	case !isHex(value):
		c.errorf(diag.ContentHashMalformed, at(hash.Value), path.field("value"),
			"the value is not a hexadecimal digest")
		return
	}
	// A wrong length cannot match any content, but upstream's fixture for a
	// valid hash carries 65 digits, so it is a warning here.
	if want := hexDigits[algorithm]; len(value) != want {
		c.warnf(diag.ContentHashLength, at(hash.Value), path.field("value"),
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
		path := field("units").item(edge.Unit).field("depends_on").item(edge.Index)
		if c.maybeIncluded(edge.To, at(u.DependsOn), path) {
			continue
		}
		c.warnf(diag.DanglingDependsOn, at(u.DependsOn), path,
			"depends_on names the unknown unit %q; the entry is ignored", edge.To)
	}
	// A cycle is not an error: the specification defines the recovery, and
	// the notice says which entry was dropped (finding P2).
	for _, edge := range graph.Dropped {
		c.unit = edge.From
		u := &c.units[edge.Unit]
		c.infof(diag.DependsOnCycle, at(u.DependsOn), field("units").item(edge.Unit).field("depends_on").item(edge.Index),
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
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if id, ok := u.ID.Get(); ok && u.IsDeprecated() && !superseded[id] {
			c.warnf(diag.DeprecatedWithoutSuccessor, at(u.Deprecated), path.field("deprecated"),
				"the unit is deprecated but no unit declares supersedes: %s", id)
		}
		hints, ok := u.Hints.Get()
		if !ok {
			return
		}
		path = path.field("hints")
		if target, ok := hints.SummaryUnit.Get(); ok && !c.hasUnit(target) &&
			!c.maybeIncluded(target, at(hints.SummaryUnit), path.field("summary_unit")) {
			c.warnf(diag.DanglingReference, at(hints.SummaryUnit), path.field("summary_unit"),
				"summary_unit names the unknown unit %q", target)
		}
		if target, ok := hints.SummaryOf.Get(); ok {
			switch original := c.unitByID(target); {
			case original == nil && c.maybeIncluded(target, at(hints.SummaryOf), path.field("summary_of")):
			case original == nil:
				c.warnf(diag.DanglingReference, at(hints.SummaryOf), path.field("summary_of"),
					"summary_of names the unknown unit %q", target)
			case !original.Hints.Value().SummaryAvailable.Or(false):
				c.warnf(diag.SummaryNotAnnounced, at(hints.SummaryOf), path.field("summary_of"),
					"summary_of names unit %q, which does not declare summary_available: true", target)
			}
		}
		if target, ok := hints.ChunkOf.Get(); ok && !c.hasUnit(target) &&
			!c.maybeIncluded(target, at(hints.ChunkOf), path.field("chunk_of")) {
			c.warnf(diag.DanglingReference, at(hints.ChunkOf), path.field("chunk_of"),
				"chunk_of names the unknown unit %q", target)
		}
	})
}

// checkRelationships applies SPEC §5: both ends of a relationship are units
// of this manifest and the type is one of the vocabulary. A relationship
// that fails either rule is ignored by a consumer.
func checkRelationships(c *checker) {
	for i, r := range c.m.Relationships.Value() {
		path := field("relationships").item(i)
		here := atBlock(r.Block)
		for _, end := range []struct {
			name string
			unit manifest.Opt[string]
		}{{"from", r.From}, {"to", r.To}} {
			if !c.required(end.unit, here, path.field(end.name)) {
				continue
			}
			if !c.hasUnit(end.unit.Value()) && !c.maybeIncluded(end.unit.Value(), at(end.unit), path.field(end.name)) {
				c.warnf(diag.DanglingRelationship, at(end.unit), path.field(end.name),
					"the relationship names the unknown unit %q; it is ignored", end.unit.Value())
			}
		}
		if c.required(r.Type, here, path.field("type")) {
			c.oneOf(r.Type, relationshipTypes, diag.UnknownRelationshipType, path.field("type"))
		}
	}
}

// checkTemporal applies SPEC §4.22 to the effective validity window of each
// unit.
func checkTemporal(c *checker) {
	if root, ok := c.m.Temporal.Get(); ok {
		path := field("temporal")
		c.bound(root.ValidFrom, path.field("valid_from"))
		c.bound(root.ValidUntil, path.field("valid_until"))
		c.moment(root.RecordedAt, path.field("recorded_at"))
	}
	successor := make([]int, len(c.units)) // index of the unit that supersedes, or -1
	c.eachUnit(func(i int, u *manifest.Unit, path loc) {
		successor[i] = -1
		path = path.field("temporal")
		if own, ok := u.Temporal.Get(); ok {
			c.bound(own.ValidFrom, path.field("valid_from"))
			c.bound(own.ValidUntil, path.field("valid_until"))
			c.moment(own.RecordedAt, path.field("recorded_at"))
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
		} else if !c.maybeIncluded(target, at(window.SupersededBy).or(here), path.field("superseded_by")) {
			c.warnf(diag.DanglingReference, at(window.SupersededBy).or(here), path.field("superseded_by"),
				"superseded_by names the unknown unit %q", target)
		}
	})

	for _, i := range cycleStarts(successor) {
		u := &c.units[i]
		c.unit = u.ID.Value()
		window := c.m.EffectiveTemporal(u)
		c.errorf(diag.TemporalSupersededCycle, at(window.SupersededBy).or(atBlock(u.Block)),
			field("units").item(i).field("temporal.superseded_by"),
			"the superseded_by chain from unit %q leads back to itself", u.ID.Value())
	}
	c.unit = ""
}

// The one rule for a date or a time in a manifest is the rule of package
// temporal: a date written YYYY-MM-DD, or an RFC 3339 datetime with an
// offset. Nothing else is read as a time: no datetime without a zone, no
// lower-case t, no missing seconds.
const momentForms = "a date (YYYY-MM-DD) or an RFC 3339 datetime with an offset, such as 2026-06-01T12:00:00Z"

// moment warns when a set field that records a time cannot be read.
func (c *checker) moment(o manifest.Opt[string], path loc) {
	if value, ok := o.Get(); ok {
		if _, err := temporal.ParseBound(value); err != nil {
			c.warnf(diag.InvalidDate, at(o), path, "%q is not %s", value, momentForms)
		}
	}
}

// bound warns when an end of a validity window cannot be read. Such a
// window is never active: the value is not ignored, because ignoring it
// would leave the window open at that end.
func (c *checker) bound(o manifest.Opt[string], path loc) {
	if value, ok := o.Get(); ok {
		if _, err := temporal.ParseBound(value); err != nil {
			c.warnf(diag.InvalidDate, at(o), path,
				"%q is not %s; a window with an end that cannot be read is never active", value, momentForms)
		}
	}
}

// window applies the two warnings on a validity window: an empty window and
// a window that has ended with no successor named. An end that cannot be
// read was reported by bound, or by the reader when its type is wrong; the
// window is then never active and neither warning adds to that.
func (c *checker) window(from, until manifest.Opt[string], hasSuccessor bool, here pos, path loc) {
	if until.IsAbsent() {
		return
	}
	// The fields go to temporal as fields, not as their text. An end
	// written as "" is then an end that cannot be read; as text it would
	// be an end that was not written, and the window would be judged as
	// open there.
	w, err := temporal.ParseWindow(from, until)
	if err != nil {
		return
	}
	if w.Empty() {
		c.warnf(diag.TemporalWindowEmpty, at(until).or(here), path.field("valid_until"),
			"valid_until %s is earlier than valid_from %s; the window is empty", until.Value(), from.Value())
	}
	if hasSuccessor {
		return
	}
	// Instant refuses the zero time, which is an option that was not set,
	// and a time outside the years a date can be written in, which would
	// compare as earlier than every valid_until.
	now := temporal.Instant(c.opts.Now)
	if !now.Valid() {
		c.expiryNotChecked = true
		return
	}
	if w.Until.Last().Before(now.First()) {
		c.warnf(diag.TemporalExpired, at(until).or(here), path.field("valid_until"),
			"valid_until %s is in the past and no superseded_by is set", until.Value())
	}
}

// reportRulesNotRun says which rules did not run for want of an option, so
// that a caller who forgot the option does not read silence as a pass.
func reportRulesNotRun(c *checker) {
	if c.expiryNotChecked {
		reason := "no evaluation time was given"
		if !c.opts.Now.IsZero() {
			reason = "the evaluation time is outside the years 0000 to 9999"
		}
		c.infof(diag.TemporalExpiryNotChecked, atBlock(c.m.Block), field("temporal"),
			"the manifest has a valid_until with no successor, and the rule for an expired window did not run: %s", reason)
	}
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
		c.discoveryValues(root, field("discovery"))
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		path = path.field("discovery")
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
				c.errorf(diag.RumoredConfidenceCeiling, at(d.VerificationStatus).or(here), path.field("confidence"),
					"a rumored unit must declare a confidence below 0.5; none is declared")
			} else if confidence >= 0.5 {
				c.errorf(diag.RumoredConfidenceCeiling, at(d.Confidence).or(here), path.field("confidence"),
					"a rumored unit must declare a confidence below 0.5, got %v", confidence)
			}
		case "declared":
			if hasConfidence && (confidence < 0.5 || confidence >= 0.8) {
				c.warnf(diag.ConfidenceOutsideBand, at(d.Confidence).or(here), path.field("confidence"),
					"a declared unit should have a confidence from 0.5 up to 0.8, got %v", confidence)
			}
		case "verified":
			if hasConfidence && confidence < 0.8 {
				c.warnf(diag.ConfidenceOutsideBand, at(d.Confidence).or(here), path.field("confidence"),
					"a verified unit should have a confidence of 0.8 or more, got %v", confidence)
			}
			if !d.VerifiedBy.IsSet() {
				c.warnf(diag.VerifiedWithoutVerifiedBy, at(d.VerificationStatus).or(here), path.field("verified_by"),
					"the unit is verified but verified_by does not say by whom")
			}
		}
		if d.VerifiedAt.IsSet() && (status == "rumored" || status == "declared" || status == "observed") {
			c.warnf(diag.VerifiedAtUnexpected, at(d.VerifiedAt).or(here), path.field("verified_at"),
				"verified_at is set but the verification_status is %s", status)
		}
		if target, ok := d.ContradictedBy.Get(); ok && !c.hasUnit(target) &&
			!c.maybeIncluded(target, at(d.ContradictedBy).or(here), path.field("contradicted_by")) {
			c.warnf(diag.DanglingReference, at(d.ContradictedBy).or(here), path.field("contradicted_by"),
				"contradicted_by names the unknown unit %q", target)
		}
	})
}

// discoveryValues checks the values of one written discovery block.
func (c *checker) discoveryValues(d manifest.Discovery, path loc) {
	c.oneOf(d.VerificationStatus, verificationStatuses, diag.UnknownVerificationStatus, path.field("verification_status"))
	c.oneOf(d.Source, discoverySources, diag.UnknownDiscoverySource, path.field("source"))
	c.moment(d.ObservedAt, path.field("observed_at"))
	c.moment(d.VerifiedAt, path.field("verified_at"))
	if confidence, ok := d.Confidence.Get(); ok && (confidence < 0 || confidence > 1) {
		c.warnf(diag.ConfidenceOutOfRange, at(d.Confidence), path.field("confidence"),
			"confidence %v is outside the range 0.0 to 1.0", confidence)
	}
}

// checkAccess applies the rules for access, sensitivity, visibility and
// authority (SPEC §4.11, §4.12, §4.16, §4.17).
func checkAccess(c *checker) {
	if visibility, ok := c.m.Visibility.Get(); ok {
		c.visibility(visibility, field("visibility"))
	}
	if authority, ok := c.m.Authority.Get(); ok {
		c.authority(authority, field("authority"))
	}

	gated := false
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		c.oneOf(u.Access, accessLevels, diag.UnknownAccess, path.field("access"))
		c.oneOf(u.Sensitivity, sensitivities, diag.UnknownSensitivity, path.field("sensitivity"))
		// An unknown access level is read as restricted, so it needs an
		// auth block like any other level that is not public.
		access := u.EffectiveAccess()
		if auth, ok := u.Auth.Get(); ok && access != manifest.AccessPublic {
			// The unit's own block overrides the root block for it (SPEC §3.3).
			c.onlyNone(auth, atBlock(u.Block), path.field("auth.methods"), "the unit needs authentication, but")
		} else if access != manifest.AccessPublic {
			gated = true
		}
		if u.AuthScope.IsSet() && access != manifest.AccessRestricted {
			c.warnf(diag.AuthScopeWithoutRestricted, at(u.AuthScope), path.field("auth_scope"),
				"auth_scope has no meaning unless access is restricted; access is %s", access)
		}
		if visibility, ok := u.Visibility.Get(); ok {
			c.visibility(visibility, path.field("visibility"))
		}
		if authority, ok := u.Authority.Get(); ok {
			c.authority(authority, path.field("authority"))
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
		c.warnf(diag.AuthBlockMissing, root, field("auth"),
			"units with access authenticated or restricted exist, but the manifest declares no auth block")
		return
	}
	c.onlyNone(auth, root, field("auth.methods"), "units with access authenticated or restricted exist, but")
}

// onlyNone warns about an auth block that says how to authenticate and names
// no way to do it, where content needs authentication.
func (c *checker) onlyNone(auth manifest.Auth, block pos, methodsLoc loc, what ownText) {
	methods := auth.Methods.Value()
	for _, method := range methods {
		if method.Type.Value() != "none" {
			return
		}
	}
	if len(methods) > 0 {
		c.warnf(diag.AuthOnlyNone, at(auth.Methods).or(block), methodsLoc, `%s the only auth method is "none"`, what)
	}
}

func (c *checker) visibility(v manifest.Visibility, path loc) {
	c.oneOf(v.Default, sensitivities, diag.UnknownSensitivity, path.field("default"))
	for j, condition := range v.Conditions.Value() {
		conditionPath := path.field("conditions").item(j)
		if !condition.When.IsSet() || !condition.Then.IsSet() {
			c.warnf(diag.VisibilityConditionIncomplete, atBlock(condition.Block), conditionPath,
				"a visibility condition needs both when and then")
		}
		if then, ok := condition.Then.Get(); ok {
			c.oneOf(then.Sensitivity, sensitivities, diag.UnknownSensitivity, conditionPath.field("then.sensitivity"))
			if authority, ok := then.Authority.Get(); ok {
				c.authority(authority, conditionPath.field("then.authority"))
			}
		}
	}
}

// authority warns about a permission value outside the vocabulary, on the
// five actions of the specification and on custom actions alike. A consumer
// treats such a value as denied.
func (c *checker) authority(a manifest.Authority, path loc) {
	for _, action := range []struct {
		name  string
		value manifest.Opt[string]
	}{
		{"read", a.Read}, {"summarize", a.Summarize}, {"modify", a.Modify},
		{"share_externally", a.ShareExternally}, {"execute", a.Execute},
	} {
		c.oneOf(action.value, permissions, diag.UnknownAuthorityValue, path.field(action.name))
	}
	// The custom actions are the unknown fields of the block, which the
	// model keeps in a map; they are reported in the order of their names.
	names := make([]string, 0, len(a.Extra))
	for name := range a.Extra {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if c.full(diag.SeverityWarning) {
			break
		}
		node := a.Extra[name]
		if !contains(permissions, node.Text) {
			c.warnf(diag.UnknownAuthorityValue, pos{node.Line, node.Column}, path.field(diag.Clip(name, diag.MaxValueLength/2)),
				"unknown value for the action %q; known values are %s", name, list(permissions))
		}
	}
}
