// Package cli implements the command line boundary.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const helpText = `Wefto — Different agents. One continuous thread.

Usage:
  wefto [--workspace DIR] [--json] [--help | --version]
  wefto [--workspace DIR] [--json] init [--dry-run] [--compat TOOL]...
  wefto [--workspace DIR] [--json] connect [--dry-run] [claude|codex|zed|vscode|cursor|gemini|generic]
  wefto [--workspace DIR] [--json] disconnect [claude|codex|zed|vscode|cursor|gemini|generic]
  wefto [--workspace DIR] [--json] compat sync --tool TOOL... [--dry-run]
  wefto [--workspace DIR] [--json] status
  wefto [--workspace DIR] [--json] task <start|advance|finish|block|unblock|archive> [OPTIONS]
  wefto [--workspace DIR] [--json] checkpoint [--next TEXT]
  wefto [--workspace DIR] [--json] resume
  wefto [--workspace DIR] [--json] context export [--budget-bytes N]
  wefto [--workspace DIR] [--json] verify [--check ID]... [--skip ID]... [--allow-run]
  wefto [--workspace DIR] [--json] doctor
  wefto [--workspace DIR] [--json] policy evaluate [--risk low|medium|high] [--allow-run]
  wefto [--workspace DIR] [--json] review <record|list> [OPTIONS]
  wefto [--workspace DIR] [--json] eval aggregate --input FILE [--threshold N]
  wefto [--workspace DIR] [--json] release <build|verify> [OPTIONS]
  wefto [--workspace DIR] [--json] skill <list|activate> [OPTIONS]
  wefto [--workspace DIR] [--json] memory <add|consolidate> [OPTIONS]
  wefto [--workspace DIR] [--json] update [--apply]
  wefto [--workspace DIR] [--json] adapter <list|specs>
  wefto [--workspace DIR] mcp serve
  wefto [--workspace DIR] acp serve
  wefto [--workspace DIR] [--json] parallel <assign|list|reconcile|cancel> [OPTIONS]

Options:
  --workspace DIR  Select a workspace directory.
  --json           Emit a versioned JSON result.
  --help           Show this help.
  --version        Show the build version.
