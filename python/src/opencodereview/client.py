# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Run the OpenCodeReview CLI and return parsed JSON."""

from __future__ import annotations

import json
import os
import shlex
import subprocess
from collections.abc import Mapping, Sequence
from dataclasses import replace

from opencodereview.binary import resolve_binary
from opencodereview.command import (
    delegate_preview_command,
    delegate_rules_command,
    group_command,
    review_command,
    scan_command,
)
from opencodereview.errors import BinaryError, CLIError, CLITimeout
from opencodereview.models import (
    DelegatePreview,
    DelegateRules,
    Preview,
    ReviewResult,
    decode_delegate_preview,
    decode_delegate_rules,
    decode_preview,
    decode_review,
)


class Client:
    """A handle on one CLI binary and one set of process defaults.

    ``review`` and ``scan`` block until the CLI exits. They resolve the binary
    on the first call. A PyPI install uses the binary bundled in the wheel.
    Hold a client and reuse it; constructing a new one per call rechecks it.

    ``timeout`` is the CLI ``--timeout`` flag, in minutes. ``process_timeout``
    is the wall-clock limit for the subprocess, in seconds. They are different
    knobs.

    ``ocr_home`` is made absolute. The CLI rejects a relative ``OCR_HOME``.
    A mapping passed as ``env`` to a call overrides the client environment,
    including ``OCR_HOME``.
    """

    def __init__(
        self,
        *,
        binary: str | os.PathLike[str] | None = None,
        version: str | None = None,
        cache_dir: str | os.PathLike[str] | None = None,
        release_url: str | None = None,
        checksum_url: str | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        ocr_home: str | os.PathLike[str] | None = None,
        process_timeout: float | None = None,
        stream_stderr: bool = False,
    ) -> None:
        self.binary = binary
        self.version = version
        self.cache_dir = cache_dir
        self.release_url = release_url
        self.checksum_url = checksum_url
        self.cwd = cwd
        self.env = dict(env) if env else None
        self.ocr_home = os.path.abspath(ocr_home) if ocr_home else None
        self.process_timeout = process_timeout
        self.stream_stderr = stream_stderr
        self._resolved: str | None = None

    def binary_path(self) -> str:
        """Return the CLI path, resolving the bundled binary on first use."""
        if self._resolved is None:
            self._resolved = resolve_binary(
                binary=self.binary,
                version=self.version,
                cache_dir=self.cache_dir,
                release_url_pattern=self.release_url,
                checksum_url_pattern=self.checksum_url,
            )
        return self._resolved

    def review(
        self,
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
        extra_args: Sequence[str] | None = None,
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> ReviewResult:
        """Run ``ocr review`` and return the JSON document.

        ``from_ref`` is ``--from``. Omit ``to`` to let the CLI default it to
        HEAD. A non-zero exit raises ``CLIError``; check ``result.status`` for
        partial coverage that the CLI still treats as success.
        """
        args = review_command(
            repo=repo,
            rule=rule,
            from_ref=from_ref,
            to=to,
            commit=commit,
            resume=resume,
            exclude=exclude,
            background=background,
            background_file=background_file,
            provider=provider,
            model=model,
            effort=effort,
            concurrency=concurrency,
            timeout=timeout,
            max_tools=max_tools,
            max_git_procs=max_git_procs,
            max_tokens=max_tokens,
            max_tokens_budget=max_tokens_budget,
            analysis_max_tokens_budget=analysis_max_tokens_budget,
            no_filter=no_filter,
            analysis=analysis,
            extra_args=extra_args,
        )
        return self._decoded(
            args,
            decode_review,
            process_timeout=process_timeout,
            cwd=cwd,
            env=env,
            stream_stderr=stream_stderr,
        )

    def review_preview(self, **kwargs) -> Preview:
        """Run ``ocr review --preview`` without calling the model.

        Accepts the same keyword arguments as ``review``. ``process_timeout``,
        ``cwd``, ``env``, and ``stream_stderr`` apply to the subprocess.
        """
        kwargs.pop("preview", None)
        exec_kwargs = _pop_exec(kwargs)
        args = review_command(preview=True, **kwargs)
        return self._decoded(args, decode_preview, **exec_kwargs)

    def scan(
        self,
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
        extra_args: Sequence[str] | None = None,
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> ReviewResult:
        """Run ``ocr scan`` and return the JSON document."""
        args = scan_command(
            repo=repo,
            rule=rule,
            path=path,
            exclude=exclude,
            background=background,
            provider=provider,
            model=model,
            concurrency=concurrency,
            timeout=timeout,
            max_tools=max_tools,
            max_git_procs=max_git_procs,
            max_tokens=max_tokens,
            max_tokens_budget=max_tokens_budget,
            resume=resume,
            no_plan=no_plan,
            no_dedup=no_dedup,
            no_summary=no_summary,
            batch=batch,
            extra_args=extra_args,
        )
        return self._decoded(
            args,
            decode_review,
            process_timeout=process_timeout,
            cwd=cwd,
            env=env,
            stream_stderr=stream_stderr,
        )

    def scan_preview(self, **kwargs) -> Preview:
        """Run ``ocr scan --preview`` without calling the model.

        Accepts the same keyword arguments as ``scan``. ``process_timeout``,
        ``cwd``, ``env``, and ``stream_stderr`` apply to the subprocess.
        """
        kwargs.pop("preview", None)
        exec_kwargs = _pop_exec(kwargs)
        args = scan_command(preview=True, **kwargs)
        return self._decoded(args, decode_preview, **exec_kwargs)

    def delegate_preview(
        self,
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
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> DelegatePreview:
        """Run ``ocr delegate preview``. No LLM provider is required."""
        args = delegate_preview_command(
            repo=repo,
            rule=rule,
            from_ref=from_ref,
            to=to,
            commit=commit,
            exclude=exclude,
            background=background,
            background_file=background_file,
            max_git_procs=max_git_procs,
            extra_args=extra_args,
        )
        return self._decoded(
            args,
            decode_delegate_preview,
            process_timeout=process_timeout,
            cwd=cwd,
            env=env,
            stream_stderr=stream_stderr,
        )

    def delegate_rules(
        self,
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
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> DelegateRules:
        """Run ``ocr delegate rule`` for ``paths``. No LLM provider is required."""
        args = delegate_rules_command(
            paths,
            repo=repo,
            rule=rule,
            from_ref=from_ref,
            to=to,
            commit=commit,
            exclude=exclude,
            background=background,
            background_file=background_file,
            max_git_procs=max_git_procs,
            extra_args=extra_args,
        )
        return self._decoded(
            args,
            decode_delegate_rules,
            process_timeout=process_timeout,
            cwd=cwd,
            env=env,
            stream_stderr=stream_stderr,
        )

    def group_preview(self, *, manifest: str, **kwargs) -> dict:
        """Run ``ocr group preview`` and return the pinned inventory."""
        exec_kwargs = _pop_exec(kwargs)
        if kwargs:
            raise TypeError(f"unexpected group preview arguments: {sorted(kwargs)}")
        return self.run_json(group_command(manifest=manifest, preview=True), **exec_kwargs)

    def group_review(
        self,
        *,
        manifest: str,
        resume: str | None = None,
        provider: str | None = None,
        model: str | None = None,
        effort: str | None = None,
        contract_max_tokens: int | None = None,
        member_concurrency: int | None = None,
        extra_args: Sequence[str] | None = None,
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> dict:
        """Run ``ocr group review`` and return the contract result.

        The CLI binary must include the group command. A non-zero exit raises
        ``CLIError``.
        """
        return self.run_json(
            group_command(
                manifest=manifest,
                resume=resume,
                provider=provider,
                model=model,
                effort=effort,
                contract_max_tokens=contract_max_tokens,
                member_concurrency=member_concurrency,
                extra_args=extra_args,
            ),
            process_timeout=process_timeout,
            cwd=cwd,
            env=env,
            stream_stderr=stream_stderr,
        )

    def version_text(self) -> str:
        """Return the text printed by ``ocr version``."""
        completed = self.run(["version"])
        return completed.stdout.strip()

    def run(
        self,
        args: Sequence[str],
        *,
        check: bool = True,
        process_timeout: float | None = None,
        cwd: str | os.PathLike[str] | None = None,
        env: Mapping[str, str] | None = None,
        stream_stderr: bool | None = None,
    ) -> subprocess.CompletedProcess[str]:
        """Run the CLI with ``args`` and capture stdout.

        This is the escape hatch for commands the typed methods do not cover.
        Interactive commands such as ``ocr config`` should be run from the
        installed ``ocr`` script instead.
        """
        command = [str(arg) for arg in args]
        binary = self.binary_path()
        stderr_mode = self.stream_stderr if stream_stderr is None else stream_stderr
        timeout = self.process_timeout if process_timeout is None else process_timeout
        try:
            completed = subprocess.run(
                [binary, *command],
                cwd=self._cwd(cwd),
                env=self._environ(env),
                stdout=subprocess.PIPE,
                stderr=None if stderr_mode else subprocess.PIPE,
                text=True,
                encoding="utf-8",
                errors="replace",
                timeout=timeout,
                check=False,
            )
        except subprocess.TimeoutExpired as exc:
            raise CLITimeout(
                f"ocr {shlex.join(command)} timed out",
                returncode=124,
                command=command,
                stdout=_text(exc.stdout),
                stderr=_text(exc.stderr),
            ) from exc
        except FileNotFoundError as exc:
            raise BinaryError(f"CLI binary not found: {binary}") from exc
        if check and completed.returncode != 0:
            raise _failure(completed, command)
        return completed

    def run_json(self, args: Sequence[str], **kwargs) -> dict:
        """Run the CLI and parse a JSON object from stdout."""
        completed = self.run(args, **kwargs)
        return _load_object(completed.stdout, [str(arg) for arg in args], completed)

    def _decoded(self, args: list[str], decode, **kwargs):
        completed = self.run(args, **kwargs)
        try:
            decoded = decode(_load_object(completed.stdout, args, completed))
        except ValueError as exc:
            raise CLIError(
                f"ocr {shlex.join(args)} wrote a JSON document the wrapper cannot decode: {exc}",
                returncode=completed.returncode,
                command=args,
                stdout=completed.stdout or "",
                stderr=completed.stderr or "",
            ) from exc
        return replace(decoded, stderr=completed.stderr or "")

    def _cwd(self, cwd: str | os.PathLike[str] | None) -> str | None:
        chosen = self.cwd if cwd is None else cwd
        if chosen is None:
            return None
        return os.fspath(chosen)

    def _environ(self, env: Mapping[str, str] | None) -> dict[str, str]:
        merged = os.environ.copy()
        if self.env:
            merged.update(self.env)
        if self.ocr_home:
            merged["OCR_HOME"] = self.ocr_home
        if env:
            merged.update(env)
        return merged


def _pop_exec(kwargs: dict) -> dict:
    keys = ("process_timeout", "cwd", "env", "stream_stderr")
    return {key: kwargs.pop(key) for key in keys if key in kwargs}


def _load_object(
    stdout: str,
    command: list[str],
    completed: subprocess.CompletedProcess[str],
) -> dict:
    text = stdout.strip()
    if not text:
        raise CLIError(
            f"ocr {shlex.join(command)} produced no JSON on stdout",
            returncode=completed.returncode,
            command=command,
            stdout=stdout,
            stderr=completed.stderr or "",
        )
    try:
        value = json.loads(text)
    except json.JSONDecodeError as exc:
        snippet = text if len(text) <= 500 else text[:500] + "..."
        raise CLIError(
            f"ocr {shlex.join(command)} produced invalid JSON: {snippet}",
            returncode=completed.returncode,
            command=command,
            stdout=stdout,
            stderr=completed.stderr or "",
        ) from exc
    if not isinstance(value, dict):
        raise CLIError(
            f"ocr {shlex.join(command)} JSON result must be an object",
            returncode=completed.returncode,
            command=command,
            stdout=stdout,
            stderr=completed.stderr or "",
        )
    return value


def _failure(completed: subprocess.CompletedProcess[str], command: list[str]) -> CLIError:
    parsed = _try_object(completed.stdout)
    detail = (completed.stderr or completed.stdout or "").strip()
    if len(detail) > 4000:
        detail = detail[-4000:]
    message = f"ocr {shlex.join(command)} failed with exit code {completed.returncode}"
    if detail:
        message = f"{message}: {detail}"
    return CLIError(
        message,
        returncode=completed.returncode,
        command=command,
        stdout=completed.stdout or "",
        stderr=completed.stderr or "",
        parsed=parsed,
    )


def _try_object(stdout: str) -> dict | None:
    text = (stdout or "").strip()
    if not text:
        return None
    try:
        value = json.loads(text)
    except json.JSONDecodeError:
        return None
    if isinstance(value, dict):
        return value
    return None


def _text(value: object) -> str:
    if value is None:
        return ""
    if isinstance(value, bytes):
        return value.decode("utf-8", "replace")
    return str(value)
