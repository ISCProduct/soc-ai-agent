"""SOCAIAGENT-660: 企業コンテキストの分割と、検索の距離の閾値。

本番と同じ書き込み口（services/cache.set_cached_context・/company/context）と検索
（vector_store.get_cached_documents）を、メモリ上の Chroma 互換クライアントと決定的なハッシュ埋め込みで通す。
"""
from __future__ import annotations

from unittest.mock import patch

import pytest

import vector_store as vs
from evaluation.search_quality.embedders import hash_embedder
from evaluation.search_quality.memory_store import MemoryClient
from evaluation.search_quality.runner import use_chroma_client
from services import cache, chunking, settings
from services.embed import _encoder_for

EMBED = hash_embedder()
KEY = vs.build_cache_key("company_research", "ハヤテ物流", "エンジニア", company_original="ハヤテ物流")

FILLER = [
    f"第{i}段落: 物流センターでは検品と保管と仕分けを一つの流れとして管理し、繁忙期の段取りを前日までに決める。"
    for i in range(1, 13)
]
TAIL = "資格取得支援: 情報処理技術者試験の受験料と教材費を会社が全額負担し、合格したときは報奨金を支給する。"
LONG_TEXT = "\n\n".join([*FILLER, TAIL])


def _tokens(text: str) -> int:
    return len(_encoder_for("text-embedding-3-small").encode(text, disallowed_special=()))


@pytest.fixture
def store():
    client = MemoryClient()
    with use_chroma_client(client), patch("main.embed_texts", side_effect=EMBED):
        yield client


# ── 分割 ──────────────────────────────────────────


def test_split_long_text_into_chunks_within_limit_and_covering_everything(monkeypatch):
    """トークン上限の2倍の本文は複数の chunk になり、元の本文のすべての部分がいずれかの chunk に入る。"""
    total = _tokens(LONG_TEXT)
    monkeypatch.setattr(settings, "MAX_EMBED_TOKENS", total // 2)
    # chunk の設定が上限より大きくても、上限で頭打ちにする（切り詰めが起きない）
    monkeypatch.setenv("RAG_CHUNK_TOKENS", str(total * 10))
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", "0")

    chunks = chunking.split_text(LONG_TEXT)

    assert len(chunks) >= 2
    assert all(_tokens(chunk) <= total // 2 for chunk in chunks)
    for part in [*FILLER, TAIL]:
        assert any(part in chunk for chunk in chunks), part


def test_split_prefers_sentence_boundaries(monkeypatch):
    """段落・句点で切り、文の途中では切らない（1文が chunk より短いとき）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", "0")
    chunks = chunking.split_text(LONG_TEXT)
    assert len(chunks) >= 2
    assert all(chunk.endswith(("。", "）")) for chunk in chunks)


def test_short_text_stays_one_chunk(monkeypatch):
    monkeypatch.delenv("RAG_CHUNK_TOKENS", raising=False)
    assert chunking.split_text(TAIL) == [TAIL]


def test_chunking_disabled_by_zero(monkeypatch):
    """RAG_CHUNK_TOKENS=0 は従来どおり1件のまま（切り戻し用）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "0")
    assert chunking.split_text(LONG_TEXT) == [LONG_TEXT]


def test_empty_text_has_no_chunks():
    assert chunking.split_text("") == []
    assert chunking.split_text("  \n ") == []
    assert chunking.chunk_documents(["", TAIL]) == ([TAIL], [(TAIL, 1)])


@pytest.mark.parametrize(
    "size, overlap, want",
    [
        ("", "", (chunking.DEFAULT_CHUNK_TOKENS, chunking.DEFAULT_CHUNK_OVERLAP_TOKENS)),
        ("abc", "x", (chunking.DEFAULT_CHUNK_TOKENS, chunking.DEFAULT_CHUNK_OVERLAP_TOKENS)),
        ("300", "300", (300, 150)),  # 重なりは chunk の半分まで
        ("300", "-5", (300, 0)),
        ("-1", "10", (0, 0)),
        ("1", "0", (chunking.MIN_CHUNK_TOKENS, 0)),  # 小さすぎる値は下限へ引き上げる
    ],
)
def test_chunk_settings(monkeypatch, size, overlap, want):
    monkeypatch.setenv("RAG_CHUNK_TOKENS", size)
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", overlap)
    assert chunking.chunk_settings() == want


def test_default_chunk_fits_embedding_limit():
    size, overlap = chunking.chunk_settings()
    assert 0 < overlap < size <= settings.DEFAULT_MAX_EMBED_TOKENS


# ── 書き込み口 ──────────────────────────────────────


def test_set_cached_context_writes_chunks_with_index(store, monkeypatch):
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")

    got = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT)).get()
    metas = got["metadatas"]
    assert len(metas) >= 2
    assert sorted(m["chunk_index"] for m in metas) == list(range(len(metas)))
    assert {m["chunk_count"] for m in metas} == {len(metas)}
    assert any(TAIL in doc for doc in got["documents"])