`

type options struct {
	agent, token   string
	json           bool
	command        string
	workspace      string
	dryRun         bool
	helpText       string
	task           taskOptions
	checkpointNext *string
	budgetBytes    *int
	checkIDs       []string
	skipIDs        []string
	allowRun       bool
	riskOverride   *string
	skillName      string
	applyUpdate    bool
	applyMemory    bool
	memoryEntry    memoryAddOptions
	compatTools    []string
	review         reviewOptions
	eval           evalOptions
	release        releaseOptions
	parallel       parallelOptions
}

type result struct {
	SchemaVersion int            `json:"schema_version"`
	Command       string         `json:"command"`
	OK            bool           `json:"ok"`
	Data          map[string]any `json:"data"`
	Error         *failure       `json:"error"`
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func parse(args []string) (options, string) {
	var opts options
	seen := make(map[string]bool)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--json", "--workspace", "--help", "--version", "init", "compat", "status", "task", "checkpoint", "resume", "context", "verify", "doctor", "policy", "review", "eval", "release", "skill", "memory", "update", "adapter", "mcp", "acp", "parallel", "connect", "disconnect", "hook":
			if seen[arg] {
				return opts, "An option was repeated."
			}
			seen[arg] = true
		default:
			// Avoid echoing untrusted arguments or credential values in errors.
			return opts, "Unknown option, command, or extra operand."
		}
		if opts.command != "" {
			return opts, "Global options must precede help or version."
		}
		switch arg {
		case "--json":
			opts.json = true
		case "--workspace":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return opts, "The workspace option requires a directory value."
			}
			i++
			opts.workspace = args[i]
		case "connect", "disconnect", "hook":
			opts.command = arg
			return parseConnector(opts, args[i+1:])
		case "init":
			opts.command = "init"
			return parseInit(opts, args[i+1:])
		case "compat":
			opts.command = "compat"
			return parseCompat(opts, args[i+1:])
		case "status":
			opts.command = "status"
			return parseStatus(opts, args[i+1:])
		case "task":
			opts.command = "task"
			return parseTask(opts, args[i+1:])
		case "checkpoint":
			opts.command = "checkpoint"
			return parseCheckpoint(opts, args[i+1:])
		case "resume":
			opts.command = "resume"
			return parseResume(opts, args[i+1:])
		case "context":
			opts.command = "context"
			return parseContext(opts, args[i+1:])
		case "verify":
			opts.command = "verify"
			return parseVerify(opts, args[i+1:])
		case "doctor":
			opts.command = "doctor"
			return parseDoctor(opts, args[i+1:])
		case "policy":
			opts.command = "policy"
			return parsePolicy(opts, args[i+1:])
		case "review":
			opts.command = "review"
			return parseReview(opts, args[i+1:])
		case "eval":
			opts.command = "eval"
			return parseEval(opts, args[i+1:])
		case "release":
			opts.command = "release"
			return parseRelease(opts, args[i+1:])
		case "skill":
			opts.command = "skill"
			return parseSkill(opts, args[i+1:])
		case "memory":
			opts.command = "memory"
			return parseMemory(opts, args[i+1:])
		case "update":
			opts.command = "update"
			return parseUpdate(opts, args[i+1:])
		case "adapter":
			opts.command = "adapter"
			return parseAdapter(opts, args[i+1:])
		case "mcp":
			opts.command = "mcp"
			return parseMCP(opts, args[i+1:])
		case "acp":
			opts.command = "acp"
			return parseACP(opts, args[i+1:])
		case "parallel":
			opts.command = "parallel"
			return parseParallel(opts, args[i+1:])
		case "--help":
			opts.command = "help"
		case "--version":
			opts.command = "version"
		}
	}
	if opts.command == "" {
		opts.command = "help"
	}
	return opts, ""
}

// Run renders one result and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	return RunWithInput(args, os.Stdin, stdout, stderr, version)
}

// RunWithInput executes one CLI invocation with an explicit stdin stream.
func RunWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer, version string) int {
	opts, message := parse(args)
	if message == "" && opts.helpText == "" && (opts.command == "mcp serve" || opts.command == "acp serve") {
		fail, exit := runProtocolServe(opts, stdin, stdout, stderr, version)
		if fail == nil {
			return exit
		}
		if opts.json {
			_ = json.NewEncoder(stdout).Encode(result{
				SchemaVersion: 1,
				Command:       opts.command,
				OK:            false,
				Error:         fail,
			})
		} else {
			_, _ = fmt.Fprintln(stderr, fail.Message)
		}
		return exit
	}
	if message == "" && opts.command == "hook" && opts.helpText == "" {
		return runHook(opts, stdin, stdout, stderr)
	}
	r := result{SchemaVersion: 1, Command: opts.command, OK: message == ""}
	exit := 0
	var output string
	if message != "" {
		exit = 2
		r.Error = &failure{Code: "usage_error", Message: message}
	} else if opts.helpText != "" {
		r.Command = "help"
		r.Data = map[string]any{"text": opts.helpText}
		output = opts.helpText
	} else if opts.command == "connect" || opts.command == "disconnect" {
		r.Data, output, r.Error, exit = runConnection(opts)
		r.OK = r.Error == nil
	} else if opts.command == "init" {
		r.Data, output, r.Error, exit = runInit(opts)
		if r.Error == nil && !opts.dryRun && !opts.json {
			promptConnect(opts, stdin, stderr)
		}
		r.OK = r.Error == nil
	} else if opts.command == "compat sync" {
		r.Data, output, r.Error, exit = runCompatSync(opts)
		r.OK = r.Error == nil
	} else if opts.command == "status" {
		r.Data, output, r.Error, exit = runStatus(opts)
		r.OK = r.Error == nil
	} else if opts.command == "task" || strings.HasPrefix(opts.command, "task ") {
		r.Data, output, r.Error, exit = runTask(opts)
		r.OK = r.Error == nil
	} else if opts.command == "checkpoint" {
		r.Data, output, r.Error, exit = runCheckpoint(opts)
		r.OK = r.Error == nil
	} else if opts.command == "resume" {
		r.Data, output, r.Error, exit = runResume(opts)
		r.OK = r.Error == nil
	} else if opts.command == "context export" {
		r.Data, output, r.Error, exit = runContextExport(opts)
		r.OK = r.Error == nil
	} else if opts.command == "verify" {
		r.Data, output, r.Error, exit = runVerify(opts)
		r.OK = r.Error == nil
	} else if opts.command == "doctor" {
		r.Data, output, r.Error, exit = runDoctor(opts)
		r.OK = r.Error == nil
	} else if opts.command == "policy evaluate" {
		r.Data, output, r.Error, exit = runPolicyEvaluate(opts)
		r.OK = r.Error == nil
	} else if opts.command == "review record" {
		r.Data, output, r.Error, exit = runReviewRecord(opts)
		r.OK = r.Error == nil
	} else if opts.command == "review list" {
		r.Data, output, r.Error, exit = runReviewList(opts)
		r.OK = r.Error == nil
	} else if opts.command == "eval aggregate" {
		r.Data, output, r.Error, exit = runEvalAggregate(opts)
		r.OK = r.Error == nil
	} else if opts.command == "release build" {
		r.Data, output, r.Error, exit = runReleaseBuild(opts)
		r.OK = r.Error == nil
	} else if opts.command == "release verify" {
		r.Data, output, r.Error, exit = runReleaseVerify(opts)
		r.OK = r.Error == nil
	} else if opts.command == "skill list" {
		r.Data, output, r.Error, exit = runSkillList(opts)
		r.OK = r.Error == nil
	} else if opts.command == "skill activate" {
		r.Data, output, r.Error, exit = runSkillActivate(opts)
		r.OK = r.Error == nil
	} else if opts.command == "memory add" {
		r.Data, output, r.Error, exit = runMemoryAdd(opts)
		r.OK = r.Error == nil
	} else if opts.command == "memory consolidate" {
		r.Data, output, r.Error, exit = runMemoryConsolidate(opts)
		r.OK = r.Error == nil
	} else if opts.command == "update" {
		r.Data, output, r.Error, exit = runUpdate(opts)
		r.OK = r.Error == nil
	} else if opts.command == "adapter list" {
		r.Data, output, r.Error, exit = runAdapterList(opts)
		r.OK = r.Error == nil
	} else if opts.command == "adapter specs" {
		r.Data, output, r.Error, exit = runAdapterSpecs(opts)
		r.OK = r.Error == nil
	} else if opts.command == "parallel assign" {
		r.Data, output, r.Error, exit = runParallelAssign(opts)
		r.OK = r.Error == nil
	} else if opts.command == "parallel list" {
		r.Data, output, r.Error, exit = runParallelList(opts)
		r.OK = r.Error == nil
	} else if opts.command == "parallel reconcile" {
		r.Data, output, r.Error, exit = runParallelReconcile(opts)
		r.OK = r.Error == nil
	} else if opts.command == "parallel cancel" {
		r.Data, output, r.Error, exit = runParallelCancel(opts)
		r.OK = r.Error == nil
	} else if opts.command == "version" {
		r.Data = map[string]any{"version": version}
		output = "wefto " + version + "\n"
	} else {
		r.Data = map[string]any{"text": helpText}
		output = helpText
	}
	var err error
	if opts.json {
		err = json.NewEncoder(stdout).Encode(r)
	} else if r.Error != nil {
		if output != "" {
			_, err = io.WriteString(stdout, output)
		}
		_, diagnosticErr := fmt.Fprintln(stderr, r.Error.Message)
		if err == nil {
			err = diagnosticErr
		}
	} else {
		_, err = io.WriteString(stdout, output)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Unable to write command output.")
		return 1
	}
	return exit
}
