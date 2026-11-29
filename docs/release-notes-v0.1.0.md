# Wefto v0.1.0 release notes (pre-publication candidate)

Wefto v0.1.0 delivers the complete local-first development harness across macOS, Linux, and Windows under the Apache License 2.0 ([LICENSE](../LICENSE)).

## Highlights

- **CLI foundation & workspace storage (Batches 01–02)**: Static Go executable (`wefto` / `wefto.exe`), stable text and versioned JSON envelopes (`schema_version: 1`), strict YAML/JSON v1 schema validation, path containment, OS-backed writer locking, atomic file replacement, and journaled multi-file transactions with crash recovery across APFS, Linux, and NTFS.
- **Initialization & passive adoption (Batch 03)**: `wefto init [--dry-run]` creates the six-file baseline (`AGENTS.md`, `README.md`, `.wefto/{config.yaml,state.json,memory.md,manifest.json}`), preserves existing project documents and Git index untouched, and detects stacks passively with `stack_overrides`.
- **Tasks, checkpoints, recovery & context handoff (Batches 04–06)**: `status`, `task <start|advance|block|unblock|finish>`, `checkpoint [--next TEXT]`, `resume`, and deterministic UTF-8 byte-budgeted `context export [--budget-bytes N]` with inert Git inspection (disabling repository-local hooks, filters, and diff drivers) and secret filtering.
- **Verification, diagnostics & offline MVP acceptance (Batches 07–08)**: `doctor` read-only diagnostics and `verify [--check ID]... [--allow-run]` with trusted executable resolution, stripped subprocess environments, bounded sanitized output, pre/post input snapshotting, and stale-evidence detection.
- **Policies, Agent Skills, memory consolidation, updates & optional extensions (Batches 09–14)**: `policy evaluate`, `skill <list|activate>`, `memory consolidate`, `update [--apply]` (managed template updates and forward `v0 -> v1` migration with journal recovery), opt-in adapters (`adapter <list|specs>`, Spec Kit, OpenSpec, pinned MCP `2025-03-26`, pinned ACP `0.1`), reproducible local evaluation scoring, and isolated parallel work-area reconciliation.
- **Reproducible release artifacts (Batch 15)**: Deterministic `CGO_ENABLED=0` archives for `darwin`, `linux`, and `windows` (`amd64`/`arm64`), `SHA256SUMS.txt`, and `release-manifest.json`. See the [release guide](release.md).

## Publication status

License approval (`Apache-2.0`) is recorded in [ADR-006](decisions.md#adr-006). Public GitHub Release tagging and archive upload remain a separate owner action after reviewing the native CI matrix evidence.
