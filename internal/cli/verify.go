package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	verifyHelpText = "Usage:\n  wefto [--workspace DIR] [--json] verify [--check ID]... [--skip ID]... [--allow-run]\n\nResolve configured checks, inspect the execution plan, record skipped checks, or run authorized checks with --allow-run.\n"
	doctorHelpText = "Usage:\n  wefto [--workspace DIR] [--json] doctor\n\nRun read-only diagnostics for workspace discovery, schemas, path safety, transactions, Git, and check tools.\n"
)

func parseVerify(opts options, args []string) (options, string) {
	if len(args) == 1 && args[0] == "--help" {
		opts.helpText = verifyHelpText
		return opts, ""
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--allow-run":
			if opts.allowRun {
				return opts, "An option was repeated."
			}
			opts.allowRun = true
		case "--check":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return opts, "The check option requires a check ID."
			}
			i++
			opts.checkIDs = append(opts.checkIDs, args[i])
		case "--skip":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return opts, "The skip option requires a check ID."
			}
			i++
			opts.skipIDs = append(opts.skipIDs, args[i])
		default:
			return opts, "Invalid verify options. Use wefto verify --help."
		}
	}
	return opts, ""
}

func parseDoctor(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
		return opts, ""
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = doctorHelpText
		return opts, ""
	default:
		return opts, "Invalid doctor options. Use wefto doctor --help."
	}
}

func runVerify(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.VerifyWithOptions(opts.checkIDs, opts.skipIDs, opts.allowRun)
	var out strings.Builder

	if errors.Is(err, workspace.ErrAuthorizationRequired) {
		data := map[string]any{"plan": res.Plan}
		for _, p := range res.Plan {
			exe := p.ResolvedExecutable
			if exe == "" {
				exe = "(unavailable)"
			}
			fmt.Fprintf(&out, "Plan %s: %s argv=%q cwd=%s timeout=%ds\n", p.ID, exe, p.Argv, p.CWD, p.TimeoutSeconds)
		}
		return data, out.String(), &failure{
			Code:    "conflict",
			Message: "Verification execution requires --allow-run. Inspect the resolved plan first.",
		}, 4
	}

	if err != nil && !errors.Is(err, workspace.ErrVerificationIncomplete) {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}

	data := map[string]any{
		"checks":          res.Checks,
		"evidence_status": res.EvidenceStatus,
	}
	for _, c := range res.Checks {
		fmt.Fprintf(&out, "Check %s: %s — %s\n", c.ID, c.Outcome, c.Summary)
	}
	fmt.Fprintf(&out, "Evidence status: %s\n", res.EvidenceStatus)

	if errors.Is(err, workspace.ErrVerificationIncomplete) {
		return data, out.String(), &failure{
			Code:    "verification_incomplete",
			Message: "Selected checks have no complete passing result for this input.",
		}, 5
	}
	return data, out.String(), nil, 0
}

func runDoctor(opts options) (map[string]any, string, *failure, int) {
	target := opts.workspace
	explicit := target != ""
	if !explicit {
		target = "."
	}
	res, err := workspace.Diagnose(target, explicit)
	data := map[string]any{"findings": res.Findings}
	var out strings.Builder
	for _, f := range res.Findings {
		fmt.Fprintf(&out, "[%s] %s: %s\n", f.Severity, f.ID, f.Message)
	}
	if err != nil {
		fail, exit := workspaceFailure(err)
		return data, out.String(), fail, exit
	}
	return data, out.String(), nil, 0
}
