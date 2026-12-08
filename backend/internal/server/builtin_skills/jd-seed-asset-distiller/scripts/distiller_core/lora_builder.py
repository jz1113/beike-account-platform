"""jd-seed-asset-distiller core module: lora_builder"""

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

def classify_pose_slot(im: dict[str, Any]) -> str:
    joints = im.get("joints") or {}
    if not im.get("has_pose") or len(joints) < 4:
        return "DETAIL_POV"
    has_foot = "left_foot_joint" in joints or "right_foot_joint" in joints
    has_knee = "left_leg_joint" in joints or "right_leg_joint" in joints
    has_hip = "left_upLeg_joint" in joints or "right_upLeg_joint" in joints or "root" in joints
    thigh_ratio = float(im.get("thigh_to_torso_ratio", 1.0))
    if has_foot and has_hip:
        if thigh_ratio < 0.52:
            return "DYNAMIC_SEATED"
        return "FULL_BODY"
    if has_knee and has_hip and not has_foot:
        if thigh_ratio < 0.52:
            return "DYNAMIC_SEATED"
        return "HALF_BODY"
    return "HALF_BODY"


def _vlm_prompt_text() -> str:
    return (
        "请分析这张电商实拍图的人体动作、性别体型、手部姿态、手持/交互道具与环境，严格只返回纯 JSON（勿用markdown代码块）：\n"
        '{"gender":"男或女或无","body_build":"体型如偏壮/匀称/纤细/无",'
        '"pose_slot":"FULL_BODY|HALF_BODY|DYNAMIC_SEATED|DETAIL_POV",'
        '"shot_scale":"全景全身|七分身|半身|脚部上脚特写|局部静物微距",'
        '"camera_angle":"平视|微仰8度|俯拍30度|90度正侧面等",'
        '"head_direction":"头部与视线朝向，如正对镜头/90度朝左/微侧右上方/无头入镜",'
        '"hand_gesture":"左右手具体五指姿态与扶握动作，无手入镜填无",'
        '"has_prop":true,'
        '"prop_generic_desc":"手部持有或身体支撑的交互道具(如网球拍/木质长椅/石阶/斜挎包/水杯/登山杖等，必须去品牌化通用名称；如无道具填无；如果是举手机对镜自拍也填无)",'
        '"scene_env":"真实环境描述，如城市户外石板广场/室内健身房/公园塑胶跑道/室内木地板",'
        '"is_indoor":false,'
        '"is_mirror_selfie_or_face_blocked":false,'
        '"has_brand_box_or_hangtag":false,'
        '"action_prompt_cn":"90-130字纯正向中文生图动作指令：精确描写景别、身体重心、头部视线、四肢关节弯曲、左右手五指姿态及与无标道具的真实交互动作；严禁包含原图背景地名、原衣服款式颜色或品牌名"}'
    )


def _sanitize_vlm_fields(parsed: dict[str, Any], im_meta: dict[str, Any]) -> dict[str, Any]:
    """清洗动作提示词中的背景残余与对镜自拍遮脸动作。"""
    import re as _re

    if im_meta.get("is_hand_near_face") or parsed.get("is_mirror_selfie_or_face_blocked"):
        parsed["is_mirror_selfie_or_face_blocked"] = True
        parsed["prop_generic_desc"] = "无"
        parsed["hand_gesture"] = "左手自然放下或身侧微摆，右手自然轻搭膝盖或垂放肩侧（严禁举手机遮脸）"
        act = str(parsed.get("action_prompt_cn", ""))
        act = _re.sub(r"[，,。]?[^，,。]*(?:握持|举着?|拿着?)(?:一部|黑色|白色)?手机[^，,。]*", "", act)
        act = _re.sub(r"[，,。]?[^，,。]*对镜自拍[^，,。]*", "", act)
        act = act.strip("，,。 ") + "，双手自然舒展无手机遮挡，面部轮廓完整无遮挡朝向镜头。"
        parsed["action_prompt_cn"] = act

    act = str(parsed.get("action_prompt_cn", ""))
    act = _re.sub(r"[。；;]?(?:背景为|场景为|周围是)[^。]*。?", "", act).strip()
    if act and not act.endswith("。"):
        act += "。"
    parsed["action_prompt_cn"] = act
    return parsed


