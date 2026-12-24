"""企業データの再埋め込みの置き換え（SOCAIAGENT-658）。

以前は「削除 → 再取得」の順で、再取得が例外・空だと企業データが空のまま残った。
「新しく書く → 書けたことを確かめる → 旧文書を消す」の順になっていることを、本物の Chroma で確かめる。
"""
from typing import Any, Dict, List
from unittest.mock import patch

import pytest

import vector_store as vs

EMB = [0.1, 0.2, 0.3]


def _matches(meta: Dict[str, Any], where: Dict[str, Any]) -> bool:
    if not where:
        return True
    if "$and" in where:
        return all(_matches(meta, w) for w in where["$and"])
    return all(
        meta.get(k) in v["$in"] if isinstance(v, dict) and "$in" in v else meta.get(k) == v
        for k, v in where.items()
    )


class FakeCollection:
    """テストの chromadb はスタブなので、使う操作（upsert / get / delete / count）だけを持つ偽物。get は ids・documents・metadatas を返す。"""

    def __init__(self, name: str, metadata=None) -> None:
        self.name = name
        self.metadata = metadata
        self.rows: Dict[str, Dict[str, Any]] = {}

    def upsert(self, ids, documents, embeddings, metadatas):
        for i, doc, meta in zip(ids, documents, metadatas):
            self.rows[i] = {"document": doc, "metadata": dict(meta)}

    def get(self, ids=None, where=None, include=None):
        picked = [i for i in self.rows if (ids is None or i in ids) and _matches(self.rows[i]["metadata"], where or {})]
        return {
            "ids": picked,
            "documents": [self.rows[i]["document"] for i in picked],
            "metadatas": [dict(self.rows[i]["metadata"]) for i in picked],
        }

    def delete(self, ids=None, where=None):
        for i in [i for i in self.rows if (ids is None or i in ids) and _matches(self.rows[i]["metadata"], where or {})]:
            del self.rows[i]

    def count(self):
        return len(self.rows)


class FakeChroma:
    def __init__(self) -> None:
        self.collections: Dict[str, FakeCollection] = {}

    def get_or_create_collection(self, name, metadata=None):
        # 本物の Chroma と同じく、既存のコレクションへの metadata（距離関数）の指定は無視する
        return self.collections.setdefault(name, FakeCollection(name, metadata))

    def get_collection(self, name):
        return self.collections[name]

    def list_collections(self) -> List[str]:
        return list(self.collections)


@pytest.fixture
def chroma(monkeypatch):
    client = FakeChroma()
    monkeypatch.setattr(vs, "get_chroma_client", lambda: client)
    monkeypatch.delenv("RAG_COLLECTION_SUFFIX", raising=False)
    return client


def _seed(client, collection, company, role, docs, doc_type, company_original=None):
    key = vs.build_cache_key(doc_type, company, role, company_original=company_original or company)
    col = client.get_or_create_collection(vs.physical_collection_name(collection))
    ids = vs._doc_ids(key, len(docs), doc_type)
    meta = vs.parse_cache_key(key)
    col.upsert(
        ids=ids, documents=docs, embeddings=[EMB] * len(docs),
        metadatas=[{"company": meta["company"], "company_hash": meta.get("company_hash", ""), "role": role,
                    "doc_type": doc_type, "source": "seed", "fetched_at": "2026-11-01T00:00:00+00:00",
                    "cache_key": key} for _ in docs],
    )
    return key


def _docs(client, collection, company):
    col = client.get_or_create_collection(vs.physical_collection_name(collection))
    got = col.get(where={"company": company}, include=["documents"])
    return sorted(got.get("documents") or [])


# --- replace_documents ---------------------------------------------------------


def test_replace_documents_removes_old_chunks_and_other_roles(chroma):
    key = _seed(chroma, "company_context", "A社", "指定なし", ["旧1", "旧2", "旧3"], "company_research")
    _seed(chroma, "company_context", "A社", "エンジニア", ["別の役割の旧文書"], "company_research")
    _seed(chroma, "company_context", "B社", "指定なし", ["B社の文書"], "company_research")

    outcome = vs.replace_documents(key, ["新"], [EMB], source="web_search", doc_type="company_research")

    assert outcome == {"collection": "company_context", "replaced": 1, "deleted": 3}
    assert _docs(chroma, "company_context", "A社") == ["新"]
    # 別の企業は消さない（company と company_hash で絞る）
    assert _docs(chroma, "company_context", "B社") == ["B社の文書"]


