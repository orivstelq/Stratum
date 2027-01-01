//go:build !stratum_confined

package main

import "testing"

func TestLegacyBuildRefusesConfinedMode(t *testing.T) {
	args := []string{confinedMode, "--base-root", "/base", "--candidate-root", "/candidate", "--trusted-root", "/trusted", "--base-manifest", "stratum.toml", "--base-env", "production", "--candidate-manifest", "stratum.toml", "--candidate-env", "production", "--policy", "review.toml", "--json"}
	status, stdout, stderr := invoke(args)
	if status != 2 || stdout != "" || stderr != "stratum-gate: confined input unavailable\n" {
		t.Fatalf("legacy build: %d %q %q", status, stdout, stderr)
	}
}
