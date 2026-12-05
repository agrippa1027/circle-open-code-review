//go:build unix

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import (
	"net"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// watchSocketClose reports a peer close that the HTTP stack is not reading.
// It polls a duplicate of the socket so the watch cannot consume response
// bytes or change the connection the request is using.
func watchSocketClose(conn net.Conn, stop <-chan struct{}, onClose func()) {
	fd, ok := dupConn(conn)
	if !ok {
		return
	}
	go func() {
		defer unix.Close(fd)
		if !waitConnClosed(fd, stop) {
			return
		}
		timer := time.NewTimer(connCloseGrace)
		defer timer.Stop()
		select {
		case <-stop:
		case <-timer.C:
			onClose()
		}
	}()
}

func dupConn(conn net.Conn) (int, bool) {
	rc, ok := rawConn(conn)
	if !ok {
		return 0, false
	}
	var dup int
	var dupErr error
	err := rc.Control(func(fd uintptr) {
		// F_DUPFD_CLOEXEC is atomic. Dup plus a later CloseOnExec races with
		// fork, and git is exec'd while other requests still hold a socket.
		dup, dupErr = unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 0)
	})
	if err != nil || dupErr != nil {
		return 0, false
	}
	return dup, true
}

func rawConn(conn net.Conn) (syscall.RawConn, bool) {
	for conn != nil {
		if sc, ok := conn.(syscall.Conn); ok {
			rc, err := sc.SyscallConn()
			if err != nil {
				return nil, false
			}
			return rc, true
		}
		type netConner interface{ NetConn() net.Conn }
		next, ok := conn.(netConner)
		if !ok {
			return nil, false
		}
		conn = next.NetConn()
	}
	return nil, false
}

func waitConnClosed(fd int, stop <-chan struct{}) bool {
	pfd := []unix.PollFd{{
		Fd:     int32(fd),
		Events: waitConnClosedEvents,
	}}
	for {
		n, err := unix.Poll(pfd, 200)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return false
		}
		select {
		case <-stop:
			return false
		default:
		}
		// POLLNVAL is reported even when it is not requested.
		if n > 0 && pfd[0].Revents&(waitConnClosedEvents|unix.POLLNVAL) != 0 {
			return true
		}
	}
}
