#!/usr/bin/env python3
"""
贝壳AIGC内容管理平台 - 一键安全停服脚本
仅终止 .runtime/*.pid 中记录的独立会话进程组，安全释放端口并保护 SQLite WAL 数据。
"""
import os
import json
import signal
import sys
import time

from launcher_state import RUNTIME, launcher_lock, process_matches


def pid_alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def stop_target(name: str, label: str) -> bool:
    path = RUNTIME / f"{name}.pid"
    if not path.exists():
        return True
    try:
        record = json.loads(path.read_text(encoding="utf-8"))
        pid = record if type(record) is int else record["pid"]
        started = None if type(record) is int else record["started"]
        if type(pid) is not int or pid <= 1:
            raise ValueError
    except (ValueError, KeyError, TypeError):
        print(f"⚠ {label}：PID 记录无效，已跳过")
        return False
    try:
        if pid_alive(pid):
            if not process_matches(name, pid, started):
                print(f"⚠ {label}：进程身份已变化，已跳过")
                return False
            os.killpg(pid, signal.SIGTERM)
            for _ in range(50):
                if not pid_alive(pid):
                    break
                time.sleep(0.1)
            else:
                if not process_matches(name, pid, started):
                    return False
                os.killpg(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    except PermissionError:
        print(f"⚠ {label}：当前用户无法停止进程")
        return False
    path.unlink(missing_ok=True)
    print(f"✔ {label} 已停止")
    return True


def main() -> int:
    if not RUNTIME.exists():
        print("• 当前暂无启动器运行记录")
        return 0
    results = [stop_target(name, label) for name, label in (
        ("creator", "创作门户"), ("yuntu", "旧版创作门户"),
        ("frontend", "管理中心"), ("backend", "统一后端"),
    )]
    return 0 if all(results) else 1


if __name__ == "__main__":
    with launcher_lock():
        sys.exit(main())
