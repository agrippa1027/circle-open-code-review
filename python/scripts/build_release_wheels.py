# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Build one wheel per platform from already-verified release assets.

The publish workflow downloads the assets and checks sha256sum.txt first.
This script only packs those files, so a unit test can call it without
touching the network.
"""

from __future__ import annotations

import argparse
import os
import shutil
import stat
import sys
import tempfile
import zipfile
from pathlib import Path

_SRC = Path(__file__).resolve().parent.parent / "src"
if str(_SRC) not in sys.path:
    sys.path.insert(0, str(_SRC))

from opencodereview._wheel import (  # noqa: E402
    MACOS_MINOS,
    WHEEL_TARGETS,
    WheelTarget,
    macos_minos,
)


def build_release_wheels(assets: Path, output: Path, *, project: Path) -> list[Path]:
    """Pack each release asset into the platform wheels that should carry it."""
    assets = assets.expanduser().resolve()
    output = output.expanduser().resolve()
    project = project.expanduser().resolve()
    _require_assets(assets)
    if output.exists() and any(output.iterdir()):
        raise SystemExit(f"{output} is not empty")
    output.mkdir(parents=True, exist_ok=True)

    built: list[Path] = []
    for target in WHEEL_TARGETS:
        source = assets / target.asset
        if target.asset.startswith("opencodereview-darwin-"):
            found = macos_minos(source)
            if found[:2] != MACOS_MINOS:
                raise SystemExit(
                    f"{target.asset} deployment target is {found[0]}.{found[1]}, "
                    f"wheel tag expects {MACOS_MINOS[0]}.{MACOS_MINOS[1]}"
                )
        with tempfile.TemporaryDirectory() as tmp:
            staged = Path(tmp) / target.vendored_name
            shutil.copyfile(source, staged)
            staged.chmod(staged.stat().st_mode | stat.S_IEXEC)
            os.environ["OCR_WHEEL_PLATFORM"] = target.platform_tag
            os.environ["OCR_WHEEL_BINARY"] = str(staged)
            wheel = _build_wheel(project, Path(tmp) / "dist")
            dest = output / wheel.name
            shutil.copyfile(wheel, dest)
            built.append(dest)
    _verify(built)
    return built


def _require_assets(assets: Path) -> None:
    missing = [target.asset for target in WHEEL_TARGETS if not (assets / target.asset).is_file()]
    if missing:
        unique = list(dict.fromkeys(missing))
        raise SystemExit(f"missing release assets in {assets}: {', '.join(unique)}")


def _build_wheel(project: Path, directory: Path) -> Path:
    try:
        from hatchling.builders.wheel import WheelBuilder
    except ImportError as exc:
        raise SystemExit("hatchling is required to build release wheels") from exc
    directory.mkdir(parents=True, exist_ok=True)
    builder = WheelBuilder(str(project))
    return Path(next(builder.build(directory=str(directory), versions=["standard"])))


def _verify(wheels: list[Path]) -> None:
    if len(wheels) != len(WHEEL_TARGETS):
        raise SystemExit(f"expected {len(WHEEL_TARGETS)} wheels, built {len(wheels)}")
    seen: set[str] = set()
    for wheel, target in zip(wheels, WHEEL_TARGETS):
        if target.wheel_tag not in wheel.name or "py3-none-any" in wheel.name:
            raise SystemExit(f"unexpected wheel name {wheel.name}")
        if target.wheel_tag in seen:
            raise SystemExit(f"duplicate wheel tag {target.wheel_tag}")
        seen.add(target.wheel_tag)
        _verify_wheel(wheel, target)
    print(f"built {len(wheels)} wheels")
    for wheel in wheels:
        print(wheel.name)


def _verify_wheel(wheel: Path, target: WheelTarget) -> None:
    with zipfile.ZipFile(wheel) as archive:
        names = archive.namelist()
        if target.vendored_path not in names:
            raise SystemExit(f"{wheel.name} is missing {target.vendored_path}")
        info = archive.getinfo(target.vendored_path)
        mode = info.external_attr >> 16
        if not mode & 0o111:
            raise SystemExit(f"{wheel.name} packed a non-executable CLI binary")
        metadata = next(
            (name for name in names if name.endswith(".dist-info/WHEEL")),
            "",
        )
        if not metadata:
            raise SystemExit(f"{wheel.name} has no WHEEL metadata")
        text = archive.read(metadata).decode("utf-8")
        if f"Tag: {target.wheel_tag}" not in text:
            raise SystemExit(f"{wheel.name} tag is not {target.wheel_tag}")
        if "Root-Is-Purelib: false" not in text:
            raise SystemExit(f"{wheel.name} is marked pure")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--assets", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args(argv)
    project = Path(__file__).resolve().parent.parent
    build_release_wheels(args.assets, args.output, project=project)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
