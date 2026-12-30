package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/orivstelq/stratum/internal/config"
)

// Each check has the normal resolution budget. Keep only the summaries so
// completed trees and compiled schemas can be collected between environments.
const maxVerifyEnvironments = 32

type environmentReport struct {
	Environment string `json:"environment"`
	config.Verification
}

type verificationReport struct {
	Status       string              `json:"status"`
	Environments []environmentReport `json:"environments"`
}

func checkEnvironment(m *config.Manifest, name string, host map[string]string) (config.Verification, error) {
	resolved, err := m.Resolve(name, host)
	if err != nil {
		return config.Verification{Status: "failed", Schema: "not_checked"}, err
	}
	result, err := config.Verify(resolved)
	if err != nil && !errors.Is(err, config.ErrVerificationIncomplete) {
		return config.Verification{Status: "failed", Schema: "failed"}, err
	}
	return result, err
}

func verifyAll(m *config.Manifest, host map[string]string, machine bool, stdout, stderr io.Writer) int {
	names := m.EnvironmentNames()
	if len(names) > maxVerifyEnvironments {
		return configError(stderr, fmt.Errorf("verify --all supports at most %d environments (use --env NAME)", maxVerifyEnvironments))
	}
	report := verificationReport{Status: "ok", Environments: make([]environmentReport, 0, len(names))}
	for _, name := range names {
		result, err := checkEnvironment(m, name, host)
		if err != nil {
			fmt.Fprintf(stderr, "stratum: environment %q: %v\n", name, err)
			if report.Status != "failed" {
				report.Status = result.Status
			}
		}
		report.Environments = append(report.Environments, environmentReport{name, result})
	}
	if machine {
		if err := json.NewEncoder(stdout).Encode(report); err != nil {
			return outputError(stderr)
		}
	} else {
		for _, r := range report.Environments {
			if _, err := fmt.Fprintf(stdout, "%s %s (schema %s)\n", r.Environment, r.Status, r.Schema); err != nil {
				return outputError(stderr)
			}
		}
		if _, err := fmt.Fprintf(stdout, "overall %s\n", report.Status); err != nil {
			return outputError(stderr)
		}
	}
	if report.Status != "ok" {
		return 2
	}
	return 0
}
