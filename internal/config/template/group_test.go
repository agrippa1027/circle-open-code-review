// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package template

import (
	"strings"
	"testing"
)

func TestLoadGroupDefault(t *testing.T) {
	tpl, err := LoadGroupDefault()
	if err != nil {
		t.Fatalf("LoadGroupDefault: %v", err)
	}
	if err := tpl.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"{{group_name}}", "{{member_id}}", "contract task"} {
		if !strings.Contains(tpl.MemberBackground, want) {
			t.Errorf("member background missing %q", want)
		}
	}
	if strings.Contains(tpl.MemberBackground, "checkout") {
		t.Fatalf("member background names a checkout: %s", tpl.MemberBackground)
	}
	if !strings.Contains(tpl.MemberFeature, "{{feature}}") || !strings.Contains(tpl.MemberFeature, "<context>") {
		t.Fatalf("feature block = %q", tpl.MemberFeature)
	}
	for _, want := range []string{"Do not edit files", "submit_group_review", "atomic_rollout", "producer/consumer matrix"} {
		combined := tpl.ContractSystem + "\n" + tpl.ContractUser
		if !strings.Contains(combined, want) {
			t.Errorf("contract prompts missing %q", want)
		}
	}
	if tpl.EmptyResponse != "Call submit_group_review now. member_id must be copied from the staged member ids. Do not answer in prose." {
		t.Fatalf("empty response = %q", tpl.EmptyResponse)
	}
}

func TestGroupTemplateValidate(t *testing.T) {
	valid := &GroupTemplate{
		MemberBackground: "member {{member_id}} of group {{group_name}}",
		MemberFeature:    "<context>\n{{feature}}\n</context>",
		ContractSystem:   "system",
		ContractUser:     "user",
		EmptyResponse:    "empty",
	}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (*GroupTemplate)(nil).Validate(); err == nil {
		t.Fatal("nil template accepted")
	}
	missing := *valid
	missing.MemberBackground = "no placeholders"
	if err := missing.Validate(); err == nil || !strings.Contains(err.Error(), "{{group_name}}") {
		t.Fatalf("err = %v", err)
	}
	missing = *valid
	missing.MemberFeature = "no feature slot"
	if err := missing.Validate(); err == nil || !strings.Contains(err.Error(), "{{feature}}") {
		t.Fatalf("err = %v", err)
	}
	missing = *valid
	missing.ContractUser = " "
	if err := missing.Validate(); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("err = %v", err)
	}
}

func TestOneMessageRejectsIncompleteConversations(t *testing.T) {
	if _, err := oneMessage(LlmConversation{}, "MEMBER_BACKGROUND"); err == nil || !strings.Contains(err.Error(), "one non-empty") {
		t.Fatalf("empty err = %v", err)
	}
	if _, err := oneMessage(LlmConversation{
		Messages: []ChatMessage{{Role: "user", Content: "x"}},
		Tools:    []string{"file_read"},
	}, "MEMBER_BACKGROUND"); err == nil || !strings.Contains(err.Error(), "does not bind tools") {
		t.Fatalf("tools err = %v", err)
	}
	if _, err := oneMessage(LlmConversation{
		Messages:       []ChatMessage{{Role: "user", Content: "x"}},
		ToolReferences: []string{"file_read"},
	}, "MEMBER_FEATURE"); err == nil || !strings.Contains(err.Error(), "does not bind tools") {
		t.Fatalf("references err = %v", err)
	}
}

