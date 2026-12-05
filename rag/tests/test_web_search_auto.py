"""RAG Web Search をモデル判断で実行する契約のテスト。"""
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import main


def _response(text: str, searched: bool, search_status: str = "completed"):
    output = [SimpleNamespace(type="message", content=[])]
    if searched:
        output.insert(0, SimpleNamespace(type="web_search_call", status=search_status))
    return SimpleNamespace(output_text=text, output=output)


def test_web_search_uses_auto_and_returns_text_when_search_was_called(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    client = MagicMock()
    client.responses.create.return_value = _response("検索結果", searched=True)

    with patch("main.OpenAI", return_value=client):
        result = main._web_search_openai("最新情報を調べる")

    assert result == "検索結果"
    request = client.responses.create.call_args.kwargs
    assert request["tool_choice"] == "auto"
    assert "空文字だけを返してください" in request["input"]


def test_web_search_discards_model_text_when_search_was_not_called(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    client = MagicMock()
    client.responses.create.return_value = _response("モデルの記憶による回答", searched=False)

    with patch("main.OpenAI", return_value=client):
        result = main._web_search_openai("最新情報を調べる")

    assert result == ""


def test_web_search_returns_empty_when_search_event_has_no_text(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    client = MagicMock()
    client.responses.create.return_value = _response("", searched=True)

    with patch("main.OpenAI", return_value=client):
        result = main._web_search_openai("最新情報を調べる")

    assert result == ""


def test_web_search_discards_text_when_search_event_did_not_complete(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    client = MagicMock()
    client.responses.create.return_value = _response(
        "検索失敗前の回答", searched=True, search_status="failed"
    )

    with patch("main.OpenAI", return_value=client):
        result = main._web_search_openai("最新情報を調べる")

    assert result == ""


def test_web_search_failure_returns_empty(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")
    client = MagicMock()
    client.responses.create.side_effect = RuntimeError("API failure")

    with patch("main.OpenAI", return_value=client):
        result = main._web_search_openai("最新情報を調べる")

    assert result == ""
