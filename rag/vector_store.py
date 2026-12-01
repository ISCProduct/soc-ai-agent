"""ベクトルストア（Chroma）クライアントと企業単位コレクション操作。

#573: 本番では CHROMA_HOST 経由の HttpClient、未設定時は PersistentClient にフォールバックする。
"""
from __future__ import annotations

import hashlib
import logging
import os
import re
import threading
import unicodedata
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple

import chromadb

logger = logging.getLogger("rag-review")

DEFAULT_CHROMA_DATA_DIR = "/app/chroma_db"
CHROMA_DATA_DIR = os.getenv("RAG_CHROMA_DATA_DIR", DEFAULT_CHROMA_DATA_DIR)
CHROMA_HOST = os.getenv("CHROMA_HOST", "").strip()
CHROMA_PORT = int(os.getenv("CHROMA_PORT", "8000"))
CACHE_TTL_SECONDS = int(os.getenv("RAG_SEARCH_CACHE_TTL_SECONDS", "86400"))

COLLECTION_COMPANY_CONTEXT = "company_context"
COLLECTION_INTERVIEW_HINTS = "interview_hints"
COLLECTION_ES_REVIEW = "es_review"

ALL_COLLECTIONS = (
    COLLECTION_COMPANY_CONTEXT,
    COLLECTION_INTERVIEW_HINTS,
    COLLECTION_ES_REVIEW,
)

DOC_TYPE_TO_COLLECTION = {
    "resume_review": COLLECTION_COMPANY_CONTEXT,
    "company_research": COLLECTION_COMPANY_CONTEXT,
    "interview_hints": COLLECTION_INTERVIEW_HINTS,
    "es_review": COLLECTION_ES_REVIEW,
}

# 新しく作るコレクションの距離関数（SOCAIAGENT-554）。指定しないと Chroma の既定の l2（ユークリッド距離の2乗）になる。
# Chroma はコレクションを作ったあとで距離関数を変えられない。既存のコレクションにこの指定を付けて
# get_or_create_collection を呼んでも、指定は無視されて l2 のまま開く（chromadb 0.6.3 で確認）。
# 既存のコレクションを cosine にするときは scripts/rebuild_collections.py で新しいコレクションへ写して切り替える。
COLLECTION_METADATA: Dict[str, str] = {"hnsw:space": "cosine"}

_chroma_client: Any = None
_chroma_lock = threading.Lock()


def collection_space(collection: Any) -> str:
    """コレクションの距離関数（l2 / cosine / ip）。指定なしで作られたものは Chroma の既定の l2。"""
    metadata = getattr(collection, "metadata", None)
    space = metadata.get("hnsw:space") if isinstance(metadata, dict) else None
    return str(space or "l2")


def to_cosine_distance(distance: float, space: str) -> float:
    """Chroma が返す距離を、距離関数によらない cosine 距離（1 - 類似度）に直す。

    - cosine: そのまま
    - l2: ユークリッド距離の2乗。長さ1の埋め込み（OpenAI の埋め込み・評価のハッシュの埋め込み）なら 2 × cosine 距離
    - ip: 1 - 内積（長さ1なら cosine 距離と同じ）
    距離の値で閾値を決めるとき（学生検索の関連度の下限など）、コレクションの距離関数が違っても同じ意味になるようにする。
    """
    if space == "l2":
        return float(distance) / 2.0
    return float(distance)


def reset_chroma_client_for_tests() -> None:
    """テスト用にシングルトンをクリアする。"""
    global _chroma_client
    with _chroma_lock:
        _chroma_client = None


def _collection_names(client: Any) -> set:
    """Chroma 0.6+ では list_collections が名前文字列のみ返す場合がある。"""
    names: set = set()
    for col in client.list_collections():
        if isinstance(col, str):
            names.add(col)
        else:
            name = getattr(col, "name", "") or ""
            if name:
                names.add(name)
    return names


def get_chroma_client() -> Any:
    """Chroma クライアントを返す。CHROMA_HOST があれば HttpClient。"""
    global _chroma_client
    if _chroma_client is None:
        with _chroma_lock:
            if _chroma_client is None:
                if CHROMA_HOST:
                    logger.info(
                        "chroma mode=http host=%s port=%d", CHROMA_HOST, CHROMA_PORT
                    )
                    _chroma_client = chromadb.HttpClient(host=CHROMA_HOST, port=CHROMA_PORT)
                else:
                    logger.info("chroma mode=persistent path=%s", CHROMA_DATA_DIR)
                    _chroma_client = chromadb.PersistentClient(path=CHROMA_DATA_DIR)
    return _chroma_client


