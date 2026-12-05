# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Console script that execs the native CLI.

``ocr --install`` with no other arguments resolves the bundled binary and
prints its path. An editable install with no bundled binary downloads the
pinned release instead. Every other invocation replaces this process on Unix
so signals reach the CLI directly. Windows has no reliable exec, so the
wrapper waits and returns the CLI exit code.
"""

from __future__ import annotations

import os
import subprocess
import sys

from opencodereview.binary import resolve_binary
from opencodereview.errors import OCRError


def main(argv: list[str] | None = None) -> int:
    args = list(sys.argv[1:] if argv is None else argv)
    if args == ["--install"]:
        try:
            print(resolve_binary())
        except OCRError as exc:
            print(f"[ERROR] {exc}", file=sys.stderr)
            return 1
        return 0
    try:
        binary = resolve_binary()
    except OCRError as exc:
        print(f"[ERROR] {exc}", file=sys.stderr)
        return 1
    return _spawn(binary, args)


def _spawn(binary: str, args: list[str], *, windows: bool | None = None) -> int:
    if windows if windows is not None else os.name == "nt":
        completed = subprocess.run([binary, *args])
        return int(completed.returncode)
    try:
        os.execv(binary, [binary, *args])
    except OSError as exc:
        print(f"[ERROR] Failed to start {binary}: {exc}", file=sys.stderr)
        return 1
    return 1
