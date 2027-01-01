package gate

import (
	"errors"
	"path/filepath"
)

// ConfinedRoots names the independently staged roles. Only the trusted
// launcher may select this mode and these paths; candidate data cannot.
type ConfinedRoots struct {
	Base      string `json:"base"`
	Candidate string `json:"candidate"`
	Trusted   string `json:"trusted"`
}

func (r ConfinedRoots) Valid() bool {
	for _, path := range []string{r.Base, r.Candidate, r.Trusted} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == string(filepath.Separator) {
			return false
		}
	}
	return true
}

// ErrConfined is a safe operational diagnostic, never a decision.
var ErrConfined = errors.New("confined input unavailable")
