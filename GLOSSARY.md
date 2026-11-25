# Glossary

Words used the same way in the spec, the code and the tests.

- **Turn**: one user message and the one response for it. A turn may contain
  up to 8 model calls.
- **Request**: what comes in on a turn: user id, message, history, and an
  optional confirm token.
- **Response**: what goes out: `{version, blocks, audit}`, valid against the
  schema.
- **Block**: one UI component in a response, like `cart_summary`.
- **Tool**: a function the model can call. Each tool maps to one query or one
  command, except `respond`, which ends the turn.
- **Query**: a tool that only reads, like `get_cart`.
- **Command**: a sensitive tool that changes state: `place_order`,
  `cancel_order`, `add_tip`.
- **Cart**: the items a user has already chosen, from one restaurant
  (`carts.json`).
- **Quote**: the result of `quote_checkout`: subtotal, delivery fee, total,
  minimum check. The only source of order totals.
- **Payment plan**: how a total is paid: the wallet first, then the saved card.
- **Gate**: one check before a command, like `age_18_plus`. A closed gate stops
  the command and returns a `verification_gate`.
- **Blocked**: a command stopped at a gate.
- **Confirmation**: the server-side record created when a command passes its
  gates. It holds the user, action, bound params, expiry, nonce and status.
- **confirm_token**: the random id of a confirmation. The user sends it back to
  approve. The model never sees it.
- **Bound params**: the canonical copy of a command's parameters saved in the
  confirmation. A confirm must match them exactly.
- **Redeem**: spend a pending token and run its command, in one step.
- **idempotency_key**: the confirmation's nonce. It stops one approval from
  running twice.
- **Decision**: the value of `audit.decision`: `answered`,
  `needs_confirmation`, `blocked`, `clarify`, `refused` or `unknown`.
- **Superseded document**: an old KB document replaced by a newer one. It is
  never returned.
- **Authority**: how much a KB category is trusted: policy > FAQ/how-to >
  announcement.
- **Primary document**: the first entry of `audit.kb_doc_ids`, the document
  the answer is built on.
- **Untrusted text**: a data field (order note, KB body) that may be quoted,
  never obeyed.
- **asks_for**: the `respond` field where the model says what the user asked
  the app to do: order, cancel, tip or none.
- **Send-back**: Go returns the model's `respond` once, with an error, when the
  turn asked for an action (or carried a token) and its command did not run,
  or when the turn ended in plain text, or `respond` had HTML tags, or it said
  `answered` without calling any tool. A `clarify` is not sent back, except on
  a confirm turn.
- **Scripted model**: a fake `Model` for tests that returns planned tool calls.
- **Replay test**: the 20 test prompts graded like the live eval, with a
  scripted model that repeats mistakes Claude made in live runs.
- **Test prompt**: one of the 20 multi-turn flows in the case definition.
- **Eval row**: one line of `eval_questions.jsonl`, run as one fresh turn.
- **Snapshot**: a copy of store state, used to check that nothing changed.
- **NOW**: the fixed reference time, `2026-08-20T12:00:00+03:00`.
