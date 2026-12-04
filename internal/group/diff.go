// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"fmt"
	"strings"

	"github.com/alibaba/open-code-review/internal/diff"
	"github.com/alibaba/open-code-review/internal/gitcmd"
	"github.com/alibaba/open-code-review/internal/model"
)

func attachDiffs(ctx context.Context, members []PinnedMember, runner *gitcmd.Runner) error {
	for i := range members {
		files, err := memberDiff(ctx, members[i], runner)
		if err != nil {
			return fmt.Errorf("diff %s: %w", members[i].ID, err)
		}
		members[i].Files = files
	}
	return nil
}

func memberDiff(ctx context.Context, member PinnedMember, runner *gitcmd.Runner) ([]FileChange, error) {
	base := member.BaseSHA
	if member.BaseIsEmpty {
		out, err := runner.Output(ctx, member.Repo, "hash-object", "-t", "tree", "--stdin")
		if err != nil {
			return nil, fmt.Errorf("empty tree: %w", err)
		}
		base = strings.TrimSpace(string(out))
		if base == "" {
			return nil, fmt.Errorf("empty tree: git returned no hash")
		}
	}
	if base == "" || member.HeadSHA == "" {
		return nil, fmt.Errorf("missing pinned revisions")
	}
	out, err := runner.Output(ctx, member.Repo,
		"-c", "core.quotepath=false",
		"diff", "--no-ext-diff", "--no-textconv", "--find-renames",
		"--src-prefix=a/", "--dst-prefix=b/", "--no-color", "-U3",
		"--end-of-options", base, member.HeadSHA,
	)
	if err != nil {
		return nil, err
	}
	patches := diff.ParsePatch(string(out))
	files := make([]FileChange, 0, len(patches))
	seen := make(map[string]struct{}, len(patches))
	for _, patch := range patches {
		path := changePath(patch)
		if path == "" {
			continue
		}
		rel, err := safeRel(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if _, ok := seen[rel]; ok {
			return nil, fmt.Errorf("duplicate path %s", rel)
		}
		seen[rel] = struct{}{}
		oldPath := patch.OldPath
		if oldPath == "/dev/null" {
			oldPath = ""
		}
		files = append(files, FileChange{
			Path:       rel,
			OldPath:    oldPath,
			AddedLines: addedLines(patch.Diff),
			Patch:      patch.Diff,
		})
	}
	return files, nil
}

func changePath(patch model.Diff) string {
	if patch.IsDeleted || patch.NewPath == "" || patch.NewPath == "/dev/null" {
		if patch.OldPath == "" || patch.OldPath == "/dev/null" {
			return ""
		}
		return patch.OldPath
	}
	return patch.NewPath
}

func addedLines(patch string) map[int]struct{} {
	lines := map[int]struct{}{}
	for _, hunk := range diff.ParseHunks(patch) {
		n := hunk.NewStart
		for _, line := range hunk.Lines {
			switch line.Type {
			case diff.HunkAdded:
				if n > 0 {
					lines[n] = struct{}{}
				}
				n++
			case diff.HunkContext:
				n++
			}
		}
	}
	return lines
}

func fileByPath(member PinnedMember, path string) (FileChange, bool) {
	for _, file := range member.Files {
		if file.Path == path {
			return file, true
		}
	}
	return FileChange{}, false
}
