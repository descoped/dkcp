package netguard

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"strings"
	"testing"
)

const vectorFile = "../../conformance/proposed/vectors/address-classification.json"

// The number of vectors the file holds. A test that reads fewer has lost
// cases.
const wantAddressVectors = 105

type addressVector struct {
	Name    string  `json:"-"`
	Address string  `json:"address"`
	Allowed bool    `json:"allowed"`
	Reason  *string `json:"reason"`
	Range   *string `json:"range"`
}

func readAddressVectors(t *testing.T) []addressVector {
	t.Helper()
	data, err := os.ReadFile(vectorFile)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []addressVector `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file.Vectors
}

// Rule: only a globally routable unicast address is allowed, and a refusal
// names its reason (finding T7).
func TestConformanceAddressVectors(t *testing.T) {
	ran := 0
	for _, v := range readAddressVectors(t) {
		t.Run(v.Address, func(t *testing.T) {
			addr, err := netip.ParseAddr(v.Address)
			if err != nil {
				t.Fatal(err)
			}
			got := Classify(addr)
			if got.Allowed != v.Allowed {
				t.Fatalf("Allowed = %v (%s), want %v", got.Allowed, got.Reason, v.Allowed)
			}
			wantReason, wantRange := "", ""
			if v.Reason != nil {
				wantReason = *v.Reason
			}
			if v.Range != nil {
				wantRange = *v.Range
			}
			if got.Reason != wantReason {
				t.Errorf("Reason = %q, want %q", got.Reason, wantReason)
			}
			gotRange := ""
			if got.Range.IsValid() {
				gotRange = got.Range.String()
			}
			if gotRange != wantRange {
				t.Errorf("Range = %q, want %q", gotRange, wantRange)
			}
			if got.Allowed == (got.Reason != "") {
				t.Errorf("an allowed verdict has no reason and a refusal has one: %+v", got)
			}
		})
		ran++
	}
	if ran != wantAddressVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantAddressVectors)
	}
}

// Rule: every refused range and every reason code has at least one vector.
func TestEveryRangeAndReasonHasAVector(t *testing.T) {
	vectors := readAddressVectors(t)
	var addrs []netip.Addr
	reasons := map[string]bool{}
	for _, v := range vectors {
		addr, err := netip.ParseAddr(v.Address)
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, addr.WithZone(""))
		if v.Reason != nil {
			reasons[*v.Reason] = true
		}
	}
	prefixes := []netip.Prefix{ipv4Mapped, nat64, ipv4Compatible, globalUnicast}
	for _, blk := range append(append([]block{}, ipv4Blocks...), ipv6Blocks...) {
		prefixes = append(prefixes, blk.prefix)
	}
	checked := 0
	for _, p := range prefixes {
		found := false
		for _, a := range addrs {
			if p.Contains(a) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no vector inside %s", p)
		}
		checked++
	}
	if want := len(ipv4Blocks) + len(ipv6Blocks) + 4; checked != want {
		t.Fatalf("checked %d ranges, want %d", checked, want)
	}
	for _, r := range []string{
		ReasonUnspecified, ReasonLoopback, ReasonPrivate, ReasonCGNAT, ReasonLinkLocal, ReasonUniqueLocal,
		ReasonMulticast, ReasonBroadcast, ReasonDocumentation, ReasonBenchmarking, ReasonSpecialPurpose,
		ReasonReserved, ReasonIPv4Compatible, ReasonZone,
	} {
		if !reasons[r] {
			t.Errorf("no vector with reason %s", r)
		}
	}
}

// Rule: the tables are well formed: each range is canonical, has a reason
// and a source, and no range is hidden behind a wider one before it.
func TestBlockTables(t *testing.T) {
	for name, table := range map[string][]block{"ipv4": ipv4Blocks, "ipv6": ipv6Blocks} {
		for i, blk := range table {
			if blk.prefix != blk.prefix.Masked() {
				t.Errorf("%s: %s is not a canonical prefix", name, blk.prefix)
			}
			if blk.reason == "" || blk.name == "" || !strings.Contains(blk.source, "RFC") {
				t.Errorf("%s: %s lacks a reason, a name or an RFC", name, blk.prefix)
			}
			if (name == "ipv4") != blk.prefix.Addr().Is4() {
				t.Errorf("%s: %s is in the wrong table", name, blk.prefix)
			}
			for _, earlier := range table[:i] {
				if earlier.prefix.Bits() <= blk.prefix.Bits() && earlier.prefix.Contains(blk.prefix.Addr()) {
					t.Errorf("%s: %s can never match, %s stands before it", name, blk.prefix, earlier.prefix)
				}
			}
		}
	}
}

// Rule: the zero Addr is refused, never allowed by default.
func TestClassifyInvalid(t *testing.T) {
	v := Classify(netip.Addr{})
	if v.Allowed || v.Reason != ReasonInvalid {
		t.Fatalf("zero Addr: %+v", v)
	}
	if v.String() != ReasonInvalid || (Verdict{Allowed: true}).String() != "allowed" {
		t.Errorf("String: %q", v.String())
	}
}

// Rule: every IPv4 address has the same verdict in its IPv4-mapped form.
func TestMappedMatchesIPv4(t *testing.T) {
	ran := 0
	for _, v := range readAddressVectors(t) {
		addr, err := netip.ParseAddr(v.Address)
		if err != nil || !addr.Is4() {
			continue
		}
		mapped := netip.AddrFrom16(addr.As16())
		if !mapped.Is4In6() {
			t.Fatalf("%s: not mapped", mapped)
		}
		if got, want := Classify(mapped), Classify(addr); got != want {
			t.Errorf("%s: %+v, want %+v", mapped, got, want)
		}
		ran++
	}
	if ran != 51 {
		t.Fatalf("ran %d IPv4 vectors, want 50", ran)
	}
}

// Rule: Control refuses by the address the connection goes to and returns
// the reason as a code.
func TestControl(t *testing.T) {
	cases := []struct {
		network, address, code string
	}{
		{"tcp4", "8.8.8.8:443", ""},
		{"tcp6", "[2606:4700:4700::1111]:443", ""},
		{"tcp4", "127.0.0.1:443", ReasonLoopback},
		{"tcp4", "10.1.2.3:8443", ReasonPrivate},
		{"tcp4", "169.254.169.254:80", ReasonLinkLocal},
		{"tcp4", "100.64.0.1:443", ReasonCGNAT},
		{"tcp4", "0.0.0.0:443", ReasonUnspecified},
		{"tcp6", "[::1]:443", ReasonLoopback},
		{"tcp6", "[::ffff:127.0.0.1]:443", ReasonLoopback},
		{"tcp6", "[fe80::1%en0]:443", ReasonLinkLocal},
		{"tcp6", "[fd00::1]:443", ReasonUniqueLocal},
		{"tcp6", "[64:ff9b::7f00:1]:443", ReasonLoopback},
		{"tcp", "example.com:443", ReasonInvalid},
		{"unix", "/var/run/docker.sock", ReasonInvalid},
		{"tcp4", "", ReasonInvalid},
		{"tcp4", "127.0.0.1", ReasonInvalid},
	}
	for _, c := range cases {
		err := Control(c.network, c.address, nil)
		if c.code == "" {
			if err != nil {
				t.Errorf("%s: refused: %v", c.address, err)
			}
			continue
		}
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%s: error = %v, want code %s", c.address, err, c.code)
			continue
		}
		if e.Error() == "" || !strings.HasPrefix(e.Error(), c.code) {
			t.Errorf("%s: message %q does not start with the code", c.address, e.Error())
		}
	}
}

// Rule: no address panics, and a refusal always has a reason.
func FuzzClassify(f *testing.F) {
	for _, v := range []string{"127.0.0.1", "::1", "::ffff:10.0.0.1", "64:ff9b::1", "2001:db8::1", "fe80::1%x", "8.8.8.8"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, s string) {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return
		}
		v := Classify(addr)
		if v.Allowed == (v.Reason != "") {
			t.Fatalf("%s: %+v", s, v)
		}
		if v.Allowed {
			// What the guard allows, the standard library must agree is a
			// global unicast address and not a private one.
			u := addr.Unmap()
			if !u.IsGlobalUnicast() || u.IsPrivate() || u.IsLoopback() || u.IsLinkLocalUnicast() || u.IsMulticast() || u.IsUnspecified() {
				t.Fatalf("%s allowed, but the standard library says it is not global", s)
			}
		}
	})
}
