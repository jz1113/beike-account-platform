"""
通用多核断点预筛引擎 (corpus_prescreener.py · v4.8)

在零 GPU 消耗的前提下，于本机快速完成电商/种草实拍大库与新增类目的多核预筛：
1. 全面兼容 4 种目录结构：
   - 扁平结构：<类目>/<post_id>-<view>.<ext>（如 /Volumes/H/运动户外/待清洗/跑步鞋/1-1.jpg）
   - 三级分档：<tier>/<类目>/<post_dir>/<img_file>（如 优质/冲锋衣裤/1/1.jpg）
   - 二级合并：<类目>/<post_dir>/<img_file>
   - 单类目直传：<单类目目录>
2. 逐类目原子断点缓存 (<out_dir>/.distill_cache/prescreen_cats/<cat_fs>.json)，支持随时中断续跑与 --categories 增量扩展。
3. 导出标准蒸馏缓存：
   - v40_scanned_posts.json（全量合格 3:4 净图）
   - v40_scanned_posts_curated_quota.json（每类目 Top-N 去重动作 + Top-M >=4 视角空镜帖精选）
   - v40_scanned_posts_core_db.json（若提供可用 novel.db，提取 jd_sku_pool 在产类目子集）
   - prescreen_report.json & prescreen_summary.md（三级漏斗统计与 PRO 6000 预计耗时）
"""

from __future__ import annotations

import concurrent.futures
import json
import math
import os
import re
import shutil
import sqlite3
import time
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any

import numpy as np

import dynamic_distiller as dd
import v4_common

_FLAT_POST_RE = re.compile(r"^(.+?)-(\d+)$")

_WASTE_PERIM_CELLS = (0, 1, 2, 3, 4, 7, 8, 11, 12, 13, 14, 15)
_PRODUCT_TAXONOMY_KEYS = (
    "clothing", "footwear", "shoes", "sneaker", "boot", "loafer", "high_heel", "sandal",
    "bag", "backpack", "luggage", "suitcase", "purse", "wallet", "hat", "cap", "headwear",
    "glove", "sunglasses", "eyewear", "tent", "camping", "bicycle", "sport", "recreation",
    "ping_pong", "racket", "flashlight", "bottle", "cup", "mug", "watch", "helmet",
    "wheel", "tire", "conveyance", "ball", "equipment", "apparel", "textile",
    "protective_equipment", "people", "adult", "person",
)
_FOOD_KEYS = ("food", "dish", "meal", "cuisine", "beverage", "dessert", "fruit", "vegetable")
_PET_KEYS = ("cat", "dog", "feline", "canine", "puppy", "kitten")
_PURE_SCENERY_KEYS = (
    "sky", "blue_sky", "cloudy", "mountain", "hill", "sunset_sunrise",
    "water", "water_body", "lake", "river", "ocean", "sea",
    "forest", "tree", "trees", "sequoia",
)
_FOOTWEAR_LABEL_KEYS = ("shoes", "footwear", "sneaker", "boot", "sandal", "loafers", "running_shoes")
_COOKING_CAT_HINTS = ("烧烤", "野餐", "炊具", "餐具", "炉", "锅", "壶", "杯", "水具", "保温")

_V7_BONES = [
    ("neck_1_joint", "head_joint"),
    ("left_shoulder_1_joint", "right_shoulder_1_joint"),
    ("neck_1_joint", "left_shoulder_1_joint"),
    ("neck_1_joint", "right_shoulder_1_joint"),
    ("left_shoulder_1_joint", "left_forearm_joint"),
    ("left_forearm_joint", "left_hand_joint"),
    ("right_shoulder_1_joint", "right_forearm_joint"),
    ("right_forearm_joint", "right_hand_joint"),
    ("neck_1_joint", "left_upLeg_joint"),
    ("neck_1_joint", "right_upLeg_joint"),
    ("left_upLeg_joint", "left_leg_joint"),
    ("left_leg_joint", "left_foot_joint"),
    ("right_upLeg_joint", "right_leg_joint"),
    ("right_leg_joint", "right_foot_joint"),
]
_V7_BONE_SWAP = [0, 1, 3, 2, 6, 7, 4, 5, 9, 8, 12, 13, 10, 11]


def _hex_luma_sat(hex_str: Any) -> tuple[float, int]:
    h = str(hex_str or "#808080").strip().lstrip("#")
    if len(h) != 6:
        return 128.0, 0
    try:
        r, g, b = int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16)
    except ValueError:
        return 128.0, 0
    return 0.299 * r + 0.587 * g + 0.114 * b, max(r, g, b) - min(r, g, b)


def _recompute_corrected_thigh_ratio(im: dict[str, Any]) -> float:
    joints = im.get("joints") or {}
    lk = joints.get("left_leg_joint")
    rk = joints.get("right_leg_joint")
    hip = joints.get("root") or joints.get("left_upLeg_joint") or joints.get("right_upLeg_joint")
    torso_len = float(im.get("torso_len") or 0.0)
    if lk and rk and hip and torso_len > 0.05:
        hy = float(hip.get("y") or 0.5)
        return max(abs(float(lk.get("y") or hy) - hy), abs(float(rk.get("y") or hy) - hy)) / max(0.06, torso_len)
    return float(im.get("thigh_to_torso_ratio") or 1.0)


def _dhash_hamming(h1: str, h2: str) -> int:
    if not h1 or not h2 or len(h1) != len(h2):
        return 64
    try:
        return bin(int(h1, 16) ^ int(h2, 16)).count("1")
    except ValueError:
        return 64


def classify_image_style_and_waste(
    im: dict[str, Any],
    prod_mode: str = "wearable",
    cate3: str = "",
    *,
    strict_v70: bool = False,
) -> tuple[str, str]:
    """
    单图级「三风格分流 + 真废片拦截」（v7.0）：
    返回 (style_kind, waste_reason)：
      - 废片：("waste", reason)
      - 有效三风格：("human_body" | "human_closeup" | "flatlay_still", "")
    """
    joints = im.get("joints") or {}
    face_cnt = int(im.get("face_count") or 0)
    has_pose = bool(im.get("has_pose"))
    is_body = has_pose or face_cnt > 0 or len(joints) >= 5
    pa = float(im.get("person_area_ratio") or 0.0)
    sh = float(im.get("sharpness") or 0.0)
    lu = float(im.get("mean_luma") or 0.0)
    mt = int(im.get("meaningful_text_count") or 0)
    m_text_area = float(im.get("meaningful_text_area_ratio") or 0.0)
    sv = im.get("spatial_vec") or []
    colors = im.get("colors") or {}
    bgu_l, bgu_s = _hex_luma_sat(colors.get("bg_upper"))
    bgs_l, bgs_s = _hex_luma_sat(colors.get("bg_side"))

    has_fg_probe = ("fg_area_ratio" in im and float(im.get("fg_area_ratio") or 0.0) > 0.0) or bool(im.get("top_labels"))
    fg = float(im.get("fg_area_ratio") or 0.0)
    fg_corners = int(im.get("fg_touch_corners") or 0)
    labels = im.get("top_labels") or {}
    max_prod = max((float(labels.get(k) or 0.0) for k in _PRODUCT_TAXONOMY_KEYS), default=0.0)
    max_shoe_lbl = max((float(labels.get(k) or 0.0) for k in _FOOTWEAR_LABEL_KEYS), default=0.0)
    max_scenery = max((float(labels.get(k) or 0.0) for k in _PURE_SCENERY_KEYS), default=0.0)
    max_box = max(float(labels.get("cardboard_box") or 0.0), float(labels.get("carton") or 0.0))
    max_pet = max((float(labels.get(k) or 0.0) for k in _PET_KEYS), default=0.0)
    is_cook = any(k in str(cate3 or "") for k in _COOKING_CAT_HINTS)
    max_food = 0.0 if is_cook else max((float(labels.get(k) or 0.0) for k in _FOOD_KEYS), default=0.0)

    max_hand_joints = int(im.get("max_hand_joint_count") or 0)
    hand_upper = bool(im.get("hand_near_upper_center"))
    is_hnf = bool(im.get("is_hand_near_face"))
    is_back = dd._detect_back_pose_from_im(im) if joints else False

    min_sh = 50.0 if strict_v70 else 35.0
    if sh < min_sh or lu < 18.0 or lu > 246.0:
        return "waste", "blur_or_exposure"

    doc_score = max(
        float(labels.get("document") or 0.0),
        float(labels.get("screenshot") or 0.0),
        float(labels.get("printed_page") or 0.0),
    )
    doc_or_code = max(doc_score, float(labels.get("barcode") or 0.0))
    if (
        mt >= 10
        or (strict_v70 and m_text_area >= 0.045)
        or (strict_v70 and doc_score >= 0.35)
        or (not strict_v70 and doc_score >= 0.45)
        or ((not is_body) and pa <= 0.08 and mt >= 5 and max_prod < 0.35)
        or ((not is_body) and pa <= 0.08 and mt >= 3 and doc_or_code >= 0.22 and max_prod < 0.25)
    ):
        return "waste", "poster_table_tag_screenshot"

    hi_cells = sum(1 for idx in _WASTE_PERIM_CELLS if idx < len(sv) and float(sv[idx]) >= 0.90)
    if (
        (not is_body)
        and pa <= 0.10
        and hi_cells >= 7
        and bgu_s <= 14
        and bgs_s <= 14
        and bgu_l >= 224.0
        and bgs_l >= 224.0
    ):
        return "waste", "ecommerce_white_studio"

    if (not is_body) and ((pa >= 0.96 and sh < 120.0) or (strict_v70 and fg >= 0.92 and sh < 125.0)):
        return "waste", "full_bleed_fabric_macro"

    if strict_v70 and prod_mode != "object":
        has_neck_sh = (
            ("neck_1_joint" in joints and float(joints["neck_1_joint"].get("confidence", 0)) >= 0.25)
            or (
                "left_shoulder_1_joint" in joints
                and "right_shoulder_1_joint" in joints
                and float(joints["left_shoulder_1_joint"].get("confidence", 0)) >= 0.25
                and float(joints["right_shoulder_1_joint"].get("confidence", 0)) >= 0.25
            )
        )
        has_head_j = "head_joint" in joints and float(joints["head_joint"].get("confidence", 0)) >= 0.25
        head_y = float((joints.get("head_joint") or {}).get("y") or 1.0)
        neck_y = float((joints.get("neck_1_joint") or {}).get("y") or 1.0)

        # 举手机挡脸/对镜遮脸自拍（必须同时满足人脸缺失 face_cnt == 0，绝不误杀 face_cnt >= 1 的托脸/扶帽/扶耳机真动作）
        if (is_hnf and face_cnt == 0) or (hand_upper and face_cnt == 0 and (not is_back) and (not has_head_j)):
            return "waste", "hand_blocking_face_or_mirror_selfie"

        # 顶边切头半残躯体（有肩颈但无脸无头，或颈/头紧贴上边缘，且非 180° 背影）
        if has_neck_sh and face_cnt == 0 and (not is_back):
            if (not has_head_j) or neck_y < 0.115 or head_y < 0.025:
                return "waste", "severely_cropped_headless_torso"

        # 怼脸/满框无场景布料/局部大特写
        has_rich_full = face_cnt > 0 and len(joints) >= 10
        if (pa > (0.80 if has_rich_full else 0.72)) or (fg > 0.78 and max_shoe_lbl < 0.35) or (fg > 0.84):
            return "waste", "overcrowded_closeup_or_giant_frame"

    if (not is_body) and pa <= 0.095 and has_fg_probe:
        if fg < 0.065:
            return "waste", "pure_scenery_no_subject"
        if max_scenery >= 0.70 and max_prod < 0.12:
            return "waste", "pure_landscape_terrain"
        if max_box >= 0.65 and max_prod < 0.15:
            return "waste", "packaging_box_clutter"
        if max(max_pet, max_food) >= 0.45 and max_prod < 0.15:
            return "waste", "irrelevant_food_or_pet"

    if is_body:
        return "human_body", ""

    if strict_v70 and prod_mode != "object" and has_fg_probe:
        # 低机位踩地鞋履特写（如 2-2.jpg）明确保护留用
        is_shoe_closeup = (
            max_shoe_lbl >= 0.30
            and 0.10 <= max(pa, fg) <= 0.74
            and max_scenery < 0.72
            and max_box < 0.55
            and m_text_area < 0.04
        )
        if is_shoe_closeup:
            return "human_closeup", ""
        is_hand_closeup = max_hand_joints >= 10 and (not hand_upper) and 0.06 <= max(fg, pa) <= 0.72
        if is_hand_closeup:
            return "human_closeup", ""
        # 清晰独立商品平铺
        if 0.08 <= fg <= 0.72 and fg_corners <= 2 and max_prod >= 0.25 and max_box < 0.45 and max_scenery < 0.65 and max(max_pet, max_food) < 0.40:
            return "flatlay_still", ""
        # 其余既无全身/人脸/鞋标签/手部骨骼，也非独立商品的局部杂图/布料褶皱直接淘汰
        if pa > 0.07 or max_prod < 0.22 or max_box >= 0.45 or max(max_pet, max_food) >= 0.40:
            return "waste", "closeup_clutter_no_skeleton_no_subject"

    if pa > 0.07 and str(prod_mode or "").strip().lower() != "object":
        return "human_closeup", ""
    return "flatlay_still", ""


def _build_flatlay_bbox_hint(im: dict[str, Any]) -> dict[str, Any]:
    """为平铺图构建归一化主体中心、占幅与比例标签，供下游空间透视构图与去重使用。"""
    box = im.get("fg_bbox") or []
    if len(box) != 4:
        return {}
    x1, y1, x2, y2 = (float(box[0]), float(box[1]), float(box[2]), float(box[3]))
    return {
        "x1": round(x1, 4),
        "y1": round(y1, 4),
        "x2": round(x2, 4),
        "y2": round(y2, 4),
        "cx": round((x1 + x2) * 0.5, 4),
        "cy": round((y1 + y2) * 0.5, 4),
    }


def _round_floats(obj: Any, ndigits: int = 4) -> Any:
    if isinstance(obj, float):
        return round(obj, ndigits)
    if isinstance(obj, dict):
        return {k: _round_floats(v, ndigits) for k, v in obj.items()}
    if isinstance(obj, list):
        return [_round_floats(v, ndigits) for v in obj]
    return obj


def _load_active_db_cats(db_path: Path | None) -> set[str]:
    if not db_path or not Path(db_path).is_file():
        return set()
    try:
        conn = sqlite3.connect(f"file:{Path(db_path).expanduser().resolve()}?mode=ro", uri=True)
        try:
            rows = conn.execute(
                "SELECT DISTINCT cat_l3 FROM jd_sku_pool WHERE TRIM(COALESCE(cat_l3, '')) != ''"
            ).fetchall()
            return {str(r[0]).strip().replace("/", "_") for r in rows if str(r[0]).strip()}
        finally:
            conn.close()
    except Exception:
        return set()


