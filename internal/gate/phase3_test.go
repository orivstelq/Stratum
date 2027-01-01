package gate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

// This oracle uses independent JSON decoding, independent pointer escaping,
// a flat terminal map and a linear rule scan. It never uses production
// traversal, pointer parsing, matching or decision construction.
type oracleTerminal struct {
	kind  string
	value any
}
type oracleRule struct {
	id, path, change, kind, from string
	deny, subtree, structural    bool
	max                          *int64
}

func oracleNormalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		if strings.ContainsAny(string(x), ".eE") {
			n, _ := strconv.ParseFloat(string(x), 64)
			return n
		}
		n, _ := x.Int64()
		return n
	case []any:
		for i, e := range x {
			x[i] = oracleNormalize(e)
		}
	case map[string]any:
		for k, e := range x {
			x[k] = oracleNormalize(e)
		}
	}
	return v
}
func oracleFlatten(t *testing.T, raw string) map[string]oracleTerminal {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		t.Fatal(err)
	}
	out := map[string]oracleTerminal{}
	var visit func(string, any)
	visit = func(path string, v any) {
		kind := "null"
		switch x := v.(type) {
		case map[string]any:
			if len(x) > 0 {
				for k, e := range x {
					segment := strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
					visit(path+"/"+segment, e)
				}
				return
			}
			kind = "map"
		case []any:
			kind = "array"
		case string:
			kind = "string"
		case bool:
			kind = "bool"
		case int64:
			kind = "int"
		case float64:
			kind = "float"
		}
		out[path] = oracleTerminal{kind, v}
	}
	visit("", oracleNormalize(value))
	return out
}
func oracleEvaluate(t *testing.T, before, after string, rules []oracleRule) []Decision {
	a, b := oracleFlatten(t, before), oracleFlatten(t, after)
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	ordered := []string{}
	for k := range keys {
		ordered = append(ordered, k)
	}
	slices.Sort(ordered)
	out := []Decision{}
	structural := func(other map[string]oracleTerminal, path string) bool {
		for k := range other {
			if strings.HasPrefix(k, path+"/") || strings.HasPrefix(path, k+"/") {
				return true
			}
		}
		return false
	}
	for _, path := range ordered {
		old, hasOld := a[path]
		new, hasNew := b[path]
		if hasOld && hasNew && reflect.DeepEqual(old, new) {
			continue
		}
		d := Decision{Path: path, Change: "changed", RuleIDs: []string{}}
		if hasOld {
			kind := old.kind
			d.OldKind = &kind
		}
		if hasNew {
			kind := new.kind
			d.NewKind = &kind
		}
		if !hasOld {
			d.Change = "added"
			d.Structural = structural(a, path)
		}
		if !hasNew {
			d.Change = "removed"
			d.Structural = structural(b, path)
		}
		var g *oracleRule
		denied := false
		for i := range rules {
			r := &rules[i]
			if path == r.path || r.deny && r.subtree && strings.HasPrefix(path, r.path+"/") {
				d.RuleIDs = append(d.RuleIDs, r.id)
				if r.deny {
					denied = true
				} else {
					g = r
				}
			}
		}
		slices.Sort(d.RuleIDs)
		kind := new.kind
		if !hasNew {
			kind = old.kind
		}
		switch {
		case denied:
			d.Reason = "explicit_deny"
		case path == "":
			d.Reason = "root_change"
		case g == nil:
			d.Reason = "unmatched_change"
		case g.change != d.Change:
			d.Reason = "change_not_granted"
		case kind != g.kind:
			d.Reason = "kind_mismatch"
		case hasOld && hasNew && old.kind != new.kind && old.kind != g.from || g.from != "" && g.from != old.kind:
			d.Reason = "type_flip"
		case d.Structural && !g.structural:
			d.Reason = "structural_change"
		case g.max != nil && new.value.(int64) > *g.max:
			d.Reason = "integer_out_of_bounds"
		default:
			d.Reason = "granted"
			d.Allowed = true
		}
		out = append(out, d)
	}
	return out
}
func TestIndependentMixedOracle(t *testing.T) {
	before := `{"db":{"port":1},"db2":{"port":1},"a/b":{"~1":{"":1}},"n":null,"arr":[1],"old":1,"map":{},"flip":1,"i":9007199254740992,"anchor":true,"":1,"雪":1}`
	after := `{"雪":2,"":2,"anchor":true,"i":9007199254740993,"flip":1.0,"map":{"nested":2},"renamed":1,"arr":[1.0],"newnull":null,"a/b":{"~1":{"":2}},"db2":{"port":2},"db":{"port":2}}`
	cap := int64(9007199254740992)
	rules := []oracleRule{{id: "db-grant", path: "/db/port", change: "changed", kind: "int"}, {id: "db-deny", path: "/db", deny: true, subtree: true}, {id: "db2", path: "/db2/port", change: "changed", kind: "int"}, {id: "escaped", path: "/a~1b/~01/", change: "changed", kind: "int"}, {id: "null-remove", path: "/n", change: "removed", kind: "null"}, {id: "null-add", path: "/newnull", change: "added", kind: "null"}, {id: "arr", path: "/arr", change: "changed", kind: "array"}, {id: "map-remove", path: "/map", change: "removed", kind: "map", structural: true}, {id: "map-add", path: "/map/nested", change: "added", kind: "int", structural: true}, {id: "flip", path: "/flip", change: "changed", kind: "float", from: "int"}, {id: "cap", path: "/i", change: "changed", kind: "int", max: &cap}, {id: "empty", path: "/", change: "changed", kind: "int"}, {id: "unicode", path: "/雪", change: "changed", kind: "int"}}
	want := oracleEvaluate(t, before, after, rules)
	for _, reverse := range []bool{false, true} {
		list := slices.Clone(rules)
		if reverse {
			slices.Reverse(list)
		}
		var p strings.Builder
		p.WriteString("version=1\n")
		for _, r := range list {
			if r.deny {
				fmt.Fprintf(&p, "[[deny]]\nid=%q\npath=%q\nscope='subtree'\n", r.id, r.path)
				continue
			}
			fmt.Fprintf(&p, "[[grant]]\nid=%q\npath=%q\nkind=%q\nchanges=[%q]\n", r.id, r.path, r.kind, r.change)
			if r.from != "" {
				fmt.Fprintf(&p, "from_kind=%q\n", r.from)
			}
			if r.structural {
				p.WriteString("structural=true\n")
			}
			if r.max != nil {
				fmt.Fprintf(&p, "max=%d\n", *r.max)
			}
		}
		parsed, err := ParsePolicy([]byte(p.String()))
		if err != nil {
			t.Fatal(err)
		}
		a, err := config.Parse("base.json", []byte(before))
		if err != nil {
			t.Fatal(err)
		}
		b, err := config.Parse("candidate.json", []byte(after))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Evaluate(parsed, a, b)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("independent comparison mismatch: %v\ngot %+v\nwant %+v", err, got, want)
		}
	}
}

