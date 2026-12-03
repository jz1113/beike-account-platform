#!/usr/bin/env python3
"""
贝壳AIGC内容管理平台 - 一键安全停服脚本
优先终止 .runtime/*.pid 中记录的独立会话进程组，并兜底回收归属当前仓库的残留监听端口进程。
"""
import json
import os
import signal
import subprocess
import sys
import time

from launcher_state import RUNTIME, launcher_lock, process_matches, repo_port_targets


def _has_live_non_zombie(target_id: int, is_pgid: bool) -> bool:
    flag = "-g" if is_pgid else "-p"
    res = subprocess.run(
        ["ps", flag, str(target_id), "-o", "stat="],
        capture_output=True,
        text=True,
        check=False,
    )
    return any(
        line.strip() and not line.strip().startswith("Z")
        for line in res.stdout.splitlines()
    )


def target_alive(target_id: int, is_pgid: bool) -> bool:
    try:
        if is_pgid:
            os.killpg(target_id, 0)
        else:
            os.kill(target_id, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return _has_live_non_zombie(target_id, is_pgid)
    return True if is_pgid else _has_live_non_zombie(target_id, False)


def send_signal(target_id: int, is_pgid: bool, sig: int) -> None:
    if is_pgid:
        os.killpg(target_id, sig)
    else:
        os.kill(target_id, sig)


def terminate_target(target_id: int, is_pgid: bool) -> bool:
    try:
        if not target_alive(target_id, is_pgid):
            return True
        send_signal(target_id, is_pgid, signal.SIGTERM)
        for _ in range(50):
            if not target_alive(target_id, is_pgid):
                return True
            time.sleep(0.1)
        send_signal(target_id, is_pgid, signal.SIGKILL)
        for _ in range(10):
            if not target_alive(target_id, is_pgid):
                return True
            time.sleep(0.05)
        return not target_alive(target_id, is_pgid)
    except ProcessLookupError:
        return True
    except PermissionError:
        return not target_alive(target_id, is_pgid)


def stop_target(name: str, label: str) -> bool:
    path = RUNTIME / f"{name}.pid"
    had_pid_file = path.exists()
    stopped_any = False

    if had_pid_file:
        pid = None
        started = None
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
            pid = record if type(record) is int else record["pid"]
            started = None if type(record) is int else record.get("started")
            if type(pid) is not int or pid <= 1:
                raise ValueError
        except (ValueError, KeyError, TypeError):
            print(f"• {label}：已清理无效的 PID 记录")
            path.unlink(missing_ok=True)
            pid = None

        if pid is not None:
            try:
                if target_alive(pid, False):
                    if process_matches(name, pid, started):
                        if not terminate_target(pid, True):
                            print(f"⚠ {label}：当前用户无法停止进程 (PID {pid})")
                            return False
                        stopped_any = True
                    else:
                        print(f"• {label}：旧 PID {pid} 已非本服务进程，已清理过期记录")
            except ProcessLookupError:
                pass
            path.unlink(missing_ok=True)

    for target_id, is_pgid in repo_port_targets(name):
        if not terminate_target(target_id, is_pgid):
            print(f"⚠ {label}：无法停止残留端口监听进程 (PID {target_id})")
            return False
        stopped_any = True

    if stopped_any or (had_pid_file and name != "yuntu"):
        print(f"✔ {label} 已停止")
    return True


def main() -> int:
    RUNTIME.mkdir(parents=True, exist_ok=True)
    results = [
        stop_target(name, label)
        for name, label in (
            ("creator", "创作门户"),
            ("yuntu", "旧版创作门户"),
            ("frontend", "管理中心"),
            ("backend", "统一后端"),
        )
    ]
    return 0 if all(results) else 1


if __name__ == "__main__":
    with launcher_lock():
        sys.exit(main())
