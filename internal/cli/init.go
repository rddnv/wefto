package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"wefto/internal/workspace"
)

const initHelpText = "Usage:\n  wefto [--workspace DIR] [--json] init [--dry-run]\n\nInitialize an existing directory or adopt a project in place.\nUse --dry-run to preview changes.\n"

func parseInit(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--dry-run":
		opts.dryRun = true
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = initHelpText
	default:
		return opts, "Invalid init options. Use wefto init --help."
	}
	return opts, ""
}

func runInit(opts options) (map[string]any, string, *failure, int) {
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
