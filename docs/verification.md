# Verification and evaluation

## Foundation checks

From the repository root run `ruby tools/check-foundation.rb` with Ruby's standard library, then `git diff --cached --check` after staging the intended paths. The Ruby check is for development of this repository. Generated projects and the Go CLI have no Ruby dependency. Check the printed counts, inspect `git diff --cached`, and compare the staged names with the assignment before committing. Review semantic consistency, trust boundaries and requirement coverage manually. Read AGENTS.md in a fresh session and follow its links to the active subtask.

## CLI foundation checks

Use Go 1.24.3 or newer. Run `gofmt -l cmd internal` (expect no output), `go test ./...`, `go vet ./...`, and `go build -o /tmp/wefto ./cmd/wefto` with a suitable local temporary output path. The process tests build the actual entry point and exercise it outside a workspace, with invalid configuration and paths containing spaces and Unicode. Cross-build with `CGO_ENABLED=0 GOOS=TARGET GOARCH=ARCH go build -o OUTPUT ./cmd/wefto`. Cross-build evidence establishes compilation only. Native platform behavior is qualified in Batch 08. If this Mac reports a libxcrun architecture failure during VCS stamping, prepend `/Library/Developer/CommandLineTools/usr/bin` to PATH for the Go commands as recorded in [local engineering memory](../.wefto/memory.md).

## Workspace storage checks

Run `gofmt -l cmd internal`, `go test -count=1 ./...`, `go test -race -count=1 ./...` on a host with race support, `go vet ./...`, `go build ./...`, and the foundation check. For T03, T04, T08 and T12 execute `go test -count=1 -v ./internal/workspace` on each target or run a matching compiled test binary from `internal/workspace` with `-test.count=1 -test.v`. Use a temporary directory on the filesystem being qualified. The suite checks malformed and future records, non-cooperating edits, concurrent writers, recovered and conflicting journals, bootstrap no-clobber behavior, redirected paths, preserved permissions and a real subprocess exit. Record platform, filesystem, skipped cases and limits. Report cross-compiled test binaries separately.

### Native Windows acceptance

The [Storage acceptance workflow](../.github/workflows/storage.yml) runs the uncached Go suite on Windows amd64, Windows arm64, macOS arm64 and Linux amd64. It checks that the Go toolchain and target match the runner and checks that Windows fixtures use a fixed NTFS volume. Windows jobs execute the linked-path, locked-destination, concurrent-writer, atomic-replacement, journal replay and rollback, process-exit and file-preservation tests. Linked-path coverage requires permission to create symlinks. A fixture that cannot create a test link fails the job.

After the owner authorizes publishing the workflow to a GitHub repository with Actions enabled, run **Storage acceptance** on the intended revision from the Actions tab or use the pull request run. Record the tested revision, run and job URLs, runner OS and architecture, Go version, NTFS preflight and test results for both Windows jobs. If a hosted runner is unavailable, run the equivalent suite on a native Windows machine or VM of that architecture with Git, native Go 1.24.3 or newer, a fixed NTFS volume for temporary files and permission to create test symlinks. From the checkout, run the following in PowerShell.

```powershell
git rev-parse HEAD
[Runtime.InteropServices.RuntimeInformation]::OSArchitecture
go version
go env GOHOSTOS GOHOSTARCH GOOS GOARCH
$drive = [IO.DriveInfo]::new([IO.Path]::GetPathRoot([IO.Path]::GetTempPath()))
if ($drive.DriveType -ne 'Fixed' -or $drive.DriveFormat -ne 'NTFS') { throw 'Select a fixed NTFS volume for TMP and TEMP.' }
$drive | Select-Object Name, DriveType, DriveFormat
go test -count=1 -v ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Record unavailable runners and failed fixtures separately. Close Batch 02 only after the required native Windows tests pass. [GitHub-hosted runner labels](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)

## Initialization and adoption checks

Run `go test -count=1 -run TestInit -v ./internal/workspace` for the initialization portions of T01, T02 and T08. Run `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise the CLI, preview parity, exact target selection, and staged versus unstaged preservation in a disposable Git repository. The complete Go suite covers regressions. Use a filesystem approved for safe writes and permission to create test symlinks.

