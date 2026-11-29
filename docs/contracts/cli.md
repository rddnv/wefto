# CLI contract v1

Wefto currently implements help, version, initialization, status, task management, checkpoint, resume, context export, verify, doctor, policy evaluation, Agent Skills discovery/activation, memory consolidation preview and offline updates/migrations. The operations table lists additional commands with their implementation batches.

## Invocation and output

`wefto [--workspace DIR] [--json] COMMAND [OPTIONS]`. Global flags precede the command. In the foundation, `--help` and `--version` are terminal operations and must follow all global options. Only the separated `--workspace DIR` spelling is accepted. Duplicate options are rejected, and help and version are mutually exclusive. JSON error rendering applies once a valid `--json` has been parsed before the error. Unknown commands, including future operations in the table, return usage errors until implemented. The default directory is the current working directory. For existing workspaces, walk up to the nearest manifest and stop at the enclosing Git worktree root if present. An explicit directory selects that root exactly. For init, use the selected directory itself. Never silently initialize a missing workspace. Paths with spaces and Unicode are single argv elements. Unknown flags, repeated scalar flags, missing values, extra operands, and mutually exclusive forms are usage errors. The CLI never requires interactive input.

`wefto --help`, `wefto COMMAND --help`, and `wefto --version` succeed outside a workspace. Bare invocation shows help with exit 0. A development build reports `dev` when no release version was embedded. In JSON mode use command keys `help` or `version` and data fields `text` or `version`. Help lists implemented commands only. Unknown commands return exit 2.

Default output is English text. JSON mode emits one UTF-8 object and a trailing newline on stdout for success and handled errors. Keep diagnostics on stderr, with sensitive values removed. The envelope has integer `schema_version: 1`, normalized command name (empty if unrecognized), boolean `ok`, object or null `data`, and null or object `error` with string `code` and English `message`. Partial results such as check outcomes may accompany an error. Consumers ignore additive response fields. Changes in meaning require a new version.

| Exit | Stable error code | Meaning |
|---|---|---|
| 0 | — | Requested operation succeeded |
| 1 | operational_error | I/O failure, unavailable required capability or internal failure |
| 2 | usage_error | Invalid invocation or value |
| 3 | workspace_error | Missing workspace, invalid data or unsupported schema |
| 4 | conflict | Existing files, denied authority, competing writer, unsafe path or incompatible state transition |
| 5 | verification_incomplete | Selected checks have no complete passing result for this input |

Examples from the specified contract:

```console
$ wefto --json --version
{"schema_version":1,"command":"version","ok":true,"data":{"version":"dev"},"error":null}
$ wefto --json status
{"schema_version":1,"command":"status","ok":false,"data":null,"error":{"code":"workspace_error","message":"Workspace not found."}}
```

## Operations

In the table, fields after “returns” are keys inside `data`. Collections are arrays, paths are workspace-relative, timestamps are UTC RFC 3339, and absent optional scalar values use null. See [workspace records](workspace.md) and [continuity](continuity.md) for shared object types.

| Syntax and batch | Behavior and result |
|---|---|
| `init [--dry-run]` · 03 | Target must be an existing directory. Return `created`, `preserved`, `conflicts` (path arrays) and `dry_run` (boolean). Include `stack` as an array of {category, value, source}, with a marker path or the literal override as source. An empty array records an unknown stack. Preserve existing regular README and AGENTS files. Report missing navigation as advice. Incompatible reserved paths or an incomplete foreign .wefto cause exit 4 before writes. A valid initialized workspace yields an empty creation list. For dry-run, `created` lists planned creations. Dry-run returns the same plan and conflicts without mutation. Optional `advice` is an array of navigation suggestions. Reruns read existing configuration and report current detection, including overrides, without rewriting records. |
| `status` · 04, enriched in 05 and 07 | Read only. Return `active_task` (ID or null), `task_status` (string or null), `revision`, `git_available` (boolean), `drift` (path array, null before a comparable checkpoint), and `evidence_status` (current, stale, unknown or absent). Dirty files alone allow exit 0. |
| `task start --id ID --objective TEXT --acceptance REF` · 04 | Create and activate one task, validating a readable local acceptance reference. Reject duplicate IDs and a competing open active task. Return `task` and `revision`. |
| `task advance --step ID --next TEXT` or `task finish` · 04 | Advance appends a completed step and records the next action. Finish requires an active task, satisfied acceptance with attributable evidence and resolved blockers. Return `task` and `revision`. Reject an incompatible transition with exit 4. |
| `task block --reason TEXT` or `task unblock --next TEXT` · 04 | Block an in-progress task with a stated reason. Unblock a blocked task after reviewing all blockers, clear them and record the next action. Return `task` and `revision`. |
| `checkpoint [--next TEXT]` · 05 | Require an active task. Save its revision and inventory, optionally updating the next action in the same write. Return `checkpoint` and `revision`. Creates no Git commit. |
| `resume` · 05, enriched in 06 | Read current task and snapshot. Return `task`, `comparison` and `handoff` (Markdown string). Report a missing checkpoint as unknown comparison and give the task's next action. With no active task, return null task and an instruction to start one. |
| `context export [--budget-bytes N]` · 06 | Return the reviewed-by-user transfer candidate locally. Plain mode emits the Markdown packet. JSON mode returns `text`, `bytes`, `budget_bytes`, `omitted_count`. The byte budget covers the packet including its final newline. Positive integer override, default from config. Insufficient room for the minimum packet gives exit 2. Output goes to stdout. |
| `verify [--check ID]... [--allow-run]` · 07 | Default selection is all configured checks. Unknown ID gives exit 2. Require per-invocation authorization for external processes. Without it return exit 4 and the resolved plan in `data.plan` as records of check ID, resolved executable, argv, cwd and timeout_seconds; expose only fields safe to display locally. With it record every selected outcome including unavailable and timeout. Empty selection gives exit 5. Return `checks` (result array) and `evidence_status`. Persist results for the active task, required before execution. |
| `doctor` · 07 | Read-only diagnostics for workspace discovery, schemas, path safety, interrupted transactions, Git availability and missing optional tools. Return `findings` of {id, severity, message}, severity info/warning/error. Missing optional features are warnings. A diagnosed invalid workspace gives exit 3, a transaction conflict gives exit 4. |
| `update [--apply]` · 11 | Preview bundled template/schema changes offline. Return `changes` (path, action, reason), `conflicts` (path array), and `applied` (boolean). Apply only after ownership checks and validation under lock. Local edits or incomplete transactions give exit 4. A current workspace yields an empty plan. |

For init, stack findings are advisory. Detection inspects known marker names and selected package manifest fields without executing commands. It scans up to eight levels below the root and at most 4,096 directory entries. Hidden and common generated or dependency directories, links, nested repositories and nested Wefto workspaces are excluded. Workspace `.gitignore` files and a local `.git/info/exclude` are interpreted for common Git patterns such as directory rules, negation, wildcards and `**`. Detection skips a subtree if its local ignore rules cannot be safely read within bounds. Global Git configuration and external worktree pointers are outside this local scan. An override replaces the entire category, including suppressing it with an empty array.

Init can resume an interrupted creation when the journal matches an independently reconstructed baseline. An unfamiliar claim or divergent destination is a conflict. A missing directory or complete workspace records with an unsupported schema yield a workspace error.

Task and check IDs are case-sensitive ASCII letters, digits, hyphens, underscores or dots, 1–64 characters. Text operands must be nonblank. Successful reads leave state and Git index unchanged. A caller handles a conflict by inspecting the report and making an explicit local resolution. Commands do not reset, stash, deploy, push or upload.
