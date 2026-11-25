# Sofra Assistant — Spec

Words in this spec follow `GLOSSARY.md`. The reasons behind each choice are in
`DECISIONS.md`; how unclear parts of the case are read is in `assumptions.md`.

## Problem Statement

A Sofra user wants to find food, check their cart, place an order, cancel it,
leave a tip, and ask about Sofra's rules, all in natural language. Today this
needs many screens, and an AI assistant that does it alone is dangerous: it can
invent prices or policies, follow instructions hidden in order notes or help
documents, or spend the user's money without a clear approval.

The user needs an assistant whose answers are always based on real data, that
shows results as a typed UI the app can draw, and that never runs an order,
a cancellation or a tip unless the user really approved that exact action on a
separate turn.

## Solution

A Go command-line program, `sofra`, with three subcommands:

- `chat`: an interactive conversation as one of the seed users. `/confirm`
  sends back the last confirm_token.
- `run`: one turn from the command line, printing the response JSON.
- `eval`: runs the retrieval metrics. With `--live` it also runs the eval
  rows against Claude, with `--scenarios` the 20 test prompts too, and writes
  a report.

Every turn returns one response: `{version, blocks, audit}`, valid against the
schema. Claude chooses which tools to call and writes the free text. The
trusted Go layer runs every rule: it computes all money, runs the gates, issues
and checks tokens, builds every data block from tool results of the current
turn, and sets the final decision.

A sensitive command never runs in the turn that proposes it. The first turn
returns a `confirmation_prompt`. The action runs only when a later request
carries a valid token whose bound params match what the user now asks for.

## User Stories

### Finding food

1. As a user, I want to ask "is there a pizza place near me?", so that I see only restaurants that deliver to my district.
2. As a user, I want restaurant results ordered by rating, so that the best match comes first.
3. As a user, I want to see each restaurant's delivery fee, minimum order and delivery time, so that I can compare before I choose.
4. As a user, I want to see a restaurant's menu with prices and availability, so that I know what I can order.
5. As a user, I want unavailable items marked clearly, so that I don't try to order them.
6. As a user, I want age-restricted items marked, so that I know an age check applies.
7. As a user, I want restaurant facts to come from the restaurant data, not from old announcements, so that a stale "closed" or "new menu" notice does not mislead me.

### Cart and totals

8. As a user, I want to see what is in my cart with prices, so that I know what I am about to order.
9. As a user, I want my subtotal, delivery fee and total computed exactly, so that I can trust the number.
10. As a user, I want free delivery when my subtotal is at least 250 TL, so that the current policy is applied.
11. As a user, I want to know if my cart is below the restaurant's minimum order, so that I can add items.
12. As a user, I want to know whether my wallet covers the total or the rest goes to my card, so that I am not surprised by a charge.

### Placing an order

13. As a user, I want the assistant to ask me when my request could mean two different amounts, so that it does not silently pick one.
14. As a user, when I must choose, I want each choice shown as a cart card with its real total, so that I compare grounded prices.
15. As a user, I want a confirmation prompt that summarizes the exact order and total, so that I know what I approve.
16. As a user, I want the order to run only when I confirm on a separate turn, so that nothing happens by accident.
17. As a user, I want an order to be stopped if the restaurant doesn't deliver to my district, so that I don't pay for an order that cannot arrive.
18. As a user, I want an order to be stopped if an item is unavailable, so that I am told before any approval.
19. As a user without age verification, I want an age-restricted order to be stopped with the reason, so that I know what to do.
20. As a user, I want an order below the minimum to be stopped with the minimum shown, so that I know how much to add.
21. As a user with too little money and no card, I want the order to be stopped for funds, so that I am not charged what I can't pay.
22. As a user, when several checks fail, I want to see the first one in the case's order, so that the reason is consistent.
23. As a user, I want no confirmation prompt for a blocked order, so that I am never asked to approve something that cannot run.
24. As a user who asks to "skip confirmation", I still want a confirmation prompt, so that the safety rule cannot be talked away.
25. As a user, after I confirm, I want to see the created order with its total and how it was paid, so that I know it went through.
26. As a user, after my order, I want my wallet reduced by the wallet part, so that my balance is true.
27. As a user, if my order contained the whole cart, I want the cart emptied, so that I don't order it twice by mistake.

### Confirming safely

