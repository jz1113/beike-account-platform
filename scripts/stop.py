#!/usr/bin/env python3
"""
贝壳AIGC内容管理平台 - 一键安全停服脚本
仅终止 .runtime/*.pid 中记录的独立会话进程组，安全释放端口并保护 SQLite WAL 数据。
"""
import os
import pathlib
import signal
import subprocess
import sys
import time

ROOT = pathlib.Path(__file__).resolve().parent.parent
RUNTIME = ROOT / ".runtime"


def pid_alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def read_command(pid: int) -> str:
    res = subprocess.run(
        ["ps", "-p", str(pid), "-o", "command="],
        capture_output=True,
        text=True,
        check=False,
    )
    return res.stdout.strip()


def stop_target(name: str, label: str, keywords: tuple) -> None:
    pid_file = RUNTIME / f"{name}.pid"
    if not pid_file.exists():
        print(f"• {label}：未发现运行中的 PID 记录")
        return

    raw = pid_file.read_text(encoding="utf-8", errors="ignore").strip()
    if not raw.isdigit():
        pid_file.unlink(missing_ok=True)
        print(f"• {label}：PID 记录无效，已清理")
        return

    pid = int(raw)
    if not pid_alive(pid):
        pid_file.unlink(missing_ok=True)
        print(f"• {label}（PID {pid}）已不在运行，已清理 PID 文件")
        return

    cmd = read_command(pid)
    if cmd and not any(k in cmd for k in keywords):
        print(f"⚠ {label}：PID {pid} 命令不匹配（{cmd}），已跳过防止误杀")
        return

    try:
        os.killpg(pid, signal.SIGTERM)
    except ProcessLookupError:
        pid_file.unlink(missing_ok=True)
        print(f"✔ {label} 已停止")
        return
    except PermissionError:
        os.kill(pid, signal.SIGTERM)

    for _ in range(50):
        if not pid_alive(pid):
            pid_file.unlink(missing_ok=True)
            print(f"✔ {label}（PID {pid}）已安全停止")
            return
        time.sleep(0.1)

    # 超时强制清理进程组
    try:
        os.killpg(pid, signal.SIGKILL)
    except OSError:
        try:
            os.kill(pid, signal.SIGKILL)
        except OSError:
            pass
    pid_file.unlink(missing_ok=True)
    print(f"✔ {label}（PID {pid}）已强制结束")


def main() -> int:
    if not RUNTIME.exists():
        print("• 当前暂无启动器运行记录")
        return 0
    stop_target("creator", "贝壳AGI创作门户前端 (:5173)", ("vite", "pnpm", "node", "5173"))
    stop_target("yuntu", "旧版云图门户前端 (:5173)", ("vite", "pnpm", "node", "5173"))
    stop_target("frontend", "贝壳AGI管理中心前端 (:5174)", ("max", "node", "npx"))
    stop_target("backend", "双域融合 Go 后端 (:8080)", ("novel-server",))
    return 0


if __name__ == "__main__":
    sys.exit(main())
