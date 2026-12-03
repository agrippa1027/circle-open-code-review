# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 alibaba/open-code-review Contributors

"""Typed view of the CLI JSON documents.

Unknown fields stay available on ``raw``. Per-comment ``thinking`` is model
reasoning that the CLI can emit and that must not be shown to review
consumers, so it is removed before the document is stored.
"""

from __future__ import annotations

from dataclasses import dataclass

# Status values observed from review and scan. The set is open: a newer CLI
# may add names, and a caller must tolerate values that are not listed here.
KNOWN_STATUSES = (
    "success",
    "complete",
    "partial",
    "failed",
    "skipped",
    "completed_with_warnings",
    "completed_with_errors",
)


@dataclass(frozen=True)
class Comment:
    """One review finding.

    ``start_line`` and ``end_line`` are 1-indexed. When both are 0 the finding
    is file-level and a caller must not invent a line number. ``severity`` and
    ``category`` are open sets.
    """

    path: str
    content: str
    start_line: int
    end_line: int
    suggestion_code: str = ""
    existing_code: str = ""
    category: str = ""
    severity: str = ""

    @property
    def file_level(self) -> bool:
        return self.start_line == 0 and self.end_line == 0


@dataclass(frozen=True)
class Summary:
    files_reviewed: int = 0
    comments: int = 0
    total_tokens: int = 0
    input_tokens: int = 0
    output_tokens: int = 0
    cache_read_tokens: int = 0
    cache_write_tokens: int = 0
    elapsed: str = ""
    budget_exceeded: bool = False


@dataclass(frozen=True)
class ToolFailure:
    """One failed tool call.

    ``file_path`` is the subtask key. For a review group of several files it
    is not a single path, so callers must not parse it as one.
    """

    tool_call_number: int
    tool_name: str
    file_path: str = ""
    arguments: str = ""
    error: str = ""


@dataclass(frozen=True)
class ToolCalls:
    total: int = 0
    by_tool: dict[str, int] | None = None
    failure: int = 0
    failure_by_tool: dict[str, int] | None = None
    failure_details: tuple[ToolFailure, ...] = ()


@dataclass(frozen=True)
class LLM:
    provider: str = ""
    model: str = ""


@dataclass(frozen=True)
class Warning:
    file: str
    message: str
    type: str = ""


@dataclass(frozen=True)
class FileGroup:
    label: str
    files: tuple[str, ...] = ()


@dataclass(frozen=True)
class ResumeInfo:
    resumed_from: str = ""
    reused_files: int = 0
    rerun_files: int = 0
    previous_model: str = ""
    current_model: str = ""


@dataclass(frozen=True)
class ReviewResult:
    """JSON document written by ``ocr review`` or ``ocr scan``."""

    status: str
    comments: tuple[Comment, ...] = ()
    message: str = ""
    schema_version: str = ""
    review_status: str = ""
    trace_id: str = ""
    session_id: str = ""
    project_summary: str = ""
    analysis: str | None = None
    analysis_meta: dict | None = None
    llm: LLM | None = None
    summary: Summary | None = None
    tool_calls: ToolCalls | None = None
    warnings: tuple[Warning, ...] = ()
    groups: tuple[FileGroup, ...] = ()
    resume: ResumeInfo | None = None
    manifest: dict | None = None
    retry_report: dict | None = None
    raw: dict | None = None
    stderr: str = ""

    @property
    def findings(self) -> tuple[Comment, ...]:
        return self.comments


@dataclass(frozen=True)
class PreviewFile:
    path: str
    status: str = ""
    insertions: int = 0
    deletions: int = 0
    will_review: bool = False
    exclude_reason: str = ""


@dataclass(frozen=True)
class Preview:
    """JSON document written by ``ocr review --preview`` or ``ocr scan --preview``."""

    files: tuple[PreviewFile, ...] = ()
    total_files: int = 0
    reviewable_count: int = 0
    excluded_count: int = 0
    total_insertions: int = 0
    total_deletions: int = 0
    raw: dict | None = None
    stderr: str = ""

    @property
    def reviewable_files(self) -> tuple[PreviewFile, ...]:
        return tuple(item for item in self.files if item.will_review)


@dataclass(frozen=True)
class DelegateFile:
    path: str
    status: str = ""
    insertions: int = 0
    deletions: int = 0
    exclude_reason: str = ""


@dataclass(frozen=True)
class DelegatePreview:
    """JSON document written by ``ocr delegate preview``."""

    schema_version: str = ""
    mode: str = ""
    repository: str = ""
    from_ref: str = ""
    to: str = ""
    commit: str = ""
    merge_base: str = ""
    background: str = ""
    total_files: int = 0
    reviewable_count: int = 0
    excluded_count: int = 0
    total_insertions: int = 0
    total_deletions: int = 0
    reviewable_files: tuple[DelegateFile, ...] = ()
    excluded_files: tuple[DelegateFile, ...] = ()
    raw: dict | None = None
    stderr: str = ""


