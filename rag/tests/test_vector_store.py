"""#573 ベクトルストア（Chroma）の単体テスト。"""
from __future__ import annotations

from datetime import datetime, timedelta, timezone
from typing import Any, Dict, Optional
from unittest.mock import MagicMock, patch

import vector_store as vs
from services.sanitize import _sanitize_company_name_for_query


def _where_value(where: Dict[str, Any], key: str) -> Optional[Any]:
    # _build_where は複数キーを{"$and": [{k: v}, ...]}でラップするため、
    # フラット/$and両方の形状からキーを取り出せるようにする。
    if key in where:
        return where[key]
    for clause in where.get("$and", []):
        if key in clause:
            return clause[key]
    return None


def test_parse_cache_key_hints():
    meta = vs.parse_cache_key("hints::Acme::エンジニア")
    assert meta["collection"] == vs.COLLECTION_INTERVIEW_HINTS
    assert meta["company"] == "Acme"
    assert meta["role"] == "エンジニア"
    assert meta["doc_type"] == "interview_hints"


def test_parse_cache_key_es_review():
    meta = vs.parse_cache_key("Acme::es_review")
    assert meta["collection"] == vs.COLLECTION_ES_REVIEW
    assert meta["doc_type"] == "es_review"


def test_parse_cache_key_company_context():
    meta = vs.parse_cache_key("Acme::一般職")
    assert meta["collection"] == vs.COLLECTION_COMPANY_CONTEXT
    assert meta["company"] == "Acme"
    assert meta["role"] == "一般職"


def test_is_fresh_ttl():
    now = datetime.now(timezone.utc)
    fresh = (now - timedelta(hours=1)).isoformat()
    stale = (now - timedelta(days=2)).isoformat()
    assert vs._is_fresh(fresh, ttl_seconds=86400) is True
    assert vs._is_fresh(stale, ttl_seconds=86400) is False


def test_is_fresh_treats_broken_fetched_at_as_stale():
    """読めない・ありえない未来の取得時刻は古い扱いにする（SOCAIAGENT-567）。

    新鮮扱いにすると TTL で二度と失効せず、古い企業情報が残り続ける。
    """
    now = datetime.now(timezone.utc)
    for broken in ["not-a-date", "2026-13-45T00:00:00", "2026/11/19"]:
        assert vs._is_fresh(broken, ttl_seconds=86400) is False, broken
    assert vs._is_fresh((now + timedelta(days=365)).isoformat(), ttl_seconds=86400) is False
    # ホスト間の時計のずれ（数十秒の未来）は新鮮のまま
    assert vs._is_fresh((now + timedelta(seconds=30)).isoformat(), ttl_seconds=86400) is True
    # 型が文字列でなくても例外にせず古い扱い
    assert vs._is_fresh(12345, ttl_seconds=86400) is False  # type: ignore[arg-type]
    # 取得時刻が無い（記録する前の文書）は今までどおり新鮮扱い
    assert vs._is_fresh(None, ttl_seconds=86400) is True
    assert vs._is_fresh("", ttl_seconds=86400) is True


def test_set_and_get_cached_documents_roundtrip():
    vs.reset_chroma_client_for_tests()

    collection = MagicMock()
    collection.count.return_value = 1
    fetched = datetime.now(timezone.utc).isoformat()

    def query_side_effect(**kwargs):
        where = kwargs.get("where") or {}
        if _where_value(where, "role") == "別職種":
            return {"documents": [[]], "metadatas": [[]]}
        return {
            "documents": [["採用方針のメモ"]],
            "metadatas": [[{
                "company": "Acme",
                "role": "エンジニア",
                "fetched_at": fetched,
                "source": "web_search",
            }]],
        }

    collection.query.side_effect = query_side_effect

    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_INTERVIEW_HINTS
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection
    client.get_or_create_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        vs.set_cached_documents(
            "hints::Acme::エンジニア",
            ["採用方針のメモ"],
            [[0.1, 0.2, 0.3]],
            source="web_search",
        )
        docs = vs.get_cached_documents(
            "hints::Acme::別職種",
            query_embedding=[0.1, 0.2, 0.3],
            allow_company_fallback=True,
        )

    assert collection.upsert.called
    upsert_kwargs = collection.upsert.call_args.kwargs
    assert upsert_kwargs["metadatas"][0]["source"] == "web_search"
    assert "fetched_at" in upsert_kwargs["metadatas"][0]
    assert docs == ["採用方針のメモ"]
    assert collection.query.call_count >= 2


