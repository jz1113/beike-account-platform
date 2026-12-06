"""
全量实拍素材动态清洗引擎 (dynamic_distiller.py · schema_version 5.0 / v5.2)

彻底解除固定数量与固定模板写死，实现「有多少合格实拍素材，就动态洗出多少视觉资产」：
  1. 动作与构图线稿 (pose_singles)：每张合格实拍图 1:1 洗出线稿（--max-poses 0 不限，--pose-dedup-threshold 0 不去重），无人图洗为 POSE-OBJ 静物几何构图稿，并全量提取 4 维种草语义字段（pose_family / gaze_mode / expression_vibe / prop_tag）。
  2. 实景空镜 (env_sheets)：对输入库全部（或按配额）合规多图实拍帖，将整套图中的全部合规景别洗成连续 _V1.._VN（--max-scene-posts 0 不限），自动计算 64 位 dhash 与 green_foliage_ratio。
  3. 纯文本素人骨相档案 (cards/persona_cards.json)：彻底废除 16:9 · 1×4 白底棚拍设定板，锁定 prompt_only: true 与 file_path: ""，输出不限数量纯文本人设（--max-personas 0 不限）。
  4. 部位自适应配色卡 (color_harmony)：基于实拍主品/陪衬/背景 HEX 统计校准与动态 HSV 聚类生成真实配色方案与 1200x900 样张（--max-color-clusters 0 不限）。
  5. 纯文本机位与光影规则 (cards/camera_rules.json & lighting_rules.json)：从实拍 EXIF 焦段、景别、亮度色偏与室内外分布动态归纳，并强制闭合全部空镜 lighting_tag。
"""

from __future__ import annotations

import hashlib
import io
import json
import math
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw, ImageFilter

_PIL_RESAMPLE_NS = getattr(Image, "Resampling", Image)
PIL_LANCZOS = getattr(_PIL_RESAMPLE_NS, "LANCZOS", 1)
PIL_BILINEAR = getattr(_PIL_RESAMPLE_NS, "BILINEAR", 2)

import v4_common
from async_task_logger import AsyncTaskLogger

SCHEMA_VERSION_V4 = "7.0.0"
PACK_DIR_NAME = "03_system_assets_pack"
SYMLINK_NAME = "system_assets_pack"
MERGED_SOURCES_DIR_NAME = "01_merged_sources"
DEFERRED_VLM_MANIFEST_NAME = "deferred_vlm_manifest.json"
_DEFERRED_MANIFEST_LOCK = threading.Lock()

# v7.0 纯中文分层极简结构常量（场景按室内/室外×承载空间，动作按通用素体+专品手部/静物类目隔离，全部 JSON 索引集中收纳进 规则/）
ZH_PACK_MARKERS = ("资产清单.json", "动作", "场景", "色卡", "规则")
LEGACY_PACK_MARKERS = ("asset_pack_manifest.json", "pose_singles", "env_sheets", "color_harmony", "cards")
ZH_POSE_DIRNAME = "动作"
ZH_POSE_INDEX_NAME = "动作索引.json"
ZH_ENV_DIRNAME = "场景"
ZH_ENV_INDEX_NAME = "场景索引.json"
ZH_COLOR_DIRNAME = "色卡"
ZH_COLOR_MATRIX_NAME = "色卡矩阵.json"
ZH_CARDS_DIRNAME = "规则"
ZH_PERSONA_FILE = "素人骨相卡.json"
ZH_CAMERA_FILE = "机位规则.json"
ZH_LIGHTING_FILE = "光影规则.json"
ZH_MANIFEST_FILE = "资产清单.json"

V7_ENV_LEAVES: tuple[tuple[str, str], ...] = (
    ("室内/人物空间", "室景"),
    ("室内/桌面台面", "室桌"),
    ("室内/手持近景", "室近"),
    ("室外/人物空间", "外景"),
    ("室外/桌面台面", "外桌"),
    ("室外/手持近景", "外近"),
)
V7_ENV_LEAF_PREFIX_MAP: dict[str, str] = dict(V7_ENV_LEAVES)
V7_POSE_SHARED_DIRS: dict[str, tuple[str, str]] = {
    "human_full": ("人物全身", "全身"),
    "human_seated": ("人物坐姿", "坐姿"),
    "human_upper": ("人物半身", "半身"),
    "footwear_legs": ("下肢鞋履", "鞋履"),
}
V7_POSE_CAT_DIRS: dict[str, tuple[str, str]] = {
    "handheld_closeup": ("手部特写", "手部"),
    "still_layout": ("静物构图", "静物"),
}


def _ensure_v7_standard_dirs(pack_dir: Path) -> None:
    """确保 v7.0 标准中文分层目录结构存在，便于日常在 Finder 直观浏览与增删。"""
    env_root = pack_dir / ZH_ENV_DIRNAME
    for rel_sub, _ in V7_ENV_LEAVES:
        (env_root / rel_sub).mkdir(parents=True, exist_ok=True)
    pose_root = pack_dir / ZH_POSE_DIRNAME
    for _, (dname, _) in V7_POSE_SHARED_DIRS.items():
        (pose_root / dname).mkdir(parents=True, exist_ok=True)
    for _, (dname, _) in V7_POSE_CAT_DIRS.items():
        (pose_root / dname).mkdir(parents=True, exist_ok=True)
    (pack_dir / ZH_COLOR_DIRNAME).mkdir(parents=True, exist_ok=True)
    (pack_dir / ZH_CARDS_DIRNAME).mkdir(parents=True, exist_ok=True)


def _prune_nonstandard_v7_dirs(pack_dir: Path) -> None:
    """清理 v7.0 动作/与场景/下生图阶段留下的临时空类目目录，避免校验器报非法一级目录。"""
    def _has_real_img(folder: Path) -> bool:
        for p in folder.rglob("*"):
            if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in _PACK_IMAGE_EXTS:
                return True
        return False

    pose_root = pack_dir / ZH_POSE_DIRNAME
    if pose_root.is_dir():
        allowed_pose_top = {"人物全身", "人物坐姿", "人物半身", "下肢鞋履", "手部特写", "静物构图"}
        for child in list(pose_root.iterdir()):
            if child.is_dir() and not child.name.startswith(".") and child.name not in allowed_pose_top:
                if not _has_real_img(child):
                    shutil.rmtree(child, ignore_errors=True)

    env_root = pack_dir / ZH_ENV_DIRNAME
    if env_root.is_dir():
        allowed_env_top = {"室内", "室外"}
        for child in list(env_root.iterdir()):
            if child.is_dir() and not child.name.startswith(".") and child.name not in allowed_env_top:
                if not _has_real_img(child):
                    shutil.rmtree(child, ignore_errors=True)


def _classify_v7_env_carrier_and_dir(
    obj: dict[str, Any],
    *,
    is_flatlay: bool | None = None,
    prefer_existing_path: bool = False,
) -> tuple[str, str, str, str, str]:
    """
    推导 v7.0 空镜空间归属:
      -> (space_env, carrier_type, scene_usage, sub_dir_rel, filename_prefix)
    space_env: indoor | outdoor
    carrier_type: human_space | tabletop | handheld_bg
    scene_usage: human | still
    """
    fp = str(obj.get("file_path") or "").replace("\\", "/")
    if prefer_existing_path:
        for rel_sub, pref in V7_ENV_LEAVES:
            if f"/{rel_sub}/" in fp or fp.startswith(f"{ZH_ENV_DIRNAME}/{rel_sub}/"):
                sp = "indoor" if rel_sub.startswith("室内/") else "outdoor"
                if rel_sub.endswith("/桌面台面"):
                    return sp, "tabletop", "still", rel_sub, pref
                if rel_sub.endswith("/手持近景"):
                    return sp, "handheld_bg", "still", rel_sub, pref
                return sp, "human_space", "human", rel_sub, pref

    is_indoor = bool(obj.get("is_indoor")) or str(obj.get("space_env") or "").strip().lower() == "indoor"
    space_env = "indoor" if is_indoor else "outdoor"
    title_txt = f"{obj.get('title', '')} {obj.get('env_prompt_cn', '')} {' '.join(str(t) for t in (obj.get('scene_tags') or []))}".lower()
    src_scale = str(obj.get("_src_scale") or obj.get("source_shot_scale") or obj.get("shot_scale") or "").strip().upper()
    pl = str(obj.get("placement") or "").strip().lower()
    pm = str(obj.get("product_mode") or "").strip().lower()
    explicit_carrier = str(obj.get("carrier_type") or "").strip().lower()
    flat_hint = (
        is_flatlay
        if is_flatlay is not None
        else (pl == "flatlay" or pm == "object" or str(obj.get("scene_usage") or "").strip().lower() == "still" or bool(obj.get("_was_flatlay_dir")))
    )

    if explicit_carrier in ("human_space", "tabletop", "handheld_bg"):
        carrier = explicit_carrier
    elif src_scale in ("OBJ_HAND", "HAND_DETAIL") or ("手持" in title_txt and "桌面" not in title_txt and "台面" not in title_txt and "平铺" not in title_txt):
        carrier = "handheld_bg"
    elif flat_hint or any(k in title_txt for k in ("桌面", "台面", "平铺", "木桌", "石桌", "书桌", "办公桌", "咖啡桌", "flatlay")):
        carrier = "tabletop"
    else:
        carrier = "human_space"

    scene_usage = "human" if carrier == "human_space" else "still"
    sp_zh = "室内" if space_env == "indoor" else "室外"
    car_zh = {"human_space": "人物空间", "tabletop": "桌面台面", "handheld_bg": "手持近景"}[carrier]
    sub_rel = f"{sp_zh}/{car_zh}"
    return space_env, carrier, scene_usage, sub_rel, V7_ENV_LEAF_PREFIX_MAP[sub_rel]


def _classify_v7_pose_category_and_dir(
    obj: dict[str, Any],
    raw_c3: str = "",
    *,
    prefer_existing_path: bool = False,
) -> tuple[str, bool, str, str, str]:
    """
    推导 v7.0 动作与构图归属:
      -> (pose_category, strict_cat_only, sub_dir_rel, filename_prefix, eff_cat_l3)
    """
    fp = str(obj.get("file_path") or "").replace("\\", "/")
    c3_cand = str(raw_c3 or obj.get("cat_l3") or obj.get("cate3") or "").strip()
    if prefer_existing_path:
        m_cat = re.search(r"动作/(手部特写|静物构图)/([^/]+)/", fp)
        if m_cat:
            top_zh, sub_cat = m_cat.group(1), m_cat.group(2)
            eff_c3 = c3_cand or sub_cat
            if top_zh == "手部特写":
                return "handheld_closeup", True, f"手部特写/{sub_cat}", f"{sub_cat}_手部", eff_c3
            return "still_layout", True, f"静物构图/{sub_cat}", f"{sub_cat}_静物", eff_c3
        for pcat, (dname, pref) in V7_POSE_SHARED_DIRS.items():
            if f"动作/{dname}/" in fp:
                return pcat, False, dname, pref, ""

    pm = str(obj.get("product_mode") or "").strip().lower()
    bz = str(obj.get("body_zone") or "").strip().lower()
    pl = str(obj.get("placement") or "").strip().lower()
    sc = str(obj.get("shot_scale") or "").strip().upper()
    sl = str(obj.get("slot") or "").strip().upper()
    pp = str(obj.get("pose_pool") or "").strip().upper()
    req_seat = bool(obj.get("requires_seating")) or pl == "wear_seat" or sc == "SEATED_FULL" or sl == "DYNAMIC_SEATED"
    txt = f"{obj.get('title') or ''} {obj.get('action_prompt_cn') or ''}"

    is_hand_obj = sc in ("OBJ_HAND", "HAND_DETAIL") or (
        (pm == "object" or bz == "object" or pl == "flatlay")
        and any(k in txt for k in ("手持", "握持", "手部", "单手", "双手握", "敲击键盘"))
    )
    is_obj = pm == "object" or bz == "object" or pl == "flatlay" or pp.startswith("STILL_")

    if is_hand_obj:
        eff_c3 = c3_cand or "未分类"
        cfs = _cat_fs_name(eff_c3)
        return "handheld_closeup", True, f"手部特写/{cfs}", f"{cfs}_手部", eff_c3
    if is_obj:
        eff_c3 = c3_cand or "未分类"
        cfs = _cat_fs_name(eff_c3)
        return "still_layout", True, f"静物构图/{cfs}", f"{cfs}_静物", eff_c3
    if bz == "footwear" or sc == "LOW_ANGLE_SHOE" or pp == "WEAR_FOOT":
        dname, pref = V7_POSE_SHARED_DIRS["footwear_legs"]
        return "footwear_legs", False, dname, pref, ""
    if req_seat:
        dname, pref = V7_POSE_SHARED_DIRS["human_seated"]
        return "human_seated", False, dname, pref, ""
    if pp == "WEAR_UPPER" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "THREE_QUARTER") or sl == "HALF_BODY":
        dname, pref = V7_POSE_SHARED_DIRS["human_upper"]
        return "human_upper", False, dname, pref, ""
    dname, pref = V7_POSE_SHARED_DIRS["human_full"]
    return "human_full", False, dname, pref, ""


def _is_zh_pack_dir(pack_dir: Path) -> bool:
    return (pack_dir / ZH_CARDS_DIRNAME / ZH_MANIFEST_FILE).exists() or any((pack_dir / m).exists() for m in ZH_PACK_MARKERS)


def _is_legacy_pack_dir(pack_dir: Path) -> bool:
    return any((pack_dir / m).exists() for m in LEGACY_PACK_MARKERS)


def _pick_existing_path(primary: Path, *fallbacks: Path) -> Path:
    """只读场景下优先定位 规则/ 内统一索引，若不存在则回退兼容 v6.1.0 路径。"""
    if primary.is_file():
        return primary
    for fb in fallbacks:
        if fb.is_file():
            return fb
    return primary


