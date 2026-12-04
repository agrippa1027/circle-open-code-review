// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

// Package testconnection loads the LLM test connection task configuration.
package testconnection

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

// LlmConversation represents a single conversation preset for testing.
type LlmConversation struct {
	Timeout  int           `json:"timeout"`
	Messages []ChatMessage `json:"messages"`
	// Tool is offered to the model so the test exercises a tool-call round
	// trip. A single request cannot detect providers that reject the turn
	// after a tool call, which is how #1357 passed the test but failed every
	// review.
	Tool *ToolSpec `json:"tool,omitempty"`
}

// ToolSpec is the throwaway tool offered during the connectivity test, together
// with the canned result sent back as the second turn.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Result      string         `json:"result"`
}

// ChatMessage represents a single message in a conversation.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

//go:embed task.json prompts/*
var taskFS embed.FS

type promptMessage struct {
	Role       string `json:"role"`
	PromptFile string `json:"prompt_file"`
}

type taskManifest struct {
	TestTask struct {
		Timeout  int             `json:"timeout"`
		Messages []promptMessage `json:"messages"`
		Tool     *ToolSpec       `json:"tool,omitempty"`
	} `json:"TEST_TASK"`
}

// LoadDefault parses the embedded task.json and resolves its prompt files.
func LoadDefault() (*LlmConversation, error) {
	data, err := taskFS.ReadFile("task.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded task.json: %w", err)
	}
	return loadConversation(data)
}

func loadConversation(data []byte) (*LlmConversation, error) {
	var manifest taskManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("unmarshal test task config: %w", err)
	}
	conv := &LlmConversation{
		Timeout:  manifest.TestTask.Timeout,
		Tool:     manifest.TestTask.Tool,
		Messages: make([]ChatMessage, len(manifest.TestTask.Messages)),
	}
	for i, message := range manifest.TestTask.Messages {
		body, err := taskFS.ReadFile("prompts/" + message.PromptFile)
		if err != nil {
			return nil, fmt.Errorf("read prompt file %q: %w", message.PromptFile, err)
		}
		conv.Messages[i] = ChatMessage{
			Role:    message.Role,
			Content: strings.TrimRight(string(body), "\r\n"),
		}
	}
	return conv, nil
}

func resolveLang(lang string) string {
	if lang == "" {
		return "English"
	}
	return lang
}

// ApplyLanguage injects a language directive into all system-role messages of this conversation.
func (c *LlmConversation) ApplyLanguage(lang string) {
	instruction := "\n\nAlways respond in " + resolveLang(lang) + "."
	for i := range c.Messages {
		if c.Messages[i].Role == "system" {
			c.Messages[i].Content += instruction
		}
	}
}