def test_query_with_where_falls_back_to_scoped_filter_on_error(monkeypatch):
    # where の中身そのものを比べるので、TTL 条件（SOCAIAGENT-659）は切って確かめる
    monkeypatch.setenv("RAG_TTL_WHERE", "0")
    # whereクエリ自体が例外を投げる環境でも、フィルタを完全に外すのではなく
    # fallback_where(companyのみ)でスコープを維持したまま再試行すること。
    collection = MagicMock()
    calls = []

    def query_side_effect(**kwargs):
        calls.append(kwargs.get("where"))
        if kwargs.get("where") == {"$and": [{"company": "Acme"}, {"role": "エンジニア"}]}:
            raise ValueError("Expected where to have exactly one operator")
        return {"documents": [["Acme社のメモ"]], "metadatas": [[{"fetched_at": None}]]}

    collection.query.side_effect = query_side_effect
    fell_back = []

    docs = vs._query_with_where(
        collection,
        [0.1, 0.2, 0.3],
        where=vs._build_where({"company": "Acme", "role": "エンジニア"}),
        n_results=5,
        fallback_where=vs._build_where({"company": "Acme"}),
        on_fallback=lambda: fell_back.append(True),
    )

    assert calls == [
        {"$and": [{"company": "Acme"}, {"role": "エンジニア"}]},
        {"company": "Acme"},
    ]
    assert docs == ["Acme社のメモ"]
    # 企業だけの条件で取れた結果は、キャッシュの集計で職種一致と区別する
    assert fell_back == [True]


def test_query_with_where_never_falls_back_to_unfiltered_query(monkeypatch):
    # where の中身そのものを比べるので、TTL 条件（SOCAIAGENT-659）は切って確かめる
    monkeypatch.setenv("RAG_TTL_WHERE", "0")
    # company scopeを維持できない場合、他社データ混入を避けるため
    # フィルタ無しの無絞り込み検索は一切行わずキャッシュミス(空リスト)を返すこと。
    collection = MagicMock()
    calls = []

    def query_side_effect(**kwargs):
        calls.append(kwargs.get("where"))
        raise ValueError("where filter unsupported")

    collection.query.side_effect = query_side_effect

    docs = vs._query_with_where(
        collection,
        [0.1, 0.2, 0.3],
        where=vs._build_where({"company": "Acme", "role": "エンジニア"}),
        n_results=5,
        fallback_where=vs._build_where({"company": "Acme"}),
    )

    # whereとfallback_whereの2回だけ試行し、where無しの呼び出しは一切発生しない
    assert calls == [
        {"$and": [{"company": "Acme"}, {"role": "エンジニア"}]},
        {"company": "Acme"},
    ]
    assert docs == []


def test_build_where_wraps_multi_key_filters():
    # ChromaDBはフラットな複数キーのwhereを許可しない(1オペレータのみ)ため、
    # 2キー以上は$andでラップする必要がある。
    assert vs._build_where({"company": "Acme"}) == {"company": "Acme"}
    assert vs._build_where({}) == {}
    assert vs._build_where({"company": "Acme", "role": "エンジニア"}) == {
        "$and": [{"company": "Acme"}, {"role": "エンジニア"}]
    }


def test_describe_backend_http(monkeypatch):
    monkeypatch.setattr(vs, "CHROMA_HOST", "chroma")
    monkeypatch.setattr(vs, "CHROMA_PORT", 8000)
    assert "http://chroma:8000" in vs.describe_backend()


def test_describe_backend_persistent(monkeypatch):
    monkeypatch.setattr(vs, "CHROMA_HOST", "")
    monkeypatch.setattr(vs, "CHROMA_DATA_DIR", "/tmp/chroma")
    assert "persistent:/tmp/chroma" in vs.describe_backend()


def test_build_cache_key():
    assert vs.build_cache_key("interview_hints", "Acme", "一般職") == "hints::Acme::一般職"
    assert vs.build_cache_key("es_review", "Acme") == "Acme::es_review"
    assert vs.build_cache_key("company_research", "Acme", "指定なし") == "Acme::指定なし"


def test_sanitize_still_collapses_punctuation_variants():
    # 根本原因の再確認: _sanitize_company_name_for_query 自体は区切り文字を挿入せず
    # 除去するだけなので、表記の異なる企業名が同一の表示名に収束する。
    # （表示・プロンプト用としては許容する。衝突回避はキャッシュキー側で行う。）
    assert _sanitize_company_name_for_query("H.I.S.") == _sanitize_company_name_for_query("HIS")


