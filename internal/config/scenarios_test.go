package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func fixture(b *testing.B, dir, name, content string) string {
	b.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		b.Fatal(err)
	}
	return path
}

// This file also runs against v0.1.0 without production source changes.
func BenchmarkScenario(b *testing.B) {
	for _, scenario := range []string{"Small", "Nested", "Repeated", "History", "MediumVerify"} {
		b.Run(scenario, func(b *testing.B) {
			dir := b.TempDir()
			manifest := manifestBase
			names := []string{"base"}
			switch scenario {
			case "Small":
				fixture(b, dir, "service.toml", "[service]\nname='web'\nworkers=2\nports=[8080,8081]\n")
				fixture(b, dir, "prod.yaml", "service:\n  workers: 4\n")
				manifest += "layers=['service.toml','prod.yaml']"
			case "Nested":
				var rows []string
				for i := range 250 {
					rows = append(rows, fmt.Sprintf(`"service/%d":{"settings":{"flags":[true,{"level":%d}]}}`, i, i))
				}
				fixture(b, dir, "nested.json", "{"+strings.Join(rows, ",")+"}")
				manifest += "layers=['nested.json','nested.json','nested.json']"
			case "Repeated":
				fixture(b, dir, "shared.env", "MODE=shared\nWORKERS=4\n")
				manifest += "imports=[" + strings.Repeat("'shared',", 32) + "]\n[environments.shared]\nlayers=['shared.env']"
			case "History":
				fixture(b, dir, "one.json", `{"a":1}`)
				manifest += "layers=[" + strings.Repeat("'one.json',", 128) + "]"
			case "MediumVerify":
				manifest, names = mediumFixture(b, dir)
			}
			file := fixture(b, dir, "stratum.toml", manifest)
			b.ReportAllocs()
			for b.Loop() {
				m, err := LoadManifest(file)
				if err != nil {
					b.Fatal(err)
				}
				for _, name := range names {
					r, err := m.Resolve(name, nil)
					if err != nil || len(r.Root.Map) == 0 {
						b.Fatal(name, err)
					}
					if scenario == "MediumVerify" {
						if _, err := Verify(r); err != nil {
							b.Fatal(err)
						}
					}
					if scenario == "History" && len(r.Root.Map["a"].History()) != 128 {
						b.Fatal("missing revisions")
					}
				}
			}
		})
	}
}

func mediumFixture(b *testing.B, dir string) (string, []string) {
	manifest := manifestBase
	names := []string{"base"}
	var rows []string
	for i := range 500 {
		rows = append(rows, fmt.Sprintf(`"key%d":%d`, i, i))
	}
	fixture(b, dir, "base.json", "{"+strings.Join(rows, ",")+"}")
	fixture(b, dir, "schema.json", `{"type":"object","additionalProperties":{"type":"integer"}}`)
	manifest += "layers=['base.json']\nschema='schema.json'\n"
	for i := range 7 {
		name := fmt.Sprintf("env%d", i)
		names = append(names, name)
		fixture(b, dir, name+".json", fmt.Sprintf(`{"key1":%d}`, i))
		manifest += fmt.Sprintf("[environments.%s]\nimports=['base']\nlayers=['%s.json']\nschema='schema.json'\n", name, name)
	}
	return manifest, names
}

// Time real child processes separately from Go heap measurements. The parent
// test process is the only source of Go allocation counters in these rows.
func BenchmarkCLI(b *testing.B) {
	bin := os.Getenv("STRATUM_BENCH_BINARY")
	if bin == "" {
		b.Skip("run via scripts/compare.sh")
	}
	dir := b.TempDir()
	manifest := manifestBase + "layers=["
	for i := range benchmarkLayers {
		name := fmt.Sprintf("layer%d.json", i)
		fixture(b, dir, name, string(benchmarkData("json", i)))
		manifest += fmt.Sprintf("%q,", name)
	}
	fixture(b, dir, "stratum.toml", manifest+"]")
	cases := map[string][]string{"Version": {"--version"}, "Resolve": {"verify", "--env", "base"}, "All": {"verify", "--all", "--json"}}
	for _, name := range []string{"Version", "Resolve", "All"} {
		if name == "All" && os.Getenv("STRATUM_BENCH_ALL") != "1" {
			continue
		}
		b.Run(name, func(b *testing.B) {
			work := dir
			if name == "All" {
				work = b.TempDir()
				medium, _ := mediumFixture(b, work)
				fixture(b, work, "stratum.toml", medium)
			}
			var peak int64
			for b.Loop() {
				cmd := exec.Command(bin, cases[name]...)
				cmd.Dir = work
				cmd.Env = []string{"GOMAXPROCS=2", "GOGC=100"}
				if err := cmd.Run(); err != nil {
					b.Fatal(err)
				}
				peak = max(peak, int64(cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss))
			}
			if runtime.GOOS == "linux" {
				peak *= 1024
			}
			b.ReportMetric(float64(peak), "peak-RSS-B")
		})
	}
}
