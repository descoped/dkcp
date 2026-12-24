package trust

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/descoped/dkcp/internal/semver"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/temporal"
)

// MaxVersionLength is the longest version, in bytes, that the rollback check compares. A longer one is read as a
// version that does not compare.
const MaxVersionLength = 256

// Seen is what a consumer remembers of a manifest for the rollback check: the version and the updated date of that one
// manifest. A field is empty when the manifest had no value there that can be compared. The zero Seen says that no
// manifest was seen before.
//
// The two values belong together. The highest version and the latest date of two different manifests would be a
// manifest that never existed, and the newest real one would then be older than the record of it (finding TR25).
type Seen struct {
	// Version is a version by Semantic Versioning 2.0.0, of at most [MaxVersionLength] bytes.
	Version string
	// Updated is a date or an RFC 3339 time, as temporal.ParseBound reads it.
	Updated string
}

// SeenOf returns the values of a manifest that the rollback check compares. A version that is not a Semantic
// Versioning version and an updated that is not a date are left out.
func SeenOf(m *manifest.Manifest) Seen {
	if m == nil {
		return Seen{}
	}
	s := Seen{Version: m.Version.Or(""), Updated: m.Updated.Or("")}
	if !comparableVersion(s.Version) {
		s.Version = ""
	}
	if !comparableUpdated(s.Updated) {
		s.Updated = ""
	}
	return s
}

// Valid reports whether each value is empty or can be compared: whether s can be the result of [SeenOf].
func (s Seen) Valid() bool {
	return (s.Version == "" || comparableVersion(s.Version)) && (s.Updated == "" || comparableUpdated(s.Updated))
}

func comparableVersion(v string) bool { return len(v) <= MaxVersionLength && semver.Valid(v) }

func comparableUpdated(v string) bool {
	_, err := temporal.ParseBound(v)
	return err == nil
}

// String is s for a person.
func (s Seen) String() string {
	version, updated := "no version that compares", "no updated date"
	if s.Version != "" {
		version = "version " + s.Version
	}
	if s.Updated != "" {
		updated = "updated " + s.Updated
	}
	return version + ", " + updated
}

// Recency is the answer of the rollback check for one signature.
type Recency string

const (
	// RecencyOff: the check was not asked for (Options.CheckRollback).
	RecencyOff Recency = "off"
	// RecencyNotChecked: the check was asked for and could not be made: nothing was verified, the origin is unknown,
	// or the manifest has neither a version nor an updated date that compares and none was seen before.
	RecencyNotChecked Recency = "not_checked"
	// RecencyFirstSeen: no manifest was seen before, so there is nothing this one could be older than.
	RecencyFirstSeen Recency = "first_seen"
	// RecencyNotOlder: the manifest is the last one seen, or a newer one.
	RecencyNotOlder Recency = "not_older"
	// RecencyOlder: the manifest is older than the last one seen, or it lacks the value that would show that it is
	// not.
	RecencyOlder Recency = "older"
)

// Compare says how the presented manifest stands to the last one seen, s (finding T3).
//
//  1. When s has a version, the version decides: a lower one is older, a higher one is newer, and a manifest without a
//     version that compares counts as older, because nothing shows that it is not. Precedence is that of Semantic
//     Versioning; build metadata has none.
//  2. With equal versions, and when s has no version, the updated date decides in the same way: an earlier date is
//     older, and no date counts as older when s has one. Two values that share an instant, such as a date and a time
//     on that day, are not earlier.
//
// Once a history has a version it always has one, and the pair of version and date only rises. An older manifest
// cannot come back by way of one that lacks a value.
func (s Seen) Compare(presented Seen) Recency {
	switch {
	case !s.Valid() || !presented.Valid():
		return RecencyOlder
	case s == Seen{} && presented == Seen{}:
		return RecencyNotChecked
	case s == Seen{}:
		return RecencyFirstSeen
	}
	if s.Version != "" {
		if presented.Version == "" {
			return RecencyOlder
		}
		if c := semver.Compare(presented.Version, s.Version); c != 0 {
			if c < 0 {
				return RecencyOlder
			}
			return RecencyNotOlder
		}
	}
	if s.Updated != "" && (presented.Updated == "" || earlier(presented.Updated, s.Updated)) {
		return RecencyOlder
	}
	return RecencyNotOlder
}

