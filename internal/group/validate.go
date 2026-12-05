// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"fmt"
	"sort"
	"strings"
)

const (
	maxContent = 12000
	maxExcerpt = 4000
	maxReason  = 2000
)

var (
	findingTypes = map[string]struct{}{"member": {}, "cross_member": {}}
	severities   = map[string]struct{}{"critical": {}, "high": {}, "medium": {}, "low": {}}
	categories   = map[string]struct{}{
		"bug": {}, "security": {}, "performance": {}, "maintainability": {},
		"test": {}, "style": {}, "documentation": {}, "other": {},
	}
	roles = map[string]struct{}{
		"producer": {}, "consumer": {}, "schema": {}, "config": {}, "rollout": {}, "other": {},
	}
	actions = map[string]struct{}{
		"preserved": {}, "merged": {}, "rejected_duplicate": {}, "rejected_invalid": {},
	}
)

// Validate checks a contract submission against the pinned diffs. The model
// proposes anchors. This accepts a line only when it is an added line in that
// member's diff.
func Validate(members []PinnedMember, findings []MemberFinding, sub Submission) error {
	if len(sub.Findings) > MaxFindings {
		return fmt.Errorf("too many findings")
	}
	byID := make(map[string]PinnedMember, len(members))
	for _, member := range members {
		byID[member.ID] = member
	}
	if err := exactIDs("reviewed_member_ids", sub.ReviewedMemberIDs, byID); err != nil {
		return err
	}

	expected := make(map[string]MemberFinding, len(findings))
	for _, finding := range findings {
		if _, ok := expected[finding.MemberFindingID]; ok {
			return fmt.Errorf("duplicate member finding id %s", finding.MemberFindingID)
		}
		expected[finding.MemberFindingID] = finding
	}

	finalIDs := make(map[string]Finding, len(sub.Findings))
	for i, finding := range sub.Findings {
		if err := validateFinding(byID, expected, finding); err != nil {
			return fmt.Errorf("findings[%d]: %w", i, err)
		}
		if _, ok := finalIDs[finding.FindingID]; ok {
			return fmt.Errorf("duplicate finding id %s", finding.FindingID)
		}
		finalIDs[finding.FindingID] = finding
	}

	seen := make(map[string]struct{}, len(sub.Reconciliation))
	if len(sub.Reconciliation) != len(expected) {
		return fmt.Errorf("reconciliation must account for every member finding%s", missingFindings(expected, sub.Reconciliation))
	}
	for i, item := range sub.Reconciliation {
		if err := validateReconciliation(item, expected, finalIDs); err != nil {
			return fmt.Errorf("reconciliation[%d]: %w", i, err)
		}
		if _, ok := seen[item.MemberFindingID]; ok {
			return fmt.Errorf("member finding %s reconciled twice", item.MemberFindingID)
		}
		seen[item.MemberFindingID] = struct{}{}
	}
	return nil
}

