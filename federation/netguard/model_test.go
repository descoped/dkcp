package netguard

import (
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"testing"
)

// The model is a second statement of the address rule, written from the
// reason codes and the registries and not from the tables of classify.go:
// it tests the number of an address with shifts and compares, where the
// code asks netip.Prefix. A difference between the two is a defect in one
// of them.

// net24 is the number of the /24 network a.b.c.0.
func net24(a, b, c uint32) uint32 { return a<<16 | b<<8 | c }

// model4 returns the reason an IPv4 address is refused for, or "".
func model4(x uint32) string {
	switch {
	case x>>24 == 0:
		return ReasonUnspecified
	case x>>24 == 10:
		return ReasonPrivate
	case x>>22 == 100<<2|1: // 100.64.0.0/10
		return ReasonCGNAT
	case x>>24 == 127:
		return ReasonLoopback
	case x>>16 == 169<<8|254:
		return ReasonLinkLocal
	case x>>20 == 172<<4|1: // 172.16.0.0/12
		return ReasonPrivate
	case x>>8 == net24(192, 0, 0):
		return ReasonSpecialPurpose
	case x>>8 == net24(192, 0, 2):
		return ReasonDocumentation
	case x>>8 == net24(192, 31, 196):
		return ReasonSpecialPurpose
	case x>>8 == net24(192, 52, 193):
		return ReasonSpecialPurpose
	case x>>8 == net24(192, 88, 99):
		return ReasonSpecialPurpose
	case x>>16 == 192<<8|168:
		return ReasonPrivate
	case x>>8 == net24(192, 175, 48):
		return ReasonSpecialPurpose
	case x>>17 == (198<<8|18)>>1: // 198.18.0.0/15
		return ReasonBenchmarking
	case x>>8 == net24(198, 51, 100):
		return ReasonDocumentation
	case x>>8 == net24(203, 0, 113):
		return ReasonDocumentation
	case x>>28 == 0xe:
		return ReasonMulticast
	case x == 0xffffffff:
		return ReasonBroadcast
	case x>>28 == 0xf:
		return ReasonReserved
	}
	return ""
}

// model6 returns the reason an IPv6 address, given as its two halves, is
// refused for, or "".
func model6(hi, lo uint64) string {
	low4 := uint32(lo)
	switch {
	case hi == 0 && lo>>32 == 0xffff: // IPv4-mapped
		return model4(low4)
	case hi == 0x0064ff9b00000000 && lo>>32 == 0: // NAT64 well-known prefix
		return model4(low4)
	case hi == 0 && lo == 0:
		return ReasonUnspecified
	case hi == 0 && lo == 1:
		return ReasonLoopback
	case hi>>16 == 0x0064ff9b0001: // 64:ff9b:1::/48
		return ReasonSpecialPurpose
	case hi == 0x0100000000000000: // 100::/64
		return ReasonSpecialPurpose
	case hi>>16 == 0x200100020000: // 2001:2::/48
		return ReasonBenchmarking
	case hi>>41 == 0x20010000_00000000>>41: // 2001::/23
		return ReasonSpecialPurpose
	case hi>>32 == 0x20010db8:
		return ReasonDocumentation
	case hi>>48 == 0x2002:
		return ReasonSpecialPurpose
	case hi>>16 == 0x2620004f8000: // 2620:4f:8000::/48
		return ReasonSpecialPurpose
	case hi>>44 == 0x3fff0: // 3fff::/20
		return ReasonDocumentation
	case hi>>48 == 0x5f00:
		return ReasonSpecialPurpose
	case hi>>57 == 0xfc>>1: // fc00::/7
		return ReasonUniqueLocal
	case hi>>54 == 0xfe80>>6: // fe80::/10
		return ReasonLinkLocal
	case hi>>54 == 0xfec0>>6: // fec0::/10
		return ReasonReserved
	case hi>>56 == 0xff:
		return ReasonMulticast
	case hi == 0 && lo>>32 == 0: // IPv4-compatible, deprecated
		if reason := model4(low4); reason != "" {
			return reason
		}
		return ReasonIPv4Compatible
	case hi>>61 != 1: // outside 2000::/3
		return ReasonReserved
	}
	return ""
}

// modelAddr builds the address the fuzz arguments name and the reason the
// model refuses it for.
func modelAddr(hi, lo uint64, v4, zoned bool) (netip.Addr, string) {
	if v4 {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(lo))
		// An IPv4 address has no zone.
		return netip.AddrFrom4(b), model4(uint32(lo))
	}
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], hi)
	binary.BigEndian.PutUint64(b[8:], lo)
	addr, reason := netip.AddrFrom16(b), model6(hi, lo)
	if zoned {
		addr = addr.WithZone("eth0")
		if reason == "" {
			reason = ReasonZone
		}
	}
	return addr, reason
}

