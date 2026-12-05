# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Build argv for the library commands.

Library calls always request JSON on stdout and disable color. Progress, when
the command has an audience flag, is kept off stdout so the document can be
parsed. Flags that would change that contract are rejected in ``extra_args``;
use ``Client.run`` to pass them through unchanged.
"""

from __future__ import annotations

from collections.abc import Sequence

_RESERVED = {
    "--format",
    "-f",
    "--output",
    "-o",
    "--audience",
    "--color",
    "--preview",
    "-p",
}


def review_command(
    *,
    repo: str | None = None,
    rule: str | None = None,
    from_ref: str | None = None,
    to: str | None = None,
    commit: str | None = None,
    resume: str | None = None,
    exclude: str | Sequence[str] | None = None,
    background: str | None = None,
    background_file: str | None = None,
    provider: str | None = None,
    model: str | None = None,
    effort: str | None = None,
    concurrency: int | None = None,
    timeout: int | None = None,
    max_tools: int | None = None,
    max_git_procs: int | None = None,
    max_tokens: int | None = None,
    max_tokens_budget: int | None = None,
    analysis_max_tokens_budget: int | None = None,
    no_filter: bool = False,
    analysis: bool = False,
    preview: bool = False,
    extra_args: Sequence[str] | None = None,
) -> list[str]:
    args = ["--color", "never", "review", "--format", "json", "--audience", "agent"]
    _common_scope(args, repo, rule, exclude)
    _diff(args, from_ref, to, commit)
    _opt(args, "--resume", resume)
    _opt(args, "--background", background)
    _opt(args, "--background-file", background_file)
    _model_flags(args, provider, model)
    _opt(args, "--effort", effort)
    _limits(
        args,
        concurrency,
        timeout,
        max_tools,
        max_git_procs,
        max_tokens,
        max_tokens_budget,
    )
    _opt(args, "--analysis-max-tokens-budget", analysis_max_tokens_budget)
    _flag(args, "--no-filter", no_filter)
    _flag(args, "--analysis", analysis)
    _flag(args, "--preview", preview)
    args.extend(_extra(extra_args))
    return args


def scan_command(
    *,
    repo: str | None = None,
    rule: str | None = None,
    path: str | Sequence[str] | None = None,
    exclude: str | Sequence[str] | None = None,
    background: str | None = None,
    provider: str | None = None,
    model: str | None = None,
    concurrency: int | None = None,
    timeout: int | None = None,
    max_tools: int | None = None,
    max_git_procs: int | None = None,
    max_tokens: int | None = None,
    max_tokens_budget: int | None = None,
    resume: str | None = None,
    no_plan: bool = False,
    no_dedup: bool = False,
    no_summary: bool = False,
    batch: str | None = None,
    preview: bool = False,
    extra_args: Sequence[str] | None = None,
) -> list[str]:
    args = ["--color", "never", "scan", "--format", "json", "--audience", "agent"]
    _common_scope(args, repo, rule, exclude)
    if path is not None:
        # An explicit empty list must not fall through to a whole-repo scan.
        rendered = _csv(path)
        if not rendered:
            raise ValueError("path is empty; omit path to scan the whole repository")
        _opt(args, "--path", rendered)
    _opt(args, "--background", background)
    _model_flags(args, provider, model)
    _limits(
        args,
        concurrency,
        timeout,
        max_tools,
        max_git_procs,
        max_tokens,
        max_tokens_budget,
    )
    _opt(args, "--resume", resume)
    _opt(args, "--batch", batch)
    _flag(args, "--no-plan", no_plan)
    _flag(args, "--no-dedup", no_dedup)
    _flag(args, "--no-summary", no_summary)
    _flag(args, "--preview", preview)
    args.extend(_extra(extra_args))
    return args


def delegate_preview_command(
    *,
    repo: str | None = None,
    rule: str | None = None,
    from_ref: str | None = None,
    to: str | None = None,
    commit: str | None = None,
    exclude: str | Sequence[str] | None = None,
    background: str | None = None,
    background_file: str | None = None,
    max_git_procs: int | None = None,
    extra_args: Sequence[str] | None = None,
) -> list[str]:
    args = ["--color", "never", "delegate", "preview", "--format", "json"]
    _delegate_flags(
        args,
        repo,
        rule,
        from_ref,
        to,
        commit,
        exclude,
        background,
        background_file,
        max_git_procs,
    )
    args.extend(_extra(extra_args))
    return args


def group_command(
    *,
    manifest: str,
    preview: bool = False,
    resume: str | None = None,
    provider: str | None = None,
    model: str | None = None,
    effort: str | None = None,
    contract_max_tokens: int | None = None,
    member_concurrency: int | None = None,
    extra_args: Sequence[str] | None = None,
) -> list[str]:
    """Build argv for ``ocr group preview`` or ``ocr group review``.

    The manifest names the pinned members. Preview does not call a model.
    """
    if not isinstance(manifest, str) or not manifest.strip():
        raise ValueError("group requires a manifest path")
    args = [
        "--color",
        "never",
        "group",
        "preview" if preview else "review",
        "--manifest",
        manifest,
        "--format",
        "json",
    ]
    if not preview:
        _opt(args, "--resume", resume)
        _model_flags(args, provider, model)
        _opt(args, "--effort", effort)
        _opt(args, "--contract-max-tokens", contract_max_tokens)
        _opt(args, "--member-concurrency", member_concurrency)
    args.extend(_extra(extra_args))
    return args


def delegate_rules_command(
    paths: Sequence[str],
    *,
    repo: str | None = None,
    rule: str | None = None,
    from_ref: str | None = None,
    to: str | None = None,
    commit: str | None = None,
    exclude: str | Sequence[str] | None = None,
    background: str | None = None,
    background_file: str | None = None,
    max_git_procs: int | None = None,
    extra_args: Sequence[str] | None = None,
) -> list[str]:
    if isinstance(paths, str):
        raise ValueError("paths must be a sequence of paths, not a single string")
    positional = [str(path) for path in paths if str(path)]
    if not positional:
        raise ValueError("delegate_rules requires at least one path")
    args = ["--color", "never", "delegate", "rule", "--format", "json"]
    _delegate_flags(
        args,
        repo,
        rule,
        from_ref,
        to,
        commit,
        exclude,
        background,
        background_file,
        max_git_procs,
    )
    args.extend(_extra(extra_args))
    # A path that starts with "-" must not be parsed as a flag.
    args.append("--")
    args.extend(positional)
    return args


def _delegate_flags(
    args: list[str],
    repo: str | None,
    rule: str | None,
    from_ref: str | None,
    to: str | None,
    commit: str | None,
    exclude: str | Sequence[str] | None,
    background: str | None,
    background_file: str | None,
    max_git_procs: int | None,
) -> None:
    _common_scope(args, repo, rule, exclude)
    _diff(args, from_ref, to, commit)
    _opt(args, "--background", background)
    _opt(args, "--background-file", background_file)
    _opt(args, "--max-git-procs", max_git_procs)


def _common_scope(
    args: list[str],
    repo: str | None,
    rule: str | None,
    exclude: str | Sequence[str] | None,
) -> None:
    _opt(args, "--repo", repo)
    _opt(args, "--rule", rule)
    _opt(args, "--exclude", _csv(exclude))


def _diff(
    args: list[str],
    from_ref: str | None,
    to: str | None,
    commit: str | None,
) -> None:
    _opt(args, "--from", from_ref)
    _opt(args, "--to", to)
    _opt(args, "--commit", commit)


def _model_flags(args: list[str], provider: str | None, model: str | None) -> None:
    _opt(args, "--provider", provider)
    _opt(args, "--model", model)


def _limits(
    args: list[str],
    concurrency: int | None,
    timeout: int | None,
    max_tools: int | None,
    max_git_procs: int | None,
    max_tokens: int | None,
    max_tokens_budget: int | None,
) -> None:
    _opt(args, "--concurrency", concurrency)
    _opt(args, "--timeout", timeout)
    _opt(args, "--max-tools", max_tools)
    _opt(args, "--max-git-procs", max_git_procs)
    _opt(args, "--max-tokens", max_tokens)
    _opt(args, "--max-tokens-budget", max_tokens_budget)


def _opt(args: list[str], flag: str, value: object) -> None:
    if value is None or value is False:
        return
    if isinstance(value, str) and value == "":
        return
    if value is True:
        args.append(flag)
        return
    args.extend([flag, str(value)])


def _flag(args: list[str], flag: str, enabled: bool) -> None:
    if enabled:
        args.append(flag)


def _csv(value: str | Sequence[str] | None) -> str | None:
    if value is None:
        return None
    if isinstance(value, str):
        return value or None
    parts = [str(item) for item in value if str(item)]
    if not parts:
        return None
    return ",".join(parts)


def _extra(extra: Sequence[str] | None) -> list[str]:
    if not extra:
        return []
    if isinstance(extra, str):
        raise ValueError("extra_args must be a sequence of arguments, not a string")
    args = [str(item) for item in extra]
    for arg in args:
        name = arg.split("=", 1)[0]
        if name in _RESERVED:
            raise ValueError(
                f"{name} is set by the library; use Client.run to pass it through"
            )
    return args
