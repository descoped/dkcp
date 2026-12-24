// Package netguard is the address guard for remote fetches (SPEC §14.3).
//
// A manifest may name any URL, and a URL may resolve to any address. Without
// a guard, fetching a manifest lets its author reach hosts that only the
// fetching machine can reach: the loopback interface, the local network, a
// cloud metadata service (server-side request forgery). The guard refuses
// every address that is not a globally routable unicast address.
//
// The check is made on the address a connection is being made to, at connect
// time (Control). A check on a DNS answer before connecting can be passed by
// a name that resolves to a public address first and to a private one a
// moment later (DNS rebinding); a check at connect time cannot, and it
// applies to every redirect hop without further code.
//
// The address set is wider than the list in SPEC §14.3: it is the IANA
// special-purpose address registries (finding T7 in docs/spec-findings.md).
package netguard

import (
	"fmt"
	"net/netip"
)

// Reason codes of a refused address. They are stable; tests and other
// programs may match them.
const (
	// ReasonInvalid: the value is not an IP address.
	ReasonInvalid = "address_invalid"
	// ReasonUnspecified: the address is in 0.0.0.0/8 ("this network") or is ::.
	ReasonUnspecified = "address_unspecified"
	// ReasonLoopback: the address is in 127.0.0.0/8 or is ::1.
	ReasonLoopback = "address_loopback"
	// ReasonPrivate: the address is in a private-use range of RFC 1918.
	ReasonPrivate = "address_private"
	// ReasonCGNAT: the address is in the shared address space of carrier-grade
	// NAT, 100.64.0.0/10.
	ReasonCGNAT = "address_cgnat"
	// ReasonLinkLocal: the address is link-local: 169.254.0.0/16 or fe80::/10.
	ReasonLinkLocal = "address_link_local"
	// ReasonUniqueLocal: the address is an IPv6 unique local address, fc00::/7.
	ReasonUniqueLocal = "address_unique_local"
	// ReasonMulticast: the address is a multicast address: 224.0.0.0/4 or
	// ff00::/8.
	ReasonMulticast = "address_multicast"
	// ReasonBroadcast: the address is the limited broadcast address
	// 255.255.255.255.
	ReasonBroadcast = "address_broadcast"
	// ReasonDocumentation: the address is in a range reserved for documentation.
	ReasonDocumentation = "address_documentation"
	// ReasonBenchmarking: the address is in a range reserved for benchmarking of
	// network devices.
	ReasonBenchmarking = "address_benchmarking"
	// ReasonSpecialPurpose: the address is in another range of the IANA
	// special-purpose registries (protocol assignments, anycast services,
	// translation and tunnelling prefixes).
	ReasonSpecialPurpose = "address_special_purpose"
	// ReasonReserved: the address is in 240.0.0.0/4, reserved for future use, or
	// is an IPv6 address outside the global unicast space 2000::/3 that no other
	// reason covers.
	ReasonReserved = "address_reserved"
	// ReasonIPv4Compatible: the address is a deprecated IPv4-compatible IPv6
	// address (::a.b.c.d), and no other reason covers the embedded IPv4 address.
	ReasonIPv4Compatible = "address_ipv4_compatible"
	// ReasonZone: the address has an IPv6 zone and would otherwise be allowed. A
	// zone selects a local interface; a global address has none.
	ReasonZone = "address_zone"
)

// Verdict is the result of Classify.
type Verdict struct {
	// Allowed is true only for a globally routable unicast address.
	Allowed bool
	// Reason is the reason code of a refusal, and "" when Allowed.
	Reason string
	// Range is the registry range the address falls in, when the refusal
	// comes from one. It is the zero Prefix otherwise.
	Range netip.Prefix
}

// String returns "allowed" or the reason code.
func (v Verdict) String() string {
	if v.Allowed {
		return "allowed"
	}
	return v.Reason
}

// block is one refused range.
type block struct {
	prefix netip.Prefix
	reason string
	name   string
	source string
}

func b(prefix, reason, name, source string) block {
	return block{netip.MustParsePrefix(prefix), reason, name, source}
}

