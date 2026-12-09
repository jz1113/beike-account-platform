"""jd-seed-asset-distiller core module: schema_and_recipes"""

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

SCHEMA_VERSION = "7.3.0"
PIPELINE_VERSION = "8.0.0"
SKILL_ROOT = Path(__file__).resolve().parents[2]
SCRIPTS_DIR = Path(__file__).resolve().parents[1]
VISION_SRC = SCRIPTS_DIR / "vision_probe.swift"
STYLE_REF_PATH = SKILL_ROOT / "resources" / "pose_mannequin_style_ref.jpg"


def get_vision_probe_bin_path(vision_src: Path | None = None) -> Path:
    """返回系统临时/用户缓存目录下的 Apple Vision 探针二进制路径（绝不写入技能目录）。"""
    src = vision_src or VISION_SRC
    try:
        digest = hashlib.sha1(src.read_bytes()).hexdigest()[:8] if src.is_file() else "nosrc"
    except OSError:
        digest = "nosrc"
    arch = platform.machine() or "arm64"
    cache_dir = Path(os.environ.get("JD_DISTILLER_CACHE_DIR") or (Path.home() / ".cache" / "jd-seed-asset-distiller")).expanduser()
    try:
        cache_dir.mkdir(parents=True, exist_ok=True)
        probe_test = cache_dir / ".write_test"
        probe_test.touch(exist_ok=True)
        probe_test.unlink(missing_ok=True)
    except OSError:
        cache_dir = Path(tempfile.gettempdir()) / "jd-seed-asset-distiller"
        cache_dir.mkdir(parents=True, exist_ok=True)
    return cache_dir / f"vision_probe_{digest}_{arch}"


def _default_pack_root() -> str:
    return os.environ.get("JD_ASSET_PACK_ROOT") or "/Volumes/H/清洗完_成品资产库"


CLEANED_RAW_ARCHIVE_DIRNAME = "清洗完_原图"

IGNORED_RAW_SCAN_DIRS: tuple[str, ...] = (
    "_json",
    "__pycache__",
    "清洗完_原图",
    "清洗完",
    "已经清洗",
    "清洗完_成品资产库",
    "已完成",
    "已经完成",
    "已跑完",
)


def is_ignored_raw_scan_dirname(name: str) -> bool:
    """判定原始语料扫描阶段是否应忽略的目录名（支持隐藏目录、归档固定名及 *_已完成 / *_已清洗 后缀）。"""
    s = str(name or "").strip()
    return (not s) or s.startswith(".") or (s in IGNORED_RAW_SCAN_DIRS) or s.endswith(("_已完成", "_已清洗"))


SCHEMA_VERSION_V4 = "7.3.0"

MINIMAL_NAMING_SCHEME = "chinese_minimal_v73"

V73_POSE_HUMAN_DIR = "人物"
V73_POSE_STILL_DIR = "静物"

VALID_STYLE_VIBES: tuple[str, ...] = (
    "outdoor_gorpcore",
    "urban_cleanfit",
    "sport_energetic",
    "cozy_home",
    "desk_minimal",
    "fresh_daily",
)

VALID_CAMERA_HEIGHT_MODES: tuple[str, ...] = (
    "ground_low",
    "knee_crouch",
    "chest_eye",
    "desk_45",
    "top_flatlay",
)

VALID_THIRDS_ANCHORS: tuple[str, ...] = (
    "left_third",
    "center",
    "right_third",
    "lower_center",
)

VALID_PROP_TAGS: tuple[str, ...] = (
    "none",
    "cap_or_hat",
    "sunglasses_perched",
    "sunglasses_worn",
    "clear_glasses",
    "face_mask",
    "backpack_strap",
    "canvas_tote",
    "crossbody_or_waist_bag",
    "sport_duffel",
    "coffee_cup",
    "water_bottle_or_gear",
    "rail_or_rock_touch",
)

WEARABLE_ACCESSORY_TAGS: tuple[str, ...] = (
    "cap_or_hat",
    "sunglasses_perched",
    "sunglasses_worn",
    "clear_glasses",
    "face_mask",
    "backpack_strap",
    "canvas_tote",
    "crossbody_or_waist_bag",
    "sport_duffel",
)

TRANSIENT_PROP_TAGS: tuple[str, ...] = (
    "coffee_cup",
    "water_bottle_or_gear",
    "rail_or_rock_touch",
)

PROP_TAG_ALIAS: dict[str, str] = {
    "none": "none",
    "hat": "cap_or_hat",
    "cap": "cap_or_hat",
    "baseball_cap": "cap_or_hat",
    "bucket_hat": "cap_or_hat",
    "beanie": "cap_or_hat",
    "cap_or_hat": "cap_or_hat",
    "sunglasses_perched": "sunglasses_perched",
    "perched_sunglasses": "sunglasses_perched",
    "sunglasses": "sunglasses_worn",
    "shades": "sunglasses_worn",
    "sunglasses_worn": "sunglasses_worn",
    "glasses": "clear_glasses",
    "eyeglasses": "clear_glasses",
    "optical_glasses": "clear_glasses",
    "clear_glasses": "clear_glasses",
    "mask": "face_mask",
    "surgical_mask": "face_mask",
    "face_mask": "face_mask",
    "backpack": "backpack_strap",
    "backpack_strap": "backpack_strap",
    "bag": "backpack_strap",
    "tote": "canvas_tote",
    "tote_bag": "canvas_tote",
    "canvas_tote": "canvas_tote",
    "crossbody": "crossbody_or_waist_bag",
    "crossbody_bag": "crossbody_or_waist_bag",
    "waist_bag": "crossbody_or_waist_bag",
    "sling_bag": "crossbody_or_waist_bag",
    "crossbody_or_waist_bag": "crossbody_or_waist_bag",
    "duffel": "sport_duffel",
    "duffel_bag": "sport_duffel",
    "gym_bag": "sport_duffel",
    "sport_bag": "sport_duffel",
    "sport_duffel": "sport_duffel",
    "coffee": "coffee_cup",
    "cup": "coffee_cup",
    "coffee_cup": "coffee_cup",
    "drink": "coffee_cup",
    "bottle": "water_bottle_or_gear",
    "water_bottle": "water_bottle_or_gear",
    "headphones": "water_bottle_or_gear",
    "earphones": "water_bottle_or_gear",
    "racket": "water_bottle_or_gear",
    "trekking_pole": "water_bottle_or_gear",
    "gear": "water_bottle_or_gear",
    "water_bottle_or_gear": "water_bottle_or_gear",
    "rail": "rail_or_rock_touch",
    "rock": "rail_or_rock_touch",
    "rail_or_rock_touch": "rail_or_rock_touch",
}

DEFAULT_PROP_DESC_CN: dict[str, str] = {
    "cap_or_hat": "头戴素色无标休闲棒球帽（帽檐微抬清晰露出眉眼）",
    "sunglasses_perched": "无标墨镜自然轻挂领口或架于发顶（不遮挡眉眼）",
    "sunglasses_worn": "面部自然佩戴极简无标深色太阳镜",
    "clear_glasses": "佩戴极简细框日常平光眼镜",
    "face_mask": "佩戴干净素色立体日常口罩",
    "backpack_strap": "单肩轻搭素色户外双肩包肩带（压住外肩线不遮胸前主区）",
    "canvas_tote": "单肩背挎极简素色水洗帆布托特包（垂于身侧不挡主品）",
    "crossbody_or_waist_bag": "身侧自然背挎极简无标轻量运动小包（置于腰侧不挡前胸）",
    "sport_duffel": "单手自然拎提素色轻量运动健身包",
    "coffee_cup": "单手自然轻拿无标极简外带热饮纸杯",
    "water_bottle_or_gear": "随手携拿无标运动随行水壶或轻量挂脖耳机",
    "rail_or_rock_touch": "手肘或掌心自然轻搭护栏或岩石边缘",
}


PACK_DIR_NAME = "03_system_assets_pack"


SYMLINK_NAME = "system_assets_pack"


MERGED_SOURCES_DIR_NAME = "01_merged_sources"


DEFERRED_VLM_MANIFEST_NAME = "deferred_vlm_manifest.json"


# v7.1 纯中文分层极简结构常量（场景按室内/室外×4承载空间，动作按通用素体+专品手部/静物/地面+通用形态桶隔离，全部 JSON 索引集中收纳进 规则/）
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


ZH_CATEGORY_RECIPES_FILE = "类目镜头配方.json"


UNIVERSAL_SHAPE_BUCKET_DIR = "_通用形态桶"


V7_ENV_LEAVES: tuple[tuple[str, str], ...] = (
    ("人物空间/室内", "室景"),
    ("人物空间/室外", "外景"),
    ("桌面台面/室内", "室桌"),
    ("桌面台面/室外", "外桌"),
    ("手持近景/室内", "室近"),
    ("手持近景/室外", "外近"),
    ("地面落地/室内", "室地"),
    ("地面落地/室外", "外地"),
)


V7_ENV_LEAF_PREFIX_MAP: dict[str, str] = dict(V7_ENV_LEAVES)


V7_POSE_SHARED_DIRS: dict[str, tuple[str, str]] = {
    "human_full": ("人物全身", "全身"),
    "human_seated": ("人物坐姿", "坐姿"),
    "human_upper": ("人物上半身", "上半身"),
    "footwear_legs": ("人物下半身", "下半身"),
    "detail_closeup": ("细节展示", "细节"),
}


V7_POSE_CAT_DIRS: dict[str, tuple[str, str]] = {
    "handheld_closeup": ("手部特写", "手部"),
    "still_layout": ("静物平铺", "静物"),
    "floor_layout": ("地面构图", "地面"),
}


