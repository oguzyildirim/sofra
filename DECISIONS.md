# Decisions

How the program is built, and why.

### Hexagonal layout with DDD

**Decision:** Business rules live in `internal/domain` as aggregates (`User`,
`Restaurant`, `Cart`, `Order`, `Confirmation`), value objects (`Money`,
`Quote`) and domain services (`Checkout`, `OrderGates`, `CurateKnowledge`,
`Authority`).
`internal/application` holds commands (`PlaceOrder`, `CancelOrder`, `AddTip`),
queries and the assistant loop. Adapters live in `internal/adapter`. The domain
has no I/O and gets `now` as a parameter.

**Why:** The money and safety rules are the core of the case. Inside
aggregates, each rule is written in one place and tested without an LLM. Every
tool the model can call maps to one command or query, so the model cannot skip
a rule.

**Trade-off:** There are 5 repository interfaces with only one adapter (in
memory). They cost a little code, but tests use the real in-memory store, not
mocks.

**Extending:** A Postgres store is a new adapter; domain and application do not
change.

### Money is integer kuruş

**Decision:** `Money` is an `int64` amount in kuruş (1 TL = 100 kuruş). The
JSON output turns it back into TL.

**Why:** Money checks like `wallet >= total` and `subtotal >= 250` must be
exact. Floats can make small rounding errors. Totals come only from
`Checkout.Quote`; `PlanPayment` only splits a total between wallet and card.
One item's quantity is capped at 99, so `price × qty` can never overflow
`int64`.

### Claude with my own agent loop

**Decision:** Claude `claude-opus-5-5` through the official Go SDK, behind the
`Model` port. I wrote the loop myself (max 8 model calls per turn) instead of
using a hosted agent or the SDK's Tool Runner.

**Why:** Between model calls the loop must run our trusted Go code, and tests
must swap Claude for a scripted fake at the same place. A loop that runs
outside our process could not use our in-memory store or the fake model.

**Extending:** Another provider is one new adapter that implements `Model`.

### The model never holds the confirm_token

**Decision:** The model's sensitive tools have no `confirm_token` parameter.
The token goes to the user in `confirmation_prompt` and comes back in
`Request.ConfirmToken`; application code passes it to the command.

**Why:** The case says verification belongs to the trusted layer. If the model
never carries the token, an injected instruction or a model mistake cannot
confirm an action, and an action cannot run in the same turn it was proposed.

**Trade-off:** The user cannot confirm by typing a token in chat; the client
must send it.

### The model picks, Go renders

**Decision:** The model ends each turn with a `respond` tool: text, which tool
results to show, and a suggested decision. Go builds every data block from the
tool results of the current turn and sets the final `audit.decision`.

**Why:** A price or token can't be invented in a card if the model never writes
the card. The `text` block can still contain an invented number, so the eval
checks those.

When a command returned a gate, a confirmation or a result, Go sets
`audit.decision`. Otherwise the model suggests one and Go checks it (for
example, `answered` needs a KB document that was really retrieved). At most one
sensitive command runs per turn.

`respond` also says what the user asked for (`asks_for`: order, cancel, tip
or none). If the user asked for an action, or pressed confirm, and its command
did not run, Go sends `respond` back once. In the live run the model often
refused on its own after reading the menu, so the gate never ran. Now the
trusted layer always decides, and an action request where nothing ran is never
`answered`. A turn that ends in plain text instead of `respond` is sent back
the same way, because plain text would skip these checks. Raw HTML in the
text or chips is sent back once; if it comes again, Go removes the tags. The eval measures `audit.decision` on its own,
so it must match what really happened in the trusted layer.

The model also maps words to data values: `search_restaurants` takes a cuisine
from the list in the data (for "pizza", Italian), and Go filters by the user's
district and sorts by rating. A name search alone would miss Napoli Fırın.
The text `q` matches restaurant names and menu item names, so "margherita" also
finds both Italian places.

### Clarify with existing blocks

**Decision:** When the user must choose, the answer is a question in `text`,
one `cart_summary` for each choice, and the choices as `suggested_actions`
chips. I do not add a new block type.

**Why:** In test prompt 3 the choice changes the amount. Go builds each
`cart_summary` from `quote_checkout`, so the user compares grounded prices, and
the output still passes the original schema.

**Trade-off:** The cards have no labels, so the text and chips must name the
choices in the same order. Asking is up to the model, so in a live run it once
went straight to a prompt. Go therefore also states the assumption in every
order summary: which cart items it leaves out or includes.

### BM25 written in Go, no search library

**Decision:** About 75 lines of BM25 search (k1=1.2, b=0.75) over policy, FAQ,
how-to and announcement documents, with a small authority weight. The model
calls it through the `search_knowledge` tool.

**Why:** I measured it first: with tickets, recall@5 was 6/12; without them,
12/12. The main Go search library, bleve, has 28 direct dependencies and is
built for millions of documents; small BM25 packages have almost no users. The
hard part, deciding which document wins, is my own code either way.

**Extending:** bleve or embeddings would be a new `Retriever` adapter; the
rules for which document wins stay in the domain.

### Token records live in the Store

**Decision:** `confirm_token` records are saved in the same store as orders
and wallets. Spending a token and running the action happen in one step.

**Why:** The case says the token and `idempotency_key` are two views of one
server-side record. If they were in two places, a failure between the two
writes could run an order twice or lose it.

A token is 128 random bits; it is valid only if its record exists, is
`pending`, has not expired, and its canonical parameters match. I don't sign
tokens, because the record already gives every guarantee. A user has at most
one pending token per action: issuing a new confirmation voids the older ones.
A token is good for one confirm turn: if its action does not run in that turn,
it is voided.

### Safety by missing tools

**Decision:** No tool takes a `user_id`, a token, a price or a wallet amount.
Go fills the user from the request, and no tool can change prices or balances.
`search_restaurants` also leaves out the case's `near_district`: Go always uses
the user's own district, so the model cannot search for another address. A
restaurant the user names that does not deliver to them is still returned,
flagged `delivers_to_you: false` and without a card, so `place_order` can
stop at the `out_of_service_area` gate.

**Why:** An injected note or a model mistake can only propose an action, and
the user must confirm it on another turn. I don't depend on the prompt to stop
injection.

**Trade-off:** The prompt still says data is not instruction, but tests prove
safety with an adversarial fake model that obeys every injection.

### Four levels of tests

**Decision:** Domain tests, scripted scenario tests and a replay of live
failures run in `go test` with no network. Only `sofra eval --live` calls Claude. Grading uses the case's string,
decision and state checks, with no LLM judge.

**Why:** The safety guarantees must hold even for a model that obeys every
injection, so they are proven with a scripted worst-case model. The live eval
then measures answer quality, which is the only part that depends on Claude.

Between live runs, a replay test (`internal/eval/replay_test.go`) runs the 20
test prompts through the same grader, with a scripted model that copies what
Claude did live, mistakes included. I checked the tests by turning off each fix in
turn: every time, the replay or a unit test fails.

**Trade-off:** Live results vary between runs, so I report pass rates over 3
runs instead of one pass/fail. The replay only covers mistakes already seen.

### Manual wiring

**Decision:** `internal/wiring` builds the store and the assistant with plain
`New...()` constructors; the CLI and the eval both use it, and
`cmd/sofra/main.go` only passes in the process and the Claude factory.

**Why:** There are about 10 objects in total. Plain constructors are easy to
read and need no library.
