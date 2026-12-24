package compose

import (
	"fmt"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// checkPins judges the integrity block of include entry i of source parent
// against the bytes read for source child (SPEC §3.11):
//
//   - no pin declared: unverified;
//   - every declared pin matches: verified;
//   - a declared pin does not match, or cannot be read: failed.
//
// The specification calls an include verified when the hash matches "or"
// the signer does, and failed when a declared pin "is present but does not
// match". With both pins declared and one of them wrong the two sentences
// disagree. A pin is a limit, so every pin that is declared must hold.
//
// A pin that could not be checked proves nothing: with expected_signer
// declared and no signer check configured, the include stays unverified.
//
// A failed pin is an error. With keep set it is a warning instead and the
// entry is marked as a pointer (Options.KeepFailedIncludesAsPointers); why
// is the reason an entry could not be kept, for the end of the error.
func (c *composer) checkPins(parent, i int, inc *manifest.Include, child, record int, keep bool, why string) Integrity {
	path := fmt.Sprintf("composition.includes[%d].integrity", i)
	at := where{source: parent, path: path, line: inc.Line, column: inc.Column}
	if line, column := inc.Integrity.Pos(); line > 0 {
		at.line, at.column = line, column
	}
	name := c.res.Sources[child].ID.Name
	report := func(format string, args ...any) Integrity {
		if keep {
			c.res.Includes[record].Pointer = true
			c.warnf(diag.CompositionIncludeFailed, at,
				format+"; the manifest is not read, and the include is kept as a pointer without units", args...)
			return Failed
		}
		c.errorf(diag.CompositionIntegrityFailed, at, format+"; the manifest is not read%s", append(args, fixed(why))...)
		return Failed
	}
	failed := func(field, expected, observed, reason string) Integrity {
		rec := &c.res.Includes[record]
		rec.Field, rec.Expected, rec.Observed = field, expected, observed
		at.path = path + "." + field
		return report("the include of %q fails its %s pin: %s (expected %q, observed %q)",
			name, field, reason, expected, observed)
	}

	if inc.Integrity.IsInvalid() {
		at.path = path
		c.res.Includes[record].Field = "integrity"
		return report("the integrity block of the include of %q is not a mapping, so its pin is invalid", name)
	}
	block := inc.Integrity.Value()
	hashDeclared, signerDeclared := !block.ManifestHash.IsAbsent(), !block.ExpectedSigner.IsAbsent()
	if !hashDeclared && !signerDeclared {
		at.path = fmt.Sprintf("composition.includes[%d]", i)
		c.infof(diag.CompositionIncludeUnverified, at,
			"the include of %q declares no pin; its units are unverified", name)
		return Unverified
	}

	state := Verified
	data := c.res.Sources[child].data
	if hashDeclared {
		pin := block.ManifestHash.Value()
		written := pin.Algorithm.Or(pin.Algorithm.Raw()) + ":" + pin.Value.Or(pin.Value.Raw())
		declared, err := integrity.Parse(pin.Algorithm.Value(), pin.Value.Value())
		if block.ManifestHash.IsInvalid() || err != nil {
			return failed("manifest_hash", written, "", "the declared hash is not a supported algorithm with a hex digest of the correct length")
		}
		// Parse accepted the algorithm, so Sum cannot fail.
		observed, _ := integrity.Sum(declared.Algorithm, data)
		if observed != declared {
			return failed("manifest_hash", declared.String(), observed.String(), "the digest of the content differs")
		}
	}
	if signerDeclared {
		keyID, set := block.ExpectedSigner.Get()
		switch {
		case !set || keyID == "":
			return failed("expected_signer", block.ExpectedSigner.Raw(), "", "the declared key id is not a string")
		case c.opts.Signer == nil:
			at.path = path + ".expected_signer"
			c.warnf(diag.CompositionSignerNotChecked, at,
				"the include of %q declares expected_signer %q, but no signer check is configured; the include is unverified",
				name, keyID)
			state = Unverified
		default:
			ok, err := c.opts.Signer(c.ctx, c.res.Sources[child].ID, data, keyID)
			if err != nil || !ok {
				return failed("expected_signer", keyID, "", "the manifest has no valid signature from that key")
			}
		}
	}
	return state
}
