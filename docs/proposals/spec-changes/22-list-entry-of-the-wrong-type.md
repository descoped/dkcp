# 22. A list entry of the wrong type

| | |
|---|---|
| Register ids | V13 (adds to P1) |
| Priority | None given in the register (adds to P1, priority 1) |
| Sections of SPEC.md | §2.1; §4.3b (`deny`); §3.13; §3.12 (`serving`); §7 |
| Breaks a valid manifest | Yes: a manifest with a non-mapping entry in a list of mappings, or a non-string entry in a list that denies or limits |
| Breaks an implementation | Small: a parser keeps count of the entries it could not read |
| Adoption | Minor version |

## 1. Summary

§2.1 says what a value of the wrong type in a boolean field is: undeclared. Proposal 05 extends that to every
field. Neither says what an entry of a list is when the entry has the wrong type: a string where a unit belongs,
a mapping in a list of tool names. A parser that drops the entry leaves a valid manifest, and for a list that
denies or limits the manifest then permits more than its author wrote. This proposal makes such an entry a
validation error.

## 2. Problem

`SPEC.md:150-151`

```text
- A parser MUST treat a non-boolean value in a boolean field as **undeclared**, so the
  unit falls back to that field's documented default. It MUST NOT coerce it.
```

That rule is about a field. For a list the text has one sentence, and only for one list:

`SPEC.md:2143`

```text
- A validator MUST error on a malformed playbook `deny`; the §4.3a empty-deny lint applies.
```

"Malformed" is not defined. Five cases, each a valid manifest when the entry is dropped silently
(`docs/findings-inbox/core-read.md`, N13):

| Written | Read with the entry dropped |
|---|---|
| `units: [just-text, {id: a, ...}]` | one unit; the author wrote two entries |
| `steps: [oops, {id: s, uses: sk}]` | a playbook that runs without a step its author wrote |
| `grant_ceiling: {sources: [org-policy]}` | a ceiling computed from fewer sources, so a wider grant |
| `deny: {tools: [git, {name: shell}]}` | a deny list that denies `git` only |
| `serving: {manifest: [[https://x]]}` | a list that is present and empty |

The last case is the opposite of a harmless recovery, because the text gives a present and empty list a meaning:

`SPEC.md:1318-1322`

```text
but empty** list (`manifest: []`) is still an assertion — the exhaustive-empty set — meaning "no URL
of this class is authoritative", so under §"Verifier behaviour" every HTTP(S) retrieval of that
class demotes. A verifier MUST distinguish an absent list (no assertion) from a present-empty list
(exhaustive-empty assertion); conflating them reopens T11. Every entry MUST be HTTPS — an `http://`
entry is a manifest validation error (§7).
```

For three of the lists the text already makes an empty entry an error: a unit with no `id`
(`SPEC.md:3701`), a step with neither `uses` nor `action` (`SPEC.md:1984`: "Either `uses` or `action` MUST be
present."), and a `serving` entry that is not HTTPS (`SPEC.md:1321-1322`). An entry of the wrong type declares
less than an empty entry of the right type, and has no stated consequence.

`SPEC.md:2143` covers a playbook's `deny` only. A skill's `deny` narrows what the skill may do in the same way
(`SPEC.md:1850-1852`), and a deny list read one entry short is wider.

## 3. Proposed text

### Change A. §2.1

Add to §2.1, after the rules for a value of the wrong type (`SPEC.md:150-151`, or the text proposal 05 puts
there):

```text
**List entries.** The rule for a value of the wrong type is about a field. An entry of a list
is different: dropping it changes what the list says.

- An entry that is not a mapping, in a list of mappings (`units`, `relationships`,
  `manifests`, `steps`, `task_types`, `agents`, `grant_ceiling.sources`), is a validation
  error. It is at least what an empty mapping in the same place would be.
- An entry that is not a string, in a list of strings that denies or limits (`deny.tools`,
  `deny.paths`, `deny.capabilities`, `grant_ceiling.mandatory_sources`, a charter's
  `scope.never`, `indexing.deny`, `serving.manifest`, `serving.envelope`,
  `requires_capabilities`), is a validation error. A parser MUST NOT apply such a list
  without the entry: the list as read would permit more than the list as written.
- An entry that is not a string, in a list of strings that describes (`triggers`, `not_for`,
  `audience`, `tags`), is left out, and a validator SHOULD warn.