def _sanitize_collection_name(name: str) -> str:
    """chromadb のコレクション名制約に合わせてサニタイズする (3-63文字, 英数字/_/-)。"""
    cleaned = re.sub(r"[^a-zA-Z0-9_-]", "_", name)
    cleaned = re.sub(r"^[^a-zA-Z0-9]+", "", cleaned)
    cleaned = re.sub(r"[^a-zA-Z0-9]+$", "", cleaned)
    if len(cleaned) < 3:
        cleaned = cleaned.ljust(3, "x")
    return cleaned[:63]


def collection_suffix() -> str:
    """コレクションの世代の接尾辞（RAG_COLLECTION_SUFFIX、SOCAIAGENT-658）。空なら接尾辞なし（今までの名前）。

    全件再構築は、新しい世代のコレクションへ作ってから、この値を切り替えて使う
    （scripts/rebuild_collections.py）。再構築の間も旧世代で検索できる。
    """
    return re.sub(r"[^a-zA-Z0-9_-]", "", os.getenv("RAG_COLLECTION_SUFFIX", "").strip())


def physical_collection_name(name: str, suffix: Optional[str] = None) -> str:
    """論理名（company_context など）に世代の接尾辞を付けた、Chroma 上の実際の名前。"""
    suffix = collection_suffix() if suffix is None else suffix
    return _sanitize_collection_name(f"{name}_{suffix}" if suffix else name)


def _company_hash(company_original: Optional[str]) -> str:
    """サニタイズ前の企業名をNFKC正規化してSHA-256ハッシュを返す (#938)。

    `_sanitize_company_name_for_query` は許可文字以外を区切りなしで単純除去するため、
    表記の異なる企業名（例: "H.I.S." と "HIS"）が同一のサニタイズ結果へ収束しうる。
    サニタイズ前の原文をハッシュ化してキャッシュキーへ付与することで、
    表示用の企業名が衝突してもキャッシュキー自体は分岐させる。
    company_original が空/未指定の場合は空文字を返し、従来のキー形式を維持する。
    """
    normalized = unicodedata.normalize("NFKC", (company_original or "").strip())
    if not normalized:
        return ""
    return hashlib.sha256(normalized.encode("utf-8")).hexdigest()


def _company_segment(company: str, company_original: Optional[str] = None) -> str:
    """キャッシュキーの企業セグメント（表示用企業名 [+ ~ハッシュ]）を組み立てる。"""
    company = (company or "unknown").strip() or "unknown"
    company_hash = _company_hash(company_original)
    return f"{company}~{company_hash}" if company_hash else company


def _split_company_segment(segment: str) -> Tuple[str, str]:
    """企業セグメントを (表示用企業名, ハッシュ) に分解する。ハッシュ無しの旧キーは空文字。"""
    if "~" in segment:
        company, company_hash = segment.split("~", 1)
        return company or "unknown", company_hash
    return segment or "unknown", ""


def parse_cache_key(cache_key: str) -> Dict[str, str]:
    """旧キャッシュキーをメタデータに分解する。

    例:
      hints::Acme~ab12cd34ef::エンジニア → interview_hints / company=Acme / company_hash=ab12cd34ef / role=エンジニア
      Acme~ab12cd34ef::es_review → es_review
      Acme::一般職 → company_context（ハッシュ無しの旧形式。company_hash=""）
    """
    key = (cache_key or "").strip()
    if key.startswith("hints::"):
        parts = key.split("::", 2)
        company_segment = parts[1] if len(parts) > 1 else ""
        role = parts[2] if len(parts) > 2 else "general"
        company, company_hash = _split_company_segment(company_segment)
        return {
            "collection": COLLECTION_INTERVIEW_HINTS,
            "doc_type": "interview_hints",
            "company": company or "unknown",
            "company_hash": company_hash,
            "role": role or "general",
            "cache_key": key,
        }

    parts = key.split("::", 1)
    company_segment = parts[0] if parts else "unknown"
    role = parts[1] if len(parts) > 1 else "general"
    company, company_hash = _split_company_segment(company_segment)
    if role == "es_review" or role.startswith("es_review::"):
        # 「企業::es_review::役割」は ES 添削の観点ごとのキー（エンジニア向けなど、#2082）
        es_role = role.split("::", 1)[1] if "::" in role else "general"
        return {
            "collection": COLLECTION_ES_REVIEW,
            "doc_type": "es_review",
            "company": company or "unknown",
            "company_hash": company_hash,
            "role": es_role or "general",
            "cache_key": key,
        }
    # デフォルトは企業調査。履歴書レビューは呼び出し側で doc_type を上書きする。
    return {
        "collection": COLLECTION_COMPANY_CONTEXT,
        "doc_type": "company_research",
        "company": company or "unknown",
        "company_hash": company_hash,
        "role": role or "general",
        "cache_key": key,
    }


