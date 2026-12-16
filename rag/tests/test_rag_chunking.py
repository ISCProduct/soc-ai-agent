"""SOCAIAGENT-660: 企業コンテキストの分割と、検索の距離の閾値。

本番と同じ書き込み口（services/cache.set_cached_context・/company/context）と検索
（vector_store.get_cached_documents）を、メモリ上の Chroma 互換クライアントと決定的なハッシュ埋め込みで通す。
"""
from __future__ import annotations

import logging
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


def test_nothing_within_threshold_still_returns_nearest_document(store, monkeypatch, caplog):
    """全件が閾値を超えても、TTL 内の文書があればいちばん近い1件を返す（毎回 Web 検索へ進まないため）。"""
    caplog.set_level(logging.INFO)
    _seed(store)
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.0001")

    got = _query(text="まったく関係のない質問 天気 料理")

    assert len(got) == 1
    assert "returning nearest document" in caplog.text


def test_threshold_boundary_is_inclusive(store, monkeypatch, caplog):
    """閾値ちょうどの距離の文書は残す（> で比べ、>= にしない）。"""
    caplog.set_level(logging.INFO)
    _seed(store)
    near = min(_distances(store, "資格取得支援 受験料 報奨金").values())
    monkeypatch.setenv("RAG_MAX_DISTANCE", repr(near))

    assert _query() == [TAIL]
    # 近い文書を残し、遠い文書だけを落とす（>= なら近い文書も落ちて dropped=2 になる）
    assert "dropped=1 documents=1" in caplog.text


def test_threshold_applies_to_company_fallback(store, monkeypatch):
    """職種が違うときの企業単位のフォールバックでも、閾値を超える文書は返さない。"""
    _seed(store, role="エンジニア")
    dist = _distances(store, "資格取得支援 受験料 報奨金")
    near, far = sorted(dist.values())
    monkeypatch.setenv("RAG_MAX_DISTANCE", str((near + far) / 2))

    assert _query(role="営業") == [TAIL]


def test_threshold_is_cosine_distance_on_l2_collection(monkeypatch, caplog):
    """l2 のコレクション（距離は 2 × cosine 距離）でも、閾値は cosine 距離として比べる。"""
    caplog.set_level(logging.INFO)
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
        # cosine 距離に直して比べるので、近い文書は残り、遠い1件だけが落ちる
        assert "dropped=1 documents=1" in caplog.text
        caplog.clear()
        monkeypatch.setenv("RAG_MAX_DISTANCE", str(near_cos * 0.99))
        # 近い文書も閾値を超えるが、キャッシュはあるので最も近い1件を返す
        assert _query() == [TAIL]
        assert "dropped=2 documents=0" in caplog.text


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


# ── 書き込みのメタデータ・親の確認 ───────────────────────


def test_chunk_index_and_count_are_per_document(store, monkeypatch):
    """chunk_index / chunk_count は文書ごと。長い文書と短い文書を1回で書いても、短い文書は 0 / 1 になる。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    other = "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"
    cache.set_cached_context(KEY, [LONG_TEXT, other], source="web_search", doc_type="company_research")
    got = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT)).get()

    short = [m for doc, m in zip(got["documents"], got["metadatas"]) if doc == other]
    assert [(m["chunk_index"], m["chunk_count"]) for m in short] == [(0, 1)]
    long_rows = [m for doc, m in zip(got["documents"], got["metadatas"]) if doc != other]
    assert sorted(m["chunk_index"] for m in long_rows) == list(range(len(long_rows)))
    assert {m["chunk_count"] for m in long_rows} == {len(long_rows)}


def test_single_chunk_document_keeps_original_whitespace(store):
    """chunk が1件でも、分割で前後の空白や改行が落ちるなら、返す全文は分割する前の本文のまま。"""
    original = "  採用情報: 新卒は毎年20名を採用する。\n"
    cache.set_cached_context(KEY, [original], source="web_search", doc_type="company_research")

    assert cache.get_cached_context(KEY, query="採用情報 新卒") == [original]


def test_parent_from_another_write_is_not_returned(store, monkeypatch):
    """別の書き込みの先頭 chunk（write_id が違う）が親になっているときは、別の文書の全文を返さず落とす。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    got = collection.get()
    parent_id = next(i for i, m in zip(got["ids"], got["metadatas"]) if m.get("parent_text") == LONG_TEXT)
    collection.update(ids=[parent_id], metadatas=[{"write_id": "another-write"}])
    # 検索で親の行そのものは当たらなかった場合を作る（子の chunk 1件だけを渡す）。_id は検索の経路が付ける値
    children = [
        (d, dict(m, _id=i))
        for i, d, m in zip(got["ids"], got["documents"], got["metadatas"])
        if i != parent_id
    ]

    assert children and vs._full_texts(collection, children[:1]) == []
    # 全件を読む検索では、親と書き込みが違う chunk は文書の枠を取る前に外す（親の全文だけが返る）
    assert cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金") == [LONG_TEXT]


