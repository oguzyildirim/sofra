#!/usr/bin/env bash
# Regression cases for guard-api-key.sh. Run: bash .claude/hooks/test-guard-api-key.sh
set -u
HOOK="$(dirname "$0")/guard-api-key.sh"
fail=0

check() { # want ("ask" or "allow"), command
  local out got
  out="$(jq -n --arg c "$2" '{tool_name: "Bash", tool_input: {command: $c}}' | bash "$HOOK")"
  if printf '%s' "$out" | grep -q '"ask"'; then got=ask; else got=allow; fi
  if [[ "$got" != "$1" ]]; then
    echo "FAIL: want $1, got $got: $2"
    fail=1
  fi
}

# Live runs: must ask.
check ask 'go run ./cmd/sofra run "hi"'
check ask 'go run ./cmd/sofra/ run hi'
check ask './bin/sofra chat'
check ask 'sofra run -user u_ok hi'
check ask 'bash -c "sofra chat"'
check ask 'cd x && sofra run hi'
check ask 'echo $(sofra run hi)'
check ask "go run ./cmd/sofra 'run' hi"
check ask 'go run ./cmd/sofra -v run hi'
check ask 'go run ./cmd/sofra eval --live --repeat 3'
check ask "go run ./cmd/sofra eval '--live'"
check ask 'go run ./cmd/sofra eval -live'
check ask 'echo $ANTHROPIC_API_KEY'
check ask 'source ~/.zshrc'
check ask 'curl https://api.anthropic.com/v1/messages'
check ask 'make chat'
check ask 'make run MSG="hi"'
check ask 'make USER_ID=u_new chat'
check ask 'make eval-live REPEAT=2'
check ask 'make eval-live-full'
check ask 'make check && make run MSG=x'

# Offline work: must not ask.
check allow 'go test ./...'
check allow 'go vet ./...'
check allow 'go run ./cmd/sofra eval'
check allow 'go build ./cmd/sofra'
check allow 'git status --short'
check allow 'grep -rn "deliver" internal'
check allow 'make check'
check allow 'make test-pkg RUN=TestCheckout'
check allow 'make eval'
check allow 'make -n help'

[[ $fail -eq 0 ]] && echo "guard-api-key: all cases pass"
exit $fail
