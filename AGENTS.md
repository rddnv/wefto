# Working on Wefto

1. Open [.wefto/state.json](.wefto/state.json). Find the active task, its batch reference, the last completed step, and the next action. If the task is complete, the suggested next batch still needs an assignment.
2. Inspect `git status --short --branch`, `git diff`, and `git diff --cached`. Include untracked paths in your inventory. Investigate discrepancies with the saved checkpoint before editing. Preserve the developer's changes.
3. Read the assigned section of the [roadmap](docs/roadmap.md) and only its required context. The [product constitution](docs/product.md) owns requirements. [Architecture](docs/architecture.md) owns boundaries. [ADRs](docs/decisions.md) record decisions and their status. Request owner approval for a fundamental change.
4. Continue the first unfinished subtask consistent with the observed tree. Use English. Keep human authority over acceptance criteria, protected rules, external execution, disclosure, publishing, and deployment.
5. Run the batch's checks from [verification](docs/verification.md). Record the command, outcome and tested inputs. Record blockers and incomplete checks accurately.
6. At each resumable boundary update the active task in state with completed IDs, open work, evidence and the next action. Record durable lessons with provenance in [memory](.wefto/memory.md). Inspect the intended diff before a local Git checkpoint. Share the checkpoint ID in the handoff.

Until the CLI supports each operation, use Git, the documented formats, and manual inspection. Adopt each implemented command after its acceptance checks pass.
