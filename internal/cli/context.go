package cli

import (
	"errors"
	"strconv"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	contextHelpText       = "Usage:\n  wefto [--workspace DIR] [--json] context export [--budget-bytes N]\n\nExport a deterministic, byte-budgeted Markdown handoff packet to stdout.\n"
	contextExportHelpText = "Usage:\n  wefto [--workspace DIR] [--json] context export [--budget-bytes N]\n\nBuild and emit a bounded Markdown continuity packet for offline handoff.\n"
)

func parseContext(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing context subcommand. Use wefto context --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid context options. Use wefto context --help."
		}
		opts.helpText = contextHelpText
		return opts, ""
	}
	if args[0] != "export" {
		return opts, "Unknown context subcommand. Use wefto context --help."
	}
	opts.command = "context export"
	rest := args[1:]
	switch {
	case len(rest) == 0:
		return opts, ""
	case len(rest) == 1 && rest[0] == "--help":
		opts.helpText = contextExportHelpText
		return opts, ""
	case len(rest) == 2 && rest[0] == "--budget-bytes":
		n, err := strconv.Atoi(rest[1])
		if err != nil || n <= 0 {
			return opts, "The budget-bytes option requires a positive integer."
		}
		opts.budgetBytes = &n
		return opts, ""
	default:
		return opts, "Invalid context export options. Use wefto context export --help."
	}
}

func runContextExport(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.ExportContext(opts.budgetBytes)
	if err != nil {
		if errors.Is(err, workspace.ErrBudgetTooSmall) || errors.Is(err, workspace.ErrArgument) {
			return nil, "", &failure{"usage_error", "Byte budget is insufficient for the minimum continuity packet."}, 2
		}
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"text":          res.Text,
		"bytes":         res.Bytes,
		"budget_bytes":  res.BudgetBytes,
		"omitted_count": res.OmittedCount,
	}
	return data, res.Text, nil, 0
}