FLOOR_ONLY_OBJECT_KEYWORDS: tuple[str, ...] = (
    "扫地机", "扫地机器人", "洗地机", "吸尘器", "除螨仪", "擦窗机器人",
    "冰箱", "洗衣机", "干衣机", "洗烘", "空调", "冰柜", "冷柜", "酒柜", "消毒柜", "洗碗机",
    "油烟机", "燃气灶", "热水器", "空气净化器", "加湿器", "除湿机", "取暖器", "电风扇", "落地扇", "饮水机",
    "沙发", "茶几", "餐桌", "书桌", "办公桌", "电脑桌", "床垫", "床架", "衣柜", "鞋柜", "电视柜", "斗柜", "书架",
    "椅子", "电竞椅", "办公椅", "餐椅", "懒人沙发", "架类", "家具", "地毯",
    "行李箱", "拉杆箱", "登机箱",
    "猫爬架", "猫砂盆", "狗窝", "宠物窝", "航空箱",
    "电动车", "摩托车", "自行车", "平衡车", "滑板车", "婴儿车", "推车", "安全座椅",
    "帐篷", "天幕", "折叠椅", "露营车", "越野车", "折叠床", "充气床", "跑步机", "动感单车", "划船机", "椭圆机",
)


FLOOR_SURFACE_SCENE_KEYWORDS: tuple[str, ...] = (
    "地面落地", "木地板", "实木地板", "柔光砖", "瓷砖地面", "地砖", "地毯", "玄关地面",
    "踢脚线", "台阶摆拍", "水泥地", "地面平拍", "落地窗边地面", "客厅地板", "路沿", "草坪落地",
    "floor_stand", "floor_surface",
)


TABLETOP_SURFACE_GUARD_KEYWORDS: tuple[str, ...] = (
    "桌面", "台面", "书桌", "餐桌", "办公桌", "梳妆台", "茶几", "木桌", "石桌", "岛台", "tabletop",
)


def _infer_v7_sub_surface(obj: dict[str, Any], space_env: str, carrier: str) -> str:
    """推导桌面台面的细分表面类型 sub_surface，非桌面台面返回空字符串。"""
    if carrier != "tabletop":
        return ""
    explicit = str(obj.get("sub_surface") or "").strip().lower()
    valid_subs = {"desk_office", "kitchen_dining", "vanity_bath", "tea_living", "bed_fabric", "outdoor_table"}
    if explicit in valid_subs:
        return explicit
    txt = f"{obj.get('title') or ''} {obj.get('env_prompt_cn') or ''} {obj.get('cat_l3') or ''} {' '.join(str(t) for t in (obj.get('scene_tags') or []))}".lower()
    if space_env == "outdoor" or any(k in txt for k in ("外摆", "蛋卷桌", "石桌", "野餐", "露营桌", "营地桌", "outdoor_table")):
        return "outdoor_table"
    if any(k in txt for k in ("书桌", "办公桌", "电脑桌", "键盘", "鼠标", "显示器", "笔记本", "平板", "手机", "图书", "文具", "潮玩", "积木", "desk")):
        return "desk_office"
    if any(k in txt for k in ("餐桌", "厨房", "岛台", "灶台", "厨具", "餐具", "砧板", "菜板", "生鲜", "粮油", "调料", "零食", "酒", "饮品", "水果", "kitchen", "dining")):
        return "kitchen_dining"
    if any(k in txt for k in ("梳妆台", "洗漱台", "浴室柜", "镜台", "大理石台", "护肤", "美妆", "口红", "面霜", "香水", "首饰", "珠宝", "腕表", "眼镜", "vanity")):
        return "vanity_bath"
    if any(k in txt for k in ("床单", "床面", "被褥", "布艺", "沙发面", "毛绒", "枕头", "bed_fabric", "sofa")):
        return "bed_fabric"
    return "tea_living"


def build_default_category_shot_recipes() -> dict[str, Any]:
    """构建覆盖京东 58 个一级类目与核心二三级子类的 v7.1 类目镜头配方路由表。"""
    return {
        "schema_version": "7.2.0",
        "version_note": "v7.1 场景8池 × 动作7池（含通用形态桶）× 桌面子台面防串场全类目配方矩阵",
        "recipes": {
            "WEAR_MAIN": {
                "name": "穿搭主出镜型",
                "shots": ["人物全身/坐姿 × 2", "人物半身 × 1", "上手摸面料/平铺细节 × 1"],
                "allowed_carriers": ["human_space", "handheld_bg", "tabletop"],
                "preferred_pose_dirs": ["人物全身", "人物坐姿", "人物半身", "手部特写"],
            },
            "FOOTWEAR_HYBRID": {
                "name": "鞋靴上脚+地面混合型",
                "shots": ["下肢鞋履/全身穿搭 × 2", "纯地面落地单鞋摆拍 × 1~2", "手部托举鞋身看材质 × 0~1"],
                "allowed_carriers": ["human_space", "floor_surface", "handheld_bg"],
                "preferred_pose_dirs": ["下肢鞋履", "人物全身", "地面构图", "手部特写"],
            },
            "HAND_DESK_DUAL": {
                "name": "上手+桌面双核型",
                "shots": ["人物上手/局部佩戴(手持近景) × 2", "纯桌面静物摆拍(适配子台面) × 2"],
                "allowed_carriers": ["handheld_bg", "tabletop", "human_space"],
                "preferred_pose_dirs": ["手部特写", "静物构图", "人物半身"],
            },
            "TABLETOP_MAIN": {
                "name": "纯桌面主导+轻上手型",
                "shots": ["纯桌面静物多角度摆拍 × 3", "人物上手拿取/倒取/开箱 × 1"],
                "allowed_carriers": ["tabletop", "handheld_bg"],
                "preferred_pose_dirs": ["静物构图", "手部特写"],
            },
            "FLOOR_SPACE_MAIN": {
                "name": "纯地面空间落地型",
                "shots": ["纯地面落地多视角空间展示 × 3~4（严禁上桌）"],
                "allowed_carriers": ["floor_surface"],
                "preferred_pose_dirs": ["地面构图"],
            },
        },
        "tabletop_sub_surfaces": {
            "desk_office": {"name": "书桌/办公桌面", "fit_cats": ["手机通讯", "数码", "电脑、办公", "图书", "文教文化用品", "玩具乐器", "二手商品"]},
            "kitchen_dining": {"name": "餐桌/厨房岛台", "fit_cats": ["生鲜", "粮油调味", "厨具", "休闲食品", "水饮冲调", "酒类", "食品饮料", "外卖美食"]},
            "vanity_bath": {"name": "梳妆台/洗漱大理石台", "fit_cats": ["美妆护肤", "个人护理", "珠宝首饰", "钟表眼镜", "奢侈品"]},
            "tea_living": {"name": "客厅茶几/边几台面", "fit_cats": ["母婴", "传统滋补", "营养保健", "医药", "水饮冲调", "厨具", "生活日用"]},
            "bed_fabric": {"name": "床面/沙发软装布面", "fit_cats": ["床上用品", "居家布艺", "玩具乐器", "服饰内衣"]},
            "outdoor_table": {"name": "户外露营桌/外摆木石桌", "fit_cats": ["运动户外", "水饮冲调", "休闲食品", "数码"]},
        },
        "shape_archetypes": {
            "screen_slab_grip": {"pool": "手部特写", "desc": "单手/双手握持带屏直板或平板设备"},
            "cylinder_grip": {"pool": "手部特写", "desc": "单手虎口自然握持水杯/瓶罐/喷雾圆柱体"},
            "jar_box_palm": {"pool": "手部特写", "desc": "掌心轻托面霜罐/小盒/包装袋展示正面标签"},
            "pinch_fine": {"pool": "手部特写", "desc": "双指轻捏口红/TWS耳机仓/精密小件微距"},
            "wrist_finger_wear": {"pool": "手部特写", "desc": "手腕/手指佩戴手表/手链/戒指特写"},
            "desk_tech_angle": {"pool": "静物构图", "desc": "书桌斜俯视 35~45 度 3C/桌面硬件与配件组合"},
            "bottle_jar_hero": {"pool": "静物构图", "desc": "台面正前或侧 45 度瓶罐立放+光影陪衬"},
            "box_with_props": {"pool": "静物构图", "desc": "礼盒/罐装商品+旁侧去标陪衬盒斜置构图"},
            "flatlay_overhead": {"pool": "静物构图", "desc": "90度垂直俯拍桌面/床面平铺组合"},
            "dish_food_bowl": {"pool": "静物构图", "desc": "餐厨碗盘容器盛装食物与食材俯斜拍"},
            "pair_shoes_floor": {"pool": "地面构图", "desc": "双鞋前后错落低机位落地摆拍"},
            "upright_luggage_appliance": {"pool": "地面构图", "desc": "立式行李箱/立式家电墙角地板空间摆拍"},
            "low_floor_device": {"pool": "地面构图", "desc": "矮体贴地扫地机/盆器/宠物窝地板摆拍"},
            "large_furniture_camp": {"pool": "地面构图", "desc": "大型家具/露营帐篷椅实景空间整体构图"},
        },
        "l1_category_map": {
            "运动户外": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": "outdoor_table"},
            "服饰内衣": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": "bed_fabric"},
            "鞋靴": {"recipe": "FOOTWEAR_HYBRID", "default_carrier": "human_space", "sub_surface": ""},
            "珠宝首饰": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": "vanity_bath"},
            "美妆护肤": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "vanity_bath"},
            "个人护理": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "vanity_bath"},
            "钟表眼镜": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": "vanity_bath"},
            "奢侈品": {"recipe": "HAND_DESK_DUAL", "default_carrier": "human_space", "sub_surface": "vanity_bath"},
            "箱包皮具": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": "tea_living"},
            "手机通讯": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": "desk_office"},
            "数码": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "电脑、办公": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "二手商品": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": "desk_office"},
            "图书": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "文教文化用品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "玩具乐器": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "艺术品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "邮币": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "文娱": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "民俗/非遗": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "母婴": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "生鲜": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "粮油调味": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "厨具": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "休闲食品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "水饮冲调": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "酒类": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "食品饮料": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "外卖美食": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "营养保健": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "传统滋补": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "医药": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "医疗保健": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "院端医疗器械": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "家庭清洁/纸品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "生活日用": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "收纳用品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "居家布艺": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "bed_fabric"},
            "床上用品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "bed_fabric"},
            "家居饰品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "厨房卫浴": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
            "家用电器": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "商用电器": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "家具": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "灯饰照明": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "家装建材": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "五金/工具": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "工业品": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "元器件": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "desk_office"},
            "宠物生活": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "宠物健康": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "农资园艺": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "摩托车/电动车": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "汽车用品": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": ""},
            "汽车": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface", "sub_surface": ""},
            "本地生活/旅游出行": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": ""},
            "到家服务": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": ""},
            "健康服务": {"recipe": "WEAR_MAIN", "default_carrier": "human_space", "sub_surface": ""},
        },
        "l2_l3_overrides": {
            "运动鞋": {"recipe": "FOOTWEAR_HYBRID", "default_carrier": "human_space"},
            "户外鞋靴": {"recipe": "FOOTWEAR_HYBRID", "default_carrier": "human_space"},
            "童鞋": {"recipe": "FOOTWEAR_HYBRID", "default_carrier": "human_space"},
            "童装": {"recipe": "WEAR_MAIN", "default_carrier": "human_space"},
            "户外照明": {"recipe": "HAND_DESK_DUAL", "default_carrier": "handheld_bg", "sub_surface": "outdoor_table"},
            "保温杯": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "outdoor_table"},
            "帐篷/垫子": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface"},
            "露营桌椅": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface"},
            "拉杆箱": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface"},
            "行李箱": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface"},
            "扫地机器人": {"recipe": "FLOOR_SPACE_MAIN", "default_carrier": "floor_surface"},
            "厨具/水具": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "tea_living"},
            "家用电器/个护健康": {"recipe": "HAND_DESK_DUAL", "default_carrier": "tabletop", "sub_surface": "vanity_bath"},
            "家用电器/厨房小电": {"recipe": "TABLETOP_MAIN", "default_carrier": "tabletop", "sub_surface": "kitchen_dining"},
        },
    }


