package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const initHelpText = "Usage:\n  wefto [--workspace DIR] [--json] init [--dry-run] [--compat TOOL]...\n\nInitialize an existing directory or adopt a project in place.\nUse --dry-run to preview changes. Optional --compat generates tool pointers (claude, copilot, cursor, gemini).\n"

func parseInit(opts options, args []string) (options, string) {
	if len(args) == 1 && args[0] == "--help" {
		opts.helpText = initHelpText
		return opts, ""
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			if opts.dryRun {
				return opts, "An option was repeated."
			}
			opts.dryRun = true
		case "--compat":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return opts, "The compat option requires a supported tool name (claude, copilot, cursor, gemini)."
			}
			i++
			opts.compatTools = append(opts.compatTools, args[i])
		default:
			return opts, "Invalid init options. Use wefto init --help."
		}
	}
	return opts, ""
}

func runInit(opts options) (map[string]any, string, *failure, int) {
	if len(opts.compatTools) > 0 {
		if _, err := workspace.ValidateCompatTools(opts.compatTools); err != nil {
			return nil, "", &failure{"usage_error", "Unknown compatibility tool. Supported tools: claude, copilot, cursor, gemini."}, 2
		}
	}
	target := opts.workspace
	if target == "" {
		target = "."
	}
	w, err := workspace.Open(target)
	if err != nil {
		failure, exit := initFailure(err)
		return nil, "", failure, exit
	}
	defer w.Close()
	plan, err := w.Init(opts.dryRun)
	if err == nil && len(opts.compatTools) > 0 {
		var compatRes workspace.CompatResult
		if opts.dryRun {
			compatRes, err = w.PreviewCompat(opts.compatTools)
		} else {
			compatRes, err = w.SyncCompat(opts.compatTools, false)
		}
		plan.Created = appendUniqueSorted(plan.Created, compatRes.Created)
		plan.Preserved = appendUniqueSorted(plan.Preserved, compatRes.Preserved)
		plan.Conflicts = appendUniqueSorted(plan.Conflicts, compatRes.Conflicts)
	}
	data := map[string]any{
		"created": plan.Created, "preserved": plan.Preserved, "conflicts": plan.Conflicts,
		"dry_run": plan.DryRun, "stack": plan.Stack,
	}
	if len(plan.Advice) != 0 {
		data["advice"] = plan.Advice
	}
	var out strings.Builder
	if err == nil {
		verb := "Created"
		if opts.dryRun {
			verb = "Would create"
		}
		for _, path := range plan.Created {
			fmt.Fprintf(&out, "%s %s\n", verb, path)
		}
		if len(plan.Created) == 0 {
			fmt.Fprintln(&out, "Workspace is already initialized.")
		}
	}
	for _, path := range plan.Preserved {
		fmt.Fprintf(&out, "Preserved %s\n", path)
	}
	for _, path := range plan.Conflicts {
		fmt.Fprintf(&out, "Conflict at %s\n", path)
	}
	for _, finding := range plan.Stack {
		fmt.Fprintf(&out, "Stack %s: %q (%q)\n", finding.Category, finding.Value, finding.Source)
	}
	for _, advice := range plan.Advice {
		fmt.Fprintln(&out, advice)
	}
	if err != nil {
		failure, exit := initFailure(err)
		return data, out.String(), failure, exit
	}
	return data, out.String(), nil, 0
}

func appendUniqueSorted(base []string, extra []string) []string {
	out := slices.Clone(base)
	for _, item := range extra {
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	slices.Sort(out)
	return out
}

func initFailure(err error) (*failure, int) {
	switch {
	case errors.Is(err, workspace.ErrRolledBack):
		return &failure{"conflict", "Interrupted initialization was rolled back. Run init again to create the workspace."}, 4
	case errors.Is(err, workspace.ErrRecovery), errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrUnsafePath):
		return &failure{"conflict", "Initialization conflicts with existing paths, workspace changes, or an incomplete transaction."}, 4
	case errors.Is(err, fs.ErrNotExist):
		return &failure{"workspace_error", "Target directory does not exist."}, 3
	case errors.Is(err, workspace.ErrInvalid), errors.Is(err, workspace.ErrVersion):
		return &failure{"workspace_error", "Workspace records are invalid or use an unsupported version."}, 3
	case errors.Is(err, workspace.ErrUnsupported):
		return &failure{"operational_error", "The filesystem does not support safe workspace writes."}, 1
	default:
		return &failure{"operational_error", "Unable to inspect or initialize the workspace."}, 1
	}
}
