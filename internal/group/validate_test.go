// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"strings"
	"testing"
)

func twoMembers() ([]PinnedMember, []MemberFinding) {
	members := []PinnedMember{
		{
			ID: "subs", Checkout: "subs",
			Files: []FileChange{{
				Path:       "api.go",
				AddedLines: map[int]struct{}{4: {}, 5: {}},
			}},
		},
		{ID: "telco", Checkout: "telco", Files: []FileChange{{
			Path:       "client.go",
			AddedLines: map[int]struct{}{2: {}},
		}}},
	}
	findings := []MemberFinding{{
		MemberFindingID: "subs:0",
		MemberID:        "subs",
		Path:            "api.go",
		StartLine:       4,
		Content:         "nil check",
	}}
	return members, findings
}

func validSubmission() Submission {
	return Submission{
		ReviewedMemberIDs: []string{"subs", "telco"},
		Findings: []Finding{{
			FindingID:        "f1",
			FindingType:      "cross_member",
			MemberID:         "subs",
			RelatedMemberIDs: []string{"telco"},
			Path:             "api.go",
			StartLine:        4,
			EndLine:          5,
			Content:          "Telco sends plan_id. Subscription requires planId.",
			Severity:         "high",
			Category:         "bug",
			Confidence:       0.9,
			FailureScenario:  "Telco deploys and onboarding calls fail to decode.",
			SourceFindingIDs: []string{"subs:0"},
			Evidence: []Evidence{
				{MemberID: "subs", Checkout: "subs", File: "api.go", Line: 4, Excerpt: "PlanID int", Role: "producer"},
				{MemberID: "telco", Checkout: "telco", File: "client.go", Line: 2, Excerpt: "plan_id", Role: "consumer"},
			},
		}},
		Reconciliation: []Reconciliation{{
			MemberFindingID: "subs:0",
			Action:          "merged",
			FindingID:       "f1",
			Reason:          "The local nil check is part of the contract mismatch.",
		}},
	}
}

func TestValidate_AcceptsCrossMemberFinding(t *testing.T) {
	members, findings := twoMembers()
	if err := Validate(members, findings, validSubmission()); err != nil {
		t.Fatal(err)
	}
}

func TestValidate_Rejects(t *testing.T) {
	members, findings := twoMembers()
	cases := []struct {
		name   string
		mutate func(*Submission)
		want   string
	}{
		{"missing member", func(s *Submission) { s.ReviewedMemberIDs = []string{"subs"} }, "every member"},
		{"anchor not added", func(s *Submission) { s.Findings[0].StartLine = 3 }, "not an added line"},
		{"anchor outside diff", func(s *Submission) { s.Findings[0].Path = "other.go" }, "outside the member diff"},
		{"invented line", func(s *Submission) {
			s.Findings[0].Path = "api.go"
			s.Findings[0].StartLine = 9
			s.Findings[0].EndLine = 9
		}, "not an added line"},
		{"half anchor", func(s *Submission) { s.Findings[0].Path = ""; s.Findings[0].StartLine = 4 }, "path and a line"},
		{"no related", func(s *Submission) { s.Findings[0].RelatedMemberIDs = nil }, "related member"},
		{"missing evidence", func(s *Submission) { s.Findings[0].Evidence = s.Findings[0].Evidence[:1] }, "missing evidence"},
		{"wrong checkout", func(s *Submission) { s.Findings[0].Evidence[1].Checkout = "other" }, "checkout"},
		{"low confidence", func(s *Submission) { s.Findings[0].Confidence = 0.4 }, "confidence"},
		{"bad category", func(s *Submission) { s.Findings[0].Category = "nit" }, "category"},
		{"dropped finding", func(s *Submission) { s.Reconciliation = nil }, "every member finding"},
		{"rejected still cited", func(s *Submission) {
			s.Reconciliation[0].Action = "rejected_invalid"
			s.Reconciliation[0].FindingID = ""
		}, "still cited"},
		{"unknown source", func(s *Submission) { s.Findings[0].SourceFindingIDs = []string{"nope"} }, "unknown member finding"},
		{"path escape", func(s *Submission) { s.Findings[0].Path = "../api.go" }, "escapes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sub := validSubmission()
			tc.mutate(&sub)
			err := Validate(members, findings, sub)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidate_UnanchoredDiscussion(t *testing.T) {
	members, findings := twoMembers()
	sub := validSubmission()
	sub.Findings[0].Path = ""
	sub.Findings[0].StartLine = 0
	sub.Findings[0].EndLine = 0
	if err := Validate(members, findings, sub); err != nil {
		t.Fatal(err)
	}
}

func TestValidate_MemberFindingCannotClaimRelated(t *testing.T) {
	members, findings := twoMembers()
	sub := validSubmission()
	sub.Findings[0].FindingType = "member"
	err := Validate(members, findings, sub)
	if err == nil || !strings.Contains(err.Error(), "cannot name related") {
		t.Fatalf("error = %v", err)
	}
}
