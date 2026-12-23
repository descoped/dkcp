# 08. Unit paths: one definition, and rejection at parse

| | |
|---|---|
| Register ids | P6 (with the `local_mirror` point of T6) |
| Priority | 1 |
| Sections of SPEC.md | §4.3; §7; §14 (path traversal); §3.6 (`local_mirror`) |
| Breaks a valid manifest | Yes: a `path` that is a URL, has a drive letter, a backslash, a control character, or percent-encoded structure (a separator or a dot segment) |
| Breaks an implementation | Yes: each reference parser accepts some of these today |
| Adoption | Minor version. The part the fixtures already expect (traversal and absolute paths reject) can go into a patch release |

## 1. Summary

§4.3 says a `path` is relative and uses forward slashes. §14 says a parser must not resolve a path that leaves the
manifest's root directory, and only "SHOULD" reject it. The fixtures expect a parse error. URLs, drive letters,
backslashes, percent-encoding and symbolic links are not mentioned. This proposal defines `path` as a relative
reference in the sense of RFC 3986, lists the forms a parser rejects, and adds the rejection to §7.

## 2. Problem

**§4.3 has two MUSTs and no consequence for breaking them.**

`SPEC.md:1751-1752`

```text
The `path` MUST be a relative path from the manifest file's location to the content file.
Forward slashes MUST be used as path separators regardless of operating system.
```

**§14 forbids resolving, and only recommends rejecting.**

`SPEC.md:3943-3945`

```text
**Path traversal:** Parsers MUST NOT resolve `path` values that traverse outside the manifest's
root directory (i.e. paths containing `..` that escape the root). Such paths SHOULD be rejected
with an error.
```

The term "the manifest's root directory" is not defined anywhere. The list of conditions that reject a manifest
(`SPEC.md:3695-3704`) has no entry for a path.

**The fixtures expect a parse error.** `conformance/upstream/fixtures/edge-cases/invalid-path-traversal` (path
`../../etc/passwd`) and `conformance/upstream/fixtures/edge-cases/invalid-absolute-path` (path `/etc/shadow`) both
expect `"parse_error": true`, with the note "Parser must throw/raise an error during parsing".

**A path is also used as a URL reference.** For a federated result:

`SPEC.md:4120`

```text
[...] Agents MUST resolve the unit path relative to the sub-manifest's base URL when `source_manifest` is non-null. |
```

So the same string must have one meaning as a file path and as a URL reference.

**The reference parsers disagree on the forms the text does not mention.** Run at the tag
(`docs/findings-inbox/interop.md`, P6):

| `path` | TypeScript CLI | Python | Java |
|---|---|---|---|
| `../../etc/passwd` | parse error | parse error | parse error |
| `/etc/shadow` | parse error | parse error | parse error |
| `docs\..\..\secret.md` | parse error | valid | valid |
| `https://example.com/guide.md` | valid | valid | valid |
| `file:///etc/passwd` | valid | valid | valid |
| `C:\Users\guide.md` | valid | valid | valid |
| `docs/%2e%2e/%2e%2e/secret.md` | valid | valid | valid |
| `docs/../guide.md` | valid | valid | valid |

## 3. Proposed text

### Change A. §4.3

**Before** (`SPEC.md:1751-1752`):

```text
The `path` MUST be a relative path from the manifest file's location to the content file.
Forward slashes MUST be used as path separators regardless of operating system.
```

**After:**

```text
The `path` is a relative reference to the content, resolved against the location of the
manifest file. It has the form of a relative-path reference of RFC 3986 §4.2 with no query
and no fragment: no scheme, no authority, and no leading `/`. Forward slashes are the only
path separator, regardless of operating system.

The **manifest's directory** is the directory that contains the manifest file or, for a
manifest fetched from a URL, the URL with its last path segment removed. A `path` is resolved
against it as RFC 3986 §5 defines, so one string names the same content whether the manifest
is read from a file or fetched.

A parser MUST reject a manifest (§7) in which a unit `path`:

- is empty;
- starts with `/`;
- has a `:` in its first segment (a scheme such as `https:` or `file:`, or a drive letter);
- contains a backslash;
- contains a control character (U+0000 to U+001F, or U+007F);
- contains a percent-encoded `/` or `\` (`%2F`, `%5C`), or has a segment that is `.` or
  `..` once its percent-encoded dots (`%2E`) are decoded, in either letter case;
- resolves, after dot segments are removed (RFC 3986 §5.2.4), outside the manifest's
  directory.

A parser MUST NOT decode a path in order to judge it. A path with percent-encoded structure
is rejected as written, also when the decoded path would stay inside the directory
(`a/%2e%2e/b.md`): a path that a reader must decode to judge has two readings. Any other
percent-encoded octet is part of the name.

A `..` segment that stays inside the manifest's directory is allowed: `docs/../guide.md`
names `guide.md`.

An implementation that reads unit content from a file system MUST NOT read a file that is
outside the manifest's directory after symbolic links are resolved. This is a check on the
file that is opened, not on the path string; it fails the unit, not the manifest.
```

### Change B. §7

Add to the list at `SPEC.md:3695-3704` ("The following conditions MUST cause the parser to reject the manifest"):

```text
- A unit `path` that §4.3 rejects
```

### Change C. §14

**Before** (`SPEC.md:3943-3945`):

```text
**Path traversal:** Parsers MUST NOT resolve `path` values that traverse outside the manifest's
root directory (i.e. paths containing `..` that escape the root). Such paths SHOULD be rejected
with an error.
```

**After:**

