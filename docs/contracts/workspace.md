# Workspace formats and write protocol

Version 1 uses UTF-8, workspace-relative slash-separated paths and JSON integers for revisions and versions. Normalize paths for containment and native identity before use. Reject duplicate keys, absolute/escaping paths, invalid types and unsupported versions. Readers encountering unknown persisted fields may inspect known data read-only. Writers must preserve unknown data losslessly or refuse the write. Resolve acceptance references as a file with an optional Markdown heading fragment. External URLs are citations only.

## Configuration

`config.yaml` is a single mapping of plain YAML scalars, mappings and sequences. Reject aliases, anchors, custom tags, merge keys and duplicate keys. The required keys and bootstrap defaults are:

| Field | Type and constraints | Default |
|---|---|---|
| schema_version | Integer equal to 1 | 1 |
| context_budget_bytes | Positive integer, measured after rendering | 16384 |
| stack_overrides | Map from detection category to string array. Categories: languages, frameworks, packages, tests, conventions. A present array replaces the detected values of that category, including an empty array. | {} |
| checks | Ordered list of unique ID, argv, cwd and timeout records described below | [] |
| integrations | List of optional adapter IDs. An entry permits discovery only. Concrete capabilities still require user authorization. | [] |

A check record has `id`, `argv` (nonempty string array beginning with the executable), `cwd` (relative directory, dot means root), and `timeout_seconds` (positive integer). Run checks only through the authority rules in [security](../security.md). Stack detection is advisory. For example a package manifest is evidence of a package ecosystem, and a lockfile can identify a package manager. Report mixed stacks with their marker paths, manual override provenance and unknown values. Initialization never runs a discovered script.

## Structured progress

`state.json` requires these fields:

| Field | Shape and invariant |
|---|---|
| schema_version, revision | Version 1 and a positive integer incremented once per committed state change |
| active_task | ID in tasks or null. A completed task may remain selected for inspection. |
| tasks | Array of records with unique stable IDs |
| checkpoint | Null or the snapshot below |
| next_batch | Null or roadmap batch ID for the next suggested assignment. User projects without batches use null. |

Each task requires `id`, nullable `batch`, nonblank `objective`, local `acceptance` reference, `status` (in_progress, blocked or complete), `completed` (ordered, unique step IDs), `next_action` (text), `blockers` (string array), `references` (local reference array) and `evidence` (array). A blocked task records at least one blocker. A complete task has no blockers. The acceptance reference owns the criteria. The task owns their implementation progress. Fresh projects start at revision 1 with no tasks, selection, checkpoint or next batch.

A checkpoint has `task_id`, `state_revision` (revision published with that snapshot), `captured_at`, `git` (null or {head, branch}, either value nullable), `inventory` (array) and `limitations` (string array). Inventory entries contain `path`, `index_status` and `worktree_status` (Git porcelain v1 XY characters separately, null where unavailable), `index_oid` (nullable staged blob identity), and `sha256` (lowercase hexadecimal digest of permitted regular-file bytes, otherwise null). Retain both paths for renames as deletion and addition. An unreadable or excluded input cannot be described as verified.

Evidence entries have `id`, `command` (display string with secrets removed), `outcome` (passed, failed, unavailable, skipped or timed_out), `tested_at`, `inputs` (array of {path, sha256}), and `summary`. A check may additionally record `head`, `exit_code`, `duration_ms`, and `limitations`. A passing claim requires a nonempty identified input set and a successful actual check. Use [verification rules](../verification.md) to interpret freshness.

## Ownership and migration

`manifest.json` has `schema_version: 1`, `formats` mapping config, state and memory to positive integer versions, `files` mapping relative paths to ownership records, and `migration` (null when idle). Each file record has `ownership`: project or managed. Managed records additionally require `baseline_sha256` of the installed template bytes. Project ownership forbids template replacement. Config/state format migrations use their dedicated schema transform and preserve user values. The manifest itself and mutable state are project-owned and have no self-referential baseline. An unlisted file is outside template authority.

In a generated project record newly installed, updatable instruction templates as managed. Preserve pre-existing instructions and README as project-owned. This hand-authored bootstrap records project ownership for all six files. Add a template baseline only at an explicitly accepted ownership transition. A non-null migration describes `from_version`, `to_version` and `transaction_id` pointing to the local recovery journal; an unrecognized transaction blocks mutation.

## Write coordination

