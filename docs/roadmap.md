# Development roadmap

Batch numbers are stable assignment IDs. Sections own scope and acceptance. The [active state](../.wefto/state.json) owns progress. Select a batch after its dependencies meet their Definition of Done. The first usable offline workflow ends at Batch 08. Public release preparation also requires safe updates in Batch 11. Optional capabilities can proceed independently after their listed dependencies. Batches 16–23 extend this roadmap from the [final audit](audit-report.md) to close remaining requirement gaps without redesigning the offline core: Batches 16–20 and 23.b–23.c are mandatory for full v1 product and release readiness, Batches 21–22 and 23.a are optional extensions, and public module changes, signing, and release publication remain explicit owner actions.

## Rules for every batch

**Definition of Done.** Deliver the scoped artifacts through their normal entry points, satisfy the batch-specific acceptance criterion, run the named tests and applicable regression checks, and bind evidence to the tested inputs. Record remaining limitations. A required failed, unavailable, timed-out or skipped check keeps acceptance open. Application batches update the applicable contract and user documentation when behavior becomes available.

**Checkpoint and handoff.** At every lettered subtask and before stopping mid-step, record completed IDs, partial work, changed paths, test results, blockers and the first executable next action in state. Use the implemented checkpoint operation once accepted; until then inspect Git status/diffs and save a local checkpoint of intended changes when authorized. Reconcile differences at resumption. Each batch below adds specific handoff evidence.

**Model selection.** Capability and reasoning effort are recommendations for the assignment. A developer may switch models after any subtask. Refine advanced adapter and release details against tested earlier interfaces before implementation, recording decisions that affect contracts.

## Batch 00

**Engineering foundation.** Give a fresh engineer one authoritative entry point and recoverable progress before the executable exists.

- **Dependencies** — None.
- **Required context** — [product](product.md), [architecture](architecture.md), [cli](contracts/cli.md), [workspace](contracts/workspace.md), [continuity](contracts/continuity.md), [security](security.md), [verification](verification.md), [decisions](decisions.md). Requirements R01–R14.
- **Scope, deliverables and non-goals** — Deliver the six bootstrap files, canonical contracts, decision records, development-only validator and batch specifications. Defer all Go implementation.
- **Interface contracts** — The six bootstrap records are valid v1 instances. The development-only check reads the checkout and exits zero only on successful validation.
- **Edge cases and security** — Inspect the index before staging. An unborn HEAD and a proposed license must remain accurately represented.
- **Required tests** — Run the foundation check, staged whitespace check and a fresh-agent navigation walkthrough.
- **Acceptance and Definition of Done** — Every requirement has a canonical home, every batch has dependencies and a checkable outcome, and the local commit contains only intended files. Apply the shared completion rules above.
- **Checkpoint and handoff** — Report the final commit and evidence, outstanding owner decisions and Batch 01 entry point.
- **Recommended capability and reasoning effort** — High-capability architecture model, high effort.

Implementation steps in resumable order:

- `00.a` Bootstrap the checkout and record its starting condition.
- `00.b` Specify scope, architecture, decisions and public interfaces.
- `00.c` Write the security model, test strategy and roadmap.
- `00.d` Validate the foundation, record evidence and create the closing local commit.

## Batch 01

**Go CLI foundation.** Produce the smallest executable with stable human and machine interfaces.

- **Dependencies** — 00.
- **Required context** — [cli](contracts/cli.md), [architecture](architecture.md), [verification](verification.md). Requirements R01 R03 R04.
- **Scope, deliverables and non-goals** — Add the Go module, thin main and testable command dispatcher using the standard library. Implement global flags, help, version and errors. Defer workspace I/O and all product commands.
- **Interface contracts** — Global flag grammar, help/version JSON envelope, stdout/stderr separation and exits 0/2 in CLI v1.
- **Edge cases and security** — Cover spaces, Unicode, empty argv, unknown commands and repeated flags. Printing help must never load repository configuration.
- **Required tests** — T13 plus Go formatting, go test ./..., go vet ./..., go build ./...; record cross-builds separately from native runtime checks.
- **Acceptance and Definition of Done** — A fresh checkout builds wefto and its real process returns the documented output, exit and streams for every supported form. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record toolchain and module-path choice, exact build/test commands and the next unsupported operation.
- **Recommended capability and reasoning effort** — Efficient Go coding model, medium effort.

Implementation steps in resumable order:

- `01.a` Build the executable and render help and version outside a workspace.
- `01.b` Implement argument validation, JSON rendering, error mapping and stream separation.
- `01.c` Exercise the real executable and cross-compile for the three target operating systems.

## Batch 02

**Workspace storage.** Make workspace reads and writes recoverable on local filesystems.

- **Dependencies** — 01.
- **Required context** — [workspace](contracts/workspace.md), [security](security.md), [verification](verification.md). Requirements R04 R06 R13.
- **Scope, deliverables and non-goals** — Implement root discovery, strict configuration and JSON decoding, path containment, revision checks, locking, atomic single-file writes and multi-file transaction primitives. Defer user-facing initialization.
- **Interface contracts** — Root selection, schema v1 records, revision preconditions, atomic replacement and journal recovery in the workspace contract.
- **Edge cases and security** — Handle newer versions, duplicate keys, external changes, missing Git, Windows locks and linked ancestors. Preserve unrecognized bytes on refusal.
- **Required tests** — T03, T04 storage faults, T08 path suite, native lock/replace fixtures from T12.
- **Acceptance and Definition of Done** — Crash injection at each persistence boundary yields a valid prior/new state or an explicit recoverable conflict; two writers cannot silently lose an update. Apply the shared completion rules above.
- **Checkpoint and handoff** — List supported filesystem guarantees, failed injection positions and the last verified transaction case.
- **Recommended capability and reasoning effort** — High-capability systems model, high effort.

