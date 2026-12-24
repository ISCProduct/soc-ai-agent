"""企業研究AIの文章の分割・登録・検索（SOCAIAGENT-725）。本文は合成データ。"""
from __future__ import annotations

from unittest.mock import AsyncMock, MagicMock, patch

from tests.async_helpers import async_fn_from_sync

import company_research_store as store


class ChromaCollectionName(str):
    """Chroma 0.6.x の list_collections() が返す文字列サブクラス。"""

    @property
    def name(self):
        raise NotImplementedError


def test_split_text_respects_size_and_overlap():
    text = "当社は合成データの会社です。" * 100  # 1400字
    chunks = store.split_text(text, size=300, overlap=50)
    assert len(chunks) >= 4
    assert all(len(c) <= 300 for c in chunks)
    # 隣どうしは重なる（文脈が切れない）
    assert chunks[1][:20] in chunks[0]


def test_split_text_long_sentence_and_empty():
    assert store.split_text("") == []
    chunks = store.split_text("あ" * 1000, size=300, overlap=50)
    assert all(len(c) <= 300 for c in chunks)
    assert "".join(chunks).count("あ") >= 1000


def _collection():
    col = MagicMock()
    client = MagicMock(get_or_create_collection=MagicMock(return_value=col))
    return col, client


def test_index_replaces_document_chunks(client):
    col, chroma = _collection()
    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=async_fn_from_sync(lambda ts: [[0.1, 0.2] for _ in ts])):
        res = client.post("/company-research/index", json={
            "company_id": 5,
            "documents": [{"document_id": 11, "source_type": "edinet", "title": "事業の内容", "url": "https://example.com/x",
                           "as_of": "2025-03-31", "body": "合成の事業説明です。" * 10}],
        })
    assert res.status_code == 200, res.text
    body = res.json()
    assert body["chunks"] >= 1
    assert body["usage"]["calls"] == 1 and body["usage"]["prompt_tokens"] > 0
    # 新しいチャンクを先に入れてから、余った古いチャンクだけを消す（登録に失敗しても検索できなくならない）
    assert col.upsert.called
    n = res.json()["chunks"]
    col.delete.assert_called_once_with(where={"$and": [{"document_id": 11}, {"chunk_index": {"$gte": n}}]})
    meta = col.upsert.call_args.kwargs["metadatas"][0]
    assert meta["company_id"] == 5 and meta["document_id"] == 11 and meta["source_type"] == "edinet"


def test_index_embeds_outside_lock(client):
    """埋め込み（外部サービス待ち）の間は、他の企業の操作を止めない。"""
    import threading

    col, chroma = _collection()
    acquired: list[bool] = []

    def embed(ts):
        def try_lock():
            ok = store._COMPANY_RESEARCH_INDEX_LOCK.acquire(blocking=False)
            if ok:
                store._COMPANY_RESEARCH_INDEX_LOCK.release()
            acquired.append(ok)
        t = threading.Thread(target=try_lock)
        t.start()
        t.join()
        return [[0.1, 0.2] for _ in ts]

    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=async_fn_from_sync(embed)):
        res = client.post("/company-research/index", json={
            "company_id": 5,
            "documents": [{"document_id": 11, "source_type": "edinet", "body": "合成の事業説明です。"}],
        })
    assert res.status_code == 200, res.text
    assert acquired == [True]


def test_index_rejects_stale_vectors_after_reset_during_embedding(client):
    """埋め込み中にリセット・削除が走ったら、古いベクトルを書き込まない（Backend は次回また送る）。"""
    col, chroma = _collection()
    chroma.list_collections.return_value = []

    def embed(ts):
        store.reset_collection()
        return [[0.1, 0.2] for _ in ts]

    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=async_fn_from_sync(embed)):
        res = client.post("/company-research/index", json={
            "company_id": 5,
            "documents": [{"document_id": 11, "source_type": "edinet", "body": "合成の事業説明です。"}],
        })
    assert res.status_code == 409, res.text
    col.upsert.assert_not_called()


def test_query_filters_by_company(client):
    col, chroma = _collection()
    col.query.return_value = {
        "documents": [["自社の文章", "他社の文章"]],
        "metadatas": [[{"company_id": 5, "title": "事業の内容"}, {"company_id": 99, "title": "他社"}]],
        "distances": [[0.1, 0.2]],
    }
    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=AsyncMock(return_value=[[0.3, 0.4]])):
        res = client.post("/company-research/query", json={"company_ids": [5], "question": "何をしている会社？"})
    assert res.status_code == 200, res.text
    assert col.query.call_args.kwargs["where"] == {"company_id": 5}
    hits = res.json()["hits"]
    # where をすり抜けた他社の文章も返さない
    assert [h["text"] for h in hits] == ["自社の文章"]
    assert abs(hits[0]["score"] - 0.9) < 1e-9


def _per_company_query(docs_by_company):
    """where の company_id ごとに、距離の近い順の文書を n_results 件まで返すスタブ。"""
    def query(*, query_embeddings, n_results, where, include):
        cid = where["company_id"]
        rows = docs_by_company.get(cid, [])[:n_results]
        return {
            "documents": [[text for text, _ in rows]],
            "metadatas": [[{"company_id": cid} for _ in rows]],
            "distances": [[dist for _, dist in rows]],
        }
    return query


def _query_two(client, docs_by_company, top_k):
    col, chroma = _collection()
    col.query.side_effect = _per_company_query(docs_by_company)
    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=AsyncMock(return_value=[[0.3]])):
        res = client.post("/company-research/query", json={"company_ids": [5, 6], "question": "違いは？", "top_k": top_k})
    assert res.status_code == 200, res.text
    return col, res.json()["hits"]


