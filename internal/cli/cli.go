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
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oguzyildirim/sofra/data"
	"github.com/oguzyildirim/sofra/internal/adapter/claude"
	"github.com/oguzyildirim/sofra/internal/adapter/clock"
	"github.com/oguzyildirim/sofra/internal/adapter/kb"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/config"
	"github.com/oguzyildirim/sofra/internal/eval"
	"github.com/oguzyildirim/sofra/internal/uispec"
	"github.com/oguzyildirim/sofra/internal/wiring"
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
  sofra eval --live [--repeat N] [--scenarios]     also run the eval rows (and the 20 test prompts) against Claude;
             [--report FILE] [--examples DIR]      writes eval/report.md and examples/NN.json (costs API calls)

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
		return evaluate(ctx, args[1:], env)
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, usage)
		return exitOK
	default:
		fmt.Fprintf(env.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return exitUsage
	}
}

// newAssistant builds the program for run and chat: fresh seed data, the
// knowledge index and a program clock that starts at NOW.
func newAssistant(ctx context.Context, env Env) (*application.Assistant, error) {
	cfg, err := config.Load(env.Getenv)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	model, err := env.NewModel(cfg)
	if err != nil {
		return nil, fmt.Errorf("create model: %w", err)
	}
	index, err := kb.Load(data.FS)
	if err != nil {
		return nil, fmt.Errorf("load knowledge base: %w", err)
	}
	w, err := wiring.Build(ctx, model, clock.NewRunning(cfg.Now, time.Now), index)
	if err != nil {
		return nil, err
	}
	return w.Assistant, nil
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
		pending = r.ConfirmToken()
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

// evaluate prints the retrieval report. With --live it also runs the eval
// rows (and with --scenarios the test prompts) against the model, and writes
// the report and the example outputs.
func evaluate(ctx context.Context, args []string, env Env) int {
	flags := flag.NewFlagSet("eval", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	live := flags.Bool("live", false, "run the eval rows against the model (costs API calls)")
	repeat := flags.Int("repeat", 1, "runs per eval row, for pass rates")
	scenarios := flags.Bool("scenarios", false, "also run the 20 test prompts and save examples (needs --live)")
	reportPath := flags.String("report", "eval/report.md", "where to write the report (with --live)")
	examplesDir := flags.String("examples", "examples", "where to write the test prompt outputs (with --scenarios)")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if flags.NArg() > 0 || (*scenarios && !*live) || *repeat < 1 {
		fmt.Fprintf(env.Stderr, "eval: --scenarios needs --live, and --repeat must be at least 1\n\n%s", usage)
		return exitUsage
	}
	index, err := kb.Load(data.FS)
	if err != nil {
		return fail(env.Stderr, fmt.Errorf("load knowledge base: %w", err))
	}
	rows, err := eval.LoadRows(data.FS)
	if err != nil {
		return fail(env.Stderr, err)
	}
	retrieval, err := eval.Retrieval(ctx, rows, index)
	if err != nil {
		return fail(env.Stderr, err)
	}
	if !*live {
		if err := retrieval.Write(env.Stdout); err != nil {
			return fail(env.Stderr, err)
		}
		return exitOK
	}

	cfg, err := config.Load(env.Getenv)
	if err != nil {
		return fail(env.Stderr, fmt.Errorf("load config: %w", err))
	}
	runner := eval.Runner{Index: index, Now: cfg.Now, NewModel: func(string) (application.Model, error) {
		return env.NewModel(cfg)
	}}
	summary := eval.Summary{Model: cfg.Model, Now: cfg.Now, RunAt: time.Now(), Repeat: *repeat, Retrieval: &retrieval}
	answers, err := runner.Answers(ctx, rows, *repeat)
	if err != nil {
		return fail(env.Stderr, err)
	}
	summary.Answers = &answers
	if *scenarios {
		prompts, err := runner.Scenarios(ctx, eval.TestPrompts())
		if err != nil {
			return fail(env.Stderr, err)
		}
		summary.Scenarios = &prompts
		if err := prompts.WriteExamples(*examplesDir); err != nil {
			return fail(env.Stderr, err)
		}
	}
	if err := writeReport(*reportPath, summary); err != nil {
		return fail(env.Stderr, err)
	}
	printSummary(env.Stdout, summary, *reportPath)
	return exitOK
}

func writeReport(path string, s eval.Summary) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create report dir: %w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	if err := eval.WriteMarkdown(f, s); err != nil {
		_ = f.Close() // the write error is the one to report
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close report: %w", err)
	}
	return nil
}

func printSummary(w io.Writer, s eval.Summary, path string) {
	passed, rows := s.Answers.RowsPassed()
	fmt.Fprintf(w, "eval rows passed (every run): %d/%d\n", passed, rows)
	if s.Scenarios != nil {
		passed, n := s.Scenarios.Passed()
		fmt.Fprintf(w, "test prompts passed: %d/%d\n", passed, n)
	}
	fmt.Fprintf(w, "report: %s\n", path)
}
