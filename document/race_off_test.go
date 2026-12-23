//go:build !race

package document_test

// slowdown scales the time bounds of the tests that guard against work out
// of proportion to the input; see the file for the race detector.
const slowdown = 1