Implementation steps in resumable order:

- `02.a` Parse and validate version-one fixtures, including the bootstrap records.
- `02.b` Implement read-only discovery and bounded path resolution.
- `02.c` Implement serialized writes, journal replay and fault injection.

## Batch 03

**Initialization and adoption.** Initialize empty and existing directories with the six-file baseline.

- **Dependencies** — 02.
- **Required context** — [product](product.md), [workspace](contracts/workspace.md), [cli](contracts/cli.md), [security](security.md). Requirements R02 R05 R13.
- **Scope, deliverables and non-goals** — Implement init preview/apply, ownership capture, canonical English instruction templates, passive stack discovery and overrides. Defer external tool execution and template upgrades.
- **Interface contracts** — init and init --dry-run, six-file baseline and manifest ownership; detection emits category, value and marker path or override provenance.
- **Edge cases and security** — Test foreign .wefto, read-only files, mixed/unknown stacks, ignored paths, nested repositories and reruns. Never execute package scripts.
- **Required tests** — Initialization portions of T01, T02 and T08 (status follows in Batch 04); compare before/after user bytes, permissions and index.
- **Acceptance and Definition of Done** — Fresh init creates exactly six persistent files. Re-init is idempotent. A conflicting target produces a plan with no partial adoption. Apply the shared completion rules above.
- **Checkpoint and handoff** — Save fixture identities, ownership decisions and any unexplained differences in adoption output.
- **Recommended capability and reasoning effort** — Efficient Go coding model, medium effort.

Implementation steps in resumable order:

- `03.a` Build a deterministic inventory and collision plan.
- `03.b` Generate baseline content and adopt existing instructions and README safely.
- `03.c` Detect marker-based stacks and conventions, apply overrides and expose findings.

## Batch 04

**Memory and tasks.** Persist objectives, progress, decisions by reference and durable lessons.

- **Dependencies** — 03.
- **Required context** — [workspace](contracts/workspace.md), [continuity](contracts/continuity.md), [cli](contracts/cli.md). Requirements R06 R08 R09.
- **Scope, deliverables and non-goals** — Implement status, task start/advance/finish and memory entry conventions. Use manual, provenance-bearing Markdown edits initially. Keep one active progress record.
- **Interface contracts** — task start/advance/finish and status use task IDs, local acceptance references and revisioned state.
- **Edge cases and security** — Reject duplicate IDs, missing criteria, stale revisions and competing open tasks. Report blocked state accurately. Protect acceptance references.
- **Required tests** — T03 revision cases, T04 task portion; exercise create, advance, replay, block, resume and complete.
- **Acceptance and Definition of Done** — A fresh process reconstructs an unfinished task and a completed task retains its criteria and evidence. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record selected task, revision, unresolved transitions and provenance examples.
- **Recommended capability and reasoning effort** — High-capability state-management model, high effort.

Implementation steps in resumable order:

- `04.a` Implement lifecycle transitions and acceptance-reference validation.
- `04.b` Publish status and support safe repeated step recording.
- `04.c` Round-trip lessons and demonstrate manual evidence-backed completion.

## Batch 05

**Checkpoints and recovery.** Recover partial work and identify discrepancies without modifying user changes.

- **Dependencies** — 04.
- **Required context** — [continuity](contracts/continuity.md), [workspace](contracts/workspace.md), [security](security.md), [cli](contracts/cli.md). Requirements R08 R09 R13.
- **Scope, deliverables and non-goals** — Implement Git and limited non-Git inventories, checkpoint and read-only resume. Defer ranked context assembly.
- **Interface contracts** — checkpoint, resume and status share the inventory and comparison types; a Wefto checkpoint updates state only.
- **Edge cases and security** — Unborn/detached HEAD, deletion, rename, index-only edit, untracked file, unavailable Git, inaccessible path and concurrent edit. Disable executable Git helpers.
- **Required tests** — T04, T05 and T08; compare index, refs and working bytes before and after resume.
- **Acceptance and Definition of Done** — A second process identifies the saved next action and known drift, explicitly labels unknown coverage and leaves edits recoverable. Apply the shared completion rules above.
- **Checkpoint and handoff** — Save snapshot identity, fault-injection results and exact remaining drift cases.
- **Recommended capability and reasoning effort** — High-capability systems model, high effort.

Implementation steps in resumable order:

- `05.a` Capture staged and working identities and record coverage.
- `05.b` Persist checkpoints with revision checks.
- `05.c` Compare saved/current inventories and render a fresh recovery report.

## Batch 06

**Context and handoff.** Give another agent a bounded packet it can use offline.

- **Dependencies** — 05.
- **Required context** — [continuity](contracts/continuity.md), [cli](contracts/cli.md), [security](security.md). Requirements R03 R07 R09.
- **Scope, deliverables and non-goals** — Implement task-aware ranking, export and enriched resume from canonical state. Include decisions, known issues and verification references. Defer model-specific ranking.
- **Interface contracts** — context export and enriched resume share the continuity packet; JSON byte counts measure the Markdown payload.
- **Edge cases and security** — Budget below header minimum, Unicode boundaries, duplicate references, binary inputs, stale evidence and private text. Capture no conversations.
- **Required tests** — T06, T08 and software part of T10; golden packets with and without Git.
- **Acceptance and Definition of Done** — Same inputs and budget yield identical bytes, all required handoff categories appear or are referenced, and the packet fits the limit. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record pinned packet fixtures, exact byte counts, rejected candidates and remaining ranking work.
- **Recommended capability and reasoning effort** — High-capability context-engineering model, high effort.

