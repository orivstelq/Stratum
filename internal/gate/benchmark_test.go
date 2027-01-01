package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

// Each side has its own manifest and ten 5,000-key JSON overlays. The last
// candidate layer differs at 500 keys. Setup and generated files are untimed.
func BenchmarkGate(b *testing.B) {
	fixture := func(candidate bool) Input {
		dir := b.TempDir()
		var files []string
		for layer := range 10 {
			values := make(map[string]int, 5000)
			for i := range 5000 {
				n := i + layer
				if candidate && layer == 9 && i%10 == 0 {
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
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				b.Fatal(err)
			}
		}
		manifest := filepath.Join(dir, "stratum.toml")
		if err := os.WriteFile(manifest, []byte("version=1\n[environments.production]\nlayers=["+strings.Join(files, ",")+"]\nschema='schema.json'\n"), 0600); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "schema.json"), []byte(`{"type":"object","additionalProperties":{"type":"integer"}}`), 0600); err != nil {
			b.Fatal(err)
		}
		return Input{manifest, "production"}
	}
	oldInput, newInput := fixture(false), fixture(true)
	old, err := resolve(oldInput, nil)
	if err != nil {
		b.Fatal(err)
	}
	new, err := resolve(newInput, nil)
	if err != nil {
		b.Fatal(err)
	}
	var rules strings.Builder
	rules.WriteString("version=1\n")
	for i := range 100 {
		rules.WriteString(grantRule(fmt.Sprintf("g%d", i), fmt.Sprintf("/k%04d", i*10), "int", "changed", "min=0\nmax=5000"))
	}
	data := []byte(rules.String())
	p, err := ParsePolicy(data)
	if err != nil {
		b.Fatal(err)
	}
	ds, err := Evaluate(p, old.Root, new.Root)
	if err != nil || len(ds) != 500 {
		b.Fatal(len(ds), err)
	}
	report := newReport(Side{"production", "validated"}, Side{"production", "validated"}, ds)
	b.Run("resolve_base", func(b *testing.B) {
		for b.Loop() {
			if _, err := resolve(oldInput, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("resolve_candidate", func(b *testing.B) {
		for b.Loop() {
			if _, err := resolve(newInput, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("schema_base", func(b *testing.B) {
		for b.Loop() {
			if _, err := config.Verify(old); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("schema_candidate", func(b *testing.B) {
		for b.Loop() {
			if _, err := config.Verify(new); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("policy_parse", func(b *testing.B) {
		for b.Loop() {
			if _, err := ParsePolicy(data); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("typed_comparison", func(b *testing.B) {
		for b.Loop() {
			if _, err := Evaluate(p, old.Root, new.Root); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("render_json", func(b *testing.B) {
		for b.Loop() {
			if _, err := Render(report, true); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("render_text", func(b *testing.B) {
		for b.Loop() {
			if _, err := Render(report, false); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("complete_review", func(b *testing.B) {
		for b.Loop() {
			if _, err := Review(p, oldInput, newInput, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