def test_replace_documents_keeps_other_doc_types_and_purges_legacy_docs(chroma):
    # company_context は resume_review と company_research が共有している。再取得は指定した用途だけを
    # 置き換え、別の用途は残す。doc_type を持たない同じ企業の旧文書は消す（残すと、backfill のあと
    # 検索が会社と TTL だけで旧文書を返す。SOCAIAGENT-659 のレビューの Mid）。別の企業の旧文書は消さない
    key = _seed(chroma, "company_context", "A社", "指定なし", ["旧1", "旧2"], "company_research")
    _seed(chroma, "company_context", "A社", "エンジニア", ["添削用"], "resume_review")
    col = chroma.get_or_create_collection(vs.physical_collection_name("company_context"))
    col.upsert(ids=["legacy"], documents=["doc_type の無い旧文書"], embeddings=[EMB],
               metadatas=[{"company": "A社", "company_hash": vs._company_hash("A社")}])
    col.upsert(ids=["legacy-b"], documents=["B社の doc_type の無い旧文書"], embeddings=[EMB],
               metadatas=[{"company": "B社", "company_hash": vs._company_hash("B社")}])

    outcome = vs.replace_documents(key, ["新"], [EMB], source="web_search", doc_type="company_research")

    assert outcome["deleted"] == 2
    assert _docs(chroma, "company_context", "A社") == ["新", "添削用"]
    assert _docs(chroma, "company_context", "B社") == ["B社の doc_type の無い旧文書"]


def test_replace_documents_purges_given_doc_types(chroma):
    # 再埋め込みは resume_review を company_research として取り直すので、両方の旧文書を入れ替える
    key = _seed(chroma, "company_context", "A社", "指定なし", ["旧研究"], "company_research")
    _seed(chroma, "company_context", "A社", "エンジニア", ["旧添削1", "旧添削2"], "resume_review")
    col = chroma.get_or_create_collection(vs.physical_collection_name("company_context"))
    col.upsert(ids=["legacy"], documents=["doc_type の無い旧文書"], embeddings=[EMB],
               metadatas=[{"company": "A社", "company_hash": vs._company_hash("A社")}])

    outcome = vs.replace_documents(
        key, ["新"], [EMB], source="web_search", doc_type="company_research",
        purge_doc_types=["company_research", "resume_review"],
    )

    # company_research の旧文書は同じ ID に上書きされ、resume_review の2件と doc_type の無い旧文書が消える
    assert outcome["deleted"] == 3
    assert _docs(chroma, "company_context", "A社") == ["新"]


def test_replace_documents_keeps_old_when_write_cannot_be_confirmed(chroma):
    key = _seed(chroma, "company_context", "A社", "指定なし", ["旧"], "company_research")
    real = chroma.get_or_create_collection

    class Unconfirmed:
        def __init__(self, col):
            self._col = col

        def __getattr__(self, name):
            return getattr(self._col, name)

        def upsert(self, **kwargs):
            pass  # 書けなかったことにする

        def get(self, **kwargs):
            if "ids" in kwargs:
                return {"ids": []}
            return self._col.get(**kwargs)

    with patch.object(chroma, "get_or_create_collection", side_effect=lambda name, **kw: Unconfirmed(real(name, **kw))):
        with pytest.raises(vs.ReplaceDocumentsError):
            vs.replace_documents(key, ["新"], [EMB], doc_type="company_research")
    assert _docs(chroma, "company_context", "A社") == ["旧"]


def test_collection_suffix_switches_physical_name(chroma, monkeypatch):
    monkeypatch.setenv("RAG_COLLECTION_SUFFIX", "g2")
    key = vs.build_cache_key("es_review", "A社", company_original="A社")
    vs.replace_documents(key, ["新"], [EMB], doc_type="es_review")
    assert "es_review_g2" in chroma.list_collections()


# --- POST /vector/reembed ------------------------------------------------------


def _patch_fetch(monkeypatch, research=None, hints=None, es=None):
    """Web 検索の結果を差し替える。値が例外ならそれを投げる。"""
    import main

    from tests.async_helpers import embed_from_sync

    async def web_search(company: str, role: str):
        value = es if role == "" else research
        if isinstance(value, Exception):
            raise value
        return value

    async def hints_search(company: str, role: str):
        if isinstance(hints, Exception):
            raise hints
        return hints

    monkeypatch.setattr(main, "_run_web_search_pipeline", web_search)
    monkeypatch.setattr(main, "_run_hints_web_search_async", hints_search)
    monkeypatch.setattr(main, "embed_texts", embed_from_sync(lambda texts: [EMB for _ in texts]))


