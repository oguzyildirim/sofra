#!/usr/bin/env bash
set -u

# Any shell command that could use the Anthropic API key (and spend money)
# must be approved by the user every time. This hook returns "ask", which
# shows a permission prompt even in auto mode. See .claude/rules/api-key.md.

if ! command -v jq >/dev/null 2>&1; then
  echo "Blocked: jq is not installed, so guard-api-key.sh cannot verify this call." >&2
  exit 2
fi

COMMAND="$(jq -r '.tool_input.command // ""')"

PATTERNS=(
  'ANTHROPIC_API_KEY'
  'sk-ant-'
  '\.zshrc|\.zshenv|\.zprofile|\.bashrc|\.profile|anthropic_key'
  'api\.anthropic\.com'
  # sofra run / chat in any form: ./bin/sofra, ./cmd/sofra/, quoted, after
  # ; && $( or bash -c, and with flags between the binary and the command.
  # Matching too much only costs a prompt; matching too little costs money.
  'sofra[^[:space:]]*["'"'"']?([[:space:]]+-[^[:space:]]+)*[[:space:]]+["'"'"']?(run|chat)(["'"'"'[:space:];&|)]|$)'
  '(^|[^[:alnum:]_-])--?live([^[:alnum:]_-]|$)'
  # The Makefile's live targets.
  '(^|[^[:alnum:]_-])make([[:space:]]+[^[:space:]]+)*[[:space:]]+(chat|run|eval-live|eval-live-full|need-key)([[:space:];&|)]|$)'
)

for p in "${PATTERNS[@]}"; do
  if printf '%s' "$COMMAND" | grep -Eq -- "$p"; then
    jq -n --arg r "This command may use the Anthropic API key (costs money). It needs the user's explicit approval every time." \
      '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "ask", permissionDecisionReason: $r}}'
    exit 0
  fi
done

exit 0
