"""面接ヒントの速度改善（SOCAIAGENT-1030）。

- Chroma への書き込みを応答の後（BackgroundTasks）へ回す。書き込みの失敗は応答に影響せずログに残る。
- 結果を（企業名, 職種, 概要）のハッシュでプロセス内に覚え、2回目は AI も Chroma も呼ばない。
- ヒントの AI 呼び出しは 20 秒で打ち切り、再試行しない（Backend の 30 秒より先に終わる）。

企業名・概要はすべて合成データ。
"""
from __future__ import annotations

import logging
import os
import socket
import threading
import time
from unittest.mock import MagicMock, patch

import httpx
import pytest
import uvicorn

import main
from models import CompanyHintsResponse
from services import cache as cache_mod

HINTS = CompanyHintsResponse(style_tags=["深掘り"], top_questions=["志望動機は？"])
EMPTY = CompanyHintsResponse(style_tags=[], top_questions=[])


@pytest.fixture(autouse=True)
def _clear_hints_cache():
    cache_mod.clear_hints_result_cache()
    yield
    cache_mod.clear_hints_result_cache()


def _post(client, company="合成テスト株式会社", position="エンジニア", context="合成の企業概要です。"):
    return client.post("/company/hints", json={
        "company_name": company, "position": position, "company_context": context,
    })


def test_same_input_second_call_skips_llm_and_write(client):
    """同じ（企業名, 職種, 概要）の2回目は AI も書き込みも呼ばず cached=True で返す。"""
    with patch("main._parse_hints_from_text", return_value=HINTS) as parse, \
         patch("main.set_cached_context") as write, \
         patch("main.get_cached_context") as read:
        first = _post(client)
        second = _post(client)

    assert first.status_code == second.status_code == 200
    assert first.json()["cached"] is False
    assert second.json() == {**HINTS.model_dump(), "cached": True}
    assert parse.call_count == 1
    assert write.call_count == 1
    read.assert_not_called()


def test_cached_hit_returns_copy(client):
    """覚えた結果を返すときに cached=True を立てても、覚えている側は書き換えない。"""
    with patch("main._parse_hints_from_text", return_value=HINTS.model_copy()), \
         patch("main.set_cached_context"):
        _post(client)
        _post(client)
    key = cache_mod.hints_result_key("合成テスト株式会社", "エンジニア", "合成の企業概要です。")
    assert cache_mod._hints_results[key][1].cached is False


@pytest.mark.parametrize(("second_kwargs", "label"), [
    ({"context": "別の合成概要です。"}, "概要が変わる"),
    ({"position": "営業"}, "職種が変わる"),
    ({"company": "合成テスト株式会社B"}, "企業名が変わる"),
])
def test_different_input_is_different_key(client, second_kwargs, label):
    with patch("main._parse_hints_from_text", return_value=HINTS) as parse, \
         patch("main.set_cached_context"):
        _post(client)
        _post(client, **second_kwargs)
    assert parse.call_count == 2, label


def test_empty_result_is_not_remembered(client):
    """空のヒント（失敗・打ち切り）は覚えない。再読み込みで取り直せる。"""
    with patch("main._parse_hints_from_text", return_value=EMPTY) as parse, \
         patch("main.set_cached_context"):
        _post(client)
        resp = _post(client)
    assert resp.json()["cached"] is False
    assert parse.call_count == 2


def test_no_context_path_is_remembered(client):
    """概要なし（Chroma 検索）の経路も覚え、2回目は Chroma を見ない。"""
    with patch("main.get_cached_context", return_value=["合成の面接情報"]) as read, \
         patch("main._parse_hints_from_text", return_value=HINTS) as parse:
        first = _post(client, context="")
        second = _post(client, context="")
    assert first.json()["cached"] is True  # Chroma から作った結果（従来どおり）
    assert second.json()["cached"] is True
    assert read.call_count == 1
    assert parse.call_count == 1
    # AI の戻り値（ここでは共有の定数）を書き換えない
    assert HINTS.cached is False


def test_key_uses_company_name_before_sanitize(client):
    """サニタイズ後に同じ名前になる企業でも、元の名前が違えば別キー（#938 と同じ）。"""
    with patch("main._parse_hints_from_text", return_value=HINTS) as parse, \
         patch("main.set_cached_context"):
        _post(client, company="ＡＢＣ合成商事")
        resp = _post(client, company="ABC合成商事")
    assert resp.json()["cached"] is False
    assert parse.call_count == 2


def test_lru_evicts_oldest(monkeypatch):
    monkeypatch.setattr(cache_mod, "_HINTS_CACHE_MAX", 2)
    for name in ("A", "B", "C"):
        cache_mod.put_hints_result(name, HINTS)
    assert cache_mod.get_hints_result("A") is None
    assert cache_mod.get_hints_result("B") is not None
    assert cache_mod.get_hints_result("C") is not None


def test_lru_get_refreshes_order(monkeypatch):
    monkeypatch.setattr(cache_mod, "_HINTS_CACHE_MAX", 2)
    cache_mod.put_hints_result("A", HINTS)
    cache_mod.put_hints_result("B", HINTS)
    assert cache_mod.get_hints_result("A") is not None  # A を新しくする
    cache_mod.put_hints_result("C", HINTS)
    assert cache_mod.get_hints_result("A") is not None
    assert cache_mod.get_hints_result("B") is None


def test_lru_expires_after_ttl(monkeypatch):
    now = [1000.0]
    monkeypatch.setattr(cache_mod.time, "monotonic", lambda: now[0])
    cache_mod.put_hints_result("A", HINTS)
    now[0] += cache_mod._HINTS_CACHE_TTL_SEC - 1
    assert cache_mod.get_hints_result("A") is not None
    now[0] += 2
    assert cache_mod.get_hints_result("A") is None
    assert "A" not in cache_mod._hints_results