Implementation steps in resumable order:

- `06.a` Implement approved candidate discovery, exclusion and ordering.
- `06.b` Render budgeted passages, source locations and omissions.
- `06.c` Exercise fresh-session handoff and manual browser-chat export locally.

## Batch 07

**Verification and diagnostics.** Execute user-authorized checks and associate outcomes with tested inputs.

- **Dependencies** — 03, 05.
- **Required context** — [cli](contracts/cli.md), [workspace](contracts/workspace.md), [security](security.md), [verification](verification.md). Requirements R11 R12.
- **Scope, deliverables and non-goals** — Implement verify, doctor and evidence-aware status. Integrate existing argv-based project tools. Hosted CI and managed agents remain optional.
- **Interface contracts** — verify and doctor produce structured outcomes/findings; status exposes freshness against actual input identities.
- **Edge cases and security** — Missing executable, zero checks, modified input during run, inherited secrets, hostile output and missing active task. No implicit shell.
- **Required tests** — T07, T08, T13; inject failures, partial suites, signal/timeout and dirty-tree changes.
- **Acceptance and Definition of Done** — All five outcomes and stale/unknown freshness are distinguishable; an incomplete selection returns exit 5. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record runner authority, selection, tested tree and failure or timeout transcripts with synthetic data only.
- **Recommended capability and reasoning effort** — High-capability process/security model, high effort.

Implementation steps in resumable order:

- `07.a` Implement diagnostics and resolve the exact check plan.
- `07.b` Run authorized commands with bounded output and explicit timeouts.
- `07.c` Persist attributable evidence and compute freshness on reread.

## Batch 08

**Offline MVP acceptance.** Prove the complete first usable development journey on supported platforms.

- **Dependencies** — 06, 07.
- **Required context** — [product](product.md), [cli](contracts/cli.md), [security](security.md), [verification](verification.md). Requirements R01–R14.
- **Scope, deliverables and non-goals** — Integrate initialization, tasks, checkpoint, resume, export, checks and diagnostics. Run native fixtures and start using accepted commands on Wefto itself. Defer advanced integrations.
- **Interface contracts** — Exercise all MVP commands via the built executable with text and JSON callers and no external account.
- **Edge cases and security** — Empty PATH, disabled network, read-only paths, nested workspaces and partial state; preserve private or uncommitted changes.
- **Required tests** — T01–T08, T10, T12, T13 on applicable platforms; retain native tool versions and command outcomes.
- **Acceptance and Definition of Done** — Offline journey succeeds on macOS, Linux and Windows; unavailable native runs remain open release gates. Apply the shared completion rules above.
- **Checkpoint and handoff** — Name each platform artifact and open failure. Record which manual bootstrap operations the CLI now supports.
- **Recommended capability and reasoning effort** — High-capability integration/review model, high effort.

Implementation steps in resumable order:

- `08.a` Build deterministic fresh/existing/unknown-stack scenarios.
- `08.b` Interrupt and switch clients offline using only recorded artifacts.
- `08.c` Run native platform matrix and document limitations and self-hosted commands.

## Batch 09

**Policies and adaptive workflows.** Scale engineering process to change risk and surface real policy violations.

- **Dependencies** — 08.
- **Required context** — [product](product.md), [architecture](architecture.md), [security](security.md), [verification](verification.md). Requirements R10 R11 R12.
- **Scope, deliverables and non-goals** — Classify change risk with user override, distinguish prose guidance from executable rules, and request a spec/review for protected changes. Defer autonomous policy relaxation.
- **Interface contracts** — Rules report ID, source, enforcement mode and applicable evidence. Reuse the check runner and evidence outcome vocabulary.
- **Edge cases and security** — Missing rule tool, conflicting policies, edited criteria and false positives. Preserve original criteria and surface changes.
- **Required tests** — T11, T07; small documentation change and protected migration fixtures.
- **Acceptance and Definition of Done** — A small change needs only relevant checks. A protected change surfaces criteria, rule diff, evidence and owner decision. Apply the shared completion rules above.
- **Checkpoint and handoff** — Save rule IDs, fixtures and remaining owner decisions.
- **Recommended capability and reasoning effort** — High-capability architecture/review model, high effort.

Implementation steps in resumable order:

- `09.a` Map risk factors to minimum evidence and review.
- `09.b` Connect authorized rules through the check runner.
- `09.c` Demonstrate small and high-risk workflows with review history.

## Batch 10

**Skills and memory consolidation.** Load relevant standard skills and keep memory accurate as it grows.

- **Dependencies** — 06, 09.
- **Required context** — [continuity](contracts/continuity.md), [workspace](contracts/workspace.md), [security](security.md), [architecture](architecture.md). Requirements R05 R06 R12.
- **Scope, deliverables and non-goals** — Discover Agent Skills metadata, load selected instructions on demand, and propose traceable memory consolidations. Defer automatic script execution.
- **Interface contracts** — Discover standard SKILL.md metadata; reference the original skill directory. Consolidation previews identify old/new claims and their provenance.
- **Edge cases and security** — Duplicate skill names, malformed metadata, symlinks, conflicting lessons and bundled scripts. Treat all content as untrusted.
- **Required tests** — T06, T08; standard skill fixtures and before/after provenance checks.
- **Acceptance and Definition of Done** — Discovery stays within budget; a selected skill is traceable and an accepted consolidation preserves sources and protected decisions. Apply the shared completion rules above.
- **Checkpoint and handoff** — Save discovery/activation fixtures and consolidation proposals awaiting review.
- **Recommended capability and reasoning effort** — Efficient coding model with targeted security review, medium effort.

