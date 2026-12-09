"""jd-seed-asset-distiller core module: vision_and_cache"""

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

VISION_BIN = get_vision_probe_bin_path()

def ensure_vision_probe_bin(vision_src: Path | None = None) -> Path:
    """在 macOS 上按 vision_probe.swift 源码哈希自动按需编译至 ~/.cache/jd-seed-asset-distiller/，绝不污染技能目录。"""
    src = vision_src or VISION_SRC
    bin_path = get_vision_probe_bin_path(src)
    if bin_path.is_file():
        try:
            subprocess.run(["chmod", "+x", str(bin_path)], check=False)
            if sys.platform == "darwin":
                subprocess.run(["xattr", "-d", "com.apple.quarantine", str(bin_path)], stderr=subprocess.DEVNULL, check=False)
            probe = subprocess.run([str(bin_path)], input="", capture_output=True)
            if probe.returncode in (0, 1, 2):
                return bin_path
        except OSError:
            pass
    if sys.platform == "darwin" and src.is_file() and shutil.which("swiftc"):
        print(f"[INFO] 正在本地按源码哈希编译 Apple Vision 探针 -> {bin_path} ...", flush=True)
        tmp_bin = bin_path.with_suffix(".tmp")
        subprocess.check_call(["swiftc", "-O", str(src), "-o", str(tmp_bin)])
        subprocess.run(["chmod", "+x", str(tmp_bin)], check=False)
        tmp_bin.replace(bin_path)
        return bin_path
    raise FileNotFoundError(f"未找到或无法编译 Apple Vision 探针: {bin_path}（当前平台: {sys.platform}）")


_ensure_vision_binary = ensure_vision_probe_bin


_DEFERRED_MANIFEST_LOCK = threading.Lock()


