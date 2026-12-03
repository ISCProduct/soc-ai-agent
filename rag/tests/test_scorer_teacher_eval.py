"""教員の評価セットでの評価（#2172 / SOCAIAGENT-623）のテスト。

データはすべてテスト用の架空のもの（実在の人・学校・企業の名前は使わない）。
"""

from __future__ import annotations

import json
import random
from collections import Counter
from pathlib import Path

import pytest

from training.scorer import data, evaluate, model, teacher_eval, train
from training.scorer.data import LABEL_SOURCE_LLM, LABEL_SOURCE_TEACHER

RUBRIC_KEYS = ["logic", "specificity", "ownership", "communication", "enthusiasm"]
FAST = model.TrainConfig(epochs=10, seed=3)


def _labels(**override):
    labels = {k: 3 for k in RUBRIC_KEYS}
    labels.update(override)
    return labels


def _line(sample_id="s-1", subject="subj-a", labels=None, turns=None, label_source=LABEL_SOURCE_LLM, **override):
    obj = {
        "format_version": 1,
        "sample_id": sample_id,
        "subject": subject,
        "template_version": "v1",
        "turns": turns if turns is not None else [{"q": "自己紹介をお願いします。", "a": "サークルの代表をしていました。"}],
        "labels": labels if labels is not None else _labels(),
        "label_source": label_source,
    }
    obj.update(override)
    return obj


def _synthetic_answer(labels: dict, rng: random.Random) -> str:
    filler = rng.choice(["私は架空大学で", "アルバイトでは", "ゼミの活動で", "部活動では"])
    marks = " ".join(f"{k}{v}" for k, v in labels.items())
    return f"{filler}取り組みました。{marks}"


def _write_dir(run_dir: Path, lines_by_subject: dict, *, label_source: str, manifest_override=None, raw_lines=None) -> Path:
    (run_dir / "subjects").mkdir(parents=True, exist_ok=True)
    files = []
    for subject, lines in lines_by_subject.items():
        name = f"subjects/{subject}.jsonl"
        body = "".join(json.dumps(obj, ensure_ascii=False) + "\n" for obj in lines)
        body += "".join((raw_lines or {}).get(subject, []))
        (run_dir / name).write_text(body, encoding="utf-8")
        files.append(name)
    manifest = {
        "format_version": 1,
        "run_id": "20261117T000000Z",
        "label_source": label_source,
        "rubric_keys": RUBRIC_KEYS,
        "files": files,
    }
    manifest.update(manifest_override or {})
    (run_dir / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False), encoding="utf-8")
    return run_dir


def _llm_export(run_dir: Path, n_subjects=6, per_subject=2, seed=1) -> Path:
    rng = random.Random(seed)
    by_subject = {}
    for si in range(n_subjects):
        subject = f"subj-{si:02d}"
        lines = []
        for j in range(per_subject):
            labels = {k: rng.randint(0, 5) for k in RUBRIC_KEYS}
            turns = [{"q": "学生時代に力を入れたことは？", "a": _synthetic_answer(labels, rng)}]
            lines.append(_line(sample_id=f"{subject}-{j}", subject=subject, labels=labels, turns=turns))
        by_subject[subject] = lines
    return _write_dir(run_dir, by_subject, label_source=LABEL_SOURCE_LLM)


def _teacher_from_export(export_dir: Path, teacher_dir: Path, subjects: list[str], *, shift: int = 1) -> Path:
    """export の一部利用者を教員ラベルとして書き出す（ラベルはずらして LLM と一致しないようにする）。"""
    ds = data.load_export(export_dir)
    by_subject: dict[str, list] = {}
    for s in ds.samples:
        if s.subject not in subjects:
            continue
        labels = {k: (v + shift) % 6 for k, v in s.labels.items()}
        by_subject.setdefault(s.subject, []).append(
            _line(
                sample_id=s.sample_id,
                subject=s.subject,
                labels=labels,
                turns=[dict(t) for t in s.turns],
                label_source=LABEL_SOURCE_TEACHER,
            )
        )
    return _write_dir(teacher_dir, by_subject, label_source=LABEL_SOURCE_TEACHER, manifest_override={"run_id": "teacher-set-1"})


