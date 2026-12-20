"""SOCAIAGENT-662: ES 添削の採点の出力の検証と、不正なときの扱い。

- 不正な出力（壊れた JSON・講評が空・スコアが読めない）は、同じ入力で1回だけやり直す
- やり直しても読めないスコアは null（「測れなかった」）。5 で補わない
- JSON が読めない・講評が空のままなら、例外文を含まない固定文言で 422
"""
from __future__ import annotations

import json
import logging
from unittest.mock import MagicMock, patch

import pytest
from fastapi import HTTPException

from services.es_review import (
    _INVALID_REVIEW_OUTPUT_MESSAGE,
    ESReviewLLMOutput,
    _run_es_review,
    _score_or_none,
)

GOOD_REVIEW = {
    "specificity_score": 7,
    "star_score": 6,
    "company_fit_score": None,
    "length_balance_score": 5,
    "feedback": "具体性を高めましょう",
    "feedback_items": [],
    "company_strategy": None,
}
IMPROVED = {"improved_text": "改善後の文章。具体的な行動を書き足した。", "star": {}}
SECRET_ES = "学生時代に力を入れたことは秘密のプロジェクトです。"


def _response(content: str) -> MagicMock:
    return MagicMock(choices=[MagicMock(message=MagicMock(content=content), finish_reason="stop")])


def _client(reviews: list) -> MagicMock:
    """採点の呼び出しには reviews を順に返し（dict は JSON、str はそのまま）、改善文の呼び出しには IMPROVED を返す。"""
    queue = list(reviews)

    def create(**kwargs):
        user = next(m["content"] for m in kwargs["messages"] if m["role"] == "user")
        if '"improved_text"' in user:
            return _response(json.dumps(IMPROVED, ensure_ascii=False))
        item = queue.pop(0)
        if isinstance(item, Exception):
            raise item
        return _response(item if isinstance(item, str) else json.dumps(item, ensure_ascii=False))

    client = MagicMock()
    client.chat.completions.create.side_effect = create
    return client


def _run(client):
    with patch("main.OpenAI", return_value=client):
        return _run_es_review(es_text=SECRET_ES, question_type="自己PR", company_name="", context_docs=[])


def _review_calls(client) -> int:
    return sum(
        1
        for call in client.chat.completions.create.call_args_list
        if '"improved_text"' not in next(m["content"] for m in call.kwargs["messages"] if m["role"] == "user")
    )


@pytest.fixture(autouse=True)
def _key(monkeypatch):
    monkeypatch.setenv("OPENAI_API_KEY", "sk-test")


# ── スコアの読み方 ──────────────────────────────────


@pytest.mark.parametrize(
    "value, want",
    [
        (8, 8), (8.0, 8), ("8", 8), (" 8.0 ", 8), (15, 10), (0, 1), (-3, 1),
        ("N/A", None), ("", None), ("  ", None), ("8点", None), (None, None), (True, None),
        (float("nan"), None), (float("inf"), None), ([8], None),
        (7.9, 8), (7.4, 7),  # 小数は四捨五入する（切り捨てない）
    ],
)
def test_score_or_none(value, want):
    assert _score_or_none(value) == want


def test_llm_output_marks_unmeasured_scores():
    out = ESReviewLLMOutput.model_validate({**GOOD_REVIEW, "star_score": "N/A", "length_balance_score": None})
    assert out.unmeasured() == ["star_score", "length_balance_score"]
    assert out.specificity_score == 7


def test_missing_score_key_is_unmeasured():
    data = {k: v for k, v in GOOD_REVIEW.items() if k != "star_score"}
    assert ESReviewLLMOutput.model_validate(data).unmeasured() == ["star_score"]


def test_company_fit_null_is_not_unmeasured():
    """企業適合度は企業情報が無ければ null が正しいので、やり直しの理由にしない。"""
    assert ESReviewLLMOutput.model_validate(GOOD_REVIEW).unmeasured() == []


# ── やり直しと結果 ──────────────────────────────────


def test_valid_output_is_not_retried():
    """正常なら呼び出しの回数は増えない（採点1回・改善文1回）。"""
    client = _client([GOOD_REVIEW])
    result = _run(client)
    assert (result.specificity_score, result.star_score, result.length_balance_score) == (7, 6, 5)
    assert _review_calls(client) == 1
    assert result.usage.calls == 2


