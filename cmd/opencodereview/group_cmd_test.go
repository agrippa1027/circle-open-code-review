// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/alibaba/open-code-review/internal/group"
	"github.com/alibaba/open-code-review/internal/model"
)

func TestRunCollectedReview_MissingRepo(t *testing.T) {
	_, _, err := runCollectedReview(context.Background(), reviewOptions{repoDir: filepath.Join(t.TempDir(), "missing")})
	if err == nil {
		t.Fatal("missing repo was reviewed")
	}
}

func TestMemberReviewOptions_UsesPin(t *testing.T) {
	opts := memberReviewOptions(group.MemberReviewRequest{
		Background: "ownership note",
		Member: group.PinnedMember{
			Repo:    "/repo",
			BaseSHA: "abc",
			HeadSHA: "def",
		},
	}, groupOptions{provider: "openai", model: "m", effort: "low"})
	if opts.from != "abc" || opts.to != "def" || opts.commit != "" {
		t.Fatalf("range = from %q to %q commit %q", opts.from, opts.to, opts.commit)
	}
	if opts.analysis || opts.background != "ownership note" || opts.provider != "openai" {
		t.Fatalf("options = %+v", opts)
	}

	empty := memberReviewOptions(group.MemberReviewRequest{
		Member: group.PinnedMember{Repo: "/repo", HeadSHA: "root", BaseIsEmpty: true, ResumeSession: "ses"},
	}, groupOptions{})
	if empty.commit != "root" || empty.from != "" || empty.resume != "ses" {
		t.Fatalf("empty-base options = %+v", empty)
	}
}

func TestValidateGroupOptions_RejectsNegativeMemberConcurrency(t *testing.T) {
	opts := groupOptions{manifest: "group.json", memberConcurrency: -1}
	if err := validateGroupOptions(&opts, true); err == nil {
		t.Fatal("negative member concurrency accepted")
	}
}

func TestValidateGroupFormat_RejectsSARIF(t *testing.T) {
	if _, err := validateGroupFormat("sarif"); err == nil {
		t.Fatal("sarif accepted")
	}
	got, err := validateGroupFormat("JSON")
	if err != nil || got != "json" {
		t.Fatalf("format = %q, %v", got, err)
	}
}

func TestExecuteGroupPreview(t *testing.T) {
	subs := groupTestRepo(t)
	groupCommit(t, subs, "feature", "api.go", "package api\n")
	telco := groupTestRepo(t)
	groupCommit(t, telco, "feature", "client.go", "package client\n")
	manifest := filepath.Join(t.TempDir(), "group.json")
	raw := []byte(`{"name":"onboarding","members":[` +
		`{"id":"subs","repo":"` + subs + `","from":"main","to":"feature"},` +
		`{"id":"telco","repo":"` + telco + `","from":"main","to":"feature"}]}`)
	if err := os.WriteFile(manifest, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	old := os.Stdout
	// executeGroupPreview writes through resolveOutputWriter, which uses the path, not stdout capture.
	// Call it and read the returned writer via a file.
	_ = old
	out := filepath.Join(t.TempDir(), "preview.txt")
	err := executeGroupPreview(context.Background(), groupOptions{
		manifest:     manifest,
		outputFormat: "text",
		outputPath:   out,
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "member subs") || !strings.Contains(string(body), "api.go") {
		t.Fatalf("preview = %s", body)
	}
	_ = buf
}

func TestExecuteGroupReview_FakeReviewers(t *testing.T) {
	home := freshOCRHome(t)
	t.Setenv("OCR_HOME", home)
	subs := groupTestRepo(t)
	groupCommit(t, subs, "feature", "api.go", "package api\n")
	telco := groupTestRepo(t)
	groupCommit(t, telco, "feature", "client.go", "package client\n")
	manifest := filepath.Join(t.TempDir(), "group.json")
	raw := []byte(`{"name":"onboarding","context":"calls the API","members":[` +
		`{"id":"subs","repo":"` + subs + `","from":"main","to":"feature"},` +
		`{"id":"telco","repo":"` + telco + `","from":"main","to":"feature"}]}`)
	if err := os.WriteFile(manifest, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []group.MemberReviewRequest
	orig := newGroupReviewers
	t.Cleanup(func() { newGroupReviewers = orig })
	newGroupReviewers = func(context.Context, groupOptions) (group.MemberReviewer, group.ContractReviewer, error) {
		return reviewerFunc(func(_ context.Context, req group.MemberReviewRequest) (group.MemberReviewResult, error) {
				mu.Lock()
				seen = append(seen, req)
				mu.Unlock()
				return group.MemberReviewResult{
					SessionID: "ses-" + req.Member.ID,
					Comments:  []model.LlmComment{{Path: "api.go", Content: "note", StartLine: 1}},
				}, nil
			}), contractFunc(func(context.Context, group.ContractRequest) (group.Submission, error) {
				return group.Submission{
					ReviewedMemberIDs: []string{"subs", "telco"},
					Reconciliation: []group.Reconciliation{
						{MemberFindingID: "subs:0", Action: "rejected_invalid", Reason: "not a contract issue"},
						{MemberFindingID: "telco:0", Action: "rejected_invalid", Reason: "not a contract issue"},
					},
				}, nil
			}), nil
	}
	out := filepath.Join(t.TempDir(), "result.json")
	err := executeGroupReview(context.Background(), groupOptions{manifest: manifest, outputFormat: "json", outputPath: out})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("member reviews = %d", len(seen))
	}
	for i, call := range seen {
		other := seen[1-i]
		if call.Member.BaseSHA == "" || call.Member.HeadSHA == "" {
			t.Fatal("review was not pinned")
		}
		if strings.Contains(call.Background, other.Member.Repo) {
			t.Fatal("background included the other repo")
		}
	}
	body, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"schema_version": "ocr.group-review/v1"`) {
		t.Fatalf("result = %s", body)
	}
}

type reviewerFunc func(context.Context, group.MemberReviewRequest) (group.MemberReviewResult, error)

func (f reviewerFunc) Review(ctx context.Context, req group.MemberReviewRequest) (group.MemberReviewResult, error) {
	return f(ctx, req)
}

type contractFunc func(context.Context, group.ContractRequest) (group.Submission, error)

func (f contractFunc) Review(ctx context.Context, req group.ContractRequest) (group.Submission, error) {
	return f(ctx, req)
}

func groupTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	groupGit(t, dir, "init", "-b", "main")
	groupGit(t, dir, "config", "user.email", "test@test.com")
	groupGit(t, dir, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	groupGit(t, dir, "add", "README.md")
	groupGit(t, dir, "commit", "-m", "base")
	return dir
}

func groupCommit(t *testing.T, dir, branch, name, content string) {
	t.Helper()
	groupGit(t, dir, "checkout", "-B", branch)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	groupGit(t, dir, "add", name)
	groupGit(t, dir, "commit", "-m", "change")
	groupGit(t, dir, "checkout", "main")
}

func groupGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@test.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@test.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