def build_cache_key(
    doc_type: str,
    company: str,
    role: str = "general",
    company_original: Optional[str] = None,
) -> str:
    """doc_type / company / role から互換キャッシュキーを組み立てる。

    company_original（サニタイズ前の企業名）を渡すと、そのハッシュを企業セグメントに
    付与し、表記違いの企業名が同一キーに収束する衝突（#938）を防ぐ。
    """
    company_segment = _company_segment(company, company_original)
    role = (role or "general").strip() or "general"
    if doc_type == "interview_hints":
        return f"hints::{company_segment}::{role}"
    if doc_type == "es_review":
        # 役割（観点）を省いたときは今までどおりのキー。エンジニア向けなどは「::es_review::役割」
        return f"{company_segment}::es_review" if role == "general" else f"{company_segment}::es_review::{role}"
    return f"{company_segment}::{role}"


# 取得時刻が未来にずれていてよい幅（ホスト間の時計のずれ）。これを超える未来の日付は壊れているとみなす。
_FETCHED_AT_FUTURE_TOLERANCE_SECONDS = 300


def _is_fresh(fetched_at: Optional[str], ttl_seconds: int = CACHE_TTL_SECONDS) -> bool:
    """キャッシュ文書が TTL 内かを返す。

    fetched_at が読めない・ありえない未来の日付のときは古い扱い（False）にする（SOCAIAGENT-567）。
    新鮮扱いにすると TTL で二度と失効せず、古い企業情報がキャッシュに残り続ける。古い扱いなら
    検索し直して上書きされるので、壊れた日付の文書が自然に入れ替わる。

    fetched_at が無い（取得時刻を記録する前の文書）ときは今までどおり新鮮扱いにする。
    """
    if not fetched_at or ttl_seconds <= 0:
        return True
    try:
        ts = datetime.fromisoformat(str(fetched_at).replace("Z", "+00:00"))
        age = (datetime.now(timezone.utc) - ts.astimezone(timezone.utc)).total_seconds()
    except (ValueError, TypeError, OverflowError):
        logger.warning("cache document has unreadable fetched_at=%r; treating as stale", fetched_at)
        return False
    if age < -_FETCHED_AT_FUTURE_TOLERANCE_SECONDS:
        logger.warning("cache document has future fetched_at=%r; treating as stale", fetched_at)
        return False
    return age <= ttl_seconds


def _doc_ids(cache_key: str, count: int, context_type: Optional[str] = None) -> List[str]:
    """文書IDを作る。context_type を渡すと種類ごとに別IDになり、同じキーでも互いに上書きしない（SOCAIAGENT-740）。"""
    seed = f"{cache_key}::{context_type}" if context_type else cache_key
    digest = hashlib.sha256(seed.encode("utf-8")).hexdigest()[:16]
    return [f"{digest}_{i}" for i in range(count)]


def _company_filter(meta: Dict[str, str], *, role: Optional[str] = None) -> Dict[str, str]:
    """meta（parse_cache_keyの戻り値）から company [+ company_hash] [+ role] のフィルタ辞書を作る。

    company_hash が空（ハッシュ無しの旧キー）の場合は company のみで従来通り絞り込む。
    company_hash がある場合は必ず含めて、表記違いの企業名がwhere句で衝突しないようにする(#938)。
    """
    filters: Dict[str, str] = {"company": meta["company"]}
    if meta.get("company_hash"):
        filters["company_hash"] = meta["company_hash"]
    if role is not None:
        filters["role"] = role
    return filters


