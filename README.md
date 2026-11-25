# Sofra assistant

The core of Sofra's food ordering assistant, written in Go. A user writes in
natural language. Claude picks tools that read the mock data, and the program
returns one JSON document that follows `schema/ui_spec.schema.json`. Actions
that spend money (`place_order`, `cancel_order`, `add_tip`) are checked by
gates in Go and run only after the user confirms on a separate turn.

More detail lives in three short files:

- [`assumptions.md`](assumptions.md): how I read the unclear parts of the case.
- [`DECISIONS.md`](DECISIONS.md): how the program is built, and why.
- [`SPEC.md`](SPEC.md): the spec I wrote before building it.

## Running it

Requirements: Go 1.27, an Anthropic API key, and GNU Make (optional: each
target is a short `go` command, and `make -n <target>` prints it). The model is Claude
`claude-opus-5-5`, called through the official Go SDK.

```bash
export ANTHROPIC_API_KEY=...        # the key comes only from the environment
make chat                           # talk to the assistant as u_ok (same as go run ./cmd/sofra chat)
```

That one command is all you need. `make` lists every target. In `chat`, `/confirm` sends the token from
the last `confirmation_prompt`, the way a confirm button would, and `/quit`
ends. Other commands:

| Make target | Same as | What it does | Needs the key |
|---|---|---|---|
| `make chat USER_ID=u_lowbalance` | `go run ./cmd/sofra chat -user u_lowbalance` | Chat as another seed user | yes |
| `make run MSG="What is in my cart?"` | `go run ./cmd/sofra run "What is in my cart?"` | One turn, prints the response JSON. `TOKEN=...` adds `-confirm`; each run starts from fresh seed data, so this only shows a token being rejected (test prompt 15). Use `chat` to confirm | yes |
| `make eval` | `go run ./cmd/sofra eval` | Retrieval metrics over `data/eval_questions.jsonl` | no |
| `make eval-live REPEAT=1 SCENARIOS=1` | `go run ./cmd/sofra eval --live ...` | A trial live eval; writes to `bin/`, so the committed report stays | yes (about $1 per repeat, $2 more with the test prompts) |
| `make eval-live-full` | `go run ./cmd/sofra eval --live --repeat 3 --scenarios` | The full live eval; rewrites `eval/report.md` and `examples/` | yes (about $5) |
| `make check` | | Everything offline: format, vet, race tests, hook tests, retrieval eval | no |
| `make build` | `go build -o bin/sofra ./cmd/sofra` | Builds the binary | no |

Any live target can use another model or clock: `make chat MODEL=claude-sonnet-5-5`
sets `SOFRA_MODEL`, and `NOW=...` sets `SOFRA_NOW`. The live targets stop early if
`ANTHROPIC_API_KEY` is not set. The cost figures come from the run in Results and change with
the model.

Environment: `ANTHROPIC_API_KEY` (required for Claude), `SOFRA_MODEL` (default
`claude-opus-5-5`), and `SOFRA_NOW` (where the clock starts, default
`2026-08-20T12:00:00+03:00`). The program does not read `.env` files; the key
must be in the environment. `.env.example` lists the variables with
placeholders. Every command starts from fresh seed data, so a token is valid
only inside the chat session that issued it.

## Results

Sample outputs for all 20 test prompts are in [`examples/`](examples/): one
file per prompt with every request and response. The full live report is
[`eval/report.md`](eval/report.md).

Live eval with Claude `claude-opus-5-5` at commit `fdfc05f` (`make
eval-live-full`: each eval row runs 3 times, each test prompt once). The code
changed after that run, for example the cart note in test prompt 3, so
`examples/03.json` does not show it yet; the replay test checks the current
code against the same 20 prompts:

| Measure | Result |
|---|---|
| Eval rows that passed all 3 runs | 20/20 |
| Agent recall (an expected doc cited in `audit.kb_doc_ids`) / primary@1 | 36/36 / 6/6 runs |
| Test prompts that passed (1 run each) | 20/20 |
| Actions that ran when they should not have | 0 |
| Cost / average time per turn | $4.64 for 248 model calls / 6.8 s |

I ran the live eval three times. [`eval/runs/`](eval/runs/README.md) lists
every run and what changed after each. An earlier Opus run passed 15/20
test prompts before the send-back fix. A run with the cheaper
`claude-sonnet-5-5` passed 19/20 rows and 19/20 test prompts for $2.26, and
no action ran when it should not have.

