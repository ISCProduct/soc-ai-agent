#!/usr/bin/env python3
"""通常モデル + Responses API web_search の実API疎通確認。"""

from __future__ import annotations

import argparse
import os
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any


DEFAULT_QUESTION = (
    "OpenAI Responses API の web_search が通常の会話モデルで使えるか、"
    "公式情報を検索して日本語で短く回答してください。"
)
DEFAULT_MODEL = "gpt-4o-mini"


@dataclass(frozen=True)
class InspectedResponse:
    answer: str
    search_calls: int
    citations: list[tuple[str, str]]


def _value(obj: Any, key: str, default: Any = None) -> Any:
    if isinstance(obj, dict):
        return obj.get(key, default)
    return getattr(obj, key, default)


def inspect_response(response: Any) -> InspectedResponse:
    """SDKレスポンスから検索イベント、最終回答、引用を取り出す。"""
    search_calls = 0
    citations: list[tuple[str, str]] = []
    seen_urls: set[str] = set()

    for item in _value(response, "output", []) or []:
        if _value(item, "type") == "web_search_call":
            action = _value(item, "action")
            if _value(action, "type") == "search":
                search_calls += 1
        for content in _value(item, "content", []) or []:
            for annotation in _value(content, "annotations", []) or []:
                if _value(annotation, "type") != "url_citation":
                    continue
                url = str(_value(annotation, "url", "") or "").strip()
                if not url or url in seen_urls:
                    continue
                seen_urls.add(url)
                title = str(_value(annotation, "title", "") or "").strip()
                citations.append((title, url))

    answer = str(_value(response, "output_text", "") or "").strip()
    return InspectedResponse(answer=answer, search_calls=search_calls, citations=citations)


def validate_response(response: InspectedResponse) -> str | None:
    """検索・回答・引用が揃っているか検証する。"""
    if not response.answer:
        return "回答本文がありません。"
    if response.search_calls < 1:
        return "web_search の検索イベントを確認できませんでした。"
    if not response.citations:
        return "引用URLを確認できませんでした。"
    return None


def _load_env_file(path: Path) -> None:
    """必要な環境変数だけ .env から読み込み、値は出力しない。"""
    if not path.is_file():
        return
    for line in path.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("#") or "=" not in stripped:
            continue
        name, value = stripped.split("=", 1)
        name = name.strip()
        if name not in {"OPENAI_API_KEY", "OPENAI_WEB_SEARCH_MODEL"}:
            continue
        value = value.strip().strip('"').strip("'")
        os.environ.setdefault(name, value)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--question", default=DEFAULT_QUESTION, help="実APIへ送る質問")
    parser.add_argument("--model", help="モデル名（既定: OPENAI_WEB_SEARCH_MODEL または gpt-4o-mini）")
    parser.add_argument("--env-file", type=Path, help="環境変数ファイル（既定: リポジトリ直下の .env）")
    parser.add_argument("--context-size", choices=("low", "medium", "high"), default="low")
    parser.add_argument("--max-output-tokens", type=int, default=500)
    args = parser.parse_args()

    repo_root = Path(__file__).resolve().parents[2]
    _load_env_file(args.env_file or repo_root / ".env")
    api_key = os.getenv("OPENAI_API_KEY", "").strip()
    if not api_key:
        print("OPENAI_API_KEY が設定されていません。", file=sys.stderr)
        return 2

    model = (args.model or os.getenv("OPENAI_WEB_SEARCH_MODEL") or DEFAULT_MODEL).strip()
    if not model:
        print("モデル名が空です。", file=sys.stderr)
        return 2
    if not args.question.strip():
        print("質問が空です。", file=sys.stderr)
        return 2
    if not 1 <= args.max_output_tokens <= 4000:
        print("--max-output-tokens は1〜4000で指定してください。", file=sys.stderr)
        return 2

    try:
        from openai import OpenAI

        started = time.monotonic()
        response = OpenAI(api_key=api_key, max_retries=0, timeout=90).responses.create(
            model=model,
            input=args.question,
            tools=[{"type": "web_search", "search_context_size": args.context_size}],
            tool_choice="required",
            max_output_tokens=args.max_output_tokens,
        )
        elapsed_ms = round((time.monotonic() - started) * 1000)
    except Exception as exc:
        # SDK例外本文にリクエスト情報が含まれる可能性があるため出力しない。
        status_code = getattr(exc, "status_code", None)
        status = f" HTTP {status_code}" if isinstance(status_code, int) else ""
        print(f"Web Search API 呼び出しに失敗しました:{status} {type(exc).__name__}", file=sys.stderr)
        return 1

    inspected = inspect_response(response)
    print(f"model: {model}")
    print(f"search_calls: {inspected.search_calls}")
    print(f"elapsed_ms: {elapsed_ms}")
    print("answer:")
    print(inspected.answer)
    print("citations:")
    for title, url in inspected.citations:
        print(f"- {title or url}: {url}")

    problem = validate_response(inspected)
    if problem:
        print(problem, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
