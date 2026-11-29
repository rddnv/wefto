# Technical architecture

The product is a platform-specific Go executable. Its core is a modular monolith operating on one workspace per invocation. The initial package layout may follow actual callers. These boundaries specify responsibility and import direction.

| Component | Owns | Depends on |
|---|---|---|
| CLI | Parse arguments, choose workspace, render diagnostics, map outcomes to exits | Application operations |
| Workspace and storage | Root discovery, schema decoding, manifest ownership, write coordination, recovery | Local filesystem and clock interfaces |
| Tasks and memory | State transitions, acceptance references, provenance, revision checks | Storage |
| Checkpoint and recovery | Inventory, snapshot comparison, discrepancy report | Tasks, filesystem, optional local Git reader |
| Context and handoff | Selection, budgeting, omission accounting, rendering | Read-only snapshots of tasks, files and recovery evidence |
| Verification and policy | Check selection, authorization, executed/skipped results, evidence freshness, protected-file diffs, and review persistence | Workspace, state writer, bounded process runner |
| Evaluation and release | Deterministic offline trial aggregation and reproducible `CGO_ENABLED=0` release packaging/verification | Public CLI and archive contracts |
| Parallel isolation | Inert detached Git worktree and non-Git directory scoping with human-reviewed reconciliation | Workspace, optional local Git runner |
| Adapters | Translate supported external specs and opt-in read-only MCP/ACP stdio JSON-RPC 2.0 sessions into core requests | Public application contracts |

Wire concrete dependencies at the CLI entry point. Storage never invokes an agent. Context selection consumes inert input. Adapters cannot directly rewrite canonical records. Keep network clients outside the offline path. Start with ordinary packages and functions and introduce an interface at an actual substitution or trust boundary.

## Observable operation flows

- **Initialize.** Resolve the explicit target, inventory existing paths, inspect inert stack markers, create an ownership plan, validate collisions, then apply under the workspace write protocol. Read-only discovery may precede authorization.
- **Checkpoint and resume.** Capture task revision and inventory under a consistent read, persist the snapshot, then compare with a new inventory on resume. Interleaved external changes can invalidate a snapshot. Report uncertainty.
- **Export.** Read current task and discrepancy report, select permitted excerpts, account for final rendered bytes and emit locally. The user chooses what to transfer.
- **Verify.** Resolve the selected checks, authorize executable content, fingerprint inputs, run with a timeout, compare post-run inputs and store bounded evidence. Inspection and execution are separate operations.
- **Update.** Compare supported schema and template versions against ownership baselines, preview, acquire the write lock, recheck baselines, retain originals and apply transactionally.

## Integration vocabulary

A **model** produces predictions. A **provider** supplies access to models or services. A **runtime** executes a model, potentially on the developer's machine. A **coding agent** uses a model and tools to perform work. An **editor** hosts the developer interface and may embed an agent. One product can fill several roles. Configuration names the capability in use. Runtime brand and account type do not determine workspace semantics.

| Level | Exchange | Availability |
|---|---|---|
| Manual | Developer copies reviewed, bounded Markdown into a browser or local chat | MVP |
| File | Agent reads AGENTS.md and linked workspace artifacts with file access granted by the host | MVP |
| CLI | Agent invokes the same commands and parses the versioned JSON result | MVP |
| Protocol | Optional MCP resources/tools for context or explicit operations, optional ACP client/agent sessions for editor integration | Advanced |
| Managed execution | User selects a runner, permissions, workspace and duration for a scoped agent run | Advanced |

GitHub Actions can invoke the CLI under the same exit and output contracts as local checks. Existing test tools remain authoritative for their checks. Spec Kit and OpenSpec adapters should reference their spec and change artifacts at source, detect availability, and report unsupported versions. Agent Skills discovery reads metadata first, activates instructions on demand, and treats bundled scripts as executable content subject to authorization. Recheck upstream protocol versions before implementing adapters. [Spec Kit](https://github.com/github/spec-kit), [OpenSpec](https://github.com/Fission-AI/OpenSpec), [Agent Skills](https://agentskills.io/), [MCP architecture](https://modelcontextprotocol.io/docs/learn/architecture), [ACP introduction](https://agentclientprotocol.com/overview/introduction)

See the [CLI](contracts/cli.md), [workspace](contracts/workspace.md), [continuity](contracts/continuity.md), and [security](security.md) contracts for externally observable behavior.
