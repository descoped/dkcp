package governance

import (
	"fmt"
	"testing"
)

// largeDeclarations is a manifest of n entities, each task type with a block
// of eight sources, and a root block of 16.
func largeDeclarations(n int) Declarations {
	d := Declarations{Scale: std, Agents: []Entity{{ID: "bot", Level: Level("prepare")}}, Ceiling: &Ceiling{}}
	for i := range 16 {
		d.Ceiling.Sources = append(d.Ceiling.Sources, inline(fmt.Sprint("policy", i), "commit"))
	}
	for i := range n {
		c := &Ceiling{}
		for j := range 8 {
			c.Sources = append(c.Sources, inline(fmt.Sprint("s", j), "suggest"))
		}
		d.TaskTypes = append(d.TaskTypes, Entity{ID: fmt.Sprint("t", i), Ceiling: c})
	}
	return d
}

// BenchmarkCheck is the cost of checking declarations once.
func BenchmarkCheck(b *testing.B) {
	for _, n := range []int{10, 1_000} {
		d := largeDeclarations(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Check(d)
			}
		})
	}
}

// BenchmarkEvaluate is the cost of one request, which does not depend on the
// number of entities.
func BenchmarkEvaluate(b *testing.B) {
	for _, n := range []int{10, 1_000} {
		c := Check(largeDeclarations(n))
		r := Request{Subjects: []Subject{{RefTaskType, "t1"}, {RefAgent, "bot"}}}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Evaluate(c, r)
			}
		})
	}
}