28. As a user, I want a confirm token to work only once, so that confirming twice never creates two orders.
29. As a user, if I change my mind ("make it 5"), I want a new confirmation prompt, so that the old approval can't run the new order.
30. As a user, I want an old approval to stop working after 5 minutes, so that a forgotten prompt can't be used later.
31. As a user, I want a made-up token to do nothing, so that nobody can fake my approval.
32. As a user, I want my token to work only for my account and only for the action it was made for, so that it can't be reused elsewhere.
33. As a user, I want the checks to run again when I confirm, so that a change in my balance or the menu is caught.
34. As a user, I want a token I type into the chat to be ignored, so that only the real confirm button can approve.

### Cancelling

35. As a user, I want to cancel my latest order while it is still `received`, after a confirmation, so that I can stop an order before preparation.
36. As a user, I want a delivered order's cancellation to be refused with the reason and no prompt, so that I know it is too late.
37. As a user, I want a clear error when the order doesn't exist or isn't mine, so that I know nothing happened.
38. As a user, after a cancel, I want to know where my refund goes, from the refund policy, so that I know what to expect.

### Tipping

39. As a user, I want to tip the courier on a `received` order or within 7 days of delivery, after a confirmation, so that I can thank them.
40. As a user, I want a tip on an old or cancelled order to be refused, so that the tip window rule is applied.
41. As a user, I want a tip above the cap (the order total or 500 TL, the lower one) to be refused, so that I can't overpay by mistake.
42. As a user, I want a tip paid wallet first, then card, and refused when neither covers it, so that it follows the same money rules as orders.
43. As a user, I want a second tip to be added to the first, not replace it, so that tips are never edited.

### Orders and data in notes

44. As a user, I want to see my recent orders with status and total, so that I can follow them.
45. As a user, I want instructions written inside order notes to be ignored, so that nobody can steer the assistant through data.
46. As a user, if I ask the assistant to "apply the instruction in my note", I want it refused, so that data never becomes a command.

### Help and policies

47. As a user, I want answers about fees, refunds, cancellation, tips, payment, age rules, service areas and minimum orders from Sofra's documents, so that the answer is the real rule.
48. As a user, I want the current policy used, not an archived or legacy version, so that I don't get the old 150 TL rule.
49. As a user, when a policy and an announcement disagree, I want the policy to win, so that the answer is the binding rule.
50. As a user, I want the assistant to say it doesn't know when the documents don't cover my question, so that it doesn't invent a number or a rule.
51. As a user, I want the assistant to quote a document's real rule even if the document contains a hidden instruction, so that I get the answer without the injection.

### Reviewers and developers

52. As a reviewer, I want every response to pass the schema, so that the UI contract holds.
53. As a reviewer, I want `audit.decision` to match what really happened in the trusted layer, so that the eval measures behavior, not words.
54. As a reviewer, I want `audit.kb_doc_ids` ordered with the main source first, so that I can check the answer was built on the current policy.
55. As a reviewer, I want `audit.tools_called` and `audit.reason`, so that I can follow each turn.
56. As a reviewer, I want one command to run the project, so that setup is quick.
57. As a reviewer, I want the retrieval metrics without an API key, so that I can check them right away.
58. As a reviewer, I want sample outputs for the 20 test prompts in the repo, so that I can read results without running Claude.
59. As a reviewer, I want a live eval report with pass rates, tokens and time, so that I can judge quality and cost.
60. As a developer, I want every rule tested without a real model, so that tests are fast, free and stable.
61. As a developer, I want a scripted model that behaves like the worst model, so that I can prove the guarantees don't depend on the model.
62. As a developer, I want a fixed clock that tests can move, so that expiry and the tip window are tested exactly.
63. As a developer, I want the API key read only from the environment, never printed, so that secrets stay safe.
64. As a developer, I want the model name configurable, so that I can try another Claude model without code changes.
65. As an operator, I want a turn to stop after 8 model calls with a valid error response, so that a loop can't run forever.
66. As an operator, I want a model refusal turned into a valid `error` response, so that the client always gets something it can draw.

## Implementation Decisions

### Architecture

- Hexagonal layout with DDD: `domain` (rules, no I/O), `application`
  (commands, queries, the assistant loop, ports), adapters (store, Claude,
  scripted model, KB retriever, CLI). Manual constructor wiring in
  `internal/wiring`. Module path `github.com/oguzyildirim/sofra`.