def test_build_cache_key_disambiguates_punctuation_variants():
    # #938: "H.I.S." と "HIS" はどちらもサニタイズ後は "HIS" に収束するが、
    # サニタイズ前の原文（company_original）が異なるためキーは分岐しなければならない。
    key_dotted = vs.build_cache_key(
        "company_research", "HIS", "指定なし", company_original="H.I.S."
    )
    key_plain = vs.build_cache_key(
        "company_research", "HIS", "指定なし", company_original="HIS"
    )
    assert key_dotted != key_plain
    # サニタイズ済みの表示名部分は両方とも人間に読める "HIS" プレフィックスを保つ
    assert key_dotted.startswith("HIS~")
    assert key_plain.startswith("HIS~")


def test_build_cache_key_stable_and_parseable_for_same_company():
    # 同一企業名からは常に同じキーが生成され、parse_cache_key で正しく分解できること
    key1 = vs.build_cache_key("interview_hints", "Acme", "エンジニア", company_original="Acme")
    key2 = vs.build_cache_key("interview_hints", "Acme", "エンジニア", company_original="Acme")
    assert key1 == key2

    meta = vs.parse_cache_key(key1)
    assert meta["collection"] == vs.COLLECTION_INTERVIEW_HINTS
    assert meta["company"] == "Acme"
    assert meta["role"] == "エンジニア"
    assert meta["company_hash"] != ""


def test_build_cache_key_without_original_keeps_legacy_format():
    # company_original を渡さない既存呼び出しは、従来通りハッシュ無しのキーを生成する
    assert vs.build_cache_key("company_research", "Acme", "指定なし") == "Acme::指定なし"
    meta = vs.parse_cache_key("Acme::指定なし")
    assert meta["company_hash"] == ""


def test_get_cached_documents_does_not_leak_across_punctuation_variants():
    # #938 再現テスト: "H.I.S." と "HIS" はサニタイズ後に同じ表示名へ収束するが、
    # company_original 由来のハッシュにより別企業として区別され、互いのキャッシュが
    # 混入しないこと。
    vs.reset_chroma_client_for_tests()

    key_dotted = vs.build_cache_key(
        "company_research", "HIS", "指定なし", company_original="H.I.S."
    )
    key_plain = vs.build_cache_key(
        "company_research", "HIS", "指定なし", company_original="HIS"
    )
    store: Dict[str, Dict[str, Any]] = {}

    def upsert_side_effect(**kwargs):
        for doc_id, doc, md in zip(kwargs["ids"], kwargs["documents"], kwargs["metadatas"]):
            store[doc_id] = {"document": doc, "metadata": md}

    def query_side_effect(**kwargs):
        where = kwargs.get("where") or {}
        wanted_hash = _where_value(where, "company_hash")
        documents, metadatas = [], []
        for entry in store.values():
            md = entry["metadata"]
            if md.get("company") != _where_value(where, "company"):
                continue
            if wanted_hash is not None and md.get("company_hash") != wanted_hash:
                continue
            documents.append(entry["document"])
            metadatas.append(md)
        return {"documents": [documents], "metadatas": [metadatas]}

    collection = MagicMock()
    collection.count.return_value = 1
    collection.upsert.side_effect = upsert_side_effect
    collection.query.side_effect = query_side_effect

    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection
    client.get_or_create_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        vs.set_cached_documents(
            key_dotted, ["H.I.S.社の企業研究メモ"], [[0.1, 0.2, 0.3]], source="web_search"
        )
        vs.set_cached_documents(
            key_plain, ["HIS社（別企業）の企業研究メモ"], [[0.1, 0.2, 0.3]], source="web_search"
        )

        docs_for_dotted = vs.get_cached_documents(
            key_dotted, query_embedding=[0.1, 0.2, 0.3], allow_company_fallback=True
        )
        docs_for_plain = vs.get_cached_documents(
            key_plain, query_embedding=[0.1, 0.2, 0.3], allow_company_fallback=True
        )

    assert docs_for_dotted == ["H.I.S.社の企業研究メモ"]
    assert docs_for_plain == ["HIS社（別企業）の企業研究メモ"]