def _ensure_v7_standard_dirs(pack_dir: Path, *, legacy_8x7: bool = False) -> None:
    """确保标准中文目录结构存在（分层模式按需懒建子目录不留空桶；v7.3 极简模式创建 动作/{人物,静物}/）。"""
    env_root = pack_dir / ZH_ENV_DIRNAME
    env_root.mkdir(parents=True, exist_ok=True)
    pose_root = pack_dir / ZH_POSE_DIRNAME
    pose_root.mkdir(parents=True, exist_ok=True)
    if not legacy_8x7:
        (pose_root / V73_POSE_HUMAN_DIR).mkdir(parents=True, exist_ok=True)
        (pose_root / V73_POSE_STILL_DIR).mkdir(parents=True, exist_ok=True)
    (pack_dir / ZH_COLOR_DIRNAME).mkdir(parents=True, exist_ok=True)
    (pack_dir / ZH_CARDS_DIRNAME).mkdir(parents=True, exist_ok=True)


def _prune_nonstandard_v7_dirs(pack_dir: Path, *, hierarchical: bool | None = None) -> None:
    """清理动作/与场景/下无真实图片的空目录及生图阶段临时隐藏目录。"""
    def _has_real_img(folder: Path) -> bool:
        for p in folder.rglob("*"):
            if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in _PACK_IMAGE_EXTS:
                return True
        return False

    pose_root = pack_dir / ZH_POSE_DIRNAME
    env_root = pack_dir / ZH_ENV_DIRNAME
    hier_dirs = (
        {dname for dname, _ in V7_POSE_SHARED_DIRS.values()}
        | {dname for dname, _ in V7_POSE_CAT_DIRS.values()}
        | {"人物半身", "下肢鞋履", "静物构图"}
    )
    if hierarchical is None:
        hierarchical = (
            (pose_root.is_dir() and any((pose_root / d).is_dir() for d in hier_dirs))
            or (env_root.is_dir() and any((env_root / d).is_dir() for d in ("人物空间", "桌面台面", "手持近景", "地面落地", "室内", "室外")))
        )

    if pose_root.is_dir():
        if hierarchical:
            for sub in sorted(pose_root.rglob("*"), reverse=True):
                if sub.is_dir() and (sub.name.startswith(".stage_") or (not sub.name.startswith(".") and not _has_real_img(sub))):
                    shutil.rmtree(sub, ignore_errors=True)
        else:
            allowed_pose_top = {V73_POSE_HUMAN_DIR, V73_POSE_STILL_DIR}
            for child in list(pose_root.iterdir()):
                if child.is_dir() and (child.name.startswith(".stage_") or (not child.name.startswith(".") and child.name not in allowed_pose_top)):
                    if not _has_real_img(child):
                        shutil.rmtree(child, ignore_errors=True)

    if env_root.is_dir():
        for sub in sorted(env_root.rglob("*"), reverse=True):
            if sub.is_dir() and (sub.name.startswith(".stage_") or (not sub.name.startswith(".") and not _has_real_img(sub))):
                shutil.rmtree(sub, ignore_errors=True)


def v73_pose_bucket_and_prefix(pose_category: str, product_mode: str = "") -> tuple[str, str]:
    """将 7 类 pose_category 映射为 v7.3 极简双桶目录与文件名前缀：('人物','人物') 或 ('静物','静物')。"""
    pcat = str(pose_category or "").strip().lower()
    pm = str(product_mode or "").strip().lower()
    if pcat in ("handheld_closeup", "still_layout", "floor_layout") or (not pcat and pm == "object"):
        return V73_POSE_STILL_DIR, V73_POSE_STILL_DIR
    return V73_POSE_HUMAN_DIR, V73_POSE_HUMAN_DIR


def strip_leading_num_prefix(name: str) -> str:
    """剥离类似 01_鞋靴 的数字编号前缀，保留纯数字帖子 ID 不被剥空。"""
    raw = str(name or "").strip()
    if not raw or raw.isdigit():
        return raw
    cleaned = re.sub(r"^\d+[_-]+", "", raw).strip()
    return cleaned or raw


def load_parsed_json_category_lookup(input_dir: Path) -> dict[str, dict[str, str]]:
    """
    自动解析采集目录下的 _json/*_parsed.json，建立 (外层类目目录/folder_id) -> cate2/cate3 精确映射。
    输入目录完全只读。
    """
    root = input_dir.expanduser().resolve()
    json_dirs: list[Path] = []
    for cand in (root / "_json", root.parent / "_json"):
        if cand.is_dir() and cand not in json_dirs:
            json_dirs.append(cand)
    clean_to_disk_dirs: dict[str, list[str]] = {}
    if root.is_dir():
        for d in sorted(root.iterdir()):
            if not d.is_dir() or is_ignored_raw_scan_dirname(d.name):
                continue
            clean_to_disk_dirs.setdefault(strip_leading_num_prefix(d.name), []).append(d.name)
    lookup: dict[str, dict[str, str]] = {}
    for jdir in json_dirs:
        for jp in sorted(jdir.glob("*_parsed.json")):
            if jp.name.startswith("._"):
                continue
            try:
                data = json.loads(jp.read_text(encoding="utf-8"))
            except Exception:
                continue
            if not isinstance(data, dict):
                continue
            cat_dir = str(data.get("category") or jp.stem.replace("_parsed", "")).strip()
            clean_cat_dir = strip_leading_num_prefix(cat_dir) if cat_dir else ""
            matched_disk_dirs = clean_to_disk_dirs.get(clean_cat_dir, []) if clean_cat_dir else []
            items = data.get("items") or []
            if not isinstance(items, list):
                continue
            for it in items:
                if not isinstance(it, dict):
                    continue
                fid = str(it.get("folder_id") or "").strip()
                if not fid:
                    continue
                c3 = str(it.get("cate3") or "").strip()
                c2 = str(it.get("cate2") or "").strip()
                rec = {
                    "cate3": c3 or c2 or clean_cat_dir,
                    "cate2": c2,
                    "category": cat_dir,
                    "sku": str(it.get("sku") or "").strip(),
                }
                if cat_dir:
                    lookup[f"{cat_dir}/{fid}"] = rec
                    if clean_cat_dir and clean_cat_dir != cat_dir:
                        lookup.setdefault(f"{clean_cat_dir}/{fid}", rec)
                    for disk_dir in matched_disk_dirs:
                        lookup.setdefault(f"{disk_dir}/{fid}", rec)
                        if root.name == disk_dir:
                            lookup.setdefault(fid, rec)
                    if root.name == cat_dir:
                        lookup[fid] = rec
                    lookup.setdefault(fid, rec)
                else:
                    lookup[fid] = rec
    return lookup