func TestReviewIndependentRoots(t *testing.T) {
	policy, err := ParsePolicy([]byte("version=1\n[[grant]]\nid='cap'\npath='/workers'\nkind='int'\nchanges=['changed']\nmin=1\nmax=8\n"))
	if err != nil {
		t.Fatal(err)
	}
	makeRoot := func(workers int, broken bool) Input {
		dir := t.TempDir()
		write := func(name, data string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0400); err != nil {
				t.Fatal(err)
			}
		}
		write("seed.json", `{"workers":2,"region":"seed","token":"secret://env/PHASE3_REF_CANARY"}`)
		write("final.json", fmt.Sprintf(`{"workers":%d,"token":"PHASE3_LITERAL_CANARY"}`, workers))
		schema := `{"type":"object","properties":{"workers":{"type":"integer","minimum":1},"region":{"type":"string"}}}`
		if broken {
			schema = `{"type":"object","properties":{"workers":{"maximum":0}}}`
		}
		write("schema.json", schema)
		write("stratum.toml", `version=1
[environments.seed]
layers=['seed.json']
[environments.production]
imports=['seed','seed']
layers=['final.json']
schema='schema.json'
[environments.production.host]
'/region'='PHASE3_HOST'
[environments.cycle]
imports=['cycle']
`)
		return Input{Manifest: filepath.Join(dir, "stratum.toml"), Environment: "production"}
	}
	base, candidate := makeRoot(2, false), makeRoot(4, false)
	host := map[string]string{"PHASE3_HOST": "PHASE3_HOST_CANARY", "PHASE3_REF_CANARY": "PHASE3_SECRET_CANARY"}
	once, err := Review(policy, base, candidate, host)
	if err != nil || once.Status != "allowed" || len(once.Decisions) != 1 || once.Decisions[0].Path != "/workers" {
		t.Fatal(once, err)
	}
	for _, machine := range []bool{false, true} {
		out, err := Render(once, machine)
		if err != nil || bytes.Contains(out, []byte("PHASE3_")) {
			t.Fatal("canary appeared or rendering failed")
		}
	}
	// Independent absolute locations have no influence on report bytes.
	twice, err := Review(policy, makeRoot(2, false), makeRoot(4, false), host)
	if err != nil || !reflect.DeepEqual(once, twice) {
		t.Fatal("path-dependent decision", err)
	}
	for _, inputs := range [][2]Input{{makeRoot(2, true), candidate}, {base, makeRoot(2, true)}, {Input{base.Manifest, "cycle"}, candidate}, {base, Input{filepath.Join(t.TempDir(), "absent.toml"), "production"}}} {
		report, err := Review(policy, inputs[0], inputs[1], host)
		if err == nil || report.Status != "" {
			t.Fatal("failed prerequisite completed", report, err)
		}
	}
	if _, err := Review(policy, base, candidate, nil); err == nil {
		t.Fatal("missing explicit host approved")
	}
}

