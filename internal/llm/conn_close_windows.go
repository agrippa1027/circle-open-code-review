//go:build windows

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import "net"

// watchSocketClose is a no-op on Windows. The HTTP/2 ping health check still
// closes a connection that has stopped receiving frames; polling a duplicated
// socket is unix-only.
func watchSocketClose(net.Conn, <-chan struct{}, func()) {}
