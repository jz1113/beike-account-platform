#!/usr/bin/env python3
"""校验并归一化智能筛图 JSON 裁决结果（Python 3 纯标准库，零外部依赖）。"""
from __future__ import annotations

import argparse
import json
from pathlib import Path
import re
import sys
from typing import Any


def parse_slot_index(raw: Any) -> int:
    """兼容整数及 '#1' / '1' 等字符串格式解析槽位编号，非法值返回 0。"""
    if isinstance(raw, bool):
        return 0
    if isinstance(raw, int):
        return raw if raw > 0 else 0
    if isinstance(raw, float):
        return int(raw) if raw.is_integer() and raw > 0 else 0
    text = str(raw or "").strip()
    if not text:
        return 0
    match = re.fullmatch(r"(?:#|图|槽位|slot)?\s*#?\s*(\d+)", text, flags=re.IGNORECASE)
    if not match:
        return 0
    idx = int(match.group(1))
    return idx if idx > 0 else 0


def parse_strict_bool(raw: Any) -> bool:
    """严格解析布尔值，修复 bool('false') == True 的类型陷阱。"""
    if isinstance(raw, bool):
        return raw
    if isinstance(raw, (int, float)):
        return raw != 0
    text = str(raw or "").strip().lower()
    if text in {"true", "1", "yes", "y", "keep"}:
        return True
    if text in {"false", "0", "no", "n", "", "none", "null", "reject"}:
        return False
    return False


def clean_reason(raw: Any, max_len: int = 16) -> str:
    """清洗换行并截断过长理由。"""
    text = re.sub(r"\s+", " ", str(raw or "")).strip()
    return text[:max_len]


def _extract_json_object(raw_text: str) -> dict:
    """从纯 JSON、Markdown 围栏或附带说明的文本中稳健提取首个合法 JSON 对象。"""
    text = (raw_text or "").strip()
    decoder = json.JSONDecoder()
    pos = 0
    while True:
        start = text.find("{", pos)
        if start < 0:
            raise ValueError("未找到合法 JSON 对象")
        try:
            obj, _ = decoder.raw_decode(text, start)
        except json.JSONDecodeError:
            pos = start + 1
            continue
        if isinstance(obj, dict):
            return obj
        pos = start + 1


def validate_decision(
    raw_text: str,
    total_slots: int = 0,
    allow_detail_promote: bool = False,
) -> dict:
    """校验、去重、补齐槽位并强制执行整图 primary 门禁。"""
    data = _extract_json_object(raw_text)
    if not isinstance(data, dict):
        raise ValueError("裁决结果必须是 JSON 对象")
    items = data.get("items")
    if not isinstance(items, list) or not items:
        raise ValueError("items 必须是非空数组")

    seen_indices: set[int] = set()
    primary_seen = False
    normalized: list[dict] = []

    for raw in items:
        if not isinstance(raw, dict):
            continue
        idx = parse_slot_index(raw.get("index"))
        if idx < 1 or (total_slots > 0 and idx > total_slots):
            continue
        if idx in seen_indices:
            continue
        seen_indices.add(idx)

        keep = parse_strict_bool(raw.get("keep", False))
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

        reason = clean_reason(raw.get("reason"))
        normalized.append({"index": idx, "keep": keep, "role": role, "reason": reason})

    if total_slots > 0:
        for idx in range(1, total_slots + 1):
            if idx not in seen_indices:
                normalized.append(
                    {
                        "index": idx,
                        "keep": False,
                        "role": "",
                        "reason": "模型漏判自动剔除",
                    }
                )
    elif not normalized:
        raise ValueError("items 中未包含任何有效槽位编号")
    normalized.sort(key=lambda it: it["index"])

    keep_items = [it for it in normalized if it["keep"]]
    has_primary = any(it["role"] == "primary" for it in keep_items)
    if keep_items and not has_primary:
        if allow_detail_promote:
            keep_items[0]["role"] = "primary"
        else:
            for it in keep_items:
                it["keep"] = False
                it["role"] = ""
                it["reason"] = "无完整正面主图转人工回捞"

    return {
        "valid": True,
        "summary": clean_reason(data.get("summary"), max_len=200),
        "keptCount": sum(1 for it in normalized if it["keep"]),
        "rejectedCount": sum(1 for it in normalized if not it["keep"]),
        "salvage": all(not it["keep"] for it in normalized),
        "items": normalized,
    }


