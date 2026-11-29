package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	checkpointHelpText = "Usage:\n  wefto [--workspace DIR] [--json] checkpoint [--next TEXT]\n\nSave a revisioned workspace checkpoint for the active task without creating a Git commit.\n"
	resumeHelpText     = "Usage:\n  wefto [--workspace DIR] [--json] resume\n\nInspect the active task and compare any saved checkpoint against the current workspace read-only.\n"
)

func parseCheckpoint(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
		return opts, ""
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = checkpointHelpText
		return opts, ""
	case len(args) == 2 && args[0] == "--next":
		if strings.TrimSpace(args[1]) == "" || strings.HasPrefix(args[1], "--") {
			return opts, "The next option requires a nonblank value."
		}
		val := args[1]
		opts.checkpointNext = &val
		return opts, ""
	default:
		return opts, "Invalid checkpoint options. Use wefto checkpoint --help."
	}
}

func parseResume(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
		return opts, ""
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = resumeHelpText
		return opts, ""
	default:
		return opts, "Invalid resume options. Use wefto resume --help."
	}
}

func runCheckpoint(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	cp, rev, err := w.SaveCheckpoint(opts.checkpointNext)
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"checkpoint": cp,
		"revision":   rev,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Saved checkpoint for %s at revision %d (%d entries)\n", cp.TaskID, rev, len(cp.Inventory))
	for _, lim := range cp.Limitations {
		fmt.Fprintf(&out, "Limitation: %s\n", lim)
	}
	return data, out.String(), nil, 0
}

func runResume(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.Resume()
	if err != nil {
		if errors.Is(err, workspace.ErrBudgetTooSmall) {
			return nil, "", &failure{"usage_error", "Byte budget is insufficient for the minimum continuity packet."}, 2
		}
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"task":       res.Task,
		"comparison": res.Comparison,
		"handoff":    res.Handoff,
	}
	return data, res.Handoff, nil, 0
}