def _discover_category_units(
    input_dir: Path,
    categories: list[str] | None = None,
) -> dict[str, list[tuple[str, str, Path, str, list[Path]]]]:
    """
    轻量扫描输入目录，按 cat_fs 归组所有原始帖单元 (tier, cat_fs, post_dir, post_id, raw_img_files)。
    绝不打开图片像素，自动跳过 _json 目录并从 *_parsed.json 精准继承 cate3（清洗 01_ 数字前缀）。
    """
    parsed_lookup = dd.load_parsed_json_category_lookup(input_dir)
    by_cat: dict[str, list[tuple[str, str, Path, str, list[Path]]]] = defaultdict(list)
    ignored_dirs = set(getattr(dd, "IGNORED_RAW_SCAN_DIRS", ("_json", "__pycache__", "清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库")))
    _is_ignored = getattr(dd, "is_ignored_raw_scan_dirname", None)

    def _skip_dir(name: str) -> bool:
        if not name or name.startswith(".") or name in ignored_dirs:
            return True
        return bool(_is_ignored(name)) if callable(_is_ignored) else False

    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted(
            (d for d in dirs if not _skip_dir(d)),
            key=v4_common.natural_sort_key,
        )
        root_p = Path(root)
        if _skip_dir(root_p.name):
            continue
        img_files = [
            root_p / f
            for f in sorted(files, key=v4_common.natural_sort_key)
            if not f.startswith(".") and Path(f).suffix.lower() in dd.IMAGE_EXTS
        ]
        if not img_files:
            continue

        is_flat, flat_tier, flat_cat_fs = dd._is_flat_category_dir(root_p, img_files, input_dir)
        if is_flat:
            tier, raw_cat_fs = flat_tier, flat_cat_fs
            cat_fs = dd._cat_fs_name(dd.strip_leading_num_prefix(raw_cat_fs))
            cate3 = cat_fs.replace("_", "/")
        else:
            tier, raw_cat_fs = dd._resolve_tier_and_cat_from_rel(input_dir, root_p)
            rel_parts = root_p.relative_to(input_dir).parts
            hit = None
            if len(rel_parts) >= 2:
                hit = parsed_lookup.get(f"{rel_parts[-2]}/{rel_parts[-1]}")
            if hit is None and len(rel_parts) >= 1:
                hit = parsed_lookup.get(rel_parts[-1])
            if hit and hit.get("cate3"):
                cate3 = str(hit["cate3"]).strip()
                cat_fs = dd._cat_fs_name(cate3)
            else:
                cat_fs = dd._cat_fs_name(dd.strip_leading_num_prefix(raw_cat_fs))
                cate3 = cat_fs.replace("_", "/")
        if not dd._match_category_filter(cate3, cat_fs, categories):
            continue

        if is_flat:
            grouped_flat: dict[str, list[tuple[int, Path]]] = defaultdict(list)
            for fp in img_files:
                m = _FLAT_POST_RE.match(fp.stem)
                if m:
                    grouped_flat[m.group(1)].append((int(m.group(2)), fp))
                else:
                    grouped_flat[fp.stem].append((1, fp))
            for pid in sorted(grouped_flat.keys(), key=v4_common.natural_sort_key):
                items_sorted = [
                    x[1] for x in sorted(grouped_flat[pid], key=lambda t: (t[0], v4_common.natural_sort_key(t[1].name)))
                ]
                by_cat[cat_fs].append((tier, cat_fs, root_p, pid, items_sorted))
        else:
            by_cat[cat_fs].append((tier, cat_fs, root_p, root_p.name, img_files))

    for c_fs in by_cat:
        by_cat[c_fs].sort(
            key=lambda u: (
                v4_common.tier_sort_rank(u[0]),
                v4_common.natural_sort_key(u[3]),
                str(u[2]),
            )
        )
    return dict(by_cat)


def _count_dedup_poses(posts: list[dict[str, Any]], threshold: float) -> tuple[int, int]:
    raw_items: list[tuple[float, dict[str, Any], dict[str, Any]]] = []
    for post in posts:
        for im in post.get("images") or []:
            sk = str(im.get("style_kind") or "")
            is_human = (
                sk in ("human_body", "human_closeup")
                or bool(im.get("has_pose"))
                or int(im.get("face_count") or 0) > 0
                or len(im.get("joints") or {}) >= 5
            )
            if post.get("product_mode") != "object" and not is_human:
                continue
            score = float(im.get("sharpness") or 0.0) * 0.01
            if im.get("has_pose"):
                score += 40.0
            if int(im.get("face_count") or 0) > 0 and not im.get("is_hand_near_face"):
                score += 80.0
            raw_items.append((score, post, im))

    raw_items.sort(key=lambda x: x[0], reverse=True)
    seen_vecs: dict[tuple[str, str, str, str, int], list[np.ndarray]] = defaultdict(list)
    unique_cnt = 0
    for _, post, im in raw_items:
        if threshold > 0:
            vec = dd._pose_dedup_vector(im)
            key = (post["body_zone"], im["shot_scale"], post["gender"], post["age_group"], len(vec))
            same = [pv for pv in seen_vecs[key] if pv.shape == vec.shape]
            if same:
                dists = [float(np.linalg.norm(vec - pv) / math.sqrt(len(vec))) for pv in same]
                if min(dists) < threshold:
                    continue
            seen_vecs[key].append(vec)
        unique_cnt += 1
    return len(raw_items), unique_cnt


def _count_dedup_flatlays(posts: list[dict[str, Any]], threshold: float = 0.16) -> tuple[int, int]:
    """统计平铺摆拍候选与基于 16 维空间特征向量的去重独立平铺数。"""
    raw_items: list[tuple[float, dict[str, Any]]] = []
    for post in posts:
        for im in post.get("images") or []:
            if str(im.get("style_kind") or "") != "flatlay_still":
                continue
            mt_pen = float(im.get("meaningful_text_count") or 0) * 18.0
            fg = float(im.get("fg_area_ratio") or 0.25)
            area_bonus = 30.0 if 0.10 <= fg <= 0.65 else 0.0
            score = float(im.get("sharpness") or 0.0) * 0.01 + area_bonus - mt_pen
            raw_items.append((score, im))
    raw_items.sort(key=lambda x: x[0], reverse=True)
    seen_vecs: list[np.ndarray] = []
    unique_cnt = 0
    for _, im in raw_items:
        vec = np.asarray(im.get("spatial_vec") or [0.0] * 16, dtype=np.float32)
        if threshold > 0 and seen_vecs:
            dists = [float(np.linalg.norm(vec - pv) / math.sqrt(max(1, len(vec)))) for pv in seen_vecs if pv.shape == vec.shape]
            if dists and min(dists) < threshold:
                continue
        seen_vecs.append(vec)
        unique_cnt += 1
    return len(raw_items), unique_cnt


def _is_pure_studio_solid_bg(im: dict[str, Any]) -> bool:
    """识别纯白底/纯色无环境棚拍图，仅排除无实景环境的白底图。"""
    colors = im.get("colors") or {}
    if not isinstance(colors, dict):
        return False
    bgu = colors.get("bg_upper")
    bgs = colors.get("bg_side")
    bgl = colors.get("bg_lower")
    if not (bgu and bgs and bgl):
        return False
    ul, us = _hex_luma_sat(bgu)
    sl, ss = _hex_luma_sat(bgs)
    ll, ls = _hex_luma_sat(bgl)
    if not (ul >= 246.0 and sl >= 246.0 and ll >= 246.0 and us <= 6 and ss <= 6 and ls <= 6):
        return False
    tags = {str(t).strip().lower() for t in (im.get("scene_tags") or [])}
    if tags & {"outdoor", "park", "street", "indoor", "wood", "tabletop", "floor_surface", "forest", "camp", "waterfront"}:
        return False
    sv = im.get("spatial_vec") or []
    hi_cells = sum(1 for idx in _WASTE_PERIM_CELLS if idx < len(sv) and float(sv[idx]) >= 0.94)
    return hi_cells >= 9 or not sv


def _is_prescreen_env_view(im: dict[str, Any], pmode: str) -> bool:
    if _is_pure_studio_solid_bg(im):
        return False
    sc = str(im.get("shot_scale") or "").upper()
    ar = float(im.get("person_area_ratio") or 0.0)
    fg = float(im.get("fg_area_ratio") or 0.0)
    if sc in ("MACRO_DETAIL", "HEAD_CLOSEUP") and max(ar, fg) > 0.75:
        return False
    sk = str(im.get("style_kind") or "")
    if sk == "flatlay_still":
        return (0.03 <= fg <= 0.75 or "fg_area_ratio" not in im) and int(im.get("meaningful_text_count") or 0) <= 3
    if max(ar, fg) > 0.75:
        return False
    return int(im.get("meaningful_text_count") or 0) <= 3


def _infer_prescreen_env_homo_key(im: dict[str, Any]) -> tuple[bool, str]:
    """根据已有字段推导空镜预拆组所需的同质键：(is_indoor, daylight|night)。"""
    tags = {str(t).strip().lower() for t in (im.get("scene_tags") or [])}
    if "is_indoor" in im:
        is_ind = bool(im.get("is_indoor"))
    else:
        is_ind = ("indoor" in tags) and ("outdoor" not in tags)
    ltag = str(im.get("lighting_tag") or "").strip().lower()
    has_luma = "mean_luma" in im and im.get("mean_luma") is not None
    is_night = (ltag == "night_trail") or (has_luma and float(im.get("mean_luma") or 128.0) < 72.0)
    return (is_ind, "night" if is_night else "daylight")


def _filter_homogeneous_prescreen_env_views(
    ims: list[dict[str, Any]],
    min_views: int = 3,
) -> list[dict[str, Any]]:
    """源头按 (室内/室外, 白昼/夜晚) 预拆同质子簇，剔除不足 min_views 的异景残图/伪多图帖。"""
    eff_min = max(1, int(min_views or 1))
    if eff_min <= 1 or not ims:
        return list(ims)
    buckets: dict[tuple[bool, str], list[dict[str, Any]]] = defaultdict(list)
    for im in ims:
        buckets[_infer_prescreen_env_homo_key(im)].append(im)
    kept_ids = {
        id(x)
        for grp in buckets.values()
        if len(grp) >= eff_min
        for x in grp
    }
    return [im for im in ims if id(im) in kept_ids]


def _count_valid_env_posts(posts: list[dict[str, Any]], min_views: int = 3) -> tuple[int, int]:
    p_cnt = 0
    v_cnt = 0
    for post in posts:
        pmode = str(post.get("product_mode") or "wearable").strip().lower()
        ok_all = [im for im in (post.get("images") or []) if _is_prescreen_env_view(im, pmode)]
        non_flat = [im for im in ok_all if str(im.get("style_kind") or "") != "flatlay_still"]
        homo_non_flat = _filter_homogeneous_prescreen_env_views(non_flat, min_views=min_views)
        flat_cnt = len(ok_all) - len(non_flat)
        if homo_non_flat:
            p_cnt += 1
            v_cnt += len(homo_non_flat)
        elif min_views <= 1 and flat_cnt >= 1:
            p_cnt += 1
            v_cnt += flat_cnt
    return p_cnt, v_cnt


