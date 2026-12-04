// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import "errors"

const (
	SchemaVersion = "ocr.group-review/v1"

	MaxMembers  = 8
	MaxFindings = 500

	MinConfidence = 0.60
)

var (
	ErrStale        = errors.New("group pin is stale")
	ErrMemberFailed = errors.New("member review failed")
	ErrContract     = errors.New("contract review failed")
)

// Manifest is the user-supplied description of a group. Repo paths are
// resolved relative to the manifest file before a run starts.
type Manifest struct {
	Name          string   `json:"name"`
	Context       string   `json:"context,omitempty"`
	AtomicRollout bool     `json:"atomic_rollout"`
	Members       []Member `json:"members"`
}

// Member names one pinned range. Commit and From/To are mutually exclusive.
// A dirty workspace cannot be named: it has no pin.
type Member struct {
	ID     string `json:"id"`
	Repo   string `json:"repo"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// FileChange is one path in a member's base..head diff.
type FileChange struct {
	Path       string           `json:"path"`
	OldPath    string           `json:"old_path,omitempty"`
	AddedLines map[int]struct{} `json:"-"`
	Patch      string           `json:"-"`
}

// PinnedMember is a member after its refs have been resolved.
type PinnedMember struct {
	ID            string
	Repo          string
	Checkout      string
	From          string
	To            string
	Commit        string
	BaseSHA       string
	HeadSHA       string
	BaseIsEmpty   bool
	Files         []FileChange
	SessionID     string
	Findings      []MemberFinding
	ResumeSession string
}

// MemberFinding is a pass-1 comment stamped with the member that produced it.
type MemberFinding struct {
	MemberFindingID string `json:"member_finding_id"`
	MemberID        string `json:"member_id"`
	Path            string `json:"path,omitempty"`
	StartLine       int    `json:"start_line,omitempty"`
	EndLine         int    `json:"end_line,omitempty"`
	Content         string `json:"content"`
	Severity        string `json:"severity,omitempty"`
	Category        string `json:"category,omitempty"`
}

// Evidence is one side of a contract finding. File and line may be empty when
// the claim is that something is absent.
type Evidence struct {
	MemberID string `json:"member_id"`
	Checkout string `json:"checkout"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Symbol   string `json:"symbol,omitempty"`
	Excerpt  string `json:"excerpt"`
	Role     string `json:"role"`
}

// Finding is one row of the group result.
type Finding struct {
	FindingID        string     `json:"finding_id"`
	FindingType      string     `json:"finding_type"`
	MemberID         string     `json:"member_id"`
	RelatedMemberIDs []string   `json:"related_member_ids"`
	Path             string     `json:"path,omitempty"`
	StartLine        int        `json:"start_line,omitempty"`
	EndLine          int        `json:"end_line,omitempty"`
	Content          string     `json:"content"`
	Severity         string     `json:"severity"`
	Category         string     `json:"category"`
	Confidence       float64    `json:"confidence"`
	FailureScenario  string     `json:"failure_scenario"`
	DeploymentAssume string     `json:"deployment_assumption,omitempty"`
	SourceFindingIDs []string   `json:"source_finding_ids"`
	Evidence         []Evidence `json:"evidence"`
}

// Reconciliation records what happened to one pass-1 finding.
type Reconciliation struct {
	MemberFindingID string `json:"member_finding_id"`
	Action          string `json:"action"`
	FindingID       string `json:"finding_id,omitempty"`
	Reason          string `json:"reason"`
}

// Submission is the contract task's typed result, before engineering accepts it.
type Submission struct {
	ReviewedMemberIDs []string         `json:"reviewed_member_ids"`
	Findings          []Finding        `json:"findings"`
	Reconciliation    []Reconciliation `json:"reconciliation"`
}

// Result is the group result written after both passes succeed.
type Result struct {
	SchemaVersion  string           `json:"schema_version"`
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	AtomicRollout  bool             `json:"atomic_rollout"`
	Members        []ResultMember   `json:"members"`
	Findings       []Finding        `json:"findings"`
	Reconciliation []Reconciliation `json:"reconciliation"`
}

// ResultMember records the pin a member was reviewed at.
type ResultMember struct {
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	BaseSHA   string `json:"base_sha,omitempty"`
	HeadSHA   string `json:"head_sha"`
	SessionID string `json:"session_id,omitempty"`
}

// Preview is the inventory printed before any model call.
type Preview struct {
	Name          string
	Context       string
	AtomicRollout bool
	Members       []PinnedMember
}

// RunError carries the group id so a failed run can be resumed.
type RunError struct {
	ID  string
	Err error
}

func (e *RunError) Error() string {
	if e == nil || e.Err == nil {
		return "group run failed"
	}
	return e.Err.Error()
}

func (e *RunError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