def test_chunk_groups_mismatch_is_logged_and_written_unsplit(caplog):
    caplog.set_level(logging.WARNING)
    rows = vs._chunk_metadata(["a_0", "a_1"], [("全文", 5)])

    assert [r["parent_text"] for r in rows] == ["", ""]
    assert "chunk groups do not match" in caplog.text


def test_index_status_counts_documents_and_chunks(store, monkeypatch):
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    other = "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"
    cache.set_cached_context(KEY, [LONG_TEXT, other], source="web_search", doc_type="company_research")

    status = vs.get_index_status(company="ハヤテ物流", company_original="ハヤテ物流")

    info = next(c for c in status["collections"] if c["name"] == vs.COLLECTION_COMPANY_CONTEXT)
    assert info["company_count"] == 2  # 文書の数
    assert info["company_chunk_count"] == info["count"] > 2  # chunk の数


@pytest.mark.parametrize("limit_supported", [True, False])
def test_index_status_counts_documents_beyond_sample(store, monkeypatch, limit_supported):
    """chunk が出典の取得件数（20件）以上でも、company_count は chunk 数ではなく文書の数。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "64")
    other = "福利厚生: 社員寮と住宅手当があり、育児休業の取得実績もある。"
    cache.set_cached_context(
        KEY, [LONG_TEXT + "\n\n" + LONG_TEXT, other], source="web_search", doc_type="company_research"
    )
    if not limit_supported:
        collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
        real_get = collection.get

        def get_without_limit(where=None, include=None):
            return real_get(where=where, include=include)

        monkeypatch.setattr(collection, "get", get_without_limit)

    status = vs.get_index_status(company="ハヤテ物流", company_original="ハヤテ物流")

    info = next(c for c in status["collections"] if c["name"] == vs.COLLECTION_COMPANY_CONTEXT)
    assert info["company_chunk_count"] >= vs._STATUS_SAMPLE_LIMIT
    assert info["company_count"] == 2


def test_parent_of_another_cache_key_is_not_returned(store, monkeypatch):
    """親の cache_key が子と違うときは、その全文を返さず落とす。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))
    got = collection.get()
    parent_id = next(i for i, m in zip(got["ids"], got["metadatas"]) if m.get("parent_text") == LONG_TEXT)
    collection.update(ids=[parent_id], metadatas=[{"cache_key": "another-key"}])
    # 検索で親の行そのものは当たらなかった場合を作る（子の chunk 1件だけを渡す）
    # _id は検索の経路が付ける値なので、ここでも付ける
    children = [
        (d, dict(m, _id=i))
        for i, d, m in zip(got["ids"], got["documents"], got["metadatas"])
        if i != parent_id
    ]

    assert children and vs._full_texts(collection, children[:1]) == []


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


def test_reembed_single_chunk_keeps_original_whitespace(client, monkeypatch):
    """再取得でも、1件の chunk で前後の空白や改行が落ちるなら、返す全文は分割する前の本文のまま。"""
    original = "  採用情報: 新卒は毎年20名を採用する。\n"
    memory = MemoryClient()
    with use_chroma_client(memory), patch("main.embed_texts", side_effect=EMBED), \
            patch("main._run_async", return_value=original):
        res = client.post(
            "/vector/reembed", json={"company_name": "ハヤテ物流", "doc_type": "company_research"}
        )
    assert res.status_code == 200, res.text
    rows = memory.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))._rows.values()
    assert [row["metadata"]["parent_text"] for row in rows] == [original]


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


# ── 書き直し・古い chunk・古い全文（SOCAIAGENT-660 のレビュー指摘） ─────────


def _company_collection(store):
    return store.get_collection(vs.physical_collection_name(vs.COLLECTION_COMPANY_CONTEXT))


def test_search_does_not_depend_on_vector_query(store, monkeypatch):
    """HNSW の検索が失敗しても（書き直したあとに起きる）、全件を読んで距離を計算するので文脈が返る。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = _company_collection(store)

    def failing_query(**_):
        raise RuntimeError("Cannot return the results in a contigious 2D array. Probably ef or M is too small")

    monkeypatch.setattr(collection, "query", failing_query)

    assert cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金") == [LONG_TEXT]


def test_falls_back_to_vector_query_when_scan_fails(store, monkeypatch):
    """全件を読めないとき（get の失敗）は、従来の検索（query）で取る。"""
    _seed(store)
    collection = _company_collection(store)
    real_get = collection.get

    def get_failing_with_embeddings(**kwargs):
        if "embeddings" in (kwargs.get("include") or []):
            raise RuntimeError("scan failed")
        return real_get(**kwargs)

    monkeypatch.setattr(collection, "get", get_failing_with_embeddings)

    assert TAIL in _query()


def test_falls_back_to_vector_query_when_scan_reaches_limit(store, monkeypatch):
    """全件が上限に届いたときは、取り切れていないので query に任せる。"""
    _seed(store)
    monkeypatch.setattr(vs, "SCAN_LIMIT", 2)
    collection = _company_collection(store)
    calls = []
    real_query = collection.query
    monkeypatch.setattr(collection, "query", lambda **kw: calls.append(1) or real_query(**kw))

    assert TAIL in _query()
    assert calls


def test_nearest_document_of_split_text_is_returned_as_full_text(store, monkeypatch):
    """分割した文書だけがあり、全 chunk が閾値を超えても、いちばん近い chunk の全文を返す。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.0001")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")

    assert cache.get_cached_context(KEY, query="資格取得支援 受験料 報奨金") == [LONG_TEXT]