@pytest.mark.parametrize(
    "first",
    [
        "{not json",
        "[1, 2]",
        {**GOOD_REVIEW, "feedback": ""},
        {**GOOD_REVIEW, "specificity_score": "N/A"},
        {k: v for k, v in GOOD_REVIEW.items() if k != "length_balance_score"},
    ],
    ids=["壊れたJSON", "配列", "講評が空", "スコアがN/A", "キーの欠落"],
)
def test_invalid_output_is_retried_once_and_recovers(first):
    client = _client([first, GOOD_REVIEW])
    result = _run(client)
    assert (result.specificity_score, result.star_score, result.length_balance_score) == (7, 6, 5)
    assert result.feedback == "具体性を高めましょう"
    assert _review_calls(client) == 2
    assert result.usage.calls == 3  # やり直しも使用量に数える


def test_score_unreadable_twice_becomes_null_not_five():
    bad = {**GOOD_REVIEW, "star_score": "N/A"}
    client = _client([bad, bad])
    result = _run(client)
    assert result.star_score is None
    assert result.specificity_score == 7
    assert _review_calls(client) == 2


def test_broken_retry_keeps_first_partial_result():
    """2回目が壊れた JSON なら、1回目に読めた結果（読めないスコアは null）を使う。"""
    client = _client([{**GOOD_REVIEW, "star_score": "N/A"}, "{broken"])
    result = _run(client)
    assert result.star_score is None and result.specificity_score == 7


def test_retry_with_fewer_unmeasured_scores_wins():
    first = {**GOOD_REVIEW, "star_score": "N/A", "specificity_score": "N/A"}
    second = {**GOOD_REVIEW, "star_score": "N/A"}
    result = _run(_client([first, second]))
    assert result.specificity_score == 7 and result.star_score is None


def test_never_more_than_one_retry():
    client = _client(["{a", "{b", "{c"])
    with pytest.raises(HTTPException):
        _run(client)
    assert _review_calls(client) == 2


@pytest.mark.parametrize(
    "outputs",
    [["{broken", "{broken"], [{**GOOD_REVIEW, "feedback": " "}, "{broken"], ["null", {**GOOD_REVIEW, "feedback": None}]],
    ids=["JSONが2回とも壊れている", "講評が空と壊れたJSON", "nullと講評なし"],
)
def test_unusable_twice_returns_422_with_fixed_message(outputs, caplog):
    caplog.set_level(logging.DEBUG)
    client = _client(outputs)
    with pytest.raises(HTTPException) as exc_info:
        _run(client)
    assert exc_info.value.status_code == 422
    assert exc_info.value.detail == _INVALID_REVIEW_OUTPUT_MESSAGE
    # 例外の名前・文、ES の本文を応答にもログにも出さない
    for text in (str(exc_info.value.detail), caplog.text):
        assert "JSONDecodeError" not in text and "ValidationError" not in text
        assert SECRET_ES not in text


def test_logs_only_field_names(caplog):
    caplog.set_level(logging.DEBUG)
    bad = {**GOOD_REVIEW, "star_score": "秘密の値"}
    _run(_client([bad, bad]))
    assert "star_score" in caplog.text
    assert "秘密の値" not in caplog.text


def test_tie_uses_the_second_result():
    """測れなかった項目の数が同じなら、2回目を使う。"""
    first = {**GOOD_REVIEW, "star_score": "N/A", "feedback": "1回目"}
    second = {**GOOD_REVIEW, "star_score": "N/A", "feedback": "2回目"}
    assert _run(_client([first, second])).feedback == "2回目"


def test_retry_changes_seed_and_temperature():
    client = _client(["{broken", GOOD_REVIEW])
    _run(client)
    # 評価と改善文は同時に呼ぶので、順番ではなくプロンプトで評価の呼び出しを選ぶ（SOCAIAGENT-1027）
    first, second = [
        call.kwargs
        for call in client.chat.completions.create.call_args_list
        if '"improved_text"' not in next(m["content"] for m in call.kwargs["messages"] if m["role"] == "user")
    ]
    assert second["seed"] != first["seed"]
    assert second["temperature"] > first["temperature"]


def test_rewrite_does_not_retry_for_unreadable_score():
    """ES リライト（include_feedback_items=False）はスコアを使わないので、読めなくてもやり直さない。"""
    client = _client([{**GOOD_REVIEW, "star_score": "N/A"}])
    with patch("main.OpenAI", return_value=client):
        result = _run_es_review(
            es_text=SECRET_ES, question_type="自己PR", company_name="", context_docs=[],
            include_feedback_items=False,
        )
    assert result.star_score is None
    assert _review_calls(client) == 1


