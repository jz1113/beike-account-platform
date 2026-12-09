"""jd-seed-asset-distiller core module: scene_distiller"""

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

import gateway_client as mvt  # noqa: E402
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

def _infer_env_space_and_placement(
    *,
    is_indoor: bool,
    has_seating: bool,
    lighting_tag: str,
    scene_tags: list[str],
    title: str = "",
    cat_l3: str = "",
    camera_pitch: str = "eye_level",
    src_scale: str = "",
    is_flatlay: bool = False,
) -> tuple[str, str, list[str]]:
    """推断空镜的室内外空间细类 space_type、四态承载 placement 与匹配部位列表 suitable_zones。"""
    txt = f"{cat_l3} {title} {' '.join(scene_tags)} {lighting_tag}".lower()
    if is_indoor:
        if any(k in txt for k in ("健身", "球馆", "羽毛球", "场馆", "gym", "court", "venue")):
            space_type = "indoor_venue"
        elif any(k in txt for k in ("店", "商场", "caf", "coffee", "shop", "mall", "commercial")):
            space_type = "indoor_commercial"
        else:
            space_type = "indoor_home"
    else:
        if any(k in txt for k in ("camp", "露营", "帐篷", "营地")):
            space_type = "outdoor_camp"
        elif any(k in txt for k in ("waterfront", "beach", "coast", "lake", "river", "海", "湖", "溪", "江", "滨水", "海岸")):
            space_type = "outdoor_waterfront"
        elif any(k in txt for k in ("park", "trail", "公园", "绿道", "栈道", "步道")):
            space_type = "park_trail"
        elif any(k in txt for k in ("track", "跑道", "操场", "球场", "运动场")):
            space_type = "outdoor_track_court"
        elif any(k in txt for k in ("street", "city", "街", "城市", "骑楼", "steps", "台阶")):
            space_type = "outdoor_street"
        else:
            space_type = "outdoor_nature"

    sc_up = str(src_scale or "").strip().upper()
    if is_flatlay or ("style:flatlay_surface" in scene_tags):
        placement = "flatlay"
        suitable_zones = ["object", "upper_body", "lower_body", "footwear", "headwear", "handwear"]
    elif has_seating:
        placement = "wear_seat"
        suitable_zones = ["headwear", "handwear", "upper_body", "lower_body", "footwear"]
    elif sc_up in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL") or camera_pitch == "high_angle_down":
        placement = "wear_detail"
        suitable_zones = ["footwear", "handwear", "upper_body", "lower_body"]
    else:
        placement = "wear_stand"
        suitable_zones = ["headwear", "handwear", "upper_body", "lower_body", "footwear"]
    return space_type, placement, suitable_zones


