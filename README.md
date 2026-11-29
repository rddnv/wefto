# Wefto

**Different agents. One continuous thread.**

Wefto is a local-first development harness for carrying project knowledge and verifiable work between coding agents, editors, and sessions. A developer can leave a task half finished, inspect what changed, and give the next agent a bounded handoff grounded in repository files.

## Development setup

The CLI foundation supports help and version output. Build it with Go 1.24.3 or newer using `go build -o wefto ./cmd/wefto` (`wefto.exe` on Windows). Run `./wefto --help` or `./wefto --json --version`. Begin development at [AGENTS.md](AGENTS.md). Workspace commands are assigned to later batches.

Read the [product and engineering constitution](docs/product.md), [architecture](docs/architecture.md), or [batch roadmap](docs/roadmap.md) according to your task. The foundation check is documented in [verification](docs/verification.md).

Public open-source distribution is approved. Apache 2.0 awaits the owner's license decision in the [decision records](docs/decisions.md#adr-006).