def _load_deferred_vlm_manifest(cache_dir: Path) -> dict[str, Any]:
    """读取延迟 VLM 分析清单（存于 .distill_cache，不进入 03_system_assets_pack）。"""
    mf_path = cache_dir / DEFERRED_VLM_MANIFEST_NAME
    if not mf_path.is_file():
        return {"poses": {}, "scenes": {}}
    try:
        data = json.loads(mf_path.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            return {
                "poses": dict(data.get("poses") or {}),
                "scenes": dict(data.get("scenes") or {}),
            }
    except Exception:
        pass
    return {"poses": {}, "scenes": {}}


def _update_deferred_vlm_manifest(cache_dir: Path, section: str, entries: dict[str, Any]) -> None:
    """线程安全增量合并延迟 VLM 分析清单。"""
    if not entries:
        return
    cache_dir.mkdir(parents=True, exist_ok=True)
    mf_path = cache_dir / DEFERRED_VLM_MANIFEST_NAME
    with _DEFERRED_MANIFEST_LOCK:
        cur = _load_deferred_vlm_manifest(cache_dir)
        sec_map = cur.setdefault(section, {})
        sec_map.update(entries)
        v4_common.save_json_atomic(mf_path, cur)


def _remove_deferred_vlm_manifest_keys(cache_dir: Path, section: str, keys: list[str]) -> None:
    """从延迟 VLM 清单中清理本批次已精校完的记录键，避免后续增量微批重复扫描。"""
    if not keys:
        return
    mf_path = cache_dir / DEFERRED_VLM_MANIFEST_NAME
    if not mf_path.is_file():
        return
    with _DEFERRED_MANIFEST_LOCK:
        cur = _load_deferred_vlm_manifest(cache_dir)
        sec_map = cur.get(section)
        if not isinstance(sec_map, dict) or not sec_map:
            return
        removed = False
        for k in keys:
            if k in sec_map:
                sec_map.pop(k, None)
                removed = True
        if removed:
            v4_common.save_json_atomic(mf_path, cur)


_FILE_CONTENT_SHA_LOCK = threading.Lock()


_FILE_CONTENT_SHA_CACHE: dict[str, str] = {}


def _get_file_content_sha16(fp: Path) -> str:
    """按图片字节内容计算 16 位 SHA1 摘要（带线程安全内存缓存，搬移/重命名原图后仍可 100% 命中缓存）。"""
    key = str(fp)
    with _FILE_CONTENT_SHA_LOCK:
        cached = _FILE_CONTENT_SHA_CACHE.get(key)
        if cached:
            return cached
    try:
        digest = hashlib.sha1(fp.read_bytes()).hexdigest()[:16]
    except Exception:
        digest = hashlib.sha1(key.encode("utf-8")).hexdigest()[:16]
    with _FILE_CONTENT_SHA_LOCK:
        _FILE_CONTENT_SHA_CACHE[key] = digest
    return digest


def migrate_distill_cache_to_content_sha(cache_dir: Path, input_dir: Path) -> dict[str, Any]:
    """
    在原图目录合并或重命名之前，将 .distill_cache 中按原路径哈希的缓存预热复制为按图像内容哈希键：
    覆盖 v41_pose、v40_env、v42_persona、v42_pose_env_skip，并清理失效的 v40_scanned_posts*.json。
    """
    cache_dir = cache_dir.expanduser().resolve()
    input_dir = input_dir.expanduser().resolve()
    if not cache_dir.is_dir() or not input_dir.is_dir():
        return {"scanned_images": 0, "migrated_pose": 0, "migrated_env": 0, "migrated_persona": 0, "migrated_env_skip": 0}

    all_imgs: list[Path] = []
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted((d for d in dirs if not d.startswith(".")), key=v4_common.natural_sort_key)
        root_p = Path(root)
        if root_p.name.startswith("."):
            continue
        for f in sorted(files, key=v4_common.natural_sort_key):
            if not f.startswith(".") and Path(f).suffix.lower() in IMAGE_EXTS:
                all_imgs.append(root_p / f)

    mig_pose = 0
    mig_env = 0
    mig_persona = 0
    mig_skip = 0
    all_scales = (
        ("FULL_BODY", "wearable", "hd"),
        ("CHEST_HALF", "wearable", "hd"),
        ("THREE_QUARTER", "wearable", "hd"),
        ("DYNAMIC_SEATED", "wearable", "hd"),
        ("HEAD_CLOSEUP", "wearable", "hd"),
        ("LOW_ANGLE_SHOE", "wearable", "hl"),
        ("HAND_DETAIL", "wearable", "hl"),
        ("MACRO_DETAIL", "wearable", "hl"),
        ("OBJ_HERO", "object", "obj"),
        ("OBJ_SIDE45", "object", "obj"),
        ("OBJ_HAND", "object", "obj"),
        ("OBJ_MACRO", "object", "obj"),
    )

    for fp in all_imgs:
        fp_resolved = fp.resolve()
        csha = _get_file_content_sha16(fp_resolved)
        path_variants = list(dict.fromkeys([str(fp), str(fp_resolved)]))

        # 1) pose 线稿缓存（含无头/有头两种模式，避免后续因序位微小变动触发未命中）
        for p_str in path_variants:
            for sc, pmode, mode_tok in all_scales:
                old_sha = hashlib.sha1(f"{p_str}|{sc}|{pmode}|v41_dynamic_pose_single_ref".encode("utf-8")).hexdigest()[:16]
                old_p = cache_dir / f"v41_pose_{old_sha}.png"
                if old_p.is_file() and old_p.stat().st_size > 4_000:
                    new_p = cache_dir / f"v41_pose_c_{csha}_{mode_tok}_{pmode}.png"
                    if not new_p.is_file():
                        shutil.copy2(old_p, new_p)
                        mig_pose += 1
                    # 若是普通人像，同步为有头/常见裁切保底兼容（防止未走 Vision 的少数样本重算）
                    if pmode == "wearable" and mode_tok == "hd":
                        alt_hl = cache_dir / f"v41_pose_c_{csha}_hl_{pmode}.png"
                        if sc == "MACRO_DETAIL" and not alt_hl.is_file():
                            shutil.copy2(old_p, alt_hl)

            # 2) env 空镜缓存
            old_es = hashlib.sha1(f"{p_str}|v40_dynamic_env".encode("utf-8")).hexdigest()[:16]
            old_ep = cache_dir / f"v40_env_{old_es}.png"
            if old_ep.is_file() and old_ep.stat().st_size > 40_000:
                new_ep = cache_dir / f"v40_env_c_{csha}.png"
                if not new_ep.is_file():
                    shutil.copy2(old_ep, new_ep)
                    mig_env += 1

            # 3) persona VLM 缓存
            old_ps = hashlib.sha1(f"{p_str}|v42_persona_clean".encode("utf-8")).hexdigest()[:16]
            old_pp = cache_dir / f"v42_persona_{old_ps}.json"
            if old_pp.is_file():
                new_pp = cache_dir / f"v42_persona_c_{csha}.json"
                if not new_pp.is_file():
                    shutil.copy2(old_pp, new_pp)
                    mig_persona += 1

            # 4) 静物纯环境跳过缓存
            old_ss = hashlib.sha1(f"{p_str}|v42_pose_env_skip".encode("utf-8")).hexdigest()[:16]
            old_sp = cache_dir / f"v42_pose_env_skip_{old_ss}.json"
            if old_sp.is_file():
                new_sp = cache_dir / f"v42_pose_env_skip_c_{csha}.json"
                if not new_sp.is_file():
                    shutil.copy2(old_sp, new_sp)
                    mig_skip += 1

    # 清除旧路径扫描缓存，确保合并新路径后重新扫描
    removed_scans = 0
    for scf in cache_dir.glob("v40_scanned_posts*.json"):
        scf.unlink(missing_ok=True)
        removed_scans += 1

    return {
        "scanned_images": len(all_imgs),
        "migrated_pose": mig_pose,
        "migrated_env": mig_env,
        "migrated_persona": mig_persona,
        "migrated_env_skip": mig_skip,
        "cleared_scan_caches": removed_scans,
    }


def _find_sidecar_image_for_json(jp: Path) -> Path | None:
    """按 .png/.jpg/.jpeg/.webp 顺序定位与 sidecar JSON 同目录同干名的资产图片。"""
    stem_base = jp.with_suffix("")
    for ext in _PACK_IMAGE_EXTS:
        cand = Path(f"{stem_base}{ext}")
        if cand.is_file():
            return cand
    return None


def _build_sidecar_id_to_png_map(sub_dir: Path) -> dict[str, Path]:
    """扫描 pose_singles 或 env_sheets 子目录，按同目录非空图片反查记录（优先类目隔离键防止跨类目 ID 碰撞）。"""
    mapping: dict[str, Path] = {}
    if not sub_dir.is_dir():
        return mapping
    for jp in sorted(sub_dir.rglob("*.json")):
        if jp.name in ("pose_index.json", "env_index.json", ZH_POSE_INDEX_NAME, ZH_ENV_INDEX_NAME) or jp.name.startswith("._"):
            continue
        img_p = _find_sidecar_image_for_json(jp)
        if not img_p or not img_p.is_file() or img_p.stat().st_size <= 0:
            continue
        try:
            obj = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(obj, dict):
            continue
        cat_raw = str(obj.get("cat_l3") or obj.get("cate3") or "").strip()
        cat_fs = _cat_fs_name(cat_raw) if cat_raw else ""
        if not cat_fs:
            try:
                rel_parts = jp.relative_to(sub_dir).parts
                if len(rel_parts) >= 2:
                    cat_fs = rel_parts[0]
            except Exception:
                cat_fs = ""
        for k in (obj.get("id"), obj.get("asset_uid"), obj.get("pose_id"), jp.stem):
            tok = str(k or "").strip()
            if not tok:
                continue
            bare = tok.split(":", 1)[1] if ":" in tok else tok
            if cat_fs:
                mapping.setdefault(f"{cat_fs}:{tok}", img_p)
                mapping.setdefault(f"{cat_fs}:{bare}", img_p)
            mapping.setdefault(tok, img_p)
            mapping.setdefault(bare, img_p)
    return mapping


def _resolve_pack_item_png(
    pack_dir: Path,
    item: dict[str, Any],
    id_map: dict[str, Path] | None = None,
) -> Path | None:
    """优先按类目+id 命中同目录非空图片，再兼容 file_path 及后缀变更回退。"""
    cat_raw = str(item.get("cat_l3") or item.get("cate3") or "").strip()
    cat_fs = _cat_fs_name(cat_raw) if cat_raw else ""
    if id_map:
        for k in (item.get("id"), item.get("asset_uid"), item.get("pose_id")):
            tok = str(k or "").strip()
            if not tok:
                continue
            cand_keys = [f"{cat_fs}:{tok}"] if cat_fs else [tok]
            for ck in cand_keys:
                p = id_map.get(ck)
                if p is not None and p.is_file() and p.stat().st_size > 0:
                    return p
            if not cat_fs:
                p = id_map.get(tok)
                if p is not None and p.is_file() and p.stat().st_size > 0:
                    return p
    rel = str(item.get("file_path") or item.get("relative_path") or "").strip()
    if rel:
        p = pack_dir / rel
        if p.is_file() and p.stat().st_size > 0:
            return p
        for ext in _PACK_IMAGE_EXTS:
            cand = p.with_suffix(ext)
            if cand.is_file() and cand.stat().st_size > 0:
                return cand
    return None


def _compute_env_dhash_and_foliage(png_path: Path) -> tuple[str, float]:
    """计算实景空镜的 64 位感知指纹 dhash 与植被绿意占比 green_foliage_ratio。"""
    if not png_path or not png_path.is_file():
        return "", 0.0
    try:
        with Image.open(png_path) as im:
            gray_small = im.convert("L").resize((9, 8), PIL_BILINEAR)
            g_arr = np.asarray(gray_small, dtype=np.int16)
            diff = g_arr[:, 1:] > g_arr[:, :-1]
            bits = 0
            for b in diff.flatten():
                bits = (bits << 1) | int(bool(b))
            dhash_hex = f"{bits:016x}"

            rgb_small = im.convert("RGB").resize((64, 64), PIL_BILINEAR)
            arr = np.asarray(rgb_small, dtype=np.float32)
            r, g, b = arr[:, :, 0], arr[:, :, 1], arr[:, :, 2]
            green_mask = (g > r * 1.15) & (g > b * 1.20) & (g > 55.0)
            green_ratio = round(float(green_mask.mean()), 4)
            return dhash_hex, green_ratio
    except Exception:
        return "", 0.0


def _strip_png_metadata_if_needed(img_path: Path) -> bool:
    """清除 PNG/JPEG 中残留的 EXIF / ICC / text 元数据，并按灰度/彩色最优无损参数重写。"""
    try:
        ext = img_path.suffix.lower()
        with Image.open(img_path) as im:
            has_meta = any(k in im.info for k in ("exif", "icc_profile", "comment", "xmp", "XML:com.adobe.xmp")) or (
                ext == ".png" and bool(im.info)
            )
            tid_tok = f"{os.getpid()}.{threading.get_ident()}"
            if ext in (".jpg", ".jpeg"):
                if not has_meta and im.mode == "RGB":
                    return False
                clean = im.convert("RGB")
                tmp = img_path.with_name(f".{img_path.name}.tmp.{tid_tok}")
                try:
                    clean.save(tmp, format="JPEG", quality=96, subsampling=0, optimize=True)
                    tmp.replace(img_path)
                finally:
                    tmp.unlink(missing_ok=True)
                return True
            if ext == ".png":
                if im.mode == "L":
                    if not has_meta:
                        return False
                    tmp = img_path.with_name(f".{img_path.name}.tmp.{tid_tok}")
                    try:
                        im.save(tmp, format="PNG", optimize=True, compress_level=9)
                        tmp.replace(img_path)
                    finally:
                        tmp.unlink(missing_ok=True)
                    return True
                rgb = im.convert("RGB")
                arr = np.asarray(rgb, dtype=np.uint8)
                is_pure_gray = bool(np.array_equal(arr[:, :, 0], arr[:, :, 1]) and np.array_equal(arr[:, :, 1], arr[:, :, 2]))
                if (not has_meta) and (not is_pure_gray):
                    return False
                tmp = img_path.with_name(f".{img_path.name}.tmp.{tid_tok}")
                try:
                    if is_pure_gray:
                        Image.fromarray(arr[:, :, 0], mode="L").save(tmp, format="PNG", optimize=True, compress_level=9)
                    else:
                        rgb.save(tmp, format="PNG", optimize=True, compress_level=9)
                    tmp.replace(img_path)
                finally:
                    tmp.unlink(missing_ok=True)
                return True
        return False
    except Exception:
        return False


def _joint_xy(pt: Any, min_conf: float = 0.18) -> tuple[float, float] | None:
    """统一提取关节点 (x, y) 坐标，同时兼容 Apple Vision dict 与 [x, y] list/tuple。"""
    if isinstance(pt, dict):
        if "confidence" in pt:
            try:
                if float(pt.get("confidence") or 0.0) < min_conf:
                    return None
            except Exception:
                return None
        try:
            return float(pt["x"]), float(pt["y"])
        except Exception:
            return None
    if isinstance(pt, (list, tuple)) and len(pt) >= 2:
        try:
            return float(pt[0]), float(pt[1])
        except Exception:
            return None
    return None


def _analyze_pose_wireframe_geometry(raw_bytes: bytes) -> dict[str, Any]:
    """
    对纯黑线白底人台图片做纯离线像素几何体检（零外部 API）：
    1) 检测上区是否存在闭环椭圆头颅轮廓（无头则穿戴图必须归入 DETAIL_POV / MACRO_DETAIL）；
    2) 测算肩宽 / 腰宽 / 臀宽比例，识别典型的细腰宽胯沙漏女体人台轮廓以防误标 male。
    """
    try:
        with Image.open(io.BytesIO(raw_bytes)) as im_raw:
            gray = np.asarray(im_raw.convert("L").resize((240, 320), PIL_BILINEAR), dtype=np.float32)
    except Exception:
        return {"has_head_oval": True, "looks_female_hourglass": False, "waist_to_hip": 1.0, "hip_to_shoulder": 0.9}

    ink = gray < 210.0
    ys, xs = np.where(ink)
    if len(ys) < 120:
        return {"has_head_oval": False, "looks_female_hourglass": False, "waist_to_hip": 1.0, "hip_to_shoulder": 0.9}

    y_min, y_max = int(ys.min()), int(ys.max())
    span_h = max(1, y_max - y_min)

    def _band_width(y0_f: float, y1_f: float) -> float:
        r0 = max(0, int(y_min + span_h * y0_f))
        r1 = min(gray.shape[0], int(y_min + span_h * y1_f))
        if r1 <= r0:
            return 0.0
        sub = ink[r0:r1, :]
        # 空心轮廓与头颅十字准星内部间隔常为 10..24px，阈值放宽至 > 28px 才能保持单躯干/头部连通，同时剔除远端手掌
        row_spans = []
        for row in sub:
            cols = np.where(row)[0]
            if len(cols) >= 2:
                gaps = np.where(np.diff(cols) > 48)[0]
                if len(gaps) >= 1:
                    segs = np.split(cols, gaps + 1)
                    center_seg = max(segs, key=lambda s: int(s[-1] - s[0]))
                    row_spans.append(float(center_seg[-1] - center_seg[0]))
                else:
                    row_spans.append(float(cols[-1] - cols[0]))
        return float(np.median(row_spans)) if row_spans else 0.0

    # 顶区 0%..16% 检查是否有完整头颅（锁定在躯干中轴 center_x ± 46px 内，免受高举双手干扰且不断开空心十字头颅）
    torso_mask = (ys >= y_min + span_h * 0.18) & (ys <= y_min + span_h * 0.45)
    center_x = float(np.median(xs[torso_mask])) if np.any(torso_mask) else float(np.median(xs))
    hx0, hx1 = max(0, int(center_x - 46)), min(gray.shape[1], int(center_x + 46))
    head_r0, head_r1 = y_min, min(gray.shape[0], int(y_min + span_h * 0.16))
    head_sub = ink[head_r0:head_r1, hx0:hx1] if head_r1 > head_r0 and hx1 > hx0 else ink[0:0, 0:0]
    head_ink_rows = int(np.sum(head_sub.any(axis=1))) if head_sub.size else 0
    head_row_ws = [float(np.where(r)[0][-1] - np.where(r)[0][0]) for r in head_sub if np.count_nonzero(r) >= 2]
    head_w = float(np.median(head_row_ws)) if head_row_ws else 0.0
    shoulder_w = _band_width(0.14, 0.24)
    waist_w = _band_width(0.28, 0.38)
    hip_w = _band_width(0.42, 0.52)

    has_head_oval = (y_min > 2) and (span_h >= 110) and (head_ink_rows >= 8) and (6.0 <= head_w <= 92.0)
    waist_to_hip = (waist_w / hip_w) if hip_w > 12.0 else 1.0
    hip_to_shoulder = (hip_w / shoulder_w) if shoulder_w > 12.0 else 0.9
    looks_female_hourglass = (
        waist_w > 10.0 and hip_w > 18.0 and shoulder_w > 18.0
        and waist_to_hip < 0.68 and (0.94 <= hip_to_shoulder <= 1.42)
    )
    return {
        "has_head_oval": bool(has_head_oval),
        "looks_female_hourglass": bool(looks_female_hourglass),
        "waist_to_hip": round(waist_to_hip, 3),
        "hip_to_shoulder": round(hip_to_shoulder, 3),
    }


def _infer_offline_pose_phrase(
    shot_scale: str,
    joints: dict[str, Any] | None = None,
    has_back_pose: bool = False,
) -> tuple[str, str]:
    """当未提供显式视觉审校动作时，结合关节点几何位置生成有区分度的纯中文姿态短语与动作描摹。"""
    j = joints or {}
    lw = _joint_xy(j.get("left_hand_joint") or j.get("left_forearm_joint"))
    rw = _joint_xy(j.get("right_hand_joint") or j.get("right_forearm_joint"))
    ls = _joint_xy(j.get("left_shoulder_1_joint"))
    rs = _joint_xy(j.get("right_shoulder_1_joint"))
    hip = _joint_xy(j.get("root") or j.get("left_upLeg_joint") or j.get("right_upLeg_joint"))

    raised_hands = 0
    for wrist, shoulder in ((lw, ls), (rw, rs)):
        if wrist is not None and shoulder is not None:
            if wrist[1] < shoulder[1] - 0.03:
                raised_hands += 1

    near_waist = 0
    if hip is not None:
        hip_y = hip[1]
        for wrist in (lw, rw):
            if wrist is not None and abs(wrist[1] - hip_y) < 0.08:
                near_waist += 1

    if has_back_pose:
        if shot_scale == "SEATED_FULL":
            return "背向屈膝坐姿", "人物背向镜头落坐，肩背呈微前倾放松状态，双膝弯折顺势着地展现后襟廓形。"
        if raised_hands >= 1:
            return "背向抬手侧望", "人物背对镜头站立并单手轻抬至肩领处，肩线平稳打开，清晰呈现背部版型与肩袖走线。"
        return "正背垂手站姿", "人物正背面垂直站立，双臂自然垂于髋侧，后背立裁廓形与下摆线条利落贴合。"

    if shot_scale == "SEATED_FULL":
        if raised_hands >= 1:
            return "抬手随性坐姿", "人物屈膝落坐且上身微侧倾，单臂自然抬起配合肘腕微屈，展现宽松舒适的坐姿折痕。"
        return "屈膝放松坐姿", "人物双膝一屈一伸自然落坐，双臂搭放膝侧或微倚支撑点，肩髋重心稳健平衡。"
    if shot_scale == "CHEST_HALF":
        if raised_hands >= 1:
            return "近景抬手半身", "胸上近景中单手微抬轻搭肩领旁侧，双肩微转错落，突显领口结构与袖肘自然折叠。"
        return "平视半身站姿", "胸上近景居中站立，双肩放松下沉且肩臂自然垂顺，立体展现领襟与前胸版型层次。"
    if shot_scale == "HEAD_CLOSEUP":
        return "头肩近景特写", "聚焦头部、颈侧与肩领衔接区域，头部微偏侧望，完整预留帽饰与面颊留白空间。"
    if shot_scale == "THREE_QUARTER":
        return "七分身微倾站姿", "单腿微承重令髋线略偏，手臂顺垂体侧或微屈贴近衣摆，七分画幅展露上装垂坠比例。"
    if shot_scale == "LOW_ANGLE_SHOE":
        return "低机位迈步近景", "低机位贴近地面聚焦足踝与双脚一前一后交错迈步姿态，小腿发力线条利落干净。"
    if shot_scale == "HAND_DETAIL":
        return "手部微屈持握", "聚焦腕部与五指微屈发力伸展角度，完整展现腕口与掌背佩戴贴合状态。"
    if shot_scale == "MACRO_DETAIL":
        return "局部细节特写", "聚焦特定局部结构的近距折叠与边缘线条，手臂或躯干微倾形成干净紧凑的局部画面。"

    # FULL_BODY 默认基于腕/肩/髋相对高度细分站姿
    if raised_hands >= 2:
        return "双手举臂站姿", "人物全身平视站立，双臂对称上举至头肩两侧，充分拉开腋下与肩袖延展空间。"
    if raised_hands == 1:
        return "单手轻抬站姿", "人物全身重心稳落双足，单手曲肘抬至肩领侧方，另一臂自然垂顺髋旁。"
    if near_waist >= 2:
        return "双手搭胯站姿", "人物单膝微松、重心略偏一侧，双手微屈搭放髋胯外侧，利落收束腰腹及下摆轮廓。"
    return "全身舒展站姿", "人物双足微开稳立，肩线自然下沉且双臂顺垂体侧，单膝微松形成松弛利落的全身站姿。"


def _compute_image_camera_pitch(im: dict[str, Any], action_txt: str = "") -> str:
    """
    基于原图关节点几何比例（眼耳垂差、腿躯透视比、垂直构图留白）与头颈文本线索，
    离线计算真实机位俯仰角桶：low_angle_up / high_angle_down / eye_level。
    """
    j = im.get("joints") if isinstance(im.get("joints"), dict) else {}
    neck = _joint_xy(j.get("neck_1_joint"), min_conf=0.15)
    root = _joint_xy(j.get("root"), min_conf=0.15)
    lk = _joint_xy(j.get("left_leg_joint"), min_conf=0.15)
    rk = _joint_xy(j.get("right_leg_joint"), min_conf=0.15)
    la = _joint_xy(j.get("left_foot_joint"), min_conf=0.15)
    ra = _joint_xy(j.get("right_foot_joint"), min_conf=0.15)
    le = _joint_xy(j.get("left_eye_joint"), min_conf=0.15)
    re = _joint_xy(j.get("right_eye_joint"), min_conf=0.15)
    lear = _joint_xy(j.get("left_ear_joint"), min_conf=0.15)
    rear = _joint_xy(j.get("right_ear_joint"), min_conf=0.15)

    sc = str(im.get("shot_scale") or "").strip().upper()
    area = float(im.get("person_area_ratio") or 0.0)
    torso_h = abs(root[1] - neck[1]) if (root and neck) else float(im.get("torso_len") or 0.0)
    leg_pts = [p[1] for p in (la, ra, lk, rk) if p is not None]
    leg_h = (max(leg_pts) - root[1]) if (root and leg_pts) else 0.0
    leg_to_torso = (leg_h / torso_h) if torso_h > 0.05 else 0.0

    eye_ys = [p[1] for p in (le, re) if p is not None]
    ear_ys = [p[1] for p in (lear, rear) if p is not None]
    eye_ear_dy = (sum(eye_ys) / len(eye_ys) - sum(ear_ys) / len(ear_ys)) if (eye_ys and ear_ys) else None

    all_ys = []
    for k_pt in j.values():
        xy = _joint_xy(k_pt, min_conf=0.15)
        if xy is not None:
            all_ys.append(xy[1])
    top_y = min(all_ys) if all_ys else 0.3
    bot_y = max(all_ys) if all_ys else 0.8

    txt = str(action_txt or "")
    up_kw = any(k in txt for k in ("仰头", "仰望", "抬头", "微仰", "俯视镜头"))
    down_kw = any(k in txt for k in ("低头", "垂眸", "俯身", "看脚", "下阶"))

    score = 0.0
    if up_kw:
        score += 1.5
    if down_kw:
        score -= 1.5

    if eye_ear_dy is not None:
        if eye_ear_dy <= -0.020:
            score += 1.2
        elif eye_ear_dy <= -0.014:
            score += 0.5
        elif eye_ear_dy >= 0.002:
            score -= 1.3
        elif eye_ear_dy >= -0.005:
            score -= 0.5

    if sc in ("FULL_BODY", "THREE_QUARTER") and leg_to_torso > 0:
        if leg_to_torso >= 1.55:
            score += 1.0
        elif leg_to_torso <= 1.10:
            score -= 1.0
    elif sc == "SEATED_FULL":
        if leg_to_torso >= 1.50:
            score += 0.8
        elif 0 < leg_to_torso <= 1.05:
            score -= 0.8

    if top_y >= 0.30 and bot_y >= 0.88 and area <= 0.28:
        score += 0.7
    if top_y <= 0.14 and bot_y <= 0.80 and sc in ("FULL_BODY", "SEATED_FULL"):
        score -= 0.6

    if score >= 1.2:
        return "low_angle_up"
    if score <= -1.0:
        return "high_angle_down"
    return "eye_level"


def _ensure_lighting_rules_cover_envs(
    pack_dir: Path,
    envs: list[dict[str, Any]],
) -> None:
    """确保光影规则文件（规则/光影规则.json 或 cards/lighting_rules.json）覆盖全部空镜使用的 lighting_tag。"""
    p = _pack_paths(pack_dir)
    lr_path = p["lighting_file"]
    if not lr_path.is_file():
        return
    try:
        light_rules = json.loads(lr_path.read_text(encoding="utf-8"))
    except Exception:
        return
    if not isinstance(light_rules, list):
        return
    seen_tags = {str(r.get("lighting_tag") or "").strip() for r in light_rules if isinstance(r, dict)}
    missing_tags = sorted(
        {str(e.get("lighting_tag") or "").strip() for e in envs if str(e.get("lighting_tag") or "").strip()} - seen_tags
    )
    if not missing_tags:
        return
    light_presets = {r["lighting_tag"]: r for r in v4_common.LIGHTING_RULES_V31}
    for lt in missing_tags:
        base = light_presets.get(lt, {})
        base_title = str(base.get("title") or f"自然环境光影 ({lt})").replace("(", "（").replace(")", "）").strip()
        light_rules.append({
            "seq": len(light_rules) + 1,
            "id": "",
            "asset_uid": "",
            "title": base_title,
            "prompt_only": True,
            "lighting_tag": lt,
            "color_temp": str(base.get("color_temp") or ("5000K" if lt == "indoor_window" else "5500K")),
            "light_direction": str(base.get("light_direction") or "自然环境漫射光"),
            "exposure_rule": str(base.get("exposure_rule") or "高光不过曝、暗部纹理通透"),
            "color_rule": str(base.get("color_rule") or "准确白平衡还原商品固有色"),
        })
    light_rules.sort(key=lambda r: str(r.get("lighting_tag") or ""))
    for idx_l, lr in enumerate(light_rules, 1):
        lt = str(lr.get("lighting_tag") or "overcast_day")
        lid = f"LIGHT-DYN-{lt.upper()}-{idx_l:03d}"
        lr["seq"] = idx_l
        lr["id"] = lid
        lr["asset_uid"] = f"lighting:{lid}"
    v4_common.save_json_atomic(lr_path, light_rules)


def _write_bytes_atomic(path: Path, data: bytes) -> None:
    """高并发原子写入二进制文件，防止中断损坏缓存图。"""
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f"{path.name}.tmp.{os.getpid()}.{threading.get_ident()}")
    try:
        tmp.write_bytes(data)
        os.replace(tmp, path)
    finally:
        if tmp.exists():
            try:
                tmp.unlink()
            except OSError:
                pass