def infer_style_vibe(
    obj: dict[str, Any],
    *,
    is_indoor: bool | None = None,
    carrier_type: str = "",
    space_type: str = "",
    cat_l3: str = "",
) -> str:
    """推导 6 类种草审美风格枚举，确保风格标签干净闭环。"""
    explicit = str(obj.get("style_vibe") or "").strip().lower()
    if explicit in VALID_STYLE_VIBES:
        return explicit
    ind = bool(obj.get("is_indoor")) if is_indoor is None else bool(is_indoor)
    car = str(carrier_type or obj.get("carrier_type") or "").strip().lower()
    st = str(space_type or obj.get("space_type") or "").strip().lower()
    c3 = str(cat_l3 or obj.get("cat_l3") or obj.get("cate3") or "").strip()
    txt = f"{c3} {obj.get('title') or ''} {obj.get('action_prompt_cn') or ''} {obj.get('env_prompt_cn') or ''} {' '.join(str(t) for t in (obj.get('scene_tags') or []))}".lower()
    if car == "tabletop" or st == "indoor_commercial" and any(k in txt for k in ("桌", "台面", "键盘", "数码", "文具", "杯", "护肤", "美妆", "表")):
        return "desk_minimal"
    if any(k in txt for k in ("跑道", "操场", "球场", "球馆", "羽毛球", "网球", "篮球", "健身", "瑜伽", "跑步", "训练", "gym", "track", "court", "sport")):
        return "sport_energetic"
    if any(k in txt for k in ("冲锋衣", "山", "林", "徒步", "露营", "营地", "帐篷", "登山", "越野", "溯溪", "岩", "forest", "camp", "trail", "park")):
        return "outdoor_gorpcore"
    if ind or st in ("indoor_home", "indoor_venue") or any(k in txt for k in ("室内", "客厅", "居家", "卧室", "木地板", "窗光", "沙发", "地毯", "home")):
        return "desk_minimal" if car == "tabletop" else "cozy_home"
    if st == "outdoor_street" or any(k in txt for k in ("街", "骑楼", "台阶", "咖啡", "通勤", "板鞋", "休闲", "city", "street")):
        return "urban_cleanfit"
    return "fresh_daily"


def infer_camera_height_mode(
    obj: dict[str, Any],
    *,
    shot_scale: str = "",
    camera_pitch: str = "",
    placement: str = "",
    carrier_type: str = "",
) -> str:
    """推导 5 类机位离地高度与透视模式，用于场景与动作透视强对齐。"""
    explicit = str(obj.get("camera_height_mode") or "").strip().lower()
    if explicit in VALID_CAMERA_HEIGHT_MODES:
        return explicit
    sc = str(shot_scale or obj.get("shot_scale") or "").strip().upper()
    cp = str(camera_pitch or obj.get("camera_pitch") or "").strip().lower()
    pl = str(placement or obj.get("placement") or "").strip().lower()
    car = str(carrier_type or obj.get("carrier_type") or "").strip().lower()
    txt = f"{obj.get('title') or ''} {obj.get('action_prompt_cn') or ''} {obj.get('env_prompt_cn') or ''}"
    if pl == "floor_stand" or car == "floor_surface" or sc == "LOW_ANGLE_SHOE" or any(k in txt for k in ("贴地", "低机位", "落地", "鞋履特写")):
        return "ground_low"
    if pl == "flatlay" or car == "tabletop":
        if cp == "high_angle_down" and any(k in txt for k in ("俯拍", "正上方", "平铺", "90")):
            return "top_flatlay"
        return "desk_45"
    if sc in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_MACRO") and cp == "high_angle_down":
        return "top_flatlay" if "俯拍" in txt else "desk_45"
    if sc == "SEATED_FULL" or pl == "wear_seat" or any(k in txt for k in ("蹲", "坐", "仰拍")):
        return "knee_crouch"
    return "chest_eye"


def infer_contact_physics_cn(
    obj: dict[str, Any],
    *,
    product_mode: str = "",
    pose_category: str = "",
    placement: str = "",
    shot_scale: str = "",
    requires_seating: bool = False,
) -> str:
    """推导物理接触面重力压痕与接触遮挡阴影约束（去飘浮悬浮感）。"""
    explicit = _strip_v5_copy_noise(str(obj.get("contact_physics_cn") or "").strip())
    if explicit and "视角" not in explicit and "实拍" not in explicit:
        return explicit
    pm = str(product_mode or obj.get("product_mode") or "wearable").strip().lower()
    pcat = str(pose_category or obj.get("pose_category") or "").strip().lower()
    pl = str(placement or obj.get("placement") or "").strip().lower()
    sc = str(shot_scale or obj.get("shot_scale") or "").strip().upper()
    req_seat = bool(requires_seating or obj.get("requires_seating") or pl == "wear_seat" or sc == "SEATED_FULL")
    if pcat == "handheld_closeup" or sc in ("OBJ_HAND", "HAND_DETAIL"):
        return "手掌指腹自然贴合主品受力面并产生轻微挤压弧度，指缝与掌心交界处留有真实闭合接触暗影，绝不悬空虚抓。"
    if pcat == "floor_layout" or pl == "floor_stand":
        return "主品底部轮廓稳稳吃重压贴地面纹理，底缘紧贴地表形成 2~3mm 深色接触闭合投影，绝不浮空错位。"
    if pm == "object" or pcat == "still_layout" or pl == "flatlay":
        return "主品底座与支撑台面完全物理贴合，接触底边带有清晰柔和的桌面接触遮挡阴影，重力落点稳定。"
    if req_seat:
        return "臀腿落坐面贴合支撑物并形成真实横向布料受压堆褶，双脚鞋底着地踩实并带贴地接触阴影。"
    if sc == "MACRO_DETAIL" or pcat == "detail_closeup":
        return "近距局部面料织纹、门襟拉链咬合与手部轻触受压折痕清晰自然，针距与包边接缝贴合实物物理张力。"
    if sc in ("CHEST_HALF", "HEAD_CLOSEUP"):
        return "衣领肩线自然承托贴合锁骨肩部起伏，袖口手腕与躯干交叠处保留真实近距接触阴影。"
    return "鞋底前掌与后跟踩实地面并呈自然微受力状态，脚底与路面交界处留有清晰紧凑的贴地接触暗影，绝不悬空。"


def infer_scale_anchor_cn(
    obj: dict[str, Any],
    *,
    product_mode: str = "",
    pose_category: str = "",
    cat_l3: str = "",
    shot_scale: str = "",
    shape_archetype: str = "",
) -> str:
    """推导商品相对人体或支撑台面的真实尺寸比例尺硬锁。"""
    explicit = _strip_v5_copy_noise(str(obj.get("scale_anchor_cn") or "").strip())
    if explicit and "视角" not in explicit and "实拍" not in explicit:
        return explicit
    pm = str(product_mode or obj.get("product_mode") or "wearable").strip().lower()
    pcat = str(pose_category or obj.get("pose_category") or "").strip().lower()
    c3 = str(cat_l3 or obj.get("cat_l3") or obj.get("cate3") or "").strip()
    sc = str(shot_scale or obj.get("shot_scale") or "").strip().upper()
    sa = str(shape_archetype or obj.get("shape_archetype") or "").strip().lower()
    if pcat == "handheld_closeup" or sc in ("OBJ_HAND", "HAND_DETAIL"):
        return "以成年人单手掌宽与手指指节为比例尺，严格按商品真实掌中握持尺寸等比还原，禁止放大或缩小变形。"
    if pcat == "floor_layout":
        return "以地面地砖/地板拼接单元及旁侧建筑高度为参照，按大件落地装备真实人体身高比例陈列。"
    if pm == "object" or pcat == "still_layout":
        if sa in ("cylinder_grip", "bottle") or any(k in c3 for k in ("杯", "壶", "瓶", "罐")):
            return "参照日常成人单手握持杯壶直径与桌面木纹宽度，保持紧凑手持尺度，禁止画成超大桶状。"
        return "以支撑台面边缘厚度与日常桌面小件尺寸为比例尺，精确保持商品长宽高真实比例。"
    if sc == "MACRO_DETAIL" or pcat == "detail_closeup":
        return "以衣领门襟、口袋盖片与成人手掌指节宽窄为微距比例尺，精确还原缝线密度与金属拉链辅料真实尺寸。"
    if sc == "LOW_ANGLE_SHOE" or str(obj.get("body_zone") or "").lower() == "footwear":
        return "以成人脚踝粗细及地面砖块尺寸为参照，保持真实合脚鞋楦长度与鞋底厚度比例。"
    return "以正常东亚成年人头身比例、肩宽与臂长为真实尺度锚点，服装衣长袖长及配饰大小严格贴合身形。"