def select_curated_quota_posts(
    all_posts: list[dict[str, Any]],
    max_poses_per_cat: int,
    max_scene_posts_per_cat: int,
    dedup_threshold: float,
    min_env_views: int = 3,
    max_flatlays_per_cat: int = 15,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """按类目筛选 Top N 不重样动作 + Top K 平铺摆拍 + Top M 多视角空镜帖。"""
    by_cat: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for p in all_posts:
        by_cat[p["cate3"]].append(p)

    selected_post_uids: set[str] = set()
    kept_img_paths_by_post: dict[str, set[str]] = defaultdict(set)
    curated_poses_total = 0
    curated_flatlays_total = 0
    curated_env_posts_total = 0
    curated_env_views_total = 0

    for _, c_posts in sorted(by_cat.items()):
        raw_items: list[tuple[float, dict[str, Any], dict[str, Any]]] = []
        flatlay_items: list[tuple[float, dict[str, Any], dict[str, Any]]] = []
        for post in c_posts:
            for im in post.get("images") or []:
                sk = str(im.get("style_kind") or "")
                is_human = (
                    sk in ("human_body", "human_closeup")
                    or bool(im.get("has_pose"))
                    or int(im.get("face_count") or 0) > 0
                    or len(im.get("joints") or {}) >= 5
                )
                if sk == "flatlay_still":
                    mt_pen = float(im.get("meaningful_text_count") or 0) * 18.0
                    fg = float(im.get("fg_area_ratio") or 0.25)
                    area_bonus = 30.0 if 0.10 <= fg <= 0.65 else 0.0
                    fscore = float(im.get("sharpness") or 0.0) * 0.01 + area_bonus - mt_pen
                    flatlay_items.append((fscore, post, im))
                    if post.get("product_mode") != "object":
                        continue
                elif post.get("product_mode") != "object" and not is_human:
                    continue
                score = float(im.get("sharpness") or 0.0) * 0.01
                if im.get("has_pose"):
                    score += 40.0
                if int(im.get("face_count") or 0) > 0 and not im.get("is_hand_near_face"):
                    score += 80.0
                raw_items.append((score, post, im))
        raw_items.sort(key=lambda x: x[0], reverse=True)
        flatlay_items.sort(key=lambda x: x[0], reverse=True)

        seen_vecs: dict[tuple[str, str, str, str, int], list[np.ndarray]] = defaultdict(list)
        cat_pose_cnt = 0
        for _, post, im in raw_items:
            if max_poses_per_cat > 0 and cat_pose_cnt >= max_poses_per_cat:
                break
            if dedup_threshold > 0:
                vec = dd._pose_dedup_vector(im)
                key = (post["body_zone"], im["shot_scale"], post["gender"], post["age_group"], len(vec))
                same = [pv for pv in seen_vecs[key] if pv.shape == vec.shape]
                if same:
                    dists = [float(np.linalg.norm(vec - pv) / math.sqrt(len(vec))) for pv in same]
                    if min(dists) < dedup_threshold:
                        continue
                seen_vecs[key].append(vec)
            selected_post_uids.add(post["post_uid"])
            kept_img_paths_by_post[post["post_uid"]].add(im["path"])
            cat_pose_cnt += 1
        curated_poses_total += cat_pose_cnt

        if max_flatlays_per_cat != 0:
            seen_fl_vecs: list[np.ndarray] = []
            cat_fl_cnt = 0
            for _, post, im in flatlay_items:
                if max_flatlays_per_cat > 0 and cat_fl_cnt >= max_flatlays_per_cat:
                    break
                vec = np.asarray(im.get("spatial_vec") or [0.0] * 16, dtype=np.float32)
                if seen_fl_vecs:
                    dists = [float(np.linalg.norm(vec - pv) / math.sqrt(max(1, len(vec)))) for pv in seen_fl_vecs if pv.shape == vec.shape]
                    if dists and min(dists) < 0.16:
                        continue
                seen_fl_vecs.append(vec)
                selected_post_uids.add(post["post_uid"])
                kept_img_paths_by_post[post["post_uid"]].add(im["path"])
                cat_fl_cnt += 1
            curated_flatlays_total += cat_fl_cnt

        env_cands: list[tuple[int, dict[str, Any], list[dict[str, Any]]]] = []
        for post in c_posts:
            pmode = str(post.get("product_mode") or "wearable").lower()
            raw_env_ims = [
                im for im in (post.get("images") or [])
                if _is_prescreen_env_view(im, pmode) and str(im.get("style_kind") or "") != "flatlay_still"
            ]
            ok_ims = _filter_homogeneous_prescreen_env_views(raw_env_ims, min_views=min_env_views)
            if len(ok_ims) >= min_env_views:
                env_cands.append((len(ok_ims), post, ok_ims))
        env_cands.sort(key=lambda x: x[0], reverse=True)
        for v_len, post, ok_ims in env_cands[:max_scene_posts_per_cat]:
            selected_post_uids.add(post["post_uid"])
            for im in ok_ims:
                kept_img_paths_by_post[post["post_uid"]].add(im["path"])
            curated_env_posts_total += 1
            curated_env_views_total += v_len

    curated_posts: list[dict[str, Any]] = []
    for post in all_posts:
        uid = post["post_uid"]
        if uid not in selected_post_uids:
            continue
        keep_paths = kept_img_paths_by_post[uid]
        np_post = dict(post)
        np_post["images"] = [im for im in post["images"] if im["path"] in keep_paths]
        if np_post["images"]:
            curated_posts.append(np_post)

    return curated_posts, {
        "curated_posts": len(curated_posts),
        "curated_poses": curated_poses_total,
        "curated_flatlays": curated_flatlays_total,
        "curated_env_posts": curated_env_posts_total,
        "curated_env_views": curated_env_views_total,
    }


def _process_category_units(
    cat_fs: str,
    units: list[tuple[str, str, Path, str, list[Path]]],
    cat_cache_dir: Path,
    *,
    dedup_threshold: float,
    min_side: int,
    min_env_views: int,
    vision_workers: int,
    force_rescan: bool,
    io_pool: concurrent.futures.ThreadPoolExecutor,
    delete_waste: bool = False,
    in_root: Path | None = None,
    waste_log_records: list[dict[str, str]] | None = None,
    scene_mode: str = "curated",
) -> dict[str, Any]:
    eff_scene_mode = (scene_mode or "curated").strip().lower()
    cate3 = cat_fs.replace("_", "/")
    all_raw_imgs = [fp for u in units for fp in u[4]]
    raw_count = len(all_raw_imgs)
    cache_fp = cat_cache_dir / f"{cat_fs}.json"

    if (not force_rescan) and (not delete_waste) and cache_fp.is_file():
        try:
            cached = json.loads(cache_fp.read_text(encoding="utf-8"))
            if (
                isinstance(cached, dict)
                and cached.get("meta", {}).get("raw_files") == raw_count
                and "waste_breakdown" in (cached.get("meta") or {})
                and (eff_scene_mode != "full" or (cached.get("meta") or {}).get("scene_mode") == "full")
            ):
                return cached
        except Exception:
            pass

    t0 = time.monotonic()

    def _check_3_4(fp: Path) -> tuple[Path, bool]:
        ok, _, _ = dd._is_valid_3_4_image(fp, min_side=min_side)
        return fp, ok

    valid_3_4_set: set[Path] = set()
    waste_paths: list[tuple[Path, str]] = []
    for fp, ok in io_pool.map(_check_3_4, all_raw_imgs):
        if ok:
            valid_3_4_set.add(fp)
        else:
            waste_paths.append((fp, "non_3_4_or_small"))
    rejected_ratio_size = raw_count - len(valid_3_4_set)

    valid_3_4_ordered = [fp for fp in all_raw_imgs if fp in valid_3_4_set]

    def _extract_safe(fp: Path) -> tuple[Path, dict[str, Any] | None]:
        try:
            return fp, dd._extract_image_visual_stats(fp)
        except Exception:
            return fp, None

    stats_map: dict[Path, dict[str, Any]] = {}
    non_collage_imgs: list[Path] = []
    rejected_collage = 0
    for fp, st in io_pool.map(_extract_safe, valid_3_4_ordered):
        if st is None:
            rejected_ratio_size += 1
            waste_paths.append((fp, "corrupt_image"))
            continue
        if st["is_collage"]:
            rejected_collage += 1
            waste_paths.append((fp, "collage_grid"))
            continue
        stats_map[fp] = st
        non_collage_imgs.append(fp)

    vision_map = (
        dd._try_run_vision_probe(non_collage_imgs, batch_size=48, max_workers=vision_workers)
        if non_collage_imgs
        else {}
    )

    posts: list[dict[str, Any]] = []
    style_counts: dict[str, int] = {"human_body": 0, "human_closeup": 0, "flatlay_still": 0}
    waste_breakdown: dict[str, int] = {
        "non_3_4_or_small": rejected_ratio_size,
        "collage_grid": rejected_collage,
    }
    valid_image_count = 0
    wearable_human = 0
    obj_imgs = 0
    zv_wearable = 0

    for p_idx, (tier, _, post_dir, post_title, unit_imgs) in enumerate(units, 1):
        prod_mode, body_zone = dd._infer_product_mode_and_zone(cate3, post_title)
        gender, age_group = dd._infer_gender_and_age(cate3, post_title, p_idx)
        analyzed_imgs: list[dict[str, Any]] = []
        keep_imgs = [fp for fp in unit_imgs if fp in stats_map]
        for i_idx, fp in enumerate(keep_imgs, 1):
            st = stats_map[fp]
            v_rec = vision_map.get(str(fp)) or vision_map.get(str(fp.resolve())) or {}
            if v_rec.get("ok"):
                has_pose = bool(v_rec.get("hasBodyPose"))
                face_cnt = int(v_rec.get("faceCount") or 0)
                is_hnf = bool(v_rec.get("isHandNearFace"))
                p_area = float(v_rec.get("personAreaRatio") or 0.0)
                torso_len = float(v_rec.get("torsoLen") or 0.25)
                thigh_r = float(v_rec.get("thighToTorsoRatio") or 1.0)
                joints = _round_floats(v_rec.get("joints") or {}, 4)
                m_txt = int(v_rec.get("meaningfulTextCount") or v_rec.get("textCount") or 0)
                colors = dict(st["colors"])
                colors.update(v_rec.get("colors") or {})
                fg_inst = int(v_rec.get("fgInstanceCount") or 0)
                fg_area = float(v_rec.get("fgAreaRatio") or 0.0)
                fg_corners = int(v_rec.get("fgTouchCorners") or 0)
                fg_bbox = _round_floats(v_rec.get("fgBbox") or [], 4)
                top_labels = _round_floats(v_rec.get("topLabels") or {}, 4)
                margins = _round_floats(v_rec.get("margins") or {}, 4)
                top_head_m = float(v_rec.get("topHeadMargin") or 1.0)
                foot_bot_y = float(v_rec.get("footBottomY") or 0.0)
                m_text_area = float(v_rec.get("meaningfulTextAreaRatio") or 0.0)
                hand_cnt = int(v_rec.get("handCount") or 0)
                max_hand_j = int(v_rec.get("maxHandJointCount") or 0)
                hand_upper = bool(v_rec.get("handNearUpperCenter"))
                dhash_hex = str(v_rec.get("dhash") or "")
            else:
                has_pose = prod_mode == "wearable"
                face_cnt = 1 if (prod_mode == "wearable" and body_zone != "footwear" and i_idx == 1) else 0
                is_hnf = False
                p_area = 0.28 if prod_mode == "wearable" else 0.0
                torso_len = 0.25
                thigh_r = 1.0
                joints = {}
                m_txt = 0
                colors = st["colors"]
                fg_inst = 0
                fg_area = 0.0
                fg_corners = 0
                fg_bbox = []
                top_labels = {}
                margins = {}
                top_head_m = 1.0
                foot_bot_y = 0.0
                m_text_area = 0.0
                hand_cnt = 0
                max_hand_j = 0
                hand_upper = False
                dhash_hex = ""

            im_obj: dict[str, Any] = {
                "path": str(fp),
                "index": i_idx,
                "width": st["width"],
                "height": st["height"],
                "ratio": st["ratio"],
                "sharpness": st["sharpness"],
                "mean_luma": st["mean_luma"],
                "warmth": st["warmth"],
                "focal_mm": st["focal_mm"],
                "f_number": st["f_number"],
                "spatial_vec": _round_floats(st["spatial_vec"], 4),
                "has_pose": has_pose,
                "face_count": face_cnt,
                "is_hand_near_face": is_hnf,
                "person_area_ratio": round(p_area, 3),
                "torso_len": round(torso_len, 4),
                "thigh_to_torso_ratio": round(thigh_r, 4),
                "joints": joints,
                "meaningful_text_count": m_txt,
                "meaningful_text_area_ratio": round(m_text_area, 5),
                "margins": margins,
                "top_head_margin": round(top_head_m, 4),
                "foot_bottom_y": round(foot_bot_y, 4),
                "colors": colors,
                "fg_instance_count": fg_inst,
                "fg_area_ratio": round(fg_area, 4),
                "fg_touch_corners": fg_corners,
                "fg_bbox": fg_bbox,
                "top_labels": top_labels,
                "hand_count": hand_cnt,
                "max_hand_joint_count": max_hand_j,
                "hand_near_upper_center": hand_upper,
                "dhash": dhash_hex,
                "is_white_studio": bool(st.get("is_white_studio", False)),
                "fg_salience": st.get("fg_salience", 0.0),
            }

            style_kind, waste_reason = classify_image_style_and_waste(im_obj, prod_mode=prod_mode, cate3=cate3)
            if waste_reason:
                if eff_scene_mode == "full" and (not delete_waste) and _is_raw_all_scene_eligible(im_obj):
                    im_obj["pose_waste_reason"] = waste_reason
                    style_kind = "human_closeup" if p_area > 0.07 else "human_body"
                else:
                    waste_breakdown[waste_reason] = waste_breakdown.get(waste_reason, 0) + 1
                    waste_paths.append((fp, waste_reason))
                    continue

            im_obj["style_kind"] = style_kind
            slot, shot_scale = dd._infer_slot_and_scale(im_obj, body_zone, prod_mode, i_idx)
            if style_kind == "flatlay_still":
                slot = "DETAIL_POV" if prod_mode != "object" else slot
                shot_scale = "OBJ_HERO" if i_idx == 1 else "OBJ_SIDE45"
            ltag, is_indoor, has_seating, scene_tags = dd._infer_lighting_and_scene_meta(post_title, cate3, im_obj)
            if style_kind == "flatlay_still" and "style:flatlay" not in scene_tags:
                scene_tags = list(scene_tags) + ["style:flatlay"]
            im_obj.update({
                "slot": slot,
                "shot_scale": shot_scale,
                "lighting_tag": ltag,
                "is_indoor": is_indoor,
                "has_seating": has_seating,
                "scene_tags": scene_tags,
            })
            analyzed_imgs.append(im_obj)
            valid_image_count += 1
            style_counts[style_kind] = style_counts.get(style_kind, 0) + 1

            is_human = style_kind in ("human_body", "human_closeup")
            if prod_mode == "object":
                obj_imgs += 1
            elif is_human:
                wearable_human += 1
            else:
                zv_wearable += 1

        if analyzed_imgs:
            posts.append({
                "post_id": post_title,
                "post_uid": f"{dd._cat_fs_name(cate3)}/{tier}/{post_title}",
                "post_order": p_idx,
                "dir": str(post_dir),
                "tier": tier,
                "cate3": cate3,
                "product_mode": prod_mode,
                "body_zone": body_zone,
                "gender": "none" if prod_mode == "object" else gender,
                "age_group": "all" if prod_mode == "object" else age_group,
                "images": analyzed_imgs,
            })

    deleted_count = 0
    if delete_waste and waste_paths:
        resolved_root = in_root.resolve() if in_root else None
        for wfp, wreason in waste_paths:
            try:
                rwfp = wfp.resolve()
                if resolved_root and not rwfp.is_relative_to(resolved_root):
                    continue
                if rwfp.is_file():
                    rwfp.unlink()
                    deleted_count += 1
                    if waste_log_records is not None:
                        waste_log_records.append({"path": str(wfp), "cate3": cate3, "reason": wreason})
            except OSError:
                continue

    raw_poses, dedup_poses = _count_dedup_poses(posts, dedup_threshold)
    raw_flatlays, dedup_flatlays = _count_dedup_flatlays(posts, threshold=0.16)
    env_posts, env_views = _count_valid_env_posts(posts, min_views=min_env_views)

    eff_raw_after = (raw_count - deleted_count) if delete_waste else raw_count
    payload = {
        "meta": {
            "cat_fs": cat_fs,
            "cate3": cate3,
            "scene_mode": eff_scene_mode,
            "raw_files": eff_raw_after,
            "raw_files_before_delete": raw_count,
            "deleted_waste_files": deleted_count,
            "valid_3_4_files": (valid_image_count if delete_waste else len(valid_3_4_ordered)),
            "rejected_ratio_or_size": rejected_ratio_size,
            "rejected_collage": rejected_collage,
            "waste_breakdown": waste_breakdown,
            "valid_posts": len(posts),
            "valid_images": valid_image_count,
            "human_body_imgs": style_counts.get("human_body", 0),
            "human_closeup_imgs": style_counts.get("human_closeup", 0),
            "flatlay_still_imgs": style_counts.get("flatlay_still", 0),
            "wearable_human_imgs": wearable_human,
            "object_imgs": obj_imgs,
            "zero_vision_wearable_imgs": zv_wearable,
            "raw_pose_candidates": raw_poses,
            "dedup_unique_poses": dedup_poses,
            "raw_flatlay_candidates": raw_flatlays,
            "dedup_unique_flatlays": dedup_flatlays,
            "qualified_env_posts": env_posts,
            "qualified_env_views": env_views,
            "elapsed_sec": round(time.monotonic() - t0, 2),
        },
        "posts": posts,
    }
    v4_common.save_json_atomic(cache_fp, payload)
    return payload


def finalize_prescreen_outputs(
    *,
    in_dir: Path,
    out_root: Path,
    categories: list[str] | None,
    active_cats: set[str],
    cat_summaries: list[dict[str, Any]],
    all_posts: list[dict[str, Any]],
    active_posts: list[dict[str, Any]],
    dedup_threshold: float,
    max_poses_per_cat: int,
    max_flatlays_per_cat: int,
    max_scene_posts_per_cat: int,
    min_env_views: int,
    min_side: int,
    wall_min: float,
    waste_log_records: list[dict[str, str]] | None = None,
) -> dict[str, Any]:
    """统一聚合全库三风格统计、导出全部标准缓存并生成漏斗报告。"""
    cache_dir = out_root / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)

    tot_raw = sum(m["raw_files"] for m in cat_summaries)
    tot_raw_before = sum(int(m.get("raw_files_before_delete", m["raw_files"])) for m in cat_summaries)
    tot_deleted = sum(int(m.get("deleted_waste_files", 0)) for m in cat_summaries)
    tot_34 = sum(m["valid_3_4_files"] for m in cat_summaries)
    tot_rej_rs = sum(m["rejected_ratio_or_size"] for m in cat_summaries)
    tot_rej_col = sum(m["rejected_collage"] for m in cat_summaries)
    tot_valid_imgs = sum(m["valid_images"] for m in cat_summaries)
    tot_wear_human = sum(m["wearable_human_imgs"] for m in cat_summaries)
    tot_obj = sum(m["object_imgs"] for m in cat_summaries)
    tot_zv = sum(m["zero_vision_wearable_imgs"] for m in cat_summaries)

    style_totals: dict[str, int] = {"human_body": 0, "human_closeup": 0, "flatlay_still": 0}
    waste_totals: dict[str, int] = {}
    for m in cat_summaries:
        style_totals["human_body"] += int(m.get("human_body_imgs", 0))
        style_totals["human_closeup"] += int(m.get("human_closeup_imgs", 0))
        style_totals["flatlay_still"] += int(m.get("flatlay_still_imgs", 0))
        for wk, wv in (m.get("waste_breakdown") or {}).items():
            waste_totals[wk] = waste_totals.get(wk, 0) + int(wv)

    _, tot_dedup_poses = _count_dedup_poses(all_posts, dedup_threshold)
    _, tot_dedup_flatlays = _count_dedup_flatlays(all_posts, threshold=0.16)
    tot_env_posts, tot_env_views = _count_valid_env_posts(all_posts, min_views=min_env_views)

    curated_posts, curated_stats = select_curated_quota_posts(
        all_posts,
        max_poses_per_cat=max_poses_per_cat,
        max_scene_posts_per_cat=max_scene_posts_per_cat,
        dedup_threshold=dedup_threshold,
        min_env_views=min_env_views,
        max_flatlays_per_cat=max_flatlays_per_cat,
    )

    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts.json", all_posts)
    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_curated_quota.json", curated_posts)

    if waste_log_records:
        manifest_p = out_root / "deleted_waste_manifest.jsonl"
        with manifest_p.open("w", encoding="utf-8") as mf:
            for rec in waste_log_records:
                mf.write(json.dumps(rec, ensure_ascii=False) + "\n")

    core_db_report: dict[str, Any] | None = None
    if active_posts:
        _, act_dedup_poses = _count_dedup_poses(active_posts, dedup_threshold)
        _, act_dedup_flatlays = _count_dedup_flatlays(active_posts, threshold=0.16)
        act_env_posts, act_env_views = _count_valid_env_posts(active_posts, min_views=min_env_views)
        active_curated_posts, active_curated_stats = select_curated_quota_posts(
            active_posts,
            max_poses_per_cat=max_poses_per_cat,
            max_scene_posts_per_cat=max_scene_posts_per_cat,
            dedup_threshold=dedup_threshold,
            min_env_views=min_env_views,
            max_flatlays_per_cat=max_flatlays_per_cat,
        )
        v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_core_db.json", active_posts)
        v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_core11.json", active_posts)
        core_db_report = {
            "raw_files": sum(m["raw_files"] for m in cat_summaries if m["cat_fs"] in active_cats),
            "final_clean_images": sum(m["valid_images"] for m in cat_summaries if m["cat_fs"] in active_cats),
            "dedup_unique_poses": act_dedup_poses,
            "dedup_unique_flatlays": act_dedup_flatlays,
            "qualified_env_posts": act_env_posts,
            "qualified_env_views": act_env_views,
            "curated_quota": active_curated_stats,
            "curated_posts_saved": len(active_curated_posts),
            "est_pro6000_hours_curated": round(
                (
                    active_curated_stats["curated_poses"] * 6.5
                    + active_curated_stats["curated_flatlays"] * 0.2
                    + active_curated_stats["curated_env_views"] * 6.8
                )
                / 3600.0,
                2,
            ),
            "est_pro6000_qwen21_hours_curated": round(
                (
                    active_curated_stats["curated_poses"] * 1.8
                    + active_curated_stats["curated_flatlays"] * 0.15
                    + active_curated_stats["curated_env_views"] * 1.9
                )
                / 3600.0,
                2,
            ),
        }

    report: dict[str, Any] = {
        "input_dir": str(in_dir),
        "out_dir": str(out_root),
        "filtered_categories": categories or ["ALL"],
        "elapsed_minutes": wall_min,
        "categories_total": len(cat_summaries),
        "dedup_threshold": dedup_threshold,
        "max_poses_per_cat": max_poses_per_cat,
        "max_flatlays_per_cat": max_flatlays_per_cat,
        "max_scene_posts_per_cat": max_scene_posts_per_cat,
        "core_db_categories": sorted(active_cats),
        "funnel_all": {
            "total_raw_files": tot_raw,
            "total_raw_files_before_delete": tot_raw_before,
            "deleted_waste_files": tot_deleted,
            "rejected_non_3_4_or_small": tot_rej_rs,
            "valid_3_4_files": tot_34,
            "rejected_collage": tot_rej_col,
            "waste_breakdown": waste_totals,
            "final_clean_images": tot_valid_imgs,
            "final_clean_posts": len(all_posts),
            "style_human_body_images": style_totals["human_body"],
            "style_human_closeup_images": style_totals["human_closeup"],
            "style_flatlay_still_images": style_totals["flatlay_still"],
            "wearable_human_images": tot_wear_human,
            "object_category_images": tot_obj,
            "zero_vision_wearable_images": tot_zv,
            "dedup_unique_poses": tot_dedup_poses,
            "dedup_unique_flatlays": tot_dedup_flatlays,
            "qualified_env_posts": tot_env_posts,
            "qualified_env_views": tot_env_views,
            "curated_quota": curated_stats,
            "est_pro6000_hours_curated": round(
                (
                    curated_stats["curated_poses"] * 6.5
                    + curated_stats["curated_flatlays"] * 0.2
                    + curated_stats["curated_env_views"] * 6.8
                )
                / 3600.0,
                2,
            ),
            "est_pro6000_hours_dedup_all": round(
                (tot_dedup_poses * 6.5 + tot_dedup_flatlays * 0.2 + tot_env_views * 6.8) / 3600.0,
                2,
            ),
            "est_pro6000_qwen21_hours_curated": round(
                (
                    curated_stats["curated_poses"] * 1.8
                    + curated_stats["curated_flatlays"] * 0.15
                    + curated_stats["curated_env_views"] * 1.9
                )
                / 3600.0,
                2,
            ),
            "est_pro6000_qwen21_hours_dedup_all": round(
                (tot_dedup_poses * 1.8 + tot_dedup_flatlays * 0.15 + tot_env_views * 1.9) / 3600.0,
                2,
            ),
        },
        "funnel_core_db": core_db_report,
        "top20_categories": sorted(cat_summaries, key=lambda x: x["raw_files"], reverse=True)[:20],
        "all_categories": cat_summaries,
    }
    v4_common.save_json_atomic(out_root / "prescreen_report.json", report)

    total_waste = sum(waste_totals.values())
    md_lines = [
        "# 实拍图库零 GPU 多核预筛与三风格分流报告（v4.9）\n",
        f"- 输入目录：`{in_dir}`",
        f"- 输出目录：`{out_root}`",
        f"- 耗时：**{wall_min} 分钟**（0 GPU 费）",
        f"- 原始文件：**{tot_raw_before:,}**（{len(cat_summaries)} 个类目）｜ 已物理删废：**{tot_deleted:,}**｜ 磁盘留存：**{tot_raw:,}**",
        f"- 剔除全部废片合计：**-{total_waste:,}**（非 3:4 / `<{min_side}px` `{tot_rej_rs:,}`、拼图 `{tot_rej_col:,}`、纯景图 `{waste_totals.get('pure_scenery_no_subject', 0) + waste_totals.get('pure_landscape_terrain', 0):,}`、海报/参数表/包装袋 `{waste_totals.get('poster_table_tag_screenshot', 0):,}`、纯纸箱 `{waste_totals.get('packaging_box_clutter', 0):,}`、纯面料微距 `{waste_totals.get('full_bleed_fabric_macro', 0):,}`、白底 `{waste_totals.get('ecommerce_white_studio', 0):,}`、糊片过曝 `{waste_totals.get('blur_or_exposure', 0):,}`）",
        f"- 合格有效净图：**{tot_valid_imgs:,}**（{len(all_posts):,} 帖）",
        f"  - 真人全身/半身穿搭（`human_body`）：**{style_totals['human_body']:,}**",
        f"  - 真人上脚/手部/细节特写（`human_closeup`）：**{style_totals['human_closeup']:,}**",
        f"  - 无人物平铺摆拍/静物陈列（`flatlay_still`）：**{style_totals['flatlay_still']:,}**（PRO 6000 线框 0.08s/张）",
        f"- 骨骼去重后（`threshold={dedup_threshold}`）不重样动作：**{tot_dedup_poses:,} 张** + 不重样平铺摆拍：**{tot_dedup_flatlays:,} 张** + 合格多视角空镜：**{tot_env_posts:,} 帖 / {tot_env_views:,} 张**（PRO 6000 Qwen-Image-2.1 两阶段预计 **{report['funnel_all']['est_pro6000_qwen21_hours_dedup_all']} 小时**｜原 H3 基准约 {report['funnel_all']['est_pro6000_hours_dedup_all']} 小时）",
        f"- 精品配额池（每类目 Top{max_poses_per_cat} 动作 + Top{max_flatlays_per_cat} 平铺 + Top{max_scene_posts_per_cat} 空镜帖）：**{curated_stats['curated_poses']:,} 张动作 + {curated_stats['curated_flatlays']:,} 张平铺 + {curated_stats['curated_env_views']:,} 张空镜**（PRO 6000 Qwen-Image-2.1 两阶段预计 **{report['funnel_all']['est_pro6000_qwen21_hours_curated']} 小时**｜原 H3 基准约 {report['funnel_all']['est_pro6000_hours_curated']} 小时）\n",
        "## 前 20 大类目漏斗明细\n",
        "| 类目 | 有效净图 | 穿戴动作(全身+特写) | 平铺摆拍(去重) | 合格空镜帖(视角数) |",
        "| :--- | ---: | ---: | ---: | ---: |",
    ]
    for m in report["top20_categories"]:
        md_lines.append(
            f"| {m['cate3']} | {m['valid_images']:,} | {m['dedup_unique_poses']:,} | {m.get('dedup_unique_flatlays', 0):,} | {m['qualified_env_posts']:,} ({m['qualified_env_views']:,}) |"
        )
    (out_root / "prescreen_summary.md").write_text("\n".join(md_lines) + "\n", encoding="utf-8")

    return {
        "status": "ok",
        "out_dir": str(out_root),
        "categories_total": len(cat_summaries),
        "funnel_all": report["funnel_all"],
        "funnel_core_db": core_db_report,
        "report_path": str(out_root / "prescreen_report.json"),
        "summary_path": str(out_root / "prescreen_summary.md"),
    }


