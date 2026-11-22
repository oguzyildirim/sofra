// Package schema embeds the UI spec JSON Schema so code and tests use the
// same file the case defines.
package schema

import _ "embed"

// UISpec is the content of ui_spec.schema.json.
//
//go:embed ui_spec.schema.json
var UISpec []byte

// UISpecID is the $id declared in the schema file.
const UISpecID = "https://sofra.example/ui_spec.schema.json"
