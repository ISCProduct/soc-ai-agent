"""Sentry スクラブの単体テスト（#1185）。"""
from __future__ import annotations

from services.sentry_setup import _scrub_event


def test_scrub_event_removes_secrets():
    event = {
        "request": {
            "data": {"resume_text": "秘密"},
            "cookies": {"session": "abc"},
            "query_string": "email=a@b.com",
            "headers": {
                "Authorization": "Bearer secret",
                "Cookie": "a=1",
                "X-Internal-Token": "rag-secret",
                "X-Request-ID": "keep-me",
                "Content-Type": "application/json",
            },
        }
    }
    out = _scrub_event(event, None)
    assert out is not None
    req = out["request"]
    assert "data" not in req
    assert "cookies" not in req
    assert req["query_string"] == ""
    assert "Authorization" not in req["headers"]
    assert "Cookie" not in req["headers"]
    assert "X-Internal-Token" not in req["headers"]
    assert req["headers"]["X-Request-ID"] == "keep-me"


def test_scrub_event_without_request():
    event = {"message": "x"}
    assert _scrub_event(event, None) == event


import pytest

from services.sentry_setup import (
    DEFAULT_TRACES_SAMPLE_RATE,
    _make_traces_sampler,
    _traces_sample_rate_from_env,
)


@pytest.mark.parametrize(
    ("raw", "want"),
    [
        ("", DEFAULT_TRACES_SAMPLE_RATE),
        ("0.25", 0.25),
        ("0", 0.0),
        ("1", 1.0),
        ("abc", DEFAULT_TRACES_SAMPLE_RATE),
        ("1.5", DEFAULT_TRACES_SAMPLE_RATE),
        ("-0.1", DEFAULT_TRACES_SAMPLE_RATE),
    ],
)
def test_traces_sample_rate_from_env(monkeypatch, raw, want):
    monkeypatch.setenv("SENTRY_TRACES_SAMPLE_RATE", raw)
    assert _traces_sample_rate_from_env() == want


@pytest.mark.parametrize(
    ("context", "want"),
    [
        ({"asgi_scope": {"path": "/review"}}, 0.3),
        ({"asgi_scope": {"path": "/healthz"}}, 0.0),
        ({"asgi_scope": {"path": "/health"}}, 0.0),
        ({"asgi_scope": {"path": "/metrics"}}, 0.0),
        # Backend が送ると決めたトレースは続ける（画面で Backend→RAG が繋がる）
        ({"asgi_scope": {"path": "/review"}, "parent_sampled": True}, 1.0),
        ({"asgi_scope": {"path": "/review"}, "parent_sampled": False}, 0.0),
        ({}, 0.3),
    ],
)
def test_traces_sampler(context, want):
    assert _make_traces_sampler(0.3)(context) == want


def test_traces_sampler_rate_zero_ignores_parent():
    # 0 は「止める」設定。上流の sentry-trace が sampled=1 でも送らない
    assert _make_traces_sampler(0.0)({"parent_sampled": True}) == 0.0


def test_scrub_event_also_scrubs_transactions():
    event = {"type": "transaction", "request": {"headers": {"X-Internal-Token": "s"}, "query_string": "token=x"}}
    out = _scrub_event(event, None)
    assert out["request"]["headers"] == {}
    assert out["request"]["query_string"] == ""


@pytest.mark.parametrize(
    ("rag_dsn", "shared_dsn", "want"),
    [
        ("https://rag@example/1", "https://be@example/2", "https://rag@example/1"),
        ("", "https://be@example/2", "https://be@example/2"),
        ("  ", "", None),
    ],
)
def test_init_sentry_prefers_rag_dsn(monkeypatch, rag_dsn, shared_dsn, want):
    import sentry_sdk

    from services.sentry_setup import init_sentry

    monkeypatch.setenv("RAG_SENTRY_DSN", rag_dsn)
    monkeypatch.setenv("SENTRY_DSN", shared_dsn)
    calls = []
    monkeypatch.setattr(sentry_sdk, "init", lambda **kw: calls.append(kw["dsn"]))
    assert init_sentry() is (want is not None)
    assert calls == ([want] if want else [])
