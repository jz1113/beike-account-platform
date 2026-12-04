#!/usr/bin/env python3
"""
京东图文 Prompt 编排引擎 (prompt_orchestrator.py · v3.0)

核心升级 (v3.0):
  - 默认 mode="single"（单图四镜头直出），同时保留 mode="grid" 兼容
  - 6 大部位域精准识别 infer_sku_body_zone(sku_name, cat_l3, props):
    headwear | handwear | upper_body | lower_body | footwear | object
  - SKU 优先的性别与年龄段锁定 infer_sku_target_persona(sku_name, props):
    先锁定 middle_aged / youth / young_adult 与 男/女 性别，先选 persona_card，
    再仅从兼容 gender & body_zone 的线稿池抽取 4 个镜头线稿（严禁线稿性别反向覆盖商品）
  - 部位专属 4 镜头构图策略与部位自适应色卡解析 (zone_overrides[body_zone])
  - 穿戴单镜头 4 参精确引用 (<Picture 1> 多视图, <Picture 2> 人设实图, <Picture 3> 动作线稿, <Picture 4> 纯净空镜)
    及无头微距动态降参 (include_persona_ref=false)、器物 2 参路由 (<Picture 1>, <Picture 2>)
  - 100% 兼容系统裸 /usr/bin/python3（零第三方依赖），同时向下兼容 v2.2 资产快照字段

子命令:
  orchestrate --json-stdin   读取标准输入 JSON，输出结构化 Prompt 编排结果 JSON（供 Go 后端直接调用）
  plan-post                  CLI 方式规划单篇 4 图方案并落盘 post_plan.json / copywriting_input.json
  split-grid                 对已生成 2x2 四宫格图执行 RGB 中缝净切（需 Pillow + numpy 环境）
"""

from __future__ import annotations

import argparse
import hashlib
import json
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
from pathlib import Path
from typing import Any, Optional

try:
    from PIL import Image, ImageDraw, ImageFilter, ImageFont  # type: ignore
    HAS_PIL = True
except ImportError:
    Image = None  # type: ignore
    ImageDraw = None  # type: ignore
    ImageFilter = None  # type: ignore
    ImageFont = None  # type: ignore
    HAS_PIL = False

try:
    import numpy as np  # type: ignore
    HAS_NUMPY = True
except ImportError:
    np = None  # type: ignore
    HAS_NUMPY = False


SKILL_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_ASSETS_PATH = SKILL_ROOT / "resources" / "default_assets.json"
VERSION = "3.8.0"
TARGET_W, TARGET_H = 1440, 1920

VALID_BODY_ZONES = ("headwear", "handwear", "upper_body", "lower_body", "footwear", "object")

OBJECT_KEYWORDS = (
    "户外照明", "头灯", "露营灯", "手电", "营地灯", "照明", "探照灯", "强光灯",
    "水杯", "保温杯", "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "露营桌", "营地车",
    "相机", "耳机", "音箱", "平板", "电脑", "键盘", "电源", "移动电源", "器材", "厨具", "锅",
    "户外工具", "登山杖", "充气垫", "防潮垫", "望远镜",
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
    *UPPER_BODY_KEYWORDS, *LOWER_BODY_KEYWORDS, *FOOTWEAR_KEYWORDS, "袜", "护膝", "发带", "眼镜", "墨镜",
)

