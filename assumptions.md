# Assumptions

How I read the unclear parts of the case.

### Reference date

**Problem:** The case says "today" is 2026-08-20, but it gives no time of day
or time zone. Token expiry is measured in minutes, so a date alone is not
enough.

**Decision:** `NOW` is `2026-08-20T12:00:00+03:00` (Istanbul), set in one
config value. I chose noon so the date is the same in Istanbul and UTC, and a
time zone mistake cannot change "today". The program's clock starts at `NOW`
and then moves forward with real time, so a token made at `NOW` expires five
real minutes later. `SOFRA_NOW` can move the start, for a manual test. Tests
use a fake clock they can move forward, for example to expire a token.

### How the user confirms

**Problem:** The case says the action runs only when the user confirms "on a
separate turn", but it does not say how the token gets back to the server on
that turn.

**Decision:** The token travels with the request (`Request.ConfirmToken`), like
a confirm button in a real app sends it. In the CLI, `/confirm` attaches the
last token. The model never sees or sends the token, so text inside data, or
the model itself, cannot confirm an action. On the confirm turn, Go gives the
model the pending action and its parameters, but never the token. A token
written in the chat message is only text. For test prompt 3, Go states the
assumption in the `confirmation_prompt`: it names the cart items the order
leaves out or includes. The model may also ask first. Either way the flow
reaches a real token, so test prompt 4 runs with one. When a confirm turn runs
no action, the decision is `refused`. `clarify` is also accepted, because the
eval rows ev_17–20 list it, and no money can move in that state.

### Support tickets are not a source

**Problem:** The case says tickets "reflect the rule as it stood when they were
written", but it does not say whether to use them. Many tickets dated after the
June 2026 policy still say 150 TL.

**Decision:** I do not index tickets. A ticket is a record of one old
conversation, not a rule, and the dates cannot tell an old answer from a
correct one. Without them, all 12 expected documents are found in the top 5.

### Which document wins

**Problem:** The knowledge base has archived and legacy versions of the same
topic, and the case does not define how to mark them.

**Decision:** A document is old if its id ends in `_v0`/`_old`/`_archive`, its
title says legacy or archive, it has the `archive` tag, or a newer version of
the same base id exists (`pol_x_v2` replaces `pol_x_v1`). Old documents are
removed from results. Otherwise authority wins: policy, then FAQ/how-to, then
announcement. Announcements never override restaurant data (case rule 7).

### audit.kb_doc_ids is missing from the schema

**Problem:** The case says the answer's main document is "the leading entry of
`audit.kb_doc_ids`", but the schema has no such field.

**Decision:** I add `kb_doc_ids` to `audit` as an ordered list. Go sorts it so
the most trusted document comes first. Among documents of the same kind, the
model's order stays.

### Errors that are not gates

**Problem:** For "order does not exist" the case says `error` but gives no
`audit.decision`.

**Decision:** I return an `error` block with `decision: refused`, because the
action was not done. `blocked` is used only for the gates in the
`verification_gate` list. This also covers a tip of 0 or less, or above the
cap. For a bad tip amount, the model may ask again (`clarify`) instead, which
the case accepts, but not on a confirm turn. An order request with no items,
at a restaurant that delivers to the user, is not a failure either: the model
asks which items (`clarify`). A store failure is not a user error: the turn
stops and the program returns the error.

### When an order was delivered

**Problem:** The tip window is "7 days after delivery", but orders have only a
`date` field and no delivery time.

**Decision:** I treat `date` as the delivery date. A tip is too late when more
than 7 full days have passed between that date and `NOW`. Orders in `received`
state can always get a tip, as `pol_tip` says.

### What an action changes

**Problem:** The case does not say what happens to the wallet, the cart or the
money after an order or a cancel.

**Decision:** A placed order takes money from the wallet first and records the
card part. If the order contains the whole cart, the cart is emptied. A cancel
only changes the status to `cancelled`. The refund is explained from
`pol_refund`, because the seed orders do not say how they were paid.

### Tip cap counts all tips

**Problem:** The case caps a tip at `min(order total, 500 TL)` and says a
second tip is added, but not whether the cap counts earlier tips.

**Decision:** The cap counts all tips on the order together. Otherwise two
tips could pay twice the order total, which the cap exists to prevent.

### How the eval rows run

**Problem:** Rows like ev_17 start with "(after the confirmation in test prompt
4)", but the case runner gives each row one fresh turn, and most rows do not
name a user.

**Decision:** Every row runs as `u_ok` on a fresh copy of the seed data, in one
turn, like the case runner. The real multi-turn flows with tokens are tested
separately, as the 20 test prompts.

### Renderer is out of scope

**Problem:** The case lists a renderer with screenshots as a bonus item.

**Decision:** I do not build one. Every response is checked against the schema
in tests, and the JSON outputs for the 20 test prompts are saved in the repo.
The case says a smaller scope done well is better, and a renderer does not test
grounding or safety.