## Memory and task checks

Run `go test -count=1 -run 'TestTask|TestStatus|TestMemory' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T01 child-directory status discovery, T03 revision preconditions, T04 task lifecycle transitions (start, advance, idempotent and conflicting replay, block, unblock, evidence-backed finish), acceptance-reference validation, and durable memory lesson round-trips.

## Checkpoint and recovery checks

Run `go test -count=1 -run 'TestCheckpoint|TestResume|TestInventory' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T04, T05 and T08: staged-only edits, untracked files, deletions, renames, HEAD switches, unborn and detached HEAD, non-Git and unavailable-Git fallbacks, hostile Git hook/filter neutralization, concurrent edit detection, fault-injected checkpoint persistence, and byte-for-byte index, refs and working tree preservation across `resume`.

## Context and handoff checks

Run `go test -count=1 -run 'TestContext' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T06, T08 and the software portion of T10: deterministic byte-identical packets at tight UTF-8 budgets (with and without Git), Unicode boundary truncation, candidate ranking and tie-breaking, omission counts, minimum-budget usage errors, sensitive/ignored/binary/symlink exclusions, and shared continuity packets across `context export` and `resume`.

## Verification and diagnostic checks

Run `go test -count=1 -run 'TestVerify|TestDoctor' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T07, T08 and T13: read-only doctor diagnostics (valid, missing/corrupt schema exit 3, interrupted transaction exit 4, missing optional tool warnings), check plan resolution without execution (exit 4), explicit `--allow-run` execution with stripped environment, bounded output, no implicit shell interpolation, timeouts, unavailable executables, dirty-tree edits during a run, exit 5 for incomplete or empty selections, and stale freshness detection on reread.

## Offline MVP acceptance checks

Run `go test -count=1 -run TestOfflineMVPAcceptance -v ./internal/cli` alongside `go test -count=1 ./...` to exercise the complete offline MVP journey (T01–T08, T10, T12, T13) across fresh Unicode workspaces, unknown-stack empty-PATH offline execution, read-only/private file preservation during client switches, and self-hosted read-only commands (`wefto status`, `wefto doctor`, `wefto context export`) on this repository. The [Storage acceptance workflow](../.github/workflows/storage.yml) runs the full uncached Go suite (`go test -count=1 -v ./...`) on `windows-2025`, `windows-11-arm`, `macos-15`, and `ubuntu-24.04`; unavailable native Linux or Windows runs remain open release gates until executed on those platforms.

## Policy and adaptive workflow checks

Run `go test -count=1 -run 'TestPolicy' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T11 and T07: low-risk documentation changes needing only low-risk rules, protected migration and acceptance-criteria edits elevating to high risk with owner review required (even under `--risk low`), documented-only vs executable enforcement labeling, deliberate executable policy violation detection, missing rule tool reporting, and stale evidence detection.

## Skills and memory consolidation checks

Run `go test -count=1 -run 'TestSkill|TestMemoryConsolidation' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T06 and T08: standard `SKILL.md` frontmatter discovery and budget limits, duplicate skill name conflict handling, malformed YAML frontmatter rejection, symlink refusal, inert bundled-script reporting without execution, quoted untrusted activation, and read-only memory consolidation previews (deduplication, supersession, and conflict proposals preserving all sources).

## Update and migration checks

Run `go test -count=1 -run 'TestUpdate' -v ./internal/workspace` and `go test -count=1 -run TestExecutable -v ./internal/cli` to exercise T03, T04, T08, T09 and T12: pinned v0-to-v1 migrations preserving user configuration and tasks, clean managed-template updates, user-modified template ownership conflicts preserving edits byte-for-byte, unsupported/mixed schema rejection, unknown-journal conflict refusal, crash injection at every update persistence boundary with verified replay or rollback, and idempotent repeat updates.

## Optional integration checks

Run `go test -count=1 -v ./internal/adapters` and `go test -count=1 -run TestExecutable -v ./internal/cli` to verify the offline core with all adapters disabled, read-only Spec Kit and OpenSpec artifact discovery without upstream mutation, constrained local-CLI packet export, pinned MCP (`2025-03-26`) and ACP (`0.1`) independent peer conformance, protocol version mismatch rejection, and unauthorized mutation denial.

