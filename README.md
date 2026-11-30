# Wefto
<img width="1092" height="363" alt="Frame 225" src="https://github.com/user-attachments/assets/1e2da01f-2432-43e5-9109-32f06634983c" />

**Different agents. One continuous thread.**

Wefto is a local-first continuity layer for AI coding agents and IDEs. Hit a rate limit in one tool, switch models, or move from Zed to VS Code, Cursor, Claude Code, Codex, or Antigravity — and pick up right where you left off without re-explaining the task.

Everything lives in your repository (`.wefto/`). No cloud account, no chat-history bloat, and no overwriting your existing files.

## Quick start

### 1. Install

**Homebrew (macOS & Linux):**

```sh
brew install rddnv/tap/wefto
```

**Install script (macOS & Linux):**

```sh
curl -fsSL https://raw.githubusercontent.com/rddnv/wefto/main/install.sh | sh
```

**Install script (Windows PowerShell):**

```powershell
irm https://raw.githubusercontent.com/rddnv/wefto/main/install.ps1 | iex
```

**Go (1.24.3+):**

```sh
go install github.com/rddnv/wefto/cmd/wefto@latest
```

Or download a prebuilt archive from [GitHub Releases](https://github.com/rddnv/wefto/releases).

### 2. Initialize and connect your project

Inside your repository, run:

```sh
wefto init
wefto connect
```

Want to preview first without writing any files?

```sh
wefto init --dry-run
wefto connect --dry-run
```

- `wefto init` creates the `.wefto/` workspace and `AGENTS.md` (preserving any existing `README.md` or `AGENTS.md`).
- `wefto connect` automatically detects the IDEs and agents on your machine or in your repo (`claude`, `codex`, `zed`, `vscode`, `cursor`, `gemini`) and configures their native hooks or MCP server without touching unrelated settings.

### 3. Just work normally

You don't need to run Wefto commands manually during normal coding. Talk to your agent as usual — when you switch editors, models, or sessions, just say **"continue"** and the next agent reads your saved objective, next action, changed files, and durable project decisions automatically.

Wefto's generated `AGENTS.md` tells agents to save your goal before editing. If an edit slips through, Claude Code, Codex, and custom hosts using the generic edit hook can deliver a brief reminder. Editors connected through MCP can read saved context. Automatic reminders require the host to forward edit events and show the hook's response.

Run `wefto update --apply` with the updated binary to refresh an unmodified Wefto-generated `AGENTS.md`. If you maintain your own agent instructions, add the same before-edit rule there. Existing custom files are preserved.

## Supported tools

| Tool / IDE | How `wefto connect` integrates |
|---|---|
| **Claude Code** | Automatic `SessionStart`, `PostToolUse`, and `Stop` hooks (`.claude/settings.local.json`) |
| **Codex** | Automatic `SessionStart`, `PostToolUse`, and `Stop` hooks (`.codex/hooks.json`) |
| **Zed** | Local MCP context server for all Zed models (`.zed/settings.json`) |
| **VS Code / Copilot** | Local MCP server (`.vscode/mcp.json`) + `.github/copilot-instructions.md` pointer |
| **Cursor** | Local MCP server (`.cursor/mcp.json`) + `.cursor/rules/wefto.mdc` pointer |
| **Gemini CLI** | Local MCP server (`.gemini/settings.json`) + `GEMINI.md` importing `AGENTS.md` |
| **Antigravity & others** | Works out of the box via `AGENTS.md` (or use `wefto connect generic` for custom shell hooks) |

## Useful commands

```sh
wefto status                    # See active task, modified files, and verification freshness
wefto resume                    # Print the bounded handoff packet for the next session
wefto checkpoint --next "..."   # Save a manual checkpoint and next action
wefto doctor                    # Verify workspace health and connected tools
wefto disconnect                # Cleanly remove all Wefto connectors
```

For the full list of commands (tasks, verification, memory, skills, reviews, MCP/ACP servers, parallel worktrees, and releases), see the [CLI contract](docs/contracts/cli.md#operations).

## Token efficiency

Measured across 3 interrupted-session tasks on real open-source repositories (`go-chi/chi`, `ai/nanoid`, and `more-itertools`) using the same model and cold resume prompt (all setups passed 100% of hidden tests):

| Setup | Total tokens (Go + JS + Python) | Turns | Relative cost |
|---|---:|---:|---:|
| **Wefto** | **1.39M** | **42** | **1.00×** |
| **BMAD Method** (`bmad-agent-dev`) | 1.70M | 50 | 1.22× |
| **Baseline** (plain markdown note) | 1.72M | 54 | 1.24× |
| **OpenSpec** | 2.00M | 52 | 1.43× |
| **ECC** (language rules + skills) | 2.57M | 57 | 1.85× |
| **Superpowers** (core skills + TDD) | 2.70M | 59 | 1.94× |
| **Trellis** | 2.70M | 54 | 1.94× |

Because Wefto handles continuity in compiled Go (`wefto resume` and lifecycle hooks) rather than loading large prompt or skill libraries on every session, handoffs stay compact (~350–1,000 tokens). Optional `SKILL.md` playbooks remain supported with 1-line progressive disclosure when you want them.

## License

Wefto is licensed under the Apache License 2.0 ([LICENSE](LICENSE), approved in [ADR-006](docs/decisions.md#adr-006)).
