# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import hashlib
import os
import stat
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from opencodereview.binary import (
    _HTTPSRedirectHandler,
    _from_path,
    build_url,
    normalize_version,
    parse_checksum,
    platform_spec,
    release_url,
    resolve_binary,
)
from opencodereview.errors import BinaryError

_ENV_KEYS = (
    "OCR_BINARY",
    "OCR_VERSION",
    "OCR_CACHE_DIR",
    "OCR_USE_PATH",
    "OCR_RELEASE_URL",
    "OCR_CHECKSUM_URL",
)


class FakeBody:
    def __init__(self, url, data):
        self._url = url
        self._data = data
        self._offset = 0

    def geturl(self):
        return self._url

    def read(self, n=-1):
        if n is None or n < 0:
            n = len(self._data) - self._offset
        chunk = self._data[self._offset : self._offset + n]
        self._offset += len(chunk)
        return chunk

    def close(self):
        return None

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        return False


class BinaryResolverTest(unittest.TestCase):
    def setUp(self):
        self._saved = {key: os.environ.get(key) for key in _ENV_KEYS}
        for key in _ENV_KEYS:
            os.environ.pop(key, None)
        self.addCleanup(self._restore_env)
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)

    def _restore_env(self):
        for key, value in self._saved.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value

    def test_version_and_platform(self):
        self.assertEqual(normalize_version("v1.14.8"), "1.14.8")
        self.assertEqual(normalize_version("v1.14.8.post1"), "1.14.8.post1")
        with self.assertRaises(BinaryError):
            normalize_version("../1.2.3")
        goos, goarch, filename = platform_spec("linux", "x86_64")
        self.assertEqual((goos, goarch, filename), ("linux", "amd64", "opencodereview-linux-amd64"))
        self.assertTrue(platform_spec("win32", "amd64")[2].endswith(".exe"))
        with self.assertRaises(BinaryError):
            platform_spec("freebsd", "x86_64")

    def test_release_url_matches_github_assets(self):
        url = release_url("1.14.8", "darwin", "arm64", "opencodereview-darwin-arm64")
        self.assertEqual(
            url,
            "https://github.com/agrippa1027/circle-open-code-review/releases/download/"
            "v1.14.8/opencodereview-darwin-arm64",
        )
        windows = release_url(
            "1.14.8",
            "windows",
            "amd64",
            "opencodereview-windows-amd64.exe",
        )
        self.assertTrue(windows.endswith("/opencodereview-windows-amd64.exe"))
        with self.assertRaises(BinaryError):
            build_url("http://example.test/{filename}", {"filename": "ocr"})
        with self.assertRaises(BinaryError):
            build_url("https://example.test/{version}", {"version": "../1.2.3"})

    def test_checksum_parser(self):
        filename = "opencodereview-linux-amd64"
        digest = "ab" * 32
        text = f"deadbeef  other\n{digest}  {filename}\n"
        self.assertEqual(parse_checksum(text, filename), digest)
        starred = f"{digest} *{filename}\n"
        self.assertEqual(parse_checksum(starred, filename), digest)
        with self.assertRaises(BinaryError):
            parse_checksum("nope\n", filename)

    def test_real_release_checksum_layout(self):
        # Two-space shasum lines, including the Windows asset name.
        text = (
            "efde9b9a0555b9ac3ede6a2ec478d5581cb9a0338769339275e604a097ec3ac4  "
            "opencodereview-darwin-arm64\n"
            "5c5c6475c4c3131620c2f2dd33cba92fbe5e554430454cb0ba01e01c3fccd1a3  "
            "opencodereview-windows-amd64.exe\n"
        )
        self.assertEqual(
            parse_checksum(text, "opencodereview-darwin-arm64"),
            "efde9b9a0555b9ac3ede6a2ec478d5581cb9a0338769339275e604a097ec3ac4",
        )
        self.assertEqual(
            parse_checksum(text, "opencodereview-windows-amd64.exe"),
            "5c5c6475c4c3131620c2f2dd33cba92fbe5e554430454cb0ba01e01c3fccd1a3",
        )

    def test_vendored_binary_skips_download(self):
        with mock.patch("opencodereview.binary._vendored", return_value="/tmp/bundled"):
            with mock.patch("opencodereview.binary._open") as open_url:
                path = resolve_binary(version="9.9.9")
        self.assertEqual(path, "/tmp/bundled")
        open_url.assert_not_called()

    def test_download_is_verified_and_cached(self):
        filename = platform_spec()[2]
        payload = b"not-a-real-binary"
        digest = hashlib.sha256(payload).hexdigest()
        checksum = f"{digest}  {filename}\n".encode()
        calls = []

        def open_url(url, timeout):
            calls.append(url)
            if url.endswith("/sha256sum.txt"):
                return FakeBody(url, checksum)
            return FakeBody(url, payload)

        with mock.patch("opencodereview.binary._open", open_url):
            path = resolve_binary(cache_dir=self.tmp.name, version="1.2.3")
        self.assertEqual(Path(path).read_bytes(), payload)
        self.assertTrue(os.access(path, os.X_OK))
        self.assertEqual(len(calls), 2)
        calls.clear()
        with mock.patch("opencodereview.binary._open", open_url):
            again = resolve_binary(cache_dir=self.tmp.name, version="1.2.3")
        self.assertEqual(again, path)
        self.assertEqual(calls, [])

    def test_checksum_mismatch_leaves_no_binary(self):
        filename = platform_spec()[2]
        digest = "0" * 64

        def open_url(url, timeout):
            if url.endswith("/sha256sum.txt"):
                return FakeBody(url, f"{digest}  {filename}\n".encode())
            return FakeBody(url, b"tampered")

        with mock.patch("opencodereview.binary._open", open_url):
            with self.assertRaises(BinaryError):
                resolve_binary(cache_dir=self.tmp.name, version="9.9.9")
        self.assertFalse((Path(self.tmp.name) / "9.9.9" / filename).exists())

    def test_explicit_binary_must_exist(self):
        missing = Path(self.tmp.name) / "missing"
        with self.assertRaises(BinaryError):
            resolve_binary(binary=missing)

    @unittest.skipIf(os.name == "nt", "POSIX execute bit")
    def test_explicit_binary_must_be_executable(self):
        path = Path(self.tmp.name) / "ocr"
        path.write_text("#!/bin/sh\n", encoding="utf-8")
        path.chmod(stat.S_IRUSR | stat.S_IWUSR)
        with self.assertRaises(BinaryError):
            resolve_binary(binary=path)

    def test_path_fallback_skips_wrapper_scripts(self):
        native = Path(self.tmp.name) / "opencodereview"
        native.write_bytes(b"\x7fELFfake")
        native.chmod(0o755)
        wrapper = Path(self.tmp.name) / "ocr"
        wrapper.write_text("#!/usr/bin/env python3\n", encoding="utf-8")
        wrapper.chmod(0o755)
        with mock.patch.dict(os.environ, {"PATH": self.tmp.name, "OCR_USE_PATH": "1"}):
            found = _from_path()
        self.assertEqual(found, str(native.absolute()))

    def test_redirect_must_stay_on_https(self):
        handler = _HTTPSRedirectHandler()
        with self.assertRaises(BinaryError):
            handler.redirect_request(None, None, 302, "Found", {}, "http://evil.example/bin")


if __name__ == "__main__":
    unittest.main()