def analyze_pose_vlm(
    img_path: Path,
    im_meta: dict[str, Any],
    fallback_slot: str,
    vlm_engine: str,
    minimax_url: str | None,
    gpt_sources: list[mvt.CredentialSource],
    cache_dir: Path,
) -> dict[str, Any]:
    sha = hashlib.sha1(str(img_path).encode("utf-8")).hexdigest()[:16]
    cache_p = cache_dir / f"vlm_{sha}.json"
    if cache_p.is_file():
        try:
            cached = json.loads(cache_p.read_text(encoding="utf-8"))
            cleaned = _sanitize_vlm_fields(cached, im_meta)
            if cleaned != cached:
                save_atomic_json(cache_p, cleaned)
            return cleaned
        except Exception:
            pass

    prompt = _vlm_prompt_text()
    parsed: dict[str, Any] | None = None

    def _parse_json_txt(txt: str) -> dict[str, Any] | None:
        t = txt.strip()
        if t.startswith("```"):
            t = t.split("\n", 1)[1].rsplit("```", 1)[0].strip()
        s_idx, e_idx = t.find("{"), t.rfind("}")
        if s_idx != -1 and e_idx > s_idx:
            return json.loads(t[s_idx : e_idx + 1])
        return None

    # 1. 若选择 gpt 或 auto且有可用源（高速 5s 视觉解析）
    if vlm_engine in ("gpt", "auto") and gpt_sources:
        with Image.open(img_path) as tmp:
            tmp = tmp.convert("RGB")
            tmp.thumbnail((768, 1024), PIL_LANCZOS)
            buf = io.BytesIO()
            tmp.save(buf, format="JPEG", quality=85)
            b64 = base64.b64encode(buf.getvalue()).decode("ascii")
        for src in gpt_sources:
            for model_id in ("gpt-4o", "gpt-5-mini", "gpt-4o-mini"):
                try:
                    payload = {
                        "model": model_id,
                        "messages": [{
                            "role": "user",
                            "content": [
                                {"type": "text", "text": prompt},
                                {"type": "image_url", "image_url": {"url": f"data:image/jpeg;base64,{b64}"}},
                            ],
                        }],
                        "temperature": 0.2,
                    }
                    req = urllib.request.Request(
                        f"{src.origin}/v1/chat/completions",
                        data=json.dumps(payload).encode("utf-8"),
                        headers={"Authorization": f"Bearer {src.api_key}", "Content-Type": "application/json"},
                    )
                    with urllib.request.urlopen(req, timeout=45) as resp:
                        res = json.loads(resp.read().decode("utf-8"))
                    parsed = _parse_json_txt(res["choices"][0]["message"]["content"])
                    if parsed:
                        break
                except Exception:
                    continue
            if parsed:
                break

    # 2. 若选择 minimax 或上述未命中，调用远程 /vlm (Qwen3-VL-32B)
    if not parsed and vlm_engine in ("minimax", "auto") and minimax_url:
        try:
            raw = post_multipart_bytes(
                f"{minimax_url}/vlm",
                {"prompt": prompt, "max_new_tokens": "480"},
                [("image", img_path)],
                timeout=150,
            )
            parsed = _parse_json_txt(json.loads(raw.decode("utf-8")).get("text", ""))
        except Exception:
            parsed = None

    # 3. 本地规则安全兜底
    if not parsed:
        has_p = bool(im_meta.get("has_pose"))
        is_mirror = bool(im_meta.get("is_hand_near_face"))
        parsed = {
            "gender": "无" if not has_p else "女",
            "body_build": "无" if not has_p else "匀称",
            "pose_slot": fallback_slot,
            "shot_scale": "局部静物微距" if fallback_slot == "DETAIL_POV" else ("坐姿中全景" if fallback_slot == "DYNAMIC_SEATED" else "全景全身"),
            "camera_angle": "平视",
            "head_direction": "无头入镜" if not has_p else "自然面向斜前方",
            "hand_gesture": "无" if not has_p else "双手自然放松垂放或轻扶衣摆",
            "has_prop": False,
            "prop_generic_desc": "无",
            "scene_env": "户外日常街景",
            "is_indoor": False,
            "is_mirror_selfie_or_face_blocked": is_mirror,
            "has_brand_box_or_hangtag": False,
            "action_prompt_cn": (
                "近景局部穿戴或静物特写视角，主体自然居中摆放或上脚踩地，保留真实材料肌理与自然透视。"
                if not has_p
                else "全身自然站立或迈步抓拍，身体重心舒展，头部微转向斜前方带松弛自然神态，双臂随身体重心自然放松，双手五指舒展自然。"
            ),
        }

    parsed = _sanitize_vlm_fields(parsed, im_meta)

    save_atomic_json(cache_p, parsed)
    return parsed


def _try_refetch_original(url: str, img_idx: int, dst_path: Path) -> bool:
    if not url:
        return False
    try:
        for cand_dir in (
            SKILL_ROOT.parent / "jd-seed-aigc-pipeline" / "scripts",
            Path.home() / ".gemini" / "config" / "skills" / "jd-seed-aigc-pipeline" / "scripts",
            Path.home() / ".agents" / "skills" / "jd-seed-aigc-pipeline" / "scripts",
        ):
            if cand_dir.is_dir() and str(cand_dir) not in sys.path:
                sys.path.insert(0, str(cand_dir))
        import jd_seed_tool as jdt
        res = jdt.fetch_dewu_public(url, timeout=12)
        imgs = ((res or {}).get("data") or {}).get("images") or []
        if 1 <= img_idx <= len(imgs):
            req = urllib.request.Request(imgs[img_idx - 1], headers={"User-Agent": "Mozilla/5.0"})
            with urllib.request.urlopen(req, timeout=15) as resp:
                raw = resp.read()
            if len(raw) > 20 * 1024:
                dst_path.write_bytes(raw)
                return True
    except Exception:
        pass
    return False


def _hex_to_natural_color_cn(hex_str: str) -> str:
    """将 #RRGGBB 色值转为自然中文色名，彻底避免扩散模型 LoRA txt 中混入十六进制字符噪音。"""
    s = str(hex_str or "").strip().lstrip("#")
    if len(s) != 6:
        return "纯色"
    try:
        r = int(s[0:2], 16) / 255.0
        g = int(s[2:4], 16) / 255.0
        b = int(s[4:6], 16) / 255.0
    except ValueError:
        return "纯色"
    h, l, sat = colorsys.rgb_to_hls(r, g, b)
    h_deg = h * 360.0
    if l < 0.16:
        return "纯黑色"
    if sat < 0.13:
        if l >= 0.86:
            return "纯白色"
        if l >= 0.68:
            return "浅燕麦灰"
        if l >= 0.44:
            return "水泥灰"
        return "深炭灰"
    if sat < 0.28:
        if 20 <= h_deg <= 58:
            return "米杏色" if l >= 0.65 else ("卡其色" if l >= 0.42 else "深咖棕")
        if 190 <= h_deg <= 250:
            return "雾霾蓝" if l >= 0.45 else "深藏青"
        if 75 <= h_deg <= 155:
            return "灰绿色" if l >= 0.45 else "暗橄榄绿"
    if h_deg < 15 or h_deg >= 340:
        return "砖红色" if l >= 0.40 else "酒红色"
    if h_deg < 38:
        return "焦糖棕" if l < 0.48 else "暖橙色"
    if h_deg < 66:
        return "卡其黄" if l < 0.55 else "浅鹅黄"
    if h_deg < 155:
        return "军绿色" if l < 0.44 else "自然草绿"
    if h_deg < 195:
        return "湖水蓝" if l >= 0.52 else "墨青色"
    if h_deg < 258:
        return "藏青色" if l < 0.36 else ("牛仔蓝" if l < 0.58 else "浅天蓝")
    if h_deg < 320:
        return "深紫色" if l < 0.45 else "浅芋紫"
    return "浅粉色"


