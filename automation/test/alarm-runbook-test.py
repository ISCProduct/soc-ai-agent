#!/usr/bin/env python3
"""アラームの説明に対処手順（Runbook）のリンクがあり、飛び先の節が実在することを検査する（SOCAIAGENT-1069）。

通知から1クリックで初動の手順へ行けるようにしている。リンクが無い・アンカーが消えていると、
深夜に鳴ったときに手順が開けない（GitHub はアンカーが無くてもページは開くので気付きにくい）。

使い方: python3 automation/test/alarm-runbook-test.py
"""

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
RUNBOOK = ROOT / "docs/wiki/incident-first-response.md"
ENVS = ROOT / "infra/terraform/environments"
LINK = re.compile(r"Runbook: \$\{local\.runbook_url\}#([A-Za-z0-9_-]+)")


def main() -> int:
    if not RUNBOOK.exists():
        print(f"NG   {RUNBOOK.relative_to(ROOT)} がありません")
        return 1
    anchors = set(re.findall(r'<a name="([^"]+)"></a>', RUNBOOK.read_text(encoding="utf-8")))

    errors: list[str] = []
    checked = 0
    for tf in sorted(ENVS.glob("*/*.tf")):
        text = tf.read_text(encoding="utf-8")
        rel = tf.relative_to(ROOT)
        if "local.runbook_url" in text or 'resource "aws_cloudwatch_metric_alarm"' in text:
            env_main = (tf.parent / "alarms.tf").read_text(encoding="utf-8")
            if 'runbook_url = "https://github.com/ISCProduct/soc-ai-agent/blob/main/docs/wiki/incident-first-response.md"' not in env_main:
                errors.append(f"{tf.parent.name}/alarms.tf に runbook_url がありません")
        # アラームごとに説明を見る（次の resource までを1ブロックとする）
        for block in re.split(r"(?m)^(?=resource )", text):
            m = re.match(r'resource "(aws_cloudwatch_metric_alarm|aws_cloudwatch_event_target)" "([^"]+)"', block)
            if not m:
                continue
            checked += 1
            links = LINK.findall(block)
            if not links:
                errors.append(f"{rel}: {m.group(2)} の説明に Runbook がありません")
            for a in links:
                if a not in anchors:
                    errors.append(f"{rel}: {m.group(2)} の Runbook のアンカー #{a} が {RUNBOOK.name} にありません")
            for d in re.findall(r'alarm_description\s*=\s*"(.*)"', block):
                if len(d) > 1024:
                    errors.append(f"{rel}: {m.group(2)} の説明が1024文字を超えています")

    if checked == 0:
        errors.append("アラームが1件も見つかりません（検査の書き方を確認）")
    for e in errors:
        print("NG  ", e)
    if errors:
        return 1
    print(f"PASS ({checked} 件)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
