# API Key Rules

- Never use the Anthropic API key without the user's explicit permission,
  given for that specific run. Earlier approval does not carry over.
- This covers anything that can call Claude: `sofra run`, `sofra chat`,
  `sofra eval --live`, `curl` to the API, and loading the key from a shell
  profile.
- Before asking, say what will run and its estimated cost.
- Unit tests (`go test ./...`) never use the key; they may run freely.
- Never print the key. Check presence only:
  `[ -n "$ANTHROPIC_API_KEY" ] && echo set || echo missing`.
- `.claude/hooks/guard-api-key.sh` enforces this with a permission prompt.
  Do not disable or work around it. After changing it, run
  `bash .claude/hooks/test-guard-api-key.sh`.
