// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"
)

// errConnectionClosed is returned when the TCP connection closes before any
// response byte arrives. The HTTP stack can miss that close and sit on a
// condition wait until the request timeout; canceling here is what unblocks it.
var errConnectionClosed = errors.New("LLM connection closed before a response")

// connCloseGrace lets a response that arrives with the peer's FIN be parsed
// before the close is treated as a failure. A hang has no response byte in
// this window.
const connCloseGrace = 500 * time.Millisecond

// closeWatchTransport cancels an in-flight request when its TCP connection
// closes and no response byte has arrived. A completed response is left alone:
// servers often close after sending it.
type closeWatchTransport struct {
	base http.RoundTripper
}

func (t *closeWatchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	stop := make(chan struct{})
	var stopOnce sync.Once
	endWatch := func() { stopOnce.Do(func() { close(stop) }) }
	finish := func() {
		endWatch()
		cancel(nil)
	}

	var gotResponse atomic.Bool
	// Transport may discard a stale pooled conn and dial again. Only the latest
	// GotConn may cancel; the abandoned socket is already closed and would
	// otherwise abort the healthy retry.
	var connID atomic.Uint64
	trace := traceWithCloseWatch(httptrace.ContextClientTrace(req.Context()), func(conn net.Conn) {
		id := connID.Add(1)
		watchSocketClose(conn, stop, func() {
			if connID.Load() == id && !gotResponse.Load() {
				cancel(errConnectionClosed)
			}
		})
	}, func() {
		gotResponse.Store(true)
	})
	resp, err := base.RoundTrip(req.WithContext(httptrace.WithClientTrace(ctx, trace)))
	if err != nil {
		finish()
		if errors.Is(context.Cause(ctx), errConnectionClosed) {
			return nil, errConnectionClosed
		}
		return nil, err
	}
	// Headers are in. The caller still reads the body on this context, including
	// a streamed completion, so cancel only when that read is finished.
	if resp.Body == nil {
		finish()
		return resp, nil
	}
	resp.Body = &watchBody{ReadCloser: resp.Body, finish: finish}
	return resp, nil
}

// watchBody releases the close watch when the response body is closed.
// RoundTrip returns at the headers; canceling then would abort the body read.
type watchBody struct {
	io.ReadCloser
	once   sync.Once
	finish func()
}

func (b *watchBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.finish)
	return err
}

func httpTransport(c *http.Client) (*http.Transport, bool) {
	if c == nil {
		return nil, false
	}
	tr := c.Transport
	if wrapped, ok := tr.(*closeWatchTransport); ok {
		tr = wrapped.base
	}
	base, ok := tr.(*http.Transport)
	return base, ok
}

func traceWithCloseWatch(parent *httptrace.ClientTrace, onConn func(net.Conn), onResponse func()) *httptrace.ClientTrace {
	trace := &httptrace.ClientTrace{}
	if parent != nil {
		*trace = *parent
	}
	gotConn := trace.GotConn
	trace.GotConn = func(info httptrace.GotConnInfo) {
		if gotConn != nil {
			gotConn(info)
		}
		if info.Conn != nil {
			onConn(info.Conn)
		}
	}
	gotByte := trace.GotFirstResponseByte
	trace.GotFirstResponseByte = func() {
		if gotByte != nil {
			gotByte()
		}
		onResponse()
	}
	return trace
}