Implementation steps in resumable order:

- `10.a` Discover and validate skill metadata.
- `10.b` Activate only selected instructions and references.
- `10.c` Preview deduplication, supersession and provenance-preserving edits.

## Batch 11

**Updates and migrations.** Safely evolve older workspaces and installed templates.

- **Dependencies** — 02, 08.
- **Required context** — [workspace](contracts/workspace.md), [cli](contracts/cli.md), [security](security.md), [verification](verification.md). Requirements R13 R14.
- **Scope, deliverables and non-goals** — Implement bundled update preview/apply, forward migration from supported versions, ownership conflict reports and reversible journals. Defer network-based update retrieval.
- **Interface contracts** — update previews changes by default; --apply rechecks ownership and records migration recovery data.
- **Edge cases and security** — Mixed schema versions, user-modified baselines, insufficient space, unknown journals, read-only destinations and overlapping writers.
- **Required tests** — T03, T04, T08, T09 and native T12 lock/rename fixtures.
- **Acceptance and Definition of Done** — Supported inputs migrate with preserved user data. Unknown/conflicting versions stay recoverable and preview accurately describes writes. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record migration matrix, last crash point verified and retained recovery instructions.
- **Recommended capability and reasoning effort** — High-capability migration/data-integrity model, high effort.

Implementation steps in resumable order:

- `11.a` Pin older and current golden workspaces.
- `11.b` Implement version steps and managed-template comparison.
- `11.c` Interrupt every step, resume or roll back, and verify idempotence.

## Batch 12

**Optional integrations.** Extend the working core through opt-in capabilities.

- **Dependencies** — 08, 09.
- **Required context** — [architecture](architecture.md), [cli](contracts/cli.md), [continuity](contracts/continuity.md), [security](security.md). Requirements R03 R04 R05 R10.
- **Scope, deliverables and non-goals** — Reference Spec Kit and OpenSpec artifacts, support local runtimes and custom CLI agents, and implement MCP and ACP at separate boundaries. Evaluate CI invocation and managed execution with explicit limits.
- **Interface contracts** — Adapters declare role, versions, required capabilities and permissions; exchange existing spec references or versioned core requests.
- **Edge cases and security** — Absent tools, expired credentials, version mismatch, unsupported capabilities, disconnection and canceled runs. Disable new authority by default.
- **Required tests** — Offline MVP with every adapter disabled; one conformance fixture per enabled capability and denial path.
- **Acceptance and Definition of Done** — Each advertised integration has a documented role, permissions and successful contract test. Missing adapters degrade independently. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record tested upstream versions, feature matrix, authorization boundaries and unqualified capabilities.
- **Recommended capability and reasoning effort** — High-capability integration/security model, high effort.

Implementation steps in resumable order:

- `12.a` Implement spec artifact discovery with no upstream file mutation.
- `12.b` Exercise a local coding agent and constrained model packet through manual/CLI adapters.
- `12.c` Pin protocol versions and verify independent MCP and ACP peers.
- `12.d` Qualify optional runner permissions and GitHub Actions command invocation.

## Batch 13

**Evaluation and benchmarking.** Assess continuation, cost and reliability against reproducible baselines.

- **Dependencies** — 08, 09.
- **Required context** — [product](product.md), [verification](verification.md), [continuity](contracts/continuity.md). Requirements R10 R11 R14.
- **Scope, deliverables and non-goals** — Implement optional independent human/agent review and empirical evaluation tooling around the documented methodology. Defer mandatory paid services or performance targets.
- **Interface contracts** — Review inputs are the original criteria, code snapshot and check evidence. Results identify reviewer, findings, evidence and limitations.
- **Edge cases and security** — Incomplete trials, evaluator disagreement, leaked answers, different budgets and unavailable models. Use synthetic or authorized data.
- **Required tests** — Repeat fixed scoring fixtures; verify denominators, missing-data handling and reproducibility of deterministic portions.
- **Acceptance and Definition of Done** — A reviewer can reproduce the scoring from raw records and distinguish software outcomes from agent-performance observations. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record fixture versions, completed trials, missing data and reviewer disagreements.
- **Recommended capability and reasoning effort** — High-capability independent evaluation model or human reviewer, high effort.

Implementation steps in resumable order:

- `13.a` Pin fixtures, baselines, scoring rubric and study conditions.
- `13.b` Collect consented repeated trials and independent evidence review.
- `13.c` Publish local aggregate results with limitations.

## Batch 14

**Optional isolated parallel development.** Allow explicitly scoped parallel work while preserving canonical state.

- **Dependencies** — 05, 09, 11.
- **Required context** — [workspace](contracts/workspace.md), [continuity](contracts/continuity.md), [security](security.md), [verification](verification.md). Requirements R08 R10 R13.
- **Scope, deliverables and non-goals** — Use isolated worktrees or equivalent checked separation for files, single-writer coordination and human-reviewed reconciliation. Document actual OS isolation. Defer automatic merges of conflicting work.
- **Interface contracts** — Parallel assignments reference task ID, isolated workspace and base revision. Reconciliation returns accepted changes or explicit conflicts.
- **Edge cases and security** — Shared Git refs, dirty parent checkout, crashed worker, stale merge base and cross-task secrets. Worktrees alone do not sandbox processes.
- **Required tests** — Concurrent workers, injected crash, overlapping edits and conflict replay; rerun T04/T05/T08.
- **Acceptance and Definition of Done** — Neither worker can silently replace the other's progress through Wefto. Parent changes survive cancellation and reconciliation. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record base revisions, worker state, unresolved conflicts and cleanup ownership.
- **Recommended capability and reasoning effort** — High-capability concurrency/security model, high effort.

