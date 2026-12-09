"""jd-seed-asset-distiller core module: rules_and_cards"""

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

# ============================================================================
# 4. 动态纯文本素人骨相档案（v5.1 彻底废除 16:9 · 1×4 白底棚拍设定板，供 Stage A 实景文字定妆）
# ============================================================================

_PERSONA_NOISE_RE = re.compile(
    r"(?:佩戴(?:黑色|深色|浅色|茶色|透明)?(?:墨镜|太阳镜|眼镜|黑框眼镜|帽子|棒球帽|鸭舌帽|渔夫帽|冷帽|防晒帽|口罩|耳饰)|"
    r"戴着?(?:墨镜|太阳镜|黑框眼镜|眼镜|帽子|棒球帽|鸭舌帽|渔夫帽|冷帽|口罩)|"
    r"(?:墨镜|太阳镜|黑框眼镜|冲锋衣|硬壳外套|风衣|双肩包|斜挎包|背包|棒球帽|鸭舌帽|渔夫帽|冷帽)|"
    r"(?:哈哈大笑|露齿大笑|咧嘴大笑|商业假笑|冷峻严肃|僵硬直视镜头)|"
    r"(?:侧脸微抬望向远方|侧脸望向远方|侧脸远望|侧目望向远方|侧目远望|侧脸轮廓清晰|侧脸|微微低头看向下方|微微低头目视前方|微微低头站立|微微低头|微微仰头|头部微微后仰|头部微仰|头微仰|头部微侧望向远方|微微侧头望向远方))",
    flags=re.IGNORECASE,
)


