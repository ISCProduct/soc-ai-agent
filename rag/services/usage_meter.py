"""1リクエストで RAG が使った OpenAI の使用量を集める（SOCAIAGENT-555）。

RAG は api_call_logs を持たないので、Web Search・要約・検索クエリの生成のトークンを
リクエストごとに集めて応答の usage に載せ、Backend が機能別のコストへ記録する（ES 添削の #1533 と同じ形）。

- エンドポイントは ``with metering() as meter:`` の中で処理し、最後に ``meter.by_model()`` を応答に載せる
- OpenAI を呼ぶところは ``record(resp.usage, model)`` を呼ぶ。metering の外（バッチなど）では何もしない
- スレッドプールで動かす処理は ``bind(fn, *args)`` で包む。contextvars はスレッドプールへ自動では引き継がれないため
"""
from __future__ import annotations

import contextvars
import functools
import threading
from contextlib import contextmanager
from typing import Any, Callable, Dict, Iterator, List, Optional


class UsageMeter:
    """モデルごとのトークンと呼び出し回数。複数のスレッドから足されるのでロックで守る。"""

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._by_model: Dict[str, Dict[str, int]] = {}

    def add(self, model: str, prompt_tokens: int, completion_tokens: int, web_search_calls: int = 0) -> None:
        with self._lock:
            row = self._by_model.setdefault(
                model or "", {"prompt_tokens": 0, "completion_tokens": 0, "calls": 0, "web_search_calls": 0}
            )
            row["prompt_tokens"] += max(prompt_tokens, 0)
            row["completion_tokens"] += max(completion_tokens, 0)
            row["calls"] += 1
            row["web_search_calls"] += max(web_search_calls, 0)

    def by_model(self) -> List[Dict[str, Any]]:
        """モデル名の順に並べた内訳（ESReviewModelUsage と同じ項目）。"""
        with self._lock:
            return [{"model": model, **row} for model, row in sorted(self._by_model.items())]

    def is_empty(self) -> bool:
        with self._lock:
            return not self._by_model


_current: contextvars.ContextVar[Optional[UsageMeter]] = contextvars.ContextVar("rag_usage_meter", default=None)


@contextmanager
def metering() -> Iterator[UsageMeter]:
    """この中で記録した使用量を集める。入れ子にしたときは内側に集める。

    StreamingResponse の generator は消費側（asyncio.run 等）で Context が
    切り替わることがある。yield をまたいだ reset が ValueError になるので、
    そのときは握りつぶす（SOCAIAGENT-1041）。
    """
    meter = UsageMeter()
    token = _current.set(meter)
    try:
        yield meter
    finally:
        try:
            _current.reset(token)
        except ValueError:
            # Token を作った Context と reset する Context が違う
            pass


def _as_int(value: Any) -> int:
    try:
        return int(value or 0)
    except (TypeError, ValueError):
        return 0


def record(usage: Any, model: str, web_search_calls: int = 0) -> None:
    """OpenAI の応答の usage を、今の metering に足す。metering の外・usage が無いときは何もしない。

    Chat Completions は prompt_tokens / completion_tokens、Responses API は input_tokens / output_tokens を持つ。
    web_search_calls は web_search ツールを使った回数（トークンとは別に1回ごとのツール料がかかる。#1124）。
    記録に失敗しても本来の処理を止めない。
    """
    meter = _current.get()
    if meter is None or usage is None:
        return
    try:
        prompt = _as_int(getattr(usage, "prompt_tokens", None) or getattr(usage, "input_tokens", None))
        completion = _as_int(getattr(usage, "completion_tokens", None) or getattr(usage, "output_tokens", None))
        meter.add(model, prompt, completion, web_search_calls)
    except Exception:  # noqa: BLE001 - 使用量の記録で本来の処理を落とさない
        return


def bind(fn: Callable[..., Any], *args: Any) -> Callable[[], Any]:
    """今の文脈（集めている metering）を引き継いでスレッドプールで動かせる形に包む。

    ``loop.run_in_executor(executor, bind(fn, a, b))`` / ``pool.submit(bind(fn, a, b))`` のように使う。
    呼び出しごとに文脈を写すので、同じ文脈を複数のスレッドで同時に使ってよい。
    """
    ctx = contextvars.copy_context()
    return functools.partial(ctx.run, fn, *args)


def record_to(meter: Optional[UsageMeter], usage: Any, model: str) -> None:
    """metering の外（ストリームの生成など、文脈が切れた後）で、決まった meter に足す。"""
    if meter is None:
        return
    token = _current.set(meter)
    try:
        record(usage, model)
    finally:
        _current.reset(token)


def usage_payload(meter: UsageMeter) -> Optional[Dict[str, Any]]:
    """応答の usage（ESReviewUsage と同じ形）。何も記録していなければ None（応答に載せない）。

    Backend は by_model があればモデルごとに api_call_logs へ記録する（ES 添削の consumeRAGUsage と同じ）。
    合計と model は、内訳を読まない受け手のために残す（model は内訳の先頭）。
    """
    rows = meter.by_model()
    if not rows:
        return None
    return {
        "model": rows[0]["model"],
        "prompt_tokens": sum(r["prompt_tokens"] for r in rows),
        "completion_tokens": sum(r["completion_tokens"] for r in rows),
        "calls": sum(r["calls"] for r in rows),
        "web_search_calls": sum(r["web_search_calls"] for r in rows),
        "by_model": rows,
    }

