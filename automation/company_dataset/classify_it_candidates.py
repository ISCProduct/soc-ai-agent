#!/usr/bin/env python3
"""公的な業種・事業概要を使い、IT候補の確認優先度レポートを作る。"""

from __future__ import annotations

import argparse
import csv
import re
import sys
from collections import Counter
from pathlib import Path

IT_ACTIVITY = re.compile(
    r"情報処理|情報サービス|ソフトウェア.{0,20}(開発|設計|提供|販売|制作|受託)|"
    r"(開発|設計|提供|販売|制作|受託).{0,20}ソフトウェア|"
    r"システム.{0,20}(開発|設計|構築|提供|運用|保守)|"
    r"(開発|設計|構築|提供|運用|保守).{0,20}システム|"
    r"インターネット附随サービス|ウェブ情報検索サービス|データセンター|"
    r"クラウドサービス|SaaS|アプリケーション.{0,20}(開発|提供)",
    re.IGNORECASE,
)
NAME_CUES = re.compile(
    r"ソフト|システム|情報処理|情報サービス|インターネット|ネットワーク|"
    r"クラウド|データ|デジタル|テクノロジ|ＩＴ|IT|アイティー|ウェブ|ウエブ|"
    r"アプリ|ソリューション|エンジニア",
    re.IGNORECASE,
)
CLASSIFICATION = re.compile(r"(?:^|[-:])(?:39[1-9]|40[1-9])(?:[-:]|$)")


def classify(name: str, industry: str, business: str) -> tuple[str, str]:
    if CLASSIFICATION.search(industry):
        return "日本標準産業分類39・40", "事業概要欄に細分類コード391–409"
    has_it_activity = bool(IT_ACTIVITY.search(business))
    is_info_comm = industry.startswith("G:") or "情報通信業" in industry
    if has_it_activity and is_info_comm:
        return "情報通信業・事業概要にIT事業あり", "gBizINFO事業概要にIT事業を示す記述"
    if has_it_activity:
        return "他業種・事業概要にIT事業あり", "gBizINFO事業概要にIT事業を示す記述。主業種は別分類"
    if is_info_comm:
        return "情報通信業・要確認", "大分類のみ。通信・放送・コンテンツ等を含み得る"
    if NAME_CUES.search(name):
        return "社名キーワードのみ", "社名から抽出した候補。事業内容・業種の裏付けなし"
    return "根拠不足", "事業概要・対象業種の根拠なし"


def main() -> int:
    parser = argparse.ArgumentParser(description="gBizINFO企業候補のIT事業確認レポートを作成します")
    parser.add_argument("--candidates", type=Path, required=True)
    parser.add_argument("--enriched", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    try:
        enriched: dict[str, dict[str, str]] = {}
        with args.enriched.open(encoding="utf-8-sig", newline="") as source:
            for row in csv.DictReader(source):
                enriched[row["corporate_number"].strip()] = row
        counts: Counter[str] = Counter()
        args.output.parent.mkdir(parents=True, exist_ok=True)
        with args.candidates.open(encoding="utf-8-sig", newline="") as source, args.output.open(
            "x", encoding="utf-8", newline=""
        ) as target:
            writer = csv.DictWriter(target, fieldnames=[
                "corporate_number", "name", "classification", "evidence", "industry",
                "main_business", "website_url", "registry_closed_on", "is_active", "source_url",
            ])
            writer.writeheader()
            for candidate in csv.DictReader(source):
                number = candidate["corporate_number"].strip()
                row = enriched.get(number, {})
                name = row.get("name") or candidate.get("name", "")
                industry = row.get("industry", "")
                business = row.get("main_business", "")
                closed = row.get("is_active", "true").strip().lower() == "false"
                if closed:
                    classification, evidence = "対象外（登記閉鎖）", "gBizINFO基本情報の状態が閉鎖"
                else:
                    classification, evidence = classify(name, industry, business)
                counts[classification] += 1
                writer.writerow({
                    "corporate_number": number,
                    "name": name,
                    "classification": classification,
                    "evidence": evidence,
                    "industry": industry,
                    "main_business": business,
                    "website_url": row.get("website_url", ""),
                    "registry_closed_on": row.get("registry_closed_on", ""),
                    "is_active": row.get("is_active", "true") or "true",
                    "source_url": candidate.get("source_url", ""),
                })
    except (OSError, KeyError, csv.Error) as exc:
        print(f"分類レポートの作成に失敗: {exc}", file=sys.stderr)
        return 1
    print(f"候補 {sum(counts.values())}件", file=sys.stderr)
    for label, count in counts.most_common():
        print(f"{label}: {count}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
