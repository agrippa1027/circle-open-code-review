// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alibaba/open-code-review/internal/gitcmd"
	"github.com/alibaba/open-code-review/internal/model"
)

func TestPinAndPreview_SameRepoDistinctCheckouts(t *testing.T) {
	repo := newRepo(t)
	commitFile(t, repo, "feature-a", "a.go", "package a\nfunc A() {}\n")
	commitFile(t, repo, "feature-b", "a.go", "package a\nfunc B() {}\n")
	other := newRepo(t)
	commitFile(t, other, "feature", "client.go", "package client\nfunc Call() {}\n")

	dir := t.TempDir()
	path := writeManifest(t, dir, Manifest{
		Name:    "onboarding",
		Context: "Telco calls the new API.",
		Members: []Member{
			{ID: "subs-a", Repo: repo, From: "main", To: "feature-a"},
			{ID: "subs-b", Repo: repo, From: "main", To: "feature-b"},
			{ID: "telco", Repo: other, From: "main", To: "feature"},
		},
	})
	preview, err := LoadPreview(context.Background(), path, gitcmd.New(2))
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Members) != 3 {
		t.Fatalf("members = %d", len(preview.Members))
	}
	a := preview.Members[0]
	b := preview.Members[1]
	if a.HeadSHA == "" || a.HeadSHA == b.HeadSHA {
		t.Fatalf("heads not distinct: %s %s", a.HeadSHA, b.HeadSHA)
	}
	if a.Checkout == b.Checkout {
		t.Fatal("same-repo members share a checkout name")
	}
	if len(a.Files) != 1 || a.Files[0].Path != "a.go" || len(a.Files[0].AddedLines) == 0 {
		t.Fatalf("subs-a files = %+v", a.Files)
	}
	if b.Files[0].Path != "a.go" {
		t.Fatalf("subs-b path = %s", b.Files[0].Path)
	}
	text := FormatPreview(preview)
	if !strings.Contains(text, "member subs-a") || !strings.Contains(text, "a.go") {
		t.Fatalf("preview text:\n%s", text)
	}
}

func TestPin_CommitMatchesParent(t *testing.T) {
	repo := newRepo(t)
	commitFile(t, repo, "feature", "api.go", "package api\n")
	dir := t.TempDir()
	other := newRepo(t)
	path := writeManifest(t, dir, Manifest{
		Name: "g",
		Members: []Member{
			{ID: "changed", Repo: repo, Commit: "feature"},
			{ID: "other", Repo: other, From: "main", To: "main"},
		},
	})
	preview, err := LoadPreview(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := preview.Members[0]
	if changed.BaseIsEmpty || changed.BaseSHA == "" || changed.HeadSHA == "" {
		t.Fatalf("commit pin = %+v", changed)
	}
	if changed.BaseSHA == changed.HeadSHA {
		t.Fatal("commit pin collapsed base and head")
	}
	if len(changed.Files) != 1 || changed.Files[0].Path != "api.go" {
		t.Fatalf("files = %+v", changed.Files)
	}
}

func TestPin_MissingRef(t *testing.T) {
	repo := newRepo(t)
	other := newRepo(t)
	path := writeManifest(t, t.TempDir(), Manifest{
		Name: "g",
		Members: []Member{
			{ID: "a", Repo: repo, From: "main", To: "missing"},
			{ID: "b", Repo: other, Commit: "HEAD"},
		},
	})
	_, err := LoadPreview(context.Background(), path, nil)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("error = %v", err)
	}
}

type fakeMembers struct {
	calls    []MemberReviewRequest
	fail     string
	comments map[string][]model.LlmComment
}

func (f *fakeMembers) Review(_ context.Context, req MemberReviewRequest) (MemberReviewResult, error) {
	f.calls = append(f.calls, req)
	if req.Member.ID == f.fail {
		return MemberReviewResult{SessionID: "sess-" + req.Member.ID}, errors.New("review exploded")
	}
	return MemberReviewResult{SessionID: "sess-" + req.Member.ID, Comments: f.comments[req.Member.ID]}, nil
}

type fakeContract struct {
	calls int
	sub   Submission
	err   error
}

