//go:build unix && !linux

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import "golang.org/x/sys/unix"

// Peer close surfaces as POLLHUP on these kernels. POLLIN is not a substitute:
// an HTTP/2 control frame makes the socket readable before any response byte.
const waitConnClosedEvents = unix.POLLHUP | unix.POLLERR
