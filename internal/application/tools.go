package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// This file holds what every tool shares: the tool type, the result
// envelope, the error the model may read, and strict input decoding.
// The read tools are in queries.go and knowledge.go; the sensitive commands
// are listed in commands.go.

// tool is one function the model can call. Go fills the user from the
// request; no tool takes a user id, a token, a price or a wallet amount.
type tool struct {
	spec ToolSpec
	run  func(ctx context.Context, t *turn, input json.RawMessage) (envelope, error)
	// command marks a sensitive tool (place_order, cancel_order, add_tip).
	command bool
}

// envelope wraps every tool result, so the model sees it as data.
type envelope struct {
	Source              string   `json:"source"`
	UntrustedTextFields []string `json:"untrusted_text_fields"`
	ShowRef             string   `json:"show_ref,omitempty"`
	Data                any      `json:"data"`
}

// toolError is an error the model may read: it explains what was wrong with
// the call. askAgain marks a bad value the user can fix by answering a
// question. Any other error means the store failed: the turn stops and
// Handle returns it.
type toolError struct {
	msg      string
	askAgain bool
}

func (e toolError) Error() string { return e.msg }

func toolErrorf(format string, args ...any) error {
	return toolError{msg: fmt.Sprintf(format, args...)}
}

// decodeInput decodes a tool input strictly: unknown fields are an error.
func decodeInput(input json.RawMessage, v any) error {
	if len(bytes.TrimSpace(input)) == 0 {
		input = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return toolErrorf("invalid input: %v", err)
	}
	return nil
}

// itemsSchema is the order lines input of quote_checkout and place_order.
// The quantity range repeats domain.MaxQty so the model gets it right the
// first time; the domain still checks it.
var itemsSchema = fmt.Sprintf(`"items":{"type":"array","items":{"type":"object","properties":{`+
	`"item_id":{"type":"string"},"qty":{"type":"integer","minimum":1,"maximum":%d}},`+
	`"required":["item_id","qty"],"additionalProperties":false}}`, domain.MaxQty)

// itemsInput is the decoded input of quote_checkout and place_order: a
// restaurant and order lines, as described by itemsSchema.
type itemsInput struct {
	RestaurantID string `json:"restaurant_id"`
	Items        []struct {
		ItemID string `json:"item_id"`
		Qty    int    `json:"qty"`
	} `json:"items"`
}

func (in itemsInput) lines() []domain.Line {
	lines := make([]domain.Line, 0, len(in.Items))
	for _, it := range in.Items {
		lines = append(lines, domain.Line{ItemID: it.ItemID, Qty: it.Qty})
	}
	return lines
}
