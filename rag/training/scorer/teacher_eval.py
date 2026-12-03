"""教員が採点した評価セットで、学習済みモデルの精度を測る（#2172 / SOCAIAGENT-623）。

既存の学習レポート（LLM ラベルとの一致）とは別入口。実運用の精度は、ここで測る。
評価セットが無いときはレポートを出さず終了コード 2。
"""

from __future__ import annotations

import argparse
import logging
import sys
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Sequence

from training.scorer import evaluate, model
from training.scorer.data import (
    LABEL_SOURCE_TEACHER,
    Dataset,
    ExportFormatError,
    holdout_sha256,
    load_export,
    load_export_for_source,
    split_by_subject,
)
from training.scorer.train import DEFAULT_EVAL_FRACTION

logger = logging.getLogger(__name__)

TEACHER_REPORT_NOTICE_LINES = (
    "> **LLM ラベルで学習**したモデルです（学習ラベルは LLM の採点で、教員の採点ではありません）。",
    "> 下の「モデルと教員」の数値は **教員の採点を正解とした精度**です。"
    "「基準: 教員と LLM」は、同じ面接での教員と LLM の一致度です。",
    "> 合格・使えるかの判定は、このレポートのコードには入れていません。"
    "目安は評価セットができてから人が決め、決めた日と数値を別途記録してください。",
)


@dataclass(frozen=True)
class RunResult:
    teacher_samples: int
    teacher_subjects: int
    model_vs_teacher: list[evaluate.AxisMetrics]
    llm_vs_teacher: list[evaluate.AxisMetrics]


def load_teacher_set(run_dir: str | Path) -> Dataset:
    """教員の評価セット（label_source=teacher）を読む。学習用の load_export とは別入口。"""
    return load_export_for_source(run_dir, LABEL_SOURCE_TEACHER)


def _metrics_from_pairs(
    rubric_keys: Sequence[str],
    y_true_by_key: dict[str, list[int]],
    y_pred_by_key: dict[str, list[int]],
) -> list[evaluate.AxisMetrics]:
    out: list[evaluate.AxisMetrics] = []
    for key in rubric_keys:
        y = y_true_by_key[key]
        p = y_pred_by_key[key]
        if not y:
            raise ValueError("評価データが空です")
        out.append(evaluate.AxisMetrics(key=key, mae=evaluate.mae(y, p), qwk=evaluate.qwk(y, p)))
    return out


def _format_qwk(value: float | None, *, reference: bool) -> str:
    if value is None:
        return "N/A（評価データのラベルと予測が1種類だけで定義できない）"
    base = f"{value:.3f}"
    return f"{base}（参考値）" if reference else base


def _format_mae(value: float, *, reference: bool) -> str:
    base = f"{value:.3f}"
    return f"{base}（参考値）" if reference else base


def render_teacher_report(
    *,
    model_vs_teacher: Sequence[evaluate.AxisMetrics],
    llm_vs_teacher: Sequence[evaluate.AxisMetrics],
    header: dict[str, Any],
    model_sha256: str,
    teacher_samples: int,
    teacher_subjects: int,
    teacher_count: int | None,
    paired_with_llm: int,
    skipped_teacher: Counter[str],
    skipped_unpaired: int,
    artificial: bool,
    reference_below: int | None,
) -> str:
    """教員評価レポート（Markdown）。先頭に注意書きを置く。実測値は公開 wiki に載せない。"""
    training = header["training"]
    reference = reference_below is not None and teacher_samples < reference_below
    lines: list[str] = ["# 軽量採点モデルの教員評価レポート", ""]
    if artificial:
        lines.append("> **この結果は人工データです。実運用の精度ではありません。**")
        lines.append("")
    lines += [*TEACHER_REPORT_NOTICE_LINES, ""]
    teacher_count_text = f"{teacher_count} 人" if teacher_count is not None else "未記入"
    lines += [
        "## ラベルの出どころ",
        f"- 学習ラベル: **LLM**（マニフェスト / ヘッダの label_source={header.get('label_source')!r}）",
        f"- 評価ラベル: **教員の採点**（採点した教員の人数: {teacher_count_text}。名前は持たない）",
        "",
        "## モデル",
        f"- 形式: {header['format']} v{header['format_version']}",
        f"- ルーブリックの版: {header['rubric']['version']}（軸: {', '.join(header['rubric']['keys'])}）",
        f"- ファイルの SHA-256: {model_sha256}",
        f"- 重みの SHA-256: {header['weights']['sha256']}",
        f"- 学習の書き出しの実行 ID: {training['export_run_id']}",
        f"- 学習時の乱数の種: {training['seed']}",
        "",
        "## 件数",
        f"- 学習: {training['train_samples']} 件（{training['train_subjects']} 人）",
        f"- 学習時の評価分割: {training['eval_samples']} 件（{training['eval_subjects']} 人）",
        f"- 教員が採点した面接: {teacher_samples} 件（{teacher_subjects} 人）",
        f"- 教員と LLM を対にできた面接: {paired_with_llm} 件",
    ]
    if skipped_unpaired:
        lines.append(f"- 教員セットにあって書き出しに無い（対にできなかった）面接: {skipped_unpaired} 件")
    if skipped_teacher:
        detail = "、".join(f"{reason} {n} 件" for reason, n in sorted(skipped_teacher.items()))
        lines.append(f"- 教員セットで読み飛ばした行: {sum(skipped_teacher.values())} 件（{detail}）")
    else:
        lines.append("- 教員セットで読み飛ばした行: 0 件")
    if reference:
        lines.append(
            f"- 注意: 教員が採点した面接が {reference_below} 件未満のため、下の数値は参考値です"
        )
    table_title_suffix = "（人工データ）" if artificial else ""
    lines += [
        "",
        f"## モデルと教員{table_title_suffix}",
        "",
        "| 軸 | MAE | QWK |",
        "| --- | --- | --- |",
    ]
    for m in model_vs_teacher:
        lines.append(
            f"| {m.key} | {_format_mae(m.mae, reference=reference)} | {_format_qwk(m.qwk, reference=reference)} |"
        )
    lines += [
        "",
        f"## 基準: 教員と LLM{table_title_suffix}",
        "",
        "同じ面接（sample_id が一致）での、教員ラベルと LLM ラベルの一致度。",
        "",
        "| 軸 | MAE | QWK |",
        "| --- | --- | --- |",
    ]
    if paired_with_llm == 0 or not llm_vs_teacher:
        lines.append("| （対にできた面接がありません） | - | - |")
    else:
        for m in llm_vs_teacher:
            lines.append(
                f"| {m.key} | {_format_mae(m.mae, reference=reference)} | {_format_qwk(m.qwk, reference=reference)} |"
            )
    lines.append("")
    return "\n".join(lines)


