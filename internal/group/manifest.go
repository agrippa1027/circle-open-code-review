// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var memberIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// LoadManifest reads a manifest and resolves repo paths against the manifest
// file's directory. The returned members use absolute repo paths.
func LoadManifest(path string) (Manifest, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("resolve manifest path: %w", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if err := validateManifest(&manifest, filepath.Dir(abs)); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func validateManifest(manifest *Manifest, base string) error {
	manifest.Name = strings.TrimSpace(manifest.Name)
	if manifest.Name == "" {
		return fmt.Errorf("manifest name is required")
	}
	if strings.ContainsAny(manifest.Name, "\r\n") {
		return fmt.Errorf("manifest name must be a single line")
	}
	n := len(manifest.Members)
	if n < 2 {
		return fmt.Errorf("a group needs at least 2 members")
	}
	if n > MaxMembers {
		return fmt.Errorf("a group can have at most %d members", MaxMembers)
	}
	seen := make(map[string]struct{}, n)
	for i := range manifest.Members {
		member := &manifest.Members[i]
		if err := validateMember(member, base); err != nil {
			return fmt.Errorf("members[%d]: %w", i, err)
		}
		if _, ok := seen[member.ID]; ok {
			return fmt.Errorf("duplicate member id %q", member.ID)
		}
		seen[member.ID] = struct{}{}
	}
	return nil
}

func validateMember(member *Member, base string) error {
	member.ID = strings.TrimSpace(member.ID)
	if !memberIDPattern.MatchString(member.ID) {
		return fmt.Errorf("id %q must match %s", member.ID, memberIDPattern)
	}
	repo := strings.TrimSpace(member.Repo)
	if repo == "" {
		return fmt.Errorf("repo is required")
	}
	if !filepath.IsAbs(repo) {
		repo = filepath.Join(base, repo)
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return fmt.Errorf("resolve repo: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("repo %s: %w", abs, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("repo %s is not a directory", abs)
	}
	member.Repo = abs

	member.From = strings.TrimSpace(member.From)
	member.To = strings.TrimSpace(member.To)
	member.Commit = strings.TrimSpace(member.Commit)
	switch {
	case member.Commit != "" && (member.From != "" || member.To != ""):
		return fmt.Errorf("commit and from/to are mutually exclusive")
	case member.Commit != "":
		if strings.HasPrefix(member.Commit, "-") {
			return fmt.Errorf("commit %q is not a valid ref", member.Commit)
		}
	case member.From != "" || member.To != "":
		if member.From == "" || member.To == "" {
			return fmt.Errorf("from and to are both required")
		}
		if strings.HasPrefix(member.From, "-") || strings.HasPrefix(member.To, "-") {
			return fmt.Errorf("refs must not start with '-'")
		}
	default:
		return fmt.Errorf("from/to or commit is required")
	}
	return nil
}
