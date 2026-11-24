---
name: live-eval
description: Run the live eval against Claude after explicit approval of the command and its cost, then update the reported numbers. Follows .claude/rules/api-key.md.
argument-hint: "[--repeat N] [--scenarios]"
disable-model-invocation: true
---

# Live eval

The live eval calls Claude and costs money. Follow
`.claude/rules/api-key.md` exactly. Starting this skill is **not** approval
to run it.

## 1. Prepare (no API calls)

- Run `git status --short`. If the working tree has uncommitted changes,
  say so: the report should describe a committed state. Ask whether to
  continue or commit first.
- Check the key is present without printing it:
  `[ -n "$ANTHROPIC_API_KEY" ] && echo set || echo missing`.
  If it is missing, stop and tell the user how to export it themselves.
- Run the offline checks first: `go vet ./...` and `go test ./...`. Do not
  spend money on a build that fails offline.

## 2. Ask for approval

Build the command from the arguments (default: `--repeat 3 --scenarios`):

```
go run ./cmd/sofra eval --live --repeat N [--scenarios]
```

Estimate the cost from the last run: read the "Estimated cost" line and
the call count in `eval/report.md`, and say which flags that run used
(README "The committed run"). Scale by the repeat count and by whether
`--scenarios` is included, and give a range, not a single exact number.

Tell the user the exact command and the estimate, then ask for a yes for
this run. Wait. Approval from an earlier run does not count. The
`guard-api-key.sh` hook will also ask; do not try to get around it.

## 3. Run

Run the approved command once, in the background if it takes long. Do not
re-run on failure without asking again.

## 4. Report and update

- Summarize the result: eval rows passed over all runs, agent recall and
  primary@1, test prompts passed, actions that ran when they should not
  have, cost, calls and average time per turn. Compare with the previous
  numbers in the README.
- For every failed row or prompt, quote the failure line from
  `eval/report.md` and say whether it looks like a model miss or a bug.
  Do not fix anything without asking.
- Update the results table and the cost figures in `README.md`, and
  `examples/README.md` (which commit produced the examples). Write the
  numbers honestly, including failures.
- Propose one separate commit with only `eval/report.md`, `examples/`,
  `README.md` and `examples/README.md`, for example
  "Live eval at <short sha>". Commit only after the user says yes.
