# 21. Three characters that break a line in YAML 1.1 only

| | |
|---|---|
| Register ids | V11 (adds to P1) |
| Priority | None given in the register (adds to P1, priority 1) |
| Sections of SPEC.md | §2; §7 |
| Breaks a valid manifest | Yes: a manifest that contains U+0085, U+2028 or U+2029 anywhere |
| Breaks an implementation | Small: one scan of the bytes before the YAML loader runs |
| Adoption | Minor version |

## 1. Summary

YAML 1.1 treats three characters as line breaks that YAML 1.2 does not: U+0085 (next line), U+2028 (line
separator) and U+2029 (paragraph separator). The specification requires YAML 1.2, and many loaders in use scan by
the 1.1 rule. A file that contains one of the three is then two different manifests, and one signature covers
both. This proposal forbids the three characters in a manifest.

## 2. Problem

`SPEC.md:135`

```text
KCP manifests MUST be valid YAML 1.2. The file MUST be UTF-8 encoded without a BOM.
```

YAML 1.2 has two line break characters, line feed and carriage return (YAML 1.2.2 §5.4). YAML 1.1 has five: the
same two and the three above. A loader built on a 1.1 scanner ends a line, and so a comment, at each of the
three; a 1.2 loader does not.

Measured with the YAML parser this implementation uses, which has a 1.1 scanner
(`docs/findings-inbox/core-read.md`, N11): the text `a: 1`, then a line with `# c`, U+0085 and `b: 2`, reads as
the two keys `a` and `b`. A 1.2 loader reads the key `a` and a comment.

So a unit written like this, with U+2028 where the marker stands:

```yaml
  - id: payroll
    path: payroll.md
    # internal only<U+2028>    access: restricted
```

is a restricted unit to one consumer and a public unit to another. Both read the same bytes, so a signature is
valid for both readings. The character is invisible in most editors and in a review of a diff.

Nothing in the text decides which reading is right beyond "YAML 1.2", and a consumer cannot tell which scanner
the author's tools used.

## 3. Proposed text

### Change A. §2

Insert after `SPEC.md:135`:

```text
A manifest MUST NOT contain U+0085 (next line), U+2028 (line separator) or U+2029 (paragraph
separator), anywhere in the file: not in a comment and not in a quoted scalar. YAML 1.1
parsers read these characters as line breaks and YAML 1.2 parsers do not, so a file that
contains one has two readings. A parser MUST reject it. A scalar that needs one of the three
characters writes it as an escape in a double-quoted scalar (`"\N"`, `"\L"`, `"\P"`).
```

### Change B. §7

Add to the list at `SPEC.md:3695-3704` ("The following conditions MUST cause the parser to reject the manifest"):

```text
- The file contains U+0085, U+2028 or U+2029 (§2)
```

## 4. Conformance

- **Upstream fixtures.** None contains one of the three characters; none changes verdict. None of upstream's 26
  manifests contains one.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/fixtures/yaml/`:

  | Pair | Character | Expected |
  |---|---|---|
  | `rejected-line-break-nel` | U+0085 in a comment, followed by `access: restricted` | parse error |
  | `rejected-line-break-ls` | U+2028, the same place | parse error |
  | `rejected-line-break-ps` | U+2029, the same place | parse error |

- **Needed.** One of the three inside a double-quoted scalar (rejected), and the escape `"\L"` (valid).

## 5. Compatibility

- **Manifests that become invalid.** A manifest with one of the three characters. None is known. A text copied
  from a word processor or a web page can carry U+2028; such a manifest is ambiguous today.
- **Parser.** The check runs on the decoded text before the YAML loader, so it does not depend on the loader. It
  is the same for a loader of either YAML version.
- **Validator, bridge.** No change beyond the parser.
- **Signer and verifier.** No change. A signature is over the bytes; this rule removes a file that verifies and
  reads two ways.
- **Migration.** Remove the character, or write it as an escape.

## 6. Alternatives considered

- **Say that the YAML 1.2 reading is the right one, and accept the file.** Not chosen. A consumer whose loader
  has a 1.1 scanner cannot produce the 1.2 reading without replacing the scanner, and cannot know that it should
  try. A rule that every loader can apply before it parses is the only one that makes all consumers agree.
- **Forbid the three only outside quoted scalars.** Not chosen. Telling a quoted scalar from a comment needs the
  scanner whose behaviour is in question.
- **A validator warning.** Not chosen. The harm is to the consumer of a signed file, who runs no validator
  (rule R3).
- **Forbid every character outside the printable set of YAML 1.2.** Not proposed: the three are the ones where
  the two versions differ on structure.

## 7. Open questions

1. Is U+FEFF inside the file (not at the start) to be refused too? YAML 1.2 allows it inside a document. This
   proposal does not cover it; a byte order mark at the start is covered by proposal 05 (Change E).
2. Should the envelope (`<manifest>.sig`) get the same rule? It is JSON, where the three are not line breaks, so
   this proposal leaves it alone.