func TestLoadGroupRejectsBrokenManifests(t *testing.T) {
	if _, err := loadGroup([]byte("{")); err == nil || !strings.Contains(err.Error(), "unmarshal group template") {
		t.Fatalf("json err = %v", err)
	}
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "missing prompt file",
			raw:  `{"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"missing.md"}]}}`,
			want: "MEMBER_BACKGROUND",
		},
		{
			name: "missing feature file",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_member_background.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"missing.md"}]}
			}`,
			want: "MEMBER_FEATURE",
		},
		{
			name: "missing contract file",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_member_background.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"group_member_feature.md"}]},
				"CONTRACT_TASK":{"messages":[{"role":"system","prompt_file":"missing.md"}]}
			}`,
			want: "CONTRACT_TASK",
		},
		{
			name: "contract tools",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_member_background.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"group_member_feature.md"}]},
				"CONTRACT_TASK":{"tools":["file_read"],"messages":[
					{"role":"system","prompt_file":"group_contract_system.md"},
					{"role":"user","prompt_file":"group_contract_user.md"}
				]},
				"EMPTY_RESPONSE":{"messages":[{"role":"user","prompt_file":"group_contract_empty.md"}]}
			}`,
			want: "does not bind tools",
		},
		{
			name: "contract shape",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_member_background.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"group_member_feature.md"}]},
				"CONTRACT_TASK":{"messages":[{"role":"user","prompt_file":"group_contract_user.md"}]},
				"EMPTY_RESPONSE":{"messages":[{"role":"user","prompt_file":"group_contract_empty.md"}]}
			}`,
			want: "system message and a user message",
		},
		{
			name: "background is not one message",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[
					{"role":"user","prompt_file":"group_contract_empty.md"},
					{"role":"user","prompt_file":"group_contract_empty.md"}
				]}
			}`,
			want: "one non-empty",
		},
		{
			name: "missing empty response",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_member_background.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"group_member_feature.md"}]},
				"CONTRACT_TASK":{"messages":[
					{"role":"system","prompt_file":"group_contract_system.md"},
					{"role":"user","prompt_file":"group_contract_user.md"}
				]},
				"EMPTY_RESPONSE":{"messages":[{"role":"user","prompt_file":"missing.md"}]}
			}`,
			want: "EMPTY_RESPONSE",
		},
		{
			name: "missing placeholder",
			raw: `{
				"MEMBER_BACKGROUND":{"messages":[{"role":"user","prompt_file":"group_contract_empty.md"}]},
				"MEMBER_FEATURE":{"messages":[{"role":"user","prompt_file":"group_member_feature.md"}]},
				"CONTRACT_TASK":{"messages":[
					{"role":"system","prompt_file":"group_contract_system.md"},
					{"role":"user","prompt_file":"group_contract_user.md"}
				]},
				"EMPTY_RESPONSE":{"messages":[{"role":"user","prompt_file":"group_contract_empty.md"}]}
			}`,
			want: "{{group_name}}",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadGroup([]byte(tc.raw))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadScanRejectsBrokenManifests(t *testing.T) {
	if _, err := loadScan([]byte("{")); err == nil || !strings.Contains(err.Error(), "unmarshal scan template") {
		t.Fatalf("json err = %v", err)
	}
	_, err := loadScan([]byte(`{"MAIN_TASK":{"messages":[{"role":"system","prompt_file":"missing.md"}]}}`))
	if err == nil || !strings.Contains(err.Error(), "MAIN_TASK") {
		t.Fatalf("err = %v", err)
	}
	_, err = loadScan([]byte(`{
		"MAIN_TASK":{"messages":[{"role":"system","prompt_file":"scan_main_task_system.md"}]},
		"MEMORY_COMPRESSION_TASK":{"messages":[{"role":"user","prompt_file":"missing.md"}]}
	}`))
	if err == nil || !strings.Contains(err.Error(), "MEMORY_COMPRESSION_TASK") {
		t.Fatalf("err = %v", err)
	}
	_, err = loadScan([]byte(`{
		"MAIN_TASK":{"messages":[{"role":"system","prompt_file":"scan_main_task_system.md"}]},
		"PLAN_TASK":{"messages":[{"role":"user","prompt_file":"missing.md"}]},
		"MEMORY_COMPRESSION_TASK":{"messages":[{"role":"user","prompt_file":"scan_memory_compression_task_user.md"}]}
	}`))
	if err == nil || !strings.Contains(err.Error(), "PLAN_TASK") {
		t.Fatalf("err = %v", err)
	}
	tpl, err := loadScan([]byte(`{
		"MAIN_TASK":{"messages":[
			{"role":"system","prompt_file":"scan_main_task_system.md"},
			{"role":"user","prompt_file":"scan_main_task_user.md"}
		]},
		"MEMORY_COMPRESSION_TASK":{"messages":[{"role":"user","prompt_file":"scan_memory_compression_task_user.md"}]},
		"MAX_TOKENS": 10,
		"MAX_TOOL_REQUEST_TIMES": 1
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if tpl.PlanTask != nil || tpl.DedupTask != nil || tpl.ProjectSummaryTask != nil || tpl.ReLocationTask != nil || tpl.FinalRound != nil {
		t.Fatal("omitted optional scan tasks should stay nil")
	}
	if tpl.MaxTokens != 10 || len(tpl.MainTask.Messages) != 2 {
		t.Fatalf("partial scan template = %+v", tpl)
	}
}

func TestResolveConversationMissingPrompt(t *testing.T) {
	_, err := resolveConversation(manifestConversation{
		Messages: []manifestMessage{{Role: "user", PromptFile: "missing.md"}},
	})
	if err == nil || !strings.Contains(err.Error(), "missing.md") {
		t.Fatalf("err = %v", err)
	}
}
