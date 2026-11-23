# Sample outputs

One file per test prompt from the case, with every request and response of
the flow. They come from `sofra eval --live --repeat 3 --scenarios` with
Claude `claude-opus-5-5`, run on commit `fdfc05f` and committed in `3d6b2d2`
(20/20 passed). The report from the same run is `../eval/report.md`.

Later fixes (commit `9863713`) are not shown here. They were checked offline
by `internal/eval/replay_test.go`, not by a new live run:

- `03.json`: the confirmation summary now also names the cart items the order
  leaves out ("Not included: 1 × Patates Kızartması, 1 × Milkshake already in
  your cart.").
- `14.json`: Go now drops the earlier order's `order_summary` on a confirm
  turn whose token was rejected.
- `14.json`, `15.json`: the scripted user now says "Order the cheeseburgers
  together with the items already in my cart" instead of asking for a cart
  edit, which the system cannot do.
