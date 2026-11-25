# Assumptions and Decisions Rules

`assumptions.md` explains how I read the unclear parts of the case
(`original_case_definition.md`, not tracked; an early copy is in history). `DECISIONS.md` explains how the program is built. Both are
read by interview reviewers, so they must stay short and easy to follow.

## Style

- Use simple English: short sentences, common words. The author is not a
  native speaker and will explain these entries in an interview.
- Focus on **why**: every entry must say the reason for the choice.
- Keep each file to about 10–11 entries. Prefer adding a sentence to an
  existing entry over creating a new one.
- Do not add entries for tooling details (Go version, linter version,
  toolchain). Those belong in the README requirements.

## Entry format

- `assumptions.md`: `### Title`, then **Problem:** (what the case says
  and what is missing) and **Decision:** (what the program does and why).
- `DECISIONS.md`: `### Title`, then **Decision:**, **Why:**, and
  only when useful **Trade-off:** and a one-line **Extending:** example.
- Short paragraphs, first person, no extra sub-labels. If an entry gets
  longer than about 10 lines, cut it.
- No status fields and no change log. Git history keeps the older, longer
  versions.
- When code moves or is renamed, update the file and type names in the
  entries so they stay true.

## Process

- When development (spec, tests, implementation, review) finds a new gap in
  the case, propose the wording to the user first, and add or edit the entry
  only after the user agrees.
- When a decision changes, edit the entry in place so the file always
  describes the current code. If a title changes, update every link to it
  in the docs (the README links to the `assumptions.md` entries).
- When an implementation choice contradicts an existing entry, stop and
  raise it with the user instead of silently changing behavior.