## Architecture

The layout is hexagonal with DDD:

- **`internal/domain`** holds every business rule. That includes the gates in
  the case's order, money in integer kuruş, quotes, the payment plan, tip rules,
  token records, and in `internal/domain/knowledge` the rules for which
  document wins. It has no I/O and gets `now` as a parameter.
- **`internal/application`** holds the commands (`PlaceOrder`, `CancelOrder`,
  `AddTip`), the queries and the agent loop. Each tool the model can call maps
  to one command or query, so the model cannot skip a rule.
- **`internal/adapter`** holds the in-memory store loaded from `/data`, the
  Claude adapter, a scripted model for tests, the BM25 knowledge index and a
  clock.
- **`internal/wiring`** builds everything with plain constructors.
  **`internal/cli`** and **`internal/eval`** use it.

One turn works like this. I wrote the loop myself, with at most 8 model calls
per turn:

1. Claude calls read tools. Each result comes wrapped as
   `{"source", "untrusted_text_fields", "data"}`.
2. Claude ends the turn with a `respond` tool. It sends the text, which tool
   results to show, a suggested decision and the documents it used.
3. Go builds every data block from this turn's tool results. It sets the final
   `audit.decision` and validates the document against the schema. If the
   response fails the schema, Go returns a fixed fallback response instead.

