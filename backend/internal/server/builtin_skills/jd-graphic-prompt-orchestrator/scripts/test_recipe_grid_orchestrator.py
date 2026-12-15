#!/usr/bin/env python3
"""jd-graphic-prompt-orchestrator recipe_grid 编排模式单元测试。"""
from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))
import prompt_orchestrator as po  # noqa: E402


def _make_snapshot(recipes: list[dict]) -> Path:
    td = Path(tempfile.mkdtemp(prefix="orch_recipe_ut_"))
    snap = td / "index_snapshot.json"
    snap.write_text(
        json.dumps({"schema_version": "8.0.0", "poses": [], "env_sheets": [], "scene_recipes": recipes}, ensure_ascii=False),
        encoding="utf-8",
    )
    return snap


class RecipeGridOrchestratorTests(unittest.TestCase):
    def _sample_recipes(self) -> list[dict]:
        return [
            {
                "asset_uid": "recipe:rcp_outer_hood_01",
                "recipe_id": "rcp_outer_hood_01",
                "title": "街头连帽款羽绒服剧本",
                "category_domain": "apparel_outerwear",
                "age_group": "adult",
                "subject_mode": "wearable_single",
                "gender": "female",
                "silhouette_fit": "loose_short",
                "collar_hood_required": "hooded",
                "has_back_pose": True,
                "style_cluster": "casual_street",
                "sensor_preset": "iphone_overcast",
                "aesthetic_score": 9.5,
                "qa_pass_rate": 0.92,
                "effective_weight": 1.4,
                "recipe": {
                    "camera_device_and_optics": "iPhone 原相机手持自然抓拍",
                    "scene_environment_prose": "灰色水泥墙与街角梧桐树影",
                    "subject_and_styling_prose": "25岁普通女生自然松弛站立",
                    "lighting_and_color_prose": "阴天柔和散射光",
                    "shots": [
                        {"idx": 1, "shot_scale": "full_body", "requires_back": False, "prose": "全身展示{CORE_PRODUCT}"},
                        {"idx": 2, "shot_scale": "half_body", "requires_back": False, "prose": "半身手插兜展示{CORE_PRODUCT}"},
                        {"idx": 3, "shot_scale": "full_body", "requires_back": True, "front_fallback_pose": "正面微侧45度自然站姿展示{CORE_PRODUCT}肩线与拉链", "prose": "背影回头展示{CORE_PRODUCT}连帽"},
                        {"idx": 4, "shot_scale": "detail_headless", "requires_back": False, "prose": "无头近景材质特写{CORE_PRODUCT}"},
                    ],
                },
            },
            {
                "asset_uid": "recipe:rcp_outer_stand_02",
                "recipe_id": "rcp_outer_stand_02",
                "title": "咖啡馆立领通用羽绒服剧本",
                "category_domain": "apparel_outerwear",
                "age_group": "adult",
                "subject_mode": "wearable_single",
                "gender": "female",
                "silhouette_fit": "loose_short",
                "collar_hood_required": "none",
                "has_back_pose": True,
                "style_cluster": "cafe_cozy",
                "sensor_preset": "sunset_portra",
                "aesthetic_score": 9.0,
                "qa_pass_rate": 0.88,
                "effective_weight": 1.2,
                "micro_variants": {"weather": ["微风晴朗午后", "多云柔和光线"]},
                "recipe": {
                    "camera_device_and_optics": "日常手机原相机平视抓拍",
                    "scene_environment_prose": "社区咖啡馆木质门廊与深灰石阶",
                    "subject_and_styling_prose": "普通上班族女生随性站立",
                    "lighting_and_color_prose": "自然午后侧光",
                    "shots": [
                        {"idx": 1, "shot_scale": "full_body", "requires_back": False, "prose": "全身平视展示{CORE_PRODUCT}"},
                        {"idx": 2, "shot_scale": "half_body", "requires_back": False, "prose": "半身轻抚衣领展示{CORE_PRODUCT}"},
                        {"idx": 3, "shot_scale": "full_body", "requires_back": True, "front_fallback_pose": "正面微侧身走动展示{CORE_PRODUCT}蓬松轮廓", "prose": "转身背影展示{CORE_PRODUCT}"},
                        {"idx": 4, "shot_scale": "detail_headless", "requires_back": False, "prose": "无头近景绗缝与面料细节{CORE_PRODUCT}"},
                    ],
                },
            },
            {
                "asset_uid": "recipe:rcp_shoe_03",
                "recipe_id": "rcp_shoe_03",
                "title": "街头运动鞋低机位剧本",
                "category_domain": "footwear",
                "age_group": "adult",
                "subject_mode": "wearable_single",
                "gender": "unisex",
                "silhouette_fit": "any",
                "collar_hood_required": "none",
                "has_back_pose": False,
                "style_cluster": "urban_commute",
                "sensor_preset": "clean_fuji",
                "aesthetic_score": 9.8,
                "qa_pass_rate": 0.96,
                "effective_weight": 1.6,
                "recipe": {
                    "shots": [
                        {"idx": 1, "shot_scale": "detail_headless", "prose": "低角度抓拍{CORE_PRODUCT}"},
                        {"idx": 2, "shot_scale": "full_body", "prose": "台阶站立{CORE_PRODUCT}"},
                        {"idx": 3, "shot_scale": "detail_headless", "prose": "迈步瞬间{CORE_PRODUCT}"},
                        {"idx": 4, "shot_scale": "detail_headless", "prose": "鞋面纹理特写{CORE_PRODUCT}"},
                    ]
                },
            },
        ]

    def test_collar_hood_guard_and_back_fallback(self):
        snap = _make_snapshot(self._sample_recipes())
        # 无帽立领羽绒服 + 无背面实证 -> 必须跳过 hooded 剧本(01) 和 footwear 剧本(03)，命中 stand_02 且格3替换为 front_fallback_pose
        res = po.orchestrate_payload({
            "sku_id": "SKU1001",
            "sku_name": "冬季立领无帽短款面包羽绒服女 奶白色",
            "cat_l3": "女装羽绒服",
            "slot_index": 1,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False, "verified_views": ["front", "side"]},
        })
        self.assertEqual(res["fusion_mode"], "recipe-grid-1ref")
        self.assertEqual(res["recipe_uid"], "recipe:rcp_outer_stand_02")
        self.assertEqual(res["sensor_preset"], "sunset_portra")
        self.assertEqual(res["pose_paths"], [])
        self.assertEqual(res["env_sheet_path"], "")
        self.assertIn("正面微侧身走动展示", res["grid_prompt"])
        self.assertNotIn("转身背影", res["grid_prompt"])
        self.assertIn("缺背硬禁令", res["grid_prompt"])
        self.assertTrue(all(not s["use_pose_ref"] and not s["use_env_ref"] for s in res["shots_plan"]))

    def test_excluded_recipe_and_slot_exclusion(self):
        snap = _make_snapshot(self._sample_recipes())
        # 连帽女羽绒服，排除 01 后必须切换到 02，绝不会跨类目拿到鞋靴剧本 03
        res = po.orchestrate_payload({
            "sku_id": "SKU1002",
            "sku_name": "冬季连帽短款羽绒服女 黑色",
            "cat_l3": "女装羽绒服",
            "slot_index": 2,
            "assets_index_path": str(snap),
            "excluded_recipe_uids": ["recipe:rcp_outer_hood_01"],
            "multiview_meta": {"has_back": True, "verified_views": ["front", "back"]},
        })
        self.assertEqual(res["recipe_uid"], "recipe:rcp_outer_stand_02")
        self.assertIn("转身背影", res["grid_prompt"])

    def test_dedup_core_spec_conflict_free_variants_and_color_dna(self):
        recipes = self._sample_recipes()
        recipes[1]["tone_key"] = "high_key_bright"
        recipes[1]["color_dna"] = {"tone_key": "high_key_bright", "luma_mean": 0.52, "p95_white": 0.85, "sat_mean": 0.24}
        recipes[1]["micro_variants"] = {
            "persona_ages": ["24~26岁"],
            "hair_variants": ["微蓬自然短发"],
            "time_lighting_tweaks": ["傍晚天黑前柔和街景光"],
            "prop_swaps": ["冲突斜挎包"],
        }
        snap = _make_snapshot(recipes)
        # 槽位 1：不叠加微调，主品长规格只出现 1 次，且输出 high_key_bright + color_dna
        res1 = po.orchestrate_payload({
            "sku_id": "SKU1003",
            "sku_name": "冬季立领无帽短款面包羽绒服女 奶白色",
            "cat_l3": "女装羽绒服",
            "slot_index": 1,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False, "logo_fact": "左胸有小型哑光圆形徽标"},
        })
        self.assertEqual(res1["tone_key"], "high_key_bright")
        self.assertAlmostEqual(res1["color_dna"]["luma_mean"], 0.52)
        self.assertEqual(res1["grid_prompt"].count("左胸有小型哑光圆形徽标"), 1)
        self.assertIn("高调通透明亮手机直出", res1["grid_prompt"])
        self.assertNotIn("浅景深", res1["grid_prompt"])
        self.assertNotIn("极度虚化", res1["grid_prompt"])
        self.assertNotIn("傍晚天黑前柔和街景光", res1["grid_prompt"])
        self.assertNotIn("冲突斜挎包", res1["grid_prompt"])
        self.assertEqual(res1["micro_variant_applied"], {})

        # 槽位 2：仅允许安全年龄/发型微调，仍严禁注入冲突光线与道具
        res2 = po.orchestrate_payload({
            "sku_id": "SKU1003",
            "sku_name": "冬季立领无帽短款面包羽绒服女 奶白色",
            "cat_l3": "女装羽绒服",
            "slot_index": 2,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False, "logo_fact": "左胸有小型哑光圆形徽标"},
        })
        self.assertIn("24~26岁", res2["grid_prompt"])
        self.assertNotIn("傍晚天黑前柔和街景光", res2["grid_prompt"])
        self.assertNotIn("冲突斜挎包", res2["grid_prompt"])

    def test_seo_cleanup_telemetry_strip_and_small_logo_closeup(self):
        recipes = self._sample_recipes()
        # 故意放一个 4 格全是 FULL_BODY 且混有机器参数代码的旧剧本，验证编排器自动兜底清洗与小 Logo 拉近
        recipes[1]["recipe"]["lighting_and_color_prose"] = "自然清冷街拍，高光P95约0.78、黑场P5约0.03、R-B约-0.016、饱和度约0.31。"
        recipes[1]["recipe"]["shots"] = [
            {"idx": i + 1, "shot_scale": "FULL_BODY", "requires_back": False, "prose": f"全身展示{{CORE_PRODUCT}} 视角{i+1}"}
            for i in range(4)
        ]
        snap = _make_snapshot(recipes)
        res = po.orchestrate_payload({
            "sku_id": "SKU1004",
            "sku_name": "迪卡侬男女防风防水防水保暖棉衣棉服棉袄派克大衣NH900 男款-卡其灰-SH900 M",
            "cat_l3": "男装羽绒服",
            "props": {"颜色": "男款-卡其灰-SH900"},
            "slot_index": 1,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False, "logo_fact": "左胸白色刺绣字标与左臂圆形臂章（内侧含深色织带（截断括号测试"},
        })
        gp = res["grid_prompt"]
        self.assertNotIn("NH900", gp)
        self.assertNotIn("SH900", gp)
        self.assertNotIn("P95", gp)
        self.assertNotIn("R-B", gp)
        self.assertNotIn("截断括号测试", gp)
        self.assertIn("拉近至胸肩半身构图", gp)

    def test_season_hard_guard_and_vibe_compilation(self):
        recipes = [
            {
                "asset_uid": "recipe:rcp_winter_01",
                "recipe_id": "rcp_winter_01",
                "title": "冬季男装咖啡馆抓拍",
                "cat_l1": "运动户外",
                "cat_l2": "上衣类",
                "scene_category": "咖啡馆",
                "season_tag": "winter",
                "category_domain": "apparel_outerwear",
                "age_group": "adult",
                "subject_mode": "wearable_single",
                "gender": "male",
                "silhouette_fit": "loose_short",
                "collar_hood_required": "none",
                "has_back_pose": False,
                "style_cluster": "咖啡馆室内生活",
                "sensor_preset": "sunset_portra",
                "aesthetic_score": 9.0,
                "qa_pass_rate": 0.90,
                "effective_weight": 1.0,
                "recipe": {
                    "atmosphere_and_vibe": "窗框几何切割午后斜阳，玻璃冰美式杯折射浅暖光斑，人物骨相清爽松弛。",
                    "shots": [
                        {"idx": i + 1, "shot_scale": "FULL_BODY", "requires_back": False, "prose": f"男装冬季咖啡馆抓拍{i+1} {{CORE_PRODUCT}}"}
                        for i in range(4)
                    ],
                },
            },
            {
                "asset_uid": "recipe:rcp_summer_01",
                "recipe_id": "rcp_summer_01",
                "title": "夏季男装停车场抓拍",
                "cat_l1": "运动户外",
                "cat_l2": "上衣类",
                "scene_category": "停车场",
                "season_tag": "summer",
                "category_domain": "apparel_tops",
                "age_group": "adult",
                "subject_mode": "wearable_single",
                "gender": "male",
                "silhouette_fit": "any",
                "collar_hood_required": "none",
                "has_back_pose": False,
                "style_cluster": "街头潮酷广角",
                "sensor_preset": "clean_fuji",
                "aesthetic_score": 9.5,
                "qa_pass_rate": 0.95,
                "effective_weight": 1.2,
                "recipe": {
                    "atmosphere_and_vibe": "晴空蓝天硬光利落对比，清爽阳光洒在眉骨鼻梁间充满少年感。",
                    "shots": [
                        {"idx": i + 1, "shot_scale": "FULL_BODY", "requires_back": False, "prose": f"男装夏季街头抓拍{i+1} {{CORE_PRODUCT}}"}
                        for i in range(4)
                    ],
                },
            },
        ]
        snap = _make_snapshot(recipes)
        # 1) 冬季加厚男羽绒服绝不能选夏款短袖剧本(rcp_summer_01)，即使后者美学/QA分数更高
        res_win = po.orchestrate_payload({
            "sku_id": "SKU_W01",
            "sku_name": "冬季加厚男款连帽羽绒服 黑色",
            "cat_l3": "男装羽绒服",
            "slot_index": 1,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False},
        })
        self.assertEqual(res_win["recipe_id"], "rcp_winter_01")
        self.assertEqual(res_win["season_tag"], "winter")
        self.assertEqual(res_win["scene_category"], "咖啡馆")
        self.assertIn("高颜值好比例年轻东亚穿搭博主", res_win["grid_prompt"])
        self.assertIn("【现场生活氛围】窗框几何切割午后斜阳", res_win["grid_prompt"])
        self.assertIn("严禁生成任何乱码文字", res_win["grid_prompt"])
        self.assertNotIn("浅景深", res_win["grid_prompt"])
        self.assertNotIn("极度虚化", res_win["grid_prompt"])

        # 验证 preferred_recipe_uid 精确命中
        res_pref = po.orchestrate_payload({
            "sku_id": "SKU_PREF",
            "sku_name": "冬季加厚男款连帽羽绒服 黑色",
            "cat_l3": "男装羽绒服",
            "slot_index": 1,
            "preferred_recipe_uid": "recipe:rcp_summer_01",
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False},
        })
        self.assertEqual(res_pref["recipe_uid"], "recipe:rcp_summer_01")

        # 2) 夏季男士短袖跑步T恤绝不能选冬装剧本（包含带空格“跑步 T 恤”与 Core-T 命名）
        res_sum = po.orchestrate_payload({
            "sku_id": "SKU_S01",
            "sku_name": "On 昂跑 Core-T 男款 Core 系列跑步 T 恤 Olive 橄榄绿 M",
            "cat_l3": "跑步T恤",
            "slot_index": 1,
            "assets_index_path": str(snap),
            "multiview_meta": {"has_back": False},
        })
        self.assertEqual(res_sum["recipe_id"], "rcp_summer_01")
        self.assertEqual(res_sum["season_tag"], "summer")
        self.assertEqual(res_sum["scene_category"], "停车场")
        self.assertEqual(res_sum["sku_recipe_profile"]["target_season"], "summer")
        self.assertIn("手持咖啡杯、纸袋表面", res_sum["grid_prompt"])

        # 3) 验证带 SEO 尾词的春秋薄款冲锋衣与长袖男T恤正确识别为 spring_autumn
        p_sa1 = po.infer_sku_recipe_profile(
            "CAMEL骆驼春秋薄款外套男大码夹克加绒棉衣运动休闲防风防水单层冲锋衣",
            "", "运动户外", "户外服饰", "", {}, "upper_body", "wearable", "男", "young_adult", False, {}
        )
        p_sa2 = po.infer_sku_recipe_profile(
            "乔丹（QIAODAN）山神长袖男t恤2026秋冬季远红外保暖运动户外休闲打底衫上衣外套",
            "", "运动户外", "运动服饰", "", {}, "upper_body", "wearable", "男", "young_adult", False, {}
        )
        self.assertEqual(p_sa1["target_season"], "spring_autumn")
        self.assertEqual(p_sa2["target_season"], "spring_autumn")
        self.assertEqual(p_sa2["category_domain"], "apparel_tops")


if __name__ == "__main__":
    unittest.main()
