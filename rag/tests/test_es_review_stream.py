"""ES添削ストリーム（評価を改善文より先に返す / SOCAIAGENT-1041）。"""
import asyncio
import json
from unittest.mock import MagicMock, patch

from fastapi import HTTPException

from models import ESReviewResponse, ESReviewUsage
from routers.es import ES_REVIEW_IMPROVE_ERROR_MESSAGE, ES_REVIEW_STREAM_ERROR_MESSAGE, es_review_stream


def _collect_sse(response) -> list[dict]:
    async def _consume() -> list[dict]:
        events: list[dict] = []
        async for raw in response.body_iterator:
            text = raw if isinstance(raw, str) else raw.decode()
            for line in text.splitlines():
                if line.startswith("data: "):
                    events.append(json.loads(line[6:]))
        return events

    return asyncio.run(_consume())


def _evaluation_partial() -> ESReviewResponse:
    return ESReviewResponse(
        specificity_score=7,
        star_score=6,
        company_fit_score=None,
        length_balance_score=5,
        feedback="評価だけ",
        improved_text="",
        company_context_source="none",
        usage=ESReviewUsage(prompt_tokens=1, completion_tokens=2, calls=1, by_model=[]),
    )


def _final_response() -> ESReviewResponse:
    return ESReviewResponse(
        specificity_score=7,
        star_score=6,
        company_fit_score=None,
        length_balance_score=5,
        feedback="評価だけ",
        improved_text="改善後",
        company_context_source="none",
        improved_text_length=3,
        usage=ESReviewUsage(prompt_tokens=10, completion_tokens=20, calls=2, by_model=[]),
    )


@patch("routers.es._es_review_context")
@patch("main._iter_es_review")
def test_stream_sends_evaluation_then_complete(mock_iter, mock_ctx, monkeypatch):
    from models import ESReviewRequest

    mock_ctx.return_value = MagicMock(context_docs=[], safe_company_name="", context_source="none")

    def fake_iter(**_kwargs):
        yield "evaluation", _evaluation_partial()
        return _final_response()

    mock_iter.side_effect = fake_iter
    monkeypatch.setenv("OPENAI_API_KEY", "test-key")

    req = ESReviewRequest(es_text="学生時代に力を入れたことは、プログラミングです。")
    events = _collect_sse(es_review_stream(req))

    assert [e["type"] for e in events] == ["evaluation", "complete"]
    assert events[0]["result"]["feedback"] == "評価だけ"
    assert events[0]["result"]["improved_text"] == ""
    assert "usage" not in events[0]["result"]
    assert events[1]["result"]["improved_text"] == "改善後"
    assert events[1]["usage"]["calls"] == 2


@patch("routers.es._es_review_context")
@patch("main._iter_es_review")
def test_stream_improve_failure_after_evaluation(mock_iter, mock_ctx, monkeypatch):
    from models import ESReviewRequest

    mock_ctx.return_value = MagicMock(context_docs=[], safe_company_name="", context_source="none")

    def fake_iter(**_kwargs):
        yield "evaluation", _evaluation_partial()
        raise HTTPException(status_code=500, detail="ES review failed")

    mock_iter.side_effect = fake_iter
    monkeypatch.setenv("OPENAI_API_KEY", "test-key")

    events = _collect_sse(es_review_stream(ESReviewRequest(es_text="学生時代に力を入れたことは、プログラミングです。")))

    assert events[-1]["type"] == "improve_error"
    assert events[-1]["message"] == ES_REVIEW_IMPROVE_ERROR_MESSAGE


@patch("routers.es._es_review_context")
@patch("main._iter_es_review")
def test_stream_failure_before_evaluation(mock_iter, mock_ctx, monkeypatch):
    from models import ESReviewRequest

    mock_ctx.return_value = MagicMock(context_docs=[], safe_company_name="", context_source="none")

    def fake_iter(**_kwargs):
        raise HTTPException(status_code=500, detail="ES review failed")
        yield "evaluation", _evaluation_partial()  # pragma: no cover

    mock_iter.side_effect = fake_iter
    monkeypatch.setenv("OPENAI_API_KEY", "test-key")

    events = _collect_sse(es_review_stream(ESReviewRequest(es_text="学生時代に力を入れたことは、プログラミングです。")))

    assert events == [{"type": "error", "message": ES_REVIEW_STREAM_ERROR_MESSAGE}]

@patch("routers.es._es_review_context")
@patch("main._iter_es_review")
def test_stream_sends_keepalive_before_slow_evaluation(mock_iter, mock_ctx, monkeypatch):
    """評価が長引いても、最初の evaluation より前にコメント行のハートビートを送る（Backend の無通信切断を防ぐ）。"""
    import time

    from models import ESReviewRequest

    monkeypatch.setattr("routers.es.ES_REVIEW_KEEPALIVE_SEC", 0.05)
    mock_ctx.return_value = MagicMock(context_docs=[], safe_company_name="", context_source="none")

    def fake_iter(**_kwargs):
        time.sleep(0.3)
        yield "evaluation", _evaluation_partial()
        return _final_response()

    mock_iter.side_effect = fake_iter
    monkeypatch.setenv("OPENAI_API_KEY", "test-key")

    async def _consume() -> list[str]:
        response = es_review_stream(ESReviewRequest(es_text="学生時代に力を入れたことは、プログラミングです。"))
        return [raw if isinstance(raw, str) else raw.decode() async for raw in response.body_iterator]

    chunks = asyncio.run(_consume())
    first_eval = next(i for i, c in enumerate(chunks) if '"evaluation"' in c)
    assert ": keepalive\n\n" in chunks[:first_eval]
    assert '"complete"' in chunks[-1]