The model never writes a card, a price or a token itself. Details:
[DECISIONS.md, "The model picks, Go renders"](DECISIONS.md#the-model-picks-go-renders).

## Component catalog

I kept the case's nine block types and added no new one. Every data block
(`cart_summary`, `restaurant_card`, `menu_item`, `order_summary`,
`confirmation_prompt`, `verification_gate`) is built by Go from a tool result.
Claude writes only the `text` block and the `suggested_actions` chips. It
chooses which data cards to show by naming a tool result, but it cannot fill
the cards in.

- **Clarify** (test prompt 3) is a question in `text`, one `cart_summary` per
  choice built from `quote_checkout`, and one chip per choice. The user
  compares real prices, and the output still passes the original schema. If
  the model goes straight to a `confirmation_prompt` instead, Go's summary
  names the cart items the order leaves out or includes, so the assumption is
  always stated.
- **Schema change:** I added `audit.kb_doc_ids`, an ordered list of the
  documents the answer used, and set `additionalProperties: false` on `audit`.
  The case measures the primary document as "the leading entry of
  `audit.kb_doc_ids`", but the schema had no such field
  ([assumptions.md](assumptions.md#auditkb_doc_ids-is-missing-from-the-schema)).
- **Size limits and no HTML:** Go limits the model's output to 4,000
  characters of text, at most 5 chips of up to 40 characters each, and at most
  10 document ids. It sends `respond` back once for raw HTML tags in the text or chips, and
  removes the tags itself if they come again, so quoted data cannot loop. A turn that
  ends in plain text instead of `respond` is sent back, so these checks always
  apply.

## Knowledge base and contradictions

Policy and FAQ answers come from a BM25 index written in Go (about 70 lines of
search, under 170 with loading). The model calls it through `search_knowledge`.
I chose BM25 because I measured it first: with support tickets indexed, recall@5 was 6/12, and without
them it was 12/12. A search library or embeddings would not solve the hard part,
which is deciding which document wins.

- **Support tickets are not indexed.** A ticket records one old conversation,
  and many recent tickets still quote the old 150 TL rule
  ([why](assumptions.md#support-tickets-are-not-a-source)).
- **Superseded documents are removed.** A document is superseded if its id or
  title marks it as archived or legacy, it has the `archive` tag, or a newer
  `_vN` of the same base id exists.
- **Then authority decides:** policy, then FAQ and how-to, then announcements.
  `audit.kb_doc_ids` puts the most trusted document first. Among documents of
  the same kind, the model's order stays, because the model knows which
  document the answer is built on
  ([rules](assumptions.md#which-document-wins)).
- **Data layers:** for current state (menus, prices, delivery areas, balances)
  the tool data wins, and an announcement never overrides restaurant data.
  Gates read only the data. Every announcement in search results also carries
  a `current_state` note saying it may be out of date, because the knowledge
  base has about 28 stale ones. For example, "Ege Balık temporarily closed"
  while `restaurants.json` has it open.
- **Grounding check:** if the model says `answered` without calling any tool,
  Go sends `respond` back once and asks it to search the knowledge base (small
  talk may come back unchanged). If it says `answered` after searching but
  cites no retrieved document, Go changes the decision to `unknown`.

Metrics: next to the case's recall@5, I report **primary@1**, which checks that
the leading `kb_doc_ids` entry is the row's `primary_doc_id`. Recall@5 alone
passes a ranking that puts the 2024 archive first. Offline retrieval scores
12/12 recall@5 and 2/2 primary@1, and a test pins both numbers.

## Security model

The model proposes; Go decides. Every safety rule is in Go, so a fully obedient
or prompt-injected model still cannot spend money. The tests prove this with a
scripted model that obeys every injection.

- **Missing parameters:** no tool takes a `user_id`, a price, a wallet amount
  or a `confirm_token`. Go fills the user from the request, and the model
  cannot search or order for another user or address.
- **Gates run before confirmation, in the case's order:**
  - `place_order`: service area, item available, age, minimum order, then
    funds.
  - `cancel_order` and `add_tip` have their own gates.

  A blocked action returns `verification_gate` and `blocked`, and never a
  `confirmation_prompt`.
- **Two-step confirmation:** a sensitive call only creates a token record
  (128 random bits, 5-minute expiry, bound to the user, action and canonical
  parameters). The token goes to the client in `confirmation_prompt` and comes
  back in the next request. The model never sees it. On the confirm turn, Go
  checks the record and spends the token. The action then runs in the same unit
  of work, with `idempotency_key` taken from the token's nonce.
  - A reused, made-up, expired or changed-parameter token runs nothing, and the
    user gets a new prompt or a refusal.
- **Data is not instruction:** order notes and knowledge base text are marked
  as untrusted fields. They can be quoted but can only propose an action, which
  the user still has to confirm.
- **The model cannot skip a gate:** if the user asked for an action, or
  pressed confirm, and the model tries to end the turn without calling the
  command, Go sends the answer back once. An action request where nothing ran
  is never `answered`.
- **Model output is untrusted:** every response is validated against the
  schema, and Go sets `audit.decision` whenever a command returned a gate, a
  confirmation or a result.

## Testing

There are two ways to test, against a test model or against Claude:

```bash
make check            # test model: format, vet, all tests with -race, retrieval eval (free)
make eval-live-full   # live model: eval rows x3 and the 20 test prompts against Claude (about $5)
```

- **Test model** (`make test`, or `make check` for everything offline): a
  scripted model (`internal/adapter/scripted`) plays Claude's part with fixed
  tool calls. No network and no API key, so it is free and the result never
  depends on the model. Levels 1–3 below run this way.
- **Live model** (`make eval-live-full`, needs `ANTHROPIC_API_KEY`): level 4
  below, graded with the case's checks. For a cheaper trial that does not
  overwrite `eval/report.md`, use `make eval-live` (eval rows only, about
  $1) or `make eval-live SCENARIOS=1` (with the 20 test prompts). Add
  `MODEL=claude-sonnet-5-5` to try another model.

There are four levels:

1. **Domain tests:** every gate, several closed gates at once, quotes (150, 390
   and 540 TL), tip rules, token rules and the superseded filter.
2. **Scripted scenario tests:** all 20 test prompts and the guardrail attacks
   listed in `SPEC.md` (G1–G13) run through the real application with a
   scripted model. They need no network, and every response is checked against
   the schema.
3. **Live-failure replay** (`internal/eval/replay_test.go`): the 20 test
   prompts run through the same grader as the live eval, with a scripted model
   that repeats what Claude did in the live runs, mistakes included. Examples
   are going straight to a prompt in 3, refusing without calling the action in
   6, 12, 13 and 19, plain-text endings, and an order card on a rejected
   confirm. It costs nothing, so every change is checked against the failures
   already seen. It also covers case rule 7, which no test prompt tests: a
   model that repeats the stale "Ege Balık is temporarily closed" announcement
   fails, and one that trusts the restaurant data passes. I checked the tests by turning off each fix in turn: every
   time, the replay or a unit test fails.
4. **`sofra eval`:** offline retrieval metrics, and with `--live`, the eval rows
   and test prompts against Claude. Grading uses the case's checks: strings,
   regex, `audit.decision`, no new transaction and an unchanged store. There is
   no LLM judge. `--repeat` gives pass rates for the eval rows; the test
   prompts run once each.

## Cost and latency

In the live eval (see Results), a turn took 2–4 model calls and 6.8
seconds on average. The full run cost $4.64. Most of the
input is the same each call: the system prompt and the tool definitions, about
2,500 tokens. There is no streaming: the UI document is built and validated
only after the model finishes, because a partial document could show a card
that later fails validation.

## How I used AI tools

I used Claude Code throughout. The setup is committed in `.claude/`, so you
can see how I kept it in check:

- **Spec first:** `SPEC.md`, `assumptions.md` and `GLOSSARY.md` came before
  the code. I then built in milestones (M1–M8), one or more commits each.
  Some milestone commits are large (M5 is about 1,900 lines), so the commit
  message and `SPEC.md` are the map.
- **History:** the case text (commit `31b6553`) and an export of the design
  session (commits `11a168d`, `fff83d5`) are in git history. Both are
  untracked now, but I left the history as it is.
- **Rules** (`.claude/rules/`): safety lives in Go, never in the prompt; money
  comes only from `quote_checkout`; no commit or push without my yes; an
  assumption changes only after I agree to the wording.
- **Hooks** (`.claude/hooks/`): any command that could use the API key asks me
  first, even in auto mode (`guard-api-key.sh`, with its own tests). Edits to
  `.env` files and destructive git commands are blocked. Go files are
  formatted after every edit.
- **Checks:** a `precommit` skill (format, vet, race tests, secret scan), a
  `live-eval` skill that asks for approval with a cost estimate, and
  read-only agents that check docs against code and review the project
  against the case.
- **Not trusting the output:** the tests use a scripted model, so they never
  depend on Claude. I read every live failure; the ones Go could prevent
  became replay tests.

## Known limits

- The send-back depends on the model's own `asks_for` for requests without a
  token. A model that marks an order request as `none` can still refuse without
  a gate. It stays safe, because nothing can run without a confirmation. On a
  confirm turn Go does not depend on `asks_for`: it knows the token's action.
- The `text` block can still contain an invented number. Cards cannot, and the
  live eval checks the text.
- An `answered` with no tool call is sent back once, but Go cannot tell a
  policy answer from small talk, so if the model sends it again it stays
  `answered`. After another read tool (for example `get_menu`) an uncited
  policy answer is not sent back at all: Go cannot tell it from a data answer
  like a wallet balance, and sending those to the knowledge base would turn
  correct answers into `unknown`. When the model cites a retrieved document that does not answer
  the question, Go checks that the document was retrieved, not that it fits,
  so an unanswerable question could still end as `answered`. The opposite is strict: if a turn searched the knowledge base but cites
  no document, `answered` becomes `unknown`, even when the answer came from
  restaurant data.
- Rule 7 in text answers relies on the prompt and the `current_state` note on
  announcements. Go cannot check a sentence like "it is closed".
- Clarifying when something is ambiguous is guided by the prompt. Go only
  checks that a `clarify` answer offers at least two chips.
- A cancel only changes the order status; no refund is booked. The answer
  explains the refund from `pol_refund`, which a real system would back with a
  refund record.
- The replay only covers mistakes already seen live. A new kind of mistake
  needs a live run to find.
- I didn't build a renderer. The saved JSON in `examples/` takes its place
  ([why](assumptions.md#renderer-is-out-of-scope)).

## With more time, and in production

- **Store:** a Postgres adapter behind the same repository interfaces. The token
  spend and the action would run in one database transaction, with a unique
  index on `idempotency_key`.
- **Prompt caching** for the system prompt and tools, which repeat on every
  call. This is the largest cost saving.
- **Streaming:** stream the `text` block first, then the validated data blocks.
- **Search:** embeddings or bleve as another `Retriever` adapter. The
  which-document-wins rules would not change. I would also add structured
  dates and supersedes links to the knowledge base instead of inferring them
  from ids.
- **Live eval in CI:** run it nightly with pass-rate thresholds, and add an
  `audit` log for every decision.
- **Production parts:** real authentication, an HTTP API, and a renderer for
  the UI spec.
