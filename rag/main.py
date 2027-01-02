"""RAG Review API エントリポイント。

uvicorn main:app および `import main` / patch("main.*") 互換のため、
サービス層のシンボルをこのモジュール名前空間へ再エクスポートする。
"""
from __future__ import annotations

import datetime
import hmac
import json
import logging
import os
import re
import threading
import time
import uuid
from typing import Any, Callable

import openai as openai_module
from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse
from openai import OpenAI

from models import (  # noqa: F401 — re-export for import main / tests
    CompanyContextRequest,
    CompanyContextResponse,
    CompanyHintsRequest,
    CompanyHintsResponse,
    ESReviewRequest,
    ESReviewResponse,
    ESStarBreakdown,
    ReviewRequest,
    ReviewResponse,
    VectorReembedRequest,
    VectorReembedResponse,
    VectorStatusResponse,
)
from services.async_utils import _run_async  # noqa: F401
from services.cache import get_cached_context, set_cached_context  # noqa: F401
from services.context import _gather_context  # noqa: F401
from services.crew import run_crewai  # noqa: F401
from services.embed import (  # noqa: F401
    _truncate_text,
    cosine_similarity,
    embed_texts,
    retrieve_docs,
)
from services.es_review import _iter_es_review, _run_es_review, count_es_chars  # noqa: F401
from services.hints import (  # noqa: F401
    _parse_hints_from_text,
    _run_hints_web_search,
    _run_hints_web_search_async,
    _run_hints_web_search_pipeline,
)
from services.logging_setup import (
    _JsonFormatter,
    _trace_id_var,
    setup_logging,
)
from services.sentry_setup import init_sentry
from services.research import (  # noqa: F401
    _domain_trust_score,
    _extract_domains_from_text,
    _generate_search_queries,
    _run_web_search_pipeline,
    _save_search_log,
    _summarize_for_hiring,
    _web_search_openai,
    extract_output_text,
    rank_results_by_domain_trust,
    run_deep_research,
)
from services.sanitize import (  # noqa: F401
    _sanitize_company_name_for_query,
    _sanitize_job_title,
)
from services.settings import (  # noqa: F401 — re-export; patches target main.*
    ALLOW_WEB_SEARCH_FALLBACK,
    CACHE_TTL_SECONDS,
    CREWAI_VERBOSE,
    DEFAULT_CACHE_TTL_SECONDS,
    DEFAULT_EMBED_MAX_RETRIES,
    DEFAULT_HINTS_PARSE_MAX_TOKENS,
    DEFAULT_MAX_EMBED_TOKENS,
    DEFAULT_RESUME_REVIEW_INPUT_CHAR_LIMIT,
    DEFAULT_SEARCH_LOG_DIR,
    DEFAULT_WEB_SEARCH_MODEL,
    EMBED_MAX_RETRIES,
    HINTS_PARSE_MAX_TOKENS,
    INTERNAL_TOKEN_HEADER,
    MAX_EMBED_TOKENS,
    OPENAI_TIMEOUT_SEC,
    RESUME_REVIEW_INPUT_CHAR_LIMIT,
    SEARCH_LOG_DIR,
    STRICT_DEEP_RESEARCH,
    USE_DEEP_RESEARCH,
    WEB_SEARCH_MODEL,
    _INTERNAL_AUTH_EXEMPT_PATHS,
)
from vector_store import (  # noqa: E402, F401
    _sanitize_collection_name,
    backfill_failed_collections,
    backfill_fetched_at_ts,
    build_cache_key,
    delete_company_documents,
    describe_backend as describe_chroma_backend,
    get_cached_documents,
    get_chroma_client,
    require_backend,
    get_index_status,
    ping_chroma,
    set_cached_documents,
    upsert_by_doc_type,
)

logger = setup_logging()

# エラートラッキング（#1185）。DSN 未設定時は no-op。
init_sentry()

app = FastAPI()

# Training export endpoints (registered from training_api.py)
import training_api  # noqa: E402
from prometheus_fastapi_instrumentator import Instrumentator  # noqa: E402

training_api.register(app)

# メトリクス（#1186）。/metrics は内部認証ミドルウェアの対象なので、
# X-Internal-Token が無いリクエストは 401 になる（免除パスに入れないこと）。
# Prometheus を常設せず、必要なときだけスクレイプする運用。
Instrumentator().instrument(app).expose(app, include_in_schema=False)


@app.middleware("http")
async def _internal_auth_middleware(request: Request, call_next: Callable) -> Any:
    if request.url.path in _INTERNAL_AUTH_EXEMPT_PATHS:
        return await call_next(request)

    expected = os.getenv("RAG_INTERNAL_TOKEN", "").strip()
    if not expected:
        logger.error("RAG_INTERNAL_TOKEN が未設定のためリクエストを拒否します（フェイルクローズ）")
        return JSONResponse(
            status_code=503,
            content={"detail": "Service Unavailable: internal authentication not configured"},
        )

    provided = request.headers.get(INTERNAL_TOKEN_HEADER, "")
    if not hmac.compare_digest(provided.encode("utf-8"), expected.encode("utf-8")):
        logger.warning("内部認証トークンが不正なリクエストを拒否しました path=%s", request.url.path)
        return JSONResponse(status_code=401, content={"detail": "Unauthorized"})

    return await call_next(request)


# \A ... \Z を使う。Python の $ は末尾の改行の直前にもマッチするため、
# ^...$ だと "abc\n" が通ってしまい、改行入りの値がログとレスポンスヘッダーへ流れる。
_TRACE_ID_PATTERN = re.compile(r"\A[A-Za-z0-9_-]{1,64}\Z")


