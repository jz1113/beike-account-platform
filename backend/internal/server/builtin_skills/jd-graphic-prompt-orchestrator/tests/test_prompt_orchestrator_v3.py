#!/usr/bin/env python3
"""
jd-graphic-prompt-orchestrator v3.0 全面单元测试（纯标准库 unittest）

覆盖:
  1. 6 大部位域识别 infer_sku_body_zone (headwear/handwear/upper_body/lower_body/footwear/object)
  2. SKU 优先性别与年龄段锁定 infer_sku_target_persona (middle_aged 爸爸/妈妈, youth 大童, 男/女/通用)
  3. 部位自适应色卡解析 (COLOR-DARK-TONE 等键名兼容 + zone_overrides)
  4. 全 6 大部位域 + 中老年爸爸装 + 大童 + 男女鞋 端到端单图四镜头编排
  5. 帽子绝不抽鞋特写、男鞋绝不配女模、无背面禁拍锁、器物零人体线稿、include_persona_ref 与 <Picture 1..4> 严格一致
  6. v2.2 旧快照向后兼容、grid 模式兼容、use_visual_assets=false 降级、CLI orchestrate --json-stdin
"""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SKILL_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = SKILL_ROOT / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

import prompt_orchestrator as po  # noqa: E402


def _make_dummy_png(path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    # 最小合法 1x1 RGB PNG（零第三方库依赖）
    path.write_bytes(
        b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01"
        b"\x08\x02\x00\x00\x00\x90wS\xde\x00\x00\x00\x0cIDATx\x9cc`\x00\x00"
        b"\x00\x02\x00\x01\xe2!\xbc3\x00\x00\x00\x00IEND\xaeB`\x82"
    )


def _build_v3_pack(root: Path) -> Path:
    pack = root / "system_assets_pack"
    poses = []
    zone_specs = [
        ("headwear", "HEAD", "HEAD_CLOSEUP", "HALF_BODY", "male", "young_adult", "头肩45度特写帽占C位"),
        ("headwear", "HEAD", "CHEST_HALF", "HALF_BODY", "male", "young_adult", "胸上半身轻扶帽檐"),
        ("headwear", "HEAD", "THREE_QUARTER", "FULL_BODY", "unisex", "all", "七分身户外步道戴帽"),
        ("headwear", "HEAD", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "帽檐刺绣与针织微距"),
        ("headwear", "HEAD", "HEAD_CLOSEUP", "HALF_BODY", "female", "young_adult", "女款头肩45度扶帽特写"),
        ("headwear", "HEAD", "HEAD_CLOSEUP", "HALF_BODY", "female", "young_adult", "帽饰头肩微仰特写 · 女 · 清风回眸"),
        ("headwear", "HEAD", "CHEST_HALF", "HALF_BODY", "female", "young_adult", "帽饰胸上半身 · 女 · 抬手扶帽迈步感"),

        ("handwear", "HAND", "CHEST_HALF", "HALF_BODY", "female", "young_adult", "手套胸上半身 · 女 · 双手抬至胸前展示"),
        ("handwear", "HAND", "CHEST_HALF", "HALF_BODY", "male", "young_adult", "手套胸上半身 · 男 · 拉前襟拉链实测感"),
        ("handwear", "HAND", "HAND_DETAIL", "DETAIL_POV", "female", "young_adult", "手套局部特写 · 女 · 握持极简登山杖手柄"),
        ("handwear", "HAND", "HAND_DETAIL", "DETAIL_POV", "male", "young_adult", "手套局部特写 · 男 · 骑行握把抓握姿态"),
        ("handwear", "HAND", "HAND_DETAIL", "DETAIL_POV", "unisex", "all", "手套掌心朝前特写 · 通用 · 五指张开"),
        ("handwear", "HAND", "HAND_DETAIL", "DETAIL_POV", "unisex", "all", "手套扣腕整理特写 · 通用 · 轻触手腕防风扣"),
        ("handwear", "HAND", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "触屏指尖捏合微距 · 通用 · 拇指食指灵巧态"),
        ("handwear", "HAND", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "手背拱起关节微距 · 通用 · 抓握贴合弧度"),

        ("upper_body", "UPPER", "THREE_QUARTER", "FULL_BODY", "male", "middle_aged", "七分身爸爸户外站走展示冲锋衣"),
        ("upper_body", "UPPER", "CHEST_HALF", "HALF_BODY", "male", "middle_aged", "胸上立领拉链近景"),
        ("upper_body", "UPPER", "SEATED_FULL", "DYNAMIC_SEATED", "male", "all", "石阶自然坐姿展示上衣版型"),
        ("upper_body", "UPPER", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "门襟防水拉链与袖口微距"),
        ("upper_body", "UPPER", "THREE_QUARTER", "FULL_BODY", "female", "young_adult", "女款七分身自然站走"),
        ("upper_body", "UPPER", "FULL_BODY", "FULL_BODY", "female", "young_adult", "背影转身展示后背版型", True),

        ("lower_body", "LOWER", "FULL_BODY", "FULL_BODY", "male", "young_adult", "全身正面腿型裤装展示"),
        ("lower_body", "LOWER", "THREE_QUARTER", "HALF_BODY", "male", "young_adult", "迈步侧斜裤型动态"),
        ("lower_body", "LOWER", "SEATED_FULL", "DYNAMIC_SEATED", "unisex", "all", "台阶坐姿屈膝裤型实测"),
        ("lower_body", "LOWER", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "腰头抽绳与束脚加绒微距"),

        ("footwear", "SHOE", "LOW_ANGLE_SHOE", "DETAIL_POV", "male", "young_adult", "男款低机位双脚迈步特写"),
        ("footwear", "SHOE", "FULL_BODY", "FULL_BODY", "male", "young_adult", "男款全身露鞋比例穿搭"),
        ("footwear", "SHOE", "SEATED_FULL", "DYNAMIC_SEATED", "male", "young_adult", "男款台阶坐姿侧展鞋底"),
        ("footwear", "SHOE", "MACRO_DETAIL", "DETAIL_POV", "unisex", "all", "鞋面网布与大底齿纹微距"),
        ("footwear", "SHOE", "LOW_ANGLE_SHOE", "DETAIL_POV", "female", "young_adult", "女款低机位双脚迈步特写"),
        ("footwear", "SHOE", "FULL_BODY", "FULL_BODY", "female", "young_adult", "女款全身露鞋穿搭"),
        ("footwear", "SHOE", "SEATED_FULL", "DYNAMIC_SEATED", "female", "young_adult", "女款台阶坐姿侧展鞋底"),
    ]
    for idx, item in enumerate(zone_specs, 1):
        zone, ztag, scale, slot, gender, age_group, title = item[:7]
        has_back = bool(item[7]) if len(item) > 7 else False
        uid = f"pose:POSE-{ztag}-{scale}-{gender[0].upper()}-{idx:03d}"
        png = pack / "pose_singles" / slot / f"POSE-{ztag}-{idx:03d}.png"
        _make_dummy_png(png)
        poses.append({
            "asset_uid": uid,
            "title": title,
            "body_zone": zone,
            "shot_scale": scale,
            "slot": slot,
            "product_mode": "wearable",
            "gender": gender,
            "age_group": age_group,
            "has_back_pose": has_back,
            "head_direction": "无头入镜" if scale in ("MACRO_DETAIL", "LOW_ANGLE_SHOE", "HAND_DETAIL") else ("背对镜头" if has_back else "斜前方"),
            "camera_angle": "平视",
            "hand_gesture": "自然微屈",
            "prop_generic_desc": "登山杖" if zone == "handwear" else "无",
            "expression_cue": "自然平视微微笑意",
            "micro_action_cue": "重心微倾自然松弛",
            "action_prompt_cn": title + (" 背影视角" if has_back else ""),
            "file_path": str(png),
            "file_url": f"/api/jd/graphic/visual-assets/files/pose_single/{png.name}",
        })

    (pack / "pose_singles").mkdir(parents=True, exist_ok=True)
    (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(poses, ensure_ascii=False, indent=2), encoding="utf-8")

    envs = []
    for i, (eid, title, pmode, zones) in enumerate([
        ("env:ENV-STREET-001", "城市水泥灰墙干净街角", "wearable", ["headwear", "handwear", "upper_body", "lower_body", "footwear"]),
        ("env:ENV-TRAIL-002", "山野碎石步道与松林", "wearable", ["headwear", "handwear", "upper_body", "lower_body", "footwear"]),
        ("env:ENV-CAMP-003", "傍晚纯木露营桌干净空镜", "object", ["object"]),
    ], 1):
        epng = pack / "env_sheets" / f"ENV-CLEAN-{i:03d}.png"
        _make_dummy_png(epng)
        envs.append({
            "asset_uid": eid,
            "title": title,
            "slot": "ENV_CLEAN",
            "scene_type": "outdoor",
            "suitable_zones": zones,
            "product_mode": pmode,
            "palettes": [{"view": 1, "bg_upper": "#C8C6C0", "bg_lower": "#8E9092"}],
            "env_prompt_cn": title + "，零人物零文字零杂物",
            "file_path": str(epng),
            "file_url": f"/api/jd/graphic/visual-assets/files/env_sheet/{epng.name}",
        })
    (pack / "env_sheets").mkdir(parents=True, exist_ok=True)
    (pack / "env_sheets" / "env_index.json").write_text(json.dumps(envs, ensure_ascii=False, indent=2), encoding="utf-8")

    personas = [
        ("PERSONA-F-22", "22岁清新校园通勤女", "female", "22岁", "young_adult"),
        ("PERSONA-M-23", "23岁清爽阳光男", "male", "23岁", "young_adult"),
        ("PERSONA-M-50-DAD", "50岁稳重爸爸", "male", "50岁", "middle_aged"),
        ("PERSONA-F-48-MOM", "48岁知性妈妈", "female", "48岁", "middle_aged"),
        ("PERSONA-B-14-YOUTH", "14岁活力男大童", "male", "14岁", "youth"),
        ("PERSONA-G-14-YOUTH", "14岁阳光女大童", "female", "14岁", "youth"),
    ]
    pcards = []
    for pid, title, gender, age, ag in personas:
        ppng = pack / "cards" / "personas" / f"{pid}.png"
        _make_dummy_png(ppng)
        pcards.append({
            "id": pid,
            "title": title,
            "gender": gender,
            "age": age,
            "age_group": ag,
            "face_bone": f"{title}东亚真实骨相与原生肤质",
            "hair": "自然黑短发" if gender == "male" else "自然锁骨发",
            "expression": "松弛自然微微笑意",
            "expression_management": f"{title}专属表情管理：下颌放松自然平视",
            "micro_action_rules": f"{title}专属微动作：五指自然微屈发力真实",
            "accessories": "无",
            "image_path": f"cards/personas/{pid}.png",
            "file_url": f"/api/jd/graphic/visual-assets/files/persona_card/{pid}.png",
        })
    (pack / "cards").mkdir(parents=True, exist_ok=True)
    (pack / "cards" / "persona_cards.json").write_text(json.dumps(pcards, ensure_ascii=False, indent=2), encoding="utf-8")

    cam_png = pack / "cards" / "cameras" / "CAM-01.png"
    _make_dummy_png(cam_png)
    (pack / "cards" / "camera_lighting_cards.json").write_text(json.dumps([
        {
            "id": "CAM-IOS-OVERCAST",
            "title": "阴天漫射原生广角直拍",
            "device": "iPhone 24mm f/1.78 原生广角直拍",
            "dof": "真实深景深",
            "light": "5800K 柔和漫射天光",
            "color_rule": "还原商品固有色",
            "prompt_only": True,
            "image_path": "cards/cameras/CAM-01.png",
            "file_url": "/api/jd/graphic/visual-assets/files/camera_card/CAM-01.png",
        }
    ], ensure_ascii=False, indent=2), encoding="utf-8")

    cpng = pack / "color_harmony" / "COLOR-DARK-TONE.png"
    _make_dummy_png(cpng)
    (pack / "color_harmony" / "color_harmony_matrix.json").write_text(json.dumps({
        "COLOR-DARK-TONE": {
            "id": "COLOR-DARK-TONE",
            "title": "深暗色主品协调色卡",
            "bucket": "dark_tone",
            "label": "深暗色主品",
            "inner_layer_hex": "#F5F5F3",
            "inner_layer_desc": "纯白打底",
            "secondary_garment_hex": "#E3DDD3",
            "secondary_garment_desc": "燕麦长裤",
            "footwear_hex": "#D8D6D1",
            "footwear_desc": "灰白休闲鞋",
            "background_hex": "#D4D3CE",
            "background_desc": "浅灰水刷石墙面",
            "image_path": "color_harmony/COLOR-DARK-TONE.png",
            "zone_overrides": {
                "headwear": {
                    "outerwear_hex": "#DEDAD2",
                    "outerwear_desc": "浅燕麦哑光无标外套衬托深色帽饰",
                    "inner_layer_hex": "#F7F6F2",
                    "inner_layer_desc": "纯白高支圆领打底",
                    "secondary_garment_hex": "#8D9196",
                    "secondary_garment_desc": "中灰直筒长裤",
                    "footwear_hex": "#D8D6D1",
                    "footwear_desc": "灰白休闲鞋",
                    "background_hex": "#D6D5D0",
                    "background_desc": "浅灰干净墙面",
                }
            },
        }
    }, ensure_ascii=False, indent=2), encoding="utf-8")
    return pack


class TestPromptOrchestratorV3(unittest.TestCase):
    def test_infer_sku_body_zone_all_6_zones(self) -> None:
        cases = [
            ("冬季防风针织冷帽男女护耳毛线帽", "户外配饰", {}, "headwear"),
            ("户外渔夫帽遮阳防晒帽女", "", {}, "headwear"),
            ("东北加绒雷锋帽防寒面罩", "户外配饰", {}, "headwear"),
            ("男士冬季骑行触屏防风手套", "户外配饰", {}, "handwear"),
            ("户外防晒冰袖男女骑行护腕袖套", "", {}, "handwear"),
            ("男士三合一防风防水连帽冲锋衣", "冲锋衣裤", {}, "upper_body"),
            ("加绒连帽卫衣女宽松套头衫", "卫衣/套头衫", {}, "upper_body"),
            ("可脱卸帽户外轻薄羽绒服", "运动羽绒服", {}, "upper_body"),
            ("户外防风加绒冲锋裤男长裤", "冲锋衣裤", {}, "lower_body"),
            ("秋季纯棉直筒卫裤运动长裤", "运动长裤", {}, "lower_body"),
            ("男子缓震透气跑步鞋男鞋", "跑步鞋", {}, "footwear"),
            ("户外防滑徒步鞋休闲板鞋女", "板鞋/休闲鞋", {}, "footwear"),
            ("户外强光感应头灯夜钓露营灯", "户外照明", {}, "object"),
            ("远射变焦手电筒户外照明灯", "", {}, "object"),
        ]
        for name, cat, props, expected in cases:
            with self.subTest(name=name):
                self.assertEqual(po.infer_sku_body_zone(name, cat, props), expected)

    def test_infer_sku_target_persona(self) -> None:
        dad = po.infer_sku_target_persona("中老年爸爸装加绒防风冲锋衣", {})
        self.assertEqual(dad["target_age_group"], "middle_aged")
        self.assertEqual(dad["target_gender"], "男")

        mom = po.infer_sku_target_persona("妈妈装秋冬季保暖棉服女", {})
        self.assertEqual(mom["target_age_group"], "middle_aged")
        self.assertEqual(mom["target_gender"], "女")

        elder = po.infer_sku_target_persona("老人加绒护耳雷锋帽长辈保暖", {})
        self.assertEqual(elder["target_age_group"], "middle_aged")

        boy = po.infer_sku_target_persona("男大童户外防风冲锋衣青少年", {})
        self.assertEqual(boy["target_age_group"], "youth")
        self.assertEqual(boy["target_gender"], "男")

        girl = po.infer_sku_target_persona("女大童运动跑步鞋儿童网面鞋", {})
        self.assertEqual(girl["target_age_group"], "youth")
        self.assertEqual(girl["target_gender"], "女")

        male_shoe = po.infer_sku_target_persona("男士缓震越野跑步鞋男鞋", {})
        self.assertEqual(male_shoe["target_age_group"], "young_adult")
        self.assertEqual(male_shoe["target_gender"], "男")

        unisex_hat = po.infer_sku_target_persona("男女同款保暖针织冷帽", {})
        self.assertEqual(unisex_hat["target_age_group"], "young_adult")
        self.assertEqual(unisex_hat["target_gender"], "通用")

    def test_orchestrate_all_6_zones_and_persona_locks(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            pack = _build_v3_pack(root)
            mv = root / "mv.png"
            _make_dummy_png(mv)

            # 1. 帽子（headwear）：默认 mode=single，绝不抽到鞋特写，Shot1 头肩特写，Shot4 无头微距
            hat_res = po.orchestrate_payload({
                "sku_id": "SKU-HAT-01",
                "sku_name": "冬季加绒保暖针织冷帽男士黑色",
                "cat_l3": "户外配饰",
                "multiview_path": str(mv),
                "multiview_meta": {"verified_views": ["front", "side"], "has_back": False, "has_side": True, "clean_anchor": True},
                "assets_index_path": str(pack),
                "slot_index": 1,
            })
            self.assertEqual(hat_res["version"], "3.8.0")
            self.assertEqual(hat_res["mode"], "single")
            self.assertEqual(hat_res["body_zone"], "headwear")
            self.assertEqual(hat_res["grid_prompt"], "")
            self.assertEqual(
                sorted(hat_res["single_prompts"].keys()),
                ["shot_1", "shot_2", "shot_3", "shot_4"],
            )
            self.assertEqual(len(hat_res["shots_plan"]), 4)
            self.assertEqual(hat_res["shots_plan"][0]["shot_scale"], "HEAD_CLOSEUP")
            self.assertTrue(hat_res["shots_plan"][0]["include_persona_ref"])
            self.assertFalse(hat_res["shots_plan"][3]["include_persona_ref"])
            self.assertEqual(hat_res["shots_plan"][0]["ref_roles"], ["multiview", "persona", "pose", "env"])
            self.assertEqual(hat_res["shots_plan"][3]["ref_roles"], ["multiview", "pose", "env"])
            self.assertIn("<Picture 4>", hat_res["shots_plan"][0]["prompt"])
            self.assertNotIn("<Picture 4>", hat_res["shots_plan"][3]["prompt"])
            self.assertIn("严禁复制 <Picture 2> 设定板上的基础素色T恤", hat_res["shots_plan"][0]["prompt"])
            self.assertIn("has_back=false", hat_res["shots_plan"][0]["prompt"])
            # 帽子绝不能抽到鞋或女模
            self.assertEqual(hat_res["persona"]["gender"], "男")
            for puid in hat_res["selected_assets"]["pose_uids"]:
                self.assertNotIn("SHOE", puid)
                self.assertIn("HEAD", puid)
            # 自适应色卡命中 COLOR-DARK-TONE 的 headwear override
            self.assertEqual(hat_res["color_harmony_rule"]["outerwear_hex"], "#DEDAD2")
            self.assertTrue(hat_res["color_harmony_rule"].get("file_path", "").endswith("COLOR-DARK-TONE.png"))

            # 2. 手套（handwear）：严禁插兜、严禁拍鞋，4 镜头 pose_uid 绝对去重不撞图
            glove_res = po.orchestrate_payload({
                "sku_id": "SKU-GLOVE-01",
                "sku_name": "女士户外防风触屏骑行手套",
                "cat_l3": "户外配饰",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(glove_res["body_zone"], "handwear")
            self.assertTrue(glove_res["shots_plan"][0]["include_persona_ref"])
            self.assertFalse(glove_res["shots_plan"][1]["include_persona_ref"])
            self.assertFalse(glove_res["shots_plan"][2]["include_persona_ref"])
            self.assertFalse(glove_res["shots_plan"][3]["include_persona_ref"])
            self.assertIn("严禁双手插兜", glove_res["shots_plan"][0]["prompt"])
            glove_uids = glove_res["selected_assets"]["pose_uids"]
            self.assertEqual(len(glove_uids), 4)
            self.assertEqual(len(set(glove_uids)), 4)  # 严格 4 镜头去重，绝不撞图
            for puid in glove_uids:
                self.assertIn("HAND", puid)

            # 2b. 女款冷帽（headwear + female）：Shot 1 优先清风回眸无遮挡，4 镜头 pose_uid 严格去重，Shot 2/4 景别清晰拉差
            hat_f_res = po.orchestrate_payload({
                "sku_id": "SKU-HAT-F-01",
                "sku_name": "女士冬季保暖针织冷帽",
                "cat_l3": "户外配饰",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(len(set(hat_f_res["selected_assets"]["pose_uids"])), 4)
            self.assertIn("清风回眸", hat_f_res["shots_plan"][0]["prompt"])
            self.assertIn("胸腰半身中景构图", hat_f_res["shots_plan"][1]["prompt"])
            self.assertIn("占画面60%以上", hat_f_res["shots_plan"][3]["prompt"])

            # 3. 中老年爸爸装上衣（upper_body + middle_aged）：命中 50岁稳重爸爸 + 剔除背面线稿
            dad_res = po.orchestrate_payload({
                "sku_id": "SKU-DAD-01",
                "sku_name": "中老年爸爸装加绒防风冲锋衣外套",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "multiview_meta": {"verified_views": ["front", "side"], "has_back": False, "has_side": True},
                "assets_index_path": str(pack),
            })
            self.assertEqual(dad_res["body_zone"], "upper_body")
            self.assertEqual(dad_res["target_age_group"], "middle_aged")
            self.assertEqual(dad_res["persona"]["id"], "PERSONA-M-50-DAD")
            self.assertIn("50岁稳重爸爸", dad_res["shots_plan"][0]["prompt"])
            self.assertIn("PERSONA-M-50-DAD.png", dad_res["persona_image_path"])
            for sp in dad_res["shots_plan"]:
                self.assertNotIn("015", sp["pose_uid"])  # 背面线稿绝不被选中

            # 4. 大童女运动跑鞋（footwear + youth + female）：命中 14岁女大童，绝不配男模线稿
            girl_shoe_res = po.orchestrate_payload({
                "sku_id": "SKU-GIRL-SHOE-01",
                "sku_name": "女大童青少年透气跑步鞋",
                "cat_l3": "跑步鞋",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(girl_shoe_res["body_zone"], "footwear")
            self.assertEqual(girl_shoe_res["target_age_group"], "youth")
            self.assertEqual(girl_shoe_res["persona"]["id"], "PERSONA-G-14-YOUTH")
            self.assertEqual(girl_shoe_res["shots_plan"][0]["shot_scale"], "LOW_ANGLE_SHOE")
            self.assertFalse(girl_shoe_res["shots_plan"][0]["include_persona_ref"])
            self.assertTrue(girl_shoe_res["shots_plan"][1]["include_persona_ref"])
            for sp in girl_shoe_res["shots_plan"]:
                if sp["pose_uid"]:
                    self.assertNotIn("-M-", sp["pose_uid"])

            # 5. 男鞋（footwear + male）：男鞋绝不配女模及女鞋线稿！
            male_shoe_res = po.orchestrate_payload({
                "sku_id": "SKU-MALE-SHOE-01",
                "sku_name": "男士越野缓震跑步鞋男鞋",
                "cat_l3": "跑步鞋",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(male_shoe_res["body_zone"], "footwear")
            self.assertEqual(male_shoe_res["target_gender"], "男")
            self.assertEqual(male_shoe_res["persona"]["gender"], "男")
            for sp in male_shoe_res["shots_plan"]:
                self.assertNotIn("-F-", sp["pose_uid"])

            # 6. 运动长裤（lower_body）
            pants_res = po.orchestrate_payload({
                "sku_id": "SKU-PANTS-01",
                "sku_name": "男士加绒防风运动长裤卫裤",
                "cat_l3": "运动长裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(pants_res["body_zone"], "lower_body")
            self.assertEqual(pants_res["shots_plan"][0]["shot_scale"], "FULL_BODY")
            self.assertFalse(pants_res["shots_plan"][3]["include_persona_ref"])
            for puid in pants_res["selected_assets"]["pose_uids"]:
                self.assertIn("LOWER", puid)

            # 7. 户外照明头灯（object）：零人体线稿、零人设实图，只引用 Picture 1 + Picture 2
            lamp_res = po.orchestrate_payload({
                "sku_id": "SKU-LAMP-01",
                "sku_name": "户外强光感应头灯露营灯",
                "cat_l3": "户外照明",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(lamp_res["body_zone"], "object")
            self.assertEqual(lamp_res["product_mode"], "object")
            self.assertEqual(lamp_res["pose_paths"], [])
            self.assertEqual(lamp_res["persona_image_path"], "")
            self.assertEqual(lamp_res["recommended_lora"]["role"], "stilllife")
            self.assertEqual(lamp_res["fusion_mode"], "object-single-2ref")
            self.assertIn("开箱主视角中景", lamp_res["shots_plan"][0]["prompt"])
            self.assertIn("45°~60°大侧角", lamp_res["shots_plan"][2]["prompt"])
            self.assertIn("占满画面75%以上", lamp_res["shots_plan"][3]["prompt"])
            for sp in lamp_res["shots_plan"]:
                self.assertFalse(sp["include_persona_ref"])
                self.assertEqual(sp["ref_roles"], ["multiview", "env"])
                self.assertIn("<Picture 1>", sp["prompt"])
                self.assertIn("<Picture 2>", sp["prompt"])
                self.assertNotIn("<Picture 3>", sp["prompt"])
                self.assertNotIn("<Picture 4>", sp["prompt"])

            # 8. 关闭资产库（use_visual_assets=false）：严禁提及 Picture 2/3/4
            no_asset_res = po.orchestrate_payload({
                "sku_id": "SKU-NO-ASSET",
                "sku_name": "户外连帽防风冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "use_visual_assets": False,
            })
            for sp in no_asset_res["shots_plan"]:
                self.assertEqual(sp["ref_roles"], ["multiview"])
                self.assertNotIn("Picture 2", sp["prompt"])
                self.assertNotIn("Picture 3", sp["prompt"])
                self.assertNotIn("Picture 4", sp["prompt"])

            # 9. 兼容 mode="grid"
            grid_res = po.orchestrate_payload({
                "sku_id": "SKU-GRID-01",
                "sku_name": "中老年爸爸装保暖冲锋衣",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "mode": "grid",
            })
            self.assertEqual(grid_res["mode"], "grid")
            self.assertTrue(len(grid_res["grid_prompt"]) > 100)
            self.assertEqual(grid_res["single_prompts"], {})

    def test_v22_legacy_snapshot_compat_and_cli_stdin(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            mv = root / "mv.png"
            _make_dummy_png(mv)
            p1 = root / "p1.png"
            _make_dummy_png(p1)
            snap_path = root / "index_snapshot.json"
            snap_path.write_text(json.dumps({
                "poses": [
                    {
                        "asset_uid": "pose:legacy_01",
                        "slot": "FULL_BODY",
                        "cat_l3": "冲锋衣裤",
                        "product_mode": "wearable",
                        "gender": "男",
                        "has_back_pose": False,
                        "action_prompt_cn": "全身正面站走",
                        "file_path": str(p1),
                    }
                ],
                "env_sheets": [],
                "persona_cards": [
                    {"id": "p_old_m", "gender": "男", "age": "24岁", "face_bone": "青年", "hair": "短发", "expression": "自然", "accessories": "无"}
                ],
            }, ensure_ascii=False), encoding="utf-8")

            # 旧快照暂缺爸爸卡时，仍自动补充默认 50岁爸爸人设
            payload = {
                "sku_id": "SKU-LEGACY-DAD",
                "sku_name": "中老年爸爸装防风夹克",
                "cat_l3": "夹克/风衣",
                "multiview_path": str(mv),
                "assets_index_path": str(snap_path),
            }
            proc = subprocess.run(
                [sys.executable, str(SCRIPTS_DIR / "prompt_orchestrator.py"), "orchestrate", "--json-stdin"],
                input=json.dumps(payload, ensure_ascii=False),
                text=True,
                capture_output=True,
                check=True,
            )
            out = json.loads(proc.stdout)
            self.assertEqual(out["status"], "OK")
            self.assertEqual(out["version"], "3.8.0")
            self.assertEqual(out["target_age_group"], "middle_aged")
            self.assertEqual(out["persona"]["id"], "PERSONA-M-50")
            self.assertEqual(len(out["shots_plan"]), 4)

            # 验证 plan-post CLI 默认单图模式并正常落盘 4 条 prompt_shot_*.txt
            work_dir = root / "work"
            proc_plan = subprocess.run(
                [
                    sys.executable,
                    str(SCRIPTS_DIR / "prompt_orchestrator.py"),
                    "plan-post",
                    "--multiview", str(mv),
                    "--sku-name", "男士冬季防风冷帽",
                    "--category", "户外配饰",
                    "--work-dir", str(work_dir),
                ],
                text=True,
                capture_output=True,
                check=True,
            )
            plan_summary = json.loads(proc_plan.stdout)
            self.assertEqual(plan_summary["status"], "PLANNED")
            self.assertEqual(plan_summary["mode"], "single")
            self.assertEqual(plan_summary["body_zone"], "headwear")
            for idx in range(1, 5):
                self.assertTrue((work_dir / f"prompt_shot_{idx}.txt").is_file())
            self.assertTrue((work_dir / "post_plan.json").is_file())
            self.assertTrue((work_dir / "copywriting_input.json").is_file())

    def test_v31_split_camera_lighting_scene_pack_and_strict_gender_age_lock(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            pack = root / "03_system_assets_pack"
            mv = root / "mv.png"
            _make_dummy_png(mv)

            # 1. 纯文本 camera_rules.json 与 lighting_rules.json（无配图）
            (pack / "cards").mkdir(parents=True, exist_ok=True)
            (pack / "cards" / "camera_rules.json").write_text(json.dumps([
                {
                    "id": "CAM-R-THREEQ",
                    "title": "七分身28mm稳重街拍机位",
                    "body_zones": ["upper_body"],
                    "shot_scales": ["THREE_QUARTER"],
                    "focal_length": "28mm",
                    "angle": "平视",
                    "dof": "深景深f/4",
                    "framing_rule": "膝上留白10%",
                    "prompt_only": True,
                },
                {
                    "id": "CAM-R-CHEST",
                    "title": "胸上35mm立领近景机位",
                    "body_zones": ["upper_body"],
                    "shot_scales": ["CHEST_HALF"],
                    "focal_length": "35mm",
                    "angle": "平视略侧",
                    "dof": "自然景深f/3.5",
                    "framing_rule": "胸腰以上",
                    "prompt_only": True,
                },
                {
                    "id": "CAM-R-MACRO",
                    "title": "65mm纯局部微距机位",
                    "body_zones": ["upper_body"],
                    "shot_scales": ["MACRO_DETAIL"],
                    "focal_length": "65mm",
                    "angle": "45度微距",
                    "dof": "微距f/2.8虚化背景",
                    "framing_rule": "细节占比70%",
                    "prompt_only": True,
                },
            ], ensure_ascii=False), encoding="utf-8")
            (pack / "cards" / "lighting_rules.json").write_text(json.dumps([
                {
                    "id": "LIGHT-GOLDEN-WARM",
                    "lighting_tag": "golden_warm",
                    "title": "午后四点4500K侧逆暖阳",
                    "color_temp": "4500K",
                    "light_direction": "侧逆暖阳轮廓光",
                    "shadow_quality": "柔和树影",
                    "color_rule": "保持商品固有色不偏黄",
                    "suitable_zones": ["upper_body"],
                    "prompt_only": True,
                },
                {
                    "id": "LIGHT-OVERCAST",
                    "lighting_tag": "overcast_soft",
                    "title": "阴天漫射光",
                    "color_temp": "5800K",
                    "light_direction": "均匀漫射",
                    "shadow_quality": "无硬影",
                    "color_rule": "原色还原",
                    "suitable_zones": ["upper_body"],
                    "prompt_only": True,
                },
            ], ensure_ascii=False), encoding="utf-8")

            # 2. Scene Pack 多视角空镜（V1..V4 同组 golden_warm）
            env_rows = []
            for v_idx in (1, 2, 3, 4):
                ep = pack / "env_sheets" / f"ENV-TRAIL-001_V{v_idx}.png"
                _make_dummy_png(ep)
                env_rows.append({
                    "asset_uid": f"env:ENV-TRAIL-001_V{v_idx}",
                    "title": f"山野步道视角{v_idx}",
                    "slot": "ENV_CLEAN",
                    "scene_group_id": "ENV-TRAIL-001",
                    "view_index": v_idx,
                    "lighting_tag": "golden_warm",
                    "suitable_zones": ["upper_body"],
                    "product_mode": "wearable",
                    "env_prompt_cn": f"山野步道V{v_idx}干净空镜",
                    "file_path": str(ep),
                    "file_url": f"/api/jd/graphic/visual-assets/files/env_sheet/ENV-TRAIL-001_V{v_idx}.png",
                })
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            # 3. 线稿池包含：中老年稳重男线稿 + 青年比耶男线稿 + 女性化动作线稿（必须严格剔除比耶与女性化动作）
            pose_rows = []
            for uid, scale, slot, gender, ag, title in [
                ("pose:POSE-UPPER-THREEQ-M-SENIOR-001", "THREE_QUARTER", "FULL_BODY", "male", "middle_aged", "爸爸稳重七分身站走"),
                ("pose:POSE-UPPER-THREEQ-M-YOUNG-002", "THREE_QUARTER", "FULL_BODY", "male", "young_adult", "青年街头比耶跳跃站姿"),
                ("pose:POSE-UPPER-CHEST-M-SENIOR-003", "CHEST_HALF", "HALF_BODY", "male", "middle_aged", "爸爸胸上轻拉防风立领"),
                ("pose:POSE-UPPER-SEATED-F-YOUNG-004", "SEATED_FULL", "DYNAMIC_SEATED", "female", "young_adult", "女款偏娘长椅坐姿"),
                ("pose:POSE-UPPER-SEATED-M-SENIOR-005", "SEATED_FULL", "DYNAMIC_SEATED", "male", "middle_aged", "爸爸石阶稳重从容坐姿"),
                ("pose:POSE-UPPER-MACRO-M-SENIOR-006", "MACRO_DETAIL", "DETAIL_POV", "male", "middle_aged", "爸爸袖口门襟拉链微距"),
            ]:
                pp = pack / "pose_singles" / slot / f"{uid.split(':')[-1]}.png"
                _make_dummy_png(pp)
                pose_rows.append({
                    "asset_uid": uid,
                    "title": title,
                    "body_zone": "upper_body",
                    "shot_scale": scale,
                    "slot": slot,
                    "product_mode": "wearable",
                    "gender": gender,
                    "age_group": ag,
                    "has_back_pose": False,
                    "head_direction": "无头入镜" if scale == "MACRO_DETAIL" else "正前方",
                    "action_prompt_cn": title,
                    "file_path": str(pp),
                    "file_url": f"/api/jd/graphic/visual-assets/files/pose_single/{pp.name}",
                })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows, ensure_ascii=False), encoding="utf-8")

            res = po.orchestrate_payload({
                "sku_id": "SKU-V31-DAD",
                "sku_name": "中老年爸爸装防风冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(root),  # 自动识别 03_system_assets_pack/
            })
            self.assertEqual(res["version"], "3.8.0")
            self.assertEqual(res["lighting_rule"]["id"], "LIGHT-GOLDEN-WARM")
            self.assertEqual(res["camera_rule"]["id"], "CAM-R-THREEQ")
            # Scene Pack V1..V4 分配到 shots_plan[0..3]
            self.assertEqual([sp["view_index"] for sp in res["shots_plan"]], [1, 2, 3, 4])
            self.assertEqual([sp["env_uid"] for sp in res["shots_plan"]], [
                "env:ENV-TRAIL-001_V1",
                "env:ENV-TRAIL-001_V2",
                "env:ENV-TRAIL-001_V3",
                "env:ENV-TRAIL-001_V4",
            ])
            self.assertEqual(len(res["selected_assets"]["env_group_views"]), 4)
            self.assertEqual(res["shots_plan"][0]["camera_rule"]["id"], "CAM-R-THREEQ")
            self.assertEqual(res["shots_plan"][1]["camera_rule"]["id"], "CAM-R-CHEST")
            self.assertEqual(res["shots_plan"][3]["camera_rule"]["id"], "CAM-R-MACRO")
            # 严锁中老年男性线稿（拒绝比耶与女款）
            for sp in res["shots_plan"]:
                self.assertIn("M-SENIOR", sp["pose_uid"])
                self.assertNotIn("比耶", sp["prompt"].split("严禁比耶")[0])
            self.assertIn("严禁比耶", res["shots_plan"][0]["prompt"])
            self.assertIn("4500K", res["shots_plan"][0]["prompt"])

    def test_object_3ref_env_modes_and_persona_multiview_passthrough(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            pack = root / "03_system_assets_pack"
            mv = root / "mv_lamp.png"
            _make_dummy_png(mv)

            # 1. 准备带九视图提示词 TXT 的人设卡
            (pack / "cards" / "personas").mkdir(parents=True, exist_ok=True)
            p_png = pack / "cards" / "personas" / "PERSONA-M-27-OUTDOOR.png"
            _make_dummy_png(p_png)
            mv_txt = pack / "cards" / "personas" / "PERSONA-M-27-OUTDOOR-MULTIVIEW-PROMPT.txt"
            mv_txt.write_text("2448x3264 3:4 九视图写实模特档案板：上区全身0/90/180，下区头肩6角度", encoding="utf-8")
            (pack / "cards" / "persona_cards.json").write_text(json.dumps([
                {
                    "id": "PERSONA-M-27-OUTDOOR",
                    "title": "27岁硬朗山系男",
                    "gender": "male",
                    "age": "27岁",
                    "age_group": "young_adult",
                    "face_bone": "东亚硬朗男骨相",
                    "hair": "短碎寸头",
                    "expression": "沉稳自然",
                    "expression_management": "下颌放松自然看向斜前方",
                    "micro_action_rules": "肩背舒展手部发力真实",
                    "distilled_appearance_cn": "山野自然健康肤色、浓眉短寸",
                    "multiview_prompt_file": "cards/personas/PERSONA-M-27-OUTDOOR-MULTIVIEW-PROMPT.txt",
                    "image_path": "cards/personas/PERSONA-M-27-OUTDOOR.png",
                    "file_url": "/api/jd/graphic/visual-assets/files/persona_card/PERSONA-M-27-OUTDOOR.png",
                }
            ], ensure_ascii=False), encoding="utf-8")

            # 2. 准备 POSE-OBJ-* 四正交静物构图稿 (body_zone="object", gender="none")
            obj_poses = []
            for scale, title in [
                ("OBJ_HERO", "静物桌面35度主视觉占位稿"),
                ("OBJ_HAND", "静物单手握持尺度占位稿"),
                ("OBJ_SIDE45", "静物45度侧角挂载占位稿"),
                ("OBJ_MACRO", "静物75占比超近微距占位稿"),
            ]:
                pp = pack / "pose_singles" / "OBJECT" / f"POSE-OBJ-{scale}.png"
                _make_dummy_png(pp)
                obj_poses.append({
                    "asset_uid": f"pose:POSE-OBJ-{scale}-001",
                    "title": title,
                    "body_zone": "object",
                    "shot_scale": scale,
                    "slot": "DETAIL_POV",
                    "product_mode": "object",
                    "gender": "none",
                    "age_group": "all",
                    "action_prompt_cn": title,
                    "file_path": str(pp),
                    "file_url": f"/api/jd/graphic/visual-assets/files/pose_single/{pp.name}",
                })
            # 同时放1条人体线稿验证 env_mode 切换及九视图透传
            hp = pack / "pose_singles" / "FULL_BODY" / "POSE-UPPER-M.png"
            _make_dummy_png(hp)
            obj_poses.append({
                "asset_uid": "pose:POSE-UPPER-THREEQ-M-001",
                "title": "男款七分身站走",
                "body_zone": "upper_body",
                "shot_scale": "THREE_QUARTER",
                "slot": "FULL_BODY",
                "product_mode": "wearable",
                "gender": "male",
                "age_group": "young_adult",
                "action_prompt_cn": "男款七分身站走",
                "file_path": str(hp),
                "file_url": "/api/jd/graphic/visual-assets/files/pose_single/POSE-UPPER-M.png",
            })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(obj_poses, ensure_ascii=False), encoding="utf-8")

            # 3. 准备双规格空镜：single 与 multi_angle (object & wearable)
            env_rows = []
            for pmode, zlist in [("object", ["object"]), ("wearable", ["upper_body"])]:
                sp_png = pack / "env_sheets" / f"ENV-SINGLE-{pmode}.png"
                _make_dummy_png(sp_png)
                env_rows.append({
                    "asset_uid": f"env:ENV-SINGLE-{pmode}-001",
                    "title": f"{pmode}单张固定空镜",
                    "slot": "ENV_CLEAN",
                    "env_variant": "single",
                    "scene_group_id": f"ENV-SINGLE-{pmode}-001",
                    "view_index": 1,
                    "lighting_tag": "camp_bluehour" if pmode == "object" else "overcast_soft",
                    "suitable_zones": zlist,
                    "product_mode": pmode,
                    "env_prompt_cn": "单张固定实景空镜",
                    "file_path": str(sp_png),
                    "file_url": f"/api/jd/graphic/visual-assets/files/env_sheet/{sp_png.name}",
                })
                for v_idx in (1, 2, 3, 4):
                    mp_png = pack / "env_sheets" / f"ENV-PACK-{pmode}_V{v_idx}.png"
                    _make_dummy_png(mp_png)
                    env_rows.append({
                        "asset_uid": f"env:ENV-PACK-{pmode}-001_V{v_idx}",
                        "title": f"{pmode}多视角空镜V{v_idx}",
                        "slot": "ENV_CLEAN",
                        "env_variant": "multi_angle",
                        "scene_group_id": f"ENV-PACK-{pmode}-001",
                        "view_index": v_idx,
                        "lighting_tag": "camp_bluehour" if pmode == "object" else "overcast_soft",
                        "suitable_zones": zlist,
                        "product_mode": pmode,
                        "env_prompt_cn": f"多视角实景空镜V{v_idx}",
                        "file_path": str(mp_png),
                        "file_url": f"/api/jd/graphic/visual-assets/files/env_sheet/{mp_png.name}",
                    })
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            # A. 静物三图融合 (object-single-3ref) + 默认 multi_angle
            obj_res = po.orchestrate_payload({
                "sku_id": "SKU-OBJ-3REF",
                "sku_name": "户外强光感应头灯",
                "cat_l3": "户外照明",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(obj_res["fusion_mode"], "object-single-3ref")
            self.assertEqual(obj_res["env_mode"], "multi_angle")
            self.assertEqual(obj_res["env_variant"], "multi_angle")
            self.assertEqual([sp["shot_scale"] for sp in obj_res["shots_plan"]], ["OBJ_HERO", "OBJ_HAND", "OBJ_SIDE45", "OBJ_MACRO"])
            self.assertEqual([sp["view_index"] for sp in obj_res["shots_plan"]], [1, 2, 3, 4])
            for sp in obj_res["shots_plan"]:
                self.assertFalse(sp["include_persona_ref"])
                self.assertEqual(sp["ref_roles"], ["multiview", "pose", "env"])
                self.assertEqual(sp["env_variant"], "multi_angle")
                self.assertIn("严禁抄袭 <Picture 2> 中通用方盒/圆柱占位体块的外轮廓形状", sp["prompt"])
                self.assertIn("<Picture 3>", sp["prompt"])

            # B. 穿戴人设九视图透传 + env_mode="single" 固定单张空镜
            work_dir = root / "cli_single_env"
            proc = subprocess.run(
                [
                    sys.executable,
                    str(SCRIPTS_DIR / "prompt_orchestrator.py"),
                    "plan-post",
                    "--multiview", str(mv),
                    "--sku-name", "男士户外硬壳冲锋衣",
                    "--category", "冲锋衣裤",
                    "--assets-index", str(pack),
                    "--env-mode", "single",
                    "--work-dir", str(work_dir),
                ],
                text=True,
                capture_output=True,
                check=True,
            )
            cli_out = json.loads(proc.stdout)
            self.assertEqual(cli_out["status"], "PLANNED")
            plan_json = json.loads((work_dir / "post_plan.json").read_text(encoding="utf-8"))
            self.assertEqual(plan_json["env_mode"], "single")
            self.assertEqual(plan_json["env_variant"], "single")
            self.assertEqual(len({sp["env_uid"] for sp in plan_json["shots_plan"]}), 1)
            self.assertEqual(plan_json["shots_plan"][0]["env_uid"], "env:ENV-SINGLE-wearable-001")
            pcard = plan_json["selected_assets"]["persona_card"]
            self.assertIn("2448x3264 3:4 九视图写实模特档案板", pcard["multiview_prompt_cn"])
            self.assertTrue(pcard["multiview_prompt_file"].endswith("PERSONA-M-27-OUTDOOR-MULTIVIEW-PROMPT.txt"))
            self.assertEqual(pcard["distilled_appearance_cn"], "山野自然健康肤色、浓眉短寸")
            self.assertEqual(pcard["expression_management"], "下颌放松自然看向斜前方")
            self.assertEqual(pcard["micro_action_rules"], "肩背舒展手部发力真实")

    def test_v32_skipped_crewneck_no_seat_and_gaze_matrix(self) -> None:
        """v3.2 核心门禁：专项器物 SKIPPED、圆领套头无拉链适配、无椅空镜禁选坐姿、3镜头眼神分化与纯空镜去冲突。"""
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            mv = root / "mv.png"
            _make_dummy_png(mv)
            pack = root / "03_system_assets_pack"
            (pack / "cards" / "personas").mkdir(parents=True, exist_ok=True)
            (pack / "pose_singles" / "FULL_BODY").mkdir(parents=True, exist_ok=True)
            (pack / "env_sheets").mkdir(parents=True, exist_ok=True)

            p_img = pack / "cards" / "personas" / "PERSONA-M-28.png"
            _make_dummy_png(p_img)
            (pack / "cards" / "persona_cards.json").write_text(json.dumps([
                {
                    "id": "PERSONA-M-28",
                    "title": "28岁日常清爽男",
                    "gender": "male",
                    "age": "28岁",
                    "age_group": "young_adult",
                    "face_bone": "东亚自然骨相",
                    "hair": "自然黑短发",
                    "expression": "松弛自然",
                    "image_path": "cards/personas/PERSONA-M-28.png",
                }
            ], ensure_ascii=False), encoding="utf-8")

            pose_rows = []
            for uid, sc, sl, title, act in [
                ("pose:POSE-UPPER-3Q-001", "THREE_QUARTER", "FULL_BODY", "七分身站姿正面微偏", "户外自然站立，单手插兜"),
                ("pose:POSE-UPPER-ZIP-002", "CHEST_HALF", "CHEST_COLLAR", "胸上近景拉防风立领", "单手捏门襟拉链拉高防风立领"),
                ("pose:POSE-UPPER-CUFF-003", "CHEST_HALF", "CHEST_COLLAR", "胸上近景轻挽袖口", "单手轻挽罗纹袖口展示肩袖"),
                ("pose:POSE-UPPER-BENCH-004", "SEATED_FULL", "DYNAMIC_SEATED", "公园木长椅坐姿", "坐在公园木长椅上展现下摆"),
                ("pose:POSE-UPPER-WALK-005", "FULL_BODY", "FULL_BODY", "自然迈步抓拍", "迎面轻缓迈步抓拍"),
                ("pose:POSE-UPPER-MACRO-006", "DETAIL_MACRO", "DETAIL_POV", "织物局部微距", "袖口与面料走线局部微距"),
            ]:
                pp = pack / "pose_singles" / "FULL_BODY" / f"{uid.split(':')[-1]}.png"
                _make_dummy_png(pp)
                pose_rows.append({
                    "asset_uid": uid,
                    "title": title,
                    "body_zone": "upper_body",
                    "shot_scale": sc,
                    "slot": sl,
                    "product_mode": "wearable",
                    "gender": "male",
                    "age_group": "young_adult",
                    "action_prompt_cn": act,
                    "file_path": str(pp),
                })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows, ensure_ascii=False), encoding="utf-8")

            # 准备室内飘窗水泥地无椅空镜 + 户外石阶空镜(无木椅) + 户外山野空镜(无玉石暗光)
            e_win = pack / "env_sheets" / "ENV-INDOOR-WIN.png"
            e_steps = pack / "env_sheets" / "ENV-STEPS.png"
            e_obj = pack / "env_sheets" / "ENV-CAMP-DAY.png"
            for ep in (e_win, e_steps, e_obj):
                _make_dummy_png(ep)
            env_rows = [
                {
                    "asset_uid": "env:ENV-INDOOR-WIN-001",
                    "title": "暖木室内大窗水泥地无椅空镜",
                    "slot": "ENV_CLEAN",
                    "env_variant": "single",
                    "scene_group_id": "ENV-INDOOR-WIN-001",
                    "view_index": 1,
                    "lighting_tag": "overcast_soft",
                    "suitable_zones": ["upper_body"],
                    "product_mode": "wearable",
                    "is_indoor": True,
                    "has_seating": False,
                    "scene_tags": ["indoor_window", "city_street"],
                    "env_prompt_cn": "素雅暖木窗边与浅灰水泥地面，窗帘自然透光，画面中无任何长椅或凳子",
                    "file_path": str(e_win),
                },
                {
                    "asset_uid": "env:ENV-STEPS-001",
                    "title": "街头花岗岩石阶空镜",
                    "slot": "ENV_CLEAN",
                    "env_variant": "single",
                    "scene_group_id": "ENV-STEPS-001",
                    "view_index": 1,
                    "lighting_tag": "urban_shade",
                    "suitable_zones": ["upper_body"],
                    "product_mode": "wearable",
                    "scene_tags": ["mountain_trail", "city_street"],
                    "env_prompt_cn": "街角开阔花岗岩石阶与砖墙阴凉面",
                    "file_path": str(e_steps),
                },
                {
                    "asset_uid": "env:ENV-CAMP-DAY-001",
                    "title": "日间草地露营木桌空镜",
                    "slot": "ENV_CLEAN",
                    "env_variant": "single",
                    "scene_group_id": "ENV-CAMP-DAY-001",
                    "view_index": 1,
                    "lighting_tag": "overcast_soft",
                    "suitable_zones": ["object"],
                    "product_mode": "object",
                    "scene_tags": ["camp_table"],
                    "env_prompt_cn": "日间户外草地蛋卷木桌",
                    "file_path": str(e_obj),
                },
            ]
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            # 1. 365nm 紫光鉴玉手电 -> SKIPPED
            uv_res = po.orchestrate_payload({
                "sku_id": "SKU-UV-365",
                "sku_name": "365nm 紫光鉴玉手电筒翡翠玉石文玩专用",
                "cat_l3": "户外照明",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(uv_res["status"], "SKIPPED")
            self.assertTrue(uv_res["skipped"])
            self.assertIn("365nm", uv_res["skip_reason"])
            self.assertEqual(uv_res["shots_plan"], [])
            self.assertEqual(uv_res["single_prompts"], {})

            # 2. 圆领套头卫衣 -> 命中室内大窗空镜(semantic score)，无拉链立领，禁选长椅坐姿，3镜头眼神分化
            sw_res = po.orchestrate_payload({
                "sku_id": "SKU-CREW-001",
                "sku_name": "回力新年红色圆领纯棉套头卫衣男款",
                "cat_l3": "卫衣/套头衫",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "env_mode": "single",
            })
            self.assertEqual(sw_res["status"], "OK")
            self.assertEqual(sw_res["version"], "3.8.0")
            self.assertFalse(sw_res["skipped"])
            self.assertEqual(sw_res["garment_profile"]["profile_type"], "pullover_crewneck")
            self.assertFalse(sw_res["garment_profile"]["has_zipper"])
            self.assertIn("五官骨相与发丝", sw_res["shots_plan"][0]["prompt"])
            self.assertIn("禁纯白棚底", sw_res["shots_plan"][0]["prompt"])
            self.assertIn("严禁复制 <Picture 2> 设定板上的基础素色T恤", sw_res["shots_plan"][0]["prompt"])
            self.assertNotIn("1×4", sw_res["shots_plan"][0]["prompt"])
            self.assertNotIn("全篇4图", sw_res["shots_plan"][0]["prompt"])
            # 选中室内大窗空镜而非街头石阶，且不出现硬编码 archetype 冲突词
            self.assertEqual(sw_res["selected_assets"]["env_uid"], "env:ENV-INDOOR-WIN-001")
            for sp in sw_res["shots_plan"]:
                self.assertNotIn("户外公园步道与石阶", sp["prompt"])
                self.assertIn("暖木窗边与浅灰水泥地面", sp["prompt"])
                # 无椅空镜严格剔除 SEATED_FULL / 长椅线稿
                self.assertNotEqual(sp["shot_scale"], "SEATED_FULL")
                self.assertNotEqual(sp["pose_uid"], "pose:POSE-UPPER-BENCH-004")

            # 套头无拉链：不含正向动作词，且声明禁止虚构拉链/立领
            self.assertNotIn("捏门襟拉链", sw_res["shots_plan"][1]["action_and_hands"])
            self.assertNotIn("拉高防风立领", sw_res["shots_plan"][1]["action_and_hands"])
            self.assertIn("严禁出现拉高防风立领", sw_res["shots_plan"][1]["prompt"])
            self.assertIn("严禁虚构拉链五金", sw_res["shots_plan"][3]["prompt"])

            # 3 镜头眼神/朝向分化互不相同
            g1 = sw_res["shots_plan"][0]["head_and_gaze"]
            g2 = sw_res["shots_plan"][1]["head_and_gaze"]
            g3 = sw_res["shots_plan"][2]["head_and_gaze"]
            self.assertIn("平视镜头", g1)
            self.assertIn("明确不看镜头", g2)
            self.assertIn("明确不看镜头", g3)
            self.assertNotEqual(g1, g2)
            self.assertNotEqual(g2, g3)
            self.assertFalse(sw_res["shots_plan"][3]["include_persona_ref"])

            # 候选列表输出
            self.assertGreaterEqual(len(sw_res["candidate_envs"]), 2)
            self.assertGreaterEqual(len(sw_res["candidate_poses"]), 3)
            self.assertIn("garment_profile", sw_res["vlm_reintegration_context"])

            # 3. 户外石阶(has_seating=True, has_bench=False) 卖冲锋衣 -> 剔除木长椅线稿并注入严禁公园木条长椅提示
            steps_pack = pack / "steps_only_envs.json"
            steps_pack  # 直接测仅有 stone steps 空镜的场景
            pack2 = root / "pack_steps"
            for sub_p in ("cards/personas", "pose_singles/FULL_BODY", "env_sheets"):
                (pack2 / sub_p).mkdir(parents=True, exist_ok=True)
            (pack2 / "cards" / "persona_cards.json").write_text(
                (pack / "cards" / "persona_cards.json").read_text(encoding="utf-8"), encoding="utf-8"
            )
            # 额外加一个无长椅的石阶坐姿线稿，验证石阶空镜优先选石阶而非公园木长椅
            st_pose = pack / "pose_singles" / "FULL_BODY" / "POSE-UPPER-STEPSEAT.png"
            _make_dummy_png(st_pose)
            pose_rows_2 = list(pose_rows) + [{
                "asset_uid": "pose:POSE-UPPER-STEPS-007",
                "title": "石阶稳重坐姿",
                "body_zone": "upper_body",
                "shot_scale": "SEATED_FULL",
                "slot": "DYNAMIC_SEATED",
                "product_mode": "wearable",
                "gender": "male",
                "age_group": "young_adult",
                "action_prompt_cn": "坐在石阶上自然展示版型",
                "file_path": str(st_pose),
            }]
            (pack2 / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows_2, ensure_ascii=False), encoding="utf-8")
            (pack2 / "env_sheets" / "env_index.json").write_text(json.dumps([env_rows[1]], ensure_ascii=False), encoding="utf-8")

            jkt_res = po.orchestrate_payload({
                "sku_id": "SKU-JKT-STEPS",
                "sku_name": "户外防风硬壳冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack2),
                "env_mode": "single",
            })
            self.assertEqual(jkt_res["status"], "OK")
            self.assertEqual(jkt_res["shots_plan"][2]["pose_uid"], "pose:POSE-UPPER-STEPS-007")
            self.assertIn("严禁凭空添画公园木条长椅", jkt_res["shots_plan"][2]["prompt"])

    def test_empty_snapshot_triggers_skipped_without_default_persona_leak(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            mv = root / "mv.png"
            _make_dummy_png(mv)
            empty_snap = root / "index_snapshot.json"
            empty_snap.write_text(
                json.dumps(
                    {
                        "updated_at": 1796262232,
                        "poses": [],
                        "env_sheets": [],
                        "color_harmony_matrix": {},
                        "persona_cards": [],
                        "camera_rules": [],
                        "lighting_rules": [],
                        "camera_lighting_cards": [],
                    },
                    ensure_ascii=False,
                ),
                encoding="utf-8",
            )

            res_blocked = po.orchestrate_payload({
                "sku_id": "100319611404",
                "sku_name": "佑游运动裤假两件瑜伽健身女秋裤",
                "cat_l3": "运动长裤",
                "multiview_path": str(mv),
                "assets_index_path": str(empty_snap),
                "use_visual_assets": True,
            })
            self.assertEqual(res_blocked["status"], "SKIPPED")
            self.assertTrue(res_blocked["skipped"])
            self.assertIn("资产库为空", res_blocked["skip_reason"])
            self.assertIsNone(res_blocked["persona"])
            self.assertEqual(res_blocked["shots_plan"], [])
            self.assertIsNone(res_blocked["selected_assets"]["persona_card"])

            res_no_asset = po.orchestrate_payload({
                "sku_id": "100319611404",
                "sku_name": "佑游运动裤假两件瑜伽健身女秋裤",
                "cat_l3": "运动长裤",
                "multiview_path": str(mv),
                "assets_index_path": str(empty_snap),
                "use_visual_assets": False,
            })
            self.assertEqual(res_no_asset["status"], "OK")
            self.assertFalse(res_no_asset["skipped"])

    def test_v33_snapshot_relpath_persona_reconcile_daylight_pack_and_pure_cn(self) -> None:
        """v3.3 增强校验：祖先目录相对路径解析、动态人设性别自愈与去墨镜、工程噪音清洗、同组昼夜一致性与纯中文直出。"""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            backend_dir = root / "backend"
            assets_dir = backend_dir / "data" / "uploads" / "jd_visual_assets"
            pose_dir = assets_dir / "pose_single"
            env_dir = assets_dir / "env_sheet"
            pose_dir.mkdir(parents=True, exist_ok=True)
            env_dir.mkdir(parents=True, exist_ok=True)

            # 创建 4 个男性动态线稿 + 混合白昼与死黑夜景的同组空镜
            pose_rows = []
            for idx, (scale, slot) in enumerate([
                ("THREE_QUARTER", "FULL_BODY"),
                ("CHEST_HALF", "HALF_BODY"),
                ("FULL_BODY", "FULL_BODY"),
                ("MACRO_DETAIL", "DETAIL_POV"),
            ], 1):
                pf = pose_dir / f"02_冲锋衣裤_000{idx}.png"
                _make_dummy_png(pf)
                pose_rows.append({
                    "asset_uid": f"pose:POSE-DYN-M-{idx:03d}",
                    "title": f"02_冲锋衣裤_000{idx} · {scale} · POSE-DYN-M-{idx:03d}",
                    "slot": slot,
                    "body_zone": "upper_body",
                    "shot_scale": scale,
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "gender": "male",
                    "age_group": "young_adult",
                    "has_back_pose": False,
                    "action_prompt_cn": f"实拍动态提炼动作（upper_body·{scale}，源自《1》），体态自然舒展",
                    "file_path": f"data/uploads/jd_visual_assets/pose_single/{pf.name}",
                })

            env_rows = []
            for v_idx, upper_hex, lower_hex in [
                (1, "#ADC4CF", "#988372"),  # 白昼晴空
                (2, "#080B0E", "#7F6350"),  # 纯黑夜景
                (3, "#BED4E7", "#B5A497"),  # 白昼晴空
                (4, "#C1C6CC", "#8D796C"),  # 白昼阴天
                (5, "#B8C9D4", "#7C7468"),  # 白昼林荫
            ]:
                ef = env_dir / f"02_冲锋衣裤_0001_{v_idx:02d}.png"
                _make_dummy_png(ef)
                env_rows.append({
                    "asset_uid": f"env:ENV-DYN-GRP-0001_V{v_idx}",
                    "title": f"02_冲锋衣裤_0001_{v_idx:02d} · 视角0{v_idx}/10 · 1",
                    "slot": "ENV_CLEAN",
                    "scene_group_id": "ENV-DYN-GRP-0001",
                    "view_index": v_idx,
                    "lighting_tag": "overcast_day",
                    "env_variant": "multi_angle",
                    "is_indoor": False,
                    "has_seating": False,
                    "scene_tags": ["outdoor", "daily_scene", "night"],
                    "suitable_zones": ["upper_body"],
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "palettes": [{"bg_upper": upper_hex, "bg_lower": lower_hex, "view": v_idx}],
                    "env_prompt_cn": f"同帖实拍全视角空镜（02_冲锋衣裤_0001_{v_idx:02d} · 视角0{v_idx}/10 · 1，lighting_tag=overcast_day）：保留实拍原图光影色温与地面墙面材质，已移除人物商品与杂物。",
                    "file_path": f"data/uploads/jd_visual_assets/env_sheet/{ef.name}",
                })

            snap_path = assets_dir / "index_snapshot.json"
            snap_path.write_text(json.dumps({
                "poses": pose_rows,
                "env_sheets": env_rows,
                "persona_cards": [
                    {
                        "id": "PERSONA-DYN-WRONG-M",
                        "title": "02_冲锋衣裤_001 · 24岁男性素人",
                        "gender": "male",
                        "age": "24岁",
                        "age_group": "young_adult",
                        "distilled_appearance_cn": "东亚素人年轻女性，黑色中长直发自然垂落，她佩戴黑色墨镜，唇间微露浅笑。",
                        "face_bone": "东亚素人年轻女性柔和鹅蛋脸",
                        "image_path": "",
                        "prompt_only": True,
                    },
                    {
                        "id": "PERSONA-DYN-TRUE-M",
                        "title": "02_冲锋衣裤_002 · 26岁男性素人",
                        "gender": "male",
                        "age": "26岁",
                        "age_group": "young_adult",
                        "distilled_appearance_cn": "东亚男性素人面孔，清瘦偏长脸型，下颌线利落，佩戴黑色墨镜，短碎黑发。",
                        "face_bone": "清瘦偏长东亚男性骨相",
                        "image_path": "",
                        "prompt_only": True,
                    },
                ],
                "camera_rules": [
                    {
                        "id": "CAM-DYN-1",
                        "title": "实拍提炼机位 #001 · upper_body/THREE_QUARTER · 35mm",
                        "body_zones": ["upper_body"],
                        "shot_scales": ["THREE_QUARTER", "FULL_BODY", "CHEST_HALF", "MACRO_DETAIL"],
                        "device": "35mm f/2.8 实拍原生光学透视（基于 133 张样本归纳）",
                        "dof": "真实原生生活景深",
                        "prompt_only": True,
                    }
                ],
                "lighting_rules": [
                    {
                        "asset_kind": "lighting_rule",
                        "id": "LIGHT-DYN-OVERCAST",
                        "lighting_tag": "overcast_day",
                        "title": "#004 · 日间阴天柔和漫射光 (5800K)",
                        "color_temp": "5800K",
                        "light_direction": "穹顶均匀漫射天光",
                        "exposure_rule": "均匀包裹商品与人像面部，深色暗部保留清晰缝线纹理",
                        "color_rule": "中性白平衡精准还原商品固有色",
                        "prompt_only": True,
                    }
                ],
            }, ensure_ascii=False), encoding="utf-8")

            # 在非 backend 目录执行，验证祖先路径自动解析 + 翠绿色彩推断 + 保留肩背余量
            other_cwd = root / "elsewhere"
            other_cwd.mkdir()
            old_cwd = os.getcwd()
            try:
                os.chdir(other_cwd)
                day_res = po.orchestrate_payload({
                    "sku_id": "SKU-KAILAS-GREEN",
                    "sku_name": "凯乐石硬壳冲锋衣男三层防风防水连帽登山服翠绿色",
                    "cat_l3": "冲锋衣裤",
                    "props": {"颜色": "翠绿", "适用性别": "男"},
                    "verified_views": "front,side",
                    "clean_anchor": True,
                    "assets_index_path": str(snap_path),
                    "slot_index": 2,
                })
            finally:
                os.chdir(old_cwd)

            self.assertEqual(day_res["version"], "3.8.0")
            self.assertEqual(day_res["fusion_mode"], "wearable-single-3ref")
            self.assertEqual(day_res["sampled_color"], {"hex": "#2E9B56", "bucket": "vivid_accent"})
            # 性别错标的“年轻女性”卡被纠偏为女，男款商品命中真正男性卡且剔除了“墨镜”
            self.assertEqual(day_res["persona"]["id"], "PERSONA-DYN-TRUE-M")
            self.assertNotIn("墨镜", day_res["persona"]["distilled_appearance_cn"])
            # 工程噪音清除 + 商业平光词自动洗净为真实光比描述 + 默认白天剔除 #080B0E 夜景 V2
            p1 = day_res["shots_plan"][0]["prompt"]
            self.assertNotIn("视角01/10", p1)
            self.assertNotIn("基于 133 张样本归纳", p1)
            self.assertNotIn("(5800K)(5800K)", p1)
            self.assertNotIn("均匀包裹商品与人像面部", p1)
            self.assertIn("保留真实日光/树荫光比反差", p1)
            # v3.3.1 一致性锁校验：线稿骨骼对齐防冲突、陪衬穿搭零多选词、全篇服装与人设锁
            self.assertIn("严格贴合", day_res["shots_plan"][0]["action_and_hands"])
            self.assertNotIn("插裤袋", day_res["shots_plan"][0]["action_and_hands"])
            self.assertNotIn("素体线稿", day_res["shots_plan"][0]["action_and_hands"])
            self.assertNotIn("纯黑/炭灰/浅灰", p1)
            self.assertIn("穿法：", p1)
            self.assertIn("模特：", p1)
            self.assertNotIn("全篇4图", p1)
            self.assertNotIn("1×4", p1)
            self.assertEqual(day_res["consistency_locks"]["pose_wireframe_lock"], "strict_skeleton_match_when_attached")
            self.assertEqual(day_res["consistency_locks"]["companion_outfit_lock"], "deterministic_single_color_no_slash_variants")
            for sp in day_res["shots_plan"]:
                self.assertNotEqual(sp["env_uid"], "env:ENV-DYN-GRP-0001_V2")
            # has_back=False 时仍保留正面“肩背”语义词（直接验证 _adapt_shot_for_verified_views 不误删“肩背余量”）
            adapted_3 = po._adapt_shot_for_verified_views(po.BODY_ZONE_SHOT_PLANS["upper_body"][2], {"has_back": False, "has_side": True})
            self.assertIn("肩背余量", adapted_3["desc"])
            self.assertIn("硬壳面料呈现自然挺括折痕", p1)
            # 纯中文提示词零英文字母
            pure_map = day_res["pure_cn_prompts"]
            self.assertEqual(sorted(pure_map.keys()), ["shot_1", "shot_2", "shot_3", "shot_4"])
            for k, cp in pure_map.items():
                self.assertTrue(len(cp) > 50, msg=k)
                self.assertIsNone(re.search(r"[A-Za-z]", cp), msg=f"{k} contains English letters: {cp}")

            # 显式 lighting_style="night_flash" + env_mode="single" 时可选中纯黑夜景 V2
            night_res = po.orchestrate_payload({
                "sku_id": "SKU-KAILAS-NIGHT",
                "sku_name": "凯乐石硬壳冲锋衣男翠绿色",
                "cat_l3": "冲锋衣裤",
                "lighting_style": "night_flash",
                "env_mode": "single",
                "assets_index_path": str(snap_path),
            })
            self.assertEqual(night_res["lighting_style"], "night_flash")
            self.assertEqual(night_res["selected_assets"]["env_uid"], "env:ENV-DYN-GRP-0001_V2")

    def test_v34_scene_group_min4_gate_and_4view_sampling_without_replacement(self) -> None:
        """v3.4 空镜组 >=4 张门禁、同组异景(is_indoor)剥离及 10 视角组无放回抽 4 张不重复视角。"""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            assets_dir = root / "jd_visual_assets"
            pose_dir = assets_dir / "pose_single"
            env_dir = assets_dir / "env_sheet"
            pose_dir.mkdir(parents=True, exist_ok=True)
            env_dir.mkdir(parents=True, exist_ok=True)

            pose_rows = []
            for idx, (scale, slot) in enumerate([
                ("THREE_QUARTER", "FULL_BODY"),
                ("CHEST_HALF", "HALF_BODY"),
                ("FULL_BODY", "FULL_BODY"),
                ("MACRO_DETAIL", "DETAIL_POV"),
            ], 1):
                pf = pose_dir / f"pose_{idx}.png"
                _make_dummy_png(pf)
                pose_rows.append({
                    "asset_uid": f"pose:POSE-V34-{idx:03d}",
                    "title": f"动作线稿{idx}",
                    "slot": slot,
                    "body_zone": "upper_body",
                    "shot_scale": scale,
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "gender": "male",
                    "age_group": "young_adult",
                    "action_prompt_cn": f"动作线稿{idx}",
                    "file_path": str(pf),
                })

            env_rows = []
            # 1. 仅 3 张视角的残缺 multi_angle 组（必须被拦截不入池）
            for v_idx in (1, 2, 3):
                ef = env_dir / f"ENV-SMALL-3_V{v_idx}.png"
                _make_dummy_png(ef)
                env_rows.append({
                    "asset_uid": f"env:ENV-SMALL-3_V{v_idx}",
                    "title": f"残缺小场景 · 视角 {v_idx}/3",
                    "slot": "ENV_CLEAN",
                    "scene_group_id": "ENV-SMALL-3",
                    "view_index": v_idx,
                    "lighting_tag": "overcast_day",
                    "env_variant": "multi_angle",
                    "is_indoor": False,
                    "suitable_zones": ["upper_body"],
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "palettes": [{"bg_upper": "#B0B8C0", "bg_lower": "#888C90", "view": v_idx}],
                    "env_prompt_cn": "户外步道小场景",
                    "file_path": str(ef),
                })

            # 2. 10 张视角的合格组（其中 V1 故意混入 is_indoor=True 异景脏图，其余 V2..V10 为户外）
            for v_idx in range(1, 11):
                ef = env_dir / f"ENV-BIG-10_V{v_idx:02d}.png"
                _make_dummy_png(ef)
                is_dirty_indoor = (v_idx == 1)
                env_rows.append({
                    "asset_uid": f"env:ENV-BIG-10_V{v_idx:02d}",
                    "title": f"户外山林草坪空镜 · 视角 {v_idx:02d}/10",
                    "slot": "ENV_CLEAN",
                    "scene_group_id": "ENV-BIG-10",
                    "view_index": v_idx,
                    "lighting_tag": "indoor_window" if is_dirty_indoor else "forest_shade",
                    "env_variant": "multi_angle",
                    "is_indoor": is_dirty_indoor,
                    "suitable_zones": ["upper_body"],
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "palettes": [{"bg_upper": "#96AA88", "bg_lower": "#7E946C", "view": v_idx}],
                    "env_prompt_cn": "室内白墙" if is_dirty_indoor else f"户外山林草坪视角{v_idx}",
                    "file_path": str(ef),
                })

            snap_path = assets_dir / "index_snapshot.json"
            snap_path.write_text(json.dumps({
                "poses": pose_rows,
                "env_sheets": env_rows,
                "persona_cards": [{
                    "id": "PERSONA-V34-M",
                    "title": "26岁男青年素人",
                    "gender": "male",
                    "age": "26岁",
                    "age_group": "young_adult",
                    "distilled_appearance_cn": "东亚男青年自然骨相与短碎黑发",
                    "face_bone": "清瘦自然骨相",
                    "image_path": "",
                    "prompt_only": True,
                }],
            }, ensure_ascii=False), encoding="utf-8")

            all_sampled_views: set[int] = set()
            for slot_i in range(1, 9):
                res = po.orchestrate_payload({
                    "sku_id": f"SKU-V34-{slot_i}",
                    "sku_name": "户外防风冲锋衣男",
                    "cat_l3": "冲锋衣裤",
                    "assets_index_path": str(snap_path),
                    "slot_index": slot_i,
                })
                self.assertEqual(res["status"], "OK")
                gids = {sp["scene_group_id"] for sp in res["shots_plan"]}
                self.assertEqual(gids, {"ENV-BIG-10"})
                view_idxs = [sp["view_index"] for sp in res["shots_plan"]]
                self.assertEqual(len(view_idxs), 4)
                self.assertEqual(len(set(view_idxs)), 4)
                self.assertEqual(view_idxs, sorted(view_idxs))
                self.assertNotIn(1, view_idxs)  # 异景脏图 V1 被剥离
                all_sampled_views.update(view_idxs)

            # 验证多次抽样覆盖到了第 5~10 号后排视角，不再死锁前 4 张
            self.assertTrue(any(v > 4 for v in all_sampled_views), msg=f"sampled={sorted(all_sampled_views)}")

    def test_v35_color_card_category_isolation_and_universal_fallback(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            mv_blue = root / "mv_blue.png"
            _make_dummy_png(mv_blue)

            snap_path = root / "index_snapshot.json"
            snap_path.write_text(json.dumps({
                "color_harmony_matrix": {
                    "dark_tone": {
                        "asset_uid": "color:COLOR-DARK-TONE",
                        "bucket": "dark_tone",
                        "title": "深暗色主品配色方案（通用兜底）",
                        "cat_l3": "通用基础",
                        "zone_overrides": {"upper_body": {"upper_garment_hex": "#2A2C30", "lower_garment_hex": "#E3DDD3"}},
                    },
                    "cool_outdoor": {
                        "asset_uid": "color:COLOR-COOL-OUTDOOR",
                        "bucket": "cool_outdoor",
                        "title": "冷调户外色卡（通用兜底）",
                        "cat_l3": "通用基础",
                        "zone_overrides": {"upper_body": {"upper_garment_hex": "#5B7888", "lower_garment_hex": "#3B4248"}},
                    },
                    "dyn_hue_06_muted_upper_body_005": {
                        "asset_uid": "color:COLOR-DYN-005",
                        "bucket": "dyn_hue_06_muted_upper_body_005",
                        "title": "冲锋衣裤 · 青蓝柔调上装配色方案",
                        "label": "青蓝柔调 · 上装协调配色",
                        "cat_l3": "冲锋衣裤",
                        "zone_overrides": {"upper_body": {"upper_garment_hex": "#688296", "lower_garment_hex": "#252B32"}},
                    },
                    "dyn_dark_neutral_lower_body_002": {
                        "asset_uid": "color:COLOR-DYN-002",
                        "bucket": "dyn_dark_neutral_lower_body_002",
                        "title": "冲锋衣裤 · 深炭黑调下装配色方案",
                        "label": "深炭黑调 · 下装协调配色",
                        "cat_l3": "冲锋衣裤",
                        "zone_overrides": {"lower_body": {"lower_garment_hex": "#1E2228", "upper_garment_hex": "#EDEBE5"}},
                    },
                },
                "poses": [],
                "env_sheets": [],
                "persona_cards": [],
            }, ensure_ascii=False), encoding="utf-8")

            # 1) 同三级类目（冲锋衣裤）应优先命中同部位专属动态色卡，而非通用基础色桶
            jacket_res = po.orchestrate_payload({
                "sku_id": "SKU-COLOR-JKT",
                "sku_name": "户外雾霾蓝防风冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "assets_index_path": str(snap_path),
                "use_visual_assets": False,
            })
            jkt_card = jacket_res["selected_assets"]["color_card"]
            self.assertEqual(jkt_card["cat_l3"], "冲锋衣裤")
            self.assertEqual(jkt_card["asset_uid"], "color:COLOR-DYN-005")
            self.assertEqual(jkt_card["body_zone"], "upper_body")
            self.assertEqual(jkt_card["base_bucket"], "cool_outdoor")
            self.assertEqual(jkt_card["color_family"], "青蓝柔调")

            # 2) 暂无专属色卡的异类目（跑步鞋）只能走 通用基础 兜底，绝不可跨类目串用 冲锋衣裤 色卡
            shoe_res = po.orchestrate_payload({
                "sku_id": "SKU-COLOR-SHOE",
                "sku_name": "户外雾霾蓝防水越野跑步鞋",
                "cat_l3": "跑步鞋",
                "assets_index_path": str(snap_path),
                "use_visual_assets": False,
            })
            shoe_card = shoe_res["selected_assets"]["color_card"]
            self.assertEqual(shoe_card["cat_l3"], "通用基础")
            self.assertTrue(shoe_card["is_universal"])
            self.assertEqual(shoe_card["asset_uid"], "color:COLOR-COOL-OUTDOOR")

    def test_v351_headless_macro_never_steals_halfbody_and_visual_facts_injection(self) -> None:
        """v3.8 方案 A：无真微距线稿时（仅伪微距或 MACRO_DETAIL=0），第4镜自动绑定第4张不重复非空真人线稿并切换为互动半身。"""
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            pack = root / "03_system_assets_pack"
            mv = root / "mv.png"
            _make_dummy_png(mv)

            (pack / "cards" / "personas").mkdir(parents=True, exist_ok=True)
            p_png = pack / "cards" / "personas" / "PERSONA-M-24.png"
            _make_dummy_png(p_png)
            (pack / "cards" / "persona_cards.json").write_text(json.dumps([{
                "id": "PERSONA-M-24",
                "asset_uid": "persona:PERSONA-M-24",
                "title": "24岁东亚男性",
                "gender": "male",
                "age": "24岁",
                "age_group": "young_adult",
                "file_path": str(p_png),
            }], ensure_ascii=False), encoding="utf-8")

            env_rows = []
            for gid, base_dir in (("ENV-G1", "g1"), ("ENV-G2", "g2")):
                for vi in range(1, 5):
                    ep = pack / "env_sheets" / base_dir / f"{gid}_V{vi}.png"
                    _make_dummy_png(ep)
                    env_rows.append({
                        "asset_uid": f"env:{gid}_V{vi}",
                        "title": f"{gid}视角{vi}",
                        "cat_l3": "冲锋衣裤",
                        "product_mode": "wearable",
                        "slot": "ENV_CLEAN",
                        "env_variant": "multi_angle",
                        "scene_group_id": gid,
                        "view_index": vi,
                        "lighting_tag": "overcast_day",
                        "is_indoor": False,
                        "has_seating": True,
                        "suitable_zones": ["upper_body"],
                        "file_path": str(ep),
                    })
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            # 放入站立/半身/坐姿与1张“伪微距（无头全身插兜）”，无真正手部微距线稿
            pose_rows = []
            for uid, scale, slot, title, act in [
                ("pose:POSE-UPPER-FULL-001", "FULL_BODY", "FULL_BODY", "全身迈步平视", "户外自然迈步平视向前"),
                ("pose:POSE-UPPER-CHEST-002", "CHEST_HALF", "HALF_BODY", "胸上半身正立", "正面胸上站立展示立领"),
                ("pose:POSE-UPPER-SEATED-003", "SEATED_FULL", "DYNAMIC_SEATED", "户外长椅坐姿", "户外长椅屈膝坐姿"),
                ("pose:POSE-UPPER-3Q-005", "THREE_QUARTER", "FULL_BODY", "七分身侧仰望", "侧仰望向斜上方，手臂自然微屈"),
                ("pose:POSE-UPPER-CHEST-CUFF-006", "CHEST_HALF", "HALF_BODY", "侧身整理袖口半身", "前斜侧半身轻触袖口调节袢"),
                ("pose:POSE-UPPER-FAKE-MACRO-004", "MACRO_DETAIL", "DETAIL_POV", "正面上身插兜细节", "呈现正面全身直立双手插兜展示腰胯双腿"),
            ]:
                pp = pack / "pose_singles" / f"{uid.split(':')[-1]}.png"
                _make_dummy_png(pp)
                pose_rows.append({
                    "asset_uid": uid,
                    "title": title,
                    "cat_l3": "冲锋衣裤",
                    "body_zone": "upper_body",
                    "shot_scale": scale,
                    "slot": slot,
                    "product_mode": "wearable",
                    "gender": "male",
                    "age_group": "young_adult",
                    "head_direction": "斜上方" if "仰望" in title else "正面",
                    "action_prompt_cn": act,
                    "file_path": str(pp),
                    "file_url": f"/api/jd/graphic/visual-assets/files/pose_single/{pp.name}",
                })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows, ensure_ascii=False), encoding="utf-8")

            res = po.orchestrate_payload({
                "sku_id": "SKU-V351-TEST",
                "sku_name": "户外防风硬壳三合一冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(root),
                "override_env_uid": "env:ENV-G2_V1",
                "disallow_seated": True,
                "product_visual_facts": "宝蓝色高立领，左胸银灰绣标，袖口魔术贴调节袢",
                "env_visual_facts": "碎石山路与青绿冷杉林背景",
            })
            self.assertEqual(res["selected_assets"]["env_uid"], "env:ENV-G2_V1")
            self.assertEqual(res["fusion_mode"], "wearable-single-4ref")
            # 方案 A：4 个镜头拥有 4 个互不重复且非空的真人线稿 pose_uid，绝不选中伪微距
            pose_uids = [sp["pose_uid"] for sp in res["shots_plan"]]
            self.assertEqual(len(pose_uids), 4)
            self.assertTrue(all(pose_uids))
            self.assertEqual(len(set(pose_uids)), 4)
            self.assertNotIn("pose:POSE-UPPER-FAKE-MACRO-004", pose_uids)

            s4 = res["shots_plan"][3]
            self.assertEqual(s4["shot_scale"], "CHEST_HALF")
            self.assertTrue(s4["include_persona_ref"])
            self.assertEqual(s4["ref_roles"], ["multiview", "persona", "pose", "env"])
            self.assertEqual(s4["shot_label"], "侧身袖口/门襟互动半身")
            self.assertNotIn("无头微距", s4["prompt"])
            self.assertNotIn("严禁画人脸", s4["prompt"])
            self.assertIn("第1张参考图（<Picture 1>）", s4["prompt"])
            self.assertIn("第2张参考图（<Picture 2>）", s4["prompt"])
            self.assertIn("第3张参考图（<Picture 3>）", s4["prompt"])
            self.assertIn("第4张参考图（<Picture 4>）", s4["prompt"])
            # 全部 4 镜包含看图事实与单镜瘦身 < 560 字，且禁止坐姿生效
            for sp in res["shots_plan"]:
                self.assertNotEqual(sp["shot_scale"], "SEATED_FULL")
                self.assertIn("宝蓝色高立领", sp["prompt"])
                self.assertIn("碎石山路与青绿冷杉林背景", sp["prompt"])
                self.assertLess(len(sp["prompt"]), 560, msg=f"prompt too long ({len(sp['prompt'])}): {sp['prompt']}")

    def test_v38_slim_photographer_prompt_pitch_pairing_and_four_wireframes(self) -> None:
        """v3.8.0：单镜 Prompt < 560 字精简摄影指令、软壳材质不串词、4镜不重复真人线稿、pitch:* 配对与 pure_cn_prompts 零英文。"""
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            pack = root / "03_system_assets_pack"
            mv = root / "mv.png"
            _make_dummy_png(mv)

            (pack / "cards" / "personas").mkdir(parents=True, exist_ok=True)
            p_png = pack / "cards" / "personas" / "PERSONA-M-25.png"
            _make_dummy_png(p_png)
            (pack / "cards" / "persona_cards.json").write_text(json.dumps([{
                "id": "PERSONA-M-25",
                "asset_uid": "persona:PERSONA-M-25",
                "title": "25岁东亚男性素人",
                "gender": "male",
                "age": "25岁",
                "age_group": "young_adult",
                "distilled_appearance_cn": "清瘦面庞，唇间微露笑意，侧脸远望，微微低头",
                "expression": "微笑自然",
                "file_path": str(p_png),
            }], ensure_ascii=False), encoding="utf-8")

            # 无 MACRO_DETAIL 线稿，含 pitch:* 与多种景别线稿
            pose_rows = []
            for uid, scale, slot, pitch, act in [
                ("pose:POSE-UB-FULL-EYE", "FULL_BODY", "FULL_BODY", "eye_level", "正面平视迈步前行"),
                ("pose:POSE-UB-CHEST-EYE", "CHEST_HALF", "HALF_BODY", "eye_level", "半身轻理防风立领与门襟"),
                ("pose:POSE-UB-FULL-LOW", "FULL_BODY", "FULL_BODY", "low_angle_up", "仰拍视角大步跨出展示下摆"),
                ("pose:POSE-UB-CHEST-HIGH", "CHEST_HALF", "HALF_BODY", "high_angle_down", "微俯斜侧整理袖口拉链"),
            ]:
                pp = pack / "pose_singles" / f"{uid.split(':')[-1]}.png"
                _make_dummy_png(pp)
                pose_rows.append({
                    "asset_uid": uid,
                    "title": act,
                    "cat_l3": "冲锋衣裤",
                    "body_zone": "upper_body",
                    "shot_scale": scale,
                    "slot": slot,
                    "product_mode": "wearable",
                    "gender": "male",
                    "age_group": "young_adult",
                    "scene_tags": [f"pitch:{pitch}"],
                    "camera_pitch": pitch,
                    "expression_cue": "眉眼清亮松弛",
                    "action_prompt_cn": act,
                    "file_path": str(pp),
                })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows, ensure_ascii=False), encoding="utf-8")

            # 4 张带 src_scale:* 与 pitch:* 的硬地街景空镜
            env_rows = []
            for vi, src_sc, pitch in [
                (1, "FULL_BODY", "eye_level"),
                (2, "CHEST_HALF", "eye_level"),
                (3, "FULL_BODY", "low_angle_up"),
                (4, "CHEST_HALF", "high_angle_down"),
            ]:
                ep = pack / "env_sheets" / f"ENV-CITY_V{vi}.png"
                _make_dummy_png(ep)
                env_rows.append({
                    "asset_uid": f"env:ENV-CITY_V{vi}",
                    "title": f"城市花岗岩硬地街角V{vi}",
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "slot": "ENV_CLEAN",
                    "env_variant": "multi_angle",
                    "scene_group_id": "ENV-CITY",
                    "view_index": vi,
                    "lighting_tag": "overcast_soft",
                    "is_indoor": False,
                    "has_seating": True,
                    "suitable_zones": ["upper_body"],
                    "scene_tags": ["city_street", f"src_scale:{src_sc}", f"pitch:{pitch}"],
                    "env_prompt_cn": "城市水泥与花岗岩硬地广场空镜",
                    "file_path": str(ep),
                })
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            # 1) 软壳外套：校验版本、无双份 shot1_anchor、单镜 < 560 字、软壳不串硬壳/羽绒、4 镜不重复线稿、pitch 配对
            res = po.orchestrate_payload({
                "sku_id": "SKU-V38-SOFTSHELL",
                "sku_name": "户外弹力软壳防风外套男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "slot_index": 1,
            })
            self.assertEqual(res["version"], "3.8.0")
            self.assertEqual(res["garment_profile"]["sub_category_style"], "softshell_jacket")
            self.assertEqual(sorted(res["single_prompts"].keys()), ["shot_1", "shot_2", "shot_3", "shot_4"])
            self.assertNotIn("shot_2_shot1_anchor", res["single_prompts"])
            self.assertNotIn("shot_3_shot1_anchor", res["single_prompts"])

            # 运行时剥离人设笑意/微笑/侧脸远望/微微低头污染词
            p_card = res["persona"]
            for bad_tok in ("笑意", "微笑", "笑容", "侧脸远望", "微微低头"):
                self.assertNotIn(bad_tok, p_card["distilled_appearance_cn"])
                self.assertNotIn(bad_tok, p_card["expression"])

            # 4 镜 4 个不重复非空 pose_uid
            puids = [sp["pose_uid"] for sp in res["shots_plan"]]
            self.assertEqual(len(puids), 4)
            self.assertTrue(all(puids))
            self.assertEqual(len(set(puids)), 4)

            # Shot 1 封面为 FULL_BODY，且 cover_scale 对齐 pose_metas[0]["shot_scale"]，强调头顶留白三成
            self.assertEqual(res["shots_plan"][0]["shot_scale"], "FULL_BODY")
            self.assertEqual(res["shots_plan"][0]["shot_label"], "全身环境穿搭封面")
            self.assertEqual(res["camera_rule"]["shot_scales"], ["FULL_BODY"])
            self.assertIn("头顶上方留白约30%", res["shots_plan"][0]["prompt"])

            # Shot 3 错开 Shot 1 俯仰角并配对 pitch:low_angle_up 空镜 V3，注入蹲低广角仰拍 15°~22°
            s3 = res["shots_plan"][2]
            self.assertEqual(s3["pose_uid"], "pose:POSE-UB-FULL-LOW")
            self.assertEqual(s3["env_uid"], "env:ENV-CITY_V3")
            self.assertEqual(s3["camera_pitch"], "low_angle_up")
            self.assertIn("蹲低广角仰拍 15°~22°", s3["prompt"])
            self.assertNotIn("平视至微仰 6°", s3["prompt"])

            # Shot 4 切换第 4 张真人半身线稿（pitch:high_angle_down -> V4 + 高处微俯拍 15°~25°）
            s4 = res["shots_plan"][3]
            self.assertEqual(s4["pose_uid"], "pose:POSE-UB-CHEST-HIGH")
            self.assertEqual(s4["env_uid"], "env:ENV-CITY_V4")
            self.assertEqual(s4["camera_pitch"], "high_angle_down")
            self.assertEqual(s4["shot_label"], "侧身袖口/门襟互动半身")
            self.assertIn("高处微俯拍 15°~25°", s4["prompt"])

            for sp in res["shots_plan"]:
                txt = sp["prompt"]
                self.assertTrue(bool(sp.get("camera_pitch")))
                self.assertGreaterEqual(len(txt), 340, msg=f"shot {sp['shot_index']} too short: {len(txt)}")
                self.assertLessEqual(len(txt), 550, msg=f"shot {sp['shot_index']} too long ({len(txt)}): {txt}")
                self.assertNotIn("1×4", txt)
                self.assertNotIn("多格", txt)
                self.assertNotIn("全篇4图", txt)
                self.assertIn("单幅满屏实拍成片", txt)
                self.assertIn("软壳", txt)
                self.assertNotIn("硬壳", txt)
                self.assertNotIn("羽绒", txt)
                self.assertNotIn("海岸/山林", txt)
                self.assertNotIn("草木枝叶", txt)
                self.assertIn("Ambient Color Spill", txt)
                self.assertIn("CMOS", txt)
                if sp["shot_scale"] == "CHEST_HALF":
                    self.assertIn("50mm f/2.2", txt)
                    self.assertNotIn("严禁虚化", txt)
                    self.assertNotIn("f/4.0–f/5.6", txt)
                    self.assertNotIn("f/4.0-f/5.6", txt)

            # 1b) 真实线上长商品名(~60字) + 长 product_visual_facts(~85字) + 长 env_visual_facts(~80字) + 带HEX色卡/multiview_summary 压测 <= 550 字且无截断尾巴
            long_res = po.orchestrate_payload({
                "sku_id": "SKU-597-LONG",
                "sku_name": "伯希和户外运动防风防水三合一冲锋衣男款秋冬加厚保暖抓绒内胆登山服外套（S-3XL 货号PE2026）",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "multiview_summary": "基于 3 张参考图编译 16:9 多视图（已核实视角：front/side）",
                "product_visual_facts": "拼色深灰与浅灰防风立领，左胸银灰色山峰小刺绣标识，前门襟隐形防风压胶拉链，袖口魔术贴可调节防风袢，下摆带隐藏抽绳",
                "env_visual_facts": "林荫石板步道与稀疏青绿竹林背景，地面有真实斑驳树影与干爽落叶细节，远景建筑轮廓自然隐约可见，天光柔和",
            })
            for sp in long_res["shots_plan"]:
                l_txt = sp["prompt"]
                self.assertGreaterEqual(len(l_txt), 340, msg=f"long shot {sp['shot_index']} too short: {len(l_txt)}")
                self.assertLessEqual(len(l_txt), 550, msg=f"long shot {sp['shot_index']} too long ({len(l_txt)}): {l_txt}")
                self.assertNotIn("1×4", l_txt)
                self.assertNotIn("全篇4图", l_txt)
                self.assertNotIn(" #", l_txt)
                self.assertNotIn("多视图结构核验摘要", l_txt)

            # pure_cn_prompts 零英文字母
            self.assertEqual(sorted(res["pure_cn_prompts"].keys()), ["shot_1", "shot_2", "shot_3", "shot_4"])
            for k, cp in res["pure_cn_prompts"].items():
                self.assertTrue(len(cp) > 50, msg=k)
                self.assertIsNone(re.search(r"[A-Za-z]", cp), msg=f"{k} pure_cn leaked English: {cp}")

            # 2) cover_scale 优先取 pose_metas[0]["shot_scale"]（兼容仅含 THREE_QUARTER 线稿的旧夹具）
            pose_3q_only = [dict(pose_rows[0], asset_uid="pose:POSE-ONLY-3Q", shot_scale="THREE_QUARTER")]
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_3q_only, ensure_ascii=False), encoding="utf-8")
            compat_res = po.orchestrate_payload({
                "sku_id": "SKU-V38-COMPAT",
                "sku_name": "户外硬壳冲锋衣男",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
            })
            self.assertEqual(compat_res["camera_rule"]["shot_scales"], ["THREE_QUARTER", "SEATED_FULL"])

        # 3) Stage-2 VLM 事实提取模板文件与 13 个占位符契约校验
        tmpl_path = SKILL_ROOT / "resources" / "stage2_vlm_facts_prompt.md"
        self.assertTrue(tmpl_path.is_file())
        tmpl_txt = tmpl_path.read_text(encoding="utf-8")
        for ph in (
            "{{ref_labels}}", "{{sku_id}}", "{{sku_name}}", "{{brand}}", "{{cat_l3}}",
            "{{body_zone}}", "{{env_mode}}", "{{slot_index}}", "{{has_back}}",
            "{{has_seated_draft}}", "{{garment_profile}}", "{{mv_summary}}", "{{candidate_envs}}",
        ):
            self.assertIn(ph, tmpl_txt)
        self.assertIn(
            '{"decision":"OK","skip_reason":"","product_visual_facts":"","env_visual_facts":"","selected_env_uid":"","replace_seated_poses":false}',
            tmpl_txt,
        )

    def test_photographer_zoom_metadata_and_local_recomposition(self) -> None:
        """校验 shots_plan 手机焦段倍数与本地零成本净底重排/取景器渲染。"""
        if not (po.HAS_PIL and po.HAS_NUMPY):
            self.skipTest("Pillow/numpy unavailable")
        from PIL import Image, ImageDraw

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            pack = root / "pack"
            compose_out = root / "composed_out"
            for d in ("pose_singles", "env_sheets", "cards", "color_harmony"):
                (pack / d).mkdir(parents=True, exist_ok=True)
            mv = root / "mv.png"
            Image.new("RGB", (128, 72), (236, 234, 230)).save(mv)

            (pack / "cards" / "persona_cards.json").write_text(json.dumps([{
                "asset_uid": "persona:P-F-24",
                "title": "24岁东亚女性素人",
                "gender": "female",
                "age": 24,
                "age_group": "young_adult",
                "cat_l3": "冲锋衣裤",
                "face_bone": "自然鹅蛋脸",
                "hair": "黑色低马尾",
                "expression": "眼神清透自然",
                "distilled_appearance_cn": "24岁女性素人，黑色低马尾",
                "prompt_only": True,
            }], ensure_ascii=False), encoding="utf-8")
            (pack / "cards" / "camera_rules.json").write_text(json.dumps([{
                "asset_uid": "cam:1", "title": "26mm", "body_zone": "upper_body", "shot_scales": ["FULL_BODY"],
            }], ensure_ascii=False), encoding="utf-8")
            (pack / "cards" / "lighting_rules.json").write_text(json.dumps([{
                "asset_uid": "light:1", "lighting_tag": "overcast_soft", "light": "柔和天光", "color_temp": "5400K",
            }], ensure_ascii=False), encoding="utf-8")
            (pack / "color_harmony" / "color_harmony_matrix.json").write_text(json.dumps([{
                "asset_uid": "color:1", "cat_l3": "冲锋衣裤", "body_zone": "upper_body", "is_universal": True,
                "primary_hex": "#ECEAE6", "outerwear_desc": "米白", "inner_layer_desc": "白打底",
                "secondary_garment_desc": "深灰工装裤", "footwear_desc": "徒步鞋", "background_desc": "水泥灰",
            }], ensure_ascii=False), encoding="utf-8")

            pose_rows = []
            for idx, (sc, pitch) in enumerate([
                ("FULL_BODY", "eye_level"),
                ("SEATED_FULL", "high_angle_down"),
                ("THREE_QUARTER", "eye_level"),
                ("CHEST_HALF", "eye_level"),
            ], start=1):
                pp = pack / "pose_singles" / f"POSE-{idx}.png"
                im = Image.new("RGB", (240, 320), (255, 255, 255))
                dr = ImageDraw.Draw(im)
                dr.ellipse([95, 20, 145, 70], outline=(0, 0, 0), width=3)
                dr.rectangle([90, 75, 150, 190], outline=(0, 0, 0), width=3)
                if idx == 1:
                    # 添加底部几何方盒辅助竖/横长尺规线以测试净底剥离
                    dr.rectangle([60, 180, 180, 305], outline=(0, 0, 0), width=3)
                im.save(pp)
                pose_rows.append({
                    "asset_uid": f"pose:P-{idx}",
                    "title": f"女青年姿势{idx}",
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "body_zone": "upper_body",
                    "shot_scale": sc,
                    "camera_pitch": pitch,
                    "gender": "female",
                    "age_group": "young_adult",
                    "requires_seating": sc == "SEATED_FULL",
                    "has_back_pose": False,
                    "action_prompt_cn": f"自然展示姿势{idx}",
                    "file_path": str(pp),
                })
            (pack / "pose_singles" / "pose_index.json").write_text(json.dumps(pose_rows, ensure_ascii=False), encoding="utf-8")

            env_rows = []
            for vi, (sc, pitch) in enumerate([
                ("FULL_BODY", "eye_level"),
                ("SEATED_FULL", "high_angle_down"),
                ("THREE_QUARTER", "eye_level"),
                ("CHEST_HALF", "eye_level"),
            ], start=1):
                ep = pack / "env_sheets" / f"ENV-V{vi}.png"
                eim = Image.new("RGB", (240, 320), (190, 185, 175))
                edr = ImageDraw.Draw(eim)
                edr.rectangle([0, 210, 240, 320], fill=(120, 122, 125))
                eim.save(ep)
                env_rows.append({
                    "asset_uid": f"env:E-{vi}",
                    "title": f"户外街景V{vi}",
                    "cat_l3": "冲锋衣裤",
                    "product_mode": "wearable",
                    "slot": "ENV_CLEAN",
                    "env_variant": "multi_angle",
                    "scene_group_id": "ENV-REAL",
                    "view_index": vi,
                    "lighting_tag": "overcast_soft",
                    "is_indoor": False,
                    "has_seating": True,
                    "suitable_zones": ["upper_body"],
                    "scene_tags": [f"src_scale:{sc}", f"pitch:{pitch}"],
                    "env_prompt_cn": "户外干净水泥街角",
                    "file_path": str(ep),
                })
            (pack / "env_sheets" / "env_index.json").write_text(json.dumps(env_rows, ensure_ascii=False), encoding="utf-8")

            res = po.orchestrate_payload({
                "sku_id": "SKU-PHOTO-V2",
                "sku_name": "女士防风软壳冲锋衣",
                "cat_l3": "冲锋衣裤",
                "multiview_path": str(mv),
                "assets_index_path": str(pack),
                "compose_out_dir": str(compose_out),
            })
            self.assertEqual(len(res["shots_plan"]), 4)
            zooms = [sp.get("zoom_factor") for sp in res["shots_plan"]]
            self.assertEqual(zooms, ["1x", "2x", "1.2x", "1.5x"])
            self.assertIn("剥离几何方盒底座", res["shots_plan"][0].get("anti_defect_guards") or [])
            for sp in res["shots_plan"]:
                self.assertTrue(bool(sp.get("focal_equiv")))
                self.assertTrue(bool(sp.get("composition_rule")))
                self.assertTrue(Path(sp["recomposed_pose_path"]).is_file())
                self.assertTrue(Path(sp["zoomed_env_path"]).is_file())
                self.assertTrue(Path(sp["viewfinder_path"]).is_file())

    def test_idempotent_bleed_bottom_recompose_and_zh_font_fallback(self) -> None:
        """校验已重排的贴底半身线稿二次传入不会重复缩小，且跨平台字体探测可用。"""
        if not (po.HAS_PIL and po.HAS_NUMPY):
            self.skipTest("Pillow/numpy unavailable")
        from PIL import Image, ImageDraw
        import numpy as np

        font = po._photo_load_font(18)
        self.assertIsNotNone(font)

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            pose_p = root / "bleed_pose.png"
            env_p = root / "env.png"
            out1 = root / "out1"
            out2 = root / "out2"
            # 构造贴底半身线稿（含斜向人体肩腰胯轮廓，占全画幅 94% 高，触发一次 0.85 缩放）
            im = Image.new("RGB", (768, 1024), (255, 255, 255))
            dr = ImageDraw.Draw(im)
            dr.ellipse([300, 60, 468, 220], outline=(0, 0, 0), width=5)
            dr.polygon([(250, 240), (518, 240), (470, 620), (535, 1023), (235, 1023), (298, 620)], outline=(0, 0, 0), width=5)
            im.save(pose_p)
            Image.new("RGB", (768, 1024), (180, 185, 190)).save(env_p)

            s1 = [{"shot_index": 1, "shot_scale": "THREE_QUARTER", "pose_path": str(pose_p), "env_path": str(env_p), "zoom_factor": "1.2x"}]
            po._maybe_render_photographer_shot_assets(s1, out1)
            re_p = Path(s1[0]["recomposed_pose_path"])
            arr1 = np.array(Image.open(re_p).convert("L"))
            ys1 = np.where(arr1 < 210)[0]
            h1 = int(ys1.max() - ys1.min())
            self.assertGreater(h1 / 1024.0, 0.80)

            # 第二次传入已重排线稿（头顶已留白 >=17%），高度不应被再次缩小到 ~0.72*1024
            s2 = [{"shot_index": 1, "shot_scale": "THREE_QUARTER", "pose_path": str(re_p), "env_path": str(env_p), "zoom_factor": "1.2x"}]
            po._maybe_render_photographer_shot_assets(s2, out2)
            arr2 = np.array(Image.open(s2[0]["recomposed_pose_path"]).convert("L"))
            ys2 = np.where(arr2 < 210)[0]
            h2 = int(ys2.max() - ys2.min())
            self.assertGreater(h2 / 1024.0, 0.80)
            self.assertLessEqual(abs(h2 - h1), 6)


if __name__ == "__main__":
    unittest.main(verbosity=2)
