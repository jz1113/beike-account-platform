"""针对 builtin_skills、scripts、deploy 与 .gitignore 修复项的回归测试。"""
from __future__ import annotations

import asyncio
import importlib.util
import io
import json
import os
import re
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest
from pathlib import Path
from unittest import mock

import numpy as np
from PIL import Image

REPO_ROOT = Path(__file__).resolve().parents[2]
SKILLS_ROOT = REPO_ROOT / "backend" / "internal" / "server" / "builtin_skills"
DISTILLER_SCRIPTS = SKILLS_ROOT / "jd-seed-asset-distiller" / "scripts"
ORCHESTRATOR_SCRIPTS = SKILLS_ROOT / "jd-graphic-prompt-orchestrator" / "scripts"
MULTIVIEW_SCRIPTS = SKILLS_ROOT / "wupin-duoshitu" / "scripts"
SCRIPTS_DIR = REPO_ROOT / "scripts"


def _load_module(name: str, path: Path, extra_sys_paths: list[Path] | None = None):
    for p in extra_sys_paths or []:
        sp = str(p)
        if sp not in sys.path:
            sys.path.insert(0, sp)
    spec = importlib.util.spec_from_file_location(name, path)
    assert spec and spec.loader
    mod = importlib.util.module_from_spec(spec)
    sys.modules[name] = mod
    spec.loader.exec_module(mod)
    return mod


class _FakeTensor:
    def __init__(self, arr: np.ndarray) -> None:
        self._arr = np.asarray(arr, dtype=np.float32)

    def float(self) -> "_FakeTensor":
        return self

    def cpu(self) -> "_FakeTensor":
        return self

    def numpy(self) -> np.ndarray:
        return self._arr


class LocalMacRefinerAuditTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        if str(DISTILLER_SCRIPTS) not in sys.path:
            sys.path.insert(0, str(DISTILLER_SCRIPTS))
        from distiller_core import local_mac_refiner, pack_ops  # type: ignore

        cls.refiner = local_mac_refiner
        cls.pack_ops = pack_ops

    def _make_pose_pack(self, root: Path, filenames: list[str], extra_records: list[dict] | None = None) -> Path:
        pose_dir = root / "动作线稿" / "人物全身"
        rules_dir = root / "规则"
        pose_dir.mkdir(parents=True, exist_ok=True)
        rules_dir.mkdir(parents=True, exist_ok=True)
        records = []
        for i, name in enumerate(filenames, start=1):
            fp = pose_dir / name
            img = Image.new("RGB", (128, 160), (255, 255, 255))
            # 画一个简单人体线稿块保证 ink_ratio / span_h 满足非空白要求
            arr = np.asarray(img).copy()
            arr[20:140, 48:80] = 20
            Image.fromarray(arr).save(fp)
            records.append({
                "id": f"pose-{i}",
                "asset_uid": f"pose:pose-{i}",
                "pose_category": "人物全身",
                "file_path": f"动作线稿/人物全身/{name}",
            })
        if extra_records:
            records.extend(extra_records)
        (rules_dir / "动作索引.json").write_text(json.dumps(records, ensure_ascii=False, indent=2), encoding="utf-8")
        return root

    def test_dual_gray_zone_respects_geometry_and_bg_only_recorded_and_dynamic_dim_cache(self):
        # 64 维伪嵌入（非硬编码 1152），验证缓存按真实维度命中且不被清零
        dim = 64
        with tempfile.TemporaryDirectory() as tmp:
            pack = self._make_pose_pack(Path(tmp), ["p_gray.png", "p_high.png", "p_bg.png"])
            # 预先写入一条 64 维有效缓存 + 一条过期的 1152 维旧缓存
            cache_dir = pack / ".distill_cache"
            cache_dir.mkdir(parents=True, exist_ok=True)
            p_gray = pack / "动作线稿" / "人物全身" / "p_gray.png"
            emb_gray = np.zeros((dim,), dtype=np.float32)
            emb_gray[0] = 1.0  # 映射到 dual = 4.0（灰区：>= 3.2 但 < 3.2 + 1.5）
            np.savez(
                cache_dir / "pose_audit_siglip_cache.npz",
                keys=np.array(["动作线稿/人物全身/p_gray.png"]),
                sizes=np.array([p_gray.stat().st_size], dtype=np.int64),
                emb=np.array([emb_gray], dtype=np.float16),
                ink_ratio=np.array([0.05], dtype=np.float32),
                top12=np.array([0.05], dtype=np.float32),
                bot12=np.array([0.05], dtype=np.float32),
                span_h=np.array([0.75], dtype=np.float32),
                span_w=np.array([0.35], dtype=np.float32),
            )

            encode_image_calls: list[int] = []

            class FakeScorer:
                device = "cpu"

                def __init__(self, model_id: str = "") -> None:
                    self.model_id = model_id

                def encode_texts(self, prompts):
                    n = len(prompts)
                    mat = np.zeros((n, dim), dtype=np.float32)
                    if n == len(self.audit_pairs) * 2:
                        # dual pair is index 8 (+), 9 (-)
                        mat[8, 0] = 0.04   # -> 4.0 (gray zone)
                        mat[8, 1] = 0.06   # -> 6.0 (high conf >= 3.2 + 1.5)
                        # bg_only pair is index 12 (+), 13 (-)
                        mat[12, 2] = 0.05  # -> 5.0 (triggers bg_no_subject)
                    return _FakeTensor(mat)

                def encode_images(self, pil_imgs):
                    encode_image_calls.append(len(pil_imgs))
                    # miss 顺序为 p_high.png, p_bg.png（p_gray.png 应命中 64 维缓存）
                    out = np.zeros((len(pil_imgs), dim), dtype=np.float32)
                    for idx in range(len(pil_imgs)):
                        out[idx, 1 + idx] = 1.0
                    return _FakeTensor(out)

            FakeScorer.audit_pairs = self.refiner.POSE_AUDIT_CONTRAST_PAIRS

            with mock.patch.object(self.refiner, "LocalSiglipScorer", FakeScorer), \
                 mock.patch.object(self.refiner, "_is_dual_mannequin_wireframe", return_value=(False, "")) as geom_chk:
                res = self.refiner.audit_poses_local(
                    pack,
                    apply_quarantine=False,
                    dual_threshold=3.2,
                    bg_threshold=3.5,
                )

            # p_gray.png 命中 64 维缓存，仅 2 张未命中进入 encode_images
            self.assertEqual(encode_image_calls, [2])
            # 灰区 p_gray.png 触发几何复核并被放行（不再被外层条件逻辑蕴含强制隔离）
            geom_chk.assert_called_once()
            bad_by_id = {x["id"]: x for x in res["sample_bad_items"]}
            self.assertNotIn("pose-1", bad_by_id)
            self.assertIn("pose-2", bad_by_id)
            self.assertEqual(bad_by_id["pose-2"]["reason"], "dual_person_wireframe")
            self.assertIn("pose-3", bad_by_id)
            self.assertEqual(bad_by_id["pose-3"]["reason"], "bg_no_subject")
            self.assertIn("bg_only", bad_by_id["pose-3"]["scores"])
            self.assertAlmostEqual(bad_by_id["pose-3"]["scores"]["bg_only"], 5.0, places=1)

    def test_quarantine_blocks_path_escape(self):
        dim = 32
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            pack = root / "pack"
            outside = root / "outside"
            outside.mkdir()
            escaped_src = outside / "bad_escape.png"
            Image.new("RGB", (64, 64), (255, 255, 255)).save(escaped_src)
            self._make_pose_pack(pack, [], extra_records=[{
                "id": "pose-esc",
                "asset_uid": "pose:pose-esc",
                "pose_category": "人物全身",
                "file_path": "../../outside/bad_escape.png",
            }])

            class FakeScorer:
                device = "cpu"

                def __init__(self, model_id: str = "") -> None:
                    pass

                def encode_texts(self, prompts):
                    return _FakeTensor(np.zeros((len(prompts), dim), dtype=np.float32))

                def encode_images(self, pil_imgs):
                    return _FakeTensor(np.ones((len(pil_imgs), dim), dtype=np.float32))

            with mock.patch.object(self.refiner, "LocalSiglipScorer", FakeScorer), \
                 mock.patch.object(self.pack_ops, "_resolve_pack_item_png", return_value=escaped_src), \
                 mock.patch.object(self.pack_ops, "refresh_v4_manifest"):
                res = self.refiner.audit_poses_local(
                    pack,
                    apply_quarantine=True,
                    skip_pack_validation=True,
                )

            self.assertEqual(res["quarantined_moved"], 1)
            q_dir = pack / ".quarantine_bad_poses"
            self.assertTrue((q_dir / "bad_escape.png").is_file())
            self.assertFalse(escaped_src.exists())


class PromptOrchestratorFixesTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.mod = _load_module("prompt_orchestrator_test_mod", ORCHESTRATOR_SCRIPTS / "prompt_orchestrator.py")

    def test_vlm_reintegration_rejects_non_http_schemes(self):
        for bad_url in ("file:///etc/passwd", "ftp://example.com/vlm", "javascript:alert(1)"):
            res = self.mod._invoke_optional_vlm_reintegration(bad_url, {"hello": "world"})
            self.assertFalse(res["applied"])
            self.assertIn("unsupported url scheme", res["error"])

    def test_collect_homogeneous_group_views_preserves_non_pitch_dark_night_anchor(self):
        anchor = {
            "asset_uid": "env:g1-v1",
            "scene_group_id": "g1",
            "product_mode": "wearable",
            "is_indoor": True,
            "env_time_bucket": "night",
            "is_pitch_dark_bg": False,
            "view_index": 1,
        }
        day_views = [
            {
                "asset_uid": f"env:g1-v{i}",
                "scene_group_id": "g1",
                "product_mode": "wearable",
                "is_indoor": True,
                "env_time_bucket": "daylight",
                "is_pitch_dark_bg": False,
                "view_index": i,
            }
            for i in (2, 3, 4)
        ]
        res = self.mod._collect_homogeneous_group_views([anchor, *day_views], anchor, lighting_style="jd_daylight")
        self.assertEqual([x["asset_uid"] for x in res], ["env:g1-v1"])

    def test_two_view_group_without_macro_never_collides_full_body_and_three_quarter(self):
        views = [
            {"asset_uid": "env:v1", "view_index": 1, "file_path": ""},
            {"asset_uid": "env:v2", "view_index": 2, "file_path": ""},
        ]
        scales = ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "HEAD_CLOSEUP"]
        assigned = self.mod._assign_env_views_to_shots(views, scales)
        uids = [x["asset_uid"] for x in assigned]
        self.assertNotEqual(uids[0], uids[1])  # FULL_BODY 与 THREE_QUARTER 绝不撞图
        self.assertEqual(uids[0], uids[3])     # FULL_BODY 复用配给 HEAD_CLOSEUP

    def test_two_view_group_enables_floor_y_scoring_for_two_real_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            f1 = Path(tmp) / "v1.png"
            f2 = Path(tmp) / "v2.png"
            # 生成 > 2048 bytes 的真实 PNG 图
            arr = np.random.default_rng(0).integers(0, 255, size=(128, 128, 3), dtype=np.uint8)
            Image.fromarray(arr).save(f1)
            Image.fromarray(arr).save(f2)
            views = [
                {"asset_uid": "env:v1", "view_index": 1, "file_path": str(f1)},
                {"asset_uid": "env:v2", "view_index": 2, "file_path": str(f2)},
            ]
            # 让 v2 拥有更低的 floor_y（更宽敞地面），应被优先分给 FULL_BODY
            with mock.patch.object(
                self.mod,
                "_get_env_floor_y_norm",
                side_effect=lambda v: 0.88 if v["asset_uid"] == "env:v1" else 0.55,
            ) as floor_mock:
                assigned = self.mod._assign_env_views_to_shots(
                    views, ["FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"]
                )
            self.assertGreaterEqual(floor_mock.call_count, 2)
            self.assertEqual(assigned[0]["asset_uid"], "env:v2")
            self.assertEqual(assigned[3]["asset_uid"], "env:v2")
            self.assertEqual(assigned[1]["asset_uid"], "env:v1")


