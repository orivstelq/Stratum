// Package gate evaluates trusted, typed configuration review policies.
package gate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"syscall"

	"github.com/orivstelq/stratum/internal/config"
)

const (
	Version         = 1
	MaxPolicyBytes  = 256 << 10
	MaxRules        = 256
	MaxPointerBytes = 4096
	MaxDecisions    = 4096
	MaxReportBytes  = 4 << 20
)

var (
	identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	hostName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	errPolicy  = errors.New("invalid policy")
	ErrLimit   = errors.New("review resource limit exceeded")
)

type grant struct {
	id, path, kind, fromKind string
	changes                  []string
	structural               bool
	min, max                 *int64
}

type deny struct{ id, path, scope string }

type ruleNode struct {
	children       map[string]*ruleNode
	grant          *grant
	exact, subtree string
}

type Policy struct {
	RequireSchemas bool
	root           ruleNode
	grants         []grant
	denies         []deny
}

func readBounded(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errors.New("cannot open input")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular input file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxPolicyBytes+1))
	if err != nil {
		return nil, errors.New("cannot read input")
	}
	if len(data) > MaxPolicyBytes {
		return nil, ErrLimit
	}
	return data, nil
}

func LoadPolicy(path string) (*Policy, error) {
	data, err := readBounded(path)
	if err != nil {
		return nil, err
	}
	return ParsePolicy(data)
}

// LoadHostSnapshot accepts only explicitly provided ordinary string mappings.
// No environment lookup or reference resolution is performed.
func LoadHostSnapshot(path string) (map[string]string, error) {
	data, err := readBounded(path)
	if err != nil {
		return nil, err
	}
	return parseHostSnapshot(data)
}

func parseHostSnapshot(data []byte) (map[string]string, error) {
	root, err := config.Parse("host.toml", data)
	if err != nil {
		return nil, errors.New("invalid host snapshot")
	}
	host := make(map[string]string, len(root.Map))
	for name, v := range root.Map {
		if !hostName.MatchString(name) || v.Kind != config.String {
			return nil, errors.New("invalid host snapshot mapping")
		}
		host[name] = v.String
	}
	return host, nil
}

func knownFields(v config.Value, names ...string) bool {
	if v.Kind != config.Map {
		return false
	}
	for name := range v.Map {
		if !slices.Contains(names, name) {
			return false
		}
	}
	return true
}

func stringField(fields map[string]config.Value, name string) (string, bool) {
	v, ok := fields[name]
	return v.String, ok && v.Kind == config.String
}

func parsePointer(path string) ([]string, error) {
	if len(path) > MaxPointerBytes {
		return nil, ErrLimit
	}
	segments, err := config.DecodePointer(path)
	if err != nil || len(segments) >= config.MaxDepth {
		return nil, errPolicy
	}
	return segments, nil
}

func validKind(kind string) bool {
	return slices.Contains([]string{"null", "map", "array", "string", "bool", "int", "float"}, kind)
}

func parseGrant(v config.Value) (grant, error) {
	var g grant
	if !knownFields(v, "id", "path", "kind", "changes", "from_kind", "structural", "min", "max") {
		return g, errPolicy
	}
	m := v.Map
	var ok bool
	if g.id, ok = stringField(m, "id"); !ok || !identifier.MatchString(g.id) {
		return g, errPolicy
	}
	if g.path, ok = stringField(m, "path"); !ok || g.path == "" {
		return g, errPolicy
	}
	if _, err := parsePointer(g.path); err != nil {
		return g, err
	}
	if g.kind, ok = stringField(m, "kind"); !ok || !validKind(g.kind) {
		return g, errPolicy
	}
	changes := m["changes"]
	if changes.Kind != config.Array || len(changes.Array) == 0 || len(changes.Array) > 3 {
		return g, errPolicy
	}
	for _, c := range changes.Array {
		if c.Kind != config.String || !slices.Contains([]string{"added", "removed", "changed"}, c.String) || slices.Contains(g.changes, c.String) {
			return g, errPolicy
		}
		g.changes = append(g.changes, c.String)
	}
	if x, exists := m["from_kind"]; exists {
		if x.Kind != config.String || !validKind(x.String) || x.String == g.kind || !slices.Equal(g.changes, []string{"changed"}) {
			return g, errPolicy
		}
		g.fromKind = x.String
	}
	if x, exists := m["structural"]; exists {
		if x.Kind != config.Bool || slices.Contains(g.changes, "changed") {
			return g, errPolicy
		}
		g.structural = x.Bool
	}
	for _, name := range []string{"min", "max"} {
		if x, exists := m[name]; exists {
			if x.Kind != config.Int || g.kind != "int" || slices.Contains(g.changes, "removed") {
				return g, errPolicy
			}
			bound := x.Int
			if name == "min" {
				g.min = &bound
			} else {
				g.max = &bound
			}
		}
	}
	if g.min != nil && g.max != nil && *g.min > *g.max {
		return g, errPolicy
	}
	return g, nil
}

