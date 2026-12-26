// Package sqlc provides the sqlc codegen plugin entry point and
// configuration parsing for sqlc-gen-template.
package sqlc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// PluginName is the name under which this plugin is typically registered
// in sqlc.yaml.
const PluginName = "template"

// Options holds plugin-specific options decoded from the JSON payload
// that sqlc sends in GenerateRequest.PluginOptions.
type Options struct {
	// TemplateDir is the directory to walk for *.tmpl files. Required.
	// Relative paths resolve against the sqlc configuration directory.
	TemplateDir string `json:"template_dir"`
	// Extra is a free-form map surfaced to templates as .Options.Extra.
	Extra map[string]any `json:"extra,omitempty"`
}

// ParseOptions decodes the JSON plugin options payload. Unknown fields and
// trailing tokens are rejected to catch typos in sqlc.yaml. An empty or
// whitespace-only payload yields zero-value Options, which then fails Validate().
func ParseOptions(data []byte) (Options, error) {
	var opts Options
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return opts, opts.Validate()
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&opts); err != nil {
		return opts, fmt.Errorf("decode plugin options: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return opts, fmt.Errorf("decode plugin options: unexpected trailing data")
	}
	return opts, opts.Validate()
}

// Validate returns an error if required options are missing.
func (o Options) Validate() error {
	if o.TemplateDir == "" {
		return fmt.Errorf("plugin option %q is required", "template_dir")
	}
	return nil
}