def get_cached_documents(
    cache_key: str,
    query_embedding: List[float],
    n_results: int = 5,
    allow_company_fallback: bool = True,
) -> List[str]:
    """企業単位コレクションから類似ドキュメントを取得する。"""
    meta = parse_cache_key(cache_key)
    collection_name = physical_collection_name(meta["collection"])
    try:
        client = get_chroma_client()
        existing = _collection_names(client)
        if collection_name not in existing:
            logger.info(
                "chromadb cache miss key=%s collection=%s reason=collection_not_found",
                cache_key,
                collection_name,
            )
            return []

        collection = client.get_collection(collection_name)
        if collection.count() == 0:
            return []

        docs = _query_with_where(
            collection,
            query_embedding,
            where=_build_where(_company_filter(meta, role=meta["role"])),
            n_results=n_results,
            # allow_company_fallback=Falseの場合、例外時の再試行でも職種条件を
            # 落とさない(会社単独スコープへの意図しないフォールバックを防ぐ)
            fallback_where=(
                _build_where(_company_filter(meta)) if allow_company_fallback else None
            ),
        )
        if docs:
            logger.info(
                "chromadb cache hit key=%s collection=%s mode=company_role docs=%d",
                cache_key,
                collection_name,
                len(docs),
            )
            return docs

        # 職種ミス時は同一企業の任意 role を再利用（#510 / Phase 3 横断）
        if allow_company_fallback:
            docs = _query_with_where(
                collection,
                query_embedding,
                where=_build_where(_company_filter(meta)),
                n_results=n_results,
            )
            if docs:
                logger.info(
                    "chromadb cache hit key=%s collection=%s mode=company_fallback docs=%d",
                    cache_key,
                    collection_name,
                    len(docs),
                )
                return docs

        logger.info("chromadb cache miss key=%s collection=%s", cache_key, collection_name)
        return []
    except Exception as exc:
        logger.exception("chromadb get failed key=%s error=%s", cache_key, exc)
        return []


def _build_where(filters: Dict[str, str]) -> Dict[str, Any]:
    """ChromaDBはフラットな複数キーのwhereを許可しない(1オペレータのみ)ため、
    2キー以上ある場合は$andでラップする。1キー以下ならそのまま返す。"""
    if len(filters) <= 1:
        return dict(filters)
    return {"$and": [{k: v} for k, v in filters.items()]}


def _query_with_where(
    collection: Any,
    query_embedding: List[float],
    where: Dict[str, Any],
    n_results: int,
    fallback_where: Optional[Dict[str, Any]] = None,
) -> List[str]:
    def _run(w: Dict[str, Any]) -> Any:
        return collection.query(
            query_embeddings=[query_embedding],
            n_results=n_results,
            where=w,
            include=["documents", "metadatas"],
        )

    try:
        results = _run(where)
    except Exception:
        # whereフィルタが失敗した場合でも、他社のデータが混入しないよう
        # fallback_where(通常はcompanyのみ)でスコープを維持したまま再試行する。
        # スコープを維持できない場合は、フィルタ無し検索(他社データ混入の
        # リスクがある)は行わずキャッシュミス扱いにする。
        if not fallback_where:
            return []
        try:
            results = _run(fallback_where)
        except Exception:
            return []

    documents: List[str] = results.get("documents", [[]])[0] or []
    metadatas: List[Dict[str, Any]] = results.get("metadatas", [[]])[0] or []
    fresh_docs: List[str] = []
    for doc, md in zip(documents, metadatas):
        if not doc:
            continue
        fetched_at = (md or {}).get("fetched_at")
        if _is_fresh(fetched_at):
            fresh_docs.append(doc)
    return fresh_docs