1. Resolve the real workspace, refuse linked or ambiguous destination components and validate a complete write plan. Obtain an exclusive OS-backed lock scoped to this root for all Wefto writers. During first initialization use an exclusively claimed bootstrap transaction directory in the target root. A competing initializer reports conflict.
2. Under the lock reread the revision, ownership, original digests and path identities. Compare them with the planned preconditions. A changed input requires a fresh plan. Locks only coordinate cooperating processes.
3. For one mutable file, write a restrictive same-directory temporary file, flush it, replace atomically using a supported native operation, and flush directory metadata where supported. For new files use no-clobber creation. Preserve existing permissions. Refuse operation where required safety guarantees cannot be met.
4. For multiple files write a durable journal of relative destinations, original presence, pre/post digests, staged bytes and restorable originals before modifying destinations. Use transaction-scoped, private files on the same filesystem. Record each applied step; publish the final manifest last. Revalidate external edits before replacement.
5. After interruption, doctor reports the journal. Re-enter the originating `init` or `update --apply` to finish only when current digests match known pre/post states. If staging is incomplete restore known originals where digests prove safety. Conflicting user bytes require manual reconciliation with retained backups. Remove transaction artifacts only after validated completion or verified rollback. Never automatically break an unrecognized bootstrap claim.

Runtime locks, journals and backups are created on demand. Keep them outside exports and source control. Filesystem limitations and native crash tests are release gates for the relevant operation.

## Durable memory

Use short Markdown entries containing a claim, classification, provenance reference, and review trigger. Prefer a pointer to established architecture, requirements, conventions or an ADR over copying their text. Put a transient issue on its task. Promote an issue to a durable lesson when recurrence, a test, or a policy gives it lasting value. Mark disproved assumptions superseded and retain traceability through Git. Human review is required before removing a protected rule or changing acceptance.

## Batch 02 storage interface

The internal Go package `workspace` provides exact root selection through `Open` and read-only ancestor discovery through `Discover`. Discovery treats a local `.git` entry as a boundary and never reads a Git worktree pointer or starts Git. `ReadRecords` reads validated records under the writer lock. Individual reads and references have a size bound and return an optional heading fragment for the caller to resolve.

`ReadState` returns a revision and a stamp over the file bytes, identity and mode. `WriteState` requires that stamp and the original revision. Writes require exactly one revision increment and reject unknown fields in records they rewrite. Readers can parse known fields in a v1 record with additional fields. The storage limit is 8 MiB per file, 128 changes per transaction and 32 MiB of combined staged bytes and backups.

`Apply` accepts a complete set of authorized file changes. A zero stamp requests exclusive creation. Existing project-owned files outside the explicit config, state and manifest records cannot be replaced. Replacing a managed template requires its current digest to match the manifest baseline. Bootstrap can create only baseline files and claims the metadata directory exclusively. A multi-file plan publishes its manifest last.

The transaction stores its journal, staged bytes, backups and step markers in the private `.wefto-transaction` directory. `Pending` describes a journal for inspection. `Recover` requires the independently authorized operation and its exact paths and pre/post digests. Merely reading a journal grants no recovery authority. Recovery verifies target bytes and modes and either finishes, rolls back with verified originals, or reports a conflict and retains the artifacts. If a process stops before a complete journal, during an unrecorded bootstrap claim, or after journal deletion and before directory removal, an unfamiliar claim requires inspection. No targets can be published before a complete journal.

## Filesystem guarantees and limits

| Platform | Storage primitives |
|---|---|
| macOS | Directory-relative no-follow opens and exclusive rename, root directory lock, file and directory sync. Writes allow local APFS or HFS and refuse ACL-bearing replacements pending a way to copy the ACL. |
| Linux | Directory-relative no-follow opens and exclusive rename, root directory lock, file and directory sync, preservation of access ACLs. Writes allow ext-family, XFS, Btrfs, tmpfs and overlay filesystem types on the root device. |
| Windows | Directory-relative handle operations, an OS mutex keyed to root identity, NTFS rename and file flush. Writes require a fixed NTFS volume. Replacements preserve the owner's access descriptor or fail. Windows directory flush is unavailable through these handles. |

Readers never follow symlinks or reparse points inside the workspace. Each writer checks directory identity and current file bytes immediately before publication. Locks coordinate Wefto processes. A non-cooperating process with write access can still edit paths or bytes between the final check and rename. File publication is atomic on the supported filesystem operation and power-loss durability depends on the OS and storage device. Single-file writes interrupted before publication may leave a restrictive `.wefto-tmp-*` file for inspection. Transaction and temporary paths are reserved and must be excluded from exports and repository staging.
