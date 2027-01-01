package reviewstage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
)

// SyntheticApproval prepares a record for a maintainer-controlled disposable
// fixture repo only. The digest is an offline rehearsal, not human approval.
// The selected paths are fixed and no external submission is accepted.
func SyntheticApproval(ctx context.Context, repo, commit, tree, gatePath, summaryPath string, observed RunIdentity) (Approval, error) {
	if !sha1Pattern.MatchString(commit) || !sha1Pattern.MatchString(tree) || observed.BaseCommit != commit || observed.CandidateCommit != commit || observed.BaseTree != tree || observed.CandidateTree != tree {
		return Approval{}, errAuthority
	}
	a := Approval{Version: RecordVersion, Scope: SyntheticScope, Repository: "synthetic-fixtures", BaseManifest: "stratum.toml", BaseEnvironment: "production", CandidateManifest: "stratum.toml", CandidateEnvironment: "production", Policy: "review.toml", WorkflowPath: "trusted/workflow.yml", WorkflowRevision: commit, Run: observed}
	for _, role := range []struct {
		name     string
		approval *ApprovedOrigin
		filename string
		digest   *string
	}{
		{"base", &a.Base, a.BaseManifest, &a.BaseManifestSHA256},
		{"candidate", &a.Candidate, a.CandidateManifest, &a.CandidateManifestSHA256},
		{"trusted", &a.Trusted, a.Policy, &a.PolicySHA256},
	} {
		data, err := gitOutput(ctx, repo, 41, "rev-parse", "--verify", commit+":"+role.name)
		if err != nil {
			return Approval{}, err
		}
		selection := Selection{Commit: commit, Tree: tree, Subtree: role.name, SubtreeTree: strings.TrimSuffix(string(data), "\n")}
		inventory, err := Inspect(ctx, repo, selection)
		if err != nil {
			return Approval{}, err
		}
		digest, err := inventory.Digest()
		if err != nil {
			return Approval{}, err
		}
		*role.approval = ApprovedOrigin{Selection: selection, InventorySHA256: digest}
		for _, entry := range inventory.Entries {
			if entry.Path == role.filename {
				*role.digest = entry.SHA256
			}
		}
	}
	var err error
	a.EvaluatorSHA256, err = FileDigest(gatePath, maxTool)
	if err != nil {
		return Approval{}, err
	}
	a.RendererSHA256, err = FileDigest(summaryPath, maxTool)
	if err != nil {
		return Approval{}, err
	}
	workflow, err := gitOutput(ctx, repo, configFileLimit, "cat-file", "blob", commit+":"+a.WorkflowPath)
	if err != nil {
		return Approval{}, err
	}
	a.WorkflowSHA256 = Digest(workflow)
	if !a.Valid() {
		return Approval{}, errAuthority
	}
	return a, nil
}

const configFileLimit = 4 << 20
const maxPrepared = 8 << 20

func WritePrepared(path string, p Prepared) error {
	data, err := json.Marshal(p)
	if err != nil || len(data) > maxPrepared {
		return errAuthority
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errAuthority
	}
	n, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || n != len(data)+1 {
		return errAuthority
	}
	return nil
}

func ReadPrepared(path string) (Prepared, error) {
	var p Prepared
	data, err := readRegular(path, maxPrepared+1)
	if err != nil || json.Unmarshal(data, &p) != nil {
		return Prepared{}, errAuthority
	}
	encoded, err := json.Marshal(p)
	if err != nil || !bytes.Equal(append(encoded, '\n'), data) {
		return Prepared{}, errAuthority
	}
	return p, nil
}

func WriteResult(path string, r Result) error { return writeCanonical(path, r) }