// ipv4Blocks is the IANA IPv4 Special-Purpose Address Registry (RFC 6890 as
// updated by RFC 8190) with IPv4 multicast added. The first match wins, so a
// narrower range stands before the range that contains it.
//
// Every range of the registry is refused, also the few the registry marks
// globally reachable (the anycast addresses 192.0.0.9 and 192.0.0.10, AS112
// and AMT): each is the address of one protocol's service, and no manifest
// is served from it.
var ipv4Blocks = []block{
	b("0.0.0.0/8", ReasonUnspecified, "this network", "RFC 791 §3.2; 0.0.0.0/32 this host, RFC 1122 §3.2.1.3"),
	b("10.0.0.0/8", ReasonPrivate, "private use", "RFC 1918"),
	b("100.64.0.0/10", ReasonCGNAT, "shared address space (carrier-grade NAT)", "RFC 6598"),
	b("127.0.0.0/8", ReasonLoopback, "loopback", "RFC 1122 §3.2.1.3"),
	b("169.254.0.0/16", ReasonLinkLocal, "link-local", "RFC 3927"),
	b("172.16.0.0/12", ReasonPrivate, "private use", "RFC 1918"),
	// Holds 192.0.0.0/29 (DS-Lite, RFC 7335), 192.0.0.8 (dummy address,
	// RFC 7600), 192.0.0.9 (PCP anycast, RFC 7723), 192.0.0.10 (TURN
	// anycast, RFC 8155) and 192.0.0.170-171 (NAT64 discovery, RFC 7050).
	b("192.0.0.0/24", ReasonSpecialPurpose, "IETF protocol assignments", "RFC 6890 §2.1"),
	b("192.0.2.0/24", ReasonDocumentation, "documentation (TEST-NET-1)", "RFC 5737"),
	b("192.31.196.0/24", ReasonSpecialPurpose, "AS112-v4", "RFC 7535"),
	b("192.52.193.0/24", ReasonSpecialPurpose, "AMT", "RFC 7450"),
	b("192.88.99.0/24", ReasonSpecialPurpose, "6to4 relay anycast, deprecated", "RFC 7526"),
	b("192.168.0.0/16", ReasonPrivate, "private use", "RFC 1918"),
	b("192.175.48.0/24", ReasonSpecialPurpose, "direct delegation AS112 service", "RFC 7534"),
	b("198.18.0.0/15", ReasonBenchmarking, "benchmarking", "RFC 2544"),
	b("198.51.100.0/24", ReasonDocumentation, "documentation (TEST-NET-2)", "RFC 5737"),
	b("203.0.113.0/24", ReasonDocumentation, "documentation (TEST-NET-3)", "RFC 5737"),
	b("224.0.0.0/4", ReasonMulticast, "multicast", "RFC 5771"),
	b("255.255.255.255/32", ReasonBroadcast, "limited broadcast", "RFC 919 §7, RFC 8190"),
	b("240.0.0.0/4", ReasonReserved, "reserved for future use", "RFC 1112 §4"),
}

// ipv6Blocks is the IANA IPv6 Special-Purpose Address Registry (RFC 6890 as
// updated by RFC 8190) with IPv6 multicast and the deprecated site-local
// prefix added. The first match wins. Three ranges that embed an IPv4
// address are handled in classify6 and are not in this table:
// ::ffff:0:0/96, 64:ff9b::/96 and ::/96.
var ipv6Blocks = []block{
	b("::/128", ReasonUnspecified, "unspecified address", "RFC 4291 §2.5.2"),
	b("::1/128", ReasonLoopback, "loopback", "RFC 4291 §2.5.3"),
	b("64:ff9b:1::/48", ReasonSpecialPurpose, "local-use IPv4/IPv6 translation", "RFC 8215"),
	b("100::/64", ReasonSpecialPurpose, "discard-only", "RFC 6666"),
	b("2001:2::/48", ReasonBenchmarking, "benchmarking", "RFC 5180"),
	// Holds Teredo 2001::/32 (RFC 4380), the anycast addresses 2001:1::1
	// (PCP, RFC 7723), 2001:1::2 (TURN, RFC 8155) and 2001:1::3 (DNS-SD
	// SRP, RFC 9665), AMT 2001:3::/32 (RFC 7450), AS112-v6 2001:4:112::/48
	// (RFC 7535), ORCHID 2001:10::/28 (RFC 4843), ORCHIDv2 2001:20::/28
	// (RFC 7343) and DRIP 2001:30::/28 (RFC 9374).
	b("2001::/23", ReasonSpecialPurpose, "IETF protocol assignments", "RFC 2928"),
	b("2001:db8::/32", ReasonDocumentation, "documentation", "RFC 3849"),
	b("2002::/16", ReasonSpecialPurpose, "6to4", "RFC 3056"),
	b("2620:4f:8000::/48", ReasonSpecialPurpose, "direct delegation AS112 service", "RFC 7534"),
	b("3fff::/20", ReasonDocumentation, "documentation", "RFC 9637"),
	b("5f00::/16", ReasonSpecialPurpose, "segment routing (SRv6) SIDs", "RFC 9602"),
	b("fc00::/7", ReasonUniqueLocal, "unique local", "RFC 4193"),
	b("fe80::/10", ReasonLinkLocal, "link-local unicast", "RFC 4291 §2.5.6"),
	b("fec0::/10", ReasonReserved, "site-local, deprecated", "RFC 3879"),
	b("ff00::/8", ReasonMulticast, "multicast", "RFC 4291 §2.7"),
}

