package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const taskHelpText = `Usage:
  wefto [--workspace DIR] [--json] task start --id ID --objective TEXT (--acceptance REF | --criteria TEXT) [--batch ID] [--ref REF]...
  wefto [--workspace DIR] [--json] task advance --step ID --next TEXT [--batch ID] [--ref REF]...
  wefto [--workspace DIR] [--json] task finish
  wefto [--workspace DIR] [--json] task block --reason TEXT
  wefto [--workspace DIR] [--json] task unblock --next TEXT
  wefto [--workspace DIR] [--json] task archive

Manage the active task lifecycle in revisioned workspace state.
`

const (
	taskStartHelp   = "Usage:\n  wefto [--workspace DIR] [--json] task start --id ID --objective TEXT (--acceptance REF | --criteria TEXT) [--batch ID] [--ref REF]...\n\nCreate and activate one task with a validated local acceptance reference.\n"
	taskAdvanceHelp = "Usage:\n  wefto [--workspace DIR] [--json] task advance --step ID --next TEXT [--batch ID] [--ref REF]...\n\nRecord a completed step and update the next action.\n"
	taskFinishHelp  = "Usage:\n  wefto [--workspace DIR] [--json] task finish\n\nComplete the active task after verifying acceptance, blockers, and attributable evidence.\n"
	taskBlockHelp   = "Usage:\n  wefto [--workspace DIR] [--json] task block --reason TEXT\n\nBlock the active in-progress task with a stated reason.\n"
	taskUnblockHelp = "Usage:\n  wefto [--workspace DIR] [--json] task unblock --next TEXT\n\nClear blockers on the active blocked task and record the next action.\n"
	taskArchiveHelp = "Usage:\n  wefto [--workspace DIR] [--json] task archive\n\nArchive completed, non-active tasks into .wefto/history/ to keep .wefto/state.json compact.\n"
)

type taskOptions struct {
	criteria   string
	subcommand string
	id         string
	objective  string
	acceptance string
	step       string
	next       string
	reason     string
	batch      *string
	refs       []string
}

func parseTask(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing task subcommand. Use wefto task --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid task options. Use wefto task --help."
		}
		opts.helpText = taskHelpText
		return opts, ""
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "start":
		opts.command = "task start"
		opts.task.subcommand = "start"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskStartHelp
			return opts, ""
		}
		vals, multi, msg := parseFlagsWithExtras(rest, []string{"--id", "--objective"}, []string{"--batch", "--acceptance", "--criteria"}, []string{"--ref"})
		if msg != "" {
			return opts, msg
		}
		opts.task.criteria = vals["--criteria"]
		if (opts.task.criteria == "") == (vals["--acceptance"] == "") {
			return opts, "Supply either --acceptance REF or --criteria TEXT."
		}
		opts.task.id = vals["--id"]
		opts.task.objective = vals["--objective"]
		opts.task.acceptance = vals["--acceptance"]
		if b, ok := vals["--batch"]; ok {
			opts.task.batch = &b
		}
		opts.task.refs = multi["--ref"]
		return opts, ""
	case "advance":
		opts.command = "task advance"
		opts.task.subcommand = "advance"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskAdvanceHelp
			return opts, ""
		}
		vals, multi, msg := parseFlagsWithExtras(rest, []string{"--step", "--next"}, []string{"--batch"}, []string{"--ref"})
		if msg != "" {
			return opts, msg
		}
		opts.task.step = vals["--step"]
		opts.task.next = vals["--next"]
		if b, ok := vals["--batch"]; ok {
			opts.task.batch = &b
		}
		opts.task.refs = multi["--ref"]
		return opts, ""
	case "finish":
		opts.command = "task finish"
		opts.task.subcommand = "finish"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskFinishHelp
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid task finish options. Use wefto task finish --help."
		}
		return opts, ""
	case "block":
		opts.command = "task block"
		opts.task.subcommand = "block"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskBlockHelp
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--reason"})
		if msg != "" {
			return opts, msg
		}
		opts.task.reason = vals["--reason"]
		return opts, ""
	case "unblock":
		opts.command = "task unblock"
		opts.task.subcommand = "unblock"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskUnblockHelp
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--next"})
		if msg != "" {
			return opts, msg
		}
		opts.task.next = vals["--next"]
		return opts, ""
	case "archive":
		opts.command = "task archive"
		opts.task.subcommand = "archive"
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = taskArchiveHelp
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid task archive options. Use wefto task archive --help."
		}
		return opts, ""
	default:
		return opts, "Unknown task subcommand. Use wefto task --help."
	}
}