def set_cached_documents(
    cache_key: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    doc_type: Optional[str] = None,
    context_type: Optional[str] = None,
) -> None:
    """ドキュメントを固定コレクションへ upsert する。

    context_type（jobs / persona / brief など）を渡すと、同じキャッシュキーでも種類ごとに別文書として残る。
    """
    if not docs or not embeddings or len(docs) != len(embeddings):
        return
    meta = parse_cache_key(cache_key)
    if doc_type:
        meta["doc_type"] = doc_type
        mapped = DOC_TYPE_TO_COLLECTION.get(doc_type)
        if mapped:
            meta["collection"] = mapped
    collection_name = physical_collection_name(meta["collection"])
    fetched_at = datetime.now(timezone.utc).isoformat()
    try:
        client = get_chroma_client()
        collection = client.get_or_create_collection(collection_name, metadata=dict(COLLECTION_METADATA))
        ids = _doc_ids(cache_key, len(docs), context_type)
        metadata = {
            "company": meta["company"],
            "company_hash": meta.get("company_hash", ""),
            "role": meta["role"],
            "doc_type": meta["doc_type"],
            "source": source,
            "fetched_at": fetched_at,
            "cache_key": meta["cache_key"],
        }
        if context_type:
            metadata["context_type"] = context_type
        metadatas = [dict(metadata) for _ in docs]
        collection.upsert(
            ids=ids,
            documents=docs,
            embeddings=embeddings,
            metadatas=metadatas,
        )
        logger.info(
            "chromadb upsert key=%s collection=%s docs=%d source=%s doc_type=%s",
            cache_key,
            collection_name,
            len(docs),
            source,
            meta["doc_type"],
        )
    except Exception as exc:
        logger.exception("chromadb set failed key=%s error=%s", cache_key, exc)


def upsert_by_doc_type(
    company: str,
    role: str,
    doc_type: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    company_original: Optional[str] = None,
    context_type: Optional[str] = None,
) -> str:
    """company / role / doc_type で統一書き込みし、使用したキャッシュキーを返す。"""
    cache_key = build_cache_key(doc_type, company, role, company_original=company_original)
    set_cached_documents(
        cache_key, docs, embeddings, source=source, doc_type=doc_type, context_type=context_type
    )
    return cache_key


def delete_company_documents(
    company: str,
    doc_type: Optional[str] = None,
    company_original: Optional[str] = None,
) -> Dict[str, Any]:
    """企業に紐づくベクトルを削除する。doc_type 指定時はその用途のみ。

    company_original を渡すと保存時と同じ company_hash で絞り、
    サニタイズ後の表示名が衝突する別企業の文書を消さない。
    """
    company = (company or "").strip()
    if not company:
        return {"deleted": 0, "collections": {}}

    collections = ALL_COLLECTIONS
    if doc_type:
        mapped = DOC_TYPE_TO_COLLECTION.get(doc_type)
        collections = (mapped,) if mapped else ()

    client = get_chroma_client()
    existing = _collection_names(client)
    deleted_total = 0
    per_collection: Dict[str, int] = {}
    where = _build_where(
        _company_filter({"company": company, "company_hash": _company_hash(company_original)})
    )

    for name in collections:
        physical = physical_collection_name(name)
        if physical not in existing:
            per_collection[name] = 0
            continue
        collection = client.get_collection(physical)
        try:
            before = collection.count()
            try:
                collection.delete(where=where)
            except Exception:
                got = collection.get(where=where, include=[])
                ids = got.get("ids") or []
                if ids:
                    collection.delete(ids=ids)
            after = collection.count()
            removed = max(0, before - after)
        except Exception as exc:
            logger.warning("chromadb delete failed collection=%s company=%s err=%s", name, company, exc)
            removed = 0
        per_collection[name] = removed
        deleted_total += removed

    return {"deleted": deleted_total, "collections": per_collection}


class ReplaceDocumentsError(RuntimeError):
    """書いた文書を確かめられなかった（旧データは消していない）。"""


