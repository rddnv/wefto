# Product and engineering constitution

**Wefto · Different agents. One continuous thread.** Wefto surrounds development tools with portable project knowledge. A developer should be able to stop mid-task, inspect the evidence, and resume with a different tool from the checkout alone.

## Approved requirements

| ID | Product commitment |
|---|---|
| R01 | Ship a lightweight Go CLI named `wefto` for macOS, Linux and Windows. Use English for commands, documentation, comments and messages. Distribute publicly as open source after the license decision. |
| R02 | Initialize empty projects and adopt existing ones in place. Detect languages, frameworks, package managers, check tools and conventions from files. Accept manual overrides and unknown stacks. Preserve existing source layout. |
| R03 | Support independent choices of language, framework, editor, model, provider, runtime and coding agent. Support cloud and local tools, custom agents and browser chats, beginning with manual export. Subscription access is sufficient. APIs are optional. |
| R04 | Operate locally without a paid API, cloud account, database, daemon, embeddings or inference. Git enriches plain-file history. Users control external execution and disclosure. |
| R05 | Keep one concise AGENTS.md entry point. Generate compatibility pointers only for tools that require them. Use standard Agent Skills with progressive discovery. |
| R06 | Preserve requirements, architecture, decisions, conventions, current tasks, progress, known problems, mistakes, lessons and test evidence in open Markdown, JSON and Git. Record provenance, uncertainty and freshness. |
| R07 | Assemble selective, reproducible, task-aware context within an explicit budget. Support constrained local models and expose omissions. |
| R08 | Recover recorded state after usage limits, exhausted context, session loss, crashes, agent changes or editor changes. Reconcile saved state with current files and preserve uncommitted work. Recovery is limited to recorded artifacts. |
| R09 | Produce a fresh handoff with objective, acceptance, finished and unfinished work, decisions, modified files, issues, evidence and next action. |
| R10 | Scale process to risk. Support plans, specs, architecture review and independent human or agent evaluation when justified. Keep small changes inexpensive. |
| R11 | Integrate existing build, formatting, lint, type, unit, integration, architecture, security, regression and custom checks. Attach evidence to tested inputs and distinguish all incomplete outcomes. |
| R12 | Keep architecture rules readable and label executable enforcement. Preserve lessons, improve regression coverage and protect rules and acceptance criteria from silent weakening. |
| R13 | Use versioned ownership, compatibility checks and recoverable migrations to update infrastructure safely. Keep extensive engineering documentation specific to projects that need it. |
| R14 | Measure effectiveness reproducibly. Optional integrations can extend the core while leaving its offline workflow usable. |

### Default initialized project

| Path | Canonical responsibility |
|---|---|
| AGENTS.md | Instructions and navigation for agents |
| README.md | Human introduction and setup |
| .wefto/config.yaml | Configuration |
| .wefto/state.json | Task progress and verification |
| .wefto/memory.md | Durable knowledge without another canonical home |
| .wefto/manifest.json | Ownership, formats and migrations |

A pre-existing document retains its author's content. Additional files require an actual need. This repository's design documents describe development of Wefto itself. Projects of any domain can adopt the six-file baseline.

## Engineering constitution

1. **Universal and provider-independent.** Make core contracts usable across stacks, models, agents and editors.
2. **Local-first.** Complete the core workflow in the checkout.
3. **Minimal core.** Include only capabilities needed by the common workflow.
4. **Progressive complexity.** Introduce additional artifacts as their use becomes concrete.
5. **Deterministic operations first.** Prefer file inspection, text search and Git evidence before inference.
6. **Repository-first knowledge.** Store durable project facts where another session can find them.
7. **Single source of truth.** Reference each fact at its canonical location.
8. **Selective context loading.** Read the smallest relevant set within the requested budget.
9. **Persistent and recoverable state.** Leave an actionable record between units of work.
10. **Evidence-based verification.** Tie claims to checks and the tested inputs.
11. **Non-destructive defaults.** Preserve user files and uncommitted work.
12. **Open standards first.** Reuse established formats and protocols.
13. **Graceful degradation.** Report missing capabilities and continue supported operations.
14. **Security and privacy by design.** Minimize authority and data exposure.
15. **Human authority over critical decisions.** Escalate changes to approved architecture, protected rules and acceptance criteria.
16. **Backward compatibility and safe migrations.** Recognize versions, preview changes and retain recovery paths.
17. **Measurable effectiveness.** Define baselines and report observed results.
18. **No unnecessary infrastructure.** Add services or dependencies only for demonstrated needs.
19. **No silent architectural redesign.** Record the limitation, options and owner decision.
20. **No vendor lock-in in the core.** Keep provider SDKs and credentials at optional boundaries.
