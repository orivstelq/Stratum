package reviewstage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/orivstelq/stratum/internal/gate"
	"github.com/orivstelq/stratum/internal/reviewpath"
)

const RecordVersion = 1
const SyntheticScope = "synthetic-rehearsal"
const maxRecord = 64 << 10
const maxTool = 32 << 20

var errAuthority = errors.New("trusted review identity unavailable or inconsistent")

// The record is selected by the trusted launcher, outside all staged trees.
// Until independently protected execution exists, only a synthetic rehearsal
// is supported by this implementation. Its result never grants release or
// external-candidate authority.
type ApprovedOrigin struct {
	Selection       Selection `json:"selection"`
	InventorySHA256 string    `json:"inventory_sha256"`
}

type RunIdentity struct {
	Runtime         string `json:"runtime"`
	ID              string `json:"id"`
	Attempt         int    `json:"attempt"`
	BaseCommit      string `json:"base_commit"`
	BaseTree        string `json:"base_tree"`
	CandidateCommit string `json:"candidate_commit"`
	CandidateTree   string `json:"candidate_tree"`
}

type Approval struct {
	Version                 int            `json:"version"`
	Scope                   string         `json:"scope"`
	Repository              string         `json:"repository"`
	Base                    ApprovedOrigin `json:"base"`
	Candidate               ApprovedOrigin `json:"candidate"`
	Trusted                 ApprovedOrigin `json:"trusted"`
	BaseManifest            string         `json:"base_manifest"`
	BaseManifestSHA256      string         `json:"base_manifest_sha256"`
	BaseEnvironment         string         `json:"base_environment"`
	CandidateManifest       string         `json:"candidate_manifest"`
	CandidateManifestSHA256 string         `json:"candidate_manifest_sha256"`
	CandidateEnvironment    string         `json:"candidate_environment"`
	Policy                  string         `json:"policy"`
	PolicySHA256            string         `json:"policy_sha256"`
	Host                    string         `json:"host"`
	HostSHA256              string         `json:"host_sha256"`
	EvaluatorSHA256         string         `json:"evaluator_sha256"`
	RendererSHA256          string         `json:"renderer_sha256"`
	WorkflowPath            string         `json:"workflow_path"`
	WorkflowRevision        string         `json:"workflow_revision"`
	WorkflowSHA256          string         `json:"workflow_sha256"`
	Run                     RunIdentity    `json:"run"`
}

