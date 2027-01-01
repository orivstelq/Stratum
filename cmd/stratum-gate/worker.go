package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/orivstelq/stratum/internal/gate"
)

const (
	workerMode      = "--internal-worker-v1"
	protocolVersion = 1
	maxRequest      = 64 << 10
	maxResponse     = gate.MaxReportBytes + 1024
	maxDiagnostic   = 1024
	defaultTimeout  = 30 * time.Second
	maxTimeout      = 2 * time.Minute
	minTimeout      = 10 * time.Millisecond
)

// Paths and environment identifiers travel on stdin, never in worker argv.
// There is no implicit ambient host snapshot.
type request struct {
	Version   int                 `json:"version"`
	Base      gate.Input          `json:"base"`
	Candidate gate.Input          `json:"candidate"`
	Policy    string              `json:"policy"`
	Host      string              `json:"host"`
	Roots     *gate.ConfinedRoots `json:"confined_roots,omitempty"`
}
type response struct {
	Version    int          `json:"version"`
	Report     *gate.Report `json:"report"`
	Diagnostic string       `json:"diagnostic"`
}

var (
	errProtocol    = errors.New("invalid worker response")
	errRequest     = errors.New("invalid or oversized worker request")
	errTimeout     = errors.New("review timed out")
	errInterrupted = errors.New("review interrupted")
	errWorkerLimit = errors.New("worker output limit exceeded")
	errWorkerExit  = errors.New("worker failed")
	errWorkerStart = errors.New("cannot start worker")
	ruleDiagnostic = regexp.MustCompile(`^policy: (grant|deny) [1-9][0-9]{0,2}: (invalid policy|review resource limit exceeded)$`)
	sideDiagnostic = regexp.MustCompile(`^base: schema=(not_checked|not_configured|validated|incomplete|failed) (ok|configuration_failed|schema_required|schema_incomplete|schema_failed); candidate: schema=(not_checked|not_configured|validated|incomplete|failed) (ok|configuration_failed|schema_required|schema_incomplete|schema_failed)$`)
)

func safeDiagnostic(s string) bool {
	if len(s) > maxDiagnostic {
		return false
	}
	if fields := sideDiagnostic.FindStringSubmatch(s); len(fields) == 5 {
		valid := func(schema, reason string) bool {
			switch schema {
			case "not_checked":
				return reason == "configuration_failed"
			case "not_configured":
				return reason == "ok" || reason == "schema_required"
			case "validated":
				return reason == "ok"
			case "incomplete":
				return reason == "schema_incomplete"
			case "failed":
				return reason == "schema_failed"
			}
			return false
		}
		return valid(fields[1], fields[2]) && valid(fields[3], fields[4]) && (fields[2] != "ok" || fields[4] != "ok")
	}
	return ruleDiagnostic.MatchString(s) || slices.Contains([]string{
		"policy: cannot open input", "policy: expected a regular input file", "policy: cannot read input", "policy: invalid policy", "policy: review resource limit exceeded", "policy: duplicate rule ID", "policy: duplicate grant path", "policy: duplicate deny path and scope",
		"host snapshot: cannot open input", "host snapshot: expected a regular input file", "host snapshot: cannot read input", "host snapshot: invalid host snapshot", "host snapshot: invalid host snapshot mapping", "host snapshot: review resource limit exceeded",
		"confined input unavailable", "grant path does not address a terminal", "deny path traverses an array", "invalid policy", "review resource limit exceeded", "cannot render report", "evaluation failed",
	}, s)
}

func encode(v any, limit int) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil || len(data)+1 > limit {
		return nil, errRequest
	}
	return append(data, '\n'), nil
}

func validRequest(r request) bool {
	if r.Version != protocolVersion || r.Base.Manifest == "" || r.Base.Environment == "" || r.Candidate.Manifest == "" || r.Candidate.Environment == "" || r.Policy == "" {
		return false
	}
	remaining := maxRequest
	fields := []string{r.Base.Manifest, r.Base.Environment, r.Candidate.Manifest, r.Candidate.Environment, r.Policy, r.Host}
	if r.Roots != nil {
		if !r.Roots.Valid() {
			return false
		}
		fields = append(fields, r.Roots.Base, r.Roots.Candidate, r.Roots.Trusted)
	}
	for _, field := range fields {
		remaining -= len(field)
		if remaining < 0 || !utf8.ValidString(field) || strings.ContainsRune(field, 0) {
			return false
		}
	}
	return true
}

func decodeRequest(data []byte) (request, error) {
	var r request
	if len(data) > maxRequest || json.Unmarshal(data, &r) != nil || !validRequest(r) {
		return r, errRequest
	}
	canonical, err := encode(r, maxRequest)
	if err != nil || !bytes.Equal(data, canonical) {
		return request{}, errRequest
	}
	return r, nil
}

type responseWire struct {
	Version    int             `json:"version"`
	Report     json.RawMessage `json:"report"`
	Diagnostic string          `json:"diagnostic"`
}

