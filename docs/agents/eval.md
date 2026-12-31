# Agent eval suite

The eval suite measures whether an agent can answer vault questions, and what
that costs. It also compares three retrieval setups so you can see whether
semantic search earns its place.

The suite lives under `eval/`. `make test` checks the fixture and grader. The
model run is `make eval`, which CI does not call.

## What it contains

The fixture vault is a synthetic studio called Northline. It has 100 Markdown
notes across seven types: person, project, meeting, decision, issue, doc, and
daily. Notes link to each other and carry traits such as `@due` and `@todo`.

The vault includes deliberate traps:

- superseded decisions, such as Stripe before Adyen
- near-duplicate names, such as Maya Chen and Maya Chen-Lopez, and Harbor and
  Harborlight
- answer notes whose wording differs from the question

Date-relative questions use a pinned reference date, `2026-03-18`, stored in
`eval/REFERENCE_DATE`. The runner tells the agent that this is today.

`eval/cases.yaml` holds 45 plain-language questions:

| Category | Count | What it tests |
|---|---|---|
| structured | 12 | filters, counts, traits, and field values |
| multi-hop | 10 | answers that need more than one note |
| vocabulary-gap | 8 | questions that share few words with the answer note |
| latest-state | 8 | current facts that contradict older notes |
| abstention | 7 | questions the vault does not answer |

Each case lists required facts, expected source paths, and forbidden facts
from stale distractors. Cases that RQL can answer also carry one or more
reference queries. That includes structured counts and filters, trait queries,
link traversal, latest-state checks where fields support them, and the
RQL-answerable steps of multi-hop cases.

## Modes

The runner copies the vault and asks the same questions in three modes:

1. **files.** The agent may list, read, and grep Markdown. `rvn` is not
   available.
2. **keyword.** The agent may also call `rvn query`, `rvn search --mode keyword`,
   `rvn read`, `rvn backlinks`, `rvn outlinks`, and `rvn objects`.
3. **semantic.** Same `rvn` tools, with search left on its default hybrid mode.
   This mode needs an embeddings endpoint. If none is set, the runner skips it
   and records the skip.

The built-in agent is a tool-calling loop against an OpenAI-compatible chat
API. You can instead point `EVAL_AGENT_CMD` at another coding agent. That
command receives the vault path, mode, question, and reference date in the
environment and must print the JSON answer.

The agent never sees the answer key. It works in a temporary copy of the
fixture vault that holds notes and vault config only. `eval/cases.yaml`,
reference queries, expected answers, required and forbidden facts, expected
sources, and categories stay outside that copy. List, read, grep, and `rvn`
cannot leave the copy. Paths that walk upward, absolute paths, and symlinks
are rejected. The prompt contains the question, the pinned date, and the tool
rules. It does not contain case metadata.

## Grading

Counts, IDs, required facts, source paths, forbidden facts, and abstention are
graded with deterministic checks. A count must appear as its own integer, so
`14` does not satisfy `4`. Name checks use word boundaries, so `Maya Chen`
does not match `Maya Chen-Lopez`.

Free-form synthesis cases can also go through a small LLM judge when you pass
`--judge`. The judge does not replace the deterministic checks.

Pass or fail depends on the answer. In the `rvn` modes the report also records
whether the agent called `rvn query` on cases that have a reference query.
That rate is a separate metric. It is not a pass condition.

Each case writes one JSONL row with the git SHA, model, mode, pass flag,
whether a reference query exists, whether the agent used `rvn query`,
tool-call count, input tokens, output tokens, and wall time. The runner then
prints a short table of pass rate, RQL-use rate, and cost by mode and
category.

## How to run

Validate the fixture, cases, and reference queries without a model.
`make eval-check` builds `rvn`, runs each reference query against the vault,
and fails if the result disagrees with the case:

```bash
make eval-check
```

Build `rvn`, set a chat model, and run the suite:

```bash
make build
export EVAL_LLM_MODEL=gpt-4.1-mini
export EVAL_LLM_API_KEY=...
# optional:
# export EVAL_LLM_BASE_URL=https://api.openai.com/v1
make eval
```

To include semantic mode, point the runner at an embeddings endpoint that
speaks Raven's `/embeddings` contract:

```bash
export EVAL_EMBEDDINGS_ENDPOINT=http://localhost:8080/v1
# optional: export EVAL_EMBEDDINGS_API_KEY_ENV=EMBEDDING_API_KEY
make eval
```

Useful flags, passed through `EVAL_ARGS`:

```bash
make eval EVAL_ARGS='--modes files,keyword --judge --out eval/out/report.jsonl'
```

To drive a different agent:

```bash
export EVAL_AGENT_CMD='python3 my_agent.py'
make eval
```

The external command should read `EVAL_VAULT_PATH`, `EVAL_MODE`,
`EVAL_QUESTION`, `EVAL_REFERENCE_DATE`, and `EVAL_RVN`, then print:

```json
{"answer":"...","sources":["type/doc/example.md"],"abstain":false,"tool_calls":4,"used_rql":true,"input_tokens":1200,"output_tokens":180}
```

Reports land in `eval/out/report.jsonl` unless you set `--out`.
