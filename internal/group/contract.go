// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alibaba/open-code-review/internal/llm"
)

const (
	contractRounds      = 16
	contractCorrections = 2
	maxReadBytes        = 256 * 1024
	maxReadLines        = 400
)

// ContractLLM is the contract task. Its tools can read the group workspace
// and nothing else. It is not the review agent.
type ContractLLM struct {
	Client    llm.LLMClient
	Model     string
	MaxTokens int
}

func (c ContractLLM) Review(ctx context.Context, req ContractRequest) (Submission, error) {
	if c.Client == nil {
		return Submission{}, fmt.Errorf("no LLM client")
	}
	if req.Workspace == "" {
		return Submission{}, fmt.Errorf("contract review has no workspace")
	}
	tools := []llm.ToolDef{readTool(), submitTool()}
	messages := []llm.Message{
		llm.NewTextMessage("system", contractSystem()),
		llm.NewTextMessage("user", contractPrompt()),
	}
	var (
		invalid   int
		lastError string
	)
	for round := 0; round < contractRounds; round++ {
		resp, err := c.Client.CompletionsWithCtx(ctx, llm.ChatRequest{
			Model:     c.Model,
			Messages:  messages,
			Tools:     tools,
			MaxTokens: c.MaxTokens,
		})
		if err != nil {
			return Submission{}, err
		}
		if resp == nil {
			return Submission{}, fmt.Errorf("empty contract response")
		}
		calls := resp.ToolCalls()
		for i := range calls {
			if calls[i].ID == "" {
				calls[i].ID = fmt.Sprintf("contract-%d-%d", round, i)
			}
		}
		messages = append(messages, llm.NewToolCallMessage(resp.Content(), calls, resp.Native(), resp.ReasoningContent()))
		if len(calls) == 0 {
			messages = append(messages, llm.NewTextMessage("user", "Call read_group_file or submit_group_review. Do not answer in prose."))
			continue
		}
		for _, call := range calls {
			body, done, err := c.dispatch(req, call)
			if err != nil && done {
				return Submission{}, err
			}
			if done && err == nil {
				return *acceptedFrom(body), nil
			}
			if call.Function.Name == "submit_group_review" && err != nil {
				invalid++
				lastError = err.Error()
				body = err.Error()
				if invalid > contractCorrections {
					return Submission{}, fmt.Errorf("%w: %s", ErrContract, lastError)
				}
			}
			messages = append(messages, llm.NewToolResultMessage(call.ID, body))
		}
	}
	if lastError != "" {
		return Submission{}, fmt.Errorf("%w: %s", ErrContract, lastError)
	}
	return Submission{}, fmt.Errorf("%w: no submit_group_review call", ErrContract)
}

func (c ContractLLM) dispatch(req ContractRequest, call llm.ToolCall) (string, bool, error) {
	switch call.Function.Name {
	case "read_group_file":
		body, err := readCall(req.Workspace, call.Function.Arguments)
		if err != nil {
			return err.Error(), false, nil
		}
		return body, false, nil
	case "submit_group_review":
		sub, err := parseSubmission(call.Function.Arguments)
		if err != nil {
			return "", false, err
		}
		if err := Validate(req.Members, req.Findings, sub); err != nil {
			return "", false, err
		}
		raw, err := json.Marshal(sub)
		if err != nil {
			return "", true, err
		}
		return string(raw), true, nil
	default:
		return fmt.Sprintf("unknown tool %s", call.Function.Name), false, nil
	}
}

func acceptedFrom(raw string) *Submission {
	var sub Submission
	_ = json.Unmarshal([]byte(raw), &sub)
	return &sub
}

func parseSubmission(raw string) (Submission, error) {
	var sub Submission
	if err := json.Unmarshal([]byte(raw), &sub); err != nil {
		return Submission{}, fmt.Errorf("submit_group_review arguments are not the submission object: %w", err)
	}
	return sub, nil
}

func readCall(root, raw string) (string, error) {
	var args struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return "", fmt.Errorf("read_group_file arguments: %w", err)
	}
	return readWorkspaceFile(root, args.Path, args.StartLine, args.EndLine)
}

func readWorkspaceFile(root, rel string, start, end int) (string, error) {
	rel, err := safeRel(rel)
	if err != nil {
		return "", err
	}
	rootAbs, err := canonicalDir(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(rootAbs, filepath.FromSlash(rel))
	if !within(rootAbs, target) {
		return "", fmt.Errorf("path escapes the group workspace")
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		if !within(rootAbs, resolved) {
			return "", fmt.Errorf("path escapes the group workspace")
		}
		target = resolved
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	if len(data) > maxReadBytes {
		data = data[:maxReadBytes]
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	if start <= 0 {
		start = 1
	}
	if end <= 0 || end > len(lines) {
		end = len(lines)
	}
	if end < start {
		return "", fmt.Errorf("end_line precedes start_line")
	}
	if end-start+1 > maxReadLines {
		end = start + maxReadLines - 1
	}
	var b strings.Builder
	for n := start; n <= end && n <= len(lines); n++ {
		fmt.Fprintf(&b, "%d|%s\n", n, lines[n-1])
	}
	if len(data) == maxReadBytes || end < len(lines) {
		b.WriteString("\n[truncated]\n")
	}
	return b.String(), nil
}

func readTool() llm.ToolDef {
	return llm.ToolDef{
		Type: "function",
		Function: llm.FunctionDef{
			Name:        "read_group_file",
			Description: "Read a file inside the group workspace. Path is relative to the workspace root.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":       map[string]any{"type": "string"},
					"start_line": map[string]any{"type": "integer"},
					"end_line":   map[string]any{"type": "integer"},
				},
				"required": []string{"path"},
			},
		},
	}
}

func submitTool() llm.ToolDef {
	return llm.ToolDef{
		Type: "function",
		Function: llm.FunctionDef{
			Name:        "submit_group_review",
			Description: "Submit the contract review. Arguments are the submission object itself.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reviewed_member_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"findings":            map[string]any{"type": "array"},
					"reconciliation":      map[string]any{"type": "array"},
				},
				"required": []string{"reviewed_member_ids", "findings", "reconciliation"},
			},
		},
	}
}
