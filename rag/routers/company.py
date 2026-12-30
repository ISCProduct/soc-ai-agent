"""企業ヒント・企業コンテキストエンドポイント。"""
from __future__ import annotations

import asyncio
import logging
import time

from fastapi import APIRouter, BackgroundTasks, HTTPException

from models import (
    CompanyContextRequest,
    CompanyContextResponse,
    CompanyHintsRequest,
    CompanyHintsResponse,
    ESReviewUsage,
)
from services import cache_metrics, usage_meter
from services.cache import get_hints_result, hints_result_key, put_hints_result, warm_sibling_collections
from services.chunking import split_and_embed
from services.sanitize import _sanitize_company_name_for_query, _sanitize_job_title
from vector_store import build_cache_key, upsert_by_doc_type

logger = logging.getLogger("main")

router = APIRouter()


async def _write_hints_context(cache_key: str, company_context: str) -> None:
    """概要を Chroma へ書く。応答の後（BackgroundTasks）で動き、失敗は応答に影響させずログに残す。"""
    import main as m

    started = time.monotonic()
    try:
        await m.set_cached_context(
            cache_key,
            [company_context],
            source="company_brief",
            doc_type="interview_hints",
        )
    except Exception:
        # set_cached_context は自分で握ってログを出すが、それ以外の失敗も応答の後なので握ってログに残す
        logger.exception("hints bg write failed key=%s", cache_key)
    finally:
        # Chroma の書き込み待ちを、応答の時間と分けて見る（SOCAIAGENT-1030）
        logger.info("hints bg write ms=%d", _ms_since(started))


@router.post("/company/hints", response_model=CompanyHintsResponse)
async def company_hints(request: CompanyHintsRequest, background_tasks: BackgroundTasks) -> CompanyHintsResponse:
    started = time.monotonic()
    # 入力値サニタイズ（#331: クエリインジェクション対策）
    safe_company_name = _sanitize_company_name_for_query(request.company_name)
    # 職種もプロンプトへ入る（hints.py の「職種:」は囲みブロックの外＝信頼領域）。
    # 他の呼び出し元は全て _sanitize_job_title を通しており、ここだけ抜けていた(#1591)。
    role_label = _sanitize_job_title(request.position) if request.position else "一般職"

    # 同じ（企業名, 職種, 概要）の結果を覚えていれば、Chroma も AI も呼ばずに返す（SOCAIAGENT-1030）。
    # キーにはサニタイズ前の企業名を入れて、表記違いの企業が同じキーにならないようにする（#938 と同じ）
    result_key = hints_result_key(request.company_name, role_label, request.company_context)
    remembered = get_hints_result(result_key)
    if remembered is not None:
        _log_hints_done(True, request.company_context, 0, started)
        return remembered

    # llm_ms は AI 単体ではなく、AI を含むヒント作成の時間。概要なしの経路では Chroma の検索も含む
    llm_started = time.monotonic()
    # AI の使用量を集めて応答に載せる（SOCAIAGENT-1082）。覚える結果には載せない。
    # 載せると、覚えた結果を返すたびに AI を呼んでいないのに同じ使用量が記録される
    with usage_meter.metering() as meter:
        result = await _build_hints(request, safe_company_name, role_label, background_tasks)
    put_hints_result(result_key, result)
    _log_hints_done(False, request.company_context, _ms_since(llm_started), started)
    return _with_usage(result, meter)


def _with_usage(result: CompanyHintsResponse, meter: usage_meter.UsageMeter) -> CompanyHintsResponse:
    usage = usage_meter.usage_payload(meter)
    if not usage:
        return result
    return result.model_copy(update={"usage": ESReviewUsage(**usage)})


def _ms_since(started: float) -> int:
    return int((time.monotonic() - started) * 1000)


def _log_hints_done(lru_hit: bool, company_context: str, llm_ms: int, started: float) -> None:
    # 当たり率と AI の時間を見る（SOCAIAGENT-1030）。企業名・概要の本文は出さない
    logger.info(
        "hints done lru_hit=%s context=%s llm_ms=%d total_ms=%d",
        lru_hit, bool(company_context), llm_ms, _ms_since(started),
    )


