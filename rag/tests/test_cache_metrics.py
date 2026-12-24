"""企業コンテキスト取得経路のヒット率計測（SOCAIAGENT-1038）。

- cache_metrics のカウンタ/率計算
- _gather_context / company_hints がヒット・ミス・Web Search 開始を記録すること
- warm_sibling_collections のノブ（既定オフ＝現状維持）
- /company/cache-metrics エンドポイント
"""
import asyncio
import os
from unittest.mock import patch

import pytest
from fastapi.testclient import TestClient

import main
from models import ReviewRequest
from services import cache, cache_metrics
from services.context import _gather_context
from tests.async_helpers import async_fn_from_sync


@pytest.fixture(autouse=True)
def _reset_metrics():
    cache_metrics.reset()
    yield
    cache_metrics.reset()


def _auth_client():
    return TestClient(main.app, headers={"X-Internal-Token": os.environ["RAG_INTERNAL_TOKEN"]})


def test_record_counts_and_rates():
    cache_metrics.record(cache_metrics.CACHE_HIT, "A社")
    cache_metrics.record(cache_metrics.CACHE_MISS, "B社")
    cache_metrics.record(cache_metrics.CACHE_MISS, "C社")
    cache_metrics.record(cache_metrics.WEB_SEARCH_STARTED, "C社")

    snap = cache_metrics.snapshot()
    assert snap[cache_metrics.CACHE_HIT] == 1
    assert snap[cache_metrics.CACHE_MISS] == 2
    assert snap[cache_metrics.WEB_SEARCH_STARTED] == 1
    assert snap["lookups"] == 3
    # hit 1 / lookups 3, web 1 / lookups 3
    assert snap["hit_rate"] == round(1 / 3, 4)
    assert snap["web_search_rate"] == round(1 / 3, 4)


def test_snapshot_empty_is_zero_not_crash():
    snap = cache_metrics.snapshot()
    assert snap["lookups"] == 0
    assert snap["hit_rate"] == 0.0
    assert snap["web_search_rate"] == 0.0


def test_unknown_event_ignored():
    cache_metrics.record("bogus", "A社")
    assert cache_metrics.snapshot()["lookups"] == 0


def test_gather_context_cache_hit_records_hit_only():
    with patch("main.get_cached_context", return_value=["既存の企業情報"]):
        docs, source = _gather_context(
            ReviewRequest(company_name="テスト株式会社", resume_text="x", job_title="PM")
        )
    assert source == "cache"
    snap = cache_metrics.snapshot()
    assert snap[cache_metrics.CACHE_HIT] == 1
    assert snap[cache_metrics.CACHE_MISS] == 0
    assert snap[cache_metrics.WEB_SEARCH_STARTED] == 0


def _fake_run_async(fn, *args, **kwargs):
    # 取得は空（キャッシュミス）、Web Search は要約を返す。保存・warm は何もしない
    if fn is main._run_web_search_pipeline:
        return "検索で得た企業情報"
    if fn is main.get_cached_context:
        return []
    return None


def test_gather_context_web_search_records_miss_and_started():
    with patch("main.get_cached_context"), \
         patch("main.USE_DEEP_RESEARCH", False), \
         patch("main.ALLOW_WEB_SEARCH_FALLBACK", True), \
         patch("main._run_async", side_effect=_fake_run_async), \
         patch("main.set_cached_context"):
        docs, source = _gather_context(
            ReviewRequest(company_name="テスト株式会社", resume_text="x", job_title="PM")
        )
    assert source == "web_search"
    snap = cache_metrics.snapshot()
    assert snap[cache_metrics.CACHE_HIT] == 0
    assert snap[cache_metrics.CACHE_MISS] == 1
    assert snap[cache_metrics.WEB_SEARCH_STARTED] == 1


def test_gather_context_miss_without_fallback_has_no_web_search():
    with patch("main.get_cached_context", return_value=[]), \
         patch("main.USE_DEEP_RESEARCH", False), \
         patch("main.ALLOW_WEB_SEARCH_FALLBACK", False):
        docs, source = _gather_context(
            ReviewRequest(company_name="テスト株式会社", resume_text="x")
        )
    assert source == "none"
    snap = cache_metrics.snapshot()
    assert snap[cache_metrics.CACHE_MISS] == 1
    assert snap[cache_metrics.WEB_SEARCH_STARTED] == 0


def test_warm_siblings_disabled_by_default(monkeypatch):
    monkeypatch.delenv("RAG_CACHE_WARM_SIBLINGS", raising=False)
    calls = []
    monkeypatch.setattr(cache, "set_cached_context", async_fn_from_sync(lambda *a, **k: calls.append(a)))
    written = asyncio.run(cache.warm_sibling_collections("テスト株式会社", "サマリー", "テスト株式会社"))
    assert written == 0
    assert calls == []


def test_warm_siblings_enabled_writes_two_collections(monkeypatch):
    monkeypatch.setenv("RAG_CACHE_WARM_SIBLINGS", "1")
    calls = []
    monkeypatch.setattr(cache, "get_cached_context", async_fn_from_sync(lambda *a, **k: []))
    monkeypatch.setattr(cache, "set_cached_context", async_fn_from_sync(lambda key, docs, **k: calls.append((key, k.get("doc_type")))))
    written = asyncio.run(cache.warm_sibling_collections("テスト株式会社", "サマリー", "テスト株式会社"))
    assert written == 2
    doc_types = {dt for _, dt in calls}
    assert doc_types == {"company_research", "es_review"}


def test_warm_siblings_does_not_overwrite_existing(monkeypatch):
    monkeypatch.setenv("RAG_CACHE_WARM_SIBLINGS", "1")
    calls = []
    monkeypatch.setattr(cache, "get_cached_context", async_fn_from_sync(lambda *a, **k: ["既存のES添削用要約"]))
    monkeypatch.setattr(cache, "set_cached_context", async_fn_from_sync(lambda *a, **k: calls.append(a)))
    assert asyncio.run(cache.warm_sibling_collections("テスト株式会社", "サマリー", "テスト株式会社")) == 0
    assert calls == []


def test_warm_siblings_empty_summary_is_noop(monkeypatch):
    monkeypatch.setenv("RAG_CACHE_WARM_SIBLINGS", "1")
    calls = []
    monkeypatch.setattr(cache, "set_cached_context", async_fn_from_sync(lambda *a, **k: calls.append(a)))
    assert asyncio.run(cache.warm_sibling_collections("テスト株式会社", "", "テスト株式会社")) == 0
    assert calls == []


def test_cache_metrics_endpoint_returns_snapshot():
    cache_metrics.record(cache_metrics.CACHE_HIT, "A社")
    resp = _auth_client().get("/company/cache-metrics")
    assert resp.status_code == 200
    body = resp.json()
    assert body[cache_metrics.CACHE_HIT] == 1
    assert "hit_rate" in body
    assert "web_search_rate" in body
