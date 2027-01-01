//go:build stratum_confined

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedSupervisedReview(t *testing.T) {
	root := t.TempDir()
	base, candidate, trusted := filepath.Join(root, "base"), filepath.Join(root, "candidate"), filepath.Join(root, "trusted")
	for _, dir := range []string{base, candidate, trusted} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(root, file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "version=1\n[environments.production]\nlayers=[\"service.toml\"]\nschema=\"schema.json\"\n"
	for _, dir := range []string{base, candidate} {
		write(dir, "stratum.toml", manifest)
		write(dir, "schema.json", `{"type":"object","properties":{"service":{"type":"object","properties":{"workers":{"type":"integer"}}}}}`)
	}
	write(base, "service.toml", "[service]\nworkers=2\n")
	write(candidate, "service.toml", "[service]\nworkers=4\n")
	write(trusted, "review.toml", "version=1\n[[grant]]\nid=\"workers-cap\"\npath=\"/service/workers\"\nkind=\"int\"\nchanges=[\"changed\"]\nmin=1\nmax=8\n")
	write(candidate, "review.toml", "version=1\nrequire_schemas=false\n")
	args := []string{confinedMode, "--base-root", base, "--candidate-root", candidate, "--trusted-root", trusted, "--base-manifest", "stratum.toml", "--base-env", "production", "--candidate-manifest", "stratum.toml", "--candidate-env", "production", "--policy", "review.toml", "--json"}
	status, out, errout := invoke(args)
	if status != 0 || errout != "" || out != fixture(t, "testdata/allowed.json") {
		t.Fatalf("allow %d %q %q", status, out, errout)
	}
	for _, test := range []struct{ name, manifest string }{
		{"absolute", strings.Replace(manifest, "service.toml", filepath.Join(base, "service.toml"), 1)},
		{"parent", strings.Replace(manifest, "service.toml", "../base/service.toml", 1)},
		{"schema", strings.Replace(manifest, "schema.json", "../base/schema.json", 1)},
	} {
		write(candidate, "invalid.toml", test.manifest)
		copyArgs := append([]string(nil), args...)
		copyArgs[12] = "invalid.toml"
		status, out, errout = invoke(copyArgs)
		if status != 2 || out != "" || errout == "" {
			t.Fatalf("%s: %d %q %q", test.name, status, out, errout)
		}
	}
	if err := os.Symlink("../base/service.toml", filepath.Join(candidate, "link.toml")); err != nil {
		t.Fatal(err)
	}
	write(candidate, "invalid.toml", strings.Replace(manifest, "service.toml", "link.toml", 1))
	copyArgs := append([]string(nil), args...)
	copyArgs[12] = "invalid.toml"
	status, out, errout = invoke(copyArgs)
	if status != 2 || out != "" || errout == "" {
		t.Fatalf("link: %d %q %q", status, out, errout)
	}
	copyArgs = append([]string(nil), args...)
	copyArgs[16] = "../candidate/review.toml"
	status, out, errout = invoke(copyArgs)
	if status != 2 || out != "" || errout == "" {
		t.Fatalf("policy substitution: %d %q %q", status, out, errout)
	}
}

func TestConfinedModeRequiresTrustedContext(t *testing.T) {
	args := append([]string{confinedMode}, sampleArgs("base", "production", "candidate", "production")...)
	status, out, errout := invoke(args)
	if status != 2 || out != "" || errout == "" {
		t.Fatalf("missing roots: %d %q %q", status, out, errout)
	}
}