async def _build_hints(
        request: CompanyHintsRequest, safe_company_name: str, role_label: str, background_tasks: BackgroundTasks,
) -> CompanyHintsResponse:
    import main as m

    # #938: キャッシュキーはサニタイズ前の企業名のハッシュで衝突回避する
    cache_key = build_cache_key(
        "interview_hints", safe_company_name, role_label, company_original=request.company_name
    )
    # 履歴書レビュー側(resume_review)が同一企業を既に調査済みならWeb検索コストを共有する
    research_cache_key = build_cache_key(
        "resume_review", safe_company_name, role_label, company_original=request.company_name
    )

    # _parse_hints_from_text は同期で OpenAI を呼ぶ（ブロッキング）。async route のイベントループを
    # 止めないよう別スレッドに逃がす（SOCAIAGENT-1039）。
    async def parse_hints(text: str) -> CompanyHintsResponse:
        return await asyncio.to_thread(
            m._parse_hints_from_text, safe_company_name, role_label, text
        )

    # Backend 共有 brief があれば Search せず構造化（Phase 1B）
    if request.company_context:
        result = await parse_hints(request.company_context)
        # Chroma への書き込みは応答の後に回す（SOCAIAGENT-1030）。裏の企業調査と重なると書き込みが
        # 長く待たされ、応答がそのぶん遅れていた。書いた概要は、概要なしで呼ばれたときの検索に使われる。
        # 呼び出し元が先に切断しても BackgroundTasks は走る（tests/test_hints_speed.py で実サーバーで確認）
        background_tasks.add_task(_write_hints_context, cache_key, request.company_context)
        return result

    # キャッシュヒット: そのまま構造化して返す（自キー→履歴書レビュー側キーの順で確認）
    retrieved = await m.get_cached_context(
        cache_key, query=f"{safe_company_name} 面接 よく聞かれる質問"
    )
    if not retrieved:
        retrieved = await m.get_cached_context(
            research_cache_key, query=f"{safe_company_name} 採用 求める人物像"
        )
    if retrieved:
        cache_metrics.record(cache_metrics.CACHE_HIT, safe_company_name, doc_type="interview_hints")
        result = await parse_hints("\n\n".join(retrieved))
        # 受け取ったオブジェクトは書き換えず、コピーに印を付ける
        return result.model_copy(update={"cached": True})

    cache_metrics.record(cache_metrics.CACHE_MISS, safe_company_name, doc_type="interview_hints")

    # 既定はキャッシュ強制。明示オプトイン時のみ Web Search
    research_text = ""
    if m.ALLOW_WEB_SEARCH_FALLBACK:
        cache_metrics.record(cache_metrics.WEB_SEARCH_STARTED, safe_company_name, doc_type="interview_hints")
        research_text = await m._run_hints_web_search_async(safe_company_name, role_label) or ""
        if research_text:
            await m.set_cached_context(
                cache_key, [research_text], source="web_search", doc_type="interview_hints"
            )
            # 履歴書レビュー側でも同じ検索結果を再利用できるよう書き込む（Web検索の二重実行を防ぐ）
            await m.set_cached_context(
                research_cache_key, [research_text], source="web_search", doc_type="resume_review"
            )
            # ES添削・企業調査でも同じ企業なら再検索しないよう、別コレクションにも warm（既定オフ）
            await warm_sibling_collections(safe_company_name, research_text, request.company_name)
    else:
        logger.info(
            "hints cache miss; web_search skipped company=%s (RAG_ALLOW_WEB_SEARCH_FALLBACK=false)",
            safe_company_name,
        )

    return await parse_hints(research_text)


@router.post("/company/context", response_model=CompanyContextResponse)
async def upsert_company_context(request: CompanyContextRequest) -> CompanyContextResponse:
    """バックエンドが取得した求人情報・人物像をベクトルDBへ横断書き込みする。"""
    import main as m

    safe_company = _sanitize_company_name_for_query(request.company_name)
    # source は常に job_fetch。文書の種類はモデルが揃えた値（空白・未知は general）を使う。
    # jobs と persona は同じキーで後勝ちにならないよう残す（SOCAIAGENT-740）。
    raw_type = request.context_type or "general"
    source = "job_fetch"

    try:
        # トークン数で分割して chunk ごとに埋め込む（SOCAIAGENT-660）。埋め込みの使用量を集める（SOCAIAGENT-1082）
        with usage_meter.metering() as meter:
            chunked, embeddings = await split_and_embed([request.content], m.embed_texts)
    except Exception as exc:
        logger.exception("company context embed failed company=%s error=%s", safe_company, exc)
        raise HTTPException(status_code=500, detail="embedding failed") from exc

    # 用途横断: 企業単位（role=general）で各コレクションへ1回ずつ書き込み
    # 職種指定クエリは company fallback で再利用できる
    targets = [
        ("company_research", "指定なし"),
        ("es_review", "general"),
        ("interview_hints", "一般職"),
    ]
    # 空白だけの本文は書くものが無い。書いていないのに「更新した」と返さない
    if not chunked.chunks:
        targets = []
    keys_updated = 0
    try:
        for doc_type, role in targets:
            # Chroma への書き込みは同期でブロックするので別スレッドで行う（SOCAIAGENT-1039）
            await asyncio.to_thread(
                upsert_by_doc_type,
                company=safe_company,
                role=role,
                doc_type=doc_type,
                docs=chunked.chunks,
                embeddings=embeddings,
                groups=chunked.groups,
                source=source,
                company_original=request.company_name,
                # jobs と persona が同じキーで後勝ちにならないよう種類ごとに別文書にする（SOCAIAGENT-740）
                context_type=raw_type,
            )
            keys_updated += 1
    except Exception as exc:
        # 書けていないのに 200 を返さない。本文は固定文（例外文・登録内容は出さない。SOCAIAGENT-1071）
        logger.error("company context write failed company=%s error=%s", safe_company, type(exc).__name__)
        raise HTTPException(status_code=503, detail="company context write failed") from exc

    logger.info(
        "company context upserted company=%s type=%s source=%s keys=%d chars=%d chunks=%d",
        safe_company, request.context_type, source, keys_updated, len(request.content), len(chunked.chunks),
    )
    usage = usage_meter.usage_payload(meter)
    return CompanyContextResponse(
        status="ok",
        company=safe_company,
        context_type=request.context_type,
        keys_updated=keys_updated,
        usage=ESReviewUsage(**usage) if usage else None,
    )


@router.get("/company/cache-metrics")
def company_cache_metrics() -> dict:
    """企業コンテキスト取得経路のヒット率・Web Search 実行率（SOCAIAGENT-1038）。

    内部認証ミドルウェアの対象なので X-Internal-Token が要る。値はプロセスローカルの累計
    （ECS では1タスク分）。タスク横断の率は `rag.company_context` のログを集計する。
    """
    return cache_metrics.snapshot()