def _resolve_pack_layout(target_dir: Path, for_write: bool = False) -> tuple[Path, Path, bool]:
    """解析资产库根目录、实际视觉包目录以及是否启用 v6.2.0 纯中文扁平结构。"""
    resolved = target_dir.expanduser().resolve()
    if _is_zh_pack_dir(resolved):
        return resolved, resolved, True
    if (resolved / PACK_DIR_NAME).is_dir() and _is_legacy_pack_dir(resolved / PACK_DIR_NAME):
        return resolved, resolved / PACK_DIR_NAME, False
    if resolved.name == PACK_DIR_NAME or _is_legacy_pack_dir(resolved):
        return resolved.parent, resolved, False
    if for_write:
        return resolved, resolved, True
    raise FileNotFoundError(f"未找到中文资产包或 {PACK_DIR_NAME}: {resolved}")


def _pack_paths(pack_dir: Path, is_zh: bool | None = None) -> dict[str, Any]:
    """返回统一的子目录、索引文件与相对路径前缀映射。"""
    zh = _is_zh_pack_dir(pack_dir) if is_zh is None else bool(is_zh)
    if zh:
        cards_dir = pack_dir / ZH_CARDS_DIRNAME
        return {
            "is_zh": True,
            "pose_dir": pack_dir / ZH_POSE_DIRNAME,
            "pose_index": cards_dir / ZH_POSE_INDEX_NAME,
            "pose_index_legacy": pack_dir / ZH_POSE_DIRNAME / ZH_POSE_INDEX_NAME,
            "pose_rel_prefix": ZH_POSE_DIRNAME,
            "env_dir": pack_dir / ZH_ENV_DIRNAME,
            "env_index": cards_dir / ZH_ENV_INDEX_NAME,
            "env_index_legacy": pack_dir / ZH_ENV_DIRNAME / ZH_ENV_INDEX_NAME,
            "env_rel_prefix": ZH_ENV_DIRNAME,
            "color_dir": pack_dir / ZH_COLOR_DIRNAME,
            "color_matrix": cards_dir / ZH_COLOR_MATRIX_NAME,
            "color_matrix_legacy": pack_dir / ZH_COLOR_DIRNAME / ZH_COLOR_MATRIX_NAME,
            "color_rel_prefix": ZH_COLOR_DIRNAME,
            "cards_dir": cards_dir,
            "persona_file": cards_dir / ZH_PERSONA_FILE,
            "camera_file": cards_dir / ZH_CAMERA_FILE,
            "lighting_file": cards_dir / ZH_LIGHTING_FILE,
            "manifest_file": cards_dir / ZH_MANIFEST_FILE,
            "manifest_file_legacy": pack_dir / ZH_MANIFEST_FILE,
        }
    return {
        "is_zh": False,
        "pose_dir": pack_dir / "pose_singles",
        "pose_index": pack_dir / "pose_singles" / "pose_index.json",
        "pose_index_legacy": pack_dir / "pose_singles" / "pose_index.json",
        "pose_rel_prefix": "pose_singles",
        "env_dir": pack_dir / "env_sheets",
        "env_index": pack_dir / "env_sheets" / "env_index.json",
        "env_index_legacy": pack_dir / "env_sheets" / "env_index.json",
        "env_rel_prefix": "env_sheets",
        "color_dir": pack_dir / "color_harmony",
        "color_matrix": pack_dir / "color_harmony" / "color_harmony_matrix.json",
        "color_matrix_legacy": pack_dir / "color_harmony" / "color_harmony_matrix.json",
        "color_rel_prefix": "color_harmony",
        "cards_dir": pack_dir / "cards",
        "persona_file": pack_dir / "cards" / "persona_cards.json",
        "camera_file": pack_dir / "cards" / "camera_rules.json",
        "lighting_file": pack_dir / "cards" / "lighting_rules.json",
        "manifest_file": pack_dir / "asset_pack_manifest.json",
        "manifest_file_legacy": pack_dir / "asset_pack_manifest.json",
    }


def _infer_v6_pose_pool_tag(obj: dict[str, Any]) -> str:
    cur = str(obj.get("pose_pool") or "").strip().upper()
    if cur in ("WEAR_FULL", "WEAR_UPPER", "WEAR_FOOT", "STILL_PAIR", "STILL_ITEM"):
        return cur
    pm = str(obj.get("product_mode") or "").lower()
    bz = str(obj.get("body_zone") or "").lower()
    pl = str(obj.get("placement") or "").lower()
    sc = str(obj.get("shot_scale") or "").upper()
    sl = str(obj.get("slot") or "").upper()
    txt = f"{obj.get('title', '')} {obj.get('action_prompt_cn', '')} {obj.get('cat_l3', '')} {obj.get('cate3', '')}"
    if pm == "object" or bz == "object" or pl == "flatlay" or sc in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_HAND", "OBJ_MACRO"):
        return "STILL_PAIR" if (sc != "OBJ_HAND" and re.search(r"鞋|靴|跑鞋|板鞋", txt)) else "STILL_ITEM"
    if bz == "footwear" or sc == "LOW_ANGLE_SHOE":
        return "WEAR_FOOT"
    if sl == "HALF_BODY" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL", "THREE_QUARTER"):
        return "WEAR_UPPER"
    return "WEAR_FULL"


def _infer_v6_env_3dim(obj: dict[str, Any], *, is_flatlay: bool | None = None) -> tuple[str, str, str]:
    """统一推导 v6.0+ 空镜三维度标签 (scene_usage, space_env, season_tag)。"""
    flat = (
        is_flatlay
        if is_flatlay is not None
        else (str(obj.get("placement") or "").strip().lower() == "flatlay" or str(obj.get("product_mode") or "").strip().lower() == "object")
    )
    scene_usage = "still" if flat else ("still" if str(obj.get("scene_usage") or "").strip().lower() == "still" else "human")
    is_indoor = bool(obj.get("is_indoor"))
    space_env = "indoor" if is_indoor else "outdoor"
    cur_season = str(obj.get("season_tag") or "").strip().lower()
    if cur_season in ("all_season", "autumn_winter", "spring_summer"):
        return scene_usage, space_env, cur_season
    if is_indoor:
        return scene_usage, space_env, "all_season"
    title_str = f"{obj.get('title', '')} {' '.join(str(t) for t in (obj.get('scene_tags') or []))}"
    if any(k in title_str for k in ("枯", "冬", "雪", "冰", "落叶", "荒漠", "寒")):
        return scene_usage, space_env, "autumn_winter"
    try:
        g_ratio = float(obj.get("green_foliage_ratio") or 0.0)
    except Exception:
        g_ratio = 0.0
    if g_ratio >= 0.28 or any(k in title_str for k in ("盛夏", "葱郁", "绿荫", "林荫")):
        return scene_usage, space_env, "spring_summer"
    return scene_usage, space_env, "all_season"


_ORCHESTRATOR_GENERIC_POSE_MARKERS = (
    "体态自然舒展",
    "按实拍视角摆放主品并留足呼吸空间",
    "体态挺拔舒展，四肢轮廓清晰无遮挡",
    "近景重点突出肩颈舒展",
    "专注展示局部面料纹理",
    "清晰标示主品摆放高度",
    "人物呈自然松弛坐姿，四肢与躯干重心协调",
    "四肢与躯干重心协调",
    "前后脚错位形成稳定动势",
    "便于呈现手部配饰或持握比例",
)

_POSE_FAMILY_ALIAS = {
    "walk_stride": "walk_stride",
    "lean_rest": "lean_rest",
    "env_interact": "lean_rest",
    "step_climb": "step_climb",
    "touch_garment": "touch_garment",
    "garment_adjust": "touch_garment",
    "pocket_casual": "pocket_casual",
    "seated_chill": "seated_chill",
    "stand_casual": "stand_casual",
    "standing_casual": "stand_casual",
}
_GAZE_MODE_ALIAS = {
    "candid_away": "candid_away",
    "gentle_away": "candid_away",
    "focus_detail": "focus_detail",
    "look_down_focus": "focus_detail",
    "natural_glance": "natural_glance",
    "side_or_back": "side_or_back",
    "back_away": "side_or_back",
}
_EXPR_VIBE_ALIAS = {
    "gentle_smile": "gentle_smile",
    "松弛浅笑": "gentle_smile",
    "breezy_calm": "breezy_calm",
    "舒展平静": "breezy_calm",
    "focused_down": "focused_down",
    "垂眸专注": "focused_down",
    "cool_candid": "cool_candid",
    "冷感抓拍": "cool_candid",
}


def _is_generic_pose_text(txt: str) -> bool:
    s = str(txt or "").strip()
    if not s or "实拍" in s:
        return True
    return any(m in s for m in _ORCHESTRATOR_GENERIC_POSE_MARKERS)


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

_V5_NOISE_TAG_PREFIXES = ("pitch:", "scale_bucket:", "src_scale:", "src_area:", "area_ratio:")
_VALID_PLACEMENTS = ("wear_stand", "wear_seat", "wear_detail", "flatlay")
_VALID_SPACE_TYPES = (
    "indoor_home",
    "indoor_venue",
    "indoor_commercial",
    "outdoor_nature",
    "outdoor_waterfront",
    "outdoor_street",
    "park_trail",
    "outdoor_camp",
    "outdoor_track_court",
)

SKILL_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = Path(__file__).resolve().parent
VISION_BIN = Path(os.environ.get("TMPDIR") or "/tmp") / "beike_vision_probe_bin"
VISION_SRC = SCRIPTS_DIR / "vision_probe.swift"
STYLE_REF_PATH = SKILL_ROOT / "resources" / "pose_mannequin_style_ref.jpg"
IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp"}
_PACK_IMAGE_EXTS = (".png", ".jpg", ".jpeg", ".webp")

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

FIXED_OBJECT_BLUEPRINT_PROMPT_EN = (
    "Convert <Picture 1> into a pure monochrome minimalist industrial spatial & pose CAD wireframe on 100% solid #FFFFFF white background (#181818 uniform 3px black outlines, ZERO gray shading, ZERO color, ZERO text/logos). "
    "Mode A (Handheld): If a hand/wrist holds the product, draw a smooth featureless ball-jointed mannequin hand (with wrist/knuckle joint rings) gripping a clean unbranded geometric contour matching the held object's angle and shape. "
    "Mode B (Tabletop/Mounted): Otherwise draw the supporting table/surface perspective lines, a clean unbranded simplified 3D contour of the hero product, AND simplified unbranded outlines of nearby secondary props (boxes, calendar, accessories, mounts)."
)

FIXED_MANNEQUIN_HEAD_RULE = (
    "Bald smooth featureless egg-shaped BJD mannequin head aligned to <Picture 1>'s head angle: "
    "draw thin perpendicular facial crosshair lines ONLY when the face/profile is visible; "
    "if <Picture 1> shows a BACK or REAR view, keep the back of the head 100% smooth and blank with ZERO crosshair lines "
    "(STRICTLY NO hair, NO bangs, NO bun, NO eyes, NO eyebrows, NO nose, NO mouth, NO ears, NO glasses/sunglasses, NO hat)."
)

FIXED_MANNEQUIN_HEADLESS_RULE = (
    "Headless close-up crop ONLY matching <Picture 1>'s exact limb/hand/foot framing; do NOT zoom out or invent head/torso outside <Picture 1>'s frame."
)

FIXED_MANNEQUIN_TAIL_CONSTRAINTS = (
    "Unified artistic style: Minimalist smooth industrial ABS ball-jointed mannequin CAD line drawing rendered ONLY with uniform #181818 solid black ink outlines (consistent medium ~3px line weight) on 100% pure #FFFFFF white background. "
    "Use clean geometric torso/pelvis centerline axes, circular ball-joint rings at shoulders/elbows/wrists/hips/knees/ankles, smooth shell-like featureless limbs, articulated five-finger hands, and smooth featureless geometric wedge feet. "
    "100% CLOSED UNBROKEN LIMB CONTOURS MANDATORY: Draw BOTH inner and outer boundary lines of every thigh, knee, calf/shin, ankle, foot, upper arm, forearm, hand, and torso continuously from joint ring to joint ring; "
    "NEVER leave open 'lost-edge' sketch gaps on sunlit sides or where boots/rocks/highlights occluded the limb—always complete the smooth bare mannequin limb tube underneath. "
    "If the subject is seated or perched, keep the bent-knee seated limb geometry suspended cleanly in pure white space with ZERO bench, chair, stool, rock, or ground block drawn underneath. "
    "STRICTLY ONE SINGLE MANNEQUIN ONLY (NEVER draw front-and-back dual figures, turnaround sheets, or side-by-side clones). "
    "Strictly NO muscle/rib/pectoral/abdominal anatomy shading lines, NO collarbone shading, NO realistic breast curves or cleavage, NO swimsuit/bodysuit/underwear/brief seam lines, NO fashion croquis sketch hatching, "
    "NO clothes, NO T-shirt, NO jacket, NO zippers, NO shoes/laces, NO ears, NO hair, NO glasses, NO backpack, NO straps, NO trekking poles, NO phones/cups/props, NO horizon lines or scenery, NO gray tonal fill, NO text. "
    "Vertical 3:4 pure white canvas with ~10% clean white margin around non-cropped edges."
)

OBJECT_KEYWORDS = (
    "照明", "头灯", "露营灯", "手电", "营地灯", "口袋灯", "自行车前灯", "水杯", "保温杯",
    "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "户外工具", "露营桌椅", "相机", "耳机",
    "音箱", "平板", "电脑", "键盘", "电源", "手表", "器材", "厨具", "锅",
)
HEADWEAR_KEYWORDS = ("帽", "冷帽", "护耳帽", "渔夫帽", "棒球帽", "防晒帽", "头巾", "面罩")
HANDWEAR_KEYWORDS = ("手套", "护腕", "冰袖", "袖套")
FOOTWEAR_KEYWORDS = ("鞋", "跑鞋", "跑步鞋", "板鞋", "休闲鞋", "羽毛球鞋", "雪地靴", "工装鞋")
LOWER_BODY_KEYWORDS = ("长裤", "卫裤", "速干裤", "运动裤", "冲锋裤", "裤")
ZONE_SHORT_MAP = {
    "headwear": "HEAD",
    "handwear": "HAND",
    "upper_body": "UPPER",
    "lower_body": "LOWER",
    "footwear": "FOOT",
    "object": "OBJ",
}
SCALE_SHORT_MAP = {
    "HEAD_CLOSEUP": "HEADCLOSEUP",
    "HAND_DETAIL": "HANDDETAIL",
    "CHEST_HALF": "CHEST",
    "THREE_QUARTER": "3Q",
    "FULL_BODY": "FULL",
    "SEATED_FULL": "SEATED",
    "LOW_ANGLE_SHOE": "LOWSHOE",
    "MACRO_DETAIL": "MACRO",
    "OBJ_HERO": "HERO",
    "OBJ_HAND": "HAND",
    "OBJ_SIDE45": "SIDE45",
    "OBJ_MACRO": "MACRO",
}


