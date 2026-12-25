"""企業研究AIの文章の登録・検索（SOCAIAGENT-725）。Backend からだけ呼ばれる（内部認証あり）。"""
from __future__ import annotations

import asyncio
import logging
import os
from typing import List, Optional

import tiktoken
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

import company_research_store as store
from services.embed import embed_texts

logger = logging.getLogger("main")

router = APIRouter()

MAX_DOCUMENTS = 20
MAX_TOP_K = 20


class ResearchDocument(BaseModel):
    document_id: int = Field(gt=0)
    source_type: str = Field(min_length=1, max_length=32)
    title: str = Field(default="", max_length=255)
    url: str = Field(default="", max_length=500)
    as_of: Optional[str] = Field(default=None, max_length=10)  # YYYY-MM-DD
    body: str = Field(max_length=200_000)


class IndexRequest(BaseModel):
    company_id: int = Field(gt=0)
    documents: List[ResearchDocument] = Field(min_length=1, max_length=MAX_DOCUMENTS)


class QueryRequest(BaseModel):
    company_ids: List[int] = Field(min_length=1, max_length=2)  # 1社、比較なら2社
    question: str = Field(min_length=1, max_length=500)
    top_k: int = Field(default=6, gt=0, le=MAX_TOP_K)


class SimilarRequest(BaseModel):
    company_id: int = Field(gt=0)
    limit: int = Field(default=5, gt=0, le=20)


def _usage(texts: List[str]) -> dict:
    """ベクトル化のトークン量。RAG は api_call_logs を持たないので Backend が記録する（ES 添削と同じ形）。"""
    model = os.getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small")
    try:
        enc = tiktoken.encoding_for_model(model)
    except KeyError:
        enc = tiktoken.get_encoding("cl100k_base")
    tokens = sum(len(enc.encode(t, disallowed_special=())) for t in texts)
    return {"model": model, "prompt_tokens": tokens, "completion_tokens": 0, "calls": 1 if texts else 0}


@router.post("/company-research/index")
async def index_documents(req: IndexRequest) -> dict:
    # 埋め込み（外部サービス待ち・リトライあり）はロック外で行い、他の企業の操作を止めない。
    # store の呼び出しは同期のブロッキングなので、イベントループを止めないよう別スレッドで行う（SOCAIAGENT-1039）。
    def _epoch() -> int:
        with store.index_lock():
            return store.index_epoch()

    epoch = await asyncio.to_thread(_epoch)
    chunked = [(d, store.split_text(d.body)) for d in req.documents]
    all_chunks = [c for _, chunks in chunked for c in chunks]
    vectors = await embed_texts(all_chunks) if all_chunks else []

    def _write() -> int:
        with store.index_lock():
            if store.index_epoch() != epoch:
                # 埋め込み中に削除・リセットが走った。古いベクトルを書かず、Backend が次回また送る。
                raise HTTPException(status_code=409, detail="index was reset during embedding")
            pos = 0
            written = 0
            for d, chunks in chunked:
                written += store.replace_document(
                    req.company_id,
                    d.document_id,
                    chunks,
                    vectors[pos:pos + len(chunks)],
                    {"source_type": d.source_type, "title": d.title, "url": d.url, "as_of": d.as_of},
                )
                pos += len(chunks)
            return written

    total = await asyncio.to_thread(_write)
    logger.info("company research indexed company_id=%s documents=%d chunks=%d", req.company_id, len(req.documents), total)
    return {"chunks": total, "usage": _usage(all_chunks)}


@router.post("/company-research/query")
async def query_documents(req: QueryRequest) -> dict:
    vector = (await embed_texts([req.question]))[0]

    def _query() -> list:
        with store.index_lock():
            return store.query(req.company_ids, vector, req.top_k)

    hits = await asyncio.to_thread(_query)
    return {"hits": hits, "usage": _usage([req.question])}


@router.post("/company-research/similar")
def find_similar_companies(req: SimilarRequest) -> dict:
    with store.index_lock():
        companies = store.similar_companies(req.company_id, req.limit)
    return {"companies": companies}


@router.post("/company-research/reset")
def reset_company_research_index() -> dict:
    """埋め込みモデル変更時にChroma側の索引だけを削除する。正本はBackendのMySQLにある。"""
    with store.index_lock():
        store.reset_collection()
    return {"reset": True}


@router.delete("/company-research/{company_id}")
def delete_company(company_id: int) -> dict:
    with store.index_lock():
        store.delete_company(company_id)
    return {"deleted": True}
