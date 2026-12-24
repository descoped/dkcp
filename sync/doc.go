// Package sync keeps the computed fields of a manifest true: the fields
// whose value follows from the files the manifest describes. It has no model
// and opens no network connection.
//
// The computed fields are, on a unit:
//
//   - content_hash, the digest of the file or directory (package
//     integrity). HashAll gives every local unit one, HashExisting only
//     refreshes those that are declared. The declared algorithm is kept; a
//     new hash is SHA-256.
//   - hints.size_bytes, the size of the file, or for a directory the sum of
//     the sizes of the files its digest covers.
//   - hints.token_estimate, the size divided by four, rounded up, with
//     hints.token_estimate_method "estimated". An estimate with another
//     method is never overwritten; it is reported.
//
// and at the root:
//
//   - hints.total_token_estimate, the sum of the estimates of the units;
//   - hints.unit_count, the number of units;
//   - updated, the UTC date of the clock given, only when the run changed
//     something else.
//
// A sync never writes validated: it says that a person confirmed the content.
// When a declared hash did not match, the content changed after it was
// confirmed, and the unit gets the extension field x-dkcp-review with the
// value "changed". For a file without a declared hash a declared size that
// differs says the same. A marker that is there is neither replaced nor
// removed; when its value is not one this package knows, the unit is left as
// it is, so that the value that does not match still shows the change.
//
// NewPlan reads the files and returns the changes; Plan.Apply returns the
// new bytes. Nothing in this package writes a file. Every edit goes through
// package yamledit, so comments, order, quoting and line endings stay, and a
// second run on the result has nothing to change.
//
// NewAcceptance is the other half of the review marker. It plans the changes
// that record that a person confirmed a unit: the marker goes and validated
// gets the date. Nothing else in dkcp removes a marker. A person who gives the
// digest of what they read (AcceptOptions.Digest) confirms that content and
// no later one.
//
// NewDrafting, NewTuning and NewSummaries plan the changes that write into the manifest
// what a model drafted. The package never calls one: it takes the drafted
// fields or the content of the summary. Every unit they write has a marker,
// and none of them makes a unit more open than it was.
//
// A signature over the manifest does not cover the new bytes. A manifest is
// signed after it is synced.
package sync
