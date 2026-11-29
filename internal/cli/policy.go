package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	policyHelpText         = "Usage:\n  wefto [--workspace DIR] [--json] policy evaluate [--risk low|medium|high] [--allow-run]\n\nClassify change risk, evaluate documented and executable policy rules, and surface protected changes.\n"
	policyEvaluateHelpText = "Usage:\n  wefto [--workspace DIR] [--json] policy evaluate [--risk low|medium|high] [--allow-run]\n\nEvaluate risk classification and applicable policy rules for current workspace changes.\n"
)

func parsePolicy(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing policy subcommand. Use wefto policy --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid policy options. Use wefto policy --help."
		}
		opts.helpText = policyHelpText
		return opts, ""
	}
	if args[0] != "evaluate" {
		return opts, "Unknown policy subcommand. Use wefto policy --help."
	}
	opts.command = "policy evaluate"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = policyEvaluateHelpText
		return opts, ""
	}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--allow-run":
			if opts.allowRun {
				return opts, "An option was repeated."
			}
			opts.allowRun = true
		case "--risk":
			if opts.riskOverride != nil {
				return opts, "An option was repeated."
			}
			if i+1 >= len(rest) {
				return opts, "The risk option requires low, medium, or high."
			}
			i++
			switch rest[i] {
			case "low", "medium", "high":
				v := rest[i]
				opts.riskOverride = &v
			default:
				return opts, "The risk option must be low, medium, or high."
			}
		default:
			return opts, "Invalid policy evaluate options. Use wefto policy evaluate --help."
		}
	}
	return opts, ""
}

func runPolicyEvaluate(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.EvaluatePolicy(opts.riskOverride, opts.allowRun)
	if err != nil && !errors.Is(err, workspace.ErrAuthorizationRequired) && !errors.Is(err, workspace.ErrPolicyViolation) {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}

	data := map[string]any{
		"classified_risk":       res.ClassifiedRisk,
		"effective_risk":        res.EffectiveRisk,
		"risk_override":         res.RiskOverride,
		"changed_paths":         res.ChangedPaths,
		"protected_changes":     res.ProtectedChanges,
		"criteria_changed":      res.CriteriaChanged,
		"requires_owner_review": res.RequiresOwnerReview,
		"review_reasons":        res.ReviewReasons,
		"evidence_status":       res.EvidenceStatus,
		"rules":                 res.Rules,
	}
	if len(res.Diffs) > 0 {
		data["diffs"] = res.Diffs
	}
	if len(res.Reviews) > 0 {
		data["reviews"] = res.Reviews
	}
	if len(res.Plan) > 0 {
		data["plan"] = res.Plan
	}

	var out strings.Builder
	fmt.Fprintf(&out, "Risk: %s (classified: %s)\n", res.EffectiveRisk, res.ClassifiedRisk)
	fmt.Fprintf(&out, "Owner review required: %t\n", res.RequiresOwnerReview)
	for _, reason := range res.ReviewReasons {
		fmt.Fprintf(&out, "Review: %s\n", reason)
	}
	for _, rev := range res.Reviews {
		fmt.Fprintf(&out, "Recorded review %s [%s] by %s (snapshot: %s)\n", rev.ID, rev.Decision, rev.Reviewer, rev.SnapshotRef)
	}
	for _, d := range res.Diffs {
		fmt.Fprintf(&out, "Diff %s (%s):\n", d.Path, d.BaseSource)
		if d.Unified != "" {
			fmt.Fprintf(&out, "%s\n", d.Unified)
		} else if d.Note != "" {
			fmt.Fprintf(&out, "  %s\n", d.Note)
		}
	}
	for _, r := range res.Rules {
		status := "skipped-by-risk"
		if r.Applicable {
			status = r.Enforcement
			if r.Evidence != nil {
				status += " (" + r.Evidence.Outcome + ")"
			}
		}
		fmt.Fprintf(&out, "Rule %s [%s]: %s\n", r.ID, r.Source, status)
	}

	if errors.Is(err, workspace.ErrAuthorizationRequired) {
		return data, out.String(), &failure{
			Code:    "conflict",
			Message: "Executable policy rules require --allow-run. Inspect the resolved plan first.",
		}, 4
	}
	if errors.Is(err, workspace.ErrPolicyViolation) {
		return data, out.String(), &failure{
			Code:    "verification_incomplete",
			Message: "One or more executable policy rules failed or are unavailable.",
		}, 5
	}
	return data, out.String(), nil, 0
}
