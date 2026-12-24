#!/usr/bin/env python3
"""上場企業を、法人番号の公的な一覧から企業データ取込用の候補CSVにする（SOCAIAGENT-1036）。

generate_gbiz_candidates.py は社名のキーワードで候補を集めるため、社名に「ソフト」「システム」などを
含まない企業（例: 有名な Web 系・SaaS 企業）を拾えない。こちらは社名を見ず、次の公的な一覧から集める。

- EDINET コードリスト（金融庁）: 上場区分が「上場」で、法人番号のある提出者
- 法人番号の一覧（任意。1 行 1 件）: 上場していない企業を個別に足すとき。社名・所在地は gBizINFO から引く

出力は generate_gbiz_candidates.py と同じ列で、import-company-dataset にそのまま渡せる。
業種（industry）は EDINET の「提出者業種」（公的な分類）をそのまま入れる。推定はしない。
LLM・有料の検索 API は使わない。

使い方:
  # EDINET コードリストは https://disclosure2dl.edinet-fsa.go.jp/searchdocument/codelist/Edinetcode.zip
  python3 automation/company_dataset/generate_listed_candidates.py \
    --edinet-zip /secure/path/Edinetcode.zip --industry 情報・通信業 --output /secure/path/listed.csv

  # 上場していない企業を法人番号で足す（GBIZINFO_API_TOKEN が必要）
  GBIZINFO_API_TOKEN=... python3 automation/company_dataset/generate_listed_candidates.py \
    --edinet-zip /secure/path/Edinetcode.zip --industry 情報・通信業 \
    --numbers /secure/path/extra_numbers.txt --output /secure/path/listed.csv
"""

from __future__ import annotations

import argparse
import csv
import io
import json
import os
import re
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import zipfile
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from zoneinfo import ZoneInfo

EDINET_CODELIST_URL = "https://disclosure2dl.edinet-fsa.go.jp/searchdocument/codelist/Edinetcode.zip"
GBIZ_BASE = os.environ.get("GBIZINFO_BASE_URL", "https://api.info.gbiz.go.jp/hojin/v2/hojin")
GBIZ_PROFILE_URL = "https://info.gbiz.go.jp/hojin/ichiran?hojinBango={}"
# zip の中の 1 ファイルを読む上限（zip 爆弾対策。Backend/cmd/import-market-info と同じ）
MAX_ENTRY_BYTES = 200 << 20
CORPORATE_NUMBER = re.compile(r"^[0-9]{13}$")
HEADER = [
    "corporate_number", "name", "description", "main_business", "location", "industry", "website_url",
    "source_type", "source_url", "as_of", "fetched_at",
]


@dataclass(frozen=True)
class Candidate:
    corporate_number: str
    name: str
    location: str
    industry: str
    source_type: str
    source_url: str


def read_edinet_csv_bytes(zip_bytes: bytes) -> bytes:
    with zipfile.ZipFile(io.BytesIO(zip_bytes)) as archive:
        for info in archive.infolist():
            if not info.filename.lower().endswith(".csv"):
                continue
            if info.file_size > MAX_ENTRY_BYTES:
                raise ValueError(f"{info.filename} が大きすぎます")
            with archive.open(info) as stream:
                data = stream.read(MAX_ENTRY_BYTES + 1)
            if len(data) > MAX_ENTRY_BYTES:
                raise ValueError(f"{info.filename} が大きすぎます")
            return data
    raise ValueError("zip の中に CSV がありません")


def parse_edinet(raw: bytes, industries: set[str]) -> list[Candidate]:
    """EDINET コードリスト（cp932 の CSV。1 行目はメタ情報）から、上場している提出者を候補にする。

    industries が空でなければ、提出者業種がそのどれかに一致する提出者だけにする。
    """
    text = raw.decode("cp932")
    rows = list(csv.reader(io.StringIO(text)))
    columns = {"上場区分": -1, "提出者名": -1, "所在地": -1, "提出者業種": -1, "提出者法人番号": -1}
    found: dict[str, Candidate] = {}
    header_seen = False
    for row in rows:
        if not header_seen:
            names = [cell.strip() for cell in row]
            if "提出者法人番号" in names:
                for key in columns:
                    if key not in names:
                        raise ValueError(f"EDINET の CSV に「{key}」の列がありません")
                    columns[key] = names.index(key)
                header_seen = True
            continue
        if len(row) <= max(columns.values()):
            continue
        cell = {key: row[index].strip() for key, index in columns.items()}
        if cell["上場区分"] != "上場":
            continue
        number, name = cell["提出者法人番号"], cell["提出者名"]
        if not CORPORATE_NUMBER.match(number) or not name:
            continue
        if industries and cell["提出者業種"] not in industries:
            continue
        found.setdefault(number, Candidate(
            corporate_number=number,
            name=name,
            location=cell["所在地"],
            industry=cell["提出者業種"],
            source_type="edinet",
            source_url=EDINET_CODELIST_URL,
        ))
    if not header_seen:
        raise ValueError("EDINET の CSV に「提出者法人番号」の列がありません")
    return sorted(found.values(), key=lambda c: c.corporate_number)