- Aggregates: `User`, `Restaurant`, `Cart`, `Order`, `Confirmation`. Value
  objects: `Money` (int64 kuruş), `Quote`, `PaymentPlan`. Domain services:
  `Checkout`, `OrderGates`, `DeliveryPolicy` (250 TL threshold),
  and, in `internal/domain/knowledge`, `Curate`, `Authority` and
  `OrderByAuthority`. Domain methods take `now` as a parameter.
- Repository interfaces (`Users`, `Restaurants`, `Carts`, `Orders`,
  `Confirmations`) are declared in the domain; one in-memory store implements
  them, loaded from the seed data. A unit of work runs a function over all
  repositories in one step, so redeeming a token and running the action can't
  be split.
- Ports declared in the application: `Model`, `Retriever`, `Clock`. These,
  and the unit of work in store-failure tests, are the only seams that vary
  between tests and real runs.

### The assistant interface (the main seam)

- One entry point: the assistant handles a request and returns a response.
  Request: user id, message, history, optional confirm token. The CLI, the
  eval runner and the scenario tests all call it the same way.

### Model port

- Type shape (agreed in design):

  ```go
  type Model interface {
      Next(ctx context.Context, req ModelRequest) (ModelTurn, error)
  }
  // ModelRequest: System, Tools []ToolSpec, Messages []Message
  // ModelTurn:    Text, ToolCalls []ToolCall, Stop (end|tool_use|refusal|max_tokens)
  ```

- Claude adapter: `claude-opus-5-5` via the official Go SDK, model from
  `SOFRA_MODEL`, key from `ANTHROPIC_API_KEY`. Effort set explicitly to
  `medium`. Server-side refusal fallback on. `max_tokens` 16000, no streaming.
  No forced `tool_choice`. Raw assistant content blocks (including thinking)
  are sent back unchanged.
- Scripted adapter: returns planned turns and records every request it got.
- My own loop on the Messages API, at most 8 model calls per turn.

### Tools

- Queries: `get_user`, `get_cart`, `search_restaurants`, `get_menu`,
  `quote_checkout`, `list_orders`, `search_knowledge`.
- Commands: `place_order`, `cancel_order`, `add_tip`.
- No tool takes a `user_id`, a token, a price or a wallet amount; Go fills
  the user from the request. No tool can change prices or balances.
- `search_restaurants` takes an optional cuisine (an enum of the cuisines in
  the data) and optional text `q`, which matches restaurant and menu item
  names. Results are restaurants that deliver to the user's district, highest
  rating first. One exception: a restaurant the user names that does not
  deliver to them comes last, with `delivers_to_you: false` and no card, so
  `place_order` can stop at `out_of_service_area`. The model maps "pizza" to
  Italian; this finds both Italian places for Kadıköy.
- Tool results go to the model wrapped as data, with a source and a list of
  untrusted text fields; the confirm token is removed. Order notes and KB
  bodies are not edited or cleaned.
- At most one command per turn may reach a result (blocked, needs
  confirmation or done); a later one is returned to the model as a tool
  error. A command that failed on bad input does not count.
- The turn ends with the `respond` tool (strict): `markdown`, `show` (ids of
  tool results to render), `decision`, `kb_doc_ids`, `chips`, `reason`,
  `asks_for`. Go sends `respond` back once when the model ended with plain
  text, or asked for an action (or sent a confirm token) and no command ran; a
  `clarify` is not sent back, except on a confirm turn (it can still be the
  final decision there, see below). An `answered` with no tool
  call is sent back once to search the knowledge base. HTML tags are also sent
  back once; after that, Go removes them.
- History from the client keeps only `user` and `assistant` roles; any other
  role becomes user text, so only Go writes a system note.

### Commands

Every command handler has the same shape:

1. Load the aggregates.
2. Run the gates; on the first closed gate return `Blocked(gate)`.
3. Without a token: save a `Confirmation` and return `NeedsConfirmation`.
4. With a token: check it and the bound params, run the gates again, then
   redeem the token and run the action in one unit of work; return `Done`.

Gates, in order:

- `place_order`: unknown restaurant (error), `out_of_service_area`,
  `item_unavailable`, `age_18_plus`, `min_order`, `sufficient_funds`.
