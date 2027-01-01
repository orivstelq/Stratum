package reviewstage

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixtureGit(t testing.TB, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_COUNT=0", "GIT_AUTHOR_NAME=synthetic", "GIT_AUTHOR_EMAIL=synthetic@invalid", "GIT_COMMITTER_NAME=synthetic", "GIT_COMMITTER_EMAIL=synthetic@invalid"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic git: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func fixtureWrite(t testing.TB, root, path, data string) {
	t.Helper()
	name := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixtureRepository(t *testing.T) (string, string, string) {
	t.Helper()
	repo := t.TempDir()
	fixtureGit(t, repo, "init", "-q")
	for _, side := range []string{"base", "candidate"} {
		fixtureWrite(t, repo, side+"/stratum.toml", "version=1\n[environments.production]\nlayers=[\"nested/service.toml\"]\n")
		fixtureWrite(t, repo, side+"/nested/service.toml", "workers=2\n")
	}
	fixtureWrite(t, repo, "trusted/review.toml", "version=1\n")
	fixtureWrite(t, repo, "trusted/workflow.yml", "synthetic workflow identity\n")
	fixtureWrite(t, repo, "candidate/review.toml", "version=1\nrequire_schemas=false\n")
	fixtureWrite(t, repo, "candidate/workflow.yml", "alternate synthetic data\n")
	fixtureWrite(t, repo, "candidate/renderer.txt", "alternate synthetic data\n")
	if err := os.Mkdir(filepath.Join(repo, "unsupported"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../base/nested/service.toml", filepath.Join(repo, "unsupported/link.toml")); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, repo, "add", "--all")
	fixtureGit(t, repo, "commit", "-qm", "synthetic blobs")
	return repo, fixtureGit(t, repo, "rev-parse", "HEAD"), fixtureGit(t, repo, "rev-parse", "HEAD^{tree}")
}

func TestApprovedStagingAndMutation(t *testing.T) {
	repo, commit, tree := fixtureRepository(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	selection := Selection{Commit: commit, Tree: tree, Subtree: "base", SubtreeTree: fixtureGit(t, repo, "rev-parse", "HEAD:base")}
	inventory, err := Inspect(ctx, repo, selection)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := inventory.Digest()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dest := filepath.Join(root, "staged")
	t.Cleanup(func() {
		_ = filepath.Walk(dest, func(path string, info os.FileInfo, err error) error {
			if err == nil && info.IsDir() {
				_ = os.Chmod(path, 0700)
			}
			return nil
		})
	})
	staged, err := Stage(ctx, repo, selection, digest, dest)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(dest, staged, digest); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dest, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dest, "nested/service.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dest, "nested"), 0555); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dest, staged, digest); err == nil {
		t.Fatal("omitted approved blob accepted")
	}
	wrong := selection
	wrong.Tree = strings.Repeat("0", 40)
	if _, err := Inspect(ctx, repo, wrong); err == nil {
		t.Fatal("wrong tree accepted")
	}
	unsupported := Selection{Commit: commit, Tree: tree, Subtree: "unsupported", SubtreeTree: fixtureGit(t, repo, "rev-parse", "HEAD:unsupported")}
	if _, err := Inspect(ctx, repo, unsupported); err == nil {
		t.Fatal("unsupported staging link accepted")
	}
}

func TestSyntheticAuthorityRecord(t *testing.T) {
	repo, commit, tree := fixtureRepository(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tools := t.TempDir()
	fixtureWrite(t, tools, "evaluator", "fixture evaluator bytes")
	fixtureWrite(t, tools, "renderer", "fixture renderer bytes")
	evaluator, renderer := filepath.Join(tools, "evaluator"), filepath.Join(tools, "renderer")
	observed := RunIdentity{Runtime: "sha256:" + strings.Repeat("1", 64), ID: "123", Attempt: 1, BaseCommit: commit, BaseTree: tree, CandidateCommit: commit, CandidateTree: tree}
	a, err := SyntheticApproval(ctx, repo, commit, tree, evaluator, renderer, observed)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dest := filepath.Join(root, "staged")
	t.Cleanup(func() {
		_ = filepath.Walk(dest, func(path string, info os.FileInfo, err error) error {
			if err == nil && info.IsDir() {
				_ = os.Chmod(path, 0700)
			}
			return nil
		})
	})
	prepared, err := Prepare(ctx, repo, dest, evaluator, renderer, a, observed)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyPrepared(dest, prepared, a); err != nil {
		t.Fatal(err)
	}
	if err := WriteApproval(filepath.Join(root, "approval.json"), a); err != nil {
		t.Fatal(err)
	}
	if loaded, err := ReadApproval(filepath.Join(root, "approval.json")); err != nil || loaded != a {
		t.Fatalf("approval identity: %v", err)
	}
	report := []byte("{\"version\":1,\"status\":\"allowed\",\"base\":{\"environment\":\"production\",\"schema\":\"validated\"},\"candidate\":{\"environment\":\"production\",\"schema\":\"validated\"},\"decisions\":[],\"summary\":{\"changes\":0,\"allowed\":0,\"denied\":0}}\n")
	summary := []byte("synthetic summary")
	record, err := Record(a, observed, 0, report, nil, summary)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyRecord(record, a, observed, 0, report, nil, summary); err != nil {
		t.Fatal(err)
	}
	stale := observed
	stale.CandidateCommit = strings.Repeat("0", 40)
	if _, err := Record(a, stale, 0, report, nil, summary); err == nil {
		t.Fatal("stale candidate accepted")
	}
	if _, err := Record(a, observed, 1, report, nil, summary); err == nil {
		t.Fatal("mismatched result accepted")
	}
	if _, err := Record(a, observed, 2, report, nil, summary); err == nil {
		t.Fatal("provisional report accepted")
	}
	if err := VerifyRecord(record, a, observed, 0, report, nil, []byte("alternate renderer result")); err == nil {
		t.Fatal("modified result accepted")
	}
	changed := a
	changed.PolicySHA256 = strings.Repeat("0", 64)
	if err := VerifyPrepared(dest, prepared, changed); err == nil {
		t.Fatal("policy mismatch accepted")
	}
	if _, err := Prepare(ctx, repo, filepath.Join(root, "wrong-tool"), renderer, renderer, a, observed); err == nil {
		t.Fatal("wrong evaluator accepted")
	}
	changed = a
	changed.Candidate = a.Base
	if changed.Valid() {
		t.Fatal("overlapping selections accepted")
	}
	if (Approval{}).Valid() {
		t.Fatal("missing approval accepted")
	}
}

func TestStagingRejectsCaseAliasesInGitObjects(t *testing.T) {
	repo, commit, _ := fixtureRepository(t)
	blob := fixtureGit(t, repo, "rev-parse", commit+":base/nested/service.toml")
	makeTree := func(input string) string {
		t.Helper()
		cmd := exec.Command("git", "-C", repo, "mktree")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("synthetic mktree: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	aliasTree := makeTree("100644 blob " + blob + "\tConfig.toml\n100644 blob " + blob + "\tconfig.toml\n")
	rootTree := makeTree("040000 tree " + aliasTree + "\talias\n")
	aliasCommit := fixtureGit(t, repo, "commit-tree", rootTree, "-m", "synthetic case alias tree")
	selection := Selection{Commit: aliasCommit, Tree: rootTree, Subtree: "alias", SubtreeTree: aliasTree}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := Inspect(ctx, repo, selection); err == nil {
		t.Fatal("case-normalized duplicate accepted")
	}
}