func (f *fakeContract) Review(_ context.Context, req ContractRequest) (Submission, error) {
	f.calls++
	if _, err := os.Stat(filepath.Join(req.Workspace, "group_context.json")); err != nil {
		return Submission{}, err
	}
	if _, err := os.Stat(filepath.Join(req.Workspace, req.Members[0].Checkout, ".diffs")); err != nil && len(req.Members[0].Files) > 0 {
		return Submission{}, err
	}
	if f.err != nil {
		return Submission{}, f.err
	}
	return f.sub, nil
}

func twoFeatureManifest(t *testing.T) (string, string, string) {
	t.Helper()
	subs := newRepo(t)
	commitFile(t, subs, "feature", "api.go", "package api\nfunc New() {}\n")
	telco := newRepo(t)
	commitFile(t, telco, "feature", "client.go", "package client\nfunc Call() {}\n")
	path := writeManifest(t, t.TempDir(), Manifest{
		Name:    "onboarding",
		Context: "Telco calls Subscription.",
		Members: []Member{
			{ID: "subs", Repo: subs, From: "main", To: "feature"},
			{ID: "telco", Repo: telco, From: "main", To: "feature"},
		},
	})
	return path, subs, telco
}

func TestRun_ReviewsThenContract(t *testing.T) {
	path, subs, _ := twoFeatureManifest(t)
	members := &fakeMembers{comments: map[string][]model.LlmComment{
		"subs": {{Path: "api.go", StartLine: 2, Content: "nil check", Severity: "low", Category: "bug"}},
	}}
	contract := &fakeContract{sub: Submission{
		ReviewedMemberIDs: []string{"subs", "telco"},
		Findings:          []Finding{},
		Reconciliation: []Reconciliation{{
			MemberFindingID: "subs:0",
			Action:          "rejected_invalid",
			Reason:          "Local nil check, not a contract issue.",
		}},
	}}
	result, err := Run(context.Background(), Options{
		ManifestPath: path,
		StateDir:     t.TempDir(),
		Git:          gitcmd.New(2),
		Members:      members,
		Contract:     contract,
	})
	if err != nil {
		t.Fatal(err)
	}
	if contract.calls != 1 || len(members.calls) != 2 {
		t.Fatalf("calls members=%d contract=%d", len(members.calls), contract.calls)
	}
	if strings.Contains(members.calls[0].Background, "checkout") || strings.Contains(members.calls[0].Background, telcoPath(members)) {
		t.Fatalf("background leaked sibling paths: %s", members.calls[0].Background)
	}
	if members.calls[0].Member.BaseSHA == "" || members.calls[0].Member.HeadSHA == "" {
		t.Fatal("member review was not given the pin")
	}
	if members.calls[0].Member.BaseSHA == "main" {
		t.Fatal("member review received a branch name instead of a pinned SHA")
	}
	if result.SchemaVersion != SchemaVersion || result.Members[0].SessionID == "" {
		t.Fatalf("result = %+v", result)
	}
	listed := worktrees(t, subs)
	for _, line := range listed {
		if strings.Contains(line, "ocr-group-") {
			t.Fatalf("worktree leaked: %s", line)
		}
	}
}

func telcoPath(members *fakeMembers) string {
	for _, call := range members.calls {
		if call.Member.ID == "telco" {
			return call.Member.Repo
		}
	}
	return "telco-repo"
}

func worktrees(t *testing.T, repo string) []string {
	t.Helper()
	cmd := exec.Command("git", "worktree", "list")
	cmd.Dir = repo
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git worktree list: %v\n%s", err, out)
	}
	return strings.Split(string(out), "\n")
}

func TestRun_MemberFailureSkipsContract(t *testing.T) {
	path, _, _ := twoFeatureManifest(t)
	members := &fakeMembers{fail: "telco"}
	contract := &fakeContract{}
	_, err := Run(context.Background(), Options{
		ManifestPath: path,
		StateDir:     t.TempDir(),
		Members:      members,
		Contract:     contract,
	})
	if !errors.Is(err, ErrMemberFailed) {
		t.Fatalf("error = %v", err)
	}
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.ID == "" {
		t.Fatalf("missing run id: %v", err)
	}
	if contract.calls != 0 {
		t.Fatalf("contract ran after member failure")
	}
	if len(members.calls) != 2 {
		t.Fatalf("calls = %d, want the failing member included and the other finished", len(members.calls))
	}
}

