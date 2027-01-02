"""ベクトルストア（Chroma）クライアントと企業単位コレクション操作。

#573: 本番では CHROMA_HOST 経由の HttpClient、未設定時は PersistentClient にフォールバックする。
SOCAIAGENT-1105: 本番の依存は chromadb-client なので、フォールバックは requirements-dev.txt の環境だけで使える。
"""
from __future__ import annotations

import hashlib
import logging
import math
import os
import re
import threading
import unicodedata
import uuid
from datetime import datetime, timezone
from typing import Any, Callable, Dict, List, Optional, Sequence, Tuple

import chromadb
import httpx
import numpy as np
import sentry_sdk

from services import settings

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
# 文書の書き込み（set_cached_documents / replace_documents の upsert）と、backfill の
# 「読み直し → fetched_at_ts の update」を同じプロセスの中で重ねないためのロック（SOCAIAGENT-659）。
# backfill が読んだあとに新しい本文が書かれ、そこへ古い時刻を上書きしないようにする。
_write_lock = threading.RLock()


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


def require_backend() -> None:
    """クライアント専用の chromadb-client で CHROMA_HOST が無ければ、理由を示して失敗させる（SOCAIAGENT-1105）。"""
    if not CHROMA_HOST and getattr(chromadb, "is_thin_client", False):
        raise RuntimeError(
            "CHROMA_HOST が未設定です。この環境の chromadb-client は PersistentClient にフォールバックできません。"
            "CHROMA_HOST を設定するか、requirements-dev.txt の環境を使ってください。"
        )


def get_chroma_client() -> Any:
    """Chroma クライアントを返す。CHROMA_HOST があれば HttpClient。"""
    global _chroma_client
    if _chroma_client is None:
        with _chroma_lock:
            if _chroma_client is None:
                # クライアント側の利用統計(posthog)を送らない。サーバー(Chroma)側は ANONYMIZED_TELEMETRY=FALSE で
                # 止めてあるが、クライアントは既定で送る（版の不一致による ERROR ログは constraints.txt の posthog<6 で解消）。
                # Settings は import 時に作らない（Python 3.14 の pydantic.v1 互換層で壊れるため。tests/conftest.py 参照）
                from chromadb.config import Settings

                client_settings = Settings(anonymized_telemetry=False)
                if CHROMA_HOST:
                    logger.info(
                        "chroma mode=http host=%s port=%d", CHROMA_HOST, CHROMA_PORT
                    )
                    _chroma_client = chromadb.HttpClient(
                        host=CHROMA_HOST, port=CHROMA_PORT, settings=client_settings
                    )
                    _apply_http_timeout(_chroma_client)
                else:
                    require_backend()
                    logger.info("chroma mode=persistent path=%s", CHROMA_DATA_DIR)
                    _chroma_client = chromadb.PersistentClient(
                        path=CHROMA_DATA_DIR, settings=client_settings
                    )
    return _chroma_client


DEFAULT_CHROMA_HTTP_TIMEOUT_SECONDS = 30.0
DEFAULT_CHROMA_HTTP_CONNECT_TIMEOUT_SECONDS = 5.0


def _apply_http_timeout(client: Any) -> None:
    """HttpClient の内部の httpx セッションにタイムアウトを付ける（SOCAIAGENT-1075）。

    chromadb 0.6 は httpx.Client(timeout=None) で応答を無期限に待つ。_write_lock などを持ったまま
    Chroma が無応答になると、そのプロセスの書き込みが全て止まるため。タイムアウトは httpx の例外として
    呼び出し元の失敗経路（SOCAIAGENT-1071 で 503）へ出る。
    private 属性（_server._session）に依存するので、chromadb の版は constraints.txt で固定し、
    tests/test_chroma_http_timeout.py で内部構造を確かめている。見つからなければ ERROR を出して続ける。
    """
    read = settings.env_positive_float("CHROMA_HTTP_TIMEOUT_SECONDS", DEFAULT_CHROMA_HTTP_TIMEOUT_SECONDS)
    connect = settings.env_positive_float(
        "CHROMA_HTTP_CONNECT_TIMEOUT_SECONDS", DEFAULT_CHROMA_HTTP_CONNECT_TIMEOUT_SECONDS
    )
    session = getattr(getattr(client, "_server", None), "_session", None)
    if not isinstance(session, httpx.Client):
        logger.error("chroma http timeout not applied: internal httpx session not found")
        return
    session.timeout = httpx.Timeout(read, connect=connect)
    logger.info("chroma http timeout read=%ss connect=%ss", read, connect)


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


def _parse_fetched_at(value: Any) -> Optional[datetime]:
    """fetched_at（ISO 8601）を UTC の datetime にする。読めなければ None。

    タイムゾーンの無い日時は UTC とみなす（書き込みは常に UTC で、コンテナも UTC）。
    TTL の判定（_is_fresh）と backfill の両方がこれを使い、扱いを食い違わせない。
    """
    if not value:
        return None
    try:
        ts = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
        if ts.tzinfo is None:
            ts = ts.replace(tzinfo=timezone.utc)
        return ts.astimezone(timezone.utc)
    except (ValueError, TypeError, OverflowError, OSError):
        return None


def _now_ts() -> int:
    """今の UNIX 秒（整数）。テストで時刻を固定できるよう1か所にする。"""
    return int(datetime.now(timezone.utc).timestamp())


def _ttl_window(now_ts: int, ttl_seconds: int) -> Tuple[int, int]:
    """TTL 内とみなす fetched_at_ts の範囲（両端を含む）。

    下限は「今 - TTL」、上限は時計のずれの許容ぶんだけ未来（これを超える未来は壊れた文書）。
    検索の where（_with_ttl）と、検索で取れた文書の後段の確認（_doc_is_fresh）の両方がこれを使う。
    """
    return now_ts - ttl_seconds, now_ts + _FETCHED_AT_FUTURE_TOLERANCE_SECONDS


def _has_numeric_ts(meta: Dict[str, Any]) -> bool:
    value = meta.get("fetched_at_ts")
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def fetched_at_to_ts(fetched_at: Any, now: Optional[datetime] = None) -> Optional[int]:
    """fetched_at を UNIX 秒にする。読めない・ありえない未来のときは None（補わない）。"""
    ts = _parse_fetched_at(fetched_at)
    if ts is None:
        return None
    now = now or datetime.now(timezone.utc)
    if ts.timestamp() - now.timestamp() > _FETCHED_AT_FUTURE_TOLERANCE_SECONDS:
        return None
    return int(ts.timestamp())


