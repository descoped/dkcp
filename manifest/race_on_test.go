//go:build race

package manifest_test

// slowdown scales the time bounds of the tests that guard against work out
// of proportion to the input. The race detector makes the code under test
// many times slower; the inputs those tests guard against took minutes
// without it, so a scaled bound still fails clearly.
const slowdown = 25