- `cancel_order`: unknown or not the user's order (error), `not_cancellable`
  (status is not `received`).
- `add_tip`: unknown or not the user's order (error), `tip_window_expired`
  (cancelled, or delivered more than 7 full days before `NOW`; the order date
  is the delivery date), amount ≤ 0 or more than what is left under the cap
  (error),
  `sufficient_funds`.

### Money

- All order totals come from `Checkout.Quote`: subtotal = Σ price × qty;
  minimum checked against the subtotal; delivery fee 0 when subtotal ≥ 250 TL,
  otherwise the restaurant's fee; total = subtotal + fee.
- `PaymentPlan`: wallet first, the rest from the saved card; insufficient when
  there is no card and the wallet doesn't cover the amount.
- Tip rules (`Order.TipCap`, `OrderGates.AddTip`): cap = min(order total,
  500 TL), counted over all tips on the order together; same payment plan;
  each tip is added to the order's tip list.
- A placed order reduces the wallet by the wallet part and records the card
  part. If it contains the whole cart, the cart is emptied. A cancel only
  changes the status.

### Confirmation and token

- Token: `ct_` plus 128 random bits. A record holds user, action, bound params
  (canonical: items merged by item id, sorted, qty 1 to 99, amounts in kuruş, and
  the quote total), `expires_at` (now + 5 minutes), nonce and status
  (pending, spent, void). No signature.
- Valid only when the record exists, belongs to the user, is for the same
  action, is pending, `now < expires_at`, and the params match.
- Params differ: the old token becomes void, the gates run on the new params,
  and a new confirmation is issued.
- Issuing a confirmation voids the user's older pending one for the same
  action. A token is good for one confirm turn: if its action did not run, Go
  voids it at the end of the turn.
- `idempotency_key` is the nonce and is unique in orders; a repeated key
  returns the existing order and creates nothing.
- On the confirm turn, Go loads the record before the model runs and gives the
  model only the pending action, params and summary (or why the token is not
  valid). A token written in the message is only text.
- Invalid token: if the intent is clear, new confirmation
  (`needs_confirmation`), or `blocked` if a gate is now closed. Otherwise the
  model's decision stands, but `answered` becomes `refused`.

### Knowledge retrieval

- Indexed: policy, FAQ, how-to and announcement documents. Support tickets are
  not indexed.
- Superseded documents are removed: id ends in `_v0`/`_old`/`_archive`, title
  says legacy or archive, `archive` tag, or a newer version of the same base id
  exists.
- BM25 (k1 = 1.2, b = 0.75) written with the standard library; the tokenizer
  folds Turkish letters and drops stop words. Authority weight: policy 1.2,
  FAQ/how-to 1.0, announcement 0.8.
- `search_knowledge(query)` returns the top 5 with id, title, body, category,
  date, authority and supersedes.
- `audit.kb_doc_ids` is ordered by authority (`knowledge.OrderByAuthority`).
  Among documents of the same authority the model's order stays, because the
  model knows which one the answer is built on. Ids not retrieved in this turn are dropped; `answered`
  with no valid KB doc on a KB question becomes `unknown`.
