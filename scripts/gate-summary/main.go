// Command gate-summary renders a trusted Gate v1 report into a value-free
// Markdown review summary and preserves the review's outcome.
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/orivstelq/stratum/internal/gate"
)

const failure = "## Configuration review unavailable\n\nNo completed approval. Inspect the Gate exit status and safe diagnostic.\n"

// Encode Markdown punctuation as HTML entities. This keeps table boundaries,
// links, mentions, HTML and markup inert even for adversarial configuration
// keys. QuoteToASCII also makes controls, bidi markers and newlines visible.
func cell(s string) string {
	var b strings.Builder
	for _, c := range strconv.QuoteToASCII(s) {
		if strings.ContainsRune(`!"#$%&'()*+,-./:;<=>?@[\]^_`+"`"+`{|}~`, c) {
			fmt.Fprintf(&b, "&#%d;", c)
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}

var remediation = map[string]string{
	"sensitive_change":      "Review the sensitive change through the separate secret-management process.",
	"explicit_deny":         "Keep the protected setting or request independent policy review.",
	"root_change":           "Review the structural root transition outside Gate.",
	"unmatched_change":      "Request an explicit terminal grant from the policy owner.",
	"change_not_granted":    "Request a grant for the exact change kind.",
	"kind_mismatch":         "Keep the expected kind or request an updated grant.",
	"type_flip":             "Request explicit previous and expected kinds.",
	"structural_change":     "Review each affected terminal and its structural grant.",
	"integer_out_of_bounds": "Choose an integer within the trusted inclusive bounds.",
	"granted":               "Allowed by the matching rule constraints.",
}

func render(r gate.Report) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "## Configuration review — %s\n\nBase %s (%s), candidate %s (%s).\n\nChanges: %d. Allowed: %d. Denied: %d.\n\n", r.Status, cell(r.Base.Environment), r.Base.Schema, cell(r.Candidate.Environment), r.Candidate.Schema, r.Summary.Changes, r.Summary.Allowed, r.Summary.Denied)
	if len(r.Decisions) > 0 {
		b.WriteString("| Path | Change | Decision | Reason | Rules | Next action |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, d := range r.Decisions {
			status := "denied"
			if d.Allowed {
				status = "allowed"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | `%s` | %s | %s |\n", cell(d.Path), d.Change, status, d.Reason, cell(strings.Join(d.RuleIDs, ", ")), remediation[d.Reason])
			if b.Len() > gate.MaxReportBytes {
				return nil, gate.ErrLimit
			}
		}
	}
	return []byte(b.String()), nil
}

func readReport(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, gate.ErrLimit
	}
	return io.ReadAll(io.LimitReader(f, gate.MaxReportBytes+1))
}

func write(w io.Writer, data []byte, status int) int {
	n, err := w.Write(data)
	if err != nil || n != len(data) {
		return 2
	}
	return status
}
func summarize(args []string, w io.Writer) int {
	if len(args) != 2 {
		return write(w, []byte(failure), 2)
	}
	status, err := strconv.Atoi(args[0])
	if err != nil || (status != 0 && status != 1) {
		return write(w, []byte(failure), 2)
	}
	data, err := readReport(args[1])
	if err != nil {
		return write(w, []byte(failure), 2)
	}
	r, err := gate.DecodeReport(data)
	if err != nil || (status == 0) != (r.Status == "allowed") {
		return write(w, []byte(failure), 2)
	}
	result, err := render(r)
	if err != nil {
		return write(w, []byte(failure), 2)
	}
	return write(w, result, status)
}
func main() { os.Exit(summarize(os.Args[1:], os.Stdout)) }