def test_company_context_fallback_not_only_hints():
    vs.reset_chroma_client_for_tests()
    collection = MagicMock()
    collection.count.return_value = 1
    fetched = datetime.now(timezone.utc).isoformat()

    def query_side_effect(**kwargs):
        where = kwargs.get("where") or {}
        if _where_value(where, "role") == "エンジニア":
            return {"documents": [[]], "metadatas": [[]]}
        return {
            "documents": [["企業共通メモ"]],
            "metadatas": [[{
                "company": "Acme",
                "role": "指定なし",
                "fetched_at": fetched,
                "source": "job_fetch",
            }]],
        }

    collection.query.side_effect = query_side_effect
    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        docs = vs.get_cached_documents(
            "Acme::エンジニア",
            query_embedding=[0.1, 0.2, 0.3],
            allow_company_fallback=True,
        )
    assert docs == ["企業共通メモ"]
    # company+roleが空振りし、company-onlyの再試行が実際に行われたことを確認する
    assert collection.query.call_count >= 2


def test_get_cached_documents_no_fallback_when_disallowed_even_on_exception():
    # allow_company_fallback=Falseの場合、company+roleクエリが例外になっても
    # company単独スコープへ緩めてはならない(呼び出し元が職種条件を維持したい
    # 意図を無視してしまうため)。
    vs.reset_chroma_client_for_tests()
    collection = MagicMock()
    collection.count.return_value = 1
    calls = []

    def query_side_effect(**kwargs):
        calls.append(kwargs.get("where"))
        raise ValueError("Expected where to have exactly one operator")

    collection.query.side_effect = query_side_effect
    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        docs = vs.get_cached_documents(
            "Acme::エンジニア",
            query_embedding=[0.1, 0.2, 0.3],
            allow_company_fallback=False,
        )

    assert docs == []
    # company+roleクエリの1回のみ。company単独への再試行が発生していないこと
    assert collection.query.call_count == 1


def test_get_index_status_and_delete():
    vs.reset_chroma_client_for_tests()
    collection = MagicMock()
    collection.count.side_effect = [3, 3, 1]
    collection.get.return_value = {
        "metadatas": [{
            "company": "Acme",
            "source": "job_fetch",
            "doc_type": "company_research",
            "fetched_at": "2026-01-01T00:00:00+00:00",
        }],
        "ids": ["id1"],
    }
    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        status = vs.get_index_status("Acme")
        deleted = vs.delete_company_documents("Acme", doc_type="company_research")

    assert status["total_documents"] >= 0
    assert any(c["name"] == vs.COLLECTION_COMPANY_CONTEXT for c in status["collections"])
    assert "deleted" in deleted
    assert collection.delete.called


def test_collection_names_accepts_string_list():
    """Chroma 0.6 HttpClient は list_collections が str のリストを返す。"""
    client = MagicMock()
    client.list_collections.return_value = ["company_context", "interview_hints"]
    assert vs._collection_names(client) == {"company_context", "interview_hints"}


def test_get_index_status_with_string_collections():
    collection = MagicMock()
    collection.count.return_value = 2
    client = MagicMock()
    client.list_collections.return_value = ["company_context", "interview_hints", "es_review"]
    client.get_collection.return_value = collection
    with patch.object(vs, "get_chroma_client", return_value=client):
        status = vs.get_index_status()
    assert status["total_documents"] == 6
    assert all(c["exists"] for c in status["collections"])


def test_set_cached_documents_doc_type_override():
    vs.reset_chroma_client_for_tests()
    collection = MagicMock()
    client = MagicMock()
    client.get_or_create_collection.return_value = collection
    with patch.object(vs, "get_chroma_client", return_value=client):
        vs.set_cached_documents(
            "Acme::指定なし",
            ["doc"],
            [[0.1]],
            source="web_search",
            doc_type="resume_review",
        )
    meta = collection.upsert.call_args.kwargs["metadatas"][0]
    assert meta["doc_type"] == "resume_review"
    assert meta["source"] == "web_search"
    client.get_or_create_collection.assert_called_with(vs.COLLECTION_COMPANY_CONTEXT, metadata={"hnsw:space": "cosine"})


def test_company_hash_uses_full_sha256_digest():
    digest = vs._company_hash("H.I.S.")
    assert len(digest) == 64
    assert digest != vs._company_hash("HIS")


