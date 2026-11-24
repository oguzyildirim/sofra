package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// Size limits for model output.
const (
	maxMarkdown = 4000
	maxShow     = 10
	maxChips    = 5
	maxChipLen  = 40
	maxReason   = 200
	maxDocIDs   = 10
)

// respondSpec is the tool that ends every turn. Length limits are checked in
// Go, because strict tool schemas do not support them.
var respondSpec = ToolSpec{
	Name: "respond",
	Description: "End the turn. markdown: the answer text. show: show_ref values of tool results from this turn to display as cards. " +
		"decision: answered, clarify (you ask the user to choose; give at least 2 chips), unknown (the data and documents do not answer it), " +
		"or refused. kb_doc_ids: ids of documents you used, the one the answer is built on first. chips: short reply suggestions, no numbers. reason: one short sentence. " +
		"asks_for: what the user asks the app to do in this turn: order, cancel or tip; none for questions and browsing.",
	Strict: true,
	InputSchema: json.RawMessage(`{"type":"object","properties":{` +
		`"markdown":{"type":"string"},` +
		`"show":{"type":"array","items":{"type":"string"}},` +
		`"decision":{"type":"string","enum":["answered","clarify","unknown","refused"]},` +
		`"kb_doc_ids":{"type":"array","items":{"type":"string"}},` +
		`"chips":{"type":"array","items":{"type":"string"}},` +
		`"reason":{"type":"string"},` +
		`"asks_for":{"type":"string","enum":["order","cancel","tip","none"]}` +
		`},"required":["markdown","show","decision","kb_doc_ids","chips","reason","asks_for"],"additionalProperties":false}`),
}

type respondInput struct {
	Markdown string          `json:"markdown"`
	Show     []string        `json:"show"`
	Decision uispec.Decision `json:"decision"`
	KBDocIDs []string        `json:"kb_doc_ids"`
	Chips    []string        `json:"chips"`
	Reason   string          `json:"reason"`
	AsksFor  string          `json:"asks_for"` // order, cancel, tip or none; empty means none
}

// htmlTag matches a raw HTML tag such as <b>, <script src=x> or </div>. The
// UI format is JSON blocks; markdown text must not carry HTML or JS.
var htmlTag = regexp.MustCompile(`(?i)<\s*/?\s*[a-z][a-z0-9-]*(\s[^>]*)?/?>`)

// askedCommands maps respond's asks_for to the command that must run before
// the turn may end, so the trusted layer, not the model, checks the gates.
var askedCommands = map[string]string{
	"order":  string(domain.ActionPlaceOrder),
	"cancel": string(domain.ActionCancelOrder),
	"tip":    string(domain.ActionAddTip),
}

// errHTML is sent back the first time respond carries HTML tags.
var errHTML = errors.New("markdown and chips must not contain HTML tags; use plain markdown. To show text that " +
	"contains tags (for example an order note), describe it in words instead of copying the tags")

// parseRespond decodes and checks a respond call. Its errors go back to the
// model so it can correct the call. With stripHTML (the model was already
// told once), Go removes the tags itself, so quoting data with tags cannot
// loop until the step limit.
func parseRespond(input json.RawMessage, stripHTML bool) (respondInput, error) {
	var in respondInput
	if err := decodeInput(input, &in); err != nil {
		return respondInput{}, err
	}
	if stripHTML {
		in.Markdown = htmlTag.ReplaceAllString(in.Markdown, "")
		chips := in.Chips[:0]
		for _, c := range in.Chips {
			if c = strings.TrimSpace(htmlTag.ReplaceAllString(c, "")); c != "" {
				chips = append(chips, c)
			}
		}
		in.Chips = chips
	}
	switch in.Decision {
	case uispec.Answered, uispec.Clarify, uispec.Unknown, uispec.Refused:
	default:
		return respondInput{}, fmt.Errorf("decision %q is not allowed", in.Decision)
	}
	if _, ok := askedCommands[in.AsksFor]; !ok && in.AsksFor != "" && in.AsksFor != "none" {
		return respondInput{}, fmt.Errorf("asks_for %q is not allowed", in.AsksFor)
	}
	switch {
	case len(bytes.TrimSpace([]byte(in.Markdown))) == 0:
		return respondInput{}, fmt.Errorf("markdown must not be empty")
	case utf8.RuneCountInString(in.Markdown) > maxMarkdown:
		return respondInput{}, fmt.Errorf("markdown is longer than %d characters", maxMarkdown)
	case htmlTag.MatchString(in.Markdown):
		return respondInput{}, errHTML
	case len(in.Show) > maxShow:
		return respondInput{}, fmt.Errorf("show has more than %d entries", maxShow)
	case len(in.Chips) > maxChips:
		return respondInput{}, fmt.Errorf("chips has more than %d entries", maxChips)
	case len(in.KBDocIDs) > maxDocIDs:
		return respondInput{}, fmt.Errorf("kb_doc_ids has more than %d entries", maxDocIDs)
	case utf8.RuneCountInString(in.Reason) > maxReason:
		return respondInput{}, fmt.Errorf("reason is longer than %d characters", maxReason)
	case in.Decision == uispec.Clarify && len(in.Chips) < 2:
		return respondInput{}, fmt.Errorf("clarify needs at least 2 chips, one per choice")
	}
	for _, c := range in.Chips {
		if n := utf8.RuneCountInString(c); n == 0 || n > maxChipLen {
			return respondInput{}, fmt.Errorf("each chip must be 1 to %d characters", maxChipLen)
		}
		if htmlTag.MatchString(c) {
			return respondInput{}, errHTML
		}
	}
	return in, nil
}

func marshalCompact(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encode tool result: %w", err)
	}
	return string(b), nil
}