Implementation steps in resumable order:

- `14.a` Declare task ownership and base revision.
- `14.b` Create isolated work areas with separate state/locks.
- `14.c` Reconcile findings and require explicit conflict resolution.

## Batch 15

**Distribution and release.** Prepare reproducible native distributions and an authorized release.

- **Dependencies** — 08, 11.
- **Required context** — [product](product.md), [decisions](decisions.md), [security](security.md), [verification](verification.md). Requirements R01 R13 R14.
- **Scope, deliverables and non-goals** — Build versioned binaries, document install/upgrade/uninstall, produce checksums and release evidence. Public publishing and license approval are separate owner actions.
- **Interface contracts** — Binary name and CLI v1 behavior are stable across release archives. The release manifest identifies version, target and artifact digest.
- **Edge cases and security** — Unsigned or corrupt download, unsupported OS/architecture, upgrade from older schema and unavailable runner. Keep signing credentials private.
- **Required tests** — T09, T12, T13 on release artifacts; validate checksums and clean-machine install/uninstall.
- **Acceptance and Definition of Done** — Each claimed target has native evidence. Public release requires explicit license and publication approval; optional later batches are not release dependencies. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record artifact digests, platform evidence, license status and authorized release actions.
- **Recommended capability and reasoning effort** — Efficient release engineering model with critical human review, medium effort.

Implementation steps in resumable order:

- `15.a` Pin toolchain, dependency provenance and target architecture matrix.
- `15.b` Build clean artifacts and smoke-test installs and migrations on native targets.
- `15.c` Review licensing, release notes, checksums and distribution authorization.

## Batch 16

**Acceptance integrity and verification freshness.** *(Mandatory product completion.)* Protect task acceptance criteria from silent weakening and close verification staleness gaps for new files, Git index edits, and skipped checks.

- **Dependencies** — 07, 09.
- **Required context** — [product](product.md), [workspace](contracts/workspace.md), [cli](contracts/cli.md), [security](security.md), [verification](verification.md), [audit](audit-report.md). Requirements R11 R12.
- **Scope, deliverables and non-goals** — Pin the acceptance file's SHA-256 on `task start` (backward-compatible additive field), refuse `task finish` if acceptance criteria changed without reviewed re-acknowledgment, render an actual unified diff of changed protected/criteria files in `policy evaluate`, detect newly added eligible files and Git index-only modifications in `EvidenceStatus`, and support explicit `--skip ID` recording in `verify`. Keep `.wefto/policies.yaml` optional and defer autonomous policy relaxation.
- **Interface contracts** — Additive optional `acceptance_sha256` on task records; `verify [--check ID]... [--skip ID]... [--allow-run]` records `skipped` outcomes explicitly and returns exit 5; `policy evaluate` returns structured `diffs` for altered protected files; `status` reports `stale` when eligible workspace membership or Git index identity changes after a passing check.
- **Edge cases and security** — Symlinked or deleted acceptance files, index-only staged edits with unchanged worktree bytes, newly created untracked/tracked source files after a passing run, ignored or sensitive files (must not cause false staleness or leak into diffs), and backward compatibility with existing v1 `state.json` lacking `acceptance_sha256`.
- **Required tests** — T07, T11, T13 via unit and compiled-executable CLI tests covering acceptance modification before `task finish`, unified criteria diff rendering, new-file and index-only staleness, explicit `--skip` exit 5, and v1 state backward compatibility.
- **Acceptance and Definition of Done** — Editing acceptance criteria after `task start` blocks `task finish` with exit 4 and appears as an actual diff in `policy evaluate`; creating a new eligible file or staging an index-only change flips `evidence_status` to `stale`; all five outcomes are reachable via the `wefto` CLI. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record additive schema details, exact staleness rules, and diff redaction tests.
- **Recommended capability and reasoning effort** — High-capability state/security model, high effort.

Implementation steps in resumable order:

- `16.a` Pin acceptance-reference digests on task start and enforce integrity on task finish.
- `16.b` Add protected-file unified diffs to policy evaluation and optional policy gating.
- `16.c` Detect membership additions and Git index-only changes in evidence freshness and add explicit skipped-check CLI recording.

## Batch 17

**Cross-agent compatibility pointers.** *(Mandatory product completion.)* Generate concise, ownership-tracked compatibility pointers only for tools that explicitly require them, while preserving the six-file default baseline.

- **Dependencies** — 03, 11.
- **Required context** — [product](product.md), [workspace](contracts/workspace.md), [cli](contracts/cli.md), [security](security.md), [audit](audit-report.md). Requirements R05 R13.
- **Scope, deliverables and non-goals** — Implement opt-in pointer generation (`wefto compat sync --tool TOOL... [--dry-run]` and optional `init --compat TOOL...`) for concrete tool entry points (such as `CLAUDE.md`, `.github/copilot-instructions.md`, `.cursor/rules/wefto.mdc`) that reference canonical `AGENTS.md` and `.wefto/` without duplicating prose. Register generated pointers as `managed` in `manifest.json` so `update [--apply]` maintains clean pointers and preserves user-edited or pre-existing files as `project`-owned. Never generate pointers by default.
- **Interface contracts** — `compat sync [--tool NAME]... [--dry-run]` returns `created`, `preserved`, `conflicts`, and `dry_run` using the CLI v1 envelope and exits 0/2/3/4; generated files are short English pointers tracked in `manifest.json`.
- **Edge cases and security** — Pre-existing custom tool files (preserved byte-for-byte with `project` ownership), read-only files, linked parent directories or symlinked targets (refused with exit 4), unknown tool names (exit 2), and default `init` creating strictly six files with zero pointers.
- **Required tests** — T01, T02, T08, T09 via workspace and compiled-executable CLI tests verifying default 6-file `init`, opt-in pointer creation, pre-existing preservation, symlink refusal, and `update [--apply]` conflict/upgrade behavior on managed pointers.
- **Acceptance and Definition of Done** — Default `init` remains strictly six files; opt-in compatibility pointers point to `AGENTS.md` without duplicating instructions, are tracked in `manifest.json`, and interoperate safely with `update` and `doctor`. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record supported compatibility target IDs, exact pointer templates, and manifest ownership behavior.
- **Recommended capability and reasoning effort** — Efficient Go coding model, medium effort.

