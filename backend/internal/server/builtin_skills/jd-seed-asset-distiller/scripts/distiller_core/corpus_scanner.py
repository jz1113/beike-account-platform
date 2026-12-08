"""jd-seed-asset-distiller core module: corpus_scanner"""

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

def _detect_collage(img: Image.Image) -> bool:
    """检测自然实拍图/空镜的纯色分割条（带双侧反差校验，防雪地/白墙/线稿误判）或无白边无缝拼接拼图。"""
    arr = np.asarray(img.convert("RGB").resize((360, 480), PIL_BILINEAR), dtype=np.float32)
    gray = arr.mean(axis=2)
    h, w = gray.shape
    overall_white = float((gray >= 238).mean())

    # 1) 高对比度纯白/纯黑/纯色分割线（1/3、1/2、2/3 横竖通栏，必须与两侧图像均存在 >=12 灰度阶跃反差）
    for frac in (1.0 / 3.0, 0.5, 2.0 / 3.0):
        r = int(round(h * frac))
        r0, r1 = max(4, r - 2), min(h - 4, r + 3)
        h_band = gray[r0:r1, :]
        up_mean = float(gray[max(0, r0 - 5) : r0, :].mean())
        dn_mean = float(gray[r1 : min(h, r1 + 5), :].mean())
        b_mean = float(h_band.mean())
        has_contrast = abs(b_mean - up_mean) > 12.0 and abs(b_mean - dn_mean) > 12.0
        if overall_white < 0.78 and has_contrast and (float(np.mean(h_band > 245)) > 0.96 or float(np.mean(h_band < 10)) > 0.96):
            return True
        if h_band.shape[0] > 0 and float(h_band.std(axis=1).min()) < 2.2 and has_contrast:
            return True

        c = int(round(w * frac))
        c0, c1 = max(4, c - 2), min(w - 4, c + 3)
        v_band = gray[:, c0:c1]
        lf_mean = float(gray[:, max(0, c0 - 5) : c0].mean())
        rt_mean = float(gray[:, c1 : min(w, c1 + 5)].mean())
        vb_mean = float(v_band.mean())
        has_v_contrast = abs(vb_mean - lf_mean) > 12.0 and abs(vb_mean - rt_mean) > 12.0
        if overall_white < 0.78 and has_v_contrast and (float(np.mean(v_band > 245)) > 0.96 or float(np.mean(v_band < 10)) > 0.96):
            return True
        if v_band.shape[1] > 0 and float(v_band.std(axis=0).min()) < 2.2 and has_v_contrast:
            return True

    # 2) 中缝竖向无缝拼接阶跃（左右二分 / 左1右2）
    c_mid = w // 2
    for dc in range(-4, 5):
        c = c_mid + dc
        if c < 4 or c > w - 4:
            continue
        seam = np.abs(arr[:, c, :] - arr[:, c - 1, :]).mean(axis=1)
        nb = 0.5 * (
            np.abs(arr[:, c - 1, :] - arr[:, c - 3, :]).mean(axis=1)
            + np.abs(arr[:, c + 2, :] - arr[:, c, :]).mean(axis=1)
        ) + 1.5
        ratio = float(seam.mean() / nb.mean())
        sharp_frac = float(np.mean((seam > 14.0) & (seam > 2.2 * nb)))
        if ratio > 2.15 and sharp_frac > 0.42:
            return True

    # 3) 中缝横向无缝拼接阶跃（全幅上下 / 左半 / 右半）
    r_mid = h // 2
    for dr in range(-4, 5):
        r = r_mid + dr
        if r < 4 or r > h - 4:
            continue
        for x0, x1 in ((0, w), (0, w // 2), (w // 2, w)):
            seam = np.abs(arr[r, x0:x1, :] - arr[r - 1, x0:x1, :]).mean(axis=1)
            nb = 0.5 * (
                np.abs(arr[r - 1, x0:x1, :] - arr[r - 3, x0:x1, :]).mean(axis=1)
                + np.abs(arr[r + 2, x0:x1, :] - arr[r, x0:x1, :]).mean(axis=1)
            ) + 1.5
            ratio = float(seam.mean() / nb.mean())
            sharp_frac = float(np.mean((seam > 14.0) & (seam > 2.2 * nb)))
            if ratio > 2.35 and sharp_frac > 0.48:
                return True

    return False


def _extract_image_visual_stats(img_p: Path) -> dict[str, Any]:
    """用 Pillow + numpy 提取基础视觉指标、EXIF 焦段/光圈、空间网格向量与区域主色 HEX。"""
    with Image.open(img_p) as raw_im:
        w, h = raw_im.size
        sharp = _compute_sharpness(raw_im)
        is_collage = _detect_collage(raw_im)

        focal_mm = 0.0
        f_num = 0.0
        try:
            exif = raw_im.getexif()
            if exif:
                raw_35 = exif.get(41989) or exif.get(37386)
                if raw_35 is not None:
                    focal_mm = float(raw_35)
                raw_fn = exif.get(33437)
                if raw_fn is not None:
                    f_num = float(raw_fn)
        except Exception:
            pass

        rgb = raw_im.convert("RGB").resize((120, 160), PIL_BILINEAR)
        arr = np.asarray(rgb, dtype=np.float32)

    mean_rgb = arr.mean(axis=(0, 1))
    mean_luma = float(0.299 * mean_rgb[0] + 0.587 * mean_rgb[1] + 0.114 * mean_rgb[2])
    warmth = float(mean_rgb[0] - mean_rgb[2])

    # 区域色块：顶背景(0..22%)、上装中心(24..50%, 25..75%)、下装/下主体(52..78%, 25..75%)、底部/鞋(80..96%, 25..75%)、左右边背景
    bg_top = _rgb_to_hex(arr[:35, :, :].mean(axis=(0, 1)))
    bg_side = _rgb_to_hex(np.concatenate([arr[25:120, :18, :], arr[25:120, -18:, :]], axis=1).mean(axis=(0, 1)))
    bg_low = _rgb_to_hex(arr[-24:, :, :].mean(axis=(0, 1)))
    upper_hex = _rgb_to_hex(arr[38:80, 30:90, :].mean(axis=(0, 1)))
    lower_hex = _rgb_to_hex(arr[83:125, 30:90, :].mean(axis=(0, 1)))
    foot_hex = _rgb_to_hex(arr[128:154, 30:90, :].mean(axis=(0, 1)))
    center_hex = _rgb_to_hex(arr[45:115, 28:92, :].mean(axis=(0, 1)))

    # 轻量物理废片判定特征：纯白底棚拍检测 & 中心主体显著度（区分商品平铺与纯单色空白/布料糊底）
    perim_strips = [arr[:18, :, :], arr[-18:, :, :], arr[:, :14, :], arr[:, -14:, :]]
    perim_white_ok = True
    for stp in perim_strips:
        stp_gray = 0.299 * stp[:, :, 0] + 0.587 * stp[:, :, 1] + 0.114 * stp[:, :, 2]
        stp_sat = stp.max(axis=2) - stp.min(axis=2)
        stp_grad = float(np.abs(np.diff(stp_gray, axis=1)).mean() + np.abs(np.diff(stp_gray, axis=0)).mean())
        if float(stp_gray.mean()) < 242.0 or float(stp_sat.mean()) > 14.0 or stp_grad >= 3.8:
            perim_white_ok = False
            break
    is_white_studio = bool(perim_white_ok)

    perim_rgb = np.concatenate(
        [arr[:16, :, :].reshape(-1, 3), arr[-16:, :, :].reshape(-1, 3), arr[:, :12, :].reshape(-1, 3), arr[:, -12:, :].reshape(-1, 3)],
        axis=0,
    ).mean(axis=0)
    ctr_patch = arr[25:135, 20:100, :]
    color_dist = float(np.linalg.norm(ctr_patch - perim_rgb, axis=2).mean()) / 255.0
    ctr_gray = 0.299 * ctr_patch[:, :, 0] + 0.587 * ctr_patch[:, :, 1] + 0.114 * ctr_patch[:, :, 2]
    ctr_grad = float(np.abs(np.diff(ctr_gray, axis=1)).mean() + np.abs(np.diff(ctr_gray, axis=0)).mean()) / 64.0
    fg_salience = round(min(1.0, max(0.0, color_dist * 0.7 + ctr_grad * 0.6)), 4)

    # 16 维归一化空间亮度特征向量（用于无骨架时的构图相似度去重）
    gray_4x4 = (0.299 * arr[:, :, 0] + 0.587 * arr[:, :, 1] + 0.114 * arr[:, :, 2])
    vec16 = []
    for r in range(4):
        for c in range(4):
            patch = gray_4x4[r * 40 : (r + 1) * 40, c * 30 : (c + 1) * 30]
            vec16.append(float(patch.mean()) / 255.0)

    return {
        "width": w,
        "height": h,
        "ratio": round(w / max(h, 1), 3),
        "sharpness": round(sharp, 1),
        "is_collage": is_collage,
        "is_white_studio": is_white_studio,
        "fg_salience": fg_salience,
        "mean_luma": round(mean_luma, 1),
        "warmth": round(warmth, 1),
        "focal_mm": round(focal_mm, 1),
        "f_number": round(f_num, 2),
        "spatial_vec": vec16,
        "colors": {
            "bg_upper": bg_top,
            "bg_side": bg_side,
            "bg_lower": bg_low,
            "upper_garment": upper_hex,
            "lower_garment": lower_hex,
            "footwear": foot_hex,
            "center": center_hex,
        },
    }


def _infer_product_mode_and_zone(cate3: str, post_title: str) -> tuple[str, str]:
    joined = f"{cate3} {post_title}"
    if any(k in joined for k in OBJECT_KEYWORDS):
        return "object", "object"
    if any(k in joined for k in HEADWEAR_KEYWORDS):
        return "wearable", "headwear"
    if any(k in joined for k in HANDWEAR_KEYWORDS):
        return "wearable", "handwear"
    if any(k in joined for k in FOOTWEAR_KEYWORDS):
        return "wearable", "footwear"
    if any(k in joined for k in LOWER_BODY_KEYWORDS) and "冲锋衣裤" not in joined:
        return "wearable", "lower_body"
    return "wearable", "upper_body"


def _infer_gender_and_age(cate3: str, post_title: str, idx_seed: int) -> tuple[str, str]:
    txt = f"{cate3} {post_title}"
    if any(k in txt for k in ("妈妈", "女", "少女", "姐妹", "女神", "阿姨", "女生", "小姐姐", "显瘦", "显白")):
        gender = "female"
    elif any(k in txt for k in ("爸爸", "男", "兄弟", "硬汉", "男生", "大叔", "帅哥", "男士")):
        gender = "male"
    else:
        # 严禁 unisex，按确定性哈希均衡分配 male / female
        h = int(hashlib.md5(txt.encode("utf-8")).hexdigest()[:8], 16) + idx_seed
        gender = "female" if (h % 2 == 0) else "male"

    if any(k in txt for k in ("爸爸", "妈妈", "中老年", "爸妈", "长辈", "老爸", "老妈")):
        age_group = "middle_aged"
    elif any(k in txt for k in ("大童", "青少年", "初中", "学生", "校园", "少年", "上学")):
        age_group = "youth"
    else:
        age_group = "young_adult"
    return gender, age_group


def _detect_back_pose_from_im(im: dict[str, Any]) -> bool:
    """结合人脸检测与 Apple Vision 左右肩/左右耳/左右髋 X 坐标顺序判定是否 180° 背影。"""
    if int(im.get("face_count") or 0) > 0:
        return False
    joints = im.get("joints") or {}
    ls = _joint_xy(joints.get("left_shoulder_1_joint"))
    rs = _joint_xy(joints.get("right_shoulder_1_joint"))
    if ls is not None and rs is not None:
        # 正面站立时受检者左肩位于图像偏右侧 (x 更大)；若左肩 x 明显小于右肩 x，说明背对镜头
        if ls[0] < rs[0] - 0.02:
            return True
    le = _joint_xy(joints.get("left_ear_joint"))
    re_ = _joint_xy(joints.get("right_ear_joint"))
    if le is not None and re_ is not None:
        if le[0] < re_[0] - 0.015:
            return True
    lh = _joint_xy(joints.get("left_upLeg_joint"))
    rh = _joint_xy(joints.get("right_upLeg_joint"))
    if lh is not None and rh is not None:
        if lh[0] < rh[0] - 0.02:
            return True
    return False


def _infer_slot_and_scale(im: dict[str, Any], body_zone: str, prod_mode: str, img_idx: int) -> tuple[str, str]:
    if prod_mode == "object":
        if img_idx == 1:
            return "FULL_BODY", "OBJ_HERO"
        if img_idx == 2:
            return "THREE_QUARTER", "OBJ_SIDE45"
        if img_idx == 3:
            return "DETAIL_POV", "OBJ_HAND"
        return "DETAIL_POV", "OBJ_MACRO"

    joints = im.get("joints") or {}
    has_pose = bool(im.get("has_pose"))
    face_cnt = int(im.get("face_count") or 0)
    torso_len = float(im.get("torso_len") or 0.25)
    thigh_ratio = float(im.get("thigh_to_torso_ratio") or 1.0)
    has_foot = "left_foot_joint" in joints or "right_foot_joint" in joints
    has_leg = "left_leg_joint" in joints or "right_leg_joint" in joints
    has_hip = "left_upLeg_joint" in joints or "right_upLeg_joint" in joints or "root" in joints
    has_head_or_neck = face_cnt > 0 or ("head_joint" in joints) or ("neck_1_joint" in joints)

    if has_pose and joints:
        # 优先按左右双膝最大投影重算真大腿/躯干比（双膝同时缩短才算真坐姿，站立迈步支撑腿仍垂直修长）
        lk = joints.get("left_leg_joint")
        rk = joints.get("right_leg_joint")
        hip_pt = joints.get("root") or joints.get("left_upLeg_joint") or joints.get("right_upLeg_joint")
        if lk and rk and hip_pt and torso_len > 0.05:
            hy = float(hip_pt.get("y") or 0.5)
            eff_thigh = max(abs(float(lk.get("y") or hy) - hy), abs(float(rk.get("y") or hy) - hy)) / max(0.06, torso_len)
        else:
            eff_thigh = thigh_ratio
        hip_y_val = float(hip_pt.get("y") or 0.52) if hip_pt else 0.52
        foot_y_val = max(
            float((joints.get("left_foot_joint") or {}).get("y") or 0.0),
            float((joints.get("right_foot_joint") or {}).get("y") or 0.0),
        )
        is_seated_geom = (eff_thigh < 0.42) or (has_foot and torso_len > 0.06 and (foot_y_val - hip_y_val) < 1.25 * torso_len)
        # 先判截脚/全脚坐姿：只有双大腿同时水平缩短且存在髋与膝才判 SEATED_FULL
        if has_hip and (has_foot or has_leg) and is_seated_geom:
            return "DYNAMIC_SEATED", "SEATED_FULL"
        if has_foot and has_hip:
            # 从头到脚完整出镜的全身穿搭统一归入 FULL_BODY，仅无头无肩下肢才判 LOW_ANGLE_SHOE
            if body_zone == "footwear" and (not has_head_or_neck) and float(im.get("person_area_ratio") or 0.2) < 0.35:
                return "DETAIL_POV", "LOW_ANGLE_SHOE"
            return "FULL_BODY", "FULL_BODY"
        if body_zone == "headwear" and face_cnt > 0:
            return "HALF_BODY", "HEAD_CLOSEUP"
        if body_zone == "handwear":
            return "DETAIL_POV", "HAND_DETAIL"
        return "HALF_BODY", "CHEST_HALF"

    # 无 Vision 关节点时，按部位与图片序号稳妥推断（有头/人脸严禁误判 MACRO_DETAIL）
    if body_zone == "headwear":
        return ("HALF_BODY", "HEAD_CLOSEUP") if img_idx <= 2 else ("FULL_BODY", "THREE_QUARTER")
    if body_zone == "handwear":
        return ("DETAIL_POV", "HAND_DETAIL") if img_idx <= 2 else ("HALF_BODY", "CHEST_HALF")
    if body_zone == "footwear":
        if img_idx == 1:
            return "FULL_BODY", "FULL_BODY"
        if img_idx == 2:
            return "DETAIL_POV", "LOW_ANGLE_SHOE"
        return "DETAIL_POV", "MACRO_DETAIL"
    if body_zone == "lower_body":
        return ("FULL_BODY", "FULL_BODY") if img_idx % 2 == 1 else ("THREE_QUARTER", "THREE_QUARTER")
    if img_idx == 1:
        return "FULL_BODY", "FULL_BODY"
    if img_idx == 2:
        return "HALF_BODY", "CHEST_HALF"
    if img_idx == 3:
        return "THREE_QUARTER", "THREE_QUARTER"
    if has_head_or_neck:
        return "HALF_BODY", "CHEST_HALF"
    return "DETAIL_POV", "MACRO_DETAIL"


def _infer_lighting_and_scene_meta(post_title: str, cate3: str, im: dict[str, Any]) -> tuple[str, bool, bool, list[str]]:
    txt = f"{cate3} {post_title} {im.get('path') or ''}".lower()
    luma = float(im.get("mean_luma") or 130.0)
    warmth = float(im.get("warmth") or 0.0)
    labels = im.get("top_labels") or {}

    indoor_lbls = (
        "indoor", "interior_room", "room", "bedroom", "living_room", "kitchen", "bathroom",
        "office", "gym", "furniture", "couch", "sofa", "bed", "desk", "cabinet",
        "wardrobe", "curtain", "ceiling", "carpet", "wood_processed",
    )
    outdoor_lbls = (
        "outdoor", "sky", "blue_sky", "cloudy", "tree", "trees", "grass", "lawn",
        "plant", "foliage", "forest", "mountain", "street", "road", "sidewalk",
        "highway", "park", "snow", "water", "lake", "sea", "building_exterior",
    )
    max_in_lbl = max((float(labels.get(k) or 0.0) for k in indoor_lbls), default=0.0)
    max_out_lbl = max((float(labels.get(k) or 0.0) for k in outdoor_lbls), default=0.0)

    has_outdoor_kw = any(k in txt for k in ("室外", "户外", "山", "林", "徒步", "草地", "露营", "街道", "操场", "跑道"))
    has_indoor_kw = any(k in txt for k in ("室内", "居家", "宅家", "客厅", "窗", "卧室", "上课", "羽毛球", "健身房"))
    is_indoor = has_indoor_kw or (
        (not has_outdoor_kw)
        and max_in_lbl >= 0.22
        and max_in_lbl > max_out_lbl + 0.08
    )
    seat_lbl = max((float(labels.get(k) or 0.0) for k in ("chair", "bench", "couch", "sofa", "stool")), default=0.0)
    has_seating = any(k in txt for k in ("长椅", "木椅", "石阶", "台阶", "坐", "凳", "椅子", "露营桌")) or seat_lbl >= 0.25
    is_night = any(k in txt for k in ("夜", "晚", "黑夜", "头灯", "强光", "夜跑", "露营灯", "手电")) or luma < 72.0

    if is_night:
        ltag = "night_trail"
    elif is_indoor:
        ltag = "indoor_window"
    elif any(k in txt for k in ("山", "林", "徒步", "树", "绿道", "吸氧")):
        ltag = "forest_shade"
    elif warmth >= 12.0:
        ltag = "golden_side"
    elif luma >= 145.0:
        ltag = "morning_crisp"
    else:
        ltag = "overcast_day"

    tags = ["indoor" if is_indoor else "outdoor"]
    if is_night:
        tags.append("night")
    if any(k in txt for k in ("山", "林", "徒步", "岩")):
        tags.extend(["mountain", "forest", "trail"])
    if any(k in txt for k in ("街", "citywalk", "通勤", "校园")):
        tags.extend(["city", "street"])
    if any(k in txt for k in ("跑", "操场", "跑道")):
        tags.extend(["running_track", "sports"])
    if any(k in txt for k in ("露营", "帐篷", "草地")):
        tags.extend(["camping", "grass"])
    if any(k in txt for k in ("公园", "台阶", "石阶")):
        tags.extend(["park", "steps"])
    if has_seating:
        tags.append("seating")
    if len(tags) == 1:
        tags.append("daily_scene")
    return ltag, is_indoor, has_seating, list(dict.fromkeys(tags))


# ============================================================================
# 1. 全量实拍扫描与特征提取
# ============================================================================

def scan_corpus_posts(
    input_dir: Path,
    curated_jsonl: Path | None = None,
    min_side: int = 600,
    use_vision: bool = True,
    categories: list[str] | None = None,
    cache_dir: Path | None = None,
    allow_all_valid: bool = False,
) -> list[dict[str, Any]]:
    """
    扫描任意实拍目录（支持 tier/cat/post、cat/post 或 post 三级/二级/一级结构），
    产出标准化帖子与逐图视觉特征，没有任何数量上限；
    严守输入目录绝对只读，扫描缓存仅写入指定 cache_dir（即 <out_dir>/.distill_cache）。
    """
    input_dir = input_dir.expanduser().resolve()
    if not input_dir.is_dir():
        raise FileNotFoundError(f"输入素材目录不存在: {input_dir}")

    parsed_lookup = load_parsed_json_category_lookup(input_dir)
    curated_by_path: dict[str, dict[str, Any]] = {}
    if curated_jsonl and Path(curated_jsonl).is_file():
        for line in Path(curated_jsonl).read_text(encoding="utf-8").splitlines():
            if not line.strip():
                continue
            try:
                rec = json.loads(line)
                for im in rec.get("curated_images") or []:
                    if im.get("path"):
                        curated_by_path[str(Path(im["path"]).resolve())] = im
            except Exception:
                continue

    # 发现所有帖子叶子目录（跳过 _json / 清洗完_原图 / .distill_cache），自动继承 _parsed.json 真实类目并清洗 01_ 前缀
    post_entries: list[tuple[str, str, Path, str, list[Path]]] = []
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted(
            (d for d in dirs if not d.startswith(".") and d not in IGNORED_RAW_SCAN_DIRS),
            key=v4_common.natural_sort_key,
        )
        root_p = Path(root)
        if root_p.name.startswith(".") or root_p.name in IGNORED_RAW_SCAN_DIRS:
            continue
        img_files = [
            root_p / f
            for f in sorted(files, key=v4_common.natural_sort_key)
            if not f.startswith(".") and Path(f).suffix.lower() in IMAGE_EXTS
        ]
        if not img_files:
            continue
        is_flat, flat_tier, flat_cat_fs = _is_flat_category_dir(root_p, img_files, input_dir)
        if is_flat:
            tier, raw_cat_fs = flat_tier, flat_cat_fs
            cat_fs = _cat_fs_name(strip_leading_num_prefix(raw_cat_fs))
            cate3 = cat_fs.replace("_", "/")
        else:
            tier, raw_cat_fs = _resolve_tier_and_cat_from_rel(input_dir, root_p)
            rel_parts = root_p.relative_to(input_dir).parts
            hit = None
            if len(rel_parts) >= 2:
                hit = parsed_lookup.get(f"{rel_parts[-2]}/{rel_parts[-1]}")
            if hit is None and len(rel_parts) >= 1:
                hit = parsed_lookup.get(rel_parts[-1])
            if hit and hit.get("cate3"):
                cate3 = str(hit["cate3"]).strip()
                cat_fs = _cat_fs_name(cate3)
            else:
                cat_fs = _cat_fs_name(strip_leading_num_prefix(raw_cat_fs))
                cate3 = cat_fs.replace("_", "/")
        if not _match_category_filter(cate3, cat_fs, categories):
            continue
        valid_imgs: list[Path] = []
        eff_min_side = min(min_side, 380) if allow_all_valid else min_side
        for fp in img_files:
            ok, _, _ = _is_valid_3_4_image(fp, min_side=eff_min_side, allow_wide_portrait=allow_all_valid)
            if ok:
                valid_imgs.append(fp)
        if not valid_imgs:
            continue
        if is_flat:
            grouped_flat: dict[str, list[tuple[int, Path]]] = defaultdict(list)
            for fp in valid_imgs:
                m = _FLAT_POST_IMG_RE.match(fp.stem)
                if m:
                    grouped_flat[m.group(1)].append((int(m.group(2)), fp))
                else:
                    grouped_flat[fp.stem].append((1, fp))
            for pid in sorted(grouped_flat.keys(), key=v4_common.natural_sort_key):
                items_sorted = [
                    x[1] for x in sorted(grouped_flat[pid], key=lambda t: (t[0], v4_common.natural_sort_key(t[1].name)))
                ]
                post_entries.append((tier, cate3, root_p, pid, items_sorted))
        else:
            post_entries.append((tier, cate3, root_p, root_p.name, valid_imgs))

    # 全局按「类目 -> 优质优先普通 -> 帖名自然数序」排序，并为同品类分配连续整数 post_order
    post_entries.sort(
        key=lambda item: (
            _cat_fs_name(item[1]),
            v4_common.tier_sort_rank(item[0]),
            v4_common.natural_sort_key(item[3]),
            str(item[2]),
        )
    )
    cat_post_order_counter: Counter[str] = Counter()

    # 仅对缺失 curated_by_path 的图片可选调用本地 Apple Vision 探针
    missing_vision_imgs = [
        fp
        for _, _, _, _, imgs in post_entries
        for fp in imgs
        if str(fp.resolve()) not in curated_by_path
    ]
    vision_map = _try_run_vision_probe(missing_vision_imgs) if (use_vision and missing_vision_imgs) else {}

    all_scan_imgs = [fp for _, _, _, _, imgs in post_entries for fp in imgs]
    stats_by_path: dict[Path, dict[str, Any] | None] = {}
    if all_scan_imgs:
        scan_workers = min(16, max(4, int(os.cpu_count() or 8)))

        def _extract_one_safe(fp: Path) -> tuple[Path, dict[str, Any] | None, str]:
            try:
                return fp, _extract_image_visual_stats(fp), ""
            except Exception as exc:
                return fp, None, str(exc)

        with ThreadPoolExecutor(max_workers=scan_workers) as pool:
            for fp, st, err_txt in pool.map(_extract_one_safe, all_scan_imgs):
                if st is None:
                    print(f"[SCAN] 跳过损坏/截断图片 {fp}: {err_txt}", flush=True)
                stats_by_path[fp] = st

    posts: list[dict[str, Any]] = []
    for p_idx, (tier, cate3, post_dir, post_title, imgs) in enumerate(post_entries, 1):
        cat_post_order_counter[cate3] += 1
        post_order = cat_post_order_counter[cate3]
        post_uid = f"{_cat_fs_name(cate3)}/{tier}/{post_title}"
        prod_mode, body_zone = _infer_product_mode_and_zone(cate3, post_title)
        gender, age_group = _infer_gender_and_age(cate3, post_title, p_idx)
        analyzed_imgs: list[dict[str, Any]] = []
        for i_idx, fp in enumerate(imgs, 1):
            r_key = str(fp.resolve())
            c_rec = curated_by_path.get(r_key)
            v_rec = vision_map.get(str(fp)) or vision_map.get(r_key) or {}
            stats = stats_by_path.get(fp)
            if stats is None:
                continue
            if stats["is_collage"]:
                continue

            if c_rec:
                has_pose = bool(c_rec.get("has_pose"))
                face_cnt = int(c_rec.get("face_count") or 0)
                is_hand_near_face = bool(c_rec.get("is_hand_near_face"))
                p_area = float(c_rec.get("person_area_ratio") or 0.0)
                fg_area = float(c_rec.get("fg_area_ratio") or 0.0)
                torso_len = float(c_rec.get("torso_len") or 0.25)
                thigh_ratio = float(c_rec.get("thigh_to_torso_ratio") or 1.0)
                joints = c_rec.get("joints") or {}
                m_txt = int(c_rec.get("meaningful_text_count") or 0)
                colors = dict(stats["colors"])
                colors.update(c_rec.get("colors") or {})
            elif v_rec.get("ok"):
                has_pose = bool(v_rec.get("hasBodyPose"))
                face_cnt = int(v_rec.get("faceCount") or 0)
                is_hand_near_face = bool(v_rec.get("isHandNearFace"))
                p_area = float(v_rec.get("personAreaRatio") or 0.0)
                fg_area = float(v_rec.get("fgAreaRatio") or 0.0)
                torso_len = float(v_rec.get("torsoLen") or 0.25)
                thigh_ratio = float(v_rec.get("thighToTorsoRatio") or 1.0)
                joints = v_rec.get("joints") or {}
                m_txt = int(v_rec.get("meaningfulTextCount") or v_rec.get("textCount") or 0)
                colors = dict(stats["colors"])
                colors.update(v_rec.get("colors") or {})
            else:
                has_pose = prod_mode == "wearable"
                face_cnt = 1 if (prod_mode == "wearable" and body_zone != "footwear" and i_idx == 1) else 0
                is_hand_near_face = False
                p_area = 0.28 if prod_mode == "wearable" else 0.0
                fg_area = 0.0
                torso_len = 0.25
                thigh_ratio = 1.0
                joints = {}
                m_txt = 0
                colors = stats["colors"]

            im_obj: dict[str, Any] = {
                "path": str(fp),
                "index": i_idx,
                "width": stats["width"],
                "height": stats["height"],
                "ratio": stats["ratio"],
                "sharpness": stats["sharpness"],
                "is_white_studio": stats["is_white_studio"],
                "fg_salience": stats["fg_salience"],
                "mean_luma": stats["mean_luma"],
                "warmth": stats["warmth"],
                "focal_mm": stats["focal_mm"],
                "f_number": stats["f_number"],
                "spatial_vec": stats["spatial_vec"],
                "has_pose": has_pose,
                "face_count": face_cnt,
                "is_hand_near_face": is_hand_near_face,
                "person_area_ratio": round(p_area, 3),
                "fg_area_ratio": round(fg_area, 3),
                "torso_len": round(torso_len, 4),
                "thigh_to_torso_ratio": round(thigh_ratio, 4),
                "joints": joints,
                "meaningful_text_count": m_txt,
                "colors": colors,
            }
            slot, shot_scale = _infer_slot_and_scale(im_obj, body_zone, prod_mode, i_idx)
            ltag, is_indoor, has_seating, scene_tags = _infer_lighting_and_scene_meta(post_title, cate3, im_obj)
            im_obj.update({
                "slot": slot,
                "shot_scale": shot_scale,
                "lighting_tag": ltag,
                "is_indoor": is_indoor,
                "has_seating": has_seating,
                "scene_tags": scene_tags,
            })
            analyzed_imgs.append(im_obj)

        if analyzed_imgs:
            posts.append({
                "post_id": post_title,
                "post_uid": post_uid,
                "post_order": post_order,
                "dir": str(post_dir),
                "tier": tier,
                "cate3": cate3,
                "product_mode": prod_mode,
                "body_zone": body_zone,
                "gender": "none" if prod_mode == "object" else gender,
                "age_group": "all" if prod_mode == "object" else age_group,
                "images": analyzed_imgs,
            })

    if cache_dir is not None and not categories:
        try:
            cdir = Path(cache_dir).expanduser().resolve()
            cdir.mkdir(parents=True, exist_ok=True)
            cache_name = "v40_scanned_posts_raw_all.json" if allow_all_valid else "v40_scanned_posts.json"
            save_atomic_json(cdir / cache_name, posts)
        except OSError:
            pass

    return posts


def _sync_merged_source_posts(
    posts: list[dict[str, Any]],
    out_dir: Path,
    incremental_cats: list[str] | None = None,
) -> dict[str, Any]:
    """
    在 out_dir/01_merged_sources/posts/<cat_fs>/<cat_fs>_<NNNN>/ 下维护优质+普通合并后的原图镜像，
    与输入已合并目录结构完全一致，便于在未原地 merge-tiers 时也能按单目录顺序核对原图。
    """
    merged_posts_root = out_dir / MERGED_SOURCES_DIR_NAME / "posts"
    merged_posts_root.mkdir(parents=True, exist_ok=True)
    by_cat: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for p in posts:
        by_cat[_cat_fs_name(str(p.get("cate3") or "户外实拍"))].append(p)

    if incremental_cats:
        for c_fs in list(by_cat.keys()):
            if _match_category_filter(c_fs.replace("_", "/"), c_fs, incremental_cats):
                _clean_dir_contents(merged_posts_root / c_fs)
    else:
        _clean_dir_contents(merged_posts_root)

    copied_posts = 0
    copied_images = 0
    for cat_fs, cat_posts in sorted(by_cat.items(), key=lambda kv: v4_common.natural_sort_key(kv[0])):
        cat_posts.sort(
            key=lambda p: (
                int(p.get("post_order") or 0),
                v4_common.tier_sort_rank(str(p.get("tier") or "")),
                v4_common.natural_sort_key(p.get("post_id") or ""),
            )
        )
        for p_idx, post in enumerate(cat_posts, 1):
            set_name = f"{cat_fs}_{p_idx:04d}"
            dst_post_dir = merged_posts_root / cat_fs / set_name
            dst_post_dir.mkdir(parents=True, exist_ok=True)
            copied_posts += 1
            for v_idx, im in enumerate(post.get("images") or [], 1):
                src_fp = Path(str(im.get("path") or ""))
                if not src_fp.is_file():
                    continue
                dst_fp = dst_post_dir / f"{set_name}_{v_idx:02d}{src_fp.suffix.lower()}"
                shutil.copy2(src_fp, dst_fp)
                copied_images += 1
    return {"merged_source_posts": copied_posts, "merged_source_images": copied_images}


def collect_post_dirs(
    raw_root: Path,
    tier: str,
    categories: list[str] | None,
    limit: int | None,
    per_category_limit: dict[str, int] | int | None = None,
) -> list[dict[str, Any]]:
    tier_dir = raw_root / tier
    if not tier_dir.exists():
        return []

    results: list[dict[str, Any]] = []
    if categories:
        cate_dirs = [tier_dir / c.replace("/", "_").strip() for c in categories]
    else:
        cate_dirs = sorted([d for d in tier_dir.iterdir() if d.is_dir() and not d.name.startswith(".") and d.name not in IGNORED_RAW_SCAN_DIRS])

    iterators = []
    cat_counts: dict[str, int] = defaultdict(int)
    for cd in cate_dirs:
        if not cd.exists():
            continue
        post_iter = (p for p in sorted(cd.iterdir()) if p.is_dir() and (p / "_fetch_meta.json").is_file())
        iterators.append((cd.name, post_iter))

    while iterators:
        next_round = []
        for cname, it in iterators:
            has_dict_cap = isinstance(per_category_limit, dict)
            cap = per_category_limit.get(cname, 0) if has_dict_cap else (per_category_limit or 0)
            if (has_dict_cap and cap <= 0) or (cap > 0 and cat_counts[cname] >= cap):
                continue
            try:
                pdir = next(it)
            except StopIteration:
                continue
            imgs = sorted(
                [p for p in pdir.iterdir() if p.is_file() and p.suffix.lower() in IMAGE_EXTS and not p.name.startswith(".")]
            )
            if len(imgs) >= 1:
                try:
                    meta = json.loads((pdir / "_fetch_meta.json").read_text(encoding="utf-8"))
                except Exception:
                    meta = {}
                results.append({
                    "tier": tier,
                    "cate3": meta.get("cate3") or cname,
                    "cate_dir": cname,
                    "dir": str(pdir),
                    "meta": meta,
                    "images": imgs,
                })
                cat_counts[cname] += 1
                if limit is not None and limit > 0 and len(results) >= limit:
                    return results
            if (not has_dict_cap and cap <= 0) or cat_counts[cname] < cap:
                next_round.append((cname, it))
        iterators = next_round
    return results


def load_index_db_lookup(index_db: Path | None) -> dict[str, dict[str, str]]:
    if not index_db or not index_db.is_file():
        return {}
    lookup: dict[str, dict[str, str]] = {}
    conn = sqlite3.connect(str(index_db))
    try:
        cur = conn.cursor()
        for title, ren_s, ji_s, bucket in cur.execute(
            "SELECT title, ren_status, ji_status, bucket FROM records WHERE cate1='运动户外'"
        ):
            t = (title or "").strip()
            if t and t not in lookup:
                lookup[t] = {"ren_status": ren_s, "ji_status": ji_s, "bucket": bucket}
    except Exception:
        pass
    finally:
        conn.close()
    return lookup


def inspect_images_metrics(posts: list[dict[str, Any]], accurate_ocr: bool = False) -> None:
    all_imgs: list[Path] = []
    for p in posts:
        all_imgs.extend(p["images"])
    if not all_imgs:
        return

    vision_map = run_vision_batch(all_imgs, accurate=accurate_ocr)
    for post in posts:
        analyzed = []
        for idx, img_p in enumerate(post["images"]):
            v = vision_map.get(str(img_p), {})
            if not v.get("ok"):
                continue
            try:
                with Image.open(img_p) as im:
                    w, h = im.size
                    ratio = w / max(h, 1)
                    sharp = compute_laplacian_sharpness(im)
                    is_collage = detect_grid_collage(im)
            except Exception:
                continue

            margins = v.get("margins") or {}
            top_m = float(margins.get("top", 1.0))
            bot_m = float(margins.get("bottom", 1.0))
            top_head_m = float(v.get("topHeadMargin", 1.0))
            luma = float(v.get("meanLuma", 0.0))
            has_pose = bool(v.get("hasBodyPose"))
            face_cnt = int(v.get("faceCount", 0))
            p_ratio = float(v.get("personAreaRatio", 0.0))
            foot_bottom_y = float(v.get("footBottomY", 0.0))
            is_hand_near_face = bool(v.get("isHandNearFace", False))

            m_text_cnt = int(v.get("meaningfulTextCount", v.get("textCount", 0)))
            m_text_ratio = float(v.get("meaningfulTextAreaRatio", v.get("textAreaRatio", 0.0)))

            reasons = []
            if not (0.66 <= ratio <= 0.84):
                reasons.append("non_3_4_ratio")
            if min(w, h) < 720:
                reasons.append("low_resolution")
            if luma < 45:
                reasons.append("too_dark_night")
            elif luma > 228:
                reasons.append("overexposed")

            # 上下留白分治：严卡顶部切头；底部仅在真正脚部越界截断时才淘汰，放行鞋尖贴底1%的优质全身照
            if has_pose:
                if top_m < 0.015 or (face_cnt > 0 and top_head_m < 0.015):
                    reasons.append("head_cropped")
                elif bot_m < 0.006 and (foot_bottom_y > 0.965 or (foot_bottom_y == 0.0 and p_ratio > 0.18)):
                    reasons.append("foot_cropped")

            if is_collage:
                reasons.append("multi_grid_collage")

            analyzed.append({
                "path": str(img_p),
                "index": idx + 1,
                "width": w,
                "height": h,
                "ratio": round(ratio, 3),
                "sharpness": round(sharp, 1),
                "mean_luma": round(luma, 1),
                "has_pose": has_pose,
                "is_hand_near_face": is_hand_near_face,
                "face_count": face_cnt,
                "person_area_ratio": round(p_ratio, 3),
                "torso_len": round(float(v.get("torsoLen", 0.25)), 4),
                "thigh_to_torso_ratio": round(float(v.get("thighToTorsoRatio", 1.0)), 4),
                "foot_bottom_y": round(foot_bottom_y, 4),
                "margins": margins,
                "person_mask_b64": v.get("personMaskB64") or "",
                "joints": v.get("joints") or {},
                "colors": v.get("colors") or {},
                "text_count": int(v.get("textCount", 0)),
                "meaningful_text_count": m_text_cnt,
                "text_area_ratio": round(float(v.get("textAreaRatio", 0.0)), 4),
                "meaningful_text_area_ratio": round(m_text_ratio, 4),
                "sample_texts": v.get("sampleTexts") or [],
                "meaningful_texts": v.get("meaningfulTexts") or [],
                "hard_fail_reasons": reasons,
            })
        post["analyzed_images"] = analyzed


def cmd_calibrate_and_clean(args: argparse.Namespace) -> dict[str, Any]:
    raw_root = Path(args.raw_root).expanduser().resolve()
    out_dir = Path(args.out_dir).expanduser().resolve()
    if raw_root == out_dir:
        raise ValueError("--out-dir 必须与 --raw-root 不同，禁止修改原始图库目录！")
    out_dir.mkdir(parents=True, exist_ok=True)

    categories = [c.strip() for c in args.categories.split(",") if c.strip()] if args.categories else None
    index_lookup = load_index_db_lookup(Path(args.index_db) if args.index_db else None)

    per_cat_limit = int(getattr(args, "per_category_limit", 0) or 0)
    total_limit = int(getattr(args, "limit", 0) or 0)
    if per_cat_limit > 0:
        q_posts = collect_post_dirs(
            raw_root, "优质", categories,
            total_limit if total_limit > 0 else None,
            per_category_limit=(per_cat_limit + 1) // 2,
        )
        q_by_dir = Counter(p["cate_dir"] for p in q_posts)
        all_dir_names: set[str] = set(q_by_dir.keys())
        if categories:
            for c in categories:
                all_dir_names.add(c.replace("/", "_").strip())
        elif (raw_root / "普通").exists():
            for cd in (raw_root / "普通").iterdir():
                if cd.is_dir():
                    all_dir_names.add(cd.name)
        p_per_cat = {dn: max(0, per_cat_limit - q_by_dir.get(dn, 0)) for dn in all_dir_names}
        rem_total = max(0, total_limit - len(q_posts)) if total_limit > 0 else None
        p_posts = collect_post_dirs(raw_root, "普通", categories, rem_total, per_category_limit=p_per_cat) if (rem_total is None or rem_total > 0) else []
    else:
        half_limit = max(1, total_limit // 2) if total_limit > 0 else None
        q_posts = collect_post_dirs(raw_root, "优质", categories, half_limit)
        p_posts = collect_post_dirs(raw_root, "普通", categories, max(0, total_limit - len(q_posts)) if total_limit > 0 else None)

    print(f"[Step 1/2] 正在先分析「优质」池样本: {len(q_posts)} 组...", flush=True)
    inspect_images_metrics(q_posts, accurate_ocr=False)

    q_sharps = []
    q_human_cnt = 0
    q_face_cnt = 0
    q_total_imgs = 0
    for post in q_posts:
        for im in post.get("analyzed_images", []):
            q_total_imgs += 1
            if not im["hard_fail_reasons"]:
                q_sharps.append(im["sharpness"])
            if im["has_pose"]:
                q_human_cnt += 1
            if im["face_count"] > 0:
                q_face_cnt += 1

    sharp_p25 = float(np.percentile(q_sharps, 25)) if q_sharps else 350.0
    sharp_threshold = max(220.0, min(650.0, round(sharp_p25 * 0.80, 1)))
    benchmark = {
        "quality_posts_scanned": len(q_posts),
        "quality_images_scanned": q_total_imgs,
        "sharpness_p25": round(sharp_p25, 1),
        "sharpness_gate": sharp_threshold,
        "luma_range": [45.0, 225.0],
        "ratio_range": [0.66, 0.84],
        "quality_human_ratio": round(q_human_cnt / max(q_total_imgs, 1), 3),
        "quality_face_ratio": round(q_face_cnt / max(q_total_imgs, 1), 3),
    }
    save_atomic_json(out_dir / "quality_benchmark.json", benchmark)

    print(f"[Step 2/2] 依据优质标尺 (综合锐度≥{sharp_threshold}) 淘洗「普通」池样本: {len(p_posts)} 组...", flush=True)
    inspect_images_metrics(p_posts, accurate_ocr=False)

    gap_counter: Counter[str] = Counter()
    curated_records: list[dict[str, Any]] = []

    for post in q_posts + p_posts:
        tier = post["tier"]
        meta = post["meta"]
        excel_title = (meta.get("excel_title") or meta.get("title") or Path(post["dir"]).name).strip()
        db_info = index_lookup.get(excel_title, {})

        good_imgs = []
        for im in post.get("analyzed_images", []):
            reasons = list(im["hard_fail_reasons"])
            # 对纯景物微距特写适当容忍浅景深虚化门槛 (0.65x)
            gate = sharp_threshold * (0.65 if not im["has_pose"] else 1.0)
            if im["sharpness"] < gate:
                reasons.append("blurry_below_quality_p25")
            im["final_reject_reasons"] = reasons
            if not reasons:
                good_imgs.append(im)
            elif tier == "普通":
                for r in reasons:
                    gap_counter[r] += 1

        if tier == "普通" and good_imgs:
            cover_im = post.get("analyzed_images", [{}])[0]
            if cover_im.get("final_reject_reasons"):
                gap_counter["cover_image_defective"] += 1
            elif len(good_imgs) < len(post.get("analyzed_images", [])):
                gap_counter["tail_garbage_dragged_post_down"] += 1
            elif not any(x["face_count"] > 0 for x in good_imgs):
                gap_counter["no_front_face_mid_fashion"] += 1
            elif db_info.get("ji_status") == "优质" and db_info.get("ren_status") == "通过":
                gap_counter["machine_good_human_copy_or_style_downgrade"] += 1
            else:
                gap_counter["text_or_unreviewed_conservative_pass"] += 1

        if good_imgs:
            curated_records.append({
                "post_id": Path(post["dir"]).name,
                "source_tier": tier,
                "cate3": post["cate3"],
                "dir": post["dir"],
                "excel_title": excel_title,
                "url": meta.get("url", ""),
                "db_audit": db_info,
                "total_images": len(post.get("analyzed_images", [])),
                "curated_images": good_imgs,
            })

    curated_path = out_dir / "curated_pool.jsonl"
    save_atomic_text(
        curated_path,
        "\n".join(json.dumps(r, ensure_ascii=False) for r in curated_records) + ("\n" if curated_records else ""),
    )

    summary_lines = [
        "# 实拍数据标尺校准与清洗对比报告",
        "",
        f"- **原始图库（只读）**：`{raw_root}`",
        f"- **资产输出目录**：`{out_dir}`",
        f"- **优质样本扫描**：`{len(q_posts)}` 组 / `{q_total_imgs}` 张图",
        f"- **优质标尺参数**：3:4 比例 `{benchmark['ratio_range']}` ｜ 综合锐度 P25 `{benchmark['sharpness_p25']}`（准入门槛 `{sharp_threshold}`）｜ 露脸图占比 `{benchmark['quality_face_ratio']*100:.1f}%`",
        f"- **普通样本对比扫描**：`{len(p_posts)}` 组",
        f"- **最终入池合格作品**：`{len(curated_records)}` 组（含 `{sum(len(r['curated_images']) for r in curated_records)}` 张高分可用单图）",
        "",
        "## 普通池未评优主要短板分布（归因统计）",
        "",
        "| 短板/原因代码 | 命中次数 | 解释 |",
        "| :--- | ---: | :--- |",
    ]
    reason_desc = {
        "cover_image_defective": "首图封面未达标（一票否决无法拿优质）",
        "tail_garbage_dragged_post_down": "组图尾部混入废图（如低清晰/截断/非3:4）连累整篇",
        "no_front_face_mid_fashion": "缺正面清晰露脸（时尚度卡在中档/中高保底）",
        "machine_good_human_copy_or_style_downgrade": "机审曾判优质，人审因文案或调性降为通过",
        "text_or_unreviewed_conservative_pass": "图片达标，仅因文案平淡或未进人审被归入普通",
        "head_cropped": "顶部切头或发顶留白不足 (<1.5%)",
        "foot_cropped": "底部截断脚踝/鞋底",
        "blurry_below_quality_p25": "综合锐度低于优质标尺门槛",
        "non_3_4_ratio": "非标准 3:4 竖图比例（如 9:16 截屏）",
        "too_dark_night": "夜间过暗或高噪点",
        "multi_grid_collage": "存在生硬拼图白线分隔",
    }
    for k, cnt in gap_counter.most_common():
        summary_lines.append(f"| `{k}` | {cnt} | {reason_desc.get(k, k)} |")

    per_cat_stats: dict[str, dict[str, int]] = {}
    for rec in curated_records:
        c3 = rec["cate3"]
        if c3 not in per_cat_stats:
            per_cat_stats[c3] = {"total_posts": 0, "优质": 0, "普通": 0, "curated_images": 0}
        per_cat_stats[c3]["total_posts"] += 1
        per_cat_stats[c3][rec["source_tier"]] = per_cat_stats[c3].get(rec["source_tier"], 0) + 1
        per_cat_stats[c3]["curated_images"] += len(rec.get("curated_images", []))
    if per_cat_stats:
        summary_lines.extend([
            "",
            "## 各类目均衡入池明细",
            "",
            "| 三级类目 | 入池作品总数 | 优质数 | 普通递补数 | 可用高分单图数 |",
            "| :--- | ---: | ---: | ---: | ---: |",
        ])
        for c3, st in sorted(per_cat_stats.items(), key=lambda x: x[1]["total_posts"], reverse=True):
            summary_lines.append(f"| {c3} | {st['total_posts']} | {st.get('优质', 0)} | {st.get('普通', 0)} | {st['curated_images']} |")

    save_atomic_text(out_dir / "cleaning_and_gap_report.md", "\n".join(summary_lines))
    return {"benchmark": benchmark, "curated_count": len(curated_records), "per_category_counts": per_cat_stats, "gaps": dict(gap_counter)}


