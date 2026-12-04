// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alibaba/open-code-review/internal/llm"
)

func TestFormatResultAndRunError(t *testing.T) {
	text := FormatResult(&Result{
		ID:   "id",
		Name: "onboarding",
		Findings: []Finding{{
			FindingID:        "f1",
			FindingType:      "cross_member",
			Severity:         "high",
			MemberID:         "subs",
			RelatedMemberIDs: []string{"telco"},
			Path:             "api.go",
			StartLine:        4,
			Content:          "field mismatch\nsecond line",
		}},
	})
	if !strings.Contains(text, "cross_member high f1") || !strings.Contains(text, "api.go:4") {
		t.Fatalf("text = %s", text)
	}
	if FormatResult(nil) != "" || FormatPreview(nil) != "" {
		t.Fatal("nil format should be empty")
	}
	if (&RunError{}).Error() == "" {
		t.Fatal("empty run error")
	}
	err := &RunError{ID: "id", Err: ErrStale}
	if !errors.Is(err, ErrStale) || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("run error = %v", err)
	}
}

func TestLoadManifest_BadJSONAndNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "group.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("bad json accepted")
	}
	repo := newRepo(t)
	path = writeManifest(t, t.TempDir(), Manifest{
		Name: "bad\nname",
		Members: []Member{
			{ID: "a", Repo: repo, Commit: "HEAD"},
			{ID: "b", Repo: repo, Commit: "HEAD"},
		},
	})
	if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("error = %v", err)
	}
}

func TestPin_RootCommitAndDeletedFile(t *testing.T) {
	repo := newRepo(t)
	other := newRepo(t)
	commitFile(t, other, "feature", "gone.txt", "bye\n")
	runGit(t, other, "checkout", "feature")
	if err := os.Remove(filepath.Join(other, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", "gone.txt")
	runGit(t, other, "commit", "-m", "delete")
	runGit(t, other, "checkout", "main")

	path := writeManifest(t, t.TempDir(), Manifest{
		Name: "g",
		Members: []Member{
			{ID: "root", Repo: repo, Commit: "HEAD"},
			{ID: "gone", Repo: other, Commit: "feature"},
		},
	})
	preview, err := LoadPreview(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Members[0].BaseIsEmpty || len(preview.Members[0].Files) == 0 {
		t.Fatalf("root pin = %+v", preview.Members[0])
	}
	found := false
	for _, file := range preview.Members[1].Files {
		if file.Path == "gone.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("deleted file missing: %+v", preview.Members[1].Files)
	}
}

func TestRun_SameRepoWorktreesAndDefaultStateDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OCR_HOME", home)
	repo := newRepo(t)
	commitFile(t, repo, "feature-a", "a.go", "package a\nfunc A() {}\n")
	commitFile(t, repo, "feature-b", "b.go", "package b\nfunc B() {}\n")
	path := writeManifest(t, t.TempDir(), Manifest{
		Name: "g",
		Members: []Member{
			{ID: "a", Repo: repo, From: "main", To: "feature-a"},
			{ID: "b", Repo: repo, From: "main", To: "feature-b"},
		},
	})
	result, err := Run(context.Background(), Options{
		ManifestPath: path,
		Members:      &fakeMembers{},
		Contract:     &fakeContract{sub: Submission{ReviewedMemberIDs: []string{"a", "b"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "groups", result.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{
		ManifestPath: path,
		ResumeID:     "not-a-uuid",
		Members:      &fakeMembers{},
		Contract:     &fakeContract{},
	}); err == nil {
		t.Fatal("invalid resume id accepted")
	}
}

func TestContractLLM_Edges(t *testing.T) {
	if _, err := (ContractLLM{}).Review(context.Background(), ContractRequest{}); err == nil {
		t.Fatal("nil client accepted")
	}
	dir := t.TempDir()
	req := contractReq(dir)
	client := &scriptedLLM{responses: []*llm.ChatResponse{
		{},
		toolResponse("1", "unknown", `{}`),
		toolResponse("2", "submit_group_review", emptySubmission()),
	}}
	if _, err := (ContractLLM{Client: client}).Review(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := parseSubmission("{"); err == nil {
		t.Fatal("bad submission accepted")
	}
}

func TestValidate_PreservedMemberFinding(t *testing.T) {
	members, findings := twoMembers()
	sub := Submission{
		ReviewedMemberIDs: []string{"subs", "telco"},
		Findings: []Finding{{
			FindingID:        "f0",
			FindingType:      "member",
			MemberID:         "subs",
			Content:          "nil check stays local",
			Severity:         "low",
			Category:         "bug",
			Confidence:       0.8,
			FailureScenario:  "nil plan id panics",
			SourceFindingIDs: []string{"subs:0"},
			Evidence: []Evidence{{
				MemberID: "subs", Checkout: "subs", Excerpt: "if plan == nil", Role: "other",
			}},
		}},
		Reconciliation: []Reconciliation{{
			MemberFindingID: "subs:0",
			Action:          "preserved",
			FindingID:       "f0",
			Reason:          "Local defect.",
		}},
	}
	if err := Validate(members, findings, sub); err != nil {
		t.Fatal(err)
	}
	sub.Findings[0].Evidence[0].Role = "nope"
	if err := Validate(members, findings, sub); err == nil {
		t.Fatal("bad role accepted")
	}
}

func TestSafeRel(t *testing.T) {
	for _, path := range []string{"", ".", "/etc/passwd", `a\b`, "a/../b", "a//b"} {
		if _, err := safeRel(path); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
}