var (
	// ipv4Mapped is ::ffff:0:0/96 (RFC 4291 §2.5.5.2). A connection to such
	// an address is an IPv4 connection to the embedded address.
	ipv4Mapped = netip.MustParsePrefix("::ffff:0:0/96")
	// nat64 is the well-known prefix 64:ff9b::/96 (RFC 6052). A translator
	// forwards the connection to the embedded IPv4 address, so that address
	// decides; refusing the whole prefix would cut off IPv6-only networks.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
	// ipv4Compatible is ::/96 (RFC 4291 §2.5.5.1, deprecated).
	ipv4Compatible = netip.MustParsePrefix("::/96")
	// globalUnicast is the only IPv6 space IANA has delegated for global
	// unicast (RFC 3513 §4, the IANA IPv6 address space registry). The rest
	// is reserved by the IETF.
	globalUnicast = netip.MustParsePrefix("2000::/3")
)

// Classify reports whether addr is a globally routable unicast address, and
// if not, why. It refuses loopback, private, link-local, unique local,
// carrier-grade NAT, multicast, broadcast, documentation, benchmarking and
// every other range of the IANA special-purpose registries, and any IPv6
// address outside 2000::/3.
//
// An IPv6 address that carries an IPv4 address the connection would go to
// is classified by that IPv4 address: IPv4-mapped (::ffff:a.b.c.d) and the
// NAT64 well-known prefix (64:ff9b::a.b.c.d). A deprecated IPv4-compatible
// address (::a.b.c.d) is refused in every case, with the reason of the
// embedded address when that has one.
func Classify(addr netip.Addr) Verdict {
	if !addr.IsValid() {
		return Verdict{Reason: ReasonInvalid}
	}
	zoned := addr.Zone() != ""
	addr = addr.WithZone("")
	var v Verdict
	switch {
	case addr.Is4():
		v = classify4(addr)
	case addr.Is4In6():
		v = classify4(addr.Unmap())
	default:
		v = classify6(addr)
	}
	if v.Allowed && zoned {
		return Verdict{Reason: ReasonZone}
	}
	return v
}

func classify4(addr netip.Addr) Verdict {
	for _, blk := range ipv4Blocks {
		if blk.prefix.Contains(addr) {
			return Verdict{Reason: blk.reason, Range: blk.prefix}
		}
	}
	return Verdict{Allowed: true}
}

func classify6(addr netip.Addr) Verdict {
	if nat64.Contains(addr) {
		return classify4(embedded4(addr))
	}
	for _, blk := range ipv6Blocks {
		if blk.prefix.Contains(addr) {
			return Verdict{Reason: blk.reason, Range: blk.prefix}
		}
	}
	if ipv4Compatible.Contains(addr) {
		if v := classify4(embedded4(addr)); !v.Allowed {
			return v
		}
		return Verdict{Reason: ReasonIPv4Compatible, Range: ipv4Compatible}
	}
	if !globalUnicast.Contains(addr) {
		return Verdict{Reason: ReasonReserved}
	}
	return Verdict{Allowed: true}
}

// embedded4 returns the IPv4 address in the last four bytes of an IPv6
// address.
func embedded4(addr netip.Addr) netip.Addr {
	a := addr.As16()
	return netip.AddrFrom4([4]byte{a[12], a[13], a[14], a[15]})
}

// Error is a refusal by the guard or by the client NewClient returns. Code
// is stable; the message may change.
type Error struct {
	// Code is a Reason code for a refused address, or one of the Code
	// constants of the client.
	Code string
	// Addr is the refused address, when the refusal is about one.
	Addr netip.Addr
	// Detail says more for a person. It is never matched by tests.
	Detail string
	// Err is the underlying error, when there is one: the error of the TLS
	// handshake for CodeTLS.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	msg := e.Code
	switch {
	case e.Addr.IsValid() && e.Detail != "":
		msg = fmt.Sprintf("%s: %s (%s)", e.Code, e.Addr, e.Detail)
	case e.Addr.IsValid():
		msg = fmt.Sprintf("%s: %s", e.Code, e.Addr)
	case e.Detail != "":
		msg = fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }

// describe names the range of a refusal for the Detail of an Error.
func describe(v Verdict) string {
	if !v.Range.IsValid() {
		return ""
	}
	for _, table := range [][]block{ipv4Blocks, ipv6Blocks} {
		for _, blk := range table {
			if blk.prefix == v.Range {
				return fmt.Sprintf("%s, %s, %s", blk.prefix, blk.name, blk.source)
			}
		}
	}
	return v.Range.String()
}