def test_reembed_web_search_exception_returns_502_and_keeps_data(client, chroma, monkeypatch):
    """以前の順（削除 → 再取得）だと、ここで企業データが空になっていた。"""
    _seed(chroma, "es_review", "A社", "指定なし", ["旧ES"], "es_review")
    _patch_fetch(monkeypatch, es=RuntimeError("search down"))

    res = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": True})

    assert res.status_code == 502
    assert _docs(chroma, "es_review", "A社") == ["旧ES"]


def test_reembed_empty_result_keeps_old_data(client, chroma, monkeypatch):
    _seed(chroma, "es_review", "A社", "指定なし", ["旧ES"], "es_review")
    _patch_fetch(monkeypatch, es="")

    body = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": True}).json()

    assert body["refreshed"] is False and body["deleted"] == 0
    assert body["results"] == [{"doc_type": "es_review", "status": "unchanged", "deleted": 0, "error": None}]
    assert _docs(chroma, "es_review", "A社") == ["旧ES"]


def test_reembed_success_replaces_without_leftovers(client, chroma, monkeypatch):
    _seed(chroma, "es_review", "A社", "指定なし", ["旧1", "旧2"], "es_review")
    _patch_fetch(monkeypatch, es="新ES")

    body = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": True}).json()

    assert body["refreshed"] is True and body["sources"] == ["es_review"]
    assert _docs(chroma, "es_review", "A社") == ["新ES"]


def test_reembed_splits_long_text_into_chunks(client, chroma, monkeypatch):
    """取り直した本文も、ほかの書き込み口と同じく分割して保存する（SOCAIAGENT-660）。"""
    monkeypatch.setenv("RAG_CHUNK_TOKENS", "40")
    monkeypatch.setenv("RAG_CHUNK_OVERLAP_TOKENS", "0")
    _seed(chroma, "es_review", "A社", "指定なし", ["旧1", "旧2", "旧3", "旧4", "旧5", "旧6"], "es_review")
    sentences = [f"第{i}段落: 物流センターで検品と保管と仕分けを一つの流れとして管理している。" for i in range(1, 7)]
    _patch_fetch(monkeypatch, es="\n\n".join(sentences))

    body = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": True}).json()

    assert body["refreshed"] is True
    docs = _docs(chroma, "es_review", "A社")
    assert len(docs) >= 2 and not any(d.startswith("旧") for d in docs)
    assert all(any(s in d for d in docs) for s in sentences)
    col = chroma.get_or_create_collection(vs.physical_collection_name("es_review"))
    metas = col.get(where={"company": "A社"}, include=["metadatas"])["metadatas"]
    assert sorted(m["chunk_index"] for m in metas) == list(range(len(docs)))
    assert {m["chunk_count"] for m in metas} == {len(docs)}


@pytest.mark.parametrize("doc_type", ["resume_review", None])
def test_reembed_resume_review_or_all_replaces_resume_review_docs(client, chroma, monkeypatch, doc_type):
    # resume_review は company_research として取り直す。resume_review の旧文書も入れ替えないと、
    # 応答は replaced なのに、TTL 切れまで旧文書が返り続ける（レビューの Major 1）
    _seed(chroma, "company_context", "A社", "指定なし", ["旧研究"], "company_research")
    _seed(chroma, "company_context", "A社", "エンジニア", ["旧添削"], "resume_review")
    _patch_fetch(monkeypatch, research="新研究", hints="新ヒント", es="新ES")

    payload = {"company_name": "A社", "refresh": True, **({"doc_type": doc_type} if doc_type else {})}
    body = client.post("/vector/reembed", json=payload).json()

    assert {r["doc_type"]: r["status"] for r in body["results"]}["company_research"] == "replaced"
    assert _docs(chroma, "company_context", "A社") == ["新研究"]


def test_reembed_company_research_keeps_resume_review_docs(client, chroma, monkeypatch):
    # company_research だけを指定したときは、resume_review の文書は入れ替えない
    _seed(chroma, "company_context", "A社", "指定なし", ["旧研究"], "company_research")
    _seed(chroma, "company_context", "A社", "エンジニア", ["添削"], "resume_review")
    _patch_fetch(monkeypatch, research="新研究")

    client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "company_research", "refresh": True})

    assert _docs(chroma, "company_context", "A社") == ["新研究", "添削"]


