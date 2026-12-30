package main

import (
	"errors"
	"strings"
)

const usage = `Usage:
  stratum [--manifest PATH] explain /POINTER --env NAME [--json]
  stratum [--manifest PATH] diff OLD NEW [--fail-on-change] [--json]
  stratum [--manifest PATH] verify (--env NAME | --all) [--json]
  stratum [--manifest PATH] run --env NAME -- COMMAND [ARGS...]
  stratum [explain|diff|verify|run] --help
  stratum --version

The default manifest is ./stratum.toml. Options may appear before or after
operands. Use -- to end option parsing.
verify --all checks up to 32 environments in name order. Failed or
incomplete verification exits 2. diff --fail-on-change exits 1 on drift.
Other errors: 2 usage/configuration, 3 secret, 4 launch. run passes
through the child status.
`

type options struct {
	command, manifest, env        string
	operands, child               []string
	json, help, all, failOnChange bool
}

func parseArgs(args []string) (options, error) {
	opts := options{manifest: "./stratum.toml"}
	seen := make(map[string]bool)
	positional := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positional && arg == "--" {
			if opts.command == "run" {
				opts.child = args[i+1:]
				break
			}
			positional = true
			continue
		}
		if positional || !strings.HasPrefix(arg, "-") {
			if opts.command == "" {
				switch arg {
				case "explain", "diff", "verify", "run":
					opts.command = arg
				default:
					return options{}, errors.New("unknown command")
				}
			} else {
				opts.operands = append(opts.operands, arg)
			}
			continue
		}

		name, value, assigned := strings.Cut(arg, "=")
		if name == "-h" {
			name = "--help"
		}
		if seen[name] {
			return options{}, errors.New("option repeated")
		}
		seen[name] = true
		switch name {
		case "--json", "--help", "--all", "--fail-on-change":
			if assigned {
				return options{}, errors.New("switch does not take a value")
			}
		case "--manifest", "--env":
			if !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				value = args[i]
			}
			if value == "" {
				return options{}, errors.New("option requires a value")
			}
			if name == "--manifest" {
				opts.manifest = value
			} else {
				opts.env = value
			}
		default:
			return options{}, errors.New("unknown option")
		}
	}

	opts.help, opts.json = seen["--help"], seen["--json"]
	opts.all, opts.failOnChange = seen["--all"], seen["--fail-on-change"]
	if opts.all && opts.command != "verify" {
		return options{}, errors.New("--all requires verify")
	}
	if opts.failOnChange && opts.command != "diff" {
		return options{}, errors.New("--fail-on-change requires diff")
	}
	if opts.help {
		if len(opts.operands) != 0 || opts.child != nil || len(seen) != 1 {
			return options{}, errors.New("help accepts only an optional command")
		}
		return opts, nil
	}
	switch opts.command {
	case "explain":
		if len(opts.operands) != 1 || opts.env == "" {
			return options{}, errors.New("explain requires one pointer and --env NAME")
		}
	case "verify":
		if len(opts.operands) != 0 || opts.all == (opts.env != "") {
			return options{}, errors.New("verify requires exactly one of --env NAME or --all, with no operands")
		}
	case "diff":
		if len(opts.operands) != 2 || opts.env != "" {
			return options{}, errors.New("diff requires two environment names")
		}
	case "run":
		if opts.json {
			return options{}, errors.New("--json is unsupported for run")
		}
		if len(opts.operands) != 0 || opts.env == "" || len(opts.child) == 0 || opts.child[0] == "" {
			return options{}, errors.New("run requires --env NAME -- COMMAND [ARGS...]")
		}
	default:
		return options{}, errors.New("expected explain, diff, verify, or run")
	}
	return opts, nil
}
