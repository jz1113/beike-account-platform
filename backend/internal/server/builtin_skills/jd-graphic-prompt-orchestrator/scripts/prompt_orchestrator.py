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
import re
import struct
import sys
import urllib.request
import zlib
from pathlib import Path
from typing import Any, Optional

try:
    from PIL import Image  # type: ignore
    HAS_PIL = True
except ImportError:
    Image = None  # type: ignore
    HAS_PIL = False

try:
    import numpy as np  # type: ignore
    HAS_NUMPY = True
except ImportError:
    np = None  # type: ignore
    HAS_NUMPY = False


SKILL_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_ASSETS_PATH = SKILL_ROOT / "resources" / "default_assets.json"
VERSION = "3.2.1"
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
            "shot_scale": "THREE_QUARTER",
            "shot_label": "七分/全身自然站走",
            "pose_slot": "FULL_BODY",
            "preferred_scales": ["THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区左侧0°正视图",
            "desc": "正面及微斜侧七分身或全身自然迈步抓拍，清晰露出正脸与完整上衣肩线、袖长、门襟走线及下摆落位比例，四周保留10%呼吸留白；严禁拍鞋特写",
            "forbidden": "焦点必须在上衣版型与肩袖轮廓，严禁低机位拍鞋特写",
        },
        {
            "shot_index": 2,
            "shot": "P2",
            "shot_scale": "CHEST_HALF",
            "shot_label": "胸上立领/门襟近景",
            "pose_slot": "HALF_BODY",
            "preferred_scales": ["CHEST_HALF", "HEAD_CLOSEUP", "THREE_QUARTER"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与45°前斜侧视图",
            "desc": "胸上至腰部中近景抓拍，模特单手轻拉高防风立领或微调胸前门襟拉链，近距凸显领口挺括度、压胶接缝、口袋结构与胸前固有Logo；严禁拍鞋",
            "forbidden": "严禁向下构图拍到鞋子",
        },
        {
            "shot_index": 3,
            "shot": "P3",
            "shot_scale": "SEATED_FULL",
            "shot_label": "自然坐姿/动态展示",
            "pose_slot": "DYNAMIC_SEATED",
            "preferred_scales": ["SEATED_FULL", "THREE_QUARTER", "FULL_BODY"],
            "include_persona_ref": True,
            "view_ref": "上半区正视图与前斜侧视图",
            "desc": "户外石阶或长椅自然坐姿/侧身抬臂动态抓拍，重点聚焦上半身在屈身活动时的肩背余量、不臃肿剪裁与前侧立体层次；严禁拍鞋特写",
            "forbidden": "严禁鞋子成为画面主角或低角度俯拍双脚",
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


def detect_garment_and_object_profile(
    sku_name: str,
    cat_l3: str = "",
    props: Optional[dict[str, Any]] = None,
    spec: Optional[dict[str, Any]] = None,
    collected_title: str = "",
) -> dict[str, Any]:
    """
    v3.2 商品真实结构与场景语义感知:
      - 区分 pullover_crewneck / pullover_hoodie / zip_outerwear / indoor_specialty_object / general_wearable / general_object
      - 提取门襟拉链/立领/连帽/魔术贴真实结构特征与场景亲和标签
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
        return {
            "profile_type": "general_object",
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
    explicit_zip = any(k in joined for k in ("拉链", "全开衫", "开衫", "半拉链", "门襟", "魔术贴", "冲锋衣", "夹克", "羽绒服", "棉服", "风衣", "软壳", "硬壳")) and not explicit_no_zip
    has_hood = ("连帽" in joined or "帽衫" in joined or "带帽" in joined) and ("无帽" not in joined and "无风帽" not in joined and "帽" not in absent_str)
    has_stand_collar = any(k in joined for k in ("立领", "高领", "冲锋衣", "立领夹克", "立领羽绒")) and ("圆领" not in joined and "立领" not in absent_str)
    has_velcro = ("魔术贴" in joined or "冲锋衣" in joined) and ("魔术贴" not in absent_str)

    is_knit_or_sweatshirt = (
        cat_l3 == "卫衣/套头衫"
        or any(k in joined for k in ("卫衣", "套头衫", "毛衣", "针织衫", "套头", "圆领", "T恤", "短袖"))
    )

    if body_zone == "upper_body" and (explicit_no_zip or (is_knit_or_sweatshirt and not explicit_zip)):
        profile_type = "pullover_hoodie" if has_hood else "pullover_crewneck"
        return {
            "profile_type": profile_type,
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
        return {
            "profile_type": "zip_outerwear",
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

    return {
        "profile_type": "general_wearable",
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
    if any(k in t for k in ("正红", "大红", "橘红", "橙色", "荧光", "亮黄", "明黄", "宝蓝", "电光蓝", "紫色", "玫红", "拼色", "撞色")):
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
            if "背" in desc:
                desc = re.sub(r"[^，。；]*背[^，。；]*", "保持正面与45°前斜侧视角自然构图", desc)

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


def _normalize_pose_entry(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("wireframe_path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp:
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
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
        "hand_gesture": str(raw.get("hand_gesture") or "").strip(),
        "prop_generic_desc": str(raw.get("prop_generic_desc") or "").strip(),
        "expression_cue": str(raw.get("expression_cue") or "").strip(),
        "micro_action_cue": str(raw.get("micro_action_cue") or "").strip(),
        "suitable_categories": raw.get("suitable_categories") or [],
        "suitable_tags": raw.get("suitable_tags") or [],
        "action_prompt_cn": str(raw.get("action_prompt_cn") or "").strip(),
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


def _normalize_env_entry(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> Optional[dict[str, Any]]:
    raw_fp = str(raw.get("file_path") or raw.get("path") or raw.get("relative_path") or "").strip()
    fp = _resolve_existing_path(raw_fp, base_dirs or [])
    if not fp:
        return None
    cat_l3 = str(raw.get("cat_l3") or raw.get("cate3") or "").strip()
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
        "scene_tags": scene_tags,
        "suitable_zones": norm_zones,
        "cat_l3": cat_l3,
        "product_mode": pmode,
        "palettes": raw.get("palettes") or [],
        "env_prompt_cn": str(raw.get("env_prompt_cn") or "").strip(),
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


def _normalize_persona_card(raw: dict[str, Any], base_dirs: Optional[list[Path]] = None) -> dict[str, Any]:
    card = dict(raw)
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


def _canonical_color_bucket(raw_key: str, val: dict[str, Any]) -> str:
    b = str(val.get("bucket") or "").strip().lower()
    if b in ("dark_tone", "light_white", "vivid_accent", "earth_neutral", "cool_outdoor"):
        return b
    k = str(raw_key or "").strip().lower()
    for prefix in ("color:", "color-", "color_"):
        if k.startswith(prefix):
            k = k[len(prefix):]
    k = k.replace("-", "_")
    if k in ("dark_tone", "light_white", "vivid_accent", "earth_neutral", "cool_outdoor"):
        return k
    return k or "dark_tone"


def _merge_color_matrix(
    default_matrix: dict[str, Any],
    incoming: dict[str, Any],
    base_dirs: Optional[list[Path]] = None,
) -> dict[str, Any]:
    merged = {k: dict(v) for k, v in (default_matrix or {}).items() if isinstance(v, dict)}
    for raw_k, raw_v in (incoming or {}).items():
        if not isinstance(raw_v, dict):
            continue
        canon = _canonical_color_bucket(raw_k, raw_v)
        base_v = dict(merged.get(canon) or {})
        base_zo = dict(base_v.get("zone_overrides") or {}) if isinstance(base_v.get("zone_overrides"), dict) else {}
        inc_zo = raw_v.get("zone_overrides") if isinstance(raw_v.get("zone_overrides"), dict) else {}
        merged_zo = dict(base_zo)
        for zk, zv in inc_zo.items():
            if isinstance(zv, dict):
                zbase = dict(merged_zo.get(zk) or {})
                zbase.update(zv)
                merged_zo[zk] = zbase
        base_v.update(raw_v)
        if merged_zo:
            base_v["zone_overrides"] = merged_zo
        base_v["bucket"] = canon
        if str(raw_k).upper().startswith("COLOR-") and not base_v.get("id"):
            base_v["id"] = raw_k
        raw_img = str(raw_v.get("file_path") or raw_v.get("image_path") or raw_v.get("relative_path") or "").strip()
        if raw_img:
            fp = _resolve_existing_path(raw_img, base_dirs or [])
            if fp:
                base_v["file_path"] = fp
        merged[canon] = base_v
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

    if assets_index_path:
        p = assets_index_path.expanduser()
        if p.is_file():
            try:
                snap = json.loads(p.read_text(encoding="utf-8"))
            except Exception:
                snap = {}
            base_dirs = [p.parent]
            if isinstance(snap, dict):
                if isinstance(snap.get("color_harmony_matrix"), dict) and snap["color_harmony_matrix"]:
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
            pack_dir = p
            for cand_name in ("03_system_assets_pack", "system_assets_pack"):
                if (p / cand_name).is_dir():
                    pack_dir = p / cand_name
                    break
            base_dirs = [
                pack_dir,
                pack_dir / "cards",
                pack_dir / "cards" / "personas",
                pack_dir / "cards" / "cameras",
                pack_dir / "color_harmony",
                pack_dir / "pose_singles",
                pack_dir / "env_sheets",
            ]
            ch_p = pack_dir / "color_harmony" / "color_harmony_matrix.json"
            if ch_p.is_file():
                snap_ch = json.loads(ch_p.read_text(encoding="utf-8"))
                if isinstance(snap_ch, dict) and snap_ch:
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
) -> tuple[float, list[str]]:
    """v3.2 语义空镜评分：结合 product_mode、body_zone、scene_affinity_tags 与专项场景门禁。"""
    score = 0.0
    matched_tags: list[str] = []
    if env.get("product_mode") == prod_mode:
        score += 10.0
    else:
        score -= 50.0
    if body_zone in (env.get("suitable_zones") or []):
        score += 8.0
    if cat_l3 and env.get("cat_l3") == cat_l3:
        score += 6.0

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
) -> tuple[bool, str, list[dict[str, Any]]]:
    """
    v3.2 场景准入门禁：
      - 室内/专项器物 (is_indoor_specialty=True) 必须在 env_sheets 中命中匹配专项场景（score > 0），否则直接 SKIPPED；
      - 同时输出按语义分降序排列的候选空镜列表供 candidate_envs 与选景复用。
    """
    all_envs = list(bundle.get("env_sheets") or [])
    scored: list[tuple[float, dict[str, Any]]] = []
    for e in all_envs:
        sc, _ = score_env_for_sku(e, prod_mode, body_zone, cat_l3, garment_profile, env_mode=env_mode)
        item = dict(e)
        item["_semantic_score"] = sc
        scored.append((sc, item))
    scored.sort(key=lambda pair: (-pair[0], int(pair[1].get("view_index") or 1), str(pair[1].get("asset_uid") or "")))
    ranked_envs = [pair[1] for pair in scored]

    if garment_profile.get("is_indoor_specialty"):
        has_matched_specialty = any(
            float(e.get("_semantic_score") or 0.0) > 0.0
            for e in ranked_envs
            if e.get("product_mode") == prod_mode or not all_envs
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
) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """构建供 VLM 重组或前端展示的 candidate_envs (最多 4 条) 与 candidate_poses (最多 8 条)。"""
    mode_envs = [e for e in ranked_envs if e.get("product_mode") == prod_mode] or ranked_envs
    candidate_envs: list[dict[str, Any]] = []
    seen_groups: set[str] = set()
    for e in mode_envs:
        gid = str(e.get("scene_group_id") or e.get("asset_uid") or "").strip()
        if gid and gid in seen_groups:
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
) -> tuple[list[dict[str, Any]], Optional[dict[str, Any]]]:
    """
    v3.2 先选景再定姿：
      1. 先按语义相关性与 env_mode 选定纯净空镜 picked_env；
      2. 再结合空镜 has_seating / has_bench 与商品 garment_profile 过滤并抽取 4 镜头线稿；
         - wearable：严格锁死 gender & age_group & body_zone，空镜无座椅时自动改用站立/走姿/半身；
         - object：仅抽取 body_zone=="object" 的静物构图稿 (POSE-OBJ-*)。
    """
    if not use_visual_assets:
        return [], None

    # 1. 先选纯净空镜（语义评分最高层级内按 seed + slot 轮换）
    all_envs = list(ranked_envs) if ranked_envs is not None else list(bundle.get("env_sheets") or [])
    mode_envs = [e for e in all_envs if e.get("product_mode") == prod_mode]
    zone_envs = [e for e in mode_envs if body_zone in (e.get("suitable_zones") or [])]
    cat_envs = [e for e in mode_envs if cat_l3 and e.get("cat_l3") == cat_l3]
    env_pool = zone_envs or cat_envs or mode_envs
    picked_env: Optional[dict[str, Any]] = None
    if env_pool:
        norm_env_mode = "single" if str(env_mode or "").strip().lower() == "single" else "multi_angle"
        if norm_env_mode == "multi_angle":
            ma_pool = [e for e in env_pool if e.get("env_variant") == "multi_angle"]
            if ma_pool:
                env_pool = ma_pool
        else:
            sg_pool = [e for e in env_pool if e.get("env_variant") == "single"]
            if sg_pool:
                env_pool = sg_pool
        v1_pool = [e for e in env_pool if int(e.get("view_index") or 1) == 1]
        anchor_pool = v1_pool if v1_pool else env_pool
        scored_pool = []
        for e in anchor_pool:
            sc = e.get("_semantic_score")
            if sc is None:
                sc, _ = score_env_for_sku(e, prod_mode, body_zone, cat_l3, garment_profile, env_mode=norm_env_mode)
            scored_pool.append((float(sc), e))
        max_sc = max(s for s, _ in scored_pool)
        top_tier = [e for s, e in scored_pool if s >= max_sc - 1.5]
        picked_env = top_tier[(seed_int + slot_idx * 5) % len(top_tier)]

    # 2. 基于空镜座椅属性与衣物结构选 4 镜头线稿
    picked_poses: list[dict[str, Any]] = []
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
        env_has_seating = bool(picked_env.get("has_seating")) if picked_env else True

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

                search_tiers: list[list[dict[str, Any]]] = []
                for g_match in (True, False):
                    for sc in pref_scales:
                        for age_fn in (_age_exact, _age_compatible, lambda _p: True):
                            matched = [
                                p for p in zone_poses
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

                for g_match in (True, False):
                    for target_s in slot_order:
                        for age_fn in (_age_exact, _age_compatible, lambda _p: True):
                            matched = [
                                p for p in zone_poses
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

                exact_g_zone = [p for p in zone_poses if _gender_exact(p)]
                if exact_g_zone:
                    search_tiers.append(exact_g_zone)
                search_tiers.append(zone_poses)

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

                if chosen is None:
                    for tier in search_tiers:
                        if tier:
                            chosen = tier[(seed_int + slot_idx * 7 + i * 3) % len(tier)]
                            break

                if chosen is not None:
                    picked_poses.append(chosen)

        if len(picked_poses) < 4:
            picked_poses = []

    return picked_poses, picked_env


def select_env_group_views(
    bundle: dict[str, Any],
    picked_env: Optional[dict[str, Any]],
    env_mode: str = "multi_angle",
) -> list[dict[str, Any]]:
    """收集同一 scene_group_id 下的 V1/V2/V3 多视角空镜列表；当 env_mode=='single' 时固定返回单张。"""
    if not picked_env:
        return []
    if str(env_mode or "").strip().lower() == "single":
        return [picked_env]
    gid = str(picked_env.get("scene_group_id") or "").strip()
    if not gid:
        return [picked_env]
    all_envs = list(bundle.get("env_sheets") or [])
    siblings = [
        e for e in all_envs
        if str(e.get("scene_group_id") or "").strip() == gid and e.get("product_mode") == picked_env.get("product_mode")
    ]
    if not siblings:
        return [picked_env]
    siblings.sort(key=lambda e: (int(e.get("view_index") or 1), str(e.get("asset_uid") or "")))
    return siblings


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
            "title": "原生日常纪实直拍",
            "device": "iPhone 24mm f/1.78 原生广角直拍",
            "focal_length": "24mm",
            "angle": "平视自然视角",
            "dof": "真实深景深，背景纹理清晰",
            "framing_rule": "主体居中保留10%呼吸留白",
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
            "title": "阴天5800K柔和漫射天光",
            "color_temp": "5800K",
            "light_direction": "全天穹均匀漫射顶侧光",
            "shadow_quality": "柔和无死黑硬影",
            "color_rule": "关闭滤镜偏色，精准还原商品固有色",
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


def resolve_zone_color_rule(color_rule: dict[str, Any], body_zone: str, color_bucket: str, primary_hex: str) -> dict[str, Any]:
    """解析部位自适应色卡：优先读取 color_rule.zone_overrides[body_zone]，否则回退智能默认表。"""
    resolved = dict(color_rule or {})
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
    resolved["bucket"] = color_bucket
    resolved["primary_hex"] = primary_hex
    return resolved


def _build_zone_outfit_clause(body_zone: str, color_rule: dict[str, Any]) -> str:
    """按售卖部位生成不抢主品的低饱和陪衬穿搭描述（严禁编造或覆盖主品自身颜色）。"""
    if body_zone == "object":
        return (
            f"陈列台面与背景协调：台面选用{color_rule.get('secondary_garment_desc') or '干净浅木纹/灰岩桌面'}（{color_rule.get('secondary_garment_hex') or '#8B8D8B'}），"
            f"背景色调接近 {color_rule.get('background_hex') or '#C8C6C0'}（{color_rule.get('background_desc') or ''}），绝不堆砌无关杂物。"
        )
    if body_zone == "headwear":
        return (
            f"配饰专属低饱和中性陪衬穿搭（绝对不抢头部主品帽子风头）："
            f"外套穿{color_rule.get('outerwear_desc')}（{color_rule.get('outerwear_hex')}），"
            f"内搭{color_rule.get('inner_layer_desc')}（{color_rule.get('inner_layer_hex')}），"
            f"下装{color_rule.get('secondary_garment_desc')}（{color_rule.get('secondary_garment_hex')}），全部无商标无印花。"
        )
    if body_zone == "handwear":
        return (
            f"手部配饰专属低饱和中性陪衬穿搭（突出手套与腕口）："
            f"上身外穿{color_rule.get('outerwear_desc')}（{color_rule.get('outerwear_hex')}，袖口利落露出手套腕口），"
            f"内搭{color_rule.get('inner_layer_desc')}（{color_rule.get('inner_layer_hex')}），"
            f"下装{color_rule.get('secondary_garment_desc')}（{color_rule.get('secondary_garment_hex')}），严禁双手插兜。"
        )
    if body_zone == "lower_body":
        return (
            f"下装裤型专属陪衬穿搭（完整露腰线、不遮挡裤型）："
            f"上身搭短款无标{color_rule.get('outerwear_desc')}（{color_rule.get('outerwear_hex')}）配{color_rule.get('inner_layer_desc')}（{color_rule.get('inner_layer_hex')}），"
            f"脚穿{color_rule.get('footwear_desc')}（{color_rule.get('footwear_hex')}）锚定裤脚。"
        )
    if body_zone == "footwear":
        return (
            f"鞋履专属陪衬穿搭（利落露踝/鞋面，绝不遮挡鞋身）："
            f"上装穿{color_rule.get('outerwear_desc')}（{color_rule.get('outerwear_hex')}）配{color_rule.get('inner_layer_desc')}（{color_rule.get('inner_layer_hex')}），"
            f"裤装穿{color_rule.get('secondary_garment_desc')}（{color_rule.get('secondary_garment_hex')}，裤脚自然齐踝不盖鞋面），"
            f"袜口选用{color_rule.get('footwear_desc')}（{color_rule.get('footwear_hex')}）。"
        )
    # upper_body
    return (
        f"上装专属低饱和陪衬穿搭（严禁叠穿其他外套覆盖主品上衣）："
        f"内搭{color_rule.get('inner_layer_desc')}（{color_rule.get('inner_layer_hex')}），"
        f"下装{color_rule.get('secondary_garment_desc')}（{color_rule.get('secondary_garment_hex')}），"
        f"鞋履{color_rule.get('footwear_desc')}（{color_rule.get('footwear_hex')}）。"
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


def _format_camera_and_lighting_text(cam_rule: dict[str, Any], light_rule: dict[str, Any]) -> str:
    cam_title = str(cam_rule.get("title") or cam_rule.get("id") or "原生机位").strip()
    cam_dev = str(cam_rule.get("device") or cam_rule.get("focal_length") or "iPhone 24mm 广角").strip()
    cam_angle = str(cam_rule.get("angle") or "").strip()
    cam_dof = str(cam_rule.get("dof") or "真实自然景深").strip()
    cam_frame = str(cam_rule.get("framing_rule") or "").strip()
    cam_parts = [f"{cam_title}（{cam_dev}"]
    if cam_angle:
        cam_parts.append(cam_angle)
    cam_parts.append(cam_dof)
    if cam_frame:
        cam_parts.append(cam_frame)
    cam_str = "，".join(cam_parts) + "）"

    l_title = str(light_rule.get("title") or light_rule.get("id") or "自然天光").strip()
    l_temp = str(light_rule.get("color_temp") or "").strip()
    l_dir = str(light_rule.get("light_direction") or light_rule.get("light") or "").strip()
    l_shadow = str(light_rule.get("shadow_quality") or "").strip()
    l_color = str(light_rule.get("color_rule") or cam_rule.get("color_rule") or "精准还原商品固有色").strip()
    l_parts = [f"{l_title}" + (f"({l_temp})" if l_temp else "")]
    if l_dir:
        l_parts.append(l_dir)
    if l_shadow:
        l_parts.append(l_shadow)
    if l_color:
        l_parts.append(l_color)
    light_str = "，".join(l_parts)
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
) -> tuple[str, str, str, str, str, str]:
    """
    v3.2 分镜眼神朝向分化与服饰/空镜结构对齐：
      返回 (head_and_gaze, action_and_hands, adapted_desc, seat_guard_clause, shot_label_out, view_ref_out)
    """
    profile = garment_profile or {}
    no_zipper = (not bool(profile.get("has_zipper", True))) and body_zone == "upper_body" and prod_mode == "wearable"
    env_has_seating = bool(shot_env.get("has_seating")) if (attach_env and shot_env is not None) else True
    env_has_bench = bool(shot_env.get("has_bench")) if (attach_env and shot_env is not None) else True

    # 1. 3 镜头人物眼神与头颈朝向强制分化
    if prod_mode == "object":
        head_and_gaze = "局部微距无人物头脸" if shot_idx == 4 else "器物实拍聚焦商品主体（无正面人物肖像，仅手部自然持握或桌面静物构图）"
    elif not include_persona_ref:
        head_and_gaze = "无头局部微距特写（严禁出现人脸）"
    elif shot_idx == 1:
        head_and_gaze = "头颈正面微偏10°~15°，目光自然平视镜头，嘴唇自然轻合微抿"
    elif shot_idx == 2:
        if body_zone == "footwear":
            head_and_gaze = "头颈向侧下方微倾30°~40°，视线顺着迈步方向落向前方路面，明确不看镜头"
        elif body_zone == "lower_body":
            head_and_gaze = "头颈向侧下方微偏30°~40°，垂眸自然看向手中轻理的裤腰抽绳或前侧步伐，明确不看镜头"
        else:
            head_and_gaze = "头颈向侧方转动35°~45°，低眸垂视正在轻触/整理的袖口、帽檐或领口细节，明确不看镜头"
    else:
        head_and_gaze = "行进或驻足抓拍，侧头45°~60°望向画面侧前方远景自然风光，明确不看镜头"

    # 2. 结构感知自适应分镜描述与动作/手部规范（先清洗原始文本，再写入显式禁忌以免误替换“无拉链/严禁拉链”）
    shot_label_out = str(adapted_sh.get("shot_label") or "")
    view_ref_out = str(adapted_sh.get("view_ref") or "")
    desc = _sanitize_zip_and_seat_text(str(adapted_sh.get("desc") or ""), no_zipper, env_has_seating, env_has_bench)

    if no_zipper:
        if shot_idx == 2:
            shot_label_out = "胸上近景（罗纹领缘与肩袖剪裁）"
            if profile.get("profile_type") == "pullover_hoodie":
                desc = "胸上近景，单手自然轻触罗纹袖口或轻理连帽抽绳与肩袖立体剪裁（无门襟拉链款式，严禁捏拉链或拉防风立领）"
            else:
                desc = "胸上近景，单手轻挽罗纹袖口或轻触圆领罗纹领缘，展示领口弧度与肩袖垂坠织物肌理（套头圆领无拉链款式，严禁拉立领或捏拉链）"
        elif shot_idx == 4:
            shot_label_out = "罗纹领口/袖口走线微距"
            view_ref_out = "下半区局部织物与印花微距框"
            desc = "核心局部微距特写：圆领/领口罗纹包边、袖口针织走线、胸前印花/刺绣及真实面料纹理细节（本款无拉链无立领无魔术贴，严禁虚构拉链五金）"

    seat_guard_clause = ""
    if prod_mode == "wearable" and shot_idx == 3:
        if attach_env and shot_env is not None:
            if not env_has_seating:
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, False, False)
                if body_zone == "upper_body":
                    if no_zipper:
                        desc = "七分身至全身自然站立或轻缓迈步动态，单手轻插裤袋展现落肩垂坠版型与下摆罗纹，轮廓舒展真实"
                    else:
                        desc = "七分身至全身在实景中自然站立或迈步，单手轻插兜展现下摆版型与活动余量"
                seat_guard_clause = "当前实景空镜无座椅/长椅，本镜头严格保持站立或缓步状态，严禁凭空添画任何木条长椅或石凳"
            elif not env_has_bench:
                shot_label_out = _sanitize_zip_and_seat_text(shot_label_out, no_zipper, True, False)
                pic_txt = env_pic_ref or "实景空镜"
                seat_guard_clause = f"仅借助 {pic_txt} 画面中真实存在的石阶/石块自然坐姿，严禁凭空添画公园木条长椅"

    # 3. action_and_hands 摘要
    hand_raw = str((matched_pose or {}).get("hand_gesture") or "").strip()
    act_raw = str((matched_pose or {}).get("action_prompt_cn") or "").strip()
    act_clean = _sanitize_zip_and_seat_text(act_raw, no_zipper, env_has_seating, env_has_bench)
    hand_clean = _sanitize_zip_and_seat_text(hand_raw, no_zipper, env_has_seating, env_has_bench)
    if no_zipper and shot_idx == 2:
        action_and_hands = "单手轻挽罗纹袖口或轻理圆领领缘，另一手自然下垂"
    elif no_zipper and shot_idx == 4:
        action_and_hands = "无拉链微距特写：展现罗纹领口/袖口走线与织物肌理（严禁拉链/立领/魔术贴）"
    elif act_clean:
        action_and_hands = f"{act_clean}" + (f"（手型：{hand_clean}）" if hand_clean and hand_clean != "无" else "")
    else:
        action_and_hands = desc

    return head_and_gaze, action_and_hands, desc, seat_guard_clause, shot_label_out, view_ref_out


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
    pose_metas: list[dict[str, Any]],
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
) -> dict[str, Any]:
    """
    编译多图参考 Prompt（支持 v3.1 single 单图四镜头编排、Scene Pack 视角轮换、拆分机位/光影纯文本规则与 v2.2 grid 兼容模式）。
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
    depollution_header = (
        f"【核心参照解包与防展板污染指令】：{p1} 是唯一 16:9 {clean_desc}事实真值（{upper_view_desc}，下半区为细节与材质微距框），"
        f"仅将其中的单件核心商品【{sku_name}】提取作为真实穿戴/使用的唯一实物原型；"
        f"完全忽略 {p1} 的纯白网格排版、灰线、微距嵌套框与说明文字，生成画面绝对不出现白底展板边框、多个重复商品或任何汉字字母标签。"
        f"{no_back_lock}{absent_clause}{mat_clause}"
    )

    zone_outfit_clause = _build_zone_outfit_clause(body_zone, color_rule)
    active_lighting = lighting_rule or {
        "id": "LIGHT-OVERCAST-SOFT",
        "lighting_tag": str((env_meta or {}).get("lighting_tag") or "overcast_soft"),
        "title": "自然天光",
        "light_direction": str(camera.get("light") or "自然漫射天光"),
        "color_rule": str(camera.get("color_rule") or "精准还原商品固有色"),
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
        has_pose_ref = use_visual_assets and len(pose_metas) == 4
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

        anchor_block = (
            f"【共享一致性锚定】：{persona.get('gender', '男')}性东亚素人模特（{persona.get('age', '')}，{persona.get('face_bone', '')}，{persona.get('hair', '')}，"
            f"表情管理：{persona.get('expression_management') or persona.get('expression', '')}；{age_pose_guard}"
            f"配饰仅用{persona.get('accessories', '无')}）；{zone_outfit_clause}"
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
            "最终成片要求：四格合为同一主体在同一真实场景同一时段自然连拍的真实 iOS/微单原片质感，皮肤毛孔与织物/器物材质纹理真实自然，全图无任何文字、边框与水印。"
            f"{extra_rules_block}"
        )
        return {"grid_prompt": grid_prompt, "single_prompts": {}, "shots_plan": []}

    # ==================== 2. v3.1 默认 mode == "single"（单图四镜头精准编排 + Scene Pack 轮换） ====================
    shot_specs = BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"]
    persona_fp = str(persona.get("file_path") or "").strip()
    persona_has_file = bool(persona_fp and Path(persona_fp).is_file())
    views_list = [v for v in (env_group_views or []) if v.get("file_path") and Path(str(v["file_path"])).is_file()]
    if not views_list and env_meta and env_meta.get("file_path") and Path(str(env_meta["file_path"])).is_file():
        views_list = [env_meta]

    single_prompts: dict[str, str] = {}
    shots_plan: list[dict[str, Any]] = []

    for idx, base_sh in enumerate(shot_specs):
        shot_idx = int(base_sh["shot_index"])
        adapted_sh = _adapt_shot_for_verified_views(base_sh, mv_meta)
        matched_pose = pose_metas[idx] if (use_visual_assets and idx < len(pose_metas)) else None

        # Scene Pack 多视角轮换：若有 V1/V2/V3，则 shots_plan[0..3] 依次分配（第4镜微距沿用 V3 近景纹理或 V4）
        shot_env: Optional[dict[str, Any]] = None
        if use_visual_assets and views_list:
            if len(views_list) >= 3:
                shot_env = views_list[min(idx, len(views_list) - 1)]
            else:
                shot_env = views_list[idx % len(views_list)]

        # 确定本镜头的实际景别与是否包含人物/人设参考
        effective_scale = str(base_sh["shot_scale"])
        if matched_pose and matched_pose.get("shot_scale") in VALID_SHOT_SCALES:
            effective_scale = str(matched_pose["shot_scale"])

        shot_cam_rule = select_camera_rule(camera_rules or [camera], body_zone, effective_scale, seed_int, slot_idx + idx)
        shot_cam_light_text = _format_camera_and_lighting_text(shot_cam_rule, active_lighting)

        include_persona_ref = (prod_mode == "wearable") and (not _is_headless_shot(effective_scale, matched_pose))
        attach_persona = include_persona_ref and use_visual_assets and persona_has_file
        attach_pose = use_visual_assets and (matched_pose is not None)
        attach_env = bool(use_visual_assets and shot_env and shot_env.get("file_path"))

        # 动态编排实际传入生图引擎的 <Picture 1..N> 角色映射，严禁引空！
        ref_roles: list[str] = ["multiview"]
        if attach_persona:
            ref_roles.append("persona")
        if attach_pose:
            ref_roles.append("pose")
        if attach_env:
            ref_roles.append("env")
        pic_map = {role: f"<Picture {i}>" for i, role in enumerate(ref_roles, 1)}

        ref_clauses: list[str] = [f"{pic_map['multiview']} 锁定主品【{sku_name}】真实外观"]
        if "persona" in pic_map:
            ref_clauses.append(
                f"{pic_map['persona']} 为 16:9 纯白底 1×4 人物三视图设定板实图（{persona.get('title') or persona['age']}，"
                f"左起正面/侧面/背面全身三视图与右侧正面头肩特写；仅从 {pic_map['persona']} 第 4 格头肩特写与前 3 格全身比例抽取同一东亚素人的五官骨相、发丝肤质与体态用于自然转头，"
                f"严禁在单张成图中出现 1×4 多格分割排版或纯白棚底，严禁复制 {pic_map['persona']} 设定板上的基础素色T恤/休闲裤鞋覆盖或替换 {pic_map['multiview']} 主品）"
            )
        if "pose" in pic_map and matched_pose is not None:
            pose_title = matched_pose.get("title") or matched_pose.get("asset_uid") or effective_scale
            if prod_mode == "object":
                ref_clauses.append(
                    f"{pic_map['pose']} 为静物通用几何占位与空间透视构图线稿（{pose_title}）：仅锁商品的几何摆放角度、画面空间占比、桌面/挂载位置及手部握持尺度关系，"
                    f"严禁抄袭 {pic_map['pose']} 中通用方盒/圆柱占位体块的外轮廓形状，也严禁将黑线稿线条画入成图；商品外形细节 100% 锁死 {pic_map['multiview']}"
                )
            else:
                ref_clauses.append(
                    f"{pic_map['pose']} 为动作骨骼构图线稿（{pose_title}，仅对齐人体比例、头颈角度、手型与道具方位，严禁将黑线稿线条或人台关节画入成图）"
                )
        if "env" in pic_map and shot_env is not None:
            env_title = shot_env.get("title") or shot_env.get("asset_uid") or "实景空镜"
            v_idx = int(shot_env.get("view_index") or 1)
            ref_clauses.append(
                f"{pic_map['env']} 为单张纯净实景空镜（{env_title} · 视角V{v_idx}，仅还原真实空间透视与地面/墙面质感，严禁在成图上绘制任何白色色卡条、HEX色值文字或拼图分格）"
            )

        if len(ref_clauses) == 1:
            ref_guide_line = f"【单图参考锁】：严格且仅基于 {pic_map['multiview']} 完成单张 3:4 全画幅实拍，绝不出现白底展板边框或拼图分割。"
        else:
            ref_guide_line = "【多参精准对齐】：\n- " + "；\n- ".join(ref_clauses) + "。"

        # v3.2 眼神分化、服饰结构适应与座椅/木椅防幻觉过滤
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
        )

        # 动作、微动作与表情管理融合（严格按套头无拉链与空镜座椅清洗残留描述）
        pose_details: list[str] = []
        if matched_pose is not None:
            act = _sanitize_zip_and_seat_text(str(matched_pose.get("action_prompt_cn") or ""), no_zipper, env_has_seating, env_has_bench)
            hand = _sanitize_zip_and_seat_text(str(matched_pose.get("hand_gesture") or ""), no_zipper, env_has_seating, env_has_bench)
            prop = str(matched_pose.get("prop_generic_desc") or "").strip()
            exp_cue = str(matched_pose.get("expression_cue") or "").strip()
            micro_cue = _sanitize_zip_and_seat_text(str(matched_pose.get("micro_action_cue") or ""), no_zipper, env_has_seating, env_has_bench)
            if act and (has_back or not any(tok in act for tok in ("背影", "背对", "背面", "后背"))):
                pose_details.append(f"动作体态参考：{act.rstrip('。；; ')}")
            if hand and hand != "无":
                pose_details.append(f"五指手型：{hand}")
            if prop and prop != "无":
                pose_details.append(f"极简无标道具：{prop}")
            if exp_cue and include_persona_ref:
                pose_details.append(f"镜头微表情：{exp_cue}")
            if micro_cue:
                pose_details.append(f"肢体微动作：{micro_cue}")

        if attach_env and shot_env is not None:
            env_title = shot_env.get("title") or shot_env.get("asset_uid") or "实景空镜"
            env_p = str(shot_env.get("env_prompt_cn") or env_title).strip()
            v_idx = int(shot_env.get("view_index") or 1)
            ltag = str(shot_env.get("lighting_tag") or active_lighting.get("lighting_tag") or "overcast_soft")
            pure_env_scene = f"严格100%还原 {pic_map['env']} 所选实景（{env_title} · 视角V{v_idx}，{env_p}，自然光影 {ltag}，严禁混入其它未选场所）"
        else:
            pure_env_scene = (
                f"{archetype['scene_desc']}，环境底色接近 {color_rule.get('background_hex', '#D4D3CE')}，"
                f"{color_rule.get('background_desc', '')}"
            )

        if prod_mode == "wearable":
            if include_persona_ref:
                exp_mgmt = str(persona.get("expression_management") or persona.get("expression") or "").strip()
                micro_rules = str(persona.get("micro_action_rules") or "").strip()
                distilled_app = str(persona.get("distilled_appearance_cn") or "").strip()
                app_text = distilled_app if distilled_app else f"{persona.get('face_bone', '')}，{persona.get('hair', '')}"
                persona_block = (
                    f"【人物与表情微动作规范】：{persona.get('gender', '男')}性东亚素人（{persona.get('age', '')}，{app_text}，"
                    f"配饰仅用{persona.get('accessories', '无')}）；"
                    f"表情管理：{exp_mgmt}；微动作规范：{micro_rules}；"
                    f"【本镜眼神与头颈朝向】：{head_and_gaze}；{age_pose_guard}"
                )
            else:
                persona_block = f"【无头局部/微距构图规范】：{head_and_gaze}，严禁出现多余人脸或全身远景，真实皮肤手部纹理或地面触感自然；"
            scene_bg = f"真实日常场景（{pure_env_scene}）；"
            anchor_block = f"{persona_block}{zone_outfit_clause}{scene_bg}{shot_cam_light_text}"
        else:
            anchor_block = (
                f"【器物实拍场景与机位规范】：全程置于真实日常使用场景（{pure_env_scene}）；"
                f"{zone_outfit_clause}{shot_cam_light_text}"
            )

        pose_extra_line = f"；{'；'.join(pose_details)}" if pose_details else ""
        forb_parts: list[str] = []
        if adapted_sh.get("forbidden"):
            forb_parts.append(str(adapted_sh["forbidden"]))
        if no_zipper:
            forb_parts.append("本款为套头无拉链款式，严禁出现拉高防风立领、捏门襟拉链、压胶拉链头或魔术贴调节袢")
        if seat_guard_clause:
            forb_parts.append(seat_guard_clause)
        forbidden_line = f"；【禁忌红线】：{'；'.join(forb_parts)}" if forb_parts else ""

        prompt_text = (
            f"{depollution_header}\n"
            f"{dir_clause}\n"
            f"【单张 3:4 满画幅实拍生图任务 · 镜头 {shot_idx}/4 · {shot_label_out}（{effective_scale}）】：生成一张完整单一画幅 3:4 真实生活种草照片（严禁 2×2 拼图分格、严禁白边白条）。\n"
            f"{ref_guide_line}\n"
            f"{anchor_block}\n"
            f"【本镜头构图与主体指令（参照 {pic_map['multiview']} {view_ref_out}）】：{adapted_desc}；"
            f"头颈眼神：{head_and_gaze}；核心手部动作：{action_and_hands}{pose_extra_line}{forbidden_line}；"
            "画面构图完整居中，保留 10% 呼吸留白，呈现 iOS/微单真实生活直拍原生肌理，零文字、零贴纸、零水印。"
            f"{extra_rules_block}"
        )

        single_prompts[f"shot_{shot_idx}"] = prompt_text
        shots_plan.append({
            "shot_index": shot_idx,
            "shot_scale": effective_scale,
            "shot_label": shot_label_out,
            "body_zone": body_zone,
            "head_and_gaze": head_and_gaze,
            "action_and_hands": action_and_hands,
            "pose_uid": str(matched_pose["asset_uid"]) if matched_pose else "",
            "pose_path": str(matched_pose["file_path"]) if matched_pose else "",
            "pose_url": str(matched_pose.get("file_url") or "") if matched_pose else "",
            "env_uid": str(shot_env["asset_uid"]) if shot_env else "",
            "env_path": str(shot_env["file_path"]) if shot_env else "",
            "env_url": str(shot_env.get("file_url") or "") if shot_env else "",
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
        })

    return {"grid_prompt": "", "single_prompts": single_prompts, "shots_plan": shots_plan}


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

    color_matrix = bundle.get("color_harmony_matrix") or {}
    raw_color_rule = color_matrix.get(color_bucket) or next(iter(color_matrix.values()))
    color_rule = resolve_zone_color_rule(raw_color_rule, body_zone, color_bucket, primary_hex)

    seed_key = sku_id or (mv_path.stem if mv_path else sku_name)
    seed_int = int(hashlib.md5(seed_key.encode("utf-8")).hexdigest()[:8], 16)
    slot_num = max(1, min(5, int(payload.get("slot_index") or 1)))
    slot_idx = slot_num - 1
    orthogonal_dir = ORTHOGONAL_DIRECTIONS[slot_idx]

    mode_archetypes = [a for a in bundle["archetypes"] if a.get("mode") == prod_mode] or bundle["archetypes"]
    hint_archs = [a for a in mode_archetypes if cat_l3 and cat_l3 in (a.get("categories_hint") or [])]
    if hint_archs and slot_idx % 2 == 0:
        archetype = hint_archs[0]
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

    run_mode = str(payload.get("mode") or "single").strip().lower()
    if run_mode not in ("grid", "single"):
        run_mode = "single"

    # v3.2 场景准入门禁：若为室内/专项器物且空镜库未收录匹配场景，直接返回 SKIPPED
    admitted, skip_reason, ranked_envs = check_scene_admission(
        bundle=bundle,
        prod_mode=prod_mode,
        body_zone=body_zone,
        cat_l3=cat_l3,
        garment_profile=garment_profile,
        env_mode=env_mode,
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
            "color_harmony_rule": color_rule,
            "persona": persona,
            "camera_rule": None,
            "lighting_rule": None,
            "camera_lighting": {},
            "multiview_meta": mv_meta,
            "grid_prompt": "",
            "single_prompts": {},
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
                "color_card": color_rule,
            },
            "recommended_lora": rec_lora,
            "copywriting_input": None,
        }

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
    )
    env_group_views = select_env_group_views(bundle, env_meta, env_mode=env_mode) if use_visual_assets else []

    camera_rules = list(bundle.get("camera_rules") or bundle.get("camera_lighting_cards") or [])
    cover_scale = (BODY_ZONE_SHOT_PLANS.get(body_zone) or BODY_ZONE_SHOT_PLANS["upper_body"])[0]["shot_scale"]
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
    mv_summary = str(payload.get("multiview_summary") or "").strip()
    extra_rules = str(payload.get("extra_skill_rules") or "").strip()
    if mv_summary and mv_summary not in extra_rules:
        summary_rule = f"多视图结构核验摘要：{mv_summary}"
        extra_rules = f"{summary_rule}\n{extra_rules}" if extra_rules else summary_rule

    run_mode = str(payload.get("mode") or "single").strip().lower()
    if run_mode not in ("grid", "single"):
        run_mode = "single"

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
    )

    pose_paths = [p["file_path"] for p in pose_metas]
    pose_uids = [p["asset_uid"] for p in pose_metas]
    pose_urls = [p["file_url"] for p in pose_metas]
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
            "asset_uid": v.get("asset_uid") or "",
            "title": v.get("title") or "",
            "view_index": int(v.get("view_index") or 1),
            "scene_group_id": v.get("scene_group_id") or "",
            "env_variant": v.get("env_variant") or "",
            "lighting_tag": v.get("lighting_tag") or "",
            "file_path": v.get("file_path") or "",
            "file_url": v.get("file_url") or "",
        }
        for v in env_group_views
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
        if use_visual_assets and persona_image_path and len(pose_paths) == 4 and bool(env_sheet_path):
            fusion_mode = "wearable-single-4ref"
        elif use_visual_assets and len(pose_paths) == 4 and bool(env_sheet_path):
            fusion_mode = "wearable-single-3ref"
        elif use_visual_assets and (len(pose_paths) == 4 or bool(env_sheet_path)):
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
