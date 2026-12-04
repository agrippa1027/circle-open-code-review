// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alibaba/open-code-review/internal/gitcmd"
)

// Workspace is a set of detached checkouts, one per member, plus the staged
// diffs and findings the contract task is allowed to read. It is not a git
// repository of its own, and it is not a review target.
type Workspace struct {
	Root    string
	Members []PinnedMember
	runner  *gitcmd.Runner
}

func createWorkspace(ctx context.Context, members []PinnedMember, runner *gitcmd.Runner) (*Workspace, error) {
	root, err := os.MkdirTemp("", "ocr-group-")
	if err != nil {
		return nil, fmt.Errorf("create group workspace: %w", err)
	}
	ws := &Workspace{Root: root, Members: append([]PinnedMember(nil), members...), runner: runner}
	if err := ws.populate(ctx); err != nil {
		_ = ws.Close()
		return nil, err
	}
	return ws, nil
}

func (w *Workspace) populate(ctx context.Context) error {
	for i := range w.Members {
		member := &w.Members[i]
		dir := filepath.Join(w.Root, member.Checkout)
		if _, err := w.runner.Output(ctx, member.Repo, "worktree", "add", "--detach", dir, member.HeadSHA); err != nil {
			return fmt.Errorf("checkout %s: %w", member.ID, err)
		}
		if err := writeMemberFiles(dir, *member); err != nil {
			return fmt.Errorf("stage %s: %w", member.ID, err)
		}
	}
	return nil
}

func writeMemberFiles(dir string, member PinnedMember) error {
	for _, file := range member.Files {
		rel, err := safeRel(file.Path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, ".diffs", filepath.FromSlash(rel)+".diff")
		if !within(dir, target) {
			return fmt.Errorf("diff path escapes checkout: %s", file.Path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(file.Patch), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (w *Workspace) writeInputs(name, feature string, atomic bool, findings []MemberFinding) error {
	contextFile := groupContext{
		Name:          name,
		Context:       feature,
		AtomicRollout: atomic,
	}
	for _, member := range w.Members {
		files := make([]string, 0, len(member.Files))
		for _, file := range member.Files {
			files = append(files, file.Path)
		}
		contextFile.Members = append(contextFile.Members, groupContextMember{
			ID:       member.ID,
			Repo:     member.Repo,
			Checkout: member.Checkout,
			BaseSHA:  member.BaseSHA,
			HeadSHA:  member.HeadSHA,
			Files:    files,
		})
	}
	if err := writeJSON(filepath.Join(w.Root, "group_context.json"), contextFile); err != nil {
		return err
	}
	if findings == nil {
		findings = []MemberFinding{}
	}
	return writeJSON(filepath.Join(w.Root, "member_findings.json"), findings)
}

// Close removes the checkouts and unregisters them. A cancelled run still
// cleans up: the caller's context is not used.
func (w *Workspace) Close() error {
	if w == nil || w.Root == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var errs []error
	runner := w.runner
	if runner == nil {
		runner = gitcmd.New(1)
	}
	for _, member := range w.Members {
		dir := filepath.Join(w.Root, member.Checkout)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if _, err := runner.Output(ctx, member.Repo, "worktree", "remove", "--force", dir); err != nil {
			errs = append(errs, fmt.Errorf("remove worktree %s: %w", member.ID, err))
		}
	}
	if err := os.RemoveAll(w.Root); err != nil {
		errs = append(errs, err)
	}
	w.Root = ""
	return joinErrs(errs)
}

type groupContext struct {
	Name          string               `json:"name"`
	Context       string               `json:"context,omitempty"`
	AtomicRollout bool                 `json:"atomic_rollout"`
	Members       []groupContextMember `json:"members"`
}

type groupContextMember struct {
	ID       string   `json:"id"`
	Repo     string   `json:"repo"`
	Checkout string   `json:"checkout"`
	BaseSHA  string   `json:"base_sha,omitempty"`
	HeadSHA  string   `json:"head_sha"`
	Files    []string `json:"files"`
}

func safeRel(path string) (string, error) {
	if path == "" || path == "." {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\`) {
		return "", fmt.Errorf("path %q is absolute", path)
	}
	if strings.ContainsAny(path, "\\\r\n") {
		return "", fmt.Errorf("path %q is not a repository-relative path", path)
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("path %q escapes the checkout", path)
		}
	}
	return path, nil
}

func canonicalDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func joinErrs(errs []error) error {
	var out error
	for _, err := range errs {
		if err == nil {
			continue
		}
		if out == nil {
			out = err
			continue
		}
		out = fmt.Errorf("%w; %v", out, err)
	}
	return out
}