func validEnvironment(name string) bool {
	if name == "" || len(name) > 256 {
		return false
	}
	for _, ch := range name {
		if !(ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func (a Approval) Valid() bool {
	if a.Version != RecordVersion || a.Scope != SyntheticScope || a.Repository != "synthetic-fixtures" || !validEnvironment(a.BaseEnvironment) || !validEnvironment(a.CandidateEnvironment) {
		return false
	}
	for _, origin := range []ApprovedOrigin{a.Base, a.Candidate, a.Trusted} {
		if !origin.Selection.Valid() || !sha256Pattern.MatchString(origin.InventorySHA256) {
			return false
		}
	}
	if !SelectionsDisjoint(a.Base.Selection, a.Candidate.Selection) || !SelectionsDisjoint(a.Base.Selection, a.Trusted.Selection) || !SelectionsDisjoint(a.Candidate.Selection, a.Trusted.Selection) {
		return false
	}
	for _, name := range []string{a.BaseManifest, a.CandidateManifest, a.Policy, a.WorkflowPath} {
		if !reviewpath.Valid(name) {
			return false
		}
	}
	for _, digest := range []string{a.BaseManifestSHA256, a.CandidateManifestSHA256, a.PolicySHA256, a.EvaluatorSHA256, a.RendererSHA256, a.WorkflowSHA256} {
		if !sha256Pattern.MatchString(digest) {
			return false
		}
	}
	if (a.Host == "" && a.HostSHA256 != "") || (a.Host != "" && (!reviewpath.Valid(a.Host) || !sha256Pattern.MatchString(a.HostSHA256))) {
		return false
	}
	if !sha1Pattern.MatchString(a.WorkflowRevision) || !strings.HasPrefix(a.Run.Runtime, "sha256:") || !sha256Pattern.MatchString(strings.TrimPrefix(a.Run.Runtime, "sha256:")) || a.Run.Attempt <= 0 {
		return false
	}
	if id, err := strconv.ParseUint(a.Run.ID, 10, 64); err != nil || id == 0 {
		return false
	}
	return a.Run.BaseCommit == a.Base.Selection.Commit && a.Run.BaseTree == a.Base.Selection.Tree && a.Run.CandidateCommit == a.Candidate.Selection.Commit && a.Run.CandidateTree == a.Candidate.Selection.Tree
}

func canonical(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil || len(data) >= maxRecord {
		return nil, errAuthority
	}
	return append(data, '\n'), nil
}

func readRegular(path string, limit int) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > int64(limit) {
		return nil, errAuthority
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errAuthority
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return nil, errAuthority
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	after, statErr := f.Stat()
	if err != nil || statErr != nil || len(data) > limit || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return nil, errAuthority
	}
	return data, nil
}

func FileDigest(path string, limit int) (string, error) {
	data, err := readRegular(path, limit)
	if err != nil {
		return "", err
	}
	return Digest(data), nil
}

func ReadApproval(path string) (Approval, error) {
	var a Approval
	data, err := readRegular(path, maxRecord)
	if err != nil || json.Unmarshal(data, &a) != nil || !a.Valid() {
		return Approval{}, errAuthority
	}
	expected, err := canonical(a)
	if err != nil || !bytes.Equal(data, expected) {
		return Approval{}, errAuthority
	}
	return a, nil
}

func WriteApproval(path string, approval Approval) error {
	if !approval.Valid() {
		return errAuthority
	}
	return writeCanonical(path, approval)
}

func writeCanonical(path string, v any) error {
	data, err := canonical(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errAuthority
	}
	n, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || n != len(data) || closeErr != nil {
		return errAuthority
	}
	return nil
}

func verifyTools(approval Approval, gatePath, summaryPath string) error {
	for _, tool := range []struct{ path, digest string }{{gatePath, approval.EvaluatorSHA256}, {summaryPath, approval.RendererSHA256}} {
		if !filepath.IsAbs(tool.path) || filepath.Clean(tool.path) != tool.path {
			return errAuthority
		}
		got, err := FileDigest(tool.path, maxTool)
		if err != nil || got != tool.digest {
			return errAuthority
		}
	}
	return nil
}

func verifyWorkflow(ctx context.Context, repo string, a Approval) error {
	data, err := gitOutput(ctx, repo, 41, "rev-parse", "--verify", a.WorkflowRevision+"^{commit}")
	if err != nil || string(data) != a.WorkflowRevision+"\n" {
		return errAuthority
	}
	data, err = gitOutput(ctx, repo, configFileLimit, "cat-file", "blob", a.WorkflowRevision+":"+a.WorkflowPath)
	if err != nil || Digest(data) != a.WorkflowSHA256 {
		return errAuthority
	}
	return nil
}

func fileIdentity(inv Inventory, name, digest string) bool {
	for _, e := range inv.Entries {
		if e.Path == name && e.SHA256 == digest {
			return true
		}
	}
	return false
}

type Prepared struct {
	Base      Inventory `json:"base"`
	Candidate Inventory `json:"candidate"`
	Trusted   Inventory `json:"trusted"`
}

// Prepare checks the separately provided approval and exact tool/workflow/run
// identities, then stages three distinct roots. It never runs candidate code.
func Prepare(ctx context.Context, repo, dest, gatePath, summaryPath string, a Approval, observed RunIdentity) (Prepared, error) {
	if !a.Valid() || observed != a.Run || verifyTools(a, gatePath, summaryPath) != nil || verifyWorkflow(ctx, repo, a) != nil {
		return Prepared{}, errAuthority
	}
	if !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || os.Mkdir(dest, 0700) != nil {
		return Prepared{}, errAuthority
	}
	var p Prepared
	for _, role := range []struct {
		name     string
		approved ApprovedOrigin
		target   *Inventory
	}{
		{"base", a.Base, &p.Base}, {"candidate", a.Candidate, &p.Candidate}, {"trusted", a.Trusted, &p.Trusted},
	} {
		inv, err := Stage(ctx, repo, role.approved.Selection, role.approved.InventorySHA256, filepath.Join(dest, role.name))
		if err != nil {
			return Prepared{}, err
		}
		*role.target = inv
	}
	if err := VerifyPrepared(dest, p, a); err != nil {
		return Prepared{}, err
	}
	return p, nil
}

func VerifyPrepared(dest string, p Prepared, a Approval) error {
	if !a.Valid() {
		return errAuthority
	}
	for _, role := range []struct {
		name      string
		inventory Inventory
		approved  ApprovedOrigin
	}{
		{"base", p.Base, a.Base}, {"candidate", p.Candidate, a.Candidate}, {"trusted", p.Trusted, a.Trusted},
	} {
		if role.inventory.Selection != role.approved.Selection || Verify(filepath.Join(dest, role.name), role.inventory, role.approved.InventorySHA256) != nil {
			return errAuthority
		}
	}
	if !fileIdentity(p.Base, a.BaseManifest, a.BaseManifestSHA256) || !fileIdentity(p.Candidate, a.CandidateManifest, a.CandidateManifestSHA256) || !fileIdentity(p.Trusted, a.Policy, a.PolicySHA256) || a.Host != "" && !fileIdentity(p.Trusted, a.Host, a.HostSHA256) {
		return errAuthority
	}
	return nil
}

// Result binds the complete validated report or refusal to a specific approved
// record and live run context. It remains outside the canonical Gate v1 stream.
type Result struct {
	Version        int      `json:"version"`
	Scope          string   `json:"scope"`
	Approval       Approval `json:"approval"`
	ApprovalSHA256 string   `json:"approval_sha256"`
	Exit           int      `json:"exit"`
	ReportSHA256   string   `json:"report_sha256"`
	SummarySHA256  string   `json:"summary_sha256"`
	Disposition    string   `json:"disposition"`
}

// Record validates result bytes and process status. The caller supplies the
// live trusted runtime/revision identities and the wrapper's real exit value.
// Operational failures are recorded as unavailable and can never approve.
func Record(a Approval, observed RunIdentity, actualExit int, report, stderr, summary []byte) (Result, error) {
	if !a.Valid() || observed != a.Run || actualExit < 0 || actualExit > 2 || len(report) > gate.MaxReportBytes || len(stderr) > 1024 || len(summary) == 0 || len(summary) > gate.MaxReportBytes {
		return Result{}, errAuthority
	}
	canonicalApproval, err := canonical(a)
	if err != nil {
		return Result{}, err
	}
	r := Result{Version: RecordVersion, Scope: SyntheticScope, Approval: a, ApprovalSHA256: Digest(canonicalApproval), Exit: actualExit, ReportSHA256: Digest(report), SummarySHA256: Digest(summary), Disposition: "unavailable"}
	if actualExit == 2 {
		if len(report) != 0 {
			return Result{}, errAuthority
		}
		return r, nil
	}
	if len(stderr) != 0 {
		return Result{}, errAuthority
	}
	decision, err := gate.DecodeReport(report)
	if err != nil || decision.Base.Environment != a.BaseEnvironment || decision.Candidate.Environment != a.CandidateEnvironment || (actualExit == 0) != (decision.Status == "allowed") {
		return Result{}, errAuthority
	}
	r.Disposition = decision.Status
	return r, nil
}

// RecordDirectory verifies the independently selected tool identities again and
// reads the wrapper's bounded outputs from its fresh trusted output directory.
func RecordDirectory(a Approval, observed RunIdentity, gatePath, summaryPath, dir string, actualExit int) (Result, error) {
	if verifyTools(a, gatePath, summaryPath) != nil {
		return Result{}, errAuthority
	}
	status, err := readRegular(filepath.Join(dir, "exit-status"), 16)
	if err != nil || string(status) != strconv.Itoa(actualExit)+"\n" {
		return Result{}, errAuthority
	}
	report, err := readRegular(filepath.Join(dir, "decision.json"), gate.MaxReportBytes)
	if err != nil {
		return Result{}, err
	}
	stderr, err := readRegular(filepath.Join(dir, "diagnostic.txt"), 1024)
	if err != nil {
		return Result{}, err
	}
	summary, err := readRegular(filepath.Join(dir, "review.md"), gate.MaxReportBytes)
	if err != nil {
		return Result{}, err
	}
	// Independently execute the approved renderer against the same report and
	// compare the exact result; a nonempty forged summary cannot confer approval.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, summaryPath, strconv.Itoa(actualExit), filepath.Join(dir, "decision.json"))
	cmd.Env = []string{"GOMAXPROCS=2", "GOTELEMETRY=off", "GOTRACEBACK=none", "LC_ALL=C"}
	cmd.Stderr = io.Discard
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return Result{}, errAuthority
	}
	data, readErr := io.ReadAll(io.LimitReader(out, gate.MaxReportBytes+1))
	if readErr != nil || len(data) > gate.MaxReportBytes {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	rendererStatus := 0
	if waitErr != nil {
		var exit *exec.ExitError
		if !errors.As(waitErr, &exit) {
			return Result{}, errAuthority
		}
		rendererStatus = exit.ExitCode()
	}
	if readErr != nil || ctx.Err() != nil || rendererStatus != actualExit || !bytes.Equal(data, summary) {
		return Result{}, errAuthority
	}
	return Record(a, observed, actualExit, report, stderr, summary)
}

func VerifyRecord(record Result, a Approval, observed RunIdentity, actualExit int, report, stderr, summary []byte) error {
	actual, err := Record(a, observed, actualExit, report, stderr, summary)
	if err != nil {
		return err
	}
	left, e1 := canonical(record)
	right, e2 := canonical(actual)
	if e1 != nil || e2 != nil || !bytes.Equal(left, right) {
		return errAuthority
	}
	return nil
}
