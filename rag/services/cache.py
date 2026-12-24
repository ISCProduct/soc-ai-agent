"""企業コンテキストのキャッシュ get/set ラッパー。

patch("main.embed_texts") 互換のため実行時に main を参照する。
"""
from __future__ import annotations

import asyncio
import hashlib
import json
import logging
import os
import threading
import time
from collections import OrderedDict
from typing import List, Optional, Tuple

from models import CompanyHintsResponse
from services.chunking import split_and_embed
from services.langchain_runtime import embedding_cache_fingerprint
from vector_store import get_cached_documents, set_cached_documents

logger = logging.getLogger("main")


# 検索クエリの埋め込みのキャッシュ（SOCAIAGENT-556）。
#
# キャッシュの当たり判定のたびに、クエリを埋め込み API へ投げていた。既定のクエリ
# 「採用 価値観 求める人物像」は定数で、ES 添削のクエリも「企業名 + 定型文」なので、同じ文を
# 何度も課金していた。埋め込みはモデルと文で決まるので、(モデル, 文) で覚えておく。
# 企業名入りのクエリで増えすぎないよう、件数に上限を掛けて古いものから捨てる。
# キーには文そのものではなく SHA-256 を持つ。企業名の長さには上限が無いので、長い名前を変えながら
# 送られても、保持するのは件数 × 固定長のキーと埋め込みだけにする。
#
# 同じキーの初回が同時に来たときは、どれもロックの外で API を呼ぶ（ロックを持ったまま API を待たない
# ため）。結果は同じなので壊れないが、その回だけは人数分課金される。起動直後と、上限で捨てた直後だけ。
_QUERY_EMBEDDING_CACHE_MAX = 256
_query_embeddings: "OrderedDict[Tuple[str, str], List[float]]" = OrderedDict()
_query_embeddings_lock = threading.Lock()


def _query_key(query: str) -> Tuple[str, str]:
    """(モデル名, 接続先とクエリの SHA-256)。文の長さによらずキーを一定にする。"""
    digest = hashlib.sha256(f"{embedding_cache_fingerprint()}:{query}".encode("utf-8")).hexdigest()
    return (os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small"), digest)


async def _query_embedding(query: str) -> List[float]:
    """クエリの埋め込み。同じモデル・同じ文は2回目から API を呼ばない。失敗は覚えない。"""
    import main as m

    key = _query_key(query)
    with _query_embeddings_lock:
        cached = _query_embeddings.get(key)
        if cached is not None:
            _query_embeddings.move_to_end(key)
            return cached
    embedding = (await m.embed_texts([query]))[0]
    with _query_embeddings_lock:
        _query_embeddings[key] = embedding
        _query_embeddings.move_to_end(key)
        while len(_query_embeddings) > _QUERY_EMBEDDING_CACHE_MAX:
            _query_embeddings.popitem(last=False)
    return embedding


def clear_query_embedding_cache() -> None:
    """テスト用。埋め込みを差し替えるテストの間で持ち越さない。"""
    with _query_embeddings_lock:
        _query_embeddings.clear()


# 面接ヒントの結果のキャッシュ（SOCAIAGENT-1030）。
#
# 同じ企業・職種・概要でも毎回 AI を呼んでいた。（サニタイズ前の企業名, 職種, 概要）の SHA-256 で
# 覚え、2回目は AI も Chroma も呼ばずに返す。覚えるのは企業の面接傾向（style_tags / top_questions）
# だけで、学生の情報は入らない。プロセス内だけで外へ出さない。
# 概要ありは概要がキーに入るので変われば別キー。期限は、概要なしの経路で Chroma の中身が変わったとき用。
# ponytail: プロセス内なのでタスク複数・再起動では当たりにくい。当たり率（hints done lru_hit）が低ければ共有キャッシュへ
_HINTS_CACHE_MAX = 256
_HINTS_CACHE_TTL_SEC = 6 * 60 * 60
_hints_results: "OrderedDict[str, Tuple[float, CompanyHintsResponse]]" = OrderedDict()
_hints_results_lock = threading.Lock()


def hints_result_key(company_original: str, role_label: str, company_context: str) -> str:
    """面接ヒントの結果のキー。入力の長さによらず固定長。JSON の配列にして組み合わせの衝突を避ける。"""
    raw = json.dumps([company_original, role_label, company_context], ensure_ascii=False)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def get_hints_result(key: str) -> Optional[CompanyHintsResponse]:
    """覚えた結果のコピー（cached=True）。無い・期限切れは None。"""
    now = time.monotonic()
    with _hints_results_lock:
        entry = _hints_results.get(key)
        if entry is None:
            return None
        stored_at, result = entry
        if now - stored_at > _HINTS_CACHE_TTL_SEC:
            del _hints_results[key]
            return None
        _hints_results.move_to_end(key)
        return result.model_copy(update={"cached": True}, deep=True)


def put_hints_result(key: str, result: CompanyHintsResponse) -> None:
    """結果を覚える。空のヒント（失敗・打ち切り）は覚えず、次に取り直せるようにする。"""
    if not result.style_tags and not result.top_questions:
        return
    with _hints_results_lock:
        _hints_results[key] = (time.monotonic(), result.model_copy(update={"cached": False}, deep=True))
        _hints_results.move_to_end(key)
        while len(_hints_results) > _HINTS_CACHE_MAX:
            _hints_results.popitem(last=False)


def clear_hints_result_cache() -> None:
    """テスト用。"""
    with _hints_results_lock:
        _hints_results.clear()


async def get_cached_context(
        cache_key: str, query: str = "採用 価値観 求める人物像", allow_company_fallback: bool = True
) -> List[str]:
    """ベクトルDBからキャッシュ済みドキュメントを類似度順で最大 5 件取得する。

    allow_company_fallback=False なら、職種（役割）が一致しないときに同じ企業の別の役割の文書で代用しない。
    """
    try:
        query_emb = await _query_embedding(query)
        # Chroma(HttpClient) は同期でブロックするので、イベントループを止めないよう別スレッドで呼ぶ(SOCAIAGENT-1039)
        return await asyncio.to_thread(
            get_cached_documents,
            cache_key, query_emb, n_results=5, allow_company_fallback=allow_company_fallback,
        )
    except Exception as exc:
        logger.exception("chromadb get failed key=%s error=%s", cache_key, exc)
        return []


async def set_cached_context(
        cache_key: str,
        docs: List[str],
        source: str = "unknown",
        doc_type: Optional[str] = None,
        context_type: Optional[str] = None,
) -> None:
    """ドキュメントと埋め込みをベクトルDBに永続保存する。

    本文はトークン数で分割してから埋め込む（SOCAIAGENT-660）。長い本文の後半も検索に効くようにする。
    検索で返るのは chunk ではなく元の本文の全文。
    """
    import main as m

    if not docs:
        return
    try:
        chunked, embeddings = await split_and_embed(docs, m.embed_texts)
        if not chunked.chunks:
            return
        await asyncio.to_thread(
            set_cached_documents,
            cache_key, chunked.chunks, embeddings, source=source, doc_type=doc_type,
            context_type=context_type, groups=chunked.groups,
        )
    except Exception as exc:
        logger.exception("chromadb set failed key=%s error=%s", cache_key, exc)