A value of the wrong type in place of a whole list that denies or limits, or in place of the
block that holds it (`deny`, `grant_ceiling`, `serving`, `composition`, the `integrity` of an
include), is a validation error too. It says less than a list with one bad entry.

A parser MUST report each entry it leaves out, with the list and the position.
```

### Change B. `deny` on every kind

**Before** (`SPEC.md:2143`):

```text
- A validator MUST error on a malformed playbook `deny`; the §4.3a empty-deny lint applies.
```

**After:**

```text
- A validator MUST error on a malformed `deny`, on a playbook and on any other unit. A `deny`
  is malformed when it is not a mapping, when `tools`, `paths` or `capabilities` is not a
  list, or when an entry is not a string (§2.1). The §4.3a empty-deny lint applies.
```

### Change C. §7

Add to the list at `SPEC.md:3695-3704`:

```text
- An entry of the wrong type in a list of mappings, or in a list that denies or limits (§2.1)
```

## 4. Conformance

- **Upstream fixtures.** None has a list entry of the wrong type in these lists; none changes verdict.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/fixtures/list-entries/`:

  | Pair | Entry | Expected |
  |---|---|---|
  | `unit-not-a-mapping` | a string in `units` | invalid |
  | `step-not-a-mapping` | a string in `steps` | invalid |
  | `manifest-ref-not-a-mapping` | a bare URL in `manifests` | invalid |
  | `grant-source-not-a-mapping` | a string in `grant_ceiling.sources` | invalid |
  | `serving-entry-not-text` | a list in `serving.manifest` | invalid |
  | `playbook-deny-entry-not-text` | a mapping in a playbook's `deny.tools` | invalid |
  | `grant-ceiling-not-a-mapping` | text in place of `grant_ceiling` | invalid |
  | `mandatory-sources-not-a-list` | text in place of `grant_ceiling.mandatory_sources` | invalid |
  | `serving-not-a-list` | one URL in place of `serving.manifest` | invalid |
  | `excludes-not-a-list` | a mapping in place of `composition.excludes` | invalid |
  | `include-pin-not-a-mapping` | text in place of the `manifest_hash` of an include | invalid |

- **Needed.** A non-string entry in the `deny` of a skill; in `mandatory_sources`; in `indexing.deny`; in
  `relationships`, `task_types` and `agents`; a non-string entry in `triggers` (valid, with a warning).

## 5. Compatibility

- **Manifests that become invalid.** A manifest with such an entry. None of upstream's 26 manifests has one.
  Every one of them is a mistake of the author today: the entry carries no information a consumer can use.
- **Parser.** Reports the entries it left out. A parser that builds a typed model already has to skip them; it
  now counts them.
- **Validator.** One new error. This implementation reports `list_entry_malformed` for a list of mappings, for a whole value of the wrong type and
  for `mandatory_sources` and `scope.never`, `serving_not_https` for `serving`, `playbook_deny_malformed` for a
  playbook's `deny` and `deny_malformed` for the `deny` of any other unit.
- **Bridge and checker.** A consumer that does not validate MUST NOT apply a deny or limiting list that lost an
  entry. The simplest conforming behaviour is to refuse the unit.
- **Migration.** Correct the entry.

## 6. Alternatives considered

- **Treat the entry as undeclared and drop it**, as §2.1 does for a field. Not chosen for a list that denies or
  limits: a field falls back to a documented default, and a list has no default for one entry. The list becomes
  shorter, and a shorter deny list is a wider grant (rule R3).
- **Reject at parse.** Not chosen as the wording. The text has the precedent of a validation error for the two
  nearest cases (`SPEC.md:2143`, `SPEC.md:1321-1322`). Change C puts the condition in the list of §7 so that a
  parser that validates rejects.
- **An error for every list, the describing ones too.** Not chosen: a number in `tags` harms nobody, and
  proposal 05 already drops a scalar of the wrong type with a warning.

## 7. Open questions

1. `relationships`: an entry that is not a mapping is listed as an error here. Register V8 proposes a warning
   for a relationship that lacks a REQUIRED field (the entry is unusable, the manifest stays valid). Should the
   two be the same severity? See proposal 23.
2. Is `requires_capabilities` a list that limits? It is in the list above because a unit read with fewer
   requirements is offered to an agent that lacks one.

Settled: a scalar where a list belongs (`deny: {tools: git}`, `mandatory_sources: org-policy`). Proposal 05 says that a
scalar in a list field is not a list of one, so the list would be undeclared. Every list that denies or limits follows
Change B in this case, and so does the block that holds it: the value is an error.