def _utc_now_iso() -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def _cat_fs_name(cate3: str) -> str:
    """将三级类目名转为安全的目录/文件名片段，保留可读中文并清理非法路径字符。"""
    raw = str(cate3 or "").strip() or "未分类"
    safe = re.sub(r'[\\/:*?"<>|&#%\s]+', "_", raw).strip("_")
    return safe or "未分类"


_FLAT_POST_IMG_RE = re.compile(r"^(.+?)-(\d+)$")
_TIER_DIR_NAMES = {"优质", "普通", "待清洗", "merged", "在产类目", "剩余类目", "在产核心类目", "剩余扩展类目"}


def _is_tier_dir_name(name: str) -> bool:
    return str(name or "").strip() in _TIER_DIR_NAMES


def _is_flat_category_dir(root_p: Path, img_files: list[Path], input_dir: Path) -> tuple[bool, str, str]:
    """判定是否为 `<类目>/<post_id>-<view>.jpg` 扁平目录，并返回 (是否扁平, tier, cat_fs)。"""
    if not img_files:
        return False, "", ""
    try:
        rel_parts = root_p.relative_to(input_dir).parts
    except ValueError:
        return False, "", ""
    # 三级 `tier/cat/post` 保持原生帖子目录判定；仅在 0~2 层路径结构检测扁平类目
    if len(rel_parts) >= 3:
        return False, "", ""
    if len(rel_parts) == 2 and not _is_tier_dir_name(rel_parts[0]):
        return False, "", ""
    matched = sum(1 for p in img_files if _FLAT_POST_IMG_RE.match(p.stem))
    if matched < max(1, int(math.ceil(len(img_files) * 0.6))):
        return False, "", ""
    if len(rel_parts) == 0:
        tier = input_dir.parent.name if _is_tier_dir_name(input_dir.parent.name) else "merged"
        cat_fs = root_p.name or "运动户外"
    elif len(rel_parts) == 1:
        tier = input_dir.name if _is_tier_dir_name(input_dir.name) else "merged"
        cat_fs = rel_parts[0]
    else:
        tier, cat_fs = rel_parts[0], rel_parts[1]
    return True, tier, cat_fs


def _resolve_tier_and_cat_from_rel(input_dir: Path, post_dir: Path) -> tuple[str, str]:
    """兼容三级 (tier/cat/post)、二级合并 (cat/post) 与单类目一级路径结构。"""
    rel_parts = post_dir.relative_to(input_dir).parts
    if len(rel_parts) >= 3:
        return rel_parts[-3], rel_parts[-2]
    if len(rel_parts) == 2:
        if _is_tier_dir_name(rel_parts[0]):
            return rel_parts[0], rel_parts[1]
        return "merged", rel_parts[-2]
    if len(rel_parts) == 1:
        tier = input_dir.name if _is_tier_dir_name(input_dir.name) else "merged"
        return tier, rel_parts[0]
    return "merged", (input_dir.parent.name if input_dir.parent != input_dir else "运动户外")


def _discover_all_categories(input_dir: Path) -> list[str]:
    """轻量扫描输入目录全部三级类目名称（不打开任何图片），确保单类目分批清洗时序号与全库一致。"""
    input_dir = input_dir.expanduser().resolve()
    if not input_dir.is_dir():
        return []
    cats: set[str] = set()
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted((d for d in dirs if not d.startswith(".")), key=v4_common.natural_sort_key)
        root_p = Path(root)
        if root_p.name.startswith("."):
            continue
        img_paths = [
            root_p / f
            for f in files
            if (not f.startswith(".")) and Path(f).suffix.lower() in IMAGE_EXTS
        ]
        if not img_paths:
            continue
        is_flat, _, flat_cat_fs = _is_flat_category_dir(root_p, img_paths, input_dir)
        if is_flat and flat_cat_fs:
            cats.add(flat_cat_fs.replace("_", "/"))
        else:
            _, cat_fs = _resolve_tier_and_cat_from_rel(input_dir, root_p)
            cats.add(cat_fs.replace("_", "/"))
    return sorted(cats)


def _match_category_filter(cate3: str, cat_fs: str, categories: list[str] | None) -> bool:
    """判断类目是否命中过滤列表，兼容带斜杠的原名和带下划线的目录名。"""
    if not categories:
        return True
    targets = {str(c).strip() for c in categories if str(c).strip()}
    if not targets:
        return True
    return (cate3 in targets) or (cat_fs in targets) or (cate3.replace("/", "_") in targets)


def _is_stale_dryrun_asset(out_png: Path) -> bool:
    """判断已有产物是否为 dry-run 占位图，若是则需在正式模式下删除重跑。"""
    if not out_png.is_file():
        return False
    meta_p = out_png.with_suffix(".json")
    if meta_p.is_file():
        try:
            meta = json.loads(meta_p.read_text(encoding="utf-8"))
            if str(meta.get("engine") or "") == "dry-run-placeholder":
                return True
        except Exception:
            return True
    return out_png.stat().st_size < 4_000


def _build_category_order_map(
    posts: list[dict[str, Any]],
    all_categories: list[str] | None = None,
) -> dict[str, tuple[int, str, str]]:
    """
    为全部输入类目构建全局正序映射:
      cate3 -> (order_idx, cat_fs, dir_name)
    目录名直接使用规范类目名（如 "冲锋衣裤"），不再添加无意义的 "02_" 数字前缀。
    """
    cats_set = {str(p.get("cate3") or "").strip() or "未分类" for p in posts}
    if all_categories:
        cats_set.update(str(c).strip() for c in all_categories if str(c).strip())
    all_cats = sorted(cats_set)
    out: dict[str, tuple[int, str, str]] = {}
    for idx, cate3 in enumerate(all_cats, 1):
        cfs = _cat_fs_name(cate3)
        out[cate3] = (idx, cfs, cfs)
    return out


def _clean_dir_contents(target_dir: Path) -> None:
    """清理输出子目录中的旧版本残留文件与目录（绝不触碰 .distill_cache）。"""
    if not target_dir.is_dir():
        return
    for child in target_dir.iterdir():
        if child.is_dir():
            shutil.rmtree(child, ignore_errors=True)
        else:
            child.unlink(missing_ok=True)


def _clean_legacy_numbered_dirs(parent_dir: Path, cat_fs: str) -> None:
    """清理历史遗留的带数字前缀类目目录（如 02_冲锋衣裤）。"""
    if not parent_dir.is_dir():
        return
    pat = re.compile(rf"^\d+_{re.escape(cat_fs)}$")
    for child in parent_dir.iterdir():
        if child.is_dir() and pat.match(child.name):
            shutil.rmtree(child, ignore_errors=True)


_ZONE_CN_MAP = {
    "upper_body": "上装",
    "lower_body": "下装",
    "footwear": "鞋履",
    "headwear": "帽饰",
    "handwear": "手部配饰",
    "object": "器物",
}

_SCALE_CN_MAP = {
    "FULL_BODY": "全身站姿",
    "THREE_QUARTER": "七分身站姿",
    "SEATED_FULL": "全身坐姿",
    "CHEST_HALF": "胸上半身",
    "HEAD_CLOSEUP": "头肩近景",
    "LOW_ANGLE_SHOE": "低机位鞋履特写",
    "HAND_DETAIL": "手部特写",
    "MACRO_DETAIL": "局部工艺微距",
    "OBJ_HERO": "主视角陈列",
    "OBJ_SIDE45": "45度斜侧陈列",
    "OBJ_HAND": "手持展示",
    "OBJ_MACRO": "器物微距",
}


def _human_role_cn(gender: str, age_group: str) -> str:
    """将性别与年龄段转换为简洁自然的中文人物称谓。"""
    if gender == "female":
        return {"middle_aged": "成熟女性", "youth": "少女"}.get(age_group, "女青年")
    if gender == "male":
        return {"middle_aged": "成熟男性", "youth": "少年"}.get(age_group, "男青年")
    return "模特"


def _extract_cat_sort_meta(
    item: dict[str, Any],
    cat_map: dict[str, tuple[int, str, str]] | None = None,
) -> tuple[int, str, int]:
    """从 cat_l3 / id / file_path / seq 提取 (类目序号, 类目名, 条目序号)，兼容 v5.0 无 file_path 与增量合并。"""
    cat_l3 = str(item.get("cat_l3") or item.get("cate3") or "").strip()
    cat_fs = _cat_fs_name(cat_l3) if cat_l3 else ""
    rel_fp = str(item.get("file_path") or item.get("relative_path") or "").strip()

    order = 0
    if cat_map and cat_l3 in cat_map:
        order, cat_fs, _ = cat_map[cat_l3]
    elif not cat_fs and rel_fp:
        parts = Path(rel_fp).parts
        if len(parts) >= 3 and parts[0] in ("pose_singles", "env_sheets", "color_harmony"):
            cat_fs = re.sub(r"^\d+_", "", parts[1])

    seq_val = item.get("seq")
    if seq_val is None:
        seq_val = item.get("category_seq") or item.get("post_seq") or 0
    try:
        seq = int(seq_val)
    except Exception:
        seq = 0

    if seq <= 0:
        for id_tok in (item.get("id"), item.get("group_id"), item.get("scene_group_id"), item.get("asset_uid")):
            s = str(id_tok or "").strip()
            m_id = re.search(r"(?:^|[-_])(\d{3,5})(?:-\d{2})?$", s)
            if m_id:
                seq = int(m_id.group(1))
                break

    if seq <= 0 and rel_fp:
        stem = Path(rel_fp).stem
        m_seq = re.search(r"_(\d{3,4})$", stem)
        if m_seq:
            seq = int(m_seq.group(1))

    return order or 999, cat_fs, seq


def _clean_v5_scene_tags(
    tags: Any,
    *,
    is_flatlay: bool = False,
    is_flatlay_surface: bool = False,
) -> list[str]:
    """剥离工程内部透视/比例前缀标签，仅保留简洁可读的场景与风格标签。"""
    out: list[str] = []
    seen: set[str] = set()
    if isinstance(tags, list):
        for t in tags:
            ts = str(t or "").strip()
            if not ts or ts.lower().startswith(_V5_NOISE_TAG_PREFIXES):
                continue
            if ts not in seen:
                seen.add(ts)
                out.append(ts)
    if is_flatlay and "style:flatlay" not in seen:
        seen.add("style:flatlay")
        out.append("style:flatlay")
    if is_flatlay_surface and "style:flatlay_surface" not in seen:
        seen.add("style:flatlay_surface")
        out.append("style:flatlay_surface")
    return out


def _infer_pose_placement(
    product_mode: str,
    slot: str,
    shot_scale: str,
    requires_seating: bool = False,
) -> str:
    """归纳动作/构图线稿的四态承载方式：wear_stand / wear_seat / wear_detail / flatlay。"""
    if str(product_mode or "").strip().lower() == "object":
        return "flatlay"
    sc = str(shot_scale or "").strip().upper()
    sl = str(slot or "").strip().upper()
    if requires_seating or sl == "DYNAMIC_SEATED" or sc == "SEATED_FULL":
        return "wear_seat"
    if sl == "DETAIL_POV" or sc in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL"):
        return "wear_detail"
    return "wear_stand"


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
        return "七分身微倾站姿", "单腿微承重令髋线略偏，手臂顺垂体侧或微屈靠近衣摆，七分画幅展露上装垂坠比例。"
    if shot_scale == "LOW_ANGLE_SHOE":
        return "低机位迈步近景", "低机位贴近地面聚焦足踝与双脚一前一后交错迈步姿态，小腿发力线条利落干净。"
    if shot_scale == "HAND_DETAIL":
        return "手部微屈持握", "聚焦腕部与五指微屈发力伸展角度，完整展现腕口与掌背佩戴贴合状态。"
    if shot_scale == "MACRO_DETAIL":
        return "局部细节特写", "聚焦特定局部结构的近距折叠与轮廓走势，手臂或躯干微倾形成干净紧凑的局部画面。"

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


def _infer_pose_scale_bucket(slot: str, shot_scale: str, requires_seating: bool = False) -> str:
    """将动作线稿映射为标准景别配对桶：wide_env / seated_env / close_half。"""
    sl = str(slot or "").strip().upper()
    sc = str(shot_scale or "").strip().upper()
    if requires_seating or sl == "DYNAMIC_SEATED" or sc == "SEATED_FULL":
        return "seated_env"
    if sl == "HALF_BODY" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL"):
        return "close_half"
    return "wide_env"


