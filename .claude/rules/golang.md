---
paths:
- "**/*.go"
- "**/go.mod"
- "**/go.sum"
---

# Go Rules

- If installed, use the `golang-how-to` skill to pick the relevant Go skills for a task;
  load only skills that exist under `.claude/skills/`. The Go skills come
  from samber/cc-skills-golang and are installed locally, not committed.
- Most relevant here: `golang-error-handling`, `golang-testing`,
  `golang-design-patterns`, `golang-naming`, `golang-structs-interfaces`.
- Pass `context.Context` through calls that do I/O.
- Wrap errors with `%w`.
- Run `gofmt` (applied automatically by hook), `go vet`, and relevant
  `go test` packages after Go changes.
