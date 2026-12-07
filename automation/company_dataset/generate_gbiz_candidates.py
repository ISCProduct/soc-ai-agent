#!/usr/bin/env python3
"""gBizINFO の法人検索から、企業データ取込用の候補CSVを生成する。

この出力は社名キーワードで集めた候補であり、IT企業と確定したリストではない。
業種情報を誤って付与しないよう industry は空欄にする。LLMや有料検索APIは使わない。

使い方:
  GBIZINFO_API_TOKEN=... python3 automation/company_dataset/generate_gbiz_candidates.py \
    --target 40000 --output /tmp/companies.csv
"""

from __future__ import annotations

import argparse
import csv
import json
import os
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import UTC, datetime
from pathlib import Path
from zoneinfo import ZoneInfo

BASE = os.environ.get("GBIZINFO_BASE_URL", "https://api.info.gbiz.go.jp/hojin/v2/hojin")
PROFILE_URL = "https://info.gbiz.go.jp/hojin/ichiran?hojinBango={}"
KEYWORDS = [
    "ソフト", "インフォメーション", "情報システム", "システムズ", "ソリューション",
    "コンピュータ", "システム", "情報", "ネットワーク", "データ", "デジタル",
    "テクノロジ", "インフォ", "ＩＴ", "アイティー", "ネット", "クラウド", "ＡＩ",
    "ウェブ", "ウエブ", "ドットコム", "テック", "エンジニアリング",
]
EXCLUDE = [
    "建設", "工事", "不動産", "銀行", "信用金庫", "保険", "証券", "病院", "医療",
    "学校", "大学", "組合", "食品", "製薬", "運輸", "ホテル", "住宅", "レストラン",
    "フード", "外食", "生命", "損害", "鉄道", "電鉄", "百貨店", "クリニック", "介護",
    "福祉", "ガス", "海運",
]
CORPORATE_TYPES = "301,302,303,304,399"
LIMIT = 1000


def search(token: str, **params: str | int) -> list[dict[str, object]]:
    request_url = BASE + "?" + urllib.parse.urlencode(params)
    request = urllib.request.Request(
        request_url,
        headers={"X-hojinInfo-api-token": token, "Accept": "application/json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            payload = json.load(response)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return []
        raise
    time.sleep(1)
    records = payload.get("hojin-infos") or []
    if not isinstance(records, list):
        raise ValueError("gBizINFO response has an invalid hojin-infos field")
    return records


def pages(token: str, **params: str | int) -> list[dict[str, object]]:
    result: list[dict[str, object]] = []
    for page in range(1, 11):
        current = search(token, **params, page=page)
        result.extend(current)
        if len(current) < int(params["limit"]):
            break
    return result


def valid_record(record: dict[str, object]) -> tuple[str, str, str] | None:
    number = str(record.get("corporate_number", "")).strip()
    name = str(record.get("name", "")).strip()
    location = str(record.get("location", "")).strip()
    if len(number) != 13 or not number.isascii() or not number.isdigit() or not name:
        return None
    if any(term in name for term in EXCLUDE):
        return None
    return number, name, location


def collect(token: str, target: int) -> list[tuple[str, str, str]]:
    found: dict[str, tuple[str, str, str]] = {}
    for keyword in KEYWORDS:
        records = pages(token, name=keyword, corporate_type=CORPORATE_TYPES, limit=LIMIT)
        records.sort(key=lambda item: str(item.get("corporate_number", "")))
        for record in records:
            parsed = valid_record(record)
            if parsed is not None:
                found.setdefault(parsed[0], parsed)
                if len(found) >= target:
                    return sorted(found.values())
    return sorted(found.values())


def write_csv(records: list[tuple[str, str, str]], output: Path | None) -> None:
    fetched_at = datetime.now(UTC).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    as_of = datetime.now(ZoneInfo("Asia/Tokyo")).date().isoformat()

    def write(stream: object) -> None:
        writer = csv.writer(stream)
        writer.writerow([
            "corporate_number", "name", "description", "main_business", "location", "industry", "website_url",
            "source_type", "source_url", "as_of", "fetched_at",
        ])
        for number, name, location in records:
            writer.writerow([
                number, name, "", "", location, "", "", "gbizinfo", PROFILE_URL.format(number), as_of, fetched_at,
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


def main() -> int:
    parser = argparse.ArgumentParser(description="gBizINFOから企業調査候補CSVを作成します")
    parser.add_argument("--target", type=int, default=40000, help="最大候補件数（既定: 40000）")
    parser.add_argument("--output", type=Path, help="出力CSV。省略時は標準出力")
    args = parser.parse_args()
    if args.target <= 0:
        parser.error("--target は正の整数にしてください")
    token = os.environ.get("GBIZINFO_API_TOKEN", "").strip()
    if not token:
        parser.error("GBIZINFO_API_TOKEN が必要です。値はコマンドライン引数に渡さないでください")
    try:
        records = collect(token, args.target)
        write_csv(records, args.output)
    except (OSError, ValueError, urllib.error.URLError) as exc:
        print(f"gBizINFO候補の取得に失敗: {exc}", file=sys.stderr)
        return 1
    print(f"候補を出力: {len(records)}件（IT企業確定ではありません）", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