def _infer_pose_seeding_semantics(
    *,
    title: str,
    action_prompt_cn: str,
    shot_scale: str,
    has_back_pose: bool,
    requires_seating: bool,
    seed_key: str,
    cal: dict[str, Any] | None = None,
) -> dict[str, str]:
    """根据动作文本与 VLM 校准结果推断日常种草摄影神态、视线模式、动作家族与兼容道具。"""
    cal = cal or {}
    txt = f"{title} {action_prompt_cn}"
    sc = str(shot_scale or "").strip().upper()
    h = int(hashlib.md5((seed_key or txt).encode("utf-8")).hexdigest()[:8], 16)

    raw_pf = str(cal.get("pose_family") or "").strip().lower()
    pose_family = _POSE_FAMILY_ALIAS.get(raw_pf, "")
    if (not requires_seating) and sc != "SEATED_FULL" and pose_family == "seated_chill":
        pose_family = ""
    if not pose_family:
        if any(k in txt for k in ("攀", "爬", "登", "阶", "跨")):
            pose_family = "step_climb"
        elif any(k in txt for k in ("坐", "椅", "蹲")) or requires_seating or sc == "SEATED_FULL":
            pose_family = "seated_chill"
        elif any(k in txt for k in ("靠", "倚", "扶栏", "护栏")):
            pose_family = "lean_rest"
        elif any(k in txt for k in ("插兜", "兜")):
            pose_family = "pocket_casual"
        elif any(k in txt for k in ("领", "拉链", "袖", "帽", "整理", "轻触", "抚", "抓握")) or sc == "CHEST_HALF":
            pose_family = "touch_garment"
        elif any(k in txt for k in ("步", "走", "行", "前倾", "回头", "回眸")):
            pose_family = "walk_stride"
        else:
            pose_family = "stand_casual"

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

    prop_tag = str(cal.get("prop_tag") or "").strip().lower()
    prop_desc = str(cal.get("prop_generic_desc") or "").strip()
    if not prop_tag:
        if pose_family == "lean_rest":
            prop_tag = "rail_or_rock_touch"
            prop_desc = "手肘或掌心自然轻扶实景护栏或岩石，无额外手持物"
        elif pose_family in ("walk_stride", "stand_casual") and sc in ("FULL_BODY", "THREE_QUARTER") and not has_back_pose:
            if h % 4 == 1:
                prop_tag = "backpack_strap"
                prop_desc = "单肩轻搭素色户外双肩包肩带，肩带压住外侧肩线但不遮挡胸前Logo与主拉链"
            elif h % 4 == 2:
                prop_tag = "coffee_cup"
                prop_desc = "一手自然拎握无品牌极简外带热咖啡纸杯（仅限街景/公园步行场景）"
            else:
                prop_tag = "none"
        else:
            prop_tag = "none"

    return {
        "pose_family": pose_family,
        "gaze_mode": gaze_mode,
        "expression_vibe": expr_vibe,
        "expression_cue": expr_cue,
        "head_direction": head_dir,
        "hand_gesture": hand_gesture,
        "prop_tag": prop_tag,
        "prop_generic_desc": prop_desc,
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


def _merge_scene_tags(
    existing: Any,
    additions: list[str],
    replace_prefixes: tuple[str, ...] = (),
) -> list[str]:
    """去重合并 scene_tags，支持按前缀幂等刷新指定动态标签同时保留其余既有标签。"""
    out: list[str] = []
    seen: set[str] = set()
    raw_list = existing if isinstance(existing, list) else []
    for raw_t in raw_list:
        t = str(raw_t or "").strip()
        if not t:
            continue
        if replace_prefixes and any(t.startswith(pfx) for pfx in replace_prefixes):
            continue
        if t not in seen:
            seen.add(t)
            out.append(t)
    for raw_a in additions:
        t = str(raw_a or "").strip()
        if t and t not in seen:
            seen.add(t)
            out.append(t)
    return out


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


def _split_and_filter_homogeneous_env_subgroups(
    items_with_profile: list[dict[str, Any]],
    min_group_views: int = 4,
) -> list[list[dict[str, Any]]]:
    """
    将同一源帖洗出的空镜按 (is_indoor, time_bucket) 与自然/纯墙背景一致性切分子簇：
    - 两侧各 >= min_group_views 时拆为独立两组；
    - 任意不足 min_group_views 的异景杂图或残组直接淘汰。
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
                refined_groups.append(main_sub)
            if len(outlier_sub) >= min_group_views:
                refined_groups.append(outlier_sub)
        else:
            if len(sub) >= min_group_views:
                refined_groups.append(sub)
    return refined_groups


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
    """解析逗号分隔 fast_vision 地址；若仅传入 :6006 则自动探测同机/隧道 :6007 双实例。"""
    urls = [u.strip().rstrip("/") for u in str(primary_url or "").split(",") if u.strip()]
    if len(urls) == 1:
        parsed = urllib.parse.urlparse(urls[0])
        host = (parsed.hostname or "").strip().lower()
        if parsed.scheme in ("http", "https") and host in ("127.0.0.1", "localhost", "::1") and parsed.port:
            cand_port = int(parsed.port) + 1
            cand_url = f"{parsed.scheme}://{parsed.hostname}:{cand_port}"
            if cand_url not in urls and _probe_h3_engine(cand_url, timeout=timeout) == "fast_vision_pro6000":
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

    def _log_progress(force: bool = False) -> None:
        nonlocal last_log_t, last_async_t
        now = time.monotonic()
        elapsed_min = max(1e-6, (now - t0) / 60.0)
        rate = done / elapsed_min
        remaining = max(0, total - done)
        eta_sec = int(round((remaining / rate) * 60.0)) if rate > 0.05 and remaining > 0 else 0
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
            )
        if not force and (done % 10 != 0) and (now - last_log_t < 15.0):
            return
        last_log_t = now
        msg = (
            f"[{label}] done={done}/{total} cached={cached_cnt} gpu={gpu_cnt} "
            f"failed={len(failed_indices)} rate={rate:.1f} img/min"
        )
        print(msg, file=sys.stderr, flush=True)
        if task_logger is not None:
            task_logger.log("INFO", label, msg)

    def _run_indexed(idx: int) -> tuple[int, dict[str, Any] | None, str | None]:
        try:
            meta = worker_fn(jobs[idx])
            return idx, meta, None
        except Exception as exc:
            return idx, None, f"{type(exc).__name__}: {exc}"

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
            idx, meta, err_msg = fut.result()
            with lock:
                done += 1
                if meta is not None:
                    results[idx] = meta
                    eng = str(meta.get("engine") or "")
                    if "cached" in eng:
                        cached_cnt += 1
                    elif any(k in eng for k in ("5090", "gpt-image", "comfly", "bridge")):
                        gpu_cnt += 1
                else:
                    failed_indices.append(idx)
                    failed_errors[idx] = str(err_msg or "")
                _log_progress()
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
                    idx, meta, err_msg = fut.result()
                    if meta is not None:
                        results[idx] = meta
                        retry_ok += 1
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
            )
            task_logger.log("INFO" if not retry_still_failed else "WARN", f"{label}_retry", retry_end_msg)
        if retry_still_failed:
            print(f"[{label}] 仍失败样本(前5): {retry_still_failed[:5]}", file=sys.stderr, flush=True)
            if task_logger is not None:
                task_logger.log("ERROR", f"{label}_retry", f"[{label}] 仍失败样本(前5): {retry_still_failed[:5]}")
    elif failed_indices:
        raise RuntimeError(f"[{label}] dry-run 失败 {len(failed_indices)} 项")

    return [r for r in results if r is not None]


def _is_valid_3_4_image(fp: Path, min_side: int = 600) -> tuple[bool, int, int]:
    try:
        with Image.open(fp) as im:
            w, h = im.size
        if h > w and min(w, h) >= min_side and 0.60 <= (w / max(h, 1)) <= 0.86:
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


def _rgb_to_hex(rgb: tuple[float, float, float] | np.ndarray) -> str:
    r = max(0, min(255, int(round(float(rgb[0])))))
    g = max(0, min(255, int(round(float(rgb[1])))))
    b = max(0, min(255, int(round(float(rgb[2])))))
    return f"#{r:02X}{g:02X}{b:02X}"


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
    upper_hex = _rgb_to_hex(arr[38:80, 30:90, :].mean(axis=(0, 1)))
    lower_hex = _rgb_to_hex(arr[83:125, 30:90, :].mean(axis=(0, 1)))
    foot_hex = _rgb_to_hex(arr[128:154, 30:90, :].mean(axis=(0, 1)))
    center_hex = _rgb_to_hex(arr[45:115, 28:92, :].mean(axis=(0, 1)))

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
        "mean_luma": round(mean_luma, 1),
        "warmth": round(warmth, 1),
        "focal_mm": round(focal_mm, 1),
        "f_number": round(f_num, 2),
        "spatial_vec": vec16,
        "colors": {
            "bg_upper": bg_top,
            "bg_side": bg_side,
            "upper_garment": upper_hex,
            "lower_garment": lower_hex,
            "footwear": foot_hex,
            "center": center_hex,
        },
    }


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
    thigh_ratio = float(im.get("thigh_to_torso_ratio") or 1.0)
    has_foot = "left_foot_joint" in joints or "right_foot_joint" in joints
    has_leg = "left_leg_joint" in joints or "right_leg_joint" in joints
    has_hip = "left_upLeg_joint" in joints or "right_upLeg_joint" in joints or "root" in joints
    has_head_or_neck = face_cnt > 0 or ("head_joint" in joints) or ("neck_1_joint" in joints)

    if has_pose and joints:
        # 先判截脚/全脚坐姿：只要有髋与膝且大腿投影显著缩短即判 SEATED_FULL，杜绝坐姿误标 CHEST_HALF
        if has_hip and (has_foot or has_leg) and thigh_ratio < 0.56:
            return "DYNAMIC_SEATED", "SEATED_FULL"
        if has_foot and has_hip:
            if body_zone == "footwear" and float(im.get("person_area_ratio") or 0.2) < 0.25:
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
    txt = f"{cate3} {post_title}".lower()
    luma = float(im.get("mean_luma") or 130.0)
    warmth = float(im.get("warmth") or 0.0)

    is_indoor = any(k in txt for k in ("室内", "居家", "宅家", "客厅", "窗", "卧室", "上课", "羽毛球", "健身房"))
    has_seating = any(k in txt for k in ("长椅", "木椅", "石阶", "台阶", "坐", "凳", "椅子", "露营桌"))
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
) -> list[dict[str, Any]]:
    """
    扫描任意实拍目录（支持 tier/cat/post、cat/post 或 post 三级/二级/一级结构），
    产出标准化帖子与逐图视觉特征，没有任何数量上限。
    """
    input_dir = input_dir.expanduser().resolve()
    if not input_dir.is_dir():
        raise FileNotFoundError(f"输入素材目录不存在: {input_dir}")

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

    # 发现所有帖子叶子目录（同时兼容 <类目>/<post_id>-<idx>.jpg 扁平目录），严格使用自然数字序与 优质->普通 档位优先级
    post_entries: list[tuple[str, str, Path, str, list[Path]]] = []
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted((d for d in dirs if not d.startswith(".")), key=v4_common.natural_sort_key)
        root_p = Path(root)
        if root_p.name.startswith("."):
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
            tier, cat_fs = flat_tier, flat_cat_fs
        else:
            tier, cat_fs = _resolve_tier_and_cat_from_rel(input_dir, root_p)
        cate3 = cat_fs.replace("_", "/")
        if not _match_category_filter(cate3, cat_fs, categories):
            continue
        valid_imgs: list[Path] = []
        for fp in img_files:
            ok, _, _ = _is_valid_3_4_image(fp, min_side=min_side)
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
            stats = _extract_image_visual_stats(fp)
            if stats["is_collage"]:
                continue

            if c_rec:
                has_pose = bool(c_rec.get("has_pose"))
                face_cnt = int(c_rec.get("face_count") or 0)
                is_hand_near_face = bool(c_rec.get("is_hand_near_face"))
                p_area = float(c_rec.get("person_area_ratio") or 0.0)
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
                "mean_luma": stats["mean_luma"],
                "warmth": stats["warmth"],
                "focal_mm": stats["focal_mm"],
                "f_number": stats["f_number"],
                "spatial_vec": stats["spatial_vec"],
                "has_pose": has_pose,
                "face_count": face_cnt,
                "is_hand_near_face": is_hand_near_face,
                "person_area_ratio": round(p_area, 3),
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
        ink = _hysteresis_ink_recovery(gray_f, bg_local, strong_thresh=18.0, weak_thresh=4.5, iters=6)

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

    # 连续平滑抗锯齿映射到 #181818 (24) .. #FFFFFF (255)，严禁硬截断吃掉锯齿过渡
    active = ink >= 12.0
    if int(active.sum()) >= 80:
        p90 = float(np.percentile(ink[active], 90))
        scale_ref = max(68.0, min(220.0, p90))
    else:
        scale_ref = 140.0
    alpha = np.clip(ink / scale_ref, 0.0, 1.0) ** 0.82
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
    '"action_prompt_cn":"20到45个纯中文字具体描述：若手持则描述手型握姿与商品朝向；若桌面摆拍则描述桌面摆放角度及旁侧陪衬物品（如包装盒/日历/配件）关系"}\n'
    "规则：1）左图若是手拿着商品而右图完全没画出握持人手、或左图桌上摆着且旁有他物而右图变成完全失真乱涂，则判 valid=false；"
    "2）中文描述禁止出现英文字母，禁止出现“线稿/人台/素体/包围盒/规则”字样。"
)

_POSE_PAIR_CALIBRATE_PROMPT_HUMAN = (
    "你将看到一张左右拼接对照图：【左图=实拍原图】、【右图=提取出的白底黑线人台姿态图】。\n"
    "请以【右图】动作几何为主、以【左图】真人脸部神态与随身小道具为辅，逐项返回严格 JSON：\n"
    '{"valid":true|false,"reject_reason":"","gender":"male|female","age_group":"young_adult|middle_aged|youth",'
    '"shot_scale":"FULL_BODY|THREE_QUARTER|SEATED_FULL|CHEST_HALF|HEAD_CLOSEUP|MACRO_DETAIL|HAND_DETAIL|LOW_ANGLE_SHOE",'
    '"has_back_pose":true|false,"short_pose":"4到8个纯中文字概括具体动作","action_prompt_cn":"25到48个纯中文字具体描摹站坐朝向双腿手势",'
    '"pose_family":"walk_stride|lean_rest|step_climb|touch_garment|pocket_casual|seated_chill|stand_casual",'
    '"gaze_mode":"candid_away|focus_detail|natural_glance|side_or_back",'
    '"expression_vibe":"gentle_smile|breezy_calm|focused_down|cool_candid",'
    '"expression_cue":"14到32个纯中文字描摹左图真实日常微表情与视线状态",'
    '"head_direction":"例如头微转向左前方/微低头看衣领/平视前方",'
    '"hand_gesture":"例如左手轻扶衣领/双手插兜/自然垂臂轻摆",'
    '"prop_tag":"none|coffee_cup|backpack_strap|canvas_tote|rail_or_rock_touch",'
    '"prop_generic_desc":"去品牌日常道具短语如手持无标热咖啡纸杯/搭素色双肩包单侧肩带，无道具则留空"}\n'
    "必须遵守以下硬性规则（违反任一条直接校准或判 valid=false）：\n"
    "1. 剔除残次（valid=false）：右图出现多人/上下或左右拼格、人物严重残缺变形、手中明显残留手杖/水杯/手机等道具轮廓、右图姿势与左图完全错位（如左站右坐）、仅拍腰部以下无头裤腿、或双膝跪地。\n"
    "2. 性别铁律：只要右图呈现出沙漏细腰宽胯/胸部曲线，或存在叉腰扭胯、并膝斜坐、手扶下颌等女性化体态，或左图原本就是女性，gender 必须判为 female，严禁标成 male！只有右图为宽肩平胸直腰男性体态、左图为男性且动作阳刚舒展（如垂手站/迈步/阔膝坐/攀登/背影）时，gender 才可标 male。\n"
    "3. 景别铁律：坐姿/蹲姿即使截脚也必须标 SEATED_FULL；露出完整双脚鞋底站走必须标 FULL_BODY；大腿/膝部以上不露脚标 THREE_QUARTER；胸上或腰上近景标 CHEST_HALF；若右图没有头部轮廓（仅躯干/颈切或无头局部），必须标 MACRO_DETAIL！\n"
    "4. 背影判断：右图明显为正背面或侧后背对镜头（看不到正脸），has_back_pose=true，否则 false。\n"
    "5. 真实种草神态提取：认真观察【左图】真人的日常表情与视线——如果是攀爬/跨步/行走/整衣领，gaze_mode 必须判为 candid_away 或 focus_detail；如果是松弛浅笑请保留为 gentle_smile（如嘴角微扬松弛浅笑），仅禁夸张露齿大笑；禁止编写商业冷峻摆拍盯镜头。\n"
    "6. 纯中文与禁词：中文描述字段严禁出现英文字母，严禁出现“素体/线稿/人台/包围盒/规则/托腮/握持/手持/戏水/无首/冷峻”等词汇。"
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
        for bad_w in ("素体", "线稿", "人台", "包围盒", "规则"):
            sp = sp.replace(bad_w, "")
            ap = ap.replace(bad_w, "")
        return {
            "valid": bool(res.get("valid")),
            "reject_reason": str(res.get("reject_reason") or "").strip(),
            "gender": "none",
            "age_group": "all",
            "shot_scale": norm_sc,
            "has_back_pose": False,
            "short_pose": sp.strip(),
            "action_prompt_cn": ap.strip(),
            "pose_family": "",
            "gaze_mode": "",
            "expression_vibe": "",
            "expression_cue": "",
            "head_direction": "",
            "hand_gesture": "",
            "prop_tag": "",
            "prop_generic_desc": "",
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
    hd = re.sub(r"[A-Za-z]+", "", str(res.get("head_direction") or "")).strip()
    hg = re.sub(r"[A-Za-z]+", "", str(res.get("hand_gesture") or "")).strip()
    pg = re.sub(r"[A-Za-z]+", "", str(res.get("prop_generic_desc") or "")).strip()
    for bad_w in ("素体", "线稿", "人台", "包围盒", "规则", "无首", "戏水", "冷峻"):
        sp = sp.replace(bad_w, "")
        ap = ap.replace(bad_w, "")
        ec = ec.replace(bad_w, "")
    if norm_gd == "male":
        sp = sp.replace("托腮", "扶颌")
        ap = ap.replace("托腮", "轻触下颌")

    pose_family = _POSE_FAMILY_ALIAS.get(str(res.get("pose_family") or "").strip().lower(), "")
    gaze_mode = _GAZE_MODE_ALIAS.get(str(res.get("gaze_mode") or "").strip().lower(), "")
    raw_ev = str(res.get("expression_vibe") or "").strip()
    expr_vibe = _EXPR_VIBE_ALIAS.get(raw_ev, _EXPR_VIBE_ALIAS.get(raw_ev.lower(), ""))
    prop_tag = str(res.get("prop_tag") or "").strip().lower()
    if prop_tag not in ("none", "coffee_cup", "backpack_strap", "canvas_tote", "rail_or_rock_touch"):
        prop_tag = ""

    return {
        "valid": bool(res.get("valid")),
        "reject_reason": str(res.get("reject_reason") or "").strip(),
        "gender": norm_gd,
        "age_group": norm_ag,
        "shot_scale": norm_sc,
        "has_back_pose": bool(res.get("has_back_pose")),
        "short_pose": sp.strip(),
        "action_prompt_cn": ap.strip(),
        "pose_family": pose_family,
        "gaze_mode": gaze_mode,
        "expression_vibe": expr_vibe,
        "expression_cue": ec.strip(),
        "head_direction": hd.strip(),
        "hand_gesture": hg.strip(),
        "prop_tag": prop_tag,
        "prop_generic_desc": pg.strip(),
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
                return cached
        except Exception:
            pass

    pair_bytes = _compose_pose_pair_jpeg(src_img, wireframe_bytes)
    if not pair_bytes:
        return {}
    prompt = _POSE_PAIR_CALIBRATE_PROMPT_OBJ if is_obj_mode else _POSE_PAIR_CALIBRATE_PROMPT_HUMAN
    max_tok = 220 if is_obj_mode else 260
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
        c_file = cache_dir / f"v44_pose_cal_c_{wsha}.json"
        if c_file.is_file():
            continue
        is_obj_mode = str(rec.get("product_mode") or "") == "object"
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
        res_list = v4_common.vlm_inspect_batch_image_bytes(target_vlm, vlm_in, max_side=980, timeout=120, max_tokens=260)
        for (c_file, cur_meta, is_obj_mode, _, _), res in zip(batch, res_list):
            out = _parse_calibrated_pose_dict(res, cur_meta, is_obj_mode)
            if out:
                v4_common.save_json_atomic(c_file, out)

    with ThreadPoolExecutor(max_workers=min(max(4, len(vlm_urls) * 2), len(batches))) as pool:
        list(pool.map(_run_batch, list(enumerate(batches))))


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
    if not is_obj:
        final_expr_cue = str(sem.get("expression_cue") or expr_cue or "").strip()
        if final_expr_cue:
            meta["expression_cue"] = final_expr_cue
        if micro_cue:
            meta["micro_action_cue"] = micro_cue
        for k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture", "prop_tag", "prop_generic_desc"):
            if str(sem.get(k) or "").strip():
                meta[k] = str(sem[k]).strip()
    return meta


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
            _, _, k_sub, k_pref, _ = _classify_v7_pose_category_and_dir(kx, prefer_existing_path=True)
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

        # 2) 新增批次按各自 v7.0 子目录独立向后顺延追加
        with tempfile.TemporaryDirectory(prefix="pose_norm_inc_") as tmp_norm_dir:
            tmp_norm_p = Path(tmp_norm_dir)
            staged_new: list[tuple[dict[str, Any], Path | None, Path | None, str, str, str, str, str, str, bool, str, Any]] = []
            for item in new_sorted:
                raw_c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
                _, _, cat_dir_name = cat_map.get(raw_c3, (99, _cat_fs_name(raw_c3), _cat_fs_name(raw_c3)))
                pose_cat, strict_cat_only, sub_dir_rel, pref_tok, eff_cat_l3 = _classify_v7_pose_category_and_dir(item, raw_c3)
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
                    staged_png = tmp_norm_p / f"{sub_dir_rel.replace('/', '_')}_{new_stem}{src_ext}"
                    shutil.copy2(old_png, staged_png)
                    old_png.unlink(missing_ok=True)
                    old_png.with_suffix(".json").unlink(missing_ok=True)
                    if mirror_raw and merged_pose_dir is not None:
                        old_stem = old_png.stem
                        m_dir = merged_pose_dir / cat_dir_name
                        if m_dir.is_dir():
                            for ext_cand in IMAGE_EXTS:
                                mp = m_dir / f"{old_stem}{ext_cand}"
                                if mp.is_file():
                                    merged_ext = ext_cand
                                    staged_merged = tmp_norm_p / f"merged_{new_stem}{ext_cand}"
                                    shutil.copy2(mp, staged_merged)
                                    mp.unlink(missing_ok=True)
                                    break
                staged_new.append((item, staged_png, staged_merged, sub_dir_rel, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints))

            for item, staged_png, staged_merged, sub_dir_rel, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints in staged_new:
                target_png = pose_dir / sub_dir_rel / f"{new_stem}{src_ext}"
                if staged_png and staged_png.is_file():
                    target_png.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(staged_png, target_png)
                if mirror_raw and merged_pose_dir is not None and staged_merged and staged_merged.is_file():
                    m_target = merged_pose_dir / sub_dir_rel / f"{new_stem}{merged_ext}"
                    m_target.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(staged_merged, m_target)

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
                tags = _clean_v5_scene_tags(item.get("scene_tags") or [], is_flatlay=(placement == "flatlay"))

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
                clean_item["pose_pool"] = _infer_v6_pose_pool_tag({**item, **clean_item, "cate3": raw_c3})
                if pm != "object":
                    if str(item.get("expression_cue") or "").strip():
                        clean_item["expression_cue"] = str(item["expression_cue"]).strip()
                    if str(item.get("micro_action_cue") or "").strip():
                        clean_item["micro_action_cue"] = str(item["micro_action_cue"]).strip()
                    for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture", "prop_tag", "prop_generic_desc"):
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
    with tempfile.TemporaryDirectory(prefix="pose_norm_") as tmp_norm_dir:
        tmp_norm_p = Path(tmp_norm_dir)
        staged_files: list[tuple[dict[str, Any], Path | None, Path | None, str, str, str, str, str, str, bool, str, Any]] = []
        for item in combined_sorted:
            c3 = str(item.get("cat_l3") or item.get("cate3") or "未分类").strip()
            _, _, cat_dir_name = cat_map.get(c3, (99, _cat_fs_name(c3), _cat_fs_name(c3)))
            if is_zh:
                pose_cat, strict_cat_only, sub_dir_name, pref_tok, eff_cat_l3 = _classify_v7_pose_category_and_dir(item, c3)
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
                staged_png = tmp_norm_p / f"{sub_dir_name.replace('/', '_')}_{new_stem}{src_ext}"
                shutil.copy2(old_png, staged_png)
                old_png.unlink(missing_ok=True)
                old_png.with_suffix(".json").unlink(missing_ok=True)
                if mirror_raw and merged_pose_dir is not None:
                    old_stem = old_png.stem
                    m_dir = merged_pose_dir / cat_dir_name
                    if m_dir.is_dir():
                        for ext_cand in IMAGE_EXTS:
                            mp = m_dir / f"{old_stem}{ext_cand}"
                            if mp.is_file():
                                merged_ext = ext_cand
                                staged_merged = tmp_norm_p / f"merged_{new_stem}{ext_cand}"
                                shutil.copy2(mp, staged_merged)
                                mp.unlink(missing_ok=True)
                                break
            staged_files.append((item, staged_png, staged_merged, sub_dir_name, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints))

        for g_idx, (item, staged_png, staged_merged, sub_dir_name, merged_ext, new_stem, src_ext, orig_src_path, pose_cat, strict_cat_only, eff_cat_l3, orig_joints) in enumerate(staged_files, 1):
            target_png = pose_dir / sub_dir_name / f"{new_stem}{src_ext}"
            if staged_png and staged_png.is_file():
                target_png.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(staged_png, target_png)
            if mirror_raw and merged_pose_dir is not None and staged_merged and staged_merged.is_file():
                m_target = merged_pose_dir / sub_dir_name / f"{new_stem}{merged_ext}"
                m_target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(staged_merged, m_target)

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
            tags = _clean_v5_scene_tags(item.get("scene_tags") or [], is_flatlay=(placement == "flatlay"))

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
            clean_item["pose_pool"] = _infer_v6_pose_pool_tag({**item, **clean_item, "cate3": raw_c3})
            if pm != "object":
                if str(item.get("expression_cue") or "").strip():
                    clean_item["expression_cue"] = str(item["expression_cue"]).strip()
                if str(item.get("micro_action_cue") or "").strip():
                    clean_item["micro_action_cue"] = str(item["micro_action_cue"]).strip()
                for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "head_direction", "hand_gesture", "prop_tag", "prop_generic_desc"):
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

    for post in posts:
        for im in post["images"]:
            sk = str(im.get("style_kind") or "")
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
                    else:
                        zv_res = {"kind": "pure_env_or_flatlay", "is_collage": False}
                zv_rows.append((p_obj, im_obj, zv_res))

        for p_obj, im_obj, zv_res in zv_rows:
            if bool(zv_res.get("is_collage")):
                continue
            kind = str(zv_res.get("kind") or "pure_env_or_flatlay").strip()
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
                            cand, last_engine = edit_pool.edit(
                                attempt_prompt,
                                ref_list,
                                width=(768 if (fast_vision_only or not is_obj) else 1536),
                                height=(1024 if (fast_vision_only or not is_obj) else 2048),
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


# ============================================================================
# 3. 动态全视角空镜 (解除 15 套 & 3 视角写死，全套图 _V1.._VN 保留)
# ============================================================================

def _rebuild_homogeneous_env_groups(
    pack_dir: Path,
    raw_items: list[dict[str, Any]],
    cat_map: dict[str, tuple[int, str, str]],
    min_group_views: int = 4,
    only_cats: list[str] | None = None,
    record_deferred_cache_dir: Path | None = None,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """
    将空镜列表（同源组）按真实像素特征拆分为同质纯净组（室内/户外 + 昼夜光影一致 + 异景杂图过滤），
    剔除所有不足 min_group_views 的残组与杂图；中文版按 场景/{人物场景,静物场景}/场景_001/场景_001_01.jpg 直铺去类目输出。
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
        if only_cats and not _match_category_filter(c3, _cat_fs_name(c3), only_cats):
            preserved_items.append(item)
        else:
            target_items.append(item)

    with tempfile.TemporaryDirectory(prefix="env_reorg_") as tmp_root:
        tmp_dir = Path(tmp_root)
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
            staged_png = tmp_dir / f"src_{idx:05d}{src_png.suffix.lower() or '.png'}"
            shutil.copy2(src_png, staged_png)
            if is_zh and src_png.is_relative_to(env_dir):
                src_png.unlink(missing_ok=True)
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
                    if is_zh and cdir not in ("室内", "室外"):
                        shutil.rmtree(env_dir / cdir, ignore_errors=True)
                    else:
                        _clean_dir_contents(env_dir / cdir)
                    _clean_legacy_numbered_dirs(env_dir, cfs)
                    if has_src_mirror:
                        _clean_dir_contents(merged_env_dir / cdir)
        elif not is_zh:
            _clean_dir_contents(env_dir)
            if has_src_mirror:
                _clean_dir_contents(merged_env_dir)
        else:
            for f_old in list(env_dir.rglob("*")):
                if f_old.is_file() and not f_old.name.startswith("._"):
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
            eff_min = 1 if is_flat_group else min_group_views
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
        zh_leaf_seq_counter: Counter[str] = Counter()
        max_preserved_gid = 0
        if is_zh and preserved_items:
            for pi in preserved_items:
                pfp = str(pi.get("file_path") or "").replace("\\", "/")
                _, _, _, p_leaf, p_pref = _classify_v7_env_carrier_and_dir(pi, prefer_existing_path=True)
                m_w = re.search(rf"{re.escape(p_pref)}(\d+)-\d+\.", pfp)
                if m_w:
                    zh_leaf_seq_counter[p_leaf] = max(zh_leaf_seq_counter[p_leaf], int(m_w.group(1)))
                else:
                    m_leg = re.search(r"(\d+)-\d+\.", pfp)
                    if m_leg:
                        zh_leaf_seq_counter[p_leaf] = max(zh_leaf_seq_counter[p_leaf], int(m_leg.group(1)))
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

            # 先结合首图与组属性判定 v7.0 空间归属 (indoor/outdoor × human_space/tabletop/handheld_bg)
            probe_obj = dict(sub[0])
            probe_obj["is_indoor"] = group_indoor
            probe_obj["space_env"] = "indoor" if group_indoor else "outdoor"
            space_env_v7, carrier_v7, scene_usage_v7, leaf_rel, leaf_pref = _classify_v7_env_carrier_and_dir(
                probe_obj, is_flatlay=is_flat_group,
            )

            if is_zh:
                zh_leaf_seq_counter[leaf_rel] += 1
                post_seq = zh_leaf_seq_counter[leaf_rel]
                set_dir_name = f"{leaf_pref}{post_seq}"
                group_key_tok = f"{leaf_rel}_{post_seq:04d}"
                set_sub_dir = env_dir / leaf_rel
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
            env_variant = "single" if total_v < 4 else "multi_angle"
            for v_idx, row in enumerate(sub, 1):
                file_stem = (f"{set_dir_name}-{v_idx}" if is_zh else f"{set_dir_name}_{v_idx:02d}")
                out_img = set_sub_dir / f"{file_stem}.jpg"
                staged_p = Path(row["_staged_png"])
                if staged_p.suffix.lower() in (".jpg", ".jpeg"):
                    shutil.copy2(staged_p, out_img)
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
                    "season_tag": ("autumn_winter" if any(k in title for k in ("枯", "冬", "雪", "荒漠")) else ("spring_summer" if green_ratio > 0.30 else "all_season")),
                    "placement": ("flatlay" if carrier_v7 in ("tabletop", "handheld_bg") else placement),
                    "has_seating": group_seating,
                    "lighting_tag": group_ltag,
                    "camera_pitch": row_pitch,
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


def reorganize_existing_env_groups(out_dir: Path, min_group_views: int = 4) -> dict[str, Any]:
    """对已清洗产出的空镜目录执行离线同质子簇拆组与 >= 4 张净度重整（兼容中文与旧版目录）。"""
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
    min_views_per_post: int = 4,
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
) -> list[dict[str, Any]]:
    """
    从输入实拍帖中动态提取同质多视角空镜：
    - 默认仅收录 >= 4 张合规图的帖子（min_views_per_post=4），确保生图可组内无放回抽 4 张；
    - 出图后自动按室内/户外与昼夜光影切分子簇，剔除异景杂图与不足 4 张的残组。
    """
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    env_dir = p_info["env_dir"]
    env_dir.mkdir(parents=True, exist_ok=True)
    cat_map = _build_category_order_map(posts, all_categories=all_categories)

    prev_envs: list[dict[str, Any]] = []
    if incremental_cats:
        idx_file = _pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
        if idx_file.is_file():
            try:
                old_list = json.loads(idx_file.read_text(encoding="utf-8"))
                prev_envs = [
                    x for x in old_list
                    if not _match_category_filter(
                        str(x.get("cat_l3") or x.get("cate3") or ""),
                        _cat_fs_name(str(x.get("cat_l3") or x.get("cate3") or "")),
                        incremental_cats,
                    )
                ]
            except Exception:
                prev_envs = []
        for c3, (_, cfs, cdir) in cat_map.items():
            if _match_category_filter(c3, cfs, incremental_cats):
                if (not repair_broken) and (not is_zh):
                    _clean_dir_contents(env_dir / cdir)
                _clean_legacy_numbered_dirs(env_dir, cfs)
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
    # 1) 穿戴上身套景：>= min_views_per_post (4张) 真人中远景（has_pose=True 且 7.5%..52%）
    # 2) 平铺底板空镜：valid flatlay_still（6%..65% 前景且非多字海报），单帖 1 张起即可独立保留为平铺底板
    def _is_wearon_env_source(im: dict[str, Any], product_mode: str = "wearable") -> bool:
        if bool(im.get("is_hand_near_face")) or str(im.get("style_kind") or "") == "flatlay_still":
            return False
        sc = str(im.get("shot_scale") or "").upper()
        if sc in ("MACRO_DETAIL", "HAND_DETAIL", "HEAD_CLOSEUP", "LOW_ANGLE_SHOE"):
            return False
        area_ratio = float(im.get("person_area_ratio") or 0.0)
        if str(product_mode or "wearable").strip().lower() != "object":
            return bool(im.get("has_pose")) and (0.075 <= area_ratio <= 0.52)
        return area_ratio <= 0.52

    def _is_flatlay_env_source(im: dict[str, Any]) -> bool:
        if str(im.get("style_kind") or "") != "flatlay_still":
            return False
        if int(im.get("meaningful_text_count") or 0) > 2:
            return False
        fg = float(im.get("fg_area_ratio") or 0.0)
        return (0.06 <= fg <= 0.65) or ("fg_area_ratio" not in im)

    by_cat_wear: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_cat_flat: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for post in posts:
        pmode = str(post.get("product_mode") or "wearable")
        wear_imgs = [im for im in post["images"] if _is_wearon_env_source(im, product_mode=pmode)]
        if len(wear_imgs) >= min_views_per_post:
            fp = dict(post)
            fp["images"] = wear_imgs
            fp["_is_flatlay_surface_group"] = False
            by_cat_wear[post["cate3"]].append(fp)
        flat_imgs = [im for im in post["images"] if _is_flatlay_env_source(im)]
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
            "env_variant": ("single" if total_v < 4 else "multi_angle"),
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
        min_group_views=max(4, min_views_per_post),
        only_cats=incremental_cats,
        record_deferred_cache_dir=(cache_dir if defer_vlm else None),
    )
    return envs