def _check_http_health(url: str, timeout: float = 2.0) -> bool:
    """快速探活 HTTP 服务是否可达（支持逗号分隔多地址，任一可达即 True）。"""
    for item in str(url or "").split(","):
        base = item.strip().rstrip("/")
        if not base:
            continue
        for target in (f"{base}/health", base):
            try:
                with urllib.request.urlopen(urllib.request.Request(target, method="GET"), timeout=timeout) as resp:
                    if 200 <= resp.status < 500:
                        return True
            except Exception:
                continue
    return False


def _probe_h3_engine(url: str, timeout: float = 2.0) -> str:
    """读取远端 /health 引擎标识（如 fast_vision_pro6000，支持逗号分隔多地址）。"""
    for item in str(url or "").split(","):
        base = item.strip().rstrip("/")
        if not base:
            continue
        try:
            with urllib.request.urlopen(urllib.request.Request(f"{base}/health", method="GET"), timeout=timeout) as resp:
                if 200 <= resp.status < 300:
                    obj = json.loads(resp.read().decode("utf-8"))
                    if isinstance(obj, dict):
                        eng = str(obj.get("engine") or "").strip()
                        if eng:
                            return eng
        except Exception:
            pass
    return ""


def _discover_fast_vision_urls(primary_url: str, timeout: float = 0.6) -> list[str]:
    """解析逗号分隔 fast_vision 地址；若仅传入本地单端口（如 :6006），并发探测 +1..+15 扩展端口，自动收编 2/4/8/16 卡全实例。"""
    urls = [u.strip().rstrip("/") for u in str(primary_url or "").split(",") if u.strip()]
    if len(urls) == 1:
        parsed = urllib.parse.urlparse(urls[0])
        host = (parsed.hostname or "").strip().lower()
        if parsed.scheme in ("http", "https") and host in ("127.0.0.1", "localhost", "::1") and parsed.port:
            base_port = int(parsed.port)
            cand_urls = [
                f"{parsed.scheme}://{parsed.hostname}:{base_port + offset}"
                for offset in range(1, 16)
            ]
            with ThreadPoolExecutor(max_workers=8) as ex:
                probes = list(ex.map(lambda cu: _probe_h3_engine(cu, timeout=timeout) == "fast_vision_pro6000", cand_urls))
            for cand_url, ok in zip(cand_urls, probes):
                if ok and cand_url not in urls:
                    urls.append(cand_url)
    return urls


