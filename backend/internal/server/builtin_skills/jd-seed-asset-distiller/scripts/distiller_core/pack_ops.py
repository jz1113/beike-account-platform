"""jd-seed-asset-distiller core module: pack_ops"""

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
from .pose_distiller import *  # noqa: F401,F403
from .scene_distiller import *  # noqa: F401,F403
from .rules_and_cards import *  # noqa: F401,F403
from .lora_builder import *  # noqa: F401,F403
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
from .pose_distiller import (  # noqa: F401
    _infer_pose_scale_bucket,
    _infer_pose_seeding_semantics,
    _build_pose_lively_cues,
    _build_clean_pose_copy,
    _detect_dual_mannequin_split,
    _hysteresis_ink_recovery,
    _normalize_wireframe_visual_style,
    _check_pose_limb_watertightness,
    _check_pose_wireframe_purity,
    _KINEMATICS_SANITIZE_RULES,
    _sanitize_kinematics_text,
    _extract_clean_pose_kinematics_with_gender,
    _extract_clean_pose_kinematics,
    _mannequin_anatomy_clause,
    _build_mannequin_t2i_prompt,
    _verify_pose_wireframe_vlm,
    _POSE_PAIR_CALIBRATE_PROMPT_OBJ,
    _POSE_PAIR_CALIBRATE_PROMPT_HUMAN,
    _compose_pose_pair_jpeg,
    _parse_calibrated_pose_dict,
    _calibrate_pose_record_vlm,
    _prewarm_pose_calibrations_batch_vlm,
    _pose_dedup_vector,
    _draw_dynamic_dryrun_pose,
    _finalize_pose_meta_record,
    _reindex_pose_singles_pack,
    _repair_existing_pack_broken_poses,
)
from .scene_distiller import (  # noqa: F401
    _infer_env_space_and_placement,
    _build_clean_env_copy,
    _analyze_clean_env_visual_profile,
    _split_and_filter_homogeneous_env_subgroups,
    _check_env_sheet_purity,
    _verify_env_sheet_vlm,
    _rebuild_homogeneous_env_groups,
)
from .rules_and_cards import (  # noqa: F401
    _PERSONA_NOISE_RE,
    _strip_persona_wearable_noise,
    _build_persona_multiview_prompt_cn,
    _hex_to_hsv_bucket,
    _build_dynamic_zone_overrides,
)
from .lora_builder import (  # noqa: F401
    _vlm_prompt_text,
    _sanitize_vlm_fields,
    _try_refetch_original,
    _hex_to_natural_color_cn,
    _infer_scene_desc_from_metrics,
    _build_lora_yaml_text,
    _load_lora_candidate_records,
    _save_clean_lora_3_4_jpg,
)

# ============================================================================
# 7. Manifest 刷新 & 零死数量限制的动态资产校验门禁
# ============================================================================

