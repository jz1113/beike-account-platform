#!/usr/bin/env python3
"""
京东图文 Prompt 编排引擎 (prompt_orchestrator.py · v4.2.0)

核心架构 (v4.2.0):
  - 默认 mode="single"（单图四镜头直出），同时保留 mode="grid" 兼容
  - 6 大部位域精准识别 infer_sku_body_zone(sku_name, cat_l3, props):
    headwear | handwear | upper_body | lower_body | footwear | object
  - SKU 优先的性别与年龄段锁定 infer_sku_target_persona(sku_name, props):
    先锁定 middle_aged / youth / young_adult 与 男/女 性别，先选 persona_card，
    再仅从兼容 gender & body_zone 的线稿池抽取 4 个镜头线稿（严禁线稿性别反向覆盖商品）
  - 部位专属 4 镜头构图策略与部位自适应色卡解析 (zone_overrides[body_zone])
  - 穿戴单镜头实景定妆链：Stage A 3 无真人参考图直出实景虚拟素人 (<Picture 1> 多视图, <Picture 2> #121212 抗锯齿高清重排线稿, <Picture 3> 纯净空镜)，
    Stage B 由后端从首镜裁切头肩特写作为 <Picture 2> 锁脸并发其余 3 镜（彻底废除 1×4 白底棚拍设定板）；
    无头微距动态降参 (include_persona_ref=false)、器物 2 参路由 (<Picture 1>, <Picture 2>)
  - 100% 兼容系统裸 /usr/bin/python3（零第三方依赖），同时向下兼容 v2.2 / v3.x 历史资产快照字段

子命令:
  orchestrate --json-stdin   读取标准输入 JSON，输出结构化 Prompt 编排结果 JSON（供 Go 后端直接调用）
  plan-post                  CLI 方式规划单篇 4 图方案并落盘 post_plan.json / copywriting_input.json
  split-grid                 对已生成 2x2 四宫格图执行 RGB 中缝净切（需 Pillow + numpy 环境）
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import random
import re
import shutil
import struct
import subprocess
import sys
import urllib.request
import zlib
from collections import deque
from datetime import datetime
from pathlib import Path
from typing import Any, Optional

try:
    from PIL import Image, ImageDraw, ImageFilter, ImageFont  # type: ignore
    HAS_PIL = True
    _PIL_RESAMPLE_NS = getattr(Image, "Resampling", Image)
    PIL_LANCZOS = getattr(_PIL_RESAMPLE_NS, "LANCZOS", 1)
    PIL_BILINEAR = getattr(_PIL_RESAMPLE_NS, "BILINEAR", 2)
except ImportError:
    Image = None  # type: ignore
    ImageDraw = None  # type: ignore
    ImageFilter = None  # type: ignore
    ImageFont = None  # type: ignore
    HAS_PIL = False
    PIL_LANCZOS = 1
    PIL_BILINEAR = 2

try:
    import numpy as np  # type: ignore
    HAS_NUMPY = True
except ImportError:
    np = None  # type: ignore
    HAS_NUMPY = False


SKILL_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_ASSETS_PATH = SKILL_ROOT / "resources" / "default_assets.json"
VERSION = "4.2.0"
TARGET_W, TARGET_H = 1440, 1920

VALID_BODY_ZONES = ("headwear", "handwear", "upper_body", "lower_body", "footwear", "bag", "object")

BAG_KEYWORDS = (
    "双肩包", "登山包", "斜挎包", "单肩包", "胸包", "腰包", "手提包", "帆布包",
    "通勤包", "书包", "妈咪包", "饺子包", "腋下包", "手机包", "折叠包", "运动包",
    "背包", "挎包", "旅行包", "健身包", "托特包",
)
BAG_FALSE_POSITIVE_TOKENS = ("包边", "包邮", "包装", "包臀", "面包", "包脚", "包头", "包芯", "包裹")

OBJECT_KEYWORDS = (
    "户外照明", "头灯", "露营灯", "手电", "营地灯", "照明", "探照灯", "强光灯",
    "水杯", "保温杯", "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "露营桌", "营地车",
    "手机", "智能手机", "笔记本电脑", "笔记本", "游戏本", "轻薄本", "平板电脑", "台式机", "显示器",
    "相机", "耳机", "蓝牙耳机", "智能手表", "手表", "音箱", "平板", "电脑", "键盘", "鼠标",
    "电源", "移动电源", "充电宝", "器材", "厨具", "锅",
    "户外工具", "登山杖", "充气垫", "防潮垫", "望远镜",
    # v4.2 全品类实物扩充（避开单字颜色干扰词）
    "面霜", "眼霜", "精华液", "洗面奶", "洁面乳", "防晒霜", "保湿喷雾", "爽肤水", "护肤套装", "面膜",
    "口红", "唇釉", "唇膏", "粉底液", "气垫BB", "散粉", "蜜粉", "香水",
    "洗发水", "沐浴露", "身体乳", "牙膏", "电动牙刷", "剃须刀", "吹风机",
    "黄金戒指", "黄金手链", "黄金项链", "黄金吊坠", "手镯", "戒指", "腕表",
    "餐具", "茶具", "炒锅", "煎锅", "电饭煲", "空气炸锅", "破壁机", "咖啡机", "微波炉", "烤箱",
    "婴幼儿奶粉", "奶粉", "奶瓶", "纸尿裤", "饼干", "坚果", "巧克力", "纯牛奶", "茗茶", "茶叶", "咖啡豆",
    "白酒", "葡萄酒", "啤酒", "洋酒", "盲盒", "潮玩", "手办", "毛绒玩偶", "积木", "童书", "绘本", "教辅",
    "扫地机器人", "扫地机", "洗地机", "吸尘器", "空气净化器", "加湿器", "除湿机", "冰箱", "洗衣机", "空调", "电视机",
    "沙发", "床垫", "办公椅", "电竞椅", "行李箱", "拉杆箱", "登机箱",
    "猫爬架", "猫砂盆", "猫粮", "狗粮", "吸顶灯", "吊灯", "台灯", "电动车", "摩托车", "滑板车", "婴儿车",
)

HEADWEAR_KEYWORDS = (
    "冷帽", "针织帽", "毛线帽", "渔夫帽", "棒球帽", "鸭舌帽", "雷锋帽", "遮阳帽", "防晒帽",
    "空顶帽", "贝雷帽", "盆帽", "瓜皮帽", "护耳帽", "面罩", "防晒面罩", "护耳", "头巾", "围脖",
    "帽子", "帽",
)

HANDWEAR_KEYWORDS = (
    "手套", "滑雪手套", "骑行手套", "触屏手套", "防晒手套", "半指手套",
    "护腕", "冰袖", "袖套", "防晒袖套",
)

UPPER_BODY_KEYWORDS = (
    "冲锋衣", "羽绒服", "羽绒马甲", "棉服", "棉衣", "卫衣", "套头衫", "夹克", "风衣",
    "抓绒衣", "摇粒绒", "皮肤衣", "防晒衣", "防晒服", "马甲", "背心", "软壳衣", "硬壳衣",
    "上衣", "外套", "T恤", "POLO", "polo", "衬衫",
)

LOWER_BODY_KEYWORDS = (
    "运动长裤", "冲锋裤", "卫裤", "休闲裤", "速干裤", "工装裤", "阔腿裤", "束脚裤",
    "直筒裤", "加绒裤", "防风裤", "软壳裤", "瑜伽裤", "骑行裤", "长裤", "短裤", "裤子", "裤",
)

FOOTWEAR_KEYWORDS = (
    "跑步鞋", "跑鞋", "板鞋", "休闲鞋", "徒步鞋", "登山鞋", "越野鞋", "溯溪鞋",
    "运动鞋", "老爹鞋", "帆布鞋", "雪地靴", "马丁靴", "凉鞋", "拖鞋", "男鞋", "女鞋", "童鞋", "鞋",
)

WEARABLE_KEYWORDS = (
    "户外配饰", "配饰", *HEADWEAR_KEYWORDS, *HANDWEAR_KEYWORDS,
    *UPPER_BODY_KEYWORDS, *LOWER_BODY_KEYWORDS, *FOOTWEAR_KEYWORDS, *BAG_KEYWORDS, "袜", "护膝", "发带", "眼镜", "墨镜",
)

# 11 大类目显式形态表（优先按精准类目裁定，防止长商品名关键词串扰）
EXPLICIT_CATEGORY_MODE: dict[str, str] = {
    "户外照明": "object",
    "帐篷/垫子": "object",
    "户外工具": "object",
    "露营桌椅": "object",
    "手机": "object",
    "智能手机": "object",
    "笔记本电脑": "object",
    "游戏本": "object",
    "轻薄本": "object",
    "平板电脑": "object",
    "台式机": "object",
    "显示器": "object",
    "智能手表": "object",
    "蓝牙耳机": "object",
    "键盘": "object",
    "鼠标": "object",
    "充电宝": "object",
    "移动电源": "object",
    "户外配饰": "wearable",
    "冲锋衣裤": "wearable",
    "运动羽绒服": "wearable",
    "羽绒服/棉服": "wearable",
    "运动棉服": "wearable",
    "卫衣/套头衫": "wearable",
    "夹克/风衣": "wearable",
    "运动夹克/风衣": "wearable",
    "运动长裤": "wearable",
    "跑步鞋": "wearable",
    "板鞋/休闲鞋": "wearable",
    "运动板鞋": "wearable",
    "其它运动休闲鞋": "wearable",
    "运动包": "wearable",
    "户外背包": "wearable",
    "箱包": "wearable",
    "双肩包": "wearable",
    "单肩/斜挎包": "wearable",
}

WEARABLE_ONLY_CATEGORIES: set[str] = {
    "冲锋衣裤",
    "卫衣/套头衫",
    "运动长裤",
    "羽绒服/棉服",
    "运动羽绒服",
    "运动夹克/风衣",
    "跑步鞋",
    "运动板鞋",
    "其它运动休闲鞋",
    "运动棉服",
    "夹克/风衣",
    "板鞋/休闲鞋",
    "户外配饰",
    "运动包",
    "户外背包",
    "双肩包",
    "单肩/斜挎包",
}


def _clean_env_title(title: str) -> str:
    """清洗空镜标题中的工程后缀（如 '· 视角 01/10'、'(第1/4视角)'、'· V1'）。"""
    s = str(title or "").strip()
    if not s:
        return ""
    s = re.sub(r"[·•\-—|/]*\s*[（(]?\s*(?:第\s*)?(?:视角|机位)\s*\d+(?:\s*/\s*\d+)?\s*[）)]?\s*$", "", s)
    s = re.sub(r"[·•\-—|/]*\s*[（(]?\s*第\s*\d+\s*/\s*\d+\s*视角\s*[）)]?\s*$", "", s)
    s = re.sub(r"[·•\-—|/]+\s*V\d+\s*$", "", s, flags=re.IGNORECASE)
    s = re.sub(r"\s*[（(]\s*(?:第\s*)?\d+\s*/\s*\d+\s*(?:视角)?\s*[）)]\s*$", "", s)
    return s.strip(" ·•-—|/")


def _cat_l3_matches(pose_cat_l3: Any, target_cat_l3: str) -> bool:
    """严格比对三级类目名（仅归一化 '/' 与 '_' 差异，严禁不同品类交叉串图）。"""
    t = re.sub(r"[/_]+", "_", str(target_cat_l3 or "").strip()).strip("_").lower()
    p = re.sub(r"[/_]+", "_", str(pose_cat_l3 or "").strip()).strip("_").lower()
    return bool(t and p and t == p)


def _pose_matches_object_cat(
    p: dict[str, Any],
    target_cat_l3: str,
    *,
    is_v7_pack: bool = False,
    target_shape_archetype: str = "",
    allow_shape_fallback: bool = True,
) -> bool:
    """
    专品静物/手部/地面线稿匹配门禁：
      1) 凡标记 strict_cat_only=True 或带非空具体 cat_l3（非 _通用形态桶）的专品线稿，必须严格匹配当前 SKU 的 cat_l3，严禁跨类目串用；
      2) v7.1 支持 _通用形态桶（is_shape_archetype=True 且 shape_archetype == target_shape_archetype）在无精确类目线稿时作同几何形态兜底；
      3) v7.0+ 资产包禁止使用既无 cat_l3 又非通用形态桶的泛化静物线稿；仅在旧版非 v7 包中允许 POSE-OBJ-* 兜底。
    """
    p_cat = str(p.get("cat_l3") or "").strip()
    is_shape = bool(p.get("is_shape_archetype")) or p_cat == "_通用形态桶"
    if is_shape:
        if not allow_shape_fallback:
            return False
        p_shape = str(p.get("shape_archetype") or "").strip().lower()
        t_shape = str(target_shape_archetype or "").strip().lower()
        return bool(t_shape and p_shape and p_shape == t_shape)
    if bool(p.get("strict_cat_only")) or p_cat:
        return bool(target_cat_l3) and _cat_l3_matches(p_cat, target_cat_l3)
    if is_v7_pack:
        return False
    return True


def _is_env_compatible_with_mode(env: dict[str, Any], prod_mode: str) -> bool:
    """严格校验空镜与商品形态（wearable vs object）、carrier_type 及 placement 是否匹配，杜绝跨形态错配。"""
    pl = str(env.get("placement") or "").strip().lower()
    car = str(env.get("carrier_type") or "").strip().lower()
    if car in ("tabletop", "handheld_bg", "floor_surface") or pl in ("flatlay", "floor_stand"):
        return prod_mode == "object"
    if prod_mode == "object" and (car == "human_space" or pl in ("wear_stand", "wear_seat", "wear_detail")):
        return False
    if env.get("product_mode") != prod_mode:
        return False
    if prod_mode == "object":
        env_cat = str(env.get("cat_l3") or "").strip()
        if env_cat in WEARABLE_ONLY_CATEGORIES:
            return False
        suit_cats = {str(c).strip() for c in (env.get("suitable_categories") or []) if str(c).strip()}
        if suit_cats and suit_cats.issubset(WEARABLE_ONLY_CATEGORIES):
            return False
    return True


_FLOOR_ONLY_KWS = (
    "扫地机器人", "扫地机", "洗地机", "吸尘器", "除螨仪", "擦窗机器人",
    "冰箱", "洗衣机", "干衣机", "洗烘", "空调", "冰柜", "冷柜", "酒柜", "消毒柜", "洗碗机",
    "油烟机", "燃气灶", "热水器", "空气净化器", "加湿器", "除湿机", "取暖器", "落地扇", "饮水机",
    "沙发", "茶几", "餐桌", "书桌", "办公桌", "电脑桌", "床垫", "床架", "衣柜", "鞋柜", "电视柜", "家具",
    "行李箱", "拉杆箱", "登机箱", "猫爬架", "猫砂盆", "宠物窝",
    "电动车", "摩托车", "自行车", "平衡车", "滑板车", "婴儿车", "推车",
    "帐篷", "天幕", "折叠椅", "露营桌椅", "露营车", "跑步机", "动感单车",
)


def _infer_object_carrier_profile(
    cat_l3: str,
    sku_name: str,
    bundle: Optional[dict[str, Any]] = None,
) -> dict[str, Any]:
    """根据三级类目、商品名与类目镜头配方推导器物的物理承载面约束、偏好桌面子台面与几何形态桶。"""
    txt = f"{cat_l3} {sku_name}".strip()
    tl = txt.lower()
    is_floor = any(k in txt for k in _FLOOR_ONLY_KWS)
    is_shoe = any(k in txt for k in ("鞋", "靴", "跑鞋", "板鞋"))
    if is_floor:
        carrier_mode = "floor_only"
    elif is_shoe:
        carrier_mode = "dual_floor_or_table"
    else:
        carrier_mode = "tabletop_or_hand"

    # 推导偏好桌面子台面与互斥子台面（防菜板放面霜、防梳妆台放火锅食材）
    preferred_subs: list[str] = []
    forbidden_subs: list[str] = []
    if carrier_mode == "tabletop_or_hand":
        if any(k in tl for k in ("面霜", "眼霜", "精华", "洗面奶", "洁面", "防晒", "喷雾", "爽肤水", "面膜", "口红", "唇釉", "粉底", "散粉", "香水", "洗发", "沐浴", "身体乳", "美容仪", "吹风机", "护肤", "美妆", "珠宝", "黄金", "手链", "戒指", "项链", "腕表", "手表", "眼镜")):
            preferred_subs = ["vanity_bath", "tea_living"]
            forbidden_subs = ["kitchen_dining"]
        elif any(k in tl for k in ("手机", "电脑", "笔记本", "平板", "显示器", "键盘", "鼠标", "耳机", "充电宝", "音箱", "相机", "图书", "绘本", "教辅", "积木", "潮玩", "盲盒", "手办", "文具")):
            preferred_subs = ["desk_office", "tea_living"]
            forbidden_subs = ["kitchen_dining"]
        elif any(k in tl for k in ("生鲜", "水果", "蔬菜", "海鲜", "粮油", "调味", "炒锅", "煎锅", "电饭煲", "空气炸锅", "餐具", "饼干", "零食", "面包", "酒", "咖啡", "牛奶", "食材")):
            preferred_subs = ["kitchen_dining", "tea_living", "outdoor_table"]
            forbidden_subs = ["vanity_bath", "bed_fabric"]
        elif any(k in tl for k in ("保温杯", "水杯", "茶具", "奶粉", "滋补", "蜂蜜", "阿胶", "维生素", "营养", "医药")):
            preferred_subs = ["tea_living", "desk_office", "kitchen_dining", "outdoor_table"]
            forbidden_subs = ["bed_fabric"]
        elif any(k in tl for k in ("床品", "四件套", "被子", "枕头", "毛绒", "布艺", "抱枕")):
            preferred_subs = ["bed_fabric", "tea_living"]
            forbidden_subs = ["kitchen_dining"]
        elif any(k in tl for k in ("户外照明", "头灯", "露营灯", "手电", "营地灯", "炉具")):
            preferred_subs = ["outdoor_table", "tea_living"]
            forbidden_subs = ["vanity_bath", "bed_fabric"]

    # 推导几何形态桶 shape_archetype（用于 _通用形态桶 兜底）
    shape_archetype = "box_with_props"
    if is_shoe:
        shape_archetype = "pair_shoes_floor"
    elif any(k in tl for k in ("扫地机", "吸尘器", "猫砂盆", "宠物窝")):
        shape_archetype = "low_floor_device"
    elif any(k in tl for k in ("行李箱", "拉杆箱", "登机箱", "冰箱", "洗衣机", "空调", "空气净化器", "取暖器", "落地扇")):
        shape_archetype = "upright_luggage_appliance"
    elif any(k in tl for k in ("沙发", "餐桌", "床垫", "衣柜", "帐篷", "天幕", "折叠椅", "电动车", "家具")):
        shape_archetype = "large_furniture_camp"
    elif any(k in tl for k in ("手机", "平板", "电纸书", "充电宝", "移动电源")):
        shape_archetype = "screen_slab_grip"
    elif any(k in tl for k in ("手表", "腕表", "手链", "手镯", "戒指")):
        shape_archetype = "wrist_finger_wear"
    elif any(k in tl for k in ("口红", "唇釉", "唇膏", "蓝牙耳机", "耳饰", "吊坠")):
        shape_archetype = "pinch_fine"
    elif any(k in tl for k in ("保温杯", "水杯", "喷雾", "爽肤水", "精华", "洗发", "沐浴", "防晒", "手电", "白酒", "啤酒", "葡萄酒", "牛奶", "饮料")):
        shape_archetype = "cylinder_grip"
    elif any(k in tl for k in ("面霜", "眼霜", "气垫", "散粉", "蜜粉", "粉饼")):
        shape_archetype = "jar_box_palm"
    elif any(k in tl for k in ("笔记本", "键盘", "鼠标", "显示器", "相机", "音箱")):
        shape_archetype = "desk_tech_angle"
    elif any(k in tl for k in ("餐具", "锅", "生鲜", "水果", "蔬菜", "零食", "饼干")):
        shape_archetype = "dish_food_bowl"
    elif any(k in tl for k in ("床品", "四件套", "被子", "毛绒")):
        shape_archetype = "flatlay_overhead"

    # 若 bundle 中带类目镜头配方，补充 preferred_sub_surfaces
    recipes = (bundle or {}).get("category_shot_recipes") if isinstance(bundle, dict) else None
    if isinstance(recipes, dict):
        l1_map = recipes.get("l1_category_map") or {}
        ovr = recipes.get("l2_l3_overrides") or {}
        rule = ovr.get(cat_l3) or l1_map.get(cat_l3) or {}
        if str(rule.get("recipe") or "") == "FLOOR_SPACE_MAIN":
            carrier_mode = "floor_only"
        sub_from_recipe = str(rule.get("sub_surface") or "").strip().lower()
        if sub_from_recipe and sub_from_recipe not in preferred_subs and carrier_mode != "floor_only":
            preferred_subs.insert(0, sub_from_recipe)

    return {
        "carrier_mode": carrier_mode,
        "preferred_sub_surfaces": preferred_subs,
        "forbidden_sub_surfaces": forbidden_subs,
        "shape_archetype": shape_archetype,
    }


def _is_env_carrier_allowed_for_sku(
    env: dict[str, Any],
    prod_mode: str,
    carrier_profile: Optional[dict[str, Any]],
) -> bool:
    """在 prod_mode == 'object' 下实施承载面正交隔离（地面大件绝不上桌、桌面小件绝不落地）。"""
    if prod_mode != "object" or not carrier_profile:
        return True
    car = str(env.get("carrier_type") or "tabletop").strip().lower()
    cmode = str(carrier_profile.get("carrier_mode") or "tabletop_or_hand")
    if cmode == "floor_only":
        return car == "floor_surface"
    if cmode == "tabletop_or_hand":
        return car in ("tabletop", "handheld_bg")
    return car in ("floor_surface", "tabletop", "handheld_bg")


def _infer_env_sub_surface(raw: dict[str, Any], space_env: str, carrier_type: str) -> str:
    """推导桌面台面的细分表面类型 sub_surface，用于餐厨/梳妆台/书桌/茶几/床面/露营桌防串场打分。"""
    if carrier_type != "tabletop":
        return ""
    explicit = str(raw.get("sub_surface") or "").strip().lower()
    if explicit in ("desk_office", "kitchen_dining", "vanity_bath", "tea_living", "bed_fabric", "outdoor_table"):
        return explicit
    txt = f"{raw.get('title') or ''} {raw.get('env_prompt_cn') or ''} {raw.get('cat_l3') or ''} {' '.join(str(t) for t in (raw.get('scene_tags') or []))}".lower()
    if space_env == "outdoor" or any(k in txt for k in ("外摆", "蛋卷桌", "石桌", "野餐", "露营桌", "outdoor_table")):
        return "outdoor_table"
    if any(k in txt for k in ("书桌", "办公桌", "电脑桌", "键盘", "desk")):
        return "desk_office"
    if any(k in txt for k in ("餐桌", "厨房", "岛台", "灶台", "砧板", "菜板", "厨具", "kitchen", "dining")):
        return "kitchen_dining"
    if any(k in txt for k in ("梳妆台", "洗漱台", "浴室柜", "镜台", "大理石台", "vanity")):
        return "vanity_bath"
    if any(k in txt for k in ("床单", "床面", "被褥", "布艺", "沙发面", "bed_fabric")):
        return "bed_fabric"
    return "tea_living"

EXPLICIT_CATEGORY_ZONE: dict[str, str] = {
    "户外照明": "object",
    "帐篷/垫子": "object",
    "户外工具": "object",
    "露营桌椅": "object",
    "手机": "object",
    "智能手机": "object",
    "笔记本电脑": "object",
    "游戏本": "object",
    "轻薄本": "object",
    "平板电脑": "object",
    "台式机": "object",
    "显示器": "object",
    "智能手表": "object",
    "蓝牙耳机": "object",
    "键盘": "object",
    "鼠标": "object",
    "充电宝": "object",
    "移动电源": "object",
    "运动羽绒服": "upper_body",
    "羽绒服/棉服": "upper_body",
    "运动棉服": "upper_body",
    "卫衣/套头衫": "upper_body",
    "夹克/风衣": "upper_body",
    "运动夹克/风衣": "upper_body",
    "运动长裤": "lower_body",
    "跑步鞋": "footwear",
    "板鞋/休闲鞋": "footwear",
    "运动板鞋": "footwear",
    "其它运动休闲鞋": "footwear",
    "时尚女鞋": "footwear",
    "流行男鞋": "footwear",
    "运动包": "bag",
    "户外背包": "bag",
    "箱包": "bag",
    "双肩包": "bag",
    "单肩/斜挎包": "bag",
}

BODY_ZONE_LABELS_CN: dict[str, str] = {
    "headwear": "帽饰头戴",
    "handwear": "手部穿戴",
    "upper_body": "上装外套",
    "lower_body": "裤装下装",
    "footwear": "鞋履靴款",
    "bag": "箱包背包",
    "object": "静物器物",
}

ORTHOGONAL_DIRECTIONS: list[dict[str, str]] = [
    {"slot": "1", "code": "Dir-1", "name": "痛点实测解救向", "angle": "立足真实通勤/降温/徒步/夜间使用痛点做实测验证"},
    {"slot": "2", "code": "Dir-2", "name": "场景氛围穿搭/陈列向", "angle": "突出真实城市场景/营地/公园松弛氛围与色彩搭配质感"},
    {"slot": "3", "code": "Dir-3", "name": "硬核细节与材质拆解向", "angle": "聚焦版型走线、五金拉链、光学透镜或面料工艺实证"},
    {"slot": "4", "code": "Dir-4", "name": "一物多用与实操技巧向", "angle": "展示多场景切换穿戴、便携收纳或实用操作技巧"},
    {"slot": "5", "code": "Dir-5", "name": "选购对比与规格参考向", "angle": "诚实呈现真实比例尺、上身落位与规格选购参考"},
]

SLOT_FALLBACK_ORDER: dict[str, list[str]] = {
    "FULL_BODY": ["FULL_BODY", "HALF_BODY", "DYNAMIC_SEATED", "DETAIL_POV"],
    "HALF_BODY": ["HALF_BODY", "FULL_BODY", "DYNAMIC_SEATED", "DETAIL_POV"],
    "DYNAMIC_SEATED": ["DYNAMIC_SEATED", "FULL_BODY", "HALF_BODY", "DETAIL_POV"],
    "DETAIL_POV": ["DETAIL_POV", "HALF_BODY", "DYNAMIC_SEATED", "FULL_BODY"],
}

HEADLESS_SHOT_SCALES = {
    "MACRO_DETAIL",
    "LOW_ANGLE_SHOE",
    "HAND_DETAIL",
    "OBJ_HERO",
    "OBJ_HAND",
    "OBJ_SIDE45",
    "OBJ_MACRO",
}
VALID_SHOT_SCALES = {
    "HEAD_CLOSEUP",
    "CHEST_HALF",
    "THREE_QUARTER",
    "FULL_BODY",
    "SEATED_FULL",
    "LOW_ANGLE_SHOE",
    "HAND_DETAIL",
    "MACRO_DETAIL",
    "OBJ_HERO",
    "OBJ_HAND",
    "OBJ_SIDE45",
    "OBJ_MACRO",
}

# 6 大部位域专属 4 镜头构图策略
BODY_ZONE_SHOT_PLANS: dict[str, list[dict[str, Any]]] = {
    "headwear": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "HEAD_CLOSEUP",
            "shot_label": "头肩45°无遮挡封面特写（帽占C位）",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["HEAD_CLOSEUP", "CHEST_HALF"],
            "prefer_unobstructed_face": True,
            "include_persona_ref": True,
            "view_ref": "上半区正面及45°前斜侧帽型主视图",
            "desc": "头肩45°微斜侧封面大特写，双臂自然垂落不举手遮挡面部与帽檐，头戴商品帽饰占据画面视觉中心（C位），完整展现帽冠高度、帽檐弧度与正面刺绣/标识；严禁全身远景首图、严禁截断帽顶、严禁拍鞋",
            "forbidden": "严禁全身远景首图，严禁举手遮挡帽檐或脸部，严禁画面下方出现双脚或鞋子特写",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "CHEST_HALF",
            "shot_label": "胸腰半身手扶帽檐互动",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "THREE_QUARTER", "HEAD_CLOSEUP"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "胸腰半身中景构图（必须取景至腰部附近，完整露出低饱和外套躯干、领口与胸前拉链，景别明显比镜头1更退后拉远），模特单手自然轻扶帽檐形成真实互动，生动展示头围贴合度与穿戴立体感；严禁拍鞋",
            "forbidden": "严禁与镜头1同样裁成头肩大特写，严禁低机位拍摄双脚或鞋子",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身户外氛围穿搭",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["THREE_QUARTER", "SEATED_FULL", "CHEST_HALF", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "七分身（膝上取景，不拍鞋）户外步行或步道驻足中远景抓拍，以低饱和中性素色外套与下装衬托头部商品帽饰，呈现完整户外日常穿搭比例与松弛氛围",
            "forbidden": "禁止脚部鞋履特写抢镜",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "帽冠织纹/刺绣超近微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区帽檐工艺与材质微距框",
            "desc": "超近距紧构图微距实拍（帽冠与帽檐局部占画面60%以上，仅拍额头以上或指尖轻捏针织罗纹/帽檐车线/刺绣织唛局部细节，浅景深虚化背景）；严禁出现半张脸及以下大头照，严禁拍鞋",
            "forbidden": "超近微距严禁拍出半张脸、全脸或肩部以下大头照，严禁拍鞋",
        },
    ],
    "handwear": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身穿搭自然露手套",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区手套正反主视图",
            "desc": "全身自然行走抓拍，双臂舒展微抬清晰露出佩戴后的手套整体搭配效果与腕口利落衔接；双手自然显露严禁插兜",
            "forbidden": "严禁双手插兜遮挡手套",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身抬手整理腕口互动",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY", "CHEST_HALF"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与侧视图",
            "desc": "七分身侧向穿戴实景互动（轻触随身栏杆、整理腕口收口或舒展指背），外套袖口利落露出手套全貌；严禁插兜",
            "forbidden": "严禁双手插兜，严禁拍摄鞋履",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "CHEST_HALF",
            "shot_label": "胸上半身双掌灵活展示",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区手背与掌心视图",
            "desc": "胸上半身正面微斜侧近景实拍，双手自然抬至胸前展示手套五指剪裁灵活性、掌面结构与腕口贴合度；双手完整出镜严禁插兜",
            "forbidden": "严禁双手插兜遮挡手套，严禁拍鞋",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "HAND_DETAIL",
            "shot_label": "手部近景抓握与掌心防滑特写",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["HAND_DETAIL", "MACRO_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区掌心防滑纹与面料微距框",
            "desc": "纯手部超近景特写，自然抓握或灵巧捏合清晰展示掌心防滑压纹、指腹触屏布片、压线做工与腕口罗纹细节；严禁出现人脸与鞋子",
            "forbidden": "纯局部特写严禁画人脸，严禁拍鞋",
        },
    ],
    "upper_body": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身环境穿搭封面",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正视图",
            "desc": "全身自然站走抓拍（从头顶至鞋底完整入画），搭配素净协调的日常下装与鞋履，26mm f/4.0 三分构图自然展现上衣版型与环境空间纵深",
            "forbidden": "严禁特写单拍鞋子而截断上衣",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "CHEST_HALF",
            "shot_label": "半身领口光影近景",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "HEAD_CLOSEUP", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "腰胸以上半身 50mm f/2.2 适度光学背景虚化近景，单手轻整防风立领或门襟拉链，凸显立体领口、拉链质感、压胶接缝与胸前固有标识",
            "forbidden": "严禁向下构图截入膝下鞋子，严禁背景生硬锐化与主体粘连",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "SEATED_FULL",
            "shot_label": "错位机位动态/坐姿全身",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "与镜头1错开机位仰俯角的实景坐姿或大步动态全身抓拍，重点展现屈身活动时的肩背余量、不臃肿剪裁与下摆裤鞋整体呼应",
            "forbidden": "严禁与镜头1采用完全相同的平视站姿机位角度",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "门襟拉链/袖口走线微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区门襟五金与面料纹理框",
            "desc": "近景局部微距实拍（自然裁切至锁骨下方与手部区域），手指轻触或拉动门襟工艺细节、袖口调节袢或面料肌理；严禁拍鞋与多余人脸",
            "forbidden": "纯局部微距严禁画人脸，严禁拍鞋",
        },
    ],
    "lower_body": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身迈步腿型穿搭",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正面裤型主视图",
            "desc": "正面或微侧全身自然行走抓拍，搭配合身日常素色上衣自然露出裤腰，清晰展示裤管垂坠线条、臀胯余量与鞋裤整体比例",
            "forbidden": "上衣不可过长遮盖裤腰与臀线",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "坐姿/倚靠七分垂坠裤型",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["THREE_QUARTER", "SEATED_FULL", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区侧视图与45°前斜侧视图",
            "desc": "实景台阶坐姿屈膝或侧身倚靠七分身抓拍，聚焦腰臀至小腿动态垂坠与膝部立体裁剪活动余量，明显区隔于站立行走",
            "forbidden": "严禁上衣遮挡腰部裤型主视觉",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "CHEST_HALF",
            "shot_label": "腰胯插袋与上身衔接中近景",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区裤腰与前幅版型视图",
            "desc": "腰胯至大腿中上段中近景抓拍（上身自然入画、核心聚焦裤腰头与口袋垂坠），单手自然插袋或轻理腰头，清晰呈现裤腰走线、上衣下装衔接比例与面料垂感；绝不只拍脸不露裤腰",
            "forbidden": "严禁只拍上半张脸而截掉裤腰与裤身",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "裤身面料/门襟缝线微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区腰头抽绳与面料微距框",
            "desc": "3x 极近局部微距实拍（自然裁切聚焦腰头/口袋/裤身局部与手部区域），手指轻触裤腰抽绳、门襟走线或展现面料织纹肌理；严禁出现多余人脸",
            "forbidden": "纯局部微距严禁画人脸",
        },
    ],
    "footwear": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "远景全身动态街拍露鞋",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "远景全身动态行走/街拍构图（从头顶至鞋底100%完整保留，底部留出8%~12%地面空间），自然协调的日常私服完整露出双脚鞋履，直观体现上脚比例与轻快动态",
            "forbidden": "严禁裁切脚踝以下鞋子，严禁过长裤脚遮盖鞋面",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "坐姿/倚靠中景穿搭露鞋互动",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正侧鞋型与鞋底结构图",
            "desc": "实景台阶坐姿斜伸腿或侧身倚靠栏杆/墙面的中景斜侧交互构图（画面向下完整带出整双鞋履与腿部下装穿搭互动，明确区分于站桩行走），展露鞋侧曲线、跟型与松弛上脚状态",
            "forbidden": "严禁截断双脚，严禁拍成不露鞋半身或站桩重复",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "LOW_ANGLE_SHOE",
            "shot_label": "低机位动态前跨拍鞋型轮廓",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["LOW_ANGLE_SHOE", "FULL_BODY"],
            "include_persona_ref": False,
            "view_ref": "上半区左侧0°正视图与45°斜侧鞋型图",
            "desc": "0.7x 低机位贴地平拍或侧身微仰抓拍单脚前跨/侧步动态瞬间（聚焦小腿下段至地面），一前一后错落迈步完整露出一整双鞋的鞋头弧度、侧帮流线与鞋底侧面轮廓；严禁双脚并排僵硬立正",
            "forbidden": "严禁截断双脚或鞋底，严禁双脚并排僵硬立正",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "单只鞋面材质/扣饰/鞋底极近微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区鞋面材质与鞋底纹路微距框",
            "desc": "3x 斜45°极近微距紧构图贴近单只鞋身局部（浅景深虚化背景），高清特写鞋面材质肌理、鞋扣/毛绒/走线工艺与鞋底防滑纹路细节，绝不拍成双脚并排远景重复低机位格",
            "forbidden": "纯鞋履局部微距严禁画人脸，严禁拍成双脚并排立正重复低机位格",
        },
    ],
    "bag": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身自然背负穿搭封面",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正面及前斜侧包型主视图",
            "desc": "全身或七分身自然抓拍，模特自然背负或手提 @图1 主品包具，搭配素净无标日常私服，清晰呈现包身比例、配色与上身效果",
            "forbidden": "严禁将主品配色或Logo印到衣服上，严禁遮挡包体正面",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "侧身随行背负互动",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "CHEST_HALF", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区45°前斜侧包型视图",
            "desc": "迈步或转身瞬间三分构图抓拍，单手轻扶肩带或拎起包柄，真实展现肩带宽度、包身廓形与随身立体感",
            "forbidden": "严禁陪衬衣服出现多余商标或印花",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "CHEST_HALF",
            "shot_label": "中近景随手取物/肩背特写",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "SEATED_FULL", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区包体正面与肩带视图",
            "desc": "胸腰半身或随手坐姿近景抓拍，展现包身开口、肩带调节扣或侧袋收纳感，包体与固有字母清晰可读",
            "forbidden": "严禁把包体文字糊成乱码",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "包面织物五金与肩带微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区包面材质、拉链五金与织带微距框",
            "desc": "近景局部微距实拍（自然聚焦包身局部与手部区域）：手部轻拉包体拉链或轻抚包面材质肌理，清晰呈现织物纹路、五金件、缝线与包面固有标识细节",
            "forbidden": "纯包体局部细节严禁画人脸，严禁拍成卫衣领口",
        },
    ],
    "object": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "OBJ_HERO",
            "shot_label": "户外木桌/石台开箱主视角中景",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["OBJ_HERO", "MACRO_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "上半区左侧0°正视图",
            "desc": "户外木桌或平整灰岩台面环境开箱主视角中景：商品端正稳固摆放在桌面视觉中心（C位），保留周边木纹/岩石台面与远景户外自然环境纵深，完整呈现机身比例、织带/支架配件、开关按键与固有标识，四周留白干净无杂物",
            "forbidden": "严禁出现多余人物全身或无关餐具杂物",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "OBJ_HAND",
            "shot_label": "单手握持与真实点亮实测",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["OBJ_HAND", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "真人自然单手或双手局部入镜握持、拨动开关并真实点亮实测（不露全脸、零多余饰品），柔和光束真实照亮前方桌面或户外地面石阶，直观体现掌心握感尺度对比与照明光斑效果（环境保持通透不黑糊）",
            "forbidden": "严禁出现无关人体模特全身摆拍，严禁黑糊死黑背景",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "OBJ_SIDE45",
            "shot_label": "45°~60°大侧角/高俯拍挂载场景",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["OBJ_SIDE45", "THREE_QUARTER"],
            "include_persona_ref": False,
            "view_ref": "上半区45°前斜侧视图",
            "desc": "45°~60°大侧角或高角度俯拍生活挂载场景构图（明显切换机位与陪衬物）：将商品实际佩戴或挂载在户外双肩背包织带、登山帽檐、骑行头盔或登山杖旁，清晰展示侧面翻转调节卡扣、散热结构、织带穿插方式与充电接口",
            "forbidden": "严禁与镜头1一样正面平视空摆在木桌中央，严禁虚构不存在的背面结构",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "OBJ_MACRO",
            "shot_label": "光学透镜/开关红按键超近微距（占75%+）",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["OBJ_MACRO", "MACRO_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区微距材质与接口框",
            "desc": "超近景微距紧构图（商品主体核心局部占满画面75%以上，浅景深大光圈虚化远景）：贴近特写电源开关按键、中央光学透镜灯杯与侧翼LED蜂窝灯珠纹理、金属阳极磨砂壳体及防水密封胶圈细节，质感锐利通透",
            "forbidden": "严禁拍成中景桌面照，严禁画人脸或文字水印",
        },
    ],
}

# 上装 / 下装多套跨槽位景别节奏模板（按 slot_idx 轮转，释放 FULL_BODY 与 THREE_QUARTER 大池并发防止小桶垄断）
_UPPER_BODY_RHYTHM_SPECS: list[list[dict[str, Any]]] = [
    # 节奏 0：经典全能 [FULL_BODY, CHEST_HALF, SEATED_FULL(无座退FULL_BODY), MACRO_DETAIL]
    BODY_ZONE_SHOT_PLANS["upper_body"],
    # 节奏 1：街拍松弛 [FULL_BODY, THREE_QUARTER, FULL_BODY(动态/走姿), CHEST_HALF]
    [
        BODY_ZONE_SHOT_PLANS["upper_body"][0],
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身三分穿搭侧斜",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY", "CHEST_HALF"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "七分身至膝上中景三分构图抓拍（1.5x 焦段），展现上衣下摆长度与腰胯自然过渡比例",
            "forbidden": "严禁与镜头1采用完全相同的远景正面站姿",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "FULL_BODY",
            "shot_label": "错位机位动态/行走全身",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "SEATED_FULL", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "全身实景穿搭抓拍，人物左右朝向、步态重心与四肢落位严格贴合该镜参考线稿，展现衣摆自然垂坠感",
            "forbidden": "严禁与镜头1采用完全相同的正面静态站姿",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "CHEST_HALF",
            "shot_label": "胸上近景领襟互动特写",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "MACRO_DETAIL", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区门襟领口近景框",
            "desc": "腰胸以上半身 50mm f/2.2 适度虚化近景，手部自然理袖/轻触领襟，清晰呈现前幅剪裁与面料织纹",
            "forbidden": "严禁向下构图截入膝下鞋子",
        },
    ],
    # 节奏 2：版型实测 [THREE_QUARTER, FULL_BODY, CHEST_HALF, MACRO_DETAIL]
    [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身核心版型封面",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正视图",
            "desc": "七分身中近景实拍封面（聚焦肩线、胸前标识与衣长版型），35mm 自然三分构图兼顾环境氛围",
            "forbidden": "严禁人物过小导致衣身结构糊成一团",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身搭配比例实证",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "SEATED_FULL"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "完整全身穿搭比例实拍，从头顶至鞋履完整入画，展现上衣配搭下装与鞋履的整体显瘦显高比例",
            "forbidden": "严禁截断双脚或头顶贴边",
        },
        BODY_ZONE_SHOT_PLANS["upper_body"][1],
        BODY_ZONE_SHOT_PLANS["upper_body"][3],
    ],
    # 节奏 3：氛围穿搭 [FULL_BODY, CHEST_HALF, FULL_BODY(倚靠/环境互动), THREE_QUARTER]
    [
        BODY_ZONE_SHOT_PLANS["upper_body"][0],
        BODY_ZONE_SHOT_PLANS["upper_body"][1],
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "FULL_BODY",
            "shot_label": "环境互动/微仰松弛全身",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "SEATED_FULL", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "全身实景自然抓拍，躯干朝向与四肢手部姿态严格贴合该镜参考线稿，呈现松弛舒展的上身状态",
            "forbidden": "严禁与镜头1完全同角度站立",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身细节收尾近景",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"],
            "include_persona_ref": True,
            "view_ref": "上半区前斜侧细节框",
            "desc": "七分身至腰胯中近景收尾抓拍，聚焦门襟走线、口袋与衣身面料肌理层次",
            "forbidden": "严禁退回远景小人",
        },
    ],
]

_LOWER_BODY_RHYTHM_SPECS: list[list[dict[str, Any]]] = [
    BODY_ZONE_SHOT_PLANS["lower_body"],
    [
        BODY_ZONE_SHOT_PLANS["lower_body"][0],
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "FULL_BODY",
            "shot_label": "迈步侧斜全身腿型",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区侧视图与45°前斜侧视图",
            "desc": "全身实景腿型穿搭抓拍，人物朝向与双腿步态严格贴合该镜参考线稿，展现裤腿自然垂坠比例",
            "forbidden": "严禁上衣遮挡裤腰主视觉",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身腰臀膝部裁剪",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "SEATED_FULL", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "七分身聚焦腰头至小腿中段，真实检验臀胯余量、侧袋结构与膝部立体剪裁",
            "forbidden": "严禁上衣过长盖住裤腰",
        },
        BODY_ZONE_SHOT_PLANS["lower_body"][3],
    ],
    [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分身裤型版型封面",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正面裤型主视图",
            "desc": "七分身聚焦裤腰至脚踝上方版型主视觉，搭配合身日常素色上衣自然露腰线",
            "forbidden": "严禁上衣遮挡裤腰",
        },
        BODY_ZONE_SHOT_PLANS["lower_body"][0],
        BODY_ZONE_SHOT_PLANS["lower_body"][1],
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "SEATED_FULL",
            "shot_label": "坐姿屈膝裤型弹力实测",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "MACRO_DETAIL", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "下半区腰头裤脚细节框",
            "desc": "实景坐姿屈膝斜伸腿（无座椅时改为大步跨迈），展现膝部不紧绷活动量与裤脚贴鞋比例",
            "forbidden": "不可截断裤脚",
        },
    ],
]


def _build_dynamic_shot_candidates(body_zone: str, env_has_seating: bool) -> list[dict[str, Any]]:
    """构造按部位分类的 4 选 4 严苛零重复景别池（3 个互异出镜格 + 1 个极近微距格），由调用方按 seed 随机打乱顺序。"""
    bz = str(body_zone or "upper_body").strip().lower()
    if bz == "object":
        return list(BODY_ZONE_SHOT_PLANS["object"])
    if bz == "footwear":
        return [
            {
                "shot_scale": "FULL_BODY",
                "shot_label": "远景全身动态街拍露鞋",
                "pose_slot": "FULL_BODY",
                "preferred_scales": ["FULL_BODY"],
                "include_persona_ref": True,
                "view_ref": "上半区正视图与45°前斜侧视图",
                "desc": "远景全身动态街拍/行走构图（头顶至鞋底100%完整入画，底部留足地面空间），自然协调的日常私服露出完整双脚鞋履，直观体现上脚身形比例与轻快步态",
                "forbidden": "严禁裁切脚踝以下鞋子，严禁裤脚/裙摆遮盖鞋面",
            },
            {
                "shot_scale": "THREE_QUARTER",
                "shot_label": "坐姿台阶中景穿搭露鞋互动" if env_has_seating else "侧倚墙柱中景交互露鞋",
                "pose_slot": "DYNAMIC_SEATED" if env_has_seating else "FULL_BODY",
                "preferred_scales": ["SEATED_FULL", "THREE_QUARTER", "FULL_BODY"] if env_has_seating else ["THREE_QUARTER", "FULL_BODY"],
                "include_persona_ref": True,
                "view_ref": "上半区正侧鞋型与鞋底结构图",
                "desc": (
                    "实景台阶坐姿一脚稳踩、另一脚斜侧前伸的中景交互构图（画面向下完整带出整双鞋履与腿部下装穿搭互动，彻底区别于站桩行走）"
                    if env_has_seating
                    else "侧身轻倚墙面/廊柱且一脚自然微前点地或错步交互的中景斜侧构图（画面向下完整带出整双鞋履与下装互动，彻底区别于远景站桩行走）"
                ),
                "forbidden": "严禁截断双脚，严禁拍成不露鞋半身或站桩重复",
            },
            {
                "shot_scale": "LOW_ANGLE_SHOE",
                "shot_label": "低机位动态前跨拍鞋型轮廓",
                "pose_slot": "DETAIL_POV",
                "preferred_scales": ["LOW_ANGLE_SHOE", "FULL_BODY"],
                "include_persona_ref": False,
                "view_ref": "上半区正视图与45°斜侧鞋型图",
                "desc": "0.7x 低机位贴地平拍或侧身微仰抓拍单脚前跨/侧步动态瞬间（聚焦小腿下段至地面），一前一后错落迈步完整露出一整双鞋的鞋头弧度、侧帮流线与鞋底轮廓；严禁双脚并排立正",
                "forbidden": "严禁截断双脚或鞋底，严禁双脚并排僵硬立正",
            },
            {
                "shot_scale": "MACRO_DETAIL",
                "shot_label": "单只鞋面材质/扣饰/鞋底极近微距",
                "pose_slot": "DETAIL_POV",
                "preferred_scales": ["MACRO_DETAIL"],
                "include_persona_ref": False,
                "view_ref": "下半区鞋面材质与鞋底纹路微距框",
                "desc": "3x 斜45°极近微距贴近单只鞋面材质、鞋扣/毛绒/走线与鞋底纹路局部工艺（浅景深虚化背景），绝不拍成双脚并排立正重复低机位格",
                "forbidden": "纯鞋履局部微距严禁画人脸，严禁拍成双脚并排立正重复低机位格",
            },
        ]
    if bz == "bag":
        return [
            {
                "shot_scale": "FULL_BODY",
                "shot_label": "全身自然背负穿搭抓拍",
                "pose_slot": "FULL_BODY",
                "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
                "include_persona_ref": True,
                "view_ref": "上半区正面及前斜侧包型主视图",
                "desc": "全身自然行走或驻足抓拍，素人自然背负或手提 @图1 主品包具，完整呈现包型比例、背负落位与真实日常状态",
                "forbidden": "严禁把主品配色或Logo印染到衣服上，严禁遮挡包体",
            },
            {
                "shot_scale": "THREE_QUARTER",
                "shot_label": "坐姿随身置包中景" if env_has_seating else "七分身侧向随行背包",
                "pose_slot": "DYNAMIC_SEATED" if env_has_seating else "HALF_BODY",
                "preferred_scales": ["SEATED_FULL", "THREE_QUARTER", "FULL_BODY"] if env_has_seating else ["THREE_QUARTER", "FULL_BODY", "CHEST_HALF"],
                "include_persona_ref": True,
                "view_ref": "上半区45°前斜侧包型视图",
                "desc": (
                    "实景台阶或木椅旁松弛落座中景，包具自然置于身侧或轻搭膝旁展现立挺轮廓与通勤容积"
                    if env_has_seating
                    else "三分之四身微侧随手抓拍，展现包体侧面厚度、肩带顺滑贴合度与行走间松弛氛围"
                ),
                "forbidden": "严禁衣服胸口出现主品文字或Logo，严禁包体消失",
            },
            {
                "shot_scale": "CHEST_HALF",
                "shot_label": "半身轻扶肩带/拎包互动",
                "pose_slot": "HALF_BODY",
                "preferred_scales": ["CHEST_HALF", "THREE_QUARTER"],
                "include_persona_ref": True,
                "view_ref": "上半区包体正面与肩带视图",
                "desc": "胸腰半身近景抓拍，单手自然轻扶肩带或手拎包柄，清晰展示包体正面轮廓、拉链袋口与固有字母标",
                "forbidden": "严禁把包体固有字母糊成乱码",
            },
            {
                "shot_scale": "MACRO_DETAIL",
                "shot_label": "包面面料织纹与五金Logo微距",
                "pose_slot": "DETAIL_POV",
                "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
                "include_persona_ref": False,
                "view_ref": "下半区包面材质与工艺微距框",
                "desc": "3x 贴近包身局部微距实拍：手指轻触包面织物/皮质肌理、拉链五金、缝线走线与包体固有标识细节",
                "forbidden": "纯局部特写严禁画人脸，严禁拍成卫衣领口",
            },
        ]
    if bz == "lower_body":
        return [
            {
                "shot_scale": "FULL_BODY",
                "shot_label": "全身迈步动态腿型抓拍",
                "pose_slot": "FULL_BODY",
                "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
                "include_persona_ref": True,
                "view_ref": "上半区左侧0°正面裤型主视图",
                "desc": "正面或微侧全身自然行走抓拍，搭配合身日常素色上衣自然露出裤腰线，清晰展示裤管垂坠线条与腿部整体比例",
                "forbidden": "上衣不可过长完全盖住裤腰",
            },
            {
                "shot_scale": "THREE_QUARTER",
                "shot_label": "坐姿屈膝七分垂坠裤型" if env_has_seating else "侧倚七分垂坠裤型抓拍",
                "pose_slot": "DYNAMIC_SEATED" if env_has_seating else "HALF_BODY",
                "preferred_scales": ["SEATED_FULL", "THREE_QUARTER", "FULL_BODY"] if env_has_seating else ["THREE_QUARTER", "FULL_BODY"],
                "include_persona_ref": True,
                "view_ref": "上半区侧视图与45°前斜侧视图",
                "desc": (
                    "实景台阶自然坐姿屈膝斜伸腿七分构图，真实检验裤腰弹力贴合度与坐下后膝部立体活动余量，区别于站立行走"
                    if env_has_seating
                    else "七分身侧身倚靠栏杆/墙面且前腿微曲放松站姿，清晰展现臀胯余量、膝部立体裁剪与垂顺裤管线条"
                ),
                "forbidden": "严禁上衣遮挡裤腰主视觉",
            },
            {
                "shot_scale": "CHEST_HALF",
                "shot_label": "腰胯插袋与上身衔接中近景",
                "pose_slot": "HALF_BODY",
                "preferred_scales": ["CHEST_HALF", "THREE_QUARTER", "FULL_BODY"],
                "include_persona_ref": True,
                "view_ref": "上半区裤腰与前幅版型视图",
                "desc": "腰胯/上身至大腿中上段中近景抓拍（上身自然入画、核心聚焦裤腰头衔接与插袋手势），单手插袋或轻理腰头走线展现裤身垂坠质感；绝不只拍脸不露裤腰",
                "forbidden": "严禁只拍脸而截掉裤腰与裤身",
            },
            {
                "shot_scale": "MACRO_DETAIL",
                "shot_label": "裤身面料/门襟缝线极近微距",
                "pose_slot": "DETAIL_POV",
                "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
                "include_persona_ref": False,
                "view_ref": "下半区腰头抽绳与面料微距框",
                "desc": "3x 近景局部微距实拍（自然裁切聚焦裤腰抽绳、门襟走线或面料织纹与手部区域），清晰展现织物肌理与缝线工艺",
                "forbidden": "纯局部微距严禁画人脸",
            },
        ]
    if bz in ("headwear", "handwear"):
        return list(BODY_ZONE_SHOT_PLANS.get(bz) or BODY_ZONE_SHOT_PLANS["upper_body"])
    # upper_body 4 选 4 严苛互异池（FULL_BODY + THREE_QUARTER + CHEST_HALF + MACRO_DETAIL）
    return [
        {
            "shot_scale": "FULL_BODY",
            "shot_label": "全身日常漫步穿搭抓拍",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正视图",
            "desc": "全身自然行走抓拍（从头顶至鞋底完整入画），搭配素净协调的日常私服，三分构图展现整体穿衣比例与空间氛围",
            "forbidden": "严禁特写单拍鞋子而截断上衣",
        },
        {
            "shot_scale": "THREE_QUARTER",
            "shot_label": "坐姿/倚靠七分身随性中景" if env_has_seating else "七分身侧身倚靠随拍中景",
            "pose_slot": "DYNAMIC_SEATED" if env_has_seating else "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "SEATED_FULL", "FULL_BODY"] if env_has_seating else ["THREE_QUARTER", "FULL_BODY", "CHEST_HALF"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": (
                "实景台阶坐姿或侧身轻倚七分身中景抓拍，展现衣长下摆、肩背余量与松弛不臃肿轮廓"
                if env_has_seating
                else "七分身至膝上侧身倚靠或转身中景抓拍，展现衣长下摆、肩线落位与生活松弛感"
            ),
            "forbidden": "严禁同帖多格重复正面站桩姿势",
        },
        {
            "shot_scale": "CHEST_HALF",
            "shot_label": "半身领口/袖口互动近景",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "HEAD_CLOSEUP", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "腰胸以上半身 50mm 适度虚化近景抓拍，单手微理衣领或袖口，凸显领口剪裁、面料垂坠纹理与前幅细节",
            "forbidden": "严禁向下构图截入膝下鞋子",
        },
        {
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "衣领拉链/袖口面料极近微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区门襟五金与面料纹理框",
            "desc": "3x 近景局部微距实拍（自然裁切至锁骨下方与手部区域），手指轻触或整理袖口/衣襟/面料纹理工艺细节",
            "forbidden": "纯局部微距严禁画人脸，严禁拍鞋",
        },
    ]


def resolve_body_zone_shot_specs(
    body_zone: str,
    slot_idx: int,
    env_has_seating: bool = True,
    seed_int: int = 0,
    randomize_order: bool = True,
) -> list[dict[str, Any]]:
    """按部位域抽取 4 格镜头：强制全部穿戴品类 4 格 shot_scale 4 选 4 零重复，grid 模式按 seed 随机打乱顺序。"""
    bz = str(body_zone or "upper_body").strip().lower()
    if bz == "object" or not randomize_order:
        plans = BODY_ZONE_SHOT_PLANS.get(bz, BODY_ZONE_SHOT_PLANS["upper_body"])
        if isinstance(plans, list) and plans and isinstance(plans[0], list):
            raw_specs = [dict(x) for x in plans[slot_idx % len(plans)]]
        else:
            raw_specs = [dict(x) for x in plans]
    else:
        pool = _build_dynamic_shot_candidates(bz, env_has_seating=env_has_seating)
        rng = random.Random(int(seed_int or 0) * 1009 + int(slot_idx or 0) * 131 + len(bz) * 17)
        # 1) 严格 4 选 4 互异景别采样（首图优先非纯微距格，随后按唯一 shot_scale 补足至 4 格）
        lead_cands = [c for c in pool if str(c.get("shot_scale") or "").upper() not in ("MACRO_DETAIL", "HAND_DETAIL")] or pool
        first_pick = dict(rng.choice(lead_cands))
        picked_list: list[dict[str, Any]] = [first_pick]
        used_scales: set[str] = {str(first_pick.get("shot_scale") or "").upper()}
        used_labels: set[str] = {str(first_pick.get("shot_label") or "")}

        remaining = [c for c in pool if str(c.get("shot_label") or "") not in used_labels]
        rng.shuffle(remaining)
        for c in remaining:
            if len(picked_list) >= 4:
                break
            sc = str(c.get("shot_scale") or "").upper()
            if sc not in used_scales:
                picked_list.append(dict(c))
                used_scales.add(sc)
                used_labels.add(str(c.get("shot_label") or ""))
        for c in remaining:
            if len(picked_list) >= 4:
                break
            if str(c.get("shot_label") or "") not in used_labels:
                picked_list.append(dict(c))
                used_labels.add(str(c.get("shot_label") or ""))
        while len(picked_list) < 4:
            picked_list.append(dict(pool[len(picked_list) % len(pool)]))

        # 2) 按 seed 随机打乱 4 格排布（确保首图仍为非微距主体格，其余 3 格充分随机打散）
        if bz != "headwear" and len(picked_list) == 4:
            head_ok = [idx_p for idx_p, item_p in enumerate(picked_list) if str(item_p.get("shot_scale") or "").upper() not in ("MACRO_DETAIL", "HAND_DETAIL")]
            if head_ok:
                chosen_lead_idx = rng.choice(head_ok)
                if chosen_lead_idx != 0:
                    picked_list[0], picked_list[chosen_lead_idx] = picked_list[chosen_lead_idx], picked_list[0]
            tail = picked_list[1:]
            rng.shuffle(tail)
            picked_list = [picked_list[0]] + tail
        raw_specs = picked_list

    resolved: list[dict[str, Any]] = []
    seen_scales: set[str] = set()
    for idx, item in enumerate(raw_specs[:4]):
        cp = dict(item)
        cp["shot_index"] = idx + 1
        cp["shot"] = f"P{idx + 1}"
        sc_now = str(cp.get("shot_scale") or "").upper()
        if (not env_has_seating) and sc_now == "SEATED_FULL":
            # 无座退化时优先挑选尚未占用的互异景别（如 THREE_QUARTER），严禁撞出重复 FULL_BODY
            fallback_order = ["THREE_QUARTER", "CHEST_HALF", "FULL_BODY"]
            sc_now = next((cand for cand in fallback_order if cand not in seen_scales), "THREE_QUARTER")
            cp["shot_scale"] = sc_now
            cp["preferred_scales"] = [
                sc for sc in (cp.get("preferred_scales") or []) if sc != "SEATED_FULL"
            ] or [sc_now, "FULL_BODY"]
            if cp.get("pose_slot") == "DYNAMIC_SEATED":
                cp["pose_slot"] = "FULL_BODY"
        seen_scales.add(sc_now)
        resolved.append(cp)

    # 硬兜底：若穿戴类仍存在任何重复 shot_scale，自动替换为当前部位未使用的合法景别，确保 dup_scale == 0
    if bz != "object" and len(resolved) == 4:
        zone_legal_scales: dict[str, list[str]] = {
            "footwear": ["FULL_BODY", "THREE_QUARTER", "LOW_ANGLE_SHOE", "MACRO_DETAIL"],
            "lower_body": ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"],
            "upper_body": ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"],
            "bag": ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"],
            "headwear": ["HEAD_CLOSEUP", "CHEST_HALF", "THREE_QUARTER", "MACRO_DETAIL"],
            "handwear": ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "HAND_DETAIL"],
        }
        legal = zone_legal_scales.get(bz, ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"])
        used_final: set[str] = set()
        for cp in resolved:
            sc_f = str(cp.get("shot_scale") or "").upper()
            if sc_f in used_final:
                alt = next((cand for cand in legal if cand not in used_final), sc_f)
                cp["shot_scale"] = alt
                cp["include_persona_ref"] = alt not in HEADLESS_SHOT_SCALES
                sc_f = alt
            used_final.add(sc_f)
    return resolved

DEFAULT_ZONE_COLOR_OVERRIDES: dict[str, dict[str, dict[str, str]]] = {
    "dark_tone": {
        "headwear": {
            "outerwear_hex": "#DEDAD2",
            "outerwear_desc": "浅燕麦/暖灰哑光无标休闲外套，干净留出帽檐轮廓不混色",
            "inner_layer_hex": "#F7F6F2",
            "inner_layer_desc": "纯白高支圆领打底提亮面颊与下颌光影",
            "secondary_garment_hex": "#8D9196",
            "secondary_garment_desc": "低饱和中灰直筒休闲长裤",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "灰白极简无标鞋款",
            "background_hex": "#D6D5D0",
            "background_desc": "干净浅灰建筑墙面与柔和漫射天光，突出深色帽型纹理",
        },
        "handwear": {
            "outerwear_hex": "#D5D7D4",
            "outerwear_desc": "浅水泥灰/浅卡其无标冲锋衣或休闲外套（袖口利落露出手套腕口）",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "洁白基础打底",
            "secondary_garment_hex": "#6E7378",
            "secondary_garment_desc": "炭灰无标休闲长裤",
            "footwear_hex": "#C8C6C0",
            "footwear_desc": "低饱和灰白休闲鞋",
            "background_hex": "#CFCFC9",
            "background_desc": "户外浅石板/低饱和水泥背景，清晰凸显深色手套指节与掌心防滑纹",
        },
        "upper_body": {
            "outerwear_hex": "#2A2C30",
            "outerwear_desc": "主品本身为上装外套，严禁额外叠穿其他外套覆盖主品",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "纯棉洁白微露领口/下摆 1.5cm 破黑提亮",
            "secondary_garment_hex": "#E3DDD3",
            "secondary_garment_desc": "燕麦米杏或浅水泥灰无标直筒下装",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "灰白无标基础休闲鞋",
            "background_hex": "#D4D3CE",
            "background_desc": "浅灰水刷石墙面与明亮自然天光，保证暗部剪裁清晰不糊",
        },
        "lower_body": {
            "outerwear_hex": "#E4E1DA",
            "outerwear_desc": "低饱和素色无标日常上装（不遮盖裤腰，严禁奇装异服）",
            "inner_layer_hex": "#F7F7F5",
            "inner_layer_desc": "极简素净内搭",
            "secondary_garment_hex": "#E4E1DA",
            "secondary_garment_desc": "浅中性色日常上装配搭深色主品长裤",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "低饱和素色日常鞋履",
            "background_hex": "#D2D1CC",
            "background_desc": "日常街景地面与自然光，凸显深色裤腿垂坠线条",
        },
        "bag": {
            "outerwear_hex": "#E4E1DA",
            "outerwear_desc": "低饱和纯素无标日常上衣（严禁印染主品配色或Logo）",
            "inner_layer_hex": "#F7F7F5",
            "inner_layer_desc": "纯素日常打底",
            "secondary_garment_hex": "#6E7378",
            "secondary_garment_desc": "素净无标日常下装",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "素净日常鞋履",
            "background_hex": "#D2D1CC",
            "background_desc": "日常街景/室内自然光背景，突出包体造型与质感",
        },
        "footwear": {
            "outerwear_hex": "#DCDAD4",
            "outerwear_desc": "低饱和纯素日常上装，整体简洁不抢鞋履视线",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "素净基础内搭",
            "secondary_garment_hex": "#C7C3BA",
            "secondary_garment_desc": "素净日常下装（裤脚或裙摆自然露出完整鞋面）",
            "footwear_hex": "#F2F2EE",
            "footwear_desc": "协调素净鞋袜衬托深色主品鞋履",
            "background_hex": "#CECCC6",
            "background_desc": "干净日常路面与自然光，与深色鞋面形成清晰轮廓",
        },
        "object": {
            "outerwear_hex": "#D4D3CE",
            "outerwear_desc": "无",
            "inner_layer_hex": "#D4D3CE",
            "inner_layer_desc": "无",
            "secondary_garment_hex": "#BEB9AF",
            "secondary_garment_desc": "浅橡木/浅花岗岩低饱和桌面材质衬托深色器物壳体",
            "footwear_hex": "#D4D3CE",
            "footwear_desc": "无",
            "background_hex": "#C8C6C0",
            "background_desc": "清透自然漫射光下的浅石材/浅木纹真实场景背景，严禁死黑背景",
        },
    },
    "light_white": {
        "headwear": {
            "outerwear_hex": "#424952",
            "outerwear_desc": "深炭灰或深藏青哑光无标外套，稳重衬托浅白/米白帽饰轮廓",
            "inner_layer_hex": "#33383E",
            "inner_layer_desc": "深灰基础打底避免浅色帽饰与上衣融成一片",
            "secondary_garment_hex": "#3B4958",
            "secondary_garment_desc": "深丹宁蓝无标直筒长裤",
            "footwear_hex": "#2A2C2E",
            "footwear_desc": "深色极简鞋履",
            "background_hex": "#7D7F7C",
            "background_desc": "中深灰树影步道或绿植暗调背景，保证浅色帽檐边缘锐利不发白",
        },
        "handwear": {
            "outerwear_hex": "#3E464E",
            "outerwear_desc": "深石板灰/深军绿哑光无标外套（凸显浅色手套廓形）",
            "inner_layer_hex": "#34393E",
            "inner_layer_desc": "深炭灰打底",
            "secondary_garment_hex": "#2F353B",
            "secondary_garment_desc": "深灰无标休闲长裤",
            "footwear_hex": "#2A2C2E",
            "footwear_desc": "深色鞋履",
            "background_hex": "#7A7E7B",
            "background_desc": "中灰岩石步道或深绿林间背景，衬托浅色手部面料肌理",
        },
        "upper_body": {
            "outerwear_hex": "#E8E6E0",
            "outerwear_desc": "主品本身为浅色上装，严禁额外叠穿其他外套覆盖主品",
            "inner_layer_hex": "#3B4248",
            "inner_layer_desc": "深炭灰打底做层次过渡",
            "secondary_garment_hex": "#3B4958",
            "secondary_garment_desc": "复古深丹宁蓝或深咖灰无标垂坠长裤压重",
            "footwear_hex": "#2A2C2E",
            "footwear_desc": "深色稳重鞋履锚定地面",
            "background_hex": "#7D7F7C",
            "background_desc": "树影斑驳的中灰砖步道与深绿植背景，衬托浅色轮廓不发白过曝",
        },
        "lower_body": {
            "outerwear_hex": "#3B4248",
            "outerwear_desc": "深炭灰或深藏青哑光无标夹克/卫衣，上深下浅拉长比例",
            "inner_layer_hex": "#2D3238",
            "inner_layer_desc": "深色极简内搭",
            "secondary_garment_hex": "#3B4248",
            "secondary_garment_desc": "深色上装衬托浅色主品长裤",
            "footwear_hex": "#2A2C2E",
            "footwear_desc": "深炭灰稳重休闲鞋压住浅色裤脚",
            "background_hex": "#7D7F7C",
            "background_desc": "中深灰石板地面与树影，清晰展现浅色裤管褶皱层次",
        },
        "footwear": {
            "outerwear_hex": "#454A50",
            "outerwear_desc": "深炭灰无标休闲上装平衡视觉重心",
            "inner_layer_hex": "#383D42",
            "inner_layer_desc": "深灰基础打底",
            "secondary_garment_hex": "#3B4958",
            "secondary_garment_desc": "深丹宁蓝或深炭灰无标九分裤（利落露踝，衬托浅色鞋面）",
            "footwear_hex": "#3B4248",
            "footwear_desc": "中深灰极简无标袜口衬托浅白主品鞋款",
            "background_hex": "#7A7C78",
            "background_desc": "中深灰柏油/深石板路面，反衬浅色鞋身与白色大底不融色",
        },
        "object": {
            "outerwear_hex": "#7D7F7C",
            "outerwear_desc": "无",
            "inner_layer_hex": "#7D7F7C",
            "inner_layer_desc": "无",
            "secondary_garment_hex": "#5C5852",
            "secondary_garment_desc": "深胡桃木或中深灰花岗岩桌面衬托浅白色器物",
            "footwear_hex": "#7D7F7C",
            "footwear_desc": "无",
            "background_hex": "#767975",
            "background_desc": "中灰自然光环境背景，避免浅色器物高光过曝",
        },
    },
    "vivid_accent": {
        "headwear": {
            "outerwear_hex": "#2E3136",
            "outerwear_desc": "纯黑或炭灰无彩色哑光外套（零撞色印花），锁定亮色帽饰为唯一C位焦点",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "无彩色纯白基础打底",
            "secondary_garment_hex": "#4A4D52",
            "secondary_garment_desc": "无彩色中灰直筒裤",
            "footwear_hex": "#E8E8E4",
            "footwear_desc": "黑白灰基础休闲鞋",
            "background_hex": "#CFCFC9",
            "background_desc": "低饱和极简水泥灰墙面，严禁杂乱霓虹或同色背景",
        },
        "handwear": {
            "outerwear_hex": "#2F3237",
            "outerwear_desc": "炭灰/纯黑无标冲锋衣或运动夹克（无彩色衬托亮色手套）",
            "inner_layer_hex": "#FFFFFF",
            "inner_layer_desc": "纯白基础打底",
            "secondary_garment_hex": "#3B3E42",
            "secondary_garment_desc": "深灰无标运动长裤",
            "footwear_hex": "#E8E8E4",
            "footwear_desc": "极简黑白灰鞋款",
            "background_hex": "#C8C9C5",
            "background_desc": "中性冷灰户外石面背景，高保真还原亮色手套饱和度",
        },
        "upper_body": {
            "outerwear_hex": "#C84B31",
            "outerwear_desc": "主品本身为亮色/拼色上装，严禁额外叠穿其他外套覆盖主品",
            "inner_layer_hex": "#FFFFFF",
            "inner_layer_desc": "无彩色纯白基础内搭（饱和度<8%）",
            "secondary_garment_hex": "#2B2D30",
            "secondary_garment_desc": "无彩色纯黑/炭灰/浅灰基础无标下装，锁死唯一视觉焦点",
            "footwear_hex": "#F0EFEA",
            "footwear_desc": "极简黑白灰鞋款不抢主品风头",
            "background_hex": "#CFCFC9",
            "background_desc": "低饱和极简水泥灰街景墙面",
        },
        "lower_body": {
            "outerwear_hex": "#2E3136",
            "outerwear_desc": "无彩色纯黑/炭灰极简上装，压住亮色裤装",
            "inner_layer_hex": "#FFFFFF",
            "inner_layer_desc": "纯白微露下摆提亮腰线",
            "secondary_garment_hex": "#2E3136",
            "secondary_garment_desc": "无彩色上装衬托亮色主品裤装",
            "footwear_hex": "#F0EFEA",
            "footwear_desc": "纯白/浅灰极简运动鞋收尾",
            "background_hex": "#CFCFC9",
            "background_desc": "低饱和极简灰白地面与墙面",
        },
        "footwear": {
            "outerwear_hex": "#3B3E42",
            "outerwear_desc": "炭灰无彩色极简上装",
            "inner_layer_hex": "#FFFFFF",
            "inner_layer_desc": "纯白圆领打底",
            "secondary_garment_hex": "#2B2D30",
            "secondary_garment_desc": "无彩色纯黑/深灰利落无标长裤，零抢戏凸显亮色主品鞋履",
            "footwear_hex": "#F5F5F3",
            "footwear_desc": "纯白极简无标棉袜隔离裤脚与亮色鞋口",
            "background_hex": "#C8C8C3",
            "background_desc": "浅灰中性水泥路面，真实还原鞋面亮色与拼色细节",
        },
        "object": {
            "outerwear_hex": "#CFCFC9",
            "outerwear_desc": "无",
            "inner_layer_hex": "#CFCFC9",
            "inner_layer_desc": "无",
            "secondary_garment_hex": "#B4B4AE",
            "secondary_garment_desc": "极简无彩色水泥灰或哑光浅石桌面",
            "footwear_hex": "#CFCFC9",
            "footwear_desc": "无",
            "background_hex": "#C5C6C1",
            "background_desc": "低饱和中性灰背景，绝不偏色",
        },
    },
    "earth_neutral": {
        "headwear": {
            "outerwear_hex": "#3B4045",
            "outerwear_desc": "深炭灰或深海蓝无标外套，与卡其/军绿帽饰拉出清晰色温对比",
            "inner_layer_hex": "#F7F5EE",
            "inner_layer_desc": "暖米白基础打底柔化面部肤色",
            "secondary_garment_hex": "#454A4F",
            "secondary_garment_desc": "深水洗丹宁或炭黑无标长裤",
            "footwear_hex": "#D5CEC2",
            "footwear_desc": "米灰极简鞋履",
            "background_hex": "#C8C6BE",
            "background_desc": "干净户外浅石阶或街角建筑墙面，不与大地色帽饰混色",
        },
        "handwear": {
            "outerwear_hex": "#3A3F44",
            "outerwear_desc": "深炭灰/深海蓝无标冲锋衣，突出大地色手套质感",
            "inner_layer_hex": "#F7F5EE",
            "inner_layer_desc": "暖米白基础打底",
            "secondary_garment_hex": "#2D3136",
            "secondary_garment_desc": "黑色无标户外裤",
            "footwear_hex": "#D5CEC2",
            "footwear_desc": "米灰休闲鞋",
            "background_hex": "#C4C2BA",
            "background_desc": "浅灰石阶或青苔岩壁外景，清晰衬托卡其/军绿手部织物",
        },
        "upper_body": {
            "outerwear_hex": "#8B7B65",
            "outerwear_desc": "主品本身为大地色上装，严禁额外叠穿其他外套覆盖主品",
            "inner_layer_hex": "#F7F5EE",
            "inner_layer_desc": "暖米白纯色基础打底",
            "secondary_garment_hex": "#454A4F",
            "secondary_garment_desc": "炭黑或深水洗丹宁无标阔腿裤",
            "footwear_hex": "#D5CEC2",
            "footwear_desc": "米灰复古休闲鞋呼应色温",
            "background_hex": "#C8C6BE",
            "background_desc": "干净户外浅石阶、暖阳街角或郊野砂石步道",
        },
        "lower_body": {
            "outerwear_hex": "#F2EFE7",
            "outerwear_desc": "暖米白或深炭灰哑光无标短款外套，不遮挡卡其/军绿裤腰",
            "inner_layer_hex": "#FFFFFF",
            "inner_layer_desc": "洁白圆领打底",
            "secondary_garment_hex": "#3B4045",
            "secondary_garment_desc": "中性无标上装衬托大地色主品长裤",
            "footwear_hex": "#D5CEC2",
            "footwear_desc": "米灰或复古白休闲鞋呼应",
            "background_hex": "#C2C3C0",
            "background_desc": "冷灰城市石板地面，与暖调裤装分离不顺色",
        },
        "footwear": {
            "outerwear_hex": "#454A4F",
            "outerwear_desc": "深炭灰/米白拼搭极简上装",
            "inner_layer_hex": "#F7F5EE",
            "inner_layer_desc": "暖米白打底",
            "secondary_garment_hex": "#3B4958",
            "secondary_garment_desc": "深水洗丹宁或炭黑利落长裤，与卡其/军绿鞋面拉开对比",
            "footwear_hex": "#E8E3D9",
            "footwear_desc": "米白无标中筒袜过渡脚踝",
            "background_hex": "#BFC1BE",
            "background_desc": "微冷浅灰铺装路面，防止卡其鞋与黄土路面融成一片",
        },
        "object": {
            "outerwear_hex": "#C8C6BE",
            "outerwear_desc": "无",
            "inner_layer_hex": "#C8C6BE",
            "inner_layer_desc": "无",
            "secondary_garment_hex": "#8B8D8B",
            "secondary_garment_desc": "浅灰岩面或浅橡木干净桌面",
            "footwear_hex": "#C8C6BE",
            "footwear_desc": "无",
            "background_hex": "#B8BBB8",
            "background_desc": "自然林间灰石与晴天透光背景",
        },
    },
    "cool_outdoor": {
        "headwear": {
            "outerwear_hex": "#E6E8EB",
            "outerwear_desc": "浅冷灰或纯黑哑光无标外套，突出雾霾蓝/鼠尾草绿帽饰清冷高级感",
            "inner_layer_hex": "#F5F7FA",
            "inner_layer_desc": "冷白圆领打底提亮肤色",
            "secondary_garment_hex": "#2F353B",
            "secondary_garment_desc": "深冷灰无标直筒裤",
            "footwear_hex": "#BFC4CA",
            "footwear_desc": "冷灰休闲鞋",
            "background_hex": "#B7BCC0",
            "background_desc": "冷调浅灰建筑墙面与微阴自然光",
        },
        "handwear": {
            "outerwear_hex": "#2F353B",
            "outerwear_desc": "深冷灰或冷白哑光无标外壳外套，突出冷调手套轮廓",
            "inner_layer_hex": "#F2F4F7",
            "inner_layer_desc": "冷白基础打底",
            "secondary_garment_hex": "#3A4046",
            "secondary_garment_desc": "炭灰机能长裤",
            "footwear_hex": "#BFC4CA",
            "footwear_desc": "冷银灰跑鞋",
            "background_hex": "#B7BCC0",
            "background_desc": "冷调岩石步道或天桥栏杆背景",
        },
        "upper_body": {
            "outerwear_hex": "#5B7888",
            "outerwear_desc": "主品本身为冷调户外上装，严禁额外叠穿其他外套覆盖主品",
            "inner_layer_hex": "#F2F4F7",
            "inner_layer_desc": "冷白极简圆领打底",
            "secondary_garment_hex": "#2F353B",
            "secondary_garment_desc": "深冷灰无标机能裤或黑色直筒裤",
            "footwear_hex": "#BFC4CA",
            "footwear_desc": "冷银灰无标休闲鞋",
            "background_hex": "#B7BCC0",
            "background_desc": "冷调水泥城市天桥、微阴天滨江步道或山野岩石背景",
        },
        "lower_body": {
            "outerwear_hex": "#E8EAED",
            "outerwear_desc": "冷白或深冷灰短款极简无标外套，清晰呈现冷调裤装立体剪裁",
            "inner_layer_hex": "#F5F7FA",
            "inner_layer_desc": "冷白打底",
            "secondary_garment_hex": "#E8EAED",
            "secondary_garment_desc": "冷调浅灰上装配搭冷调主品裤装",
            "footwear_hex": "#BFC4CA",
            "footwear_desc": "冷银灰无标运动鞋",
            "background_hex": "#B7BCC0",
            "background_desc": "清透冷灰水泥步道",
        },
        "footwear": {
            "outerwear_hex": "#2F353B",
            "outerwear_desc": "深冷灰极简户外上装",
            "inner_layer_hex": "#F2F4F7",
            "inner_layer_desc": "冷白基础打底",
            "secondary_garment_hex": "#2C3035",
            "secondary_garment_desc": "炭黑/深冷灰无标收口或直筒长裤，完全露出鞋面与后跟",
            "footwear_hex": "#F2F4F7",
            "footwear_desc": "冷白无标中筒袜干净收口",
            "background_hex": "#B8BDC2",
            "background_desc": "浅冷灰方砖地面，清晰勾勒冷调鞋履廓形",
        },
        "object": {
            "outerwear_hex": "#B7BCC0",
            "outerwear_desc": "无",
            "inner_layer_hex": "#B7BCC0",
            "inner_layer_desc": "无",
            "secondary_garment_hex": "#4B4F54",
            "secondary_garment_desc": "深灰花岗岩或原木露营桌面",
            "footwear_hex": "#B7BCC0",
            "footwear_desc": "无",
            "background_hex": "#AEB4B9",
            "background_desc": "清晨或傍晚清透冷调户外环境",
        },
    },
}


def save_atomic_json(path: Path, data: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f".{path.name}.tmp.{os.getpid()}")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(path)


def save_atomic_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f".{path.name}.tmp.{os.getpid()}")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def _flatten_props_text(props: Optional[dict[str, Any]]) -> str:
    if not isinstance(props, dict) or not props:
        return ""
    parts: list[str] = []
    for k, v in props.items():
        if v is None or v == "":
            continue
        parts.append(f"{k}:{v}")
    return " ".join(parts)


def _strip_hooded_garment_tokens(text: str) -> str:
    """剔除'连帽/帽兜/可拆帽'等上衣修饰词，避免连帽冲锋衣/卫衣误判为 headwear。"""
    cleaned = text
    for tok in ("连帽", "带帽", "可拆卸帽", "可拆帽", "可脱卸帽", "防风帽兜", "帽兜", "大毛领帽"):
        cleaned = cleaned.replace(tok, "")
    return cleaned


def _has_bag_keyword(text: str) -> bool:
    s = str(text or "")
    for fp_tok in BAG_FALSE_POSITIVE_TOKENS:
        s = s.replace(fp_tok, "")
    return any(kw in s for kw in BAG_KEYWORDS)


def _is_child_mini_bag(name: str, cat: str, joined_all: str) -> bool:
    has_child = any(k in f"{name} {cat}" for k in ("儿童", "男童", "女童", "童包", "宝宝", "幼儿园", "小童"))
    if not has_child:
        return False
    return _has_bag_keyword(name) or _has_bag_keyword(cat) or _has_bag_keyword(joined_all)


def infer_sku_body_zone(sku_name: str, cat_l3: str = "", props: Optional[dict[str, Any]] = None) -> str:
    """
    7 大部位域精准识别:
      headwear | handwear | upper_body | lower_body | footwear | bag | object
    优先级: 纯儿童小包/明确器物类目 -> 明确箱包类目/关键词 -> 明确单品类目 -> 商品名主品词 -> 属性补充。
    """
    cat = (cat_l3 or "").strip()
    name = (sku_name or "").strip()
    props_text = _flatten_props_text(props)
    joined_all = f"{name} {cat} {props_text}".strip()

    # 0. 纯儿童小包自动转静物/家长手持实拍（避免未成年人模特比例放大失真与儿童安全红线）
    if _is_child_mini_bag(name, cat, joined_all):
        return "object"

    # 0.5 手机包/斜挎包/单肩包/双肩包等明确箱包类目或关键词，优先于 3C/电子 object 词表归入 bag，避免“手机斜挎包”因含“手机”被误判为 object
    is_bag_sku = (
        (cat in EXPLICIT_CATEGORY_ZONE and EXPLICIT_CATEGORY_ZONE[cat] == "bag")
        or _has_bag_keyword(cat)
        or _has_bag_keyword(name)
        or any(k in f"{cat} {name}" for k in ("手机包", "手机斜挎包", "手机小包", "手机包包"))
    )
    if is_bag_sku and not any(
        k in f"{cat} {name}"
        for k in ("头灯", "手电", "露营灯", "营地灯", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "炉具", "保温杯", "水杯")
    ):
        return "bag"

    # 1. 优先裁定非穿戴器物（特别是"头灯"含头、"手电"含手，必须先拦截为 object）
    if cat in EXPLICIT_CATEGORY_ZONE and EXPLICIT_CATEGORY_ZONE[cat] == "object":
        return "object"
    for kw in OBJECT_KEYWORDS:
        if kw in cat or kw in name:
            return "object"

    # 2. 明确三级类目与箱包词裁定（箱包必须在服装前拦截，避免“防泼水背包/学生书包”跌入 upper_body）
    if cat in EXPLICIT_CATEGORY_ZONE:
        return EXPLICIT_CATEGORY_ZONE[cat]
    if _has_bag_keyword(cat) or _has_bag_keyword(name):
        return "bag"

    if cat == "冲锋衣裤":
        if any(k in name for k in ("冲锋裤", "长裤", "裤子", "户外裤")) and not any(k in name for k in ("冲锋衣", "外套", "三合一", "夹克")):
            return "lower_body"
        return "upper_body"

    # 3. 配饰类或通用类目，精细识别商品名（先识别帽/手套，再鞋/裤/上衣）
    name_no_hood = _strip_hooded_garment_tokens(name)

    # 先判断是否为明显上衣（如"连帽卫衣"、"可拆帽冲锋衣"），防止后面单字"帽"串扰
    has_upper_word = any(kw in name for kw in UPPER_BODY_KEYWORDS)
    has_hat_word = any(kw in name_no_hood for kw in HEADWEAR_KEYWORDS)
    has_hand_word = any(kw in name for kw in HANDWEAR_KEYWORDS)
    has_lower_word = any(kw in name for kw in LOWER_BODY_KEYWORDS)
    has_shoe_word = any(kw in name for kw in FOOTWEAR_KEYWORDS)

    has_leg_acc_word = any(k in name for k in ("袜", "护膝", "腿套", "绑腿"))
    if cat == "户外配饰":
        if has_hand_word and not has_hat_word:
            return "handwear"
        if has_hat_word:
            return "headwear"
        if has_hand_word:
            return "handwear"
        if any(k in joined_all for k in ("袜", "护膝", "腿套", "绑腿")):
            return "lower_body"
        if any(k in name for k in ("鞋垫",)):
            return "footwear"
        props_clean = _strip_hooded_garment_tokens(props_text)
        # 仅在商品核心品类属性明确为帽/手套时才归入头/手穿戴，未列举户外配饰（如登山扣/护目镜/腰包等）兜底归入 object，绝不误归 headwear
        if any(k in props_clean for k in HANDWEAR_KEYWORDS):
            return "handwear"
        if any(k in props_clean for k in ("冷帽", "针织帽", "毛线帽", "渔夫帽", "棒球帽", "鸭舌帽", "雷锋帽", "遮阳帽", "防晒帽", "空顶帽", "贝雷帽", "盆帽", "瓜皮帽", "护耳帽", "面罩", "围脖", "头巾")):
            return "headwear"
        return "object"

    # 非"户外配饰"但商品名明确卖帽子/手套/鞋/裤/袜/护膝/上衣
    if has_hat_word and not has_upper_word:
        return "headwear"
    if has_hand_word and not has_upper_word:
        return "handwear"
    if has_leg_acc_word and not has_upper_word:
        return "lower_body"
    if has_shoe_word and not has_upper_word and not has_lower_word:
        return "footwear"
    if has_lower_word and not has_upper_word:
        return "lower_body"
    if has_upper_word:
        return "upper_body"
    if has_shoe_word:
        return "footwear"
    if has_lower_word or has_leg_acc_word:
        return "lower_body"

    # 4. 从 props 中兜底识别
    props_no_hood = _strip_hooded_garment_tokens(props_text)
    if any(kw in props_no_hood for kw in HEADWEAR_KEYWORDS):
        return "headwear"
    if any(kw in props_text for kw in HANDWEAR_KEYWORDS):
        return "handwear"
    if any(kw in props_text for kw in ("袜", "护膝", "腿套", "绑腿")):
        return "lower_body"
    if any(kw in props_text for kw in FOOTWEAR_KEYWORDS):
        return "footwear"
    if any(kw in props_text for kw in LOWER_BODY_KEYWORDS):
        return "lower_body"
    if any(kw in props_text for kw in OBJECT_KEYWORDS):
        return "object"
    if _has_bag_keyword(props_text):
        return "bag"

    return "upper_body"


def _normalize_gender_token(raw: Any) -> str:
    s = str(raw or "").strip().lower()
    if not s:
        return ""
    if s in ("none", "无", "n/a", "object"):
        return "none"
    if s in ("通用", "男女", "男女同款", "unisex", "all", "both"):
        return "通用"
    if s in ("男", "male", "m", "man", "men", "boy"):
        return "男"
    if s in ("女", "female", "f", "woman", "women", "girl"):
        return "女"
    if "男女" in s or "同款" in s or "通用" in s:
        return "通用"
    if "男" in s and "女" not in s:
        return "男"
    if "女" in s and "男" not in s:
        return "女"
    return ""


def infer_sku_target_persona(sku_name: str, props: Optional[dict[str, Any]] = None) -> dict[str, Any]:
    """
    SKU 优先的性别与年龄段锁定:
      1) 先识别年龄段: 中老年/爸爸/妈妈/老人/长辈 -> middle_aged; 大童/青少年/儿童 -> youth; 默认 young_adult
      2) 再锁定性别: 男 / 女 / 通用（彻底禁止线稿性别反向覆盖商品）
    """
    name = (sku_name or "").strip()
    props_dict = props if isinstance(props, dict) else {}
    props_text = _flatten_props_text(props_dict)
    joined = f"{name} {props_text}".strip()

    # 1. 年龄段锁定
    middle_male_kws = ("爸爸装", "爸爸", "父亲", "爷爷", "岳父", "公公")
    middle_female_kws = ("妈妈装", "妈妈", "母亲", "奶奶", "岳母", "婆婆")
    middle_generic_kws = ("中老年", "老年", "老人", "长辈", "银发", "爸妈", "父母")

    youth_male_kws = ("男大童", "男童", "男孩", "少男")
    youth_female_kws = ("女大童", "女童", "女孩", "少女")
    youth_generic_kws = ("大童", "中大童", "青少年", "儿童", "少年", "学生", "初中生", "高中生", "小学生", "童装", "童鞋")

    target_age_group = "young_adult"
    age_locked = False
    age_reason = "默认青年人群(young_adult)"

    if any(k in joined for k in (*middle_male_kws, *middle_female_kws, *middle_generic_kws)):
        target_age_group = "middle_aged"
        age_locked = True
        age_reason = "命中中老年/爸爸妈妈/长辈关键词(middle_aged)"
    elif any(k in joined for k in (*youth_male_kws, *youth_female_kws, *youth_generic_kws)):
        target_age_group = "youth"
        age_locked = True
        age_reason = "命中大童/青少年/儿童关键词(youth)"

    # 2. 性别锁定（优先 props 显式性别字段，其次商品名，再次年龄关联称谓）
    target_gender = ""
    gender_reason = ""
    for pk in ("适用性别", "性别", "gender", "适用对象"):
        if pk in props_dict and props_dict[pk]:
            g = _normalize_gender_token(props_dict[pk])
            if g in ("男", "女"):
                target_gender = g
                gender_reason = f"props[{pk}]={g}"
                break

    if not target_gender:
        # 剔除"男女同款/男女通用/男女款/男女"等双性前缀，再检测单性别词
        cleaned = name
        for bi in ("男女同款", "男女通用", "男女款", "男女士", "男女"):
            cleaned = cleaned.replace(bi, " ")
        # 清理干扰词（如"少女感"在普通女装里算女，但"男款"绝对是男）
        has_m = bool(re.search(r"(男士|男款|男生|男子|男装|男鞋|男童|男孩|爸爸|父亲|爷爷|男)", cleaned))
        has_f = bool(re.search(r"(女士|女款|女生|女子|女装|女鞋|女童|女孩|妈妈|母亲|奶奶|女)", cleaned))
        if has_m and not has_f:
            target_gender = "男"
            gender_reason = "SKU标题锁定男性"
        elif has_f and not has_m:
            target_gender = "女"
            gender_reason = "SKU标题锁定女性"
        elif has_m and has_f:
            target_gender = "通用"
            gender_reason = "SKU标题含男女双性别"

    if not target_gender:
        # 从 props 文本或年龄词推断
        if any(k in joined for k in (*middle_male_kws, *youth_male_kws)) and not any(k in joined for k in (*middle_female_kws, *youth_female_kws)):
            target_gender = "男"
            gender_reason = "称谓锁定男性"
        elif any(k in joined for k in (*middle_female_kws, *youth_female_kws)) and not any(k in joined for k in (*middle_male_kws, *youth_male_kws)):
            target_gender = "女"
            gender_reason = "称谓锁定女性"
        else:
            cleaned_props = props_text
            for bi in ("男女同款", "男女通用", "男女款", "男女"):
                cleaned_props = cleaned_props.replace(bi, " ")
            pm = bool(re.search(r"(男士|男款|男装|男鞋|男童|男)", cleaned_props))
            pf = bool(re.search(r"(女士|女款|女装|女鞋|女童|女)", cleaned_props))
            if pm and not pf:
                target_gender = "男"
                gender_reason = "属性锁定男性"
            elif pf and not pm:
                target_gender = "女"
                gender_reason = "属性锁定女性"
            elif re.search(
                r"(?:粉色|浅粉|樱花粉|巡游粉|芭比粉|蜜桃粉|雾粉|橡皮粉|嫩粉|干枯玫瑰粉|玫红|淡紫|香芋紫|收腰|显瘦|辣妹|法式|玛丽珍|芭蕾|吊带|半身裙|连衣裙|瑜伽裤|鲨鱼裤|\bscuba\b|\balign\b|\bdefine\b)",
                name,
                re.IGNORECASE,
            ):
                target_gender = "女"
                gender_reason = "颜色/款式/廓形词兜底锁定女性"
            else:
                target_gender = "通用"
                gender_reason = "未限定单性别(通用)"

    return {
        "target_gender": target_gender,
        "target_age_group": target_age_group,
        "gender_locked": target_gender in ("男", "女"),
        "age_locked": age_locked,
        "reason": f"{age_reason}；{gender_reason}",
    }


def detect_product_mode(sku_name: str, category: str, collected_title: str = "", props: Optional[dict[str, Any]] = None) -> str:
    """类目 + 7 部位域形态识别（含儿童小包转 object；其余穿戴/箱包部位域 -> wearable）。"""
    cat = (category or "").strip()
    zone = infer_sku_body_zone(f"{sku_name} {collected_title}".strip(), cat, props)
    if zone == "object":
        return "object"
    if cat in EXPLICIT_CATEGORY_MODE:
        return EXPLICIT_CATEGORY_MODE[cat]
    return "wearable"


def _infer_sub_category_style(
    sku_name: str,
    cat_l3: str,
    body_zone: str,
    profile_type: str,
    joined: str,
) -> tuple[str, str]:
    """识别细类款式风格与去 AI 塑料感（De-Slop）物理材质微质感描述（不硬编码陪衬穿搭）。"""
    jl = joined.lower()
    if any(k in jl for k in ("瑜伽", "普拉提", "鲨鱼裤", "nulu", "蜜桃臀", "美背", "健身裤", "健身服")):
        return (
            "yoga_activewear",
            "细腻高弹哑光肌理面料呈现自然贴身柔顺折痕与雾面肤触感（拒绝反光油腻感），走线平顺，人物保留自然素颜肤质与轻盈姿态。",
        )
    if profile_type == "pullover_crewneck":
        return (
            "pullover_crewneck",
            "重磅纯棉/针织面料呈现自然垂坠折痕与微哑光织物肌理（拒绝僵硬塑料反光），圆领罗纹领缘与袖口双针走线清晰真实，人物保留真实皮肤毛孔与自然碎发。",
        )
    if profile_type == "pullover_hoodie":
        return (
            "pullover_hoodie",
            "挺括卫衣棉感面料呈现自然肘部折痕与帽兜立体堆叠纹理（拒绝过度磨皮光晕），罗纹袖口与下摆针织细节清晰真实，人物保留自然肤质与微颗粒质感。",
        )
    if body_zone == "bag":
        if any(k in jl for k in ("登山", "徒步", "越野", "防泼", "户外折叠", "大容量旅行")):
            return (
                "outdoor_backpack",
                "高密度防泼水尼龙/格纹织物呈现真实背负折痕、织带与插扣五金质感，包体固有文字与缝线清晰锐利。",
            )
        return (
            "casual_commute_bag",
            "包身皮质/帆布/尼龙细腻肌理与金属拉链光泽自然真实，包型饱满挺括，包体固有字母标或浮雕压纹清晰可读、绝不乱码。",
        )
    if body_zone == "upper_body":
        if any(k in jl for k in ("软壳", "softshell", "flexi")):
            return (
                "softshell_jacket",
                "弹性软壳梭织柔和折痕与哑光织纹，拉链顺滑，保留真实毛孔。",
            )
        if any(k in jl for k in ("三合一", "3in1", "两件套")):
            return (
                "three_in_one_jacket",
                "三合一防风面料挺括折痕与哑光肌理，压胶贴合，保留素颜毛孔。",
            )
        if any(k in jl for k in ("抓绒", "摇粒绒", "羊羔绒", "fleece")):
            return (
                "fleece_jacket",
                "细腻磨毛抓绒蓬松绒感与柔和褶皱，包边清晰，保留真实毛孔。",
            )
        if any(k in jl for k in ("羽绒", "棉服", "鹅绒", "鸭绒", "充绒")):
            return (
                "down_coat",
                "高蓬松充绒格与哑光防风面料自然折皱，保留真实皮肤肌理。",
            )
        if any(k in jl for k in ("硬壳", "冲锋衣", "gore-tex", "登山服", "防风防水")) or cat_l3 == "冲锋衣裤":
            return (
                "hardshell_jacket",
                "三层硬壳面料呈现自然挺括折痕，压胶拉链清晰，保留素颜毛孔。",
            )
        return (
            "casual_jacket",
            "日常外套面料真实穿着褶皱与自然缝线张力，保留自然肤质。",
        )
    if body_zone == "lower_body":
        return (
            "casual_or_sport_pants",
            "长裤面料呈现膝部自然活动折痕与垂坠质感，腰头抽绳与口袋走线清晰真实，无油腻修图滤镜。",
        )
    if body_zone == "footwear":
        if any(k in jl for k in ("玛丽珍", "粗跟", "高跟", "法式", "毛毛鞋", "短靴", "马丁靴", "单鞋", "乐福", "时尚女鞋")) or cat_l3 == "时尚女鞋":
            return (
                "fashion_women_shoes",
                "细腻牛皮/麂皮/毛绒鞋面光泽柔和真实，鞋跟与鞋头楦型线条优雅利落，人物腿部比例修长自然、脚踝柔和真实。",
            )
        if any(k in jl for k in ("徒步", "登山", "越野", "溯溪", "vibram", "gtx", "攀岩")) and "旅游鞋" not in jl:
            return (
                "trail_shoes",
                "耐磨网布与热压支撑条鞋面肌理清晰，中底缓震细节与深齿防滑大底边缘附着真实路面微尘质感，踝部比例自然准确。",
            )
        if any(k in jl for k in ("跑鞋", "跑步", "篮球", "慢跑", "缓震", "实战")) and cat_l3 != "流行男鞋":
            return (
                "sport_running_shoes",
                "透气飞织/网布鞋面肌理与轻量缓震中底层次分明，鞋侧支撑线条清晰，真实上脚踩地接触阴影自然。",
            )
        return (
            "trendy_men_shoes",
            "日常皮面/帆布/拼色鞋面质感细腻真实，车线走线工整利落，鞋型贴合脚面自然接地不浮空。",
        )
    if body_zone == "headwear":
        return (
            "headwear",
            "帽冠灯芯绒/针织罗纹/水洗棉织物纹理与正面刺绣针脚清晰真实，帽檐弧度自然压低投下真实阴影，保留素颜皮肤颗粒感。",
        )
    if body_zone == "handwear":
        return (
            "handwear",
            "手套防滑掌心硅胶压纹、指腹拼接走线与腕口弹性收边细节锐利真实，手指屈伸骨骼自然不过度修图。",
        )
    return (
        "general_object",
        "器物壳体/五金/材质肌理与摆放台面触感真实通透，比例尺寸准确、无虚构标签或悬浮噪点。",
    )


def detect_garment_and_object_profile(
    sku_name: str,
    cat_l3: str = "",
    props: Optional[dict[str, Any]] = None,
    spec: Optional[dict[str, Any]] = None,
    collected_title: str = "",
) -> dict[str, Any]:
    """
    v4.0.0 商品真实结构与场景语义感知:
      - 区分 pullover_crewneck / pullover_hoodie / zip_outerwear / indoor_specialty_object / general_wearable / general_object
      - 提取门襟拉链/立领/连帽/魔术贴真实结构特征、细类风格(sub_category_style)与De-Slop物理微质感
    """
    props_dict = props if isinstance(props, dict) else {}
    spec_dict = spec if isinstance(spec, dict) else {}
    vf = spec_dict.get("visual_facts") if isinstance(spec_dict.get("visual_facts"), dict) else {}
    absent_str = " ".join(str(x) for x in (vf.get("verified_absent") or []))
    props_text = _flatten_props_text(props_dict)
    joined = f"{sku_name} {collected_title} {cat_l3} {props_text} {spec_dict.get('summary') or ''}".strip()
    joined_lower = joined.lower()

    # 1. 室内/专项无法被运动户外通用实景覆盖的器物识别（如 365nm 鉴玉紫光灯、泳镜、室内球桌等）
    uv_jade_kws = ("365nm", "紫光", "鉴玉", "鉴宝", "翡翠", "玉石", "文玩", "验钞", "荧光剂", "古玩", "蜜蜡", "琥珀", "珠宝鉴定")
    pool_indoor_kws = ("泳镜", "游泳镜", "潜水镜", "泳帽", "泳衣", "室内台球", "桌球", "麻将")
    if any(k in joined_lower for k in uv_jade_kws):
        return {
            "profile_type": "indoor_specialty_object",
            "sub_category_style": "indoor_specialty_object",
            "material_de_slop_cn": "",
            "has_zipper": False,
            "has_stand_collar": False,
            "has_hood": False,
            "has_velcro": False,
            "is_indoor_specialty": True,
            "specialty_tags": ["jade_uv_darkroom", "indoor_desk_dark"],
            "specialty_reason": "当前商品为 365nm 紫光/玉石翡翠文玩鉴定专用手电（需室内暗光桌面与玉石实测场景），运动户外日间/湖边/山野空镜无法真实匹配，已智能跳过",
            "forbidden_actions": ["户外湖畔/草地盲拍", "强日光远射摆拍"],
            "recommended_actions": ["暗光室内台面贴近照玉"],
            "scene_affinity_tags": ["indoor_desk_dark"],
        }
    if any(k in joined_lower for k in pool_indoor_kws):
        return {
            "profile_type": "indoor_specialty_object",
            "sub_category_style": "indoor_specialty_object",
            "material_de_slop_cn": "",
            "has_zipper": False,
            "has_stand_collar": False,
            "has_hood": False,
            "has_velcro": False,
            "is_indoor_specialty": True,
            "specialty_tags": ["swimming_pool", "indoor_arena"],
            "specialty_reason": "当前商品为泳池/室内专项器材，当前运动户外实景空镜库暂无对应泳池/室内场馆场景，已智能跳过",
            "forbidden_actions": [],
            "recommended_actions": [],
            "scene_affinity_tags": ["swimming_pool"],
        }

    body_zone = infer_sku_body_zone(f"{sku_name} {collected_title}".strip(), cat_l3, props_dict)

    # 1.5 着装温感分层 & 户外/静物倾向（用于 3 维正交空镜硬隔离，取代看日历月份的旧逻辑）
    temp_tier = "MID_TRANSITION"
    if any(k in joined for k in ("羽绒", "棉服", "棉衣", "加绒", "加厚", "羊羔绒", "三合一", "鹅绒", "鸭绒", "保暖内胆", "-8", "-10", "-15", "冬季保暖", "特厚", "防寒")):
        temp_tier = "HEAVY_WINTER"
    elif any(k in joined for k in ("短袖", "t恤", "背心", "短裤", "防晒", "冰丝", "凉感", "透气速干夏", "夏季")):
        temp_tier = "LIGHT_SUMMER"
    is_3c_digital = (body_zone == "object") and any(
        k in joined_lower
        for k in ("手机", "笔记本", "游戏本", "轻薄本", "平板电脑", "台式机", "显示器", "键盘", "鼠标", "蓝牙耳机", "智能手表", "充电宝", "移动电源")
    )
    prefer_indoor = bool(
        (not any(k in joined for k in ("外穿", "户外", "冲锋衣", "登山", "徒步", "露营")))
        and (
            is_3c_digital
            or any(k in joined for k in ("家居服", "睡衣", "睡裙", "睡袍", "浴袍", "浴室拖", "居家拖", "室内拖", "保暖内衣", "秋衣", "秋裤", "内衣套装", "文胸"))
        )
    )
    prefer_outdoor = bool(
        (not is_3c_digital)
        and (not prefer_indoor)
        and (
            body_zone == "object"
            or cat_l3 in ("冲锋衣裤", "户外照明")
            or any(k in joined for k in ("冲锋衣", "登山", "徒步", "三合一", "夜钓", "强光", "露营", "越野"))
        )
    )
    is_shoe_still = bool(body_zone == "object" and any(k in joined for k in ("鞋", "靴", "跑鞋", "板鞋", "休闲鞋", "徒步鞋")))

    # 2. 场景亲和标签与防违和标识
    is_yoga = any(k in joined_lower for k in ("瑜伽", "普拉提", "鲨鱼裤", "nulu", "蜜桃臀", "美背", "健身裤", "健身服"))
    is_fashion_shoe = body_zone == "footwear" and (
        any(k in joined_lower for k in ("玛丽珍", "粗跟", "高跟", "法式", "毛毛鞋", "短靴", "马丁靴", "单鞋", "乐福", "时尚女鞋"))
        or cat_l3 in ("时尚女鞋", "流行男鞋")
    )
    is_casual_bag = body_zone == "bag" and not any(k in joined_lower for k in ("登山包", "徒步背包", "越野包"))
    scene_affinity_tags: list[str] = []
    if is_3c_digital:
        scene_affinity_tags.extend(["indoor_window", "indoor_desk", "cafe_leisure"])
    if is_yoga:
        scene_affinity_tags.extend(["indoor_window", "yoga_studio", "cozy_home", "park"])
    if is_fashion_shoe or is_casual_bag:
        scene_affinity_tags.extend(["city_street", "cafe_leisure", "indoor_window", "warm_street"])
    if any(k in joined for k in ("春节", "拜年", "新年", "本命年", "圣诞", "居家", "毛衣", "针织", "羊绒", "纯棉")):
        scene_affinity_tags.extend(["indoor_window", "city_street", "warm_street"])
    if any(k in joined for k in ("冲锋衣", "硬壳", "徒步", "登山", "越野", "山野", "防风防水", "抓绒")):
        scene_affinity_tags.extend(["mountain_trail", "forest_trail", "city_street"])
    if any(k in joined for k in ("跑鞋", "跑步", "马拉松", "夜跑", "塑胶跑道", "缓震")):
        scene_affinity_tags.extend(["running_track", "city_street", "park"])
    if (body_zone == "object" and not is_3c_digital and not _is_child_mini_bag(sku_name, cat_l3, joined)) or any(k in joined for k in ("头灯", "露营灯", "夜钓", "强光手电", "营地")):
        scene_affinity_tags.extend(["camp_table", "night_trail", "outdoor_rock"])
    if not scene_affinity_tags:
        scene_affinity_tags = ["city_street", "park", "indoor_window"]
    scene_affinity_tags = list(dict.fromkeys(scene_affinity_tags))

    if body_zone == "object":
        sub_style, mat_slop = _infer_sub_category_style(sku_name, cat_l3, body_zone, "general_object", joined)
        carrier_prof = _infer_object_carrier_profile(cat_l3, f"{sku_name} {collected_title}".strip())
        is_child_bag_obj = _is_child_mini_bag(sku_name, cat_l3, joined)
        if is_child_bag_obj:
            prefer_outdoor = False
            rec_acts = ["日常桌面/草坪静物比例展示", "成年家长单手拎持对比小巧尺寸", "45°侧角展示包身廓形与背带", "包面材质与拉链微距"]
        else:
            rec_acts = (
                ["桌面静置展示", "单手握持亮屏", "双指触控或打字", "镜头模组/接口微距"]
                if is_3c_digital
                else (
                    ["地面空间落地展示", "低机位侧前视角", "周边空间比例对照", "局部材质结构微距"]
                    if carrier_prof.get("carrier_mode") == "floor_only"
                    else ["桌面C位静置", "单手握持点亮", "侧角挂载", "按键透镜微距"]
                )
            )
        return {
            "profile_type": "general_object",
            "sub_category_style": sub_style,
            "material_de_slop_cn": mat_slop,
            "has_zipper": False,
            "has_stand_collar": False,
            "has_hood": False,
            "has_velcro": False,
            "is_indoor_specialty": False,
            "specialty_tags": [],
            "specialty_reason": "",
            "forbidden_actions": [],
            "recommended_actions": rec_acts,
            "scene_affinity_tags": scene_affinity_tags,
            "temp_tier": temp_tier,
            "prefer_outdoor": prefer_outdoor,
            "prefer_indoor": False,
            "is_shoe_still": is_shoe_still,
            "is_3c_digital": is_3c_digital,
            "is_child_mini_bag": is_child_bag_obj,
            "carrier_profile": carrier_prof,
            "sku_name_hint": sku_name,
        }

    # 3. 上装款式与拉链/立领/套头结构感知
    explicit_no_zip = ("无拉链" in joined or "套头" in joined or "拉链" in absent_str)
    explicit_zip = any(k in joined for k in ("拉链", "全开衫", "开衫", "半拉链", "门襟", "魔术贴", "冲锋衣", "三合一", "抓绒", "摇粒绒", "夹克", "羽绒服", "棉服", "风衣", "软壳", "硬壳")) and not explicit_no_zip
    has_hood = ("连帽" in joined or "帽衫" in joined or "带帽" in joined) and ("无帽" not in joined and "无风帽" not in joined and "帽" not in absent_str)
    has_stand_collar = any(k in joined for k in ("立领", "高领", "冲锋衣", "立领夹克", "立领羽绒")) and ("圆领" not in joined and "立领" not in absent_str)
    has_velcro = ("魔术贴" in joined or "冲锋衣" in joined) and ("魔术贴" not in absent_str)

    is_knit_or_sweatshirt = (
        cat_l3 == "卫衣/套头衫"
        or any(k in joined for k in ("卫衣", "套头衫", "毛衣", "针织衫", "套头", "圆领", "T恤", "短袖"))
    )

    if body_zone == "upper_body" and (explicit_no_zip or (is_knit_or_sweatshirt and not explicit_zip)):
        profile_type = "pullover_hoodie" if has_hood else "pullover_crewneck"
        sub_style, mat_slop = _infer_sub_category_style(sku_name, cat_l3, body_zone, profile_type, joined)
        return {
            "profile_type": profile_type,
            "sub_category_style": sub_style,
            "material_de_slop_cn": mat_slop,
            "has_zipper": False,
            "has_stand_collar": False,
            "has_hood": has_hood,
            "has_velcro": False,
            "is_indoor_specialty": False,
            "specialty_tags": [],
            "specialty_reason": "",
            "forbidden_actions": ["拉高防风立领", "捏门襟拉链", "撕魔术贴调节袢", "压胶拉链头"],
            "recommended_actions": ["单手轻挽罗纹袖口", "轻理圆领罗纹领缘", "单手自然轻插裤袋展现落肩垂坠版型", "罗纹针织走线与印花微距"],
            "scene_affinity_tags": scene_affinity_tags,
            "temp_tier": temp_tier,
            "prefer_outdoor": prefer_outdoor,
            "prefer_indoor": prefer_indoor,
            "is_shoe_still": False,
            "sku_name_hint": sku_name,
        }

    if body_zone == "upper_body" and (explicit_zip or cat_l3 in ("冲锋衣裤", "运动羽绒服", "羽绒服/棉服", "运动棉服", "夹克/风衣", "运动夹克/风衣")):
        sub_style, mat_slop = _infer_sub_category_style(sku_name, cat_l3, body_zone, "zip_outerwear", joined)
        return {
            "profile_type": "zip_outerwear",
            "sub_category_style": sub_style,
            "material_de_slop_cn": mat_slop,
            "has_zipper": True,
            "has_stand_collar": has_stand_collar,
            "has_hood": has_hood,
            "has_velcro": has_velcro,
            "is_indoor_specialty": False,
            "specialty_tags": [],
            "specialty_reason": "",
            "forbidden_actions": [] if has_hood else ["虚构连帽帽兜"],
            "recommended_actions": ["轻理防风立领或门襟拉链", "斜侧展现肩袖剪裁", "门襟五金与压胶微距"],
            "scene_affinity_tags": scene_affinity_tags,
            "temp_tier": temp_tier,
            "prefer_outdoor": prefer_outdoor,
            "prefer_indoor": prefer_indoor,
            "is_shoe_still": False,
            "sku_name_hint": sku_name,
        }

    sub_style, mat_slop = _infer_sub_category_style(sku_name, cat_l3, body_zone, "general_wearable", joined)
    return {
        "profile_type": "general_wearable",
        "sub_category_style": sub_style,
        "material_de_slop_cn": mat_slop,
        "has_zipper": explicit_zip,
        "has_stand_collar": has_stand_collar,
        "has_hood": has_hood,
        "has_velcro": has_velcro,
        "is_indoor_specialty": False,
        "specialty_tags": [],
        "specialty_reason": "",
        "forbidden_actions": [],
        "recommended_actions": [],
        "scene_affinity_tags": scene_affinity_tags,
        "temp_tier": temp_tier,
        "prefer_outdoor": prefer_outdoor,
        "prefer_indoor": prefer_indoor,
        "is_yoga": is_yoga,
        "is_fashion_shoe": is_fashion_shoe,
        "is_casual_bag": is_casual_bag,
        "is_shoe_still": is_shoe_still,
        "sku_name_hint": sku_name,
    }


def recommended_lora_for_mode(prod_mode: str) -> dict[str, Any]:
    if prod_mode == "object":
        return {
            "role": "stilllife",
            "trigger_word": "real_seed_stilllife",
            "recommended_scale": 0.6,
        }
    return {
        "role": "ootd",
        "trigger_word": "real_seed_ootd",
        "recommended_scale": 0.6,
    }


def normalize_multiview_meta(
    raw_meta: Optional[dict[str, Any]] = None,
    spec: Optional[dict[str, Any]] = None,
    cli_verified_views: Optional[str] = None,
    cli_clean_anchor: bool = False,
) -> dict[str, Any]:
    """统一归一化 multiview_meta（兼容后端直接传参、spec.json 与 CLI 参数）。"""
    valid_order = ("front", "side", "angle_45", "back")
    spec = spec or {}
    raw_meta = raw_meta or {}
    views_list: list[str] = []
    assumed_default = False

    def _norm_view_tok(raw_tok: Any) -> str:
        t = str(raw_tok or "").strip().lower()
        if t == "angle45":
            return "angle_45"
        return t

    if cli_verified_views and cli_verified_views.strip():
        for tok in cli_verified_views.split(","):
            t = _norm_view_tok(tok)
            if t in valid_order and t not in views_list:
                views_list.append(t)
    elif isinstance(raw_meta.get("verified_views"), list) and raw_meta["verified_views"]:
        for tok in raw_meta["verified_views"]:
            t = _norm_view_tok(tok)
            if t and t not in views_list:
                views_list.append(t)
    elif isinstance(spec.get("multiview_meta"), dict) and spec["multiview_meta"].get("verified_views"):
        for tok in spec["multiview_meta"]["verified_views"]:
            t = _norm_view_tok(tok)
            if t and t not in views_list:
                views_list.append(t)
    elif isinstance(spec.get("views"), dict) and spec["views"]:
        vdict = spec["views"]
        if str(vdict.get("front") or "").strip():
            views_list.append("front")
        if str(vdict.get("side") or "").strip():
            views_list.append("side")
        elif str(vdict.get("angle_45") or vdict.get("angle45") or "").strip():
            views_list.append("angle_45")
        if str(vdict.get("back") or "").strip():
            views_list.append("back")
    else:
        views_list = ["front", "side"]
        assumed_default = True

    if not views_list:
        views_list = ["front"]

    if "has_back" in raw_meta and raw_meta["has_back"] is not None:
        has_back = bool(raw_meta["has_back"])
    else:
        has_back = "back" in views_list

    if "has_side" in raw_meta and raw_meta["has_side"] is not None:
        has_side = bool(raw_meta["has_side"])
    else:
        has_side = ("side" in views_list) or ("angle_45" in views_list)

    clean_anchor = bool(
        cli_clean_anchor
        or raw_meta.get("clean_anchor")
        or spec.get("clean_anchor")
        or str(spec.get("label_mode") or "").lower() == "none"
    )
    return {
        "verified_views": views_list,
        "has_back": has_back,
        "has_side": has_side,
        "view_count": len(views_list),
        "clean_anchor": clean_anchor,
        "assumed_default": bool(raw_meta.get("assumed_default", assumed_default)),
    }


def _classify_rgb_bucket(r_norm: float, g_norm: float, b_norm: float) -> str:
    mx, mn = max(r_norm, g_norm, b_norm), min(r_norm, g_norm, b_norm)
    lum = 0.299 * r_norm + 0.587 * g_norm + 0.114 * b_norm
    sat = (mx - mn) / mx if mx > 1e-6 else 0.0
    if lum < 0.28:
        return "dark_tone"
    if lum > 0.72 and sat < 0.22:
        return "light_white"
    if sat > 0.34:
        return "vivid_accent"
    if b_norm > r_norm + 0.06 or g_norm > r_norm + 0.05:
        return "cool_outdoor"
    return "earth_neutral"


def _infer_color_from_text(text: str) -> tuple[str, str]:
    t = (text or "").strip()
    if any(k in t for k in ("纯白", "奶白", "米白", "象牙白", "冰川灰", "白色", "银白")):
        return "#E8E6E0", "light_white"
    if any(k in t for k in ("翠绿", "草绿", "果绿", "亮绿", "荧光绿", "松石绿")):
        return "#2E9B56", "vivid_accent"
    if any(k in t for k in ("克莱因蓝", "电光蓝", "宝蓝")):
        return "#1E5AA8", "vivid_accent"
    if any(k in t for k in ("亮黄", "明黄", "姜黄", "柠檬黄")):
        return "#E0A82E", "vivid_accent"
    if any(k in t for k in ("正红", "大红", "橘红", "橙色", "荧光", "紫色", "玫红", "拼色", "撞色")):
        return "#C84B31", "vivid_accent"
    if any(k in t for k in ("雾霾蓝", "冰蓝", "天蓝", "湖蓝", "鼠尾草绿", "薄荷绿", "冷灰", "青色")):
        return "#5B7888", "cool_outdoor"
    if any(k in t for k in ("卡其", "军绿", "橄榄绿", "浅咖", "深咖", "棕色", "驼色", "沙色", "杏色", "大地")):
        return "#8B7B65", "earth_neutral"
    if any(k in t for k in ("藏青", "深蓝", "海军蓝", "墨蓝")):
        return "#2C415A", "dark_tone"
    return "#2A2C30", "dark_tone"


def _paeth_predictor(a: int, b: int, c: int) -> int:
    p = a + b - c
    pa = abs(p - a)
    pb = abs(p - b)
    pc = abs(p - c)
    if pa <= pb and pa <= pc:
        return a
    if pb <= pc:
        return b
    return c


def _sample_png_stdlib(multiview_path: Path) -> Optional[tuple[str, str]]:
    """纯标准库解析 PNG IHDR + IDAT 上半区前景像素主色调（零 PIL/numpy 依赖）。"""
    try:
        with multiview_path.open("rb") as f:
            sig = f.read(8)
            if sig != b"\x89PNG\r\n\x1a\n":
                return None
            width = height = bit_depth = color_type = interlace = -1
            idat_chunks: list[bytes] = []
            while True:
                hdr = f.read(8)
                if len(hdr) < 8:
                    break
                length, ctype = struct.unpack(">I4s", hdr)
                if ctype == b"IHDR":
                    data = f.read(length)
                    f.read(4)
                    width, height, bit_depth, color_type, _comp, _flt, interlace = struct.unpack(">IIBBBBB", data[:13])
                elif ctype == b"IDAT":
                    idat_chunks.append(f.read(length))
                    f.read(4)
                elif ctype == b"IEND":
                    break
                else:
                    f.seek(length + 4, os.SEEK_CUR)
    except Exception:
        return None

    if width <= 0 or height <= 0 or bit_depth != 8 or interlace != 0 or color_type not in (2, 6):
        return None

    bpp = 3 if color_type == 2 else 4
    stride = width * bpp
    row_bytes = stride + 1
    y_start = max(0, int(height * 0.12))
    y_end = min(height, max(y_start + 1, int(height * 0.54)))
    x_start = max(0, int(width * 0.08))
    x_end = min(width, max(x_start + 1, int(width * 0.92)))

    needed_bytes = y_end * row_bytes
    decomp = zlib.decompressobj()
    buf = bytearray()
    try:
        for chunk in idat_chunks:
            if len(buf) >= needed_bytes:
                break
            remaining = needed_bytes - len(buf)
            buf.extend(decomp.decompress(chunk, remaining))
        if len(buf) < needed_bytes and not decomp.eof:
            buf.extend(decomp.flush(needed_bytes - len(buf)))
    except Exception:
        return None

    if len(buf) < y_end * row_bytes:
        return None

    y_step = max(1, (y_end - y_start) // 60)
    x_step = max(1, (x_end - x_start) // 90)
    prev = bytearray(stride)
    rs: list[int] = []
    gs: list[int] = []
    bs: list[int] = []
    rs_loose: list[int] = []
    gs_loose: list[int] = []
    bs_loose: list[int] = []

    raw_mv = memoryview(buf)
    paeth = _paeth_predictor
    for y in range(y_end):
        off = y * row_bytes
        ftype = raw_mv[off]
        src = raw_mv[off + 1 : off + row_bytes]
        if ftype == 0:
            recon = bytearray(src)
        elif ftype == 1:
            recon = bytearray(src)
            for i in range(bpp, stride):
                recon[i] = (recon[i] + recon[i - bpp]) & 0xFF
        elif ftype == 2:
            recon = bytearray((src[i] + prev[i]) & 0xFF for i in range(stride))
        elif ftype == 3:
            recon = bytearray(stride)
            for i in range(bpp):
                recon[i] = (src[i] + (prev[i] >> 1)) & 0xFF
            for i in range(bpp, stride):
                recon[i] = (src[i] + ((recon[i - bpp] + prev[i]) >> 1)) & 0xFF
        elif ftype == 4:
            recon = bytearray(stride)
            for i in range(bpp):
                recon[i] = (src[i] + prev[i]) & 0xFF
            for i in range(bpp, stride):
                recon[i] = (src[i] + paeth(recon[i - bpp], prev[i], prev[i - bpp])) & 0xFF
        else:
            return None

        if y >= y_start and (y - y_start) % y_step == 0:
            for x in range(x_start, x_end, x_step):
                p = x * bpp
                r, g, b = recon[p], recon[p + 1], recon[p + 2]
                luma = 0.299 * r + 0.587 * g + 0.114 * b
                if 12.0 < luma < 236.0:
                    rs.append(r)
                    gs.append(g)
                    bs.append(b)
                elif luma < 245.0:
                    rs_loose.append(r)
                    gs_loose.append(g)
                    bs_loose.append(b)
        prev = recon

    if len(rs) < 20:
        rs.extend(rs_loose)
        gs.extend(gs_loose)
        bs.extend(bs_loose)
    if not rs:
        return "#2A2C30", "dark_tone"

    rs.sort()
    gs.sort()
    bs.sort()
    mid = len(rs) // 2
    mr, mg, mb = rs[mid], gs[mid], bs[mid]
    hex_c = f"#{mr:02X}{mg:02X}{mb:02X}"
    bucket = _classify_rgb_bucket(mr / 255.0, mg / 255.0, mb / 255.0)
    return hex_c, bucket


def sample_multiview_primary_color(
    multiview_path: Optional[Path],
    fallback_text: str = "",
    hint_hex: str = "",
    hint_bucket: str = "",
) -> tuple[str, str]:
    """从 16:9 多视图上半区立体商品区域采样主色调（自动过滤 #FFFFFF 纯白底，支持上游已算 HEX 直传及纯标准库 PNG 兜底）。"""
    if multiview_path and multiview_path.is_file():
        if HAS_PIL and HAS_NUMPY and Image is not None and np is not None:
            try:
                with Image.open(multiview_path) as im:
                    im = im.convert("RGB")
                    w, h = im.size
                    crop = im.crop((int(w * 0.08), int(h * 0.12), int(w * 0.92), int(h * 0.54)))
                    crop = crop.resize((160, 90), PIL_BILINEAR)
                    arr = np.asarray(crop, dtype=np.float32).reshape(-1, 3)
                luma = 0.299 * arr[:, 0] + 0.587 * arr[:, 1] + 0.114 * arr[:, 2]
                mask = (luma < 236.0) & (luma > 12.0)
                fg = arr[mask]
                if len(fg) < 20:
                    fg = arr[luma < 245.0]
                if len(fg) == 0:
                    return "#2A2C30", "dark_tone"
                med = np.median(fg, axis=0)
                mr, mg, mb = int(med[0]), int(med[1]), int(med[2])
                return f"#{mr:02X}{mg:02X}{mb:02X}", _classify_rgb_bucket(mr / 255.0, mg / 255.0, mb / 255.0)
            except Exception:
                pass
        if HAS_PIL and Image is not None:
            try:
                with Image.open(multiview_path) as im:
                    im = im.convert("RGB")
                    w, h = im.size
                    crop = im.crop((int(w * 0.08), int(h * 0.12), int(w * 0.92), int(h * 0.54)))
                    crop = crop.resize((120, 68), PIL_BILINEAR)
                    pixels = list(crop.getdata())
                fg_p = [px for px in pixels if 12.0 < (0.299 * px[0] + 0.587 * px[1] + 0.114 * px[2]) < 236.0]
                if len(fg_p) < 20:
                    fg_p = [px for px in pixels if (0.299 * px[0] + 0.587 * px[1] + 0.114 * px[2]) < 245.0]
                if fg_p:
                    rs = sorted(p[0] for p in fg_p)
                    gs = sorted(p[1] for p in fg_p)
                    bs = sorted(p[2] for p in fg_p)
                    mid = len(fg_p) // 2
                    mr, mg, mb = rs[mid], gs[mid], bs[mid]
                    return f"#{mr:02X}{mg:02X}{mb:02X}", _classify_rgb_bucket(mr / 255.0, mg / 255.0, mb / 255.0)
            except Exception:
                pass

        stdlib_res = _sample_png_stdlib(multiview_path)
        if stdlib_res is not None:
            return stdlib_res

    clean_hex = str(hint_hex or "").strip()
    if re.match(r"^#[0-9A-Fa-f]{6}$", clean_hex):
        bucket = str(hint_bucket or "").strip()
        if not bucket:
            hr = int(clean_hex[1:3], 16) / 255.0
            hg = int(clean_hex[3:5], 16) / 255.0
            hb = int(clean_hex[5:7], 16) / 255.0
            bucket = _classify_rgb_bucket(hr, hg, hb)
        return clean_hex.upper(), bucket

    return _infer_color_from_text(fallback_text)


def _adapt_shot_for_verified_views(shot: dict[str, Any], mv_meta: dict[str, Any]) -> dict[str, Any]:
    """当上游多视图缺背面(has_back=false)或缺侧面(has_side=false)时，重写分镜参照并封死背面角度。"""
    sh = dict(shot)
    has_back = bool(mv_meta.get("has_back", True))
    has_side = bool(mv_meta.get("has_side", True))
    vref = str(sh.get("view_ref", ""))
    desc = str(sh.get("desc", ""))

    if not has_back:
        if not has_side:
            vref = "上半区正面主视图"
        elif "背" in vref:
            vref = "上半区正视图与45°前斜侧视图"
        if "背" in desc:
            replacements = [
                ("严格对照背视图展示真实背部剪裁", "仅从45°前斜侧角度展现肩线弧度、前侧廓形与下摆垂坠感（严禁转身拍背面）"),
                ("从容背影半身微转侧颜，真实展示背部平整度与下摆落位", "45°前斜侧半身行走抓拍，真实展示前胸立体剪裁、前袖笼活动量与下摆自然落位（正面及前侧向，严禁背对镜头）"),
                ("步道转身侧背半身抓拍", "步道45°前斜侧半身慢步抓拍（面向镜头斜前方）"),
                ("或侧背远眺姿态，自然展示背侧线条", "，或自然平视前斜侧远眺姿态，展现肩臂立体裁剪与前侧裤鞋轮廓"),
                ("展现侧背部接口、支架或收纳结构", "展现前侧与45°斜侧接口、支架、卡扣与调节结构"),
                ("后背", "前胸及前侧"),
                ("背面", "前侧面"),
                ("背影", "前斜侧身"),
                ("侧背", "45°前斜侧"),
            ]
            for old, new in replacements:
                desc = desc.replace(old, new)
            # 先保护正向解剖/背包词汇中的“背”字，避免误删“肩背余量”“斜挎背包”等
            protected_tokens = ("肩背", "双肩背", "背包", "挎包背带", "手背", "脚背", "椅背")
            check_desc = desc
            for pt in protected_tokens:
                check_desc = check_desc.replace(pt, "")
            if "背" in check_desc:
                parts = re.split(r"([，。；])", desc)
                rebuilt: list[str] = []
                for part in parts:
                    p_chk = part
                    for pt in protected_tokens:
                        p_chk = p_chk.replace(pt, "")
                    if "背" in p_chk:
                        rebuilt.append("保持正面与45°前斜侧视角自然构图")
                    else:
                        rebuilt.append(part)
                desc = "".join(rebuilt)

    if not has_side and ("侧视图" in vref or "侧视图" in desc):
        vref = "上半区正面主视图"
        desc = desc.replace("90°侧视图", "正面与30°微侧自然视角")

    sh["view_ref"] = vref
    sh["desc"] = desc
    return sh


def _is_back_pose(pose: dict[str, Any]) -> bool:
    if bool(pose.get("has_back_pose")):
        return True
    head_dir = str(pose.get("head_direction") or "")
    cam = str(pose.get("camera_angle") or "")
    act = str(pose.get("action_prompt_cn") or "")
    title = str(pose.get("title") or "")
    if any(tok in f"{act} {title}" for tok in ("背影", "背对", "背面", "后背")):
        return True
    if "背" in head_dir or "背" in cam:
        return True
    return False


def _infer_pose_shot_scale(raw: dict[str, Any]) -> str:
    raw_scale = str(raw.get("shot_scale") or "").strip().upper()
    if raw_scale in VALID_SHOT_SCALES:
        return raw_scale
    txt = f"{raw.get('shot_scale') or ''} {raw.get('title') or ''} {raw.get('action_prompt_cn') or ''}"
    slot = str(raw.get("slot") or "").strip().upper()
    if any(k in txt for k in ("低机位", "脚部上脚特写", "踩踏", "双脚迈步", "鞋底")):
        return "LOW_ANGLE_SHOE"
    if any(k in txt for k in ("头肩", "特写", "大头")) and any(k in txt for k in ("帽", "头", "颜", "肩")):
        return "HEAD_CLOSEUP"
    if any(k in txt for k in ("微距", "细节", "拉链", "袖口", "走线", "织纹", "掌心", "防滑")):
        return "MACRO_DETAIL"
    if any(k in txt for k in ("手部", "握持", "登山杖", "抬手")) and "全身" not in txt:
        return "HAND_DETAIL"
    if any(k in txt for k in ("胸上", "半身", "整理衣领", "扶帽")):
        return "CHEST_HALF"
    if any(k in txt for k in ("坐姿", "长椅", "石阶", "屈膝")):
        return "SEATED_FULL"
    if "七分" in txt:
        return "THREE_QUARTER"
    if "全身" in txt or slot == "FULL_BODY":
        return "FULL_BODY"
    if slot == "HALF_BODY":
        return "CHEST_HALF"
    if slot == "DYNAMIC_SEATED":
        return "SEATED_FULL"
    if slot == "DETAIL_POV":
        return "MACRO_DETAIL"
    return "THREE_QUARTER"


def _infer_pose_body_zone(raw: dict[str, Any], cat_l3: str, pmode: str, shot_scale: str) -> str:
    explicit = str(raw.get("body_zone") or "").strip().lower()
    if explicit in VALID_BODY_ZONES:
        return explicit
    if pmode == "object":
        return "object"
    txt_no_hood = _strip_hooded_garment_tokens(
        f"{raw.get('title') or ''} {raw.get('action_prompt_cn') or ''} {raw.get('asset_uid') or raw.get('pose_id') or ''}"
    )
    if shot_scale == "LOW_ANGLE_SHOE" or cat_l3 in ("跑步鞋", "板鞋/休闲鞋", "运动板鞋", "其它运动休闲鞋"):
        return "footwear"
    if any(k in txt_no_hood for k in ("脚部", "鞋面", "鞋底", "大底", "鞋履", "踩", "运动鞋")):
        return "footwear"
    if any(k in txt_no_hood for k in ("冷帽", "针织帽", "渔夫帽", "棒球帽", "雷锋帽", "帽子", "帽檐", "护耳", "面罩")):
        return "headwear"
    if any(k in txt_no_hood for k in ("手套", "护腕", "冰袖", "袖套", "掌心")):
        return "handwear"
    if cat_l3 == "运动长裤" or (any(k in txt_no_hood for k in ("裤腰", "裤脚", "卫裤", "长裤", "腿型")) and "上衣" not in txt_no_hood):
        return "lower_body"
    if _has_bag_keyword(cat_l3) or _has_bag_keyword(txt_no_hood):
        return "bag"
    return "upper_body"


def _resolve_existing_path(raw_path: str, base_dirs: list[Path]) -> str:
    s = str(raw_path or "").strip()
    if not s:
        return ""
    p = Path(s).expanduser()
    if p.is_file():
        return str(p)
    norm_s = s.replace("\\", "/").lstrip("./")
    rel_candidates = [norm_s]
    for marker in ("data/uploads/jd_visual_assets/", "uploads/jd_visual_assets/", "jd_visual_assets/"):
        if marker in norm_s:
            rel_candidates.append(norm_s.split(marker, 1)[1].lstrip("/"))
    for bd in base_dirs:
        for rc in rel_candidates:
            if not rc:
                continue
            cand = bd / rc
            if cand.is_file():
                return str(cand)
        if p.parent.name and p.parent.name not in (".", ".."):
            cand_sub = bd / p.parent.name / p.name
            if cand_sub.is_file():
                return str(cand_sub)
        cand_name = bd / p.name
        if cand_name.is_file():
            return str(cand_name)
    return ""


def _extract_camera_pitch(item: Optional[dict[str, Any]]) -> str:
    """提取镜头的机位俯仰标签（兼容顶层 camera_pitch / camera_angle 与 scene_tags 中的 pitch:*）。"""
    if not isinstance(item, dict):
        return ""
    raw_pitch = str(item.get("camera_pitch") or "").strip().lower()
    if not raw_pitch:
        raw_tags = item.get("scene_tags")
        if isinstance(raw_tags, list):
            for t in raw_tags:
                ts = str(t).strip().lower()
                if ts.startswith("pitch:"):
                    raw_pitch = ts.split(":", 1)[1].strip()
                    if raw_pitch:
                        break
    if raw_pitch:
        if raw_pitch in ("low", "low_angle", "low_angle_up", "up"):
            return "low_angle_up"
        if raw_pitch in ("high", "high_angle", "high_angle_down", "down"):
            return "high_angle_down"
        if raw_pitch in ("eye", "eye_level", "flat", "level"):
            return "eye_level"
        return raw_pitch
    ang = str(item.get("camera_angle") or "").strip().lower()
    if ang:
        if any(k in ang for k in ("仰拍", "微仰", "蹲低", "low_angle")):
            return "low_angle_up"
        if any(k in ang for k in ("俯拍", "微俯", "高机位", "高处", "high_angle")):
            return "high_angle_down"
        if any(k in ang for k in ("平视", "eye_level")):
            return "eye_level"
    return ""


def _extract_source_scale(item: Optional[dict[str, Any]]) -> str:
    """提取资产的源图景别标签（兼容顶层 source_shot_scale / shot_scale 与 scene_tags 中的 src_scale:*）。"""
    if not isinstance(item, dict):
        return ""
    sc = str(item.get("source_shot_scale") or "").strip().upper()
    if not sc:
        raw_tags = item.get("scene_tags")
        if isinstance(raw_tags, list):
            for t in raw_tags:
                ts = str(t).strip()
                if ts.lower().startswith("src_scale:"):
                    sc = ts.split(":", 1)[1].strip().upper()
                    if sc:
                        break
    if not sc:
        sc = str(item.get("shot_scale") or "").strip().upper()
    return sc


def _has_local_or_cloud_file(item: Optional[dict[str, Any]]) -> bool:
    if not isinstance(item, dict):
        return False
    fp_s = str(item.get("file_path") or "").strip()
    if fp_s and Path(fp_s).is_file():
        return True
    fu_s = str(item.get("file_url") or "").strip().lower()
    return fu_s.startswith(("http://", "https://"))


def _build_pack_sidecar_png_index(sub_dir: Path) -> dict[str, str]:
    """扫描 pose_singles 或 env_sheets 子目录，按 id / asset_uid / pose_id 映射到同目录同名图片（支持 .png/.jpg/.jpeg/.webp，兼容 v5.0 无 file_path）。"""
    mapping: dict[str, str] = {}
    if not sub_dir.is_dir():
        return mapping
    for jp in sorted(sub_dir.rglob("*.json")):
        if jp.name in ("pose_index.json", "env_index.json", "动作索引.json", "场景索引.json") or jp.name.startswith("._"):
            continue
        img_p: Optional[Path] = None
        for ext in (".png", ".jpg", ".jpeg", ".webp", ".PNG", ".JPG", ".JPEG", ".WEBP"):
            cand = jp.with_suffix(ext)
            if cand.is_file():
                img_p = cand
                break
        if img_p is None:
            continue
        try:
            obj = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(obj, dict):
            continue
        resolved = str(img_p.resolve())
        for k in (obj.get("id"), obj.get("asset_uid"), obj.get("pose_id"), jp.stem):
            tok = str(k or "").strip()
            if tok and tok not in mapping:
                mapping[tok] = resolved
                bare = tok.split(":", 1)[1] if ":" in tok else tok
                mapping.setdefault(bare, resolved)
    return mapping


def _normalize_pose_entry(
    raw: dict[str, Any],
    base_dirs: Optional[list[Path]] = None,
    id_to_png: Optional[dict[str, str]] = None,
) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("wireframe_path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp and id_to_png:
        for k in (raw.get("id"), raw.get("asset_uid"), raw.get("pose_id")):
            tok = str(k or "").strip()
            if tok and tok in id_to_png and Path(id_to_png[tok]).is_file():
                fp = id_to_png[tok]
                break
    raw_url = str(raw.get("file_url") or "").strip()
    if not fp and not raw_url.lower().startswith(("http://", "https://")):
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
    raw_cats = raw.get("suitable_categories")
    suitable_cats = [str(c).strip() for c in raw_cats if str(c).strip()] if isinstance(raw_cats, list) else []
    if not cat_l3 and suitable_cats:
        cat_l3 = suitable_cats[0]
    fp_norm = str(fp or raw_fp).replace("\\", "/")
    m_v7_cat = re.search(r"动作/(手部特写|静物平铺|静物构图|地面构图)/(?:([^/]+)/)?", fp_norm)
    sub_cat_dir = (m_v7_cat.group(2) or "").strip() if m_v7_cat else ""
    is_shape_bucket = (
        bool(raw.get("is_shape_archetype"))
        or (m_v7_cat is not None and sub_cat_dir in ("", "未分类", "通用形态桶", "_通用形态桶"))
        or cat_l3 in ("通用形态桶", "_通用形态桶")
    )
    if m_v7_cat and not cat_l3 and sub_cat_dir:
        cat_l3 = sub_cat_dir
    if cat_l3 in ("通用形态桶", "_通用形态桶"):
        cat_l3 = "_通用形态桶"
    pose_category = str(raw.get("pose_category") or "").strip().lower()
    if not pose_category and m_v7_cat:
        top_zh = m_v7_cat.group(1)
        pose_category = "handheld_closeup" if top_zh == "手部特写" else ("floor_layout" if top_zh == "地面构图" else "still_layout")
    elif not pose_category and "动作/细节展示/" in fp_norm:
        pose_category = "detail_closeup"
    strict_cat_only = False if is_shape_bucket else (
        bool(raw.get("strict_cat_only"))
        or (bool(cat_l3) and (bool(m_v7_cat) or pose_category in ("handheld_closeup", "still_layout", "floor_layout")))
    )
    shape_archetype = str(raw.get("shape_archetype") or "").strip().lower()
    pmode = str(raw.get("product_mode") or "").strip()
    if pmode not in ("wearable", "object"):
        pmode = detect_product_mode("", cat_l3)
    if pose_category == "detail_closeup":
        pmode = "wearable"
        strict_cat_only = False
    shot_scale = "MACRO_DETAIL" if (pose_category == "detail_closeup" and not str(raw.get("shot_scale") or "").strip()) else _infer_pose_shot_scale(raw)
    body_zone = _infer_pose_body_zone(raw, cat_l3, pmode, shot_scale)
    gender = _normalize_gender_token(raw.get("gender"))
    if body_zone == "object" or pmode == "object":
        gender = "none"
    elif not gender or gender == "none":
        gender = "通用"
    age_group = str(raw.get("age_group") or "all").strip().lower() or "all"
    if age_group in ("senior", "middle-aged", "middle", "elder"):
        age_group = "middle_aged"
    elif age_group in ("young", "adult"):
        age_group = "young_adult"
    if age_group not in ("young_adult", "middle_aged", "youth", "all"):
        age_group = "all"
    uid = str(raw.get("id") or raw.get("asset_uid") or raw.get("pose_id") or Path(fp).stem)
    placement = str(raw.get("placement") or "").strip().lower()
    txt = f"{raw.get('title') or ''} {raw.get('action_prompt_cn') or ''} {raw.get('micro_action_cue') or ''} {raw.get('prop_generic_desc') or ''}"
    is_feminine_pose = any(k in txt for k in ("偏娘", "兰花指", "妩媚", "扭胯", "嘟嘴", "女款"))
    is_youthful_playful = any(k in txt for k in ("比耶", "剪刀手", "吐舌", "卖萌", "歪头卖萌", "单脚踢", "单脚抬起踢出", "跳跃"))
    requires_seating = (
        placement == "wear_seat"
        or bool(raw.get("requires_seating"))
        or shot_scale == "SEATED_FULL"
        or str(raw.get("slot") or "").upper() == "DYNAMIC_SEATED"
        or any(k in txt for k in ("坐姿", "坐于", "靠坐", "长椅", "石阶", "木椅", "木凳"))
    )
    has_baked_bench = bool(raw.get("has_baked_bench")) or any(k in txt for k in ("长椅", "木条长椅", "铁艺长椅", "木质长椅"))
    raw_act = str(raw.get("action_prompt_cn") or "").strip()
    clean_act = _sanitize_action_prompt_props(_clean_corpus_meta_noise(raw_act), body_zone=body_zone)
    generic_pose_markers = (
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
    if not clean_act or any(m in clean_act for m in generic_pose_markers):
        clean_act = ""
    raw_pool = str(raw.get("pose_pool") or "").strip().upper()
    if raw_pool not in ("WEAR_FULL", "WEAR_UPPER", "WEAR_FOOT", "STILL_PAIR", "STILL_ITEM"):
        if pmode == "object" or body_zone == "object" or placement in ("flatlay", "floor_stand"):
            raw_pool = "STILL_PAIR" if any(k in txt for k in ("鞋", "靴", "跑鞋", "板鞋")) else "STILL_ITEM"
        elif body_zone == "footwear" or shot_scale == "LOW_ANGLE_SHOE":
            raw_pool = "WEAR_FOOT"
        elif body_zone != "lower_body" and (
            str(raw.get("slot") or "").strip().upper() == "HALF_BODY"
            or shot_scale in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL")
        ):
            raw_pool = "WEAR_UPPER"
        else:
            raw_pool = "WEAR_FULL"
    asset_status = str(raw.get("asset_status") or "active").strip().lower() or "active"
    return {
        "asset_uid": uid,
        "title": str(raw.get("title") or "").strip(),
        "slot": str(raw.get("slot") or "").strip().upper(),
        "pose_pool": raw_pool,
        "pose_category": pose_category,
        "strict_cat_only": strict_cat_only,
        "is_shape_archetype": is_shape_bucket,
        "shape_archetype": shape_archetype,
        "asset_status": asset_status,
        "body_zone": body_zone,
        "shot_scale": shot_scale,
        "placement": placement,
        "cat_l3": cat_l3,
        "product_mode": pmode,
        "gender": gender,
        "age_group": age_group,
        "is_feminine_pose": is_feminine_pose,
        "is_youthful_playful": is_youthful_playful,
        "requires_seating": requires_seating,
        "has_baked_bench": has_baked_bench,
        "has_back_pose": _is_back_pose(raw),
        "head_direction": str(raw.get("head_direction") or "").strip(),
        "camera_angle": str(raw.get("camera_angle") or "").strip(),
        "camera_pitch": _extract_camera_pitch(raw),
        "pose_family": str(raw.get("pose_family") or "").strip().lower(),
        "gaze_mode": str(raw.get("gaze_mode") or "").strip().lower(),
        "expression_vibe": str(raw.get("expression_vibe") or "").strip().lower(),
        "hand_gesture": str(raw.get("hand_gesture") or "").strip(),
        "prop_tag": str(raw.get("prop_tag") or "").strip().lower(),
        "prop_generic_desc": str(raw.get("prop_generic_desc") or "").strip(),
        "accessory_tags": (
            list(dict.fromkeys(
                t for t in (str(x or "").strip().lower() for x in raw["accessory_tags"])
                if t and t != "none"
            ))
            if isinstance(raw.get("accessory_tags"), list)
            else ([str(raw.get("prop_tag") or "").strip().lower()] if str(raw.get("prop_tag") or "").strip().lower() not in ("", "none") else [])
        ),
        "accessory_desc_cn": str(raw.get("accessory_desc_cn") or "").strip(),
        "expression_cue": str(raw.get("expression_cue") or "").strip(),
        "micro_action_cue": str(raw.get("micro_action_cue") or "").strip(),
        "suitable_categories": raw.get("suitable_categories") or [],
        "suitable_tags": raw.get("suitable_tags") or [],
        "scene_tags": [str(t).strip().lower() for t in (raw.get("scene_tags") or []) if str(t).strip()] if isinstance(raw.get("scene_tags"), list) else [],
        "style_vibe": str(raw.get("style_vibe") or "").strip().lower(),
        "camera_height_mode": str(raw.get("camera_height_mode") or "").strip().lower(),
        "contact_physics_cn": str(raw.get("contact_physics_cn") or "").strip(),
        "scale_anchor_cn": str(raw.get("scale_anchor_cn") or "").strip(),
        "candid_micro_expr_cn": str(raw.get("candid_micro_expr_cn") or "").strip(),
        "thirds_anchor": str(raw.get("thirds_anchor") or "").strip().lower(),
        "subject_height_ratio": (
            float(raw["subject_height_ratio"])
            if raw.get("subject_height_ratio") is not None and str(raw.get("subject_height_ratio")).strip() != ""
            else None
        ),
        "headroom_ratio": (
            float(raw["headroom_ratio"])
            if raw.get("headroom_ratio") is not None and str(raw.get("headroom_ratio")).strip() != ""
            else None
        ),
        "composition_cn": str(raw.get("composition_cn") or "").strip(),
        "governance_demote": bool(raw.get("governance_demote")),
        "action_prompt_cn": clean_act,
        "file_path": fp,
        "file_url": str(raw.get("file_url") or "").strip(),
    }


def _infer_lighting_tag(raw: dict[str, Any], pmode: str) -> str:
    explicit = str(raw.get("lighting_tag") or "").strip().lower()
    if explicit:
        return explicit
    txt = f"{raw.get('scene_type') or ''} {raw.get('title') or ''} {raw.get('env_prompt_cn') or ''} {raw.get('asset_uid') or ''}".lower()
    if any(k in txt for k in ("indoor", "window", "室内", "窗", "客厅")):
        return "indoor_window"
    if any(k in txt for k in ("camp", "bluehour", "night", "露营", "夜", "蓝调")):
        return "camp_bluehour" if pmode == "object" else "overcast_soft"
    if any(k in txt for k in ("golden", "warm", "夕阳", "暖阳", "午后")):
        return "golden_warm"
    if any(k in txt for k in ("track", "morning", "跑道", "晨", "操场")):
        return "morning_clear"
    if any(k in txt for k in ("street", "urban", "shade", "街头", "城市", "骑楼", "公园")):
        return "urban_shade"
    return "overcast_soft"


def _clean_corpus_meta_noise(text: str) -> str:
    """清除动态蒸馏语料中的工程编号、样本统计与内部标签等生图噪音。"""
    s = str(text or "").strip()
    if not s:
        return ""
    # 剥离外层工程封装前缀（保留括号外主体，或仅提取真实场景/动作描述）
    s = re.sub(r"同帖实拍全视角空镜（[^）]*）[：:]?\s*", "", s)
    s = re.sub(r"实拍动态提炼动作（[^）]*）[，,]?\s*", "", s)
    s = re.sub(r"静物通用几何构图（[^）]*）[，,]?\s*", "", s)
    s = re.sub(r"[^，,。；;]*素体线稿[，,]?\s*", "", s)
    s = re.sub(r"纯白底黑色三维包围盒线框[，,]?\s*", "", s)
    s = re.sub(r"[（(]第\s*\d+\s*/\s*\d+\s*视角[）)]", "", s)
    s = re.sub(r"[（(]基于\s*\d+\s*张样本归纳[）)]", "", s)
    s = re.sub(r"lighting_tag\s*=\s*[A-Za-z0-9_-]+", "", s, flags=re.IGNORECASE)
    s = re.sub(r"视角\s*\d+\s*/\s*\d+", "", s)
    s = re.sub(r"#\d+\s*·\s*[A-Za-z0-9_/-]+\s*·\s*", "", s)
    s = re.sub(r"#\d+\s*·\s*", "", s)
    s = re.sub(r"\b\d{2}_[^·（）\s]+\s*·\s*", "", s)
    s = re.sub(r"实拍提炼机位\s*·\s*", "", s)
    s = re.sub(r"^[，,；;：:.\s]+", "", s)
    s = re.sub(r"\s{2,}", " ", s)
    return s.strip()


def _hex_luma(hex_str: str) -> Optional[float]:
    s = str(hex_str or "").strip().lstrip("#")
    if len(s) != 6:
        return None
    try:
        r = int(s[0:2], 16)
        g = int(s[2:4], 16)
        b = int(s[4:6], 16)
    except ValueError:
        return None
    return 0.299 * r + 0.587 * g + 0.114 * b


def _normalize_env_entry(
    raw: dict[str, Any],
    base_dirs: Optional[list[Path]] = None,
    id_to_png: Optional[dict[str, str]] = None,
) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp and id_to_png:
        for k in (raw.get("id"), raw.get("asset_uid"), raw.get("post_id")):
            tok = str(k or "").strip()
            if tok and tok in id_to_png and Path(id_to_png[tok]).is_file():
                fp = id_to_png[tok]
                break
    raw_url = str(raw.get("file_url") or "").strip()
    if not fp and not raw_url.lower().startswith(("http://", "https://")):
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
    raw_cats = raw.get("suitable_categories")
    suitable_cats = [str(c).strip() for c in raw_cats if str(c).strip()] if isinstance(raw_cats, list) else []
    if not cat_l3 and suitable_cats:
        cat_l3 = suitable_cats[0]
    fp_norm = str(fp or raw_fp).replace("\\", "/")
    m_v7_cat = re.search(r"动作/(手部特写|静物平铺|静物构图|地面构图)/(?:([^/]+)/)?", fp_norm)
    sub_cat_e = (m_v7_cat.group(2) or "").strip() if m_v7_cat else ""
    is_shape_bucket_e = (
        bool(raw.get("is_shape_archetype"))
        or (m_v7_cat is not None and sub_cat_e in ("", "未分类", "通用形态桶", "_通用形态桶"))
        or cat_l3 in ("通用形态桶", "_通用形态桶")
    )
    if m_v7_cat and not cat_l3 and sub_cat_e:
        cat_l3 = sub_cat_e
    if cat_l3 in ("通用形态桶", "_通用形态桶"):
        cat_l3 = "_通用形态桶"
    pose_category = str(raw.get("pose_category") or "").strip().lower()
    if not pose_category and m_v7_cat:
        top_zh_e = m_v7_cat.group(1)
        pose_category = "handheld_closeup" if top_zh_e == "手部特写" else ("floor_layout" if top_zh_e == "地面构图" else "still_layout")
    elif not pose_category and "动作/细节展示/" in fp_norm:
        pose_category = "detail_closeup"
    strict_cat_only = False if is_shape_bucket_e else (
        bool(raw.get("strict_cat_only"))
        or (bool(cat_l3) and (bool(m_v7_cat) or pose_category in ("handheld_closeup", "still_layout", "floor_layout")))
    )
    pmode = str(raw.get("product_mode") or "").strip()
    if pmode not in ("wearable", "object"):
        pmode = detect_product_mode("", cat_l3)
    zones = raw.get("suitable_zones")
    if isinstance(zones, list):
        norm_zones = [str(z).strip().lower() for z in zones if str(z).strip().lower() in VALID_BODY_ZONES]
    else:
        norm_zones = []
    stem_source = fp or raw_fp or (raw_url.split("?", 1)[0] if raw_url else "")
    fallback_stem = Path(stem_source).stem if stem_source else ""
    uid = str(raw.get("id") or raw.get("asset_uid") or raw.get("post_id") or fallback_stem)
    scene_group_id = str(raw.get("group_id") or raw.get("scene_group_id") or "").strip()
    view_index = int(raw.get("view_index") or 0)
    m_view = re.search(r"[_-]v(\d+)\b", f"{uid} {fallback_stem}", re.IGNORECASE)
    if view_index <= 0:
        m_v5 = re.search(r"^env-\d+-(\d+)$", uid, re.IGNORECASE)
        view_index = int(m_view.group(1)) if m_view else (int(m_v5.group(1)) if m_v5 else 1)
    if not scene_group_id:
        stripped = re.sub(r"[_-]v\d+$", "", uid, flags=re.IGNORECASE)
        if m_view or "ENV-" in uid.upper():
            scene_group_id = stripped
    placement = str(raw.get("placement") or "").strip().lower()
    space_type = str(raw.get("space_type") or "").strip().lower()
    raw_src_scale = str(raw.get("source_shot_scale") or "").strip().upper()
    raw_src_area = raw.get("source_person_area_ratio")
    src_area_val: Optional[float] = float(raw_src_area) if raw_src_area is not None else None
    raw_tags_init = raw.get("scene_tags") if isinstance(raw.get("scene_tags"), list) else []
    for t in raw_tags_init:
        ts = str(t).strip()
        if not raw_src_scale and ts.lower().startswith("src_scale:"):
            raw_src_scale = ts.split(":", 1)[1].strip().upper()
        elif src_area_val is None and ts.lower().startswith("src_area:"):
            try:
                src_area_val = float(ts.split(":", 1)[1].strip())
            except ValueError:
                pass
    lighting_tag = _infer_lighting_tag(raw, pmode)
    env_variant = str(raw.get("env_variant") or "").strip().lower()
    if env_variant not in ("single", "multi_angle"):
        if m_view or "ENV-PACK-" in uid.upper() or view_index >= 2:
            env_variant = "multi_angle"
        else:
            env_variant = "single"
    env_txt = f"{raw.get('scene_type') or ''} {raw.get('title') or ''} {raw.get('env_prompt_cn') or ''} {uid}".lower()
    is_indoor = bool(raw.get("is_indoor")) if "is_indoor" in raw else any(k in env_txt for k in ("indoor", "window", "室内", "窗", "客厅", "居家", "卧室"))
    has_bench = any(k in env_txt for k in ("长椅", "木椅", "木凳", "铁艺椅", "bench", "chair"))
    if "has_seating" in raw and raw["has_seating"] is not None:
        has_seating = bool(raw["has_seating"])
    else:
        has_seating = has_bench or any(k in env_txt for k in ("石阶", "台阶", "石块", "矮墙", "矮台", "steps", "stairs"))
    raw_tags = raw.get("scene_tags")
    scene_tags = [str(t).strip().lower() for t in raw_tags if str(t).strip()] if isinstance(raw_tags, list) else []
    if not scene_tags:
        if is_indoor:
            scene_tags.append("indoor_window")
        if any(k in env_txt for k in ("street", "街头", "城市", "街角", "骑楼")):
            scene_tags.extend(["city_street", "warm_street"])
        if any(k in env_txt for k in ("trail", "mountain", "山", "林", "步道")):
            scene_tags.extend(["mountain_trail", "forest_trail"])
        if any(k in env_txt for k in ("track", "跑道", "操场")):
            scene_tags.append("running_track")
        if any(k in env_txt for k in ("park", "公园", "草坪")):
            scene_tags.append("park")
        if any(k in env_txt for k in ("camp", "露营", "木桌", "营地")):
            scene_tags.append("camp_table")
        if any(k in env_txt for k in ("night", "夜")):
            scene_tags.append("night_trail")
        if any(k in env_txt for k in ("rock", "岩", "石")):
            scene_tags.append("outdoor_rock")

    palettes = raw.get("palettes") or []
    upper_luma: Optional[float] = None
    lower_luma: Optional[float] = None
    if isinstance(palettes, list) and palettes and isinstance(palettes[0], dict):
        upper_luma = _hex_luma(str(palettes[0].get("bg_upper") or ""))
        lower_luma = _hex_luma(str(palettes[0].get("bg_lower") or ""))
    is_pitch_dark_bg = bool(upper_luma is not None and upper_luma < 32.0)
    if is_pitch_dark_bg:
        env_time_bucket = "night_dark"
    elif upper_luma is not None and upper_luma < 90.0:
        env_time_bucket = "blue_hour"
    else:
        env_time_bucket = "daylight"

    raw_env_p = str(raw.get("env_prompt_cn") or "").strip()
    clean_env_p = _clean_corpus_meta_noise(raw_env_p)
    if not clean_env_p or clean_env_p in (
        "保留实拍原图光影色温与地面墙面材质，已移除人物商品与杂物。",
        "保留实拍原图光影色温与地面墙面材质，已移除人物商品与杂物",
    ):
        if is_indoor:
            clean_env_p = "素雅室内真实生活空间，保留自然窗光过渡与地面墙面肌理"
        elif env_time_bucket == "night_dark":
            clean_env_p = "夜间户外实景空镜，纯粹深邃暗夜背景与真实地面粒子材质"
        elif env_time_bucket == "blue_hour":
            clean_env_p = "日落蓝调暮色户外实景，清冷天光与真实路面肌理"
        else:
            clean_env_p = "开阔自然户外实景，远景通透天际与真实砂石/步道地面层次"

    scene_usage = str(raw.get("scene_usage") or "").strip().lower()
    if scene_usage not in ("human", "still"):
        still_txt = f"{raw.get('title') or ''} {space_type} {placement}".lower()
        if pmode == "object" or placement == "flatlay" or any(k in still_txt for k in ("桌面", "台面", "木桌", "石桌", "平铺", "陈列台")):
            scene_usage = "still"
        else:
            scene_usage = "human"
    space_env = str(raw.get("space_env") or "").strip().lower()
    if space_env not in ("indoor", "outdoor"):
        space_env = "indoor" if is_indoor else "outdoor"
    carrier_type = str(raw.get("carrier_type") or "").strip().lower()
    fp_env_norm = str(fp or raw_fp).replace("\\", "/")
    if carrier_type not in ("human_space", "tabletop", "handheld_bg", "floor_surface"):
        if "/桌面台面/" in fp_env_norm:
            carrier_type = "tabletop"
        elif "/手持近景/" in fp_env_norm:
            carrier_type = "handheld_bg"
        elif "/地面落地/" in fp_env_norm:
            carrier_type = "floor_surface"
        elif "/人物空间/" in fp_env_norm:
            carrier_type = "human_space"
        elif placement == "floor_stand":
            carrier_type = "floor_surface"
        elif scene_usage == "still" or placement == "flatlay":
            carrier_type = "tabletop"
        else:
            carrier_type = "human_space"
    if carrier_type in ("tabletop", "handheld_bg", "floor_surface"):
        scene_usage = "still"
        pmode = "object"
        if not placement:
            placement = "floor_stand" if carrier_type == "floor_surface" else "flatlay"
    sub_surface = _infer_env_sub_surface(raw, space_env, carrier_type)
    if "/室内/" in fp_env_norm:
        space_env = "indoor"
        is_indoor = True
    elif "/室外/" in fp_env_norm:
        space_env = "outdoor"
        is_indoor = False
    season_tag = str(raw.get("season_tag") or "").strip().lower()
    green_val = float(raw.get("green_foliage_ratio") or 0.0)
    if season_tag not in ("all_season", "autumn_winter", "spring_summer"):
        if space_env == "indoor":
            season_tag = "all_season"
        elif any(k in env_txt for k in ("枯", "黄叶", "落叶", "冬", "雪", "寒", "荒漠", "沙地", "干草", "芦苇")):
            season_tag = "autumn_winter"
        elif any(k in env_txt for k in ("盛夏", "翠绿", "浓绿", "夏日", "绿林", "密林", "树荫", "热带")) or green_val > 0.30:
            season_tag = "spring_summer"
        else:
            season_tag = "all_season"
    env_asset_status = str(raw.get("asset_status") or "active").strip().lower() or "active"
    return {
        "asset_uid": uid,
        "title": str(raw.get("title") or "").strip(),
        "scene_type": str(raw.get("scene_type") or "").strip(),
        "scene_group_id": scene_group_id,
        "view_index": view_index,
        "env_variant": env_variant,
        "lighting_tag": lighting_tag,
        "is_indoor": is_indoor,
        "space_type": space_type,
        "scene_usage": scene_usage,
        "space_env": space_env,
        "carrier_type": carrier_type,
        "sub_surface": sub_surface,
        "season_tag": season_tag,
        "asset_status": env_asset_status,
        "dhash": str(raw.get("dhash") or "").strip().lower(),
        "green_foliage_ratio": green_val,
        "has_green_foliage_stat": bool(
            raw.get("has_green_foliage_stat")
            or ("green_foliage_ratio" in raw and raw.get("green_foliage_ratio") is not None)
        ),
        "placement": placement,
        "has_seating": has_seating,
        "has_bench": has_bench,
        "upper_luma": upper_luma,
        "lower_luma": lower_luma,
        "is_pitch_dark_bg": is_pitch_dark_bg,
        "env_time_bucket": env_time_bucket,
        "source_shot_scale": raw_src_scale,
        "source_person_area_ratio": src_area_val,
        "camera_pitch": _extract_camera_pitch(raw),
        "scene_tags": scene_tags,
        "suitable_zones": norm_zones,
        "suitable_categories": suitable_cats,
        "cat_l3": cat_l3,
        "product_mode": pmode,
        "style_vibe": str(raw.get("style_vibe") or "").strip().lower(),
        "camera_height_mode": str(raw.get("camera_height_mode") or "").strip().lower(),
        "floor_y": (
            float(raw["floor_y"])
            if raw.get("floor_y") is not None and str(raw.get("floor_y")).strip() != ""
            else None
        ),
        "composition_cn": str(raw.get("composition_cn") or "").strip(),
        "palettes": palettes,
        "env_prompt_cn": clean_env_p,
        "file_path": fp,
        "file_url": str(raw.get("file_url") or "").strip(),
    }


def _infer_age_group_from_card(card: dict[str, Any]) -> str:
    ag = str(card.get("age_group") or "").strip().lower()
    if ag in ("young_adult", "middle_aged", "youth"):
        return ag
    age_s = str(card.get("age") or card.get("title") or "")
    m = re.search(r"(\d{1,2})\s*岁", age_s)
    if m:
        yrs = int(m.group(1))
        if yrs >= 40:
            return "middle_aged"
        if yrs <= 17:
            return "youth"
        return "young_adult"
    if any(k in age_s for k in ("爸爸", "妈妈", "中老年", "长辈")):
        return "middle_aged"
    if any(k in age_s for k in ("大童", "少年", "少女", "青少年")):
        return "youth"
    return "young_adult"


def _strip_persona_pose_and_smile_pollution(text: str, *, keep_natural_expression: bool = False) -> str:
    """剥离人设文本中残留的墨镜/穿搭/商业冷峻僵笑及固化头姿污染词；当 keep_natural_expression=True 时保留真实日常浅笑/微神态。"""
    val = str(text or "").strip()
    if not val:
        return ""
    cleaned = re.sub(r"[她他]?[佩戴戴着戴有][^，；。\n]*(?:墨镜|太阳镜|口罩|面罩)[^，；。\n]*[，；,]?\s*", "", val)
    cleaned = re.sub(r"(?:墨镜|太阳镜|口罩)", "", cleaned)
    # 剥离原实拍人物描述中残留的原穿搭、手持道具及倚靠场景，防止覆盖主品和当前空镜
    cleaned = re.sub(r"[；;，,]?\s*(?:身穿|穿着|外穿|下穿|脚踩|手中拎着|手持|背着|斜倚|坐在|站在)[^。\n]*?(?=[，。；\n]|$)", "", cleaned)
    if not keep_natural_expression:
        # 对静态人设卡片正文剥离固化微笑与固化朝向词，交由各分镜动作与 expression_cue 动态驱动
        cleaned = re.sub(r"[，,；;、]?\s*(?:唇间|嘴角|面带|带着|露出|略带|微露)[^，；。\n]*(?:微微笑意|笑意|微笑|笑容|甜笑|露齿笑)[^，；。\n]*", "", cleaned)
        cleaned = re.sub(r"(?:微微笑意|笑意|微笑|笑容|甜笑|露齿笑|侧脸远望|微微低头|微微仰头|头微仰|低头垂眸|望向远方)", "", cleaned)
    else:
        cleaned = re.sub(r"(?:夸张大笑|露齿狂笑|哈哈大笑|商业假笑|职业假笑|目光直视镜头|冷峻)", "", cleaned)
    cleaned = re.sub(r"[，,；;]*整体散发[^。\n]*", "", cleaned)
    cleaned = re.sub(r"[，,]{2,}", "，", cleaned)
    cleaned = re.sub(r"[；;]{2,}", "；", cleaned)
    cleaned = re.sub(r"[，,]\s*[。.]", "。", cleaned)
    cleaned = re.sub(r"\n{3,}", "\n", cleaned).strip(" ，；")
    return cleaned


def _reconcile_persona_gender_and_text(card: dict[str, Any]) -> None:
    """对动态人设卡自愈性别错标并清除墨镜/口罩、穿搭残留及假笑/固化头姿污染词。"""
    if not card.get("file_path"):
        sem_txt = " ".join(
            str(card.get(k) or "") for k in ("distilled_appearance_cn", "face_bone", "hair")
        )
        has_female = (
            any(k in sem_txt for k in ("女性素人", "东亚女性", "年轻女性", "东亚素人年轻女性", "中年女性", "少女", "女青年"))
            or ("她" in sem_txt and "男性" not in sem_txt)
        ) and ("男性" not in sem_txt)
        has_male = (
            any(k in sem_txt for k in ("男性素人", "东亚男性", "年轻男性", "东亚素人年轻男性", "中年男性", "胡茬"))
        ) and ("女性" not in sem_txt)

        if has_female:
            card["gender"] = "女"
            if card.get("title"):
                t = str(card["title"]).replace("男性素人", "女性素人")
                if "男" in t and "女" not in t:
                    t = t.replace("男", "女")
                card["title"] = t
        elif has_male:
            card["gender"] = "男"
            if card.get("title"):
                t = str(card["title"]).replace("女性素人", "男性素人")
                if "女" in t and "男" not in t:
                    t = t.replace("女", "男")
                card["title"] = t

    for field in ("distilled_appearance_cn", "face_bone", "expression", "expression_management"):
        val = str(card.get(field) or "").strip()
        if not val:
            continue
        card[field] = _strip_persona_pose_and_smile_pollution(val)


def _normalize_persona_card(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> dict[str, Any]:
    card = dict(raw)
    if not card.get("asset_uid") and card.get("id"):
        cid = str(card["id"]).strip()
        card["asset_uid"] = cid if cid.startswith("persona:") else f"persona:{cid}"
    gender = _normalize_gender_token(card.get("gender"))
    if gender not in ("男", "女"):
        title_s = f"{card.get('title') or ''} {card.get('id') or ''}"
        gender = "女" if any(k in title_s for k in ("女", "妈妈", "PERSONA-F", "f0")) else "男"
    card["gender"] = gender
    card["age_group"] = _infer_age_group_from_card(card)
    raw_img = str(card.get("file_path") or card.get("image_path") or "").strip()
    resolved_fp = _resolve_existing_path(raw_img, base_dirs or []) if raw_img else ""
    card["file_path"] = resolved_fp
    if not card.get("image_path") and resolved_fp:
        card["image_path"] = resolved_fp
    _reconcile_persona_gender_and_text(card)
    card["file_url"] = str(card.get("file_url") or "").strip()
    if not card.get("expression_management"):
        card["expression_management"] = str(card.get("expression") or "下颌放松自然平视斜前方").strip()
    if not card.get("expression"):
        card["expression"] = card["expression_management"]
    if not card.get("micro_action_rules"):
        card["micro_action_rules"] = "肢体自然松弛，手部五指微屈发力真实，避免僵硬摆拍"
    if not card.get("age"):
        ag = card["age_group"]
        card["age"] = "50岁" if ag == "middle_aged" else ("19岁" if ag == "youth" else "25岁")
    if not card.get("title"):
        card["title"] = f"{card['age']}{gender}性东亚素人模特"
    card["distilled_appearance_cn"] = str(card.get("distilled_appearance_cn") or "").strip()
    if not card.get("face_bone"):
        card["face_bone"] = card["distilled_appearance_cn"] or f"自然真实东亚{gender}性骨相与原生肤质纹理"
    if not card.get("hair"):
        card["hair"] = "自然清爽日常发型"
    if not card.get("accessories"):
        card["accessories"] = "无"
    raw_mv_prompt_file = str(card.get("multiview_prompt_file") or "").strip()
    resolved_mv_prompt_file = _resolve_existing_path(raw_mv_prompt_file, base_dirs or []) if raw_mv_prompt_file else ""
    card["multiview_prompt_file"] = resolved_mv_prompt_file or raw_mv_prompt_file
    mv_prompt_cn = str(card.get("multiview_prompt_cn") or "").strip()
    if not mv_prompt_cn and resolved_mv_prompt_file:
        try:
            mv_prompt_cn = Path(resolved_mv_prompt_file).read_text(encoding="utf-8").strip()
        except Exception:
            mv_prompt_cn = ""
    card["multiview_prompt_cn"] = mv_prompt_cn
    return card


def _neutralize_legacy_outdoor_rule_text(text: str, *, is_indoor: bool = False) -> str:
    """将历史机位卡/色卡/规则文案中的旧硬核户外残留词中性化，避免污染时尚鞋服或室内实景。"""
    s = str(text or "").strip()
    if not s:
        return ""
    for bad, good in (
        ("户外长裤与徒步鞋底", "下装与鞋底"),
        ("深色徒步鞋", "深色日常鞋履"),
        ("耐磨防滑徒步鞋", "日常防滑鞋履"),
        ("户外徒步鞋", "日常鞋履"),
        ("从头顶至徒步鞋", "从头顶至鞋履"),
        ("徒步鞋底", "鞋底"),
        ("徒步鞋", "日常鞋履"),
        ("户外长裤", "日常长裤"),
    ):
        s = s.replace(bad, good)
    if is_indoor:
        for bad, good in (
            ("天空/树冠开阔空间", "上方呼吸留白空间"),
            ("天空与树冠开阔空间", "上方呼吸留白空间"),
            ("天空/树冠", "室内上方空间"),
            ("天空与树冠", "室内上方空间"),
            ("天空留白", "上方空间留白"),
            ("户外阴天自然侧顺天光", "室内柔和自然窗光"),
            ("户外自然天光", "室内柔和自然窗光"),
            ("自然日光/树荫光比反差", "室内窗光明暗自然反差"),
        ):
            s = s.replace(bad, good)
    return s


def _normalize_camera_card(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> dict[str, Any]:
    card = dict(raw)
    raw_img = str(card.get("file_path") or card.get("image_path") or "").strip()
    resolved_fp = _resolve_existing_path(raw_img, base_dirs or []) if raw_img else ""
    card["file_path"] = resolved_fp
    card["file_url"] = str(card.get("file_url") or "").strip()
    card["prompt_only"] = True if "prompt_only" not in card else bool(card.get("prompt_only"))
    # 纯文本机位规则字段归一化
    bz = card.get("body_zones") or card.get("suitable_zones") or []
    ss = card.get("shot_scales") or card.get("suitable_scales") or []
    card["body_zones"] = [str(z).strip().lower() for z in bz if str(z).strip()] if isinstance(bz, list) else []
    card["shot_scales"] = [str(s).strip().upper() for s in ss if str(s).strip()] if isinstance(ss, list) else []
    if not card.get("focal_length") and card.get("device"):
        card["focal_length"] = str(card["device"])
    if not card.get("device") and card.get("focal_length"):
        card["device"] = str(card["focal_length"])
    fr = _neutralize_legacy_outdoor_rule_text(str(card.get("framing_rule") or "").strip())
    cr = _neutralize_legacy_outdoor_rule_text(str(card.get("composition_rule") or "").strip())
    if fr:
        card["framing_rule"] = fr
    if cr:
        card["composition_rule"] = cr
    if fr and not cr:
        card["composition_rule"] = fr
    elif cr and not fr:
        card["framing_rule"] = cr
    if card.get("title"):
        card["title"] = _neutralize_legacy_outdoor_rule_text(str(card["title"]))
    if card.get("angle"):
        card["angle"] = _neutralize_legacy_outdoor_rule_text(str(card["angle"]))
    if not card.get("asset_uid") and card.get("id"):
        card["asset_uid"] = f"camera:{card['id']}"
    return card


def _normalize_lighting_rule(raw: dict[str, Any]) -> dict[str, Any]:
    rule = dict(raw)
    rule["lighting_tag"] = str(rule.get("lighting_tag") or "").strip().lower()
    sz = rule.get("suitable_zones") or rule.get("body_zones") or []
    rule["suitable_zones"] = [str(z).strip().lower() for z in sz if str(z).strip()] if isinstance(sz, list) else []
    rule["prompt_only"] = True
    if not rule.get("asset_uid") and rule.get("id"):
        rule["asset_uid"] = f"lighting:{rule['id']}"
    if not rule.get("color_rule"):
        rule["color_rule"] = str(rule.get("exposure_rule") or "白平衡准确，精准还原商品固有色").strip()
    return rule


def _is_lighting_rule_entry(raw: dict[str, Any]) -> bool:
    if str(raw.get("asset_kind") or "").lower() == "lighting_rule":
        return True
    if raw.get("lighting_tag") and not raw.get("focal_length") and not raw.get("shot_scales") and not raw.get("device"):
        return True
    return False


_STANDARD_COLOR_BUCKETS = ("dark_tone", "light_white", "vivid_accent", "earth_neutral", "cool_outdoor")
_UNIVERSAL_COLOR_CATS = {"", "通用基础", "通用基础色桶", "universal", "all", "通用"}
_DEFAULT_BUCKET_PRIMARY_HEX = {
    "dark_tone": "#2A2C30",
    "light_white": "#EDEBE5",
    "vivid_accent": "#C84B31",
    "earth_neutral": "#8B7B65",
    "cool_outdoor": "#5B7888",
}


def _canonical_color_bucket(raw_key: str, val: dict[str, Any]) -> str:
    b = str(val.get("bucket") or "").strip().lower()
    if b in _STANDARD_COLOR_BUCKETS:
        return b
    k = str(raw_key or "").strip().lower()
    for prefix in ("color:", "color-", "color_"):
        if k.startswith(prefix):
            k = k[len(prefix):]
    k = k.replace("-", "_")
    if k in _STANDARD_COLOR_BUCKETS:
        return k
    return b or k or "dark_tone"


def _hex_to_rgb_norm(hex_color: str) -> Optional[tuple[float, float, float]]:
    h = str(hex_color or "").strip().lstrip("#")
    if len(h) == 3:
        h = "".join(c * 2 for c in h)
    if len(h) != 6:
        return None
    try:
        return int(h[0:2], 16) / 255.0, int(h[2:4], 16) / 255.0, int(h[4:6], 16) / 255.0
    except ValueError:
        return None


def _rgb_distance(hex_a: str, hex_b: str) -> float:
    ra = _hex_to_rgb_norm(hex_a)
    rb = _hex_to_rgb_norm(hex_b)
    if ra is None or rb is None:
        return 1.2
    return ((ra[0] - rb[0]) ** 2 + (ra[1] - rb[1]) ** 2 + (ra[2] - rb[2]) ** 2) ** 0.5


def _infer_color_card_metadata(raw_key: str, rule: dict[str, Any]) -> dict[str, Any]:
    """归一化色卡类目、适用部位、主品标准色系（5 大桶）、代表色 HEX 与中文细分色调名。"""
    out = dict(rule or {})
    raw_id = str(out.get("id") or "").strip()
    if not raw_id and str(raw_key).upper().startswith("COLOR-"):
        raw_id = str(raw_key).strip()
    uid = str(out.get("asset_uid") or "").strip()
    if not raw_id and uid.startswith("color:"):
        raw_id = uid.split(":", 1)[1].strip()
    if raw_id:
        out["id"] = raw_id
    if not uid and raw_id:
        out["asset_uid"] = f"color:{raw_id}"

    canon = _canonical_color_bucket(raw_key, out)
    bucket_str = str(out.get("bucket") or canon).strip().lower()
    if not bucket_str:
        bucket_str = canon
    out["bucket"] = bucket_str

    raw_cat = str(out.get("cat_l3") or out.get("cate3") or "").strip()
    if raw_cat in ("通用基础色桶", "universal", "all", "通用"):
        raw_cat = "通用基础"

    looks_universal_key = (
        canon in _STANDARD_COLOR_BUCKETS
        and bucket_str in _STANDARD_COLOR_BUCKETS
        and not raw_id.upper().startswith("COLOR-DYN-")
    )
    if "is_universal" in out and isinstance(out["is_universal"], bool):
        is_universal = bool(out["is_universal"])
    else:
        is_universal = (raw_cat in _UNIVERSAL_COLOR_CATS) or looks_universal_key

    cat_l3 = "通用基础" if is_universal else raw_cat
    if not cat_l3:
        cat_l3 = "通用基础"
        is_universal = True
    out["cat_l3"] = cat_l3
    out["is_universal"] = is_universal

    body_zone = str(out.get("body_zone") or "").strip().lower()
    if body_zone not in VALID_BODY_ZONES:
        body_zone = ""
    if not body_zone and not is_universal:
        for bz in VALID_BODY_ZONES:
            if f"_{bz}_" in bucket_str or bucket_str.endswith(f"_{bz}") or f"_{bz}_" in raw_key.lower():
                body_zone = bz
                break
    out["body_zone"] = body_zone

    primary_hex = str(out.get("primary_hex") or "").strip()
    if _hex_to_rgb_norm(primary_hex) is None:
        zo = out.get("zone_overrides") if isinstance(out.get("zone_overrides"), dict) else {}
        zone_map = zo.get(body_zone) if body_zone and isinstance(zo.get(body_zone), dict) else {}
        cand_hex = ""
        if body_zone == "lower_body":
            cand_hex = str(zone_map.get("lower_garment_hex") or "")
        elif body_zone == "footwear":
            cand_hex = str(zone_map.get("footwear_hex") or "")
        elif body_zone == "upper_body":
            cand_hex = str(zone_map.get("upper_garment_hex") or zone_map.get("outerwear_hex") or "")
        elif isinstance(zo.get("upper_body"), dict):
            cand_hex = str(zo["upper_body"].get("upper_garment_hex") or "")
        if _hex_to_rgb_norm(cand_hex) is not None:
            primary_hex = cand_hex.strip().upper()
    base_bkt = str(out.get("base_bucket") or "").strip().lower()
    if base_bkt not in _STANDARD_COLOR_BUCKETS:
        if canon in _STANDARD_COLOR_BUCKETS:
            base_bkt = canon
        elif bucket_str in _STANDARD_COLOR_BUCKETS:
            base_bkt = bucket_str
        elif _hex_to_rgb_norm(primary_hex) is not None:
            rn, gn, bn = _hex_to_rgb_norm(primary_hex)  # type: ignore[misc]
            base_bkt = _classify_rgb_bucket(rn, gn, bn)
        elif "dark_neutral" in bucket_str:
            base_bkt = "dark_tone"
        elif "light_neutral" in bucket_str:
            base_bkt = "light_white"
        elif "vivid" in bucket_str:
            base_bkt = "vivid_accent"
        elif any(t in bucket_str for t in ("hue_05_", "hue_06_", "hue_07_", "hue_08_", "hue_09_")):
            base_bkt = "cool_outdoor"
        else:
            base_bkt = "earth_neutral"
    if _hex_to_rgb_norm(primary_hex) is None:
        primary_hex = _DEFAULT_BUCKET_PRIMARY_HEX.get(base_bkt, "#2A2C30")

    out["base_bucket"] = base_bkt
    out["primary_hex"] = primary_hex

    color_family = str(out.get("color_family") or "").strip()
    if not color_family and not is_universal:
        lbl = str(out.get("label") or "").strip()
        if "·" in lbl:
            color_family = lbl.split("·", 1)[0].strip()
    out["color_family"] = color_family
    return out


def _merge_color_matrix(
    default_matrix: dict[str, Any],
    incoming: dict[str, Any],
    base_dirs: Optional[list[Path]] = None,
) -> dict[str, Any]:
    merged = {
        k: _infer_color_card_metadata(k, dict(v))
        for k, v in (default_matrix or {}).items()
        if isinstance(v, dict)
    }
    for raw_k, raw_v in (incoming or {}).items():
        if not isinstance(raw_v, dict):
            continue
        inf_in = _infer_color_card_metadata(raw_k, raw_v)
        canon = _canonical_color_bucket(raw_k, inf_in)
        is_base_slot = bool(inf_in.get("is_universal")) and canon in _STANDARD_COLOR_BUCKETS
        store_key = canon if is_base_slot else (str(inf_in.get("bucket") or raw_k or canon).strip() or canon)
        base_v = dict(merged.get(store_key) or {}) if is_base_slot else {}
        base_zo = dict(base_v.get("zone_overrides") or {}) if isinstance(base_v.get("zone_overrides"), dict) else {}
        inc_zo = raw_v.get("zone_overrides") if isinstance(raw_v.get("zone_overrides"), dict) else {}
        merged_zo = dict(base_zo)
        for zk, zv in inc_zo.items():
            if isinstance(zv, dict):
                zbase = dict(merged_zo.get(zk) or {})
                zbase.update(zv)
                merged_zo[zk] = zbase
        base_v.update(inf_in)
        if merged_zo:
            base_v["zone_overrides"] = merged_zo
        raw_img = str(raw_v.get("file_path") or raw_v.get("image_path") or raw_v.get("relative_path") or "").strip()
        if raw_img:
            fp = _resolve_existing_path(raw_img, base_dirs or [])
            if fp:
                base_v["file_path"] = fp
        merged[store_key] = _infer_color_card_metadata(store_key, base_v)
    return merged


def load_assets_and_defaults(assets_index_path: Optional[Path] = None) -> dict[str, Any]:
    """加载内置规则骨架 + 后端资产快照 JSON（或本地资产库目录），向后兼容 v2.2 / v3.x 历史格式。"""
    bundle = json.loads(DEFAULT_ASSETS_PATH.read_text(encoding="utf-8"))
    default_personas = [_normalize_persona_card(c) for c in (bundle.get("persona_cards") or []) if isinstance(c, dict)]
    default_cameras = [
        _normalize_camera_card(c)
        for c in (bundle.get("camera_rules") or bundle.get("camera_lighting_cards") or [])
        if isinstance(c, dict)
    ]
    default_lightings = [_normalize_lighting_rule(c) for c in (bundle.get("lighting_rules") or []) if isinstance(c, dict)]
    poses: list[dict[str, Any]] = []
    env_sheets: list[dict[str, Any]] = []
    loaded_personas: list[dict[str, Any]] = []
    loaded_cameras: list[dict[str, Any]] = []
    loaded_lightings: list[dict[str, Any]] = []
    snapshot_provided = False
    custom_color_loaded = False
    is_v7_pack = False

    if assets_index_path:
        p = assets_index_path.expanduser()
        if p.is_file():
            snapshot_provided = True
            try:
                snap = json.loads(p.read_text(encoding="utf-8"))
            except Exception:
                snap = {}
            resolved_p = p.resolve()
            base_dirs = list(dict.fromkeys([resolved_p.parent, *list(resolved_p.parents)[:4]]))
            if isinstance(snap, dict):
                snap_schema = str(snap.get("schema_version") or "").strip()
                snap_scheme = str(snap.get("naming_scheme") or "").strip()
                if snap_schema.startswith("7.") or snap_scheme in ("chinese_hierarchical_v7", "chinese_minimal_v73"):
                    is_v7_pack = True
                if isinstance(snap.get("category_shot_recipes"), dict) and snap["category_shot_recipes"]:
                    bundle["category_shot_recipes"] = snap["category_shot_recipes"]
                    is_v7_pack = True
                if isinstance(snap.get("color_harmony_matrix"), dict) and snap["color_harmony_matrix"]:
                    custom_color_loaded = True
                    bundle["color_harmony_matrix"] = _merge_color_matrix(
                        bundle.get("color_harmony_matrix") or {},
                        snap["color_harmony_matrix"],
                        base_dirs,
                    )
                if isinstance(snap.get("persona_cards"), list) and snap["persona_cards"]:
                    loaded_personas = [_normalize_persona_card(c, base_dirs) for c in snap["persona_cards"] if isinstance(c, dict)]
                raw_cams = snap.get("camera_rules") or snap.get("camera_lighting_cards") or []
                if isinstance(raw_cams, list):
                    for c in raw_cams:
                        if not isinstance(c, dict):
                            continue
                        if _is_lighting_rule_entry(c):
                            loaded_lightings.append(_normalize_lighting_rule(c))
                        else:
                            loaded_cameras.append(_normalize_camera_card(c, base_dirs))
                raw_lights = snap.get("lighting_rules") or []
                if isinstance(raw_lights, list):
                    for lr in raw_lights:
                        if isinstance(lr, dict):
                            loaded_lightings.append(_normalize_lighting_rule(lr))
                for row in snap.get("poses") or []:
                    if isinstance(row, dict):
                        norm = _normalize_pose_entry(row, base_dirs)
                        if norm:
                            poses.append(norm)
                for row in snap.get("env_sheets") or []:
                    if isinstance(row, dict):
                        norm = _normalize_env_entry(row, base_dirs)
                        if norm:
                            env_sheets.append(norm)
        elif p.is_dir():
            snapshot_provided = True
            pack_dir = p
            for cand_name in ("系统视觉资产包", "03_system_assets_pack", "system_assets_pack"):
                if (p / cand_name).is_dir():
                    pack_dir = p / cand_name
                    break
            resolved_pack = pack_dir.resolve()
            base_dirs = list(dict.fromkeys([
                pack_dir,
                resolved_pack,
                pack_dir / "规则",
                pack_dir / "色卡",
                pack_dir / "动作",
                pack_dir / "动作" / "人物",
                pack_dir / "动作" / "静物",
                pack_dir / "动作" / "人物全身",
                pack_dir / "动作" / "人物坐姿",
                pack_dir / "动作" / "人物上半身",
                pack_dir / "动作" / "人物下半身",
                pack_dir / "动作" / "细节展示",
                pack_dir / "动作" / "人物半身",
                pack_dir / "动作" / "下肢鞋履",
                pack_dir / "动作" / "手部特写",
                pack_dir / "动作" / "静物平铺",
                pack_dir / "动作" / "静物构图",
                pack_dir / "动作" / "地面构图",
                pack_dir / "动作" / "人物动作",
                pack_dir / "动作" / "静物动作",
                pack_dir / "场景",
                pack_dir / "场景" / "人物空间",
                pack_dir / "场景" / "桌面台面",
                pack_dir / "场景" / "手持近景",
                pack_dir / "场景" / "地面落地",
                pack_dir / "场景" / "室内",
                pack_dir / "场景" / "室外",
                pack_dir / "场景" / "人物场景",
                pack_dir / "场景" / "静物场景",
                pack_dir / "cards",
                pack_dir / "cards" / "personas",
                pack_dir / "cards" / "cameras",
                pack_dir / "color_harmony",
                pack_dir / "pose_singles",
                pack_dir / "env_sheets",
                *list(resolved_pack.parents)[:4],
            ]))
            for mf_cand in (pack_dir / "规则" / "资产清单.json", pack_dir / "资产清单.json"):
                if mf_cand.is_file():
                    try:
                        mf_obj = json.loads(mf_cand.read_text(encoding="utf-8"))
                        if str(mf_obj.get("schema_version") or "").startswith("7.") or str(mf_obj.get("naming_scheme") or "") in ("chinese_hierarchical_v7", "chinese_minimal_v73"):
                            is_v7_pack = True
                    except Exception:
                        pass
                    break
            if (
                (pack_dir / "动作" / "静物平铺").is_dir()
                or (pack_dir / "动作" / "细节展示").is_dir()
                or (pack_dir / "动作" / "静物构图").is_dir()
                or (pack_dir / "动作" / "手部特写").is_dir()
                or (pack_dir / "动作" / "地面构图").is_dir()
                or (pack_dir / "动作" / "静物").is_dir()
                or (pack_dir / "场景" / "人物空间").is_dir()
            ):
                is_v7_pack = True
            for rec_p in (
                pack_dir / "规则" / "类目镜头配方.json",
                pack_dir / "cards" / "category_shot_recipes.json",
            ):
                if rec_p.is_file():
                    try:
                        rec_obj = json.loads(rec_p.read_text(encoding="utf-8"))
                        if isinstance(rec_obj, dict):
                            bundle["category_shot_recipes"] = rec_obj
                    except Exception:
                        pass
                    break
            for ch_p in (
                pack_dir / "规则" / "色卡矩阵.json",
                pack_dir / "色卡" / "色卡矩阵.json",
                pack_dir / "color_harmony" / "color_harmony_matrix.json",
            ):
                if ch_p.is_file():
                    snap_ch = json.loads(ch_p.read_text(encoding="utf-8"))
                    if isinstance(snap_ch, dict) and snap_ch:
                        custom_color_loaded = True
                        bundle["color_harmony_matrix"] = _merge_color_matrix(
                            bundle.get("color_harmony_matrix") or {},
                            snap_ch,
                            base_dirs,
                        )
                    break
            for per_p in (
                pack_dir / "规则" / "素人骨相卡.json",
                pack_dir / "cards" / "persona_cards.json",
            ):
                if per_p.is_file():
                    raw_per = json.loads(per_p.read_text(encoding="utf-8"))
                    if isinstance(raw_per, list) and raw_per:
                        loaded_personas = [_normalize_persona_card(c, base_dirs) for c in raw_per if isinstance(c, dict)]
                    break
            for cp in (
                pack_dir / "规则" / "机位规则.json",
                pack_dir / "cards" / "camera_rules.json",
                pack_dir / "cards" / "camera_lighting_cards.json",
            ):
                if cp.is_file():
                    raw_cam = json.loads(cp.read_text(encoding="utf-8"))
                    if isinstance(raw_cam, list) and raw_cam:
                        loaded_cameras = [_normalize_camera_card(c, base_dirs) for c in raw_cam if isinstance(c, dict)]
                        break
            for light_rule_p in (
                pack_dir / "规则" / "光影规则.json",
                pack_dir / "cards" / "lighting_rules.json",
            ):
                if light_rule_p.is_file():
                    raw_light = json.loads(light_rule_p.read_text(encoding="utf-8"))
                    if isinstance(raw_light, list) and raw_light:
                        loaded_lightings = [_normalize_lighting_rule(c) for c in raw_light if isinstance(c, dict)]
                    break
            for pose_sub_dir, pose_idx in (
                (pack_dir / "动作", pack_dir / "规则" / "动作索引.json"),
                (pack_dir / "动作", pack_dir / "动作" / "动作索引.json"),
                (pack_dir / "pose_singles", pack_dir / "pose_singles" / "pose_index.json"),
            ):
                if pose_idx.is_file():
                    pose_id_map = _build_pack_sidecar_png_index(pose_sub_dir)
                    for row in json.loads(pose_idx.read_text(encoding="utf-8")):
                        if isinstance(row, dict):
                            norm = _normalize_pose_entry(row, base_dirs, pose_id_map)
                            if norm:
                                poses.append(norm)
                    break
            for env_sub_dir, env_idx in (
                (pack_dir / "场景", pack_dir / "规则" / "场景索引.json"),
                (pack_dir / "场景", pack_dir / "场景" / "场景索引.json"),
                (pack_dir / "env_sheets", pack_dir / "env_sheets" / "env_index.json"),
            ):
                if env_idx.is_file():
                    env_id_map = _build_pack_sidecar_png_index(env_sub_dir)
                    for row in json.loads(env_idx.read_text(encoding="utf-8")):
                        if isinstance(row, dict):
                            norm = _normalize_env_entry(row, base_dirs, env_id_map)
                            if norm:
                                env_sheets.append(norm)
                    break

    # 若快照/本地卡池暂缺 middle_aged / youth 人设卡，从内置 default_assets 安全补全，确保不退回青年模特
    if loaded_personas:
        existing_groups = {(c.get("age_group"), c.get("gender")) for c in loaded_personas}
        merged_personas = list(loaded_personas)
        for dc in default_personas:
            if (dc.get("age_group"), dc.get("gender")) not in existing_groups:
                merged_personas.append(dc)
        bundle["persona_cards"] = merged_personas
    else:
        bundle["persona_cards"] = default_personas

    bundle["camera_rules"] = loaded_cameras if loaded_cameras else default_cameras
    bundle["camera_lighting_cards"] = bundle["camera_rules"]
    bundle["lighting_rules"] = loaded_lightings if loaded_lightings else default_lightings
    bundle["poses"] = poses
    bundle["env_sheets"] = env_sheets
    has_any_custom_asset = bool(
        poses
        or env_sheets
        or loaded_personas
        or loaded_cameras
        or loaded_lightings
        or custom_color_loaded
    )
    bundle["snapshot_provided"] = snapshot_provided
    bundle["snapshot_empty"] = bool(snapshot_provided and not has_any_custom_asset)
    if not is_v7_pack:
        if any(
            str(p.get("pose_category") or "") in ("handheld_closeup", "still_layout", "floor_layout")
            or bool(p.get("is_shape_archetype"))
            for p in poses
        ) or any(
            str(e.get("carrier_type") or "") == "floor_surface"
            for e in env_sheets
        ):
            is_v7_pack = True
    bundle["is_v7_pack"] = is_v7_pack
    return bundle


def select_persona_card(
    persona_cards: list[dict[str, Any]],
    target_info: dict[str, Any],
    seed_int: int,
    slot_idx: int,
    used_persona_ids: Optional[set[str]] = None,
) -> dict[str, Any]:
    """SKU 优先选人设卡: 先锁 age_group，再锁 gender，并剔除同 SKU 历史已用过的素人以杜绝跨帖撞脸。"""
    target_age = target_info.get("target_age_group") or "young_adult"
    target_gender = target_info.get("target_gender") or "通用"

    age_pool = [c for c in persona_cards if c.get("age_group") == target_age]
    if not age_pool:
        age_pool = [c for c in persona_cards if c.get("age_group") == "young_adult"] or list(persona_cards)

    if target_gender in ("男", "女"):
        gender_pool = [c for c in age_pool if c.get("gender") == target_gender]
        if gender_pool:
            age_pool = gender_pool

    if used_persona_ids:
        unused_pool = [
            c for c in age_pool
            if str(c.get("id") or "").strip() not in used_persona_ids
            and str(c.get("asset_uid") or "").strip() not in used_persona_ids
        ]
        if unused_pool:
            age_pool = unused_pool

    # 解除 img_pool 有图优先死锁，采用互质步长避开偶数容量池的奇偶半区碰撞
    return age_pool[(seed_int // 3 + slot_idx * 3) % len(age_pool)]


def _sanitize_action_prompt_props(text: str, body_zone: str = "") -> str:
    """清洗动作文本中残留的非主品致幻道具与旧背景词（手机/书本/水杯/镜子自拍/台阶/岩壁/踩雪等）。"""
    s = str(text or "").strip()
    if not s:
        return ""
    patterns = [
        r"[，,；;]?\s*(?:站在|站立于|置身于|处于)?(?:绿植丛中|密林中|树林中|雪地上|岩石旁|台阶上|阶梯上|试衣间|落地镜前)",
        r"[，,；;]?\s*(?:低头|抬头|一手|双手|单手|左手|右手)?(?:轻握|拿着|握着|持着|举着|盯着|看着|刷着|玩着|轻啜)(?:手中)?(?:手机|智能手机|书本|杂志|饮品|咖啡杯|纸杯|水杯|热饮|奶茶|登山杖|绳索)",
        r"[，,；;]?\s*(?:对镜|对着镜子|对着落地镜)(?:自拍|拍照|抓拍)?",
        r"[，,；;]?\s*(?:攀爬岩壁|徒手攀岩|踩雪前行|踩在雪地上)",
    ]
    for pat in patterns:
        s = re.sub(pat, "", s)
    if str(body_zone or "").strip().lower() != "bag":
        s = re.sub(r"[，,；;]?\s*(?:背着|单肩背|斜挎|手拎|提着)(?:白色|黑色|素色|帆布)?(?:双肩包|单肩包|斜挎包|手提包|手提袋|帆布包|背包|挎包)", "", s)
    for tok, rep in (
        ("绿植丛中", "自然实景中"),
        ("对镜自拍", "自然随拍"),
        ("自拍", "抓拍"),
        ("踩雪", "漫步"),
    ):
        s = s.replace(tok, rep)
    s = re.sub(r"[，,]{2,}", "，", s)
    s = re.sub(r"[；;]{2,}", "；", s)
    s = re.sub(r"^[，,；;。]+", "", s).strip()
    return s


def _pose_is_forbidden_for_zone(pose: dict[str, Any], body_zone: str) -> bool:
    pscale = str(pose.get("shot_scale") or "").upper()
    pzone = str(pose.get("body_zone") or "").lower()
    txt = f"{pose.get('title') or ''} {pose.get('action_prompt_cn') or ''}"
    if body_zone in ("headwear", "handwear", "upper_body", "bag"):
        if pzone == "footwear" or pscale == "LOW_ANGLE_SHOE":
            return True
        if any(k in txt for k in ("脚部上脚特写", "踩踏", "鞋面", "鞋底", "大底齿纹")):
            return True
    if body_zone == "headwear" and pscale == "FULL_BODY" and pzone != "headwear":
        return True
    if body_zone == "bag" and pscale == "HEAD_CLOSEUP":
        return True
    if body_zone == "footwear" and pscale in ("HEAD_CLOSEUP", "CHEST_HALF"):
        return True
    return False


_SPECIALTY_TAG_KEYWORDS: dict[str, tuple[str, ...]] = {
    "jade_uv_darkroom": ("玉", "翡翠", "鉴玉", "文玩", "紫光", "365nm", "darkroom"),
    "indoor_desk_dark": ("暗光", "黑桌", "深色桌面", "暗室", "台面微距", "dark_desk", "indoor_desk"),
    "swimming_pool": ("泳池", "游泳", "pool", "水下", "室内馆"),
    "indoor_arena": ("球馆", "室内场馆", "台球", "arena"),
}


_ENV_GREEN_RATIO_CACHE: dict[str, float] = {}


def _env_green_foliage_ratio(file_path: str) -> float:
    fp = str(file_path or "").strip()
    if not fp:
        return 0.0
    if fp in _ENV_GREEN_RATIO_CACHE:
        return _ENV_GREEN_RATIO_CACHE[fp]
    ratio = 0.0
    if HAS_PIL and HAS_NUMPY and Image is not None and np is not None:
        try:
            p = Path(fp).expanduser()
            if p.is_file() and p.stat().st_size > 2048:
                with Image.open(p) as im:
                    small = im.convert("RGB").resize((64, 64), PIL_BILINEAR)
                    arr = np.asarray(small, dtype=np.float32)
                    r, g, b = arr[:, :, 0], arr[:, :, 1], arr[:, :, 2]
                    green_mask = (g > r * 1.15) & (g > b * 1.20) & (g > 55.0)
                    ratio = float(green_mask.mean())
        except Exception:
            ratio = 0.0
    _ENV_GREEN_RATIO_CACHE[fp] = ratio
    return ratio


def _infer_sku_target_style_vibe(
    prod_mode: str,
    body_zone: str,
    cat_l3: str,
    garment_profile: Optional[dict[str, Any]],
) -> str:
    txt = f"{cat_l3 or ''} {(garment_profile or {}).get('sku_name_hint') or ''}".lower()
    if any(k in txt for k in ("冲锋衣", "登山", "徒步", "露营", "帐篷", "户外", "溯溪", "钓鱼", "滑雪")) and not (garment_profile or {}).get("is_fashion_shoe") and not (garment_profile or {}).get("is_casual_bag"):
        return "outdoor_gorpcore"
    if any(k in txt for k in ("跑步", "训练", "健身", "瑜伽", "篮球", "羽毛球", "网球", "足球", "球鞋", "泳衣", "运动")) and not (garment_profile or {}).get("is_casual_bag"):
        return "sport_energetic"
    if any(k in txt for k in ("睡衣", "家居", "拖鞋", "家纺", "床品", "被套", "毛毯", "抱枕", "沙发")):
        return "cozy_home"
    if any(k in txt for k in ("键盘", "鼠标", "耳机", "音响", "水杯", "保温杯", "护肤", "面霜", "洗面奶", "台灯", "显示器")) or (garment_profile or {}).get("is_3c_digital"):
        return "desk_minimal"
    if any(k in txt for k in ("衬衫", "西装", "风衣", "大衣", "通勤", "乐福鞋", "皮鞋", "德训鞋", "斜挎包", "玛丽珍", "粗跟", "高跟", "时尚女鞋", "流行男鞋", "手提包", "帆布包")):
        return "urban_cleanfit"
    return ""


def score_env_for_sku(
    env: dict[str, Any],
    prod_mode: str,
    body_zone: str,
    cat_l3: str,
    garment_profile: Optional[dict[str, Any]],
    env_mode: str = "multi_angle",
    lighting_style: str = "jd_daylight",
) -> tuple[float, list[str]]:
    """v4.0.0 语义空镜评分：结合 product_mode、body_zone、scene_affinity_tags、palettes 明度测光、植被季节降权与专项场景门禁。"""
    score = 0.0
    matched_tags: list[str] = []
    if env.get("product_mode") == prod_mode:
        score += 10.0
    else:
        score -= 50.0
    if body_zone in (env.get("suitable_zones") or []):
        score += 8.0
    env_cats = {str(env.get("cat_l3") or "").strip()} | {
        str(c).strip() for c in (env.get("suitable_categories") or []) if str(c).strip()
    }
    if cat_l3 and cat_l3 in env_cats:
        score += 10.0

    env_tags = {str(t).strip().lower() for t in (env.get("scene_tags") or []) if str(t).strip()}
    env_txt = (
        f"{env.get('title') or ''} {env.get('scene_type') or ''} "
        f"{env.get('env_prompt_cn') or ''} {env.get('asset_uid') or ''}"
    ).lower()

    profile = garment_profile or {}
    for tag in (profile.get("scene_affinity_tags") or []):
        t = str(tag).strip().lower()
        if t and t in env_tags:
            score += 5.0
            matched_tags.append(t)

    l_style = str(lighting_style or "jd_daylight").strip().lower()
    if prod_mode == "wearable":
        is_dark_bg = bool(env.get("is_pitch_dark_bg"))
        t_bucket = str(env.get("env_time_bucket") or "daylight")
        if l_style == "night_flash":
            if is_dark_bg or t_bucket == "night_dark":
                score += 15.0
        elif l_style == "blue_hour_flash":
            if t_bucket == "blue_hour":
                score += 12.0
            elif is_dark_bg:
                score -= 8.0
        else:
            # jd_daylight（默认）：严格规避死黑夜景空镜，保证服饰类目合规律与固有色还原
            if is_dark_bg or t_bucket == "night_dark":
                score -= 18.0
            elif t_bucket == "daylight":
                score += 4.0

        # 商品温感季节适配（3 维正交硬隔离规则）：重冬装大幅降权春夏浓绿，轻夏装大幅降权秋冬枯景
        temp_tier = str(profile.get("temp_tier") or "MID_TRANSITION").upper()
        env_season = str(env.get("season_tag") or "all_season").lower()
        env_space = str(env.get("space_env") or ("indoor" if env.get("is_indoor") else "outdoor")).lower()
        if temp_tier == "HEAVY_WINTER":
            green_ratio = float(
                env.get("_group_avg_green")
                if "_group_avg_green" in env
                else (env.get("green_foliage_ratio") or 0.0)
            )
            if env_season == "spring_summer":
                score -= 80.0 if green_ratio > 0.36 else 45.0
            elif env_season == "autumn_winter":
                score += 5.0
            elif env_season == "all_season":
                if green_ratio > 0.36:
                    score -= 45.0
                else:
                    score += 4.0
        elif temp_tier == "LIGHT_SUMMER":
            if env_season == "autumn_winter":
                score -= 80.0
            elif env_season == "spring_summer":
                score += 8.0
            elif env_season == "all_season":
                score += 4.0
        if profile.get("prefer_outdoor") and env_space == "indoor":
            score -= 22.0
        if profile.get("prefer_indoor"):
            if env_space == "outdoor":
                score -= 35.0
            elif env_space == "indoor":
                score += 12.0
        # 瑜伽服/时尚鞋/轻奢通勤包/儿童静物小包 跨场景防违和门禁
        if profile.get("is_yoga"):
            if any(k in env_txt for k in ("篮球", "球场", "攀岩", "岩壁", "铁皮柜", "储物柜", "冰河", "雪山")):
                score -= 120.0
            elif env_space == "indoor" or any(k in env_txt for k in ("草坪", "公园", "瑜伽", "客厅", "木地板", "窗")):
                score += 8.0
        if profile.get("is_fashion_shoe") or profile.get("is_casual_bag"):
            if any(k in env_txt for k in ("储物柜", "铁皮柜", "冰河", "峡谷", "攀岩", "岩壁", "登山陡坡")):
                score -= 90.0
            elif any(k in env_txt for k in ("街", "咖啡", "木", "砖", "窗", "室内", "商圈", "巷")):
                score += 6.0
    elif prod_mode == "object":
        c_prof = (profile.get("carrier_profile") if isinstance(profile, dict) else None) or _infer_object_carrier_profile(cat_l3, str(profile.get("sku_name_hint") or ""))
        if profile.get("is_child_mini_bag"):
            # 儿童迷你小包复用日常室内/公园/街角空镜做家长手持或台面静物，过滤极限户外/储物柜场景
            if any(k in env_txt for k in ("冰河", "雪山", "攀岩", "岩壁", "储物柜", "铁皮柜", "峡谷", "夜钓", "陡坡")):
                score -= 90.0
            elif any(k in env_txt for k in ("室内", "客厅", "窗", "木", "草坪", "公园", "街", "咖啡", "步道", "小巷")):
                score += 12.0
        elif not _is_env_carrier_allowed_for_sku(env, prod_mode, c_prof):
            score -= 120.0
        if profile.get("is_3c_digital"):
            env_space = str(env.get("space_env") or ("indoor" if env.get("is_indoor") else "outdoor")).lower()
            if env_space == "indoor":
                score += 14.0
            if str(env.get("carrier_type") or "") == "tabletop":
                score += 6.0
        env_car = str(env.get("carrier_type") or "").strip().lower()
        if env_car == "tabletop":
            sub_s = str(env.get("sub_surface") or _infer_env_sub_surface(env, str(env.get("space_env") or "indoor"), env_car)).strip().lower()
            pref_subs = list(c_prof.get("preferred_sub_surfaces") or [])
            forb_subs = list(c_prof.get("forbidden_sub_surfaces") or [])
            if sub_s and sub_s in pref_subs:
                score += 16.0
            elif sub_s and sub_s in forb_subs:
                score -= 45.0

    if profile.get("is_indoor_specialty"):
        spec_matched = False
        for stag in (profile.get("specialty_tags") or []):
            st = str(stag).strip().lower()
            if st in env_tags:
                spec_matched = True
                break
            kws = _SPECIALTY_TAG_KEYWORDS.get(st, (st,))
            if any(k in env_txt for k in kws):
                spec_matched = True
                break
        if spec_matched:
            score += 20.0
        else:
            score -= 100.0

    env_vibe = str(env.get("style_vibe") or "").strip().lower()
    if env_vibe:
        target_vibe = _infer_sku_target_style_vibe(prod_mode, body_zone, cat_l3, profile)
        if target_vibe and env_vibe == target_vibe:
            score += 7.0
        elif env_vibe == "fresh_daily":
            score += 3.0

    norm_env_mode = "single" if str(env_mode or "").strip().lower() == "single" else "multi_angle"
    if env.get("env_variant") == norm_env_mode:
        score += 2.0
    if int(env.get("view_index") or 1) == 1:
        score += 1.0
    return score, matched_tags


def check_scene_admission(
    bundle: dict[str, Any],
    prod_mode: str,
    body_zone: str,
    cat_l3: str,
    garment_profile: dict[str, Any],
    env_mode: str = "multi_angle",
    lighting_style: str = "jd_daylight",
    use_visual_assets: bool = True,
) -> tuple[bool, str, list[dict[str, Any]]]:
    """
    v4.0.0 场景准入门禁：
      - 当 env_sheets 非空且启用视觉资产时，严格校验是否存在与商品 prod_mode 匹配的空镜（严禁穿戴/器物跨形态兜底）；
      - 室内/专项器物 (is_indoor_specialty=True) 必须在 env_sheets 中命中匹配专项场景（score > 0），否则直接 SKIPPED；
      - 同时输出按语义分降序排列的候选空镜列表供 candidate_envs 与选景复用。
    """
    all_envs = list(bundle.get("env_sheets") or [])
    scored: list[tuple[float, dict[str, Any]]] = []
    for e in all_envs:
        sc, _ = score_env_for_sku(
            e, prod_mode, body_zone, cat_l3, garment_profile,
            env_mode=env_mode, lighting_style=lighting_style,
        )
        item = dict(e)
        item["_semantic_score"] = sc
        scored.append((sc, item))
    scored.sort(key=lambda pair: (-pair[0], int(pair[1].get("view_index") or 1), str(pair[1].get("asset_uid") or "")))
    ranked_envs = [pair[1] for pair in scored]

    c_prof = (garment_profile.get("carrier_profile") if isinstance(garment_profile, dict) else None) or (
        _infer_object_carrier_profile(cat_l3, str((garment_profile or {}).get("sku_name_hint") or ""), bundle=bundle)
        if prod_mode == "object"
        else None
    )
    is_child_mini_bag_sku = bool((garment_profile or {}).get("is_child_mini_bag"))
    if use_visual_assets and all_envs:
        compatible_envs = [
            e for e in ranked_envs
            if _is_env_compatible_with_mode(e, prod_mode) and _is_env_carrier_allowed_for_sku(e, prod_mode, c_prof)
        ]
        if prod_mode == "object" and not compatible_envs and is_child_mini_bag_sku:
            # 儿童迷你小包在资产库暂无专属 object 空镜时，安全回落复用日常室内/公园/街角 wearable 实景空镜（家长手持/台面静物）
            child_fallback_envs = [
                e for e in ranked_envs
                if _is_env_compatible_with_mode(e, "wearable")
                and not any(
                    bad in f"{e.get('title') or ''} {e.get('env_prompt_cn') or ''} {e.get('space_type') or ''}"
                    for bad in ("冰河", "雪山", "攀岩", "岩壁", "储物柜", "铁皮柜", "峡谷", "夜钓")
                )
            ] or [e for e in ranked_envs if _is_env_compatible_with_mode(e, "wearable")]
            if child_fallback_envs:
                compatible_envs = child_fallback_envs
        if prod_mode == "object" and not compatible_envs:
            if (c_prof or {}).get("carrier_mode") == "floor_only":
                reason = f"当前视觉资产库暂无与商品【{cat_l3 or '地面器物'}】匹配的地面落地实景场景组，已拦截上桌错配，请补充地面落地场景后再执行编排"
            else:
                reason = f"当前视觉资产库暂无与商品【{cat_l3 or '器物'}】匹配的实景场景组，已拦截错配，请补充对应类目场景后再执行编排"
            return False, reason, ranked_envs
        if prod_mode == "wearable" and not compatible_envs:
            reason = f"当前视觉资产库暂无与穿戴商品【{cat_l3 or '服饰'}】匹配的实景场景组，已拦截错配，请补充对应类目场景后再执行编排"
            return False, reason, ranked_envs

    if garment_profile.get("is_indoor_specialty"):
        has_matched_specialty = any(
            float(e.get("_semantic_score") or 0.0) > 0.0
            for e in ranked_envs
            if _is_env_compatible_with_mode(e, prod_mode) or not all_envs
        )
        if not has_matched_specialty:
            reason = str(
                garment_profile.get("specialty_reason")
                or "当前商品属于室内/专项场景器物，当前实景空镜库未收录匹配实拍空镜，已智能跳过"
            )
            return False, reason, ranked_envs

    if use_visual_assets and prod_mode == "object" and cat_l3 and not is_child_mini_bag_sku:
        is_v7_pack = bool(bundle.get("is_v7_pack"))
        all_poses = [
            p for p in (bundle.get("poses") or [])
            if str(p.get("asset_status") or "active").lower() != "needs_adjust"
        ]
        any_obj_poses = [
            p for p in all_poses
            if (p.get("body_zone") == "object" or p.get("product_mode") == "object" or bool(p.get("strict_cat_only")) or bool(p.get("is_shape_archetype")))
        ]
        target_shape = str((c_prof or {}).get("shape_archetype") or "")
        cmode = str((c_prof or {}).get("carrier_mode") or "tabletop_or_hand")
        if cmode == "floor_only":
            carrier_ok_poses = [
                p for p in any_obj_poses
                if str(p.get("pose_category") or "") == "floor_layout" or str(p.get("placement") or "") == "floor_stand"
            ]
        elif cmode == "tabletop_or_hand":
            carrier_ok_poses = [
                p for p in any_obj_poses
                if str(p.get("pose_category") or "") != "floor_layout" and str(p.get("placement") or "") != "floor_stand"
            ]
        else:
            carrier_ok_poses = any_obj_poses
        if is_v7_pack or any(bool(p.get("strict_cat_only")) or bool(p.get("is_shape_archetype")) or str(p.get("cat_l3") or "").strip() for p in any_obj_poses):
            exact_cat_poses = [
                p for p in carrier_ok_poses
                if _pose_matches_object_cat(p, cat_l3, is_v7_pack=is_v7_pack, allow_shape_fallback=False)
            ]
            matched_obj_poses = exact_cat_poses or [
                p for p in carrier_ok_poses
                if _pose_matches_object_cat(p, cat_l3, is_v7_pack=is_v7_pack, target_shape_archetype=target_shape, allow_shape_fallback=True)
            ]
            if not matched_obj_poses:
                reason = f"当前图文资产库暂无类目【{cat_l3}】的专属静物/手部构图线稿，已拦截跨类目串图，请先清洗该类目素材"
                return False, reason, ranked_envs

    return True, "", ranked_envs


def _pose_has_ungrounded_or_weird_action(p: dict[str, Any], picked_env: Optional[dict[str, Any]] = None) -> bool:
    """新类目防呆门禁：拦截怪异失重/劈叉/扶空气等反常动作线稿，防止未来新类目脏线稿污染生图。"""
    txt = f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}"
    weird_toks = (
        "悬空", "单腿抬", "抬起屈膝", "抬脚", "手扶脚踝", "举过头顶",
        "双臂平展", "单膝跪", "跪坐", "马步", "腾空", "踢腿",
    )
    if any(k in txt for k in weird_toks):
        return True
    env_txt = (
        f"{(picked_env or {}).get('title') or ''} {(picked_env or {}).get('env_prompt_cn') or ''} "
        f"{' '.join(str(x) for x in ((picked_env or {}).get('scene_tags') or []))}"
    )
    if any(k in txt for k in ("倚栏", "扶栏", "靠栏", "倚门", "扶门框")):
        if not any(k in env_txt for k in ("栏", "护栏", "扶手", "门框", "玻璃门")):
            return True
    has_seat = bool((picked_env or {}).get("has_seating"))
    if (not has_seat) and any(k in txt for k in ("蹲身", "半蹲", "深蹲")):
        return True
    return False


def _filter_poses_for_context(
    poses: list[dict[str, Any]],
    prod_mode: str,
    body_zone: str,
    effective_gender: str,
    target_age_group: str,
    has_back: bool,
    picked_env: Optional[dict[str, Any]],
    garment_profile: Optional[dict[str, Any]],
    cat_l3: str = "",
) -> list[dict[str, Any]]:
    """极简通用 + 专品隔离动作过滤：跳过待调整隔离/治理降权脏线稿 -> 专品 cat_l3 硬隔离 -> 无背面锁 -> 怪姿与无支点防呆锁 -> 性别/年龄锁 -> 部位兼容 -> 座椅/拉链/地形锁。"""
    pool = [
        p for p in poses
        if str(p.get("asset_status") or "active").lower() != "needs_adjust"
        and not bool(p.get("governance_demote"))
    ]
    is_shoe_still = bool((garment_profile or {}).get("is_shoe_still"))
    if prod_mode == "object":
        c_prof = (garment_profile.get("carrier_profile") if isinstance(garment_profile, dict) else None) or _infer_object_carrier_profile(cat_l3, str((garment_profile or {}).get("sku_name_hint") or ""))
        t_shape = str(c_prof.get("shape_archetype") or "")
        obj_pool = [
            p for p in pool
            if p.get("body_zone") == "object" or p.get("product_mode") == "object" or str(p.get("pose_pool") or "").startswith("STILL_") or bool(p.get("strict_cat_only")) or bool(p.get("is_shape_archetype"))
        ]
        exact_pool = [p for p in obj_pool if _pose_matches_object_cat(p, cat_l3, is_v7_pack=False, allow_shape_fallback=False)]
        obj_pool = exact_pool or [p for p in obj_pool if _pose_matches_object_cat(p, cat_l3, is_v7_pack=False, target_shape_archetype=t_shape, allow_shape_fallback=True)]
        want_pool = "STILL_PAIR" if is_shoe_still else "STILL_ITEM"
        matched = [p for p in obj_pool if str(p.get("pose_pool") or "").upper() == want_pool]
        return matched if matched else obj_pool

    pool = [
        p for p in pool
        if (not bool(p.get("strict_cat_only"))) or (cat_l3 and _cat_l3_matches(p.get("cat_l3"), cat_l3))
    ]

    if not has_back:
        pool = [p for p in pool if not p.get("has_back_pose")]

    sane_pool = [p for p in pool if not _pose_has_ungrounded_or_weird_action(p, picked_env=picked_env)]
    if sane_pool:
        pool = sane_pool
    # 过滤 FULL_BODY 中主体高度过低的截断残缺线稿（subject_height_ratio < 0.75）
    clean_full_pool = [
        p for p in pool
        if not (
            str(p.get("shot_scale") or "").upper() == "FULL_BODY"
            and p.get("subject_height_ratio") is not None
            and float(p.get("subject_height_ratio") or 0.0) < 0.75
        )
    ]
    if clean_full_pool:
        pool = clean_full_pool

    if effective_gender in ("男", "女"):
        pool = [p for p in pool if p.get("gender") in (effective_gender, "通用", "")]
    if effective_gender == "男":
        non_fem = [p for p in pool if not p.get("is_feminine_pose")]
        if non_fem:
            pool = non_fem
    if target_age_group == "middle_aged":
        steady = [p for p in pool if not p.get("is_youthful_playful")]
        if steady:
            pool = steady

    # 极简 5 池跨类目通用映射：
    # - footwear 必须合并鞋履低机位池(footwear/WEAR_FOOT)与全身露鞋池(WEAR_FULL/full_body)，避免全身/七分格被迫全抽脚部特写；
    # - headwear/handwear 专项池有货优先，空缺自动放宽到共享大池；
    # - upper_body 与 lower_body 打通全局 WEAR_FULL 全身池
    if body_zone == "footwear":
        zone_poses = [
            p for p in pool
            if (
                p.get("body_zone") in ("footwear", "full_body")
                or str(p.get("pose_pool") or "").upper() in ("WEAR_FOOT", "WEAR_FULL")
            )
            and not _pose_is_forbidden_for_zone(p, body_zone)
        ]
    elif body_zone in ("headwear", "handwear"):
        zone_poses = [
            p for p in pool
            if p.get("body_zone") == body_zone and not _pose_is_forbidden_for_zone(p, body_zone)
        ]
        if not zone_poses:
            zone_poses = [
                p for p in pool
                if str(p.get("pose_pool") or "").upper() in {"WEAR_UPPER", "WEAR_FULL"} and not _pose_is_forbidden_for_zone(p, body_zone)
            ]
    elif body_zone == "lower_body":
        zone_poses = [
            p for p in pool
            if (str(p.get("pose_pool") or "").upper() == "WEAR_FULL" or p.get("body_zone") == "lower_body")
            and str(p.get("pose_pool") or "").upper() != "WEAR_UPPER"
            and not _pose_is_forbidden_for_zone(p, body_zone)
        ]
    else:
        allowed_pools = {"WEAR_FULL", "WEAR_UPPER"}
        zone_poses = [
            p for p in pool
            if (str(p.get("pose_pool") or "").upper() in allowed_pools or p.get("body_zone") == body_zone)
            and not _pose_is_forbidden_for_zone(p, body_zone)
        ]
    if not zone_poses and body_zone == "upper_body":
        zone_poses = [
            p for p in pool
            if p.get("product_mode") == "wearable" and not _pose_is_forbidden_for_zone(p, body_zone)
        ]

    # v3.2 座椅/长椅感知：空镜无椅面时剔除 SEATED_FULL / requires_seating；有石阶无木椅时剔除 has_baked_bench
    if picked_env is not None and zone_poses:
        env_has_seating = bool(picked_env.get("has_seating"))
        env_has_bench = bool(picked_env.get("has_bench"))
        if not env_has_seating:
            no_seat_pool = [
                p for p in zone_poses
                if not p.get("requires_seating")
                and not p.get("has_baked_bench")
                and str(p.get("shot_scale") or "").upper() != "SEATED_FULL"
            ]
            if no_seat_pool:
                zone_poses = no_seat_pool
        elif not env_has_bench:
            no_bench_pool = [p for p in zone_poses if not p.get("has_baked_bench")]
            if no_bench_pool:
                zone_poses = no_bench_pool

    # v3.2 套头/无拉链款式优先剔除含门襟拉链/立领的动作线稿
    if garment_profile and (not garment_profile.get("has_zipper")) and body_zone == "upper_body" and zone_poses:
        no_zip_pool = [
            p for p in zone_poses
            if not any(tok in f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}" for tok in ("拉链", "防风立领", "门襟"))
        ]
        if no_zip_pool:
            zone_poses = no_zip_pool

    # v4.1 地形-动作互斥门禁：step_climb（攀爬/大跨步登阶）仅限山野林间/公园台阶，严禁投放到街景、水边与室内
    if picked_env is not None and zone_poses:
        st = _infer_env_space_type(picked_env)
        if st in ("outdoor_street", "outdoor_waterfront", "indoor_commercial", "indoor_window", "night_outdoor"):
            terrain_safe_pool = [p for p in zone_poses if _resolve_pose_family(p) != "step_climb"]
            if terrain_safe_pool:
                zone_poses = terrain_safe_pool

    return zone_poses


def build_candidate_envs_and_poses(
    ranked_envs: list[dict[str, Any]],
    bundle: dict[str, Any],
    prod_mode: str,
    body_zone: str,
    effective_gender: str,
    target_age_group: str,
    has_back: bool,
    garment_profile: Optional[dict[str, Any]],
    picked_env: Optional[dict[str, Any]],
    lighting_style: str = "jd_daylight",
    cat_l3: str = "",
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """构建供 VLM 重组或前端展示的 candidate_envs (最多 4 条，优先锁定 picked_env 为首位并跨地貌互补) 与 candidate_poses (最多 8 条)。"""
    all_envs = list(bundle.get("env_sheets") or ranked_envs or [])
    mode_envs = [e for e in ranked_envs if _is_env_compatible_with_mode(e, prod_mode)]
    candidate_envs: list[dict[str, Any]] = []
    seen_groups: set[str] = set()
    seen_spaces: set[str] = set()

    def _to_cand_env(item: dict[str, Any]) -> dict[str, Any]:
        return {
            "asset_uid": str(item.get("asset_uid") or ""),
            "title": str(item.get("title") or ""),
            "scene_group_id": str(item.get("scene_group_id") or ""),
            "space_type": _infer_env_space_type(item),
            "view_index": int(item.get("view_index") or 1),
            "env_variant": str(item.get("env_variant") or ""),
            "lighting_tag": str(item.get("lighting_tag") or ""),
            "is_indoor": bool(item.get("is_indoor")),
            "has_seating": bool(item.get("has_seating")),
            "has_bench": bool(item.get("has_bench")),
            "env_prompt_cn": str(item.get("env_prompt_cn") or ""),
            "file_path": str(item.get("file_path") or ""),
            "file_url": str(item.get("file_url") or ""),
            "score": round(float(item.get("_semantic_score") or 0.0), 2),
        }

    if picked_env is not None and _is_env_compatible_with_mode(picked_env, prod_mode):
        p_gid = str(picked_env.get("scene_group_id") or picked_env.get("asset_uid") or "").strip()
        if p_gid:
            seen_groups.add(p_gid)
        seen_spaces.add(_infer_env_space_type(picked_env))
        candidate_envs.append(_to_cand_env(picked_env))

    ordered_pool: list[dict[str, Any]] = []
    deferred_pool: list[dict[str, Any]] = []
    for e in mode_envs:
        if _infer_env_space_type(e) not in seen_spaces:
            ordered_pool.append(e)
        else:
            deferred_pool.append(e)
    for e in ordered_pool + deferred_pool:
        if len(candidate_envs) >= 4:
            break
        gid = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
        if gid and gid in seen_groups:
            continue
        if e.get("env_variant") == "multi_angle":
            homo_views = _collect_homogeneous_group_views(all_envs, e, lighting_style=lighting_style)
            if not homo_views:
                continue
        if gid:
            seen_groups.add(gid)
        seen_spaces.add(_infer_env_space_type(e))
        candidate_envs.append(_to_cand_env(e))

    filtered_poses = _filter_poses_for_context(
        poses=list(bundle.get("poses") or []),
        prod_mode=prod_mode,
        body_zone=body_zone,
        effective_gender=effective_gender,
        target_age_group=target_age_group,
        has_back=has_back,
        picked_env=picked_env,
        garment_profile=garment_profile,
        cat_l3=cat_l3,
    )
    candidate_poses: list[dict[str, Any]] = []
    seen_uids: set[str] = set()
    # 先挑站姿/半身/走姿/局部等不同景别以保证含站立替代候选
    for p in filtered_poses:
        uid = str(p.get("asset_uid") or "")
        if uid in seen_uids:
            continue
        seen_uids.add(uid)
        candidate_poses.append({
            "asset_uid": uid,
            "title": str(p.get("title") or ""),
            "body_zone": str(p.get("body_zone") or ""),
            "shot_scale": str(p.get("shot_scale") or ""),
            "gender": str(p.get("gender") or ""),
            "age_group": str(p.get("age_group") or ""),
            "requires_seating": bool(p.get("requires_seating")),
            "has_baked_bench": bool(p.get("has_baked_bench")),
            "action_prompt_cn": str(p.get("action_prompt_cn") or ""),
            "file_path": str(p.get("file_path") or ""),
            "file_url": str(p.get("file_url") or ""),
        })
        if len(candidate_poses) >= 8:
            break

    return candidate_envs, candidate_poses


def _invoke_optional_vlm_reintegration(
    vlm_url: str,
    context: dict[str, Any],
) -> dict[str, Any]:
    """可选通过标准库 urllib.request 调用外部多模态重审接口，任何网络或解析异常均安全回退。"""
    url = str(vlm_url or "").strip()
    if not url:
        return {"applied": False, "error": "", "response": None}
    try:
        body = json.dumps({
            "task": "jd_graphic_prompt_v32_reintegrate",
            "context": context,
        }, ensure_ascii=False).encode("utf-8")
        req = urllib.request.Request(
            url,
            data=body,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=15) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            parsed = json.loads(raw)
            return {"applied": isinstance(parsed, dict), "error": "", "response": parsed}
    except Exception as exc:
        return {"applied": False, "error": str(exc), "response": None}


def _collect_homogeneous_group_views(
    all_envs: list[dict[str, Any]],
    anchor_env: dict[str, Any],
    lighting_style: str = "jd_daylight",
) -> list[dict[str, Any]]:
    """
    收集同一 scene_group_id 下的同质有效视角列表：
    - 锁定同一 product_mode、同一 is_indoor（室内/户外）与同一昼夜时段 env_time_bucket；
    - 当带有 file_path 时验证文件真实存在（无 file_path 字段的纯元数据测试项放行）；
    - 按 (view_index, asset_uid) 升序去重，确保每个 view_index 只保留 1 张。
    """
    gid = str(anchor_env.get("scene_group_id") or "").strip()
    if not gid:
        return [anchor_env]
    anchor_mode = anchor_env.get("product_mode")
    anchor_indoor = bool(anchor_env.get("is_indoor"))
    target_bucket = str(anchor_env.get("env_time_bucket") or "daylight")

    siblings = [
        e for e in all_envs
        if str(e.get("scene_group_id") or "").strip() == gid
        and e.get("product_mode") == anchor_mode
        and bool(e.get("is_indoor")) == anchor_indoor
        and (
            _has_local_or_cloud_file(e)
            or not str(e.get("file_path") or "").strip()
        )
    ]
    if not siblings:
        return [anchor_env]

    same_bucket = [e for e in siblings if str(e.get("env_time_bucket") or "daylight") == target_bucket]
    if same_bucket:
        siblings = same_bucket
    elif str(lighting_style or "jd_daylight").strip().lower() == "jd_daylight":
        non_dark = [e for e in siblings if not e.get("is_pitch_dark_bg")]
        if non_dark:
            siblings = non_dark

    siblings.sort(key=lambda e: (int(e.get("view_index") or 1), str(e.get("asset_uid") or "")))
    distinct_views: list[dict[str, Any]] = []
    seen_view_idxs: set[int] = set()
    for e in siblings:
        vi = int(e.get("view_index") or 1)
        if vi not in seen_view_idxs:
            seen_view_idxs.add(vi)
            distinct_views.append(e)
    return distinct_views


def _dhash_hamming(h1: str, h2: str) -> int:
    if not h1 or not h2:
        return 32
    try:
        return bin(int(h1, 16) ^ int(h2, 16)).count("1")
    except Exception:
        return 32


def _ensure_env_dhash_hex(view: dict[str, Any]) -> str:
    dh = str(view.get("dhash") or "").strip()
    if dh:
        return dh
    fp_raw = str(view.get("file_path") or "").strip()
    if fp_raw and HAS_PIL and HAS_NUMPY and Image is not None and np is not None:
        try:
            p = Path(fp_raw).expanduser()
            if p.is_file() and p.stat().st_size > 1024:
                with Image.open(p) as im:
                    val = _photo_dhash(im)
                dh = f"{val:016x}"
                view["dhash"] = dh
        except Exception:
            dh = ""
    return dh


def sample_four_views_from_group(
    group_views: list[dict[str, Any]],
    seed_int: int,
    slot_idx: int,
    target_count: int = 4,
    global_env_uid_counts: Optional[dict[str, int]] = None,
) -> list[dict[str, Any]]:
    """
    在同质空镜组内抽取 target_count（默认 4）张视角（严守单帖 100% 同一地点）：
    - 组内视角 > target_count 时：按 global_env_uid_counts 全局使用最少优先 + dhash 差异惩罚最远点采样，让 8~13 视角大组全部视角轮转上场；
    - 组内视角 <= target_count 时（1~3 张空镜）：按序铺满并注入差异化 _dup_pan_bias（多焦段/多方位裁切），1 组也能出 4 张不雷同构图。
    """
    if not group_views:
        return []
    ordered = sorted(group_views, key=lambda e: (int(e.get("view_index") or 1), str(e.get("asset_uid") or "")))
    env_counts = global_env_uid_counts or {}
    if len(ordered) <= target_count:
        res = [dict(ordered[i % len(ordered)]) for i in range(target_count)]
        if len(ordered) < target_count:
            small_group_biases = ("wide_full", "center_zoom_2x", "left_third_15x", "right_third_15x")
            for idx, rv in enumerate(res):
                if not str(rv.get("_dup_pan_bias") or "").strip():
                    rv["_dup_pan_bias"] = small_group_biases[idx % len(small_group_biases)]
    else:
        hashes = [_ensure_env_dhash_hex(v) for v in ordered]
        if any(hashes):
            start_idx = min(
                range(len(ordered)),
                key=lambda ci: (
                    int(env_counts.get(str(ordered[ci].get("asset_uid") or ""), 0)),
                    hashlib.sha1(
                        f"{seed_int}:{slot_idx}:{str(ordered[ci].get('asset_uid') or ci)}".encode("utf-8")
                    ).hexdigest(),
                ),
            )
            selected_indices = [start_idx]
            while len(selected_indices) < target_count:
                remaining = [ci for ci in range(len(ordered)) if ci not in selected_indices]
                if not remaining:
                    break
                min_env_use = min(int(env_counts.get(str(ordered[ci].get("asset_uid") or ""), 0)) for ci in remaining)
                tier_remaining = [
                    ci for ci in remaining if int(env_counts.get(str(ordered[ci].get("asset_uid") or ""), 0)) == min_env_use
                ] or remaining
                best_idx = -1
                best_score = -1e9
                for cand_i in tier_remaining:
                    min_dist = min(_dhash_hamming(hashes[cand_i], hashes[si]) for si in selected_indices)
                    uid_c = str(ordered[cand_i].get("asset_uid") or "")
                    used_c = int(env_counts.get(uid_c, 0))
                    # 在同轮次最低使用集合中优先保持视觉差异（min_dist>=8）
                    dist_bonus = float(min_dist) + (18.0 if min_dist >= 8 else 0.0)
                    sc_c = dist_bonus - 8.0 * float(used_c)
                    if sc_c > best_score:
                        best_score = sc_c
                        best_idx = cand_i
                if best_idx < 0:
                    break
                selected_indices.append(best_idx)
            selected_indices.sort()
            res = [dict(ordered[i]) for i in selected_indices]
        else:
            gid = str(ordered[0].get("scene_group_id") or ordered[0].get("asset_uid") or "group")
            scored_idx = sorted(
                range(len(ordered)),
                key=lambda ci: (
                    int(env_counts.get(str(ordered[ci].get("asset_uid") or ""), 0)),
                    hashlib.sha1(f"{gid}:{seed_int}:{slot_idx}:{ci}".encode("utf-8")).hexdigest(),
                ),
            )
            picked_indices = sorted(scored_idx[:target_count])
            res = [dict(ordered[idx]) for idx in picked_indices]

    # 检测同组选出视角之间的视觉接近度；若过于相近，错开构图裁切方位
    res_hashes = [_ensure_env_dhash_hex(v) for v in res]
    pan_cycle = ("wide_full", "left_third_15x", "right_third_15x", "center_zoom_2x")
    for idx, rv in enumerate(res):
        if str(rv.get("_dup_pan_bias") or "").strip():
            continue
        if idx > 0 and res_hashes[idx]:
            min_prev = min(_dhash_hamming(res_hashes[idx], res_hashes[j]) for j in range(idx) if res_hashes[j]) if any(res_hashes[:idx]) else 32
            if min_prev <= 10:
                rv["_dup_pan_bias"] = pan_cycle[idx % len(pan_cycle)]
    return res


def _env_view_scale_fit_score(
    view: dict[str, Any],
    target_scale: str,
    target_pitch: str = "",
) -> int:
    """按空镜源图景别 source_shot_scale 及 pitch:* 机位俯仰角与目标分镜线稿进行透视一致性评分。"""
    src_sc = _extract_source_scale(view)
    tgt = str(target_scale or "").strip().upper()
    score = 0
    if not src_sc:
        score += 1
    elif src_sc == tgt:
        score += 6
    else:
        wide_group = {"FULL_BODY", "THREE_QUARTER"}
        close_group = {"CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL"}
        if tgt in wide_group and src_sc in wide_group:
            score += 4
        elif tgt in close_group and src_sc in close_group:
            score += 4
        elif tgt in wide_group and src_sc == "SEATED_FULL":
            score += 3
        elif tgt == "SEATED_FULL" and src_sc in wide_group:
            score += 2

    tgt_p = str(target_pitch or "").strip().lower()
    env_p = _extract_camera_pitch(view)
    if tgt_p and env_p:
        if env_p == tgt_p:
            score += 6 if tgt_p in ("low_angle_up", "high_angle_down") else 3
        elif (tgt_p == "low_angle_up" and env_p == "high_angle_down") or (
            tgt_p == "high_angle_down" and env_p == "low_angle_up"
        ):
            score -= 4
    return score


_ENV_FLOOR_Y_CACHE: dict[str, float] = {}


def _get_env_floor_y_norm(env: Optional[dict[str, Any]]) -> float:
    """测绘并缓存空镜真实墙根/地面起始线 floor_y ∈ [0.52, 0.92]，供透视匹配与脚底防浮空。"""
    if not env:
        return 0.72
    fp = str(env.get("file_path") or "").strip()
    if not fp:
        return 0.72
    if fp in _ENV_FLOOR_Y_CACHE:
        return _ENV_FLOOR_Y_CACHE[fp]
    fy = 0.72
    if HAS_PIL and HAS_NUMPY and Image is not None and np is not None:
        try:
            p = Path(fp).expanduser()
            if p.is_file() and p.stat().st_size > 2048:
                with Image.open(p) as im:
                    fy = _photo_detect_floor_y_norm(im)
        except Exception:
            fy = 0.72
    _ENV_FLOOR_Y_CACHE[fp] = fy
    return fy


def _assign_env_views_to_shots(
    views_list: list[dict[str, Any]],
    shot_scales: list[str],
    shot_pitches: Optional[list[str]] = None,
) -> list[Optional[dict[str, Any]]]:
    """根据各镜头的动作景别、实测地面宽敞度(floor_y)与 pitch:* 俯仰角将同组空镜视角做无放回最优透视配对；3 视角组凑 4 格时严格将复用空镜分配给 FULL_BODY（最远景）与 MACRO_DETAIL（3x 最近景微距），杜绝相近景别撞景。"""
    if not views_list:
        return [None] * len(shot_scales)
    pitches = list(shot_pitches) if shot_pitches is not None else [""] * len(shot_scales)
    if len(pitches) < len(shot_scales):
        pitches.extend([""] * (len(shot_scales) - len(pitches)))

    # 提取按 asset_uid/file_path 去重后的唯一视角列表
    unique_views: list[dict[str, Any]] = []
    seen_env_keys: set[str] = set()
    for v in views_list:
        vk = str(v.get("asset_uid") or v.get("file_path") or "").strip()
        if vk and vk in seen_env_keys:
            continue
        if vk:
            seen_env_keys.add(vk)
        unique_views.append(v)

    has_scale_or_pitch = any(_extract_source_scale(v) or _extract_camera_pitch(v) for v in unique_views)
    has_wearable_full = any(str(sc).upper() in ("FULL_BODY", "SEATED_FULL", "LOW_ANGLE_SHOE") for sc in shot_scales)
    has_real_env_files = HAS_PIL and HAS_NUMPY and len(unique_views) >= 3 and all(
        Path(str(v.get("file_path") or "")).is_file() and Path(str(v.get("file_path") or "")).stat().st_size > 2048
        for v in unique_views
    )

    def _view_score_for(v: dict[str, Any], tgt: str, tgt_p: str) -> tuple[float, int]:
        sc = float(_env_view_scale_fit_score(v, tgt, target_pitch=tgt_p))
        if has_wearable_full and has_real_env_files:
            fy = _get_env_floor_y_norm(v)
            if tgt in ("FULL_BODY", "SEATED_FULL", "LOW_ANGLE_SHOE"):
                sc += (0.85 - fy) * 18.0
            elif tgt in HEADLESS_SHOT_SCALES or tgt in ("CHEST_HALF", "HEAD_CLOSEUP"):
                sc += (fy - 0.65) * 6.0
        return (sc, -int(v.get("view_index") or 1))

    # 3 视角空镜组凑 4 格防撞规则：3 个非微距格严格分 3 张不同空镜，复用张强制配对给 FULL_BODY（最远景）+ MACRO_DETAIL（3x 微距）
    if len(shot_scales) == 4 and len(unique_views) == 3:
        scales_u = [str(sc).upper() for sc in shot_scales]
        macro_idx = next((i for i, sc in enumerate(scales_u) if sc in ("MACRO_DETAIL", "OBJ_MACRO", "HAND_DETAIL")), -1)
        wide_idx = next((i for i, sc in enumerate(scales_u) if sc in ("FULL_BODY", "OBJ_HERO") and i != macro_idx), -1)
        if wide_idx < 0:
            wide_idx = next((i for i, sc in enumerate(scales_u) if sc in ("SEATED_FULL", "THREE_QUARTER") and i != macro_idx), -1)
        if macro_idx >= 0 and wide_idx >= 0 and macro_idx != wide_idx:
            assigned_3: list[Optional[dict[str, Any]]] = [None] * 4
            rem_3 = list(unique_views)
            non_macro_order = [wide_idx] + [i for i in range(4) if i not in (macro_idx, wide_idx)]
            for idx_nm in non_macro_order:
                tgt = scales_u[idx_nm]
                tgt_p = pitches[idx_nm]
                best = max(rem_3, key=lambda v: _view_score_for(v, tgt, tgt_p))
                assigned_3[idx_nm] = dict(best)
                rem_3.remove(best)
            # 将 FULL_BODY（最远景）的那张空镜复分配给 MACRO_DETAIL（3x 最近景微距），保证 0 相近景别撞景
            assigned_3[macro_idx] = dict(assigned_3[wide_idx]) if assigned_3[wide_idx] is not None else dict(unique_views[0])
            return assigned_3

    if (not has_scale_or_pitch) and (not (has_wearable_full and has_real_env_files)):
        return [views_list[i % len(views_list)] for i in range(len(shot_scales))]
    assigned: list[Optional[dict[str, Any]]] = [None] * len(shot_scales)
    remaining = list(views_list)

    def _assign_priority(i: int) -> tuple[int, int]:
        sc = str(shot_scales[i]).upper()
        p = str(pitches[i] or "").strip().lower()
        if sc in HEADLESS_SHOT_SCALES:
            return (2, i)
        if p in ("low_angle_up", "high_angle_down"):
            return (0, i)
        if sc in ("FULL_BODY", "SEATED_FULL", "LOW_ANGLE_SHOE"):
            return (0, i)
        return (1, i)

    order = sorted(range(len(shot_scales)), key=_assign_priority)
    for idx in order:
        if not remaining:
            remaining = list(views_list)
        tgt = str(shot_scales[idx]).upper()
        tgt_p = pitches[idx]
        best = max(remaining, key=lambda v: _view_score_for(v, tgt, tgt_p))
        assigned[idx] = best
        remaining.remove(best)
    return assigned


def _resolve_pose_family(p: dict[str, Any]) -> str:
    raw_pf = str(p.get("pose_family") or "").strip().lower()
    alias = {
        "standing_casual": "stand_casual",
        "walking_stride": "walk_stride",
        "seated_casual": "seated_chill",
        "garment_adjust": "touch_garment",
        "upper_detail_interact": "touch_garment",
        "dynamic_angle": "stand_casual",
    }
    pf = alias.get(raw_pf, raw_pf)
    sc = str(p.get("shot_scale") or "").upper()
    if sc in ("MACRO_DETAIL", "HAND_DETAIL") and pf in ("walk_stride", "step_climb", "lean_rest"):
        return "touch_garment"
    if pf:
        return pf
    txt = f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}"
    for noise in ("靠近", "走势", "走线", "平行", "同步"):
        txt = txt.replace(noise, "")
    if any(k in txt for k in ("攀", "登", "踏阶", "台阶")):
        return "step_climb"
    if p.get("requires_seating") or sc == "SEATED_FULL" or any(k in txt for k in ("坐", "椅", "蹲")):
        return "seated_chill"
    if any(k in txt for k in ("靠墙", "靠栏", "倚靠", "倚栏", "扶栏", "护栏")):
        return "lean_rest"
    if any(k in txt for k in ("插兜", "兜")):
        return "pocket_casual"
    if sc in ("CHEST_HALF", "MACRO_DETAIL", "HAND_DETAIL") or any(k in txt for k in ("领", "拉链", "袖", "帽", "整理", "轻触", "抚")):
        return "touch_garment"
    if sc == "LOW_ANGLE_SHOE" or any(k in txt for k in ("迈步", "行走", "步行", "大步", "走路", "回头", "回眸")):
        return "walk_stride"
    return "stand_casual"


def _infer_env_space_type(env: Optional[dict[str, Any]]) -> str:
    if not env:
        return "outdoor_street"
    st = str(env.get("space_type") or "").strip().lower()
    if st:
        return st
    if env.get("is_indoor"):
        return "indoor_window"
    txt = f"{env.get('title') or ''} {env.get('scene_type') or ''} {' '.join(str(x) for x in (env.get('scene_tags') or []))}".lower()
    if any(k in txt for k in ("海", "水岸", "湖", "礁石", "waterfront")):
        return "outdoor_waterfront"
    if any(k in txt for k in ("林", "步道", "公园", "trail", "park")):
        return "park_trail"
    if any(k in txt for k in ("山", "岩", "旷野", "草甸", "forest", "nature")):
        return "outdoor_nature"
    return "outdoor_street"


def select_poses_and_env(
    bundle: dict[str, Any],
    archetype: dict[str, Any],
    cat_l3: str,
    prod_mode: str,
    body_zone: str,
    effective_gender: str,
    target_age_group: str,
    has_back: bool,
    seed_int: int,
    slot_idx: int,
    use_visual_assets: bool,
    env_mode: str = "multi_angle",
    garment_profile: Optional[dict[str, Any]] = None,
    ranked_envs: Optional[list[dict[str, Any]]] = None,
    lighting_style: str = "jd_daylight",
    override_env_uid: str = "",
    disallow_seated: bool = False,
    sku_history: Optional[dict[str, Any]] = None,
    randomize_order: bool = True,
) -> tuple[list[Optional[dict[str, Any]]], Optional[dict[str, Any]]]:
    """
    v4.0.0 先选景再定姿（支持同 SKU 多组零撞景/零撞动作 + 全空间地貌动态轮转）：
      1. 接收 sku_history（used_scene_group_ids / used_space_types / used_lighting_tags / used_pose_uids / used_pose_families）；
      2. 硬排除同 SKU 已用场景组，并按 space_type / lighting_tag 使用频次动态降权轮转；
      3. 硬排除同 SKU 已用动作线稿，并控制单帖 4 镜动作家族互不雷同。
    """
    if not use_visual_assets:
        return [], None

    hist = sku_history or {}
    hist_scene_groups = {str(x).strip() for x in (hist.get("used_scene_group_ids") or []) if str(x).strip()}
    for rsg in (hist.get("rejected_scene_groups") or []):
        if str(rsg).strip():
            hist_scene_groups.add(str(rsg).strip())
    hist_space_counts: dict[str, int] = {
        str(k).strip().lower(): int(v) for k, v in (hist.get("used_space_type_counts") or {}).items() if str(k).strip()
    }
    hist_light_counts: dict[str, int] = {
        str(k).strip().lower(): int(v) for k, v in (hist.get("used_lighting_tag_counts") or {}).items() if str(k).strip()
    }
    global_group_counts: dict[str, int] = {
        str(k).strip(): int(v) for k, v in (hist.get("global_scene_group_counts") or {}).items() if str(k).strip()
    }
    global_group_recent_7d: dict[str, int] = {
        str(k).strip(): int(v) for k, v in (hist.get("global_scene_group_recent_7d") or {}).items() if str(k).strip()
    }
    raw_cooldown_groups = [str(x).strip() for x in (hist.get("recent_cooldown_scene_groups") or []) if str(x).strip()]
    global_space_counts: dict[str, int] = {
        str(k).strip().lower(): int(v) for k, v in (hist.get("global_space_type_counts") or {}).items() if str(k).strip()
    }
    global_pose_counts: dict[str, int] = {
        str(k).strip(): int(v) for k, v in (hist.get("global_pose_counts") or {}).items() if str(k).strip()
    }
    global_pose_recent_7d: dict[str, int] = {
        str(k).strip(): int(v) for k, v in (hist.get("global_pose_recent_7d") or {}).items() if str(k).strip()
    }
    global_pair_counts: dict[str, int] = {
        str(k).strip(): int(v) for k, v in (hist.get("global_pair_counts") or {}).items() if str(k).strip()
    }
    hist_pose_uids = {str(x).strip() for x in (hist.get("used_pose_uids") or []) if str(x).strip()}
    for rpu in (hist.get("rejected_pose_uids") or []):
        if str(rpu).strip():
            hist_pose_uids.add(str(rpu).strip())
    in_flight_pose_uids = {str(x).strip() for x in (hist.get("in_flight_pose_uids") or []) if str(x).strip()}
    hist_family_counts: dict[str, int] = {
        str(k).strip().lower(): int(v) for k, v in (hist.get("used_pose_family_counts") or {}).items() if str(k).strip()
    }

    # 1. 先选纯净空镜：严守单帖同地点（选项 B），1~3 视角与 4+ 视角平等入池并按冷却/冷启动/全库均衡调度
    all_envs = [
        e for e in (list(ranked_envs) if ranked_envs is not None else list(bundle.get("env_sheets") or []))
        if str(e.get("asset_status") or "active").lower() != "needs_adjust"
    ]
    picked_env: Optional[dict[str, Any]] = None
    ov_uid = str(override_env_uid or "").strip()
    c_prof_sel = (garment_profile.get("carrier_profile") if isinstance(garment_profile, dict) else None) or (
        _infer_object_carrier_profile(cat_l3, str((garment_profile or {}).get("sku_name_hint") or ""), bundle=bundle)
        if prod_mode == "object"
        else None
    )
    is_child_mini_bag_sel = bool((garment_profile or {}).get("is_child_mini_bag"))
    if ov_uid:
        for e in all_envs:
            if str(e.get("asset_uid") or "").strip() == ov_uid and (
                (_is_env_compatible_with_mode(e, prod_mode) and _is_env_carrier_allowed_for_sku(e, prod_mode, c_prof_sel))
                or (prod_mode == "object" and is_child_mini_bag_sel and _is_env_compatible_with_mode(e, "wearable"))
            ):
                picked_env = e
                break
    mode_envs = [e for e in all_envs if _is_env_compatible_with_mode(e, prod_mode) and _is_env_carrier_allowed_for_sku(e, prod_mode, c_prof_sel)]
    if prod_mode == "object" and not mode_envs and is_child_mini_bag_sel:
        mode_envs = [
            e for e in all_envs
            if _is_env_compatible_with_mode(e, "wearable")
            and not any(
                bad in f"{e.get('title') or ''} {e.get('env_prompt_cn') or ''} {e.get('space_type') or ''}"
                for bad in ("冰河", "雪山", "攀岩", "岩壁", "储物柜", "铁皮柜", "峡谷", "夜钓")
            )
        ] or [e for e in all_envs if _is_env_compatible_with_mode(e, "wearable")]
    want_usage = "still" if (prod_mode == "object" and not is_child_mini_bag_sel) else "human"
    usage_envs = [e for e in mode_envs if str(e.get("scene_usage") or want_usage).lower() == want_usage]
    if usage_envs:
        mode_envs = usage_envs
    if garment_profile:
        t_tier = str(garment_profile.get("temp_tier") or "MID_TRANSITION").upper()
        if t_tier == "HEAVY_WINTER":
            non_dense_summer = [
                e for e in mode_envs
                if not (
                    str(e.get("season_tag") or "all_season").lower() == "spring_summer"
                    or float(e.get("green_foliage_ratio") or 0.0) > 0.36
                )
            ]
            if non_dense_summer:
                mode_envs = non_dense_summer
        elif t_tier == "LIGHT_SUMMER":
            non_winter = [e for e in mode_envs if str(e.get("season_tag") or "all_season").lower() != "autumn_winter"]
            if non_winter:
                mode_envs = non_winter
        if garment_profile.get("prefer_outdoor"):
            outdoor_only = [e for e in mode_envs if str(e.get("space_env") or "outdoor").lower() == "outdoor"]
            if outdoor_only:
                mode_envs = outdoor_only
        elif garment_profile.get("prefer_indoor"):
            indoor_only = [
                e for e in mode_envs
                if str(e.get("space_env") or ("indoor" if e.get("is_indoor") else "outdoor")).lower() == "indoor"
            ]
            if indoor_only:
                mode_envs = indoor_only
    if cat_l3:
        strict_cat_ok = [
            e for e in mode_envs
            if (not bool(e.get("strict_cat_only")))
            or _cat_l3_matches(e.get("cat_l3"), cat_l3)
            or any(_cat_l3_matches(c, cat_l3) for c in (e.get("suitable_categories") or []))
        ]
        if strict_cat_ok:
            mode_envs = strict_cat_ok
    if prod_mode == "object" and c_prof_sel and (c_prof_sel.get("forbidden_sub_surfaces") or []):
        forb_subs_sel = {str(x).strip().lower() for x in (c_prof_sel.get("forbidden_sub_surfaces") or []) if str(x).strip()}
        safe_sub_envs = [
            e for e in mode_envs
            if not (
                str(e.get("carrier_type") or "").strip().lower() == "tabletop"
                and str(e.get("sub_surface") or _infer_env_sub_surface(e, str(e.get("space_env") or "indoor"), "tabletop")).strip().lower() in forb_subs_sel
            )
        ]
        if safe_sub_envs:
            mode_envs = safe_sub_envs
    cat_envs = [
        e for e in mode_envs
        if cat_l3 and (e.get("cat_l3") == cat_l3 or cat_l3 in (e.get("suitable_categories") or []))
    ]
    zone_envs = [e for e in mode_envs if body_zone in (e.get("suitable_zones") or [])]
    if prod_mode == "wearable":
        zone_compatible_envs = [
            e for e in mode_envs
            if not (e.get("suitable_zones") or []) or body_zone in (e.get("suitable_zones") or [])
        ]
        env_pool = zone_compatible_envs or mode_envs or zone_envs or cat_envs
    else:
        env_pool = cat_envs or zone_envs or mode_envs
    if picked_env is None and env_pool:
        norm_env_mode = "single" if str(env_mode or "").strip().lower() == "single" else "multi_angle"
        l_style = str(lighting_style or "jd_daylight").strip().lower()
        if norm_env_mode == "single":
            sg_pool = [e for e in env_pool if e.get("env_variant") == "single"]
            if sg_pool:
                env_pool = sg_pool
        if env_pool:
            if prod_mode == "wearable" and l_style == "jd_daylight":
                non_dark = [e for e in env_pool if not e.get("is_pitch_dark_bg")]
                if non_dark:
                    env_pool = non_dark
            elif prod_mode == "wearable" and l_style == "night_flash":
                dark_only = [e for e in env_pool if e.get("is_pitch_dark_bg")]
                if dark_only:
                    env_pool = dark_only

            # 按 scene_group_id 聚合并核算整组同质视角数与绿植率，1~3 视角组与 4+ 视角组同池竞争
            by_group: dict[str, dict[str, Any]] = {}
            group_greens: dict[str, list[float]] = {}
            group_has_seating: dict[str, bool] = {}
            group_view_counts: dict[str, int] = {}
            for e in env_pool:
                gk = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
                if e.get("has_green_foliage_stat") or not str(e.get("file_path") or "").strip():
                    g_val = float(e.get("green_foliage_ratio") or 0.0)
                else:
                    g_val = _env_green_foliage_ratio(str(e.get("file_path") or ""))
                group_greens.setdefault(gk, []).append(g_val)
                if bool(e.get("has_seating")):
                    group_has_seating[gk] = True
                if gk not in group_view_counts:
                    group_view_counts[gk] = len(_collect_homogeneous_group_views(all_envs, e, lighting_style=l_style))
                cur = by_group.get(gk)
                if cur is None or (int(e.get("view_index") or 1) == 1 and int(cur.get("view_index") or 1) != 1):
                    by_group[gk] = e
            cand_groups: list[dict[str, Any]] = []
            for gk, rep in by_group.items():
                rep_copy = dict(rep)
                ratios = sorted(group_greens.get(gk) or [0.0])
                rep_copy["_group_avg_green"] = sum(ratios) / len(ratios)
                rep_copy["_group_p75_green"] = ratios[min(len(ratios) - 1, int(len(ratios) * 0.75))]
                rep_copy["_group_view_count"] = int(group_view_counts.get(gk, 1))
                if group_has_seating.get(gk):
                    rep_copy["has_seating"] = True
                base_sc_g, _ = score_env_for_sku(
                    rep_copy, prod_mode, body_zone, cat_l3, garment_profile,
                    env_mode=norm_env_mode, lighting_style=l_style,
                )
                rep_copy["_base_sku_score"] = float(base_sc_g)
                cand_groups.append(rep_copy)
            qualified_groups = [e for e in cand_groups if float(e.get("_base_sku_score") or 0.0) >= 0.0]
            if qualified_groups:
                cand_groups = qualified_groups
            # 强优先全新未使用场景组：只要存在 global_group_counts == 0 且不在同 SKU 历史/冷却列表的新景，100% 锁定在新景子池挑选
            cooldown_all_set = set(raw_cooldown_groups)
            brand_new_groups = [
                e for e in cand_groups
                if int(global_group_counts.get(str(e.get("scene_group_id") or e.get("asset_uid") or "").strip(), 0)) == 0
                and str(e.get("scene_group_id") or e.get("asset_uid") or "").strip() not in hist_scene_groups
                and str(e.get("scene_group_id") or e.get("asset_uid") or "").strip() not in cooldown_all_set
            ]
            if brand_new_groups:
                cand_groups = brand_new_groups
            else:
                if hist_scene_groups:
                    unused_groups = [
                        e for e in cand_groups
                        if str(e.get("scene_group_id") or e.get("asset_uid") or "").strip() not in hist_scene_groups
                    ]
                    if unused_groups:
                        cand_groups = unused_groups

                if cand_groups:
                    # 严格全轮询：所有合法可用场景组先各自用完第 k 轮，才进入第 k+1 轮
                    min_group_use = min(
                        int(global_group_counts.get(str(e.get("scene_group_id") or e.get("asset_uid") or "").strip(), 0))
                        for e in cand_groups
                    )
                    cand_groups = [
                        e for e in cand_groups
                        if int(global_group_counts.get(str(e.get("scene_group_id") or e.get("asset_uid") or "").strip(), 0)) == min_group_use
                    ] or cand_groups

            cooldown_limit = max(6, min(12, int(len(cand_groups) * 0.3))) if len(cand_groups) > 6 else max(1, len(cand_groups) - 1)
            cooldown_set = set(raw_cooldown_groups[:cooldown_limit]) if len(cand_groups) > 2 else set()
            # 收集历史与冷却组的首图 dHash，防止异号同图（dHash<=6）连撞
            group_dhash_map: dict[str, str] = {}
            for e in all_envs:
                gk_dh = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
                dh_v = str(e.get("dhash") or "").strip()
                if gk_dh and dh_v and gk_dh not in group_dhash_map:
                    group_dhash_map[gk_dh] = dh_v
            blocked_dhashes = [
                group_dhash_map[gid_b]
                for gid_b in (hist_scene_groups | cooldown_set)
                if gid_b in group_dhash_map and group_dhash_map[gid_b]
            ]

            distinct_space_types = {_infer_env_space_type(e) for e in cand_groups}
            min_st_use = min((int(global_space_counts.get(st_k, 0)) for st_k in distinct_space_types), default=0)
            distinct_vibes = sorted({str(e.get("style_vibe") or "").strip().lower() for e in cand_groups if str(e.get("style_vibe") or "").strip()})
            preferred_vibe = distinct_vibes[(int(seed_int or 0) + int(slot_idx or 0) * 7) % len(distinct_vibes)] if len(distinct_vibes) >= 2 else ""

            scored_groups: list[tuple[float, dict[str, Any]]] = []
            for e in cand_groups:
                gid = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
                base_sc = float(e["_base_sku_score"]) if "_base_sku_score" in e else score_env_for_sku(
                    e, prod_mode, body_zone, cat_l3, garment_profile,
                    env_mode=norm_env_mode, lighting_style=l_style,
                )[0]
                st = _infer_env_space_type(e)
                lt = str(e.get("lighting_tag") or "").strip().lower()
                sv = str(e.get("style_vibe") or "").strip().lower()
                g_cnt = int(global_group_counts.get(gid, 0))
                g_7d = int(global_group_recent_7d.get(gid, 0))
                # 优先 4+ 视角完整空镜组（仍以 brand_new_groups 未用新景为第一优先级）
                view_bonus = 4.0 if int(e.get("_group_view_count") or 1) >= 4 else 0.0
                cold_start_bonus = 25.0 if g_cnt == 0 else 0.0
                space_explore_bonus = 8.0 if (len(distinct_space_types) >= 2 and int(global_space_counts.get(st, 0)) == min_st_use) else 0.0
                vibe_rotate_bonus = 6.0 if (preferred_vibe and sv == preferred_vibe) else 0.0
                cooldown_pen = 28.0 if gid in cooldown_set else 0.0
                e_dh = str(e.get("dhash") or group_dhash_map.get(gid) or "").strip()
                dhash_cluster_pen = 45.0 if (e_dh and any(_dhash_hamming(e_dh, bdh) <= 6 for bdh in blocked_dhashes)) else 0.0
                seating_bonus = (
                    6.0
                    if (
                        prod_mode == "wearable"
                        and body_zone in ("upper_body", "lower_body", "footwear", "bag")
                        and bool(e.get("has_seating"))
                        and slot_idx == 2
                    )
                    else 0.0
                )
                pass_cnt = int(e.get("pass_count") or 0)
                rej_cnt = int(e.get("reject_count") or 0)
                quality_adj = 1.5 * min(pass_cnt, 5) - 8.0 * rej_cnt
                div_penalty = 18.0 * hist_space_counts.get(st, 0) + 10.0 * hist_light_counts.get(lt, 0)
                global_penalty = 16.0 * g_cnt + 10.0 * g_7d + 10.0 * global_space_counts.get(st, 0)
                adj_sc = (
                    float(base_sc)
                    + view_bonus
                    + cold_start_bonus
                    + space_explore_bonus
                    + vibe_rotate_bonus
                    + seating_bonus
                    + quality_adj
                    - cooldown_pen
                    - dhash_cluster_pen
                    - div_penalty
                    - global_penalty
                )
                scored_groups.append((adj_sc, e))
            scored_groups.sort(
                key=lambda pair: (
                    -round(pair[0], 3),
                    hashlib.sha1(
                        f"{seed_int}:{slot_idx}:{str(pair[1].get('scene_group_id') or pair[1].get('asset_uid') or '')}".encode("utf-8")
                    ).hexdigest(),
                )
            )
            best_sc = scored_groups[0][0]
            if len(cand_groups) > 12:
                # 大库多样化打散：在分数窗口内按 (space_type, style_vibe) 配额收集，避免单一空间垄断前排
                top_diverse: list[dict[str, Any]] = []
                st_bucket_cnt: dict[str, int] = {}
                for sc, e in scored_groups:
                    if sc < best_sc - 18.0:
                        break
                    bk = f"{_infer_env_space_type(e)}|{str(e.get('style_vibe') or '').strip().lower()}"
                    if st_bucket_cnt.get(bk, 0) >= 4:
                        continue
                    st_bucket_cnt[bk] = st_bucket_cnt.get(bk, 0) + 1
                    top_diverse.append(e)
                    if len(top_diverse) >= 40:
                        break
                if not top_diverse:
                    top_diverse = [e for sc, e in scored_groups if sc >= best_sc - 18.0][:32]
            else:
                top_diverse = [e for sc, e in scored_groups if sc >= best_sc - 14.0][:32]
            top_diverse.sort(
                key=lambda e: hashlib.sha1(
                    f"pick-env:{seed_int}:{slot_idx}:{str(e.get('scene_group_id') or e.get('asset_uid') or '')}".encode("utf-8")
                ).hexdigest()
            )
            picked_env = top_diverse[0]

    # 2. 基于空镜物理属性与衣物结构选 4 镜头线稿（单池综合打分 + 频次衰减 + 零使用冷启动 + 组合冷却）
    def _pose_path_unused(p: dict[str, Any], used_p: set[str]) -> bool:
        fp = str(p.get("file_path") or "").strip()
        return (not fp) or (fp not in used_p)

    def _record_used_pose(chosen_p: dict[str, Any], used_u: set[str], used_p: set[str]) -> None:
        uid = str(chosen_p.get("asset_uid") or "").strip()
        if uid:
            used_u.add(uid)
            global_pose_counts[uid] = int(global_pose_counts.get(uid, 0)) + 1
        fp = str(chosen_p.get("file_path") or "").strip()
        if fp:
            used_p.add(fp)

    def _narrow_pose_round_robin(cands_in: list[dict[str, Any]], avoided_families: Optional[set[str]] = None) -> list[dict[str, Any]]:
        if not cands_in:
            return cands_in
        no_pitch_clash = [
            p for p in cands_in
            if not (
                (env_cam_h == "top_flatlay" and str(p.get("camera_height_mode") or "").strip().lower() == "ground_low")
                or (env_cam_h == "ground_low" and str(p.get("camera_height_mode") or "").strip().lower() == "top_flatlay")
            )
        ] or cands_in
        no_hist = [p for p in no_pitch_clash if str(p.get("asset_uid") or "") not in hist_pose_uids] or no_pitch_clash
        no_in_flight = [p for p in no_hist if str(p.get("asset_uid") or "") not in in_flight_pose_uids] or no_hist
        min_pose_use = min(int(global_pose_counts.get(str(p.get("asset_uid") or ""), 0)) for p in no_in_flight)
        min_tier_pool = [
            p for p in no_in_flight if int(global_pose_counts.get(str(p.get("asset_uid") or ""), 0)) == min_pose_use
        ] or no_in_flight
        # 放宽动作家族硬互斥为评分软扣分，防止前几镜耗尽大池后把第 3/4 镜逼入仅 42 张的 step_climb 小池
        return min_tier_pool

    picked_gid = str((picked_env or {}).get("scene_group_id") or (picked_env or {}).get("asset_uid") or "").strip()
    env_cam_h = str((picked_env or {}).get("camera_height_mode") or "").strip().lower()
    env_vibe = str((picked_env or {}).get("style_vibe") or "").strip().lower()
    picked_poses: list[Optional[dict[str, Any]]] = []
    all_poses = list(bundle.get("poses") or [])
    if prod_mode == "object":
        t_shape = str((c_prof_sel or {}).get("shape_archetype") or "")
        cmode_sel = str((c_prof_sel or {}).get("carrier_mode") or "tabletop_or_hand")
        is_v7_p = bool(bundle.get("is_v7_pack"))
        obj_poses_all = [
            p for p in all_poses
            if (p.get("body_zone") == "object" or p.get("product_mode") == "object" or bool(p.get("strict_cat_only")) or bool(p.get("is_shape_archetype")))
            and str(p.get("asset_status") or "active").lower() != "needs_adjust"
        ]
        if cmode_sel == "floor_only":
            obj_poses_car = [
                p for p in obj_poses_all
                if str(p.get("pose_category") or "") == "floor_layout" or str(p.get("placement") or "") == "floor_stand"
            ]
        elif cmode_sel == "tabletop_or_hand":
            obj_poses_car = [
                p for p in obj_poses_all
                if str(p.get("pose_category") or "") != "floor_layout" and str(p.get("placement") or "") != "floor_stand"
            ]
        else:
            obj_poses_car = obj_poses_all
        if not obj_poses_car:
            obj_poses_car = obj_poses_all
        exact_obj_poses = [
            p for p in obj_poses_car
            if _pose_matches_object_cat(p, cat_l3, is_v7_pack=is_v7_p, allow_shape_fallback=False)
        ]
        obj_poses = exact_obj_poses or [
            p for p in obj_poses_car
            if _pose_matches_object_cat(p, cat_l3, is_v7_pack=is_v7_p, target_shape_archetype=t_shape, allow_shape_fallback=True)
        ]
        shot_specs = resolve_body_zone_shot_specs("object", slot_idx, env_has_seating=False, seed_int=seed_int)
        if obj_poses:
            used_uids: set[str] = set()
            used_paths: set[str] = set()
            for i, sh in enumerate(shot_specs):
                cands = [
                    p for p in obj_poses
                    if str(p.get("asset_uid") or "") not in used_uids and _pose_path_unused(p, used_paths)
                ]
                if not cands:
                    cands = [p for p in obj_poses if str(p.get("asset_uid") or "") not in used_uids] or obj_poses
                cands = _narrow_pose_round_robin(cands)
                target_sc = str(sh.get("shot_scale") or "").upper()
                pref_scales = list(sh.get("preferred_scales") or [])
                scored_obj: list[tuple[float, dict[str, Any]]] = []
                for p in cands:
                    uid = str(p.get("asset_uid") or "")
                    psc = str(p.get("shot_scale") or "").upper()
                    pcam_h = str(p.get("camera_height_mode") or "").strip().lower()
                    pvibe = str(p.get("style_vibe") or "").strip().lower()
                    sc_val = 0.0
                    if psc == target_sc:
                        sc_val += 22.0
                    elif psc in pref_scales:
                        sc_val += 14.0
                    if (env_cam_h == "top_flatlay" and pcam_h == "ground_low") or (env_cam_h == "ground_low" and pcam_h == "top_flatlay"):
                        sc_val -= 60.0
                    elif env_cam_h and pcam_h == env_cam_h:
                        sc_val += 6.0
                    if env_vibe and pvibe == env_vibe:
                        sc_val += 8.0
                    g_cnt = int(global_pose_counts.get(uid, 0))
                    g_7d = int(global_pose_recent_7d.get(uid, 0))
                    pair_cnt = int(global_pair_counts.get(f"{picked_gid}|{uid}", 0)) if picked_gid else 0
                    if g_cnt == 0:
                        sc_val += 25.0
                    if uid in hist_pose_uids:
                        sc_val -= 60.0
                    sc_val -= 14.0 * g_cnt + 9.0 * g_7d + 24.0 * pair_cnt
                    sc_val += 1.5 * min(int(p.get("pass_count") or 0), 5) - 6.0 * int(p.get("reject_count") or 0)
                    scored_obj.append((sc_val, p))
                scored_obj.sort(
                    key=lambda pair: (
                        -round(pair[0], 3),
                        hashlib.sha1(f"{seed_int}:{slot_idx}:{i}:{picked_gid}:{pair[1].get('asset_uid') or ''}".encode("utf-8")).hexdigest(),
                    )
                )
                best_obj_sc = scored_obj[0][0]
                top_obj = [p for sc, p in scored_obj if sc >= best_obj_sc - 6.0][:6]
                top_obj.sort(
                    key=lambda p: hashlib.sha1(f"pick-obj:{seed_int}:{slot_idx}:{i}:{picked_gid}:{p.get('asset_uid') or ''}".encode("utf-8")).hexdigest()
                )
                chosen = top_obj[0]
                _record_used_pose(chosen, used_uids, used_paths)
                picked_poses.append(chosen)
        if len(picked_poses) < 4:
            picked_poses = []
    elif prod_mode == "wearable":
        zone_poses = _filter_poses_for_context(
            poses=all_poses,
            prod_mode=prod_mode,
            body_zone=body_zone,
            effective_gender=effective_gender,
            target_age_group=target_age_group,
            has_back=has_back,
            picked_env=picked_env,
            garment_profile=garment_profile,
            cat_l3=cat_l3,
        )
        env_has_seating = (bool(picked_env.get("has_seating")) if picked_env else True) and (not disallow_seated)
        if disallow_seated:
            zone_poses = [
                p for p in zone_poses
                if not (bool(p.get("requires_seating")) or p.get("shot_scale") == "SEATED_FULL")
            ]

        def _age_exact(p: dict[str, Any]) -> bool:
            if target_age_group not in ("middle_aged", "youth"):
                return p.get("age_group") in ("young_adult", "all", "")
            return p.get("age_group") == target_age_group

        def _age_compatible(p: dict[str, Any]) -> bool:
            if target_age_group not in ("middle_aged", "youth"):
                return True
            return p.get("age_group") in (target_age_group, "all", "")

        shot_specs = resolve_body_zone_shot_specs(
            body_zone,
            slot_idx,
            env_has_seating=env_has_seating,
            seed_int=seed_int,
            randomize_order=randomize_order,
        )
        if zone_poses:
            used_uids: set[str] = set()
            used_paths: set[str] = set()
            post_used_families: set[str] = set()

            for i, sh in enumerate(shot_specs):
                target_sc = str(sh.get("shot_scale") or "").upper()
                pref_scales = list(sh.get("preferred_scales") or [])
                is_headless_slot = (not bool(sh.get("include_persona_ref", True))) or (target_sc in HEADLESS_SHOT_SCALES)
                if (not env_has_seating) and (target_sc == "SEATED_FULL" or "SEATED_FULL" in pref_scales):
                    pref_scales = [sc for sc in pref_scales if sc != "SEATED_FULL"]
                    for alt_sc in ("THREE_QUARTER", "FULL_BODY", "CHEST_HALF"):
                        if alt_sc not in pref_scales:
                            pref_scales.append(alt_sc)
                    if target_sc == "SEATED_FULL":
                        target_sc = "THREE_QUARTER" if body_zone == "headwear" else "FULL_BODY"

                # 物理硬门禁：非无头镜位绝不混入无头局部动作，同时过滤掉同帖已选动作，并防止鞋履腿鞋图混入非鞋类局部微距
                slot_base_pool = zone_poses
                if not is_headless_slot:
                    headed_pool = [
                        p for p in zone_poses
                        if not _is_headless_shot(str(p.get("shot_scale") or ""), p)
                    ]
                    if headed_pool:
                        slot_base_pool = headed_pool
                if target_sc == "FULL_BODY":
                    full_compatible = [
                        p for p in slot_base_pool
                        if str(p.get("shot_scale") or "").upper() not in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL")
                    ]
                    if full_compatible:
                        slot_base_pool = full_compatible
                if body_zone == "footwear" and target_sc == "LOW_ANGLE_SHOE":
                    shoe_low_pool = [
                        p for p in slot_base_pool
                        if str(p.get("shot_scale") or "").upper() == "LOW_ANGLE_SHOE" or p.get("body_zone") == "footwear"
                    ]
                    if shoe_low_pool:
                        slot_base_pool = shoe_low_pool
                cands = [
                    p for p in slot_base_pool
                    if str(p.get("asset_uid") or "") not in used_uids and _pose_path_unused(p, used_paths)
                ]
                if body_zone != "footwear" and target_sc == "MACRO_DETAIL":
                    non_shoe_cands = [
                        p for p in cands
                        if str(p.get("body_zone") or "").lower() != "footwear"
                        and str(p.get("pose_category") or "").lower() != "footwear_legs"
                        and str(p.get("shot_scale") or "").upper() != "LOW_ANGLE_SHOE"
                    ]
                    if non_shoe_cands:
                        cands = non_shoe_cands
                if not cands:
                    cands = [p for p in slot_base_pool if str(p.get("asset_uid") or "") not in used_uids] or slot_base_pool
                cands = _narrow_pose_round_robin(cands, post_used_families)

                shot1_pitch = _extract_camera_pitch(picked_poses[0]) if (i > 0 and picked_poses and picked_poses[0] is not None) else ""
                scored_poses: list[tuple[float, dict[str, Any]]] = []
                for p in cands:
                    uid = str(p.get("asset_uid") or "")
                    psc = str(p.get("shot_scale") or "").upper()
                    pf = _resolve_pose_family(p)
                    pcam_h = str(p.get("camera_height_mode") or "").strip().lower()
                    pvibe = str(p.get("style_vibe") or "").strip().lower()
                    p_pitch = _extract_camera_pitch(p)

                    sc_val = 0.0
                    # 1) 景别适配与全身骨架派生分
                    can_derive_from_full = (
                        psc in ("FULL_BODY", "THREE_QUARTER", "SEATED_FULL")
                        and target_sc in ("CHEST_HALF", "THREE_QUARTER", "MACRO_DETAIL", "HAND_DETAIL")
                        and not (body_zone == "headwear" and target_sc == "HEAD_CLOSEUP")
                    )
                    if psc == target_sc:
                        sc_val += 22.0
                    elif psc in pref_scales:
                        idx_pref = pref_scales.index(psc)
                        sc_val += max(10.0, 16.0 - 2.0 * idx_pref)
                    elif can_derive_from_full:
                        sc_val += 6.0
                    elif is_headless_slot and psc not in HEADLESS_SHOT_SCALES and not can_derive_from_full:
                        sc_val -= 25.0
                    elif target_sc in ("FULL_BODY", "SEATED_FULL") and psc in HEADLESS_SHOT_SCALES:
                        sc_val -= 40.0
                    else:
                        sc_val -= 10.0

                    # 2) 性别、年龄与无遮挡脸偏好
                    if effective_gender in ("男", "女"):
                        if p.get("gender") == effective_gender:
                            sc_val += 8.0
                        elif p.get("gender") in ("通用", ""):
                            sc_val += 3.0
                    if _age_exact(p):
                        sc_val += 4.0
                    elif not _age_compatible(p):
                        sc_val -= 8.0
                    if sh.get("prefer_unobstructed_face") and any(
                        k in f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}" for k in ("扶帽", "理帽", "压帽", "遮阳")
                    ):
                        sc_val -= 14.0

                    # 3) 机位俯仰角节奏分（纯软加分，绝不锁死 2 个动作）
                    if (not is_headless_slot) and i in (0, 1) and p_pitch == "eye_level":
                        sc_val += 6.0
                    elif (not is_headless_slot) and i == 2 and shot1_pitch:
                        if (shot1_pitch == "eye_level" and p_pitch in ("low_angle_up", "high_angle_down")) or (
                            shot1_pitch != "eye_level" and p_pitch and p_pitch != shot1_pitch
                        ):
                            sc_val += 8.0

                    # 4) 风格与拍摄高度软加分（彻底消除硬裁剪砍池）
                    if (env_cam_h == "top_flatlay" and pcam_h == "ground_low") or (env_cam_h == "ground_low" and pcam_h == "top_flatlay"):
                        sc_val -= 60.0
                    elif env_cam_h and pcam_h == env_cam_h:
                        sc_val += 6.0
                    if env_vibe and pvibe == env_vibe:
                        sc_val += 8.0

                    # 5) 零使用冷启动 + 全局频次衰减 + 历史排重 + 家族去重 + 组合冷却
                    g_cnt = int(global_pose_counts.get(uid, 0))
                    g_7d = int(global_pose_recent_7d.get(uid, 0))
                    pair_cnt = int(global_pair_counts.get(f"{picked_gid}|{uid}", 0)) if picked_gid else 0
                    if g_cnt == 0:
                        sc_val += 25.0
                    sc_val -= 14.0 * g_cnt + 9.0 * g_7d + 24.0 * pair_cnt
                    if body_zone == "footwear" and target_sc == "THREE_QUARTER" and (
                        pf in ("seated_chill", "lean_rest", "touch_garment") or psc == "SEATED_FULL"
                    ):
                        sc_val += 10.0
                    if uid in hist_pose_uids:
                        sc_val -= 60.0
                    if pf in post_used_families:
                        sc_val -= 32.0
                    sc_val -= 10.0 * int(hist_family_counts.get(pf, 0))
                    sc_val += 1.5 * min(int(p.get("pass_count") or 0), 5) - 6.0 * int(p.get("reject_count") or 0)
                    scored_poses.append((sc_val, p))

                scored_poses.sort(
                    key=lambda pair: (
                        -round(pair[0], 3),
                        hashlib.sha1(f"{seed_int}:{slot_idx}:{i}:{picked_gid}:{pair[1].get('asset_uid') or ''}".encode("utf-8")).hexdigest(),
                    )
                )
                best_pose_sc = scored_poses[0][0]
                top_poses = [p for sc, p in scored_poses if sc >= best_pose_sc - 6.0][:6]
                top_poses.sort(
                    key=lambda p: hashlib.sha1(f"pick-pose:{seed_int}:{slot_idx}:{i}:{picked_gid}:{p.get('asset_uid') or ''}".encode("utf-8")).hexdigest()
                )
                chosen = top_poses[0]
                _record_used_pose(chosen, used_uids, used_paths)
                post_used_families.add(_resolve_pose_family(chosen))
                picked_poses.append(chosen)

        if not any(picked_poses):
            picked_poses = []

    return picked_poses, picked_env


def select_env_group_views(
    bundle: dict[str, Any],
    picked_env: Optional[dict[str, Any]],
    env_mode: str = "multi_angle",
    lighting_style: str = "jd_daylight",
    seed_int: int = 0,
    slot_idx: int = 0,
    global_env_uid_counts: Optional[dict[str, int]] = None,
) -> list[dict[str, Any]]:
    """
    输出 4 张与 4 镜头一一对应的同地点场景图（剔除同组跨室内外/跨昼夜混串视角）：
    - single 模式：4 镜头固定共用 picked_env 并各自赋予差异化裁切方位；
    - multi_angle 模式：同组同质视角内按全局使用频次 + dhash 抽取 4 张视角（1~3 张组自动多方位/变焦裁切补齐 4 镜）。
    """
    if not picked_env:
        return []
    if str(env_mode or "").strip().lower() == "single":
        return sample_four_views_from_group([picked_env], seed_int=seed_int, slot_idx=slot_idx, target_count=4, global_env_uid_counts=global_env_uid_counts)
    gid = str(picked_env.get("scene_group_id") or "").strip()
    if not gid:
        return sample_four_views_from_group([picked_env], seed_int=seed_int, slot_idx=slot_idx, target_count=4, global_env_uid_counts=global_env_uid_counts)
    all_envs = list(bundle.get("env_sheets") or [])
    homogeneous = _collect_homogeneous_group_views(all_envs, picked_env, lighting_style=lighting_style)
    if not homogeneous:
        return sample_four_views_from_group([picked_env], seed_int=seed_int, slot_idx=slot_idx, target_count=4, global_env_uid_counts=global_env_uid_counts)
    return sample_four_views_from_group(homogeneous, seed_int=seed_int, slot_idx=slot_idx, target_count=4, global_env_uid_counts=global_env_uid_counts)


def select_camera_rule(
    camera_rules: list[dict[str, Any]],
    body_zone: str,
    shot_scale: str,
    seed_int: int,
    slot_idx: int,
) -> dict[str, Any]:
    """按 body_zone + shot_scale 选择纯文本机位焦段规则（prompt_only: true）。"""
    if not camera_rules:
        return {
            "id": "CAM-RULE-DEFAULT",
            "title": "24mm–28mm 原生手持三分构图直拍",
            "device": "iPhone 24mm–28mm f/1.78–f/4.0 原生主摄手持直拍（保留手机 CMOS 微米级原生锐化颗粒）",
            "focal_length": "26mm",
            "angle": "朋友手持微仰拍或平视三分构图",
            "dof": "真实手机物理深景深，主体衣料纹理清晰且背景空间透视可辨，前景边缘保留轻微失焦遮挡层次",
            "framing_rule": "24mm–28mm 朋友手持微仰拍或平视三分构图，主体略偏三分线、保留自然呼吸留白与前景边缘轻微失焦遮挡层次",
            "prompt_only": True,
        }
    exact = [
        c for c in camera_rules
        if body_zone in (c.get("body_zones") or []) and shot_scale in (c.get("shot_scales") or [])
    ]
    scale_only = [c for c in camera_rules if shot_scale in (c.get("shot_scales") or [])]
    zone_only = [c for c in camera_rules if body_zone in (c.get("body_zones") or [])]
    pool = exact or scale_only or zone_only or camera_rules
    return pool[(seed_int // 7 + slot_idx) % len(pool)]


def select_lighting_rule(
    lighting_rules: list[dict[str, Any]],
    env_meta: Optional[dict[str, Any]],
    body_zone: str,
    prod_mode: str,
    seed_int: int,
    slot_idx: int,
) -> dict[str, Any]:
    """锁定与所选纯净空镜 lighting_tag 一致的纯文本光影色温规则（确保 4 镜头同光同色温）。"""
    if not lighting_rules:
        return {
            "id": "LIGHT-OVERCAST-SOFT",
            "lighting_tag": "overcast_soft",
            "title": "户外阴天自然侧顺天光",
            "color_temp": "5800K",
            "light_direction": "户外阴天自然侧顺天光，保留真实日光/树荫光比反差",
            "shadow_quality": "受光侧局部高光自然微亮，下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板",
            "color_rule": "允许人物下颌与衣料边缘自然接收周边天空及草木地面的微弱环境反射色溢，保留手机 CMOS 微米级原生锐化颗粒与未修原片肤质",
            "prompt_only": True,
        }
    env_tag = str((env_meta or {}).get("lighting_tag") or "").strip().lower()
    if env_tag:
        tag_matched = [r for r in lighting_rules if str(r.get("lighting_tag") or "").strip().lower() == env_tag]
        if tag_matched:
            return tag_matched[(seed_int + slot_idx) % len(tag_matched)]
    zone_matched = [r for r in lighting_rules if body_zone in (r.get("suitable_zones") or [])]
    pool = zone_matched or lighting_rules
    if prod_mode == "object":
        obj_pool = [r for r in pool if r.get("lighting_tag") == "camp_bluehour"] or pool
        return obj_pool[(seed_int + slot_idx) % len(obj_pool)]
    return pool[(seed_int // 5 + slot_idx) % len(pool)]


def select_color_harmony_rule(
    color_matrix: dict[str, Any],
    cat_l3: str,
    body_zone: str,
    prod_mode: str,
    primary_hex: str,
    color_bucket: str,
    seed_int: int = 0,
    slot_idx: int = 0,
) -> dict[str, Any]:
    """
    按「三级类目专属色卡优先 -> 仅在同部位/同色相近邻内择优 -> 通用基础色桶兜底」挑选色卡：
    严禁在目标类目暂无专属色卡时跨类目借用其他三级类目的动态色卡（防止串类目污染）。
    """
    if not color_matrix:
        return {}
    norm_cards = [
        _infer_color_card_metadata(k, v)
        for k, v in color_matrix.items()
        if isinstance(v, dict)
    ]
    if not norm_cards:
        return {}

    target_cat = str(cat_l3 or "").strip()
    target_zone = str(body_zone or "").strip().lower()
    if prod_mode == "object" and not target_zone:
        target_zone = "object"
    target_bucket = str(color_bucket or "dark_tone").strip().lower()

    if target_cat and target_cat not in _UNIVERSAL_COLOR_CATS:
        cat_pool = [
            c for c in norm_cards
            if not c.get("is_universal") and str(c.get("cat_l3") or "").strip() == target_cat
        ]
        if cat_pool:
            zone_pool = [
                c for c in cat_pool
                if str(c.get("body_zone") or "").strip().lower() in ("", target_zone)
            ]
            pool = zone_pool or cat_pool
            scored: list[tuple[float, str, dict[str, Any]]] = []
            for card in pool:
                dist = _rgb_distance(primary_hex, str(card.get("primary_hex") or ""))
                bonus = 0.08 if str(card.get("base_bucket") or "").lower() == target_bucket else 0.0
                zone_bonus = 0.05 if str(card.get("body_zone") or "").lower() == target_zone else 0.0
                score = dist - bonus - zone_bonus
                scored.append((score, str(card.get("asset_uid") or card.get("bucket") or ""), card))
            scored.sort(key=lambda it: (it[0], it[1]))
            best_score = scored[0][0]
            near_cluster = [it[2] for it in scored if it[0] <= best_score + 0.05][:2]
            return dict(near_cluster[(seed_int + slot_idx) % len(near_cluster)])

    # 第二优先级：在通用基础池与去类目实拍通用池中按 部位域 × base_bucket × primary_hex 色距择优
    uni_pool = [c for c in norm_cards if bool(c.get("is_universal"))]
    if uni_pool:
        if target_zone == "object":
            zone_compat = [c for c in uni_pool if str(c.get("body_zone") or "").strip().lower() in ("object", "")]
        else:
            zone_compat = [
                c for c in uni_pool
                if str(c.get("body_zone") or "").strip().lower() != "object"
                and str(c.get("body_zone") or "").strip().lower() in ("", target_zone)
            ]
            if not zone_compat:
                zone_compat = [c for c in uni_pool if str(c.get("body_zone") or "").strip().lower() != "object"]
        uni_cand_pool = zone_compat or uni_pool
        has_dyn_universal = any(
            str(c.get("asset_uid") or "").upper().startswith("COLOR:COLOR-DYN-")
            or str(c.get("id") or "").upper().startswith("COLOR-DYN-")
            for c in uni_cand_pool
        )
        if has_dyn_universal:
            scored_u: list[tuple[float, str, dict[str, Any]]] = []
            for card in uni_cand_pool:
                dist = _rgb_distance(primary_hex, str(card.get("primary_hex") or ""))
                bonus = 0.08 if str(card.get("base_bucket") or "").lower() == target_bucket else 0.0
                zone_bonus = 0.06 if str(card.get("body_zone") or "").lower() == target_zone else 0.0
                dyn_bonus = 0.02 if (
                    str(card.get("asset_uid") or "").upper().startswith("COLOR:COLOR-DYN-")
                    or str(card.get("id") or "").upper().startswith("COLOR-DYN-")
                ) else 0.0
                score = dist - bonus - zone_bonus - dyn_bonus
                scored_u.append((score, str(card.get("asset_uid") or card.get("bucket") or ""), card))
            scored_u.sort(key=lambda it: (it[0], it[1]))
            best_u = scored_u[0][0]
            near_u = [it[2] for it in scored_u if it[0] <= best_u + 0.05][:2]
            return dict(near_u[(seed_int + slot_idx) % len(near_u)])
        for card in uni_cand_pool:
            if str(card.get("base_bucket") or "").lower() == target_bucket or str(card.get("bucket") or "").lower() == target_bucket:
                return dict(card)
        return dict(uni_cand_pool[0])

    for key in (target_bucket, "dark_tone"):
        if isinstance(color_matrix.get(key), dict):
            return _infer_color_card_metadata(key, color_matrix[key])
    return dict(norm_cards[0])


def resolve_zone_color_rule(color_rule: dict[str, Any], body_zone: str, color_bucket: str, primary_hex: str) -> dict[str, Any]:
    """解析部位自适应色卡：优先读取 color_rule.zone_overrides[body_zone]，否则回退智能默认表，并保留类目/部位元信息。"""
    resolved = _infer_color_card_metadata(str((color_rule or {}).get("id") or (color_rule or {}).get("bucket") or color_bucket), dict(color_rule or {}))
    z_map = resolved.get("zone_overrides") if isinstance(resolved.get("zone_overrides"), dict) else {}
    z_override = z_map.get(body_zone) if isinstance(z_map.get(body_zone), dict) else None
    if not z_override:
        bucket_defaults = DEFAULT_ZONE_COLOR_OVERRIDES.get(color_bucket) or DEFAULT_ZONE_COLOR_OVERRIDES["dark_tone"]
        z_override = bucket_defaults.get(body_zone) or bucket_defaults["upper_body"]

    for key in (
        "outerwear_hex", "outerwear_desc",
        "inner_layer_hex", "inner_layer_desc",
        "secondary_garment_hex", "secondary_garment_desc",
        "footwear_hex", "footwear_desc",
        "background_hex", "background_desc",
    ):
        if z_override.get(key):
            resolved[key] = z_override[key]
        elif key not in resolved:
            resolved[key] = ""
        if key.endswith("_desc") and isinstance(resolved.get(key), str):
            resolved[key] = _neutralize_legacy_outdoor_rule_text(resolved[key])

    resolved["active_body_zone"] = body_zone
    if not str(resolved.get("bucket") or "").strip():
        resolved["bucket"] = color_bucket
    if not str(resolved.get("base_bucket") or "").strip():
        resolved["base_bucket"] = color_bucket
    resolved["sampled_primary_hex"] = primary_hex
    if not str(resolved.get("primary_hex") or "").strip():
        resolved["primary_hex"] = primary_hex
    return resolved


def _lock_deterministic_companion_text(text: str, seed_int: int, slot_idx: int) -> str:
    """将陪衬单品中的斜杠/“或”多选词确定性锁定为唯一单色单款，杜绝 4 图跨镜头换裤换鞋。"""
    s = str(text or "").strip()
    if not s:
        return ""
    oat_or_cement = "燕麦米杏色" if ((seed_int + slot_idx) % 2 == 0) else "浅水泥灰色"
    for pat, rep in (
        ("纯黑/炭灰/浅灰", "深炭黑"),
        ("纯黑/深灰", "深炭黑"),
        ("炭黑/深冷灰", "深炭黑"),
        ("黑白灰鞋款", "灰白低帮运动鞋"),
        ("燕麦米杏或浅水泥灰", oat_or_cement),
        ("纯白/浅灰", "纯白"),
        ("浅灰/燕麦", "浅燕麦"),
        ("深炭灰或深藏青", "深炭灰"),
        ("深丹宁蓝或深咖灰", "深丹宁蓝"),
        ("浅燕麦/暖米灰", "浅燕麦"),
        ("浅燕麦/冷米灰", "浅冷米灰"),
        ("浅燕麦/暖灰", "浅燕麦"),
        ("炭黑或深水洗丹宁", "深炭黑"),
        ("浅卡其/浅水洗灰", "浅卡其"),
        ("浅水泥灰/浅卡其", "浅水泥灰"),
        ("纯黑或炭灰", "深炭黑"),
        ("深灰/炭黑", "深炭黑"),
        ("冷白/浅雾灰", "冷白"),
        ("深石板灰/深军绿", "深石板灰"),
    ):
        s = s.replace(pat, rep)
    s = re.sub(r"\s*#\d+\b", "", s)
    return s.strip()


def _build_zone_outfit_clause(
    body_zone: str,
    color_rule: dict[str, Any],
    seed_int: int = 0,
    slot_idx: int = 0,
    effective_gender: str = "",
) -> str:
    """按售卖部位生成反穿帮与防串色约束（不锁死具体穿搭单品，由模型按商品与实景自由搭配日常私服）。"""
    lock = lambda v: _lock_deterministic_companion_text(str(v or ""), seed_int, slot_idx)
    tone_hints = "、".join(
        x for x in (
            lock(color_rule.get("outerwear_desc")),
            lock(color_rule.get("secondary_garment_desc")),
        )
        if x
    )
    tone_note = f"整体可参考{tone_hints}等低饱和日常邻近色（" if tone_hints else "整体"
    if body_zone == "object":
        return (
            f"陈列台面与背景协调：台面选用{lock(color_rule.get('secondary_garment_desc') or '干净浅木纹或自然路面')}，"
            f"背景与环境自然融合，绝不堆砌无关杂物。"
        )
    if body_zone == "bag":
        return (
            f"箱包专属私服边界（{tone_note}不限定具体款式，根据 @图1 包款调性与所处实景自由搭配日常素净私服，4图全程穿同一套不换款）："
            f"陪伴私服必须为纯素面低饱和无标单品，严禁把 @图1 包体的拼色区块、品牌 Logo 或字母图案克隆印到模特上衣或外套胸口。"
        )
    if body_zone == "headwear":
        return (
            f"帽饰专属私服边界（{tone_note}不限定具体款式，按所处场景自然搭配日常无标私服，4图全程一致）："
            f"绝对不遮挡头部主品帽子，肩线与领口干净利落。"
        )
    if body_zone == "handwear":
        return (
            f"手部配饰专属私服边界（{tone_note}不限定具体款式，按场景自然搭配无标日常私服，4图全程一致）："
            f"袖口利落露出手套与腕口，严禁双手插兜。"
        )
    if body_zone == "lower_body":
        is_male = str(effective_gender or "").strip() in ("男", "male", "M")
        top_rule = (
            "男款上装选用常规合身休闲T恤、卫衣或外套（自然至胯骨以上或轻微塞衣角以清晰露出裤腰与版型，严禁穿女式露脐超短上衣或露肚皮）"
            if is_male
            else "上装自然搭配合身日常素面单品（利落露出裤腰与裤型线条，不长过胯部遮挡主品）"
        )
        return (
            f"下装裤型专属私服边界（{tone_note}不限定具体款式，按商品调性与场景季节自由搭配，4图全程同一套不换款）："
            f"{top_rule}，搭配舒适日常鞋款，无醒目大标。"
        )
    if body_zone == "footwear":
        return (
            f"鞋履专属私服边界（{tone_note}不限定具体款式，按鞋款调性与季节由模型自由搭配日常素净私服，4图全程同一套不换款）："
            f"上装与裤装/裙装自然和谐、清爽利落不拖地遮盖鞋面与鞋型，无喧宾夺主大商标。"
        )
    # upper_body
    return (
        f"上装专属私服边界（{tone_note}不限定具体款式，按主品风格与季节自由搭配日常素净下装与鞋履，4图全程同一套不换款）："
        f"严禁在主品外再叠穿其他外套遮挡主品，下装与鞋履均无醒目大商标。"
    )


def _build_garment_wear_state_lock(
    prod_mode: str,
    body_zone: str,
    garment_profile: Optional[dict[str, Any]],
    mv_pic_ref: str,
) -> str:
    """生成全篇 4 图服装款式与穿法一致锁（允许各镜顺应线稿自然拉合立领或微调门襟，杜绝串色换裤换鞋）。"""
    if prod_mode == "object":
        return f"【全篇4图器物外观强一致锁】：机身外形、按键位置、光学透镜与标识 100% 锁死 {mv_pic_ref}，严禁增减接口或改色。"
    profile = garment_profile or {}
    if body_zone == "upper_body" and profile.get("has_zipper"):
        hood_note = "连帽自然垂落肩后不戴起，" if profile.get("has_hood") else ""
        wear_state = f"{hood_note}门襟拉链与防风立领顺应各镜动作线稿自然拉合或微调高度"
    elif body_zone == "upper_body":
        wear_state = "主品版型、领口罗纹弧度与胸前图案落位 4 图统一"
    else:
        wear_state = "主品版型、标志位置、拼接配色与穿戴方式 4 图统一"
    return (
        f"【全篇4图服装与穿法强一致锁】：主品款式纹理配色锁死 {mv_pic_ref}，{wear_state}；"
        "陪衬内搭、长裤及鞋袜 4 图保持同一套单色无标单品，禁换裤型鞋色。"
    )


def compose_2x2_pose_grid_if_available(pose_paths: list[str], out_path: Path) -> Optional[str]:
    """若系统装有 Pillow 且 4 张源线稿均已在本地落盘，直接合成 2400x3200 2x2 线稿板；冷盘未落盘或异常时安全返回 None。"""
    if not HAS_PIL or Image is None or len(pose_paths) < 4:
        return None
    resolved_paths: list[Path] = []
    for raw_p in pose_paths[:4]:
        s = str(raw_p or "").strip()
        if not s:
            return None
        p = Path(s).expanduser()
        if not p.is_file():
            return None
        resolved_paths.append(p)
    CW, CH = 1200, 1600
    grid = Image.new("RGB", (CW * 2, CH * 2), (255, 255, 255))
    try:
        for i, p in enumerate(resolved_paths):
            gx, gy = (i % 2) * CW, (i // 2) * CH
            with Image.open(p) as im:
                cell = im.convert("RGB").resize((CW, CH), PIL_LANCZOS)
                grid.paste(cell, (gx, gy))
        out_path.parent.mkdir(parents=True, exist_ok=True)
        grid.save(out_path, format="PNG")
        return str(out_path)
    except Exception:
        return None


def _is_headless_shot(shot_scale: str, matched_pose: Optional[dict[str, Any]]) -> bool:
    if str(shot_scale or "").upper() in HEADLESS_SHOT_SCALES:
        return True
    if matched_pose:
        head_dir = str(matched_pose.get("head_direction") or "")
        if "无头" in head_dir or "不露脸" in head_dir:
            return True
        pscale = str(matched_pose.get("shot_scale") or "").upper()
        if pscale in HEADLESS_SHOT_SCALES:
            return True
        if pscale in ("HEAD_CLOSEUP", "CHEST_HALF", "THREE_QUARTER", "FULL_BODY", "SEATED_FULL"):
            return False
    return False


def _sanitize_realism_rule_text(text: str, env_ord_ref: str = "") -> str:
    """清除商业 HDR/影楼平光反自然描述，并按当前镜头的实景参考图序号动态对齐环境色溢引用。"""
    s = str(text or "").strip()
    if not s:
        return ""
    replacements = (
        ("均匀包裹商品与人像面部，", "保留真实日光/树荫光比反差（受光侧局部高光自然微亮，下颌、颈窝、腋下与衣摆折痕保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板），"),
        ("均匀包裹商品与人像面部", "保留真实日光/树荫光比反差（下颌、颈窝与衣摆折痕保留真实压暗过渡阴影，拒绝影楼补光板）"),
        ("均匀包裹主体无死黑硬影", "保留真实日光/树荫光比反差与下颌/衣摆自然压暗过渡阴影（拒绝 HDR 阴影提亮与影楼平光补亮）"),
        ("高光不溢出、深色暗部保留清晰缝线纹理", "受光侧局部高光自然微亮，深色暗部与衣摆折痕保留真实压暗过渡阴影"),
        ("剔除环境绿植偏色污染", "允许人物下颌与衣料边缘自然接收来自实景天空及周边草木地面的微弱环境反射色溢（Ambient Color Spill）"),
        ("正面阴影靠环境漫射光充分补亮不发黑", "背光侧正面、下颌、颈窝与腋下保留真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板"),
        ("画面构图完整居中，保留10%呼吸留白", "采用 24mm–28mm 朋友手持微仰拍或平视三分构图（主体略偏三分线、保留自然呼吸留白与前景边缘轻微失焦遮挡层次）"),
        ("画面构图完整居中，保留 10% 呼吸留白", "采用 24mm–28mm 朋友手持微仰拍或平视三分构图（主体略偏三分线、保留自然呼吸留白与前景边缘轻微失焦遮挡层次）"),
        ("主体居中保留10%呼吸留白", "主体略偏三分线、保留自然呼吸留白与前景边缘轻微失焦遮挡层次"),
    )
    for bad, good in replacements:
        s = s.replace(bad, good)
    if env_ord_ref:
        s = re.sub(r"第\s*4\s*张参考图（@图4）", env_ord_ref, s)
        s = s.replace("@图4", env_ord_ref)
    else:
        s = re.sub(r"来自第\s*4\s*张参考图（@图4）", "来自实景环境", s)
        s = s.replace("第4张参考图（@图4）", "实景环境").replace("@图4", "实景环境")
    return s


def _build_persona_accessory_clause(persona: dict[str, Any], body_zone: str, allow_uniform_backpack: bool = False) -> str:
    """生成角色配饰规范：仅在 allow_uniform_backpack=True 时允许极简无标单侧徒步背包肩带轻搭外肩，否则严禁任何背包肩带。"""
    acc = str(persona.get("accessories") or "").strip()
    if body_zone == "upper_body":
        if allow_uniform_backpack:
            base_rule = (
                "在不遮挡胸前刺绣/印花与主门襟拉链的前提下，允许自然随性状态"
                "（如允许极简纯黑/深灰无任何字标的单侧徒步背包肩带轻搭外肩压出真实受力衣褶，严禁斜跨胸前遮挡胸标或编造墨镜/帽子）"
            )
        else:
            base_rule = (
                "在不遮挡胸前刺绣/印花与主门襟拉链的前提下，保持极简无背包无肩带状态"
                "（严禁编造背包肩带、双肩包、斜挎包、墨镜或帽子）"
            )
        if acc and acc != "无":
            return f"配饰保留{acc}并保持自然随性（{base_rule}）"
        return f"配饰自然随性（{base_rule}）"
    return f"配饰仅用{acc or '无'}"


def _format_camera_and_lighting_text(
    cam_rule: dict[str, Any],
    light_rule: dict[str, Any],
    env_ord_ref: str = "",
    *,
    is_indoor: bool = False,
) -> str:
    cam_title = _clean_corpus_meta_noise(str(cam_rule.get("title") or cam_rule.get("id") or "原生手持机位")) or "原生手持机位"
    cam_dev = _clean_corpus_meta_noise(str(cam_rule.get("device") or cam_rule.get("focal_length") or "iPhone 24mm–28mm 原生手持直拍")) or "iPhone 24mm–28mm 原生手持直拍"
    cam_angle = str(cam_rule.get("angle") or "").strip()
    cam_dof = str(cam_rule.get("dof") or "真实手机物理深景深").strip()
    cam_frame = _neutralize_legacy_outdoor_rule_text(
        str(cam_rule.get("framing_rule") or cam_rule.get("composition_rule") or "").strip(),
        is_indoor=is_indoor,
    )
    cam_parts = [f"{cam_title}（{cam_dev}"]
    if cam_angle:
        cam_parts.append(cam_angle)
    cam_parts.append(cam_dof)
    if cam_frame:
        cam_parts.append(cam_frame)
    cam_str = _neutralize_legacy_outdoor_rule_text(
        _sanitize_realism_rule_text("，".join(cam_parts) + "）", env_ord_ref=env_ord_ref),
        is_indoor=is_indoor,
    )

    l_title = _clean_corpus_meta_noise(str(light_rule.get("title") or light_rule.get("id") or ("室内柔和自然窗光" if is_indoor else "户外自然天光"))) or ("室内柔和自然窗光" if is_indoor else "户外自然天光")
    l_temp = str(light_rule.get("color_temp") or "").strip()
    l_dir = str(light_rule.get("light_direction") or light_rule.get("light") or "").strip()
    l_shadow = str(light_rule.get("shadow_quality") or light_rule.get("exposure_rule") or "").strip()
    l_color = str(light_rule.get("color_rule") or cam_rule.get("color_rule") or "手机原片白平衡还原商品固有色").strip()
    l_title_str = f"{l_title}({l_temp})" if (l_temp and l_temp not in l_title) else l_title
    l_parts = [l_title_str]
    if l_dir:
        l_parts.append(l_dir)
    if l_shadow:
        l_parts.append(l_shadow)
    if l_color:
        l_parts.append(l_color)
    light_str = _neutralize_legacy_outdoor_rule_text(
        _sanitize_realism_rule_text("，".join(l_parts), env_ord_ref=env_ord_ref),
        is_indoor=is_indoor,
    )
    return f"机位焦段规则（纯文本控制）：{cam_str}；光影色温规则（纯文本锁空镜一致性）：{light_str}。"


def _sanitize_zip_and_seat_text(
    text: str,
    no_zipper: bool,
    env_has_seating: bool,
    env_has_bench: bool,
) -> str:
    s = str(text or "").strip()
    if not s:
        return ""
    if no_zipper:
        for bad, repl in (
            ("拉高防风立领", "轻理圆领罗纹领缘"),
            ("轻理防风立领", "轻理领缘与肩线"),
            ("防风立领", "罗纹领口"),
            ("拉合门襟拉链", "轻挽罗纹袖口"),
            ("拉门襟拉链", "轻抚袖口与下摆"),
            ("捏门襟拉链", "轻理罗纹袖口"),
            ("门襟拉链", "胸前罗纹织物"),
            ("压胶拉链头", "针织罗纹包边"),
            ("撕魔术贴", "整理罗纹袖口"),
            ("魔术贴调节袢", "罗纹收口细节"),
            ("拉链", "套头领口"),
        ):
            s = s.replace(bad, repl)
    if not env_has_seating:
        for bad, repl in (
            ("石阶自然坐姿", "实景自然站立或轻缓迈步"),
            ("台阶自然坐姿", "实景自然站立或缓步抓拍"),
            ("自然坐姿", "自然站姿或缓步抓拍"),
            ("公园木长椅坐姿", "实景自然站立姿态"),
            ("坐在户外石阶", "站在实景地面"),
            ("坐在长椅上", "自然站在实景中"),
            ("坐姿", "站立/行走姿态"),
        ):
            s = s.replace(bad, repl)
    elif not env_has_bench:
        for bad, repl in (
            ("公园木长椅", "实景既有石阶"),
            ("木条长椅", "实景既有石阶"),
            ("长椅", "实景既有石阶"),
        ):
            s = s.replace(bad, repl)
    return s


_LIVELY_EXPRESSION_GROUPS: dict[str, tuple[str, ...]] = {
    "warm_smile": (
        "像被朋友轻唤名字般自然回头看镜头，眉眼弯弯带淡淡浅笑，亲切鲜活",
        "迎着侧方自然光轻扬嘴角柔和微笑，眼神放松明亮不僵硬",
        "微侧转头展露松弛浅笑，嘴角轻扬自然充满日常好心情",
        "自然抬手轻撩耳侧发丝斜侧浅笑，眉眼舒展松弛生动",
    ),
    "candid_motion": (
        "边走边轻松偏头望向侧前方街景，发丝微动神态自在轻快",
        "停步微倚或落座时随性望向远景，呼吸舒展嘴角带若有似无的轻松笑意",
        "侧身微仰抬头感受周边光线氛围，神情通透自然像朋友随手连拍",
    ),
    "focused_interact": (
        "微微低头专注轻理衣领、包带或鞋履细节，侧颜线条柔和松弛",
        "迈步中自然低眸看向前方路面，步伐轻快神情从容不刻意看镜头",
        "轻瞥身侧景物同时手部自然轻触单品细节，抓拍生活感十足",
    ),
}


def _allocate_post_expression_slots(seed_int: int, slot_idx: int, count: int = 4) -> list[str]:
    """为单篇四宫格无放回分配明显区分的鲜活微表情与视线落点（至少1格轻松笑意、1格动态抓拍、1格低眸微互动）。"""
    rng = random.Random(int(seed_int or 0) * 131 + int(slot_idx or 0) * 977 + 20261209)
    picked: list[str] = []
    for grp_key in ("warm_smile", "candid_motion", "focused_interact"):
        picked.append(rng.choice(_LIVELY_EXPRESSION_GROUPS[grp_key]))
    remaining = [
        e
        for grp in _LIVELY_EXPRESSION_GROUPS.values()
        for e in grp
        if e not in picked
    ]
    rng.shuffle(remaining)
    while len(picked) < max(count, 4) and remaining:
        picked.append(remaining.pop())
    rng.shuffle(picked)
    return picked[: max(count, 4)]


def _allocate_post_orientation_slots(seed_int: int, slot_idx: int, env_has_seating: bool = True) -> list[str]:
    """为单篇四宫格分配互斥的身体朝向与动态基调，彻底消除连着几格重复站走。"""
    rng = random.Random(int(seed_int or 0) * 257 + int(slot_idx or 0) * 613 + 20261211)
    cands = [
        "正面微斜轻快漫步",
        "侧身45°回眸微倚墙面或廊柱",
        "依托实景台阶松弛落座歇脚" if env_has_seating else "侧前方大步跨步转身抓拍",
        "微转侧身停步自然手部微互动",
    ]
    rng.shuffle(cands)
    return cands


def _custom_action_fallback(
    body_zone: str,
    sub_style: str,
    shot_idx: int,
    env_has_seating: bool,
    *,
    effective_scale: str = "",
    seed_int: int = 0,
    slot_idx: int = 0,
    used_actions: Optional[set[str]] = None,
    orientation_cue: str = "",
    no_zipper: bool = False,
) -> str:
    """按实际 effective_scale × body_zone × sub_style 从多条具象生活动作池无放回抽样，彻底解除与固定格位 shot_idx 的错位绑定。"""
    sc = str(effective_scale or "").strip().upper()
    if not sc:
        if body_zone == "object":
            sc = {1: "OBJ_HERO", 2: "OBJ_HAND", 3: "OBJ_SIDE45", 4: "OBJ_MACRO"}.get(shot_idx, "OBJ_HERO")
        else:
            sc = {1: "FULL_BODY", 2: "CHEST_HALF", 3: "THREE_QUARTER", 4: "MACRO_DETAIL"}.get(shot_idx, "FULL_BODY")

    def _pick_from(cands: list[str]) -> str:
        filtered = [c for c in cands if c]
        if not env_has_seating:
            no_seat = [c for c in filtered if not any(k in c for k in ("落座", "轻坐", "坐姿", "长椅", "台阶坐", "膝旁"))]
            if no_seat:
                filtered = no_seat
        if no_zipper:
            filtered = [_sanitize_zip_and_seat_text(c, True, env_has_seating, env_has_seating) for c in filtered]
        if used_actions is not None:
            fresh = [c for c in filtered if c not in used_actions]
            if fresh:
                filtered = fresh
        if not filtered:
            return "自然松弛生活抓拍"
        rng = random.Random(int(seed_int or 0) * 419 + int(slot_idx or 0) * 823 + int(shot_idx or 1) * 97 + hash(sc) % 997)
        chosen = filtered[rng.randrange(len(filtered))]
        if used_actions is not None:
            used_actions.add(chosen)
        if (
            orientation_cue
            and body_zone != "object"
            and sc in ("FULL_BODY", "THREE_QUARTER", "SEATED_FULL", "CHEST_HALF")
            and orientation_cue[:4] not in chosen
            and not any(k in chosen for k in ("落座", "轻坐", "倚靠", "贴地", "微距"))
        ):
            chosen = f"{orientation_cue}，{chosen}"
        return chosen

    if body_zone == "object":
        obj_pools: dict[str, list[str]] = {
            "OBJ_HERO": [
                "商品端正摆放在干净实景台面或户外木桌中心，周边留白自然通透展现完整造型比例",
                "静物主视角微斜放置于真实生活台面，利用自然侧光勾勒立体轮廓与表面质感",
                "日常真实场景桌面或浅石台开箱主视角摆放，背景柔和自然显真实尺寸",
            ],
            "OBJ_HAND": [
                "成年人单手自然握持或拎提近景实测，指尖放松不遮挡商品核心外观与文字",
                "单手轻托展示真实握持比例与便携尺寸，另一侧自然虚化融入生活背景",
                "成人手持贴近实拍开关/背带/主体交互手感，手部比例真实自然",
            ],
            "OBJ_SIDE45": [
                "45°侧角放置或自然倚靠展示侧面厚度、接口、背带与立体廓形",
                "斜侧俯拍角度呈现主体轮廓层次、侧面结构与日常收纳状态",
                "微斜侧身陈列展示边缘走线、卡扣或侧部功能结构",
            ],
            "OBJ_MACRO": [
                "超近微距聚焦核心按键、表面肌理纹路、走线与五金工艺细节",
                "大光圈局部特写凸显表面材质颗粒感、接缝做工与细节质感",
                "贴近微距清晰呈现表面压纹、拉链齿纹或核心功能结构工艺",
            ],
        }
        return _pick_from(obj_pools.get(sc, obj_pools["OBJ_HERO"]))

    if body_zone == "bag":
        if sub_style == "casual_commute_bag":
            pools = {
                "FULL_BODY": [
                    "随性单肩轻挎包袋边走边自然摆臂，展现全身轻盈比例与日常通勤松弛感",
                    "侧身斜挎包袋在街角或室内步履轻快停步回望，包身自然垂落腰侧轮廓饱满",
                    "一手轻拎包柄随步伐轻晃前行，另一手自然放松，全身穿搭干净利落",
                    "微斜倚靠墙面或窗边轻松站立，单肩轻挂包袋展示自然垂坠感",
                ],
                "SEATED_FULL": [
                    "在实景台阶或木椅旁松弛落座歇脚，包袋自然置于膝旁或身侧展现立挺廓形",
                    "侧身轻坐休整，单手轻搭包面感受柔软皮质与日常容积",
                    "倚靠阶面微侧落座，包带自然垂放身侧松弛自在",
                ],
                "THREE_QUARTER": [
                    "七分身微转侧身，单手自然轻搭包带肩部或轻托包底展示实用尺寸",
                    "轻快前行中微侧回眸，包袋自然贴合腰胯呈现优雅线条与色彩质感",
                    "一手轻挽包柄置于身前侧方，自然松弛站姿凸显包身结构与五金光泽",
                    "停步单手轻拨包扣或整理肩带，七分身展现随性日常氛围",
                ],
                "CHEST_HALF": [
                    "半身转体近景，单手轻扶肩带顺滑位置并自然展露包面肌理与五金细节",
                    "胸腰半身抓拍，双手自然轻托或轻拉包口拉链展示柔软包型",
                    "微侧半身轻松停步，一手轻搭包身侧面展现细腻纹路与压印文字",
                ],
                "MACRO_DETAIL": [
                    "贴近局部特写：手指自然轻触包面皮质纹理、拉链五金与压纹走线（仅拍手部与包身）",
                    "大光圈局部微距聚焦肩带调节扣、缝线针脚与包身材质颗粒感（仅拍手部与包体）",
                    "近摄特写手指轻拉顺滑拉链与金属扣具细节（仅拍包身局部）",
                ],
            }
        else:
            pools = {
                "FULL_BODY": [
                    "自然步履前行抓拍，双肩/单肩舒适背负展示挺括容量与整体背负比例",
                    "侧身驻足整理行装姿态，展示包体立体侧面轮廓与贴合背负线条",
                    "微斜迈步向前抓拍，包身随自然动作稳固贴合不塌陷",
                ],
                "SEATED_FULL": [
                    "在实景台阶或休息区自然落座，包袋稳立身旁展示立挺廓形与实用隔层",
                    "靠坐休整时单手轻搭包侧，展示防泼水织物与侧袋结构",
                    "轻坐阶面自然放松，包具置于一侧突出真实容量比例",
                ],
                "THREE_QUARTER": [
                    "七分身微侧转身，单手轻扣胸前调节带或微调加宽肩带长度",
                    "半侧迈步抓拍，清晰展露包身织带、侧袋与挺括立体剪裁",
                    "单手轻提顶部提手侧身展示包体自重轻盈感与日常实用度",
                ],
                "CHEST_HALF": [
                    "半身近景单手自然轻扶减压肩带，清晰展现面料织纹与织带五金",
                    "胸腰半身侧转，手部微调肩带卡扣呈现细节质感",
                    "近景轻托包侧拉链袋展示利落收纳结构",
                ],
                "MACRO_DETAIL": [
                    "贴近局部微距：聚焦防泼水织纹、顺滑拉链五金、扣具与走线工艺（仅拍手部与包体）",
                    "大光圈微距呈现高密度织物纹理、压胶走线与加厚提手细节（仅拍包身局部）",
                    "指尖轻拨插扣与外挂织带近摄特写（仅拍包体局部）",
                ],
            }
        return _pick_from(pools.get(sc, pools["THREE_QUARTER"]))

    if body_zone == "lower_body":
        if sub_style == "yoga_activewear":
            pools = {
                "FULL_BODY": [
                    "全身轻盈自然漫步抓拍，单脚微前伸展步态舒展，凸显高腰拉长腿部线条与裤脚垂坠",
                    "侧身45°微倚窗边或立柱放松站立，一腿自然微屈展现高弹面料服帖包裹感",
                    "轻快迈步转身瞬间抓拍，裤管随步伐柔和摆动呈现修长流畅腿型比例",
                    "自然舒展抬臂轻撩碎发站姿，展示高腰贴合无卷边与利落全身轮廓",
                ],
                "SEATED_FULL": [
                    "在实景台阶或木凳轻坐微侧双腿斜伸，展示高弹裤身屈膝无紧绷与显腿长线条",
                    "轻松盘腿或斜坐舒展歇脚，凸显哑光面料柔软亲肤与自然垂感",
                    "倚靠阶面舒展落座，单手轻撑身侧展现自在松弛的日常运动氛围",
                ],
                "THREE_QUARTER": [
                    "七分身轻盈跨步抓拍，单手自然轻搭腰侧展示高腰收腹平顺线条与腿部延展度",
                    "微侧站姿双手轻插或轻抚大腿外侧，展现无尴尬线服帖剪裁与修长轮廓",
                    "转身慢步中回眸抓拍，裤身流畅包裹凸显自然哑光肤触肌理",
                    "微微屈膝做日常舒展迈步，直观展现高弹面料回弹无褶皱",
                ],
                "CHEST_HALF": [
                    "腰胯中近景轻侧转身，单手轻触高腰宽腰头展现服帖不卷边剪裁",
                    "半身松弛倚靠，自然展露腰部衔接与细腻哑光织物质感",
                    "一手轻抚腰侧走线自然站立，呈现干净利落的运动日常气质",
                ],
                "MACRO_DETAIL": [
                    "贴近局部微距：手指轻拉测试高弹哑光面料肌理与细腻四针六线走线（仅拍腰胯局部）",
                    "近景聚焦高腰拼接走线、裤脚微喇垂坠边缘与雾面亲肤织物细节（仅拍下装局部）",
                    "指尖轻抚平滑无痕腰头与弹力织纹微距特写（仅拍面料细节）",
                ],
            }
        else:
            pools = {
                "FULL_BODY": [
                    "双脚自然错落大步前行抓拍，完整显露裤腰至裤脚流畅垂坠与修长腿部比例",
                    "侧身45°轻松倚靠墙面或栏杆站立，单手插袋一脚微前点地展现利落松弛裤型",
                    "迎风迈步转身抓拍，裤管随步幅自然摆动凸显立体余量与垂顺质感",
                    "正面轻松驻足单手轻搭裤袋，另一臂自然垂放展现干净显瘦全身比例",
                ],
                "SEATED_FULL": [
                    "在实景台阶自然舒展落座，双腿微错呈现膝部活动余量与裤脚自然堆叠感",
                    "侧身靠坐阶面单手轻搭膝盖，松弛日常坐姿实测不勒腰不紧绷",
                    "轻松斜坐长阶一脚微前伸展，展示挺括垂坠裤管线条",
                ],
                "THREE_QUARTER": [
                    "七分身迈步瞬间前腿微曲，一手轻插裤袋展现立体膝部剪裁与自然褶皱",
                    "侧身45°停步转身，清晰呈现裤侧线条、口袋落位与合身余量",
                    "轻松前行中微侧回眸，单手轻理裤腰抽绳或腰头自然利落",
                    "倚靠廊柱或街角栏杆七分身抓拍，展现舒适垂坠裤管轮廓",
                ],
                "CHEST_HALF": [
                    "中近景侧身停步，单手轻插口袋展示腰头服帖度与上衣下装利落衔接",
                    "一手自然微触腰间抽绳或裤袋边缘，凸显细腻走线与实用袋深",
                    "放松站立微转腰身，呈现干净垂顺的腰胯版型过渡",
                ],
                "MACRO_DETAIL": [
                    "贴近局部特写：手指轻触裤腰抽绳、口袋走线与斜纹面料织纹（仅拍腰胯局部）",
                    "近摄微距聚焦拉链门襟、侧袋加固车线与织物垂坠质感（仅拍裤身局部）",
                    "指尖轻拎面料展示透气肌理与裤脚收口走线工艺（仅拍下装细节）",
                ],
            }
        return _pick_from(pools.get(sc, pools["THREE_QUARTER"]))

    if body_zone == "footwear":
        if sub_style in ("fashion_women_shoes", "trendy_men_shoes"):
            pools = {
                "FULL_BODY": [
                    "全身轻盈漫步抓拍，双脚错落迈步完整露鞋，优雅展现鞋型上脚气质与修长腿脚比例",
                    "侧身45°轻倚墙面或落地窗边站立，一脚自然微前点地清晰展示鞋头与鞋跟线条",
                    "轻快转身迈步瞬间抓拍，裙摆/裤脚利落齐踝完整凸显整双鞋履轮廓",
                    "驻足微侧站立重心轻落一侧，优雅呈现鞋面弧度与整体温柔日常穿搭氛围",
                ],
                "SEATED_FULL": [
                    "在实景台阶或木椅旁优雅斜坐，双脚自然轻错落地完整展露鞋面与跟型比例",
                    "侧身轻坐阶面微微伸展脚背，柔和自然光凸显细腻材质光泽与脚踝纤细感",
                    "松弛落座歇脚，双足自然贴地呈现舒适包脚度与精致鞋扣细节",
                ],
                "THREE_QUARTER": [
                    "七分身至脚部自然漫步抓拍（完整保留双脚入画），清晰展现小腿脚踝与鞋型呼应比例",
                    "微侧驻足轻迈一步，完整露出双脚鞋面弧度、扣饰与利落跟高",
                    "轻松跨步转身抓拍，展示鞋面柔润质感、贴脚包裹与轻便步态",
                ],
                "LOW_ANGLE_SHOE": [
                    "低机位贴地微仰抓拍双脚前后轻迈瞬间，清晰呈现鞋头圆润曲线、鞋扣与鞋跟轮廓",
                    "一脚自然踏实一脚微抬后跟，贴近展示柔韧弯折度、鞋面肌理与鞋底轮廓",
                    "低视角斜侧实拍双脚错落站立，立体突出鞋侧优雅弧线与脚踝修饰效果",
                ],
                "MACRO_DETAIL": [
                    "贴地近景微距聚焦单双鞋面细腻皮质/毛绒肌理、鞋扣五金与走线轮廓（不摄入人脸）",
                    "大光圈近摄清晰展现鞋头弧度、内里软垫质感与鞋跟做工细节（聚焦双脚鞋履）",
                    "微距特写鞋面光泽纹理、搭扣设计与防滑鞋底边缘（不摄入人脸）",
                ],
            }
        else:
            pools = {
                "FULL_BODY": [
                    "全身轻快大步前行抓拍，裤脚利落齐踝完全露鞋，展现整体运动比例与活力步态",
                    "侧身驻足一脚轻踏前侧，完整展现鞋侧流线轮廓与日常利落上脚效果",
                    "微斜转身跨步瞬间抓拍，后脚跟微抬清晰展现外底厚度与轻盈回弹感",
                    "松弛倚靠街角护栏自然站立，双脚错落稳踩地面展示显腿长上脚比例",
                ],
                "SEATED_FULL": [
                    "在实景台阶松弛落座，一脚轻屈一脚自然着地清晰展示鞋侧中底线条与鞋面层次",
                    "侧身轻坐歇脚，双脚自然舒展完整展露鞋头至后跟细节",
                    "台阶微侧坐姿，单手轻搭膝盖放松展示全鞋立体轮廓",
                ],
                "THREE_QUARTER": [
                    "大半身至双脚自然迈步抓拍（完整露鞋不裁脚），展现裤脚与鞋口清爽衔接",
                    "一脚轻踩低矮石阶或路沿，立体呈现鞋侧线条与包裹感",
                    "侧身轻快前行，清晰捕捉鞋面透气结构与后跟稳定支撑",
                ],
                "LOW_ANGLE_SHOE": [
                    "低机位贴地抓拍双脚前后迈步瞬间，完整露出一整双鞋头至后跟大底轮廓",
                    "贴地侧拍一脚稳踩一脚微抬后跟，清晰展现大底抓地齿纹与中底厚度",
                    "低视角斜前方特写双脚自然站立，立体凸显鞋面层次与鞋带细节",
                ],
                "MACRO_DETAIL": [
                    "贴地近景微距聚焦鞋面细腻材质、支撑走线与外底防滑纹路（不摄入人脸）",
                    "大光圈局部近摄展示鞋舌织标、车线做工与鞋底缓震结构（聚焦鞋履局部）",
                    "超近微距凸显鞋面纹理、透气孔洞与后跟包边细节（不摄入人脸）",
                ],
            }
        return _pick_from(pools.get(sc, pools["FULL_BODY"]))

    if body_zone == "upper_body":
        if sub_style == "hardshell_jacket":
            pools = {
                "FULL_BODY": [
                    "双手自然轻插裤袋大步向前抓拍，肩背舒展展现硬挺立体肩线与利落下摆比例",
                    "侧身45°微倚廊柱或街角墙面放松站立，单手轻插外兜展现流畅剪裁廓形",
                    "迎风迈步微侧转身抓拍，衣摆随动作自然舒展显挺括质感",
                    "停步自然站立双臂微松垂落，清晰展现正面立体剪裁与整体显高比例",
                ],
                "SEATED_FULL": [
                    "在实景台阶轻松落座，双肩放松展现肩袖活动余量与自在日常感",
                    "侧身靠坐阶面单手轻搭膝盖，展现门襟自然垂顺不鼓包",
                    "松弛坐姿歇脚，衣身挺括贴合呈现利落户外日常氛围",
                ],
                "THREE_QUARTER": [
                    "七分身斜侧迈步抓拍，单手轻理领缘或微触衣角展现肩袖动态轮廓",
                    "微侧停步一手自然插袋一手放松垂落，凸显立体剪裁与腰摆线条",
                    "转身慢行中自然回眸，肩线挺括袖型利落无多余褶皱",
                    "轻松靠倚栏杆七分身抓拍，直观呈现面料防风挺括度",
                ],
                "CHEST_HALF": [
                    "半身近景单手自然轻整立领或微触门襟拉链头，另一手放松垂落",
                    "胸腰半身侧转45°，自然抬手轻理袖口调节处凸显利落细节",
                    "近景松弛站立微侧肩部，清晰呈现领口弧度与前幅立体织物",
                ],
                "MACRO_DETAIL": [
                    "贴近局部特写：指尖轻触门襟压胶拉链或袖口调节袢（聚焦衣身局部与手部）",
                    "近摄微距聚焦三层硬壳织物纹理、压胶走线与立体口袋工艺（不摄入人脸）",
                    "大光圈局部细节展示拉链头五金、针脚密度与袖口收口质感（仅拍局部与手部）",
                ],
            }
        elif sub_style == "down_coat":
            pools = {
                "FULL_BODY": [
                    "双臂自然放松垂落迈步前行，单手轻插外兜展示蓬松轻盈廓形与显瘦比例",
                    "侧身45°倚靠街角墙面温暖站立，展现饱满充绒线条与利落衣长",
                    "轻快迈步微侧转身，衣身蓬松有型不显臃肿",
                    "轻松停步双手自然插袋，展现冬日日常松弛穿搭氛围",
                ],
                "SEATED_FULL": [
                    "在实景台阶或木椅温暖落座，单手轻搭膝上展现肩背舒适余量",
                    "侧身轻坐歇脚，充绒格纹饱满自然不压塌",
                    "松弛靠坐展现柔软保暖的日常上身状态",
                ],
                "THREE_QUARTER": [
                    "七分身斜侧行走抓拍，单手轻搭领缘展现饱满充绒立体感",
                    "停步微转侧身，一手轻插斜插袋呈现随性利落冬季日常态",
                    "转身自然轻抚袖侧，展现蓬松轻盈不笨重的版型线条",
                ],
                "CHEST_HALF": [
                    "半身近景单手轻整温暖立领或门襟，另一手轻按绒面展示回弹蓬松感",
                    "胸腰半身侧转，手部自然轻理袖口防风罗纹凸显贴心细节",
                    "松弛半身抓拍清晰呈现领口贴合度与面料细腻哑光肌理",
                ],
                "MACRO_DETAIL": [
                    "贴近局部微距：手指轻按羽绒压线格与门襟细节展现饱满蓬松回弹（仅拍局部与手部）",
                    "近摄特写聚焦细密防钻绒走线、哑光面料质感与拉链五金（不摄入人脸）",
                    "指尖轻触袖口防风收口与细腻压线工艺（仅拍衣身局部）",
                ],
            }
        elif sub_style in ("pullover_crewneck", "pullover_hoodie", "yoga_activewear"):
            pools = {
                "FULL_BODY": [
                    "双肩松弛下沉自然大步漫步抓拍，展现落肩垂坠版型与轻松日常比例",
                    "侧身45°轻倚墙面或木柱放松站立，一手轻插裤袋展现慵懒随性轮廓",
                    "轻快转身迈步瞬间抓拍，衣摆随步伐轻晃自然生动不僵硬",
                    "自然抬手轻拨碎发轻松驻足，展露肩颈利落线条与全身穿搭层次",
                ],
                "SEATED_FULL": [
                    "在实景台阶轻松落座微倾身体，单手轻撑身侧展现自在校园/周末松弛感",
                    "侧身靠坐阶面舒展双腿，针织/棉质面料自然堆叠呈现真实垂感",
                    "轻松落座歇脚，展现无拘束的日常舒适穿着状态",
                ],
                "THREE_QUARTER": [
                    "七分身舒展漫步，自然摆臂展现柔顺面料垂坠感与合身不松垮廓形",
                    "微侧停步单手轻搭裤袋边缘，展现利落衣长与干净肩袖比例",
                    "转身微倚窗边或栏杆，松弛姿态凸显柔和亲肤织物折痕",
                    "轻快迈步中随性抬手微理衣摆，抓拍感鲜活自然",
                ],
                "CHEST_HALF": [
                    "半身近景单手自然轻挽罗纹袖口或轻理领缘，另一手放松垂落",
                    "胸腰半身微侧站立，抬手轻触肩侧或耳畔发丝展现松弛上身质感",
                    "近景松弛转体清晰呈现领口罗纹弧度与前幅立体面料纹路",
                ],
                "MACRO_DETAIL": [
                    "贴近局部微距特写：指腹轻抚领口/袖口面料织纹与细腻双针走线（仅拍局部与手部）",
                    "大光圈近摄凸显棉感/针织纹理肌理、罗纹包边与面料垂坠光泽（不摄入人脸）",
                    "手指轻拎袖口展示亲肤面料厚度与工整车线细节（仅拍局部）",
                ],
            }
        else:
            pools = {
                "FULL_BODY": [
                    "正面微斜轻快漫步，单手轻插裤袋展现利落肩线与全身日常比例",
                    "侧身45°倚靠街角墙面或落地窗放松站立，双臂舒展显修身轮廓",
                    "迈步转身瞬间抓拍，衣身随步伐自然起伏生动不摆拍",
                    "停步轻松站立一手自然垂落一手轻搭腰侧，展现干净日常穿搭气场",
                ],
                "SEATED_FULL": [
                    "在实景台阶或木椅轻松落座，双肩放松展现舒适版型与日常松弛感",
                    "侧身微倚坐姿歇脚，展现衣身自然垂顺线条",
                    "松弛落座呈现真实生活休闲氛围",
                ],
                "THREE_QUARTER": [
                    "七分身斜侧自然迈步，轻快摆臂展现立体肩袖轮廓与活动余量",
                    "微侧倚靠廊柱或护栏驻足，一手轻理衣角呈现生活化自然动态",
                    "转身停步回眸抓拍，直观展现修身腰线与面料质感",
                    "一手轻插外兜轻松站立，七分身突出核心版型与利落层次",
                ],
                "CHEST_HALF": [
                    "半身近景单手轻整衣领或袖口，另一手自然垂落松弛生动",
                    "胸腰半身微侧转体，清晰呈现门襟走线、领口剪裁与面料肌理",
                    "抬手轻撩发丝或轻抚衣襟，松弛感十足像朋友近距离抓拍",
                ],
                "MACRO_DETAIL": [
                    "贴近局部特写：指尖轻触门襟、衣料纹理与袖口走线肌理（仅拍局部细节与手部）",
                    "大光圈微距聚焦扣具/拉链、车线针脚与织物肌理层次（不摄入人脸）",
                    "近摄特写袖口细节与面料细腻质感（仅拍局部）",
                ],
            }
        return _pick_from(pools.get(sc, pools["THREE_QUARTER"]))

    if body_zone == "headwear":
        pools = {
            "FULL_BODY": [
                "全身轻快漫步抓拍，双臂自然摆动不遮挡帽檐，展示整体头身比例与穿搭协调感",
                "侧身45°轻倚墙面松弛站立，清晰呈现帽型与全身私服的利落呼应",
                "迈步转身自然抓拍，帽檐线条干净凸显日常随性气场",
            ],
            "THREE_QUARTER": [
                "七分身自然步行抓拍，姿态舒展完整展现帽型修饰脸型效果",
                "侧身停步单手轻松插袋，露出清晰帽冠轮廓与舒适日常比例",
                "微倚廊柱松弛站立，展现自然随性的穿搭层次",
            ],
            "HEAD_CLOSEUP": [
                "头肩近景双臂自然垂落不遮挡面部，微侧展露立体帽冠与自然下颌线",
                "单手轻抬指尖轻扶帽檐前缘微调角度，眉眼清晰自然生动",
                "微侧转头展露帽檐弧度与帽身精致织纹，松弛感十足",
            ],
            "CHEST_HALF": [
                "半身近景单手轻扶帽檐微调，肩颈舒展呈现真实日常佩戴状态",
                "胸上微侧驻足，自然展现帽型修饰效果与发丝层次",
                "半身漫步回眸抓拍，帽身挺括贴合自然灵动",
            ],
            "MACRO_DETAIL": [
                "指尖轻捏帽檐车线或帽冠织纹近景微距（聚焦手部与帽体细节）",
                "大光圈微距聚焦帽身针织/面料肌理、走线与后部调节扣细节（不摄入人脸）",
                "近摄特写帽檐弧度与边缘包边做工（聚焦帽饰局部）",
            ],
        }
        return _pick_from(pools.get(sc, pools["HEAD_CLOSEUP"]))

    if body_zone == "handwear":
        pools = {
            "FULL_BODY": [
                "全身自然行走抓拍，双臂舒展微抬清晰露出手套版型与腕口利落衔接",
                "侧身驻足抬手轻理围领或衣襟，自然呈现手套上身整体搭配效果",
                "迈步轻松抓拍，双手自然显露展现贴合灵活度",
            ],
            "THREE_QUARTER": [
                "七分身自然抬手轻触随身栏杆或整理袖口，利落露出手套全貌",
                "微侧站立双手自然舒展于身前，展现掌面剪裁与五指贴合度",
                "行进中自然微屈五指展示柔软灵活佩戴状态",
            ],
            "HAND_DETAIL": [
                "双手自然抬起近景展露掌面防滑纹、五指剪裁及腕口收口细节",
                "近景实测轻松握持随身日常物件，展示防滑抓握力与指关节贴合度",
                "单手轻整另一侧手套腕口调节处，袖口利落露出手套立体轮廓",
            ],
            "MACRO_DETAIL": [
                "近景微距聚焦手套指腹细节、掌心防滑纹与压线工艺（仅拍手部局部）",
                "大光圈特写呈现面料肌理、指缝立体拼接与保暖内里边缘（不摄入人脸）",
                "指尖微曲近摄展示防滑触感与细腻缝线做工（仅拍手部局部）",
            ],
        }
        return _pick_from(pools.get(sc, pools["HAND_DETAIL"]))

    return _pick_from([
        "自然松弛漫步抓拍，姿态舒展生动",
        "微侧停步轻松站立，自然展现日常穿搭比例",
        "侧身轻快转身抓拍，生活氛围鲜活自然",
    ])


_HEAD_ACCESSORY_TAGS = frozenset({"cap_or_hat", "sunglasses_perched"})
_EYE_ACCESSORY_TAGS = frozenset({"sunglasses_worn", "clear_glasses", "sunglasses_perched"})
_FACE_OCCLUDING_TAGS = frozenset({"face_mask", "sunglasses_worn"})
_BAG_ACCESSORY_TAGS = frozenset({"backpack_strap", "canvas_tote", "crossbody_or_waist_bag", "sport_duffel"})
_WEARABLE_OUTFIT_TAGS = _HEAD_ACCESSORY_TAGS | _EYE_ACCESSORY_TAGS | _FACE_OCCLUDING_TAGS | _BAG_ACCESSORY_TAGS
_TRANSIENT_SHOT_TAGS = frozenset({"coffee_cup", "water_bottle_or_gear", "rail_or_rock_touch"})

_ACCESSORY_COMPACT_MAP: dict[str, str] = {
    "cap_or_hat": "戴素色棒球帽",
    "sunglasses_perched": "墨镜挂领口或架发顶",
    "sunglasses_worn": "戴极简无标太阳镜",
    "clear_glasses": "戴细框平光镜",
    "face_mask": "戴素色日常口罩",
    "backpack_strap": "外肩单搭素色背包带",
    "canvas_tote": "单肩拎素色帆布包",
    "crossbody_or_waist_bag": "腰侧斜挎极简运动小包",
    "sport_duffel": "手提素色运动健身包",
    "coffee_cup": "拎无标外带热饮杯",
    "water_bottle_or_gear": "随手拿无标运动水壶",
    "rail_or_rock_touch": "手轻扶实景护栏或岩石",
}

_ACCESSORY_LIVE_MAP: dict[str, str] = {
    "cap_or_hat": "头戴同款极简无标素色棒球帽（帽檐微抬清晰露出眉眼）",
    "sunglasses_perched": "无标墨镜自然轻挂领口或架于发顶（不遮挡眉眼）",
    "sunglasses_worn": "面部自然佩戴同款极简无标深色太阳镜",
    "clear_glasses": "面部自然佩戴同款细框日常平光眼镜",
    "face_mask": "面部统一佩戴同款干净素色日常口罩（露清晰眉眼发际线）",
    "backpack_strap": "外侧单肩轻搭同款极简素色双肩包肩带（压住外肩线，严禁斜跨遮挡胸标与主拉链）",
    "canvas_tote": "单肩或手拎同款素色帆布托特包（垂于身侧，不遮挡衣物前幅）",
    "crossbody_or_waist_bag": "腰侧自然背挎同款极简无标运动小包（置于腰胯侧，不斜压胸前核心区）",
    "sport_duffel": "单手自然拎提同款素色轻量运动健身包",
    "coffee_cup": "一手自然拎握无品牌极简外带热饮纸杯",
    "water_bottle_or_gear": "随手轻拿无标运动水壶或挂脖轻耳机",
    "rail_or_rock_touch": "手肘或掌心自然轻扶实景护栏或岩石边缘",
}


def _collect_pose_raw_prop_tags(pose: Optional[dict[str, Any]]) -> list[str]:
    if not isinstance(pose, dict):
        return []
    out: list[str] = []
    acc = pose.get("accessory_tags")
    if isinstance(acc, list):
        for x in acc:
            k = str(x or "").strip().lower()
            if k and k != "none" and k not in out:
                out.append(k)
    pt = str(pose.get("prop_tag") or "").strip().lower()
    if pt and pt != "none" and pt not in out:
        out.append(pt)
    return out


def _filter_compatible_acc_tag(
    tag: str,
    *,
    body_zone: str,
    sku_name: str = "",
    allow_face_occluding_props: bool = False,
) -> str:
    """按主推商品部位与锁脸安全分级过滤单个配饰标签，不兼容返回空串。"""
    t = str(tag or "").strip().lower()
    if not t or t == "none":
        return ""
    sku_txt = str(sku_name or "")
    if body_zone == "headwear" and t in _HEAD_ACCESSORY_TAGS:
        return ""
    if any(k in sku_txt for k in ("眼镜", "墨镜", "太阳镜", "护目镜")) and t in _EYE_ACCESSORY_TAGS:
        return ""
    if body_zone == "handwear" and t in ("sport_duffel", "coffee_cup", "water_bottle_or_gear", "rail_or_rock_touch"):
        return ""
    if not allow_face_occluding_props:
        if t == "sunglasses_worn":
            return "sunglasses_perched" if body_zone != "headwear" else ""
        if t == "face_mask":
            return ""
    return t


def _resolve_post_locked_accessories(
    pose_metas: list[Optional[dict[str, Any]]],
    *,
    body_zone: str,
    prod_mode: str,
    sku_name: str = "",
    mode: str = "single",
    allow_uniform_backpack: bool = False,
    allow_face_occluding_props: bool = False,
) -> dict[str, Any]:
    """
    整帖（4 镜）穿戴型配饰防闪现锁（帽子/墨镜/眼镜/口罩/各类包袋）：
    - 以 Shot 1 首镜动作作为全帖默认穿搭基线（首镜未戴帽子或包时，Shot 2..4 严禁突然闪现）；
    - 当 allow_face_occluding_props=True 时，即使首镜未标也可从后续人像镜提升统一佩戴同款素色口罩/墨镜；
    - 四宫格且默认关闭背包时保持历史严格模式。
    """
    if prod_mode != "wearable":
        return {"tags": [], "has_bag": False, "has_face_occluding": False, "compact_clause": "", "live_clause": ""}
    is_grid = str(mode or "").strip().lower() == "grid"
    if is_grid and not allow_uniform_backpack and not allow_face_occluding_props:
        return {"tags": [], "has_bag": False, "has_face_occluding": False, "compact_clause": "", "live_clause": ""}

    locked: list[str] = []

    def _push_wearable(raw_tag: str) -> None:
        mapped = _filter_compatible_acc_tag(
            raw_tag,
            body_zone=body_zone,
            sku_name=sku_name,
            allow_face_occluding_props=allow_face_occluding_props,
        )
        if not mapped or mapped not in _WEARABLE_OUTFIT_TAGS:
            return
        if is_grid and not allow_uniform_backpack and mapped in _BAG_ACCESSORY_TAGS:
            return
        # 头眼互斥简化：同一镜头不叠加两个眼饰或两个包袋
        if mapped in _EYE_ACCESSORY_TAGS and any(x in _EYE_ACCESSORY_TAGS for x in locked):
            return
        if mapped in _BAG_ACCESSORY_TAGS and any(x in _BAG_ACCESSORY_TAGS for x in locked):
            return
        if mapped not in locked and len(locked) < 3:
            locked.append(mapped)

    first_pose = pose_metas[0] if pose_metas else None
    for t in _collect_pose_raw_prop_tags(first_pose):
        _push_wearable(t)

    if allow_face_occluding_props and not any(x in _FACE_OCCLUDING_TAGS for x in locked):
        for p in pose_metas[1:]:
            for t in _collect_pose_raw_prop_tags(p):
                if t in _FACE_OCCLUDING_TAGS:
                    _push_wearable(t)

    if allow_uniform_backpack and not any(x in _BAG_ACCESSORY_TAGS for x in locked):
        _push_wearable("backpack_strap")

    compact_parts = [_ACCESSORY_COMPACT_MAP[t] for t in locked if _ACCESSORY_COMPACT_MAP.get(t)]
    live_parts = [_ACCESSORY_LIVE_MAP[t] for t in locked if _ACCESSORY_LIVE_MAP.get(t)]
    return {
        "tags": locked,
        "has_bag": bool(set(locked) & _BAG_ACCESSORY_TAGS),
        "has_face_occluding": bool(set(locked) & _FACE_OCCLUDING_TAGS),
        "compact_clause": "、".join(compact_parts[:2]),
        "live_clause": "，".join(live_parts[:2]),
    }


def _select_compatible_shot_prop(
    matched_pose: Optional[dict[str, Any]],
    shot_env: Optional[dict[str, Any]],
    body_zone: str,
    prod_mode: str,
    effective_scale: str,
    mode: str = "single",
    allow_uniform_backpack: bool = False,
    *,
    post_locked_accessories: Optional[dict[str, Any]] = None,
    allow_face_occluding_props: bool = False,
    sku_name: str = "",
) -> tuple[str, str]:
    """道具兼容门禁：结合整帖穿搭配饰锁定、场景空间与部位防抢镜规则，返回主道具 tag 与纯中文描述。"""
    if prod_mode != "wearable":
        return "none", ""
    if effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "LOW_ANGLE_SHOE"):
        return "none", ""

    is_grid = str(mode or "").strip().lower() == "grid"
    is_closeup_half = effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP")
    st = _infer_env_space_type(shot_env)

    # 1) 整帖穿戴型配饰锁定（跨 4 镜统一佩戴，防止第 2/3 镜突然冒出帽子/背包）
    selected_tags: list[str] = []
    live_descs: list[str] = []

    if post_locked_accessories is not None:
        for t in (post_locked_accessories.get("tags") or []):
            if is_closeup_half:
                if effective_scale == "HEAD_CLOSEUP" and t in _BAG_ACCESSORY_TAGS and t != "backpack_strap":
                    continue
                if body_zone == "upper_body" and effective_scale == "CHEST_HALF" and t in _BAG_ACCESSORY_TAGS and t != "backpack_strap":
                    continue
            selected_tags.append(t)
            desc_t = _ACCESSORY_LIVE_MAP.get(t, "")
            if desc_t and desc_t not in live_descs:
                live_descs.append(desc_t)

    # 2) 单镜瞬时互动小道具（仅全身/七分/坐姿可用，手部袜套手套禁用占手道具）
    pose_tags = _collect_pose_raw_prop_tags(matched_pose)
    if (not is_closeup_half) and matched_pose and body_zone not in ("handwear",):
        for raw_t in pose_tags:
            t = _filter_compatible_acc_tag(
                raw_t,
                body_zone=body_zone,
                sku_name=sku_name,
                allow_face_occluding_props=allow_face_occluding_props,
            )
            if not t:
                continue
            if t in _WEARABLE_OUTFIT_TAGS:
                # 若调用方未传入整帖锁定上下文（如直接单测本函数），按单镜逻辑兜底
                if post_locked_accessories is None:
                    if is_grid and not allow_uniform_backpack and t in _BAG_ACCESSORY_TAGS:
                        continue
                    if t not in selected_tags:
                        selected_tags.append(t)
                        raw_desc = str(matched_pose.get("prop_generic_desc") or "").strip()
                        live_descs.append(raw_desc or _ACCESSORY_LIVE_MAP.get(t, ""))
                continue
            if t == "coffee_cup":
                if st in ("outdoor_street", "park_trail", "indoor_window") and t not in selected_tags:
                    selected_tags.append(t)
                    live_descs.append(_ACCESSORY_LIVE_MAP[t])
            elif t == "water_bottle_or_gear":
                if st in ("outdoor_street", "park_trail", "mountain_trail", "indoor_window") and t not in selected_tags:
                    selected_tags.append(t)
                    live_descs.append(_ACCESSORY_LIVE_MAP[t])
            elif t == "rail_or_rock_touch":
                if t not in selected_tags:
                    selected_tags.append(t)
                    live_descs.append(str(matched_pose.get("prop_generic_desc") or "").strip() or _ACCESSORY_LIVE_MAP[t])

    if not selected_tags:
        return "none", ""
    return selected_tags[0], "；".join(d for d in live_descs[:2] if d)


def _resolve_shot_acc_bundle(
    matched_pose: Optional[dict[str, Any]],
    shot_env: Optional[dict[str, Any]],
    body_zone: str,
    prod_mode: str,
    effective_scale: str,
    *,
    mode: str = "single",
    allow_uniform_backpack: bool = False,
    post_locked_accessories: Optional[dict[str, Any]] = None,
    allow_face_occluding_props: bool = False,
    sku_name: str = "",
) -> dict[str, Any]:
    """统一求解单镜的 prop_tag、prop_generic_desc、accessory_tags 与精简 prompt 短语。"""
    if prod_mode != "wearable" or effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "LOW_ANGLE_SHOE"):
        return {"prop_tag": "none", "prop_generic_desc": "", "accessory_tags": [], "compact_clause": ""}

    is_closeup_half = effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP")
    st = _infer_env_space_type(shot_env)
    tags_out: list[str] = []
    descs_out: list[str] = []

    locked_tags = list((post_locked_accessories or {}).get("tags") or [])
    for t in locked_tags:
        if is_closeup_half:
            if effective_scale == "HEAD_CLOSEUP" and t in _BAG_ACCESSORY_TAGS and t != "backpack_strap":
                continue
            if body_zone == "upper_body" and effective_scale == "CHEST_HALF" and t in _BAG_ACCESSORY_TAGS and t != "backpack_strap":
                continue
        if t not in tags_out:
            tags_out.append(t)
            if _ACCESSORY_LIVE_MAP.get(t):
                descs_out.append(_ACCESSORY_LIVE_MAP[t])

    if (not is_closeup_half) and matched_pose and body_zone not in ("handwear",):
        for raw_t in _collect_pose_raw_prop_tags(matched_pose):
            t = _filter_compatible_acc_tag(
                raw_t,
                body_zone=body_zone,
                sku_name=sku_name,
                allow_face_occluding_props=allow_face_occluding_props,
            )
            if not t or t in _WEARABLE_OUTFIT_TAGS:
                continue
            if t == "coffee_cup" and st in ("outdoor_street", "park_trail", "indoor_window"):
                if t not in tags_out:
                    tags_out.append(t)
                    descs_out.append(_ACCESSORY_LIVE_MAP[t])
            elif t == "water_bottle_or_gear" and st in ("outdoor_street", "park_trail", "mountain_trail", "indoor_window"):
                if t not in tags_out:
                    tags_out.append(t)
                    descs_out.append(_ACCESSORY_LIVE_MAP[t])
            elif t == "rail_or_rock_touch":
                if t not in tags_out:
                    tags_out.append(t)
                    descs_out.append(str(matched_pose.get("prop_generic_desc") or "").strip() or _ACCESSORY_LIVE_MAP[t])

    if not tags_out and post_locked_accessories is None:
        pt, pd = _select_compatible_shot_prop(
            matched_pose,
            shot_env,
            body_zone,
            prod_mode,
            effective_scale,
            mode=mode,
            allow_uniform_backpack=allow_uniform_backpack,
            allow_face_occluding_props=allow_face_occluding_props,
            sku_name=sku_name,
        )
        if pt and pt != "none":
            tags_out.append(pt)
            if pd:
                descs_out.append(pd)

    primary_tag = tags_out[0] if tags_out else "none"
    compact_parts = [_ACCESSORY_COMPACT_MAP[t] for t in tags_out if _ACCESSORY_COMPACT_MAP.get(t)]
    return {
        "prop_tag": primary_tag,
        "prop_generic_desc": "；".join(d for d in descs_out[:2] if d),
        "accessory_tags": tags_out[:3],
        "compact_clause": "、".join(compact_parts[:2]),
    }


def _build_shot_gaze_and_action(
    shot_idx: int,
    body_zone: str,
    prod_mode: str,
    effective_scale: str,
    include_persona_ref: bool,
    adapted_sh: dict[str, Any],
    matched_pose: Optional[dict[str, Any]],
    garment_profile: Optional[dict[str, Any]],
    shot_env: Optional[dict[str, Any]],
    attach_env: bool,
    env_pic_ref: str,
    attach_pose: bool = False,
    pose_pic_ref: str = "",
    seed_int: int = 0,
    slot_idx: int = 0,
    assigned_gaze_slot: str = "",
    used_gazes: Optional[set[str]] = None,
    used_actions: Optional[set[str]] = None,
    orientation_cue: str = "",
) -> tuple[str, str, str, str, str, str]:
    """
    v4.2.0 真实种草神态×动作×道具驱动引擎（按实际 effective_scale 解绑、四格情绪视线互斥、杜绝呆滞撞脸与动作重复）：
      返回 (head_and_gaze, action_and_hands, adapted_desc, seat_guard_clause, shot_label_out, view_ref_out)
    """
    profile = garment_profile or {}
    sub_style = str(profile.get("sub_category_style") or "")
    no_zipper = (not bool(profile.get("has_zipper", True))) and body_zone == "upper_body" and prod_mode == "wearable"
    env_has_seating = bool(shot_env.get("has_seating")) if (attach_env and shot_env is not None) else True
    env_has_bench = bool(shot_env.get("has_bench")) if (attach_env and shot_env is not None) else True

    pose_family = _resolve_pose_family(matched_pose or {})
    gaze_mode = str((matched_pose or {}).get("gaze_mode") or "").strip().lower()
    pose_head_dir = str((matched_pose or {}).get("head_direction") or "").strip()
    pose_act_txt = str((matched_pose or {}).get("action_prompt_cn") or "").strip()
    has_back_pose = bool((matched_pose or {}).get("has_back_pose"))
    raw_exp_cue = str((matched_pose or {}).get("expression_cue") or "").strip()
    clean_exp_cue = _strip_persona_pose_and_smile_pollution(raw_exp_cue, keep_natural_expression=True)
    if used_gazes is not None and clean_exp_cue and clean_exp_cue in used_gazes:
        clean_exp_cue = ""

    is_dynamic_or_detail = (
        pose_family in ("step_climb", "touch_garment")
        or any(k in f"{pose_act_txt} {pose_head_dir}" for k in ("攀", "爬", "登", "阶", "跨步", "立领", "拉链", "领口", "袖口", "整理", "低头", "垂眸"))
    )

    if prod_mode == "object":
        head_and_gaze = "局部近景微距聚焦产品本身与交互手部" if effective_scale == "OBJ_MACRO" else "器物主体实拍（生活场景自然入画）"
    elif not include_persona_ref:
        head_and_gaze = "局部质感特写（画面裁切聚焦主体纹理、五金与手部互动，头部自然居于画幅外）"
    elif has_back_pose or gaze_mode == "side_or_back":
        head_and_gaze = clean_exp_cue or "背侧顺应动作微侧转头望向景外风光，神态自然不刻意看镜头"
    elif assigned_gaze_slot:
        # 优先采用本帖四格无放回分配的鲜活神态与视线槽，确保跨四格表情弧度与视线落点明显区分
        if clean_exp_cue and len(clean_exp_cue) >= 10 and attach_pose and matched_pose is not None:
            head_and_gaze = clean_exp_cue
        else:
            head_and_gaze = assigned_gaze_slot
    elif is_dynamic_or_detail or gaze_mode == "focus_detail":
        if clean_exp_cue:
            head_and_gaze = clean_exp_cue
        elif pose_family == "step_climb" or any(k in pose_act_txt for k in ("攀", "爬", "登", "阶", "跨步", "迈步", "行走")):
            head_and_gaze = "视线自然落向前方路面或脚下，动态抓拍自然从容"
        elif any(k in pose_act_txt for k in ("领", "拉链", "袖口", "整理", "轻触", "帽", "包", "肩带")):
            head_and_gaze = "微垂眼眸自然看向手中单品细节，神情松弛像朋友随手抓拍"
        else:
            head_and_gaze = "视线自然下移或侧看，朋友抓拍松弛感"
    elif shot_idx == 1:
        if gaze_mode == "natural_glance":
            head_and_gaze = clean_exp_cue or "像朋友随手抓拍般看镜头一眼，淡淡微笑松弛自然"
        else:
            head_and_gaze = clean_exp_cue or "眉眼舒展微偏头望向侧前方，随性抓拍自然生动"
    elif shot_idx == 2:
        if body_zone == "footwear":
            head_and_gaze = "顺迈步低看路面或侧望景物，神态放松自然"
        elif body_zone == "lower_body":
            head_and_gaze = "微侧垂眸或平视前方迈步，朋友抓拍自然状态"
        elif attach_pose and matched_pose is not None:
            head_and_gaze = clean_exp_cue or "头颈与视线顺应真实动势自然望向景外或微瞥，神情松弛"
        else:
            head_and_gaze = clean_exp_cue or "侧转微偏望向身侧景物或淡淡回眸，不僵硬盯镜头"
    elif shot_idx == 3:
        head_and_gaze = clean_exp_cue or "行进或倚靠中随性转头微笑/轻瞥景外，生活气息自然松弛"
    else:
        head_and_gaze = clean_exp_cue or "微侧松弛抓拍，神态柔和真实"

    if used_gazes is not None and head_and_gaze and prod_mode == "wearable" and include_persona_ref:
        used_gazes.add(head_and_gaze)

    # 2. 结构感知自适应分镜描述与动作/手部规范
    shot_label_out = str(adapted_sh.get("shot_label") or "")
    view_ref_out = str(adapted_sh.get("view_ref") or "")
    desc = _sanitize_zip_and_seat_text(str(adapted_sh.get("desc") or ""), no_zipper, env_has_seating, env_has_bench)

    base_scale_upper = str(adapted_sh.get("shot_scale") or "").strip().upper()
    if prod_mode == "wearable" and effective_scale != base_scale_upper:
        _fallback_label_map = {
            "FULL_BODY": "全身实景穿搭封面" if shot_idx == 1 else "全身实景穿搭抓拍",
            "SEATED_FULL": "实景坐姿全身抓拍",
            "THREE_QUARTER": "七分身三分构图抓拍",
            "CHEST_HALF": "胸上近景半身特写",
            "HEAD_CLOSEUP": "头肩近景特写",
            "LOW_ANGLE_SHOE": "低机位双脚上脚特写",
            "HAND_DETAIL": "手部实测近景特写",
            "MACRO_DETAIL": "局部质感近摄微距",
        }
        _fallback_desc_map = {
            "FULL_BODY": "全身自然站走抓拍（从头顶至鞋履完整入画），26mm f/4.0 三分构图展现整体比例与环境纵深",
            "SEATED_FULL": "实景台阶或石面坐姿全身抓拍，1.2x 焦段自然展现屈膝活动余量与下摆比例",
            "THREE_QUARTER": "七分身至膝上中景三分构图抓拍（不强求露鞋），1.5x 焦段聚焦核心穿着层次",
            "CHEST_HALF": "腰胸以上半身 50mm f/2.2 适度光学虚化近景（不强求露鞋），凸显领口、肩线与核心细节",
            "HEAD_CLOSEUP": "头肩三分近景 50mm f/2.0 柔和虚化特写（不拍鞋），清晰呈现帽型/领缘与自然神态",
            "LOW_ANGLE_SHOE": "0.7x 低机位贴地微仰双脚实测特写，完整呈现鞋头至后跟大底轮廓（构图聚焦足部）",
            "HAND_DETAIL": "2.5x 手部实测近景斜构图，聚焦手部交互与穿戴细节（构图聚焦局部）",
            "MACRO_DETAIL": "3x 局部工艺与面料微距特写，背景虚化（聚焦局部材质与缝线细节）",
        }
        if effective_scale in _fallback_label_map:
            shot_label_out = _fallback_label_map[effective_scale]
        if effective_scale in _fallback_desc_map:
            desc = _fallback_desc_map[effective_scale]

    # 仅当原本为无头微距槽位但挂载真人近景线稿升级为带人镜头时，替换“无头微距”文案，绝不对随机洗牌后的全身/七分身第4格强行覆写腰胯近景
    if (
        prod_mode == "wearable"
        and base_scale_upper in HEADLESS_SHOT_SCALES
        and include_persona_ref
        and effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP")
    ):
        if attach_pose and matched_pose is not None:
            if body_zone == "lower_body":
                shot_label_out = "腰胯裤型与抽绳近景"
                view_ref_out = "裤腰抽绳与腿部版型中近景"
                desc = "中近景构图抓拍，躯干与下肢姿态严格对齐参考线稿，聚焦腰头抽绳、裤袋走线与裤管垂坠轮廓"
            else:
                shot_label_out = "半身实拍与面料细节近景"
                view_ref_out = "上半区立体版型与面料细节"
                desc = "中近景至半身构图抓拍，人物朝向与手部姿态严格对齐参考线稿，清晰展现成衣版型轮廓与面料纹理"
        elif body_zone == "lower_body":
            shot_label_out = "腰胯裤型与抽绳近景"
            view_ref_out = "裤腰抽绳与腿部版型中近景"
            desc = "中近景三分抓拍，聚焦腰头抽绳、裤袋走线与自然站姿下裤管垂坠轮廓"
        else:
            shot_label_out = "侧身袖口/门襟互动半身"
            view_ref_out = "上半区前斜侧及细节框"
            desc = "前斜侧半身互动抓拍，自然轻触或微调袖口/门襟并展现成衣立体轮廓与面料纹理"

    if no_zipper:
        if effective_scale == "CHEST_HALF" and not (attach_pose and matched_pose is not None):
            shot_label_out = "胸上近景（罗纹领缘与肩袖剪裁）"
            if profile.get("profile_type") == "pullover_hoodie":
                desc = "胸上近景，轻触罗纹袖口或连帽抽绳与肩袖剪裁（无门襟拉链，严禁捏拉链或拉防风立领）"
            else:
                desc = "胸上近景，轻挽罗纹袖口或圆领领缘展示领口弧度（套头无拉链，严禁拉立领或捏拉链）"
        elif effective_scale in ("MACRO_DETAIL", "HAND_DETAIL") and not include_persona_ref:
            shot_label_out = "罗纹领口/袖口走线微距"
            view_ref_out = "下半区局部织物与印花微距框"
            desc = "局部微距特写：圆领罗纹包边、袖口走线与面料纹理（本款无拉链无立领，严禁虚构拉链五金）"

    seat_guard_clause = ""
    if prod_mode == "wearable" and effective_scale in ("FULL_BODY", "SEATED_FULL"):
        if attach_env and shot_env is not None:
            if not env_has_seating:
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, False, False)
                if body_zone == "upper_body" and shot_idx == 3:
                    if no_zipper:
                        desc = "七分至全身自然站立或缓步抓拍，展现落肩垂坠版型与下摆罗纹"
                    else:
                        desc = "实景自然站立或迈步抓拍，展现肩背余量、下摆版型与活动层次"
                seat_guard_clause = "实景无座椅，严格站立或缓步，严禁添画木条长椅或石凳"
            elif not env_has_bench and effective_scale == "SEATED_FULL":
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, True, False)
                pic_txt = env_pic_ref or "实景空镜"
                seat_guard_clause = f"仅依托{pic_txt}石阶坐姿，严禁凭空添画公园木条长椅"

    # 3. action_and_hands 摘要（挂载动作线稿时以线稿骨骼为唯一姿态真值；跨景别借用微距/器物时防描述冲突）
    pose_raw_scale = str((matched_pose or {}).get("shot_scale") or "").strip().upper()
    cross_scale_headless = (
        prod_mode == "wearable"
        and effective_scale in ("MACRO_DETAIL", "HAND_DETAIL")
        and pose_raw_scale not in HEADLESS_SHOT_SCALES
    )
    cross_scale_half_from_full = (
        prod_mode == "wearable"
        and effective_scale in ("CHEST_HALF", "THREE_QUARTER")
        and pose_raw_scale in ("FULL_BODY", "SEATED_FULL")
        and pose_raw_scale != effective_scale
    )
    cross_scale_object = (
        prod_mode == "object"
        and bool(pose_raw_scale)
        and pose_raw_scale != effective_scale
    )
    hand_raw = str((matched_pose or {}).get("hand_gesture") or "").strip()
    act_raw = str((matched_pose or {}).get("action_prompt_cn") or "").strip()
    act_clean = _sanitize_zip_and_seat_text(act_raw, no_zipper, env_has_seating, env_has_bench)
    hand_clean = _sanitize_zip_and_seat_text(hand_raw, no_zipper, env_has_seating, env_has_bench)
    if no_zipper and effective_scale == "CHEST_HALF" and not (attach_pose and matched_pose is not None):
        action_and_hands = _custom_action_fallback(
            body_zone,
            sub_style,
            shot_idx,
            env_has_seating,
            effective_scale=effective_scale,
            seed_int=seed_int,
            slot_idx=slot_idx,
            used_actions=used_actions,
            orientation_cue=orientation_cue,
            no_zipper=True,
        )
    elif no_zipper and effective_scale in ("MACRO_DETAIL", "HAND_DETAIL") and not include_persona_ref:
        action_and_hands = "无拉链微距特写：展现罗纹领口/袖口走线与织物肌理（严禁拉链/立领）"
    elif cross_scale_headless and attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        action_and_hands = f"局部特写（轻度参考 {p_ref} 局部比例与动态，画面聚焦细节与手部）"
    elif cross_scale_half_from_full and attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        scale_focus = "胸腰半身构图" if effective_scale == "CHEST_HALF" else "七分身至膝上构图"
        action_and_hands = f"{scale_focus}（上半身动作大意参考 {p_ref}，随真实体态自然舒展，不拍下肢）" + (
            f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else ""
        )
    elif cross_scale_object and attach_pose:
        if effective_scale == "OBJ_MACRO":
            action_and_hands = "核心按键/接口/材质纹理 75%+ 超近微距特写"
        elif effective_scale == "OBJ_HAND":
            action_and_hands = "单手自然握持或开关点亮实测近景，手指不遮标"
        else:
            action_and_hands = f"{desc}（不抄袭占位框）"
    elif act_clean and attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        action_and_hands = f"肢体与手部轻参考 {p_ref} 动势：{act_clean}" + (
            f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else ""
        )
        if body_zone == "upper_body" and shot_idx in (1, 2, 3):
            scale_cn_map = {
                "FULL_BODY": "全身远景抓拍（头顶留白自然、完整露出日常下装与鞋履），动作顺应线稿大意并自由松弛",
                "THREE_QUARTER": "七分身至膝上中景抓拍，躯干倾角与手臂自然参考线稿动态",
                "CHEST_HALF": "腰胸以上半身 50mm f/2.2 适度虚化近景，凸显领口、门襟与材质，动作轻参考线稿",
                "SEATED_FULL": "错位机位实景坐姿动态全身抓拍，展现肩背余量与松弛日常感",
            }
            if effective_scale in scale_cn_map:
                desc = scale_cn_map[effective_scale]
    elif act_clean:
        action_and_hands = f"{act_clean}" + (f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else "")
    elif attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        if effective_scale in ("MACRO_DETAIL", "OBJ_MACRO"):
            action_and_hands = f"纯局部超近微距（聚焦细节纹理，不摄入人脸）"
        elif prod_mode == "object":
            action_and_hands = f"空间透视与握持比例自然参考 {p_ref} 几何构图，不抄袭占位框外形"
        else:
            action_and_hands = f"肢体动势与站位重心自然参考 {p_ref}（禁止僵硬木偶感）"
            if body_zone == "upper_body" and shot_idx == 2:
                desc = "腰胸以上半身 50mm f/2.2 近景，自然松弛抓拍，凸显领口与面料纹理"
    else:
        action_and_hands = _custom_action_fallback(
            body_zone,
            sub_style,
            shot_idx,
            env_has_seating,
            effective_scale=effective_scale,
            seed_int=seed_int,
            slot_idx=slot_idx,
            used_actions=used_actions,
            orientation_cue=orientation_cue,
            no_zipper=no_zipper,
        )

    return head_and_gaze, action_and_hands, desc, seat_guard_clause, shot_label_out, view_ref_out


def _strip_english_and_tags_for_pure_cn(text: str) -> str:
    """将提示词文本清洗为不含英文字母、标签或十六进制色码的纯中文自然语言。"""
    s = str(text or "").strip()
    if not s:
        return ""
    s = re.sub(r"<Picture\s*\d+>", "参考图", s, flags=re.IGNORECASE)
    s = re.sub(r"#([0-9A-Fa-f]{6}|[0-9A-Fa-f]{3})\b", "", s)
    s = re.sub(r"\bGORE-TEX\b", "三层防风防水透气薄膜", s, flags=re.IGNORECASE)
    s = re.sub(r"\biPhone\b", "智能手机", s, flags=re.IGNORECASE)
    s = re.sub(r"\biOS\b", "手机原生", s, flags=re.IGNORECASE)
    s = re.sub(r"\bCMOS\b", "手机感光元件", s, flags=re.IGNORECASE)
    s = re.sub(r"\bHDR\b", "高动态提亮", s, flags=re.IGNORECASE)
    s = re.sub(r"Ambient\s+Color\s+Spill", "环境反射色溢", s, flags=re.IGNORECASE)
    s = re.sub(r"\bTPU\b", "支撑条", s, flags=re.IGNORECASE)
    s = re.sub(r"\bLED\b", "发光灯珠", s, flags=re.IGNORECASE)
    s = re.sub(r"\bHEX\b", "十六进制", s, flags=re.IGNORECASE)
    s = re.sub(r"\bLogo\b", "品牌标识", s, flags=re.IGNORECASE)
    s = re.sub(r"\b(\d+(?:mm|nm|K))\b", lambda m: m.group(1).replace("mm", "毫米").replace("nm", "纳米").replace("K", "开"), s)
    s = re.sub(r"f\s*/\s*(\d+(?:\.\d+)?)", lambda m: f"光圈{m.group(1)}", s, flags=re.IGNORECASE)
    # 将常见镜头/英文代号替换为中文
    s = re.sub(r"\b(?:THREE_QUARTER|FULL_BODY|CHEST_HALF|HEAD_CLOSEUP|SEATED_FULL|MACRO_DETAIL|HAND_DETAIL|LOW_ANGLE_SHOE|OBJ_HERO|OBJ_HAND|OBJ_SIDE45|OBJ_MACRO)\b", "", s)
    s = re.sub(r"\b(?:overcast_day|overcast_soft|golden_side|golden_warm|morning_crisp|morning_clear|urban_shade|indoor_window|camp_bluehour|night_trail)\b", "", s, flags=re.IGNORECASE)
    s = re.sub(r"Dir-(\d+)", r"第\1方向", s)
    s = re.sub(r"V(\d+)", r"第\1视角", s)
    s = re.sub(r"[A-Za-z_]+", "", s)
    s = re.sub(r"[（(]\s*[)）]", "", s)
    s = re.sub(r"[（(][，,、；;：\s]+", "（", s)
    s = re.sub(r"[，,、；;：\s]+[)）]", "）", s)
    s = re.sub(r"[，,]{2,}", "，", s)
    s = re.sub(r"[；;]{2,}", "；", s)
    s = re.sub(r"\s{2,}", " ", s)
    return s.strip(" ，；;:")


def _depth_layers_clause(effective_scale: str, prod_mode: str, is_indoor: bool) -> str:
    """按景别生成标杆级三层空间纵深（前景微虚化过渡+中景锐利主体+远景通透留白）。"""
    if effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND") or prod_mode == "object":
        return "三层空间纵深：大光圈贴近微距突出主体质感与手部皮肤纹理，远景自然柔和虚化，周边保留干净呼吸留白"
    if is_indoor:
        return "三层空间纵深：前景干净通透，中景人物主体与服饰轮廓锐利立现，后景室内落地窗与墙面线条自然过渡留白"
    return "三层空间纵深：画面边缘可带极轻微自然前景虚化（如低矮石阶边缘或稀疏枝叶侧影）增强空间纵深，中景主体锐利清晰，远景开阔天际与地面透视自然延伸"


_TRAILING_APPAREL_SIZE_RE = re.compile(r"^(?:[2-6]?XL|XXXL|XXL|XS|均码|[SML]码?)$", re.IGNORECASE)


def _strip_trailing_apparel_size(s: str) -> str:
    fields = str(s or "").split()
    if len(fields) < 2:
        return s
    last = fields[-1]
    if not _TRAILING_APPAREL_SIZE_RE.match(last):
        return s
    prev = fields[-2]
    for keep_ctx in ("字母", "印有", "刺绣", "标识", "徽标", "型号", "款号", "系列", "字样", "编号"):
        if prev.endswith(keep_ctx):
            return s
    return " ".join(fields[:-1])


def _sanitize_safety_prompt_terms(text: str) -> str:
    """脱敏可能触发海外模型安全拦截的字面年龄段/战术词，保留商品物理结构语义（仅用于生图提示词，不影响年龄路由判断）。"""
    s = str(text or "").strip()
    if not s:
        return ""
    for bad, rep in (
        ("初中生", "校园日常"),
        ("高中生", "校园日常"),
        ("小学生", "日常便携"),
        ("男童", "轻量便携"),
        ("女童", "轻量便携"),
        ("儿童", "轻量小巧"),
        ("青少年", "青年日常"),
        ("少女", "日常感"),
        ("作战", "功能户外"),
        ("无头局部特写", "贴近局部细节特写"),
        ("无头局部", "贴近局部细节"),
    ):
        s = s.replace(bad, rep)
    return re.sub(r"\s+", " ", s).strip()


def _clean_sku_display_name_for_image_prompt(sku_name: str, max_len: int = 20, body_zone: str = "") -> str:
    """清洗生图提示词用商品名：剔除定制/印字/促销/尺码/未成年敏感字面，保护真实字母标并按部位兜底。"""
    fallback_by_zone = {
        "object": "核心实物单品",
        "footwear": "日常鞋履",
        "headwear": "日常帽饰",
        "handwear": "户外手套",
        "lower_body": "日常下装",
        "bag": "日常包袋",
    }
    fallback_name = fallback_by_zone.get(body_zone, "日常服饰单品")
    s = str(sku_name or "").strip()
    if not s:
        return fallback_name
    s = re.sub(r"【[^】]*】|\[[^\]]*\]", " ", s)
    s = re.sub(r"[（(][^）)]*(?:尺码|均码|大码|码数|选码|建议|斤|款号|货号|S[-~/]?\d*XL|M/L|偏小|偏大)[^）)]*[）)]", " ", s, flags=re.IGNORECASE)
    s = re.sub(
        r"(?:定制工作服|工作服定制|工作服|企业定制|团购定制|团建定制|刺绣定制|定制图案|定制\s*logo|logo\s*定制|印字\s*logo|印\s*logo|可印\s*logo|免费印字|免费印标|免费绣字|可印字|印字|加印|定制|班服|文化衫|京东奥莱|官方旗舰|正品保障|建议\d+[-~～]\d+斤)",
        " ",
        s,
        flags=re.IGNORECASE,
    )
    s = re.sub(r"\b(?:20\d{2}(?:春季|夏季|秋季|冬季)?新品|春夏新款|秋冬新款|户外新款)\b", " ", s)
    s = re.sub(r"\b(?:[XSML]{1,2}[-~/]?){1,3}\d*XL\b", " ", s, flags=re.IGNORECASE)
    s = _strip_trailing_apparel_size(s.strip())
    s = _sanitize_safety_prompt_terms(s)
    s = re.sub(r"\s+", " ", s).strip(" ·•-—|/")
    return _compact_cn(s or fallback_name, max_len)


def _sanitize_product_visual_facts(facts: str) -> str:
    """清洗 product_visual_facts / multiview_summary 中的营销定制噪音词与空洞编译套话。"""
    s = str(facts or "").strip()
    if not s:
        return ""
    s = re.sub(r"基于\s*\d+\s*张参考图编译\s*16[:：]9\s*多视图（已核实视角：[^）)]*）[；;，, ]*", "", s)
    s = re.sub(r"无背面实证，已锁定禁造背面[；;，, ]*", "", s)
    s = re.sub(
        r"(?:定制工作服|工作服定制|工作服|企业定制|团购定制|团建定制|刺绣定制|定制图案|定制\s*logo|logo\s*定制|印字\s*logo|印\s*logo|可印\s*logo|免费印字|免费印标|免费绣字|可印字|印字|加印|定制|班服|文化衫)",
        "",
        s,
        flags=re.IGNORECASE,
    )
    s = re.sub(r"\s+", " ", s).strip(" ；;，,·•-—|/")
    return s


def _infer_has_visible_logo(has_visible_logo: Any, logo_desc: str) -> Optional[bool]:
    if isinstance(has_visible_logo, bool):
        return has_visible_logo
    ld = str(logo_desc or "").strip()
    if not ld:
        return None
    positive_markers = (
        "带有", "印有", "绣有", "配有", "饰有", "刻有", "贴有",
        "丝印", "刺绣", "胶印", "压印", "浮雕", "织唛", "皮牌",
        "铭牌", "徽章", "胸标", "袖标", "鞋舌标", "鞋侧标", "字样", "字母", "商品文字",
    )
    neg_words = ("无", "不含", "没有", "未见", "非")
    for marker in positive_markers:
        start = 0
        while True:
            idx = ld.find(marker, start)
            if idx < 0:
                break
            clause = ld[max(0, idx - 12):idx]
            for sep in ("，", ",", "；", ";", "。", "、", "/"):
                p = clause.rfind(sep)
                if p >= 0:
                    clause = clause[p + 1:]
            if not any(n in clause for n in neg_words):
                return True
            start = idx + len(marker)
    if any(tok in ld for tok in ("纯素面", "无外露Logo", "无外露logo", "无外露标识", "无Logo", "无logo", "无商标", "无标志", "无印花", "无核心商品文字")):
        return False
    return True


def _resolve_logo_fidelity_lock(has_visible_logo: Optional[bool], logo_desc: str) -> tuple[str, str]:
    """返回 (header/grid 详细 Logo 与商品文字锁, 单图精简 Logo 锁)。"""
    raw_ld = str(logo_desc or "").strip()
    inferred = _infer_has_visible_logo(has_visible_logo, raw_ld)
    if inferred is False:
        return (
            "【纯素面零字硬锁】：经实看 <Picture 1> 核实本商品表面纯素面无任何外露文字、字母、中文、印花或刺绣商标，全图严禁凭空造字或印制 LOGO/英文字母；",
            "纯素面无标禁造字",
        )
    if inferred is True and raw_ld:
        ld_full = _compact_cn(raw_ld, 96)
        ld_short = _compact_cn(raw_ld, 52)
        return (
            f"【固有Logo原位保真锁】：严格按 <Picture 1> 原位、原色、原比例 1:1 保留商品固有标识与文字（{ld_full}），笔画清晰锐利不糊字、不错拼、不镜像、不跨面克隆增生；",
            f"固有标({ld_short})1:1保真",
        )
    return ("", "")


def _compact_sku_name_for_prompt(sku_name: str, max_len: int = 24) -> str:
    """精简线上超长商品名（剔除尺码/货号/年份冗余词），在 Prompt 内稳定收敛至 <=24 字。"""
    s = str(sku_name or "").strip()
    if not s:
        return "核心商品"
    s = re.sub(r"[（(][^）)]*(?:尺码|均码|大码|码数|选码|款号|货号|S[-~/]?\d*XL|M/L)[^）)]*[）)]", "", s, flags=re.IGNORECASE)
    s = re.sub(r"\b(?:[XSML]{1,2}[-~/]?){2,}\d*XL\b", "", s, flags=re.IGNORECASE)
    s = re.sub(r"\b(?:20\d{2}新款|春夏新款|秋冬新款|户外新款|正品|官方旗舰)\b", "", s)
    s = re.sub(r"\s+", " ", s).strip(" ·•-—|/")
    return _compact_cn(s or sku_name, max_len)


def _compact_cn(text: str, max_len: int) -> str:
    """按中文标点自然收敛超长描述，避免生硬截断或残留孤立连接符。"""
    s = re.sub(r"\s+", " ", str(text or "").strip()).strip(" ，；;。·•-—|/")
    if max_len <= 0 or len(s) <= max_len:
        return s
    cut = s[:max_len]
    for sep in ("。", "；", "，", "、", "·", "(", "（", " "):
        pos = cut.rfind(sep)
        if pos >= max(6, int(max_len * 0.5)):
            return cut[:pos].strip(" ，；;。·•-—|/(（")
    return cut.strip(" ，；;。·•-—|/(（")


def _clean_companion_piece(desc: str, default: str, max_len: int = 8) -> str:
    """精简陪衬单品色款描述并保留完整名词，避免截断成半个词。"""
    s = str(desc or "").strip()
    if not s:
        return default
    for noise in (
        "微露领口/下摆 1.5cm 破黑提亮",
        "微露领口/下摆",
        "（仅七分身以上自然带过）",
        "（裤脚自然齐踝不遮挡鞋面）",
        "（袖口利落露出手套腕口）",
        "（下摆不过臀，完整露腰线裤型）",
        "无标基础",
        "无标极简",
        "极简无标",
        "哑光无标",
        "无标",
        "纯棉",
        "基础",
    ):
        s = s.replace(noise, "")
    s = s.replace("直筒下装", "直筒裤").replace("休闲鞋", "鞋").replace("米杏色", "色")
    s = s.replace("低冲突内搭过渡色", "素色打底").replace("协调下装主体色", "素色长裤").replace("日常鞋履锚点色", "日常鞋")
    s = re.sub(r"\s*#[0-9A-Fa-f]{1,8}\b", "", s)
    s = re.sub(r"[#＃]+$", "", s)
    s = re.sub(r"[，,；;（()）]+", "", s).strip()
    if not s:
        return default
    return s if len(s) <= max_len else _compact_cn(s, max_len)


_OUTFIT_VIBE_HINTS: tuple[str, ...] = (
    "整体偏清爽松弛都市日常调性",
    "整体偏温柔低饱和韩系/日系休闲调性",
    "整体偏干净利落极简通勤调性",
    "整体偏随性复古丹宁质感氛围",
    "整体偏轻松周末漫步自然氛围",
    "整体偏自然大地暖调私服氛围",
    "整体偏轻运动活力日常氛围",
    "整体偏简约法式随性混搭氛围",
)


def _pick_outfit_vibe_hint(seed_int: int, slot_idx: int, effective_gender: str = "") -> str:
    """为单篇帖子轮换非锁死的整体色感与穿搭氛围启发（绝不写死具体单品名）。"""
    is_male = str(effective_gender or "").strip() in ("男", "male", "M")
    pool = [h for h in _OUTFIT_VIBE_HINTS if not (is_male and "法式" in h)]
    idx = (int(seed_int or 0) * 17 + int(slot_idx or 0) * 5) % len(pool)
    return pool[idx]


def _build_compact_companion_outfit(
    body_zone: str,
    color_rule: dict[str, Any],
    seed_int: int = 0,
    slot_idx: int = 0,
    allow_uniform_backpack: bool = False,
    effective_gender: str = "",
) -> str:
    """生成开放不锁死的日常私服防穿帮边界与非锁死氛围启发（由模型按商品调性与实景自由穿搭，4图保持同一套不跳戏）。"""
    lock = lambda v: _lock_deterministic_companion_text(str(v or ""), seed_int, slot_idx)
    if body_zone == "object":
        sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "干净台面", 9)
        bg = _clean_companion_piece(lock(color_rule.get("background_desc") or ""), "自然背景", 9)
        return f"台面{sec}，背景{bg}"
    vibe_hint = _pick_outfit_vibe_hint(seed_int, slot_idx, effective_gender)
    if body_zone == "bag":
        return f"按包款风格与场景季节自由搭配一套素净无标日常私服（{vibe_hint}，仅作色感氛围参考、不写死单品，4图全程穿同一套，禁将包身拼色或Logo印到衣服上）"
    if body_zone == "headwear":
        return f"按场景自由搭配一套素净无标日常私服（{vibe_hint}，仅作氛围参考、4图一致，肩领利落不遮挡帽檐）"
    if body_zone == "handwear":
        return f"按场景自由搭配一套素净无标日常私服（{vibe_hint}，仅作氛围参考、4图一致，袖口利落露出手套腕口，禁双手插兜）"
    if body_zone == "lower_body":
        is_male = str(effective_gender or "").strip() in ("男", "male", "M")
        if is_male:
            return f"男款合身素净日常上装（{vibe_hint}，常规衣长露出裤腰，严禁露脐超短款）与舒适日常鞋（4图穿同一套）"
        return f"合身素净日常上装（{vibe_hint}，仅作色感氛围参考、利落露出裤腰线）与舒适鞋履（4图穿同一套不换款）"
    if body_zone == "footwear":
        return f"按鞋款调性与季节自由搭配日常素净私服（{vibe_hint}，仅作色感氛围参考、不写死单品，4图穿同一套，下装利落不遮挡整双鞋面）"
    return f"按主品风格与季节自由搭配素净无标下装与鞋履（{vibe_hint}，仅作色感氛围参考、不写死单品，4图穿同一套，禁在外套外再叠穿他衣遮挡主品）"


def _plan_photographer_shot_meta(
    body_zone: str,
    shot_idx: int,
    effective_scale: str,
    shot_pitch: str,
    prod_mode: str,
) -> dict[str, Any]:
    """根据景别、部位与机位俯仰规划手机摄像倍数、等效焦距、构图口诀与反穿帮守卫。"""
    pitch_labels = {
        "low_angle_up": "蹲低微仰拍 15°~22°",
        "high_angle_down": "微俯拍 15°~25°",
        "eye_level": "朋友平视抓拍",
    }
    pitch_label = pitch_labels.get(shot_pitch, "平视自然抓拍")

    if prod_mode == "object" or body_zone == "object":
        obj_map = {
            "OBJ_HERO": ("1x", "26mm f/2.8", "三分台面居中留白", ["台面稳固无杂物", "保留环境纵深"]),
            "OBJ_HAND": ("1.5x", "35mm f/2.2", "单手近景特写斜构图", ["指尖自然不遮标"]),
            "OBJ_SIDE45": ("1.5x", "35mm f/2.4", "45°侧角挂载实拍", ["真实受力挂载"]),
            "OBJ_MACRO": ("3x", "75mm f/2.0", "大光圈局部细节压缩", ["边缘柔化不生硬"]),
        }
        zf, feq, comp, guards = obj_map.get(effective_scale, ("1.5x", "35mm f/2.4", "主体三分落位", []))
        return {
            "zoom_factor": zf,
            "focal_equiv": feq,
            "camera_pitch_label": pitch_label,
            "composition_rule": comp,
            "anti_defect_guards": guards,
        }

    scale_map = {
        "LOW_ANGLE_SHOE": ("0.7x", "18mm f/2.8", "贴地微仰三分鞋型", ["底部留8%地面", "禁截断脚踝"]),
        "FULL_BODY": (
            "1x",
            "26mm f/4.0",
            "左/右三分全身 + 30%顶留白" if shot_idx == 1 else "斜向引导线全身留白",
            ["头顶留白约30%", "禁切脚踝鞋底", "人物落既有地面"],
        ),
        "SEATED_FULL": (
            "1.2x",
            "30mm f/2.8",
            "三分坐姿 + 对角线显腿长",
            ["鞋底距底留≥14%台面", "禁凭空砌白盒/高花坛"],
        ),
        "THREE_QUARTER": (
            "1.5x",
            "35mm f/2.2",
            "三分站位 + 视线侧35%留白",
            ["下缘切大腿中段避膝关节", "上三分线压眼位"],
        ),
        "CHEST_HALF": (
            "2x",
            "50mm f/2.2",
            "黄金人像半身 + 背景适度虚化",
            ["避开背景横电线割颈线", "避开肘腕关节硬切"],
        ),
        "HEAD_CLOSEUP": (
            "2x",
            "50mm f/2.0",
            "头肩三分近景 + 柔化背景",
            ["眼神自然不假笑", "耳饰帽檐不遮脸"],
        ),
        "HAND_DETAIL": ("2.5x", "60mm f/2.0", "手部交互微距斜构图", ["无头构图禁半截下巴"]),
        "MACRO_DETAIL": ("3x", "75mm f/2.0", "局部工艺质感微距压缩", ["背景奶油虚化", "禁露脸"]),
    }
    zf, feq, comp, guards = scale_map.get(
        effective_scale, ("1.5x", "35mm f/2.4", "三分法自然呼吸留白", ["保持自然比例"])
    )
    if shot_pitch == "low_angle_up" and effective_scale == "FULL_BODY":
        zf, feq = "0.7x", "20mm f/2.8"
        comp = "微仰广角三分构图显腿长"
    return {
        "zoom_factor": zf,
        "focal_equiv": feq,
        "camera_pitch_label": pitch_label,
        "composition_rule": comp,
        "anti_defect_guards": list(guards),
    }


def _photo_dhash(im: Any, hash_size: int = 8) -> int:
    small = im.convert("L").resize((hash_size + 1, hash_size), PIL_BILINEAR)
    arr = np.asarray(small, dtype=np.int16)
    diff = arr[:, 1:] > arr[:, :-1]
    bits = 0
    for b in diff.flatten():
        bits = (bits << 1) | int(bool(b))
    return bits


def _photo_detect_cable_y(gray_arr: Any) -> Optional[float]:
    h, w = gray_arr.shape
    if h < 128 or w < 128:
        return None
    g = gray_arr.astype(np.float32)
    gy = np.abs(g[2:, :] - g[:-2, :])
    dark_edge = gy * (np.minimum(g[2:, :], g[:-2, :]) < 85.0)
    xs = np.arange(w)
    best_sc, best_mid = 0.0, 0.0
    for y0 in range(int(h * 0.15), int(h * 0.60), 4):
        for dy in range(-50, 51, 8):
            ys = np.clip((y0 + (dy * xs) / w).astype(int), 0, h - 3)
            sc = float((dark_edge[ys, xs] > 25.0).mean())
            if sc > best_sc:
                best_sc = sc
                best_mid = (y0 + dy * 0.5) / h
    return round(best_mid, 3) if best_sc >= 0.52 else None


def _photo_detect_floor_y_norm(im: Any) -> float:
    """测绘空镜中真实墙根/地面交界线归一化坐标 floor_y ∈ [0.52, 0.92]，防止全身人像双脚悬空踩墙。"""
    if not (HAS_NUMPY and np is not None):
        return 0.72
    small = im.convert("L").resize((192, 256), PIL_BILINEAR)
    gray = np.asarray(small, dtype=np.float32)
    h, _ = gray.shape
    gy = np.abs(gray[1:, :] - gray[:-1, :]).mean(axis=1)
    gx = np.abs(gray[:, 1:] - gray[:, :-1]).mean(axis=1)
    y_lo, y_hi = int(h * 0.52), int(h * 0.92)
    # 1) 搜索下半区强水平踢脚线/墙根交界线；若有明显墙面低纹理带紧贴底部路面，锁定真实地面起点
    best_seam_y = int(h * 0.74)
    best_seam_score = -1.0
    for y in range(y_lo, y_hi):
        above_var = float(gray[max(0, y - 24) : y, :].std())
        below_tex = float(gy[y : min(h - 1, y + 20)].mean())
        seam_jump = float(gy[max(0, y - 2) : min(h - 1, y + 3)].mean())
        score = seam_jump * 1.4 + (below_tex - float(gy[max(0, y - 20) : y].mean())) * 1.2 + (0.0 if above_var > 28 else 2.5)
        if score > best_seam_score:
            best_seam_score = score
            best_seam_y = y
    # 若下半区累积水平边缘能量的最后 32% 全挤在底部窄条（如金属墙占 85% 高度），抬高 floor_y 保底
    c_bot = np.cumsum(gy[::-1]) / max(1.0, float(gy.sum()))
    y_energy = 1.0 - (float(np.searchsorted(c_bot, 0.32)) / float(h))
    floor_y = max(best_seam_y / float(h), y_energy * 0.92)
    return round(max(0.52, min(0.92, floor_y)), 3)


def _photo_find_runs(mask_1d: Any, min_len: int) -> list[tuple[int, int]]:
    if int(mask_1d.sum()) < min_len:
        return []
    padded = np.concatenate(([False], mask_1d, [False]))
    starts = np.where(padded[1:] & ~padded[:-1])[0]
    ends = np.where(~padded[1:] & padded[:-1])[0]
    return [(int(s), int(e)) for s, e in zip(starts, ends) if int(e - s) >= min_len]


def _photo_purify_wireframe(im: Any, eff_scale: str = "") -> tuple[Any, list[str]]:
    """纯本地净底：仅清理背景灰斑噪点与坐姿独立辅助框，严禁在站姿/行走帧擦除下肢线条。"""
    rgb = im.convert("RGB")
    arr = np.array(rgb)
    gray = np.array(rgb.convert("L"))
    h, w = gray.shape
    cleaned: list[str] = []
    # 仅在明确坐姿帧中才温和剥离孤立的远端长框线（避免将站姿衣摆横线、双腿竖线误判为方盒抹白截肢）
    if eff_scale == "SEATED_FULL":
        ink = gray < 215
        h_er = np.zeros_like(ink)
        min_h = max(48, int(w * 0.24))
        for y in range(int(h * 0.55), h):
            for s, e in _photo_find_runs(ink[y], min_h):
                h_er[max(0, y - 1) : min(h, y + 2), s:e] = True
        if int((ink & h_er).sum()) > 140:
            arr[h_er] = 255
            cleaned.append("轻量清理坐姿辅助框线")
    wmask = (arr[:, :, 0] > 238) & (arr[:, :, 1] > 238) & (arr[:, :, 2] > 238)
    arr[wmask] = 255
    return Image.fromarray(arr), cleaned


_PHOTO_ZH_FONT_CANDIDATES = (
    "/System/Library/Fonts/PingFang.ttc",
    "/System/Library/Fonts/STHeiti Medium.ttc",
    "/System/Library/Fonts/Hiragino Sans GB.ttc",
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Medium.ttc",
    "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
    "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
    "/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
    "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
)
_PHOTO_ZH_FONT_CACHE: Optional[str] = None


def _photo_resolve_zh_font_path() -> Optional[str]:
    global _PHOTO_ZH_FONT_CACHE
    if _PHOTO_ZH_FONT_CACHE is not None:
        return None if _PHOTO_ZH_FONT_CACHE == "__MISSING__" else _PHOTO_ZH_FONT_CACHE
    for fp in _PHOTO_ZH_FONT_CANDIDATES:
        if Path(fp).is_file():
            _PHOTO_ZH_FONT_CACHE = fp
            return fp
    fc_match = shutil.which("fc-match")
    if fc_match:
        try:
            proc = subprocess.run(
                [fc_match, "-f", "%{file}", ":lang=zh"],
                capture_output=True,
                text=True,
                timeout=3,
                check=False,
            )
            matched = (proc.stdout or "").strip().splitlines()[0].strip() if proc.stdout else ""
            lower_m = matched.lower()
            if (
                matched
                and Path(matched).is_file()
                and not any(bad in lower_m for bad in ("dejavu", "liberation", "freesans", "nimbus", "ubuntu"))
            ):
                _PHOTO_ZH_FONT_CACHE = matched
                return matched
        except Exception:
            pass
    _PHOTO_ZH_FONT_CACHE = "__MISSING__"
    return None


def _photo_load_font(size: int) -> Any:
    if ImageFont is None:
        return None
    fp = _photo_resolve_zh_font_path()
    if fp:
        try:
            return ImageFont.truetype(fp, size=size)
        except OSError:
            pass
    return ImageFont.load_default()


def _photo_enhance_pose_wireframe(pose_gray_raw: Any, *, scale_hint: float = 1.0) -> Any:
    """自适应增强灰度线稿为 #121212 高清净底（浅细铅笔线条亦可完整保留，不丢失四肢轮廓）。"""
    arr = np.asarray(pose_gray_raw, dtype=np.float32)
    sc = max(0.25, min(2.0, float(scale_hint or 1.0)))
    ink_pixels = arr[arr < 240.0]
    p15 = float(np.percentile(ink_pixels, 15)) if len(ink_pixels) >= 32 else 110.0
    black_floor = max(92.0, min(178.0, max(p15 + 16.0, 96.0 + max(0.0, 0.78 - sc) * 90.0)))
    white_cut = max(black_floor + 24.0, 232.0)
    t = np.clip((arr - black_floor) / (white_cut - black_floor), 0.0, 1.0)
    s = t * t * (3.0 - 2.0 * t)
    enhanced = np.round(18.0 + (255.0 - 18.0) * s).astype(np.uint8)
    return Image.fromarray(np.stack([enhanced, enhanced, enhanced], axis=-1))


def _render_native_phone_viewfinder(
    zoomed_scene: Any,
    pose_gray_raw: Any,
    *,
    zoom_factor: str = "1x",
    focal_equiv: str = "26mm f/2.8",
    shot_scale: str = "FULL_BODY",
    is_object_shot: bool = False,
    has_zh_font: bool = True,
) -> Any:
    """渲染高保真全屏智能手机原生相机取景器 UI（三段式：纯黑顶栏 + 无遮挡 3:4 实时取景窗 + 纯黑快门控制坞，2x 超采样抗锯齿）。"""
    w, h = 768, 1664
    vp_w, vp_h = 768, 1024
    vp_y0 = 208
    vp_y1 = vp_y0 + vp_h  # 1232

    # 1) 底部三段式纯黑底板 + 中部零遮挡 3:4 实时取景窗
    canvas_rgba = Image.new("RGBA", (w, h), (0, 0, 0, 255))
    scene_vp = zoomed_scene.resize((vp_w, vp_h), PIL_LANCZOS).convert("RGBA")

    # 清透磨砂白单线 AR 引导轮廓（基于加粗前的原始细腻线稿 pose_gray_raw，严禁厚重灰黑伪影）
    pg = np.asarray(pose_gray_raw.resize((vp_w, vp_h), PIL_BILINEAR), dtype=np.float32)
    ink_bin = (pg < 236.0).astype(np.uint8) * 255
    if ImageFilter is not None:
        soft_shadow = np.asarray(
            Image.fromarray(ink_bin).filter(ImageFilter.GaussianBlur(radius=1.8)),
            dtype=np.float32,
        ) * 0.22
        shadow_layer = Image.new("RGBA", (vp_w, vp_h), (0, 0, 0, 0))
        shadow_layer.putalpha(Image.fromarray(np.clip(soft_shadow, 0, 56).astype(np.uint8)))
        scene_vp = Image.alpha_composite(scene_vp, shadow_layer)

    guide_alpha = np.clip((238.0 - pg) * 0.78, 0, 182).astype(np.uint8)
    guide_layer = Image.new("RGBA", (vp_w, vp_h), (255, 255, 255, 0))
    guide_layer.putalpha(Image.fromarray(guide_alpha))
    scene_vp = Image.alpha_composite(scene_vp, guide_layer)
    canvas_rgba.paste(scene_vp, (0, vp_y0))

    # 2) 2x 超采样 HUD 绘制层 (1536 x 3328 -> LANCZOS 下采样至 768 x 1664 实现丝滑抗锯齿)
    S = 2
    ov2 = Image.new("RGBA", (w * S, h * S), (0, 0, 0, 0))
    dr = ImageDraw.Draw(ov2)

    def _font(pt: int) -> Any:
        return _photo_load_font(pt * S)

    def _draw_centered_text(cx: float, cy: float, txt: str, font_obj: Any, fill: tuple[int, int, int, int]) -> None:
        bx0, by0, bx1, by1 = dr.textbbox((0, 0), txt, font=font_obj)
        tw, th = bx1 - bx0, by1 - by0
        tx = int(round(cx * S - tw / 2.0 - bx0))
        ty = int(round(cy * S - th / 2.0 - by0))
        dr.text((tx, ty), txt, font=font_obj, fill=fill)

    # 2.1 中部 3:4 九宫格三分构图线（1px 柔白虚线）
    dash_px = max(4, 10 * S)
    gap_px = max(4, 8 * S)
    step_px = dash_px + gap_px
    grid_fill = (255, 255, 255, 96)
    for k in (1, 2):
        gx = int(round(vp_w * k / 3.0)) * S
        gy = int(round(vp_y0 + vp_h * k / 3.0)) * S
        y_cur = vp_y0 * S
        while y_cur < vp_y1 * S:
            y_end = min(y_cur + dash_px, vp_y1 * S)
            dr.line([(gx, y_cur), (gx, y_end)], fill=grid_fill, width=S)
            y_cur += step_px
        x_cur = 0
        while x_cur < vp_w * S:
            x_end = min(x_cur + dash_px, vp_w * S)
            dr.line([(x_cur, gy), (x_end, gy)], fill=grid_fill, width=S)
            x_cur += step_px

    # 2.2 顶部纯黑状态栏图标
    # 右上角绿色隐私指示圆点
    dr.ellipse([(732 - 4) * S, (34 - 4) * S, (732 + 4) * S, (34 + 4) * S], fill=(75, 217, 100, 255))

    top_cy = 122
    ic_white = (244, 244, 248, 240)
    sw = int(2.6 * S)

    # 左1：闪光灯关闭（闪电 + 斜杠）
    fx0, fy0 = 58 * S, top_cy * S
    dr.line([(fx0 + 4 * S, fy0 - 15 * S), (fx0 - 7 * S, fy0 + 1 * S), (fx0 + 2 * S, fy0 + 1 * S), (fx0 - 5 * S, fy0 + 15 * S)], fill=ic_white, width=sw)
    dr.line([(fx0 - 15 * S, fy0 - 14 * S), (fx0 + 15 * S, fy0 + 14 * S)], fill=(0, 0, 0, 255), width=int(5.2 * S))
    dr.line([(fx0 - 14 * S, fy0 - 13 * S), (fx0 + 14 * S, fy0 + 13 * S)], fill=ic_white, width=sw)

    # 左2：运动抓拍关闭（跑动小人 + 斜杠）
    mx0, my0 = 136 * S, top_cy * S
    dr.ellipse([mx0 + 2 * S, my0 - 15 * S, mx0 + 10 * S, my0 - 7 * S], fill=ic_white)
    dr.line([(mx0 - 9 * S, my0 - 2 * S), (mx0 + 5 * S, my0 - 5 * S), (mx0 + 12 * S, my0 + 2 * S)], fill=ic_white, width=sw)
    dr.line([(mx0 + 3 * S, my0 - 4 * S), (mx0 - 2 * S, my0 + 6 * S), (mx0 - 11 * S, my0 + 13 * S)], fill=ic_white, width=sw)
    dr.line([(mx0 - 1 * S, my0 + 5 * S), (mx0 + 9 * S, my0 + 14 * S)], fill=ic_white, width=sw)
    dr.line([(mx0 - 16 * S, my0 - 14 * S), (mx0 + 16 * S, my0 + 14 * S)], fill=(0, 0, 0, 255), width=int(5.2 * S))
    dr.line([(mx0 - 15 * S, my0 - 13 * S), (mx0 + 15 * S, my0 + 13 * S)], fill=ic_white, width=sw)

    # 左3：AI美颜/魔法框关闭（圆角框+斜杠）
    bx0, by0 = 216 * S, top_cy * S
    dr.rounded_rectangle([bx0 - 13 * S, by0 - 13 * S, bx0 + 13 * S, by0 + 13 * S], radius=4 * S, outline=ic_white, width=sw)
    dr.line([(bx0 - 16 * S, by0 - 15 * S), (bx0 + 16 * S, by0 + 15 * S)], fill=(0, 0, 0, 255), width=int(5.2 * S))
    dr.line([(bx0 - 15 * S, by0 - 14 * S), (bx0 + 15 * S, by0 + 14 * S)], fill=ic_white, width=sw)

    # 正中低调暗灰等效焦段光圈标注
    f_focal = _font(19)
    focal_clean = str(focal_equiv or "26mm f/2.8").strip()
    _draw_centered_text(384, top_cy, focal_clean, f_focal, (148, 148, 156, 235))

    # 右1：暖金实况圆环图标 (Live Photo 风格)
    lx0, ly0 = 552 * S, top_cy * S
    live_gold = (229, 168, 59, 245)
    dr.ellipse([lx0 - 5 * S, ly0 - 5 * S, lx0 + 5 * S, ly0 + 5 * S], fill=live_gold)
    dr.ellipse([lx0 - 10 * S, ly0 - 10 * S, lx0 + 10 * S, ly0 + 10 * S], outline=live_gold, width=int(2.2 * S))
    for k in range(16):
        ang = (2.0 * math.pi * k) / 16.0
        px = lx0 + math.cos(ang) * 15.5 * S
        py = ly0 + math.sin(ang) * 15.5 * S
        dr.ellipse([px - 1.4 * S, py - 1.4 * S, px + 1.4 * S, py + 1.4 * S], fill=live_gold)

    # 右2：滤镜/参数矩阵（上屋顶人字折线 + 下 3x2 六圆点）
    gx0, gy0 = 632 * S, top_cy * S
    dr.line([(gx0 - 13 * S, gy0 - 5 * S), (gx0, gy0 - 13 * S), (gx0 + 13 * S, gy0 - 5 * S)], fill=ic_white, width=sw)
    for row_i in range(2):
        for col_i in (-1, 0, 1):
            dx = gx0 + col_i * 9 * S
            dy = gy0 + (2 + row_i * 8) * S
            dr.ellipse([dx - 2.3 * S, dy - 2.3 * S, dx + 2.3 * S, dy + 2.3 * S], fill=ic_white)

    # 右3：正六边形设置图标 + 右上角红点
    sx0, sy0 = 710 * S, top_cy * S
    hex_pts = []
    for k in range(6):
        ang = math.radians(60 * k - 90)
        hex_pts.append((sx0 + math.cos(ang) * 15.5 * S, sy0 + math.sin(ang) * 15.5 * S))
    dr.polygon(hex_pts, outline=ic_white, width=sw)
    dr.ellipse([sx0 - 5.5 * S, sy0 - 5.5 * S, sx0 + 5.5 * S, sy0 + 5.5 * S], outline=ic_white, width=sw)
    rx, ry = sx0 + 12 * S, sy0 - 12 * S
    dr.ellipse([rx - 5.5 * S, ry - 5.5 * S, rx + 5.5 * S, ry + 5.5 * S], fill=(0, 0, 0, 255))
    dr.ellipse([rx - 4 * S, ry - 4 * S, rx + 4 * S, ry + 4 * S], fill=(255, 69, 58, 255))

    # 2.3 取景窗底部悬浮控件组 (cy = 1152，在 3:4 窗最下缘上方 80px)
    pill_cy = 1152
    pill_bg = (30, 30, 34, 152)
    pill_gold = (232, 168, 56, 255)

    # 左下悬浮圆钮：暖金表情/风格按钮
    lc_x, lc_y, lc_r = 76 * S, pill_cy * S, 28 * S
    dr.ellipse([lc_x - lc_r, lc_y - lc_r, lc_x + lc_r, lc_y + lc_r], fill=pill_bg)
    dr.ellipse([lc_x - 12 * S, lc_y - 12 * S, lc_x + 12 * S, lc_y + 12 * S], outline=pill_gold, width=int(2.2 * S))
    dr.ellipse([lc_x - 5 * S, lc_y - 4 * S, lc_x - 2 * S, lc_y - 1 * S], fill=pill_gold)
    dr.ellipse([lc_x + 2 * S, lc_y - 4 * S, lc_x + 5 * S, lc_y - 1 * S], fill=pill_gold)
    dr.arc([lc_x - 7 * S, lc_y - 2 * S, lc_x + 7 * S, lc_y + 8 * S], start=15, end=165, fill=pill_gold, width=int(2.0 * S))

    # 居中烟熏胶囊变焦拨盘（仅有激活项带 x 并落在深圆底，其余纯数字）
    act_z_raw = str(zoom_factor or "1x").lower().strip()
    if act_z_raw in ("0.5x", "0.7x"):
        act_idx = 0
        first_num = "0.7" if act_z_raw == "0.7x" else "0.5"
        slot_nums = [first_num, "1", "1.5", "2", "3"]
    elif act_z_raw in ("1.2x", "1.5x"):
        act_idx = 2
        mid_num = "1.2" if act_z_raw == "1.2x" else "1.5"
        slot_nums = ["0.5", "1", mid_num, "2", "3"]
    elif act_z_raw in ("2x", "2.5x"):
        act_idx = 3
        f_num = "2.5" if act_z_raw == "2.5x" else "2"
        slot_nums = ["0.5", "1", "1.5", f_num, "3"]
    elif act_z_raw == "3x":
        act_idx = 4
        slot_nums = ["0.5", "1", "1.5", "2", "3"]
    else:
        act_idx = 1
        slot_nums = ["0.5", "1", "1.5", "2", "3"]

    cap_w, cap_h = 344 * S, 64 * S
    cap_x0 = (w * S - cap_w) // 2
    cap_y0 = pill_cy * S - cap_h // 2
    dr.rounded_rectangle([cap_x0, cap_y0, cap_x0 + cap_w, cap_y0 + cap_h], radius=cap_h // 2, fill=(28, 28, 32, 145))

    f_zoom = _font(19)
    step_px = cap_w / float(len(slot_nums))
    act_r = 26 * S
    for zi, num_s in enumerate(slot_nums):
        zcx = (cap_x0 + step_px * (zi + 0.5)) / float(S)
        zcy = float(pill_cy)
        is_act = zi == act_idx
        lbl = f"{num_s}x" if is_act else num_s
        if is_act:
            zx_s, zy_s = int(round(zcx * S)), int(round(zcy * S))
            dr.ellipse([zx_s - act_r, zy_s - act_r, zx_s + act_r, zy_s + act_r], fill=(20, 20, 22, 215))
            fg = pill_gold
        else:
            fg = (242, 242, 247, 235)
        _draw_centered_text(zcx, zcy, lbl, f_zoom, fg)

    # 右下双悬浮圆钮：上 AI 场景徽标，下电影画幅/焦段徽标
    rc_x = 692 * S
    rc_y_top = 1054 * S
    rc_y_bot = pill_cy * S
    dr.ellipse([rc_x - lc_r, rc_y_top - lc_r, rc_x + lc_r, rc_y_top + lc_r], fill=pill_bg)
    # AI 可爱猫/头标简化轮廓
    dr.ellipse([rc_x - 11 * S, rc_y_top - 8 * S, rc_x + 11 * S, rc_y_top + 11 * S], outline=ic_white, width=int(2.2 * S))
    dr.polygon([(rc_x - 9 * S, rc_y_top - 5 * S), (rc_x - 11 * S, rc_y_top - 13 * S), (rc_x - 3 * S, rc_y_top - 8 * S)], fill=ic_white)
    dr.polygon([(rc_x + 9 * S, rc_y_top - 5 * S), (rc_x + 11 * S, rc_y_top - 13 * S), (rc_x + 3 * S, rc_y_top - 8 * S)], fill=ic_white)
    dr.ellipse([rc_x - 5 * S, rc_y_top - 2 * S, rc_x - 2 * S, rc_y_top + 1 * S], fill=ic_white)
    dr.ellipse([rc_x + 2 * S, rc_y_top - 2 * S, rc_x + 5 * S, rc_y_top + 1 * S], fill=ic_white)

    dr.ellipse([rc_x - lc_r, rc_y_bot - lc_r, rc_x + lc_r, rc_y_bot + lc_r], fill=pill_bg)
    dr.rounded_rectangle([rc_x - 13 * S, rc_y_bot - 10 * S, rc_x + 13 * S, rc_y_bot + 10 * S], radius=3 * S, outline=ic_white, width=int(2.2 * S))
    dr.line([(rc_x - 12 * S, rc_y_bot - 4 * S), (rc_x + 12 * S, rc_y_bot - 4 * S)], fill=ic_white, width=int(1.8 * S))
    dr.line([(rc_x - 12 * S, rc_y_bot + 4 * S), (rc_x + 12 * S, rc_y_bot + 4 * S)], fill=ic_white, width=int(1.8 * S))

    # 2.4 底部纯黑快门控制坞 (y = 1232 .. 1664)
    # 居中上拉提示小箭头 ⌃
    dr.line([(374 * S, 1261 * S), (384 * S, 1253 * S), (394 * S, 1261 * S)], fill=(110, 110, 116, 235), width=int(2.5 * S))

    # 模式文字轮盘（近景半身穿戴突出「人像」，其余高亮正中「拍照」）
    if has_zh_font:
        modes = ["夜景", "人像", "拍照", "录像", "ARRI 电影"]
        portrait_key, photo_key = "人像", "拍照"
    else:
        modes = ["NIGHT", "PORTRAIT", "PHOTO", "VIDEO", "CINE"]
        portrait_key, photo_key = "PORTRAIT", "PHOTO"
    use_portrait = (not is_object_shot) and str(shot_scale or "").upper() in ("CHEST_HALF", "HEAD_CLOSEUP", "THREE_QUARTER")
    active_mode = portrait_key if use_portrait else photo_key
    mode_xs = [110, 232, 384, 530, 678]
    f_mode = _font(24)
    for mx, mlbl in zip(mode_xs, modes):
        m_color = (229, 168, 59, 255) if mlbl == active_mode else (235, 235, 240, 235)
        _draw_centered_text(mx, 1306, mlbl, f_mode, m_color)

    # 快门主行 (cy = 1456)：左侧圆形相册缩略图 + 中央原生大白快门键 + 右侧深灰翻转镜头键
    sh_cy = 1456

    # 左：取 zoomed_scene 中心正方形生成抗锯齿圆形相册图
    th_cx, th_cy, th_r = 116, sh_cy, 42
    zw, zh = zoomed_scene.size
    side = min(zw, zh)
    sq = zoomed_scene.crop(((zw - side) // 2, (zh - side) // 2, (zw + side) // 2, (zh + side) // 2))
    d2 = th_r * 2 * S
    thumb_sq = sq.resize((d2, d2), PIL_LANCZOS).convert("RGBA")
    mask2 = Image.new("L", (d2, d2), 0)
    ImageDraw.Draw(mask2).ellipse([0, 0, d2 - 1, d2 - 1], fill=255)
    thumb_sq.putalpha(mask2)
    ov2.paste(thumb_sq, ((th_cx - th_r) * S, (th_cy - th_r) * S), thumb_sq)
    dr.ellipse([(th_cx - th_r) * S, (th_cy - th_r) * S, (th_cx + th_r) * S, (th_cy + th_r) * S], outline=(145, 145, 152, 135), width=int(2.0 * S))

    # 中：原生大白快门键（外细灰环 + 纯黑间隔 + 实心纯白内圆）
    sh_cx = 384
    outer_r, inner_r = 68 * S, 58 * S
    dr.ellipse([sh_cx * S - outer_r, sh_cy * S - outer_r, sh_cx * S + outer_r, sh_cy * S + outer_r], outline=(128, 128, 134, 225), width=int(3.2 * S))
    dr.ellipse([sh_cx * S - inner_r, sh_cy * S - inner_r, sh_cx * S + inner_r, sh_cy * S + inner_r], fill=(255, 255, 255, 255))

    # 右：深灰翻转镜头键 + 双旋转弧线箭头
    fl_cx, fl_r = 652 * S, 42 * S
    dr.ellipse([fl_cx - fl_r, sh_cy * S - fl_r, fl_cx + fl_r, sh_cy * S + fl_r], fill=(28, 28, 30, 255))
    ar = 15 * S
    fl_cy = sh_cy * S
    dr.arc([fl_cx - ar, fl_cy - ar, fl_cx + ar, fl_cy + ar], start=205, end=340, fill=ic_white, width=sw)
    dr.arc([fl_cx - ar, fl_cy - ar, fl_cx + ar, fl_cy + ar], start=25, end=160, fill=ic_white, width=sw)
    # 两个小三角形箭头尖
    dr.polygon([(fl_cx + 15 * S, fl_cy - 5 * S), (fl_cx + 8 * S, fl_cy - 7 * S), (fl_cx + 14 * S, fl_cy - 12 * S)], fill=ic_white)
    dr.polygon([(fl_cx - 15 * S, fl_cy + 5 * S), (fl_cx - 8 * S, fl_cy + 7 * S), (fl_cx - 14 * S, fl_cy + 12 * S)], fill=ic_white)

    # 底部系统手势横条
    bar_w, bar_h = 268 * S, 8 * S
    dr.rounded_rectangle([384 * S - bar_w // 2, 1638 * S - bar_h // 2, 384 * S + bar_w // 2, 1638 * S + bar_h // 2], radius=bar_h // 2, fill=(99, 99, 102, 235))

    ov1x = ov2.resize((w, h), PIL_LANCZOS)
    return Image.alpha_composite(canvas_rgba, ov1x).convert("RGB")


def _maybe_render_photographer_shot_assets(
    shots_plan: list[dict[str, Any]],
    compose_out_dir: Path,
) -> list[str]:
    """纯本地毫秒级渲染重排净底线稿、变焦空镜与手机取景器预览图（额外 API 成本 = 0），返回非致命警告列表。"""
    warnings: list[str] = []
    if not (HAS_PIL and HAS_NUMPY and Image is not None and ImageDraw is not None and np is not None):
        warnings.append("Pillow 或 numpy 不可用，已跳过取景器与重排线稿合成")
        return warnings
    if not shots_plan:
        return warnings
    try:
        compose_out_dir.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        warnings.append(f"创建合成目录失败: {exc}")
        return warnings

    seen_hashes: list[int] = []
    cw, ch = 768, 1024
    has_zh_font = bool(_photo_resolve_zh_font_path())

    for idx, sh in enumerate(shots_plan):
        shot_idx = int(sh.get("shot_index") or idx + 1)
        use_pose_flag = bool(sh.get("use_pose_ref", True))
        pose_raw_str = str(sh.get("pose_path") or "").strip() if use_pose_flag else ""
        pose_fp = Path(pose_raw_str).expanduser() if pose_raw_str else Path("")
        env_raw_str = str(sh.get("env_path") or "").strip()
        env_fp = Path(env_raw_str).expanduser() if env_raw_str else Path("")
        if not env_fp.is_file():
            continue
        has_pose_file = bool(use_pose_flag and pose_raw_str and pose_fp.is_file())
        try:
            e_im = Image.open(env_fp).convert("RGB")
            p_im = Image.open(pose_fp).convert("RGB") if has_pose_file else None
        except Exception as exc:
            warnings.append(f"shot_{shot_idx:02d} 打开原图失败: {exc}")
            continue
        # 单元测试使用 1x1 / 32x32 假图时跳过像素重排以保持毫秒级执行
        if min(e_im.width, e_im.height) < 128 or (p_im is not None and min(p_im.width, p_im.height) < 128):
            continue

        try:
            eff_scale = str(sh.get("shot_scale") or "").upper()
            shot_bzone = str(sh.get("body_zone") or "").strip().lower()
            is_object_shot = shot_bzone == "object" or eff_scale.startswith("OBJ_")
            pre_pose = bool(sh.get("_precomposed_pose"))
            pre_env = bool(sh.get("_precomposed_env"))
            guards = list(sh.get("anti_defect_guards") or [])

            # 1) 空镜 dHash 去重 + 同组接近图四象限差异化偏移 + 割颈电线避让裁切
            if pre_env and not is_object_shot:
                zoomed_scene = e_im.resize((cw, ch), PIL_LANCZOS)
            else:
                eh = _photo_dhash(e_im)
                is_dup = any(bin(eh ^ prev).count("1") <= 8 for prev in seen_hashes)
                seen_hashes.append(eh)
                e_gray = np.asarray(e_im.convert("L"), dtype=np.float32)
                cable_y = _photo_detect_cable_y(e_gray)
                pan_bias = str(sh.get("_dup_pan_bias") or "").strip().lower()

                if pan_bias == "macro_tight_25x":
                    crop_norm = [0.26, 0.24, 0.74, 0.76]
                    if "同组空镜2.5x局部特写裁切" not in guards:
                        guards.append("同组空镜2.5x局部特写裁切")
                elif pan_bias == "wide_full":
                    crop_norm = [0.0, 0.0, 1.0, 1.0]
                elif pan_bias == "center_zoom_2x":
                    crop_norm = [0.16, 0.00, 0.84, 0.72] if cable_y is not None else [0.20, 0.08, 0.80, 0.68]
                    if "同组空镜2x居中透视变焦" not in guards:
                        guards.append("同组空镜2x居中透视变焦")
                elif pan_bias in ("left_third_15x", "left_zoom"):
                    crop_norm = [0.02, 0.08, 0.76, 0.90]
                    if "同组空镜左侧1.5x三分变焦" not in guards:
                        guards.append("同组空镜左侧1.5x三分变焦")
                elif pan_bias in ("right_third_15x", "right_zoom"):
                    crop_norm = [0.24, 0.08, 0.98, 0.90]
                    if "同组空镜右侧1.5x三分变焦" not in guards:
                        guards.append("同组空镜右侧1.5x三分变焦")
                elif pan_bias == "wide_top":
                    crop_norm = [0.08, 0.02, 0.92, 0.80]
                elif eff_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO"):
                    crop_norm = [0.24, 0.22, 0.76, 0.74]
                    if "局部微距2.2x浅景深近摄裁切" not in guards:
                        guards.append("局部微距2.2x浅景深近摄裁切")
                elif is_dup:
                    dup_crops = (
                        [0.02, 0.06, 0.86, 0.90],
                        [0.18, 0.10, 0.98, 0.90],
                        [0.06, 0.16, 0.84, 0.96],
                        [0.22, 0.20, 0.78, 0.76],
                    )
                    crop_norm = dup_crops[idx % 4]
                    if "同组近似空镜差异化变焦裁切" not in guards:
                        guards.append("同组近似空镜差异化变焦裁切")
                elif eff_scale == "OBJ_HAND":
                    crop_norm = [0.14, 0.14, 0.86, 0.88]
                elif eff_scale == "OBJ_SIDE45":
                    crop_norm = [0.10, 0.10, 0.90, 0.90]
                elif eff_scale == "OBJ_HERO":
                    crop_norm = [0.04, 0.06, 0.96, 0.94]
                elif eff_scale in ("CHEST_HALF", "HEAD_CLOSEUP"):
                    if cable_y is not None:
                        crop_norm = [0.16, 0.00, 0.84, 0.72]
                        guards.append(f"2x变焦并避开y={cable_y}电线割颈线")
                    else:
                        crop_norm = [0.20, 0.08, 0.80, 0.68]
                        if "2x(50mm)背景透视同步变焦" not in guards:
                            guards.append("2x(50mm)背景透视同步变焦")
                elif eff_scale == "THREE_QUARTER":
                    crop_norm = [0.12, 0.08, 0.88, 0.84]
                elif eff_scale == "SEATED_FULL":
                    crop_norm = [0.06, 0.08, 0.94, 0.96]
                elif eff_scale == "LOW_ANGLE_SHOE":
                    crop_norm = [0.12, 0.28, 0.88, 0.98]
                else:
                    crop_norm = [0.0, 0.0, 1.0, 1.0]

                ew, eh_px = e_im.size
                x0 = max(0, min(ew - 16, int(round(crop_norm[0] * ew))))
                y0 = max(0, min(eh_px - 16, int(round(crop_norm[1] * eh_px))))
                x1 = max(x0 + 16, min(ew, int(round(crop_norm[2] * ew))))
                y1 = max(y0 + 16, min(eh_px, int(round(crop_norm[3] * eh_px))))
                zoomed_scene = e_im.crop((x0, y0, x1, y1)).resize((cw, ch), PIL_LANCZOS)
            floor_y_norm = 0.72 if is_object_shot else _photo_detect_floor_y_norm(zoomed_scene)

            # 2) 线稿净底 + 物理落位重排（弹性无木偶帧时跳过线稿输出，仅保留高清空镜与无边框取景器）
            if p_im is None:
                canvas = None
                pose_gray_raw = Image.new("L", (cw, ch), 255)
            elif pre_pose and not is_object_shot:
                canvas = p_im.resize((cw, ch), PIL_LANCZOS)
                raw_l = canvas.convert("L")
                raw_l_arr = np.array(raw_l)
                if not np.any(raw_l_arr < 236):
                    continue
                aa_mid_ratio = float(((raw_l_arr > 28) & (raw_l_arr < 236)).mean())
                if (
                    ImageFilter is not None
                    and float((raw_l_arr < 200).mean()) > 0.018
                    and aa_mid_ratio < 0.004
                ):
                    eroded = raw_l.filter(ImageFilter.MaxFilter(3))
                    pose_gray_raw = eroded if float((np.array(eroded) < 232).mean()) >= 0.002 else raw_l
                else:
                    pose_gray_raw = raw_l
            else:
                if is_object_shot:
                    purified_pose = p_im
                else:
                    purified_pose, cleaned_props = _photo_purify_wireframe(p_im, eff_scale=eff_scale)
                    for cp in cleaned_props:
                        if cp not in guards:
                            guards.append(cp)

                pg = np.array(purified_pose.convert("L"))
                pys, pxs = np.where(pg < 228)
                if len(pxs) < 16 or len(pys) < 16:
                    pys, pxs = np.where(pg < 242)
                if len(pxs) == 0 or len(pys) == 0:
                    continue
                xmin, ymin, xmax, ymax = int(pxs.min()), int(pys.min()), int(pxs.max()), int(pys.max())
                orig_x_ctr = ((xmin + xmax) * 0.5) / max(1.0, float(p_im.width))
                bleed_left = xmin <= max(4, int(p_im.width * 0.02))
                bleed_bottom = ymax >= p_im.height - max(5, int(p_im.height * 0.02))
                already_has_headroom = (ymax - ymin) / max(1, p_im.height) <= 0.83
                is_half_portrait = eff_scale in ("CHEST_HALF", "HEAD_CLOSEUP")

                canvas = Image.new("RGB", (cw, ch), (255, 255, 255))
                sc = 1.0
                if is_object_shot:
                    patch = purified_pose.crop((xmin, ymin, xmax + 1, ymax + 1))
                    obj_x_ctr = max(0.38, min(0.62, orig_x_ctr))
                    if eff_scale == "OBJ_MACRO":
                        target_w_r, target_h_r, x_ctr, y_ctr = 0.76, 0.74, 0.50, 0.50
                    elif eff_scale == "OBJ_HAND":
                        target_w_r, target_h_r, x_ctr, y_ctr = 0.64, 0.60, obj_x_ctr, 0.54
                    elif eff_scale == "OBJ_SIDE45":
                        target_w_r, target_h_r, x_ctr, y_ctr = 0.62, 0.58, obj_x_ctr, 0.58
                    else:
                        target_w_r, target_h_r, x_ctr, y_ctr = 0.56, 0.52, obj_x_ctr, 0.62
                    sc = min((cw * target_w_r) / max(1, patch.width), (ch * target_h_r) / max(1, patch.height))
                    rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    px_pos = max(0, min(cw - rw, int(round(cw * x_ctr - rw / 2))))
                    py_pos = max(int(ch * 0.08), min(ch - rh - int(ch * 0.08), int(round(ch * y_ctr - rh / 2))))
                    canvas.paste(patch.resize((rw, rh), PIL_LANCZOS), (px_pos, py_pos))
                    bbox = (px_pos, py_pos, px_pos + rw, py_pos + rh)
                elif eff_scale in ("MACRO_DETAIL", "HAND_DETAIL"):
                    bh = max(1, ymax - ymin + 1)
                    # 若输入线稿实为完整全身/大半身人偶（非手部特写），自动截取局部躯干/裤腰工艺区间，严禁把整颗头脚带入第4格微距
                    if bh / max(1, p_im.height) >= 0.45:
                        if shot_bzone == "lower_body":
                            crop_y0 = ymin + int(round(bh * 0.28))
                            crop_y1 = ymin + int(round(bh * 0.74))
                        elif shot_bzone == "footwear":
                            crop_y0 = ymin + int(round(bh * 0.72))
                            crop_y1 = ymax + 1
                        else:
                            crop_y0 = ymin + int(round(bh * 0.14))
                            crop_y1 = ymin + int(round(bh * 0.62))
                        crop_y0 = max(ymin, min(ymax - 16, crop_y0))
                        crop_y1 = max(crop_y0 + 16, min(ymax + 1, crop_y1))
                        sub_mask = pg[crop_y0:crop_y1, xmin : xmax + 1] < 210
                        s_xs = np.where(sub_mask.any(axis=0))[0]
                        cx0 = xmin + (int(s_xs.min()) if len(s_xs) > 0 else 0)
                        cx1 = xmin + (int(s_xs.max()) + 1 if len(s_xs) > 0 else (xmax - xmin + 1))
                        patch = purified_pose.crop((cx0, crop_y0, cx1, crop_y1))
                        if "全身骨架自动裁切无头局部微距段" not in guards:
                            guards.append("全身骨架自动裁切无头局部微距段")
                    else:
                        patch = purified_pose.crop((xmin, ymin, xmax + 1, ymax + 1))
                    sc = min((cw * 0.80) / max(1, patch.width), (ch * 0.82) / max(1, patch.height))
                    rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    px_pos = max(0, (cw - rw) // 2)
                    # 局部近景贴顶边 y=0 出画，绝不半空居中悬浮留白
                    py_pos = 0
                    canvas.paste(patch.resize((rw, rh), PIL_LANCZOS), (px_pos, py_pos))
                    bbox = (px_pos, py_pos, px_pos + rw, py_pos + rh)
                elif bleed_bottom and bleed_left:
                    patch = purified_pose.crop((0, ymin, xmax + 1, p_im.height))
                    if is_half_portrait:
                        sc = (ch * 0.63) / max(1, patch.height)
                    else:
                        sc = (ch / max(1, p_im.height)) if already_has_headroom else ((ch * 0.81) / max(1, patch.height))
                    rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    canvas.paste(patch.resize((min(cw, rw), min(ch, rh)), PIL_LANCZOS), (0, max(0, ch - rh)))
                    bbox = (0, max(0, ch - rh), min(cw, rw), ch)
                elif bleed_bottom:
                    patch = purified_pose.crop((xmin, ymin, xmax + 1, p_im.height))
                    if is_half_portrait:
                        sc = (ch / max(1, p_im.height)) if ((ymax - ymin) / max(1, p_im.height) <= 0.66) else ((ch * 0.63) / max(1, patch.height))
                        if "半身留足37%顶留白" not in guards:
                            guards.append("半身留足37%顶留白")
                    else:
                        sc = (ch / max(1, p_im.height)) if already_has_headroom else ((ch * 0.85) / max(1, patch.height))
                    rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    x_keep_ctr = max(0.38, min(0.62, orig_x_ctr)) if is_half_portrait else max(0.36, min(0.64, orig_x_ctr))
                    px_pos = max(0, min(cw - rw, int(round(cw * x_keep_ctr - rw / 2))))
                    py_pos = max(0, ch - rh)
                    canvas.paste(patch.resize((rw, rh), PIL_LANCZOS), (px_pos, py_pos))
                    bbox = (px_pos, py_pos, px_pos + rw, ch)
                else:
                    raw_pose_scale = str(sh.get("pose_raw_scale") or "").strip().upper()
                    bh_full = max(1, ymax - ymin + 1)
                    if (
                        eff_scale == "CHEST_HALF"
                        and raw_pose_scale == "FULL_BODY"
                        and not bleed_bottom
                        and (bh_full / max(1, p_im.height)) >= 0.50
                    ):
                        crop_y0 = ymin
                        crop_y1 = max(crop_y0 + 16, min(ymax + 1, ymin + int(round(bh_full * 0.55))))
                        sub_mask = pg[crop_y0:crop_y1, xmin : xmax + 1] < 210
                        s_xs = np.where(sub_mask.any(axis=0))[0]
                        cx0 = xmin + (int(s_xs.min()) if len(s_xs) > 0 else 0)
                        cx1 = xmin + (int(s_xs.max()) + 1 if len(s_xs) > 0 else (xmax - xmin + 1))
                        patch = purified_pose.crop((cx0, crop_y0, cx1, crop_y1))
                        if "全身骨架自动裁切胸腰半身段" not in guards:
                            guards.append("全身骨架自动裁切胸腰半身段")
                    elif (
                        eff_scale == "THREE_QUARTER"
                        and raw_pose_scale == "FULL_BODY"
                        and not bleed_bottom
                        and (bh_full / max(1, p_im.height)) >= 0.55
                    ):
                        crop_y0 = ymin
                        crop_y1 = max(crop_y0 + 16, min(ymax + 1, ymin + int(round(bh_full * 0.76))))
                        sub_mask = pg[crop_y0:crop_y1, xmin : xmax + 1] < 210
                        s_xs = np.where(sub_mask.any(axis=0))[0]
                        cx0 = xmin + (int(s_xs.min()) if len(s_xs) > 0 else 0)
                        cx1 = xmin + (int(s_xs.max()) + 1 if len(s_xs) > 0 else (xmax - xmin + 1))
                        patch = purified_pose.crop((cx0, crop_y0, cx1, crop_y1))
                        if "全身骨架自动裁切七分身段" not in guards:
                            guards.append("全身骨架自动裁切七分身段")
                    else:
                        patch = purified_pose.crop((xmin, ymin, xmax + 1, ymax + 1))
                    if is_half_portrait:
                        t_h_ratio = 0.60
                        y_bot = 0.90
                    elif eff_scale == "SEATED_FULL":
                        t_h_ratio = 0.56
                        y_bot = max(0.84, min(0.93, floor_y_norm + 0.06))
                    else:
                        t_h_ratio = 0.68 if shot_bzone == "lower_body" else 0.64
                        y_bot = max(0.89, min(0.95, floor_y_norm + 0.05))
                        if f"双脚落位y_bot={y_bot:.2f}>=floor_y({floor_y_norm:.2f})" not in guards:
                            guards.append(f"双脚落位y_bot={y_bot:.2f}>=floor_y({floor_y_norm:.2f})")
                    x_ctr = max(0.38, min(0.62, orig_x_ctr)) if is_half_portrait else max(0.36, min(0.64, orig_x_ctr))
                    sc = (ch * t_h_ratio) / max(1, patch.height)
                    rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    if rw > int(cw * 0.78):
                        sc = (cw * 0.78) / max(1, patch.width)
                        rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
                    px_pos = max(0, min(cw - rw, int(round(cw * x_ctr - rw / 2))))
                    py_pos = max(int(ch * 0.06), min(ch - rh, int(round(ch * y_bot - rh))))
                    canvas.paste(patch.resize((rw, rh), PIL_LANCZOS), (px_pos, py_pos))
                    bbox = (px_pos, py_pos, px_pos + rw, py_pos + rh)

                # 保留加深前的原始细腻灰度线稿供取景器 AR 磨砂白单线引导使用，同时为 @图2 生成 #121212 抗锯齿高清动作线稿
                pose_gray_raw = canvas.convert("L")
                pose_gray_arr = np.array(pose_gray_raw)
                if (
                    pre_pose
                    and float((pose_gray_arr < 210).mean()) > 0.006
                    and float(((pose_gray_arr >= 210) & (pose_gray_arr < 252)).mean()) < 0.003
                ):
                    canvas = Image.fromarray(np.stack([pose_gray_arr, pose_gray_arr, pose_gray_arr], axis=-1))
                else:
                    canvas = _photo_enhance_pose_wireframe(pose_gray_raw, scale_hint=sc)

            # 3) 渲染原生全屏手机相机取景器 HUD（768x1664，三段式零遮挡 3:4 取景窗 + 2x 超采样图标）
            vf_img = _render_native_phone_viewfinder(
                zoomed_scene,
                pose_gray_raw,
                zoom_factor=str(sh.get("zoom_factor") or "1x"),
                focal_equiv=str(sh.get("focal_equiv") or "26mm f/2.8"),
                shot_scale=eff_scale,
                is_object_shot=is_object_shot,
                has_zh_font=has_zh_font,
            )
            out_scene = compose_out_dir / f"shot_{shot_idx:02d}_scene.png"
            out_vf = compose_out_dir / f"shot_{shot_idx:02d}_viewfinder_v2.jpg"
            zoomed_scene.save(out_scene, format="PNG")
            vf_img.save(out_vf, format="JPEG", quality=90, subsampling=0, optimize=True)
            if canvas is not None:
                out_pose = compose_out_dir / f"shot_{shot_idx:02d}_pose.png"
                canvas.save(out_pose, format="PNG")
                sh["recomposed_pose_path"] = str(out_pose)
            else:
                sh["recomposed_pose_path"] = ""

            sh["anti_defect_guards"] = guards
            sh["zoomed_env_path"] = str(out_scene)
            sh["viewfinder_path"] = str(out_vf)
        except Exception as exc:
            warnings.append(f"shot_{shot_idx:02d} 合成取景器异常: {exc}")
            continue
    return warnings


def _build_pure_chinese_shot_prompt(
    sku_name: str,
    prod_mode: str,
    body_zone: str,
    effective_scale: str,
    shot_idx: int,
    shot_label: str,
    adapted_desc: str,
    head_and_gaze: str,
    action_and_hands: str,
    persona: dict[str, Any],
    include_persona_ref: bool,
    zone_outfit_clause: str,
    env_desc_cn: str,
    cam_light_cn: str,
    depth_cn: str,
    mat_de_slop_cn: str,
    has_back: bool,
    forbidden_parts: list[str],
    lighting_style: str,
    angle_cn: str = "平视至微仰 6°",
) -> str:
    """生成 100% 纯中文（零英文字母、零参考标签、零十六进制色码）精炼五段式直出提示词。"""
    scale_map = {
        "HEAD_CLOSEUP": "头肩近景大特写",
        "CHEST_HALF": "胸腰半身中近景",
        "THREE_QUARTER": "七分身中景抓拍",
        "FULL_BODY": "全身远景比例抓拍",
        "SEATED_FULL": "实景坐姿全身抓拍",
        "LOW_ANGLE_SHOE": "贴地低机位双脚特写",
        "HAND_DETAIL": "手部近景细节特写",
        "MACRO_DETAIL": "局部质感近摄微距",
        "OBJ_HERO": "桌面开箱主视角中景",
        "OBJ_HAND": "单手握持实测近景",
        "OBJ_SIDE45": "四十五度侧角挂载中景",
        "OBJ_MACRO": "超近景局部微距",
    }
    scale_cn = scale_map.get(effective_scale, "实拍中景")
    if lighting_style == "night_flash":
        light_tone_cn = "夜间左上侧单盏硬光直射，纯黑夜空背景，地面投影锐利分明"
    elif lighting_style == "blue_hour_flash":
        light_tone_cn = "蓝调暮色天光配左前侧柔和闪光补亮，环境微压暗一档"
    else:
        light_tone_cn = cam_light_cn

    if prod_mode == "wearable":
        if include_persona_ref:
            app_raw = str(persona.get("distilled_appearance_cn") or "").strip() or f"{persona.get('face_bone', '')}，{persona.get('hair', '')}"
            app_cn = _compact_cn(_strip_english_and_tags_for_pure_cn(app_raw).replace("\n", "，"), 34)
            person_seg = f"{persona.get('gender', '男')}性东亚素人（{persona.get('age', '')}，{app_cn}，无墨镜无口罩），{head_and_gaze}，神态松弛自然"
        else:
            person_seg = "局部材质与手部交互近景特写（画面仅框选细节与手部，不摄入头脸）"
    else:
        person_seg = "以户外器物为主视觉中心，无人物肖像入镜"

    outfit_cn = _strip_english_and_tags_for_pure_cn(zone_outfit_clause)
    clean_sku = _strip_english_and_tags_for_pure_cn(sku_name) or "核心商品"
    back_guard_cn = "仅从正面、四十五度前斜侧或正侧面拍摄，严禁背影与背面" if not has_back else "忠于商品实物结构"
    forb_cn = "；".join(_strip_english_and_tags_for_pure_cn(x) for x in forbidden_parts if x)

    if effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP"):
        lens_cn = f"{angle_cn}，五十毫米大光圈二点二适度光学背景虚化，主体轮廓与领口纹理锐利"
    elif effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND"):
        lens_cn = f"{angle_cn}，六十五毫米近摄微距，局部纹理锐利、背景柔和虚化"
    else:
        lens_cn = f"{angle_cn}，二十六毫米广角光圈四点零三分构图，保留自然呼吸留白与地面纵深"

    segments = [
        f"三比四竖版满画幅真实生活实拍照片，{scale_cn}，{_strip_english_and_tags_for_pure_cn(shot_label)}，单张成图禁拼图白边",
        f"主体与姿态：{person_seg}，呈现核心单品【{clean_sku}】；动作：{_strip_english_and_tags_for_pure_cn(action_and_hands)}；构图：{_strip_english_and_tags_for_pure_cn(adapted_desc)}",
        f"穿搭与材质：{outfit_cn}；{_strip_english_and_tags_for_pure_cn(mat_de_slop_cn)}",
        f"实景与机位：置于{_strip_english_and_tags_for_pure_cn(env_desc_cn)}，{lens_cn}",
        f"光影质感：{_strip_english_and_tags_for_pure_cn(light_tone_cn)}，保留真实日光与树荫光比反差及下颌衣褶自然阴影（拒绝影楼平光补亮与磨皮蜡像感），边缘自然接收环境反射色溢，保留手机感光元件原生微颗粒与素颜毛孔，{back_guard_cn}" + (f"，{forb_cn}" if forb_cn else ""),
    ]
    return _strip_english_and_tags_for_pure_cn("；".join(segments) + "。")


def _compile_single_shot_prompt_cn(
    *,
    sku_name: str,
    prod_mode: str,
    body_zone: str,
    shot_idx: int,
    effective_scale: str,
    adapted_sh: dict[str, Any],
    matched_pose: Optional[dict[str, Any]],
    shot_env: Optional[dict[str, Any]],
    garment_profile: Optional[dict[str, Any]],
    persona: dict[str, Any],
    archetype: dict[str, Any],
    color_rule: dict[str, Any],
    shot_cam_rule: dict[str, Any],
    active_lighting: dict[str, Any],
    include_persona_ref: bool,
    use_visual_assets: bool,
    persona_has_file: bool,
    attach_pose: bool,
    attach_env: bool,
    has_back: bool,
    lighting_style: str,
    env_visual_facts: str,
    mat_de_slop_cn: str,
    depollution_header: str,
    dir_clause: str,
    wear_state_lock: str,
    zone_outfit_clause: str,
    age_pose_guard: str,
    extra_rules_block: str,
    shot1_anchor: bool = False,
    product_visual_facts: str = "",
    absent_facts: Optional[list[str]] = None,
    logo_lock_short: str = "",
    allow_uniform_backpack: bool = False,
    has_visible_logo: Optional[bool] = None,
    post_locked_accessories: Optional[dict[str, Any]] = None,
    allow_face_occluding_props: bool = False,
    effective_gender: str = "",
    seed_int: int = 0,
    slot_idx: int = 0,
    assigned_gaze_slot: str = "",
    used_gazes: Optional[set[str]] = None,
    used_actions: Optional[set[str]] = None,
    orientation_cue: str = "",
) -> dict[str, Any]:
    """编译单张 3:4 实拍分镜 Prompt（v4.2.0：5 段直白清晰、零内部矛盾、340~540 字纯视觉摄影指令）。"""
    attach_persona = (
        include_persona_ref
        and prod_mode == "wearable"
        and ((use_visual_assets and persona_has_file) or shot1_anchor)
    )
    ref_roles: list[str] = ["multiview"]
    if attach_persona:
        ref_roles.append("persona")
    if attach_pose:
        ref_roles.append("pose")
    if attach_env:
        ref_roles.append("env")

    pic_map = {role: f"<Picture {i}>" for i, role in enumerate(ref_roles, 1)}
    ord_map = {role: f"第{i}张参考图（<Picture {i}>）" for i, role in enumerate(ref_roles, 1)}

    no_zipper = (not bool((garment_profile or {}).get("has_zipper", True))) and body_zone == "upper_body" and prod_mode == "wearable"
    env_has_seating = bool(shot_env.get("has_seating")) if (attach_env and shot_env is not None) else True
    env_has_bench = bool(shot_env.get("has_bench")) if (attach_env and shot_env is not None) else True
    head_and_gaze, action_and_hands, adapted_desc, seat_guard_clause, shot_label_out, view_ref_out = _build_shot_gaze_and_action(
        shot_idx=shot_idx,
        body_zone=body_zone,
        prod_mode=prod_mode,
        effective_scale=effective_scale,
        include_persona_ref=include_persona_ref,
        adapted_sh=adapted_sh,
        matched_pose=matched_pose,
        garment_profile=garment_profile,
        shot_env=shot_env,
        attach_env=attach_env,
        env_pic_ref=pic_map.get("env", ""),
        attach_pose=attach_pose,
        pose_pic_ref=pic_map.get("pose", ""),
        seed_int=seed_int,
        slot_idx=slot_idx,
        assigned_gaze_slot=assigned_gaze_slot,
        used_gazes=used_gazes,
        used_actions=used_actions,
        orientation_cue=orientation_cue,
    )

    # 1) 第1段：任务、多参绑定与外观真值（无任何多格/4图触发词）
    sku_short = _clean_sku_display_name_for_image_prompt(sku_name, 18, body_zone=body_zone)
    pv_fact = _sanitize_product_visual_facts(product_visual_facts)
    if not pv_fact and "【看图核实外观细节】：" in depollution_header:
        m_pv = re.search(r"【看图核实外观细节】：([^；]+)", depollution_header)
        if m_pv:
            pv_fact = _sanitize_product_visual_facts(m_pv.group(1).strip())
    pv_short = _compact_cn(pv_fact, 36) if pv_fact else ""
    pv_str = f"外观{pv_short}" if pv_short else ""
    no_back_str = "has_back=false禁背面" if not has_back else ""
    abs_list = [str(x).strip() for x in (absent_facts or []) if str(x).strip()]
    abs_str = f"无{'、'.join(abs_list)}" if abs_list else ""
    meta_notes = "，".join(x for x in (pv_str, logo_lock_short, no_back_str, abs_str) if x)
    meta_part = f"({meta_notes})" if meta_notes else ""

    ref_parts: list[str] = [
        f"{ord_map['multiview']}锁【{sku_short}】{meta_part}"
    ]
    if "persona" in pic_map:
        if shot1_anchor:
            ref_parts.append(
                f"{ord_map['persona']}仅提头肩五官发丝，禁沿用姿势景别背景"
            )
        else:
            ref_parts.append(
                f"{ord_map['persona']}仅提五官骨相与发丝用于自然转头，禁纯白棚底，严禁复制 {pic_map['persona']} 设定板上的基础素色T恤"
            )
    if "pose" in pic_map and matched_pose is not None:
        if prod_mode == "object":
            ref_parts.append(
                f"{ord_map['pose']}参考构图比例，严禁抄袭 {pic_map['pose']} 中通用占位体块的外轮廓形状"
            )
        else:
            ref_parts.append(f"{ord_map['pose']}仅作动作走势与站位重心软参考(禁水平镜像翻转，随实拍自然舒展，不画黑线，禁木偶僵硬感)")
    if "env" in pic_map and shot_env is not None:
        env_title = _compact_cn(_clean_env_title(_clean_corpus_meta_noise(str(shot_env.get("title") or ""))) or "实景", 9)
        v_idx = int(shot_env.get("view_index") or 1)
        ev_short = _compact_cn(str(env_visual_facts or "").strip(), 28)
        env_desc_tag = f"{ev_short}·V{v_idx}" if ev_short else f"{env_title}·V{v_idx}"
        ref_parts.append(
            f"{ord_map['env']}为实景({env_desc_tag})踏原地面"
        )
    para1 = (
        f"3:4单幅满屏实拍成片（{shot_label_out}），禁拼图白边。"
        + "；".join(ref_parts) + "。"
    )

    # 2) 第2段：主体人物/器物、眼神动作、结构与穿搭锁（正面单帧指令，绝无“全篇4图”触发词）
    shot_acc_info = _resolve_shot_acc_bundle(
        matched_pose,
        shot_env,
        body_zone,
        prod_mode,
        effective_scale,
        mode="single",
        allow_uniform_backpack=allow_uniform_backpack,
        post_locked_accessories=post_locked_accessories,
        allow_face_occluding_props=allow_face_occluding_props,
        sku_name=sku_name,
    )
    effective_allow_bag = bool(allow_uniform_backpack or ((post_locked_accessories or {}).get("has_bag")))
    compact_outfit = _build_compact_companion_outfit(
        body_zone,
        color_rule,
        seed_int=0,
        slot_idx=0,
        allow_uniform_backpack=effective_allow_bag,
        effective_gender=effective_gender,
    )
    shot_acc_compact = str(shot_acc_info.get("compact_clause") or "").strip()
    if shot_acc_compact and include_persona_ref and prod_mode == "wearable":
        compact_outfit = f"{compact_outfit}，{shot_acc_compact}"
    if zone_outfit_clause and "严禁双手插兜" in zone_outfit_clause and "严禁双手插兜" not in compact_outfit:
        compact_outfit += "，严禁双手插兜"
    pose_raw_scale = str((matched_pose or {}).get("shot_scale") or "").strip().upper()
    cross_scale_headless = (
        prod_mode == "wearable"
        and effective_scale in ("MACRO_DETAIL", "HAND_DETAIL")
        and pose_raw_scale not in HEADLESS_SHOT_SCALES
    )
    cross_scale_half_from_full = (
        prod_mode == "wearable"
        and effective_scale in ("CHEST_HALF", "THREE_QUARTER")
        and pose_raw_scale in ("FULL_BODY", "SEATED_FULL")
        and pose_raw_scale != effective_scale
    )
    cross_scale_object = (
        prod_mode == "object"
        and bool(pose_raw_scale)
        and pose_raw_scale != effective_scale
    )
    pose_act_core = _sanitize_zip_and_seat_text(
        str((matched_pose or {}).get("action_prompt_cn") or ""),
        no_zipper=no_zipper,
        env_has_seating=env_has_seating,
        env_has_bench=env_has_bench,
    )
    pose_hand_core = _sanitize_zip_and_seat_text(
        str((matched_pose or {}).get("hand_gesture") or ""),
        no_zipper=no_zipper,
        env_has_seating=env_has_seating,
        env_has_bench=env_has_bench,
    )
    if cross_scale_headless or cross_scale_half_from_full or cross_scale_object:
        act_core = action_and_hands
    else:
        act_core = pose_act_core if (attach_pose and pose_act_core) else action_and_hands
        if attach_pose and pose_act_core and pose_hand_core and pose_hand_core not in ("无", "自然微屈") and pose_hand_core not in act_core:
            act_core = f"{act_core}({pose_hand_core})"
    act_short = _compact_cn(act_core, 20)
    desc_limit = 32 if (not include_persona_ref or prod_mode == "object") else 22
    desc_short = _compact_cn(adapted_desc, desc_limit)
    if act_short and desc_short and (act_short in desc_short or desc_short in act_short):
        act_desc_clause = desc_short if len(desc_short) >= len(act_short) else act_short
    elif body_zone in ("headwear", "object") or (prod_mode == "wearable" and not include_persona_ref):
        act_desc_clause = f"{act_short}，{desc_short}" if (act_short and desc_short) else (act_short or desc_short)
    else:
        act_desc_clause = act_short or desc_short

    if prod_mode == "wearable":
        profile = garment_profile or {}
        if body_zone == "upper_body" and profile.get("has_zipper"):
            wear_core = "连帽垂后门襟微调" if profile.get("has_hood") else "门襟顺线稿微调"
        elif body_zone == "upper_body":
            wear_core = "领口胸标一致" if has_visible_logo is True else "领口版型与前幅一致"
        else:
            wear_core = "版型穿戴一致"
        wear_short = f"穿法：{wear_core}"

        if include_persona_ref:
            p_title = str(persona.get("title") or "").strip()
            p_head = _compact_cn(p_title, 9) if p_title else f"{persona.get('age', '')}{persona.get('gender', '男')}性"
            age_guard_short = "严禁比耶" if age_pose_guard else ""
            gaze_compact = _compact_cn(head_and_gaze, 36)
            micro_expr_short = _compact_cn(str((matched_pose or {}).get("candid_micro_expr_cn") or ""), 22)
            if micro_expr_short and micro_expr_short not in gaze_compact:
                gaze_compact = f"{gaze_compact}({micro_expr_short})"
            para2 = (
                f"模特：{p_head}，{gaze_compact}"
                + (f"，{age_guard_short}" if age_guard_short else "")
                + f"；{act_desc_clause}；{wear_short}，{compact_outfit}。"
            )
        else:
            para2 = f"局部细节特写（聚焦主体材质与手部，头部居画幅外）：{act_desc_clause}；{wear_short}。"
    else:
        para2 = f"器物实拍：{act_desc_clause}；{compact_outfit}。"

    # 3) 第3段：材质微质感、实景描述与禁区红线
    is_indoor_env = bool(shot_env.get("is_indoor")) if (attach_env and shot_env is not None) else ("居家" in str(archetype.get("scene_desc") or ""))
    if attach_env and shot_env is not None:
        env_p = str(shot_env.get("env_prompt_cn") or "实景空镜").strip()
        pure_env_desc_cn = env_p
    else:
        env_p = f"{archetype['scene_desc']}"
        pure_env_desc_cn = env_p

    forb_parts: list[str] = []
    if no_zipper:
        forb_parts.append("套头无拉链，严禁出现拉高防风立领或捏拉链，严禁虚构拉链五金")
    if seat_guard_clause:
        forb_parts.append(seat_guard_clause)
    if adapted_sh.get("forbidden") and not (prod_mode == "wearable" and shot_idx == 4 and include_persona_ref) and not seat_guard_clause:
        forb_parts.append(_compact_cn(str(adapted_sh["forbidden"]), 14))
    forb_str = f"；{'；'.join(forb_parts)}" if forb_parts else ""
    mat_short = _compact_cn(mat_de_slop_cn, 24) if mat_de_slop_cn else "面料纹理清晰"
    env_short = _compact_cn(env_p, 15)
    scale_short = _compact_cn(str((matched_pose or {}).get("scale_anchor_cn") or ""), 20)
    scale_part = f"；{scale_short}" if scale_short else ""
    para3 = f"材质实景：{mat_short}；{env_short}{scale_part}{forb_str}。"

    # 4) 第4段：机位仰俯角（pitch:* 覆盖默认平视微仰 6°）、焦段与景深节奏
    pose_pitch = _extract_camera_pitch(matched_pose)
    if pose_pitch == "low_angle_up":
        angle_cn = "蹲低广角仰拍 15°~22°"
    elif pose_pitch == "high_angle_down":
        angle_cn = "高处微俯拍 15°~25°"
    elif effective_scale == "LOW_ANGLE_SHOE":
        angle_cn = "贴地低机位微俯斜拍"
    elif effective_scale in ("MACRO_DETAIL", "OBJ_MACRO", "HAND_DETAIL", "OBJ_HAND"):
        angle_cn = "贴近局部45°平拍"
    elif effective_scale == "CHEST_HALF":
        angle_cn = "平视微斜15°"
    else:
        angle_cn = "平视至微仰 6°"

    pose_comp_raw = _neutralize_legacy_outdoor_rule_text(
        str((matched_pose or {}).get("composition_cn") or "").strip(),
        is_indoor=is_indoor_env,
    ) if attach_pose else ""
    cam_comp_raw = _neutralize_legacy_outdoor_rule_text(
        str((shot_cam_rule or {}).get("composition_rule") or (shot_cam_rule or {}).get("framing_rule") or "").strip(),
        is_indoor=is_indoor_env,
    )
    comp_short = _compact_cn(pose_comp_raw, 24) if pose_comp_raw else _compact_cn(cam_comp_raw, 18)

    if effective_scale == "HEAD_CLOSEUP":
        focal_dof = f"50mm f/2.2 适度虚化，{comp_short or '帽冠眉眼锐利'}"
    elif effective_scale == "CHEST_HALF":
        if body_zone == "upper_body":
            prof = garment_profile or {}
            has_stand_collar = bool(prof.get("has_zipper")) or ("立领" in str(prof.get("collar_type") or ""))
            if has_stand_collar and has_visible_logo is True:
                focal_dof = f"50mm f/2.2 适度虚化，{comp_short or '立领胸标锐利'}"
            elif has_visible_logo is True:
                focal_dof = f"50mm f/2.2 适度虚化，{comp_short or '领口胸标锐利'}"
            else:
                focal_dof = f"50mm f/2.2 适度虚化，{comp_short or '领口织纹与前幅剪裁锐利'}"
        else:
            focal_dof = f"50mm f/2.2 适度虚化，{comp_short or '主体轮廓锐利'}"
    elif effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND"):
        focal_dof = f"65mm f/2.8 近摄微距，{comp_short or '细节锐利'}"
    elif shot_idx == 1 and body_zone == "upper_body" and effective_scale == "FULL_BODY":
        comp_body = _compact_cn(pose_comp_raw, 24) if pose_comp_raw else "三分构图，头顶上方留白约30%，露裤鞋"
        focal_dof = f"26mm f/4.0 {comp_body}，远景清晰"
    else:
        comp_body = comp_short or "三分构图"
        focal_dof = f"26mm f/4.0 {comp_body}，前景微虚远景清晰"
    para4 = f"机位：{angle_cn}，{focal_dof}。"

    # 5) 第5段：真实光影、Ambient Color Spill 与 CMOS 原片质感
    l_title = _clean_corpus_meta_noise(str(active_lighting.get("title") or ("室内柔和自然窗光" if is_indoor_env else "户外自然天光"))) or ("室内柔和自然窗光" if is_indoor_env else "户外自然天光")
    l_temp = str(active_lighting.get("color_temp") or "").strip()
    l_head = f"{l_title}({l_temp})" if (l_temp and l_temp not in l_title) else l_title
    if lighting_style == "night_flash":
        light_brief = "夜间单盏侧硬光，投影清晰"
    elif lighting_style == "blue_hour_flash":
        light_brief = "蓝调暮色天光配柔和前侧闪光"
    else:
        light_brief = _compact_cn(l_head, 14)

    phy_short = _compact_cn(str((matched_pose or {}).get("contact_physics_cn") or ""), 18)
    shadow_lbl = f"接触阴影({phy_short})" if phy_short else "接触阴影"
    if prod_mode == "wearable":
        contrast_phrase = "保留真实室内窗光/明暗反差(禁影楼平光磨皮)" if is_indoor_env else "保留真实日光/树荫光比反差(禁影楼平光磨皮)"
        para5 = (
            f"光影：{light_brief}，{contrast_phrase}，"
            f"带环境色溢(Ambient Color Spill)与{shadow_lbl}，CMOS颗粒。"
        )
    else:
        para5 = (
            f"光影：{light_brief}，底座留{shadow_lbl}，"
            "带环境色溢(Ambient Color Spill)，CMOS颗粒。"
        )

    paragraphs = [para1, para2, para3, para4, para5]
    prompt_text = "\n".join(paragraphs)
    if extra_rules_block and extra_rules_block.strip():
        extra_clean = _compact_cn(extra_rules_block.strip(), 32)
        if len(prompt_text) + len(extra_clean) + 2 <= 540:
            prompt_text = f"{prompt_text}\n{extra_clean}"

    # 极端长输入（4图+看图事实+长商品名）无损分级瘦身，确保单镜严格落在 340~540 字区间
    if len(prompt_text) > 540 and scale_part:
        para3 = para3.replace(scale_part, "", 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and phy_short:
        para5 = para5.replace(shadow_lbl, "接触阴影", 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and include_persona_ref and "micro_expr_short" in locals() and micro_expr_short:
        para2 = para2.replace(f"({micro_expr_short})", "", 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and str(env_visual_facts or "").strip() and env_short:
        para3 = f"材质实景：{mat_short}{forb_str}。"
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and l_temp and light_brief != l_temp and lighting_style == "jd_daylight":
        para5 = para5.replace(f"光影：{light_brief}", f"光影：{l_temp}", 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and body_zone not in ("headwear", "object") and prod_mode == "wearable" and include_persona_ref and len(act_desc_clause) > 14:
        short_act = _compact_cn(act_desc_clause, 14)
        para2 = para2.replace(f"；{act_desc_clause}；", f"；{short_act}；", 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540:
        para2 = para2.replace("可搭单侧肩带", "")
        if comp_short and comp_short in para4:
            para4 = para4.replace(comp_short, "三分构图", 1)
        para4 = para4.replace("，人占50%露裤鞋，远景清晰", "，露裤鞋")
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and logo_lock_short.startswith("固有标(") and len(logo_lock_short) > 28:
        inner_ld = logo_lock_short[len("固有标("):].rsplit(")1:1保真", 1)[0]
        compact_logo_short = f"固有标({_compact_cn(inner_ld, 24)})1:1保真"
        para1 = para1.replace(logo_lock_short, compact_logo_short, 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540:
        para2 = para2.replace("禁叠穿外套且", "").replace("零背包肩带，", "")
        prompt_text = "\n".join([para1, para2, para3, para4, para5])
    if len(prompt_text) > 540 and shot_acc_compact and f"，{shot_acc_compact}" in para2:
        short_acc = _compact_cn(shot_acc_compact, 8)
        para2 = para2.replace(f"，{shot_acc_compact}", (f"，{short_acc}" if short_acc else ""), 1)
        prompt_text = "\n".join([para1, para2, para3, para4, para5])

    depth_clause = _depth_layers_clause(effective_scale, prod_mode, is_indoor_env)
    clean_prompt_cn = _build_pure_chinese_shot_prompt(
        sku_name=sku_name,
        prod_mode=prod_mode,
        body_zone=body_zone,
        effective_scale=effective_scale,
        shot_idx=shot_idx,
        shot_label=shot_label_out,
        adapted_desc=adapted_desc,
        head_and_gaze=head_and_gaze,
        action_and_hands=action_and_hands,
        persona=persona,
        include_persona_ref=include_persona_ref,
        zone_outfit_clause=compact_outfit,
        env_desc_cn=pure_env_desc_cn,
        cam_light_cn=light_brief,
        depth_cn=depth_clause,
        mat_de_slop_cn=mat_short,
        has_back=has_back,
        forbidden_parts=forb_parts,
        lighting_style=lighting_style,
        angle_cn=angle_cn,
    )

    return {
        "prompt": prompt_text,
        "clean_prompt_cn": clean_prompt_cn,
        "ref_roles": ref_roles,
        "shot_label_out": shot_label_out,
        "head_and_gaze": head_and_gaze,
        "action_and_hands": action_and_hands,
    }


def _safe_adult_age_cn(raw_age: Any, default_age: str = "24岁") -> str:
    """确保送入生图提示词的年龄恒为成年 >=18岁，防止触及海外生图模型儿童安全拦截。"""
    s = str(raw_age or "").strip()
    m = re.search(r"(\d+)", s)
    if m:
        num = int(m.group(1))
        if num < 18:
            return "20岁"
        return f"{num}岁"
    return default_age


def _compile_live_shot_prompt(
    *,
    sku_name: str,
    prod_mode: str,
    body_zone: str,
    shot_idx: int,
    effective_scale: str,
    shot_label: str,
    matched_pose: Optional[dict[str, Any]],
    shot_env: Optional[dict[str, Any]],
    garment_profile: Optional[dict[str, Any]],
    persona: dict[str, Any],
    color_rule: dict[str, Any],
    active_lighting: dict[str, Any],
    include_persona_ref: bool,
    attach_pose: bool,
    attach_env: bool,
    has_back: bool,
    lighting_style: str,
    env_visual_facts: str,
    mat_de_slop_cn: str,
    product_visual_facts: str,
    head_and_gaze: str,
    action_and_hands: str,
    use_live_anchor: bool,
    seed_int: int = 0,
    slot_idx: int = 0,
    logo_lock_header: str = "",
    post_locked_accessories: Optional[dict[str, Any]] = None,
    allow_face_occluding_props: bool = False,
    effective_gender: str = "",
) -> str:
    """编译自然手机纪实摄影 De-Slop 提示词（零工程黑话、零比例冲突、分室内外与全部位适配以及物理落地光影）。"""
    clean_sku = _clean_sku_display_name_for_image_prompt(sku_name, 18, body_zone=body_zone)
    raw_pv_fact = _sanitize_product_visual_facts(product_visual_facts)
    if raw_pv_fact:
        raw_pv_fact = re.sub(r"【[^】]*】|【[^】]*$", "", raw_pv_fact).strip()
    pv_fact = _compact_cn(raw_pv_fact, 46)
    is_closeup_or_half = effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP", "HAND_DETAIL", "MACRO_DETAIL", "OBJ_MACRO", "OBJ_HAND")
    is_indoor_env = bool((shot_env or {}).get("is_indoor")) if (attach_env and shot_env is not None) else ("居家" in str((shot_env or {}).get("env_prompt_cn") or ""))
    scene_scope = "室内日常" if is_indoor_env else "户外日常"
    ev_fact = _compact_cn(
        str(env_visual_facts or "").strip()
        or str((shot_env or {}).get("env_prompt_cn") or "").strip()
        or _clean_env_title(str((shot_env or {}).get("title") or "")),
        38,
    )

    # 1) 相机焦段与画面占比描述（与重排线稿真实占比 100% 对齐）
    pose_pitch = _extract_camera_pitch(matched_pose)
    if pose_pitch == "low_angle_up":
        angle_str = "微仰角手机抓拍"
    elif pose_pitch == "high_angle_down":
        angle_str = "朋友自然平视微俯抓拍"
    else:
        angle_str = "朋友平视自然抓拍"

    anchor_zh_map = {
        "left_third": "左三分偏轴位置",
        "right_third": "右三分偏轴位置",
        "lower_center": "下三分低机位重心",
        "center": "三分居中平衡位置",
    }
    has_measured_pose = bool(
        attach_pose
        and isinstance(matched_pose, dict)
        and matched_pose.get("subject_height_ratio") is not None
        and float(matched_pose.get("subject_height_ratio") or 0.0) > 0
    )
    if has_measured_pose:
        assert matched_pose is not None
        m_anchor = anchor_zh_map.get(str(matched_pose.get("thirds_anchor") or "").lower(), "三分线附近")
        m_hpct = int(round(float(matched_pose.get("subject_height_ratio") or 0.58) * 100))
        m_tpct = int(round(float(matched_pose.get("headroom_ratio") or 0.26) * 100))
        measured_pose_framing = f"主体落在{m_anchor}，占画幅高度约 {m_hpct}%，顶部留白约 {m_tpct}%"
    else:
        measured_pose_framing = ""

    if effective_scale in ("CHEST_HALF", "HEAD_CLOSEUP"):
        cam_lead = f"一张真实的手机 2x 人像长焦（等效 50mm f/2.2）3:4 竖版{scene_scope}半身抓拍照片（{shot_label}）"
        bg_blur_desc = "室内墙面门窗景物呈现自然浅景深光学虚化" if is_indoor_env else "背景树林建筑呈现自然浅景深光学虚化"
        framing_clause = f"{measured_pose_framing or '人物置于画面中偏三分位置，占画幅高度约 63%，头顶保留约 37% 呼吸留白'}，主体锐利而{bg_blur_desc}"
    elif effective_scale == "THREE_QUARTER":
        cam_lead = f"一张真实的手机 1.5x 人文焦段（等效 35mm f/2.2）3:4 竖版{scene_scope}抓拍照片（{shot_label}）"
        framing_clause = f"{measured_pose_framing or '人物置于三分线附近，占画幅高度约 74%，头顶保留约 26% 自然留白'}，视线侧留出呼吸空间"
    elif effective_scale == "SEATED_FULL":
        cam_lead = f"一张真实的手机 1.2x（等效 30mm f/2.8）3:4 竖版{scene_scope}坐姿抓拍照片（{shot_label}）"
        seat_surface = "参考室内场景既有的沙发、木椅或台阶上" if is_indoor_env else "参考空镜既有的石砌花坛或台阶上"
        framing_clause = f"人物落座在{seat_surface}，{measured_pose_framing or '占画幅高度约 54%，头顶留白约 30%'}，双鞋自然垂落并有清晰接地位置"
    elif effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND"):
        cam_lead = f"一张真实的手机 2.5x 近摄微距（等效 60mm f/2.2）3:4 竖版局部质感实拍照片（{shot_label}）"
        if prod_mode == "object":
            framing_clause = (f"{measured_pose_framing}，" if measured_pose_framing else "") + "贴近展现商品外壳材质肌理、开关接口工艺与正面标识文字细节，背景自然虚化"
        else:
            framing_clause = (f"{measured_pose_framing}，" if measured_pose_framing else "") + "贴近展现局部面料织纹、走线工艺与结构五金细节，仅入镜手腕或局部主体，背景自然虚化"
    else:
        cam_lead = f"一张真实的手机 1x 主摄（等效 26mm f/4.0）3:4 竖版{scene_scope}全身抓拍照片（{shot_label}）"
        framing_clause = f"{measured_pose_framing or '人物落位在画面三分线附近，占画幅高度约 50%，头顶上方保留约 30% 呼吸留白'}，完整露出长裤与双鞋"

    # 2) 多参考图自然角色绑定（不堆砌否定词与工程编码）
    roles = ["multiview"]
    if use_live_anchor and prod_mode == "wearable" and include_persona_ref:
        roles.append("anchor")
    if attach_pose:
        roles.append("pose")
    if attach_env:
        roles.append("env")

    bind_parts: list[str] = []
    anchor_pic_idx = 2
    for idx_r, role in enumerate(roles, 1):
        if role == "multiview":
            detail_hint = f"（{pv_fact}）" if pv_fact else ""
            logo_guard = f"；{logo_lock_header.rstrip('；')}" if logo_lock_header else ""
            if prod_mode == "object":
                bind_verb = "1:1 真实立体还原于画面中"
            elif body_zone == "footwear":
                bind_verb = "完整立体地穿在人物双脚上"
            elif body_zone == "headwear":
                bind_verb = "自然贴合地戴在人物头上"
            elif body_zone == "handwear":
                bind_verb = "自然贴合地戴在人物双手上"
            elif body_zone == "lower_body":
                bind_verb = "合身利落地穿在人物下身"
            elif body_zone == "bag":
                bind_verb = "自然舒适地背负或手提在人物身侧（包身图案与文字仅保留在包体本身，绝不印到衣服上）"
            else:
                bind_verb = "完整立体地穿在人物身上"
            bind_parts.append(f"将第{idx_r}张图（<Picture {idx_r}>）中的核心商品「{clean_sku}」{detail_hint}{bind_verb}{logo_guard}")
        elif role == "anchor":
            anchor_pic_idx = idx_r
            pose_pic_hint = f"<Picture {idx_r + 1}>" if attach_pose else "文字动态"
            bind_parts.append(
                f"第{idx_r}张图（<Picture {idx_r}>）为同一位素人的高清面部与发型近景定妆照，"
                f"必须 1:1 像素级锁定 <Picture {idx_r}> 中人物的五官比例、双眼眼型与瞳距、山根鼻梁、唇形下颌骨相、肤色质感及发际线刘海分缝（严禁换人或五官漂移）；"
                f"同时严禁照搬 <Picture {idx_r}> 的头肩大头景别，当前镜头的全身/半身景别与动作顺应 {pose_pic_hint} 自然舒展"
            )
        elif role == "pose":
            if prod_mode == "object":
                bind_parts.append(f"参考第{idx_r}张图（<Picture {idx_r}>）的主体落位与透视比例（严禁抄袭占位外框，成品不出现黑线条）")
            else:
                bind_parts.append(f"轻度参考第{idx_r}张图（<Picture {idx_r}>）的动作走势与站位重心（禁水平镜像翻转朝向），结合真实身形与服饰版型自然抓拍松弛舒展（不画黑线条，禁止木偶摆拍感）")
        elif role == "env":
            env_hint = f"（{ev_fact}）" if ev_fact else ""
            env_domain = "室内空间环境与自然光线方向" if is_indoor_env else "户外实景地貌与光线方向"
            bind_parts.append(f"自然融入第{idx_r}张图（<Picture {idx_r}>）的真实{env_domain}中{env_hint}（若原空镜局部存在修图残留灰影或色块糊块，自动按周围真实材质纹理自然平滑补全）")
    bind_sentence = f"{cam_lead}，{angle_str}：{'，'.join(bind_parts)}。"

    # 3) 完整素人五官骨相与神态描写：Stage A 强调清晰无遮挡微侧定妆，Stage B 移除泛化捏脸词改为强同一人锁脸
    shot_acc_live = _resolve_shot_acc_bundle(
        matched_pose,
        shot_env,
        body_zone,
        prod_mode,
        effective_scale,
        mode="single",
        post_locked_accessories=post_locked_accessories,
        allow_face_occluding_props=allow_face_occluding_props,
        sku_name=sku_name,
    )
    prop_tag_sel = str(shot_acc_live["prop_tag"])
    prop_desc_sel = str(shot_acc_live["prop_generic_desc"])
    acc_tags_live = set(shot_acc_live.get("accessory_tags") or [])
    if prod_mode == "wearable":
        if include_persona_ref:
            gender_cn = "男" if str(persona.get("gender") or effective_gender or "").strip() in ("男", "male", "M") else "女"
            age_cn = _safe_adult_age_cn(persona.get("age"), "24岁")
            gaze_clean = _compact_cn(head_and_gaze, 48) or "眼神自然松弛，像朋友随手抓拍"
            micro_expr = _compact_cn(str((matched_pose or {}).get("candid_micro_expr_cn") or ""), 22)
            if micro_expr and micro_expr not in gaze_clean:
                gaze_clean = f"{gaze_clean}（{micro_expr}）"
            act_clean = _compact_cn(str((matched_pose or {}).get("action_prompt_cn") or action_and_hands or ""), 28)
            smile_friendly = any(k in gaze_clean for k in ("浅笑", "微扬", "微笑", "笑"))
            mouth_clause = "禁止夸张露齿大笑或影楼式假笑" if smile_friendly else "神态松弛真切不僵硬"
            prop_clause = f"，{prop_desc_sel}" if prop_desc_sel else ""
            if use_live_anchor:
                person_clause = (
                    f"人物与神态：与 <Picture {anchor_pic_idx}> 完全同一位{age_cn}东亚{gender_cn}性"
                    f"（无论全身远景或微侧转头，面部五官骨相、眉眼鼻唇与发型分缝均与 <Picture {anchor_pic_idx}> 严丝合缝同一人），"
                    f"保留自然素颜原生肤质，{mouth_clause}，{gaze_clean}；"
                    f"动作自然舒展，{act_clean}{prop_clause}；{framing_clause}。"
                )
            else:
                bone = str(persona.get("face_bone") or "").strip()
                hair = str(persona.get("hair") or "").strip()
                distilled = str(persona.get("distilled_appearance_cn") or "").strip()
                raw_appear = "，".join(x for x in (bone, hair) if x) or distilled
                appear_clean = _compact_cn(_strip_persona_pose_and_smile_pollution(raw_appear, keep_natural_expression=True), 52) or "自然鹅蛋脸、原生眉眼与日常清爽黑发"
                if any(tok in act_clean for tok in ("颌前护领", "捂下巴", "遮脸", "挡脸", "掩口")):
                    act_clean = "微侧身自然站立，手部自然舒展不遮挡下颌与面部"
                if allow_face_occluding_props and (acc_tags_live & _FACE_OCCLUDING_TAGS):
                    if attach_pose:
                        face_vis_clause = "动作大意轻参考参考线稿骨架并自由松弛微调，清晰锁定眉骨发际线、头肩轮廓与全套随身配饰（同帖严禁忽摘忽戴），"
                    else:
                        face_vis_clause = "面部呈自然微侧角度，清晰锁定眉骨发际线、头肩轮廓与全套随身配饰（同帖严禁忽摘忽戴），"
                else:
                    if attach_pose:
                        face_vis_clause = "动作动势轻参考参考线稿骨架并随真实抓拍自然舒展，面部双眼眼型、山根鼻梁与唇形下颌清晰自然，"
                    else:
                        face_vis_clause = "面部呈自然微侧或随性抓拍角度，双眼眼型、山根鼻梁与唇形下颌清晰自然，"
                hands_guard_clause = (
                    "手部动作自然舒展且不遮挡脸颊与下巴，"
                    if attach_pose
                    else "双手自然舒展不遮挡脸颊与下巴，"
                )
                person_clause = (
                    f"人物与神态：{age_cn}普通东亚{gender_cn}性，{appear_clean}，"
                    f"{face_vis_clause}"
                    f"{hands_guard_clause}"
                    f"保留自然素颜肤质与原生细微纹理，{mouth_clause}，{gaze_clean}；"
                    f"动作自然舒展，{act_clean}{prop_clause}；{framing_clause}。"
                )
        else:
            act_clean = _compact_cn(str((matched_pose or {}).get("action_prompt_cn") or action_and_hands or ""), 28)
            person_clause = f"构图与动作：局部质感特写（画面裁切聚焦主体局部细节与手部交互，人物头部居画幅外），{act_clean}，{framing_clause}。"
    else:
        act_clean = _compact_cn(action_and_hands or "自然置放实拍", 24)
        person_clause = f"器物实拍：{act_clean}，{framing_clause}。"

    # 4) 开放非锁死私服防穿帮边界（不硬定死单品，由模型按商品调性与场景季节自然穿搭，同帖 4 格保持一致）
    is_male_model = str(persona.get("gender") or effective_gender or "").strip() in ("男", "male", "M")
    if body_zone == "upper_body":
        if is_closeup_or_half:
            outfit_detail = "搭配随商品与场景协调的素净日常下装上部（仅拍半身近景，严禁外叠其他外套遮挡主品）"
        else:
            outfit_detail = "自由搭配符合主品风格与当前季节的素净日常下装与舒适鞋履（全帖同套一致，无醒目商标，禁外叠其他外套遮挡主品）"
    elif body_zone == "lower_body":
        if is_male_model:
            outfit_detail = "自由搭配常规合身素净男款日常上装与舒适鞋履（清晰露出裤腰与裤型，严禁露脐超短上衣，全帖同套一致）"
        else:
            outfit_detail = "自由搭配合身素净日常上装与鞋履（不长过胯部遮挡裤腰裤型，全帖同套一致）"
    elif body_zone == "footwear":
        outfit_detail = "按鞋款调性与场景自由搭配素净日常私服（裤脚或裙摆清爽利落完整露出整双鞋面与鞋型，全帖同套一致）"
    elif body_zone == "bag":
        outfit_detail = "按包款风格与场景自由搭配纯素面无标日常私服（全帖同套一致，严禁将包身拼色或Logo图案印到衣服上）"
    elif body_zone == "headwear":
        outfit_detail = "按场景自由搭配素净无标日常私服（全帖同套一致，不遮挡头部帽饰）"
    elif body_zone == "handwear":
        outfit_detail = "按场景自由搭配素净无标日常私服（袖口利落露出手套细节，禁双手插兜）"
    else:
        bg_d = "室内自然干净桌面或日常接触面" if is_indoor_env else "户外实景自然石阶或干净台面"
        outfit_detail = f"置于{bg_d}上真实受力摆拍"

    mat_clean = _compact_cn(mat_de_slop_cn, 28) or "材质结构细节清晰有真实折痕与质感"
    if not has_back:
        view_guard = "【无背面实证硬锁】仅允许正面、30°~45°前斜侧或正侧面视角，严禁生成人物背影、商品背面视角或虚构后背印花/后袋/背部Logo"
    else:
        view_guard = "忠实还原商品正侧结构、纹路与官方工艺细节"
    scale_anc = _compact_cn(str((matched_pose or {}).get("scale_anchor_cn") or ""), 28)
    scale_clause = f"，{scale_anc}" if scale_anc else ""
    if prod_mode == "object":
        wear_clause = f"器物与质感：1:1 还原核心商品结构比例与表面材质肌理（{mat_clean}），{outfit_detail}{scale_clause}，{view_guard}。"
    else:
        wear_clause = f"穿搭与质感：穿着/佩戴核心单品呈现自然折痕与质感（{mat_clean}），{outfit_detail}{scale_clause}，{view_guard}。"

    # 5) 真实物理接地阴影、环境光比与原生手机 CMOS 质感
    default_light_title = "室内柔和自然窗光" if is_indoor_env else "户外自然天光"
    l_title = _clean_corpus_meta_noise(str(active_lighting.get("title") or default_light_title)) or default_light_title
    if lighting_style == "night_flash":
        light_desc = "夜间单侧柔和补光，环境夜色沉稳、地面投影清晰分明"
    elif lighting_style == "blue_hour_flash":
        light_desc = "傍晚蓝调天光配合轻柔前侧补光，自然融入夜色氛围"
    else:
        light_desc = f"{_compact_cn(l_title, 14)}顺应实景原有方向照亮主体"

    contact_phy = _compact_cn(str((matched_pose or {}).get("contact_physics_cn") or ""), 34)
    phy_tail = f"，{contact_phy}" if contact_phy else ""
    if is_closeup_or_half:
        ground_shadow_clause = f"主体轮廓自然接收周围环境与近景表面反射的微弱色溢，主体边缘、领口下颌与手臂交界处阴影立体自然{phy_tail}；"
    elif prod_mode == "object":
        ground_shadow_clause = f"器物轮廓自然接收周围台面与环境反射色溢，底座稳稳贴合接触面并投下清晰扎实的接触阴影{phy_tail}；"
    elif is_indoor_env:
        ground_shadow_clause = f"人物轮廓自然接收周围室内墙面与地面反射的环境色溢，双脚鞋底稳稳踩实室内地面并在接触处投下自然接触阴影{phy_tail}；"
    else:
        ground_shadow_clause = f"人物轮廓自然接收周围环境与地面反射的微弱色溢，双脚鞋底稳稳踩实路面并在接触处投下清晰扎实的接触阴影{phy_tail}；"

    motion_atmosphere = "真实生活朋友手机随手抓拍感" if is_indoor_env else "真实日常生活朋友手机随手抓拍感，发丝微动"
    contrast_scope = "室内自然明暗反差、下颌微影与真实折痕阴影" if is_indoor_env else "户外自然明暗反差、下颌微影与衣褶阴影"
    light_clause = (
        f"日常种草与光影氛围：{light_desc}，{motion_atmosphere}，"
        f"保留{contrast_scope}（严禁影楼打光磨皮假脸与商业画报摆拍感），"
        f"{ground_shadow_clause}"
        "画面具备原相机手机直出的通透色彩与轻微 CMOS 感光颗粒，无文字水印或拼图边框。"
    )
    return "\n".join([bind_sentence, person_clause, wear_clause, light_clause])


def _decide_elastic_pose_ref_slots(
    *,
    mode: str,
    prod_mode: str,
    body_zone: str,
    garment_profile: Optional[dict[str, Any]],
    target_scales: list[str],
    has_pose_flags: list[bool],
    seed_int: int,
    slot_idx: int,
    locked_pose_slots: Optional[list[str]] = None,
) -> list[bool]:
    """决定 4 个分镜各自是否挂载动作线稿（主力方案 A 75% 8ref 3线稿+1微距 + 方案 B 25% 7ref 2线稿+1自由+1微距；object/微距保持 0 线稿）。"""
    n = len(target_scales)
    if locked_pose_slots and len(locked_pose_slots) >= n:
        return [
            bool(str(locked_pose_slots[i] or "").strip()) and bool(has_pose_flags[i])
            for i in range(n)
        ]
    if mode == "single" or prod_mode == "object" or body_zone == "object":
        if mode == "grid":
            return [False] * n
        return [bool(has_pose_flags[i]) for i in range(n)]

    eligible: list[int] = []
    for i in range(n):
        if not has_pose_flags[i]:
            continue
        sc = str(target_scales[i] or "").upper()
        if sc in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND"):
            continue
        eligible.append(i)

    res = [False] * n
    if not eligible:
        return res

    # 按 seed + slot_idx 稳定分桶：75% 方案 A（3 线稿 + 1 微距 = 8ref），25% 方案 B（2 线稿 + 1 自由 + 1 微距 = 7ref）
    bucket = int(hashlib.sha1(f"pose-plan-v2:{seed_int}:{slot_idx}:{body_zone}".encode("utf-8")).hexdigest()[:8], 16) % 4
    if bucket == 3 and len(eligible) >= 2:
        k = 2
    else:
        k = min(len(eligible), 3)
    rng = random.Random(int(seed_int or 0) * 37 + int(slot_idx or 0) * 997 + 202612)
    for idx in rng.sample(eligible, k):
        res[idx] = True
    return res


def compile_prompts(
    sku_name: str,
    mode: str,
    prod_mode: str,
    body_zone: str,
    color_rule: dict[str, Any],
    archetype: dict[str, Any],
    persona: dict[str, Any],
    camera: dict[str, Any],
    absent_facts: list[str],
    spec_materials: str,
    pose_metas: list[Optional[dict[str, Any]]],
    env_meta: Optional[dict[str, Any]],
    multiview_meta: dict[str, Any],
    orthogonal_dir: dict[str, Any],
    use_visual_assets: bool = True,
    extra_skill_rules: str = "",
    env_group_views: Optional[list[dict[str, Any]]] = None,
    camera_rules: Optional[list[dict[str, Any]]] = None,
    lighting_rule: Optional[dict[str, Any]] = None,
    target_age_group: str = "young_adult",
    seed_int: int = 0,
    slot_idx: int = 0,
    garment_profile: Optional[dict[str, Any]] = None,
    lighting_style: str = "jd_daylight",
    product_visual_facts: str = "",
    env_visual_facts: str = "",
    shot1_anchor_ready: bool = False,
    allow_uniform_backpack: bool = False,
    has_visible_logo: Optional[bool] = None,
    logo_desc: str = "",
    allow_face_occluding_props: bool = False,
    locked_env_order: bool = False,
    effective_gender: str = "",
    locked_pose_slots: Optional[list[str]] = None,
) -> dict[str, Any]:
    """
    编译多图参考 Prompt（v4.0.0：支持 single 单图四镜头编排、Stage A/B 实景定妆锚定链双版本输出、iPhone 原片光学与色溢融合、De-Slop 物理微质感、pure_cn_prompts 纯中文直出与 grid 兼容模式）。
    严格保证 Prompt 中的 <Picture N> 与实际送图数组一一对应，绝不引用不存在的图片编号。
    """
    mv_meta = multiview_meta or {"verified_views": ["front"], "has_back": False, "has_side": True, "clean_anchor": False}
    has_back = bool(mv_meta.get("has_back", True))
    has_side = bool(mv_meta.get("has_side", True))
    vlist = mv_meta.get("verified_views") or ["front"]
    if has_back and has_side:
        upper_view_desc = "上半区为正/侧/背三视图"
    elif len(vlist) >= 2:
        upper_view_desc = "上半区为已实证正/侧双视角（无背面视图）"
    else:
        upper_view_desc = "上半区仅为1个正面立体主视图（无侧背视图）"
    clean_desc = "纯白无字净板锚点" if mv_meta.get("clean_anchor") else "纯白底商品多角度结构档案板"

    no_back_lock = (
        "【无背面实证·禁拍背面铁律】：当前多视图未提供商品背面（has_back=false），"
        "所有生成镜头只允许正面、30°~45°前斜侧、正侧面或前侧细节特写，"
        "严禁生成人物背影、商品背面视角、虚构后背印花、后贴袋或背部Logo；"
        if not has_back
        else ""
    )
    dir_clause = f"【槽位创作方向】：{orthogonal_dir['code']} {orthogonal_dir['name']}（{orthogonal_dir['angle']}）。"
    absent_clause = (
        f"严格对照参考多视图结构，确认本商品无{'、无'.join(absent_facts)}，严禁凭空添画；"
        if absent_facts
        else "严格保持单品款式、剪裁比例、配色拼接、走线与商标字母 100% 忠于参考多视图；"
    )
    mat_clause = f"材质肌理对齐：{spec_materials}；" if spec_materials else ""
    extra_rules_block = f"\n【系统附加约束与知识库规则】：{extra_skill_rules.strip()}" if extra_skill_rules and extra_skill_rules.strip() else ""

    p1 = "<Picture 1>"
    clean_sku_prompt = _clean_sku_display_name_for_image_prompt(sku_name, 20, body_zone=body_zone)
    clean_pv_facts = _sanitize_product_visual_facts(product_visual_facts)
    logo_lock_header, logo_lock_short = _resolve_logo_fidelity_lock(has_visible_logo, logo_desc)
    pv_fact_cn = f"【看图核实外观细节】：{clean_pv_facts}；" if clean_pv_facts else ""
    depollution_header = (
        f"【核心参照解包与防展板污染指令】：第1张参考图（{p1}）是唯一 16:9 {clean_desc}事实真值（{upper_view_desc}，下半区为细节与材质微距框），"
        f"仅将其中的单件核心商品【{clean_sku_prompt}】提取作为真实穿戴/使用的唯一实物原型；"
        f"完全忽略 {p1} 的纯白网格排版、灰线、微距嵌套框与说明文字，生成画面绝对不出现白底展板边框、多个重复商品或任何汉字字母标签。"
        f"{pv_fact_cn}{logo_lock_header}{no_back_lock}{absent_clause}{mat_clause}"
    )

    zone_outfit_clause = _build_zone_outfit_clause(
        body_zone,
        color_rule,
        seed_int=seed_int,
        slot_idx=slot_idx,
        effective_gender=effective_gender,
    )
    wear_state_lock = _build_garment_wear_state_lock(prod_mode, body_zone, garment_profile, p1)
    is_indoor_env_plan = bool(
        (env_meta and bool(env_meta.get("is_indoor")))
        or (env_group_views and any(bool((v or {}).get("is_indoor")) for v in env_group_views if isinstance(v, dict)))
        or (not env_meta and "居家" in str(archetype.get("scene_desc") or ""))
    )
    active_lighting = lighting_rule or {
        "id": "LIGHT-INDOOR-WINDOW" if is_indoor_env_plan else "LIGHT-OVERCAST-SOFT",
        "lighting_tag": str((env_meta or {}).get("lighting_tag") or ("indoor_window" if is_indoor_env_plan else "overcast_soft")),
        "title": "室内柔和自然窗光" if is_indoor_env_plan else "户外阴天自然侧顺天光",
        "light_direction": str(camera.get("light") or ("室内柔和自然窗光漫射，保留真实明暗反差" if is_indoor_env_plan else "户外阴天自然侧顺天光，保留真实光比反差")),
        "color_rule": str(camera.get("color_rule") or "允许人物下颌与衣料边缘自然接收周边环境微弱反射色溢，保留未修原片肤质"),
        "prompt_only": True,
    }
    camera_text_default = _format_camera_and_lighting_text(camera, active_lighting, is_indoor=is_indoor_env_plan)
    age_pose_guard = (
        "中老年稳重从容姿态规范：体态舒展端正、步态从容，严禁比耶、剪刀手、跳跃或装嫩卖萌动作；"
        if target_age_group == "middle_aged"
        else ""
    )

    # ==================== 1. 统一构建 4 镜头 shots_plan（随机自然随拍规划 + 弹性 5~9ref 软线稿映射） ====================
    env_has_seating_plan = bool(env_meta.get("has_seating")) if env_meta else True
    shot_specs = resolve_body_zone_shot_specs(
        body_zone,
        slot_idx,
        env_has_seating=env_has_seating_plan,
        seed_int=seed_int,
        randomize_order=(mode != "single"),
    )
    persona_has_file = _has_local_or_cloud_file(persona)
    views_list = [v for v in (env_group_views or []) if _has_local_or_cloud_file(v)]
    if not views_list and env_meta and _has_local_or_cloud_file(env_meta):
        views_list = [env_meta]

    single_prompts: dict[str, str] = {}
    pure_cn_prompts: dict[str, str] = {}
    shots_plan: list[dict[str, Any]] = []
    mat_de_slop_cn = str((garment_profile or {}).get("material_de_slop_cn") or "").strip()

    base_scales_for_elastic = [str(bsh.get("shot_scale") or "FULL_BODY").upper() for bsh in shot_specs]
    has_pose_flags = [
        bool(
            use_visual_assets
            and idx < len(pose_metas)
            and pose_metas[idx] is not None
            and not bool((pose_metas[idx] or {}).get("governance_demote"))
            and bool(str((pose_metas[idx] or {}).get("file_path") or "").strip())
        )
        for idx in range(len(shot_specs))
    ]
    use_pose_flags = _decide_elastic_pose_ref_slots(
        mode=mode,
        prod_mode=prod_mode,
        body_zone=body_zone,
        garment_profile=garment_profile,
        target_scales=base_scales_for_elastic,
        has_pose_flags=has_pose_flags,
        seed_int=seed_int,
        slot_idx=slot_idx,
        locked_pose_slots=locked_pose_slots,
    )

    shot_target_scales: list[str] = []
    shot_target_pitches: list[str] = []
    for idx, base_sh in enumerate(shot_specs):
        raw_pose = pose_metas[idx] if (use_visual_assets and idx < len(pose_metas)) else None
        matched_pose = raw_pose if use_pose_flags[idx] else None
        base_sc = str(base_sh["shot_scale"])
        eff_sc = base_sc
        if prod_mode != "object" and matched_pose and matched_pose.get("shot_scale") in VALID_SHOT_SCALES:
            m_sc = str(matched_pose["shot_scale"])
            # 拦截 FULL_BODY 镜头混入半身/近景文案冲突
            if base_sc == "FULL_BODY" and m_sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL"):
                use_pose_flags[idx] = False
                matched_pose = None
                eff_sc = base_sc
            elif mode == "grid":
                # grid 四宫格严格锁定 4 选 4 互异 base_sc，绝不被线稿原始 shot_scale 覆写导致同帖重复景别
                eff_sc = base_sc
            elif base_sc == "MACRO_DETAIL" and m_sc == "FULL_BODY" and body_zone == "lower_body":
                eff_sc = "THREE_QUARTER"
            elif base_sc in ("MACRO_DETAIL", "HAND_DETAIL", "CHEST_HALF", "THREE_QUARTER") and m_sc in ("FULL_BODY", "SEATED_FULL", "THREE_QUARTER"):
                if m_sc == "THREE_QUARTER" and base_sc == "THREE_QUARTER":
                    eff_sc = "THREE_QUARTER"
                elif not (body_zone == "headwear" and base_sc == "HEAD_CLOSEUP"):
                    eff_sc = base_sc
                else:
                    eff_sc = m_sc
            else:
                eff_sc = m_sc
        shot_target_scales.append(eff_sc)
        shot_target_pitches.append(_extract_camera_pitch(matched_pose))
    if locked_env_order and use_visual_assets and len(views_list) == len(shot_specs):
        assigned_envs = [dict(v) for v in views_list]
    else:
        assigned_envs = (
            _assign_env_views_to_shots(views_list, shot_target_scales, shot_pitches=shot_target_pitches)
            if (use_visual_assets and views_list)
            else [None] * len(shot_specs)
        )
    # 若存在同组 1~3 张空镜重复分配（同一 env_uid 出现在多个镜位），按目标景别自动错开裁切焦段与方位
    if assigned_envs and any(e is not None for e in assigned_envs):
        env_uid_list = [str((e or {}).get("asset_uid") or "") for e in assigned_envs]
        if len(set(u for u in env_uid_list if u)) < sum(1 for u in env_uid_list if u):
            used_biases: set[str] = set()
            fallback_biases = ("wide_full", "center_zoom_2x", "left_third_15x", "right_third_15x", "macro_tight_25x")
            for idx_ae, ae in enumerate(assigned_envs):
                if ae is None:
                    continue
                ae_copy = dict(ae)
                sc_ae = shot_target_scales[idx_ae] if idx_ae < len(shot_target_scales) else "FULL_BODY"
                if sc_ae in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO"):
                    pref_b = "macro_tight_25x"
                elif sc_ae in ("CHEST_HALF", "HEAD_CLOSEUP", "OBJ_HAND"):
                    pref_b = "center_zoom_2x"
                elif sc_ae in ("THREE_QUARTER", "OBJ_SIDE45"):
                    pref_b = "left_third_15x" if idx_ae % 2 == 1 else "right_third_15x"
                else:
                    pref_b = "wide_full"
                if pref_b in used_biases:
                    pref_b = next((fb for fb in fallback_biases if fb not in used_biases), pref_b)
                used_biases.add(pref_b)
                ae_copy["_dup_pan_bias"] = pref_b
                assigned_envs[idx_ae] = ae_copy
    post_locked_acc = _resolve_post_locked_accessories(
        pose_metas,
        body_zone=body_zone,
        prod_mode=prod_mode,
        sku_name=sku_name,
        mode=mode,
        allow_uniform_backpack=allow_uniform_backpack,
        allow_face_occluding_props=allow_face_occluding_props,
    )
    effective_allow_bag = bool(allow_uniform_backpack or (mode == "single" and post_locked_acc.get("has_bag")))
    post_gaze_slots = _allocate_post_expression_slots(seed_int, slot_idx, count=len(shot_specs))
    post_orient_slots = _allocate_post_orientation_slots(seed_int, slot_idx, env_has_seating=env_has_seating_plan)
    post_used_gazes: set[str] = set()
    post_used_actions: set[str] = set()

    for idx, base_sh in enumerate(shot_specs):
        shot_idx = int(base_sh["shot_index"])
        adapted_sh = _adapt_shot_for_verified_views(base_sh, mv_meta)
        use_pose_shot = bool(use_visual_assets and idx < len(use_pose_flags) and use_pose_flags[idx])
        matched_pose = pose_metas[idx] if (use_pose_shot and idx < len(pose_metas)) else None

        shot_env: Optional[dict[str, Any]] = assigned_envs[idx] if (use_visual_assets and idx < len(assigned_envs)) else None

        effective_scale = shot_target_scales[idx]
        if (
            prod_mode == "wearable"
            and effective_scale == "SEATED_FULL"
            and use_visual_assets
            and shot_env is not None
            and shot_env.get("file_path")
            and not bool(shot_env.get("has_seating"))
        ):
            other_scales = {str(shot_target_scales[j]).upper() for j in range(len(shot_target_scales)) if j != idx}
            effective_scale = next((cand for cand in ("THREE_QUARTER", "CHEST_HALF", "FULL_BODY") if cand not in other_scales), "THREE_QUARTER")
            shot_target_scales[idx] = effective_scale

        shot_cam_rule = select_camera_rule(camera_rules or [camera], body_zone, effective_scale, seed_int, slot_idx + idx)
        include_persona_ref = (prod_mode == "wearable") and (not _is_headless_shot(effective_scale, matched_pose))
        attach_pose = bool(use_pose_shot and matched_pose is not None)
        attach_env = bool(use_visual_assets and shot_env and shot_env.get("file_path"))

        common_kwargs = {
            "sku_name": sku_name,
            "prod_mode": prod_mode,
            "body_zone": body_zone,
            "shot_idx": shot_idx,
            "effective_scale": effective_scale,
            "adapted_sh": adapted_sh,
            "matched_pose": matched_pose,
            "shot_env": shot_env,
            "garment_profile": garment_profile,
            "persona": persona,
            "archetype": archetype,
            "color_rule": color_rule,
            "shot_cam_rule": shot_cam_rule,
            "active_lighting": active_lighting,
            "include_persona_ref": include_persona_ref,
            "use_visual_assets": use_visual_assets,
            "persona_has_file": persona_has_file,
            "attach_pose": attach_pose,
            "attach_env": attach_env,
            "has_back": has_back,
            "lighting_style": lighting_style,
            "env_visual_facts": env_visual_facts,
            "mat_de_slop_cn": mat_de_slop_cn,
            "depollution_header": depollution_header,
            "dir_clause": dir_clause,
            "wear_state_lock": wear_state_lock,
            "zone_outfit_clause": zone_outfit_clause,
            "age_pose_guard": age_pose_guard,
            "extra_rules_block": extra_rules_block,
            "product_visual_facts": clean_pv_facts,
            "absent_facts": absent_facts,
        }

        use_anchor = bool(shot1_anchor_ready and prod_mode == "wearable" and include_persona_ref and shot_idx >= 2)
        std_compiled = _compile_single_shot_prompt_cn(
            **common_kwargs,
            shot1_anchor=use_anchor,
            logo_lock_short=logo_lock_short,
            allow_uniform_backpack=effective_allow_bag,
            has_visible_logo=has_visible_logo,
            post_locked_accessories=post_locked_acc,
            allow_face_occluding_props=allow_face_occluding_props,
            effective_gender=effective_gender,
            seed_int=seed_int,
            slot_idx=slot_idx,
            assigned_gaze_slot=post_gaze_slots[idx] if idx < len(post_gaze_slots) else "",
            used_gazes=post_used_gazes,
            used_actions=post_used_actions,
            orientation_cue=post_orient_slots[idx] if idx < len(post_orient_slots) else "",
        )
        prompt_text = std_compiled["prompt"]
        clean_prompt_cn = std_compiled["clean_prompt_cn"]
        ref_roles = std_compiled["ref_roles"]

        live_origin_prompt = _compile_live_shot_prompt(
            sku_name=sku_name,
            prod_mode=prod_mode,
            body_zone=body_zone,
            shot_idx=shot_idx,
            effective_scale=effective_scale,
            shot_label=std_compiled["shot_label_out"],
            matched_pose=matched_pose,
            shot_env=shot_env,
            garment_profile=garment_profile,
            persona=persona,
            color_rule=color_rule,
            active_lighting=active_lighting,
            include_persona_ref=include_persona_ref,
            attach_pose=attach_pose,
            attach_env=attach_env,
            has_back=has_back,
            lighting_style=lighting_style,
            env_visual_facts=env_visual_facts,
            mat_de_slop_cn=mat_de_slop_cn,
            product_visual_facts=clean_pv_facts,
            head_and_gaze=std_compiled["head_and_gaze"],
            action_and_hands=std_compiled["action_and_hands"],
            use_live_anchor=False,
            seed_int=seed_int,
            slot_idx=slot_idx,
            logo_lock_header=logo_lock_header,
            post_locked_accessories=post_locked_acc,
            allow_face_occluding_props=allow_face_occluding_props,
            effective_gender=effective_gender,
        )
        live_anchor_prompt = (
            _compile_live_shot_prompt(
                sku_name=sku_name,
                prod_mode=prod_mode,
                body_zone=body_zone,
                shot_idx=shot_idx,
                effective_scale=effective_scale,
                shot_label=std_compiled["shot_label_out"],
                matched_pose=matched_pose,
                shot_env=shot_env,
                garment_profile=garment_profile,
                persona=persona,
                color_rule=color_rule,
                active_lighting=active_lighting,
                include_persona_ref=include_persona_ref,
                attach_pose=attach_pose,
                attach_env=attach_env,
                has_back=has_back,
                lighting_style=lighting_style,
                env_visual_facts=env_visual_facts,
                mat_de_slop_cn=mat_de_slop_cn,
                product_visual_facts=clean_pv_facts,
                head_and_gaze=std_compiled["head_and_gaze"],
                action_and_hands=std_compiled["action_and_hands"],
                use_live_anchor=True,
                seed_int=seed_int,
                slot_idx=slot_idx,
                logo_lock_header=logo_lock_header,
                post_locked_accessories=post_locked_acc,
                allow_face_occluding_props=allow_face_occluding_props,
                effective_gender=effective_gender,
            )
            if (prod_mode == "wearable" and include_persona_ref)
            else live_origin_prompt
        )

        single_prompts[f"shot_{shot_idx}"] = prompt_text
        pure_cn_prompts[f"shot_{shot_idx}"] = clean_prompt_cn
        shot_pitch = _extract_camera_pitch(matched_pose) or _extract_camera_pitch(shot_env) or "eye_level"
        photo_meta = _plan_photographer_shot_meta(
            body_zone=body_zone,
            shot_idx=shot_idx,
            effective_scale=effective_scale,
            shot_pitch=shot_pitch,
            prod_mode=prod_mode,
        )
        shot_acc_meta = _resolve_shot_acc_bundle(
            matched_pose,
            shot_env,
            body_zone,
            prod_mode,
            effective_scale,
            mode=mode,
            allow_uniform_backpack=effective_allow_bag,
            post_locked_accessories=post_locked_acc,
            allow_face_occluding_props=allow_face_occluding_props,
            sku_name=sku_name,
        )
        prop_tag_out = str(shot_acc_meta["prop_tag"])
        prop_desc_out = str(shot_acc_meta["prop_generic_desc"])
        shots_plan.append({
            "shot_index": shot_idx,
            "shot_scale": effective_scale,
            "shot_label": std_compiled["shot_label_out"],
            "camera_pitch": shot_pitch,
            "camera_pitch_label": photo_meta["camera_pitch_label"],
            "zoom_factor": photo_meta["zoom_factor"],
            "focal_equiv": photo_meta["focal_equiv"],
            "composition_rule": photo_meta["composition_rule"],
            "anti_defect_guards": photo_meta["anti_defect_guards"],
            "body_zone": body_zone,
            "head_and_gaze": std_compiled["head_and_gaze"],
            "action_and_hands": std_compiled["action_and_hands"],
            "pose_family": _resolve_pose_family(matched_pose or {}) if matched_pose else "",
            "gaze_mode": str((matched_pose or {}).get("gaze_mode") or ""),
            "expression_vibe": str((matched_pose or {}).get("expression_vibe") or ""),
            "prop_tag": prop_tag_out,
            "prop_generic_desc": prop_desc_out,
            "accessory_tags": list(shot_acc_meta.get("accessory_tags") or []),
            "accessory_desc_cn": prop_desc_out,
            "use_pose_ref": attach_pose,
            "pose_uid": str(matched_pose["asset_uid"]) if (attach_pose and matched_pose) else "",
            "pose_raw_scale": str(matched_pose.get("shot_scale") or "").strip().upper() if (attach_pose and matched_pose) else "",
            "pose_path": str(matched_pose["file_path"]) if (attach_pose and matched_pose) else "",
            "pose_url": str(matched_pose.get("file_url") or "") if (attach_pose and matched_pose) else "",
            "env_uid": str(shot_env["asset_uid"]) if shot_env else "",
            "env_path": str(shot_env["file_path"]) if shot_env else "",
            "env_url": str(shot_env.get("file_url") or "") if shot_env else "",
            "env_title": _clean_env_title(str(shot_env.get("title") or "")) if shot_env else "",
            "scene_group_id": str(shot_env.get("scene_group_id") or "") if shot_env else "",
            "space_type": _infer_env_space_type(shot_env) if shot_env else "",
            "_dup_pan_bias": str((shot_env or {}).get("_dup_pan_bias") or ""),
            "view_index": int(shot_env.get("view_index") or 1) if shot_env else 0,
            "env_variant": str(shot_env.get("env_variant") or "") if shot_env else "",
            "lighting_tag": str((shot_env or {}).get("lighting_tag") or active_lighting.get("lighting_tag") or ""),
            "camera_rule": shot_cam_rule,
            "lighting_rule": active_lighting,
            "include_persona_ref": include_persona_ref,
            "ref_roles": ref_roles,
            "refs": ref_roles,
            "prompt": prompt_text,
            "clean_prompt_cn": clean_prompt_cn,
            "live_origin_prompt": live_origin_prompt,
            "live_anchor_prompt": live_anchor_prompt,
        })

    # ==================== 2. mode == "grid"（v4.3 4K 2×2 无缝四宫格真实随拍直出 · 5~9 张弹性参考图动态映射） ====================
    if mode == "grid":
        active_pose_indices = [
            i for i, sp in enumerate(shots_plan[:4])
            if bool(sp.get("use_pose_ref")) and str(sp.get("pose_path") or "").strip()
        ]
        has_pose_ref = use_visual_assets and len(active_pose_indices) > 0
        has_env_ref = use_visual_assets and env_meta is not None and bool(env_meta.get("file_path"))
        quad_shorts = ("左上", "右上", "左下", "右下")
        pose_tag_map: dict[int, str] = {}
        env_tag_map: dict[int, str] = {}
        next_pic_idx = 2
        for qi in active_pose_indices:
            pose_tag_map[qi] = f"<Picture {next_pic_idx}>"
            next_pic_idx += 1
        if has_env_ref:
            for qi in range(4):
                env_tag_map[qi] = f"<Picture {next_pic_idx}>"
                next_pic_idx += 1
        pose_ref_tags = [pose_tag_map[qi] for qi in active_pose_indices]
        env_ref_tags = [env_tag_map[qi] for qi in range(4)] if has_env_ref else []
        pose_ref_range = (
            pose_ref_tags[0]
            if len(pose_ref_tags) == 1
            else f"{pose_ref_tags[0]}～{pose_ref_tags[-1]}"
        ) if pose_ref_tags else ""
        env_ref_range = (
            f"{env_ref_tags[0]}～{env_ref_tags[-1]}"
            if len(env_ref_tags) >= 2
            else (env_ref_tags[0] if env_ref_tags else "")
        )
        env_extra = (
            f"（实景空镜空间光影参考：{env_meta['env_prompt_cn']}）"
            if (use_visual_assets and env_meta and env_meta.get("env_prompt_cn"))
            else ""
        )

        ref_guide_parts: list[str] = []
        if has_pose_ref:
            pose_pair_desc = "、".join(f"{pose_tag_map[qi]}→{quad_shorts[qi]}格" for qi in active_pose_indices)
            ref_guide_parts.append(
                f"{pose_pair_desc} 为对应格的动作走势与站位软参考"
                "（仅参考肢体重心与构图方向，按真实身形、服饰版型与随手抓拍感自然舒展，禁止木偶摆拍感，成片绝不出现黑线条或取景框；未挂载线稿的格子自由生动随拍）"
            )
        if has_env_ref:
            ref_guide_parts.append(
                f"{'、'.join(env_ref_tags)} 依次对应左上格、右上格、左下格、右下格的 4 张独立实景纯净空镜"
                "（对齐对应格子的实景材质、地形透视与原有自然光线，如空镜存在去人灰影或局部模糊糊块，按周围真实纹理自然平滑补全，严禁出现白边文字）"
            )
        ref_guide_line = (
            "；".join(ref_guide_parts) + "。"
            if ref_guide_parts
            else f"严格且仅基于 {p1} 的商品外观原型，在真实生活实拍场景中完成四格连拍构图，全画面禁止出现白底棚拍卡片或分割框线。"
        )

        ev_fact_clean = str(env_visual_facts or "").strip()
        if has_env_ref and env_meta is not None:
            grid_env_title = _clean_env_title(str(env_meta.get("title") or "")) or str(env_meta.get("asset_uid") or "实景空镜")
            grid_env_scene = f"实景对齐 {env_ref_range}（{grid_env_title}{('：' + ev_fact_clean) if ev_fact_clean else env_extra}）"
        else:
            grid_env_scene = (
                f"{archetype['scene_desc']}，主背景墙面/地面底色接近 {color_rule.get('background_hex', '#D4D3CE')}，"
                f"{color_rule.get('background_desc', '')}{env_extra}"
            )

        bone_txt = str(persona.get("face_bone") or "").strip()
        hair_txt = str(persona.get("hair") or "").strip()
        raw_appear_txt = "，".join(x for x in (bone_txt, hair_txt) if x) or str(persona.get("distilled_appearance_cn") or "自然东亚青年骨相，清爽日常发型")
        appear_txt = _strip_persona_pose_and_smile_pollution(raw_appear_txt, keep_natural_expression=True)
        grid_acc_clause = _build_persona_accessory_clause(persona, body_zone, allow_uniform_backpack=allow_uniform_backpack)
        companion_outfit_locked = _build_compact_companion_outfit(
            body_zone,
            color_rule,
            seed_int=seed_int,
            slot_idx=slot_idx,
            allow_uniform_backpack=allow_uniform_backpack,
            effective_gender=effective_gender,
        )
        is_indoor_grid = bool((env_meta or {}).get("is_indoor")) or any(
            k in grid_env_scene for k in ("室内", "居家", "客厅", "咖啡", "木地板", "瑜伽", "卧室", "玄关", "书房", "走廊", "落地窗", "民宿", "室内展厅")
        )
        grid_age_cn = _safe_adult_age_cn(persona.get("age"), "24岁")
        grid_gender_cn = "男" if str(persona.get("gender") or effective_gender or "").strip() in ("男", "male", "M") else "女"

        if prod_mode == "wearable":
            if body_zone == "bag":
                extra_acc_items = "鸭舌帽、棒球帽、墨镜、围巾或手套"
                grid_bag_lock = (
                    "【四格同款主品包具统一硬锁】：全组四个格子统一背负/手提 @图1 核心包款"
                    "（包型、尺寸比例、五金扣具、纹理配色及包身固有Logo文字跨四格完全一致，严禁单格消失或更换款式）；"
                    "陪衬私服保持纯素面低饱和无标单品，严禁把包体拼色区块、Logo或字母克隆印到衣服胸口或袖口；"
                    f"【跨格零额外配饰一致锁】：全组四个格子统一不额外凭空增减{extra_acc_items}；"
                )
            elif body_zone == "headwear":
                extra_acc_items = "墨镜或围巾" if allow_uniform_backpack else "墨镜、围巾或手套"
                acc_exposure_note = "四格统一稳定佩戴 @图1 主品帽饰，并完整露出衣服肩线与领口"
                acc_single_panel_note = "严禁在单格凭空出现背包或多余饰品而后三格突然消失"
                grid_bag_lock = ""
            elif body_zone == "handwear":
                extra_acc_items = "鸭舌帽、棒球帽、冷帽、渔夫帽、墨镜或围巾"
                acc_exposure_note = "四格统一佩戴 @图1 主品手套外，完整露出人物自然发型与袖口腕部"
                acc_single_panel_note = "严禁在单格凭空出现帽子/背包而后三格突然消失"
                grid_bag_lock = ""
            else:
                extra_acc_items = "鸭舌帽、棒球帽、冷帽、渔夫帽、墨镜或围巾" if allow_uniform_backpack else "鸭舌帽、棒球帽、冷帽、渔夫帽、墨镜、围巾或手套"
                acc_exposure_note = "完整露出人物自然发型与衣服肩线、领口与主品全貌"
                acc_single_panel_note = "严禁在单格凭空出现帽子/背包而后三格突然消失"
                grid_bag_lock = ""

            if not grid_bag_lock:
                if allow_uniform_backpack:
                    grid_bag_lock = (
                        "【四格同款包具统一硬锁】：全组四个格子统一背负同一款极简哑光轻量日常背包"
                        "（包型、肩带与颜色跨四格完全一致，严禁单格突然消失或更换包款）；"
                        f"【跨格零额外配饰一致锁】：全组四个格子统一严禁凭空佩戴{extra_acc_items}（严禁单格突然增减未在 @图1 出现的配饰）；"
                    )
                else:
                    grid_bag_lock = (
                        "【四格零背包与随身件统一硬锁】：全组四个格子一律不额外背双肩包、单肩包、斜挎包及任何背包肩带，"
                        f"同时全组四个格子统一严禁凭空佩戴{extra_acc_items}等未在 @图1 出现的额外配饰"
                        f"（{acc_single_panel_note}），{acc_exposure_note}；"
                    )
            footwear_vis_lock = (
                "【卖鞋四格全露鞋铁律】：本篇主品为鞋履，全组四个格子双脚主品鞋款均清晰完整入画（包括半身/坐姿/动态抓拍也保留足够脚部入画，绝不裁切丢鞋，且严禁裤脚/裙摆遮盖鞋面）；"
                if body_zone == "footwear"
                else ""
            )
            gravity_ground_lock = (
                "【真实物理重力与双脚接地铁律】：人物符合真实地球重力，全身、坐姿及低机位露鞋格双脚稳踩对应实景地面/阶面并生成自然接触阴影，"
                "局部细节与半身近景格按对应景别自然裁切构图（不强行塞入不协调远景），"
                "严禁出现双脚悬空踩墙、单腿怪异悬空或手扶空气的失重穿帮；"
            )
            env_scope_cn = "同一真实室内生活环境" if is_indoor_grid else "同一真实日常户外环境"
            env_heal_clause = (
                "遵循室内原有窗光/柔光方向，严禁强加户外天空树冠或刺眼直射日光；若参考空镜局部存在去人灰影或模糊色块，按周围真实材质自然平滑补全"
                if is_indoor_grid
                else "光线顺应实景原有天光方向；若参考空镜局部存在轻微去人灰影或修图色块模糊，按周围真实纹理平滑补全"
            )
            cam_text_for_anchor = _sanitize_safety_prompt_terms(camera_text_default)
            if is_indoor_grid:
                cam_text_for_anchor = cam_text_for_anchor.replace("户外阴天", "室内柔和").replace("户外自然", "室内自然").replace("树荫", "室内窗边光影")
            anchor_block = (
                f"【跨四格同人锁脸与真实质感】：四格均为完全同一位{grid_age_cn}东亚{grid_gender_cn}性普通素人"
                f"（{appear_txt}；仅锁定四格为同一人的五官骨相与发型，严禁复制同一张僵硬呆板表情；"
                f"四格的面部神态、嘴角弧度、头颈偏转角与视线落点必须各不相同，呈现真实朋友连拍的鲜活情绪变化；"
                f"保留自然素颜肤质与生动微表情，禁止影楼磨皮假脸与僵硬商业假笑，严禁水平镜像翻转商品主视角与参考朝向；{age_pose_guard}{grid_acc_clause}）；"
                f"{grid_bag_lock}{footwear_vis_lock}"
                f"{gravity_ground_lock}"
                f"四格统一呈现 {p1} 核心商品，{companion_outfit_locked}（全帖保持同一套私服不跳戏），"
                f"全程处于{env_scope_cn}（{grid_env_scene}，{env_heal_clause}）；{cam_text_for_anchor}"
            )
        else:
            env_heal_obj = "若参考空镜局部有修图痕迹，按周围真实质感自然平滑补全"
            anchor_block = f"【共享一致性锚定】：全程处于同一真实日常使用场景（{grid_env_scene}，{env_heal_obj}），{zone_outfit_clause}{camera_text_default}"

        quad_names = ["左上格", "右上格", "左下格", "右下格"]
        quad_lines: list[str] = []
        for qi, sp in enumerate(shots_plan[:4]):
            q_scale = str(sp.get("shot_scale") or "FULL_BODY").upper()
            if q_scale == "MACRO_DETAIL":
                if body_zone == "footwear":
                    q_cam = f"手机 {sp.get('zoom_factor') or '3x'} 微距近摄({sp.get('focal_equiv') or '75mm f/2.0'})浅景深虚化，斜45°贴近单只鞋面材质、鞋扣/毛绒与鞋底纹路极近微距（绝不拍成双脚并排立正重复低机位格，头部居画幅外）"
                else:
                    q_cam = f"手机 {sp.get('zoom_factor') or '3x'} 微距近摄({sp.get('focal_equiv') or '75mm f/2.0'})浅景深虚化，局部面料工艺与材质细节特写（聚焦局部纹理与手部互动，头部居画幅外）"
            elif q_scale == "HAND_DETAIL":
                q_cam = f"手机 {sp.get('zoom_factor') or '2.5x'} 手部微距({sp.get('focal_equiv') or '60mm f/2.0'})浅景深虚化，手部交互与穿戴细节特写（聚焦手部与单品，头部居画幅外）"
            elif q_scale == "HEAD_CLOSEUP":
                q_cam = f"手机 {sp.get('zoom_factor') or '2x'} 人像长焦({sp.get('focal_equiv') or '50mm f/2.0'})浅景深虚化，头肩近景特写（不强求露鞋）"
            elif q_scale == "CHEST_HALF":
                if body_zone == "lower_body":
                    q_cam = f"手机 {sp.get('zoom_factor') or '2x'} 中近景焦段({sp.get('focal_equiv') or '50mm f/2.2'})浅景深虚化，腰胯与上身至大腿中近景插袋、腰头走线与垂坠感特写（绝不只拍脸不露裤腰）"
                else:
                    q_cam = f"手机 {sp.get('zoom_factor') or '2x'} 人像长焦({sp.get('focal_equiv') or '50mm f/2.2'})浅景深虚化，半身特写（不强求露鞋）"
            elif q_scale == "THREE_QUARTER":
                if body_zone == "footwear":
                    q_cam = f"手机 {sp.get('zoom_factor') or '1.5x'} 人文焦段({sp.get('focal_equiv') or '35mm f/2.2'})，坐姿/台阶/倚靠中景斜侧交互抓拍（画面向下完整带出双脚鞋款与下装互动，区别于站桩行走）"
                else:
                    q_cam = f"手机 {sp.get('zoom_factor') or '1.5x'} 人文焦段({sp.get('focal_equiv') or '35mm f/2.2'})，中景七分身抓拍"
            elif q_scale == "SEATED_FULL":
                q_cam = f"手机 {sp.get('zoom_factor') or '1.2x'} 实景坐姿({sp.get('focal_equiv') or '30mm f/2.8'})坐姿全身露鞋（双脚自然踩实地面/阶面带接触阴影）"
            elif q_scale == "LOW_ANGLE_SHOE":
                q_cam = f"手机 {sp.get('zoom_factor') or '0.7x'} 贴地微仰({sp.get('focal_equiv') or '18mm f/2.8'})，双脚上脚实测特写（构图聚焦鞋款与脚踝）"
            elif q_scale.startswith("OBJ_"):
                q_cam = f"手机 {sp.get('zoom_factor') or '1.5x'} 器物实拍({sp.get('focal_equiv') or '35mm f/2.4'})，{sp.get('shot_label') or '静物实景视角'}"
            else:
                q_cam = f"手机 {sp.get('zoom_factor') or '1x'} 主摄({sp.get('focal_equiv') or '26mm f/4.0'})全身穿搭露鞋（双脚稳踩地面带真实接触阴影）"
            raw_q_act = str(sp.get("action_and_hands") or "")
            raw_q_prop = str(sp.get("prop_generic_desc") or "")
            if not allow_uniform_backpack and body_zone != "bag":
                raw_q_act = re.sub(r"[，,]?(?:单肩|双肩|斜挎)?(?:轻)?(?:搭|背)?(?:黑色)?(?:双肩包|单肩包|斜挎包|背包肩带|肩带)", "", raw_q_act).strip("，, ")
                if any(k in raw_q_prop for k in ("背包", "双肩包", "斜挎包", "肩带")):
                    raw_q_prop = ""
            raw_q_act = re.sub(r"^.*?(?:<Picture\s*\d+>|@图\d+)\s*[：:]\s*", "", raw_q_act).strip()
            q_act = _sanitize_safety_prompt_terms(_compact_cn(raw_q_act, 64))
            q_gaze = _sanitize_safety_prompt_terms(_compact_cn(str(sp.get("head_and_gaze") or "神态自然放松"), 56))
            q_prop = f"，{raw_q_prop}" if raw_q_prop else ""
            q_head = (
                f"人物与神态：{q_gaze}；"
                if sp.get("include_persona_ref", True)
                else "局部细节特写（聚焦单品工艺与局部互动，人物头脸自然出画）；"
            )
            align_targets: list[str] = []
            if qi in pose_tag_map:
                align_targets.append(f"动作走势柔和参考 {pose_tag_map[qi]}（{quad_shorts[qi]}参考动势）")
            if qi in env_tag_map:
                align_targets.append(f"实景融入 {env_tag_map[qi]}（{quad_shorts[qi]}实景环境）")
            align_clause = f"，{'，'.join(align_targets)}" if align_targets else ""
            shoe_note = "（务必完整露出双脚主品鞋款）" if (body_zone == "footwear" and prod_mode == "wearable") else ""
            quad_lines.append(
                f"{qi+1}. {quad_names[qi]}（镜头{qi+1} · {sp.get('shot_label') or ''} · {q_cam}）：{q_head}动作 {q_act}{q_prop}{shoe_note}{align_clause}。"
            )
        if has_pose_ref and has_env_ref:
            pose_pair_short = "、".join(f"{quad_shorts[qi]}({pose_tag_map[qi]})" for qi in active_pose_indices)
            quad_intro = f"四格分镜按【左上 → 右上 → 左下 → 右下】顺序逐格融入实景空镜（{env_ref_range}），其中 {pose_pair_short} 柔和参考对应线稿动势，其余格自由生动抓拍，100% 满幅铺满至格子最边缘："
        elif has_pose_ref:
            pose_pair_short = "、".join(f"{quad_shorts[qi]}({pose_tag_map[qi]})" for qi in active_pose_indices)
            quad_intro = f"四格分镜按【左上 → 右上 → 左下 → 右下】顺序抓拍（其中 {pose_pair_short} 柔和参考对应线稿动势，其余格自由自然抓拍），100% 满幅铺满至格子最边缘："
        elif has_env_ref:
            quad_intro = f"四格分镜按【左上 → 右上 → 左下 → 右下】顺序逐格融入对应实景空镜（{env_ref_range}），全部自由生动抓拍，100% 满幅铺满至格子最边缘："
        else:
            quad_intro = "四格分镜按以下四个互补视角无缝铺满全格："
        if prod_mode == "wearable":
            light_sense = "室内柔和窗光与环境自然明暗反差" if is_indoor_grid else "自然天光光影反差、环境反射色溢"
            grid_closing_req = (
                "最终成片要求：四格呈现出同一位普通素人在同一片真实生活场景中几分钟内用手机随手切换焦段抓拍的日常晒单组图，"
                f"具备{light_sense}、真实皮肤肌理与织物折痕，全图零文字、零边框、零网格缝隙。"
            )
        else:
            grid_closing_req = (
                "最终成片要求：四格呈现出同一件核心器物/小包在同一片真实生活桌面或户外台面环境中用手机切换多角度近摄抓拍的买家实测组图"
                "（可出现自然手持/陪拍但绝不强加全身大模特），具备真实环境光影、接触阴影与表面质感，全图零文字、零边框、零网格缝隙。"
            )
        grid_prompt = _sanitize_safety_prompt_terms(
            f"{depollution_header}\n"
            f"{dir_clause}\n"
            "【4K 2×2 无缝四宫格实拍生图任务】：生成一张 3:4 竖版超高分辨率 2×2 四宫格朋友手机日常抓拍种草组图"
            "（严格 50%:50% 零间距紧贴排布，每格满幅铺满到图像边缘，绝对禁止任何白边、黑边框、网格十字分割线、圆角留白或拼贴边框）。\n"
            f"{ref_guide_line}\n"
            f"{anchor_block}\n"
            f"{quad_intro}\n"
            + "\n".join(quad_lines) + "\n"
            + grid_closing_req
            + f"{extra_rules_block}"
        )
        return {"grid_prompt": grid_prompt, "single_prompts": {}, "pure_cn_prompts": {}, "shots_plan": shots_plan}

    return {"grid_prompt": "", "single_prompts": single_prompts, "pure_cn_prompts": pure_cn_prompts, "shots_plan": shots_plan}


def build_copywriting_input(
    payload: dict[str, Any],
    mv_meta: dict[str, Any],
    slot_num: int,
    orthogonal_dir: dict[str, str],
    archetype: dict[str, Any],
    rec_lora: dict[str, Any],
    primary_hex: str,
    color_bucket: str,
    spec_materials: str,
    body_zone: str,
    target_age_group: str,
    image_paths: Optional[list[str]] = None,
) -> dict[str, Any]:
    raw_props = payload.get("props")
    props: dict[str, Any] = dict(raw_props) if isinstance(raw_props, dict) else {}
    if spec_materials and "材质" not in props:
        props["材质"] = spec_materials
    sku_name = str(payload.get("sku_name") or "").strip()
    collected_title = str(payload.get("collected_title") or sku_name).strip()
    return {
        "sku_fact_anchor": {
            "sku_id": str(payload.get("sku_id") or ""),
            "sku_name": sku_name,
            "collected_title": collected_title,
            "brand": str(payload.get("brand") or ""),
            "cat_l1": str(payload.get("cat_l1") or "运动户外"),
            "cat_l2": str(payload.get("cat_l2") or ""),
            "cat_l3": str(payload.get("cat_l3") or payload.get("category") or ""),
            "body_zone": body_zone,
            "target_age_group": target_age_group,
            "props": props,
        },
        "multiview_meta": {
            "verified_views": mv_meta.get("verified_views") or ["front"],
            "has_back": bool(mv_meta.get("has_back", False)),
            "has_side": bool(mv_meta.get("has_side", True)),
            "clean_anchor": bool(mv_meta.get("clean_anchor", False)),
        },
        "cropped_4_images": image_paths or [],
        "slot_index": slot_num,
        "orthogonal_direction": orthogonal_dir,
        "archetype": str(archetype.get("name") or ""),
        "sampled_color": {"hex": primary_hex, "bucket": color_bucket},
        "recommended_lora": rec_lora,
        "title": "",
        "alt_titles": [],
        "body_text": "",
        "overlay_headline": "",
        "overlay_tags": [],
    }


def _find_upstream_spec(mv_path: Optional[Path], explicit_spec: Optional[str]) -> dict[str, Any]:
    if explicit_spec:
        sp = Path(explicit_spec).expanduser()
        if sp.is_file():
            try:
                return json.loads(sp.read_text(encoding="utf-8"))
            except Exception:
                return {}
    if mv_path:
        stem = mv_path.stem
        candidates = [
            mv_path.parent / ".multiview_work" / stem / "spec.json",
            mv_path.parent.parent / ".multiview_work" / stem / "spec.json",
            mv_path.parent / f"{stem}_spec.json",
        ]
        for cp in candidates:
            if cp.is_file():
                try:
                    return json.loads(cp.read_text(encoding="utf-8"))
                except Exception:
                    pass
    return {}


def orchestrate_payload(payload: dict[str, Any]) -> dict[str, Any]:
    """核心纯编排入口：接收后端/CLI 规范字典，返回完整 v4.0.0 Stdout JSON 契约（向后兼容历史字段）。"""
    sku_id = str(payload.get("sku_id") or "").strip()
    sku_name = str(payload.get("sku_name") or "").strip()
    collected_title = str(payload.get("collected_title") or "").strip()
    brand = str(payload.get("brand") or "").strip()
    cat_l3 = str(payload.get("cat_l3") or payload.get("category") or "").strip()
    props = payload.get("props")
    if isinstance(props, str) and props.strip():
        try:
            parsed_props = json.loads(props)
            props = parsed_props if isinstance(parsed_props, dict) else {}
        except Exception:
            props = {}
    elif not isinstance(props, dict):
        props = {}

    raw_mv = str(payload.get("multiview_path") or "").strip()
    mv_path = Path(raw_mv).expanduser() if raw_mv else None
    if not sku_name:
        sku_name = mv_path.stem if mv_path else (collected_title or sku_id or "核心商品")

    spec = _find_upstream_spec(mv_path, payload.get("spec_json"))
    raw_mv_meta = payload.get("multiview_meta") if isinstance(payload.get("multiview_meta"), dict) else {}
    mv_meta = normalize_multiview_meta(
        raw_meta=raw_mv_meta,
        spec=spec,
        cli_verified_views=payload.get("verified_views"),
        cli_clean_anchor=bool(payload.get("clean_anchor", False)),
    )
    has_back = bool(mv_meta["has_back"])

    body_zone = infer_sku_body_zone(f"{sku_name} {collected_title}".strip(), cat_l3, props)
    prod_mode = "object" if body_zone == "object" else detect_product_mode(sku_name, cat_l3, collected_title, props)
    rec_lora = recommended_lora_for_mode(prod_mode)
    garment_profile = detect_garment_and_object_profile(
        sku_name=sku_name,
        cat_l3=cat_l3,
        props=props,
        spec=spec,
        collected_title=collected_title,
    )

    target_persona_info = infer_sku_target_persona(f"{sku_name} {collected_title}".strip(), props)
    target_age_group = target_persona_info["target_age_group"]
    target_gender = target_persona_info["target_gender"]

    fallback_text = " ".join([
        sku_name,
        collected_title,
        str(payload.get("multiview_summary") or ""),
        json.dumps(props, ensure_ascii=False),
    ])
    primary_hex, color_bucket = sample_multiview_primary_color(
        mv_path,
        fallback_text=fallback_text,
        hint_hex=str(payload.get("primary_hex") or payload.get("primaryHex") or ""),
        hint_bucket=str(payload.get("color_bucket") or payload.get("colorBucket") or ""),
    )

    assets_idx_raw = str(payload.get("assets_index_path") or "").strip()
    assets_idx_path = Path(assets_idx_raw) if assets_idx_raw else None
    bundle = load_assets_and_defaults(assets_idx_path)
    if prod_mode == "object" and isinstance(bundle.get("category_shot_recipes"), dict):
        garment_profile["carrier_profile"] = _infer_object_carrier_profile(
            cat_l3, f"{sku_name} {collected_title}".strip(), bundle=bundle
        )

    seed_key = sku_id or (mv_path.stem if mv_path else sku_name)
    seed_int = int(hashlib.md5(seed_key.encode("utf-8")).hexdigest()[:8], 16)
    regen_nonce = int(payload.get("regen_nonce") or 0)
    if regen_nonce > 0:
        seed_int = (seed_int + regen_nonce * 9973) & 0xFFFFFFFF
    slot_num = max(1, min(5, int(payload.get("slot_index") or 1)))
    slot_idx = slot_num - 1
    orthogonal_dir = ORTHOGONAL_DIRECTIONS[slot_idx]

    color_matrix = bundle.get("color_harmony_matrix") or {}
    raw_color_rule = select_color_harmony_rule(
        color_matrix=color_matrix,
        cat_l3=cat_l3,
        body_zone=body_zone,
        prod_mode=prod_mode,
        primary_hex=primary_hex,
        color_bucket=color_bucket,
        seed_int=seed_int,
        slot_idx=slot_idx,
    )
    color_rule = resolve_zone_color_rule(raw_color_rule, body_zone, color_bucket, primary_hex)

    mode_archetypes = [a for a in bundle["archetypes"] if a.get("mode") == prod_mode] or bundle["archetypes"]
    hint_archs = [a for a in mode_archetypes if cat_l3 and cat_l3 in (a.get("categories_hint") or [])]
    aff_tags = set(garment_profile.get("scene_affinity_tags") or [])
    if hint_archs and slot_idx % 2 == 0:
        archetype = hint_archs[0]
    elif prod_mode == "wearable" and (aff_tags & {"mountain_trail", "forest_trail", "running_track"}):
        outdoor_archs = [a for a in mode_archetypes if a.get("id") in ("outdoor_trail", "street_candid", "park_bench")] or mode_archetypes
        archetype = outdoor_archs[(seed_int + slot_idx) % len(outdoor_archs)]
    else:
        archetype = mode_archetypes[(seed_int + slot_idx) % len(mode_archetypes)]

    use_visual_assets = True if payload.get("use_visual_assets") is None else bool(payload.get("use_visual_assets"))
    sku_history = dict(payload.get("sku_history")) if isinstance(payload.get("sku_history"), dict) else {}
    audit_feedback = payload.get("audit_feedback") if isinstance(payload.get("audit_feedback"), dict) else {}
    if audit_feedback:
        rej_sgs = [str(x).strip() for x in (audit_feedback.get("rejected_scene_groups") or []) if str(x).strip()]
        rej_pus = [str(x).strip() for x in (audit_feedback.get("rejected_pose_uids") or []) if str(x).strip()]
        if rej_sgs:
            sku_history["rejected_scene_groups"] = list(dict.fromkeys([*(sku_history.get("rejected_scene_groups") or []), *rej_sgs]))
        if rej_pus:
            sku_history["rejected_pose_uids"] = list(dict.fromkeys([*(sku_history.get("rejected_pose_uids") or []), *rej_pus]))
    used_persona_ids = {
        str(x).strip() for x in (sku_history.get("used_persona_ids") or []) if str(x).strip()
    }

    # 先基于 SKU 锁定的人设性别与年龄段选定 persona_card（并排除同 SKU 已用素人）
    persona = select_persona_card(
        list(bundle["persona_cards"]),
        target_persona_info,
        seed_int,
        slot_idx,
        used_persona_ids=used_persona_ids,
    )
    effective_gender = persona["gender"] if prod_mode == "wearable" else "通用"
    persona_image_path = str(persona.get("file_path") or "").strip() if (use_visual_assets and prod_mode == "wearable") else ""

    env_mode = str(payload.get("env_mode") or "multi_angle").strip().lower()
    if env_mode not in ("multi_angle", "single"):
        env_mode = "multi_angle"

    lighting_style = str(payload.get("lighting_style") or "jd_daylight").strip().lower()
    if lighting_style not in ("jd_daylight", "blue_hour_flash", "night_flash"):
        lighting_style = "jd_daylight"

    run_mode = str(payload.get("mode") or "single").strip().lower()
    if run_mode not in ("grid", "single"):
        run_mode = "single"

    # 空快照门禁：当系统快照存在但视觉资产库全空，且 use_visual_assets=True 时，禁止回退 default_assets.json
    snapshot_empty_blocked = bool(use_visual_assets and bundle.get("snapshot_empty"))
    if snapshot_empty_blocked:
        admitted = False
        skip_reason = "当前系统实拍视觉资产库为空，请先导入实拍视觉资产包后再预览配方与生图。"
        ranked_envs = []
    else:
        # v3.3 场景准入门禁：若为室内/专项器物或跨形态空镜库缺失匹配场景，直接返回 SKIPPED
        admitted, skip_reason, ranked_envs = check_scene_admission(
            bundle=bundle,
            prod_mode=prod_mode,
            body_zone=body_zone,
            cat_l3=cat_l3,
            garment_profile=garment_profile,
            env_mode=env_mode,
            lighting_style=lighting_style,
            use_visual_assets=use_visual_assets,
        )
    if not admitted:
        cand_envs_skip, _ = build_candidate_envs_and_poses(
            ranked_envs=ranked_envs,
            bundle=bundle,
            prod_mode=prod_mode,
            body_zone=body_zone,
            effective_gender=effective_gender,
            target_age_group=target_age_group,
            has_back=has_back,
            garment_profile=garment_profile,
            picked_env=None,
            cat_l3=cat_l3,
        )
        vlm_skip_ctx = {
            "multiview_path": str(mv_path) if mv_path else "",
            "garment_profile": garment_profile,
            "body_zone": body_zone,
            "candidate_envs": cand_envs_skip,
            "candidate_poses": [],
            "skipped": True,
            "skip_reason": skip_reason,
            "vlm_url_used": str(payload.get("vlm_url") or ""),
            "vlm_reintegration_applied": False,
        }
        return {
            "version": VERSION,
            "status": "SKIPPED",
            "skipped": True,
            "skip_reason": skip_reason,
            "mode": run_mode,
            "fusion_mode": "skipped",
            "env_mode": env_mode,
            "env_variant": "",
            "slot_index": slot_num,
            "product_mode": prod_mode,
            "body_zone": body_zone,
            "body_zone_label": BODY_ZONE_LABELS_CN.get(body_zone, body_zone),
            "target_age_group": target_age_group,
            "target_gender": target_gender,
            "persona_image_path": "",
            "garment_profile": garment_profile,
            "orthogonal_direction": orthogonal_dir,
            "archetype_id": archetype["id"],
            "archetype_name": archetype["name"],
            "sampled_color": {"hex": primary_hex, "bucket": color_bucket},
            "color_harmony_rule": {} if snapshot_empty_blocked else color_rule,
            "persona": None if snapshot_empty_blocked else persona,
            "camera_rule": None,
            "lighting_rule": None,
            "camera_lighting": {},
            "multiview_meta": mv_meta,
            "grid_prompt": "",
            "single_prompts": {},
            "pure_cn_prompts": {},
            "shots_plan": [],
            "pose_paths": [],
            "composed_pose_2x2_path": "",
            "env_sheet_path": "",
            "candidate_envs": cand_envs_skip,
            "candidate_poses": [],
            "vlm_reintegration_context": vlm_skip_ctx,
            "selected_assets": {
                "pose_uids": [],
                "pose_urls": [],
                "env_uid": "",
                "env_url": "",
                "env_variant": "",
                "env_group_views": [],
                "env_sheets": [],
                "used_pose_grid": False,
                "used_env_sheet": False,
                "persona_card": None,
                "camera_card": None,
                "camera_rule": None,
                "lighting_rule": None,
                "color_card": None if snapshot_empty_blocked else color_rule,
            },
            "recommended_lora": rec_lora,
            "copywriting_input": None,
        }

    override_env_uid = str(payload.get("override_env_uid") or "").strip()
    disallow_seated = bool(payload.get("disallow_seated", False))
    product_visual_facts = _sanitize_product_visual_facts(str(payload.get("product_visual_facts") or ""))
    env_visual_facts = str(payload.get("env_visual_facts") or "").strip()
    shot1_anchor_ready = bool(payload.get("shot1_anchor_ready", False))
    allow_uniform_backpack = bool(payload.get("allow_uniform_backpack", False))
    allow_face_occluding_props = bool(payload.get("allow_face_occluding_props", False))
    vf = spec.get("visual_facts") or {}
    logo_desc = str(
        payload.get("logo_desc")
        or mv_meta.get("logo_desc")
        or mv_meta.get("logo_fact")
        or vf.get("logo_fact")
        or vf.get("logo_or_markings")
        or spec.get("logoFact")
        or ""
    ).strip()
    product_text_spec = str(
        payload.get("product_text_fact")
        or mv_meta.get("product_text_fact")
        or vf.get("product_text")
        or spec.get("productTextFact")
        or ""
    ).strip()
    if product_text_spec and _infer_has_visible_logo(None, product_text_spec) is not False and product_text_spec not in logo_desc:
        if not logo_desc or _infer_has_visible_logo(None, logo_desc) is False:
            logo_desc = f"商品文字：{product_text_spec}"
        else:
            logo_desc = f"{logo_desc}；商品文字：{product_text_spec}"
    raw_has_logo = payload.get("has_visible_logo")
    if raw_has_logo is None:
        raw_has_logo = mv_meta.get("has_visible_logo")
    if raw_has_logo is None and bool(mv_meta.get("clean_anchor")) and not logo_desc:
        raw_has_logo = False
    has_visible_logo = _infer_has_visible_logo(raw_has_logo, logo_desc)

    locked_pose_slots_raw = payload.get("locked_pose_slots")
    locked_pose_slots: Optional[list[str]] = (
        [str(x or "").strip() for x in locked_pose_slots_raw[:4]]
        if isinstance(locked_pose_slots_raw, list) and len(locked_pose_slots_raw) == 4
        else None
    )
    locked_pose_uids = [str(x).strip() for x in (payload.get("locked_pose_uids") or []) if str(x).strip()]
    locked_env_uids = [str(x).strip() for x in (payload.get("locked_env_uids") or []) if str(x).strip()]
    pose_metas = []
    env_meta = None
    env_group_views = []
    locked_env_order = False
    if use_visual_assets and locked_env_uids:
        env_uid_map = {
            str(e.get("asset_uid") or "").strip(): e
            for e in (bundle.get("env_sheets") or [])
            if str(e.get("asset_uid") or "").strip()
        }
        matched_locked_envs = [env_uid_map[u] for u in locked_env_uids if u in env_uid_map]
        if len(matched_locked_envs) == len(locked_env_uids):
            env_group_views = matched_locked_envs
            env_meta = matched_locked_envs[0]
            locked_env_order = len(matched_locked_envs) == 4
    if use_visual_assets and (not disallow_seated) and locked_pose_slots is not None:
        pose_uid_map = {
            str(p.get("asset_uid") or "").strip(): p
            for p in (bundle.get("poses") or [])
            if str(p.get("asset_uid") or "").strip()
        }
        if all((not u or u in pose_uid_map) for u in locked_pose_slots):
            pose_metas = [(pose_uid_map[u] if u else None) for u in locked_pose_slots]
    elif use_visual_assets and (not disallow_seated) and locked_pose_uids:
        pose_uid_map = {
            str(p.get("asset_uid") or "").strip(): p
            for p in (bundle.get("poses") or [])
            if str(p.get("asset_uid") or "").strip()
        }
        matched_locked_poses = [pose_uid_map[u] for u in locked_pose_uids if u in pose_uid_map]
        if len(matched_locked_poses) == len(locked_pose_uids) and len(matched_locked_poses) == 4:
            pose_metas = matched_locked_poses

    if len(pose_metas) < 4 or env_meta is None:
        sel_poses, sel_env = select_poses_and_env(
            bundle=bundle,
            archetype=archetype,
            cat_l3=cat_l3,
            prod_mode=prod_mode,
            body_zone=body_zone,
            effective_gender=effective_gender,
            target_age_group=target_age_group,
            has_back=has_back,
            seed_int=seed_int,
            slot_idx=slot_idx,
            use_visual_assets=use_visual_assets,
            env_mode=env_mode,
            garment_profile=garment_profile,
            ranked_envs=ranked_envs,
            lighting_style=lighting_style,
            override_env_uid=override_env_uid,
            disallow_seated=disallow_seated,
            sku_history=sku_history,
            randomize_order=(str(payload.get("mode") or "single").strip().lower() != "single"),
        )
        if len(pose_metas) < 4:
            pose_metas = sel_poses
        if env_meta is None:
            env_meta = sel_env
    if not env_group_views:
        env_group_views = (
            select_env_group_views(
                bundle,
                env_meta,
                env_mode=env_mode,
                lighting_style=lighting_style,
                seed_int=seed_int,
                slot_idx=slot_idx,
                global_env_uid_counts=(sku_history or {}).get("global_env_uid_counts"),
            )
            if use_visual_assets
            else []
        )

    camera_rules = list(bundle.get("camera_rules") or bundle.get("camera_lighting_cards") or [])
    env_has_seating_cov = bool(env_meta.get("has_seating")) if env_meta else True
    default_cover_scale = resolve_body_zone_shot_specs(
        body_zone,
        slot_idx,
        env_has_seating=env_has_seating_cov,
        seed_int=seed_int,
        randomize_order=(str(payload.get("mode") or "single").strip().lower() != "single"),
    )[0]["shot_scale"]
    p0_scale = str((pose_metas[0] or {}).get("shot_scale") or "").strip().upper() if pose_metas else ""
    cover_scale = p0_scale if p0_scale in VALID_SHOT_SCALES else default_cover_scale
    camera_rule = select_camera_rule(camera_rules, body_zone, cover_scale, seed_int, slot_idx)
    lighting_rules = list(bundle.get("lighting_rules") or [])
    lighting_rule = select_lighting_rule(lighting_rules, env_meta, body_zone, prod_mode, seed_int, slot_idx)
    camera = {
        **camera_rule,
        "light": lighting_rule.get("light_direction") or camera_rule.get("light") or "",
        "color_rule": lighting_rule.get("color_rule") or camera_rule.get("color_rule") or "",
        "lighting_tag": lighting_rule.get("lighting_tag") or "",
        "lighting_title": lighting_rule.get("title") or "",
        "prompt_only": True,
    }

    vf = spec.get("visual_facts") or {}
    absent_facts = [str(x) for x in (vf.get("verified_absent") or [])]
    spec_materials = str(vf.get("materials") or props.get("材质") or props.get("面料") or "").strip()
    run_mode = str(payload.get("mode") or "single").strip().lower()
    if run_mode not in ("grid", "single"):
        run_mode = "single"

    mv_summary = _sanitize_product_visual_facts(str(payload.get("multiview_summary") or ""))
    extra_rules = str(payload.get("extra_skill_rules") or "").strip()
    if run_mode == "grid" and mv_summary and mv_summary not in extra_rules:
        summary_rule = f"多视图结构核验摘要：{mv_summary}"
        extra_rules = f"{summary_rule}\n{extra_rules}" if extra_rules else summary_rule
    audit_notes_clean: list[str] = []
    if audit_feedback:
        seen_an: set[str] = set()
        for raw_n in [*(audit_feedback.get("notes") or []), *(audit_feedback.get("reasons") or [])]:
            s = str(raw_n or "").strip()
            if s and s not in seen_an:
                seen_an.add(s)
                audit_notes_clean.append(s)
        if audit_notes_clean:
            fb_line = f"【人工审核驳回定向修正指令】：请严格规避以下历史驳回问题：{'；'.join(audit_notes_clean[:6])}。"
            extra_rules = f"{extra_rules}\n{fb_line}" if extra_rules else fb_line

    prompts_res = compile_prompts(
        sku_name=sku_name,
        mode=run_mode,
        prod_mode=prod_mode,
        body_zone=body_zone,
        color_rule=color_rule,
        archetype=archetype,
        persona=persona,
        camera=camera,
        absent_facts=absent_facts,
        spec_materials=spec_materials,
        pose_metas=pose_metas,
        env_meta=env_meta,
        multiview_meta=mv_meta,
        orthogonal_dir=orthogonal_dir,
        use_visual_assets=use_visual_assets,
        extra_skill_rules=extra_rules,
        env_group_views=env_group_views,
        camera_rules=camera_rules,
        lighting_rule=lighting_rule,
        target_age_group=target_age_group,
        seed_int=seed_int,
        slot_idx=slot_idx,
        garment_profile=garment_profile,
        lighting_style=lighting_style,
        product_visual_facts=product_visual_facts,
        env_visual_facts=env_visual_facts,
        shot1_anchor_ready=shot1_anchor_ready,
        allow_uniform_backpack=allow_uniform_backpack,
        has_visible_logo=has_visible_logo,
        logo_desc=logo_desc,
        allow_face_occluding_props=allow_face_occluding_props,
        locked_env_order=locked_env_order,
        effective_gender=effective_gender,
        locked_pose_slots=locked_pose_slots,
    )

    shots_plan_out = prompts_res.get("shots_plan") or []
    active_pose_sp = [
        sp for sp in shots_plan_out
        if sp.get("use_pose_ref") is not False and str(sp.get("pose_path") or "").strip()
    ]
    pose_paths = [str(sp.get("pose_path") or "") for sp in active_pose_sp]
    pose_uids = [str(sp.get("pose_uid") or "") for sp in active_pose_sp]
    pose_urls = [str(sp.get("pose_url") or "") for sp in active_pose_sp]
    env_sheet_path = env_meta["file_path"] if env_meta else ""
    env_uid = env_meta["asset_uid"] if env_meta else ""
    env_url = env_meta["file_url"] if env_meta else ""

    composed_pose_path = ""
    compose_warnings: list[str] = []
    compose_dir_raw = str(payload.get("compose_out_dir") or "").strip()
    if compose_dir_raw:
        compose_warnings = _maybe_render_photographer_shot_assets(
            prompts_res.get("shots_plan") or [],
            Path(compose_dir_raw).expanduser(),
        )
    if run_mode == "grid" and compose_dir_raw:
        grid_pose_inputs = [
            str(sp.get("recomposed_pose_path") or sp.get("pose_path") or "").strip()
            for sp in (prompts_res.get("shots_plan") or [])[:4]
        ]
        grid_pose_inputs = [p for p in grid_pose_inputs if p and Path(p).expanduser().is_file()]
        if len(grid_pose_inputs) < 4:
            grid_pose_inputs = [
                str(p or "").strip()
                for p in pose_paths[:4]
                if str(p or "").strip() and Path(str(p).strip()).expanduser().is_file()
            ]
        if len(grid_pose_inputs) == 4:
            out_p = Path(compose_dir_raw).expanduser() / f"composed_pose_2x2_slot{slot_num}.png"
            maybe_composed = compose_2x2_pose_grid_if_available(grid_pose_inputs, out_p)
            if maybe_composed:
                composed_pose_path = maybe_composed

    norm_payload = dict(payload)
    norm_payload.update({
        "sku_id": sku_id,
        "sku_name": sku_name,
        "collected_title": collected_title or sku_name,
        "brand": brand,
        "cat_l3": cat_l3,
        "props": props,
    })
    copy_input = build_copywriting_input(
        payload=norm_payload,
        mv_meta=mv_meta,
        slot_num=slot_num,
        orthogonal_dir=orthogonal_dir,
        archetype=archetype,
        rec_lora=rec_lora,
        primary_hex=primary_hex,
        color_bucket=color_bucket,
        spec_materials=spec_materials,
        body_zone=body_zone,
        target_age_group=target_age_group,
        image_paths=payload.get("cropped_4_images") or [],
    )
    if isinstance(copy_input, dict) and audit_notes_clean:
        copy_input["audit_feedback_notes"] = audit_notes_clean[:6]

    env_group_views_out = [
        {
            "assetUid": str(v.get("asset_uid") or ""),
            "asset_uid": str(v.get("asset_uid") or ""),
            "title": _clean_env_title(str(v.get("title") or "")) or str(v.get("title") or ""),
            "viewIndex": int(v.get("view_index") or 1),
            "view_index": int(v.get("view_index") or 1),
            "sceneGroupId": str(v.get("scene_group_id") or ""),
            "scene_group_id": str(v.get("scene_group_id") or ""),
            "envVariant": str(v.get("env_variant") or ""),
            "env_variant": str(v.get("env_variant") or ""),
            "lightingTag": str(v.get("lighting_tag") or ""),
            "lighting_tag": str(v.get("lighting_tag") or ""),
            "file_path": str(v.get("file_path") or ""),
            "fileUrl": str(v.get("file_url") or ""),
            "file_url": str(v.get("file_url") or ""),
        }
        for v in env_group_views[:4]
    ]
    active_env_variant = str((env_meta or {}).get("env_variant") or "")

    if run_mode == "grid":
        if not use_visual_assets:
            fusion_mode = "grid"
        elif prod_mode == "object":
            fusion_mode = "object-5ref" if bool(env_group_views or env_sheet_path) else "object-1ref"
        else:
            k_pos = len(pose_paths)
            has_ev = bool(env_group_views or env_sheet_path)
            if has_ev and k_pos == 0:
                fusion_mode = "wearable-5ref"
            elif has_ev and 1 <= k_pos <= 3:
                fusion_mode = f"wearable-elastic-{5 + k_pos}ref"
            elif has_ev and k_pos >= 4:
                fusion_mode = "wearable-9ref"
            else:
                fusion_mode = "grid"
    elif prod_mode == "object":
        if use_visual_assets and len(pose_paths) == 4:
            fusion_mode = "object-single-3ref"
        elif use_visual_assets and bool(env_sheet_path):
            fusion_mode = "object-single-2ref"
        else:
            fusion_mode = "object-single-1ref"
    else:
        if use_visual_assets and persona_image_path and len(pose_paths) >= 1 and bool(env_sheet_path):
            fusion_mode = "wearable-single-4ref"
        elif use_visual_assets and len(pose_paths) >= 1 and bool(env_sheet_path):
            fusion_mode = "wearable-single-3ref"
        elif use_visual_assets and (len(pose_paths) >= 1 or bool(env_sheet_path)):
            fusion_mode = "wearable-single-2ref"
        else:
            fusion_mode = "wearable-single-1ref"

    cand_envs, cand_poses = build_candidate_envs_and_poses(
        ranked_envs=ranked_envs,
        bundle=bundle,
        prod_mode=prod_mode,
        body_zone=body_zone,
        effective_gender=effective_gender,
        target_age_group=target_age_group,
        has_back=has_back,
        garment_profile=garment_profile,
        picked_env=env_meta,
        lighting_style=lighting_style,
        cat_l3=cat_l3,
    )
    vlm_url = str(payload.get("vlm_url") or "").strip()
    vlm_ctx: dict[str, Any] = {
        "multiview_path": str(mv_path) if mv_path else "",
        "persona_image_path": persona_image_path,
        "body_zone": body_zone,
        "target_gender": target_gender,
        "target_age_group": target_age_group,
        "garment_profile": garment_profile,
        "candidate_envs": cand_envs,
        "candidate_poses": cand_poses,
        "active_shots": [
            {
                "shot_index": sh.get("shot_index"),
                "shot_scale": sh.get("shot_scale"),
                "head_and_gaze": sh.get("head_and_gaze"),
                "action_and_hands": sh.get("action_and_hands"),
                "pose_uid": sh.get("pose_uid"),
                "env_uid": sh.get("env_uid"),
            }
            for sh in (prompts_res.get("shots_plan") or [])
        ],
        "vlm_url_used": vlm_url,
        "vlm_reintegration_applied": False,
        "vlm_error": "",
    }
    if vlm_url:
        vlm_res = _invoke_optional_vlm_reintegration(vlm_url, vlm_ctx)
        vlm_ctx["vlm_reintegration_applied"] = bool(vlm_res.get("applied"))
        vlm_ctx["vlm_error"] = str(vlm_res.get("error") or "")
        if vlm_res.get("response") is not None:
            vlm_ctx["vlm_response"] = vlm_res["response"]

    if prod_mode == "object" or body_zone == "object":
        pose_plan_mode = "object_0pose"
    elif run_mode == "grid":
        k_pos_mode = len(pose_paths)
        if k_pos_mode >= 3:
            pose_plan_mode = "plan_a_3pose"
        elif k_pos_mode == 2:
            pose_plan_mode = "plan_b_2pose_1free"
        else:
            pose_plan_mode = f"elastic_{k_pos_mode}pose"
    else:
        pose_plan_mode = "single_mode"

    return {
        "version": VERSION,
        "status": "OK",
        "skipped": False,
        "skip_reason": "",
        "mode": run_mode,
        "fusion_mode": fusion_mode,
        "pose_plan_mode": pose_plan_mode,
        "env_mode": env_mode,
        "lighting_style": lighting_style,
        "env_variant": active_env_variant,
        "slot_index": slot_num,
        "product_mode": prod_mode,
        "body_zone": body_zone,
        "body_zone_label": BODY_ZONE_LABELS_CN.get(body_zone, body_zone),
        "target_age_group": target_age_group,
        "target_gender": target_gender,
        "persona_image_path": persona_image_path,
        "garment_profile": garment_profile,
        "orthogonal_direction": orthogonal_dir,
        "archetype_id": archetype["id"],
        "archetype_name": archetype["name"],
        "sampled_color": {
            "hex": primary_hex,
            "bucket": color_bucket,
        },
        "color_harmony_rule": color_rule,
        "persona": persona,
        "camera_rule": camera_rule,
        "lighting_rule": lighting_rule,
        "camera_lighting": camera,
        "multiview_meta": mv_meta,
        "grid_prompt": prompts_res["grid_prompt"],
        "single_prompts": prompts_res["single_prompts"],
        "pure_cn_prompts": prompts_res.get("pure_cn_prompts") or {},
        "shots_plan": prompts_res.get("shots_plan") or [],
        "compose_warnings": compose_warnings,
        "pose_paths": pose_paths,
        "composed_pose_2x2_path": composed_pose_path,
        "env_sheet_path": env_sheet_path,
        "candidate_envs": cand_envs,
        "candidate_poses": cand_poses,
        "vlm_reintegration_context": vlm_ctx,
        "selected_assets": {
            "pose_uids": pose_uids,
            "pose_urls": pose_urls,
            "env_uid": env_uid,
            "env_url": env_url,
            "env_variant": active_env_variant,
            "scene_group_id": str((env_meta or {}).get("scene_group_id") or ""),
            "space_type": _infer_env_space_type(env_meta) if env_meta else "",
            "env_group_views": env_group_views_out,
            "env_sheets": env_group_views_out,
            "used_pose_grid": len(pose_paths) == 4,
            "used_env_sheet": bool(env_sheet_path),
            "persona_card": persona if prod_mode == "wearable" else None,
            "camera_card": camera,
            "camera_rule": camera_rule,
            "lighting_rule": lighting_rule,
            "color_card": color_rule,
        },
        "recommended_lora": rec_lora,
        "consistency_locks": {
            "garment_lock": "multiview_strict_4shot_same_wear_state",
            "companion_outfit_lock": "deterministic_single_color_no_slash_variants",
            "pose_wireframe_lock": "strict_skeleton_match_when_attached" if len(pose_paths) == 4 else "fallback_substyle_actions",
            "persona_consistency_mode": "reference_image_locked" if persona_image_path else "text_anchor_only_recommend_persona_sheet_or_shot1_seed",
            "has_persona_ref_image": bool(persona_image_path),
        },
        "copywriting_input": copy_input,
    }


def _split_grid_2x2_pillow(input_png: Path, out_dir: Path) -> list[str]:
    if not HAS_PIL or not HAS_NUMPY or Image is None or np is None:
        raise RuntimeError("split-grid 需要 Pillow 与 numpy，请使用 uv run --with pillow --with numpy python3 运行，或使用 Go 后端原生切割。")

    def _is_uniform_divider_line(arr_rgb: Any, horizontal: bool, fixed: int, c0: int, c1: int) -> tuple[bool, Any]:
        line = arr_rgb[fixed, c0:c1, :] if horizontal else arr_rgb[c0:c1, fixed, :]
        if len(line) == 0:
            return False, np.zeros(3, dtype=np.float32)
        ptp = np.max(line, axis=0) - np.min(line, axis=0)
        return bool(np.all(ptp <= 22.0)), np.mean(line, axis=0)

    def _detect_center_seam_bounds(arr_rgb: Any, horizontal: bool, outer0: int, outer1: int, cross0: int, cross1: int) -> tuple[int, int]:
        span = outer1 - outer0
        mid = outer0 + span // 2
        if span < 32:
            return mid, mid
        search_half = max(6, int(span * 0.05))
        lo = max(outer0 + 4, mid - search_half)
        hi = min(outer1 - 4, mid + search_half)
        pad_c = max(2, int((cross1 - cross0) * 0.03))
        c0, c1 = cross0 + pad_c, cross1 - pad_c
        if c1 <= c0:
            c0, c1 = cross0, cross1
        best_l, best_r, best_dist = -1, -1, 1 << 30
        x = lo
        while x <= hi:
            ok, col = _is_uniform_divider_line(arr_rgb, horizontal, x, c0, c1)
            if not ok:
                x += 1
                continue
            l_idx, r_idx = x, x + 1
            while l_idx - 1 >= lo:
                ok_l, col_l = _is_uniform_divider_line(arr_rgb, horizontal, l_idx - 1, c0, c1)
                if not ok_l or float(np.max(np.abs(col - col_l))) > 22.0:
                    break
                l_idx -= 1
            while r_idx <= hi:
                ok_r, col_r = _is_uniform_divider_line(arr_rgb, horizontal, r_idx, c0, c1)
                if not ok_r or float(np.max(np.abs(col - col_r))) > 22.0:
                    break
                r_idx += 1
            band_w = r_idx - l_idx
            has_contrast = False
            if l_idx - 2 >= outer0:
                ok_p, col_p = _is_uniform_divider_line(arr_rgb, horizontal, l_idx - 2, c0, c1)
                if not ok_p or float(np.max(np.abs(col - col_p))) > 24.0:
                    has_contrast = True
            if r_idx + 1 < outer1:
                ok_n, col_n = _is_uniform_divider_line(arr_rgb, horizontal, r_idx + 1, c0, c1)
                if not ok_n or float(np.max(np.abs(col - col_n))) > 24.0:
                    has_contrast = True
            if has_contrast and 1 <= band_w <= int(span * 0.08):
                dist = abs((l_idx + r_idx) // 2 - mid)
                if dist < best_dist:
                    best_dist = dist
                    best_l, best_r = l_idx, r_idx
            x = r_idx
        if best_l >= 0 and best_r > best_l:
            aa_pad = min(3, max(1, span // 600))
            lt, rt = best_l - aa_pad, best_r + aa_pad
            if lt > outer0 + 8 and rt < outer1 - 8:
                return lt, rt
            return best_l, best_r
        return mid, mid

    def _trim_uniform_outer_margins(arr_rgb: Any) -> tuple[int, int, int, int]:
        h, w, _ = arr_rgb.shape
        max_tx, max_ty = max(4, int(w * 0.04)), max(4, int(h * 0.04))
        pad_c_y, pad_c_x = max(2, int(h * 0.04)), max(2, int(w * 0.04))

        def _is_border(ok: bool, col: Any) -> bool:
            if not ok:
                return False
            luma = 0.299 * float(col[0]) + 0.587 * float(col[1]) + 0.114 * float(col[2])
            return luma >= 236.0 or luma <= 18.0

        x0, x1, y0, y1 = 0, w, 0, h
        while x0 < max_tx and _is_border(*_is_uniform_divider_line(arr_rgb, False, x0, pad_c_y, h - pad_c_y)):
            x0 += 1
        while w - x1 < max_tx and _is_border(*_is_uniform_divider_line(arr_rgb, False, x1 - 1, pad_c_y, h - pad_c_y)):
            x1 -= 1
        while y0 < max_ty and _is_border(*_is_uniform_divider_line(arr_rgb, True, y0, pad_c_x, w - pad_c_x)):
            y0 += 1
        while h - y1 < max_ty and _is_border(*_is_uniform_divider_line(arr_rgb, True, y1 - 1, pad_c_x, w - pad_c_x)):
            y1 -= 1
        if x0 > 0:
            x0 = min(x0 + 2, w // 4)
        if x1 < w:
            x1 = max(x1 - 2, (w * 3) // 4)
        if y0 > 0:
            y0 = min(y0 + 2, h // 4)
        if y1 < h:
            y1 = max(y1 - 2, (h * 3) // 4)
        return x0, y0, x1, y1

    def _trim_white_borders(cell: Any) -> Any:
        w, h = cell.size
        arr = np.asarray(cell.convert("RGB"), dtype=np.float32)
        luma_arr = 0.299 * arr[:, :, 0] + 0.587 * arr[:, :, 1] + 0.114 * arr[:, :, 2]
        max_trim_x = max(4, int(w * 0.025))
        max_trim_y = max(4, int(h * 0.025))
        x0, x1, y0, y1 = 0, w, 0, h
        while x0 < max_trim_x and (float(np.mean(luma_arr[:, x0])) > 245.0 or float(np.std(luma_arr[:, x0])) < 6.0):
            x0 += 1
        while w - x1 < max_trim_x and (float(np.mean(luma_arr[:, x1 - 1])) > 245.0 or float(np.std(luma_arr[:, x1 - 1])) < 6.0):
            x1 -= 1
        while y0 < max_trim_y and (float(np.mean(luma_arr[y0, :])) > 245.0 or float(np.std(luma_arr[y0, :])) < 6.0):
            y0 += 1
        while h - y1 < max_trim_y and (float(np.mean(luma_arr[y1 - 1, :])) > 245.0 or float(np.std(luma_arr[y1 - 1, :])) < 6.0):
            y1 -= 1
        pad_x = min(4, max(2, (x1 - x0) // 200))
        pad_y = min(4, max(2, (y1 - y0) // 200))
        return cell.crop((x0 + pad_x, y0 + pad_y, x1 - pad_x, y1 - pad_y))

    out_dir.mkdir(parents=True, exist_ok=True)
    with Image.open(input_png) as im:
        im = im.convert("RGB")
        arr = np.asarray(im, dtype=np.float32)
    ox0, oy0, ox1, oy1 = _trim_uniform_outer_margins(arr)
    vx_left, vx_right = _detect_center_seam_bounds(arr, False, ox0, ox1, oy0, oy1)
    hy_top, hy_bottom = _detect_center_seam_bounds(arr, True, oy0, oy1, ox0, ox1)
    quads = [
        (ox0, oy0, vx_left, hy_top),
        (vx_right, oy0, ox1, hy_top),
        (ox0, hy_bottom, vx_left, oy1),
        (vx_right, hy_bottom, ox1, oy1),
    ]
    outputs: list[str] = []
    with Image.open(input_png) as im:
        im = im.convert("RGB")
        for idx, box in enumerate(quads, 1):
            cell = _trim_white_borders(im.crop(box))
            cw, ch = cell.size
            target_r = TARGET_W / TARGET_H
            cur_r = cw / max(ch, 1)
            if cur_r > target_r:
                nw = int(ch * target_r)
                left = (cw - nw) // 2
                cell = cell.crop((left, 0, left + nw, ch))
            elif cur_r < target_r:
                nh = int(cw / target_r)
                top = (ch - nh) // 2
                cell = cell.crop((0, top, cw, top + nh))
            final_im = cell.resize((TARGET_W, TARGET_H), PIL_LANCZOS)
            dst = out_dir / f"{idx:02d}.png"
            final_im.save(dst, format="PNG")
            outputs.append(str(dst))
    return outputs


def cmd_orchestrate(args: argparse.Namespace) -> int:
    if args.input_file:
        raw_text = Path(args.input_file).expanduser().read_text(encoding="utf-8")
    elif args.json_stdin or not sys.stdin.isatty():
        raw_text = sys.stdin.read()
    else:
        raise ValueError("请通过 --json-stdin 传入标准输入 JSON 或指定 --input-file")
    payload = json.loads(raw_text)
    if not isinstance(payload, dict):
        raise ValueError("输入必须为 JSON 对象")
    if getattr(args, "vlm_url", None) and not payload.get("vlm_url"):
        payload["vlm_url"] = args.vlm_url
    res = orchestrate_payload(payload)
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0


def cmd_plan_post(args: argparse.Namespace) -> int:
    mv_path = Path(args.multiview).expanduser().resolve()
    if not mv_path.is_file():
        raise FileNotFoundError(f"未找到商品多视图: {mv_path}")
    work_dir = Path(args.work_dir).expanduser().resolve()
    work_dir.mkdir(parents=True, exist_ok=True)

    props: dict[str, Any] = {}
    if args.props_json:
        s = args.props_json.strip()
        p = Path(s).expanduser()
        raw_p = p.read_text(encoding="utf-8") if p.is_file() else s
        try:
            obj = json.loads(raw_p)
            if isinstance(obj, dict):
                props = obj
        except Exception:
            props = {}

    assets_idx = args.assets_index or args.asset_dir or ""
    payload = {
        "sku_id": args.sku_id or mv_path.stem,
        "sku_name": args.sku_name or "",
        "collected_title": args.sku_name or "",
        "brand": args.brand or "",
        "cat_l1": "运动户外",
        "cat_l2": "",
        "cat_l3": args.category or "",
        "props": props,
        "multiview_path": str(mv_path),
        "spec_json": args.spec_json or "",
        "verified_views": args.verified_views or "",
        "clean_anchor": bool(args.clean_anchor),
        "slot_index": int(args.slot),
        "mode": args.mode,
        "env_mode": args.env_mode,
        "lighting_style": getattr(args, "lighting_style", "jd_daylight") or "jd_daylight",
        "use_visual_assets": not bool(args.no_visual_assets),
        "assets_index_path": assets_idx,
        "compose_out_dir": str(work_dir),
        "extra_skill_rules": args.extra_skill_rules or "",
        "vlm_url": getattr(args, "vlm_url", "") or "",
    }
    res = orchestrate_payload(payload)
    save_atomic_json(work_dir / "post_plan.json", res)
    if res.get("status") == "SKIPPED":
        print(json.dumps({
            "status": "SKIPPED",
            "skipped": True,
            "skip_reason": res.get("skip_reason") or "",
            "version": res["version"],
            "work_dir": str(work_dir),
            "product_mode": res["product_mode"],
            "body_zone": res["body_zone"],
            "garment_profile": res.get("garment_profile"),
            "post_plan": str(work_dir / "post_plan.json"),
        }, ensure_ascii=False, indent=2))
        return 0
    if res["grid_prompt"]:
        save_atomic_text(work_dir / "prompt_grid.txt", res["grid_prompt"])
    for sh_id, txt in (res.get("single_prompts") or {}).items():
        save_atomic_text(work_dir / f"prompt_{sh_id}.txt", txt)
    for sh_id, txt in (res.get("pure_cn_prompts") or {}).items():
        save_atomic_text(work_dir / f"prompt_{sh_id}_pure_cn.txt", txt)
    if res.get("copywriting_input") is not None:
        save_atomic_json(work_dir / "copywriting_input.json", res["copywriting_input"])
    print(json.dumps({
        "status": "PLANNED",
        "skipped": False,
        "version": res["version"],
        "mode": res["mode"],
        "work_dir": str(work_dir),
        "product_mode": res["product_mode"],
        "body_zone": res["body_zone"],
        "target_age_group": res["target_age_group"],
        "garment_profile": res.get("garment_profile"),
        "slot_index": res["slot_index"],
        "orthogonal_direction": f"{res['orthogonal_direction']['code']} {res['orthogonal_direction']['name']}",
        "sampled_color": f"{res['sampled_color']['hex']} ({res['sampled_color']['bucket']})",
        "archetype": res["archetype_name"],
        "selected_assets": res["selected_assets"],
        "recommended_lora": res["recommended_lora"],
        "copywriting_input": str(work_dir / "copywriting_input.json"),
    }, ensure_ascii=False, indent=2))
    return 0


def cmd_split_grid(args: argparse.Namespace) -> int:
    try:
        outputs = _split_grid_2x2_pillow(Path(args.input).expanduser().resolve(), Path(args.out_dir).expanduser().resolve())
        print(json.dumps({"status": "OK", "outputs": outputs}, ensure_ascii=False, indent=2))
        return 0
    except RuntimeError as exc:
        print(json.dumps({"status": "PIL_REQUIRED", "error": str(exc)}, ensure_ascii=False, indent=2))
        return 2


def normalize_and_render_shots_payload(payload: dict[str, Any]) -> dict[str, Any]:
    """针对已有配方 shots_plan 归一化历史器物四镜景别并补全本地相机取景器与重排构图资源。"""
    raw_shots = payload.get("shots_plan")
    shots_plan: list[dict[str, Any]] = [
        dict(item) for item in raw_shots if isinstance(item, dict)
    ] if isinstance(raw_shots, list) else []
    prod_mode = str(payload.get("product_mode") or "").strip().lower()
    body_zone = str(payload.get("body_zone") or "").strip().lower()
    compose_dir_raw = str(payload.get("compose_out_dir") or "").strip()

    is_obj = (
        prod_mode == "object"
        or body_zone == "object"
        or (
            bool(shots_plan)
            and all(str(s.get("shot_scale") or "").strip().upper().startswith("OBJ_") for s in shots_plan)
        )
    )
    if is_obj:
        obj_slot_scales = ("OBJ_HERO", "OBJ_HAND", "OBJ_SIDE45", "OBJ_MACRO")
        for idx, sh in enumerate(shots_plan):
            shot_idx = int(sh.get("shot_index") or idx + 1)
            lbl = str(sh.get("shot_label") or "")
            if any(k in lbl for k in ("微距", "透镜", "开关", "按键", "细节")):
                target_scale = "OBJ_MACRO"
            elif any(k in lbl for k in ("握持", "点亮", "手持", "拿取")):
                target_scale = "OBJ_HAND"
            elif any(k in lbl for k in ("侧角", "挂载", "俯拍")):
                target_scale = "OBJ_SIDE45"
            elif any(k in lbl for k in ("开箱", "主视角", "陈列")):
                target_scale = "OBJ_HERO"
            else:
                target_scale = obj_slot_scales[(max(1, shot_idx) - 1) % 4]

            cur_scale = str(sh.get("shot_scale") or "").strip().upper()
            need_meta = (
                cur_scale != target_scale
                or not str(sh.get("zoom_factor") or "").strip()
                or not str(sh.get("focal_equiv") or "").strip()
            )
            if need_meta:
                sh["shot_scale"] = target_scale
                meta = _plan_photographer_shot_meta(
                    "object",
                    shot_idx,
                    target_scale,
                    str(sh.get("camera_pitch") or "eye_level"),
                    "object",
                )
                sh["zoom_factor"] = meta["zoom_factor"]
                sh["focal_equiv"] = meta["focal_equiv"]
                sh["camera_pitch_label"] = meta["camera_pitch_label"]
                sh["composition_rule"] = meta["composition_rule"]
                sh["anti_defect_guards"] = meta["anti_defect_guards"]
            if not str(sh.get("body_zone") or "").strip():
                sh["body_zone"] = "object"

    warnings: list[str] = []
    if compose_dir_raw and shots_plan:
        out_dir = Path(compose_dir_raw).expanduser()
        out_dir.mkdir(parents=True, exist_ok=True)
        warnings = _maybe_render_photographer_shot_assets(shots_plan, out_dir)

    return {
        "status": "OK",
        "shots_plan": shots_plan,
        "compose_warnings": warnings,
    }


def cmd_render_shots(args: argparse.Namespace) -> int:
    if args.input_file:
        raw_text = Path(args.input_file).expanduser().read_text(encoding="utf-8")
    elif args.json_stdin or not sys.stdin.isatty():
        raw_text = sys.stdin.read()
    else:
        raise ValueError("请通过 --json-stdin 传入标准输入 JSON 或指定 --input-file")
    payload = json.loads(raw_text)
    if not isinstance(payload, dict):
        raise ValueError("输入必须为 JSON 对象")
    res = normalize_and_render_shots_payload(payload)
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="京东图文 Prompt 编排引擎 (v4.2.0 · 纯标准库零依赖)")
    sub = p.add_subparsers(dest="cmd", required=True)

    sp_orch = sub.add_parser("orchestrate", help="接收 Stdin JSON 并输出完整 Prompt 编排与资产联动 JSON")
    sp_orch.add_argument("--json-stdin", action="store_true", help="从标准输入读取 JSON 载荷")
    sp_orch.add_argument("--input-file", default=None, help="可选输入 JSON 文件路径")
    sp_orch.add_argument("--vlm-url", default="", help="可选外部多模态重审 HTTP Endpoint URL")

    sp_render = sub.add_parser("render-shots", help="为已有 shots_plan 归一化景别并纯本地合成取景器与重排构图资源")
    sp_render.add_argument("--json-stdin", action="store_true", help="从标准输入读取 JSON 载荷")
    sp_render.add_argument("--input-file", default=None, help="可选输入 JSON 文件路径")

    sp_plan = sub.add_parser("plan-post", help="CLI 模式规划单篇图文 Prompt 与 copywriting_input.json")
    sp_plan.add_argument("--multiview", required=True, help="16:9 商品多视图 PNG 路径")
    sp_plan.add_argument("--sku-id", default="", help="可选 SKU ID")
    sp_plan.add_argument("--brand", default="", help="可选品牌名称")
    sp_plan.add_argument("--sku-name", default="", help="商品名称与核心卖点")
    sp_plan.add_argument("--category", default="", help="三级类目名")
    sp_plan.add_argument("--props-json", default=None, help="可选商详属性 JSON 字符串或文件路径")
    sp_plan.add_argument("--spec-json", default=None, help="可选上游 multiview spec.json 路径")
    sp_plan.add_argument("--verified-views", default=None, help="可选实证视角，如 front,side")
    sp_plan.add_argument("--clean-anchor", action="store_true", help="声明上游为无字净板模式")
    sp_plan.add_argument("--asset-dir", default=None, help="本地实拍资产库目录")
    sp_plan.add_argument("--assets-index", default=None, help="系统 index_snapshot.json 路径")
    sp_plan.add_argument("--no-visual-assets", action="store_true", help="禁用系统线稿/空镜资产，仅用 Picture 1 编排")
    sp_plan.add_argument("--extra-skill-rules", default="", help="附加知识库/技能规则文本")
    sp_plan.add_argument("--slot", type=int, default=1, help="槽位号 (1-5)")
    sp_plan.add_argument("--mode", choices=["single", "grid"], default="single")
    sp_plan.add_argument("--env-mode", choices=["multi_angle", "single"], default="multi_angle", help="空镜模式：同景多视角轮换(multi_angle) 或 单张固定空镜(single)")
    sp_plan.add_argument("--lighting-style", choices=["jd_daylight", "blue_hour_flash", "night_flash"], default="jd_daylight", help="光影风格：京东合规日间(jd_daylight) / 蓝调压光(blue_hour_flash) / 纯黑夜景硬光(night_flash)")
    sp_plan.add_argument("--vlm-url", default="", help="可选外部多模态重审 HTTP Endpoint URL")
    sp_plan.add_argument("--work-dir", required=True)

    sp_split = sub.add_parser("split-grid", help="对 2x2 四宫格图执行智能去缝净切（需 Pillow）")
    sp_split.add_argument("--input", required=True)
    sp_split.add_argument("--out-dir", required=True)
    return p


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    if args.cmd == "orchestrate":
        return cmd_orchestrate(args)
    if args.cmd == "render-shots":
        return cmd_render_shots(args)
    if args.cmd == "plan-post":
        return cmd_plan_post(args)
    if args.cmd == "split-grid":
        return cmd_split_grid(args)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