def _is_unrecoverable_job_error(err_msg: str | None) -> bool:
    """判断错误是否属于不可恢复废片（406/散景糊底/门禁耗尽），避免低并发末尾拖尾重试。"""
    txt = str(err_msg or "")
    return any(
        tok in txt
        for tok in (
            "UNRECOVERABLE_ASSET",
            "HTTP 406",
            "HTTP Error 406",
            "gate failed after",
            "env_pure_bokeh_smear",
            "env_blurry_blank",
            "precheck_pure_bokeh_bg",
            "precheck_collage_grid",
            "image file is truncated",
            "cannot identify image file",
        )
    )


def _run_concurrent_jobs_with_retry(
    label: str,
    jobs: list[dict[str, Any]],
    worker_fn: Any,
    concurrency: int,
    failed_log_path: Path,
    dry_run: bool = False,
    task_logger: AsyncTaskLogger | None = None,
) -> list[dict[str, Any]]:
    """
    带实时进度日志与单张失败兜底低并发重试的并发执行器（不让单张瞬断拖垮整批任务）。
    """
    if not jobs:
        return []
    total = len(jobs)
    workers = 1 if dry_run else max(1, min(concurrency, total))
    t0 = time.monotonic()
    last_log_t = t0
    last_async_t = 0.0
    done = 0
    cached_cnt = 0
    gpu_cnt = 0
    failed_indices: list[int] = []
    failed_errors: dict[int, str] = {}
    results: list[dict[str, Any] | None] = [None] * total
    gpu_latencies: list[float] = []
    min_sec: float | None = None
    min_item: str = ""
    max_sec: float | None = None
    max_item: str = ""
    lock = threading.Lock()

    if task_logger is not None:
        task_logger.update_job(
            stage=label,
            status="RUNNING",
            doneCount=0,
            totalCount=total,
            cachedCount=0,
            gpuCount=0,
            failedCount=0,
            concurrency=workers,
            ratePerMin=0.0,
            etaSec=0,
        )
        task_logger.log("INFO", label, f"[{label}] 开始并发执行 {total} 项任务 (workers={workers})")

    def _latency_snapshot() -> dict[str, Any]:
        if not gpu_latencies:
            return {"count": 0, "minSec": None, "maxSec": None, "avgSec": None, "p95Sec": None, "minItem": "", "maxItem": ""}
        s_vals = sorted(gpu_latencies)
        p95_idx = min(len(s_vals) - 1, int((len(s_vals) - 1) * 0.95))
        return {
            "count": len(s_vals),
            "minSec": round(float(min_sec or s_vals[0]), 3),
            "maxSec": round(float(max_sec or s_vals[-1]), 3),
            "avgSec": round(float(sum(s_vals) / len(s_vals)), 3),
            "p95Sec": round(float(s_vals[p95_idx]), 3),
            "minItem": min_item,
            "maxItem": max_item,
        }

    def _log_progress(force: bool = False) -> None:
        nonlocal last_log_t, last_async_t
        now = time.monotonic()
        elapsed_min = max(1e-6, (now - t0) / 60.0)
        rate = done / elapsed_min
        remaining = max(0, total - done)
        eta_sec = int(round((remaining / rate) * 60.0)) if rate > 0.05 and remaining > 0 else 0
        lat_snap = _latency_snapshot()
        if task_logger is not None and (force or (now - last_async_t >= 2.0) or done == total):
            last_async_t = now
            task_logger.update_job(
                stage=label,
                status="RUNNING",
                doneCount=done,
                totalCount=total,
                cachedCount=cached_cnt,
                gpuCount=gpu_cnt,
                failedCount=len(failed_indices),
                concurrency=workers,
                ratePerMin=round(rate, 2),
                etaSec=eta_sec,
                detail={"latency": lat_snap},
            )
        if not force and (done % 10 != 0) and (now - last_log_t < 15.0):
            return
        last_log_t = now
        lat_suffix = (
            f" min={lat_snap['minSec']:.2f}s max={lat_snap['maxSec']:.2f}s avg={lat_snap['avgSec']:.2f}s"
            if lat_snap["count"] > 0
            else ""
        )
        msg = (
            f"[{label}] done={done}/{total} cached={cached_cnt} gpu={gpu_cnt} "
            f"failed={len(failed_indices)} rate={rate:.1f} img/min{lat_suffix}"
        )
        print(msg, file=sys.stderr, flush=True)
        if task_logger is not None:
            task_logger.log("INFO", label, msg)

    def _run_indexed(idx: int) -> tuple[int, dict[str, Any] | None, str | None, float]:
        t_item0 = time.monotonic()
        try:
            meta = worker_fn(jobs[idx])
            return idx, meta, None, (time.monotonic() - t_item0)
        except Exception as exc:
            return idx, None, f"{type(exc).__name__}: {exc}", (time.monotonic() - t_item0)

    def _record_failure(idx: int, err_msg: str, phase: str) -> None:
        job = jobs[idx]
        rec = {
            "ts": _utc_now_iso(),
            "stage": label,
            "phase": phase,
            "file_stem": job.get("file_stem"),
            "source_image_path": str((job.get("im") or {}).get("path") or ""),
            "error": err_msg,
        }
        failed_log_path.parent.mkdir(parents=True, exist_ok=True)
        with lock:
            with failed_log_path.open("a", encoding="utf-8") as fh:
                fh.write(json.dumps(rec, ensure_ascii=False) + "\n")

    with ThreadPoolExecutor(max_workers=workers) as ex:
        futs = [ex.submit(_run_indexed, i) for i in range(total)]
        for fut in as_completed(futs):
            idx, meta, err_msg, item_elapsed = fut.result()
            item_stem = str(jobs[idx].get("file_stem") or idx)
            eng = str((meta or {}).get("engine") or "")
            is_cached_hit = bool(meta is not None and "cached" in eng)
            with lock:
                done += 1
                if meta is not None:
                    results[idx] = meta
                    if is_cached_hit:
                        cached_cnt += 1
                    else:
                        if any(k in eng for k in ("5090", "gpt-image", "comfly", "bridge", "qwen", "musa", "fast_vision")):
                            gpu_cnt += 1
                        if item_elapsed > 0.0:
                            gpu_latencies.append(item_elapsed)
                            if min_sec is None or item_elapsed < min_sec:
                                min_sec = item_elapsed
                                min_item = item_stem
                            if max_sec is None or item_elapsed > max_sec:
                                max_sec = item_elapsed
                                max_item = item_stem
                else:
                    failed_indices.append(idx)
                    failed_errors[idx] = str(err_msg or "")
                _log_progress()
            if task_logger is not None:
                task_logger.record_tick(
                    stage=label,
                    item_id=item_stem,
                    status=("cached" if is_cached_hit else ("ok" if meta is not None else "failed")),
                    elapsed_sec=item_elapsed,
                    engine=eng,
                    stage_total=total,
                    is_cached=is_cached_hit,
                )
            if err_msg is not None:
                _record_failure(idx, err_msg, "primary")

    with lock:
        _log_progress(force=True)

    # 区分「可重试瞬断错误」与「406/纯散景不可恢复废片」，废片绝不进末尾低并发拖尾重试
    if failed_indices and not dry_run:
        retryable_indices = [i for i in failed_indices if not _is_unrecoverable_job_error(failed_errors.get(i))]
        unrecoverable_indices = [i for i in failed_indices if _is_unrecoverable_job_error(failed_errors.get(i))]
        retry_still_failed: list[str] = [
            f"{jobs[i].get('file_stem')}: {failed_errors.get(i, 'unrecoverable')}"
            for i in unrecoverable_indices
        ]
        retry_ok = 0
        if retryable_indices:
            retry_workers = max(1, min(4, workers, len(retryable_indices)))
            retry_start_msg = (
                f"[{label}] 对 {len(retryable_indices)} 张可重试失败任务启动低并发 (workers={retry_workers}) 兜底重试"
                + (f"（已快跳过 {len(unrecoverable_indices)} 张不可恢复废片）..." if unrecoverable_indices else "...")
            )
            print(retry_start_msg, file=sys.stderr, flush=True)
            if task_logger is not None:
                task_logger.log("WARN", f"{label}_retry", retry_start_msg)
            with ThreadPoolExecutor(max_workers=retry_workers) as ex:
                futs = [ex.submit(_run_indexed, i) for i in retryable_indices]
                for fut in as_completed(futs):
                    idx, meta, err_msg, item_elapsed = fut.result()
                    item_stem = str(jobs[idx].get("file_stem") or idx)
                    if meta is not None:
                        results[idx] = meta
                        retry_ok += 1
                        eng = str(meta.get("engine") or "")
                        with lock:
                            gpu_cnt += 1
                            if item_elapsed > 0.0:
                                gpu_latencies.append(item_elapsed)
                                if min_sec is None or item_elapsed < min_sec:
                                    min_sec = item_elapsed
                                    min_item = item_stem
                                if max_sec is None or item_elapsed > max_sec:
                                    max_sec = item_elapsed
                                    max_item = item_stem
                        if task_logger is not None:
                            task_logger.record_tick(
                                stage=label,
                                item_id=item_stem,
                                status="ok",
                                elapsed_sec=item_elapsed,
                                engine=eng,
                                stage_total=total,
                                is_cached=False,
                            )
                    else:
                        _record_failure(idx, str(err_msg or "unknown"), "retry")
                        retry_still_failed.append(f"{jobs[idx].get('file_stem')}: {err_msg}")
            retry_end_msg = f"[{label}] 重试结束: 挽回={retry_ok}/{len(retryable_indices)} 仍失败={len(retry_still_failed)}"
            print(retry_end_msg, file=sys.stderr, flush=True)
        else:
            retry_end_msg = f"[{label}] {len(unrecoverable_indices)} 张不可恢复废片已快速跳过，无需启动低并发重试"
            print(retry_end_msg, file=sys.stderr, flush=True)
        if task_logger is not None:
            task_logger.update_job(
                doneCount=done - len(retry_still_failed),
                failedCount=len(retry_still_failed),
                gpuCount=gpu_cnt,
                detail={"latency": _latency_snapshot()},
            )
            task_logger.log("INFO" if not retry_still_failed else "WARN", f"{label}_retry", retry_end_msg)
        if retry_still_failed:
            print(f"[{label}] 仍失败样本(前5): {retry_still_failed[:5]}", file=sys.stderr, flush=True)
            if task_logger is not None:
                task_logger.log("ERROR", f"{label}_retry", f"[{label}] 仍失败样本(前5): {retry_still_failed[:5]}")
    elif failed_indices:
        raise RuntimeError(f"[{label}] dry-run 失败 {len(failed_indices)} 项")

    return [r for r in results if r is not None]