## Evaluation and benchmarking checks

Run `go test -count=1 -v ./internal/eval` to verify deterministic aggregate scoring from raw trial records, separation of software outcomes from agent-performance observations, accurate denominators with missing/incomplete trials, mixed-budget warnings, inter-reviewer disagreement detection, and independent review input validation.

## Isolated parallel development checks

Run `go test -count=1 -v ./internal/parallel` and `go test -race -count=1 ./internal/parallel` to verify disjoint path ownership, separate isolated workspace state and locks, explicit OS isolation disclosure, conflict detection for overlapping edits, out-of-scope edits, stale parent base revisions, crashed worker transactions, and parent dirty-edit preservation across cancellation and reconciliation.

## Distribution and release checks

Run `go test -count=1 -v ./internal/release` to build reproducible versioned release archives across all six OS/architecture targets, verify `SHA256SUMS.txt` and `release-manifest.json`, reject corrupted archives, smoke-test the extracted native binary (`T09` v0-to-v1 migration, `T12` Unicode path, `T13` embedded version/JSON), and confirm clean uninstall without mutating workspace files. See [release guide](release.md).

## Check results and evidence

Run the actual project command on identified inputs. For arbitrary external checks, snapshot permitted workspace inputs and authorized check definitions before and after execution. Include changes to path membership and compare index identity where relevant. HEAD alone cannot identify a dirty tree. Record exclusions, dependency/tool versions and environmental assumptions. Record exit, timeout and outcome even if other checks succeed. A changed or incompletely identified input set gives stale or unknown freshness.

| Outcome | Condition |
|---|---|
| passed | Check ran to completion with its declared success exit, with attributable inputs |
| failed | Check ran and reported failure |
| unavailable | Required executable or prerequisite missing |
| skipped | Check intentionally omitted, filtered or declined |
| timed_out | Deadline expired before completion |

Report freshness independently as current, stale, unknown or absent. V1 uses exit zero as the success convention for an argv check. An empty, incomplete, failed or stale selected suite cannot satisfy verification. Keep execution evidence for individual checks. A deliberately unselected check is outside the selection. An intentionally skipped selected check counts as incomplete.

For Batch 00 keep evidence small by referencing a committed foundation tree plus digests of representative contract inputs. Identify the scope in the summary. Mutable state cannot contain its own final digest. Check the completed state again after recording evidence and identify the resulting commit in the handoff.

## Reproducible software acceptance fixtures

Use disposable temporary workspaces and synthetic credentials. Pin input bytes, cap resources, fix clocks where needed, capture argv, exit, stdout, stderr, file digests and Git index before and after. Run native filesystem and process tests on macOS, Linux and Windows; label cross-compilation separately. The following are specified future tests.

| ID | Setup and action | Required observable result |
|---|---|---|
| T01 | Empty non-Git directory; run init twice, then status from a child | Six baseline files, no external access, identical bytes on second run, nearest workspace found |
| T02 | Existing mixed or unknown stack with custom README, instructions, staged and untracked files; dry-run then init; apply manual override | User files and index unchanged, collisions explicit, override wins and unknown project remains usable |
| T03 | Malformed JSON, duplicate YAML keys, future schema and simultaneous writers | Diagnostic identifies cause; invalid inputs survive byte-for-byte; healthy concurrent updates serialize or conflict |
| T04 | Start a task, record a step and checkpoint; interrupt after each write boundary; reopen in fresh process | Valid old/new record or recoverable journal, actionable next step, original user bytes retained |
| T05 | Modify staged bytes only, edit an untracked file, delete a saved path, switch HEAD, repeat in detached, unborn and non-Git fixtures | Drift or limited coverage reported for each case, index and worktree preserved |
| T06 | Export twice at the same small byte budget with Unicode, competing excerpts and a synthetic secret | Identical UTF-8 packet fits budget, preserves objective and next action, flags omissions, excludes secret; impossible minimum returns usage error |
| T07 | Configure successful, failing, missing, timed-out and skipped checks; modify an input after a successful run | Each outcome distinguishable, stale evidence identifiable, empty suite cannot pass |
| T08 | Seed sensitive files, unsafe paths and linked parents; submit passive discovery, update and export | No external traversal, command execution, disclosure or silent overwrite |
| T09 | Preview update with clean template, modified template and interrupted migration; retry | Exact preview, conflict preserves edits, valid retry or recoverable rollback, repeat becomes no-op |
| T10 | Isolated offline checkout with no provider accounts; switch agents using only the exported packet and referenced files | Software restores recorded fields, supports continuation and preserves verification provenance |
| T11 | Fixtures with a documented-only rule and an executable policy; introduce a deliberate violation | Correct enforcement label, detected violation, previous evidence stale, human review for weakening |
| T12 | Invoke built binary on each target with spaces, Unicode, locked files, missing tools and interrupted writes | Contract-consistent paths, exits, safety and recovery on each native OS |
| T13 | Capture help, version, usage errors, JSON and process streams from the real entry point | Output matches CLI contract; invalid invocation leaves the filesystem unchanged |