@dataclass(frozen=True)
class RuleGroup:
    group_id: int
    source: str = ""
    pattern: str = ""
    files: tuple[str, ...] = ()
    rule: str = ""


@dataclass(frozen=True)
class DelegateRules:
    """JSON document written by ``ocr delegate rule``."""

    schema_version: str = ""
    groups: tuple[RuleGroup, ...] = ()
    raw: dict | None = None
    stderr: str = ""


def decode_review(data: dict) -> ReviewResult:
    document = _object(data, "review result")
    stored = _strip_thinking(document)
    comments = _comments(stored.get("comments"))
    return ReviewResult(
        status=_str(stored.get("status")),
        comments=comments,
        message=_str(stored.get("message")),
        schema_version=_str(stored.get("schema_version")),
        review_status=_str(stored.get("review_status")),
        trace_id=_str(stored.get("trace_id")),
        session_id=_str(stored.get("session_id")),
        project_summary=_str(stored.get("project_summary")),
        analysis=_optional_str(stored.get("analysis")),
        analysis_meta=_optional_dict(stored.get("analysis_meta")),
        llm=_llm(stored.get("llm")),
        summary=_summary(stored.get("summary")),
        tool_calls=_tool_calls(stored.get("tool_calls")),
        warnings=_warnings(stored.get("warnings")),
        groups=_groups(stored.get("groups")),
        resume=_resume(stored.get("resume")),
        manifest=_optional_dict(stored.get("manifest")),
        retry_report=_optional_dict(stored.get("retry_report")),
        raw=stored,
    )


def decode_preview(data: dict) -> Preview:
    document = _object(data, "preview")
    return Preview(
        files=tuple(_preview_file(item) for item in _list(document.get("files"), "files")),
        total_files=_int(document.get("total_files")),
        reviewable_count=_int(document.get("reviewable_count")),
        excluded_count=_int(document.get("excluded_count")),
        total_insertions=_int(document.get("total_insertions")),
        total_deletions=_int(document.get("total_deletions")),
        raw=document,
    )


def decode_delegate_preview(data: dict) -> DelegatePreview:
    document = _object(data, "delegate preview")
    return DelegatePreview(
        schema_version=_str(document.get("schema_version")),
        mode=_str(document.get("mode")),
        repository=_str(document.get("repository")),
        from_ref=_str(document.get("from")),
        to=_str(document.get("to")),
        commit=_str(document.get("commit")),
        merge_base=_str(document.get("merge_base")),
        background=_str(document.get("background")),
        total_files=_int(document.get("total_files")),
        reviewable_count=_int(document.get("reviewable_count")),
        excluded_count=_int(document.get("excluded_count")),
        total_insertions=_int(document.get("total_insertions")),
        total_deletions=_int(document.get("total_deletions")),
        reviewable_files=tuple(
            _delegate_file(item)
            for item in _list(document.get("reviewable_files"), "reviewable_files")
        ),
        excluded_files=tuple(
            _delegate_file(item)
            for item in _list(document.get("excluded_files"), "excluded_files")
        ),
        raw=document,
    )


def decode_delegate_rules(data: dict) -> DelegateRules:
    document = _object(data, "delegate rules")
    return DelegateRules(
        schema_version=_str(document.get("schema_version")),
        groups=tuple(_rule_group(item) for item in _list(document.get("groups"), "groups")),
        raw=document,
    )


def _strip_thinking(data: dict) -> dict:
    comments = data.get("comments")
    if not isinstance(comments, list):
        return data
    cleaned = []
    changed = False
    for item in comments:
        if isinstance(item, dict) and "thinking" in item:
            item = {key: value for key, value in item.items() if key != "thinking"}
            changed = True
        cleaned.append(item)
    if not changed:
        return data
    stored = dict(data)
    stored["comments"] = cleaned
    return stored


def _comments(value: object) -> tuple[Comment, ...]:
    if value is None:
        return ()
    return tuple(_comment(item) for item in _list(value, "comments"))


def _comment(value: object) -> Comment:
    item = _object(value, "comment")
    return Comment(
        path=_str(item.get("path")),
        content=_str(item.get("content")),
        start_line=_int(item.get("start_line")),
        end_line=_int(item.get("end_line")),
        suggestion_code=_str(item.get("suggestion_code")),
        existing_code=_str(item.get("existing_code")),
        category=_str(item.get("category")),
        severity=_str(item.get("severity")),
    )


def _summary(value: object) -> Summary | None:
    if value is None:
        return None
    item = _object(value, "summary")
    return Summary(
        files_reviewed=_int(item.get("files_reviewed")),
        comments=_int(item.get("comments")),
        total_tokens=_int(item.get("total_tokens")),
        input_tokens=_int(item.get("input_tokens")),
        output_tokens=_int(item.get("output_tokens")),
        cache_read_tokens=_int(item.get("cache_read_tokens")),
        cache_write_tokens=_int(item.get("cache_write_tokens")),
        elapsed=_str(item.get("elapsed")),
        budget_exceeded=_bool(item.get("budget_exceeded")),
    )


