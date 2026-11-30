package cli

import (
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	compatHelpText     = "Usage:\n  wefto [--workspace DIR] [--json] compat sync --tool TOOL... [--dry-run]\n\nGenerate opt-in cross-agent compatibility pointers referencing canonical AGENTS.md and .wefto/.\nSupported tools: claude, copilot, cursor, gemini.\n"
	compatSyncHelpText = "Usage:\n  wefto [--workspace DIR] [--json] compat sync --tool TOOL... [--dry-run]\n\nCreate or preview opt-in compatibility pointers (claude, copilot, cursor, gemini) without duplicating prose.\n"
)

func parseCompat(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing compat subcommand. Use wefto compat --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid compat options. Use wefto compat --help."
		}
		opts.helpText = compatHelpText
		return opts, ""
	}
	if args[0] != "sync" {
		return opts, "Unknown compat subcommand. Use wefto compat --help."
	}
	opts.command = "compat sync"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = compatSyncHelpText
		return opts, ""
	}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--dry-run":
			if opts.dryRun {
				return opts, "An option was repeated."
			}
			opts.dryRun = true
		case "--tool":
			if i+1 >= len(rest) || strings.TrimSpace(rest[i+1]) == "" || strings.HasPrefix(rest[i+1], "--") {
				return opts, "The tool option requires a supported tool name (claude, copilot, cursor, gemini)."
			}
			i++
			opts.compatTools = append(opts.compatTools, rest[i])
		default:
			return opts, "Invalid compat sync options. Use wefto compat sync --help."
		}
	}
	if len(opts.compatTools) == 0 {
		return opts, "At least one --tool option is required."
	}
	return opts, ""
}

func runCompatSync(opts options) (map[string]any, string, *failure, int) {
	if _, err := workspace.ValidateCompatTools(opts.compatTools); err != nil {
		return nil, "", &failure{"usage_error", "Unknown compatibility tool. Supported tools: claude, copilot, cursor, gemini."}, 2
	}
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.SyncCompat(opts.compatTools, opts.dryRun)
	data := map[string]any{
		"tools":     res.Tools,
		"created":   res.Created,
		"preserved": res.Preserved,
		"conflicts": res.Conflicts,
		"dry_run":   res.DryRun,
	}
	var out strings.Builder
	verb := "Created"
	if res.DryRun {
		verb = "Would create"
	}
	for _, p := range res.Created {
		fmt.Fprintf(&out, "%s %s\n", verb, p)
	}
	for _, p := range res.Preserved {
		fmt.Fprintf(&out, "Preserved %s\n", p)
	}
	for _, p := range res.Conflicts {
		fmt.Fprintf(&out, "Conflict at %s\n", p)
	}
	if err != nil {
		f, exit := taskFailure(err)
		return data, out.String(), f, exit
	}
	return data, out.String(), nil, 0
}
