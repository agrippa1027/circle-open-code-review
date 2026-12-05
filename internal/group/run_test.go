// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	mu       sync.Mutex
	calls    []MemberReviewRequest
	fail     string
	comments map[string][]model.LlmComment
}

func (f *fakeMembers) Review(_ context.Context, req MemberReviewRequest) (MemberReviewResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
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
	byID := map[string]MemberReviewRequest{}
	for _, call := range members.calls {
		byID[call.Member.ID] = call
	}
	subsCall, telcoCall := byID["subs"], byID["telco"]
	if strings.Contains(subsCall.Background, "checkout") || strings.Contains(subsCall.Background, telcoCall.Member.Repo) || strings.Contains(telcoCall.Background, subsCall.Member.Repo) {
		t.Fatalf("background leaked sibling paths: %s", subsCall.Background)
	}
	if subsCall.Member.BaseSHA == "" || subsCall.Member.HeadSHA == "" {
		t.Fatal("member review was not given the pin")
	}
	if subsCall.Member.BaseSHA == "main" {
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

func TestRun_ContractFailureKeepsMembersForResume(t *testing.T) {
	path, _, _ := twoFeatureManifest(t)
	stateDir := t.TempDir()
	buf := captureProgress(t)
	members := &fakeMembers{comments: map[string][]model.LlmComment{
		"subs": {{Path: "api.go", StartLine: 2, Content: "nil check", Severity: "low", Category: "bug"}},
	}}
	started := make(chan struct{})
	release := make(chan struct{})
	contract := &blockingContract{started: started, release: release, err: errors.New("connection closed")}
	done := make(chan error, 1)
	go func() {
		_, err := Run(context.Background(), Options{
			ManifestPath: path,
			StateDir:     stateDir,
			Git:          gitcmd.New(2),
			Members:      members,
			Contract:     contract,
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("contract review did not start")
	}
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("state files = %d", len(entries))
	}
	st, err := openStore(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSuffix(entries[0].Name(), ".json")
	saved, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != "contract" {
		t.Fatalf("status during contract call = %s, want contract", saved.Status)
	}
	if saved.Members["subs"].Status != "reviewed" || len(saved.Members["subs"].Findings) != 1 {
		t.Fatalf("findings during contract call = %+v", saved.Members["subs"])
	}
	if !strings.Contains(buf.String(), "group "+id+" contract review (retry with: --resume "+id+")") {
		t.Fatalf("log = %q", buf.String())
	}
	close(release)
	err = <-done
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.ID != id || !errors.Is(err, ErrContract) || !strings.Contains(err.Error(), "connection closed") {
		t.Fatalf("error = %v", err)
	}
	if strings.Count(err.Error(), "contract review failed") != 1 {
		t.Fatalf("error wrapped twice: %v", err)
	}
	saved, err = st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != "failed" || saved.Members["subs"].Status != "reviewed" || len(saved.Members["subs"].Findings) != 1 {
		t.Fatalf("saved after failure = %+v", saved)
	}
	if !strings.Contains(buf.String(), "contract review failed:") {
		t.Fatalf("failure was not logged: %q", buf.String())
	}

	members.calls = nil
	retry := &fakeContract{sub: Submission{
		ReviewedMemberIDs: []string{"subs", "telco"},
		Reconciliation: []Reconciliation{{
			MemberFindingID: "subs:0",
			Action:          "rejected_invalid",
			Reason:          "Local nil check, not a contract issue.",
		}},
	}}
	result, err := Run(context.Background(), Options{
		ManifestPath: path,
		ResumeID:     id,
		StateDir:     stateDir,
		Git:          gitcmd.New(2),
		Members:      members,
		Contract:     retry,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(members.calls) != 0 {
		t.Fatalf("resume re-reviewed %v", memberIDs(members.calls))
	}
	if retry.calls != 1 || result.ID != id {
		t.Fatalf("resume contract calls = %d id = %s", retry.calls, result.ID)
	}
}

type blockingContract struct {
	started chan struct{}
	release chan struct{}
	err     error
}

func (b *blockingContract) Review(_ context.Context, req ContractRequest) (Submission, error) {
	if _, err := os.Stat(filepath.Join(req.Workspace, "member_findings.json")); err != nil {
		return Submission{}, err
	}
	close(b.started)
	<-b.release
	if b.err != nil {
		return Submission{}, b.err
	}
	return Submission{ReviewedMemberIDs: []string{"subs", "telco"}}, nil
}

func captureProgress(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	progressMu.Lock()
	old := progressOut
	progressOut = &buf
	progressMu.Unlock()
	t.Cleanup(func() {
		progressMu.Lock()
		progressOut = old
		progressMu.Unlock()
	})
	return &buf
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
	if !strings.Contains(got, "2|two") || strings.Contains(got, "[truncated]") {
		t.Fatalf("read = %q", got)
	}
}

func TestReadWorkspaceFile_TruncatesOnlyDroppedRange(t *testing.T) {
	root := t.TempDir()
	var body strings.Builder
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&body, "line-%d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkspaceFile(root, "note.txt", 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "[truncated]") || !strings.Contains(got, "2|line-2") || !strings.Contains(got, "3|line-3") {
		t.Fatalf("window = %q", got)
	}
	whole, err := readWorkspaceFile(root, "note.txt", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(whole, "[truncated]") {
		t.Fatalf("complete file was marked truncated: %q", whole)
	}

	exact := bytes.Repeat([]byte("a"), maxReadBytes)
	if err := os.WriteFile(filepath.Join(root, "exact.txt"), exact, 0o644); err != nil {
		t.Fatal(err)
	}
	exactRead, err := readWorkspaceFile(root, "exact.txt", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(exactRead, "[truncated]") {
		t.Fatal("exact-size file was marked truncated")
	}

	over := append(bytes.Repeat([]byte("b"), 16), '\n')
	over = append(over, bytes.Repeat([]byte("c"), maxReadBytes)...)
	if err := os.WriteFile(filepath.Join(root, "over.txt"), over, 0o644); err != nil {
		t.Fatal(err)
	}
	head, err := readWorkspaceFile(root, "over.txt", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(head, "[truncated]") || !strings.Contains(head, "1|"+strings.Repeat("b", 16)) {
		t.Fatalf("complete first line of a large file = %q", head)
	}
	all, err := readWorkspaceFile(root, "over.txt", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(all, "[truncated]") || strings.Contains(all, strings.Repeat("c", 8)) {
		t.Fatalf("oversized read = %q", all[:min(len(all), 80)])
	}

	var long strings.Builder
	for i := 1; i <= maxReadLines+1; i++ {
		fmt.Fprintf(&long, "n%d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "long.txt"), []byte(long.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	capped, err := readWorkspaceFile(root, "long.txt", 1, maxReadLines+1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capped, "[truncated]") || strings.Contains(capped, fmt.Sprintf("%d|n%d", maxReadLines+1, maxReadLines+1)) {
		t.Fatal("line cap did not truncate")
	}
	narrow, err := readWorkspaceFile(root, "long.txt", 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(narrow, "[truncated]") {
		t.Fatalf("narrow window of a long file = %q", narrow)
	}
	if _, err := readWorkspaceFile(root, "note.txt", 9, 9); err == nil || !strings.Contains(err.Error(), "past the end") {
		t.Fatalf("past-end error = %v", err)
	}
	if _, err := readWorkspaceFile(root, "over.txt", 4, 4); err == nil || !strings.Contains(err.Error(), "read limit") {
		t.Fatalf("cut-file error = %v", err)
	}

	// The cap splits a multibyte character. The returned line must stay valid
	// UTF-8 and must say the read was cut.
	raw := append(bytes.Repeat([]byte("d"), maxReadBytes-1), 0xC3, 0xA9)
	if err := os.WriteFile(filepath.Join(root, "rune.txt"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	runeRead, err := readWorkspaceFile(root, "rune.txt", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runeRead, "[truncated]") || strings.Contains(runeRead, "\u00e9") || strings.Contains(runeRead, "\xC3") {
		t.Fatalf("partial rune read = %q", runeRead[:min(len(runeRead), 40)])
	}
}

func TestMemberBackground_DoesNotNameSiblings(t *testing.T) {
	got, err := MemberBackground("onboarding", "subs", "calls the API")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "../") || strings.Contains(got, "checkout") {
		t.Fatalf("background = %s", got)
	}
	if !strings.Contains(got, "subs") || !strings.Contains(got, "contract task") {
		t.Fatalf("background = %s", got)
	}
}

type gateReviewer struct {
	mu      sync.Mutex
	calls   []string
	entered chan struct{}
	release <-chan struct{}
	fail    string
}

func (g *gateReviewer) Review(ctx context.Context, req MemberReviewRequest) (MemberReviewResult, error) {
	g.mu.Lock()
	g.calls = append(g.calls, req.Member.ID)
	g.mu.Unlock()
	if g.entered != nil {
		g.entered <- struct{}{}
	}
	if g.release != nil {
		select {
		case <-g.release:
		case <-ctx.Done():
			return MemberReviewResult{SessionID: "sess-" + req.Member.ID}, ctx.Err()
		}
	}
	if req.Member.ID == g.fail {
		return MemberReviewResult{SessionID: "sess-" + req.Member.ID}, errors.New("review exploded")
	}
	return MemberReviewResult{SessionID: "sess-" + req.Member.ID, Comments: []model.LlmComment{{
		Path: "a.go", Content: req.Member.ID, StartLine: 1,
	}}}, nil
}

func (g *gateReviewer) callIDs() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

func pendingPair(t *testing.T) (store, *stateFile, *Workspace) {
	t.Helper()
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := &stateFile{
		ID:   "11111111-1111-4111-8111-111111111111",
		Name: "g",
		Members: map[string]memberState{
			"a": {Status: "pending"},
			"b": {Status: "pending"},
			"c": {Status: "pending"},
		},
	}
	ws := &Workspace{Members: []PinnedMember{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	return st, state, ws
}

func TestReviewMembers_OverlapsPendingMembers(t *testing.T) {
	st, state, ws := pendingPair(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	reviewer := &gateReviewer{entered: entered, release: release}
	done := make(chan error, 1)
	go func() {
		done <- reviewMembers(context.Background(), Options{Members: reviewer}, st, state, ws)
	}()
	for range 3 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("member reviews did not overlap")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Load(state.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		saved := loaded.Members[id]
		if saved.Status != "reviewed" || len(saved.Findings) != 1 {
			t.Fatalf("%s = %+v", id, saved)
		}
	}
}

func TestReviewMembers_FailureKeepsInFlightSibling(t *testing.T) {
	st, state, ws := pendingPair(t)
	ws.Members = ws.Members[:2]
	entered := make(chan struct{})
	release := make(chan struct{})
	reviewer := &gateReviewer{entered: entered, release: release, fail: "a"}
	done := make(chan error, 1)
	go func() {
		done <- reviewMembers(context.Background(), Options{Members: reviewer}, st, state, ws)
	}()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("sibling was not started")
		}
	}
	close(release)
	err := <-done
	if !errors.Is(err, ErrMemberFailed) {
		t.Fatalf("error = %v", err)
	}
	loaded, err := st.Load(state.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Members["a"].Status != "failed" || loaded.Members["a"].SessionID != "sess-a" {
		t.Fatalf("failed member = %+v", loaded.Members["a"])
	}
	if loaded.Members["b"].Status != "reviewed" || loaded.Members["b"].SessionID != "sess-b" {
		t.Fatalf("sibling = %+v", loaded.Members["b"])
	}
}

func TestReviewMembers_ConcurrencyOneStopsAfterFailure(t *testing.T) {
	st, state, ws := pendingPair(t)
	reviewer := &gateReviewer{fail: "a"}
	err := reviewMembers(context.Background(), Options{Members: reviewer, MemberConcurrency: 1}, st, state, ws)
	if !errors.Is(err, ErrMemberFailed) {
		t.Fatalf("error = %v", err)
	}
	if got := reviewer.callIDs(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("calls = %v", got)
	}
	if state.Members["b"].Status == "reviewed" || state.Members["c"].Status == "reviewed" {
		t.Fatal("later members ran after the failure")
	}
}

func TestReviewMembers_CancelDoesNotHang(t *testing.T) {
	st, state, ws := pendingPair(t)
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	reviewer := &gateReviewer{entered: entered, release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- reviewMembers(ctx, Options{Members: reviewer, MemberConcurrency: 1}, st, state, ws)
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first member did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled run succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled run hung")
	}
	if got := reviewer.callIDs(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
}
