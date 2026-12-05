// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package stdout

import (
	"io"
	"os"
	"sync"
)

var (
	w          io.Writer = os.Stdout
	mu         sync.RWMutex
	quietDepth int
	quietSaved io.Writer
)

// Writer returns the current progress writer, possibly styled, redirected or discarded.
func Writer() io.Writer {
	mu.RLock()
	defer mu.RUnlock()
	return w
}

// Quiet replaces stdout with io.Discard and returns a cleanup function.
// Usage:
//
//	defer stdout.Quiet()()
//
// Overlapping calls are counted. Output stays discarded until the last
// cleanup runs, and a cleanup is safe to call more than once. Swap is still
// single-goroutine: do not Swap while another goroutine holds Quiet.
func Quiet() func() {
	mu.Lock()
	if quietDepth == 0 {
		quietSaved = w
		w = io.Discard
	}
	quietDepth++
	mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			if quietDepth == 0 {
				return
			}
			quietDepth--
			if quietDepth == 0 {
				w = quietSaved
				quietSaved = nil
			}
		})
	}
}

// Swap replaces the stdout writer with replacement and returns a restore
// function. It lets tests capture output written through Writer(), and lets
// callers redirect progress output to another stream (e.g. os.Stderr) so a
// structured document can own stdout alone.
// Usage:
//
//	var buf bytes.Buffer
//	defer stdout.Swap(&buf)()
//
// Like Quiet, Swap acquires the package mutex for memory safety, but concurrent
// swaps from multiple goroutines produce non-deterministic restore ordering.
// Keep swapping and restoring on a single goroutine.
func Swap(replacement io.Writer) func() {
	mu.Lock()
	old := w
	w = replacement
	mu.Unlock()
	return func() {
		mu.Lock()
		w = old
		mu.Unlock()
	}
}
