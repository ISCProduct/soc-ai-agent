"""RAG の Web Search・要約の使用量を集めて返す（SOCAIAGENT-555）。"""
import asyncio
import json
from concurrent.futures import ThreadPoolExecutor
from types import SimpleNamespace
from unittest.mock import patch

import pytest

from services import usage_meter


def _chat_usage(prompt, completion):
    return SimpleNamespace(prompt_tokens=prompt, completion_tokens=completion)


def _responses_usage(inp, out):
    return SimpleNamespace(input_tokens=inp, output_tokens=out)


def test_record_outside_metering_is_noop():
    usage_meter.record(_chat_usage(10, 5), "m")  # 例外にならない


@pytest.mark.parametrize("usage, want", [
    (_chat_usage(10, 5), (10, 5)),            # Chat Completions
    (_responses_usage(30000, 800), (30000, 800)),  # Responses API（Web Search）
    (None, None),                              # usage が無い応答
    (SimpleNamespace(), (0, 0)),               # 項目が無い
])
def test_record_reads_both_api_shapes(usage, want):
    with usage_meter.metering() as meter:
        usage_meter.record(usage, "gpt-x")
    rows = meter.by_model()
    if want is None:
        assert rows == []
    else:
        assert rows == [{"model": "gpt-x", "prompt_tokens": want[0], "completion_tokens": want[1], "calls": 1,
                         "web_search_calls": 0}]


def test_bind_carries_meter_into_thread_pool_and_event_loop():
    """スレッドプール（run_in_executor・submit）と _run_async の中の呼び出しも同じ meter に集まる。"""

    def call(i):
        usage_meter.record(_responses_usage(100, 10), "web", web_search_calls=1)
        return i

    async def pipeline(executor):
        loop = asyncio.get_event_loop()
        return await asyncio.gather(*[loop.run_in_executor(executor, usage_meter.bind(call, i)) for i in range(3)])

    with usage_meter.metering() as meter:
        with ThreadPoolExecutor(max_workers=3) as pool:
            # ES 添削の2観点と同じく、スレッドごとに asyncio.run し、その中でスレッドプールを使う
            futures = [pool.submit(usage_meter.bind(asyncio.run, pipeline(ThreadPoolExecutor(max_workers=3))))
                       for _ in range(2)]
            for f in futures:
                f.result()

    assert meter.by_model() == [
        {"model": "web", "prompt_tokens": 600, "completion_tokens": 60, "calls": 6, "web_search_calls": 6}
    ]


def test_without_bind_thread_pool_calls_are_not_collected():
    """bind で包まないと、スレッドプールの呼び出しは集まらない（包む理由の確認）。"""
    with usage_meter.metering() as meter:
        with ThreadPoolExecutor(max_workers=1) as pool:
            pool.submit(usage_meter.record, _chat_usage(1, 1), "m").result()
    assert meter.is_empty()


def test_usage_payload_totals_and_by_model():
    meter = usage_meter.UsageMeter()
    meter.add("b-model", 10, 1)
    meter.add("a-model", 20, 2, web_search_calls=1)
    meter.add("a-model", 5, 1)
    assert usage_meter.usage_payload(meter) == {
        "model": "a-model",
        "prompt_tokens": 35,
        "completion_tokens": 4,
        "calls": 3,
        "web_search_calls": 1,
        "by_model": [
            {"model": "a-model", "prompt_tokens": 25, "completion_tokens": 3, "calls": 2, "web_search_calls": 1},
            {"model": "b-model", "prompt_tokens": 10, "completion_tokens": 1, "calls": 1, "web_search_calls": 0},
        ],
    }
    assert usage_meter.usage_payload(usage_meter.UsageMeter()) is None


def test_web_search_pipeline_records_queries_search_and_summary(monkeypatch):
    """企業情報の取得の手順（クエリの生成・Web Search・要約）の使用量が、呼び出し元の meter に集まる。"""
    import main as m

    monkeypatch.setenv("OPENAI_API_KEY", "test-key")

    class FakeClient:
        def __init__(self, *a, **kw):
            self.chat = SimpleNamespace(completions=SimpleNamespace(create=self._chat))
            self.responses = SimpleNamespace(create=self._responses)

        def _chat(self, **kw):
            content = json.dumps({"queries": ["q1", "q2"]}) if kw.get("response_format") else "要約"
            return SimpleNamespace(
                choices=[SimpleNamespace(message=SimpleNamespace(content=content))],
                usage=_chat_usage(100, 20),
            )

        def _responses(self, **kw):
            return SimpleNamespace(output_text="検索結果 " + kw["input"],
                output=[SimpleNamespace(type="web_search_call", status="completed")], usage=_responses_usage(30000, 500))

    monkeypatch.setattr(m, "OpenAI", FakeClient)
    with patch("services.research.query_cache") as qc:
        qc.get.return_value = None
        qc.get_cached.return_value = None
        with usage_meter.metering() as meter:
            summary = m._run_async(m._run_web_search_pipeline, "テスト株式会社", "エンジニア")

    assert summary
    rows = meter.by_model()
    # 偽のクライアントはどの呼び出しも同じモデル。クエリの生成1回 + Web Search 2回（クエリの数）+ 要約1回
    assert sum(r["calls"] for r in rows) == 4
    # ツール料がかかるのは Web Search の2回だけ
    assert sum(r["web_search_calls"] for r in rows) == 2
    assert sum(r["prompt_tokens"] for r in rows) == 100 + 30000 * 2 + 100


def test_es_review_usage_merges_research_rows_by_model():
    """ES 添削の usage に企業情報の取得の分を足すとき、同じモデルは1行にまとめる（#2852 のレビュー）。"""
    from models import ESReviewModelUsage, ESReviewResponse, ESReviewUsage
    from routers.es import _with_research_usage

    response = ESReviewResponse.model_construct(usage=ESReviewUsage(
        model="gpt-4o-mini", prompt_tokens=100, completion_tokens=10, calls=1,
        by_model=[ESReviewModelUsage(model="gpt-4o-mini", prompt_tokens=100, completion_tokens=10, calls=1)],
    ))
    meter = usage_meter.UsageMeter()
    meter.add("gpt-4o-mini", 30000, 500, web_search_calls=1)
    meter.add("gpt-4.1-mini", 200, 50)

    usage = _with_research_usage(response, meter).usage

    rows = {r.model: r for r in usage.by_model}
    assert len(usage.by_model) == 2
    assert (rows["gpt-4o-mini"].prompt_tokens, rows["gpt-4o-mini"].calls, rows["gpt-4o-mini"].web_search_calls) == (30100, 2, 1)
    assert rows["gpt-4.1-mini"].calls == 1
    assert (usage.prompt_tokens, usage.calls, usage.web_search_calls) == (30300, 3, 1)
