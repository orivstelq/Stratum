package gate

import (
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"strings"

	"github.com/orivstelq/stratum/internal/config"
	"github.com/orivstelq/stratum/internal/inspect"
)

type Decision struct {
	Path       string   `json:"path"`
	Change     string   `json:"change"`
	OldKind    *string  `json:"old_kind"`
	NewKind    *string  `json:"new_kind"`
	Structural bool     `json:"structural"`
	RuleIDs    []string `json:"rule_ids"`
	Allowed    bool     `json:"allowed"`
	Reason     string   `json:"reason"`
}

var kinds = [...]string{"null", "map", "array", "string", "bool", "int", "float"}

type metadata struct {
	path      string
	kind      string
	sensitive bool
}

func terminals(root config.Value) iter.Seq[metadata] {
	return func(yield func(metadata) bool) {
		root.WalkTerminalsUntil(func(v config.Value) bool { return yield(metadata{v.Source.Pointer(), kinds[v.Kind], v.Sensitive}) })
	}
}

// Ordinary Diff compares values and reference identity, but ignores sticky
// sensitivity when effective literals compare equal. Merge metadata separately.
func sensitivityChanges(old, new config.Value) iter.Seq[inspect.Change] {
	return func(yield func(inspect.Change) bool) {
		nextA, stopA := iter.Pull(terminals(old))
		defer stopA()
		nextB, stopB := iter.Pull(terminals(new))
		defer stopB()
		a, hasA := nextA()
		b, hasB := nextB()
		for hasA && hasB {
			switch {
			case a.path < b.path:
				a, hasA = nextA()
			case b.path < a.path:
				b, hasB = nextB()
			default:
				if a.sensitive != b.sensitive {
					change := inspect.Change{Path: a.path, Change: "sensitivity_changed", Old: &inspect.TypedValue{Kind: a.kind, Sensitive: a.sensitive}, New: &inspect.TypedValue{Kind: b.kind, Sensitive: b.sensitive}}
					if !yield(change) {
						return
					}
				}
				a, hasA = nextA()
				b, hasB = nextB()
			}
		}
	}
}

func changes(old, new config.Value) iter.Seq[inspect.Change] {
	return func(yield func(inspect.Change) bool) {
		nextA, stopA := iter.Pull(inspect.Diff(old, new))
		defer stopA()
		nextB, stopB := iter.Pull(sensitivityChanges(old, new))
		defer stopB()
		a, hasA := nextA()
		b, hasB := nextB()
		for hasA || hasB {
			if !hasB || hasA && a.Path <= b.Path {
				if !yield(a) {
					return
				}
				if hasB && a.Path == b.Path {
					b, hasB = nextB()
				}
				a, hasA = nextA()
			} else {
				if !yield(b) {
					return
				}
				b, hasB = nextB()
			}
		}
	}
}

type location uint8

const (
	absent location = iota
	terminal
	branch
	belowTerminal
	belowEmptyMap
	belowArray
)

// Locate only map keys. Arrays remain atomic even when a segment looks like
// an index. An absent descendant of an empty map is a structural transition.
func locate(root config.Value, segments []string) location {
	for _, key := range segments {
		switch {
		case root.Kind == config.Array:
			return belowArray
		case root.Kind != config.Map:
			return belowTerminal
		case len(root.Map) == 0:
			return belowEmptyMap
		}
		v, ok := root.Map[key]
		if !ok {
			return absent
		}
		root = v
	}
	if root.Kind == config.Map && len(root.Map) > 0 {
		return branch
	}
	return terminal
}

func (p *Policy) validatePaths(old, new config.Value) error {
	for _, g := range p.grants {
		segments, _ := parsePointer(g.path)
		a, b := locate(old, segments), locate(new, segments)
		if a != terminal && b != terminal && (a == branch || b == branch || a == belowArray || b == belowArray || a == belowTerminal || b == belowTerminal) {
			return errors.New("grant path does not address a terminal")
		}
	}
	for _, d := range p.denies {
		segments, _ := parsePointer(d.path)
		a, b := locate(old, segments), locate(new, segments)
		if (a == belowArray || b == belowArray) && a != terminal && b != terminal && a != branch && b != branch {
			return errors.New("deny path traverses an array")
		}
	}
	return nil
}

// Check encoded lengths without materializing shared path prefixes. This also
// bounds unchanged paths before either ordered walker allocates them.
func pathsWithinLimit(root config.Value, prefix int) bool {
	if root.Kind != config.Map {
		return true
	}
	for key, value := range root.Map {
		length := prefix + 1 + len(key) + strings.Count(key, "~") + strings.Count(key, "/")
		if length > MaxPointerBytes || !pathsWithinLimit(value, length) {
			return false
		}
	}
	return true
}

func Evaluate(p *Policy, old, new config.Value) ([]Decision, error) {
	if !pathsWithinLimit(old, 0) || !pathsWithinLimit(new, 0) {
		return nil, ErrLimit
	}
	if err := p.validatePaths(old, new); err != nil {
		return nil, err
	}
	decisions := []Decision{}
	// Bound the retained decision payload before rendering the complete report.
	remaining := MaxReportBytes - 1024
	for change := range changes(old, new) {
		if len(decisions) == MaxDecisions {
			return nil, ErrLimit
		}
		segments, err := parsePointer(change.Path)
		if err != nil {
			return nil, err
		}
		d := p.decide(change, segments, old, new)
		data, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		remaining -= len(data) + 1
		if remaining < 0 {
			return nil, ErrLimit
		}
		decisions = append(decisions, d)
	}
	return decisions, nil
}

func (p *Policy) decide(c inspect.Change, segments []string, old, new config.Value) Decision {
	g, ids, denied := p.match(segments)
	d := Decision{Path: c.Path, Change: c.Change, RuleIDs: ids}
	if c.Old != nil {
		kind := c.Old.Kind
		d.OldKind = &kind
	}
	if c.New != nil {
		kind := c.New.Kind
		d.NewKind = &kind
	}
	if c.Old == nil {
		d.Structural = locate(old, segments) != absent
	}
	if c.New == nil {
		d.Structural = locate(new, segments) != absent
	}
	sensitive := c.Old != nil && c.Old.Sensitive || c.New != nil && c.New.Sensitive
	kind := d.NewKind
	if kind == nil {
		kind = d.OldKind
	}
	switch {
	case sensitive:
		d.Reason = "sensitive_change"
	case denied:
		d.Reason = "explicit_deny"
	case c.Path == "":
		d.Reason = "root_change"
	case g == nil:
		d.Reason = "unmatched_change"
	case !slices.Contains(g.changes, c.Change):
		d.Reason = "change_not_granted"
	case *kind != g.kind:
		d.Reason = "kind_mismatch"
	case c.Old != nil && c.New != nil && c.Old.Kind != c.New.Kind && g.fromKind != c.Old.Kind:
		d.Reason = "type_flip"
	case g.fromKind != "" && (c.Old == nil || c.Old.Kind != g.fromKind):
		d.Reason = "type_flip"
	case d.Structural && !g.structural:
		d.Reason = "structural_change"
	default:
		if g.min != nil || g.max != nil {
			n, ok := c.New.Value.(int64)
			if !ok || g.min != nil && n < *g.min || g.max != nil && n > *g.max {
				d.Reason = "integer_out_of_bounds"
				return d
			}
		}
		d.Allowed = true
		d.Reason = "granted"
	}
	return d
}
