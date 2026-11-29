package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const updateHelpText = "Usage:\n  wefto [--workspace DIR] [--json] update [--apply]\n\nPreview bundled template and schema updates offline, or apply them safely with --apply.\n"

func parseUpdate(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
		return opts, ""
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = updateHelpText
		return opts, ""
	case len(args) == 1 && args[0] == "--apply":
		opts.applyUpdate = true
		return opts, ""
	default:
		return opts, "Invalid update options. Use wefto update --help."
	}
}

func runUpdate(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.Update(opts.applyUpdate)
	data := map[string]any{
		"changes":   res.Changes,
		"conflicts": res.Conflicts,
		"applied":   res.Applied,
	}
	var out strings.Builder
	for _, c := range res.Changes {
		fmt.Fprintf(&out, "%s %s: %s\n", c.Action, c.Path, c.Reason)
	}
	if len(res.Changes) == 0 && len(res.Conflicts) == 0 && err == nil {
		fmt.Fprintln(&out, "Workspace is up to date.")
	}
	for _, p := range res.Conflicts {
		fmt.Fprintf(&out, "Conflict at %s\n", p)
	}
	if err != nil {
		if errors.Is(err, workspace.ErrRolledBack) {
			return data, out.String(), &failure{"conflict", "Interrupted update was rolled back safely. Run update --apply again to retry."}, 4
		}
		f, exit := workspaceFailure(err)
		return data, out.String(), f, exit
	}
	return data, out.String(), nil, 0
}
