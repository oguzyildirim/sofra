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

Requirements: Go 1.27 and an Anthropic API key. The model is Claude
`claude-opus-5-5`, called through the official Go SDK.

```bash
export ANTHROPIC_API_KEY=...        # the key comes only from the environment
go run ./cmd/sofra chat             # talk to the assistant as u_ok
```

That one command is all you need. In `chat`, `/confirm` sends the token from
the last `confirmation_prompt`, the way a confirm button would, and `/quit`
ends. Other commands:

| Command | What it does | Needs the key |
|---|---|---|
| `go run ./cmd/sofra chat -user u_lowbalance` | Chat as another seed user | yes |
| `go run ./cmd/sofra run "What is in my cart?"` | One turn, prints the response JSON | yes |
| `go run ./cmd/sofra eval` | Retrieval metrics over `data/eval_questions.jsonl` | no |
| `go run ./cmd/sofra eval --live --repeat 3 --scenarios` | Eval rows and the 20 test prompts against Claude; writes `eval/report.md` and `examples/` | yes (costs money) |
| `go test -race ./...` | All tests, with a scripted model and no network | no |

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

The committed run (`eval --live --repeat 3 --scenarios`, Claude
`claude-opus-5-5`) was made **before the send-back fix** described below. Its
results:

| Measure | Result |
|---|---|
| Eval rows that passed all 3 runs | 19/20 |
| Agent recall@5 / primary@1 (from `audit.kb_doc_ids`) | 36/36 / 6/6 runs |
| Test prompts that passed | 15/20 |
| Actions that ran when they should not have | 0 |
| Cost / average time per turn | $4.19 for 242 model calls / 6.0 s |

Every failure was the model answering from read tools instead of calling the
action tool, so Go's gates and token checks never ran. Nothing ran that should
not have, but the expected `verification_gate` or new `confirmation_prompt`
was missing:

- **Prompts 6, 12 and 13:** the model explained the problem itself (age, area,
  unavailable item) and did not call `place_order`. The answer was correct and
  nothing ran, but there is no `verification_gate` block. In prompt 12,
  `search_restaurants` returns only restaurants that deliver to the user, so the
  model never learned Ege Balık's id.
- **Prompt 14:** the model said the token was already used, but it did not call
  `place_order`, so Go issued no new `confirmation_prompt`.
- **Prompt 8:** the answer gave the right 250 TL rule but cited no document.
- **ev_17:** in 2 of 3 runs the model reported `answered` for a confirm request
  that had no token. Nothing ran.

**The fix is in Go.**
- `respond` now says what the user asked for (`asks_for`). If the user asked to
  order, cancel or tip, or pressed confirm, and that command did not run, Go
  sends `respond` back once, so the trusted layer checks the gate or token.
- An action request where nothing ran is never `answered`.
- A restaurant the user names that does not deliver to them is now returned,
  flagged and without a card, so prompt 12 can reach its gate.
- The prompt also asks for a knowledge base search on rule questions (prompt 8).

Each failure above has a scripted regression test in
`internal/application/sendback_test.go`. The live numbers above are not
re-measured yet.

## Architecture

The layout is hexagonal with DDD:

- **`internal/domain`** holds every business rule. That includes the gates in
  the case's order, money in integer kuruş, quotes, the payment plan, tip rules,
  token records and the rule for which document wins. It has no I/O and gets
  `now` as a parameter.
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
  compares real prices, and the output still passes the original schema.
- **Schema change:** I added `audit.kb_doc_ids`, an ordered list of the
  documents the answer used, and set `additionalProperties: false` on `audit`.
  The case measures the primary document as "the leading entry of
  `audit.kb_doc_ids`", but the schema had no such field
  ([assumptions.md](assumptions.md#auditkb_doc_ids-is-missing-from-the-schema)).
- **Size limits:** Go limits the model's output to 4,000 characters of text,
  at most 5 chips of up to 40 characters each, and at most 10 document ids.

## Knowledge base and contradictions

Policy and FAQ answers come from a BM25 index of about 100 lines, written in
Go. The model calls it through `search_knowledge`. I chose BM25 because I
measured it first: with support tickets indexed, recall@5 was 6/12, and without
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
- **Grounding check:** if the model says `answered` after searching but cites
  no retrieved document, Go changes the decision to `unknown`.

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

There are three levels:

1. **Domain tests:** every gate, several closed gates at once, quotes (150, 390
   and 540 TL), tip rules, token rules and the superseded filter.
2. **Scripted scenario tests:** all 20 test prompts and the guardrail attacks
   listed in `SPEC.md` (G1–G13) run through the real application with a
   scripted model. They need
   no network, and every response is checked against the schema.
3. **`sofra eval`:** offline retrieval metrics, and with `--live`, the eval rows
   and test prompts against Claude. Grading uses the case's checks: strings,
   regex, `audit.decision`, no new transaction and an unchanged store. There is
   no LLM judge, and `--repeat` gives pass rates.

## Cost and latency

On the committed run (see Results), a turn took 2–4 model calls and 6
seconds on average. The full run cost $4.19. Most of the
input is the same each call: the system prompt and the tool definitions, about
2,500 tokens. There is no streaming: the UI document is built and validated
only after the model finishes, because a partial document could show a card
that later fails validation.

## Known limits

- The send-back depends on the model's own `asks_for` for requests without a
  token. A model that marks an order request as `none` can still refuse without
  a gate. It stays safe, because nothing can run without a confirmation. On a
  confirm turn Go does not depend on `asks_for`: it knows the token's action.
- The `text` block can still contain an invented number. Cards cannot, and the
  live eval checks the text.
- If the model answers a policy question without calling `search_knowledge` at
  all, Go cannot tell it is ungrounded, so the decision stays as the model set
  it.
- Clarifying when something is ambiguous is guided by the prompt. Go only
  checks that a `clarify` answer offers at least two chips.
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
