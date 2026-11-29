package cli

import (
	"errors"
	"io"

	"github.com/rddnv/wefto/internal/adapters"
)

const (
	mcpHelpText      = "Usage:\n  wefto [--workspace DIR] mcp serve\n\nRun the optional read-only MCP (2025-03-26) JSON-RPC 2.0 stdio server when \"mcp\" is enabled in .wefto/config.yaml.\n"
	mcpServeHelpText = "Usage:\n  wefto [--workspace DIR] mcp serve\n\nServe read-only MCP JSON-RPC 2.0 requests on stdin/stdout with diagnostics on stderr.\n"
	acpHelpText      = "Usage:\n  wefto [--workspace DIR] acp serve\n\nRun the optional read-only ACP (0.1) JSON-RPC 2.0 stdio server when \"acp\" is enabled in .wefto/config.yaml.\n"
	acpServeHelpText = "Usage:\n  wefto [--workspace DIR] acp serve\n\nServe read-only ACP JSON-RPC 2.0 requests on stdin/stdout with diagnostics on stderr.\n"
)

func parseMCP(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing mcp subcommand. Use wefto mcp --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid mcp options. Use wefto mcp --help."
		}
		opts.helpText = mcpHelpText
		return opts, ""
	}
	if args[0] != "serve" {
		return opts, "Unknown mcp subcommand. Use wefto mcp --help."
	}
	opts.command = "mcp serve"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = mcpServeHelpText
		return opts, ""
	}
	if len(rest) != 0 {
		return opts, "Invalid mcp serve options. Use wefto mcp serve --help."
	}
	return opts, ""
}

func parseACP(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing acp subcommand. Use wefto acp --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid acp options. Use wefto acp --help."
		}
		opts.helpText = acpHelpText
		return opts, ""
	}
	if args[0] != "serve" {
		return opts, "Unknown acp subcommand. Use wefto acp --help."
	}
	opts.command = "acp serve"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = acpServeHelpText
		return opts, ""
	}
	if len(rest) != 0 {
		return opts, "Invalid acp serve options. Use wefto acp serve --help."
	}
	return opts, ""
}

func runProtocolServe(opts options, stdin io.Reader, stdout, stderr io.Writer, version string) (*failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		return workspaceFailure(err)
	}
	defer w.Close()

	switch opts.command {
	case "mcp serve":
		err = adapters.ServeMCP(w, stdin, stdout, stderr, version)
	case "acp serve":
		err = adapters.ServeACP(w, stdin, stdout, stderr, version)
	default:
		return &failure{"usage_error", "Unknown protocol server command."}, 2
	}
	if err != nil {
		if errors.Is(err, adapters.ErrDisabled) {
			return &failure{"conflict", "Adapter is disabled in .wefto/config.yaml integrations."}, 4
		}
		return &failure{"operational_error", "Protocol stdio server terminated with an I/O error."}, 1
	}
	return nil, 0
}
