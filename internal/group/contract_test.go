// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alibaba/open-code-review/internal/llm"
)

type scriptedLLM struct {
	responses []*llm.ChatResponse
	requests  []llm.ChatRequest
}

func (s *scriptedLLM) CompletionsWithCtx(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	s.requests = append(s.requests, req)
	if len(s.responses) == 0 {
		return &llm.ChatResponse{}, nil
	}
	resp := s.responses[0]
	s.responses = s.responses[1:]
	return resp, nil
}

func toolResponse(id, name, args string) *llm.ChatResponse {
	return &llm.ChatResponse{
		Choices: []llm.Choice{{
			Message: llm.ResponseMessage{
				ToolCalls: []llm.ToolCall{{
					ID:       id,
					Function: llm.FunctionCall{Name: name, Arguments: args},
				}},
			},
		}},
	}
}

func contractReq(dir string) ContractRequest {
	return ContractRequest{
		Workspace: dir,
		Name:      "onboarding",
		Members: []PinnedMember{
			{ID: "subs", Checkout: "subs"},
			{ID: "telco", Checkout: "telco"},
		},
	}
}

func emptySubmission() string {
	raw, _ := json.Marshal(Submission{ReviewedMemberIDs: []string{"subs", "telco"}})
	return string(raw)
}

func TestContractLLM_ReadsThenSubmits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "group_context.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	req := contractReq(dir)
	client := &scriptedLLM{responses: []*llm.ChatResponse{
		toolResponse("1", "read_group_file", `{"path":"group_context.json"}`),
		toolResponse("2", "submit_group_review", emptySubmission()),
	}}
	sub, err := (ContractLLM{Client: client}).Review(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.ReviewedMemberIDs) != 2 {
		t.Fatalf("submission = %+v", sub)
	}
	if len(client.requests) != 2 {
		t.Fatalf("requests = %d", len(client.requests))
	}
	joined := messageText(client.requests[1])
	if !strings.Contains(joined, "1|{}") {
		t.Fatalf("tool result missing file contents: %s", joined)
	}
}

func TestContractLLM_CorrectsInvalidSubmission(t *testing.T) {
	req := contractReq(t.TempDir())
	client := &scriptedLLM{responses: []*llm.ChatResponse{
		toolResponse("1", "submit_group_review", `{"reviewed_member_ids":["subs"]}`),
		toolResponse("2", "submit_group_review", emptySubmission()),
	}}
	if _, err := (ContractLLM{Client: client}).Review(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 2 {
		t.Fatalf("requests = %d", len(client.requests))
	}
}

func TestContractLLM_StopsAfterCorrections(t *testing.T) {
	req := contractReq(t.TempDir())
	bad := toolResponse("1", "submit_group_review", `{"reviewed_member_ids":[]}`)
	client := &scriptedLLM{responses: []*llm.ChatResponse{bad, bad, bad, bad}}
	_, err := (ContractLLM{Client: client}).Review(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "contract review failed") {
		t.Fatalf("error = %v", err)
	}
}

func TestContractLLM_EscapeIsAToolError(t *testing.T) {
	req := contractReq(t.TempDir())
	client := &scriptedLLM{responses: []*llm.ChatResponse{
		toolResponse("1", "read_group_file", `{"path":"../secret"}`),
		toolResponse("2", "submit_group_review", emptySubmission()),
	}}
	if _, err := (ContractLLM{Client: client}).Review(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(messageText(client.requests[1]), "escapes") {
		t.Fatalf("messages = %s", messageText(client.requests[1]))
	}
}

func messageText(req llm.ChatRequest) string {
	var b strings.Builder
	for _, msg := range req.Messages {
		b.WriteString(msg.ExtractText())
		b.WriteByte('\n')
	}
	return b.String()
}
