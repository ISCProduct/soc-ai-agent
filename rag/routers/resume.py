"""履歴書レビューエンドポイント。"""
from __future__ import annotations
from services.prompt_versions import log_prompt_call

import json
import logging
import os
from typing import Generator

from fastapi import APIRouter, HTTPException
from fastapi.responses import StreamingResponse
from openai import OpenAI

from models import ESReviewUsage, ReviewRequest, ReviewResponse
from services import usage_meter
from services.model_tiers import resume_review_model
from services.resume_report import (
    RESUME_REPORT_MAX_TOKENS,
    RESUME_REPORT_TRUNCATED_NOTICE,
    RESUME_SYSTEM_PROMPT,
    build_resume_review_prompt,
    generate_resume_report,
)
from services.settings import OPENAI_TIMEOUT_SEC, SCORING_SEED, SCORING_TEMPERATURE

REVIEW_STREAM_ERROR_MESSAGE = "レビューに失敗しました。時間をおいてもう一度お試しください。"

logger = logging.getLogger("main")

router = APIRouter()


@router.post("/resume/review/stream")
def review_resume_stream(request: ReviewRequest) -> StreamingResponse:
    """RAGレポートをSSEでストリーミング配信するエンドポイント。"""
    import main as m

    # 企業情報の取得（Web Search・要約）の使用量を集める（SOCAIAGENT-555）。
    # 生成（ストリーム）は応答を返したあとに別の文脈で動くので、同じ meter へ record_to で足す
    with usage_meter.metering() as meter:
        retrieved, context_source = m._gather_context(request)
    prompt, _, _ = build_resume_review_prompt(
        request, retrieved, context_source, m.RESUME_REVIEW_INPUT_CHAR_LIMIT
    )

    def generate() -> Generator[str, None, None]:
        api_key = os.getenv("OPENAI_API_KEY")
        if not api_key:
            yield "data: {}\n\n".format(
                json.dumps({"type": "error", "message": REVIEW_STREAM_ERROR_MESSAGE}, ensure_ascii=False)
            )
            return

        try:
            client = OpenAI(api_key=api_key, timeout=OPENAI_TIMEOUT_SEC)
            log_prompt_call("resume_review", resume_review_model())
            stream = client.chat.completions.create(
                model=resume_review_model(),
                messages=[
                    {"role": "system", "content": RESUME_SYSTEM_PROMPT},
                    {"role": "user", "content": prompt},
                ],
                stream=True,
                max_tokens=RESUME_REPORT_MAX_TOKENS,
                # 採点にあたる呼び出しなので温度を下げて seed を固定する（SOCAIAGENT-699）
                temperature=SCORING_TEMPERATURE,
                seed=SCORING_SEED,
                # 最後のチャンクに使用量を付けてもらう（choices が空のチャンク。SOCAIAGENT-555）
                stream_options={"include_usage": True},
            )
            finish_reason = None
            for chunk in stream:
                if getattr(chunk, "usage", None) is not None:
                    usage_meter.record_to(meter, chunk.usage, resume_review_model())
                if not chunk.choices:
                    continue
                choice = chunk.choices[0]
                finish_reason = getattr(choice, "finish_reason", None) or finish_reason
                delta = choice.delta
                if delta.content:
                    yield "data: {}\n\n".format(
                        json.dumps({"type": "chunk", "text": delta.content}, ensure_ascii=False)
                    )
            if finish_reason == "length":
                # stream は作り直さず、切れたことだけ本文の末尾で示す（SOCAIAGENT-702）
                logger.warning("resume review stream truncated max_tokens=%d", RESUME_REPORT_MAX_TOKENS)
                yield "data: {}\n\n".format(
                    json.dumps({"type": "chunk", "text": RESUME_REPORT_TRUNCATED_NOTICE}, ensure_ascii=False)
                )
            done: dict = {"type": "done"}
            usage = usage_meter.usage_payload(meter)
            if usage:
                # Backend が記録して、利用者へは転送しない（done は Backend で止まる）
                done["usage"] = usage
            yield "data: {}\n\n".format(json.dumps(done, ensure_ascii=False))
        except Exception as exc:
            # 例外文は内部情報を含みうるので、ログにだけ残し、利用者へは固定文言を返す
            logger.error("review_stream generate error: %s", exc)
            yield "data: {}\n\n".format(
                json.dumps({"type": "error", "message": REVIEW_STREAM_ERROR_MESSAGE}, ensure_ascii=False)
            )

    return StreamingResponse(generate(), media_type="text/event-stream")


@router.post("/resume/review", response_model=ReviewResponse)
def review_resume(request: ReviewRequest) -> ReviewResponse:
    """非stream。stream と同じ OpenAI プロンプト（candidate_context 含む）で生成する。

    以前は CrewAI 専用で、未インストール時に固定文言だけ返していたため
    フライホイールの「スコア→RAG注入」が非stream経路で死んでいた。
    """
    import main as m

    # 企業情報の取得とレポートの生成の使用量を集めて返す（SOCAIAGENT-555）
    with usage_meter.metering() as meter:
        retrieved, context_source = m._gather_context(request)
        try:
            report = generate_resume_report(
                request, retrieved, context_source, m.RESUME_REVIEW_INPUT_CHAR_LIMIT
            )
        except Exception as exc:
            logger.error("review_resume generate error: %s", exc)
            raise HTTPException(status_code=502, detail="resume review generation failed") from exc
    usage = usage_meter.usage_payload(meter)
    return ReviewResponse(report=report, usage=ESReviewUsage(**usage) if usage else None)
