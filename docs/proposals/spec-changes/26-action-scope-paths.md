# 26. `action_scope` paths: the form of a path and the pattern language

| | |
|---|---|
| Register ids | GA-5, GA-7, GA-8 (add to G1 and G3) |
| Priority | None given in the register (adds to G3, priority 2) |
| Sections of SPEC.md | §4.3a (`action_scope`, `deny`); the JSON Schema |
| Breaks a valid manifest | No manifest becomes invalid. An entry that is not in the accepted form gets a warning and matches nothing |
| Breaks an implementation | Yes, for a checker that hands a pattern to a glob library or normalises a path before it matches |
| Adoption | Minor version |

## 1. Summary

`action_scope.paths` and `deny.paths` hold patterns that a checker matches against the path an agent wants to
read or write. The whole pattern language is one sentence, and nothing defines the form of the path or of an
entry. Read as written, `schema/**` matches `schema/../etc/passwd`, and `secrets/**` does not match
`/secrets/key`. This proposal defines one accepted form for a path and for an entry, states the pattern language
in full, names the base directory, and says what a runtime must do about the equivalences a checker cannot see
(letter case, Unicode normal form, links).

## 2. Problem

`SPEC.md:1870-1875`

```text
**Path entries in `deny.paths` are patterns, and matching MUST be structural, not literal.**
A requested path is denied when any `deny.paths` entry matches it under the allowlist's glob
semantics: `**` matches across segment boundaries, `*` within a single segment, every other
character literally. An implementation that compares path tokens for string equality only
does not enforce this subsection — the `schema/secrets/**` carve-out above would never fire,
because no requested path is ever the literal string `schema/secrets/**`.
```

The field tables add only "globs permitted":

`SPEC.md:1803`

```text
| `paths` | array of string | File-system paths (globs permitted) the procedure may read or write. |
```

`SPEC.md:1851`

```text
| `deny.paths` | array of string | Paths (globs permitted) the skill MUST NOT read or write, even if allowlisted. |
```

**A. The form of a path is not defined.** The rule compares text. A deny entry `secrets/**` does not match any
of these, and each names a file under `secrets/` to some reader (`docs/findings-inbox/governance.md`, GA-5):

| Requested path | Why a reader resolves it into `secrets/` |
|---|---|
| `/secrets/key` | the same file as the relative path, from the same base |
| `./secrets/key`, `public/../secrets/key` | dot segments |
| `secrets//key` | a file system reads `//` as `/` |
| `secrets\key` | a separator on Windows |
| `%73ecrets/key` | percent-decoding |
| `C:/secrets/key` | a drive letter in front of an absolute path |

In the other direction, an allow entry `schema/**` matches `schema/../etc/passwd`. The JSON Schema forbids a
leading `/` in a unit's `path` and puts no constraint on the items of `action_scope.paths` or `deny.paths`.
Every example in the text is a relative path with no leading `/` (`SPEC.md:1816`, `SPEC.md:1894`,
`SPEC.md:2162`).

**B. The pattern language is one sentence, and it is not the language of any glob library.** Read literally
(`docs/findings-inbox/governance.md`, GA-7):

1. `a/**/b` does not match `a/b`, and `**/x.md` does not match `x.md`: the literal `/` needs a `/`.
2. `schema/**` does not match `schema`.
3. `**` need not fill a segment: `a**b` matches `a/b`.
4. `?`, `[`, `{` and `\` are ordinary characters. A literal `*` cannot be written.

gitignore, bash globstar, minimatch and Java's `PathMatcher` each differ from this on at least one point, and on
points 1 and 4 a library matches more than the sentence does. For an allow entry that is the permissive
direction. The sentence does not say whether a pattern must match the whole path or a part of it.

**C. The base directory, letter case, Unicode form and links are not stated.** The table says "File-system
paths". A relative entry is relative to something; the text does not say to what. `Secrets/key` is the same file
as `secrets/key` on a volume that folds case and a different file on one that does not. The same holds for a
name in NFC and NFD, and for a link whose target is under `secrets/`
(`docs/findings-inbox/governance.md`, GA-8). A checker reads text and cannot know the volume.

## 3. Proposed text

### Change A. The form of a path and of an entry

Insert in §4.3a, before `SPEC.md:1870`:

```text
**The form of a path.** A path in `action_scope.paths`, in `deny.paths`, and a path a checker
is asked about, is relative to the manifest's directory (§4.3) and uses `/` as the only
separator. A checker MUST refuse, without matching it, a requested path that:

- is empty;
- starts with `/`;
- has an empty segment (`a//b`) or ends with `/`;
- has a segment that is `.` or `..`;
- contains a backslash or a NUL byte;
- contains a percent-encoded octet (`%` and two hexadecimal digits);
- has a `:` in its first segment.

A checker MUST NOT normalise a path in order to match it. A path in a refused form is denied,
whatever the lists say.

An entry of `paths` or `deny.paths` in a refused form can match no accepted path. A validator
SHOULD report it. A checker that finds such an entry in a list MUST deny every path attempt
that is adjudicated against that list: an entry that cannot match is a prohibition, or a
bound, that the author wrote and that would not be enforced. (In an entry a `:` in the first
segment is allowed after `**`, which can place it in a later segment of the path.)
```

The same constraint goes into the JSON Schema for the items of `action_scope.paths` and `deny.paths`, as a
pattern, the way the schema constrains a unit's `path`.

### Change B. The pattern language

**Before** (`SPEC.md:1870-1875`):

```text
**Path entries in `deny.paths` are patterns, and matching MUST be structural, not literal.**
A requested path is denied when any `deny.paths` entry matches it under the allowlist's glob
semantics: `**` matches across segment boundaries, `*` within a single segment, every other
character literally. An implementation that compares path tokens for string equality only
does not enforce this subsection — the `schema/secrets/**` carve-out above would never fire,
because no requested path is ever the literal string `schema/secrets/**`.
```

**After:**

```text
**Path entries are patterns, and matching MUST be structural, not literal.** The same
language holds for `action_scope.paths` and for `deny.paths`. A pattern matches a path when
it matches the **whole** path under these rules, and no others:

- `**` matches any run of characters, `/` included. The run may be empty.
- `*` matches any run of characters that contains no `/`. The run may be empty.
- Every other character matches itself. `?`, `[`, `]`, `{`, `}` and `\` are ordinary
  characters. There is no escape: a literal `*` cannot be written.

Matching is on bytes and is case-sensitive. So `schema/**` matches `schema/a/b.json` and does
not match `schema`; `a/**/b` matches `a/x/b` and does not match `a/b`; `**/x.md` does not
match `x.md`; `*.md` does not match `docs/x.md`.

An implementation MUST NOT hand a pattern to a glob library whose language differs from this
one. An implementation that compares path tokens for string equality only does not enforce
this subsection — the `schema/secrets/**` carve-out above would never fire, because no
requested path is ever the literal string `schema/secrets/**`.

A checker MUST match in time bounded by the product of the lengths of the pattern and the
path, and MAY refuse a pattern or a path above a length it documents. A refusal is a denial.
```

### Change C. What a checker cannot see

Insert after the text of Change B:

```text
**Equivalent names.** Whether two accepted paths name one file is a property of the volume,
not of the text: letter case, Unicode normal form, a symbolic link, and names a platform
treats as equal. A checker does not decide these. An implementation that enacts (§14.1) MUST,
before it asks:

- resolve the requested path to the file it will open, symbolic links included, and express
  it relative to the manifest's directory; a path that leaves that directory is denied;
- on a volume that folds letter case or Unicode normal form, compare the path with every
  `deny.paths` entry under that folding.

An implementation that cannot do this for a path MUST deny it.
```

## 4. Conformance

- **Upstream fixtures and vectors.** The upstream suite has one case of path matching, the event fixture
  `conformance/upstream/fixtures/observability/prohibited-attempt.json`; the proposed vectors
  `upstream-prohibited-attempt` and `upstream-prohibited-attempt-event` reproduce it and agree. Nothing upstream
  changes.
- **Proposed vectors that pin the new text**, in `conformance/proposed/vectors/governance/action-scope.json`
  (47 `match` vectors and 53 `decisions`):

  | Change | Vectors |
  |---|---|
  | A, a requested path | `traversal-out-of-an-allowed-region`, `traversal-around-a-deny`, `empty-segment-around-a-deny`, `dot-segment-around-a-deny`, `backslash-around-a-deny`, `trailing-slash`, `leading-slash-around-a-deny`, `leading-slash-without-a-deny`, `lone-slash`, `percent-encoding-around-a-deny`, `percent-encoded-separator-around-a-deny`, `drive-letter-around-a-deny`, `url-scheme-around-a-deny`, `nul-byte-around-a-deny` |
  | A, an entry | `deny-entry-with-a-leading-slash`, `deny-entry-with-a-leading-slash-refuses-every-path`, `allow-entry-with-a-leading-slash`, `deny-entry-with-a-trailing-slash`, `inline-step-deny-entry-with-a-leading-slash`, `path-entry-form-does-not-touch-tools`, `colon-after-the-first-segment`, `colon-after-doublestar-in-an-entry`, `percent-sign-that-encodes-nothing` |
  | B | all 47 `match` vectors; among them `doublestar-slash-needs-a-slash`, `inner-doublestar-zero`, `doublestar-needs-its-slash`, `doublestar-inside-segment`, `question-mark-is-literal`, `bracket-is-literal`, `brace-is-literal`, `backslash-does-not-escape`, `whole-path-not-a-suffix`, `case-sensitive` |
  | C, the gap as it stands | `path-case-is-not-folded`, `path-unicode-form-is-not-folded` (both *allowed* by the checker; the runtime rule of Change C is what closes them) |

- **Needed.** A runtime harness for Change C: a link under an allowed directory that points into a denied one,
  and a volume that folds case. A vector cannot carry a file system.

## 5. Compatibility

- **Manifests.** None becomes invalid. An entry with a leading `/`, a trailing `/` or a dot segment gets a
  warning and, in a checker, denies every path attempt against its list. No example in the text and no upstream
  fixture has such an entry.
- **Checker.** A checker built on a glob library changes its matcher. The differences are listed under B; four
  of the proposed vectors flip if upstream means gitignore semantics (`doublestar-slash-needs-a-slash`,
  `inner-doublestar-zero`, `doublestar-needs-its-slash`, `doublestar-inside-segment`).
- **Runtime.** Gains the duty of Change C. Proposal 03 lists it among the requirements a static tool cannot
  check.
- **Parser, validator.** A validator gains one warning. `action_scope` stays an opaque passthrough for a parser
  (`SPEC.md:1854-1855`).
- **Migration.** An author who wrote `a/**/b` and meant "also `a/b`" adds the second entry.

## 6. Alternatives considered

- **Adopt gitignore semantics.** A real option, and the one most authors expect. Not chosen here because the
  sentence at `SPEC.md:1872-1873` says something else, and gitignore has rules (a leading `/`, a trailing `/`,
  negation, a pattern without a slash matching at any depth) that would all need a decision. If the maintainer
  wants it, the sentence must name it and the four vectors above flip.
- **Normalise the path, then match** (remove dot segments, decode percent-encoding, fold separators). Not
  chosen. Each normalisation is a second rule that two checkers can apply differently, and a path that needs
  decoding to be judged has two readings. Refusing every spelling but one needs no such rule
  (register GA-5).
- **Accept one leading `/`.** This implementation did at first. It was a way around every relative deny entry
  (vector `leading-slash-around-a-deny`).
- **Fold letter case in the checker.** Not chosen: refusing or folding upper case is wrong on a volume that
  does not fold, and whether a volume folds can differ per directory. Only the runtime knows.
- **Refuse a malformed entry and keep matching the others.** Not chosen for a deny list: the entry is a
  prohibition the author wrote, and dropping it widens what is allowed (rule R3).

## 7. Open questions

1. Literal reading or gitignore semantics? This is the first question for the maintainer; Change B is written
   for the literal reading because that is what the text says.
2. The percent rule refuses a file whose name really contains `%41`, and the colon rule a first directory whose
   name contains `:`. Both err to refusal. Is that acceptable?
3. Wildcards in `tools` and `capabilities`. The words "globs permitted" stand in the `paths` rows only, and the test for
   the other two is "a token present in the relevant `deny` list" (`SPEC.md:1858-1859`). This implementation
   compares exact strings, so `deny.tools: ["git*"]` does not refuse `git-push` (register GA-6). Should the text
   say "exact", and should a validator warn about a `*` there?
4. Proposal 08 defines the form of a unit `path` and allows a `..` segment that stays inside the directory.
   Change A refuses every `..`. Should the two forms be one? A unit `path` names a file; a scope entry is
   matched as text, which is why this proposal is stricter.
5. Which of the several paths of an action does a runtime pass: the path as the agent wrote it, or the resolved
   one? Change C says the resolved one. Should the checker be given both, so that a refused spelling is
   reported as written?
