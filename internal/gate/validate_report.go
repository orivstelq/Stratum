package gate

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
)

var invalidReport = errors.New("invalid review report")
var environmentID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// JSON escaping can expand each pointer byte to six bytes. IDs are restricted
// ASCII and all other fields are fixed enumerations. Reject an oversized
// decision before unmarshaling slices within it.
const maxDecisionBytes = MaxPointerBytes*6 + MaxRules*(64+3) + 512

type reportWire struct {
	Version   int             `json:"version"`
	Status    string          `json:"status"`
	Base      Side            `json:"base"`
	Candidate Side            `json:"candidate"`
	Decisions json.RawMessage `json:"decisions"`
	Summary   Summary         `json:"summary"`
}

// DecodeReport accepts exactly the canonical v1 representation. Decode each
// decision independently so a short malformed document cannot allocate an
// unbounded decision or rule-ID slice before checking its cardinality.
func DecodeReport(data []byte) (Report, error) {
	if len(data) > MaxReportBytes {
		return Report{}, ErrLimit
	}
	var wire reportWire
	if json.Unmarshal(data, &wire) != nil {
		return Report{}, invalidReport
	}
	r := Report{Version: wire.Version, Status: wire.Status, Base: wire.Base, Candidate: wire.Candidate, Summary: wire.Summary, Decisions: []Decision{}}
	dec := json.NewDecoder(bytes.NewReader(wire.Decisions))
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return Report{}, invalidReport
	}
	for dec.More() {
		if len(r.Decisions) == MaxDecisions {
			return Report{}, ErrLimit
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return Report{}, invalidReport
		}
		if len(raw) > maxDecisionBytes {
			return Report{}, ErrLimit
		}
		var d Decision
		if json.Unmarshal(raw, &d) != nil || validateDecision(d) != nil {
			return Report{}, invalidReport
		}
		r.Decisions = append(r.Decisions, d)
	}
	if token, err := dec.Token(); err != nil || token != json.Delim(']') {
		return Report{}, invalidReport
	}
	if err := ValidateReport(r); err != nil {
		return Report{}, err
	}
	canonical, err := Render(r, true)
	if err != nil || !bytes.Equal(data, canonical) {
		return Report{}, invalidReport
	}
	return r, nil
}

// ValidateReport checks structural and aggregate invariants without evaluating
// configuration data. The sender remains responsible for policy correctness.
func ValidateReport(r Report) error {
	if r.Version != Version || r.Decisions == nil || len(r.Decisions) > MaxDecisions {
		return invalidReport
	}
	for _, side := range []Side{r.Base, r.Candidate} {
		if !environmentID.MatchString(side.Environment) || !slices.Contains([]string{"validated", "not_configured"}, side.Schema) {
			return invalidReport
		}
	}
	for i, d := range r.Decisions {
		if validateDecision(d) != nil || i > 0 && r.Decisions[i-1].Path >= d.Path {
			return invalidReport
		}
	}
	expected := newReport(r.Base, r.Candidate, r.Decisions)
	if r.Status != expected.Status || r.Summary != expected.Summary {
		return invalidReport
	}
	return nil
}

func validateDecision(d Decision) error {
	if _, err := parsePointer(d.Path); err != nil {
		return invalidReport
	}
	if d.RuleIDs == nil || len(d.RuleIDs) > MaxRules {
		return invalidReport
	}
	for j, id := range d.RuleIDs {
		if !identifier.MatchString(id) || j > 0 && d.RuleIDs[j-1] >= id {
			return invalidReport
		}
	}
	for _, kind := range []*string{d.OldKind, d.NewKind} {
		if kind != nil && !validKind(*kind) {
			return invalidReport
		}
	}
	switch d.Change {
	case "added":
		if d.OldKind != nil || d.NewKind == nil {
			return invalidReport
		}
	case "removed":
		if d.OldKind == nil || d.NewKind != nil {
			return invalidReport
		}
	case "changed", "sensitivity_changed":
		if d.OldKind == nil || d.NewKind == nil || d.Structural {
			return invalidReport
		}
	default:
		return invalidReport
	}
	if d.Change == "sensitivity_changed" && (d.Reason != "sensitive_change" || *d.OldKind != *d.NewKind) {
		return invalidReport
	}
	if d.Allowed != (d.Reason == "granted") {
		return invalidReport
	}
	// These are the invariants knowable from a value-free report. Matching and
	// integer bounds themselves must be established by the trusted evaluator.
	switch d.Reason {
	case "sensitive_change":
	case "explicit_deny":
		if len(d.RuleIDs) == 0 {
			return invalidReport
		}
	case "root_change":
		if d.Path != "" || len(d.RuleIDs) != 0 {
			return invalidReport
		}
	case "unmatched_change":
		if d.Path == "" || len(d.RuleIDs) != 0 {
			return invalidReport
		}
	case "change_not_granted", "kind_mismatch", "type_flip", "structural_change", "integer_out_of_bounds", "granted":
		if d.Path == "" || len(d.RuleIDs) != 1 {
			return invalidReport
		}
		if d.Reason == "type_flip" && d.Change != "changed" {
			return invalidReport
		}
		if d.Reason == "structural_change" && !d.Structural {
			return invalidReport
		}
		if d.Reason == "integer_out_of_bounds" && (d.NewKind == nil || *d.NewKind != "int") {
			return invalidReport
		}
	default:
		return invalidReport
	}
	return nil
}