def _run_v7_supplement_probe(
    image_paths: list[Path],
    batch_size: int = 64,
    max_workers: int = 6,
) -> dict[str, dict[str, Any]]:
    """调用新版 Apple Vision 探针 --v7-supplement 增量补测手部骨骼、前景掩码、分类标签与 dhash。"""
    import subprocess
    import tempfile

    if not image_paths:
        return {}
    try:
        bin_path = dd._ensure_vision_binary()
    except Exception:
        return {}
    if not bin_path.is_file():
        return {}
    chunks = [image_paths[i : i + batch_size] for i in range(0, len(image_paths), batch_size)]

    def _run_chunk(chunk_paths: list[Path]) -> list[dict[str, Any]]:
        chunk = [str(p) for p in chunk_paths]
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as tf:
            json.dump(chunk, tf, ensure_ascii=False)
            tf_path = tf.name
        try:
            raw = subprocess.check_output([str(bin_path), "--v7-supplement", tf_path], text=True)
            res = json.loads(raw)
            return res if isinstance(res, list) else []
        except Exception:
            return []
        finally:
            try:
                os.unlink(tf_path)
            except OSError:
                pass

    out: dict[str, dict[str, Any]] = {}
    eff_workers = max(1, min(max_workers, len(chunks)))
    if eff_workers == 1:
        results = [_run_chunk(ch) for ch in chunks]
    else:
        with concurrent.futures.ThreadPoolExecutor(max_workers=eff_workers) as ex:
            results = list(ex.map(_run_chunk, chunks))
    for items in results:
        for item in items:
            if isinstance(item, dict) and item.get("path"):
                out[item["path"]] = item
    return out


_FLOOR_LAYOUT_CATE3_HINTS = (
    "冰箱", "洗衣机", "干衣机", "洗烘", "空调", "扫地机", "扫地机器人", "洗地机", "吸尘器",
    "空气净化器", "加湿器", "除湿机", "沙发", "茶几", "餐桌", "书桌", "办公桌", "床垫",
    "衣柜", "鞋柜", "电视柜", "行李箱", "拉杆箱", "登机箱", "猫爬架", "猫砂盆", "电动车",
    "摩托车", "自行车", "婴儿车", "推车", "帐篷", "天幕", "折叠椅", "露营车", "露营桌椅",
)


def _classify_v7_pose_pool(post: dict[str, Any], im: dict[str, Any]) -> str | None:
    """严格按真实可见人体部位与品格归入 v7.1 七大动作/构图池（含地面构图，不按品类强行误分）。"""
    pmode = str(post.get("product_mode") or "wearable").strip().lower()
    cate3 = str(post.get("cate3") or "").strip()
    sk = str(im.get("style_kind") or "")
    is_floor_cat = any(k in cate3 for k in _FLOOR_LAYOUT_CATE3_HINTS)
    if sk == "flatlay_still":
        if pmode != "object":
            return None
        return f"地面构图/{cate3}" if is_floor_cat else f"静物构图/{cate3}"
    if pmode == "object":
        if int(im.get("max_hand_joint_count") or 0) >= 8 or bool(im.get("has_pose")):
            return f"手部特写/{cate3}"
        return f"地面构图/{cate3}" if is_floor_cat else f"静物构图/{cate3}"

    j = im.get("joints") or {}

    def _j_ok(k: str, conf: float = 0.25) -> bool:
        return k in j and float(j[k].get("confidence", 0.0)) >= conf and 0.015 <= float(j[k].get("y", 0.0)) <= 0.985

    has_head = (
        _j_ok("head_joint", 0.30)
        and (int(im.get("face_count") or 0) > 0 or ("left_eye_joint" in j or "right_eye_joint" in j))
        and float((j.get("head_joint") or {}).get("y", 0.0)) >= 0.03
    )
    has_sh = _j_ok("neck_1_joint", 0.25) and _j_ok("left_shoulder_1_joint", 0.25) and _j_ok("right_shoulder_1_joint", 0.25)
    has_hip = _j_ok("left_upLeg_joint", 0.22) and _j_ok("right_upLeg_joint", 0.22)
    has_knee = _j_ok("left_leg_joint", 0.22) and _j_ok("right_leg_joint", 0.22)
    has_feet = _j_ok("left_foot_joint", 0.22) and _j_ok("right_foot_joint", 0.22)
    has_arms = sum(1 for k in ("left_forearm_joint", "right_forearm_joint", "left_hand_joint", "right_hand_joint") if _j_ok(k, 0.22)) >= 3

    # 无头无肩的纯小腿/双脚上脚照 -> 下肢鞋履（保护 2-2.jpg 等优质低机位鞋图）
    if (not has_head) and (not _j_ok("neck_1_joint", 0.20)):
        labels = im.get("top_labels") or {}
        max_shoe_lbl = max((float(labels.get(k) or 0.0) for k in _FOOTWEAR_LABEL_KEYS), default=0.0)
        leg_cnt = sum(1 for k in ("left_upLeg_joint", "right_upLeg_joint", "left_leg_joint", "right_leg_joint", "left_foot_joint", "right_foot_joint") if _j_ok(k, 0.22))
        if leg_cnt >= 4 and (_j_ok("left_foot_joint", 0.25) or _j_ok("right_foot_joint", 0.25)):
            return "下肢鞋履"
        if sk == "human_closeup" and max_shoe_lbl >= 0.30 and post.get("body_zone") == "footwear":
            return "下肢鞋履"
        if sk == "human_closeup" and post.get("body_zone") == "handwear" and int(im.get("max_hand_joint_count") or 0) >= 10 and (not bool(im.get("hand_near_upper_center"))):
            return f"手部特写/{cate3}"
        return None

    if not (has_head and has_sh and (not bool(im.get("is_hand_near_face")))):
        return None

    if has_hip and has_knee and has_feet:
        hip_y = 0.5 * (float(j["left_upLeg_joint"]["y"]) + float(j["right_upLeg_joint"]["y"]))
        knee_y = 0.5 * (float(j["left_leg_joint"]["y"]) + float(j["right_leg_joint"]["y"]))
        foot_y = 0.5 * (float(j["left_foot_joint"]["y"]) + float(j["right_foot_joint"]["y"]))
        sh_y = 0.5 * (float(j["left_shoulder_1_joint"]["y"]) + float(j["right_shoulder_1_joint"]["y"]))
        torso_h = max(0.08, hip_y - sh_y)
        thigh_dy = knee_y - hip_y
        if thigh_dy < 0.36 * torso_h or (foot_y - hip_y) < 1.25 * torso_h:
            return "人物坐姿"
        return "人物全身"

    if has_arms and not has_feet:
        return "人物半身"
    return None


def _extract_v7_bone_vec(im: dict[str, Any], pool_name: str) -> tuple[np.ndarray, np.ndarray] | None:
    """提取 14 段人体骨骼方向单位向量与有效掩码（彻底消除缺失关节点 [0,0] 填充导致的假差异）。"""
    j = im.get("joints") or {}
    bv = np.zeros((len(_V7_BONES), 2), dtype=np.float32)
    bm = np.zeros((len(_V7_BONES),), dtype=bool)
    for idx, (a, b) in enumerate(_V7_BONES):
        if a in j and b in j and float(j[a].get("confidence", 0.0)) >= 0.22 and float(j[b].get("confidence", 0.0)) >= 0.22:
            dx = float(j[b]["x"]) - float(j[a]["x"])
            dy = float(j[b]["y"]) - float(j[a]["y"])
            ln = math.hypot(dx, dy)
            if ln > 1e-3:
                bv[idx, 0] = dx / ln
                bv[idx, 1] = dy / ln
                bm[idx] = True
    min_bones = 8 if pool_name in ("人物全身", "人物坐姿") else (5 if pool_name == "人物半身" else 2)
    if int(bm.sum()) < min_bones:
        return None
    return bv, bm


def _hex_to_rgb_unit(h: Any) -> list[float]:
    s = str(h or "").strip().lstrip("#")
    if len(s) != 6:
        return [0.5, 0.5, 0.5]
    try:
        return [int(s[0:2], 16) / 255.0, int(s[2:4], 16) / 255.0, int(s[4:6], 16) / 255.0]
    except ValueError:
        return [0.5, 0.5, 0.5]


def _build_env_post_sig(ok_ims: list[dict[str, Any]]) -> np.ndarray:
    feats = []
    for im in ok_ims[:4]:
        c = im.get("colors") or {}
        rgb = _hex_to_rgb_unit(c.get("bg_upper")) + _hex_to_rgb_unit(c.get("bg_side")) + _hex_to_rgb_unit(c.get("bg_lower"))
        sv = [float(x) for x in (im.get("spatial_vec") or [0.5] * 16)[:16]]
        if len(sv) < 16:
            sv = sv + [0.5] * (16 - len(sv))
        feats.append(rgb + sv)
    return np.mean(np.asarray(feats, dtype=np.float32), axis=0)


def _is_v7_env_view(im: dict[str, Any], pmode: str) -> bool:
    if _is_pure_studio_solid_bg(im):
        return False
    sc = str(im.get("shot_scale") or "").upper()
    ar = float(im.get("person_area_ratio") or 0.0)
    fg = float(im.get("fg_area_ratio") or 0.0)
    if sc in ("MACRO_DETAIL", "HEAD_CLOSEUP") and max(ar, fg) > 0.75:
        return False
    sk = str(im.get("style_kind") or "")
    if sk == "flatlay_still":
        return (0.03 <= fg <= 0.75 or "fg_area_ratio" not in im) and int(im.get("meaningful_text_count") or 0) <= 3
    if max(ar, fg) > 0.75:
        return False
    return int(im.get("meaningful_text_count") or 0) <= 3


def _is_raw_all_scene_eligible(im: dict[str, Any]) -> bool:
    """判定单图在 scene_mode='full' 下是否具备 raw_all 全量实景底图资格（对齐 scene_distiller allow_all_valid）。"""
    if _is_pure_studio_solid_bg(im):
        return False
    if bool(im.get("is_white_studio")):
        tags = {str(t).strip().lower() for t in (im.get("scene_tags") or [])}
        if not (tags & {"outdoor", "park", "street", "wood", "tabletop", "floor_surface", "forest", "camp", "waterfront"}):
            return False
    sh = float(im.get("sharpness") or 0.0)
    lu = float(im.get("mean_luma") or 0.0)
    if sh < 35.0 or lu < 18.0 or lu > 246.0:
        return False
    if int(im.get("meaningful_text_count") or 0) > 9:
        return False
    pa = float(im.get("person_area_ratio") or 0.0)
    fg = float(im.get("fg_area_ratio") or 0.0)
    return max(pa, fg) <= 0.90


