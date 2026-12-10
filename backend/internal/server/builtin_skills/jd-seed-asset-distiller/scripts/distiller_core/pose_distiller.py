"""jd-seed-asset-distiller core module: pose_distiller"""

from __future__ import annotations

import argparse
import base64
import colorsys
import concurrent.futures
import hashlib
import io
import json
import math
import mimetypes
import os
import platform
import re
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

_PIL_RESAMPLE_NS = getattr(Image, "Resampling", Image)
PIL_LANCZOS = getattr(_PIL_RESAMPLE_NS, "LANCZOS", 1)
PIL_BILINEAR = getattr(_PIL_RESAMPLE_NS, "BILINEAR", 2)

_SCRIPTS_DIR_HINT = Path(__file__).resolve().parents[1]
if str(_SCRIPTS_DIR_HINT) not in sys.path:
    sys.path.insert(0, str(_SCRIPTS_DIR_HINT))

import v4_common  # noqa: E402
from async_task_logger import AsyncTaskLogger  # noqa: E402
from .schema_and_recipes import *  # noqa: F401,F403
from .vision_and_cache import *  # noqa: F401,F403
from .corpus_scanner import *  # noqa: F401,F403
from .schema_and_recipes import (  # noqa: F401
    _infer_v7_sub_surface,
    _ensure_v7_standard_dirs,
    _prune_nonstandard_v7_dirs,
    _classify_v7_env_carrier_and_dir,
    _classify_v7_pose_category_and_dir,
    _is_zh_pack_dir,
    _is_legacy_pack_dir,
    _pick_existing_path,
    _resolve_pack_layout,
    _pack_paths,
    _infer_v6_pose_pool_tag,
    _infer_v6_env_3dim,
    _ORCHESTRATOR_GENERIC_POSE_MARKERS,
    _POSE_FAMILY_ALIAS,
    _GAZE_MODE_ALIAS,
    _EXPR_VIBE_ALIAS,
    _is_generic_pose_text,
    _V5_NOISE_TAG_PREFIXES,
    _VALID_PLACEMENTS,
    _VALID_SPACE_TYPES,
    _PACK_IMAGE_EXTS,
    _utc_now_iso,
    _cat_fs_name,
    _FLAT_POST_IMG_RE,
    _TIER_DIR_NAMES,
    _is_tier_dir_name,
    _is_flat_category_dir,
    _resolve_tier_and_cat_from_rel,
    _discover_all_categories,
    _match_category_filter,
    _is_stale_dryrun_asset,
    _build_category_order_map,
    _clean_dir_contents,
    _clean_legacy_numbered_dirs,
    _ZONE_CN_MAP,
    _SCALE_CN_MAP,
    _human_role_cn,
    _extract_cat_sort_meta,
    _clean_v5_scene_tags,
    _infer_pose_placement,
    _merge_scene_tags,
    _strip_v5_copy_noise,
    _default_beike_root,
    _NEGATED_BACK_PATTERNS,
    _BACK_POSE_KEYWORDS,
    _is_ignored_pack_file,
    _copy_tree_sync,
    _count_images_in_dir,
    _default_pack_root,
)
from .vision_and_cache import (  # noqa: F401
    _DEFERRED_MANIFEST_LOCK,
    _load_deferred_vlm_manifest,
    _update_deferred_vlm_manifest,
    _remove_deferred_vlm_manifest_keys,
    _FILE_CONTENT_SHA_LOCK,
    _FILE_CONTENT_SHA_CACHE,
    _get_file_content_sha16,
    _find_sidecar_image_for_json,
    _build_sidecar_id_to_png_map,
    _resolve_pack_item_png,
    _compute_env_dhash_and_foliage,
    _strip_png_metadata_if_needed,
    _joint_xy,
    _analyze_pose_wireframe_geometry,
    _infer_offline_pose_phrase,
    _compute_image_camera_pitch,
    _ensure_lighting_rules_cover_envs,
    _write_bytes_atomic,
    _check_http_health,
    _probe_h3_engine,
    _discover_fast_vision_urls,
    _is_unrecoverable_job_error,
    _run_concurrent_jobs_with_retry,
    _is_valid_3_4_image,
    _compute_sharpness,
    _rgb_to_hex,
    _try_run_vision_probe,
    _STYLE_REF_VEC_LOCK,
    _STYLE_REF_VEC_CACHE,
    _normalized_gray_vec,
    _get_style_ref_vec,
    _is_style_ref_leak,
    _build_dual_edit_pool,
    _prune_distill_cache_images,
    _purge_matching_cache_pngs,
    _ensure_vision_binary,
)
from .corpus_scanner import (  # noqa: F401
    _detect_collage,
    _extract_image_visual_stats,
    _infer_product_mode_and_zone,
    _infer_gender_and_age,
    _detect_back_pose_from_im,
    _infer_slot_and_scale,
    _infer_lighting_and_scene_meta,
    _sync_merged_source_posts,
)

def _infer_pose_scale_bucket(slot: str, shot_scale: str, requires_seating: bool = False) -> str:
    """将动作线稿映射为标准景别配对桶：wide_env / seated_env / close_half。"""
    sl = str(slot or "").strip().upper()
    sc = str(shot_scale or "").strip().upper()
    if requires_seating or sl == "DYNAMIC_SEATED" or sc == "SEATED_FULL":
        return "seated_env"
    if sl == "HALF_BODY" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL"):
        return "close_half"
    return "wide_env"


