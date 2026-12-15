#!/usr/bin/env python3
"""prompt_orchestrator v6.0 实拍空镜四宫格 + 人物资产池混合编排单元测试。"""
from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))
import prompt_orchestrator as po


def _make_shots():
    return [
        {"shot_index": 1, "panel_pos": "左上", "shot_scale": "SEATED_MID", "framing": "靠窗坐姿中景", "camera_angle": "平视", "pose_and_hands": "身穿 {CORE_PRODUCT} 放松靠坐，左手插袋", "expression_and_gaze": "自然平视镜头", "background_slice": "咖啡馆白格窗", "requires_back": False, "front_fallback_pose": ""},
        {"shot_index": 2, "panel_pos": "右上", "shot_scale": "CHEST_HALF", "framing": "胸肩近景抓拍", "camera_angle": "微俯", "pose_and_hands": "身穿 {CORE_PRODUCT} 拉链拉至胸口微侧身", "expression_and_gaze": "淡定平视", "background_slice": "水泥走廊与射灯", "requires_back": False, "front_fallback_pose": ""},
        {"shot_index": 3, "panel_pos": "左下", "shot_scale": "FULL_BODY", "framing": "墙前立姿全身", "camera_angle": "平视", "pose_and_hands": "敞开身穿 {CORE_PRODUCT}，一手抚发一手拿手机", "expression_and_gaze": "自然松弛看镜头", "background_slice": "剥落泥墙与绿长椅", "requires_back": False, "front_fallback_pose": ""},
        {"shot_index": 4, "panel_pos": "右下", "shot_scale": "SEATED_SIDE", "framing": "窗边方桌侧颜", "camera_angle": "微俯", "pose_and_hands": "身穿 {CORE_PRODUCT} 坐于桌后望向窗外", "expression_and_gaze": "侧颜60度望窗外", "background_slice": "窗外居民楼与方桌", "requires_back": False, "front_fallback_pose": ""},
    ]


