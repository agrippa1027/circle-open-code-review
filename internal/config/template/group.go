// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package template

import (
	"encoding/json"
	"fmt"
	"strings"
)

// GroupTemplate is the prompt set for a pinned multi-repository review.
// Member text is filled by the group package. Contract text is sent as-is.
type GroupTemplate struct {
	MemberBackground string
	MemberFeature    string
	ContractSystem   string
	ContractUser     string
	EmptyResponse    string
}

type groupManifest struct {
	MemberBackground manifestConversation `json:"MEMBER_BACKGROUND"`
	MemberFeature    manifestConversation `json:"MEMBER_FEATURE"`
	ContractTask     manifestConversation `json:"CONTRACT_TASK"`
	EmptyResponse    manifestConversation `json:"EMPTY_RESPONSE"`
}

// LoadGroupDefault parses the embedded group_template.json and resolves prompt files.
func LoadGroupDefault() (*GroupTemplate, error) {
	data, err := templateFS.ReadFile("group_template.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded group_template.json: %w", err)
	}
	return loadGroup(data)
}

func loadGroup(data []byte) (*GroupTemplate, error) {
	var manifest groupManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("unmarshal group template manifest: %w", err)
	}
	background, err := resolveConversation(manifest.MemberBackground)
	if err != nil {
		return nil, fmt.Errorf("MEMBER_BACKGROUND: %w", err)
	}
	feature, err := resolveConversation(manifest.MemberFeature)
	if err != nil {
		return nil, fmt.Errorf("MEMBER_FEATURE: %w", err)
	}
	contract, err := resolveConversation(manifest.ContractTask)
	if err != nil {
		return nil, fmt.Errorf("CONTRACT_TASK: %w", err)
	}
	empty, err := resolveConversation(manifest.EmptyResponse)
	if err != nil {
		return nil, fmt.Errorf("EMPTY_RESPONSE: %w", err)
	}
	tpl := &GroupTemplate{}
	if tpl.MemberBackground, err = oneMessage(background, "MEMBER_BACKGROUND"); err != nil {
		return nil, err
	}
	if tpl.MemberFeature, err = oneMessage(feature, "MEMBER_FEATURE"); err != nil {
		return nil, err
	}
	if len(contract.Tools) != 0 || len(contract.ToolReferences) != 0 {
		return nil, fmt.Errorf("CONTRACT_TASK does not bind tools")
	}
	if len(contract.Messages) != 2 || contract.Messages[0].Role != "system" || contract.Messages[1].Role != "user" {
		return nil, fmt.Errorf("CONTRACT_TASK must be a system message and a user message")
	}
	tpl.ContractSystem = contract.Messages[0].Content
	tpl.ContractUser = contract.Messages[1].Content
	if tpl.EmptyResponse, err = oneMessage(empty, "EMPTY_RESPONSE"); err != nil {
		return nil, err
	}
	if err := tpl.Validate(); err != nil {
		return nil, err
	}
	return tpl, nil
}

func oneMessage(conv LlmConversation, name string) (string, error) {
	if len(conv.Messages) != 1 || strings.TrimSpace(conv.Messages[0].Content) == "" {
		return "", fmt.Errorf("%s must be one non-empty message", name)
	}
	if len(conv.Tools) != 0 || len(conv.ToolReferences) != 0 {
		return "", fmt.Errorf("%s does not bind tools", name)
	}
	return conv.Messages[0].Content, nil
}

// Validate checks that member prompts still expose the placeholders the
// group package fills, and that the contract prompts were not emptied.
func (t *GroupTemplate) Validate() error {
	if t == nil {
		return fmt.Errorf("group template is nil")
	}
	if err := requirePlaceholders("MEMBER_BACKGROUND", t.MemberBackground, "group_name", "member_id"); err != nil {
		return err
	}
	if err := requirePlaceholders("MEMBER_FEATURE", t.MemberFeature, "feature"); err != nil {
		return err
	}
	if strings.TrimSpace(t.ContractSystem) == "" || strings.TrimSpace(t.ContractUser) == "" || strings.TrimSpace(t.EmptyResponse) == "" {
		return fmt.Errorf("group contract prompts must not be empty")
	}
	return nil
}

func requirePlaceholders(name, content string, keys ...string) error {
	for _, key := range keys {
		token := "{{" + key + "}}"
		if !strings.Contains(content, token) {
			return fmt.Errorf("%s missing %s", name, token)
		}
	}
	return nil
}