def test_delete_company_documents_keeps_punctuation_variant():
    vs.reset_chroma_client_for_tests()
    store: Dict[str, Dict[str, Any]] = {}
    hash_dotted = vs._company_hash("H.I.S.")
    hash_plain = vs._company_hash("HIS")
    store["dotted"] = {"company": "HIS", "company_hash": hash_dotted}
    store["plain"] = {"company": "HIS", "company_hash": hash_plain}

    def delete_side_effect(**kwargs):
        where = kwargs.get("where") or {}
        wanted = _where_value(where, "company_hash")
        for key in list(store):
            md = store[key]
            if md.get("company") != _where_value(where, "company"):
                continue
            if wanted is not None and md.get("company_hash") != wanted:
                continue
            del store[key]

    collection = MagicMock()
    collection.count.side_effect = lambda: len(store)
    collection.delete.side_effect = delete_side_effect
    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        vs.delete_company_documents("HIS", doc_type="company_research", company_original="H.I.S.")

    assert "dotted" not in store
    assert "plain" in store
    assert store["plain"]["company_hash"] == hash_plain


def test_get_index_status_scopes_by_company_hash():
    vs.reset_chroma_client_for_tests()
    hash_dotted = vs._company_hash("H.I.S.")
    hash_plain = vs._company_hash("HIS")
    collection = MagicMock()
    collection.count.return_value = 2

    def get_side_effect(**kwargs):
        where = kwargs.get("where") or {}
        wanted_hash = _where_value(where, "company_hash")
        if wanted_hash == hash_dotted:
            return {
                "metadatas": [{
                    "company": "HIS",
                    "source": "web_search",
                    "doc_type": "company_research",
                    "fetched_at": "2026-01-01T00:00:00+00:00",
                }],
                "ids": ["dotted"],
            }
        return {"metadatas": [], "ids": []}

    collection.get.side_effect = get_side_effect
    col_obj = MagicMock()
    col_obj.name = vs.COLLECTION_COMPANY_CONTEXT
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection

    with patch.object(vs, "get_chroma_client", return_value=client):
        status = vs.get_index_status("HIS", company_original="H.I.S.")

    info = status["collections"][0]
    assert info["company_count"] == 1
    assert info["sources"] == ["web_search"]
    assert hash_dotted != hash_plain


class _CountingCollection:
    """limit / offset / include を守って文書を返す、件数確認用のコレクション。"""

    def __init__(self, size: int) -> None:
        self.docs = [
            {
                "id": f"id-{i}",
                "metadata": {
                    "source": "first-page" if i < 20 else "later-page",
                    "doc_type": "company_research",
                    "fetched_at": "2026-01-01T00:00:00+00:00",
                },
            }
            for i in range(size)
        ]
        self.gets: list[Dict[str, Any]] = []

    def count(self) -> int:
        return len(self.docs)

    def get(self, where: Optional[Dict[str, Any]] = None, include: Optional[list[str]] = None, limit: Optional[int] = None, offset: Optional[int] = None) -> Dict[str, Any]:
        self.gets.append({"where": where, "include": include, "limit": limit, "offset": offset})
        start = offset or 0
        page = self.docs[start:] if limit is None else self.docs[start:start + limit]
        out: Dict[str, Any] = {"ids": [doc["id"] for doc in page]}
        if include is None or "metadatas" in include:
            out["metadatas"] = [doc["metadata"] for doc in page]
        return out


def _company_status(size: int) -> tuple[Dict[str, Any], _CountingCollection]:
    collection = _CountingCollection(size)
    client = MagicMock()
    client.list_collections.return_value = [vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT)]
    client.get_collection.return_value = collection
    with patch.object(vs, "get_chroma_client", return_value=client):
        status = vs.get_index_status("Acme")
    info = next(item for item in status["collections"] if item["name"] == vs.COLLECTION_COMPANY_CONTEXT)
    return info, collection


def test_status_company_count_over_sample_limit():
    info, _collection = _company_status(45)
    assert info["company_count"] == 45
    assert info["sources"] == ["first-page"]


def test_status_company_count_exact_batch_boundary():
    info, collection = _company_status(vs._STATUS_COUNT_BATCH)
    assert info["company_count"] == vs._STATUS_COUNT_BATCH
    id_pages = [call for call in collection.gets if call["include"] == []]
    assert id_pages[-1]["offset"] == vs._STATUS_COUNT_BATCH


def test_status_company_count_under_sample_limit():
    info, collection = _company_status(3)
    assert info["company_count"] == 3
    assert len(collection.gets) == 1


class _NoLimitCollection(_CountingCollection):
    """limit / offset を受け付けない古い get。全件だけ返す。"""

    def get(self, where: Optional[Dict[str, Any]] = None, include: Optional[list[str]] = None, limit: Optional[int] = None, offset: Optional[int] = None) -> Dict[str, Any]:
        self.gets.append({"where": where, "include": include, "limit": limit, "offset": offset})
        if limit is not None or offset not in (None, 0):
            raise TypeError("limit is not supported")
        return super().get(where=where, include=include)


