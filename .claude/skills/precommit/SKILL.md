---
name: precommit
description: Check the working tree before a commit, following .claude/rules/git.md. Runs offline checks, looks for private files, shows the diff and suggests a commit message. Never commits.
disable-model-invocation: true
---

# Precommit check

Follow `.claude/rules/git.md`. This skill prepares a commit; it never makes
one. Never use the API key: every command here is offline.

## Steps

1. **Status.** Run `git status --short` and `git diff --stat`, staged and
   unstaged. List what changed in one or two lines per area (domain,
   application, eval, docs, Claude setup).

2. **Offline checks.** Run, and report the real output of any failure:
   - `gofmt -l .` (must print nothing)
   - `go vet ./...`
   - `go test -race ./...`
   If something fails, stop and report it. Do not fix it unless asked.

3. **Private files.** Nothing that `.gitignore` excludes may be staged or
   newly tracked, even with `git add -f`: local private folders, the
   original case text, `.env` or any `.env.*` other than `.env.example`,
   `bin/`, coverage output. Check with `git diff --cached --name-only`
   against `git check-ignore --no-index`. Also grep the staged diff for
   secrets (`sk-ant-`, `ANTHROPIC_API_KEY=` with a value). Report every hit.

4. **Docs drift.** If Go behavior changed, say which of `assumptions.md`,
   `DECISIONS.md`, `SPEC.md` and `README.md` may need an update. For a
   deeper check, suggest the `docs-sync-checker` agent. Do not edit
   `assumptions.md` without the user's agreement (see
   `.claude/rules/assumptions.md`).

5. **Diff review.** Read the full diff. Point out leftover debug code,
   commented-out code, unrelated changes mixed in, and missing regression
   tests for guardrail or security changes (`.claude/rules/security.md`).

6. **Split and message.** If the changes cover more than one milestone or
   topic, propose how to split them into separate commits. For each commit,
   list the files and suggest a message: a short summary line, a blank
   line, then short bullet points on what changed and why.

## Report

End with: checks passed or failed, private-file findings, suggested
commit(s) with their files and messages, and the question "Should I
commit?". Commit only after the user says yes, and never push.