def _is_fresh(fetched_at: Optional[str], ttl_seconds: int = CACHE_TTL_SECONDS) -> bool:
    """キャッシュ文書が TTL 内かを、fetched_at（ISO 8601）で返す。

    fetched_at が読めない・ありえない未来の日付のときは古い扱い（False）にする（SOCAIAGENT-567）。
    新鮮扱いにすると TTL で二度と失効せず、古い企業情報がキャッシュに残り続ける。

    fetched_at が無い（取得時刻を記録する前の文書）ときは新鮮扱いにする。ただしこれは
    検索で取れた文書の後段の確認で、検索そのものは _with_ttl が fetched_at_ts で絞るので、
    fetched_at_ts を持たない文書は検索に当たらず古い扱いになる（SOCAIAGENT-659 の U1）。
    fetched_at_ts を持つ文書は、後段でも fetched_at_ts を where と同じ範囲で確かめる（_doc_is_fresh）。
    ここが効くのは、RAG_TTL_WHERE=0 で where を切ったときの、fetched_at_ts を持たない文書だけ。
    """
    if not fetched_at or ttl_seconds <= 0:
        return True
    ts = _parse_fetched_at(fetched_at)
    if ts is None:
        logger.warning("cache document has unreadable fetched_at=%r; treating as stale", fetched_at)
        return False
    age = (datetime.now(timezone.utc) - ts).total_seconds()
    if age < -_FETCHED_AT_FUTURE_TOLERANCE_SECONDS:
        logger.warning("cache document has future fetched_at=%r; treating as stale", fetched_at)
        return False
    return age <= ttl_seconds


def _doc_is_fresh(meta: Dict[str, Any], ttl_seconds: int = CACHE_TTL_SECONDS) -> bool:
    """検索で取れた文書の後段の確認。fetched_at_ts があれば where と同じ整数の範囲で判定する
    （fetched_at の小数を含む秒数で判定すると、TTL ちょうどの境界で where と1秒未満ずれる）。"""
    if ttl_seconds <= 0:
        return True
    if _has_numeric_ts(meta):
        low, high = _ttl_window(_now_ts(), ttl_seconds)
        return low <= meta["fetched_at_ts"] <= high
    return _is_fresh(meta.get("fetched_at"), ttl_seconds)


def _doc_ids(cache_key: str, count: int, doc_type: str = "", context_type: Optional[str] = None) -> List[str]:
    """文書の ID。cache_key と用途（doc_type）と種類（context_type）から作る。

    resume_review と company_research は、職種が同じなら cache_key も同じで、同じコレクションに並ぶ。
    以前は cache_key だけから ID を作っていたので、片方を書くともう片方の同じ番号のチャンクを上書きし、
    別の用途の断片が残っていた。doc_type を含めて、用途ごとに別の文書にする（SOCAIAGENT-659）。
    context_type（jobs / persona / brief など）を渡すと、同じ用途の中でも種類ごとに別の文書になる（SOCAIAGENT-740）。
    doc_type を含めない旧 ID の文書は、次の書き込みの余りの掃除・再取得の削除で消える。
    """
    seed = f"{doc_type}\x00{cache_key}"
    if context_type:
        seed += f"::{context_type}"
    digest = hashlib.sha256(seed.encode("utf-8")).hexdigest()[:16]
    return [f"{digest}_{i}" for i in range(count)]


# 検索で何倍の chunk を取るか（SOCAIAGENT-660）。同じ文書の chunk は1件にまとめるので、
# n_results 件の文書を揃えるには余分に取る必要がある。上限の本文（2万字）は百件弱の chunk になる。
CHUNK_FETCH_FACTOR = 40


def _chunk_metadata(
    ids: List[str],
    groups: Optional[Sequence[Tuple[str, int]]],
    docs: Optional[Sequence[str]] = None,
) -> List[Dict[str, Any]]:
    """chunk ごとのメタデータ。groups は元の文書ごとの (全文, chunk の数)、docs は chunk の本文。

    parent_id は文書の先頭の chunk の ID で、全文（parent_text）はその先頭の chunk にだけ持たせる。
    chunk が1件で本文が全文と同じ文書は、本文がそのまま全文なので持たせない。分割で前後の空白や改行が
    落ちて全文と違うときは、1件でも全文を持たせる（返す全文を分割の前と変えないため）。
    chunk_index / chunk_count は文書ごとの番号と件数。write_id は1回の書き込みで同じ値にし、
    親と子が同じ書き込みのものかを検索で確かめる（別のプロセスの同時の書き込みで混ざらないように）。
    Chroma の upsert はメタデータを項目ごとにマージするので、前の書き込みの全文が残らないよう
    すべての chunk に必ず parent_id と parent_text を書く。
    """
    if not groups or sum(count for _, count in groups) != len(ids):
        if groups:
            logger.warning(
                "chunk groups do not match the chunks; written as unsplit groups=%d chunks=%d",
                sum(count for _, count in groups), len(ids),
            )
        groups = [("", 1)] * len(ids)
    write_id = uuid.uuid4().hex
    out: List[Dict[str, Any]] = []
    for original, count in groups:
        start = len(out)
        for offset in range(count):
            parent_text = ""
            if offset == 0 and original and (count > 1 or (docs is not None and docs[start] != original)):
                parent_text = original
            out.append({
                "chunk_index": offset,
                "chunk_count": count,
                "parent_id": ids[start],
                "parent_text": parent_text,
                "write_id": write_id,
            })
    return out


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


def _count_cache_lookup(collection: str, result: str) -> None:
    """企業情報キャッシュの当たり外れを Sentry のメトリクスへ送る。Sentry 未初期化なら何もしない。

    外れが多いと毎回 Web 検索と LLM に回り、費用と待ち時間が増える。ログだけでは率を追えない。
    属性に会社名や cache_key は入れない（論理コレクション名と結果だけ）。
    """
    sentry_sdk.metrics.count(
        "rag.cache_lookup", 1, attributes={"collection": collection, "result": result}
    )


