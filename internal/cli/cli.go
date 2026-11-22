// Package cli is the sofra command line: it reads config, wires the
// adapters and runs one turn (run) or a conversation (chat).
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/claude"
	"github.com/oguzyildirim/sofra/internal/adapter/clock"
	"github.com/oguzyildirim/sofra/internal/adapter/kb"
	"github.com/oguzyildirim/sofra/internal/adapter/memstore"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/config"
	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/eval"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

const defaultUser = "u_ok"

var usage = fmt.Sprintf(`usage:
  sofra run  [-user ID] [-confirm TOKEN] MESSAGE   one turn, prints the response JSON
  sofra chat [-user ID]                            a conversation; /confirm sends the last token, /quit ends
  sofra eval                                       retrieval metrics over data/eval_questions.jsonl (no API key)

The user defaults to %s. Each command starts from fresh seed data, so a token
is valid only inside the chat session that issued it; with run, -confirm
checks that a token from anywhere else is rejected.

Environment: ANTHROPIC_API_KEY (required for Claude), SOFRA_MODEL (default
%s), SOFRA_NOW (default %s).
`, defaultUser, config.DefaultModel, config.DefaultNow)

// ModelFactory builds the Model from the config.
type ModelFactory func(config.Config) (application.Model, error)

// Env is everything Run needs from the process.
type Env struct {
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
	Getenv   func(string) string
	NewModel ModelFactory
}

// ClaudeModel is the production ModelFactory.
func ClaudeModel(cfg config.Config) (application.Model, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is not set; export it (see .env.example)")
	}
	return claude.New(claude.Config{APIKey: cfg.APIKey, Model: cfg.Model}), nil
}

// Run runs the command in args and returns the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "run":
		return runOnce(ctx, args[1:], env)
	case "chat":
		return chat(ctx, args[1:], env)
	case "eval":
		if len(args) > 1 {
			fmt.Fprintf(env.Stderr, "eval takes no arguments yet\n\n%s", usage)
			return exitUsage
		}
		return evaluate(ctx, env)
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, usage)
		return exitOK
	default:
		fmt.Fprintf(env.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return exitUsage
	}
}

// newAssistant wires a fresh store and the assistant. This is the
// composition root.
func newAssistant(ctx context.Context, env Env) (*application.Assistant, error) {
	cfg, err := config.Load(env.Getenv)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	model, err := env.NewModel(cfg)
	if err != nil {
		return nil, fmt.Errorf("create model: %w", err)
	}
	store, err := memstore.Load(data.FS)
	if err != nil {
		return nil, fmt.Errorf("load seed data: %w", err)
	}
	index, err := kb.Load(data.FS)
	if err != nil {
		return nil, fmt.Errorf("load knowledge base: %w", err)
	}
	validator, err := uispec.NewValidator()
	if err != nil {
		return nil, fmt.Errorf("create validator: %w", err)
	}
	a, err := application.NewAssistant(ctx, application.Deps{
		Model:         model,
		Clock:         clock.NewRunning(cfg.Now, time.Now),
		Users:         store.Users(),
		Restaurants:   store.Restaurants(),
		Carts:         store.Carts(),
		Orders:        store.Orders(),
		Confirmations: store.Confirmations(),
		UnitOfWork:    store,
		Retriever:     index,
		Checkout:      domain.NewCheckout(domain.CurrentDeliveryPolicy()),
		Validator:     validator,
	})
	if err != nil {
		return nil, fmt.Errorf("create assistant: %w", err)
	}
	return a, nil
}

func runOnce(ctx context.Context, args []string, env Env) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	user := fs.String("user", defaultUser, "user id")
	token := fs.String("confirm", "", "confirm token from an earlier confirmation_prompt")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	msg := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if msg == "" {
		fmt.Fprintf(env.Stderr, "run needs a message\n\n%s", usage)
		return exitUsage
	}
	a, err := newAssistant(ctx, env)
	if err != nil {
		return fail(env.Stderr, err)
	}
	r, err := a.Handle(ctx, application.Request{UserID: *user, Message: msg, ConfirmToken: *token})
	if err != nil {
		return fail(env.Stderr, err)
	}
	if err := printResponse(env.Stdout, r); err != nil {
		return fail(env.Stderr, err)
	}
	return exitOK
}

func chat(ctx context.Context, args []string, env Env) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	user := fs.String("user", defaultUser, "user id")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	a, err := newAssistant(ctx, env)
	if err != nil {
		return fail(env.Stderr, err)
	}
	fmt.Fprintf(env.Stderr, "Chatting as %s. /confirm sends the last confirm token, /quit ends.\n", *user)

	var history []application.HistoryMessage
	pending := ""
	in := bufio.NewScanner(env.Stdin)
	for {
		fmt.Fprint(env.Stderr, "> ")
		if !in.Scan() {
			break
		}
		line := strings.TrimSpace(in.Text())
		req := application.Request{UserID: *user, Message: line, History: history}
		switch line {
		case "":
			continue
		case "/quit":
			return exitOK
		case "/confirm":
			if pending == "" {
				fmt.Fprintln(env.Stderr, "nothing to confirm")
				continue
			}
			req.Message, req.ConfirmToken = "Confirm.", pending
		}
		r, err := a.Handle(ctx, req)
		if err != nil {
			return fail(env.Stderr, err)
		}
		if err := printResponse(env.Stdout, r); err != nil {
			return fail(env.Stderr, err)
		}
		pending = confirmToken(r)
		history = append(history,
			application.HistoryMessage{Role: application.RoleUser, Text: req.Message},
			application.HistoryMessage{Role: application.RoleAssistant, Text: responseText(r)},
		)
	}
	if err := in.Err(); err != nil {
		return fail(env.Stderr, err)
	}
	return exitOK
}

func printResponse(w io.Writer, r uispec.Response) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	if _, err := fmt.Fprintf(w, "%s\n", b); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return nil
}

// fail reports an error and returns the error exit code.
func fail(w io.Writer, err error) int {
	fmt.Fprintln(w, "error:", err)
	return exitError
}

// responseText is what the assistant said, for the conversation history.
func responseText(r uispec.Response) string {
	var parts []string
	for _, b := range r.Blocks {
		switch b := b.(type) {
		case uispec.Text:
			parts = append(parts, b.Markdown)
		case uispec.Error:
			parts = append(parts, b.Message)
		}
	}
	return strings.Join(parts, "\n")
}

// confirmToken returns the token of the response's confirmation_prompt, if
// any. The client, not the model, keeps it and sends it back.
func confirmToken(r uispec.Response) string {
	for _, b := range r.Blocks {
		if p, ok := b.(uispec.ConfirmationPrompt); ok {
			return p.ConfirmToken
		}
	}
	return ""
}

// evaluate prints the retrieval report. It needs no model and no API key.
func evaluate(ctx context.Context, env Env) int {
	index, err := kb.Load(data.FS)
	if err != nil {
		return fail(env.Stderr, fmt.Errorf("load knowledge base: %w", err))
	}
	rows, err := eval.LoadRows(data.FS)
	if err != nil {
		return fail(env.Stderr, err)
	}
	report, err := eval.Retrieval(ctx, rows, index)
	if err != nil {
		return fail(env.Stderr, err)
	}
	if err := report.Write(env.Stdout); err != nil {
		return fail(env.Stderr, err)
	}
	return exitOK
}
