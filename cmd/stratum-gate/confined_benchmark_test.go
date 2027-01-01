//go:build stratum_confined

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkConfinedProcess uses the same fixed ten-layer, 5,000-key snapshot
// construction as BenchmarkGateProcess. The arm changes only the reader and
// role selection in the same supervised executable. Staging and fixture
// construction are excluded from the end-to-end measurement.
func BenchmarkConfinedProcess(b *testing.B) {
	arm := os.Getenv("STRATUM_CONFINED_ARM")
	if arm == "" {
		arm = "confined"
	}
	if arm != "local" && arm != "confined" {
		b.Fatal("invalid comparison arm")
	}
	bin := filepath.Join(b.TempDir(), "stratum-gate")
	if out, err := exec.Command("go", "build", "-trimpath", "-o", bin, ".").CombinedOutput(); err != nil {
		b.Fatal(err, string(out))
	}
	root := b.TempDir()
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	for _, side := range []string{"base", "candidate", "trusted"} {
		if err := os.Mkdir(filepath.Join(root, side), 0700); err != nil {
			b.Fatal(err)
		}
	}
	for _, side := range []string{"base", "candidate"} {
		dir := filepath.Join(root, side)
		var layers []string
		for layer := range 10 {
			values := make(map[string]int, 5000)
			for i := range 5000 {
				values[fmt.Sprintf("k%04d", i)] = i + layer
			}
			data, _ := json.Marshal(values)
			name := fmt.Sprintf("layer%d.json", layer)
			write(filepath.Join(dir, name), data)
			layers = append(layers, fmt.Sprintf("%q", name))
		}
		write(filepath.Join(dir, "schema.json"), []byte(`{"type":"object","additionalProperties":{"type":"integer"}}`))
		var manifest strings.Builder
		manifest.WriteString("version=1\n[environments.base]\nlayers=[" + strings.Join(layers, ",") + "]\nschema='schema.json'\n")
		if side == "candidate" {
			for _, tc := range []struct {
				name    string
				changes int
			}{{"sparse", 50}, {"dense", 3500}, {"near_limit", 4096}} {
				v := make(map[string]int, 5000)
				for i := range 5000 {
					n := i + 9
					if i < tc.changes {
						n++
					}
					v[fmt.Sprintf("k%04d", i)] = n
				}
				data, _ := json.Marshal(v)
				name := tc.name + ".json"
				write(filepath.Join(dir, name), data)
				fmt.Fprintf(&manifest, "[environments.%s]\nlayers=[%s,%q]\nschema='schema.json'\n", tc.name, strings.Join(layers[:9], ","), name)
			}
		}
		manifest.WriteString("[environments.small]\nlayers=['small.json']\nschema='schema.json'\n")
		write(filepath.Join(dir, "small.json"), []byte(`{"workers":2}`))
		if side == "candidate" {
			write(filepath.Join(dir, "small.json"), []byte(`{"workers":4}`))
		}
		write(filepath.Join(dir, "stratum.toml"), []byte(manifest.String()))
	}
	write(filepath.Join(root, "trusted/policy.toml"), []byte("version=1\n[[grant]]\nid='scale'\npath='/workers'\nchanges=['changed']\nkind='int'\nmin=1\nmax=8\n"))
	for _, tc := range []struct {
		name, base, env string
		status          int
	}{{"small_allow", "small", "small", 0}, {"large_no_drift", "base", "base", 0}, {"large_sparse", "base", "sparse", 1}, {"large_dense", "base", "dense", 1}, {"large_near_limit", "base", "near_limit", 1}} {
		b.Run(tc.name, func(b *testing.B) {
			args := []string{"--base-manifest", filepath.Join(root, "base/stratum.toml"), "--base-env", tc.base, "--candidate-manifest", filepath.Join(root, "candidate/stratum.toml"), "--candidate-env", tc.env, "--policy", filepath.Join(root, "trusted/policy.toml"), "--json"}
			if arm == "confined" {
				args[1] = "stratum.toml"
				args[5] = "stratum.toml"
				args[9] = "policy.toml"
				args = append([]string{confinedMode, "--base-root", filepath.Join(root, "base"), "--candidate-root", filepath.Join(root, "candidate"), "--trusted-root", filepath.Join(root, "trusted")}, args...)
			}
			measureProcess(b, bin, args, tc.status)
		})
	}
}
