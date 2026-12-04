// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"fmt"
	"strings"

	"github.com/alibaba/open-code-review/internal/diff"
	"github.com/alibaba/open-code-review/internal/gitcmd"
)

// Pin resolves every member to the same immutable endpoints a single review
// of that range or commit would use.
func Pin(ctx context.Context, manifest Manifest, runner *gitcmd.Runner) ([]PinnedMember, error) {
	if runner == nil {
		runner = gitcmd.New(0)
	}
	pinned := make([]PinnedMember, 0, len(manifest.Members))
	for _, member := range manifest.Members {
		one, err := pinMember(ctx, member, runner)
		if err != nil {
			return nil, fmt.Errorf("pin %s: %w", member.ID, err)
		}
		pinned = append(pinned, one)
	}
	return pinned, nil
}

func pinMember(ctx context.Context, member Member, runner *gitcmd.Runner) (PinnedMember, error) {
	pinned := PinnedMember{
		ID:       member.ID,
		Repo:     member.Repo,
		Checkout: member.ID,
		From:     member.From,
		To:       member.To,
		Commit:   member.Commit,
	}
	if member.Commit != "" {
		resolution, err := diff.NewCommitProvider(member.Repo, member.Commit, runner).ResolveCommitComparison(ctx)
		if err != nil {
			return PinnedMember{}, err
		}
		if resolution.ResolvedHead == "" {
			return PinnedMember{}, fmt.Errorf("cannot resolve commit %q", member.Commit)
		}
		pinned.HeadSHA = resolution.ResolvedHead
		pinned.BaseSHA = resolution.ResolvedBase
		pinned.BaseIsEmpty = resolution.BaseIsEmpty
		return pinned, nil
	}
	if _, err := verifyCommit(ctx, runner, member.Repo, member.From); err != nil {
		return PinnedMember{}, fmt.Errorf("from: %w", err)
	}
	if _, err := verifyCommit(ctx, runner, member.Repo, member.To); err != nil {
		return PinnedMember{}, fmt.Errorf("to: %w", err)
	}
	resolution := diff.NewProvider(member.Repo, member.From, member.To, runner).ResolveInput(ctx)
	if resolution.ResolvedBase == "" || resolution.ResolvedHead == "" {
		return PinnedMember{}, fmt.Errorf("cannot resolve merge-base between %q and %q", member.From, member.To)
	}
	pinned.BaseSHA = resolution.ResolvedBase
	pinned.HeadSHA = resolution.ResolvedHead
	return pinned, nil
}

func verifyCommit(ctx context.Context, runner *gitcmd.Runner, repo, ref string) (string, error) {
	out, err := runner.Output(ctx, repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", ref, err)
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("resolve %q: empty", ref)
	}
	return sha, nil
}
