// Package cli implements the command line boundary without workspace access.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const helpText = `Wefto — Different agents. One continuous thread.

Usage:
  wefto [--workspace DIR] [--json] [--help | --version]

Options:
  --workspace DIR  Select a workspace for commands that use one.
  --json           Emit a versioned JSON result.
  --help           Show this help.
  --version        Show the build version.
`

type options struct {
	json    bool
	command string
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
		case "--json", "--workspace", "--help", "--version":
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

// Run renders one result and returns the process exit code. It performs no
// workspace discovery, configuration loading, or file mutation.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	opts, message := parse(args)
	r := result{SchemaVersion: 1, Command: opts.command, OK: message == ""}
	exit := 0
	var output string
	if message != "" {
		exit = 2
		r.Error = &failure{Code: "usage_error", Message: message}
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
	} else if message != "" {
		_, err = fmt.Fprintln(stderr, message)
	} else {
		_, err = io.WriteString(stdout, output)
	}
	if err != nil {
		fmt.Fprintln(stderr, "Unable to write command output.")
		return 1
	}
	return exit
}
