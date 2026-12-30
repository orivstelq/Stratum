package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func inspectCLI(t *testing.T, manifest string, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	open := func(name string) *os.File {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	out, diag := open("stdout"), open("stderr")
	code := run(append([]string{"--manifest", manifest}, args...), []string{"COMPAT_PRIVATE=runtime-only"}, os.Stdin, out, diag)
	return code, readTestFile(t, out.Name()), readTestFile(t, diag.Name())
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Captured from v0.1.0. Only the checkout-specific prefix is normalized.
func TestBaselineOutputs(t *testing.T) {
	dir, err := filepath.Abs("testdata/compat")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		golden, args string
		status       int
	}{
		{"explain.json", "explain /a~1b~0 --env prod --json", 0},
		{"explain.text", "explain /a~1b~0 --env prod", 0},
		{"diff.json", "diff base prod --json", 0},
		{"diff.text", "diff base prod", 0},
		{"verify.json", "verify --env prod --json", 0},
		{"verify.text", "verify --env prod", 0},
		{"incomplete", "verify --env base --json", 2},
		{"run", "run --env prod -- /usr/bin/printenv WORKERS", 0},
		{"diff.json", "diff base prod --json --fail-on-change", 1},
		{"diff.text", "diff base prod --fail-on-change", 1},
	} {
		t.Run(tc.args, func(t *testing.T) {
			code, out, diag := inspectCLI(t, filepath.Join(dir, "stratum.toml"), strings.Fields(tc.args)...)
			want := readTestFile(t, filepath.Join(dir, tc.golden+".golden"))
			wantErr := ""
			if tc.status == 2 {
				wantErr = readTestFile(t, filepath.Join(dir, "incomplete.err.golden"))
			}
			if code != tc.status || strings.ReplaceAll(out, dir+"/", "DIR/") != want || diag != wantErr {
				t.Errorf("exit %d, output %q, diagnostic %q", code, out, diag)
			}
		})
	}
}

func TestVerifyAll(t *testing.T) {
	file := "testdata/compat/stratum.toml"
	want := `{"status":"incomplete","environments":[{"environment":"base","status":"incomplete","schema":"incomplete"},{"environment":"prod","status":"ok","schema":"validated"}]}` + "\n"
	for range 3 {
		code, out, diag := inspectCLI(t, file, "--json", "verify", "--all")
		if code != 2 || out != want || diag != `stratum: environment "base": schema validation incomplete because secret references are unresolved`+"\n" {
			t.Fatal(code, out, diag)
		}
	}
	code, out, _ := inspectCLI(t, file, "verify", "--all")
	if code != 2 || out != "base incomplete (schema incomplete)\nprod ok (schema validated)\noverall incomplete\n" {
		t.Fatal(code, out)
	}
}

func TestVerifyAllLimit(t *testing.T) {
	var s strings.Builder
	s.WriteString("version=1\n")
	for i := range maxVerifyEnvironments {
		fmt.Fprintf(&s, "[environments.e%02d]\n", i)
	}
	file := filepath.Join(t.TempDir(), "stratum.toml")
	check := func() (int, string, string) {
		if err := os.WriteFile(file, []byte(s.String()), 0600); err != nil {
			t.Fatal(err)
		}
		return inspectCLI(t, file, "verify", "--all", "--json")
	}
	code, out, diag := check()
	if code != 0 || strings.Count(out, `"schema":"not_configured"`) != maxVerifyEnvironments || diag != "" {
		t.Fatal(code, out, diag)
	}
	s.WriteString("[environments.extra]\nlayers=['missing.json']\n")
	code, out, diag = check()
	if code != 2 || out != "" || !strings.Contains(diag, "at most 32") {
		t.Fatal(code, out, diag)
	}
}

func TestInspectionSwitches(t *testing.T) {
	for _, args := range []string{"verify --all --env prod", "verify --all prod", "verify --all=true", "verify --all --all", "diff a b --all", "verify --env prod --fail-on-change", "diff a b --fail-on-change=no", "explain /x --env prod --all", "run --all --env prod -- cmd"} {
		if _, err := parseArgs(strings.Fields(args)); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}

func TestInspectionFailures(t *testing.T) {
	file := "testdata/compat/stratum.toml"
	for _, args := range []string{"verify --all --env prod", "verify --env missing", "diff base bad --fail-on-change", "explain /missing --env prod", "verify --env base"} {
		code, out, diag := inspectCLI(t, file, strings.Fields(args)...)
		if code != 2 || out != "" || diag == "" {
			t.Fatal(args, code, out, diag)
		}
	}
	for _, args := range []string{"--help", "verify --all", "verify --all --json", "verify --env prod", "diff base prod", "diff base prod --json", "diff base base --json", "explain /workers --env prod"} {
		out, err := os.CreateTemp(t.TempDir(), "closed")
		if err != nil {
			t.Fatal(err)
		}
		out.Close()
		diag, err := os.CreateTemp(t.TempDir(), "stderr")
		if err != nil {
			t.Fatal(err)
		}
		argv := strings.Fields(args)
		if args != "--help" {
			argv = append([]string{"--manifest", file}, argv...)
		}
		code := run(argv, nil, os.Stdin, out, diag)
		diag.Close()
		if code != 2 || !strings.Contains(readTestFile(t, diag.Name()), "cannot write output") {
			t.Fatal(args, code)
		}
	}
}

func TestReleaseVersion(t *testing.T) {
	version, commit := buildVersion, buildCommit
	defer func() { buildVersion, buildCommit = version, commit }()
	buildVersion, buildCommit = "v0.2.0-rc.1", strings.Repeat("a", 40)
	if got := versionLine(); got != "stratum v0.2.0-rc.1 (commit "+buildCommit+")" {
		t.Fatal(got)
	}
	buildVersion, buildCommit = "devel", "unknown"
	if !strings.HasPrefix(versionLine(), "stratum ") {
		t.Fatal("missing version prefix")
	}
}
