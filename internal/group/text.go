// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"fmt"
	"strings"
)

// FormatPreview renders the pin and the changed files. It does not include
// diff contents.
func FormatPreview(preview *Preview) string {
	if preview == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "group %s\n", preview.Name)
	fmt.Fprintf(&b, "atomic_rollout %t\n", preview.AtomicRollout)
	if preview.Context != "" {
		fmt.Fprintf(&b, "context %s\n", oneLine(preview.Context))
	}
	for _, member := range preview.Members {
		fmt.Fprintf(&b, "\nmember %s\n", member.ID)
		fmt.Fprintf(&b, "  repo %s\n", member.Repo)
		if member.BaseSHA != "" {
			fmt.Fprintf(&b, "  base %s\n", member.BaseSHA)
		}
		fmt.Fprintf(&b, "  head %s\n", member.HeadSHA)
		if len(member.Files) == 0 {
			b.WriteString("  files none\n")
			continue
		}
		b.WriteString("  files\n")
		for _, file := range member.Files {
			fmt.Fprintf(&b, "    %s\n", file.Path)
		}
	}
	return b.String()
}

// FormatResult renders findings without the full evidence excerpts.
func FormatResult(result *Result) string {
	if result == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "group %s\n", result.Name)
	fmt.Fprintf(&b, "id %s\n", result.ID)
	fmt.Fprintf(&b, "findings %d\n", len(result.Findings))
	for _, finding := range result.Findings {
		fmt.Fprintf(&b, "\n%s %s %s\n", finding.FindingType, finding.Severity, finding.FindingID)
		fmt.Fprintf(&b, "  member %s\n", finding.MemberID)
		if len(finding.RelatedMemberIDs) > 0 {
			fmt.Fprintf(&b, "  related %s\n", strings.Join(finding.RelatedMemberIDs, ", "))
		}
		if finding.Path != "" {
			fmt.Fprintf(&b, "  %s:%d\n", finding.Path, finding.StartLine)
		}
		fmt.Fprintf(&b, "  %s\n", oneLine(finding.Content))
	}
	return b.String()
}

func oneLine(text string) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.Join(strings.Fields(text), " ")
}