def _train_model(tmp_path: Path, export_dir: Path, holdout: set[str] | None = None):
    model_out = tmp_path / "scorer.bin"
    report_out = tmp_path / "train-report.md"
    train.run(export_dir, model_out, report_out, FAST, holdout_subjects=holdout)
    return model_out


# ── 教員セットの読み込み ──────────────────────────────────────


def test_load_teacher_skips_bad_lines_and_counts_reasons(tmp_path):
    good = _line(sample_id="ok-1", subject="t-a", label_source=LABEL_SOURCE_TEACHER)
    lines = [
        good,
        _line(sample_id="bad-llm", subject="t-a", label_source=LABEL_SOURCE_LLM),
        _line(sample_id="bad-score", subject="t-a", labels=_labels(logic=9), label_source=LABEL_SOURCE_TEACHER),
        _line(sample_id="ok-1", subject="t-a", label_source=LABEL_SOURCE_TEACHER),  # duplicate
    ]
    teacher_dir = _write_dir(
        tmp_path / "teacher",
        {"t-a": lines[:1]},
        label_source=LABEL_SOURCE_TEACHER,
        raw_lines={"t-a": [
            json.dumps(lines[1], ensure_ascii=False) + "\n",
            json.dumps(lines[2], ensure_ascii=False) + "\n",
            "{broken\n",
            json.dumps(lines[3], ensure_ascii=False) + "\n",
        ]},
    )
    ds = teacher_eval.load_teacher_set(teacher_dir)
    assert [s.sample_id for s in ds.samples] == ["ok-1"]
    assert ds.skipped == Counter({
        "unexpected_label_source": 1,
        "invalid_labels": 1,
        "invalid_json": 1,
        "duplicate_sample_id": 1,
    })


def test_load_teacher_rejects_non_teacher_manifest(tmp_path):
    d = _write_dir(tmp_path / "t", {"a": [_line(label_source=LABEL_SOURCE_TEACHER)]}, label_source=LABEL_SOURCE_LLM)
    with pytest.raises(data.ExportFormatError, match="teacher"):
        teacher_eval.load_teacher_set(d)


def test_parse_line_still_skips_teacher_for_training():
    sample, reason = data.parse_line(json.dumps(_line(label_source=LABEL_SOURCE_TEACHER)), RUBRIC_KEYS)
    assert sample is None and reason == "unexpected_label_source"


# ── holdout_subjects ─────────────────────────────────────────


def test_holdout_subjects_always_on_eval_side():
    samples = [
        data.Sample(sample_id=f"{s}-{j}", subject=s, turns=({"q": "", "a": "x"},), labels=_labels())
        for s in [f"subj-{i}" for i in range(10)]
        for j in range(2)
    ]
    holdout = {"subj-0", "subj-1"}
    tr, ev = data.split_by_subject(samples, 0.2, seed=7, holdout_subjects=holdout)
    tr_subj, ev_subj = {s.subject for s in tr}, {s.subject for s in ev}
    assert holdout <= ev_subj
    assert tr_subj.isdisjoint(holdout)
    assert tr_subj.isdisjoint(ev_subj)


def test_holdout_empty_matches_legacy_split():
    samples = [
        data.Sample(sample_id=f"{s}-{j}", subject=s, turns=({"q": "", "a": "x"},), labels=_labels())
        for s in [f"subj-{i}" for i in range(8)]
        for j in range(2)
    ]
    a = data.split_by_subject(samples, 0.25, seed=11)
    b = data.split_by_subject(samples, 0.25, seed=11, holdout_subjects=None)
    c = data.split_by_subject(samples, 0.25, seed=11, holdout_subjects=set())
    assert {s.subject for s in a[1]} == {s.subject for s in b[1]} == {s.subject for s in c[1]}


