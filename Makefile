# Sofra: every way to build, test and run the project.
#
#   make            list the targets
#   make check      everything offline (no API key, no cost)
#
# Live targets call Claude and cost money. They need ANTHROPIC_API_KEY in
# the environment; the program does not read .env files.
#
# Variables:
#   USER_ID   seed user for run and chat (default u_ok)
#   MSG       the message for run
#   TOKEN     a confirm token for run (-confirm)
#   MODEL     Claude model id; sets SOFRA_MODEL (default claude-opus-5-5)
#   NOW       program clock start; sets SOFRA_NOW (RFC 3339)
#   REPEAT    runs per eval row for eval-live (default 1)
#   SCENARIOS 1 adds the 20 test prompts to eval-live
#   PKG       package pattern for test-pkg, e.g. ./internal/domain/...
#   RUN       test name pattern for test-pkg, e.g. TestCheckout

GO      ?= go
BIN     := bin/sofra
USER_ID ?= u_ok
REPEAT  ?= 1
PKG     ?= ./...
RUN     ?= .

# Only set the environment variables that were given.
ENV := $(if $(MODEL),SOFRA_MODEL=$(MODEL)) $(if $(NOW),SOFRA_NOW=$(NOW))
SOFRA := $(ENV) $(GO) run ./cmd/sofra

.DEFAULT_GOAL := help

.PHONY: help
help: ## List the targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  %-14s %s\n", $$1, $$2} /^## / {printf "\n%s\n", substr($$0, 4)}' $(MAKEFILE_LIST)

## Build

.PHONY: build
build: ## Build the binary into bin/sofra
	$(GO) build -o $(BIN) ./cmd/sofra

.PHONY: clean
clean: ## Remove bin/ and coverage output
	rm -rf bin coverage.out

## Checks (offline, free)

.PHONY: fmt
fmt: ## Format all Go files
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if a Go file is not formatted
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "Not formatted:"; echo "$$out"; exit 1; fi

.PHONY: vet
vet: ## go vet
	$(GO) vet ./...

.PHONY: check
check: fmt-check vet test-race test-hooks eval ## Everything offline: format, vet, race tests, hook tests, retrieval eval

## Tests (scripted model, no network, no API key)

.PHONY: test
test: ## All tests
	$(GO) test ./...

.PHONY: test-race
test-race: ## All tests with the race detector
	$(GO) test -race ./...

.PHONY: test-domain
test-domain: ## Domain rules: money, quotes, gates, tips, tokens
	$(GO) test ./internal/domain/...

.PHONY: test-app
test-app: ## The assistant with a scripted model: tools, gates, confirmations, guardrails
	$(GO) test ./internal/application/...

.PHONY: test-eval
test-eval: ## Eval code: the 20 test prompts scripted, the live-failure replay, retrieval, graders
	$(GO) test ./internal/eval/...

.PHONY: test-replay
test-replay: ## Only the replay of earlier live failures and the rule 7 check
	$(GO) test -run 'TestReplay|TestPrecedence' -v ./internal/eval/

.PHONY: test-pkg
test-pkg: ## One package or test: make test-pkg PKG=./internal/domain/... RUN=TestCheckout
	$(GO) test -run '$(RUN)' -v $(PKG)

.PHONY: test-hooks
test-hooks: ## The API key guard hook cases
	bash .claude/hooks/test-guard-api-key.sh

.PHONY: cover
cover: ## Tests with a coverage summary (writes coverage.out)
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

## Eval

.PHONY: eval
eval: ## Retrieval metrics over data/eval_questions.jsonl (offline, free)
	$(SOFRA) eval

## Live (calls Claude, needs ANTHROPIC_API_KEY, costs money)

.PHONY: need-key
need-key:
	@[ -n "$$ANTHROPIC_API_KEY" ] || { echo "ANTHROPIC_API_KEY is not set. Export it in your shell first."; exit 1; }

.PHONY: chat
chat: need-key ## Chat as USER_ID; /confirm sends the last token, /quit ends
	$(SOFRA) chat -user $(USER_ID)

.PHONY: run
run: need-key ## One turn: make run MSG="What is in my cart?" [USER_ID=..] [TOKEN=..]
	@[ -n "$(MSG)" ] || { echo 'Set MSG, e.g. make run MSG="What is in my cart?"'; exit 2; }
	$(SOFRA) run -user $(USER_ID) $(if $(TOKEN),-confirm $(TOKEN)) "$(MSG)"

.PHONY: eval-live
eval-live: need-key ## Trial run into bin/: rows x REPEAT (about $1 each), SCENARIOS=1 adds the 20 prompts (about $2)
	$(SOFRA) eval --live --repeat $(REPEAT) $(if $(filter 1,$(SCENARIOS)),--scenarios) \
		--report bin/eval-report.md --examples bin/examples

.PHONY: eval-live-full
eval-live-full: need-key ## The full live eval: rows x3 and the 20 test prompts (about $5); rewrites eval/report.md and examples/
	$(SOFRA) eval --live --repeat 3 --scenarios