def run(
    model_path: str | Path,
    export_dir: str | Path,
    teacher_dir: str | Path,
    report_out: str | Path,
    *,
    teacher_count: int | None = None,
    artificial: bool = False,
    reference_below: int | None = None,
) -> RunResult:
    """教員の評価セットでモデルを評価し、レポートを書く。"""
    # 同じパスだと、読み込んだモデルをレポートで上書きし、成功したのにモデルが残らない。
    if Path(model_path).resolve() == Path(report_out).resolve():
        raise ValueError("--model と --report-out に同じパスは指定できません")
    loaded = model.load(model_path)
    header = loaded.header
    rubric_keys: list[str] = list(header["rubric"]["keys"])

    teacher_ds = load_teacher_set(teacher_dir)
    if not teacher_ds.samples:
        raise ValueError("教員の評価セットに使える行がありません")
    if teacher_ds.rubric_keys != rubric_keys:
        raise ValueError(
            "モデルと教員セットのルーブリックの軸が一致しません: "
            f"model={rubric_keys!r} teacher={teacher_ds.rubric_keys!r}"
        )

    export_ds = load_export(export_dir)
    if export_ds.rubric_keys != rubric_keys:
        raise ValueError(
            "モデルと書き出しのルーブリックの軸が一致しません: "
            f"model={rubric_keys!r} export={export_ds.rubric_keys!r}"
        )

    training = header["training"]
    recorded_run_id = training.get("export_run_id")
    if export_ds.run_id != recorded_run_id:
        raise ValueError(
            "学習に使った書き出しと --export が違います: "
            f"model={recorded_run_id!r} export={export_ds.run_id!r}"
        )

    seed = int(training["seed"])
    eval_fraction = float(training.get("eval_fraction", DEFAULT_EVAL_FRACTION))
    teacher_subjects = {s.subject for s in teacher_ds.samples}
    export_subjects = {s.subject for s in export_ds.samples}
    # 教員セットのうち書き出しにいる人を holdout とみなし、学習時の指紋と突き合わせる（subject はヘッダに無い）。
    holdout_from_teacher = teacher_subjects & export_subjects
    recorded_count = int(training.get("holdout_count") or 0)
    recorded_sha = training.get("holdout_sha256") or holdout_sha256(())
    if recorded_count == 0:
        train_set, _ = split_by_subject(export_ds.samples, eval_fraction, seed)
    else:
        if len(holdout_from_teacher) != recorded_count or holdout_sha256(holdout_from_teacher) != recorded_sha:
            raise ValueError(
                "学習時の holdout と教員セットが違います"
                f"（学習時 {recorded_count} 人 / 教員セットのうち書き出しにいる人 {len(holdout_from_teacher)} 人）"
            )
        train_set, _ = split_by_subject(
            export_ds.samples, eval_fraction, seed, holdout_subjects=holdout_from_teacher
        )
    train_subjects = {s.subject for s in train_set}
    overlap = train_subjects & teacher_subjects
    if overlap:
        raise ValueError(
            f"教員評価セットの利用者が学習に含まれています（{len(overlap)}人）。"
            "学習時に --holdout-subject で外してください"
        )

    # モデルと教員
    model_true: dict[str, list[int]] = {k: [] for k in rubric_keys}
    model_pred: dict[str, list[int]] = {k: [] for k in rubric_keys}
    for s in teacher_ds.samples:
        pred = loaded.predict(s.turns)
        for key in rubric_keys:
            model_true[key].append(s.labels[key])
            model_pred[key].append(pred[key])
    model_vs_teacher = _metrics_from_pairs(rubric_keys, model_true, model_pred)

    # 基準: 教員と LLM（sample_id で対にする）
    llm_by_id = {s.sample_id: s for s in export_ds.samples}
    llm_true: dict[str, list[int]] = {k: [] for k in rubric_keys}
    llm_pred: dict[str, list[int]] = {k: [] for k in rubric_keys}
    paired = 0
    unpaired = 0
    for s in teacher_ds.samples:
        llm = llm_by_id.get(s.sample_id)
        if llm is None:
            unpaired += 1
            continue
        paired += 1
        for key in rubric_keys:
            llm_true[key].append(s.labels[key])
            llm_pred[key].append(llm.labels[key])
    if paired:
        llm_vs_teacher = _metrics_from_pairs(rubric_keys, llm_true, llm_pred)
    else:
        # mae=0.0 だと「完全一致」と区別できないので、対が無いときは空にする。
        llm_vs_teacher = []

    model_bytes = Path(model_path).read_bytes()
    sha = model.model_sha256(model_bytes)
    report = render_teacher_report(
        model_vs_teacher=model_vs_teacher,
        llm_vs_teacher=llm_vs_teacher,
        header=header,
        model_sha256=sha,
        teacher_samples=len(teacher_ds.samples),
        teacher_subjects=len(teacher_subjects),
        teacher_count=teacher_count,
        paired_with_llm=paired,
        skipped_teacher=teacher_ds.skipped,
        skipped_unpaired=unpaired,
        artificial=artificial,
        reference_below=reference_below,
    )
    Path(report_out).write_text(report, encoding="utf-8", newline="\n")
    logger.info(
        "教員評価レポートを保存: samples=%d subjects=%d paired=%d report=%s",
        len(teacher_ds.samples),
        len(teacher_subjects),
        paired,
        report_out,
    )
    return RunResult(
        teacher_samples=len(teacher_ds.samples),
        teacher_subjects=len(teacher_subjects),
        model_vs_teacher=model_vs_teacher,
        llm_vs_teacher=llm_vs_teacher,
    )


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(
        prog="python -m training.scorer.teacher_eval",
        description="教員が採点した評価セットで軽量採点モデルを評価する（#2172）",
    )
    p.add_argument("--model", required=True, help="学習済みモデル（scorer.bin）")
    p.add_argument("--export", required=True, help="学習に使った書き出し1回ぶんのディレクトリ（LLM ラベル）")
    p.add_argument(
        "--teacher",
        required=True,
        help="教員の評価セットのディレクトリ（label_source=teacher の manifest.json）",
    )
    p.add_argument("--report-out", required=True, help="評価レポート（Markdown）の出力先")
    p.add_argument(
        "--teacher-count",
        type=int,
        default=None,
        help="採点した教員の人数（名前は書かない。レポートに人数だけ載せる）",
    )
    p.add_argument(
        "--artificial",
        action="store_true",
        help="人工データの結果である旨をレポートの先頭と表に書く",
    )
    p.add_argument(
        "--reference-below",
        type=int,
        default=None,
        help="教員面接がこの件数未満なら MAE・QWK に「参考値」を付ける（目安の件数は評価セット確定後に決める）",
    )
    return p


