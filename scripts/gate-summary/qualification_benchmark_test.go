package main

import (
	"fmt"
	"testing"

	"github.com/orivstelq/stratum/internal/gate"
)

// Identical benchmark-only fixture for incoming/final renderer comparisons.
func BenchmarkSummaryQualification(b *testing.B) {
	for _, count := range []int{1, 500} {
		b.Run(fmt.Sprintf("render-%d", count), func(b *testing.B) {
			r := summaryFixture(count)
			for b.Loop() {
				if _, err := render(r); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("decode-render-%d", count), func(b *testing.B) {
			r := summaryFixture(count)
			data, err := gate.Render(r, true)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				decoded, err := gate.DecodeReport(data)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := render(decoded); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
func summaryFixture(count int) gate.Report {
	r := gate.Report{Version: gate.Version, Status: "denied", Base: gate.Side{Environment: "production", Schema: "validated"}, Candidate: gate.Side{Environment: "production", Schema: "validated"}, Decisions: make([]gate.Decision, 0, count), Summary: gate.Summary{Changes: count, Denied: count}}
	kind := "int"
	for i := range count {
		r.Decisions = append(r.Decisions, gate.Decision{Path: fmt.Sprintf("/service/k%04d", i), Change: "changed", OldKind: &kind, NewKind: &kind, RuleIDs: []string{}, Reason: "unmatched_change"})
	}
	return r
}
