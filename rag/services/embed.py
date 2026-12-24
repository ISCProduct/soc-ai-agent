"""埋め込み・類似度・ドキュメント取得。

埋め込みは LangChain（langchain-openai.OpenAIEmbeddings）経由。
patch("main.embed_texts") / patch("main.EMBED_MAX_RETRIES") 互換のため、
実行時に main モジュール上のシンボルも参照する。
"""
from __future__ import annotations

import asyncio
import inspect
import logging
import math
import os
from functools import lru_cache
from types import SimpleNamespace
from typing import Any, List

import openai
import tiktoken
from fastapi import HTTPException
from langchain_core.documents import Document

from services import usage_meter
from services.langchain_runtime import get_embeddings

logger = logging.getLogger("main")

# 再試行しても直らないエラー（認証・権限・不正入力・対象なし）。これらは待たずに上げる(#774)。
# 429・5xx・タイムアウト・接続エラーと、型が分からない例外は従来どおり再試行する。
_PERMANENT_EMBED_ERRORS = (
    openai.AuthenticationError,
    openai.PermissionDeniedError,
    openai.BadRequestError,
    openai.NotFoundError,
    openai.UnprocessableEntityError,
)


@lru_cache(maxsize=8)
def _encoder_for(model: str) -> tiktoken.Encoding:
    """モデルの tiktoken エンコーダ。作るのが重いので、モデルごとに1度だけ作って使い回す（SOCAIAGENT-569）。

    以前はテキストごとに encoding_for_model を呼び、複数文書の埋め込みで件数ぶん作り直していた。
    エンコーダは読み取りだけで状態を持たないので、スレッド間で共有してよい。
    """
    try:
        return tiktoken.encoding_for_model(model)
    except KeyError:
        return tiktoken.get_encoding("cl100k_base")


def count_tokens(text: str, model: str) -> int:
    """埋め込みモデルと同じ数え方のトークン数。特殊トークンの文字列も、ただの文字として数える。"""
    return len(_encoder_for(model).encode(text, disallowed_special=()))


def _truncate_text(text: str, model: str) -> str:
    """テキストが埋め込みモデルのトークン上限を超えている場合に切り詰める。"""
    import main as m

    enc = _encoder_for(model)
    # 本文に "<|endoftext|>" のような特殊トークンの文字列があっても例外にせず、ただの文字として数える
    tokens = enc.encode(text, disallowed_special=())
    if len(tokens) > m.MAX_EMBED_TOKENS:
        logger.warning(
            "truncating text from %d to %d tokens for model=%s",
            len(tokens),
            m.MAX_EMBED_TOKENS,
            model,
        )
        return enc.decode(tokens[: m.MAX_EMBED_TOKENS])
    return text


async def _embed_documents(embeddings: Any, texts: List[str]) -> List[List[float]]:
    """埋め込み本体を非同期で実行する（SOCAIAGENT-1039）。

    LangChain の OpenAIEmbeddings は非同期の aembed_documents を持つので、あればそれを await する。
    互換サーバや差し替え実装で同期しか無い場合は、asyncio.to_thread で別スレッドに逃がし、
    イベントループ（と呼び出し元のリクエスト処理）を止めない。
    """
    aembed = getattr(embeddings, "aembed_documents", None)
    if inspect.iscoroutinefunction(aembed):
        return await aembed(texts)
    return await asyncio.to_thread(embeddings.embed_documents, texts)


async def embed_texts(texts: List[str]) -> List[List[float]]:
    import main as m

    embedding_model = os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small")
    texts = [_truncate_text(t, embedding_model) for t in texts]

    # 接続先と認証方式は get_embeddings が選択する。
    try:
        embeddings = get_embeddings(embedding_model)
    except ValueError as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc

    # #994 / SOCAIAGENT-1039: 以前は同期の time.sleep で待っていたため、FastAPI の同期 route を
    # 実行する Starlette のスレッドプール（既定サイズに上限あり）を、OpenAI 側が不安定な間に
    # 専有し得た。非同期化して asyncio.sleep で待つことで、待機中はイベントループへ処理を返し、
    # 他のリクエストを止めない。最大待機は引き続き上限で頭打ちにする。
    max_retry_wait_seconds = 5
    last_err: Exception = RuntimeError("embed_texts: no attempts made")
    for attempt in range(1, m.EMBED_MAX_RETRIES + 1):
        try:
            vectors = await _embed_documents(embeddings, texts)
            _record_embedding_usage(texts, embedding_model)
            return vectors
        except _PERMANENT_EMBED_ERRORS as exc:
            logger.warning("embed_texts permanent error, not retrying type=%s", type(exc).__name__)
            raise
        except Exception as exc:
            last_err = exc
            if attempt < m.EMBED_MAX_RETRIES:
                wait = min(2 ** (attempt - 1), max_retry_wait_seconds)
                logger.warning(
                    "embed_texts failed attempt=%d retrying in %ds error=%s",
                    attempt,
                    wait,
                    exc,
                )
                await asyncio.sleep(wait)
    raise last_err


def _record_embedding_usage(texts: List[str], model: str) -> None:
    """埋め込みの使用量を今の metering に足す（SOCAIAGENT-1082）。

    LangChain の embed_documents は usage を返さないので、送ったテキストのトークン数を数える（課金単位と同じ数え方）。
    ローカルの埋め込みは OpenAI へ課金されないので記録しない。metering の外では record が何もしない。
    """
    if os.getenv("RAG_EMBEDDING_PROVIDER", "openai").strip().lower() == "local":
        return
    tokens = sum(count_tokens(t, model) for t in texts)
    usage_meter.record(SimpleNamespace(prompt_tokens=tokens, completion_tokens=0), model)


def cosine_similarity(a: List[float], b: List[float]) -> float:
    dot = 0.0
    norm_a = 0.0
    norm_b = 0.0
    for av, bv in zip(a, b):
        dot += av * bv
        norm_a += av * av
        norm_b += bv * bv
    if norm_a == 0 or norm_b == 0:
        return 0.0
    return dot / (math.sqrt(norm_a) * math.sqrt(norm_b))


async def retrieve_docs(docs: List[str], query: str) -> List[str]:
    """クエリに近いドキュメント上位を返す（LangChain Document + 埋め込み類似度）。"""
    import main as m

    if not docs:
        return []

    # Document 化して LC 上の単位を揃える（本文は page_content）
    documents = [Document(page_content=doc) for doc in docs]
    embeddings = await m.embed_texts([d.page_content for d in documents] + [query])
    doc_embeddings = embeddings[:-1]
    query_embedding = embeddings[-1]

    scored: list[tuple[float, str]] = []
    for doc, emb in zip(documents, doc_embeddings):
        scored.append((m.cosine_similarity(query_embedding, emb), doc.page_content))
    scored.sort(key=lambda item: item[0], reverse=True)
    return [doc for _, doc in scored[: min(5, len(scored))]]
