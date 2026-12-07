"""企業コンテキストの本文をトークン数で分割する（SOCAIAGENT-660）。

以前は本文を1件のまま埋め込んでいた。埋め込みはトークン上限（MAX_EMBED_TOKENS）を超えると先頭から
切り詰めるので、長い本文の後半は検索に効かないのに、当たったときは全文が返っていた。
書き込む前にここで分割し、chunk ごとに埋め込んで保存する。

- 長さは埋め込みと同じ tiktoken のエンコーダで数える（services/embed._encoder_for）。上限と同じ単位なので、
  chunk が切り詰めの対象になることはない。
- 区切りは段落 → 行 → 句点 → 読点 → 空白 → 文字の順に優先し、日本語の文の途中で切りにくくする。
- RAG_CHUNK_TOKENS=0 で分割しない（従来どおり1件のまま。切り戻し用）。
"""
from __future__ import annotations

import logging
import os
from typing import Iterable, List, Tuple

from langchain_text_splitters import RecursiveCharacterTextSplitter

from services import settings
from services.embed import _encoder_for

logger = logging.getLogger("main")

# 既定値は評価セット（rag/scripts/eval_search_quality.py）を実際の埋め込み（text-embedding-3-small）と
# 本物の Chroma で測って決めた。200・300 トークンでは長い文書の末尾にだけある答え（cq13）が1位になり、
# 400 以上では分割しないときと同じ2位だった。chunk 数（埋め込みの件数）の少ない 300 にし、重なりは 12%。
DEFAULT_CHUNK_TOKENS = 300
DEFAULT_CHUNK_OVERLAP_TOKENS = 36

# 区切りの優先順。句点・読点は直前の文に付けたまま切る（keep_separator="end"）
_SEPARATORS = ["\n\n", "\n", "。", "、", " ", ""]


def _env_int(name: str, default: int) -> int:
    raw = os.getenv(name, "").strip()
    if not raw:
        return default
    try:
        return int(raw)
    except ValueError:
        logger.warning("%s is not an integer; using default=%d", name, default)
        return default


def chunk_settings() -> Tuple[int, int]:
    """(chunk のトークン数, 重なりのトークン数)。chunk は埋め込みの上限を超えず、重なりは chunk より小さい。

    chunk が 0 以下なら分割しない。
    """
    size = _env_int("RAG_CHUNK_TOKENS", DEFAULT_CHUNK_TOKENS)
    if size <= 0:
        return 0, 0
    size = min(size, settings.MAX_EMBED_TOKENS)
    overlap = _env_int("RAG_CHUNK_OVERLAP_TOKENS", DEFAULT_CHUNK_OVERLAP_TOKENS)
    overlap = max(0, min(overlap, size - 1))
    return size, overlap


def _splitter(size: int, overlap: int) -> RecursiveCharacterTextSplitter:
    model = os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small")
    encoder = _encoder_for(model)
    return RecursiveCharacterTextSplitter(
        separators=_SEPARATORS,
        keep_separator="end",
        chunk_size=size,
        chunk_overlap=overlap,
        # 本文に "<|endoftext|>" のような特殊トークンの文字列があっても例外にしない（embed と同じ数え方）
        length_function=lambda text: len(encoder.encode(text, disallowed_special=())),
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


def split_documents(docs: Iterable[str]) -> List[str]:
    """複数の本文を順に分割して1つのリストにする（書き込み口で使う）。"""
    out: List[str] = []
    for doc in docs:
        out.extend(split_text(doc))
    return out
