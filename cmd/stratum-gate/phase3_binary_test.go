package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/gate"
)

// Use the same independent synthetic family against a source build or the
// actual extracted distribution. Manifest roots and invocation cwd all differ.
func TestIndependentBinaryReview(t *testing.T) {
	bin := os.Getenv("STRATUM_GATE_QUALIFIED_BINARY")
	if bin == "" {
		bin = filepath.Join(t.TempDir(), "stratum-gate")
		cmd := exec.Command("go", "build", "-o", bin, ".")
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(data))
		}
	}
	bin, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "independent snapshots with spaces")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0400); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		side    string
		workers int
	}{{"old root", 2}, {"new root", 4}} {
		dir := filepath.Join(root, tc.side)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(dir, "origin.json"), `{"workers":2,"region":"seed","token":"secret://env/PHASE3_REF_CANARY"}`)
		write(filepath.Join(dir, "final.json"), fmt.Sprintf(`{"workers":%d,"token":"PHASE3_LITERAL_CANARY"}`, tc.workers))
		write(filepath.Join(dir, "schema.json"), `{"type":"object","properties":{"workers":{"minimum":1},"region":{"type":"string"}}}`)
		write(filepath.Join(dir, "stratum.toml"), `version=1
[environments.origin]
layers=['origin.json']
[environments.prod]
imports=['origin','origin']
layers=['final.json']
schema='schema.json'
[environments.prod.host]
'/region'='PHASE3_HOST'
`)
	}
	policy := filepath.Join(root, "review.toml")
	write(policy, "version=1\n[[grant]]\nid='cap'\npath='/workers'\nkind='int'\nchanges=['changed']\nmax=8\n")
	host := filepath.Join(root, "host snapshot.toml")
	write(host, "PHASE3_HOST='PHASE3_HOST_CANARY'\n")
	args := []string{"--base-manifest", filepath.Join(root, "old root/stratum.toml"), "--base-env", "prod", "--candidate-manifest", filepath.Join(root, "new root/stratum.toml"), "--candidate-env", "prod", "--policy", policy, "--host-snapshot", host, "--json"}
	var expected []byte
	for range 3 {
		cmd := exec.Command(bin, args...)
		cmd.Dir = t.TempDir()
		cmd.Env = []string{"PHASE3_REF_CANARY=PHASE3_ACTUAL_CANARY", "PHASE3_HOST=PHASE3_AMBIENT_CANARY"}
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		if err := cmd.Run(); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		report, err := gate.DecodeReport(out.Bytes())
		if err != nil || report.Status != "allowed" || report.Summary != (gate.Summary{Changes: 1, Allowed: 1}) || report.Decisions[0].Path != "/workers" || report.Decisions[0].Reason != "granted" {
			t.Fatal(report, err)
		}
		if strings.Contains(out.String(), "PHASE3_") || strings.Contains(out.String(), root) {
			t.Fatal("unexpected disclosure")
		}
		if expected == nil {
			expected = bytes.Clone(out.Bytes())
		} else if !bytes.Equal(expected, out.Bytes()) {
			t.Fatal("nondeterministic binary report")
		}
	}
}