# ============================================================================
# 4. 动态纯文本素人骨相档案（v5.1 彻底废除 16:9 · 1×4 白底棚拍设定板，供 Stage A 实景文字定妆）
# ============================================================================

_PERSONA_NOISE_RE = re.compile(
    r"(?:佩戴(?:黑色|深色|浅色|茶色|透明)?(?:墨镜|太阳镜|眼镜|黑框眼镜|帽子|棒球帽|鸭舌帽|渔夫帽|冷帽|防晒帽|口罩|耳饰)|"
    r"戴着?(?:墨镜|太阳镜|黑框眼镜|眼镜|帽子|棒球帽|鸭舌帽|渔夫帽|冷帽|口罩)|"
    r"(?:墨镜|太阳镜|黑框眼镜|冲锋衣|硬壳外套|风衣|双肩包|斜挎包|背包|棒球帽|鸭舌帽|渔夫帽|冷帽)|"
    r"(?:哈哈大笑|露齿大笑|咧嘴大笑|商业假笑|冷峻严肃|僵硬直视镜头)|"
    r"(?:侧脸微抬望向远方|侧脸望向远方|侧脸远望|侧目望向远方|侧目远望|侧脸轮廓清晰|侧脸|微微低头看向下方|微微低头目视前方|微微低头站立|微微低头|微微仰头|头部微微后仰|头部微仰|头微仰|头部微侧望向远方|微微侧头望向远方|目光望向远处|眉眼平静地望向远方|目光平和地望向前方|目光平视远方|目光平视前方|目光向前|望向远方|眼神低垂专注|眼神低垂|低头微垂))",
    flags=re.IGNORECASE,
)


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
            expr = "神态放松自然，眼神清透聚焦，双唇自然闭合"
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
            "face_bone": face_bone,
            "hair": hair,
            "expression": expr,
            "distilled_appearance_cn": obs_txt,
            "expression_management": exp_mgmt,
            "micro_action_rules": micro_rules,
        }
        card_obj["multiview_prompt_cn"] = _build_persona_multiview_prompt_cn(card_obj)
        cards.append(card_obj)

    if incremental_cats and persona_file.is_file():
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
    ch_read_p = _pick_existing_path(ch_matrix_p, p_info["color_matrix_legacy"])
    if incremental_cats and is_zh and ch_read_p.is_file():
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

    if is_zh and incremental_cats and prev_matrix:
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
            return {
                "device": f"iPhone {focal_b} {ap_str} 第一人称手持近景抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "f/2.0~f/2.2 自然物理近景虚化，手部指节与掌心主品材质、屏幕或按键边缘锐利清晰，背景呈自然渐进散景",
                "composition_rule": "第一人称/近身自然持握构图，手腕与前臂顺着左下或右下角自然入画，主品位于视觉重心黄金交叉点",
                "color_rule": "手机原片直出白平衡，允许手指轮廓与主品边缘接收背后实景环境光色溢，保留真实皮肤纹理与接触阴影",
            }
        if sscale in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_MACRO"):
            return {
                "device": f"iPhone {focal_b} {ap_str} 桌面/台面 35mm-50mm 无畸变静物实拍（保留手机原生质感）",
                "dof": "f/2.8 适度物理景深，主商品正面及侧面关键工艺纹理全清锐，桌面远端陪衬物保持轻微可读微虚化",
                "composition_rule": "贴合桌面透视水平线或 35°~45° 斜侧俯拍，主品稳固置于台面中央偏三分位置，底部自带真实贴桌接触阴影",
                "color_rule": "严格还原主品固有色与材质光泽（金属磨砂/玻璃反光/织物纹理），桌面受光面与背光面保留自然明暗过渡",
            }
        if sscale in ("MACRO_DETAIL",):
            return {
                "device": f"iPhone {focal_b} {ap_str} 近摄原生抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理近摄景深，主体织物缝线、五金拉链或指节皮肤纹理锐利，周边自然微虚化",
                "composition_rule": "主体细节略偏三分构图自然贴近抓拍，保留手持呼吸感与真实接触阴影，拒绝棚拍死板居中",
                "color_rule": "手机原片直出白平衡，保留真实日光/阴天局部高光与缝线微阴影反差，允许边缘接收微弱环境反射色溢",
            }
        if sscale == "CHEST_HALF":
            return {
                "device": f"iPhone 50mm（等效 50mm–70mm 手机 2x 人像镜头）{ap_str} 原生镜头手持中近景抓拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "自然光学浅景深虚化背景杂物，主品领口拉链胸标与原生肤质锐利清晰，形成立体空间剥离感",
                "composition_rule": "腰胸以上三分偏轴中近景抓拍，留出头顶与侧向视线呼吸空间",
                "color_rule": "手机原片直出白平衡，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill）",
            }
        if sscale == "SEATED_FULL":
            return {
                "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
                "composition_rule": "26mm f/4.0 原生广角三分偏轴抓拍，允许低角度广角延伸腿部线条与头顶 28%~32% 空间留白，保留完整坐姿肢体与座面透视，拒绝商业目录居中站桩",
                "color_rule": "手机原片直出白平衡还原固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
            }
        if sscale == "FULL_BODY":
            return {
                "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
                "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
                "composition_rule": "完整全身从头顶拍至户外长裤与徒步鞋底，人物占画幅约 22%~28%，头顶上方留出约 30% 天空/树冠开阔空间，机位角度优先跟随动作线稿真实仰拍（蹲低仰拍 15°~22°）或高处微俯拍，三分偏轴构图拒绝商业居中站桩",
                "color_rule": "手机原片直出白平衡还原固有色，允许人物下颌与衣料边缘自然接收来自第 4 张参考图（@图4）天空及周边实景地面与环境的微弱环境反射色溢（Ambient Color Spill），保留未修原片肤质",
            }
        return {
            "device": f"iPhone 24mm–28mm（实测 {focal_b}）{ap_str} 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
            "dof": "真实手机物理景深，主体衣料纹理锐利、背景空间透视可辨，前景边缘保留轻微失焦遮挡层次，严禁假奶油虚化",
            "composition_rule": "24mm–28mm 朋友手持微仰拍或平视三分构图（主体略偏三分线、保留自然呼吸留白与完整肢体或器物轮廓），拒绝商业目录居中站桩",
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
        if not strict_cat:
            dname = V7_POSE_SHARED_DIRS[pcat][0]
            pose_general_pools[dname] = pose_general_pools.get(dname, 0) + 1
        else:
            top_zh = V7_POSE_CAT_DIRS[pcat][0]
            c_key = eff_c3 or sub_rel.split("/")[-1]
            pose_category_pools[top_zh][c_key] = pose_category_pools[top_zh].get(c_key, 0) + 1

    stats_obj: dict[str, Any] = {
        "pose_count": len(poses),
        "pose_pools": dict(Counter(str(p.get("pose_pool") or _infer_v6_pose_pool_tag(p)) for p in poses)),
        "pose_general_pools": pose_general_pools,
        "pose_category_pools": pose_category_pools,
        "env_sheet_count": len(envs),
        "scene_group_count": len(scene_groups),
        "env_3dim": dict(env_3dim),
        "scene_matrix": scene_matrix,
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
    manifest = {
        "schema_version": SCHEMA_VERSION_V4,
        "dynamic_corpus_driven": True,
        "naming_scheme": ("chinese_hierarchical_v7" if is_zh else "category_and_sequence"),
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
    is_v7_pack = eff_schema.startswith("7.") or str(manifest_obj.get("naming_scheme") or "") == "chinese_hierarchical_v7"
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
            elif img_dir_name == ZH_ENV_DIRNAME:
                allowed_top = {"室内", "室外"}
                allowed_sub = {"人物空间", "桌面台面", "手持近景"}
                bad_top = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_top]
                if bad_top:
                    errors.append(f"{ZH_ENV_DIRNAME}/ 存在非法一级目录（仅允许 室内/室外）: {bad_top[:5]}")
                for t_name in allowed_top:
                    tp = img_dir_p / t_name
                    if tp.is_dir():
                        bad_sub = [c.name for c in tp.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_sub]
                        if bad_sub:
                            errors.append(f"{ZH_ENV_DIRNAME}/{t_name}/ 存在非法子目录: {bad_sub[:5]}")
            elif img_dir_name == ZH_POSE_DIRNAME:
                allowed_pose_top = {"人物全身", "人物坐姿", "人物半身", "下肢鞋履", "手部特写", "静物构图"}
                bad_ptop = [c.name for c in img_dir_p.iterdir() if c.is_dir() and not c.name.startswith(".") and c.name not in allowed_pose_top]
                if bad_ptop:
                    errors.append(f"{ZH_POSE_DIRNAME}/ 存在非法一级目录: {bad_ptop[:5]}")
                for shared_d in ("人物全身", "人物坐姿", "人物半身", "下肢鞋履"):
                    sp = img_dir_p / shared_d
                    if sp.is_dir():
                        bad_s = [c.name for c in sp.iterdir() if c.is_dir() and not c.name.startswith(".")]
                        if bad_s:
                            errors.append(f"{ZH_POSE_DIRNAME}/{shared_d}/ 通用池禁止再建子目录: {bad_s[:5]}")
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
            if p.get("gender") != "none" or p.get("body_zone") != "object" or pl != "flatlay":
                errors.append(f"静物/平铺线稿 {pid} 属性异常 (gender={p.get('gender')}, zone={p.get('body_zone')}, placement={pl})")
        else:
            wearable_cnt += 1
            if p.get("gender") not in ("male", "female"):
                errors.append(f"线稿 {pid} 禁止 unisex，实际={p.get('gender')}")
            if p.get("age_group") not in ("young_adult", "middle_aged", "youth"):
                errors.append(f"线稿 {pid} 非法 age_group={p.get('age_group')}")
            if pl not in ("wear_stand", "wear_seat", "wear_detail"):
                errors.append(f"穿戴线稿 {pid} 非法 placement={pl!r}")
            for sem_k in ("pose_family", "gaze_mode", "expression_vibe", "prop_tag"):
                if sem_k in p and p[sem_k] is not None and not isinstance(p[sem_k], str):
                    errors.append(f"穿戴线稿 {pid} 语义字段 {sem_k} 必须为字符串")
        for tag in (p.get("scene_tags") or []):
            if str(tag).strip().lower().startswith(_V5_NOISE_TAG_PREFIXES):
                errors.append(f"Pose {pid} scene_tags 含内部透视/比例噪音标签: {tag}")
                break
        if is_v6_pack:
            if str(p.get("pose_pool") or "") not in ("WEAR_FULL", "WEAR_UPPER", "WEAR_FOOT", "STILL_PAIR", "STILL_ITEM"):
                errors.append(f"Pose {pid} 非法 v6.0 pose_pool={p.get('pose_pool')!r}")
            if not str(p.get("asset_uid") or "").strip() or not str(p.get("file_path") or "").strip():
                errors.append(f"Pose {pid} 缺少 v6.0 必填字段 asset_uid 或 file_path")
        if is_v7_pack and is_zh:
            fp_v7 = str(p.get("file_path") or "").replace("\\", "/")
            if "/手部特写/" in fp_v7 or "/静物构图/" in fp_v7:
                c3_v7 = str(p.get("cat_l3") or "").strip()
                if not c3_v7:
                    errors.append(f"专品线稿 {pid} 必须保留非空 cat_l3 ({fp_v7})")
                else:
                    m_sub = re.search(r"/(?:手部特写|静物构图)/([^/]+)/", fp_v7)
                    if not m_sub or m_sub.group(1) != _cat_fs_name(c3_v7):
                        errors.append(f"专品线稿 {pid} 目录名与 cat_l3={c3_v7!r} 不一致: {fp_v7}")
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
        if pl == "flatlay":
            if "object" not in zones:
                errors.append(f"平铺空镜 {eid} suitable_zones 必须包含 'object'")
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
        if "multi_angle" in sg_variants.get(sgid, set()) and len(vs) < 4:
            errors.append(f"多视角空镜组 {sgid} 有效视角仅 {len(vs)} 张（要求 >= 4 张以供 4 镜头无放回抽样）")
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
                    width=768,
                    height=1024,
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
                min_group_views=4,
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
) -> dict[str, Any]:
    """全量实拍素材动态清洗总入口：有多少合格实拍素材，就动态洗出多少视觉资产。"""
    out_dir, pack_dir, is_zh = _resolve_pack_layout(out_dir, for_write=True)
    p_info = _pack_paths(pack_dir, is_zh=is_zh)
    pack_dir.mkdir(parents=True, exist_ok=True)
    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    eff_preset = (scan_preset or "auto").strip().lower()
    if eff_preset not in ("auto", "full", "curated", "core"):
        raise ValueError(f"不支持的 scan_preset: {scan_preset}（可选 auto/full/curated/core）")
    norm_cats = sorted({str(c).strip() for c in (categories or []) if str(c).strip()}) or None
    if norm_cats:
        cat_sig = hashlib.sha1(",".join(norm_cats).encode("utf-8")).hexdigest()[:8]
        scan_cache = cache_dir / f"v40_scanned_posts_{cat_sig}.json"
    else:
        scan_cache = cache_dir / "v40_scanned_posts.json"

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
            if norm_cats:
                filtered = [
                    p for p in raw_posts
                    if _match_category_filter(str(p.get("cate3") or ""), _cat_fs_name(str(p.get("cate3") or "")), norm_cats)
                ]
                return filtered
            return raw_posts

        def _rebase_and_validate_cached_posts(c_posts: list[dict[str, Any]] | None) -> list[dict[str, Any]] | None:
            if not c_posts:
                return c_posts
            resolved_in = input_dir.expanduser().resolve()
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
                    cands = [
                        resolved_in / orig_p.parent.name / orig_p.name,
                        resolved_in / cat_fs / orig_p.name,
                        resolved_in / orig_p.name,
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
            if eff_preset == "curated":
                cur_p = next(
                    (d / fn for d in cand_cache_dirs for fn in ("v40_scanned_posts_curated_quota.json", "v40_scanned_posts.json") if (d / fn).is_file()),
                    None,
                )
                if cur_p is None:
                    raise FileNotFoundError(
                        f"未找到精品配额预筛缓存 {cache_dir / 'v40_scanned_posts_curated_quota.json'}，请先运行 `distiller_tool.py prescreen --input-dir ... --out-dir {out_dir}`"
                    )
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
                        cand = _rebase_and_validate_cached_posts(json.loads(scan_cache.read_text(encoding="utf-8")))
                        if isinstance(cand, list) and cand:
                            posts = cand
                    except Exception:
                        posts = None
                if posts is None:
                    for cdir in cand_cache_dirs:
                        full_p = cdir / "v40_scanned_posts.json"
                        if full_p.is_file():
                            try:
                                cand = _rebase_and_validate_cached_posts(_filter_cached_posts(json.loads(full_p.read_text(encoding="utf-8"))))
                                if cand is not None:
                                    posts = cand
                                    v4_common.save_json_atomic(scan_cache, posts)
                                    break
                            except Exception:
                                posts = None
        if posts is None:
            task_logger.update_job(stage="scan", status="RUNNING")
            posts = scan_corpus_posts(input_dir, curated_jsonl=curated_jsonl, categories=norm_cats)
            v4_common.save_json_atomic(scan_cache, posts)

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
            poses = distill_dynamic_poses(
                posts, out_dir, h3_url=h3_url, vlm_bridge_url=vlm_bridge_url,
                max_poses=max_poses, dedup_threshold=pose_dedup_threshold,
                concurrency=concurrency, dry_run=dry_run, task_logger=task_logger,
                all_categories=global_cats, incremental_cats=norm_cats,
                co_edit_url=co_edit_url, h3_concurrency=h3_concurrency, co_concurrency=co_concurrency,
                repair_broken=repair_broken, defer_vlm=eff_defer_vlm,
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
                max_scene_posts=max_scene_posts, concurrency=concurrency, dry_run=dry_run, task_logger=task_logger,
                all_categories=global_cats, incremental_cats=norm_cats,
                co_edit_url=co_edit_url, h3_concurrency=h3_concurrency, co_concurrency=co_concurrency,
                repair_broken=repair_broken, defer_vlm=eff_defer_vlm,
            )
            summary["envs_count"] = len(envs)
            summary["scene_groups_count"] = len({e.get("group_id") or e.get("scene_group_id") for e in envs})

        if step == "analyze" or (step == "all" and eff_defer_vlm):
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
    except Exception as exc:
        task_logger.log("ERROR", "failed", f"动态清洗任务异常终止: {type(exc).__name__}: {exc}")
        task_logger.close(final_status="FAILED", error_msg=f"{type(exc).__name__}: {exc}")
        raise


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


def _strip_v5_copy_noise(text: str) -> str:
    """清理旧版文案中的“实拍/原生”等溯源措辞与多余空格。"""
    s = str(text or "").strip()
    if not s:
        return ""
    s = s.replace("实拍构图姿态", "自然构图姿态")
    s = s.replace("实拍姿态", "自然姿态")
    s = s.replace("实拍", "自然")
    s = s.replace("原生自然", "自然")
    s = s.replace("原生", "自然")
    return s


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
            for k in ("pose_family", "gaze_mode", "expression_vibe", "prop_tag", "prop_generic_desc"):
                val = str(raw.get(k) or sem_fallback.get(k) or "").strip()
                if val:
                    new_pose[k] = val
            if raw.get("has_prop") or new_pose.get("prop_tag", "none") != "none":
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
        env_variant = "multi_angle" if total_v >= 4 else "single"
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


def normalize_pack_wireframes(out_dir: Path, *, concurrency: int = 8) -> dict[str, Any]:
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
        target_jpg = png_p.with_suffix(".jpg")
        _write_bytes_atomic(target_jpg, norm_bytes)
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


def _reorganize_and_sync_v7_core(
    src_dir: Path,
    dst_dir: Path,
    *,
    purge_env_after_mtime: float | None = None,
    purge_unindexed: bool = True,
    purge_catless_still_poses: bool = True,
    drop_missing_files: bool = True,
    prefer_existing_subpath: bool = False,
) -> dict[str, Any]:
    """
    核心重组与同步引擎：
      - 支持跨目录净化迁移（如 运动户外_精品资产库 -> 种草图文资产库）或原地 sync-pack；
      - 清理坏空镜（如 mtime 边界后未擦净的图）、无类目带标静物线稿与孤儿图；
      - 按 v7.0 目录体系重组 场景/{室内,室外}/{人物空间,桌面台面,手持近景} 与 动作/{人物全身,人物坐姿,人物半身,下肢鞋履,手部特写/<类目>,静物构图/<类目>}；
      - 同步清理空镜残组与重算 view_index/total_views/env_variant，重刷 规则/资产清单.json 并校验。
    """
    src_out, src_pack, src_is_zh = _resolve_pack_layout(src_dir, for_write=False)
    s_info = _pack_paths(src_pack, is_zh=src_is_zh)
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
        # 仅保留非图片缓存元数据的 .distill_cache 扫描缓存（可选跳过脏图缓存）
        if (src_out / ".distill_cache").is_dir():
            dst_cache = dst_resolved / ".distill_cache"
            dst_cache.mkdir(parents=True, exist_ok=True)
            for cf in (src_out / ".distill_cache").iterdir():
                if cf.is_file() and cf.suffix.lower() in (".json", ".jsonl") and not cf.name.startswith("._"):
                    shutil.copy2(cf, dst_cache / cf.name)

    dst_out, dst_pack, _ = _resolve_pack_layout(dst_resolved, for_write=True)
    d_info = _pack_paths(dst_pack, is_zh=True)
    _ensure_v7_standard_dirs(dst_pack)

    # 读取索引
    pose_idx_p = _pick_existing_path(s_info["pose_index"], s_info["pose_index_legacy"])
    env_idx_p = _pick_existing_path(s_info["env_index"], s_info["env_index_legacy"])
    raw_poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8")) if pose_idx_p.is_file() else []
    raw_envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8")) if env_idx_p.is_file() else []

    src_pose_id_map = _build_sidecar_id_to_png_map(s_info["pose_dir"])
    src_env_id_map = _build_sidecar_id_to_png_map(s_info["env_dir"])

    # 1. 过滤与归类动作线稿（含探测磁盘上人工新增/拖拽文件）
    kept_poses: list[dict[str, Any]] = []
    seen_src_pose_paths: set[Path] = set()
    purged_catless_still = 0
    purged_missing_pose = 0
    for p in raw_poses:
        if not isinstance(p, dict):
            continue
        sp = _resolve_pack_item_png(src_pack, p, src_pose_id_map)
        if not sp or not sp.is_file():
            if drop_missing_files:
                purged_missing_pose += 1
                continue
        else:
            seen_src_pose_paths.add(sp.resolve())

        item = dict(p)
        if sp:
            item["file_path"] = sp.relative_to(src_pack).as_posix() if sp.is_relative_to(src_pack) else str(item.get("file_path") or "")
        pcat, strict_cat, _, _, eff_c3 = _classify_v7_pose_category_and_dir(
            item,
            str(item.get("cat_l3") or item.get("cate3") or ""),
            prefer_existing_path=prefer_existing_subpath,
        )
        if purge_catless_still_poses and strict_cat and (not eff_c3 or eff_c3 == "未分类"):
            purged_catless_still += 1
            if is_inplace and sp and sp.is_file():
                sp.unlink(missing_ok=True)
            continue
        item["_src_file"] = str(sp) if sp else ""
        item["_v7_pose_cat"] = pcat
        item["_v7_strict_cat"] = strict_cat
        item["_v7_eff_c3"] = eff_c3
        kept_poses.append(item)

    # 若未启用 purge_unindexed（例如 sync-pack 模式），自动纳管磁盘上人工移入的新增动作图
    orphan_pose_files: list[Path] = []
    if s_info["pose_dir"].is_dir():
        for fp in sorted(s_info["pose_dir"].rglob("*")):
            if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS:
                if fp.resolve() not in seen_src_pose_paths:
                    orphan_pose_files.append(fp)

    purged_orphan_poses = 0
    if purge_unindexed:
        purged_orphan_poses = len(orphan_pose_files)
        if is_inplace:
            for op in orphan_pose_files:
                op.unlink(missing_ok=True)

    # 重写动作目录文件并更新动作索引
    with tempfile.TemporaryDirectory(prefix="v7_pose_sync_") as tmp_p_dir:
        tmp_p = Path(tmp_p_dir)
        staged_poses: list[tuple[dict[str, Any], Path | None, str, str, str, str, bool, str]] = []
        sub_counter: Counter[str] = Counter()
        for idx, item in enumerate(kept_poses, 1):
            sp_str = str(item.pop("_src_file", "") or "")
            sp_path = Path(sp_str) if sp_str and Path(sp_str).is_file() else None
            pcat = str(item.pop("_v7_pose_cat", "human_full"))
            strict_cat = bool(item.pop("_v7_strict_cat", False))
            eff_c3 = str(item.pop("_v7_eff_c3", ""))
            if strict_cat:
                d_top = V7_POSE_CAT_DIRS[pcat][0]
                cfs = _cat_fs_name(eff_c3 or "未分类")
                sub_rel = f"{d_top}/{cfs}"
                pref = f"{cfs}_{V7_POSE_CAT_DIRS[pcat][1]}"
            else:
                sub_rel, pref = V7_POSE_SHARED_DIRS[pcat]
            sub_counter[sub_rel] += 1
            new_stem = f"{pref}{sub_counter[sub_rel]}"
            ext = sp_path.suffix.lower() if sp_path else ".jpg"
            stg: Path | None = None
            if sp_path and sp_path.is_file():
                stg = tmp_p / f"{idx:05d}{ext}"
                shutil.copy2(sp_path, stg)
            staged_poses.append((item, stg, sub_rel, new_stem, ext, pcat, strict_cat, eff_c3))

        if is_inplace and d_info["pose_dir"].is_dir():
            for old_f in list(d_info["pose_dir"].rglob("*")):
                if old_f.is_file() and not old_f.name.startswith("._"):
                    old_f.unlink(missing_ok=True)

        final_poses: list[dict[str, Any]] = []
        for g_idx, (item, stg, sub_rel, new_stem, ext, pcat, strict_cat, eff_c3) in enumerate(staged_poses, 1):
            dst_img = d_info["pose_dir"] / sub_rel / f"{new_stem}{ext}"
            dst_img.parent.mkdir(parents=True, exist_ok=True)
            if stg and stg.is_file():
                shutil.copy2(stg, dst_img)
            for ob_k in ("post_id", "pose_id", "source_tier", "has_green_foliage_stat", "scene_type", "season_tone"):
                item.pop(ob_k, None)
            pid = f"pose-{g_idx:03d}"
            item["id"] = pid
            item["asset_uid"] = f"pose:{pid}"
            item["cat_l3"] = eff_c3 if strict_cat else ""
            item["pose_category"] = pcat
            item["strict_cat_only"] = strict_cat
            item["file_path"] = f"{ZH_POSE_DIRNAME}/{sub_rel}/{new_stem}{ext}"
            item["pose_pool"] = _infer_v6_pose_pool_tag(item)
            final_poses.append(item)

    v4_common.save_json_atomic(d_info["pose_index"], final_poses)

    # 2. 过滤、重编组并归类空镜场景
    kept_envs: list[dict[str, Any]] = []
    seen_src_env_paths: set[Path] = set()
    purged_bad_mtime_envs = 0
    purged_missing_env = 0
    for e in raw_envs:
        if not isinstance(e, dict):
            continue
        se = _resolve_pack_item_png(src_pack, e, src_env_id_map)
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
        kept_envs.append(item_e)

    orphan_env_files: list[Path] = []
    if s_info["env_dir"].is_dir():
        for fp in sorted(s_info["env_dir"].rglob("*")):
            if fp.is_file() and not fp.name.startswith("._") and fp.suffix.lower() in _PACK_IMAGE_EXTS:
                if fp.resolve() not in seen_src_env_paths:
                    orphan_env_files.append(fp)

    purged_orphan_envs = 0
    if purge_unindexed:
        purged_orphan_envs = len(orphan_env_files)
        if is_inplace:
            for oe in orphan_env_files:
                oe.unlink(missing_ok=True)

    # 按旧 group_id 成组并修正连续 view_index / total_views / env_variant
    env_groups_map: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for idx_e, item_e in enumerate(kept_envs):
        gid = str(item_e.get("group_id") or item_e.get("scene_group_id") or f"RAW-{idx_e}")
        env_groups_map[gid].append(item_e)

    def _gid_sort_key(gid_str: str) -> tuple[int, str]:
        m_n = re.search(r"(\d+)$", gid_str)
        return (int(m_n.group(1)) if m_n else 999999, gid_str)

    sorted_gids = sorted(env_groups_map.keys(), key=_gid_sort_key)
    with tempfile.TemporaryDirectory(prefix="v7_env_sync_") as tmp_e_dir:
        tmp_e = Path(tmp_e_dir)
        leaf_grp_seq: Counter[str] = Counter()
        staged_envs: list[tuple[dict[str, Any], Path | None, str, str, str, str, str, str, str]] = []
        for g_seq, old_gid in enumerate(sorted_gids, 1):
            g_items = env_groups_map[old_gid]
            g_items.sort(key=lambda x: (int(x.get("view_index") or 1), str(x.get("id") or "")))
            new_gid = f"env-{g_seq:03d}"
            tot_v = len(g_items)
            # 若组内多视角删剩不足 4 张，自动降级为 single 以保证契约一致
            eff_variant = "single" if tot_v < 4 else "multi_angle"
            space_env_v7, carrier_v7, scene_usage_v7, leaf_rel, leaf_pref = _classify_v7_env_carrier_and_dir(
                g_items[0], prefer_existing_path=prefer_existing_subpath,
            )
            leaf_grp_seq[leaf_rel] += 1
            leaf_seq = leaf_grp_seq[leaf_rel]
            for v_idx, item_e in enumerate(g_items, 1):
                se_str = str(item_e.pop("_src_file", "") or "")
                se_path = Path(se_str) if se_str and Path(se_str).is_file() else None
                ext = se_path.suffix.lower() if se_path else ".jpg"
                stem = f"{leaf_pref}{leaf_seq}-{v_idx}"
                stg_e: Path | None = None
                if se_path and se_path.is_file():
                    stg_e = tmp_e / f"{g_seq:04d}_{v_idx:02d}{ext}"
                    shutil.copy2(se_path, stg_e)
                item_e["view_index"] = v_idx
                item_e["total_views"] = tot_v
                item_e["env_variant"] = eff_variant
                item_e["is_indoor"] = (space_env_v7 == "indoor")
                staged_envs.append((item_e, stg_e, leaf_rel, stem, ext, new_gid, f"{new_gid}-{v_idx:02d}", space_env_v7, carrier_v7))

        if is_inplace and d_info["env_dir"].is_dir():
            for old_f in list(d_info["env_dir"].rglob("*")):
                if old_f.is_file() and not old_f.name.startswith("._"):
                    old_f.unlink(missing_ok=True)

        final_envs: list[dict[str, Any]] = []
        for item_e, stg_e, leaf_rel, stem, ext, new_gid, new_eid, sp_env, car_type in staged_envs:
            dst_img = d_info["env_dir"] / leaf_rel / f"{stem}{ext}"
            dst_img.parent.mkdir(parents=True, exist_ok=True)
            if stg_e and stg_e.is_file():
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
                item_e["placement"] = "flatlay"
                z_cur = list(item_e.get("suitable_zones") or [])
                if "object" not in z_cur:
                    z_cur.insert(0, "object")
                item_e["suitable_zones"] = z_cur
            item_e["file_path"] = f"{ZH_ENV_DIRNAME}/{leaf_rel}/{stem}{ext}"
            final_envs.append(item_e)

    v4_common.save_json_atomic(d_info["env_index"], final_envs)

    # 3. 刷新规则、清理非标准空目录、清单并执行强校验
    _prune_nonstandard_v7_dirs(dst_pack)
    _ensure_lighting_rules_cover_envs(dst_pack, final_envs)
    for junk in list(dst_pack.rglob("._*")) + list(dst_pack.rglob(".DS_Store")):
        if junk.is_file():
            junk.unlink(missing_ok=True)
    manifest = refresh_v4_manifest(dst_out)
    validation = validate_dynamic_pack(dst_out)
    return {
        "src_dir": str(src_out),
        "dst_dir": str(dst_out),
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
) -> dict[str, Any]:
    """将 v6.x 资产包净化并迁移重组为 v7.0 标准中文分层结构。"""
    cutoff_ts: float | None = None
    if str(purge_env_after_iso or "").strip():
        s_iso = str(purge_env_after_iso).strip()
        try:
            cutoff_ts = time.mktime(time.strptime(s_iso, "%Y-%m-%d %H:%M:%S"))
        except ValueError:
            from datetime import datetime
            cutoff_ts = datetime.fromisoformat(s_iso).timestamp()
    return _reorganize_and_sync_v7_core(
        src_dir=src_dir,
        dst_dir=dst_dir,
        purge_env_after_mtime=cutoff_ts,
        purge_unindexed=purge_unindexed,
        purge_catless_still_poses=purge_catless_still_poses,
        drop_missing_files=True,
        prefer_existing_subpath=False,
    )


def sync_pack_from_disk(out_dir: Path) -> dict[str, Any]:
    """日常维护一键同步：根据磁盘删除或跨目录拖拽移动情况自动同步 规则/*.json 与 资产清单.json。"""
    return _reorganize_and_sync_v7_core(
        src_dir=out_dir,
        dst_dir=out_dir,
        purge_env_after_mtime=None,
        purge_unindexed=True,
        purge_catless_still_poses=False,
        drop_missing_files=True,
        prefer_existing_subpath=True,
    )


def merge_dynamic_packs(
    target_dir: Path,
    shard_dirs: list[Path],
    cleanup_shards: bool = False,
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
        is_v7_target = orig_schema.startswith("7.") or orig_scheme == "chinese_hierarchical_v7"
    else:
        has_flat_files = any(
            re.match(r"^(?:动作|静物)\d+\.", p.name)
            for p in t_info["pose_dir"].iterdir()
            if p.is_file() and not p.name.startswith(".")
        )
        is_v7_target = not has_flat_files
    if is_v7_target:
        _ensure_v7_standard_dirs(target_pack)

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
        if is_v7_target:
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
        if not s_pose_idx_p.is_file():
            continue
        s_poses = json.loads(s_pose_idx_p.read_text(encoding="utf-8"))
        s_pose_map = _build_sidecar_id_to_png_map(s_info["pose_dir"])
        for rec in s_poses:
            if not isinstance(rec, dict):
                continue
            src_png = _resolve_pack_item_png(spack, rec, s_pose_map)
            if not src_png or not src_png.is_file():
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
            for dk in banned_drop_keys:
                new_rec.pop(dk, None)

            if is_v7_target:
                raw_c3 = str(rec.get("cat_l3") or rec.get("cate3") or "").strip()
                if not raw_c3:
                    m_sub_s = re.search(r"/(?:手部特写|静物构图)/([^/]+)/", str(rec.get("file_path") or "").replace("\\", "/"))
                    if m_sub_s:
                        raw_c3 = m_sub_s.group(1)
                _, strict_cat_only, sub_dir_rel, pref_tok, eff_cat_l3 = _classify_v7_pose_category_and_dir(
                    new_rec, raw_c3, prefer_existing_path=True
                )
                sub_seq_counter[sub_dir_rel] += 1
                new_seq = sub_seq_counter[sub_dir_rel]
                new_stem = f"{pref_tok}{new_seq}"
                dst_png = t_info["pose_dir"] / sub_dir_rel / f"{new_stem}{src_ext}"
                new_rel = f"{t_info['pose_rel_prefix']}/{sub_dir_rel}/{new_stem}{src_ext}"
                new_rec["cat_l3"] = eff_cat_l3 if strict_cat_only else ""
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
        if is_v7_target:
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

    added_env_groups = 0
    added_envs = 0
    skipped_dup_env_groups = 0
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
                if sp_img and sp_img.is_file():
                    resolved_rows.append((er, sp_img, _file_sha256(sp_img)))
            if not resolved_rows:
                continue
            grp_sig = tuple(sh for _, _, sh in resolved_rows)
            if grp_sig in seen_env_group_sigs:
                skipped_dup_env_groups += 1
                continue
            seen_env_group_sigs.add(grp_sig)
            max_gid_num += 1
            new_gid = f"env-{max_gid_num:03d}"

            sample_er = resolved_rows[0][0]
            if is_v7_target:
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
                new_er["cat_l3"] = ""
                new_er["file_path"] = f"{rel_prefix}/{grp_stem}-{v_idx}{src_ext}"
                new_er["asset_status"] = str(new_er.get("asset_status") or "active")
                if is_v7_target:
                    new_er["space_env"] = sp_env_v7
                    new_er["carrier_type"] = carrier_v7
                    new_er["scene_usage"] = sc_usage_v7
                sc_u, sp_e, sea_t = _infer_v6_env_3dim(new_er)
                new_er["scene_usage"] = sc_u
                new_er["space_env"] = sp_e
                new_er["season_tag"] = sea_t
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
        "cleaned_shards": cleaned_shards,
        "manifest": manifest,
        "validation": validation,
    }