## Optional empirical evaluation

Publish a fixture revision, task prompt, reference answer or rubric, starting Git state, allowed tools and budget. Collect baseline runs using the same agent and repository without a Wefto packet, then paired runs with the packet. Counterbalance run order, start fresh sessions and declare repetition count before collecting outcomes. Record model identifier, runtime/provider, inference settings, date, estimator, tool versions, limits and failure conditions. Use different providers/local agents when authorized and report them separately. Keep private reasoning and credentials out of the dataset.

| Question | Measurement |
|---|---|
| Can a fresh agent continue after interruption? | Blind reviewer scores objective, correct next step, preserved edits and accepted final result against a prewritten rubric. Record recovery time and repeated work. |
| Is persistent memory accurate? | Count supported, outdated, contradicted and untraceable claims against labeled facts, including deliberately revised decisions. |
| Is retrieved context relevant and affordable? | Compare selected passages with a labeled relevant set; report precision, recall, omitted required facts, final bytes and tokens when measured by an identified tokenizer. |
| Does verification find regressions and policy violations? | Seed known defects and rule breaches; record detections, misses, false positives and stale claims. |
| Are adoption and updates safe across platforms? | Compare protected file digests and Git state across the fixture matrix before and after each operation. Publish observed failures per OS. |
| What does maintenance cost? | Record user interventions, preparation minutes, artifacts changed, authoring effort and reruns for comparable task classes. |

Report raw counts, denominators, distributions and limitations, including incomplete trials. Empirical agent performance is optional and distinct from deterministic software release gates. Reproducible offline software-continuation fixtures and measured context-export byte budgets live in [benchmarks](benchmarks/README.md).

## Self-hosted repository workflow

Wefto's own repository configures argv-only checks in [.wefto/config.yaml](../.wefto/config.yaml) (`foundation`, `go-vet`, `go-test-workspace`, `go-test-all`) and protected-file rules in [.wefto/policies.yaml](../.wefto/policies.yaml). Adopted self-hosted operations on this checkout:

- `wefto doctor` and `wefto status` for read-only health and freshness inspection alongside `ruby tools/check-foundation.rb`.
- `wefto task start|advance|block|unblock|finish` for revisioned task transitions with pinned `acceptance_sha256` integrity.
- `wefto checkpoint [--next TEXT]`, `wefto resume`, and `wefto context export` for persisted workspace checkpoints and budgeted handoff packets.
- `wefto verify --check ID... --allow-run` and `wefto policy evaluate [--allow-run]` for authorized execution and attributable evidence recording.
- `wefto memory add` and `wefto memory consolidate [--apply]` for durable lessons in [.wefto/memory.md](../.wefto/memory.md).

Local Git commits and `next_batch` updates remain explicit developer-reviewed steps; protected rules in [AGENTS.md](../AGENTS.md) require explicit owner approval before any edit.

Worker cancellation requires the ownership marker and filesystem identity recorded at assignment. For older assignments without this evidence, inspect the directory and preserve any worker edits before manual cleanup. Git reconciliation checks committed differences from the assignment base as well as pending changes.
