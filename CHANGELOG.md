# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Documentation: a page for each topic in `docs/`, with an index in `docs/README.md`. `README.md` is short and links to
  them.
- The website https://dkcp.descoped.io, with a landing page and the pages of `docs/`. Its source is `site/`.
- `docs/diagnostics.md` and `dkcp explain`: rewritten descriptions of the diagnostic codes, with sections on usage,
  severity levels and exit codes. Some messages of `dkcp hash` and warnings of `dkcp mcp` use the new text. No code or
  severity changed.
- `dkcp help`, printed messages, MCP tool descriptions and diagnostic messages: rewritten in direct technical English. No
  command, flag, code, exit code or JSON field name changed. The text output of `dkcp query` has "excluded" in place of
  "left out", and `dkcp eval` "incorrect top result" in place of "misroutes". The LLM commands print the outcomes
  "excluded" (before: "held back"), "skipped" ("left"), "response rejected" ("refused"), "proposal not kept" ("not kept")
  and "cached" ("from the cache"). The values in the JSON output are the same.
- The Apache License 2.0 (`LICENSE`). Every archive and package holds the file, and the packages name it.
- Repository layout: the core, `author` and `cmd/dkcp` modules.
- The upstream conformance suite and example manifests at spec tag `v0.34.0`, vendored unchanged with checksums.
- The spec findings register (`docs/spec-findings.md`) and the folder for proposed fixtures.
- Proposed conformance fixtures in upstream's formats: 112 query cases (`conformance/proposed/query/`, a family the
  upstream suite does not have) and 31 validation pairs (`conformance/proposed/fixtures/`).
- `signature`: the signature envelope with its seven strict parsing rules, the algorithm registry (`EdDSA` and
  the hybrid `ML-DSA-65-Ed25519`), verification with a result per candidate, key generation and signing. All 59
  upstream vectors pass; every refusal has a reason code.
- Proposed vectors for the signature envelope and Ed25519 edge cases (9 cases).
- `integrity`: `content_hash` of files and directories as SPEC §4.21 defines it, read through `os.Root`, with
  limits and stable codes; a self-covering hash is reported as `hash_covers_manifest`. A run takes a context and
  can be cancelled (`content_hash_cancelled`).
- `temporal`: validity windows and staleness, evaluated in UTC with a date as a whole day.
- `federation/netguard`: the address guard for remote fetches, applied at connect time on every redirect hop, and
  an HTTP client with `https` only, a redirect cap, a size cap, a timeout and idle connections that are closed.
- Proposed vectors for content hashes, validity windows, staleness and address classification (229 cases).
- The interoperability harness (`internal/interop`, `just interop-setup`, `just interop`): builds the reference
  implementations at the pinned upstream tag and records what they do, for comparison (`docs/interop.md`).
- `author` module: drafts, reviews and summarises the fields of a unit with a model through `llm-client`, with
  the document framed as untrusted data, a fixed output schema, checks on every answer, a policy gate that holds
  back units marked `no-train`, confidential or restricted, a cache, and tests that replay recorded answers
  without a key or a network. The core package `lint` is the imperative lint as a named rule table.
- `signature`: a private key never prints its seeds (`fmt`, wrapped errors, logs); a key file must hold exactly
  one PEM block; `Result.VerifiedCandidates` and `Result.SharedComponentKey`.
- `governance`: the authority scale, the effective authority level with its binding sources, `action_scope`
  matching (deny wins, bounded matcher), eligibility, escalation checks and spend adjudication, as pure functions
  with stable codes. A path has one accepted spelling, and the capping table is read on the fixed scale only. dkcp
  reports these decisions and enacts nothing.
- Proposed vectors for governance (546 cases in nine files).
- Read and validate a `knowledge.yaml`: `document` (bytes to YAML nodes with positions), `manifest` (the typed
  model, with field types taken from KCP and not from YAML) and `validate` (115 rules), with a stable code on
  every diagnostic (`diag`).
- The upstream validation suite at `v0.34.0` passes: 67 passed, 0 failed, 62 skipped (families not built yet).
- Input limits: 1 MiB, 1,000,000 nodes after alias expansion, depth 64, 100,000 units, 1,000 diagnostics.
- Refused with a code: YAML tags outside the core schema, duplicate keys, merge keys, a byte order mark, more
  than one document, and any path that leaves the manifest's directory.
- Refused with a code: text that is too large after alias expansion (`expanded_too_large`), a file that contains
  U+0085, U+2028 or U+2029 (`unsupported_line_break`), and a path with an encoded separator or an encoded dot
  segment (`path_percent_encoded`).
- A field that limits (`access`, `sensitivity`, `authority`, `indexing`, `delegation`, a validity bound) and
  cannot be read is read as its most restrictive value, in the `Effective…` methods and in `Manifest.Map`.
- New errors: a list entry of the wrong type (`list_entry_malformed`), a malformed `deny` (`deny_malformed`,
  `playbook_deny_malformed`), an unparseable `manifests[].url` (`manifest_ref_url_invalid`).
- New infos: `temporal_expiry_not_checked` when the validator is given no time, and `lint_budget_exceeded`.
- `Manifest.Map` is the consumer view: a later unit with a used id is left out, and triggers are cut to the limits.
- `MaxDiagnostics` is the number of diagnostics returned, and their order is fixed.
- Versions are checked against the SemVer 2.0.0 grammar; every date and time goes through one rule (a date-time
  without an offset is refused); host names are judged by `federation/netguard`.
- The proposed validation pairs are run by the conformance tests.
- `dkcp mcp`: an MCP server over stdio and streamable HTTP, with the resources and tools of `kcp-mcp`
  (`search_knowledge`, `get_unit`, `list_manifests`). One gate decides on every path what a client may see. HTTP
  listens on loopback by default and binds no other address without a bearer token.
  A unit a gate hides has no id, alias or resource URI. `list_manifests` shows no text of a refused manifest.
  Lists and resource reads are marked `cacheScope: private`. On Windows the mode of the bearer token file is not
  checked; protect it with an ACL.
- A manifest that begins with a `%YAML 1.2` directive is read; it was refused as invalid YAML. Any other `%YAML`
  version is refused with `yaml_version_unsupported` (`%YAML 1.1` was read before), and a `%TAG` directive with
  `tag_directive_unsupported` (it was read before).
- The triggers a consumer reads (`Unit.EffectiveTriggers`, `Manifest.Map`) leave out an empty trigger and a
  trigger that repeats an earlier one without regard to letter case. The limit of 20 counts the triggers that
  remain. The validator reports them as written: `trigger_empty` and `trigger_duplicate`, both warnings.
  `manifest.TriggerKey` is the form two triggers are compared in.
- Four more proposed pairs, for the YAML directives (65 pairs in all).
- `integrity`: a directory unit is walked through directory handles, so its names and its bytes come from one
  directory. A unit path that goes up from a symbolic link (`link/..`) is the directory the file system opens, a
  directory replaced by a link during the walk is not followed, and the manifest is recognised by file identity
  only. `Error.Path` holds the unit path as given. A `Hasher.Manifest` that cannot be looked up is an error.
- `temporal`: `ParseWindow` takes two `Field` values instead of two strings, so a bound written as `""` is an
  invalid bound and not an open end. `manifest.Opt[string]` is a `Field`, `Text` is one for plain text, and
  `ParseField` parses one field. `Stale` takes `max_age_days` as an `int64`.
- `temporal`: `Day` and `Instant` return an invalid `Bound`, with the code `temporal_clock_invalid`, for the zero
  `time.Time` and for a time outside the years 0000 to 9999. `Bound.Code` says why a `Bound` is invalid.
- `federation/netguard`: every failed TLS handshake has the code `tls_failed`; a server that answered with TLS 1.2
  was reported as `fetch_failed`. The cause is in the new field `Error.Err`.
- `validate`: the expiry rule does not run on an evaluation time outside the years 0000 to 9999, and
  `temporal_expiry_not_checked` says so. A validity window with an end written as `""` gets `invalid_date` only.
- Limits of the largest value no longer overflow: `netguard` `Options.MaxResponseBytes`, `integrity`
  `Hasher.MaxEntries`, `document` `Limits.MaxBytes` and the count of diagnostics not listed in `diag`.
- Model tests and fuzz targets that compare `integrity`, `temporal` and `federation/netguard` with a second,
  independent statement of their rules.
- The usage log: a SQLite recorder (`cmd/dkcp/internal/usage`) that writes the database the reference programs
  write (`~/.kcp/usage.db` or `KCP_USAGE_DB`). `dkcp mcp` records with it when it is asked to.
  A new file is readable by its owner only; queries can be stored as a keyed hash. Several servers can open one
  database at the same moment; an opening that cannot get the lock in time fails with `usage_database_busy`.
- `dkcp mcp` serves a manifest from disk. It validates the manifest and judges its signature once, at the start:
  one with an error (`manifest_invalid`) or with the trust tier `failed` (`manifest_refused`) is not served. The
  content of a unit is read and hashed at each request. New flags: `--allowlist` (default
  `~/.kcp/trusted-keys.yaml`), `--origin`, `--allow-derived-origin`, `--scorer`, `--usage-log` and `--usage-log-text`.
  `--origin` takes the normal form of an origin or the URL of the remote, as in `dkcp render`.
- `dkcp mcp` logs a change of the manifest, its envelope or the allowlist once (`manifest_changed`,
  `envelope_changed`, `allowlist_changed`) and keeps serving the version it judged until a restart.
- `dkcp mcp` does not resolve `manifests` yet. It serves the units of its manifest and reports
  `federation_not_resolved` at the start, as a warning of `list_manifests` and in the manifest index.
