// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package llm

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"
)

func TestCloseWatchTransport_ClosedConnFailsFast(t *testing.T) {
	peer, local := tcpPair(t)
	defer peer.Close()
	held := &holdTransport{conn: local}
	client := &http.Client{Transport: &closeWatchTransport{base: held}}
	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	go func() {
		time.Sleep(50 * time.Millisecond)
		peer.Close()
	}()
	_, err = client.Do(req)
	if !errors.Is(err, errConnectionClosed) {
		t.Fatalf("error = %v, want connection closed", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("closed connection returned in %s, want well under the request timeout", elapsed)
	}
}

func TestCloseWatchTransport_ResponseCloseIsNotAFailure(t *testing.T) {
	peer, local := tcpPair(t)
	defer peer.Close()
	held := &holdTransport{conn: local, respond: true}
	client := &http.Client{Transport: &closeWatchTransport{base: held}}
	req, err := http.NewRequest(http.MethodGet, "https://example.com/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		peer.Close()
	}()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "ok" {
		t.Fatalf("body = %q, %v", body, err)
	}
}

func TestCloseWatchTransport_StaleConnDoesNotCancelRetry(t *testing.T) {
	stalePeer, staleLocal := tcpPair(t)
	_, liveLocal := tcpPair(t)
	_ = stalePeer.Close()
	held := &holdTransport{conn: liveLocal, respond: true, stale: staleLocal}
	client := &http.Client{Transport: &closeWatchTransport{base: held}}
	req, err := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "ok" {
		t.Fatalf("body = %q, %v", body, err)
	}
}

func TestCloseWatchTransport_NormalHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)
	base := srv.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client := &http.Client{Transport: &closeWatchTransport{base: base}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "ok" || resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %q err = %v", resp.StatusCode, body, err)
	}
}

type holdTransport struct {
	conn    net.Conn
	stale   net.Conn
	respond bool
}

func (h *holdTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	trace := httptrace.ContextClientTrace(req.Context())
	if trace != nil && trace.GotConn != nil && h.stale != nil {
		trace.GotConn(httptrace.GotConnInfo{Conn: h.stale})
	}
	if trace != nil && trace.GotConn != nil {
		trace.GotConn(httptrace.GotConnInfo{Conn: h.conn})
	}
	if h.respond {
		if trace != nil && trace.GotFirstResponseByte != nil {
			trace.GotFirstResponseByte()
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(connCloseGrace + 300*time.Millisecond):
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	}
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server, client
}