func parseDeny(v config.Value) (deny, error) {
	var d deny
	if !knownFields(v, "id", "path", "scope") {
		return d, errPolicy
	}
	var ok bool
	if d.id, ok = stringField(v.Map, "id"); !ok || !identifier.MatchString(d.id) {
		return d, errPolicy
	}
	if d.path, ok = stringField(v.Map, "path"); !ok {
		return d, errPolicy
	}
	if _, err := parsePointer(d.path); err != nil {
		return d, err
	}
	if d.scope, ok = stringField(v.Map, "scope"); !ok || (d.scope != "exact" && d.scope != "subtree") {
		return d, errPolicy
	}
	return d, nil
}

func (n *ruleNode) insert(path string) *ruleNode {
	segments, _ := parsePointer(path) // Already validated.
	for _, s := range segments {
		if n.children == nil {
			n.children = make(map[string]*ruleNode)
		}
		if n.children[s] == nil {
			n.children[s] = &ruleNode{}
		}
		n = n.children[s]
	}
	return n
}

func ParsePolicy(data []byte) (*Policy, error) {
	if len(data) > MaxPolicyBytes {
		return nil, ErrLimit
	}
	root, err := config.Parse("policy.toml", data)
	if err != nil || !knownFields(root, "version", "require_schemas", "grant", "deny") {
		return nil, errPolicy
	}
	if v := root.Map["version"]; v.Kind != config.Int || v.Int != Version {
		return nil, errPolicy
	}
	p := &Policy{RequireSchemas: true}
	if v, ok := root.Map["require_schemas"]; ok {
		if v.Kind != config.Bool {
			return nil, errPolicy
		}
		p.RequireSchemas = v.Bool
	}
	ids := map[string]bool{}
	for _, name := range []string{"grant", "deny"} {
		list, exists := root.Map[name]
		if !exists {
			continue
		}
		if list.Kind != config.Array {
			return nil, errPolicy
		}
		if len(list.Array) > MaxRules-len(ids) {
			return nil, ErrLimit
		}
		for i, v := range list.Array {
			var id string
			if name == "grant" {
				g, err := parseGrant(v)
				if err != nil {
					return nil, fmt.Errorf("grant %d: %w", i+1, err)
				}
				n := p.root.insert(g.path)
				if n.grant != nil {
					return nil, errors.New("duplicate grant path")
				}
				n.grant = &g
				p.grants = append(p.grants, g)
				id = g.id
			} else {
				d, err := parseDeny(v)
				if err != nil {
					return nil, fmt.Errorf("deny %d: %w", i+1, err)
				}
				n := p.root.insert(d.path)
				slot := &n.exact
				if d.scope == "subtree" {
					slot = &n.subtree
				}
				if *slot != "" {
					return nil, errors.New("duplicate deny path and scope")
				}
				*slot = d.id
				p.denies = append(p.denies, d)
				id = d.id
			}
			if ids[id] {
				return nil, errors.New("duplicate rule ID")
			}
			ids[id] = true
		}
	}
	return p, nil
}

func (p *Policy) match(segments []string) (*grant, []string, bool) {
	ids := []string{}
	n := &p.root
	for _, s := range segments {
		if n.subtree != "" {
			ids = append(ids, n.subtree)
		}
		n = n.children[s]
		if n == nil {
			slices.Sort(ids)
			return nil, ids, len(ids) > 0
		}
	}
	if n.subtree != "" {
		ids = append(ids, n.subtree)
	}
	if n.exact != "" {
		ids = append(ids, n.exact)
	}
	denied := len(ids) > 0
	if n.grant != nil {
		ids = append(ids, n.grant.id)
	}
	slices.Sort(ids)
	return n.grant, ids, denied
}
