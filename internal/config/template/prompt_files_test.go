// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package template

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// promptHashes lock the extracted wording. Update a hash only when the
// corresponding prompt file changes on purpose.
func TestScanPromptsMatchExtractedFiles(t *testing.T) {
	tpl, err := LoadScanDefault()
	if err != nil {
		t.Fatalf("LoadScanDefault: %v", err)
	}
	if tpl.FinalRound == nil || len(tpl.FinalRound.Messages) != 1 {
		t.Fatal("scan template must load FINAL_ROUND")
	}
	want := map[string]string{
		"MAIN_TASK system":               "63a1ab511c8ca48db412b226cdf315014e0bd0abfc3a02ddc5672c3f663bbf4e",
		"MAIN_TASK user":                 "a1083f17863603bd159a2d988b2cd0a1fb0fe9bf4951b1b7bbf03f734c92a841",
		"PLAN_TASK system":               "0fd59f2c08ef824d763d629b8db12ccc09db3404a086853d6346529616a2f83a",
		"PLAN_TASK user":                 "ec1a7b0b31db60e92faec9f1f26184b1f6aeb88f1d29183709b677f2ef4e7985",
		"DEDUP_TASK system":              "f527eef5408aecb5a7fd3702d4a5fe0d00fff608ca8dc98a3a34289da892a3ba",
		"DEDUP_TASK user":                "620e5c97383268481426805f4c423348eed2918233130f858785f5bc72c1a961",
		"PROJECT_SUMMARY_TASK system":    "99a0a90cb1e9d0625460dd91c3b1bbad6847b4fe081bf50af96488904cca528b",
		"PROJECT_SUMMARY_TASK user":      "e40a4367c68be343a1a93f03e2893a7f0dbc8a842e712caf828cc38851dcd640",
		"MEMORY_COMPRESSION_TASK system": "e2221f4178f360ca9810beca4916c14d9ea88899d03e03d19c32d3f241568ac8",
		"MEMORY_COMPRESSION_TASK user":   "8aab288e66f8ef68d1788d487b05eea658b04091e83617a5f5709d7187d71120",
		"RE_LOCATION_TASK system":        "00ef3f74a24cf0457df8a1a7e5d5b9b482b69c569c575e028ba64c95dfdd8b3f",
		"RE_LOCATION_TASK user":          "38f428c7ee178e1740bef90632c460b3a7bd27cac407fef347cb5c8a6e6fa96a",
	}
	got := map[string]string{
		"MAIN_TASK system":               hashText(tpl.MainTask.Messages[0].Content),
		"MAIN_TASK user":                 hashText(tpl.MainTask.Messages[1].Content),
		"PLAN_TASK system":               hashText(tpl.PlanTask.Messages[0].Content),
		"PLAN_TASK user":                 hashText(tpl.PlanTask.Messages[1].Content),
		"DEDUP_TASK system":              hashText(tpl.DedupTask.Messages[0].Content),
		"DEDUP_TASK user":                hashText(tpl.DedupTask.Messages[1].Content),
		"PROJECT_SUMMARY_TASK system":    hashText(tpl.ProjectSummaryTask.Messages[0].Content),
		"PROJECT_SUMMARY_TASK user":      hashText(tpl.ProjectSummaryTask.Messages[1].Content),
		"MEMORY_COMPRESSION_TASK system": hashText(tpl.MemoryCompressionTask.Messages[0].Content),
		"MEMORY_COMPRESSION_TASK user":   hashText(tpl.MemoryCompressionTask.Messages[1].Content),
		"RE_LOCATION_TASK system":        hashText(tpl.ReLocationTask.Messages[0].Content),
		"RE_LOCATION_TASK user":          hashText(tpl.ReLocationTask.Messages[1].Content),
	}
	for name, sum := range want {
		if got[name] != sum {
			t.Errorf("%s hash = %s, want %s", name, got[name], sum)
		}
	}
	user := tpl.MainTask.Messages[1].Content
	for _, placeholder := range []string{"{{current_file_path}}", "{{file_content}}", "{{system_rule}}", "{{plan_guidance}}"} {
		if !strings.Contains(user, placeholder) {
			t.Errorf("scan main user prompt missing %s", placeholder)
		}
	}
	if !strings.Contains(tpl.DedupTask.Messages[1].Content, "{{batch_comments}}") {
		t.Error("scan dedup user prompt missing {{batch_comments}}")
	}
	if !strings.Contains(tpl.ReLocationTask.Messages[1].Content, "{diff}") {
		t.Error("scan relocation user prompt missing {diff}")
	}
}

func TestFinalRoundPromptIsShared(t *testing.T) {
	review, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	scan, err := LoadScanDefault()
	if err != nil {
		t.Fatal(err)
	}
	want := "Your review budget is exhausted. This is your FINAL round. You may ONLY:\n" +
		"- Call code_comment to submit any findings you have identified but not yet reported.\n" +
		"- Call task_done if you have nothing more to report.\n" +
		"No other tools are available. Do not attempt further analysis."
	if review.FinalRound.Messages[0].Content != want {
		t.Fatalf("review final round = %q", review.FinalRound.Messages[0].Content)
	}
	if scan.FinalRound.Messages[0].Content != want {
		t.Fatalf("scan final round = %q", scan.FinalRound.Messages[0].Content)
	}
}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