def run_self_tests() -> None:
    """运行内置回归测试，覆盖字符串布尔、#N槽位、去重补齐与无主图转回捞。"""
    # 1. 修复 "keep": "false" 与 "index": "#1"
    r1 = validate_decision(
        '{"summary":"测1","items":[{"index":"#1","keep":"false","role":"primary","reason":"异色串图"},{"index":"2","keep":"true","role":"primary","reason":"同款纯白底正面整图"}]}',
        total_slots=2,
    )
    assert r1["keptCount"] == 1 and r1["rejectedCount"] == 1 and not r1["salvage"]
    assert r1["items"][0]["index"] == 1 and r1["items"][0]["keep"] is False and r1["items"][0]["role"] == ""
    assert r1["items"][1]["index"] == 2 and r1["items"][1]["keep"] is True and r1["items"][1]["role"] == "primary"

    # 2. 重复 index 去重 + 缺失槽位自动补齐 keep=false
    r2 = validate_decision(
        '{"summary":"测2","items":[{"index":1,"keep":true,"role":"primary","reason":"主图"},{"index":1,"keep":false,"reason":"重复项"}]}',
        total_slots=3,
    )
    assert len(r2["items"]) == 3
    assert r2["items"][0]["keep"] is True and r2["items"][0]["role"] == "primary"
    assert r2["items"][1]["index"] == 2 and r2["items"][1]["keep"] is False
    assert r2["items"][2]["index"] == 3 and r2["items"][2]["keep"] is False

    # 3. 多个 primary 自动归一化为唯一 primary
    r3 = validate_decision(
        '{"summary":"测3","items":[{"index":1,"keep":true,"role":"primary","reason":"正面1"},{"index":2,"keep":true,"role":"primary","reason":"正面2"}]}',
        total_slots=2,
    )
    assert r3["items"][0]["role"] == "primary" and r3["items"][1]["role"] == "detail"

    # 4. 仅剩 detail 局部微距而无 primary 时，禁止强行提拔，整组转人工回捞
    r4 = validate_decision(
        '{"summary":"测4","items":[{"index":1,"keep":false,"reason":"异色"},{"index":2,"keep":true,"role":"detail","reason":"局部面料微距"}]}',
        total_slots=2,
    )
    assert r4["salvage"] is True and r4["keptCount"] == 0 and r4["rejectedCount"] == 2
    assert r4["items"][1]["keep"] is False and r4["items"][1]["role"] == ""

    # 5. 显式允许 detail 兜底时可提拔 primary
    r5 = validate_decision(
        '{"summary":"测5","items":[{"index":1,"keep":true,"role":"detail","reason":"侧面图"}]}',
        total_slots=1,
        allow_detail_promote=True,
    )
    assert r5["salvage"] is False and r5["items"][0]["role"] == "primary"

    # 6. reason 截断至 16 字符
    r6 = validate_decision(
        '{"summary":"测6","items":[{"index":1,"keep":true,"role":"primary","reason":"这是一段超过十六个字的超长说明文字"}]}',
        total_slots=1,
    )
    assert len(r6["items"][0]["reason"]) == 16

    # 7. 兼容 "图1" / "槽位2" 编号及无 total_slots 时自动按 index 排序
    r7 = validate_decision(
        '{"summary":"测7","items":[{"index":"槽位2","keep":true,"role":"detail","reason":"背面图"},{"index":"图1","keep":true,"role":"primary","reason":"正面主图"}]}',
    )
    assert [it["index"] for it in r7["items"]] == [1, 2]
    assert r7["items"][0]["role"] == "primary" and r7["items"][1]["role"] == "detail"

    # 8. Markdown 围栏 + 尾随带花括号废话仍能稳健提取
    r8 = validate_decision(
        '```json\n{"summary":"测8","items":[{"index":1,"keep":true,"role":"primary","reason":"净拍主图"}]}\n```\n注：{无需其他说明}',
        total_slots=1,
    )
    assert r8["keptCount"] == 1 and r8["items"][0]["role"] == "primary"

    # 9. 无 total_slots 且全部槽位非法时必须报错而非静默返回空列表
    try:
        validate_decision('{"summary":"测9","items":[{"index":"bad","keep":true}]}')
        raise AssertionError("应抛出 ValueError")
    except ValueError:
        pass


def _read_payload_arg(raw_arg: str) -> str:
    """安全判断参数是文件路径还是内联 JSON/围栏文本，避免超长字符串触发 OSError。"""
    stripped = raw_arg.lstrip()
    if stripped and "\n" not in raw_arg and len(raw_arg) < 512 and not stripped.startswith(("{", "`")):
        try:
            candidate = Path(raw_arg)
            if candidate.is_file():
                return candidate.read_text(encoding="utf-8")
        except OSError:
            pass
    return raw_arg


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="校验并归一化京东智能筛图 JSON 裁决结果（支持 JSON 字符串、文件路径或标准输入）。",
    )
    parser.add_argument(
        "payload",
        nargs="*",
        help="待校验的筛图裁决 JSON 字符串或 JSON 文件路径（省略时从标准输入读取，若为空则运行内置自检示例）",
    )
    parser.add_argument(
        "--total-slots",
        type=int,
        default=0,
        help="可选：候选图总槽位数，用于过滤越界 index 并补齐漏判槽位（默认 0 表示不限制）",
    )
    parser.add_argument(
        "--allow-detail-promote",
        action="store_true",
        help="可选：当无 primary 整图但存在 detail 时允许顺延提拔（默认禁用，强制转人工回捞）",
    )
    parser.add_argument(
        "--self-test",
        action="store_true",
        help="运行内置 9 组回归自检并退出",
    )
    return parser


def main() -> None:
    parser = build_parser()
    args = parser.parse_args()
    if args.self_test:
        run_self_tests()
        print(json.dumps({"selfTest": "passed", "cases": 9}, ensure_ascii=False))
        return

    raw_arg = " ".join(args.payload).strip()
    if raw_arg:
        payload = _read_payload_arg(raw_arg)
    else:
        payload = sys.stdin.read() if not sys.stdin.isatty() else ""
    if not payload.strip():
        payload = '{"summary":"自检示例","items":[{"index":1,"keep":true,"role":"primary","reason":"同款正面主图"}]}'
    result = validate_decision(
        payload,
        total_slots=args.total_slots,
        allow_detail_promote=args.allow_detail_promote,
    )
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
