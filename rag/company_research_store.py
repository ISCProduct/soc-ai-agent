"""企業研究AIの文章のベクトルストア操作（SOCAIAGENT-725）。

Backend が company_documents（公的資料・公式サイトの文章）を送り、ここで分割してベクトル化する。
文章の正本は Backend の MySQL にあり、このコレクションは作り直せる（消えても取り直しは要らない）。
検索は必ず企業IDで絞る。絞り忘れると別の会社の文章で答えてしまう。
"""
from __future__ import annotations

import logging
import math
import re
import threading
from contextlib import contextmanager
from datetime import datetime, timezone
from typing import Any, Dict, Iterator, List

from vector_store import get_chroma_client, physical_collection_name

logger = logging.getLogger("rag-review")

COLLECTION_COMPANY_RESEARCH = "company_research"

# 1チャンクの目安の文字数と、前のチャンクとの重なり。有報の1節（数百〜数千字）を数個に分ける長さ。
CHUNK_CHARS = 600
CHUNK_OVERLAP = 100
_COMPANY_RESEARCH_INDEX_LOCK = threading.RLock()
# 削除・リセットのたびに増やす。埋め込みはロック外で行うので、書き込み前にこの値で古い計算結果を弾く。
_index_epoch = 0


def index_epoch() -> int:
    return _index_epoch


def _bump_index_epoch() -> None:
    global _index_epoch
    _index_epoch += 1


@contextmanager
def index_lock() -> Iterator[None]:
    """企業研究インデックス更新とコレクション再作成を直列化する。"""
    with _COMPANY_RESEARCH_INDEX_LOCK:
        yield

_SENTENCE_END = re.compile(r"(?<=[。！？\n])")


def _collection() -> Any:
    # 距離は cosine（関連度を 1 - 距離 で読めるように）。既存コレクションと違い、作るときに指定する。
    return get_chroma_client().get_or_create_collection(
        physical_collection_name(COLLECTION_COMPANY_RESEARCH), metadata={"hnsw:space": "cosine"}
    )


def split_text(text: str, size: int = CHUNK_CHARS, overlap: int = CHUNK_OVERLAP) -> List[str]:
    """文の切れ目（。！？改行）で区切りながら、size 字前後のチャンクに分ける。

    1文が size を超えるときは機械的に切る。隣どうしは overlap 字重ねて、文脈が切れないようにする。
    """
    text = re.sub(r"[ \t　]+", " ", text or "").strip()
    if not text:
        return []
    sentences = [s for s in _SENTENCE_END.split(text) if s.strip()]
    chunks: List[str] = []
    buf = ""
    for s in sentences:
        while len(s) > size:  # 長すぎる1文
            if buf:
                chunks.append(buf)
                buf = ""
            chunks.append(s[:size])
            s = s[size - overlap:]
        if len(buf) + len(s) > size and buf:
            chunks.append(buf)
            buf = buf[-overlap:]
            # 重なりを残しても次の文と合わせて size を超えるなら、重なりを削って上限を守る
            if len(buf) + len(s) > size:
                buf = buf[len(buf) + len(s) - size:]
        buf += s
    if buf.strip():
        chunks.append(buf)
    return [c.strip() for c in chunks if c.strip()]


def replace_document(company_id: int, document_id: int, chunks: List[str], embeddings: List[List[float]], meta: Dict[str, Any]) -> int:
    """1文書のチャンクを置き換える。入れたチャンク数を返す。

    新しいチャンクを先に upsert し、そのあとで余った古いチャンク（chunk_index が新しい件数以上）を消す。
    先に消すと、登録に失敗したときにその文書が検索できなくなるため。
    """
    collection = _collection()
    if not chunks:
        collection.delete(where={"document_id": int(document_id)})
        return 0
    now = datetime.now(timezone.utc).isoformat()
    collection.upsert(
        ids=[f"doc-{document_id}-{i}" for i in range(len(chunks))],
        documents=chunks,
        embeddings=embeddings,
        metadatas=[
            {
                **{k: v for k, v in meta.items() if v is not None},
                "company_id": int(company_id),
                "document_id": int(document_id),
                "chunk_index": i,
                "indexed_at": now,
            }
            for i in range(len(chunks))
        ],
    )
    collection.delete(where={"$and": [{"document_id": int(document_id)}, {"chunk_index": {"$gte": len(chunks)}}]})
    return len(chunks)


