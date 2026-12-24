// Package authority reads the governance declarations of a manifest into the
// inputs of package governance, and reports what they give each unit.
//
// Package governance decides from plain structs and knows no manifest;
// package manifest reads a file and knows no governance rule. This package is
// the one place where the first is filled from the second, so that the rule
// below is applied once.
//
// The rule is R3 of docs/spec-findings.md: a field that is written and cannot
// be read is never absent. The reader of a manifest keeps going after a value
// of the wrong type, and a consumer that asks only "is there a value?" sees
// the same thing for a ceiling that was never set and for one that was
// written wrongly. Here the second always takes authority away.
//
// # Every input, and how it reads
//
// "Absent" is a field that is not written, or is null. "Unreadable" is a value
// of the wrong type, and for a list also one that lost an entry for its type
// ([manifest.Opt.Dropped]). A value of the right type outside its vocabulary
// is passed on as it is; package governance refuses it.
//
//	Manifest field                   Absent                        Unreadable
//	-------------------------------  ----------------------------  ------------------------------------------
//	authority_level_scale            no scale, no known level      empty scale: no known level, an error
//	  an entry                       -                             an empty name: the scale is unusable
//	units, task_types, agents        no entities                   Declarations.Unreadable: no authority
//	  an entry, or the id of one     (id) an entity named ""       Declarations.Unreadable: no authority
//	authority_level of an entity     sets no ceiling               a level that is not on the scale: no authority
//	grant_ceiling, root or task type no block                      Ceiling.Unreadable: no authority
//	  sources, an entry of it        a block that binds nothing    Ceiling.Unreadable: no authority
//	  sources[].id                   a source named ""             Ceiling.Unreadable: no authority
//	  sources[].authority_level      not declared                  a level that is not on the scale
//	  unit_ref, task_type_ref,       not declared                  a reference that names nothing
//	  agent_ref
//	  mandatory_sources, an entry    nothing is mandatory          Ceiling.Unreadable: no authority
//	task_types[].confidence_         no confidence escalation      not a number: always escalates
//	  threshold
//	authority, unit or root          unit: the root block; root:   every action is denied; the unit's never
//	                                 the defaults of §4.17         falls back on the root's
//	  an action                      the default of §4.17          a permission outside the vocabulary: denied
//	kind                             knowledge                     a kind that can never be eligible
//	load_eligible                    not granted                   not granted (SPEC.md:150)
//	action_scope                     nothing is allowed            nothing is allowed, every deny list is
//	                                                               unreadable; a skill is not eligible
//	  tools, paths, capabilities     nothing is allowed            Tokens.Unreadable: every attempt is refused
//	  deny                           nothing is prohibited         Tokens.Unreadable for the three lists
//	  deny.tools, .paths,            nothing is prohibited         Tokens.Unreadable: every attempt that no
//	  .capabilities                                                readable entry matches is refused
//	  spend                          every purchase is held        every purchase is held
//	  spend.max_spend                every purchase is held        not a number: every purchase is held
//	  spend.currency                 every purchase is held        every purchase is held
//	  spend.allowed_vendors          no vendor                     no vendor
//	steps, an entry of it            a playbook without steps      a step without an id: nothing is enactable
//	  id                             nothing is enactable          nothing is enactable
//	  uses                           an inline step, with action   a unit that does not exist
//	  action                         a unit step, with uses        not declared: without uses not enactable
//	  depends_on, an entry           the step before it            a step that does not exist: not enactable
//	  authority_level                sets no ceiling               a level that is not on the scale
//	  escalation, an entry           no trigger                    an unknown trigger, which always fires
//	  success_condition              ending normally is success    declared: success must be established
//	  on_failure                     abort                         abort, and an error
//	  timeout                        no timeout                    not a duration: not enactable
//
// Three of these had no expression in package governance and were added to it
// for this package: Tokens.Unreadable, Ceiling.Unreadable and
// Declarations.Unreadable. For load_eligible, spend and currency absent and
// unreadable are the same input, because absent already permits nothing.
//
// # What is not here
//
// The specification has no field expires. The validity window of a unit
// (temporal, §4.22) says when its content holds and is no input of package
// governance; the expiry of a grant belongs to a runtime (§3.14).
//
// A field whose name is misspelled is an unknown field, which a parser must
// ignore (SPEC.md:163), so a ceiling or a prohibition under a misspelled name
// is not there for this package. The reader reports a name that is close to a
// known one as near_miss_field, and the report of a manifest is not complete
// without the diagnostics of the reader.
//
// An include of a composition is not resolved. A caller that wants the units
// it supplies composes the manifest first; a caller that does not must say
// that they are missing.
package authority
