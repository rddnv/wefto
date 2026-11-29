package cli

import (
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	reviewHelpText = `Usage:
  wefto [--workspace DIR] [--json] review record --id ID --reviewer NAME --criteria REF --snapshot REF --decision approved|changes_requested|noted --evidence ID... [--task ID] [--finding SEV:ID:MSG]... [--limitation TEXT]...
  wefto [--workspace DIR] [--json] review list [--task ID]

Record and inspect persistent independent reviews under .wefto/reviews/.
`
	reviewRecordHelpText = "Usage:\n  wefto [--workspace DIR] [--json] review record --id ID --reviewer NAME --criteria REF --snapshot REF --decision approved|changes_requested|noted --evidence ID... [--task ID] [--finding SEV:ID:MSG]... [--limitation TEXT]...\n\nPersist an immutable independent review record bound to criteria, snapshot, and check evidence.\n"
	reviewListHelpText   = "Usage:\n  wefto [--workspace DIR] [--json] review list [--task ID]\n\nList persisted independent review records under .wefto/reviews/.\n"
)

type reviewOptions struct {
	id          string
	taskID      string
	reviewer    string
	criteria    string
	snapshot    string
	decision    string
	evidenceIDs []string
	findings    []workspace.ReviewFinding
	limitations []string
}

func parseReview(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing review subcommand. Use wefto review --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid review options. Use wefto review --help."
		}
		opts.helpText = reviewHelpText
		return opts, ""
	}
	switch args[0] {
	case "record":
		opts.command = "review record"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = reviewRecordHelpText
			return opts, ""
		}
		vals, multi, msg := parseFlagsWithExtras(
			rest,
			[]string{"--id", "--reviewer", "--criteria", "--snapshot", "--decision"},
			[]string{"--task"},
			[]string{"--evidence", "--finding", "--limitation"},
		)
		if msg != "" {
			return opts, msg
		}
		if len(multi["--evidence"]) == 0 {
			return opts, "At least one --evidence ID is required."
		}
		findings := make([]workspace.ReviewFinding, 0, len(multi["--finding"]))
		for _, raw := range multi["--finding"] {
			sev, restPart, ok1 := strings.Cut(raw, ":")
			fid, fmsg, ok2 := strings.Cut(restPart, ":")
			if !ok1 || !ok2 || strings.TrimSpace(sev) == "" || strings.TrimSpace(fid) == "" || strings.TrimSpace(fmsg) == "" {
				return opts, "Findings must use SEV:ID:MESSAGE format (e.g. warning:f1:Missing check)."
			}
			findings = append(findings, workspace.ReviewFinding{
				ID:       strings.TrimSpace(fid),
				Severity: strings.TrimSpace(sev),
				Message:  strings.TrimSpace(fmsg),
			})
		}
		opts.review = reviewOptions{
			id:          vals["--id"],
			taskID:      vals["--task"],
			reviewer:    vals["--reviewer"],
			criteria:    vals["--criteria"],
			snapshot:    vals["--snapshot"],
			decision:    vals["--decision"],
			evidenceIDs: multi["--evidence"],
			findings:    findings,
			limitations: multi["--limitation"],
		}
		return opts, ""
	case "list":
		opts.command = "review list"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = reviewListHelpText
			return opts, ""
		}
		vals, _, msg := parseFlagsWithExtras(rest, nil, []string{"--task"}, nil)
		if msg != "" {
			return opts, msg
		}
		opts.review.taskID = vals["--task"]
		return opts, ""
	default:
		return opts, "Unknown review subcommand. Use wefto review --help."
	}
}

func runReviewRecord(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	rec, rel, err := w.RecordReview(workspace.ReviewRecord{
		ID:          opts.review.id,
		TaskID:      opts.review.taskID,
		Reviewer:    opts.review.reviewer,
		CriteriaRef: opts.review.criteria,
		SnapshotRef: opts.review.snapshot,
		Decision:    opts.review.decision,
		EvidenceIDs: opts.review.evidenceIDs,
		Findings:    opts.review.findings,
		Limitations: opts.review.limitations,
	})
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"review": rec,
		"path":   rel,
	}
	return data, fmt.Sprintf("Recorded review %s [%s] by %s in %s\n", rec.ID, rec.Decision, rec.Reviewer, rel), nil, 0
}

func runReviewList(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	reviews, err := w.ListReviews(opts.review.taskID)
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"reviews": reviews,
	}
	var out strings.Builder
	for _, r := range reviews {
		fmt.Fprintf(&out, "Review %s [%s] task=%s reviewer=%s snapshot=%s findings=%d\n", r.ID, r.Decision, r.TaskID, r.Reviewer, r.SnapshotRef, len(r.Findings))
	}
	if len(reviews) == 0 {
		fmt.Fprintln(&out, "No review records found.")
	}
	return data, out.String(), nil, 0
}
