//go:build stratum_confined

package gate

import (
	"errors"

	"github.com/orivstelq/stratum/internal/config"
	"github.com/orivstelq/stratum/internal/reviewpath"
)

// ReviewConfined executes the same typed comparison using distinct origin
// capabilities throughout manifest, layers, schema, policy and host reads.
// The trusted launcher must first stage immutable data and independently
// enforce the host envelope; this application boundary is not a sandbox.
func ReviewConfined(roots ConfinedRoots, base, candidate Input, policy, hostFile string) (Report, error) {
	if !roots.Valid() || !reviewpath.Valid(base.Manifest) || !reviewpath.Valid(candidate.Manifest) || !reviewpath.Valid(policy) || (hostFile != "" && !reviewpath.Valid(hostFile)) {
		return Report{}, ErrConfined
	}
	origins, err := config.OpenOrigins(roots.Base, roots.Candidate, roots.Trusted)
	if err != nil {
		return Report{}, ErrConfined
	}
	defer origins.Close()
	data, err := origins.Trusted.Read(policy, MaxPolicyBytes)
	if err != nil {
		return Report{}, ErrConfined
	}
	if len(data) > MaxPolicyBytes {
		return Report{}, errors.New("policy: review resource limit exceeded")
	}
	p, err := ParsePolicy(data)
	if err != nil {
		return Report{}, errors.New("policy: " + err.Error())
	}
	var host map[string]string
	if hostFile != "" {
		data, err := origins.Trusted.Read(hostFile, MaxPolicyBytes)
		if err != nil {
			return Report{}, ErrConfined
		}
		if len(data) > MaxPolicyBytes {
			return Report{}, errors.New("host snapshot: review resource limit exceeded")
		}
		host, err = parseHostSnapshot(data)
		if err != nil {
			return Report{}, errors.New("host snapshot: " + err.Error())
		}
	}
	old, oldErr := config.ResolveConfined(origins.Base, base.Manifest, base.Environment, host)
	new, newErr := config.ResolveConfined(origins.Candidate, candidate.Manifest, candidate.Environment, host)
	a, ar := verifySide(base, oldErr, p.RequireSchemas, old.Verify)
	b, br := verifySide(candidate, newErr, p.RequireSchemas, new.Verify)
	return finishReview(p, old.Root, new.Root, a, b, ar, br)
}