Implementation steps in resumable order:

- `17.a` Define opt-in compatibility target templates and safe ownership planning.
- `17.b` Implement `compat sync` and `init --compat` CLI wiring with manifest tracking.
- `17.c` Integrate managed pointers with `update [--apply]` and verify edge cases end-to-end.

## Batch 18

**Persistent memory authoring and progressive skill context.** *(Mandatory product completion.)* Provide atomic CLI memory authoring, reviewed consolidation apply, task reference management, and budgeted skill discovery inside handoff packets.

- **Dependencies** — 04, 06, 10.
- **Required context** — [product](product.md), [workspace](contracts/workspace.md), [continuity](contracts/continuity.md), [cli](contracts/cli.md), [security](security.md), [audit](audit-report.md). Requirements R05 R06 R07.
- **Scope, deliverables and non-goals** — Add `wefto memory add` (validated classification, topic, claim, source, review trigger written atomically under workspace lock), `wefto memory consolidate --apply` (applies only reviewed non-conflicting deduplications and supersessions while preserving every source and leaving conflicts untouched), repeatable `--ref REF` and optional `--batch ID` flags on `task start`/`task advance`, and a compact budgeted Agent Skills metadata index inside `context export` and `resume` packets. Defer automatic skill script execution and semantic memory search.
- **Interface contracts** — `memory add --class KIND --topic TEXT --claim TEXT --source REF --review TEXT` returns the formatted entry; `memory consolidate [--apply]` defaults to read-only preview and requires `--apply` to mutate `.wefto/memory.md` atomically; `context export` and `resume` include discovered valid skill names, descriptions, and paths only within the requested byte budget.
- **Edge cases and security** — Preserving arbitrary manual Markdown prose around structured bullets in `.wefto/memory.md`, concurrent writers, missing provenance/review trigger (exit 2), unresolved conflicts during `--apply` (left intact and reported), symlinked or malformed `SKILL.md` excluded from packets, secret filtering, and strict UTF-8 byte-budget enforcement.
- **Required tests** — T03, T06, T08 via workspace and compiled-executable CLI tests verifying atomic `memory add`, `memory consolidate --apply` before/after provenance and conflict preservation, task `--ref` persistence, and deterministic budgeted packets with and without workspace skills.
- **Acceptance and Definition of Done** — Users and agents can author durable lessons, apply safe memory consolidations without losing provenance or manual prose, attach task references via CLI, and receive compact progressive skill metadata inside bounded handoff packets. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record CLI grammar additions, sample consolidation diffs, and byte-budget impact on pinned packets.
- **Recommended capability and reasoning effort** — High-capability state/context model, high effort.

Implementation steps in resumable order:

- `18.a` Implement atomic `memory add` and reviewed `memory consolidate --apply` preserving prose and provenance.
- `18.b` Add repeatable `--ref` and optional `--batch` flags to task commands.
- `18.c` Surface budgeted progressive skill metadata in `context export` and `resume` and test end-to-end.

## Batch 19

**Full self-hosting on Wefto.** *(Mandatory product completion.)* Operate Wefto's own repository workflow through accepted Wefto commands instead of manual-only bootstrap workarounds.

- **Dependencies** — 16, 18.
- **Required context** — [AGENTS](../AGENTS.md), [workspace](contracts/workspace.md), [cli](contracts/cli.md), [verification](verification.md), [audit](audit-report.md). Requirements R04 R06 R11 R13.
- **Scope, deliverables and non-goals** — Configure Wefto's own `.wefto/config.yaml` with real argv-based checks (`gofmt`, `go vet`, `go test`, foundation validator) and `.wefto/policies.yaml` for protected repository files, update `tools/check-foundation.rb` to validate live v1 persisted `checkpoint` objects (lifting the pre-Batch-05 `checkpoint.nil?` rule), and exercise `status`, `task`, `checkpoint`, `resume`, `context export`, `verify --allow-run`, `policy evaluate`, and `doctor` directly on this checkout. Request explicit owner approval before altering any protected rule in `AGENTS.md`.
- **Interface contracts** — Existing CLI v1 and workspace v1 contracts; no schema version bump required.
- **Edge cases and security** — Preserving existing Git history and dirty worktree edits, ensuring configured repository checks respect offline/stripped-env constraints (`GOTOOLCHAIN=local`, `GOPROXY=off` where needed without leaking secrets), and keeping `tools/check-foundation.rb` and `wefto doctor` in full agreement.
- **Required tests** — Self-hosted end-to-end regression suite plus executing real `wefto doctor`, `wefto status`, `wefto checkpoint`, `wefto resume`, `wefto context export`, `wefto verify --allow-run`, and `ruby tools/check-foundation.rb` against this repository checkout.
- **Acceptance and Definition of Done** — Wefto tracks an active task, persisted checkpoint, attributed `verify --allow-run` evidence, and budgeted handoff on its own checkout while `wefto doctor` and `ruby tools/check-foundation.rb` both exit 0. Apply the shared completion rules above.
- **Checkpoint and handoff** — Document adopted self-hosted commands, configured check IDs, and any remaining manual bootstrap steps.
- **Recommended capability and reasoning effort** — High-capability integration/systems model, high effort.

