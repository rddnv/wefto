# Architecture decision records

Accepted direction comes from the product owner's initialization brief. Specified implementation defaults can evolve through a recorded, compatible revision. An owner decision is required to reverse approved architecture. Evidence from other harnesses motivates design choices and does not establish Wefto performance.

## ADR-001

**Go modular monolith · Accepted by owner.** Context: one portable local CLI must work across three operating systems. Alternatives considered: separate background services, an editor plugin as the core, or one platform-specific executable per target built from the same Go code. Selected: the Go executable with small internal boundaries. Evidence: approved R01 and R04. Trade-off: filesystem and process behavior must be tested on each supported OS. Consequence: optional clients and adapters depend inward.

## ADR-002

**Repository-first durable state · Accepted by owner.** Context: a fresh agent needs project facts and partial progress after session loss. Alternatives: rely on chat transcripts, use a mandatory database, or store human-readable files and Git evidence. Selected: Markdown for prose, JSON for progress and ownership, YAML for configuration, and Git when available. Evidence: repository navigation and incremental handoff artifacts are documented practices. Trade-off: explicit write coordination and stale-state detection are necessary. Consequence: keep bootstrap navigation short and make changed-state comparisons reproducible. [OpenAI harness engineering](https://openai.com/index/harness-engineering/), [Anthropic long-running agents](https://www.anthropic.com/engineering/effective-harnesses-for-long-running-agents)

## ADR-003

**Selective deterministic context · Accepted by owner.** Context: different tools have different context budgets. Alternatives: export all documents, require semantic indexing, or select by references, changes, terms and task. Selected: deterministic selection with optional future enrichment. Evidence: long-context retrieval performance in the cited experiments varied with relevant information position, and context engineering emphasizes selective retrieval. Trade-off: lexical matching can miss conceptual relationships. Consequence: expose provenance, omissions and explicit references, then measure relevance on pinned fixtures. [Lost in the Middle](https://aclanthology.org/2024.tacl-1.9/), [Anthropic context engineering](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)

## ADR-004

**Universal entry point and optional adapters · Accepted by owner.** Context: users switch agents, including browser tools. Alternatives: separate canonical instructions per model, hosted inference orchestration, or common files and capability-scoped adapters. Selected: AGENTS.md with manual exchange first and standard Agent Skills. Evidence: the published formats provide an instruction entry point and progressive skill discovery. Trade-off: manual users transfer context themselves. Consequence: document distinct file, CLI, protocol and runner privileges. [AGENTS.md](https://agents.md/), [Agent Skills](https://agentskills.io/)

## ADR-005

**Actual evidence and proportionate review · Accepted by owner.** Context: self-reported completion cannot establish code correctness. Alternatives: always require an independent evaluator, trust the implementer, or combine deterministic checks with risk-based review. Selected: state-bound evidence and optional independent evaluation. Evidence: research studied how agent-facing tool interfaces affect work and how explicit criteria support evaluation. Trade-off: empirical comparisons require controlled inputs and repeated observations. Consequence: specify observable commands and preserve reviewer findings separately from test outcomes. [SWE-agent](https://arxiv.org/abs/2405.15793), [Anthropic harness design](https://www.anthropic.com/research/harness-design-long-running-apps)

## ADR-006

**Distribution license · Accepted by owner (Apache 2.0).** Context: public open-source distribution is approved, and a release needs an explicit license. Alternatives: Apache 2.0 or another owner-selected open-source license. Selected: Apache License 2.0. Evidence: explicit owner approval during Batch 15 (`15.c`). Trade-off: Apache 2.0 provides explicit patent grant and permissive redistribution terms with attribution/notice preservation. Consequence: [LICENSE](../LICENSE) is committed at the repository root and referenced by release manifests; public tagging and archive publishing remain explicit owner actions.

## ADR-007

**Version-one wire and persistence defaults · Specified engineering decision.** Context: independent implementations need consistent parsing, conflict behavior and budgets. Alternatives: token counts tied to a provider, implicit overwrites and unversioned output. Selected: versioned JSON, a hard UTF-8 export byte budget, optimistic revision checks plus serialized writers, and journaled multi-file updates. Evidence: these meet R04, R07 and R13 with local primitives. Trade-off: byte counts only approximate model capacity and atomic file operations vary by filesystem. Consequence: qualify native filesystems in acceptance tests, fail closed on unsupported durability semantics, and revisit protocol details with evidence.

## Open implementation assumptions

| Item | Current assumption | Resolution point |
|---|---|---|
| Go module identity and toolchain | Batch 01 uses local module path `wefto` and minimum Go 1.24.3, verified with the installed toolchain. Public module identity remains open. | Confirm public module identity before distribution. |
| Filesystem support | Local native filesystems are the initial durability target. Shared network mounts and cross-host locking have no qualified guarantee. | Batch 02 qualifies primitives per OS; Batch 11 qualifies migration recovery. |
| Optional protocol and runtime support | Supported versions and permissions must be established with actual peers. | Batch 12 publishes the tested capability matrix. |
| Distribution coverage | The three target operating systems are approved. CPU architectures, packaging and signing remain open. | Batch 15 records the support matrix and native evidence before claiming support. |
