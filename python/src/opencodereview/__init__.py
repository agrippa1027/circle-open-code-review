# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Python API for the OpenCodeReview CLI.

The distribution name on PyPI is ``circles-open-code-review``. Import this
package as ``opencodereview``. A wheel from PyPI contains the CLI binary for
that platform, so the first call does not download anything. An editable
install with no bundled binary downloads the pinned release instead.
``review`` and ``scan`` need a configured model provider; ``delegate`` does not.
"""

from __future__ import annotations

import threading
from collections.abc import Sequence

from opencodereview._version import __version__
from opencodereview.binary import resolve_binary
from opencodereview.client import Client
from opencodereview.errors import BinaryError, CLIError, CLITimeout, OCRError
from opencodereview.models import (
    KNOWN_STATUSES,
    Comment,
    DelegatePreview,
    DelegateRules,
    Preview,
    ReviewResult,
    Summary,
)

__all__ = [
    "BinaryError",
    "CLIError",
    "CLITimeout",
    "Client",
    "Comment",
    "DelegatePreview",
    "DelegateRules",
    "KNOWN_STATUSES",
    "OCRError",
    "Preview",
    "ReviewResult",
    "Summary",
    "__version__",
    "configure",
    "delegate_preview",
    "delegate_rules",
    "install",
    "group_preview",
    "group_review",
    "review",
    "review_preview",
    "scan",
    "scan_preview",
]

_default: Client | None = None
_default_lock = threading.Lock()


def install() -> str:
    """Return the path of the CLI binary for this install."""
    return resolve_binary()


def configure(**kwargs) -> Client:
    """Replace the process-wide client used by the module-level functions."""
    created = Client(**kwargs)
    global _default
    with _default_lock:
        _default = created
    return created


def reset_default_client() -> None:
    """Drop the process-wide client. Intended for tests."""
    global _default
    with _default_lock:
        _default = None


def group_preview(**kwargs) -> dict:
    return _client().group_preview(**kwargs)


def group_review(**kwargs) -> dict:
    return _client().group_review(**kwargs)


def review(**kwargs) -> ReviewResult:
    return _client().review(**kwargs)


def review_preview(**kwargs) -> Preview:
    return _client().review_preview(**kwargs)


def scan(**kwargs) -> ReviewResult:
    return _client().scan(**kwargs)


def scan_preview(**kwargs) -> Preview:
    return _client().scan_preview(**kwargs)


def delegate_preview(**kwargs) -> DelegatePreview:
    return _client().delegate_preview(**kwargs)


def delegate_rules(paths: Sequence[str], **kwargs) -> DelegateRules:
    return _client().delegate_rules(paths, **kwargs)


def _client() -> Client:
    global _default
    with _default_lock:
        if _default is None:
            _default = Client()
        return _default