def infer_candid_micro_expr_cn(
    obj: dict[str, Any],
    *,
    gaze_mode: str = "",
    expression_vibe: str = "",
    shot_scale: str = "",
    has_back_pose: bool = False,
    seed_key: str = "",
) -> str:
    """推导鲜活抓拍微表情（去商业假笑与死板单句模板）。"""
    explicit = _strip_v5_copy_noise(str(obj.get("candid_micro_expr_cn") or "").strip())
    if explicit and "视角" not in explicit and "实拍" not in explicit:
        return explicit
    if has_back_pose or bool(obj.get("has_back_pose")):
        return "背身抓拍耳际与颈侧线条松弛，几缕碎发随风轻贴后领，呈不经意迈步回望前的自然停顿。"
    sc = str(shot_scale or obj.get("shot_scale") or "").strip().upper()
    gm = str(gaze_mode or obj.get("gaze_mode") or "candid_away").strip().lower()
    ev = str(expression_vibe or obj.get("expression_vibe") or "breezy_calm").strip().lower()
    h = int(hashlib.md5((seed_key or str(obj.get("id") or "") or sc).encode("utf-8")).hexdigest()[:8], 16)
    if sc in ("OBJ_HAND", "HAND_DETAIL", "MACRO_DETAIL") or str(obj.get("product_mode") or "").lower() == "object":
        return "局部特写聚焦自然动作瞬间，无面部摆拍介入。"
    if gm == "focus_detail" or ev == "focused_down":
        cands = (
            "垂眸专注看向手上动作落点，双唇自然轻抿呈思考抓拍态，眉眼松弛不紧绷",
            "微低头看向前方步态或衣领细节，嘴角放松微张似交谈间隙，极具生活抓拍感",
        )
        return cands[h % len(cands)]
    if gm == "natural_glance":
        cands = (
            "像朋友聊天叫住时随性抬眼看向镜头，嘴角微扬带浅淡笑意、眼神清亮不僵硬",
            "回眸顺势轻瞥镜头一眼，唇角保留自然松弛微弧，耳侧碎发微乱不刻意摆正",
        )
        return cands[h % len(cands)]
    cands = (
        "迎着自然微风半侧脸望向远处景物，眉眼舒展微眯、双唇自然微启有呼吸感",
        "抓拍行走停顿间隙的侧颜神态，眼神落在画面外街景，嘴角柔和松弛不摆拍",
        "微偏头顺手理整发丝或衣襟，唇角带极轻快的生活笑意，神情自在松弛",
    )
    return cands[h % len(cands)]


def _clean_prop_cn_text(raw: Any) -> str:
    s = _strip_v5_copy_noise(str(raw or "").strip())
    s = re.sub(r"[A-Za-z0-9_]+", "", s)
    for bad_w in ("素体", "线稿", "人台", "包围盒", "规则", "无首", "戏水", "冷峻", "实拍", "视角"):
        s = s.replace(bad_w, "")
    return re.sub(r"\s+", " ", s).strip("，,、；; ")


def _infer_prop_tags_from_cn_text(txt: str) -> list[str]:
    out: list[str] = []
    if not txt:
        return out
    if any(k in txt for k in ("棒球帽", "鸭舌帽", "渔夫帽", "冷帽", "针织帽", "遮阳帽", "毛线帽", "草帽", "贝雷帽", "空顶帽")):
        out.append("cap_or_hat")
    if "口罩" in txt:
        out.append("face_mask")
    if any(k in txt for k in ("墨镜", "太阳镜", "蛤蟆镜")):
        if any(k in txt for k in ("头顶", "发顶", "领口", "衣领", "挂", "架于", "架在", "轻拿", "别在")):
            out.append("sunglasses_perched")
        else:
            out.append("sunglasses_worn")
    no_sun_txt = re.sub(r"(?:墨|太阳|蛤蟆)镜", "", txt)
    if any(k in no_sun_txt for k in ("平光镜", "近视镜", "眼镜", "黑框镜", "金丝框", "细框镜")):
        out.append("clear_glasses")
    if any(k in txt for k in ("双肩包", "登山包", "背包", "肩带")):
        out.append("backpack_strap")
    if any(k in txt for k in ("托特包", "帆布包", "帆布袋", "单肩布袋")):
        out.append("canvas_tote")
    if any(k in txt for k in ("斜挎包", "腰包", "胸包", "单肩小包", "随身小包")):
        out.append("crossbody_or_waist_bag")
    if any(k in txt for k in ("健身包", "运动包", "旅行包", "手提包", "球包")):
        out.append("sport_duffel")
    if any(k in txt for k in ("咖啡", "热饮杯", "纸杯", "奶茶")):
        out.append("coffee_cup")
    if any(k in txt for k in ("水壶", "水杯", "保温杯", "耳机", "球拍", "登山杖", "滑板", "瑜伽垫")):
        out.append("water_bottle_or_gear")
    if any(k in txt for k in ("护栏", "栏杆", "岩石", "石阶", "树干")):
        out.append("rail_or_rock_touch")
    return out


def normalize_pose_accessories(
    raw_prop_tag: Any = "",
    raw_prop_desc: Any = "",
    raw_accessory_tags: Any = None,
    raw_accessory_desc: Any = "",
    *,
    style_vibe: str = "",
    pose_family: str = "",
    shot_scale: str = "",
    has_back_pose: bool = False,
    seed_key: str = "",
    allow_offline_fallback: bool = True,
) -> dict[str, Any]:
    """归一化单条动作的去品牌日常配饰与生活道具（支持帽子/口罩/墨镜/眼镜/各类包袋/运动小件多选组合）。"""
    ordered: list[str] = []

    def _add_tag(tok: Any) -> None:
        key = str(tok or "").strip().lower()
        if not key:
            return
        mapped = PROP_TAG_ALIAS.get(key, key if key in VALID_PROP_TAGS else "")
        if not mapped or mapped == "none" or mapped not in VALID_PROP_TAGS:
            return
        if mapped not in ordered:
            ordered.append(mapped)

    raw_pt = str(raw_prop_tag or "").strip().lower()
    if raw_pt and raw_pt != "none":
        for tok in re.split(r"[,，|/;\s]+", raw_pt):
            _add_tag(tok)

    if isinstance(raw_accessory_tags, (list, tuple)):
        for item in raw_accessory_tags:
            _add_tag(item)
    elif isinstance(raw_accessory_tags, str) and raw_accessory_tags.strip():
        for tok in re.split(r"[,，|/;\s]+", raw_accessory_tags.strip()):
            _add_tag(tok)

    clean_prop_desc = _clean_prop_cn_text(raw_prop_desc)
    clean_acc_desc = _clean_prop_cn_text(raw_accessory_desc)
    if clean_prop_desc in ("无", "无道具", "空", "没有"):
        clean_prop_desc = ""
    if clean_acc_desc in ("无", "无配饰", "无道具", "空", "没有"):
        clean_acc_desc = ""

    for inf_t in _infer_prop_tags_from_cn_text(f"{clean_prop_desc} {clean_acc_desc}"):
        _add_tag(inf_t)

    sc = str(shot_scale or "").strip().upper()
    pf = str(pose_family or "").strip().lower()
    sv = str(style_vibe or "").strip().lower()

    if not ordered and raw_pt != "none" and allow_offline_fallback:
        if pf == "lean_rest":
            _add_tag("rail_or_rock_touch")
        elif pf in ("walk_stride", "stand_casual", "seated_chill", "pocket_casual") and sc in ("FULL_BODY", "THREE_QUARTER", "SEATED_FULL") and not has_back_pose:
            h = int(hashlib.md5((seed_key or f"{sv}:{pf}:{sc}").encode("utf-8")).hexdigest()[:8], 16)
            if sv == "outdoor_gorpcore":
                table = ("none", "backpack_strap", "cap_or_hat", "water_bottle_or_gear", "sunglasses_perched", "crossbody_or_waist_bag", "none")
            elif sv == "sport_energetic":
                table = ("none", "cap_or_hat", "water_bottle_or_gear", "crossbody_or_waist_bag", "sport_duffel", "none", "sunglasses_perched")
            elif sv == "urban_cleanfit":
                table = ("none", "canvas_tote", "coffee_cup", "clear_glasses", "cap_or_hat", "sunglasses_perched", "none")
            else:
                table = ("none", "cap_or_hat", "canvas_tote", "coffee_cup", "backpack_strap", "clear_glasses", "none")
            picked = table[h % len(table)]
            if picked != "none":
                _add_tag(picked)
                if h % 11 == 0 and picked in ("backpack_strap", "canvas_tote", "crossbody_or_waist_bag"):
                    _add_tag("cap_or_hat")

    acc_tags = ordered[:3]
    primary_tag = acc_tags[0] if acc_tags else "none"
    if primary_tag == "none":
        primary_desc = ""
        acc_desc = ""
    else:
        primary_desc = clean_prop_desc or DEFAULT_PROP_DESC_CN.get(primary_tag, "")
        if clean_acc_desc:
            acc_desc = clean_acc_desc
        elif len(acc_tags) == 1:
            acc_desc = primary_desc
        else:
            acc_desc = "，".join(DEFAULT_PROP_DESC_CN.get(t, "") for t in acc_tags if DEFAULT_PROP_DESC_CN.get(t, ""))

    return {
        "prop_tag": primary_tag,
        "prop_generic_desc": primary_desc,
        "accessory_tags": acc_tags,
        "accessory_desc_cn": acc_desc,
    }


def render_optional_dashed_thirds_grid(jpeg_bytes: bytes, *, quality: int = 95) -> bytes:
    """可选辅助功能：在纯白底线稿上叠加浅灰 (#DADADA) 1px 虚线九宫格三分线（默认关闭）。"""
    with Image.open(io.BytesIO(jpeg_bytes)) as im:
        gray = im.convert("L")
    w, h = gray.size
    dr = ImageDraw.Draw(gray)
    margin = max(12, int(round(min(w, h) * 0.02)))
    dash_len = max(8, int(round(min(w, h) * 0.014)))
    gap_len = max(6, int(round(min(w, h) * 0.011)))
    step = dash_len + gap_len
    ink_val = 218

    for k in (1, 2):
        gx = int(round(w * k / 3.0))
        gy = int(round(h * k / 3.0))
        for y in range(margin, h - margin, step):
            y_end = min(h - margin, y + dash_len)
            dr.line([(gx, y), (gx, y_end)], fill=ink_val, width=1)
        for x in range(margin, w - margin, step):
            x_end = min(w - margin, x + dash_len)
            dr.line([(x, gy), (x_end, gy)], fill=ink_val, width=1)
    return v4_common._encode_wireframe_jpeg(np.asarray(gray, dtype=np.uint8), quality=quality)


