#!/usr/bin/env python3
"""multiview_tool.py 离线单元测试套件（全程使用临时目录与本地 Mock HTTP 服务）。"""

from __future__ import annotations

import contextlib
import http.server
import io
import json
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from unittest import mock

from PIL import Image, ImageDraw

SCRIPTS_DIR = Path(__file__).resolve().parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import multiview_tool as mt  # noqa: E402


def make_test_image(path: Path, size: tuple[int, int] = (800, 800), color: tuple[int, int, int] = (240, 238, 230)) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    im = Image.new("RGB", size, color)
    draw = ImageDraw.Draw(im)
    draw.rectangle([size[0] // 4, size[1] // 4, size[0] * 3 // 4, size[1] * 3 // 4], fill=(220, 180, 60), outline=(30, 30, 30), width=4)
    im.save(path, format="PNG")
    return path


def make_valid_spec(sku_id: str, refs: list[dict[str, str]]) -> dict:
    return {
        "sku_id": sku_id,
        "output_name": f"{sku_id}_多视图",
        "item_name": "黄黑条纹珊瑚绒宠物马甲",
        "category": "宠物服饰",
        "visual_facts": {
            "colors": "明黄色与黑色横条纹，明黄色毛绒包边",
            "structure": "无袖套头马甲，头顶双触角，背部半透明蜜蜂翅膀",
            "materials": "蓬松短毛绒配半透明硬纱",
            "exclude_artifacts": "参考图中的橘白猫咪和室内地板",
        },
        "keep_wearer": False,
        "label_mode": "zh",
        "titles": {"top": "服装三视图", "detail": "饰品细节", "texture": "面料纹理"},
        "views": {
            "front": "正面0°立体展示，露出双触角与正胸条纹",
            "side": "纯侧面90°轮廓展示，可见袖笼与背部翅膀斜立角度",
            "back": "背面180°立体展示，中央双翅对称且下摆有开尾洞",
        },
        "details": [
            {"label": "触角细节", "focus": "顶部黑色发箍与明黄色绒球近景"},
            {"label": "翅膀细节", "focus": "半透明白纱蜜蜂翅膀脉络近景"},
            {"label": "领口包边", "focus": "明黄色短毛绒圆领锁边特写"},
        ],
        "textures": [
            {"label": "翅膀连接", "focus": "背部黑色束带连接双翅的缝制结构"},
            {"label": "面料纹理", "focus": "黄黑条纹珊瑚绒表面细密绒毛近景"},
        ],
        "reference_images": refs,
    }


class MockGatewayState:
    def __init__(self, png_bytes: bytes) -> None:
        self.png_bytes = png_bytes
        self.post_count = 0
        self.get_task_polls = 0
        self.bad_token = "sk-bad-token-123456"
        self.good_token = "sk-good-token-987654"
        self.task_id = "task-mv-001"
        self.polls_before_success = 2


def run_mock_server(state: MockGatewayState):
    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, format: str, *args) -> None:  # noqa: A002
            return

        def _send_json(self, code: int, obj: dict) -> None:
            raw = json.dumps(obj).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def do_GET(self) -> None:  # noqa: N802
            if self.path == "/download/out.png":
                self.send_response(200)
                self.send_header("Content-Type", "image/png")
                self.send_header("Content-Length", str(len(state.png_bytes)))
                self.end_headers()
                self.wfile.write(state.png_bytes)
                return

            auth = self.headers.get("Authorization", "")
            if auth != f"Bearer {state.good_token}":
                self._send_json(401, {"error": {"message": f"Invalid token {state.bad_token}"}})
                return

            if self.path == "/v1/models":
                self._send_json(200, {"data": [{"id": "gpt-image-2.6-sunburst"}]})
                return

            if self.path.startswith("/v1/images/tasks/"):
                state.get_task_polls += 1
                if state.get_task_polls < state.polls_before_success:
                    self._send_json(200, {"data": {"status": "IN_PROGRESS", "progress": "50%"}})
                    return
                host = self.headers.get("Host")
                self._send_json(
                    200,
                    {
                        "data": {
                            "status": "SUCCESS",
                            "data": {"data": [{"url": f"http://{host}/download/out.png"}]},
                        }
                    },
                )
                return

            self._send_json(404, {"error": "not found"})

        def do_POST(self) -> None:  # noqa: N802
            length = int(self.headers.get("Content-Length", "0"))
            _ = self.rfile.read(length)
            auth = self.headers.get("Authorization", "")
            if auth != f"Bearer {state.good_token}":
                self._send_json(401, {"error": {"message": f"Invalid token {state.bad_token}"}})
                return
            if self.path.startswith("/v1/images/edits"):
                state.post_count += 1
                self._send_json(200, {"code": "success", "data": state.task_id})
                return
            self._send_json(404, {"error": "not found"})

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server


class MultiViewToolTests(unittest.TestCase):
    def test_scan_batch_and_over_10_selection(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            raw_root = root / "raw_batch"
            work_dir = root / "work"

            # SKU A: 9 张正常图 + 1 张超长尺码表 + 1 张超小图（共 11 张，有效仅 9 张）
            # 必须严格剔除超长与超小图，selected_count 只能是 9 而不能把废图凑进前 10
            sku_a = raw_root / "sku_a"
            for i in range(1, 10):
                make_test_image(sku_a / f"{i:02d}.png", size=(900, 900))
            make_test_image(sku_a / "10_long_sizechart.png", size=(600, 2600))
            make_test_image(sku_a / "11_tiny.png", size=(120, 120))

            # SKU B: 2 张图，与 SKU A 严格隔离
            sku_b = raw_root / "sku_b"
            make_test_image(sku_b / "front.png", size=(1000, 1000))
            make_test_image(sku_b / "back.png", size=(1000, 1000))

            args = mt.build_parser().parse_args(["scan", "--input-dir", str(raw_root), "--work-dir", str(work_dir)])
            with contextlib.redirect_stdout(io.StringIO()):
                rc = mt.cmd_scan(args)
            self.assertEqual(rc, 0)

            manifest = json.loads((work_dir / "batch_manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["sku_count"], 2)

            scan_a = json.loads((work_dir / "sku_a" / "scan.json").read_text(encoding="utf-8"))
            self.assertEqual(scan_a["total_found"], 11)
            self.assertEqual(scan_a["selected_count"], 9)
            self.assertTrue(scan_a["exceeded_max_10"])
            long_item = [x for x in scan_a["images"] if x["filename"] == "10_long_sizechart.png"][0]
            self.assertIn("long_strip_detail_ratio_gt_3.2", long_item["warnings"])
            self.assertFalse(long_item["selected_for_generation"])
            tiny_item = [x for x in scan_a["images"] if x["filename"] == "11_tiny.png"][0]
            self.assertFalse(tiny_item["selected_for_generation"])

            scan_b = json.loads((work_dir / "sku_b" / "scan.json").read_text(encoding="utf-8"))
            self.assertEqual(scan_b["selected_count"], 2)

    def test_compile_prompt_gates_and_modes(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            img1 = make_test_image(root / "01.png")
            img_back = make_test_image(root / "02_back.png")
            refs_with_back = [
                {"path": str(img1), "role": "FRONT", "note": "主视图"},
                {"path": str(img_back), "role": "BACK", "note": "背面视图"},
            ]
            refs_front_only = [{"path": str(img1), "role": "FRONT", "note": "主视图"}]
            tpl = mt.DEFAULT_TEMPLATE_PATH.read_text(encoding="utf-8")

            # 1. 合法 3+2（正+侧+背，有 BACK 参考图）默认净身+中文短标签（验证纯白底 + 全图不加粗宋体无胶囊框）
            spec = make_valid_spec("bee-01", refs_with_back)
            prompt, meta = mt.validate_spec_and_build_prompt(spec, tpl)
            self.assertEqual(meta["size"], "3840x2160")
            self.assertEqual(meta["verified_views"], ["front", "side", "back"])
            self.assertTrue(meta["has_back"])
            self.assertIn("强制净身立体单品", prompt)
            self.assertIn("#FFFFFF", prompt)
            self.assertIn("不加粗", prompt)
            self.assertIn("宋体", prompt)
            self.assertIn("胶囊", prompt)
            self.assertNotIn("#F8F7F4", prompt)
            self.assertNotIn("无衬线", prompt)
            self.assertIn('"服装三视图"', prompt)
            self.assertIn('"触角细节"', prompt)
            self.assertIn('"面料纹理"', prompt)

            # 2. 合法 3+1 + 无字模式 + 保留穿戴者
            spec_31 = make_valid_spec("panda-01", refs_with_back)
            spec_31["textures"] = [spec_31["textures"][0]]
            prompt_nt, meta_nt = mt.validate_spec_and_build_prompt(
                spec_31, tpl, override_no_text=True, override_keep_wearer=True, resolution="2k"
            )
            self.assertEqual(meta_nt["size"], "2048x1152")
            self.assertIn("纯净无字档案板", prompt_nt)
            self.assertIn("保留原图穿戴载体", prompt_nt)

            # 3. 参考图实证门禁：views.back 非空但无 BACK 参考图（且未传 allow_back_from_multi_angle）必须报错拦截
            bad_back_spec = make_valid_spec("no-back-ref", refs_front_only)
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_back_spec, tpl)

            # 显式传 allow_back_from_multi_angle: true 时放行
            allowed_back_spec = make_valid_spec("allow-back", refs_front_only)
            allowed_back_spec["allow_back_from_multi_angle"] = True
            _, meta_allowed = mt.validate_spec_and_build_prompt(allowed_back_spec, tpl)
            self.assertTrue(meta_allowed["has_back"])

            # 4. 2 视角（正+45°斜侧，无背面）：标题自动切换为「服装多视图」，Subject/Constraints 双重写入禁造背面铁律
            spec_2v = make_valid_spec("jacket-2v", refs_front_only)
            spec_2v["views"] = {"front": "正面0°立体展示", "angle_45": "45°斜侧面展示", "back": None}
            spec_2v["details"] = spec_2v["details"][:2]  # 2 项结构细节也合法
            prompt_2v, meta_2v = mt.validate_spec_and_build_prompt(spec_2v, tpl)
            self.assertEqual(meta_2v["verified_views"], ["front", "angle_45"])
            self.assertFalse(meta_2v["has_back"])
            self.assertEqual(meta_2v["detail_count"], 2)
            self.assertIn('"服装多视图"', prompt_2v)
            self.assertIn('"斜侧面"', prompt_2v)
            self.assertEqual(prompt_2v.count("【无背面实证·禁造背面铁律】"), 2)
            self.assertNotIn('"背面"', prompt_2v)

            # 5. 1 视角（仅正面）：标题自动切换为「服装主视图」，Subject/Constraints 双重写入禁造背面铁律
            spec_1v = make_valid_spec("tee-1v", refs_front_only)
            spec_1v["views"] = {"front": "正面0°立体展示"}
            prompt_1v, meta_1v = mt.validate_spec_and_build_prompt(spec_1v, tpl)
            self.assertEqual(meta_1v["verified_views"], ["front"])
            self.assertFalse(meta_1v["has_side"])
            self.assertFalse(meta_1v["has_back"])
            self.assertIn('"服装主视图"', prompt_1v)
            self.assertEqual(prompt_1v.count("【无背面实证·禁造背面铁律】"), 2)
            self.assertNotIn('"侧面"', prompt_1v)
            self.assertNotIn('"背面"', prompt_1v)

            # 6. 非服装类目（1 视角）：自动切换为「物品主视图」；2 视角切换为「物品多视图」
            item_1v = make_valid_spec("lamp-1v", refs_front_only)
            item_1v["category"] = "3C数码"
            item_1v["titles"] = {"top": "物品三视图", "detail": "结构细节", "texture": "材质纹理"}
            item_1v["views"] = {"front": "正面0°立体展示"}
            prompt_item_1v, _ = mt.validate_spec_and_build_prompt(item_1v, tpl)
            self.assertIn('"物品主视图"', prompt_item_1v)

            # 7. --clean-anchor 防展板串字净板模式
            prompt_ca, meta_ca = mt.validate_spec_and_build_prompt(spec_2v, tpl, override_clean_anchor=True)
            self.assertEqual(meta_ca["label_mode"], "none")
            self.assertTrue(meta_ca["clean_anchor"])
            self.assertIn("极简弱分隔", prompt_ca)
            self.assertIn("展板排版层零文字", prompt_ca)
            self.assertNotIn("全图零文字", prompt_ca)
            self.assertIn("视觉锚点", prompt_ca)

            # 8. details 数量非法（1 项或 4 项）必须拦截
            bad_details_1 = make_valid_spec("bad-d1", refs_with_back)
            bad_details_1["details"] = bad_details_1["details"][:1]
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_details_1, tpl)

            # 9. 拦截超长标签（>6 字）与含英文/数字标签
            bad_label_spec = make_valid_spec("bad-lbl", refs_with_back)
            bad_label_spec["details"][0]["label"] = "超长七个字标签呀"
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_label_spec, tpl)

            bad_ascii_lbl = make_valid_spec("bad-ascii", refs_with_back)
            bad_ascii_lbl["details"][0]["label"] = "LOGO"
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_ascii_lbl, tpl)

            # 10. 拦截空泛禁用词
            bad_slop_spec = make_valid_spec("bad-slop", refs_with_back)
            bad_slop_spec["views"]["front"] += " masterpiece"
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_slop_spec, tpl)

            # 11. 拦截超过 10 张参考图
            too_many_refs = [{"path": str(img1), "role": "FRONT"} for _ in range(11)]
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(make_valid_spec("bad-refs", too_many_refs), tpl)

    def test_async_idempotency_failover_and_clean_out_dir(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            img1 = make_test_image(root / "refs" / "front.png")
            img_back = make_test_image(root / "refs" / "back.png")
            out_buf = io.BytesIO()
            Image.new("RGB", (1920, 1080), (248, 247, 244)).save(out_buf, format="PNG")
            # 画中间商品矩形提升清晰度校验
            im_out = Image.new("RGB", (1920, 1080), (248, 247, 244))
            d = ImageDraw.Draw(im_out)
            d.rectangle([300, 180, 1600, 900], fill=(220, 175, 45), outline=(40, 40, 40), width=6)
            buf = io.BytesIO()
            im_out.save(buf, format="PNG")

            state = MockGatewayState(buf.getvalue())
            server = run_mock_server(state)
            try:
                port = server.server_address[1]
                origin = f"http://127.0.0.1:{port}"
                sources = [
                    mt.CredentialSource("bad.env", origin, state.bad_token),
                    mt.CredentialSource("good.env", origin, state.good_token),
                ]

                work_dir = root / "out" / ".multiview_work"
                out_dir = root / "out"
                sku_dir = work_dir / "bee-01"
                sku_dir.mkdir(parents=True, exist_ok=True)
                spec = make_valid_spec(
                    "bee-01",
                    [{"path": str(img1), "role": "FRONT"}, {"path": str(img_back), "role": "BACK"}],
                )
                (sku_dir / "spec.json").write_text(json.dumps(spec, ensure_ascii=False), encoding="utf-8")

                tpl = mt.DEFAULT_TEMPLATE_PATH.read_text(encoding="utf-8")
                prompt_txt, meta = mt.validate_spec_and_build_prompt(spec, tpl)
                (sku_dir / "prompt.txt").write_text(prompt_txt, encoding="utf-8")
                (sku_dir / "compile_meta.json").write_text(json.dumps(meta, ensure_ascii=False), encoding="utf-8")

                # 第一次调用：模拟轮询先返回 IN_PROGRESS 后直接退出（通过缩短 max_wait_sec + mock time）
                state.polls_before_success = 99
                with mock.patch.object(mt.time, "sleep", return_value=None):
                    # 让 deadline 立即过期，迫使只轮询 1 次即返回 IN_PROGRESS
                    with mock.patch.object(mt.time, "monotonic", side_effect=[0.0, 0.0, 100.0]):
                        res1 = mt.generate_one_sku(sku_dir, out_dir, sources, max_wait_sec=10, poll_interval=2)

                self.assertEqual(res1["status"], "IN_PROGRESS")
                self.assertEqual(res1["task_id"], state.task_id)
                self.assertEqual(state.post_count, 1)

                # 验证 submit.json 绝不包含明文密钥
                submit_text = (sku_dir / "submit.json").read_text(encoding="utf-8")
                self.assertNotIn(state.bad_token, submit_text)
                self.assertNotIn(state.good_token, submit_text)

                # 第二次调用：恢复轮询，绝不再次 POST（post_count 必须保持为 1）
                state.polls_before_success = 1
                with mock.patch.object(mt.time, "sleep", return_value=None):
                    res2 = mt.generate_one_sku(sku_dir, out_dir, sources, max_wait_sec=30, poll_interval=2)

                self.assertEqual(res2["status"], "SUCCESS")
                self.assertEqual(state.post_count, 1)

                # 验证交付目录仅有单一 PNG 成品图，无杂文件
                delivered_files = [p.name for p in out_dir.iterdir() if not p.name.startswith(".")]
                self.assertEqual(delivered_files, ["bee-01_多视图.png"])

                # 第三次调用：幂等跳过
                res3 = mt.generate_one_sku(sku_dir, out_dir, sources)
                self.assertEqual(res3["status"], "SKIPPED_ALREADY_DONE")
                self.assertEqual(state.post_count, 1)
            finally:
                server.shutdown()
                server.server_close()

    def test_verify_16_9_pass_and_fail(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            ok_img = make_test_image(root / "ok_16_9.png", size=(1920, 1080), color=(248, 247, 244))
            bad_img = make_test_image(root / "bad_1_1.png", size=(1024, 1024), color=(248, 247, 244))
            dark_img = make_test_image(root / "dark_16_9.png", size=(1920, 1080), color=(20, 20, 20))

            r_ok = mt.verify_single_output(ok_img)
            self.assertTrue(r_ok["pass"])
            self.assertTrue(r_ok["is_16_9"])

            r_bad = mt.verify_single_output(bad_img)
            self.assertFalse(r_bad["pass"])
            self.assertFalse(r_bad["is_16_9"])

            r_dark = mt.verify_single_output(dark_img)
            self.assertFalse(r_dark["pass"])
            self.assertTrue(any("background_too_dark_luma" in x for x in r_dark["issues"]))

            r_strict_4k = mt.verify_single_output(ok_img, expected_size="3840x2160")
            self.assertFalse(r_strict_4k["pass"])

    def test_zero_fabrication_verified_absent_and_contradiction_gate(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            img1 = make_test_image(root / "pants_front.png")
            tpl = mt.DEFAULT_TEMPLATE_PATH.read_text(encoding="utf-8")

            # 1. 基础极简卫裤（仅 FRONT 参考图 -> 1 视角主视图，绝不造背面/侧面）+ 双向无特征锁
            pants_spec = {
                "sku_id": "sweatpants-01",
                "output_name": "深麻灰卫裤_多视图",
                "item_name": "深麻灰直筒休闲卫裤",
                "category": "日常基础服饰",
                "visual_facts": {
                    "colors": "深麻灰纯色为主，左腿外侧极小银灰白简约字母组合微标",
                    "structure": "纯平松紧腰头（无外露抽绳、无绳孔）、双嵌线斜插袋（无拉链）、平车裤脚",
                    "materials": "高克重深麻灰毛圈针织面料",
                    "exclude_artifacts": "白底之外的任何多余杂物",
                    "verified_absent": ["外露抽绳", "口袋拉链", "后贴袋"],
                },
                "keep_wearer": False,
                "label_mode": "zh",
                "titles": {"top": "服装三视图", "detail": "结构细节", "texture": "面料纹理"},
                "views": {
                    "front": "正面0°立体展示，纯平松紧腰头无抽绳，两侧斜插袋无拉链，左腿微标按原比例复刻",
                    "side": "",
                    "back": None,
                },
                "details": [
                    {"label": "松紧腰头", "focus": "纯平松紧腰头多道明线工艺近景（严格无外露抽绳）"},
                    {"label": "斜插袋口", "focus": "双嵌线斜插袋口平车压线近景（严格无拉链）"},
                    {"label": "裤脚走线", "focus": "直筒裤脚双针收口平车走线近景"},
                ],
                "textures": [
                    {"label": "针织肌理", "focus": "深麻灰紧密针织卫衣面料微距纹理"},
                ],
                "reference_images": [{"path": str(img1), "role": "FRONT", "note": "正面全貌"}],
            }
            prompt, meta = mt.validate_spec_and_build_prompt(pants_spec, tpl)
            self.assertEqual(meta["verified_absent"], ["外露抽绳", "口袋拉链", "后贴袋"])
            self.assertEqual(meta["verified_views"], ["front"])
            self.assertFalse(meta["has_back"])
            self.assertIn("已核实无此部件·零脑补锁", prompt)
            self.assertIn("严禁生成参考图中不存在的 外露抽绳、口袋拉链、后贴袋", prompt)
            self.assertIn('"服装主视图"', prompt)
            self.assertIn("【无背面实证·禁造背面铁律】", prompt)

            # 2. 自相矛盾校验：declared verified_absent 含外露抽绳，details.label 却写了橡筋抽绳 -> 必须拦截
            bad_lbl = json.loads(json.dumps(pants_spec))
            bad_lbl["details"][0]["label"] = "橡筋抽绳"
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_lbl, tpl)

            # 3. 自相矛盾校验：declared verified_absent 含口袋拉链，details.focus 却以非否定方式提及拉链 -> 必须拦截
            bad_focus = json.loads(json.dumps(pants_spec))
            bad_focus["details"][1]["focus"] = "斜插口袋白色金属拉链细节"
            with self.assertRaises(ValueError):
                mt.validate_spec_and_build_prompt(bad_focus, tpl)

    def test_cli_clean_anchor_on_compile_generate_and_batch(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            img1 = make_test_image(root / "refs" / "front.png")
            im_out = Image.new("RGB", (1920, 1080), (255, 255, 255))
            d = ImageDraw.Draw(im_out)
            d.rectangle([300, 180, 1600, 900], fill=(220, 175, 45), outline=(40, 40, 40), width=6)
            buf = io.BytesIO()
            im_out.save(buf, format="PNG")

            work_dir = root / "out" / ".multiview_work"
            out_dir = root / "out"
            sku_dir = work_dir / "ca-01"
            sku_dir.mkdir(parents=True, exist_ok=True)
            spec = make_valid_spec("ca-01", [{"path": str(img1), "role": "FRONT"}])
            spec["views"] = {"front": "正面0°立体展示", "side": "纯侧面90°立体展示"}
            (sku_dir / "spec.json").write_text(json.dumps(spec, ensure_ascii=False), encoding="utf-8")

            # compile-prompt --clean-anchor
            args_cmp = mt.build_parser().parse_args(
                ["compile-prompt", "--work-dir", str(work_dir), "--sku-id", "ca-01", "--clean-anchor"]
            )
            with contextlib.redirect_stdout(io.StringIO()):
                rc = mt.cmd_compile_prompt(args_cmp)
            self.assertEqual(rc, 0)
            cmeta = json.loads((sku_dir / "compile_meta.json").read_text(encoding="utf-8"))
            self.assertTrue(cmeta["clean_anchor"])
            self.assertEqual(cmeta["label_mode"], "none")

            # generate --clean-anchor (即使 prompt.txt 被删也能自动编译净板并调用生图)
            (sku_dir / "prompt.txt").unlink()
            state = MockGatewayState(buf.getvalue())
            state.polls_before_success = 1
            server = run_mock_server(state)
            try:
                port = server.server_address[1]
                env_file = root / "test.env"
                env_file.write_text(
                    f"GPT_BEST_BASE_URL=http://127.0.0.1:{port}\nGPT_BEST_API_KEY={state.good_token}\n",
                    encoding="utf-8",
                )
                args_gen = mt.build_parser().parse_args(
                    [
                        "generate",
                        "--work-dir",
                        str(work_dir),
                        "--sku-id",
                        "ca-01",
                        "--out-dir",
                        str(out_dir),
                        "--env-file",
                        str(env_file),
                        "--clean-anchor",
                    ]
                )
                with mock.patch.object(mt.time, "sleep", return_value=None):
                    with contextlib.redirect_stdout(io.StringIO()):
                        rc_gen = mt.cmd_generate(args_gen)
                self.assertEqual(rc_gen, 0)
                self.assertTrue((sku_dir / "prompt.txt").is_file())
                self.assertIn("展板排版层零文字", (sku_dir / "prompt.txt").read_text(encoding="utf-8"))
                self.assertNotIn("全图零文字", (sku_dir / "prompt.txt").read_text(encoding="utf-8"))

                # batch --clean-anchor (跳过已完成 ca-01，为 ca-02 自动编译净板并生成)
                sku2 = work_dir / "ca-02"
                sku2.mkdir(parents=True, exist_ok=True)
                spec2 = make_valid_spec("ca-02", [{"path": str(img1), "role": "FRONT"}])
                spec2["views"] = {"front": "正面0°立体展示"}
                (sku2 / "spec.json").write_text(json.dumps(spec2, ensure_ascii=False), encoding="utf-8")

                args_bat = mt.build_parser().parse_args(
                    [
                        "batch",
                        "--work-dir",
                        str(work_dir),
                        "--out-dir",
                        str(out_dir),
                        "--env-file",
                        str(env_file),
                        "--clean-anchor",
                    ]
                )
                self.assertEqual(args_bat.concurrency, 50)
                with mock.patch.object(mt.time, "sleep", return_value=None):
                    with contextlib.redirect_stdout(io.StringIO()) as out_buf, contextlib.redirect_stderr(io.StringIO()):
                        rc_bat = mt.cmd_batch(args_bat)
                self.assertEqual(rc_bat, 0)
                bat_doc = json.loads(out_buf.getvalue())
                self.assertEqual(bat_doc["concurrency"]["target_concurrency"], 50)
                self.assertTrue((out_dir / "ca-02_多视图.png").is_file())
            finally:
                server.shutdown()
                server.server_close()

    def test_batch_default_50_concurrency_and_adaptive_gate(self) -> None:
        # 1. 验证默认并发参数为 50，且最大允许范围放开至 80
        p_default = mt.build_parser().parse_args(["batch", "--out-dir", "/tmp/out"])
        self.assertEqual(p_default.concurrency, 50)
        self.assertEqual(mt.MAX_BATCH_CONCURRENCY, 80)

        # 2. 验证自适应门控：50 -> 遇 429/5xx 阶梯降速 -> 连续稳定成功后平滑回升至 50
        gate = mt.AdaptiveConcurrencyGate(target_limit=50, min_limit=1, step_up_threshold=3)
        self.assertEqual(gate.snapshot()["effective_concurrency"], 50)

        lim1, down1, note1 = gate.on_problem("http_429")
        self.assertTrue(down1)
        self.assertEqual(lim1, 25)
        self.assertIn("25", note1)

        lim2, down2, _ = gate.on_problem("http_503")
        self.assertTrue(down2)
        self.assertEqual(lim2, 12)
        self.assertEqual(gate.snapshot()["throttle_count"], 2)

        # 未满 step_up_threshold 前不回升
        lim_hold, up_hold, _ = gate.on_success()
        self.assertFalse(up_hold)
        self.assertEqual(lim_hold, 12)

        # 连续稳定成功触发平滑回升，最终恢复至 50
        saw_step_up = False
        for _ in range(45):
            cur, up, _ = gate.on_success()
            if up:
                saw_step_up = True
            if cur == 50:
                break
        self.assertTrue(saw_step_up)
        self.assertEqual(gate.snapshot()["effective_concurrency"], 50)

        # 3. 验证错误分类器覆盖 429 / 5xx / timeout
        self.assertEqual(mt.classify_adaptive_backoff_error(mt.HttpApiError(429, "http://x", "rate limit")), "http_429")
        self.assertEqual(mt.classify_adaptive_backoff_error(mt.HttpApiError(502, "http://x", "bad gateway")), "http_502")
        self.assertEqual(mt.classify_adaptive_backoff_error(TimeoutError("read timed out")), "timeout")
        self.assertEqual(mt.classify_adaptive_backoff_result({"status": "IN_PROGRESS"}), "poll_timeout")

        # 4. 线程安全并发许可：current_limit 降至 2 时同时最多只允许 2 个活动许可
        gate2 = mt.AdaptiveConcurrencyGate(target_limit=4, min_limit=1)
        gate2.on_problem("http_429")  # 4 -> 2
        active_now = 0
        peak_active = 0
        lock = mt.threading.Lock()

        def worker() -> None:
            nonlocal active_now, peak_active
            gate2.acquire()
            try:
                with lock:
                    active_now += 1
                    peak_active = max(peak_active, active_now)
                mt.time.sleep(0.02)
            finally:
                with lock:
                    active_now -= 1
                gate2.release()

        threads = [mt.threading.Thread(target=worker) for _ in range(6)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        self.assertLessEqual(peak_active, 2)

    def test_logo_preservation_in_clean_anchor_and_zh_modes(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            img1 = make_test_image(root / "jacket_front.png")
            tpl = mt.DEFAULT_TEMPLATE_PATH.read_text(encoding="utf-8")
            spec = {
                "sku_id": "jacket-logo-01",
                "output_name": "粉色冲锋衣_多视图",
                "item_name": "粉色薄绒软壳连帽冲锋衣",
                "category": "户外服饰",
                "visual_facts": {
                    "colors": "柔和浅粉色纯色外壳，内里同色抓绒，帽绳调节扣为黑色",
                    "structure": "连帽立领全开襟拉链外套，两侧斜向拉链插袋，袖口平车收口",
                    "materials": "防风软壳面料配细密一体抓绒内里",
                    "logo_or_markings": "左胸上方印有白色双山峰线条图案与极小字母刺绣徽标（原图微小，按原位原比例保留）",
                    "exclude_artifacts": "左下角红色京喜自营包邮促销贴纸与森林实拍背景",
                    "verified_absent": ["后贴袋", "袖口魔术贴"],
                },
                "keep_wearer": False,
                "label_mode": "zh",
                "titles": {"top": "服装主视图", "detail": "结构细节", "texture": "面料纹理"},
                "views": {
                    "front": "正面0°立体展示，连帽带黑色调节扣，左胸原位保留白色山峰与字母刺绣微标"
                },
                "details": [
                    {"label": "连帽抽绳", "focus": "连帽领口黑色调节扣与拉链顶端微距"},
                    {"label": "拉链袋口", "focus": "侧边斜插隐形拉链袋口压线微距"},
                ],
                "textures": [
                    {"label": "一体绒里", "focus": "内层浅粉色细腻短抓绒肌理微距"},
                ],
                "reference_images": [{"path": str(img1), "role": "FRONT", "note": "正面主外观"}],
            }

            # 1. --clean-anchor 模式：展板排版层零文字，但明确严禁误擦商品本体固有 Logo
            prompt_ca, meta_ca = mt.validate_spec_and_build_prompt(spec, tpl, override_clean_anchor=True)
            self.assertEqual(meta_ca["logo_or_markings"], spec["visual_facts"]["logo_or_markings"])
            self.assertIn("【商品本体固有标识锁】", prompt_ca)
            self.assertIn("白色双山峰线条图案与极小字母刺绣徽标", prompt_ca)
            self.assertIn("严禁误擦商品本体固有Logo", prompt_ca)
            self.assertIn("绝不可抹除", prompt_ca)
            self.assertNotIn("严禁在画布任何位置出现任何汉字、英文字母", prompt_ca)

            # 2. --no-text 模式
            prompt_nt, _ = mt.validate_spec_and_build_prompt(spec, tpl, override_no_text=True)
            self.assertIn("纯净无字档案板", prompt_nt)
            self.assertIn("商品本体表面原有的品牌 Logo、字母刺绣或丝印标识须按原图原位原比例忠实保留", prompt_nt)

            # 3. zh 默认标注模式
            prompt_zh, _ = mt.validate_spec_and_build_prompt(spec, tpl)
            self.assertIn("不计入展板排版文字限制", prompt_zh)
            self.assertIn("【商品本体固有标识锁】", prompt_zh)


if __name__ == "__main__":
    unittest.main()
