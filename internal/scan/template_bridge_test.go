// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package scan

import (
	"testing"

	"github.com/alibaba/open-code-review/internal/config/template"
)

func TestToLoopTemplateCopiesFinalRound(t *testing.T) {
	scanTpl, err := template.LoadScanDefault()
	if err != nil {
		t.Fatal(err)
	}
	got := toLoopTemplate(*scanTpl)
	if got.FinalRound == nil || len(got.FinalRound.Messages) == 0 {
		t.Fatal("scan final round was not copied onto the review runner template")
	}
	if got.FinalRound.Messages[0].Content != scanTpl.FinalRound.Messages[0].Content {
		t.Fatal("copied final round does not match the scan template")
	}
}