def replace_documents(
    cache_key: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    doc_type: Optional[str] = None,
) -> Dict[str, Any]:
    """企業の文書を「新しく書く → 書けたことを確かめる → 不要な旧文書を消す」の順で置き換える（SOCAIAGENT-658）。

    以前の再埋め込みは「削除 → 再取得」の順で、再取得が例外・空だと企業データが空のまま残った。
    ここでは新しい文書が全部読めることを確かめるまで、旧文書を消さない。失敗したら例外を投げ、
    旧文書はそのまま残る（set_cached_documents のように例外を握りつぶさない）。

    消すのは、同じコレクションにある同じ企業（company と company_hash で絞る）の文書のうち、
    今回書いた id 以外のもの。役割（role）や用途の違う旧文書もここで消すので、以前の
    「企業の文書を全部消してから書く」と同じ結果になる。ただし消すのは書けた後だけ。
    戻り値: {"collection": 論理名, "replaced": 書いた件数, "deleted": 消した件数}
    """
    if not docs or not embeddings or len(docs) != len(embeddings):
        raise ValueError("docs と embeddings は同じ件数で、空でないこと")
    meta = parse_cache_key(cache_key)
    logical = DOC_TYPE_TO_COLLECTION.get(doc_type or "", meta["collection"])
    meta["doc_type"] = doc_type or meta["doc_type"]
    client = get_chroma_client()
    collection = client.get_or_create_collection(physical_collection_name(logical), metadata=dict(COLLECTION_METADATA))
    ids = _doc_ids(cache_key, len(docs))
    fetched_at = datetime.now(timezone.utc).isoformat()
    collection.upsert(
        ids=ids,
        documents=docs,
        embeddings=embeddings,
        metadatas=[
            {
                "company": meta["company"],
                "company_hash": meta.get("company_hash", ""),
                "role": meta["role"],
                "doc_type": meta["doc_type"],
                "source": source,
                "fetched_at": fetched_at,
                "cache_key": meta["cache_key"],
            }
            for _ in docs
        ],
    )
    written = collection.get(ids=ids, include=[]).get("ids") or []
    if len(set(written)) != len(ids):
        raise ReplaceDocumentsError(
            f"written documents not found collection={logical} expected={len(ids)} found={len(written)}"
        )
    where = _build_where(_company_filter({"company": meta["company"], "company_hash": meta.get("company_hash", "")}))
    existing = collection.get(where=where, include=[]).get("ids") or []
    stale = [doc_id for doc_id in existing if doc_id not in set(ids)]
    if stale:
        collection.delete(ids=stale)
    logger.info(
        "chromadb replace key=%s collection=%s replaced=%d deleted=%d",
        cache_key, logical, len(ids), len(stale),
    )
    return {"collection": logical, "replaced": len(ids), "deleted": len(stale)}


def get_index_status(
    company: Optional[str] = None,
    company_original: Optional[str] = None,
) -> Dict[str, Any]:
    """インデックス状況（コレクション件数・任意で企業フィルタ概要）を返す。"""
    client = get_chroma_client()
    existing = _collection_names(client)
    collections_out: List[Dict[str, Any]] = []

    for name in ALL_COLLECTIONS:
        physical = physical_collection_name(name)
        info: Dict[str, Any] = {"name": name, "exists": physical in existing, "count": 0}
        if physical not in existing:
            collections_out.append(info)
            continue
        collection = client.get_collection(physical)
        info["count"] = collection.count()
        if company:
            where = _build_where(
                _company_filter({"company": company, "company_hash": _company_hash(company_original)})
            )
            try:
                try:
                    got = collection.get(
                        where=where,
                        include=["metadatas"],
                        limit=20,
                    )
                except TypeError:
                    got = collection.get(
                        where=where,
                        include=["metadatas"],
                    )
                metas = (got.get("metadatas") or [])[:20]
                info["company_count"] = len(metas)
                sources = sorted({
                    str((m or {}).get("source") or "")
                    for m in metas
                    if (m or {}).get("source")
                })
                doc_types = sorted({
                    str((m or {}).get("doc_type") or "")
                    for m in metas
                    if (m or {}).get("doc_type")
                })
                fetched = [
                    str((m or {}).get("fetched_at") or "")
                    for m in metas
                    if (m or {}).get("fetched_at")
                ]
                info["sources"] = sources
                info["doc_types"] = doc_types
                info["latest_fetched_at"] = max(fetched) if fetched else None
            except Exception as exc:
                logger.warning("chromadb status filter failed collection=%s err=%s", name, exc)
                info["company_count"] = None
                info["error"] = str(exc)
        collections_out.append(info)

    return {
        "backend": describe_backend(),
        "host": CHROMA_HOST or None,
        "port": CHROMA_PORT if CHROMA_HOST else None,
        "company": company,
        "collections": collections_out,
        "total_documents": sum(int(c.get("count") or 0) for c in collections_out),
    }


def ping_chroma() -> Tuple[bool, str]:
    """Chroma 接続確認。"""
    try:
        client = get_chroma_client()
        client.list_collections()
        return True, describe_backend()
    except Exception as exc:
        return False, str(exc)


def describe_backend() -> str:
    if CHROMA_HOST:
        return f"chromadb http://{CHROMA_HOST}:{CHROMA_PORT}"
    return f"chromadb persistent:{CHROMA_DATA_DIR}"
