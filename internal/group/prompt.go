// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"strconv"
	"strings"

	"github.com/alibaba/open-code-review/internal/config/template"
)

// loadGroupTemplate reads the embedded group prompts. Tests replace it to
// cover a load failure without a broken embed.
var loadGroupTemplate = template.LoadGroupDefault

// MemberBackground is the only extra text a member review receives. It does
// not name sibling checkouts. Those paths are not readable from a review.
func MemberBackground(groupName, memberID, feature string) (string, error) {
	prompts, err := loadGroupTemplate()
	if err != nil {
		return "", err
	}
	note := fillPrompt(prompts.MemberBackground, map[string]string{
		"group_name": strconv.Quote(groupName),
		"member_id":  strconv.Quote(memberID),
	})
	if feature == "" {
		return note, nil
	}
	block := fillPrompt(prompts.MemberFeature, map[string]string{"feature": feature})
	return note + "\n\n" + block, nil
}

func contractPrompts() (system, user, empty string, err error) {
	prompts, err := loadGroupTemplate()
	if err != nil {
		return "", "", "", err
	}
	return prompts.ContractSystem, prompts.ContractUser, prompts.EmptyResponse, nil
}

// fillPrompt substitutes {{name}} tokens. Replacement text is not scanned
// again, so a member id that itself contains a placeholder stays quoted.
func fillPrompt(text string, values map[string]string) string {
	oldnew := make([]string, 0, len(values)*2)
	for key, value := range values {
		oldnew = append(oldnew, "{{"+key+"}}", value)
	}
	return strings.NewReplacer(oldnew...).Replace(text)
}