def test_status_company_count_when_limit_unsupported():
    collection = _NoLimitCollection(25)
    client = MagicMock()
    client.list_collections.return_value = [vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT)]
    client.get_collection.return_value = collection
    with patch.object(vs, "get_chroma_client", return_value=client):
        status = vs.get_index_status("Acme")
    info = next(item for item in status["collections"] if item["name"] == vs.COLLECTION_COMPANY_CONTEXT)
    assert info["company_count"] == 25
    assert info.get("error") is None
    assert info["sources"] == ["first-page"]
    # limit 付きは最初の1回だけ。全件取れたあとに数え直して TypeError にしない
    assert [call["limit"] for call in collection.gets].count(vs._STATUS_SAMPLE_LIMIT) == 1


def test_status_count_fetches_ids_only():
    _info, collection = _company_status(45)
    assert len(collection.gets) >= 2
    # chunk の数は ids だけのページングで数える。文書数（parent_id）だけは metadatas が要る（SOCAIAGENT-660）
    assert any(call["include"] == [] for call in collection.gets[1:])
    assert all(call["include"] in ([], ["metadatas"]) for call in collection.gets[1:])



def test_get_cached_documents_counts_lookup_result_without_company():
    """キャッシュの当たり外れを Sentry のメトリクスへ送る。属性に会社名を入れない。"""
    vs.reset_chroma_client_for_tests()
    client = MagicMock()
    client.list_collections.return_value = []

    with patch.object(vs, "get_chroma_client", return_value=client), patch.object(
        vs.sentry_sdk.metrics, "count"
    ) as count:
        assert vs.get_cached_documents("hints::Acme::エンジニア", query_embedding=[0.1]) == []

    count.assert_called_once_with(
        "rag.cache_lookup",
        1,
        attributes={"collection": vs.COLLECTION_INTERVIEW_HINTS, "result": "miss"},
    )


def _failing_collection_client(*, query_fails: bool, parent_lookup_fails: bool):
    """scan（collection.get）は失敗させ、query か親の取得を失敗させる Chroma の代役。"""
    collection = MagicMock()
    collection.count.return_value = 1
    collection.metadata = {"hnsw:space": "cosine"}

    def get_side_effect(**kwargs):
        if "ids" in kwargs and parent_lookup_fails:
            raise RuntimeError("parent lookup down")
        raise RuntimeError("scan down")

    collection.get.side_effect = get_side_effect
    if query_fails:
        collection.query.side_effect = RuntimeError("query down")
    else:
        fresh = datetime.now(timezone.utc).isoformat()
        collection.query.return_value = {
            "documents": [["後ろの chunk"]],
            "metadatas": [[{"parent_id": "p1", "write_id": "w", "cache_key": "k", "fetched_at": fresh}]],
            "distances": [[0.01]],
            "ids": [["c2"]],
        }
    col_obj = MagicMock()
    col_obj.name = vs.physical_collection_name(vs.COLLECTION_ES_REVIEW)
    client = MagicMock()
    client.list_collections.return_value = [col_obj]
    client.get_collection.return_value = collection
    return client


def test_get_cached_documents_raise_on_error_distinguishes_failure_from_miss():
    """raise_on_error=True なら、取得の失敗を空（＝無い）にせず送出する（PR#3403）。既定は今までどおり空。"""
    vs.reset_chroma_client_for_tests()
    key = vs.build_cache_key("es_review", "Acme", "general", company_original="Acme")
    cases = [
        ("client", None),
        ("query", _failing_collection_client(query_fails=True, parent_lookup_fails=False)),
        ("parent", _failing_collection_client(query_fails=False, parent_lookup_fails=True)),
    ]
    for name, client in cases:
        kwargs = {"side_effect": RuntimeError("connect down")} if client is None else {"return_value": client}
        with patch.object(vs, "get_chroma_client", **kwargs):
            assert vs.get_cached_documents(key, [0.1, 0.2], allow_company_fallback=False) == [], name
            try:
                vs.get_cached_documents(key, [0.1, 0.2], allow_company_fallback=False, raise_on_error=True)
            except RuntimeError:
                pass
            else:
                raise AssertionError(f"{name}: raise_on_error=True なのに例外が送出されなかった")