_THIRDS_ANCHOR_CN = {
    "left_third": "左三分偏轴构图",
    "right_third": "右三分偏轴构图",
    "lower_center": "下三分低机位构图",
    "center": "三分居中平衡构图",
}


def measure_pose_composition(
    obj: dict[str, Any],
    img_source: Path | bytes | None = None,
    *,
    product_mode: str = "",
    shot_scale: str = "",
) -> dict[str, Any]:
    """纯 CPU 毫秒级测绘线稿在 3:4 画幅中的三分落位、主体占高比与顶部留白（忽略 #DADADA 虚线三分线）。"""
    pm = str(product_mode or obj.get("product_mode") or "wearable").strip().lower()
    sc = str(shot_scale or obj.get("shot_scale") or ("OBJ_HERO" if pm == "object" else "FULL_BODY")).strip().upper()
    anchor = str(obj.get("thirds_anchor") or "").strip().lower()
    if anchor not in VALID_THIRDS_ANCHORS:
        anchor = ""

    def _valid_ratio(v: Any, lo: float, hi: float) -> float | None:
        try:
            fv = float(v)
            if math.isfinite(fv) and lo <= fv <= hi:
                return round(fv, 3)
        except (TypeError, ValueError):
            pass
        return None

    h_ratio = _valid_ratio(obj.get("subject_height_ratio"), 0.05, 1.0)
    top_ratio = _valid_ratio(obj.get("headroom_ratio"), 0.0, 0.85)

    gray_arr: np.ndarray | None = None
    if isinstance(img_source, (bytes, bytearray)) and img_source:
        try:
            with Image.open(io.BytesIO(bytes(img_source))) as im:
                gray_arr = np.asarray(im.convert("L").resize((192, 256), PIL_BILINEAR), dtype=np.float32)
        except Exception:
            gray_arr = None
    elif isinstance(img_source, (Path, str)) and str(img_source).strip():
        p = Path(img_source)
        if p.is_file():
            try:
                with Image.open(p) as im:
                    gray_arr = np.asarray(im.convert("L").resize((192, 256), PIL_BILINEAR), dtype=np.float32)
            except Exception:
                gray_arr = None

    if gray_arr is not None:
        # 仅抓取 #181818 主体深墨线（gray < 185），自动忽略 #DADADA(218) 浅灰虚线三分线
        ink = gray_arr < 185.0
        ys, xs = np.where(ink)
        if len(ys) >= 40:
            gh, gw = gray_arr.shape
            y1, y99 = np.percentile(ys, [1.0, 99.0])
            h_ratio = round(float(np.clip((y99 - y1) / float(gh), 0.12, 0.96)), 3)
            top_ratio = round(float(np.clip(y1 / float(gh), 0.01, 0.68)), 3)
            cx = float(np.median(xs)) / float(gw)
            cy = float(np.median(ys)) / float(gh)
            if sc == "LOW_ANGLE_SHOE" or (cy >= 0.62 and top_ratio >= 0.34):
                anchor = "lower_center"
            elif cx <= 0.43:
                anchor = "left_third"
            elif cx >= 0.57:
                anchor = "right_third"
            else:
                anchor = "center"

    if h_ratio is None:
        h_ratio = {
            "FULL_BODY": 0.60,
            "SEATED_FULL": 0.54,
            "THREE_QUARTER": 0.72,
            "CHEST_HALF": 0.63,
            "HEAD_CLOSEUP": 0.64,
            "LOW_ANGLE_SHOE": 0.46,
            "HAND_DETAIL": 0.58,
            "MACRO_DETAIL": 0.62,
            "OBJ_HERO": 0.48,
            "OBJ_HAND": 0.56,
            "OBJ_SIDE45": 0.50,
            "OBJ_MACRO": 0.62,
        }.get(sc, 0.58)
    if top_ratio is None:
        top_ratio = {
            "FULL_BODY": 0.28,
            "SEATED_FULL": 0.30,
            "THREE_QUARTER": 0.22,
            "CHEST_HALF": 0.26,
            "HEAD_CLOSEUP": 0.14,
            "LOW_ANGLE_SHOE": 0.42,
            "HAND_DETAIL": 0.20,
            "MACRO_DETAIL": 0.18,
            "OBJ_HERO": 0.24,
            "OBJ_HAND": 0.20,
            "OBJ_SIDE45": 0.22,
            "OBJ_MACRO": 0.18,
        }.get(sc, 0.24)
    if not anchor:
        anchor = "lower_center" if sc == "LOW_ANGLE_SHOE" else "center"

    anchor_cn = _THIRDS_ANCHOR_CN.get(anchor, "三分居中平衡构图")
    h_pct = int(round(h_ratio * 100))
    top_pct = int(round(top_ratio * 100))
    if pm == "object":
        comp_cn = f"{anchor_cn}，主品占画幅高约{h_pct}%，顶部留白约{top_pct}%并保留台面呼吸负空间"
    elif sc in ("MACRO_DETAIL", "HAND_DETAIL", "LOW_ANGLE_SHOE"):
        comp_cn = f"{anchor_cn}，局部主体占画幅高约{h_pct}%，上方留白约{top_pct}%突出近景细节"
    else:
        comp_cn = f"{anchor_cn}，人物占画幅高约{h_pct}%，头顶留白约{top_pct}%保持自然呼吸感"

    for bad_w in ("实拍", "视角", "线稿", "素体", "人台", "包围盒"):
        comp_cn = comp_cn.replace(bad_w, "")

    return {
        "thirds_anchor": anchor,
        "subject_height_ratio": h_ratio,
        "headroom_ratio": top_ratio,
        "composition_cn": comp_cn,
    }


def measure_env_composition(
    obj: dict[str, Any],
    img_source: Path | bytes | None = None,
    *,
    carrier_type: str = "",
    space_env: str = "",
) -> dict[str, Any]:
    """纯 CPU 毫秒级测绘空镜场景的地面/台面基准线 floor_y 与空间构图引导。"""
    car = str(carrier_type or obj.get("carrier_type") or "human_space").strip().lower()
    sp_env = str(space_env or obj.get("space_env") or ("indoor" if obj.get("is_indoor") else "outdoor")).strip().lower()

    floor_y: float | None = None
    try:
        fv = obj.get("floor_y")
        if fv is not None and math.isfinite(float(fv)) and 0.40 <= float(fv) <= 0.98:
            floor_y = round(float(fv), 3)
    except (TypeError, ValueError):
        floor_y = None

    gray_arr: np.ndarray | None = None
    if isinstance(img_source, (bytes, bytearray)) and img_source:
        try:
            with Image.open(io.BytesIO(bytes(img_source))) as im:
                gray_arr = np.asarray(im.convert("L").resize((192, 256), PIL_BILINEAR), dtype=np.float32)
        except Exception:
            gray_arr = None
    elif isinstance(img_source, (Path, str)) and str(img_source).strip():
        p = Path(img_source)
        if p.is_file():
            try:
                with Image.open(p) as im:
                    gray_arr = np.asarray(im.convert("L").resize((192, 256), PIL_BILINEAR), dtype=np.float32)
            except Exception:
                gray_arr = None

    if gray_arr is not None:
        gh = gray_arr.shape[0]
        gy = np.abs(gray_arr[1:, :] - gray_arr[:-1, :]).mean(axis=1)
        y_lo, y_hi = int(gh * 0.52), int(gh * 0.92)
        best_seam_y = int(gh * 0.74)
        best_seam_score = -1.0
        for yy in range(y_lo, y_hi):
            above_var = float(gray_arr[max(0, yy - 24) : yy, :].std())
            below_tex = float(gy[yy : min(gh - 1, yy + 20)].mean())
            above_tex = float(gy[max(0, yy - 20) : yy].mean())
            seam_jump = float(gy[max(0, yy - 2) : min(gh - 1, yy + 3)].mean())
            sc_val = seam_jump * 1.4 + (below_tex - above_tex) * 1.2 + (0.0 if above_var > 28 else 2.5)
            if sc_val > best_seam_score:
                best_seam_score = sc_val
                best_seam_y = yy
        c_bot = np.cumsum(gy[::-1]) / max(1.0, float(gy.sum()))
        y_energy = 1.0 - (float(np.searchsorted(c_bot, 0.32)) / float(gh))
        floor_y = round(max(0.52, min(0.92, max(best_seam_y / float(gh), y_energy * 0.92))), 3)

    if floor_y is None:
        floor_y = 0.68 if car == "tabletop" else (0.65 if car == "handheld_bg" else 0.74)

    fy_pct = int(round(floor_y * 100))
    env_label = "室内" if sp_env == "indoor" else "户外"
    if car == "tabletop":
        comp_cn = f"{env_label}台面基准线约居画面{fy_pct}%处，台面中部三分位留空承托主品且背景保持透气纵深"
    elif car == "floor_surface":
        comp_cn = f"{env_label}地面铺装线自画面{fy_pct}%向下延展，留出清晰地平透视与大件落地安全负空间"
    elif car == "handheld_bg":
        comp_cn = f"{env_label}浅景深散景背景，视觉重心留于中上部三分位且边缘保持自然过渡留白"
    else:
        comp_cn = f"{env_label}三分线留白构图，地面踢脚/路面承接基准线位于画面{fy_pct}%处供双脚自然落地"

    for bad_w in ("实拍", "视角"):
        comp_cn = comp_cn.replace(bad_w, "")

    return {
        "floor_y": floor_y,
        "composition_cn": comp_cn,
    }


