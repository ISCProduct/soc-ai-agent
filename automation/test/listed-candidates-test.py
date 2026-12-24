#!/usr/bin/env python3
"""automation/company_dataset/generate_listed_candidates.py の検査（SOCAIAGENT-1036）。

EDINET コードリストを模した cp932 の CSV（zip）と、偽の gBizINFO で動かす。
ネットワークも秘密情報も使わない。
"""
import csv
import importlib.util
import io
import json
import os
import sys
import tempfile
import zipfile
from pathlib import Path
from unittest import mock

REPO = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location(
    "generate_listed_candidates", REPO / "automation/company_dataset/generate_listed_candidates.py"
)
mod = importlib.util.module_from_spec(spec)
assert spec.loader is not None
# dataclass は読み込み中のモジュールを sys.modules から引くので、先に登録する
sys.modules[spec.name] = mod
spec.loader.exec_module(mod)

FAILED: list[str] = []


def check(name: str, ok: bool, detail: object = "") -> None:
    if ok:
        print(f"OK   {name}")
    else:
        print(f"FAIL {name} {detail}")
        FAILED.append(name)


HEADER = ["ＥＤＩＮＥＴコード", "提出者種別", "上場区分", "連結の有無", "資本金", "決算日", "提出者名",
          "提出者名（英字）", "提出者名（ヨミ）", "所在地", "提出者業種", "証券コード", "提出者法人番号"]


def edinet_zip(rows: list[list[str]], header: list[str] = HEADER) -> bytes:
    text = io.StringIO()
    writer = csv.writer(text)
    # 1 行目はメタ情報（実際のコードリストと同じ）
    writer.writerow(["ダウンロード実行日", "2026年12月22日現在", "件数", str(len(rows))])
    writer.writerow(header)
    for r in rows:
        writer.writerow(r)
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as z:
        z.writestr("EdinetcodeDlInfo.csv", text.getvalue().encode("cp932"))
    return buf.getvalue()


def row(code: str, listing: str, name: str, location: str, industry: str, number: str) -> list[str]:
    return [code, "内国法人・組合", listing, "有", "100", "12月31日", name, "", "", location, industry, "", number]


ROWS = [
    row("E00001", "上場", "テスト情報株式会社", "東京都渋谷区", "情報・通信業", "1000000000001"),
    row("E00002", "上場", "テストサービス株式会社", "東京都港区", "サービス業", "1000000000002"),
    row("E00003", "非上場", "非上場株式会社", "大阪府大阪市", "情報・通信業", "1000000000003"),
    # 法人番号の無い・形の違う提出者は除く
    row("E00004", "上場", "番号なし株式会社", "東京都", "情報・通信業", ""),
    row("E00005", "上場", "番号が短い株式会社", "東京都", "情報・通信業", "12345"),
    # 同じ法人番号が 2 行あっても 1 件にする
    row("E00006", "上場", "テスト情報株式会社", "東京都渋谷区", "情報・通信業", "1000000000001"),
]

# --- EDINET コードリストの読み方 ---
raw = mod.read_edinet_csv_bytes(edinet_zip(ROWS))
got = mod.parse_edinet(raw, set())
check("上場で法人番号のある提出者だけを、法人番号の順に 1 件ずつ候補にする",
      [c.corporate_number for c in got] == ["1000000000001", "1000000000002"], got)
first = got[0]
check("社名・所在地・業種（公的な分類）と出典を入れる",
      (first.name, first.location, first.industry, first.source_type, first.source_url)
      == ("テスト情報株式会社", "東京都渋谷区", "情報・通信業", "edinet", mod.EDINET_CODELIST_URL), first)
only_it = mod.parse_edinet(raw, {"情報・通信業"})
check("業種を指定すると、その業種の提出者だけにする",
      [c.corporate_number for c in only_it] == ["1000000000001"], only_it)
both = mod.parse_edinet(raw, {"情報・通信業", "サービス業"})
check("業種は複数指定できる", len(both) == 2, both)