class SecurityAndOpsFixesTest(unittest.TestCase):
    def test_fast_vision_server_security_boundaries(self):
        mod = _load_module(
            "fast_vision_server_test_mod",
            DISTILLER_SCRIPTS / "pro6000_server" / "fast_vision_server.py",
        )
        # 1) Token 鉴权（未配置放行，配置后校验 Bearer）
        with mock.patch.dict(os.environ, {}, clear=False):
            os.environ.pop("VISION_API_TOKEN", None)
            mod._verify_vision_api_token(None)
        with mock.patch.dict(os.environ, {"VISION_API_TOKEN": "s3cr3t-tok"}, clear=False):
            mod._verify_vision_api_token("Bearer s3cr3t-tok")
            with self.assertRaises(mod.HTTPException) as cm_miss:
                mod._verify_vision_api_token(None)
            self.assertEqual(cm_miss.exception.status_code, 401)
            with self.assertRaises(mod.HTTPException) as cm_bad:
                mod._verify_vision_api_token("Bearer wrong")
            self.assertEqual(cm_bad.exception.status_code, 401)

        # 2) local_image_path 白名单与路径穿越拦截
        with tempfile.TemporaryDirectory() as tmp:
            allowed_dir = Path(tmp) / "allowed"
            allowed_dir.mkdir()
            ok_img = allowed_dir / "img.png"
            ok_img.write_bytes(b"1234")
            with mock.patch.dict(os.environ, {"ALLOWED_LOCAL_IMAGE_DIRS": str(allowed_dir)}, clear=False):
                self.assertEqual(mod._validate_local_image_path(str(ok_img)), ok_img.resolve())
                with self.assertRaises(mod.HTTPException) as cm_trav:
                    mod._validate_local_image_path(str(allowed_dir / ".." / "secret.png"))
                self.assertEqual(cm_trav.exception.status_code, 403)
                with self.assertRaises(mod.HTTPException) as cm_out:
                    mod._validate_local_image_path("/etc/passwd")
                self.assertEqual(cm_out.exception.status_code, 403)

        # 3) /edit width/height 边界校验与 /vlm_batch 上限校验与大上传拒绝
        async def _run_async_checks():
            with self.assertRaises(mod.HTTPException) as cm_dim:
                await mod.edit(prompt="", width=8192, height=1024, authorization=None)
            self.assertEqual(cm_dim.exception.status_code, 400)

            with self.assertRaises(mod.HTTPException) as cm_batch:
                many_paths = json.dumps(["/tmp/a.png"] * (mod.MAX_VLM_BATCH_ITEMS + 1))
                await mod.vlm_batch(prompt="hi", local_image_paths=many_paths, authorization=None)
            self.assertEqual(cm_batch.exception.status_code, 400)

            class BigUpload:
                async def read(self, size: int = -1) -> bytes:
                    return b"x" * (1024 * 1024)

            with self.assertRaises(mod.HTTPException) as cm_big:
                await mod._read_upload_bounded(BigUpload(), max_bytes=512 * 1024)
            self.assertEqual(cm_big.exception.status_code, 413)

        with mock.patch.dict(os.environ, {}, clear=False):
            os.environ.pop("VISION_API_TOKEN", None)
            asyncio.run(_run_async_checks())

    def test_async_task_logger_atomic_write_json_thread_safety(self):
        mod = _load_module("async_task_logger_test_mod", DISTILLER_SCRIPTS / "async_task_logger.py")
        with tempfile.TemporaryDirectory() as tmp:
            target = Path(tmp) / "progress.json"
            errors: list[Exception] = []

            def worker(tid: int) -> None:
                try:
                    for i in range(40):
                        mod._atomic_write_json(target, {"tid": tid, "i": i})
                except Exception as exc:
                    errors.append(exc)

            threads = [threading.Thread(target=worker, args=(t,)) for t in range(6)]
            for t in threads:
                t.start()
            for t in threads:
                t.join()

            self.assertEqual(errors, [])
            parsed = json.loads(target.read_text(encoding="utf-8"))
            self.assertIn("tid", parsed)
            self.assertEqual(list(Path(tmp).glob("*.tmp")), [])

    def test_url_scheme_whitelist_in_gateway_multiview_and_pipeline_v8(self):
        gw = _load_module("gateway_client_test_mod", DISTILLER_SCRIPTS / "gateway_client.py")
        mv = _load_module("multiview_tool_test_mod", MULTIVIEW_SCRIPTS / "multiview_tool.py")
        if str(DISTILLER_SCRIPTS) not in sys.path:
            sys.path.insert(0, str(DISTILLER_SCRIPTS))
        from distiller_core import pipeline_v8  # type: ignore

        with self.assertRaises(RuntimeError):
            gw.download_image_bytes({"url": "file:///etc/passwd"}, [])
        with self.assertRaises(RuntimeError):
            mv.download_image_bytes({"url": "file:///etc/passwd"}, [])
        self.assertFalse(pipeline_v8._check_http_ok("file:///etc/passwd"))
        self.assertFalse(pipeline_v8._notify_tracker_pause("file:///etc/passwd"))

    def test_govern_jd_visual_assets_age_regex_and_explicit_site_disable(self):
        gov = _load_module("govern_jd_test_mod", SCRIPTS_DIR / "govern_jd_visual_assets.py")
        self.assertEqual(
            gov._replace_age_tokens("一位15岁女生与约24岁青年和50岁男士，保留150岁", "", "20岁"),
            "一位20岁女生与约20岁青年和20岁男士，保留150岁",
        )

        conn = sqlite3.connect(":memory:")
        conn.executescript(
            """
            CREATE TABLE jd_visual_assets (
                id INTEGER PRIMARY KEY, asset_uid TEXT, asset_kind TEXT,
                enabled INTEGER, prompt_text TEXT, meta_json TEXT, updated_at INTEGER
            );
            CREATE TABLE ai_provider_sites (
                id INTEGER PRIMARY KEY, name TEXT, enabled INTEGER, priority INTEGER, updated_at INTEGER
            );
            INSERT INTO ai_provider_sites (id, name, enabled, priority, updated_at) VALUES (1, 'primary', 1, 10, 0);
            INSERT INTO ai_provider_sites (id, name, enabled, priority, updated_at) VALUES (2, 'backup', 1, 5, 0);
            """
        )
        # 默认不停用任何站点
        plan_default = gov.build_governance_plan(conn)
        self.assertEqual(plan_default["site_updates"], [])

        # 显式传入 --disable-site-id 仅停用指定站点
        plan_explicit = gov.build_governance_plan(conn, disable_site_ids=[2])
        self.assertEqual([s["id"] for s in plan_explicit["site_updates"]], [2])
        conn.close()

    def test_nginx_pull_backup_fast_sync_and_gitignore_hardening(self):
        nginx_txt = (REPO_ROOT / "deploy" / "nginx.conf.example").read_text(encoding="utf-8")
        self.assertIn("server_tokens off;", nginx_txt)
        self.assertIn('Strict-Transport-Security "max-age=31536000; includeSubDomains" always;', nginx_txt)
        self.assertIn("location ~ ^/api/(admin/auth|auth|login)(/|$)", nginx_txt)
        self.assertIn("client_max_body_size 1m;", nginx_txt)
        self.assertIn("proxy_buffering on;", nginx_txt)
        self.assertIn("proxy_buffering off;", nginx_txt)
        # 每个 proxy_pass 所在 location 块都必须有 proxy_set_header Connection "";
        loc_blocks = re.findall(r"location[^{]*\{[^}]*\}", nginx_txt)
        proxy_blocks = [b for b in loc_blocks if "proxy_pass " in b]
        self.assertGreaterEqual(len(proxy_blocks), 6)
        for block in proxy_blocks:
            self.assertIn('proxy_set_header Connection "";', block)

        pull_txt = (REPO_ROOT / "deploy" / "pull-backup.sh").read_text(encoding="utf-8")
        self.assertIn('"${SSH[@]}" "$HOST" "$LATEST_NAME" | tar -C "$stage" -xf -', pull_txt)

        # 验证 fast-sync.sh 对中文及含空格路径的自动模块识别（在独立临时 git 仓库运行 --dry-run）
        with tempfile.TemporaryDirectory() as tmp:
            fake_repo = Path(tmp)
            (fake_repo / "deploy").mkdir()
            (fake_repo / "admin-web").mkdir()
            script_copy = fake_repo / "deploy" / "fast-sync.sh"
            script_copy.write_text((REPO_ROOT / "deploy" / "fast-sync.sh").read_text(encoding="utf-8"), encoding="utf-8")
            subprocess.run(["git", "-C", str(fake_repo), "init", "-q"], check=True)
            subprocess.run(["git", "-C", str(fake_repo), "config", "user.email", "t@example.com"], check=True)
            subprocess.run(["git", "-C", str(fake_repo), "config", "user.name", "t"], check=True)
            subprocess.run(["git", "-C", str(fake_repo), "add", "deploy/fast-sync.sh"], check=True)
            subprocess.run(["git", "-C", str(fake_repo), "commit", "-q", "-m", "init"], check=True)
            # 新建含中文与空格的未跟踪文件
            (fake_repo / "admin-web" / "测试 文件.txt").write_text("hi", encoding="utf-8")
            res = subprocess.run(["bash", str(script_copy), "--dry-run"], capture_output=True, text=True, check=False)
            self.assertEqual(res.returncode, 0, res.stderr)
            self.assertIn("admin-web", res.stdout)

        # 验证 .gitignore 忽略目标敏感/数据库/归档文件
        for sample in (
            "deploy/env.production",
            "cert.pem",
            "tls.key",
            "bundle.p12",
            "local.sqlite",
            "local.sqlite3",
            "database.dump",
        ):
            chk = subprocess.run(
                ["git", "-C", str(REPO_ROOT), "check-ignore", "-q", sample],
                check=False,
            )
            self.assertEqual(chk.returncode, 0, f".gitignore 未忽略 {sample}")

        # 验证 pro6000 shell 脚本中的安全修复项与嵌入 Python 语法合法
        pro6000_txt = (DISTILLER_SCRIPTS / "pro6000_server" / "run_curated_2h_batch_pro6000.sh").read_text(encoding="utf-8")
        self.assertIn("shlex.quote(upload_py)", pro6000_txt)
        self.assertIn("_safe_extract_tar(tf, stage_dir)", pro6000_txt)
        self.assertNotIn("tf.extractall(stage_dir)", pro6000_txt)

        start_sh = (DISTILLER_SCRIPTS / "pro6000_server" / "start_fast_vision_6006.sh").read_text(encoding="utf-8")
        self.assertIn('VISION_BIND_HOST="${VISION_BIND_HOST:-127.0.0.1}"', start_sh)
        self.assertNotIn("--host 0.0.0.0", start_sh)

        tunnel_sh = (DISTILLER_SCRIPTS / "pro6000_server" / "deploy_and_tunnel_pro6000.sh").read_text(encoding="utf-8")
        self.assertIn("StrictHostKeyChecking accept-new", tunnel_sh)
        self.assertNotIn("StrictHostKeyChecking no", tunnel_sh)
        self.assertNotIn("UserKnownHostsFile /dev/null", tunnel_sh)
        self.assertNotIn("cp -rn /root/autodl-tmp/. \"${target_data}/\" 2>/dev/null || true", tunnel_sh)

    def test_local_mac_vlm_server_security_boundaries(self):
        import types

        class _FakeHTTPException(Exception):
            def __init__(self, status_code: int = 500, detail: str = "") -> None:
                super().__init__(detail)
                self.status_code = status_code
                self.detail = detail

        fake_fastapi = types.ModuleType("fastapi")
        fake_fastapi.FastAPI = object
        fake_fastapi.File = lambda *a, **kw: None
        fake_fastapi.Form = lambda *a, **kw: None
        fake_fastapi.Header = lambda *a, **kw: None
        fake_fastapi.HTTPException = _FakeHTTPException
        fake_fastapi.UploadFile = object

        fake_mlx = types.ModuleType("mlx")
        fake_mlx_core = types.ModuleType("mlx.core")
        fake_mlx_core.clear_cache = lambda: None
        fake_mlx.core = fake_mlx_core

        fake_mlx_vlm = types.ModuleType("mlx_vlm")
        fake_mlx_vlm.generate = lambda *a, **kw: None
        fake_mlx_vlm.load = lambda *a, **kw: (None, None)
        fake_mlx_prompt = types.ModuleType("mlx_vlm.prompt_utils")
        fake_mlx_prompt.apply_chat_template = lambda *a, **kw: ""
        fake_mlx_utils = types.ModuleType("mlx_vlm.utils")
        fake_mlx_utils.load_config = lambda *a, **kw: {}

        fake_uvicorn = types.ModuleType("uvicorn")

        stubs = {
            "fastapi": fake_fastapi,
            "mlx": fake_mlx,
            "mlx.core": fake_mlx_core,
            "mlx_vlm": fake_mlx_vlm,
            "mlx_vlm.prompt_utils": fake_mlx_prompt,
            "mlx_vlm.utils": fake_mlx_utils,
            "uvicorn": fake_uvicorn,
        }
        with mock.patch.dict(sys.modules, stubs):
            mod = _load_module("local_mac_vlm_server_test_mod", DISTILLER_SCRIPTS / "local_mac_vlm_server.py")
            with mock.patch.dict(os.environ, {"VISION_API_TOKEN": "mac-tok"}, clear=False):
                mod._verify_vision_api_token("Bearer mac-tok")
                with self.assertRaises(_FakeHTTPException) as cm_401:
                    mod._verify_vision_api_token("Bearer bad")
                self.assertEqual(cm_401.exception.status_code, 401)

            with tempfile.TemporaryDirectory() as tmp:
                allowed = Path(tmp) / "ok_dir"
                allowed.mkdir()
                img_f = allowed / "sample.png"
                img_f.write_bytes(b"png")
                with mock.patch.dict(os.environ, {"ALLOWED_LOCAL_IMAGE_DIRS": str(allowed)}, clear=False):
                    self.assertEqual(mod._validate_local_image_path(str(img_f)), img_f.resolve())
                    with self.assertRaises(_FakeHTTPException) as cm_403:
                        mod._validate_local_image_path("/etc/passwd")
                    self.assertEqual(cm_403.exception.status_code, 403)
                    with self.assertRaises(_FakeHTTPException) as cm_trav:
                        mod._validate_local_image_path(str(allowed / ".." / "escape.png"))
                    self.assertEqual(cm_trav.exception.status_code, 403)


if __name__ == "__main__":
    unittest.main()