def delete_company(company_id: int) -> None:
    """企業のチャンクをすべて消す（停止・削除した企業）。存在しなくても正常終了する。"""
    _bump_index_epoch()
    _collection().delete(where={"company_id": int(company_id)})


def reset_collection() -> None:
    """企業研究コレクションを破棄する。保存本文から埋め込み次元を変えて作り直すときに使う。"""
    client = get_chroma_client()
    physical_name = physical_collection_name(COLLECTION_COMPANY_RESEARCH)
    _bump_index_epoch()
    collections = client.list_collections()
    if physical_name in collections:
        client.delete_collection(physical_name)


def query(company_ids: List[int], embedding: List[float], top_k: int) -> List[Dict[str, Any]]:
    """企業IDで絞って、質問に近いチャンクを関連度順に返す。

    2社比較では企業ごとに検索して合算する（1回の検索で top_k を共有すると、質問に近い片方の
    企業だけで埋まるため）。件数は1社目が top_k - top_k // 2、2社目が top_k // 2（各最低1件）。
    片方の文書が足りなくても、もう片方で埋めない。
    """
    if not company_ids:
        return []
    ids = [int(c) for c in company_ids]
    if len(ids) == 1:
        quotas = [(ids[0], top_k)]
    else:
        quotas = [(ids[0], max(1, top_k - top_k // 2)), (ids[1], max(1, top_k // 2))]
    collection = _collection()
    rows: List[tuple[float, str, Dict[str, Any]]] = []
    for cid, n in quotas:
        result = collection.query(
            query_embeddings=[embedding],
            n_results=n,
            where={"company_id": cid},
            include=["documents", "metadatas", "distances"],
        )
        docs = (result.get("documents") or [[]])[0]
        metas = (result.get("metadatas") or [[]])[0]
        dists = (result.get("distances") or [[]])[0]
        for text, meta, dist in zip(docs, metas, dists):
            meta = meta or {}
            # 念のため企業IDをもう一度確かめる（where の書き間違いで他社の文章が混ざらないように）
            if int(meta.get("company_id", -1)) != cid:
                continue
            rows.append((float(dist), text, meta))
    rows.sort(key=lambda row: row[0])
    return [{"text": text, "score": 1.0 - dist, **meta} for dist, text, meta in rows]


def similar_companies(company_id: int, limit: int) -> List[Dict[str, Any]]:
    """保存済みチャンクの重心ベクトルで近い企業文書を検索する。"""
    collection = _collection()
    source_result = collection.get(where={"company_id": int(company_id)}, include=["embeddings"])
    embeddings = source_result.get("embeddings")
    if embeddings is None or len(embeddings) == 0:
        return []
    source_vectors = [[float(value) for value in vector] for vector in embeddings if vector is not None and len(vector) > 0]
    source = _normalized_centroid(source_vectors, len(source_vectors[0])) if source_vectors else None
    if source is None:
        return []

    excluded_ids = [int(company_id)]
    matches: List[Dict[str, Any]] = []
    # 最も近い未選択チャンクを1件ずつ取得し、企業単位の上位候補を返す。
    for _ in range(limit):
        result = collection.query(
            query_embeddings=[source],
            n_results=1,
            where={"company_id": {"$nin": list(excluded_ids)}},
            include=["metadatas", "distances"],
        )
        metadatas = (result.get("metadatas") or [[]])[0]
        distances = (result.get("distances") or [[]])[0]
        if not metadatas or not distances:
            break
        try:
            candidate_id = int((metadatas[0] or {}).get("company_id", 0))
        except (TypeError, ValueError):
            break
        if candidate_id <= 0 or candidate_id in excluded_ids:
            break
        excluded_ids.append(candidate_id)
        matches.append({"company_id": candidate_id, "score": 1.0 - float(distances[0])})
    return matches


def _normalized_centroid(vectors: List[List[float]], dimensions: int) -> List[float] | None:
    valid = [vector for vector in vectors if len(vector) == dimensions]
    if not valid or dimensions == 0:
        return None
    centroid = [sum(vector[i] for vector in valid) / len(valid) for i in range(dimensions)]
    norm = math.sqrt(sum(value * value for value in centroid))
    if norm == 0:
        return None
    return [value / norm for value in centroid]