def refresh_v4_manifest(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import refresh_v4_manifest as _impl
    return _impl(out_dir)


def validate_dynamic_pack(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import validate_dynamic_pack as _impl
    return _impl(out_dir)

def _infer_pose_seeding_semantics(
    *,
    title: str,
    action_prompt_cn: str,
    shot_scale: str,
    has_back_pose: bool,
    requires_seating: bool,
    seed_key: str = "",
    cal: dict[str, Any] | None = None,
    **_legacy_kwargs: Any,
) -> dict[str, Any]:
    """根据动作文本与 VLM 校准结果推断日常种草摄影神态、视线模式、动作家族与多配饰/道具。"""
    cal = cal or {}
    if not cal and _legacy_kwargs:
        cal = {
            k: _legacy_kwargs[k]
            for k in (
                "head_direction",
                "hand_gesture",
                "expression_cue",
                "prop_tag",
                "prop_generic_desc",
                "accessory_tags",
                "accessory_desc_cn",
                "style_vibe",
            )
            if k in _legacy_kwargs
        }
    txt = f"{title} {action_prompt_cn}"
    clean_txt = txt
    for _noise_tok in ("靠近", "走势", "走线", "平行", "同步"):
        clean_txt = clean_txt.replace(_noise_tok, "")
    sc = str(shot_scale or "").strip().upper()
    h = int(hashlib.md5((seed_key or txt).encode("utf-8")).hexdigest()[:8], 16)

    raw_pf = str(cal.get("pose_family") or "").strip().lower()
    pose_family = _POSE_FAMILY_ALIAS.get(raw_pf, "")
    if (not requires_seating) and sc != "SEATED_FULL" and pose_family == "seated_chill":
        pose_family = ""
    if not pose_family:
        if any(k in clean_txt for k in ("攀", "登", "踏阶", "台阶")):
            pose_family = "step_climb"
        elif any(k in clean_txt for k in ("坐", "椅", "蹲")) or requires_seating or sc == "SEATED_FULL":
            pose_family = "seated_chill"
        elif any(k in clean_txt for k in ("靠墙", "靠栏", "倚靠", "倚栏", "扶栏", "护栏", "栏杆")):
            pose_family = "lean_rest"
        elif any(k in clean_txt for k in ("插兜", "兜")):
            pose_family = "pocket_casual"
        elif any(k in clean_txt for k in ("领", "拉链", "袖", "帽", "整理", "轻触", "抚", "抓握")) or sc == "CHEST_HALF":
            pose_family = "touch_garment"
        elif sc == "LOW_ANGLE_SHOE" or any(k in clean_txt for k in ("迈步", "行走", "步行", "大步", "走路", "回头", "回眸")):
            pose_family = "walk_stride"
        else:
            pose_family = "stand_casual"
    if sc in ("MACRO_DETAIL", "HAND_DETAIL") and pose_family in ("walk_stride", "step_climb", "lean_rest"):
        pose_family = "touch_garment"
    elif sc == "LOW_ANGLE_SHOE":
        pose_family = "walk_stride"

    raw_gm = str(cal.get("gaze_mode") or "").strip().lower()
    gaze_mode = _GAZE_MODE_ALIAS.get(raw_gm, "")
    if has_back_pose:
        gaze_mode = "side_or_back"
    elif pose_family in ("step_climb", "touch_garment"):
        if gaze_mode not in ("focus_detail", "candid_away"):
            gaze_mode = "focus_detail" if pose_family == "step_climb" or any(k in txt for k in ("低", "脚", "领", "拉链", "袖")) else "candid_away"
    elif not gaze_mode:
        if pose_family == "walk_stride":
            gaze_mode = ("candid_away", "candid_away", "focus_detail", "natural_glance")[h % 4]
        else:
            gaze_mode = ("candid_away", "candid_away", "focus_detail", "natural_glance")[h % 4]

    raw_ev = str(cal.get("expression_vibe") or "").strip()
    expr_vibe = _EXPR_VIBE_ALIAS.get(raw_ev, _EXPR_VIBE_ALIAS.get(raw_ev.lower(), ""))
    if not expr_vibe:
        if gaze_mode == "focus_detail":
            expr_vibe = "focused_down"
        elif gaze_mode == "natural_glance":
            expr_vibe = "gentle_smile" if (h % 2 == 0) else "cool_candid"
        else:
            expr_vibe = ("breezy_calm", "gentle_smile", "cool_candid")[h % 3]

    expr_cue = str(cal.get("expression_cue") or "").strip()
    if not expr_cue:
        if has_back_pose:
            expr_cue = "背身微侧望向远景，肩颈舒展发丝轻动"
        elif pose_family == "step_climb":
            expr_cue = "视线专注落向前方石阶落脚处，神态踏实自然，抓拍绝不看镜头"
        elif gaze_mode == "focus_detail":
            expr_cue = "微垂眼眸专注看向手部衣领或路面，神态安静松弛不看镜头"
        elif expr_vibe == "gentle_smile":
            expr_cue = (
                "嘴角微扬露出一丝松弛浅笑，眼神清亮望向侧前方景物，极具日常分享感"
                if gaze_mode != "natural_glance"
                else "像朋友聊天间隙随性看镜头一眼，嘴角微扬浅笑不僵硬"
            )
        elif expr_vibe == "breezy_calm":
            expr_cue = "迎着户外微风眉眼舒展，视线轻松落在远处天际景物"
        else:
            expr_cue = "日常街拍松弛侧颜，眼神自然望向画面外不抢镜"

    head_dir = str(cal.get("head_direction") or "").strip()
    if not head_dir:
        head_dir = {
            "side_or_back": "背侧自然偏头望向景外",
            "focus_detail": "微垂头颈看向动作落点",
            "natural_glance": "微侧身随性轻转头看镜头一眼",
        }.get(gaze_mode, "头颈自然偏向侧前方景物")

    hand_gesture = str(cal.get("hand_gesture") or "").strip()
    if not hand_gesture:
        if pose_family == "pocket_casual":
            hand_gesture = "单手或双手松弛插于外口袋"
        elif pose_family == "touch_garment":
            hand_gesture = "单手五指微屈轻触领口/门襟拉链"
        elif pose_family == "lean_rest":
            hand_gesture = "前臂或单手自然轻搭栏杆/石壁"
        elif pose_family == "step_climb":
            hand_gesture = "手臂顺势前伸保持平衡"
        else:
            hand_gesture = "双臂顺体态自然垂摆，指节松弛不握拳"

    acc_norm = normalize_pose_accessories(
        cal.get("prop_tag"),
        cal.get("prop_generic_desc"),
        cal.get("accessory_tags"),
        cal.get("accessory_desc_cn"),
        style_vibe=str(cal.get("style_vibe") or ""),
        pose_family=pose_family,
        shot_scale=sc,
        has_back_pose=has_back_pose,
        seed_key=seed_key or txt,
        allow_offline_fallback=True,
    )

    return {
        "pose_family": pose_family,
        "gaze_mode": gaze_mode,
        "expression_vibe": expr_vibe,
        "expression_cue": expr_cue,
        "head_direction": head_dir,
        "hand_gesture": hand_gesture,
        "prop_tag": str(acc_norm["prop_tag"]),
        "prop_generic_desc": str(acc_norm["prop_generic_desc"]),
        "accessory_tags": list(acc_norm["accessory_tags"]),
        "accessory_desc_cn": str(acc_norm["accessory_desc_cn"]),
    }


def _build_pose_lively_cues(
    title: str,
    action_prompt_cn: str,
    shot_scale: str,
    has_back_pose: bool,
    requires_seating: bool,
    camera_pitch: str,
) -> tuple[str, str]:
    """根据头颈朝向、手势与景别生成鲜活有神的神态与微动作提示（杜绝呆滞发直与假笑）。"""
    txt = f"{title} {action_prompt_cn}"
    sc = str(shot_scale or "").strip().upper()

    if has_back_pose:
        if any(k in txt for k in ("回眸", "回转", "侧头", "转头", "侧望")):
            return (
                "背向镜头微侧转头看往侧面景外，眉眼舒展自然，下颌线条清晰松弛",
                "双肩自然下沉，重心微移落于一侧，衣背下摆随体态轻微垂坠",
            )
        if any(k in txt for k in ("迈步", "行走", "前行", "跨步")):
            return (
                "头部自然微偏望向前方远景，后颈松弛舒展，发丝随户外微风轻动",
                "肩背自然放平不僵直，双臂随步伐自然垂摆，衣摆微动贴合身形",
            )
        return (
            "背对镜头肩颈舒展放松，发丝自然轻动，整体神态松弛真切",
            "双肩平稳下沉，手臂自然垂落贴合体侧，上衣背幅与下摆自然垂坠",
        )

    if any(k in txt for k in ("仰头", "仰望", "抬头")):
        return (
            "微仰下巴迎风呼吸，眼神清透聚焦远方树冠，双唇自然放松",
            "肩胸舒展打开，呼吸起伏自然，衣摆与袖口随微风轻轻贴合身侧",
        )

    if any(k in txt for k in ("低头", "垂眸", "低垂", "下阶", "俯身")):
        if any(k in txt for k in ("迈步", "行走", "前行", "跨步", "下阶")):
            return (
                "低头微垂眸看脚下路面落点，神态专注松弛",
                "重心自然前移落于前脚掌，膝踝柔顺微屈，袖摆随步幅轻晃",
            )
        return (
            "低头微垂眸看向胸前衣领或手部动作落点，神态专注松弛",
            "肩颈微前倾弧度自然，指节微屈松弛不僵硬，门襟与袖肘形成真实褶皱",
        )

    if any(k in txt for k in ("扶帽", "拉帽", "帽檐", "扶领", "整领", "拉链", "扶胸", "抚领", "抬手", "举臂", "扶额", "扶颈")):
        return (
            "目光随手部自然落在衣领/袖口细节处，神情专注真实",
            "五指自然微屈轻触对应部位不攥拳，肩肘顺畅上提带动袖臂自然褶皱",
        )

    if any(k in txt for k in ("回眸", "侧头", "转头", "望向", "侧看", "侧目", "叉腰", "插兜", "扶胯")):
        return (
            "自然侧转头望向景外，眉眼舒展有神，发丝微动",
            "重心微倾落于单侧胯腿，肘腕屈曲角度自然发力，下摆随胯部动作产生真实垂坠褶",
        )

    if requires_seating or sc == "SEATED_FULL":
        return (
            "头颈舒展放松望向斜前方景外，眼神清透松弛，双唇自然闭合有呼吸感",
            "上身重心微前倾或自然落坐，双膝屈曲角度松弛，手肘自然搭放于腿侧或膝前",
        )

    if sc == "CHEST_HALF":
        return (
            "目光随姿态自然微偏看向景外或肩领侧方，眼神清透聚焦，双唇自然放松闭合",
            "肩颈微微放松倾斜，锁骨与领口自然贴合，衣身纹理随呼吸真实起伏",
        )

    if any(k in txt for k in ("迈步", "行走", "前行", "跨步", "大步")):
        return (
            "目光自然平视行进前方或微偏景外，神态松弛带随性抓拍感",
            "前后脚迈步重心切换自然，双臂顺步频微摆，裤腿与衣摆随风微扬",
        )

    if camera_pitch == "low_angle_up":
        return (
            "微抬下颌迎着自然天光望向高处远方，眼神清透舒展，双唇自然放松",
            "双肩平稳打开，重心微落一侧微松膝盖，袖摆与下摆自然垂坠有呼吸感",
        )

    return (
        "自然侧偏视线望向景外，眉眼舒展有神，发丝微动",
        "双肩自然下沉不端肩，手腕手指自然微屈垂落，单腿微承重显出日常站姿松弛感",
    )


def _build_clean_pose_copy(
    product_mode: str,
    body_zone: str,
    shot_scale: str,
    gender: str,
    age_group: str,
    short_pose: str = "",
    action_desc_cn: str = "",
    joints: dict[str, Any] | None = None,
    has_back_pose: bool = False,
    style_kind: str = "",
) -> tuple[str, str]:
    """生成正规、纯中文、无编号前缀且贴合单图真实动作的标准标题与构图介绍。"""
    scale_cn = _SCALE_CN_MAP.get(shot_scale, "标准构图")
    if product_mode == "object":
        final_short = str(short_pose or "").strip()
        final_desc = str(action_desc_cn or "").strip()
        if str(shot_scale or "").upper() == "OBJ_HAND":
            title = f"手持演示构图 · {final_short or scale_cn}"
            default_obj_cn = (
                f"关节手自然握持静物单品构图（{scale_cn}），"
                "单手五指微屈扣住单品侧缘并呈斜向举起，主品轮廓占幅清晰，周边背景完全留白。"
            )
        elif str(style_kind or "").strip() == "flatlay_still":
            title = f"桌面静物摆拍 · {final_short or scale_cn}"
            default_obj_cn = (
                f"桌面/台面静物摆拍构图（{scale_cn}），"
                "保留支撑台面透视边界、主品摆位轮廓与旁侧陪衬小物（如包装盒/配件/桌面陈设）空间关系。"
            )
        else:
            title = f"静物空间构图 · {final_short or scale_cn}"
            default_obj_cn = (
                f"静物空间透视占位构图（{scale_cn}），"
                "三维轮廓顺支撑面透视斜向陈列，旁侧陪衬物与主体间距比例清晰完整。"
            )
        action_cn = final_desc or default_obj_cn
        if not action_cn.endswith(("。", "！", "？")):
            action_cn = action_cn + "。"
        return title, action_cn

    zone_cn = _ZONE_CN_MAP.get(body_zone, "全身")
    role_cn = _human_role_cn(gender, age_group)
    pose_phrase, default_desc = _infer_offline_pose_phrase(
        shot_scale=shot_scale,
        joints=joints,
        has_back_pose=has_back_pose,
    )
    final_short = str(short_pose or "").strip() or pose_phrase
    final_desc = str(action_desc_cn or "").strip() or default_desc
    if not final_desc.endswith(("。", "！", "？")):
        final_desc = final_desc + "。"
    title = f"{role_cn} · {final_short} · {zone_cn}展示"
    return title, final_desc


def _detect_dual_mannequin_split(gray_240: np.ndarray) -> tuple[bool, int]:
    """
    检测线稿中央走廊（x 位于 35%..65%）是否存在上下贯通空白缝隙且左右各有一个独立人物主体（如正背面双人并排）。
    返回 (is_dual_split, split_col_in_240)。
    """
    h, w = gray_240.shape[:2]
    ink = gray_240 < 215
    total_ink = int(ink.sum())
    if total_ink < 180:
        return False, w // 2
    col_ratio = ink.mean(axis=0)
    x_start, x_end = int(w * 0.35), int(w * 0.65)
    zero_cols = [c for c in range(x_start, x_end) if float(col_ratio[c]) <= 0.004]
    if len(zero_cols) < 3:
        return False, w // 2
    # 找出连续 >= 3 列的空白走廊段，取最靠近中心的一段中心列
    runs: list[list[int]] = []
    cur: list[int] = []
    for c in zero_cols:
        if not cur or c == cur[-1] + 1:
            cur.append(c)
        else:
            if len(cur) >= 3:
                runs.append(cur)
            cur = [c]
    if len(cur) >= 3:
        runs.append(cur)
    if not runs:
        return False, w // 2
    best_run = min(runs, key=lambda r: abs((r[0] + r[-1]) * 0.5 - w * 0.5))
    split_c = int(round((best_run[0] + best_run[-1]) * 0.5))
    left_ink = ink[:, :split_c]
    right_ink = ink[:, split_c:]
    l_cnt, r_cnt = int(left_ink.sum()), int(right_ink.sum())
    if l_cnt < total_ink * 0.25 or r_cnt < total_ink * 0.25:
        return False, split_c
    ly = np.where(left_ink.any(axis=1))[0]
    ry = np.where(right_ink.any(axis=1))[0]
    if len(ly) == 0 or len(ry) == 0:
        return False, split_c
    if (int(ly[-1] - ly[0]) < h * 0.32) or (int(ry[-1] - ry[0]) < h * 0.32):
        return False, split_c
    return True, split_c


def _hysteresis_ink_recovery(
    gray_f: np.ndarray,
    bg_local: np.ndarray,
    *,
    strong_thresh: float = 18.0,
    weak_thresh: float = 4.5,
    iters: int = 6,
) -> np.ndarray:
    """双阈值滞后连贯保墨：保留与主线相连的受光侧浅灰细线，同时过滤孤立背景噪点。"""
    ink_raw = np.maximum(np.maximum(0.0, bg_local - gray_f), np.maximum(0.0, 248.0 - gray_f))
    strong = ink_raw >= strong_thresh
    weak = ink_raw >= weak_thresh
    conn = strong.copy()
    if bool(conn.any()):
        for _ in range(max(1, int(iters))):
            dil = conn.copy()
            dil[1:, :] |= conn[:-1, :]
            dil[:-1, :] |= conn[1:, :]
            dil[:, 1:] |= conn[:, :-1]
            dil[:, :-1] |= conn[:, 1:]
            dil[1:, 1:] |= conn[:-1, :-1]
            dil[1:, :-1] |= conn[:-1, 1:]
            dil[:-1, 1:] |= conn[1:, :-1]
            dil[:-1, :-1] |= conn[1:, 1:]
            nxt = dil & weak
            if np.array_equal(nxt, conn):
                break
            conn = nxt
    ink = np.where(conn, ink_raw, 0.0).astype(np.float32)
    return ink


def _normalize_wireframe_visual_style(
    raw_bytes: bytes,
    *,
    shot_scale: str = "FULL_BODY",
    is_object: bool = False,
    is_headless: bool = False,
    fix_dual_split: bool = False,
    target_size: tuple[int, int] = (768, 1024),
    quality: int = 95,
) -> tuple[bytes, dict[str, Any]]:
    """
    全库线稿细腻画风统一器（v5.4 · 零粗暴放大、零膨胀、滞后保墨抗锯齿、4:4:4 JPEG 直出）：
    1) 保持 3:4 原始细腻分辨率（不强行放大 2.8x 导致糊粗与锯齿，仅当双人并排切分时抹除右半重复人台并水平居中）；
    2) 双阈值滞后连贯保墨：完整挽救受光侧 gray<=250 浅灰细腿线，抹平纸白阴影；
    3) 零 MaxFilter(3) 膨胀、零硬截断：连续亚像素平滑抗锯齿映射至 #181818..#FFFFFF，编码为无 EXIF 4:4:4 JPEG。
    """
    with Image.open(io.BytesIO(raw_bytes)) as im_raw:
        im_l = im_raw.convert("L")
        iw, ih = im_l.size
        # 仅当输入明显过大(>1152x1536)或非 3:4 时归整到目标分辨率；标准 768x1024 / 1024x1365 原样保留细腻线条
        ratio = iw / float(max(1, ih))
        if abs(ratio - 0.75) <= 0.03 and 600 <= iw <= 1152 and 800 <= ih <= 1536:
            tw, th = iw, ih
        else:
            tw, th = target_size
            if (iw, ih) != (tw, th):
                im_l = im_l.resize((tw, th), PIL_LANCZOS)

    gray_f = np.asarray(im_l, dtype=np.float32)
    small_bg_w, small_bg_h = max(48, tw // 4), max(64, th // 4)
    bg_small = (
        im_l.resize((small_bg_w, small_bg_h), PIL_BILINEAR)
        .filter(ImageFilter.MaxFilter(7))
        .filter(ImageFilter.BoxBlur(2))
    )
    bg_local = np.asarray(bg_small.resize((tw, th), PIL_BILINEAR), dtype=np.float32)
    if is_object:
        # 静物空间构图（台面+陪衬+手持）过滤浅灰阴影纸底，保留真实黑色轮廓线条
        ink_raw = np.maximum(np.maximum(0.0, bg_local - gray_f), np.maximum(0.0, 248.0 - gray_f))
        ink = _hysteresis_ink_recovery(gray_f, bg_local, strong_thresh=38.0, weak_thresh=14.0, iters=6)
    else:
        ink = _hysteresis_ink_recovery(gray_f, bg_local, strong_thresh=24.0, weak_thresh=10.0, iters=6)

    info: dict[str, Any] = {"was_dual_split": False, "rescaled": False, "stroke_boosted": False}

    # 双人并排自愈（存量库修复：裁取左半单人并水平居中于纯白画布，不强行放大）
    if fix_dual_split and not is_object:
        preview_gray = np.asarray(
            Image.fromarray(np.clip(255.0 - ink, 0, 255).astype(np.uint8), mode="L").resize((240, 320), PIL_BILINEAR),
            dtype=np.float32,
        )
        is_dual, split_c = _detect_dual_mannequin_split(preview_gray)
        if is_dual:
            split_px = max(1, min(tw - 1, int(round(split_c / 240.0 * tw))))
            ink[:, split_px:] = 0.0
            fg = ink >= 16.0
            ys_f = np.where(fg.sum(axis=1) >= 2)[0]
            xs_f = np.where(fg.sum(axis=0) >= 2)[0]
            if len(ys_f) > 20 and len(xs_f) > 20:
                x1, x2 = int(xs_f[0]), int(xs_f[-1])
                y1, y2 = int(ys_f[0]), int(ys_f[-1])
                bw, bh = x2 - x1 + 1, y2 - y1 + 1
                canvas = np.zeros((th, tw), dtype=np.float32)
                nx = max(24, (tw - bw) // 2)
                ny = max(24, min(th - bh - 24, y1))
                canvas[ny : ny + bh, nx : nx + bw] = ink[y1 : y2 + 1, x1 : x2 + 1]
                ink = canvas
            info["was_dual_split"] = True

    pad = max(24, int(round(min(tw, th) * 0.025)))
    if not is_headless:
        ink[:pad, :] = 0.0
        ink[:, :pad] = 0.0
        ink[:, -pad:] = 0.0
        fg_bot = np.where((ink >= 18.0).sum(axis=1) >= 2)[0]
        if len(fg_bot) == 0 or int(fg_bot[-1]) < int(th * 0.955):
            ink[-pad:, :] = 0.0

    # 孤立飞墨噪点剔除（与服务端 _postprocess_mannequin_png 保持一致，清除散落白底的小灰斑/脏点）
    if bool((ink >= 12.0).any()):
        try:
            import cv2 as _cv2_wf  # type: ignore
            n_cc, cc_labels, cc_stats, _ = _cv2_wf.connectedComponentsWithStats((ink >= 12.0).astype(np.uint8), connectivity=8)
            if n_cc > 1:
                min_px = 6 if tw <= 800 else 10
                soft_px = 14 if tw <= 800 else 22
                dirty_mask = np.zeros(ink.shape, dtype=bool)
                for lb in range(1, n_cc):
                    area = int(cc_stats[lb, _cv2_wf.CC_STAT_AREA])
                    if area < min_px:
                        dirty_mask |= (cc_labels == lb)
                    elif area < soft_px:
                        comp_m = cc_labels == lb
                        if float(ink[comp_m].max()) < 92.0:
                            dirty_mask |= comp_m
                if bool(dirty_mask.any()):
                    ink[dirty_mask] = 0.0
        except Exception:
            pass

    # 连续平滑抗锯齿映射到 #181818 (24) .. #FFFFFF (255)，软底噪扣减消除浅灰毛刺
    active = ink >= 16.0
    if int(active.sum()) >= 80:
        p90 = float(np.percentile(ink[active], 90))
        scale_ref = max(72.0, min(220.0, p90))
    else:
        scale_ref = 145.0
    ink_eff = np.maximum(0.0, ink - 6.0)
    alpha = np.clip(ink_eff / max(60.0, scale_ref - 6.0), 0.0, 1.0) ** 0.92
    out_l = np.clip(np.round(255.0 - alpha * (255.0 - 24.0)), 24.0, 255.0).astype(np.uint8)
    return v4_common._encode_wireframe_jpeg(out_l, quality=quality), info


def _check_pose_limb_watertightness(
    raw_bytes: bytes,
    *,
    is_object: bool = False,
    is_headless: bool = False,
    shot_scale: str = "FULL_BODY",
) -> tuple[bool, str]:
    """双侧上下分段闭合内腔支撑检测：拦截大腿/小腿外轮廓断裂，兼顾半身/坐姿景别与交叉腿防误杀。"""
    if is_object or is_headless:
        return True, "ok"
    if str(shot_scale or "FULL_BODY").strip().upper() != "FULL_BODY":
        return True, "ok"
    try:
        with Image.open(io.BytesIO(raw_bytes)) as im:
            arr = np.asarray(im.convert("L"), dtype=np.uint8)
    except Exception as exc:
        return False, f"watertight_decode_err:{exc}"
    h, w = arr.shape
    if h < 120 or w < 90:
        return True, "ok"
    wall = arr < 240
    # 1px 4-邻域连通闭合，确保正常 1px 斜细线不漏水
    w_dil = wall.copy()
    w_dil[1:, :] |= wall[:-1, :]
    w_dil[:-1, :] |= wall[1:, :]
    w_dil[:, 1:] |= wall[:, :-1]
    w_dil[:, :-1] |= wall[:, 1:]
    # 若尺寸较大，按 2x2 降采样加速测地漫水填充
    if h >= 320 and w >= 240:
        sh, sw = h // 2, w // 2
        w2 = w_dil[: sh * 2, : sw * 2].reshape(sh, 2, sw, 2).any(axis=(1, 3))
    else:
        sh, sw = h, w
        w2 = w_dil
    ys_raw, xs_raw = np.where(w2)
    if len(ys_raw) < 50:
        return True, "ok"
    w2_sealed = w2.copy()
    if int(ys_raw.max()) >= sh - 4:
        bot_cols = np.where(w2[-4:, :])[1]
        if len(bot_cols) >= 2:
            w2_sealed[-1, int(bot_cols.min()) : int(bot_cols.max()) + 1] = True
    ext = np.zeros((sh, sw), dtype=bool)
    ext[0, :] = ~w2_sealed[0, :]
    ext[-1, :] = ~w2_sealed[-1, :]
    ext[:, 0] = ~w2_sealed[:, 0]
    ext[:, -1] = ~w2_sealed[:, -1]
    for _ in range(max(sh, sw)):
        nxt = ext.copy()
        nxt[1:, :] |= ext[:-1, :]
        nxt[:-1, :] |= ext[1:, :]
        nxt[:, 1:] |= ext[:, :-1]
        nxt[:, :-1] |= ext[:, 1:]
        nxt &= ~w2_sealed
        if np.array_equal(nxt, ext):
            break
        ext = nxt
    interior = (~w2_sealed) & (~ext)
    # 3px 8-邻域膨胀生成闭合内腔邻域支撑掩码，避免交叉腿被中轴切分误判
    near_int = interior.copy()
    for _ in range(3):
        d = near_int.copy()
        d[1:, :] |= near_int[:-1, :]
        d[:-1, :] |= near_int[1:, :]
        d[:, 1:] |= near_int[:, :-1]
        d[:, :-1] |= near_int[:, 1:]
        d[1:, 1:] |= near_int[:-1, :-1]
        d[1:, :-1] |= near_int[:-1, 1:]
        d[:-1, 1:] |= near_int[1:, :-1]
        d[:-1, :-1] |= near_int[1:, 1:]
        near_int = d
    y1, y2 = int(ys_raw.min()), int(ys_raw.max())
    bh = y2 - y1
    if bh < int(sh * 0.27):
        return True, "ok"
    min_band_wall = max(20, int(sh * 0.05))
    min_active_rows = max(6, int(bh * 0.08))
    for bname, f0, f1 in (("thigh", 0.48, 0.68), ("calf", 0.70, 0.90)):
        ry1, ry2 = y1 + int(bh * f0), y1 + int(bh * f1)
        if ry2 <= ry1 + 2:
            continue
        band_w = w2_sealed[ry1:ry2, :]
        _, b_xs = np.where(band_w)
        if len(b_xs) < 2:
            continue
        band_mx = int(round((int(b_xs.min()) + int(b_xs.max())) * 0.5))
        for side, col_slice in (("L", slice(0, band_mx)), ("R", slice(band_mx, sw))):
            wb = w2_sealed[ry1:ry2, col_slice]
            bb = (w2_sealed & near_int)[ry1:ry2, col_slice]
            w_sum = int(wb.sum())
            w_rows = wb.sum(axis=1) >= 1
            active_r = int(w_rows.sum())
            if w_sum < min_band_wall or active_r < min_active_rows:
                continue
            backed_rat = int(bb.sum()) / max(1, w_sum)
            cov = int((w_rows & (bb.sum(axis=1) >= 1)).sum()) / max(1, active_r)
            if backed_rat < 0.55 or cov < 0.55:
                return False, f"broken_limb_{bname}_{side}:rat={backed_rat:.2f},cov={cov:.2f}"
    return True, "ok"


def _check_pose_wireframe_purity(
    raw_bytes: bytes,
    is_object: bool = False,
    is_headless: bool = False,
    *,
    shot_scale: str = "FULL_BODY",
    check_watertight: bool = False,
) -> tuple[bool, str]:
    """校验线稿纯度：拦截彩色花屏、空白废片、双人并排切分、贯通分屏框线、实体大黑块及贴边杂物。"""
    try:
        with Image.open(io.BytesIO(raw_bytes)) as cand_im:
            arr = np.asarray(cand_im.convert("RGB").resize((240, 320), PIL_BILINEAR), dtype=np.float32)
    except Exception as exc:
        return False, f"decode_err:{exc}"
    chroma = arr.max(axis=2) - arr.min(axis=2)
    colored_ratio = float((chroma > 14).mean())
    if colored_ratio > 0.002:
        return False, f"colored_leak:{colored_ratio:.4f}"
    gray = arr.mean(axis=2)
    white_ratio = float((gray >= 238).mean())
    min_white = 0.74 if is_object else 0.84
    if white_ratio < min_white:
        return False, f"low_white_bg:{white_ratio:.3f}"
    ink_ratio = float((gray < 200).mean())
    if ink_ratio < 0.004:
        return False, f"blank_canvas:{ink_ratio:.4f}"
    max_ink = 0.165 if is_object else 0.088
    if ink_ratio > max_ink:
        return False, f"overdense_ink:{ink_ratio:.3f}"
    mid_gray_ratio = float(((gray > 75) & (gray < 220)).mean())
    max_mid_gray = 0.175 if is_object else 0.068
    if mid_gray_ratio > max_mid_gray:
        return False, f"heavy_shading:{mid_gray_ratio:.3f}"
    # 腐蚀剥离正常 <18px 细线，仅检测真正的实心大黑块（避免误伤均匀 #181818 黑线）
    gray_u8_small = Image.fromarray(np.clip(gray, 0, 255).astype(np.uint8), mode="L")
    eroded = np.asarray(gray_u8_small.filter(ImageFilter.MaxFilter(3)), dtype=np.float32)
    solid_blob_ratio = float((eroded <= 85).mean())
    if solid_blob_ratio > 0.0045:
        return False, f"heavy_black_blob:{solid_blob_ratio:.4f}"
    if not is_object:
        ink_mask = gray < 200
        if float(ink_mask.mean(axis=1).max()) > 0.80:
            return False, "horizon_or_env_line_leak"
        if float(ink_mask.mean(axis=0).max()) > 0.85:
            return False, "vertical_split_line_leak"
        if not is_headless:
            is_dual, _ = _detect_dual_mannequin_split(gray)
            if is_dual:
                return False, "dual_mannequin_split"
    if is_headless or is_object:
        # 局部特写与静物手持/桌面边缘允许肢体或台面线贴近画框边缘，仍拦截大面积边框污迹
        tlr_border = np.concatenate([gray[:8, :].ravel(), gray[:, :6].ravel(), gray[:, -6:].ravel()])
        max_border = 0.16 if is_object else 0.14
        if float((tlr_border < 230).mean()) > max_border:
            return False, "headless_border_clutter"
    else:
        four_borders = np.concatenate([gray[:8, :].ravel(), gray[-8:, :].ravel(), gray[:, :8].ravel(), gray[:, -8:].ravel()])
        four_nonwhite = float((four_borders < 230).mean())
        if four_nonwhite > 0.025:
            return False, f"border_clutter:{four_nonwhite:.3f}"
    if check_watertight and (not is_object) and (not is_headless):
        wt_ok, wt_reason = _check_pose_limb_watertightness(
            raw_bytes,
            is_object=is_object,
            is_headless=is_headless,
            shot_scale=shot_scale,
        )
        if not wt_ok:
            return False, wt_reason
    return True, "ok"


_KINEMATICS_SANITIZE_RULES: list[tuple[re.Pattern[str], str, bool]] = [
    # (pattern, replacement, seated_only_cube_aware)
    (re.compile(r"\b(?:baseball\s+cap|bucket\s+hat|sun\s+hat|knit\s+beanie|beanie|balaclava|hooded|hood|cap|hat|brim|visor|headband|helmet)s?\b", re.I), "bald cranial surface", False),
    (re.compile(r"\b(?:sunglasses|eyeglasses|glasses|spectacles|goggles|face\s+mask|mask|earphones|headphones)\b", re.I), "blank facial plane", False),
    (re.compile(r"\b(?:hardshell|softshell|windbreaker|down\s+jacket|puffer\s+jacket|puffer|fleece|jacket|coat|hoodie|sweatshirt|sweater|cardigan|t-shirt|shirt|tee|vest|pullover|cargo\s+pants|trousers|pants|jeans|shorts|leggings|skirt|socks|sock|collar|lapel|neckline|zipper|zip|pockets|pocket|sleeve|cuff|hem|fabric|cloth|clothing|garment|outfit|apparel|wrinkles|folds|seams|seam)s?\b", re.I), "smooth mannequin limb segment", False),
    (re.compile(r"\b(?:running\s+shoes|trail\s+shoes|hiking\s+boots|sneakers|sneaker|boots|boot|shoes|shoe|shoelaces|shoelace|laces|lace|outsole|midsole|soles|sole|treads|tread)s?\b", re.I), "smooth featureless wedge foot block", False),
    (re.compile(r"\b(?:backpack|rucksack|daypack|crossbody\s+bag|shoulder\s+bag|handbag|tote\s+bag|tote|bag|pack|shoulder\s+strap|crossbody\s+strap|strap|sling|belt|wristband|watch|bracelet|lanyard|keychain)s?\b", re.I), "bare mannequin joint", False),
    (re.compile(r"\b(?:trekking\s+poles|trekking\s+pole|hiking\s+poles|hiking\s+pole|ski\s+poles|ski\s+pole|walking\s+sticks|walking\s+stick|poles|pole|umbrella|smartphone|phone|digital\s+camera|dslr\s+camera|handheld\s+camera|coffee\s+cup|water\s+bottle|bottle|cup|mug|tag|label|logo|text)s?\b", re.I), "empty air", False),
    (re.compile(r"\b(?:boulders|boulder|rocks|rock|stones|stone|tree\s+trunk|trees|tree|branches|leaves|grass|lawn|snow|mountain|mountains|railing|handrail|fence|wall|bench|chair|stool|steps|stairs|curb|ledge|log|ground|pavement|sidewalk|trail|path)s?\b", re.I), "__ENV_NOUN__", True),
]


def _sanitize_kinematics_text(text: str, is_seated_hint: bool = False) -> str:
    """将 VLM 提取的动作几何文本中的服饰/帽镜/鞋带/包具/自然景物词强制替换为纯素体几何词。"""
    cleaned = re.sub(r"\boff-camera\b", "off-frame", str(text or ""), flags=re.I)
    cleaned = re.sub(r'[{}\[\]"“”]+', " ", cleaned)
    seated_ctx = bool(is_seated_hint or re.search(r"\b(?:sit|sitting|seated|perch|perched|resting\s+on)\b", cleaned, re.I))
    for pat, repl, cube_aware in _KINEMATICS_SANITIZE_RULES:
        use_repl = ("plain unshaded wireframe cube" if seated_ctx else "blank white space") if cube_aware else repl
        cleaned = pat.sub(use_repl, cleaned)
    # 折叠重复占位词与多余标点
    for tok in ("smooth mannequin limb segment", "bald cranial surface", "blank white space", "empty air"):
        cleaned = re.sub(rf"(?:{re.escape(tok)}(?:\s*[,;/]\s*|\s+))+{re.escape(tok)}", tok, cleaned, flags=re.I)
    cleaned = re.sub(r"\s+", " ", cleaned).strip(" ,.;:")
    return cleaned


def _extract_clean_pose_kinematics_with_gender(
    src_img: Path,
    *,
    is_headless: bool,
    is_object: bool,
    vlm_url: str,
    cache_dir: Path,
    shot_scale: str = "FULL_BODY",
    default_gender: str = "female",
) -> tuple[str, str]:
    """
    用 VLM 提取脱敏纯几何骨骼角度描述与单图模特真实性别（缓存于 .distill_cache），
    供 Comfly t2i 与 5090 按男/女体型解耦绘制纯白底黑线人台。
    """
    csha = _get_file_content_sha16(src_img)
    mode_tok = "obj" if is_object else ("hl" if is_headless else "hd")
    c_file = cache_dir / f"v43_kinematics_c_{csha}_{mode_tok}.json"
    if c_file.is_file():
        try:
            cached = json.loads(c_file.read_text(encoding="utf-8"))
            if isinstance(cached, dict) and str(cached.get("kinematics_en") or "").strip():
                cg = str(cached.get("subject_gender") or "").strip().lower()
                if cg not in ("male", "female"):
                    cg = default_gender if default_gender in ("male", "female") else "female"
                return str(cached["kinematics_en"]).strip(), ("none" if is_object else cg)
        except Exception:
            pass

    if is_object:
        kin_prompt = (
            "Describe ONLY the abstract 3D bounding geometry and camera framing of the main object in concise English (<60 words). "
            'Return strict JSON: {"camera_angle":"...","geometry_boxes":"1-2 simple 3D rectangular prisms or cylinders with proportions and tilt","horizon_line":"none or one surface line angle"}. '
            "NEVER name shoes, clothing, brands, logos, grass, tables, or hands."
        )
    elif is_headless:
        kin_prompt = (
            "Describe ONLY the bare cropped anatomical limb/hand/foot joint geometry visible inside this frame in concise English (<85 words). "
            'Return strict JSON: {"subject_gender":"male|female","framing_crop":"cropped lower-legs and feet OR cropped hands/forearms ONLY (NO head, NO torso)","camera_angle":"eye-level|low-angle|high-angle + framing","camera_pitch_deg":"numeric pitch angle e.g. +18 for low-angle upward, -15 for high-angle downward, or 0 for eye-level","visible_limbs_joints":"exact calf, ankle, foot tilt angles OR forearm, wrist, five-finger curl angles and spacing","support_plane":"none or plain ground tilt"}. '
            "NEVER zoom out, NEVER invent a head, and NEVER mention shoes, laces, soles, socks, pants, sleeves, watches, grass, or pavement."
        )
    else:
        kin_prompt = (
            "Extract ONLY pure geometric anatomical mannequin joint angles, camera pitch angle, and the real model gender from the main person in concise English (<115 words). "
            'Return strict JSON: {"subject_gender":"male|female","framing_crop":"full_body|three_quarter|chest_up|seated","camera_angle":"eye-level|low-angle|high-angle + frontal|3-4|profile","camera_pitch_deg":"numeric pitch angle e.g. +18 for low-angle upward, -15 for high-angle downward, or 0 for eye-level","head_neck":"bald egg-shaped head pitch (chin up/level/down degrees), yaw, and gaze direction ONLY","torso_pelvis":"spine lean, shoulder tilt, hip shift","left_arm_hand":"shoulder, elbow bend, forearm, wrist and five-finger pose","right_arm_hand":"shoulder, elbow bend, forearm, wrist and five-finger pose","legs_feet":"stance, knee bend, foot angle OR cropped below waist OR seated on plain wireframe cube","is_seated":true|false}. '
            "ABSOLUTE BAN: NEVER mention clothes, collar, zipper, pockets, hair, glasses, hat, shoes, laces, backpack, straps, poles, rocks, benches, trees, or grass."
        )

    fallback_map = {
        "LOW_ANGLE_SHOE": "tightly cropped bare lower mannequin legs, ankles, and two smooth featureless wedge foot blocks standing in 3/4 view",
        "HAND_DETAIL": "tightly cropped bare articulated five-finger mannequin hands and forearms in natural mid-frame grip",
        "SEATED_FULL": "full-body bare ball-jointed mannequin seated casually on a plain unshaded wireframe cube, natural relaxed limbs",
        "CHEST_HALF": "chest-up three-quarter view bare ball-jointed mannequin with slight torso turn and natural raised hand gesture",
        "THREE_QUARTER": "three-quarter view standing bare ball-jointed mannequin from knees up, relaxed shoulder and elbow angles",
    }
    fallback_en = (
        "one clean upright minimalist 3D rectangular prism wireframe box in 3/4 view"
        if is_object
        else fallback_map.get(shot_scale, "full-body standing bare ball-jointed mannequin in relaxed natural three-quarter stance")
    )

    kin_en = ""
    subj_gender = "none" if is_object else (default_gender if default_gender in ("male", "female") else "female")
    try:
        res = v4_common.vlm_inspect_bytes(vlm_url, src_img, kin_prompt, timeout=35)
        if isinstance(res, dict):
            vg = str(res.get("subject_gender") or "").strip().lower()
            if (not is_object) and vg in ("male", "female"):
                subj_gender = vg
            is_seated = bool(res.get("is_seated"))
            pieces: list[str] = []
            for k in ("framing_crop", "camera_angle", "camera_pitch_deg", "head_neck", "torso_pelvis", "left_arm_hand", "right_arm_hand", "legs_feet", "visible_limbs_joints", "geometry_boxes", "support_plane", "horizon_line"):
                v = str(res.get(k) or "").strip()
                if v and v.lower() != "none":
                    pieces.append(f"{k}: {v}")
            if not pieces and str(res.get("raw") or "").strip():
                raw_txt = str(res["raw"]).strip()
                kv_vals = [m.strip() for m in re.findall(r':\s*"([^"\n]{4,})', raw_txt) if m.strip()]
                pieces.append("; ".join(kv_vals) if kv_vals else raw_txt)
            if pieces:
                cand_kin = _sanitize_kinematics_text("; ".join(pieces), is_seated_hint=is_seated)
                if len(cand_kin) >= 35:
                    kin_en = cand_kin
    except Exception:
        kin_en = ""

    if len(kin_en) < 35:
        kin_en = fallback_en
    v4_common.save_json_atomic(c_file, {"kinematics_en": kin_en, "subject_gender": subj_gender})
    return kin_en, subj_gender


def _extract_clean_pose_kinematics(
    src_img: Path,
    *,
    is_headless: bool,
    is_object: bool,
    vlm_url: str,
    cache_dir: Path,
    shot_scale: str = "FULL_BODY",
) -> str:
    """向后兼容包装：仅返回脱敏纯几何骨骼角度描述。"""
    kin_en, _ = _extract_clean_pose_kinematics_with_gender(
        src_img,
        is_headless=is_headless,
        is_object=is_object,
        vlm_url=vlm_url,
        cache_dir=cache_dir,
        shot_scale=shot_scale,
    )
    return kin_en


def _mannequin_anatomy_clause(gender: str) -> str:
    """统一为极简光滑 BJD 工业球形关节素体风格，男女仅通过骨骼肩胯比例区分，严禁腹肌/胸肌/内裤缝线。"""
    if str(gender or "").strip().lower() == "male":
        return (
            "masculine broad-shouldered straight-waisted minimalist smooth industrial ball-jointed mannequin "
            "(smooth continuous flat torso and pelvic shell, straight rectangular torso, narrow straight male hips, broader flat shoulders with shoulder-to-hip ratio ~1.35; "
            "ZERO hourglass waist, ZERO hip flare, ZERO pectoral/chest muscle lines, ZERO six-pack/abdominal muscle lines, ZERO underwear/brief seam lines)"
        )
    return (
        "feminine slender minimalist smooth industrial ball-jointed mannequin "
        "(smooth featureless contoured chest-and-pelvis shell with natural waist taper and shoulder-to-hip ratio ~1.05; "
        "STRICTLY same plain industrial BJD construction as male model, ZERO realistic breasts/cleavage lines, ZERO pectoral/abdominal muscle lines, ZERO bikini/bodysuit/underwear seam lines, ZERO fashion croquis hatching)"
    )


def _build_mannequin_t2i_prompt(
    kinematics_en: str,
    *,
    is_object: bool,
    is_headless: bool,
    gender: str = "female",
) -> str:
    """组装 Comfly 纯文生图 (t2i) 无污染、全库统一画风（#181818 BJD 球形关节工业素体 / CAD 框线）的提示词。"""
    if is_object:
        return (
            "Pure monochrome #181818 uniform 3px technical CAD wireframe on 100% solid #FFFFFF pure white 3:4 canvas "
            "(ZERO gray shading, ZERO tonal fill, ZERO color, ZERO text/brand logos). "
            f"Matching this spatial description: {kinematics_en}. "
            "If handheld, draw a smooth bare ball-jointed mannequin hand gripping the unbranded geometric product contour; "
            "if tabletop/mounted, draw clean table/surface perspective lines, the unbranded hero contour, and simplified unbranded outlines of nearby secondary props."
        )
    if is_headless:
        return (
            "Pure monochrome minimalist industrial ball-jointed mannequin close-up CAD line drawing "
            "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white 3:4 canvas; ZERO gray shading, ZERO tonal fill, ZERO cross-hatching, ZERO color). "
            "Depict ONLY bare, smooth, featureless matte-shell anatomical ball-jointed mannequin limb segments "
            "(spherical joint rings, smooth featureless wedge foot blocks, or bare articulated five-finger hands) "
            f"matching this exact cropped framing (do NOT zoom out or invent a head): {kinematics_en}. "
            "ABSOLUTE NEGATIVE CONSTRAINTS: STRICTLY NO clothes, NO pants, NO cuffs, NO socks texture, NO shoelaces, NO shoe logos, NO soles/treads, "
            "NO bags, NO straps, NO grass, NO floor texture, NO scenery, NO shadows, NO text, NO border."
        )
    anat_clause = _mannequin_anatomy_clause(gender)
    gender_neg = (
        ", NO hourglass waist, NO exaggerated hip tilt, NO breast contours, NO feminine hand-on-hip pose"
        if str(gender or "").strip().lower() == "male"
        else ", NO realistic breasts or cleavage, NO lingerie/bodysuit seam lines, NO fashion croquis sketch strokes"
    )
    return (
        "Pure monochrome minimalist smooth industrial ball-jointed mannequin CAD line drawing "
        "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white 3:4 canvas with ~10% clean white margin around non-cropped edges; "
        "ZERO gray shading, ZERO tonal fill, ZERO muscle/rib anatomy lines, ZERO cross-hatching, ZERO color). "
        f"Subject: STRICTLY ONE SINGLE bare, smooth, featureless {anat_clause} (NEVER draw front-and-back dual figures or side-by-side views), "
        "with clean torso/pelvis centerline axes, spherical ball-joint rings at shoulders/elbows/wrists/hips/knees/ankles, "
        "bare articulated five-finger hands, and smooth featureless geometric wedge foot blocks (ZERO shoe details). "
        "Head Rule: Completely bald, smooth, featureless egg-shaped mannequin head with ONLY two thin perpendicular construction crosshair lines showing head pitch, tilt, and facing direction. "
        "Perspective Rule: Strictly render the 3D camera perspective foreshortening matching camera_angle (e.g. dramatic low-angle upward hero perspective or elevated downward trail perspective); NEVER flatten into a 0-degree orthographic textbook chart. "
        f"Exact Pose Geometry: {kinematics_en}. "
        "100% CLOSED UNBROKEN LIMB CONTOURS MANDATORY: Draw BOTH inner and outer boundary lines of every thigh, knee, calf/shin, ankle, foot, upper arm, forearm, hand, and torso continuously from joint ring to joint ring; NEVER leave open 'lost-edge' sketch gaps on sunlit sides. "
        "ABSOLUTE NEGATIVE CONSTRAINTS: STRICTLY NO duplicate side-by-side mannequin, NO clothes, NO collar, NO jacket, NO zipper, NO pockets, NO seams, NO wrinkles, "
        "NO hair, NO bangs, NO bun, NO eyes, NO eyebrows, NO nose, NO mouth, NO ears, NO glasses/sunglasses, NO hat/cap/beanie, "
        f"NO shoelaces/soles, NO backpack/straps, NO trekking poles/cups/phones/props, NO trees/rocks/ground/horizon lines, NO gray shading, NO text, NO border{gender_neg}."
    )


def _verify_pose_wireframe_vlm(
    raw_bytes: bytes,
    vlm_url: str,
    *,
    is_object: bool,
    is_headless: bool,
    expected_gender: str = "",
) -> tuple[bool, list[str]]:
    """调用 VLM 对候选素体/静物线稿执行语义复检，拦截帽镜衣饰/道具残留及男款生成女体轮廓漂移。"""
    if is_object:
        vp = (
            "Inspect this black-and-white wireframe drawing. It MUST depict clean monochrome #181818 thin vector outlines on solid #FFFFFF white background "
            "showing either (A) a bare ball-jointed mannequin hand holding a simplified unbranded product contour, OR "
            "(B) a simplified unbranded product outline resting on clean table/mount lines with simplified unbranded outlines of adjacent props. "
            "Reject ONLY if you see readable brand text/logos, heavy dark grayscale photo shading/blobs, or messy full-room photo clutter. "
            'Return strict JSON: {"pass": true|false, "defects": ["short English defect code if false"]}.'
        )
    else:
        crop_note = (
            "cropped bare headless anatomical mannequin limbs/hands/feet ONLY (no clothes, no shoelaces, no socks texture)"
            if is_headless
            else "single bare bald featureless ball-jointed anatomical mannequin on pure #FFFFFF white background"
        )
        male_extra = (
            " 7) 'feminine_body_or_pose' (hourglass slim waist, curved bust line, flared female pelvis/hips, ladylike cocked-hip stance, cutesy chin-rest/hand-on-hip/seated side-leg-tuck, or kneeling),"
            if str(expected_gender or "").strip().lower() == "male" and not is_headless
            else ""
        )
        vp = (
            f"Strict QC check: This image MUST show a {crop_note}. "
            "Set pass=false immediately and list defect codes if ANY of these appear (even in pure black outline): "
            "1) 'hair_face_hat_glasses' (hair/bun/bangs/eyes/nose/mouth/ears/cap/hat/beanie/glasses/sunglasses), "
            "2) 'clothing_details' (shirt/jacket/collar/lapel/zipper/pockets/cuffs/socks/fabric folds), "
            "3) 'shoe_laces_or_treads' (shoelaces/sneaker panels/sole treads), "
            "4) 'handheld_prop_leak' (backpack/crossbody strap/trekking pole/stick/umbrella/phone/cup/bottle in hand), "
            "5) 'background_or_shading_or_collage' (trees/rocks/real bench/grass/horizon clutter/gray shading/split-screen collage/dual side-by-side figures),"
            f"{male_extra} "
            'Return strict JSON ONLY: {"pass": true|false, "defects": []}.'
        )
    try:
        res = v4_common.vlm_inspect_image_bytes(vlm_url, raw_bytes, vp, timeout=35, max_tokens=96)
        if isinstance(res, dict) and "pass" in res:
            passed = bool(res.get("pass"))
            defs = [str(d).strip() for d in (res.get("defects") or []) if str(d).strip()]
            return passed, defs
    except Exception:
        pass
    return True, []


_POSE_PAIR_CALIBRATE_PROMPT_OBJ = (
    "你将看到一张左右拼接对照图：【左图=实拍静物原图】、【右图=白底黑线空间占位线稿】。\n"
    "判断左图是手持展示（有人手拿握/托举商品）、还是桌面台面多物摆拍（放在桌面/盒旁且旁侧有其他陪衬物）、还是车把/纯近景微距，严格返回 JSON：\n"
    '{"valid":true|false,"reject_reason":"","shot_scale":"OBJ_HAND|OBJ_HERO|OBJ_SIDE45|OBJ_MACRO",'
    '"short_pose":"4到8个纯中文字概括构图如单手握持斜举/桌面斜陈含盒/桌面俯拍平铺",'
    '"action_prompt_cn":"20到45个纯中文字具体描述：若手持则描述手型握姿与商品朝向；若桌面摆拍则描述桌面摆放角度及旁侧陪衬物品关系",'
    '"style_vibe":"outdoor_gorpcore|urban_cleanfit|sport_energetic|cozy_home|desk_minimal|fresh_daily",'
    '"camera_height_mode":"ground_low|knee_crouch|chest_eye|desk_45|top_flatlay",'
    '"contact_physics_cn":"12到32个纯中文字描摹左图底座接触台面或指腹受力压贴的真实接触阴影与重力贴合感",'
    '"scale_anchor_cn":"12到32个纯中文字描摹左图商品相对手掌或桌面参照物的真实尺寸比例尺"}\n'
    "规则：1）左图若是手拿着商品而右图完全没画出握持人手、或左图桌上摆着且旁有他物而右图变成完全失真乱涂，则判 valid=false；"
    "2）中文描述禁止出现英文字母，禁止出现“线稿/人台/素体/包围盒/规则/实拍”字样。"
)


_POSE_PAIR_CALIBRATE_PROMPT_HUMAN = (
    "你将看到一张左右拼接对照图：【左图=实拍原图】、【右图=提取出的白底黑线人台姿态图】。\n"
    "请以【右图】动作几何为主、以【左图】真人脸部神态与随身配饰/道具为辅，逐项返回严格 JSON：\n"
    '{"valid":true|false,"reject_reason":"","gender":"male|female","age_group":"young_adult|middle_aged|youth",'
    '"shot_scale":"FULL_BODY|THREE_QUARTER|SEATED_FULL|CHEST_HALF|HEAD_CLOSEUP|MACRO_DETAIL|HAND_DETAIL|LOW_ANGLE_SHOE",'
    '"has_back_pose":true|false,"short_pose":"4到8个纯中文字概括具体动作","action_prompt_cn":"25到48个纯中文字具体描摹站坐朝向双腿手势",'
    '"pose_family":"walk_stride|lean_rest|step_climb|touch_garment|pocket_casual|seated_chill|stand_casual",'
    '"gaze_mode":"candid_away|focus_detail|natural_glance|side_or_back",'
    '"expression_vibe":"gentle_smile|breezy_calm|focused_down|cool_candid",'
    '"expression_cue":"14到32个纯中文字描摹左图真实日常微表情与视线状态",'
    '"candid_micro_expr_cn":"14到34个纯中文字精准还原左图人物唇角/眉眼/碎发/不经意抓拍微神态（禁止假笑套话）",'
    '"style_vibe":"outdoor_gorpcore|urban_cleanfit|sport_energetic|cozy_home|desk_minimal|fresh_daily",'
    '"camera_height_mode":"ground_low|knee_crouch|chest_eye|desk_45|top_flatlay",'
    '"contact_physics_cn":"12到34个纯中文字描摹左图鞋底踩地/臀腿落坐受压堆褶/手掌贴合接触阴影",'
    '"scale_anchor_cn":"12到32个纯中文字描摹主推服饰或装备与人体头身肩宽的真实合身尺度比例",'
    '"head_direction":"例如头微转向左前方/微低头看衣领/平视前方",'
    '"hand_gesture":"例如左手轻扶衣领/双手插兜/自然垂臂轻摆",'
    '"prop_tag":"none|cap_or_hat|sunglasses_perched|sunglasses_worn|clear_glasses|face_mask|backpack_strap|canvas_tote|crossbody_or_waist_bag|sport_duffel|coffee_cup|water_bottle_or_gear|rail_or_rock_touch",'
    '"prop_generic_desc":"主道具去品牌纯中文短语（如戴素色棒球帽/单肩搭户外双肩包带/拎热咖啡杯/戴素色口罩），无则留空",'
    '"accessory_tags":["从上述非none枚举中提取左图真人同时佩戴或携带的全部生活配饰与道具，如帽子+包可多选，无则填[]"],'
    '"accessory_desc_cn":"去品牌化的全套随身配饰与道具纯中文短语（如头戴素色棒球帽并斜挎小包、轻拿咖啡杯），无则留空"}\n'
    "必须遵守以下硬性规则（违反任一条直接校准或判 valid=false）：\n"
    "1. 剔除残次（valid=false）：右图出现多人/上下或左右拼格、人物严重残缺变形、右图线稿中残留大片杂物墨块（如畸形水杯/手杖残影）、右图姿势与左图完全错位（如左站右坐）、仅拍腰部以下无头裤腿、或双膝跪地；注意：左图真人戴帽子/口罩/墨镜/眼镜或背各类包属于需写入 accessory_tags 的宝贵配饰，右图人台骨架干净即可判 valid=true！\n"
    "2. 性别铁律：只要右图呈现出沙漏细腰宽胯/胸部曲线，或存在叉腰扭胯、并膝斜坐、手扶下颌等女性化体态，或左图原本就是女性，gender 必须判为 female，严禁标成 male！只有右图为宽肩平胸直腰男性体态、左图为男性且动作阳刚舒展（如垂手站/迈步/阔膝坐/攀登/背影）时，gender 才可标 male。\n"
    "3. 景别铁律：坐姿/蹲姿即使截脚也必须标 SEATED_FULL；露出完整双脚鞋底站走必须标 FULL_BODY；大腿/膝部以上不露脚标 THREE_QUARTER；胸上或腰上近景标 CHEST_HALF；仅拍小腿与双脚鞋履的无头下肢图必须标 LOW_ANGLE_SHOE；仅躯干/衣领/袖口等局部特写才标 MACRO_DETAIL！\n"
    "4. 背影判断：右图明显为正背面或侧后背对镜头（看不到正脸），has_back_pose=true，否则 false。\n"
    "5. 真实种草神态提取：认真观察【左图】真人的日常表情与视线——如果是攀爬/跨步/行走/整衣领，gaze_mode 必须判为 candid_away 或 focus_detail；如果是松弛浅笑请保留为 gentle_smile（如嘴角微扬松弛浅笑），仅禁夸张露齿大笑；禁止编写商业冷峻摆拍盯镜头。\n"
    "6. 纯中文与禁词：中文描述字段严禁出现英文字母与品牌名，严禁出现“素体/线稿/人台/包围盒/规则/托腮/戏水/无首/冷峻/实拍”等词汇。"
)


def _compose_pose_pair_jpeg(src_img: Path, wireframe_bytes: bytes) -> bytes | None:
    """将【左图原图 + 右图线稿】拼接为 980px 宽对比 JPEG，供单路/批量 VLM 校准复用。"""
    try:
        with Image.open(src_img) as im_s, Image.open(io.BytesIO(wireframe_bytes)) as im_w:
            s_rgb = im_s.convert("RGB")
            w_rgb = im_w.convert("RGB")
            s_rgb.thumbnail((480, 640), PIL_BILINEAR)
            w_rgb.thumbnail((480, 640), PIL_BILINEAR)
            pair_canvas = Image.new("RGB", (s_rgb.width + w_rgb.width + 12, max(s_rgb.height, w_rgb.height)), (255, 255, 255))
            pair_canvas.paste(s_rgb, (0, 0))
            pair_canvas.paste(w_rgb, (s_rgb.width + 12, 0))
            buf = io.BytesIO()
            pair_canvas.save(buf, format="JPEG", quality=88)
            return buf.getvalue()
    except Exception:
        return None


def _parse_calibrated_pose_dict(
    res: Any,
    cur_meta: dict[str, Any],
    is_obj_mode: bool,
) -> dict[str, Any] | None:
    """归一化 VLM 校准返回的动作/静物 JSON 字段，失败返回 None。"""
    if not isinstance(res, dict) or "valid" not in res:
        return None
    if is_obj_mode:
        norm_sc = str(res.get("shot_scale") or cur_meta.get("shot_scale") or "OBJ_HERO").strip().upper()
        if norm_sc not in ("OBJ_HAND", "OBJ_HERO", "OBJ_SIDE45", "OBJ_MACRO"):
            norm_sc = "OBJ_HERO"
        sp = re.sub(r"[A-Za-z0-9_]+", "", str(res.get("short_pose") or "")).strip()
        ap = re.sub(r"[A-Za-z]+", "", str(res.get("action_prompt_cn") or "")).strip()
        c_phys = re.sub(r"[A-Za-z]+", "", str(res.get("contact_physics_cn") or "")).strip()
        s_anc = re.sub(r"[A-Za-z]+", "", str(res.get("scale_anchor_cn") or "")).strip()
        for bad_w in ("素体", "线稿", "人台", "包围盒", "规则", "实拍"):
            sp = sp.replace(bad_w, "")
            ap = ap.replace(bad_w, "")
            c_phys = c_phys.replace(bad_w, "")
            s_anc = s_anc.replace(bad_w, "")
        sv_raw = str(res.get("style_vibe") or "").strip().lower()
        chm_raw = str(res.get("camera_height_mode") or "").strip().lower()
        return {
            "valid": bool(res.get("valid")),
            "reject_reason": str(res.get("reject_reason") or "").strip(),
            "gender": "none",
            "age_group": "all",
            "shot_scale": norm_sc,
            "has_back_pose": False,
            "short_pose": sp.strip(),
            "action_prompt_cn": ap.strip(),
            "style_vibe": (sv_raw if sv_raw in VALID_STYLE_VIBES else ""),
            "camera_height_mode": (chm_raw if chm_raw in VALID_CAMERA_HEIGHT_MODES else ""),
            "contact_physics_cn": c_phys.strip(),
            "scale_anchor_cn": s_anc.strip(),
            "candid_micro_expr_cn": "",
            "pose_family": "",
            "gaze_mode": "",
            "expression_vibe": "",
            "expression_cue": "",
            "head_direction": "",
            "hand_gesture": "",
            "prop_tag": "",
            "prop_generic_desc": "",
            "accessory_tags": [],
            "accessory_desc_cn": "",
        }

    norm_sc = str(res.get("shot_scale") or cur_meta.get("shot_scale") or "FULL_BODY").strip().upper()
    if norm_sc not in SCALE_SHORT_MAP:
        norm_sc = str(cur_meta.get("shot_scale") or "FULL_BODY")
    norm_gd = str(res.get("gender") or cur_meta.get("gender") or "female").strip().lower()
    if norm_gd not in ("male", "female"):
        norm_gd = "female"
    norm_ag = str(res.get("age_group") or cur_meta.get("age_group") or "young_adult").strip().lower()
    if norm_ag not in ("young_adult", "middle_aged", "youth"):
        norm_ag = "young_adult"

    sp = re.sub(r"[A-Za-z0-9_]+", "", str(res.get("short_pose") or "")).strip()
    ap = re.sub(r"[A-Za-z]+", "", str(res.get("action_prompt_cn") or "")).strip()
    ec = re.sub(r"[A-Za-z]+", "", str(res.get("expression_cue") or "")).strip()
    cme = re.sub(r"[A-Za-z]+", "", str(res.get("candid_micro_expr_cn") or "")).strip()
    c_phys = re.sub(r"[A-Za-z]+", "", str(res.get("contact_physics_cn") or "")).strip()
    s_anc = re.sub(r"[A-Za-z]+", "", str(res.get("scale_anchor_cn") or "")).strip()
    hd = re.sub(r"[A-Za-z]+", "", str(res.get("head_direction") or "")).strip()
    hg = re.sub(r"[A-Za-z]+", "", str(res.get("hand_gesture") or "")).strip()
    pg = re.sub(r"[A-Za-z]+", "", str(res.get("prop_generic_desc") or "")).strip()
    for bad_w in ("素体", "线稿", "人台", "包围盒", "规则", "无首", "戏水", "冷峻", "实拍"):
        sp = sp.replace(bad_w, "")
        ap = ap.replace(bad_w, "")
        ec = ec.replace(bad_w, "")
        cme = cme.replace(bad_w, "")
        c_phys = c_phys.replace(bad_w, "")
        s_anc = s_anc.replace(bad_w, "")
    if norm_gd == "male":
        sp = sp.replace("托腮", "扶颌")
        ap = ap.replace("托腮", "轻触下颌")

    pose_family = _POSE_FAMILY_ALIAS.get(str(res.get("pose_family") or "").strip().lower(), "")
    gaze_mode = _GAZE_MODE_ALIAS.get(str(res.get("gaze_mode") or "").strip().lower(), "")
    raw_ev = str(res.get("expression_vibe") or "").strip()
    expr_vibe = _EXPR_VIBE_ALIAS.get(raw_ev, _EXPR_VIBE_ALIAS.get(raw_ev.lower(), ""))
    acc_norm = normalize_pose_accessories(
        res.get("prop_tag"),
        pg.strip(),
        res.get("accessory_tags"),
        res.get("accessory_desc_cn"),
        pose_family=pose_family,
        shot_scale=norm_sc,
        has_back_pose=bool(res.get("has_back_pose")),
        allow_offline_fallback=False,
    )
    sv_raw = str(res.get("style_vibe") or "").strip().lower()
    chm_raw = str(res.get("camera_height_mode") or "").strip().lower()

    return {
        "valid": bool(res.get("valid")),
        "reject_reason": str(res.get("reject_reason") or "").strip(),
        "gender": norm_gd,
        "age_group": norm_ag,
        "shot_scale": norm_sc,
        "has_back_pose": bool(res.get("has_back_pose")),
        "short_pose": sp.strip(),
        "action_prompt_cn": ap.strip(),
        "style_vibe": (sv_raw if sv_raw in VALID_STYLE_VIBES else ""),
        "camera_height_mode": (chm_raw if chm_raw in VALID_CAMERA_HEIGHT_MODES else ""),
        "contact_physics_cn": c_phys.strip(),
        "scale_anchor_cn": s_anc.strip(),
        "candid_micro_expr_cn": cme.strip(),
        "pose_family": pose_family,
        "gaze_mode": gaze_mode,
        "expression_vibe": expr_vibe,
        "expression_cue": ec.strip(),
        "head_direction": hd.strip(),
        "hand_gesture": hg.strip(),
        "prop_tag": str(acc_norm["prop_tag"]),
        "prop_generic_desc": str(acc_norm["prop_generic_desc"]),
        "accessory_tags": list(acc_norm["accessory_tags"]),
        "accessory_desc_cn": str(acc_norm["accessory_desc_cn"]),
    }


def _calibrate_pose_record_vlm(
    src_img: Path,
    wireframe_bytes: bytes,
    *,
    cur_meta: dict[str, Any],
    vlm_url: str,
    cache_dir: Path,
) -> dict[str, Any]:
    """
    结合【左侧实拍原图 + 右侧线稿】并排对照图，由 VLM 逐图独立校对单条动作记录的真实 JSON 属性，
    按线稿内容哈希缓存在 .distill_cache/v44_pose_cal_c_{wsha}.json。
    """
    wsha = hashlib.sha1(wireframe_bytes).hexdigest()[:16]
    is_obj_mode = str(cur_meta.get("product_mode") or "") == "object"
    c_file = cache_dir / f"v44_pose_cal_c_{wsha}.json"
    if c_file.is_file():
        try:
            cached = json.loads(c_file.read_text(encoding="utf-8"))
            if isinstance(cached, dict) and "valid" in cached:
                has_v73 = (not cached.get("valid")) or (
                    bool(cached.get("style_vibe"))
                    and (is_obj_mode or ("candid_micro_expr_cn" in cached))
                )
                if has_v73:
                    if (not is_obj_mode) and cached.get("valid") and "accessory_tags" not in cached:
                        acc_fill = normalize_pose_accessories(
                            cached.get("prop_tag"),
                            cached.get("prop_generic_desc"),
                            allow_offline_fallback=False,
                        )
                        cached.update(acc_fill)
                    return cached
        except Exception:
            pass

    pair_bytes = _compose_pose_pair_jpeg(src_img, wireframe_bytes)
    if not pair_bytes:
        return {}
    prompt = _POSE_PAIR_CALIBRATE_PROMPT_OBJ if is_obj_mode else _POSE_PAIR_CALIBRATE_PROMPT_HUMAN
    max_tok = 380 if is_obj_mode else 560
    try:
        res = v4_common.vlm_inspect_image_bytes(vlm_url, pair_bytes, prompt, max_side=980, timeout=45, max_tokens=max_tok)
    except Exception:
        return {}
    out = _parse_calibrated_pose_dict(res, cur_meta, is_obj_mode)
    if not out:
        return {}
    v4_common.save_json_atomic(c_file, out)
    return out


def _prewarm_pose_calibrations_batch_vlm(
    pose_jobs: list[tuple[dict[str, Any], Path | None, Path | None, dict[str, Any] | None]],
    *,
    vlm_url: str,
    cache_dir: Path,
    batch_size: int = 12,
) -> None:
    """Phase 2 批量并排 VLM 精校预热：按 batch_size 组批调 /vlm_batch 并落盘 v44_pose_cal_c_{wsha}.json 缓存。"""
    pending_items: list[tuple[Path, dict[str, Any], bool, bytes, str]] = []
    seen_wsha: set[str] = set()
    for rec, png_p, src_img, _ in pose_jobs:
        if (not png_p) or (not png_p.is_file()) or (src_img is None) or (not src_img.is_file()):
            continue
        wf_bytes = png_p.read_bytes()
        wsha = hashlib.sha1(wf_bytes).hexdigest()[:16]
        if wsha in seen_wsha:
            continue
        is_obj_mode = str(rec.get("product_mode") or "") == "object"
        c_file = cache_dir / f"v44_pose_cal_c_{wsha}.json"
        if c_file.is_file():
            try:
                cached = json.loads(c_file.read_text(encoding="utf-8"))
                if isinstance(cached, dict) and "valid" in cached and (
                    (not cached.get("valid"))
                    or (bool(cached.get("style_vibe")) and (is_obj_mode or ("candid_micro_expr_cn" in cached)))
                ):
                    continue
            except Exception:
                pass
        cur_meta = {
            "product_mode": str(rec.get("product_mode") or "wearable"),
            "gender": str(rec.get("gender") or "female"),
            "age_group": str(rec.get("age_group") or "young_adult"),
            "shot_scale": str(rec.get("shot_scale") or "FULL_BODY"),
        }
        pair_bytes = _compose_pose_pair_jpeg(src_img, wf_bytes)
        if not pair_bytes:
            continue
        seen_wsha.add(wsha)
        prompt = _POSE_PAIR_CALIBRATE_PROMPT_OBJ if is_obj_mode else _POSE_PAIR_CALIBRATE_PROMPT_HUMAN
        pending_items.append((c_file, cur_meta, is_obj_mode, pair_bytes, prompt))

    if not pending_items:
        return
    bs = max(1, int(batch_size or 12))
    batches = [pending_items[i : i + bs] for i in range(0, len(pending_items), bs)]

    vlm_urls = _discover_fast_vision_urls(vlm_url) or [vlm_url]

    def _run_batch(indexed_batch: tuple[int, list[tuple[Path, dict[str, Any], bool, bytes, str]]]) -> None:
        b_idx, batch = indexed_batch
        target_vlm = vlm_urls[b_idx % len(vlm_urls)]
        vlm_in = [(pb, p_str) for _, _, _, pb, p_str in batch]
        res_list = v4_common.vlm_inspect_batch_image_bytes(target_vlm, vlm_in, max_side=980, timeout=120, max_tokens=560)
        for (c_file, cur_meta, is_obj_mode, _, _), res in zip(batch, res_list):
            out = _parse_calibrated_pose_dict(res, cur_meta, is_obj_mode)
            if out:
                v4_common.save_json_atomic(c_file, out)

    with ThreadPoolExecutor(max_workers=min(max(4, len(vlm_urls) * 2), len(batches))) as pool:
        list(pool.map(_run_batch, list(enumerate(batches))))


def _pose_dedup_vector(im: dict[str, Any]) -> np.ndarray:
    joints = im.get("joints") or {}
    if len(joints) >= 5:
        hip = joints.get("root") or joints.get("left_upLeg_joint") or joints.get("right_upLeg_joint")
        if hip:
            hx, hy = float(hip["x"]), float(hip["y"])
            scale = max(0.08, float(im.get("torso_len") or 0.25))
            keys = (
                "head_joint", "neck_1_joint",
                "left_shoulder_1_joint", "right_shoulder_1_joint",
                "left_forearm_joint", "right_forearm_joint",
                "left_hand_joint", "right_hand_joint",
                "left_upLeg_joint", "right_upLeg_joint",
                "left_leg_joint", "right_leg_joint",
                "left_foot_joint", "right_foot_joint",
            )
            vec = []
            for k in keys:
                j = joints.get(k)
                vec.extend([(float(j["x"]) - hx) / scale, (float(j["y"]) - hy) / scale] if j else [0.0, 0.0])
            return np.asarray(vec, dtype=np.float32)
    return np.asarray(im.get("spatial_vec") or [0.0] * 16, dtype=np.float32)


def _draw_dynamic_dryrun_pose(out_png: Path, title: str, is_object: bool) -> None:
    out_png.parent.mkdir(parents=True, exist_ok=True)
    im = Image.new("RGB", (768, 1024), (255, 255, 255))
    dr = ImageDraw.Draw(im)
    ink = (24, 24, 24)
    if is_object:
        dr.rectangle((240, 320, 528, 704), outline=ink, width=6)
        dr.line([(240, 320), (300, 260), (588, 260), (528, 320)], fill=ink, width=4)
        dr.line([(588, 260), (588, 644), (528, 704)], fill=ink, width=4)
    else:
        dr.ellipse((340, 140, 428, 232), outline=ink, width=5)
        dr.line([(384, 232), (384, 540)], fill=ink, width=6)
        dr.line([(290, 290), (478, 290)], fill=ink, width=6)
        dr.line([(290, 290), (260, 460)], fill=ink, width=5)
        dr.line([(478, 290), (508, 460)], fill=ink, width=5)
        dr.line([(345, 540), (320, 860)], fill=ink, width=6)
        dr.line([(423, 540), (450, 860)], fill=ink, width=6)
    _write_bytes_atomic(out_png, v4_common._encode_wireframe_jpeg(im, quality=95))


def _finalize_pose_meta_record(
    *,
    pose_id: str,
    cat_l3: str,
    product_mode: str,
    body_zone: str,
    slot: str,
    shot_scale: str,
    gender: str,
    age_group: str,
    has_back_pose: bool,
    scene_tags: list[str],
    style_kind: str,
    seed_key: str,
    wf_bytes: bytes | None,
    src_img: Path | None,
    im_obj: dict[str, Any] | None,
    vlm_url: str,
    cache_dir: Path,
    run_vlm: bool,
    dry_run: bool,
) -> dict[str, Any]:
    """统一执行离线像素几何校正 + 可选 VLM 并排语义精校，返回干净的 pose 元数据（含 _drop_pose）。"""
    is_obj = product_mode == "object"
    final_gender = "none" if is_obj else (gender if gender in ("male", "female") else "female")
    final_age_group = "all" if is_obj else (age_group if age_group in ("young_adult", "middle_aged", "youth") else "young_adult")
    final_shot_scale = shot_scale
    final_slot = slot
    has_back_flag = bool(has_back_pose)
    cal_short_pose = ""
    cal_action_desc = ""
    cal: dict[str, Any] = {}

    if (not dry_run) and wf_bytes:
        geo: dict[str, Any] = {}
        if not is_obj:
            geo = _analyze_pose_wireframe_geometry(wf_bytes)
            if not geo.get("has_head_oval", True):
                final_shot_scale = "MACRO_DETAIL"
                final_slot = "DETAIL_POV"
            if final_gender == "male" and geo.get("looks_female_hourglass"):
                final_gender = "female"
        if run_vlm and src_img is not None and src_img.is_file():
            cal = _calibrate_pose_record_vlm(
                src_img,
                wf_bytes,
                cur_meta={
                    "product_mode": product_mode,
                    "gender": final_gender,
                    "age_group": final_age_group,
                    "shot_scale": final_shot_scale,
                },
                vlm_url=vlm_url,
                cache_dir=cache_dir,
            )
            if cal:
                if not cal.get("valid", True):
                    return {"_drop_pose": True, "reason": cal.get("reject_reason") or "vlm_invalid"}
                if is_obj:
                    final_shot_scale = cal.get("shot_scale") or final_shot_scale
                    cal_short_pose = str(cal.get("short_pose") or "").strip()
                    cal_action_desc = str(cal.get("action_prompt_cn") or "").strip()
                    final_slot = "DETAIL_POV" if final_shot_scale in ("OBJ_HAND", "OBJ_MACRO") else final_slot
                else:
                    final_gender = cal.get("gender") or final_gender
                    final_age_group = cal.get("age_group") or final_age_group
                    if geo.get("has_head_oval", True):
                        final_shot_scale = cal.get("shot_scale") or final_shot_scale
                    else:
                        final_shot_scale = "MACRO_DETAIL"
                    has_back_flag = bool(cal.get("has_back_pose", has_back_flag))
                    cal_short_pose = str(cal.get("short_pose") or "").strip()
                    cal_action_desc = str(cal.get("action_prompt_cn") or "").strip()
                    final_slot = {
                        "FULL_BODY": "FULL_BODY",
                        "THREE_QUARTER": "THREE_QUARTER",
                        "SEATED_FULL": "DYNAMIC_SEATED",
                        "CHEST_HALF": "HALF_BODY",
                        "HEAD_CLOSEUP": "HALF_BODY",
                    }.get(final_shot_scale, "DETAIL_POV")
                    if final_gender == "male" and geo.get("looks_female_hourglass"):
                        final_gender = "female"

    is_fl_still = style_kind == "flatlay_still"
    joints_data = im_obj.get("joints") if isinstance(im_obj, dict) else None
    title, action_cn = _build_clean_pose_copy(
        product_mode=product_mode,
        body_zone=body_zone,
        shot_scale=final_shot_scale,
        gender=final_gender,
        age_group=final_age_group,
        short_pose=cal_short_pose,
        action_desc_cn=cal_action_desc,
        joints=joints_data,
        has_back_pose=has_back_flag,
        style_kind=style_kind,
    )
    req_seat = final_slot == "DYNAMIC_SEATED" or final_shot_scale == "SEATED_FULL"
    cam_pitch = _compute_image_camera_pitch(im_obj or {}, f"{title} {action_cn}")
    placement = _infer_pose_placement(product_mode, final_slot, final_shot_scale, requires_seating=req_seat)
    expr_cue, micro_cue = (
        ("", "")
        if is_obj
        else _build_pose_lively_cues(
            title=title,
            action_prompt_cn=action_cn,
            shot_scale=final_shot_scale,
            has_back_pose=has_back_flag,
            requires_seating=req_seat,
            camera_pitch=cam_pitch,
        )
    )
    sem = (
        {}
        if is_obj
        else _infer_pose_seeding_semantics(
            title=title,
            action_prompt_cn=action_cn,
            shot_scale=final_shot_scale,
            has_back_pose=has_back_flag,
            requires_seating=req_seat,
            seed_key=seed_key,
            cal=cal,
        )
    )
    pose_tags = _clean_v5_scene_tags(scene_tags or [], is_flatlay=is_fl_still)
    meta: dict[str, Any] = {
        "id": pose_id,
        "title": title,
        "cat_l3": cat_l3,
        "product_mode": product_mode,
        "placement": placement,
        "body_zone": body_zone,
        "slot": final_slot,
        "shot_scale": final_shot_scale,
        "gender": final_gender,
        "age_group": final_age_group,
        "has_back_pose": has_back_flag,
        "camera_pitch": cam_pitch,
        "scene_tags": pose_tags,
        "action_prompt_cn": action_cn,
    }
    pcat_tmp, _, _, _, _ = _classify_v7_pose_category_and_dir(meta, cat_l3)
    meta["pose_category"] = pcat_tmp
    is_ind_hint = bool(im_obj.get("is_indoor")) if isinstance(im_obj, dict) else False
    meta["style_vibe"] = infer_style_vibe(
        {"style_vibe": cal.get("style_vibe"), **meta},
        is_indoor=is_ind_hint,
        cat_l3=cat_l3,
    )
    meta["camera_height_mode"] = infer_camera_height_mode(
        {"camera_height_mode": cal.get("camera_height_mode"), **meta},
        shot_scale=final_shot_scale,
        camera_pitch=cam_pitch,
        placement=placement,
    )
    meta["contact_physics_cn"] = infer_contact_physics_cn(
        {"contact_physics_cn": cal.get("contact_physics_cn"), **meta},
        product_mode=product_mode,
        pose_category=pcat_tmp,
        placement=placement,
        shot_scale=final_shot_scale,
        requires_seating=req_seat,
    )
    meta["scale_anchor_cn"] = infer_scale_anchor_cn(
        {"scale_anchor_cn": cal.get("scale_anchor_cn"), **meta},
        product_mode=product_mode,
        pose_category=pcat_tmp,
        cat_l3=cat_l3,
        shot_scale=final_shot_scale,
    )
    meta.update(
        measure_pose_composition(
            meta,
            wf_bytes,
            product_mode=product_mode,
            shot_scale=final_shot_scale,
        )
    )
    if not is_obj:
        final_expr_cue = str(sem.get("expression_cue") or expr_cue or "").strip()
        if final_expr_cue:
            meta["expression_cue"] = final_expr_cue
        if micro_cue:
            meta["micro_action_cue"] = micro_cue
        for k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture", "prop_tag", "prop_generic_desc", "accessory_desc_cn"):
            if str(sem.get(k) or "").strip():
                meta[k] = str(sem[k]).strip()
        if isinstance(sem.get("accessory_tags"), list):
            meta["accessory_tags"] = [str(x).strip() for x in sem["accessory_tags"] if str(x).strip()]
        if meta.get("accessory_tags") or (str(meta.get("prop_tag") or "none") != "none"):
            meta["has_prop"] = True
        meta["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(
            {"candid_micro_expr_cn": cal.get("candid_micro_expr_cn"), **meta},
            gaze_mode=str(meta.get("gaze_mode") or ""),
            expression_vibe=str(meta.get("expression_vibe") or ""),
            shot_scale=final_shot_scale,
            has_back_pose=has_back_flag,
            seed_key=seed_key,
        )
    return meta


def _fast_move_pose_file(src: Path, dst: Path, *, copy_if_outside: Path | None = None) -> None:
    """同卷原子 os.replace 移动（零拷贝），仅跨卷或外部只读源文件才安全回退。"""
    dst.parent.mkdir(parents=True, exist_ok=True)
    if copy_if_outside is not None:
        try:
            in_scope = src.resolve().is_relative_to(copy_if_outside.resolve())
        except Exception:
            in_scope = False
        if not in_scope:
            shutil.copy2(src, dst)
            return
    try:
        os.replace(src, dst)
    except OSError:
        shutil.move(str(src), str(dst))


def _reindex_pose_singles_pack(
    *,
    pack_dir: Path,
    combined: list[dict[str, Any]],
    cat_map: dict[str, tuple[int, str, str]],
    cache_dir: Path | None = None,
    record_deferred_manifest: bool = False,
    mirror_raw: bool = False,
    merged_pose_dir: Path | None = None,
) -> list[dict[str, Any]]:
    """重排动作线稿文件名与连续 pose-001.. 序号（中文版按人物动作/静物动作直铺去类目），并可选写入延迟 VLM 清单。"""
    p_info = _pack_paths(pack_dir)
    is_zh = bool(p_info["is_zh"])
    pose_dir = p_info["pose_dir"]
    existing_id_map = _build_sidecar_id_to_png_map(pose_dir)

    kept_flagged: list[dict[str, Any]] = []
    new_flagged: list[dict[str, Any]] = []
    for raw_x in combined:
        x_copy = dict(raw_x)
        if x_copy.pop("_keep_existing_order", False):
            kept_flagged.append(x_copy)
        else:
            new_flagged.append(x_copy)

    if is_zh and kept_flagged:
        _ensure_v7_standard_dirs(pack_dir)
        new_sorted = sorted(
            new_flagged,
            key=lambda x: (
                1 if str(x.get("product_mode") or "").lower() == "object" or str(x.get("body_zone") or "").lower() == "object" else 0,
                *_extract_cat_sort_meta(x, cat_map)[:3],
            ),
        )
        sub_seq_counter: Counter[str] = Counter()
        max_pose_id_num = 0
        for kx in kept_flagged:
            m_pid = re.match(r"^pose-(\d+)$", str(kx.get("id") or ""))
            if m_pid:
                max_pose_id_num = max(max_pose_id_num, int(m_pid.group(1)))
            kfp = str(kx.get("file_path") or "").replace("\\", "/")
            k_pcat, _, _, _, _ = _classify_v7_pose_category_and_dir(kx, prefer_existing_path=True)
            k_sub, k_pref = v73_pose_bucket_and_prefix(k_pcat, str(kx.get("product_mode") or ""))
            m_num = re.search(rf"{re.escape(k_pref)}(\d+)\.", kfp)
            if m_num:
                sub_seq_counter[k_sub] = max(sub_seq_counter[k_sub], int(m_num.group(1)))
            else:
                m_any = re.search(r"(\d+)\.[A-Za-z0-9]+$", kfp)
                if m_any:
                    sub_seq_counter[k_sub] = max(sub_seq_counter[k_sub], int(m_any.group(1)))

        reindexed: list[dict[str, Any]] = []
        deferred_entries: dict[str, Any] = {}
        next_pose_id_num = max_pose_id_num

        # 1) 保留既有存量（原 id、顺序与文件位置 100% 不动）
        for kx in kept_flagged:
            kx.pop("_src_png_path", None)
            kx.pop("_orig_src_path", None)
            kx.pop("_orig_joints", None)
            reindexed.append(kx)

        # 2) 新增批次按 v7.3 极简双桶（人物/静物）同卷零拷贝顺延追加
        stage_dir = pose_dir / ".stage_pose"
        stage_dir.mkdir(parents=True, exist_ok=True)
        try:
            staged_new: list[tuple[dict[str, Any], Path | None, Path | None, str, str, str, str, str, str, bool, str, Any]] = []
            for item in new_sorted:
                raw_c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
                _, _, cat_dir_name = cat_map.get(raw_c3, (99, _cat_fs_name(raw_c3), _cat_fs_name(raw_c3)))
                pose_cat, strict_cat_only, _, _, eff_cat_l3 = _classify_v7_pose_category_and_dir(item, raw_c3)
                sub_dir_rel, pref_tok = v73_pose_bucket_and_prefix(pose_cat, str(item.get("product_mode") or ""))
                sub_seq_counter[sub_dir_rel] += 1
                new_seq = sub_seq_counter[sub_dir_rel]
                new_stem = f"{pref_tok}{new_seq}"
                raw_src_str = str(item.pop("_src_png_path", "") or "").strip()
                orig_src_path = str(item.pop("_orig_src_path", "") or "").strip()
                orig_joints = item.pop("_orig_joints", None)
                old_png = Path(raw_src_str) if raw_src_str and Path(raw_src_str).is_file() else _resolve_pack_item_png(pack_dir, item, existing_id_map)
                src_ext = old_png.suffix.lower() if (old_png and old_png.is_file() and old_png.suffix.lower() in _PACK_IMAGE_EXTS) else ".jpg"
                new_rel_p = f"{p_info['pose_rel_prefix']}/{sub_dir_rel}/{new_stem}{src_ext}"
                rel_old = str(old_png.relative_to(pack_dir)).replace("\\", "/") if (old_png and old_png.is_file() and old_png.is_relative_to(pack_dir)) else ""

                staged_png: Path | None = None
                staged_merged: Path | None = None
                merged_ext = ""
                if old_png and old_png.is_file() and rel_old != new_rel_p:
                    staged_png = stage_dir / f"{sub_dir_rel}_{new_stem}{src_ext}"
                    _fast_move_pose_file(old_png, staged_png, copy_if_outside=pack_dir)
                    old_png.with_suffix(".json").unlink(missing_ok=True)
                    if mirror_raw and merged_pose_dir is not None:
                        old_stem = old_png.stem
                        m_dir = merged_pose_dir / cat_dir_name
                        if m_dir.is_dir():
                            for ext_cand in IMAGE_EXTS:
                                mp = m_dir / f"{old_stem}{ext_cand}"
                                if mp.is_file():
                                    merged_ext = ext_cand
                                    staged_merged = stage_dir / f"merged_{new_stem}{ext_cand}"
                                    _fast_move_pose_file(mp, staged_merged, copy_if_outside=merged_pose_dir)
                                    break
                staged_new.append((item, staged_png, staged_merged, sub_dir_rel, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints))

            for item, staged_png, staged_merged, sub_dir_rel, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints in staged_new:
                target_png = pose_dir / sub_dir_rel / f"{new_stem}{src_ext}"
                if staged_png and staged_png.is_file():
                    _fast_move_pose_file(staged_png, target_png)
                if mirror_raw and merged_pose_dir is not None and staged_merged and staged_merged.is_file():
                    m_target = merged_pose_dir / sub_dir_rel / f"{new_stem}{merged_ext}"
                    _fast_move_pose_file(staged_merged, m_target)

                pm = str(item.get("product_mode") or "wearable").strip().lower()
                bz = str(item.get("body_zone") or ("object" if pm == "object" else "upper_body")).strip().lower()
                sc = str(item.get("shot_scale") or ("OBJ_HERO" if pm == "object" else "FULL_BODY")).strip().upper()
                sl = str(item.get("slot") or ("DETAIL_POV" if pm == "object" else "FULL_BODY")).strip().upper()
                gd = str(item.get("gender") or ("none" if pm == "object" else "female")).strip().lower()
                ag = str(item.get("age_group") or ("all" if pm == "object" else "young_adult")).strip().lower()
                req_seat = bool(item.get("requires_seating")) or sl == "DYNAMIC_SEATED" or sc == "SEATED_FULL"
                placement = str(item.get("placement") or "").strip().lower()
                if placement not in _VALID_PLACEMENTS:
                    placement = _infer_pose_placement(pm, sl, sc, requires_seating=req_seat)
                if pose_cat == "floor_layout":
                    placement = "floor_stand"
                tags = _clean_v5_scene_tags(item.get("scene_tags") or [], is_flatlay=(placement in ("flatlay", "floor_stand")))

                title = str(item.get("title") or "").strip()
                action_cn = str(item.get("action_prompt_cn") or "").strip()
                if (not title) or (not action_cn) or _is_generic_pose_text(action_cn):
                    ct, cd = _build_clean_pose_copy(
                        product_mode=pm,
                        body_zone=bz,
                        shot_scale=sc,
                        gender=gd,
                        age_group=ag,
                        has_back_pose=bool(item.get("has_back_pose")),
                        style_kind=("flatlay_still" if placement == "flatlay" else ""),
                    )
                    title = title or ct
                    if (not action_cn) or _is_generic_pose_text(action_cn):
                        action_cn = cd

                next_pose_id_num += 1
                pid_str = f"pose-{next_pose_id_num:03d}"
                raw_c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
                clean_item: dict[str, Any] = {
                    "id": pid_str,
                    "asset_uid": f"pose:{pid_str}",
                    "title": title,
                    "cat_l3": eff_cat_l3,
                    "pose_category": pose_cat,
                    "strict_cat_only": strict_cat_only,
                    "product_mode": pm,
                    "placement": placement,
                    "body_zone": bz,
                    "slot": sl,
                    "shot_scale": sc,
                    "gender": gd,
                    "age_group": ag,
                    "has_back_pose": bool(item.get("has_back_pose")),
                    "requires_seating": req_seat,
                    "camera_pitch": str(item.get("camera_pitch") or _compute_image_camera_pitch({}, f"{title} {action_cn}")).strip(),
                    "scene_tags": tags,
                    "action_prompt_cn": action_cn,
                    "file_path": f"{p_info['pose_rel_prefix']}/{sub_dir_rel}/{new_stem}{src_ext}",
                    "asset_status": str(item.get("asset_status") or "active"),
                }
                if not strict_cat_only and eff_cat_l3 == UNIVERSAL_SHAPE_BUCKET_DIR:
                    clean_item["is_shape_archetype"] = True
                    if str(item.get("shape_archetype") or "").strip():
                        clean_item["shape_archetype"] = str(item["shape_archetype"]).strip().lower()
                clean_item["pose_pool"] = _infer_v6_pose_pool_tag({**item, **clean_item, "cate3": raw_c3})
                clean_item["style_vibe"] = infer_style_vibe(item, cat_l3=raw_c3)
                clean_item["camera_height_mode"] = infer_camera_height_mode(
                    item,
                    shot_scale=sc,
                    camera_pitch=clean_item["camera_pitch"],
                    placement=placement,
                )
                clean_item["contact_physics_cn"] = infer_contact_physics_cn(
                    item,
                    product_mode=pm,
                    pose_category=pose_cat,
                    placement=placement,
                    shot_scale=sc,
                    requires_seating=req_seat,
                )
                clean_item["scale_anchor_cn"] = infer_scale_anchor_cn(
                    item,
                    product_mode=pm,
                    pose_category=pose_cat,
                    cat_l3=raw_c3,
                    shot_scale=sc,
                    shape_archetype=str(clean_item.get("shape_archetype") or ""),
                )
                clean_item.update(
                    measure_pose_composition(
                        {**item, **clean_item},
                        target_png if target_png.is_file() else None,
                        product_mode=pm,
                        shot_scale=sc,
                    )
                )
                if pm != "object":
                    if str(item.get("expression_cue") or "").strip():
                        clean_item["expression_cue"] = str(item["expression_cue"]).strip()
                    if str(item.get("micro_action_cue") or "").strip():
                        clean_item["micro_action_cue"] = str(item["micro_action_cue"]).strip()
                    for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture"):
                        raw_sem = str(item.get(sem_k) or "").strip()
                        if not raw_sem:
                            continue
                        if sem_k == "pose_family":
                            raw_sem = _POSE_FAMILY_ALIAS.get(raw_sem.lower(), raw_sem.lower())
                            if (not req_seat) and sc != "SEATED_FULL" and raw_sem == "seated_chill":
                                raw_sem = "stand_casual"
                        elif sem_k == "gaze_mode":
                            raw_sem = _GAZE_MODE_ALIAS.get(raw_sem.lower(), raw_sem.lower())
                        elif sem_k == "expression_vibe":
                            raw_sem = _EXPR_VIBE_ALIAS.get(raw_sem, _EXPR_VIBE_ALIAS.get(raw_sem.lower(), raw_sem.lower()))
                        clean_item[sem_k] = raw_sem
                    acc_norm_item = normalize_pose_accessories(
                        item.get("prop_tag"),
                        item.get("prop_generic_desc"),
                        item.get("accessory_tags"),
                        item.get("accessory_desc_cn"),
                        style_vibe=str(clean_item.get("style_vibe") or ""),
                        pose_family=str(clean_item.get("pose_family") or ""),
                        shot_scale=sc,
                        has_back_pose=bool(clean_item.get("has_back_pose")),
                        seed_key=f"{raw_c3}:{new_stem}",
                        allow_offline_fallback=False,
                    )
                    clean_item["prop_tag"] = acc_norm_item["prop_tag"]
                    if acc_norm_item["prop_generic_desc"]:
                        clean_item["prop_generic_desc"] = acc_norm_item["prop_generic_desc"]
                    clean_item["accessory_tags"] = acc_norm_item["accessory_tags"]
                    if acc_norm_item["accessory_desc_cn"]:
                        clean_item["accessory_desc_cn"] = acc_norm_item["accessory_desc_cn"]
                    if acc_norm_item["accessory_tags"] or acc_norm_item["prop_tag"] != "none":
                        clean_item["has_prop"] = True
                    clean_item["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(
                        {**item, **clean_item},
                        gaze_mode=str(clean_item.get("gaze_mode") or ""),
                        expression_vibe=str(clean_item.get("expression_vibe") or ""),
                        shot_scale=sc,
                        has_back_pose=bool(clean_item.get("has_back_pose")),
                        seed_key=f"{raw_c3}:{new_stem}",
                    )

                reindexed.append(clean_item)
                if record_deferred_manifest and orig_src_path and target_png.is_file():
                    rel_pack = clean_item["file_path"]
                    wsha = hashlib.sha1(target_png.read_bytes()).hexdigest()[:16]
                    rec_entry = {
                        "src_img": orig_src_path,
                        "wsha": wsha,
                        "cat_l3": raw_c3,
                        "product_mode": pm,
                        "body_zone": bz,
                        "style_kind": ("flatlay_still" if placement == "flatlay" else ""),
                        "joints": orig_joints,
                    }
                    deferred_entries[rel_pack] = rec_entry
                    deferred_entries[f"sha:{wsha}"] = rec_entry
        finally:
            shutil.rmtree(stage_dir, ignore_errors=True)

        if pose_dir.is_dir():
            for junk in list(pose_dir.rglob("*.json")) + list(pose_dir.rglob("*.txt")):
                if junk.is_file() and not junk.name.startswith("._"):
                    junk.unlink(missing_ok=True)
        _prune_nonstandard_v7_dirs(pack_dir)
        v4_common.save_json_atomic(p_info["pose_index"], reindexed)
        if p_info["pose_index_legacy"].is_file() and p_info["pose_index_legacy"] != p_info["pose_index"]:
            p_info["pose_index_legacy"].unlink(missing_ok=True)
        if record_deferred_manifest and cache_dir is not None and deferred_entries:
            _update_deferred_vlm_manifest(cache_dir, "poses", deferred_entries)
        return reindexed

    if is_zh:
        _ensure_v7_standard_dirs(pack_dir)

    combined_sorted = sorted(
        kept_flagged + new_flagged,
        key=lambda x: (
            1 if str(x.get("product_mode") or "").lower() == "object" or str(x.get("body_zone") or "").lower() == "object" else 0,
            *_extract_cat_sort_meta(x, cat_map)[:3],
        ),
    )

    reindexed: list[dict[str, Any]] = []
    deferred_entries: dict[str, Any] = {}
    cat_new_seq: Counter[str] = Counter()
    zh_usage_seq: Counter[str] = Counter()
    stage_dir_full = pose_dir / ".stage_pose"
    stage_dir_full.mkdir(parents=True, exist_ok=True)
    try:
        staged_files: list[tuple[dict[str, Any], Path | None, Path | None, str, str, str, str, str, str, bool, str, Any]] = []
        for item in combined_sorted:
            c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
            _, _, cat_dir_name = cat_map.get(c3, (99, _cat_fs_name(c3), _cat_fs_name(c3)))
            if is_zh:
                pose_cat, strict_cat_only, _, _, eff_cat_l3 = _classify_v7_pose_category_and_dir(item, c3)
                sub_dir_name, pref_tok = v73_pose_bucket_and_prefix(pose_cat, str(item.get("product_mode") or ""))
                zh_usage_seq[sub_dir_name] += 1
                new_seq = zh_usage_seq[sub_dir_name]
                new_stem = f"{pref_tok}{new_seq}"
            else:
                pose_cat, strict_cat_only, _, _, _ = _classify_v7_pose_category_and_dir(item, c3)
                eff_cat_l3 = c3
                sub_dir_name = cat_dir_name
                cat_new_seq[cat_dir_name] += 1
                new_seq = cat_new_seq[cat_dir_name]
                new_stem = f"{cat_dir_name}_{new_seq:04d}"
            raw_src_str = str(item.pop("_src_png_path", "") or "").strip()
            orig_src_path = str(item.pop("_orig_src_path", "") or "").strip()
            orig_joints = item.pop("_orig_joints", None)
            old_png = Path(raw_src_str) if raw_src_str and Path(raw_src_str).is_file() else _resolve_pack_item_png(pack_dir, item, existing_id_map)
            src_ext = old_png.suffix.lower() if (old_png and old_png.is_file() and old_png.suffix.lower() in _PACK_IMAGE_EXTS) else ".jpg"
            new_rel_p = f"{p_info['pose_rel_prefix']}/{sub_dir_name}/{new_stem}{src_ext}"
            rel_old = str(old_png.relative_to(pack_dir)).replace("\\", "/") if (old_png and old_png.is_file() and old_png.is_relative_to(pack_dir)) else ""

            staged_png: Path | None = None
            staged_merged: Path | None = None
            merged_ext = ""
            if old_png and old_png.is_file() and rel_old != new_rel_p:
                staged_png = stage_dir_full / f"{sub_dir_name}_{new_stem}{src_ext}"
                _fast_move_pose_file(old_png, staged_png, copy_if_outside=pack_dir)
                old_png.with_suffix(".json").unlink(missing_ok=True)
                if mirror_raw and merged_pose_dir is not None:
                    old_stem = old_png.stem
                    m_dir = merged_pose_dir / cat_dir_name
                    if m_dir.is_dir():
                        for ext_cand in IMAGE_EXTS:
                            mp = m_dir / f"{old_stem}{ext_cand}"
                            if mp.is_file():
                                merged_ext = ext_cand
                                staged_merged = stage_dir_full / f"merged_{new_stem}{ext_cand}"
                                _fast_move_pose_file(mp, staged_merged, copy_if_outside=merged_pose_dir)
                                break
            staged_files.append((item, staged_png, staged_merged, sub_dir_name, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints))

        for g_idx, (item, staged_png, staged_merged, sub_dir_name, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints) in enumerate(staged_files, 1):
            target_png = pose_dir / sub_dir_name / f"{new_stem}{src_ext}"
            if staged_png and staged_png.is_file():
                _fast_move_pose_file(staged_png, target_png)
            if mirror_raw and merged_pose_dir is not None and staged_merged and staged_merged.is_file():
                m_target = merged_pose_dir / sub_dir_name / f"{new_stem}{merged_ext}"
                _fast_move_pose_file(staged_merged, m_target)

            pm = str(item.get("product_mode") or "wearable").strip().lower()
            bz = str(item.get("body_zone") or ("object" if pm == "object" else "upper_body")).strip().lower()
            sc = str(item.get("shot_scale") or ("OBJ_HERO" if pm == "object" else "FULL_BODY")).strip().upper()
            sl = str(item.get("slot") or ("DETAIL_POV" if pm == "object" else "FULL_BODY")).strip().upper()
            gd = str(item.get("gender") or ("none" if pm == "object" else "female")).strip().lower()
            ag = str(item.get("age_group") or ("all" if pm == "object" else "young_adult")).strip().lower()
            req_seat = bool(item.get("requires_seating")) or sl == "DYNAMIC_SEATED" or sc == "SEATED_FULL"
            placement = str(item.get("placement") or "").strip().lower()
            if placement not in _VALID_PLACEMENTS:
                placement = _infer_pose_placement(pm, sl, sc, requires_seating=req_seat)
            if pose_cat == "floor_layout":
                placement = "floor_stand"
            tags = _clean_v5_scene_tags(item.get("scene_tags") or [], is_flatlay=(placement in ("flatlay", "floor_stand")))

            title = str(item.get("title") or "").strip()
            action_cn = str(item.get("action_prompt_cn") or "").strip()
            if (not title) or (not action_cn) or _is_generic_pose_text(action_cn):
                ct, cd = _build_clean_pose_copy(
                    product_mode=pm,
                    body_zone=bz,
                    shot_scale=sc,
                    gender=gd,
                    age_group=ag,
                    has_back_pose=bool(item.get("has_back_pose")),
                    style_kind=("flatlay_still" if placement == "flatlay" else ""),
                )
                title = title or ct
                if (not action_cn) or _is_generic_pose_text(action_cn):
                    action_cn = cd

            pid_str = f"pose-{g_idx:03d}"
            raw_c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
            clean_item: dict[str, Any] = {
                "id": pid_str,
                "asset_uid": f"pose:{pid_str}",
                "title": title,
                "cat_l3": eff_cat_l3,
                "pose_category": pose_cat,
                "strict_cat_only": strict_cat_only,
                "product_mode": pm,
                "placement": placement,
                "body_zone": bz,
                "slot": sl,
                "shot_scale": sc,
                "gender": gd,
                "age_group": ag,
                "has_back_pose": bool(item.get("has_back_pose")),
                "requires_seating": req_seat,
                "camera_pitch": str(item.get("camera_pitch") or _compute_image_camera_pitch({}, f"{title} {action_cn}")).strip(),
                "scene_tags": tags,
                "action_prompt_cn": action_cn,
                "file_path": f"{p_info['pose_rel_prefix']}/{sub_dir_name}/{new_stem}{src_ext}",
                "asset_status": str(item.get("asset_status") or "active"),
            }
            if not strict_cat_only and eff_cat_l3 == UNIVERSAL_SHAPE_BUCKET_DIR:
                clean_item["is_shape_archetype"] = True
                if str(item.get("shape_archetype") or "").strip():
                    clean_item["shape_archetype"] = str(item["shape_archetype"]).strip().lower()
            clean_item["pose_pool"] = _infer_v6_pose_pool_tag({**item, **clean_item, "cate3": raw_c3})
            clean_item["style_vibe"] = infer_style_vibe(item, cat_l3=raw_c3)
            clean_item["camera_height_mode"] = infer_camera_height_mode(
                item,
                shot_scale=sc,
                camera_pitch=clean_item["camera_pitch"],
                placement=placement,
            )
            clean_item["contact_physics_cn"] = infer_contact_physics_cn(
                item,
                product_mode=pm,
                pose_category=pose_cat,
                placement=placement,
                shot_scale=sc,
                requires_seating=req_seat,
            )
            clean_item["scale_anchor_cn"] = infer_scale_anchor_cn(
                item,
                product_mode=pm,
                pose_category=pose_cat,
                cat_l3=raw_c3,
                shot_scale=sc,
                shape_archetype=str(clean_item.get("shape_archetype") or ""),
            )
            clean_item.update(
                measure_pose_composition(
                    {**item, **clean_item},
                    target_png if target_png.is_file() else None,
                    product_mode=pm,
                    shot_scale=sc,
                )
            )
            if pm != "object":
                if str(item.get("expression_cue") or "").strip():
                    clean_item["expression_cue"] = str(item["expression_cue"]).strip()
                if str(item.get("micro_action_cue") or "").strip():
                    clean_item["micro_action_cue"] = str(item["micro_action_cue"]).strip()
                for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture"):
                    raw_sem = str(item.get(sem_k) or "").strip()
                    if not raw_sem:
                        continue
                    if sem_k == "pose_family":
                        raw_sem = _POSE_FAMILY_ALIAS.get(raw_sem.lower(), raw_sem.lower())
                        if (not req_seat) and sc != "SEATED_FULL" and raw_sem == "seated_chill":
                            raw_sem = "stand_casual"
                    elif sem_k == "gaze_mode":
                        raw_sem = _GAZE_MODE_ALIAS.get(raw_sem.lower(), raw_sem.lower())
                    elif sem_k == "expression_vibe":
                        raw_sem = _EXPR_VIBE_ALIAS.get(raw_sem, _EXPR_VIBE_ALIAS.get(raw_sem.lower(), raw_sem.lower()))
                    clean_item[sem_k] = raw_sem
                acc_norm_item = normalize_pose_accessories(
                    item.get("prop_tag"),
                    item.get("prop_generic_desc"),
                    item.get("accessory_tags"),
                    item.get("accessory_desc_cn"),
                    style_vibe=str(clean_item.get("style_vibe") or ""),
                    pose_family=str(clean_item.get("pose_family") or ""),
                    shot_scale=sc,
                    has_back_pose=bool(clean_item.get("has_back_pose")),
                    seed_key=f"{raw_c3}:{new_stem}",
                    allow_offline_fallback=False,
                )
                clean_item["prop_tag"] = acc_norm_item["prop_tag"]
                if acc_norm_item["prop_generic_desc"]:
                    clean_item["prop_generic_desc"] = acc_norm_item["prop_generic_desc"]
                clean_item["accessory_tags"] = acc_norm_item["accessory_tags"]
                if acc_norm_item["accessory_desc_cn"]:
                    clean_item["accessory_desc_cn"] = acc_norm_item["accessory_desc_cn"]
                if acc_norm_item["accessory_tags"] or acc_norm_item["prop_tag"] != "none":
                    clean_item["has_prop"] = True
                clean_item["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(
                    {**item, **clean_item},
                    gaze_mode=str(clean_item.get("gaze_mode") or ""),
                    expression_vibe=str(clean_item.get("expression_vibe") or ""),
                    shot_scale=sc,
                    has_back_pose=bool(clean_item.get("has_back_pose")),
                    seed_key=f"{raw_c3}:{new_stem}",
                )

            if not is_zh:
                v4_common.save_json_atomic(target_png.with_suffix(".json"), clean_item)
            reindexed.append(clean_item)

            if record_deferred_manifest and orig_src_path and target_png.is_file():
                rel_pack = clean_item["file_path"]
                wsha = hashlib.sha1(target_png.read_bytes()).hexdigest()[:16]
                rec_entry = {
                    "src_img": orig_src_path,
                    "wsha": wsha,
                    "cat_l3": raw_c3,
                    "product_mode": pm,
                    "body_zone": bz,
                    "style_kind": ("flatlay_still" if placement == "flatlay" else ""),
                    "joints": orig_joints,
                }
                deferred_entries[rel_pack] = rec_entry
                deferred_entries[f"sha:{wsha}"] = rec_entry
    finally:
        shutil.rmtree(stage_dir_full, ignore_errors=True)

    if is_zh and pose_dir.is_dir():
        for junk in list(pose_dir.rglob("*.json")) + list(pose_dir.rglob("*.txt")):
            if junk.is_file() and not junk.name.startswith("._"):
                junk.unlink(missing_ok=True)
        _prune_nonstandard_v7_dirs(pack_dir)
    v4_common.save_json_atomic(p_info["pose_index"], reindexed)
    if is_zh and p_info["pose_index_legacy"].is_file() and p_info["pose_index_legacy"] != p_info["pose_index"]:
        p_info["pose_index_legacy"].unlink(missing_ok=True)
    if record_deferred_manifest and cache_dir is not None and deferred_entries:
        _update_deferred_vlm_manifest(cache_dir, "poses", deferred_entries)
    return reindexed


def distill_dynamic_poses(
    posts: list[dict[str, Any]],
    out_dir: Path,
    h3_url: str = "http://127.0.0.1:6006",
    vlm_bridge_url: str = "http://127.0.0.1:16008",
    max_poses: int = 0,
    dedup_threshold: float = 0.0,
    concurrency: int = 8,
    dry_run: bool = False,
    task_logger: AsyncTaskLogger | None = None,
    all_categories: list[str] | None = None,
    incremental_cats: list[str] | None = None,
    co_edit_url: str = "",
    h3_concurrency: int = 7,
    co_concurrency: int = 50,
    repair_broken: bool = False,
    defer_vlm: bool = False,
    dashed_thirds: bool = False,
    allow_all_valid: bool = False,
) -> list[dict[str, Any]]:
    """
    从实拍原图 1:1 提炼动作与静物构图线稿：
    - 默认不去重、不做文字过滤，每张合格实拍图洗出 1 张线稿（--max-poses 0 不限）；
    - dedup_threshold > 0 时开启姿态向量去重；
    - 未检测到人体的单图自动洗为 POSE-OBJ 静物几何构图稿。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    pose_dir = p_info["pose_dir"]
    pose_dir.mkdir(parents=True, exist_ok=True)
    mirror_raw = os.environ.get("DISTILL_MIRROR_RAW_SOURCES", "").strip() == "1"
    merged_pose_dir = out_dir / MERGED_SOURCES_DIR_NAME / "pose_singles"
    if mirror_raw:
        merged_pose_dir.mkdir(parents=True, exist_ok=True)
    cat_map = _build_category_order_map(posts, all_categories=all_categories)

    prev_poses: list[dict[str, Any]] = []
    append_only = is_zh and os.environ.get("DISTILL_APPEND_ONLY", "").strip() == "1"
    if incremental_cats or append_only:
        idx_file = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
        if idx_file.is_file():
            try:
                old_list = json.loads(idx_file.read_text(encoding="utf-8"))
                for x in old_list:
                    if not isinstance(x, dict):
                        continue
                    c3_x = str(x.get("cat_l3") or x.get("cate3") or "")
                    if append_only or (not incremental_cats) or not _match_category_filter(c3_x, _cat_fs_name(c3_x), incremental_cats):
                        x_keep = dict(x)
                        x_keep["_keep_existing_order"] = True
                        prev_poses.append(x_keep)
            except Exception:
                prev_poses = []
        if incremental_cats:
            for c3, (_, cfs, cdir) in cat_map.items():
                if _match_category_filter(c3, cfs, incremental_cats):
                    if not repair_broken and not append_only:
                        if is_zh:
                            _clean_dir_contents(pose_dir / "手部特写" / cfs)
                            _clean_dir_contents(pose_dir / "静物构图" / cfs)
                            _clean_dir_contents(pose_dir / "地面构图" / cfs)
                        else:
                            _clean_dir_contents(pose_dir / cdir)
                    if mirror_raw and merged_pose_dir.is_dir() and not append_only:
                        _clean_dir_contents(merged_pose_dir / cdir)
                    if not append_only:
                        _clean_legacy_numbered_dirs(pose_dir, cfs)
    else:
        if not repair_broken:
            _clean_dir_contents(pose_dir)
        if mirror_raw and merged_pose_dir.is_dir():
            _clean_dir_contents(merged_pose_dir)

    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    edit_pool = _build_dual_edit_pool(h3_url, co_edit_url, h3_concurrency, co_concurrency, dry_run)
    h3_engine = _probe_h3_engine(",".join(edit_pool.h3_urls) or h3_url) if (not dry_run and (edit_pool.h3_urls or h3_url)) else ""
    fast_vision_only = (h3_engine == "fast_vision_pro6000") and not edit_pool.co_url

    # 先按三级类目收集动作/构图候选单图：
    # - 常规模式下 Apple Vision 未检出骨骼的穿戴图交给 VLM 二次预筛；
    # - defer_vlm 模式下不调用远程 /vlm，仅命中本地已有预筛缓存，未命中时按类目部位快速保留脚部/手部特写，避免阻塞生图。
    vlm_online = (not dry_run) and (not defer_vlm) and _check_http_health(vlm_bridge_url, timeout=2.0)
    zero_vision_pairs: list[tuple[dict[str, Any], dict[str, Any]]] = []
    obj_candidates: list[dict[str, Any]] = []
    by_cat_raw: dict[str, list[tuple[float, dict[str, Any], dict[str, Any]]]] = defaultdict(list)

    if allow_all_valid:
        dedup_threshold = 0.0
    for post in posts:
        for im in post["images"]:
            if (not allow_all_valid) and bool(im.get("_skip_pose")):
                continue
            sk = str(im.get("style_kind") or "")
            is_human = (
                sk in ("human_body", "human_closeup")
                or bool(im.get("has_pose"))
                or int(im.get("face_count") or 0) > 0
                or len(im.get("joints") or {}) >= 5
            )
            if allow_all_valid:
                m_txt = int(im.get("meaningful_text_count") or 0)
                p_area_v = float(im.get("person_area_ratio") or 0.0)
                fg_area_v = float(im.get("fg_area_ratio") or 0.0)
                if m_txt >= 10 or ((not is_human) and m_txt >= 6 and p_area_v <= 0.08):
                    continue
                if (not is_human) and max(p_area_v, fg_area_v) > 0.90:
                    continue
            if sk == "flatlay_still":
                im["_force_flatlay"] = True
                if str(im.get("shot_scale") or "") not in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_HAND", "OBJ_MACRO"):
                    im["shot_scale"] = "OBJ_HERO" if int(im.get("index") or 1) == 1 else "OBJ_SIDE45"
                im["slot"] = "DETAIL_POV"
                fscore = float(im.get("sharpness") or 0.0) * 0.01 + 20.0
                by_cat_raw[post["cate3"]].append((fscore, post, im))
                continue
            if sk == "human_closeup":
                im["_force_human"] = True
                if post["body_zone"] == "footwear":
                    im["shot_scale"] = "LOW_ANGLE_SHOE"
                elif post["body_zone"] == "handwear":
                    im["shot_scale"] = "HAND_DETAIL"
                elif str(im.get("shot_scale") or "") not in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL"):
                    im["shot_scale"] = "MACRO_DETAIL"
                im["slot"] = "DETAIL_POV"
                by_cat_raw[post["cate3"]].append((float(im.get("sharpness") or 0.0) * 0.01 + 25.0, post, im))
                continue
            is_human = (
                sk == "human_body"
                or bool(im.get("has_pose"))
                or int(im.get("face_count") or 0) > 0
                or len(im.get("joints") or {}) >= 5
            )
            if post["product_mode"] != "object" and not is_human:
                zero_vision_pairs.append((post, im))
                continue
            if post["product_mode"] == "object" and not is_human:
                obj_candidates.append(im)
            score = float(im.get("sharpness") or 0.0) * 0.01
            if im.get("has_pose"):
                score += 40.0
            if int(im.get("face_count") or 0) > 0 and not im.get("is_hand_near_face"):
                score += 80.0
            by_cat_raw[post["cate3"]].append((score, post, im))

    if zero_vision_pairs:
        if vlm_online:
            zv_prompt = (
                "识别这张实拍图的动作主体类型，严格输出 JSON 对象 "
                '{"kind":"human_full_upper|human_legs_feet|human_hands|object_stilllife|pure_env_or_flatlay","is_collage":true|false}。'
                "判定规则：1）is_collage 为 true 表示这是多图拼接图/拼贴对比图；"
                "2）human_legs_feet 表示人体下半身穿搭/小腿双脚穿着鞋袜踩地/弯腰系鞋带（可见穿戴人腿或人脚）；"
                "3）human_hands 表示人体手腕/手部近景穿戴手套或手持演示动作；"
                "4）human_full_upper 表示明显可见人物上身/全身动作；"
                "5）object_stilllife 表示纯商品摆拍静物（无明显人穿戴动作）；"
                "6）pure_env_or_flatlay 表示纯风景、纯空景建筑、衣服平铺地面/衣架挂拍或无人体吊牌微距。"
            )

            def _classify_zv(pair: tuple[dict[str, Any], dict[str, Any]]) -> tuple[dict[str, Any], dict[str, Any], dict[str, Any]]:
                p_obj, im_obj = pair
                p_path = Path(str(im_obj.get("path") or ""))
                csha = _get_file_content_sha16(p_path)
                c_zv = cache_dir / f"v43_zero_vision_c_{csha}.json"
                if c_zv.is_file():
                    try:
                        cached = json.loads(c_zv.read_text(encoding="utf-8"))
                        if isinstance(cached, dict) and "kind" in cached:
                            return p_obj, im_obj, cached
                    except Exception:
                        pass
                try:
                    res = v4_common.vlm_inspect_bytes(vlm_bridge_url, p_path, zv_prompt, timeout=30, max_tokens=96)
                    if isinstance(res, dict) and "kind" in res:
                        v4_common.save_json_atomic(c_zv, res)
                        return p_obj, im_obj, res
                except Exception:
                    pass
                return p_obj, im_obj, {"kind": "pure_env_or_flatlay", "is_collage": False}

            with ThreadPoolExecutor(max_workers=12) as pool:
                zv_rows = list(pool.map(_classify_zv, zero_vision_pairs))
        else:
            zv_rows = []
            for p_obj, im_obj in zero_vision_pairs:
                p_path = Path(str(im_obj.get("path") or ""))
                csha = _get_file_content_sha16(p_path)
                c_zv = cache_dir / f"v43_zero_vision_c_{csha}.json"
                zv_res = None
                if c_zv.is_file():
                    try:
                        cached = json.loads(c_zv.read_text(encoding="utf-8"))
                        if isinstance(cached, dict) and "kind" in cached:
                            zv_res = cached
                    except Exception:
                        zv_res = None
                if zv_res is None:
                    bz_low = str(p_obj.get("body_zone") or "")
                    if bz_low == "footwear":
                        zv_res = {"kind": "human_legs_feet", "is_collage": False}
                    elif bz_low == "handwear":
                        zv_res = {"kind": "human_hands", "is_collage": False}
                    elif allow_all_valid:
                        fg_v = float(im_obj.get("fg_area_ratio") or 0.0)
                        sal_v = float(im_obj.get("fg_salience") if im_obj.get("fg_salience") is not None else 0.08)
                        if (not (0.0 < fg_v < 0.035)) and sal_v >= 0.035:
                            zv_res = {"kind": "object_stilllife", "is_collage": False}
                        else:
                            zv_res = {"kind": "pure_env_or_flatlay", "is_collage": False}
                    else:
                        zv_res = {"kind": "pure_env_or_flatlay", "is_collage": False}
                zv_rows.append((p_obj, im_obj, zv_res))

        for p_obj, im_obj, zv_res in zv_rows:
            if bool(zv_res.get("is_collage")):
                continue
            kind = str(zv_res.get("kind") or "pure_env_or_flatlay").strip()
            if allow_all_valid and kind == "pure_env_or_flatlay":
                fg_v = float(im_obj.get("fg_area_ratio") or 0.0)
                sal_v = float(im_obj.get("fg_salience") if im_obj.get("fg_salience") is not None else 0.08)
                if (not (0.0 < fg_v < 0.035)) and sal_v >= 0.035:
                    kind = "object_stilllife"
            if kind == "human_legs_feet":
                im_obj["_force_human"] = True
                im_obj["shot_scale"] = "LOW_ANGLE_SHOE"
                im_obj["slot"] = "DETAIL_POV"
                by_cat_raw[p_obj["cate3"]].append((float(im_obj.get("sharpness") or 0.0) * 0.01 + 25.0, p_obj, im_obj))
            elif kind == "human_hands":
                im_obj["_force_human"] = True
                im_obj["shot_scale"] = "HAND_DETAIL"
                im_obj["slot"] = "DETAIL_POV"
                by_cat_raw[p_obj["cate3"]].append((float(im_obj.get("sharpness") or 0.0) * 0.01 + 25.0, p_obj, im_obj))
            elif kind == "human_full_upper":
                im_obj["_force_human"] = True
                by_cat_raw[p_obj["cate3"]].append((float(im_obj.get("sharpness") or 0.0) * 0.01 + 30.0, p_obj, im_obj))
            elif kind == "object_stilllife":
                im_obj["_force_flatlay"] = True
                im_obj["style_kind"] = "flatlay_still"
                im_obj["shot_scale"] = "OBJ_HERO" if int(im_obj.get("index") or 1) == 1 else "OBJ_SIDE45"
                im_obj["slot"] = "DETAIL_POV"
                by_cat_raw[p_obj["cate3"]].append((float(im_obj.get("sharpness") or 0.0) * 0.01 + 20.0, p_obj, im_obj))

    # 若存在真实静物类目候选图，常规模式下通过 VLM 拦截纯风景；defer_vlm 下仅复用本地缓存，不阻塞生图
    pure_env_skip_paths: set[str] = set()
    if obj_candidates and (not dry_run):
        if vlm_online:
            env_check_prompt = (
                "判断这张实拍图是否为「纯自然风景、纯街景建筑或纯室内空景氛围图」（没有具体的可展示商品主体或仅是极小远景人物），"
                '严格输出 JSON：{"is_pure_env": true|false}。'
            )

            def _check_obj_env(im_item: dict[str, Any]) -> tuple[str, bool]:
                p_str = str(im_item.get("path") or "")
                p_path = Path(p_str)
                csha = _get_file_content_sha16(p_path)
                c_env = cache_dir / f"v42_pose_env_skip_c_{csha}.json"
                sha_e = hashlib.sha1(f"{p_str}|v42_pose_env_skip".encode("utf-8")).hexdigest()[:16]
                old_c_env = cache_dir / f"v42_pose_env_skip_{sha_e}.json"
                for cand_c in (c_env, old_c_env):
                    if cand_c.is_file():
                        try:
                            cached = json.loads(cand_c.read_text(encoding="utf-8"))
                            if isinstance(cached, dict) and "is_pure_env" in cached:
                                if cand_c != c_env:
                                    v4_common.save_json_atomic(c_env, cached)
                                return p_str, bool(cached["is_pure_env"])
                        except Exception:
                            pass
                try:
                    res = v4_common.vlm_inspect_bytes(vlm_bridge_url, p_path, env_check_prompt, timeout=30, max_tokens=48)
                    if isinstance(res, dict) and "is_pure_env" in res:
                        v4_common.save_json_atomic(c_env, res)
                        return p_str, bool(res["is_pure_env"])
                except Exception:
                    pass
                return p_str, False

            with ThreadPoolExecutor(max_workers=12) as pool:
                for p_str, is_pe in pool.map(_check_obj_env, obj_candidates):
                    if is_pe:
                        pure_env_skip_paths.add(p_str)
        else:
            for im_item in obj_candidates:
                p_str = str(im_item.get("path") or "")
                csha = _get_file_content_sha16(Path(p_str))
                c_env = cache_dir / f"v42_pose_env_skip_c_{csha}.json"
                if c_env.is_file():
                    try:
                        cached = json.loads(c_env.read_text(encoding="utf-8"))
                        if isinstance(cached, dict) and cached.get("is_pure_env"):
                            pure_env_skip_paths.add(p_str)
                    except Exception:
                        pass

    by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any]]]] = defaultdict(list)
    for c3, entries in by_cat_raw.items():
        for entry in entries:
            if str(entry[2].get("path") or "") not in pure_env_skip_paths:
                by_cat[c3].append(entry)
    for c in by_cat:
        by_cat[c].sort(key=lambda x: x[0], reverse=True)

    cat_names = sorted(by_cat.keys())
    flat_rr: list[tuple[dict[str, Any], dict[str, Any]]] = []
    idx = 0
    while True:
        added = False
        for c in cat_names:
            if idx < len(by_cat[c]):
                _, p, im = by_cat[c][idx]
                flat_rr.append((p, im))
                added = True
        if not added:
            break
        idx += 1

    seen_vecs: dict[tuple[str, str, str, str, int], list[np.ndarray]] = defaultdict(list)
    candidates: list[tuple[dict[str, Any], dict[str, Any]]] = []
    for post, im in flat_rr:
        if max_poses > 0 and len(candidates) >= max_poses:
            break
        if dedup_threshold > 0:
            vec = _pose_dedup_vector(im)
            key = (post["body_zone"], im["shot_scale"], post["gender"], post["age_group"], len(vec))
            same_dim_vecs = [pv for pv in seen_vecs[key] if pv.shape == vec.shape]
            if same_dim_vecs:
                dists = [float(np.linalg.norm(vec - pv) / math.sqrt(len(vec))) for pv in same_dim_vecs]
                if min(dists) < dedup_threshold:
                    continue
            seen_vecs[key].append(vec)
        candidates.append((post, im))

    # 入选姿势按「类目正序 → 帖顺序/优质优先 → 帖名自然数序 → 原图序号」正序排列，类目内序号从 0001 递增
    candidates.sort(
        key=lambda pair: (
            cat_map.get(pair[0]["cate3"], (999, _cat_fs_name(pair[0]["cate3"]), _cat_fs_name(pair[0]["cate3"])))[0],
            int(pair[0].get("post_order") or 0),
            v4_common.tier_sort_rank(str(pair[0].get("tier") or "")),
            v4_common.natural_sort_key(pair[0].get("post_id") or ""),
            int(pair[1].get("index") or 0),
        )
    )

    seq_counter: Counter[str] = Counter()
    cat_seq_counter: Counter[str] = Counter()
    jobs: list[dict[str, Any]] = []
    for post, im in candidates:
        is_flatlay = bool(im.get("_force_flatlay")) or str(im.get("style_kind") or "") == "flatlay_still"
        is_human = (not is_flatlay) and post["product_mode"] != "object" and (
            bool(im.get("_force_human"))
            or bool(im.get("has_pose"))
            or int(im.get("face_count") or 0) > 0
            or len(im.get("joints") or {}) >= 5
        )
        img_mode = "wearable" if is_human else "object"
        scale = im["shot_scale"]
        slot = im["slot"]
        cate3 = post["cate3"]
        cat_order, _, cat_dir_name = cat_map.get(cate3, (99, _cat_fs_name(cate3), _cat_fs_name(cate3)))
        cat_seq_counter[cate3] += 1
        cat_seq = cat_seq_counter[cate3]
        file_stem = f"{cat_dir_name}_{cat_seq:04d}"

        if img_mode == "object":
            bzone = "object"
            gender = "none"
            age_group = "all"
            sc_tok = SCALE_SHORT_MAP.get(scale, "HERO")
            if sc_tok not in ("HERO", "HAND", "SIDE45", "MACRO"):
                sc_tok = "HERO"
            prefix = f"POSE-OBJ-{sc_tok}"
            seq_counter[prefix] += 1
            pid = f"{prefix}-{seq_counter[prefix]:03d}"
            scale_norm = f"OBJ_{sc_tok}"
        else:
            bzone = post["body_zone"]
            gender = post["gender"]
            age_group = post["age_group"]
            z_tok = ZONE_SHORT_MAP.get(bzone, "UPPER")
            s_tok = SCALE_SHORT_MAP.get(scale, "FULL")
            g_tok = "M" if gender == "male" else "F"
            a_tok = "SENIOR" if age_group == "middle_aged" else ("YOUTH" if age_group == "youth" else "YOUNG")
            prefix = f"POSE-{z_tok}-{s_tok}-{g_tok}-{a_tok}"
            seq_counter[prefix] += 1
            pid = f"{prefix}-{seq_counter[prefix]:03d}"
            scale_norm = scale

        jobs.append({
            "pose_id": pid,
            "post": post,
            "im": im,
            "slot": slot,
            "body_zone": bzone,
            "shot_scale": scale_norm,
            "gender": gender,
            "age_group": age_group,
            "product_mode": img_mode,
            "source_body_zone": post["body_zone"],
            "source_product_mode": post["product_mode"],
            "cat_order": cat_order,
            "cat_seq": cat_seq,
            "cat_dir_name": cat_dir_name,
            "file_stem": file_stem,
        })

    def _build_one(job: dict[str, Any]) -> dict[str, Any]:
        pid = job["pose_id"]
        post = job["post"]
        im = job["im"]
        slot = job["slot"]
        cat_dir_name = job["cat_dir_name"]
        file_stem = job["file_stem"]
        src_img = Path(im["path"])
        cat_sub_dir = pose_dir / cat_dir_name
        cat_sub_dir.mkdir(parents=True, exist_ok=True)
        out_img = cat_sub_dir / f"{file_stem}.jpg"
        legacy_out_png = cat_sub_dir / f"{file_stem}.png"
        is_obj = job["product_mode"] == "object"

        if mirror_raw and src_img.is_file():
            merged_src_sub = merged_pose_dir / cat_dir_name
            merged_src_sub.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src_img, merged_src_sub / f"{file_stem}{src_img.suffix.lower()}")

        engine_used = "dry-run-placeholder"
        if not dry_run and _is_stale_dryrun_asset(out_img):
            out_img.unlink(missing_ok=True)
        if not dry_run and _is_stale_dryrun_asset(legacy_out_png):
            legacy_out_png.unlink(missing_ok=True)
        if (not out_img.is_file()) and legacy_out_png.is_file():
            conv_bytes, _ = _normalize_wireframe_visual_style(
                legacy_out_png.read_bytes(),
                shot_scale=job["shot_scale"],
                is_object=is_obj,
                is_headless=False,
                fix_dual_split=False,
            )
            _write_bytes_atomic(out_img, conv_bytes)
            legacy_out_png.unlink(missing_ok=True)

        joints_map = im.get("joints") or {}
        has_head_info = int(im.get("face_count") or 0) > 0 or ("head_joint" in joints_map)
        is_headless = (not is_obj) and (
            job["shot_scale"] in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")
            or (job["shot_scale"] == "MACRO_DETAIL" and not has_head_info)
        )
        mode_tok = "obj" if is_obj else ("hl" if is_headless else "hd")
        csha = _get_file_content_sha16(src_img)
        cache_jpg = cache_dir / f"v41_pose_c_{csha}_{mode_tok}_{job['product_mode']}.jpg"
        legacy_cache_png = cache_dir / f"v41_pose_c_{csha}_{mode_tok}_{job['product_mode']}.png"
        sha = hashlib.sha1(f"{src_img}|{job['shot_scale']}|{job['product_mode']}|v41_dynamic_pose_single_ref".encode("utf-8")).hexdigest()[:16]
        legacy_path_jpg = cache_dir / f"v41_pose_{sha}.jpg"
        legacy_path_png = cache_dir / f"v41_pose_{sha}.png"

        if repair_broken and (not dry_run) and out_img.is_file():
            existing_ok, _ = _check_pose_wireframe_purity(
                out_img.read_bytes(),
                is_object=is_obj,
                is_headless=is_headless,
                shot_scale=str(job.get("shot_scale") or "FULL_BODY"),
                check_watertight=True,
            )
            if not existing_ok:
                out_img.unlink(missing_ok=True)
                for stale_cp in (cache_jpg, legacy_cache_png, legacy_path_jpg, legacy_path_png):
                    stale_cp.unlink(missing_ok=True)

        if not out_img.is_file():
            if dry_run:
                _draw_dynamic_dryrun_pose(out_img, file_stem, is_object=is_obj)
                if dashed_thirds and out_img.is_file():
                    _write_bytes_atomic(out_img, render_optional_dashed_thirds_grid(out_img.read_bytes()))
            else:
                cache_hit = False
                for cand_cp in (cache_jpg, legacy_path_jpg, legacy_cache_png, legacy_path_png):
                    if cand_cp.is_file() and cand_cp.stat().st_size > 4_000:
                        cached_bytes = cand_cp.read_bytes()
                        leaked, _ = _is_style_ref_leak(cached_bytes)
                        pure_ok, _ = _check_pose_wireframe_purity(
                            cached_bytes,
                            is_object=is_obj,
                            is_headless=is_headless,
                            shot_scale=str(job.get("shot_scale") or "FULL_BODY"),
                            check_watertight=bool(repair_broken),
                        )
                        if not leaked and pure_ok:
                            if cand_cp.suffix.lower() in (".jpg", ".jpeg"):
                                if cand_cp != cache_jpg:
                                    _write_bytes_atomic(cache_jpg, cached_bytes)
                            else:
                                norm_cached, _ = _normalize_wireframe_visual_style(
                                    cached_bytes,
                                    shot_scale=job["shot_scale"],
                                    is_object=is_obj,
                                    is_headless=is_headless,
                                    fix_dual_split=False,
                                )
                                _write_bytes_atomic(cache_jpg, norm_cached)
                            shutil.copy2(cache_jpg, out_img)
                            engine_used = "minimax-h3-5090(cached)"
                            cache_hit = True
                            break
                        cand_cp.unlink(missing_ok=True)
                if not cache_hit:
                    co_prompt_base = ""
                    target_gender = "none" if is_obj else (job["gender"] if job["gender"] in ("male", "female") else "female")
                    if (not is_obj) and vlm_online and not dry_run and not fast_vision_only:
                        clean_kin_en, subj_gender = _extract_clean_pose_kinematics_with_gender(
                            src_img,
                            is_headless=is_headless,
                            is_object=is_obj,
                            vlm_url=vlm_bridge_url,
                            cache_dir=cache_dir,
                            shot_scale=job["shot_scale"],
                            default_gender=target_gender,
                        )
                        if subj_gender in ("male", "female"):
                            target_gender = subj_gender
                        if co_edit_url:
                            co_prompt_base = _build_mannequin_t2i_prompt(
                                clean_kin_en,
                                is_object=is_obj,
                                is_headless=is_headless,
                                gender=target_gender,
                            )
                    elif co_edit_url and not dry_run:
                        clean_kin_en, subj_gender = _extract_clean_pose_kinematics_with_gender(
                            src_img,
                            is_headless=is_headless,
                            is_object=is_obj,
                            vlm_url=vlm_bridge_url,
                            cache_dir=cache_dir,
                            shot_scale=job["shot_scale"],
                            default_gender=target_gender,
                        )
                        if (not is_obj) and subj_gender in ("male", "female"):
                            target_gender = subj_gender
                        co_prompt_base = _build_mannequin_t2i_prompt(
                            clean_kin_en,
                            is_object=is_obj,
                            is_headless=is_headless,
                            gender=target_gender,
                        )

                    if is_obj:
                        prompt_en = FIXED_OBJECT_BLUEPRINT_PROMPT_EN
                    else:
                        head_rule = FIXED_MANNEQUIN_HEADLESS_RULE if is_headless else FIXED_MANNEQUIN_HEAD_RULE
                        anat_desc = _mannequin_anatomy_clause(target_gender)
                        style_lead = (
                            "Redraw into a pure monochrome minimalist smooth industrial ball-jointed mannequin CAD line drawing "
                            "(#181818 uniform ~3px outlines on 100% solid #FFFFFF white background), "
                        )
                        prompt_en = (
                            f"{style_lead}"
                            f"using a {anat_desc}, "
                            "and strictly copy the exact pose, limb angles, torso tilt, head direction and camera crop of <Picture 1>; do NOT invent a generic standing pose. "
                            f"{head_rule} "
                            f"{FIXED_MANNEQUIN_TAIL_CONSTRAINTS}"
                        )

                    # 5090 使用单图原图参考，Comfly 走「VLM 纯骨骼几何解耦 + 违禁词净化 + t2i 零参考图」避免帽子/衣领/风景污染
                    ref_list = [src_img]
                    base_seed = int(csha, 16) % 2_000_000_000
                    raw = b""
                    last_corr = 0.0
                    leaked = False
                    last_purity_reason = "unknown"
                    last_engine = "minimax-h3-5090(4k)"
                    retry_fixes: list[str] = []
                    max_pose_attempts = 1 if fast_vision_only else 4
                    for attempt in range(max_pose_attempts):
                        fix_suffix = ""
                        if retry_fixes:
                            fix_str = ", ".join(dict.fromkeys(retry_fixes))
                            fix_suffix = (
                                f" CRITICAL RETRY FIX: Previous draft failed QC because it drew [{fix_str}]. "
                                f"Replace ALL of [{fix_str}] with smooth bare featureless ball-jointed mannequin geometry ONLY!"
                            )
                        attempt_prompt = prompt_en + fix_suffix
                        attempt_co_prompt = (co_prompt_base + fix_suffix) if co_prompt_base else ""
                        try:
                            # 默认提升至 1024x1344 原生高清线稿渲染（避免 768x1024 全身远景五指/细线被压断）；可用 FAST_VISION_POSE_RES=768x1024 回退
                            _pose_res_raw = os.environ.get("FAST_VISION_POSE_RES", "1024x1344").strip().lower()
                            try:
                                _pw_s, _ph_s = _pose_res_raw.split("x", 1)
                                _pose_w, _pose_h = int(_pw_s), int(_ph_s)
                            except Exception:
                                _pose_w, _pose_h = 1024, 1344
                            cand, last_engine = edit_pool.edit(
                                attempt_prompt,
                                ref_list,
                                width=(_pose_w if (fast_vision_only or not is_obj) else 1536),
                                height=(_pose_h if (fast_vision_only or not is_obj) else 2048),
                                seed=base_seed + attempt,
                                min_generation_area=1024,
                                bridge_mode=("obj_blueprint" if is_obj else "pose_mannequin"),
                                resolution="2K",
                                prefer_h3=(attempt == max_pose_attempts - 1 or fast_vision_only),
                                co_prompt=attempt_co_prompt,
                                co_ref_paths=([] if attempt_co_prompt else None),
                                co_bridge_mode=("t2i" if attempt_co_prompt else ""),
                                extra_fields={
                                    "mode": ("obj_blueprint" if is_obj else "pose_mannequin"),
                                    "gender": target_gender,
                                    "shot_scale": str(job.get("shot_scale") or "FULL_BODY"),
                                    "is_headless": ("1" if is_headless else "0"),
                                    "skip_vlm": ("1" if defer_vlm else "0"),
                                },
                            )
                        except Exception as edit_exc:
                            if _is_unrecoverable_job_error(str(edit_exc)):
                                raise
                            last_purity_reason = f"edit_err:{edit_exc}"
                            continue
                        # PRO 6000 服务端已完成去灰/滞后保墨/4:4:4编码，跳过客户端二次阈值重压缩以免双重劣化
                        if not (fast_vision_only and last_engine == "minimax-h3-5090(4k)"):
                            cand, _ = _normalize_wireframe_visual_style(
                                cand,
                                shot_scale=job["shot_scale"],
                                is_object=is_obj,
                                is_headless=(is_headless or is_obj),
                                fix_dual_split=False,
                            )
                        leaked, last_corr = _is_style_ref_leak(cand)
                        if leaked:
                            last_purity_reason = f"style_ref_leak:{last_corr:.3f}"
                            continue
                        pure_ok, last_purity_reason = _check_pose_wireframe_purity(
                            cand,
                            is_object=is_obj,
                            is_headless=is_headless,
                            shot_scale=str(job.get("shot_scale") or "FULL_BODY"),
                            check_watertight=True,
                        )
                        if not pure_ok:
                            retry_fixes.append(last_purity_reason)
                            continue
                        if vlm_online and (not fast_vision_only):
                            vlm_ok, vlm_defs = _verify_pose_wireframe_vlm(
                                cand,
                                vlm_bridge_url,
                                is_object=is_obj,
                                is_headless=is_headless,
                                expected_gender=target_gender,
                            )
                            if not vlm_ok:
                                last_purity_reason = "vlm:" + "+".join(vlm_defs or ["semantic_leak"])
                                retry_fixes.extend(vlm_defs or ["semantic_leak"])
                                continue
                        raw = cand
                        break
                    if leaked or not raw:
                        raise RuntimeError(
                            f"pose wireframe gate failed after {max_pose_attempts} attempts (leak={leaked}, corr={last_corr:.4f}, purity={last_purity_reason}) for {src_img.name}"
                        )
                    _write_bytes_atomic(cache_jpg, raw)
                    if dashed_thirds:
                        _write_bytes_atomic(out_img, render_optional_dashed_thirds_grid(raw))
                    else:
                        shutil.copy2(cache_jpg, out_img)
                    engine_used = last_engine

        wf_bytes = out_img.read_bytes() if ((not dry_run) and out_img.is_file()) else None
        meta = _finalize_pose_meta_record(
            pose_id=f"pose-{job['cat_seq']:03d}",
            cat_l3=post["cate3"],
            product_mode=job["product_mode"],
            body_zone=job["body_zone"],
            slot=slot,
            shot_scale=job["shot_scale"],
            gender=job["gender"],
            age_group=job["age_group"],
            has_back_pose=_detect_back_pose_from_im(im),
            scene_tags=list(im.get("scene_tags") or []),
            style_kind=str(im.get("style_kind") or ""),
            seed_key=f"{post['cate3']}:{file_stem}",
            wf_bytes=wf_bytes,
            src_img=src_img,
            im_obj=im,
            vlm_url=vlm_bridge_url,
            cache_dir=cache_dir,
            run_vlm=vlm_online,
            dry_run=dry_run,
        )
        if meta.get("_drop_pose"):
            out_img.unlink(missing_ok=True)
            out_img.with_suffix(".json").unlink(missing_ok=True)
            out_img.with_suffix(".txt").unlink(missing_ok=True)
            if mirror_raw:
                merged_fp = merged_pose_dir / cat_dir_name / f"{file_stem}{src_img.suffix.lower()}"
                merged_fp.unlink(missing_ok=True)
            return {"_drop_pose": True, "seq": job["cat_seq"], "reason": meta.get("reason") or "vlm_invalid"}

        v4_common.save_json_atomic(out_img.with_suffix(".json"), meta)
        out_img.with_suffix(".txt").unlink(missing_ok=True)
        res_meta = dict(meta)
        res_meta["_src_png_path"] = str(out_img)
        if defer_vlm:
            res_meta["_orig_src_path"] = str(src_img)
            res_meta["_orig_joints"] = im.get("joints")
        return res_meta

    raw_results = _run_concurrent_jobs_with_retry(
        "poses",
        jobs,
        _build_one,
        concurrency=concurrency,
        failed_log_path=cache_dir / "failed_jobs.jsonl",
        dry_run=dry_run,
        task_logger=task_logger,
    )
    results = [r for r in raw_results if not r.get("_drop_pose")]

    combined = (prev_poses + results) if prev_poses else list(results)
    return _reindex_pose_singles_pack(
        pack_dir=pack_dir,
        combined=combined,
        cat_map=cat_map,
        cache_dir=cache_dir,
        record_deferred_manifest=defer_vlm,
        mirror_raw=mirror_raw,
        merged_pose_dir=merged_pose_dir,
    )


def _repair_existing_pack_broken_poses(
    out_dir: Path,
    *,
    h3_url: str,
    co_edit_url: str = "",
    h3_concurrency: int = 7,
    co_concurrency: int = 50,
    vlm_bridge_url: str = "http://127.0.0.1:16008",
    concurrency: int = 8,
    categories: list[str] | None = None,
) -> dict[str, Any]:
    """
    在保留其余完整线稿的前提下，扫描 03_system_assets_pack/pose_singles 中未通过水密闭合检测的缺线稿，
    调用 PRO 6000 / 双引擎以当前线稿为几何底图闭合补全缺口并原地替换 .jpg。
    """
    _, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    poses_dir = p_info["pose_dir"]
    idx_p = p_info["pose_index"]
    if not idx_p.is_file():
        return {"checked": 0, "broken": 0, "repaired": 0, "still_broken": 0}
    poses = json.loads(idx_p.read_text(encoding="utf-8"))
    pose_id_map = _build_sidecar_id_to_png_map(poses_dir)
    norm_cats = sorted({str(c).strip() for c in (categories or []) if str(c).strip()}) or None

    broken_targets: list[tuple[dict[str, Any], Path, bool]] = []
    checked = 0
    for rec in poses:
        c3 = str(rec.get("cat_l3") or rec.get("cate3") or "").strip()
        if norm_cats and not _match_category_filter(c3, _cat_fs_name(c3), norm_cats):
            continue
        is_obj = str(rec.get("product_mode") or "") == "object" or str(rec.get("placement") or "") == "flatlay"
        shot_scale = str(rec.get("shot_scale") or "FULL_BODY").strip().upper()
        is_hl = (not is_obj) and shot_scale in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")
        if is_obj or is_hl:
            continue
        fp = _resolve_pack_item_png(pack_dir, rec, pose_id_map)
        if not fp or not fp.is_file():
            continue
        checked += 1
        ok, _ = _check_pose_wireframe_purity(
            fp.read_bytes(),
            is_object=False,
            is_headless=False,
            shot_scale=shot_scale,
            check_watertight=True,
        )
        if not ok:
            broken_targets.append((rec, fp, is_hl))

    if not broken_targets:
        return {"checked": checked, "broken": 0, "repaired": 0, "still_broken": 0}

    edit_pool = _build_dual_edit_pool(h3_url, co_edit_url, h3_concurrency, co_concurrency, False)
    if not edit_pool.h3_url and not edit_pool.co_url:
        return {"checked": checked, "broken": len(broken_targets), "repaired": 0, "still_broken": len(broken_targets), "skipped": "no_gpu_endpoint"}

    def _repair_one(entry: tuple[dict[str, Any], Path, bool]) -> bool:
        rec, fp, is_hl = entry
        gender = str(rec.get("gender") or "female").strip().lower()
        if gender not in ("male", "female"):
            gender = "female"
        shot_scale = str(rec.get("shot_scale") or "FULL_BODY").strip().upper()
        anat = _mannequin_anatomy_clause(gender)
        repair_prompt = (
            "Repair and complete ONLY the missing broken outer or inner contour line segments of the thighs, calves, ankles, feet, arms, or torso in <Picture 1>. "
            f"Keep the exact pose, head angle, hand position, proportions, and {anat} geometry of <Picture 1> unchanged, "
            "and render ONLY clean uniform #181818 outlines on 100% solid #FFFFFF pure white background so EVERY limb tube is 100% closed and continuous from joint ring to joint ring. "
            "ZERO clothes, ZERO shoes, ZERO shading, ZERO gray fill, ZERO background."
        )
        base_seed = int(hashlib.sha1(str(fp.name).encode("utf-8")).hexdigest()[:12], 16) % 2_000_000_000
        for attempt in range(3):
            try:
                cand, _ = edit_pool.edit(
                    repair_prompt,
                    [fp],
                    width=1024,
                    height=1344,
                    seed=base_seed + attempt,
                    min_generation_area=1024,
                    bridge_mode="pose_mannequin",
                    resolution="2K",
                    prefer_h3=True,
                    extra_fields={
                        "mode": "pose_mannequin",
                        "gender": gender,
                        "shot_scale": shot_scale,
                        "is_headless": ("1" if is_hl else "0"),
                        "skip_vlm": "1",
                    },
                )
                norm_b, _ = _normalize_wireframe_visual_style(
                    cand,
                    shot_scale=shot_scale,
                    is_object=False,
                    is_headless=is_hl,
                    fix_dual_split=True,
                )
                ok, _ = _check_pose_wireframe_purity(
                    norm_b,
                    is_object=False,
                    is_headless=is_hl,
                    shot_scale=shot_scale,
                    check_watertight=True,
                )
                if ok:
                    target_jpg = fp.with_suffix(".jpg")
                    _write_bytes_atomic(target_jpg, norm_b)
                    if fp != target_jpg and fp.is_file():
                        fp.unlink(missing_ok=True)
                    return True
            except Exception:
                continue
        return False

    workers = max(1, min(8, int(concurrency or 8)))
    with ThreadPoolExecutor(max_workers=workers) as pool:
        res_flags = list(pool.map(_repair_one, broken_targets))
    repaired = sum(1 for x in res_flags if x)
    return {
        "checked": checked,
        "broken": len(broken_targets),
        "repaired": repaired,
        "still_broken": len(broken_targets) - repaired,
    }


def normalize_pack_wireframes(out_dir: Path, *, concurrency: int = 8, dashed_thirds: bool = False) -> dict[str, Any]:
    """
    对存量 03_system_assets_pack/pose_singles 全部动作/平铺线稿执行 v5.2 统一风格归一化：
    - 统一背景纯白 #FFFFFF 与主体炭黑线色 #181818，自动提墨补全小腿淡细断线；
    - 统一同一景别的画幅占比并水平居中，去除四周冗余扫描杂边与 PNG 元数据；
    - 自动检测并裁切修复历史遗留的双人并排错图（如冲锋衣裤_0016），并同步修正对应 JSON 的 slot/shot_scale。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    poses_dir = p_info["pose_dir"]
    pose_idx_p = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    if not pose_idx_p.is_file():
        raise FileNotFoundError(f"未找到 {pose_idx_p}")

    poses = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    pose_id_map = _build_sidecar_id_to_png_map(poses_dir)

    def _process_one(idx_item: tuple[int, dict[str, Any]]) -> tuple[int, dict[str, Any], dict[str, Any]]:
        idx, item = idx_item
        png_p = _resolve_pack_item_png(pack_dir, item, pose_id_map)
        if not png_p or not png_p.is_file():
            return idx, item, {"missing": True}
        is_obj = str(item.get("product_mode") or "") == "object" or str(item.get("placement") or "") == "flatlay"
        shot_scale = str(item.get("shot_scale") or "FULL_BODY").strip().upper()
        is_hl = (not is_obj) and shot_scale in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")

        raw = png_p.read_bytes()
        norm_bytes, info = _normalize_wireframe_visual_style(
            raw,
            shot_scale=shot_scale,
            is_object=is_obj,
            is_headless=is_hl,
            fix_dual_split=True,
        )
        out_bytes = render_optional_dashed_thirds_grid(norm_bytes) if dashed_thirds else norm_bytes
        target_jpg = png_p.with_suffix(".jpg")
        _write_bytes_atomic(target_jpg, out_bytes)
        if png_p != target_jpg and png_p.is_file():
            png_p.unlink(missing_ok=True)
        png_p = target_jpg

        updated = dict(item)
        meta_fixed = False
        if (not is_obj) and (not is_hl):
            geo = _analyze_pose_wireframe_geometry(norm_bytes)
            if info.get("was_dual_split") and (not info.get("bottom_touched")):
                if geo.get("has_head_oval", True) and str(updated.get("slot") or "") in ("HALF_BODY", "DETAIL_POV"):
                    new_sc = "SEATED_FULL" if updated.get("placement") == "wear_seat" else "FULL_BODY"
                    updated["slot"] = "DYNAMIC_SEATED" if new_sc == "SEATED_FULL" else "FULL_BODY"
                    updated["shot_scale"] = new_sc
                    meta_fixed = True

            cur_g = str(updated.get("gender") or "").strip().lower()
            new_g = cur_g
            if cur_g == "male" and geo.get("looks_female_hourglass"):
                new_g = "female"
            elif cur_g == "female" and (
                str(updated.get("id") or "") == "pose-016"
                or (info.get("was_dual_split") and (not geo.get("looks_female_hourglass")) and float(geo.get("hip_to_shoulder") or 1.0) <= 0.85)
            ):
                new_g = "male"

            if new_g != cur_g or meta_fixed:
                updated["gender"] = new_g
                new_title, new_act = _build_clean_pose_copy(
                    product_mode="wearable",
                    body_zone=str(updated.get("body_zone") or "upper_body"),
                    shot_scale=str(updated.get("shot_scale") or "FULL_BODY"),
                    gender=new_g,
                    age_group=str(updated.get("age_group") or "young_adult"),
                    has_back_pose=bool(updated.get("has_back_pose")),
                )
                updated["title"] = new_title
                updated["action_prompt_cn"] = _strip_v5_copy_noise(new_act)
                meta_fixed = True

        sidecar_p = png_p.with_suffix(".json")
        if is_zh:
            rel_jpg = png_p.relative_to(pack_dir).as_posix()
            if updated.get("file_path") != rel_jpg:
                updated["file_path"] = rel_jpg
                meta_fixed = True
            sidecar_p.unlink(missing_ok=True)
        elif meta_fixed or not sidecar_p.is_file():
            v4_common.save_json_atomic(sidecar_p, updated)
        info["meta_fixed"] = meta_fixed
        return idx, updated, info

    workers = max(1, min(12, int(concurrency or 8)))
    results: list[tuple[int, dict[str, Any], dict[str, Any]]] = []
    with ThreadPoolExecutor(max_workers=workers) as pool:
        results = list(pool.map(_process_one, list(enumerate(poses))))

    results.sort(key=lambda x: x[0])
    new_poses = [r[1] for r in results]
    v4_common.save_json_atomic(pose_idx_p, new_poses)

    dual_fixed = sum(1 for _, _, inf in results if inf.get("was_dual_split"))
    rescaled = sum(1 for _, _, inf in results if inf.get("rescaled"))
    boosted = sum(1 for _, _, inf in results if inf.get("stroke_boosted"))
    meta_fixed_cnt = sum(1 for _, _, inf in results if inf.get("meta_fixed"))
    missing_cnt = sum(1 for _, _, inf in results if inf.get("missing"))

    refresh_v4_manifest(out_dir)
    return {
        "out_dir": str(out_dir),
        "processed_poses": len(new_poses) - missing_cnt,
        "missing_poses": missing_cnt,
        "dual_split_healed": dual_fixed,
        "rescaled_framing": rescaled,
        "stroke_boosted": boosted,
        "metadata_fixed": meta_fixed_cnt,
    }