def test_reembed_partial_failure_replaces_only_successful_types(client, chroma, monkeypatch):
    _seed(chroma, "company_context", "A社", "指定なし", ["旧研究"], "company_research")
    _seed(chroma, "interview_hints", "A社", "一般職", ["旧ヒント"], "interview_hints")
    _seed(chroma, "es_review", "A社", "指定なし", ["旧ES"], "es_review")
    _patch_fetch(monkeypatch, research="新研究", hints=RuntimeError("down"), es="新ES")

    res = client.post("/vector/reembed", json={"company_name": "A社", "refresh": True})

    assert res.status_code == 200
    body = res.json()
    assert body["status"] == "partial"
    assert {r["doc_type"]: r["status"] for r in body["results"]} == {
        "company_research": "replaced", "interview_hints": "failed", "es_review": "replaced",
    }
    assert _docs(chroma, "company_context", "A社") == ["新研究"]
    assert _docs(chroma, "interview_hints", "A社") == ["旧ヒント"]  # 失敗した分は残す
    assert _docs(chroma, "es_review", "A社") == ["新ES"]


def test_reembed_rejects_concurrent_run_for_same_company(client, chroma, monkeypatch):
    from routers import vector as vector_router

    _patch_fetch(monkeypatch, es="新ES")
    key = vs.build_cache_key("lock", "A社", company_original="A社")
    assert vector_router._try_start(key)
    try:
        res = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": True})
        assert res.status_code == 409
    finally:
        vector_router._finish(key)


def test_reembed_without_refresh_only_deletes(client, chroma):
    _seed(chroma, "es_review", "A社", "指定なし", ["旧ES"], "es_review")
    body = client.post("/vector/reembed", json={"company_name": "A社", "doc_type": "es_review", "refresh": False}).json()
    assert body["deleted"] == 1
    assert _docs(chroma, "es_review", "A社") == []


# --- 全件再構築（scripts/rebuild_collections.py） -------------------------------


class FakeFullCollection(FakeCollection):
    def __init__(self, name, metadata=None, client=None):
        super().__init__(name, metadata)
        self.client = client

    def modify(self, name=None, metadata=None):
        if name:
            if self.client.fail_rename_to == name:
                self.client.fail_rename_to = None  # 1回だけ失敗させる
                raise RuntimeError("rename failed")
            assert name not in self.client.collections, f"{name} は既にある"
            del self.client.collections[self.name]
            self.name = name
            self.client.collections[name] = self

    def upsert(self, ids, documents, embeddings, metadatas):
        for i, doc, emb, meta in zip(ids, documents, embeddings, metadatas):
            self.rows[i] = {"document": doc, "embedding": emb, "metadata": dict(meta)}

    def get(self, ids=None, where=None, include=None, limit=None, offset=0):
        picked = [i for i in self.rows if (ids is None or i in ids) and _matches(self.rows[i]["metadata"], where or {})]
        picked = picked[offset:offset + limit] if limit else picked
        return {
            "ids": picked,
            "documents": [self.rows[i]["document"] for i in picked],
            "embeddings": [self.rows[i].get("embedding", EMB) for i in picked],
            "metadatas": [self.rows[i]["metadata"] for i in picked],
        }


class FakeFullChroma(FakeChroma):
    def __init__(self) -> None:
        super().__init__()
        self.fail_rename_to = None

    def get_or_create_collection(self, name, metadata=None):
        return self.collections.setdefault(name, FakeFullCollection(name, metadata, self))

    def delete_collection(self, name):
        del self.collections[name]


def test_rebuild_copies_to_new_generation_and_keeps_old(monkeypatch):
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(vs, "get_chroma_client", lambda: client)
    monkeypatch.delenv("RAG_COLLECTION_SUFFIX", raising=False)
    monkeypatch.setattr(rb, "BATCH", 2)  # ページングも通す
    _seed(client, "company_context", "A社", "指定なし", ["研究1", "研究2", "研究3"], "company_research")
    _seed(client, "es_review", "A社", "指定なし", ["ES"], "es_review")

    copied = rb.copy_collections(client, "", "g2", space="cosine")

    assert copied == {"company_context": 3, "interview_hints": 0, "es_review": 1}
    assert client.collections["company_context_g2"].metadata == {"hnsw:space": "cosine"}
    assert sorted(r["document"] for r in client.collections["company_context_g2"].rows.values()) == ["研究1", "研究2", "研究3"]
    # 写している間も旧世代はそのまま（検索できる）
    assert len(client.collections["company_context"].rows) == 3


