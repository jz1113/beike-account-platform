"""本地启动器跨语言 PID 校验、过期清理与端口兜底停服回归测试。"""
import json
import os
import signal
import socket
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path
from unittest import mock

SCRIPTS_DIR = Path(__file__).resolve().parents[2] / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import launcher_state  # noqa: E402
import stop  # noqa: E402


class LauncherLifecycleTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.runtime = self.root / ".runtime"
        self.backend_dir = self.root / "backend"
        self.backend_dir.mkdir(parents=True)
        self.runtime.mkdir(parents=True)

        patches = [
            mock.patch.object(launcher_state, "ROOT", self.root),
            mock.patch.object(launcher_state, "RUNTIME", self.runtime),
            mock.patch.object(stop, "RUNTIME", self.runtime),
        ]
        for p in patches:
            p.start()
            self.addCleanup(p.stop)

    def _spawn_session(self, cmd, cwd=None):
        proc = subprocess.Popen(
            cmd,
            cwd=str(cwd or self.backend_dir),
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            start_new_session=True,
        )

        def cleanup():
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except (ProcessLookupError, PermissionError):
                pass
            if proc.stdout:
                proc.stdout.close()
            if proc.stderr:
                proc.stderr.close()
            try:
                proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                pass

        self.addCleanup(cleanup)
        return proc

    def test_cross_locale_record_and_stop(self):
        proc = self._spawn_session(["/bin/sh", "-c", "sleep 30 & wait"])
        time.sleep(0.1)

        with mock.patch.dict(os.environ, {"LANG": "C", "LC_ALL": "C"}):
            launcher_state.record_process("backend", proc.pid)

        pid_file = self.runtime / "backend.pid"
        record = json.loads(pid_file.read_text(encoding="utf-8"))

        with mock.patch.dict(os.environ, {"LANG": "zh_CN.UTF-8", "LC_ALL": "zh_CN.UTF-8"}):
            self.assertTrue(
                launcher_state.process_matches("backend", proc.pid, record["started"])
            )
            self.assertTrue(stop.stop_target("backend", "统一后端"))

        proc.wait(timeout=3)
        self.assertFalse(pid_file.exists())
        with self.assertRaises(ProcessLookupError):
            os.killpg(proc.pid, 0)

    def test_legacy_zh_cn_pid_file_compatible(self):
        proc = self._spawn_session(["/bin/sleep", "30"])
        zh_started = launcher_state.process_field(proc.pid, "lstart", locale="zh_CN.UTF-8")
        pid_file = self.runtime / "backend.pid"
        pid_file.write_text(
            json.dumps({"pid": proc.pid, "started": zh_started}),
            encoding="utf-8",
        )

        with mock.patch.dict(os.environ, {"LANG": "C", "LC_ALL": "C"}):
            self.assertTrue(launcher_state.process_matches("backend", proc.pid, zh_started))
            self.assertTrue(stop.stop_target("backend", "统一后端"))

        proc.wait(timeout=3)
        self.assertFalse(pid_file.exists())
        with self.assertRaises(ProcessLookupError):
            os.killpg(proc.pid, 0)

    def test_stale_or_reused_pid_is_not_killed_and_cleaned(self):
        pid_file = self.runtime / "backend.pid"
        pid_file.write_text(
            json.dumps({"pid": os.getpid(), "started": "Mon Jan  1 00:00:00 2020"}),
            encoding="utf-8",
        )

        self.assertTrue(stop.stop_target("backend", "统一后端"))
        self.assertFalse(pid_file.exists())
        os.kill(os.getpid(), 0)

    def test_missing_pid_recovers_repo_port_listener(self):
        server_code = (
            "# novel-server\n"
            "import socket, time\n"
            "s = socket.socket()\n"
            "s.bind(('127.0.0.1', 0))\n"
            "s.listen(1)\n"
            "print(s.getsockname()[1], flush=True)\n"
            "time.sleep(30)\n"
        )
        proc = self._spawn_session([sys.executable, "-c", server_code], cwd=self.backend_dir)
        port_line = proc.stdout.readline().strip()
        self.assertTrue(port_line.isdigit(), f"未获取到测试监听端口: {port_line!r}")
        port = int(port_line)

        with mock.patch.dict(launcher_state.PORTS, {"backend": port}):
            self.assertTrue(stop.stop_target("backend", "统一后端"))

        proc.wait(timeout=3)
        with socket.socket() as probe:
            self.assertNotEqual(probe.connect_ex(("127.0.0.1", port)), 0)

    def test_unrelated_port_listener_without_marker_is_not_killed(self):
        server_code = (
            "import socket, time\n"
            "s = socket.socket()\n"
            "s.bind(('127.0.0.1', 0))\n"
            "s.listen(1)\n"
            "print(s.getsockname()[1], flush=True)\n"
            "time.sleep(30)\n"
        )
        proc = self._spawn_session([sys.executable, "-c", server_code], cwd=self.backend_dir)
        port_line = proc.stdout.readline().strip()
        self.assertTrue(port_line.isdigit(), f"未获取到测试监听端口: {port_line!r}")
        port = int(port_line)

        with mock.patch.dict(launcher_state.PORTS, {"backend": port}):
            self.assertEqual(launcher_state.repo_port_targets("backend"), [])
            self.assertTrue(stop.stop_target("backend", "统一后端"))

        self.assertIsNone(proc.poll())
        with socket.socket() as probe:
            self.assertEqual(probe.connect_ex(("127.0.0.1", port)), 0)

    def test_repo_port_targets_does_not_mark_unrelated_group_leader_as_pgid(self):
        fake_lsof = mock.Mock(stdout="4200\n")
        with mock.patch.object(launcher_state.shutil, "which", return_value="/usr/sbin/lsof"), \
             mock.patch.object(launcher_state.subprocess, "run", return_value=fake_lsof), \
             mock.patch.object(launcher_state, "process_cwd", return_value=self.backend_dir), \
             mock.patch.object(launcher_state.os, "getpgid", return_value=4100), \
             mock.patch.object(launcher_state.os, "getpgrp", return_value=9999), \
             mock.patch.object(
                 launcher_state,
                 "process_field",
                 side_effect=lambda pid, field, locale="C": (
                     "/repo/backend/bin/novel-server" if pid == 4200 else "/bin/zsh"
                 ),
             ):
            self.assertEqual(launcher_state.repo_port_targets("backend"), [(4200, False)])

    def test_reused_pid_with_mismatched_started_returns_false_without_fuzzy_fallback(self):
        with mock.patch.object(launcher_state.os, "getpgid", return_value=5000), \
             mock.patch.object(launcher_state, "process_field", return_value="Tue Dec  1 12:00:00 2026"), \
             mock.patch.object(launcher_state, "matches_cwd_and_command", return_value=True) as fuzzy:
            self.assertFalse(
                launcher_state.process_matches("backend", 5000, "Mon Jan  1 00:00:00 2020")
            )
            fuzzy.assert_not_called()

    def test_target_alive_treats_zombie_process_group_as_not_alive(self):
        proc = subprocess.Popen(["/bin/sh", "-c", "exit 0"], start_new_session=True)
        try:
            time.sleep(0.15)
            self.assertFalse(stop.target_alive(proc.pid, True))
        finally:
            proc.wait(timeout=3)

    def test_start_stops_unhealthy_backend_and_creator_before_relaunch(self):
        import start  # noqa: E402

        creator_dir = self.root / "creator"
        creator_dir.mkdir(parents=True)
        (creator_dir / "go.mod").write_text("module test\n", encoding="utf-8")
        backend_bin = self.backend_dir / "bin" / "novel-server"
        backend_bin.parent.mkdir(parents=True)
        backend_bin.write_text("#!/bin/sh\n", encoding="utf-8")

        api_calls = iter([False, True])
        web_calls = iter([False, True])
        creator_calls = iter([False, True])

        with mock.patch.object(start, "ROOT", self.root), \
             mock.patch.object(start, "RUNTIME", self.runtime), \
             mock.patch.object(start, "BACKEND_DIR", self.backend_dir), \
             mock.patch.object(start, "BACKEND_BIN", backend_bin), \
             mock.patch.object(start, "ADMIN_WEB_DIR", self.root / "admin-web"), \
             mock.patch.object(start, "CREATOR_DIR", creator_dir), \
             mock.patch.object(start, "api_alive", side_effect=lambda: next(api_calls)), \
             mock.patch.object(start, "web_alive", side_effect=lambda: next(web_calls)), \
             mock.patch.object(start, "creator_alive", side_effect=lambda: next(creator_calls)), \
             mock.patch.object(start.shutil, "which", side_effect=lambda name, path=None: None if name == "go" else "/usr/bin/npx"), \
             mock.patch.object(start, "stop_target", return_value=True) as mock_stop, \
             mock.patch.object(start, "clean_frontend_caches"), \
             mock.patch.object(start, "launch_process", return_value=12345):
            rc = start.main()
        self.assertEqual(rc, 0)
        stopped_names = [call.args[0] for call in mock_stop.call_args_list]
        self.assertEqual(stopped_names, ["backend", "frontend", "creator"])