def refresh_v4_manifest(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import refresh_v4_manifest as _impl
    return _impl(out_dir)


def validate_dynamic_pack(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import validate_dynamic_pack as _impl
    return _impl(out_dir)

def _build_clean_env_copy(
    vidx: int,
    total_v: int,
    lighting_tag: str,
    is_indoor: bool,
    has_seating: bool,
    *,
    is_flatlay: bool = False,
) -> tuple[str, str]:
    """生成零编号前缀、零溯源词且语义精准的空镜标题与中文介绍。"""
    if is_flatlay:
        title = "室内柔和平铺底板" if is_indoor else "户外自然平铺底板"
        env_cn = (
            f"{title}，保留自然真实的平面纹理与均匀漫射光线，"
            "画面无人物、无杂物、无文字，适合俯拍或微倾陈列平铺单品。"
        )
        return title, env_cn
    scene_map = {
        "indoor_window": "室内落地窗柔光空镜",
        "forest_shade": "户外林荫漫射空镜",
        "morning_clear": "户外清透顺光空镜",
        "morning_crisp": "户外清透顺光空镜",
        "golden_side": "户外暖阳侧逆光空镜",
        "night_trail": "傍晚蓝调微光空镜",
        "overcast_day": "户外日间柔光空镜",
    }
    scene_cn = scene_map.get(lighting_tag, "室内日常空镜" if is_indoor else "户外日常空镜")
    seat_clause = "，包含自然石阶或休憩台面供坐姿衔接" if has_seating else ""
    env_cn = (
        f"{scene_cn}，完整保留自然天光色温与地面墙面建筑肌理"
        f"{seat_clause}，画面无人物、无商品、无文字杂物。"
    )
    return scene_cn, env_cn


def _analyze_clean_env_visual_profile(
    png_path: Path,
    fallback_is_indoor: bool = False,
    fallback_title: str = "",
    cate3: str = "",
) -> dict[str, Any]:
    """
    基于空镜图像像素分布提取室内/户外、昼夜时段、主色调与植被/天空/白墙特征，
    用于防止同帖混拍（如室内试穿图混入户外空镜组或白天夜景混串）。
    """
    with Image.open(png_path) as im_raw:
        im_raw.draft("RGB", (192, 256))
        rgb_im = im_raw.convert("RGB").resize((96, 128), PIL_BILINEAR)
        hsv_im = rgb_im.convert("HSV")
    rgb = np.asarray(rgb_im, dtype=np.float32)
    hsv = np.asarray(hsv_im, dtype=np.float32)
    h_deg = hsv[:, :, 0] * (360.0 / 255.0)
    sat = hsv[:, :, 1] / 255.0
    val = hsv[:, :, 2] / 255.0

    green_ratio = float(np.mean((h_deg >= 55.0) & (h_deg <= 168.0) & (sat >= 0.15) & (val >= 0.12)))
    sky_ratio = float(
        np.mean((h_deg[:48, :] >= 175.0) & (h_deg[:48, :] <= 250.0) & (sat[:48, :] >= 0.12) & (val[:48, :] >= 0.35))
    )
    neutral_wall_ratio = float(np.mean((sat < 0.12) & (val > 0.32)))
    luma = float(np.mean(val) * 255.0)
    upper_luma = float(np.mean(val[:48, :]) * 255.0)
    warmth = float(np.mean(rgb[:, :, 0] - rgb[:, :, 2]))

    if green_ratio < 0.03 and sky_ratio < 0.04 and neutral_wall_ratio >= 0.60:
        is_indoor = True
    elif green_ratio < 0.02 and sky_ratio < 0.025 and neutral_wall_ratio >= 0.42 and upper_luma < 218.0:
        is_indoor = True
    elif green_ratio >= 0.12 or sky_ratio >= 0.15:
        is_indoor = False
    else:
        txt = f"{cate3} {fallback_title}".lower()
        if any(k in txt for k in ("室内", "居家", "宅家", "客厅", "落地窗", "卧室")):
            is_indoor = True
        else:
            is_indoor = bool(fallback_is_indoor)

    time_bucket = "night" if luma < 72.0 else "daylight"
    if time_bucket == "night":
        lighting_tag = "night_trail"
    elif is_indoor:
        lighting_tag = "indoor_window"
    elif green_ratio >= 0.42:
        lighting_tag = "forest_shade"
    elif warmth >= 12.0:
        lighting_tag = "golden_side"
    elif luma >= 145.0:
        lighting_tag = "morning_crisp"
    else:
        lighting_tag = "overcast_day"

    return {
        "is_indoor": is_indoor,
        "time_bucket": time_bucket,
        "lighting_tag": lighting_tag,
        "luma": round(luma, 2),
        "upper_luma": round(upper_luma, 2),
        "warmth": round(warmth, 2),
        "green_ratio": round(green_ratio, 4),
        "sky_ratio": round(sky_ratio, 4),
        "neutral_wall_ratio": round(neutral_wall_ratio, 4),
    }


def _chunk_env_views_3_or_4(items: list[dict[str, Any]]) -> list[list[dict[str, Any]]]:
    """按 4 张满编优先顺序切分同源同质空镜（如 7->4+3, 8->4+4, 9->4+4+1, 11->4+4+3, 12->4+4+4），最大化下游 4 镜头主力组。"""
    n = len(items)
    if n <= 0:
        return []
    return [items[i : i + 4] for i in range(0, n, 4)]


def _split_and_filter_homogeneous_env_subgroups(
    items_with_profile: list[dict[str, Any]],
    min_group_views: int = 4,
) -> list[list[dict[str, Any]]]:
    """
    将同一源帖洗出的空镜按 (is_indoor, time_bucket) 与自然/纯墙背景一致性切分子簇，
    并按每 4 张或 3 张自动拆分打包（彻底避免 6~15 张堆在同一大组里）。
    """
    if len(items_with_profile) < min_group_views:
        return []
    buckets: dict[tuple[bool, str], list[dict[str, Any]]] = defaultdict(list)
    for row in items_with_profile:
        prof = row["_profile"]
        buckets[(bool(prof["is_indoor"]), str(prof["time_bucket"]))].append(row)

    refined_groups: list[list[dict[str, Any]]] = []
    for (_is_ind, _tb), sub in sorted(buckets.items(), key=lambda kv: (kv[0][0], kv[0][1])):
        greens = sorted(float(x["_profile"]["green_ratio"]) for x in sub)
        med_green = greens[len(greens) // 2] if greens else 0.0
        candidate_lists: list[list[dict[str, Any]]] = []
        if med_green >= 0.35:
            main_sub: list[dict[str, Any]] = []
            outlier_sub: list[dict[str, Any]] = []
            for x in sub:
                pr = x["_profile"]
                if pr["green_ratio"] < 0.04 and pr["sky_ratio"] < 0.10 and pr["neutral_wall_ratio"] >= 0.40:
                    outlier_sub.append(x)
                else:
                    main_sub.append(x)
            if len(main_sub) >= min_group_views:
                candidate_lists.append(main_sub)
            if len(outlier_sub) >= min_group_views:
                candidate_lists.append(outlier_sub)
        else:
            if len(sub) >= min_group_views:
                candidate_lists.append(sub)
        for cand in candidate_lists:
            for chk in _chunk_env_views_3_or_4(cand):
                if len(chk) >= min_group_views:
                    refined_groups.append(chk)
    return refined_groups


def _check_env_sheet_purity(
    raw_bytes: bytes,
    expect_indoor: bool | None = None,
    lighting_tag: str = "",
) -> tuple[bool, str]:
    """空镜像素纯度门禁（v4.5）：拦截分屏拼图、白边条、纯散景糊斑、白昼黑洞顶与户外幻觉室内灰墙。"""
    try:
        with Image.open(io.BytesIO(raw_bytes)) as cand_im:
            if _detect_collage(cand_im):
                return False, "env_collage_grid"
            if _compute_sharpness(cand_im) < 12.0:
                return False, "env_blurry_blank"
            rgb = np.asarray(cand_im.convert("RGB").resize((240, 320), PIL_BILINEAR), dtype=np.float32)
            gray = 0.299 * rgb[:, :, 0] + 0.587 * rgb[:, :, 1] + 0.114 * rgb[:, :, 2]
    except Exception as exc:
        return False, f"decode_err:{exc}"
    for strip, name in ((gray[:10, :], "top_white_bar"), (gray[-10:, :], "bottom_white_bar"), (gray[:, :10], "left_white_bar"), (gray[:, -10:], "right_white_bar")):
        if float((strip > 246).mean()) > 0.92:
            return False, name

    grad = float(np.abs(np.diff(gray, axis=1)).mean() + np.abs(np.diff(gray, axis=0)).mean())
    top_grad = float(np.abs(np.diff(gray[:160, :], axis=1)).mean() + np.abs(np.diff(gray[:160, :], axis=0)).mean())
    bot_grad = float(np.abs(np.diff(gray[160:, :], axis=1)).mean() + np.abs(np.diff(gray[160:, :], axis=0)).mean())
    if grad < 4.2 or (top_grad < 2.0 and bot_grad < 4.2):
        return False, f"env_pure_bokeh_smear(grad={grad:.2f})"

    top_luma = float(gray[:120, :].mean())
    bot_luma = float(gray[200:, :].mean())
    if lighting_tag != "night_trail" and top_luma < 36.0:
        return False, f"env_dark_void_top(topL={top_luma:.1f})"

    center_white = float((gray[70:230, 50:190] > 236).mean())
    center_grad = float(np.abs(np.diff(gray[70:230, 50:190], axis=1)).mean() + np.abs(np.diff(gray[70:230, 50:190], axis=0)).mean())
    if center_white > 0.42 and center_grad < 3.2:
        return False, f"env_whiteout_inpaint_halo(cw={center_white:.2f})"

    sat = float((rgb.max(axis=2) - rgb.min(axis=2)).mean())
    if expect_indoor is False and sat < 19.0 and bot_luma > top_luma + 15.0 and top_grad < 4.8:
        return False, f"env_hallucinated_indoor_wall(sat={sat:.1f})"

    return True, "ok"


def _verify_env_sheet_vlm(raw_bytes: bytes, vlm_url: str) -> tuple[bool, str]:
    """调用 VLM 核验空镜是否彻底擦除了人物/浮空衣物、且非纯糊斑/黑洞天/幻觉室内灰墙。"""
    vp = (
        "Inspect this empty scene background photograph. Reject (pass=false) if ANY of the following occurs: "
        "(1) ANY clearly visible person, face, hand, leg, floating garment/shoe/backpack product, large text watermark, white border strip, or split-screen collage remains; "
        "(2) the image is purely an out-of-focus blurry bokeh smear with no recognizable environment/ground/horizon; "
        "(3) a pitch-black studio void replaces sky in a daytime scene, or heavy whiteout inpainting smudge/blob remains; "
        "(4) a plain indoor grey plaster wall & concrete floor is hallucinated where an outdoor scene should be. "
        'Return strict JSON ONLY: {"pass": true|false, "reason": "short reason"}.'
    )
    try:
        res = v4_common.vlm_inspect_image_bytes(vlm_url, raw_bytes, vp, timeout=35, max_tokens=96)
        if isinstance(res, dict) and "pass" in res:
            return bool(res.get("pass")), str(res.get("reason") or "")
    except Exception:
        pass
    return True, ""


# ============================================================================
# 3. 动态全视角空镜 (解除 15 套 & 3 视角写死，全套图 _V1.._VN 保留)
# ============================================================================

def _fast_move_env_file(src: Path, dst: Path, *, copy_if_outside: Path | None = None) -> None:
    """同卷原子 os.replace 移动（零拷贝），外部缓存只读安全拷贝。"""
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


def _rebuild_homogeneous_env_groups(
    pack_dir: Path,
    raw_items: list[dict[str, Any]],
    cat_map: dict[str, tuple[int, str, str]],
    min_group_views: int = 3,
    only_cats: list[str] | None = None,
    record_deferred_cache_dir: Path | None = None,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """
    将空镜列表（同源组）按真实像素特征拆分为同质纯净组（室内/户外 + 昼夜光影一致 + 异景杂图过滤），
    默认仅保留 >= 3 视角完整组（禁用 1/2 视角残组，>=3 张标 multi_angle，<3 张仅在显式降阈时标 single）；
    v7.3 中文版直接零拷贝落盘至 场景/场景1-1.jpg .. 场景2-1.jpg，全部语义写进 规则/场景索引.json。
    """
    p_info = _pack_paths(pack_dir)
    is_zh = bool(p_info["is_zh"])
    env_dir = p_info["env_dir"]
    env_dir.mkdir(parents=True, exist_ok=True)
    if is_zh:
        _ensure_v7_standard_dirs(pack_dir)
    mirror_raw = os.environ.get("DISTILL_MIRROR_RAW_SOURCES", "").strip() == "1"
    existing_env_id_map = _build_sidecar_id_to_png_map(env_dir)

    preserved_items: list[dict[str, Any]] = []
    target_items: list[dict[str, Any]] = []
    for item in raw_items:
        c3 = str(item.get("cat_l3") or item.get("cate3") or "户外实拍").strip()
        if bool(item.pop("_keep_existing_order", False)) or (only_cats and not _match_category_filter(c3, _cat_fs_name(c3), only_cats)):
            preserved_items.append(item)
        else:
            target_items.append(item)

    stage_dir = env_dir / ".stage_env"
    stage_dir.mkdir(parents=True, exist_ok=True)
    try:
        by_src_group: dict[str, list[dict[str, Any]]] = defaultdict(list)
        for idx, item in enumerate(target_items):
            raw_local = str(item.pop("_local_png_path", "") or "").strip()
            src_png: Path | None = None
            if raw_local and Path(raw_local).is_file() and Path(raw_local).stat().st_size > 0:
                src_png = Path(raw_local)
            if src_png is None:
                cand_src = _resolve_pack_item_png(pack_dir, item, existing_env_id_map)
                if cand_src is not None and cand_src.is_file() and cand_src.stat().st_size > 0:
                    src_png = cand_src
            if src_png is None or not src_png.is_file():
                continue
            staged_png = stage_dir / f"src_{idx:05d}{src_png.suffix.lower() or '.jpg'}"
            _fast_move_env_file(src_png, staged_png, copy_if_outside=env_dir)
            prof = _analyze_clean_env_visual_profile(
                staged_png,
                fallback_is_indoor=bool(item.get("is_indoor")),
                fallback_title=str(item.get("title") or ""),
                cate3=str(item.get("cat_l3") or item.get("cate3") or ""),
            )
            copied = dict(item)
            copied["_staged_png"] = staged_png
            copied["_profile"] = prof
            copied["_was_flatlay_dir"] = "_平铺_" in str(src_png) or "/桌面台面/" in str(src_png).replace("\\", "/")
            sg_key = str(item.get("group_id") or item.get("scene_group_id") or "").strip() or f"RAW-{idx}"
            by_src_group[sg_key].append(copied)

        has_src_mirror = mirror_raw and any(str(x.get("_orig_src_path") or "").strip() for x in target_items)
        merged_env_dir = pack_dir.parent / MERGED_SOURCES_DIR_NAME / "env_sheets"
        if has_src_mirror:
            merged_env_dir.mkdir(parents=True, exist_ok=True)
        if only_cats:
            for c3, (_, cfs, cdir) in cat_map.items():
                if _match_category_filter(c3, cfs, only_cats):
                    if not is_zh:
                        _clean_dir_contents(env_dir / cdir)
                    elif cdir not in ("室内", "室外") and (env_dir / cdir).is_dir():
                        shutil.rmtree(env_dir / cdir, ignore_errors=True)
                    _clean_legacy_numbered_dirs(env_dir, cfs)
                    if has_src_mirror:
                        _clean_dir_contents(merged_env_dir / cdir)
        elif not is_zh:
            _clean_dir_contents(env_dir)
            if has_src_mirror:
                _clean_dir_contents(merged_env_dir)
        elif not preserved_items:
            for f_old in list(env_dir.rglob("*")):
                if f_old.is_file() and not f_old.name.startswith("._") and not f_old.is_relative_to(stage_dir):
                    f_old.unlink(missing_ok=True)

        candidate_subgroups: list[tuple[tuple[int, str, int, str, int], bool, list[dict[str, Any]]]] = []
        split_count = 0
        dropped_outliers = 0
        dropped_small_groups = 0

        for sg_key, group_items in sorted(by_src_group.items()):
            group_items.sort(key=lambda x: (int(x.get("view_index") or 1), str(x.get("id") or x.get("asset_uid") or "")))
            is_flat_group = any(
                str(x.get("placement") or "") == "flatlay"
                or str(x.get("product_mode") or "") == "object"
                or "style:flatlay_surface" in (x.get("scene_tags") or [])
                or bool(x.get("_was_flatlay_dir"))
                for x in group_items
            )
            eff_min = 1 if is_flat_group else max(1, int(min_group_views or 1))
            subgroups = _split_and_filter_homogeneous_env_subgroups(group_items, min_group_views=eff_min)
            kept_total = sum(len(s) for s in subgroups)
            if not subgroups:
                dropped_small_groups += 1
                dropped_outliers += len(group_items)
                continue
            if len(subgroups) > 1:
                split_count += 1
            dropped_outliers += max(0, len(group_items) - kept_total)
            for s_idx, sub in enumerate(subgroups):
                c3 = str(sub[0].get("cat_l3") or sub[0].get("cate3") or "户外实拍").strip()
                c_ord, c_fs, _ = cat_map.get(c3, (99, _cat_fs_name(c3), _cat_fs_name(c3)))
                candidate_subgroups.append(((c_ord, c_fs, (1 if is_flat_group else 0), sg_key, s_idx), is_flat_group, sub))

        candidate_subgroups.sort(key=lambda x: x[0])

        rebuilt_target_envs: list[dict[str, Any]] = []
        cat_wear_seq_counter: Counter[str] = Counter()
        cat_flat_seq_counter: Counter[str] = Counter()
        zh_flat_seq = 0
        max_preserved_gid = 0
        if is_zh and preserved_items:
            for pi in preserved_items:
                pfp = str(pi.get("file_path") or "").replace("\\", "/")
                m_w = re.search(r"(?:^|/)场景(\d+)-\d+\.", pfp) or re.search(r"(\d+)-\d+\.", pfp)
                if m_w:
                    zh_flat_seq = max(zh_flat_seq, int(m_w.group(1)))
                m_g = re.match(r"^env-(\d+)$", str(pi.get("group_id") or pi.get("scene_group_id") or ""))
                if m_g:
                    max_preserved_gid = max(max_preserved_gid, int(m_g.group(1)))

        for _, is_flat_group, sub in candidate_subgroups:
            c3 = str(sub[0].get("cat_l3") or sub[0].get("cate3") or "户外实拍").strip()
            _, _, cat_dir_name = cat_map.get(c3, (99, _cat_fs_name(c3), _cat_fs_name(c3)))

            group_indoor = any(bool(x["_profile"]["is_indoor"]) for x in sub)
            ltag_votes = Counter(str(x["_profile"]["lighting_tag"]) for x in sub)
            group_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else ("indoor_window" if group_indoor else "overcast_day")
            group_seating = False if is_flat_group else any(bool(x.get("has_seating")) for x in sub)

            probe_obj = dict(sub[0])
            probe_obj["is_indoor"] = group_indoor
            probe_obj["space_env"] = "indoor" if group_indoor else "outdoor"
            space_env_v7, carrier_v7, scene_usage_v7, leaf_rel, _ = _classify_v7_env_carrier_and_dir(
                probe_obj, is_flatlay=is_flat_group,
            )

            if is_zh:
                zh_flat_seq += 1
                post_seq = zh_flat_seq
                set_dir_name = f"场景{post_seq}"
                group_key_tok = f"flat_{post_seq:04d}"
                set_sub_dir = env_dir
            else:
                if is_flat_group:
                    cat_flat_seq_counter[c3] += 1
                    post_seq = cat_flat_seq_counter[c3]
                    set_dir_name = f"{cat_dir_name}_平铺_{post_seq:04d}"
                    group_key_tok = f"flat_{post_seq:04d}"
                else:
                    cat_wear_seq_counter[c3] += 1
                    post_seq = cat_wear_seq_counter[c3]
                    set_dir_name = f"{cat_dir_name}_{post_seq:04d}"
                    group_key_tok = f"wear_{post_seq:04d}"
                set_sub_dir = env_dir / cat_dir_name / set_dir_name
            set_sub_dir.mkdir(parents=True, exist_ok=True)

            raw_group_tags: list[str] = []
            for x in sub:
                for t in x.get("scene_tags") or []:
                    ts = str(t).strip()
                    if not ts or ts.lower().startswith(_V5_NOISE_TAG_PREFIXES):
                        continue
                    if group_ltag != "night_trail" and ts == "night":
                        continue
                    if group_indoor and ts == "outdoor":
                        continue
                    if (not group_indoor) and ts == "indoor":
                        continue
                    if ts not in raw_group_tags:
                        raw_group_tags.append(ts)
            head_tag = "indoor" if group_indoor else "outdoor"
            if head_tag not in raw_group_tags:
                raw_group_tags.insert(0, head_tag)
            if group_ltag == "night_trail" and "night" not in raw_group_tags:
                raw_group_tags.append("night")
            if len(raw_group_tags) == 1:
                raw_group_tags.append("daily_scene")

            total_v = len(sub)
            env_variant = "multi_angle" if total_v >= 3 else "single"
            for v_idx, row in enumerate(sub, 1):
                file_stem = (f"{set_dir_name}-{v_idx}" if is_zh else f"{set_dir_name}_{v_idx:02d}")
                out_img = set_sub_dir / f"{file_stem}.jpg"
                staged_p = Path(row["_staged_png"])
                if staged_p.suffix.lower() in (".jpg", ".jpeg"):
                    _fast_move_env_file(staged_p, out_img)
                else:
                    raw_jpg = v4_common._normalize_3_4_env_jpeg(staged_p.read_bytes(), (1536, 2048))
                    _write_bytes_atomic(out_img, raw_jpg)
                if has_src_mirror:
                    orig_src_str = str(row.get("_orig_src_path") or "").strip()
                    if orig_src_str:
                        orig_src_p = Path(orig_src_str)
                        if orig_src_p.is_file():
                            merged_set_sub = merged_env_dir / cat_dir_name / set_dir_name
                            merged_set_sub.mkdir(parents=True, exist_ok=True)
                            shutil.copy2(orig_src_p, merged_set_sub / f"{file_stem}{orig_src_p.suffix.lower()}")

                palettes, dhash_hex, green_ratio = v4_common.extract_env_features_single_pass(out_img, v_idx)
                title, env_cn = _build_clean_env_copy(
                    vidx=v_idx,
                    total_v=total_v,
                    lighting_tag=group_ltag,
                    is_indoor=group_indoor,
                    has_seating=group_seating,
                    is_flatlay=is_flat_group,
                )
                row_pitch = "high_angle_down" if is_flat_group else str(row.get("camera_pitch") or "eye_level").strip()
                row_tags = _clean_v5_scene_tags(raw_group_tags, is_flatlay_surface=is_flat_group)
                space_type, placement, suitable_zones = _infer_env_space_and_placement(
                    is_indoor=group_indoor,
                    has_seating=group_seating,
                    lighting_tag=group_ltag,
                    scene_tags=row_tags,
                    title=title,
                    cat_l3=c3,
                    camera_pitch=row_pitch,
                    src_scale=str(row.get("_src_scale") or ""),
                    is_flatlay=is_flat_group,
                )
                eff_placement = "floor_stand" if carrier_v7 == "floor_surface" else ("flatlay" if carrier_v7 in ("tabletop", "handheld_bg") else placement)
                sub_surf = _infer_v7_sub_surface(
                    {"title": title, "env_prompt_cn": env_cn, "cat_l3": c3, "scene_tags": row_tags},
                    space_env_v7,
                    carrier_v7,
                )
                meta = {
                    "id": f"env-tmp-{post_seq:03d}-{v_idx:02d}",
                    "group_id": f"env-tmp-{post_seq:03d}",
                    "view_index": v_idx,
                    "total_views": total_v,
                    "title": title,
                    "cat_l3": ("" if is_zh else c3),
                    "product_mode": ("object" if (is_flat_group or carrier_v7 != "human_space") else str(row.get("product_mode") or "wearable")),
                    "env_variant": env_variant,
                    "is_indoor": group_indoor,
                    "space_type": space_type,
                    "scene_usage": scene_usage_v7,
                    "space_env": space_env_v7,
                    "carrier_type": carrier_v7,
                    "sub_surface": sub_surf,
                    "season_tag": ("autumn_winter" if any(k in title for k in ("枯", "冬", "雪", "荒漠")) else ("spring_summer" if green_ratio > 0.30 else "all_season")),
                    "placement": eff_placement,
                    "has_seating": group_seating,
                    "lighting_tag": group_ltag,
                    "camera_pitch": row_pitch,
                    "style_vibe": infer_style_vibe(
                        {"style_vibe": row.get("style_vibe"), "title": title, "env_prompt_cn": env_cn, "scene_tags": row_tags},
                        is_indoor=group_indoor,
                        carrier_type=carrier_v7,
                        space_type=space_type,
                        cat_l3=c3,
                    ),
                    "camera_height_mode": infer_camera_height_mode(
                        {"camera_height_mode": row.get("camera_height_mode"), "title": title, "env_prompt_cn": env_cn},
                        camera_pitch=row_pitch,
                        placement=eff_placement,
                        carrier_type=carrier_v7,
                    ),
                    **measure_env_composition(
                        {"floor_y": row.get("floor_y"), "composition_cn": row.get("composition_cn")},
                        out_img,
                        carrier_type=carrier_v7,
                        space_env=space_env_v7,
                    ),
                    "dhash": dhash_hex,
                    "green_foliage_ratio": green_ratio,
                    "suitable_zones": suitable_zones,
                    "scene_tags": row_tags,
                    "palettes": palettes,
                    "env_prompt_cn": env_cn,
                    "_group_key": f"{scene_usage_v7}/{group_key_tok}",
                    "_out_png_path": str(out_img),
                    "_orig_src_path": str(row.get("_orig_src_path") or "").strip(),
                    "_raw_cat_l3": c3,
                }
                rebuilt_target_envs.append(meta)
    finally:
        shutil.rmtree(stage_dir, ignore_errors=True)

    if is_zh and preserved_items:
        # 中文增量模式：存量组号与 file_path 原样保序不变，仅对新增小组从 max_preserved_gid + 1 顺延追加
        sgid_map_inc: dict[str, str] = {}
        grp_seq = max_preserved_gid
        deferred_scene_entries: dict[str, Any] = {}
        rebuilt_sorted = sorted(
            rebuilt_target_envs,
            key=lambda x: (
                *_extract_cat_sort_meta(x, cat_map)[:2],
                1 if ("_平铺_" in str(x.get("_group_key") or x.get("_out_png_path") or "") or x.get("placement") == "flatlay") else 0,
                _extract_cat_sort_meta(x, cat_map)[2],
                int(x.get("view_index") or 1),
            ),
        )
        final_new_envs: list[dict[str, Any]] = []
        for item in rebuilt_sorted:
            _, cdir, cseq = _extract_cat_sort_meta(item, cat_map)
            raw_g = str(item.pop("_group_key", "") or item.get("group_id") or item.get("scene_group_id") or cseq)
            g_key = f"{cdir}:{raw_g}"
            if g_key not in sgid_map_inc:
                grp_seq += 1
                sgid_map_inc[g_key] = f"env-{grp_seq:03d}"
            new_gid = sgid_map_inc[g_key]
            vidx = int(item.get("view_index") or 1)
            new_eid = f"{new_gid}-{vidx:02d}"

            out_png_str = str(item.pop("_out_png_path", "") or "").strip()
            orig_src_path_tmp = str(item.pop("_orig_src_path", "") or "").strip()
            raw_cat_tmp = str(item.pop("_raw_cat_l3", "") or item.get("cat_l3") or "").strip()
            item.pop("_local_png_path", None)
            target_png = Path(out_png_str) if out_png_str and Path(out_png_str).is_file() else _resolve_pack_item_png(pack_dir, item, existing_env_id_map)
            for drop_k in ("_src_scale", "_was_flatlay_dir", "seq", "total_views_in_group", "slot", "source_shot_scale", "source_person_area_ratio", "relative_path", "photographer_v2_env", "file_url", "object_key"):
                item.pop(drop_k, None)

            sc_u, sp_env, sea_t = _infer_v6_env_3dim(item)
            item["id"] = new_eid
            item["group_id"] = new_gid
            item["asset_uid"] = f"env:{new_eid}"
            item["scene_group_id"] = new_gid
            item["scene_usage"] = str(item.get("scene_usage") or sc_u)
            item["space_env"] = str(item.get("space_env") or sp_env)
            item["carrier_type"] = str(item.get("carrier_type") or ("tabletop" if item["scene_usage"] == "still" else "human_space"))
            if item["carrier_type"] == "tabletop" and not str(item.get("sub_surface") or "").strip():
                item["sub_surface"] = _infer_v7_sub_surface(item, item["space_env"], item["carrier_type"])
            item["season_tag"] = sea_t
            item["asset_status"] = str(item.get("asset_status") or "active")
            if target_png and target_png.is_file() and target_png.is_relative_to(pack_dir):
                item["file_path"] = target_png.relative_to(pack_dir).as_posix()
                if record_deferred_cache_dir is not None and orig_src_path_tmp:
                    rel_scene = str(target_png.relative_to(pack_dir))
                    esha = hashlib.sha1(target_png.read_bytes()).hexdigest()[:16]
                    deferred_scene_entries[rel_scene] = {
                        "src_img": orig_src_path_tmp,
                        "esha": esha,
                        "cat_l3": raw_cat_tmp,
                        "is_indoor": bool(item.get("is_indoor")),
                        "lighting_tag": str(item.get("lighting_tag") or ""),
                    }
            final_new_envs.append(item)

        combined_envs = preserved_items + final_new_envs
        if env_dir.is_dir():
            for junk in list(env_dir.rglob("*.json")) + list(env_dir.rglob("*.txt")):
                if junk.is_file() and not junk.name.startswith("._"):
                    junk.unlink(missing_ok=True)
        _prune_nonstandard_v7_dirs(pack_dir)
        v4_common.save_json_atomic(p_info["env_index"], combined_envs)
        if p_info["env_index_legacy"].is_file() and p_info["env_index_legacy"] != p_info["env_index"]:
            p_info["env_index_legacy"].unlink(missing_ok=True)
        if record_deferred_cache_dir is not None and deferred_scene_entries:
            _update_deferred_vlm_manifest(record_deferred_cache_dir, "scenes", deferred_scene_entries)
        _ensure_lighting_rules_cover_envs(pack_dir, combined_envs)
        return combined_envs, {
            "input_env_count": len(target_items),
            "output_env_count": len(final_new_envs),
            "total_env_count": len(combined_envs),
            "total_scene_groups": len({e.get("group_id") or e.get("scene_group_id") for e in combined_envs}),
            "split_groups_count": split_count,
            "dropped_small_groups_count": dropped_small_groups,
            "dropped_outlier_views_count": dropped_outliers,
            "min_group_views": min_group_views,
        }

    combined_envs = preserved_items + rebuilt_target_envs
    combined_envs.sort(
        key=lambda x: (
            *_extract_cat_sort_meta(x, cat_map)[:2],
            1 if ("_平铺_" in str(x.get("_group_key") or x.get("_out_png_path") or "") or x.get("placement") == "flatlay") else 0,
            _extract_cat_sort_meta(x, cat_map)[2],
            int(x.get("view_index") or 1),
        )
    )
    sgid_map: dict[tuple[str, str], str] = {}
    grp_seq = 0
    deferred_scene_entries: dict[str, Any] = {}
    for item in combined_envs:
        _, cdir, cseq = _extract_cat_sort_meta(item, cat_map)
        raw_g = str(item.pop("_group_key", "") or item.get("group_id") or item.get("scene_group_id") or cseq)
        g_key = (cdir, raw_g)
        if g_key not in sgid_map:
            grp_seq += 1
            sgid_map[g_key] = f"env-{grp_seq:03d}"
        new_gid = sgid_map[g_key]
        vidx = int(item.get("view_index") or 1)
        new_eid = f"{new_gid}-{vidx:02d}"

        out_png_str = str(item.pop("_out_png_path", "") or "").strip()
        orig_src_path_tmp = str(item.pop("_orig_src_path", "") or "").strip()
        raw_cat_tmp = str(item.pop("_raw_cat_l3", "") or item.get("cat_l3") or "").strip()
        item.pop("_local_png_path", None)
        target_png = Path(out_png_str) if out_png_str and Path(out_png_str).is_file() else _resolve_pack_item_png(pack_dir, item, existing_env_id_map)
        item.pop("_src_scale", None)
        item.pop("_was_flatlay_dir", None)
        item.pop("seq", None)
        item.pop("total_views_in_group", None)
        item.pop("slot", None)
        item.pop("source_shot_scale", None)
        item.pop("source_person_area_ratio", None)
        item.pop("relative_path", None)
        item.pop("photographer_v2_env", None)
        item.pop("file_url", None)
        item.pop("object_key", None)

        sc_u, sp_env, sea_t = _infer_v6_env_3dim(item)
        item["id"] = new_eid
        item["group_id"] = new_gid
        item["asset_uid"] = f"env:{new_eid}"
        item["scene_group_id"] = new_gid
        item["scene_usage"] = str(item.get("scene_usage") or sc_u)
        item["space_env"] = str(item.get("space_env") or sp_env)
        item["carrier_type"] = str(item.get("carrier_type") or ("tabletop" if item["scene_usage"] == "still" else "human_space"))
        if item["carrier_type"] == "tabletop" and not str(item.get("sub_surface") or "").strip():
            item["sub_surface"] = _infer_v7_sub_surface(item, item["space_env"], item["carrier_type"])
        item["season_tag"] = sea_t
        item["asset_status"] = str(item.get("asset_status") or "active")
        if target_png and target_png.is_file() and target_png.is_relative_to(pack_dir):
            item["file_path"] = target_png.relative_to(pack_dir).as_posix()
        if target_png and target_png.is_file():
            meta_p = target_png.with_suffix(".json")
            if not is_zh:
                v4_common.save_json_atomic(meta_p, item)
                meta_p.with_suffix(".txt").unlink(missing_ok=True)
            if record_deferred_cache_dir is not None and orig_src_path_tmp and target_png.is_relative_to(pack_dir):
                rel_scene = str(target_png.relative_to(pack_dir))
                esha = hashlib.sha1(target_png.read_bytes()).hexdigest()[:16]
                deferred_scene_entries[rel_scene] = {
                    "src_img": orig_src_path_tmp,
                    "esha": esha,
                    "cat_l3": raw_cat_tmp,
                    "is_indoor": bool(item.get("is_indoor")),
                    "lighting_tag": str(item.get("lighting_tag") or ""),
                }

    if is_zh and env_dir.is_dir():
        for junk in list(env_dir.rglob("*.json")) + list(env_dir.rglob("*.txt")):
            if junk.is_file() and not junk.name.startswith("._"):
                junk.unlink(missing_ok=True)
        _prune_nonstandard_v7_dirs(pack_dir)
    v4_common.save_json_atomic(p_info["env_index"], combined_envs)
    if is_zh and p_info["env_index_legacy"].is_file() and p_info["env_index_legacy"] != p_info["env_index"]:
        p_info["env_index_legacy"].unlink(missing_ok=True)
    if record_deferred_cache_dir is not None and deferred_scene_entries:
        _update_deferred_vlm_manifest(record_deferred_cache_dir, "scenes", deferred_scene_entries)
    _ensure_lighting_rules_cover_envs(pack_dir, combined_envs)
    report = {
        "input_env_count": len(target_items),
        "output_env_count": len(rebuilt_target_envs),
        "total_env_count": len(combined_envs),
        "total_scene_groups": len({e["group_id"] for e in combined_envs}),
        "split_groups_count": split_count,
        "dropped_small_groups_count": dropped_small_groups,
        "dropped_outlier_views_count": dropped_outliers,
        "min_group_views": min_group_views,
    }
    return combined_envs, report


def reorganize_existing_env_groups(out_dir: Path, min_group_views: int = 3) -> dict[str, Any]:
    """对已清洗产出的空镜目录执行离线同质子簇拆组与 >= 3 视角净度重整（禁用 1/2 视角残组，兼容中文与旧版目录）。"""
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    env_idx_p = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    if not env_idx_p.is_file():
        raise FileNotFoundError(f"未找到 {env_idx_p.name}: {env_idx_p}")
    raw_envs = json.loads(env_idx_p.read_text(encoding="utf-8"))
    cats = sorted({str(x.get("cat_l3") or x.get("cate3") or "").strip() for x in raw_envs if (x.get("cat_l3") or x.get("cate3"))})
    fake_posts = [{"cate3": c} for c in cats]
    cat_map = _build_category_order_map(fake_posts, all_categories=cats)
    envs, report = _rebuild_homogeneous_env_groups(
        pack_dir=pack_dir,
        raw_items=raw_envs,
        cat_map=cat_map,
        min_group_views=min_group_views,
        only_cats=None,
    )
    manifest = refresh_v4_manifest(out_dir)
    validation = validate_dynamic_pack(out_dir)
    return {
        "out_dir": str(out_dir),
        "reorganize_report": report,
        "manifest_stats": manifest.get("stats", {}),
        "validation": validation,
    }


def distill_dynamic_scenes(
    posts: list[dict[str, Any]],
    out_dir: Path,
    h3_url: str = "http://127.0.0.1:6006",
    vlm_bridge_url: str = "http://127.0.0.1:16008",
    max_scene_posts: int = 0,
    min_views_per_post: int = 3,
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
    allow_all_valid: bool = False,
) -> list[dict[str, Any]]:
    """
    从输入实拍帖中动态提取同质多视角空镜：
    - 默认仅收录 >= 3 张合规图的帖子（min_views_per_post=3），从源头拦截 1/2 视角残帖不烧云算力；
    - 出图后自动按室内/户外与昼夜光影切分子簇，剔除异景杂图与不足 min_views_per_post 张的残组。
    """
    env_min_override = os.environ.get("MIN_SCENE_GROUP_VIEWS", "").strip()
    if env_min_override.isdigit() and int(env_min_override) >= 1 and min_views_per_post == 3:
        min_views_per_post = int(env_min_override)
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    env_dir = p_info["env_dir"]
    env_dir.mkdir(parents=True, exist_ok=True)
    cat_map = _build_category_order_map(posts, all_categories=all_categories)

    prev_envs: list[dict[str, Any]] = []
    append_only = is_zh and os.environ.get("DISTILL_APPEND_ONLY", "").strip() == "1"
    if incremental_cats or append_only:
        idx_file = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
        if idx_file.is_file():
            try:
                old_list = json.loads(idx_file.read_text(encoding="utf-8"))
                for x in old_list:
                    if not isinstance(x, dict):
                        continue
                    c3_x = str(x.get("cat_l3") or x.get("cate3") or "")
                    if append_only or (not incremental_cats) or (
                        not _match_category_filter(c3_x, _cat_fs_name(c3_x), incremental_cats)
                    ):
                        x_keep = dict(x)
                        x_keep["_keep_existing_order"] = True
                        prev_envs.append(x_keep)
            except Exception:
                prev_envs = []
        if is_zh:
            # v7.3 极简直铺模式：存量文件保留不动，仅避免误删其它类目或前序微批
            pass
            pass
    else:
        if not repair_broken:
            _clean_dir_contents(env_dir)

    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    vlm_online = (not dry_run) and (not defer_vlm) and _check_http_health(vlm_bridge_url, timeout=2.0)
    edit_pool = _build_dual_edit_pool(h3_url, co_edit_url, h3_concurrency, co_concurrency, dry_run)
    h3_engine_env = _probe_h3_engine(",".join(edit_pool.h3_urls) or h3_url) if (not dry_run and (edit_pool.h3_urls or h3_url)) else ""
    fast_vision_only_env = (h3_engine_env == "fast_vision_pro6000") and not edit_pool.co_url

    # 按三级类目轮询收集两路场景：
    # 1) 穿戴上身套景：真人实景（allow_all_valid 下放宽主体占比至 <=0.90、文字数 <=9，仍拦截纯白底棚拍）
    # 2) 平铺底板空镜：valid flatlay_still，单帖 1 张起即可独立保留为平铺底板（同样拦截纯白底棚拍）
    max_fg_cap = 0.90 if allow_all_valid else 0.75
    max_text_cap = 9 if allow_all_valid else 3

    def _is_pure_white_studio_bg(im: dict[str, Any]) -> bool:
        if bool(im.get("is_white_studio")):
            tags_set = {str(t).strip().lower() for t in (im.get("scene_tags") or [])}
            if not (tags_set & {"outdoor", "park", "street", "wood", "tabletop", "floor_surface", "forest", "camp", "waterfront"}):
                return True
        colors = im.get("colors") or {}
        if isinstance(colors, dict) and colors.get("bg_upper") and colors.get("bg_side") and colors.get("bg_lower"):
            if all(sum(int(str(colors[k]).lstrip("#")[i : i + 2], 16) for i in (0, 2, 4)) / 3.0 >= 244.0 for k in ("bg_upper", "bg_side", "bg_lower") if len(str(colors[k]).lstrip("#")) == 6):
                tags_set = {str(t).strip().lower() for t in (im.get("scene_tags") or [])}
                if not (tags_set & {"outdoor", "park", "street", "indoor", "wood", "tabletop", "floor_surface", "forest", "camp", "waterfront"}):
                    return True
        return False

    def _is_wearon_env_source(im: dict[str, Any], product_mode: str = "wearable") -> bool:
        if str(im.get("style_kind") or "") == "flatlay_still":
            return False
        if _is_pure_white_studio_bg(im):
            return False
        sc = str(im.get("shot_scale") or "").upper()
        area_ratio = float(im.get("person_area_ratio") or 0.0)
        fg_ratio = float(im.get("fg_area_ratio") or 0.0)
        if sc in ("MACRO_DETAIL", "HEAD_CLOSEUP") and max(area_ratio, fg_ratio) > max_fg_cap:
            return False
        if max(area_ratio, fg_ratio) > max_fg_cap:
            return False
        return int(im.get("meaningful_text_count") or 0) <= max_text_cap

    def _is_flatlay_env_source(im: dict[str, Any]) -> bool:
        if str(im.get("style_kind") or "") != "flatlay_still":
            return False
        if _is_pure_white_studio_bg(im):
            return False
        if int(im.get("meaningful_text_count") or 0) > max_text_cap:
            return False
        fg = float(im.get("fg_area_ratio") or 0.0)
        if allow_all_valid:
            return (0.0 <= fg <= max_fg_cap) or ("fg_area_ratio" not in im)
        return (0.03 <= fg <= max_fg_cap) or ("fg_area_ratio" not in im)

    by_cat_wear: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_cat_flat: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for post in posts:
        if (not allow_all_valid) and bool(post.get("_skip_env")):
            continue
        pmode = str(post.get("product_mode") or "wearable")
        wear_imgs = [im for im in post["images"] if (allow_all_valid or (not bool(im.get("_skip_env_view")))) and _is_wearon_env_source(im, product_mode=pmode)]
        if min_views_per_post > 1 and wear_imgs:
            # 源头按 (是否室内, 白昼/夜晚) 同质预分桶，剔除拆组后必定不足 min_views_per_post 的伪多图帖
            homo_buckets: dict[tuple[bool, str], list[dict[str, Any]]] = defaultdict(list)
            for im in wear_imgs:
                ltag_w = str(im.get("lighting_tag") or "").strip().lower()
                has_lw = "mean_luma" in im and im.get("mean_luma") is not None
                is_night_w = (ltag_w == "night_trail") or (has_lw and float(im.get("mean_luma") or 128.0) < 72.0)
                homo_buckets[(bool(im.get("is_indoor")), "night" if is_night_w else "daylight")].append(im)
            keep_ids = {
                id(x)
                for grp in homo_buckets.values()
                if len(grp) >= min_views_per_post
                for x in grp
            }
            wear_imgs = [im for im in wear_imgs if id(im) in keep_ids]
        if len(wear_imgs) >= min_views_per_post:
            fp = dict(post)
            fp["images"] = wear_imgs
            fp["_is_flatlay_surface_group"] = False
            by_cat_wear[post["cate3"]].append(fp)
        flat_imgs = [im for im in post["images"] if (allow_all_valid or (not bool(im.get("_skip_env_view")))) and _is_flatlay_env_source(im)]
        if flat_imgs:
            fp2 = dict(post)
            fp2["images"] = flat_imgs
            fp2["_is_flatlay_surface_group"] = True
            by_cat_flat[post["cate3"]].append(fp2)

    for c in by_cat_wear:
        by_cat_wear[c].sort(key=lambda p: len(p["images"]), reverse=True)
    for c in by_cat_flat:
        by_cat_flat[c].sort(key=lambda p: len(p["images"]), reverse=True)

    selected_posts: list[dict[str, Any]] = []
    for bucket_map, quota_cap in ((by_cat_wear, max_scene_posts), (by_cat_flat, max_scene_posts)):
        cat_names = sorted(bucket_map.keys())
        taken = 0
        idx = 0
        while True:
            added = False
            for c in cat_names:
                if quota_cap > 0 and taken >= quota_cap:
                    break
                if idx < len(bucket_map[c]):
                    selected_posts.append(bucket_map[c][idx])
                    taken += 1
                    added = True
            if not added or (quota_cap > 0 and taken >= quota_cap):
                break
            idx += 1

    # 入选套图严格按「类目正序 → 上身套景优先于平铺底板 → 帖顺序/优质优先 → 帖名自然数序」正序排列
    selected_posts.sort(
        key=lambda p: (
            cat_map.get(p["cate3"], (999, _cat_fs_name(p["cate3"]), _cat_fs_name(p["cate3"])))[0],
            1 if p.get("_is_flatlay_surface_group") else 0,
            int(p.get("post_order") or 0),
            v4_common.tier_sort_rank(str(p.get("tier") or "")),
            v4_common.natural_sort_key(p.get("post_id") or ""),
        )
    )

    flat_jobs: list[dict[str, Any]] = []
    cat_wear_seq_counter: Counter[str] = Counter()
    cat_flat_seq_counter: Counter[str] = Counter()

    for g_idx, post in enumerate(selected_posts, 1):
        is_flat_grp = bool(post.get("_is_flatlay_surface_group"))
        sgid = f"env-{g_idx:03d}"
        cate3 = post["cate3"]
        cat_order, _, cat_dir_name = cat_map.get(cate3, (99, _cat_fs_name(cate3), _cat_fs_name(cate3)))
        if is_flat_grp:
            cat_flat_seq_counter[cate3] += 1
            post_seq = cat_flat_seq_counter[cate3]
            set_dir_name = f"{cat_dir_name}_平铺_{post_seq:04d}"
        else:
            cat_wear_seq_counter[cate3] += 1
            post_seq = cat_wear_seq_counter[cate3]
            set_dir_name = f"{cat_dir_name}_{post_seq:04d}"

        imgs = post["images"]
        ltag_votes = Counter(im["lighting_tag"] for im in imgs)
        group_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else "overcast_day"
        group_indoor = any(im["is_indoor"] for im in imgs)
        group_seating = False if is_flat_grp else any(im["has_seating"] for im in imgs)
        group_tags: list[str] = []
        for im in imgs:
            for t in im.get("scene_tags") or []:
                if group_ltag != "night_trail" and t == "night":
                    continue
                if t not in group_tags:
                    group_tags.append(t)
        if not group_tags:
            group_tags = ["indoor", "daily_scene"] if group_indoor else ["outdoor", "daily_scene"]

        total_v = len(imgs)
        for v_idx, im in enumerate(imgs, 1):
            file_stem = f"{set_dir_name}_{v_idx:02d}"
            flat_jobs.append({
                "sgid": sgid,
                "eid": f"{sgid}-{v_idx:02d}",
                "v_idx": v_idx,
                "total_v": total_v,
                "post": post,
                "im": im,
                "cat_order": cat_order,
                "cat_dir_name": cat_dir_name,
                "post_seq": post_seq,
                "set_dir_name": set_dir_name,
                "file_stem": file_stem,
                "lighting_tag": group_ltag,
                "is_indoor": group_indoor,
                "has_seating": group_seating,
                "is_flatlay": is_flat_grp,
                "scene_tags": group_tags or ["outdoor", "daily_scene"],
            })

    def _run_env(job: dict[str, Any]) -> dict[str, Any]:
        eid = job["eid"]
        sgid = job["sgid"]
        vidx = job["v_idx"]
        total_v = job["total_v"]
        post = job["post"]
        im = job["im"]
        is_flat_grp = bool(job.get("is_flatlay"))
        cat_dir_name = job["cat_dir_name"]
        set_dir_name = job["set_dir_name"]
        file_stem = job["file_stem"]
        src_img = Path(im["path"])
        set_sub_dir = env_dir / cat_dir_name / set_dir_name
        set_sub_dir.mkdir(parents=True, exist_ok=True)
        out_img = set_sub_dir / f"{file_stem}.jpg"
        legacy_out_png = set_sub_dir / f"{file_stem}.png"

        if not dry_run and _is_stale_dryrun_asset(out_img):
            out_img.unlink(missing_ok=True)
        if not dry_run and _is_stale_dryrun_asset(legacy_out_png):
            legacy_out_png.unlink(missing_ok=True)
        if (not out_img.is_file()) and legacy_out_png.is_file():
            conv_bytes = v4_common._normalize_3_4_env_jpeg(legacy_out_png.read_bytes(), (1536, 2048))
            _write_bytes_atomic(out_img, conv_bytes)
            legacy_out_png.unlink(missing_ok=True)

        csha = _get_file_content_sha16(src_img)
        cache_jpg = cache_dir / f"v40_env_c_{csha}.jpg"
        legacy_cache_png = cache_dir / f"v40_env_c_{csha}.png"
        sha = hashlib.sha1(f"{src_img}|v40_dynamic_env".encode("utf-8")).hexdigest()[:16]
        legacy_path_jpg = cache_dir / f"v40_env_{sha}.jpg"
        legacy_path_png = cache_dir / f"v40_env_{sha}.png"

        if repair_broken and (not dry_run) and out_img.is_file():
            env_existing_ok, _ = _check_env_sheet_purity(
                out_img.read_bytes(),
                expect_indoor=bool(job.get("is_indoor")),
                lighting_tag=str(job.get("lighting_tag") or ""),
            )
            if not env_existing_ok:
                out_img.unlink(missing_ok=True)
                for stale_cp in (cache_jpg, legacy_cache_png, legacy_path_jpg, legacy_path_png):
                    stale_cp.unlink(missing_ok=True)

        if not out_img.is_file():
            if dry_run:
                with Image.open(src_img) as raw_im:
                    raw_im.convert("RGB").resize((768, 1024), PIL_BILINEAR).save(
                        out_img, format="JPEG", quality=92, subsampling=0, optimize=True
                    )
            else:
                cache_hit = False
                for cand_cp in (cache_jpg, legacy_path_jpg, legacy_cache_png, legacy_path_png):
                    if cand_cp.is_file() and cand_cp.stat().st_size > 20_000:
                        cached_bytes = cand_cp.read_bytes()
                        env_ok, _ = _check_env_sheet_purity(
                            cached_bytes,
                            expect_indoor=bool(job.get("is_indoor")),
                            lighting_tag=str(job.get("lighting_tag") or ""),
                        )
                        if env_ok:
                            norm_jpg = v4_common._normalize_3_4_env_jpeg(cached_bytes, (1536, 2048))
                            _write_bytes_atomic(cache_jpg, norm_jpg)
                            shutil.copy2(cache_jpg, out_img)
                            cache_hit = True
                            break
                        cand_cp.unlink(missing_ok=True)
                if not cache_hit:
                    is_still_grp = bool(is_flat_grp) or str(post.get("product_mode") or "") == "object"
                    if is_still_grp:
                        prompt_en = (
                            "[STILLLIFE_TABLETOP] Edit <Picture 1> into a realistic still-life placement background matching the exact lighting and camera perspective of <Picture 1>. "
                            "Remove the primary hero product and any human hand cleanly; if resting on a table/desk with plain ambient items, keep the table and de-branded blank ambient surfaces without inventing new objects or keeping brand text. "
                            "Single continuous 3:4 full-frame photograph, ZERO white border strips."
                        )
                    else:
                        prompt_en = (
                            "Clean and de-clutter <Picture 1> into a pure empty architectural/outdoor background photograph matching the exact lighting, color temperature, and camera perspective of <Picture 1>. "
                            "COMPLETELY REMOVE all people, faces, hands, shoes, clothes, bags, products, text, stickers, and borders, naturally inpainting the underlying floor/ground/wall textures. "
                            "Single continuous 3:4 full-frame empty photograph, ZERO white color-bar strips."
                        )
                    raw = b""
                    last_env_err = "unknown"
                    max_env_attempts = 1 if fast_vision_only_env else 3
                    for attempt in range(max_env_attempts):
                        attempt_prompt = prompt_en
                        if attempt > 0:
                            attempt_prompt += f" CRITICAL CLEANUP ({last_env_err}): completely remove ALL leftover foreground product/people/hands/text and white border bars."
                        try:
                            cand, _ = edit_pool.edit(
                                attempt_prompt,
                                [src_img],
                                width=1536,
                                height=2048,
                                seed=42 + attempt,
                                min_generation_area=1024,
                                bridge_mode="env_edit",
                                resolution="2K",
                                extra_fields={
                                    "mode": "env_edit",
                                    "expect_indoor": ("1" if job.get("is_indoor") else "0"),
                                    "lighting_tag": str(job.get("lighting_tag") or ""),
                                    "stilllife_mode": ("auto" if is_still_grp else ""),
                                    "skip_vlm": ("1" if defer_vlm else "0"),
                                    "allow_large_fg": ("1" if allow_all_valid else "0"),
                                },
                            )
                        except Exception as edit_exc:
                            if _is_unrecoverable_job_error(str(edit_exc)):
                                raise
                            last_env_err = f"edit_err:{edit_exc}"
                            continue
                        cand = v4_common._normalize_3_4_env_jpeg(cand, (1536, 2048))
                        env_ok, last_env_err = _check_env_sheet_purity(
                            cand,
                            expect_indoor=bool(job.get("is_indoor")),
                            lighting_tag=str(job.get("lighting_tag") or ""),
                        )
                        if not env_ok:
                            continue
                        if vlm_online and (not fast_vision_only_env):
                            v_ok, v_reason = _verify_env_sheet_vlm(cand, vlm_bridge_url)
                            if not v_ok:
                                last_env_err = f"vlm:{v_reason or 'residual_subject'}"
                                continue
                        raw = cand
                        break
                    if not raw:
                        raise RuntimeError(f"env sheet gate failed after {max_env_attempts} attempts ({last_env_err}) for {src_img.name}")
                    _write_bytes_atomic(cache_jpg, raw)
                    shutil.copy2(cache_jpg, out_img)

        src_scale = str(im.get("shot_scale") or "THREE_QUARTER").strip().upper()
        cam_pitch = "high_angle_down" if is_flat_grp else _compute_image_camera_pitch(im)
        shot_tags = _clean_v5_scene_tags(job["scene_tags"] or [], is_flatlay_surface=is_flat_grp)

        palettes, dhash_hex, green_ratio = v4_common.extract_env_features_single_pass(out_img, vidx)
        title, env_cn = _build_clean_env_copy(
            vidx=vidx,
            total_v=total_v,
            lighting_tag=job["lighting_tag"],
            is_indoor=job["is_indoor"],
            has_seating=job["has_seating"],
            is_flatlay=is_flat_grp,
        )
        space_type, placement, suitable_zones = _infer_env_space_and_placement(
            is_indoor=job["is_indoor"],
            has_seating=job["has_seating"],
            lighting_tag=job["lighting_tag"],
            scene_tags=shot_tags,
            title=title,
            cat_l3=post["cate3"],
            camera_pitch=cam_pitch,
            src_scale=src_scale,
            is_flatlay=is_flat_grp,
        )
        meta = {
            "id": eid,
            "group_id": sgid,
            "view_index": vidx,
            "total_views": total_v,
            "title": title,
            "cat_l3": post["cate3"],
            "product_mode": ("object" if is_flat_grp else post["product_mode"]),
            "env_variant": ("single" if total_v < 3 else "multi_angle"),
            "is_indoor": job["is_indoor"],
            "space_type": space_type,
            "placement": placement,
            "has_seating": job["has_seating"],
            "lighting_tag": job["lighting_tag"],
            "camera_pitch": cam_pitch,
            "dhash": dhash_hex,
            "green_foliage_ratio": green_ratio,
            "suitable_zones": suitable_zones,
            "scene_tags": shot_tags,
            "palettes": palettes,
            "env_prompt_cn": env_cn,
        }
        v4_common.save_json_atomic(out_img.with_suffix(".json"), meta)
        out_img.with_suffix(".txt").unlink(missing_ok=True)
        # 仅在内存中携带图像路径供 _rebuild_homogeneous_env_groups 重排定位，绝不写入任何 JSON
        res_item = dict(meta)
        res_item["_local_png_path"] = str(out_img)
        res_item["_src_scale"] = src_scale
        res_item["_orig_src_path"] = str(src_img)
        return res_item

    envs = _run_concurrent_jobs_with_retry(
        "scenes",
        flat_jobs,
        _run_env,
        concurrency=concurrency,
        failed_log_path=cache_dir / "failed_jobs.jsonl",
        dry_run=dry_run,
        task_logger=task_logger,
    )

    combined_input = prev_envs + envs
    envs, _reorg_report = _rebuild_homogeneous_env_groups(
        pack_dir=pack_dir,
        raw_items=combined_input,
        cat_map=cat_map,
        min_group_views=max(1, min_views_per_post),
        only_cats=incremental_cats,
        record_deferred_cache_dir=(cache_dir if defer_vlm else None),
    )
    return envs


