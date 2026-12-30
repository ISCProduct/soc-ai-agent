"""Chroma への HTTP 呼び出しのタイムアウト（SOCAIAGENT-1075）。

テストの chromadb はスタブなので、HttpClient の戻り値に本物の httpx.Client を持たせて確かめる。
無応答の Chroma はローカルの「受け付けるが返さない」ソケットで再現する。
"""
from __future__ import annotations

import importlib.metadata
import logging
import socket
import threading
import time
from types import SimpleNamespace
from unittest.mock import patch

import httpx
import pytest

import vector_store as vs
from tests.test_reembed_replace import EMB, FakeChroma, FakeCollection


def _http_client(session: httpx.Client) -> SimpleNamespace:
    """chromadb 0.6 の HttpClient と同じく _server._session に httpx.Client を持つ偽物。"""
    return SimpleNamespace(_server=SimpleNamespace(_session=session))


@pytest.fixture
def http_mode(monkeypatch):
    monkeypatch.setattr(vs, "CHROMA_HOST", "chroma.invalid")
    for name in ("CHROMA_HTTP_TIMEOUT_SECONDS", "CHROMA_HTTP_CONNECT_TIMEOUT_SECONDS"):
        monkeypatch.delenv(name, raising=False)


def _make_client(session: httpx.Client):
    with patch.object(vs.chromadb, "HttpClient", return_value=_http_client(session)):
        return vs.get_chroma_client()


def test_http_client_gets_default_timeout(http_mode):
    session = httpx.Client(timeout=None)
    _make_client(session)
    assert session.timeout == httpx.Timeout(30.0, connect=5.0)


def test_http_client_timeout_from_env(http_mode, monkeypatch):
    monkeypatch.setenv("CHROMA_HTTP_TIMEOUT_SECONDS", "12.5")
    monkeypatch.setenv("CHROMA_HTTP_CONNECT_TIMEOUT_SECONDS", "2")
    session = httpx.Client(timeout=None)
    _make_client(session)
    assert session.timeout == httpx.Timeout(12.5, connect=2.0)


@pytest.mark.parametrize("raw", ["abc", "0", "-3", "nan", "inf"])
def test_invalid_env_falls_back_to_default_with_warning(http_mode, monkeypatch, caplog, raw):
    monkeypatch.setenv("CHROMA_HTTP_TIMEOUT_SECONDS", raw)
    session = httpx.Client(timeout=None)
    with caplog.at_level(logging.WARNING):
        _make_client(session)
    assert session.timeout == httpx.Timeout(30.0, connect=5.0)
    assert "CHROMA_HTTP_TIMEOUT_SECONDS" in caplog.text


def test_missing_internal_session_logs_error_and_continues(http_mode, caplog):
    client = SimpleNamespace()
    with patch.object(vs.chromadb, "HttpClient", return_value=client), caplog.at_level(logging.ERROR):
        assert vs.get_chroma_client() is client  # 起動は止めない
    assert "chroma http timeout not applied" in caplog.text


def test_chromadb_keeps_internal_httpx_session():
    """版上げで内部の httpx セッションの持ち方が変わったら、ここで気付く（private 属性に依存しているため）。"""
    try:
        dist = importlib.metadata.distribution("chromadb")
    except importlib.metadata.PackageNotFoundError:
        pytest.skip("chromadb が入っていない")
    fastapi_src = dist.locate_file("chromadb/api/fastapi.py").read_text(encoding="utf-8")
    client_src = dist.locate_file("chromadb/api/client.py").read_text(encoding="utf-8")
    assert "self._session = httpx.Client(" in fastapi_src
    assert "self._server = " in client_src


@pytest.fixture
def silent_server():
    """接続は受け付けるが何も返さないサーバ（無応答の Chroma）。"""
    sock = socket.socket()
    sock.bind(("127.0.0.1", 0))
    sock.listen(8)
    yield f"http://127.0.0.1:{sock.getsockname()[1]}/api/v2/heartbeat"
    sock.close()


def test_unresponsive_chroma_times_out_and_releases_write_lock(http_mode, monkeypatch, silent_server):
    monkeypatch.setenv("CHROMA_HTTP_TIMEOUT_SECONDS", "0.5")
    session = httpx.Client(timeout=None)
    _make_client(session)

    class HangingCollection(FakeCollection):
        def upsert(self, ids, documents, embeddings, metadatas):
            session.get(silent_server)

    class HangingChroma(FakeChroma):
        def get_or_create_collection(self, name, metadata=None):
            return self.collections.setdefault(name, HangingCollection(name, metadata))

    monkeypatch.setattr(vs, "get_chroma_client", lambda: HangingChroma())
    key = vs.build_cache_key("company_research", "架空商事", "指定なし")

    def write() -> float:
        started = time.monotonic()
        with pytest.raises(httpx.TimeoutException):
            vs.set_cached_documents(key, ["合成の本文"], [EMB], doc_type="company_research")
        return time.monotonic() - started

    assert write() < 0.5 + 1.0
    # ロックは解放されている（別スレッドから取れる）
    acquired = []

    def try_lock() -> None:
        got = vs._write_lock.acquire(timeout=0.2)
        acquired.append(got)
        if got:
            vs._write_lock.release()

    t = threading.Thread(target=try_lock)
    t.start()
    t.join()
    assert acquired == [True]
    # 2件目もロック待ちで止まらず、タイムアウトの時間内に終わる
    assert write() < 0.5 + 1.0
