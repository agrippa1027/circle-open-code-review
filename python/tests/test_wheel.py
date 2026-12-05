# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import struct
import tempfile
import unittest
from pathlib import Path

from opencodereview._wheel import (
    MACOS_MINOS,
    RELEASE_ASSETS,
    WHEEL_TARGETS,
    apply_bundled_binary,
    macos_minos,
    target_for_tag,
)


class WheelTargetTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)

    def test_one_package_covers_every_release_asset(self):
        self.assertEqual(
            tuple(dict.fromkeys(target.asset for target in WHEEL_TARGETS)),
            RELEASE_ASSETS,
        )
        self.assertEqual(len(RELEASE_ASSETS), 6)
        self.assertEqual(len(WHEEL_TARGETS), 8)
        self.assertEqual(len({target.platform_tag for target in WHEEL_TARGETS}), 8)

    def test_linux_static_binary_is_tagged_for_glibc_and_musl(self):
        tags = {target.platform_tag for target in WHEEL_TARGETS if "linux" in target.asset}
        self.assertEqual(
            tags,
            {
                "manylinux_2_17_x86_64",
                "musllinux_1_1_x86_64",
                "manylinux_2_17_aarch64",
                "musllinux_1_1_aarch64",
            },
        )

    def test_darwin_tag_matches_the_recorded_deployment_target(self):
        darwin = [target for target in WHEEL_TARGETS if "darwin" in target.asset]
        self.assertEqual(
            {target.platform_tag for target in darwin},
            {"macosx_13_0_x86_64", "macosx_13_0_arm64"},
        )
        self.assertEqual(MACOS_MINOS, (13, 0))
        self.assertTrue(all(target.vendored_name == "opencodereview" for target in darwin))

    def test_windows_binary_keeps_the_exe_suffix(self):
        windows = [target for target in WHEEL_TARGETS if target.platform_tag.startswith("win_")]
        self.assertEqual({target.vendored_name for target in windows}, {"opencodereview.exe"})
        self.assertTrue(all(target.asset.endswith(".exe") for target in windows))

    def test_apply_bundled_binary_sets_a_platform_tag(self):
        binary = Path(self.tmp.name) / "cli"
        binary.write_bytes(b"binary")
        data: dict = {}
        apply_bundled_binary(data, "macosx_13_0_arm64", str(binary))
        self.assertEqual(data["tag"], "py3-none-macosx_13_0_arm64")
        self.assertFalse(data["pure_python"])
        self.assertFalse(data["infer_tag"])
        self.assertEqual(
            list(data["force_include"].values()),
            ["opencodereview/_vendor/opencodereview"],
        )

    def test_unknown_platform_and_missing_binary_are_rejected(self):
        with self.assertRaises(ValueError):
            target_for_tag("py3-none-any")
        with self.assertRaises(ValueError):
            apply_bundled_binary({}, "win_amd64", str(Path(self.tmp.name) / "missing"))

    def test_macos_minos_reads_the_load_command(self):
        path = Path(self.tmp.name) / "cli"
        path.write_bytes(_macho(13, 0, 1))
        self.assertEqual(macos_minos(path), (13, 0, 1))
        path.write_bytes(b"not a binary")
        with self.assertRaises(ValueError):
            macos_minos(path)


def _macho(major: int, minor: int, patch: int) -> bytes:
    # Thin little-endian 64-bit header plus one LC_BUILD_VERSION command.
    header = struct.pack("<IIIIIII", 0xFEEDFACF, 0x0100000C, 0, 2, 1, 24, 0) + struct.pack("<I", 0)
    minos = (major << 16) | (minor << 8) | patch
    command = struct.pack("<IIIIII", 0x32, 24, 1, minos, 0, 0)
    return header + command


if __name__ == "__main__":
    unittest.main()
