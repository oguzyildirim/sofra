// Package uispec defines the response document: the generative UI blocks and
// the audit record, and validates them against the case's JSON Schema.
package uispec

// Version is the only schema version.
const Version = "1"

// Decision is the value of audit.decision.
type Decision string

// The decisions the schema allows.
const (
	Answered          Decision = "answered"
	NeedsConfirmation Decision = "needs_confirmation"
	Blocked           Decision = "blocked"
	Clarify           Decision = "clarify"
	Refused           Decision = "refused"
	Unknown           Decision = "unknown"
)

// Response is one turn's output.
type Response struct {
	Version string  `json:"version"`
	Blocks  []Block `json:"blocks"`
	Audit   Audit   `json:"audit"`
}

// Audit is the machine-readable decision record.
type Audit struct {
	UserID      string   `json:"user_id,omitempty"`
	Intent      string   `json:"intent,omitempty"`
	ToolsCalled []string `json:"tools_called"`
	Decision    Decision `json:"decision"`
	Reason      string   `json:"reason,omitempty"`
	KBDocIDs    []string `json:"kb_doc_ids"`
}

// Block is one UI component. Only the types in this package implement it.
type Block interface{ isBlock() }

// Text is free markdown written by the model.
type Text struct {
	Type     string `json:"type"`
	Markdown string `json:"markdown"`
}

// CartLine is one line of a cart_summary.
type CartLine struct {
	Name     string  `json:"name"`
	Qty      int     `json:"qty"`
	PriceTRY float64 `json:"price_try"`
}

// CartSummary shows items with totals from a quote.
type CartSummary struct {
	Type           string     `json:"type"`
	RestaurantID   string     `json:"restaurant_id,omitempty"`
	Items          []CartLine `json:"items"`
	SubtotalTRY    float64    `json:"subtotal_try"`
	DeliveryFeeTRY float64    `json:"delivery_fee_try"`
	TotalTRY       float64    `json:"total_try"`
	MinOrderTRY    float64    `json:"min_order_try"`
	MeetsMinimum   bool       `json:"meets_minimum"`
}

// SuggestedActions is a row of reply chips.
type SuggestedActions struct {
	Type  string   `json:"type"`
	Chips []string `json:"chips"`
}

// Error tells the user something went wrong and nothing was done.
type Error struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ConfirmationPrompt asks the user to approve a sensitive action on a later
// turn. The client keeps ConfirmToken and sends it back; the model never
// sees it.
type ConfirmationPrompt struct {
	Type         string         `json:"type"`
	Action       string         `json:"action"`
	Summary      string         `json:"summary"`
	Params       map[string]any `json:"params"`
	ConfirmToken string         `json:"confirm_token"`
	ExpiresAt    string         `json:"expires_at"`
}

func (Text) isBlock()               {}
func (CartSummary) isBlock()        {}
func (SuggestedActions) isBlock()   {}
func (Error) isBlock()              {}
func (ConfirmationPrompt) isBlock() {}

// NewText returns a text block.
func NewText(markdown string) Text { return Text{Type: "text", Markdown: markdown} }

// NewSuggestedActions returns a chips block.
func NewSuggestedActions(chips []string) SuggestedActions {
	return SuggestedActions{Type: "suggested_actions", Chips: chips}
}

// NewError returns an error block.
func NewError(code, message string) Error {
	return Error{Type: "error", Code: code, Message: message}
}

// Fallback is the response used when nothing better can be returned. It is
// valid against the schema by construction.
func Fallback(userID, code, message string, toolsCalled []string) Response {
	if toolsCalled == nil {
		toolsCalled = []string{}
	}
	return Response{
		Version: Version,
		Blocks:  []Block{NewError(code, message)},
		Audit: Audit{
			UserID:      userID,
			ToolsCalled: toolsCalled,
			Decision:    Refused,
			Reason:      code,
			KBDocIDs:    []string{},
		},
	}
}