def select_v70_dedup_full_queue(
    all_posts: list[dict[str, Any]],
    *,
    pose_dedup_angle: float = 12.0,
    env_dedup_threshold: float = 0.0,
    min_env_views: int = 3,
    baseline_cache_paths: list[Path] | None = None,
    out_cache_dir: Path | None = None,
    exclude_input_dir: Path | None = None,
    scene_mode: str = "curated",
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """
    v7.0 真·去重全量队列筛选（跨池、跨品类、镜像等价）：
    1) 预加载精品池已入库/待产动作与空镜特征作为已占坑底库；
    2) 穿戴四池使用 14 段骨骼夹角差 (>= pose_dedup_angle 度) + 左右镜像合并；
    3) 无全身骨骼的纯低机位下肢鞋履与静物使用 spatial_vec / dHash 去重（压制海量相似鞋脚照）；
    4) 空镜在 curated 下按单图 dHash<=4 去重；在 scene_mode='full' 下按 raw_all 全量保留；
    5) 返回精准打标 (_skip_pose / _skip_env / _skip_env_view) 的帖子子集与分池明细。
    """
    eff_scene_mode = (scene_mode or "curated").strip().lower()
    chord_thr = 2.0 * math.sin(math.radians(pose_dedup_angle) * 0.5)
    pose_pools: dict[str, list[tuple[np.ndarray, np.ndarray]]] = defaultdict(list)
    lowshoe_closeup_sigs: list[tuple[str, np.ndarray]] = []
    obj_still_sigs: dict[str, list[tuple[str, np.ndarray]]] = defaultdict(list)
    env_sigs: dict[bool, list[np.ndarray]] = {True: [], False: []}
    flatlay_env_sigs: dict[bool, list[tuple[str, np.ndarray]]] = {True: [], False: []}

    # 1. 加载输出资产库 .distill_cache 与既有底库作跨库排重（同输入目录幂等跳过不自锁，绝不计入尚未清洗的「剩余类目」）
    default_baselines: list[Path] = []
    if out_cache_dir is not None:
        out_q = Path(out_cache_dir).expanduser().resolve() / "v40_scanned_posts_curated_quota.json"
        default_baselines.append(out_q)
    default_baselines.extend([
        Path("/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json"),
        Path("/Volumes/H/运动户外_精品池/在产类目/.distill_cache/v40_scanned_posts_curated_quota.json"),
    ])
    excl_root = exclude_input_dir.expanduser().resolve() if exclude_input_dir is not None else None
    seen_base_img_keys: set[tuple[str, int, str]] = set()
    for bp in (baseline_cache_paths if baseline_cache_paths is not None else default_baselines):
        if not bp.is_file():
            continue
        try:
            active_curated_cats: set[str] | None = None
            bp_root = bp.parent.parent
            if (bp_root / "剩余类目").is_dir() and ((bp_root / "已经清洗").is_dir() or (bp_root / "在产类目").is_dir()):
                active_curated_cats = set()
                for sub_name in ("已经清洗", "在产类目"):
                    sub_dir = bp_root / sub_name
                    if sub_dir.is_dir():
                        for cd in sub_dir.iterdir():
                            if cd.is_dir() and not cd.name.startswith("."):
                                active_curated_cats.add(cd.name)
                                active_curated_cats.add(cd.name.replace("_", "/"))

            b_posts = json.loads(bp.read_text(encoding="utf-8"))
            for post in b_posts if isinstance(b_posts, list) else []:
                c3 = str(post.get("cate3") or "")
                if active_curated_cats is not None and c3 not in active_curated_cats and c3.replace("/", "_") not in active_curated_cats:
                    continue
                puid = str(post.get("post_uid") or "")
                pmode = str(post.get("product_mode") or "wearable").lower()
                wear_ok = []
                for im_i, im in enumerate(post.get("images") or []):
                    im_pth_raw = str(im.get("path") or "").strip()
                    if excl_root is not None and im_pth_raw:
                        try:
                            if Path(im_pth_raw).expanduser().resolve().is_relative_to(excl_root):
                                continue
                        except Exception:
                            pass
                    bkey = (puid, int(im.get("index") or im_i), str(Path(im_pth_raw).name))
                    if bkey in seen_base_img_keys:
                        continue
                    seen_base_img_keys.add(bkey)
                    vp = _classify_v7_pose_pool(post, im)
                    if vp in ("人物全身", "人物坐姿", "人物半身", "下肢鞋履"):
                        bv_pair = _extract_v7_bone_vec(im, vp)
                        if bv_pair is not None:
                            pose_pools[vp].append(bv_pair)
                        elif vp == "下肢鞋履":
                            sv = np.asarray(im.get("spatial_vec") or [0.5] * 16, dtype=np.float32)
                            lowshoe_closeup_sigs.append((str(im.get("dhash") or ""), sv))
                    if _is_v7_env_view(im, pmode):
                        if str(im.get("style_kind") or "") == "flatlay_still":
                            flatlay_env_sigs[bool(im.get("is_indoor"))].append((str(im.get("dhash") or ""), _build_env_post_sig([im])))
                        else:
                            wear_ok.append(im)
                if len(wear_ok) >= min_env_views:
                    env_sigs[bool(wear_ok[0].get("is_indoor"))].append(_build_env_post_sig(wear_ok))
        except Exception:
            continue

    # 2. 对待洗全量图片打分并排序（优先保留有清晰人脸、完整正面且更锐利的图；过滤仅场景复用图）
    pose_cands: list[tuple[float, str, dict[str, Any], dict[str, Any]]] = []
    for post in all_posts:
        pmode_p = str(post.get("product_mode") or "wearable")
        cate3_p = str(post.get("cate3") or "")
        for im in post.get("images") or []:
            if im.get("pose_waste_reason"):
                continue
            if eff_scene_mode == "full":
                _, strict_wr = classify_image_style_and_waste(im, prod_mode=pmode_p, cate3=cate3_p, strict_v70=True)
                if strict_wr:
                    continue
            vp = _classify_v7_pose_pool(post, im)
            if vp is None:
                continue
            sc = float(im.get("sharpness") or 0.0) * 0.01
            if bool(im.get("has_pose")):
                sc += 40.0
            if int(im.get("face_count") or 0) > 0 and not bool(im.get("is_hand_near_face")):
                sc += 80.0
            if int(im.get("meaningful_text_count") or 0) == 0:
                sc += 15.0
            pose_cands.append((sc, vp, post, im))
    pose_cands.sort(key=lambda x: x[0], reverse=True)

    selected_pose_paths: set[str] = set()
    pose_pool_counts: Counter[str] = Counter()

    def _is_bone_dup(vp: str, bv: np.ndarray, bm: np.ndarray) -> bool:
        ex = pose_pools[vp]
        if not ex:
            return False
        bv_f = bv[_V7_BONE_SWAP].copy()
        bv_f[:, 0] *= -1.0
        bv_f[1, :] *= -1.0
        bm_f = bm[_V7_BONE_SWAP]
        ex_v = np.stack([e[0] for e in ex], axis=0)
        ex_m = np.stack([e[1] for e in ex], axis=0)
        min_b = 8 if vp in ("人物全身", "人物坐姿") else (5 if vp == "人物半身" else 2)
        for v_try, m_try in ((bv, bm), (bv_f, bm_f)):
            both = ex_m & m_try[None, :]
            nb = both.sum(axis=1)
            chords = np.sqrt(((ex_v - v_try[None, :]) ** 2).sum(axis=2)) * both
            valid = nb >= min_b
            if valid.any():
                mc = np.where(valid, chords.sum(axis=1) / np.maximum(1, nb), 999.0)
                if float(mc.min()) < chord_thr:
                    return True
        return False

    for _, vp, post, im in pose_cands:
        pth = str(im.get("path") or "")
        if vp in ("人物全身", "人物坐姿", "人物半身", "下肢鞋履"):
            bv_pair = _extract_v7_bone_vec(im, vp)
            if bv_pair is not None:
                bv, bm = bv_pair
                if _is_bone_dup(vp, bv, bm):
                    continue
                pose_pools[vp].append((bv, bm))
                selected_pose_paths.add(pth)
                pose_pool_counts[vp] += 1
            elif vp == "下肢鞋履":
                # 无全身骨骼的低机位纯双脚踩地特写（最多按空间特征与 dHash 去重后保留，防数百双相似小白鞋泛滥）
                dh = str(im.get("dhash") or "")
                sv = np.asarray(im.get("spatial_vec") or [0.5] * 16, dtype=np.float32)
                dup = False
                if lowshoe_closeup_sigs:
                    if dh and any(_dhash_hamming(dh, odh) <= 12 for odh, _ in lowshoe_closeup_sigs if odh):
                        dup = True
                    else:
                        dists = [float(np.linalg.norm(sv - osv) / 4.0) for _, osv in lowshoe_closeup_sigs if osv.shape == sv.shape]
                        if dists and min(dists) < 0.145:
                            dup = True
                if dup or pose_pool_counts["下肢鞋履_无骨骼特写"] >= 180:
                    continue
                lowshoe_closeup_sigs.append((dh, sv))
                selected_pose_paths.add(pth)
                pose_pool_counts[vp] += 1
                pose_pool_counts["下肢鞋履_无骨骼特写"] += 1
        else:
            # 专品（手部特写/<类目> 或 静物构图/<类目>）
            dh = str(im.get("dhash") or "")
            sv = np.asarray(im.get("spatial_vec") or [0.5] * 16, dtype=np.float32)
            ex = obj_still_sigs[vp]
            dup = False
            if ex:
                if dh and any(_dhash_hamming(dh, odh) <= 10 for odh, _ in ex if odh):
                    dup = True
                else:
                    dists = [float(np.linalg.norm(sv - osv) / 4.0) for _, osv in ex if osv.shape == sv.shape]
                    if dists and min(dists) < 0.14:
                        dup = True
            if dup:
                continue
            ex.append((dh, sv))
            selected_pose_paths.add(pth)
            pose_pool_counts[vp] += 1

    selected_env_post_uids: dict[str, set[str]] = {}
    wear_env_posts = 0
    wear_env_views = 0
    flatlay_env_views = 0
    if eff_scene_mode == "full":
        # 场景全量模式：对齐 scene_distiller(allow_all_valid=True)，先源头按同质子簇预拆，绝不让伪多图残帖上云
        for post in all_posts:
            uid = str(post["post_uid"])
            full_wear_ims: list[dict[str, Any]] = []
            full_flat_paths: list[str] = []
            for im in (post.get("images") or []):
                if not _is_raw_all_scene_eligible(im):
                    continue
                pth = str(im.get("path") or "")
                if not pth:
                    continue
                if str(im.get("style_kind") or "") == "flatlay_still":
                    full_flat_paths.append(pth)
                else:
                    full_wear_ims.append(im)
            homo_wear_ims = _filter_homogeneous_prescreen_env_views(full_wear_ims, min_views=min_env_views)
            if len(homo_wear_ims) >= min_env_views:
                full_wear_paths = [str(x["path"]) for x in homo_wear_ims]
                selected_env_post_uids.setdefault(uid, set()).update(full_wear_paths)
                wear_env_posts += 1
                wear_env_views += len(full_wear_paths)
            if full_flat_paths:
                selected_env_post_uids.setdefault(uid, set()).update(full_flat_paths)
                flatlay_env_views += len(full_flat_paths)
    else:
        # 3A. 穿戴/全量实景套景收集（源头同质预拆 >= min_env_views，仅按单图 dHash<=4 去像素级重复）
        wear_env_cands: list[tuple[float, bool, np.ndarray, dict[str, Any], list[dict[str, Any]]]] = []
        flatlay_env_cands: list[tuple[float, bool, str, np.ndarray, dict[str, Any], str]] = []
        seen_env_dhashes: list[str] = []
        for post in all_posts:
            pmode = str(post.get("product_mode") or "wearable").lower()
            wear_ok_ims = []
            for im in (post.get("images") or []):
                if not _is_v7_env_view(im, pmode):
                    continue
                if str(im.get("style_kind") or "") == "flatlay_still":
                    fg = float(im.get("fg_area_ratio") or 0.0)
                    if (0.03 <= fg <= 0.75 or "fg_area_ratio" not in im) and int(im.get("meaningful_text_count") or 0) <= 3:
                        flatlay_env_cands.append((
                            float(im.get("sharpness") or 0.0),
                            bool(im.get("is_indoor")),
                            str(im.get("dhash") or ""),
                            _build_env_post_sig([im]),
                            post,
                            str(im["path"]),
                        ))
                else:
                    wear_ok_ims.append(im)
            wear_homo_ims = _filter_homogeneous_prescreen_env_views(wear_ok_ims, min_views=min_env_views)
            if len(wear_homo_ims) >= min_env_views:
                wear_ok_sorted = sorted(wear_homo_ims, key=lambda x: float(x.get("sharpness") or 0.0), reverse=True)
                sharp = float(np.mean([float(x.get("sharpness") or 0.0) for x in wear_ok_sorted[:4]]))
                sig = _build_env_post_sig(wear_ok_sorted)
                wear_env_cands.append((sharp, bool(wear_ok_sorted[0].get("is_indoor")), sig, post, wear_ok_sorted))
        wear_env_cands.sort(key=lambda x: x[0], reverse=True)
        flatlay_env_cands.sort(key=lambda x: x[0], reverse=True)

        for _, is_ind, sig, post, ok_ims in wear_env_cands:
            kept_ims: list[dict[str, Any]] = []
            for im_v in ok_ims:
                dh = str(im_v.get("dhash") or "")
                if dh and any(_dhash_hamming(dh, odh) <= 4 for odh in seen_env_dhashes):
                    continue
                if dh:
                    seen_env_dhashes.append(dh)
                kept_ims.append(im_v)
            kept_homo_ims = _filter_homogeneous_prescreen_env_views(kept_ims, min_views=min_env_views)
            if len(kept_homo_ims) >= min_env_views:
                selected_env_post_uids[str(post["post_uid"])] = {str(im_v["path"]) for im_v in kept_homo_ims}
                wear_env_posts += 1
                wear_env_views += len(kept_homo_ims)

        # 3B. 平铺「桌面台面」空镜去重（>=1 张干净平铺图，仅按 dHash 汉明距离 <= 4 去重复帧）
        for _, is_ind, dh, sig, post, pth in flatlay_env_cands:
            f_arr = flatlay_env_sigs[is_ind]
            if dh and (
                any(_dhash_hamming(dh, odh) <= 4 for odh, _ in f_arr if odh)
                or any(_dhash_hamming(dh, odh) <= 4 for odh in seen_env_dhashes)
            ):
                continue
            if dh:
                seen_env_dhashes.append(dh)
            f_arr.append((dh, sig))
            selected_env_post_uids.setdefault(str(post["post_uid"]), set()).add(pth)
            flatlay_env_views += 1

    env_views_total = sum(len(v) for v in selected_env_post_uids.values())

    # 4. 组装精准去重任务单并精确打标 (_skip_pose / _skip_env / _skip_env_view)
    queue_posts: list[dict[str, Any]] = []
    for post in all_posts:
        uid = str(post["post_uid"])
        in_env = uid in selected_env_post_uids
        env_path_set = selected_env_post_uids.get(uid, set())
        kept_imgs: list[dict[str, Any]] = []
        for im in post.get("images") or []:
            pth = str(im.get("path") or "")
            keep_p = pth in selected_pose_paths
            keep_e = in_env and (pth in env_path_set)
            if not (keep_p or keep_e):
                continue
            nim = dict(im)
            nim["_skip_pose"] = not keep_p
            nim["_skip_env_view"] = not keep_e
            if keep_p:
                vp = _classify_v7_pose_pool(post, im)
                if vp == "人物全身":
                    nim["slot"], nim["shot_scale"] = "FULL_BODY", "FULL_BODY"
                elif vp == "人物坐姿":
                    nim["slot"], nim["shot_scale"] = "DYNAMIC_SEATED", "SEATED_FULL"
                elif vp == "人物半身":
                    nim["slot"], nim["shot_scale"] = "HALF_BODY", "CHEST_HALF"
                elif vp == "下肢鞋履":
                    nim["slot"], nim["shot_scale"] = "DETAIL_POV", "LOW_ANGLE_SHOE"
            kept_imgs.append(nim)
        if not kept_imgs:
            continue
        np_post = dict(post)
        np_post["_skip_env"] = not in_env
        np_post["images"] = kept_imgs
        queue_posts.append(np_post)

    clean_counts = {k: int(v) for k, v in pose_pool_counts.items() if k != "下肢鞋履_无骨骼特写"}
    summary = {
        "scene_mode": eff_scene_mode,
        "pose_dedup_angle_deg": pose_dedup_angle,
        "env_dedup_threshold": env_dedup_threshold,
        "selected_posts": len(queue_posts),
        "selected_pose_tasks": len(selected_pose_paths),
        "selected_env_posts": len(selected_env_post_uids),
        "selected_env_views": env_views_total,
        "selected_wear_env_posts": wear_env_posts,
        "selected_wear_env_views": wear_env_views,
        "selected_flatlay_env_views": flatlay_env_views,
        "selected_total_unique_images": len({im["path"] for p in queue_posts for im in p["images"]}),
        "pose_pool_breakdown": clean_counts,
        "lowshoe_closeup_no_skel_kept": int(pose_pool_counts.get("下肢鞋履_无骨骼特写", 0)),
    }
    return queue_posts, summary


def run_v70_deep_rescreen(
    input_dir: Path,
    out_dir: Path,
    *,
    categories: list[str] | None = None,
    db_path: Path | None = None,
    vision_workers: int = 6,
    io_workers: int = 12,
    pose_dedup_angle: float = 12.0,
    dry_run_delete: bool = False,
    delete_waste: bool = False,
    allow_mutate_input: bool = False,
    min_env_views: int = 3,
    min_side: int = 600,
    scene_mode: str = "curated",
) -> dict[str, Any]:
    """
    v7.0 增量深度重筛 + 安全物理清删 + 零水分全量去重队列生成：
    1) 直接复用 prescreen_cats/*.json 已有基础特征，仅对无全身骨骼图/异常局部图批调 vision_probe_bin --v7-supplement；
    2) 运行 8 重严苛 v7.0 排废门禁 + 跨帖 exact duplicate (dHash) 拦截；
    3) dry_run_delete=True 仅导出拟删样本报告不删文件；delete_waste=True 校验边界后物理清删；
    4) 运行 select_v70_dedup_full_queue 导出 v70_dedup_full_queue.json 与 v40_scanned_posts_curated_quota.json。
    """
    eff_scene_mode = (scene_mode or "curated").strip().lower()
    if delete_waste and (not allow_mutate_input):
        raise PermissionError("安全锁拦截：默认严禁修改或删除输入原目录文件；如确需物理删除废片，请显式传入 --allow-mutate-input")
    t_start = time.monotonic()
    in_dir = Path(input_dir).expanduser().resolve()
    out_root = Path(out_dir).expanduser().resolve()
    cache_dir = out_root / ".distill_cache"
    cat_cache_dir = cache_dir / "prescreen_cats"
    if not cat_cache_dir.is_dir():
        raise FileNotFoundError(f"未找到现有类目断点缓存目录: {cat_cache_dir}")

    cat_files = sorted(cat_cache_dir.glob("*.json"), key=lambda p: v4_common.natural_sort_key(p.stem))
    if categories:
        norm_targets = {c.replace("/", "_").strip() for c in categories} | set(categories)
        cat_files = [cf for cf in cat_files if cf.stem in norm_targets or cf.stem.replace("_", "/") in norm_targets]

    # Step A: 收集需补扫的图片（仅尚缺 v7_supplemented 标记且无完整全身人脸骨骼的图）
    loaded_cats: list[tuple[Path, dict[str, Any]]] = []
    need_sup_paths: list[Path] = []
    for cf in cat_files:
        cdata = json.loads(cf.read_text(encoding="utf-8"))
        loaded_cats.append((cf, cdata))
        for post in cdata.get("posts") or []:
            for im in post.get("images") or []:
                fp = Path(str(im.get("path") or ""))
                if not fp.is_file():
                    continue
                j = im.get("joints") or {}
                fc = int(im.get("face_count") or 0)
                if (not im.get("v7_supplemented")) and (len(j) < 5 or (fc == 0 and "head_joint" not in j) or not im.get("dhash")):
                    if len(j) < 5 or (fc == 0 and "head_joint" not in j):
                        need_sup_paths.append(fp)

    sup_map: dict[str, dict[str, Any]] = {}
    if need_sup_paths:
        print(f"[v7.0 DEEP RESCREEN] 正在多核补扫 {len(need_sup_paths):,} 张局部/无头图（Apple 手部骨骼 + 前景掩码 + 场景分类）...", flush=True)
        sup_map = _run_v7_supplement_probe(need_sup_paths, batch_size=64, max_workers=vision_workers)
        print(f"[v7.0 DEEP RESCREEN] 补扫完成: 命中 {len(sup_map):,} 张 ({time.monotonic()-t_start:.1f}s)", flush=True)

    # 将补扫结果持久化到原缓存对象并检测近似重复图（dHash）
    luma_buckets: dict[tuple[int, int, int], list[dict[str, Any]]] = defaultdict(list)
    for _, cdata in loaded_cats:
        for post in cdata.get("posts") or []:
            for im in post.get("images") or []:
                pth = str(im.get("path") or "")
                s_rec = sup_map.get(pth)
                if s_rec and s_rec.get("ok"):
                    im["fg_instance_count"] = int(s_rec.get("fgInstanceCount") or 0)
                    im["fg_area_ratio"] = round(float(s_rec.get("fgAreaRatio") or 0.0), 4)
                    im["fg_touch_corners"] = int(s_rec.get("fgTouchCorners") or 0)
                    im["fg_bbox"] = _round_floats(s_rec.get("fgBbox") or [], 4)
                    im["top_labels"] = _round_floats(s_rec.get("topLabels") or {}, 4)
                    im["hand_count"] = int(s_rec.get("handCount") or 0)
                    im["max_hand_joint_count"] = int(s_rec.get("maxHandJointCount") or 0)
                    im["hand_near_upper_center"] = bool(s_rec.get("handNearUpperCenter"))
                    if s_rec.get("dhash"):
                        im["dhash"] = str(s_rec["dhash"])
                    im["v7_supplemented"] = True
                if im.get("joints"):
                    im["thigh_to_torso_ratio"] = round(_recompute_corrected_thigh_ratio(im), 4)
                fp = Path(pth)
                if fp.is_file():
                    bk = (int(im.get("width") or 0), int(im.get("height") or 0), int(round(float(im.get("mean_luma") or 0))))
                    luma_buckets[bk].append(im)

    # 仅对同宽高同亮度的碰撞组补算精确 dHash，识别完全重复盗图
    from PIL import Image as _PilImage

    def _calc_py_dhash(fp_str: str) -> str:
        try:
            with _PilImage.open(fp_str) as pim:
                arr = np.asarray(pim.convert("L").resize((9, 8), _PilImage.Resampling.BILINEAR), dtype=np.uint8)
            bits = 0
            bit_i = 0
            for yy in range(8):
                for xx in range(8):
                    if int(arr[yy, xx]) > int(arr[yy, xx + 1]):
                        bits |= 1 << bit_i
                    bit_i += 1
            return f"{bits:016x}"
        except Exception:
            return ""

    dup_candidate_imgs: list[dict[str, Any]] = []
    for _, grp in luma_buckets.items():
        if len(grp) > 1:
            for item in grp:
                if not item.get("dhash"):
                    dup_candidate_imgs.append(item)
    if dup_candidate_imgs:
        with concurrent.futures.ThreadPoolExecutor(max_workers=io_workers) as pool:
            hashes = list(pool.map(_calc_py_dhash, [x["path"] for x in dup_candidate_imgs]))
        for item, hv in zip(dup_candidate_imgs, hashes):
            if hv:
                item["dhash"] = hv

    dup_waste_paths: set[str] = set()
    dhash_buckets: dict[tuple[int, int, str], list[dict[str, Any]]] = defaultdict(list)
    for _, grp in luma_buckets.items():
        if len(grp) <= 1:
            continue
        for im in grp:
            dh = str(im.get("dhash") or "")
            if dh:
                dhash_buckets[(int(im.get("width") or 0), int(im.get("height") or 0), dh)].append(im)

    def _sig32_bytes(fp_str: str) -> bytes:
        try:
            with _PilImage.open(fp_str) as pim:
                return pim.convert("L").resize((32, 32), _PilImage.Resampling.BILINEAR).tobytes()
        except Exception:
            return b""

    # 仅对同宽高且完全同 dHash 的少数碰撞桶按 sharpness 降序读取 32x32 全像素检测 (MAE <= 2.0)，避免误删同背景不同动作连拍
    for _, dgrp in dhash_buckets.items():
        if len(dgrp) <= 1:
            continue
        dgrp_sorted = sorted(dgrp, key=lambda x: float(x.get("sharpness") or 0.0), reverse=True)
        kept_sigs: list[bytes] = []
        for im in dgrp_sorted:
            cur_bytes = _sig32_bytes(str(im["path"]))
            if not cur_bytes:
                continue
            is_true_dup = False
            for prev_bytes in kept_sigs:
                if len(prev_bytes) == len(cur_bytes):
                    mae = float(np.abs(np.frombuffer(cur_bytes, dtype=np.uint8).astype(np.int16) - np.frombuffer(prev_bytes, dtype=np.uint8).astype(np.int16)).mean())
                    if mae <= 2.0:
                        is_true_dup = True
                        break
            if is_true_dup:
                dup_waste_paths.add(str(im["path"]))
            else:
                kept_sigs.append(cur_bytes)

    # 先回写补扫后的完整特征缓存，确保微调重跑仅需秒级
    if (need_sup_paths or dup_candidate_imgs) and not delete_waste:
        for cf, cdata in loaded_cats:
            v4_common.save_json_atomic(cf, cdata)

    # Step B: 运行严格 v7.0 排废判定与分类更新（scene_mode='full' 时对动作排废、对合规实景保留并标记 pose_waste_reason）
    waste_plan: list[tuple[Path, str, str]] = []  # (path, cate3, reason)
    waste_breakdown_tot: Counter[str] = Counter()
    pose_only_waste_tot: Counter[str] = Counter()
    waste_samples_by_reason: dict[str, list[str]] = defaultdict(list)

    updated_cats: list[tuple[Path, dict[str, Any]]] = []
    all_kept_posts: list[dict[str, Any]] = []
    active_cats = _load_active_db_cats(db_path)
    active_kept_posts: list[dict[str, Any]] = []
    cat_summaries: list[dict[str, Any]] = []

    for cf, cdata in loaded_cats:
        cmeta = dict(cdata.get("meta") or {})
        cate3 = str(cmeta.get("cate3") or cf.stem.replace("_", "/"))
        kept_posts: list[dict[str, Any]] = []
        cat_waste_bd: Counter[str] = Counter()
        cat_pose_waste_bd: Counter[str] = Counter()
        style_cnt: Counter[str] = Counter()
        valid_imgs = 0
        wear_human = 0
        obj_cnt = 0
        zv_wear = 0

        for post in cdata.get("posts") or []:
            pmode = str(post.get("product_mode") or "wearable")
            bzone = str(post.get("body_zone") or "upper_body")
            ptitle = str(post.get("post_id") or "")
            kept_imgs: list[dict[str, Any]] = []

            for im in post.get("images") or []:
                pth = str(im.get("path") or "")
                fp = Path(pth)
                if not fp.is_file():
                    continue
                pose_wreason = ""
                if pth in dup_waste_paths:
                    wreason = "exact_duplicate_image"
                    if eff_scene_mode == "full" and (not delete_waste) and _is_raw_all_scene_eligible(im):
                        pose_wreason = wreason
                        sk = str(im.get("style_kind") or ("human_closeup" if float(im.get("person_area_ratio") or 0.0) > 0.07 else "human_body"))
                    else:
                        waste_plan.append((fp, cate3, wreason))
                        cat_waste_bd[wreason] += 1
                        waste_breakdown_tot[wreason] += 1
                        if len(waste_samples_by_reason[wreason]) < 6:
                            waste_samples_by_reason[wreason].append(pth)
                        continue
                else:
                    sk, wreason = classify_image_style_and_waste(im, prod_mode=pmode, cate3=cate3, strict_v70=True)
                    if wreason:
                        if eff_scene_mode == "full" and (not delete_waste) and _is_raw_all_scene_eligible(im):
                            pose_wreason = wreason
                            sk = "flatlay_still" if sk == "flatlay_still" else ("human_closeup" if float(im.get("person_area_ratio") or 0.0) > 0.07 else "human_body")
                        else:
                            waste_plan.append((fp, cate3, wreason))
                            cat_waste_bd[wreason] += 1
                            waste_breakdown_tot[wreason] += 1
                            if len(waste_samples_by_reason[wreason]) < 6:
                                waste_samples_by_reason[wreason].append(pth)
                            continue

                nim = dict(im)
                if pose_wreason:
                    nim["pose_waste_reason"] = pose_wreason
                    cat_pose_waste_bd[pose_wreason] += 1
                    pose_only_waste_tot[pose_wreason] += 1
                else:
                    nim.pop("pose_waste_reason", None)
                nim["style_kind"] = sk
                slot, shot_scale = dd._infer_slot_and_scale(nim, bzone, pmode, int(nim.get("index") or 1))
                if sk == "flatlay_still":
                    slot = "DETAIL_POV" if pmode != "object" else slot
                    shot_scale = "OBJ_HERO" if int(nim.get("index") or 1) == 1 else "OBJ_SIDE45"
                ltag, is_indoor, has_seating, scene_tags = dd._infer_lighting_and_scene_meta(ptitle, cate3, nim)
                if sk == "flatlay_still" and "style:flatlay" not in scene_tags:
                    scene_tags = list(scene_tags) + ["style:flatlay"]
                nim.update({
                    "slot": slot,
                    "shot_scale": shot_scale,
                    "lighting_tag": ltag,
                    "is_indoor": is_indoor,
                    "has_seating": has_seating,
                    "scene_tags": scene_tags,
                })
                kept_imgs.append(nim)
                valid_imgs += 1
                style_cnt[sk] += 1
                if pmode == "object":
                    obj_cnt += 1
                elif sk in ("human_body", "human_closeup"):
                    wear_human += 1
                else:
                    zv_wear += 1

            if kept_imgs:
                np_p = dict(post)
                np_p["images"] = kept_imgs
                kept_posts.append(np_p)

        cat_deleted = sum(cat_waste_bd.values())
        hist_deleted = int(cmeta.get("deleted_waste_files") or 0) if (cat_deleted == 0 and not delete_waste) else 0
        if hist_deleted > 0:
            cat_raw_before = int(cmeta.get("raw_files_before_delete") or (valid_imgs + hist_deleted))
            disp_deleted = hist_deleted
            disp_waste_bd = dict(cmeta.get("waste_breakdown") or {})
        else:
            cat_raw_before = int(cmeta.get("valid_images") or valid_imgs + cat_deleted)
            disp_deleted = cat_deleted if delete_waste else hist_deleted
            disp_waste_bd = dict(cat_waste_bd)
        cmeta.update({
            "scene_mode": eff_scene_mode,
            "raw_files": valid_imgs if (delete_waste or hist_deleted > 0) else cat_raw_before,
            "raw_files_before_delete": cat_raw_before,
            "deleted_waste_files": disp_deleted,
            "planned_delete_waste_files": cat_deleted,
            "valid_3_4_files": valid_imgs,
            "waste_breakdown": disp_waste_bd,
            "pose_waste_breakdown": dict(cat_pose_waste_bd),
            "valid_posts": len(kept_posts),
            "valid_images": valid_imgs,
            "human_body_imgs": style_cnt["human_body"],
            "human_closeup_imgs": style_cnt["human_closeup"],
            "flatlay_still_imgs": style_cnt["flatlay_still"],
            "wearable_human_imgs": wear_human,
            "object_imgs": obj_cnt,
            "zero_vision_wearable_imgs": zv_wear,
        })
        updated_cats.append((cf, {"meta": cmeta, "posts": kept_posts}))
        cat_summaries.append(cmeta)
        all_kept_posts.extend(kept_posts)
        if str(cmeta.get("cat_fs") or cf.stem) in active_cats:
            active_kept_posts.extend(kept_posts)

    # Step C: 运行 v7.0 真·去重全量队列生成
    queue_posts, queue_summary = select_v70_dedup_full_queue(
        all_kept_posts,
        pose_dedup_angle=pose_dedup_angle,
        min_env_views=min_env_views,
        out_cache_dir=cache_dir,
        exclude_input_dir=in_dir,
        scene_mode=eff_scene_mode,
    )

    cat_selected_paths: dict[str, set[str]] = defaultdict(set)
    cat_selected_poses: dict[str, set[str]] = defaultdict(set)
    cat_selected_envs: dict[str, set[str]] = defaultdict(set)
    for qp in queue_posts:
        qc3 = str(qp.get("cate3") or "")
        for qim in qp.get("images") or []:
            qpth = str(qim.get("path") or "")
            if qpth:
                cat_selected_paths[qc3].add(qpth)
                if not qim.get("_skip_pose"):
                    cat_selected_poses[qc3].add(qpth)
                if (not qp.get("_skip_env")) and (not qim.get("_skip_env_view")):
                    cat_selected_envs[qc3].add(qpth)
    for m in cat_summaries:
        mc3 = str(m.get("cate3") or "")
        sel_cnt = len(cat_selected_paths.get(mc3, set()))
        m["selected_dedup_images"] = sel_cnt
        m["selected_pose_tasks"] = len(cat_selected_poses.get(mc3, set()))
        m["selected_env_views"] = len(cat_selected_envs.get(mc3, set()))
        m["duplicate_skipped_images"] = max(0, int(m.get("valid_images") or 0) - sel_cnt)

    total_before = sum(int(m["raw_files_before_delete"]) for m in cat_summaries)
    total_valid = sum(int(m["valid_images"]) for m in cat_summaries)
    total_waste = len(waste_plan)
    total_dup_skipped = max(0, total_valid - int(queue_summary["selected_total_unique_images"]))
    disp_waste_breakdown_tot: Counter[str] = Counter(waste_breakdown_tot)
    if total_waste == 0 and not delete_waste:
        for m in cat_summaries:
            for wk, wv in (m.get("waste_breakdown") or {}).items():
                disp_waste_breakdown_tot[str(wk)] += int(wv or 0)

    if dry_run_delete and not delete_waste:
        preview_p = out_root / "prescreen_v70_dryrun_preview.json"
        kept_pose_samples = [
            im["path"]
            for p in queue_posts[:20]
            for im in p["images"]
            if not im.get("_skip_pose")
        ][:8]
        v4_common.save_json_atomic(
            preview_p,
            {
                "mode": "dry_run_delete",
                "input_dir": str(in_dir),
                "total_images_evaluated": total_before,
                "planned_delete_count": total_waste,
                "planned_delete_ratio": round(total_waste / max(1, total_before), 4),
                "remaining_valid_images": total_valid,
                "waste_breakdown": dict(waste_breakdown_tot),
                "waste_samples_by_reason": dict(waste_samples_by_reason),
                "v70_dedup_full_queue_summary": queue_summary,
                "kept_queue_samples": kept_pose_samples,
            },
        )
        return {
            "status": "dry_run_ok",
            "preview_path": str(preview_p),
            "total_images_evaluated": total_before,
            "planned_delete_count": total_waste,
            "planned_delete_ratio": round(total_waste / max(1, total_before), 4),
            "remaining_valid_images": total_valid,
            "waste_breakdown": dict(waste_breakdown_tot),
            "waste_samples_by_reason": dict(waste_samples_by_reason),
            "v70_dedup_full_queue_summary": queue_summary,
            "kept_queue_samples": kept_pose_samples,
            "elapsed_sec": round(time.monotonic() - t_start, 2),
        }

    # Step D: 正式物理删除废片并原子刷新全套缓存与报告
    deleted_cnt = 0
    waste_manifest_records: list[dict[str, str]] = []
    if delete_waste and waste_plan:
        for wfp, cate3, wreason in waste_plan:
            try:
                rwfp = wfp.resolve()
                if not rwfp.is_relative_to(in_dir):
                    raise RuntimeError(f"安全护栏拦截越界路径: {rwfp} 不在 {in_dir} 内")
                if rwfp.is_file():
                    rwfp.unlink()
                    deleted_cnt += 1
                    waste_manifest_records.append({"path": str(wfp), "cate3": cate3, "reason": wreason})
            except OSError:
                continue
        manifest_p = out_root / "deleted_waste_manifest_v70.jsonl"
        with manifest_p.open("w", encoding="utf-8") as mf:
            for rec in waste_manifest_records:
                mf.write(json.dumps(rec, ensure_ascii=False) + "\n")

    for cf, payload in updated_cats:
        v4_common.save_json_atomic(cf, payload)

    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts.json", all_kept_posts)
    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_core_db.json", active_kept_posts)
    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_core11.json", active_kept_posts)
    v4_common.save_json_atomic(cache_dir / "v70_dedup_full_queue.json", queue_posts)
    v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_curated_quota.json", queue_posts)

    total_deleted_disp = deleted_cnt if delete_waste else sum(int(m.get("deleted_waste_files") or 0) for m in cat_summaries)
    est_qwen21_1gpu_h = round(
        (queue_summary["selected_pose_tasks"] * 3.9 + queue_summary["selected_env_views"] * 5.7) / 3600.0,
        2,
    )
    report_obj = {
        "schema_version": "7.0.0",
        "mode": "v70_deep_rescreen_dedup_full",
        "scene_mode": eff_scene_mode,
        "input_dir": str(in_dir),
        "out_dir": str(out_root),
        "elapsed_minutes": round((time.monotonic() - t_start) / 60.0, 2),
        "categories_total": len(cat_summaries),
        "pose_dedup_angle_deg": pose_dedup_angle,
        "funnel_all": {
            "total_raw_files_before_delete": total_before,
            "deleted_waste_files": total_deleted_disp,
            "total_raw_files": total_valid,
            "final_clean_images": total_valid,
            "final_clean_posts": len(all_kept_posts),
            "duplicate_skipped_images": total_dup_skipped,
            "waste_breakdown": dict(disp_waste_breakdown_tot),
            "pose_waste_breakdown": dict(pose_only_waste_tot),
            "v70_dedup_full_queue": queue_summary,
            "est_pro6000_1gpu_hours": est_qwen21_1gpu_h,
            "est_pro6000_2gpu_hours": round(est_qwen21_1gpu_h * 0.52, 2),
            "est_pro6000_4gpu_hours": round(est_qwen21_1gpu_h * 0.27, 2),
        },
        "all_categories": cat_summaries,
    }
    v4_common.save_json_atomic(out_root / "prescreen_report.json", report_obj)

    md_lines = [
        "# 普通池 · 在产类目 v7.0 深度精筛与全量去重闭环对账报告\n",
        f"- 作用目录：`{in_dir}` ｜ 场景模式：`{eff_scene_mode}`",
        f"- 精筛前有效文件：**{total_before:,} 张** ｜ **累计物理删废（坏片）：-{total_deleted_disp:,} 张** ｜ **磁盘留存合格图：{total_valid:,} 张**（{len(all_kept_posts):,} 帖 = **{total_dup_skipped:,} 张跳过** + **{queue_summary['selected_total_unique_images']:,} 张入列原图**）",
        f"- 废片明细：" + "、".join(f"`{k}`={v:,}" for k, v in disp_waste_breakdown_tot.most_common()),
        f"- 仅动作筛除（场景仍保留）：" + ("、".join(f"`{k}`={v:,}" for k, v in pose_only_waste_tot.most_common()) or "无"),
        f"- **v7.0 真·去重任务单**（骨骼夹角 `>={pose_dedup_angle}°` + 镜像等价；场景模式=`{eff_scene_mode}`）：",
        f"  - 去重后独立动作任务：**{queue_summary['selected_pose_tasks']:,} 张**（{queue_summary['pose_pool_breakdown']}）",
        f"  - 入选实景空镜：**{queue_summary['selected_env_posts']:,} 组 / {queue_summary['selected_env_views']:,} 张**（其中穿戴人物空间 {queue_summary['selected_wear_env_posts']:,} 组/{queue_summary['selected_wear_env_views']:,} 张 + 平铺桌面台面 {queue_summary['selected_flatlay_env_views']:,} 张）",
        f"  - 本阶段合计入列唯一原图：**{queue_summary['selected_total_unique_images']:,} 张**",
        f"- 仅普通池本阶段 PRO 6000 预计耗时：1卡 **{est_qwen21_1gpu_h}h** ｜ 2卡 **{round(est_qwen21_1gpu_h*0.52, 2)}h** ｜ 4卡 **{round(est_qwen21_1gpu_h*0.27, 2)}h**\n",
        "| 类目 | 精筛前 | 本轮删废(坏片) | 留存合格图 | 去重动作 | 全量/入选空镜 | 去重跳过 |",
        "| :--- | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for m in cat_summaries:
        md_lines.append(
            f"| {m['cate3']} | {m['raw_files_before_delete']:,} | -{m['deleted_waste_files']:,} | "
            f"{m['valid_images']:,} | {m.get('selected_pose_tasks', 0):,} | {m.get('selected_env_views', 0):,} | {m['duplicate_skipped_images']:,} |"
        )
    (out_root / "prescreen_summary.md").write_text("\n".join(md_lines) + "\n", encoding="utf-8")

    return {
        "status": "ok",
        "scene_mode": eff_scene_mode,
        "deleted_waste_files": total_deleted_disp,
        "remaining_valid_images": total_valid,
        "duplicate_skipped_images": total_dup_skipped,
        "waste_breakdown": dict(disp_waste_breakdown_tot),
        "pose_waste_breakdown": dict(pose_only_waste_tot),
        "v70_dedup_full_queue_summary": queue_summary,
        "est_pro6000_1gpu_hours": est_qwen21_1gpu_h,
        "report_path": str(out_root / "prescreen_report.json"),
        "summary_path": str(out_root / "prescreen_summary.md"),
    }


def run_corpus_prescreen(
    input_dir: Path,
    out_dir: Path,
    *,
    categories: list[str] | None = None,
    db_path: Path | None = None,
    dedup_threshold: float = 0.18,
    max_poses_per_cat: int = 40,
    max_flatlays_per_cat: int = 15,
    max_scene_posts_per_cat: int = 15,
    min_env_views: int = 3,
    min_side: int = 600,
    io_workers: int = 8,
    vision_workers: int = 6,
    only_filtered_in_summary: bool = False,
    force_rescan: bool = False,
    delete_waste: bool = False,
    v70_deep_rescreen: bool = False,
    dry_run_delete: bool = False,
    pose_dedup_angle: float = 12.0,
    allow_mutate_input: bool = False,
    scene_mode: str = "curated",
    split_folders: bool = False,
) -> dict[str, Any]:
    """
    执行零 GPU 本机多核断点预筛（支持 --delete-waste 物理删废、--v70-deep-rescreen 增量深筛、--scene-mode full 全量场景与 --split-folders 动作/场景分文件夹输出），生成标准化三风格缓存与漏斗报告。
    """
    eff_scene_mode = (scene_mode or "curated").strip().lower()
    if eff_scene_mode not in ("curated", "full"):
        raise ValueError(f"不支持的 scene_mode: {scene_mode}（可选 curated/full）")
    if delete_waste and (not allow_mutate_input):
        raise PermissionError("安全锁拦截：默认严禁修改或删除输入原目录文件；如确需物理删除废片，请显式传入 --allow-mutate-input")
    if split_folders:
        v70_deep_rescreen = True
    if v70_deep_rescreen:
        out_root_chk = Path(out_dir).expanduser().resolve()
        cat_cache_chk = out_root_chk / ".distill_cache" / "prescreen_cats"
        has_cat_cache = cat_cache_chk.is_dir() and any(cat_cache_chk.glob("*.json"))
        if force_rescan or (not has_cat_cache):
            run_corpus_prescreen(
                input_dir=input_dir,
                out_dir=out_dir,
                categories=categories,
                db_path=db_path,
                dedup_threshold=dedup_threshold,
                max_poses_per_cat=max_poses_per_cat,
                max_flatlays_per_cat=max_flatlays_per_cat,
                max_scene_posts_per_cat=max_scene_posts_per_cat,
                min_env_views=min_env_views,
                min_side=min_side,
                io_workers=io_workers,
                vision_workers=vision_workers,
                only_filtered_in_summary=only_filtered_in_summary,
                force_rescan=force_rescan,
                delete_waste=False,
                v70_deep_rescreen=False,
                dry_run_delete=False,
                pose_dedup_angle=pose_dedup_angle,
                allow_mutate_input=allow_mutate_input,
                scene_mode=eff_scene_mode,
                split_folders=False,
            )
        deep_res = run_v70_deep_rescreen(
            input_dir=input_dir,
            out_dir=out_dir,
            categories=categories,
            db_path=db_path,
            vision_workers=vision_workers,
            io_workers=io_workers,
            pose_dedup_angle=pose_dedup_angle,
            dry_run_delete=dry_run_delete,
            delete_waste=delete_waste,
            allow_mutate_input=allow_mutate_input,
            min_env_views=min_env_views,
            min_side=min_side,
            scene_mode=eff_scene_mode,
        )
        if split_folders:
            deep_res["split_folders"] = export_pose_scene_folders(
                input_dir=Path(input_dir),
                out_dir=Path(out_dir),
            )
        return deep_res
    in_dir = Path(input_dir).expanduser().resolve()
    out_root = Path(out_dir).expanduser().resolve()
    if not in_dir.is_dir():
        raise FileNotFoundError(f"输入目录不存在: {in_dir}")

    cache_dir = out_root / ".distill_cache"
    cat_cache_dir = cache_dir / "prescreen_cats"
    cat_cache_dir.mkdir(parents=True, exist_ok=True)

    active_cats = _load_active_db_cats(db_path)
    cat_units_map = _discover_category_units(in_dir, categories=categories)
    if not cat_units_map:
        raise RuntimeError(f"在 {in_dir} 未发现任何可预筛图片（categories={categories}）")

    all_cat_keys = sorted(cat_units_map.keys(), key=v4_common.natural_sort_key)
    ordered_cat_keys = [k for k in all_cat_keys if k in active_cats] + [k for k in all_cat_keys if k not in active_cats]

    total_raw_approx = sum(len(fp_list) for k in ordered_cat_keys for u in cat_units_map[k] for fp_list in (u[4],))
    t_start = time.monotonic()
    total_raw_done = 0

    scanned_metas: dict[str, dict[str, Any]] = {}
    scanned_posts_by_cat: dict[str, list[dict[str, Any]]] = {}
    waste_log_records: list[dict[str, str]] = []

    with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, int(io_workers))) as io_pool:
        for idx, c_fs in enumerate(ordered_cat_keys, 1):
            res = _process_category_units(
                c_fs,
                cat_units_map[c_fs],
                cat_cache_dir,
                dedup_threshold=dedup_threshold,
                min_side=min_side,
                min_env_views=min_env_views,
                vision_workers=max(1, int(vision_workers)),
                force_rescan=force_rescan,
                io_pool=io_pool,
                delete_waste=delete_waste,
                in_root=in_dir,
                waste_log_records=waste_log_records,
                scene_mode=eff_scene_mode,
            )
            meta = res["meta"]
            scanned_metas[c_fs] = meta
            scanned_posts_by_cat[c_fs] = res["posts"]

            total_raw_done += int(meta.get("raw_files_before_delete", meta["raw_files"]))
            elapsed = max(0.01, time.monotonic() - t_start)
            rate = total_raw_done / elapsed
            eta_min = max(0.0, (total_raw_approx - total_raw_done) / max(1.0, rate) / 60.0)
            tag = "[CORE]" if c_fs in active_cats else "[CAT]"
            print(
                f"[PRESCREEN {idx}/{len(ordered_cat_keys)}] {tag} {meta['cate3']}: "
                f"raw={meta.get('raw_files_before_delete', meta['raw_files'])} -> 净={meta['valid_images']} "
                f"(删非3:4={meta['rejected_ratio_or_size']}, 删拼图={meta['rejected_collage']}, 删废={meta.get('deleted_waste_files', 0)}) | "
                f"去重动作={meta['dedup_unique_poses']} 平铺={meta.get('flatlay_still_imgs', 0)} 空镜帖={meta['qualified_env_posts']}({meta['qualified_env_views']}图) | "
                f"{meta['elapsed_sec']}s | 均速={rate:.1f}图/s ETA={eta_min:.1f}m",
                flush=True,
            )

    if (not only_filtered_in_summary) and cat_cache_dir.is_dir():
        for cf in sorted(cat_cache_dir.glob("*.json"), key=lambda p: v4_common.natural_sort_key(p.stem)):
            if cf.stem in scanned_metas:
                continue
            try:
                old = json.loads(cf.read_text(encoding="utf-8"))
                if isinstance(old, dict) and isinstance(old.get("meta"), dict) and isinstance(old.get("posts"), list):
                    scanned_metas[cf.stem] = old["meta"]
                    scanned_posts_by_cat[cf.stem] = old["posts"]
            except Exception:
                continue

    merged_cat_keys = sorted(scanned_metas.keys(), key=v4_common.natural_sort_key)
    all_posts: list[dict[str, Any]] = []
    active_posts: list[dict[str, Any]] = []
    cat_summaries: list[dict[str, Any]] = []
    for k in merged_cat_keys:
        cat_summaries.append(scanned_metas[k])
        p_list = scanned_posts_by_cat[k]
        all_posts.extend(p_list)
        if k in active_cats:
            active_posts.extend(p_list)

    wall_min = round((time.monotonic() - t_start) / 60.0, 2)
    return finalize_prescreen_outputs(
        in_dir=in_dir,
        out_root=out_root,
        categories=categories,
        active_cats=active_cats,
        cat_summaries=cat_summaries,
        all_posts=all_posts,
        active_posts=active_posts,
        dedup_threshold=dedup_threshold,
        max_poses_per_cat=max_poses_per_cat,
        max_flatlays_per_cat=max_flatlays_per_cat,
        max_scene_posts_per_cat=max_scene_posts_per_cat,
        min_env_views=min_env_views,
        min_side=min_side,
        wall_min=wall_min,
        waste_log_records=waste_log_records if delete_waste else None,
    )


