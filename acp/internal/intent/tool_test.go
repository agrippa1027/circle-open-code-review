// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package intent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestSubmitIntentToolSchema(t *testing.T) {
	tool := SubmitIntentTool()
	if tool.Name != submitIntentToolName || tool.Description == "" {
		t.Fatalf("tool = %+v", tool)
	}
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	want := map[string]bool{
		"action": true, "review": true, "scan": true, "extra": true,
		"question": true, "missing": true, "reason": true, "hint": true,
	}
	if len(schema.Properties) != len(want) {
		t.Fatalf("properties = %v, want exactly the allowed set", schema.Properties)
	}
	for k := range schema.Properties {
		if !want[k] {
			t.Fatalf("schema exposes unexpected property %q", k)
		}
	}
	// No adapter-owned or infrastructure flag is expressible.
	for _, forbidden := range []string{"format", "audience", "color", "output", "repo", "rule", "model", "provider", "ocr_binary", "binary", "staged", "resume"} {
		if _, ok := schema.Properties[forbidden]; ok {
			t.Fatalf("schema exposes forbidden property %q", forbidden)
		}
	}
	if len(schema.Required) != 1 || schema.Required[0] != "action" {
		t.Fatalf("required = %v, want [action]", schema.Required)
	}
}

func TestSystemPromptEmbedded(t *testing.T) {
	sum := sha256.Sum256([]byte(systemPrompt))
	if got := hex.EncodeToString(sum[:]); got != "e618bb2749964c815b1cc9382befe3135328e2d61e3222cf85d886fcff488164" {
		t.Fatalf("system prompt hash = %s", got)
	}
	for _, want := range []string{"submit_intent", "HEAD~1", "/review --commit HEAD", "Do not default to English"} {
		if !strings.Contains(systemPrompt, want) {
			t.Errorf("system prompt missing %q", want)
		}
	}
}

func TestBuildUserPromptWithoutState(t *testing.T) {
	if got := buildUserPrompt("hello", nil); got != "User request:\nhello" {
		t.Fatalf("prompt = %q", got)
	}
}
