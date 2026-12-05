#!/usr/bin/env python3
"""校验并归一化智能筛图 JSON 裁决结果（Python 3 纯标准库，零外部依赖）。"""
import json
import sys


def validate_decision(raw_text: str, total_slots: int = 0) -> dict:
    text = (raw_text or "").strip()
    start = text.find("{")
    end = text.rfind("}")
    if start >= 0 and end > start:
        text = text[start : end + 1]
    data = json.loads(text)
    if not isinstance(data, dict):
        raise ValueError("裁决结果必须是 JSON 对象")
    items = data.get("items")
    if not isinstance(items, list) or not items:
        raise ValueError("items 必须是非空数组")

    primary_seen = False
    normalized = []
    for raw in items:
        if not isinstance(raw, dict):
            continue
        idx = int(raw.get("index", 0))
        if idx < 1 or (total_slots > 0 and idx > total_slots):
            continue
        keep = bool(raw.get("keep", False))
        role = str(raw.get("role") or "").strip().lower()
        if not keep:
            role = ""
        elif role == "primary":
            if primary_seen:
                role = "detail"
            else:
                primary_seen = True
        else:
            role = "detail"
        reason = str(raw.get("reason") or "").strip()[:24]
        normalized.append({"index": idx, "keep": keep, "role": role, "reason": reason})

    if keep_items := [it for it in normalized if it["keep"]]:
        if not any(it["role"] == "primary" for it in keep_items):
            keep_items[0]["role"] = "primary"

    return {
        "valid": True,
        "summary": str(data.get("summary") or "").strip(),
        "keptCount": sum(1 for it in normalized if it["keep"]),
        "rejectedCount": sum(1 for it in normalized if not it["keep"]),
        "salvage": all(not it["keep"] for it in normalized),
        "items": normalized,
    }


def main() -> None:
    payload = sys.stdin.read() if not sys.argv[1:] else " ".join(sys.argv[1:])
    if not payload.strip():
        payload = '{"summary":"自检示例","items":[{"index":1,"keep":true,"role":"primary","reason":"同款正面主图"}]}'
    result = validate_decision(payload)
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
