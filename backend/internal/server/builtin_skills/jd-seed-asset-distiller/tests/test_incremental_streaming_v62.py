#!/usr/bin/env python3
"""v6.2.0 极简纯图与「边生成边回传」增量微批只追加不变量单元测试。"""

import hashlib
import json
import sys
import tempfile
import unittest
from pathlib import Path

from PIL import Image, ImageDraw

SCRIPTS_DIR = Path(__file__).resolve().parents[1] / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import dynamic_distiller as dd  # noqa: E402


def _make_scene_photo(path: Path, sky_rgb: tuple[int, int, int], ground_rgb: tuple[int, int, int]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    im = Image.new("RGB", (600, 800), sky_rgb)
    dr = ImageDraw.Draw(im)
    dr.rectangle((0, 420, 600, 800), fill=ground_rgb)
    dr.rectangle((220, 260, 380, 600), fill=(95, 90, 82))
    im.save(path, format="JPEG", quality=92)


def _sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _build_post(
    *,
    cate3: str,
    post_id: str,
    post_order: int,
    product_mode: str,
    body_zone: str,
    gender: str,
    age_group: str,
    img_paths: list[Path],
    main_hex: str,
    lighting_tag: str,
) -> dict:
    is_obj = product_mode == "object"
    imgs = []
    for idx, p in enumerate(img_paths, 1):
        imgs.append({
            "path": str(p),
            "index": idx,
            "width": 600,
            "height": 800,
            "ratio": 0.75,
            "sharpness": 850.0,
            "mean_luma": 122.0,
            "warmth": 4.0,
            "has_pose": (not is_obj),
            "face_count": (0 if is_obj else 1),
            "is_hand_near_face": False,
            "person_area_ratio": 0.22,
            "meaningful_text_count": 0,
            "joints": ({} if is_obj else {
                "head_joint": {"confidence": 0.9, "x": 0.5, "y": 0.25},
                "neck_1_joint": {"confidence": 0.9, "x": 0.5, "y": 0.35},
                "left_shoulder_1_joint": {"confidence": 0.85, "x": 0.62, "y": 0.37},
                "right_shoulder_1_joint": {"confidence": 0.85, "x": 0.38, "y": 0.37},
                "left_foot_joint": {"confidence": 0.8, "x": 0.56, "y": 0.84},
                "right_foot_joint": {"confidence": 0.8, "x": 0.44, "y": 0.84},
            }),
            "colors": {
                "bg_upper": "#C8CCC6",
                "bg_side": "#A6ACA5",
                "upper_garment": main_hex,
                "lower_garment": (main_hex if body_zone == "lower_body" else "#2F353B"),
                "footwear": "#D8D6D1",
                "center": main_hex,
                "bg_lower": "#8E8A84",
            },
            "slot": ("DETAIL_POV" if is_obj else "FULL_BODY"),
            "shot_scale": ("OBJ_HERO" if is_obj else "FULL_BODY"),
            "lighting_tag": lighting_tag,
            "is_indoor": False,
            "has_seating": False,
            "style_kind": ("flatlay_still" if is_obj else "human_body"),
            "scene_tags": (["outdoor", "style:flatlay_surface"] if is_obj else ["outdoor", "daily_scene"]),
        })
    return {
        "post_id": post_id,
        "post_uid": f"{cate3}/在产类目/{post_id}",
        "post_order": post_order,
        "dir": str(img_paths[0].parent),
        "tier": "在产类目",
        "cate3": cate3,
        "product_mode": product_mode,
        "body_zone": body_zone,
        "gender": gender,
        "age_group": age_group,
        "images": imgs,
    }


class IncrementalStreamingV62Test(unittest.TestCase):
    def test_three_micro_batches_append_only_preserve_existing_files_and_ids(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            in_dir = root / "input"
            out_dir = root / "out"
            in_cache = in_dir / ".distill_cache"
            in_cache.mkdir(parents=True, exist_ok=True)
            out_dir.mkdir(parents=True, exist_ok=True)

            # 构造 3 个待洗微批类目（冲锋衣裤 穿戴、户外照明 静物、运动长裤 下装穿戴）
            p1_imgs = [in_dir / "冲锋衣裤" / f"p101-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p1_imgs):
                _make_scene_photo(p, (120, 165, 215), (72 + i * 3, 132, 68))

            p2_imgs = [in_dir / "户外照明" / f"p201-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p2_imgs):
                _make_scene_photo(p, (115, 160, 205), (80 + i * 3, 138, 72))

            p3_imgs = [in_dir / "运动长裤" / f"p301-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p3_imgs):
                _make_scene_photo(p, (130, 170, 220), (76 + i * 3, 135, 70))

            posts_cache = [
                _build_post(
                    cate3="冲锋衣裤", post_id="p101", post_order=1, product_mode="wearable",
                    body_zone="upper_body", gender="male", age_group="young_adult",
                    img_paths=p1_imgs, main_hex="#2A2E34", lighting_tag="overcast_day",
                ),
                _build_post(
                    cate3="户外照明", post_id="p201", post_order=1, product_mode="object",
                    body_zone="object", gender="none", age_group="all",
                    img_paths=p2_imgs, main_hex="#C84B31", lighting_tag="forest_shade",
                ),
                _build_post(
                    cate3="运动长裤", post_id="p301", post_order=1, product_mode="wearable",
                    body_zone="lower_body", gender="female", age_group="young_adult",
                    img_paths=p3_imgs, main_hex="#5B7888", lighting_tag="golden_side",
                ),
            ]
            (in_cache / "v40_scanned_posts_curated_quota.json").write_text(
                json.dumps(posts_cache, ensure_ascii=False, indent=2),
                encoding="utf-8",
            )

            def run_batch(cat: str) -> dict:
                for st in ("gen", "analyze", "colors", "rules"):
                    dd.run_dynamic_distill(
                        input_dir=in_dir,
                        out_dir=out_dir,
                        categories=[cat],
                        step=st,
                        dry_run=True,
                        scan_preset="curated",
                        concurrency=4,
                    )
                return dd.validate_dynamic_pack(out_dir)

            # -------- 批次 1：冲锋衣裤 --------
            val1 = run_batch("冲锋衣裤")
            self.assertEqual(val1["status"], "PASS", val1.get("errors"))
            self.assertEqual(val1["pose_count"], 4)
            self.assertEqual(val1["env_count"], 4)
            self.assertEqual(
                sorted(p.name for p in (out_dir / "动作" / "人物全身").iterdir() if p.is_file()),
                ["全身1.jpg", "全身2.jpg", "全身3.jpg", "全身4.jpg"],
            )
            self.assertEqual(
                sorted(p.name for p in (out_dir / "场景" / "室外" / "人物空间").iterdir() if p.is_file()),
                ["外景1-1.jpg", "外景1-2.jpg", "外景1-3.jpg", "外景1-4.jpg"],
            )
            b1_pose_hashes = {
                p.relative_to(out_dir / "动作").as_posix(): _sha256(p)
                for p in (out_dir / "动作").rglob("*.jpg")
                if p.is_file()
            }
            b1_env_hashes = {
                p.relative_to(out_dir / "场景").as_posix(): _sha256(p)
                for p in (out_dir / "场景").rglob("*.jpg")
                if p.is_file()
            }
            b1_color_count = val1["color_harmony_count"]
            b1_persona_count = val1["persona_cards_count"]

            # 确认 deferred manifest 已被批次 1 analyze 消费清理
            def_mf1 = dd._load_deferred_vlm_manifest(out_dir / ".distill_cache")
            self.assertEqual(def_mf1.get("poses"), {})

            # -------- 批次 2：户外照明（静物） --------
            val2 = run_batch("户外照明")
            self.assertEqual(val2["status"], "PASS", val2.get("errors"))
            self.assertEqual(val2["pose_count"], 8)
            self.assertEqual(val2["env_count"], 8)
            # 批次 1 全部图字节原位不动
            for rel, sha in b1_pose_hashes.items():
                self.assertEqual(_sha256(out_dir / "动作" / rel), sha)
            for rel, sha in b1_env_hashes.items():
                self.assertEqual(_sha256(out_dir / "场景" / rel), sha)
            # 批次 2 新增静物只追加到 静物构图/户外照明 与 室外/桌面台面
            for fn in ("户外照明_静物1.jpg", "户外照明_静物2.jpg", "户外照明_静物3.jpg", "户外照明_静物4.jpg"):
                self.assertTrue((out_dir / "动作" / "静物构图" / "户外照明" / fn).is_file())
            for fn in ("外桌1-1.jpg", "外桌1-2.jpg", "外桌1-3.jpg", "外桌1-4.jpg"):
                self.assertTrue((out_dir / "场景" / "室外" / "桌面台面" / fn).is_file())
            self.assertGreaterEqual(val2["color_harmony_count"], b1_color_count)
            self.assertEqual(dd._load_deferred_vlm_manifest(out_dir / ".distill_cache").get("poses"), {})

            b2_pose_hashes = {
                p.relative_to(out_dir / "动作").as_posix(): _sha256(p)
                for p in (out_dir / "动作").rglob("*.jpg")
                if p.is_file()
            }
            b2_env_hashes = {
                p.relative_to(out_dir / "场景").as_posix(): _sha256(p)
                for p in (out_dir / "场景").rglob("*.jpg")
                if p.is_file()
            }
            b2_color_hashes = {p.name: _sha256(p) for p in (out_dir / "色卡").iterdir() if p.is_file()}

            # -------- 批次 3：运动长裤（穿戴下装） --------
            val3 = run_batch("运动长裤")
            self.assertEqual(val3["status"], "PASS", val3.get("errors"))
            self.assertEqual(val3["pose_count"], 12)
            self.assertEqual(val3["env_count"], 12)
            self.assertEqual(val3["scene_group_count"], 3)
            # 前两批动作/场景/色卡全部原位保留零改名零覆盖
            for rel, sha in b2_pose_hashes.items():
                self.assertEqual(_sha256(out_dir / "动作" / rel), sha)
            for rel, sha in b2_env_hashes.items():
                self.assertEqual(_sha256(out_dir / "场景" / rel), sha)
            for fn, sha in b2_color_hashes.items():
                self.assertEqual(_sha256(out_dir / "色卡" / fn), sha)
            for fn in ("全身5.jpg", "全身6.jpg", "全身7.jpg", "全身8.jpg"):
                self.assertTrue((out_dir / "动作" / "人物全身" / fn).is_file())
            for fn in ("外景2-1.jpg", "外景2-2.jpg", "外景2-3.jpg", "外景2-4.jpg"):
                self.assertTrue((out_dir / "场景" / "室外" / "人物空间" / fn).is_file())

            # 人设只增不重排，色卡与规则均有效
            self.assertGreaterEqual(val3["persona_cards_count"], b1_persona_count)
            self.assertEqual(val3["lighting_rules_count"], 3)
            # 媒体文件夹禁止散落 json；色卡保持无子目录
            for media_dir in (out_dir / "动作", out_dir / "场景", out_dir / "色卡"):
                self.assertEqual(list(media_dir.rglob("*.json")), [])
            self.assertEqual([c for c in (out_dir / "色卡").iterdir() if c.is_dir()], [])


if __name__ == "__main__":
    unittest.main(verbosity=2)
