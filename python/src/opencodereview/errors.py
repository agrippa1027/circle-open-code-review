# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Errors raised by the OpenCodeReview Python wrapper."""

from __future__ import annotations


class OCRError(Exception):
    """Base error for the OpenCodeReview wrapper."""


class BinaryError(OCRError):
    """The CLI binary could not be located, downloaded, or verified."""


class CLIError(OCRError):
    """The CLI exited non-zero, timed out, or wrote output that was not JSON.

    ``command`` is the argument list without the binary path, so a log of the
    exception does not include a home-directory path. ``parsed`` is set when
    stdout was a JSON object despite the failure, so a caller can inspect a
    partial result. The exit code remains the CLI's success contract: a
    budget-only partial review can exit 0 and is returned, not raised.
    """

    def __init__(
        self,
        message: str,
        *,
        returncode: int,
        command: list[str],
        stdout: str = "",
        stderr: str = "",
        parsed: dict | None = None,
    ) -> None:
        super().__init__(message)
        self.returncode = returncode
        self.command = command
        self.stdout = stdout
        self.stderr = stderr
        self.parsed = parsed


class CLITimeout(CLIError):
    """The CLI did not finish before the process timeout."""
