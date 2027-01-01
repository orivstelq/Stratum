package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "--test-worker" {
		exitTestWorker(helper(os.Args[2], os.Args[3]))
	}
	if len(os.Args) == 2 && os.Args[1] == workerMode {
		exitTestWorker(worker(os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// An instrumented test subprocess otherwise emits a GOCOVERDIR warning on
// stderr. Keep the production protocol's zero-stderr requirement and avoid
// passing coverage-only environment variables into the helper. The parent
// test process still writes its normal coverage data.
func exitTestWorker(code int) {
	if testing.CoverMode() != "" {
		syscall.Exit(code)
	}
	os.Exit(code)
}

func fixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func sampleArgs(base, baseEnv, candidate, candidateEnv string) []string {
	root := "../../examples/gate/"
	return []string{"--base-manifest", root + base + "/stratum.toml", "--base-env", baseEnv, "--candidate-manifest", root + candidate + "/stratum.toml", "--candidate-env", candidateEnv, "--policy", root + "trusted/review.toml"}
}
func invoke(args []string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := run(args, &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

func TestBinaryGoldens(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "stratum-gate")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	versionOut, err := exec.Command(bin, "--version").Output()
	if err != nil || !strings.HasPrefix(string(versionOut), "stratum-gate v0.3.0-dev (commit ") || !strings.HasSuffix(string(versionOut), "; policy/report v1)\n") {
		t.Fatalf("unexpected source version %q: %v", versionOut, err)
	}
	for _, tc := range []struct {
		name, base, baseEnv, candidate, env, stdout, stderr string
		status                                              int
		json                                                bool
	}{
		{"allow", "base", "production", "candidate", "production", "allowed.json", "", 0, true},
		{"deny cap", "base", "production", "candidate", "outside", "outside.json", "", 1, true},
		{"deny logging", "base", "production", "candidate", "logging_off", "logging.json", "", 1, true},
		{"unreviewed", "base", "production", "candidate", "unreviewed", "unreviewed.json", "", 1, true},
		{"same", "base", "production", "base", "production", "same.json", "", 0, true},
		{"metadata", "candidate", "literal", "candidate", "metadata", "metadata.json", "", 1, true},
		{"text", "base", "production", "candidate", "production", "allowed.txt", "", 0, false},
		{"incomplete", "base", "production", "candidate", "incomplete", "", "incomplete.err", 2, true},
		{"schema failure", "base", "production", "candidate", "schema_failed", "", "schema-failed.err", 2, true},
		{"sensitive", "base", "production", "candidate", "sensitive", "sensitive.json", "", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := sampleArgs(tc.base, tc.baseEnv, tc.candidate, tc.env)
			if tc.json {
				args = append(args, "--json")
			}
			cmd := exec.Command(bin, args...)
			var out, diag bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &diag
			err := cmd.Run()
			status := 0
			if err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				status = exit.ExitCode()
			}
			wantOut, wantErr := "", ""
			if tc.stdout != "" {
				wantOut = fixture(t, "testdata/"+tc.stdout)
			}
			if tc.stderr != "" {
				wantErr = fixture(t, "testdata/"+tc.stderr)
			}
			if status != tc.status || out.String() != wantOut || diag.String() != wantErr {
				t.Fatalf("%d %q %q", status, out.String(), diag.String())
			}
			if strings.Contains(out.String()+diag.String(), "SYNTHETIC_") {
				t.Fatal("canary leaked")
			}
		})
	}
	// A real closed stdout pipe must produce the operational exit status, not
	// an unhandled SIGPIPE or a successful decision.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	defer writer.Close()
	cmd = exec.Command(bin, append(sampleArgs("base", "production", "candidate", "production"), "--json")...)
	cmd.Stdout = writer
	var diag bytes.Buffer
	cmd.Stderr = &diag
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || diag.String() != "stratum-gate: cannot write output\n" {
		t.Fatal(err, diag.String())
	}

}

func TestArgumentsAndOutput(t *testing.T) {
	valid := sampleArgs("base", "production", "candidate", "production")
	for _, args := range [][]string{nil, {"--help", "--json"}, {"--version", "--help"}, {"--policy"}, {"--policy="}, append(append([]string{}, valid...), "--json=true"), append(append([]string{}, valid...), "--policy", "duplicate"), append(append([]string{}, valid...), "--unknown"), append(append([]string{}, valid...), "operand"), append(append([]string{}, valid...), "--json", "--json"), append(append([]string{}, valid...), "--timeout", "1ms"), append(append([]string{}, valid...), "--timeout", "3m"), append(append([]string{}, valid...), "--timeout", "bad"), append(append([]string{}, valid...), "--timeout", "30s", "--timeout", "2s")} {
		if status, out, diag := invoke(args); status != 2 || out != "" || diag == "" {
			t.Fatal(status, out, diag)
		}
	}
	for _, args := range [][]string{{"--help"}, {"-h"}, {"--version"}} {
		if status, out, diag := invoke(args); status != 0 || out == "" || diag != "" {
			t.Fatal(status, out, diag)
		}
	}
	var diag bytes.Buffer
	if status := run(valid, shortWriter{}, &diag); status != 2 || diag.String() != "stratum-gate: cannot write output\n" {
		t.Fatal(status, diag.String())
	}
}

type shortWriter struct{}

func (shortWriter) Write(b []byte) (int, error) { return len(b) - 1, io.ErrShortWrite }

func TestPrerequisitesAndHost(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	manifest := write("stratum.toml", `version=1
[environments.base]
layers=["base.json"]
[environments.candidate]
layers=["candidate.json"]
[environments.host]
[environments.host.host]
"/x"="GATE_HOST_CANARY"
[environments.invalid]
layers=["candidate.json"]
schema="schema.json"
[environments.bad]
layers=["broken.json"]
`)
	write("base.json", `{"x":1}`)
	write("candidate.json", `{"x":2}`)
	write("schema.json", `{"properties":{"x":{"maximum":1}}}`)
	write("broken.json", `{"CANARY_PRIVATE":broken}`)
	permissive := write("policy.toml", "version=1\nrequire_schemas=false\n")
	strict := write("strict.toml", "version=1\n")
	args := func(base, candidate, policy string) []string {
		return []string{"--base-manifest", manifest, "--base-env", base, "--candidate-manifest", manifest, "--candidate-env", candidate, "--policy", policy, "--json"}
	}
	for _, tc := range []struct {
		base, candidate, policy, diagnostic string
		status                              int
	}{{"base", "candidate", permissive, "", 1}, {"base", "base", permissive, "", 0}, {"base", "candidate", strict, "schema_required", 2}, {"base", "invalid", permissive, "schema=failed schema_failed", 2}, {"base", "bad", permissive, "schema=not_checked configuration_failed", 2}, {"base", "missing", permissive, "configuration_failed", 2}} {
		status, out, diag := invoke(args(tc.base, tc.candidate, tc.policy))
		if status != tc.status || !strings.Contains(diag, tc.diagnostic) || status == 2 && out != "" || strings.Contains(out+diag, "CANARY_PRIVATE") || strings.Contains(diag, dir) {
			t.Fatal(status, out, diag)
		}
	}
	t.Setenv("GATE_HOST_CANARY", "AMBIENT_CANARY")
	hostArgs := args("host", "host", permissive)
	if status, out, diag := invoke(hostArgs); status != 2 || out != "" || strings.Contains(diag, "GATE_HOST_CANARY") {
		t.Fatal(status, out, diag)
	}
	snapshot := write("snapshot.toml", "GATE_HOST_CANARY='EXPLICIT_CANARY'\n")
	if status, out, diag := invoke(append(hostArgs, "--host-snapshot", snapshot)); status != 0 || strings.Contains(out+diag, "CANARY") {
		t.Fatal(status, out, diag)
	}
}