def read_numbers(text: str) -> list[str]:
    """1 行 1 件の法人番号。空行と # からのコメントは読み飛ばす。13 桁の数字でない行は誤りにする。"""
    numbers: list[str] = []
    for line_no, line in enumerate(text.splitlines(), start=1):
        value = line.split("#", 1)[0].strip()
        if not value:
            continue
        if not CORPORATE_NUMBER.match(value):
            raise ValueError(f"法人番号の一覧の {line_no} 行目が 13 桁の数字ではありません")
        if value not in numbers:
            numbers.append(value)
    return numbers


def fetch_gbiz(token: str, number: str) -> Candidate | None:
    """gBizINFO から法人番号で社名・所在地を引く。見つからなければ None。"""
    request = urllib.request.Request(
        f"{GBIZ_BASE}/{urllib.parse.quote(number)}",
        headers={"X-hojinInfo-api-token": token, "Accept": "application/json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            payload = json.load(response)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return None
        raise
    finally:
        time.sleep(1)
    # 応答の形が想定と違えば（辞書でない・一覧でない）、見つからなかったものとして扱う
    if not isinstance(payload, dict):
        return None
    records = payload.get("hojin-infos") or []
    if not isinstance(records, list) or not records or not isinstance(records[0], dict):
        return None
    record = records[0]
    name = str(record.get("name", "")).strip()
    if str(record.get("corporate_number", "")).strip() != number or not name:
        return None
    return Candidate(
        corporate_number=number,
        name=name,
        location=str(record.get("location", "")).strip(),
        industry="",
        source_type="gbizinfo",
        source_url=GBIZ_PROFILE_URL.format(number),
    )


def merge(listed: list[Candidate], extra: list[Candidate]) -> list[Candidate]:
    """同じ法人番号は EDINET の行を残す（業種まで公的な値で埋まっているため）。"""
    merged = {c.corporate_number: c for c in extra}
    merged.update({c.corporate_number: c for c in listed})
    return sorted(merged.values(), key=lambda c: c.corporate_number)


def write_csv(records: list[Candidate], output: Path | None) -> None:
    fetched_at = datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    as_of = datetime.now(ZoneInfo("Asia/Tokyo")).date().isoformat()

    def write(stream: io.TextIOBase) -> None:
        writer = csv.writer(stream)
        writer.writerow(HEADER)
        for c in records:
            writer.writerow([
                c.corporate_number, c.name, "", "", c.location, c.industry, "",
                c.source_type, c.source_url, as_of, fetched_at,
            ])

    if output is None:
        write(sys.stdout)
        return
    output.parent.mkdir(parents=True, exist_ok=True)
    if output.exists():
        raise FileExistsError(f"refusing to overwrite existing output: {output}")
    with tempfile.NamedTemporaryFile(
        mode="w", encoding="utf-8", newline="", dir=output.parent,
        prefix=output.name + ".", suffix=".partial", delete=False,
    ) as stream:
        temporary = Path(stream.name)
        write(stream)
    try:
        temporary.replace(output)
    except Exception:
        temporary.unlink(missing_ok=True)
        raise


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="上場企業を法人番号の公的な一覧から候補CSVにします")
    parser.add_argument("--edinet-zip", type=Path, required=True, help="EDINET コードリスト（Edinetcode.zip）")
    parser.add_argument(
        "--industry", action="append", default=[],
        help="提出者業種で絞る（例: 情報・通信業）。複数指定できる。省略すると上場企業すべて",
    )
    parser.add_argument("--numbers", type=Path, help="足す法人番号の一覧（1 行 1 件）。GBIZINFO_API_TOKEN が必要")
    parser.add_argument("--output", type=Path, help="出力CSV。省略時は標準出力")
    args = parser.parse_args(argv)

    token = os.environ.get("GBIZINFO_API_TOKEN", "").strip()
    if args.numbers is not None and not token:
        parser.error("--numbers を使うときは GBIZINFO_API_TOKEN が必要です。値はコマンドライン引数に渡さないでください")
    try:
        listed = parse_edinet(read_edinet_csv_bytes(args.edinet_zip.read_bytes()), set(args.industry))
        extra: list[Candidate] = []
        missing: list[str] = []
        if args.numbers is not None:
            listed_numbers = {c.corporate_number for c in listed}
            for number in read_numbers(args.numbers.read_text(encoding="utf-8")):
                if number in listed_numbers:
                    continue
                found = fetch_gbiz(token, number)
                if found is None:
                    missing.append(number)
                else:
                    extra.append(found)
        records = merge(listed, extra)
        write_csv(records, args.output)
    except (OSError, ValueError, zipfile.BadZipFile, urllib.error.URLError, UnicodeDecodeError) as exc:
        print(f"候補の作成に失敗: {exc}", file=sys.stderr)
        return 1
    print(f"候補を出力: {len(records)}件（上場 {len(listed)} 件・法人番号の一覧から {len(extra)} 件）", file=sys.stderr)
    if missing:
        print(f"gBizINFO で見つからなかった法人番号: {', '.join(missing)}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
