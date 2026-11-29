# Reproducible offline benchmarks

This directory pins reproducible offline evaluation fixtures and deterministic context-efficiency measurements following [verification](../verification.md#optional-empirical-evaluation).

## Deterministic context-efficiency measurements

Measured directly against this repository checkout using the compiled `wefto` executable (`wefto --json context export --budget-bytes N`):

- Combined raw size of canonical repository documentation and `.wefto/{memory.md,state.json}`: **404,840 bytes**
- `--budget-bytes 4096`: **4,080 bytes** (`omitted_count: 101`, strictly within budget, ~99.0% smaller than loading raw canonical docs/state)
- `--budget-bytes 8192`: **8,158 bytes** (`omitted_count: 90`, strictly within budget, ~98.0% smaller)
- `--budget-bytes 16384`: **16,302 bytes** (`omitted_count: 49`, strictly within budget, ~96.0% smaller)

## Paired software-outcome trials

- Raw pinned trials: [paired-trials.json](paired-trials.json) (6 paired synthetic trials across `baseline` and `wefto`, fixture `synthetic-v1`, 4,096-byte budget)
- Reproducible aggregate output: [aggregate-report.json](aggregate-report.json)

Reproduce the aggregate report locally offline:

```sh
wefto --json eval aggregate --input docs/benchmarks/paired-trials.json
```

## Limitations

- These local records measure deterministic software continuation and UTF-8 byte budgeting only.
- `agent_score` is explicitly recorded as `null` (`missing_agent_scores: 3` per condition) because live multi-model LLM agent trials require separate owner-authorized model/provider runs and are never fabricated.