def get_cached_documents(
    cache_key: str,
    query_embedding: List[float],
    n_results: int = 5,
    allow_company_fallback: bool = True,
    raise_on_error: bool = False,
) -> List[str]:
    """企業単位コレクションから類似ドキュメントを取得する。

    raise_on_error=True なら、取得の失敗を空（キャッシュミス）にせず送出する。「無い」と「確認できない」を
    区別したい呼び出し元（warm_sibling_collections の既存確認。PR#3403）だけが使う。既定は今までどおり空。
    """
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
            _count_cache_lookup(meta["collection"], "miss")
            return []

        collection = client.get_collection(collection_name)
        if collection.count() == 0:
            _count_cache_lookup(meta["collection"], "miss")
            return []

        fell_back: List[bool] = []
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
            on_fallback=lambda: fell_back.append(True),
            raise_on_error=raise_on_error,
        )
        if docs:
            logger.info(
                "chromadb cache hit key=%s collection=%s mode=company_role docs=%d",
                cache_key,
                collection_name,
                len(docs),
            )
            _count_cache_lookup(meta["collection"], "hit_company" if fell_back else "hit_role")
            return docs

        # 職種ミス時は同一企業の任意 role を再利用（#510 / Phase 3 横断）
        if allow_company_fallback:
            docs = _query_with_where(
                collection,
                query_embedding,
                where=_build_where(_company_filter(meta)),
                n_results=n_results,
                raise_on_error=raise_on_error,
            )
            if docs:
                logger.info(
                    "chromadb cache hit key=%s collection=%s mode=company_fallback docs=%d",
                    cache_key,
                    collection_name,
                    len(docs),
                )
                _count_cache_lookup(meta["collection"], "hit_company")
                return docs

        logger.info("chromadb cache miss key=%s collection=%s", cache_key, collection_name)
        _count_cache_lookup(meta["collection"], "miss")
        return []
    except Exception as exc:
        logger.exception("chromadb get failed key=%s error=%s", cache_key, exc)
        _count_cache_lookup(meta["collection"], "error")
        if raise_on_error:
            raise
        return []


def _build_where(filters: Dict[str, str]) -> Dict[str, Any]:
    """ChromaDBはフラットな複数キーのwhereを許可しない(1オペレータのみ)ため、
    2キー以上ある場合は$andでラップする。1キー以下ならそのまま返す。"""
    if len(filters) <= 1:
        return dict(filters)
    return {"$and": [{k: v} for k, v in filters.items()]}


def ttl_where_enabled() -> bool:
    """RAG_TTL_WHERE=0 なら TTL を where で絞らない（後段の _is_fresh だけにする。切り戻し用）。"""
    return os.getenv("RAG_TTL_WHERE", "1").strip().lower() not in ("0", "false", "off")


def _with_ttl(where: Dict[str, Any], ttl_seconds: int = CACHE_TTL_SECONDS) -> Dict[str, Any]:
    """where に「取得時刻（fetched_at_ts）が TTL 内」の条件を足す（SOCAIAGENT-659）。

    以前は n_results 件を取ってから期限切れを捨てていたので、期限切れの文書が類似度の上位を占めると、
    有効な文書があっても返らなかった。検索の条件で絞れば、有効な文書が n_results 件まで返る。
    fetched_at_ts（数値）が無い文書は条件に当たらず、古い扱いになる（既存の文書は rag-review の
    起動時の backfill（backfill_fetched_at_ts）が補う）。
    """
    if ttl_seconds <= 0 or not ttl_where_enabled():
        return where
    low, high = _ttl_window(_now_ts(), ttl_seconds)
    # 時計のずれを超える未来の取得時刻も壊れた文書として外す。
    # Chroma は1つの条件に演算子を1つしか持てないので、下限と上限を別の条件にする
    ttl_clauses = [
        {"fetched_at_ts": {"$gte": low}},
        {"fetched_at_ts": {"$lte": high}},
    ]
    if not where:
        return {"$and": ttl_clauses}
    if "$and" in where:
        return {"$and": [*where["$and"], *ttl_clauses]}
    return {"$and": [where, *ttl_clauses]}


# 全件を読んで距離を自分で計算する上限（SOCAIAGENT-660）。企業ごとの chunk は多くて百件前後なので、
# 通常は上限に届かない。届いたときは HNSW の検索に任せる
SCAN_LIMIT = 2000

# (chunk の本文, メタデータ, cosine 距離, ID)。近い順に並べる
Candidate = Tuple[str, Dict[str, Any], Optional[float], Optional[str]]


def _scan_candidates(
    collection: Any, query_embedding: List[float], where: Dict[str, Any]
) -> Optional[List[Candidate]]:
    """条件に合う chunk をすべて読み、cosine 距離を自分で計算して近い順に返す。

    HNSW の検索（collection.query）は、文書を書き直したあとに「k に対して返せる件数が足りない」と
    失敗することがある（書き直したあとに起きることが報告されている）。
    失敗するとキャッシュミスになり、その企業は書き直されるまで文脈なしで回答される。
    全件を読んで計算すれば、この失敗が起きない。読めないとき・上限に届いたときは None（HNSW の検索に任せる）。
    """
    try:
        got = collection.get(
            where=_with_ttl(where), include=["embeddings", "documents", "metadatas"], limit=SCAN_LIMIT
        )
        ids, docs, metas, embeddings = got.get("ids"), got.get("documents"), got.get("metadatas"), got.get("embeddings")
    except Exception as exc:
        logger.info("chromadb scan failed; falling back to vector query where_keys=%s error=%s", _where_keys(where), type(exc).__name__)
        return None
    if not isinstance(ids, list) or len(ids) >= SCAN_LIMIT or docs is None or metas is None:
        return None
    if not ids:
        return []
    if embeddings is None or len(embeddings) != len(ids) or len(docs) != len(ids) or len(metas) != len(ids):
        return None
    try:
        matrix = np.asarray(embeddings, dtype=float)
        query = np.asarray(query_embedding, dtype=float)
        if matrix.ndim != 2 or query.ndim != 1 or matrix.shape[1] != query.shape[0]:
            return None
        norms = np.linalg.norm(matrix, axis=1) * np.linalg.norm(query)
        with np.errstate(divide="ignore", invalid="ignore"):
            distances = np.where(norms > 0, 1.0 - (matrix @ query) / norms, np.nan)
    except (ValueError, TypeError):
        return None
    # 距離を計算できない行（長さ0の埋め込みなど）は最後に回し、距離なしとして扱う
    order = np.argsort(np.where(np.isfinite(distances), distances, np.inf), kind="stable")
    return [
        (docs[i], metas[i] or {}, float(distances[i]) if np.isfinite(distances[i]) else None, ids[i])
        for i in order
    ]


