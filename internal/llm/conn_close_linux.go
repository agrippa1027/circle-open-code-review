//go:build linux

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import "golang.org/x/sys/unix"

// A peer FIN leaves the local socket in CLOSE_WAIT. Linux reports that as
// POLLRDHUP, not POLLHUP, and only if POLLRDHUP was requested.
const waitConnClosedEvents = unix.POLLHUP | unix.POLLERR | unix.POLLRDHUP
