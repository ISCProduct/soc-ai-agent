"""例外で終わった要求にもアクセスログを出す（SOCAIAGENT-774）。"""
import datetime
import json
import re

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


def test_access_log_time_is_utc_iso(capsys):
    before = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0)
    client = TestClient(_app(), raise_server_exceptions=False)
    client.get("/ok")
    after = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0)
    rows = _access_lines(capsys)
    assert len(rows) == 1
    assert re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", rows[0]["time"])
    logged = datetime.datetime.strptime(rows[0]["time"], "%Y-%m-%dT%H:%M:%SZ").replace(
        tzinfo=datetime.timezone.utc
    )
    assert before <= logged <= after