def _vector_candidates(
    collection: Any,
    query_embedding: List[float],
    where: Dict[str, Any],
    n_results: int,
    fallback_where: Optional[Dict[str, Any]],
    on_fallback: Optional[Callable[[], None]] = None,
    raise_on_error: bool = False,
) -> Optional[List[Candidate]]:
    """HNSW の検索（collection.query）で近い chunk を取る。失敗したら None（キャッシュミス）。"""
    space = collection_space(collection)

    def _run(w: Dict[str, Any]) -> Any:
        # 距離は閾値が無効でも取り、ログに残す（閾値を決める材料にする。SOCAIAGENT-660）
        return collection.query(
            query_embeddings=[query_embedding],
            n_results=n_results * CHUNK_FETCH_FACTOR,
            where=_with_ttl(w),
            include=["documents", "metadatas", "distances"],
        )

    try:
        results = _run(where)
    except Exception as first_exc:
        # whereフィルタが失敗した場合でも、他社のデータが混入しないよう
        # fallback_where(通常はcompanyのみ)でスコープを維持したまま再試行する。
        # スコープを維持できない場合は、フィルタ無し検索(他社データ混入の
        # リスクがある)は行わずキャッシュミス扱いにする。
        # 以前は失敗を黙って握りつぶしていたので、キャッシュミスの原因が追えなかった（SOCAIAGENT-659）。
        if not fallback_where:
            logger.warning(
                "chromadb query failed; treated as cache miss where_keys=%s error=%s", _where_keys(where), first_exc
            )
            if raise_on_error:
                raise
            return None
        try:
            results = _run(fallback_where)
        except Exception as exc:
            logger.warning(
                "chromadb query failed twice; treated as cache miss where_keys=%s fallback_keys=%s error=%s",
                _where_keys(where), _where_keys(fallback_where), exc,
            )
            if raise_on_error:
                raise
            return None
        logger.info(
            "chromadb query failed; retried with fallback where_keys=%s fallback_keys=%s error=%s",
            _where_keys(where), _where_keys(fallback_where), first_exc,
        )
        if on_fallback:
            on_fallback()

    documents: List[str] = results.get("documents", [[]])[0] or []
    metadatas: List[Dict[str, Any]] = results.get("metadatas", [[]])[0] or []
    distances: List[Optional[float]] = list((results.get("distances") or [[]])[0] or [])
    distances += [None] * (len(documents) - len(distances))
    ids: List[Optional[str]] = list((results.get("ids") or [[]])[0] or [])
    ids += [None] * (len(documents) - len(ids))
    return [
        (doc, md or {}, None if distance is None else to_cosine_distance(distance, space), doc_id)
        for doc, md, distance, doc_id in zip(documents, metadatas, distances, ids)
    ]


def _stale_chunks_removed(candidates: List[Candidate]) -> List[Candidate]:
    """親（先頭の chunk）が候補の中にあり、書き込みが食い違う chunk を外す。

    書き直したあとに掃除（_delete_stale_chunks）が失敗すると、前の書き込みの chunk が残る。
    それが新しい chunk より近いと文書の枠を取り、あとで捨てられて何も返らなくなるので、
    枠を取る前に外す。親が候補にないとき（取り切れていない・期限切れ）は _full_texts で確かめる。
    """
    owners: Dict[str, Tuple[Any, Any]] = {}
    for _, md, _, doc_id in candidates:
        if doc_id is not None and md.get("parent_id") == doc_id:
            owners[doc_id] = (md.get("write_id"), md.get("cache_key"))
    kept: List[Candidate] = []
    for candidate in candidates:
        md = candidate[1]
        owner = owners.get(md.get("parent_id") or "")
        if owner is not None and owner != (md.get("write_id"), md.get("cache_key")):
            continue
        kept.append(candidate)
    return kept


def _select_hits(
    candidates: List[Candidate], n_results: int, max_distance: Optional[float]
) -> List[Tuple[str, Dict[str, Any]]]:
    """近い順の chunk から、返す文書を選ぶ: TTL・距離の閾値・文書ごとに1件。Chroma には触らない。"""
    usable = _stale_chunks_removed(candidates)
    # 当たった順に、文書（親の ID と書き込み）ごとに1件だけ残す: (chunk の本文, メタデータ)
    hits: List[Tuple[str, Dict[str, Any]]] = []
    seen: set = set()
    cosines: List[float] = []
    too_far = 0
    # 閾値を超えた chunk の中で、いちばん近い（先に並ぶ）もの。全件が閾値を超えたときの代わりに使う
    nearest: Optional[Tuple[str, Dict[str, Any]]] = None
    for index, (doc, md, cosine, doc_id) in enumerate(usable):
        if not doc or not _doc_is_fresh(md):
            continue
        if cosine is not None:
            cosines.append(cosine)
        # 距離の閾値（SOCAIAGENT-660）。距離関数によらず cosine 距離に直して比べる。
        # 距離が返らないときは、関連の薄い文書を返さないよう外す
        if max_distance is not None and (cosine is None or cosine > max_distance):
            too_far += 1
            if nearest is None and cosine is not None:
                nearest = (doc, dict(md, _id=doc_id))
            continue
        # 前の書き込みの chunk は親が違うので、同じ文書でも別の枠にして新しい chunk の邪魔をさせない
        parent = (md.get("parent_id") or doc_id or index, md.get("write_id"))
        if parent in seen or len(hits) >= n_results:
            continue
        seen.add(parent)
        hits.append((doc, dict(md, _id=doc_id)))
    if cosines:
        logger.info(
            "chromadb query distances min=%.3f max=%.3f chunks=%d", min(cosines), max(cosines), len(cosines)
        )
    if too_far:
        logger.info(
            "chromadb dropped chunks beyond max distance dropped=%d documents=%d max_distance=%s",
            too_far, len(hits), max_distance,
        )
        if not hits and nearest is not None:
            # 閾値は返す文書を選ぶためだけに使い、キャッシュがあるかの判定には使わない。
            # 質問が固定文のときに全件が閾値を超えると、キャッシュがあるのに毎回 Web 検索へ進んでしまう。
            # TTL 内の文書があるので、いちばん近い1件を返す
            logger.warning(
                "chromadb all chunks beyond max distance; returning nearest document max_distance=%s", max_distance
            )
            hits.append(nearest)
    return hits