func exactIDs(field string, got []string, want map[string]PinnedMember) error {
	if len(got) != len(want) {
		return fmt.Errorf("%s must name every member", field)
	}
	seen := make(map[string]struct{}, len(got))
	for _, id := range got {
		if _, ok := want[id]; !ok {
			return fmt.Errorf("%s names unknown member %s", field, id)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("%s repeats %s", field, id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validateFinding(members map[string]PinnedMember, sources map[string]MemberFinding, finding Finding) error {
	if finding.FindingID == "" || strings.ContainsAny(finding.FindingID, " \r\n") {
		return fmt.Errorf("finding_id is required")
	}
	if _, ok := findingTypes[finding.FindingType]; !ok {
		return fmt.Errorf("finding_type %q is not allowed", finding.FindingType)
	}
	member, ok := members[finding.MemberID]
	if !ok {
		return unknownPrimary(finding.MemberID, members)
	}
	if _, ok := severities[finding.Severity]; !ok {
		return fmt.Errorf("severity %q is not allowed", finding.Severity)
	}
	if _, ok := categories[finding.Category]; !ok {
		return fmt.Errorf("category %q is not allowed", finding.Category)
	}
	if strings.TrimSpace(finding.Content) == "" || len(finding.Content) > maxContent {
		return fmt.Errorf("content is required and must be at most %d characters", maxContent)
	}
	if strings.TrimSpace(finding.FailureScenario) == "" || len(finding.FailureScenario) > maxExcerpt {
		return fmt.Errorf("failure_scenario is required")
	}
	if finding.Confidence < MinConfidence || finding.Confidence > 1 {
		return fmt.Errorf("confidence must be between %.2f and 1", MinConfidence)
	}
	if err := validateAnchor(member, finding.Path, finding.StartLine, finding.EndLine); err != nil {
		return err
	}
	if err := validateRelations(members, finding); err != nil {
		return err
	}
	if err := validateSources(sources, finding); err != nil {
		return err
	}
	return validateEvidence(members, finding)
}

func unknownPrimary(id string, members map[string]PinnedMember) error {
	list := memberIDListFromMap(members)
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("unknown primary member: member_id is required; copy one of: %s", list)
	}
	return fmt.Errorf("unknown primary member %s; copy one of: %s", id, list)
}

func missingFindings(expected map[string]MemberFinding, got []Reconciliation) string {
	seen := make(map[string]struct{}, len(got))
	for _, item := range got {
		seen[item.MemberFindingID] = struct{}{}
	}
	var missing []string
	for id := range expected {
		if _, ok := seen[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	sort.Strings(missing)
	return "; missing " + strings.Join(missing, ", ")
}

func validateAnchor(member PinnedMember, path string, start, end int) error {
	if path == "" && start == 0 && end == 0 {
		return nil
	}
	if path == "" || start <= 0 {
		return fmt.Errorf("an anchor needs a path and a line, or neither")
	}
	if end == 0 {
		end = start
	}
	if end < start {
		return fmt.Errorf("end_line precedes start_line")
	}
	rel, err := safeRel(path)
	if err != nil {
		return err
	}
	file, ok := fileByPath(member, rel)
	if !ok {
		return fmt.Errorf("anchor %s is outside the member diff", rel)
	}
	for line := start; line <= end; line++ {
		if _, ok := file.AddedLines[line]; !ok {
			return fmt.Errorf("anchor line %d is not an added line in %s", line, rel)
		}
	}
	return nil
}

func validateRelations(members map[string]PinnedMember, finding Finding) error {
	seen := map[string]struct{}{}
	for _, id := range finding.RelatedMemberIDs {
		if id == finding.MemberID {
			return fmt.Errorf("related members cannot include the primary member")
		}
		if _, ok := members[id]; !ok {
			return fmt.Errorf("unknown related member %s", id)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("related member %s is repeated", id)
		}
		seen[id] = struct{}{}
	}
	switch finding.FindingType {
	case "cross_member":
		if len(finding.RelatedMemberIDs) == 0 {
			return fmt.Errorf("a cross-member finding needs a related member")
		}
	case "member":
		if len(finding.RelatedMemberIDs) != 0 {
			return fmt.Errorf("a member finding cannot name related members")
		}
	}
	return nil
}

func validateSources(sources map[string]MemberFinding, finding Finding) error {
	if finding.FindingType == "member" && len(finding.SourceFindingIDs) == 0 {
		return fmt.Errorf("a member finding must cite a pass-1 finding")
	}
	seen := map[string]struct{}{}
	for _, id := range finding.SourceFindingIDs {
		source, ok := sources[id]
		if !ok {
			return fmt.Errorf("unknown member finding %s", id)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("source finding %s is repeated", id)
		}
		seen[id] = struct{}{}
		if finding.FindingType == "member" && source.MemberID != finding.MemberID {
			return fmt.Errorf("member finding cites %s from another member", id)
		}
	}
	return nil
}

func validateEvidence(members map[string]PinnedMember, finding Finding) error {
	if len(finding.Evidence) == 0 {
		return fmt.Errorf("evidence is required")
	}
	covered := map[string]struct{}{}
	for i, evidence := range finding.Evidence {
		member, ok := members[evidence.MemberID]
		if !ok {
			return fmt.Errorf("evidence[%d]: unknown member %s", i, evidence.MemberID)
		}
		if evidence.Checkout != member.Checkout {
			return fmt.Errorf("evidence[%d]: checkout does not match %s", i, member.ID)
		}
		if _, ok := roles[evidence.Role]; !ok {
			return fmt.Errorf("evidence[%d]: role %q is not allowed", i, evidence.Role)
		}
		if strings.TrimSpace(evidence.Excerpt) == "" || len(evidence.Excerpt) > maxExcerpt {
			return fmt.Errorf("evidence[%d]: excerpt is required", i)
		}
		if evidence.File != "" {
			if _, err := safeRel(evidence.File); err != nil {
				return fmt.Errorf("evidence[%d]: %w", i, err)
			}
		}
		covered[evidence.MemberID] = struct{}{}
	}
	involved := append([]string{finding.MemberID}, finding.RelatedMemberIDs...)
	for _, id := range involved {
		if _, ok := covered[id]; !ok {
			return fmt.Errorf("missing evidence for %s", id)
		}
	}
	return nil
}

func validateReconciliation(item Reconciliation, sources map[string]MemberFinding, finals map[string]Finding) error {
	if _, ok := sources[item.MemberFindingID]; !ok {
		return fmt.Errorf("unknown member finding %s", item.MemberFindingID)
	}
	if _, ok := actions[item.Action]; !ok {
		return fmt.Errorf("action %q is not allowed", item.Action)
	}
	if strings.TrimSpace(item.Reason) == "" || len(item.Reason) > maxReason {
		return fmt.Errorf("reason is required")
	}
	if item.Action == "rejected_invalid" {
		if item.FindingID != "" {
			return fmt.Errorf("rejected_invalid cannot name a final finding")
		}
		for _, finding := range finals {
			for _, source := range finding.SourceFindingIDs {
				if source == item.MemberFindingID {
					return fmt.Errorf("rejected finding %s is still cited", item.MemberFindingID)
				}
			}
		}
		return nil
	}
	finding, ok := finals[item.FindingID]
	if !ok {
		return fmt.Errorf("final finding %s is missing", item.FindingID)
	}
	for _, source := range finding.SourceFindingIDs {
		if source == item.MemberFindingID {
			return nil
		}
	}
	return fmt.Errorf("final finding %s does not cite %s", item.FindingID, item.MemberFindingID)
}
