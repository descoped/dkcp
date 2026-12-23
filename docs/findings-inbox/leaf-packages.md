# Findings from the leaf packages

From building `integrity`, `temporal` and `federation/netguard`. To be merged into
[`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line in the spec at tag `v0.34.0`. Each entry says
whether it **confirms**, **corrects** or **adds to** a finding there, and names the vector that pins it in
[`conformance/proposed/vectors/`](../../conformance/proposed/vectors/).

Every entry is **confirmed** in the sense of the register: a test here reproduces it.

---

## Content hashes (T4, T2, P7)

### I1. A unit that contains its manifest cannot be hashed. Confirms T4, adds three cases

- **Evidence.** `SPEC.md:3490-3493`: every regular file, "no exclusions". RFC-0019 §3.2: "No exclusion list:
  exclusions are where determinism dies." The manifest holds the hash, so a directory unit that holds the manifest
  would need a hash that covers itself.
- **Chosen.** No exclusion is applied, so the digest equals what any other implementation computes. The case is
  reported as the error `hash_covers_manifest`, and the error carries that digest.
- **Added.** The same holds for (1) a file unit whose `path` is the manifest, (2) a file unit whose `path` is the
  `.sig` file (the signature covers the manifest, the manifest would cover the signature), and (3) a manifest with
  no `.sig` beside it. The manifest is recognised by what file it is, not by how the path is spelled: a unit path
  that is a symbolic link to the manifest's directory, and a hard link to the manifest under another name, are
  found too. A file named `knowledge.yaml` deeper in the tree is another directory's manifest and ordinary content.
- **Vectors.** `manifest-in-directory-unit`, `manifest-only-signature-missing`, `file-unit-is-the-manifest`,
  `file-unit-is-the-signature`, `manifest-reached-through-symlink`, `manifest-in-subdirectory`,
  `other-manifest-is-content`.
- **Proposed spec change.** As T4: exclude exactly the manifest and its `.sig`, by path, and say that a file unit
  may not be either of them.

### I2. What makes a path a "directory path" is not said. Adds to T4

- **Evidence.** `SPEC.md:3489-3490` defines the digest for a "file path" and a "directory path". The example unit
  has `path: src/main/java/no/exo/pcb/gerber/` with a trailing slash (`:3478`). Nothing says whether the slash or
  the file system decides.
- **Chosen.** What is on disk decides. `nested` and `nested/` give the same digest. The reference code does the
  same (it lists the path and falls back to a file).
- **Vector.** `directory-trailing-slash`.
- **Proposed spec change.** One sentence: the digest rule is chosen by the type of the file system entry.

### I3. Empty directories and the empty tree. Adds to T4

- **Evidence.** `SPEC.md:3490-3493`: only regular files make entries.
- **Consequence.** A directory with no files has the digest of zero bytes, the same value as an empty file. Empty
  subdirectories leave no trace: adding or removing one does not change the digest.
- **Chosen.** As the definition gives it. It is not a weakness (an empty directory carries no content to load), but
  two implementations can differ here if one of them rejects an empty directory, so it should be written down.
- **Vectors.** `empty-directory`, `empty-subdirectories-leave-no-trace`, `only-a`.

### I4. Symbolic links. Confirms T4, adds the directory case

- **Evidence.** `SPEC.md:3490`: "symlinks not followed". Not said: whether a link to a regular file inside a
  directory unit counts as a regular file, and what a unit `path` that is itself a link means.
- **Chosen.** Inside a directory unit a symbolic link contributes nothing, whatever it points at (a file, a
  directory, outside the tree, itself). The reference code does the same. A unit `path` that is a link is followed
  while it stays inside the manifest's directory, as T4 recommends, and is the error `content_escapes_root` when it
  leaves it. The operating system makes that decision (`os.Root`), not a check on the path string.
- **Also chosen.** Entries that are not regular files or directories (named pipes, devices, sockets) are skipped
  inside a directory and never opened; as a unit path they are the error `content_not_regular`. Opening a named
  pipe would block the verifier.
- **Vectors.** `symlinks-not-followed`, `unit-path-is-symlink-to-directory`, `unit-path-is-symlink-to-file`,
  `unit-path-symlink-leaves-root`, `unit-path-symlink-absolute`.

### I5. The declared value. Confirms T4 (hex case), adds length and algorithm spelling

- **Evidence.** `SPEC.md:3481-3482`: `algorithm: sha256 | sha384 | sha512` and "hex digest per §4.21.1". Nothing on
  the case of the hex, its length, or the case of the algorithm name.
- **Chosen.** Hex is compared without regard to case and written in lower case (T4). The value must have exactly
  the length of the algorithm's digest, otherwise it is `content_hash_value_malformed`, not a mismatch: a cut value
  is a broken declaration, and saying "mismatch" would send the author looking for a changed file. The algorithm
  name is an enumeration value and is matched exactly; `SHA256` is `content_hash_algorithm_unsupported`.
- **Difference from the reference code.** It accepts any string of hex digits of any length and reports a
  mismatch. Both fail closed; only the reason differs.
- **Vectors.** `verify-upper-case-hex`, `verify-mixed-case-hex`, `error-value-too-short`,
  `error-value-wrong-length-for-algorithm`, `error-value-with-prefix`, `error-algorithm-upper-case`.

### I6. File names: UTF-8 is checked, NFC is not. Corrects T4

- **Evidence.** `SPEC.md:3491-3492`: `relative_path` is "POSIX-separated"; its encoding is not given. The entry is
  hashed as bytes, so the bytes of the name are part of the digest.
- **Chosen.** A name under a directory unit that is not valid UTF-8 is the error `content_name_not_utf8`. T4
  recommends "UTF-8 in NFC"; NFC is **not** enforced here, for two reasons. The core may use the standard library
  only, which has no Unicode normalisation. And refusing a name in NFD would make this implementation fail on a
  tree for which every other implementation computes a digest.
- **What stays open.** The same tree has two digests when a file system changes the form of a name: HFS+ stores
  names decomposed, so a name committed in NFC is read back in NFD there. APFS, ext4 and NTFS keep the bytes. The
  spec should say that the name bytes are hashed as the file system returns them and that producers SHOULD use NFC.
- **Vector.** `file-non-ascii-name` (a file digest, which does not cover the name) and `directory-root-sha256`
  (which does). `TestCommittedTreeIsIntact` fails with a clear message when the name's form changed.

### I7. The CRLF hint needs a test for "text". Confirms T2, refines it

- **Evidence.** As T2: the spec does not mention line endings.
- **Chosen.** A mismatch carries the hint `crlf_suspected` when a file read for it contains CR LF **and** has no
  NUL byte in its first 8000 bytes. That is Git's own test for a text file, and Git converts only those. Without it
  every PNG would raise the hint: the PNG signature contains CR LF. For a directory unit the hint means some text
  file under it has CRLF; the directory digest cannot say which file differs.
- **Confirmed.** A clone of this repository with `core.autocrlf=true` passes all vectors, because `.gitattributes`
  marks `conformance/**` as `-text`. That is the remedy T2 proposes, shown to work.
- **Vectors.** `mismatch-crlf-file`, `mismatch-directory-with-crlf-file`, `mismatch-directory-without-crlf`,
  `mismatch-binary-with-crlf-bytes`.

### I8. No limits for hashing. Adds to P7

- **Evidence.** RFC-0019 §7 open question 1 asks whether a file-count or byte budget should exist. The spec has
  none; `SPEC.md:3947` has limits only for manifests in "untrusted environments".
- **Chosen.** Defaults, all configurable, each with a code: 64 MiB per file and 1 GiB per directory unit
  (`content_too_large`), 10,000 entries per directory unit, counted through its subdirectories and including
  directories and skipped entries (`content_too_many_files`), and a nesting depth of 64 (`content_tree_too_deep`).
  A directory with more entries than the limit is refused without reading all of it.
- **Proposed spec change.** As P7: a floor every implementation must accept and the right to refuse above a stated
  ceiling. Without a floor, a unit that one verifier hashes is an error in another.

### I9. "No exclusions" includes files nobody put there. Confirms T4

- **Evidence.** `SPEC.md:3490`. RFC-0019 §3.2 already warns about build output and version control metadata.
- **Observed.** A file manager's metadata file (`.DS_Store`, `Thumbs.db`) inside a directory unit changes the
  digest. The tree in `conformance/proposed/vectors/content-hash/tree/` is such a unit; its test lists the files it
  expects, so a stray file is named instead of showing up as a mismatch.
- **Chosen.** Nothing is excluded. A validator warning for such files in a hashed directory belongs with T4's
  warning for version control metadata.

---

## Validity windows and staleness (Q7)

### M1. Date against datetime. Confirms Q7

- **Evidence.** `SPEC.md:3544-3545`: a bound is an "ISO 8601 date or datetime". `:3557`: the filter is
  `valid_from <= today AND (valid_until IS NULL OR valid_until >= today)`. `:3559-3561`: inclusive, and "a
  date-granularity value covers the whole named day". No rule compares a date with a datetime. UTC is required
  only in the federation section (`:809`).
- **Chosen.** As Q7: everything in UTC, a date is the whole UTC day, a datetime is an instant, and a unit is active
  when its window and the `as_of` value share at least one instant.
- **Vectors.** `date-as-of-against-datetime-from-same-day`, `last-day`, `instant-late-on-end-date`,
  `offset-as-of-is-next-utc-day`, `offset-from-is-previous-utc-day`.

### M2. The comparison is one intersection, not two comparisons. Adds to Q7

- **Evidence.** The spec's rule (`:3557`, `:4445-4446`) is two separate comparisons, each bound against `as_of`.
- **Why it matters.** With intervals, two separate comparisons accept an empty window. `valid_from:
  2026-06-01T18:00:00Z`, `valid_until: 2026-06-01T06:00:00Z`, `as_of: 2026-06-01`: the day overlaps the start, and
  the day overlaps the end, yet the window is empty (`:3573` says such a unit "can never be active").
- **Chosen.** Active when the intersection of the window and the `as_of` interval is not empty.
- **Vector.** `empty-window-datetimes-same-day`.

### M3. `as_of` is a date in the spec, bounds may be datetimes. Adds to Q7

- **Evidence.** `SPEC.md:4440`: "`as_of` (ISO 8601 date, default: current date)". `:3544`: bounds may be
  datetimes. RFC-0010 open question 1 leaves sub-day precision open.
- **Consequence.** With a date `as_of`, and so with the default "today", a datetime bound only takes effect at the
  granularity of a day: a unit valid until 08:00 is active for the whole of that UTC day.
- **Chosen.** `as_of` may be a date or a datetime. The package offers both `Day(now)` and `Instant(now)`; the query
  layer uses the day by default, as the spec's "today" says.
- **Proposed spec change.** Say that `as_of` accepts both forms, and that the default is the current UTC date.
- **Vectors.** `instant-before-datetime-from`, `instant-after-datetime-until`, `date-as-of-against-datetime-until-same-day`.

### M4. "ISO 8601" is too wide; the accepted forms. Adds to Q7

- **Evidence.** `SPEC.md:3544`: "ISO 8601 date or datetime". ISO 8601 also covers week dates, ordinal dates, the
  basic format without separators and local times without an offset. RFC-0010 names two forms: `YYYY-MM-DD` and
  `YYYY-MM-DDTHH:MM:SSZ`.
- **Chosen.** Exactly two forms: RFC 3339 `full-date`, and RFC 3339 `date-time` with an upper-case `T`, a required
  `Z` or numeric offset, and at most nine fraction digits. A datetime without an offset is refused, because its
  instant is not defined. A second of 60 is refused. An instant that an offset moves outside the years 0000 to
  9999 is refused.
- **Go note.** `time.Parse(time.RFC3339, …)` and `Time.UnmarshalText` accept a one-digit hour, a comma before the
  fraction and an offset of 24 hours, so the shape is checked before the library computes the value.
- **Vectors.** `datetime-without-offset`, `lower-case-t-and-z`, `space-separator`, `offset-out-of-range`,
  `leap-second`, `not-iso-8601`.

### M5. An invalid bound limits. Applies R3 to Q7

- **Evidence.** The spec gives no behaviour for a bound that cannot be parsed. The reference code compares
  strings, so a misspelt date still orders somewhere.
- **Chosen.** A bound that cannot be parsed is the error `temporal_bound_invalid` and makes the window never
  active (R3: an invalid value in a field that limits is the most restrictive value). An `as_of` that cannot be
  parsed is an error and never falls back to today.
- **Vectors.** `invalid-month`, `invalid-day`, `invalid-as-of`.

### M6. Staleness. Confirms Q7

- **Evidence.** `SPEC.md:4181`: "`(today − validated_date) > max_age_days` (using semver date comparison)". A date
  has no semantic version. `:1081`: an absent `validated` is never stale. `:1664-1665`: `validated` is
  `YYYY-MM-DD`.
- **Chosen.** The age is the UTC calendar day of the evaluation date minus the UTC calendar day of `validated`.
  Stale when the age is greater than `max_age_days`. A `validated` that is present and cannot be parsed is stale:
  it does not prove freshness (R3), and it is not "absent" in the sense of `:1081`.
- **Implementation note for other languages.** The difference is counted in days from the calendar. A difference
  kept in nanoseconds overflows a 64-bit integer after about 292 years.
- **Vectors.** `temporal-staleness.json`, all 16.

---

## The address guard (T7)

### N1. The registries alone are not the rule. Confirms T7, corrects its recommendation

- **Evidence.** `SPEC.md:4011-4014` lists RFC 1918, `169.254.0.0/16`, `127.0.0.0/8` and `::1`. T7 recommends
  referring to the IANA special-purpose registries (RFC 6890).
- **Correction.** The registries are necessary and not sufficient:
  1. They mark `64:ff9b::/96` (NAT64, RFC 6052) as globally reachable. A translator forwards
     `64:ff9b::a00:1` to `10.0.0.1`. The prefix must be classified by the IPv4 address it embeds.
  2. They do not list multicast (`224.0.0.0/4`, `ff00::/8`).
  3. They do not list IPv6 space that is simply not delegated. Global unicast is `2000::/3` only; everything else
     is reserved by the IETF, including the deprecated site-local `fec0::/10` and IPv4-translated
     `::ffff:0:0:0/96`.
  4. They mark a few entries globally reachable that are the address of one protocol's service (the anycast
     addresses `192.0.0.9` and `192.0.0.10`, AS112, AMT). No manifest is served from them.
- **Chosen.** Allow only a globally routable unicast address: IPv4 outside every registry range, multicast and
  `240.0.0.0/4`; IPv6 inside `2000::/3` and outside every registry range. IPv4-mapped (`::ffff:0:0/96`) and NAT64
  addresses take the verdict of the embedded IPv4 address. IPv4-compatible (`::/96`), 6to4 (`2002::/16`) and
  Teredo (`2001::/32`) are refused whatever they embed. An address with a zone is refused.
- **Proposed spec text.** "A fetcher MUST connect only to a globally routable unicast address. It MUST refuse the
  ranges of the IANA IPv4 and IPv6 special-purpose address registries, multicast, and IPv6 addresses outside
  `2000::/3`. An IPv4-mapped address and an address under `64:ff9b::/96` are classified by the IPv4 address they
  embed."
- **Vectors.** `address-classification.json`, 105 addresses, with at least one per range and per reason code.

### N2. The check belongs at connect time. Confirms T7

- **Evidence.** `SPEC.md:4013-4014`: "This check MUST be performed after DNS resolution to guard against DNS
  rebinding attacks." A check after one resolution, followed by a connection that resolves again, is the rebinding
  gap.
- **Chosen.** The check runs in the dialer, on the socket address of each connection attempt. There is no earlier
  check to get past.
- **Confirmed by test.** `TestDNSRebindingRefused` runs a DNS server that answers `8.8.8.8` first and `127.0.0.1`
  after. A check before connecting passes; the connection is refused with `address_loopback`, and the loopback
  server is never reached.
- **Added: proxies.** Through an HTTP proxy the fetcher connects to the proxy, and the proxy resolves the name, so
  the check cannot be made. The client ignores proxy settings from the environment. The spec should say that a
  fetcher behind a proxy cannot meet this requirement unless the proxy applies it.

### N3. Redirects are not in §14.3. Adds to T7

- **Evidence.** `SPEC.md:4010-4018` does not mention HTTP redirects. "Maximum remote fetch depth … 5" (`:4018`)
  is about the chain of manifest references. Redirects appear only in the serving binding (`:1324`).
- **Chosen.** At most 5 redirects per fetch (`too_many_redirects`); every hop must be `https`
  (`scheme_not_https`) and passes the address check, because every hop is a new connection through the same
  dialer. The 10 second timeout covers the whole fetch, redirects and body included.
- **Proposed spec change.** State a redirect limit and that the scheme and address rules apply to every hop.

### N4. The size limit: unit, bytes counted, and what "rejected" means. Adds to P7

- **Evidence.** `SPEC.md:948` and `:4025`: "Remote manifests larger than 1 MB SHOULD be rejected with a warning."
- **Not said.** Whether 1 MB is 1,000,000 or 1,048,576 bytes; whether the limit counts bytes on the wire or after
  decompression; whether the fetcher may hand over the first megabyte.
- **Chosen.** 1 MiB (1,048,576 bytes), counted on the bytes as served; the client asks for no compression, so
  those are the bytes a signature covers (R6). A larger body is an error (`response_too_large`), refused from the
  `Content-Length` when the server sends one and otherwise during the read. A cut body is never handed over:
  a cut YAML file can still parse.

### N5. HTTPS has no minimum version. Adds to T7

- **Evidence.** `SPEC.md:4010`: "Remote manifest URLs MUST use HTTPS."
- **Chosen.** TLS 1.3 only, certificates verified against the system roots, failures reported as `tls_failed`.
  This is stricter than the spec and is a choice of this implementation; a server that offers only TLS 1.2 is
  refused.
