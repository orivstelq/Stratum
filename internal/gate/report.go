package gate

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type Summary struct {
	Changes int `json:"changes"`
	Allowed int `json:"allowed"`
	Denied  int `json:"denied"`
}
type Report struct {
	Version   int        `json:"version"`
	Status    string     `json:"status"`
	Base      Side       `json:"base"`
	Candidate Side       `json:"candidate"`
	Decisions []Decision `json:"decisions"`
	Summary   Summary    `json:"summary"`
}

func newReport(base, candidate Side, decisions []Decision) Report {
	r := Report{Version: Version, Status: "allowed", Base: base, Candidate: candidate, Decisions: decisions, Summary: Summary{Changes: len(decisions)}}
	for _, d := range decisions {
		if d.Allowed {
			r.Summary.Allowed++
		} else {
			r.Summary.Denied++
		}
	}
	if r.Summary.Denied > 0 {
		r.Status = "denied"
	}
	return r
}

func kindText(k *string) string {
	if k == nil {
		return "absent"
	}
	return *k
}

func Render(r Report, machine bool) ([]byte, error) {
	if machine {
		data, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		if len(data)+1 > MaxReportBytes {
			return nil, ErrLimit
		}
		return append(data, '\n'), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "base %s schema=%s\ncandidate %s schema=%s\n", strconv.Quote(r.Base.Environment), r.Base.Schema, strconv.Quote(r.Candidate.Environment), r.Candidate.Schema)
	for _, d := range r.Decisions {
		status := "denied"
		if d.Allowed {
			status = "allowed"
		}
		fmt.Fprintf(&b, "%s %s %s old=%s new=%s structural=%t reason=%s rules=%s\n", status, d.Change, strconv.Quote(d.Path), kindText(d.OldKind), kindText(d.NewKind), d.Structural, d.Reason, strings.Join(d.RuleIDs, ","))
		if b.Len() > MaxReportBytes {
			return nil, ErrLimit
		}
	}
	fmt.Fprintf(&b, "%s changes=%d allowed=%d denied=%d\n", r.Status, r.Summary.Changes, r.Summary.Allowed, r.Summary.Denied)
	if b.Len() > MaxReportBytes {
		return nil, ErrLimit
	}
	return []byte(b.String()), nil
}
