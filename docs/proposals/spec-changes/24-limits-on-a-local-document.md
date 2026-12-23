# 24. Limits on a document, counted after alias expansion

| | |
|---|---|
| Register ids | P7, V14 (with X6; rule R4) |
| Priority | 2 |
| Sections of SPEC.md | §2; §14 (denial of service); §3.6 (fetch limits) |
| Breaks a valid manifest | Only one above a ceiling: more than 100,000 units, or more than 1,000,000 nodes after alias expansion |
| Breaks an implementation | Yes: a parser must bound alias expansion and count units |
| Adoption | Minor version |

## 1. Summary

The specification has size and unit limits for remote manifests only, as SHOULD, and one sentence for local
files that names no number. Nothing bounds YAML alias expansion, so a file of a few hundred bytes can stand for
gigabytes. This proposal gives each dimension two numbers: a floor that every implementation MUST accept, and a
ceiling above which every implementation MUST refuse. It states that the limits apply to the document after
alias expansion. Proposal 18 covers the limits of a fetch; this proposal covers the document itself, whether it
is read from a file or fetched.

## 2. Problem

`SPEC.md:3947-3948`

```text
**Denial of service:** Parsers operating in untrusted environments SHOULD impose limits on
manifest size, unit count, and string field lengths to guard against resource exhaustion.
```

That is the only sentence about a local manifest. It is a SHOULD, it applies to "untrusted environments" only,
and it gives no value. The remote limits are these:

`SPEC.md:948-949`

```text
- Remote manifests larger than 1 MB SHOULD be rejected with a warning.
- Remote manifests containing more than 10,000 units SHOULD be rejected with a warning.
```

**No limit is a floor.** A manifest of 10,001 units is valid in all three reference validators, with no warning
(`docs/findings-inbox/interop.md`, P7 and X6). An author cannot know whether a consumer will accept 10,001 units
or refuse 500: the text allows both.

**Alias expansion is not mentioned.** YAML anchors and aliases let a file refer to one node many times, and an
alias can refer to a node that contains aliases. A file with seven levels of nine references each stands for
4,782,969 strings. The interop record shows the three reference parsers differ on it: two accept it, and one
refuses it because of a default of its YAML library, not because of a rule of KCP (same record). A limit on the
size of the file does not bound this.

**A limit on nodes does not bound text, and a limit on text does not bound the model.** Measured in this
implementation (`docs/findings-inbox/core-read.md`, P7 and N14):

- a long scalar behind an anchor is one node however long it is: 100,000 references to a 690 KB scalar pass a
  node limit and stand for 69 GB of text;
- a list of 1,000 empty steps behind an anchor, referenced by 990 units, is a 19 KB file and 98 MB as a typed
  model, because an empty mapping has no text;
- a 1 MiB file of empty units is more than 100,000 units.

So one number is not enough: the dimensions are bytes of input, nodes after expansion, bytes of scalar text
after expansion, nesting depth and units.

## 3. Proposed text

### Change A. §2

Insert after `SPEC.md:135` (after the text of proposal 05, Change E, where that is adopted):

```text
### 2.4 Limits

Anchors and aliases are permitted. Every limit below applies to the document **after alias
expansion**: an alias counts as the node it refers to, each time it is used. An implementation
MUST count the expansion without building it, and MUST reject an alias that refers to a node
that contains it.

| Dimension | Every implementation MUST accept up to | Every implementation MUST refuse above |
|-----------|-----------------------------------------|----------------------------------------|
| Size of the file | 1 048 576 bytes | implementation-defined |
| Nodes after alias expansion | 100 000 | 1 000 000 |
| Bytes of scalar text after alias expansion | the size of the file | four times the implementation's file limit |
| Nesting depth | 32 | 64 |
| Units | 10 000 | 100 000 |

Between the two numbers an implementation MAY accept or refuse, and MUST document its limit.
A manifest that exceeds a limit is rejected (§7) with an error that names the dimension. An
implementation MUST NOT truncate a manifest to fit a limit: a manifest cut short is another
manifest, and a signature does not cover it.

The memory an implementation needs is a multiple of the node limit, not of the file size. An
implementation that builds a typed model SHOULD state that multiple.

A validator MAY limit the number of diagnostics it returns. It MUST keep at least one error
when there is one, so the verdict does not depend on the limit, and MUST say that the list
was cut.
```