- `validate`: a reference that an included manifest may supply, such as `uses: platform:ship`, is no longer an error or
  a warning in the manifest that includes it. It is reported as not checked (`included_reference_unchecked`, info) and
  checked in the composed manifest. Before, such a manifest was invalid for every command.
- `dkcp authority` reports on the composed manifest, with `included_from` and the flag `--root` as `dkcp query`. The
  grant of an included skill or playbook does not count (`unit_include_grant`), and no step can use one.
  `authority.ReadComposed` takes which units are included.
- `dkcp query` and `dkcp mcp` answer from the composed manifest: includes, prefixes, overrides and excludes apply. A
  composition that fails gives no answer: `dkcp mcp` does not start and `dkcp query` refuses, with the code of the
  composition error. New flag `--root` for both, as in `dkcp render`. The code `composition_not_resolved` is gone.
- A result of `dkcp query --json` and every answer of `dkcp mcp` about an included unit has the new member
  `included_from`, the manifest that declares the unit; the server adds `include_integrity`.
- `dkcp mcp` reads the content of an included unit below the directory of its own manifest. In a `trusted` manifest it
  refuses the content of an include without a verified `manifest_hash` (`unit_include_unverified`); below that tier it
  shows such a unit as `unsigned`. A skill or a playbook of an include is refused (`unit_include_grant`).
- `dkcp mcp` logs a change of an included manifest (`manifest_changed`), as it does for the manifest itself.
- `trust`: `Decision.ForIncluded`, `Decision.LoadIncluded`, `Decision.IncludedTier` and `IncludeReasons`, the one rule for
  a unit of an included manifest. `dkcp render` uses it, and refuses the content of an included unit that is a symbolic
  link out of the directory of its manifest. Proposed vectors (14 cases).
- `dkcp mcp` names why the content of a unit is refused: the client gets the code, such as `content_hash_mismatch`,
  `content_not_found` or `kind_requires_grant`, and no path. Every one of them was `content_unavailable`.
- `dkcp mcp` shows the warnings of the query engine, such as `manifest_not_for_match`, in the answer of
  `search_knowledge`, with the unit and the field. `budget_estimate_missing` replaces `budget_inexact`, which said the
  same.
- `dkcp query` and `dkcp mcp` turn a question into terms and choose the default scorer by one rule. A question
  without a search term, such as `"?!"`, is refused by the server too (`no_search_term`); it matched every unit.
- `dkcp mcp` can record searches and units read in the usage log. It is off by default; `--usage-log` or `KCP_USAGE_DB`
  turns it on, and queries are stored as a keyed hash.
- `dkcp stats`: reads a usage database (`--db`, `--days`, `--since`, `--project`, `--json`), today one written by
  the reference programs. Its numbers equal those of the reference `kcp stats` on the same file. A period that
  does not fit (more than 106751 days, or a start before the year 1) is refused with `stats_period_invalid`. A
  list is at most 1000 entries and a text value 4096 characters; what was cut is named (`truncated` in the JSON, a
  last line in the text). A locked file is waited for and then reported as `usage_database_busy`. Bytes that are
  not valid UTF-8, control characters and the characters that reorder text are escaped in the text and in the
  JSON.
- A proposed schema for the usage database (`docs/proposals/usage-schema/`), and proposed vectors for the usage
  log (73 cases in four files).
- `author` uses llm-client 0.4.1, in which the connect timeout is one limit for the connect, the tunnel of a proxy
  and the TLS handshake together. All 22 cassettes replay unchanged.
- `author`: a call that fails is a `CallError` with a stable code. Spent credit is `quota_exhausted`, apart from
  `rate_limited`; the HTTP status is 0 when the provider gave none.
- `author`: `Usage.InputTokens` and `Usage.OutputTokens` are a `TokenCount`. A count the provider did not report
  is absent, never 0.
- `author`: a response that the provider calls malformed is refused (`malformed_output`), and so is a response
  that holds anything but the answer, such as a `provider_tool` block or a tool call that no tool was given for
  (`unexpected_output`).
- `author`: a response has exactly one answer. With tool coercion a second call of the schema's tool refuses the
  response (`unexpected_output`); before, the first call was used. Without it, the text blocks are joined and must
  be one JSON object.
- Specification change proposals (`docs/proposals/spec-changes/`): 30 proposals against `SPEC.md` at tag
  `v0.34.0`, each with the current text quoted by line, the replacement text, the fixtures that pin it and the
  effect on valid manifests. The findings register is corrected where a citation or a claim did not match the tag.
- `dkcp mcp`: every result has `trust_tier`, the trust tier of the manifest its unit comes from, and the warning
  `source_trust_lower` when that tier is below the primary manifest's.
- `dkcp mcp`: limits on a request. A batch has at most 16 messages (`batch_too_large`), a message at most 64 levels
  (`message_too_deep`), a call at most 20 seconds (`call_timeout`, `--call-timeout`), and an answer at most 16 MiB
  (`answer_too_large`). 32 calls run at a time, 4 of them for one client connection (`server_busy`), and 256 HTTP
  connections are open. A call is cancelled when the client leaves and when the server stops.
- `dkcp mcp`: a message with a key given twice is refused anywhere in it (`duplicate_key`). A line that is not
  JSON-RPC is answered with an error before the session ends, and every HTTP refusal at the endpoint has a code in
  a JSON body.
- `dkcp mcp`: a manifest with a unit id twice is not served (`duplicate_unit_id`), nor a federation source that has
  no entry in the `manifests` block (`manifest_undeclared`) or shares its id (`duplicate_manifest_id`). A unit id
  longer than 512 bytes is not listed.
- `dkcp mcp`: invisible and directional characters are removed from the texts of a listing. A MIME type that is not
  `type/subtype` is served as `application/octet-stream`, and its parameters are dropped.
- `dkcp mcp`: `matched_alias`, `caution` and `match_reason` of a search result are returned only when they are about
  the unit of the result. A unit that only `include_all_temporal` returns has a caution. `null` in a list of
  strings is refused with `invalid_arguments`.
- `dkcp mcp`: the bearer token is compared exactly. A token file or variable loses one line break at its end and
  nothing else; a space around the token was dropped before and is refused now.
- `dkcp mcp`: a message with a character around it that is not JSON white space, such as a form feed, is answered
  with `parse_error`; the session ended without an answer before.
- `dkcp mcp`: ids, trust reasons and error texts of the catalog are cleaned and bounded in the log and in a start
  error, as they are in a result.
- `dkcp mcp`: a panic while a request runs ends that request with `internal_error` and not the server.
- `dkcp mcp`: every start failure, usage error and session error ends in its code, as `[code]`, like the refusals of
  the other commands. New codes: `session_failed`, `bearer_token_unreadable`, `bearer_token_file_permissive`.
- All commands: every format character, every other character that is not shown and the variation selectors are
  escaped, in text and in JSON. The zero width joiner and non-joiner and the text and emoji selectors (U+FE0E,
  U+FE0F) are printed. A line on standard error has at most 8 KiB: a longer one loses its middle and keeps its code.
- `dkcp mcp`: an `as_of` datetime without an offset is refused with `invalid_as_of`, as the core does; it was read
  as UTC.
- One more proposed pair, `content-type/not-a-media-type` (71 pairs in all).
- `yamledit`: change, add or delete one value in a YAML file and leave every other byte as it was (comments,
  order, quoting, line endings). An edit that cannot be made exactly is refused with a code; every result is parsed
  again and compared before it is returned.
- `validate`: the file system rules. With `Options.Root` the validator compares the manifest with the directory it
  sits in: unit paths (missing, a directory or a file where the other is meant, symbolic links, entries that are not
  files, letter case, names that are not portable, a `..` after a link, two units for one file), declared
  `content_hash` and `size_bytes`, and the signature file beside the manifest. 23 new diagnostic codes, the same on
  Linux, macOS and Windows. With no root nothing changes.
- A declared `content_hash` is verified, a `content_hash_mismatch`, or reported as `content_hash_not_verified`;
  both are errors. The validator reads every file through the root and never follows a link out of it.
- `validate.FileLimits` bounds the work: entries examined, directory entries listed, bytes hashed, and a context
  for time. A run that a limit ended reports `file_checks_skipped` (info) with what it did not check. A limit skips
  and never changes an answer: content over the limit for one unit is `content_hash_not_verified` in every order of
  the units. Units are checked in declaration order, so that order decides which units a spent limit skips.
- `integrity` walks a directory unit in name order, so a run that fails gives the same error after the same bytes
  on every file system.
- A unit path that goes up (`..`) from a symbolic link, a file or a name that does not exist is `path_ambiguous`:
  the file system and a reader that removes `..` as text name different files. Such a path is not looked up, and
  its declared hash is `content_hash_not_verified`.
- `integrity.Result.Bytes` is the number of bytes read for a verification, and `integrity.Result.Opened` describes
  the file or directory that was hashed.
- The proposed file system vectors are run by the conformance tests (52 vectors).
- `governance`: the step graph of a playbook (the default `depends_on`, cycles with their members, the order of
  enactment), the state of a run from what a runtime recorded (which steps may begin, which are blocked and by
  what, and whether the run is finished, aborted or waiting), and one decision per step that composes the graph,
  eligibility, the effective authority level, escalation triggers and `action_scope` with the playbook's deny.
  A playbook with a step that can never be enacted is refused before its first step.