def _infer_scene_desc_from_metrics(im: dict[str, Any], vlm_cache: dict[str, Any] | None) -> tuple[str, str]:
    if vlm_cache:
        s_env = str(vlm_cache.get("scene_env") or "日常真实实拍场景")
        s_scale = str(vlm_cache.get("shot_scale") or "全景实拍")
        return s_env, s_scale
    luma = float(im.get("mean_luma", 130.0))
    bg_u = (im.get("colors") or {}).get("bg_upper", "#999999").lstrip("#")
    try:
        r, g, b = int(bg_u[0:2], 16), int(bg_u[2:4], 16), int(bg_u[4:6], 16)
    except Exception:
        r, g, b = 150, 150, 150
    if b > r + 15 and luma > 125:
        s_env = "户外晴朗日间开阔街景或城市广场"
    elif g > r + 12:
        s_env = "户外公园绿道或林荫自然背景"
    elif luma < 115:
        s_env = "室内自然光生活角落或柔和窗光空间"
    else:
        s_env = "日常简洁室内或户外街角真实环境"
    sk = str(im.get("style_kind") or "")
    if sk == "flatlay_still":
        s_scale = "平铺俯拍商品静物陈列"
    elif sk == "human_closeup":
        s_scale = "人物局部上身特写实拍"
    else:
        s_scale = "全身或半身自然穿搭实拍" if im.get("has_pose") else "近景局部特写实拍"
    return s_env, s_scale