### Change B. §7

Add to the list at `SPEC.md:3695-3704`:

```text
- The document exceeds a limit of §2.4, or an alias refers to a node that contains it
```

### Change C. §14

**Before** (`SPEC.md:3947-3948`):

```text
**Denial of service:** Parsers operating in untrusted environments SHOULD impose limits on
manifest size, unit count, and string field lengths to guard against resource exhaustion.
```

**After:**

```text
**Denial of service:** A parser MUST enforce the limits of §2.4 on every manifest, local or
remote, signed or not. A signature says who wrote a manifest, not that it is small.
```

In §3.6 the two lines at `SPEC.md:948-949` become "A remote manifest is subject to the limits of §2.4; a
consumer MUST refuse one larger than 1 048 576 bytes or with more than 10 000 units", which is what proposal 18
(Change B) has in its table.

## 4. Conformance

- **Upstream fixtures.** None is near a limit; none uses an alias. None changes verdict.
- **Proposed fixtures.** None yet. A pair at a limit is a file of a megabyte, which a suite of small text files
  does not carry well.
- **Needed.** Generated cases, with the generator in the suite and the expected verdict beside it:
  - 10,000 units (valid) and 100,001 units (rejected);
  - nine references on each of seven levels, 4,782,969 nodes (rejected, without being expanded);
  - one scalar referenced often enough to pass four times the file limit (rejected);
  - nesting of 32 (valid) and 65 (rejected);
  - an alias inside the node it refers to (rejected);
  - a validator given a manifest with more problems than its diagnostics limit: the verdict is the same as
    without the limit.

  This implementation has these as tests (`document.TestAliasExpansionIsBounded` and its neighbours), not as
  fixtures.

## 5. Compatibility

- **Manifests that become invalid.** Only one above a ceiling. The largest of upstream's 26 manifests is far
  below every floor.
- **Parser.** Counts nodes and scalar bytes through aliases, and units. The interop record shows that none of
  the three reference parsers has a limit of its own today; one inherits a limit of 50 collection aliases from
  its YAML library, and would have to accept a file with more aliases than that and fewer than 100,000 nodes.
- **Validator.** May cap its output under the stated rule.
- **Bridge.** Loads only manifests a parser accepted.
- **Migration.** None for a manifest below the floors.

## 6. Alternatives considered

- **One number per dimension** (a single limit that is both floor and ceiling). Not chosen. It forces every
  implementation to the same memory budget; an embedded consumer and a registry differ by orders of magnitude.
  Two numbers give the author a guarantee (below the floor it loads everywhere) and the consumer a bound.
- **Forbid anchors and aliases.** Not chosen. They are a legitimate way to share a block between units, and
  proposal 05 (Change E) already removes the merge key. Counting the expansion is cheap.
- **Limit the number of aliases** (the limit one YAML library has). Not chosen: 50 aliases of a small node are
  harmless and 20 nested ones are not. The quantity that matters is the size after expansion.
- **Leave limits to the implementation** (RFC 8259 §9 does this for JSON). Not chosen alone: an interoperable
  format also needs the floor (register P7, rule R4).

## 7. Open questions

1. The numbers. The floors are the values the text already suggests for remote manifests (`SPEC.md:948-949`);
   the ceilings are this implementation's defaults. Are 100,000 nodes and depth 32 the right floors?
2. Should the length of one string field be limited? `SPEC.md:3948` names "string field lengths"; proposal 19
   limits the free-text fields in code points and nothing limits the others.
3. Should the limits for hashing a directory unit (files, bytes) be in the same table? RFC-0019 asks in its
   open question 1 (`RFC-0019:419-422`); proposal 16 leaves it open.
4. Is a manifest above a limit "rejected" or "refused by this consumer"? Between floor and ceiling two
   conformant consumers differ, so the error is about the consumer, not the manifest. A separate code for it
   would let a caller tell the two apart.