// agreesWithModel compares Classify and Control with the model for one
// address.
func agreesWithModel(t *testing.T, hi, lo uint64, v4, zoned bool) {
	t.Helper()
	addr, want := modelAddr(hi, lo, v4, zoned)
	v := Classify(addr)
	if v.Reason != want || v.Allowed != (want == "") {
		t.Fatalf("Classify(%s) = %+v, the model says %q", addr, v, want)
	}
	if v.Range.IsValid() {
		// The range that decides holds the address, or the IPv4 address
		// embedded in it.
		plain := addr.WithZone("")
		if !v.Range.Contains(plain) && !v.Range.Contains(plain.Unmap()) && !v.Range.Contains(embedded4(plain)) {
			t.Fatalf("Classify(%s): the range %s does not hold the address", addr, v.Range)
		}
	}
	// The guard at connect time gives the same answer, as the address and
	// port the dialer passes it.
	err := Control("tcp", netip.AddrPortFrom(addr, 443).String(), nil)
	if got := Code(err); got != want {
		t.Fatalf("Control(%s) = %v (code %q), the model says %q", addr, err, got, want)
	}
}

// modelSeeds are addresses at the edges of the ranges, as the two halves of
// an IPv6 address; the low 32 bits are also used as an IPv4 address.
var modelSeeds = [][2]uint64{
	{0, 0}, {0, 1}, {0, 2}, {0, 0xffff_7f000001}, {0, 0xffff_08080808}, {0, 0x08080808}, {0, 0x0a000001},
	{0x0064ff9b00000000, 0x7f000001}, {0x0064ff9b00000000, 0x08080808}, {0x0064ff9b00010000, 1},
	{0x0064ff9b00000000, 0x1_00000000}, {0x0100000000000000, 1}, {0x0100000000000001, 0},
	{0x2001000000000000, 1}, {0x200101ff00000000, 0}, {0x2001020000000000, 0}, {0x2001000200000000, 0},
	{0x20010db800000000, 1}, {0x20010db900000000, 0}, {0x2002000000000000, 0}, {0x2003000000000000, 0},
	{0x2620004f80000000, 0}, {0x2620004f80010000, 0}, {0x3fff000000000000, 0}, {0x3fff100000000000, 0},
	{0x3fffffffffffffff, ^uint64(0)}, {0x4000000000000000, 0}, {0x1fffffffffffffff, ^uint64(0)},
	{0x5f00000000000000, 0}, {0xfc00000000000000, 0}, {0xfdffffffffffffff, 0}, {0xfe80000000000000, 1},
	{0xfebfffffffffffff, 0}, {0xfec0000000000000, 0}, {0xff02000000000000, 1}, {0x2a00145040010000, 0x200e},
	{0, 0x64400000}, {0, 0x647fffff}, {0, 0x64800000}, {0, 0xac100000}, {0, 0xac1fffff}, {0, 0xac200000},
	{0, 0xc0000000}, {0, 0xc0000200}, {0, 0xc01fc400}, {0, 0xc034c100}, {0, 0xc0586300}, {0, 0xc0a80001},
	{0, 0xc0af3000}, {0, 0xc6120000}, {0, 0xc613ffff}, {0, 0xc6140000}, {0, 0xc6336400}, {0, 0xcb007100},
	{0, 0xa9fe0001}, {0, 0xe0000001}, {0, 0xefffffff}, {0, 0xf0000000}, {0, 0xfffffffe}, {0, 0xffffffff},
	{0, 0x00ffffff}, {0, 0x01000000}, {0, 0x7f000001}, {0, 0x7fffffff}, {0, 0x80000000},
}

// Rule: Classify and Control give the answer of the model for every
// address: the same verdict and the same reason code.
func FuzzClassifyAgainstModel(f *testing.F) {
	for _, s := range modelSeeds {
		for _, v4 := range []bool{false, true} {
			f.Add(s[0], s[1], v4, false)
			f.Add(s[0], s[1], v4, true)
		}
	}
	f.Fuzz(agreesWithModel)
}

// TestClassifyAgreesWithModel runs the comparison without the fuzzer: on
// the seeds, on their neighbours, and on addresses drawn at random with the
// high bits of each half kept from a seed, so that the draw lands in the
// ranges and not only in the wide space between them.
func TestClassifyAgreesWithModel(t *testing.T) {
	check := func(hi, lo uint64) {
		for _, v4 := range []bool{false, true} {
			for _, zoned := range []bool{false, true} {
				agreesWithModel(t, hi, lo, v4, zoned)
			}
		}
	}
	for _, s := range modelSeeds {
		for _, d := range []uint64{0, 1, ^uint64(0)} {
			check(s[0], s[1]+d)
			check(s[0]+d, s[1])
			check(s[0]+d<<16, s[1]+d<<8)
			check(s[0]+d<<32, s[1]+d<<32)
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 200_000; i++ {
		s := modelSeeds[rng.IntN(len(modelSeeds))]
		keepHi, keepLo := rng.IntN(65), rng.IntN(65)
		hi := s[0]&^(^uint64(0)>>keepHi) | rng.Uint64()>>keepHi
		lo := s[1]&^(^uint64(0)>>keepLo) | rng.Uint64()>>keepLo
		check(hi, lo)
	}
}
