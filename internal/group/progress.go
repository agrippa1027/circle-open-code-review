// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package group

import (
	"fmt"
	"io"
	"os"
	"sync"
)

// progressOut is stderr so a contract call is visible even when member reviews
// have discarded stdout. Tests replace it.
var (
	progressMu  sync.Mutex
	progressOut io.Writer = os.Stderr
)

func logProgress(format string, args ...any) {
	progressMu.Lock()
	defer progressMu.Unlock()
	fmt.Fprintf(progressOut, "[ocr] "+format+"\n", args...)
}
