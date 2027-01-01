// Command review-authority is a synthetic-only trusted staging and result
// rehearsal tool. It is not distributed or installed as a required check.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/orivstelq/stratum/internal/reviewstage"
)

func run(args []string) error {
	if len(args) == 6 && args[0] == "inspect" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		inv, err := reviewstage.Inspect(ctx, args[1], reviewstage.Selection{Commit: args[2], Tree: args[3], Subtree: args[4], SubtreeTree: args[5]})
		if err != nil {
			return err
		}
		digest, err := inv.Digest()
		if err == nil {
			fmt.Println(digest)
		}
		return err
	}
	if len(args) < 10 {
		return fmt.Errorf("usage: review-authority MODE REPO COMMIT TREE RUNTIME RUN_ID ATTEMPT GATE SUMMARY APPROVAL [STAGE PREPARED OUTPUT EXIT RECORD]")
	}
	mode, repo, commit, tree, runtime, id := args[0], args[1], args[2], args[3], args[4], args[5]
	attempt, err := strconv.Atoi(args[6])
	if err != nil {
		return err
	}
	gatePath, summaryPath, approvalPath := args[7], args[8], args[9]
	observed := reviewstage.RunIdentity{Runtime: runtime, ID: id, Attempt: attempt, BaseCommit: commit, BaseTree: tree, CandidateCommit: commit, CandidateTree: tree}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if mode == "plan" && len(args) == 10 {
		a, err := reviewstage.SyntheticApproval(ctx, repo, commit, tree, gatePath, summaryPath, observed)
		if err != nil {
			return err
		}
		return reviewstage.WriteApproval(approvalPath, a)
	}
	a, err := reviewstage.ReadApproval(approvalPath)
	if err != nil {
		return err
	}
	switch {
	case mode == "prepare" && len(args) == 12:
		p, err := reviewstage.Prepare(ctx, repo, args[10], gatePath, summaryPath, a, observed)
		if err != nil {
			return err
		}
		return reviewstage.WritePrepared(args[11], p)
	case mode == "record" && len(args) == 15:
		p, err := reviewstage.ReadPrepared(args[11])
		if err != nil {
			return err
		}
		if err := reviewstage.VerifyPrepared(args[10], p, a); err != nil {
			return err
		}
		status, err := strconv.Atoi(args[13])
		if err != nil {
			return err
		}
		r, err := reviewstage.RecordDirectory(a, observed, gatePath, summaryPath, args[12], status)
		if err != nil {
			return err
		}
		return reviewstage.WriteResult(args[14], r)
	default:
		return fmt.Errorf("invalid synthetic rehearsal arguments")
	}
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "synthetic review authority unavailable")
		os.Exit(2)
	}
}