def _is_valid_3_4_image(fp: Path, min_side: int = 600, allow_wide_portrait: bool = False) -> tuple[bool, int, int]:
    try:
        with Image.open(fp) as im:
            w, h = im.size
        ratio = w / max(h, 1)
        if allow_wide_portrait:
            if min(w, h) >= min(min_side, 380) and 0.42 <= ratio <= 1.15:
                return True, w, h
        elif h > w and min(w, h) >= min_side and 0.60 <= ratio <= 0.86:
            return True, w, h
    except Exception:
        pass
    return False, 0, 0


def _compute_sharpness(img: Image.Image) -> float:
    gray = img.convert("L")
    w, h = gray.size
    scale = 480.0 / max(w, h, 1)
    if scale < 1.0:
        gray = gray.resize((max(32, int(w * scale)), max(32, int(h * scale))), PIL_BILINEAR)

    def _lap(g: Image.Image) -> float:
        arr = np.asarray(g, dtype=np.float32)
        if arr.shape[0] < 4 or arr.shape[1] < 4:
            return 0.0
        lap = -4.0 * arr[1:-1, 1:-1] + arr[:-2, 1:-1] + arr[2:, 1:-1] + arr[1:-1, :-2] + arr[1:-1, 2:]
        return float(np.var(lap))

    full_s = _lap(gray)
    rw, rh = gray.size
    center = gray.crop((int(rw * 0.22), int(rh * 0.22), int(rw * 0.78), int(rh * 0.78)))
    return max(full_s, _lap(center) * 0.92)