def _tool_calls(value: object) -> ToolCalls | None:
    if value is None:
        return None
    item = _object(value, "tool_calls")
    details = tuple(
        _tool_failure(entry)
        for entry in _list(item.get("failure_details") or [], "failure_details")
    )
    return ToolCalls(
        total=_int(item.get("total")),
        by_tool=_int_map(item.get("by_tool")),
        failure=_int(item.get("failure")),
        failure_by_tool=_int_map(item.get("failure_by_tool")),
        failure_details=details,
    )


def _tool_failure(value: object) -> ToolFailure:
    item = _object(value, "tool failure")
    return ToolFailure(
        tool_call_number=_int(item.get("tool_call_number")),
        tool_name=_str(item.get("tool_name")),
        file_path=_str(item.get("file_path")),
        arguments=_str(item.get("arguments")),
        error=_str(item.get("error")),
    )


def _llm(value: object) -> LLM | None:
    if value is None:
        return None
    item = _object(value, "llm")
    return LLM(provider=_str(item.get("provider")), model=_str(item.get("model")))


def _warnings(value: object) -> tuple[Warning, ...]:
    if not value:
        return ()
    return tuple(_warning(item) for item in _list(value, "warnings"))


def _warning(value: object) -> Warning:
    item = _object(value, "warning")
    return Warning(
        file=_str(item.get("file")),
        message=_str(item.get("message")),
        type=_str(item.get("type")),
    )


def _groups(value: object) -> tuple[FileGroup, ...]:
    if not value:
        return ()
    return tuple(_group(item) for item in _list(value, "groups"))


def _group(value: object) -> FileGroup:
    item = _object(value, "group")
    files = tuple(_str(entry) for entry in _list(item.get("files") or [], "group files"))
    return FileGroup(label=_str(item.get("label")), files=files)


def _resume(value: object) -> ResumeInfo | None:
    if value is None:
        return None
    item = _object(value, "resume")
    return ResumeInfo(
        resumed_from=_str(item.get("resumed_from")),
        reused_files=_int(item.get("reused_files")),
        rerun_files=_int(item.get("rerun_files")),
        previous_model=_str(item.get("previous_model")),
        current_model=_str(item.get("current_model")),
    )


def _preview_file(value: object) -> PreviewFile:
    item = _object(value, "preview file")
    return PreviewFile(
        path=_str(item.get("path")),
        status=_str(item.get("status")),
        insertions=_int(item.get("insertions")),
        deletions=_int(item.get("deletions")),
        will_review=_bool(item.get("will_review")),
        exclude_reason=_str(item.get("exclude_reason")),
    )


def _delegate_file(value: object) -> DelegateFile:
    item = _object(value, "delegate file")
    return DelegateFile(
        path=_str(item.get("path")),
        status=_str(item.get("status")),
        insertions=_int(item.get("insertions")),
        deletions=_int(item.get("deletions")),
        exclude_reason=_str(item.get("exclude_reason")),
    )


def _rule_group(value: object) -> RuleGroup:
    item = _object(value, "rule group")
    files = tuple(_str(entry) for entry in _list(item.get("files") or [], "rule files"))
    return RuleGroup(
        group_id=_int(item.get("group_id")),
        source=_str(item.get("source")),
        pattern=_str(item.get("pattern")),
        files=files,
        rule=_str(item.get("rule")),
    )


def _object(value: object, what: str) -> dict:
    if not isinstance(value, dict):
        raise ValueError(f"{what} must be a JSON object")
    return value


def _optional_dict(value: object) -> dict | None:
    if value is None:
        return None
    return _object(value, "object")


def _list(value: object, what: str) -> list:
    if not isinstance(value, list):
        raise ValueError(f"{what} must be a JSON array")
    return value


def _str(value: object) -> str:
    if value is None:
        return ""
    if not isinstance(value, str):
        raise ValueError(f"expected a string, got {type(value).__name__}")
    return value


def _optional_str(value: object) -> str | None:
    if value is None:
        return None
    return _str(value)


def _int(value: object) -> int:
    if value is None:
        return 0
    if isinstance(value, bool) or not isinstance(value, int):
        raise ValueError(f"expected an integer, got {type(value).__name__}")
    return value


def _bool(value: object) -> bool:
    if value is None:
        return False
    if not isinstance(value, bool):
        raise ValueError(f"expected a boolean, got {type(value).__name__}")
    return value


def _int_map(value: object) -> dict[str, int]:
    if value is None:
        return {}
    item = _object(value, "count map")
    return {str(key): _int(count) for key, count in item.items()}