def move_curated_pool_split(
    prescreen_dir: Path,
    dest_dir: Path,
    *,
    db_path: Path | None = None,
    core_subdir: str = "在产类目",
    rest_subdir: str = "剩余类目",
    allow_mutate_input: bool = False,
) -> dict[str, Any]:
    """
    从预筛结果目录读取 curated 精品配额清单，将选中的唯一原图原子移动至独立目录 dest_dir，
    按是否在产核心类目拆分为 `在产类目/` 与 `剩余类目/` 两个子目录，
    并同步刷新 dest_dir 与 prescreen_dir 两边的 .distill_cache 路径索引，保持 1:1 零断链。
    """
    if not allow_mutate_input:
        raise PermissionError("安全锁拦截：默认严禁物理移动输入原目录文件；请直接使用 distill-dynamic 只读输入，或显式传入 allow_mutate_input=True")
    p_dir = Path(prescreen_dir).expanduser().resolve()
    d_dir = Path(dest_dir).expanduser().resolve()
    p_cache = p_dir / ".distill_cache"
    cur_p = p_cache / "v40_scanned_posts_curated_quota.json"
    if not cur_p.is_file():
        raise FileNotFoundError(f"未找到精品配额缓存: {cur_p}")

    rep_p = p_dir / "prescreen_report.json"
    core_cats: set[str] = set()
    if rep_p.is_file():
        try:
            rep_obj = json.loads(rep_p.read_text(encoding="utf-8"))
            core_cats = {str(x).strip() for x in (rep_obj.get("core_db_categories") or []) if str(x).strip()}
        except Exception:
            core_cats = set()
    if not core_cats:
        core_cats = _load_active_db_cats(db_path)

    curated_posts: list[dict[str, Any]] = json.loads(cur_p.read_text(encoding="utf-8"))
    moved_map: dict[str, str] = {}
    moved_files_count = 0
    missing_sources: list[str] = []
    ledger_records: list[dict[str, str]] = []
    cat_moved_counter: Counter[tuple[str, str]] = Counter()
    post_group_counter: Counter[str] = Counter()
    old_parent_dirs: set[Path] = set()

    core_posts: list[dict[str, Any]] = []
    rest_posts: list[dict[str, Any]] = []
    updated_all_curated: list[dict[str, Any]] = []

    for post in curated_posts:
        cate3 = str(post.get("cate3") or "").strip()
        cat_fs = dd._cat_fs_name(cate3)
        sub_name = core_subdir if (cat_fs in core_cats) else rest_subdir
        target_cat_dir = d_dir / sub_name / cat_fs
        target_cat_dir.mkdir(parents=True, exist_ok=True)

        new_imgs: list[dict[str, Any]] = []
        for im in post.get("images") or []:
            old_str = str(im.get("path") or "")
            if not old_str:
                continue
            if old_str in moved_map:
                new_str = moved_map[old_str]
            else:
                src_p = Path(old_str)
                dst_p = target_cat_dir / src_p.name
                if dst_p.exists() and str(dst_p.resolve()) != str(src_p.resolve()):
                    dst_p = target_cat_dir / f"{post.get('post_id', 'p')}_{src_p.name}"
                if src_p.is_file():
                    old_parent_dirs.add(src_p.parent)
                    try:
                        os.replace(src_p, dst_p)
                    except OSError:
                        shutil.move(str(src_p), str(dst_p))
                    moved_files_count += 1
                    cat_moved_counter[(sub_name, cate3)] += 1
                    ledger_records.append({
                        "old_path": old_str,
                        "new_path": str(dst_p),
                        "group": sub_name,
                        "cate3": cate3,
                    })
                    new_str = str(dst_p)
                    moved_map[old_str] = new_str
                elif dst_p.is_file():
                    new_str = str(dst_p)
                    moved_map[old_str] = new_str
                else:
                    missing_sources.append(old_str)
                    continue

            nim = dict(im)
            nim["path"] = new_str
            new_imgs.append(nim)

        if not new_imgs:
            continue

        np_post = dict(post)
        np_post["dir"] = str(target_cat_dir)
        np_post["tier"] = sub_name
        np_post["post_uid"] = f"{cat_fs}/{sub_name}/{post.get('post_id', '')}"
        np_post["images"] = new_imgs
        updated_all_curated.append(np_post)
        post_group_counter[sub_name] += 1
        if sub_name == core_subdir:
            core_posts.append(np_post)
        else:
            rest_posts.append(np_post)

    # 若原类目子目录因图片全部被选入精品池而变为空目录，安全移除空文件夹（不触及任何非空目录）
    for op in sorted(old_parent_dirs, key=lambda x: len(x.parts), reverse=True):
        try:
            if op.is_dir() and not any(x for x in op.iterdir() if not x.name.startswith(".")):
                for hidden in list(op.iterdir()):
                    if hidden.name.startswith("."):
                        hidden.unlink(missing_ok=True)
                op.rmdir()
        except OSError:
            pass

    d_cache = d_dir / ".distill_cache"
    d_cache.mkdir(parents=True, exist_ok=True)
    v4_common.save_json_atomic(d_cache / "v40_scanned_posts.json", updated_all_curated)
    v4_common.save_json_atomic(d_cache / "v40_scanned_posts_curated_quota.json", updated_all_curated)
    v4_common.save_json_atomic(d_cache / "v40_scanned_posts_core_db.json", core_posts)
    v4_common.save_json_atomic(d_cache / "v40_scanned_posts_rest.json", rest_posts)

    core_sub_cache = d_dir / core_subdir / ".distill_cache"
    core_sub_cache.mkdir(parents=True, exist_ok=True)
    v4_common.save_json_atomic(core_sub_cache / "v40_scanned_posts.json", core_posts)

    rest_sub_cache = d_dir / rest_subdir / ".distill_cache"
    rest_sub_cache.mkdir(parents=True, exist_ok=True)
    v4_common.save_json_atomic(rest_sub_cache / "v40_scanned_posts.json", rest_posts)

    ledger_p = d_dir / "move_ledger.jsonl"
    with ledger_p.open("w", encoding="utf-8") as lf:
        for rec in ledger_records:
            lf.write(json.dumps(rec, ensure_ascii=False) + "\n")

    # 同步刷新原预筛目录缓存：更新 curated_quota 路径，并从备用池移除已移走的 moved_map 图片
    v4_common.save_json_atomic(cur_p, updated_all_curated)
    moved_old_set = set(moved_map.keys())
    cat_cache_dir = p_cache / "prescreen_cats"
    rem_all_posts: list[dict[str, Any]] = []
    rem_core_posts: list[dict[str, Any]] = []
    rem_files_total = 0

    if cat_cache_dir.is_dir():
        for cf in sorted(cat_cache_dir.glob("*.json"), key=lambda p: v4_common.natural_sort_key(p.stem)):
            try:
                cdata = json.loads(cf.read_text(encoding="utf-8"))
            except Exception:
                continue
            cmeta = cdata.get("meta") or {}
            kept_posts: list[dict[str, Any]] = []
            kept_cat_imgs = 0
            for post in cdata.get("posts") or []:
                rem_imgs = [im for im in (post.get("images") or []) if str(im.get("path") or "") not in moved_old_set]
                if rem_imgs:
                    np_p = dict(post)
                    np_p["images"] = rem_imgs
                    kept_posts.append(np_p)
                    kept_cat_imgs += len(rem_imgs)
            cmeta["raw_files"] = kept_cat_imgs
            cmeta["valid_3_4_files"] = kept_cat_imgs
            cmeta["valid_images"] = kept_cat_imgs
            cmeta["valid_posts"] = len(kept_posts)
            v4_common.save_json_atomic(cf, {"meta": cmeta, "posts": kept_posts})
            rem_all_posts.extend(kept_posts)
            if str(cmeta.get("cat_fs") or cf.stem) in core_cats:
                rem_core_posts.extend(kept_posts)
            rem_files_total += kept_cat_imgs

    v4_common.save_json_atomic(p_cache / "v40_scanned_posts.json", rem_all_posts)
    v4_common.save_json_atomic(p_cache / "v40_scanned_posts_core_db.json", rem_core_posts)
    v4_common.save_json_atomic(p_cache / "v40_scanned_posts_core11.json", rem_core_posts)

    core_img_cnt = sum(v for (g, _), v in cat_moved_counter.items() if g == core_subdir)
    rest_img_cnt = sum(v for (g, _), v in cat_moved_counter.items() if g == rest_subdir)
    core_cat_cnt = len({c for (g, c), v in cat_moved_counter.items() if g == core_subdir and v > 0})
    rest_cat_cnt = len({c for (g, c), v in cat_moved_counter.items() if g == rest_subdir and v > 0})

    md_lines = [
        "# 运动户外精品池拆分迁移报告\n",
        f"- 目标目录：`{d_dir}`",
        f"- 迁移原图总数：**{moved_files_count:,} 张**（{len(updated_all_curated):,} 帖｜移动台账：[move_ledger.jsonl](file://{ledger_p})）",
        f"  - **`{core_subdir}/`**：**{core_cat_cnt} 个类目**，**{post_group_counter[core_subdir]:,} 帖**，**{core_img_cnt:,} 张唯一原图**",
        f"  - **`{rest_subdir}/`**：**{rest_cat_cnt} 个类目**，**{post_group_counter[rest_subdir]:,} 帖**，**{rest_img_cnt:,} 张唯一原图**",
        f"- 原目录备用池剩余：**{rem_files_total:,} 张**（路径索引已同步刷新，零断链）\n",
        f"## `{core_subdir}` 明细\n",
        "| 类目 | 移入精品原图数 |",
        "| :--- | ---: |",
    ]
    for (g, c), cnt in sorted(cat_moved_counter.items(), key=lambda kv: (0 if kv[0][0] == core_subdir else 1, -kv[1], kv[0][1])):
        if g == core_subdir:
            md_lines.append(f"| {c} | {cnt:,} |")
    md_lines.extend([
        f"\n## `{rest_subdir}` 前 20 大类目预览\n",
        "| 类目 | 移入精品原图数 |",
        "| :--- | ---: |",
    ])
    rest_sorted = [(c, cnt) for (g, c), cnt in cat_moved_counter.items() if g == rest_subdir]
    rest_sorted.sort(key=lambda x: (-x[1], x[0]))
    for c, cnt in rest_sorted[:20]:
        md_lines.append(f"| {c} | {cnt:,} |")

    summary_p = d_dir / "curated_split_summary.md"
    summary_p.write_text("\n".join(md_lines) + "\n", encoding="utf-8")

    return {
        "status": "ok",
        "dest_dir": str(d_dir),
        "moved_files_total": moved_files_count,
        "core_subdir": core_subdir,
        "core_categories": core_cat_cnt,
        "core_posts": post_group_counter[core_subdir],
        "core_images": core_img_cnt,
        "rest_subdir": rest_subdir,
        "rest_categories": rest_cat_cnt,
        "rest_posts": post_group_counter[rest_subdir],
        "rest_images": rest_img_cnt,
        "missing_sources_count": len(missing_sources),
        "remaining_backup_images": rem_files_total,
        "ledger_path": str(ledger_p),
        "summary_path": str(summary_p),
    }


