//go:build stratum_confined

package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The matched in-process arms both load the same policy in each observation.
// The original BenchmarkGate, which pre-parses the policy, remains unchanged.
func BenchmarkConfinedReview(b *testing.B) {
	arm := os.Getenv("STRATUM_CONFINED_ARM")
	if arm == "" {
		arm = "confined"
	}
	if arm != "local" && arm != "confined" {
		b.Fatal("invalid comparison arm")
	}
	root := b.TempDir()
	base, candidate, trusted := filepath.Join(root, "base"), filepath.Join(root, "candidate"), filepath.Join(root, "trusted")
	write := func(dir, name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	for _, dir := range []string{base, candidate, trusted} {
		if err := os.Mkdir(dir, 0700); err != nil {
			b.Fatal(err)
		}
	}
	for _, dir := range []string{base, candidate} {
		var files []string
		for layer := range 10 {
			values := make(map[string]int, 5000)
			for i := range 5000 {
				n := i + layer
				if dir == candidate && layer == 9 && i%10 == 0 {
					n++
				}
				values[fmt.Sprintf("k%04d", i)] = n
			}
			data, err := json.Marshal(values)
			if err != nil {
				b.Fatal(err)
			}
			name := fmt.Sprintf("layer%d.json", layer)
			files = append(files, fmt.Sprintf("%q", name))
			write(dir, name, data)
		}
		write(dir, "stratum.toml", []byte("version=1\n[environments.production]\nlayers=["+strings.Join(files, ",")+"]\nschema='schema.json'\n"))
		write(dir, "schema.json", []byte(`{"type":"object","additionalProperties":{"type":"integer"}}`))
	}
	var rules strings.Builder
	rules.WriteString("version=1\n")
	for i := range 100 {
		rules.WriteString(grantRule(fmt.Sprintf("g%d", i), fmt.Sprintf("/k%04d", i*10), "int", "changed", "min=0\nmax=5000"))
	}
	write(trusted, "policy.toml", []byte(rules.String()))
	b.ReportAllocs()
	for b.Loop() {
		var report Report
		var err error
		if arm == "confined" {
			report, err = ReviewConfined(ConfinedRoots{base, candidate, trusted}, Input{"stratum.toml", "production"}, Input{"stratum.toml", "production"}, "policy.toml", "")
		} else {
			var p *Policy
			p, err = LoadPolicy(filepath.Join(trusted, "policy.toml"))
			if err == nil {
				report, err = Review(p, Input{filepath.Join(base, "stratum.toml"), "production"}, Input{filepath.Join(candidate, "stratum.toml"), "production"}, nil)
			}
		}
		if err != nil || len(report.Decisions) != 500 {
			b.Fatalf("complete review: %d %v", len(report.Decisions), err)
		}
	}
}