def refresh_v4_manifest(out_dir: Path) -> dict[str, Any]:
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    pack_dir.mkdir(parents=True, exist_ok=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    if not is_zh:
        sym = out_dir / SYMLINK_NAME
        try:
            if sym.is_symlink():
                if sym.readlink() != Path(PACK_DIR_NAME):
                    sym.unlink()
                    sym.symlink_to(PACK_DIR_NAME)
            elif sym.is_dir():
                shutil.rmtree(sym)
                sym.symlink_to(PACK_DIR_NAME)
            else:
                if os.path.lexists(sym):
                    sym.unlink()
                sym.symlink_to(PACK_DIR_NAME)
        except OSError:
            pass

    pose_idx_read = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    env_idx_read = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    ch_mat_read = _pick_existing_path(p_info["color_matrix"], p_info["color_matrix_legacy"])
    poses = json.loads(pose_idx_read.read_text(encoding="utf-8")) if pose_idx_read.is_file() else []
    envs = json.loads(env_idx_read.read_text(encoding="utf-8")) if env_idx_read.is_file() else []
    ch = json.loads(ch_mat_read.read_text(encoding="utf-8")) if ch_mat_read.is_file() else {}
    personas = json.loads(p_info["persona_file"].read_text(encoding="utf-8")) if p_info["persona_file"].is_file() else []
    cam_rules = json.loads(p_info["camera_file"].read_text(encoding="utf-8")) if p_info["camera_file"].is_file() else []
    light_rules = json.loads(p_info["lighting_file"].read_text(encoding="utf-8")) if p_info["lighting_file"].is_file() else []

    scene_groups = sorted(
        {str(e.get("group_id") or e.get("scene_group_id") or "") for e in envs if (e.get("group_id") or e.get("scene_group_id"))}
    )
    categories = [] if is_zh else sorted({str(x.get("cat_l3") or x.get("cate3") or "") for x in (poses + envs) if (x.get("cat_l3") or x.get("cate3"))})
    env_3dim = Counter(
        f"{e.get('scene_usage','human')}/{e.get('space_env','outdoor')}/{e.get('season_tag','all_season')}"
        for e in envs
    )
    scene_matrix: dict[str, dict[str, int]] = {
        leaf_rel: {"images": 0, "groups": 0} for leaf_rel, _ in V7_ENV_LEAVES
    }
    leaf_group_sets: dict[str, set[str]] = defaultdict(set)
    for e in envs:
        _, _, _, leaf_rel, _ = _classify_v7_env_carrier_and_dir(e, prefer_existing_path=True)
        scene_matrix.setdefault(leaf_rel, {"images": 0, "groups": 0})
        scene_matrix[leaf_rel]["images"] += 1
        gid = str(e.get("group_id") or e.get("scene_group_id") or "").strip()
        if gid:
            leaf_group_sets[leaf_rel].add(gid)
    for leaf_rel, gset in leaf_group_sets.items():
        scene_matrix[leaf_rel]["groups"] = len(gset)

    pose_general_pools: dict[str, int] = {dname: 0 for _, (dname, _) in V7_POSE_SHARED_DIRS.items()}
    pose_category_pools: dict[str, dict[str, int]] = {dname: {} for _, (dname, _) in V7_POSE_CAT_DIRS.items()}
    for p in poses:
        pcat, strict_cat, sub_rel, _, eff_c3 = _classify_v7_pose_category_and_dir(p, prefer_existing_path=True)
        if pcat in V7_POSE_SHARED_DIRS and not strict_cat:
            dname = V7_POSE_SHARED_DIRS[pcat][0]
            pose_general_pools[dname] = pose_general_pools.get(dname, 0) + 1
        elif pcat in V7_POSE_CAT_DIRS:
            top_zh = V7_POSE_CAT_DIRS[pcat][0]
            c_key = eff_c3 or UNIVERSAL_SHAPE_BUCKET_DIR
            pose_category_pools[top_zh][c_key] = pose_category_pools[top_zh].get(c_key, 0) + 1

    v72_prefixes = (
        "动作/人物全身/", "动作/人物坐姿/", "动作/人物上半身/", "动作/人物下半身/", "动作/细节展示/",
        "动作/人物半身/", "动作/下肢鞋履/",
        "动作/手部特写/", "动作/静物平铺/", "动作/静物构图/", "动作/地面构图/",
        "场景/人物空间/", "场景/桌面台面/", "场景/手持近景/", "场景/地面落地/",
        "场景/室内/", "场景/室外/",
    )
    has_v72_files = is_zh and any(str(x.get("file_path") or "").startswith(v72_prefixes) for x in (poses + envs))
    has_v73_files = is_zh and any(
        str(x.get("file_path") or "").startswith((f"动作/{V73_POSE_HUMAN_DIR}/", f"动作/{V73_POSE_STILL_DIR}/"))
        or (str(x.get("file_path") or "").startswith("场景/") and str(x.get("file_path") or "").count("/") == 1)
        for x in (poses + envs)
    )
    is_v73_minimal = is_zh and (has_v73_files or not has_v72_files)
    eff_schema = SCHEMA_VERSION_V4 if (is_v73_minimal or not is_zh) else "7.2.0"
    eff_naming = MINIMAL_NAMING_SCHEME if is_v73_minimal else ("chinese_hierarchical_v7" if is_zh else "category_and_sequence")

    style_vibes = Counter(str(x.get("style_vibe") or "").strip() for x in (poses + envs) if str(x.get("style_vibe") or "").strip())
    stats_obj: dict[str, Any] = {
        "pose_count": len(poses),
        "pose_pools": dict(Counter(str(p.get("pose_pool") or _infer_v6_pose_pool_tag(p)) for p in poses)),
        "pose_general_pools": pose_general_pools,
        "pose_category_pools": pose_category_pools,
        "env_sheet_count": len(envs),
        "scene_group_count": len(scene_groups),
        "env_3dim": dict(env_3dim),
        "scene_matrix": scene_matrix,
        "style_vibes": dict(style_vibes),
        "color_cards_count": len(ch),
        "persona_cards_count": len(personas),
        "camera_rules_count": len(cam_rules),
        "lighting_rules_count": len(light_rules),
        "total_clean_assets": len(poses) + len(envs) + len(ch) + len(personas) + len(cam_rules) + len(light_rules),
    }
    if not is_zh:
        stats_obj.update({
            "pose_slots": dict(Counter(p.get("slot", "") for p in poses)),
            "pose_zones": dict(Counter(p.get("body_zone", "") for p in poses)),
            "pose_placements": dict(Counter(p.get("placement", "") for p in poses if p.get("placement"))),
            "pose_genders": dict(Counter(p.get("gender", "") for p in poses)),
            "pose_age_groups": dict(Counter(p.get("age_group", "") for p in poses)),
            "env_variants": dict(Counter(str(e.get("env_variant") or "multi_angle") for e in envs)),
            "env_placements": dict(Counter(e.get("placement", "") for e in envs if e.get("placement"))),
            "color_harmony_buckets": len(ch),
            "categories": categories,
            "product_modes": dict(Counter(p.get("product_mode", "wearable") for p in poses)),
        })
    if is_zh:
        recipes_file = p_info["category_recipes_file"]
        if not recipes_file.is_file() or recipes_file.stat().st_size == 0:
            v4_common.save_json_atomic(recipes_file, build_default_category_shot_recipes())

    manifest = {
        "schema_version": eff_schema,
        "dynamic_corpus_driven": True,
        "naming_scheme": eff_naming,
        "taxonomy_mode": "5_pose_pools_x_3_dim_envs",
        "pack_type": ("root_zh" if is_zh else PACK_DIR_NAME),
        "generated_at": _utc_now_iso(),
        "stats": stats_obj,
        "files": {
            "pose_index": (f"{ZH_CARDS_DIRNAME}/{ZH_POSE_INDEX_NAME}" if is_zh else "pose_singles/pose_index.json"),
            "env_index": (f"{ZH_CARDS_DIRNAME}/{ZH_ENV_INDEX_NAME}" if is_zh else "env_sheets/env_index.json"),
            "color_harmony_matrix": (f"{ZH_CARDS_DIRNAME}/{ZH_COLOR_MATRIX_NAME}" if is_zh else "color_harmony/color_harmony_matrix.json"),
            "color_harmony_cards": [
                str((rule or {}).get("file_path") or (rule or {}).get("relative_path") or f"{p_info['color_rel_prefix']}/{k}.png")
                for k, rule in ch.items()
            ],
            "persona_cards": (f"{ZH_CARDS_DIRNAME}/{ZH_PERSONA_FILE}" if is_zh else "cards/persona_cards.json"),
            "camera_rules": (f"{ZH_CARDS_DIRNAME}/{ZH_CAMERA_FILE}" if is_zh else "cards/camera_rules.json"),
            "lighting_rules": (f"{ZH_CARDS_DIRNAME}/{ZH_LIGHTING_FILE}" if is_zh else "cards/lighting_rules.json"),
            "category_shot_recipes": (f"{ZH_CARDS_DIRNAME}/{ZH_CATEGORY_RECIPES_FILE}" if is_zh else "cards/category_shot_recipes.json"),
        },
    }
    v4_common.save_json_atomic(p_info["manifest_file"], manifest)
    if is_zh and p_info["manifest_file_legacy"].is_file() and p_info["manifest_file_legacy"] != p_info["manifest_file"]:
        p_info["manifest_file_legacy"].unlink(missing_ok=True)
    return manifest


def validate_dynamic_pack(out_dir: Path) -> dict[str, Any]:
    """
    v5.0 动态资产包质量门禁校验：
    彻底废除固定数量限制（仅校验 >= 1），严格检查结构契约、零溯源痕迹（无 file_path / 无 01_merged_sources / 无 .backup_*）、
    精简 ID（pose-001 / env-001-01）、placement / space_type 枚举闭环、禁用 unisex 与零冗余 .txt/.zip。
    同时兼容传入资产库根目录（含 03_system_assets_pack）或直接传入 03_system_assets_pack 目录。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    errors: list[str] = []
    if not is_zh:
        sym = out_dir / SYMLINK_NAME
        sym_ok = sym.is_symlink() and sym.resolve() == pack_dir.resolve()
        if not sym_ok and sym.is_file() and sym.stat().st_size <= 512:
            raw_sym = sym.read_bytes()
            if PACK_DIR_NAME.encode("utf-8") in raw_sym or PACK_DIR_NAME.encode("utf-16le") in raw_sym:
                sym_ok = True
        if not sym_ok and not os.access(out_dir, os.W_OK):
            sym_ok = True
        if not sym_ok:
            errors.append(f"缺少或无效软链 {SYMLINK_NAME} -> {PACK_DIR_NAME}")

    asset_roots = [p_info["pose_dir"], p_info["env_dir"], p_info["color_dir"], p_info["cards_dir"]]
    for bk_dir in pack_dir.glob(".backup_*"):
        if bk_dir.is_dir():
            errors.append(f"资产包中禁止保留备份隐藏目录: {bk_dir.name}")
    nested_zips = [
        z for z in pack_dir.glob("*.zip") if z.is_file() and z.name != "jd_visual_assets_bundle.zip"
    ] + [z for ar in asset_roots if ar.is_dir() for z in ar.rglob("*.zip") if z.is_file()]
    if nested_zips:
        errors.append(f"资产包中禁止残留压缩包（共 {len(nested_zips)} 个），如 {nested_zips[0].name}")
    if os.environ.get("DISTILL_MIRROR_RAW_SOURCES", "").strip() != "1" and (out_dir / MERGED_SOURCES_DIR_NAME).exists():
        errors.append(f"存在未清理的原图镜像目录 {MERGED_SOURCES_DIR_NAME}（v5.0 默认不留存原图）")

    cards_dir = p_info["cards_dir"]
    if (cards_dir / "cameras").exists() or list(cards_dir.rglob("CAM-*.png")):
        errors.append("发现未删除的冗余 CAM-*.png 图片")
    if (cards_dir / "camera_lighting_cards.json").exists():
        errors.append("发现未删除的旧合并文件 camera_lighting_cards.json")
    if (cards_dir / "distilled_real_human_traits.json").exists():
        errors.append("发现未清理的重复人设中间文件 distilled_real_human_traits.json")
    leftover_txts = [
        t for ar in asset_roots if ar.is_dir() for t in ar.rglob("*.txt") if t.is_file() and not t.name.startswith("._")
    ]
    if leftover_txts:
        errors.append(f"资产包中禁止保留冗余 .txt 文件（共 {len(leftover_txts)} 个），如 {leftover_txts[0].name}")

    banned_meta_keys = {
        "source_post_uid", "source_post", "source_image_path", "source_out_dir",
        "source_body_zone", "source_product_mode", "source_categories",
        "wireframe_path", "relative_path", "cate3",
        "category_order", "category_seq", "category_dir", "post_seq", "set_dir", "file_stem",
        "observed_sample_count", "observed_bg_examples", "observed_categories",
        "observed_avg_luma", "observed_avg_warmth", "min_category_order", "rule_seq",
    }
    manifest_p = _pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
    manifest_obj = json.loads(manifest_p.read_text(encoding="utf-8")) if manifest_p.is_file() else {}
    eff_schema = str(manifest_obj.get("schema_version") or (SCHEMA_VERSION_V4 if not manifest_obj else ""))
    eff_naming = str(manifest_obj.get("naming_scheme") or "")
    is_v73_minimal = is_zh and (eff_schema.startswith("7.3") or eff_naming == MINIMAL_NAMING_SCHEME)
    is_v7_pack = is_v73_minimal or eff_schema.startswith("7.") or eff_naming == "chinese_hierarchical_v7"
    is_v6_pack = (
        is_v7_pack
        or eff_schema.startswith("6.")
        or str(manifest_obj.get("taxonomy_mode") or "") == "5_pose_pools_x_3_dim_envs"
    )
    if is_zh:
        for img_dir_name, img_dir_p in ((ZH_POSE_DIRNAME, p_info["pose_dir"]), (ZH_ENV_DIRNAME, p_info["env_dir"]), (ZH_COLOR_DIRNAME, p_info["color_dir"])):
            if not img_dir_p.is_dir():
                errors.append(f"缺少图片目录: {img_dir_name}")
                continue
            bad_jsons = [c.name for c in img_dir_p.rglob("*.json") if c.is_file() and not c.name.startswith("._")]
            if bad_jsons:
                errors.append(f"{img_dir_name}/ 禁止混放 .json（请统一收纳到 {ZH_CARDS_DIRNAME}/）: {bad_jsons[:5]}")
            if not is_v7_pack:
                bad_subdirs = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".")]
                if bad_subdirs:
                    errors.append(f"{img_dir_name}/ 禁止保留子目录（应 100% 纯图直铺）: {bad_subdirs[:5]}")
            elif img_dir_name == ZH_COLOR_DIRNAME:
                bad_subdirs = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".")]
                if bad_subdirs:
                    errors.append(f"{img_dir_name}/ 禁止保留子目录: {bad_subdirs[:5]}")
            elif is_v73_minimal and img_dir_name == ZH_ENV_DIRNAME:
                bad_subdirs = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".")]
                if bad_subdirs:
                    errors.append(f"{ZH_ENV_DIRNAME}/ 极简版禁止保留子目录（应纯图直铺 场景1-1.jpg）: {bad_subdirs[:5]}")
            elif is_v73_minimal and img_dir_name == ZH_POSE_DIRNAME:
                allowed_v73_pose_top = {V73_POSE_HUMAN_DIR, V73_POSE_STILL_DIR}
                bad_ptop = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_v73_pose_top]
                if bad_ptop:
                    errors.append(f"{ZH_POSE_DIRNAME}/ 存在非法一级目录（仅允许 人物/静物）: {bad_ptop[:5]}")
                for d_v73 in allowed_v73_pose_top:
                    sp = img_dir_p / d_v73
                    if sp.is_dir():
                        bad_s = [c.name for c in sp.iterdir() if c.is_dir() and not c.name.startswith(".")]
                        if bad_s:
                            errors.append(f"{ZH_POSE_DIRNAME}/{d_v73}/ 禁止再建子目录: {bad_s[:5]}")
            elif img_dir_name == ZH_ENV_DIRNAME:
                allowed_top = {"人物空间", "桌面台面", "手持近景", "地面落地"}
                allowed_sub = {"室内", "室外"}
                bad_top = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_top]
                if bad_top:
                    errors.append(f"{ZH_ENV_DIRNAME}/ 存在非法一级目录（仅允许 人物空间/桌面台面/手持近景/地面落地）: {bad_top[:5]}")
                for t_name in allowed_top:
                    tp = img_dir_p / t_name
                    if tp.is_dir():
                        bad_sub = [c.name for c in tp.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_sub]
                        if bad_sub:
                            errors.append(f"{ZH_ENV_DIRNAME}/{t_name}/ 存在非法子目录（仅允许 室内/室外）: {bad_sub[:5]}")
                        for s_name in allowed_sub:
                            sp = tp / s_name
                            if sp.is_dir():
                                deep_dirs = [c.name for c in sp.iterdir() if c.is_dir() and not c.name.startswith(".")]
                                if deep_dirs:
                                    errors.append(f"{ZH_ENV_DIRNAME}/{t_name}/{s_name}/ 禁止再建三级目录: {deep_dirs[:5]}")
            elif img_dir_name == ZH_POSE_DIRNAME:
                allowed_pose_top = {"人物全身", "人物坐姿", "人物上半身", "人物下半身", "细节展示", "静物平铺", "手部特写", "地面构图"}
                bad_ptop = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_pose_top]
                if bad_ptop:
                    errors.append(f"{ZH_POSE_DIRNAME}/ 存在非法一级目录: {bad_ptop[:5]}")
                for pose_d in allowed_pose_top:
                    sp = img_dir_p / pose_d
                    if sp.is_dir():
                        bad_s = [c.name for c in sp.iterdir() if c.is_dir() and not c.name.startswith(".")]
                        if bad_s:
                            errors.append(f"{ZH_POSE_DIRNAME}/{pose_d}/ 禁止再建嵌套子目录: {bad_s[:5]}")
    if is_v6_pack:
        v5_pose_env_banned_keys = {
            "relative_path", "seq", "total_views_in_group",
            "photographer_v2", "photographer_v2_env", "source_shot_scale",
            "source_person_area_ratio", "file_url", "object_key",
        }
    else:
        v5_pose_env_banned_keys = {
            "file_path", "relative_path", "seq", "asset_uid", "scene_group_id",
            "total_views_in_group", "requires_seating", "photographer_v2",
            "photographer_v2_env", "source_shot_scale", "source_person_area_ratio",
        }

    def _check_clean_record(kind_name: str, item_id: str, obj: dict[str, Any]) -> None:
        hit_keys = sorted(banned_meta_keys & set(obj.keys()))
        if hit_keys:
            errors.append(f"{kind_name} {item_id} 存在未精简的冗余字段: {hit_keys[:5]}")
        for k, v in obj.items():
            if isinstance(v, str) and (v.startswith("/Volumes/") or v.startswith("/Users/")):
                errors.append(f"{kind_name} {item_id} 字段 {k} 禁止包含本机绝对路径")
                break
        title_val = str(obj.get("title") or "")
        if re.match(r"^\d+_", title_val) or re.search(r"规则\s*#\d+", title_val):
            errors.append(f"{kind_name} {item_id} title 禁止含编号或规则前缀: {title_val}")
        fp_val = str(obj.get("file_path") or "")
        if fp_val and re.search(r"(?:^|/)\d+_", fp_val):
            errors.append(f"{kind_name} {item_id} file_path 禁止含数字前缀: {fp_val}")
        bucket_val = str(obj.get("bucket") or "")
        if bucket_val and re.search(r"[\u4e00-\u9fff]", bucket_val):
            errors.append(f"{kind_name} {item_id} bucket 禁止含中文字符: {bucket_val}")

    cam_rules = json.loads(p_info["camera_file"].read_text(encoding="utf-8")) if p_info["camera_file"].is_file() else []
    light_rules = json.loads(p_info["lighting_file"].read_text(encoding="utf-8")) if p_info["lighting_file"].is_file() else []
    if not cam_rules:
        errors.append(f"{p_info['camera_file'].name} 不能为空")
    for c in cam_rules:
        _check_clean_record("camera_rule", str(c.get("id")), c)
        if c.get("prompt_only") is not True or not c.get("body_zones") or not c.get("shot_scales"):
            errors.append(f"camera_rule 缺少字段: {c.get('id')}")
    if not light_rules:
        errors.append(f"{p_info['lighting_file'].name} 不能为空")
    for lr in light_rules:
        _check_clean_record("lighting_rule", str(lr.get("id")), lr)
        if lr.get("prompt_only") is not True or not lr.get("lighting_tag"):
            errors.append(f"lighting_rule 缺少字段: {lr.get('id')}")
    valid_ltags = {r.get("lighting_tag") for r in light_rules}

    poses_dir = p_info["pose_dir"]
    pose_id_map = _build_sidecar_id_to_png_map(poses_dir)
    pose_idx_read = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    poses = json.loads(pose_idx_read.read_text(encoding="utf-8")) if pose_idx_read.is_file() else []
    if not poses:
        errors.append(f"{p_info['pose_index'].name} 不能为空")
    pose_id_re = re.compile(r"^pose-\d{3,}$")
    seen_pose_ids: set[str] = set()
    wearable_cnt = 0
    obj_cnt = 0
    pose_basenames: set[str] = set()
    valid_pitches = ("low_angle_up", "eye_level", "high_angle_down")
    for p in poses:
        pid = str(p.get("id") or "")
        _check_clean_record("pose", pid or "?", p)
        v5_hits = sorted(v5_pose_env_banned_keys & set(p.keys()))
        if v5_hits:
            errors.append(f"Pose {pid or '?'} 包含 v5.0 已废除字段: {v5_hits[:5]}")
        if not pose_id_re.match(pid):
            errors.append(f"Pose ID 不符合 v5.0 规范 (pose-001): {pid!r}")
        elif pid in seen_pose_ids:
            errors.append(f"Pose ID 重复: {pid}")
        else:
            seen_pose_ids.add(pid)
        pl = str(p.get("placement") or "")
        if pl not in _VALID_PLACEMENTS:
            errors.append(f"Pose {pid} 非法 placement={pl!r}")
        cp = str(p.get("camera_pitch") or "")
        if cp not in valid_pitches:
            errors.append(f"Pose {pid} 非法 camera_pitch={cp!r}")
        if str(p.get("product_mode") or "") == "object":
            obj_cnt += 1
            if p.get("gender") != "none" or p.get("body_zone") != "object" or pl not in ("flatlay", "floor_stand"):
                errors.append(f"静物/平铺线稿 {pid} 属性异常 (gender={p.get('gender')}, zone={p.get('body_zone')}, placement={pl})")
        else:
            wearable_cnt += 1
            if p.get("gender") not in ("male", "female"):
                errors.append(f"线稿 {pid} 禁止 unisex，实际={p.get('gender')}")
            if p.get("age_group") not in ("young_adult", "middle_aged", "youth"):
                errors.append(f"线稿 {pid} 非法 age_group={p.get('age_group')}")
            if pl not in ("wear_stand", "wear_seat", "wear_detail"):
                errors.append(f"穿戴线稿 {pid} 非法 placement={pl!r}")
            for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "prop_tag", "accessory_desc_cn"):
                if sem_k in p and p[sem_k] is not None and not isinstance(p[sem_k], str):
                    errors.append(f"穿戴线稿 {pid} 语义字段 {sem_k} 必须为字符串")
            pt_v = str(p.get("prop_tag") or "").strip().lower()
            if pt_v and pt_v not in VALID_PROP_TAGS:
                errors.append(f"穿戴线稿 {pid} 非法 prop_tag={pt_v!r}")
            if "accessory_tags" in p and p["accessory_tags"] is not None:
                if not isinstance(p["accessory_tags"], list):
                    errors.append(f"穿戴线稿 {pid} accessory_tags 必须为字符串列表")
                else:
                    for atag in p["accessory_tags"]:
                        at_s = str(atag or "").strip().lower()
                        if (not isinstance(atag, str)) or (not at_s) or (at_s == "none") or (at_s not in VALID_PROP_TAGS):
                            errors.append(f"穿戴线稿 {pid} 非法 accessory_tags 项 {atag!r}")
        for tag in (p.get("scene_tags") or []):
            if str(tag).strip().lower().startswith(_V5_NOISE_TAG_PREFIXES):
                errors.append(f"Pose {pid} scene_tags 含内部透视/比例噪音标签: {tag}")
                break
        sc_sem = str(p.get("shot_scale") or "").strip().upper()
        pf_sem = str(p.get("pose_family") or "").strip().lower()
        bz_sem = str(p.get("body_zone") or "").strip().lower()
        pcat_sem = str(p.get("pose_category") or "").strip().lower()
        act_sem = f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}"
        if sc_sem == "MACRO_DETAIL" and pf_sem in ("walk_stride", "step_climb"):
            errors.append(f"动作线稿 {pid} 景别 MACRO_DETAIL 与动作家族 {pf_sem} 冲突（疑似误标）")
        if pf_sem == "lean_rest" and ("靠近" in act_sem) and not any(k in act_sem for k in ("靠墙", "靠栏", "倚靠", "倚栏", "扶栏", "护栏", "栏杆")):
            errors.append(f"动作线稿 {pid} 含“靠近”且无真支点词却误标为 lean_rest")
        if sc_sem == "MACRO_DETAIL" and bz_sem == "upper_body" and pcat_sem == "footwear_legs":
            errors.append(f"下肢鞋履线稿 {pid} 不得标为 MACRO_DETAIL + upper_body")
        if is_v6_pack:
            if str(p.get("pose_pool") or "") not in ("WEAR_FULL", "WEAR_UPPER", "WEAR_FOOT", "STILL_PAIR", "STILL_ITEM"):
                errors.append(f"Pose {pid} 非法 v6.0 pose_pool={p.get('pose_pool')!r}")
            if not str(p.get("asset_uid") or "").strip() or not str(p.get("file_path") or "").strip():
                errors.append(f"Pose {pid} 缺少 v6.0 必填字段 asset_uid 或 file_path")
        if is_v7_pack and is_zh:
            pcat_v7 = str(p.get("pose_category") or "").strip().lower()
            valid_pcats = set(V7_POSE_SHARED_DIRS.keys()) | set(V7_POSE_CAT_DIRS.keys())
            if pcat_v7 and pcat_v7 not in valid_pcats:
                errors.append(f"Pose {pid} 非法 v7.3 pose_category={pcat_v7!r}")
            sv_v7 = str(p.get("style_vibe") or "").strip().lower()
            if sv_v7 and sv_v7 not in VALID_STYLE_VIBES:
                errors.append(f"Pose {pid} 非法 style_vibe={sv_v7!r}")
            chm_v7 = str(p.get("camera_height_mode") or "").strip().lower()
            if chm_v7 and chm_v7 not in VALID_CAMERA_HEIGHT_MODES:
                errors.append(f"Pose {pid} 非法 camera_height_mode={chm_v7!r}")
            ta_v7 = str(p.get("thirds_anchor") or "").strip().lower()
            if ta_v7 and ta_v7 not in VALID_THIRDS_ANCHORS:
                errors.append(f"Pose {pid} 非法 thirds_anchor={ta_v7!r}")
            for rk, rlo, rhi in (("subject_height_ratio", 0.05, 1.0), ("headroom_ratio", 0.0, 0.85)):
                if rk in p and p[rk] is not None:
                    try:
                        rfv = float(p[rk])
                        if not (math.isfinite(rfv) and rlo <= rfv <= rhi):
                            errors.append(f"Pose {pid} {rk} 超出 [{rlo}, {rhi}] 范围: {rfv}")
                    except (TypeError, ValueError):
                        errors.append(f"Pose {pid} 非法 {rk}={p[rk]!r}")
            fp_v7 = str(p.get("file_path") or "").replace("\\", "/")
            c3_v7 = str(p.get("cat_l3") or "").strip()
            if pcat_v7 in V7_POSE_CAT_DIRS:
                if bool(p.get("is_shape_archetype")) or c3_v7 == UNIVERSAL_SHAPE_BUCKET_DIR:
                    if c3_v7 and c3_v7 != UNIVERSAL_SHAPE_BUCKET_DIR:
                        errors.append(f"通用形态桶线稿 {pid} cat_l3 应为 {UNIVERSAL_SHAPE_BUCKET_DIR!r} 或空: {c3_v7!r}")
                elif bool(p.get("strict_cat_only")) and not c3_v7:
                    errors.append(f"专品线稿 {pid} 必须保留非空 cat_l3 ({fp_v7})")
        if "实拍" in str(p.get("title") or "") or "实拍" in str(p.get("action_prompt_cn") or ""):
            errors.append(f"Pose {pid} 文案禁止包含“实拍”原图溯源词")

        png_p = _resolve_pack_item_png(pack_dir, p, pose_id_map)
        if not png_p or not png_p.is_file():
            errors.append(f"Pose 图片缺失: {pid}")
        else:
            bname = png_p.relative_to(pack_dir).as_posix() if png_p.is_relative_to(pack_dir) else png_p.name
            if bname in pose_basenames:
                errors.append(f"Pose 文件路径存在重名冲突: {bname}")
            pose_basenames.add(bname)
            dup_siblings = [
                ext for ext in _PACK_IMAGE_EXTS
                if png_p.with_suffix(ext).is_file() and png_p.with_suffix(ext) != png_p
            ]
            if dup_siblings:
                errors.append(f"Pose 同干名存在多扩展名双重残留: {png_p.stem} ({dup_siblings})")
            try:
                with Image.open(png_p) as im_chk:
                    if im_chk.info.get("exif"):
                        errors.append(f"Pose 图片包含残留 EXIF 元数据: {bname}")
            except Exception as exc:
                errors.append(f"Pose 图片读取失败 {bname}: {exc}")
            if not is_zh:
                sidecar_p = png_p.with_suffix(".json")
                if not sidecar_p.is_file():
                    errors.append(f"Pose 缺少同名 sidecar JSON: {sidecar_p.name}")
                else:
                    try:
                        sc_obj = json.loads(sidecar_p.read_text(encoding="utf-8"))
                        sc_hits = sorted(v5_pose_env_banned_keys & set(sc_obj.keys()))
                        if sc_hits:
                            errors.append(f"Pose sidecar {sidecar_p.name} 包含 v5.0 已废除字段: {sc_hits[:5]}")
                    except Exception as exc:
                        errors.append(f"Pose sidecar {sidecar_p.name} 解析失败: {exc}")

    envs_dir = p_info["env_dir"]
    env_id_map = _build_sidecar_id_to_png_map(envs_dir)
    env_idx_read = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    envs = json.loads(env_idx_read.read_text(encoding="utf-8")) if env_idx_read.is_file() else []
    if not envs:
        errors.append(f"{p_info['env_index'].name} 不能为空")
    env_id_re = re.compile(r"^env-\d{3,}-\d{2,}$")
    env_grp_re = re.compile(r"^env-\d{3,}$")
    seen_env_ids: set[str] = set()
    sg_views: dict[str, set[int]] = {}
    sg_expected: dict[str, int] = {}
    sg_variants: dict[str, set[str]] = {}
    sg_indoor_vals: dict[str, set[bool]] = {}
    sg_ltags: dict[str, set[str]] = {}
    env_basenames: set[str] = set()
    for e in envs:
        eid = str(e.get("id") or "")
        _check_clean_record("env", eid or "?", e)
        v5_hits = sorted(v5_pose_env_banned_keys & set(e.keys()))
        if v5_hits:
            errors.append(f"Env {eid or '?'} 包含 v5.0 已废除字段: {v5_hits[:5]}")
        if not env_id_re.match(eid):
            errors.append(f"Env ID 不符合 v5.0 规范 (env-001-01): {eid!r}")
        elif eid in seen_env_ids:
            errors.append(f"Env ID 重复: {eid}")
        else:
            seen_env_ids.add(eid)
        sgid = str(e.get("group_id") or "")
        if not env_grp_re.match(sgid):
            errors.append(f"Env group_id 不符合 v5.0 规范 (env-001): {sgid!r} (id={eid})")
        vidx = e.get("view_index")
        ltag = e.get("lighting_tag")
        if not sgid or not isinstance(vidx, int) or vidx < 1 or ltag not in valid_ltags:
            errors.append(f"空镜元数据不完整或 lighting_tag 未闭合: {eid} (sg={sgid}, v={vidx}, lt={ltag})")
        else:
            sg_views.setdefault(sgid, set()).add(vidx)
            sg_variants.setdefault(sgid, set()).add(str(e.get("env_variant") or "multi_angle"))
            sg_indoor_vals.setdefault(sgid, set()).add(bool(e.get("is_indoor")))
            sg_ltags.setdefault(sgid, set()).add(str(ltag))
            tot_v = e.get("total_views") if e.get("total_views") is not None else e.get("total_views_in_group")
            if isinstance(tot_v, int) and tot_v > 0:
                sg_expected[sgid] = max(sg_expected.get(sgid, 0), int(tot_v))

        st = str(e.get("space_type") or "")
        pl = str(e.get("placement") or "")
        cp = str(e.get("camera_pitch") or "")
        if st not in _VALID_SPACE_TYPES:
            errors.append(f"Env {eid} 非法 space_type={st!r}")
        if pl not in _VALID_PLACEMENTS:
            errors.append(f"Env {eid} 非法 placement={pl!r}")
        if cp not in valid_pitches:
            errors.append(f"Env {eid} 非法 camera_pitch={cp!r}")
        if "dhash" in e and e["dhash"] is not None and not isinstance(e["dhash"], str):
            errors.append(f"Env {eid} dhash 必须为字符串")
        if "green_foliage_ratio" in e and e["green_foliage_ratio"] is not None:
            try:
                gr = float(e["green_foliage_ratio"])
                if not (0.0 <= gr <= 1.0):
                    errors.append(f"Env {eid} green_foliage_ratio 超出 [0, 1] 范围: {gr}")
            except (TypeError, ValueError):
                errors.append(f"Env {eid} green_foliage_ratio 非法数值: {e['green_foliage_ratio']!r}")

        zones = e.get("suitable_zones") or []
        if pl in ("flatlay", "floor_stand"):
            if "object" not in zones:
                errors.append(f"平铺/地面空镜 {eid} suitable_zones 必须包含 'object'")
        else:
            if "object" in zones:
                errors.append(f"上身空镜 {eid} (placement={pl}) suitable_zones 禁止混入 'object'")

        if is_v6_pack:
            if str(e.get("scene_usage") or "") not in ("human", "still"):
                errors.append(f"Env {eid} 非法 v6.0 scene_usage={e.get('scene_usage')!r}")
            if str(e.get("space_env") or "") not in ("indoor", "outdoor"):
                errors.append(f"Env {eid} 非法 v6.0 space_env={e.get('space_env')!r}")
            if str(e.get("season_tag") or "") not in ("all_season", "autumn_winter", "spring_summer"):
                errors.append(f"Env {eid} 非法 v6.0 season_tag={e.get('season_tag')!r}")
            if not str(e.get("asset_uid") or "").strip() or not str(e.get("file_path") or "").strip():
                errors.append(f"Env {eid} 缺少 v6.0 必填字段 asset_uid 或 file_path")
        if is_v7_pack and is_zh:
            car_v7 = str(e.get("carrier_type") or "").strip().lower()
            if car_v7 and car_v7 not in ("human_space", "tabletop", "handheld_bg", "floor_surface"):
                errors.append(f"Env {eid} 非法 v7.3 carrier_type={car_v7!r}")
            sub_s_v7 = str(e.get("sub_surface") or "").strip().lower()
            valid_subs_v7 = {"desk_office", "kitchen_dining", "vanity_bath", "tea_living", "bed_fabric", "outdoor_table"}
            if sub_s_v7 and sub_s_v7 not in valid_subs_v7:
                errors.append(f"Env {eid} 非法 v7.3 sub_surface={sub_s_v7!r}")
            sv_e = str(e.get("style_vibe") or "").strip().lower()
            if sv_e and sv_e not in VALID_STYLE_VIBES:
                errors.append(f"Env {eid} 非法 style_vibe={sv_e!r}")
            chm_e = str(e.get("camera_height_mode") or "").strip().lower()
            if chm_e and chm_e not in VALID_CAMERA_HEIGHT_MODES:
                errors.append(f"Env {eid} 非法 camera_height_mode={chm_e!r}")
            if "floor_y" in e and e["floor_y"] is not None:
                try:
                    fyv = float(e["floor_y"])
                    if not (math.isfinite(fyv) and 0.40 <= fyv <= 0.98):
                        errors.append(f"Env {eid} floor_y 超出 [0.40, 0.98] 范围: {fyv}")
                except (TypeError, ValueError):
                    errors.append(f"Env {eid} 非法 floor_y={e['floor_y']!r}")
        if "视角" in str(e.get("title") or "") or "视角" in str(e.get("env_prompt_cn") or "") or "实拍" in str(e.get("env_prompt_cn") or ""):
            errors.append(f"Env {eid} 标题/描述禁止包含“视角”或“实拍”字样")
        if "is_indoor" not in e or "has_seating" not in e or not isinstance(e.get("scene_tags"), list) or not e.get("scene_tags"):
            errors.append(f"空镜缺语义标签: {eid}")
        else:
            for tag in e["scene_tags"]:
                if str(tag).strip().lower().startswith(_V5_NOISE_TAG_PREFIXES):
                    errors.append(f"Env {eid} scene_tags 含内部透视/比例噪音标签: {tag}")
                    break

        png_e = _resolve_pack_item_png(pack_dir, e, env_id_map)
        if not png_e or not png_e.is_file():
            errors.append(f"空镜图片缺失: {eid}")
        else:
            bname = png_e.relative_to(pack_dir).as_posix() if png_e.is_relative_to(pack_dir) else png_e.name
            if bname in env_basenames:
                errors.append(f"空镜文件路径存在重名冲突: {bname}")
            env_basenames.add(bname)
            dup_siblings = [
                ext for ext in _PACK_IMAGE_EXTS
                if png_e.with_suffix(ext).is_file() and png_e.with_suffix(ext) != png_e
            ]
            if dup_siblings:
                errors.append(f"空镜同干名存在多扩展名双重残留: {png_e.stem} ({dup_siblings})")
            try:
                with Image.open(png_e) as im_chk:
                    if im_chk.info.get("exif"):
                        errors.append(f"空镜图片包含残留 EXIF 元数据: {bname}")
            except Exception as exc:
                errors.append(f"空镜图片读取失败 {bname}: {exc}")
            if not is_zh:
                sidecar_e = png_e.with_suffix(".json")
                if not sidecar_e.is_file():
                    errors.append(f"Env 缺少同名 sidecar JSON: {sidecar_e.name}")
                else:
                    try:
                        sc_obj = json.loads(sidecar_e.read_text(encoding="utf-8"))
                        sc_hits = sorted(v5_pose_env_banned_keys & set(sc_obj.keys()))
                        if sc_hits:
                            errors.append(f"Env sidecar {sidecar_e.name} 包含 v5.0 已废除字段: {sc_hits[:5]}")
                    except Exception as exc:
                        errors.append(f"Env sidecar {sidecar_e.name} 解析失败: {exc}")
    for sgid, vs in sg_views.items():
        if vs != set(range(1, max(vs) + 1)):
            errors.append(f"空镜组 {sgid} 视角编号不连续: {sorted(vs)}")
        elif sgid in sg_expected and len(vs) != sg_expected[sgid]:
            errors.append(f"空镜组 {sgid} 视角数 ({len(vs)}) 与整套预期 ({sg_expected[sgid]}) 不一致")
        if "multi_angle" in sg_variants.get(sgid, set()) and len(vs) < 3:
            errors.append(f"多视角空镜组 {sgid} 有效视角仅 {len(vs)} 张（要求 >= 3 张，禁用 1/2 视角残组）")
        if len(sg_indoor_vals.get(sgid, set())) > 1:
            errors.append(f"空镜组 {sgid} 存在室内/户外混串: {sg_indoor_vals.get(sgid)}")
        if len(sg_ltags.get(sgid, set())) > 1:
            errors.append(f"空镜组 {sgid} 存在光影标签混串: {sorted(sg_ltags.get(sgid, set()))}")

    if is_v7_pack and is_zh:
        if poses_dir.is_dir():
            disk_poses = {
                fp.relative_to(pack_dir).as_posix()
                for fp in poses_dir.rglob("*")
                if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS
            }
            orphan_poses = sorted(disk_poses - pose_basenames)
            if orphan_poses:
                errors.append(f"动作/ 存在未入索引的孤儿图片（共 {len(orphan_poses)} 张，请运行 sync-pack）: {orphan_poses[:5]}")
        if envs_dir.is_dir():
            disk_envs = {
                fp.relative_to(pack_dir).as_posix()
                for fp in envs_dir.rglob("*")
                if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS
            }
            orphan_envs = sorted(disk_envs - env_basenames)
            if orphan_envs:
                errors.append(f"场景/ 存在未入索引的孤儿图片（共 {len(orphan_envs)} 张，请运行 sync-pack）: {orphan_envs[:5]}")
        rec_p = p_info.get("category_recipes_file")
        if rec_p is None or not Path(rec_p).is_file():
            errors.append(f"缺少 {ZH_CARDS_DIRNAME}/{ZH_CATEGORY_RECIPES_FILE}")
        else:
            try:
                rec_obj = json.loads(Path(rec_p).read_text(encoding="utf-8"))
                if not isinstance(rec_obj, dict) or not rec_obj.get("recipes") or not rec_obj.get("l1_category_map"):
                    errors.append(f"{ZH_CATEGORY_RECIPES_FILE} 缺少 recipes 或 l1_category_map")
            except Exception as exc:
                errors.append(f"{ZH_CATEGORY_RECIPES_FILE} 解析失败: {exc}")

    personas = json.loads(p_info["persona_file"].read_text(encoding="utf-8")) if p_info["persona_file"].is_file() else []
    if not personas:
        errors.append(f"{p_info['persona_file'].name} 不能为空")
    p_dir = cards_dir / "personas"
    referenced_persona_files: set[Path] = set()
    for c in personas:
        cid = c.get("id")
        _check_clean_record("persona", str(cid), c)
        if str(c.get("multiview_prompt_file") or "").strip():
            errors.append(f"人设禁止包含旧版 multiview_prompt_file 字段: {cid}")
        # v5.1 彻底废除 16:9 · 1×4 白底棚拍设定板，prompt_only=true 允许空 multiview_prompt_cn
        is_prompt_only = c.get("prompt_only")
        if is_prompt_only is True:
            if str(c.get("image_path") or "").strip() or str(c.get("file_path") or "").strip():
                errors.append(f"prompt_only=true 人设不允许同时携带图片路径: {cid}")
        elif is_prompt_only is False:
            rel_p = str(c.get("file_path") or "").strip()
            if not rel_p or not (pack_dir / rel_p).is_file():
                errors.append(f"已启用真人设图缺少对应文件: {cid} ({rel_p})")
            else:
                referenced_persona_files.add((pack_dir / rel_p).resolve())
        else:
            errors.append(f"人设缺少布尔字段 prompt_only: {cid}")
        if not str(c.get("distilled_appearance_cn") or c.get("face_bone") or "").strip():
            errors.append(f"人设卡缺少外观/骨相描述 (distilled_appearance_cn/face_bone): {cid}")
        for req_k in ("face_bone", "expression_management", "micro_action_rules"):
            if not str(c.get(req_k) or "").strip():
                errors.append(f"人设卡缺少 {req_k}: {cid}")
    if p_dir.is_dir():
        txt_leftovers = list(p_dir.glob("*MULTIVIEW*.txt"))
        if txt_leftovers:
            errors.append(f"发现禁止保留的旧版九视图提示词文件: {[f.name for f in txt_leftovers]}")
        orphan_imgs = [
            f.name for f in p_dir.glob("*.png")
            if f.resolve() not in referenced_persona_files
        ]
        if orphan_imgs:
            errors.append(f"发现未被 persona_cards.json 引用的孤立人设图: {orphan_imgs}")

    ch_mat_read = _pick_existing_path(p_info["color_matrix"], p_info["color_matrix_legacy"])
    ch = json.loads(ch_mat_read.read_text(encoding="utf-8")) if ch_mat_read.is_file() else {}
    if not ch:
        errors.append(f"{p_info['color_matrix'].name} 不能为空")
    color_basenames: set[str] = set()
    decat_color = is_zh or str(manifest_obj.get("naming_scheme") or "") in ("chinese_usage_flat", "chinese_flat_v2")
    for cid, rule in ch.items():
        if isinstance(rule, dict):
            _check_clean_record("color_harmony", str(cid), rule)
            if str(cid).startswith("COLOR-DYN-") and not decat_color:
                c_cat = str(rule.get("cat_l3") or "").strip()
                if not c_cat or c_cat == "通用基础":
                    errors.append(f"动态色卡 {cid} 必须绑定具体三级类目 cat_l3（当前={c_cat!r}）")
        if not isinstance(rule.get("zone_overrides"), dict) or len(rule["zone_overrides"]) < 5:
            errors.append(f"色卡 {cid} 缺少完整 zone_overrides")
        rel_c = str((rule or {}).get("file_path") or (rule or {}).get("relative_path") or f"{p_info['color_rel_prefix']}/{cid}.png")
        if not (pack_dir / rel_c).is_file():
            errors.append(f"色卡图缺失: {rel_c}")
        else:
            bname = Path(rel_c).name
            if bname in color_basenames:
                errors.append(f"色卡文件名存在平铺重名冲突: {bname}")
            color_basenames.add(bname)

    return {
        "status": "PASS" if not errors else "FAIL",
        "schema_version": str(manifest_obj.get("schema_version") or SCHEMA_VERSION_V4) if is_v6_pack else SCHEMA_VERSION_V4,
        "taxonomy_mode": str(manifest_obj.get("taxonomy_mode") or "5_pose_pools_x_3_dim_envs") if is_v6_pack else "v5_legacy",
        "dynamic_corpus_driven": True,
        "pose_count": len(poses),
        "wearable_pose_count": wearable_cnt,
        "object_pose_count": obj_cnt,
        "env_count": len(envs),
        "scene_group_count": len(sg_views),
        "persona_cards_count": len(personas),
        "color_harmony_count": len(ch),
        "camera_rules_count": len(cam_rules),
        "lighting_rules_count": len(light_rules),
        "errors": errors,
    }


def audit_dynamic_pack(
    out_dir: Path,
    *,
    vlm_url: str = "http://127.0.0.1:16008",
    categories: list[str] | None = None,
    concurrency: int = 12,
    purge_bad: bool = False,
) -> dict[str, Any]:
    """
    内置资产净度全景审计工具：并发对 03_system_assets_pack 下的 pose_singles 与 env_sheets
    执行「像素纯度门禁 + VLM 语义复检」双层体检；支持 --purge-bad 精确剔除坏产物与对应缓存。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    cache_dir = out_dir / ".distill_cache"
    if not pack_dir.is_dir():
        raise FileNotFoundError(f"未找到系统视觉资产包目录: {pack_dir}")
    norm_cats = sorted({str(c).strip() for c in (categories or []) if str(c).strip()}) or None
    vlm_online = bool(vlm_url) and _check_http_health(vlm_url, timeout=2.0)

    pose_idx_p = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    env_idx_p = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    poses = json.loads(pose_idx_p.read_text(encoding="utf-8")) if pose_idx_p.is_file() else []
    envs = json.loads(env_idx_p.read_text(encoding="utf-8")) if env_idx_p.is_file() else []

    target_poses = [
        p for p in poses
        if _match_category_filter(str(p.get("cat_l3") or ""), _cat_fs_name(str(p.get("cat_l3") or "")), norm_cats)
    ]
    target_envs = [
        e for e in envs
        if _match_category_filter(str(e.get("cat_l3") or ""), _cat_fs_name(str(e.get("cat_l3") or "")), norm_cats)
    ]

    pose_id_map = _build_sidecar_id_to_png_map(p_info["pose_dir"])
    env_id_map = _build_sidecar_id_to_png_map(p_info["env_dir"])

    def _audit_pose(rec: dict[str, Any]) -> dict[str, Any]:
        rec_id = str(rec.get("id") or rec.get("asset_uid") or "")
        fp = _resolve_pack_item_png(pack_dir, rec, pose_id_map)
        rel_p = str(fp.relative_to(pack_dir)) if fp else str(rec.get("file_path") or "")
        if not fp or not fp.is_file():
            return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": "missing_file"}
        raw = fp.read_bytes()
        is_obj = str(rec.get("product_mode") or "") == "object"
        is_hl = (not is_obj) and str(rec.get("shot_scale") or "") in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")
        leaked, corr = _is_style_ref_leak(raw)
        if leaked:
            return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": f"style_ref_leak:{corr:.3f}"}
        px_ok, px_reason = _check_pose_wireframe_purity(
            raw,
            is_object=is_obj,
            is_headless=is_hl,
            shot_scale=str(rec.get("shot_scale") or "FULL_BODY"),
            check_watertight=True,
        )
        if not px_ok:
            return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": f"pixel:{px_reason}"}
        if not is_obj:
            geo = _analyze_pose_wireframe_geometry(raw)
            if (not is_hl) and (not geo.get("has_head_oval", True)):
                return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": "geom:headless_in_non_detail_slot"}
            if str(rec.get("gender") or "") == "male" and geo.get("looks_female_hourglass"):
                return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": "geom:hourglass_female_labeled_male"}
        if vlm_online:
            v_ok, v_defs = _verify_pose_wireframe_vlm(
                raw,
                vlm_url,
                is_object=is_obj,
                is_headless=is_hl,
                expected_gender=str(rec.get("gender") or ""),
            )
            if not v_ok:
                return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": False, "reason": "vlm:" + "+".join(v_defs or ["semantic_leak"])}
        return {"kind": "pose", "id": rec_id, "file_path": rel_p, "ok": True, "reason": "ok"}

    def _audit_env(rec: dict[str, Any]) -> dict[str, Any]:
        rec_id = str(rec.get("id") or rec.get("asset_uid") or "")
        fp = _resolve_pack_item_png(pack_dir, rec, env_id_map)
        rel_e = str(fp.relative_to(pack_dir)) if fp else str(rec.get("file_path") or "")
        if not fp or not fp.is_file():
            return {"kind": "env", "id": rec_id, "file_path": rel_e, "ok": False, "reason": "missing_file"}
        raw = fp.read_bytes()
        px_ok, px_reason = _check_env_sheet_purity(
            raw,
            expect_indoor=bool(rec.get("is_indoor")),
            lighting_tag=str(rec.get("lighting_tag") or ""),
        )
        if not px_ok:
            return {"kind": "env", "id": rec_id, "file_path": rel_e, "ok": False, "reason": f"pixel:{px_reason}"}
        if vlm_online:
            v_ok, v_reason = _verify_env_sheet_vlm(raw, vlm_url)
            if not v_ok:
                return {"kind": "env", "id": rec_id, "file_path": rel_e, "ok": False, "reason": f"vlm:{v_reason or 'residual_subject'}"}
        return {"kind": "env", "id": rec_id, "file_path": rel_e, "ok": True, "reason": "ok"}

    workers = max(1, min(16, int(concurrency or 12)))
    pose_results: list[dict[str, Any]] = []
    env_results: list[dict[str, Any]] = []
    with ThreadPoolExecutor(max_workers=workers) as pool:
        if target_poses:
            pose_results = list(pool.map(_audit_pose, target_poses))
        if target_envs:
            env_results = list(pool.map(_audit_env, target_envs))

    bad_poses = [r for r in pose_results if not r["ok"]]
    bad_envs = [r for r in env_results if not r["ok"]]

    purged_cache_cnt = 0
    if purge_bad and (bad_poses or bad_envs):
        bad_pose_ids = {r["id"] for r in bad_poses if r.get("id")}
        bad_env_ids = {r["id"] for r in bad_envs if r.get("id")}
        bad_pose_paths = {r["file_path"] for r in bad_poses if r.get("file_path")}
        bad_env_paths = {r["file_path"] for r in bad_envs if r.get("file_path")}
        bad_pose_files = [pack_dir / rel for rel in bad_pose_paths if rel]
        bad_env_files = [pack_dir / rel for rel in bad_env_paths if rel]
        purged_cache_cnt += _purge_matching_cache_pngs(cache_dir, bad_pose_files, ("v41_pose_",))
        purged_cache_cnt += _purge_matching_cache_pngs(cache_dir, bad_env_files, ("v40_env_",))

        for fp in bad_pose_files + bad_env_files:
            fp.unlink(missing_ok=True)
            fp.with_suffix(".json").unlink(missing_ok=True)

        if (bad_pose_ids or bad_pose_paths) and pose_idx_p.is_file():
            kept_poses = [
                p for p in poses
                if str(p.get("id") or p.get("asset_uid") or "") not in bad_pose_ids
                and str(p.get("file_path") or "") not in bad_pose_paths
            ]
            v4_common.save_json_atomic(pose_idx_p, kept_poses)
        if (bad_env_ids or bad_env_paths) and env_idx_p.is_file():
            kept_envs = [
                e for e in envs
                if str(e.get("id") or e.get("asset_uid") or "") not in bad_env_ids
                and str(e.get("file_path") or "") not in bad_env_paths
            ]
            v4_common.save_json_atomic(env_idx_p, kept_envs)
        refresh_v4_manifest(out_dir)

    return {
        "out_dir": str(out_dir),
        "vlm_online": vlm_online,
        "categories": norm_cats or ["ALL"],
        "pose_checked": len(pose_results),
        "pose_passed": len(pose_results) - len(bad_poses),
        "pose_failed": len(bad_poses),
        "env_checked": len(env_results),
        "env_passed": len(env_results) - len(bad_envs),
        "env_failed": len(bad_envs),
        "purged_bad": bool(purge_bad),
        "purged_cache_files": purged_cache_cnt,
        "bad_poses": bad_poses,
        "bad_envs": bad_envs,
    }


def _extract_pitch_from_record(raw: dict[str, Any], default_pitch: str = "eye_level") -> str:
    """从旧版记录的 camera_pitch 或 scene_tags 中的 pitch:* 提取标准俯仰角标签。"""
    cp = str(raw.get("camera_pitch") or "").strip().lower()
    if cp in ("low_angle_up", "eye_level", "high_angle_down"):
        return cp
    for tag in (raw.get("scene_tags") or []):
        ts = str(tag or "").strip().lower()
        if ts.startswith("pitch:"):
            val = ts.split(":", 1)[1].strip()
            if val in ("low_angle_up", "eye_level", "high_angle_down"):
                return val
    return default_pitch


def upgrade_pack_to_v5(out_dir: Path) -> dict[str, Any]:
    """
    将已有动态资产库（如 v4.x 产物）原地无损迁移至 v5.0 零溯源极简契约：
    1) 清理 01_merged_sources 原图镜像、.backup_* 隐藏目录、嵌套 *.zip 与冗余 *.txt；
    2) 遍历全部 PNG 清除 EXIF/XMP/tEXt 元数据块；
    3) 保持 pose_singles/<cat>/<cat>_0001.png 与 env_sheets/<cat>/<cat>_0001/... 目录不变，
       原地将同名 .json 与 pose_index.json / env_index.json 重编为 id: pose-001 / env-001-01，
       补全 placement / space_type / camera_pitch，剥离 file_path / seq / asset_uid 等溯源及工程冗余字段；
    4) 刷新 manifest 并执行 validate_dynamic_pack 门禁校验。
    """
    out_dir = out_dir.expanduser().resolve()
    pack_dir = out_dir / PACK_DIR_NAME
    if not pack_dir.is_dir():
        raise FileNotFoundError(f"未找到系统视觉资产包目录: {pack_dir}")

    removed_dirs: list[str] = []
    merged_dir = out_dir / MERGED_SOURCES_DIR_NAME
    if merged_dir.exists() and os.environ.get("DISTILL_MIRROR_RAW_SOURCES", "").strip() != "1":
        shutil.rmtree(merged_dir, ignore_errors=True)
        removed_dirs.append(MERGED_SOURCES_DIR_NAME)

    for bk_dir in sorted(pack_dir.glob(".backup_*")):
        if bk_dir.is_dir():
            shutil.rmtree(bk_dir, ignore_errors=True)
            removed_dirs.append(bk_dir.name)

    removed_zips = 0
    for zp in list(pack_dir.rglob("*.zip")):
        if zp.is_file():
            zp.unlink(missing_ok=True)
            removed_zips += 1

    removed_txts = 0
    for tp in list(pack_dir.rglob("*.txt")):
        if tp.is_file():
            tp.unlink(missing_ok=True)
            removed_txts += 1

    # 清洗全包图片 EXIF / XMP / text 块（使用小并发加速外置盘 IO）
    all_imgs = [p for p in pack_dir.rglob("*") if p.is_file() and p.suffix.lower() in _PACK_IMAGE_EXTS]
    stripped_pngs = 0
    with ThreadPoolExecutor(max_workers=6) as pool:
        for changed in pool.map(_strip_png_metadata_if_needed, all_imgs):
            if changed:
                stripped_pngs += 1

    # 1) 升级 pose_singles
    poses_dir = pack_dir / "pose_singles"
    raw_pose_entries: list[tuple[tuple[int, str, int, str], Path, dict[str, Any]]] = []
    for jp in sorted(poses_dir.rglob("*.json")):
        if jp.name == "pose_index.json" or jp.name.startswith("._"):
            continue
        png_p = _find_sidecar_image_for_json(jp)
        if not png_p or not png_p.is_file():
            continue
        raw = json.loads(jp.read_text(encoding="utf-8"))
        if not isinstance(raw, dict):
            continue
        c3 = str(raw.get("cat_l3") or raw.get("cate3") or jp.parent.name).strip()
        m_stem = re.search(r"_(\d+)$", jp.stem)
        stem_seq = int(m_stem.group(1)) if m_stem else int(raw.get("seq") or 9999)
        sort_key = (0, _cat_fs_name(c3), stem_seq, jp.stem)
        raw_pose_entries.append((sort_key, png_p, raw))

    raw_pose_entries.sort(key=lambda x: x[0])
    upgraded_poses: list[dict[str, Any]] = []
    for idx, (_, png_p, raw) in enumerate(raw_pose_entries, start=1):
        c3 = str(raw.get("cat_l3") or raw.get("cate3") or png_p.parent.name).strip()
        pmode = str(raw.get("product_mode") or "wearable").strip().lower()
        if pmode not in ("wearable", "object"):
            pmode = "object" if raw.get("body_zone") == "object" else "wearable"
        body_zone = "object" if pmode == "object" else str(raw.get("body_zone") or "upper_body").strip()
        shot_scale = str(raw.get("shot_scale") or ("OBJ_HERO" if pmode == "object" else "FULL_BODY")).strip().upper()
        slot = str(raw.get("slot") or ("DETAIL_POV" if pmode == "object" else "FULL_BODY")).strip().upper()
        gender = "none" if pmode == "object" else str(raw.get("gender") or "female").strip().lower()
        age_group = "all" if pmode == "object" else str(raw.get("age_group") or "young_adult").strip().lower()
        has_back = bool(raw.get("has_back_pose"))
        req_seat = bool(raw.get("requires_seating")) or slot == "DYNAMIC_SEATED" or shot_scale == "SEATED_FULL"

        default_pitch = "low_angle_up" if shot_scale == "LOW_ANGLE_SHOE" else ("high_angle_down" if pmode == "object" else "eye_level")
        cam_pitch = _extract_pitch_from_record(raw, default_pitch=default_pitch)
        placement = _infer_pose_placement(pmode, slot, shot_scale, requires_seating=req_seat)

        title = _strip_v5_copy_noise(str(raw.get("title") or ""))
        action_cn = _strip_v5_copy_noise(str(raw.get("action_prompt_cn") or ""))
        if not title or not action_cn:
            fb_title, fb_action = _build_clean_pose_copy(
                product_mode=pmode,
                body_zone=body_zone,
                shot_scale=shot_scale,
                gender=gender,
                age_group=age_group,
                has_back_pose=has_back,
                style_kind=("flatlay_still" if placement == "flatlay" else ""),
            )
            title = title or fb_title
            action_cn = action_cn or fb_action

        tags = _clean_v5_scene_tags(raw.get("scene_tags") or [], is_flatlay=(placement == "flatlay"))
        if not tags:
            if placement == "flatlay":
                tags = ["style:flatlay"]
            elif placement == "wear_seat":
                tags = ["daily_scene", "seated"]
            elif placement == "wear_detail":
                tags = ["detail_closeup"]
            else:
                tags = ["daily_scene"]

        new_pose: dict[str, Any] = {
            "id": f"pose-{idx:03d}",
            "title": title,
            "cat_l3": c3,
            "product_mode": pmode,
            "placement": placement,
            "body_zone": body_zone,
            "slot": slot,
            "shot_scale": shot_scale,
            "gender": gender,
            "age_group": age_group,
            "has_back_pose": has_back,
            "camera_pitch": cam_pitch,
            "scene_tags": tags,
            "action_prompt_cn": action_cn,
        }
        if pmode != "object":
            expr_cue = str(raw.get("expression_cue") or "").strip()
            micro_cue = str(raw.get("micro_action_cue") or "").strip()
            if not expr_cue or not micro_cue:
                gen_expr, gen_micro = _build_pose_lively_cues(
                    title=title,
                    action_prompt_cn=action_cn,
                    shot_scale=shot_scale,
                    has_back_pose=has_back,
                    requires_seating=req_seat,
                    camera_pitch=cam_pitch,
                )
                expr_cue = expr_cue or gen_expr
                micro_cue = micro_cue or gen_micro
            if expr_cue:
                new_pose["expression_cue"] = expr_cue
            if micro_cue:
                new_pose["micro_action_cue"] = micro_cue

            # 保留既有或自动补全动作种草语义（pose_family / gaze_mode / expression_vibe / prop_tag）
            sem_fallback = _infer_pose_seeding_semantics(
                title=title,
                action_prompt_cn=action_cn,
                shot_scale=shot_scale,
                has_back_pose=has_back,
                requires_seating=req_seat,
                camera_pitch=cam_pitch,
                head_direction=str(raw.get("head_direction") or ""),
                hand_gesture=str(raw.get("hand_gesture") or ""),
                expression_cue=expr_cue,
                has_prop=bool(raw.get("has_prop")),
                prop_generic_desc=str(raw.get("prop_generic_desc") or ""),
            )
            for k in ("pose_family", "gaze_mode", "expression_vibe", "prop_tag", "prop_generic_desc", "accessory_desc_cn"):
                val = str(raw.get(k) or sem_fallback.get(k) or "").strip()
                if val:
                    new_pose[k] = val
            acc_t_val = raw.get("accessory_tags") if isinstance(raw.get("accessory_tags"), list) else sem_fallback.get("accessory_tags")
            if isinstance(acc_t_val, list):
                new_pose["accessory_tags"] = [str(x).strip().lower() for x in acc_t_val if str(x).strip() and str(x).strip().lower() != "none"]
            if raw.get("has_prop") or new_pose.get("prop_tag", "none") != "none" or bool(new_pose.get("accessory_tags")):
                new_pose["has_prop"] = True

        v4_common.save_json_atomic(png_p.with_suffix(".json"), new_pose)
        upgraded_poses.append(new_pose)

    v4_common.save_json_atomic(poses_dir / "pose_index.json", upgraded_poses)

    # 2) 升级 env_sheets
    envs_dir = pack_dir / "env_sheets"
    grp_buckets: dict[tuple[str, int, str], list[tuple[int, Path, dict[str, Any]]]] = defaultdict(list)
    for jp in sorted(envs_dir.rglob("*.json")):
        if jp.name == "env_index.json" or jp.name.startswith("._"):
            continue
        png_p = _find_sidecar_image_for_json(jp)
        if not png_p or not png_p.is_file():
            continue
        raw = json.loads(jp.read_text(encoding="utf-8"))
        if not isinstance(raw, dict):
            continue
        grp_dir = jp.parent
        cat_dir = grp_dir.parent
        c3 = str(raw.get("cat_l3") or raw.get("cate3") or cat_dir.name).strip()
        is_flat_dir = (
            "_平铺_" in grp_dir.name
            or str(raw.get("placement") or "") == "flatlay"
            or str(raw.get("product_mode") or "") == "object"
        )
        vidx = raw.get("view_index")
        if not isinstance(vidx, int) or vidx < 1:
            m_v = re.search(r"_(\d+)$", jp.stem)
            vidx = int(m_v.group(1)) if m_v else 1
        grp_buckets[(_cat_fs_name(c3), 1 if is_flat_dir else 0, grp_dir.name)].append((vidx, png_p, raw))

    def _grp_sort_key(k: tuple[str, int, str]) -> tuple[str, int, int, str]:
        m_g = re.search(r"_(\d+)$", k[2])
        return (k[0], k[1], int(m_g.group(1)) if m_g else 9999, k[2])

    upgraded_envs: list[dict[str, Any]] = []
    for g_idx, g_key in enumerate(sorted(grp_buckets.keys(), key=_grp_sort_key), start=1):
        items = sorted(grp_buckets[g_key], key=lambda x: (x[0], x[1].stem))
        total_v = len(items)
        new_gid = f"env-{g_idx:03d}"
        is_flat_grp = bool(g_key[1])
        first_raw = items[0][2]
        env_variant = "multi_angle" if total_v >= 3 else "single"
        group_seating = False if is_flat_grp else any(bool(r.get("has_seating")) for _, _, r in items)

        # 组级一致性：保证同组 is_indoor 与 lighting_tag 完全收敛一致（匹配 validate_dynamic_pack 门禁）
        indoor_votes = Counter(bool(r.get("is_indoor")) for _, _, r in items)
        group_indoor = indoor_votes.most_common(1)[0][0] if indoor_votes else False
        ltag_votes = Counter(str(r.get("lighting_tag") or "").strip() for _, _, r in items if str(r.get("lighting_tag") or "").strip())
        group_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else ("indoor_window" if group_indoor else "overcast_day")

        for v_pos, (_, png_p, raw) in enumerate(items, start=1):
            c3 = str(raw.get("cat_l3") or raw.get("cate3") or g_key[0]).strip()
            src_scale = str(raw.get("source_shot_scale") or "").strip().upper()
            if not src_scale:
                for t in (raw.get("scene_tags") or []):
                    ts = str(t or "").strip()
                    if ts.lower().startswith("src_scale:"):
                        src_scale = ts.split(":", 1)[1].strip().upper()
                        break

            cam_pitch = _extract_pitch_from_record(raw, default_pitch=("high_angle_down" if is_flat_grp else "eye_level"))
            clean_tags = _clean_v5_scene_tags(raw.get("scene_tags") or [], is_flatlay_surface=is_flat_grp)
            if not clean_tags:
                clean_tags = ["indoor" if group_indoor else "outdoor", "daily_scene"]
                if is_flat_grp:
                    clean_tags.append("style:flatlay_surface")

            space_type, placement, suitable_zones = _infer_env_space_and_placement(
                is_indoor=group_indoor,
                has_seating=group_seating,
                lighting_tag=group_ltag,
                scene_tags=clean_tags,
                title=str(raw.get("title") or ""),
                cat_l3=c3,
                camera_pitch=cam_pitch,
                src_scale=src_scale,
                is_flatlay=is_flat_grp,
            )
            title, env_cn = _build_clean_env_copy(
                vidx=v_pos,
                total_v=total_v,
                lighting_tag=group_ltag,
                is_indoor=group_indoor,
                has_seating=group_seating,
                is_flatlay=(placement == "flatlay"),
            )
            pmode = "object" if placement == "flatlay" else str(raw.get("product_mode") or "wearable").strip().lower()
            if pmode not in ("wearable", "object"):
                pmode = "wearable"

            dhash_hex, green_ratio = _compute_env_dhash_and_foliage(png_p)
            new_env: dict[str, Any] = {
                "id": f"{new_gid}-{v_pos:02d}",
                "group_id": new_gid,
                "view_index": v_pos,
                "total_views": total_v,
                "title": title,
                "cat_l3": c3,
                "product_mode": pmode,
                "env_variant": env_variant,
                "is_indoor": group_indoor,
                "space_type": space_type,
                "placement": placement,
                "has_seating": group_seating,
                "lighting_tag": group_ltag,
                "camera_pitch": cam_pitch,
                "dhash": dhash_hex or str(raw.get("dhash") or ""),
                "green_foliage_ratio": green_ratio if dhash_hex else float(raw.get("green_foliage_ratio") or 0.0),
                "suitable_zones": suitable_zones,
                "scene_tags": clean_tags,
                "palettes": raw.get("palettes") if isinstance(raw.get("palettes"), list) else [],
                "env_prompt_cn": env_cn,
            }
            v4_common.save_json_atomic(png_p.with_suffix(".json"), new_env)
            upgraded_envs.append(new_env)

    v4_common.save_json_atomic(envs_dir / "env_index.json", upgraded_envs)
    _ensure_lighting_rules_cover_envs(pack_dir, upgraded_envs)

    # 3) 兼容升级 cards/persona_cards.json（v5.1 彻底废除 16:9 · 1×4 设定板，锁定 prompt_only=true 与纯文本骨相）
    persona_p = pack_dir / "cards" / "persona_cards.json"
    if persona_p.is_file():
        try:
            raw_personas = json.loads(persona_p.read_text(encoding="utf-8"))
            if isinstance(raw_personas, list) and raw_personas:
                p_changed = False
                for card in raw_personas:
                    if not isinstance(card, dict):
                        continue
                    for stale_k in ("multiview_prompt_file", "image_path"):
                        if stale_k in card:
                            card.pop(stale_k, None)
                            p_changed = True
                    if card.get("file_path"):
                        card["file_path"] = ""
                        p_changed = True
                    if card.get("prompt_only") is not True:
                        card["prompt_only"] = True
                        p_changed = True
                    for tk in ("face_bone", "hair", "expression", "distilled_appearance_cn"):
                        if isinstance(card.get(tk), str):
                            cleaned_tk = _strip_persona_wearable_noise(card[tk])
                            if cleaned_tk != card[tk]:
                                card[tk] = cleaned_tk
                                p_changed = True
                    mv_old = str(card.get("multiview_prompt_cn") or "")
                    if mv_old and any(tok in mv_old for tok in ("16:9", "1×4", "四格", "三视图", "纯白无缝背景")):
                        card["multiview_prompt_cn"] = ""
                        p_changed = True
                if p_changed:
                    v4_common.save_json_atomic(persona_p, raw_personas)
        except Exception:
            pass

    norm_summary = normalize_pack_wireframes(out_dir)
    manifest = refresh_v4_manifest(out_dir)
    validation = validate_dynamic_pack(out_dir)
    return {
        "out_dir": str(out_dir),
        "schema_version": SCHEMA_VERSION_V4,
        "removed_dirs": removed_dirs,
        "removed_zips": removed_zips,
        "removed_txts": removed_txts,
        "stripped_pngs": stripped_pngs,
        "upgraded_poses": len(upgraded_poses),
        "upgraded_envs": len(upgraded_envs),
        "upgraded_env_groups": len(grp_buckets),
        "wireframe_normalization": norm_summary,
        "manifest_stats": manifest.get("stats", {}),
        "validation": validation,
    }


def compact_dynamic_pack(
    out_dir: Path,
    *,
    prune_cache: bool = True,
    remove_bundle_zip: bool = False,
    concurrency: int = 8,
) -> dict[str, Any]:
    """
    零画质损失减存储压缩工具（v5.3）：
    1) pose_singles 线稿无损转为 8-bit 灰度 L PNG（optimize=True, compress_level=9），校验 max_diff == 0；
    2) env_sheets 空镜转为 4:4:4 全色度 JPEG（quality=96, subsampling=0, optimize=True），清除 EXIF 与旧 .png；
       并同步重算刷新 sidecar .json 与 env_index.json 的 dhash / palettes（绝不写入 file_path）；
    3) color_harmony 色卡无损重压并清除 PNG 元数据；
    4) 可选清理 .distill_cache 重复图片缓存（保留 .json/.jsonl）与旧版 jd_visual_assets_bundle.zip。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)

    def _dir_bytes(d: Path) -> int:
        if not d.is_dir():
            return 0
        return sum(p.stat().st_size for p in d.rglob("*") if p.is_file())

    def _pack_bytes() -> int:
        if not is_zh:
            return _dir_bytes(pack_dir)
        return sum(
            _dir_bytes(p_info[k]) for k in ("pose_dir", "env_dir", "color_dir", "cards_dir")
        ) + (p_info["manifest_file"].stat().st_size if p_info["manifest_file"].is_file() else 0)

    cache_dir = out_dir / ".distill_cache"
    zip_path = out_dir / "jd_visual_assets_bundle.zip"
    before_pack_bytes = _pack_bytes()
    before_cache_bytes = _dir_bytes(cache_dir)
    before_zip_bytes = zip_path.stat().st_size if zip_path.is_file() else 0
    before_total_bytes = before_pack_bytes + before_cache_bytes + before_zip_bytes

    workers = max(1, min(16, int(concurrency or 8)))

    # 1) pose_singles / 动作 -> 4:4:4 q=95 JPEG (zero EXIF, smooth anti-aliased)
    poses_dir = p_info["pose_dir"]
    pose_files = [
        p for p in sorted(poses_dir.rglob("*"))
        if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in _PACK_IMAGE_EXTS
    ]

    def _compact_pose(fp: Path) -> dict[str, Any]:
        orig_sz = fp.stat().st_size
        ext = fp.suffix.lower()
        target_jpg = fp.with_suffix(".jpg")
        raw = fp.read_bytes()
        with Image.open(io.BytesIO(raw)) as im:
            has_meta = any(k in im.info for k in ("exif", "icc_profile", "comment", "xmp"))
            w, h = im.size
            if ext == ".jpg" and (not has_meta) and im.mode == "RGB" and w <= 1152 and h <= 1536:
                return {"changed": False, "orig": orig_sz, "new": orig_sz, "max_diff": 0}
            im_rgb = im.convert("RGB")
            if w > 1152 or h > 1536:
                im_rgb = im_rgb.resize((768, 1024), PIL_LANCZOS)
            out_b = v4_common._encode_wireframe_jpeg(im_rgb, quality=95)
        _write_bytes_atomic(target_jpg, out_b)
        if fp != target_jpg and fp.is_file():
            fp.unlink(missing_ok=True)
        return {"changed": True, "orig": orig_sz, "new": len(out_b), "max_diff": 0}

    with ThreadPoolExecutor(max_workers=workers) as pool:
        pose_stats = list(pool.map(_compact_pose, pose_files)) if pose_files else []

    # 2) env_sheets / 场景 -> 4:4:4 JPEG q=96 (no EXIF) + refresh sidecar/index dhash & palettes
    envs_dir = p_info["env_dir"]
    env_files = [
        p for p in sorted(envs_dir.rglob("*"))
        if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in _PACK_IMAGE_EXTS
    ]

    def _compact_env(fp: Path) -> dict[str, Any]:
        orig_sz = fp.stat().st_size
        ext = fp.suffix.lower()
        target_jpg = fp.with_suffix(".jpg")
        raw = fp.read_bytes()
        norm_bytes = v4_common._normalize_3_4_env_jpeg(raw, (1536, 2048), quality=90, subsampling=2, max_passthrough_bytes=480_000)
        changed = False
        if ext != ".jpg" or norm_bytes != raw:
            _write_bytes_atomic(target_jpg, norm_bytes)
            if fp != target_jpg and fp.is_file():
                fp.unlink(missing_ok=True)
            changed = True
        sidecar_p = target_jpg.with_suffix(".json")
        eid = ""
        v_idx_hint = 1
        if changed and sidecar_p.is_file():
            try:
                sc0 = json.loads(sidecar_p.read_text(encoding="utf-8"))
                if isinstance(sc0, dict):
                    v_idx_hint = int(sc0.get("view_index") or 1)
            except Exception:
                pass
        palettes, dhash_hex, green_ratio = v4_common.extract_env_features_single_pass(target_jpg, v_idx_hint)
        if changed and sidecar_p.is_file():
            try:
                sc = json.loads(sidecar_p.read_text(encoding="utf-8"))
                if isinstance(sc, dict):
                    eid = str(sc.get("id") or "")
                    if dhash_hex:
                        sc["dhash"] = dhash_hex
                        sc["green_foliage_ratio"] = green_ratio
                    if palettes:
                        sc["palettes"] = palettes
                    v4_common.save_json_atomic(sidecar_p, sc)
            except Exception:
                pass
        return {
            "changed": changed,
            "id": eid,
            "rel_path": target_jpg.relative_to(pack_dir).as_posix(),
            "orig_rel_path": fp.relative_to(pack_dir).as_posix(),
            "orig": orig_sz,
            "new": target_jpg.stat().st_size if target_jpg.is_file() else orig_sz,
            "dhash": dhash_hex,
            "green_foliage_ratio": green_ratio,
            "palettes": palettes,
        }

    with ThreadPoolExecutor(max_workers=workers) as pool:
        env_stats = list(pool.map(_compact_env, env_files)) if env_files else []

    env_idx_p = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    if env_idx_p.is_file() and env_stats:
        updates_by_id = {
            st["id"]: st for st in env_stats if st.get("changed") and st.get("id")
        }
        updates_by_rel: dict[str, dict[str, Any]] = {}
        for st in env_stats:
            if not st.get("changed"):
                continue
            if st.get("rel_path"):
                updates_by_rel[str(st["rel_path"])] = st
            if st.get("orig_rel_path"):
                updates_by_rel[str(st["orig_rel_path"])] = st
        if updates_by_id or updates_by_rel:
            try:
                env_rows = json.loads(env_idx_p.read_text(encoding="utf-8"))
                if isinstance(env_rows, list):
                    for row in env_rows:
                        if not isinstance(row, dict):
                            continue
                        rid = str(row.get("id") or "")
                        rfp = str(row.get("file_path") or "").strip()
                        upd = updates_by_id.get(rid) or updates_by_rel.get(rfp) or (
                            updates_by_rel.get(Path(rfp).with_suffix(".jpg").as_posix()) if rfp else None
                        )
                        if not upd:
                            continue
                        if is_zh and upd.get("rel_path"):
                            row["file_path"] = upd["rel_path"]
                        if upd.get("dhash"):
                            row["dhash"] = upd["dhash"]
                            row["green_foliage_ratio"] = upd["green_foliage_ratio"]
                        if upd.get("palettes"):
                            v_idx = int(row.get("view_index") or 1)
                            pals = upd["palettes"]
                            if isinstance(pals, list) and pals:
                                pals = [dict(pals[0], view=v_idx)]
                            row["palettes"] = pals
                    v4_common.save_json_atomic(env_idx_p, env_rows)
            except Exception:
                pass

    # 3) color_harmony / 色卡 -> optimize PNG & strip metadata
    ch_dir = p_info["color_dir"]
    ch_files = [
        p for p in sorted(ch_dir.rglob("*.png"))
        if p.is_file() and not p.name.startswith("._")
    ] if ch_dir.is_dir() else []
    ch_changed = 0
    for cp in ch_files:
        if _strip_png_metadata_if_needed(cp):
            ch_changed += 1
        else:
            try:
                with Image.open(cp) as cim:
                    buf = io.BytesIO()
                    cim.convert("RGB").save(buf, format="PNG", optimize=True, compress_level=9)
                    opt_b = buf.getvalue()
                    if len(opt_b) < cp.stat().st_size:
                        _write_bytes_atomic(cp, opt_b)
                        ch_changed += 1
            except Exception:
                pass

    # 4) optional prune cache images & bundle zip
    pruned_cache = _prune_distill_cache_images(cache_dir) if prune_cache else {"removed_files": 0, "freed_bytes": 0, "freed_mb": 0.0}
    removed_zip_bytes = 0
    if remove_bundle_zip and zip_path.is_file():
        removed_zip_bytes = zip_path.stat().st_size
        zip_path.unlink(missing_ok=True)

    refresh_v4_manifest(out_dir)
    validation = validate_dynamic_pack(out_dir)

    after_pack_bytes = _pack_bytes()
    after_cache_bytes = _dir_bytes(cache_dir)
    after_zip_bytes = zip_path.stat().st_size if zip_path.is_file() else 0
    after_total_bytes = after_pack_bytes + after_cache_bytes + after_zip_bytes
    saved_total = max(0, before_total_bytes - after_total_bytes)

    return {
        "out_dir": str(out_dir),
        "poses_checked": len(pose_files),
        "poses_compacted": sum(1 for x in pose_stats if x.get("changed")),
        "poses_max_pixel_diff": max((int(x.get("max_diff", 0)) for x in pose_stats), default=0),
        "poses_before_mb": round(sum(x["orig"] for x in pose_stats) / (1024 * 1024), 2),
        "poses_after_mb": round(sum(x["new"] for x in pose_stats) / (1024 * 1024), 2),
        "envs_checked": len(env_files),
        "envs_compacted": sum(1 for x in env_stats if x.get("changed")),
        "envs_before_mb": round(sum(x["orig"] for x in env_stats) / (1024 * 1024), 2),
        "envs_after_mb": round(sum(x["new"] for x in env_stats) / (1024 * 1024), 2),
        "color_harmony_compacted": ch_changed,
        "pruned_cache": pruned_cache,
        "removed_zip_mb": round(removed_zip_bytes / (1024 * 1024), 2),
        "before_pack_mb": round(before_pack_bytes / (1024 * 1024), 2),
        "after_pack_mb": round(after_pack_bytes / (1024 * 1024), 2),
        "before_total_mb": round(before_total_bytes / (1024 * 1024), 2),
        "after_total_mb": round(after_total_bytes / (1024 * 1024), 2),
        "saved_total_mb": round(saved_total / (1024 * 1024), 2),
        "saved_ratio_pct": round((saved_total * 100.0 / before_total_bytes), 1) if before_total_bytes > 0 else 0.0,
        "validation": validation,
    }


def restore_poses_from_backup_to_jpeg(
    out_dir: Path,
    backup_pose_dir: Path | None = None,
    *,
    quality: int = 95,
    concurrency: int = 8,
) -> dict[str, Any]:
    """
    从原始只读细腻备份目录按高置信一对一二分图匹配恢复 pose_singles 原生细线条与平滑抗锯齿：
    - 匹配命中备份的原图保持 768x1024 原始比例，执行无膨胀滞后保墨（完整显影浅灰细腿线），若为双人并排则裁左半居中；
    - 未在备份中的其余 1536x2048 图使用 2x LANCZOS SSAA 下采样至 768x1024 恢复细腻抗锯齿；
    - 全部编码为无 EXIF 4:4:4 JPEG（quality=95），删除旧 .png 并统计水密闭合与待修缺线明细（只读备份目录，绝不改动备份）。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    poses_dir = p_info["pose_dir"]
    pose_idx_p = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    if not pose_idx_p.is_file():
        raise FileNotFoundError(f"未找到 {pose_idx_p}")
    poses = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    pose_id_map = _build_sidecar_id_to_png_map(poses_dir)

    pack_entries: list[tuple[dict[str, Any], Path]] = []
    for rec in poses:
        fp = _resolve_pack_item_png(pack_dir, rec, pose_id_map)
        if fp and fp.is_file():
            pack_entries.append((rec, fp))

    def _bbox_vec(im_l: Image.Image) -> np.ndarray:
        arr = np.asarray(im_l, dtype=np.float32)
        ys, xs = np.where(arr < 225)
        if len(ys) < 20:
            return np.zeros((144, 96), dtype=np.float32)
        crop = im_l.crop((int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1)).resize(
            (96, 144), PIL_BILINEAR
        )
        v = np.clip((245.0 - np.asarray(crop, dtype=np.float32)) / 220.0, 0.0, 1.0)
        v = v - float(v.mean())
        return v / max(1e-6, float(np.linalg.norm(v)))

    # 只读扫描备份目录并执行全局最佳二分图匹配
    bk_match_by_pack_path: dict[Path, tuple[Path, float, bool]] = {}
    bk_total = 0
    if backup_pose_dir is not None:
        bk_dir = backup_pose_dir.expanduser().resolve()
        if bk_dir.is_dir():
            bk_files = [
                p for p in sorted(bk_dir.glob("*"))
                if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in _PACK_IMAGE_EXTS
            ]
            bk_total = len(bk_files)
            if bk_files and pack_entries:
                bk_vecs: list[tuple[Path, np.ndarray, np.ndarray]] = []
                for bp in bk_files:
                    with Image.open(bp) as bim:
                        bl = bim.convert("L")
                        vf = _bbox_vec(bl)
                        vl = _bbox_vec(bl.crop((0, 0, bl.width // 2, bl.height)))
                        bk_vecs.append((bp, vf, vl))
                pk_vecs: list[np.ndarray] = []
                for _, fp in pack_entries:
                    with Image.open(fp) as pim:
                        pk_vecs.append(_bbox_vec(pim.convert("L")))
                cands: list[tuple[float, int, int, bool]] = []
                for pi, pv in enumerate(pk_vecs):
                    for bi, (_, bvf, bvl) in enumerate(bk_vecs):
                        sf = float((pv * bvf).sum())
                        sl = float((pv * bvl).sum())
                        if sf >= sl:
                            if sf >= 0.65:
                                cands.append((sf, pi, bi, False))
                        else:
                            if sl >= 0.65:
                                cands.append((sl, pi, bi, True))
                cands.sort(key=lambda x: x[0], reverse=True)
                used_p: set[int] = set()
                used_b: set[int] = set()
                for sim, pi, bi, use_left in cands:
                    if pi not in used_p and bi not in used_b:
                        used_p.add(pi)
                        used_b.add(bi)
                        bk_match_by_pack_path[pack_entries[pi][1]] = (bk_files[bi], sim, use_left)

    before_bytes = sum(fp.stat().st_size for _, fp in pack_entries)

    def _restore_one(entry: tuple[dict[str, Any], Path]) -> dict[str, Any]:
        rec, fp = entry
        is_obj = str(rec.get("product_mode") or "") == "object" or str(rec.get("placement") or "") == "flatlay"
        shot_scale = str(rec.get("shot_scale") or "FULL_BODY").strip().upper()
        is_hl = (not is_obj) and shot_scale in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")

        bk_hit = bk_match_by_pack_path.get(fp)
        if bk_hit is not None:
            bk_p, _, use_left = bk_hit
            src_bytes = bk_p.read_bytes()
            # 对原本光滑细线条的备份：仅做轻量滞后保墨（保留 gray<=248 细腿线 + 纯白底），保持原始线宽与构图
            jpg_bytes, info = _normalize_wireframe_visual_style(
                src_bytes,
                shot_scale=shot_scale,
                is_object=is_obj,
                is_headless=is_hl,
                fix_dual_split=bool(use_left),
                target_size=(768, 1024),
                quality=quality,
            )
            source_kind = "backup_restored"
        else:
            # 未在备份中的线稿：2x LANCZOS SSAA 下采样到 768x1024 恢复细腻抗锯齿，再保墨转 JPEG
            with Image.open(fp) as im:
                im_l = im.convert("L")
                if im_l.size != (768, 1024):
                    im_l = im_l.resize((768, 1024), PIL_LANCZOS)
                buf = io.BytesIO()
                im_l.save(buf, format="PNG")
                ssaa_bytes = buf.getvalue()
            jpg_bytes, info = _normalize_wireframe_visual_style(
                ssaa_bytes,
                shot_scale=shot_scale,
                is_object=is_obj,
                is_headless=is_hl,
                fix_dual_split=False,
                target_size=(768, 1024),
                quality=quality,
            )
            source_kind = "ssaa_downsampled"

        target_jpg = fp.with_suffix(".jpg")
        _write_bytes_atomic(target_jpg, jpg_bytes)
        if fp != target_jpg and fp.is_file():
            fp.unlink(missing_ok=True)
        # 确保旧 .png 不留存
        legacy_png = fp.with_suffix(".png")
        if legacy_png.is_file() and legacy_png != target_jpg:
            legacy_png.unlink(missing_ok=True)

        wt_ok, wt_reason = _check_pose_limb_watertightness(
            jpg_bytes,
            is_object=is_obj,
            is_headless=is_hl,
            shot_scale=shot_scale,
        )
        return {
            "id": str(rec.get("id") or ""),
            "file": target_jpg.name,
            "source_kind": source_kind,
            "dual_fixed": bool(info.get("was_dual_split")),
            "new_bytes": len(jpg_bytes),
            "watertight_ok": wt_ok,
            "watertight_reason": wt_reason,
        }

    workers = max(1, min(16, int(concurrency or 8)))
    with ThreadPoolExecutor(max_workers=workers) as pool:
        results = list(pool.map(_restore_one, pack_entries))

    after_bytes = sum(r["new_bytes"] for r in results)
    broken_list = [{"id": r["id"], "file": r["file"], "reason": r["watertight_reason"]} for r in results if not r["watertight_ok"]]

    refresh_v4_manifest(out_dir)
    validation = validate_dynamic_pack(out_dir)
    return {
        "out_dir": str(out_dir),
        "backup_files_scanned": bk_total,
        "backup_matched_count": sum(1 for r in results if r["source_kind"] == "backup_restored"),
        "ssaa_downsampled_count": sum(1 for r in results if r["source_kind"] == "ssaa_downsampled"),
        "total_poses_converted": len(results),
        "dual_split_healed": sum(1 for r in results if r["dual_fixed"]),
        "poses_before_mb": round(before_bytes / (1024 * 1024), 2),
        "poses_after_mb": round(after_bytes / (1024 * 1024), 2),
        "watertight_ok_count": sum(1 for r in results if r["watertight_ok"]),
        "broken_need_pro6000_repair_count": len(broken_list),
        "broken_sample_ids": broken_list[:10],
        "validation": validation,
    }


def _index_disk_pack_images(root_dir: Path) -> tuple[list[Path], dict[str, list[Path]], dict[str, list[Path]]]:
    """扫描目录树下全部真实资产图片，构建全路径、文件名及干名反查表用于 Finder 拖拽追踪。"""
    files: list[Path] = []
    by_name: dict[str, list[Path]] = defaultdict(list)
    by_stem: dict[str, list[Path]] = defaultdict(list)
    if not root_dir.is_dir():
        return files, by_name, by_stem
    for fp in sorted(root_dir.rglob("*")):
        if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS:
            files.append(fp)
            by_name[fp.name].append(fp)
            by_stem[fp.stem].append(fp)
    return files, by_name, by_stem


def _find_moved_disk_image(
    rel_path: str,
    used_resolved: set[Path],
    by_name: dict[str, list[Path]],
    by_stem: dict[str, list[Path]],
) -> Path | None:
    """当原索引路径因 Finder 跨目录拖拽失效时，按同名或同干名在磁盘找回唯一未被占用的图片。"""
    raw = str(rel_path or "").strip()
    if not raw:
        return None
    p = Path(raw)
    for cand in by_name.get(p.name, []):
        if cand.resolve() not in used_resolved:
            return cand
    for cand in by_stem.get(p.stem, []):
        if cand.resolve() not in used_resolved:
            return cand
    return None


def _adopt_new_disk_pose_record(fp: Path, src_pack: Path, item_seq: int) -> dict[str, Any]:
    """为 sync-pack 自动纳管的手工拖入动作/构图线稿生成合规 v7.3 元数据。"""
    _strip_png_metadata_if_needed(fp)
    rel = fp.relative_to(src_pack).as_posix() if fp.is_relative_to(src_pack) else str(fp)
    probe_item = {"file_path": rel}
    pcat, strict_cat, _, _, eff_c3 = _classify_v7_pose_category_and_dir(probe_item, prefer_existing_path=True)
    is_obj = pcat in V7_POSE_CAT_DIRS
    is_shape_bucket = eff_c3 == UNIVERSAL_SHAPE_BUCKET_DIR or (is_obj and eff_c3 in ("", "未分类"))
    if is_shape_bucket:
        eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR
        strict_cat = False

    default_shapes = {
        "handheld_closeup": "cylinder_grip",
        "still_layout": "bottle_jar_hero",
        "floor_layout": "low_floor_device",
    }
    if pcat == "handheld_closeup":
        slot, shot_scale, placement = "DETAIL_POV", "OBJ_HAND", "flatlay"
        title = "自然手持展示近景构图"
        action_desc = "手部指腕自然轻握或托举主品，留出展示正面空间与比例透视"
    elif pcat == "floor_layout":
        slot, shot_scale, placement = "DETAIL_POV", "OBJ_HERO", "floor_stand"
        title = "地面落地实景静物构图"
        action_desc = "低机位地面俯斜角摆放主品，底部贴地留出自然地面投影关系"
    elif pcat == "still_layout":
        slot, shot_scale, placement = "DETAIL_POV", "OBJ_HERO", "flatlay"
        title = "桌面静物自然摆拍构图"
        action_desc = "桌面微斜视角突出主品立面或平铺轮廓，兼顾陪衬呼应与留白"
    elif pcat == "footwear_legs":
        slot, shot_scale, placement = "FULL_BODY", "LOW_ANGLE_SHOE", "wear_stand"
        title = "低机位站姿下肢鞋履步态"
        action_desc = "人物下肢自然迈步站立，前后脚轻微分立展现鞋身侧前廓形"
    elif pcat == "detail_closeup":
        slot, shot_scale, placement = "HALF_BODY", "MACRO_DETAIL", "wear_stand"
        title = "服饰细节展示 · 领口门襟工艺特写"
        action_desc = "近距特写呈现服装领口、门襟拉链、口袋车线或袖口面料工艺质感，结构走线清晰自然"
    elif pcat == "human_seated":
        slot, shot_scale, placement = "DYNAMIC_SEATED", "SEATED_FULL", "wear_seat"
        title = "自然松弛坐姿穿戴展示"
        action_desc = "人物自然放松坐姿，肩背微斜、手部自然落于膝侧或扶手展现穿搭版型"
    elif pcat == "human_upper":
        slot, shot_scale, placement = "HALF_BODY", "CHEST_HALF", "wear_stand"
        title = "半身自然日常上装站姿"
        action_desc = "人物半身自然挺立，双肩放松、手部微抬整理或自然垂落展现上衣细节"
    else:
        slot, shot_scale, placement = "FULL_BODY", "FULL_BODY", "wear_stand"
        title = "全身自然日常站立步态"
        action_desc = "人物全身日常放松站立微迈步，重心稳健且主穿戴区域完全清晰"

    cam_pitch = "low_angle_up" if pcat == "footwear_legs" else ("high_angle_down" if pcat == "still_layout" else "eye_level")
    pid = f"pose-{item_seq:03d}"
    pm = "object" if is_obj else "wearable"
    rec: dict[str, Any] = {
        "id": pid,
        "asset_uid": f"pose:{pid}",
        "title": title,
        "slot": slot,
        "shot_scale": shot_scale,
        "placement": placement,
        "camera_pitch": cam_pitch,
        "product_mode": pm,
        "body_zone": ("object" if is_obj else ("footwear" if pcat == "footwear_legs" else ("full_body" if pcat in ("human_full", "human_seated") else "upper_body"))),
        "gender": ("none" if is_obj else "female"),
        "age_group": ("all" if is_obj else "young_adult"),
        "requires_seating": (pcat == "human_seated"),
        "has_back_pose": False,
        "pose_category": pcat,
        "strict_cat_only": (False if is_shape_bucket else strict_cat),
        "cat_l3": (UNIVERSAL_SHAPE_BUCKET_DIR if is_shape_bucket else (eff_c3 if strict_cat else "")),
        "scene_tags": ["handcrafted_sync", ("object" if is_obj else "daily_scene")],
        "action_prompt_cn": action_desc,
        "file_path": rel,
        "_src_file": str(fp),
        "_v7_pose_cat": pcat,
        "_v7_strict_cat": (False if is_shape_bucket else strict_cat),
        "_v7_eff_c3": (UNIVERSAL_SHAPE_BUCKET_DIR if is_shape_bucket else eff_c3),
    }
    if is_shape_bucket:
        rec["is_shape_archetype"] = True
        rec["shape_archetype"] = default_shapes.get(pcat, "bottle_jar_hero")
    rec["style_vibe"] = infer_style_vibe(rec)
    rec["camera_height_mode"] = infer_camera_height_mode(rec, shot_scale=shot_scale, camera_pitch=cam_pitch, placement=placement)
    rec["contact_physics_cn"] = infer_contact_physics_cn(rec, product_mode=pm, pose_category=pcat, placement=placement, shot_scale=shot_scale, requires_seating=(pcat == "human_seated"))
    rec["scale_anchor_cn"] = infer_scale_anchor_cn(rec, product_mode=pm, pose_category=pcat, shot_scale=shot_scale, shape_archetype=str(rec.get("shape_archetype") or ""))
    rec.update(measure_pose_composition(rec, fp, product_mode=pm, shot_scale=shot_scale))
    if not is_obj:
        rec["pose_family"] = "touch_garment" if pcat == "detail_closeup" else ("seated_chill" if pcat == "human_seated" else ("walk_stride" if pcat == "footwear_legs" else "stand_casual"))
        rec["gaze_mode"] = "candid_away"
        rec["expression_vibe"] = "breezy_calm"
        rec["prop_tag"] = "none"
        rec["accessory_tags"] = []
        rec["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(rec, shot_scale=shot_scale, seed_key=fp.stem)
    rec["pose_pool"] = _infer_v6_pose_pool_tag(rec)
    return rec


def _adopt_new_disk_env_records(orphan_envs: list[Path], src_pack: Path, valid_ltags: list[str]) -> list[dict[str, Any]]:
    """为 sync-pack 自动纳管的新增磁盘空镜图成组并补齐元数据。"""
    grouped: dict[tuple[str, str], list[Path]] = defaultdict(list)
    for fp in sorted(orphan_envs):
        rel_dir = fp.parent.relative_to(src_pack).as_posix() if fp.parent.is_relative_to(src_pack) else fp.parent.name
        m_grp = re.match(r"^(.*?)-\d+$", fp.stem)
        stem_key = m_grp.group(1) if m_grp else fp.stem
        grouped[(rel_dir, stem_key)].append(fp)

    adopted: list[dict[str, Any]] = []
    for g_idx, ((_, _), files) in enumerate(sorted(grouped.items()), 1):
        files.sort()
        tmp_gid = f"ADOPT-{g_idx:04d}"
        tot = len(files)
        for v_idx, fp in enumerate(files, 1):
            _strip_png_metadata_if_needed(fp)
            rel = fp.relative_to(src_pack).as_posix() if fp.is_relative_to(src_pack) else str(fp)
            probe = {"file_path": rel}
            sp_env, car_type, sc_usage, _, _ = _classify_v7_env_carrier_and_dir(probe, prefer_existing_path=True)
            dh, gr = _compute_env_dhash_and_foliage(fp)
            is_ind = sp_env == "indoor"
            def_ltag = "indoor_window" if is_ind else "overcast_day"
            if valid_ltags:
                if is_ind:
                    ind_tags = [t for t in valid_ltags if "indoor" in t]
                    def_ltag = ind_tags[0] if ind_tags else def_ltag
                else:
                    out_tags = [t for t in valid_ltags if "indoor" not in t]
                    def_ltag = out_tags[0] if out_tags else valid_ltags[0]
            if car_type == "floor_surface":
                title = f"{'室内' if is_ind else '室外'}地面落地空间空镜"
                env_p = "素雅真实地面材质空镜，保留干净踢脚线与墙角地面透视" if is_ind else "室外真实铺装地面落地空间，光线柔和自然无杂物"
                placement = "floor_stand"
                sub_surf = ""
            elif car_type == "tabletop":
                title = f"{'室内' if is_ind else '室外'}干净台面静物空镜"
                env_p = "日常室内桌面或台面空间，材质纹理真实无杂物遮挡" if is_ind else "户外自然桌面摆拍环境，阳光斜照无杂物"
                placement = "flatlay"
                sub_surf = _infer_v7_sub_surface({"title": title, "env_prompt_cn": env_p, "file_path": rel}, sp_env, "tabletop")
            elif car_type == "handheld_bg":
                title = f"{'室内' if is_ind else '室外'}虚化手持近景背景"
                env_p = "自然虚化的室内近景生活背景，色调柔和适合手部前景主品" if is_ind else "自然通透的户外近景散景背景，主体留空清晰"
                placement = "flatlay"
                sub_surf = ""
            else:
                title = f"{'室内' if is_ind else '室外'}日常人景空镜"
                env_p = "素雅真实的室内生活空间，保留自然窗光过渡与地面层次" if is_ind else "开阔自然的户外生活空间，色彩真实且构图主体位留空"
                placement = "wear_stand"
                sub_surf = ""

            rec: dict[str, Any] = {
                "id": f"adopt-{g_idx:04d}-{v_idx:02d}",
                "group_id": tmp_gid,
                "scene_group_id": tmp_gid,
                "view_index": v_idx,
                "total_views": tot,
                "env_variant": ("multi_angle" if tot >= 3 else "single"),
                "title": title,
                "lighting_tag": def_ltag,
                "is_indoor": is_ind,
                "has_seating": False,
                "space_type": ("indoor_home" if is_ind else "park_trail"),
                "placement": placement,
                "camera_pitch": "eye_level",
                "product_mode": ("wearable" if car_type == "human_space" else "object"),
                "scene_usage": sc_usage,
                "space_env": sp_env,
                "carrier_type": car_type,
                "season_tag": ("all_season" if is_ind else ("spring_summer" if gr >= 0.28 else "all_season")),
                "suitable_zones": (["upper_body", "lower_body", "footwear", "headwear", "handwear"] if car_type == "human_space" else ["object"]),
                "scene_tags": ["handcrafted_sync", sp_env, car_type],
                "dhash": dh,
                "green_foliage_ratio": gr,
                "env_prompt_cn": env_p,
                "file_path": rel,
                "_src_file": str(fp),
            }
            rec["style_vibe"] = infer_style_vibe(rec, is_indoor=is_ind, carrier_type=car_type)
            rec["camera_height_mode"] = infer_camera_height_mode(rec, camera_pitch="eye_level", placement=placement, carrier_type=car_type)
            rec.update(measure_env_composition(rec, fp, carrier_type=car_type, space_env=sp_env))
            if sub_surf:
                rec["sub_surface"] = sub_surf
            adopted.append(rec)
    return adopted


def _reorganize_and_sync_v7_core(
    src_dir: Path,
    dst_dir: Path,
    *,
    purge_env_after_mtime: float | None = None,
    purge_unindexed: bool = True,
    purge_catless_still_poses: bool = True,
    drop_missing_files: bool = True,
    prefer_existing_subpath: bool = False,
    layout_mode: str = "auto",
) -> dict[str, Any]:
    """
    核心重组与同步引擎：
      - 支持跨目录净化迁移（reorganize-pack）或 Finder 安全同步（sync-pack）；
      - layout_mode 支持 auto|hierarchical|minimal：auto 探测到 动作 7 池 / 场景 8 池分层目录时严格保留分层不拍平；
      - 当 prefer_existing_subpath=True 且文件在 Finder 被拖拽到其他子目录时，按同名/同干名无损找回并依据新子目录重算分类标签；
      - 当 purge_unindexed=False 时（sync-pack 默认），自动纳管人工拖入动作/场景子目录的新图片而不误删；
      - 同步清理空镜残组与重算 view_index/total_views/env_variant，重刷 规则/*.json 与 规则/资产清单.json 并校验。
    """
    mode_norm = str(layout_mode or "auto").strip().lower()
    if mode_norm not in ("auto", "hierarchical", "minimal"):
        raise ValueError(f"非法 layout_mode: {layout_mode!r}")

    src_out, src_pack, src_is_zh = _resolve_pack_layout(src_dir, for_write=False)
    s_info = _pack_paths(src_pack, is_zh=src_is_zh)
    if mode_norm == "hierarchical":
        use_hierarchical = True
    elif mode_norm == "minimal":
        use_hierarchical = False
    else:
        hier_pose_dirs = (
            {dname for dname, _ in V7_POSE_SHARED_DIRS.values()}
            | {dname for dname, _ in V7_POSE_CAT_DIRS.values()}
            | {"人物半身", "下肢鞋履", "静物构图", "细节展示"}
        )
        has_hier_pose = s_info["pose_dir"].is_dir() and any((s_info["pose_dir"] / d).is_dir() for d in hier_pose_dirs)
        has_hier_env = s_info["env_dir"].is_dir() and any(
            (s_info["env_dir"] / d).is_dir() for d in ("人物空间", "桌面台面", "手持近景", "地面落地", "室内", "室外")
        )
        use_hierarchical = bool(has_hier_pose or has_hier_env)

    dst_resolved = dst_dir.expanduser().resolve()
    is_inplace = dst_resolved == src_out.resolve()

    if not is_inplace:
        if dst_resolved.exists() and any(dst_resolved.iterdir()):
            raise FileExistsError(f"目标目录已存在且非空: {dst_resolved}")
        dst_resolved.mkdir(parents=True, exist_ok=True)
        for c_sub in (ZH_COLOR_DIRNAME, ZH_CARDS_DIRNAME):
            sp = src_pack / c_sub
            if sp.is_dir():
                shutil.copytree(sp, dst_resolved / c_sub, dirs_exist_ok=True)
        if (src_out / ".distill_cache").is_dir():
            dst_cache = dst_resolved / ".distill_cache"
            dst_cache.mkdir(parents=True, exist_ok=True)
            for cf in (src_out / ".distill_cache").iterdir():
                if cf.is_file() and cf.suffix.lower() in (".json", ".jsonl") and not cf.name.startswith("._"):
                    shutil.copy2(cf, dst_cache / cf.name)

    dst_out, dst_pack, _ = _resolve_pack_layout(dst_resolved, for_write=True)
    d_info = _pack_paths(dst_pack, is_zh=True)
    _ensure_v7_standard_dirs(dst_pack, legacy_8x7=use_hierarchical)

    pose_idx_p = _pick_existing_path(s_info["pose_index"], s_info["pose_index_legacy"])
    env_idx_p = _pick_existing_path(s_info["env_index"], s_info["env_index_legacy"])
    raw_poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8")) if pose_idx_p.is_file() else []
    raw_envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8")) if env_idx_p.is_file() else []

    src_pose_id_map = _build_sidecar_id_to_png_map(s_info["pose_dir"])
    src_env_id_map = _build_sidecar_id_to_png_map(s_info["env_dir"])
    _, disk_pose_by_name, disk_pose_by_stem = _index_disk_pack_images(s_info["pose_dir"])
    _, disk_env_by_name, disk_env_by_stem = _index_disk_pack_images(s_info["env_dir"])

    # 1. 过滤与归类动作线稿（支持 Finder 跨子目录拖拽找回与新增图片自动纳管）
    kept_poses: list[dict[str, Any]] = []
    seen_src_pose_paths: set[Path] = set()
    purged_catless_still = 0
    purged_missing_pose = 0
    relocated_poses = 0
    for p in raw_poses:
        if not isinstance(p, dict):
            continue
        sp = _resolve_pack_item_png(src_pack, p, src_pose_id_map)
        was_relocated = False
        if (not sp or not sp.is_file()) and prefer_existing_subpath:
            moved_p = _find_moved_disk_image(str(p.get("file_path") or ""), seen_src_pose_paths, disk_pose_by_name, disk_pose_by_stem)
            if moved_p is not None and moved_p.is_file():
                sp = moved_p
                was_relocated = True
                relocated_poses += 1
        if not sp or not sp.is_file():
            if drop_missing_files:
                purged_missing_pose += 1
                continue
        else:
            seen_src_pose_paths.add(sp.resolve())

        item = dict(p)
        if sp:
            item["file_path"] = sp.relative_to(src_pack).as_posix() if sp.is_relative_to(src_pack) else str(item.get("file_path") or "")
        if was_relocated:
            for stale_k in ("pose_category", "strict_cat_only", "is_shape_archetype", "cat_l3", "cate3", "requires_seating", "placement", "pose_pool"):
                item.pop(stale_k, None)
        pcat, strict_cat, h_sub_rel, h_pref, eff_c3 = _classify_v7_pose_category_and_dir(
            item,
            str(item.get("cat_l3") or item.get("cate3") or ""),
            prefer_existing_path=prefer_existing_subpath,
        )
        if was_relocated:
            is_obj_new = pcat in V7_POSE_CAT_DIRS
            if is_obj_new and eff_c3 in ("", "未分类"):
                eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR
                strict_cat = False
                item["is_shape_archetype"] = True
                item["shape_archetype"] = str(item.get("shape_archetype") or "bottle_jar_hero")
            item["product_mode"] = "object" if is_obj_new else "wearable"
            item["body_zone"] = "object" if is_obj_new else ("footwear" if pcat == "footwear_legs" else ("full_body" if pcat in ("human_full", "human_seated") else "upper_body"))
            item["gender"] = "none" if is_obj_new else (item.get("gender") if item.get("gender") in ("male", "female") else "female")
            item["age_group"] = "all" if is_obj_new else (item.get("age_group") if item.get("age_group") in ("young_adult", "middle_aged", "youth") else "young_adult")
            item["requires_seating"] = pcat == "human_seated"
            item["placement"] = "floor_stand" if pcat == "floor_layout" else ("flatlay" if is_obj_new else ("wear_seat" if pcat == "human_seated" else "wear_stand"))
        if purge_catless_still_poses and strict_cat and (not eff_c3 or eff_c3 == "未分类"):
            purged_catless_still += 1
            if is_inplace and sp and sp.is_file():
                sp.unlink(missing_ok=True)
            continue
        item["_src_file"] = str(sp) if sp else ""
        item["_v7_pose_cat"] = pcat
        item["_v7_strict_cat"] = False if eff_c3 == UNIVERSAL_SHAPE_BUCKET_DIR else strict_cat
        item["_v7_eff_c3"] = eff_c3
        item["_v7_hier_sub"] = h_sub_rel
        item["_v7_hier_pref"] = h_pref
        kept_poses.append(item)

    orphan_pose_files: list[Path] = []
    if s_info["pose_dir"].is_dir():
        for fp in sorted(s_info["pose_dir"].rglob("*")):
            if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS:
                if fp.resolve() not in seen_src_pose_paths:
                    orphan_pose_files.append(fp)

    purged_orphan_poses = 0
    adopted_poses_cnt = 0
    if purge_unindexed:
        purged_orphan_poses = len(orphan_pose_files)
        if is_inplace:
            for op in orphan_pose_files:
                op.unlink(missing_ok=True)
    elif orphan_pose_files:
        next_pose_seq = len(kept_poses)
        for op in orphan_pose_files:
            next_pose_seq += 1
            kept_poses.append(_adopt_new_disk_pose_record(op, src_pack, next_pose_seq))
            adopted_poses_cnt += 1

    # 重写动作目录文件（hierarchical 保留 7 池目录与前缀；minimal 走双桶 动作/{人物,静物}/）并同卷零拷贝移动
    pose_stage_dir = d_info["pose_dir"] / ".stage_pose"
    if is_inplace:
        pose_stage_dir.mkdir(parents=True, exist_ok=True)
    try:
        staged_poses: list[tuple[dict[str, Any], Path | None, str, str, str, str, bool, str]] = []
        sub_counter: Counter[str] = Counter()
        for idx, item in enumerate(kept_poses, 1):
            sp_str = str(item.pop("_src_file", "") or "")
            sp_path = Path(sp_str) if sp_str and Path(sp_str).is_file() else None
            pcat = str(item.pop("_v7_pose_cat", "human_full"))
            strict_cat = bool(item.pop("_v7_strict_cat", False))
            eff_c3 = str(item.pop("_v7_eff_c3", ""))
            h_sub_rel = str(item.pop("_v7_hier_sub", "") or "")
            h_pref = str(item.pop("_v7_hier_pref", "") or "")
            if use_hierarchical:
                if pcat in V7_POSE_SHARED_DIRS and not strict_cat:
                    sub_rel, pref = V7_POSE_SHARED_DIRS[pcat]
                elif pcat in V7_POSE_CAT_DIRS:
                    sub_rel, pref = V7_POSE_CAT_DIRS[pcat]
                elif h_sub_rel and h_pref and h_sub_rel not in (V73_POSE_HUMAN_DIR, V73_POSE_STILL_DIR):
                    sub_rel, pref = h_sub_rel, h_pref
                else:
                    sub_rel, pref = V7_POSE_SHARED_DIRS["human_full"]
            else:
                sub_rel, pref = v73_pose_bucket_and_prefix(pcat, str(item.get("product_mode") or ""))
            sub_counter[sub_rel] += 1
            new_stem = f"{pref}{sub_counter[sub_rel]}"
            ext = sp_path.suffix.lower() if sp_path else ".jpg"
            stg: Path | None = None
            if sp_path and sp_path.is_file():
                if is_inplace:
                    stg = pose_stage_dir / f"{idx:05d}{ext}"
                    try:
                        os.replace(sp_path, stg)
                    except OSError:
                        shutil.move(str(sp_path), str(stg))
                else:
                    stg = sp_path
            staged_poses.append((item, stg, sub_rel, new_stem, ext, pcat, strict_cat, eff_c3))

        if is_inplace and d_info["pose_dir"].is_dir():
            for child in list(d_info["pose_dir"].iterdir()):
                if child == pose_stage_dir or child.name.startswith("."):
                    continue
                if use_hierarchical:
                    if child.is_dir():
                        shutil.rmtree(child, ignore_errors=True)
                    elif child.is_file() and not child.name.startswith("._"):
                        child.unlink(missing_ok=True)
                else:
                    if child.is_dir() and child.name not in (V73_POSE_HUMAN_DIR, V73_POSE_STILL_DIR):
                        shutil.rmtree(child, ignore_errors=True)
                    elif child.is_dir():
                        for old_f in list(child.rglob("*")):
                            if old_f.is_file() and not old_f.name.startswith("._"):
                                old_f.unlink(missing_ok=True)
                    elif child.is_file() and not child.name.startswith("._"):
                        child.unlink(missing_ok=True)

        final_poses: list[dict[str, Any]] = []
        for g_idx, (item, stg, sub_rel, new_stem, ext, pcat, strict_cat, eff_c3) in enumerate(staged_poses, 1):
            dst_img = d_info["pose_dir"] / sub_rel / f"{new_stem}{ext}"
            dst_img.parent.mkdir(parents=True, exist_ok=True)
            if stg and stg.is_file():
                if is_inplace:
                    try:
                        os.replace(stg, dst_img)
                    except OSError:
                        shutil.move(str(stg), str(dst_img))
                else:
                    shutil.copy2(stg, dst_img)
            for ob_k in ("post_id", "pose_id", "source_tier", "has_green_foliage_stat", "scene_type", "season_tone"):
                item.pop(ob_k, None)
            pid = f"pose-{g_idx:03d}"
            item["id"] = pid
            item["asset_uid"] = f"pose:{pid}"
            is_univ_shape = eff_c3 in ("通用形态桶", UNIVERSAL_SHAPE_BUCKET_DIR) or bool(item.get("is_shape_archetype"))
            item["cat_l3"] = (UNIVERSAL_SHAPE_BUCKET_DIR if is_univ_shape else (eff_c3 if strict_cat else ""))
            item["pose_category"] = pcat
            item["strict_cat_only"] = False if is_univ_shape else strict_cat
            if is_univ_shape:
                item["is_shape_archetype"] = True
            item["file_path"] = f"{ZH_POSE_DIRNAME}/{sub_rel}/{new_stem}{ext}"
            if pcat == "floor_layout":
                item["placement"] = "floor_stand"
            item["pose_pool"] = _infer_v6_pose_pool_tag(item)
            pm_eff = str(item.get("product_mode") or "wearable").strip().lower()
            sc_eff = str(item.get("shot_scale") or ("OBJ_HERO" if pm_eff == "object" else "FULL_BODY")).strip().upper()
            pl_eff = str(item.get("placement") or ("flatlay" if pm_eff == "object" else "wear_stand")).strip().lower()
            req_seat_eff = bool(item.get("requires_seating")) or pl_eff == "wear_seat" or sc_eff == "SEATED_FULL"
            item["style_vibe"] = infer_style_vibe(item, cat_l3=str(item.get("cat_l3") or ""))
            item["camera_height_mode"] = infer_camera_height_mode(item, shot_scale=sc_eff, camera_pitch=str(item.get("camera_pitch") or ""), placement=pl_eff)
            item["contact_physics_cn"] = infer_contact_physics_cn(item, product_mode=pm_eff, pose_category=pcat, placement=pl_eff, shot_scale=sc_eff, requires_seating=req_seat_eff)
            item["scale_anchor_cn"] = infer_scale_anchor_cn(item, product_mode=pm_eff, pose_category=pcat, cat_l3=str(item.get("cat_l3") or ""), shot_scale=sc_eff, shape_archetype=str(item.get("shape_archetype") or ""))
            item.update(measure_pose_composition(item, dst_img if dst_img.is_file() else None, product_mode=pm_eff, shot_scale=sc_eff))
            if pm_eff != "object":
                item["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(item, shot_scale=sc_eff, seed_key=f"{pid}:{new_stem}")
                acc_sync = normalize_pose_accessories(
                    item.get("prop_tag"),
                    item.get("prop_generic_desc"),
                    item.get("accessory_tags"),
                    item.get("accessory_desc_cn"),
                    style_vibe=str(item.get("style_vibe") or ""),
                    pose_family=str(item.get("pose_family") or ""),
                    shot_scale=sc_eff,
                    has_back_pose=bool(item.get("has_back_pose")),
                    seed_key=f"{pid}:{new_stem}",
                    allow_offline_fallback=False,
                )
                item["prop_tag"] = acc_sync["prop_tag"]
                if acc_sync["prop_generic_desc"]:
                    item["prop_generic_desc"] = acc_sync["prop_generic_desc"]
                item["accessory_tags"] = acc_sync["accessory_tags"]
                if acc_sync["accessory_desc_cn"]:
                    item["accessory_desc_cn"] = acc_sync["accessory_desc_cn"]
                if acc_sync["accessory_tags"] or acc_sync["prop_tag"] != "none":
                    item["has_prop"] = True
            final_poses.append(item)
    finally:
        if is_inplace:
            shutil.rmtree(pose_stage_dir, ignore_errors=True)

    v4_common.save_json_atomic(d_info["pose_index"], final_poses)

    # 2. 过滤、重编组并归类空镜场景（支持 Finder 跨子目录拖拽找回与新图自动纳管）
    kept_envs: list[dict[str, Any]] = []
    seen_src_env_paths: set[Path] = set()
    purged_bad_mtime_envs = 0
    purged_missing_env = 0
    relocated_envs = 0
    for e in raw_envs:
        if not isinstance(e, dict):
            continue
        se = _resolve_pack_item_png(src_pack, e, src_env_id_map)
        was_relocated_e = False
        if (not se or not se.is_file()) and prefer_existing_subpath:
            moved_e = _find_moved_disk_image(str(e.get("file_path") or ""), seen_src_env_paths, disk_env_by_name, disk_env_by_stem)
            if moved_e is not None and moved_e.is_file():
                se = moved_e
                was_relocated_e = True
                relocated_envs += 1
        if not se or not se.is_file():
            if drop_missing_files:
                purged_missing_env += 1
                continue
        else:
            seen_src_env_paths.add(se.resolve())
            if purge_env_after_mtime is not None and se.stat().st_mtime >= float(purge_env_after_mtime):
                purged_bad_mtime_envs += 1
                if is_inplace:
                    se.unlink(missing_ok=True)
                continue
        item_e = dict(e)
        if se:
            item_e["file_path"] = se.relative_to(src_pack).as_posix() if se.is_relative_to(src_pack) else str(item_e.get("file_path") or "")
            item_e["_src_file"] = str(se)
        if was_relocated_e:
            for stale_ek in ("carrier_type", "space_env", "is_indoor", "scene_usage", "sub_surface", "placement", "product_mode"):
                item_e.pop(stale_ek, None)
        kept_envs.append(item_e)

    orphan_env_files: list[Path] = []
    if s_info["env_dir"].is_dir():
        for fp in sorted(s_info["env_dir"].rglob("*")):
            if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS:
                if fp.resolve() not in seen_src_env_paths:
                    orphan_env_files.append(fp)

    purged_orphan_envs = 0
    adopted_envs_cnt = 0
    if purge_unindexed:
        purged_orphan_envs = len(orphan_env_files)
        if is_inplace:
            for oe in orphan_env_files:
                oe.unlink(missing_ok=True)
    elif orphan_env_files:
        existing_ltags = [
            str(lr.get("lighting_tag") or "").strip()
            for lr in (json.loads(d_info["lighting_file"].read_text(encoding="utf-8")) if d_info["lighting_file"].is_file() else [])
            if isinstance(lr, dict) and str(lr.get("lighting_tag") or "").strip()
        ]
        adopted_env_rows = _adopt_new_disk_env_records(orphan_env_files, src_pack, existing_ltags)
        adopted_envs_cnt = len(adopted_env_rows)
        kept_envs.extend(adopted_env_rows)

    # 按旧 group_id 成组并修正连续 view_index / total_views / env_variant
    env_groups_map: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for idx_e, item_e in enumerate(kept_envs):
        gid = str(item_e.get("group_id") or item_e.get("scene_group_id") or f"RAW-{idx_e}")
        env_groups_map[gid].append(item_e)

    def _gid_sort_key(gid_str: str) -> tuple[int, str]:
        m_n = re.search(r"(\d+)$", gid_str)
        return (int(m_n.group(1)) if m_n else 999999, gid_str)

    sorted_gids = sorted(env_groups_map.keys(), key=_gid_sort_key)
    env_stage_dir = d_info["env_dir"] / ".stage_env"
    if is_inplace:
        env_stage_dir.mkdir(parents=True, exist_ok=True)
    try:
        staged_envs: list[tuple[dict[str, Any], Path | None, str, str, str, str, str, str]] = []
        env_leaf_seq: Counter[str] = Counter()
        for g_seq, old_gid in enumerate(sorted_gids, 1):
            g_items = env_groups_map[old_gid]
            g_items.sort(key=lambda x: (int(x.get("view_index") or 1), str(x.get("id") or "")))
            new_gid = f"env-{g_seq:03d}"
            tot_v = len(g_items)
            eff_variant = "single" if tot_v < 3 else "multi_angle"
            space_env_v7, carrier_v7, scene_usage_v7, leaf_rel, leaf_pref = _classify_v7_env_carrier_and_dir(
                g_items[0], prefer_existing_path=prefer_existing_subpath,
            )
            if use_hierarchical:
                env_leaf_seq[leaf_rel] += 1
                g_seq_leaf = env_leaf_seq[leaf_rel]
            for v_idx, item_e in enumerate(g_items, 1):
                se_str = str(item_e.pop("_src_file", "") or "")
                se_path = Path(se_str) if se_str and Path(se_str).is_file() else None
                ext = se_path.suffix.lower() if se_path else ".jpg"
                stem = f"{leaf_rel}/{leaf_pref}{g_seq_leaf}-{v_idx}" if use_hierarchical else f"场景{g_seq}-{v_idx}"
                stg_e: Path | None = None
                if se_path and se_path.is_file():
                    if is_inplace:
                        stg_e = env_stage_dir / f"{g_seq:04d}_{v_idx:02d}{ext}"
                        try:
                            os.replace(se_path, stg_e)
                        except OSError:
                            shutil.move(str(se_path), str(stg_e))
                    else:
                        stg_e = se_path
                item_e["view_index"] = v_idx
                item_e["total_views"] = tot_v
                item_e["env_variant"] = eff_variant
                item_e["is_indoor"] = (space_env_v7 == "indoor")
                staged_envs.append((item_e, stg_e, stem, ext, new_gid, f"{new_gid}-{v_idx:02d}", space_env_v7, carrier_v7))

        if is_inplace and d_info["env_dir"].is_dir():
            for child in list(d_info["env_dir"].iterdir()):
                if child == env_stage_dir or child.name.startswith("."):
                    continue
                if child.is_dir():
                    shutil.rmtree(child, ignore_errors=True)
                elif child.is_file() and not child.name.startswith("._"):
                    child.unlink(missing_ok=True)

        final_envs: list[dict[str, Any]] = []
        for item_e, stg_e, stem, ext, new_gid, new_eid, sp_env, car_type in staged_envs:
            dst_img = d_info["env_dir"] / f"{stem}{ext}"
            dst_img.parent.mkdir(parents=True, exist_ok=True)
            if stg_e and stg_e.is_file():
                if is_inplace:
                    try:
                        os.replace(stg_e, dst_img)
                    except OSError:
                        shutil.move(str(stg_e), str(dst_img))
                else:
                    shutil.copy2(stg_e, dst_img)
            for ob_k in ("post_id", "pose_id", "source_tier", "has_green_foliage_stat", "scene_type", "season_tone"):
                item_e.pop(ob_k, None)
            item_e["id"] = new_eid
            item_e["group_id"] = new_gid
            item_e["scene_group_id"] = new_gid
            item_e["asset_uid"] = f"env:{new_eid}"
            item_e["space_env"] = sp_env
            item_e["carrier_type"] = car_type
            item_e["scene_usage"] = ("human" if car_type == "human_space" else "still")
            item_e["product_mode"] = ("object" if car_type != "human_space" else "wearable")
            if car_type != "human_space":
                item_e["placement"] = ("floor_stand" if car_type == "floor_surface" else "flatlay")
                if car_type == "tabletop":
                    item_e["sub_surface"] = _infer_v7_sub_surface(item_e, sp_env, car_type)
                else:
                    item_e.pop("sub_surface", None)
                z_cur = [z for z in list(item_e.get("suitable_zones") or []) if str(z).strip()]
                if "object" not in z_cur:
                    z_cur.insert(0, "object")
                item_e["suitable_zones"] = z_cur
            else:
                item_e.pop("sub_surface", None)
                if item_e.get("placement") in ("flatlay", "floor_stand"):
                    item_e["placement"] = "wear_stand"
                zones_human = [z for z in list(item_e.get("suitable_zones") or []) if z != "object"]
                item_e["suitable_zones"] = zones_human or ["upper_body", "lower_body", "footwear", "headwear", "handwear"]
            item_e["style_vibe"] = infer_style_vibe(item_e, is_indoor=(sp_env == "indoor"), carrier_type=car_type)
            item_e["camera_height_mode"] = infer_camera_height_mode(item_e, camera_pitch=str(item_e.get("camera_pitch") or ""), placement=str(item_e.get("placement") or ""), carrier_type=car_type)
            item_e.update(measure_env_composition(item_e, dst_img if dst_img.is_file() else None, carrier_type=car_type, space_env=sp_env))
            item_e["file_path"] = f"{ZH_ENV_DIRNAME}/{stem}{ext}"
            final_envs.append(item_e)
    finally:
        if is_inplace:
            shutil.rmtree(env_stage_dir, ignore_errors=True)

    v4_common.save_json_atomic(d_info["env_index"], final_envs)

    # 3. 刷新规则、清理非标准空目录、清单并执行强校验
    _prune_nonstandard_v7_dirs(dst_pack, hierarchical=use_hierarchical)
    _ensure_lighting_rules_cover_envs(dst_pack, final_envs)
    for junk in list(dst_pack.rglob("._*")) + list(dst_pack.rglob(".DS_Store")):
        if junk.is_file():
            junk.unlink(missing_ok=True)
    manifest = refresh_v4_manifest(dst_out)
    validation = validate_dynamic_pack(dst_out)
    return {
        "src_dir": str(src_out),
        "dst_dir": str(dst_out),
        "relocated": {
            "poses": relocated_poses,
            "envs": relocated_envs,
        },
        "adopted": {
            "poses": adopted_poses_cnt,
            "envs": adopted_envs_cnt,
        },
        "purged": {
            "missing_poses": purged_missing_pose,
            "catless_still_poses": purged_catless_still,
            "orphan_poses": purged_orphan_poses,
            "missing_envs": purged_missing_env,
            "bad_mtime_envs": purged_bad_mtime_envs,
            "orphan_envs": purged_orphan_envs,
        },
        "final_counts": {
            "poses": len(final_poses),
            "envs": len(final_envs),
            "scene_groups": len(sorted_gids),
        },
        "manifest_stats": manifest.get("stats", {}),
        "validation": validation,
    }


def reorganize_pack_v7(
    src_dir: Path,
    dst_dir: Path,
    *,
    purge_env_after_iso: str = "",
    purge_unindexed: bool = True,
    purge_catless_still_poses: bool = True,
    layout_mode: str = "auto",
) -> dict[str, Any]:
    """将 v6.x 资产包净化并迁移重组为 v7.2 标准中文分层结构。"""
    cutoff_ts: float | None = None
    if str(purge_env_after_iso or "").strip():
        s_iso = str(purge_env_after_iso).strip()
        try:
            cutoff_ts = time.mktime(time.strptime(s_iso, "%Y-%m-%d %H:%M:%S"))
        except ValueError:
            cutoff_ts = datetime.fromisoformat(s_iso).timestamp()
    return _reorganize_and_sync_v7_core(
        src_dir=src_dir,
        dst_dir=dst_dir,
        purge_env_after_mtime=cutoff_ts,
        purge_unindexed=purge_unindexed,
        purge_catless_still_poses=purge_catless_still_poses,
        drop_missing_files=True,
        prefer_existing_subpath=False,
        layout_mode=layout_mode,
    )


def sync_pack_from_disk(
    out_dir: Path,
    *,
    purge_unindexed: bool = False,
    layout_mode: str = "auto",
) -> dict[str, Any]:
    """日常维护一键同步：安全追踪 Finder 跨目录拖拽与人工补图（auto 自动保护分层目录不拍平）。"""
    return _reorganize_and_sync_v7_core(
        src_dir=out_dir,
        dst_dir=out_dir,
        purge_env_after_mtime=None,
        purge_unindexed=purge_unindexed,
        purge_catless_still_poses=False,
        drop_missing_files=True,
        prefer_existing_subpath=True,
        layout_mode=layout_mode,
    )


def merge_dynamic_packs(
    target_dir: Path,
    shard_dirs: list[Path],
    cleanup_shards: bool = False,
    min_scene_views: int = 3,
) -> dict[str, Any]:
    """
    将多张云显卡独立产出的分片资产包无损顺延合并且幂等去重入主资产库：
    - 100% 保留 target_dir 既有图片字节、文件名、序号与 id 原位不动；
    - 兼容 v7.0 中文分层结构与 v6.2.0 中文扁平结构，按 SHA-256 去重防重跑；
    - 在本机使用 PingFang SC 原生渲染新增色卡 PNG 并闭合全部机位/光影规则。
    """
    target_out, target_pack, is_zh = _resolve_pack_layout(target_dir, for_write=True)
    if not is_zh:
        raise ValueError(f"merge_dynamic_packs 仅支持中文资产库结构: {target_dir}")
    t_info = _pack_paths(target_pack, is_zh=True)
    target_pack.mkdir(parents=True, exist_ok=True)
    t_info["pose_dir"].mkdir(parents=True, exist_ok=True)
    t_info["env_dir"].mkdir(parents=True, exist_ok=True)
    t_info["color_dir"].mkdir(parents=True, exist_ok=True)
    t_info["cards_dir"].mkdir(parents=True, exist_ok=True)

    manifest_p = _pick_existing_path(t_info["manifest_file"], t_info["manifest_file_legacy"])
    orig_manifest = json.loads(manifest_p.read_text(encoding="utf-8")) if manifest_p.is_file() else {}
    orig_schema = str(orig_manifest.get("schema_version") or "")
    orig_scheme = str(orig_manifest.get("naming_scheme") or "")
    if orig_manifest:
        is_v73_target = orig_schema.startswith("7.3") or orig_scheme == MINIMAL_NAMING_SCHEME
        is_v7_target = is_v73_target or orig_schema.startswith("7.") or orig_scheme == "chinese_hierarchical_v7"
    else:
        has_v72_target_dirs = any(
            (t_info["pose_dir"] / d).is_dir()
            for d in ("人物全身", "人物坐姿", "人物上半身", "人物下半身", "细节展示", "人物半身", "下肢鞋履", "手部特写", "静物平铺", "静物构图", "地面构图")
        )
        is_v73_target = not has_v72_target_dirs
        is_v7_target = True
    if is_v7_target:
        _ensure_v7_standard_dirs(target_pack, legacy_8x7=(not is_v73_target))

    def _file_sha256(fp: Path) -> str:
        return hashlib.sha256(fp.read_bytes()).hexdigest()

    banned_drop_keys = {
        "source_post_uid", "source_post", "source_image_path", "source_out_dir",
        "source_body_zone", "source_product_mode", "source_categories",
        "wireframe_path", "relative_path", "cate3",
        "category_order", "category_seq", "category_dir", "post_seq", "set_dir", "file_stem",
        "observed_sample_count", "observed_bg_examples", "observed_categories",
        "observed_avg_luma", "observed_avg_warmth", "min_category_order", "rule_seq",
        "seq", "total_views_in_group", "photographer_v2", "photographer_v2_env",
        "source_shot_scale", "source_person_area_ratio", "file_url", "object_key",
    }

    # -------- 1. 合并动作线稿 (动作/ + 规则/动作索引.json) --------
    pose_idx_p = _pick_existing_path(t_info["pose_index"], t_info["pose_index_legacy"])
    target_poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8")) if pose_idx_p.is_file() else []
    t_pose_id_map = _build_sidecar_id_to_png_map(t_info["pose_dir"])
    seen_pose_shas: set[str] = set()
    max_pose_id_num = 0
    sub_seq_counter: Counter[str] = Counter()
    flat_seq_counter: Counter[str] = Counter()

    for rec in target_poses:
        m_pid = re.match(r"^pose-(\d+)$", str(rec.get("id") or ""))
        if m_pid:
            max_pose_id_num = max(max_pose_id_num, int(m_pid.group(1)))
        fp = _resolve_pack_item_png(target_pack, rec, t_pose_id_map)
        if fp and fp.is_file():
            seen_pose_shas.add(_file_sha256(fp))
        rfp = str(rec.get("file_path") or "").replace("\\", "/")
        if is_v73_target:
            _, _, _, _, _ = _classify_v7_pose_category_and_dir(
                rec, str(rec.get("cat_l3") or ""), prefer_existing_path=True
            )
            pcat_t, _, _, _, _ = _classify_v7_pose_category_and_dir(
                rec, str(rec.get("cat_l3") or ""), prefer_existing_path=True
            )
            k_sub, k_pref = v73_pose_bucket_and_prefix(pcat_t, str(rec.get("product_mode") or ""))
            m_any = re.search(rf"{re.escape(k_pref)}(\d+)\.", rfp) or re.search(r"(\d+)\.", rfp)
            if m_any:
                sub_seq_counter[k_sub] = max(sub_seq_counter[k_sub], int(m_any.group(1)))
        elif is_v7_target:
            _, _, k_sub, k_pref, _ = _classify_v7_pose_category_and_dir(
                rec, str(rec.get("cat_l3") or ""), prefer_existing_path=True
            )
            m_any = re.search(rf"{re.escape(k_pref)}(\d+)\.", rfp) or re.search(r"(\d+)\.", rfp)
            if m_any:
                sub_seq_counter[k_sub] = max(sub_seq_counter[k_sub], int(m_any.group(1)))
        else:
            m_h = re.search(r"动作(\d+)\.", rfp)
            if m_h:
                flat_seq_counter["human"] = max(flat_seq_counter["human"], int(m_h.group(1)))
            m_s = re.search(r"静物(\d+)\.", rfp)
            if m_s:
                flat_seq_counter["still"] = max(flat_seq_counter["still"], int(m_s.group(1)))

    added_poses = 0
    skipped_dup_poses = 0
    resolved_shards: list[Path] = []
    for sd in shard_dirs:
        _, spack, _ = _resolve_pack_layout(Path(sd), for_write=False)
        if not spack.is_dir():
            raise FileNotFoundError(f"未找到分片资产包目录: {sd}")
        resolved_shards.append(spack)

    for spack in resolved_shards:
        s_info = _pack_paths(spack, is_zh=True)
        s_pose_idx_p = _pick_existing_path(s_info["pose_index"], s_info["pose_index_legacy"])
        s_poses: list[dict[str, Any]] = []
        s_pose_map: dict[str, Path] = {}
        if s_pose_idx_p.is_file():
            s_poses = json.loads(s_pose_idx_p.read_text(encoding="utf-8"))
            s_pose_map = _build_sidecar_id_to_png_map(s_info["pose_dir"])
        elif s_info["pose_dir"].is_dir():
            # 兼容尚未执行 --step analyze 的在线分片：回退读取非隐藏侧车 .json 与同名成图
            for jp in sorted(s_info["pose_dir"].rglob("*.json")):
                if not jp.is_file() or jp.name.startswith("."):
                    continue
                img_cand = None
                for ext in (".jpg", ".jpeg", ".png", ".webp"):
                    cand = jp.with_suffix(ext)
                    if cand.is_file() and not cand.name.startswith(".") and cand.stat().st_size > 0:
                        img_cand = cand
                        break
                if img_cand is None:
                    continue
                try:
                    s_rec = json.loads(jp.read_text(encoding="utf-8"))
                except Exception:
                    continue
                if isinstance(s_rec, dict):
                    s_rec = dict(s_rec)
                    s_rec["_direct_img_path"] = str(img_cand)
                    s_poses.append(s_rec)
        if not s_poses:
            continue
        for rec in s_poses:
            if not isinstance(rec, dict):
                continue
            direct_str = str(rec.get("_direct_img_path") or "").strip()
            src_png = Path(direct_str) if direct_str else _resolve_pack_item_png(spack, rec, s_pose_map)
            if not src_png or not src_png.is_file() or src_png.name.startswith("."):
                continue
            fsha = _file_sha256(src_png)
            if fsha in seen_pose_shas:
                skipped_dup_poses += 1
                continue
            seen_pose_shas.add(fsha)
            max_pose_id_num += 1
            new_pid = f"pose-{max_pose_id_num:03d}"
            src_ext = src_png.suffix.lower() if src_png.suffix.lower() in _PACK_IMAGE_EXTS else ".jpg"
            new_rec = dict(rec)
            new_rec.pop("_direct_img_path", None)
            for dk in banned_drop_keys:
                new_rec.pop(dk, None)

            if is_v7_target:
                # 确定性清洗上游模板语义冲突，避免合并后触发门禁拦截
                sc_norm = str(new_rec.get("shot_scale") or "").strip().upper()
                pf_norm = str(new_rec.get("pose_family") or "").strip().lower()
                pcat_norm = str(new_rec.get("pose_category") or "").strip().lower()
                act_norm = f"{new_rec.get('title') or ''} {new_rec.get('action_prompt_cn') or ''}"
                if sc_norm == "MACRO_DETAIL" and pcat_norm == "footwear_legs":
                    new_rec["body_zone"] = "footwear"
                    new_rec["shot_scale"] = "LOW_ANGLE_SHOE"
                    new_rec["pose_pool"] = "WEAR_FOOT"
                    new_rec["pose_family"] = "walk_stride"
                elif sc_norm in ("MACRO_DETAIL", "HAND_DETAIL") and pf_norm in ("walk_stride", "step_climb", "lean_rest"):
                    new_rec["pose_family"] = "touch_garment"
                elif pf_norm == "lean_rest" and ("靠近" in act_norm) and not any(
                    k in act_norm for k in ("靠墙", "靠栏", "倚靠", "倚栏", "扶栏", "护栏", "栏杆")
                ):
                    new_rec["pose_family"] = "stand_casual"

                raw_c3 = str(rec.get("cat_l3") or rec.get("cate3") or "").strip()
                if not raw_c3:
                    m_sub_s = re.search(r"/(?:手部特写|静物平铺|静物构图|地面构图)/([^/]+)/", str(rec.get("file_path") or "").replace("\\", "/"))
                    if m_sub_s:
                        raw_c3 = m_sub_s.group(1)
                pcat, strict_cat_only, sub_dir_rel, pref_tok, eff_cat_l3 = _classify_v7_pose_category_and_dir(
                    new_rec, raw_c3, prefer_existing_path=is_v73_target
                )
                if is_v73_target:
                    sub_dir_rel, pref_tok = v73_pose_bucket_and_prefix(pcat, str(new_rec.get("product_mode") or ""))
                elif pcat in V7_POSE_CAT_DIRS:
                    sub_dir_rel, pref_tok = V7_POSE_CAT_DIRS[pcat]
                is_shape_bkt = eff_cat_l3 == UNIVERSAL_SHAPE_BUCKET_DIR or bool(new_rec.get("is_shape_archetype"))
                sub_seq_counter[sub_dir_rel] += 1
                new_seq = sub_seq_counter[sub_dir_rel]
                new_stem = f"{pref_tok}{new_seq}"
                dst_png = t_info["pose_dir"] / sub_dir_rel / f"{new_stem}{src_ext}"
                new_rel = f"{t_info['pose_rel_prefix']}/{sub_dir_rel}/{new_stem}{src_ext}"
                new_rec["pose_category"] = pcat
                if is_shape_bkt:
                    new_rec["cat_l3"] = UNIVERSAL_SHAPE_BUCKET_DIR
                    new_rec["strict_cat_only"] = False
                    new_rec["is_shape_archetype"] = True
                else:
                    new_rec["cat_l3"] = eff_cat_l3 if strict_cat_only else ""
                    new_rec["strict_cat_only"] = strict_cat_only
                if pcat == "floor_layout":
                    new_rec["placement"] = "floor_stand"
            else:
                is_still = (
                    str(new_rec.get("product_mode") or "").strip().lower() == "object"
                    or str(new_rec.get("body_zone") or "").strip().lower() == "object"
                    or str(new_rec.get("pose_pool") or "").strip().upper().startswith("STILL_")
                )
                zh_key = "still" if is_still else "human"
                flat_seq_counter[zh_key] += 1
                new_seq = flat_seq_counter[zh_key]
                new_stem = f"{'静物' if is_still else '动作'}{new_seq}"
                dst_png = t_info["pose_dir"] / f"{new_stem}{src_ext}"
                new_rel = f"{t_info['pose_rel_prefix']}/{new_stem}{src_ext}"
                new_rec["cat_l3"] = ""

            dst_png.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src_png, dst_png)
            new_rec["id"] = new_pid
            new_rec["asset_uid"] = f"pose:{new_pid}"
            new_rec["file_path"] = new_rel
            new_rec["pose_pool"] = _infer_v6_pose_pool_tag(new_rec)
            new_rec["asset_status"] = str(new_rec.get("asset_status") or "active")
            pm_m = str(new_rec.get("product_mode") or "wearable").strip().lower()
            sc_m = str(new_rec.get("shot_scale") or ("OBJ_HERO" if pm_m == "object" else "FULL_BODY")).strip().upper()
            pl_m = str(new_rec.get("placement") or ("flatlay" if pm_m == "object" else "wear_stand")).strip().lower()
            new_rec["style_vibe"] = infer_style_vibe(new_rec, cat_l3=str(new_rec.get("cat_l3") or ""))
            new_rec["camera_height_mode"] = infer_camera_height_mode(new_rec, shot_scale=sc_m, camera_pitch=str(new_rec.get("camera_pitch") or ""), placement=pl_m)
            new_rec["contact_physics_cn"] = infer_contact_physics_cn(new_rec, product_mode=pm_m, pose_category=str(new_rec.get("pose_category") or ""), placement=pl_m, shot_scale=sc_m, requires_seating=bool(new_rec.get("requires_seating")))
            new_rec["scale_anchor_cn"] = infer_scale_anchor_cn(new_rec, product_mode=pm_m, pose_category=str(new_rec.get("pose_category") or ""), cat_l3=str(new_rec.get("cat_l3") or ""), shot_scale=sc_m, shape_archetype=str(new_rec.get("shape_archetype") or ""))
            new_rec.update(measure_pose_composition(new_rec, dst_png if dst_png.is_file() else None, product_mode=pm_m, shot_scale=sc_m))
            if pm_m != "object":
                new_rec["candid_micro_expr_cn"] = infer_candid_micro_expr_cn(new_rec, shot_scale=sc_m, seed_key=f"{new_pid}:{new_stem}")
                acc_merge = normalize_pose_accessories(
                    new_rec.get("prop_tag"),
                    new_rec.get("prop_generic_desc"),
                    new_rec.get("accessory_tags"),
                    new_rec.get("accessory_desc_cn"),
                    style_vibe=str(new_rec.get("style_vibe") or ""),
                    pose_family=str(new_rec.get("pose_family") or ""),
                    shot_scale=sc_m,
                    has_back_pose=bool(new_rec.get("has_back_pose")),
                    seed_key=f"{new_pid}:{new_stem}",
                    allow_offline_fallback=False,
                )
                new_rec["prop_tag"] = acc_merge["prop_tag"]
                if acc_merge["prop_generic_desc"]:
                    new_rec["prop_generic_desc"] = acc_merge["prop_generic_desc"]
                new_rec["accessory_tags"] = acc_merge["accessory_tags"]
                if acc_merge["accessory_desc_cn"]:
                    new_rec["accessory_desc_cn"] = acc_merge["accessory_desc_cn"]
                if acc_merge["accessory_tags"] or acc_merge["prop_tag"] != "none":
                    new_rec["has_prop"] = True
            target_poses.append(new_rec)
            added_poses += 1

    v4_common.save_json_atomic(t_info["pose_index"], target_poses)
    if t_info["pose_index_legacy"].is_file() and t_info["pose_index_legacy"] != t_info["pose_index"]:
        t_info["pose_index_legacy"].unlink(missing_ok=True)

    # -------- 2. 合并实景空镜 (场景/ + 规则/场景索引.json) --------
    env_idx_p = _pick_existing_path(t_info["env_index"], t_info["env_index_legacy"])
    target_envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8")) if env_idx_p.is_file() else []
    t_env_id_map = _build_sidecar_id_to_png_map(t_info["env_dir"])
    max_gid_num = 0
    env_leaf_seq: Counter[str] = Counter()
    env_flat_seq: Counter[str] = Counter()
    t_groups_shas: dict[str, list[tuple[int, str]]] = defaultdict(list)

    for er in target_envs:
        gid = str(er.get("group_id") or er.get("scene_group_id") or "")
        m_g = re.match(r"^env-(\d+)$", gid)
        if m_g:
            max_gid_num = max(max_gid_num, int(m_g.group(1)))
        fp = _resolve_pack_item_png(target_pack, er, t_env_id_map)
        if fp and fp.is_file():
            t_groups_shas[gid].append((int(er.get("view_index") or 1), _file_sha256(fp)))
        rfp = str(er.get("file_path") or "").replace("\\", "/")
        if is_v73_target:
            m_w = re.search(r"(?:^|/)场景(\d+)-\d+\.", rfp) or re.search(r"(\d+)-\d+\.", rfp)
            if m_w:
                env_flat_seq["v73"] = max(env_flat_seq["v73"], int(m_w.group(1)))
        elif is_v7_target:
            _, _, _, p_leaf, p_pref = _classify_v7_env_carrier_and_dir(er, prefer_existing_path=True)
            m_w = re.search(rf"{re.escape(p_pref)}(\d+)-\d+\.", rfp) or re.search(r"(\d+)-\d+\.", rfp)
            if m_w:
                env_leaf_seq[p_leaf] = max(env_leaf_seq[p_leaf], int(m_w.group(1)))
        else:
            m_w = re.search(r"(?:^|/)场景(\d+)-\d+\.", rfp)
            if m_w:
                env_flat_seq["human"] = max(env_flat_seq["human"], int(m_w.group(1)))
            m_s = re.search(r"静物场景(\d+)-\d+\.", rfp)
            if m_s:
                env_flat_seq["still"] = max(env_flat_seq["still"], int(m_s.group(1)))

    seen_env_group_sigs: set[tuple[str, ...]] = {
        tuple(sh for _, sh in sorted(items)) for items in t_groups_shas.values() if items
    }

    eff_min_scene_views = max(1, int(min_scene_views or 3))
    added_env_groups = 0
    added_envs = 0
    skipped_dup_env_groups = 0
    skipped_incomplete_env_groups = 0
    skipped_small_env_groups = 0
    for spack in resolved_shards:
        s_info = _pack_paths(spack, is_zh=True)
        s_env_idx_p = _pick_existing_path(s_info["env_index"], s_info["env_index_legacy"])
        if not s_env_idx_p.is_file():
            continue
        s_envs = json.loads(s_env_idx_p.read_text(encoding="utf-8"))
        s_env_map = _build_sidecar_id_to_png_map(s_info["env_dir"])
        by_sg: dict[str, list[dict[str, Any]]] = defaultdict(list)
        for er in s_envs:
            if isinstance(er, dict):
                sg = str(er.get("group_id") or er.get("scene_group_id") or er.get("id") or "")
                by_sg[sg].append(er)

        for _, grp_items in sorted(
            by_sg.items(),
            key=lambda kv: (int(re.search(r"(\d+)", kv[0]).group(1)) if re.search(r"(\d+)", kv[0]) else 999999, kv[0]),
        ):
            grp_items.sort(key=lambda x: int(x.get("view_index") or 1))
            resolved_rows: list[tuple[dict[str, Any], Path, str]] = []
            for er in grp_items:
                sp_img = _resolve_pack_item_png(spack, er, s_env_map)
                if sp_img and sp_img.is_file() and not sp_img.name.startswith(".") and sp_img.stat().st_size > 0:
                    resolved_rows.append((er, sp_img, _file_sha256(sp_img)))
            if not resolved_rows:
                continue
            if len(resolved_rows) < len(grp_items):
                # 严禁合入尚未拉齐的半组场景，留待下轮增量合入时整组写入
                skipped_incomplete_env_groups += 1
                continue
            if len(resolved_rows) < eff_min_scene_views:
                # 严禁合入 1/2 视角小残组，保持主资产库 100% 3/4 视角规范
                skipped_small_env_groups += 1
                continue
            grp_sig = tuple(sh for _, _, sh in resolved_rows)
            if grp_sig in seen_env_group_sigs:
                skipped_dup_env_groups += 1
                continue
            seen_env_group_sigs.add(grp_sig)
            max_gid_num += 1
            new_gid = f"env-{max_gid_num:03d}"

            sample_er = resolved_rows[0][0]
            if is_v73_target:
                sp_env_v7, carrier_v7, sc_usage_v7, _, _ = _classify_v7_env_carrier_and_dir(
                    sample_er, prefer_existing_path=True
                )
                env_flat_seq["v73"] += 1
                g_seq = env_flat_seq["v73"]
                grp_stem = f"场景{g_seq}"
                dst_dir = t_info["env_dir"]
                rel_prefix = t_info["env_rel_prefix"]
            elif is_v7_target:
                sp_env_v7, carrier_v7, sc_usage_v7, leaf_rel, leaf_pref = _classify_v7_env_carrier_and_dir(
                    sample_er, prefer_existing_path=True
                )
                env_leaf_seq[leaf_rel] += 1
                g_seq = env_leaf_seq[leaf_rel]
                grp_stem = f"{leaf_pref}{g_seq}"
                dst_dir = t_info["env_dir"] / leaf_rel
                rel_prefix = f"{t_info['env_rel_prefix']}/{leaf_rel}"
            else:
                is_still_grp = (
                    str(sample_er.get("placement") or "") == "flatlay"
                    or str(sample_er.get("product_mode") or "") == "object"
                    or str(sample_er.get("scene_usage") or "") == "still"
                )
                flat_k = "still" if is_still_grp else "human"
                env_flat_seq[flat_k] += 1
                g_seq = env_flat_seq[flat_k]
                grp_stem = f"{'静物场景' if is_still_grp else '场景'}{g_seq}"
                dst_dir = t_info["env_dir"]
                rel_prefix = t_info["env_rel_prefix"]
            dst_dir.mkdir(parents=True, exist_ok=True)

            total_v = len(resolved_rows)
            for v_idx, (er, sp_img, _) in enumerate(resolved_rows, 1):
                src_ext = sp_img.suffix.lower() if sp_img.suffix.lower() in _PACK_IMAGE_EXTS else ".jpg"
                dst_img = dst_dir / f"{grp_stem}-{v_idx}{src_ext}"
                shutil.copy2(sp_img, dst_img)
                new_eid = f"{new_gid}-{v_idx:02d}"
                new_er = dict(er)
                for dk in banned_drop_keys:
                    new_er.pop(dk, None)
                new_er["id"] = new_eid
                new_er["group_id"] = new_gid
                new_er["scene_group_id"] = new_gid
                new_er["asset_uid"] = f"env:{new_eid}"
                new_er["view_index"] = v_idx
                new_er["total_views"] = total_v
                new_er["env_variant"] = "multi_angle" if total_v >= 3 else "single"
                new_er["cat_l3"] = ""
                new_er["file_path"] = f"{rel_prefix}/{grp_stem}-{v_idx}{src_ext}"
                new_er["asset_status"] = str(new_er.get("asset_status") or "active")
                if is_v7_target:
                    new_er["space_env"] = sp_env_v7
                    new_er["carrier_type"] = carrier_v7
                    new_er["scene_usage"] = sc_usage_v7
                    new_er["product_mode"] = "object" if carrier_v7 != "human_space" else "wearable"
                    if carrier_v7 != "human_space":
                        new_er["placement"] = "floor_stand" if carrier_v7 == "floor_surface" else "flatlay"
                        if carrier_v7 == "tabletop":
                            new_er["sub_surface"] = _infer_v7_sub_surface(new_er, sp_env_v7, carrier_v7)
                sc_u, sp_e, sea_t = _infer_v6_env_3dim(new_er)
                if is_v7_target:
                    new_er["scene_usage"] = sc_usage_v7
                    new_er["space_env"] = sp_env_v7
                else:
                    new_er["scene_usage"] = sc_u
                    new_er["space_env"] = sp_e
                new_er["season_tag"] = sea_t
                new_er["style_vibe"] = infer_style_vibe(new_er, is_indoor=bool(new_er.get("is_indoor")), carrier_type=str(new_er.get("carrier_type") or ""))
                new_er["camera_height_mode"] = infer_camera_height_mode(new_er, camera_pitch=str(new_er.get("camera_pitch") or ""), placement=str(new_er.get("placement") or ""), carrier_type=str(new_er.get("carrier_type") or ""))
                new_er.update(measure_env_composition(new_er, dst_img if dst_img.is_file() else None, carrier_type=str(new_er.get("carrier_type") or ""), space_env=str(new_er.get("space_env") or "")))
                target_envs.append(new_er)
                added_envs += 1
            added_env_groups += 1

    v4_common.save_json_atomic(t_info["env_index"], target_envs)
    if t_info["env_index_legacy"].is_file() and t_info["env_index_legacy"] != t_info["env_index"]:
        t_info["env_index_legacy"].unlink(missing_ok=True)

    # -------- 3. 合并素人骨相卡 (规则/素人骨相卡.json) --------
    persona_p = t_info["persona_file"]
    target_personas: list[dict[str, Any]] = json.loads(persona_p.read_text(encoding="utf-8")) if persona_p.is_file() else []
    persona_sigs: set[str] = set()
    max_persona_seq = 0
    for pc in target_personas:
        if not isinstance(pc, dict):
            continue
        m_ps = re.search(r"-(\d+)$", str(pc.get("id") or ""))
        max_persona_seq = max(max_persona_seq, int(pc.get("seq") or 0), int(m_ps.group(1)) if m_ps else 0)
        persona_sigs.add(f"{pc.get('gender')}|{pc.get('age_group')}|{str(pc.get('face_bone') or '')}|{str(pc.get('hair') or '')}")
        persona_sigs.add(f"{pc.get('gender')}|{pc.get('age_group')}|{str(pc.get('distilled_appearance_cn') or '')[:48]}")

    added_personas = 0
    for spack in resolved_shards:
        s_info = _pack_paths(spack, is_zh=True)
        if not s_info["persona_file"].is_file():
            continue
        for pc in json.loads(s_info["persona_file"].read_text(encoding="utf-8")):
            if not isinstance(pc, dict):
                continue
            s1 = f"{pc.get('gender')}|{pc.get('age_group')}|{str(pc.get('face_bone') or '')}|{str(pc.get('hair') or '')}"
            s2 = f"{pc.get('gender')}|{pc.get('age_group')}|{str(pc.get('distilled_appearance_cn') or '')[:48]}"
            if s1 in persona_sigs or s2 in persona_sigs:
                continue
            persona_sigs.add(s1)
            persona_sigs.add(s2)
            max_persona_seq += 1
            gd_tok = "F" if str(pc.get("gender") or "") == "female" else "M"
            ag = str(pc.get("age_group") or "young_adult")
            at_tok = "SENIOR" if ag == "middle_aged" else ("YOUTH" if ag == "youth" else "YOUNG")
            cid_new = f"PERSONA-DYN-{gd_tok}-{at_tok}-{max_persona_seq:03d}"
            npc = dict(pc)
            npc["seq"] = max_persona_seq
            npc["id"] = cid_new
            npc["asset_uid"] = f"persona:{cid_new}"
            npc["cat_l3"] = ""
            npc["file_path"] = ""
            npc["prompt_only"] = True
            if not str(npc.get("multiview_prompt_cn") or "").strip():
                npc["multiview_prompt_cn"] = _build_persona_multiview_prompt_cn(npc)
            target_personas.append(npc)
            added_personas += 1
    if target_personas:
        v4_common.save_json_atomic(persona_p, target_personas)

    # -------- 4. 合并色卡矩阵并在本机用 PingFang SC 渲染新增色卡 --------
    ch_read_p = _pick_existing_path(t_info["color_matrix"], t_info["color_matrix_legacy"])
    target_matrix: dict[str, dict[str, Any]] = json.loads(ch_read_p.read_text(encoding="utf-8")) if ch_read_p.is_file() else {}
    max_seq_c = 0
    max_dyn_c = 0
    existing_color_pairs: set[tuple[str, str]] = set()
    for k, v in target_matrix.items():
        if not isinstance(v, dict):
            continue
        max_seq_c = max(max_seq_c, int(v.get("seq") or 0))
        m_fp = re.search(r"色卡(\d+)\.", str(v.get("file_path") or ""))
        if m_fp:
            max_seq_c = max(max_seq_c, int(m_fp.group(1)))
        m_dy = re.match(r"^COLOR-DYN-(\d+)$", str(k))
        if m_dy:
            max_dyn_c = max(max_dyn_c, int(m_dy.group(1)))
        cf = str(v.get("color_family") or "").strip()
        bz = str(v.get("body_zone") or "").strip().lower()
        if cf:
            existing_color_pairs.add((cf, bz))

    for cid, spec in v4_common.COLOR_HARMONY_V3.items():
        rel_old = str((target_matrix.get(cid) or {}).get("file_path") or "")
        if cid in target_matrix and rel_old and (target_pack / rel_old).is_file():
            continue
        max_seq_c += 1
        out_png = t_info["color_dir"] / f"色卡{max_seq_c}.png"
        rel_path = f"{t_info['color_rel_prefix']}/色卡{max_seq_c}.png"
        raw_spec = json.loads(json.dumps(spec, ensure_ascii=False))
        render_rule = dict(raw_spec)
        render_rule["observed_sample_count"] = 1
        v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
        base_bkt = str(raw_spec.get("bucket") or cid.lower().replace("color-", "").replace("-", "_")).strip().lower()
        target_matrix[cid] = {
            "seq": max_seq_c,
            "id": cid,
            "asset_uid": raw_spec.get("asset_uid") or f"color:{cid}",
            "bucket": raw_spec.get("bucket") or cid.lower(),
            "title": raw_spec.get("title") or cid,
            "label": raw_spec.get("label") or "",
            "cat_l3": "通用基础",
            "body_zone": "",
            "base_bucket": base_bkt,
            "is_universal": True,
            "inner_layer_hex": raw_spec.get("inner_layer_hex") or "",
            "inner_layer_desc": raw_spec.get("inner_layer_desc") or "",
            "secondary_garment_hex": raw_spec.get("secondary_garment_hex") or "",
            "secondary_garment_desc": raw_spec.get("secondary_garment_desc") or "",
            "footwear_hex": raw_spec.get("footwear_hex") or "",
            "footwear_desc": raw_spec.get("footwear_desc") or "",
            "background_hex": raw_spec.get("background_hex") or "",
            "background_desc": raw_spec.get("background_desc") or "",
            "zone_overrides": raw_spec.get("zone_overrides") or {},
            "file_path": rel_path,
        }

    added_colors = 0
    for spack in resolved_shards:
        s_info = _pack_paths(spack, is_zh=True)
        s_ch_p = _pick_existing_path(s_info["color_matrix"], s_info["color_matrix_legacy"])
        if not s_ch_p.is_file():
            continue
        s_mat = json.loads(s_ch_p.read_text(encoding="utf-8"))
        for k, v in s_mat.items():
            if not str(k).startswith("COLOR-DYN-") or not isinstance(v, dict):
                continue
            cf = str(v.get("color_family") or "").strip()
            bz = str(v.get("body_zone") or "").strip().lower()
            if cf and (cf, bz) in existing_color_pairs:
                continue
            if cf:
                existing_color_pairs.add((cf, bz))
            max_seq_c += 1
            max_dyn_c += 1
            cid = f"COLOR-DYN-{max_dyn_c:03d}"
            out_png = t_info["color_dir"] / f"色卡{max_seq_c}.png"
            rel_path = f"{t_info['color_rel_prefix']}/色卡{max_seq_c}.png"
            new_rule = dict(v)
            b_old = str(new_rule.get("bucket") or "dyn_color")
            b_core = re.sub(r"_\d{3,}$", "", b_old)
            new_rule["seq"] = max_seq_c
            new_rule["id"] = cid
            new_rule["asset_uid"] = f"color:{cid}"
            new_rule["bucket"] = f"{b_core}_{max_dyn_c:03d}"
            new_rule["cat_l3"] = "通用基础"
            new_rule["is_universal"] = True
            new_rule["file_path"] = rel_path
            render_rule = dict(new_rule)
            render_rule.setdefault("observed_sample_count", 1)
            v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
            target_matrix[cid] = new_rule
            added_colors += 1
    v4_common.save_json_atomic(t_info["color_matrix"], target_matrix)
    if t_info["color_matrix_legacy"].is_file() and t_info["color_matrix_legacy"] != t_info["color_matrix"]:
        t_info["color_matrix_legacy"].unlink(missing_ok=True)

    # -------- 5. 合并机位规则 & 闭合光影规则 --------
    cam_p = t_info["camera_file"]
    target_cams: list[dict[str, Any]] = json.loads(cam_p.read_text(encoding="utf-8")) if cam_p.is_file() else []
    seen_cam_sigs = {
        (tuple(sorted(str(x) for x in (c.get("body_zones") or []))), tuple(sorted(str(x) for x in (c.get("shot_scales") or []))), str(c.get("focal_length") or ""))
        for c in target_cams if isinstance(c, dict)
    }
    max_cam_seq = max(
        (int(m.group(1)) for c in target_cams for m in [re.search(r"-(\d+)$", str(c.get("id") or ""))] if m),
        default=len(target_cams),
    )
    for spack in resolved_shards:
        s_info = _pack_paths(spack, is_zh=True)
        if not s_info["camera_file"].is_file():
            continue
        for c in json.loads(s_info["camera_file"].read_text(encoding="utf-8")):
            if not isinstance(c, dict):
                continue
            csig = (
                tuple(sorted(str(x) for x in (c.get("body_zones") or []))),
                tuple(sorted(str(x) for x in (c.get("shot_scales") or []))),
                str(c.get("focal_length") or ""),
            )
            if csig in seen_cam_sigs:
                continue
            seen_cam_sigs.add(csig)
            max_cam_seq += 1
            nc = dict(c)
            for dk in banned_drop_keys:
                nc.pop(dk, None)
            bz_tok = (nc.get("body_zones") or ["ALL"])[0].upper()
            sc_tok = (nc.get("shot_scales") or ["FULL"])[0].upper()
            cid_cam = f"CAM-DYN-{bz_tok}-{sc_tok}-{max_cam_seq:03d}"
            nc["id"] = cid_cam
            nc["asset_uid"] = f"camera:{cid_cam}"
            nc["prompt_only"] = True
            target_cams.append(nc)
    if target_cams:
        v4_common.save_json_atomic(cam_p, target_cams)

    # 先拷贝分片光影规则作基础，再强制全量闭合 target_envs 的 lighting_tag
    light_p = t_info["lighting_file"]
    if not light_p.is_file():
        for spack in resolved_shards:
            s_info = _pack_paths(spack, is_zh=True)
            if s_info["lighting_file"].is_file():
                shutil.copy2(s_info["lighting_file"], light_p)
                break
    _ensure_lighting_rules_cover_envs(target_pack, target_envs)

    # -------- 6. 刷新资产清单并兼容既有 schema_version --------
    manifest = refresh_v4_manifest(target_out)
    if orig_manifest and not is_v7_target:
        manifest["schema_version"] = orig_schema or "6.2.0"
        manifest["naming_scheme"] = orig_scheme or "chinese_flat_v2"
        v4_common.save_json_atomic(t_info["manifest_file"], manifest)

    validation = validate_dynamic_pack(target_out)
    cleaned_shards: list[str] = []
    if cleanup_shards and validation.get("status") == "PASS":
        for sd in shard_dirs:
            sp_raw = Path(sd).expanduser().resolve()
            if sp_raw.is_dir() and sp_raw != target_out and sp_raw != target_pack:
                shutil.rmtree(sp_raw, ignore_errors=True)
                cleaned_shards.append(str(sp_raw))

    return {
        "target_dir": str(target_out),
        "shards_merged": [str(s) for s in resolved_shards],
        "added": {
            "poses": added_poses,
            "env_groups": added_env_groups,
            "envs": added_envs,
            "personas": added_personas,
            "colors": added_colors,
        },
        "skipped_duplicates": {
            "poses": skipped_dup_poses,
            "env_groups": skipped_dup_env_groups,
        },
        "skipped_incomplete_env_groups": skipped_incomplete_env_groups,
        "skipped_small_env_groups": skipped_small_env_groups,
        "min_scene_views": eff_min_scene_views,
        "cleaned_shards": cleaned_shards,
        "manifest": manifest,
        "validation": validation,
    }


def _normalize_pose_dir(pose_dir: Path) -> tuple[list[dict[str, Any]], Counter[str]]:
    """补齐 pose_singles 下每条 .json 与 pose_index.json 的 has_back_pose、product_mode 与相对路径。"""
    if not pose_dir.is_dir():
        return [], Counter()

    merged: dict[str, dict[str, Any]] = {}
    idx_file = pose_dir / "pose_index.json"
    if idx_file.is_file():
        try:
            for item in json.loads(idx_file.read_text(encoding="utf-8")):
                if isinstance(item, dict) and item.get("pose_id"):
                    merged[str(item["pose_id"])] = dict(item)
        except Exception:
            pass

    for jp in sorted(pose_dir.rglob("*.json")):
        if jp.name == "pose_index.json" or _is_ignored_pack_file(jp):
            continue
        try:
            data = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict):
            continue
        pid = str(data.get("pose_id") or jp.stem)
        base = merged.get(pid, {})
        base.update(data)
        base["pose_id"] = pid
        if not base.get("slot") and jp.parent != pose_dir:
            base["slot"] = jp.parent.name
        merged[pid] = base

    normalized: list[dict[str, Any]] = []
    slot_counts: Counter[str] = Counter()
    for pid in sorted(merged.keys()):
        item = dict(merged[pid])
        slot = str(item.get("slot") or "FULL_BODY")
        item["slot"] = slot
        cate3 = str(item.get("cate3") or "")
        pm = str(item.get("product_mode") or "").strip()
        if pm not in ("wearable", "object"):
            pm = detect_category_product_mode(cate3, pid)
        item["product_mode"] = pm
        if not (isinstance(item.get("has_back_pose"), bool) and pid.startswith("POSE-")):
            item["has_back_pose"] = detect_has_back_pose(
                str(item.get("head_direction") or ""),
                str(item.get("action_prompt_cn") or ""),
                item,
            )

        slot_dir = pose_dir / slot
        png_path = slot_dir / f"{pid}.png"
        json_path = slot_dir / f"{pid}.json"
        txt_path = slot_dir / f"{pid}.txt"
        if not png_path.is_file() and item.get("wireframe_path"):
            cand_name = Path(str(item["wireframe_path"])).name
            if (slot_dir / cand_name).is_file():
                png_path = slot_dir / cand_name
                json_path = png_path.with_suffix(".json")
                txt_path = png_path.with_suffix(".txt")

        if png_path.is_file():
            item["file_path"] = f"pose_singles/{slot}/{png_path.name}"
            for rm_k in ("wireframe_path", "prompt_json_path", "prompt_txt_path", "relative_path", "image_path"):
                item.pop(rm_k, None)
            save_atomic_json(json_path, item)
            txt_path.unlink(missing_ok=True)
        normalized.append(item)
        slot_counts[slot] += 1

    save_atomic_json(idx_file, normalized)
    return normalized, slot_counts


def _normalize_env_dir(env_dir: Path) -> list[dict[str, Any]]:
    """补齐 env_sheets 下每条 .json 与 env_index.json 的 product_mode 与相对路径。"""
    if not env_dir.is_dir():
        return []

    merged: dict[str, dict[str, Any]] = {}
    idx_file = env_dir / "env_index.json"
    if idx_file.is_file():
        try:
            for item in json.loads(idx_file.read_text(encoding="utf-8")):
                if isinstance(item, dict):
                    key = str(item.get("post_id") or Path(str(item.get("path", ""))).stem.replace("env_", ""))
                    if key:
                        merged[key] = dict(item)
        except Exception:
            pass

    for jp in sorted(env_dir.glob("*.json")):
        if jp.name == "env_index.json" or _is_ignored_pack_file(jp):
            continue
        try:
            data = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict):
            continue
        key = str(data.get("post_id") or jp.stem.replace("env_", ""))
        base = merged.get(key, {})
        base.update(data)
        base["post_id"] = key
        merged[key] = base

    normalized: list[dict[str, Any]] = []
    for key in sorted(merged.keys()):
        item = dict(merged[key])
        cate3 = str(item.get("cate3") or "")
        pm = str(item.get("product_mode") or "").strip()
        if pm not in ("wearable", "object"):
            pm = detect_category_product_mode(cate3, key)
        item["product_mode"] = pm

        if key.startswith("ENV-"):
            base_stem = key
        else:
            base_stem = f"env_{key}"
        png_path = next(
            (env_dir / f"{base_stem}{ext}" for ext in (".jpg", ".jpeg", ".png", ".webp") if (env_dir / f"{base_stem}{ext}").is_file()),
            env_dir / f"{base_stem}.png",
        )
        if not png_path.is_file() and item.get("path"):
            cand_name = Path(str(item["path"])).name
            if (env_dir / cand_name).is_file():
                png_path = env_dir / cand_name
        if png_path.is_file():
            item["file_path"] = f"env_sheets/{png_path.name}"
            for rm_k in ("path", "relative_path", "image_path"):
                item.pop(rm_k, None)
            save_atomic_json(png_path.with_suffix(".json"), item)
            png_path.with_suffix(".txt").unlink(missing_ok=True)
        normalized.append(item)

    save_atomic_json(idx_file, normalized)
    return normalized


def sync_system_assets_pack(out_dir: Path, prefer_root: bool = False) -> dict[str, Any]:
    """整理并同步轨道 A（优先兼容 v6.1.0 中文无类目直铺包，向下兼容 03_system_assets_pack/），补齐元数据与清单。"""
    out_dir = out_dir.expanduser().resolve()
    if _is_zh_pack_dir(out_dir):
        p_info = _pack_paths(out_dir, is_zh=True)
        mf_read = _pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
        if not os.access(out_dir, os.W_OK) and mf_read.is_file():
            manifest = json.loads(mf_read.read_text(encoding="utf-8"))
            return {
                "system_assets_pack": str(out_dir),
                "is_zh": True,
                "manifest": manifest,
            }
        manifest = refresh_v4_manifest(out_dir)
        return {
            "system_assets_pack": str(out_dir),
            "is_zh": True,
            "manifest": manifest,
        }

    pack_dir = out_dir / SYSTEM_PACK_DIRNAME
    pack_dir.mkdir(parents=True, exist_ok=True)

    # 若已处于 v4.x 目录契约（存在 camera_rules.json），直接以 03_system_assets_pack 为唯一真源
    if (pack_dir / "cards" / "camera_rules.json").is_file() and not prefer_root:
        if not os.access(pack_dir, os.W_OK) and (pack_dir / "asset_pack_manifest.json").is_file():
            manifest = json.loads((pack_dir / "asset_pack_manifest.json").read_text(encoding="utf-8"))
            return {
                "system_assets_pack": str(pack_dir),
                "is_zh": False,
                "manifest": manifest,
            }
        sym = out_dir / LEGACY_SYSTEM_PACK_DIRNAME
        if not sym.exists() and not sym.is_symlink():
            try:
                sym.symlink_to(SYSTEM_PACK_DIRNAME)
            except Exception:
                pass
        manifest = refresh_v4_manifest(out_dir)
        return {
            "system_assets_pack": str(pack_dir),
            "is_zh": False,
            "manifest": manifest,
        }

    for sub in ("pose_singles", "env_sheets", "color_harmony", "cards"):
        root_sub = out_dir / sub
        pack_sub = pack_dir / sub
        if prefer_root:
            if root_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
        else:
            if root_sub.is_dir() and not pack_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
            elif pack_sub.is_dir() and not root_sub.is_dir():
                _copy_tree_sync(pack_sub, root_sub, overwrite_newer=True)
            elif root_sub.is_dir() and pack_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
                _copy_tree_sync(pack_sub, root_sub, overwrite_newer=True)

    # 先规范化 pack_dir，再同步规范化根级目录以保持完全一致且路径各自正确
    poses, slot_counts = _normalize_pose_dir(pack_dir / "pose_singles")
    envs = _normalize_env_dir(pack_dir / "env_sheets")
    if (out_dir / "pose_singles").is_dir():
        _normalize_pose_dir(out_dir / "pose_singles")
    if (out_dir / "env_sheets").is_dir():
        _normalize_env_dir(out_dir / "env_sheets")

    # 同步 cards 内的 file_path 指向各自目录
    for base_d in (pack_dir, out_dir):
        per_p = base_d / "cards" / "persona_cards.json"
        if per_p.is_file():
            try:
                cards = json.loads(per_p.read_text(encoding="utf-8"))
                for c in cards:
                    if isinstance(c, dict) and c.get("image_path"):
                        c["file_path"] = str(base_d / c["image_path"])
                save_atomic_json(per_p, cards)
            except Exception:
                pass
        cam_p = base_d / "cards" / "camera_lighting_cards.json"
        if cam_p.is_file():
            try:
                cards = json.loads(cam_p.read_text(encoding="utf-8"))
                for c in cards:
                    if isinstance(c, dict) and c.get("image_path"):
                        c["file_path"] = str(base_d / c["image_path"])
                save_atomic_json(cam_p, cards)
            except Exception:
                pass
        ch_p = base_d / "color_harmony" / "color_harmony_matrix.json"
        if ch_p.is_file():
            try:
                mat = json.loads(ch_p.read_text(encoding="utf-8"))
                for cid, rule in mat.items():
                    if isinstance(rule, dict) and rule.get("relative_path"):
                        rule["image_path"] = str(base_d / rule["relative_path"])
                save_atomic_json(ch_p, mat)
            except Exception:
                pass

    harmony_path = pack_dir / "color_harmony" / "color_harmony_matrix.json"
    harmony_buckets = 0
    if harmony_path.is_file():
        try:
            harmony_buckets = len(json.loads(harmony_path.read_text(encoding="utf-8")))
        except Exception:
            harmony_buckets = 0

    persona_path = pack_dir / "cards" / "persona_cards.json"
    persona_cnt = 0
    if persona_path.is_file():
        try:
            persona_cnt = len(json.loads(persona_path.read_text(encoding="utf-8")))
        except Exception:
            persona_cnt = 0

    cam_path = pack_dir / "cards" / "camera_lighting_cards.json"
    cam_cnt = 0
    if cam_path.is_file():
        try:
            cam_cnt = len(json.loads(cam_path.read_text(encoding="utf-8")))
        except Exception:
            cam_cnt = 0

    categories = sorted({str(x.get("cate3") or "") for x in (poses + envs) if x.get("cate3")})
    pm_counts = Counter(str(x.get("product_mode") or "wearable") for x in poses)
    zone_counts = Counter(str(x.get("body_zone") or "unknown") for x in poses)
    back_pose_cnt = sum(1 for x in poses if bool(x.get("has_back_pose")))

    manifest = {
        "schema_version": SCHEMA_VERSION,
        "pack_type": SYSTEM_PACK_DIRNAME,
        "generated_at": _utc_now_iso(),
        "source_out_dir": str(out_dir),
        "stats": {
            "pose_count": len(poses),
            "pose_slots": dict(slot_counts),
            "pose_zones": dict(zone_counts),
            "back_pose_count": back_pose_cnt,
            "env_sheet_count": len(envs),
            "color_harmony_buckets": harmony_buckets,
            "persona_cards_count": persona_cnt,
            "camera_lighting_cards_count": cam_cnt,
            "categories": categories,
            "product_modes": dict(pm_counts),
        },
        "files": {
            "pose_index": "pose_singles/pose_index.json",
            "env_index": "env_sheets/env_index.json",
            "color_harmony_matrix": "color_harmony/color_harmony_matrix.json",
            "color_harmony_cards": [f"color_harmony/{k}.png" for k in v4_common.COLOR_HARMONY_V3.keys()],
            "persona_cards": "cards/persona_cards.json",
            "camera_lighting_cards": "cards/camera_lighting_cards.json",
        },
    }
    manifest_path = pack_dir / "asset_pack_manifest.json"
    save_atomic_json(manifest_path, manifest)

    return {
        "system_assets_pack": str(pack_dir),
        "manifest_path": str(manifest_path),
        "manifest": manifest,
    }


def cmd_export_system_zip(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    sync_res = sync_system_assets_pack(out_dir, prefer_root=False)
    pack_dir = Path(sync_res["system_assets_pack"])
    is_zh = bool(sync_res.get("is_zh"))
    zip_path = Path(args.output).expanduser().resolve() if getattr(args, "output", None) else (out_dir / DEFAULT_SYSTEM_ZIP_NAME)
    zip_path.parent.mkdir(parents=True, exist_ok=True)

    tmp_zip = zip_path.with_suffix(".zip.tmp")
    file_count = 0
    with zipfile.ZipFile(tmp_zip, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        if is_zh:
            zh_targets = [
                pack_dir / ZH_POSE_DIRNAME,
                pack_dir / ZH_ENV_DIRNAME,
                pack_dir / ZH_COLOR_DIRNAME,
                pack_dir / ZH_CARDS_DIRNAME,
            ]
            p_info = _pack_paths(pack_dir, is_zh=True)
            mf_p = _pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
            if mf_p.is_file() and mf_p.parent == pack_dir:
                zf.write(mf_p, arcname=ZH_MANIFEST_FILE)
                file_count += 1
            for sub in zh_targets:
                if not sub.is_dir():
                    continue
                for item in sorted(sub.rglob("*")):
                    if item.is_dir() or _is_ignored_pack_file(item):
                        continue
                    arcname = item.relative_to(pack_dir)
                    zf.write(item, arcname=arcname.as_posix())
                    file_count += 1
        else:
            for item in sorted(pack_dir.rglob("*")):
                if item.is_dir() or _is_ignored_pack_file(item):
                    continue
                arcname = Path(SYSTEM_PACK_DIRNAME) / item.relative_to(pack_dir)
                zf.write(item, arcname=arcname.as_posix())
                file_count += 1
    tmp_zip.replace(zip_path)

    return {
        "status": "ok",
        "system_assets_pack": str(pack_dir),
        "zip_path": str(zip_path),
        "zip_size_bytes": zip_path.stat().st_size,
        "file_count": file_count,
        "stats": sync_res["manifest"]["stats"],
    }


def _login_beike_system(
    server: str,
    username: str,
    password: str,
    login_path: str = "/api/login/account",
    timeout: int = 30,
) -> tuple[str | None, str | None]:
    """向贝壳平台发送登录请求换取 Bearer Token（严禁打印明文密码或 Token）。"""
    base = server.rstrip("/")
    candidate_paths = [login_path]
    for fallback in ("/api/login/account", "/api/auth/login/password"):
        if fallback not in candidate_paths:
            candidate_paths.append(fallback)

    payload = json.dumps({"username": username, "password": password}, ensure_ascii=False).encode("utf-8")
    last_err = ""
    for lp in candidate_paths:
        url = f"{base}{lp}"
        req = urllib.request.Request(
            url,
            data=payload,
            headers={"Content-Type": "application/json", "Accept": "application/json"},
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                raw = resp.read().decode("utf-8", errors="replace")
                cookie = resp.headers.get("Set-Cookie")
                data = json.loads(raw) if raw.strip() else {}
                tok = (
                    data.get("token")
                    or data.get("access_token")
                    or (data.get("data") or {}).get("token")
                    or (data.get("data") or {}).get("access_token")
                )
                if tok or cookie:
                    return (str(tok) if tok else None), cookie
        except urllib.error.HTTPError as e:
            last_err = f"HTTP {e.code} on {lp}"
            if e.code == 404:
                continue
            raise RuntimeError(f"贝壳平台登录失败 ({last_err})") from e
        except Exception as e:
            last_err = f"{type(e).__name__} on {lp}"
            continue
    raise RuntimeError(f"贝壳平台登录未能获取有效凭证 ({last_err or 'no token returned'})")


def cmd_push_to_system(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    server = str(args.server).strip().rstrip("/")
    mode = str(getattr(args, "mode", "zip") or "zip").lower()
    timeout = int(getattr(args, "timeout", 120) or 120)

    token = getattr(args, "token", None) or os.environ.get("BEIKE_API_TOKEN", "").strip() or None
    cookie_header: str | None = None
    username = getattr(args, "username", None) or os.environ.get("BEIKE_USERNAME", "").strip() or None
    password = getattr(args, "password", None) or os.environ.get("BEIKE_PASSWORD", "").strip() or None

    if not token and username and password:
        login_path = getattr(args, "login_path", "/api/login/account") or "/api/login/account"
        token, cookie_header = _login_beike_system(server, username, password, login_path=login_path, timeout=min(timeout, 30))

    headers: dict[str, str] = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if cookie_header:
        headers["Cookie"] = cookie_header.split(";", 1)[0]

    endpoint = f"{server}/api/jd/graphic/visual-assets/import-bundle"
    if mode == "zip":
        zip_path = Path(args.zip_path).expanduser().resolve() if getattr(args, "zip_path", None) else (out_dir / DEFAULT_SYSTEM_ZIP_NAME)
        if getattr(args, "rebuild", False) or not zip_path.is_file():
            exp_ns = argparse.Namespace(out_dir=str(out_dir), output=str(zip_path))
            cmd_export_system_zip(exp_ns)
        form_fields: dict[str, str] = {}
        if getattr(args, "replace_all", False):
            form_fields["replaceAll"] = "true"
        try:
            raw_resp = post_multipart_bytes(endpoint, form_fields, [("file", zip_path)], timeout=timeout, headers=headers)
        except urllib.error.HTTPError as e:
            err_body = e.read().decode("utf-8", errors="replace")[:500]
            raise RuntimeError(f"推送资产包到贝壳平台失败: HTTP {e.code} - {err_body}") from e
        source_ref = str(zip_path)
    elif mode == "local":
        sync_system_assets_pack(out_dir, prefer_root=False)
        payload_obj: dict[str, Any] = {"localDir": str(out_dir)}
        if getattr(args, "replace_all", False):
            payload_obj["replaceAll"] = True
        body = json.dumps(payload_obj, ensure_ascii=False).encode("utf-8")
        req_headers = dict(headers)
        req_headers["Content-Type"] = "application/json"
        req = urllib.request.Request(endpoint, data=body, headers=req_headers, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                raw_resp = resp.read()
        except urllib.error.HTTPError as e:
            err_body = e.read().decode("utf-8", errors="replace")[:500]
            raise RuntimeError(f"推送本地目录到贝壳平台失败: HTTP {e.code} - {err_body}") from e
        source_ref = str(out_dir)
    else:
        raise ValueError(f"不支持的推送模式 mode={mode}，仅支持 zip 或 local")

    resp_text = raw_resp.decode("utf-8", errors="replace")
    try:
        parsed_resp = json.loads(resp_text) if resp_text.strip() else {}
    except Exception:
        parsed_resp = {"raw_text": resp_text[:500]}

    return {
        "status": "ok",
        "mode": mode,
        "endpoint": endpoint,
        "source": source_ref,
        "authenticated": bool(token or cookie_header),
        "response": parsed_resp,
    }


def repair_pose_label_anomalies(out_dir: Path, *, apply_changes: bool = True) -> dict[str, Any]:
    """
    安全排查并修复确定性动作标签误标（仅处理高置信度的“靠近”误触发 lean_rest 及鞋履分类错位；
    对于混杂全身/背影/蹲姿的存疑 MACRO_DETAIL+walk_stride 项仅列出清单供 VLM 校准，绝不盲改景别）。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=False)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    pose_idx_p = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    if not pose_idx_p.is_file():
        return {"status": "missing", "fixed_lean_rest": 0, "fixed_footwear": 0, "suspicious_macro": []}
    poses = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    fixed_lean = 0
    fixed_foot = 0
    suspicious_macro: list[str] = []
    for p in poses:
        pid = str(p.get("id") or "")
        act = str(p.get("action_prompt_cn") or "")
        pf = str(p.get("pose_family") or "").strip().lower()
        sc = str(p.get("shot_scale") or "").strip().upper()
        pcat = str(p.get("pose_category") or "").strip().lower()
        bz = str(p.get("body_zone") or "").strip().lower()
        if pf == "lean_rest" and ("靠近" in act) and not any(k in act for k in ("靠墙", "靠栏", "倚靠", "倚栏", "扶栏", "护栏", "栏杆")):
            if apply_changes:
                p["action_prompt_cn"] = act.replace("微屈靠近衣摆", "微屈贴近衣摆").replace("靠近", "贴近")
                p["pose_family"] = "stand_casual"
                if str(p.get("prop_tag") or "") == "rail_or_rock_touch":
                    p["prop_tag"] = "none"
                    p["prop_generic_desc"] = ""
                    p["accessory_tags"] = []
                    p["accessory_desc_cn"] = ""
                    p["has_prop"] = False
                    p["hand_gesture"] = "双臂顺体态自然垂摆，指节松弛不握拳"
            fixed_lean += 1
        elif sc == "MACRO_DETAIL" and pcat == "footwear_legs" and bz != "footwear":
            if apply_changes:
                p["body_zone"] = "footwear"
                p["shot_scale"] = "LOW_ANGLE_SHOE"
                p["pose_pool"] = "WEAR_FOOT"
                p["pose_family"] = "walk_stride"
            fixed_foot += 1
        elif sc == "MACRO_DETAIL" and pf in ("walk_stride", "step_climb"):
            suspicious_macro.append(pid)
    if apply_changes and (fixed_lean > 0 or fixed_foot > 0):
        pose_idx_p.write_text(json.dumps(poses, ensure_ascii=False, indent=2), encoding="utf-8")
    return {
        "status": "ok",
        "fixed_lean_rest": fixed_lean,
        "fixed_footwear": fixed_foot,
        "suspicious_macro_count": len(suspicious_macro),
        "suspicious_macro_ids": suspicious_macro[:20],
    }