def test_tail_only_word_returns_full_document(store, monkeypatch):
    """本文の末尾にだけある語で検索すると、その文書の全文が返る（chunk の断片ではない）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")

    assert cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金") == [LONG_TEXT]


def test_chunks_of_one_document_do_not_push_out_other_documents(store, monkeypatch):
    """長い文書の chunk が上位を占めても、ほかの文書が押し出されず、同じ文書は1回だけ返る。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "64")
    other = "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"
    cache.set_cached_context(KEY, [LONG_TEXT, other], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    assert collection.count() > 6  # 長い文書だけで上位5件を超える

    got = cache.get_cached_context(KEY, query="物流センター 検品 保管 仕分け")

    assert sorted(got) == sorted([LONG_TEXT, other])


def test_full_text_is_stored_once_and_not_left_after_update(store, monkeypatch):
    """全文は先頭の chunk にだけ持たせる。短い本文へ更新すると、前の全文は残らない。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    assert [m["parent_text"] for m in collection.get()["metadatas"] if m["parent_text"]] == [LONG_TEXT]

    cache.set_cached_context(KEY, [TAIL], source="web_search", doc_type="company_research")

    assert [m["parent_text"] for m in collection.get()["metadatas"]] == [""]
    assert cache.get_cached_context(KEY, query="資格取得支援") == [TAIL]


def test_parent_lookup_failure_is_cache_miss_not_fragment(store, monkeypatch):
    """先頭の chunk（全文）を引けないときは、断片を返さずキャッシュミスにする。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))

    def broken_get(*args, **kwargs):
        raise RuntimeError("get failed")

    monkeypatch.setattr(collection, "get", broken_get)

    assert cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金") == []


def test_missing_parent_chunk_is_dropped_not_returned_as_fragment(store, monkeypatch):
    """先頭の chunk が消えている文書は返さない。ほかの文書は返る。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    other = "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"
    cache.set_cached_context(KEY, [LONG_TEXT, other], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    got = collection.get()
    parent_ids = [i for i, m in zip(got["ids"], got["metadatas"]) if m.get("parent_text") == LONG_TEXT]
    assert len(parent_ids) == 1
    collection.delete(ids=parent_ids)

    result = cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金 社員寮 住宅手当")

    assert result == [other]  # 長い文書の断片（chunk）は混ざらない


def test_expired_long_document_is_not_returned(store, monkeypatch):
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    later = vs._now_ts() + vs.CACHE_TTL_SECONDS * 2
    monkeypatch.setattr(vs, "_now_ts", lambda: later)

    assert cache.get_cached_context(KEY, query="資格取得支援") == []


def test_sentences_without_newlines_split_at_period(monkeypatch):
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", "0")
    chunks = chunking.split_text("".join(FILLER))
    assert len(chunks) >= 2
    assert all(chunk.endswith("。") for chunk in chunks)


def test_adjacent_chunks_overlap(monkeypatch):
    """重なりより短い区切りがある本文では、隣の chunk の末尾と先頭が重なる。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "80")
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", "30")
    text = "".join(f"項目{i}、" for i in range(120))
    chunks = chunking.split_text(text)
    assert len(chunks) >= 2
    for first, second in zip(chunks, chunks[1:]):
        assert second.split("、")[0] + "、" in first


def test_special_token_string_does_not_raise():
    text = "本文に <|endoftext|> が含まれる。" * 40
    assert chunking.split_text(text)


def test_fewer_chunks_on_update_leaves_no_old_chunk(store, monkeypatch):
    """3 chunk 以上 → 1 chunk への更新で、前回の余った chunk が残らない（SOCAIAGENT-659 と共通）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    assert collection.count() >= 3

    cache.set_cached_context(KEY, [TAIL], source="web_search", doc_type="company_research")

    got = collection.get()
    assert got["documents"] == [TAIL]
    assert got["metadatas"][0]["chunk_count"] == 1


def test_company_context_endpoint_splits_before_embedding(client, monkeypatch):
    """/company/context も分割してから埋め込む（全文を1件で埋め込まない）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    memory = MemoryClient()
    with use_chroma_client(memory), patch("main.embed_texts", side_effect=EMBED) as embed:
        res = client.post(
            "/company/context",
            json={"company_name": "ハヤテ物流", "content": LONG_TEXT, "context_type": "general"},
        )
    assert res.status_code == 200
    embedded = embed.call_args.args[0]
    assert len(embedded) >= 3 and LONG_TEXT not in embedded
    assert embedded == chunking.split_text(LONG_TEXT)
    for name in (vs.COLLECTION_COMPANY_CONTEXT, vs.COLLECTION_ES_REVIEW, vs.COLLECTION_INTERVIEW_HINTS):
        assert memory.get_collection(vs.physical_collection_name(name)).count() == len(embedded)


# ── 距離の閾値 ──────────────────────────────────────


def _seed(store, role="エンジニア"):
    key = vs.build_cache_key("company_research", "ハヤテ物流", role, company_original="ハヤテ物流")
    docs = [TAIL, "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"]
    vs.set_cached_documents(key, docs, EMBED(docs), source="test", doc_type="company_research")