Implementation steps in resumable order:

- `19.a` Configure repository `.wefto/config.yaml` checks and `.wefto/policies.yaml` protected rules.
- `19.b` Update `tools/check-foundation.rb` to validate live persisted checkpoints alongside bootstrap invariants.
- `19.c` Execute and verify the full self-hosted CLI workflow on this checkout and document adopted commands.

## Batch 20

**Independent review persistence and CLI wiring for evaluation and release.** *(Mandatory product completion.)* Expose existing internal evaluation and release libraries through the `wefto` CLI and persist traceable review history for protected changes.

- **Dependencies** — 13, 15, 16.
- **Required context** — [product](product.md), [architecture](architecture.md), [contracts/cli.md](contracts/cli.md), [contracts/workspace.md](contracts/workspace.md), [verification](verification.md), [audit](audit-report.md). Requirements R01 R10 R14.
- **Scope, deliverables and non-goals** — Add persistent review records under `.wefto/reviews/` via `wefto review record` and `wefto review list` (bound to reviewer, criteria reference, snapshot, evidence IDs, decision, and limitations) and surface recorded review status in `policy evaluate` and `resume`; wire `wefto eval aggregate --input FILE [--threshold N]` over `internal/eval`; wire `wefto release build --version VER --out DIR [--target OS/ARCH]...` and `wefto release verify --dir DIR` over `internal/release`. Keep all commands offline and defer remote release uploading.
- **Interface contracts** — `review record|list`, `eval aggregate`, and `release build|verify` conform to CLI v1 global flags, text/JSON envelopes, stdout/stderr separation, and exit codes 0/1/2/3/4.
- **Edge cases and security** — Contained relative paths for `.wefto/reviews/`, strict JSON validation rejecting duplicate keys and invalid findings, rejecting malformed trial files or tampered archives (non-zero exit), and zero secret leakage in review/eval output.
- **Required tests** — T08, T11, T13 via compiled-executable CLI tests covering `review record`/`list` integrated with `policy evaluate`, `eval aggregate` determinism and disagreement reporting, and `release build`/`verify` end-to-end through the `wefto` binary.
- **Acceptance and Definition of Done** — Every capability in `internal/eval` and `internal/release` is usable and verified end-to-end through the `wefto` executable, and protected-change evaluations reflect persisted review history. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record new CLI command contracts, review record schema, and tested binary invocations.
- **Recommended capability and reasoning effort** — High-capability architecture/CLI model, high effort.

Implementation steps in resumable order:

- `20.a` Implement persistent `.wefto/reviews/` storage, `wefto review record|list`, and policy-review surfacing.
- `20.b` Wire `wefto eval aggregate` and `wefto release build|verify` into the CLI dispatcher.
- `20.c` Verify all new subcommands end-to-end through the compiled executable in text and JSON modes.

## Batch 21

**Working optional MCP and ACP stdio protocol transports.** *(Optional extension.)* Turn the in-process MCP and ACP request handlers into real, opt-in JSON-RPC 2.0 stdio protocol servers without adding runtime dependencies or expanding default authority.

- **Dependencies** — 12, 18.
- **Required context** — [architecture](architecture.md), [cli](contracts/cli.md), [continuity](contracts/continuity.md), [security](security.md), [audit](audit-report.md). Requirements R03 R14.
- **Scope, deliverables and non-goals** — Implement `wefto mcp serve` (pinned MCP `2025-03-26` JSON-RPC 2.0 over stdio) and `wefto acp serve` (pinned ACP `0.1` JSON-RPC 2.0 over stdio), gated strictly by `.wefto/config.yaml` `integrations`, exposing read-only workspace status, resume/handoff, budgeted context export, skill metadata, and resource reads. Mutations and external command execution remain disabled by default. Defer networked HTTP/SSE transports and cloud relays.
- **Interface contracts** — Standard JSON-RPC 2.0 request/response/error framing on stdin/stdout with diagnostics on stderr only; independent MCP and ACP server loops sharing core workspace read snapshots; explicit denial errors for disabled adapters, unsupported protocol versions, and unauthorized methods.
- **Edge cases and security** — Malformed JSON-RPC frames, oversized frames (bounded reader), unknown/mutating methods, protocol version mismatch, concurrent client disconnects/EOF, secret redaction in responses, and verifying offline CLI commands work identically when both adapters are disabled.
- **Required tests** — Subprocess wire-protocol conformance tests driving the compiled `wefto mcp serve` and `wefto acp serve` binaries over real pipes (handshake, tool/resource/session calls, denial paths, disconnect cleanup, and zero workspace mutation).
- **Acceptance and Definition of Done** — Real external-process stdio clients complete JSON-RPC 2.0 sessions against both `wefto mcp serve` and `wefto acp serve`, receive deterministic budgeted responses and explicit denials, and leave the offline core completely independent. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record pinned protocol versions, supported JSON-RPC methods, framing limits, and subprocess conformance transcripts.
- **Recommended capability and reasoning effort** — High-capability protocol/security model, high effort.

Implementation steps in resumable order:

- `21.a` Implement bounded JSON-RPC 2.0 stdio transport framing and error mapping using the Go standard library.
- `21.b` Wire `wefto mcp serve` and `wefto acp serve` over core read-only workspace operations with opt-in gating.
- `21.c` Run real subprocess wire-protocol conformance and security-denial tests across platforms.

## Batch 22