def _fast_clone_file(src: Path, dst: Path) -> None:
    """在 macOS APFS 上优先使用 clonefile 零额外空间克隆，失败时自动退回 copy2。"""
    import sys
    dst.parent.mkdir(parents=True, exist_ok=True)
    if dst.exists():
        return
    if sys.platform == "darwin":
        try:
            import ctypes
            libc = ctypes.CDLL("libc.dylib", use_errno=True)
            clonefile_fn = libc.clonefile
            clonefile_fn.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_int]
            clonefile_fn.restype = ctypes.c_int
            if clonefile_fn(str(src).encode("utf-8"), str(dst).encode("utf-8"), 0) == 0:
                return
        except Exception:
            pass
    shutil.copy2(src, dst)


def _resolve_pose_export_bucket(post: dict[str, Any], im: dict[str, Any]) -> str:
    """按业务展示大类将动作归入：鞋子展示 / 服饰穿搭 / 手部与静物 / 其他动作。"""
    bz = str(post.get("body_zone") or im.get("body_zone") or "").strip().lower()
    if bz == "footwear":
        return "鞋子展示"
    if bz in ("upper_body", "lower_body", "headwear"):
        return "服饰穿搭"
    if bz in ("object", "handwear"):
        return "手部与静物"
    pool_raw = str(im.get("_v7_pose_pool") or im.get("style_kind") or "").strip()
    if "鞋" in pool_raw:
        return "鞋子展示"
    if any(k in pool_raw for k in ("手部", "静物", "地面")):
        return "手部与静物"
    if any(k in pool_raw for k in ("人物", "human")):
        return "服饰穿搭"
    return "其他动作"


