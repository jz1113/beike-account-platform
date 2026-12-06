#!/usr/bin/env python3
"""v6.3 / v7.0 单卡极速优化与多卡分片 merge-packs 单元测试。"""

import hashlib
import io
import json
import shutil
import sys
import tempfile
import threading
import time
import unittest
import unittest.mock
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw

SCRIPTS_DIR = Path(__file__).resolve().parents[1] / "scripts"
SERVER_DIR = SCRIPTS_DIR / "pro6000_server"
for p in (SCRIPTS_DIR, SERVER_DIR):
    if str(p) not in sys.path:
        sys.path.insert(0, str(p))

import distiller_tool  # noqa: E402
import dynamic_distiller as dd  # noqa: E402
import fast_vision_server as fvs  # noqa: E402
import tos_fast_relay  # noqa: E402
import v4_common  # noqa: E402


def _sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _make_photo(path: Path, sky_rgb: tuple[int, int, int], ground_rgb: tuple[int, int, int]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    im = Image.new("RGB", (600, 800), sky_rgb)
    dr = ImageDraw.Draw(im)
    dr.rectangle((0, 420, 600, 800), fill=ground_rgb)
    for x in range(20, 580, 40):
        dr.line((x, 420, x + 15, 790), fill=(40, 60, 40), width=3)
    dr.rectangle((220, 260, 380, 600), fill=(95, 90, 82))
    im.save(path, format="JPEG", quality=92)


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


def _dryrun_build_pack(root_in: Path, root_out: Path, posts: list[dict], cats: list[str]) -> dict:
    in_cache = root_in / ".distill_cache"
    in_cache.mkdir(parents=True, exist_ok=True)
    root_out.mkdir(parents=True, exist_ok=True)
    (in_cache / "v40_scanned_posts_curated_quota.json").write_text(
        json.dumps(posts, ensure_ascii=False, indent=2), encoding="utf-8",
    )
    for st in ("gen", "analyze", "colors", "rules"):
        dd.run_dynamic_distill(
            input_dir=root_in,
            out_dir=root_out,
            categories=cats,
            step=st,
            dry_run=True,
            scan_preset="curated",
            concurrency=4,
        )
    return dd.validate_dynamic_pack(root_out)


class SpeedupAndMultigpuV63Test(unittest.TestCase):
    def test_precheck_bokeh_and_env_purity_image_or_bytes(self) -> None:
        # 1) 纯虚化散景糊底直接命中 1ms 拦截
        rgb_blur = np.full((1024, 768, 3), 140, dtype=np.uint8)
        mask = np.zeros((1024, 768), dtype=np.uint8)
        mask[300:750, 260:510] = 255  # 约 25% 前景遮挡，75% 为纯平糊背景
        ok_b, reason_b = fvs._precheck_unmasked_env_bokeh(rgb_blur, mask, "overcast_day")
        self.assertFalse(ok_b)
        self.assertIn("precheck_pure_bokeh_bg", reason_b)

        # 2) 正常带纹理地面/天空背景放行（地平线置于 y=380 避免触发 1/2 拼图横缝门禁，且含随机自然纹理）
        rng = np.random.default_rng(7)
        rgb_clear = np.full((1024, 768, 3), 180, dtype=np.uint8)
        sky_noise = rng.integers(-12, 13, size=(380, 768, 3), dtype=np.int16)
        rgb_clear[:380, :, :] = np.clip(rgb_clear[:380, :, :].astype(np.int16) + sky_noise, 0, 255).astype(np.uint8)
        rgb_clear[380:, :, :] = 95
        noise = rng.integers(-35, 36, size=(644, 768, 3), dtype=np.int16)
        rgb_clear[380:, :, :] = np.clip(rgb_clear[380:, :, :].astype(np.int16) + noise, 0, 255).astype(np.uint8)
        ok_c, reason_c = fvs._precheck_unmasked_env_bokeh(rgb_clear, mask, "overcast_day")
        self.assertTrue(ok_c, reason_c)

        # 3) check_env_sheet_purity 同时支持 PIL.Image 与 bytes（避免重复 JPEG 编解码）
        im = Image.fromarray(rgb_clear, mode="RGB")
        ok_im, r_im = fvs.check_env_sheet_purity(im, expect_indoor=False, lighting_tag="overcast_day")
        buf = io.BytesIO()
        im.save(buf, format="JPEG", quality=95)
        ok_by, r_by = fvs.check_env_sheet_purity(buf.getvalue(), expect_indoor=False, lighting_tag="overcast_day")
        self.assertTrue(ok_im, r_im)
        self.assertTrue(ok_by, r_by)

    def test_dual_edit_pool_load_balance_and_406_fast_fail(self) -> None:
        # 生成合法 768x1024 测试返回值 JPEG
        valid_im = Image.new("RGB", (768, 1024), (110, 145, 180))
        buf = io.BytesIO()
        valid_im.save(buf, format="JPEG", quality=90)
        valid_jpg = buf.getvalue()

        counts = {"p1": 0, "p2": 0, "406_hits": 0}
        seen_modes: list[str] = []
        lock = threading.Lock()

        class _MockHandler(BaseHTTPRequestHandler):
            server_key = ""

            def log_message(self, format: str, *args: object) -> None:
                return

            def do_POST(self) -> None:
                length = int(self.headers.get("Content-Length") or 0)
                body = self.rfile.read(length)
                if b"TRIGGER_406" in body:
                    with lock:
                        counts["406_hits"] += 1
                    self.send_response(406)
                    self.send_header("Content-Type", "application/json")
                    msg = json.dumps({"detail": "UNRECOVERABLE_ASSET: precheck_pure_bokeh_bg"}).encode("utf-8")
                    self.send_header("Content-Length", str(len(msg)))
                    self.end_headers()
                    self.wfile.write(msg)
                    return

                time.sleep(0.05)  # 拉开在途并发，触发 DualEditPool least-inflight 均衡分发
                with lock:
                    counts[self.server_key] += 1
                    if b"env_edit" in body:
                        seen_modes.append("env_edit")
                self.send_response(200)
                self.send_header("Content-Type", "image/jpeg")
                self.send_header("Content-Length", str(len(valid_jpg)))
                self.end_headers()
                self.wfile.write(valid_jpg)

        class _H1(_MockHandler):
            server_key = "p1"

        class _H2(_MockHandler):
            server_key = "p2"

        s1 = ThreadingHTTPServer(("127.0.0.1", 0), _H1)
        s2 = ThreadingHTTPServer(("127.0.0.1", 0), _H2)
        t1 = threading.Thread(target=s1.serve_forever, daemon=True)
        t2 = threading.Thread(target=s2.serve_forever, daemon=True)
        t1.start()
        t2.start()

        try:
            with tempfile.TemporaryDirectory() as td:
                ref_img = Path(td) / "ref.jpg"
                _make_photo(ref_img, (120, 160, 210), (70, 120, 70))

                u1 = f"http://127.0.0.1:{s1.server_port}"
                u2 = f"http://127.0.0.1:{s2.server_port}"
                pool = v4_common.DualEditPool(
                    h3_url=f"{u1},{u2}",
                    co_url="",
                    h3_max_inflight=4,
                    co_is_fast_vision=False,
                )

                def _call_one(idx: int) -> tuple[bytes, str]:
                    return pool.edit(
                        f"normal job {idx}",
                        [ref_img],
                        bridge_mode="env_edit",
                        extra_fields={"mode": "env_edit", "lighting_tag": "overcast_day", "skip_vlm": "1"},
                    )

                with ThreadPoolExecutor(max_workers=6) as ex:
                    results = list(ex.map(_call_one, range(8)))
                self.assertEqual(len(results), 8)
                self.assertTrue(all(eng == "minimax-h3-5090(4k)" for _, eng in results))
                self.assertGreater(counts["p1"], 0)
                self.assertGreater(counts["p2"], 0)
                self.assertEqual(counts["p1"] + counts["p2"], 8)
                self.assertEqual(len(seen_modes), 8)

                # co_url 带了第二条 fast_vision 实例时也应自动并入负载均衡，并走 406 零重试快败
                pool_406 = v4_common.DualEditPool(
                    h3_url=u1,
                    co_url=u2,
                    h3_max_inflight=4,
                    co_is_fast_vision=True,
                )
                with self.assertRaises(RuntimeError) as ctx:
                    pool_406.edit("TRIGGER_406 please", [ref_img], prefer_h3=True)
                self.assertIn("UNRECOVERABLE_ASSET", str(ctx.exception))
                self.assertEqual(counts["406_hits"], 1)
        finally:
            s1.shutdown()
            s2.shutdown()
            s1.server_close()
            s2.server_close()

    def test_concurrent_jobs_fast_skip_406_and_retry_transient_503(self) -> None:
        attempts: dict[str, int] = {"bad_406": 0, "flaky_503": 0, "ok": 0}
        lock = threading.Lock()

        def _worker(job: dict) -> dict:
            jid = job["id"]
            with lock:
                attempts[jid] += 1
                cur = attempts[jid]
            if jid == "bad_406":
                raise RuntimeError("UNRECOVERABLE_ASSET (HTTP 406): precheck_pure_bokeh_bg")
            if jid == "flaky_503" and cur == 1:
                raise RuntimeError("HTTP Error 503: Service Unavailable")
            return {"id": jid, "ok": True}

        with tempfile.TemporaryDirectory() as td:
            res = dd._run_concurrent_jobs_with_retry(
                "unit_retry_test",
                [{"id": "ok"}, {"id": "bad_406"}, {"id": "flaky_503"}],
                _worker,
                concurrency=3,
                failed_log_path=Path(td) / "failed_jobs.jsonl",
                dry_run=False,
            )
        self.assertEqual({r["id"] for r in res}, {"ok", "flaky_503"})
        self.assertEqual(attempts["ok"], 1)
        self.assertEqual(attempts["bad_406"], 1)  # 406 不可恢复废片绝不进入尾部兜底重试
        self.assertEqual(attempts["flaky_503"], 2)  # 503 瞬断成功恢复

    def test_merge_dynamic_packs_v7_and_v62_idempotent(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            # 准备 1 个主库（先单类目冲锋衣裤）+ 2 个并行分片（分片1：户外照明静物，分片2：运动长裤穿戴）
            base_in, base_out = root / "base_in", root / "base_out"
            sh1_in, sh1_out = root / "sh1_in", root / "sh1_out"
            sh2_in, sh2_out = root / "sh2_in", root / "sh2_out"

            p_base = [base_in / "冲锋衣裤" / f"p1-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p_base):
                _make_photo(p, (120, 165, 215), (70 + i * 4, 130, 68))
            p_sh1 = [sh1_in / "户外照明" / f"p2-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p_sh1):
                _make_photo(p, (112, 156, 202), (48, 128, 52))
            p_sh2 = [sh2_in / "运动长裤" / f"p3-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(p_sh2):
                _make_photo(p, (235, 190, 120), (195, 135, 75))

            v_base = _dryrun_build_pack(
                base_in, base_out,
                [_build_post(
                    cate3="冲锋衣裤", post_id="p1", post_order=1, product_mode="wearable",
                    body_zone="upper_body", gender="male", age_group="young_adult",
                    img_paths=p_base, main_hex="#2A2E34", lighting_tag="overcast_day",
                )],
                ["冲锋衣裤"],
            )
            self.assertEqual(v_base["status"], "PASS", v_base.get("errors"))

            v_s1 = _dryrun_build_pack(
                sh1_in, sh1_out,
                [_build_post(
                    cate3="户外照明", post_id="p2", post_order=1, product_mode="object",
                    body_zone="object", gender="none", age_group="all",
                    img_paths=p_sh1, main_hex="#C84B31", lighting_tag="forest_shade",
                )],
                ["户外照明"],
            )
            self.assertEqual(v_s1["status"], "PASS", v_s1.get("errors"))

            v_s2 = _dryrun_build_pack(
                sh2_in, sh2_out,
                [_build_post(
                    cate3="运动长裤", post_id="p3", post_order=1, product_mode="wearable",
                    body_zone="lower_body", gender="female", age_group="young_adult",
                    img_paths=p_sh2, main_hex="#5B7888", lighting_tag="golden_side",
                )],
                ["运动长裤"],
            )
            self.assertEqual(v_s2["status"], "PASS", v_s2.get("errors"))

            # 让 dry_run 生成的每个线稿带有唯一姿态编号微特征（模拟真 GPU 洗出的不同姿态避免 dryrun 同模板像素碰撞）
            for pack_idx, pack_p in enumerate((base_out, sh1_out, sh2_out), 1):
                for fp_idx, jpg_p in enumerate(sorted((pack_p / "动作").rglob("*.jpg")), 1):
                    with Image.open(jpg_p) as rim:
                        cim = rim.convert("RGB")
                        cdr = ImageDraw.Draw(cim)
                        cdr.line((120, 120 + fp_idx * 12, 260 + pack_idx * 15, 280), fill=(24, 24, 24), width=4)
                        cim.save(jpg_p, format="JPEG", quality=92)

            # 记录合并前 base_out 所有原图 SHA-256，必须原位零改动
            orig_pose_hashes = {
                p.relative_to(base_out / "动作").as_posix(): _sha256(p)
                for p in (base_out / "动作").rglob("*.jpg")
                if p.is_file()
            }
            orig_env_hashes = {
                p.relative_to(base_out / "场景").as_posix(): _sha256(p)
                for p in (base_out / "场景").rglob("*.jpg")
                if p.is_file()
            }

            # a) 测试 v7.0 主库通过 CLI 入口 merge-packs 合并 2 个分片
            with unittest.mock.patch.object(
                sys,
                "argv",
                [
                    "distiller_tool.py",
                    "merge-packs",
                    "--target-dir", str(base_out),
                    "--shard-dirs", f"{sh1_out},{sh2_out}",
                ],
            ):
                rc = distiller_tool.main()
            self.assertEqual(rc, 0)
            val_merged = dd.validate_dynamic_pack(base_out)
            self.assertEqual(val_merged["status"], "PASS", val_merged.get("errors"))
            self.assertEqual(val_merged["pose_count"], 12)
            self.assertEqual(val_merged["env_count"], 12)
            self.assertEqual(val_merged["scene_group_count"], 3)
            self.assertGreaterEqual(val_merged["lighting_rules_count"], 2)

            for rel, sha in orig_pose_hashes.items():
                self.assertEqual(_sha256(base_out / "动作" / rel), sha)
            for rel, sha in orig_env_hashes.items():
                self.assertEqual(_sha256(base_out / "场景" / rel), sha)

            # b) 幂等性校验：再次合并同样 2 个分片，SHA-256 去重应添加 0 条新资产
            rep_idem = dd.merge_dynamic_packs(base_out, [sh1_out, sh2_out])
            self.assertEqual(rep_idem["added"]["poses"], 0)
            self.assertEqual(rep_idem["added"]["envs"], 0)
            self.assertEqual(rep_idem["added"]["personas"], 0)
            self.assertGreater(rep_idem["skipped_duplicates"]["poses"], 0)
            self.assertGreater(rep_idem["skipped_duplicates"]["env_groups"], 0)

            # c) 模拟现网 /Volumes/H/运动户外_精品资产库 的 v6.2.0 (chinese_flat_v2) 扁平主库合并 v7.0 分片
            flat_out = root / "flat_v62_out"
            v_flat_init = _dryrun_build_pack(
                base_in, flat_out,
                [_build_post(
                    cate3="冲锋衣裤", post_id="p_flat", post_order=1, product_mode="wearable",
                    body_zone="upper_body", gender="male", age_group="young_adult",
                    img_paths=p_base, main_hex="#2A2E34", lighting_tag="overcast_day",
                )],
                ["冲锋衣裤"],
            )
            self.assertEqual(v_flat_init["status"], "PASS", v_flat_init.get("errors"))
            for fp_idx, jpg_p in enumerate(sorted((flat_out / "动作").rglob("*.jpg")), 1):
                with Image.open(jpg_p) as rim:
                    cim = rim.convert("RGB")
                    cdr = ImageDraw.Draw(cim)
                    cdr.line((120, 120 + fp_idx * 12, 260 + 99 * 15, 280), fill=(24, 24, 24), width=4)
                    cim.save(jpg_p, format="JPEG", quality=92)

            # 将生成的 v7 包原位转化为真实合法的 v6.2.0 (chinese_flat_v2) 扁平包
            pose_idx_flat = json.loads((flat_out / "规则" / "动作索引.json").read_text(encoding="utf-8"))
            flat_pose_files: list[tuple[Path, str]] = []
            for idx_p, rec in enumerate(pose_idx_flat, 1):
                old_p = flat_out / rec["file_path"]
                new_rel = f"动作/动作{idx_p}.jpg"
                shutil.move(str(old_p), str(flat_out / new_rel))
                rec["file_path"] = new_rel
                flat_pose_files.append((flat_out / new_rel, _sha256(flat_out / new_rel)))
            for sub_p in list((flat_out / "动作").iterdir()):
                if sub_p.is_dir():
                    shutil.rmtree(sub_p)
            v4_common.save_json_atomic(flat_out / "规则" / "动作索引.json", pose_idx_flat)

            env_idx_flat = json.loads((flat_out / "规则" / "场景索引.json").read_text(encoding="utf-8"))
            flat_env_files: list[tuple[Path, str]] = []
            for idx_e, rec in enumerate(env_idx_flat, 1):
                old_e = flat_out / rec["file_path"]
                new_rel_e = f"场景/场景1-{idx_e}.jpg"
                shutil.move(str(old_e), str(flat_out / new_rel_e))
                rec["file_path"] = new_rel_e
                flat_env_files.append((flat_out / new_rel_e, _sha256(flat_out / new_rel_e)))
            for sub_e in list((flat_out / "场景").iterdir()):
                if sub_e.is_dir():
                    shutil.rmtree(sub_e)
            v4_common.save_json_atomic(flat_out / "规则" / "场景索引.json", env_idx_flat)

            mf_flat = json.loads((flat_out / "规则" / "资产清单.json").read_text(encoding="utf-8"))
            mf_flat["schema_version"] = "6.2.0"
            mf_flat["naming_scheme"] = "chinese_flat_v2"
            v4_common.save_json_atomic(flat_out / "规则" / "资产清单.json", mf_flat)

            self.assertEqual(dd.validate_dynamic_pack(flat_out)["status"], "PASS")

            rep_flat = dd.merge_dynamic_packs(flat_out, [sh1_out, sh2_out])
            self.assertEqual(rep_flat["validation"]["status"], "PASS", rep_flat["validation"].get("errors"))
            self.assertEqual(rep_flat["added"]["poses"], 8)
            self.assertEqual(rep_flat["added"]["envs"], 8)
            for fp, sha in flat_pose_files:
                self.assertEqual(_sha256(fp), sha)
            for ep, sha in flat_env_files:
                self.assertEqual(_sha256(ep), sha)
            # 确认 v6.2 扁平包合并后不建子目录（继续兼容旧扁平约定）
            self.assertEqual([c for c in (flat_out / "动作").iterdir() if c.is_dir()], [])
            self.assertEqual([c for c in (flat_out / "场景").iterdir() if c.is_dir()], [])

    def test_env_jpeg_slimming_and_compact_pack(self) -> None:
        # 1) 生成一张超过 480KB 的高频噪点 1536x2048 q=96 subsampling=0 JPEG，验证会自动重编瘦身
        rng = np.random.default_rng(42)
        arr = rng.integers(0, 256, size=(2048, 1536, 3), dtype=np.uint8)
        buf_big = io.BytesIO()
        Image.fromarray(arr, mode="RGB").save(buf_big, format="JPEG", quality=98, subsampling=0)
        bloated_bytes = buf_big.getvalue()
        self.assertGreater(len(bloated_bytes), 480_000)

        slimmed = v4_common._normalize_3_4_env_jpeg(bloated_bytes, (1536, 2048), quality=90, subsampling=2, max_passthrough_bytes=480_000)
        self.assertLess(len(slimmed), len(bloated_bytes) * 0.7)

        # 2) 已小于 480KB 的合规 1536x2048 JPEG 必须零重编码原字节直通
        arr_small = np.full((2048, 1536, 3), 140, dtype=np.uint8)
        buf_small = io.BytesIO()
        Image.fromarray(arr_small, mode="RGB").save(buf_small, format="JPEG", quality=90, subsampling=2)
        compact_bytes = buf_small.getvalue()
        self.assertLess(len(compact_bytes), 480_000)
        passthrough = v4_common._normalize_3_4_env_jpeg(compact_bytes, (1536, 2048), quality=90, subsampling=2, max_passthrough_bytes=480_000)
        self.assertEqual(passthrough, compact_bytes)

        # 3) compact_dynamic_pack 在临时 v7 包上缩小空镜并保持 PASS
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            in_dir, out_dir = root / "in", root / "out"
            imgs = [in_dir / "冲锋衣裤" / f"p1-{i}.jpg" for i in range(1, 5)]
            for i, p in enumerate(imgs):
                _make_photo(p, (120, 165, 215), (72 + i * 3, 132, 68))
            _dryrun_build_pack(
                in_dir, out_dir,
                [_build_post(
                    cate3="冲锋衣裤", post_id="p1", post_order=1, product_mode="wearable",
                    body_zone="upper_body", gender="male", age_group="young_adult",
                    img_paths=imgs, main_hex="#2A2E34", lighting_tag="overcast_day",
                )],
                ["冲锋衣裤"],
            )
            # 替换成 bloated 1536x2048 q=98 4:4:4 文件测试 compact_dynamic_pack
            for ep in (out_dir / "场景").rglob("*.jpg"):
                ep.write_bytes(bloated_bytes)
            rep = dd.compact_dynamic_pack(out_dir, concurrency=4)
            self.assertEqual(rep["validation"]["status"], "PASS", rep["validation"].get("errors"))
            self.assertEqual(rep["envs_compacted"], 4)
            self.assertLess(rep["envs_after_mb"], rep["envs_before_mb"] * 0.7)

    def test_tos_fast_relay_presign_and_parallel_ranges(self) -> None:
        ep, reg = tos_fast_relay.resolve_tos_endpoints("https://tos-cn-beijing.volces.com", "demo-bucket", "")
        self.assertEqual(ep, "https://tos-s3-cn-beijing.volces.com")
        self.assertEqual(reg, "cn-beijing")

        cfg = tos_fast_relay.TosConfig(
            endpoint=ep,
            bucket="demo-bucket",
            access_key="AK_TEST_KEY",
            secret_key="SK_TEST_SECRET",
            region=reg,
            service="s3",
        )
        signed = tos_fast_relay.presign_url(cfg, "GET", "tmp_distill_relay/batch_1.tar", expires=600)
        self.assertTrue(signed.startswith("https://demo-bucket.tos-s3-cn-beijing.volces.com/tmp_distill_relay/batch_1.tar?"))
        self.assertIn("X-Amz-Algorithm=AWS4-HMAC-SHA256", signed)
        self.assertIn("X-Amz-Signature=", signed)

        payload = b"AGY-TOS-RELAY-" * 200_000  # ~2.8 MB > 1MB chunk_mb
        payload_sha = hashlib.sha256(payload).hexdigest()
        stats = {"range_hits": 0, "deleted": False}
        lock = threading.Lock()

        class _RangeHandler(BaseHTTPRequestHandler):
            def log_message(self, format: str, *args: object) -> None:
                return

            def do_GET(self) -> None:
                rng_hdr = self.headers.get("Range", "")
                if rng_hdr.startswith("bytes="):
                    with lock:
                        stats["range_hits"] += 1
                    s_part, e_part = rng_hdr[6:].split("-", 1)
                    start = int(s_part)
                    end = int(e_part) if e_part else len(payload) - 1
                    end = min(end, len(payload) - 1)
                    chunk = payload[start : end + 1]
                    self.send_response(206)
                    self.send_header("Content-Range", f"bytes {start}-{end}/{len(payload)}")
                    self.send_header("Content-Length", str(len(chunk)))
                    self.end_headers()
                    self.wfile.write(chunk)
                else:
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    self.wfile.write(payload)

            def do_DELETE(self) -> None:
                with lock:
                    stats["deleted"] = True
                self.send_response(204)
                self.end_headers()

        srv = ThreadingHTTPServer(("127.0.0.1", 0), _RangeHandler)
        th = threading.Thread(target=srv.serve_forever, daemon=True)
        th.start()
        try:
            url = f"http://127.0.0.1:{srv.server_port}/obj.tar"
            with tempfile.TemporaryDirectory() as td:
                dst = Path(td) / "out.tar"
                dl_sz = tos_fast_relay.download_parallel_ranges(url, dst, workers=4, chunk_mb=1)
                self.assertEqual(dl_sz, len(payload))
                self.assertEqual(_sha256(dst), payload_sha)
                self.assertGreaterEqual(stats["range_hits"], 4)  # 1 probe + >=3 chunks
                self.assertTrue(tos_fast_relay.delete_object_quiet(url))
                self.assertTrue(stats["deleted"])
        finally:
            srv.shutdown()
            srv.server_close()


if __name__ == "__main__":
    unittest.main(verbosity=2)
