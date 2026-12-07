"""/health・/healthz の vector_store.detail に、接続先と例外の本文を出さない（SOCAIAGENT-772）。"""
import logging
from unittest.mock import MagicMock

import pytest

import vector_store as vs

_HOST_TEXT = "HTTPConnectionPool(host='chroma', port=8000): Max retries exceeded"
_PATH_TEXT = "[Errno 13] Permission denied: '/app/chroma_db/chroma.sqlite3'"


@pytest.fixture(autouse=True)
def _no_openai(monkeypatch):
    # OpenAI 側の状態に左右されないようにする（鍵が無くても detail の検査には関係しない）
    monkeypatch.delenv("OPENAI_API_KEY", raising=False)


def test_connection_error_returns_only_exception_type(client, monkeypatch):
    monkeypatch.setattr(vs, "get_chroma_client", MagicMock(side_effect=ValueError(_HOST_TEXT)))
    res = client.get("/health")
    assert res.json()["vector_store"] == {"ok": False, "detail": "ValueError"}
    assert "host='chroma'" not in res.text
    assert "8000" not in res.text


def test_list_collections_error_does_not_leak_path(client, monkeypatch):
    fake = MagicMock()
    fake.list_collections.side_effect = OSError(_PATH_TEXT)
    monkeypatch.setattr(vs, "get_chroma_client", lambda: fake)
    res = client.get("/health")
    assert res.json()["vector_store"] == {"ok": False, "detail": "OSError"}
    assert "/app/chroma_db" not in res.text


def test_exception_body_goes_to_log(client, monkeypatch, caplog):
    monkeypatch.setattr(vs, "get_chroma_client", MagicMock(side_effect=ValueError(_HOST_TEXT)))
    with caplog.at_level(logging.WARNING, logger="rag-review"):
        client.get("/health")
    assert any("chroma ping failed" in r.getMessage() and "port=8000" in r.getMessage() for r in caplog.records)


def test_success_detail_hides_http_backend(client, monkeypatch):
    monkeypatch.setattr(vs, "get_chroma_client", lambda: MagicMock())
    monkeypatch.setattr(vs, "CHROMA_HOST", "chroma")
    monkeypatch.setattr(vs, "CHROMA_PORT", 8000)
    res = client.get("/health")
    assert res.json()["vector_store"] == {"ok": True, "detail": "chromadb http"}
    assert "chroma:8000" not in res.text


def test_success_detail_hides_persistent_path(client, monkeypatch):
    monkeypatch.setattr(vs, "get_chroma_client", lambda: MagicMock())
    monkeypatch.setattr(vs, "CHROMA_HOST", "")
    monkeypatch.setattr(vs, "CHROMA_DATA_DIR", "/app/chroma_db")
    res = client.get("/health")
    assert res.json()["vector_store"] == {"ok": True, "detail": "chromadb persistent"}
    assert "/app/chroma_db" not in res.text


def test_healthz_is_503_when_chroma_down(client, monkeypatch):
    monkeypatch.setattr(vs, "get_chroma_client", MagicMock(side_effect=ValueError(_HOST_TEXT)))
    res = client.get("/healthz")
    assert res.status_code == 503
    assert res.json()["vector_store"] == {"ok": False, "detail": "ValueError"}


def test_describe_backend_unchanged(monkeypatch):
    monkeypatch.setattr(vs, "CHROMA_HOST", "chroma")
    monkeypatch.setattr(vs, "CHROMA_PORT", 8000)
    assert "http://chroma:8000" in vs.describe_backend()
