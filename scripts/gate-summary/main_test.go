package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/gate"
)

func TestSummaryStatus(t *testing.T) {
	root := "../../cmd/stratum-gate/testdata"
	for _, tc := range []struct {
		status, file string
		want         int
		word         string
	}{{"0", "allowed.json", 0, "Configuration review — allowed"}, {"1", "outside.json", 1, "integer_out_of_bounds"}, {"0", "outside.json", 2, "unavailable"}, {"1", "allowed.json", 2, "unavailable"}, {"2", "allowed.json", 2, "unavailable"}, {"124", "missing", 2, "unavailable"}, {"0", "missing", 2, "unavailable"}, {"0", "allowed.txt", 2, "unavailable"}} {
		var b bytes.Buffer
		if got := summarize([]string{tc.status, filepath.Join(root, tc.file)}, &b); got != tc.want || !strings.Contains(b.String(), tc.word) {
			t.Fatal(got, b.String())
		}
	}
}
func TestUntrustedPath(t *testing.T) {
	old, new := "int", "int"
	r := gate.Report{Version: 1, Status: "denied", Base: gate.Side{Environment: "old", Schema: "validated"}, Candidate: gate.Side{Environment: "new", Schema: "validated"}, Summary: gate.Summary{Changes: 1, Denied: 1}, Decisions: []gate.Decision{{Path: "/a|<script>\n[click](https:~1~1evil) @someone `x` ${{ secrets.CANARY }} ::warning::", Change: "changed", OldKind: &old, NewKind: &new, RuleIDs: []string{}, Reason: "unmatched_change"}}}
	data, err := gate.Render(r, true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if got := summarize([]string{"1", path}, &b); got != 1 {
		t.Fatal(got, b.String())
	}
	if strings.Contains(b.String(), "<script>") || strings.Contains(b.String(), "[click]") || strings.Contains(b.String(), "@someone") || strings.Contains(b.String(), "${{") || strings.Contains(b.String(), "::warning::") || !strings.Contains(b.String(), "&#124;") || !strings.Contains(b.String(), "&#60;") {
		t.Fatal(b.String())
	}
}

func TestWrapperPreservesOutcome(t *testing.T) {
	dir := t.TempDir()
	summary := filepath.Join(dir, "gate-summary")
	if out, err := exec.Command("go", "build", "-o", summary, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	// The controlled fixtures mimic a trusted gate transport, never candidate code.
	stub := filepath.Join(dir, "stub")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nif [ -n \"$GATE_REPORT\" ]; then cat \"$GATE_REPORT\"; fi\nexit \"$GATE_STATUS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, status, fixture string
		want                  int
	}{{"allow", "0", "allowed.json", 0}, {"deny", "1", "outside.json", 1}, {"error", "2", "", 2}, {"timeout", "124", "allowed.json", 2}, {"missing", "0", "", 2}, {"invalid", "0", "allowed.txt", 2}, {"contradictory", "0", "outside.json", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			report := ""
			if tc.fixture != "" {
				var err error
				report, err = filepath.Abs("../../cmd/stratum-gate/testdata/" + tc.fixture)
				if err != nil {
					t.Fatal(err)
				}
			}
			dest := filepath.Join(dir, tc.name)
			cmd := exec.Command("bash", "../gate-review.sh", stub, summary, "base", "prod", "candidate", "prod", "policy", dest)
			cmd.Env = append(os.Environ(), "GATE_STATUS="+tc.status, "GATE_REPORT="+report)
			err := cmd.Run()
			status := 0
			if err != nil {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				status = exit.ExitCode()
			}
			if status != tc.want {
				t.Fatal(status, tc.want)
			}
			saved, err := os.ReadFile(filepath.Join(dest, "exit-status"))
			if err != nil || string(saved) != tc.status+"\n" {
				t.Fatal(string(saved), err)
			}
			md, err := os.ReadFile(filepath.Join(dest, "review.md"))
			if err != nil || tc.want == 2 && !strings.Contains(string(md), "unavailable") {
				t.Fatal(string(md), err)
			}
		})
	}
	// Even when a denying gate returns 1, a formatter that returns 1
	// without writing a summary is an operational failure.
	emptyFormatter := filepath.Join(dir, "empty-formatter")
	if err := os.WriteFile(emptyFormatter, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	report, err := filepath.Abs("../../cmd/stratum-gate/testdata/outside.json")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "../gate-review.sh", stub, emptyFormatter, "base", "prod", "candidate", "prod", "policy", filepath.Join(dir, "empty-summary"))
	cmd.Env = append(os.Environ(), "GATE_STATUS=1", "GATE_REPORT="+report)
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatal(err)
	}
	// A plausible allow document and exit 0 with unexpected diagnostics is
	// an inconsistent transport, even if the formatter can parse the report.
	noisyGate := filepath.Join(dir, "noisy-gate")
	if err := os.WriteFile(noisyGate, []byte("#!/bin/sh\ncat \"$GATE_REPORT\"\nprintf 'PHASE3_DIAGNOSTIC_CANARY\\n' >&2\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	report, err = filepath.Abs("../../cmd/stratum-gate/testdata/allowed.json")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "unexpected-stderr")
	cmd = exec.Command("bash", "../gate-review.sh", noisyGate, summary, "base", "prod", "candidate", "prod", "policy", dest)
	cmd.Env = append(os.Environ(), "GATE_REPORT="+report)
	err = cmd.Run()
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(dest, "review.md"))
	if err != nil || !strings.Contains(string(md), "unavailable") || strings.Contains(string(md), "PHASE3_") {
		t.Fatal(string(md), err)
	}
	saved, err := os.ReadFile(filepath.Join(dest, "exit-status"))
	if err != nil || string(saved) != "0\n" {
		t.Fatal(string(saved), err)
	}
}