def test_expired_chunk_is_not_used_as_nearest_candidate(store, monkeypatch):
    """TTL を where で絞らない設定でも、期限切れの chunk は「いちばん近い1件」の代わりにしない。"""
    monkeypatch.setenv("RAG_TTL_WHERE", "0")
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.0001")
    _seed(store)
    collection = _company_collection(store)
    got = collection.get()
    expired = next(i for i, d in zip(got["ids"], got["documents"]) if d == TAIL)
    collection.update(ids=[expired], metadatas=[{"fetched_at_ts": 1}])

    got_docs = _query()

    assert len(got_docs) == 1 and TAIL not in got_docs


def test_identical_documents_are_returned_once(store):
    """同じ本文の文書が複数あっても、同じ全文を2回返さない。"""
    docs = [TAIL, TAIL]
    vs.set_cached_documents(KEY, docs, EMBED(docs), source="test", doc_type="company_research")

    assert _query() == [TAIL]


def test_old_chunk_left_by_failed_cleanup_does_not_take_the_slot(store, monkeypatch):
    """前の書き込みの chunk が残っていて新しい chunk より近くても、文書の枠を取らず、新しい全文が返る。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = _company_collection(store)
    got = collection.get()
    head = next(m for m in got["metadatas"] if m.get("parent_text") == LONG_TEXT)
    query = "資格取得支援 受験料 報奨金"
    # 質問と完全に同じ向きの埋め込みを持つ古い chunk（掃除の失敗で残ったもの）
    collection.upsert(
        ids=["stale_chunk"],
        documents=["古い断片"],
        embeddings=EMBED([query]),
        metadatas=[{**head, "write_id": "old-write", "parent_text": "", "chunk_index": 3}],
    )

    got_docs = vs.get_cached_documents(KEY, EMBED([query])[0], n_results=1)

    assert got_docs == [LONG_TEXT]


def test_stale_parent_text_from_older_code_is_not_returned(store, monkeypatch):
    """前の版のコードが同じ ID を全文1件で書き直すと、Chroma のマージで古い parent_text が残る。古い全文は返さない。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "120")
    cache.set_cached_context(KEY, [LONG_TEXT], source="web_search", doc_type="company_research")
    collection = _company_collection(store)
    got = collection.get()
    head_id = next(i for i, m in zip(got["ids"], got["metadatas"]) if m.get("parent_text") == LONG_TEXT)
    collection.delete(ids=[i for i in got["ids"] if i != head_id])
    new_text = "新しい本文: 資格取得支援の制度が変わり、受験料は半額の補助になった。"
    # parent_text を書かない版の書き込み（項目ごとのマージで parent_text が残る）
    collection.upsert(
        ids=[head_id], documents=[new_text], embeddings=EMBED([new_text]), metadatas=[{"fetched_at_ts": vs._now_ts()}]
    )

    assert cache.get_cached_context(KEY, query="資格取得支援 受験料") == [new_text]


@pytest.mark.parametrize("raw", ["inf", "-inf", "nan", "Infinity"])
def test_non_finite_threshold_is_disabled(monkeypatch, raw):
    monkeypatch.setenv("RAG_MAX_DISTANCE", raw)
    assert vs.max_cosine_distance() is None


# ── 全件を読む経路の境界（テストレビューの指摘） ─────────────────────


class _StubCollection:
    def __init__(self, result):
        self.result = result

    def get(self, **_):
        return self.result


def _scan(result, query=(1.0, 0.0, 0.0)):
    return vs._scan_candidates(_StubCollection(result), list(query), {"company": "x"})


