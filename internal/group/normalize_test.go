// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alibaba/open-code-review/internal/llm"
)

func TestRepair_PrimaryMemberAlias(t *testing.T) {
	members, findings := twoMembers()
	raw := submissionWithout(t, "member_id", "primary_member", "subs")
	sub, err := parseSubmission(raw)
	if err != nil {
		t.Fatal(err)
	}
	repairSubmission(members, findings, &sub)
	if err := Validate(members, findings, sub); err != nil {
		t.Fatal(err)
	}
	if sub.Findings[0].MemberID != "subs" {
		t.Fatalf("member_id = %q", sub.Findings[0].MemberID)
	}
}

func TestRepair_InfersBlankMemberFromSource(t *testing.T) {
	members, findings := twoMembers()
	raw := submissionWithout(t, "member_id", "", "")
	sub, err := parseSubmission(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Findings[0].MemberID != "" {
		t.Fatalf("alias fill leaked into a blank id: %q", sub.Findings[0].MemberID)
	}
	repairSubmission(members, findings, &sub)
	if err := Validate(members, findings, sub); err != nil {
		t.Fatal(err)
	}
	if sub.Findings[0].MemberID != "subs" {
		t.Fatalf("member_id = %q, want subs", sub.Findings[0].MemberID)
	}
}

func TestRepair_MapsProjectTail(t *testing.T) {
	members, findings := twoMembers()
	members[0].ID = "m0-cxos-subscription"
	members[0].Checkout = "m0-cxos-subscription"
	members[0].Repo = "/tmp/cxos-subscription"
	findings[0].MemberID = "m0-cxos-subscription"
	findings[0].MemberFindingID = "m0-cxos-subscription:0"
	sub := validSubmission()
	sub.ReviewedMemberIDs = []string{"cxos-subscription", "telco"}
	sub.Findings[0].MemberID = "cxos-subscription"
	sub.Findings[0].SourceFindingIDs = []string{"m0-cxos-subscription:0"}
	sub.Findings[0].Evidence[0].MemberID = "cxos-subscription"
	sub.Findings[0].Evidence[0].Checkout = "wrong"
	sub.Reconciliation[0].MemberFindingID = "m0-cxos-subscription:0"
	repairSubmission(members, findings, &sub)
	if err := Validate(members, findings, sub); err != nil {
		t.Fatal(err)
	}
	if sub.Findings[0].MemberID != "m0-cxos-subscription" {
		t.Fatalf("member_id = %q", sub.Findings[0].MemberID)
	}
	if sub.Findings[0].Evidence[0].Checkout != "m0-cxos-subscription" {
		t.Fatalf("checkout = %q", sub.Findings[0].Evidence[0].Checkout)
	}
}

func TestRepair_LeavesAmbiguousMemberBlank(t *testing.T) {
	members, _ := twoMembers()
	sub := validSubmission()
	sub.Findings[0].MemberID = ""
	sub.Findings[0].SourceFindingIDs = nil
	sub.Findings[0].Evidence = nil
	sub.Findings[0].RelatedMemberIDs = nil
	repairSubmission(members, nil, &sub)
	if sub.Findings[0].MemberID != "" {
		t.Fatalf("inferred %q from nothing", sub.Findings[0].MemberID)
	}
	err := Validate(members, nil, sub)
	if err == nil || !strings.Contains(err.Error(), "copy one of: subs, telco") {
		t.Fatalf("error = %v", err)
	}
}

func TestContractLLM_AcceptsAliasWithoutAnotherRound(t *testing.T) {
	members, findings := twoMembers()
	req := contractReq(t.TempDir())
	req.Members = members
	req.Findings = findings
	client := &scriptedLLM{responses: []*llm.ChatResponse{
		toolResponse("1", "submit_group_review", submissionWithout(t, "member_id", "primary_member", "subs")),
	}}
	got, err := (ContractLLM{Client: client}).Review(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 {
		t.Fatalf("model calls = %d, want 1", len(client.requests))
	}
	if got.Findings[0].MemberID != "subs" {
		t.Fatalf("member_id = %q", got.Findings[0].MemberID)
	}
	var schema string
	for _, tool := range client.requests[0].Tools {
		if tool.Function.Name != "submit_group_review" {
			continue
		}
		raw, _ := json.Marshal(tool.Function.Parameters)
		schema = string(raw) + tool.Function.Description
	}
	if !strings.Contains(schema, "subs") || !strings.Contains(schema, "member_id") {
		t.Fatalf("submit schema = %s", schema)
	}
}

func TestContractPacket_IncludesDiffSoTheModelNeedNotRead(t *testing.T) {
	req := contractReq(t.TempDir())
	req.Members[0].Files = []FileChange{{Path: "api.go", Patch: "@@ -1 +1 @@\n+PlanID int\n"}}
	packet := contractPacket(req)
	if !strings.Contains(packet, "member_id") || !strings.Contains(packet, "PlanID int") {
		t.Fatalf("packet = %s", packet)
	}
}

func submissionWithout(t *testing.T, drop, alias, aliasValue string) string {
	t.Helper()
	raw, err := json.Marshal(validSubmission())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	finding := doc["findings"].([]any)[0].(map[string]any)
	if drop != "" {
		delete(finding, drop)
	}
	if alias != "" {
		finding[alias] = aliasValue
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
