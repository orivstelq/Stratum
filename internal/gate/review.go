package gate

import (
	"errors"
	"fmt"

	"github.com/orivstelq/stratum/internal/config"
)

type Input struct{ Manifest, Environment string }
type Side struct {
	Environment string `json:"environment"`
	Schema      string `json:"schema"`
}

type ReviewError struct {
	Base, Candidate             Side
	BaseReason, CandidateReason string
}

func (e *ReviewError) Error() string {
	return fmt.Sprintf("base: schema=%s %s; candidate: schema=%s %s", e.Base.Schema, e.BaseReason, e.Candidate.Schema, e.CandidateReason)
}

func resolve(input Input, host map[string]string) (config.Resolution, error) {
	m, err := config.LoadManifest(input.Manifest)
	if err != nil {
		return config.Resolution{}, err
	}
	return m.Resolve(input.Environment, host)
}

func verify(input Input, res config.Resolution, resolveErr error, required bool) (Side, string) {
	side := Side{Environment: input.Environment, Schema: "not_checked"}
	if resolveErr != nil {
		return side, "configuration_failed"
	}
	v, err := config.Verify(res)
	switch {
	case errors.Is(err, config.ErrVerificationIncomplete):
		side.Schema = "incomplete"
		return side, "schema_incomplete"
	case err != nil:
		side.Schema = "failed"
		return side, "schema_failed"
	default:
		side.Schema = v.Schema
	}
	if required && v.Schema == "not_configured" {
		return side, "schema_required"
	}
	return side, "ok"
}

func Review(p *Policy, base, candidate Input, host map[string]string) (Report, error) {
	old, oldErr := resolve(base, host)
	new, newErr := resolve(candidate, host)
	a, ar := verify(base, old, oldErr, p.RequireSchemas)
	b, br := verify(candidate, new, newErr, p.RequireSchemas)
	if ar != "ok" || br != "ok" {
		return Report{}, &ReviewError{a, b, ar, br}
	}
	decisions, err := Evaluate(p, old.Root, new.Root)
	if err != nil {
		return Report{}, err
	}
	return newReport(a, b, decisions), nil
}
