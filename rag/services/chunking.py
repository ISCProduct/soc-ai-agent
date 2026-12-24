"""企業コンテキストの本文をトークン数で分割する（SOCAIAGENT-660）。

以前は本文を1件のまま埋め込んでいた。長い本文は話題が混ざって埋め込みが薄まり、後半にだけある内容が
検索に当たりにくかった。書き込む前にここで分割し、chunk ごとに埋め込んで保存する。
**分割は当たり判定にだけ使う。** 検索（vector_store.get_cached_documents）は、当たった chunk の
元の文書の全文を返すので、呼び出し元が受け取る形は分割する前と変わらない。

- 長さは埋め込みと同じ tiktoken のエンコーダで数える（services/embed.count_tokens）。chunk は
  埋め込みの上限を超えないので、切り詰めの対象にならない。chunk のトークン数は**上限**で、
  区切りで分けた断片の長さを足して数えるため、実際の chunk は上限より小さく切れる（上限ちょうどまで詰めない）。
- 区切りは段落 → 行 → 句点 → 読点 → 空白 → 文字の順に優先し、日本語の文の途中で切りにくくする。
- RAG_CHUNK_TOKENS=0 で分割しない（従来どおり1件のまま。切り戻し用）。
- この設定と RAG_MAX_DISTANCE が効くのは企業コンテキストのキャッシュ（vector_store）だけ。
  company_research_store.split_text（企業リサーチの保存用の分割）は別で、影響を受けない。
"""
from __future__ import annotations

import logging
import os
from typing import Awaitable, Callable, Iterable, List, NamedTuple, Sequence, Tuple

from langchain_text_splitters import RecursiveCharacterTextSplitter

from services import settings
from services.embed import count_tokens

logger = logging.getLogger("main")

# 既定値は評価セット（rag/scripts/eval_search_quality.py）を実際の埋め込み（text-embedding-3-small）と
# 本物の Chroma で測って決めた。200・300 トークンでは長い文書の末尾にだけある答え（cq13）が1位になり、
# 400 以上では分割しないときと同じ2位だった。chunk 数（埋め込みの件数）の少ない 300 にし、重なりは 12%。
DEFAULT_CHUNK_TOKENS = 300
DEFAULT_CHUNK_OVERLAP_TOKENS = 36
# これより小さい chunk は件数が増えるだけなので、設定ミスとして引き上げる
MIN_CHUNK_TOKENS = 64

# 区切りの優先順。句点・読点は直前の文に付けたまま切る（keep_separator="end"）
_SEPARATORS = ["\n\n", "\n", "。", "、", " ", ""]


class ChunkedDocs(NamedTuple):
    """分割した結果。groups は元の文書ごとの (全文, chunk の数) で、chunks の並びに対応する。"""

    chunks: List[str]
    groups: List[Tuple[str, int]]


def chunk_settings() -> Tuple[int, int]:
    """(chunk のトークン数, 重なりのトークン数)。

    chunk は MIN_CHUNK_TOKENS 以上・埋め込みの上限以下、重なりは chunk の半分以下。0 なら分割しない。
    負の値は設定ミスとして警告し、分割しない。
    """
    size = settings.env_int("RAG_CHUNK_TOKENS", DEFAULT_CHUNK_TOKENS)
    if size <= 0:
        if size < 0:
            logger.warning("RAG_CHUNK_TOKENS is negative; chunking disabled")
        return 0, 0
    if size < MIN_CHUNK_TOKENS:
        logger.warning("RAG_CHUNK_TOKENS=%d is below the minimum; using %d", size, MIN_CHUNK_TOKENS)
        size = MIN_CHUNK_TOKENS
    size = min(size, settings.MAX_EMBED_TOKENS)
    overlap = settings.env_int("RAG_CHUNK_OVERLAP_TOKENS", DEFAULT_CHUNK_OVERLAP_TOKENS, minimum=0)
    return size, min(overlap, size // 2)


def _splitter(size: int, overlap: int) -> RecursiveCharacterTextSplitter:
    model = os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small")
    return RecursiveCharacterTextSplitter(
        separators=_SEPARATORS,
        keep_separator="end",
        chunk_size=size,
        chunk_overlap=overlap,
        length_function=lambda text: count_tokens(text, model),
    )


def split_text(text: str) -> List[str]:
    """本文を chunk に分ける。空の本文は空のリスト。分割しない設定なら本文1件のまま。"""
    if not text or not text.strip():
        return []
    size, overlap = chunk_settings()
    if size <= 0:
        return [text]
    chunks = [chunk for chunk in _splitter(size, overlap).split_text(text) if chunk.strip()]
    return chunks or [text]


def chunk_documents(docs: Iterable[str]) -> ChunkedDocs:
    """複数の本文を順に分割する。空の本文は落とす。"""
    chunks: List[str] = []
    groups: List[Tuple[str, int]] = []
    for doc in docs:
        parts = split_text(doc)
        if parts:
            chunks.extend(parts)
            groups.append((doc, len(parts)))
    return ChunkedDocs(chunks, groups)


async def split_and_embed(
    docs: Sequence[str], embed: Callable[[List[str]], Awaitable[List[List[float]]]]
) -> Tuple[ChunkedDocs, List[List[float]]]:
    """書き込み口の共通処理。分割して chunk ごとに埋め込む。書くものが無ければ埋め込みを呼ばない。

    embed は非同期（embed_texts）なので await する（SOCAIAGENT-1039）。
    """
    chunked = chunk_documents(docs)
    if not chunked.chunks:
        return chunked, []
    return chunked, await embed(chunked.chunks)