try:
    mod.parse_edinet(mod.read_edinet_csv_bytes(edinet_zip(ROWS, [h for h in HEADER if h != "上場区分"])), set())
    check("必要な列が無ければ誤りにする（上場区分）", False, "例外が出ない")
except ValueError as exc:
    check("必要な列が無ければ誤りにする（上場区分）", "上場区分" in str(exc), exc)
try:
    mod.parse_edinet(mod.read_edinet_csv_bytes(edinet_zip(ROWS, HEADER[:-1])), set())
    check("法人番号の列が無ければ誤りにする", False, "例外が出ない")
except ValueError as exc:
    check("法人番号の列が無ければ誤りにする", "提出者法人番号" in str(exc), exc)

empty_zip = io.BytesIO()
with zipfile.ZipFile(empty_zip, "w") as z:
    z.writestr("readme.txt", "x")
try:
    mod.read_edinet_csv_bytes(empty_zip.getvalue())
    check("zip に CSV が無ければ誤りにする", False, "例外が出ない")
except ValueError:
    check("zip に CSV が無ければ誤りにする", True)

# --- 法人番号の一覧 ---
check("空行と # のコメントを読み飛ばし、重複を 1 件にする",
      mod.read_numbers("# 上場していない企業\n1000000000009\n\n1000000000009  # 重複\n1000000000008\n")
      == ["1000000000009", "1000000000008"])
try:
    mod.read_numbers("1000000000009\n12345\n")
    check("13 桁の数字でない行は誤りにする（行番号つき）", False, "例外が出ない")
except ValueError as exc:
    check("13 桁の数字でない行は誤りにする（行番号つき）", "2 行目" in str(exc), exc)


# --- gBizINFO から引く ---
class FakeResponse(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *a):
        return False


def fake_gbiz(records_by_number: dict[str, dict]):
    seen: list[tuple[str, str]] = []

    def urlopen(request, timeout=30):
        url = request.full_url
        number = url.rsplit("/", 1)[1]
        seen.append((url, request.get_header("X-hojininfo-api-token")))
        if number not in records_by_number:
            raise mod.urllib.error.HTTPError(url, 404, "Not Found", {}, None)
        return FakeResponse(json.dumps({"hojin-infos": [records_by_number[number]]}).encode())

    return urlopen, seen


urlopen, seen = fake_gbiz({"1000000000009": {"corporate_number": "1000000000009", "name": "未上場テック株式会社", "location": "東京都品川区"}})
with mock.patch.object(mod.urllib.request, "urlopen", urlopen), mock.patch.object(mod.time, "sleep", lambda s: None):
    found = mod.fetch_gbiz("tok", "1000000000009")
    missing = mod.fetch_gbiz("tok", "1000000000007")
check("gBizINFO から社名・所在地を引き、出典を gBizINFO の法人のページにする",
      found is not None and (found.name, found.location, found.industry, found.source_type, found.source_url)
      == ("未上場テック株式会社", "東京都品川区", "", "gbizinfo", mod.GBIZ_PROFILE_URL.format("1000000000009")), found)
check("見つからない法人番号（404）は None", missing is None)
check("トークンはヘッダーで送り、URL に入れない",
      all(tok == "tok" and "tok" not in url for url, tok in seen), seen)

urlopen, _ = fake_gbiz({"1000000000009": {"corporate_number": "1000000000006", "name": "別の会社"}})
with mock.patch.object(mod.urllib.request, "urlopen", urlopen), mock.patch.object(mod.time, "sleep", lambda s: None):
    check("返ってきた法人番号が違えば使わない", mod.fetch_gbiz("tok", "1000000000009") is None)

def fake_payload(payload):
    def urlopen(request, timeout=30):
        return FakeResponse(json.dumps(payload).encode())
    return urlopen