def _safe_trace_id(value: str | None) -> str | None:
    """外部から渡されたトレースIDを検証する。

    この値はログとレスポンスヘッダーに出るため、英数字とハイフン・アンダースコアのみ許可し、
    長さも制限する。不正な値は None を返して呼び出し側で自前生成させる。
    """
    if value and _TRACE_ID_PATTERN.match(value):
        return value
    return None


def _log_access(request: Request, trace_id: str, status: int, start: float) -> None:
    """アクセスログ（JSON 1行）。時刻は UTC。例外で終わった要求も出せるよう切り出してある(#774)。"""
    level = "INFO" if status < 400 else ("WARN" if status < 500 else "ERROR")
    payload = {
        "time": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "level": level,
        "logger": __name__,
        "message": "http request",
        "trace_id": trace_id,
        "method": request.method,
        "path": request.url.path,
        "status": status,
        "duration_ms": int((time.time() - start) * 1000),
    }
    print(json.dumps(payload, ensure_ascii=False), flush=True)


@app.middleware("http")
async def _trace_id_middleware(request: Request, call_next: Callable) -> Any:
    # Backend は X-Request-ID で自身のリクエストIDを送る(#1188)。
    # X-Trace-ID を正としつつ、無い場合は X-Request-ID を採用してログを突き合わせられるようにする。
    trace_id = _safe_trace_id(request.headers.get("X-Trace-ID")) or _safe_trace_id(
        request.headers.get("X-Request-ID")
    ) or str(uuid.uuid4())
    token = _trace_id_var.set(trace_id)
    start = time.time()
    try:
        try:
            response = await call_next(request)
        except Exception:
            # 想定外の例外。応答は FastAPI が 500 にするので、同じ値でログだけ残して再 raise する
            _log_access(request, trace_id, 500, start)
            raise
        _log_access(request, trace_id, response.status_code, start)
        response.headers["X-Trace-ID"] = trace_id
        response.headers["X-Request-ID"] = trace_id
        return response
    finally:
        _trace_id_var.reset(token)


@app.on_event("startup")
def check_chroma_backend() -> None:
    """繋ぎ先が無いまま起動して、検索が黙って全部失敗するのを防ぐ（SOCAIAGENT-1105）。"""
    require_backend()


@app.on_event("startup")
def log_openai_version() -> None:
    version = getattr(openai_module, "__version__", "unknown")
    has_responses = hasattr(openai_module.OpenAI, "responses")
    logger.info("openai version=%s responses_api=%s", version, has_responses)
    logger.info("vector_store backend=%s", describe_chroma_backend())


def _backfill_retry_settings() -> tuple:
    """起動時の backfill の試行回数と、最初の待ち時間（秒）。待ちは試すたびに倍にする。"""
    try:
        attempts = max(1, int(os.getenv("RAG_BACKFILL_ATTEMPTS", "4")))
    except ValueError:
        attempts = 4
    try:
        delay = max(0.0, float(os.getenv("RAG_BACKFILL_RETRY_DELAY_SEC", "5")))
    except ValueError:
        delay = 5.0
    return attempts, delay


def _run_fetched_at_ts_backfill() -> None:
    """起動時の backfill。失敗したら（chroma に届かない・一部のコレクションが失敗した）待って試し直す。

    chroma は独立した ECS サービスなので、rag-review の起動時にまだ届かないことがある。既定
    （RAG_ALLOW_WEB_SEARCH_FALLBACK=false）では検索で取り直されないので、補えなかった文書は
    TTL 切れまで見えなくなる。そのため数回まで試し直す。最後まで失敗しても起動は止めない。
    """
    attempts, delay = _backfill_retry_settings()
    for attempt in range(1, attempts + 1):
        try:
            result = backfill_fetched_at_ts(get_chroma_client(), apply=True)
            failed = backfill_failed_collections(result)
            if not failed:
                logger.info("fetched_at_ts backfill done result=%s", result)
                return
            logger.warning(
                "fetched_at_ts backfill failed attempt=%d/%d collections=%s result=%s", attempt, attempts, failed, result
            )
        except Exception as exc:  # 失敗しても起動は止めない
            logger.warning("fetched_at_ts backfill failed attempt=%d/%d error=%s", attempt, attempts, exc)
        if attempt < attempts:
            time.sleep(delay * (2 ** (attempt - 1)))
    logger.warning("fetched_at_ts backfill gave up after %d attempts (next startup will retry)", attempts)


@app.on_event("startup")
def start_fetched_at_ts_backfill() -> None:
    """既存の文書に fetched_at_ts を補う backfill を、起動時にバックグラウンドで1回流す（SOCAIAGENT-659）。

    検索は TTL を fetched_at_ts の where で絞るので、補っていない文書は検索に当たらない。
    通常の push デプロイでも既存のキャッシュが残るよう、新しい rag-review が起動するたびに流す。
    何度流しても同じ結果になり、デプロイ中に旧版が書いた文書も次の起動で補われる。
    RAG_BACKFILL_ON_STARTUP=0 で止められる（手動は scripts/backfill_fetched_at_ts.py）。
    失敗したら RAG_BACKFILL_ATTEMPTS 回まで、RAG_BACKFILL_RETRY_DELAY_SEC 秒から倍々に待って試し直す。
    """
    if os.getenv("RAG_BACKFILL_ON_STARTUP", "1").strip().lower() in ("0", "false", "off"):
        return
    threading.Thread(target=_run_fetched_at_ts_backfill, name="fetched-at-ts-backfill", daemon=True).start()


# ルーター登録
from routers import company, company_research, es, health, resume, student_search, vector  # noqa: E402

app.include_router(health.router)
app.include_router(resume.router)
app.include_router(company.router)
app.include_router(vector.router)
app.include_router(es.router)
app.include_router(student_search.router)
app.include_router(company_research.router)

# テスト互換: logging セットアップ別名
_setup_logging = setup_logging