def test_holdout_rejects_when_no_train_subject_left():
    samples = [
        data.Sample(sample_id="a-0", subject="only", turns=({"q": "", "a": "x"},), labels=_labels()),
        data.Sample(sample_id="b-0", subject="hold", turns=({"q": "", "a": "x"},), labels=_labels()),
    ]
    with pytest.raises(ValueError, match="学習"):
        data.split_by_subject(samples, 0.2, seed=1, holdout_subjects={"only", "hold"})


# ── 重なり検査とレポート ─────────────────────────────────────


def test_run_rejects_overlap_between_train_and_teacher(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    # holdout なしで学習 → 教員セットの利用者が学習側に入りうる
    model_out = _train_model(tmp_path, export_dir, holdout=None)
    # 学習側に入った利用者を教員セットにする
    train_set, _ = data.split_by_subject(data.load_export(export_dir).samples, train.DEFAULT_EVAL_FRACTION, FAST.seed)
    teacher_subj = sorted({s.subject for s in train_set})[:1]
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", teacher_subj)
    with pytest.raises(ValueError, match="学習に含まれて"):
        teacher_eval.run(model_out, export_dir, teacher_dir, tmp_path / "out.md")


def test_run_rejects_wrong_export_run_id(tmp_path):
    export_a = _llm_export(tmp_path / "export-a", n_subjects=5, per_subject=2)
    holdout = {"subj-00"}
    model_out = _train_model(tmp_path, export_a, holdout=holdout)
    teacher_dir = _teacher_from_export(export_a, tmp_path / "teacher", sorted(holdout))
    export_b = _write_dir(
        tmp_path / "export-b",
        {"subj-00": [_line(sample_id="subj-00-0", subject="subj-00")], "subj-01": [_line(sample_id="subj-01-0", subject="subj-01")]},
        label_source=LABEL_SOURCE_LLM,
        manifest_override={"run_id": "other-run"},
    )
    with pytest.raises(ValueError, match="書き出しと --export が違います"):
        teacher_eval.run(model_out, export_b, teacher_dir, tmp_path / "out.md")
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_b),
        "--teacher", str(teacher_dir),
        "--report-out", str(tmp_path / "out.md"),
    ])
    assert rc == 2
    assert not (tmp_path / "out.md").exists()


