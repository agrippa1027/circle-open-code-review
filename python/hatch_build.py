# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Inject the platform CLI binary into a release wheel.

An editable install must keep working without a binary: ``pip install -e``
builds the editable version of this hook, and that checkout downloads on
first use. A standard wheel without the binary would be ``py3-none-any`` and
pip would prefer it over nothing, so that path fails closed.
"""

from __future__ import annotations

import os
import sys
from pathlib import Path

from hatchling.builders.hooks.plugin.interface import BuildHookInterface

_SRC = Path(__file__).resolve().parent / "src"
if str(_SRC) not in sys.path:
    sys.path.insert(0, str(_SRC))

from opencodereview._wheel import apply_bundled_binary  # noqa: E402


class CustomBuildHook(BuildHookInterface):
    def initialize(self, version, build_data):
        if version != "standard":
            return
        platform = os.environ.get("OCR_WHEEL_PLATFORM", "").strip()
        binary = os.environ.get("OCR_WHEEL_BINARY", "").strip()
        if not platform or not binary:
            raise RuntimeError(
                "OCR_WHEEL_PLATFORM and OCR_WHEEL_BINARY are required; "
                "refusing to build a wheel without the CLI binary"
            )
        apply_bundled_binary(build_data, platform, binary)