def _has_teacher_arg(argv_list: Sequence[str]) -> bool:
    return any(a == "--teacher" or a.startswith("--teacher=") for a in argv_list)


def main(argv: Sequence[str] | None = None) -> int:
    """CLI の入口。入力の誤りは終了コード 2、成功は 0。"""
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
    # --teacher 未指定は受け入れ条件のため明示メッセージも出す（--teacher=dir も認める）
    argv_list = list(sys.argv[1:] if argv is None else argv)
    if not _has_teacher_arg(argv_list):
        logger.error("教員の評価セット（--teacher）が必要です。評価セットが無いときは実行しません")
        return 2
    try:
        args = build_parser().parse_args(argv_list)
    except SystemExit as exc:
        code = exc.code if isinstance(exc.code, int) else 2
        return 2 if code else 0
    if args.teacher_count is not None and args.teacher_count < 1:
        logger.error("--teacher-count は 1 以上にしてください")
        return 2
    if args.reference_below is not None and args.reference_below < 1:
        logger.error("--reference-below は 1 以上にしてください")
        return 2
    try:
        run(
            args.model,
            args.export,
            args.teacher,
            args.report_out,
            teacher_count=args.teacher_count,
            artificial=args.artificial,
            reference_below=args.reference_below,
        )
    except (ExportFormatError, model.ModelFormatError, ValueError, OSError) as exc:
        logger.error("%s", exc)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