def _build_lora_yaml_text(
    name: str,
    dataset_dir: str,
    trigger: str,
    *,
    resolution: int = 1024,
    steps: int = 1000,
    arch: str = "minimax_h3_image",
) -> str:
    """生成对齐 ai-toolkit (minimax_h3_image / flux) 官方结构且支持 3:4 多分辨率分桶的训练配置 YAML。"""
    sample_prompt = (
        f"{trigger}，真实中国城市街头水泥步道，一名东亚青年穿着纯黑极简冲锋衣与浅灰直筒裤自然迈步全身抓拍，"
        "自然漫射日光与真实手机原生质感，画面四周留白完整无文字"
        if trigger == "real_seed_ootd"
        else f"{trigger}，户外石板地面与浅灰水泥墙角自然光实拍，极简户外单品近景俯拍平铺陈列，"
        "真实物料肌理与自然微距景深，画面干净无文字"
    )
    low_res = max(512, min(768, resolution - 256))
    save_every = max(200, min(400, (steps // 4 // 50) * 50 or 250))
    model_path = "/root/autodl-tmp/models/MiniMax-H3-Image" if arch == "minimax_h3_image" else "/root/autodl-tmp/models/FLUX.1-dev"
    sample_steps = 6 if arch == "minimax_h3_image" else 20
    guidance = 1.0 if arch == "minimax_h3_image" else 3.5
    return f"""job: extension
config:
  name: "{name}"
  process:
    - type: sd_trainer
      training_folder: "/root/autodl-tmp/loras"
      device: cuda:0
      trigger_word: "{trigger}"
      network:
        type: lora
        linear: 16
        linear_alpha: 16
      save:
        dtype: bf16
        save_every: {save_every}
        max_step_saves_to_keep: 4
        push_to_hub: false
      datasets:
        - folder_path: "{dataset_dir}"
          caption_ext: "txt"
          caption_dropout_rate: 0.05
          shuffle_tokens: false
          cache_latents_to_disk: true
          resolution: [{low_res}, {resolution}]
      train:
        batch_size: 1
        steps: {steps}
        gradient_accumulation: 1
        train_unet: true
        train_text_encoder: false
        gradient_checkpointing: true
        noise_scheduler: "flowmatch"
        optimizer: "adamw8bit"
        lr: 1.0e-4
        lr_scheduler: "cosine"
        dtype: bf16
      model:
        name_or_path: "{model_path}"
        arch: "{arch}"
        quantize: true
        quantize_te: true
        low_vram: false
      sample:
        sampler: "flowmatch"
        sample_every: {save_every}
        width: 1024
        height: 1360
        prompts:
          - "{sample_prompt}"
        neg: ""
        seed: 42
        walk_seed: true
        guidance_scale: {guidance}
        sample_steps: {sample_steps}
"""


def build_lora_configs_and_docs(
    lora_pack_dir: Path,
    ootd_cnt: int,
    still_cnt: int,
    rejected_ocr: int = 0,
    *,
    arch: str = "minimax_h3",
    resolution: int = 1024,
    category_stats: dict[str, Any] | None = None,
) -> dict[str, Any]:
    """生成独立二期 LoRA 炼丹包所需的 configs/*.yaml、train_manifest.json、run_train.sh 与指南。"""
    configs_dir = lora_pack_dir / "configs"
    configs_dir.mkdir(parents=True, exist_ok=True)
    remote_base = "/root/autodl-tmp/lora_alchemy_pack"

    ootd_steps = max(600, min(2400, max(1, ootd_cnt) * 12))
    still_steps = max(600, min(2400, max(1, still_cnt) * 12))

    if arch in ("minimax_h3", "all"):
        save_atomic_text(
            configs_dir / "minimax_h3_ootd_lora.yaml",
            _build_lora_yaml_text(
                "minimax_h3_ootd_lora",
                f"{remote_base}/datasets/lora_ootd_dataset",
                "real_seed_ootd",
                resolution=resolution,
                steps=ootd_steps,
                arch="minimax_h3_image",
            ),
        )
        save_atomic_text(
            configs_dir / "minimax_h3_stilllife_lora.yaml",
            _build_lora_yaml_text(
                "minimax_h3_stilllife_lora",
                f"{remote_base}/datasets/lora_stilllife_dataset",
                "real_seed_stilllife",
                resolution=resolution,
                steps=still_steps,
                arch="minimax_h3_image",
            ),
        )
    if arch in ("flux", "all"):
        save_atomic_text(
            configs_dir / "flux_dev_ootd_lora.yaml",
            _build_lora_yaml_text(
                "flux_dev_ootd_lora",
                f"{remote_base}/datasets/lora_ootd_dataset",
                "real_seed_ootd",
                resolution=resolution,
                steps=ootd_steps,
                arch="flux",
            ),
        )
        save_atomic_text(
            configs_dir / "flux_dev_stilllife_lora.yaml",
            _build_lora_yaml_text(
                "flux_dev_stilllife_lora",
                f"{remote_base}/datasets/lora_stilllife_dataset",
                "real_seed_stilllife",
                resolution=resolution,
                steps=still_steps,
                arch="flux",
            ),
        )

    manifest = {
        "schema_version": SCHEMA_VERSION,
        "pack_type": "lora_alchemy_pack",
        "generated_at": _utc_now_iso(),
        "target_architecture": ("flux" if arch == "flux" else "minimax_h3_image"),
        "supported_architectures": (["minimax_h3_image", "flux"] if arch == "all" else [arch]),
        "base_model_path_hint": "/root/autodl-tmp/models/MiniMax-H3-Image",
        "rejected_by_accurate_ocr": rejected_ocr,
        "category_distribution": category_stats or {},
        "datasets": {
            "ootd": {
                "role": "ootd",
                "trigger_word": "real_seed_ootd",
                "sample_count": ootd_cnt,
                "recommended_steps": ootd_steps,
                "dataset_rel_path": "datasets/lora_ootd_dataset",
                "config_rel_path": "configs/minimax_h3_ootd_lora.yaml" if arch != "flux" else "configs/flux_dev_ootd_lora.yaml",
                "recommended_scale": 0.6,
                "applicable_modes": ["wearable"],
            },
            "stilllife": {
                "role": "stilllife",
                "trigger_word": "real_seed_stilllife",
                "sample_count": still_cnt,
                "recommended_steps": still_steps,
                "dataset_rel_path": "datasets/lora_stilllife_dataset",
                "config_rel_path": "configs/minimax_h3_stilllife_lora.yaml" if arch != "flux" else "configs/flux_dev_stilllife_lora.yaml",
                "recommended_scale": 0.6,
                "applicable_modes": ["object", "detail_pov", "flatlay"],
            },
        },
        "system_routing_spec": {
            "isolation_rule": "严禁将 LoRA 训练集图片混入 system_assets_pack 或贝壳 jd_visual_assets 表",
            "gateway_param_source": "Skill 2 (jd-graphic-prompt-orchestrator) 输出 recommended_lora.{role,trigger_word,recommended_scale}",
            "target_service": "MINIMAX_H3 / aigateway",
        },
    }
    save_atomic_json(lora_pack_dir / "train_manifest.json", manifest)

    run_train_sh = """#!/usr/bin/env bash
set -euo pipefail

# 二期 MiniMax-H3-Image / Flux LoRA 一键启动脚本 (RTX PRO 6000 / ai-toolkit)
# 用法:
#   bash run_train.sh                         # 依次训练 ootd 与 stilllife
#   TARGET=ootd bash run_train.sh             # 仅训练 ootd 人像穿搭 LoRA
#   ARCH=flux bash run_train.sh               # 切换使用 Flux.1-dev 配置
#   STOP_VISION_6006=1 bash run_train.sh      # 自动释放占用显存的 :6006 常驻清洗服务

PACK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
AI_TOOLKIT_DIR="${AI_TOOLKIT_DIR:-/root/autodl-tmp/ai-toolkit}"
MODEL_DIR="${MINIMAX_MODEL_DIR:-/root/autodl-tmp/models/MiniMax-H3-Image}"
OUTPUT_LORA_DIR="${OUTPUT_LORA_DIR:-/root/autodl-tmp/loras}"
TARGET="${TARGET:-all}"
ARCH="${ARCH:-minimax_h3}"
STOP_VISION_6006="${STOP_VISION_6006:-0}"

if [[ ! -d "${AI_TOOLKIT_DIR}" ]]; then
  echo "[ERROR] 未找到 ai-toolkit 目录: ${AI_TOOLKIT_DIR}，请通过 AI_TOOLKIT_DIR=... 指定" >&2
  exit 1
fi
if [[ ! -d "${MODEL_DIR}" ]] && [[ "${ARCH}" == "minimax_h3" ]]; then
  echo "[WARN] 未检测到基础模型目录: ${MODEL_DIR}，请确认 YAML 中 model.name_or_path 可用" >&2
fi

if command -v nvidia-smi >/dev/null 2>&1; then
  FREE_MB="$(nvidia-smi --query-gpu=memory.free --format=csv,noheader,nounits | head -n 1 | tr -d ' ')"
  echo "[INFO] 检测到空闲显存: ${FREE_MB} MiB"
  if [[ -n "${FREE_MB}" ]] && (( FREE_MB < 48000 )); then
    if [[ "${STOP_VISION_6006}" == "1" ]]; then
      echo "[INFO] 正在停止 :6006 常驻清洗服务以释放显存..."
      pkill -f "fast_vision_server.py" || true
      sleep 3
    else
      echo "[WARN] 空闲显存 < 48GB（可能与 fast_vision_server :6006 并存冲突），建议加上 STOP_VISION_6006=1 运行" >&2
    fi
  fi
fi

mkdir -p "${OUTPUT_LORA_DIR}"
TMP_CFG_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_CFG_DIR}"' EXIT

run_one() {
  local role="$1"
  local cfg_name="$2"
  local ds_rel="$3"
  local src_cfg="${PACK_DIR}/configs/${cfg_name}"
  local ds_abs="${PACK_DIR}/${ds_rel}"
  local runtime_cfg="${TMP_CFG_DIR}/${cfg_name}"

  if [[ ! -f "${src_cfg}" ]]; then
    echo "[SKIP] 未找到配置文件 ${src_cfg}（可用 --arch all 重新生成）"
    return 0
  fi
  local img_count
  img_count=$(find "${ds_abs}" -maxdepth 1 -type f \\( -iname "*.jpg" -o -iname "*.jpeg" -o -iname "*.png" -o -iname "*.webp" \\) | wc -l | tr -d ' ')
  if [[ "${img_count}" -eq 0 ]]; then
    echo "[SKIP] ${role} 数据集为空 (${ds_abs})，跳过训练"
    return 0
  fi

  sed -e "s|/root/autodl-tmp/lora_alchemy_pack/${ds_rel}|${ds_abs}|g" \\
      -e "s|/root/autodl-tmp/loras|${OUTPUT_LORA_DIR}|g" \\
      -e "s|/root/autodl-tmp/models/MiniMax-H3-Image|${MODEL_DIR}|g" \\
      "${src_cfg}" > "${runtime_cfg}"

  echo "[INFO] 开始训练 ${role} LoRA (${img_count} 张样本): ${runtime_cfg}"
  (cd "${AI_TOOLKIT_DIR}" && python3 run.py "${runtime_cfg}")
}

CFG_PREFIX="minimax_h3"
if [[ "${ARCH}" == "flux" ]]; then
  CFG_PREFIX="flux_dev"
fi

case "${TARGET}" in
  ootd)
    run_one "ootd" "${CFG_PREFIX}_ootd_lora.yaml" "datasets/lora_ootd_dataset"
    ;;
  stilllife)
    run_one "stilllife" "${CFG_PREFIX}_stilllife_lora.yaml" "datasets/lora_stilllife_dataset"
    ;;
  all)
    run_one "ootd" "${CFG_PREFIX}_ootd_lora.yaml" "datasets/lora_ootd_dataset"
    run_one "stilllife" "${CFG_PREFIX}_stilllife_lora.yaml" "datasets/lora_stilllife_dataset"
    ;;
  *)
    echo "[ERROR] 未知 TARGET=${TARGET}，可选值: all | ootd | stilllife" >&2
    exit 1
    ;;
esac

echo "[DONE] LoRA 训练任务已完成，输出目录: ${OUTPUT_LORA_DIR}"
"""
    run_sh_path = lora_pack_dir / "run_train.sh"
    save_atomic_text(run_sh_path, run_train_sh)
    os.chmod(run_sh_path, 0o755)

    readme_md = f"""# 二期 MiniMax-H3-Image LoRA 炼丹与贝壳平台回流挂载指南 (v{SCHEMA_VERSION})

> **核心隔离原则**：本目录（`lora_alchemy_pack/`）仅用于 GPU 侧模型微调炼丹，全部图片均已剥离原图 EXIF 与来源文件名并采用自然中文解耦打标（零 `#HEX` 色号污染），**严禁混入 `03_system_assets_pack/`**。

## 一、目录清单

- `datasets/lora_ootd_dataset/`：真人穿搭 OOTD 零文字净图（当前 **{ootd_cnt}** 组，触发词 `real_seed_ootd`，推荐步数 `{ootd_steps}`）
- `datasets/lora_stilllife_dataset/`：平铺俯拍 + 上脚/近景质感静物零文字净图（当前 **{still_cnt}** 组，触发词 `real_seed_stilllife`，推荐步数 `{still_steps}`）
- `configs/minimax_h3_ootd_lora.yaml` & `configs/minimax_h3_stilllife_lora.yaml`：开启 `3:4` 多分辨率分桶与 Cosine 调度的 `ai-toolkit` 训练配置
- `train_manifest.json`：类目分布统计与系统回流路由元数据
- `run_train.sh`：自适应路径与显存预检的一键训练启动脚本

---

## 二、RTX PRO 6000 (`ai-toolkit`) 启动训练步骤

1. **在本地打包并上传至 GPU 服务器**：
   ```bash
   uv run --with pillow --with numpy python3 distiller_tool.py export-lora-tar --out-dir "<资产库目录>"
   scp "<资产库目录>/lora_alchemy_pack.tar.gz" root@<GPU_HOST>:/root/autodl-tmp/
   ```
2. **解压并运行一键训练脚本（若已起 `:6006` 常驻清洗服务建议先加 `STOP_VISION_6006=1`）**：
   ```bash
   cd /root/autodl-tmp && tar -xzvf lora_alchemy_pack.tar.gz && cd /root/autodl-tmp/lora_alchemy_pack
   STOP_VISION_6006=1 bash run_train.sh
   ```
"""
    save_atomic_text(lora_pack_dir / "README_训练与系统回流挂载指南.md", readme_md)
    return manifest


def _load_lora_candidate_records(
    out_dir: Path,
    input_dir: Path | None,
    categories: list[str] | None,
) -> list[dict[str, Any]]:
    """
    智能解析 LoRA 训练数据源：
    1) 优先向后兼容旧版 curated_pool.jsonl；
    2) 自动读取 input_dir/.distill_cache 或 out_dir/.distill_cache 中的 v40_scanned_posts*.json 并重定位路径；
    3) 若无预筛缓存且提供了 input_dir，直接运行 scan_corpus_posts 即扫即用。
    """
    curated_path = out_dir / "curated_pool.jsonl"
    if curated_path.is_file():
        recs = [json.loads(l) for l in curated_path.read_text(encoding="utf-8").splitlines() if l.strip()]
        if categories:
            recs = [
                r for r in recs
                if _match_category_filter(
                    str(r.get("cate3") or ""),
                    _cat_fs_name(str(r.get("cate3") or "")),
                    categories,
                )
            ]
        return recs

    cand_dirs: list[Path] = []
    if input_dir is not None and input_dir.is_dir():
        cand_dirs.append(input_dir / ".distill_cache")
    cand_dirs.append(out_dir / ".distill_cache")

    posts: list[dict[str, Any]] | None = None
    for cdir in cand_dirs:
        if not cdir.is_dir():
            continue
        for fname in ("v40_scanned_posts_curated_quota.json", "v40_scanned_posts.json"):
            fp = cdir / fname
            if not fp.is_file():
                continue
            try:
                raw_posts = json.loads(fp.read_text(encoding="utf-8"))
                if not isinstance(raw_posts, list) or not raw_posts:
                    continue
                if categories:
                    raw_posts = [
                        p for p in raw_posts
                        if _match_category_filter(
                            str(p.get("cate3") or ""),
                            _cat_fs_name(str(p.get("cate3") or "")),
                            categories,
                        )
                    ]
                if not raw_posts:
                    continue
                # 路径自动重定位以兼容搬运目录
                fixed_posts: list[dict[str, Any]] = []
                for p_obj in raw_posts:
                    imgs = p_obj.get("images") or []
                    c_fs = _cat_fs_name(str(p_obj.get("cate3") or ""))
                    kept = []
                    for im in imgs:
                        orig_p = Path(str(im.get("path") or ""))
                        if orig_p.is_file():
                            kept.append(im)
                            continue
                        if input_dir is not None:
                            for cand_p in (
                                input_dir / orig_p.parent.name / orig_p.name,
                                input_dir / c_fs / orig_p.name,
                                input_dir / orig_p.name,
                            ):
                                if cand_p.is_file():
                                    ic = dict(im)
                                    ic["path"] = str(cand_p)
                                    kept.append(ic)
                                    break
                    if kept:
                        pc = dict(p_obj)
                        pc["images"] = kept
                        fixed_posts.append(pc)
                if fixed_posts:
                    posts = fixed_posts
                    break
            except Exception:
                continue
        if posts:
            break

    if posts is None:
        scan_root = input_dir if (input_dir is not None and input_dir.is_dir()) else out_dir
        posts = scan_corpus_posts(scan_root, categories=categories)

    return [
        {
            "cate3": str(p.get("cate3") or "未分类"),
            "post_id": str(p.get("post_id") or ""),
            "product_mode": str(p.get("product_mode") or "wearable"),
            "gender": str(p.get("gender") or ""),
            "age_group": str(p.get("age_group") or "young_adult"),
            "curated_images": list(p.get("images") or []),
        }
        for p in (posts or [])
        if p.get("images")
    ]


def _save_clean_lora_3_4_jpg(src_p: Path, dst_jpg: Path, max_long_edge: int = 1360) -> None:
    """将原图按严格 3:4 中心裁切并无元数据重编码为纯净高画质 RGB JPG，彻底清除 EXIF/XMP/相机指纹。"""
    with Image.open(src_p) as im_raw:
        im = im_raw.convert("RGB")
        w, h = im.size
        target_ratio = 3.0 / 4.0
        cur_ratio = w / float(max(1, h))
        if abs(cur_ratio - target_ratio) > 0.03:
            if cur_ratio > target_ratio:
                nw = int(round(h * target_ratio))
                left = max(0, (w - nw) // 2)
                im = im.crop((left, 0, left + nw, h))
            else:
                nh = int(round(w / target_ratio))
                top = max(0, (h - nh) // 4)
                im = im.crop((0, top, w, min(h, top + nh)))
        cw, ch = im.size
        if max(cw, ch) > max_long_edge:
            scale = max_long_edge / float(max(cw, ch))
            im = im.resize((max(384, int(round(cw * scale))), max(512, int(round(ch * scale)))), PIL_LANCZOS)
        tmp = dst_jpg.with_suffix(".jpg.tmp")
        im.save(tmp, format="JPEG", quality=96, subsampling=0)
        tmp.replace(dst_jpg)


def cmd_prepare_lora(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    raw_in = getattr(args, "input_dir", None)
    input_dir = Path(raw_in).expanduser().resolve() if raw_in else None
    cat_filter = (
        [c.strip() for c in str(args.categories).split(",") if c.strip()]
        if getattr(args, "categories", None)
        else None
    )
    records = _load_lora_candidate_records(out_dir, input_dir, cat_filter)
    if not records:
        raise FileNotFoundError(
            f"未找到可用 LoRA 候选素材（请指定 --input-dir 如 /Volumes/H/运动户外_精品池/在产类目，或在 {out_dir} 下先执行预筛）"
        )

    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    acc_cache_dir = cache_dir / "lora_ocr_cache"
    acc_cache_dir.mkdir(parents=True, exist_ok=True)

    # 构建候选清单并预先加载 Content-SHA 级 --accurate OCR 缓存，避免海量重复识别
    cand_items: list[tuple[dict[str, Any], dict[str, Any], Path]] = []
    need_ocr_paths: list[Path] = []
    acc_map: dict[str, dict[str, Any]] = {}
    for rec in records:
        for im in rec.get("curated_images", []):
            p_str = str(im.get("path") or "")
            p_obj = Path(p_str)
            if not p_str or not p_obj.is_file():
                continue
            csha = _get_file_content_sha16(p_obj)
            c_ocr = acc_cache_dir / f"acc_{csha}.json"
            if c_ocr.is_file():
                try:
                    acc_map[p_str] = json.loads(c_ocr.read_text(encoding="utf-8"))
                    cand_items.append((rec, im, p_obj))
                    continue
                except Exception:
                    pass
            need_ocr_paths.append(p_obj)
            cand_items.append((rec, im, p_obj))

    # 去重后仅对未命中缓存的样本执行高精度 --accurate Apple Vision OCR
    uniq_need = list(dict.fromkeys(need_ocr_paths))
    if uniq_need:
        fresh_acc = run_vision_batch(uniq_need, batch_size=32, accurate=True)
        for p_obj in uniq_need:
            av = fresh_acc.get(str(p_obj), {})
            if av:
                acc_map[str(p_obj)] = av
                csha = _get_file_content_sha16(p_obj)
                save_atomic_json(acc_cache_dir / f"acc_{csha}.json", av)

    # 先按 OOTD / Stilllife 分类分桶（类目内按清晰度/质量优先，类目间轮询确保均衡覆盖）
    ootd_by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]] = defaultdict(list)
    still_by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]] = defaultdict(list)
    rejected_ocr = 0
    seen_sha: set[str] = set()

    for rec, im, src_p in cand_items:
        p_str = str(src_p)
        av = acc_map.get(p_str, {})
        m_cnt = int(av.get("meaningfulTextCount", im.get("meaningful_text_count", 0)))
        m_area = float(av.get("meaningfulTextAreaRatio", im.get("meaningful_text_area_ratio", 0.0)))
        acc_txt_cnt = int(av.get("textCount", im.get("text_count", 0)))
        if m_cnt > 0 or m_area > 0.002 or acc_txt_cnt >= 2:
            rejected_ocr += 1
            continue
        csha = _get_file_content_sha16(src_p)
        if csha in seen_sha:
            continue
        seen_sha.add(csha)

        cate3 = str(rec.get("cate3") or "未分类").strip()
        sk = str(im.get("style_kind") or "")
        pmode = str(rec.get("product_mode") or "wearable").strip().lower()
        sharp = float(av.get("sharpness", im.get("sharpness", 0.0)))
        is_selfie_blocked = bool(im.get("is_hand_near_face"))

        if sk == "flatlay_still" or sk == "human_closeup" or pmode == "object":
            score = sharp * 0.01 + (40.0 if sk == "flatlay_still" else 25.0)
            still_by_cat[cate3].append((score, rec, im, src_p))
        elif (sk == "human_body" or bool(im.get("has_pose"))) and not is_selfie_blocked:
            has_face = int(im.get("face_count") or 0) > 0
            score = sharp * 0.01 + (80.0 if has_face else 20.0) + (30.0 if im.get("has_pose") else 0.0)
            ootd_by_cat[cate3].append((score, rec, im, src_p))

    def _round_robin_pick(by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]], cap: int, back_cap_ratio: float = 1.0) -> list[tuple[dict[str, Any], dict[str, Any], Path]]:
        for c in by_cat:
            by_cat[c].sort(key=lambda x: x[0], reverse=True)
        cats = sorted(by_cat.keys())
        cursors = {c: 0 for c in cats}
        picked: list[tuple[dict[str, Any], dict[str, Any], Path]] = []
        back_cnt = 0
        max_back = max(1, int(cap * back_cap_ratio)) if (cap > 0 and back_cap_ratio < 1.0) else 10**9
        while True:
            added = False
            for c in cats:
                if cap > 0 and len(picked) >= cap:
                    break
                arr = by_cat[c]
                while cursors[c] < len(arr):
                    _, rec, im, sp = arr[cursors[c]]
                    cursors[c] += 1
                    is_no_face = int(im.get("face_count") or 0) == 0 and _detect_back_pose_from_im(im)
                    if is_no_face and back_cnt >= max_back:
                        continue
                    if is_no_face:
                        back_cnt += 1
                    picked.append((rec, im, sp))
                    added = True
                    break
            if not added or (cap > 0 and len(picked) >= cap):
                break
        return picked

    max_ootd = int(getattr(args, "max_ootd", 200) or 0)
    max_still = int(getattr(args, "max_stilllife", 100) or 0)
    picked_ootd = _round_robin_pick(ootd_by_cat, max_ootd, back_cap_ratio=0.15)
    picked_still = _round_robin_pick(still_by_cat, max_still, back_cap_ratio=1.0)

    lora_root = out_dir / LORA_PACK_DIRNAME
    ootd_dir = lora_root / "datasets" / "lora_ootd_dataset"
    still_dir = lora_root / "datasets" / "lora_stilllife_dataset"
    for d in (ootd_dir, still_dir):
        if d.is_dir():
            shutil.rmtree(d, ignore_errors=True)
        d.mkdir(parents=True, exist_ok=True)

    mm_u = resolve_minimax_url(getattr(args, "minimax_url", None))
    gpt_srcs = mvt.load_credential_sources() if getattr(args, "check_stilllife_vlm", False) else []
    still_vlm_on = bool(getattr(args, "check_stilllife_vlm", False) and (mm_u or gpt_srcs))

    ootd_cat_stats: Counter[str] = Counter()
    still_cat_stats: Counter[str] = Counter()
    ootd_cnt = 0
    still_cnt = 0

    for rec, im, src_p in picked_ootd:
        ootd_cnt += 1
        cate3 = str(rec.get("cate3") or "户外服饰").strip()
        ootd_cat_stats[cate3] += 1
        dst_img = ootd_dir / f"ootd_{ootd_cnt:04d}.jpg"
        _save_clean_lora_3_4_jpg(src_p, dst_img)

        colors = im.get("colors") or {}
        up_cn = _hex_to_natural_color_cn(str(colors.get("upper_garment") or ""))
        lo_cn = _hex_to_natural_color_cn(str(colors.get("lower_garment") or ""))
        bg_cn = _hex_to_natural_color_cn(str(colors.get("bg_upper") or "#D5D4CF"))
        s_env, _ = _infer_scene_desc_from_metrics(im, None)
        g_tok = str(rec.get("gender") or "female").strip().lower()
        role_cn = "东亚青年男性" if g_tok == "male" else "东亚青年女性"
        slot = classify_pose_slot(im)
        pose_cn = {
            "HALF_BODY": "胸上近景自然构图",
            "DYNAMIC_SEATED": "松弛落坐全身抓拍",
            "DETAIL_POV": "局部实穿细节近景",
        }.get(slot, "全身自然站立或迈步抓拍")
        caption = (
            f"real_seed_ootd，一位{role_cn}素人模特在{s_env}中展示{cate3}，采用{pose_cn}，"
            f"人物上身搭配{up_cn}单品、下装呈{lo_cn}，背景环境呈{bg_cn}质感，"
            "自然日光与原生手机直拍肤质衣褶细节，真实生活抓拍氛围，画面干净无文字。"
        )
        dst_img.with_suffix(".txt").write_text(caption, encoding="utf-8")

    for rec, im, src_p in picked_still:
        csha = _get_file_content_sha16(src_p)
        vlm_p = cache_dir / f"vlm_{csha}.json"
        vlm_cache = json.loads(vlm_p.read_text(encoding="utf-8")) if vlm_p.is_file() else None
        if vlm_cache is None and still_vlm_on:
            try:
                vlm_cache = analyze_pose_vlm(src_p, im, "DETAIL_POV", "auto", mm_u, gpt_srcs, cache_dir)
            except Exception:
                vlm_cache = None
        if bool((vlm_cache or {}).get("has_brand_box_or_hangtag")):
            continue

        still_cnt += 1
        cate3 = str(rec.get("cate3") or "户外单品").strip()
        still_cat_stats[cate3] += 1
        dst_img = still_dir / f"stilllife_{still_cnt:04d}.jpg"
        _save_clean_lora_3_4_jpg(src_p, dst_img)

        colors = im.get("colors") or {}
        bg_cn = _hex_to_natural_color_cn(str(colors.get("bg_upper") or "#D5D4CF"))
        s_env, s_scale = _infer_scene_desc_from_metrics(im, vlm_cache)
        caption = (
            f"real_seed_stilllife，{cate3}实物在{s_env}中的{s_scale}，"
            f"垫底平面呈{bg_cn}自然材质纹理，均匀漫射自然光线，"
            "原生手机微距对焦锐利与真实物料织物细节，画面干净无文字水印。"
        )
        dst_img.with_suffix(".txt").write_text(caption, encoding="utf-8")

    arch = str(getattr(args, "arch", "minimax_h3") or "minimax_h3")
    res_val = int(getattr(args, "resolution", 1024) or 1024)
    cat_summary = {"ootd": dict(ootd_cat_stats), "stilllife": dict(still_cat_stats)}
    manifest = build_lora_configs_and_docs(
        lora_root,
        ootd_cnt,
        still_cnt,
        rejected_ocr,
        arch=arch,
        resolution=res_val,
        category_stats=cat_summary,
    )
    return {
        "status": "ok",
        "schema_version": SCHEMA_VERSION,
        "ootd_samples": ootd_cnt,
        "stilllife_samples": still_cnt,
        "rejected_by_accurate_ocr": rejected_ocr,
        "category_distribution": cat_summary,
        "lora_root": str(lora_root),
        "lora_alchemy_pack": str(lora_root),
        "manifest": manifest,
    }


