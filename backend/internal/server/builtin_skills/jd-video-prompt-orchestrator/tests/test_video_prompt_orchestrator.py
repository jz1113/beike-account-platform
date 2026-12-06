import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "scripts"))
import video_prompt_orchestrator as vpo  # noqa: E402


class VideoPromptOrchestratorTest(unittest.TestCase):
    def test_orchestrate_respects_no_back_and_safe_zone_and_history(self):
        payload = {
            "sku_fact_anchor": {
                "sku_id": "10088990011",
                "sku_name": "户外男士三合一防风冲锋衣 黑色",
                "cat_l1": "运动户外",
                "cat_l2": "户外服饰",
                "cat_l3": "冲锋衣裤",
            },
            "multiview_meta": {
                "has_back": False,
                "logo_fact": "左胸白色刺绣小标，纯素面无大印花",
                "summary": "黑色立领防风冲锋衣，正+45度斜侧两视角",
            },
            "slot_index": 2,
            "audio_mode": "voiceover",
            "sku_history": {
                "used_persona_ids": ["p-male-1"],
                "used_env_groups": ["grp-city-1"],
            },
            "visual_assets_snapshot": {
                "personaCards": [
                    {"assetUid": "p-male-1", "title": "男生1", "gender": "male", "ageGroup": "youth", "promptAnchor": "旧男生"},
                    {"assetUid": "p-male-2", "title": "男生2", "gender": "male", "ageGroup": "adult", "promptAnchor": "28岁东亚男士"},
                ],
                "envSheets": [
                    {"assetUid": "e1", "sceneGroupId": "grp-city-1", "spaceType": "城市街景", "title": "老街"},
                    {"assetUid": "e2", "sceneGroupId": "grp-park-2", "spaceType": "公园步道", "title": "冬季石阶步道", "greenFoliageRatio": 0.1},
                ],
            },
            "month": 12,
        }
        out = vpo.orchestrate(payload)
        self.assertEqual(out["status"], "OK")
        self.assertEqual(out["body_zone"], "upper_body")
        self.assertEqual(out["selected_persona"]["asset_uid"], "p-male-2")
        self.assertEqual(out["selected_env"]["scene_group_id"], "grp-park-2")
        self.assertEqual(out["duration_sec"], 15)
        self.assertFalse(out["enhance_prompt"])
        self.assertIn("18%～76%", out["stage1_keyframe_plan"]["prompt"])
        self.assertIn("严禁 180 度转身露背", out["magi2_timeline_prompt"])
        self.assertIn("严禁张嘴说话", out["magi2_timeline_prompt"])

        chk = vpo.check_timeline({
            "magi2_timeline_prompt": out["magi2_timeline_prompt"],
            "multiview_meta": payload["multiview_meta"],
            "audio_mode": "voiceover",
        })
        self.assertTrue(chk["passed"], chk)

    def test_check_timeline_blocks_missing_back_turn(self):
        chk = vpo.check_timeline({
            "magi2_timeline_prompt": "[0.0s-3.5s] 展示 [3.5s-10.0s] 180度转身展示后背 [10.0s-15.0s] 结束 严禁字幕",
            "multiview_meta": {"has_back": False},
            "audio_mode": "voiceover",
        })
        self.assertFalse(chk["passed"])
        self.assertTrue(any("has_back=false" in e for e in chk["errors"]))

    def test_select_env_sheet_filters_by_body_zone(self):
        snap = {
            "envSheets": [
                {
                    "assetUid": "e-desk",
                    "sceneGroupId": "grp-desk",
                    "productMode": "object",
                    "spaceType": "室内桌面",
                    "title": "书桌微距台面",
                    "isDeskMacro": True,
                },
                {
                    "assetUid": "e-street",
                    "sceneGroupId": "grp-street",
                    "productMode": "wearable",
                    "spaceType": "城市街景",
                    "title": "户外马路远景石阶",
                    "greenFoliageRatio": 0.1,
                },
            ]
        }
        # 穿戴类严禁落入桌面微距
        wear_env = vpo._select_env_sheet(snap, "upper_body", [], "sku-1", 1, 12)
        self.assertEqual(wear_env["asset_uid"], "e-street")
        # 器物类严禁落入远景马路
        obj_env = vpo._select_env_sheet(snap, "object", [], "sku-1", 1, 12)
        self.assertEqual(obj_env["asset_uid"], "e-desk")

        # 若快照只有不兼容空镜，应回落到安全默认空镜而非硬选不兼容空镜
        only_desk = {"envSheets": [snap["envSheets"][0]]}
        wear_fb = vpo._select_env_sheet(only_desk, "upper_body", [], "sku-2", 2, 12)
        self.assertEqual(wear_fb["asset_uid"], "")
        self.assertEqual(wear_fb["scene_group_id"], "fallback-street-2")

        only_street = {"envSheets": [snap["envSheets"][1]]}
        obj_fb = vpo._select_env_sheet(only_street, "object", [], "sku-2", 3, 12)
        self.assertEqual(obj_fb["asset_uid"], "")
        self.assertEqual(obj_fb["scene_group_id"], "fallback-desk-3")

    def test_select_persona_default_pool_size_and_rotation(self):
        self.assertGreaterEqual(len(vpo.DEFAULT_EAST_ASIAN_PERSONAS["male"]), 6)
        self.assertGreaterEqual(len(vpo.DEFAULT_EAST_ASIAN_PERSONAS["female"]), 6)
        for gender in ("male", "female"):
            anchors = [p["prompt_anchor"] for p in vpo.DEFAULT_EAST_ASIAN_PERSONAS[gender]]
            self.assertEqual(len(set(anchors)), len(anchors))
            picked_uids = [
                vpo._select_persona({}, gender, [], "sku-rotate-99", slot)["asset_uid"]
                for slot in range(1, 6)
            ]
            self.assertEqual(len(set(picked_uids)), 5)
            # 验证排除已用 ID
            p_next = vpo._select_persona({}, gender, [picked_uids[0]], "sku-rotate-99", 1)
            self.assertNotEqual(p_next["asset_uid"], picked_uids[0])

    def test_crewneck_pullover_avoids_stand_collar_and_zipper_sound(self):
        crew = vpo.orchestrate({
            "sku_fact_anchor": {
                "sku_id": "SKU-CREW-1",
                "sku_name": "户外男士纯棉圆领套头卫衣",
                "cat_l3": "卫衣/套头衫",
            },
            "multiview_meta": {"has_back": False, "summary": "纯黑圆领套头长袖卫衣"},
            "slot_index": 1,
        })
        self.assertNotIn("立领", crew["magi2_timeline_prompt"])
        self.assertNotIn("拉链", crew["magi2_timeline_prompt"])

        jacket = vpo.orchestrate({
            "sku_fact_anchor": {
                "sku_id": "SKU-JACKET-1",
                "sku_name": "户外男士立领拉链冲锋衣",
                "cat_l3": "冲锋衣裤",
            },
            "multiview_meta": {"has_back": False, "summary": "黑色立领防风拉链冲锋衣"},
            "slot_index": 1,
        })
        self.assertIn("拉链", jacket["magi2_timeline_prompt"])


if __name__ == "__main__":
    unittest.main()