def test_key_is_fixed_length_hash():
    """キーは SHA-256。長い企業名・概要でも固定長で、入力そのものを持たない。"""
    key = cache_mod.hints_result_key("合成" * 500, "エンジニア", "概要" * 5000)
    assert len(key) == 64
    assert "合成" not in key
    # 区切り文字をまたいだ組み合わせが衝突しない
    assert cache_mod.hints_result_key("a", "b", "c") != cache_mod.hints_result_key("a\x00b", "", "c")


def test_write_runs_after_llm(client):
    """書き込みは AI の後（応答を作った後）に走る。"""
    order: list[str] = []
    with patch("main._parse_hints_from_text", side_effect=lambda *a: order.append("llm") or HINTS), \
         patch("main.set_cached_context", side_effect=lambda *a, **k: order.append("write")):
        resp = _post(client)
    assert resp.status_code == 200
    assert order == ["llm", "write"]


def test_write_failure_does_not_affect_response_and_is_logged(client, caplog):
    """書き込みが例外を投げても応答は 200 で同じ中身。失敗はログに残る。"""
    with patch("main._parse_hints_from_text", return_value=HINTS), \
         patch("main.set_cached_context", side_effect=RuntimeError("chroma down")), \
         caplog.at_level(logging.INFO, logger="main"):
        resp = _post(client)
    assert resp.status_code == 200
    assert resp.json()["style_tags"] == HINTS.style_tags
    failed = [r for r in caplog.records if r.getMessage().startswith("hints bg write failed")]
    assert len(failed) == 1
    assert failed[0].levelno == logging.ERROR
    # 概要の本文はログに出さない
    assert all("合成の企業概要" not in r.getMessage() for r in caplog.records)


def test_chroma_write_failure_inside_set_cached_context_is_logged(client, caplog):
    """実際の set_cached_context の中で Chroma が落ちても応答は 200 で、失敗はログに残る。"""
    with patch("main._parse_hints_from_text", return_value=HINTS), \
         patch("services.cache.split_and_embed", side_effect=RuntimeError("embed down")), \
         caplog.at_level(logging.INFO, logger="main"):
        resp = _post(client)
    assert resp.status_code == 200
    assert any(r.getMessage().startswith("chromadb set failed") for r in caplog.records)
    assert any(r.getMessage().startswith("hints bg write ms=") for r in caplog.records)


def test_done_log_line(client, caplog):
    with patch("main._parse_hints_from_text", return_value=HINTS), \
         patch("main.set_cached_context"), \
         caplog.at_level(logging.INFO, logger="main"):
        _post(client)
        _post(client)
    done = [r.getMessage() for r in caplog.records if r.getMessage().startswith("hints done")]
    assert len(done) == 2
    assert "lru_hit=False context=True" in done[0]
    assert "lru_hit=True context=True" in done[1]


def _free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def test_write_runs_even_if_client_disconnects():
    """呼び出し元（Backend）が応答前に切断しても、応答の後の書き込みは走る。

    Starlette の版によっては切断で BackgroundTasks が流れない挙動があったので、実サーバーで守る。
    """
    written = threading.Event()

    def slow_parse(*_args):
        time.sleep(0.8)
        return HINTS

    port = _free_port()
    server = uvicorn.Server(uvicorn.Config(main.app, host="127.0.0.1", port=port, log_level="warning"))
    thread = threading.Thread(target=server.run, daemon=True)
    with patch("main._parse_hints_from_text", side_effect=slow_parse), \
         patch("main.set_cached_context", side_effect=lambda *a, **k: written.set()):
        thread.start()
        try:
            deadline = time.monotonic() + 10
            while not server.started and time.monotonic() < deadline:
                time.sleep(0.05)
            assert server.started
            with pytest.raises(httpx.ReadTimeout):
                httpx.post(
                    f"http://127.0.0.1:{port}/company/hints",
                    headers={"X-Internal-Token": os.environ["RAG_INTERNAL_TOKEN"]},
                    json={"company_name": "合成テスト株式会社", "position": "", "company_context": "合成の概要"},
                    timeout=0.2,
                )
            assert written.wait(5), "切断後に書き込みが走らなかった"
        finally:
            server.should_exit = True
            thread.join(5)


def test_parse_uses_short_timeout_without_retry(monkeypatch):
    """ヒントの AI は 20 秒で打ち切り、再試行しない（Backend の 30 秒より先に終わる）。"""
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    mock_client = MagicMock()
    mock_client.chat.completions.create.return_value = MagicMock(
        choices=[MagicMock(message=MagicMock(content='{"style_tags": ["a"], "top_questions": ["b"]}'))],
    )
    with patch("main.OpenAI", return_value=mock_client) as openai_cls:
        main._parse_hints_from_text("合成テスト株式会社", "エンジニア", "合成の概要")
    assert openai_cls.call_args.kwargs["timeout"] == 20
    assert openai_cls.call_args.kwargs["max_retries"] == 0


def test_llm_timeout_returns_empty_and_is_not_remembered(client, monkeypatch):
    """AI がタイムアウトしたら空のヒントを返し、覚えない（次は取り直す）。"""
    import openai

    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    mock_client = MagicMock()
    mock_client.chat.completions.create.side_effect = openai.APITimeoutError(request=httpx.Request("POST", "http://x"))
    with patch("main.OpenAI", return_value=mock_client), patch("main.set_cached_context"):
        first = _post(client)
        _post(client)
    assert first.status_code == 200
    assert first.json() == {**EMPTY.model_dump(), "cached": False}
    assert mock_client.chat.completions.create.call_count == 2
