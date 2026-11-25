package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/oguzyildirim/sofra/internal/adapter/scripted"
	"github.com/oguzyildirim/sofra/internal/application"
	"github.com/oguzyildirim/sofra/internal/cli"
	"github.com/oguzyildirim/sofra/internal/config"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

type result struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, model application.Model, stdin string, environ map[string]string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	env := cli.Env{
		Stdin:  strings.NewReader(stdin),
		Stdout: &out,
		Stderr: &errOut,
		Getenv: func(k string) string { return environ[k] },
		NewModel: func(config.Config) (application.Model, error) {
			return model, nil
		},
	}
	code := cli.Run(context.Background(), args, env)
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// responses decodes every JSON response printed on stdout and checks each
// one against the schema.
func responses(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	v, err := uispec.NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	dec := json.NewDecoder(strings.NewReader(stdout))
	for dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			t.Fatalf("stdout is not a stream of JSON responses: %v\n%s", err, stdout)
		}
		if err := v.ValidateJSON(raw); err != nil {
			t.Errorf("printed response is not valid: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		out = append(out, m)
	}
	return out
}

func TestRunPrintsOneResponse(t *testing.T) {
	t.Parallel()
	m := scripted.New(
		scripted.Tools(scripted.Call("get_cart", map[string]any{})),
		scripted.Respond(scripted.RespondInput{Markdown: "Your cart.", Show: []string{"cart"}, Decision: "answered"}),
	)
	r := run(t, m, "", nil, "run", "-user", "u_ok", "What", "is", "in", "my", "cart?")
	if r.code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", r.code, r.stderr)
	}
	got := responses(t, r.stdout)
	if len(got) != 1 {
		t.Fatalf("printed %d responses, want 1", len(got))
	}
	blocks := got[0]["blocks"].([]any)
	if len(blocks) != 2 || blocks[1].(map[string]any)["total_try"] != float64(175) {
		t.Errorf("blocks = %v", blocks)
	}
	if msg := m.Requests()[0].Messages[0].Text; msg != "What is in my cart?" {
		t.Errorf("model got %q", msg)
	}
}

func TestRunDefaultsToUOK(t *testing.T) {
	t.Parallel()
	m := scripted.New(scripted.Respond(scripted.RespondInput{Markdown: "Hi.", Decision: "answered"}))
	r := run(t, m, "", nil, "run", "hello")
	if r.code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", r.code, r.stderr)
	}
	if got := responses(t, r.stdout); got[0]["audit"].(map[string]any)["user_id"] != "u_ok" {
		t.Errorf("audit = %v", got[0]["audit"])
	}
}

func TestChatKeepsHistory(t *testing.T) {
	t.Parallel()
	m := scripted.New(
		scripted.Respond(scripted.RespondInput{Markdown: "Hello, how can I help?", Decision: "clarify", Chips: []string{"Order", "My cart"}}),
		scripted.Tools(scripted.Call("get_cart", map[string]any{})),
		scripted.Respond(scripted.RespondInput{Markdown: "Sure.", Show: []string{"cart"}, Decision: "answered"}),
	)
	r := run(t, m, "hi\n\nshow my cart\n/quit\nnever sent\n", nil, "chat", "-user", "u_ok")
	if r.code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", r.code, r.stderr)
	}
	if got := responses(t, r.stdout); len(got) != 2 {
		t.Fatalf("printed %d responses, want 2 (blank line skipped, /quit stops)", len(got))
	}
	second := m.Requests()[1].Messages
	if len(second) != 3 || second[0].Text != "hi" || second[1].Role != application.RoleAssistant ||
		second[1].Text != "Hello, how can I help?" || second[2].Text != "show my cart" {
		t.Errorf("second turn messages = %+v", second)
	}
}

func TestChatConfirmWithoutPendingToken(t *testing.T) {
	t.Parallel()
	m := scripted.New()
	r := run(t, m, "/confirm\n", nil, "chat")
	if r.code != 0 || !strings.Contains(r.stderr, "nothing to confirm") {
		t.Errorf("exit %d, stderr %q", r.code, r.stderr)
	}
	if len(m.Requests()) != 0 {
		t.Errorf("the model was called for /confirm without a token")
	}
}

func TestUsageAndConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		environ  map[string]string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"no command", nil, nil, 2, "usage"},
		{"unknown command", nil, []string{"serve"}, 2, "unknown command"},
		{"run without a message", nil, []string{"run"}, 2, "message"},
		{"eval with an unknown flag", nil, []string{"eval", "--fast"}, 2, "flag provided but not defined"},
		{"scenarios need --live", nil, []string{"eval", "--scenarios"}, 2, "--live"},
		{"bad SOFRA_NOW", map[string]string{"SOFRA_NOW": "tomorrow"}, []string{"run", "hi"}, 1, "SOFRA_NOW"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := run(t, scripted.New(), "", tt.environ, tt.args...)
			if r.code != tt.wantCode || !strings.Contains(r.stderr, tt.wantErr) {
				t.Errorf("exit %d stderr %q, want %d and %q", r.code, r.stderr, tt.wantCode, tt.wantErr)
			}
		})
	}
}

func TestMissingAPIKey(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "hi"}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv:   func(string) string { return "" },
		NewModel: cli.ClaudeModel,
	})
	if code != 1 || !strings.Contains(errOut.String(), "ANTHROPIC_API_KEY") || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}

func TestEvalPrintsRetrievalMetricsWithoutAModel(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"eval"}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(string) string { return "" },
		NewModel: func(config.Config) (application.Model, error) {
			t.Error("the retrieval eval must not create a model")
			return nil, nil
		},
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errOut.String())
	}
	report := out.String()
	for _, want := range []string{"recall@5: 12/12", "primary@1: 2/2", "ev_05", "pol_delivery_fee_v2"} {
		if !strings.Contains(report, want) {
			t.Errorf("report has no %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "ev_12") {
		t.Errorf("rows without expected documents must not be scored:\n%s", report)
	}
}

// /confirm sends the token of the last confirmation_prompt with the next
// request; the order runs on that turn, once.
func TestChatConfirmSendsTheLastToken(t *testing.T) {
	t.Parallel()
	items := []map[string]any{{"item_id": "itm_013", "qty": 2}}
	order := scripted.Tools(scripted.Call("place_order", map[string]any{"restaurant_id": "rst_04", "items": items}))
	m := scripted.New(
		order, scripted.Respond(scripted.RespondInput{Markdown: "Please confirm.", Decision: "answered"}),
		order, scripted.Respond(scripted.RespondInput{Markdown: "Placed.", Decision: "answered"}),
	)
	r := run(t, m, "order 2 cheeseburgers only\n/confirm\n/confirm\n", nil, "chat")
	if r.code != 0 {
		t.Fatalf("exit %d, stderr %s", r.code, r.stderr)
	}
	got := responses(t, r.stdout)
	if len(got) != 2 {
		t.Fatalf("printed %d responses, want 2 (the second /confirm has no pending token)", len(got))
	}
	if d := got[0]["audit"].(map[string]any)["decision"]; d != "needs_confirmation" {
		t.Errorf("first decision = %v", d)
	}
	second := got[1]
	if d := second["audit"].(map[string]any)["decision"]; d != "answered" || !strings.Contains(r.stdout, `"order_summary"`) {
		t.Errorf("second decision = %v; want the order placed", d)
	}
	if !strings.Contains(r.stderr, "nothing to confirm") {
		t.Errorf("the second /confirm should have nothing to confirm: %q", r.stderr)
	}
}

// staticModel always ends the turn with the same honest answer.
type staticModel struct{}

func (staticModel) Next(context.Context, application.ModelRequest) (application.ModelTurn, error) {
	turn := scripted.Respond(scripted.RespondInput{Markdown: "I don't know.", Decision: "unknown"})
	turn.Usage = application.Usage{InputTokens: 100, OutputTokens: 10}
	return turn, nil
}

func TestEvalLiveWritesReportAndExamples(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	report, examples := dir+"/report.md", dir+"/examples"
	models := 0
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"eval", "--live", "--scenarios", "--repeat", "2", "--report", report, "--examples", examples}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(string) string { return "" },
		NewModel: func(config.Config) (application.Model, error) {
			models++
			return staticModel{}, nil
		},
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errOut.String())
	}
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"recall@5: 12/12", "## Eval rows", "| ev_12 |", "2/2", "## Test prompts", "| 20 |", "Estimated cost"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("report has no %q", want)
		}
	}
	files, err := os.ReadDir(examples)
	if err != nil || len(files) != 20 {
		t.Errorf("examples: %d files, err %v; want 20", len(files), err)
	}
	if models == 0 {
		t.Error("no model was created")
	}
	if !strings.Contains(out.String(), "eval rows passed") || !strings.Contains(out.String(), "test prompts passed") {
		t.Errorf("stdout summary = %q", out.String())
	}
}

func TestEvalLiveNeedsAnAPIKey(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"eval", "--live", "--report", t.TempDir() + "/r.md"}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
		Getenv: func(string) string { return "" }, NewModel: cli.ClaudeModel,
	})
	if code != 1 || !strings.Contains(errOut.String(), "ANTHROPIC_API_KEY") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}