def _rgb_to_hex(rgb: tuple[float, float, float] | np.ndarray) -> str:
    r = max(0, min(255, int(round(float(rgb[0])))))
    g = max(0, min(255, int(round(float(rgb[1])))))
    b = max(0, min(255, int(round(float(rgb[2])))))
    return f"#{r:02X}{g:02X}{b:02X}"


def _try_run_vision_probe(
    image_paths: list[Path],
    batch_size: int = 48,
    max_workers: int = 6,
) -> dict[str, dict[str, Any]]:
    """可选调用本地 Apple Vision 探针（多核并发批处理）；非 macOS 或未安装 swiftc 时安全返回空字典。"""
    if not image_paths:
        return {}
    bin_path: Path | None = None
    if VISION_BIN.is_file():
        try:
            probe = subprocess.run([str(VISION_BIN)], input="", capture_output=True)
            if probe.returncode in (0, 1, 2):
                bin_path = VISION_BIN
        except OSError:
            bin_path = None
    elif sys.platform == "darwin" and VISION_SRC.is_file() and shutil.which("swiftc"):
        try:
            subprocess.check_call(["swiftc", "-O", str(VISION_SRC), "-o", str(VISION_BIN)])
            subprocess.run(["chmod", "+x", str(VISION_BIN)], check=False)
            bin_path = VISION_BIN
        except Exception:
            bin_path = None
    if bin_path is None:
        return {}

    chunks = [image_paths[i : i + batch_size] for i in range(0, len(image_paths), batch_size)]

    def _run_chunk(chunk_paths: list[Path]) -> list[dict[str, Any]]:
        chunk = [str(p) for p in chunk_paths]
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as tf:
            json.dump(chunk, tf, ensure_ascii=False)
            tf_path = tf.name
        try:
            raw = subprocess.check_output([str(bin_path), tf_path], text=True)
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
        with ThreadPoolExecutor(max_workers=eff_workers) as ex:
            results = list(ex.map(_run_chunk, chunks))
    for items in results:
        for item in items:
            if isinstance(item, dict) and item.get("path"):
                out[item["path"]] = item
    return out


