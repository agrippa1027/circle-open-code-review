//go:build linux

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestWaitConnClosedEventsIncludesReadHangup(t *testing.T) {
	if waitConnClosedEvents&unix.POLLRDHUP == 0 {
		t.Fatal("linux peer FIN is reported as POLLRDHUP, not POLLHUP")
	}
}