def _make_snapshot(td: Path) -> Path:
    snap = {
        "updated_at": 1700000000,
        "schema_version": "9.0.0",
        "poses": [],
        "env_sheets": [],
        "scene_recipes": [
            {
                "asset_uid": "recipe:rcp_m_cafe_1",
                "recipe_id": "rcp_m_cafe_1",
                "title": "冬季男咖啡馆实拍1",
                "category_domain": "apparel_outerwear",
                "presence_mode": "with_person",
                "age_group": "young_adult",
                "subject_mode": "solo",
                "gender": "male",
                "silhouette_fit": "short_loose",
                "collar_hood_required": "any",
                "has_back_pose": False,
                "style_cluster": "cafe_daily",
                "scene_category": "咖啡馆",
                "sensor_preset": "iphone_overcast",
                "season_tag": "winter",
                "aesthetic_score": 9,
                "qa_pass_rate": 0.95,
                "effective_weight": 1.0,
                "has_empty_scene": True,
                "empty_grid_path": "/tmp/empty_1/scene_grid.jpg",
                "empty_grid_url": "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_m_cafe_1/scene_grid.jpg",
                "empty_panel_paths": ["/tmp/empty_1/s1.jpg", "/tmp/empty_1/s2.jpg", "/tmp/empty_1/s3.jpg", "/tmp/empty_1/s4.jpg"],
                "empty_panel_urls": ["/u/1/s1.jpg", "/u/1/s2.jpg", "/u/1/s3.jpg", "/u/1/s4.jpg"],
                "recipe": {"shots": _make_shots(), "camera_and_optics": "手机28mm深景深", "lighting_and_contrast": "冷白窗光"},
            },
            {
                "asset_uid": "recipe:rcp_m_street_2",
                "recipe_id": "rcp_m_street_2",
                "title": "冬季男街头实拍2",
                "category_domain": "apparel_outerwear",
                "presence_mode": "with_person",
                "age_group": "young_adult",
                "subject_mode": "solo",
                "gender": "male",
                "silhouette_fit": "short_loose",
                "collar_hood_required": "any",
                "has_back_pose": False,
                "style_cluster": "urban_minimal",
                "scene_category": "街道",
                "sensor_preset": "clean_fuji",
                "season_tag": "winter",
                "aesthetic_score": 9,
                "qa_pass_rate": 0.94,
                "effective_weight": 1.0,
                "has_empty_scene": True,
                "empty_grid_path": "/tmp/empty_2/scene_grid.jpg",
                "empty_grid_url": "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_m_street_2/scene_grid.jpg",
                "empty_panel_paths": ["/tmp/empty_2/s1.jpg", "/tmp/empty_2/s2.jpg", "/tmp/empty_2/s3.jpg", "/tmp/empty_2/s4.jpg"],
                "empty_panel_urls": ["/u/2/s1.jpg", "/u/2/s2.jpg", "/u/2/s3.jpg", "/u/2/s4.jpg"],
                "recipe": {"shots": _make_shots(), "camera_and_optics": "手机28mm深景深", "lighting_and_contrast": "自然街光"},
            },
            {
                "asset_uid": "recipe:rcp_still_bag",
                "recipe_id": "rcp_still_bag",
                "title": "桌面静物无人实拍",
                "category_domain": "bags_accessories",
                "presence_mode": "no_person",
                "age_group": "all",
                "subject_mode": "flatlay",
                "gender": "none",
                "silhouette_fit": "tabletop",
                "collar_hood_required": "any",
                "has_back_pose": False,
                "style_cluster": "tabletop_clean",
                "scene_category": "商品平铺",
                "sensor_preset": "iphone_overcast",
                "season_tag": "all_season",
                "aesthetic_score": 9,
                "qa_pass_rate": 0.92,
                "effective_weight": 1.0,
                "has_empty_scene": True,
                "empty_grid_path": "/tmp/empty_still/scene_grid.jpg",
                "empty_grid_url": "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_still_bag/scene_grid.jpg",
                "empty_panel_paths": ["/tmp/empty_still/s1.jpg", "/tmp/empty_still/s2.jpg", "/tmp/empty_still/s3.jpg", "/tmp/empty_still/s4.jpg"],
                "empty_panel_urls": ["/u/still/s1.jpg", "/u/still/s2.jpg", "/u/still/s3.jpg", "/u/still/s4.jpg"],
                "recipe": {"shots": _make_shots(), "camera_and_optics": "手机平拍深景深", "lighting_and_contrast": "窗边散射光"},
            },
            {
                "asset_uid": "recipe:rcp_text_only_f",
                "recipe_id": "rcp_text_only_f",
                "title": "冬季女纯文本旧剧本",
                "category_domain": "apparel_outerwear",
                "presence_mode": "with_person",
                "age_group": "young_adult",
                "subject_mode": "solo",
                "gender": "female",
                "silhouette_fit": "short_loose",
                "collar_hood_required": "any",
                "has_back_pose": False,
                "style_cluster": "korean_casual",
                "scene_category": "公园",
                "sensor_preset": "iphone_overcast",
                "season_tag": "winter",
                "aesthetic_score": 9,
                "qa_pass_rate": 0.90,
                "effective_weight": 1.0,
                "has_empty_scene": False,
                "recipe": {"shots": _make_shots(), "camera_and_optics": "手机28mm", "lighting_and_contrast": "阴天光"},
            },
        ],
        "persona_cards": [
            {
                "asset_uid": "persona:MV-M-WIN-01",
                "title": "冬季清爽男1",
                "persona_mode": "multiview_16x9",
                "prompt_only": False,
                "gender": "男",
                "age_group": "young_adult",
                "season_tags": ["winter", "spring_autumn"],
                "style_clusters": ["cafe_daily", "urban_minimal"],
                "base_outfit_cn": "纯素深炭灰针织衫、黑阔腿裤、黑皮鞋",
                "file_path": "/tmp/p_m1.jpg",
                "file_url": "/api/jd/graphic/visual-assets/files/persona_card/MV-M-WIN-01.jpg",
                "usage_count": 0,
            },
            {
                "asset_uid": "persona:MV-M-WIN-02",
                "title": "冬季阳光男2",
                "persona_mode": "multiview_16x9",
                "prompt_only": False,
                "gender": "男",
                "age_group": "young_adult",
                "season_tags": ["winter", "spring_autumn"],
                "style_clusters": ["urban_minimal", "street_sport"],
                "base_outfit_cn": "纯素浅灰长袖、深灰长裤、米白板鞋",
                "file_path": "/tmp/p_m2.jpg",
                "file_url": "/api/jd/graphic/visual-assets/files/persona_card/MV-M-WIN-02.jpg",
                "usage_count": 0,
            },
            {
                "asset_uid": "persona:MV-M-SUM-01",
                "title": "夏季短袖男",
                "persona_mode": "multiview_16x9",
                "prompt_only": False,
                "gender": "男",
                "age_group": "young_adult",
                "season_tags": ["summer"],
                "style_clusters": ["street_sport"],
                "base_outfit_cn": "纯素白短袖T恤、藏青休闲裤",
                "file_path": "/tmp/p_msum.jpg",
                "file_url": "/api/jd/graphic/visual-assets/files/persona_card/MV-M-SUM-01.jpg",
                "usage_count": 0,
            },
            {
                "asset_uid": "persona:MV-F-WIN-01",
                "title": "冬季女博主",
                "persona_mode": "multiview_16x9",
                "prompt_only": False,
                "gender": "女",
                "age_group": "young_adult",
                "season_tags": ["winter"],
                "style_clusters": ["cafe_daily"],
                "base_outfit_cn": "纯素燕麦针织、深灰阔腿裤",
                "file_path": "/tmp/p_f1.jpg",
                "file_url": "/api/jd/graphic/visual-assets/files/persona_card/MV-F-WIN-01.jpg",
                "usage_count": 0,
            },
        ],
    }
    p = td / "scene_recipes_snapshot.json"
    p.write_text(json.dumps(snap, ensure_ascii=False), encoding="utf-8")
    return p