def _query_with_where(
    collection: Any,
    query_embedding: List[float],
    where: Dict[str, Any],
    n_results: int,
    fallback_where: Optional[Dict[str, Any]] = None,
    on_fallback: Optional[Callable[[], None]] = None,
    raise_on_error: bool = False,
) -> List[str]:
    # 全件を読んで計算する。読めないときだけ HNSW の検索を使う
    # on_fallback は fallback_where で再試行したときに呼ぶ（キャッシュの集計で職種一致と区別するため）
    candidates = _scan_candidates(collection, query_embedding, where)
    if candidates is None:
        candidates = _vector_candidates(
            collection, query_embedding, where, n_results, fallback_where,
            on_fallback=on_fallback, raise_on_error=raise_on_error,
        )
        if candidates is None:
            return []
    return _full_texts(
        collection, _select_hits(candidates, n_results, max_cosine_distance()), raise_on_error=raise_on_error
    )


def _own_full_text(doc: str, md: Dict[str, Any]) -> Optional[str]:
    """chunk 自身が持つ全文。chunk の本文がその一部でなければ使わない。

    chunk は全文の一部なので、含まれていないなら前の版のコードが同じ ID を書き直したあとに残った古い全文
    （Chroma の upsert はメタデータを項目ごとにマージする）。返すと古い本文が TTL の間残るので使わない。
    """
    parent_text = md.get("parent_text")
    if isinstance(parent_text, str) and parent_text and doc in parent_text:
        return parent_text
    return None


def _needs_parent(doc: str, md: Dict[str, Any]) -> bool:
    """先頭以外の chunk は、全文を先頭の chunk（parent_id）から引く。"""
    parent_id = md.get("parent_id")
    # _id が無い（id が返らない）ときは、自分が親かどうか分からないので本文をそのまま使う
    return bool(parent_id) and md.get("_id") is not None and parent_id != md["_id"] and _own_full_text(doc, md) is None


def _full_texts(
    collection: Any, hits: List[Tuple[str, Dict[str, Any]]], raise_on_error: bool = False
) -> List[str]:
    """当たった chunk を、元の文書の全文に置き換える（SOCAIAGENT-660）。

    全文は文書の先頭の chunk が持つ。分割していない文書と、分割する前に書いた文書は本文をそのまま返す。
    親（先頭の chunk）を引けないときは、断片を返さずキャッシュミスとして扱う。
    """
    missing = [
        md["parent_id"] for doc, md in hits
        if _needs_parent(doc, md)
    ]
    parents: Dict[str, Dict[str, Any]] = {}
    if missing:
        try:
            got = collection.get(ids=missing, include=["metadatas"])
            parents = {
                doc_id: dict(md or {})
                for doc_id, md in zip(got.get("ids") or [], got.get("metadatas") or [])
            }
        except Exception as exc:
            # 全文が分からないまま chunk の断片を返すと、文脈が欠けた回答の元になる
            logger.warning("chromadb parent lookup failed; treated as cache miss error=%s", type(exc).__name__)
            if raise_on_error:
                raise
            return []
    texts: List[str] = []
    dropped = 0
    for doc, md in hits:
        parent_id = md.get("parent_id")
        own = _own_full_text(doc, md)
        if own is not None:
            full = own
        elif _needs_parent(doc, md):
            parent = parents.get(parent_id) or {}
            full = parent.get("parent_text") or ""
            # 親と子が同じ書き込み（write_id）・同じキーのものでなければ、別の文書の全文になりうるので捨てる。
            # 別のプロセスが同じキーへ同時に書くと、先頭側と後ろ側で書き込みが混ざることがある
            same_write = (
                parent.get("write_id") == md.get("write_id") and parent.get("cache_key") == md.get("cache_key")
            )
            if not full or not same_write or doc not in full:
                dropped += 1
                continue
        else:
            full = doc
        if full not in texts:
            texts.append(full)
    if dropped:
        logger.warning("chromadb parent text missing; dropped documents=%d", dropped)
    return texts


def max_cosine_distance() -> Optional[float]:
    """企業コンテキストの検索で返す文書の cosine 距離（1 - 類似度）の上限。RAG_MAX_DISTANCE（SOCAIAGENT-660）。

    未設定・空・数値でない値なら None（距離で絞らない。既定）。評価で数値を決めてから有効にする。
    閾値は返す文書を選ぶためだけに使う。TTL 内の文書があるのに全件が閾値を超えたときは、いちばん近い1件を返す
    （キャッシュがあるかの判定には使わない。固定の質問で毎回 Web 検索に進まないようにする）。
    """
    raw = settings.env_str("RAG_MAX_DISTANCE")
    if not raw:
        return None
    try:
        value = float(raw)
    except ValueError:
        logger.warning("RAG_MAX_DISTANCE is not a number; distance filter disabled")
        return None
    # NaN・無限大・0 以下は設定ミスとして扱う。0 は完全に一致する文書も浮動小数の誤差で落ち、検索が常に0件になる
    if not math.isfinite(value) or value <= 0:
        logger.warning("RAG_MAX_DISTANCE must be a positive number; distance filter disabled")
        return None
    return value


def _where_keys(where: Optional[Dict[str, Any]]) -> List[str]:
    """ログ用に where の項目名だけを返す（値は出さない）。"""
    if not where:
        return []
    keys: List[str] = []
    for key, value in where.items():
        if key in ("$and", "$or") and isinstance(value, list):
            for clause in value:
                keys.extend(_where_keys(clause))
        else:
            keys.append(key)
    return sorted(set(keys))


