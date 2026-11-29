package cli

import (
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/adapters"
)

const (
	adapterHelpText     = "Usage:\n  wefto [--workspace DIR] [--json] adapter list\n  wefto [--workspace DIR] [--json] adapter specs\n\nInspect optional adapter availability, permissions, and read-only spec artifact references.\n"
	adapterListHelpText = "Usage:\n  wefto [--workspace DIR] [--json] adapter list\n\nList optional adapters, protocol versions, permissions, and enabled status.\n"
	adapterSpecsHelp    = "Usage:\n  wefto [--workspace DIR] [--json] adapter specs\n\nList read-only Spec Kit and OpenSpec artifact references when those adapters are enabled.\n"
)

func parseAdapter(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing adapter subcommand. Use wefto adapter --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid adapter options. Use wefto adapter --help."
		}
		opts.helpText = adapterHelpText
		return opts, ""
	}
	switch args[0] {
	case "list":
		opts.command = "adapter list"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = adapterListHelpText
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid adapter list options. Use wefto adapter list --help."
		}
		return opts, ""
	case "specs":
		opts.command = "adapter specs"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = adapterSpecsHelp
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid adapter specs options. Use wefto adapter specs --help."
		}
		return opts, ""
	default:
		return opts, "Unknown adapter subcommand. Use wefto adapter --help."
	}
}

func runAdapterList(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	descs, err := adapters.Catalog(w)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	return map[string]any{"adapters": descs}, adapters.FormatCatalog(descs), nil, 0
}

func runAdapterSpecs(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	artifacts, err := adapters.DiscoverSpecArtifacts(w)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	var out strings.Builder
	for _, a := range artifacts {
		fmt.Fprintf(&out, "[%s] %s (%s)\n", a.Adapter, a.Path, a.Kind)
	}
	if len(artifacts) == 0 {
		fmt.Fprintln(&out, "No enabled spec artifacts discovered.")
	}
	return map[string]any{"artifacts": artifacts}, out.String(), nil, 0
}
