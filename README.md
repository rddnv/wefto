# Wefto
<img width="1092" height="363" alt="Frame 225" src="https://github.com/user-attachments/assets/1e2da01f-2432-43e5-9109-32f06634983c" />

Wefto is a local-first development harness for carrying project knowledge and verifiable work between coding agents, editors, and sessions. A developer can leave a task half finished, inspect what changed, and give the next agent a bounded handoff grounded in repository files.

## Development setup

Build Wefto (`github.com/rddnv/wefto`) with Go 1.24.3 or newer using `go build -o wefto ./cmd/wefto` (`wefto.exe` on Windows). Preview adoption of an existing directory:

```sh
wefto init
wefto connect
```

Preview initialization or auto-detection without writing files using `--dry-run`:

```sh
wefto --workspace /path/to/project init --dry-run
wefto --workspace /path/to/project connect --dry-run
```

Initialization preserves existing project instructions and README files, creates the six-file baseline (`AGENTS.md` already covers Antigravity and other file-reading agents), and reports likely stack components. Bare `wefto connect` automatically detects installed or workspace-configured tools (`claude`, `codex`, `zed`, `vscode`, `cursor`) and configures their native hooks or MCP servers without overwriting unrelated settings or custom instruction files (optional targeting: `wefto connect <target>`, `wefto connect generic`, or `wefto disconnect`). Omit `--workspace` to use the current directory. Use `wefto --json init --dry-run` for a machine-readable preview. Edit `stack_overrides` in the initialized project's config to replace detected values by category.

Core workflow commands include `connect [--dry-run] [claude|codex|zed|vscode|cursor|generic]`, `disconnect [claude|codex|zed|vscode|cursor|generic]`, `status`, `task <start|advance|block|unblock|finish>`, `checkpoint`, `resume`, `context export`, `verify [--check ID]... [--skip ID]... [--allow-run]`, `doctor`, `policy evaluate`, `review <record|list>`, `memory <add|consolidate>`, `skill <list|activate>`, `update [--apply]`, `eval aggregate`, `release <build|verify>`, `adapter <list|specs>`, optional `mcp serve` / `acp serve`, and optional `parallel <assign|list|reconcile|cancel>`. See the complete [CLI contract](docs/contracts/cli.md#operations).

Begin Wefto development at [AGENTS.md](AGENTS.md).

Read the [product and engineering constitution](docs/product.md), [architecture](docs/architecture.md), [batch roadmap](docs/roadmap.md), [offline benchmarks](docs/benchmarks/README.md), or [release guide](docs/release.md) according to your task. The foundation and self-hosted checks are documented in [verification](docs/verification.md).

Wefto is licensed under the Apache License 2.0 ([LICENSE](LICENSE), approved in [ADR-006](docs/decisions.md#adr-006)).
