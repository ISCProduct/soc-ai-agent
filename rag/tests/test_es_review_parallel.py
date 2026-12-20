"""ES 添削で評価と最初の改善文を同時に呼ぶ（SOCAIAGENT-1027）。

- 改善文は評価の完了を待たずに始まる
- 使用量の集計は複数スレッドから足しても漏れない
- 失敗時の応答は直列のときと同じ（評価の例外が優先）。改善文の終了を待ってから返す
- ログ・使用量の文脈（contextvars）を改善文のスレッドへ引き継ぐ
"""
import contextvars
import json
import logging
import sys
import threading
from unittest.mock import MagicMock, patch

import pytest
from fastapi import HTTPException

from services.es_review import _INVALID_REVIEW_OUTPUT_MESSAGE, _run_es_review, _UsageTally

_REVIEW = {
    "specificity_score": 7,
    "star_score": 6,
    "company_fit_score": None,
    "length_balance_score": 5,
    "feedback": "具体性を高めましょう",
    "feedback_items": [],
    "company_strategy": None,
}
_IMPROVED = {"improved_text": "改善後の文章。具体的な行動を書き足した。", "star": {}}


def _response(payload) -> MagicMock:
    content = payload if isinstance(payload, str) else json.dumps(payload, ensure_ascii=False)
    return MagicMock(
        choices=[MagicMock(message=MagicMock(content=content), finish_reason="stop")],
        usage=MagicMock(prompt_tokens=10, completion_tokens=20),
    )


def _client(on_review, on_improved) -> MagicMock:
    def create(**kwargs):
        user = next(m["content"] for m in kwargs["messages"] if m["role"] == "user")
        return on_improved() if '"improved_text"' in user else on_review()

    client = MagicMock()
    client.chat.completions.create.side_effect = create
    return client


def _run(client):
    with patch("main.OpenAI", return_value=client):
        return _run_es_review(
            es_text="学生時代に力を入れたことは、", question_type="自己PR", company_name="", context_docs=[]
        )


@pytest.fixture(autouse=True)
def _key(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")


def test_improved_call_starts_before_review_finishes():
    """評価の応答を返す前に改善文の呼び出しが始まる（直列なら評価の中で待ち続けて落ちる）。"""
    improved_started = threading.Event()
    seen = {}

    def on_review():
        seen["overlapped"] = improved_started.wait(timeout=5)
        return _response(_REVIEW)

    def on_improved():
        improved_started.set()
        return _response(_IMPROVED)

    result = _run(_client(on_review, on_improved))

    assert seen["overlapped"] is True
    assert result.improved_text == _IMPROVED["improved_text"]
    assert result.usage.calls == 2


def test_context_is_carried_into_improved_thread():
    """ログの trace_id や使用量の集計は contextvars に載っている。改善文のスレッドでも読める。"""
    var = contextvars.ContextVar("test_es_parallel", default="unset")
    seen = {}

    def on_improved():
        seen["value"] = var.get()
        return _response(_IMPROVED)

    token = var.set("request-1")
    try:
        _run(_client(lambda: _response(_REVIEW), on_improved))
    finally:
        var.reset(token)

    assert seen["value"] == "request-1"


def test_review_failure_wins_and_waits_for_improved():
    """両方失敗したら評価の応答（422 の固定文言）を返す。返す前に改善文の呼び出しは終わっている。"""
    events = []
    review_done = threading.Event()

    def on_review():
        review_done.set()
        return _response("{broken")

    def on_improved():
        # 評価が先に失敗し終えてから改善文が終わるようにする（待たない実装なら順序が逆になる）
        review_done.wait(timeout=5)
        events.append("improved_finished")
        raise RuntimeError("improved failed")

    with pytest.raises(HTTPException) as exc_info:
        _run(_client(on_review, on_improved))
    events.append("returned")

    assert exc_info.value.status_code == 422
    assert exc_info.value.detail == _INVALID_REVIEW_OUTPUT_MESSAGE
    # 応答の後にスレッドが LLM を呼び続けない
    assert events == ["improved_finished", "returned"]


def test_improved_failure_returns_500_without_es_text(caplog):
    """評価が成功して改善文が失敗したら、直列のときと同じ 500 にする。ES 本文はログにも応答にも出さない。"""
    leaked = "合成の秘密テキスト（改善文の例外に入った本文）"

    def on_improved():
        raise RuntimeError(leaked)

    caplog.set_level(logging.DEBUG)
    with pytest.raises(HTTPException) as exc_info:
        _run(_client(lambda: _response(_REVIEW), on_improved))

    assert exc_info.value.status_code == 500
    assert exc_info.value.detail == "ES review failed"
    assert leaked not in caplog.text


def test_usage_tally_counts_every_add_from_many_threads():
    """複数スレッドから同時に足しても、合計とモデル別の内訳が合う。"""
    # スレッドの切り替えを細かくして、ロックが無いときの取りこぼしを起こしやすくする
    previous = sys.getswitchinterval()
    sys.setswitchinterval(1e-6)
    try:
        tally = _UsageTally("gpt-4o")
        usage = MagicMock(prompt_tokens=3, completion_tokens=5)
        threads, per_thread = 8, 2000
        start = threading.Barrier(threads)

        def work(model):
            start.wait()
            for _ in range(per_thread):
                tally.add(usage, model)

        workers = [
            threading.Thread(target=work, args=("gpt-4o" if i % 2 else "gpt-4o-mini",)) for i in range(threads)
        ]
        for w in workers:
            w.start()
        for w in workers:
            w.join()
    finally:
        sys.setswitchinterval(previous)

    total = threads * per_thread
    result = tally.to_model()
    assert result.calls == total
    assert result.prompt_tokens == 3 * total
    assert result.completion_tokens == 5 * total
    by_model = {u.model: u for u in result.by_model}
    assert by_model["gpt-4o"].calls == by_model["gpt-4o-mini"].calls == total // 2
    assert by_model["gpt-4o-mini"].completion_tokens == 5 * total // 2