for label, payload in [("hojin-infos の要素が辞書でない", {"hojin-infos": ["1000000000009"]}),
                       ("応答が辞書でない", ["1000000000009"])]:
    with mock.patch.object(mod.urllib.request, "urlopen", fake_payload(payload)), mock.patch.object(mod.time, "sleep", lambda s: None):
        try:
            got = mod.fetch_gbiz("tok", "1000000000009")
            check(f"{label}なら None（例外にしない）", got is None, got)
        except Exception as exc:  # noqa: BLE001  例外になったら失敗として記録する
            check(f"{label}なら None（例外にしない）", False, repr(exc))

# --- 合わせ方 ---
listed = mod.parse_edinet(raw, {"情報・通信業"})
extra = [mod.Candidate("1000000000001", "別名", "", "", "gbizinfo", "https://example.invalid"),
         mod.Candidate("1000000000009", "未上場テック株式会社", "東京都品川区", "", "gbizinfo", "https://example.invalid")]
merged = mod.merge(listed, extra)
check("同じ法人番号は EDINET の行を残し、法人番号の順に並べる",
      [(c.corporate_number, c.source_type) for c in merged]
      == [("1000000000001", "edinet"), ("1000000000009", "gbizinfo")], merged)

# --- コマンドとして ---
with tempfile.TemporaryDirectory() as d:
    zpath = Path(d) / "Edinetcode.zip"
    zpath.write_bytes(edinet_zip(ROWS))
    out = Path(d) / "out.csv"
    with mock.patch.dict(os.environ, {"GBIZINFO_API_TOKEN": ""}):
        rc = mod.main(["--edinet-zip", str(zpath), "--industry", "情報・通信業", "--output", str(out)])
    lines = list(csv.reader(out.open(encoding="utf-8")))
    check("取込用の列（generate_gbiz_candidates.py と同じ）で書く", rc == 0 and lines[0] == mod.HEADER, lines[:1])
    check("1 件が import-company-dataset の必須列を満たす",
          len(lines) == 2 and lines[1][0] == "1000000000001" and lines[1][7] == "edinet"
          and lines[1][8].startswith("https://") and lines[1][9] and lines[1][10], lines)

    rc2 = mod.main(["--edinet-zip", str(zpath), "--output", str(out)])
    check("出力先が既にあれば上書きしない", rc2 == 1)

    numbers = Path(d) / "numbers.txt"
    numbers.write_text("1000000000009\n", encoding="utf-8")
    with mock.patch.dict(os.environ, {"GBIZINFO_API_TOKEN": ""}):
        try:
            mod.main(["--edinet-zip", str(zpath), "--numbers", str(numbers)])
            check("--numbers はトークンが無ければ止める", False, "止まらない")
        except SystemExit as exc:
            check("--numbers はトークンが無ければ止める", exc.code == 2, exc.code)

    # 一覧にある法人番号は、上場企業の行があるので gBizINFO に問い合わせない。無い番号だけ引く
    numbers.write_text("1000000000001\n1000000000009\n", encoding="utf-8")
    out2 = Path(d) / "out2.csv"
    urlopen, seen = fake_gbiz({"1000000000009": {"corporate_number": "1000000000009", "name": "未上場テック株式会社", "location": "東京都品川区"}})
    with mock.patch.dict(os.environ, {"GBIZINFO_API_TOKEN": "tok"}), \
            mock.patch.object(mod.urllib.request, "urlopen", urlopen), mock.patch.object(mod.time, "sleep", lambda s: None):
        rc3 = mod.main(["--edinet-zip", str(zpath), "--industry", "情報・通信業", "--numbers", str(numbers), "--output", str(out2)])
    rows2 = list(csv.reader(out2.open(encoding="utf-8")))[1:]
    check("一覧にある法人番号は問い合わせず、無い番号だけ gBizINFO から足す",
          rc3 == 0 and [url.rsplit("/", 1)[1] for url, _ in seen] == ["1000000000009"]
          and [(r[0], r[7]) for r in rows2] == [("1000000000001", "edinet"), ("1000000000009", "gbizinfo")], (seen, rows2))

if FAILED:
    print(f"\n{len(FAILED)} 件失敗")
    sys.exit(1)
print("\nすべて成功")