def refresh_v4_manifest(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import refresh_v4_manifest as _impl
    return _impl(out_dir)


def validate_dynamic_pack(out_dir: Path) -> dict[str, Any]:
    from .pack_ops import validate_dynamic_pack as _impl
    return _impl(out_dir)

def _strip_persona_wearable_noise(text: str) -> str:
    """剔除人设外观中残留的墨镜/帽子/冲锋衣/背包、假笑词与姿态视角污染词，仅保留纯骨相脸型五官肤质发型。"""
    cleaned = _PERSONA_NOISE_RE.sub("", str(text or ""))
    cleaned = re.sub(r"[，,]\s*[他她]\s*[，,]", "，", cleaned)
    cleaned = re.sub(r"。\s*[他她]\s*[，,、]*", "。", cleaned)
    cleaned = re.sub(r"[，,、]{2,}", "，", cleaned)
    cleaned = re.sub(r"。\s*[，,、]+", "。", cleaned)
    cleaned = re.sub(r"[，,]\s*。", "。", cleaned)
    cleaned = re.sub(r"^\s*[，,、。；;]+|[，,、]+\s*$", "", cleaned)
    cleaned = re.sub(r"[他她]\s*[，,。]?\s*$", "", cleaned)
    cleaned = re.sub(r"。\s*$", "。", cleaned) if cleaned.endswith("。") else cleaned
    return cleaned.strip()


def _build_persona_multiview_prompt_cn(card: dict[str, Any]) -> str:
    """
    依据人设卡原生骨相、肤质、自然发型与微神态，生成适用于「实景首镜文字定妆（Stage A）」的纯中文素人特征锚点（v5.1 废除 16:9 白底棚拍设定板）。
    """
    gender = str(card.get("gender") or "male").strip().lower()
    gender_cn = "东亚女性素人" if gender == "female" else "东亚男性素人"
    age_str = str(card.get("age") or "").strip()
    if not age_str:
        ag = str(card.get("age_group") or "young_adult").strip().lower()
        age_str = "50岁" if ag == "middle_aged" else ("15岁" if ag == "youth" else "24岁")

    face_bone = _strip_persona_wearable_noise(str(card.get("face_bone") or "五官自然端正，下颌线条清晰"))
    hair = _strip_persona_wearable_noise(str(card.get("hair") or ("黑色中长直发自然垂落" if gender == "female" else "黑色自然清爽短发")))
    appearance = _strip_persona_wearable_noise(str(card.get("distilled_appearance_cn") or ""))
    expr = _strip_persona_wearable_noise(str(card.get("expression") or "松弛自然微表情，眼神清透聚焦有活人感"))

    trait_parts = [f"{age_str}{gender_cn}"]
    if face_bone:
        trait_parts.append(f"骨相肤质为{face_bone}")
    if hair:
        trait_parts.append(f"发型为{hair}")
    if appearance:
        trait_parts.append(f"外貌气质：{appearance}")
    if expr:
        trait_parts.append(f"神态：{expr}")
    trait_desc = "，".join(trait_parts).rstrip("。") + "。"

    return (
        f"日常普通中国街头抓拍素人形象（绝非商业棚拍模特、绝非网红脸）：{trait_desc}"
        "保留东亚素人真实不修饰的面部轻微自然不对称感、天然皮肤纹理毛孔与微弱自然肤色渐变，"
        "发丝带日常自然微凌乱碎发；神态随具体动作节奏呈现自然微表情（如放松舒展、松弛浅笑、垂眸专注或偶有随性偏头），"
        "严禁露出太阳镜、墨镜、近视镜、帽子、口罩等面部遮挡物与夸张露齿大笑。"
    )


def distill_dynamic_personas_text_only(
    posts: list[dict[str, Any]],
    out_dir: Path,
    vlm_bridge_url: str = "http://127.0.0.1:16008",
    max_personas: int = 0,
    dry_run: bool = False,
    all_categories: list[str] | None = None,
    incremental_cats: list[str] | None = None,
    concurrency: int = 12,
) -> list[dict[str, Any]]:
    """
    扫描实拍库全部穿戴人像帖子并动态去重，产出不限数量的纯文本人物特征描述：
    - max_personas == 0 表示不设上限，有多少去重后的独特素人形象就沉淀多少条；
    - 彻底取消九视图 PNG 与九视图提示词 TXT。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    cards_dir = p_info["cards_dir"]
    persona_file = p_info["persona_file"]
    cards_dir.mkdir(parents=True, exist_ok=True)
    p_dir = cards_dir / "personas"
    if p_dir.is_dir():
        for leftover in list(p_dir.glob("PERSONA-*.png")) + list(p_dir.glob("*-MULTIVIEW-PROMPT.txt")):
            leftover.unlink(missing_ok=True)
        try:
            if not any(p_dir.iterdir()):
                p_dir.rmdir()
        except Exception:
            pass

    # 清理废除的九视图残留文件及无下游消费的 distilled_real_human_traits.json
    (cards_dir / "distilled_real_human_traits.json").unlink(missing_ok=True)

    cat_map = _build_category_order_map(posts, all_categories=all_categories)
    wearable_posts = [p for p in posts if p["product_mode"] == "wearable"]
    if not wearable_posts:
        wearable_posts = list(posts)
    wearable_posts.sort(
        key=lambda p: (
            cat_map.get(p["cate3"], (999, _cat_fs_name(p["cate3"]), _cat_fs_name(p["cate3"])))[0],
            int(p.get("post_order") or 0),
            v4_common.tier_sort_rank(str(p.get("tier") or "")),
            v4_common.natural_sort_key(p.get("post_id") or ""),
        )
    )

    obs_prompt = (
        "观察图中的模特外观、面部骨骼与主推穿戴单品部位，严格输出 JSON 对象 "
        '{"gender":"male|female","age_group":"young_adult|middle_aged|youth","body_zone":"headwear|handwear|upper_body|lower_body|footwear","face_bone":"中文骨相与肤质","hair":"纯自然日常发型（严禁帽子墨镜）","expression":"中文神态描述","prompt":"两句纯中文东亚素人外貌、肤质、自然发型与神态描述"}。'
        "硬性约束：1）gender 务必准确区分图内真实性别（male 或 female）；"
        "2）严禁描述任何帽子（棒球帽/渔夫帽/冷帽/鸭舌帽）、眼镜/墨镜、口罩、耳饰或衣物（若人物戴帽，请结合鬓角与发际线推断自然无遮挡发型）；"
        "3）严禁出现原图/帖子来源、背景景物及相机参数。"
    )
    vlm_online = (not dry_run) and _check_http_health(vlm_bridge_url, timeout=2.0)
    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)

    seen_sigs: set[str] = set()
    cards: list[dict[str, Any]] = []
    cat_persona_seq: Counter[str] = Counter()

    face_bone_bank = {
        ("female", "young_adult"): ["自然鹅蛋脸柔和下颌收束，真实原生皮肤肌理", "偏长清秀东亚脸型，颧骨平顺，微带日间自然红润"],
        ("male", "young_adult"): ["清爽东亚青年偏长脸型，下颌线清晰自然", "偏方圆山系骨相，眉骨自然立体，健康原生肌理"],
        ("male", "middle_aged"): ["50岁稳重成熟方圆脸型，保留真实眼尾笑纹与皮肤质感"],
        ("female", "middle_aged"): ["48-50岁温婉端庄椭圆脸型，保留自然法令纹与平和眉眼"],
        ("male", "youth"): ["14-16岁清瘦少年圆润脸型，青春饱满胶原质感"],
        ("female", "youth"): ["14-16岁清纯校园少女鹅蛋脸，净澈素颜肤质"],
    }
    hair_bank = {
        ("female", "young_adult"): ["黑茶色锁骨发带自然空气感碎发", "低扎随性丸子头配耳侧两缕碎发"],
        ("male", "young_adult"): ["自然黑碎发微偏分，额前碎发微蓬", "利落运动短发，鬓角自然修剪"],
        ("male", "middle_aged"): ["干练黑发鬓角夹杂少量自然银丝"],
        ("female", "middle_aged"): ["自然深棕齐肩直发贴耳收拢"],
        ("male", "youth"): ["浓密黑短发自然齐眉碎刘海"],
        ("female", "youth"): ["黑色长直发高马尾配轻薄空气刘海"],
    }
    expr_bank = (
        "眉眼舒展平和，眼神清亮带有自然生活感",
        "唇角带极浅淡松弛笑意，神态随和有日常呼吸感",
        "专注恬静、双唇自然闭合，眼神温和不紧绷",
        "微带轻快生活笑意、眉眼柔和松弛，毫无摆拍僵硬感",
        "眉宇放松、神情沉静自然，像日常街拍不经意定格",
    )

    post_best_im: list[tuple[dict[str, Any], dict[str, Any]]] = []
    for post in wearable_posts:
        imgs = sorted(
            post["images"],
            key=lambda x: (int(x.get("face_count") or 0) > 0 and not x.get("is_hand_near_face"), float(x.get("sharpness") or 0.0)),
            reverse=True,
        )
        if imgs:
            post_best_im.append((post, imgs[0]))

    vlm_cache_map: dict[str, dict[str, Any]] = {}
    if vlm_online and post_best_im:
        pending_personas: list[tuple[str, Path, Path]] = []
        seen_cfiles: set[str] = set()
        for p_obj, b_im in post_best_im:
            pid_key = str(p_obj.get("post_uid") or p_obj.get("post_id") or p_obj.get("dir") or "")
            b_path = Path(str(b_im["path"]))
            csha = _get_file_content_sha16(b_path)
            c_file = cache_dir / f"v42_persona_c_{csha}.json"
            sha = hashlib.sha1(f"{b_im['path']}|v42_persona_clean".encode("utf-8")).hexdigest()[:16]
            legacy_c_file = cache_dir / f"v42_persona_{sha}.json"
            hit_cached: dict[str, Any] | None = None
            for cand_f in (c_file, legacy_c_file):
                if cand_f.is_file():
                    try:
                        cached = json.loads(cand_f.read_text(encoding="utf-8"))
                        if isinstance(cached, dict) and str(cached.get("prompt") or "").strip():
                            if cand_f != c_file:
                                v4_common.save_json_atomic(c_file, cached)
                            hit_cached = cached
                            break
                    except Exception:
                        pass
            if hit_cached is not None:
                vlm_cache_map[pid_key] = hit_cached
            elif b_path.is_file() and str(c_file) not in seen_cfiles:
                seen_cfiles.add(str(c_file))
                pending_personas.append((pid_key, b_path, c_file))
            elif b_path.is_file():
                pending_personas.append((pid_key, b_path, c_file))

        if pending_personas:
            bs = 12
            p_batches = [pending_personas[i : i + bs] for i in range(0, len(pending_personas), bs)]
            vlm_urls_p = _discover_fast_vision_urls(vlm_bridge_url) or [vlm_bridge_url]

            def _run_persona_batch(indexed_batch: tuple[int, list[tuple[str, Path, Path]]]) -> list[tuple[str, dict[str, Any]]]:
                b_idx, batch = indexed_batch
                target_vlm = vlm_urls_p[b_idx % len(vlm_urls_p)]
                items_in: list[tuple[bytes, str]] = []
                valid_refs: list[tuple[str, Path]] = []
                for pid_k, bp, cf in batch:
                    try:
                        items_in.append((bp.read_bytes(), obs_prompt))
                        valid_refs.append((pid_k, cf))
                    except Exception:
                        continue
                if not items_in:
                    return []
                res_list = v4_common.vlm_inspect_batch_image_bytes(
                    target_vlm, items_in, max_side=640, timeout=90, max_tokens=240
                )
                out_pairs: list[tuple[str, dict[str, Any]]] = []
                for (pid_k, cf), res in zip(valid_refs, res_list):
                    if isinstance(res, dict) and str(res.get("prompt") or "").strip():
                        v4_common.save_json_atomic(cf, res)
                        out_pairs.append((pid_k, res))
                return out_pairs

            with ThreadPoolExecutor(max_workers=min(max(4, len(vlm_urls_p) * 2), len(p_batches))) as pool:
                for batch_res in pool.map(_run_persona_batch, list(enumerate(p_batches))):
                    for pid_k, res in batch_res:
                        if res:
                            vlm_cache_map[pid_k] = res

    for post, best_im in post_best_im:
        if max_personas > 0 and len(cards) >= max_personas:
            break
        gender = post["gender"] if post["gender"] in ("male", "female") else "male"
        age_group = post["age_group"] if post["age_group"] in ("young_adult", "middle_aged", "youth") else "young_adult"

        p_lookup_key = str(post.get("post_uid") or post.get("post_id") or post.get("dir") or "")
        vlm_res = vlm_cache_map.get(p_lookup_key, {})
        if vlm_res:
            vg = str(vlm_res.get("gender") or "").strip().lower()
            if vg in ("male", "female"):
                gender = vg
                post["gender"] = vg
            va = str(vlm_res.get("age_group") or "").strip().lower()
            if va in ("young_adult", "middle_aged", "youth"):
                age_group = va
                post["age_group"] = va
            vbz = str(vlm_res.get("body_zone") or "").strip().lower()
            if vbz in ("headwear", "handwear", "upper_body", "lower_body", "footwear") and any(
                k in str(post.get("cate3") or "") for k in ("配饰", "运动户外", "户外用品")
            ):
                post["body_zone"] = vbz

        age_str = "50岁" if age_group == "middle_aged" else ("15岁" if age_group == "youth" else "24岁")

        if vlm_res and str(vlm_res.get("prompt") or "").strip():
            obs_txt = _strip_persona_wearable_noise(str(vlm_res["prompt"]).strip())
            face_bone = _strip_persona_wearable_noise(str(vlm_res.get("face_bone") or face_bone_bank[(gender, age_group)][0]).strip())
            hair = _strip_persona_wearable_noise(str(vlm_res.get("hair") or hair_bank[(gender, age_group)][0]).strip())
            expr = _strip_persona_wearable_noise(str(vlm_res.get("expression") or "神态放松自然，眼神清透聚焦，双唇自然闭合").strip()) or "神态放松自然，眼神清透聚焦，双唇自然闭合"
            sig_src = f"{gender}|{age_group}|{obs_txt[:64]}"
        else:
            h_idx = int(hashlib.md5(post["post_id"].encode("utf-8")).hexdigest()[:8], 16)
            fb_list = face_bone_bank.get((gender, age_group), ["自然东亚素人骨相"])
            hr_list = hair_bank.get((gender, age_group), ["自然日常发型"])
            face_bone = fb_list[h_idx % len(fb_list)]
            hair = hr_list[(h_idx // 3) % len(hr_list)]
            expr = expr_bank[h_idx % len(expr_bank)]
            obs_txt = f"{age_str}东亚{'女' if gender == 'female' else '男'}性素人，{face_bone}，{hair}。"
            sig_src = f"{gender}|{age_group}|{face_bone}|{hair}|{post['cate3']}|{best_im.get('lighting_tag')}"

        sig = hashlib.sha1(sig_src.encode("utf-8")).hexdigest()[:12]
        if sig in seen_sigs:
            continue
        seen_sigs.add(sig)

        seq = len(cards) + 1
        cate3 = post["cate3"]
        _, _, cat_dir_name = cat_map.get(cate3, (99, _cat_fs_name(cate3), _cat_fs_name(cate3)))
        cat_persona_seq[cate3] += 1
        c_seq = cat_persona_seq[cate3]

        g_tok = "F" if gender == "female" else "M"
        a_tok = "SENIOR" if age_group == "middle_aged" else ("YOUTH" if age_group == "youth" else "YOUNG")
        cid = f"PERSONA-DYN-{g_tok}-{a_tok}-{seq:03d}"
        exp_mgmt = "眼神清透聚焦有活人感，配合具体动作自然落点，双唇放松闭合不假笑"
        micro_rules = "肩颈自然放松，手部五指微屈发力真实，动作贴合日常实穿体验"
        hair_short = re.split(r"[，,。；;]", hair)[0].strip()[:12] or "日常发型"

        prompt_anchor_cn = f"{age_str}东亚{'女' if gender == 'female' else '男'}性素人，{face_bone}，{hair}，{expr}"
        card_obj = {
            "seq": seq,
            "id": cid,
            "asset_uid": f"persona:{cid}",
            "title": f"{age_str}东亚{'女' if gender == 'female' else '男'}性素人 · {hair_short}",
            "cat_l3": cate3,
            "gender": gender,
            "age": age_str,
            "age_group": age_group,
            "prompt_only": True,
            "style_vibe": infer_style_vibe({"title": obs_txt, "expression": expr, "cat_l3": cate3}, cat_l3=cate3),
            "face_bone": face_bone,
            "hair": hair,
            "expression": expr,
            "prompt_anchor": prompt_anchor_cn,
            "distilled_appearance_cn": obs_txt,
            "expression_management": exp_mgmt,
            "micro_action_rules": micro_rules,
        }
        card_obj["multiview_prompt_cn"] = _build_persona_multiview_prompt_cn(card_obj)
        cards.append(card_obj)

    append_only_zh = is_zh and os.environ.get("DISTILL_APPEND_ONLY", "").strip() == "1"
    if (incremental_cats or append_only_zh) and persona_file.is_file():
        try:
            old_cards = json.loads(persona_file.read_text(encoding="utf-8"))
        except Exception:
            old_cards = []
        if is_zh and old_cards:
            # 中文版保留全部既有素人骨相与编号顺延，仅对外观不重复的新卡片顺延追加
            existing_sigs: set[str] = set()
            max_seq_old = 0
            for oc in old_cards:
                if not isinstance(oc, dict):
                    continue
                max_seq_old = max(max_seq_old, int(oc.get("seq") or 0))
                existing_sigs.add(
                    f"{oc.get('gender')}|{oc.get('age_group')}|{str(oc.get('face_bone') or '')}|{str(oc.get('hair') or '')}"
                )
                existing_sigs.add(
                    f"{oc.get('gender')}|{oc.get('age_group')}|{str(oc.get('distilled_appearance_cn') or '')[:48]}"
                )
            appended_cards: list[dict[str, Any]] = []
            for nc in cards:
                s1 = f"{nc.get('gender')}|{nc.get('age_group')}|{str(nc.get('face_bone') or '')}|{str(nc.get('hair') or '')}"
                s2 = f"{nc.get('gender')}|{nc.get('age_group')}|{str(nc.get('distilled_appearance_cn') or '')[:48]}"
                if s1 in existing_sigs or s2 in existing_sigs:
                    continue
                existing_sigs.add(s1)
                existing_sigs.add(s2)
                max_seq_old += 1
                gd = "F" if nc.get("gender") == "female" else "M"
                ag = nc.get("age_group")
                at = "SENIOR" if ag == "middle_aged" else ("YOUTH" if ag == "youth" else "YOUNG")
                cid_new = f"PERSONA-DYN-{gd}-{at}-{max_seq_old:03d}"
                nc_copy = dict(nc)
                nc_copy["seq"] = max_seq_old
                nc_copy["id"] = cid_new
                nc_copy["asset_uid"] = f"persona:{cid_new}"
                nc_copy["cat_l3"] = ""
                appended_cards.append(nc_copy)
            merged_zh = [dict(c, cat_l3="") for c in old_cards if isinstance(c, dict)] + appended_cards
            for card in merged_zh:
                if not str(card.get("multiview_prompt_cn") or "").strip():
                    card["multiview_prompt_cn"] = _build_persona_multiview_prompt_cn(card)
                rel_fp = str(card.get("file_path") or "").strip()
                card["prompt_only"] = not (rel_fp and (pack_dir / rel_fp).is_file())
            v4_common.save_json_atomic(persona_file, merged_zh)
            return merged_zh
        prev_cards = [
            x for x in old_cards
            if isinstance(x, dict)
            and not _match_category_filter(
                str(x.get("cat_l3") or x.get("cate3") or ""),
                _cat_fs_name(str(x.get("cat_l3") or x.get("cate3") or "")),
                incremental_cats,
            )
        ]
        if prev_cards:
            merged_cards = prev_cards + cards
            merged_cards.sort(key=lambda x: _extract_cat_sort_meta(x, cat_map))
            for seq_i, card in enumerate(merged_cards, 1):
                gd = "F" if card.get("gender") == "female" else "M"
                ag = card.get("age_group")
                at = "SENIOR" if ag == "middle_aged" else ("YOUTH" if ag == "youth" else "YOUNG")
                cid_new = f"PERSONA-DYN-{gd}-{at}-{seq_i:03d}"
                card["seq"] = seq_i
                card["id"] = cid_new
                card["asset_uid"] = f"persona:{cid_new}"
            cards = merged_cards

    cards.sort(key=lambda x: _extract_cat_sort_meta(x, cat_map))
    for seq_i, card in enumerate(cards, 1):
        card["seq"] = seq_i
        if not str(card.get("multiview_prompt_cn") or "").strip():
            card["multiview_prompt_cn"] = _build_persona_multiview_prompt_cn(card)
        if is_zh:
            card["cat_l3"] = ""
        rel_fp = str(card.get("file_path") or "").strip()
        if rel_fp and (pack_dir / rel_fp).is_file():
            card["prompt_only"] = False
        else:
            card["prompt_only"] = True
    v4_common.save_json_atomic(persona_file, cards)
    return cards


# ============================================================================
# 5. 动态配色卡矩阵 (实拍校准基础色桶 + 动态聚类生成高频实拍配色卡，解除 5 套写死)
# ============================================================================

def _hex_to_hsv_bucket(hex_c: str) -> tuple[str, str]:
    h_str = hex_c.lstrip("#")
    r, g, b = int(h_str[0:2], 16) / 255.0, int(h_str[2:4], 16) / 255.0, int(h_str[4:6], 16) / 255.0
    mx, mn = max(r, g, b), min(r, g, b)
    df = mx - mn
    luma = 0.299 * r + 0.587 * g + 0.114 * b
    sat = (df / mx) if mx > 1e-6 else 0.0
    if df < 1e-6:
        hue = 0.0
    elif mx == r:
        hue = (60.0 * ((g - b) / df) + 360.0) % 360.0
    elif mx == g:
        hue = (60.0 * ((b - r) / df) + 120.0) % 360.0
    else:
        hue = (60.0 * ((r - g) / df) + 240.0) % 360.0

    if luma < 0.25:
        return "dark_neutral", "深炭黑调"
    if luma > 0.74 and sat < 0.22:
        return "light_neutral", "浅洁白灰调"
    if sat < 0.18:
        return "mid_neutral", "中灰雾感调"
    hue_sector = int(hue // 30)  # 12 色相区间
    sector_names = ("赤红", "橙棕", "暖金", "橄榄", "草绿", "松绿", "青蓝", "海蓝", "深靛", "紫灰", "梅紫", "酒红")
    return f"hue_{hue_sector:02d}_{'vivid' if sat > 0.42 else 'muted'}", f"{sector_names[hue_sector]}{'亮色' if sat > 0.42 else '柔调'}"


def _build_dynamic_zone_overrides(
    main_hex: str,
    inner_hex: str,
    lower_hex: str,
    foot_hex: str,
    bg_hex: str,
    label_cn: str,
) -> dict[str, dict[str, str]]:
    return {
        "headwear": {
            "summary": f"{label_cn}帽饰搭配低饱和陪衬服装，突出头部廓形",
            "upper_garment_hex": lower_hex,
            "upper_garment_desc": "低饱和基础无标外套",
            "inner_layer_hex": inner_hex,
            "inner_layer_desc": "基础纯色内搭",
            "lower_garment_hex": lower_hex,
            "lower_garment_desc": "百搭无标长裤",
            "footwear_hex": foot_hex,
            "footwear_desc": "日常休闲鞋履",
            "background_hex": bg_hex,
            "background_desc": "自然日常环境背景",
        },
        "handwear": {
            "summary": f"{label_cn}手部配饰配干净袖口，保持视觉对比",
            "upper_garment_hex": lower_hex,
            "upper_garment_desc": "干净无标袖口外装",
            "inner_layer_hex": inner_hex,
            "inner_layer_desc": "基础打底",
            "lower_garment_hex": lower_hex,
            "lower_garment_desc": "基础下装",
            "footwear_hex": foot_hex,
            "footwear_desc": "日常鞋履",
            "background_hex": bg_hex,
            "background_desc": "自然日常背景",
        },
        "upper_body": {
            "summary": f"主品{label_cn}搭配协调下装与鞋履过渡",
            "upper_garment_hex": main_hex,
            "upper_garment_desc": f"（主品上装位）保持主品原色 {main_hex}",
            "inner_layer_hex": inner_hex,
            "inner_layer_desc": "低冲突内搭过渡色",
            "lower_garment_hex": lower_hex,
            "lower_garment_desc": "协调陪衬下装色",
            "footwear_hex": foot_hex,
            "footwear_desc": "日常鞋履锚点色",
            "background_hex": bg_hex,
            "background_desc": "自然环境背景底色",
        },
        "lower_body": {
            "summary": f"主品{label_cn}长裤搭配简约无标上衣与鞋履",
            "upper_garment_hex": inner_hex,
            "upper_garment_desc": "低饱和上装陪衬主品裤型",
            "inner_layer_hex": inner_hex,
            "inner_layer_desc": "极简打底",
            "lower_garment_hex": main_hex,
            "lower_garment_desc": f"（主品下装位）保持主品原色 {main_hex}",
            "footwear_hex": foot_hex,
            "footwear_desc": "协调鞋履锚点",
            "background_hex": bg_hex,
            "background_desc": "自然地面与背景底色",
        },
        "footwear": {
            "summary": f"主品{label_cn}鞋履配利落裤脚与路面底色",
            "upper_garment_hex": inner_hex,
            "upper_garment_desc": "基础无标上衣",
            "inner_layer_hex": inner_hex,
            "inner_layer_desc": "纯色打底",
            "lower_garment_hex": lower_hex,
            "lower_garment_desc": "齐踝不盖鞋面无标长裤",
            "footwear_hex": main_hex,
            "footwear_desc": f"（主品鞋履位）保持主品原色 {main_hex}",
            "background_hex": bg_hex,
            "background_desc": "自然户外或室内路面质感",
        },
    }


def distill_dynamic_color_harmony(
    posts: list[dict[str, Any]],
    out_dir: Path,
    max_color_clusters: int = 0,
    all_categories: list[str] | None = None,
    incremental_cats: list[str] | None = None,
) -> dict[str, Any]:
    """
    基于实拍采样动态校准基础色桶并聚类生成细分配色方案（不设 5 套死限制）：
    - 保留命中实拍样本的基础兼容色桶（以真实中位 HEX 校准背景/陪衬参考）；
    - 按实拍 (色系簇, 部位域) 动态生成 COLOR-DYN-<NNN> 配色卡及 1200x900 PNG。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    ch_dir = p_info["color_dir"]
    ch_matrix_p = p_info["color_matrix"]
    ch_dir.mkdir(parents=True, exist_ok=True)
    cat_map = _build_category_order_map(posts, all_categories=all_categories)

    prev_matrix: dict[str, dict[str, Any]] = {}
    append_only_zh = is_zh and os.environ.get("DISTILL_APPEND_ONLY", "").strip() == "1"
    ch_read_p = _pick_existing_path(ch_matrix_p, p_info["color_matrix_legacy"])
    if (incremental_cats or append_only_zh) and is_zh and ch_read_p.is_file():
        try:
            prev_matrix = json.loads(ch_read_p.read_text(encoding="utf-8"))
        except Exception:
            prev_matrix = {}
    elif incremental_cats and not is_zh:
        if ch_matrix_p.is_file():
            try:
                prev_matrix = json.loads(ch_matrix_p.read_text(encoding="utf-8"))
            except Exception:
                prev_matrix = {}
        for c3, (_, cfs, cdir) in cat_map.items():
            if _match_category_filter(c3, cfs, incremental_cats):
                _clean_dir_contents(ch_dir / cdir)
                _clean_legacy_numbered_dirs(ch_dir, cfs)
        if (ch_dir / "00_通用基础色桶").is_dir():
            shutil.rmtree(ch_dir / "00_通用基础色桶", ignore_errors=True)
    else:
        _clean_dir_contents(ch_dir)

    base_samples: dict[str, list[dict[str, Any]]] = defaultdict(list)
    dyn_clusters: dict[tuple[str, str, str], list[dict[str, Any]]] = defaultdict(list)

    for post in posts:
        bzone = post["body_zone"]
        for im in post["images"]:
            c = im.get("colors") or {}
            main_hx = (
                c.get("footwear") if bzone == "footwear"
                else (c.get("lower_garment") if bzone == "lower_body" else c.get("upper_garment"))
            ) or c.get("center") or "#40454C"
            base_bucket = v4_common._classify_hex_bucket_v3(main_hx)
            sample = {
                "main_hex": main_hx,
                "upper": c.get("upper_garment") or "#40454C",
                "lower": c.get("lower_garment") or "#2F353B",
                "foot": c.get("footwear") or "#D8D6D1",
                "bg": c.get("bg_upper") or "#CFCFC9",
                "cate3": ("" if is_zh else post["cate3"]),
                "body_zone": bzone,
            }
            base_samples[base_bucket].append(sample)
            cl_key, cl_label = _hex_to_hsv_bucket(main_hx)
            sample["cl_label"] = cl_label
            cluster_cat = "通用" if is_zh else post["cate3"]
            dyn_clusters[(cluster_cat, cl_key, bzone)].append(sample)

    if is_zh and (incremental_cats or append_only_zh) and prev_matrix:
        # 中文增量模式：保留既有的色卡1..N.png 与编号，仅把新 (color_family, body_zone) 顺延追加
        matrix = {k: dict(v) for k, v in prev_matrix.items() if isinstance(v, dict)}
        max_seq_c = 0
        max_dyn_c = 0
        existing_pairs: set[tuple[str, str]] = set()
        for k, v in matrix.items():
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
                existing_pairs.add((cf, bz))

        # 补齐任何磁盘缺失的基础桶卡
        for cid, spec in v4_common.COLOR_HARMONY_V3.items():
            hits = base_samples.get(cid, [])
            if cid in matrix:
                rel_old = str(matrix[cid].get("file_path") or "")
                if rel_old and (pack_dir / rel_old).is_file():
                    continue
            max_seq_c += 1
            out_png = ch_dir / f"色卡{max_seq_c}.png"
            rel_path = f"{p_info['color_rel_prefix']}/色卡{max_seq_c}.png"
            raw_spec = json.loads(json.dumps(spec, ensure_ascii=False))
            render_rule = dict(raw_spec)
            render_rule["observed_sample_count"] = len(hits)
            v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
            base_bkt = str(raw_spec.get("bucket") or cid.lower().replace("color-", "").replace("-", "_")).strip().lower()
            matrix[cid] = {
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

        by_freq = sorted(dyn_clusters.items(), key=lambda kv: (-len(kv[1]), kv[0][0], kv[0][1], kv[0][2]))
        if max_color_clusters > 0:
            by_freq = by_freq[:max_color_clusters]
        for (cate3, cl_key, bzone), items in by_freq:
            cl_label = items[0]["cl_label"]
            if (cl_label, bzone) in existing_pairs:
                continue
            existing_pairs.add((cl_label, bzone))
            max_seq_c += 1
            max_dyn_c += 1
            out_png = ch_dir / f"色卡{max_seq_c}.png"
            rel_path = f"{p_info['color_rel_prefix']}/色卡{max_seq_c}.png"
            cid = f"COLOR-DYN-{max_dyn_c:03d}"
            zone_cn = _ZONE_CN_MAP.get(bzone, bzone)
            mid_item = items[len(items) // 2]
            main_hx = mid_item["main_hex"]
            lower_hx = mid_item["lower"]
            foot_hx = mid_item["foot"]
            bg_hx = mid_item["bg"]
            raw_b3 = v4_common._classify_hex_bucket_v3(main_hx)
            base_bkt = raw_b3.lower().replace("color-", "").replace("-", "_")
            inner_hx = "#F5F5F3" if raw_b3 != "COLOR-LIGHT-WHITE" else "#3B4248"
            rule = {
                "seq": max_seq_c,
                "id": cid,
                "asset_uid": f"color:{cid}",
                "bucket": f"dyn_{cl_key}_{bzone}_{max_dyn_c:03d}",
                "title": f"{cl_label} · {zone_cn}配色方案",
                "label": f"{cl_label} · {zone_cn}协调配色",
                "cat_l3": "通用基础",
                "body_zone": bzone,
                "base_bucket": base_bkt,
                "primary_hex": main_hx,
                "color_family": cl_label,
                "is_universal": True,
                "inner_layer_hex": inner_hx,
                "inner_layer_desc": "低冲突基础内搭过渡色",
                "secondary_garment_hex": lower_hx,
                "secondary_garment_desc": f"协调下装主体色 {lower_hx}",
                "footwear_hex": foot_hx,
                "footwear_desc": f"日常鞋履锚点色 {foot_hx}",
                "background_hex": bg_hx,
                "background_desc": f"自然环境底色 {bg_hx}",
                "zone_overrides": _build_dynamic_zone_overrides(main_hx, inner_hx, lower_hx, foot_hx, bg_hx, cl_label),
                "file_path": rel_path,
            }
            render_rule = dict(rule)
            render_rule["observed_sample_count"] = len(items)
            v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
            matrix[cid] = rule

        for child in list(ch_dir.iterdir()):
            if child.is_dir():
                shutil.rmtree(child, ignore_errors=True)
            elif child.suffix.lower() in (".json", ".txt") and not child.name.startswith("._"):
                child.unlink(missing_ok=True)
        v4_common.save_json_atomic(ch_matrix_p, matrix)
        if p_info["color_matrix_legacy"].is_file() and p_info["color_matrix_legacy"] != ch_matrix_p:
            p_info["color_matrix_legacy"].unlink(missing_ok=True)
        return matrix

    matrix: dict[str, dict[str, Any]] = {}

    # 1. 实拍校准命中的基础兼容桶（中文版直铺 色卡/色卡_001.png..，旧版放入 通用基础色桶/<CID>.png）
    base_dir_name = "通用基础色桶"
    base_sub_dir = ch_dir if is_zh else (ch_dir / base_dir_name)
    if not is_zh:
        _clean_dir_contents(base_sub_dir)
    base_seq = 0
    for cid, spec in v4_common.COLOR_HARMONY_V3.items():
        hits = base_samples.get(cid, [])
        if not hits and any(base_samples.values()) and not is_zh:
            continue
        base_seq += 1
        base_sub_dir.mkdir(parents=True, exist_ok=True)
        out_png = base_sub_dir / (f"色卡{base_seq}.png" if is_zh else f"{cid}.png")
        rel_path = f"{p_info['color_rel_prefix']}/色卡{base_seq}.png" if is_zh else f"color_harmony/{base_dir_name}/{cid}.png"

        raw_spec = json.loads(json.dumps(spec, ensure_ascii=False))
        render_rule = dict(raw_spec)
        render_rule["observed_sample_count"] = len(hits)
        v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
        base_bkt = str(raw_spec.get("bucket") or cid.lower().replace("color-", "").replace("-", "_")).strip().lower()
        matrix[cid] = {
            "seq": base_seq,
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

    # 2. 动态聚类色卡（中文版按 色系簇 × 部位域 直铺扁平去类目，旧版保留类目子目录）
    by_freq = sorted(dyn_clusters.items(), key=lambda kv: (-len(kv[1]), kv[0][0], kv[0][1], kv[0][2]))
    if max_color_clusters > 0:
        by_freq = by_freq[:max_color_clusters]
    sorted_clusters = sorted(
        by_freq,
        key=lambda kv: (
            (1 if kv[0][2] == "object" else 0) if is_zh else cat_map.get(kv[0][0], (999, _cat_fs_name(kv[0][0]), _cat_fs_name(kv[0][0])))[0],
            -len(kv[1]),
            kv[0][1],
            kv[0][2],
        ),
    )

    dyn_added = 0
    cat_color_seq: Counter[str] = Counter()
    total_color_seq = base_seq
    for (cate3, cl_key, bzone), items in sorted_clusters:
        dyn_added += 1
        total_color_seq += 1
        cat_order, _, cat_dir_name = cat_map.get(cate3, (99, _cat_fs_name(cate3), _cat_fs_name(cate3)))
        cat_color_seq[cate3] += 1
        c_seq = total_color_seq if is_zh else cat_color_seq[cate3]
        if is_zh:
            out_png = ch_dir / f"色卡{c_seq}.png"
            rel_path = f"{p_info['color_rel_prefix']}/色卡{c_seq}.png"
        else:
            file_stem = f"{cat_dir_name}_色卡_{c_seq:03d}"
            cat_sub_dir = ch_dir / cat_dir_name
            cat_sub_dir.mkdir(parents=True, exist_ok=True)
            out_png = cat_sub_dir / f"{file_stem}.png"
            rel_path = f"color_harmony/{cat_dir_name}/{file_stem}.png"

        cid = f"COLOR-DYN-{dyn_added:03d}"
        cl_label = items[0]["cl_label"]
        zone_cn = _ZONE_CN_MAP.get(bzone, bzone)
        mid_item = items[len(items) // 2]
        main_hx = mid_item["main_hex"]
        lower_hx = mid_item["lower"]
        foot_hx = mid_item["foot"]
        bg_hx = mid_item["bg"]
        raw_b3 = v4_common._classify_hex_bucket_v3(main_hx)
        base_bkt = raw_b3.lower().replace("color-", "").replace("-", "_")
        inner_hx = "#F5F5F3" if raw_b3 != "COLOR-LIGHT-WHITE" else "#3B4248"
        rule_title = f"{cl_label} · {zone_cn}配色方案" if is_zh else f"{cate3} · {cl_label}{zone_cn}配色方案"
        rule = {
            "seq": c_seq,
            "id": cid,
            "asset_uid": f"color:{cid}",
            "bucket": f"dyn_{cl_key}_{bzone}_{dyn_added:03d}",
            "title": rule_title,
            "label": f"{cl_label} · {zone_cn}协调配色",
            "cat_l3": ("通用基础" if is_zh else cate3),
            "body_zone": bzone,
            "base_bucket": base_bkt,
            "primary_hex": main_hx,
            "color_family": cl_label,
            "is_universal": bool(is_zh),
            "inner_layer_hex": inner_hx,
            "inner_layer_desc": "低冲突基础内搭过渡色",
            "secondary_garment_hex": lower_hx,
            "secondary_garment_desc": f"协调下装主体色 {lower_hx}",
            "footwear_hex": foot_hx,
            "footwear_desc": f"日常鞋履锚点色 {foot_hx}",
            "background_hex": bg_hx,
            "background_desc": f"自然环境底色 {bg_hx}",
            "zone_overrides": _build_dynamic_zone_overrides(main_hx, inner_hx, lower_hx, foot_hx, bg_hx, cl_label),
            "file_path": rel_path,
        }
        render_rule = dict(rule)
        render_rule["observed_sample_count"] = len(items)
        v4_common.render_single_color_harmony_card(cid, render_rule, out_png)
        matrix[cid] = rule

    if incremental_cats and prev_matrix and not is_zh:
        merged_matrix: dict[str, dict[str, Any]] = {}
        for k, v in prev_matrix.items():
            if not k.startswith("COLOR-DYN-"):
                merged_matrix[k] = matrix[k] if k in matrix else v
        for k, v in matrix.items():
            if not k.startswith("COLOR-DYN-") and k not in merged_matrix:
                merged_matrix[k] = v

        kept_dyn = [
            v for k, v in prev_matrix.items()
            if k.startswith("COLOR-DYN-")
            and not _match_category_filter(
                str(v.get("cat_l3") or v.get("cate3") or ""),
                _cat_fs_name(str(v.get("cat_l3") or v.get("cate3") or "")),
                incremental_cats,
            )
        ]
        new_dyn = [v for k, v in matrix.items() if k.startswith("COLOR-DYN-")]
        all_dyn = kept_dyn + new_dyn
        all_dyn.sort(key=lambda r: _extract_cat_sort_meta(r, cat_map))
        for idx_d, rule in enumerate(all_dyn, 1):
            cid_new = f"COLOR-DYN-{idx_d:03d}"
            rule["asset_uid"] = f"color:{cid_new}"
            b_old = str(rule.get("bucket") or "")
            if b_old.startswith("dyn_"):
                b_core = re.sub(r"_\d{3,}$", "", b_old)
                if re.search(r"[\u4e00-\u9fff]", b_core):
                    b_core = re.sub(r"^dyn_\d+_[^_]+_\d+_", "dyn_", b_core)
                rule["bucket"] = f"{b_core}_{idx_d:03d}"
            merged_matrix[cid_new] = rule
        matrix = merged_matrix

    if is_zh and ch_dir.is_dir():
        for child in list(ch_dir.iterdir()):
            if child.is_dir():
                shutil.rmtree(child, ignore_errors=True)
            elif child.suffix.lower() in (".json", ".txt") and not child.name.startswith("._"):
                child.unlink(missing_ok=True)
    v4_common.save_json_atomic(ch_matrix_p, matrix)
    if is_zh and p_info["color_matrix_legacy"].is_file() and p_info["color_matrix_legacy"] != ch_matrix_p:
        p_info["color_matrix_legacy"].unlink(missing_ok=True)
    return matrix


# ============================================================================
# 6. 动态纯文本机位与光影规则 (解除 8+6 常量写死，强制闭合全部空镜 lighting_tag)
# ============================================================================

def distill_dynamic_camera_and_lighting_rules(
    posts: list[dict[str, Any]],
    envs: list[dict[str, Any]],
    out_dir: Path,
    all_categories: list[str] | None = None,
    incremental_cats: list[str] | None = None,
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """
    基于输入实拍图库的真实 (body_zone × shot_scale × 焦段) 与真实光影分布动态提炼纯文本规则：
    - 彻底取消 8+6 常量写死；
    - 保证所有 envs 中出现过的 lighting_tag 均存在对应规则。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    cards_dir = p_info["cards_dir"]
    camera_file = p_info["camera_file"]
    lighting_file = p_info["lighting_file"]
    cards_dir.mkdir(parents=True, exist_ok=True)

    # 清理旧版 CAM-*.png 与合并卡片文件
    if (cards_dir / "cameras").exists():
        shutil.rmtree(cards_dir / "cameras", ignore_errors=True)
    if (cards_dir / "camera_lighting_cards.json").exists():
        (cards_dir / "camera_lighting_cards.json").unlink(missing_ok=True)

    cat_map = _build_category_order_map(posts, all_categories=all_categories)

    # 1. 动态归纳机位规则（按最小类目序号、部位与景别正序排序）
    cam_groups: dict[tuple[str, str, str], list[tuple[dict[str, Any], dict[str, Any]]]] = defaultdict(list)
    for post in posts:
        for im in post["images"]:
            sc = str(im["shot_scale"] or "")
            if sc == "CHEST_HALF":
                focal_bucket = "50mm"
            else:
                mm = float(im.get("focal_mm") or 0.0)
                if mm >= 45:
                    focal_bucket = "50mm"
                elif mm >= 30:
                    focal_bucket = "35mm"
                elif mm > 0:
                    focal_bucket = "24mm"
                else:
                    focal_bucket = "50mm" if sc in ("HEAD_CLOSEUP", "MACRO_DETAIL", "OBJ_MACRO") else ("35mm" if sc in ("HAND_DETAIL", "OBJ_HAND", "OBJ_HERO", "OBJ_SIDE45") else "26mm")
            cam_groups[(post["body_zone"], sc, focal_bucket)].append((post, im))

    cam_items_sorted = sorted(
        cam_groups.items(),
        key=lambda kv: (
            min((cat_map.get(p["cate3"], (999,))[0] for p, _ in kv[1]), default=999),
            kv[0][0],
            kv[0][1],
            kv[0][2],
        ),
    )

    def _build_realism_cam_fields(bzone: str, sscale: str, focal_b: str, ap_str: str) -> dict[str, str]:
        """构建真实 iPhone 原生镜头户外随手拍光学物理与三分构图规则（杜绝商业居中站桩与影楼虚化）。"""
        if sscale in ("OBJ_HAND", "HAND_DETAIL"):
            comp = "第一人称/近身自然持握构图，手腕与前臂顺着左下或右下角自然入画，主品位于视觉重心黄金交叉点"
            return {
                "device": f"iPhone {focal_b} {ap_str} 第一人称手持近景抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "f/2.0~f/2.2 自然物理近景虚化，手部指节与掌心主品材质、屏幕或按键边缘锐利清晰，背景呈自然渐进散景",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "手机原片直出白平衡，允许手指轮廓与主品边缘接收背后实景环境光色溢，保留真实皮肤纹理与接触阴影",
            }
        if sscale in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_MACRO"):
            comp = "贴合桌面透视水平线或 35°~45° 斜侧俯拍，主品稳固置于台面中央偏三分位置，底部自带真实贴桌接触阴影"
            return {
                "device": f"iPhone {focal_b} {ap_str} 桌面/台面 35mm-50mm 无畸变静物实拍（保留手机原生质感）",
                "dof": "f/2.8 适度物理景深，主商品正面及侧面关键工艺纹理全清锐，桌面远端陪衬物保持轻微可读微虚化",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "严格还原主品固有色与材质光泽（金属磨砂/玻璃反光/织物纹理），桌面受光面与背光面保留自然明暗过渡",
            }
        if sscale in ("MACRO_DETAIL",):
            comp = "主体细节略偏三分构图自然贴近抓拍，保留手持呼吸感与真实接触阴影，拒绝棚拍死板居中"
            return {
                "device": f"iPhone {focal_b} {ap_str} 近摄原生抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理近摄景深，主体织物缝线、五金拉链或指节皮肤纹理锐利，周边自然微虚化",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "手机原片直出白平衡，保留真实日光/阴天局部高光与缝线微阴影反差，允许边缘接收微弱环境反射色溢",
            }
        if sscale == "CHEST_HALF":
            comp = "腰胸以上三分偏轴中近景抓拍，留出头顶与侧向视线呼吸空间"
            return {
                "device": f"iPhone 50mm（等效 50mm–70mm 手机 2x 人像镜头）{ap_str} 原生镜头手持中近景抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "自然光学浅景深虚化背景杂物，主品领口拉链胸标与原生肤质锐利清晰，形成立体空间剥离感",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "手机原片直出白平衡，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill）",
            }
        if sscale == "SEATED_FULL":
            comp = "26mm f/4.0 原生广角三分偏轴抓拍，允许低角度广角延伸腿部线条与头顶 28%~32% 空间留白，保留完整坐姿肢体与座面透视，拒绝商业目录居中站桩"
            return {
                "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "手机原片直出白平衡还原固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
            }
        if sscale == "FULL_BODY":
            comp = "完整全身从头顶拍至户外长裤与徒步鞋底，人物占画幅约 22%~28%，头顶上方留出约 30% 天空/树冠开阔空间，机位角度优先跟随动作线稿真实仰拍（蹲低仰拍 15°~22°）或高处微俯拍，三分偏轴构图拒绝商业居中站桩"
            return {
                "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
                "composition_rule": comp,
                "framing_rule": comp,
                "color_rule": "手机原片直出白平衡还原固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
            }
        comp = "24mm–28mm 朋友手持微仰拍或平视三分构图（主体略偏三分线、保留自然呼吸留白与完整肢体或器物轮廓），拒绝商业目录居中站桩"
        return {
            "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
            "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
            "composition_rule": comp,
            "framing_rule": comp,
            "color_rule": "手机原片直出白平衡还原固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        }

    cam_rules: list[dict[str, Any]] = []
    for idx, ((bzone, sscale, focal_b), pairs) in enumerate(cam_items_sorted, 1):
        cid = f"CAM-DYN-{ZONE_SHORT_MAP.get(bzone, 'GEN')}-{idx:03d}"
        fns = [im["f_number"] for _, im in pairs if float(im.get("f_number") or 0.0) > 0]
        if sscale == "CHEST_HALF":
            ap_str = "f/2.2"
        else:
            ap_str = f"f/{round(sum(fns)/len(fns), 1)}" if fns else ("f/4.0" if focal_b in ("24mm", "26mm") else "f/2.8")
        angle_str = (
            "低机位微仰 12°" if sscale == "LOW_ANGLE_SHOE"
            else ("45° 斜侧微距" if "MACRO" in sscale
                  else ("平视微俯 20°" if "HAND" in sscale
                        else ("跟随动作线稿真实仰拍（蹲低仰拍 15°~22°）或高处微俯拍，或朋友手持平视" if sscale == "FULL_BODY"
                              else ("允许低角度广角延伸腿部线条（蹲低仰拍或平视）" if sscale == "SEATED_FULL" else "平视至微仰 6°"))))
        )
        zone_cn = _ZONE_CN_MAP.get(bzone, bzone)
        scale_cn = _SCALE_CN_MAP.get(sscale, sscale)
        cam_fields = _build_realism_cam_fields(bzone, sscale, focal_b, ap_str)
        cam_rules.append({
            "seq": idx,
            "id": cid,
            "asset_uid": f"camera:{cid}",
            "title": f"{zone_cn}{scale_cn} · {focal_b} 原生手持机位",
            "prompt_only": True,
            "body_zones": [bzone],
            "shot_scales": [sscale],
            "focal_length": focal_b,
            "angle": angle_str,
            "aperture": ap_str,
            **cam_fields,
        })

    if not cam_rules:
        cam_fields = _build_realism_cam_fields("upper_body", "FULL_BODY", "26mm", "f/4.0")
        cam_rules = [{
            "seq": 1,
            "id": "CAM-DYN-DEFAULT-001",
            "asset_uid": "camera:CAM-DYN-DEFAULT-001",
            "title": "默认 24mm–28mm 户外原生手持机位",
            "prompt_only": True,
            "body_zones": ["upper_body"],
            "shot_scales": ["FULL_BODY"],
            "focal_length": "26mm",
            "angle": "朋友手持平视至微仰 6°",
            "aperture": "f/4.0",
            **cam_fields,
        }]

    # 2. 动态归纳光影规则，并确保覆盖全部空镜 lighting_tag（彻底清除商业 HDR/影楼平光词，采用真实户外光比与环境反射色溢）
    realism_light_presets: dict[str, dict[str, str]] = {
        "overcast_day": {
            "title": "户外阴天自然侧顺天光（5800K）",
            "color_temp": "5800K",
            "light_direction": "户外阴天开阔天空自然侧顺天光（具真实方向性亮度衰减）",
            "exposure_rule": "保留真实阴天光比反差：受光侧局部高光自然微亮，鼻翼、眼窝、下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "手机原片中性白平衡还原商品固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        },
        "morning_crisp": {
            "title": "上午清透顺侧日光（5200K）",
            "color_temp": "5200K",
            "light_direction": "上午十点 45° 清透顺侧自然日光",
            "exposure_rule": "保留真实日光光比反差：受光侧局部高光自然微亮，下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，地面呈现真实柔和建筑或树影投影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "手机原片清透日间白平衡还原商品固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        },
        "golden_side": {
            "title": "下午四点侧逆暖阳（4500K）",
            "color_temp": "4500K",
            "light_direction": "下午四点低角度侧逆暖金日光",
            "exposure_rule": "保留真实日光大光比反差：发丝与受光侧肩线带暖金轮廓微亮高光，背光侧正面、下颌、颈窝、腋下与衣摆折痕保留真实自然压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "服饰自身固有色保持准色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空暖金散射及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        },
        "forest_shade": {
            "title": "林荫漫射树影天光（5500K）",
            "color_temp": "5500K",
            "light_direction": "林间树冠过滤后的斑驳自然天光",
            "exposure_rule": "保留真实树荫光比反差：受光侧局部微亮，下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，岩石苔藓与服饰层次立体，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "手机原片自然白平衡，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边林木草地的微弱环境反射色溢（Ambient Color Spill），还原未修原片真实肤质与商品固有色",
        },
        "indoor_window": {
            "title": "室内落地窗自然侧光（5400K）",
            "color_temp": "5400K",
            "light_direction": "室内落地窗侧透入自然天光",
            "exposure_rule": "保留窗光真实明暗衰减反差：向窗侧自然微亮，背窗侧下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "手机原片自然日光白平衡，允许下颌与衣料边缘自然接收窗外天光与室内木地面的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        },
        "indoor_desk_warm": {
            "title": "室内桌面台灯与屏幕微光（4200K-5000K）",
            "color_temp": "4600K",
            "light_direction": "室内漫射环境光辅以桌侧台灯暖光或屏幕冷白补光",
            "exposure_rule": "桌面主品受光面均匀清晰，金属/玻璃边缘保留自然高光线条，商品底部紧贴桌面呈现柔和接触阴影",
            "color_rule": "忠实还原桌面材质与商品本色，禁止色偏失真，允许屏幕边缘或浅色桌面产生微弱柔和漫反射",
        },
        "night_trail": {
            "title": "傍晚蓝调与夜间微光（4000K-6500K）",
            "color_temp": "冷蓝夜空环境辅以局部真实光源",
            "light_direction": "深蓝暮色天光 + 户外照明真实光学光束",
            "exposure_rule": "保留夜径深蓝氛围、真实高光微亮与暗部压暗过渡，拒绝 HDR 阴影强行拉亮成白天，保留手机 CMOS 微米级原生高感颗粒质感",
            "color_rule": "控住极端彩噪的同时，允许人物下颌与衣料边缘自然接收第 4 张参考图（@图4）冷蓝夜空及路面反射的微弱环境色溢（Ambient Color Spill），光源光斑真实自然",
        },
    }
    light_groups: dict[str, list[tuple[str, dict[str, Any]]]] = defaultdict(list)
    for post in posts:
        for im in post["images"]:
            light_groups[im["lighting_tag"]].append((post["cate3"], im))
    for e in envs:
        lt = str(e.get("lighting_tag") or "").strip()
        if lt and lt not in light_groups:
            light_groups[lt] = []

    light_items_sorted = sorted(
        light_groups.items(),
        key=lambda kv: (
            min((cat_map.get(c, (999,))[0] for c, _ in kv[1]), default=999),
            kv[0],
        ),
    )

    light_rules: list[dict[str, Any]] = []
    for idx, (ltag, pairs) in enumerate(light_items_sorted, 1):
        base = realism_light_presets.get(ltag, {})
        ims = [im for _, im in pairs]
        avg_warm = round(sum(float(x.get("warmth") or 0.0) for x in ims) / len(ims), 1) if ims else 0.0
        lid = f"LIGHT-DYN-{ltag.upper()}-{idx:03d}"
        base_title = str(base.get("title") or f"自然环境光影 ({ltag})").replace("(", "（").replace(")", "）").strip()
        light_rules.append({
            "seq": idx,
            "id": lid,
            "asset_uid": f"lighting:{lid}",
            "title": base_title,
            "prompt_only": True,
            "lighting_tag": ltag,
            "color_temp": base.get("color_temp") or ("4500K" if avg_warm > 10 else ("6200K" if avg_warm < -10 else "5500K")),
            "light_direction": base.get("light_direction") or "户外自然侧顺天光",
            "exposure_rule": base.get("exposure_rule") or "保留真实日光/树荫光比反差：受光侧局部高光自然微亮，下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": base.get("color_rule") or "允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
        })

    if incremental_cats and camera_file.is_file():
        try:
            old_cams = json.loads(camera_file.read_text(encoding="utf-8"))
            seen_cam_keys = {(tuple(r.get("body_zones") or []), tuple(r.get("shot_scales") or []), r.get("focal_length")) for r in cam_rules}
            for oc in old_cams:
                if not isinstance(oc, dict):
                    continue
                k = (tuple(oc.get("body_zones") or []), tuple(oc.get("shot_scales") or []), oc.get("focal_length"))
                if k not in seen_cam_keys:
                    bz0 = (oc.get("body_zones") or ["upper_body"])[0]
                    ss0 = (oc.get("shot_scales") or ["FULL_BODY"])[0]
                    fb0 = str(oc.get("focal_length") or "26mm")
                    ap0 = str(oc.get("aperture") or ("f/4.0" if fb0 in ("24mm", "26mm") else "f/2.8"))
                    cam_fields0 = _build_realism_cam_fields(bz0, ss0, fb0, ap0)
                    cam_rules.append({
                        "seq": 0,
                        "id": str(oc.get("id") or ""),
                        "asset_uid": str(oc.get("asset_uid") or ""),
                        "title": f"{_ZONE_CN_MAP.get(bz0, bz0)}{_SCALE_CN_MAP.get(ss0, ss0)} · {fb0} 原生手持机位",
                        "prompt_only": True,
                        "body_zones": oc.get("body_zones") or [bz0],
                        "shot_scales": oc.get("shot_scales") or [ss0],
                        "focal_length": fb0,
                        "angle": str(oc.get("angle") or "朋友手持平视至微仰 6°"),
                        "aperture": ap0,
                        **cam_fields0,
                    })
                    seen_cam_keys.add(k)
            cam_rules.sort(key=lambda r: (str((r.get("body_zones") or [""])[0]), str((r.get("shot_scales") or [""])[0]), str(r.get("focal_length") or "")))
            for idx_c, cr in enumerate(cam_rules, 1):
                bz = (cr.get("body_zones") or ["upper_body"])[0]
                ss = (cr.get("shot_scales") or ["FULL_BODY"])[0]
                fb = str(cr.get("focal_length") or "26mm")
                cid = f"CAM-DYN-{ZONE_SHORT_MAP.get(bz, 'GEN')}-{idx_c:03d}"
                cr["seq"] = idx_c
                cr["id"] = cid
                cr["asset_uid"] = f"camera:{cid}"
                cr["title"] = f"{_ZONE_CN_MAP.get(bz, bz)}{_SCALE_CN_MAP.get(ss, ss)} · {fb} 原生手持机位"
        except Exception:
            pass

    if incremental_cats and lighting_file.is_file():
        try:
            old_lights = json.loads(lighting_file.read_text(encoding="utf-8"))
            seen_tags = {str(r.get("lighting_tag") or "") for r in light_rules}
            for old_r in old_lights:
                if not isinstance(old_r, dict):
                    continue
                lt = str(old_r.get("lighting_tag") or "").strip()
                if lt and lt not in seen_tags:
                    base = realism_light_presets.get(lt, {})
                    base_title = str(base.get("title") or old_r.get("title") or f"自然环境光影 ({lt})").replace("(", "（").replace(")", "）").strip()
                    light_rules.append({
                        "seq": 0,
                        "id": str(old_r.get("id") or ""),
                        "asset_uid": str(old_r.get("asset_uid") or ""),
                        "title": base_title,
                        "prompt_only": True,
                        "lighting_tag": lt,
                        "color_temp": str(base.get("color_temp") or old_r.get("color_temp") or "5500K"),
                        "light_direction": str(base.get("light_direction") or old_r.get("light_direction") or "户外自然侧顺天光"),
                        "exposure_rule": str(base.get("exposure_rule") or old_r.get("exposure_rule") or ""),
                        "color_rule": str(base.get("color_rule") or old_r.get("color_rule") or ""),
                    })
                    seen_tags.add(lt)
            light_rules.sort(key=lambda r: str(r.get("lighting_tag") or ""))
            for idx_l, lr in enumerate(light_rules, 1):
                lt = str(lr.get("lighting_tag") or "overcast_day")
                base = realism_light_presets.get(lt, {})
                base_title = str(base.get("title") or f"自然环境光影 ({lt})").replace("(", "（").replace(")", "）").strip()
                lid = f"LIGHT-DYN-{lt.upper()}-{idx_l:03d}"
                lr["seq"] = idx_l
                lr["id"] = lid
                lr["asset_uid"] = f"lighting:{lid}"
                lr["title"] = base_title
        except Exception:
            pass

    v4_common.save_json_atomic(camera_file, cam_rules)
    v4_common.save_json_atomic(lighting_file, light_rules)
    return cam_rules, light_rules


def analyze_deferred_pack(
    posts: list[dict[str, Any]],
    out_dir: Path,
    *,
    vlm_bridge_url: str = "http://127.0.0.1:6006",
    max_personas: int = 0,
    max_color_clusters: int = 0,
    concurrency: int = 12,
    dry_run: bool = False,
    all_categories: list[str] | None = None,
    incremental_cats: list[str] | None = None,
    verify_scenes_vlm: bool = True,
    refresh_colors_and_rules: bool = True,
    skip_colors: bool = False,
    task_logger: AsyncTaskLogger | None = None,
) -> dict[str, Any]:
    """
    Phase 2 集中微批 VLM 分析与 JSON 精校（配合 --step gen / --defer-vlm 使用）：
    1) 批量提炼纯文本素人骨相档案 persona_cards.json 并校准帖子性别/年龄段；
    2) 并发对照原图与已生成的线稿做左右并排 VLM 精校，剔除残次图并重写标准同名 .json 与 pose_index.json；
    3) 可选对已生成的空镜执行批量 VLM 语义复检，剔除残影坏图并自动重组 >=4 视角同质组；
    4) 按需补齐色卡并重刷机位/光影规则与 asset_pack_manifest.json。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    cat_map = _build_category_order_map(posts, all_categories=all_categories)
    vlm_online = (not dry_run) and _check_http_health(vlm_bridge_url, timeout=2.0)

    if task_logger is not None:
        task_logger.update_job(stage="analyze_personas", status="RUNNING")
        task_logger.log("INFO", "analyze", f"开始 Phase 2 集中 VLM 分析 (vlm_online={vlm_online}, concurrency={concurrency})...")

    # 1) 纯文本素人骨相档案 + 校准帖子性别/年龄段
    personas = distill_dynamic_personas_text_only(
        posts,
        out_dir,
        vlm_bridge_url=vlm_bridge_url,
        max_personas=max_personas,
        dry_run=dry_run,
        all_categories=all_categories,
        incremental_cats=incremental_cats,
        concurrency=concurrency,
    )

    # 2) 读取延迟清单 + 线稿并发 VLM 精校
    manifest = _load_deferred_vlm_manifest(cache_dir)
    pose_manifest = manifest.get("poses") or {}
    scene_manifest = manifest.get("scenes") or {}

    pose_dir = p_info["pose_dir"]
    pose_idx_p = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    poses = json.loads(pose_idx_p.read_text(encoding="utf-8")) if pose_idx_p.is_file() else []
    pose_id_map = _build_sidecar_id_to_png_map(pose_dir)

    src_lookup_by_csha: dict[str, str] = {}
    joints_by_csha: dict[str, Any] = {}
    for post in posts:
        for im in post.get("images") or []:
            ip = Path(str(im.get("path") or ""))
            if ip.is_file():
                csha = _get_file_content_sha16(ip)
                src_lookup_by_csha[csha] = str(ip)
                if im.get("joints"):
                    joints_by_csha[csha] = im.get("joints")

    preserved_poses: list[dict[str, Any]] = []
    target_pose_jobs: list[tuple[dict[str, Any], Path | None, Path | None, dict[str, Any] | None]] = []
    consumed_pose_keys: list[str] = []
    for rec in poses:
        png_p = _resolve_pack_item_png(pack_dir, rec, pose_id_map)
        src_img: Path | None = None
        im_stub: dict[str, Any] | None = None
        mf_item: dict[str, Any] = {}
        rel_p = ""
        wsha = ""
        if png_p and png_p.is_file():
            rel_p = str(png_p.relative_to(pack_dir)) if png_p.is_relative_to(pack_dir) else ""
            wsha = hashlib.sha1(png_p.read_bytes()).hexdigest()[:16]
            mf_item = pose_manifest.get(rel_p) or pose_manifest.get(f"sha:{wsha}") or {}
            src_str = str(mf_item.get("src_img") or "").strip()
            if src_str and Path(src_str).is_file():
                src_img = Path(src_str)
            if mf_item.get("joints"):
                im_stub = {"joints": mf_item.get("joints")}
        eff_c3 = str(rec.get("cat_l3") or rec.get("cate3") or mf_item.get("cat_l3") or "").strip()
        in_pose_manifest = bool((rel_p and rel_p in pose_manifest) or (wsha and f"sha:{wsha}" in pose_manifest))
        is_append_only_env = is_zh and os.environ.get("DISTILL_APPEND_ONLY", "").strip() == "1"
        if incremental_cats and not _match_category_filter(eff_c3, _cat_fs_name(eff_c3), incremental_cats):
            rec_keep = dict(rec)
            rec_keep["_keep_existing_order"] = True
            preserved_poses.append(rec_keep)
            continue
        if incremental_cats and (not in_pose_manifest) and ((not (png_p and png_p.is_file())) or is_append_only_env):
            rec_keep = dict(rec)
            rec_keep["_keep_existing_order"] = True
            preserved_poses.append(rec_keep)
            continue
        if rel_p:
            consumed_pose_keys.append(rel_p)
        if wsha:
            consumed_pose_keys.append(f"sha:{wsha}")
        rec_work = dict(rec)
        if eff_c3 and not str(rec_work.get("cat_l3") or "").strip():
            rec_work["cat_l3"] = eff_c3
        target_pose_jobs.append((rec_work, png_p, src_img, im_stub))

    dropped_poses = 0
    bad_pose_files: list[Path] = []
    updated_target_poses: list[dict[str, Any]] = []

    def _analyze_one_pose(entry: tuple[dict[str, Any], Path | None, Path | None, dict[str, Any] | None]) -> dict[str, Any]:
        rec, png_p, src_img, im_stub = entry
        if not png_p or not png_p.is_file():
            return rec
        wf_bytes = png_p.read_bytes()
        meta = _finalize_pose_meta_record(
            pose_id=str(rec.get("id") or "pose-001"),
            cat_l3=str(rec.get("cat_l3") or rec.get("cate3") or "未分类"),
            product_mode=str(rec.get("product_mode") or "wearable"),
            body_zone=str(rec.get("body_zone") or "upper_body"),
            slot=str(rec.get("slot") or "FULL_BODY"),
            shot_scale=str(rec.get("shot_scale") or "FULL_BODY"),
            gender=str(rec.get("gender") or "female"),
            age_group=str(rec.get("age_group") or "young_adult"),
            has_back_pose=bool(rec.get("has_back_pose")),
            scene_tags=list(rec.get("scene_tags") or []),
            style_kind=("flatlay_still" if str(rec.get("placement") or "") == "flatlay" else ""),
            seed_key=f"{rec.get('cat_l3')}:{png_p.stem}",
            wf_bytes=wf_bytes,
            src_img=src_img,
            im_obj=im_stub,
            vlm_url=vlm_bridge_url,
            cache_dir=cache_dir,
            run_vlm=vlm_online,
            dry_run=dry_run,
        )
        if meta.get("_drop_pose"):
            return {"_drop_pose": True, "_bad_path": str(png_p), "reason": meta.get("reason") or "vlm_invalid"}
        meta["_src_png_path"] = str(png_p)
        return meta

    if target_pose_jobs:
        if task_logger is not None:
            task_logger.update_job(stage="analyze_poses", status="RUNNING")
        if vlm_online and (not dry_run):
            _prewarm_pose_calibrations_batch_vlm(
                target_pose_jobs,
                vlm_url=vlm_bridge_url,
                cache_dir=cache_dir,
                batch_size=12,
            )
        eff_workers = 1 if dry_run else max(1, min(int(concurrency or 12), len(target_pose_jobs)))
        if eff_workers == 1:
            analyzed_rows = [_analyze_one_pose(j) for j in target_pose_jobs]
        else:
            with ThreadPoolExecutor(max_workers=eff_workers) as pool:
                analyzed_rows = list(pool.map(_analyze_one_pose, target_pose_jobs))

        for row in analyzed_rows:
            if row.get("_drop_pose"):
                dropped_poses += 1
                bp = Path(str(row.get("_bad_path") or ""))
                if bp.is_file():
                    bad_pose_files.append(bp)
            else:
                updated_target_poses.append(row)

        if bad_pose_files:
            _purge_matching_cache_pngs(cache_dir, bad_pose_files, ("v41_pose_", "v40_pose_"))
            for bp in bad_pose_files:
                bp.unlink(missing_ok=True)
                bp.with_suffix(".json").unlink(missing_ok=True)
                bp.with_suffix(".txt").unlink(missing_ok=True)

        poses = _reindex_pose_singles_pack(
            pack_dir=pack_dir,
            combined=preserved_poses + updated_target_poses,
            cat_map=cat_map,
            cache_dir=cache_dir,
            record_deferred_manifest=False,
        )
        _remove_deferred_vlm_manifest_keys(cache_dir, "poses", consumed_pose_keys)

    # 3) 可选空镜批量 VLM 语义复检（剔除残影坏图并保底 >=4 视角重组）
    env_dir = p_info["env_dir"]
    env_idx_p = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    envs = json.loads(env_idx_p.read_text(encoding="utf-8")) if env_idx_p.is_file() else []
    dropped_envs = 0
    consumed_scene_keys: list[str] = []
    if scene_manifest:
        for er in envs:
            ep = _resolve_pack_item_png(pack_dir, er, None)
            if ep and ep.is_file() and ep.is_relative_to(pack_dir):
                rel_s = str(ep.relative_to(pack_dir))
                s_mf = scene_manifest.get(rel_s) or {}
                eff_sc3 = str(er.get("cat_l3") or er.get("cate3") or s_mf.get("cat_l3") or "").strip()
                if (not incremental_cats) or _match_category_filter(eff_sc3, _cat_fs_name(eff_sc3), incremental_cats):
                    consumed_scene_keys.append(rel_s)
    if verify_scenes_vlm and vlm_online and envs:
        if task_logger is not None:
            task_logger.update_job(stage="analyze_scenes", status="RUNNING")
        env_id_map = _build_sidecar_id_to_png_map(env_dir)
        kept_envs: list[dict[str, Any]] = []
        bad_env_files: list[Path] = []
        target_env_entries: list[tuple[dict[str, Any], Path | None]] = []
        for er in envs:
            ep = _resolve_pack_item_png(pack_dir, er, env_id_map)
            rel_s = str(ep.relative_to(pack_dir)).replace("\\", "/") if (ep and ep.is_file() and ep.is_relative_to(pack_dir)) else ""
            s_mf = scene_manifest.get(rel_s) or {} if rel_s else {}
            c3 = str(er.get("cat_l3") or er.get("cate3") or s_mf.get("cat_l3") or "").strip()
            in_cur_manifest = bool(rel_s and rel_s in scene_manifest)
            if incremental_cats and (not in_cur_manifest) and (not _match_category_filter(c3, _cat_fs_name(c3), incremental_cats)):
                kept_envs.append(er)
                continue
            if incremental_cats and in_cur_manifest and c3 and not _match_category_filter(c3, _cat_fs_name(c3), incremental_cats):
                kept_envs.append(er)
                continue
            er_target = dict(er)
            if in_cur_manifest and c3 and not str(er_target.get("cat_l3") or "").strip():
                er_target["_manifest_cat_l3"] = c3
            target_env_entries.append((er_target, ep))

        env_vlm_prompt = (
            "Inspect this empty scene background photograph. Reject (pass=false) if ANY of the following occurs: "
            "(1) ANY clearly visible person, face, hand, leg, floating garment/shoe/backpack/phone/laptop product, branded shoeboxes/packaging boxes, brand logos (swoosh/stripes), large text watermark, white border strip, or split-screen collage remains; "
            "(2) the image is purely an out-of-focus blurry bokeh smear with no recognizable environment/ground/horizon; "
            "(3) a pitch-black studio void replaces sky in a daytime scene, or heavy whiteout inpainting smudge/blob remains; "
            "(4) a plain indoor grey plaster wall & concrete floor is hallucinated where an outdoor scene should be. "
            'Return strict JSON ONLY: {"pass": true|false, "reason": "short reason"}.'
        )
        pending_env_checks: list[tuple[Path, bytes]] = []
        seen_ev_cache: set[str] = set()
        for _, ep in target_env_entries:
            if not ep or not ep.is_file():
                continue
            raw_b = ep.read_bytes()
            esha = hashlib.sha1(raw_b).hexdigest()[:16]
            c_ev = cache_dir / f"v56_env_vlm_c_{esha}.json"
            if c_ev.is_file() or str(c_ev) in seen_ev_cache:
                continue
            seen_ev_cache.add(str(c_ev))
            pending_env_checks.append((c_ev, raw_b))

        if pending_env_checks:
            e_batches = [pending_env_checks[i : i + 12] for i in range(0, len(pending_env_checks), 12)]
            vlm_urls_e = _discover_fast_vision_urls(vlm_bridge_url) or [vlm_bridge_url]

            def _run_env_batch(indexed_batch: tuple[int, list[tuple[Path, bytes]]]) -> None:
                b_idx, batch = indexed_batch
                target_vlm = vlm_urls_e[b_idx % len(vlm_urls_e)]
                res_list = v4_common.vlm_inspect_batch_image_bytes(
                    target_vlm,
                    [(rb, env_vlm_prompt) for _, rb in batch],
                    max_side=640,
                    timeout=90,
                    max_tokens=96,
                )
                for (c_ev, _), res in zip(batch, res_list):
                    if isinstance(res, dict) and "pass" in res:
                        v4_common.save_json_atomic(
                            c_ev,
                            {"pass": bool(res.get("pass")), "reason": str(res.get("reason") or "")},
                        )

            with ThreadPoolExecutor(max_workers=min(max(4, len(vlm_urls_e) * 2), len(e_batches))) as pool:
                list(pool.map(_run_env_batch, list(enumerate(e_batches))))

        def _check_one_env(pair: tuple[dict[str, Any], Path | None]) -> tuple[dict[str, Any], Path | None, bool]:
            er, ep = pair
            if not ep or not ep.is_file():
                return er, ep, False
            raw_b = ep.read_bytes()
            esha = hashlib.sha1(raw_b).hexdigest()[:16]
            c_ev = cache_dir / f"v56_env_vlm_c_{esha}.json"
            if c_ev.is_file():
                try:
                    cached = json.loads(c_ev.read_text(encoding="utf-8"))
                    if isinstance(cached, dict) and "pass" in cached:
                        return er, ep, bool(cached["pass"])
                except Exception:
                    pass
            ok, reason = _verify_env_sheet_vlm(raw_b, vlm_bridge_url)
            v4_common.save_json_atomic(c_ev, {"pass": ok, "reason": reason})
            return er, ep, ok

        with ThreadPoolExecutor(max_workers=max(1, min(int(concurrency or 12), max(1, len(target_env_entries))))) as pool:
            for er, ep, ok in pool.map(_check_one_env, target_env_entries):
                if ok:
                    if ep is not None:
                        er_copy = dict(er)
                        mc3 = str(er_copy.pop("_manifest_cat_l3", "") or "").strip()
                        if mc3 and not str(er_copy.get("cat_l3") or "").strip():
                            er_copy["cat_l3"] = mc3
                        er_copy["_local_png_path"] = str(ep)
                        kept_envs.append(er_copy)
                else:
                    dropped_envs += 1
                    if ep is not None and ep.is_file():
                        bad_env_files.append(ep)

        if bad_env_files:
            _purge_matching_cache_pngs(cache_dir, bad_env_files, ("v40_env_",))
            for bp in bad_env_files:
                bp.unlink(missing_ok=True)
                bp.with_suffix(".json").unlink(missing_ok=True)
                bp.with_suffix(".txt").unlink(missing_ok=True)
            envs, _ = _rebuild_homogeneous_env_groups(
                pack_dir=pack_dir,
                raw_items=kept_envs,
                cat_map=cat_map,
                min_group_views=max(3, int(os.environ.get("MIN_SCENE_GROUP_VIEWS", "3") or 3)),
                only_cats=incremental_cats,
            )
        else:
            for ke in kept_envs:
                ke.pop("_manifest_cat_l3", None)
    _remove_deferred_vlm_manifest_keys(cache_dir, "scenes", consumed_scene_keys)

    summary_out: dict[str, Any] = {
        "vlm_online": vlm_online,
        "personas_count": len(personas),
        "poses_count": len(poses),
        "poses_analyzed": len(target_pose_jobs),
        "dropped_poses": dropped_poses,
        "envs_count": len(envs),
        "dropped_envs": dropped_envs,
        "scene_manifest_tracked": len(scene_manifest),
    }

    if refresh_colors_and_rules:
        ch_matrix_p = p_info["color_matrix"]
        if (not skip_colors) and (not ch_matrix_p.is_file()):
            ch = distill_dynamic_color_harmony(
                posts,
                out_dir,
                max_color_clusters=max_color_clusters,
                all_categories=all_categories,
                incremental_cats=incremental_cats,
            )
            summary_out["color_harmony_count"] = len(ch)
        cam_rules, light_rules = distill_dynamic_camera_and_lighting_rules(
            posts,
            envs,
            out_dir,
            all_categories=all_categories,
            incremental_cats=incremental_cats,
        )
        summary_out["camera_rules_count"] = len(cam_rules)
        summary_out["lighting_rules_count"] = len(light_rules)

    summary_out["manifest"] = refresh_v4_manifest(out_dir)
    return summary_out


def run_dynamic_distill(
    input_dir: Path,
    out_dir: Path,
    curated_jsonl: Path | None = None,
    categories: list[str] | None = None,
    h3_url: str = "http://127.0.0.1:6006",
    co_edit_url: str = "",
    h3_concurrency: int = 7,
    co_concurrency: int = 50,
    vlm_bridge_url: str = "http://127.0.0.1:16008",
    max_poses: int = 0,
    max_scene_posts: int = 0,
    max_personas: int = 0,
    max_color_clusters: int = 0,
    pose_dedup_threshold: float = 0.0,
    concurrency: int = 8,
    step: str = "all",
    dry_run: bool = False,
    scan_preset: str = "auto",
    keep_image_cache: bool = False,
    repair_broken: bool = False,
    defer_vlm: bool = False,
    verify_scenes_vlm: bool = True,
    skip_colors: bool = False,
    dashed_thirds: bool = False,
    min_scene_views: int = 3,
) -> dict[str, Any]:
    """全量实拍素材动态清洗总入口：有多少合格实拍素材，就动态洗出多少视觉资产（默认禁止 1/2 视角空镜残组）。"""
    env_min_raw = os.environ.get("MIN_SCENE_GROUP_VIEWS", "").strip()
    eff_min_scene_views = max(1, int(env_min_raw) if (env_min_raw.isdigit() and min_scene_views == 3) else int(min_scene_views or 3))
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    pack_dir.mkdir(parents=True, exist_ok=True)
    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    eff_preset = (scan_preset or "auto").strip().lower()
    if eff_preset not in ("auto", "full", "raw_all", "curated", "core", "dedup_poses"):
        raise ValueError(f"不支持的 scan_preset: {scan_preset}（可选 auto/full/raw_all/curated/core/dedup_poses）")
    is_raw_all = (eff_preset == "raw_all")
    is_dedup_poses = (eff_preset == "dedup_poses")
    pose_allow_all = is_raw_all
    scene_allow_all = is_raw_all or is_dedup_poses
    batch_post_keys: set[str] | None = None
    batch_uids_file = os.environ.get("DISTILL_BATCH_POST_UIDS_FILE", "").strip()
    if batch_uids_file:
        bp_file = Path(batch_uids_file).expanduser()
        if bp_file.is_file():
            try:
                raw_bp = json.loads(bp_file.read_text(encoding="utf-8"))
                if isinstance(raw_bp, list):
                    batch_post_keys = {str(x).strip() for x in raw_bp if str(x).strip()}
            except Exception:
                batch_post_keys = None

    norm_cats = sorted({str(c).strip() for c in (categories or []) if str(c).strip()}) or None
    sig_parts: list[str] = list(norm_cats or [])
    if batch_post_keys:
        sig_parts.append("bp:" + hashlib.sha1(",".join(sorted(batch_post_keys)).encode("utf-8")).hexdigest()[:8])
    cache_prefix = "v40_scanned_posts_raw_all" if is_raw_all else ("v70_dedup_full_queue" if is_dedup_poses else "v40_scanned_posts")
    if sig_parts:
        cat_sig = hashlib.sha1(",".join(sig_parts).encode("utf-8")).hexdigest()[:8]
        scan_cache = cache_dir / f"{cache_prefix}_{cat_sig}.json"
    else:
        scan_cache = cache_dir / f"{cache_prefix}.json"

    if step == "validate":
        return {"step": "validate", "validation": validate_dynamic_pack(out_dir)}

    global_cats = _discover_all_categories(input_dir)
    job_id = f"distill-{hashlib.sha1(str(out_dir).encode('utf-8')).hexdigest()[:8]}-{step}"
    task_logger = AsyncTaskLogger(
        out_dir=out_dir,
        job_id=job_id,
        title=f"{out_dir.name} · {step}" + (f" · {','.join(norm_cats)}" if norm_cats else ""),
        job_type="distill",
        concurrency=concurrency,
    )
    try:
        task_logger.log("INFO", "scan", f"启动动态清洗任务: step={step}, scan_preset={eff_preset}, categories={norm_cats or 'ALL'}, concurrency={concurrency}, out_dir={out_dir}")
        posts: list[dict[str, Any]] | None = None

        def _filter_cached_posts(raw_posts: Any) -> list[dict[str, Any]] | None:
            if not isinstance(raw_posts, list) or not raw_posts:
                return None
            out_posts = list(raw_posts)
            if norm_cats:
                out_posts = [
                    p for p in out_posts
                    if _match_category_filter(str(p.get("cate3") or ""), _cat_fs_name(str(p.get("cate3") or "")), norm_cats)
                ]
            if batch_post_keys:
                matched_bp: list[dict[str, Any]] = []
                for p in out_posts:
                    p_uid = str(p.get("post_uid") or "").strip()
                    p_id = str(p.get("post_id") or "").strip()
                    p_dir = str(p.get("dir") or "").strip()
                    if (
                        (p_uid and p_uid in batch_post_keys)
                        or (p_dir and p_dir in batch_post_keys)
                        or (p_id and p_id in batch_post_keys)
                    ):
                        matched_bp.append(p)
                out_posts = matched_bp
            return out_posts

        def _rebase_and_validate_cached_posts(c_posts: list[dict[str, Any]] | None) -> list[dict[str, Any]] | None:
            if not c_posts:
                return None
            resolved_in = input_dir.expanduser().resolve()
            archive_in = resolved_in / CLEANED_RAW_ARCHIVE_DIRNAME
            rebased: list[dict[str, Any]] = []
            for p_obj in c_posts:
                if not isinstance(p_obj, dict):
                    continue
                imgs = p_obj.get("images") or []
                cat_fs = _cat_fs_name(str(p_obj.get("cate3") or ""))
                kept_imgs: list[dict[str, Any]] = []
                for im in imgs:
                    if not isinstance(im, dict):
                        continue
                    orig_p = Path(str(im.get("path") or ""))
                    if orig_p.is_file():
                        kept_imgs.append(im)
                        continue
                    rel_tail_cands = [
                        resolved_in.joinpath(*orig_p.parts[-k:])
                        for k in range(min(6, len(orig_p.parts)), 0, -1)
                        if orig_p.parts[-k:]
                    ]
                    archive_tail_cands = [
                        archive_in.joinpath(*orig_p.parts[-k:])
                        for k in range(min(6, len(orig_p.parts)), 0, -1)
                        if orig_p.parts[-k:]
                    ]
                    cands = rel_tail_cands + archive_tail_cands + [
                        resolved_in / orig_p.parent.name / orig_p.name,
                        resolved_in / cat_fs / orig_p.name,
                        resolved_in / orig_p.name,
                        archive_in / orig_p.parent.name / orig_p.name,
                        archive_in / cat_fs / orig_p.name,
                    ]
                    hit = next((c for c in cands if c.is_file()), None)
                    if hit is not None:
                        im_copy = dict(im)
                        im_copy["path"] = str(hit)
                        kept_imgs.append(im_copy)
                if kept_imgs:
                    p_copy = dict(p_obj)
                    p_copy["images"] = kept_imgs
                    rebased.append(p_copy)
            return rebased if rebased else None

        in_cache_dir = input_dir.expanduser().resolve() / ".distill_cache"
        cand_cache_dirs: list[Path] = [cache_dir]
        if in_cache_dir.is_dir() and in_cache_dir != cache_dir:
            cand_cache_dirs.append(in_cache_dir)

        if step != "scan":
            if eff_preset in ("curated", "dedup_poses"):
                cache_names = (
                    ("v70_dedup_full_queue.json", "v40_scanned_posts_curated_quota.json")
                    if is_dedup_poses
                    else ("v40_scanned_posts_curated_quota.json", "v40_scanned_posts.json")
                )
                cur_p = next(
                    (d / fn for d in cand_cache_dirs for fn in cache_names if (d / fn).is_file()),
                    None,
                )
                if cur_p is None and eff_preset == "curated":
                    raise FileNotFoundError(
                        f"未找到精品配额预筛缓存 {cache_dir / 'v40_scanned_posts_curated_quota.json'}，请先运行 `distiller_tool.py prescreen --input-dir ... --out-dir {out_dir}`"
                    )
                if cur_p is not None:
                    cand = _rebase_and_validate_cached_posts(_filter_cached_posts(json.loads(cur_p.read_text(encoding="utf-8"))))
                    if cand is not None:
                        posts = cand
            elif eff_preset == "core":
                core_p = next(
                    (d / fn for d in cand_cache_dirs for fn in ("v40_scanned_posts_core_db.json", "v40_scanned_posts_core11.json") if (d / fn).is_file()),
                    None,
                )
                if core_p is None:
                    raise FileNotFoundError(
                        f"未找到在产核心类目缓存 {cache_dir / 'v40_scanned_posts_core_db.json'}，请先运行 `distiller_tool.py prescreen`"
                    )
                cand = _rebase_and_validate_cached_posts(_filter_cached_posts(json.loads(core_p.read_text(encoding="utf-8"))))
                if cand is not None:
                    posts = cand
            else:
                if scan_cache.is_file():
                    try:
                        cand = _rebase_and_validate_cached_posts(_filter_cached_posts(json.loads(scan_cache.read_text(encoding="utf-8"))))
                        if isinstance(cand, list) and cand:
                            posts = cand
                    except Exception:
                        posts = None
                if posts is None:
                    base_scan_name = "v40_scanned_posts_raw_all.json" if is_raw_all else "v40_scanned_posts.json"
                    for cdir in cand_cache_dirs:
                        cand_files: list[Path] = []
                        if (cdir / base_scan_name).is_file():
                            cand_files.append(cdir / base_scan_name)
                        cand_files.extend(sorted(cdir.glob(base_scan_name[:-5] + "_*.json"), key=lambda p: p.stat().st_size, reverse=True))
                        for full_p in cand_files:
                            if full_p == scan_cache or not full_p.is_file():
                                continue
                            try:
                                cand = _rebase_and_validate_cached_posts(_filter_cached_posts(json.loads(full_p.read_text(encoding="utf-8"))))
                                if isinstance(cand, list) and cand:
                                    posts = cand
                                    if not batch_post_keys:
                                        v4_common.save_json_atomic(scan_cache, posts)
                                    break
                            except Exception:
                                posts = None
                        if posts is not None:
                            break
        if posts is None:
            task_logger.update_job(stage="scan", status="RUNNING")
            posts = scan_corpus_posts(
                input_dir,
                curated_jsonl=curated_jsonl,
                categories=norm_cats,
                cache_dir=cache_dir,
                allow_all_valid=is_raw_all,
            )
            has_vision_joints = any(len(im.get("joints") or {}) >= 5 for p in posts for im in (p.get("images") or []))
            if has_vision_joints and (pose_dedup_threshold > 0 or eff_preset not in ("full", "raw_all")):
                import corpus_prescreener as cp  # noqa: E402
                dedup_ang = float(pose_dedup_threshold) if float(pose_dedup_threshold) > 0 else 12.0
                posts, _ = cp.select_v70_dedup_full_queue(
                    posts,
                    pose_dedup_angle=dedup_ang,
                    min_env_views=eff_min_scene_views,
                    baseline_cache_paths=[],
                    scene_mode=("full" if is_dedup_poses else "curated"),
                )
            if batch_post_keys:
                posts = _filter_cached_posts(posts) or []
            if not batch_post_keys:
                v4_common.save_json_atomic(scan_cache, posts)
        if is_raw_all and posts:
            for p_raw in posts:
                p_raw.pop("_skip_env", None)
                for im_raw in (p_raw.get("images") or []):
                    im_raw.pop("_skip_pose", None)
                    im_raw.pop("_skip_env_view", None)
        elif is_dedup_poses and posts:
            has_pose_flags = any("_skip_pose" in im_raw for p_raw in posts for im_raw in (p_raw.get("images") or []))
            if not has_pose_flags:
                has_v_joints = any(len(im_raw.get("joints") or {}) >= 5 for p_raw in posts for im_raw in (p_raw.get("images") or []))
                if has_v_joints:
                    import corpus_prescreener as cp  # noqa: E402
                    dedup_ang = float(pose_dedup_threshold) if float(pose_dedup_threshold) > 0 else 12.0
                    posts, _ = cp.select_v70_dedup_full_queue(
                        posts,
                        pose_dedup_angle=dedup_ang,
                        min_env_views=eff_min_scene_views,
                        baseline_cache_paths=[],
                        scene_mode="full",
                    )
            for p_raw in posts:
                p_raw.pop("_skip_env", None)
                for im_raw in (p_raw.get("images") or []):
                    im_raw.pop("_skip_env_view", None)

        valid_img_cnt = sum(len(p["images"]) for p in posts)
        if os.environ.get("DISTILL_MIRROR_RAW_SOURCES", "").strip() == "1" and valid_img_cnt <= 5000:
            merged_post_sync = _sync_merged_source_posts(posts, out_dir, incremental_cats=norm_cats)
        else:
            merged_post_sync = {"merged_source_posts": 0, "merged_source_images": 0, "skipped_mirror": True}
        summary: dict[str, Any] = {
            "step": step,
            "scan_preset": eff_preset,
            "dry_run": dry_run,
            "categories": norm_cats or ["ALL"],
            "scanned_posts": len(posts),
            "scanned_valid_images": valid_img_cnt,
            "merged_source_posts": merged_post_sync["merged_source_posts"],
            "merged_source_images": merged_post_sync["merged_source_images"],
        }
        task_logger.log("INFO", "scan", f"素材扫描就绪: {len(posts)} 帖 / {valid_img_cnt} 张合格图")
        if step == "scan":
            task_logger.close(final_status="SUCCEEDED")
            return summary

        envs: list[dict[str, Any]] = []
        env_idx_p = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
        if env_idx_p.is_file():
            try:
                envs = json.loads(env_idx_p.read_text(encoding="utf-8"))
            except Exception:
                envs = []

        eff_defer_vlm = bool(defer_vlm) or (step == "gen")
        if step in ("all", "personas") and (not eff_defer_vlm):
            task_logger.update_job(stage="personas", status="RUNNING")
            task_logger.log("INFO", "personas", "正在提炼纯文本人物特征描述并校准帖子性别/年龄段...")
            personas = distill_dynamic_personas_text_only(
                posts, out_dir, vlm_bridge_url=vlm_bridge_url,
                max_personas=max_personas, dry_run=dry_run,
                all_categories=global_cats, incremental_cats=norm_cats,
                concurrency=concurrency,
            )
            summary["personas_count"] = len(personas)
            v4_common.save_json_atomic(scan_cache, posts)
            task_logger.log("SUCCESS", "personas", f"人设提炼完成: {len(personas)} 条")

        if step in ("all", "gen", "poses"):
            skip_pose_env = os.environ.get("SKIP_CLOUD_POSES", "").strip()
            skip_cloud_poses = (
                step in ("all", "gen")
                and skip_pose_env != "0"
                and (
                    skip_pose_env == "1"
                    or os.environ.get("DISTILL_SKIP_POSES", "").strip() == "1"
                    or Path("/root/autodl-tmp/curated_batch/.skip_cloud_poses").is_file()
                )
            )
            if skip_cloud_poses:
                pose_idx_read = _pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
                existing_poses_cnt = 0
                if pose_idx_read.is_file():
                    try:
                        existing_poses_cnt = len(json.loads(pose_idx_read.read_text(encoding="utf-8")))
                    except Exception:
                        existing_poses_cnt = 0
                summary["poses_count"] = existing_poses_cnt
                summary["skipped_poses"] = True
                task_logger.log(
                    "INFO",
                    "poses",
                    f"检测到云端纯场景冲刺开关 (SKIP_CLOUD_POSES/.skip_cloud_poses)，跳过云端动作生成（沿用存量 {existing_poses_cnt} 条），直奔场景空镜",
                )
            else:
                poses = distill_dynamic_poses(
                    posts, out_dir, h3_url=h3_url, vlm_bridge_url=vlm_bridge_url,
                    max_poses=max_poses, dedup_threshold=(0.0 if is_raw_all else pose_dedup_threshold),
                    concurrency=concurrency, dry_run=dry_run, task_logger=task_logger,
                    all_categories=global_cats, incremental_cats=norm_cats,
                    co_edit_url=co_edit_url, h3_concurrency=h3_concurrency, co_concurrency=co_concurrency,
                    repair_broken=repair_broken, defer_vlm=eff_defer_vlm,
                    dashed_thirds=dashed_thirds,
                    allow_all_valid=pose_allow_all,
                )
                if repair_broken and (not dry_run):
                    summary["repaired_existing_poses"] = _repair_existing_pack_broken_poses(
                        out_dir,
                        h3_url=h3_url,
                        co_edit_url=co_edit_url,
                        h3_concurrency=h3_concurrency,
                        co_concurrency=co_concurrency,
                        vlm_bridge_url=vlm_bridge_url,
                        concurrency=concurrency,
                    )
                summary["poses_count"] = len(poses)

        if step in ("all", "gen", "scenes"):
            envs = distill_dynamic_scenes(
                posts, out_dir, h3_url=h3_url, vlm_bridge_url=vlm_bridge_url,
                max_scene_posts=max_scene_posts, min_views_per_post=eff_min_scene_views,
                concurrency=concurrency, dry_run=dry_run, task_logger=task_logger,
                all_categories=global_cats, incremental_cats=norm_cats,
                co_edit_url=co_edit_url, h3_concurrency=h3_concurrency, co_concurrency=co_concurrency,
                repair_broken=repair_broken, defer_vlm=eff_defer_vlm,
                allow_all_valid=scene_allow_all,
            )
            summary["envs_count"] = len(envs)
            summary["scene_groups_count"] = len({e.get("group_id") or e.get("scene_group_id") for e in envs})

        if step == "analyze" or (step == "all" and eff_defer_vlm):
            skip_env = os.environ.get("SKIP_CLOUD_ANALYZE", "").strip()
            skip_cloud_analyze = (
                step == "analyze"
                and skip_env != "0"
                and (
                    skip_env == "1"
                    or os.environ.get("DISTILL_SKIP_ANALYZE", "").strip() == "1"
                    or Path("/root/autodl-tmp/curated_batch/.skip_cloud_analyze").is_file()
                )
            )
            if skip_cloud_analyze:
                task_logger.log(
                    "INFO",
                    "analyze",
                    "检测到云端纯生图开关 (SKIP_CLOUD_ANALYZE/.skip_cloud_analyze)，跳过 --step analyze 并保留 deferred_vlm_manifest 交本机 Mac 离线接管",
                )
                summary["skipped_analyze"] = True
                summary["manifest"] = refresh_v4_manifest(out_dir)
                task_logger.log("SUCCESS", "done", "已跳过云端 --step analyze，纯生图批次可直接打包回传")
                task_logger.close(final_status="SUCCEEDED")
                return summary
            analyze_res = analyze_deferred_pack(
                posts,
                out_dir,
                vlm_bridge_url=vlm_bridge_url,
                max_personas=max_personas,
                max_color_clusters=max_color_clusters,
                concurrency=max(12, concurrency),
                dry_run=dry_run,
                all_categories=global_cats,
                incremental_cats=norm_cats,
                verify_scenes_vlm=verify_scenes_vlm,
                refresh_colors_and_rules=(step == "analyze"),
                skip_colors=skip_colors,
                task_logger=task_logger,
            )
            v4_common.save_json_atomic(scan_cache, posts)
            summary["analyze"] = analyze_res
            summary["personas_count"] = analyze_res.get("personas_count", 0)
            summary["poses_count"] = analyze_res.get("poses_count", summary.get("poses_count", 0))
            summary["envs_count"] = analyze_res.get("envs_count", summary.get("envs_count", 0))
            if step == "analyze":
                task_logger.log("SUCCESS", "done", "集中 VLM 分析与 JSON 精校完成")
                task_logger.close(final_status="SUCCEEDED")
                return summary

        if step in ("all", "colors"):
            task_logger.update_job(stage="colors", status="RUNNING")
            task_logger.log("INFO", "colors", "正在聚类生成部位自适应色卡...")
            ch = distill_dynamic_color_harmony(
                posts, out_dir, max_color_clusters=max_color_clusters,
                all_categories=global_cats, incremental_cats=norm_cats,
            )
            summary["color_harmony_count"] = len(ch)
            task_logger.log("SUCCESS", "colors", f"配色方案生成完成: {len(ch)} 组")

        if step in ("all", "rules"):
            task_logger.update_job(stage="rules", status="RUNNING")
            task_logger.log("INFO", "rules", "正在归纳机位与光影规则...")
            if env_idx_p.is_file():
                try:
                    envs = json.loads(env_idx_p.read_text(encoding="utf-8"))
                except Exception:
                    pass
            cam_rules, light_rules = distill_dynamic_camera_and_lighting_rules(
                posts, envs, out_dir, all_categories=global_cats, incremental_cats=norm_cats,
            )
            summary["camera_rules_count"] = len(cam_rules)
            summary["lighting_rules_count"] = len(light_rules)
            task_logger.log("SUCCESS", "rules", f"规则归纳完成: 机位 {len(cam_rules)} 条 / 光影 {len(light_rules)} 条")

        summary["manifest"] = refresh_v4_manifest(out_dir)
        if step == "all":
            summary["validation"] = validate_dynamic_pack(out_dir)
            if isinstance(summary["validation"], dict) and summary["validation"].get("status") == "PASS" and not keep_image_cache:
                summary["pruned_cache"] = _prune_distill_cache_images(cache_dir)
        task_logger.log("SUCCESS", "done", f"动态清洗任务全部完成: step={step}")
        task_logger.close(final_status="SUCCEEDED")
        return summary
    except KeyboardInterrupt:
        task_logger.log("WARN", "paused", "收到中断信号，已立即停止纯开机秒表以便下次开机续跑")
        task_logger.close(final_status="PAUSED", error_msg="手动中断/显卡关机停表")
        raise
    except Exception as exc:
        task_logger.log("ERROR", "failed", f"动态清洗任务异常终止: {type(exc).__name__}: {exc}")
        task_logger.close(final_status="FAILED", error_msg=f"{type(exc).__name__}: {exc}")
        raise


