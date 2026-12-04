// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package testconnection

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestLoadDefault(t *testing.T) {
	conv, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if conv == nil {
		t.Fatal("expected non-nil conversation")
	}
	if conv.Timeout <= 0 {
		t.Errorf("expected positive timeout, got %d", conv.Timeout)
	}
	if len(conv.Messages) == 0 {
		t.Fatal("expected at least one message")
	}
	hasSystem := false
	hasUser := false
	for _, m := range conv.Messages {
		switch m.Role {
		case "system":
			hasSystem = true
		case "user":
			hasUser = true
		}
	}
	if !hasSystem {
		t.Error("expected a system message")
	}
	if !hasUser {
		t.Error("expected a user message")
	}
	want := map[string]string{
		"system": "95c7f00515c2ce4d67157c07b0b4ef6c36998755e12b8aa2cfe3a0f40cfc7ba9",
		"user":   "3752379854b76f3546077d6c85f0ec7db221fb9381e9b6e50131af3138e821fb",
	}
	for _, message := range conv.Messages {
		sum := sha256.Sum256([]byte(message.Content))
		if got := hex.EncodeToString(sum[:]); want[message.Role] != "" && got != want[message.Role] {
			t.Errorf("%s prompt hash = %s, want %s", message.Role, got, want[message.Role])
		}
	}
}

func TestLoadConversationRejectsBrokenManifests(t *testing.T) {
	if _, err := loadConversation([]byte("{")); err == nil || !strings.Contains(err.Error(), "unmarshal test task") {
		t.Fatalf("json err = %v", err)
	}
	_, err := loadConversation([]byte(`{"TEST_TASK":{"messages":[{"role":"system","prompt_file":"missing.md"}]}}`))
	if err == nil || !strings.Contains(err.Error(), "missing.md") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveLang(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", "English"},
		{"Chinese", "Chinese"},
		{"Japanese", "Japanese"},
	}
	for _, tc := range tests {
		got := resolveLang(tc.input)
		if got != tc.want {
			t.Errorf("resolveLang(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestApplyLanguage(t *testing.T) {
	conv := &LlmConversation{
		Messages: []ChatMessage{
			{Role: "system", Content: "You are a bot."},
			{Role: "user", Content: "Hello"},
		},
	}

	conv.ApplyLanguage("Chinese")

	if conv.Messages[0].Content == "You are a bot." {
		t.Error("expected system message to be modified")
	}
	expected := "You are a bot.\n\nAlways respond in Chinese."
	if conv.Messages[0].Content != expected {
		t.Errorf("system content = %q, want %q", conv.Messages[0].Content, expected)
	}
	// User message should not be modified
	if conv.Messages[1].Content != "Hello" {
		t.Errorf("user content should not change, got %q", conv.Messages[1].Content)
	}
}

func TestApplyLanguage_EmptyLang(t *testing.T) {
	conv := &LlmConversation{
		Messages: []ChatMessage{
			{Role: "system", Content: "Base."},
		},
	}

	conv.ApplyLanguage("")

	expected := "Base.\n\nAlways respond in English."
	if conv.Messages[0].Content != expected {
		t.Errorf("content = %q, want %q", conv.Messages[0].Content, expected)
	}
}

// TestLoadDefault_Tool guards the tool-call round trip added for #1357: the
// connectivity test only exercises the request shape that actually breaks if it
// offers a tool, so the embedded task must define one.
func TestLoadDefault_Tool(t *testing.T) {
	conv, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if conv.Tool == nil {
		t.Fatal("expected the test task to define a tool")
	}
	if conv.Tool.Name == "" {
		t.Error("tool name must not be empty")
	}
	if conv.Tool.Result == "" {
		t.Error("tool must define the canned result sent back on the second turn")
	}
	if conv.Tool.Parameters == nil {
		t.Fatal("tool must define a JSON Schema parameters object")
	}
	if got := conv.Tool.Parameters["type"]; got != "object" {
		t.Errorf("tool parameters type = %v, want object", got)
	}
}