class HybridOrchestratorTest(unittest.TestCase):
    def test_hybrid_grid_3ref_and_double_dedup(self):
        with tempfile.TemporaryDirectory() as td:
            snap_path = _make_snapshot(Path(td))
            base_payload = {
                "sku_id": "10238628658787",
                "sku_name": "男士黑色排骨连帽羽绒外套冬季保暖",
                "cat_l1": "运动户外",
                "cat_l2": "户外服饰",
                "cat_l3": "羽绒服",
                "props": {"颜色": "黑色", "适用性别": "男"},
                "multiview_meta": {"has_back": False, "logo_fact": "左胸细小白色刺绣"},
                "slot_index": 1,
                "pipeline_mode": "hybrid_scene_grid",
                "use_visual_assets": True,
                "assets_index_path": str(snap_path),
            }
            res1 = po.orchestrate_payload(base_payload)
            self.assertEqual(res1["fusion_mode"], "hybrid-grid-3ref")
            self.assertIn(res1["selected_empty_grid_path"], ("/tmp/empty_1/scene_grid.jpg", "/tmp/empty_2/scene_grid.jpg"))
            self.assertEqual(len(res1["selected_empty_panel_paths"]), 4)
            self.assertEqual(len(res1["single_repair_prompts"]), 4)
            self.assertIn("@图片1", res1["grid_prompt"])
            self.assertIn("@图片2", res1["grid_prompt"])
            self.assertIn("@图片3", res1["grid_prompt"])
            # 冬季男装绝不能选女博主或纯夏季短袖男
            p1_uid = res1["selected_persona"]["asset_uid"]
            self.assertIn(p1_uid, ("persona:MV-M-WIN-01", "persona:MV-M-WIN-02"))

            # 槽位 2 传入槽位 1 已用 recipe_uid 与 persona_uid -> 必须同时换场景且换人
            payload2 = dict(base_payload)
            payload2["slot_index"] = 2
            payload2["sku_history"] = {
                "used_recipe_uids": [res1["recipe_uid"]],
                "used_persona_ids": [p1_uid],
            }
            res2 = po.orchestrate_payload(payload2)
            self.assertEqual(res2["fusion_mode"], "hybrid-grid-3ref")
            self.assertNotEqual(res2["recipe_uid"], res1["recipe_uid"])
            self.assertNotEqual(res2["selected_empty_grid_path"], res1["selected_empty_grid_path"])
            self.assertNotEqual(res2["selected_persona"]["asset_uid"], p1_uid)

    def test_no_person_scene_uses_2ref_without_persona(self):
        with tempfile.TemporaryDirectory() as td:
            snap_path = _make_snapshot(Path(td))
            res = po.orchestrate_payload({
                "sku_id": "999001",
                "sku_name": "户外轻量化防水双肩背包运动包",
                "cat_l1": "运动户外",
                "cat_l2": "户外背包",
                "cat_l3": "登山包",
                "props": {"颜色": "黑色"},
                "slot_index": 1,
                "pipeline_mode": "hybrid_scene_grid",
                "use_visual_assets": True,
                "assets_index_path": str(snap_path),
            })
            self.assertEqual(res["fusion_mode"], "hybrid-grid-2ref")
            self.assertIsNone(res.get("selected_persona"))
            self.assertNotIn("@图片3", res["grid_prompt"])
            self.assertEqual(len(res["single_repair_prompts"]), 4)

    def test_text_only_recipe_falls_back_cleanly_to_1ref(self):
        with tempfile.TemporaryDirectory() as td:
            snap_path = _make_snapshot(Path(td))
            res = po.orchestrate_payload({
                "sku_id": "999002",
                "sku_name": "女款冬季加厚防风连帽羽绒外套",
                "cat_l1": "运动户外",
                "cat_l2": "户外服饰",
                "cat_l3": "女羽绒服",
                "props": {"颜色": "粉色", "适用性别": "女"},
                "slot_index": 1,
                "pipeline_mode": "hybrid_scene_grid",
                "use_visual_assets": True,
                "assets_index_path": str(snap_path),
            })
            # 女冬剧本无空镜 -> 优雅回落 recipe-grid-1ref 绝不报错
            self.assertEqual(res["fusion_mode"], "recipe-grid-1ref")
            self.assertEqual(res["recipe_uid"], "recipe:rcp_text_only_f")

    def test_unisex_empty_scene_cross_gender_with_posture_adaptation(self):
        with tempfile.TemporaryDirectory() as td:
            snap_path = _make_snapshot(Path(td))
            snap = json.loads(snap_path.read_text(encoding="utf-8"))
            # 将空镜剧本设为无性别通用（gender=unisex，保留原动作气质偏好 pose_gender_affinity=male）
            snap["scene_recipes"][0]["gender"] = "unisex"
            snap["scene_recipes"][0]["pose_gender_affinity"] = "male"
            snap_path.write_text(json.dumps(snap, ensure_ascii=False), encoding="utf-8")

            res = po.orchestrate_payload({
                "sku_id": "999003",
                "sku_name": "女款冬季加厚防风连帽羽绒外套",
                "cat_l1": "运动户外",
                "cat_l2": "户外服饰",
                "cat_l3": "女羽绒服",
                "props": {"颜色": "粉色", "适用性别": "女"},
                "slot_index": 1,
                "pipeline_mode": "hybrid_scene_grid",
                "use_visual_assets": True,
                "assets_index_path": str(snap_path),
            })
            # 女装无缝复用无性别通用空镜，配对女素人并注入女性自然体态适配指令
            self.assertEqual(res["fusion_mode"], "hybrid-grid-3ref")
            self.assertEqual(res["recipe_uid"], "recipe:rcp_m_cafe_1")
            self.assertEqual(res["selected_persona"]["asset_uid"], "persona:MV-F-WIN-01")
            self.assertIn("本组主角为女性素人", res["grid_prompt"])


if __name__ == "__main__":
    unittest.main()