# ============================================================================
# 2. 动态动作与静物构图线稿 (解除 52/64/76 写死)
# ============================================================================

_STYLE_REF_VEC_LOCK = threading.Lock()


_STYLE_REF_VEC_CACHE: np.ndarray | None = None


def _normalized_gray_vec(img: Image.Image) -> np.ndarray | None:
    arr = np.asarray(img.convert("L").resize((48, 64), PIL_BILINEAR), dtype=np.float32).ravel()
    arr = arr - float(arr.mean())
    norm = float(np.linalg.norm(arr))
    if norm < 1e-6:
        return None
    return arr / norm


def _get_style_ref_vec() -> np.ndarray | None:
    global _STYLE_REF_VEC_CACHE
    if _STYLE_REF_VEC_CACHE is not None:
        return _STYLE_REF_VEC_CACHE
    if not STYLE_REF_PATH.is_file():
        return None
    with _STYLE_REF_VEC_LOCK:
        if _STYLE_REF_VEC_CACHE is not None:
            return _STYLE_REF_VEC_CACHE
        with Image.open(STYLE_REF_PATH) as ref_im:
            _STYLE_REF_VEC_CACHE = _normalized_gray_vec(ref_im)
        return _STYLE_REF_VEC_CACHE


def _is_style_ref_leak(raw_bytes: bytes, threshold: float = 0.55) -> tuple[bool, float]:
    """检测生成或缓存线稿是否照抄了 pose_mannequin_style_ref.jpg 的姿势（归一化灰度相关系数）。"""
    ref_vec = _get_style_ref_vec()
    if ref_vec is None:
        return False, 0.0
    try:
        with Image.open(io.BytesIO(raw_bytes)) as cand_im:
            cand_vec = _normalized_gray_vec(cand_im)
    except Exception:
        return False, 0.0
    if cand_vec is None:
        return False, 0.0
    corr = float(np.dot(cand_vec, ref_vec))
    return corr >= threshold, corr


def _build_dual_edit_pool(
    h3_url: str,
    co_edit_url: str,
    h3_concurrency: int,
    co_concurrency: int,
    dry_run: bool,
) -> v4_common.DualEditPool:
    """按在线探测状态构造 5090/PRO6000 多实例 + Comfly 双引擎调度池。"""
    if dry_run:
        return v4_common.DualEditPool(h3_url="", co_url="", h3_max_inflight=h3_concurrency, co_max_inflight=co_concurrency)
    discovered_h3 = _discover_fast_vision_urls(h3_url)
    online_h3 = [u for u in discovered_h3 if _check_http_health(u, timeout=3.0)]
    co_online = bool(co_edit_url) and _check_http_health(co_edit_url, timeout=3.0)
    eff_h3 = ",".join(online_h3) if online_h3 else (",".join(discovered_h3) if (not co_online and discovered_h3) else "")
    eff_co = co_edit_url if (co_online or (not online_h3 and co_edit_url)) else ""
    co_is_fv = bool(eff_co) and (_probe_h3_engine(eff_co, timeout=1.5) == "fast_vision_pro6000")
    return v4_common.DualEditPool(
        h3_url=eff_h3,
        co_url=eff_co,
        h3_max_inflight=h3_concurrency,
        co_max_inflight=co_concurrency,
        co_is_fast_vision=co_is_fv,
    )