- `governance`: a `Plan` is made by `CheckPlaybook` only. Its fields are read through methods (`Graph`,
  `Diagnostics`, `InlineSteps`, `ScopeVerifiable`, `Checked`). The zero value is not enactable, and `Enactment`
  refuses every step of it with `playbook_plan_not_checked`.
- `governance`: without concurrency a run acts on one step or waits on one step. A later step is pending also
  when its own grant request is pending, and records in which a later step has begun are refused with
  `playbook_run_not_sequential`. Seven run vectors pin it.
- `governance`: no zero value means allowed. `SpendDecision.Within` replaces the field `Held`, which is now a
  method; `GrantNeedsExpiry` answers true for a scope outside the vocabulary; `CheckLevel` refuses a `Result`
  that is not in a form `Evaluate` returns.
- `query`: the query engine of SPEC §15. `Run` and `Index` answer a `Request` (terms, filters, a token budget, a
  limit, `as_of`) with the matching units ranked, each with its score and reasons, and every other unit with the
  code of the step that left it out. It reads no clock, file or network: the same request on the same manifest
  gives the same bytes. Limiting fields that cannot be read deny, a summary is never returned past a filter, and
  the response has `load_order`, `budget_used`, `budget_exact` and warnings with codes.
- `query`: two named scorers. `baseline`, the default, is the spec as written in both steps that compare a term
  with text: the scoring table and the `not_for` rule, by substring. `guarded` is for terms that come from a
  question in free text: a term of fewer than three code points scores as a whole word only, and a `not_for`
  entry matches whole words only. The request names one in `scorer`, the response repeats it in `scoring`, and
  an unknown name is the error `scorer_unknown`.
- `query.SplitQuestion`: turns a question in free text into terms, by one rule for the command line and the MCP
  server (29 proposed vectors, `conformance/proposed/vectors/question-terms.json`). It refuses, with a code, a
  text over 8 KiB, text that is not UTF-8, more than 64 different terms and a term over 256 code points.
- `query`: under the scorer `guarded`, `not_for` matches whole words, so a one-letter word of a question does not
  fire an entry that only has the letter in it. Under `baseline` it matches by substring, as `SPEC.md:4372-4373`
  says.
- `query`: supersession follows the spec's definition of a selectable successor (active, and for the request's
  audience). A unit whose successor matches no term is left out as `superseded`, and the query can return nothing.
- `query`: request fields the spec does not have: `now` (required), `limit`, `scorer`, `on_missing_estimate`, and
  the dkcp extensions `kind` and `format`. A request without them is answered as the spec's request.
- `manifest`: `Manifest.SensitivityForCeiling`, the sensitivity of a unit that a ceiling is compared with
  (`visibility.default` first, SPEC §4.16; undeclared or unreadable is above every ceiling), and
  `SensitivityRank`.
- `manifest`: three more limiting fields are read as their most restrictive value when they cannot be read: a
  `temporal` block that is not a mapping (never active), `freshness_policy` and its `max_age_days` (an age limit of
  0 days) and `visibility` and its `default` (`restricted`). `EffectiveFreshnessPolicy`, `EffectiveVisibility` and
  `Manifest.Map` apply it.
- 64 more proposed query cases, 176 in all, run by the conformance tests: 106 pass and 70 are open and agree. A
  case may now pin `budget_used`, `load_order`, `scoring` and `warnings`, and the `path`, `token_estimate`,
  `summary_unit`, `matched_alias` and `temporal` of a result.
- `query`: under a token budget a unit without `token_estimate` costs 0 and is included, as `SPEC.md:4154-4155` says,
  also when it declares `size_bytes`. The response names such units in the warning `budget_estimate_missing`.
  `on_missing_estimate: size_bytes` counts a quarter of `size_bytes` instead, which was the default before, and
  `exclude` also leaves out a unit that has neither figure.
- `query`: an entry of `requires_capabilities` that cannot be read fails every capability filter. Before, the entry
  was dropped and the unit returned to an agent without that capability.
- `dkcp mcp`: an empty `audience`, `scope`, `sensitivity_max` or `as_of` is `invalid_arguments`. It was read as no filter.
- `query`: a strict unit whose `not_for` cannot be read in full is left out as `not_for_unreadable` when the request
  has terms. For any other unit the response has a warning with the same code.
- `query`: a unit whose `path` was refused is never a result (`path_invalid`).
- `query`: `ParseRequest` refuses a field of text that is written and empty, a null entry in a list and the request
  `null`, with `request_invalid`. An empty filter was silently off before. A `now` whose UTC date is outside the years
  0000 to 9999 is refused with `now_invalid`.
- `query`: the warnings `validity_unreadable` (a unit returned under `include_all_temporal` whose window cannot be
  read) and `wrong_type` (a field that a rule of the request read and that counted as not declared).
- A new dependency of the core module: `golang.org/x/text`, for Unicode normalisation (NFC) in the normal form
  that every match is made in. The Go standard library has no normalisation.
- One normal form for the whole core, in the new leaf package `internal/textform` (NFC, simple case folding, NFC;
  39 proposed vectors in `conformance/proposed/vectors/normal-form.json`). The query matches in it, and
  `manifest.TriggerKey` now compares triggers in it. Two triggers of a unit that differ only in Unicode
  normalization form (`caf\u00E9` and `cafe\u0301`) are therefore one trigger, in the first spelling, and the
  validator reports the second as `trigger_duplicate`. Before, only letter case was folded for triggers. The form is
  Form C for any number of combining marks, and the folding is the C and S mappings of Unicode's `CaseFolding.txt`.
- `query`: the warning codes `federation_scope_local` and `manifest_not_for_match` are declared in `diag`, as
  every other code of a diagnostic is. The values are unchanged.
- `query`: the conflict of `as_of` with `include_all_temporal` is documented and pinned for an `as_of` that is an
  instant of today: it is refused as `temporal_query_conflict`, because only today's date is the default.
- `manifest`: the doc comments of `EffectiveSensitivity` and `SensitivityForCeiling` say which to use: the first
  is the label of a unit (`restricted` when it cannot be read), the second the rank under a ceiling (above every
  ceiling when it cannot be read).
- `federation`: a fetch has one timer. An answer that ended cleanly just after its time could be taken as in time.
- `federation`: the declared graph of a `manifests` block (`Declare`) and its resolution (`Resolve`) from local
  mirrors, read through `os.Root`, and over HTTPS through `federation/netguard`. Every entry ends in one state with
  a stable code, in declaration order. Limits: depth 5, 50 manifests, 1 MiB, 10,000 units and 10 seconds per fetch.
- `federation` follows one hop by default. The entries of a fetched manifest are listed and not requested until
  the caller decides per source (`Options.Follow`). Units are returned per source and never merged.
- A `local_mirror` that cannot be used (a backslash, a drive letter, a path that leaves the directory, a value that
  is not text) ends its entry in `mirror_refused` on every system; the `url` is not fetched in its place.
- `Result.Holder` follows an `already_resolved` or `cycle` entry to the source that was read and says whether it
  resolved.
- `federation` returns what a trust decision needs and decides none: the SHA-256 digest of the bytes, the URL they
  came from and the signature envelope found beside them.
- `federation` keeps no cache and sends `User-Agent: kcp-client` and no other header, cookie or credential.
- One number bounds the requests of a federation session, signature envelopes included: `Limits.MaxRequests`,
  100 by default (50 manifests and 50 envelopes). `Result.Requests` is the number made.
- A version pin is compared by Semantic Versioning 2.0.0 (`CheckPin`). A pin that is not satisfied is a warning
  on the source; `Options.EnforcePins` withholds the manifest, and then reads a `version_policy` outside the
  vocabulary as `exact`.
- `federation`: the fetch timeout runs to the last byte of the body. A response that is complete after the
  timeout is `timed_out` and is not parsed, also when the server ended the body without an error; a session that
  was cancelled at that moment is `cancelled`. The same holds for a signature envelope, which is then
  `signature_unavailable`. `HTTPFetcher` holds the rule for its own `FetchOptions.Timeout` as well.
- `federation`: a body shorter than its `Content-Length`, and a chunked body without its last chunk, are
  `fetch_failed` with the cause `body_incomplete`. A body with no declared length that ends early and cleanly is
  not detected by a fetch; the digest and the signature envelope that `federation` returns are what detect it.
- `federation`: a document with no `project` or no units is `malformed`, for a fetch and for a mirror, with the code
  `validate` gives it. A server that answers 200 with something else is not a source without units.
- `federation`: a `version_pin`, `version_policy` or `superseded_by` that is written and is empty or not text ends its
  entry in the new state `entry_malformed`, with the field as the cause, and the entry is not fetched. An empty
  `local_mirror` is `mirror_refused` (`local_mirror_empty`).
- `federation`: the version pins of all entries that name one manifest count, in any order. Each is compared and
  reported at its own entry; under `Options.EnforcePins` one that does not hold withholds the manifest from all of
  them (`version_pin_of_another_entry`).
- `federation`: a redirect to a manifest that an earlier level holds is `already_resolved` or `cycle` and gives no
  second copy of its units. A successor past the entry limit still supersedes.
- `federation`: declarations that cannot be read are counted in `Declared.Unreadable` and `Result.Unreadable`
  (`entry_unreadable`). A source whose includes were not read carries the warning
  `federation_composition_not_read`.
- `federation` and `federation/netguard`: a redirected request carries no `Referer`, and a redirect to a URL with user
  information is refused (`redirect_user_information`). A `Content-Encoding` in a second header line is seen. A
  cancelled fetch ends its TLS handshake. The largest `MaxBytes` no longer reads every body as empty. A nil
  `*FetchError` and an `HTTPFetcher` that `NewHTTPFetcher` did not make are a failed fetch, not a panic.
