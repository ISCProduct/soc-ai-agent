"""企業ヒント・企業コンテキストエンドポイント。"""
from __future__ import annotations

import logging

from fastapi import APIRouter, HTTPException

from models import (
    CompanyContextRequest,
    CompanyContextResponse,
    CompanyHintsRequest,
    CompanyHintsResponse,
)
from services import cache_metrics
from services.cache import warm_sibling_collections
from services.chunking import split_and_embed
from services.sanitize import _sanitize_company_name_for_query, _sanitize_job_title
from vector_store import build_cache_key, upsert_by_doc_type

logger = logging.getLogger("main")

router = APIRouter()


@router.post("/company/hints", response_model=CompanyHintsResponse)
def company_hints(request: CompanyHintsRequest) -> CompanyHintsResponse:
    import main as m

    # 入力値サニタイズ（#331: クエリインジェクション対策）
    safe_company_name = _sanitize_company_name_for_query(request.company_name)
    # 職種もプロンプトへ入る（hints.py の「職種:」は囲みブロックの外＝信頼領域）。
    # 他の呼び出し元は全て _sanitize_job_title を通しており、ここだけ抜けていた(#1591)。
    role_label = _sanitize_job_title(request.position) if request.position else "一般職"
    # #938: キャッシュキーはサニタイズ前の企業名のハッシュで衝突回避する
    cache_key = build_cache_key(
        "interview_hints", safe_company_name, role_label, company_original=request.company_name
    )
    # 履歴書レビュー側(resume_review)が同一企業を既に調査済みならWeb検索コストを共有する
    research_cache_key = build_cache_key(
        "resume_review", safe_company_name, role_label, company_original=request.company_name
    )

    # Backend 共有 brief があれば Search せず構造化（Phase 1B）
    if request.company_context:
        m.set_cached_context(
            cache_key,
            [request.company_context],
            source="company_brief",
            doc_type="interview_hints",
        )
        return m._parse_hints_from_text(safe_company_name, role_label, request.company_context)

    # キャッシュヒット: そのまま構造化して返す（自キー→履歴書レビュー側キーの順で確認）
    retrieved = m.get_cached_context(
        cache_key, query=f"{safe_company_name} 面接 よく聞かれる質問"
    )
    if not retrieved:
        retrieved = m.get_cached_context(
            research_cache_key, query=f"{safe_company_name} 採用 求める人物像"
        )
    if retrieved:
        cache_metrics.record(cache_metrics.CACHE_HIT, safe_company_name, doc_type="interview_hints")
        result = m._parse_hints_from_text(safe_company_name, role_label, "\n\n".join(retrieved))
        result.cached = True
        return result

    cache_metrics.record(cache_metrics.CACHE_MISS, safe_company_name, doc_type="interview_hints")

    # 既定はキャッシュ強制。明示オプトイン時のみ Web Search
    research_text = ""
    if m.ALLOW_WEB_SEARCH_FALLBACK:
        cache_metrics.record(cache_metrics.WEB_SEARCH_STARTED, safe_company_name, doc_type="interview_hints")
        research_text = m._run_hints_web_search(safe_company_name, role_label) or ""
        if research_text:
            m.set_cached_context(
                cache_key, [research_text], source="web_search", doc_type="interview_hints"
            )
            # 履歴書レビュー側でも同じ検索結果を再利用できるよう書き込む（Web検索の二重実行を防ぐ）
            m.set_cached_context(
                research_cache_key, [research_text], source="web_search", doc_type="resume_review"
            )
            # ES添削・企業調査でも同じ企業なら再検索しないよう、別コレクションにも warm（既定オフ）
            warm_sibling_collections(safe_company_name, research_text, request.company_name)
    else:
        logger.info(
            "hints cache miss; web_search skipped company=%s (RAG_ALLOW_WEB_SEARCH_FALLBACK=false)",
            safe_company_name,
        )

    return m._parse_hints_from_text(safe_company_name, role_label, research_text)


@router.post("/company/context", response_model=CompanyContextResponse)
def upsert_company_context(request: CompanyContextRequest) -> CompanyContextResponse:
    """バックエンドが取得した求人情報・人物像をベクトルDBへ横断書き込みする。"""
    import main as m

    safe_company = _sanitize_company_name_for_query(request.company_name)
    # source は常に job_fetch。文書の種類はモデルが揃えた値（空白・未知は general）を使う。
    # jobs と persona は同じキーで後勝ちにならないよう残す（SOCAIAGENT-740）。
    raw_type = request.context_type or "general"
    source = "job_fetch"

    try:
        # トークン数で分割して chunk ごとに埋め込む（SOCAIAGENT-660）
        chunked, embeddings = split_and_embed([request.content], m.embed_texts)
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
    for doc_type, role in targets:
        upsert_by_doc_type(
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

    logger.info(
        "company context upserted company=%s type=%s source=%s keys=%d chars=%d chunks=%d",
        safe_company, request.context_type, source, keys_updated, len(request.content), len(chunked.chunks),
    )
    return CompanyContextResponse(
        status="ok",
        company=safe_company,
        context_type=request.context_type,
        keys_updated=keys_updated,
    )


@router.get("/company/cache-metrics")
def company_cache_metrics() -> dict:
    """企業コンテキスト取得経路のヒット率・Web Search 実行率（SOCAIAGENT-1038）。

    内部認証ミドルウェアの対象なので X-Internal-Token が要る。値はプロセスローカルの累計
    （ECS では1タスク分）。タスク横断の率は `rag.company_context` のログを集計する。
    """
    return cache_metrics.snapshot()
