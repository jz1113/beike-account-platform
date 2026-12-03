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
