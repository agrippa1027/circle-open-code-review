# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import io
import unittest
from contextlib import redirect_stderr, redirect_stdout
from unittest import mock

from opencodereview.cli import _spawn, main
from opencodereview.errors import BinaryError


class CLITest(unittest.TestCase):
    def test_install_prints_the_resolved_path(self):
        stdout = io.StringIO()
        with mock.patch("opencodereview.cli.resolve_binary", return_value="/opt/ocr"):
            with redirect_stdout(stdout):
                code = main(["--install"])
        self.assertEqual(code, 0)
        self.assertEqual(stdout.getvalue().strip(), "/opt/ocr")

    def test_missing_binary_is_a_launcher_error(self):
        stderr = io.StringIO()
        with mock.patch("opencodereview.cli.resolve_binary", side_effect=BinaryError("missing")):
            with redirect_stderr(stderr):
                code = main(["review"])
        self.assertEqual(code, 1)
        self.assertIn("missing", stderr.getvalue())

    def test_unix_launcher_replaces_the_process(self):
        with mock.patch("opencodereview.cli.os.execv") as execv:
            _spawn("/opt/ocr", ["review", "--from", "main"], windows=False)
        execv.assert_called_once_with("/opt/ocr", ["/opt/ocr", "review", "--from", "main"])

    def test_windows_launcher_returns_the_child_status(self):
        with mock.patch("opencodereview.cli.subprocess.run") as run:
            run.return_value.returncode = 4
            code = _spawn("ocr.exe", ["version"], windows=True)
        self.assertEqual(code, 4)
        run.assert_called_once_with(["ocr.exe", "version"])


if __name__ == "__main__":
    unittest.main()