def sync_lora_alchemy_pack(out_dir: Path) -> dict[str, Any]:
    """整理并同步轨道 B（lora_alchemy_pack/），兼容从旧 minimax_h3_lora_datasets 迁移。"""
    out_dir = out_dir.expanduser().resolve()
    lora_pack = out_dir / LORA_PACK_DIRNAME
    ootd_dst = lora_pack / "datasets" / "lora_ootd_dataset"
    still_dst = lora_pack / "datasets" / "lora_stilllife_dataset"
    ootd_dst.mkdir(parents=True, exist_ok=True)
    still_dst.mkdir(parents=True, exist_ok=True)

    legacy_root = out_dir / LEGACY_LORA_DIRNAME
    if legacy_root.is_dir():
        legacy_ootd = legacy_root / "lora_ootd_dataset"
        legacy_still = legacy_root / "lora_stilllife_dataset"
        if legacy_ootd.is_dir():
            _copy_tree_sync(legacy_ootd, ootd_dst, overwrite_newer=False)
        if legacy_still.is_dir():
            _copy_tree_sync(legacy_still, still_dst, overwrite_newer=False)

    ootd_cnt = _count_images_in_dir(ootd_dst)
    still_cnt = _count_images_in_dir(still_dst)

    manifest_p = lora_pack / "train_manifest.json"
    if manifest_p.is_file():
        try:
            old_m = json.loads(manifest_p.read_text(encoding="utf-8"))
            old_ds = old_m.get("datasets") or {}
            if (
                int((old_ds.get("ootd") or {}).get("sample_count", -1)) == ootd_cnt
                and int((old_ds.get("stilllife") or {}).get("sample_count", -1)) == still_cnt
            ):
                return {
                    "lora_alchemy_pack": str(lora_pack),
                    "ootd_samples": ootd_cnt,
                    "stilllife_samples": still_cnt,
                    "manifest_path": str(manifest_p),
                    "manifest": old_m,
                }
        except Exception:
            pass

    rejected_ocr = 0
    trial_sum_p = out_dir / "trial_summary.json"
    if trial_sum_p.is_file():
        try:
            ts = json.loads(trial_sum_p.read_text(encoding="utf-8"))
            rejected_ocr = int((ts.get("lora_prep") or {}).get("rejected_by_accurate_ocr", 0))
        except Exception:
            rejected_ocr = 0

    manifest = build_lora_configs_and_docs(lora_pack, ootd_cnt, still_cnt, rejected_ocr)
    return {
        "lora_alchemy_pack": str(lora_pack),
        "ootd_samples": ootd_cnt,
        "stilllife_samples": still_cnt,
        "manifest_path": str(lora_pack / "train_manifest.json"),
        "manifest": manifest,
    }