```text
**Path traversal:** A parser MUST reject a manifest with a unit `path` that resolves outside
the manifest's directory (§4.3). An implementation that reads unit content MUST NOT follow a
symbolic link out of that directory.
```

### Change D. `local_mirror`

**Before** (`SPEC.md:761`):

```text
| `local_mirror` | OPTIONAL | string | Relative path (forward slashes, relative to this manifest) to a local copy of the remote manifest. When present and the file exists, parsers MUST load from that path instead of fetching `url`. |
```

**After:**

```text
| `local_mirror` | OPTIONAL | string | Relative path to a local copy of the remote manifest. It follows the rules of §4.3 and is resolved against this manifest's directory. When present and the file exists, parsers MUST load from that path instead of fetching `url`. |
```

## 4. Conformance

- **Upstream fixtures that already agree.** `edge-cases/invalid-path-traversal` and
  `edge-cases/invalid-absolute-path` (parse errors). No upstream fixture changes verdict.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/fixtures/paths/`:

  | Pair | `path` | Expected |
  |---|---|---|
  | `allowed-inner-dot-dot` | a `..` that stays inside | valid |
  | `rejected-parent` | leaves the directory | parse error |
  | `rejected-inner-escape` | leaves the directory after dot segments are removed | parse error |
  | `rejected-absolute` | starts with `/` | parse error |
  | `rejected-backslash` | has a backslash | parse error |
  | `rejected-url` | a URL | parse error |
  | `rejected-windows-drive` | a drive letter | parse error |
  | `rejected-percent-encoded-dot-segment` | `a/%2e%2e/b.md`, which would stay inside if decoded | parse error (still marked open in the fixture; this implementation now refuses it with `path_percent_encoded`) |

  The symbolic link rule is pinned by vectors in `conformance/proposed/vectors/content-hash/content-hash.json`:
  `unit-path-is-symlink-to-file`, `unit-path-is-symlink-to-directory`, `unit-path-symlink-leaves-root`,
  `unit-path-symlink-absolute`.
- **Cases needed.** An empty `path`; a first segment with a colon that is not a scheme in use
  (`notes:2026/x.md`: rejected; `./notes:2026/x.md`: valid); a `local_mirror` that leaves the directory; a
  percent-encoded separator (`a%2f..%2f..%2fb`, `a%5Cb`); an encoded dot segment in upper case (`%2E%2E`) and
  mixed with a written dot (`.%2e`); a control character; a percent-encoded octet that is not structure
  (`report%20final.md`: valid).

## 5. Compatibility

- **Manifests that become invalid.** A manifest whose unit `path` is a URL, starts with a drive letter, contains a
  backslash or a control character, or has a percent-encoded separator or dot segment. All three reference
  validators accept the URL, drive letter and percent-encoded forms today; the Python and Java parsers also accept
  the backslash form. A search of the upstream manifest and its example manifests in `testdata/corpus/upstream/`
  for these forms found none.
- **Parser.** Each reference parser adds the checks of Change A. The CLI already refuses the backslash form.
- **Validator.** No change beyond the parser.
- **Bridge.** Reads content only inside the manifest's directory, after symbolic links are resolved.
- **Migration.** A unit that pointed at a URL is expressed with federation (§3.6) or left out. A Windows path is
  rewritten with forward slashes.

## 6. Alternatives considered

- **Keep "SHOULD be rejected".** Not chosen. The fixtures already expect a parse error, and all three reference
  parsers give one.
- **Refuse every `..`.** Not chosen. The rule is about where the path resolves, not about the characters. The
  proposed pair `allowed-inner-dot-dot` exists to keep a parser from over-rejecting.
- **Allow a URL in `path`.** Not chosen. The fixture note for `rejected-url` gives the reason: a consumer would
  fetch from a host that the manifest's origin does not cover.
- **Treat a percent-encoded dot segment as RFC 3986 §6.2.2 does, as equivalent to the dot segment.** Not chosen.
  As a file path the segment `%2e%2e` is a directory with that literal name; as a URL reference a server may
  decode it to `..`. One string must not name two targets (`docs/findings-inbox/fixtures.md`, P6).
- **Decode percent-encoding first, then apply the other rules.** Not chosen. This implementation did so at
  first and found the fault (`docs/findings-inbox/core-read.md`, P6): in `a%2f..%2f..%2fb` the encoded separators
  hide directory levels from the depth count, so whether the path leaves the directory depends on whether the
  consumer decodes.
- **Reject the manifest when a unit path is a symbolic link that leaves the directory.** Not chosen: a parser
  that validates a manifest without a file system cannot see a link, so the result would depend on where the
  manifest is parsed. The unit fails when its content is read (`content_escapes_root`); the register (P6) says
  the same.

## 7. Open questions

1. Does `composition.includes[].source` ("Relative path or URL", `SPEC.md:1243`) follow the same rule when it is
   a relative path? A shared base manifest in a sibling directory (`../base/knowledge.yaml`) would be rejected.
2. Is a trailing slash significant (`docs/` against `docs`)? Proposal 16 proposes that the type of the file
   system entry decides, for content hashes.
3. Change A says the form has no query and no fragment, and the list of rejected forms has no entry for `?` or
   `#`. Both are legal in a file name and both end the path of a URL reference. Should a `path` that contains
   one be rejected? This implementation accepts it today.
4. The rule refuses a file whose name really contains `%2e%2e` or `%2f`. Is that acceptable? No manifest of the
   upstream corpus has such a name.
5. Proposal 26 gives the entries of `action_scope.paths` and `deny.paths` the same form, with every
   percent-encoded octet refused there. Should the two rules be one?
