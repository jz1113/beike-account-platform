#!/usr/bin/env python3
"""
京东视觉资产与失败站点可逆治理脚本 (govern_jd_visual_assets.py)

功能：
1. 空镜组去重去废片（asset_kind='env_sheet'）：
   - 停用 env-486（45°斜镜废片）
   - 对 dhash 完全一致的重复克隆场景组仅保留视角数最多、组号最小的一组，其余克隆组设为 enabled=0
2. 动作线稿精洗（asset_kind='pose_single'）：
   - 停用 FULL_BODY 且 subject_height_ratio < 0.75 的半截/污染线稿，以及实证错配样本 pose-633 / pose-1272 / pose-3463
   - 清洗剩余在线线稿中的脏道具与旧景致幻词（手机/自拍/书本/持杯/攀岩/踩雪/绿植丛中等）
3. 人设成年连续梯队化（asset_kind='persona_card'）：
   - youth（原15岁）平滑重分布为 18~21岁（保留 age_group='youth'）
   - young_adult 按 70% 分布为 22~28岁（age_tier='young_adult'）、30% 分布为 29~38岁（age_tier='mature_young'，保留 age_group='young_adult'）
   - middle_aged（原50岁）平滑分布为 45~58岁
   - 清理“双唇自然闭合”等统一呆板表情锁
4. 可选停用显式指定的失效站点 ai_provider_sites（仅在传入 --disable-site-id 时执行；仅读写 id/name/enabled/priority，绝不触碰 api_key 明文）

支持参数：
  --dry-run                仅统计预览，不修改数据库
  --apply                  先写时间戳全量备份 JSON 到 backend/data/backups/，再原子提交变更
  --rollback <backup.json> 按备份文件一键无损回滚
  --disable-site-id <ID>   可选：显式指定需停用的 ai_provider_sites.id（可重复传入，默认不停用任何站点）
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sqlite3
import sys
import time
from collections import defaultdict
from datetime import datetime
from pathlib import Path
from typing import Any

BAD_POSE_UIDS = frozenset({"pose:pose-633", "pose:pose-1272", "pose:pose-3463"})

DIRTY_PROP_REPLACEMENTS: tuple[tuple[str, str], ...] = (
    ("拿着手机对镜自拍", "自然放松站立抓拍"),
    ("手持手机对镜自拍", "自然放松站立抓拍"),
    ("对镜自拍姿势", "自然日常抓拍"),
    ("对镜自拍", "自然日常抓拍"),
    ("低头看手机屏幕", "低头自然整理衣角"),
    ("低头看手机", "视线自然下移"),
    ("低头玩手机", "低头整理袖口"),
    ("举起手机", "抬手轻理衣领"),
    ("举着手机", "单手轻扶衣襟"),
    ("拿着手机", "单手自然轻垂"),
    ("手持手机", "单手自然轻垂"),
    ("玩手机", "自然迈步"),
    ("看手机", "微垂眼眸"),
    ("举手机", "微抬手臂"),
    ("左手轻握书本", "左手自然轻垂或微插裤袋"),
    ("右手轻握书本", "右手自然轻垂或微插裤袋"),
    ("双手捧书", "双手自然交叠身前"),
    ("手持书本", "双手自然垂落"),
    ("拿着书本", "双手自然放松"),
    ("拿书本", "单手微屈"),
    ("拿着书", "单手轻垂"),
    ("拿着一杯咖啡", "双手自然放松"),
    ("端着咖啡", "双手自然放松"),
    ("轻啜手中饮品", "手部自然微抬轻整领缘"),
    ("手中饮品", "衣襟边缘"),
    ("持杯", "微屈肘自然抬手"),
    ("手握咖啡杯", "手部自然轻握袖口"),
    ("攀爬岩壁", "自然迈步前行"),
    ("手抓岩壁", "单手自然微屈"),
    ("紧握登山绳", "双手自然放松摆动"),
    ("手握绳索", "双手自然放松"),
    ("持绳索", "手部自然放松"),
    ("站立于绿植丛中", "自然站立于实景中"),
    ("于绿植丛中", "于实景中"),
    ("绿植丛中", "实景日常中"),
    ("踩在雪地上", "稳踩实景地面"),
    ("踏雪", "稳步前行"),
    ("踩雪", "稳步迈步"),
    ("自拍", "自然抓拍"),
)

RIGID_EXPRESSION_TOKENS: tuple[str, ...] = (
    "双唇自然闭合",
    "双唇微闭",
    "双唇轻合",
    "严禁看镜头假笑",
    "禁止看镜头假笑",
)


def _stable_bucket(uid: str, salt: str = "") -> int:
    digest = hashlib.sha256(f"{salt}:{uid}".encode("utf-8")).digest()
    return int.from_bytes(digest[:8], "big")


def _clean_dirty_action_text(text: str) -> str:
    s = str(text or "")
    if not s:
        return s
    changed = False
    for bad, repl in DIRTY_PROP_REPLACEMENTS:
        if bad in s:
            s = s.replace(bad, repl)
            changed = True
    if not changed:
        return s
    s = re.sub(r"[，,]{2,}", "，", s)
    s = re.sub(r"\s{2,}", " ", s)
    return s.strip(" ，；;。")


def _clean_rigid_expression(text: str) -> str:
    s = str(text or "")
    if not s:
        return s
    for tok in RIGID_EXPRESSION_TOKENS:
        s = s.replace(tok, "")
    s = re.sub(r"[，,、]\s*[，,、]+", "，", s)
    s = re.sub(r"[；;]\s*[；;]+", "；", s)
    s = re.sub(r"^[，,；;、\s]+|[，,；;、\s]+$", "", s)
    return s


def _replace_age_tokens(text: str, old_age_str: str, new_age_str: str) -> str:
    s = str(text or "")
    if not s:
        return s
    if old_age_str:
        s = s.replace(old_age_str, new_age_str)
    s = re.sub(r"(?<!\d)(?:1[0-7]|15|24|50)岁", new_age_str, s)
    return s


def _target_persona_age_and_tier(uid: str, age_group: str) -> tuple[int, str]:
    h = _stable_bucket(uid, "jd_persona_age_v1")
    ag = (age_group or "").strip().lower()
    if ag == "youth":
        age = 18 + (h % 4)  # 18~21岁
        return age, "youth"
    if ag == "middle_aged":
        age = 45 + (h % 14)  # 45~58岁
        return age, "middle_aged"
    # young_adult: ~70% 22~28岁, ~30% 29~38岁
    if (h % 10) < 7:
        age = 22 + ((h // 10) % 7)  # 22~28岁
        return age, "young_adult"
    age = 29 + ((h // 10) % 10)  # 29~38岁
    return age, "mature_young"


def _extract_env_group_id(uid: str, meta: dict[str, Any]) -> str:
    sg = str(meta.get("scene_group_id") or meta.get("group_id") or "").strip()
    if sg:
        return sg
    u = str(uid or "").strip()
    if u.startswith("env:"):
        u = u[4:]
    m = re.match(r"^(env-\d+)", u)
    return m.group(1) if m else u


def build_governance_plan(
    conn: sqlite3.Connection,
    disable_site_ids: list[int] | tuple[int, ...] | None = None,
) -> dict[str, Any]:
    cur = conn.cursor()
    asset_updates: list[dict[str, Any]] = []
    stats: dict[str, int] = defaultdict(int)

    # 1. env_sheet 去重（env-486 + dHash=0 克隆组）
    env_rows = cur.execute(
        "SELECT id, asset_uid, enabled, prompt_text, meta_json "
        "FROM jd_visual_assets WHERE asset_kind='env_sheet' AND enabled=1 ORDER BY id ASC"
    ).fetchall()
    groups: dict[str, list[tuple[int, str, int, str, dict[str, Any]]]] = defaultdict(list)
    for rid, uid, enabled, pt, mj in env_rows:
        meta = json.loads(mj or "{}")
        gid = _extract_env_group_id(uid, meta)
        groups[gid].append((rid, uid, enabled, pt or "", meta))

    # Union-Find 将任意一张视角 dhash=0 完全重合的场景组归入同一克隆簇（兼容 3 视角 vs 4 视角部分重合克隆）
    dhash_to_groups: dict[str, list[str]] = defaultdict(list)
    active_gids: list[str] = []
    for gid, items in groups.items():
        if gid == "env-486" or any(it[1].startswith("env:env-486") for it in items):
            stats["env_486_groups_disabled"] += 1
            for rid, uid, enabled, pt, mj_dict in items:
                stats["env_486_rows_disabled"] += 1
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": "slanted_mirror_env486",
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": json.dumps(mj_dict, ensure_ascii=False)},
                    "new": {"enabled": 0, "prompt_text": pt, "meta_json": None},
                })
            continue
        active_gids.append(gid)
        seen_dh: set[str] = set()
        for it in items:
            dh = str(it[4].get("dhash") or "").strip()
            if dh and dh not in seen_dh:
                seen_dh.add(dh)
                dhash_to_groups[dh].append(gid)

    parent = {g: g for g in active_gids}

    def _find(x: str) -> str:
        while parent[x] != x:
            parent[x] = parent[parent[x]]
            x = parent[x]
        return x

    def _union(a: str, b: str) -> None:
        ra, rb = _find(a), _find(b)
        if ra != rb:
            parent[rb] = ra

    for gids in dhash_to_groups.values():
        if len(gids) > 1:
            base = gids[0]
            for other in gids[1:]:
                _union(base, other)

    clusters: dict[str, list[str]] = defaultdict(list)
    for g in active_gids:
        clusters[_find(g)].append(g)

    def _keep_sort_key(g: str) -> tuple[int, str]:
        m_num = re.search(r"(\d+)$", g)
        num = int(m_num.group(1)) if m_num else 999999
        return (-len(groups[g]), f"{num:08d}:{g}")

    for cluster_gids in clusters.values():
        if len(cluster_gids) <= 1:
            continue
        ordered = sorted(cluster_gids, key=_keep_sort_key)
        for dup_gid in ordered[1:]:
            stats["env_clone_groups_disabled"] += 1
            for rid, uid, enabled, pt, mj_dict in groups[dup_gid]:
                stats["env_clone_rows_disabled"] += 1
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": f"clone_of_{ordered[0]}",
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": json.dumps(mj_dict, ensure_ascii=False)},
                    "new": {"enabled": 0, "prompt_text": pt, "meta_json": None},
                })

    # 2. pose_single 脏线稿停用 + 脏动作文本清洗
    pose_rows = cur.execute(
        "SELECT id, asset_uid, enabled, prompt_text, meta_json "
        "FROM jd_visual_assets WHERE asset_kind='pose_single' AND enabled=1 ORDER BY id ASC"
    ).fetchall()
    for rid, uid, enabled, pt, mj in pose_rows:
        meta = json.loads(mj or "{}")
        pt_orig = pt or ""
        disable_reason = ""
        if uid in BAD_POSE_UIDS:
            disable_reason = "curated_mismatched_dirty_pose"
        elif str(meta.get("shot_scale") or "").upper() == "FULL_BODY":
            try:
                shr = float(meta.get("subject_height_ratio") if meta.get("subject_height_ratio") is not None else 1.0)
            except (TypeError, ValueError):
                shr = 1.0
            if shr < 0.75:
                disable_reason = f"truncated_full_body_ratio_{shr:.3f}"

        if disable_reason:
            stats["pose_disabled"] += 1
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "pose_single",
                "reason": disable_reason,
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj or "{}"},
                "new": {"enabled": 0, "prompt_text": pt_orig, "meta_json": None},
            })
            continue

        new_pt = _clean_dirty_action_text(pt_orig)
        new_meta = dict(meta)
        meta_changed = False
        for key in ("action_prompt_cn", "micro_action_cue", "prop_generic_desc"):
            if key in new_meta and isinstance(new_meta[key], str) and new_meta[key]:
                cleaned_val = _clean_dirty_action_text(new_meta[key])
                if cleaned_val != new_meta[key]:
                    new_meta[key] = cleaned_val
                    meta_changed = True
        if new_pt != pt_orig or meta_changed:
            stats["pose_text_cleaned"] += 1
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "pose_single",
                "reason": "clean_dirty_props",
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj or "{}"},
                "new": {
                    "enabled": enabled,
                    "prompt_text": new_pt,
                    "meta_json": json.dumps(new_meta, ensure_ascii=False) if meta_changed else None,
                },
            })

    # 3. persona_card 成年梯度重分布 + 去呆板表情锁
    persona_rows = cur.execute(
        "SELECT id, asset_uid, enabled, prompt_text, meta_json "
        "FROM jd_visual_assets WHERE asset_kind='persona_card' AND enabled=1 ORDER BY id ASC"
    ).fetchall()
    for rid, uid, enabled, pt, mj in persona_rows:
        meta = json.loads(mj or "{}")
        pt_orig = pt or ""
        old_ag = str(meta.get("age_group") or "young_adult").strip()
        old_age_str = str(meta.get("age") or "").strip()
        new_age, new_tier = _target_persona_age_and_tier(uid, old_ag)
        new_age_str = f"{new_age}岁"

        new_meta = dict(meta)
        meta_changed = False
        if new_meta.get("age") != new_age_str:
            new_meta["age"] = new_age_str
            meta_changed = True
        if new_meta.get("age_tier") != new_tier:
            new_meta["age_tier"] = new_tier
            meta_changed = True

        for key in ("title", "distilled_appearance_cn", "multiview_prompt_cn", "prompt_anchor", "adjust_note", "expression", "expression_management"):
            val = new_meta.get(key)
            if isinstance(val, str) and val:
                upd = _clean_rigid_expression(_replace_age_tokens(val, old_age_str, new_age_str))
                if upd != val:
                    new_meta[key] = upd
                    meta_changed = True

        new_pt = _clean_rigid_expression(_replace_age_tokens(pt_orig, old_age_str, new_age_str))
        if new_pt != pt_orig or meta_changed:
            stats["persona_updated"] += 1
            stats[f"persona_tier_{new_tier}"] += 1
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "persona_card",
                "reason": f"adult_tier_{new_tier}_{new_age_str}",
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj or "{}"},
                "new": {
                    "enabled": enabled,
                    "prompt_text": new_pt,
                    "meta_json": json.dumps(new_meta, ensure_ascii=False) if meta_changed else None,
                },
            })

    # 4. 仅在显式指定 --disable-site-id 时停用目标 ai_provider_sites（绝不读取或记录 api_key 明文）
    site_updates: list[dict[str, Any]] = []
    target_site_ids = sorted({int(sid) for sid in (disable_site_ids or []) if int(sid) > 0})
    for sid in target_site_ids:
        site_row = cur.execute(
            "SELECT id, name, enabled, priority FROM ai_provider_sites WHERE id = ?",
            (sid,),
        ).fetchone()
        if site_row and int(site_row[2] or 0) == 1:
            site_updates.append({
                "id": site_row[0],
                "name": site_row[1],
                "old_enabled": int(site_row[2]),
                "old_priority": int(site_row[3] or 0),
                "new_enabled": 0,
                "reason": f"explicit_disable_site_id_{sid}",
            })
            stats["stale_site_disabled"] += 1

    return {
        "generated_at": datetime.now().isoformat(timespec="seconds"),
        "stats": dict(stats),
        "asset_updates": asset_updates,
        "site_updates": site_updates,
    }


def apply_plan(conn: sqlite3.Connection, plan: dict[str, Any], backup_dir: Path) -> Path:
    backup_dir.mkdir(parents=True, exist_ok=True)
    ts = time.strftime("%Y%m%d_%H%M%S")
    backup_path = backup_dir / f"jd_visual_assets_gov_{ts}.json"
    backup_payload = {
        "created_at": plan["generated_at"],
        "stats": plan["stats"],
        "asset_backups": [
            {
                "id": u["id"],
                "asset_uid": u["asset_uid"],
                "asset_kind": u["asset_kind"],
                "reason": u["reason"],
                "old": u["old"],
            }
            for u in plan["asset_updates"]
        ],
        "site_backups": plan["site_updates"],
    }
    backup_path.write_text(json.dumps(backup_payload, ensure_ascii=False, indent=2), encoding="utf-8")

    now_ms = int(time.time() * 1000)
    cur = conn.cursor()
    with conn:
        for u in plan["asset_updates"]:
            new = u["new"]
            if new["meta_json"] is not None:
                cur.execute(
                    "UPDATE jd_visual_assets SET enabled=?, prompt_text=?, meta_json=?, updated_at=? WHERE id=?",
                    (new["enabled"], new["prompt_text"], new["meta_json"], now_ms, u["id"]),
                )
            else:
                cur.execute(
                    "UPDATE jd_visual_assets SET enabled=?, prompt_text=?, updated_at=? WHERE id=?",
                    (new["enabled"], new["prompt_text"], now_ms, u["id"]),
                )
        for su in plan["site_updates"]:
            cur.execute(
                "UPDATE ai_provider_sites SET enabled=?, updated_at=? WHERE id=?",
                (su["new_enabled"], now_ms, su["id"]),
            )
    return backup_path


def rollback_plan(conn: sqlite3.Connection, backup_path: Path) -> dict[str, int]:
    data = json.loads(backup_path.read_text(encoding="utf-8"))
    now_ms = int(time.time() * 1000)
    cur = conn.cursor()
    restored_assets = 0
    restored_sites = 0
    with conn:
        for item in data.get("asset_backups") or []:
            old = item["old"]
            cur.execute(
                "UPDATE jd_visual_assets SET enabled=?, prompt_text=?, meta_json=?, updated_at=? WHERE id=?",
                (old["enabled"], old["prompt_text"], old["meta_json"], now_ms, item["id"]),
            )
            restored_assets += 1
        for su in data.get("site_backups") or []:
            cur.execute(
                "UPDATE ai_provider_sites SET enabled=?, updated_at=? WHERE id=?",
                (su["old_enabled"], now_ms, su["id"]),
            )
            restored_sites += 1
    return {"restored_assets": restored_assets, "restored_sites": restored_sites}


def main() -> int:
    parser = argparse.ArgumentParser(description="京东视觉资产与失效站点可逆治理")
    parser.add_argument("--db", default="backend/data/novel.db", help="SQLite 数据库路径")
    parser.add_argument(
        "--disable-site-id",
        type=int,
        action="append",
        default=[],
        help="可选：显式指定需停用的 ai_provider_sites.id（可重复传入，默认不停用任何站点）",
    )
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--dry-run", action="store_true", help="仅预览统计变更")
    group.add_argument("--apply", action="store_true", help="备份并执行治理")
    group.add_argument("--rollback", metavar="BACKUP_JSON", help="按备份文件回滚")
    args = parser.parse_args()

    db_path = Path(args.db)
    if not db_path.is_file():
        print(f"数据库不存在: {db_path}", file=sys.stderr)
        return 1

    conn = sqlite3.connect(str(db_path))
    try:
        if args.rollback:
            bp = Path(args.rollback)
            if not bp.is_file():
                print(f"备份文件不存在: {bp}", file=sys.stderr)
                return 1
            res = rollback_plan(conn, bp)
            print(json.dumps({"action": "rollback", **res}, ensure_ascii=False, indent=2))
            return 0

        plan = build_governance_plan(conn, disable_site_ids=args.disable_site_id)
        if args.dry_run:
            summary = {
                "action": "dry-run",
                "stats": plan["stats"],
                "total_asset_updates": len(plan["asset_updates"]),
                "site_updates": plan["site_updates"],
                "sample_personas": [
                    {"uid": u["asset_uid"], "reason": u["reason"]}
                    for u in plan["asset_updates"]
                    if u["asset_kind"] == "persona_card"
                ][:5],
            }
            print(json.dumps(summary, ensure_ascii=False, indent=2))
            return 0

        backup_dir = db_path.parent / "backups"
        bp = apply_plan(conn, plan, backup_dir)
        print(json.dumps({
            "action": "apply",
            "backup_path": str(bp),
            "stats": plan["stats"],
            "total_asset_updates": len(plan["asset_updates"]),
            "site_updates": plan["site_updates"],
        }, ensure_ascii=False, indent=2))
        return 0
    finally:
        conn.close()


if __name__ == "__main__":
    raise SystemExit(main())
