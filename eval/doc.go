// Package eval measures how well a manifest routes questions: it asks a list
// of questions with package query and compares the units that come back with
// the units that should.
//
// It is deterministic. It calls no model, opens no file and reads no clock:
// the time is part of the request that the caller gives.
//
// # The file of cases
//
//	cases:
//	  - id: rollback                       # required, unique in the file
//	    question: "How do I roll back?"    # required
//	    expect: [deploy-runbook]           # units that should answer it
//	    not_expect: [ftp-deploy]           # units that must not be among the results
//	    x-dkcp-review: draft               # a model wrote the case, and no person has confirmed it
//
// A case has expect, not_expect or both. Each names units by id. Reading is
// strict: see [Parse].
//
// x-dkcp-review is the field that marks a unit in a manifest, with the value
// for "written by a model". A person who has confirmed the case deletes the
// line. A case with the marker counts in every number, and [Report.Drafts] says
// how many there are.
//
// # The numbers
//
// The place of a unit is its 1-based position in the results of the query, as
// they are returned: after the filters, the budget and the limit. A unit that
// one of them left out has no place, wherever it would have ranked. Equal
// scores do not share a place: the query engine puts them in order (first the
// units without a caution, then declaration order), and that order counts. A
// summary unit that was returned in place of a unit that does not fit the
// budget gives that unit its place, and has the same place under its own id.
//
// A case with expect is ranked. Its rank is the best place of any of its
// expected units: one of them is enough. A case with only not_expect is not
// ranked and does not count in the three numbers below.
//
//   - Hit rate at k: the ranked cases with a rank of k or better, divided by
//     the ranked cases. It is given for k = 1 and k = 3.
//   - Mean reciprocal rank: the sum of 1/rank over the ranked cases, divided by
//     the ranked cases. A case without a rank adds 0. Under the default limit of
//     five results a unit in the sixth place therefore adds 0 and not 1/6.
//   - Misroute: a ranked case whose rank is not 1. A case without a rank is one
//     too, also when the query had no result at all.
//   - Unwanted: a case, ranked or not, with a not_expect unit that has a place.
//     It changes none of the numbers above.
//
// Without a ranked case the hit rates and the mean reciprocal rank do not exist;
// they are not 0 and not 1.
//
// # Two parts
//
// Who changes a manifest until the numbers rise has fitted it to the questions.
// So a case is in one of two parts, see [Case.HeldOut]: a change is made from the
// tuning part only, and the held-out part, about one question in three, shows
// whether it helps with questions that nobody looked at. [Report.Part] gives the
// numbers of one part, and [Compare] the cases that went another way.
//
// [Append] adds cases to a file and changes no other byte of it.
package eval
