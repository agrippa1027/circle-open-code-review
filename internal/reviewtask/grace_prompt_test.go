// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package reviewtask

import (
	"testing"

	"github.com/alibaba/open-code-review/internal/config/template"
)

func TestGraceMessagesComeFromTemplate(t *testing.T) {
	want := "Your review budget is exhausted. This is your FINAL round. You may ONLY:\n" +
		"- Call code_comment to submit any findings you have identified but not yet reported.\n" +
		"- Call task_done if you have nothing more to report.\n" +
		"No other tools are available. Do not attempt further analysis."
	fallback := graceMessages(template.Template{})
	if len(fallback) != 1 || fallback[0].ExtractText() != want {
		t.Fatalf("fallback = %#v", fallback)
	}
	custom := graceMessages(template.Template{FinalRound: &template.LlmConversation{
		Messages: []template.ChatMessage{{Role: "user", Content: "custom final"}},
	}})
	if len(custom) != 1 || custom[0].ExtractText() != "custom final" {
		t.Fatalf("custom = %#v", custom)
	}
	review, err := template.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	loaded := graceMessages(*review)
	if len(loaded) != 1 || loaded[0].ExtractText() != want {
		t.Fatalf("loaded review final round = %#v", loaded)
	}
}
