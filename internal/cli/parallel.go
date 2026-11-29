package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/parallel"
)

const (
	parallelHelpText = `Usage:
  wefto [--workspace DIR] [--json] parallel assign --worker ID --task ID --own PATH... [--dir DIR]
  wefto [--workspace DIR] [--json] parallel list
  wefto [--workspace DIR] [--json] parallel reconcile --worker ID
  wefto [--workspace DIR] [--json] parallel cancel --worker ID

Provision, list, reconcile, and cancel explicitly scoped parallel work areas.
`
	parallelAssignHelp    = "Usage:\n  wefto [--workspace DIR] [--json] parallel assign --worker ID --task ID --own PATH... [--dir DIR]\n\nCreate an isolated Git worktree (or non-Git directory copy) for explicitly owned paths.\n"
	parallelListHelp      = "Usage:\n  wefto [--workspace DIR] [--json] parallel list\n\nList active parallel worker assignments persisted under .wefto/parallel/.\n"
	parallelReconcileHelp = "Usage:\n  wefto [--workspace DIR] [--json] parallel reconcile --worker ID\n\nInspect worker changes against base revision and parent files without auto-merging conflicts.\n"
	parallelCancelHelp    = "Usage:\n  wefto [--workspace DIR] [--json] parallel cancel --worker ID\n\nRemove an isolated worker worktree or directory while preserving parent files.\n"
)

type parallelOptions struct {
	workerID   string
	taskID     string
	dir        string
	ownedPaths []string
}

func parseParallel(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing parallel subcommand. Use wefto parallel --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid parallel options. Use wefto parallel --help."
		}
		opts.helpText = parallelHelpText
		return opts, ""
	}
	switch args[0] {
	case "assign":
		opts.command = "parallel assign"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = parallelAssignHelp
			return opts, ""
		}
		vals, multi, msg := parseFlagsWithExtras(rest, []string{"--worker", "--task"}, []string{"--dir"}, []string{"--own"})
		if msg != "" {
			return opts, msg
		}
		if len(multi["--own"]) == 0 {
			return opts, "At least one --own PATH is required."
		}
		opts.parallel = parallelOptions{
			workerID:   vals["--worker"],
			taskID:     vals["--task"],
			dir:        vals["--dir"],
			ownedPaths: multi["--own"],
		}
		return opts, ""
	case "list":
		opts.command = "parallel list"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = parallelListHelp
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid parallel list options. Use wefto parallel list --help."
		}
		return opts, ""
	case "reconcile":
		opts.command = "parallel reconcile"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = parallelReconcileHelp
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--worker"})
		if msg != "" {
			return opts, msg
		}
		opts.parallel = parallelOptions{workerID: vals["--worker"]}
		return opts, ""
	case "cancel":
		opts.command = "parallel cancel"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = parallelCancelHelp
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--worker"})
		if msg != "" {
			return opts, msg
		}
		opts.parallel = parallelOptions{workerID: vals["--worker"]}
		return opts, ""
	default:
		return opts, "Unknown parallel subcommand. Use wefto parallel --help."
	}
}

func runParallelAssign(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	a, err := parallel.Provision(w, opts.parallel.workerID, opts.parallel.taskID, opts.parallel.dir, opts.parallel.ownedPaths)
	if err != nil {
		f, exit := parallelFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"worker_id":          a.WorkerID,
		"task_id":            a.TaskID,
		"isolated_workspace": a.IsolatedWorkspace,
		"owned_paths":        a.OwnedPaths,
		"base_revision":      a.BaseRevision,
		"base_head":          a.BaseHead,
		"isolation_mode":     a.IsolationMode,
		"os_isolation":       a.OSIsolation,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Assigned worker %s (task=%s mode=%s base_rev=%d)\n", a.WorkerID, a.TaskID, a.IsolationMode, a.BaseRevision)
	fmt.Fprintf(&out, "Isolated workspace: %s\n", a.IsolatedWorkspace)
	fmt.Fprintf(&out, "Owned paths: %s\n", strings.Join(a.OwnedPaths, ", "))
	fmt.Fprintf(&out, "OS isolation notice: %s\n", a.OSIsolation)
	return data, out.String(), nil, 0
}

func runParallelList(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	list, err := parallel.ListAssignments(w)
	if err != nil {
		f, exit := parallelFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"assignments":  list,
		"os_isolation": parallel.IsolationNotice,
	}
	var out strings.Builder
	for _, a := range list {
		fmt.Fprintf(&out, "Worker %s (task=%s mode=%s base_rev=%d): %s [owns: %s]\n",
			a.WorkerID, a.TaskID, a.IsolationMode, a.BaseRevision, a.IsolatedWorkspace, strings.Join(a.OwnedPaths, ", "))
	}
	if len(list) == 0 {
		fmt.Fprintln(&out, "No active parallel worker assignments.")
	}
	return data, out.String(), nil, 0
}

func runParallelReconcile(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	rec, err := parallel.ReconcileByID(w, opts.parallel.workerID)
	data := map[string]any{
		"worker_id":         rec.WorkerID,
		"task_id":           rec.TaskID,
		"base_revision":     rec.BaseRevision,
		"parent_revision":   rec.ParentRevision,
		"accepted":          rec.Accepted,
		"conflicts":         rec.Conflicts,
		"requires_review":   rec.RequiresReview,
		"isolation_warning": rec.IsolationWarning,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Reconcile worker %s (task=%s base_rev=%d parent_rev=%d)\n", rec.WorkerID, rec.TaskID, rec.BaseRevision, rec.ParentRevision)
	for _, ch := range rec.Accepted {
		fmt.Fprintf(&out, "Accepted [%s] %s\n", ch.Action, ch.Path)
	}
	for _, c := range rec.Conflicts {
		fmt.Fprintf(&out, "Conflict %s: %s\n", c.Path, c.Reason)
	}
	if err != nil {
		f, exit := parallelFailure(err)
		if errors.Is(err, parallel.ErrNotFound) || errors.Is(err, parallel.ErrInvalidScope) {
			return nil, "", f, exit
		}
		return data, out.String(), f, exit
	}
	return data, out.String(), nil, 0
}

func runParallelCancel(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	a, err := parallel.CancelByID(w, opts.parallel.workerID)
	if err != nil {
		f, exit := parallelFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"worker_id":          a.WorkerID,
		"isolated_workspace": a.IsolatedWorkspace,
		"isolation_mode":     a.IsolationMode,
		"cancelled":          true,
	}
	return data, fmt.Sprintf("Cancelled worker %s and removed %s (%s)\n", a.WorkerID, a.IsolatedWorkspace, a.IsolationMode), nil, 0
}

func parallelFailure(err error) (*failure, int) {
	switch {
	case errors.Is(err, parallel.ErrInvalidScope), errors.Is(err, parallel.ErrNotFound):
		return &failure{"usage_error", err.Error()}, 2
	case errors.Is(err, parallel.ErrConflict), errors.Is(err, parallel.ErrStaleBase), errors.Is(err, parallel.ErrWorkerRecovery):
		return &failure{"conflict", err.Error()}, 4
	default:
		return workspaceFailure(err)
	}
}
