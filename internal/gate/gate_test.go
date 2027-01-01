package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/orivstelq/stratum/internal/config"
)

func policy(t testing.TB, body string) *Policy {
	t.Helper()
	p, err := ParsePolicy([]byte("version=1\n" + body))
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func tree(t testing.TB, raw string) config.Value {
	t.Helper()
	v, err := config.Parse("fixture.json", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func grantRule(id, path, kind, change, extra string) string {
	return fmt.Sprintf("[[grant]]\nid=%q\npath=%q\nkind=%q\nchanges=[%q]\n%s\n", id, path, kind, change, extra)
}
func denyRule(id, path, scope string) string {
	return fmt.Sprintf("[[deny]]\nid=%q\npath=%q\nscope=%q\n", id, path, scope)
}

func TestPolicyRejects(t *testing.T) {
	g := grantRule("good", "/x", "int", "changed", "")
	for _, raw := range []string{"", "version=2", "version=1.0", "version=1\nunknown=true", "version=1\nrequire_schemas=1", "version=1\ngrant=true", "version=1\n[[grant]]\nid='x'", "version=1\n[[deny]]\nid='x'\npath='/x'", "version=1\nversion=1", "version=1\n" + g + g, "version=1\n" + g + grantRule("other", "/x", "int", "changed", ""), "version=1\n" + g + denyRule("good", "/x", "exact"), "version=1\n" + denyRule("a", "/x", "subtree") + denyRule("b", "/x", "subtree"), "version=1\n" + denyRule("a", "/x", "wildcard"), "version=1\n" + grantRule("bad id", "/x", "int", "changed", ""), "version=1\n" + grantRule("a", "", "int", "changed", ""), "version=1\n" + grantRule("a", "/~2", "int", "changed", ""), "version=1\n" + grantRule("a", "/x", "integer", "changed", ""), "version=1\n" + grantRule("a", "/x", "int", "move", ""), "version=1\n" + g + "min=2\nmax=1", "version=1\n" + g + "min=1.0", "version=1\n" + g + "max=9223372036854775808", "version=1\n" + g + "structural=true", "version=1\n" + g + "from_kind='int'", "version=1\n" + grantRule("a", "/x", "string", "changed", "min=1"), "version=1\n" + grantRule("a", "/x", "int", "removed", "min=1"), "version=1\n" + g + "unknown='CANARY'", "version=1\n" + strings.Replace(g, "[\"changed\"]", "[\"changed\",\"changed\"]", 1)} {
		if _, err := ParsePolicy([]byte(raw)); err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("unexpected result for %q: %v", raw, err)
		}
	}
	if _, err := ParsePolicy(make([]byte, MaxPolicyBytes+1)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	var rules strings.Builder
	rules.WriteString("version=1\n")
	for i := 0; i <= MaxRules; i++ {
		rules.WriteString(denyRule(fmt.Sprintf("d%d", i), fmt.Sprintf("/p%d", i), "exact"))
	}
	if _, err := ParsePolicy([]byte(rules.String())); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, old, new, body, reason string
		allowed                      bool
	}{
		{"unchanged", `{"x":1}`, `{"x":1}`, "", "", true},
		{"unchanged empty", `{}`, `{}`, grantRule("a", "/x", "int", "added", ""), "", true},
		{"unmatched", `{"x":1}`, `{"x":2}`, "", "unmatched_change", false},
		{"grant", `{"x":1}`, `{"x":2}`, grantRule("a", "/x", "int", "changed", "min=2\nmax=2"), "granted", true},
		{"above", `{"x":1}`, `{"x":9007199254740993}`, grantRule("a", "/x", "int", "changed", "max=9007199254740992"), "integer_out_of_bounds", false},
		{"minint", `{"x":0}`, fmt.Sprintf(`{"x":%d}`, int64(math.MinInt64)), grantRule("a", "/x", "int", "changed", fmt.Sprintf("min=%d", int64(math.MinInt64))), "granted", true},
		{"maxint", `{"x":0}`, fmt.Sprintf(`{"x":%d}`, int64(math.MaxInt64)), grantRule("a", "/x", "int", "changed", fmt.Sprintf("max=%d", int64(math.MaxInt64))), "granted", true},
		{"wrong kind", `{"x":1}`, `{"x":2}`, grantRule("a", "/x", "float", "changed", ""), "kind_mismatch", false},
		{"wrong change", `{"x":1}`, `{"x":2}`, grantRule("a", "/x", "int", "added", ""), "change_not_granted", false},
		{"type flip", `{"x":1}`, `{"x":1.0}`, grantRule("a", "/x", "float", "changed", ""), "type_flip", false},
		{"explicit flip", `{"x":null}`, `{"x":1}`, grantRule("a", "/x", "int", "changed", "from_kind='null'"), "granted", true},
		{"wrong prior", `{"x":true}`, `{"x":1}`, grantRule("a", "/x", "int", "changed", "from_kind='null'"), "type_flip", false},
		{"null added", `{"anchor":1}`, `{"anchor":1,"x":null}`, grantRule("a", "/x", "null", "added", ""), "granted", true},
		{"null removed", `{"anchor":1,"x":null}`, `{"anchor":1}`, grantRule("a", "/x", "null", "removed", ""), "granted", true},
		{"empty map", `{"x":{}}`, `{"x":null}`, grantRule("a", "/x", "null", "changed", "from_kind='map'"), "granted", true},
		{"array", `{"x":[1]}`, `{"x":[2]}`, grantRule("a", "/x", "array", "changed", ""), "granted", true},
		{"deny wins", `{"x":1}`, `{"x":2}`, grantRule("a", "/x", "int", "changed", "") + denyRule("d", "/x", "exact"), "explicit_deny", false},
		{"subtree", `{"db":{"port":1}}`, `{"db":{"port":2}}`, grantRule("a", "/db/port", "int", "changed", "") + denyRule("d", "/db", "subtree"), "explicit_deny", false},
		{"subtree sibling", `{"db2":{"port":1}}`, `{"db2":{"port":2}}`, grantRule("a", "/db2/port", "int", "changed", "") + denyRule("d", "/db", "subtree"), "granted", true},
		{"escaped", `{"a/b":{"~1":{"☃":{"":1}}}}`, `{"a/b":{"~1":{"☃":{"":2}}}}`, grantRule("a", "/a~1b/~01/☃/", "int", "changed", ""), "granted", true},
		{"empty key", `{"":1}`, `{"":2}`, grantRule("a", "/", "int", "changed", ""), "granted", true},
		{"root", `{}`, `{"x":1}`, grantRule("a", "/x", "int", "added", "structural=true"), "root_change", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := Evaluate(policy(t, tc.body), tree(t, tc.old), tree(t, tc.new))
			if err != nil {
				t.Fatal(err)
			}
			r := newReport(Side{}, Side{}, d)
			if (r.Status == "allowed") != tc.allowed {
				t.Fatalf("%+v", d)
			}
			if tc.reason != "" && (len(d) == 0 || d[0].Reason != tc.reason) {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func TestStructuralAndArrayPaths(t *testing.T) {
	a, b := tree(t, `{"x":1,"keep":2}`), tree(t, `{"x":{"a":2},"keep":2}`)
	for _, allow := range []bool{false, true} {
		option := fmt.Sprintf("structural=%t", allow)
		p := policy(t, grantRule("remove", "/x", "int", "removed", option)+grantRule("add", "/x/a", "int", "added", option))
		d, err := Evaluate(p, a, b)
		if err != nil || len(d) != 2 {
			t.Fatal(d, err)
		}
		for _, v := range d {
			if !v.Structural || v.Allowed != allow {
				t.Fatal(v)
			}
		}
	}
	for _, body := range []string{grantRule("a", "/x/0", "int", "changed", ""), denyRule("a", "/x/0", "exact")} {
		if _, err := Evaluate(policy(t, body), tree(t, `{"x":[1]}`), tree(t, `{"x":[2]}`)); err == nil {
			t.Fatal("array traversal permitted")
		}
	}
}

func TestSensitivity(t *testing.T) {
	// Force metadata explicitly here; binary tests exercise actual imported overrides.
	makeValue := func(raw, ref string, sensitive bool) config.Value {
		v := tree(t, raw)
		x := v.Map["x"]
		x.Reference = ref
		x.Sensitive = sensitive
		v.Map["x"] = x
		return v
	}
	plain := makeValue(`{"x":"PRIVATE_LITERAL"}`, "", false)
	sticky := makeValue(`{"x":"PRIVATE_LITERAL"}`, "", true)
	ref := makeValue(`{"x":"secret://env/PRIVATE_REF"}`, "PRIVATE_REF", true)
	changed := makeValue(`{"x":"secret://env/PRIVATE_OTHER"}`, "PRIVATE_OTHER", true)
	for _, tc := range []struct {
		old, new config.Value
		change   string
	}{{plain, sticky, "sensitivity_changed"}, {sticky, plain, "sensitivity_changed"}, {ref, changed, "changed"}, {ref, ref, ""}, {plain, ref, "changed"}, {ref, tree(t, `{"y":1}`), "removed"}, {tree(t, `{"y":1}`), ref, "added"}} {
		d, err := Evaluate(policy(t, ""), tc.old, tc.new)
		if err != nil {
			t.Fatal(err)
		}
		if tc.change == "" {
			if len(d) != 0 {
				t.Fatal(d)
			}
			continue
		}
		if d[0].Reason != "sensitive_change" || d[0].Change != tc.change {
			t.Fatal(d)
		}
		for _, machine := range []bool{true, false} {
			out, err := Render(newReport(Side{}, Side{}, d), machine)
			if err != nil || strings.Contains(string(out), "PRIVATE") {
				t.Fatal(string(out), err)
			}
		}
	}
}

func TestBudgets(t *testing.T) {
	a := tree(t, `{"anchor":1}`)
	m := map[string]int{"anchor": 1}
	for i := range MaxDecisions + 1 {
		m[fmt.Sprintf("k%05d", i)] = i
	}
	data, _ := json.Marshal(m)
	if _, err := Evaluate(policy(t, ""), a, tree(t, string(data))); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	data, _ = json.Marshal(map[string]int{strings.Repeat("~", MaxPointerBytes): 1})
	if _, err := Evaluate(policy(t, ""), a, tree(t, string(data))); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestMatchOracle(t *testing.T) {
	// The linear oracle checks every rule by decoded path, independent of trie traversal.
	rules := []string{grantRule("g", "/db/port", "int", "changed", ""), denyRule("z", "/db", "subtree"), denyRule("a", "/db/port", "exact"), denyRule("m", "/a~1b", "subtree"), denyRule("root", "", "exact"), denyRule("empty", "/", "subtree")}
	for rotation := range len(rules) {
		shuffled := append(slices.Clone(rules[rotation:]), rules[:rotation]...)
		p := policy(t, strings.Join(shuffled, ""))
		for _, path := range []string{"", "/", "/db", "/db/port", "/db2/port", "/db/port/x", "/a~1b/x", "/a/b", "//a", "/~01", "/☃"} {
			segments, _ := parsePointer(path)
			g, ids, denied := p.match(segments)
			want := []string{}
			wantDenied := false
			wantGrant := ""
			for _, d := range p.denies {
				parts, _ := parsePointer(d.path)
				if slices.Equal(parts, segments) || d.scope == "subtree" && len(parts) <= len(segments) && slices.Equal(parts, segments[:len(parts)]) {
					want = append(want, d.id)
					wantDenied = true
				}
			}
			for _, g := range p.grants {
				if g.path == path {
					want = append(want, g.id)
					wantGrant = g.id
				}
			}
			slices.Sort(want)
			if !reflect.DeepEqual(ids, want) || denied != wantDenied || (g == nil) != (wantGrant == "") || g != nil && g.id != wantGrant {
				t.Fatal(path, ids, want, g, denied)
			}
		}
	}
}

func TestHostSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.toml")
	for _, raw := range []string{"X=1", "X='ok'\nX='duplicate'", "bad-name='x'", "[X]\nY='x'"} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadHostSnapshot(path); err == nil {
			t.Fatal(raw)
		}
	}
	if err := os.WriteFile(path, []byte("X='CANARY'"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := LoadHostSnapshot(path)
	if err != nil || h["X"] != "CANARY" {
		t.Fatal(err)
	}
}

func FuzzPolicy(f *testing.F) {
	f.Add([]byte("version=1"))
	f.Add([]byte("version=1\n" + grantRule("a", "/x", "int", "changed", "max=9007199254740993")))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > MaxPolicyBytes {
			return
		}
		p, err := ParsePolicy(data)
		if err != nil {
			return
		}
		q, err := ParsePolicy(data)
		if err != nil || p.RequireSchemas != q.RequireSchemas {
			t.Fatal("nondeterministic parse")
		}
	})
}

func FuzzDecisions(f *testing.F) {
	f.Add(int64(1), int64(2), int64(3))
	f.Add(int64(4), int64(9007199254740993), int64(9007199254740992))
	f.Fuzz(func(t *testing.T, a, b, cap int64) {
		p := policy(t, grantRule("limit", "/x", "int", "changed", fmt.Sprintf("max=%d", cap)))
		old := tree(t, fmt.Sprintf(`{"anchor":true,"x":%d}`, a))
		new := tree(t, fmt.Sprintf(`{"x":%d,"anchor":true}`, b))
		d, err := Evaluate(p, old, new)
		if err != nil {
			t.Fatal(err)
		}
		if a == b {
			if len(d) != 0 {
				t.Fatal(d)
			}
			return
		}
		if len(d) != 1 || d[0].Allowed != (b <= cap) {
			t.Fatal(d)
		}
		again, err := Evaluate(p, old, new)
		if err != nil || !reflect.DeepEqual(d, again) {
			t.Fatal("unstable decisions")
		}
	})
}

func TestReportByteLimit(t *testing.T) {
	prefix := strings.Repeat("x", 4000)
	a := tree(t, `{"anchor":1}`)
	children := map[string]int{}
	for i := range 1100 {
		children[fmt.Sprintf("k%d", i)] = i
	}
	data, _ := json.Marshal(map[string]any{"anchor": 1, prefix: children})
	if _, err := Evaluate(policy(t, ""), a, tree(t, string(data))); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestEvaluatorOracle(t *testing.T) {
	// A fixture-based reference evaluator for generated scalar and array
	// snapshots. Expected reasons come directly from the fixture kinds and
	// rule table, independent of ordered terminal streams and trie matching.
	type fixtureValue struct{ raw, kind string }
	values := []fixtureValue{{"", ""}, {"null", "null"}, {"1", "int"}, {"2", "int"}, {"9007199254740993", "int"}, {"1.0", "float"}, {"true", "bool"}, {`"old"`, "string"}, {`"new"`, "string"}, {`[]`, "array"}, {`[1]`, "array"}, {`{}`, "map"}}
	rules := grantRule("g", "/x", "int", "changed", "max=2") + grantRule("add", "/y", "null", "added", "") + denyRule("d", "/blocked", "subtree")
	p := policy(t, rules)
	makeJSON := func(path string, v fixtureValue, reverse bool) string {
		if v.raw == "" {
			return `{"anchor":true}`
		}
		if reverse {
			return fmt.Sprintf(`{%q:%s,"anchor":true}`, path, v.raw)
		}
		return fmt.Sprintf(`{"anchor":true,%q:%s}`, path, v.raw)
	}
	for _, key := range []string{"x", "y", "blocked", "renamed"} {
		for _, a := range values {
			for _, b := range values {
				old, new := tree(t, makeJSON(key, a, false)), tree(t, makeJSON(key, b, true))
				actual, err := Evaluate(p, old, new)
				if err != nil {
					t.Fatal(err)
				}
				// The generated literals are canonical within each kind and deliberately
				// include equal numeric spellings in distinct types.
				if a == b {
					if len(actual) != 0 {
						t.Fatal(actual)
					}
					continue
				}
				change := "changed"
				if a.raw == "" {
					change = "added"
				}
				if b.raw == "" {
					change = "removed"
				}
				reason := "unmatched_change"
				ids := []string{}
				switch key {
				case "blocked":
					reason = "explicit_deny"
					ids = []string{"d"}
				case "x":
					ids = []string{"g"}
					switch {
					case change != "changed":
						reason = "change_not_granted"
					case b.kind != "int":
						reason = "kind_mismatch"
					case a.kind != "int":
						reason = "type_flip"
					case b.raw == "9007199254740993":
						reason = "integer_out_of_bounds"
					default:
						reason = "granted"
					}
				case "y":
					ids = []string{"add"}
					switch {
					case change != "added":
						reason = "change_not_granted"
					case b.kind != "null":
						reason = "kind_mismatch"
					default:
						reason = "granted"
					}
				}
				if len(actual) != 1 || actual[0].Path != "/"+key || actual[0].Change != change || actual[0].Reason != reason || actual[0].Allowed != (reason == "granted") || !slices.Equal(actual[0].RuleIDs, ids) {
					t.Fatalf("%s %v -> %v: got %+v want %s/%s", key, a, b, actual, change, reason)
				}
			}
		}
	}
	old, new := tree(t, `{"old":1,"anchor":true}`), tree(t, `{"new":1,"anchor":true}`)
	d, err := Evaluate(p, old, new)
	if err != nil || len(d) != 2 || d[0].Path != "/new" || d[0].Change != "added" || d[1].Path != "/old" || d[1].Change != "removed" {
		t.Fatal(d, err)
	}
}

func TestReportOrderAndQuoting(t *testing.T) {
	old := tree(t, `{"a\n\"":1,"db":{"port":1},"z":1}`)
	new := tree(t, `{"z":2,"db":{"port":2},"a\n\"":2}`)
	first := grantRule("g", "/db/port", "int", "changed", "")
	second := denyRule("z-deny", "/db", "subtree")
	third := denyRule("a-deny", "/db/port", "exact")
	var expected []byte
	for _, rules := range []string{first + second + third, third + first + second, second + third + first} {
		d, err := Evaluate(policy(t, rules), old, new)
		if err != nil {
			t.Fatal(err)
		}
		if len(d) != 3 || d[0].Path != "/a\n\"" || d[1].Path != "/db/port" || !slices.Equal(d[1].RuleIDs, []string{"a-deny", "g", "z-deny"}) {
			t.Fatal(d)
		}
		report := newReport(Side{}, Side{}, d)
		data, err := Render(report, true)
		if err != nil {
			t.Fatal(err)
		}
		if expected == nil {
			expected = data
		} else if string(data) != string(expected) {
			t.Fatal("unstable report")
		}
		text, err := Render(report, false)
		if err != nil || !strings.Contains(string(text), `"/a\n\""`) || strings.Count(string(text), "\n") != 6 {
			t.Fatal(string(text), err)
		}
	}
}
