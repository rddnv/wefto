package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const statusHelpText = "Usage:\n  wefto [--workspace DIR] [--json] status\n\nShow read-only workspace status, active task, revision, and evidence freshness.\n"

func parseStatus(opts options, args []string) (options, string) {
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--help":
		opts.helpText = statusHelpText
	default:
		return opts, "Invalid status options. Use wefto status --help."
	}
	return opts, ""
}

func runStatus(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	st, err := w.Status()
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"active_task":     st.ActiveTask,
		"task_status":     st.TaskStatus,
		"revision":        st.Revision,
		"git_available":   st.GitAvailable,
		"drift":           st.Drift,
		"evidence_status": st.EvidenceStatus,
	}
	var out strings.Builder
	if st.ActiveTask != nil {
		status := ""
		if st.TaskStatus != nil {
			status = *st.TaskStatus
		}
		fmt.Fprintf(&out, "Active task: %s (%s)\n", *st.ActiveTask, status)
	} else {
		fmt.Fprintln(&out, "Active task: none")
	}
	fmt.Fprintf(&out, "Revision: %d\n", st.Revision)
	fmt.Fprintf(&out, "Git available: %t\n", st.GitAvailable)
	if st.Drift != nil {
		if len(st.Drift) == 0 {
			fmt.Fprintln(&out, "Drift: none")
		} else {
			fmt.Fprintf(&out, "Drift: %s\n", strings.Join(st.Drift, ", "))
		}
	}
	fmt.Fprintf(&out, "Evidence status: %s\n", st.EvidenceStatus)
	return data, out.String(), nil, 0
}

func discoverWorkspace(opts options) (*workspace.Workspace, error) {
	target := opts.workspace
	explicit := target != ""
	if !explicit {
		target = "."
	}
	return workspace.Discover(target, explicit)
}

func workspaceFailure(err error) (*failure, int) {
	switch {
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return &failure{"workspace_error", "Workspace not found."}, 3
	case errors.Is(err, workspace.ErrInvalid), errors.Is(err, workspace.ErrVersion):
		return &failure{"workspace_error", "Workspace records are invalid or use an unsupported version."}, 3
	case errors.Is(err, workspace.ErrRecovery), errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrUnsafePath), errors.Is(err, workspace.ErrUnknown):
		return &failure{"conflict", "Operation conflicts with workspace state, path safety, or an incomplete transaction."}, 4
	case errors.Is(err, workspace.ErrUnsupported):
		return &failure{"operational_error", "The filesystem does not support safe workspace writes."}, 1
	default:
		return &failure{"operational_error", "Unable to access or update the workspace."}, 1
	}
}
