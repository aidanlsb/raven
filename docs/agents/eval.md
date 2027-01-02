# Agent eval suite

The eval suite measures whether an agent can answer vault questions, and what
that costs. It also compares three retrieval setups so you can see whether
semantic search earns its place.

The suite lives under `eval/`. `make test` checks the fixture and grader. The
agent run is `make eval`, which CI does not call.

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
   Semantic search uses Magpie. Set `EVAL_EMBEDDINGS_ENDPOINT` if Magpie is not
   at `http://127.0.0.1:8182/v1`. The suite sends no API key.

In keyword and semantic modes, `rvn` is pinned to the temporary vault copy.
The runner gives the agent an isolated Raven config and an `rvn` wrapper that
always passes that vault path. The host's default vault is not used. Before
the first question, the runner asks the same wrapper which vault is current
and aborts if it is not the temporary copy.

The agent under test is always a local command in `EVAL_AGENT_CMD`. That
command handles its own auth. The eval suite does not take an API key.

The agent never sees the answer key. It works in a temporary copy of the
fixture vault that holds notes and vault config only. `eval/cases.yaml`,
reference queries, expected answers, required and forbidden facts, expected
sources, and categories stay outside that copy. List, read, grep, and `rvn`
cannot leave the copy. Paths that walk upward, absolute paths, and symlinks
are rejected. The prompt contains the question, the pinned date, and the tool
rules. It does not contain case metadata.

## Agent command contract

`EVAL_AGENT_CMD` runs once per question, with the working directory set to the
temporary vault. On Unix the runner uses `sh -c`. On Windows it uses `cmd /S /C`
and leaves quoted paths in the command unchanged.
The runner sets:

| Variable | Meaning |
|---|---|
| `EVAL_VAULT_PATH` | Absolute path of the temporary vault copy |
| `EVAL_QUESTION` | The plain-language question |
| `EVAL_REFERENCE_DATE` | Pinned date, `2026-03-18` |
| `EVAL_MODE` | `files`, `keyword`, or `semantic` |
| `EVAL_PROMPT` | Question, date, and tool rules, with no answer key |
| `EVAL_RVN` | Path to the pinned `rvn` wrapper, or empty in files mode |

The command must print JSON on stdout:

```json
{"answer":"...","sources":["type/doc/example.md"],"abstain":false}
```

Optional fields are recorded when the CLI reports them: `tool_calls`,
`query_calls`, `used_rql`, `input_tokens`, and `output_tokens`. If a field is
missing, the report stores `null`. The runner does not guess.

Example wrappers:

```bash
# A small local script that already speaks the contract
export EVAL_AGENT_CMD='python3 eval/wrappers/echo_agent.py'

# Claude Code, if the CLI is installed and already signed in
export EVAL_AGENT_CMD='claude -p "$EVAL_PROMPT"'

# Codex, if the CLI is installed and already signed in
export EVAL_AGENT_CMD='codex exec "$EVAL_PROMPT"'
```

Those CLIs often print prose rather than the JSON contract. Wrap them so the
last step extracts or asks for the JSON object. A wrapper may add the optional
stat fields when the CLI reports them.

## Grading

Counts, IDs, required facts, source paths, forbidden facts, and abstention are
graded with deterministic checks. A count may appear as its own integer or as
a number word from zero through twenty, so `14` does not satisfy `4`, and
`Four projects` does satisfy `4`. A required fact may list alternatives with
`|`, so `retried twice` can satisfy `retry twice|retried twice|retries twice`.
Name checks use word boundaries, so `Maya Chen` does not match
`Maya Chen-Lopez`. An abstention may say the vault does not record a field.
The grader flags an invented secret only when the answer asserts a value.
There is no LLM judge.

Pass or fail depends on the answer. In the `rvn` modes the report also records
whether the agent called `rvn query` on cases that have a reference query,
when the agent reports that fact. That rate is a separate metric. It is not a
pass condition.

Each finished case appends one JSONL row to the report and flushes it to disk
before the next case starts. A killed or crashed run keeps every completed
row. The row holds the git SHA, agent name, mode, pass flag, whether a
reference query exists (`has_rql` is true or false), whether the agent used
`rvn query`, tool-call count, input tokens, output tokens, and wall time.
Missing stats are `null`.

As each case finishes, the runner prints one progress line to stderr: mode,
case id, index and total for that mode, pass or fail, and elapsed time. When
the run ends, it reads the report file and prints a short table of pass rate,
RQL-use rate, and cost by mode and category.

`--resume` skips a case when the report already has a row for that mode and
case id. Use it to continue a stopped run against the same `--out` file. A
fresh run without `--resume` replaces the report.

`--regrade` reads an existing report, scores each stored answer against the
current cases, and writes the updated pass flags and reasons back to the same
file. It does not call the agent. Cost fields stay as recorded.

## How to run

Validate the fixture, cases, and reference queries without an agent.
`make eval-check` builds `rvn`, runs each reference query against the vault,
and fails if the result disagrees with the case:

```bash
make eval-check
```

Build `rvn`, set a local agent command, and run the suite:

```bash
make build
export EVAL_AGENT_CMD='python3 my_agent.py'
# optional: export EVAL_AGENT_NAME=my-agent
make eval
```

To include semantic mode, start Magpie and leave the default endpoint, or set
it:

```bash
export EVAL_EMBEDDINGS_ENDPOINT=http://127.0.0.1:8182/v1
make eval
```

Useful flags, passed through `EVAL_ARGS`:

```bash
make eval EVAL_ARGS='--modes files,keyword --out eval/out/report.jsonl'
make eval EVAL_ARGS='--resume --out eval/out/report.jsonl'
go run ./eval/cmd/eval --regrade --out eval/out/report.jsonl
```

Reports land in `eval/out/report.jsonl` unless you set `--out`.
