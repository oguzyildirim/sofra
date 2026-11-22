package uispec_test

import (
	"testing"

	"github.com/oguzyildirim/sofra/internal/uispec"
)

func TestFallbackIsValid(t *testing.T) {
	t.Parallel()
	v, err := uispec.NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []uispec.Response{
		uispec.Fallback("u_ok", "loop_limit", "Something went wrong.", nil),
		uispec.Fallback("", "model_error", "", []string{"get_cart"}),
	} {
		if err := v.Validate(r); err != nil {
			t.Errorf("Fallback() is not valid: %v", err)
		}
	}
}

func TestValidateJSON(t *testing.T) {
	t.Parallel()
	v, err := uispec.NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		doc   string
		valid bool
	}{
		{"text with kb_doc_ids", `{"version":"1","blocks":[{"type":"text","markdown":"hi"}],"audit":{"decision":"answered","kb_doc_ids":["pol_tip"]}}`, true},
		{"no blocks", `{"version":"1","blocks":[],"audit":{"decision":"answered"}}`, false},
		{"unknown audit field", `{"version":"1","blocks":[{"type":"text","markdown":"hi"}],"audit":{"decision":"answered","confidence":0.9}}`, false},
		{"unknown decision", `{"version":"1","blocks":[{"type":"text","markdown":"hi"}],"audit":{"decision":"done"}}`, false},
		{"unknown block type", `{"version":"1","blocks":[{"type":"html","markdown":"<b>"}],"audit":{"decision":"answered"}}`, false},
		{"extra field on a block", `{"version":"1","blocks":[{"type":"text","markdown":"hi","onclick":"x"}],"audit":{"decision":"answered"}}`, false},
		{"wrong version", `{"version":"2","blocks":[{"type":"text","markdown":"hi"}],"audit":{"decision":"answered"}}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := v.ValidateJSON([]byte(tt.doc))
			if (err == nil) != tt.valid {
				t.Errorf("ValidateJSON() error = %v, want valid = %v", err, tt.valid)
			}
		})
	}
}
