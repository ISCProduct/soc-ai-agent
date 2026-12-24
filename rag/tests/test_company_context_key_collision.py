"""企業コンテキストのキャッシュキー衝突（SOCAIAGENT-740）。

/company/context の jobs と persona、履歴書レビューの brief が同じキーに書かれても、互いに上書きしないこと。
"""
import asyncio
from unittest.mock import patch

import vector_store as vs
from tests.async_helpers import embed_from_sync
from models import CompanyContextRequest, ReviewRequest
from routers.company import upsert_company_context
from services.context import _gather_context
from tests.test_reembed_replace import EMB, FakeChroma, _docs

import pytest


@pytest.fixture
def chroma(monkeypatch):
    client = FakeChroma()
    monkeypatch.setattr(vs, "get_chroma_client", lambda: client)
    monkeypatch.delenv("RAG_COLLECTION_SUFFIX", raising=False)
    return client


def test_jobs_persona_brief_all_survive(chroma):
    with patch("main.embed_texts", new=embed_from_sync(lambda docs: [EMB] * len(docs))):
        for context_type, content in (("jobs", "求人情報"), ("persona", "人物像")):
            asyncio.run(
                upsert_company_context(
                    CompanyContextRequest(company_name="テスト株式会社", content=content, context_type=context_type)
                )
            )
        # 職種なしの履歴書レビュー（role=指定なし）が brief を company_context に書く
        _gather_context(ReviewRequest(company_name="テスト株式会社", company_context="ブリーフ", resume_text="x"))

    company = vs.parse_cache_key(vs.build_cache_key("company_research", "テスト株式会社"))["company"]
    assert _docs(chroma, vs.COLLECTION_COMPANY_CONTEXT, company) == ["ブリーフ", "人物像", "求人情報"]
    assert _docs(chroma, vs.COLLECTION_ES_REVIEW, company) == ["人物像", "求人情報"]
    assert _docs(chroma, vs.COLLECTION_INTERVIEW_HINTS, company) == ["人物像", "求人情報"]


def test_doc_ids_without_context_type_unchanged():
    # context_type なしの書き込み（企業調査・面接ヒントなど）は今までと同じID
    assert vs._doc_ids("A::指定なし", 1) == vs._doc_ids("A::指定なし", 1, context_type=None)
    assert vs._doc_ids("A::指定なし", 1) != vs._doc_ids("A::指定なし", 1, context_type="jobs")
    # 用途（doc_type。SOCAIAGENT-659）と種類（context_type）のどちらが違っても別の ID になる
    assert vs._doc_ids("A::指定なし", 1, "company_research", "jobs") != vs._doc_ids(
        "A::指定なし", 1, "es_review", "jobs"
    )