func TestExactLimitsAndMalformedReports(t *testing.T) {
	p, err := ParsePolicy([]byte("version=1\n#" + strings.Repeat("x", MaxPolicyBytes-len("version=1\n#"))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePolicy([]byte("version=1\n#" + strings.Repeat("x", MaxPolicyBytes-len("version=1\n#")+1))); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	for _, count := range []int{MaxDecisions, MaxDecisions + 1} {
		old, new := map[string]int{"anchor": 1}, map[string]int{"anchor": 1}
		for i := 0; i < count; i++ {
			key := fmt.Sprintf("k%04d", i)
			old[key] = 0
			new[key] = 1
		}
		a, _ := json.Marshal(old)
		b, _ := json.Marshal(new)
		base, _ := config.Parse("base.json", a)
		candidate, _ := config.Parse("candidate.json", b)
		decisions, err := Evaluate(p, base, candidate)
		if count == MaxDecisions {
			if err != nil || len(decisions) != count {
				t.Fatal(len(decisions), err)
			}
			report := newReport(Side{"base", "validated"}, Side{"candidate", "validated"}, decisions)
			data, err := Render(report, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeReport(data); err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, ErrLimit) {
			t.Fatal(err)
		}
	}
	kind := "int"
	d := Decision{Path: "/x", Change: "changed", OldKind: &kind, NewKind: &kind, RuleIDs: []string{"g"}, Allowed: true, Reason: "granted"}
	base, candidate := Side{"base", "validated"}, Side{"candidate", "validated"}
	for _, mutate := range []func(*Decision){func(d *Decision) { d.RuleIDs = []string{"g", "h"} }, func(d *Decision) { d.Reason = "root_change"; d.Allowed = false }, func(d *Decision) { d.Reason = "unmatched_change"; d.Allowed = false }, func(d *Decision) { d.Reason = "structural_change"; d.Allowed = false }, func(d *Decision) { d.Reason = "explicit_deny"; d.Allowed = false; d.RuleIDs = []string{} }, func(d *Decision) { d.Path = "/~2" }} {
		changed := d
		mutate(&changed)
		r := newReport(base, candidate, []Decision{changed})
		data, _ := Render(r, true)
		if _, err := DecodeReport(data); err == nil {
			t.Fatal("accepted inconsistent report")
		}
	}
	r := newReport(base, candidate, []Decision{d})
	good, _ := Render(r, true)
	for _, data := range [][]byte{append(bytes.Clone(good), '\n'), bytes.Replace(good, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1), bytes.Replace(good, []byte(`"version":1`), []byte(`"version":2`), 1), []byte(`{"version":1,"decisions":[` + strings.Repeat(`{},`, MaxDecisions) + `{}]}`), []byte(`{"version":1,"decisions":[{"rule_ids":[` + strings.Repeat(`"",`, maxDecisionBytes) + `""]}]}`)} {
		if _, err := DecodeReport(data); err == nil {
			t.Fatal("accepted malformed/oversized report")
		}
	}
}

func TestReportDecisionInvariants(t *testing.T) {
	integer, str := "int", "string"
	baseline := Decision{Path: "/x", Change: "changed", OldKind: &integer, NewKind: &integer, RuleIDs: []string{"g"}, Allowed: true, Reason: "granted"}
	for _, mutate := range []func(*Decision){
		func(d *Decision) { d.RuleIDs = nil }, func(d *Decision) { d.RuleIDs = []string{"z", "a"} }, func(d *Decision) { d.RuleIDs = []string{"bad id"} },
		func(d *Decision) { bad := "number"; d.NewKind = &bad }, func(d *Decision) { d.Change = "added" }, func(d *Decision) { d.Change = "removed" }, func(d *Decision) { d.NewKind = nil },
		func(d *Decision) { d.Structural = true }, func(d *Decision) { d.Change = "sensitivity_changed" }, func(d *Decision) { d.Allowed = false }, func(d *Decision) { d.Path = "" },
		func(d *Decision) { d.Reason = "type_flip"; d.Change = "added"; d.OldKind = nil; d.Allowed = false },
		func(d *Decision) { d.Reason = "integer_out_of_bounds"; d.NewKind = &str; d.Allowed = false }, func(d *Decision) { d.Reason = "unknown"; d.Allowed = false },
	} {
		d := baseline
		mutate(&d)
		if err := validateDecision(d); err == nil {
			t.Fatal("accepted invalid decision", d)
		}
	}
}
