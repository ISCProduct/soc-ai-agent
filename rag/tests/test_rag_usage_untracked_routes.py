"""SOCAIAGENT-1082: 使用量を返していなかった RAG 3経路（hints・context・student-search）が usage を返す。

AI を呼ぶテストのダブルは、本物と同じく usage_meter.record を呼ぶ。経路側は metering で囲んで
応答の usage に載せるだけ（ES 添削・再埋め込みと同じ形）。データはすべて合成。
"""
from __future__ import annotations

import asyncio
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import pytest

from models import CompanyHintsResponse
from services import cache as cache_mod
from services import embed as embed_mod
from services import usage_meter

HINTS = CompanyHintsResponse(style_tags=["深掘り"], top_questions=["志望動機は？"])


@pytest.fixture(autouse=True)
def _clear_hints_cache():
    cache_mod.clear_hints_result_cache()
    yield
    cache_mod.clear_hints_result_cache()


def _fake_parse(*_args, **_kwargs):
    usage_meter.record(SimpleNamespace(prompt_tokens=30, completion_tokens=10), "gpt-test")
    return HINTS.model_copy()


def _fake_embed(texts):
    usage_meter.record(SimpleNamespace(prompt_tokens=5 * len(texts), completion_tokens=0), "embed-test")
    return [[0.1, 0.2] for _ in texts]


def _post_hints(client):
    return client.post("/company/hints", json={
        "company_name": "合成テスト株式会社", "position": "エンジニア", "company_context": "合成の企業概要です。",
    })


def test_hints_returns_usage_and_lru_hit_has_none(client):
    """AI を呼んだら usage を返す。2回目（覚えた結果を返す）は AI を呼ばないので usage が無い（calls=0）。"""
    with patch("main._parse_hints_from_text", side_effect=_fake_parse), patch("main.set_cached_context"):
        first = _post_hints(client)
        second = _post_hints(client)

    assert first.status_code == second.status_code == 200
    usage = first.json()["usage"]
    assert usage["calls"] == 1
    assert usage["prompt_tokens"] == 30
    assert usage["by_model"][0]["model"] == "gpt-test"
    assert second.json()["cached"] is True
    assert second.json().get("usage") is None


def test_company_context_returns_embedding_usage(client):
    with patch("main.embed_texts", side_effect=_fake_embed), patch("routers.company.upsert_by_doc_type"):
        resp = client.post("/company/context", json={
            "company_name": "合成テスト株式会社", "context_type": "jobs", "content": "合成の求人情報です。",
        })

    assert resp.status_code == 200
    usage = resp.json()["usage"]
    assert usage["calls"] >= 1
    assert usage["by_model"][0]["model"] == "embed-test"


def test_student_search_index_and_query_return_usage(client):
    with patch("routers.student_search.embed_texts", side_effect=_fake_embed), \
         patch("routers.student_search.upsert_student"), \
         patch("routers.student_search.query_students", return_value=[{"user_id": 1, "score": 0.9}]):
        index = client.post("/student-search/index", json={"user_id": 1, "text": "合成のプロフィール"})
        query = client.post("/student-search/query", json={"query": "合成の検索文"})

    assert index.status_code == query.status_code == 200
    assert index.json()["usage"]["calls"] == 1
    assert query.json()["usage"]["calls"] == 1
    assert query.json()["hits"] == [{"user_id": 1, "score": 0.9}]


def test_embed_texts_records_tokens(monkeypatch):
    """埋め込みは LangChain が usage を返さないので、送るトークン数を数えて記録する。"""
    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "openai")
    fake = MagicMock()
    fake.embed_documents.return_value = [[0.1], [0.2]]
    with patch.object(embed_mod, "get_embeddings", return_value=fake), usage_meter.metering() as meter:
        asyncio.run(embed_mod.embed_texts(["合成の文その一", "合成の文その二"]))  # embed_texts は async（SOCAIAGENT-1039）

    rows = meter.by_model()
    assert len(rows) == 1
    assert rows[0]["calls"] == 1
    assert rows[0]["prompt_tokens"] > 0
    assert rows[0]["completion_tokens"] == 0


def test_embed_texts_local_provider_is_not_recorded(monkeypatch):
    """ローカルの埋め込みは OpenAI へ課金されないので記録しない。"""
    monkeypatch.setenv("RAG_EMBEDDING_PROVIDER", "local")
    fake = MagicMock()
    fake.embed_documents.return_value = [[0.1]]
    with patch.object(embed_mod, "get_embeddings", return_value=fake), usage_meter.metering() as meter:
        asyncio.run(embed_mod.embed_texts(["合成の文"]))  # embed_texts は async（SOCAIAGENT-1039）

    assert meter.is_empty()