def test_rebuild_refuses_to_drop_current_generation(monkeypatch):
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setenv("RAG_COLLECTION_SUFFIX", "g2")
    client.get_or_create_collection("company_context_g2")
    with pytest.raises(ValueError):
        rb.drop_generation(client, "g2")
    client.get_or_create_collection("company_context")
    assert rb.drop_generation(client, "") == ["company_context"]


# --- 距離関数を cosine にする（SOCAIAGENT-554） -----------------------------------


def test_new_company_collections_are_created_with_cosine(chroma):
    key = vs.build_cache_key("company_research", "A社", company_original="A社")
    vs.set_cached_documents(key, ["本文"], [EMB], source="web_search", doc_type="company_research")
    vs.replace_documents(vs.build_cache_key("es_review", "B社", company_original="B社"), ["ES"], [EMB],
                         source="web_search", doc_type="es_review")

    assert chroma.collections["company_context"].metadata == {"hnsw:space": "cosine"}
    assert chroma.collections["es_review"].metadata == {"hnsw:space": "cosine"}


def test_existing_l2_collection_is_opened_as_is(chroma):
    # 既存の l2 のコレクションに cosine を指定しても、距離関数は変わらない（本物の Chroma も同じ。再構築で切り替える）
    chroma.get_or_create_collection("company_context")
    key = vs.build_cache_key("company_research", "A社", company_original="A社")
    vs.set_cached_documents(key, ["本文"], [EMB], source="web_search", doc_type="company_research")

    assert vs.collection_space(chroma.collections["company_context"]) == "l2"


@pytest.mark.parametrize("metadata,space", [(None, "l2"), ({"hnsw:space": "cosine"}, "cosine"), ({}, "l2"), ("壊れた値", "l2")])
def test_collection_space(metadata, space):
    class Col:
        pass

    col = Col()
    col.metadata = metadata
    assert vs.collection_space(col) == space


def test_rebuild_defaults_to_cosine_and_refuses_existing_target_with_other_space(monkeypatch):
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(vs, "get_chroma_client", lambda: client)
    monkeypatch.delenv("RAG_COLLECTION_SUFFIX", raising=False)
    _seed(client, "company_context", "A社", "指定なし", ["研究"], "company_research")

    rb.copy_collections(client, "", "g2")
    assert client.collections["company_context_g2"].metadata == {"hnsw:space": "cosine"}

    # 写し先が l2 で既にあると、指定が黙って無視されるので止める
    client.get_or_create_collection("company_context_g3")
    with pytest.raises(RuntimeError, match="l2"):
        rb.copy_collections(client, "", "g3")


def _seed_students(client, n, metadata=None):
    col = client.get_or_create_collection("student_profiles", metadata=metadata)
    col.upsert(ids=[f"student-{i}" for i in range(n)], documents=[""] * n,
               embeddings=[[float(i), 1.0] for i in range(n)], metadatas=[{"user_id": i} for i in range(n)])
    return col


def test_rebuild_student_profiles_swaps_to_cosine_and_keeps_old(monkeypatch):
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(rb, "BATCH", 2)  # ページングも通す
    _seed_students(client, 3)

    assert rb.rebuild_student_profiles(client)["status"] == "dry_run"
    assert "student_profiles__cos554" not in client.collections  # 確認だけでは書かない

    out = rb.rebuild_student_profiles(client, apply=True)

    assert out["status"] == "swapped" and out["copied"] == 3
    new = client.collections["student_profiles"]
    assert new.metadata == {"hnsw:space": "cosine"}
    assert sorted(new.rows) == ["student-0", "student-1", "student-2"]
    assert new.rows["student-2"]["embedding"] == [2.0, 1.0] and new.rows["student-2"]["metadata"] == {"user_id": 2}
    assert vs.collection_space(client.collections["student_profiles__l2old554"]) == "l2"
    assert rb.collection_status(client)["student_profiles"] == {"space": "cosine", "count": 3}

    # 2回目は何もしない。旧いコレクションは --drop-student-old で消す
    assert rb.rebuild_student_profiles(client, apply=True)["status"] == "already_cosine"
    assert rb.drop_student_old(client) == ["student_profiles__l2old554"]
    assert rb.drop_student_old(client) == []


