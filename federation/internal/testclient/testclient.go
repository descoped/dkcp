// Package testclient lets the tests of package federation use the client of
// package netguard against servers on the loopback interface, which the
// exported client always refuses.
//
// It is a hook for tests and for nothing else. The exported API of netguard
// has no way to switch the guard off, and this package does not add one: it
// is internal to the federation directory, so no other package of this
// module and no other module can import it, and a test fails when a file
// that is not a test does (federation, TestTestClientIsForTests).
package testclient

import (
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Limits are the fields of netguard.Options.
type Limits struct {
	MaxRedirects     int
	MaxResponseBytes int64
	Timeout          time.Duration
}

// Hooks are what a test may change about the client.
type Hooks struct {
	// Allow accepts an address that the guard would refuse. Every address
	// it does not accept is judged by the guard.
	Allow func(netip.AddrPort) bool
	// RootCAs holds the certificates the client trusts.
	RootCAs *x509.CertPool
	// Wrap, when it is not nil, stands between the client and each network
	// connection, below TLS.
	Wrap func(net.Conn) net.Conn
}

// New returns the client that netguard.NewClient returns for the same
// limits, with the hooks. Package netguard sets it when it is initialised.
var New func(Limits, Hooks) *http.Client
