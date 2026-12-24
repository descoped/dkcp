package governance

import (
	"math"
	"slices"
)

// Spend is a declared action_scope.spend (SPEC §4.3a.1).
type Spend struct {
	// MaxSpend is the cap for one purchase, in Currency.
	MaxSpend OptNumber
	// Currency is the currency of MaxSpend, "" when absent.
	Currency string
	// AllowedVendors is the vendor allowlist. Nil and empty both allow no
	// vendor.
	AllowedVendors []string
}

// Purchase is one purchase a procedure wants to make.
type Purchase struct {
	Vendor   string
	Amount   float64
	Currency string
}

// SpendDecision is the outcome of adjudicating one purchase. The zero value
// is a held purchase.
type SpendDecision struct {
	// Within is true only when every rule passes: the purchase is within
	// the declared spend. It is the field that lets a purchase through, so
	// its zero value does not.
	Within bool
	// Codes lists every rule that holds the purchase.
	Codes []Code
}

// Held reports whether the purchase is held: not every rule passed, or the
// value is not the outcome of [AdjudicatePurchase]. A held purchase is one a
// grant may let through (SPEC.md:1955-1958), unlike a deny.
func (d SpendDecision) Held() bool { return !d.Within }

// AdjudicatePurchase applies SPEC.md:1928-1937 to one purchase: it is held
// when the skill declares no spend, the vendor is not in allowed_vendors,
// the amount exceeds max_spend, or the currency is not the declared one.
// Currencies are compared as exact strings and never converted.
//
// Each sub-field of spend is optional in the spec. An absent sub-field
// permits nothing: no allowed_vendors allows no vendor, no max_spend allows
// no amount, no currency matches no currency. A negative, infinite or
// not-a-number amount or cap is held. So is every purchase against a list of
// more than MaxVendors vendors, which is not read.
//
// A decision that is not held says nothing about whether a payment
// succeeded, and a session budget still applies.
func AdjudicatePurchase(s *Spend, p Purchase) SpendDecision {
	var codes []Code
	if s == nil {
		return SpendDecision{Codes: []Code{CodeSpendUndeclared}}
	}
	switch {
	case len(s.AllowedVendors) > MaxVendors:
		codes = append(codes, CodeSpendLimit)
	case !slices.Contains(s.AllowedVendors, p.Vendor):
		codes = append(codes, CodeSpendVendor)
	}
	bad := func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) || v < 0 }
	switch {
	case !s.MaxSpend.Set:
		codes = append(codes, CodeSpendCapUndeclared)
	case bad(p.Amount) || bad(s.MaxSpend.Value):
		codes = append(codes, CodeSpendAmountInvalid)
	case p.Amount > s.MaxSpend.Value:
		codes = append(codes, CodeSpendOverMax)
	}
	if s.Currency == "" || p.Currency != s.Currency {
		codes = append(codes, CodeSpendCurrency)
	}
	return SpendDecision{Within: len(codes) == 0, Codes: codes}
}