def test_rebuild_student_profiles_restores_name_when_rename_fails():
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    _seed_students(client, 2)
    client.fail_rename_to = "student_profiles"  # 写しを student_profiles にする改名だけが失敗する

    with pytest.raises(RuntimeError):
        rb.rebuild_student_profiles(client, apply=True)

    # 元の名前に戻し、学生検索が空のコレクションを作らないようにする
    assert vs.collection_space(client.collections["student_profiles"]) == "l2"
    assert len(client.collections["student_profiles"].rows) == 2


def test_rebuild_student_profiles_stops_when_old_collection_is_left():
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    _seed_students(client, 1)
    client.get_or_create_collection("student_profiles__l2old554")
    with pytest.raises(RuntimeError, match="drop-student-old"):
        rb.rebuild_student_profiles(client, apply=True)


def _interrupt_after_old_rename(client):
    """元を旧い名前にした直後に止まった状態を作る（写しはそろっている）。"""
    from scripts import rebuild_collections as rb

    _seed_students(client, 3)
    swap = client.get_or_create_collection(rb.STUDENT_SWAP, metadata={"hnsw:space": "cosine"})
    rb._copy_all(client.collections["student_profiles"], swap)
    client.collections["student_profiles"].modify(name=rb.STUDENT_OLD)
    return rb


@pytest.mark.parametrize("service_created_empty", [False, True])
def test_rebuild_student_profiles_resumes_interrupted_swap(service_created_empty):
    client = FakeFullChroma()
    rb = _interrupt_after_old_rename(client)
    if service_created_empty:
        # 中断のあとに rag-review が起動し、空の cosine の student_profiles を作った
        client.get_or_create_collection("student_profiles", metadata={"hnsw:space": "cosine"})

    assert rb.rebuild_student_profiles(client) == {
        "status": "interrupted", "action": "resume", "old_count": 3, "kept_new": 0,
    }
    out = rb.rebuild_student_profiles(client, apply=True)

    assert out["status"] == "resumed"
    assert vs.collection_space(client.collections["student_profiles"]) == "cosine"
    assert len(client.collections["student_profiles"].rows) == 3
    assert rb.STUDENT_SWAP not in client.collections


def test_rebuild_student_profiles_rolls_back_when_swap_is_incomplete():
    client = FakeFullChroma()
    rb = _interrupt_after_old_rename(client)
    del client.collections[rb.STUDENT_SWAP].rows["student-0"]  # 写しが足りない

    out = rb.rebuild_student_profiles(client, apply=True)

    assert out == {"status": "rolled_back", "count": 3, "kept_new": 0}
    assert vs.collection_space(client.collections["student_profiles"]) == "l2"
    assert len(client.collections["student_profiles"].rows) == 3
    # もう一度動かせば写し直して入れ替える
    assert rb.rebuild_student_profiles(client, apply=True)["status"] == "swapped"


@pytest.mark.parametrize("swap_complete", [True, False])
def test_interrupted_swap_keeps_registrations_made_after_interruption(swap_complete):
    # 中断のあとに rag-review が student_profiles を作り、新しい登録（学生10）と既存の学生の更新（学生1）が入った。
    # 移行済みと誤って判定せず、既存の学生も新しい登録も検索に残す（SOCAIAGENT-554 のレビュー）
    client = FakeFullChroma()
    rb = _interrupt_after_old_rename(client)
    if not swap_complete:
        del client.collections[rb.STUDENT_SWAP].rows["student-0"]
    current = client.get_or_create_collection("student_profiles", metadata={"hnsw:space": "cosine"})
    current.upsert(ids=["student-10", "student-1"], documents=["", ""], embeddings=[[9.0, 1.0], [1.5, 1.0]],
                   metadatas=[{"user_id": 10}, {"user_id": 1, "updated": True}])

    plan = rb.rebuild_student_profiles(client)
    assert plan["status"] == "interrupted" and plan["kept_new"] == 2
    out = rb.rebuild_student_profiles(client, apply=True)

    assert out["status"] == ("resumed" if swap_complete else "rolled_back")
    rows = client.collections["student_profiles"].rows
    assert sorted(rows) == ["student-0", "student-1", "student-10", "student-2"]
    assert rows["student-1"]["metadata"].get("updated") is True  # 中断のあとの更新が勝つ
    assert vs.collection_space(client.collections["student_profiles"]) == ("cosine" if swap_complete else "l2")


