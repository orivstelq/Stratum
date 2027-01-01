//go:build stratum_confined

package gate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedTypedParity(t *testing.T) {
	root := t.TempDir()
	base, candidate, trusted := filepath.Join(root, "base"), filepath.Join(root, "candidate"), filepath.Join(root, "trusted")
	for _, dir := range []string{base, candidate, trusted} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "version=1\n[environments.common]\nlayers=[\"common.toml\"]\n[environments.production]\nimports=[\"common\"]\nlayers=[\"final.toml\"]\n"
	for _, dir := range []string{base, candidate} {
		write(dir, "stratum.toml", manifest)
	}
	write(base, "common.toml", "workers=9007199254740993\narray=[1,2]\n\"escaped/key~\"=true\nreference=\"secret://env/SYNTHETIC_A\"\nmetadata=\"synthetic-value\"\n[empty]\n")
	write(candidate, "common.toml", "metadata=\"secret://env/SYNTHETIC_C\"\nreference=\"secret://env/SYNTHETIC_B\"\n\"escaped/key~\"=false\narray=[1,3]\nworkers=9007199254740995\n")
	write(base, "final.toml", "metadata=\"synthetic-value\"\n")
	write(candidate, "final.toml", "metadata=\"synthetic-value\"\n")
	write(trusted, "review.toml", "version=1\nrequire_schemas=false\n[[grant]]\nid=\"workers-cap\"\npath=\"/workers\"\nkind=\"int\"\nchanges=[\"changed\"]\nmin=9007199254740993\nmax=9007199254740995\n")
	p, err := LoadPolicy(filepath.Join(trusted, "review.toml"))
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := Review(p, Input{filepath.Join(base, "stratum.toml"), "production"}, Input{filepath.Join(candidate, "stratum.toml"), "production"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	confined, err := ReviewConfined(ConfinedRoots{base, candidate, trusted}, Input{"stratum.toml", "production"}, Input{"stratum.toml", "production"}, "review.toml", "")
	if err != nil {
		t.Fatal(err)
	}
	old, new := []byte(nil), []byte(nil)
	old, err = Render(legacy, true)
	if err != nil {
		t.Fatal(err)
	}
	new, err = Render(confined, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(old, new) || confined.Status != "denied" {
		t.Fatalf("typed report parity failed: %s / %s", old, new)
	}
	if strings.Contains(string(new), "SYNTHETIC_") || strings.Contains(string(new), "synthetic-value") {
		t.Fatal("sensitive marker leaked")
	}
	for _, want := range []string{"/workers", "/escaped~1key~0", "/array", "/empty", "/metadata", "/reference", "sensitive_change"} {
		if !strings.Contains(string(new), want) {
			t.Fatalf("missing expected decision %s", want)
		}
	}
}

func TestConfinedHostSnapshotSelection(t *testing.T) {
	root := t.TempDir()
	base, candidate, trusted := filepath.Join(root, "base"), filepath.Join(root, "candidate"), filepath.Join(root, "trusted")
	for _, dir := range []string{base, candidate, trusted} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "version=1\n[environments.production.host]\n\"/value\"=\"EXPLICIT\"\n"
	for _, dir := range []string{base, candidate} {
		write(dir, "stratum.toml", manifest)
	}
	write(trusted, "review.toml", "version=1\nrequire_schemas=false\n")
	write(trusted, "host.toml", "EXPLICIT=\"synthetic-trusted\"\n")
	write(candidate, "host.toml", "EXPLICIT=\"synthetic-candidate\"\n")
	roots := ConfinedRoots{base, candidate, trusted}
	input := Input{"stratum.toml", "production"}
	r, err := ReviewConfined(roots, input, input, "review.toml", "host.toml")
	if err != nil || r.Status != "allowed" || len(r.Decisions) != 0 {
		t.Fatalf("host selection: %#v %v", r, err)
	}
	if _, err := ReviewConfined(roots, input, input, "review.toml", "../candidate/host.toml"); err == nil {
		t.Fatal("candidate host authority accepted")
	}
	if _, err := ReviewConfined(roots, input, input, "review.toml", ""); err == nil {
		t.Fatal("host mapping silently inherited")
	}
}
