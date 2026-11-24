---
paths:
- "**/*.go"
- "**/go.mod"
- "**/go.sum"
---

# Go Rules

- The Go skills come from the `cc-skills-golang@samber` plugin
  (samber/cc-skills-golang). It is installed per user, not committed. If its
  skills are available, use `golang-how-to` to pick the relevant ones for a
  task; if not, skip them.
- Most relevant here: `golang-error-handling`, `golang-testing`,
  `golang-design-patterns`, `golang-naming`, `golang-structs-interfaces`.
- Pass `context.Context` through calls that do I/O.
- Wrap errors with `%w`.
- Run `gofmt` (applied automatically by hook), `go vet`, and relevant
  `go test` packages after Go changes.