def test_delete_student_during_interruption_also_removes_from_swap(monkeypatch):
    # 改名の途中で止まっている間の削除は、写しにも反映する（再開したときに消した学生が戻らない）
    import student_profile_store as sps

    client = FakeFullChroma()
    monkeypatch.setattr(sps, "get_chroma_client", lambda: client)
    rb = _interrupt_after_old_rename(client)

    sps.delete_student(2)
    rb.rebuild_student_profiles(client, apply=True)

    assert "student-2" not in client.collections["student_profiles"].rows
    assert "student-2" not in client.collections[rb.STUDENT_OLD].rows


def test_delete_student_also_removes_from_old_collection(monkeypatch):
    import student_profile_store as sps
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(sps, "get_chroma_client", lambda: client)
    _seed_students(client, 2)
    rb.rebuild_student_profiles(client, apply=True)

    sps.delete_student(1)

    # 切り戻し用の旧いコレクションからも消える（切り戻しで同意撤回・退会した学生が戻らない）
    assert "student-1" not in client.collections["student_profiles"].rows
    assert "student-1" not in client.collections[rb.STUDENT_OLD].rows
    assert "student-0" in client.collections[rb.STUDENT_OLD].rows

    rb.drop_student_old(client)
    sps.delete_student(0)  # 旧いコレクションが無くても例外にしない
    assert "student-0" not in client.collections["student_profiles"].rows


@pytest.mark.parametrize("error", [ConnectionError("chroma down"), RuntimeError("timeout")])
def test_delete_student_raises_when_old_collection_delete_fails(monkeypatch, error):
    """旧いコレクションがあるのに消せないときは、握りつぶさずに失敗を返す（Backend にログが出る）。"""
    import student_profile_store as sps
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(sps, "get_chroma_client", lambda: client)
    _seed_students(client, 2)
    rb.rebuild_student_profiles(client, apply=True)

    def broken_get(name, *a, **kw):
        raise error

    monkeypatch.setattr(client, "get_collection", broken_get)
    with pytest.raises(type(error)):
        sps.delete_student(1)


def test_delete_student_ignores_old_collection_dropped_after_listing(monkeypatch):
    """一覧を見たあとに旧いコレクションが消された（コレクションが無い）ときは、何もしない。"""
    import student_profile_store as sps
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(sps, "get_chroma_client", lambda: client)
    _seed_students(client, 2)
    rb.rebuild_student_profiles(client, apply=True)

    def missing(name, *a, **kw):
        raise ValueError(f"Collection {name} does not exist.")

    monkeypatch.setattr(client, "get_collection", missing)
    assert sps.delete_student(1) == 1
    assert "student-1" not in client.collections["student_profiles"].rows


def test_prune_students_removes_unlisted_students_from_current_and_old(monkeypatch, tmp_path):
    """止めていた間に公開をやめた学生を、DB の一覧に合わせて今と旧いコレクションから消す。"""
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    monkeypatch.setattr(rb, "BATCH", 2)  # ページングも通す
    _seed_students(client, 5)
    rb.rebuild_student_profiles(client, apply=True)
    keep = tmp_path / "visible.txt"
    keep.write_text("\n".join(["# 公開してよい学生", "0", "2", "", "4", ""]), encoding="utf-8")

    assert rb.prune_students(client, rb._read_user_ids(str(keep))) == {
        "apply": False, "student_profiles": 2, rb.STUDENT_OLD: 2,
    }
    assert len(client.collections["student_profiles"].rows) == 5  # 確認だけでは消さない

    monkeypatch.setattr(rb.vs, "get_chroma_client", lambda: client)
    assert rb.main(["--prune-students", str(keep), "--apply"]) == 0
    for name in ("student_profiles", rb.STUDENT_OLD):
        assert sorted(client.collections[name].rows) == ["student-0", "student-2", "student-4"]


def test_prune_students_refuses_empty_list():
    from scripts import rebuild_collections as rb

    client = FakeFullChroma()
    _seed_students(client, 2)
    with pytest.raises(ValueError):
        rb.prune_students(client, set(), apply=True)
    assert len(client.collections["student_profiles"].rows) == 2
