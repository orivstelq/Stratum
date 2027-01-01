//go:build !stratum_confined

package gate

// A legacy source build may only evaluate trusted-local fixtures. A request
// explicitly selecting confinement fails closed instead of falling back.
func ReviewConfined(roots ConfinedRoots, base, candidate Input, policy, hostFile string) (Report, error) {
	return Report{}, ErrConfined
}
