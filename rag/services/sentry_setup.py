"""Sentry 初期化（#619 / #1185）。

RAG_SENTRY_DSN / SENTRY_DSN が両方未設定なら no-op。送信前に Authorization / Cookie / リクエストデータを落とす。
"""
from __future__ import annotations

import logging
import os
from typing import Any, Callable

logger = logging.getLogger(__name__)


def _scrub_event(event: dict[str, Any], _hint: dict[str, Any] | None) -> dict[str, Any] | None:
    request = event.get("request")
    if isinstance(request, dict):
        request.pop("data", None)
        request.pop("cookies", None)
        request["query_string"] = ""
        headers = request.get("headers")
        if isinstance(headers, dict):
            for key in list(headers.keys()):
                lower = key.lower()
                if lower in {
                    "authorization",
                    "cookie",
                    "x-admin-token",
                    "x-user-token",
                    "x-company-user-token",
                    "x-internal-token",
                }:
                    headers.pop(key, None)

    # logger.error() 経由のイベントは LoggingIntegration が本文をそのまま載せる。
    # crew.py の "output=%s"（LLM 出力を1000字）のような経路があるので頭だけ残す。
    for entry in event.get("exception", {}).get("values", []) or []:
        if isinstance(entry, dict) and isinstance(entry.get("value"), str):
            entry["value"] = _truncate(entry["value"])
    if isinstance(event.get("message"), str):
        event["message"] = _truncate(event["message"])
    log_entry = event.get("logentry")
    if isinstance(log_entry, dict) and isinstance(log_entry.get("message"), str):
        log_entry["message"] = _truncate(log_entry["message"])
    return event


# 全件送ると Sentry の無料枠をすぐ使い切るため、未設定時は1割にとどめる。
DEFAULT_TRACES_SAMPLE_RATE = 0.1

# ECS のヘルスチェックが数秒おきに叩き、/metrics は監視が定期的に取りに来るため、送ると枠を食うだけになる。
_UNTRACED_PATHS = frozenset({"/health", "/healthz", "/metrics"})


def _traces_sample_rate_from_env() -> float:
    """SENTRY_TRACES_SAMPLE_RATE（0〜1）を読む。読めない値・範囲外は既定値にする。"""
    raw = os.getenv("SENTRY_TRACES_SAMPLE_RATE", "").strip()
    if not raw:
        return DEFAULT_TRACES_SAMPLE_RATE
    try:
        rate = float(raw)
    except ValueError:
        rate = -1.0
    if not 0.0 <= rate <= 1.0:
        logger.warning("SENTRY_TRACES_SAMPLE_RATE が不正なため既定値を使う value=%s", raw)
        return DEFAULT_TRACES_SAMPLE_RATE
    return rate


def _make_traces_sampler(rate: float) -> Callable[[dict[str, Any]], float]:
    """送るトレースを選ぶ。上流（Backend）の判断を引き継ぎ、ヘルスチェックは送らない。"""

    def sampler(sampling_context: dict[str, Any]) -> float:
        # 0 は「止める」設定。上流が送ると決めていても送らない
        if rate == 0.0:
            return 0.0
        parent = sampling_context.get("parent_sampled")
        if parent is not None:
            return 1.0 if parent else 0.0
        scope = sampling_context.get("asgi_scope")
        if isinstance(scope, dict) and scope.get("path") in _UNTRACED_PATHS:
            return 0.0
        return rate

    return sampler


# 原因の特定には先頭で足り、それ以上は本文の持ち出しになりやすい。
MAX_SENTRY_MESSAGE_CHARS = 300


def _truncate(message: str) -> str:
    if len(message) <= MAX_SENTRY_MESSAGE_CHARS:
        return message
    return message[:MAX_SENTRY_MESSAGE_CHARS] + "…(truncated)"


def init_sentry() -> bool:
    # RAG 専用プロジェクトの DSN を優先する。staging は Backend と .env を共有するため、
    # 同じ SENTRY_DSN だと RAG のイベントが Backend のプロジェクトに混ざる。
    dsn = os.getenv("RAG_SENTRY_DSN", "").strip() or os.getenv("SENTRY_DSN", "").strip()
    if not dsn:
        return False

    import sentry_sdk
    from sentry_sdk.integrations.fastapi import FastApiIntegration
    from sentry_sdk.integrations.starlette import StarletteIntegration

    env = os.getenv("APP_ENV", "").strip() or "development"
    release = os.getenv("SENTRY_RELEASE", "").strip() or None
    rate = _traces_sample_rate_from_env()

    sentry_sdk.init(
        dsn=dsn,
        environment=env,
        release=release,
        send_default_pii=False,
        # トレース（性能の計測）。Sentry の Performance / Insights 画面はこれが無いと空になる。
        traces_sampler=_make_traces_sampler(rate),
        before_send=_scrub_event,
        before_send_transaction=_scrub_event,
        integrations=[
            StarletteIntegration(transaction_style="endpoint"),
            FastApiIntegration(transaction_style="endpoint"),
        ],
    )
    logger.info("sentry enabled environment=%s release=%s traces_sample_rate=%s", env, release or "-", rate)
    return True
