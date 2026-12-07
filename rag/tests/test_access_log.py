"""例外で終わった要求にもアクセスログを出す（SOCAIAGENT-774）。"""
import json

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

import main


def _app() -> FastAPI:
    app = FastAPI()
    app.middleware("http")(main._trace_id_middleware)

    @app.get("/ok")
    def ok() -> dict[str, bool]:
        return {"ok": True}

    @app.get("/boom")
    def boom() -> None:
        raise RuntimeError("boom")

    return app


def _access_lines(capsys) -> list[dict]:
    captured = capsys.readouterr().out
    rows = []
    for line in captured.splitlines():
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        if row.get("message") == "http request":
            rows.append(row)
    return rows


def test_access_log_emitted_when_handler_raises(capsys):
    client = TestClient(_app(), raise_server_exceptions=False)
    res = client.get("/boom")
    assert res.status_code == 500
    rows = _access_lines(capsys)
    assert len(rows) == 1
    assert rows[0]["status"] == 500
    assert rows[0]["level"] == "ERROR"
    assert rows[0]["path"] == "/boom"


def test_exception_is_reraised_to_framework():
    client = TestClient(_app())
    with pytest.raises(RuntimeError):
        client.get("/boom")


def test_trace_id_var_reset_after_exception():
    before = main._trace_id_var.get()
    client = TestClient(_app(), raise_server_exceptions=False)
    client.get("/boom")
    assert main._trace_id_var.get() == before