def test_run_rejects_holdout_mismatch(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=6, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    # 学習時 holdout の一部だけを教員セットにすると指紋が合わない
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", ["subj-00"])
    with pytest.raises(ValueError, match="holdout と教員セットが違い"):
        teacher_eval.run(model_out, export_dir, teacher_dir, tmp_path / "out.md")


def test_run_rejects_same_count_different_holdout_faces(tmp_path):
    """人数は同じでも顔ぶれが違うと指紋で止める（人数比較だけでは素通りするケース）。"""
    export_dir = _llm_export(tmp_path / "export", n_subjects=6, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    train_set, _ = data.split_by_subject(
        data.load_export(export_dir).samples, train.DEFAULT_EVAL_FRACTION, FAST.seed, holdout_subjects=holdout
    )
    train_subj = sorted({s.subject for s in train_set})[0]
    assert train_subj not in holdout
    # holdout 1人 + 学習側 1人 = 人数2で顔ぶれが違う
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", ["subj-00", train_subj])
    with pytest.raises(ValueError, match="holdout と教員セットが違い"):
        teacher_eval.run(model_out, export_dir, teacher_dir, tmp_path / "out.md")


def test_holdout_sha256_is_order_independent():
    assert data.holdout_sha256(["b", "a"]) == data.holdout_sha256(["a", "b"])
    assert data.holdout_sha256(["a", "b"]) != data.holdout_sha256(["a", "c"])


def test_train_holdout_fingerprint_ignores_subjects_missing_from_export(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00", "missing-subject"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    training = model.load(model_out).header["training"]
    assert training["holdout_count"] == 1
    assert training["holdout_sha256"] == data.holdout_sha256({"subj-00"})
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", ["subj-00"])
    # README どおり教員セット全員を渡しても、書き出しにいない人は学習時に指紋から外れるので評価できる
    result = teacher_eval.run(model_out, export_dir, teacher_dir, tmp_path / "out.md")
    assert result.teacher_subjects == 1


def test_model_header_does_not_store_holdout_subjects(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    header = model.load(model_out).header
    training = header["training"]
    assert "holdout_subjects" not in training
    assert training["holdout_count"] == 2
    assert training["holdout_sha256"] == data.holdout_sha256(holdout)
    assert all(s not in json.dumps(header) for s in holdout)


def test_run_succeeds_when_teacher_subjects_held_out(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=6, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", sorted(holdout))
    report_path = tmp_path / "teacher-report.md"
    result = teacher_eval.run(model_out, export_dir, teacher_dir, report_path, teacher_count=2)
    report = report_path.read_text(encoding="utf-8")
    assert "LLM ラベルで学習" in report
    assert "教員の採点" in report
    assert "基準: 教員と LLM" in report
    assert "モデルと教員" in report
    for key in RUBRIC_KEYS:
        assert f"| {key} |" in report
    assert "教員が採点した面接" in report
    assert result.teacher_samples >= 1
    assert "実運用の精度" not in report


def test_report_marks_artificial_data(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", sorted(holdout))
    report_path = tmp_path / "r.md"
    teacher_eval.run(model_out, export_dir, teacher_dir, report_path, artificial=True)
    report = report_path.read_text(encoding="utf-8")
    head = "\n".join(report.splitlines()[:8])
    assert "人工データ" in head
    assert "## モデルと教員（人工データ）" in report
    assert "## 基準: 教員と LLM（人工データ）" in report


def test_qwk_na_when_single_category():
    # evaluate.qwk が None のときにレポートが N/A になること（既存 qwk と同じ扱い）。
    metrics = [evaluate.AxisMetrics(key=k, mae=0.0, qwk=None) for k in RUBRIC_KEYS]
    report = teacher_eval.render_teacher_report(
        model_vs_teacher=metrics,
        llm_vs_teacher=metrics,
        header={
            "format": "soc-interview-scorer",
            "format_version": 1,
            "rubric": {"version": "v", "keys": RUBRIC_KEYS},
            "label_source": "llm",
            "training": {
                "export_run_id": "r",
                "train_samples": 8,
                "train_subjects": 4,
                "eval_samples": 2,
                "eval_subjects": 1,
                "seed": 1,
            },
            "weights": {"sha256": "abc"},
        },
        model_sha256="deadbeef",
        teacher_samples=2,
        teacher_subjects=1,
        teacher_count=1,
        paired_with_llm=2,
        skipped_teacher=Counter(),
        skipped_unpaired=0,
        artificial=False,
        reference_below=None,
    )
    assert "N/A（評価データのラベルと予測が1種類だけで定義できない）" in report


@pytest.mark.parametrize("same", ["identical", "via_dotdot"])
def test_run_rejects_same_model_and_report_path(tmp_path, same):
    """--model と --report-out が同じファイルなら、モデルをレポートで上書きせず終了コード 2。"""
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", sorted(holdout))
    before = model_out.read_bytes()
    other = model_out if same == "identical" else tmp_path / "export" / ".." / model_out.name
    with pytest.raises(ValueError, match="同じパス"):
        teacher_eval.run(model_out, export_dir, teacher_dir, other)
    assert model_out.read_bytes() == before
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_dir),
        "--teacher", str(teacher_dir),
        "--report-out", str(other),
    ])
    assert rc == 2
    assert model_out.read_bytes() == before


def test_main_returns_2_without_teacher(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=4, per_subject=2)
    model_out = _train_model(tmp_path, export_dir, holdout={"subj-00"})
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_dir),
        "--report-out", str(tmp_path / "out.md"),
    ])
    assert rc == 2
    assert not (tmp_path / "out.md").exists()