def _query(role="エンジニア", text="資格取得支援 受験料 報奨金"):
    key = vs.build_cache_key("company_research", "ハヤテ物流", role, company_original="ハヤテ物流")
    return vs.get_cached_documents(key, EMBED([text])[0], n_results=5)


def _distances(store, text):
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    res = collection.query(query_embeddings=EMBED([text]), n_results=5, include=["documents", "distances"])
    return dict(zip(res["documents"][0], res["distances"][0]))


def test_no_threshold_by_default(store, monkeypatch):
    """RAG_MAX_DISTANCE が未設定なら従来どおり距離で絞らない。"""
    monkeypatch.delenv("RAG_MAX_DISTANCE", raising=False)
    _seed(store)
    assert len(_query()) == 2


def test_documents_beyond_threshold_are_not_returned(store, monkeypatch):
    _seed(store)
    dist = _distances(store, "資格取得支援 受験料 報奨金")
    near, far = sorted(dist.values())
    monkeypatch.setenv("RAG_MAX_DISTANCE", str((near + far) / 2))

    assert _query() == [TAIL]


def test_nothing_within_threshold_is_cache_miss(store, monkeypatch):
    """閾値を通る文書が無ければ何も返さない（呼び出し元はキャッシュミスとして Web 検索へ）。"""
    _seed(store)
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.0001")
    assert _query(text="まったく関係のない質問 天気 料理") == []


def test_threshold_applies_to_company_fallback(store, monkeypatch):
    """職種が違うときの企業単位のフォールバックでも、閾値を超える文書は返さない。"""
    _seed(store, role="エンジニア")
    dist = _distances(store, "資格取得支援 受験料 報奨金")
    near, far = sorted(dist.values())
    monkeypatch.setenv("RAG_MAX_DISTANCE", str((near + far) / 2))

    assert _query(role="営業") == [TAIL]


def test_threshold_is_cosine_distance_on_l2_collection(monkeypatch):
    """l2 のコレクション（距離は 2 × cosine 距離）でも、閾値は cosine 距離として比べる。"""
    client = MemoryClient()
    name = vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT)
    client.get_or_create_collection(name)  # 距離関数の指定なし = l2
    with use_chroma_client(client):
        _seed(client)
        l2 = _distances(client, "資格取得支援 受験料 報奨金")
        assert client.get_collection(name).metadata is None
        # l2 のコレクションはユークリッド距離の2乗を返す。長さ1の埋め込みなら cosine 距離はその半分
        near_cos = min(l2.values()) / 2
        monkeypatch.setenv("RAG_MAX_DISTANCE", str(near_cos * 1.01))
        assert _query() == [TAIL]
        monkeypatch.setenv("RAG_MAX_DISTANCE", str(near_cos * 0.99))
        assert _query() == []


def test_missing_distances_are_dropped_when_threshold_is_set(monkeypatch):
    """閾値があるのに距離が返らない文書は、関連の薄い文書を返さないよう外す。"""
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.5")
    fresh = {"fetched_at_ts": vs._now_ts(), "fetched_at": "2999-01-01T00:00:00+00:00"}

    class NoDistances:
        metadata = {"hnsw:space": "cosine"}

        def query(self, **kwargs):
            assert "distances" in kwargs["include"]
            return {"documents": [["a"]], "metadatas": [[fresh]]}

    assert vs._query_with_where(NoDistances(), [0.0], where={}, n_results=5) == []


@pytest.mark.parametrize("raw", ["", "abc", "-0.1", "nan", "0"])
def test_invalid_threshold_disables_filter(monkeypatch, raw):
    monkeypatch.setenv("RAG_MAX_DISTANCE", raw)
    assert vs.max_cosine_distance() is None


def test_threshold_value(monkeypatch):
    monkeypatch.setenv("RAG_MAX_DISTANCE", " 0.42 ")
    assert vs.max_cosine_distance() == pytest.approx(0.42)


# ── 再取得（/vector/reembed） ─────────────────────────


def test_reembed_embeds_each_chunk(client, monkeypatch):
    """再取得も chunk ごとに埋め込み、各 chunk に自分の埋め込みを付ける（全文の埋め込みを使い回さない）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    memory = MemoryClient()
    with use_chroma_client(memory), patch("main.embed_texts", side_effect=EMBED), \
            patch("main._run_async", return_value=LONG_TEXT):
        res = client.post(
            "/vector/reembed", json={"company_name": "ハヤテ物流", "doc_type": "company_research"}
        )
    assert res.status_code == 200, res.text
    rows = memory.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))._rows.values()
    assert [row["document"] for row in rows] == chunking.split_text(LONG_TEXT)
    for row in rows:
        assert row["embedding"] == pytest.approx(EMBED([row["document"]])[0])


def test_company_context_with_blank_content_writes_nothing(client):
    memory = MemoryClient()
    with use_chroma_client(memory), patch("main.embed_texts", side_effect=EMBED) as embed:
        res = client.post(
            "/company/context",
            json={"company_name": "ハヤテ物流", "content": "   ", "context_type": "general"},
        )
    # 空白だけの本文は、入力の検証（develop の _require_text）が 422 で止める。何も書かない
    assert res.status_code == 422
    assert not embed.called and memory.list_collections() == []
