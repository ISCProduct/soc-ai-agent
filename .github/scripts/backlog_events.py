"""共有ジョブ内で課題の同期とコメント通知の対象イベントを振り分ける。"""

import json
import os
from pathlib import Path


def actions(event, payload):
    if event == "push":
        created = payload.get("created") and payload["ref"] not in {
            "refs/heads/main", "refs/heads/develop", "refs/heads/release"
        }
        return bool(created), True
    if event == "pull_request":
        return True, payload["action"] in {"opened", "synchronize", "reopened", "closed"}
    return event == "workflow_dispatch", False


if __name__ == "__main__":
    sync, notify = actions(
        os.environ["GITHUB_EVENT_NAME"],
        json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8")),
    )
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print(f"sync={str(sync).lower()}", file=output)
        print(f"notify={str(notify).lower()}", file=output)
