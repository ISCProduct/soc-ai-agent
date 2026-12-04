#!/usr/bin/env python3
"""gBizINFO基本情報CSVを候補法人番号で照合し、事業概要・URL付き取込CSVを作る。"""

from __future__ import annotations

import argparse
import csv
import io
import sys
import tempfile
import zipfile
from datetime import UTC, datetime
from pathlib import Path
from urllib.parse import urlparse
from zoneinfo import ZoneInfo

OUTPUT_COLUMNS = [
    "corporate_number", "name", "description", "main_business", "location",
    "industry", "website_url", "registry_closed_on", "is_active", "source_type",
    "source_url", "as_of", "fetched_at",
]
HEADER_ALIASES = {
    "corporate_number": {"法人番号", "corporate_number"},
    "name": {"商号又は名称", "商号または名称", "法人名", "name"},
    "location": {"登記住所", "本店所在地", "所在地", "location"},
    "main_business": {"事業概要", "business_summary", "main_business"},
    "website_url": {"WebサイトURL", "企業ホームページ", "company_url", "website_url"},
    "industry": {"事業種目", "industry"},
    "registry_closed_on": {"登記記録の閉鎖等年月日", "registry_closed_on"},
    "registry_status": {"状態", "status"},
}


def normalize_header(value: str) -> str:
    return value.replace("\ufeff", "").strip().casefold()


def map_headers(headers: list[str]) -> dict[str, str]:
    normalized = {normalize_header(header): header for header in headers}
    result: dict[str, str] = {}
    for field, aliases in HEADER_ALIASES.items():
        for alias in aliases:
            original = normalized.get(normalize_header(alias))
            if original:
                result[field] = original
                break
    missing = {"corporate_number", "name", "location", "main_business", "website_url", "registry_status"} - result.keys()
    if missing:
        raise ValueError("gBizINFO CSVに必須列がありません: " + ", ".join(sorted(missing)))
    return result


def open_records(path: Path):
    if zipfile.is_zipfile(path):
        archive = zipfile.ZipFile(path)
        csv_names = [name for name in archive.namelist() if name.lower().endswith(".csv")]
        if len(csv_names) != 1:
            archive.close()
            raise ValueError("ZIPにはCSVファイルが1つだけ必要です")
        binary = archive.open(csv_names[0])
        stream = io.TextIOWrapper(binary, encoding="utf-8-sig", newline="")
        return archive, stream
    stream = path.open(encoding="utf-8-sig", newline="")
    return None, stream


def valid_http_url(value: str) -> str:
    value = value.strip()
    try:
        parsed = urlparse(value)
    except ValueError:
        return ""
    if parsed.scheme not in {"http", "https"} or not parsed.netloc or parsed.username or parsed.password or len(value) > 500:
        return ""
    return value


def enrich(candidates_path: Path, basic_path: Path, output_path: Path) -> tuple[int, int, int, int, int, int, int]:
    candidates: dict[str, dict[str, str]] = {}
    with candidates_path.open(encoding="utf-8-sig", newline="") as source:
        for row in csv.DictReader(source):
            number = (row.get("corporate_number") or "").strip()
            if number:
                candidates[number] = row
    if not candidates:
        raise ValueError("候補CSVに法人番号付き企業がありません")

    archive, stream = open_records(basic_path)
    try:
        reader = csv.DictReader(stream)
        if not reader.fieldnames:
            raise ValueError("gBizINFO CSVが空です")
        columns = map_headers(reader.fieldnames)
        matched: dict[str, dict[str, str]] = {}
        for row in reader:
            number = (row.get(columns["corporate_number"]) or "").strip()
            if number in candidates and number not in matched:
                matched[number] = row
    finally:
        stream.close()
        if archive:
            archive.close()

    fetched_at = datetime.now(UTC).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    as_of = datetime.now(ZoneInfo("Asia/Tokyo")).date().isoformat()
    website_count = business_count = industry_count = enriched_count = closed_count = 0
    output_path.parent.mkdir(parents=True, exist_ok=True)
    if output_path.exists():
        raise FileExistsError(f"refusing to overwrite existing output: {output_path}")
    with tempfile.NamedTemporaryFile(
        mode="w", encoding="utf-8", newline="", dir=output_path.parent,
        prefix=output_path.name + ".", suffix=".partial", delete=False,
    ) as target:
        temporary = Path(target.name)
        writer = csv.DictWriter(target, fieldnames=OUTPUT_COLUMNS)
        writer.writeheader()
        for number, candidate in candidates.items():
            source = matched.get(number, {})
            summary = (source.get(columns["main_business"]) or "").strip() if source else ""
            website = valid_http_url(source.get(columns["website_url"]) or "") if source else ""
            industry_column = columns.get("industry")
            industry = (source.get(industry_column) or "").strip() if source and industry_column else ""
            if len(industry) > 100:
                industry = ""
            closed_date_column = columns.get("registry_closed_on")
            closed_date = (source.get(closed_date_column) or "").strip() if source and closed_date_column else ""
            is_closed = bool(source and (source.get(columns["registry_status"]) or "").strip() == "閉鎖")
            name = (source.get(columns["name"]) or "").strip() if source else ""
            location = (source.get(columns["location"]) or "").strip() if source else ""
            if len(location) > 255:
                location = ""
            if not (summary or website or industry or is_closed):
                continue
            enriched_count += 1
            website_count += bool(website)
            business_count += bool(summary)
            industry_count += bool(industry)
            closed_count += is_closed
            writer.writerow({
                "corporate_number": number,
                "name": name or candidate.get("name", ""),
                "description": "",
                "main_business": summary,
                "location": location or candidate.get("location", ""),
                "industry": industry,
                "website_url": website,
                "registry_closed_on": closed_date if is_closed else "",
                "is_active": "false" if is_closed else "",
                "source_type": "gbizinfo",
                "source_url": candidate.get("source_url", ""),
                "as_of": as_of,
                "fetched_at": fetched_at,
            })
    try:
        temporary.replace(output_path)
    except Exception:
        temporary.unlink(missing_ok=True)
        raise
    return len(candidates), len(matched), enriched_count, business_count, website_count, industry_count, closed_count


def main() -> int:
    parser = argparse.ArgumentParser(description="gBizINFO基本CSVから候補企業の事業概要とURLを照合します")
    parser.add_argument("--companies", type=Path, required=True, help="gBizINFO検索で生成した候補CSV")
    parser.add_argument("--basic-info", type=Path, required=True, help="gBizINFO基本情報CSVまたはZIP")
    parser.add_argument("--output", type=Path, required=True, help="出典付き取込CSVの新規出力先")
    args = parser.parse_args()
    try:
        result = enrich(args.companies, args.basic_info, args.output)
    except (OSError, ValueError, zipfile.BadZipFile, csv.Error) as exc:
        print(f"gBizINFO基本情報の照合に失敗: {exc}", file=sys.stderr)
        return 1
    candidates, matched, enriched, business, website, industry, closed = result
    print(
        f"候補 {candidates}件 / gBizINFO基本情報と照合 {matched}件 / 補完対象 {enriched}件 / "
        f"事業概要 {business}件 / 公式URL {website}件 / 業種 {industry}件 / 閉鎖 {closed}件",
        file=sys.stderr,
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