def _classify_v7_env_carrier_and_dir(
    obj: dict[str, Any],
    *,
    is_flatlay: bool | None = None,
    prefer_existing_path: bool = False,
) -> tuple[str, str, str, str, str]:
    """
    推导 v7.1 空镜空间归属:
      -> (space_env, carrier_type, scene_usage, sub_dir_rel, filename_prefix)
    space_env: indoor | outdoor
    carrier_type: human_space | tabletop | handheld_bg | floor_surface
    scene_usage: human | still
    """
    fp = str(obj.get("file_path") or "").replace("\\", "/")
    if prefer_existing_path:
        for rel_sub, pref in V7_ENV_LEAVES:
            car_part, sp_part = rel_sub.split("/", 1)
            legacy_rel = f"{sp_part}/{car_part}"
            if (
                f"/{rel_sub}/" in fp
                or fp.startswith(f"{ZH_ENV_DIRNAME}/{rel_sub}/")
                or f"/{legacy_rel}/" in fp
                or fp.startswith(f"{ZH_ENV_DIRNAME}/{legacy_rel}/")
            ):
                sp = "indoor" if sp_part == "室内" else "outdoor"
                if car_part == "桌面台面":
                    return sp, "tabletop", "still", rel_sub, pref
                if car_part == "手持近景":
                    return sp, "handheld_bg", "still", rel_sub, pref
                if car_part == "地面落地":
                    return sp, "floor_surface", "still", rel_sub, pref
                return sp, "human_space", "human", rel_sub, pref

    is_indoor = bool(obj.get("is_indoor")) or str(obj.get("space_env") or "").strip().lower() == "indoor"
    space_env = "indoor" if is_indoor else "outdoor"
    title_txt = f"{obj.get('title', '')} {obj.get('env_prompt_cn', '')} {obj.get('cat_l3', '')} {' '.join(str(t) for t in (obj.get('scene_tags') or []))}".lower()
    src_scale = str(obj.get("_src_scale") or obj.get("source_shot_scale") or obj.get("shot_scale") or "").strip().upper()
    pl = str(obj.get("placement") or "").strip().lower()
    pm = str(obj.get("product_mode") or "").strip().lower()
    explicit_carrier = str(obj.get("carrier_type") or "").strip().lower()
    flat_hint = (
        is_flatlay
        if is_flatlay is not None
        else (pl in ("flatlay", "floor_stand") or pm == "object" or str(obj.get("scene_usage") or "").strip().lower() == "still" or bool(obj.get("_was_flatlay_dir")))
    )
    has_tabletop_kw = any(k in title_txt for k in TABLETOP_SURFACE_GUARD_KEYWORDS)
    has_floor_kw = any(k in title_txt for k in FLOOR_SURFACE_SCENE_KEYWORDS)
    is_floor_obj = any(k in title_txt for k in FLOOR_ONLY_OBJECT_KEYWORDS)

    if explicit_carrier in ("human_space", "tabletop", "handheld_bg", "floor_surface"):
        carrier = explicit_carrier
    elif src_scale in ("OBJ_HAND", "HAND_DETAIL") or ("手持" in title_txt and not has_tabletop_kw and not has_floor_kw):
        carrier = "handheld_bg"
    elif pl == "floor_stand" or ((has_floor_kw or (flat_hint and is_floor_obj)) and not has_tabletop_kw):
        carrier = "floor_surface"
    elif flat_hint or has_tabletop_kw or "平铺" in title_txt or "flatlay" in title_txt:
        carrier = "tabletop"
    else:
        carrier = "human_space"

    scene_usage = "human" if carrier == "human_space" else "still"
    sp_zh = "室内" if space_env == "indoor" else "室外"
    car_zh = {"human_space": "人物空间", "tabletop": "桌面台面", "handheld_bg": "手持近景", "floor_surface": "地面落地"}[carrier]
    sub_rel = f"{car_zh}/{sp_zh}"
    return space_env, carrier, scene_usage, sub_rel, V7_ENV_LEAF_PREFIX_MAP[sub_rel]


def _classify_v7_pose_category_and_dir(
    obj: dict[str, Any],
    raw_c3: str = "",
    *,
    prefer_existing_path: bool = False,
) -> tuple[str, bool, str, str, str]:
    """
    推导 v7.1 动作与构图归属:
      -> (pose_category, strict_cat_only, sub_dir_rel, filename_prefix, eff_cat_l3)
    """
    fp = str(obj.get("file_path") or "").replace("\\", "/")
    c3_cand = str(raw_c3 or obj.get("cat_l3") or obj.get("cate3") or "").strip()
    if prefer_existing_path:
        if f"{ZH_POSE_DIRNAME}/{V73_POSE_STILL_DIR}/" in fp:
            pcat_ex = str(obj.get("pose_category") or "").strip().lower()
            if pcat_ex not in ("handheld_closeup", "still_layout", "floor_layout"):
                pl_ex = str(obj.get("placement") or "").strip().lower()
                sc_ex = str(obj.get("shot_scale") or "").strip().upper()
                if sc_ex in ("OBJ_HAND", "HAND_DETAIL"):
                    pcat_ex = "handheld_closeup"
                elif pl_ex == "floor_stand":
                    pcat_ex = "floor_layout"
                else:
                    pcat_ex = "still_layout"
            is_shape_ex = c3_cand == UNIVERSAL_SHAPE_BUCKET_DIR or bool(obj.get("is_shape_archetype"))
            eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR if is_shape_ex else (c3_cand or "未分类")
            return pcat_ex, not is_shape_ex, V73_POSE_STILL_DIR, V73_POSE_STILL_DIR, eff_c3
        if f"{ZH_POSE_DIRNAME}/{V73_POSE_HUMAN_DIR}/" in fp:
            pcat_ex = str(obj.get("pose_category") or "").strip().lower()
            if pcat_ex in V7_POSE_SHARED_DIRS:
                return pcat_ex, False, V73_POSE_HUMAN_DIR, V73_POSE_HUMAN_DIR, ""
        m_cat = re.search(r"动作/(手部特写|静物平铺|静物构图|地面构图)/(?:([^/]+)/)?", fp)
        if m_cat:
            top_zh, sub_cat = m_cat.group(1), (m_cat.group(2) or "").strip()
            is_shape_dir = (
                sub_cat in ("", "未分类", "通用形态桶", UNIVERSAL_SHAPE_BUCKET_DIR)
                and (not c3_cand or c3_cand in ("未分类", "通用形态桶", UNIVERSAL_SHAPE_BUCKET_DIR) or bool(obj.get("is_shape_archetype")))
            ) or c3_cand in ("通用形态桶", UNIVERSAL_SHAPE_BUCKET_DIR) or bool(obj.get("is_shape_archetype"))
            eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR if is_shape_dir else (c3_cand or sub_cat or "未分类")
            if top_zh == "手部特写":
                dname, pref = V7_POSE_CAT_DIRS["handheld_closeup"]
                return "handheld_closeup", not is_shape_dir, dname, pref, eff_c3
            if top_zh == "地面构图":
                dname, pref = V7_POSE_CAT_DIRS["floor_layout"]
                return "floor_layout", not is_shape_dir, dname, pref, eff_c3
            dname, pref = V7_POSE_CAT_DIRS["still_layout"]
            return "still_layout", not is_shape_dir, dname, pref, eff_c3
        for pcat, (dname, pref) in V7_POSE_SHARED_DIRS.items():
            if f"动作/{dname}/" in fp:
                return pcat, False, dname, pref, ""
        # 向下兼容历史 v7.2 目录命名（人物半身 -> human_upper，下肢鞋履 -> footwear_legs）
        if "动作/人物半身/" in fp:
            return "human_upper", False, "人物半身", "半身", ""
        if "动作/下肢鞋履/" in fp:
            return "footwear_legs", False, "下肢鞋履", "鞋履", ""

    pm = str(obj.get("product_mode") or "").strip().lower()
    bz = str(obj.get("body_zone") or "").strip().lower()
    pl = str(obj.get("placement") or "").strip().lower()
    sc = str(obj.get("shot_scale") or "").strip().upper()
    sl = str(obj.get("slot") or "").strip().upper()
    pp = str(obj.get("pose_pool") or "").strip().upper()
    pcat_raw = str(obj.get("pose_category") or "").strip().lower()
    is_shape_dir = c3_cand in ("通用形态桶", UNIVERSAL_SHAPE_BUCKET_DIR) or bool(obj.get("is_shape_archetype"))
    req_seat = bool(obj.get("requires_seating")) or pl == "wear_seat" or sc == "SEATED_FULL" or sl == "DYNAMIC_SEATED"
    txt = f"{obj.get('title') or ''} {obj.get('action_prompt_cn') or ''} {c3_cand}"

    is_hand_obj = (
        pcat_raw == "handheld_closeup"
        or sc in ("OBJ_HAND", "HAND_DETAIL")
        or (
            (pm == "object" or bz == "object" or pl in ("flatlay", "floor_stand"))
            and any(k in txt for k in ("手持", "握持", "手部", "单手", "双手握", "敲击键盘"))
        )
    )
    is_floor_obj = (
        pcat_raw == "floor_layout"
        or pl == "floor_stand"
        or (
            (pm == "object" or bz == "object")
            and (
                any(k in c3_cand for k in FLOOR_ONLY_OBJECT_KEYWORDS)
                or any(k in txt for k in ("摆地", "落地", "贴地", "地面摆拍"))
            )
            and not is_hand_obj
        )
    )
    is_obj = pm == "object" or bz == "object" or pl in ("flatlay", "floor_stand") or pp.startswith("STILL_") or pcat_raw in ("handheld_closeup", "still_layout", "floor_layout")

    if is_hand_obj:
        eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR if (is_shape_dir or not c3_cand) else c3_cand
        dname, pref = V7_POSE_CAT_DIRS["handheld_closeup"]
        return "handheld_closeup", eff_c3 != UNIVERSAL_SHAPE_BUCKET_DIR, dname, pref, eff_c3
    if is_floor_obj:
        eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR if (is_shape_dir or not c3_cand) else c3_cand
        dname, pref = V7_POSE_CAT_DIRS["floor_layout"]
        return "floor_layout", eff_c3 != UNIVERSAL_SHAPE_BUCKET_DIR, dname, pref, eff_c3
    if is_obj:
        eff_c3 = UNIVERSAL_SHAPE_BUCKET_DIR if (is_shape_dir or not c3_cand) else c3_cand
        dname, pref = V7_POSE_CAT_DIRS["still_layout"]
        return "still_layout", eff_c3 != UNIVERSAL_SHAPE_BUCKET_DIR, dname, pref, eff_c3
    is_true_footwear_closeup = (
        pcat_raw == "footwear_legs"
        or sc == "LOW_ANGLE_SHOE"
        or pp == "WEAR_FOOT"
        or (
            bz == "footwear"
            and (not req_seat)
            and sc not in ("FULL_BODY", "SEATED_FULL", "THREE_QUARTER", "CHEST_HALF", "HEAD_CLOSEUP")
            and sl not in ("FULL_BODY", "DYNAMIC_SEATED", "HALF_BODY")
        )
    )
    if is_true_footwear_closeup:
        dname, pref = V7_POSE_SHARED_DIRS["footwear_legs"]
        return "footwear_legs", False, dname, pref, ""
    if pcat_raw == "detail_closeup" or (not is_obj and sc == "MACRO_DETAIL"):
        dname, pref = V7_POSE_SHARED_DIRS["detail_closeup"]
        return "detail_closeup", False, dname, pref, ""
    if req_seat:
        dname, pref = V7_POSE_SHARED_DIRS["human_seated"]
        return "human_seated", False, dname, pref, ""
    if pp == "WEAR_UPPER" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "THREE_QUARTER") or sl == "HALF_BODY":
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
            "category_recipes_file": cards_dir / ZH_CATEGORY_RECIPES_FILE,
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
        "category_recipes_file": pack_dir / "cards" / "category_shot_recipes.json",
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
    if pm == "object" or bz == "object" or pl in ("flatlay", "floor_stand") or sc in ("OBJ_HERO", "OBJ_SIDE45", "OBJ_HAND", "OBJ_MACRO"):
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
        else (str(obj.get("placement") or "").strip().lower() in ("flatlay", "floor_stand") or str(obj.get("product_mode") or "").strip().lower() == "object")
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


