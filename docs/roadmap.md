# Development roadmap

Batch numbers are stable assignment IDs. Sections own scope and acceptance. The [active state](../.wefto/state.json) owns progress. Select a batch after its dependencies meet their Definition of Done. The first usable offline workflow ends at Batch 08. Public release preparation also requires safe updates in Batch 11. Optional capabilities can proceed independently after their listed dependencies.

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
