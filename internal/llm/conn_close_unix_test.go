//go:build unix

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestDupConnSetsCloexec(t *testing.T) {
	_, local := tcpPair(t)
	fd, ok := dupConn(local)
	if !ok {
		t.Fatal("dup failed")
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	if err != nil {
		t.Fatal(err)
	}
	if flags&unix.FD_CLOEXEC == 0 {
		t.Fatal("duplicated socket is inherited across exec")
	}
}