**Parallel development CLI and Git worktree utilities.** *(Optional extension.)* Expose isolated parallel work-area management through the `wefto` CLI with native Git worktree support and safe non-Git fallback.

- **Dependencies** — 14, 16.
- **Required context** — [architecture](architecture.md), [workspace](contracts/workspace.md), [cli](contracts/cli.md), [security](security.md), [audit](audit-report.md). Requirements R08 R14.
- **Scope, deliverables and non-goals** — Implement `wefto parallel assign`, `wefto parallel list`, `wefto parallel reconcile`, and `wefto parallel cancel`, using inert `git worktree add --detach` / `git worktree remove` when inside a Git repository and isolated owned-file directory separation in non-Git workspaces, persisting assignment metadata under `.wefto/parallel/`. Keep conflict reconciliation human-reviewed; defer automatic conflict merging and OS process sandboxing.
- **Interface contracts** — Parallel CLI subcommands return structured JSON/text with `worker_id`, `task_id`, `isolated_workspace`, `owned_paths`, `base_revision`, `isolation_mode` (`git_worktree` or `directory_copy`), explicit non-sandbox `os_isolation` notice, and `accepted`/`conflicts` reconciliation results.
- **Edge cases and security** — Dirty parent checkout, shared Git refs (always detached worktrees with hooks disabled), overlapping path ownership (exit 4), out-of-scope worker edits, stale parent base revision, crashed worker `.wefto-transaction`, and cancellation leaving parent working tree and Git index byte-for-byte untouched.
- **Required tests** — End-to-end compiled-executable CLI tests in both Git and non-Git fixtures exercising concurrent workers, overlapping edits, out-of-scope edits, stale base, crashed worker detection, and safe cancellation.
- **Acceptance and Definition of Done** — Parallel worktrees/directories are created, listed, reconciled, and cancelled end-to-end through `wefto parallel`, conflicts never auto-merge, and parent uncommitted work always survives intact. Apply the shared completion rules above.
- **Checkpoint and handoff** — Record worktree vs non-Git behavior, hook-neutralization flags, and reconciliation conflict fixtures.
- **Recommended capability and reasoning effort** — High-capability concurrency/systems model, high effort.

Implementation steps in resumable order:

- `22.a` Add inert Git worktree provisioning/teardown and `.wefto/parallel/` assignment persistence.
- `22.b` Wire `wefto parallel assign|list|reconcile|cancel` into the CLI with text and JSON contracts.
- `22.c` Verify concurrent worktree, conflict, crash, and cancellation scenarios end-to-end via the compiled binary.

## Batch 23

**Empirical benchmarks, documentation reconciliation and public release readiness.** *(Optional empirical study in 23.a; mandatory contract parity and release readiness in 23.b–23.c; public module change and release publishing remain owner-controlled actions.)*

- **Dependencies** — 19, 20, 21, 22.
- **Required context** — [product](product.md), [decisions](decisions.md), [cli](contracts/cli.md), [verification](verification.md), [release](release.md), [audit](audit-report.md). Requirements R01 R14.
- **Scope, deliverables and non-goals** — Pin reproducible empirical benchmark fixtures and run consented baseline-vs-Wefto paired trials scored through `wefto eval aggregate` (`23.a`, optional); reconcile [cli.md](contracts/cli.md) Operations table, [architecture.md](architecture.md), [verification.md](verification.md), and [README.md](../README.md) with every implemented CLI command and resolve the public Go module path in `go.mod` with explicit owner approval (`23.b`, mandatory); run the full native CI matrix, produce verified release archives via `wefto release build` + `wefto release verify`, update [release-notes-v0.1.0.md](release-notes-v0.1.0.md), and stop at the owner publication gate (`23.c`, mandatory + owner action). Never fabricate benchmark scores or publish tags/archives without explicit owner authorization.
- **Interface contracts** — Every implemented CLI command has a canonical row in [cli.md](contracts/cli.md); benchmark reports distinguish deterministic software outcomes from empirical agent scores; release manifests reflect the owner-approved module path and verified target matrix.
- **Edge cases and security** — Incomplete/unavailable model trials recorded honestly in denominators, synthetic-only benchmark fixtures with zero private credentials, explicit disclosure of any target architecture lacking native execution (such as `linux/arm64` if no native runner is available), and zero unapproved remote tags/uploads.
- **Required tests** — Full `go test -count=1 -v ./...` and `-race` regression suite, `wefto release build` + `wefto release verify` smoke checks, native GitHub Actions matrix on all claimed release targets, `ruby tools/check-foundation.rb`, and `wefto doctor`.
- **Acceptance and Definition of Done** — All implemented CLI commands match [cli.md](contracts/cli.md) 1:1, `go.mod` carries the owner-approved public module identity, native CI passes on all claimed targets, release artifacts verify cleanly through `wefto release verify`, empirical results (when run) are reproducible from raw records with honest limitations, and public release publishing is ready for explicit owner sign-off. Apply the shared completion rules above.
- **Checkpoint and handoff** — Publish final audit-closure summary, CI run/job URLs, release artifact digests, empirical benchmark limitations, and explicit owner authorization checklist for tagging/publishing `v0.1.0`.
- **Recommended capability and reasoning effort** — High-capability integration/release review model, high effort.

Implementation steps in resumable order:

- `23.a` Pin reproducible benchmark fixtures and run consented paired baseline-vs-Wefto trials scored via `wefto eval aggregate`.
- `23.b` Reconcile all CLI/architecture/verification docs with implemented commands and apply the owner-approved public Go module path.
- `23.c` Run the native CI matrix, build and verify `v0.1.0` archives via `wefto release`, and hand off final publication authorization to the owner.
