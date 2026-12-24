"""Chroma への保存・削除が失敗したら 200 を返さず 503 にする（SOCAIAGENT-1071）。本文は合成データ。"""
import asyncio
from unittest.mock import patch

import pytest

import vector_store as vs
from tests.test_reembed_replace import EMB, FakeChroma, FakeCollection


class BrokenCollection(FakeCollection):
    def upsert(self, ids, documents, embeddings, metadatas):
        raise RuntimeError("内部の詳細")

    def delete(self, ids=None, where=None):
        raise RuntimeError("内部の詳細")


class BrokenChroma(FakeChroma):
    def get_or_create_collection(self, name, metadata=None):
        return self.collections.setdefault(name, BrokenCollection(name, metadata))


@pytest.fixture
def broken(monkeypatch):
    chroma = BrokenChroma()
    monkeypatch.setattr(vs, "get_chroma_client", lambda: chroma)
    return chroma


def _post_context(client):
    with patch("main.embed_texts", side_effect=lambda docs: [EMB] * len(docs)):
        return client.post(
            "/company/context",
            json={"company_name": "架空商事", "content": "合成の求人情報", "context_type": "jobs"},
        )


def test_company_context_returns_503_when_upsert_fails(client, broken):
    res = _post_context(client)
    assert res.status_code == 503
    assert res.json() == {"detail": "company context write failed"}  # 例外文を出さない


def test_company_context_ok_when_chroma_works(client, monkeypatch):
    monkeypatch.setattr(vs, "get_chroma_client", lambda: FakeChroma())
    res = _post_context(client)
    assert res.status_code == 200, res.text
    assert res.json()["keys_updated"] == 3


def test_reembed_delete_returns_503_when_delete_fails(client, broken):
    # 削除対象の文書がある状態にしておく（対象が無ければ 0 件で正常）
    meta = vs._company_filter({"company": "架空商事", "company_hash": vs._company_hash("架空商事")})
    for name in vs.ALL_COLLECTIONS:
        col = broken.get_or_create_collection(vs.physical_collection_name(name))
        col.rows["doc-1"] = {"document": "合成", "metadata": dict(meta)}
    res = client.post("/vector/reembed", json={"company_name": "架空商事", "refresh": False})
    assert res.status_code == 503
    assert res.json() == {"detail": "vector delete failed"}


def test_search_cache_write_failure_is_only_logged(broken):
    from services.cache import set_cached_context

    with patch("main.embed_texts", side_effect=lambda docs: [EMB] * len(docs)):
        # 保存は async（SOCAIAGENT-1039）。await して実際に書き込みまで走らせ、例外が外へ出ないことを見る
        asyncio.run(
            set_cached_context(vs.build_cache_key("es_review", "架空商事", "general"), ["合成の要約"], doc_type="es_review")
        )
