# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import unittest

from opencodereview.models import (
    decode_delegate_preview,
    decode_preview,
    decode_review,
)


class ReviewDecodeTest(unittest.TestCase):
    def test_comments_and_summary(self):
        result = decode_review(
            {
                "status": "complete",
                "session_id": "ses-1",
                "message": "done",
                "summary": {
                    "files_reviewed": 2,
                    "comments": 1,
                    "total_tokens": 30,
                    "input_tokens": 20,
                    "output_tokens": 10,
                    "elapsed": "4s",
                },
                "comments": [
                    {
                        "path": "app.py",
                        "content": "unchecked error",
                        "start_line": 4,
                        "end_line": 5,
                        "severity": "high",
                        "category": "bug",
                        "thinking": "hidden reasoning",
                    },
                    {
                        "path": "notes.md",
                        "content": "file-level",
                        "start_line": 0,
                        "end_line": 0,
                    },
                ],
                "future_field": {"kept": True},
            }
        )
        self.assertEqual(result.status, "complete")
        self.assertEqual(result.session_id, "ses-1")
        self.assertEqual(result.comments[0].severity, "high")
        self.assertFalse(result.comments[0].file_level)
        self.assertTrue(result.comments[1].file_level)
        self.assertNotIn("thinking", result.raw["comments"][0])
        self.assertEqual(result.raw["future_field"], {"kept": True})
        self.assertEqual(result.summary.total_tokens, 30)
        self.assertEqual(result.summary.elapsed, "4s")

    def test_null_comments_are_empty(self):
        result = decode_review({"status": "success", "comments": None, "message": "clean"})
        self.assertEqual(result.comments, ())
        self.assertEqual(result.message, "clean")

    def test_wrong_shape_is_rejected(self):
        with self.assertRaises(ValueError):
            decode_review({"status": "success", "comments": {}})


class PreviewDecodeTest(unittest.TestCase):
    def test_reviewable_filter(self):
        preview = decode_preview(
            {
                "files": [
                    {"path": "a.go", "status": "added", "insertions": 3, "will_review": True},
                    {
                        "path": "vendor/b.go",
                        "status": "added",
                        "will_review": False,
                        "exclude_reason": "provider_directory",
                    },
                ],
                "total_files": 2,
                "reviewable_count": 1,
                "excluded_count": 1,
                "total_insertions": 3,
                "total_deletions": 0,
            }
        )
        self.assertEqual(tuple(item.path for item in preview.reviewable_files), ("a.go",))
        self.assertEqual(preview.files[1].exclude_reason, "provider_directory")

    def test_delegate_from_field(self):
        preview = decode_delegate_preview(
            {
                "schema_version": "1",
                "mode": "range",
                "repository": "/repo",
                "from": "main",
                "to": "HEAD",
                "reviewable_files": [{"path": "a.py", "status": "modified"}],
                "excluded_files": [],
            }
        )
        self.assertEqual(preview.from_ref, "main")
        self.assertEqual(preview.reviewable_files[0].path, "a.py")


if __name__ == "__main__":
    unittest.main()