func TestRun_ResumeSkipsFinishedMember(t *testing.T) {
	path, _, _ := twoFeatureManifest(t)
	stateDir := t.TempDir()
	members := &fakeMembers{fail: "telco"}
	_, err := Run(context.Background(), Options{
		ManifestPath: path,
		StateDir:     stateDir,
		Members:      members,
		Contract:     &fakeContract{},
	})
	var runErr *RunError
	if !errors.As(err, &runErr) {
		t.Fatal(err)
	}
	members.fail = ""
	members.calls = nil
	contract := &fakeContract{sub: Submission{ReviewedMemberIDs: []string{"subs", "telco"}}}
	result, err := Run(context.Background(), Options{
		ManifestPath: path,
		ResumeID:     runErr.ID,
		StateDir:     stateDir,
		Members:      members,
		Contract:     contract,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(members.calls) != 1 || members.calls[0].Member.ID != "telco" {
		t.Fatalf("resume reviewed %+v", memberIDs(members.calls))
	}
	if members.calls[0].Member.ResumeSession != "sess-telco" {
		t.Fatalf("resume session = %q", members.calls[0].Member.ResumeSession)
	}
	if result.ID != runErr.ID {
		t.Fatalf("id = %s, want %s", result.ID, runErr.ID)
	}
}

func memberIDs(calls []MemberReviewRequest) []string {
	out := make([]string, len(calls))
	for i, call := range calls {
		out[i] = call.Member.ID
	}
	return out
}

func TestRun_StalePinRefuses(t *testing.T) {
	subs := newRepo(t)
	commitFile(t, subs, "feature", "api.go", "package api\n")
	telco := newRepo(t)
	commitFile(t, telco, "feature", "client.go", "package client\n")
	path := writeManifest(t, t.TempDir(), Manifest{
		Name: "g",
		Members: []Member{
			{ID: "subs", Repo: subs, From: "main", To: "feature"},
			{ID: "telco", Repo: telco, From: "main", To: "feature"},
		},
	})
	stateDir := t.TempDir()
	result, err := Run(context.Background(), Options{
		ManifestPath: path,
		StateDir:     stateDir,
		Members:      &fakeMembers{},
		Contract:     &fakeContract{sub: Submission{ReviewedMemberIDs: []string{"subs", "telco"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, subs, "feature", "api.go", "package api\nfunc Again() {}\n")
	_, err = Run(context.Background(), Options{
		ManifestPath: path,
		ResumeID:     result.ID,
		StateDir:     stateDir,
		Members:      &fakeMembers{},
		Contract:     &fakeContract{},
	})
	if !errors.Is(err, ErrStale) {
		t.Fatalf("error = %v", err)
	}
}

func TestRun_InvalidContractWritesNoSuccess(t *testing.T) {
	path, _, _ := twoFeatureManifest(t)
	_, err := Run(context.Background(), Options{
		ManifestPath: path,
		StateDir:     t.TempDir(),
		Members:      &fakeMembers{},
		Contract:     &fakeContract{sub: Submission{ReviewedMemberIDs: []string{"subs"}}},
	})
	if !errors.Is(err, ErrContract) {
		t.Fatalf("error = %v", err)
	}
}

func TestReadWorkspaceFile_RejectsEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkspaceFile(root, "link", 0, 0); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("symlink error = %v", err)
	}
	if _, err := readWorkspaceFile(root, "../secret", 0, 0); err == nil {
		t.Fatal("parent path was accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkspaceFile(root, "note.txt", 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "2|two") {
		t.Fatalf("read = %q", got)
	}
}

func TestMemberBackground_DoesNotNameSiblings(t *testing.T) {
	got := MemberBackground("onboarding", "subs", "calls the API")
	if strings.Contains(got, "../") || strings.Contains(got, "checkout") {
		t.Fatalf("background = %s", got)
	}
	if !strings.Contains(got, "subs") || !strings.Contains(got, "contract task") {
		t.Fatalf("background = %s", got)
	}
}
