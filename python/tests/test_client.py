# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import opencodereview
from opencodereview import CLIError, CLITimeout, Client

FAKE = """#!/usr/bin/env python3
import json
import os
import sys
import time

capture = os.environ["OCR_FAKE_CAPTURE"]
with open(capture, "w", encoding="utf-8") as handle:
    json.dump({
        "argv": sys.argv[1:],
        "ocr_home": os.environ.get("OCR_HOME", ""),
    }, handle)
sys.stdout.write(os.environ.get("OCR_FAKE_STDOUT", ""))
sys.stderr.write(os.environ.get("OCR_FAKE_STDERR", ""))
delay = float(os.environ.get("OCR_FAKE_SLEEP", "0") or 0)
if delay:
    time.sleep(delay)
raise SystemExit(int(os.environ.get("OCR_FAKE_EXIT", "0") or 0))
"""

REVIEW = {
    "status": "success",
    "session_id": "ses-9",
    "comments": [
        {
            "path": "app.py",
            "content": "unchecked error",
            "start_line": 3,
            "end_line": 3,
            "severity": "medium",
        }
    ],
    "summary": {"files_reviewed": 1, "comments": 1, "elapsed": "1s"},
}


class ClientTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = Path(self.tmp.name)
        self.capture = root / "capture.json"
        self.binary = root / "ocr-fake"
        self.binary.write_text(FAKE, encoding="utf-8")
        self.binary.chmod(0o755)
        self.client = Client(
            binary=self.binary,
            env={"OCR_FAKE_CAPTURE": str(self.capture)},
        )

    def _captured(self):
        return json.loads(self.capture.read_text(encoding="utf-8"))

    def test_review_returns_comments_and_argv(self):
        result = self.client.review(
            repo=".",
            from_ref="main",
            background="rate limit",
            env={"OCR_FAKE_STDOUT": json.dumps(REVIEW)},
        )
        argv = self._captured()["argv"]
        self.assertEqual(argv[argv.index("--from") + 1], "main")
        self.assertIn("--audience", argv)
        self.assertEqual(argv[argv.index("--audience") + 1], "agent")
        self.assertEqual(result.comments[0].content, "unchecked error")
        self.assertEqual(result.session_id, "ses-9")
        self.assertEqual(result.summary.files_reviewed, 1)

    def test_failure_keeps_parsed_json(self):
        with self.assertRaises(CLIError) as caught:
            self.client.review(
                repo=".",
                env={
                    "OCR_FAKE_EXIT": "2",
                    "OCR_FAKE_STDERR": "provider missing",
                    "OCR_FAKE_STDOUT": json.dumps({"status": "failed", "comments": []}),
                },
            )
        self.assertEqual(caught.exception.returncode, 2)
        self.assertIn("provider missing", caught.exception.stderr)
        self.assertEqual(caught.exception.parsed["status"], "failed")
        self.assertNotIn(str(self.binary), str(caught.exception))

    def test_invalid_json_is_an_error(self):
        with self.assertRaises(CLIError):
            self.client.scan(repo=".", env={"OCR_FAKE_STDOUT": "not-json"})

    def test_preview_and_delegate_rules(self):
        preview = {
            "files": [{"path": "a.py", "status": "added", "will_review": True}],
            "total_files": 1,
            "reviewable_count": 1,
            "excluded_count": 0,
            "total_insertions": 1,
            "total_deletions": 0,
        }
        result = self.client.review_preview(
            repo=".",
            from_ref="main",
            process_timeout=30,
            env={"OCR_FAKE_STDOUT": json.dumps(preview)},
        )
        self.assertIn("--preview", self._captured()["argv"])
        self.assertEqual(result.reviewable_files[0].path, "a.py")

        rules = {"schema_version": "1", "groups": [{"group_id": 1, "files": ["a.py"], "rule": "be careful"}]}
        parsed = self.client.delegate_rules(
            ["a.py", "-odd"],
            env={"OCR_FAKE_STDOUT": json.dumps(rules)},
        )
        self.assertEqual(self._captured()["argv"][-3:], ["--", "a.py", "-odd"])
        self.assertEqual(parsed.groups[0].rule, "be careful")

    def test_empty_delegate_paths_do_not_launch(self):
        with self.assertRaises(ValueError):
            self.client.delegate_rules([])
        self.assertFalse(self.capture.exists())

    def test_ocr_home_is_absolute(self):
        client = Client(
            binary=self.binary,
            ocr_home="rel-home",
            env={
                "OCR_FAKE_CAPTURE": str(self.capture),
                "OCR_FAKE_STDOUT": "open-code-review v1.14.8\n",
            },
        )
        text = client.version_text()
        self.assertIn("1.14.8", text)
        home = self._captured()["ocr_home"]
        self.assertTrue(os.path.isabs(home))
        self.assertTrue(home.endswith("rel-home"))

    def test_process_timeout(self):
        with self.assertRaises(CLITimeout):
            self.client.run(
                ["version"],
                process_timeout=0.2,
                env={"OCR_FAKE_SLEEP": "5"},
            )

    def test_stream_stderr_inherits(self):
        with mock.patch("opencodereview.client.subprocess.run") as run:
            run.return_value.returncode = 0
            run.return_value.stdout = json.dumps(REVIEW)
            run.return_value.stderr = None
            self.client.review(repo=".", stream_stderr=True)
        self.assertIsNone(run.call_args.kwargs["stderr"])

    def test_module_helpers_use_the_default_client(self):
        opencodereview.reset_default_client()
        self.addCleanup(opencodereview.reset_default_client)
        fake = mock.Mock()
        fake.review.return_value = "sent"
        with mock.patch("opencodereview._client", return_value=fake):
            self.assertEqual(opencodereview.review(repo="."), "sent")
        fake.review.assert_called_once_with(repo=".")


if __name__ == "__main__":
    unittest.main()