def set_cached_documents(
    cache_key: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    doc_type: Optional[str] = None,
    context_type: Optional[str] = None,
    groups: Optional[Sequence[Tuple[str, int]]] = None,
) -> None:
    """ドキュメントを固定コレクションへ upsert する。

    docs が分割した chunk のときは、groups に元の文書ごとの (全文, chunk の数) を渡す（_chunk_metadata）。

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
    now = datetime.now(timezone.utc)
    fetched_at = now.isoformat()
    try:
        client = get_chroma_client()
        collection = client.get_or_create_collection(collection_name, metadata=dict(COLLECTION_METADATA))
        ids = _doc_ids(cache_key, len(docs), meta["doc_type"], context_type)
        metadata: Dict[str, Any] = {
            "company": meta["company"],
            "company_hash": meta.get("company_hash", ""),
            "role": meta["role"],
            "doc_type": meta["doc_type"],
            "source": source,
            "fetched_at": fetched_at,
            # TTL を検索の where で絞るための数値（SOCAIAGENT-659）
            "fetched_at_ts": int(now.timestamp()),
            "cache_key": meta["cache_key"],
        }
        if context_type:
            metadata["context_type"] = context_type
        # chunk の番号と元の文書（SOCAIAGENT-660）。書き込み口（services/chunking）で分割した順に並ぶ
        metadatas = [dict(metadata, **chunk) for chunk in _chunk_metadata(ids, groups, docs)]
        # 書き込みと余りの掃除を同じロックの中で続けて行う。掃除の候補を読んでから消すまでの間に、
        # 別の更新が同じ ID へ新しいチャンクを書くと、その新しいチャンクまで消してしまうため（SOCAIAGENT-659）
        with _write_lock:
            collection.upsert(
                ids=ids,
                documents=docs,
                embeddings=embeddings,
                metadatas=metadatas,
            )
            # 書き込みは済んでいるので、余りの掃除の失敗は「書き込みの失敗」とは別に記録する
            try:
                _delete_stale_chunks(collection, meta, set(ids), fetched_at, context_type)
            except Exception as exc:
                logger.warning(
                    "chromadb stale cleanup failed key=%s collection=%s error=%s", cache_key, collection_name, exc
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
        # 書けなかったのに成功扱いにしない。呼び出し元が失敗として扱う（SOCAIAGENT-1071）。
        # 検索結果キャッシュ（services/cache.set_cached_context）は呼び出し元で握ってログのみにする
        logger.exception("chromadb set failed key=%s error=%s", cache_key, exc)
        raise


def _delete_stale_chunks(
    collection: Any, meta: Dict[str, str], written: set, fetched_at: str, context_type: Optional[str] = None
) -> None:
    """件数が減る更新（3チャンク → 2チャンク）で、前回の余ったチャンクを消す（SOCAIAGENT-659）。

    同じ cache_key・同じ用途（doc_type）で、今回書かなかった ID のうち、今回より前に書かれたもの
    （fetched_at が今回より古い・無い）だけを消す。fetched_at は常に UTC の isoformat で書くので、
    文字列の大小がそのまま時刻の前後になる（無い文書は空文字で、いちばん古い扱い）。

    種類（context_type）が違う文書は、同じ cache_key でも別の文書なので消さない（SOCAIAGENT-740）。
    呼び出し元（set_cached_documents）は書き込みと同じ _write_lock の中で呼ぶ。候補を読んでから消すまでに
    同じプロセスの別の更新が同じ ID を書き直すと、その新しいチャンクまで消すため。
    """
    stale_where = _build_where({"cache_key": meta["cache_key"], "doc_type": meta["doc_type"]})
    got = collection.get(where=stale_where, include=["metadatas"])
    stale = [
        doc_id
        for doc_id, m in zip(got.get("ids") or [], got.get("metadatas") or [])
        if doc_id not in written
        and ((m or {}).get("context_type") or None) == (context_type or None)
        and str((m or {}).get("fetched_at") or "") < fetched_at
    ]
    if stale:
        collection.delete(ids=stale)


def upsert_by_doc_type(
    company: str,
    role: str,
    doc_type: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    company_original: Optional[str] = None,
    context_type: Optional[str] = None,
    groups: Optional[Sequence[Tuple[str, int]]] = None,
) -> str:
    """company / role / doc_type で統一書き込みし、使用したキャッシュキーを返す。"""
    cache_key = build_cache_key(doc_type, company, role, company_original=company_original)
    set_cached_documents(
        cache_key, docs, embeddings, source=source, doc_type=doc_type, context_type=context_type,
        groups=groups,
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
    failed: List[str] = []
    filters = _company_filter({"company": company, "company_hash": _company_hash(company_original)})
    if doc_type:
        # company_context は resume_review と company_research が共有している。doc_type を指定したら
        # その用途だけを消す（以前はコレクションごと企業の文書を消していた。SOCAIAGENT-659）。
        # doc_type を持たない旧文書は消さない（U2）
        filters["doc_type"] = doc_type
    where = _build_where(filters)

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
            failed.append(name)
            removed = 0
        per_collection[name] = removed
        deleted_total += removed

    # 消せなかったのに 0 件として成功扱いにしない。他のコレクションは試してから失敗を返す（SOCAIAGENT-1071）
    if failed:
        raise RuntimeError(f"chromadb delete failed collections={failed}")
    return {"deleted": deleted_total, "collections": per_collection}


class ReplaceDocumentsError(RuntimeError):
    """書いた文書を確かめられなかった（旧データは消していない）。"""


def replace_documents(
    cache_key: str,
    docs: List[str],
    embeddings: List[List[float]],
    source: str = "unknown",
    doc_type: Optional[str] = None,
    purge_doc_types: Optional[Sequence[str]] = None,
    groups: Optional[Sequence[Tuple[str, int]]] = None,
) -> Dict[str, Any]:
    """企業の文書を「新しく書く → 書けたことを確かめる → 不要な旧文書を消す」の順で置き換える（SOCAIAGENT-658）。

    以前の再埋め込みは「削除 → 再取得」の順で、再取得が例外・空だと企業データが空のまま残った。
    ここでは新しい文書が全部読めることを確かめるまで、旧文書を消さない。失敗したら例外を投げ、
    旧文書はそのまま残る（set_cached_documents のように例外を握りつぶさない）。

    消すのは、同じコレクションにある同じ企業（company と company_hash で絞る）・同じ用途（doc_type）の
    文書のうち、今回書いた id 以外のもの。役割（role）の違う旧文書もここで消すので、以前の
    「その用途の企業の文書を全部消してから書く」と同じ結果になる。ただし消すのは書けた後だけ。
    company_context は resume_review と company_research が共有しているので、用途の違う文書は消さない。
    doc_type を持たない同じ企業の旧文書は消す（SOCAIAGENT-659 のレビュー）。残すと、backfill で
    fetched_at_ts が付いたあと、検索（会社と TTL で絞り、doc_type では絞らない）が再取得前の旧文書を返すため。

    purge_doc_types を渡すと、消す用途をその集合にする（既定は doc_type だけ）。再埋め込みは
    resume_review を company_research として取り直すので、両方を渡して resume_review の旧文書も入れ替える。
    戻り値: {"collection": 論理名, "replaced": 書いた件数, "deleted": 消した件数}
    """
    if not docs or not embeddings or len(docs) != len(embeddings):
        raise ValueError("docs と embeddings は同じ件数で、空でないこと")
    meta = parse_cache_key(cache_key)
    logical = DOC_TYPE_TO_COLLECTION.get(doc_type or "", meta["collection"])
    meta["doc_type"] = doc_type or meta["doc_type"]
    client = get_chroma_client()
    collection = client.get_or_create_collection(
        physical_collection_name(logical), metadata=dict(COLLECTION_METADATA)
    )
    ids = _doc_ids(cache_key, len(docs), meta["doc_type"])
    now = datetime.now(timezone.utc)
    fetched_at = now.isoformat()
    # 書き込み・確認・旧文書削除を同じロックで守る。upsert のあとロックを外すと、
    # 通常の set_cached_documents が同じ用途へ書いたチャンクを「旧文書」として消してしまう（SOCAIAGENT-659）。
    with _write_lock:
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
                    "fetched_at_ts": int(now.timestamp()),
                    "cache_key": meta["cache_key"],
                    # chunk の番号と元の文書（SOCAIAGENT-660。set_cached_documents と同じ）
                    **chunk,
                }
                for chunk in _chunk_metadata(ids, groups, docs)
            ],
        )
        written = collection.get(ids=ids, include=[]).get("ids") or []
        if len(set(written)) != len(ids):
            raise ReplaceDocumentsError(
                f"written documents not found collection={logical} expected={len(ids)} found={len(written)}"
            )
        # Chroma の where では「doc_type が無い」を条件にできないので、同じ企業の文書を読み、
        # 消す用途の文書と doc_type を持たない旧文書を選ぶ
        where = _build_where(_company_filter(
            {"company": meta["company"], "company_hash": meta.get("company_hash", "")}
        ))
        purge = {t for t in (purge_doc_types or [meta.get("doc_type") or ""]) if t}
        got = collection.get(where=where, include=["metadatas"])
        written_ids = set(ids)
        stale = [
            doc_id
            for doc_id, m in zip(got.get("ids") or [], got.get("metadatas") or [])
            if doc_id not in written_ids and (str((m or {}).get("doc_type") or "") in purge or not (m or {}).get("doc_type"))
        ]
        if stale:
            collection.delete(ids=stale)
    logger.info(
        "chromadb replace key=%s collection=%s replaced=%d deleted=%d",
        cache_key, logical, len(ids), len(stale),
    )
    return {"collection": logical, "replaced": len(ids), "deleted": len(stale)}


# /vector/status の表示用に取る件数。実件数はこの件数に達したときだけ別に数える(#774)
_STATUS_SAMPLE_LIMIT = 20
_STATUS_COUNT_BATCH = 500


def _count_where(collection: Any, where: Dict[str, Any], sample_size: int) -> int:
    """where に合う文書数。先頭 _STATUS_SAMPLE_LIMIT 件で足りたとき（未満）は追加の問い合わせをしない。

    include=[] で ids だけをページングで数える（本文・埋め込み・メタデータは取らない）。
    """
    if sample_size < _STATUS_SAMPLE_LIMIT:
        return sample_size
    total = 0
    while True:
        ids = collection.get(
            where=where, include=[], limit=_STATUS_COUNT_BATCH, offset=total
        ).get("ids") or []
        total += len(ids)
        if len(ids) < _STATUS_COUNT_BATCH:
            return total


def _distinct_parents(metas: List[Any], seen: Optional[set] = None) -> int:
    """metadata から文書（parent_id）の数を数える。parent_id が無い行は1行1文書とみなす。"""
    keys = seen if seen is not None else set()
    for m in metas:
        pid = (m or {}).get("parent_id")
        keys.add(pid if pid else object())
    return len(keys)


def _count_parents(collection: Any, where: Dict[str, Any], first: List[Any]) -> int:
    """where に合う文書数。先頭で足りたとき（未満）は追加の問い合わせをしない。

    分割した文書は先頭の chunk（chunk_index が 0）が1件。分割する前に書いた文書は chunk_index を持たないので、
    全件から chunk_index を持つ件数を引いて足す。ID だけを数え、全文（parent_text）は読まない。
    """
    if len(first) < _STATUS_SAMPLE_LIMIT:
        return _distinct_parents(first)

    def _clause(extra: Dict[str, Any]) -> Dict[str, Any]:
        return {"$and": [*where["$and"], extra]} if "$and" in where else {"$and": [where, extra]}

    total = _count_where(collection, where, _STATUS_COUNT_BATCH)
    chunked = _count_where(collection, _clause({"chunk_index": {"$gte": 0}}), _STATUS_COUNT_BATCH)
    heads = _count_where(collection, _clause({"chunk_index": 0}), _STATUS_COUNT_BATCH)
    return heads + (total - chunked)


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
                limited = True
                try:
                    got = collection.get(
                        where=where,
                        include=["metadatas"],
                        limit=_STATUS_SAMPLE_LIMIT,
                    )
                except TypeError:
                    # limit 非対応の実装は、ここで全件取れている。同じ get を limit 付きで
                    # 呼び直すとまた TypeError になり、件数も出典も消える。
                    limited = False
                    got = collection.get(
                        where=where,
                        include=["metadatas"],
                    )
                fetched = got.get("metadatas") or []
                metas = fetched[:_STATUS_SAMPLE_LIMIT]
                # company_chunk_count は chunk の数、company_count は文書の数（同じ parent_id は1件）（SOCAIAGENT-660）
                if limited:
                    info["company_chunk_count"] = _count_where(collection, where, len(fetched))
                    info["company_count"] = _count_parents(collection, where, fetched)
                else:
                    info["company_chunk_count"] = len(fetched)
                    info["company_count"] = _distinct_parents(fetched)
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
                logger.warning("chromadb status filter failed collection=%s err=%s", name, type(exc).__name__)
                info["company_count"] = None
                info["error"] = type(exc).__name__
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
    """Chroma 接続確認。

    戻り値の文字列は認証なしの /health・/healthz に載せる固定値（ok / unavailable）だけ。
    接続先（ホスト・ポート・データのパス）や例外の型・本文は返さない（SOCAIAGENT-772）。
    詳しい原因はログで見る。
    """
    try:
        client = get_chroma_client()
        client.list_collections()
        return True, "ok"
    except Exception as exc:
        logger.warning("chroma ping failed type=%s error=%s", type(exc).__name__, exc)
        return False, "unavailable"


def describe_backend() -> str:
    if CHROMA_HOST:
        return f"chromadb http://{CHROMA_HOST}:{CHROMA_PORT}"
    return f"chromadb persistent:{CHROMA_DATA_DIR}"


# --- fetched_at_ts の backfill（SOCAIAGENT-659） -----------------------------------
#
# 検索は TTL を where の fetched_at_ts で絞るので、fetched_at_ts を持たない既存の文書は検索に当たらない。
# rag-review の起動時（main.start_fetched_at_ts_backfill）と、手動のスクリプト
# （scripts/backfill_fetched_at_ts.py）がこれを使う。

BACKFILL_BATCH = 500


def _empty_backfill_stats() -> Dict[str, Any]:
    return {"scanned": 0, "already": 0, "filled": 0, "unreadable": 0}


def backfill_collection(collection: Any, apply: bool = False, batch: Optional[int] = None) -> Dict[str, Any]:
    """1つのコレクションの文書に fetched_at_ts を補い、件数（scanned / already / filled / unreadable）を返す。

    - fetched_at が読めて、ありえない未来でない文書だけに足す。読めない・無い文書は古い扱いのまま（U1）
    - 既に数値の fetched_at_ts がある文書には触らない（何度流しても同じ結果になる）
    - 先に ID を全部集めてから、ID で分けて読む。起動時は検索・書き込みと並行して動くので、
      offset で読み進めると、途中で文書が消えたときに読み飛ばす
    - update には fetched_at_ts だけを渡す（Chroma の update は項目ごとにマージする）。読んでから
      update するまでに同じ ID が書き直されても、新しい本文に古いメタデータを付けない
    - update の直前に、書き込みと同じロック（_write_lock）の中で読み直し、その間に数値の fetched_at_ts が
      付いた・fetched_at が変わった（新しい本文が書かれた）ID は上書きしない。古い時刻に戻すと、
      TTL 外になった新しい本文が検索から消えるため（レビューの Mid）
    """
    size = batch or BACKFILL_BATCH
    stats = _empty_backfill_stats()
    all_ids: List[str] = list(collection.get(include=[]).get("ids") or [])
    for start in range(0, len(all_ids), size):
        got = collection.get(ids=all_ids[start:start + size], include=["metadatas"])
        ids: List[str] = list(got.get("ids") or [])
        metadatas = got.get("metadatas") or [{} for _ in ids]
        planned: Dict[str, Tuple[Any, int]] = {}
        for doc_id, meta in zip(ids, metadatas):
            meta = meta or {}
            stats["scanned"] += 1
            if _has_numeric_ts(meta):
                stats["already"] += 1
                continue
            ts = fetched_at_to_ts(meta.get("fetched_at"))
            if ts is None:
                stats["unreadable"] += 1
                continue
            planned[doc_id] = (meta.get("fetched_at"), ts)
        if not planned:
            continue
        if not apply:
            stats["filled"] += len(planned)
            continue
        with _write_lock:
            # 読んでから今までに書き直された ID は除く（新しい本文には書き込み側が数値の時刻を付けている）
            now = collection.get(ids=list(planned), include=["metadatas"])
            update_ids: List[str] = []
            update_metas: List[Dict[str, Any]] = []
            for doc_id, meta in zip(now.get("ids") or [], now.get("metadatas") or []):
                meta = meta or {}
                fetched_at, ts = planned[doc_id]
                if _has_numeric_ts(meta) or meta.get("fetched_at") != fetched_at:
                    stats["already"] += 1
                    continue
                update_ids.append(doc_id)
                update_metas.append({"fetched_at_ts": ts})
            if update_ids:
                collection.update(ids=update_ids, metadatas=update_metas)
            stats["filled"] += len(update_ids)
    return stats


def backfill_fetched_at_ts(client: Any = None, apply: bool = False) -> Dict[str, Dict[str, Any]]:
    """今の世代（RAG_COLLECTION_SUFFIX）の企業データのコレクションをすべて補う。

    1つのコレクションで失敗しても、残りのコレクションは続けて補う。失敗したコレクションは
    結果に {"error": 例外の種類} を入れ、WARNING に残す（どこで止まったかを追えるように）。
    """
    client = client or get_chroma_client()
    existing = _collection_names(client)
    result: Dict[str, Dict[str, Any]] = {}
    for logical in ALL_COLLECTIONS:
        physical = physical_collection_name(logical)
        if physical not in existing:
            result[logical] = _empty_backfill_stats()
            continue
        try:
            result[logical] = backfill_collection(client.get_collection(physical), apply=apply)
        except Exception as exc:
            logger.warning("fetched_at_ts backfill failed collection=%s error=%s", physical, exc)
            result[logical] = {**_empty_backfill_stats(), "error": type(exc).__name__}
    return result


def backfill_failed_collections(result: Dict[str, Dict[str, Any]]) -> List[str]:
    """backfill_fetched_at_ts の結果のうち、失敗したコレクションの論理名。"""
    return [name for name, stats in result.items() if stats.get("error")]
