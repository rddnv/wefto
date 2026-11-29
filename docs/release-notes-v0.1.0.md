# Wefto v0.1.0 release notes (pre-publication candidate)

Wefto v0.1.0 (`github.com/rddnv/wefto`) delivers the complete local-first development harness across macOS, Linux, and Windows under the Apache License 2.0 ([LICENSE](../LICENSE)).

## Highlights

- **CLI foundation & workspace storage (Batches 01–02)**: Static Go executable (`wefto` / `wefto.exe`), stable text and versioned JSON envelopes (`schema_version: 1`), strict YAML/JSON v1 schema validation, path containment, OS-backed writer locking, atomic file replacement, and journaled multi-file transactions with crash recovery across APFS, Linux, and NTFS.
- **Initialization, passive adoption & opt-in compatibility pointers (Batches 03, 17)**: `wefto init [--dry-run] [--compat TOOL]...` and `wefto compat sync --tool claude|copilot|cursor` keep default initialization strictly six files while generating optional manifest-tracked tool pointers without duplicating prose.
- **Tasks, checkpoints, recovery, memory & progressive skills (Batches 04–06, 10, 18)**: `status`, `task <start|advance|block|unblock|finish>` (with repeatable `--ref`, optional `--batch`, and pinned `acceptance_sha256`), `checkpoint`, `resume`, budgeted `context export` with progressive Agent Skills metadata, `skill <list|activate>`, atomic `memory add`, and reviewed `memory consolidate [--apply]`.
- **Verification freshness, policies, reviews & self-hosting (Batches 07–09, 16, 19–20)**: `doctor`, `verify [--check ID]... [--skip ID]... [--allow-run]` (detecting modified files, newly added eligible files, and Git index-only changes), `policy evaluate` (with secret-redacted unified protected-file diffs), immutable `.wefto/reviews/` via `review <record|list>`, and full self-hosting on Wefto's own repository.
- **Offline updates, evaluation, optional protocols & parallel worktrees (Batches 11–14, 20–22)**: `update [--apply]` (managed templates, pointers, and `v0 -> v1` migrations), `eval aggregate`, `adapter <list|specs>`, opt-in read-only JSON-RPC 2.0 stdio `mcp serve` (`2025-03-26`) and `acp serve` (`0.1`), and `parallel <assign|list|reconcile|cancel>` backed by inert detached Git worktrees or non-Git directory copies.
- **Reproducible release artifacts & benchmarks (Batches 15, 20, 23)**: `wefto release build` / `wefto release verify` producing deterministic `CGO_ENABLED=0` archives, `SHA256SUMS.txt`, and `release-manifest.json`, plus pinned offline software-continuation fixtures in [benchmarks](benchmarks/README.md). See the [release guide](release.md) for per-target native vs cross-compiled qualification status.

## Publication status

License approval (`Apache-2.0`) is recorded in [ADR-006](decisions.md#adr-006) and the public Go module path is `github.com/rddnv/wefto`. Public GitHub Release tagging and archive upload remain a separate owner action after reviewing the final native CI matrix evidence.