- Proposed vectors for federation (207 cases in four files), and a conformance test over the 15 upstream fixtures
  with a `manifests` block (19 entries).
- `author`: a drafted unit is read as a manifest file is read. It is written as YAML, parsed by `document` and
  `manifest` under the normal limits and validated; a diagnostic it adds refuses the draft with the validator's
  code (`Violation.Validator`), a warning and a notice included. `unknown_dependency` and `dependency_cycle` are
  gone: the codes are now `dangling_depends_on` and `depends_on_cycle`, and the limits on triggers, an unknown
  audience or scope and a missing intent carry the validator's codes too.
- `author`: a draft carries its unit as YAML (`Draft.YAML`) and as a `manifest.Unit` (`Draft.Parsed`), with
  `x-dkcp-review: draft` and no field that grants. An answer that names `indexing`, `sensitivity`, `visibility`,
  `delegation`, `signature` or the review marker is refused as `authority_field`, as `access`, `load_eligible`,
  `authority`, `action_scope` and `trust` were.
- `author`: `Draft` and `Review` need a unit with an id and a path and a manifest around it that can be read;
  otherwise nothing is sent (`manifest_unreadable`).
- `author`: a limit on the manifest around a unit, 10,000 other units and 50,000 `depends_on` entries in them,
  checked before anything is written. Over it nothing is sent: `manifest_unreadable` with the reason
  `surround_too_large`.
- `author`: a draft answers for every dependency cycle that runs through its unit. A cycle that the validator breaks
  at an entry it had already reported went unseen, and a draft could be refused for a cycle of other units that the
  validator then reported at another entry. `depends_on_cycle` now names the entry of the draft.
- Four proposed validation pairs, all open: a name twice in `depends_on` or `audience` (finding A11), and a
  required text that holds only white space (A12). With the rules below, the proposed pairs are 70: 57 pass, 13 are
  open and agree, none is open and differs.
- `validate`: a name that is twice in the `audience` or the `depends_on` of a unit is a warning,
  `list_entry_duplicate`, at the entry that repeats it (finding A11). No upstream fixture or example manifest gets it.
- `validate`: a required text that holds nothing but white space (the Unicode property, as for an empty trigger) is
  missing (finding A12): `project`, the `id`, `path` and `intent` of a unit, and every field that is required inside
  a block. The code is the one an absent field gives. No result for an upstream fixture or example manifest changed.
- `author`: a name that is twice in `audience` or `depends_on` refuses a draft with the validator's code,
  `list_entry_duplicate`; before, the code was `duplicate`.
- `manifest.TextKey`: the comparison key of a text of any length, in the normal form of the core. `TriggerKey` is that
  key of the cut trigger. `author` compares `not_for` entries and eval questions with it, so two that differ only in
  Unicode normalization form are one (`duplicate`); before, only letter case was folded.
- `validate`: `unknown_audience` is reported at the entry, `units[n].audience[i]`; before, at the list.
- `author`: an empty trigger and a trigger that repeats another without regard to letter case refuse a draft with
  the validator's codes, `trigger_empty` and `trigger_duplicate`; before, the codes were `empty` and `duplicate`.
  `author` no longer compares triggers itself: `manifest.TriggerKey` is the one definition.
- `dkcp validate [file]`: every static rule, one diagnostic per line as `file:line:column: severity code: message`
  and a summary line, or one JSON document with `--json`. `--strict` fails on a warning too. `--now` sets the time
  validity windows are judged against. Exit code 0 for a valid manifest, 1 for an invalid one, 2 when the command
  could not run. It reads the named file only; checking unit files (`--check-files`) is not built yet.
- `dkcp hash <path>...`: the content hash of files and directories as `algorithm:hex  path`, computed as a unit's
  `content_hash` is. No read leaves `--root`. `dkcp hash --check [file]` verifies every `content_hash` a manifest
  declares and exits 1 when one does not verify.
- `dkcp keygen --algorithm <name> --out <file>`: a key pair in any algorithm of the registry that is built in
  (`EdDSA`, `ML-DSA-65-Ed25519`). The private key file is created with mode 0600 and is never overwritten; the
  private key is printed nowhere. Standard output is the key id, the algorithm and the public key.
- `dkcp sign [file] --key <file>`: writes the signature envelope to `<file>.sig`. It refuses an invalid manifest
  (unless `--allow-invalid`) and a manifest with a declared `content_hash` that does not verify
  (`content_hash_not_fresh`). It never changes the manifest.
- `dkcp verify [file] --key <public key file>`: says for each signature of the envelope whether it verified, with
  a reason code when not. Only a valid signature by a key given with `--key` is called verified; without `--key`
  the command gives no verdict and exits 1. It reports no trust tier.
- `dkcp explain <code>` and [`docs/diagnostics.md`](docs/diagnostics.md): every diagnostic, refusal and warning
  code with its severity, its meaning and the section of the specification it cites. The list is generated from the
  code and a test fails when it is stale.
- Every refusal of these commands carries a code, on standard error as `[code]` and with `--json` as
  `{"error": code, "message": ...}`. Text from a manifest is printed with control characters escaped.
- Exit codes follow one rule in every command: 1 is the answer "no" about the input the command was asked about,
  2 means the command could not do what was asked. A manifest over 1 MiB is exit 1 with `too_large` in `validate`,
  `hash --check`, `sign` and `verify`; a key file over its limit is exit 2 with `file_too_large`. The rule is in
  the help of each command.
- `dkcp sign` refuses to write the envelope into the content of a unit that declares a `content_hash`
  (`output_in_hashed_unit`), by any spelling of the path and through a symbolic link. `dkcp keygen` refuses
  `--out` and `--public-out` that name one place by different spellings.
- A symbolic link to a file that does not exist is `file_unreadable`; at the place of an envelope `dkcp verify`
  no longer answers `envelope_missing` for it.
- `dkcp stats` follows the exit code rule and states it in its help: exit 1 only when there is no usage database
  (`no_data`), exit 2 for a database that cannot be used, a wrong period or wrong arguments. Every refusal ends in
  its code (`usage_error`, `stats_period_invalid`, `file_unreadable`, the `usage_*` codes) and with `--json` is one
  JSON document on standard output. Flags may stand after an argument, as in the other commands.
- Every command writes to the terminal through one escaping step. The directional marks U+061C, U+200E and
  U+200F are now escaped too, in text and in JSON; a byte that is not valid UTF-8 is written as `\xNN` by every
  command; an argument the flag package could not read is printed on one line.
- `dkcp validate --max-diagnostics` bounds the reader of the file as well as the rules.
- A key id that `dkcp keygen` or `dkcp sign` writes is 1 to 256 bytes of text with no control character, no
  character that is not shown (a zero width space, a bidirectional control) and no white space at either end (`key_id_invalid`). An envelope from another tool is still
  read with any non-empty key id.
- `dkcp verify --key`: a file that is not a public key file is `public_key_malformed`; one whose key has the
  encoding of no registered algorithm is `signature_public_key_encoding`; one over 16,384 bytes is
  `file_too_large`.
- [`docs/diagnostics.md`](docs/diagnostics.md) and `dkcp explain` now cover the codes of the usage log, and take
  each severity from the `diag` package.
- Library: `diag.DefaultSeverity`, `diag.RaisedByStrict`, `diag.StrictSeverity`, `diag.Codes`, `diag.ParseSeverity`
  and `Severity.UnmarshalText` (a `diag.Diagnostic` now round-trips through JSON); `integrity.Algorithms` and JSON
  member names on `integrity.Digest`; `signature.ParsePublicKeyFile`, `signature.MarshalPublicKeyPEM`,
  `signature.Fingerprint` and `signature.CheckKeyID`, which `signature.Sign` applies; `manifest.ParseWith` and
  `manifest.FromDocumentWith` with `manifest.Options.MaxDiagnostics`.
- `trust`: the trust tier of a manifest (`trusted`, `known`, `unsigned`, `failed`) from the manifest bytes, the
  signature envelope, the consumer's allowlist and the origin, with a stable reason code for every outcome, the
  pins that applied and the warnings to show. All 28 upstream serving cases pass with no exception list.
- `trust`: the tier does not depend on the order of the signatures in an envelope. Each verified signature is
  judged by itself and the tier is the highest that any one gives, so a valid signature more never lowers it.
- `trust`: the serving decision for a unit (`Decision.ForUnit`, `Decision.Load`): nothing from a failed manifest,
  never a service or an executable, a skill or a playbook only with an eligibility grant in a trusted manifest,
  and content with a declared hash only when the bytes handed over have it. Only a unit of the judged manifest
  is served. Files are read through `os.Root`.
- The allowlist file, `trusted-keys.yaml`, has a strict schema (`trust.ParseAllowlist`, `trust.ReadAllowlist`):
  `version`, `policy.require_quantum_safe` and `keys` with `key_id`, `algorithm`, `public_key` and
  `scope.domains`. An unknown member, a duplicate `key_id`, a `scope` that is not a mapping with `domains`, a
  domain in a form no origin has (`https://github.com/Acme`, `GitHub.com/Acme`) and a file that cannot be read each refuse the allowlist with a code, and every decision made with it is `failed`.
  An entry that can match nothing, and two entries that share a component key, are reported.