def test_main_accepts_teacher_equals_form(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", sorted(holdout))
    out = tmp_path / "out.md"
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_dir),
        f"--teacher={teacher_dir}",
        "--report-out", str(out),
        "--teacher-count", "2",
    ])
    assert rc == 0
    assert out.is_file()


def test_reference_marks_mae_and_qwk():
    metrics = [evaluate.AxisMetrics(key="logic", mae=0.5, qwk=0.8)]
    report = teacher_eval.render_teacher_report(
        model_vs_teacher=metrics,
        llm_vs_teacher=[],
        header={
            "format": "soc-interview-scorer",
            "format_version": 1,
            "rubric": {"version": "v", "keys": ["logic"]},
            "label_source": "llm",
            "training": {
                "export_run_id": "r",
                "train_samples": 8,
                "train_subjects": 4,
                "eval_samples": 2,
                "eval_subjects": 1,
                "seed": 1,
            },
            "weights": {"sha256": "abc"},
        },
        model_sha256="deadbeef",
        teacher_samples=2,
        teacher_subjects=1,
        teacher_count=1,
        paired_with_llm=0,
        skipped_teacher=Counter(),
        skipped_unpaired=0,
        artificial=False,
        reference_below=10,
    )
    assert "0.500（参考値）" in report
    assert "0.800（参考値）" in report
    assert "対にできた面接がありません" in report


def test_run_llm_vs_teacher_empty_when_unpaired(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _write_dir(
        tmp_path / "teacher",
        {"subj-00": [_line(
            sample_id="unpaired-id",
            subject="subj-00",
            label_source=LABEL_SOURCE_TEACHER,
            turns=[{"q": "学生時代に力を入れたことは？", "a": "架空の回答"}],
        )]},
        label_source=LABEL_SOURCE_TEACHER,
    )
    result = teacher_eval.run(model_out, export_dir, teacher_dir, tmp_path / "out.md")
    assert result.llm_vs_teacher == []
    assert "対にできた面接がありません" in (tmp_path / "out.md").read_text(encoding="utf-8")


def test_main_returns_2_on_rubric_mismatch(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    # ルーブリックの軸を減らした教員セット
    bad_keys = RUBRIC_KEYS[:-1]
    teacher_dir = _write_dir(
        tmp_path / "teacher",
        {"subj-00": [_line(
            sample_id="subj-00-0",
            subject="subj-00",
            labels={k: 3 for k in bad_keys},
            label_source=LABEL_SOURCE_TEACHER,
        )]},
        label_source=LABEL_SOURCE_TEACHER,
        manifest_override={"rubric_keys": bad_keys},
    )
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_dir),
        "--teacher", str(teacher_dir),
        "--report-out", str(tmp_path / "out.md"),
    ])
    assert rc == 2
    assert not (tmp_path / "out.md").exists()


def test_main_success_writes_report(tmp_path):
    export_dir = _llm_export(tmp_path / "export", n_subjects=5, per_subject=2)
    holdout = {"subj-00", "subj-01"}
    model_out = _train_model(tmp_path, export_dir, holdout=holdout)
    teacher_dir = _teacher_from_export(export_dir, tmp_path / "teacher", sorted(holdout))
    out = tmp_path / "out.md"
    rc = teacher_eval.main([
        "--model", str(model_out),
        "--export", str(export_dir),
        "--teacher", str(teacher_dir),
        "--report-out", str(out),
        "--teacher-count", "2",
    ])
    assert rc == 0
    assert out.is_file()
    assert out.read_text(encoding="utf-8").startswith("# 軽量採点モデルの教員評価レポート")
