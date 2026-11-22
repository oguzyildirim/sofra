package uispec

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/oguzyildirim/sofra/schema"
)

// Validator checks responses against schema/ui_spec.schema.json.
type Validator struct {
	schema *jsonschema.Schema
}

// NewValidator compiles the embedded schema.
func NewValidator() (*Validator, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.UISpec))
	if err != nil {
		return nil, fmt.Errorf("parse ui spec schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	if err := c.AddResource(schema.UISpecID, doc); err != nil {
		return nil, fmt.Errorf("add ui spec schema: %w", err)
	}
	s, err := c.Compile(schema.UISpecID)
	if err != nil {
		return nil, fmt.Errorf("compile ui spec schema: %w", err)
	}
	return &Validator{schema: s}, nil
}

// Validate encodes the response and checks it against the schema.
func (v *Validator) Validate(r Response) error {
	b, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	return v.ValidateJSON(b)
}

// ValidateJSON checks an encoded response against the schema.
func (v *Validator) ValidateJSON(b []byte) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("parse response: %w", err)
	}
	if err := v.schema.Validate(doc); err != nil {
		return fmt.Errorf("response does not match the ui spec schema: %w", err)
	}
	return nil
}