@pytest.mark.parametrize(
    "result",
    [
        {"ids": ("a",), "documents": ["d"], "metadatas": [{}], "embeddings": [[1, 0, 0]]},  # ids が list でない
        {"ids": ["a"], "documents": None, "metadatas": [{}], "embeddings": [[1, 0, 0]]},
        {"ids": ["a"], "documents": ["d"], "metadatas": None, "embeddings": [[1, 0, 0]]},
        {"ids": ["a"], "documents": ["d"], "metadatas": [{}], "embeddings": None},
        {"ids": ["a", "b"], "documents": ["d"], "metadatas": [{}, {}], "embeddings": [[1, 0, 0], [0, 1, 0]]},
        {"ids": ["a", "b"], "documents": ["d", "e"], "metadatas": [{}], "embeddings": [[1, 0, 0], [0, 1, 0]]},
        {"ids": ["a", "b"], "documents": ["d", "e"], "metadatas": [{}, {}], "embeddings": [[1, 0, 0]]},
        {"ids": ["a"], "documents": ["d"], "metadatas": [{}], "embeddings": [[1, 0]]},  # 次元が違う
        {"ids": ["a", "b"], "documents": ["d", "e"], "metadatas": [{}, {}], "embeddings": [[1, 0, 0], [1, 0]]},
    ],
)
def test_scan_returns_none_for_unusable_result(result):
    assert _scan(result) is None


def test_scan_empty_collection_is_empty_list_without_query():
    assert _scan({"ids": [], "documents": [], "metadatas": [], "embeddings": []}) == []


def test_scan_sorts_by_distance_and_zero_vector_has_no_distance():
    got = _scan({
        "ids": ["zero", "far", "near"], "documents": ["z", "f", "n"], "metadatas": [{}, {}, {}],
        "embeddings": [[0, 0, 0], [0, 1, 0], [1, 0, 0]],
    })
    assert [c[3] for c in got] == ["near", "far", "zero"]
    assert got[0][2] == pytest.approx(0.0) and got[1][2] == pytest.approx(1.0) and got[2][2] is None


def test_scan_limit_boundary(store, monkeypatch):
    """件数がちょうど上限のときは取り切れたか分からないので query に任せる。上限より少なければ全件読む。"""
    _seed(store)
    collection = _company_collection(store)
    count = collection.count()
    calls = []
    real_query = collection.query
    monkeypatch.setattr(collection, "query", lambda **kw: calls.append(1) or real_query(**kw))
    monkeypatch.setattr(vs, "SCAN_LIMIT", count)
    assert TAIL in _query() and calls
    calls.clear()
    monkeypatch.setattr(vs, "SCAN_LIMIT", count + 1)
    assert TAIL in _query() and not calls


def test_n_results_caps_returned_documents(store):
    docs = [TAIL, "福利厚生: 社員寮と住宅手当がある。", "勤務地: 横浜と大阪に拠点がある。"]
    vs.set_cached_documents(KEY, docs, EMBED(docs), source="test", doc_type="company_research")
    assert len(vs.get_cached_documents(KEY, EMBED(["資格取得支援"])[0], n_results=2)) == 2


def test_nearest_ignores_chunks_without_distance(monkeypatch):
    """距離が無い chunk は「いちばん近い1件」にしない。距離のある chunk を使う。"""
    monkeypatch.setenv("RAG_MAX_DISTANCE", "0.1")
    candidates = [("距離なし", {}, None, "a"), ("遠い", {}, 0.9, "b")]
    assert [doc for doc, _ in vs._select_hits(candidates, 5, 0.1)] == ["遠い"]


def test_vector_query_result_without_ids_does_not_raise():
    class Collection:
        metadata = {"hnsw:space": "cosine"}

        def query(self, **_):
            return {"documents": [["本文"]], "metadatas": [[{}]], "distances": [[0.2]]}

    got = vs._vector_candidates(Collection(), [1.0], {"company": "x"}, 5, None)
    assert got == [("本文", {}, 0.2, None)]


def test_index_status_counts_legacy_documents_beyond_sample(store, monkeypatch):
    """分割する前に書いた文書（chunk_index なし）も、出典の取得件数を超えたあとの数え方で1件ずつ数える。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "64")
    cache.set_cached_context(KEY, [LONG_TEXT + "\n\n" + LONG_TEXT], source="web_search", doc_type="company_research")
    collection = _company_collection(store)
    meta = next(m for m in collection.get()["metadatas"] if m.get("chunk_index") == 0)
    legacy = {k: v for k, v in meta.items() if k not in ("chunk_index", "chunk_count", "parent_id", "parent_text", "write_id")}
    collection.upsert(
        ids=["legacy_1", "legacy_2"], documents=["旧1", "旧2"], embeddings=EMBED(["旧1", "旧2"]), metadatas=[legacy, legacy]
    )
    status = vs.get_index_status(company="ハヤテ物流", company_original="ハヤテ物流")
    info = next(c for c in status["collections"] if c["name"] == vs.COLLECTION_COMPANY_CONTEXT)
    assert info["company_chunk_count"] >= vs._STATUS_SAMPLE_LIMIT
    assert info["company_count"] == 3