def cmd_export_lora_tar(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    sync_res = sync_lora_alchemy_pack(out_dir)
    lora_pack = Path(sync_res["lora_alchemy_pack"])
    if sync_res["ootd_samples"] == 0 and sync_res["stilllife_samples"] == 0:
        raise RuntimeError(f"未在 {lora_pack} 或 {out_dir / LEGACY_LORA_DIRNAME} 找到 LoRA 训练样本，请先运行 prepare-lora")

    tar_path = Path(args.output).expanduser().resolve() if getattr(args, "output", None) else (out_dir / DEFAULT_LORA_TAR_NAME)
    tar_path.parent.mkdir(parents=True, exist_ok=True)

    tmp_tar = tar_path.with_suffix(".gz.tmp")
    file_count = 0
    with tarfile.open(tmp_tar, "w:gz") as tf:
        for item in sorted(lora_pack.rglob("*")):
            if _is_ignored_pack_file(item):
                continue
            if item.is_dir():
                continue
            arcname = Path(LORA_PACK_DIRNAME) / item.relative_to(lora_pack)
            tf.add(item, arcname=arcname.as_posix(), recursive=False)
            file_count += 1
    tmp_tar.replace(tar_path)

    return {
        "status": "ok",
        "lora_alchemy_pack": str(lora_pack),
        "tar_path": str(tar_path),
        "tar_size_bytes": tar_path.stat().st_size,
        "file_count": file_count,
        "ootd_samples": sync_res["ootd_samples"],
        "stilllife_samples": sync_res["stilllife_samples"],
    }