def export_pose_scene_folders(
    *,
    input_dir: Path,
    out_dir: Path,
    queue_path: Path | None = None,
    poses_only: bool = False,
) -> dict[str, Any]:
    """
    基于 v70_dedup_full_queue.json，在 out_dir 下梳理出「动作/」与「场景/」两个文件夹：
    - 动作/：去重后的唯一动作（not _skip_pose），按展示大类分「鞋子展示/」「服饰穿搭/」「手部与静物/」子目录，内部按 0001.ext 编号；
    - 场景/：全量合格场景（not _skip_env and not _skip_env_view），直接按 0001/<filename>, 0002/<filename>... 保持多视角分组。
    """
    in_root = Path(input_dir).expanduser().resolve()
    out_root = Path(out_dir).expanduser().resolve()
    q_path = Path(queue_path).expanduser().resolve() if queue_path else (out_root / ".distill_cache" / "v70_dedup_full_queue.json")
    if not q_path.is_file():
        raise FileNotFoundError(f"未找到 v7.0 去重队列缓存: {q_path}")

    pose_dir = out_root / "动作"
    scene_dir = out_root / "场景"
    if pose_dir.exists():
        shutil.rmtree(pose_dir)
    pose_dir.mkdir(parents=True, exist_ok=True)
    if not poses_only:
        if scene_dir.exists():
            shutil.rmtree(scene_dir)
        scene_dir.mkdir(parents=True, exist_ok=True)

    posts = json.loads(q_path.read_text(encoding="utf-8"))
    pose_count = 0
    scene_count = 0
    scene_post_count = 0
    missing_sources = 0
    pose_pool_stats: Counter[str] = Counter()
    pose_bucket_counts: Counter[str] = Counter()
    scene_cat_stats: Counter[str] = Counter()

    for post in posts if isinstance(posts, list) else []:
        skip_env_post = bool(post.get("_skip_env"))
        post_scene_imgs: list[tuple[Path, str]] = []

        for im in post.get("images") or []:
            src_str = str(im.get("path") or "").strip()
            if not src_str:
                continue
            src = Path(src_str)
            if not src.is_file():
                missing_sources += 1
                continue

            try:
                rel = src.relative_to(in_root)
                top_cat = (rel.parts[0] if len(rel.parts) >= 2 else "其他").strip()
            except ValueError:
                top_cat = "其他"

            if not bool(im.get("_skip_pose")):
                pose_count += 1
                bucket = _resolve_pose_export_bucket(post, im)
                pose_bucket_counts[bucket] += 1
                bucket_dir = pose_dir / bucket
                bucket_dir.mkdir(parents=True, exist_ok=True)
                pool_raw = str(im.get("_v7_pose_pool") or im.get("style_kind") or "其他动作").strip()
                _fast_clone_file(src, bucket_dir / f"{pose_bucket_counts[bucket]:04d}{src.suffix.lower()}")
                pose_pool_stats[pool_raw.split("/")[0] if "/" in pool_raw else pool_raw] += 1

            if (not poses_only) and (not skip_env_post) and (not bool(im.get("_skip_env_view"))):
                post_scene_imgs.append((src, top_cat))

        if (not poses_only) and post_scene_imgs:
            scene_post_count += 1
            group_dir = scene_dir / f"{scene_post_count:04d}"
            for src, top_cat in post_scene_imgs:
                _fast_clone_file(src, group_dir / src.name)
                scene_count += 1
                scene_cat_stats[top_cat] += 1

    return {
        "status": "ok",
        "pose_dir": str(pose_dir),
        "pose_count": pose_count,
        "pose_bucket_stats": dict(pose_bucket_counts),
        "pose_pool_stats": dict(pose_pool_stats),
        "scene_dir": str(scene_dir),
        "scene_posts": scene_post_count,
        "scene_count": scene_count,
        "scene_cat_stats": dict(sorted(scene_cat_stats.items())),
        "missing_sources": missing_sources,
    }
