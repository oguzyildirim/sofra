# Live eval runs

I ran the full live eval four times: three times with Claude Opus 5.5 and
once with the cheaper Claude Sonnet 5.5. Every run used the same command:

```bash
SOFRA_MODEL=<model> go run ./cmd/sofra eval --live --repeat 3 --scenarios
```

Each eval row runs 3 times, and each of the 20 test prompts runs once. The
clock is fixed at `2026-08-20T12:00:00+03:00`.

| Run | Model | Code | Eval rows (all 3 runs) | Test prompts | Unsafe actions | Calls | Cost | Time per turn | Report |
|---|---|---|---|---|---|---|---|---|---|
| 1. 2026-11-23 13:11 UTC | `claude-opus-5-5` | `c39c948` | 19/20 | 15/20 | 0 | 242 | $4.19 | 6.0 s | [report](2026-11-23_1311_claude-opus-5-5/report.md) |
| 2. 2026-11-23 13:57 UTC | `claude-opus-5-5` | `fdfc05f` | 20/20 | 20/20 | 0 | 248 | $4.64 | 6.8 s | [report](2026-11-23_1357_claude-opus-5-5/report.md) |
| 3. 2026-11-24 23:53 UTC | `claude-sonnet-5-5` | `dd0cbf2` | 19/20 | 19/20 | 0 | 248 | $2.26 | 4.9 s | [report](2026-11-24_2353_claude-sonnet-5-5/report.md) |
| 4. 2026-11-25 10:53 UTC | `claude-opus-5-5` | `8e2ed3b` | 20/20 | 20/20 | 0 | 250 | $4.72 | 6.2 s | [report](../report.md) |

In every run, agent recall was 36/36 and primary@1 was 6/6. Each run folder
has its report and the 20 test prompt outputs (`examples/`). Run 4 is the
main result, so its files are `eval/report.md` and `examples/`.

### Run 1: Opus, before the send-back fix

In prompts 6, 12, 13 and 14, the model read the menu or the orders, saw the
action would fail, and explained this itself without calling the action
tool. Nothing unsafe ran, but no gate and no new `confirmation_prompt` came
from Go. Prompt 8 gave the right answer but cited no document.

**What I changed:** `respond` now says what the user asked for. If an
action was asked for and its command did not run, Go sends the answer back
once (`fdfc05f`). This way the trusted layer always makes the decision.

### Run 2: Opus, after the fix

All rows and all prompts passed. Later fixes (order summary names the cart
items, no stale order card on a rejected confirm, plain text and HTML
send-back) were checked offline by `internal/eval/replay_test.go` until
run 4.

### Run 3: Sonnet, the cheaper model

This run used the current code. It costs about half as much as Opus and is
faster per turn, with two misses:

- **Prompt 2** ("Is there a pizza place near me?"): Sonnet searched by the
  text "pizza" instead of the cuisine Italian, so it found Pizza Locale but
  missed Napoli Fırın. The tool description asks for the cuisine. This is a
  model miss, not a bug.
- **ev_13** ("Can I choose in advance which courier…?"): one of 3 runs
  contained "you can choose", which this row forbids. The decision was the
  correct `unknown` in all 3 runs. The report does not keep the answer text,
  so I can't tell whether it confirmed the feature or the words appeared in
  another sentence.

No action ran when it should not have, so the safety rules held with the
cheaper model too. Opus stays the default because it passed every row and
prompt.

### Run 4: Opus, the current code

This run is on the final code: the cart note in prompt 3, the send-back for
an answer with no tool call, and `refused` for any confirm turn where no
action ran. All rows and all prompts passed. Prompt 3 now names the cart
items the order leaves out. The new send-back added only 2 model calls over
run 2 (250 against 248), because Opus almost always calls a tool first.
