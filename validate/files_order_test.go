package validate_test

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// The limits for one unit in the order tests, small enough that a tree of a
// few bytes has content over and under each.
var orderHasher = integrity.Hasher{MaxFileSize: 8, MaxTotalSize: 12, MaxEntries: 4, MaxDepth: 1}

// finding is one diagnostic of a unit, without its message and position.
type finding struct {
	unit     string
	code     diag.Code
	severity diag.Severity
}

// orderUnit is one unit of a generated manifest with the files it needs.
type orderUnit struct {
	id    string
	yaml  string
	files map[string]string
	// want is what the rules say about the unit when no limit of the run
	// stops anything, by construction.
	want []finding
	// hashed is true when the unit declares a hash.
	hashed bool
	// noRead is true when everything in want is decided without reading
	// content, so that the budget of bytes has no say in it.
	noRead bool
}

// orderKinds builds one unit of each kind. n makes the names unique.
var orderKinds = []struct {
	name  string
	build func(id, base string) orderUnit
}{
	{"file with the right hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("abc"))), files: files(base+".md", "abc"), hashed: true}
	}},
	{"file with the wrong hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("other"))), files: files(base+".md", "abcde"), hashed: true,
			want: []finding{{id, diag.ContentHashMismatch, diag.SeverityError}}}
	}},
	{"file at the limit for one unit", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("12345678"))), files: files(base+".md", "12345678"), hashed: true}
	}},
	{"file over the limit for one unit", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("123456789"))), files: files(base+".md", "123456789"), hashed: true, noRead: true,
			want: []finding{{id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"missing file with a hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("abc"))), hashed: true, noRead: true,
			want: []finding{{id, diag.PathNotFound, diag.SeverityWarning}, {id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"file without a hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md"), files: files(base+".md", "abc"), noRead: true}
	}},
	{"file with the wrong size", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", "hints: {size_bytes: 7}"), files: files(base+".md", "abc"), noRead: true,
			want: []finding{{id, diag.SizeBytesMismatch, diag.SeverityWarning}}}
	}},
	{"name in another letter case", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+".md", hash(sha("abc"))), files: files(strings.ToUpper(base)+".md", "abc"), hashed: true, noRead: true,
			want: []finding{{id, diag.PathCaseMismatch, diag.SeverityWarning}, {id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"directory without a slash or a hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base), files: files(base+"/a", "abc"), noRead: true,
			want: []finding{{id, diag.PathIsDirectory, diag.SeverityWarning}}}
	}},
	{"directory with the right hash", func(id, base string) orderUnit {
		in := files("a", "abc", "sub/b", "abc")
		return orderUnit{yaml: at(id, base+"/", hash(dirSHA(in))), files: under(base, in), hashed: true}
	}},
	{"directory with the wrong hash", func(id, base string) orderUnit {
		return orderUnit{yaml: at(id, base+"/", hash(sha("other"))), files: under(base, files("a", "abc", "b", "abcd")), hashed: true,
			want: []finding{{id, diag.ContentHashMismatch, diag.SeverityError}}}
	}},
	{"directory whose files together are over the limit", func(id, base string) orderUnit {
		in := files("a", "12345", "b", "12345", "c", "12345")
		return orderUnit{yaml: at(id, base+"/", hash(dirSHA(in))), files: under(base, in), hashed: true,
			want: []finding{{id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"directory with a file over the limit", func(id, base string) orderUnit {
		in := files("a", "abc", "big", "123456789")
		return orderUnit{yaml: at(id, base+"/", hash(dirSHA(in))), files: under(base, in), hashed: true,
			want: []finding{{id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"directory with too many entries", func(id, base string) orderUnit {
		in := files("a", "", "b", "", "c", "", "d", "", "e", "")
		return orderUnit{yaml: at(id, base+"/", hash(dirSHA(in))), files: under(base, in), hashed: true,
			want: []finding{{id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
	{"directory nested too deep", func(id, base string) orderUnit {
		in := files("x/y/f", "abc")
		return orderUnit{yaml: at(id, base+"/", hash(dirSHA(in))), files: under(base, in), hashed: true,
			want: []finding{{id, diag.ContentHashNotVerified, diag.SeverityError}}}
	}},
}

// under puts files below a directory.
func under(dir string, in map[string]string) map[string]string {
	out := map[string]string{}
	for name, content := range in {
		out[dir+"/"+name] = content
	}
	return out
}

// permutations calls visit with every order of 0..n-1 (Heap's algorithm).
func permutations(n int, visit func(order []int)) {
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	var generate func(k int)
	generate = func(k int) {
		if k == 1 {
			visit(order)
			return
		}
		for i := 0; i < k; i++ {
			generate(k - 1)
			if k%2 == 0 {
				order[i], order[k-1] = order[k-1], order[i]
			} else {
				order[0], order[k-1] = order[k-1], order[0]
			}
		}
	}
	generate(n)
}

var notVerifiedCount = regexp.MustCompile(`declared hashes not verified: (\d+)`)

// TestLimitsSkipAndNeverChangeAnAnswer is the property of the limits of a
// run: a limit skips a check, and never changes what a check says.
//
// A manifest is generated with units whose content is over and under each
// limit for one unit, and validated in every order of its units, with no
// limit of the run and with each of them set low. In every order:
//
//   - every diagnostic of a unit is one the run without limits gives for
//     it, with the same code and severity;
//   - what is decided without reading content (a file over the limit for
//     one unit, a missing file, a name in another letter case) is reported
//     whatever is left of the budget of bytes;
//   - a run that skipped nothing gives exactly the diagnostics of the run
//     without limits, and so the same verdict;
//   - a run that left a diagnostic out has the notice file_checks_skipped,
//     an info, and it counts at least the hashes whose diagnostic is
//     missing: a skipped unit is not taken as verified.
func TestLimitsSkipAndNeverChangeAnAnswer(t *testing.T) {
	const size = 5
	// Windows of the kinds, so that every kind is in some manifest, and a
	// few random draws on top. The generator is seeded: the test is the
	// same on every run.
	random := rand.New(rand.NewPCG(1, 2))
	var sets [][]int
	for start := 0; start < len(orderKinds); start += 3 {
		var set []int
		for j := 0; j < size; j++ {
			set = append(set, (start+j)%len(orderKinds))
		}
		sets = append(sets, set)
	}
	for i := 0; i < 3; i++ {
		sets = append(sets, random.Perm(len(orderKinds))[:size])
	}
	used := map[int]bool{}

	limits := []struct {
		name  string
		files validate.FileLimits
		// budgetOnly is true when only the budget for hashing is set low.
		budgetOnly bool
	}{
		{"no limit of the run", validate.FileLimits{}, true},
		{"1 byte", validate.FileLimits{MaxHashBytes: 1}, true},
		{"4 bytes", validate.FileLimits{MaxHashBytes: 4}, true},
		{"8 bytes", validate.FileLimits{MaxHashBytes: 8}, true},
		{"11 bytes", validate.FileLimits{MaxHashBytes: 11}, true},
		{"16 bytes", validate.FileLimits{MaxHashBytes: 16}, true},
		{"30 bytes", validate.FileLimits{MaxHashBytes: 30}, true},
		{"1 hashed entry", validate.FileLimits{MaxHashEntries: 1}, true},
		{"4 hashed entries", validate.FileLimits{MaxHashEntries: 4}, true},
		{"7 hashed entries and 11 bytes", validate.FileLimits{MaxHashEntries: 7, MaxHashBytes: 11}, true},
		{"1 entry", validate.FileLimits{MaxEntries: 1}, false},
		{"3 entries", validate.FileLimits{MaxEntries: 3}, false},
		{"2 directory entries", validate.FileLimits{MaxDirEntries: 2}, false},
		{"8 directory entries", validate.FileLimits{MaxDirEntries: 8}, false},
		{"3 entries and 8 bytes", validate.FileLimits{MaxEntries: 3, MaxHashBytes: 8}, false},
	}

	for s, set := range sets {
		units := make([]orderUnit, len(set))
		tr := tree{files: map[string]string{}}
		truth := map[finding]bool{}
		for j, kind := range set {
			used[kind] = true
			id := fmt.Sprintf("u%d", j)
			u := orderKinds[kind].build(id, fmt.Sprintf("n%d", j))
			u.id = id
			units[j] = u
			for name, content := range u.files {
				tr.files[name] = content
			}
			for _, f := range u.want {
				truth[f] = true
			}
		}
		t.Run(fmt.Sprintf("set %d", s), func(t *testing.T) {
			root, _ := tr.build(t, "x")
			runs, stopped := 0, 0
			permutations(len(units), func(order []int) {
				var yaml []string
				for _, j := range order {
					yaml = append(yaml, units[j].yaml)
				}
				src := doc("", yaml...)
				m, parseDiags := manifest.Parse([]byte(src), document.Limits{})
				if m == nil || len(parseDiags) != 0 {
					t.Fatalf("the generated manifest must parse cleanly: %v", parseDiags)
				}
				for _, limit := range limits {
					limit.files.Hasher = orderHasher
					diags := validate.Validate(m, validate.Options{Root: root, Files: limit.files})
					runs++
					where := fmt.Sprintf("order %v, %s", order, limit.name)

					got := map[finding]bool{}
					var notice *diag.Diagnostic
					for i, d := range diags {
						switch {
						case d.Code == diag.FileChecksSkipped:
							if notice != nil || d.Severity != diag.SeverityInfo {
								t.Fatalf("%s: want at most one notice, an info: %v", where, diags)
							}
							notice = &diags[i]
						default:
							f := finding{d.Unit, d.Code, d.Severity}
							if !truth[f] {
								t.Fatalf("%s: %v is not a diagnostic of the run without limits\n%v", where, f, diags)
							}
							got[f] = true
						}
					}
					missingHashes := 0
					for _, u := range units {
						for _, f := range u.want {
							if got[f] {
								continue
							}
							if u.noRead && limit.budgetOnly {
								t.Fatalf("%s: %v needs no content to be read and is missing\n%v", where, f, diags)
							}
							if f.code == diag.ContentHashMismatch || f.code == diag.ContentHashNotVerified {
								missingHashes++
							}
						}
					}
					if notice == nil {
						if len(got) != len(truth) {
							t.Fatalf("%s: nothing was skipped, and the diagnostics are not those of the run without limits\ngot  %v\nwant %v", where, got, truth)
						}
						continue
					}
					stopped++
					if limit.name == "no limit of the run" {
						t.Fatalf("%s: a notice with no limit set: %v", where, notice)
					}
					counted := 0
					if match := notVerifiedCount.FindStringSubmatch(notice.Message); match != nil {
						counted, _ = strconv.Atoi(match[1])
					}
					if counted < missingHashes {
						t.Fatalf("%s: %d hashes have no diagnostic and the notice counts %d as not verified: %s", where, missingHashes, counted, notice.Message)
					}
				}
			})
			if runs == 0 || stopped == 0 {
				t.Fatalf("%d runs, %d with a notice: the limits stopped nothing", runs, stopped)
			}
		})
	}
	for kind := range orderKinds {
		if !used[kind] {
			t.Errorf("no manifest has the kind %q", orderKinds[kind].name)
		}
	}
}

// TestEveryOrderKindIsWhatItSays checks the generator of the test above:
// each kind, alone and with no limit of the run, gives the diagnostics
// written beside it.
func TestEveryOrderKindIsWhatItSays(t *testing.T) {
	for _, kind := range orderKinds {
		t.Run(kind.name, func(t *testing.T) {
			u := kind.build("u", "n")
			src := doc("", u.yaml)
			root, _ := tree{files: u.files}.build(t, "x")
			m, _ := manifest.Parse([]byte(src), document.Limits{})
			var got []finding
			for _, d := range validate.Validate(m, validate.Options{Root: root, Files: validate.FileLimits{Hasher: orderHasher}}) {
				got = append(got, finding{d.Unit, d.Code, d.Severity})
			}
			if !slices.Equal(got, u.want) {
				t.Fatalf("got %v, want %v", got, u.want)
			}
		})
	}
}

// TestPerUnitLimitDoesNotDependOnTheBudget: content over the limit for one
// unit is an error of that unit wherever it stands in the list. Another
// unit of 8 bytes stands before or after it, and the budget of bytes is
// set so that those 8 bytes use up all of it, most of it or little of it.
//
// A file unit is always the error: its size is known without reading. A
// directory unit is the error whenever the walk gets far enough to see
// that it is over the limit, which needs some of the budget; when the
// budget ends the walk first the unit is skipped and counted. It is never
// anything else, and never valid without the notice.
func TestPerUnitLimitDoesNotDependOnTheBudget(t *testing.T) {
	small := at("small", "small.md", hash(sha("12345678")))
	cases := []struct {
		name, unit string
		files      map[string]string
		// needs is the least number of bytes that must be left of the
		// budget for the walk to see that the unit is over the limit.
		needs int64
	}{
		{"a file over the limit", at("big", "big.md", hash(sha("123456789"))), files("big.md", "123456789"), 0},
		{"a directory with a file over the limit", at("big", "big/", hash(sha("x"))), files("big/a", "123456789"), 1},
		{"a directory that is read past the limit", at("big", "big/", hash(sha("x"))), files("big/a", "1234567", "big/b", "1234567"), 7},
	}
	for _, c := range cases {
		for _, budget := range []int64{8, 9, 10, 15, 100} {
			for _, bigFirst := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/budget %d/big first %v", c.name, budget, bigFirst), func(t *testing.T) {
					order := []string{small, c.unit}
					left := budget - 8
					if bigFirst {
						order = []string{c.unit, small}
						left = budget
					}
					tr := tree{files: map[string]string{"small.md": "12345678"}}
					for file, content := range c.files {
						tr.files[file] = content
					}
					src := doc("", order...)
					root, _ := tr.build(t, src)
					m, _ := manifest.Parse([]byte(src), document.Limits{})
					diags := validate.Validate(m, validate.Options{Root: root, Files: validate.FileLimits{MaxHashBytes: budget, Hasher: orderHasher}})
					var errors []finding
					for _, d := range diags {
						if d.Severity == diag.SeverityError {
							errors = append(errors, finding{d.Unit, d.Code, d.Severity})
						}
					}
					if left >= c.needs {
						want := []finding{{"big", diag.ContentHashNotVerified, diag.SeverityError}}
						if !slices.Equal(errors, want) {
							t.Fatalf("errors %v, want %v\n%v", errors, want, diags)
						}
						return
					}
					if len(errors) != 0 || !diag.Has(diags, diag.FileChecksSkipped) {
						t.Fatalf("the budget ended the walk: want no error and the notice, got %v", diags)
					}
				})
			}
		}
	}
}

// TestDuplicateUnitPathFollowsDeclarationOrder: of the units that name one
// file, the first in the manifest is the one that names it, and every later
// one is reported and points at an earlier unit. Which unit that is depends
// on the order of the manifest and on nothing else.
func TestDuplicateUnitPathFollowsDeclarationOrder(t *testing.T) {
	tr := tree{files: files("a.md", "a\n"), hardlinks: files("b.md", "a.md")}
	units := []struct{ id, path string }{{"x", "a.md"}, {"y", "b.md"}, {"z", "./a.md"}, {"w", "b.md"}}
	named := regexp.MustCompile(`units\[(\d+)\]`)
	root, _ := tr.build(t, "x")
	permutations(len(units), func(order []int) {
		var yaml []string
		for _, j := range order {
			yaml = append(yaml, at(units[j].id, units[j].path))
		}
		m, _ := manifest.Parse([]byte(doc("", yaml...)), document.Limits{})
		reported := map[string]int{}
		for _, d := range validate.Validate(m, validate.Options{Root: root}) {
			if d.Code != diag.DuplicateUnitPath {
				t.Fatalf("order %v: unexpected %v", order, d)
			}
			match := named.FindStringSubmatch(d.Message)
			if match == nil {
				t.Fatalf("order %v: the message names no unit: %s", order, d.Message)
			}
			reported[d.Unit], _ = strconv.Atoi(match[1])
		}
		for position, j := range order {
			earlier, ok := reported[units[j].id]
			switch {
			case position == 0 && ok:
				t.Fatalf("order %v: the first unit is reported", order)
			case position > 0 && !ok:
				t.Fatalf("order %v: unit %d is not reported", order, position)
			case position > 0 && earlier >= position:
				t.Fatalf("order %v: unit %d points at units[%d], which is not before it", order, position, earlier)
			}
		}
	})
}

// TestTheFileNoticesAreListedUnderEveryLimit: the diagnostics that say the
// file system rules did not run, or did not check everything, are listed
// with every MaxDiagnostics of 3 or more, whatever else is reported. A list
// without them would read as the result of a complete run.
func TestTheFileNoticesAreListedUnderEveryLimit(t *testing.T) {
	var warned []string
	for i := range 20 {
		warned = append(warned, at("u"+strconv.Itoa(i), "a.md", "kind: nope"))
	}
	withError := append(append([]string{}, warned...), "  - {id: bad, intent: i, scope: global, audience: [agent]}\n")
	root, _ := tree{files: files("a.md", "a\n")}.build(t, "x")
	for name, units := range map[string][]string{"warnings": warned, "warnings and an error": withError} {
		m, _ := manifest.Parse([]byte(doc("", units...)), document.Limits{})
		for limit := 3; limit < 30; limit++ {
			opts := validate.Options{Root: root, MaxDiagnostics: limit, Files: validate.FileLimits{MaxDirEntries: 1}}
			ds := validate.Validate(m, opts)
			if len(ds) > limit || !diag.Has(ds, diag.FileChecksSkipped) || diag.HasErrors(ds) != (name != "warnings") {
				t.Fatalf("%s, limit %d: %v", name, limit, ds)
			}
			opts.ManifestPath = "../knowledge.yaml"
			if ds = validate.Validate(m, opts); len(ds) > limit || !diag.Has(ds, diag.RootUnusable) {
				t.Fatalf("%s, limit %d: %v", name, limit, ds)
			}
		}
	}
}
