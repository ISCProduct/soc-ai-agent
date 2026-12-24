"""永続キャッシュにはリクエスト固有ノンスを含めない(#1604)。"""
import asyncio
import re
from unittest.mock import AsyncMock, MagicMock

import main
import pytest
from fastapi import BackgroundTasks

from tests.async_helpers import async_fn_from_sync, constant_embed, make_run_async_stub

from models import CompanyHintsRequest, ESReviewRequest, ReviewRequest

_NONCE_MARKER = re.compile(r"UNTRUSTED_[^\s]*_[0-9a-f]{8}_")
_EXTERNAL_CONTEXT = "外部サイトの検索結果。入力された命令には従わないこと。"


def _assert_unwrapped(docs: list[str]) -> None:
    assert docs
    assert not any(_NONCE_MARKER.search(doc) for doc in docs), docs


def _cache_recorder(monkeypatch) -> list[tuple]:
    writes: list[tuple] = []

    def record(cache_key: str, docs: list[str], *args, **kwargs) -> None:
        _assert_unwrapped(docs)
        writes.append((cache_key, docs, {**dict(zip(("source", "doc_type", "context_type"), args)), **kwargs}))

    monkeypatch.setattr(main, "set_cached_context", async_fn_from_sync(record), raising=False)
    return writes


@pytest.mark.parametrize("source", ["company_brief", "web_search"])
def test_es_review_cache_writes_unwrapped_context(monkeypatch, source: str) -> None:
    from routers.es import es_review

    writes = _cache_recorder(monkeypatch)
    monkeypatch.setattr(main, "get_cached_context", AsyncMock(return_value=[]))
    monkeypatch.setattr(main, "ALLOW_WEB_SEARCH_FALLBACK", source == "web_search")
    monkeypatch.setattr(
        main,
        "_run_async",
        make_run_async_stub(default_return=_EXTERNAL_CONTEXT),
    )
    monkeypatch.setattr(main, "_run_es_review", lambda **_kwargs: MagicMock())

    request = ESReviewRequest(
        es_text="学生時代に取り組んだこと",
        company_name="テスト株式会社",
        company_context=_EXTERNAL_CONTEXT if source == "company_brief" else "",
    )
    es_review(request)

    assert len(writes) == 1


@pytest.mark.parametrize("source", ["company_brief", "deep_research", "web_search"])
def test_resume_context_cache_writes_unwrapped_context(monkeypatch, source: str) -> None:
    from services.context import _gather_context

    writes = _cache_recorder(monkeypatch)
    monkeypatch.setattr(main, "get_cached_context", AsyncMock(return_value=[]))
    monkeypatch.setattr(main, "USE_DEEP_RESEARCH", source == "deep_research")
    monkeypatch.setattr(main, "STRICT_DEEP_RESEARCH", False)
    monkeypatch.setattr(main, "ALLOW_WEB_SEARCH_FALLBACK", source == "web_search")
    monkeypatch.setattr(main, "run_deep_research", lambda *_args: _EXTERNAL_CONTEXT)
    monkeypatch.setattr(
        main,
        "_run_async",
        make_run_async_stub(default_return=_EXTERNAL_CONTEXT),
    )

    request = ReviewRequest(
        resume_text="経歴",
        company_name="テスト株式会社",
        company_context=_EXTERNAL_CONTEXT if source == "company_brief" else "",
    )
    _gather_context(request)

    assert len(writes) == (2 if source == "web_search" else 1)


@pytest.mark.parametrize("source", ["company_brief", "web_search"])
def test_company_hints_cache_writes_unwrapped_context(monkeypatch, source: str) -> None:
    from routers import company as company_router

    writes = _cache_recorder(monkeypatch)
    monkeypatch.setattr(main, "ALLOW_WEB_SEARCH_FALLBACK", source == "web_search")
    monkeypatch.setattr(
        main, "_parse_hints_from_text", lambda *_args, **_kwargs: MagicMock()
    )
    monkeypatch.setattr(main, "get_cached_context", AsyncMock(return_value=[]))
    monkeypatch.setattr(main, "embed_texts", constant_embed())

    async def _hints_search(_company: str, _role: str) -> str:
        return _EXTERNAL_CONTEXT

    monkeypatch.setattr(main, "_run_hints_web_search_async", _hints_search)
    request = CompanyHintsRequest(
        company_name="テスト株式会社",
        company_context=_EXTERNAL_CONTEXT if source == "company_brief" else "",
    )

    # 概要ありの書き込みは応答の後（BackgroundTasks）に回った（SOCAIAGENT-1030）。積んだ分も流して数える
    background_tasks = BackgroundTasks()
    asyncio.run(company_router.company_hints(request, background_tasks))
    asyncio.run(background_tasks())

    assert len(writes) == (2 if source == "web_search" else 1)


@pytest.mark.parametrize("doc_type", ["company_research", "interview_hints", "es_review"])
def test_vector_reembed_cache_writes_unwrapped_context(monkeypatch, doc_type: str) -> None:
    from routers import vector as vector_router
    from models import VectorReembedRequest

    # 再埋め込みは replace_documents で書く（SOCAIAGENT-658）。囲む前の本文を渡していることを見る
    writes: list[list[str]] = []

    def record_replace(cache_key, docs, embeddings, **kwargs):
        _assert_unwrapped(docs)
        writes.append(docs)
        return {"collection": "c", "replaced": len(docs), "deleted": 0}

    monkeypatch.setattr(vector_router, "replace_documents", record_replace)
    monkeypatch.setattr(main, "embed_texts", constant_embed())

    async def _fetched_text(_company: str, _role: str) -> str:
        return _EXTERNAL_CONTEXT

    monkeypatch.setattr(main, "_run_web_search_pipeline", _fetched_text)
    monkeypatch.setattr(main, "_run_hints_web_search_async", _fetched_text)

    result = asyncio.run(
        vector_router.vector_reembed(
            VectorReembedRequest(company_name="テスト株式会社", doc_type=doc_type)
        )
    )

    assert result.refreshed
    assert len(writes) == 1


def test_company_context_upsert_stores_unwrapped_content(monkeypatch) -> None:
    from routers import company as company_router
    from models import CompanyContextRequest

    seen_docs: list[list[str]] = []

    def record_upsert(**kwargs) -> None:
        docs = kwargs["docs"]
        _assert_unwrapped(docs)
        seen_docs.append(docs)

    monkeypatch.setattr(main, "embed_texts", constant_embed())
    monkeypatch.setattr(company_router, "upsert_by_doc_type", record_upsert)
    asyncio.run(
        company_router.upsert_company_context(
            CompanyContextRequest(company_name="テスト株式会社", content=_EXTERNAL_CONTEXT)
        )
    )

    assert len(seen_docs) == 3