# 11 大类目显式形态表（优先按精准类目裁定，防止长商品名关键词串扰）
EXPLICIT_CATEGORY_MODE: dict[str, str] = {
    "户外照明": "object",
    "帐篷/垫子": "object",
    "户外工具": "object",
    "露营桌椅": "object",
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


def _is_env_compatible_with_mode(env: dict[str, Any], prod_mode: str) -> bool:
    """严格校验空镜与商品形态（wearable vs object）是否匹配，杜绝跨形态错配。"""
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

EXPLICIT_CATEGORY_ZONE: dict[str, str] = {
    "户外照明": "object",
    "帐篷/垫子": "object",
    "户外工具": "object",
    "露营桌椅": "object",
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
}

BODY_ZONE_LABELS_CN: dict[str, str] = {
    "headwear": "帽饰头戴",
    "handwear": "手部穿戴",
    "upper_body": "上装外套",
    "lower_body": "裤装下装",
    "footwear": "运动鞋靴",
    "object": "户外器物",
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
            "shot_scale": "CHEST_HALF",
            "shot_label": "胸上半身抬手展示手套",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区手套正反主视图",
            "desc": "胸上半身正面微斜侧实拍，双手自然抬至胸前舒适高度展示佩戴后的手套版型、五指剪裁灵活性与腕口收口贴合度；双手必须完整出镜，严禁插兜、严禁拍鞋",
            "forbidden": "严禁双手插兜遮挡手套，严禁拍摄鞋子",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "HAND_DETAIL",
            "shot_label": "握登山杖/骑行把实测",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["HAND_DETAIL", "MACRO_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "上半区手背与掌心视图",
            "desc": "无头手部实测近景特写，佩戴商品手套真实抓握无标户外登山杖手柄或骑行车把，直观检验虎口耐磨贴合度与防滑抓握力；严禁插兜、严禁拍鞋",
            "forbidden": "严禁手插兜，严禁出现多余人脸或鞋子",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "HAND_DETAIL",
            "shot_label": "掌心展示/整理防风扣实拍",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["THREE_QUARTER", "HAND_DETAIL", "CHEST_HALF", "SEATED_FULL"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与侧视图",
            "desc": "户外徒步穿戴实景切换动作（与镜头1/2角度明显区隔：整理腕口防风卡扣、拉动拉链或展开掌心朝前展示防风防滑面），配搭低饱和户外外套袖口利落露出手套；严禁插兜、严禁拍鞋",
            "forbidden": "严禁重复镜头1胸前双抬手姿态，严禁双手插兜，严禁拍摄鞋履",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "指尖触屏/掌心防滑微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区掌心防滑纹与面料微距框",
            "desc": "纯手部超近景微距特写，拇指食指灵巧捏合或微屈手掌清晰展示掌心防滑硅胶压纹、指腹触屏导电布片、腕口防风罗纹与内里锁温抓绒质感；严禁出现人脸与鞋子",
            "forbidden": "纯局部微距严禁画人脸，严禁拍鞋",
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
            "desc": "全身自然站走抓拍（从头顶至徒步鞋完整入画），露出户外长裤与徒步鞋，人物占画幅约 22%~28%、头顶留白约 30%，26mm f/4.0 三分构图展现上衣版型与环境空间纵深",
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
            "desc": "无头局部近景微距实拍，手指轻触或拉动门襟防水拉链、袖口魔术贴调节袢、压胶接缝或充绒面料质感细节；严禁拍鞋与多余人脸",
            "forbidden": "纯局部微距严禁画人脸，严禁拍鞋",
        },
    ],
    "lower_body": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身正面腿型展示",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正面裤型主视图",
            "desc": "正面全身平视或微仰5°抓拍，短款素色上装完整露出腰线，清晰展示裤管直筒/微阔垂坠线条、臀胯余量与裤脚齐踝比例",
            "forbidden": "上衣不可过长遮盖裤腰与臀线",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "THREE_QUARTER",
            "shot_label": "迈步侧斜裤型动态",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY", "SEATED_FULL"],
            "include_persona_ref": True,
            "view_ref": "上半区侧视图与45°前斜侧视图",
            "desc": "自然迈步瞬间45°前斜侧抓拍，聚焦腰臀至裤脚动态摆幅，真实展现膝部立体裁剪活动量、侧袋结构与行进间垂顺质感",
            "forbidden": "严禁上衣遮挡腰部裤型主视觉",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "SEATED_FULL",
            "shot_label": "台阶坐姿屈膝版型",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "城市石阶或长椅自然坐姿屈膝斜伸腿，真实检验裤腰弹力贴合、膝部屈伸不紧绷以及坐下后裤脚自然垂落堆叠态",
            "forbidden": "坐姿不可截断小腿与裤脚",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "腰头抽绳/束脚加绒微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "HAND_DETAIL"],
            "include_persona_ref": False,
            "view_ref": "下半区腰头抽绳与面料微距框",
            "desc": "无头局部近景微距实拍，手部轻拉裤腰松紧抽绳、轻抚侧袋拉链走线或翻展束脚口加绒内里与防风外层编织肌理；严禁出现多余人脸",
            "forbidden": "纯局部微距严禁画人脸",
        },
    ],
    "footwear": [
        {
            "shot_index": 1,
            "shot": "P1",
            "shot_scale": "LOW_ANGLE_SHOE",
            "shot_label": "低机位双脚迈步特写",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["LOW_ANGLE_SHOE", "FULL_BODY"],
            "include_persona_ref": False,
            "view_ref": "上半区左侧0°正视图与45°斜侧鞋型图",
            "desc": "低机位贴地平拍或30°俯斜拍双脚迈步上脚特写（无头局部，聚焦小腿下段至地面），一前一后自然踩踏路面完整露出一整双鞋的鞋头弧度、鞋带系统、侧帮流线与中底厚度；严禁截断鞋底或只拍上半身",
            "forbidden": "严禁截断双脚或鞋底，严禁只拍上半身",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "FULL_BODY",
            "shot_label": "全身露鞋比例穿搭",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "完整全身构图实拍（从头顶至鞋底100%完整保留，底部留出8%~12%地面空间），以利落九分/直筒裤配低饱和素色上装完整露出双脚鞋履，直观体现上脚显比例效果；严禁截断双脚",
            "forbidden": "严禁裁切脚踝以下鞋子，严禁过长裤脚遮盖鞋面",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "SEATED_FULL",
            "shot_label": "台阶坐姿侧展鞋底",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "LOW_ANGLE_SHOE", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正侧鞋型与鞋底结构图",
            "desc": "户外石阶或木台自然坐姿，一脚稳踩台阶、另一脚微抬或斜侧前伸踩于下一级台阶，清晰展露鞋侧流线、后跟TPU稳定支撑与大底侧面厚度；严禁截断双脚",
            "forbidden": "严禁截断双脚，严禁上半身半截图",
        },
        {
            "shot_index": 4,
            "shot": "P4",
            "shot_scale": "MACRO_DETAIL",
            "shot_label": "鞋面网布/大底齿纹微距",
            "pose_slot": "DETAIL_POV",
            "preferred_scales": ["MACRO_DETAIL", "LOW_ANGLE_SHOE"],
            "include_persona_ref": False,
            "view_ref": "下半区鞋面材质与鞋底纹路微距框",
            "desc": "贴地近景微距聚焦单只或错落双只鞋履，高清呈现鞋面透气工程网布/压胶支撑条、中底缓震颗粒纹理与外底防滑抓地齿纹；严禁出现多余人脸",
            "forbidden": "纯局部微距严禁画人脸，严禁截断鞋身",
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
            "secondary_garment_desc": "炭灰无标户外长裤",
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
            "outerwear_desc": "浅燕麦/冷米灰短款无标夹克或卫衣（下摆不过臀，完整露腰线裤型）",
            "inner_layer_hex": "#F7F7F5",
            "inner_layer_desc": "极简纯白圆领打底",
            "secondary_garment_hex": "#E4E1DA",
            "secondary_garment_desc": "浅中性色上装配搭深色主品长裤",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "灰白无标基础跑鞋/休闲鞋锚定裤脚",
            "background_hex": "#D2D1CC",
            "background_desc": "浅灰方砖人行道与明亮自然光，凸显深色裤腿垂坠线条",
        },
        "footwear": {
            "outerwear_hex": "#DCDAD4",
            "outerwear_desc": "浅灰/燕麦无标休闲上装，整体低饱和不抢鞋履视线",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "纯白基础圆领打底",
            "secondary_garment_hex": "#C7C3BA",
            "secondary_garment_desc": "浅卡其/浅水洗灰利落九分或微阔无标长裤（裤脚齐踝不遮挡鞋面）",
            "footwear_hex": "#F2F2EE",
            "footwear_desc": "纯白/浅灰极简无标中筒袜衬托深色主品鞋履",
            "background_hex": "#CECCC6",
            "background_desc": "浅灰干净方砖/石阶地面，与深色鞋面和大底齿纹形成高反差轮廓",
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
            "secondary_garment_desc": "深灰无标户外长裤",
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


def infer_sku_body_zone(sku_name: str, cat_l3: str = "", props: Optional[dict[str, Any]] = None) -> str:
    """
    6 大部位域精准识别:
      headwear | handwear | upper_body | lower_body | footwear | object
    优先级: 明确器物类目/头灯手电关键词 -> 明确单品类目 -> 商品名主品词 -> 属性补充。
    """
    cat = (cat_l3 or "").strip()
    name = (sku_name or "").strip()
    props_text = _flatten_props_text(props)
    joined_all = f"{name} {cat} {props_text}".strip()

    # 1. 优先裁定非穿戴器物（特别是"头灯"含头、"手电"含手，必须先拦截为 object）
    if cat in EXPLICIT_CATEGORY_ZONE and EXPLICIT_CATEGORY_ZONE[cat] == "object":
        return "object"
    for kw in OBJECT_KEYWORDS:
        if kw in cat or kw in name:
            return "object"

    # 2. 明确三级类目裁定（注意 "冲锋衣裤" 需结合商品名判断衣或裤）
    if cat in EXPLICIT_CATEGORY_ZONE:
        return EXPLICIT_CATEGORY_ZONE[cat]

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

    if cat == "户外配饰":
        if has_hand_word and not has_hat_word:
            return "handwear"
        if has_hat_word:
            return "headwear"
        if has_hand_word:
            return "handwear"
        if any(k in joined_all for k in ("袜", "护膝", "腿套")):
            return "lower_body"
        return "headwear" if any(k in props_text for k in HEADWEAR_KEYWORDS) else "handwear"

    # 非"户外配饰"但商品名明确卖帽子/手套/鞋/裤/上衣
    if has_hat_word and not has_upper_word:
        return "headwear"
    if has_hand_word and not has_upper_word:
        return "handwear"
    if has_shoe_word and not has_upper_word and not has_lower_word:
        return "footwear"
    if has_lower_word and not has_upper_word:
        return "lower_body"
    if has_upper_word:
        return "upper_body"
    if has_shoe_word:
        return "footwear"
    if has_lower_word:
        return "lower_body"

    # 4. 从 props 中兜底识别
    props_no_hood = _strip_hooded_garment_tokens(props_text)
    if any(kw in props_no_hood for kw in HEADWEAR_KEYWORDS):
        return "headwear"
    if any(kw in props_text for kw in HANDWEAR_KEYWORDS):
        return "handwear"
    if any(kw in props_text for kw in FOOTWEAR_KEYWORDS):
        return "footwear"
    if any(kw in props_text for kw in LOWER_BODY_KEYWORDS):
        return "lower_body"
    if any(kw in props_text for kw in OBJECT_KEYWORDS):
        return "object"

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
    """11 类目 + 6 部位域形态识别（object -> object，其余 5 个穿戴部位域 -> wearable）。"""
    cat = (category or "").strip()
    if cat in EXPLICIT_CATEGORY_MODE:
        return EXPLICIT_CATEGORY_MODE[cat]
    zone = infer_sku_body_zone(f"{sku_name} {collected_title}".strip(), cat, props)
    return "object" if zone == "object" else "wearable"


def _infer_sub_category_style(
    sku_name: str,
    cat_l3: str,
    body_zone: str,
    profile_type: str,
    joined: str,
) -> tuple[str, str]:
    """识别细类款式风格与去 AI 塑料感（De-Slop）物理材质微质感描述。"""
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
    if body_zone == "upper_body":
        jl = joined.lower()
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
            "户外夹克面料真实穿着褶皱与自然缝线张力，保留自然肤质。",
        )
    if body_zone == "lower_body":
        return (
            "softshell_pants",
            "机能软壳或休闲长裤面料呈现膝部立体活动折痕与自然垂坠质感，口袋拉链走线与布面织纹清晰真实，无油腻修图滤镜。",
        )
    if body_zone == "footwear":
        return (
            "trail_shoes",
            "耐磨网布与热压支撑条鞋面肌理清晰，中底缓震细节与深齿防滑大底边缘附着真实路面微尘/细砂质感，五指与踝部解剖结构自然准确。",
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
        "器物金属磨砂/光学透镜/防水胶圈材质肌理与桌面木纹石面触感真实通透，无虚构标签或悬浮噪点。",
    )


def detect_garment_and_object_profile(
    sku_name: str,
    cat_l3: str = "",
    props: Optional[dict[str, Any]] = None,
    spec: Optional[dict[str, Any]] = None,
    collected_title: str = "",
) -> dict[str, Any]:
    """
    v3.3 商品真实结构与场景语义感知:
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

    # 2. 场景亲和标签
    scene_affinity_tags: list[str] = []
    if any(k in joined for k in ("春节", "拜年", "新年", "本命年", "圣诞", "居家", "毛衣", "针织", "羊绒", "纯棉")):
        scene_affinity_tags.extend(["indoor_window", "city_street", "warm_street"])
    if any(k in joined for k in ("冲锋衣", "硬壳", "徒步", "登山", "越野", "山野", "防风防水", "抓绒")):
        scene_affinity_tags.extend(["mountain_trail", "forest_trail", "city_street"])
    if any(k in joined for k in ("跑鞋", "跑步", "马拉松", "夜跑", "塑胶跑道", "缓震")):
        scene_affinity_tags.extend(["running_track", "city_street", "park"])
    if body_zone == "object" or any(k in joined for k in ("头灯", "露营灯", "夜钓", "强光手电", "营地")):
        scene_affinity_tags.extend(["camp_table", "night_trail", "outdoor_rock"])
    if not scene_affinity_tags:
        scene_affinity_tags = ["city_street", "park", "indoor_window"]

    if body_zone == "object":
        sub_style, mat_slop = _infer_sub_category_style(sku_name, cat_l3, body_zone, "general_object", joined)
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
            "recommended_actions": ["桌面C位静置", "单手握持点亮", "侧角挂载", "按键透镜微距"],
            "scene_affinity_tags": scene_affinity_tags,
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

    if cli_verified_views and cli_verified_views.strip():
        for tok in cli_verified_views.split(","):
            t = tok.strip().lower()
            if t in valid_order and t not in views_list:
                views_list.append(t)
    elif isinstance(raw_meta.get("verified_views"), list) and raw_meta["verified_views"]:
        for tok in raw_meta["verified_views"]:
            t = str(tok).strip().lower()
            if t and t not in views_list:
                views_list.append(t)
    elif isinstance(spec.get("multiview_meta"), dict) and spec["multiview_meta"].get("verified_views"):
        for tok in spec["multiview_meta"]["verified_views"]:
            t = str(tok).strip().lower()
            if t and t not in views_list:
                views_list.append(t)
    elif isinstance(spec.get("views"), dict) and spec["views"]:
        vdict = spec["views"]
        if str(vdict.get("front") or "").strip():
            views_list.append("front")
        if str(vdict.get("side") or "").strip():
            views_list.append("side")
        elif str(vdict.get("angle_45") or "").strip():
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


def sample_multiview_primary_color(multiview_path: Optional[Path], fallback_text: str = "") -> tuple[str, str]:
    """从 16:9 多视图上半区立体商品区域采样主色调（自动过滤 #FFFFFF 纯白底，无 PIL 时走纯标准库 PNG 解析/文本兜底）。"""
    if multiview_path and multiview_path.is_file():
        if HAS_PIL and HAS_NUMPY and Image is not None and np is not None:
            try:
                with Image.open(multiview_path) as im:
                    im = im.convert("RGB")
                    w, h = im.size
                    crop = im.crop((int(w * 0.08), int(h * 0.12), int(w * 0.92), int(h * 0.54)))
                    crop = crop.resize((160, 90), Image.Resampling.BILINEAR)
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
                    crop = crop.resize((120, 68), Image.Resampling.BILINEAR)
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
    return "upper_body"


def _resolve_existing_path(raw_path: str, base_dirs: list[Path]) -> str:
    s = str(raw_path or "").strip()
    if not s:
        return ""
    p = Path(s).expanduser()
    if p.is_file():
        return str(p)
    for bd in base_dirs:
        cand = bd / s
        if cand.is_file():
            return str(cand)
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


def _normalize_pose_entry(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("wireframe_path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp:
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
    raw_cats = raw.get("suitable_categories")
    suitable_cats = [str(c).strip() for c in raw_cats if str(c).strip()] if isinstance(raw_cats, list) else []
    if not cat_l3 and suitable_cats:
        cat_l3 = suitable_cats[0]
    pmode = str(raw.get("product_mode") or "").strip()
    if pmode not in ("wearable", "object"):
        pmode = detect_product_mode("", cat_l3)
    shot_scale = _infer_pose_shot_scale(raw)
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
    uid = str(raw.get("asset_uid") or raw.get("pose_id") or Path(fp).stem)
    txt = f"{raw.get('title') or ''} {raw.get('action_prompt_cn') or ''} {raw.get('micro_action_cue') or ''} {raw.get('prop_generic_desc') or ''}"
    is_feminine_pose = any(k in txt for k in ("偏娘", "兰花指", "妩媚", "扭胯", "嘟嘴", "女款"))
    is_youthful_playful = any(k in txt for k in ("比耶", "剪刀手", "吐舌", "卖萌", "歪头卖萌", "单脚踢", "单脚抬起踢出", "跳跃"))
    requires_seating = bool(raw.get("requires_seating")) or shot_scale == "SEATED_FULL" or str(raw.get("slot") or "").upper() == "DYNAMIC_SEATED" or any(
        k in txt for k in ("坐姿", "坐于", "靠坐", "长椅", "石阶", "木椅", "木凳")
    )
    has_baked_bench = bool(raw.get("has_baked_bench")) or any(k in txt for k in ("长椅", "木条长椅", "铁艺长椅", "木质长椅"))
    raw_act = str(raw.get("action_prompt_cn") or "").strip()
    clean_act = _clean_corpus_meta_noise(raw_act)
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
    return {
        "asset_uid": uid,
        "title": str(raw.get("title") or "").strip(),
        "slot": str(raw.get("slot") or "").strip().upper(),
        "body_zone": body_zone,
        "shot_scale": shot_scale,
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
        "hand_gesture": str(raw.get("hand_gesture") or "").strip(),
        "prop_generic_desc": str(raw.get("prop_generic_desc") or "").strip(),
        "expression_cue": str(raw.get("expression_cue") or "").strip(),
        "micro_action_cue": str(raw.get("micro_action_cue") or "").strip(),
        "suitable_categories": raw.get("suitable_categories") or [],
        "suitable_tags": raw.get("suitable_tags") or [],
        "scene_tags": [str(t).strip().lower() for t in (raw.get("scene_tags") or []) if str(t).strip()] if isinstance(raw.get("scene_tags"), list) else [],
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


def _normalize_env_entry(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp:
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
    raw_cats = raw.get("suitable_categories")
    suitable_cats = [str(c).strip() for c in raw_cats if str(c).strip()] if isinstance(raw_cats, list) else []
    if not cat_l3 and suitable_cats:
        cat_l3 = suitable_cats[0]
    pmode = str(raw.get("product_mode") or "").strip()
    if pmode not in ("wearable", "object"):
        pmode = detect_product_mode("", cat_l3)
    zones = raw.get("suitable_zones")
    if isinstance(zones, list):
        norm_zones = [str(z).strip().lower() for z in zones if str(z).strip().lower() in VALID_BODY_ZONES]
    else:
        norm_zones = []
    uid = str(raw.get("asset_uid") or raw.get("post_id") or Path(fp).stem)
    scene_group_id = str(raw.get("scene_group_id") or "").strip()
    view_index = int(raw.get("view_index") or 0)
    m_view = re.search(r"[_-]v(\d+)\b", f"{uid} {Path(fp).stem}", re.IGNORECASE)
    if view_index <= 0:
        view_index = int(m_view.group(1)) if m_view else 1
    if not scene_group_id:
        stripped = re.sub(r"[_-]v\d+$", "", uid, flags=re.IGNORECASE)
        if m_view or "ENV-" in uid.upper():
            scene_group_id = stripped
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

    return {
        "asset_uid": uid,
        "title": str(raw.get("title") or "").strip(),
        "scene_type": str(raw.get("scene_type") or "").strip(),
        "scene_group_id": scene_group_id,
        "view_index": view_index,
        "env_variant": env_variant,
        "lighting_tag": lighting_tag,
        "is_indoor": is_indoor,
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


def _strip_persona_pose_and_smile_pollution(text: str) -> str:
    """剥离人设文本中残留的墨镜/穿搭/假笑（笑意/微笑/笑容）及固化头姿（侧脸远望/微微低头）等污染词。"""
    val = str(text or "").strip()
    if not val:
        return ""
    cleaned = re.sub(r"[她他]?[佩戴戴着戴有][^，；。\n]*(?:墨镜|太阳镜|口罩|面罩)[^，；。\n]*[，；,]?\s*", "", val)
    cleaned = re.sub(r"(?:墨镜|太阳镜|口罩)", "", cleaned)
    # 剥离原实拍人物描述中残留的原穿搭、手持道具及倚靠场景，防止覆盖主品和当前空镜
    cleaned = re.sub(r"[；;，,]?\s*(?:身穿|穿着|外穿|下穿|脚踩|手中拎着|手持|背着|斜倚|坐在|站在)[^。\n]*?(?=[，。；\n]|$)", "", cleaned)
    # 剥离假笑与固化朝向污染词，交由各分镜动作线稿和 _build_shot_gaze_and_action 动态驱动
    cleaned = re.sub(r"[，,；;、]?\s*(?:唇间|嘴角|面带|带着|露出|略带|微露)[^，；。\n]*(?:微微笑意|笑意|微笑|笑容|浅笑|甜笑|露齿笑)[^，；。\n]*", "", cleaned)
    cleaned = re.sub(r"(?:微微笑意|笑意|微笑|笑容|浅笑|甜笑|露齿笑|侧脸远望|微微低头|微微仰头|头微仰|低头垂眸|望向远方)", "", cleaned)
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
        card["age"] = "50岁" if ag == "middle_aged" else ("14岁" if ag == "youth" else "25岁")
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


def _normalize_camera_card(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> dict[str, Any]:
    card = dict(raw)
    raw_img = str(card.get("file_path") or card.get("image_path") or "").strip()
    resolved_fp = _resolve_existing_path(raw_img, base_dirs or []) if raw_img else ""
    card["file_path"] = resolved_fp
    card["file_url"] = str(card.get("file_url") or "").strip()
    card["prompt_only"] = True if "prompt_only" not in card else bool(card.get("prompt_only"))
    # v3.1 纯文本机位规则字段归一化
    bz = card.get("body_zones") or card.get("suitable_zones") or []
    ss = card.get("shot_scales") or card.get("suitable_scales") or []
    card["body_zones"] = [str(z).strip().lower() for z in bz if str(z).strip()] if isinstance(bz, list) else []
    card["shot_scales"] = [str(s).strip().upper() for s in ss if str(s).strip()] if isinstance(ss, list) else []
    if not card.get("focal_length") and card.get("device"):
        card["focal_length"] = str(card["device"])
    if not card.get("device") and card.get("focal_length"):
        card["device"] = str(card["focal_length"])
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
    """加载内置规则骨架 + 后端资产快照 JSON（或本地资产库目录），向后兼容 v2.2 / v3.0 / v3.1。"""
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
            for cand_name in ("03_system_assets_pack", "system_assets_pack"):
                if (p / cand_name).is_dir():
                    pack_dir = p / cand_name
                    break
            resolved_pack = pack_dir.resolve()
            base_dirs = list(dict.fromkeys([
                pack_dir,
                resolved_pack,
                pack_dir / "cards",
                pack_dir / "cards" / "personas",
                pack_dir / "cards" / "cameras",
                pack_dir / "color_harmony",
                pack_dir / "pose_singles",
                pack_dir / "env_sheets",
                *list(resolved_pack.parents)[:4],
            ]))
            ch_p = pack_dir / "color_harmony" / "color_harmony_matrix.json"
            if ch_p.is_file():
                snap_ch = json.loads(ch_p.read_text(encoding="utf-8"))
                if isinstance(snap_ch, dict) and snap_ch:
                    custom_color_loaded = True
                    bundle["color_harmony_matrix"] = _merge_color_matrix(
                        bundle.get("color_harmony_matrix") or {},
                        snap_ch,
                        base_dirs,
                    )
            per_p = pack_dir / "cards" / "persona_cards.json"
            if per_p.is_file():
                raw_per = json.loads(per_p.read_text(encoding="utf-8"))
                if isinstance(raw_per, list) and raw_per:
                    loaded_personas = [_normalize_persona_card(c, base_dirs) for c in raw_per if isinstance(c, dict)]
            cam_rule_p = pack_dir / "cards" / "camera_rules.json"
            cam_legacy_p = pack_dir / "cards" / "camera_lighting_cards.json"
            for cp in (cam_rule_p, cam_legacy_p):
                if cp.is_file():
                    raw_cam = json.loads(cp.read_text(encoding="utf-8"))
                    if isinstance(raw_cam, list) and raw_cam:
                        loaded_cameras = [_normalize_camera_card(c, base_dirs) for c in raw_cam if isinstance(c, dict)]
                        break
            light_rule_p = pack_dir / "cards" / "lighting_rules.json"
            if light_rule_p.is_file():
                raw_light = json.loads(light_rule_p.read_text(encoding="utf-8"))
                if isinstance(raw_light, list) and raw_light:
                    loaded_lightings = [_normalize_lighting_rule(c) for c in raw_light if isinstance(c, dict)]
            pose_idx = pack_dir / "pose_singles" / "pose_index.json"
            if pose_idx.is_file():
                for row in json.loads(pose_idx.read_text(encoding="utf-8")):
                    if isinstance(row, dict):
                        norm = _normalize_pose_entry(row, base_dirs)
                        if norm:
                            poses.append(norm)
            env_idx = pack_dir / "env_sheets" / "env_index.json"
            if env_idx.is_file():
                for row in json.loads(env_idx.read_text(encoding="utf-8")):
                    if isinstance(row, dict):
                        norm = _normalize_env_entry(row, base_dirs)
                        if norm:
                            env_sheets.append(norm)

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
    return bundle


def select_persona_card(
    persona_cards: list[dict[str, Any]],
    target_info: dict[str, Any],
    seed_int: int,
    slot_idx: int,
) -> dict[str, Any]:
    """SKU 优先选人设卡: 先锁 age_group (middle_aged/youth/young_adult)，再锁 gender (男/女/通用)。"""
    target_age = target_info.get("target_age_group") or "young_adult"
    target_gender = target_info.get("target_gender") or "通用"

    age_pool = [c for c in persona_cards if c.get("age_group") == target_age]
    if not age_pool:
        age_pool = [c for c in persona_cards if c.get("age_group") == "young_adult"] or list(persona_cards)

    # 优先选带真实本地实图的人设卡（若同龄同性中同时存在带图卡与兜底纯文本卡）
    if target_gender in ("男", "女"):
        gender_pool = [c for c in age_pool if c.get("gender") == target_gender]
        if gender_pool:
            age_pool = gender_pool

    img_pool = [c for c in age_pool if c.get("file_path") or c.get("file_url")]
    final_pool = img_pool if img_pool else age_pool
    return final_pool[(seed_int // 3 + slot_idx * 2) % len(final_pool)]


def _pose_is_forbidden_for_zone(pose: dict[str, Any], body_zone: str) -> bool:
    pscale = str(pose.get("shot_scale") or "").upper()
    pzone = str(pose.get("body_zone") or "").lower()
    txt = f"{pose.get('title') or ''} {pose.get('action_prompt_cn') or ''}"
    if body_zone in ("headwear", "handwear", "upper_body"):
        if pzone == "footwear" or pscale == "LOW_ANGLE_SHOE":
            return True
        if any(k in txt for k in ("脚部上脚特写", "踩踏", "鞋面", "鞋底", "大底齿纹")):
            return True
    if body_zone == "headwear" and pscale == "FULL_BODY" and pzone != "headwear":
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


def score_env_for_sku(
    env: dict[str, Any],
    prod_mode: str,
    body_zone: str,
    cat_l3: str,
    garment_profile: Optional[dict[str, Any]],
    env_mode: str = "multi_angle",
    lighting_style: str = "jd_daylight",
) -> tuple[float, list[str]]:
    """v3.3 语义空镜评分：结合 product_mode、body_zone、scene_affinity_tags、palettes 明度测光与专项场景门禁。"""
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
    v3.3 场景准入门禁：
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

    if use_visual_assets and all_envs:
        compatible_envs = [e for e in ranked_envs if _is_env_compatible_with_mode(e, prod_mode)]
        if prod_mode == "object" and not compatible_envs:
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

    return True, "", ranked_envs


def _filter_poses_for_context(
    poses: list[dict[str, Any]],
    prod_mode: str,
    body_zone: str,
    effective_gender: str,
    target_age_group: str,
    has_back: bool,
    picked_env: Optional[dict[str, Any]],
    garment_profile: Optional[dict[str, Any]],
) -> list[dict[str, Any]]:
    """按无背面锁 -> 性别/年龄锁 -> 部位域 -> 空镜座椅感知 -> 拉链结构过滤兼容线稿池。"""
    pool = list(poses)
    if prod_mode == "object":
        return [p for p in pool if p.get("body_zone") == "object"]

    if not has_back:
        pool = [p for p in pool if not p.get("has_back_pose")]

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

    zone_poses = [
        p for p in pool
        if p.get("body_zone") == body_zone and not _pose_is_forbidden_for_zone(p, body_zone)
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
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """构建供 VLM 重组或前端展示的 candidate_envs (最多 4 条) 与 candidate_poses (最多 8 条)。"""
    all_envs = list(bundle.get("env_sheets") or ranked_envs or [])
    mode_envs = [e for e in ranked_envs if _is_env_compatible_with_mode(e, prod_mode)]
    candidate_envs: list[dict[str, Any]] = []
    seen_groups: set[str] = set()
    for e in mode_envs:
        gid = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
        if gid and gid in seen_groups:
            continue
        if e.get("env_variant") == "multi_angle":
            homo_views = _collect_homogeneous_group_views(all_envs, e, lighting_style=lighting_style)
            if len(homo_views) < 4:
                continue
        if gid:
            seen_groups.add(gid)
        candidate_envs.append({
            "asset_uid": str(e.get("asset_uid") or ""),
            "title": str(e.get("title") or ""),
            "scene_group_id": str(e.get("scene_group_id") or ""),
            "view_index": int(e.get("view_index") or 1),
            "env_variant": str(e.get("env_variant") or ""),
            "lighting_tag": str(e.get("lighting_tag") or ""),
            "is_indoor": bool(e.get("is_indoor")),
            "has_seating": bool(e.get("has_seating")),
            "has_bench": bool(e.get("has_bench")),
            "env_prompt_cn": str(e.get("env_prompt_cn") or ""),
            "file_path": str(e.get("file_path") or ""),
            "file_url": str(e.get("file_url") or ""),
            "score": round(float(e.get("_semantic_score") or 0.0), 2),
        })
        if len(candidate_envs) >= 4:
            break

    filtered_poses = _filter_poses_for_context(
        poses=list(bundle.get("poses") or []),
        prod_mode=prod_mode,
        body_zone=body_zone,
        effective_gender=effective_gender,
        target_age_group=target_age_group,
        has_back=has_back,
        picked_env=picked_env,
        garment_profile=garment_profile,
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
        and (not str(e.get("file_path") or "").strip() or Path(str(e.get("file_path"))).is_file())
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


def sample_four_views_from_group(
    group_views: list[dict[str, Any]],
    seed_int: int,
    slot_idx: int,
    target_count: int = 4,
) -> list[dict[str, Any]]:
    """
    在同质空镜组内按确定性 seed + slot 无放回抽取 target_count（默认 4）张不重复视角，
    并保持 view_index 升序分配给 4 个镜头。
    """
    if not group_views:
        return []
    ordered = sorted(group_views, key=lambda e: (int(e.get("view_index") or 1), str(e.get("asset_uid") or "")))
    if len(ordered) == target_count:
        return ordered
    if len(ordered) > target_count:
        gid = str(ordered[0].get("scene_group_id") or ordered[0].get("asset_uid") or "group")
        rng = random.Random(f"{gid}:{seed_int}:{slot_idx}")
        picked_indices = sorted(rng.sample(range(len(ordered)), target_count))
        return [ordered[idx] for idx in picked_indices]
    return [ordered[i % len(ordered)] for i in range(target_count)]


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


def _assign_env_views_to_shots(
    views_list: list[dict[str, Any]],
    shot_scales: list[str],
    shot_pitches: Optional[list[str]] = None,
) -> list[Optional[dict[str, Any]]]:
    """根据各镜头的动作景别与 pitch:* 俯仰角将同组空镜视角做无放回最优透视配对；无透视标注时按 view_index 顺序轮转。"""
    if not views_list:
        return [None] * len(shot_scales)
    pitches = list(shot_pitches) if shot_pitches is not None else [""] * len(shot_scales)
    if len(pitches) < len(shot_scales):
        pitches.extend([""] * (len(shot_scales) - len(pitches)))
    has_scale_or_pitch = any(_extract_source_scale(v) or _extract_camera_pitch(v) for v in views_list)
    if not has_scale_or_pitch:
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
        if p:
            return (1, i)
        return (1, i)

    order = sorted(range(len(shot_scales)), key=_assign_priority)
    for idx in order:
        if not remaining:
            remaining = list(views_list)
        tgt = shot_scales[idx]
        tgt_p = pitches[idx]
        best = max(
            remaining,
            key=lambda v: (_env_view_scale_fit_score(v, tgt, target_pitch=tgt_p), -int(v.get("view_index") or 1)),
        )
        assigned[idx] = best
        remaining.remove(best)
    return assigned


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
) -> tuple[list[Optional[dict[str, Any]]], Optional[dict[str, Any]]]:
    """
    v3.5 先选景再定姿：
      1. 支持 override_env_uid（Stage-2 看图重选空镜后回传）与 multi_angle 组内同质 >= 4 张校验；
      2. 无头微距镜（include_persona_ref=False）严格只抽 HEADLESS_SHOT_SCALES，绝不回退半身/全身含头线稿；
      3. 结合空镜 has_seating / disallow_seated 与 garment_profile 筛选并抽取 4 镜头线稿。
    """
    if not use_visual_assets:
        return [], None

    # 1. 先选纯净空镜（支持 Stage-2 override_env_uid -> 同形态 -> cat_l3 -> body_zone/语义评分最高层级）
    all_envs = list(ranked_envs) if ranked_envs is not None else list(bundle.get("env_sheets") or [])
    picked_env: Optional[dict[str, Any]] = None
    ov_uid = str(override_env_uid or "").strip()
    if ov_uid:
        for e in all_envs:
            if str(e.get("asset_uid") or "").strip() == ov_uid and _is_env_compatible_with_mode(e, prod_mode):
                if str(env_mode or "").strip().lower() == "multi_angle" and str(e.get("scene_group_id") or "").strip():
                    if len(_collect_homogeneous_group_views(all_envs, e, lighting_style=lighting_style)) >= 4:
                        picked_env = e
                        break
                else:
                    picked_env = e
                    break
    mode_envs = [e for e in all_envs if _is_env_compatible_with_mode(e, prod_mode)]
    cat_envs = [
        e for e in mode_envs
        if cat_l3 and (e.get("cat_l3") == cat_l3 or cat_l3 in (e.get("suitable_categories") or []))
    ]
    zone_envs = [e for e in mode_envs if body_zone in (e.get("suitable_zones") or [])]
    env_pool = cat_envs or zone_envs or mode_envs
    if picked_env is None and env_pool:
        norm_env_mode = "single" if str(env_mode or "").strip().lower() == "single" else "multi_angle"
        l_style = str(lighting_style or "jd_daylight").strip().lower()
        if norm_env_mode == "multi_angle":
            ma_raw = [e for e in env_pool if e.get("env_variant") == "multi_angle"]
            # 统计每个 scene_group_id 在同质过滤后的有效视角数，严禁 < 4 张的残组入池
            qualified_ma: list[dict[str, Any]] = []
            group_size_cache: dict[tuple[str, bool, str], int] = {}
            for e in ma_raw:
                gid = str(e.get("scene_group_id") or "").strip()
                c_key = (gid, bool(e.get("is_indoor")), str(e.get("env_time_bucket") or "daylight"))
                if c_key not in group_size_cache:
                    group_size_cache[c_key] = len(_collect_homogeneous_group_views(all_envs, e, lighting_style=l_style))
                if group_size_cache[c_key] >= 4:
                    qualified_ma.append(e)
            if qualified_ma:
                env_pool = qualified_ma
            else:
                sg_fallback = [e for e in env_pool if e.get("env_variant") == "single"]
                if sg_fallback:
                    env_pool = sg_fallback
        else:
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
            v1_pool = [e for e in env_pool if int(e.get("view_index") or 1) == 1]
            anchor_pool = v1_pool if v1_pool else env_pool
            scored_pool = []
            for e in anchor_pool:
                sc = e.get("_semantic_score")
                if sc is None:
                    sc, _ = score_env_for_sku(
                        e, prod_mode, body_zone, cat_l3, garment_profile,
                        env_mode=norm_env_mode, lighting_style=l_style,
                    )
                scored_pool.append((float(sc), e))
            max_sc = max(s for s, _ in scored_pool)
            top_tier = [e for s, e in scored_pool if s >= max_sc - 1.5]
            picked_env = top_tier[(seed_int + slot_idx * 5) % len(top_tier)]

    # 2. 基于空镜座椅属性与衣物结构选 4 镜头线稿
    picked_poses: list[Optional[dict[str, Any]]] = []
    all_poses = list(bundle.get("poses") or [])
    if prod_mode == "object":
        obj_poses = [p for p in all_poses if p.get("body_zone") == "object"]
        shot_specs = BODY_ZONE_SHOT_PLANS["object"]
        if obj_poses:
            used_uids: set[str] = set()
            used_paths: set[str] = set()
            for i, sh in enumerate(shot_specs):
                chosen: Optional[dict[str, Any]] = None
                pref_scales = sh.get("preferred_scales") or []
                search_tiers: list[list[dict[str, Any]]] = []
                for sc in pref_scales:
                    sc_list = [p for p in obj_poses if p.get("shot_scale") == sc]
                    if sc_list:
                        if cat_l3:
                            c_sc = [p for p in sc_list if p.get("cat_l3") == cat_l3]
                            if c_sc:
                                search_tiers.append(c_sc)
                        search_tiers.append(sc_list)
                search_tiers.append(obj_poses)
                for tier in search_tiers:
                    unused = [p for p in tier if p.get("asset_uid") not in used_uids and p["file_path"] not in used_paths]
                    if unused:
                        chosen = unused[(seed_int + slot_idx * 7 + i * 3) % len(unused)]
                        used_uids.add(str(chosen.get("asset_uid") or ""))
                        used_paths.add(chosen["file_path"])
                        break
                if chosen is None:
                    for tier in search_tiers:
                        if tier:
                            chosen = tier[(seed_int + slot_idx * 7 + i * 3) % len(tier)]
                            break
                if chosen is not None:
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

        shot_specs = BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"]
        if zone_poses:
            used_uids: set[str] = set()
            used_paths: set[str] = set()
            for i, sh in enumerate(shot_specs):
                chosen: Optional[dict[str, Any]] = None
                pref_scales = list(sh.get("preferred_scales") or [])
                pslot = str(sh.get("pose_slot") or "").upper()
                is_headless_slot = (not bool(sh.get("include_persona_ref", True))) or (
                    str(sh.get("shot_scale") or "").upper() in HEADLESS_SHOT_SCALES
                )
                if (not env_has_seating) and (sh.get("shot_scale") == "SEATED_FULL" or "SEATED_FULL" in pref_scales):
                    pref_scales = [sc for sc in pref_scales if sc != "SEATED_FULL"]
                    for alt_sc in ("THREE_QUARTER", "FULL_BODY", "CHEST_HALF"):
                        if alt_sc not in pref_scales:
                            pref_scales.append(alt_sc)
                    if pslot == "DYNAMIC_SEATED":
                        pslot = "FULL_BODY"
                slot_order = SLOT_FALLBACK_ORDER.get(pslot, [pslot, "FULL_BODY", "THREE_QUARTER", "DETAIL_POV"])

                def _gender_exact(p: dict[str, Any]) -> bool:
                    return effective_gender not in ("男", "女") or p.get("gender") == effective_gender

                def _prefer_unobstructed(cands_list: list[dict[str, Any]]) -> list[dict[str, Any]]:
                    if not sh.get("prefer_unobstructed_face"):
                        return cands_list
                    clean_face = [
                        p for p in cands_list
                        if not any(k in f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}" for k in ("扶帽", "理帽", "压帽", "遮阳"))
                    ]
                    return clean_face if clean_face else cands_list

                headless_pool: list[dict[str, Any]] = []
                if is_headless_slot:
                    headless_pool = [
                        p for p in zone_poses
                        if str(p.get("shot_scale") or "").upper() in HEADLESS_SHOT_SCALES
                    ]
                    if str(sh.get("shot_scale") or "").upper() == "MACRO_DETAIL":
                        headless_pool = [
                            p for p in headless_pool
                            if not any(
                                bad_tok in f"{p.get('title') or ''} {p.get('action_prompt_cn') or ''}"
                                for bad_tok in ("全身", "上身插兜", "腰胯", "双腿")
                            )
                        ]
                non_headless = [
                    p for p in zone_poses
                    if str(p.get("shot_scale") or "").upper() not in HEADLESS_SHOT_SCALES
                ]
                effective_headless = is_headless_slot and bool(headless_pool)
                if effective_headless:
                    candidate_base = headless_pool
                else:
                    candidate_base = non_headless if non_headless else ([] if is_headless_slot else zone_poses)
                    if is_headless_slot and candidate_base:
                        # 方案 A：无真实微距线稿时，切换第 4 张不重复真人线稿
                        pref_scales = ["CHEST_HALF", "THREE_QUARTER", "FULL_BODY", "SEATED_FULL"]
                        if not env_has_seating:
                            pref_scales = [sc for sc in pref_scales if sc != "SEATED_FULL"]
                        pslot = "HALF_BODY"
                        slot_order = SLOT_FALLBACK_ORDER.get(pslot, [pslot, "FULL_BODY", "THREE_QUARTER", "DETAIL_POV"])

                search_tiers: list[list[dict[str, Any]]] = []
                scale_tiers_count = 0
                for g_match in (True, False):
                    for sc in pref_scales:
                        if effective_headless and sc not in HEADLESS_SHOT_SCALES:
                            continue
                        for age_fn in (_age_exact, _age_compatible, lambda _p: True):
                            matched = [
                                p for p in candidate_base
                                if p.get("shot_scale") == sc
                                and (not g_match or _gender_exact(p))
                                and age_fn(p)
                            ]
                            if not matched:
                                continue
                            if cat_l3:
                                cat_matched = [p for p in matched if p.get("cat_l3") == cat_l3]
                                if cat_matched:
                                    search_tiers.append(_prefer_unobstructed(cat_matched))
                            search_tiers.append(_prefer_unobstructed(matched))
                scale_tiers_count = len(search_tiers)

                if not effective_headless:
                    for g_match in (True, False):
                        for target_s in slot_order:
                            for age_fn in (_age_exact, _age_compatible, lambda _p: True):
                                matched = [
                                    p for p in candidate_base
                                    if p.get("slot") == target_s
                                    and (not g_match or _gender_exact(p))
                                    and age_fn(p)
                                ]
                                if not matched:
                                    continue
                                if cat_l3:
                                    cat_matched = [p for p in matched if p.get("cat_l3") == cat_l3]
                                    if cat_matched:
                                        search_tiers.append(cat_matched)
                                search_tiers.append(matched)

                    exact_g_zone = [p for p in candidate_base if _gender_exact(p)]
                    if exact_g_zone:
                        search_tiers.append(exact_g_zone)
                    if candidate_base:
                        search_tiers.append(candidate_base)
                elif candidate_base:
                    search_tiers.append(candidate_base)

                # Module 3：Shot 1/2 优先平视视角(eye_level)稳住封面与近景，Shot 3 优先错开 Shot 1 的 camera_pitch
                if (not effective_headless) and i in (0, 1):
                    eye_tiers = search_tiers[:scale_tiers_count] or search_tiers
                    for tier in eye_tiers:
                        eye_unused = [
                            p for p in tier
                            if p.get("asset_uid") not in used_uids
                            and p["file_path"] not in used_paths
                            and _extract_camera_pitch(p) == "eye_level"
                        ]
                        if eye_unused:
                            chosen = eye_unused[(seed_int + slot_idx * 7 + i * 3) % len(eye_unused)]
                            used_uids.add(str(chosen.get("asset_uid") or ""))
                            used_paths.add(chosen["file_path"])
                            break

                if chosen is None and i == 2 and (not effective_headless) and picked_poses and picked_poses[0] is not None:
                    shot1_pitch = _extract_camera_pitch(picked_poses[0])

                    def _is_staggered_pitch(cand: dict[str, Any]) -> bool:
                        cp = _extract_camera_pitch(cand)
                        if not cp:
                            return False
                        if shot1_pitch in ("", "eye_level"):
                            return cp in ("low_angle_up", "high_angle_down")
                        return cp != shot1_pitch

                    for tier in search_tiers[:scale_tiers_count] or search_tiers:
                        staggered_unused = [
                            p for p in tier
                            if p.get("asset_uid") not in used_uids
                            and p["file_path"] not in used_paths
                            and _is_staggered_pitch(p)
                        ]
                        if staggered_unused:
                            chosen = staggered_unused[(seed_int + slot_idx * 7 + i * 3) % len(staggered_unused)]
                            used_uids.add(str(chosen.get("asset_uid") or ""))
                            used_paths.add(chosen["file_path"])
                            break

                if chosen is None:
                    for tier in search_tiers:
                        unused = [
                            p for p in tier
                            if p.get("asset_uid") not in used_uids and p["file_path"] not in used_paths
                        ]
                        if unused:
                            chosen = unused[(seed_int + slot_idx * 7 + i * 3) % len(unused)]
                            used_uids.add(str(chosen.get("asset_uid") or ""))
                            used_paths.add(chosen["file_path"])
                            break

                if chosen is None and not effective_headless:
                    for tier in search_tiers:
                        if tier:
                            chosen = tier[(seed_int + slot_idx * 7 + i * 3) % len(tier)]
                            break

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
) -> list[dict[str, Any]]:
    """
    输出 4 张与 4 镜头一一对应的场景图（剔除同组跨室内外/跨昼夜混串视角）：
    - single 模式：4 镜头固定共用 picked_env；
    - multi_angle 模式：同组同质视角内按 seed_int + slot_idx 无放回抽取 4 张不重复视角（不足 4 张时按序轮换补齐）。
    """
    if not picked_env:
        return []
    if str(env_mode or "").strip().lower() == "single":
        return [picked_env, picked_env, picked_env, picked_env]
    gid = str(picked_env.get("scene_group_id") or "").strip()
    if not gid:
        return [picked_env, picked_env, picked_env, picked_env]
    all_envs = list(bundle.get("env_sheets") or [])
    homogeneous = _collect_homogeneous_group_views(all_envs, picked_env, lighting_style=lighting_style)
    if not homogeneous:
        return [picked_env, picked_env, picked_env, picked_env]
    return sample_four_views_from_group(homogeneous, seed_int=seed_int, slot_idx=slot_idx, target_count=4)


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

    # 第二优先级：仅在通用基础色桶内按 base_bucket/bucket 兜底，绝对不串用异类目色卡
    uni_pool = [c for c in norm_cards if bool(c.get("is_universal"))]
    if uni_pool:
        for card in uni_pool:
            if str(card.get("base_bucket") or "").lower() == target_bucket or str(card.get("bucket") or "").lower() == target_bucket:
                return dict(card)
        return dict(uni_pool[0])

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
) -> str:
    """按售卖部位生成不抢主品的确定性单色单款陪衬穿搭（4图全程零换色换款）。"""
    lock = lambda v: _lock_deterministic_companion_text(str(v or ""), seed_int, slot_idx)
    if body_zone == "object":
        return (
            f"陈列台面与背景协调：台面选用{lock(color_rule.get('secondary_garment_desc') or '干净浅木纹桌面')}（{color_rule.get('secondary_garment_hex') or '#8B8D8B'}），"
            f"背景色调接近 {color_rule.get('background_hex') or '#C8C6C0'}（{lock(color_rule.get('background_desc') or '')}），绝不堆砌无关杂物。"
        )
    if body_zone == "headwear":
        return (
            f"配饰专属确定性中性陪衬穿搭（4图全程穿同一套不换款，绝对不抢头部主品帽子风头）："
            f"外套穿{lock(color_rule.get('outerwear_desc'))}（{color_rule.get('outerwear_hex')}），"
            f"内搭{lock(color_rule.get('inner_layer_desc'))}（{color_rule.get('inner_layer_hex')}），"
            f"下装{lock(color_rule.get('secondary_garment_desc'))}（{color_rule.get('secondary_garment_hex')}），全部无商标无印花。"
        )
    if body_zone == "handwear":
        return (
            f"手部配饰专属确定性中性陪衬穿搭（4图全程穿同一套不换款，突出手套与腕口）："
            f"上身外穿{lock(color_rule.get('outerwear_desc'))}（{color_rule.get('outerwear_hex')}，袖口利落露出手套腕口），"
            f"内搭{lock(color_rule.get('inner_layer_desc'))}（{color_rule.get('inner_layer_hex')}），"
            f"下装{lock(color_rule.get('secondary_garment_desc'))}（{color_rule.get('secondary_garment_hex')}），严禁双手插兜。"
        )
    if body_zone == "lower_body":
        return (
            f"下装裤型专属确定性陪衬穿搭（4图全程穿同一套不换款，完整露腰线不遮裤型）："
            f"上身搭短款无标{lock(color_rule.get('outerwear_desc'))}（{color_rule.get('outerwear_hex')}）配{lock(color_rule.get('inner_layer_desc'))}（{color_rule.get('inner_layer_hex')}），"
            f"脚穿{lock(color_rule.get('footwear_desc'))}（{color_rule.get('footwear_hex')}）锚定裤脚。"
        )
    if body_zone == "footwear":
        return (
            f"鞋履专属确定性陪衬穿搭（4图全程穿同一套不换款，利落露踝/鞋面不遮鞋身）："
            f"上装穿{lock(color_rule.get('outerwear_desc'))}（{color_rule.get('outerwear_hex')}）配{lock(color_rule.get('inner_layer_desc'))}（{color_rule.get('inner_layer_hex')}），"
            f"裤装穿{lock(color_rule.get('secondary_garment_desc'))}（{color_rule.get('secondary_garment_hex')}，裤脚自然齐踝不盖鞋面），"
            f"袜口选用{lock(color_rule.get('footwear_desc'))}（{color_rule.get('footwear_hex')}）。"
        )
    # upper_body
    return (
        f"上装专属确定性低饱和陪衬穿搭（4图全程穿同一套下装鞋袜不换款，严禁叠穿其他外套覆盖主品上衣）："
        f"内搭{lock(color_rule.get('inner_layer_desc'))}（{color_rule.get('inner_layer_hex')}），"
        f"下装{lock(color_rule.get('secondary_garment_desc'))}（{color_rule.get('secondary_garment_hex')}），"
        f"鞋履{lock(color_rule.get('footwear_desc'))}（{color_rule.get('footwear_hex')}）。"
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
    """若系统装有 Pillow 且指定了 compose_out_dir，可直接合成 2400x3200 2x2 线稿板；无 Pillow 时交由 Go 后端原生合成。"""
    if not HAS_PIL or Image is None or len(pose_paths) < 4:
        return None
    CW, CH = 1200, 1600
    grid = Image.new("RGB", (CW * 2, CH * 2), (255, 255, 255))
    for i, raw_p in enumerate(pose_paths[:4]):
        gx, gy = (i % 2) * CW, (i // 2) * CH
        with Image.open(raw_p) as im:
            cell = im.convert("RGB").resize((CW, CH), Image.Resampling.LANCZOS)
            grid.paste(cell, (gx, gy))
    out_path.parent.mkdir(parents=True, exist_ok=True)
    grid.save(out_path, format="PNG")
    return str(out_path)


def _is_headless_shot(shot_scale: str, matched_pose: Optional[dict[str, Any]]) -> bool:
    if matched_pose:
        head_dir = str(matched_pose.get("head_direction") or "")
        if "无头" in head_dir or "不露脸" in head_dir:
            return True
        pscale = str(matched_pose.get("shot_scale") or "").upper()
        if pscale in HEADLESS_SHOT_SCALES:
            return True
        if pscale in ("HEAD_CLOSEUP", "CHEST_HALF", "THREE_QUARTER", "FULL_BODY", "SEATED_FULL"):
            return False
    return shot_scale in HEADLESS_SHOT_SCALES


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


def _build_persona_accessory_clause(persona: dict[str, Any], body_zone: str) -> str:
    """生成角色配饰规范：upper_body 解除配饰死锁，允许极简无标单侧徒步背包肩带轻搭外肩。"""
    acc = str(persona.get("accessories") or "").strip()
    if body_zone == "upper_body":
        base_rule = (
            "在不遮挡胸前刺绣/印花与主门襟拉链的前提下，允许自然随性状态"
            "（如允许极简纯黑/深灰无任何字标的单侧徒步背包肩带轻搭外肩压出真实受力衣褶，严禁斜跨胸前遮挡胸标或编造墨镜/帽子）"
        )
        if acc and acc != "无":
            return f"配饰保留{acc}并保持自然随性（{base_rule}）"
        return f"配饰自然随性（{base_rule}）"
    return f"配饰仅用{acc or '无'}"


def _format_camera_and_lighting_text(cam_rule: dict[str, Any], light_rule: dict[str, Any], env_ord_ref: str = "") -> str:
    cam_title = _clean_corpus_meta_noise(str(cam_rule.get("title") or cam_rule.get("id") or "原生手持机位")) or "原生手持机位"
    cam_dev = _clean_corpus_meta_noise(str(cam_rule.get("device") or cam_rule.get("focal_length") or "iPhone 24mm–28mm 原生手持直拍")) or "iPhone 24mm–28mm 原生手持直拍"
    cam_angle = str(cam_rule.get("angle") or "").strip()
    cam_dof = str(cam_rule.get("dof") or "真实手机物理深景深").strip()
    cam_frame = str(cam_rule.get("framing_rule") or cam_rule.get("composition_rule") or "").strip()
    cam_parts = [f"{cam_title}（{cam_dev}"]
    if cam_angle:
        cam_parts.append(cam_angle)
    cam_parts.append(cam_dof)
    if cam_frame:
        cam_parts.append(cam_frame)
    cam_str = _sanitize_realism_rule_text("，".join(cam_parts) + "）", env_ord_ref=env_ord_ref)

    l_title = _clean_corpus_meta_noise(str(light_rule.get("title") or light_rule.get("id") or "户外自然天光")) or "户外自然天光"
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
    light_str = _sanitize_realism_rule_text("，".join(l_parts), env_ord_ref=env_ord_ref)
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


def _custom_action_fallback(
    body_zone: str,
    sub_style: str,
    shot_idx: int,
    env_has_seating: bool,
) -> str:
    """当资产库未提供具体手部动作词时，按部位×服饰细类生成精准、不重复复读的手部与体态微交互。"""
    if body_zone == "upper_body":
        if sub_style == "hardshell_jacket":
            return {
                1: "双手自然轻插裤袋或单手轻扶斜挎包织带，肩背舒展站立或缓步前行，挺括展现硬壳肩线与下摆落位",
                2: "单手抬起轻整防风高立领或轻捏胸侧压胶拉链头，另一手自然垂落",
                3: "斜侧迈步或借助实景台阶自然屈肘交叠双臂，展示硬壳肘部立体裁剪余量" if env_has_seating else "实景自然迈步斜侧抓拍，单手轻插裤袋或微理连帽帽檐，展现硬壳肩袖动态轮廓",
                4: "纯手部近景微距：指尖轻触胸前压胶防水拉链与袖口魔术贴调节袢（无头局部特写）",
            }.get(shot_idx, "自然站立展示硬壳版型")
        if sub_style == "down_coat":
            return {
                1: "双臂自然放松垂落，迈步时单手轻插外兜展示羽绒充盈蓬松轮廓与下摆比例",
                2: "单手轻整理立领/防风门襟或轻按充绒面料展现高蓬松回弹质感",
                3: "自然斜侧站走或借助实景石阶轻坐，展现肩背余量不臃肿",
                4: "纯手部近景微距：手指轻按高蓬松羽绒格压线与门襟暗扣拉链（无头局部特写）",
            }.get(shot_idx, "自然站立展示充绒廓形")
        if sub_style in ("pullover_crewneck", "pullover_hoodie"):
            return {
                1: "双肩松弛下沉，单手自然轻插裤袋迈步抓拍，展现落肩垂坠版型",
                2: "单手轻挽罗纹袖口或轻理圆领罗纹领缘，另一手自然垂放",
                3: "七分身舒展站立或轻缓迈步，微摆臂展现面料自然垂坠与下摆罗纹",
                4: "纯手部微距特写：指腹轻抚领口/袖口针织罗纹包边与胸前印花走线（无头局部特写）",
            }.get(shot_idx, "自然站立展现落肩版型")
        return {
            1: "正面微斜自然站走，单手轻插裤袋展现肩线与门襟版型",
            2: "单手轻整衣领或门襟，另一手自然放松垂落",
            3: "斜侧自然迈步或依托实景阶面展示肩背余量",
            4: "纯手部近景特写：轻触门襟拉链五金与袖口走线肌理",
        }.get(shot_idx, "自然站走展示上装")
    if body_zone == "lower_body":
        return {
            1: "短款上装完整露出裤腰线，双脚一前一后自然站立显腿长直筒比例",
            2: "迈步瞬间前腿微曲，单手轻理裤腰抽绳或侧袋拉链展示膝部立体裁剪",
            3: "借助实景台阶自然屈膝坐姿或迈步大跨度展示裤腿垂坠感" if env_has_seating else "实景迈大步动态抓拍，充分展现裤管摆幅与膝部立体余量",
            4: "纯手部微距：手指轻拉裤腰抽绳或轻触大腿侧袋拉链走线（无头局部特写）",
        }.get(shot_idx, "自然站立展示裤型")
    if body_zone == "footwear":
        return {
            1: "低机位贴地抓拍双脚前后迈步瞬间，完整露出一整双鞋头至后跟大底轮廓",
            2: "全身自然站立或迈步，利落裤脚齐踝完全不遮挡鞋面与鞋口",
            3: "一脚稳踩实景石阶或凸起边缘，俯身手部微调鞋带展现鞋侧支撑流线" if env_has_seating else "侧身迈步抬起后脚跟，清晰展示防滑深齿大底厚度与后跟支撑结构",
            4: "贴地近景微距聚焦单只鞋面透气网布、热压支撑条与深齿橡胶外底（无头局部特写）",
        }.get(shot_idx, "完整露鞋迈步展示")
    if body_zone == "headwear":
        return {
            1: "双臂自然垂落不遮挡帽檐与面部，微侧45°展示帽冠高度与正面刺绣",
            2: "单手抬起轻扶帽檐前缘微调佩戴角度，露出清晰下颌线与外套领口",
            3: "七分身户外自然步行，帽型与低饱和日常外套形成松弛头肩比例",
            4: "指尖轻捏帽檐车线或帽冠正面刺绣织唛超近微距（严禁拍半张脸）",
        }.get(shot_idx, "自然佩戴展示帽型")
    if body_zone == "handwear":
        return {
            1: "双手自然抬至胸前舒适高度展开，完整展示五指剪裁与腕口收口",
            2: "无头手部实测近景：佩戴手套稳握户外登山杖或车把展示防滑抓握力",
            3: "单手整理腕口防风调节扣或轻展掌心防滑面，袖口利落露出手套",
            4: "纯手部超近微距：拇指食指灵巧捏合展示指腹触屏导电片与掌心压纹",
        }.get(shot_idx, "双手自然抬起展示手套")
    return {
        1: "商品端正摆放在干净台面视觉中心，周边留白自然通透",
        2: "真人单手自然握持拨动开关点亮实测（不露全脸、无多余饰品）",
        3: "45°大侧角挂载在背包织带或帽檐旁展示接口卡扣与散热结构",
        4: "超近微距聚焦开关按键、光学透镜与金属磨砂壳体细节",
    }.get(shot_idx, "桌面静态陈列展示")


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
) -> tuple[str, str, str, str, str, str]:
    """
    v3.8 动作驱动四镜鲜活眼神落点、线稿骨骼锁与服饰/空镜结构对齐：
      返回 (head_and_gaze, action_and_hands, adapted_desc, seat_guard_clause, shot_label_out, view_ref_out)
    """
    profile = garment_profile or {}
    sub_style = str(profile.get("sub_category_style") or "")
    no_zipper = (not bool(profile.get("has_zipper", True))) and body_zone == "upper_body" and prod_mode == "wearable"
    env_has_seating = bool(shot_env.get("has_seating")) if (attach_env and shot_env is not None) else True
    env_has_bench = bool(shot_env.get("has_bench")) if (attach_env and shot_env is not None) else True

    # 1. 动作驱动的四镜鲜活眼神落点与 expression_cue（无假笑污染）
    pose_head_dir = str((matched_pose or {}).get("head_direction") or "").strip()
    pose_act_txt = str((matched_pose or {}).get("action_prompt_cn") or "").strip()
    raw_exp_cue = str((matched_pose or {}).get("expression_cue") or "").strip()
    clean_exp_cue = _strip_persona_pose_and_smile_pollution(raw_exp_cue)
    exp_suffix = f"（{clean_exp_cue}）" if clean_exp_cue else ""

    if prod_mode == "object":
        head_and_gaze = "局部微距无人物头脸" if shot_idx == 4 else "器物主体实拍（无正面肖像）"
    elif not include_persona_ref:
        head_and_gaze = "无头局部微距特写（严禁出现人脸）"
    elif shot_idx == 1:
        if any(k in f"{pose_head_dir} {pose_act_txt}" for k in ("仰望", "仰头", "斜上方", "侧望", "侧看", "远眺", "背影", "背对")):
            head_and_gaze = f"顺应线稿头颈（{pose_head_dir or '侧仰望向斜前方'}），眼神落向侧前方景物{exp_suffix}"
        elif pose_head_dir and pose_head_dir not in ("无头入镜", "正面", "斜前方"):
            head_and_gaze = f"顺应线稿角度（{pose_head_dir}），神态鲜活松弛{exp_suffix}"
        else:
            head_and_gaze = f"头颈微偏12°平视镜头，眉眼清亮松弛{exp_suffix}"
    elif shot_idx == 2:
        if body_zone == "footwear":
            head_and_gaze = f"侧低头35°视线顺迈步落向前方路面，明确不看镜头{exp_suffix}"
        elif body_zone == "lower_body":
            head_and_gaze = f"微侧垂眸30°看向裤腰抽绳或前侧步伐，明确不看镜头{exp_suffix}"
        elif any(k in pose_act_txt for k in ("立领", "拉链", "领口", "袖口", "整理", "扶帽", "低头", "垂眸")):
            head_and_gaze = f"侧转35°垂眸专注看向手中轻触的领口或袖口细节，明确不看镜头{exp_suffix}"
        elif attach_pose and pose_act_txt:
            head_and_gaze = f"顺应线稿侧转35°~45°望向侧方景物，神态鲜活自然，明确不看镜头{exp_suffix}"
        else:
            head_and_gaze = f"侧转35°~45°低眸看向轻理的领口或帽檐细节，明确不看镜头{exp_suffix}"
    elif shot_idx == 3:
        if any(k in pose_act_txt for k in ("坐", "石阶", "长椅", "屈膝")):
            head_and_gaze = f"转头45°望向斜前方远景树影或步道延伸处，呼吸松弛鲜活，明确不看镜头{exp_suffix}"
        else:
            head_and_gaze = f"行进抓拍中侧头45°~60°望向斜前方远景风光，眼神灵动自然，明确不看镜头{exp_suffix}"
    else:
        # Shot 4 选中第4张真人线稿时的鲜活互动眼神
        if any(k in pose_act_txt for k in ("袖口", "拉链", "门襟", "领口", "插兜", "手")):
            head_and_gaze = f"微侧30°~40°低眸看向正轻触的袖口或门襟细节，抓拍瞬间松弛鲜活，明确不看镜头{exp_suffix}"
        else:
            head_and_gaze = f"侧头35°~50°望向画面侧方景物，眼神自然松弛不摆拍，明确不看镜头{exp_suffix}"

    # 2. 结构感知自适应分镜描述与动作/手部规范
    shot_label_out = str(adapted_sh.get("shot_label") or "")
    view_ref_out = str(adapted_sh.get("view_ref") or "")
    desc = _sanitize_zip_and_seat_text(str(adapted_sh.get("desc") or ""), no_zipper, env_has_seating, env_has_bench)

    # Module 1 方案 A：第 4 镜选中真人线稿时自适应切换为半身互动，绝不残留“无头微距”文案
    if prod_mode == "wearable" and shot_idx == 4 and include_persona_ref:
        shot_label_out = "侧身袖口/门襟互动半身"
        view_ref_out = "上半区前斜侧及细节框"
        desc = "前斜侧半身互动抓拍，自然轻触或微调袖口/门襟并展现成衣立体轮廓与面料纹理"

    if no_zipper:
        if shot_idx == 2:
            shot_label_out = "胸上近景（罗纹领缘与肩袖剪裁）"
            if profile.get("profile_type") == "pullover_hoodie":
                desc = "胸上近景，轻触罗纹袖口或连帽抽绳与肩袖剪裁（无门襟拉链，严禁捏拉链或拉防风立领）"
            else:
                desc = "胸上近景，轻挽罗纹袖口或圆领领缘展示领口弧度（套头无拉链，严禁拉立领或捏拉链）"
        elif shot_idx == 4 and not include_persona_ref:
            shot_label_out = "罗纹领口/袖口走线微距"
            view_ref_out = "下半区局部织物与印花微距框"
            desc = "局部微距特写：圆领罗纹包边、袖口走线与面料纹理（本款无拉链无立领，严禁虚构拉链五金）"

    seat_guard_clause = ""
    if prod_mode == "wearable" and shot_idx == 3:
        if attach_env and shot_env is not None:
            if not env_has_seating:
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, False, False)
                if body_zone == "upper_body":
                    if no_zipper:
                        desc = "七分至全身自然站立或缓步抓拍，展现落肩垂坠版型与下摆罗纹"
                    else:
                        desc = "实景自然站立或迈步抓拍，展现肩背余量、下摆版型与活动层次"
                seat_guard_clause = "实景无座椅，严格站立或缓步，严禁添画木条长椅或石凳"
            elif not env_has_bench:
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, True, False)
                pic_txt = env_pic_ref or "实景空镜"
                seat_guard_clause = f"仅依托{pic_txt}石阶坐姿，严禁凭空添画公园木条长椅"

    # 3. action_and_hands 摘要（挂载动作线稿时以线稿骨骼为唯一姿态真值）
    hand_raw = str((matched_pose or {}).get("hand_gesture") or "").strip()
    act_raw = str((matched_pose or {}).get("action_prompt_cn") or "").strip()
    act_clean = _sanitize_zip_and_seat_text(act_raw, no_zipper, env_has_seating, env_has_bench)
    hand_clean = _sanitize_zip_and_seat_text(hand_raw, no_zipper, env_has_seating, env_has_bench)
    if no_zipper and shot_idx == 2:
        action_and_hands = "单手轻挽罗纹袖口或轻理圆领领缘，另一手自然垂落"
    elif no_zipper and shot_idx == 4 and not include_persona_ref:
        action_and_hands = "无拉链微距特写：展现罗纹领口/袖口走线与织物肌理（严禁拉链/立领）"
    elif act_clean and attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        action_and_hands = f"四肢与手部严格贴合 {p_ref}：{act_clean}" + (
            f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else ""
        )
        if body_zone == "upper_body" and shot_idx in (1, 2, 3):
            scale_cn_map = {
                "FULL_BODY": "全身远景抓拍（头顶留白约30%、人物占画幅22%~28%，完整露出长裤与徒步鞋），轮廓比例严格对齐线稿",
                "THREE_QUARTER": "七分身至膝上中景抓拍，躯干倾角与手臂落位严格对齐线稿",
                "CHEST_HALF": "腰胸以上半身 50mm f/2.2 适度虚化近景，凸显立领、拉链与胸前标识，姿势对齐线稿",
                "SEATED_FULL": "错位机位实景坐姿动态全身抓拍，展现肩背余量，屈膝与躯干角度对齐线稿",
            }
            if effective_scale in scale_cn_map:
                desc = scale_cn_map[effective_scale]
    elif act_clean:
        action_and_hands = f"{act_clean}" + (f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else "")
    elif attach_pose:
        p_ref = pose_pic_ref or "参考线稿"
        if effective_scale in ("MACRO_DETAIL", "OBJ_MACRO"):
            action_and_hands = f"纯局部超近微距（对齐 {p_ref} 局部比例，严禁人脸入镜）"
        elif prod_mode == "object":
            action_and_hands = f"空间透视与握持比例 100% 贴合 {p_ref} 几何构图，不抄袭占位框外形"
        else:
            action_and_hands = f"四肢关节、手掌落位与躯干朝向严格贴合 {p_ref} 骨骼姿态，严禁擅改动作"
            if body_zone == "upper_body" and shot_idx == 2:
                desc = "腰胸以上半身 50mm f/2.2 近景，姿势严格贴合动作线稿，凸显立领、压胶接缝与胸标"
    else:
        action_and_hands = _custom_action_fallback(body_zone, sub_style, shot_idx, env_has_seating)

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


def _compact_sku_name_for_prompt(sku_name: str, max_len: int = 24) -> str:
    """精简线上超长商品名（剔除尺码/货号/年份冗余词），在 Prompt 内稳定收敛至 <=24 字。"""
    s = str(sku_name or "").strip()
    if not s:
        return "核心商品"
    s = re.sub(r"[（(][^）)]*(?:尺码|码|款号|货号|S[-~/]?\d*XL|M/L)[^）)]*[）)]", "", s, flags=re.IGNORECASE)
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


def _build_compact_companion_outfit(
    body_zone: str,
    color_rule: dict[str, Any],
    seed_int: int = 0,
    slot_idx: int = 0,
) -> str:
    """生成超精简单色单款陪衬穿搭（纯视觉色名无HEX冗余，确保 4 图不串色不换款）。"""
    lock = lambda v: _lock_deterministic_companion_text(str(v or ""), seed_int, slot_idx)
    if body_zone == "object":
        sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "浅木纹桌面", 9)
        bg = _clean_companion_piece(lock(color_rule.get("background_desc") or ""), "自然背景", 9)
        return f"台面{sec}，背景{bg}"
    if body_zone == "headwear":
        ow = _clean_companion_piece(lock(color_rule.get("outerwear_desc") or ""), "素色外套", 7)
        inn = _clean_companion_piece(lock(color_rule.get("inner_layer_desc") or ""), "白打底", 5)
        sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "素色长裤", 6)
        return f"配{ow}、{inn}、{sec}"
    if body_zone == "handwear":
        ow = _clean_companion_piece(lock(color_rule.get("outerwear_desc") or ""), "素色外套", 7)
        sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "户外长裤", 6)
        return f"配{ow}露腕口、{sec}，严禁双手插兜"
    if body_zone == "lower_body":
        ow = _clean_companion_piece(lock(color_rule.get("outerwear_desc") or ""), "短款上装", 7)
        fw = _clean_companion_piece(lock(color_rule.get("footwear_desc") or ""), "休闲鞋", 5)
        return f"配短款{ow}露腰线、{fw}"
    if body_zone == "footwear":
        ow = _clean_companion_piece(lock(color_rule.get("outerwear_desc") or ""), "素色上装", 6)
        sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "九分裤", 6)
        fw = _clean_companion_piece(lock(color_rule.get("footwear_desc") or ""), "素色袜", 5)
        return f"配{ow}、{sec}露鞋、{fw}"
    inn = _clean_companion_piece(lock(color_rule.get("inner_layer_desc") or ""), "白打底", 5)
    sec = _clean_companion_piece(lock(color_rule.get("secondary_garment_desc") or ""), "户外裤", 6)
    fw = _clean_companion_piece(lock(color_rule.get("footwear_desc") or ""), "徒步鞋", 5)
    return f"禁叠穿外套可搭单侧肩带，配{inn}、{sec}、{fw}"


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
    small = im.convert("L").resize((hash_size + 1, hash_size), Image.Resampling.BILINEAR)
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


def _photo_find_runs(mask_1d: Any, min_len: int) -> list[tuple[int, int]]:
    if int(mask_1d.sum()) < min_len:
        return []
    padded = np.concatenate(([False], mask_1d, [False]))
    starts = np.where(padded[1:] & ~padded[:-1])[0]
    ends = np.where(~padded[1:] & padded[:-1])[0]
    return [(int(s), int(e)) for s, e in zip(starts, ends) if int(e - s) >= min_len]


def _photo_purify_wireframe(im: Any) -> tuple[Any, list[str]]:
    """纯本地净底：清除几何方盒/右侧辅助栏杆线，8-邻域连通保留人体主骨架。"""
    rgb = im.convert("RGB")
    arr = np.array(rgb)
    gray = np.array(rgb.convert("L"))
    h, w = gray.shape
    ink = gray < 215
    h_er = np.zeros_like(ink)
    v_er = np.zeros_like(ink)
    min_h = max(32, int(w * 0.09))
    min_v = max(50, int(h * 0.12))
    for y in range(int(h * 0.45), h):
        for s, e in _photo_find_runs(ink[y], min_h):
            h_er[max(0, y - 2) : min(h, y + 3), s:e] = True
    for x in range(w):
        for s, e in _photo_find_runs(ink[int(h * 0.48) :, x], min_v):
            v_er[int(h * 0.48) + s : int(h * 0.48) + e, max(0, x - 2) : min(w, x + 3)] = True
    had_h = int((ink & h_er).sum()) > 80
    had_v = int((ink & v_er).sum()) > 80
    cleaned: list[str] = []
    if had_h or had_v:
        remain = ink & ~(h_er | v_er)
        visited = np.zeros((h, w), dtype=bool)
        comps: list[tuple[int, float, list[tuple[int, int]]]] = []
        nbrs = [(-1, -1), (-1, 0), (-1, 1), (0, -1), (0, 1), (1, -1), (1, 0), (1, 1)]
        ys_a, xs_a = np.where(remain)
        for sy, sx in zip(ys_a.tolist(), xs_a.tolist()):
            if visited[sy, sx]:
                continue
            q = deque([(sy, sx)])
            visited[sy, sx] = True
            pts: list[tuple[int, int]] = []
            ysum = 0
            while q:
                cy, cx = q.popleft()
                pts.append((cy, cx))
                ysum += cy
                for dy, dx in nbrs:
                    ny, nx = cy + dy, cx + dx
                    if 0 <= ny < h and 0 <= nx < w and not visited[ny, nx] and remain[ny, nx]:
                        visited[ny, nx] = True
                        q.append((ny, nx))
            comps.append((len(pts), ysum / max(1, len(pts)), pts))
        if comps:
            comps.sort(key=lambda c: c[0], reverse=True)
            main_a = comps[0][0]
            keep = np.zeros_like(ink)
            for area, my, pts in comps:
                if area == main_a or my < h * 0.45 or area >= max(240, int(w * h * 0.0008)):
                    for py, px in pts:
                        keep[py, px] = True
            arr[~keep] = 255
        if had_v:
            cleaned.append("剥离几何方盒底座")
        elif had_h:
            cleaned.append("剥离右侧辅助栏杆线")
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
            if matched and Path(matched).is_file():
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


def _maybe_render_photographer_shot_assets(
    shots_plan: list[dict[str, Any]],
    compose_out_dir: Path,
) -> None:
    """纯本地毫秒级渲染重排净底线稿、变焦空镜与手机取景器预览图（额外 API 成本 = 0）。"""
    if not (HAS_PIL and HAS_NUMPY and Image is not None and ImageDraw is not None and np is not None):
        return
    if not shots_plan:
        return
    try:
        compose_out_dir.mkdir(parents=True, exist_ok=True)
    except OSError:
        return

    seen_hashes: list[int] = []
    cw, ch = 768, 1024

    for idx, sh in enumerate(shots_plan):
        shot_idx = int(sh.get("shot_index") or idx + 1)
        pose_fp = Path(str(sh.get("pose_path") or "")).expanduser()
        env_fp = Path(str(sh.get("env_path") or "")).expanduser()
        if not (pose_fp.is_file() and env_fp.is_file()):
            continue
        try:
            p_im = Image.open(pose_fp).convert("RGB")
            e_im = Image.open(env_fp).convert("RGB")
        except Exception:
            continue
        # 单元测试使用 1x1 / 32x32 假图时跳过像素重排以保持毫秒级执行
        if min(p_im.width, p_im.height, e_im.width, e_im.height) < 128:
            continue

        # 1) 空镜 dHash 去重 + 割颈电线避让裁切
        eh = _photo_dhash(e_im)
        is_dup = any(bin(eh ^ prev).count("1") <= 6 for prev in seen_hashes)
        seen_hashes.append(eh)
        e_gray = np.asarray(e_im.convert("L"), dtype=np.float32)
        cable_y = _photo_detect_cable_y(e_gray)
        eff_scale = str(sh.get("shot_scale") or "").upper()
        guards = list(sh.get("anti_defect_guards") or [])

        if is_dup:
            crop_norm = [0.33, 0.18, 1.00, 0.85]
            if "重复空镜1.5x差异化裁切" not in guards:
                guards.append("重复空镜1.5x差异化裁切")
        elif cable_y is not None and eff_scale in ("CHEST_HALF", "HEAD_CLOSEUP"):
            crop_norm = [0.08, 0.00, 0.98, 0.88]
            guards.append(f"避开y={cable_y}电线割颈线")
        elif eff_scale == "SEATED_FULL":
            crop_norm = [0.04, 0.08, 0.94, 0.98]
        else:
            crop_norm = [0.0, 0.0, 1.0, 1.0]

        ew, eh_px = e_im.size
        x0 = max(0, min(ew - 16, int(round(crop_norm[0] * ew))))
        y0 = max(0, min(eh_px - 16, int(round(crop_norm[1] * eh_px))))
        x1 = max(x0 + 16, min(ew, int(round(crop_norm[2] * ew))))
        y1 = max(y0 + 16, min(eh_px, int(round(crop_norm[3] * eh_px))))
        zoomed_scene = e_im.crop((x0, y0, x1, y1)).resize((cw, ch), Image.Resampling.LANCZOS)

        # 2) 线稿净底 + 贴边防悬空重排
        purified_pose, cleaned_props = _photo_purify_wireframe(p_im)
        for cp in cleaned_props:
            if cp not in guards:
                guards.append(cp)

        pg = np.array(purified_pose.convert("L"))
        pys, pxs = np.where(pg < 210)
        if len(pxs) == 0 or len(pys) == 0:
            continue
        xmin, ymin, xmax, ymax = int(pxs.min()), int(pys.min()), int(pxs.max()), int(pys.max())
        bleed_left = xmin <= max(4, int(p_im.width * 0.02))
        bleed_bottom = ymax >= p_im.height - max(5, int(p_im.height * 0.02))
        already_has_headroom = (ymax - ymin) / max(1, p_im.height) <= 0.83

        canvas = Image.new("RGB", (cw, ch), (255, 255, 255))
        if bleed_bottom and bleed_left:
            patch = purified_pose.crop((0, ymin, xmax + 1, p_im.height))
            sc = (ch / max(1, p_im.height)) if already_has_headroom else ((ch * 0.81) / max(1, patch.height))
            rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
            canvas.paste(patch.resize((min(cw, rw), min(ch, rh)), Image.Resampling.LANCZOS), (0, max(0, ch - rh)))
            bbox = (0, max(0, ch - rh), min(cw, rw), ch)
        elif bleed_bottom:
            patch = purified_pose.crop((xmin, ymin, xmax + 1, p_im.height))
            sc = (ch / max(1, p_im.height)) if already_has_headroom else ((ch * 0.85) / max(1, patch.height))
            rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
            px_pos = max(0, min(cw - rw, int(round(cw * 0.60 - rw / 2))))
            py_pos = max(0, ch - rh)
            canvas.paste(patch.resize((rw, rh), Image.Resampling.LANCZOS), (px_pos, py_pos))
            bbox = (px_pos, py_pos, px_pos + rw, ch)
        else:
            patch = purified_pose.crop((xmin, ymin, xmax + 1, ymax + 1))
            t_h_ratio = 0.48 if eff_scale == "FULL_BODY" else 0.54
            x_ctr = 0.34 if idx % 2 == 0 else 0.58
            y_bot = 0.82 if eff_scale == "FULL_BODY" else 0.85
            sc = (ch * t_h_ratio) / max(1, patch.height)
            rw, rh = max(1, int(round(patch.width * sc))), max(1, int(round(patch.height * sc)))
            px_pos = max(0, min(cw - rw, int(round(cw * x_ctr - rw / 2))))
            py_pos = max(0, min(ch - rh, int(round(ch * y_bot - rh))))
            canvas.paste(patch.resize((rw, rh), Image.Resampling.LANCZOS), (px_pos, py_pos))
            bbox = (px_pos, py_pos, px_pos + rw, py_pos + rh)

        # 3) 合成手机取景器预览图
        bg = zoomed_scene.convert("RGBA")
        ov = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
        dr = ImageDraw.Draw(ov)
        for k in (1, 2):
            gx, gy = int(round(cw * k / 3.0)), int(round(ch * k / 3.0))
            dr.line([(gx, 72), (gx, ch - 88)], fill=(255, 255, 255, 110), width=2)
            dr.line([(0, gy), (cw, gy)], fill=(255, 255, 255, 110), width=2)
        cg = np.array(canvas.convert("L"))
        ink_a = np.clip((225.0 - cg) * 2.2, 0, 255).astype(np.uint8)
        line_layer = Image.new("RGBA", (cw, ch), (255, 224, 90, 0))
        line_layer.putalpha(Image.fromarray((ink_a * 0.90).astype(np.uint8)))
        if ImageFilter is not None:
            halo_m = Image.fromarray(ink_a).filter(ImageFilter.MaxFilter(5))
            halo_l = Image.new("RGBA", (cw, ch), (12, 20, 30, 0))
            halo_l.putalpha(Image.fromarray((np.array(halo_m) * 0.5).astype(np.uint8)))
            bg = Image.alpha_composite(bg, halo_l)
        bg = Image.alpha_composite(bg, line_layer)

        dr.rectangle([bbox[0], bbox[1], max(bbox[0] + 1, bbox[2] - 1), max(bbox[1] + 1, bbox[3] - 1)], outline=(0, 229, 255, 165), width=2)
        dr.rectangle([0, 0, cw, 72], fill=(12, 14, 18, 195))
        dr.rectangle([0, ch - 88, cw, ch], fill=(12, 14, 18, 205))
        ft, fs = _photo_load_font(20), _photo_load_font(15)
        dr.text((18, 10), f"Shot {shot_idx} · {sh.get('shot_label', '')}", font=ft, fill=(255, 255, 255, 255))
        dr.text((18, 40), f"{sh.get('camera_pitch_label', '')} | {sh.get('focal_equiv', '')} | {sh.get('composition_rule', '')}", font=fs, fill=(210, 220, 230, 240))

        zooms = ["0.5x", "1x", "1.2x", "1.5x", "2x", "3x"]
        act_z = str(sh.get("zoom_factor") or "1x")
        if act_z not in zooms:
            zooms = ["0.5x", "1x", act_z, "2x", "3x"]
        pw, ph, gap = 64, 38, 16
        sx = (cw - (len(zooms) * pw + (len(zooms) - 1) * gap)) // 2
        for zi, z in enumerate(zooms):
            zx0 = sx + zi * (pw + gap)
            zy0 = ch - 70
            is_act = z == act_z
            dr.rounded_rectangle([zx0, zy0, zx0 + pw, zy0 + ph], radius=19, fill=(255, 204, 0, 245) if is_act else (48, 52, 60, 210))
            dr.text((zx0 + 16, zy0 + 9), z, font=fs, fill=(20, 20, 20, 255) if is_act else (220, 225, 232, 230))

        vf_img = Image.alpha_composite(bg, ov).convert("RGB")
        out_pose = compose_out_dir / f"shot_{shot_idx:02d}_pose.png"
        out_scene = compose_out_dir / f"shot_{shot_idx:02d}_scene.png"
        out_vf = compose_out_dir / f"shot_{shot_idx:02d}_viewfinder.png"
        canvas.save(out_pose, format="PNG")
        zoomed_scene.save(out_scene, format="PNG")
        vf_img.save(out_vf, format="PNG")

        sh["anti_defect_guards"] = guards
        sh["recomposed_pose_path"] = str(out_pose)
        sh["zoomed_env_path"] = str(out_scene)
        sh["viewfinder_path"] = str(out_vf)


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
        "HAND_DETAIL": "无头手部近景特写",
        "MACRO_DETAIL": "无头局部超近微距",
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
            person_seg = f"{persona.get('gender', '男')}性东亚素人（{persona.get('age', '')}，{app_cn}，无墨镜无口罩），{head_and_gaze}，双唇自然轻合"
        else:
            person_seg = "无头局部特写构图，严禁人物头脸入镜"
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
) -> dict[str, Any]:
    """编译单张 3:4 实拍分镜 Prompt（v3.8：5 段直白清晰、零内部矛盾、340~540 字纯视觉摄影指令）。"""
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
    )

    # 1) 第1段：任务、多参绑定与外观真值（无任何多格/4图触发词）
    sku_short = _compact_sku_name_for_prompt(sku_name, 18)
    pv_fact = str(product_visual_facts or "").strip()
    if not pv_fact and "【看图核实外观细节】：" in depollution_header:
        m_pv = re.search(r"【看图核实外观细节】：([^；]+)", depollution_header)
        if m_pv:
            pv_fact = m_pv.group(1).strip()
    pv_short = _compact_cn(pv_fact, 36) if pv_fact else ""
    pv_str = f"外观{pv_short}" if pv_short else ""
    no_back_str = "has_back=false禁背面" if not has_back else ""
    abs_list = [str(x).strip() for x in (absent_facts or []) if str(x).strip()]
    abs_str = f"无{'、'.join(abs_list)}" if abs_list else ""
    meta_notes = "，".join(x for x in (pv_str, no_back_str, abs_str) if x)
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
                f"{ord_map['pose']}锁比例，严禁抄袭 {pic_map['pose']} 中通用方盒/圆柱占位体块的外轮廓形状"
            )
        else:
            ref_parts.append(f"{ord_map['pose']}锁动作骨骼不画线稿")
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
    compact_outfit = _build_compact_companion_outfit(body_zone, color_rule, seed_int=0, slot_idx=0)
    if zone_outfit_clause and "严禁双手插兜" in zone_outfit_clause and "严禁双手插兜" not in compact_outfit:
        compact_outfit += "，严禁双手插兜"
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
            wear_core = "领口胸标一致"
        else:
            wear_core = "版型穿戴一致"
        wear_short = f"穿法：{wear_core}"

        if include_persona_ref:
            p_title = str(persona.get("title") or "").strip()
            p_head = _compact_cn(p_title, 9) if p_title else f"{persona.get('age', '')}{persona.get('gender', '男')}性"
            age_guard_short = "严禁比耶" if age_pose_guard else ""
            gaze_short = _compact_cn(head_and_gaze, 14)
            para2 = (
                f"模特：{p_head}，{gaze_short}，禁假笑"
                + (f"，{age_guard_short}" if age_guard_short else "")
                + f"；{act_desc_clause}；{wear_short}，{compact_outfit}。"
            )
        else:
            para2 = f"无头局部（严禁人脸）：{act_desc_clause}；{wear_short}。"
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
    para3 = f"材质实景：{mat_short}；{env_short}{forb_str}。"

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

    if effective_scale == "HEAD_CLOSEUP":
        focal_dof = "50mm f/2.2 适度虚化，帽冠眉眼锐利"
    elif effective_scale == "CHEST_HALF":
        focal_dof = "50mm f/2.2 适度虚化，立领胸标锐利" if body_zone == "upper_body" else "50mm f/2.2 适度虚化，主体轮廓锐利"
    elif effective_scale in ("MACRO_DETAIL", "HAND_DETAIL", "OBJ_MACRO", "OBJ_HAND"):
        focal_dof = "65mm f/2.8 近摄微距，细节锐利"
    elif shot_idx == 1 and body_zone == "upper_body" and effective_scale == "FULL_BODY":
        focal_dof = "26mm f/4.0 三分构图，头顶上方留白约30%，人占25%露裤鞋，远景清晰"
    else:
        focal_dof = "26mm f/4.0 三分构图，前景微虚远景清晰"
    para4 = f"机位：{angle_cn}，{focal_dof}。"

    # 5) 第5段：真实光影、Ambient Color Spill 与 CMOS 原片质感
    l_title = _clean_corpus_meta_noise(str(active_lighting.get("title") or "户外自然天光")) or "户外自然天光"
    l_temp = str(active_lighting.get("color_temp") or "").strip()
    l_head = f"{l_title}({l_temp})" if (l_temp and l_temp not in l_title) else l_title
    if lighting_style == "night_flash":
        light_brief = "夜间单盏侧硬光，投影清晰"
    elif lighting_style == "blue_hour_flash":
        light_brief = "蓝调暮色天光配柔和前侧闪光"
    else:
        light_brief = _compact_cn(l_head, 14)

    if prod_mode == "wearable":
        para5 = (
            f"光影：{light_brief}，保留真实日光/树荫光比反差(禁影楼平光磨皮)，"
            "带环境色溢(Ambient Color Spill)与接触阴影，CMOS颗粒。"
        )
    else:
        para5 = (
            f"光影：{light_brief}，底座留接触阴影，"
            "带环境色溢(Ambient Color Spill)，CMOS颗粒。"
        )

    paragraphs = [para1, para2, para3, para4, para5]
    prompt_text = "\n".join(paragraphs)
    if extra_rules_block and extra_rules_block.strip():
        extra_clean = _compact_cn(extra_rules_block.strip(), 32)
        if len(prompt_text) + len(extra_clean) + 2 <= 540:
            prompt_text = f"{prompt_text}\n{extra_clean}"

    # 极端长输入（4图+看图事实+长商品名）无损分级瘦身，确保单镜严格落在 340~540 字区间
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
        para4 = para4.replace("，人占25%露裤鞋，远景清晰", "，露裤鞋")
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
) -> dict[str, Any]:
    """
    编译多图参考 Prompt（支持 v3.6 single 单图四镜头编排、Shot-1 实景定妆锚定链双版本输出、iPhone 原片光学与色溢融合、De-Slop 物理微质感、pure_cn_prompts 纯中文直出与 v2.2 grid 兼容模式）。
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
    clean_desc = "纯白无字净板锚点" if mv_meta.get("clean_anchor") else "纯白底商品多角度结构设定板"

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
    pv_fact_cn = f"【看图核实外观细节】：{str(product_visual_facts or '').strip()}；" if str(product_visual_facts or "").strip() else ""
    depollution_header = (
        f"【核心参照解包与防展板污染指令】：第1张参考图（{p1}）是唯一 16:9 {clean_desc}事实真值（{upper_view_desc}，下半区为细节与材质微距框），"
        f"仅将其中的单件核心商品【{sku_name}】提取作为真实穿戴/使用的唯一实物原型；"
        f"完全忽略 {p1} 的纯白网格排版、灰线、微距嵌套框与说明文字，生成画面绝对不出现白底展板边框、多个重复商品或任何汉字字母标签。"
        f"{pv_fact_cn}{no_back_lock}{absent_clause}{mat_clause}"
    )

    zone_outfit_clause = _build_zone_outfit_clause(body_zone, color_rule, seed_int=seed_int, slot_idx=slot_idx)
    wear_state_lock = _build_garment_wear_state_lock(prod_mode, body_zone, garment_profile, p1)
    active_lighting = lighting_rule or {
        "id": "LIGHT-OVERCAST-SOFT",
        "lighting_tag": str((env_meta or {}).get("lighting_tag") or "overcast_soft"),
        "title": "户外阴天自然侧顺天光",
        "light_direction": str(camera.get("light") or "户外阴天自然侧顺天光，保留真实光比反差"),
        "color_rule": str(camera.get("color_rule") or "允许人物下颌与衣料边缘自然接收周边环境微弱反射色溢，保留未修原片肤质"),
        "prompt_only": True,
    }
    camera_text_default = _format_camera_and_lighting_text(camera, active_lighting)
    age_pose_guard = (
        "中老年稳重从容姿态规范：体态舒展端正、步态从容，严禁比耶、剪刀手、跳跃或装嫩卖萌动作；"
        if target_age_group == "middle_aged"
        else ""
    )

    # ==================== 1. 兼容 mode == "grid" ====================
    if mode == "grid":
        valid_poses = [p for p in pose_metas if p]
        has_pose_ref = use_visual_assets and len(valid_poses) == 4
        has_env_ref = use_visual_assets and env_meta is not None and bool(env_meta.get("file_path"))
        p_pose = "<Picture 2>" if has_pose_ref else ""
        p_env = ("<Picture 3>" if has_pose_ref else "<Picture 2>") if has_env_ref else ""
        env_extra = (
            f"（实景空镜空间光影参考：{env_meta['env_prompt_cn']}）"
            if (use_visual_assets and env_meta and env_meta.get("env_prompt_cn"))
            else ""
        )

        ref_guide_parts: list[str] = []
        if has_pose_ref:
            ref_guide_parts.append(
                f"{p_pose} 为四格专业解剖人台素体动作线稿与安全留白导引（严禁保留黑线稿本身，仅对齐四格人体比例、头颈角度、五指手型与无标交互道具方位）"
            )
        if has_env_ref:
            ref_guide_parts.append(f"{p_env} 为同一真实日常地点的纯净空镜空间透视与墙面地面底色参考（严禁绘制白条文字）")
        ref_guide_line = (
            "，".join(ref_guide_parts) + "。"
            if ref_guide_parts
            else f"严格且仅基于 {p1} 的商品外观原型，在真实生活实拍场景中完成四格连拍构图，全画面禁止出现白底棚拍卡片或分割框线。"
        )

        if has_env_ref and env_meta is not None:
            grid_env_title = env_meta.get("title") or env_meta.get("asset_uid") or "实景空镜"
            grid_env_scene = f"严格对齐{p_env}（{grid_env_title}{env_extra}）"
        else:
            grid_env_scene = (
                f"{archetype['scene_desc']}，主背景墙面/地面底色接近 {color_rule.get('background_hex', '#D4D3CE')}，"
                f"{color_rule.get('background_desc', '')}{env_extra}"
            )

        grid_acc_clause = _build_persona_accessory_clause(persona, body_zone)
        anchor_block = (
            f"【共享一致性锚定】：{persona.get('gender', '男')}性东亚素人模特（{persona.get('age', '')}，{persona.get('face_bone', '')}，{persona.get('hair', '')}，"
            f"表情管理：{persona.get('expression_management') or persona.get('expression', '')}；{age_pose_guard}"
            f"{grid_acc_clause}）；{zone_outfit_clause}"
            f"全程处于同一真实中国日常场景（{grid_env_scene}）；"
            f"{camera_text_default}"
            if prod_mode == "wearable"
            else f"【共享一致性锚定】：全程处于同一真实日常使用场景（{grid_env_scene}），{zone_outfit_clause}{camera_text_default}"
        )

        def _enrich_grid_shot(idx: int, sh: dict[str, Any]) -> tuple[dict[str, Any], str]:
            adapted = _adapt_shot_for_verified_views(sh, mv_meta)
            base_desc = str(adapted["desc"])
            if has_pose_ref and idx < len(pose_metas):
                pm = pose_metas[idx]
                act = str(pm.get("action_prompt_cn") or "").strip()
                hand = str(pm.get("hand_gesture") or "").strip()
                prop = str(pm.get("prop_generic_desc") or "").strip()
                extras: list[str] = []
                if act and (has_back or not any(tok in act for tok in ("背影", "背对", "背面", "后背"))):
                    extras.append(f"动作与体态严格对齐：{act.rstrip('。；; ')}")
                if hand and hand != "无":
                    extras.append(f"手部五指形态：{hand}")
                if prop and prop != "无":
                    extras.append(f"极简无标交互道具：{prop}")
                if extras:
                    return adapted, f"{base_desc}；{'；'.join(extras)}"
            return adapted, base_desc

        shot_specs = BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"]
        sh0, s0 = _enrich_grid_shot(0, shot_specs[0])
        sh1, s1 = _enrich_grid_shot(1, shot_specs[1])
        sh2, s2 = _enrich_grid_shot(2, shot_specs[2])
        sh3, s3 = _enrich_grid_shot(3, shot_specs[3])
        quad_intro = f"四格分镜严格对应 {p_pose} 的四个象限位置：" if has_pose_ref else "四格分镜按以下四个互补视角无缝铺满全格："
        grid_prompt = (
            f"{depollution_header}\n"
            f"{dir_clause}\n"
            "【2×2 无缝四宫格实拍生图任务】：生成一张 3:4 竖版高清晰度 2×2 四宫格真实生活种草组图（严格 50%:50% 零间距紧贴排布，严禁在四格之间画粗白边框或分割条）。\n"
            f"{ref_guide_line}\n"
            f"{anchor_block}\n"
            f"{quad_intro}\n"
            f"1. 左上格（镜头1 · {sh0['shot_label']}）：{s0}，参照 {p1} {sh0['view_ref']}"
            + (f"，{persona['expression']}" if prod_mode == "wearable" else "")
            + "；\n"
            f"2. 右上格（镜头2 · {sh1['shot_label']}）：{s1}，参照 {p1} {sh1['view_ref']}；\n"
            f"3. 左下格（镜头3 · {sh2['shot_label']}）：{s2}，参照 {p1} {sh2['view_ref']}；\n"
            f"4. 右下格（镜头4 · {sh3['shot_label']}）：{s3}，参照 {p1} {sh3['view_ref']}。\n"
            "最终成片要求：四格合为同一主体在同一真实场景同一时段自然连拍的真实 iPhone 手持原片质感，保留手机 CMOS 微米级原生锐化颗粒、自然皮肤毛孔与织物折痕，全图无任何文字、边框与水印。"
            f"{extra_rules_block}"
        )
        return {"grid_prompt": grid_prompt, "single_prompts": {}, "shots_plan": []}

    # ==================== 2. v3.6 默认 mode == "single"（单图四镜头精准编排 + Shot-1 实景定妆锚定链） ====================
    shot_specs = BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"]
    persona_fp = str(persona.get("file_path") or "").strip()
    persona_has_file = bool(persona_fp and Path(persona_fp).is_file())
    views_list = [v for v in (env_group_views or []) if v.get("file_path") and Path(str(v["file_path"])).is_file()]
    if not views_list and env_meta and env_meta.get("file_path") and Path(str(env_meta["file_path"])).is_file():
        views_list = [env_meta]

    single_prompts: dict[str, str] = {}
    pure_cn_prompts: dict[str, str] = {}
    shots_plan: list[dict[str, Any]] = []
    mat_de_slop_cn = str((garment_profile or {}).get("material_de_slop_cn") or "").strip()

    shot_target_scales: list[str] = []
    shot_target_pitches: list[str] = []
    for idx, base_sh in enumerate(shot_specs):
        matched_pose = pose_metas[idx] if (use_visual_assets and idx < len(pose_metas)) else None
        eff_sc = str(base_sh["shot_scale"])
        if matched_pose and matched_pose.get("shot_scale") in VALID_SHOT_SCALES:
            eff_sc = str(matched_pose["shot_scale"])
        shot_target_scales.append(eff_sc)
        shot_target_pitches.append(_extract_camera_pitch(matched_pose))
    assigned_envs = (
        _assign_env_views_to_shots(views_list, shot_target_scales, shot_pitches=shot_target_pitches)
        if (use_visual_assets and views_list)
        else [None] * len(shot_specs)
    )

    for idx, base_sh in enumerate(shot_specs):
        shot_idx = int(base_sh["shot_index"])
        adapted_sh = _adapt_shot_for_verified_views(base_sh, mv_meta)
        matched_pose = pose_metas[idx] if (use_visual_assets and idx < len(pose_metas)) else None

        shot_env: Optional[dict[str, Any]] = assigned_envs[idx] if (use_visual_assets and idx < len(assigned_envs)) else None

        effective_scale = shot_target_scales[idx]

        shot_cam_rule = select_camera_rule(camera_rules or [camera], body_zone, effective_scale, seed_int, slot_idx + idx)
        include_persona_ref = (prod_mode == "wearable") and (not _is_headless_shot(effective_scale, matched_pose))
        attach_pose = use_visual_assets and (matched_pose is not None)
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
            "product_visual_facts": product_visual_facts,
            "absent_facts": absent_facts,
        }

        use_anchor = bool(shot1_anchor_ready and prod_mode == "wearable" and include_persona_ref and shot_idx >= 2)
        std_compiled = _compile_single_shot_prompt_cn(**common_kwargs, shot1_anchor=use_anchor)
        prompt_text = std_compiled["prompt"]
        clean_prompt_cn = std_compiled["clean_prompt_cn"]
        ref_roles = std_compiled["ref_roles"]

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
            "pose_uid": str(matched_pose["asset_uid"]) if matched_pose else "",
            "pose_path": str(matched_pose["file_path"]) if matched_pose else "",
            "pose_url": str(matched_pose.get("file_url") or "") if matched_pose else "",
            "env_uid": str(shot_env["asset_uid"]) if shot_env else "",
            "env_path": str(shot_env["file_path"]) if shot_env else "",
            "env_url": str(shot_env.get("file_url") or "") if shot_env else "",
            "env_title": _clean_env_title(str(shot_env.get("title") or "")) if shot_env else "",
            "scene_group_id": str(shot_env.get("scene_group_id") or "") if shot_env else "",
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
        })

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
    """核心纯编排入口：接收后端/CLI 规范字典，返回完整 v3.0 Stdout JSON 契约（兼容 v2.2 字段）。"""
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
    primary_hex, color_bucket = sample_multiview_primary_color(mv_path, fallback_text=fallback_text)

    assets_idx_raw = str(payload.get("assets_index_path") or "").strip()
    assets_idx_path = Path(assets_idx_raw) if assets_idx_raw else None
    bundle = load_assets_and_defaults(assets_idx_path)

    seed_key = sku_id or (mv_path.stem if mv_path else sku_name)
    seed_int = int(hashlib.md5(seed_key.encode("utf-8")).hexdigest()[:8], 16)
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

    # 先基于 SKU 锁定的人设性别与年龄段选定 persona_card
    persona = select_persona_card(list(bundle["persona_cards"]), target_persona_info, seed_int, slot_idx)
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
    product_visual_facts = str(payload.get("product_visual_facts") or "").strip()
    env_visual_facts = str(payload.get("env_visual_facts") or "").strip()
    shot1_anchor_ready = bool(payload.get("shot1_anchor_ready", False))

    pose_metas, env_meta = select_poses_and_env(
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
    )
    env_group_views = (
        select_env_group_views(
            bundle,
            env_meta,
            env_mode=env_mode,
            lighting_style=lighting_style,
            seed_int=seed_int,
            slot_idx=slot_idx,
        )
        if use_visual_assets
        else []
    )

    camera_rules = list(bundle.get("camera_rules") or bundle.get("camera_lighting_cards") or [])
    default_cover_scale = (BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"])[0]["shot_scale"]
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

    mv_summary = str(payload.get("multiview_summary") or "").strip()
    extra_rules = str(payload.get("extra_skill_rules") or "").strip()
    if run_mode == "grid" and mv_summary and mv_summary not in extra_rules:
        summary_rule = f"多视图结构核验摘要：{mv_summary}"
        extra_rules = f"{summary_rule}\n{extra_rules}" if extra_rules else summary_rule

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
    )

    pose_paths = [p["file_path"] for p in pose_metas if p]
    pose_uids = [p["asset_uid"] for p in pose_metas if p]
    pose_urls = [p["file_url"] for p in pose_metas if p]
    env_sheet_path = env_meta["file_path"] if env_meta else ""
    env_uid = env_meta["asset_uid"] if env_meta else ""
    env_url = env_meta["file_url"] if env_meta else ""

    composed_pose_path = ""
    compose_dir_raw = str(payload.get("compose_out_dir") or "").strip()
    if run_mode == "grid" and len(pose_paths) == 4 and compose_dir_raw:
        out_p = Path(compose_dir_raw).expanduser() / f"composed_pose_2x2_slot{slot_num}.png"
        maybe_composed = compose_2x2_pose_grid_if_available(pose_paths, out_p)
        if maybe_composed:
            composed_pose_path = maybe_composed
    elif run_mode != "grid" and compose_dir_raw:
        _maybe_render_photographer_shot_assets(
            prompts_res.get("shots_plan") or [],
            Path(compose_dir_raw).expanduser(),
        )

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

    return {
        "version": VERSION,
        "status": "OK",
        "skipped": False,
        "skip_reason": "",
        "mode": run_mode,
        "fusion_mode": fusion_mode,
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
            final_im = cell.resize((TARGET_W, TARGET_H), Image.Resampling.LANCZOS)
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


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="京东图文 Prompt 编排引擎 (v3.2 · 纯标准库零依赖)")
    sub = p.add_subparsers(dest="cmd", required=True)

    sp_orch = sub.add_parser("orchestrate", help="接收 Stdin JSON 并输出完整 Prompt 编排与资产联动 JSON")
    sp_orch.add_argument("--json-stdin", action="store_true", help="从标准输入读取 JSON 载荷")
    sp_orch.add_argument("--input-file", default=None, help="可选输入 JSON 文件路径")
    sp_orch.add_argument("--vlm-url", default="", help="可选外部多模态重审 HTTP Endpoint URL")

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
    if args.cmd == "plan-post":
        return cmd_plan_post(args)
    if args.cmd == "split-grid":
        return cmd_split_grid(args)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
