# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Platform tags for the wheels published as circles-open-code-review.

One distribution is enough. Each wheel contains the Python wrapper and the
single CLI binary pip should install on that platform. A second project would
only pay off if the wrapper were useful without the binary.
"""

from __future__ import annotations

import struct
from dataclasses import dataclass
from pathlib import Path

# The darwin release records LC_BUILD_VERSION minos 13.0. A lower tag would
# let pip install a binary that cannot start.
MACOS_MINOS = (13, 0)


@dataclass(frozen=True)
class WheelTarget:
    """One release asset and the pip tag that should carry it."""

    asset: str
    platform_tag: str

    @property
    def vendored_name(self) -> str:
        if self.platform_tag.startswith("win_"):
            return "opencodereview.exe"
        return "opencodereview"

    @property
    def wheel_tag(self) -> str:
        return f"py3-none-{self.platform_tag}"

    @property
    def vendored_path(self) -> str:
        return f"opencodereview/_vendor/{self.vendored_name}"


# The Linux assets are statically linked, so the same file is published for
# glibc and musl. pip will not select a musllinux wheel on glibc, or the reverse.
WHEEL_TARGETS: tuple[WheelTarget, ...] = (
    WheelTarget("opencodereview-linux-amd64", "manylinux_2_17_x86_64"),
    WheelTarget("opencodereview-linux-amd64", "musllinux_1_1_x86_64"),
    WheelTarget("opencodereview-linux-arm64", "manylinux_2_17_aarch64"),
    WheelTarget("opencodereview-linux-arm64", "musllinux_1_1_aarch64"),
    WheelTarget("opencodereview-darwin-amd64", "macosx_13_0_x86_64"),
    WheelTarget("opencodereview-darwin-arm64", "macosx_13_0_arm64"),
    WheelTarget("opencodereview-windows-amd64.exe", "win_amd64"),
    WheelTarget("opencodereview-windows-arm64.exe", "win_arm64"),
)

RELEASE_ASSETS: tuple[str, ...] = tuple(
    dict.fromkeys(target.asset for target in WHEEL_TARGETS)
)


def target_for_tag(platform_tag: str) -> WheelTarget:
    """Return the wheel target for a platform tag."""
    for target in WHEEL_TARGETS:
        if target.platform_tag == platform_tag:
            return target
    known = ", ".join(target.platform_tag for target in WHEEL_TARGETS)
    raise ValueError(f"unknown wheel platform {platform_tag!r}; expected one of: {known}")


def apply_bundled_binary(build_data: dict, platform_tag: str, binary: str) -> None:
    """Point a hatchling wheel build at one verified CLI binary."""
    target = target_for_tag(platform_tag)
    path = Path(binary).expanduser()
    if not path.is_file():
        raise ValueError(f"CLI binary does not exist: {path}")
    build_data["tag"] = target.wheel_tag
    build_data["pure_python"] = False
    build_data["infer_tag"] = False
    force_include = build_data.setdefault("force_include", {})
    force_include[str(path.resolve())] = target.vendored_path


def macos_minos(path: str | Path) -> tuple[int, int, int]:
    """Return the Mach-O deployment target as ``(major, minor, patch)``.

    The publish job runs on Linux, so this cannot shell out to ``otool``.
    """
    data = Path(path).read_bytes()
    if data[:4] == b"\xcf\xfa\xed\xfe":
        order = "<"
    elif data[:4] == b"\xfe\xed\xfa\xcf":
        order = ">"
    else:
        raise ValueError(f"{path} is not a thin 64-bit Mach-O binary")
    if len(data) < 32:
        raise ValueError(f"{path} is too small to be a Mach-O binary")
    ncmds = struct.unpack_from(order + "I", data, 16)[0]
    offset = 32
    for _ in range(ncmds):
        if offset + 8 > len(data):
            break
        cmd, cmdsize = struct.unpack_from(order + "II", data, offset)
        if cmdsize < 8 or offset + cmdsize > len(data):
            raise ValueError(f"{path} has a truncated Mach-O load command")
        # LC_BUILD_VERSION: cmd, cmdsize, platform, minos, sdk, ntools.
        if cmd == 0x32 and cmdsize >= 24:
            packed = struct.unpack_from(order + "I", data, offset + 12)[0]
            return (packed >> 16) & 0xFFFF, (packed >> 8) & 0xFF, packed & 0xFF
        offset += cmdsize
    raise ValueError(f"{path} has no LC_BUILD_VERSION")