// Next returns what to remember after the presented manifest was accepted: the values of the newer of the two. When
// neither is newer s stays, so that a run with the same manifest changes nothing.
func (s Seen) Next(presented Seen) Seen {
	switch s.Compare(presented) {
	case RecencyFirstSeen:
		return presented
	case RecencyNotOlder:
		if presented.Compare(s) == RecencyOlder {
			return presented
		}
	}
	return s
}

// earlier reports whether all of a lies before b. Both are valid.
func earlier(a, b string) bool {
	x, _ := temporal.ParseBound(a)
	y, _ := temporal.ParseBound(b)
	return x.Last().Before(y.First())
}

// History names what the rollback check needs to know about one verified signature: which record to look up, and what
// to compare with it.
type History struct {
	// ID identifies the sequence of manifests that this one belongs to: a digest of the origin, the algorithm and the
	// public key of the signature, and the project of the manifest. It is 64 hex digits, whatever the parts hold.
	ID string
	// KeyID is the key id of the signature, for a message. It is not part of ID: the signature does not cover it, so
	// whoever delivers the files could start a new history by changing it (finding TR24).
	KeyID string
	// Standing says that the allowlist gives the key standing for the origin. A key without it can be anyone's, so a
	// caller that keeps a bounded number of histories must not let those of such keys take all the room (finding TR26).
	Standing bool
	// Presented are the values of the manifest that was judged.
	Presented Seen
	// Recency is the answer for this signature, and RecencyOff when the check was not asked for.
	Recency Recency
}

// Histories returns the history that each verified signature of the manifest belongs to, in envelope order, or none
// when the manifest has no history: nothing verified, the decision was made without the parsed manifest, or the origin
// is unknown. A signature from a revoked key has none.
//
// Every verified signature has its own history, not only the one that determined the tier: whoever delivers the files
// can take the determining one away (finding TR26).
func (d Decision) Histories() []History {
	if d.model == nil || !d.Origin.Known() {
		return nil
	}
	var out []History
	presented := SeenOf(d.model)
	for i := range d.Candidates {
		c := &d.Candidates[i]
		if c.history == "" {
			continue
		}
		out = append(out, History{ID: c.history, KeyID: c.KeyID, Standing: c.Standing, Presented: presented, Recency: c.Recency})
	}
	return out
}

// historyID is [History.ID]. Each part is written with its length before it, so that no two lists of parts give one
// text.
func historyID(origin string, c *Candidate, m *manifest.Manifest) string {
	h := sha256.New()
	io.WriteString(h, "dkcp rollback history 1\n")
	for _, part := range []string{origin, c.Algorithm, c.PublicKey, m.Project.Or("")} {
		fmt.Fprintf(h, "%d:%s\n", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// checkRollback sets the recency of every verified candidate that has a history. It returns false when the caller did
// not say what was seen before, or said something that cannot be compared.
func (d *Decision) checkRollback(seen map[string]Seen) bool {
	presented := SeenOf(d.model)
	for i := range d.Candidates {
		c := &d.Candidates[i]
		if c.Checked != signature.StatusVerified || c.Revoked {
			continue
		}
		if c.history == "" {
			c.Recency = RecencyNotChecked // The origin is unknown.
			continue
		}
		last, told := seen[c.history]
		if !told || !last.Valid() {
			return false
		}
		c.Recency, c.last = last.Compare(presented), last
	}
	return true
}

// olderText says to a person why the candidate is older. The values are versions and dates that were read as such, so
// they hold no other text of the manifest.
func (c *Candidate) olderText(m *manifest.Manifest) string {
	return fmt.Sprintf("a newer manifest of this project was accepted before from the same origin and key (%s); this one "+
		"has %s", c.last, SeenOf(m))
}

// notCheckedText says to a person why the rollback check of a signed manifest was not made.
func notCheckedText(origin Origin) string {
	if !origin.Known() {
		return "the origin is unknown, so it cannot be told whether the manifest is older than one seen before"
	}
	return "the manifest has neither a Semantic Versioning version nor an updated date, so it cannot be told whether it is " +
		"older than one seen before"
}
