//go:build race

package yamledit

// raceBuild is true when the tests run under the race detector, which makes
// the corpus tests about ten times slower. They then take a sample.
const raceBuild = true
