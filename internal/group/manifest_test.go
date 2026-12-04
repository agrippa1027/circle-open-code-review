// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadManifest_ResolvesRelativeRepos(t *testing.T) {
	root := t.TempDir()
	repoA := newRepo(t)
	repoB := newRepo(t)
	if err := os.Symlink(repoA, filepath.Join(root, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repoB, filepath.Join(root, "b")); err != nil {
		t.Fatal(err)
	}
	path := writeManifest(t, root, Manifest{
		Name: "onboarding",
		Members: []Member{
			{ID: "telco", Repo: "a", From: "main", To: "main"},
			{ID: "subs", Repo: "b", Commit: "HEAD"},
		},
	})
	got, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Members[0].Repo != repoA && !samePath(t, got.Members[0].Repo, repoA) {
		t.Fatalf("repo = %s, want %s", got.Members[0].Repo, repoA)
	}
	if got.Members[1].Commit != "HEAD" || got.Members[1].From != "" {
		t.Fatalf("commit member = %+v", got.Members[1])
	}
}

func samePath(t *testing.T, left, right string) bool {
	t.Helper()
	a, errA := filepath.EvalSymlinks(left)
	b, errB := filepath.EvalSymlinks(right)
	return errA == nil && errB == nil && a == b
}

func TestLoadManifest_Rejects(t *testing.T) {
	repo := newRepo(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-repo")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"missing name", `{"members":[{"id":"a","repo":"` + repo + `","commit":"HEAD"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "name is required"},
		{"one member", `{"name":"g","members":[{"id":"a","repo":"` + repo + `","commit":"HEAD"}]}`, "at least 2"},
		{"duplicate", `{"name":"g","members":[{"id":"a","repo":"` + repo + `","commit":"HEAD"},{"id":"a","repo":"` + repo + `","commit":"HEAD"}]}`, "duplicate"},
		{"bad id", `{"name":"g","members":[{"id":"../x","repo":"` + repo + `","commit":"HEAD"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "must match"},
		{"both modes", `{"name":"g","members":[{"id":"a","repo":"` + repo + `","from":"main","to":"main","commit":"HEAD"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "mutually exclusive"},
		{"half range", `{"name":"g","members":[{"id":"a","repo":"` + repo + `","from":"main"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "both required"},
		{"dash ref", `{"name":"g","members":[{"id":"a","repo":"` + repo + `","commit":"-main"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "not a valid ref"},
		{"missing repo", `{"name":"g","members":[{"id":"a","repo":"` + filepath.Join(dir, "missing") + `","commit":"HEAD"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "repo"},
		{"file repo", `{"name":"g","members":[{"id":"a","repo":"` + file + `","commit":"HEAD"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "not a directory"},
		{"no range", `{"name":"g","members":[{"id":"a","repo":"` + repo + `"},{"id":"b","repo":"` + repo + `","commit":"HEAD"}]}`, "from/to or commit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "group.json")
			if err := os.WriteFile(path, []byte(tc.raw), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadManifest(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadManifest_TooManyMembers(t *testing.T) {
	repo := newRepo(t)
	var members []Member
	for i := 0; i < MaxMembers+1; i++ {
		members = append(members, Member{ID: string(rune('a' + i)), Repo: repo, Commit: "HEAD"})
	}
	// IDs must match the pattern. 'a'+9 is 'j', still one letter. MaxMembers+1 is 9.
	path := writeManifest(t, t.TempDir(), Manifest{Name: "g", Members: members})
	_, err := LoadManifest(path)
	if err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("error = %v", err)
	}
}