def test_error_message_is_pinned_for_aibench():
    """Backend の aibench（isESOutputUnusable）が「使える形で受け取れませんでした」で照合する。文言を変えるときは Go 側も合わせる。"""
    assert _INVALID_REVIEW_OUTPUT_MESSAGE == "AIの結果を使える形で受け取れませんでした。文章を少し直してから、もう一度お試しください。"


@pytest.mark.parametrize(
    "error",
    [HTTPException(status_code=422, detail="出力切れ"), RuntimeError("rate limited")],
    ids=["2回目が出力切れの422", "2回目がタイムアウトなどの例外"],
)
def test_failed_retry_keeps_first_partial_result(error):
    """2回目の呼び出しが例外になっても、1回目に使えた結果を捨てない。"""
    client = _client([{**GOOD_REVIEW, "star_score": "N/A"}, error])
    result = _run(client)
    assert result.star_score is None and result.specificity_score == 7
    assert result.feedback == "具体性を高めましょう"


def test_exception_on_first_call_is_not_swallowed():
    """1回目の例外はこれまでどおり伝える（使える結果が無い。外側で 500 になる）。"""
    client = _client([RuntimeError("down")])
    with pytest.raises(HTTPException) as exc_info:
        _run(client)
    assert exc_info.value.status_code == 500
    assert _review_calls(client) == 1  # 例外ではやり直さない


def test_second_result_is_used_when_first_json_is_broken_and_second_is_partial():
    client = _client(["{broken", {**GOOD_REVIEW, "star_score": "N/A"}])
    result = _run(client)
    assert result.star_score is None and result.specificity_score == 7


def test_all_required_scores_null_twice_still_returns_feedback():
    bad = {**GOOD_REVIEW, "specificity_score": None, "star_score": None, "length_balance_score": None}
    result = _run(_client([bad, bad]))
    assert (result.specificity_score, result.star_score, result.length_balance_score) == (None, None, None)
    assert result.feedback == "具体性を高めましょう"


def _fake_monotonic():
    """最初の呼び出し（started_at）だけ 0 秒、あとは 100 秒（期限を過ぎた状態）を返す。"""
    calls = {"n": 0}

    def monotonic() -> float:
        calls["n"] += 1
        return 0.0 if calls["n"] == 1 else 100.0

    return monotonic


def test_score_retry_is_skipped_after_deadline():
    """1回目の結果が使えるのに、期限を過ぎたらやり直さない（スコアは null のまま返す）。"""
    client = _client([{**GOOD_REVIEW, "star_score": "N/A"}])
    with patch("services.es_review.time.monotonic", _fake_monotonic()):
        result = _run(client)
    assert result.star_score is None
    assert _review_calls(client) == 1


def test_broken_json_is_still_retried_after_deadline():
    """JSON が読めないときは、期限を過ぎてもやり直す（使える結果が無いため）。"""
    client = _client(["{broken", GOOD_REVIEW])
    with patch("services.es_review.time.monotonic", _fake_monotonic()):
        result = _run(client)
    assert result.star_score == 6
    assert _review_calls(client) == 2


def test_company_fit_uses_validated_value():
    """企業適合度も検証済みの値を使う。"8.0" は 8、読めない値や Infinity は null（500 にしない）。"""
    docs = ["企業の情報です。"]

    def run(value: str):
        raw = json.dumps({**GOOD_REVIEW, "company_fit_score": "__V__"}, ensure_ascii=False).replace('"__V__"', value)
        with patch("main.OpenAI", return_value=_client([raw])):
            return _run_es_review(es_text=SECRET_ES, question_type="自己PR", company_name="株式会社サンプル", context_docs=docs)

    assert run('"8.0"').company_fit_score == 8
    assert run("Infinity").company_fit_score is None
    assert run("true").company_fit_score is None


def test_rewrite_with_empty_feedback_twice_is_422():
    """ES リライトでも、講評が2回とも空なら 422（develop では改善文へ進んでいた。SOCAIAGENT-662 の意図した変更）。"""
    empty = {**GOOD_REVIEW, "feedback": ""}
    with patch("main.OpenAI", return_value=_client([empty, empty])):
        with pytest.raises(HTTPException) as exc_info:
            _run_es_review(
                es_text=SECRET_ES, question_type="自己PR", company_name="", context_docs=[],
                include_feedback_items=False,
            )
    assert exc_info.value.status_code == 422


def test_unusable_output_logs_usage_numbers(caplog):
    caplog.set_level(logging.WARNING)
    with pytest.raises(HTTPException):
        _run(_client(["{a", "{b"]))
    # 採点2回 + 同時に呼んだ改善文1回。改善文の終了を待ってから数える（SOCAIAGENT-1027）
    assert "es review output unusable calls=3" in caplog.text