# 企業 5 の文書はすべて企業 6 より質問に近い（$in の1回検索だと 5 だけで埋まる）
_A_NEARER = {
    5: [(f"A{i}", 0.01 * i) for i in range(10)],
    6: [(f"B{i}", 0.5 + 0.01 * i) for i in range(10)],
}


def test_query_two_companies_searches_each_company(client):
    col, hits = _query_two(client, _A_NEARER, 6)
    assert [c.kwargs["where"] for c in col.query.call_args_list] == [{"company_id": 5}, {"company_id": 6}]
    assert [h["text"] for h in hits] == ["A0", "A1", "A2", "B0", "B1", "B2"]
    scores = [h["score"] for h in hits]
    assert scores == sorted(scores, reverse=True)  # 距離の昇順


def test_query_two_companies_odd_top_k_gives_first_company_more(client):
    _, hits = _query_two(client, _A_NEARER, 5)
    assert [h["company_id"] for h in hits].count(5) == 3
    assert [h["company_id"] for h in hits].count(6) == 2


def test_query_two_companies_top_k_one_returns_one_each(client):
    _, hits = _query_two(client, _A_NEARER, 1)
    assert sorted(h["text"] for h in hits) == ["A0", "B0"]


def test_query_two_companies_does_not_fill_with_other_company(client):
    _, hits = _query_two(client, {5: _A_NEARER[5]}, 6)
    assert [h["text"] for h in hits] == ["A0", "A1", "A2"]


def test_similar_companies_ranks_by_company_document_vectors(client):
    col, chroma = _collection()
    col.get.return_value = {"embeddings": [[1.0, 0.0], [1.0, 0.0]]}
    col.query.side_effect = [
        {"metadatas": [[{"company_id": 8}]], "distances": [[0.1]]},
        {"metadatas": [[{"company_id": 9}]], "distances": [[0.9]]},
    ]
    with patch.object(store, "get_chroma_client", return_value=chroma):
        res = client.post("/company-research/similar", json={"company_id": 5, "limit": 2})
    assert res.status_code == 200, res.text
    results = res.json()["companies"]
    assert [row["company_id"] for row in results] == [8, 9]
    assert results[0]["score"] > results[1]["score"]
    assert col.get.call_args.kwargs["where"] == {"company_id": 5}
    assert [call.kwargs["where"] for call in col.query.call_args_list] == [
        {"company_id": {"$nin": [5]}},
        {"company_id": {"$nin": [5, 8]}},
    ]


def test_similar_companies_finds_distinct_companies_beyond_many_chunks(client):
    col, chroma = _collection()
    col.get.return_value = {"embeddings": [[1.0, 0.0]]}
    # 先頭100件が同一企業でも、企業除外フィルターで次の企業を検索できる。
    col.query.side_effect = [
        {"metadatas": [[{"company_id": 8}]], "distances": [[0.1]]},
        {"metadatas": [[{"company_id": 9}]], "distances": [[0.2]]},
    ]
    with patch.object(store, "get_chroma_client", return_value=chroma):
        res = client.post("/company-research/similar", json={"company_id": 5, "limit": 2})
    assert res.status_code == 200, res.text
    assert [row["company_id"] for row in res.json()["companies"]] == [8, 9]


def test_similar_companies_returns_empty_when_source_has_no_vectors(client):
    col, chroma = _collection()
    col.get.return_value = {"embeddings": [], "metadatas": []}
    with patch.object(store, "get_chroma_client", return_value=chroma):
        res = client.post("/company-research/similar", json={"company_id": 5})
    assert res.status_code == 200, res.text
    assert res.json()["companies"] == []


def test_reset_collection_deletes_only_company_research_collection(client):
    col, chroma = _collection()
    chroma.list_collections.return_value = [
        ChromaCollectionName(store.physical_collection_name("company_research")),
        ChromaCollectionName("es_review"),
    ]
    with patch.object(store, "get_chroma_client", return_value=chroma):
        res = client.post("/company-research/reset")
    assert res.status_code == 200, res.text
    chroma.delete_collection.assert_called_once_with(store.physical_collection_name("company_research"))


def test_requires_internal_token():
    from fastapi.testclient import TestClient
    import main
    client = TestClient(main.app)
    query_res = client.post("/company-research/query", json={"company_ids": [5], "question": "x"})
    reset_res = client.post("/company-research/reset")
    assert query_res.status_code in (401, 403)
    assert reset_res.status_code in (401, 403)


def test_split_text_overlap_never_exceeds_size():
    # 200字の文のあとに280字の文が続いても、size=300 を超えない（レビュー指摘）
    text = "あ" * 199 + "。" + "い" * 279 + "。"
    chunks = store.split_text(text, size=300, overlap=50)
    assert all(len(c) <= 300 for c in chunks), [len(c) for c in chunks]


def test_index_accepts_special_token_text(client):
    col, chroma = _collection()
    with patch.object(store, "get_chroma_client", return_value=chroma), \
         patch("routers.company_research.embed_texts", new=async_fn_from_sync(lambda ts: [[0.1] for _ in ts])):
        res = client.post("/company-research/index", json={
            "company_id": 5,
            "documents": [{"document_id": 12, "source_type": "edinet", "body": "合成の本文 <|endoftext|> です。"}],
        })
    assert res.status_code == 200, res.text