def _prune_distill_cache_images(cache_dir: Path) -> dict[str, Any]:
    """清理 .distill_cache 中已落盘的重复中间大图，完整保留全部 .json/.jsonl 元数据与扫描缓存。"""
    if not cache_dir.is_dir():
        return {"removed_files": 0, "freed_bytes": 0, "freed_mb": 0.0}
    removed_files = 0
    freed_bytes = 0
    cache_prefixes = ("v40_env_", "v41_pose_", "v40_pose_")
    for cp in cache_dir.iterdir():
        if not cp.is_file():
            continue
        if cp.suffix.lower() not in IMAGE_EXTS:
            continue
        if not any(cp.name.startswith(pf) for pf in cache_prefixes):
            continue
        try:
            sz = cp.stat().st_size
            cp.unlink(missing_ok=True)
            removed_files += 1
            freed_bytes += sz
        except Exception:
            continue
    return {
        "removed_files": removed_files,
        "freed_bytes": freed_bytes,
        "freed_mb": round(freed_bytes / (1024 * 1024), 2),
    }


def _purge_matching_cache_pngs(cache_dir: Path, bad_png_paths: list[Path], prefixes: tuple[str, ...]) -> int:
    """按字节大小 + SHA1 精确清除与坏产物字节完全一致的 .distill_cache 缓存文件，便于安全增量重洗。"""
    if not cache_dir.is_dir() or not bad_png_paths:
        return 0
    bad_sigs: set[tuple[int, str]] = set()
    for bp in bad_png_paths:
        if bp.is_file():
            raw = bp.read_bytes()
            bad_sigs.add((len(raw), hashlib.sha1(raw).hexdigest()))
    if not bad_sigs:
        return 0
    removed = 0
    for cp in cache_dir.iterdir():
        if not cp.is_file() or cp.suffix.lower() not in IMAGE_EXTS:
            continue
        if not any(cp.name.startswith(pf) for pf in prefixes):
            continue
        try:
            st_size = cp.stat().st_size
            if all(s != st_size for s, _ in bad_sigs):
                continue
            csig = (st_size, hashlib.sha1(cp.read_bytes()).hexdigest())
            if csig in bad_sigs:
                cp.unlink(missing_ok=True)
                removed += 1
        except Exception:
            continue
    return removed


def compute_laplacian_sharpness(img: Image.Image) -> float:
    """计算全局与中心55%区域有效锐度，避免浅景深大片虚化背景误杀清晰主体。"""
    rgb = img.convert("L")
    w, h = rgb.size
    scale = 480.0 / max(w, h, 1)
    if scale < 1.0:
        rgb = rgb.resize((max(32, int(w * scale)), max(32, int(h * scale))), PIL_BILINEAR)

    def _lap(gray: Image.Image) -> float:
        arr = np.asarray(gray, dtype=np.float32)
        if arr.shape[0] < 4 or arr.shape[1] < 4:
            return 0.0
        lap = -4.0 * arr[1:-1, 1:-1] + arr[:-2, 1:-1] + arr[2:, 1:-1] + arr[1:-1, :-2] + arr[1:-1, 2:]
        return float(np.var(lap))

    full_sharp = _lap(rgb)
    rw, rh = rgb.size
    center = rgb.crop((int(rw * 0.22), int(rh * 0.22), int(rw * 0.78), int(rh * 0.78)))
    center_sharp = _lap(center)
    return max(full_sharp, center_sharp * 0.92)


def detect_grid_collage(img: Image.Image) -> bool:
    """检测中线附近是否存在连续高白分隔拼图边框条。"""
    gray = np.asarray(img.convert("L").resize((240, 320)), dtype=np.float32)
    h, w = gray.shape
    mid_row = gray[h // 2 - 2 : h // 2 + 3, :]
    mid_col = gray[:, w // 2 - 2 : w // 2 + 3]
    row_white = float(np.mean(mid_row > 246))
    col_white = float(np.mean(mid_col > 246))
    return row_white > 0.92 or col_white > 0.92


def run_vision_batch(image_paths: list[Path], batch_size: int = 32, accurate: bool = False) -> dict[str, dict[str, Any]]:
    vision_bin = _ensure_vision_binary()
    out: dict[str, dict[str, Any]] = {}
    for i in range(0, len(image_paths), batch_size):
        chunk = [str(p) for p in image_paths[i : i + batch_size]]
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as tf:
            json.dump(chunk, tf, ensure_ascii=False)
            tf_path = tf.name
        try:
            cmd = [str(vision_bin)]
            if accurate:
                cmd.append("--accurate")
            cmd.append(tf_path)
            raw = subprocess.check_output(cmd, text=True)
            for item in json.loads(raw):
                out[item["path"]] = item
        finally:
            try:
                os.unlink(tf_path)
            except OSError:
                pass
    return out


def resolve_minimax_urls(explicit_url: str | None) -> list[str]:
    """探测可用的自建 MiniMax-H3-Image HTTP 实例列表（支持逗号分隔多卡 URL）。"""
    candidates: list[str] = []
    if explicit_url and explicit_url.strip():
        candidates.extend([u.strip().rstrip("/") for u in explicit_url.split(",") if u.strip()])
    else:
        candidates.append(DEFAULT_LOCAL_MINIMAX_URL)
        env_url = os.environ.get("MINIMAX_H3_BASE_URL", "").strip()
        if env_url:
            candidates.extend([u.strip().rstrip("/") for u in env_url.split(",") if u.strip()])
        for env_p in (Path.home() / ".gemini" / "config" / "ai-media.env", SKILL_ROOT / "config" / "ai-media.env"):
            kv = mvt.parse_env_file(env_p)
            if kv.get("MINIMAX_H3_BASE_URL", "").strip():
                candidates.extend([u.strip().rstrip("/") for u in kv["MINIMAX_H3_BASE_URL"].split(",") if u.strip()])

    seen: set[str] = set()
    alive: list[str] = []
    for base in candidates:
        if not base or base in seen:
            continue
        seen.add(base)
        try:
            with urllib.request.urlopen(f"{base}/health", timeout=4) as r:
                data = json.loads(r.read().decode("utf-8"))
                if data.get("status") == "ok":
                    alive.append(base)
        except Exception:
            continue
    return alive


def resolve_minimax_url(explicit_url: str | None) -> str | None:
    """兼容单 URL 返回入口。"""
    urls = resolve_minimax_urls(explicit_url)
    return urls[0] if urls else None


def post_multipart_bytes(
    url: str,
    fields: dict[str, str],
    files: list[tuple[str, Path]],
    timeout: int = 240,
    headers: dict[str, str] | None = None,
) -> bytes:
    boundary = uuid.uuid4().hex
    parts: list[bytes] = []
    for k, v in fields.items():
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode("utf-8"))
    for field_name, fp in files:
        data = fp.read_bytes()
        ext = fp.suffix.lower()
        if ext == ".png":
            ctype = "image/png"
        elif ext in (".jpg", ".jpeg"):
            ctype = "image/jpeg"
        elif ext == ".zip":
            ctype = "application/zip"
        else:
            ctype = mimetypes.guess_type(fp.name)[0] or "application/octet-stream"
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="{field_name}"; filename="{fp.name}"\r\nContent-Type: {ctype}\r\n\r\n'.encode("utf-8")
            + data
            + b"\r\n"
        )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    body = b"".join(parts)
    req_headers = {"Content-Type": f"multipart/form-data; boundary={boundary}"}
    if headers:
        req_headers.update(headers)
    req = urllib.request.Request(url, data=body, headers=req_headers)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.read()


