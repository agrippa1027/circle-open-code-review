# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Locate the OpenCodeReview CLI binary.

Resolution order:

1. ``binary`` argument
2. ``OCR_BINARY`` (the same variable the in-repo ACP adapter uses)
3. a binary dropped in ``opencodereview/_vendor/`` for a local install
4. a native ``opencodereview`` or ``ocr`` on ``PATH`` when ``OCR_USE_PATH=1``
5. a checksum-verified download of the pinned GitHub release

The published wheel is pure Python. It does not vendor a single-platform
binary, because a universal wheel that contained one would install the wrong
executable on every other platform. The default download is this repository's
GitHub release, which is the build that includes ``ocr group``. Set
``OCR_RELEASE_URL`` and ``OCR_CHECKSUM_URL`` to download a different release.
Both must be HTTPS. Placeholders are ``{version}``, ``{os}``, ``{arch}``,
``{ext}``, and ``{filename}``.
"""

from __future__ import annotations

import hashlib
import os
import platform
import re
import shutil
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

from opencodereview._version import __version__
from opencodereview.errors import BinaryError

# Headroom over the ~64 MiB release assets. A hostile or truncated asset
# should fail closed instead of filling the disk.
_MAX_BYTES = 256 * 1024 * 1024
_DOWNLOAD_TIMEOUT = 300
_LOCK_WAIT_SECONDS = 180
_STALE_LOCK_SECONDS = 900

_VERSION_RE = re.compile(r"\d+\.\d+\.\d+(?:\.post\d+)?(?:[-+][0-9A-Za-z.-]+)?")
_SHA256_RE = re.compile(r"[0-9a-fA-F]{64}")

_OS = {"linux": "linux", "darwin": "darwin", "win32": "windows"}
_ARCH = {
    "x86_64": "amd64",
    "amd64": "amd64",
    "AMD64": "amd64",
    "x64": "amd64",
    "aarch64": "arm64",
    "arm64": "arm64",
}

RELEASE_URL = (
    "https://github.com/agrippa1027/circle-open-code-review/releases/download/"
    "v{version}/opencodereview-{os}-{arch}{ext}"
)
CHECKSUM_URL = (
    "https://github.com/agrippa1027/circle-open-code-review/releases/download/"
    "v{version}/sha256sum.txt"
)

_NATIVE_MAGIC = (
    b"\x7fELF",
    b"MZ",
    b"\xfe\xed\xfa\xce",
    b"\xfe\xed\xfa\xcf",
    b"\xce\xfa\xed\xfe",
    b"\xcf\xfa\xed\xfe",
    b"\xca\xfe\xba\xbe",
)


def normalize_version(version: str) -> str:
    """Return a release version without a leading ``v``.

    The value is interpolated into a download URL and a cache path, so it has
    to be a version and not a path fragment.
    """
    text = version.strip()
    if text.startswith("v"):
        text = text[1:]
    if len(text) > 64 or not _VERSION_RE.fullmatch(text):
        raise BinaryError(f"invalid CLI version {version!r}")
    return text


def resolve_version(version: str | None = None) -> str:
    """Resolve the CLI release to download."""
    if version:
        return normalize_version(version)
    env = os.environ.get("OCR_VERSION", "").strip()
    if env:
        return normalize_version(env)
    return normalize_version(__version__)


def platform_spec(
    system: str | None = None,
    machine: str | None = None,
) -> tuple[str, str, str]:
    """Return ``(goos, goarch, asset filename)`` for a platform."""
    system = sys.platform if system is None else system
    machine = platform.machine() if machine is None else machine
    goos = _OS.get(system)
    goarch = _ARCH.get(machine)
    if not goos or not goarch:
        raise BinaryError(
            f"unsupported platform {system}/{machine}; "
            "supported: linux, darwin, windows on amd64 or arm64"
        )
    ext = ".exe" if goos == "windows" else ""
    filename = f"opencodereview-{goos}-{goarch}{ext}"
    return goos, goarch, filename


def build_url(pattern: str, variables: dict[str, str]) -> str:
    """Substitute ``{name}`` placeholders without ``str.format``.

    ``str.format`` evaluates attribute access, so a release URL taken from the
    environment must not be passed to it.
    """
    url = pattern
    for key, value in variables.items():
        # Reject path fragments. A leading dot is allowed so {ext} can be
        # ".exe"; ".." is not, because it would escape the release path.
        if value in {".", ".."} or "/" in value or "\\" in value or ".." in value:
            raise BinaryError(f"invalid URL component {key}")
        url = url.replace("{" + key + "}", value)
    _require_https(url)
    return url


def release_url(
    version: str,
    goos: str,
    goarch: str,
    filename: str,
    pattern: str | None = None,
) -> str:
    """Return the HTTPS URL of a release asset."""
    chosen = pattern or os.environ.get("OCR_RELEASE_URL", "").strip() or RELEASE_URL
    ext = ".exe" if filename.endswith(".exe") else ""
    return build_url(
        chosen,
        {
            "version": version,
            "os": goos,
            "arch": goarch,
            "ext": ext,
            "filename": filename,
        },
    )


def checksum_url(version: str, pattern: str | None = None) -> str:
    """Return the HTTPS URL of the release checksum file."""
    chosen = pattern or os.environ.get("OCR_CHECKSUM_URL", "").strip() or CHECKSUM_URL
    return build_url(chosen, {"version": version})


def parse_checksum(text: str, filename: str) -> str:
    """Return the sha256 for ``filename`` from ``shasum -a 256`` output."""
    for line in text.splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        parts = stripped.split()
        if len(parts) < 2:
            continue
        digest, name = parts[0], parts[-1].lstrip("*")
        if name != filename and not name.endswith("/" + filename):
            continue
        if not _SHA256_RE.fullmatch(digest):
            raise BinaryError(f"checksum entry for {filename} is not sha256")
        return digest.lower()
    raise BinaryError(f"no checksum entry for {filename}")


def default_cache_dir() -> Path:
    """Return the directory used for downloaded binaries."""
    override = os.environ.get("OCR_CACHE_DIR", "").strip()
    if override:
        return Path(override).expanduser()
    if sys.platform == "win32":
        base = os.environ.get("LOCALAPPDATA")
        root = Path(base) if base else Path.home() / "AppData" / "Local"
        return root / "opencodereview" / "bin"
    if sys.platform == "darwin":
        return Path.home() / "Library" / "Caches" / "opencodereview" / "bin"
    xdg = os.environ.get("XDG_CACHE_HOME", "").strip()
    root = Path(xdg).expanduser() if xdg else Path.home() / ".cache"
    return root / "opencodereview" / "bin"


def resolve_binary(
    *,
    binary: str | os.PathLike[str] | None = None,
    version: str | None = None,
    cache_dir: str | os.PathLike[str] | None = None,
    release_url_pattern: str | None = None,
    checksum_url_pattern: str | None = None,
) -> str:
    """Return a usable CLI path, downloading a verified release if needed."""
    if binary:
        return _existing_binary(os.fspath(binary), source="binary")
    env_binary = os.environ.get("OCR_BINARY", "").strip()
    if env_binary:
        return _existing_binary(env_binary, source="OCR_BINARY")

    goos, goarch, filename = platform_spec()
    vendored = _vendored(filename)
    if vendored is not None:
        return vendored
    if _use_path():
        found = _from_path()
        if found:
            return found

    resolved_version = resolve_version(version)
    cache_root = Path(cache_dir).expanduser() if cache_dir else default_cache_dir()
    dest = cache_root / resolved_version / filename
    asset = release_url(
        resolved_version,
        goos,
        goarch,
        filename,
        release_url_pattern,
    )
    checksums = checksum_url(resolved_version, checksum_url_pattern)
    return _install_cached(dest, asset, checksums, filename)


def _require_https(url: str) -> None:
    if not url.startswith("https://"):
        raise BinaryError(f"refusing non-HTTPS download: {url}")


def _existing_binary(path: str, *, source: str) -> str:
    candidate = Path(path).expanduser()
    if not candidate.is_absolute():
        candidate = Path.cwd() / candidate
    absolute = candidate.absolute()
    if absolute.is_dir():
        raise BinaryError(f"CLI binary from {source} is a directory: {absolute}")
    if not absolute.is_file():
        raise BinaryError(f"CLI binary from {source} does not exist: {absolute}")
    if os.name != "nt" and not os.access(absolute, os.X_OK):
        raise BinaryError(f"CLI binary from {source} is not executable: {absolute}")
    return str(absolute)


def _vendored(filename: str) -> str | None:
    root = Path(__file__).resolve().parent / "_vendor"
    names = [filename]
    generic = "opencodereview.exe" if sys.platform == "win32" else "opencodereview"
    if generic not in names:
        names.append(generic)
    for name in names:
        candidate = root / name
        if candidate.is_file():
            _ensure_executable(candidate)
            return str(candidate)
    return None


def _use_path() -> bool:
    return os.environ.get("OCR_USE_PATH", "").strip().lower() in {"1", "true", "yes"}


def _from_path() -> str | None:
    # Prefer the native asset name. A pip-installed ``ocr`` script is not a
    # native binary; executing it from here would call this resolver again.
    for name in ("opencodereview", "ocr"):
        found = shutil.which(name)
        if found and _looks_native(found):
            return _existing_binary(found, source="PATH")
    return None


def _looks_native(path: str) -> bool:
    try:
        with open(path, "rb") as handle:
            head = handle.read(4)
    except OSError:
        return False
    return head.startswith(_NATIVE_MAGIC)


def _ensure_executable(path: Path) -> None:
    if os.name == "nt":
        return
    mode = path.stat().st_mode
    if mode & 0o111:
        return
    path.chmod(mode | 0o755)


def _install_cached(dest: Path, asset: str, checksums: str, filename: str) -> str:
    sidecar = Path(str(dest) + ".sha256")
    if _cache_valid(dest, sidecar):
        return str(dest)

    dest.parent.mkdir(parents=True, exist_ok=True)
    lock_path = Path(str(dest) + ".lock")
    with _file_lock(lock_path):
        if _cache_valid(dest, sidecar):
            return str(dest)
        expected = parse_checksum(_read_text(checksums), filename)
        partial = Path(str(dest) + ".partial")
        try:
            actual = _stream_to(asset, partial)
            if actual != expected:
                raise BinaryError(
                    f"checksum mismatch for {filename}: expected {expected}, got {actual}"
                )
            _ensure_executable(partial)
            os.replace(partial, dest)
            sidecar.write_text(expected + "\n", encoding="utf-8")
        finally:
            partial.unlink(missing_ok=True)
    return str(dest)


def _cache_valid(dest: Path, sidecar: Path) -> bool:
    if not dest.is_file() or not sidecar.is_file():
        return False
    expected = sidecar.read_text(encoding="utf-8").strip().lower()
    if not _SHA256_RE.fullmatch(expected):
        return False
    if _sha256(dest) != expected:
        return False
    _ensure_executable(dest)
    return True


def _sha256(path: Path) -> str:
    hasher = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            hasher.update(chunk)
    return hasher.hexdigest()


def _read_text(url: str) -> str:
    with _open(url, _DOWNLOAD_TIMEOUT) as response:
        data = _read_limited(response)
    return data.decode("utf-8", "replace")


def _stream_to(url: str, dest: Path) -> str:
    hasher = hashlib.sha256()
    try:
        with _open(url, _DOWNLOAD_TIMEOUT) as response, dest.open("wb") as handle:
            remaining = _MAX_BYTES
            while True:
                chunk = response.read(min(1024 * 1024, remaining + 1))
                if not chunk:
                    break
                if len(chunk) > remaining:
                    raise BinaryError(f"download exceeded {_MAX_BYTES} bytes: {url}")
                remaining -= len(chunk)
                hasher.update(chunk)
                handle.write(chunk)
    except Exception:
        dest.unlink(missing_ok=True)
        raise
    return hasher.hexdigest()


def _read_limited(response: object) -> bytes:
    read = getattr(response, "read")
    data = read(_MAX_BYTES + 1)
    if isinstance(data, str):
        data = data.encode("utf-8")
    if len(data) > _MAX_BYTES:
        raise BinaryError("download exceeded size limit")
    return data


def _open(url: str, timeout: float):
    """Open an HTTPS URL.

    GitHub rejects clients that omit a User-Agent, and release assets redirect
    to ``release-assets.githubusercontent.com``. Non-HTTPS redirects are
    refused before any bytes are kept.
    """
    _require_https(url)
    request = urllib.request.Request(
        url,
        headers={"User-Agent": f"opencodereview-python/{__version__}"},
    )
    opener = urllib.request.build_opener(_HTTPSRedirectHandler())
    try:
        response = opener.open(request, timeout=timeout)
    except BinaryError:
        raise
    except urllib.error.HTTPError as exc:
        raise BinaryError(f"HTTP {exc.code} fetching {url}") from exc
    except urllib.error.URLError as exc:
        raise BinaryError(f"failed to fetch {url}: {exc.reason}") from exc
    except TimeoutError as exc:
        raise BinaryError(f"timed out fetching {url}") from exc
    try:
        _require_https(response.geturl())
    except BinaryError:
        response.close()
        raise
    return response


class _HTTPSRedirectHandler(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        if not str(newurl).startswith("https://"):
            raise BinaryError(f"refusing non-HTTPS redirect: {newurl}")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


class _file_lock:
    """Exclusive lock file so two first-use installs do not write one asset."""

    def __init__(self, path: Path) -> None:
        self.path = path
        self._fd: int | None = None

    def __enter__(self) -> _file_lock:
        deadline = time.monotonic() + _LOCK_WAIT_SECONDS
        while True:
            try:
                self._fd = os.open(
                    self.path,
                    os.O_CREAT | os.O_EXCL | os.O_RDWR,
                    0o644,
                )
                os.write(self._fd, str(os.getpid()).encode("ascii"))
                return self
            except FileExistsError:
                self._steal_if_stale()
                if time.monotonic() > deadline:
                    raise BinaryError(f"timed out waiting for {self.path}") from None
                time.sleep(0.05)

    def __exit__(self, exc_type, exc, tb) -> None:
        if self._fd is not None:
            os.close(self._fd)
            self._fd = None
        self.path.unlink(missing_ok=True)

    def _steal_if_stale(self) -> None:
        try:
            age = time.time() - self.path.stat().st_mtime
        except FileNotFoundError:
            return
        if age > _STALE_LOCK_SECONDS:
            self.path.unlink(missing_ok=True)
