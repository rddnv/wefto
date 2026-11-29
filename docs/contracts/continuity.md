# Task continuity and context assembly

## Task progression

Start with a concrete objective and an acceptance reference. Complete one named subtask at a time. Persist its ID, relevant files, remaining work, blockers and next action after each boundary. A repeated request to append an identical step and next action is a no-op. An incompatible replay is a conflict. A resolved blocker allows blocked → in_progress. Finish requires a human or authorized agent to assess acceptance against identified evidence; successful command exit alone cannot perform that assessment. For the bootstrap, edit validated state manually with Git checkpoints. Avoid tracking the same work in memory or a second checklist.

## Inventory and recovery

Read Git with inert local operations. Record the worktree's own HEAD and branch plus staged, unstaged, untracked and deleted paths, respecting ignore rules. Hash allowed regular files within resource and privacy limits. Include relevant unchanged task references so drift is detectable. An unborn branch has null HEAD. Detached HEAD has null branch. Capture staged identity separately because worktree bytes can stay constant while the index changes. Treat submodules as referenced commits without recursing.

Without usable Git, inspect the task's explicit file references, recording permitted digests and limited coverage. Report unknown ancestry and untracked coverage. Exclude the mutable state file, locks, journals and temporary outputs from drift hashes. Their state revision or transaction status is checked independently. Obtain inventory before and after capture and flag concurrent changes. An incomplete read adds a limitation.

On resume compare snapshot and current inventory by path, staged identity, digest and status. A formerly dirty path that becomes clean needs a fresh read to distinguish commit, revert and deletion. Inspect the union of current and saved paths. Report `comparison` as {status, paths, limitations} with status unchanged, changed or unknown. A known discrepancy takes priority, with limitations still shown. Equality is scoped to the recorded coverage. Show relevant HEAD and task revision changes separately. Recovery is observational. For a conflict, the next action is to inspect and reconcile the named artifacts.

## Selection and budgets

1. Build the minimal handoff header from the active task. Include objective, acceptance reference, current step, blockers, verification freshness and next action. With no task, use a short workspace overview.
2. Apply workspace containment, privacy exclusions and size/type checks before content selection. Scan regular text files only. V1 caps candidate reads at 256 KiB per file and 1,000 candidates per run; record truncation. Enumerate explicit references first, then eligible paths in slash-path byte order. Ignore binary, generated, dependency, VCS, sensitive and ignored content.
3. Select explicit references and accepted decision references first, then changed paths, then files containing case-insensitive literal words from the objective. Rank within the last tier by distinct matched words. Break ties by workspace-relative UTF-8 path bytes, then source line number. Deduplicate normalized paths and overlapping excerpts. Use the referenced heading or first matching line with up to four neighboring lines on either side; expand only within budget.
4. Render provenance as relative path and line range for each excerpt. Delimit source text as quoted data. Reserve space for an omission count. Fit the final UTF-8 packet, including headings, separators, footer and newline. Trim optional excerpts at line then Unicode boundaries, then omit lowest-ranked entries. Keep the required header and footer intact or return a budget error without emitting a partial packet. Token estimates, when available, identify the estimator.
5. Generate the handoff on demand. Include completed IDs, unfinished acceptance items or a reference to them, decisions, modified files, known issues, verification results, omitted count and next action. If supporting details exceed the budget, retain the references and report omissions. Stable inputs, config and budget must yield byte-identical export output. Avoid generating a fresh wall-clock timestamp in the packet.

Manual export goes to local stdout. The operator inspects the packet before sending it. File-based agents use the same canonical references. Protocol adapters must preserve source labels, limitations and byte limits. Secret filtering reduces accidental disclosure and cannot establish that arbitrary prose is safe to share.
