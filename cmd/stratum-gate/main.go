package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/orivstelq/stratum/internal/gate"
)

const usage = `Usage:
  stratum-gate --base-manifest PATH --base-env NAME --candidate-manifest PATH --candidate-env NAME --policy PATH [--host-snapshot PATH] [--timeout DURATION] [--json]
  stratum-gate --help | --version

Host mappings use only an optional explicit TOML snapshot (default empty).
Review timeout defaults to 30s (10ms–2m).
Exit 0 allowed, 1 denied, 2 usage or operational failure.
`

var buildVersion = "v0.3.0-dev"
var buildCommit = "unknown"

func versionLine() string {
	version, commit := buildVersion, buildCommit
	if info, ok := debug.ReadBuildInfo(); ok {
		if commit == "unknown" {
			dirty := false
			for _, setting := range info.Settings {
				switch setting.Key {
				case "vcs.revision":
					commit = setting.Value
				case "vcs.modified":
					dirty = setting.Value == "true"
				}
			}
			if commit != "unknown" && dirty {
				commit += "-dirty"
			}
		}
		// Local source builds can infer v0.2.0+dirty from the repository's
		// last tag, which pre-dates Gate. Keep the companion's development
		// version when VCS identity is available. Versioned module installs
		// without local VCS metadata may use the selected module version.
		if version == "v0.3.0-dev" && commit == "unknown" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
	}
	return "stratum-gate " + version + " (commit " + commit + "; policy/report v1)\n"
}

type options struct {
	base, candidate gate.Input
	policy, host    string
	machine         bool
	timeout         time.Duration
}

func parseArgs(args []string) (options, error) {
	opts := options{timeout: defaultTimeout}
	var timeout string
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		name, value, assigned := strings.Cut(args[i], "=")
		if seen[name] {
			return opts, errors.New("option repeated")
		}
		seen[name] = true
		var dest *string
		switch name {
		case "--base-manifest":
			dest = &opts.base.Manifest
		case "--base-env":
			dest = &opts.base.Environment
		case "--candidate-manifest":
			dest = &opts.candidate.Manifest
		case "--candidate-env":
			dest = &opts.candidate.Environment
		case "--policy":
			dest = &opts.policy
		case "--host-snapshot":
			dest = &opts.host
		case "--timeout":
			dest = &timeout
		case "--json":
			if assigned {
				return opts, errors.New("--json takes no value")
			}
			opts.machine = true
			continue
		default:
			return opts, errors.New("unknown option")
		}
		if !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			value = args[i]
		}
		if value == "" {
			return opts, errors.New("option requires a value")
		}
		*dest = value
	}
	if opts.base.Manifest == "" || opts.base.Environment == "" || opts.candidate.Manifest == "" || opts.candidate.Environment == "" || opts.policy == "" {
		return opts, errors.New("both manifests, both environments and policy are required")
	}
	if seen["--timeout"] {
		duration, err := time.ParseDuration(timeout)
		if err != nil || duration < minTimeout || duration > maxTimeout {
			return opts, errors.New("timeout must be between 10ms and 2m")
		}
		opts.timeout = duration
	}
	return opts, nil
}

func fail(stderr io.Writer, message string) int {
	_ = output(context.Background(), stderr, []byte("stratum-gate: "+message+"\n"))
	return 2
}
func write(ctx context.Context, stdout, stderr io.Writer, data []byte, status int) int {
	if err := output(ctx, stdout, data); err != nil {
		if ctx.Err() != nil {
			return fail(stderr, "review interrupted")
		}
		return fail(stderr, "cannot write output")
	}
	if ctx.Err() != nil {
		return fail(stderr, "review interrupted")
	}
	return status
}
func run(args []string, stdout, stderr io.Writer) int {
	return runContext(context.Background(), args, stdout, stderr)
}

const confinedMode = "--internal-confined-review-v1"

func runContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == confinedMode {
		return runConfinedContext(ctx, args[1:], stdout, stderr)
	}
	if len(args) == 1 {
		switch args[0] {
		case "--help", "-h":
			return write(ctx, stdout, stderr, []byte(usage), 0)
		case "--version":
			return write(ctx, stdout, stderr, []byte(versionLine()), 0)
		}
	}
	opts, err := parseArgs(args)
	if err != nil {
		return fail(stderr, err.Error())
	}
	return runReview(ctx, opts, nil, stdout, stderr)
}

// Internal trusted launcher interface. Fixed root arguments are distinct
// from the legacy public CLI and cannot be inferred from manifest contents.
func runConfinedContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) < 6 || args[0] != "--base-root" || args[2] != "--candidate-root" || args[4] != "--trusted-root" {
		return fail(stderr, "confined input unavailable")
	}
	roots := gate.ConfinedRoots{Base: args[1], Candidate: args[3], Trusted: args[5]}
	if !roots.Valid() {
		return fail(stderr, "confined input unavailable")
	}
	opts, err := parseArgs(args[6:])
	if err != nil {
		return fail(stderr, err.Error())
	}
	return runReview(ctx, opts, &roots, stdout, stderr)
}

func runReview(ctx context.Context, opts options, roots *gate.ConfinedRoots, stdout, stderr io.Writer) int {
	r := request{Version: protocolVersion, Base: opts.base, Candidate: opts.candidate, Policy: opts.policy, Host: opts.host, Roots: roots}
	result, err := runWorker(ctx, opts.timeout, r)
	if err != nil {
		return fail(stderr, err.Error())
	}
	if result.Diagnostic != "" {
		return fail(stderr, result.Diagnostic)
	}
	report := *result.Report
	data, err := gate.Render(report, opts.machine)
	if err != nil {
		return fail(stderr, "cannot render report")
	}
	status := 0
	if report.Status == "denied" {
		status = 1
	}
	return write(ctx, stdout, stderr, data, status)
}
func main() {
	signal.Ignore(syscall.SIGPIPE)
	if len(os.Args) == 2 && os.Args[1] == workerMode {
		os.Exit(worker(os.Stdin, os.Stdout))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
