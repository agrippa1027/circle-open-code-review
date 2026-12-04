// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/alibaba/open-code-review/internal/ocrhome"
)

var runIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type stateFile struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	ManifestPath  string                 `json:"manifest_path"`
	Context       string                 `json:"context,omitempty"`
	AtomicRollout bool                   `json:"atomic_rollout"`
	Status        string                 `json:"status"`
	Pins          []pinRecord            `json:"pins"`
	Members       map[string]memberState `json:"members"`
}

type pinRecord struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	BaseSHA string `json:"base_sha,omitempty"`
	HeadSHA string `json:"head_sha"`
}

type memberState struct {
	Status    string          `json:"status"`
	SessionID string          `json:"session_id,omitempty"`
	Findings  []MemberFinding `json:"findings,omitempty"`
	Error     string          `json:"error,omitempty"`
}

type store struct {
	dir string
}

func openStore(dir string) (store, error) {
	if dir == "" {
		home, err := ocrhome.Dir()
		if err != nil {
			return store{}, err
		}
		dir = filepath.Join(home, "groups")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return store{}, fmt.Errorf("create group state dir: %w", err)
	}
	return store{dir: dir}, nil
}

func (s store) path(id string) (string, error) {
	if !runIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid group id %q", id)
	}
	return filepath.Join(s.dir, id+".json"), nil
}

func (s store) Load(id string) (stateFile, error) {
	path, err := s.path(id)
	if err != nil {
		return stateFile{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return stateFile{}, fmt.Errorf("load group %s: %w", id, err)
	}
	var state stateFile
	if err := json.Unmarshal(raw, &state); err != nil {
		return stateFile{}, fmt.Errorf("parse group %s: %w", id, err)
	}
	if state.ID != id {
		return stateFile{}, fmt.Errorf("group file %s does not match its id", id)
	}
	if state.Members == nil {
		state.Members = map[string]memberState{}
	}
	return state, nil
}

func (s store) Save(state stateFile) error {
	path, err := s.path(state.ID)
	if err != nil {
		return err
	}
	return writeJSON(path, state)
}

func newRunID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate group id: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-group-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
