package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func BenchmarkWorkerStartup(b *testing.B) {
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := supervise(context.Background(), 5*time.Second, exe, []string{"--test-worker", "env", ""}, testRequest()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGateProcess(b *testing.B) {
	bin := filepath.Join(b.TempDir(), "stratum-gate")
	if out, err := exec.Command("go", "build", "-trimpath", "-o", bin, ".").CombinedOutput(); err != nil {
		b.Fatal(err, string(out))
	}
	b.Run("version", func(b *testing.B) { measureProcess(b, bin, []string{"--version"}, 0) })
	for _, tc := range []struct {
		name, env string
		status    int
	}{{"small_allow", "production", 0}, {"small_deny", "logging_off", 1}, {"incomplete", "incomplete", 2}, {"schema_failure", "schema_failed", 2}} {
		b.Run(tc.name, func(b *testing.B) {
			measureProcess(b, bin, append(sampleArgs("base", "production", "candidate", tc.env), "--json"), tc.status)
		})
	}
	root := b.TempDir()
	write := func(path string, data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	for _, side := range []string{"base", "candidate"} {
		dir := filepath.Join(root, side)
		if err := os.Mkdir(dir, 0700); err != nil {
			b.Fatal(err)
		}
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
		write(filepath.Join(dir, "stratum.toml"), []byte(manifest.String()))
	}
	policy := filepath.Join(root, "policy.toml")
	write(policy, []byte("version=1\n"))
	for _, tc := range []struct {
		name, env string
		status    int
	}{{"large_no_drift", "base", 0}, {"large_sparse", "sparse", 1}, {"large_dense", "dense", 1}, {"large_near_limit", "near_limit", 1}} {
		b.Run(tc.name, func(b *testing.B) {
			measureProcess(b, bin, []string{"--base-manifest", filepath.Join(root, "base/stratum.toml"), "--base-env", "base", "--candidate-manifest", filepath.Join(root, "candidate/stratum.toml"), "--candidate-env", tc.env, "--policy", policy, "--json"}, tc.status)
		})
	}
}

func measureProcess(b *testing.B, bin string, args []string, want int) {
	var peak int64
	for b.Loop() {
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{"GOMAXPROCS=2", "GOTELEMETRY=off"}
		err := cmd.Run()
		status := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				b.Fatal(err)
			}
			status = exit.ExitCode()
		}
		if status != want {
			b.Fatal(status, want)
		}
		peak = max(peak, int64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss))
	}
	if runtime.GOOS == "linux" {
		peak *= 1024
	}
	b.ReportMetric(float64(peak), "wait4-peak-RSS-B")
}
