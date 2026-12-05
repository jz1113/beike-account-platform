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


if __name__ == "__main__":
    unittest.main()
