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

func verifySide(input Input, resolveErr error, required bool, verify func() (config.Verification, error)) (Side, string) {
	side := Side{Environment: input.Environment, Schema: "not_checked"}
	if resolveErr != nil {
		return side, "configuration_failed"
	}
	v, err := verify()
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
	a, ar := verifySide(base, oldErr, p.RequireSchemas, func() (config.Verification, error) { return config.Verify(old) })
	b, br := verifySide(candidate, newErr, p.RequireSchemas, func() (config.Verification, error) { return config.Verify(new) })
	return finishReview(p, old.Root, new.Root, a, b, ar, br)
}

func finishReview(p *Policy, old, new config.Value, a, b Side, ar, br string) (Report, error) {
	if ar != "ok" || br != "ok" {
		return Report{}, &ReviewError{a, b, ar, br}
	}
	decisions, err := Evaluate(p, old, new)
	if err != nil {
		return Report{}, err
	}
	return newReport(a, b, decisions), nil
}
