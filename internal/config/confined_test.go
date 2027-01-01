//go:build stratum_confined

package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func confinedFile(t *testing.T, root, name, data string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func confinedTestRoots(t *testing.T) (string, string, string) {
	t.Helper()
	p := t.TempDir()
	base, candidate, trusted := filepath.Join(p, "base"), filepath.Join(p, "candidate"), filepath.Join(p, "trusted")
	for _, root := range []string{base, candidate, trusted} {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return base, candidate, trusted
}

func TestConfinedOriginReadAndTypedParity(t *testing.T) {
	base, candidate, trusted := confinedTestRoots(t)
	manifest := "version=1\n[environments.common]\nlayers=[\"nested/service.toml\"]\n[environments.production]\nimports=[\"common\"]\nschema=\"schema/schema.json\"\n"
	for _, root := range []string{base, candidate} {
		confinedFile(t, root, "stratum.toml", manifest)
		confinedFile(t, root, "schema/schema.json", `{"type":"object","properties":{"workers":{"type":"integer"}}}`)
	}
	confinedFile(t, base, "nested/service.toml", "workers=9007199254740993\narray=[1,2]\n")
	confinedFile(t, candidate, "nested/service.toml", "workers=9007199254740995\narray=[1,2]\n")
	origins, err := OpenOrigins(base, candidate, trusted)
	if err != nil {
		t.Fatal(err)
	}
	defer origins.Close()
	for _, side := range []struct {
		dir     string
		origin  *Origin
		integer int64
	}{{base, origins.Base, 9007199254740993}, {candidate, origins.Candidate, 9007199254740995}} {
		var opened []string
		side.origin.observe = func(name string, actual fs.FileInfo) {
			expected, err := os.Stat(filepath.Join(side.dir, name))
			if err != nil || !os.SameFile(actual, expected) {
				t.Fatalf("opened foreign inode for %s", name)
			}
			opened = append(opened, name)
		}
		resolved, err := ResolveConfined(side.origin, "stratum.toml", "production", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := resolved.Root.Map["workers"].Int; got != side.integer {
			t.Fatalf("int64=%d", got)
		}
		if got, err := resolved.Verify(); err != nil || got.Schema != "validated" {
			t.Fatalf("verification %#v: %v", got, err)
		}
		if !reflect.DeepEqual(opened, []string{"stratum.toml", "nested/service.toml", "schema/schema.json"}) {
			t.Fatalf("open order %v", opened)
		}
		legacy, err := LoadManifest(filepath.Join(side.dir, "stratum.toml"))
		if err != nil {
			t.Fatal(err)
		}
		old, err := legacy.Resolve("production", nil)
		if err != nil {
			t.Fatal(err)
		}
		if old.Root.Map["workers"].Int != resolved.Root.Map["workers"].Int || !reflect.DeepEqual(schemaJSON(old.Root), schemaJSON(resolved.Root)) {
			t.Fatal("legacy typed parity lost")
		}
	}
}

func TestConfinedRejectsForeignAndAliasedInputs(t *testing.T) {
	base, candidate, trusted := confinedTestRoots(t)
	confinedFile(t, base, "foreign.toml", "workers=1\n")
	confinedFile(t, candidate, "local.toml", "workers=2\n")
	if err := os.Symlink(filepath.Join(base, "foreign.toml"), filepath.Join(candidate, "link.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(base, "foreign.toml"), filepath.Join(candidate, "hard.toml")); err != nil {
		t.Fatal(err)
	}
	origins, err := OpenOrigins(base, candidate, trusted)
	if err != nil {
		t.Fatal(err)
	}
	defer origins.Close()
	var opened []string
	origins.Candidate.observe = func(name string, _ fs.FileInfo) { opened = append(opened, name) }
	for _, name := range []string{filepath.Join(base, "foreign.toml"), "../base/foreign.toml", "link.toml", "hard.toml", "./local.toml", "local.toml/../local.toml"} {
		if _, err := origins.Candidate.Read(name, MaxInputBytes); err == nil {
			t.Fatalf("accepted disallowed %s", name)
		}
	}
	if len(opened) != 0 {
		t.Fatalf("foreign opens %v", opened)
	}
	if _, err := origins.Candidate.Read("local.toml", MaxInputBytes); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opened, []string{"local.toml"}) {
		t.Fatalf("positive open %v", opened)
	}
	if _, err := OpenOrigins(base, base, trusted); err == nil {
		t.Fatal("overlapping roots accepted")
	}
	nested := filepath.Join(base, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenOrigins(base, nested, trusted); err == nil {
		t.Fatal("nested roots accepted")
	}
}

func TestConfinedNestedManifestAndImports(t *testing.T) {
	base, candidate, trusted := confinedTestRoots(t)
	for _, root := range []string{base, candidate} {
		confinedFile(t, root, "nested/stratum.toml", "version=1\n[environments.defaults]\nlayers=[\"layers/common.toml\"]\n[environments.production]\nimports=[\"defaults\"]\nlayers=[\"./layers/override.toml\"]\nschema=\"schema.json\"\n")
		confinedFile(t, root, "nested/layers/common.toml", "workers=1\n")
		confinedFile(t, root, "nested/layers/override.toml", "workers=2\n")
		confinedFile(t, root, "nested/schema.json", `{"type":"object","properties":{"workers":{"const":2}}}`)
	}
	origins, err := OpenOrigins(base, candidate, trusted)
	if err != nil {
		t.Fatal(err)
	}
	defer origins.Close()
	resolved, err := ResolveConfined(origins.Base, "nested/stratum.toml", "production", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := resolved.Verify(); err != nil || got.Schema != "validated" || resolved.Root.Map["workers"].Int != 2 {
		t.Fatalf("nested review: %#v: %v", got, err)
	}
}
