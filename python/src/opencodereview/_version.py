# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Package version.

A published wheel bundles the CLI binary for this version. The publish
workflow overwrites this value from the release tag before building wheels.
An editable install with no bundled binary downloads this version unless
``OCR_VERSION`` is set.
"""

__version__ = "1.14.8.post1"
