# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

import unittest

from opencodereview.command import (
    delegate_rules_command,
    group_command,
    review_command,
    scan_command,
)


class ReviewCommandTest(unittest.TestCase):
    def test_library_contract_flags_come_first(self):
        args = review_command(repo=".", from_ref="main", exclude=["*.gen", "vendor"])
        self.assertEqual(
            args[:7],
            ["--color", "never", "review", "--format", "json", "--audience", "agent"],
        )
        self.assertEqual(args[args.index("--from") + 1], "main")
        self.assertNotIn("--to", args)
        self.assertEqual(args[args.index("--exclude") + 1], "*.gen,vendor")

    def test_zero_budget_is_forwarded(self):
        args = review_command(max_tokens_budget=0, no_filter=False, analysis=True)
        self.assertEqual(args[args.index("--max-tokens-budget") + 1], "0")
        self.assertNotIn("--no-filter", args)
        self.assertIn("--analysis", args)

    def test_empty_optional_is_omitted(self):
        args = review_command(commit="", provider=None, background="")
        self.assertNotIn("--commit", args)
        self.assertNotIn("--provider", args)
        self.assertNotIn("--background", args)

    def test_reserved_extra_args_are_rejected(self):
        with self.assertRaises(ValueError):
            review_command(extra_args=["--format", "text"])
        with self.assertRaises(ValueError):
            review_command(extra_args=["--color=always"])
        with self.assertRaises(ValueError):
            review_command(extra_args="--repo .")


class ScanCommandTest(unittest.TestCase):
    def test_paths_are_comma_separated(self):
        args = scan_command(path=["internal/agent", "cmd/main.go"], preview=True)
        self.assertIn("scan", args)
        self.assertEqual(args[args.index("--path") + 1], "internal/agent,cmd/main.go")
        self.assertIn("--preview", args)
        self.assertIn("--audience", args)

    def test_empty_path_does_not_scan_the_repo(self):
        with self.assertRaises(ValueError):
            scan_command(path=[])


class GroupCommandTest(unittest.TestCase):
    def test_preview_does_not_call_a_model_flag(self):
        args = group_command(manifest="group.json", preview=True)
        self.assertEqual(
            args,
            ["--color", "never", "group", "preview", "--manifest", "group.json", "--format", "json"],
        )

    def test_review_forwards_resume_and_model(self):
        args = group_command(
            manifest="group.json",
            resume="abc",
            provider="openai",
            model="m",
            member_concurrency=2,
        )
        self.assertIn("review", args)
        self.assertEqual(args[args.index("--resume") + 1], "abc")
        self.assertEqual(args[args.index("--model") + 1], "m")
        self.assertEqual(args[args.index("--member-concurrency") + 1], "2")
        self.assertNotIn("--audience", args)

    def test_manifest_is_required(self):
        with self.assertRaises(ValueError):
            group_command(manifest="  ")
        with self.assertRaises(ValueError):
            group_command(manifest="group.json", extra_args=["--format", "text"])


class DelegateCommandTest(unittest.TestCase):
    def test_paths_after_end_of_options(self):
        args = delegate_rules_command(["src/a.py", "-odd"], from_ref="main")
        self.assertEqual(args[:5], ["--color", "never", "delegate", "rule", "--format"])
        self.assertNotIn("--audience", args)
        self.assertEqual(args[-3:], ["--", "src/a.py", "-odd"])

    def test_empty_paths_rejected_before_launch(self):
        with self.assertRaises(ValueError):
            delegate_rules_command(["", ""])

    def test_string_path_is_not_split_into_characters(self):
        with self.assertRaises(ValueError):
            delegate_rules_command("src/a.py")


if __name__ == "__main__":
    unittest.main()