func decodeResponse(data []byte, r request) (response, error) {
	var wire responseWire
	if len(data) > maxResponse || json.Unmarshal(data, &wire) != nil || wire.Version != protocolVersion {
		return response{}, errProtocol
	}
	canonical, err := encode(wire, maxResponse)
	if err != nil || !bytes.Equal(data, canonical) {
		return response{}, errProtocol
	}
	result := response{Version: wire.Version, Diagnostic: wire.Diagnostic}
	if bytes.Equal(wire.Report, []byte("null")) {
		if !safeDiagnostic(result.Diagnostic) {
			return response{}, errProtocol
		}
		return result, nil
	}
	if result.Diagnostic != "" {
		return response{}, errProtocol
	}
	report, err := gate.DecodeReport(append(wire.Report, '\n'))
	if err != nil || report.Base.Environment != r.Base.Environment || report.Candidate.Environment != r.Candidate.Environment {
		return response{}, errProtocol
	}
	result.Report = &report
	return result, nil
}

func evaluate(r request) (gate.Report, string) {
	if r.Roots != nil {
		report, err := gate.ReviewConfined(*r.Roots, r.Base, r.Candidate, r.Policy, r.Host)
		if err != nil {
			return gate.Report{}, err.Error()
		}
		return report, ""
	}
	p, err := gate.LoadPolicy(r.Policy)
	if err != nil {
		return gate.Report{}, "policy: " + err.Error()
	}
	var host map[string]string
	if r.Host != "" {
		host, err = gate.LoadHostSnapshot(r.Host)
		if err != nil {
			return gate.Report{}, "host snapshot: " + err.Error()
		}
	}
	report, err := gate.Review(p, r.Base, r.Candidate, host)
	if err != nil {
		return gate.Report{}, err.Error()
	}
	return report, ""
}

func worker(stdin io.Reader, stdout io.Writer) int {
	data, err := io.ReadAll(io.LimitReader(stdin, maxRequest+1))
	if err != nil {
		return 2
	}
	r, err := decodeRequest(data)
	if err != nil {
		return 2
	}
	report, diag := evaluate(r)
	result := response{Version: protocolVersion}
	if diag != "" {
		if !safeDiagnostic(diag) {
			diag = "evaluation failed"
		}
		result.Diagnostic = diag
	} else if _, err := gate.Render(report, true); err != nil {
		result.Diagnostic = "cannot render report"
	} else {
		result.Report = &report
	}
	data, err = encode(result, maxResponse)
	if err != nil {
		return 2
	}
	n, err := stdout.Write(data)
	if err != nil || n != len(data) {
		return 2
	}
	// The worker status describes protocol transport only. Its JSON envelope is
	// private, never a public decision document.
	return 0
}

// The worker inherits only this explicit environment. Go's heap target is
// soft; the supervisor's process deadline is independent of garbage collection.
var workerEnvironment = []string{"GOMAXPROCS=2", "GOMEMLIMIT=512MiB", "GOTRACEBACK=none", "GOTELEMETRY=off", "LC_ALL=C", "TZ=UTC"}

type capture struct {
	data     bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (c *capture) Write(b []byte) (int, error) {
	if len(b) > c.limit-c.data.Len() {
		c.overflow = true
		c.cancel()
		return len(b), nil
	}
	if !c.overflow {
		_, _ = c.data.Write(b)
	}
	return len(b), nil
}

func supervise(ctx context.Context, timeout time.Duration, executable string, args []string, r request) (response, error) {
	if ctx.Err() != nil {
		return response{}, errInterrupted
	}
	if !validRequest(r) {
		return response{}, errRequest
	}
	data, err := encode(r, maxRequest)
	if err != nil {
		return response{}, errRequest
	}
	deadline, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	processCtx, cancel := context.WithCancel(deadline)
	defer cancel()
	out := &capture{limit: maxResponse, cancel: cancel}
	// Never retain or forward worker stderr. Unexpected output is a protocol
	// failure even when a worker returns an otherwise plausible report.
	diag := &capture{limit: 0, cancel: cancel}
	cmd := exec.CommandContext(processCtx, executable, args...)
	cmd.Env = slices.Clone(workerEnvironment)
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = out
	cmd.Stderr = diag
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return response{}, errInterrupted
		}
		if deadline.Err() != nil {
			return response{}, errTimeout
		}
		return response{}, errWorkerStart
	}
	err = cmd.Wait() // Every started worker is reaped, even after cancellation.
	if ctx.Err() != nil {
		return response{}, errInterrupted
	}
	if deadline.Err() != nil {
		return response{}, errTimeout
	}
	if out.overflow {
		return response{}, errWorkerLimit
	}
	if diag.overflow {
		return response{}, errProtocol
	}
	if err != nil {
		return response{}, errWorkerExit
	}
	result, err := decodeResponse(out.data.Bytes(), r)
	if ctx.Err() != nil {
		return response{}, errInterrupted
	}
	if deadline.Err() != nil {
		return response{}, errTimeout
	}
	return result, err
}

func runWorker(ctx context.Context, timeout time.Duration, r request) (response, error) {
	executable, err := os.Executable()
	if err != nil {
		return response{}, errWorkerStart
	}
	return supervise(ctx, timeout, executable, []string{workerMode}, r)
}
