"""環境変数由来の設定値。"""
from __future__ import annotations

import logging
import math
import os
from typing import Optional


def env_str(name: str) -> str:
    """文字列の環境変数。未設定は空文字。前後の空白は落とす。"""
    return os.getenv(name, "").strip()


def env_int(name: str, default: int, minimum: Optional[int] = None) -> int:
    """整数の環境変数。未設定・数値でない値は default。minimum より小さければ minimum にして警告する。"""
    raw = os.getenv(name, "").strip()
    if not raw:
        return default
    try:
        value = int(raw)
    except ValueError:
        logging.getLogger("main").warning("invalid %s=%r; using %d", name, raw, default)
        return default
    if minimum is not None and value < minimum:
        logging.getLogger("main").warning("%s=%d is below the minimum; using %d", name, value, minimum)
        return minimum
    return value


def env_positive_float(name: str, default: float) -> float:
    """正の有限な小数の環境変数。未設定は default。数値でない・0 以下は default にして警告する。"""
    raw = os.getenv(name, "").strip()
    if not raw:
        return default
    try:
        value = float(raw)
    except ValueError:
        value = 0.0
    if not math.isfinite(value) or value <= 0:
        logging.getLogger("main").warning("invalid %s=%r; using %s", name, raw, default)
        return default
    return value


DEFAULT_CACHE_TTL_SECONDS = 86400
DEFAULT_MAX_EMBED_TOKENS = 8191
DEFAULT_EMBED_MAX_RETRIES = 3
DEFAULT_HINTS_PARSE_MAX_TOKENS = 600
DEFAULT_RESUME_REVIEW_INPUT_CHAR_LIMIT = 10000
# #996: embeddings経路(langchain_runtime.py)は既にRAG_OPENAI_TIMEOUT_SEC経由で
# タイムアウトを設定済みだったが、chat.completions.create/responses.create系
# (research.py/es_review.py/hints.py/resume.py)は未設定でOpenAI側の応答が
# 極端に遅延するとハングしうる状態だった。同じ環境変数・既定値で統一する。
DEFAULT_OPENAI_TIMEOUT_SEC = 60.0

# 採点（評価）の呼び出しだけに使う温度と seed（SOCAIAGENT-699）。
# 同一入力での点のゆらぎを下げるため、Backend の面接レポート（interview.ReportTemperature /
# ReportSeed, SOCAIAGENT-513）と同じ値にそろえる。seed は best effort で完全一致は保証されない。
# 改善文の生成は表現の幅が要るので、これを使わず従来の温度のままにする。
SCORING_TEMPERATURE = 0.01
SCORING_SEED = 513

DEFAULT_WEB_SEARCH_MODEL = "gpt-4o-mini"
DEFAULT_SEARCH_LOG_DIR = "/app/search_logs"

CACHE_TTL_SECONDS = int(os.getenv("RAG_SEARCH_CACHE_TTL_SECONDS", str(DEFAULT_CACHE_TTL_SECONDS)))
# Phase 1B (#557): Read 経路の既定はキャッシュ/呼び出し元 brief のみ（Search/$0）
USE_DEEP_RESEARCH = os.getenv("RAG_USE_DEEP_RESEARCH", "false").lower() == "true"
ALLOW_WEB_SEARCH_FALLBACK = os.getenv(
    "RAG_ALLOW_WEB_SEARCH_FALLBACK",
    os.getenv("RAG_ALLOW_DUCKDUCKGO_FALLBACK", "false"),
).lower() == "true"
STRICT_DEEP_RESEARCH = os.getenv("RAG_DEEP_RESEARCH_STRICT", "false").lower() == "true"
CREWAI_VERBOSE = os.getenv("RAG_CREWAI_VERBOSE", "false").lower() == "true"
MAX_EMBED_TOKENS = int(os.getenv("RAG_MAX_EMBED_TOKENS", str(DEFAULT_MAX_EMBED_TOKENS)))
EMBED_MAX_RETRIES = int(os.getenv("RAG_EMBED_MAX_RETRIES", str(DEFAULT_EMBED_MAX_RETRIES)))
OPENAI_TIMEOUT_SEC = float(os.getenv("RAG_OPENAI_TIMEOUT_SEC", str(DEFAULT_OPENAI_TIMEOUT_SEC)))
HINTS_PARSE_MAX_TOKENS = int(os.getenv("RAG_HINTS_PARSE_MAX_TOKENS", str(DEFAULT_HINTS_PARSE_MAX_TOKENS)))
RESUME_REVIEW_INPUT_CHAR_LIMIT = int(
    os.getenv("RAG_REVIEW_RESUME_CHAR_LIMIT", str(DEFAULT_RESUME_REVIEW_INPUT_CHAR_LIMIT)))
WEB_SEARCH_MODEL = os.getenv("OPENAI_WEB_SEARCH_MODEL", DEFAULT_WEB_SEARCH_MODEL)
SEARCH_LOG_DIR = os.getenv("RAG_SEARCH_LOG_DIR", DEFAULT_SEARCH_LOG_DIR)

INTERNAL_TOKEN_HEADER = "X-Internal-Token"
_INTERNAL_AUTH_EXEMPT_PATHS = frozenset({"/health", "/healthz"})
