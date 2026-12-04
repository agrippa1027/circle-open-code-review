// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package intent

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed system_prompt.md
var systemPrompt string

const submitIntentToolName = "submit_intent"

// rawIntent mirrors the tool schema. The decoder uses DisallowUnknownFields, so
// a model that invents a field fails the parse instead of smuggling a value in.
type rawIntent struct {
	Action   string     `json:"action"`
	Review   *rawReview `json:"review"`
	Scan     *rawScan   `json:"scan"`
	Extra    []string   `json:"extra"`
	Question string     `json:"question"`
	Missing  []string   `json:"missing"`
	Reason   string     `json:"reason"`
	Hint     string     `json:"hint"`
}

type rawReview struct {
	Type   string `json:"type"`
	From   string `json:"from"`
	To     string `json:"to"`
	Commit string `json:"commit"`
}

type rawScan struct {
	Paths []string `json:"paths"`
}

const submitIntentDescription = "Submit exactly one parsed code-review request for the OpenCodeReview CLI."

// submitIntentParameters is the JSON Schema the model must satisfy. Adapter-owned
// fields (binary path, output format, audience, color, repo, rule, model, and
// provider) are absent by construction, which is the first line of defense.
const submitIntentParameters = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "enum": ["review", "scan", "clarify", "reject"],
      "description": "review or scan to request work; clarify when a value is missing; reject when the request is out of scope."
    },
    "review": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "type": {
          "type": "string",
          "enum": ["workspace", "range", "commit"],
          "description": "workspace reviews current changes; range compares two refs; commit reviews one commit."
        },
        "from": {"type": "string", "description": "Base ref for range."},
        "to": {"type": "string", "description": "Head ref for range."},
        "commit": {"type": "string", "description": "Single commit SHA or Git ref. Use HEAD for the latest/most recent commit of the current checkout; HEAD~1 for the commit before it. Preserve an explicitly named ref."}
      },
      "required": ["type"]
    },
    "scan": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "paths": {
          "type": "array",
          "items": {"type": "string"},
          "description": "Relative paths to scan. Omit or leave empty to scan the whole root."
        }
      }
    },
    "extra": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Optional review/scan flags. review: --effort, --no-filter, --background, --background-file. scan: --batch, --no-plan, --no-dedup, --no-summary, --background. Do not invent flags."
    },
    "question": {"type": "string", "description": "Required for clarify. Write in the language of the current user request, unless the user explicitly requests another response language."},
    "missing": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Slot names still missing, for clarify."
    },
    "reason": {"type": "string", "description": "Required for reject. Write in the language of the current user request, unless the user explicitly requests another response language."},
    "hint": {"type": "string", "description": "Actionable next step, for reject. Use the same response language as reason; preserve literal CLI commands and flags."}
  },
  "required": ["action"]
}
`

// SubmitIntentTool returns the tool definition sent to the parsing model.
func SubmitIntentTool() ToolSchema {
	return ToolSchema{
		Name:        submitIntentToolName,
		Description: submitIntentDescription,
		Parameters:  []byte(submitIntentParameters),
	}
}

func buildUserPrompt(text string, st *State) string {
	var b strings.Builder
	b.WriteString("User request:\n")
	b.WriteString(text)
	if st != nil {
		if pend := st.Pending(); pend != nil {
			if encoded, err := json.Marshal(pend); err == nil {
				b.WriteString("\n\nUnfinished request from the previous turn. These slots are already known:\n")
				b.Write(encoded)
				b.WriteString("\nMerge the new request into these slots and submit the completed intent.")
			}
		}
	}
	return b.String()
}
