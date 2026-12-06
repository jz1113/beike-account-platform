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
_COOKING_CAT_HINTS = ("烧烤", "野餐", "炊具", "餐具", "炉", "锅", "壶", "杯", "水具", "保温")


def _hex_luma_sat(hex_str: Any) -> tuple[float, int]:
    h = str(hex_str or "#808080").strip().lstrip("#")
    if len(h) != 6:
        return 128.0, 0
    try:
        r, g, b = int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16)
    except ValueError:
        return 128.0, 0
    return 0.299 * r + 0.587 * g + 0.114 * b, max(r, g, b) - min(r, g, b)


def classify_image_style_and_waste(
    im: dict[str, Any],
    prod_mode: str = "wearable",
    cate3: str = "",
) -> tuple[str, str]:
    """
    单图级「三风格分流 + 真废片拦截」（v4.9）：
    返回 (style_kind, waste_reason)：
      - 废片：("waste", reason)
      - 有效三风格：("human_body" | "human_closeup" | "flatlay_still", "")
    """
    joints = im.get("joints") or {}
    is_body = (
        bool(im.get("has_pose"))
        or int(im.get("face_count") or 0) > 0
        or len(joints) >= 5
    )
    pa = float(im.get("person_area_ratio") or 0.0)
    sh = float(im.get("sharpness") or 0.0)
    lu = float(im.get("mean_luma") or 0.0)
    mt = int(im.get("meaningful_text_count") or 0)
    sv = im.get("spatial_vec") or []
    colors = im.get("colors") or {}
    bgu_l, bgu_s = _hex_luma_sat(colors.get("bg_upper"))
    bgs_l, bgs_s = _hex_luma_sat(colors.get("bg_side"))

    has_fg_probe = ("fg_area_ratio" in im) or ("top_labels" in im)
    fg = float(im.get("fg_area_ratio") or 0.0)
    labels = im.get("top_labels") or {}
    max_prod = max((float(labels.get(k) or 0.0) for k in _PRODUCT_TAXONOMY_KEYS), default=0.0)

    if sh < 35.0 or lu < 18.0 or lu > 246.0:
        return "waste", "blur_or_exposure"

    doc_score = max(
        float(labels.get("document") or 0.0),
        float(labels.get("screenshot") or 0.0),
        float(labels.get("printed_page") or 0.0),
    )
    doc_or_code = max(doc_score, float(labels.get("barcode") or 0.0))
    if (
        mt >= 10
        or doc_score >= 0.45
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

    if (not is_body) and pa >= 0.975 and sh < 115.0:
        return "waste", "full_bleed_fabric_macro"

    if (not is_body) and pa <= 0.095 and has_fg_probe:
        if fg < 0.065:
            return "waste", "pure_scenery_no_subject"
        max_scenery = max((float(labels.get(k) or 0.0) for k in _PURE_SCENERY_KEYS), default=0.0)
        if max_scenery >= 0.70 and max_prod < 0.12:
            return "waste", "pure_landscape_terrain"
        if max(float(labels.get("cardboard_box") or 0.0), float(labels.get("carton") or 0.0)) >= 0.65 and max_prod < 0.15:
            return "waste", "packaging_box_clutter"
        max_pet = max((float(labels.get(k) or 0.0) for k in _PET_KEYS), default=0.0)
        is_cook = any(k in str(cate3 or "") for k in _COOKING_CAT_HINTS)
        max_food = 0.0 if is_cook else max((float(labels.get(k) or 0.0) for k in _FOOD_KEYS), default=0.0)
        if max(max_pet, max_food) >= 0.45 and max_prod < 0.15:
            return "waste", "irrelevant_food_or_pet"

    if is_body:
        return "human_body", ""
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
    绝不打开图片像素，确保多档位同名类目合并扫描、无命名冲突。
    """
    by_cat: dict[str, list[tuple[str, str, Path, str, list[Path]]]] = defaultdict(list)
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted((d for d in dirs if not d.startswith(".")), key=v4_common.natural_sort_key)
        root_p = Path(root)
        if root_p.name.startswith("."):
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
            tier, cat_fs = flat_tier, flat_cat_fs
        else:
            tier, cat_fs = dd._resolve_tier_and_cat_from_rel(input_dir, root_p)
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


def _is_prescreen_env_view(im: dict[str, Any], pmode: str) -> bool:
    if bool(im.get("is_hand_near_face")):
        return False
    sc = str(im.get("shot_scale") or "").upper()
    if sc in ("MACRO_DETAIL", "HAND_DETAIL", "HEAD_CLOSEUP", "LOW_ANGLE_SHOE"):
        return False
    sk = str(im.get("style_kind") or "")
    ar = float(im.get("person_area_ratio") or 0.0)
    if sk == "flatlay_still":
        fg = float(im.get("fg_area_ratio") or 0.0)
        return 0.06 <= fg <= 0.58 and int(im.get("meaningful_text_count") or 0) <= 2
    if pmode != "object":
        return bool(im.get("has_pose")) and 0.075 <= ar <= 0.52
    return ar <= 0.52


def _count_valid_env_posts(posts: list[dict[str, Any]], min_views: int = 4) -> tuple[int, int]:
    p_cnt = 0
    v_cnt = 0
    for post in posts:
        pmode = str(post.get("product_mode") or "wearable").strip().lower()
        ok_views = sum(1 for im in (post.get("images") or []) if _is_prescreen_env_view(im, pmode))
        if ok_views >= min_views:
            p_cnt += 1
            v_cnt += ok_views
    return p_cnt, v_cnt


def select_curated_quota_posts(
    all_posts: list[dict[str, Any]],
    max_poses_per_cat: int,
    max_scene_posts_per_cat: int,
    dedup_threshold: float,
    min_env_views: int = 4,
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
            ok_ims = [im for im in (post.get("images") or []) if _is_prescreen_env_view(im, pmode)]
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
) -> dict[str, Any]:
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
                "colors": colors,
                "fg_instance_count": fg_inst,
                "fg_area_ratio": round(fg_area, 4),
                "fg_touch_corners": fg_corners,
                "fg_bbox": fg_bbox,
                "top_labels": top_labels,
            }

            style_kind, waste_reason = classify_image_style_and_waste(im_obj, prod_mode=prod_mode, cate3=cate3)
            if waste_reason:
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
    min_env_views: int = 4,
    min_side: int = 600,
    io_workers: int = 8,
    vision_workers: int = 6,
    only_filtered_in_summary: bool = False,
    force_rescan: bool = False,
    delete_waste: bool = False,
) -> dict[str, Any]:
    """
    执行零 GPU 本机多核断点预筛（支持 --delete-waste 物理删废），生成标准化三风格缓存与漏斗报告。
    """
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
) -> dict[str, Any]:
    """
    从预筛结果目录读取 curated 精品配额清单，将选中的唯一原图原子移动至独立目录 dest_dir，
    按是否在产核心类目拆分为 `在产类目/` 与 `剩余类目/` 两个子目录，
    并同步刷新 dest_dir 与 prescreen_dir 两边的 .distill_cache 路径索引，保持 1:1 零断链。
    """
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