- `trust.NormalizeOrigin` and `trust.OriginOf`: the origin of a git remote or a fetch URL, as the host and path
  a client contacts. One place has one origin, and a URL that clients read as more than one place has none. The
  forms read are `https` and `http` URLs, `ssh` and `git` URLs and the scp-like form. The host is lower-case
  ASCII (an internationalised name in its `xn--` form), the default port of the scheme is removed, and the path
  has one percent-encoding. A URL with a dot segment, with credentials outside letters, digits, `-`, `.`, `_`
  and `~`, or in any other form gives no origin, and the manifest is refused with `origin_not_normalized`, as
  is an origin value that is not in normal form or that names port 443, 80, 22 or 9418.
- Consumer options, off by default: `CapExpired`, `RevokedKeys`, `RequireDeclaredSignature`,
  `RefuseUnknownOrigin`, `AllowDerivedOrigin`.
- Proposed cases for the trust tier and serving (44 cases in the layout of upstream's serving fixtures) and
  vectors for origin normalisation, scope matching and serving URL matching (168 vectors).
- `signature.ComponentKeys`: the component keys of a public key, for a reader that checks many keys at once.
- `sync`: refreshes the fields of a manifest that follow from its files, without a model: `content_hash`,
  `hints.size_bytes`, `hints.token_estimate`, the root `hints.total_token_estimate` and `hints.unit_count`, and
  `updated` when something else changed. `NewPlan` lists the changes and `Plan.Apply` returns the new bytes; nothing is
  written to disk. Every other byte stays, and a second run changes nothing. All 27 hashes of the specification's own
  manifest are reproduced.
- `sync` never writes `validated`. A unit whose declared hash did not match is marked `x-dkcp-review: changed`; one
  whose marker has an unknown value is left as it is, so the mismatch stays visible. A
  measured token estimate is never overwritten. A unit whose file cannot be used, or that a limit left out, keeps its
  values and is reported with `sync_unit_skipped`. 12 new codes.
- `validate.Contents` reads the digest and the size of every unit under the file system rules and their limits.
- `yamledit.File.Check` tells whether an edit can be made, without making it; `document.Document.Directive11` gives
  the bytes the YAML library reads for a file with a `%YAML 1.2` directive.
- Proposed vectors for `sync` (27 vectors), run by the conformance tests.
- The proposed validation pairs are run by the conformance tests (61 pairs).
- `compose`: manifest composition (SPEC §3.11). `Compose` resolves the includes, overrides and excludes of a
  manifest, also through includes of includes, into one plain manifest, with the origin and the integrity state of
  every unit beside it. It reads files through a `Loader`; `RootLoader` reads under an `os.Root` and fetches
  nothing. Deterministic: no clock, no network, no model.
- Composition fails closed, each case with its own code: an include cycle, a pin that does not match or cannot be
  read (the bytes are not parsed), a remote source that no loader accepts, a source outside the root, an entry that
  cannot be read, an unusable `as` prefix, a remote manifest that includes a local file, and a restricted unit
  that would lose its manifest's `require_attestation` or get other attesters.
- Composition limits: a chain of 5 includes, 50 include entries, 100,000 units, 1,000,000 relationships,
  references between units and aliases, 16 MiB in total, and an `as` prefix of at most 64 characters.
- Composition warnings: a collision between two includes, an override that makes a unit more permissive or
  replaces a governance bound, an exclude of a unit that others still name, a root block of an included manifest
  that is not carried, and an `expected_signer` that was not checked.
- A root default applies to the units of the file it is written in: an included unit takes no default from the
  composing manifest.
- `validate`: `Options.QualifiedIDs` accepts the `prefix:id` unit ids of a composed manifest; a manifest with at
  least one include may leave out `units`; an override or exclude target is reported as unknown only when no
  include can supply it (an include without a prefix can supply a prefixed id).
- `diag.Diagnostic.Source` names the file a diagnostic is about when a result covers more than one file.
- Proposed composition cases (`conformance/proposed/composition/`, 68 cases, a family the upstream suite does not
  have), run by the conformance tests; findings K1 to K25 in `docs/spec-findings.md`.
- `compose`: the composed manifest carries a computed root hint of the composing manifest (`unit_count`,
  `total_token_estimate`, `has_summaries`, `has_chunks`) only when it holds for the composed units. A value that
  does not hold is left out and named in the `composition_root_not_carried` warning.
- `compose`: `Options.KeepFailedIncludesAsPointers` (off by default) lets a composition go on past an include
  whose pin does not hold. The include entry is carried as a pointer (`Include.Pointer`, warning
  `composition_include_failed`); its bytes are not parsed and none of its units is in the result. The composition
  still fails when a unit of the include could have replaced a unit of an earlier include.
- `compose`: a prefix belongs to one manifest, so a reference under a prefix is never captured by a unit of another
  include (finding K20). A second manifest under the same prefix is the error `composition_prefix_conflict`. A
  declared unit id with a colon is the error `composition_id_invalid`, unless the unit replaces one that an include
  of the same manifest supplies.
- `compose`: an alias that two manifests of a composition use is reported (`composition_alias_collision`).
- `compose`: two relationships with the same `from`, `to` and `type` and different other fields are both kept.
- `compose`: `composition_override_widens` also reports a removed entry of a strict `not_for`, a higher age limit in
  `freshness_policy`, and a replaced `content_hash` or `validated`. An unreadable `temporal` block at the root of an
  included manifest limits its units in the composed manifest too.
- `compose`: a composed unit has the sensitivity under a ceiling that it has in its own manifest (finding K21). A root
  `visibility` default no longer makes a unit that states `sensitivity: restricted` public, a root
  `compliance.sensitivity` no longer raises one, and a sensitivity that cannot be read stays above every ceiling. This
  changes what `query` and `dkcp render` give for a composed manifest.
- `compose`: the root of an included manifest also speaks for the units it passes on from its own includes (finding
  K22), so a `require_attestation` or a `trust.audit` in the middle of a chain is no longer lost without a report.
  `Provenance.Through` names the manifests a unit passed through.
- `compose`: for a restricted unit, `trusted_providers`, `attestation_url` and `attestation_jwks` must be the same in the
  included and the composing manifest; otherwise the composition fails with `composition_attestation_lost`. A shorter
  list of providers was accepted before.
  This holds also when the included manifest states these fields without `require_attestation`.
- `compose`: `composition_override_widens` also reports a `visibility` block that lowers the ceiling or has conditions, a
  removed or changed `temporal.superseded_by`, a weaker `freshness_policy.on_stale`, a reader added to `audience`, a
  `kind` that is invoked made one that is read, and `deprecated` switched off (finding K23).
- `compose`: an override that writes a limit with a value that cannot be read is the error `composition_entry_malformed`
  (finding K24). So is a unit, or a list of units, that cannot be read (finding K25). Unreadable `relationships` are
  named in a warning.
- `compose`: `external_depends_on` written by an override of an included manifest is dropped with a warning, as that of
  an included unit is. The rewritten path of `./a:b.md` keeps its `./`, and the path of a remote unit that is no URL
  reference is encoded into the URL.
- `compose`: the work of the overrides is linear in the size of the manifests, and a cancelled run ends inside the loops.
  A file of 1 MB with 41,000 overrides of one unit took 21 seconds.
- `manifest`: `Manifest.WithRootDefaults` writes the root defaults of a manifest onto a unit that is moved to another
  one, and `Unit.UnreadableFields` names the fields of a unit that cannot be read in full.
- `diag`: the composition codes are in `diag/codes_composition.go`.
- `governance`: `Check` returns a `Checked` value, and `Evaluate`, `EvaluateWithGrants` and `CheckPlaybook` take it.
  Declarations that were not checked give no authority (`authority_declarations_not_checked`). An error anywhere in
  the authority declarations refuses every request, with its code (`Checked.Rejected`).
- `governance`: a `grant_ceiling` that binds nothing is an error whatever else resolves. A repeated id is reported
  also when nothing names it. A reference that is written and empty counts as declared (`Source.UnitRef`,
  `TaskTypeRef` and `AgentRef` are `OptString`). A subject does not count as a reference in the depth limit.
- `governance`: limits on the number of entities (100,000), of distinct mandatory sources (256) and of allowed
  vendors (256), each with a code. A block reports the first mandatory source it lacks. The slowest path decision
  takes 8 ms where it took 340 ms.
- `governance`: a deny match is reported also when a list has an error, with the error beside it
  (`Decision.Fault`). A step that is inline and has a skill's scope is bounded by that scope.
- `governance`: every refusal has a code. `Unit.Refusal`, `StepRefusals`, `CheckLevelRequest` and `CheckGrantScope`
  return it, and the boolean functions beside them say whether there is one. `Result.Rank` is a method, and
  `CheckLevel` refuses a result from another scale (`escalation_scale_mismatch`).
- `governance`: a grant that raises nothing gives a warning also with no root `grant_ceiling`, and so does a grant
  that names no source (`grant_without_source`).
- `validate`: a cycle of steps that the default dependency on the step before closes is reported
  (`step_depends_on_cycle`).
- `dkcp validate --check-files`: compares the manifest with the directory it is in (unit paths, `content_hash`,
  `size_bytes`, the signature file). `--root` names a directory above it; `--max-dir-entries` and
  `--max-hash-bytes` raise the two limits a large project can meet. A run that a limit ended is `incomplete` with
  `file_checks_skipped` and exit code 2, never `valid`. The JSON output has the member `file_checks`.
- `dkcp query`: finds the units of a manifest that answer a question, or match the terms given with `--term`, and
  says why each matched. A question is scored by `guarded` and `--term` by `baseline`; `--scorer` chooses. Every
  field of the query request has a flag, `--show-excluded` lists what was left out, and `--json` prints the response
  of the `query` package. Exit code 1 means that no unit answers (`no_results`). A manifest with an error is not
  queried (`manifest_invalid`, exit code 2). The command makes no trust decision.
- `validate`: `file_checks_skipped` and `root_unusable` are listed whatever `MaxDiagnostics` is, from a limit of 3
  (`diag.Collector.AddNotice`). A manifest with many warnings could push them out of the list.
- The interoperability report ([`docs/interop-report.md`](docs/interop-report.md)): dkcp is a subject of its own
  harness, and `just interop` compares its validation, parsed values, query results, signature results, content hashes
  and compositions with the reference tools. Every difference names the finding that explains it; an unclassified
  difference, and a classified one that no longer occurs, make the command fail.
- Findings IR1 to IR5, and the proposed pairs `references/forward-reference` and `deprecated/without-successor`.
- `dkcp sync`: prints what `sync` would change, one line for each field with the old and the new value, and exits
  with 1 when there is something. `--write` replaces the file through a temporary file and a rename and keeps its
  permission bits. Nothing is written over a file that changed in the meantime (`file_changed`), a read-only file
  (`write_failed`) or a symbolic link to a file outside the directory (`link_leaves_directory`). A signature file that
  the change makes stale gives the warning `signature_stale`.
- `dkcp check`: reports where a manifest and its files disagree, for CI, and writes nothing. Everything `sync` would
  change is an error, as are a unit path that names no file, a file that no unit covers (`unlisted_file`), a unit older
  than its freshness policy allows (`unit_stale`), a reference to a unit that does not exist, and a signature file that
  is missing, malformed or does not cover the manifest (`signature_stale`). A review marker is a warning
  (`unit_not_reviewed`, `unit_content_changed`) and fails the check with `--strict` only; the verdict is then `warnings`
  and not `clean`. Exit code 2 (`incomplete`) means that no drift was found and something was not compared: a file that
  was not read, or a signature in an algorithm this build does not have.
- `drift`: the rules behind `dkcp check`, as a package of the core module.
- `dkcp accept`: records that a person confirmed units. It removes the review marker, and the discovery block of a draft
  when nobody changed it, and sets `validated` to today. Units are named, or `--all` takes every unit with a marker;
  `--dry-run` lists them. All units are accepted or none: an id that no unit has, an id that two units have, and
  content that is not that of the declared hash refuse the run (`accept_refused`).
- `sync.NewAcceptance`: the changes of an acceptance, planned and applied as those of `sync.NewPlan`.
- `dkcp init`: makes a first manifest from the documents of a directory, without a model. Ids come from the paths, intents
  from the first headings, `depends_on` from the relative links, and every unit is marked `x-dkcp-review: scaffold`.
  It prints the manifest, or writes it with `--write` and never over one that exists. `--include` and `--exclude` take
  patterns with `**`. Directories of dependencies and build output, symbolic links and directories with a manifest of
  their own are left out and listed. A `.gitignore` file is not read.
- `scaffold`: the scan and the manifest behind `dkcp init`, as a package of the core module.
- `dkcp sign` refuses a manifest with a unit that has a review marker (`units_not_reviewed`): a signature vouches for
  every unit. `--allow-unreviewed` signs it all the same, with a warning.
- `render`: the trusted render of a manifest (SPEC §16): only the fields of the render schema, every string bounded,
  linted and escaped, `load_eligible` for each unit with the reasons against it, and the record of what was withheld.
  It reads no clock, calls no model and opens no connection. An included unit is load eligible only through verified
  includes.
- `dkcp render`: writes the render, with `--allowlist`, `--origin`, `--as-of`, `--sensitivity-max`,
  `--require-unit-hashes`, `--root`, `--out`, `--check` and `--json`. Nothing is written when the trust tier is failed.
- `trust.Decision.DecidedFor` says whether a decision was made for a parsed manifest.
- 46 proposed vectors for the render (`conformance/proposed/vectors/render/`) and the findings RD1 to RD26.
- `dkcp render` and `dkcp mcp` no longer show a refused origin or remote, which can hold a password: the message says
  what is wrong and names the host at most. The retrieval URL in a warning has no credentials, query or fragment.
- An IPv4-mapped IPv6 address in a remote is the IPv4 address it maps, so a pin on `192.0.2.1` covers
  `https://[::ffff:192.0.2.1]/`.
- A remote over ssh whose path starts in the home directory of the login user (`ssh://git@host/~/lib`) is refused with
  `origin_not_normalized`. It was a second origin of `git@host:lib`, outside its pin.
- A refusal by a pin names an allowlist entry that has a `key_id` before one that has none, and else the line of the
  entry.
- `trust.Decide` gives the tier `failed` where it left out a check without a word: `revoked_key_invalid` for a revoked
  key that names no key, `manifest_model_missing` for `CapExpired` or `RequireDeclaredSignature` without the parsed
  manifest, and `retrieval_url_missing` for a fetched manifest with a `serving.manifest` list and no retrieval URL.
- `trust`: the warning `serving_url_not_declared` is given at every tier, and `OriginOf` gives the value
  `trust.RefusedOrigin` for a remote it cannot read.
- `dkcp authority`: reports what a manifest lets an agent do with each governed unit: the declared and the effective
  authority level, the sources that bind it, the permission for each standard action with its cap, the scope, the
  prohibitions, the spend limit and every error. It enacts nothing and grants nothing. Exit code 1 means that an error
  took authority away.
- `authority`: reads the governance declarations of a manifest into the inputs of `governance`. A field that is written
  and cannot be read takes authority away; it is never read as absent.
- `governance`: `Tokens.Unreadable`, `Ceiling.Unreadable` and `Declarations.Unreadable` say that a list, a
  `grant_ceiling` or an entity is declared and cannot be read (`action_scope_unreadable`, `grant_ceiling_unreadable`,
  `authority_entity_unreadable`).
- 35 proposed vectors for governance fields that cannot be read, and the findings GA-57 to GA-64.
- `dkcp accept --hash <digest>`: confirms one unit only while its content has the digest of what the person read
  (`accept_digest_mismatch`). `dkcp sync` prints the command for each unit it marks, and with `--json` lists the unit
  and the digest in `to_review`; `dkcp check` names the digest.
- `--max-file-bytes` for `sync`, `check`, `accept`, `init`, `validate --check-files`, `hash` and `sign`: the limit on one
  file, 64 MiB by default.
- `--max-unit-entries` for the same commands: the limit on the entries under one directory unit, 10,000 by default.
- `validated_in_future` (warning): a `validated` date later than tomorrow would keep a unit fresh for longer than its
  freshness policy allows.
- `dkcp validate`: the counts, and with `--strict` the verdict, come from everything that was found, also when
  `--max-diagnostics` shortens the list. The limit now holds for the whole list, and errors are listed first.
- `dkcp render --rollback-check` and `dkcp mcp --rollback-check`: refuse a signed manifest that is older than one accepted
  before from the same origin and key (`rollback_suspected`). Off by default; the variable `DKCP_TRUST_STATE` turns it on
  and names the state file, which is `~/.kcp/dkcp-trust-state.db` otherwise. `dkcp render --accept-rollback <digest>`
  accepts one older manifest. A state that cannot be used stops the command (`trust_state_damaged`, `trust_state_busy`,
  `trust_state_newer`, `trust_state_full`, `trust_state_unusable`, `trust_state_in_manifest_tree`).
- `dkcp render --json`: `trust.rollback` says what the check found: `off`, `not_checked`, `first_seen` or `not_older`.
- `trust`: `Options.CheckRollback`, `Input.Seen`, `Decision.Histories`, `Decision.Rollback` and the type `Seen`, the pure
  rule of the rollback check, with 38 proposed vectors and the findings TR24 to TR29.
- `dkcp render --usage-log`: records each render in the usage database (`render_events` and `quarantine_events` of SPEC
  §17), also when `KCP_USAGE_DB` is set. No text of the manifest is stored, and a log that fails is a warning.
- `dkcp stats`: counts the renders of the period, as `renders` with `--json`. The output without renders is unchanged.
- `diag.Collector.Shortened`, and `Complete`, `Settled`, `Limited`, `Unread` and `Digest` on `sync.Plan`.

Corrections after a review of `sync`, `yamledit`, `scaffold` and `drift`
([`docs/findings-inbox/sync-review.md`](docs/findings-inbox/sync-review.md)):

- `dkcp init` does not enter a directory whose name cannot be in a unit path, and reports it. On Windows a directory
  such as `CON` ended the whole run.
- `dkcp check`: the verdict, the counts and the exit code come from everything that was found, not from the list, which
  stops at 1,000 diagnostics. A path in another letter case or Unicode form, an ambiguous one and one that is no file
  name on every platform are drift. A file over the size limit or one that cannot be opened makes the check incomplete.
- `dkcp sync` never says "in sync" when a file was not read (exit code 2) or when a value that is not true was left
  (`not_synced` and `written_in_part`, exit code 1). With `--write` it writes nothing when a file was not read.
- `sync`: a declared `size_bytes` that is not the size of a file without a hash shows that the content changed: the unit
  is marked, and `dkcp accept` refuses it (`size_bytes_mismatch`).
- `dkcp accept` works on a draft in flow style and at the end of a file without a final line break. A file that was not
  read is refused as not read, exit code 2, and no longer as missing.
- `yamledit`: neighbours at the end of a collection or a file can be deleted in one call, the only entry of a flow
  collection goes with the comma after it, and a value for a last `key:` can be written together with a line below it.
- `scaffold`: a byte order mark and a cut inside a character no longer hide a heading, a heading without a letter or
  digit is not used, a directory called `knowledge.yaml` is no manifest, and a nil context is accepted.

What an author says against loading a unit now holds wherever content is handed to an agent or a model
(findings RD20 to RD26, M30 and M31):

- `manifest.LoadLimits`: whether an agent may load the content of a unit, and if not, why, from `authority.read`,
  `indexing`, `delegation` and `compliance.restrictions`, root defaults included. `render`, `dkcp mcp` and `author` ask it.
- `dkcp render`: such a unit is a pointer, with the reason `unit_read_denied`, `unit_approval_required` or
  `unit_restriction_not_cleared`. `--approved-unit <id>` states that a person approved one unit, and the render records
  it. The `--json` report names the restrictions. A `superseded_by` that cannot be read makes a pointer too. The renderer
  is now `dkcp-render 2`, so `--check` reports an older render as different.
- `dkcp mcp`: the content of such a unit is refused with the same codes, at every trust tier. The unit stays listed.
  `--approved-unit <id>` and `--respects-restriction <name>` are the statements of the operator. A served unit with
  restrictions carries the warning `restrictions_apply`, and the usage log has no read of a unit with `no-logging`.
- `compliance.restrictions` that cannot be read counts as every restriction, in `EffectiveCompliance` and in a composed
  manifest.
- `author`: `Policy` has no fields to fill any more. `PolicyOf` reads it from the manifest and the unit, with
  `authority.read`, `delegation` and every restriction, and a unit without a policy is not sent (`policy_missing`).
  `Client.IncludeSensitive` no longer sends a unit that denies reading (`read_denied`).
- `dkcp federation`: reports the manifests that the `manifests` block declares (SPEC §3.6): for each the state, the
  validity window, the version pin, where it was read from, its version, its number of units and its own trust tier, and
  what a limit left out. It reads local mirrors only. `--fetch` opens the network, for a manifest whose trust tier is
  `trusted`; for any other the entries are `not_fetched` with the cause `fetch_not_allowed`. `--depth` reads up to 5 hops.
  Exit code 1 means that an entry cannot be used as declared, 2 that a manifest which was asked for was not read.
- `dkcp query --federation-scope declared` answers from the manifest and the manifests it declares, one hop, ranked
  together (SPEC §15.8). A result names its manifest in `source_manifest`, with its trust tier in `source_tier`. Local
  mirrors are read, and `--fetch` with `--allowlist` and `--origin` allows the network. An answer that lacks a declared
  manifest has the warning `federation_scope_local` (none took part) or `federation_scope_partial` (some did not), and
  exit code 2 when it has no result.
- `query.NewFederatedIndex`: one query over several manifests. `Result.SourceManifest` and `Exclusion.SourceManifest` are
  set, and `Result.Ref` and `load_order` write a federated unit as `<manifests id>#<unit id>`.
- `federation.Options.MayFetch`: decides for each declaring manifest whether its urls may be requested. Mirrors are
  read whatever it answers.
- 10 proposed cases for federated queries (`conformance/proposed/federation/`), two federation vectors, and the findings
  FD27 to FD32, CL19 and CL20.
Corrections after a review of `validate` and `compose`:

- `dkcp validate`: a whole value of the wrong type is an error where one bad entry in it is: `grant_ceiling` (at the root
  and on a task type) and its lists, `serving` and its lists, `manifests`, `composition` and its lists, and the pin of an
  include. Such a manifest was valid with a warning, while `dkcp authority` and `dkcp render` refused the value.
- `dkcp validate`: a unit `delegation` is compared with a root limit that cannot be read as with the strictest value
  (`delegation_depth_exceeds_root`, `delegation_relaxed`). Before, the comparison was left out.
- `dkcp validate`: the `unit_ref` of a grant ceiling source and the local end of an external relationship that an include
  may supply are reported as not checked (`included_reference_unchecked`) and no longer as unknown. The source still
  gives no authority until it can be resolved.
- `compose`: an included file without `project`, or with neither units nor includes, is refused
  (`composition_source_invalid`). It was read as a manifest with no units, so a misspelt `units` lost them in silence.
- `compose`: an override that gives a unit an `action_scope` or `steps` it did not have is reported
  (`composition_override_widens`), and so is one that replaces a strict `not_for` or a list of `compliance` with an entry
  that could not be read.
- `compose`: the lost `manifests` block of an included manifest is named (`composition_root_not_carried`) when an entry
  has the relationship `governs`, a misspelt one or one that cannot be read.
- `manifest`: `Manifest.Missing`, what a file lacks to be a manifest, is the one rule for `validate`, `compose` and
  `federation`. `ManifestRef.MayGovern` and `IsManifestRelationship` are new.
- 7 more proposed validation pairs and 5 more composition cases.

Limits that count all work, and one answer from the search and the query:

- One budget for the content hashes of all units of a manifest: 4 GiB and 100,000 directory entries (`integrity.Budget`).
  `validate --check-files`, `sync`, `check`, `render`, `hash --check` and `sign` use it. A directory of empty files now
  counts, and content that many units name is read once.
- `dkcp hash --check` and `dkcp sign` refuse with `content_hash_budget_exceeded` and exit code 2 when the budget is spent.
  They had no limit on all units together.
- `--max-hash-entries` for `validate --check-files`, `sync`, `check`, `init`, `render`, `hash --check` and `sign`, and
  `--max-hash-bytes` for those that did not have it, raise the budget. `dkcp render` also has `--max-file-bytes` and
  `--max-unit-entries`.
- `integrity`: `Result.Entries` and `Result.Size` say what a run looked at, also a run that ended early.
- `dkcp authority`: the output grows with the manifest and no longer with units times sources. The sources of the root
  `grant_ceiling` that bind are named once: in `--json` the document has `ceiling_binding`, and `binding` of a unit is a
  list of `subject` and `grant_ceiling`. A value that a finding repeats is cut to 120 bytes.
- `dkcp authority`: a skill whose authority an error took away is not eligible, and the code of the error is among its
  `refusals`, as for a playbook.
- `search_knowledge` gives the answer of `dkcp query`: a deprecated unit, which is left out by default, still supersedes
  the unit that names it. `excluded` now names the units left out as `deprecated` or `outside_validity`. A unit that the
  server hides (`--no-deprecated`) stays unknown to the search.
- `dkcp version` names the commit it was built from, whether the working tree had other changes, and the version of Go.
  `--json` prints the same as one JSON document. The first line is unchanged.
- Archives and packages of `dkcp`: `.tar.gz` for macOS on Apple silicon and Linux (amd64, arm64), `.deb` and `.apk` for
  Linux, each with the third-party notices. The release workflow signs and notarises the macOS binary, tests every file
  and creates a draft release. Nothing is released yet. See `docs/packaging.md`.

What the reviews left over:

- `dkcp validate`: an error for what a composition refuses anyway: an include without `source`, an override or an
  exclude without `id`, a prefix that is not usable (`composition_prefix_invalid`) and a pin whose digest has the wrong
  length. Also an error: `task_types` or `agents` that cannot be read, in full or for one entry, and a
  `trust.content_integrity.manifest_hash` that is not a mapping. These were warnings or silent.
- `dkcp query`, `search_knowledge`: `--audience operator` finds a unit for `devops`, and the other way round
  (SPEC §4.6: the two are equivalent).
- `dkcp render`: a unit with `discovery.verification_status: deprecated` is a pointer (`unit_deprecated`).
- `manifest.IsIncludePrefix` and `manifest.HasAudience` are new. 5 more proposed validation pairs and one more render vector.

The second code review, of the tools:

- **A unit whose `path` is the manifest, or its signature envelope, is not served** (`unit_names_manifest`). `dkcp mcp`
  gave out the raw manifest for it, with the entries of units that `--agent-only` or `--sensitivity-max` hides. The
  file counts, so a link to the manifest is refused too, and in a composition every manifest of it. `dkcp render` makes
  a pointer of such a unit, and `dkcp validate --check-files` warns.
- `dkcp mcp`: an empty `--sensitivity-max`, `--bearer-token-env`, `--bearer-token-file` or `--manifest` is a usage
  error. An empty ceiling served without a ceiling.
- `dkcp hash --check`: refuses a manifest whose units cannot all be read (`manifest_invalid`); it answered yes for what
  was left.
- `dkcp sync`, `accept`, `check`: the time for a manifest on one line, as a JSON encoder writes it, grows with its
  length and not with the square of it.
- `dkcp init`: prints the same manifest as `--write` writes when a name or a heading has a variation selector or a soft
  hyphen. `yamledit` writes these characters as escapes.
- `dkcp authority`: a warning about an included manifest has the name of that file.
- `dkcp render`: a failed write to standard output is an error (`write_failed`).
- MCP server: a window that starts on 0001-01-01 is a window like any other, and `list_manifests` calls an entry whose
  `superseded_by` cannot be read not active, as `dkcp federation` does.
- author: `Client.Summarize` does not summarise a unit that denies it (`authority.summarize`, `summarise` in the deny list
  of `indexing`): `summarize_denied`, which `IncludeSensitive` does not lift, or `approval_required`.
- `dkcp validate`: `auth_block_missing` and `auth_only_none` read the `auth` block of the unit, which overrides the root
  block for it. A unit with its own block had a warning that no block exists.
- Proposal 18 has the text for the answer to a federated query (FD27 to FD32).
- The repository has a `knowledge.yaml` of its own, with 10 units, made with `dkcp init`. CI checks it with
  `dkcp validate` and `dkcp check`; `just manifest` brings it up to date.
- `dkcp eval` and the package `eval`: measure how well a manifest routes questions, without a model. It asks the
  questions of `.kcp/eval.yaml` as `dkcp query` does and reports the hit rate at 1 and at 3, the mean reciprocal rank,
  each misroute with what came first, and each unit that must not be a result. `--min-hit-at-1`, `--min-hit-at-3` and
  `--max-unwanted` set exit code 1. The repository has a file with 25 questions about its own `knowledge.yaml`.

- `dkcp mcp --federation-scope declared` also serves the manifests that `manifests` declares, from their local mirrors.
  Nothing is fetched. Each has its own trust tier and validity window, and `search_knowledge` answers as `dkcp query
  --federation-scope declared` does. The content of a unit of a mirror is served only when the file has the
  `content_hash` of the unit (`unit_hash_required` when it declares none, finding FD33), and never when the file is that
  of a unit of the served manifest (`file_of_primary_unit`). The default is as before.
- MCP server: `list_manifests` gives a `refusal` for a declared manifest that is not served, and an answer without its
  units has the warning `federation_scope_partial` or `federation_scope_local`. `load_order` names a unit of a declared
  manifest `<source_manifest>#<id>`, and so does `unit_id` in the usage log. An expired or superseded manifest no longer
  keeps an id from its successor (FD34).
- MCP server: `content_refusal` of a search result is about today for a search with `as_of` too, as `get_unit` is. A
  unit outside its window now, and one whose id another manifest has now, no longer look readable (finding M11).
- `dkcp query --federation-scope declared` prints the warnings of the trust decision about the queried manifest and about
  each declared one that took part, as `dkcp federation` does. A manifest fetched from a URL that its `serving.manifest` does not list was used
  without a word: `serving_url_not_declared` (C22).
- `dkcp mcp` with `--rollback-check` and `--federation-scope declared`: a declared manifest is at most `known`, with the
  reason and the warning `rollback_not_checked`, because the check is not made for it (finding T3). An older mirror with
  a valid signature was `trusted` without a word. With `--require-trusted` as well, no declared manifest is served.
- `dkcp mcp` prints the other warnings of the trust decision about a declared manifest too.
- The attestation floor of a governing manifest (C21, finding FD36): when a manifest declared with `relationship: governs`
  sets `propagate_to_governed` and this manifest asks for less attestation, `dkcp federation`, `dkcp query
  --federation-scope declared` and `dkcp mcp --federation-scope declared` give the new warning
  `governed_attestation_weaker`. It changes no exit code.
- MCP server: the refusal `attestation_required` has the requirements of the governing manifests in
  `governing_requirements`, and `attestation_jwks` beside `attestation_url`.

- `dkcp eval generate`: a model writes questions for units, as cases of `.kcp/eval.yaml` that are marked
  `x-dkcp-review: draft`. New cases go to the end of the file and every other byte stays. A manifest that is called
  `generate` is now measured with `dkcp eval ./generate`.
- `dkcp index`: an embedding model makes a vector of the intent, the triggers and the summary of each unit, in
  `.kcp/index/`. Only units whose text changed are embedded again, and a unit that the manifest holds back has no vector.
  A vector that cannot be used (`vector_invalid`) refuses its own unit, and the other vectors of the call are kept.
  The provider is `--provider` and `--model`, or `DKCP_EMBED_PROVIDER` and `DKCP_EMBED_MODEL`.
- `dkcp index` holds back a unit whose `indexing` denies `index` or is `read-only`, with the code `index_denied` (finding
  A14). `--include-sensitive` does not lift it, and a vector that the index had leaves it with the next `--write`. Until
  then `--scorer hybrid` does not use that vector (`index_vector_denied`).
  `author.MayIndex` says it in advance.
- No answer and no vector of a unit whose `indexing` denies `cache-permanently` goes into the cache of the commands that
  call a model, and `dkcp index` holds such a unit back (`cache_permanently_denied`), because its file stays (finding A14).
  The library now does the same as the command for the restriction `no-logging`.
- `dkcp query --scorer hybrid` and `dkcp eval --scorer hybrid`, an experiment: the ranking by words and one by similarity,
  merged by reciprocal rank fusion. The question is sent to the provider. A similarity can bring a unit in and lifts no
  filter. The README has what was measured; the default scorers and their answers are as before. `dkcp mcp` does not
  have it.
- Core: `query.ScorerHybrid` with `Request.Semantic`, and the codes `semantic_missing`, `semantic_invalid` and
  `semantic_scope_unsupported` (finding Q15). The engine still calls no model: the similarities are input. author:
  `Client.EmbedUnits`, `Client.EmbedQuestions`, `Index` and `ParseIndex`; a client can be opened with an embedding model
  alone.
- `dkcp tune`: a model proposes `triggers` and `not_for` for questions that reach the wrong unit. A proposal is kept only
  when the measurement of `dkcp eval` rises and no case gets worse (`tune_no_gain`, `tune_case_worse`,
  `tune_unwanted_unit`). About one question in three is held out from the model, and the output has the numbers of both
  parts; without two parts nothing is tuned (`tune_too_few_cases`). A changed unit is a draft again (finding SY15).
- `dkcp tune` and `dkcp eval --scorer hybrid` hold a question back when any case that asks the same names a unit that may
  not be sent. Before, a second case with that question sent it, and the scorer compared the exact text only.
- `dkcp tune` works out once for a run which questions may be shown: 3,000 units and 4,000 cases take one second in place of
  one minute, and an interrupt ends the choice of the units and a measurement. `eval.Run` takes a context.
- `author`: `Client.Tune`, with the code `question_copied` for a term that copies a question. Core: `sync.NewTuning`,
  `eval.Append`, `Case.HeldOut`, `Report.Part` and `eval.Compare`.
- `dkcp draft`, `dkcp review` and `dkcp summarize`: a model drafts the fields that take judgement, compares the fields of
  changed units with their content, and writes summaries to `.kcp/summaries/` with a unit for each. They print the
  changes and write with `--write`. What they write is marked `x-dkcp-review: draft`, and only `dkcp accept` removes that.
- The provider and the model are named with `--provider` and `--model`, or `DKCP_PROVIDER` and `DKCP_MODEL`; there is no
  default. `--dry-run` counts the calls and bytes and sends nothing, `--max-calls` bounds a run, and answers are cached
  outside the project.
- A cached answer is given again only for the provider and the address that gave it, as a cached vector is. Before, a
  second server with a model of the same name was not asked. Answers that were cached before are asked for once more.
- The commands that call a model print the warnings of the composition before the first call and have them in
  `diagnostics`, as `dkcp query` does: an exclude or an override that names no unit (`composition_target_unknown`), or one
  that makes a unit more open (`composition_override_widens`). Before, they said nothing.
- A unit whose manifest speaks against sending it is held back, with the reasons; `--include-sensitive <unit>` names one
  to send all the same and lifts no denial.
- A draft does not open a unit before a person accepts it (`draft_field_kept`), and a summary has every limit of its
  document (`summary_limits_differ`, finding SY14).
- `dkcp explain` and `docs/diagnostics.md` have the codes of the `author` module.
- Core: `sync.NewDrafting` and `sync.NewSummaries`. author: `Config.DryRun` opens a client without a key, and
  `MaySummarize` says in advance whether a unit may be summarised.
- `examples/agentcontext`: a small Go host that uses the library from end to end. It validates and judges a manifest,
  queries it for a task, loads the selected units through the trust package, and returns their content as untrusted
  context with the code of every unit that was held back.
- `dkcp summarize` marks the unit of a summary as a draft whenever a model wrote the text that is there: also when it
  replaces a summary that a person had accepted, which was marked `changed` and read as verified, and when a person had
  declared the unit without a hash, which got no marker and could be signed (finding SY15). Text that a person has
  accepted changes nothing.
- `dkcp summarize` sends no document whose summary it cannot describe: the unit of the summary has a discovery block or a
  review marker of somebody else, or cannot be edited (`draft_discovery_kept`, `sync_review_marker_unknown`,
  `sync_unit_skipped`). It replaced the summary file, kept the old hash and ended with exit code 0.
- A document with `discovery.verification_status: deprecated` gets no summary (`summary_not_supported`, finding SY14).
  Its summary did not say that the document is withdrawn, and a render made it load eligible.
- `dkcp summarize` copies `authority_level` to the summary: it is a ceiling, and a task that reads the summary had none. A
  summary written before, of a document with this field, is left until its unit has it (`summary_limits_differ`).
- MCP server: a unit that `discovery.verification_status` calls deprecated has the warning `unit_deprecated` in a search
  and with its content, and `--no-deprecated` hides it (finding RD27). It was served without a word, while a render
  withholds it.
- `compose`: `composition_override_widens` also reports an override that takes `verification_status: deprecated` out of
  `discovery` (finding K23). The withdrawn unit was load eligible again, and nothing said so. An override with a
  `verification_status` that cannot be read is the error `composition_entry_malformed` (finding K24).

### Fixed

- `dkcp check` reports an included manifest that is missing or does not match its `manifest_hash`, and every other error
  in the composition, as drift. An override or an exclude that names no unit is a warning. Before, it did not read the
  included manifests and said "clean". `--root` names a larger directory for the includes, as in `dkcp query`.
- `dkcp mcp` refuses an `--allowlist` file in the directory of the manifest (`allowlist_in_manifest_tree`), as `render`,
  `query` and `federation` do. The author of the manifest could otherwise choose the keys that it is trusted with.
- `dkcp federation` no longer prints that the manifest itself is refused when only a declared manifest is.
- `dkcp draft` on an accepted unit changes nothing when the generated fields are the ones the unit has. It used to mark
  the unit as a draft again.
- `dkcp help eval generate` prints the help of `dkcp eval generate`.
