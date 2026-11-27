"""Read-only comparison of the two supplied order-list snapshots.

Output intentionally excludes accounts, passwords, names and raw sub_order data.
"""

import argparse
import json
from datetime import datetime
from decimal import Decimal
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    attachments = Path("C:/Users/LeChuangbb/.codex/attachments")
    parser.add_argument("--local", type=Path, default=attachments / "1465ad87-9dfe-4e06-9464-b150d8b705fa/Pasted text.txt")
    parser.add_argument("--upstream", type=Path, default=attachments / "0049c504-063b-4a07-9763-aec2e576c394/Pasted text.txt")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    local = json.loads(args.local.read_text(encoding="utf-8-sig"))["data"]["records"]
    upstream = json.loads(args.upstream.read_text(encoding="utf-8-sig"))["data"]["list"]
    matched = []
    extras = []
    for row in upstream:
        aid = row.get("agg_order_id")
        matches = [item for item in local if aid and item.get("agg_order_id") == aid]
        if matches:
            for item in matches:
                # These supplied snapshots use +08:00 locally and naive upstream
                # timestamps. Interpret both as their displayed Shanghai time.
                local_time = datetime.fromisoformat(item["addtime"]).replace(tzinfo=None)
                remote_time = datetime.fromisoformat(row["created"]).replace(tzinfo=None)
                matched.append({
                    "local_id": item["id"], "upstream_id": row["w_order_id"],
                    "agg_order_id": aid, "created": row["created"],
                    "local_delay_seconds": (local_time - remote_time).total_seconds(),
                    "same_account": item["user"] == row["account"],
                    "same_count": item["num"] == row["num"],
                    "local_price": item["price"], "upstream_cost": row["cost"],
                })
            continue
        related = []
        for other in upstream:
            if not other.get("agg_order_id") or row["account"] != other["account"] or row["app"] != other["app"]:
                continue
            related.append({
                "upstream_id": other["w_order_id"], "agg_order_id": other["agg_order_id"],
                "created": other["created"],
                "gap_seconds": (datetime.fromisoformat(other["created"]) - datetime.fromisoformat(row["created"])).total_seconds(),
            })
        extras.append({
            "upstream_id": row["w_order_id"], "agg_order_id": aid,
            "status": row["status"], "created": row["created"],
            "updated": row["updated"], "cost": row["cost"],
            "same_account_and_app_orders": related,
        })
    result = {
        "snapshot_counts": {"local": len(local), "upstream": len(upstream)},
        "matched_count": len(matched), "matched": matched,
        "unmatched_upstream": extras,
        "unmatched_upstream_displayed_cost_sum": str(sum((Decimal(str(row["cost"])) for row in extras), Decimal(0))),
        "local_not_in_upstream_page": [
            {"local_id": row["id"], "agg_order_id": row["agg_order_id"]}
            for row in local if row["agg_order_id"] not in {item.get("agg_order_id") for item in upstream}
        ],
    }
    text = json.dumps(result, ensure_ascii=True, indent=2)
    if args.output:
        args.output.write_text(text + "\n", encoding="utf-8")
    else:
        print(text)


if __name__ == "__main__":
    main()
