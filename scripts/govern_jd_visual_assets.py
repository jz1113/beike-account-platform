#!/usr/bin/env python3
"""
京东视觉资产与失败站点可逆治理脚本 (govern_jd_visual_assets.py)

功能：
1. 空镜组去重去废片与标签修复（asset_kind='env_sheet'）：
   - 停用已肉眼实锤的废片场景组：env-486（45°斜镜）、env-485（45°斜镜试衣间带羽绒服）、
     env-441（歪斜红绿洗衣房杂物间）、env-1672（AI涂抹白雾+室内长树幻觉）、
     env-1947（正中央抹人失败大块白灰糊影）、env-1692（全组3张抹人糊影+假山百叶窗）、
     env-298/env-389/env-2051（逼仄杂乱废室内且01/02同机位重复），以及全部 lighting_tag='night_trail' 夜景组
   - 停用已肉眼实锤的单帧废片（env:env-1335-04 死白柱子、env:env-341-02 正中大花盆堵死站位），并同步更新所属组剩余视角 total_views
   - 对 dhash 完全一致的重复克隆场景组仅保留视角数最多、组号最小的一组，其余克隆组设为 enabled=0
   - 修正剩余在线室内空镜（is_indoor=True）文案中残留的“自然天光”冲突措辞
2. 动作线稿精洗（asset_kind='pose_single'）：
   - 停用 FULL_BODY 且 subject_height_ratio < 0.75 的半截/远景火柴人线稿
   - 停用全部 MACRO_DETAIL / OBJ_HERO（含大量 KAILAS/Lululemon/FILA/PELLIOT/PIONEER CAMP/Champion 竞品 Logo 与原款服装结构的直抽线稿）
   - 停用肉眼实锤的双人/双重影/背景杂物/行李箱/骑车/手机自拍/登山杖/严重偏心截断/错标特写/未转木偶人真人实穿抽线稿黑名单
   - 基于本地图像 64-bit dHash 对完全一致的重复线稿去重（保留编号最小的一条）
   - 修复 has_prop=True 但 prop_tag='none' 且无 accessory_tags 的断裂打标（复位 has_prop=False），修正 pose:pose-4418 坐姿标签
   - 清洗剩余在线线稿中的脏道具与旧景致幻词（手机/自拍/对镜/书本/登山杖/绳索/攀岩/雪地/绿植丛中/长椅等）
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

# 肉眼实锤需停用的污染/错配/非木偶人动作黑名单
BAD_POSE_UIDS = frozenset({
    # 首轮实证错配
    "pose:pose-633", "pose:pose-1272", "pose:pose-3463",
    # 双人同框 / 上下双重影拼图
    "pose:pose-4707", "pose:pose-4708", "pose:pose-2283",
    # 背景桌椅栏杆未洗净 / 大件违禁杂物（行李箱/自行车/大购物袋）
    "pose:pose-6271", "pose:pose-5745", "pose:pose-560", "pose:pose-6302",
    # 手持手机自拍 / 登山杖跪姿 / 严重偏心截断(cx=0.213)
    "pose:pose-1330", "pose:pose-1250", "pose:pose-4725", "pose:pose-5740",
    # 常规人像景别中混入的实拍局部特写（含竞品 Logo/倒水瓶/手表/手持墨镜）
    "pose:pose-404", "pose:pose-1237", "pose:pose-5832", "pose:pose-4218",
    # 未转关节木偶人的真人实穿原图直抽线稿（含断腿残躯 pose-1056 与穿衣深蹲 pose-4461）
    "pose:pose-4530", "pose:pose-4533", "pose:pose-1071", "pose:pose-4851",
    "pose:pose-1363", "pose:pose-1056", "pose:pose-2200", "pose:pose-1044",
    "pose:pose-1040", "pose:pose-1240", "pose:pose-4461",
})

# 含竞品 Logo 与固定服装结构的原图直抽景别（由编排器按无pose_ref纯文本+@图1多视图安全降级）
BAD_POSE_SHOT_SCALES = frozenset({"MACRO_DETAIL", "OBJ_HERO"})

# 肉眼实锤需整组停用的废片空镜场景组
BAD_ENV_GROUP_REASONS: dict[str, str] = {
    "env-486": "slanted_mirror_env486",
    "env-485": "slanted_fitting_room_with_garment_env485",
    "env-441": "tilted_cluttered_green_room_env441",
    "env-1672": "ai_inpaint_fog_and_indoor_tree_hallucination",
    "env-1947": "ai_inpaint_center_smudge_fog",
    "env-1692": "ai_inpaint_ghost_and_fake_rock_blinds",
    "env-298": "cramped_cluttered_indoor_dup_angle",
    "env-389": "cramped_cafe_text_residual_dup_angle",
    "env-2051": "cramped_doorway_hallway_dup_angle",
}

# 肉眼实锤需单帧停用的废片空镜（停用后所属组仍保留 >=3 视角）
BAD_ENV_SINGLE_UID_REASONS: dict[str, str] = {
    "env:env-1335-04": "overexposed_white_pillar_70pct",
    "env:env-341-02": "giant_planter_blocking_subject_center",
}

# 肉眼实锤为坐姿却错标成站姿的动作 UID
FORCE_SEATED_POSE_UIDS = frozenset({"pose:pose-4418"})

DIRTY_PROP_REPLACEMENTS: tuple[tuple[str, str], ...] = (
    ("拿着手机对镜自拍", "自然放松站立抓拍"),
    ("手持手机对镜自拍", "自然放松站立抓拍"),
    ("对镜自拍姿势", "自然日常抓拍"),
    ("对镜自拍", "自然日常抓拍"),
    ("对镜", "自然"),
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
    ("左手握登山杖轻倚地面", "左手自然微屈放松"),
    ("右手紧握登山杖", "右手自然垂放身侧"),
    ("手持登山杖", "双手自然放松摆动"),
    ("握着登山杖", "单手自然轻垂"),
    ("握登山杖", "单手自然放松"),
    ("登山杖", "衣摆边缘"),
    ("左手持登山绳", "左手自然微屈"),
    ("紧握登山绳", "双手自然放松摆动"),
    ("手持登山绳", "双手自然放松"),
    ("登山绳", "衣袖边缘"),
    ("手握绳索", "双手自然放松"),
    ("持绳索", "手部自然放松"),
    ("绳索", "衣摆"),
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
    ("站立于绿植丛中", "自然站立于实景中"),
    ("于绿植丛中", "于实景中"),
    ("绿植丛中", "实景日常中"),
    ("站立于雪地小径", "自然站立于实景步道"),
    ("踩在雪地上", "稳踩实景地面"),
    ("雪地小径", "实景步道"),
    ("雪地上", "实景地面上"),
    ("雪地", "实景地面"),
    ("踏雪", "稳步前行"),
    ("踩雪", "稳步迈步"),
    ("坐于长椅上", "自然落坐于实景座位"),
    ("坐在长椅上", "自然落坐于实景座位"),
    ("公园长椅", "实景座位"),
    ("长椅", "实景座位"),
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


def _compute_image_dhash(img_path: Path) -> str:
    """基于 Pillow 计算 64-bit 差异哈希（用于本地动作线稿精确重复检测）。"""
    if not img_path.is_file():
        return ""
    try:
        from PIL import Image  # type: ignore
    except Exception:
        return ""
    try:
        with Image.open(img_path) as im:
            gray = im.convert("L").resize((9, 8))
            pixels = list(gray.getdata())
        val = 0
        for row in range(8):
            offset = row * 9
            for col in range(8):
                val = (val << 1) | (1 if pixels[offset + col + 1] > pixels[offset + col] else 0)
        return f"{val:016x}"
    except Exception:
        return ""


def _pose_uid_sort_key(uid: str) -> tuple[int, str]:
    m = re.search(r"(\d+)$", uid or "")
    return (int(m.group(1)) if m else 9999999, uid or "")


def _clean_indoor_env_text(text: str) -> str:
    s = str(text or "")
    if not s or "自然天光" not in s:
        return s
    return s.replace("自然天光", "柔和室内自然窗光")


def build_governance_plan(
    conn: sqlite3.Connection,
    disable_site_ids: list[int] | tuple[int, ...] | None = None,
    backend_dir: Path | None = None,
) -> dict[str, Any]:
    cur = conn.cursor()
    asset_updates: list[dict[str, Any]] = []
    stats: dict[str, int] = defaultdict(int)

    # 1. env_sheet 去重、废组/废单帧停用、假阳性 has_seating 复位与室内文案清洗
    env_rows = cur.execute(
        "SELECT id, asset_uid, enabled, prompt_text, meta_json "
        "FROM jd_visual_assets WHERE asset_kind='env_sheet' AND enabled=1 ORDER BY id ASC"
    ).fetchall()
    groups: dict[str, list[tuple[int, str, int, str, str, dict[str, Any]]]] = defaultdict(list)
    for rid, uid, enabled, pt, mj in env_rows:
        mj_orig = mj or "{}"
        meta = json.loads(mj_orig)
        gid = _extract_env_group_id(uid, meta)
        groups[gid].append((rid, uid, enabled, pt or "", mj_orig, meta))

    disabled_env_ids: set[int] = set()
    # Union-Find 将任意一张视角 dhash=0 完全重合的场景组归入同一克隆簇（兼容 3 视角 vs 4 视角部分重合克隆）
    dhash_to_groups: dict[str, list[str]] = defaultdict(list)
    active_gids: list[str] = []
    for gid, items in groups.items():
        # 1a. 已实锤废片组（env-486/485/441/1672/1947/1692/298/389/2051）
        bad_group_reason = BAD_ENV_GROUP_REASONS.get(gid, "")
        if not bad_group_reason and any(it[1].startswith("env:env-486") for it in items):
            bad_group_reason = "slanted_mirror_env486"
        # 1b. 全部 lighting_tag='night_trail' 夜景组
        if not bad_group_reason and any(str(it[5].get("lighting_tag") or "") == "night_trail" for it in items):
            bad_group_reason = "night_trail_low_light_env"

        if bad_group_reason:
            if bad_group_reason == "night_trail_low_light_env":
                stats["env_night_groups_disabled"] += 1
                stats["env_night_rows_disabled"] += len(items)
            else:
                stats["env_curated_bad_groups_disabled"] += 1
                stats["env_curated_bad_rows_disabled"] += len(items)
            for rid, uid, enabled, pt, mj_orig, _ in items:
                disabled_env_ids.add(rid)
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": bad_group_reason,
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": mj_orig},
                    "new": {"enabled": 0, "prompt_text": pt, "meta_json": None},
                })
            continue

        active_gids.append(gid)
        seen_dh: set[str] = set()
        for it in items:
            if it[1] in BAD_ENV_SINGLE_UID_REASONS:
                continue
            dh = str(it[5].get("dhash") or "").strip()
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

    clone_disabled_gids: set[str] = set()
    for cluster_gids in clusters.values():
        if len(cluster_gids) <= 1:
            continue
        ordered = sorted(cluster_gids, key=_keep_sort_key)
        for dup_gid in ordered[1:]:
            clone_disabled_gids.add(dup_gid)
            stats["env_clone_groups_disabled"] += 1
            for rid, uid, enabled, pt, mj_orig, _ in groups[dup_gid]:
                stats["env_clone_rows_disabled"] += 1
                disabled_env_ids.add(rid)
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": f"clone_of_{ordered[0]}",
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": mj_orig},
                    "new": {"enabled": 0, "prompt_text": pt, "meta_json": None},
                })

    # 1c. 单帧废片停用 + 同组剩余视角 total_views 同步 + 假阳性 has_seating 复位 + 室内文案修正
    for gid in active_gids:
        if gid in clone_disabled_gids:
            continue
        items = groups[gid]
        single_bad_count = sum(1 for it in items if it[1] in BAD_ENV_SINGLE_UID_REASONS)
        remaining_views = len(items) - single_bad_count
        for rid, uid, enabled, pt, mj_orig, mj_dict in items:
            if uid in BAD_ENV_SINGLE_UID_REASONS:
                stats["env_single_bad_rows_disabled"] += 1
                disabled_env_ids.add(rid)
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": BAD_ENV_SINGLE_UID_REASONS[uid],
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": mj_orig},
                    "new": {"enabled": 0, "prompt_text": pt, "meta_json": None},
                })
                continue

            new_pt = pt
            new_meta = dict(mj_dict)
            meta_changed = False
            reasons: list[str] = []

            if single_bad_count > 0 and new_meta.get("total_views") != remaining_views:
                new_meta["total_views"] = remaining_views
                meta_changed = True
                reasons.append(f"sync_total_views_{remaining_views}")

            if bool(new_meta.get("is_indoor")):
                cleaned_pt = _clean_indoor_env_text(new_pt)
                if cleaned_pt != new_pt:
                    new_pt = cleaned_pt
                    reasons.append("fix_indoor_sky_prompt")
                ep = new_meta.get("env_prompt_cn")
                if isinstance(ep, str) and ep:
                    cleaned_ep = _clean_indoor_env_text(ep)
                    if cleaned_ep != ep:
                        new_meta["env_prompt_cn"] = cleaned_ep
                        meta_changed = True
                        if "fix_indoor_sky_prompt" not in reasons:
                            reasons.append("fix_indoor_sky_prompt")
                if "fix_indoor_sky_prompt" in reasons:
                    stats["env_indoor_prompt_fixed"] += 1

            if new_pt != pt or meta_changed:
                asset_updates.append({
                    "id": rid,
                    "asset_uid": uid,
                    "asset_kind": "env_sheet",
                    "reason": "+".join(reasons) or "env_meta_cleanup",
                    "old": {"enabled": enabled, "prompt_text": pt, "meta_json": mj_orig},
                    "new": {
                        "enabled": enabled,
                        "prompt_text": new_pt,
                        "meta_json": json.dumps(new_meta, ensure_ascii=False) if meta_changed else None,
                    },
                })

    # 2. pose_single 脏线稿停用 + 精确重复去重 + 错标修复 + 脏动作文本清洗
    pose_rows = cur.execute(
        "SELECT id, asset_uid, enabled, prompt_text, meta_json, file_path "
        "FROM jd_visual_assets WHERE asset_kind='pose_single' AND enabled=1 ORDER BY id ASC"
    ).fetchall()
    surviving_poses: list[tuple[int, str, int, str, str, dict[str, Any], str]] = []
    for rid, uid, enabled, pt, mj, fp in pose_rows:
        mj_orig = mj or "{}"
        meta = json.loads(mj_orig)
        pt_orig = pt or ""
        shot_scale = str(meta.get("shot_scale") or "").upper()
        disable_reason = ""
        if uid in BAD_POSE_UIDS:
            disable_reason = "curated_mismatched_dirty_pose"
            stats["pose_disabled_curated"] += 1
        elif shot_scale in BAD_POSE_SHOT_SCALES:
            disable_reason = f"competitor_logo_or_fixed_garment_{shot_scale.lower()}"
            stats["pose_disabled_macro_obj"] += 1
        elif shot_scale == "FULL_BODY":
            try:
                shr = float(meta.get("subject_height_ratio") if meta.get("subject_height_ratio") is not None else 1.0)
            except (TypeError, ValueError):
                shr = 1.0
            if shr < 0.75:
                disable_reason = f"truncated_full_body_ratio_{shr:.3f}"
                stats["pose_disabled_short_full_body"] += 1

        if disable_reason:
            stats["pose_disabled"] += 1
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "pose_single",
                "reason": disable_reason,
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj_orig},
                "new": {"enabled": 0, "prompt_text": pt_orig, "meta_json": None},
            })
            continue
        surviving_poses.append((rid, uid, enabled, pt_orig, mj_orig, meta, fp or ""))

    # 2b. 基于本地图片 64-bit dHash 对完全一致的重复线稿去重（保留编号最小的一条）
    dup_pose_disable_map: dict[int, str] = {}
    if backend_dir is not None:
        pose_dhash_groups: dict[str, list[tuple[int, str]]] = defaultdict(list)
        for rid, uid, _, _, _, _, fp in surviving_poses:
            if not fp:
                continue
            dh = _compute_image_dhash(backend_dir / fp)
            if dh:
                pose_dhash_groups[dh].append((rid, uid))
        for dh, items in pose_dhash_groups.items():
            if len(items) <= 1:
                continue
            ordered = sorted(items, key=lambda x: _pose_uid_sort_key(x[1]))
            keep_uid = ordered[0][1]
            for dup_rid, _ in ordered[1:]:
                dup_pose_disable_map[dup_rid] = f"exact_dhash_dup_of_{keep_uid}"

    for rid, uid, enabled, pt_orig, mj_orig, meta, _ in surviving_poses:
        if rid in dup_pose_disable_map:
            stats["pose_disabled"] += 1
            stats["pose_disabled_exact_dup"] += 1
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "pose_single",
                "reason": dup_pose_disable_map[rid],
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj_orig},
                "new": {"enabled": 0, "prompt_text": pt_orig, "meta_json": None},
            })
            continue

        new_pt = _clean_dirty_action_text(pt_orig)
        new_meta = dict(meta)
        meta_changed = False
        reasons: list[str] = []

        # 修复 has_prop=True 但无任何道具标签与描述的断裂错标
        prop_tag = str(new_meta.get("prop_tag") or "").strip()
        acc_tags = new_meta.get("accessory_tags") or []
        prop_desc = str(new_meta.get("prop_generic_desc") or "").strip()
        if bool(new_meta.get("has_prop")) and prop_tag in ("", "none") and not acc_tags and not prop_desc:
            new_meta["has_prop"] = False
            meta_changed = True
            stats["pose_has_prop_fixed"] += 1
            reasons.append("fix_orphan_has_prop")

        # 修正肉眼实锤为坐姿但误标站姿的样本（如 pose:pose-4418）
        if uid in FORCE_SEATED_POSE_UIDS:
            if not bool(new_meta.get("requires_seating")) or str(new_meta.get("placement") or "") != "wear_seat":
                new_meta["requires_seating"] = True
                new_meta["placement"] = "wear_seat"
                meta_changed = True
                stats["pose_seated_flag_fixed"] += 1
                reasons.append("fix_seated_placement")

        # 清洗动作脏词（保留编排器受控的合法 prop_tag/accessory_tags，仅清洗文本脏词）
        text_cleaned = (new_pt != pt_orig)
        for key in ("action_prompt_cn", "micro_action_cue", "hand_gesture", "prop_generic_desc", "accessory_desc_cn"):
            if key in new_meta and isinstance(new_meta[key], str) and new_meta[key]:
                cleaned_val = _clean_dirty_action_text(new_meta[key])
                if cleaned_val != new_meta[key]:
                    new_meta[key] = cleaned_val
                    meta_changed = True
                    text_cleaned = True
        if text_cleaned:
            stats["pose_text_cleaned"] += 1
            reasons.append("clean_dirty_props")

        if new_pt != pt_orig or meta_changed:
            asset_updates.append({
                "id": rid,
                "asset_uid": uid,
                "asset_kind": "pose_single",
                "reason": "+".join(reasons) or "pose_cleanup",
                "old": {"enabled": enabled, "prompt_text": pt_orig, "meta_json": mj_orig},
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

        backend_dir = db_path.resolve().parent.parent
        plan = build_governance_plan(conn, disable_site_ids=args.disable_site_id, backend_dir=backend_dir)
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
