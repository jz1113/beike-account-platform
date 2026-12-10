"""发版目录与本地发布包自动清理脚本单元测试。"""
import fcntl
import http.server
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import threading
import time
import unittest

DEPLOY = pathlib.Path(__file__).resolve().parents[1]
SCRIPT = DEPLOY / "prune_releases.py"


def make_release_dir(releases_dir: pathlib.Path, name: str, with_binary: bool = True) -> pathlib.Path:
    rel = releases_dir / name
    backend = rel / "backend"
    backend.mkdir(parents=True, exist_ok=True)
    if with_binary:
        (backend / "novel-server").write_bytes(b"ELF")
    return rel


class _ReadyHandler(http.server.BaseHTTPRequestHandler):
    status_code = 200
    payload = {"success": True, "code": 0}

    def do_GET(self):  # noqa: N802
        body = json.dumps(self.payload).encode("utf-8")
        self.send_response(self.status_code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format, *args):  # noqa: A002
        return


class PruneReleasesTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = pathlib.Path(tmp.name)
        self.server_root = self.root / "opt" / "beike-aigc"
        self.releases_dir = self.server_root / "releases"
        self.releases_dir.mkdir(parents=True)
        self.local_dir = self.root / "release"
        self.local_dir.mkdir()
        self.tmp_dir = self.root / "tmp"
        self.tmp_dir.mkdir()

    def run_cli(self, *args: str) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [sys.executable, str(SCRIPT), *args],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_keep_one_preserves_current_even_if_newer_inactive_dir_exists(self):
        old_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-161109")
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        newer_failed = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-163000")
        staging = self.releases_dir / "beike-aigc-linux-amd64-20261205-164000.staging-99"
        staging.mkdir()
        (self.server_root / "current").symlink_to(active_dir)

        stale_tar = self.tmp_dir / "beike-aigc-linux-amd64-20261205-161109.tar.gz"
        stale_sha = self.tmp_dir / "beike-aigc-linux-amd64-20261205-161109.tar.gz.sha256"
        other_tmp = self.tmp_dir / "unrelated.tar.gz"
        stale_tar.write_bytes(b"x")
        stale_sha.write_text("abc\n", encoding="utf-8")
        other_tmp.write_bytes(b"y")

        res = self.run_cli(
            "--server-root", str(self.server_root),
            "--keep", "1",
            "--clean-tmp",
            "--tmp-dir", str(self.tmp_dir),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertTrue(active_dir.is_dir())
        self.assertFalse(old_dir.exists())
        self.assertFalse(newer_failed.exists())
        self.assertTrue(staging.is_dir())
        self.assertFalse(stale_tar.exists())
        self.assertFalse(stale_sha.exists())
        self.assertTrue(other_tmp.is_file())

    def test_refuses_without_current_symlink_or_binary(self):
        rel = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-161109")
        res_no_link = self.run_cli("--server-root", str(self.server_root), "--keep", "1")
        self.assertNotEqual(res_no_link.returncode, 0)
        self.assertTrue(rel.is_dir())

        no_bin = make_release_dir(
            self.releases_dir, "beike-aigc-linux-amd64-20261205-162000", with_binary=False
        )
        (self.server_root / "current").symlink_to(no_bin)
        res_no_bin = self.run_cli("--server-root", str(self.server_root), "--keep", "1")
        self.assertNotEqual(res_no_bin.returncode, 0)
        self.assertTrue(rel.is_dir())
        self.assertTrue(no_bin.is_dir())

    def test_skips_gracefully_when_release_lock_held(self):
        old_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-161109")
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        (self.server_root / "current").symlink_to(active_dir)

        lock_path = self.server_root / ".release.lock"
        with lock_path.open("a+", encoding="utf-8") as lock_file:
            fcntl.flock(lock_file.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            try:
                res = self.run_cli("--server-root", str(self.server_root), "--keep", "1")
            finally:
                fcntl.flock(lock_file.fileno(), fcntl.LOCK_UN)

        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertIn("跳过", res.stdout)
        self.assertTrue(old_dir.is_dir())
        self.assertTrue(active_dir.is_dir())

    def test_require_ready_aborts_when_probe_fails_and_succeeds_when_200(self):
        old_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-161109")
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        (self.server_root / "current").symlink_to(active_dir)

        class FailHandler(_ReadyHandler):
            status_code = 503
            payload = {"success": False}

        srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), FailHandler)
        thread = threading.Thread(target=srv.serve_forever, daemon=True)
        thread.start()
        try:
            url = f"http://127.0.0.1:{srv.server_address[1]}/api/ready"
            res_fail = self.run_cli(
                "--server-root", str(self.server_root),
                "--keep", "1",
                "--require-ready", url,
            )
            self.assertNotEqual(res_fail.returncode, 0)
            self.assertTrue(old_dir.is_dir())
        finally:
            srv.shutdown()
            srv.server_close()

        srv_ok = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _ReadyHandler)
        thread_ok = threading.Thread(target=srv_ok.serve_forever, daemon=True)
        thread_ok.start()
        try:
            url_ok = f"http://127.0.0.1:{srv_ok.server_address[1]}/api/ready"
            res_ok = self.run_cli(
                "--server-root", str(self.server_root),
                "--keep", "1",
                "--require-ready", url_ok,
            )
            self.assertEqual(res_ok.returncode, 0, res_ok.stderr)
            self.assertFalse(old_dir.exists())
            self.assertTrue(active_dir.is_dir())
        finally:
            srv_ok.shutdown()
            srv_ok.server_close()

    def test_local_dir_keep_one_ignores_build_dir_and_requires_sha256(self):
        old_name = "beike-aigc-linux-amd64-20261204-152828.tar.gz"
        new_name = "beike-aigc-linux-amd64-20261205-161109.tar.gz"
        (self.local_dir / old_name).write_bytes(b"old")
        (self.local_dir / f"{old_name}.sha256").write_text("111  old\n", encoding="utf-8")
        (self.local_dir / new_name).write_bytes(b"new")
        build_dir = self.local_dir / ".build.XYZ"
        build_dir.mkdir()
        (build_dir / "temp.txt").write_text("keep", encoding="utf-8")

        res_no_sha = self.run_cli("--local-dir", str(self.local_dir), "--keep", "1")
        self.assertNotEqual(res_no_sha.returncode, 0)
        self.assertTrue((self.local_dir / old_name).is_file())

        (self.local_dir / f"{new_name}.sha256").write_text("222  new\n", encoding="utf-8")
        res_ok = self.run_cli("--local-dir", str(self.local_dir), "--keep", "1")
        self.assertEqual(res_ok.returncode, 0, res_ok.stderr)
        self.assertFalse((self.local_dir / old_name).exists())
        self.assertFalse((self.local_dir / f"{old_name}.sha256").exists())
        self.assertTrue((self.local_dir / new_name).is_file())
        self.assertTrue((self.local_dir / f"{new_name}.sha256").is_file())
        self.assertTrue(build_dir.is_dir())

    def test_clean_tmp_respects_tmp_min_age(self):
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        (self.server_root / "current").symlink_to(active_dir)

        fresh_tar = self.tmp_dir / "beike-aigc-linux-amd64-20261205-163000.tar.gz"
        old_tar = self.tmp_dir / "beike-aigc-linux-amd64-20261205-161000.tar.gz"
        fresh_tar.write_bytes(b"fresh")
        old_tar.write_bytes(b"old")
        stale_ts = time.time() - 7200
        os.utime(old_tar, (stale_ts, stale_ts))

        res = self.run_cli(
            "--server-root", str(self.server_root),
            "--keep", "1",
            "--clean-tmp",
            "--tmp-min-age", "3600",
            "--tmp-dir", str(self.tmp_dir),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertTrue(fresh_tar.is_file())
        self.assertFalse(old_tar.exists())

    def test_held_lock_succeeds_inside_outer_flock(self):
        old_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-161109")
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        (self.server_root / "current").symlink_to(active_dir)

        lock_path = self.server_root / ".release.lock"
        with lock_path.open("a+", encoding="utf-8") as lock_file:
            fcntl.flock(lock_file.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            try:
                res = self.run_cli(
                    "--server-root", str(self.server_root),
                    "--keep", "1",
                    "--held-lock",
                )
            finally:
                fcntl.flock(lock_file.fileno(), fcntl.LOCK_UN)

        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertFalse(old_dir.exists())
        self.assertTrue(active_dir.is_dir())

    def test_clean_tmp_removes_expired_deploy_and_unit_backup_dirs(self):
        active_dir = make_release_dir(self.releases_dir, "beike-aigc-linux-amd64-20261205-162000")
        (self.server_root / "current").symlink_to(active_dir)

        old_stage = self.tmp_dir / ".beike-deploy-release1-1234"
        fresh_stage = self.tmp_dir / ".beike-deploy-release2-5678"
        old_unit = self.tmp_dir / ".beike-unit-backup-1234"
        fresh_unit = self.tmp_dir / ".beike-unit-backup-5678"
        unrelated_dir = self.tmp_dir / ".other-tmp-dir"
        target_outside = self.root / "outside_target"
        target_outside.mkdir()
        symlink_stage = self.tmp_dir / ".beike-deploy-symlink-9999"
        symlink_stage.symlink_to(target_outside)

        for d in (old_stage, fresh_stage, old_unit, fresh_unit, unrelated_dir):
            d.mkdir()
            (d / "f.txt").write_text("x", encoding="utf-8")

        stale_ts = time.time() - 7200
        os.utime(old_stage, (stale_ts, stale_ts))
        os.utime(old_unit, (stale_ts, stale_ts))
        os.utime(unrelated_dir, (stale_ts, stale_ts))

        res = self.run_cli(
            "--server-root", str(self.server_root),
            "--keep", "1",
            "--clean-tmp",
            "--tmp-min-age", "3600",
            "--tmp-dir", str(self.tmp_dir),
        )
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertFalse(old_stage.exists())
        self.assertFalse(old_unit.exists())
        self.assertTrue(fresh_stage.is_dir())
        self.assertTrue(fresh_unit.is_dir())
        self.assertTrue(unrelated_dir.is_dir())
        self.assertTrue(symlink_stage.is_symlink())
        self.assertTrue(target_outside.is_dir())


if __name__ == "__main__":
    unittest.main()