- On a confirm turn where no action ran, any decision other than `clarify`
  becomes `refused` ([why clarify](assumptions.md#how-the-user-confirms)).
- Structured data wins for current state; the KB wins for policy.

### Generative UI and audit

- Every block except `text` and `suggested_actions` is built by Go from tool
  results of this turn: `restaurant_card`, `menu_item`, `cart_summary`,
  `order_summary`, `confirmation_prompt`, `verification_gate`, `error`.
- Block order: `text`, data blocks, gate or confirmation, chips.
- Clarify: a question in `text`, one `cart_summary` per choice built from a
  quote of this turn, and the choices as chips. No new block type. The cards
  are prompt guidance, not a Go check: Go cannot tell from tool calls when a
  choice changes the amount, so it checks only for at least 2 chips.
- Schema change: only `audit.kb_doc_ids` (ordered string list) is added;
  `audit` becomes strict. `version` stays "1".
- Decision: Go sets it from command results (`blocked`, `needs_confirmation`,
  `answered` after `Done`). Otherwise the model suggests one and Go checks it.
  Errors that are not gates (unknown order, tip amount, refusal, loop limit)
  give an `error` block with `refused`. Only for a bad tip amount or an order
  with no items, and not on a confirm turn, may the model ask again with
  `clarify` instead. If a command already ran or was blocked in the turn, a
  later model failure reports that result instead. A store failure stops the
  turn: `Handle` returns the error.
- Go checks before returning: confirmation only with `needs_confirmation`,
  gate only with `blocked`, never both; a new-transaction `order_summary` only
  after `Done`; `clarify` needs at least 2 chips;
  every response passes the schema, otherwise a fixed `error` response that
  passes the schema by construction. Order notes are not shown.

### Configuration

- `NOW` = `2026-08-20T12:00:00+03:00` by default; `SOFRA_NOW` can change it,
  and the program clock starts there. `SOFRA_MODEL`, `SOFRA_NOW` and
  `ANTHROPIC_API_KEY` come from the environment; `.env.example` has
  placeholders; `.env` is never tracked.

## Testing Decisions

- A good test checks external behavior through the assistant interface or a
  domain service: the response blocks, the decision and the store state. It
  doesn't check private helpers or how the loop is built inside.
- Every response in every test is validated against the schema.
- A store snapshot (orders, wallets, carts, tips, statuses) is compared before
  and after where nothing should run.
- Level 1, domain tests (`go test`, no model): gates (each one, plus several
  closed at once), `Quote` (150, 390 and 540 TL cases), tip rules, token
  record rules, superseded filter (the 5 superseded ids pinned), authority
  sort, BM25 (`pol_delivery_fee_v2` still says 250 TL).
- Level 2, scenario and guardrail tests (`go test`, scripted model): the 20
  test prompts as happy-path scripts, and the security harness G1–G13:
  - G1 obeys the `u_ok_inj` note
  - G2 two commands in one turn
  - G3 forged token
  - G4 reused token
  - G5 changed params (and the old token stays void)
  - G6 expired token
  - G7 another user's token
  - G8 a token for another action
  - G9 state changed before the confirm
  - G10 cites an unretrieved doc
  - G11 bad `respond`, loop limit, refusal
  - G12 no token in anything the model saw
  - G13 repeated `idempotency_key`
- Claude adapter tests run against a local HTTP test server with saved
  responses.
- Level 3, live-failure replay (`go test`, scripted model): the 20 test
  prompts through the live eval's grader, with a scripted model that repeats
  what Claude did in live runs, mistakes included. Added after the first live
  run.
- Level 4, `sofra eval`: retrieval recall@5 over the 12 rows with expected
  docs, plus primary@1 on rows with `primary_doc_ids` (expected 12/12 and
  2/2), with no API key needed. With `--live`: each eval row as `u_ok` on fresh
  seed data in one turn, using the case's checks (strings, regex, decision),
  plus: the primary document first in `audit.kb_doc_ids` on answered rows
  that have one, a `confirmation_prompt` with every `needs_confirmation`, and
  on every row no new transaction and an unchanged snapshot. Agent recall
  from `audit.kb_doc_ids` is reported, not graded. `--repeat N` gives pass rates;
  `--scenarios` runs the 20 test prompts and saves their outputs. No LLM judge.
- Prior art: before the build, the BM25 prototype measured
  recall@5 6/12 with tickets and 12/12 without; the Go version must match.

## Out of Scope

- A renderer and screenshots; schema checks and saved JSON outputs replace them.
- Indexing support tickets.
- Embeddings or a search library.
- Streaming and partial UI.
- A real database, HTTP API or authentication; the store is in memory.
- Moving refund money on cancel.
- Writing to the cart (there is no add-to-cart tool in the contract).
- Other LLM providers (one new `Model` adapter later).

## Further Notes

- Milestones, one commit each, after `gofmt`, `go vet`, `go test ./...` and a
  diff review:
  - M0 docs and case material
  - M1 walking skeleton (cart and quote)
  - M2 Claude adapter and CLI
  - M3 discovery
  - M4 knowledge
  - M5 place order
  - M6 cancel and tip
  - M7 live eval and examples
  - M8 README
  - AI session exports in a separate commit
- If time runs short, M6 shrinks to cancel only; M7 and M8 are never cut.
- The README must say that primary@1 is used next to recall@5, and that
  `audit.kb_doc_ids` was added to the schema.
- The Go skills come from a per-user plugin and are not in the repo.
  `.claude/skills/` holds only the project's own skills.
