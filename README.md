# Wefto

**Different agents. One continuous thread.**

Wefto is a local-first development harness for carrying project knowledge and verifiable work between coding agents, editors, and sessions. A developer can leave a task half finished, inspect what changed, and give the next agent a bounded handoff grounded in repository files.

## Development setup

Build Wefto with Go 1.24.3 or newer using `go build -o wefto ./cmd/wefto` (`wefto.exe` on Windows). Preview adoption of an existing directory:

```sh
wefto --workspace /path/to/project init --dry-run
wefto --workspace /path/to/project init
```

Initialization preserves existing project instructions and README files, creates the missing baseline, and reports likely stack components. Omit `--workspace` to use the current directory. Use `wefto --json init --dry-run` for a machine-readable preview. Edit `stack_overrides` in the initialized project's config to replace detected values by category. Track active work with `wefto status`, `wefto task <start|advance|block|unblock|finish>`, `wefto checkpoint [--next TEXT]`, `wefto resume`, `wefto context export [--budget-bytes N]`, `wefto verify [--check ID]... [--allow-run]`, and `wefto doctor`. See the [CLI contract](docs/contracts/cli.md#operations).

Begin Wefto development at [AGENTS.md](AGENTS.md).

Read the [product and engineering constitution](docs/product.md), [architecture](docs/architecture.md), [batch roadmap](docs/roadmap.md), or [release guide](docs/release.md) according to your task. The foundation check is documented in [verification](docs/verification.md).

Public open-source distribution is approved. Apache 2.0 awaits the owner's license decision in the [decision records](docs/decisions.md#adr-006).