func parseFlags(args []string, required []string) (map[string]string, string) {
	vals, _, msg := parseFlagsWithExtras(args, required, nil, nil)
	return vals, msg
}

func parseFlagsWithExtras(args []string, required []string, optional []string, repeatable []string) (map[string]string, map[string][]string, string) {
	singleAllowed := make(map[string]bool, len(required)+len(optional))
	for _, flag := range required {
		singleAllowed[flag] = true
	}
	for _, flag := range optional {
		singleAllowed[flag] = true
	}
	repeatAllowed := make(map[string]bool, len(repeatable))
	for _, flag := range repeatable {
		repeatAllowed[flag] = true
	}
	values := make(map[string]string, len(required)+len(optional))
	multi := make(map[string][]string, len(repeatable))
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if !singleAllowed[flag] && !repeatAllowed[flag] {
			return nil, nil, "Unknown option or extra operand."
		}
		if singleAllowed[flag] {
			if _, seen := values[flag]; seen {
				return nil, nil, "An option was repeated."
			}
		}
		if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
			return nil, nil, "An option is missing a nonblank value."
		}
		i++
		if repeatAllowed[flag] {
			multi[flag] = append(multi[flag], args[i])
		} else {
			values[flag] = args[i]
		}
	}
	for _, flag := range required {
		if _, ok := values[flag]; !ok {
			return nil, nil, "Missing required option."
		}
	}
	return values, multi, ""
}

func runTask(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	if opts.task.subcommand == "archive" {
		archived, rev, err := w.ArchiveCompletedTasks()
		if err != nil {
			f, exit := taskFailure(err)
			return nil, "", f, exit
		}
		data := map[string]any{
			"archived": archived,
			"revision": rev,
		}
		if len(archived) == 0 {
			return data, "No completed tasks to archive.\n", nil, 0
		}
		return data, fmt.Sprintf("Archived %d completed task(s) to .wefto/history/ at revision %d.\n", len(archived), rev), nil, 0
	}

	var (
		task     workspace.Task
		revision int
	)
	switch opts.task.subcommand {
	case "start":
		task, revision, err = w.StartTaskWithOptions(opts.task.id, opts.task.objective, opts.task.acceptance, workspace.TaskOptions{
			Criteria:   opts.task.criteria,
			Batch:      opts.task.batch,
			References: opts.task.refs,
		})
	case "advance":
		task, revision, err = w.AdvanceTaskWithOptions(opts.task.step, opts.task.next, workspace.TaskOptions{
			Batch:      opts.task.batch,
			References: opts.task.refs,
		})
	case "finish":
		task, revision, err = w.FinishTask()
	case "block":
		task, revision, err = w.BlockTask(opts.task.reason)
	case "unblock":
		task, revision, err = w.UnblockTask(opts.task.next)
	default:
		return nil, "", &failure{"usage_error", "Unknown task subcommand."}, 2
	}
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"task":     task,
		"revision": revision,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Task %s (%s) at revision %d\n", task.ID, task.Status, revision)
	if task.NextAction != "" {
		fmt.Fprintf(&out, "Next action: %s\n", task.NextAction)
	}
	return data, out.String(), nil, 0
}

func taskFailure(err error) (*failure, int) {
	switch {
	case errors.Is(err, workspace.ErrAcceptance):
		return &failure{"usage_error", "Acceptance reference is missing or unreadable."}, 2
	case errors.Is(err, workspace.ErrArgument):
		return &failure{"usage_error", "Invalid task argument value."}, 2
	case errors.Is(err, workspace.ErrAcceptanceModified):
		return &failure{"conflict", "Acceptance criteria changed since task start. Review the diff with wefto policy evaluate before finishing."}, 4
	case errors.Is(err, workspace.ErrUnsafePath):
		return &failure{"conflict", "Path is outside workspace boundaries or uses an unsafe link."}, 4
	default:
		return workspaceFailure(err)
	}
}
