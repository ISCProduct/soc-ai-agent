"""空白だけの職種・本文と context_type の上限（SOCAIAGENT-773）。"""
import asyncio
from unittest.mock import AsyncMock, MagicMock

import pytest
from fastapi import BackgroundTasks

from tests.async_helpers import constant_embed

from models import CompanyContextRequest, CompanyHintsRequest, CompanyHintsResponse, ESReviewRequest, ReviewRequest


@pytest.mark.parametrize("blank", [" ", "\t\n"])
def test_hints_position_blank_equals_empty(monkeypatch, blank):
    """空白だけの職種は空欄と同じ「一般職」のキャッシュキーになる。"""
    from routers import company as company_router
    import main

    assert CompanyHintsRequest(company_name="a", position=blank).position == ""

    seen: list[tuple] = []

    def capture(*args, **kwargs):
        seen.append(args)
        return "k"

    monkeypatch.setattr(company_router, "build_cache_key", capture)
    monkeypatch.setattr(main, "get_cached_context", AsyncMock(return_value=None))
    monkeypatch.setattr(main, "ALLOW_WEB_SEARCH_FALLBACK", False)
    monkeypatch.setattr(
        main,
        "_parse_hints_from_text",
        lambda *args, **kwargs: CompanyHintsResponse(style_tags=[], top_questions=[]),
    )

    asyncio.run(company_router.company_hints(CompanyHintsRequest(company_name="a", position=blank), BackgroundTasks()))
    asyncio.run(company_router.company_hints(CompanyHintsRequest(company_name="a", position=""), BackgroundTasks()))

    assert len(seen) == 4
    roles_blank = [args[2] for args in seen[:2]]
    roles_empty = [args[2] for args in seen[2:]]
    assert roles_blank == ["一般職", "一般職"]
    assert roles_blank == roles_empty


def test_hints_position_is_stripped():
    request = CompanyHintsRequest(company_name="a", position="  エンジニア  ")
    assert request.position == "エンジニア"


@pytest.mark.parametrize("es_text", ["   ", "\n\t "])
def test_es_review_rejects_blank_text(client, monkeypatch, es_text):
    import main

    mock_review = MagicMock()
    monkeypatch.setattr(main, "_run_es_review", mock_review)

    response = client.post("/es/review", json={"es_text": es_text})

    assert response.status_code == 422
    assert response.json()["detail"][0]["type"] == "value_error"
    assert mock_review.call_count == 0


@pytest.mark.parametrize("resume_text", ["   ", "\n\t "])
def test_resume_review_rejects_blank_text(client, monkeypatch, resume_text):
    import main

    mock_openai = MagicMock()
    # 検証を外すとハンドラまで進む。企業情報の取得は外部 API を呼ばないよう止める。
    monkeypatch.setattr(main, "_gather_context", lambda request: ([], "none"))
    monkeypatch.setattr("services.resume_report.OpenAI", mock_openai)

    response = client.post(
        "/resume/review",
        json={"resume_text": resume_text, "company_name": "a"},
    )

    assert response.status_code == 422
    assert response.json()["detail"][0]["type"] == "value_error"
    assert mock_openai.call_count == 0


def test_text_is_stripped_not_rejected():
    assert ESReviewRequest(es_text="  志望理由  ").es_text == "志望理由"
    assert ReviewRequest(resume_text="  経歴  ", company_name="a").resume_text == "経歴"


def test_context_type_max_length(client):
    # 上限内でも未知の値は general に揃える。長すぎる値だけ 422。
    accepted = CompanyContextRequest(company_name="a", content="本文", context_type="x" * 32)
    assert accepted.context_type == "general"

    response = client.post(
        "/company/context",
        json={"company_name": "a", "content": "本文", "context_type": "x" * 33},
    )
    assert response.status_code == 422
    assert response.json()["detail"][0]["type"] == "string_too_long"


@pytest.mark.parametrize(
    ("raw", "stored"),
    [
        ("   ", "general"),
        ("  Jobs  ", "jobs"),
        ("foo", "general"),
    ],
)
def test_blank_or_unknown_context_type_becomes_general(raw, stored):
    assert CompanyContextRequest(company_name="a", content="本文", context_type=raw).context_type == stored


def test_blank_company_context_content_is_rejected():
    with pytest.raises(ValueError):
        CompanyContextRequest(company_name="a", content="   ")


@pytest.mark.parametrize("context_type", ["jobs", "persona", "general", "job_fetch", "foo"])
def test_context_type_normalizes_to_job_fetch(client, monkeypatch, context_type):
    import main
    from routers import company as company_router

    sources: list[str] = []

    def record_upsert(**kwargs):
        sources.append(kwargs["source"])

    monkeypatch.setattr(main, "embed_texts", constant_embed())
    monkeypatch.setattr(company_router, "upsert_by_doc_type", record_upsert)

    response = client.post(
        "/company/context",
        json={"company_name": "a", "content": "本文", "context_type": context_type},
    )

    expected_type = context_type if context_type in {"jobs", "persona", "general", "job_fetch"} else "general"
    assert response.status_code == 200
    assert response.json()["keys_updated"] == 3
    assert response.json()["context_type"] == expected_type
    assert sources == ["job_fetch", "job_fetch", "job_fetch"]