_V5_NOISE_TAG_PREFIXES = ("pitch:", "scale_bucket:", "src_scale:", "src_area:", "area_ratio:")


_VALID_PLACEMENTS = ("wear_stand", "wear_seat", "wear_detail", "flatlay", "floor_stand")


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


IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp"}


_PACK_IMAGE_EXTS = (".png", ".jpg", ".jpeg", ".webp")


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
    """轻量扫描输入目录全部三级类目名称（优先映射 _json/*_parsed.json 精准 cate3 并自动跳过 _json 目录）。"""
    input_dir = input_dir.expanduser().resolve()
    if not input_dir.is_dir():
        return []
    parsed_lookup = load_parsed_json_category_lookup(input_dir)
    cats: set[str] = set()
    for root, dirs, files in os.walk(input_dir):
        dirs[:] = sorted(
            (d for d in dirs if not is_ignored_raw_scan_dirname(d)),
            key=v4_common.natural_sort_key,
        )
        root_p = Path(root)
        if is_ignored_raw_scan_dirname(root_p.name):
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
            cats.add(strip_leading_num_prefix(flat_cat_fs).replace("_", "/"))
        else:
            _, cat_fs = _resolve_tier_and_cat_from_rel(input_dir, root_p)
            rel_parts = root_p.relative_to(input_dir).parts
            hit = None
            if len(rel_parts) >= 2:
                hit = parsed_lookup.get(f"{rel_parts[-2]}/{rel_parts[-1]}")
            if hit is None and len(rel_parts) >= 1:
                hit = parsed_lookup.get(rel_parts[-1])
            if hit and hit.get("cate3"):
                cats.add(str(hit["cate3"]).strip())
            else:
                cats.add(strip_leading_num_prefix(cat_fs).replace("_", "/"))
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


SYSTEM_PACK_DIRNAME = "03_system_assets_pack"


def _default_beike_root() -> Path:
    """解析贝壳项目根目录（优先读取 BEIKE_PROJECT_ROOT，回退至 ~/Downloads/贝壳AIGC内容管理平台）。"""
    env_root = os.environ.get("BEIKE_PROJECT_ROOT", "").strip()
    if env_root:
        return Path(env_root).expanduser()
    return Path.home() / "Downloads" / "贝壳AIGC内容管理平台"


LEGACY_SYSTEM_PACK_DIRNAME = "system_assets_pack"


LORA_PACK_DIRNAME = "lora_alchemy_pack"


LEGACY_LORA_DIRNAME = "minimax_h3_lora_datasets"


DEFAULT_SYSTEM_ZIP_NAME = "jd_visual_assets_bundle.zip"


DEFAULT_LORA_TAR_NAME = "lora_alchemy_pack.tar.gz"


DEFAULT_LOCAL_MINIMAX_URL = "http://127.0.0.1:16006"


WEARABLE_ACCESSORY_KEYWORDS = (
    "手套", "帽", "袜", "护膝", "护腕", "头巾", "围脖", "袖套", "发带", "眼镜", "墨镜",
    "冲锋衣", "羽绒", "棉服", "卫衣", "夹克", "风衣", "长裤", "跑鞋", "跑步鞋", "板鞋", "休闲鞋", "鞋", "服", "裤",
)


OBJECT_CATEGORY_KEYWORDS = (
    "照明", "头灯", "露营灯", "手电", "营地灯", "水杯", "保温杯", "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌",
    "相机", "耳机", "音箱", "平板", "电脑", "键盘", "电源", "手表", "器材", "厨具", "锅",
)


def detect_category_product_mode(cate3: str, title: str = "") -> str:
    """判定三级类目或商品对应的核心形态（object 器物 vs wearable 穿戴）。"""
    joined = f"{cate3} {title}"
    for kw in OBJECT_CATEGORY_KEYWORDS:
        if kw in joined:
            return "object"
    for kw in WEARABLE_ACCESSORY_KEYWORDS:
        if kw in joined:
            return "wearable"
    return "wearable"


_NEGATED_BACK_PATTERNS = (
    "非背对",
    "不是背对",
    "并非背对",
    "非背影",
    "不是背影",
    "非背面",
    "并非背面",
    "勿背对",
    "严禁背对",
    "避免背对",
    "不可背对",
    "不背对",
)


_BACK_POSE_KEYWORDS = (
    "背对镜头",
    "背对画面",
    "背对相机",
    "背对视角",
    "背向镜头",
    "背向画面",
    "人物背对",
    "完全背对",
    "背影",
    "背面视角",
    "背面拍摄",
    "后背朝向",
    "后背面对",
    "背身",
    "背对",
)


def detect_has_back_pose(
    head_direction: str = "",
    action_prompt_cn: str = "",
    meta: dict[str, Any] | None = None,
) -> bool:
    """依据头部朝向与中文动作描述判定该姿态是否背对镜头。"""
    hd = str(head_direction or (meta or {}).get("head_direction") or "").strip()
    ap = str(action_prompt_cn or (meta or {}).get("action_prompt_cn") or "").strip()
    ca = str((meta or {}).get("camera_angle") or "").strip()
    combined = f"{hd} {ca} {ap}"
    for neg in _NEGATED_BACK_PATTERNS:
        combined = combined.replace(neg, "")
    for kw in _BACK_POSE_KEYWORDS:
        if kw in combined:
            return True
    if "背面" in hd or "背面" in ca:
        return True
    return False


def _is_ignored_pack_file(path: Path) -> bool:
    name = path.name
    if name in (".DS_Store", "Thumbs.db", "__pycache__"):
        return True
    if any(part == "__pycache__" for part in path.parts):
        return True
    if name.endswith((".pyc", ".pyo", ".tmp")):
        return True
    return False


def save_atomic_json(path: Path, obj: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(obj, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(path)


def save_atomic_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def _copy_tree_sync(src: Path, dst: Path, overwrite_newer: bool = True) -> int:
    """将 src 目录下的非忽略文件同步复制到 dst（绝不删除 dst 中仅在 dst 存在的文件）。"""
    if not src.is_dir() or src.resolve() == dst.resolve():
        return 0
    copied = 0
    for item in src.rglob("*"):
        if _is_ignored_pack_file(item):
            continue
        rel = item.relative_to(src)
        target = dst / rel
        if item.is_dir():
            target.mkdir(parents=True, exist_ok=True)
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        if not target.exists():
            shutil.copy2(item, target)
            copied += 1
        elif overwrite_newer and item.stat().st_mtime > target.stat().st_mtime + 0.5:
            shutil.copy2(item, target)
            copied += 1
    return copied


def _count_images_in_dir(d: Path) -> int:
    if not d.is_dir():
        return 0
    return sum(1 for p in d.iterdir() if p.is_file() and p.suffix.lower() in IMAGE_EXTS and not _is_ignored_pack_file(p))


