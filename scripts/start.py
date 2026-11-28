#!/usr/bin/env python3
"""
贝壳AIGC内容管理平台 - 一键启动守护脚本
检测前后端端口并拉起独立会话进程，等待服务就绪。
"""
import os
import pathlib
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
RUNTIME = ROOT / ".runtime"
BACKEND_DIR = ROOT / "backend"
BACKEND_BIN = BACKEND_DIR / "bin" / "novel-server"
FRONTEND_PORT = 5174


def build_env() -> dict:
    env = os.environ.copy()
    home = str(pathlib.Path.home())
    extra_paths = [
        os.path.join(home, ".local", "bin"),
        os.path.join(home, ".local", "go", "bin"),
        "/opt/homebrew/bin",
        "/usr/local/bin",
        "/usr/bin",
        "/bin",
        "/usr/sbin",
        "/sbin",
    ]
    cur_path = env.get("PATH", "")
    merged = os.pathsep.join(extra_paths + ([cur_path] if cur_path else []))
    env["PATH"] = merged
    return env


def api_alive() -> bool:
    req = urllib.request.Request("http://127.0.0.1:8080/api/currentUser")
    try:
        with urllib.request.urlopen(req, timeout=2) as resp:
            return resp.status in (200, 401)
    except urllib.error.HTTPError as e:
        return e.code in (200, 401)
    except OSError:
        return False


def web_alive() -> bool:
    req = urllib.request.Request(
        f"http://127.0.0.1:{FRONTEND_PORT}/",
        headers={"Accept": "text/html"},
    )
    try:
        with urllib.request.urlopen(req, timeout=2) as resp:
            return resp.status == 200
    except OSError:
        return False


def tail_log(path: pathlib.Path, lines: int = 20) -> str:
    if not path.exists():
        return "（暂无日志输出）"
    content = path.read_text(encoding="utf-8", errors="replace").splitlines()
    return "\n".join(content[-lines:]) if content else "（日志为空）"


def launch_process(name: str, cmd: list, cwd: pathlib.Path, env: dict) -> int:
    log_path = RUNTIME / f"{name}.log"
    with log_path.open("ab") as logf:
        proc = subprocess.Popen(
            cmd,
            cwd=str(cwd),
            env=env,
            stdin=subprocess.DEVNULL,
            stdout=logf,
            stderr=logf,
            start_new_session=True,
        )
    (RUNTIME / f"{name}.pid").write_text(str(proc.pid), encoding="utf-8")
    return proc.pid


def main() -> int:
    RUNTIME.mkdir(parents=True, exist_ok=True)
    env = build_env()

    backend_log = RUNTIME / "backend.log"
    frontend_log = RUNTIME / "frontend.log"

    # 1. 启动 Go 后端（:8080）
    if api_alive():
        print("✔ 后端服务 (:8080) 已在运行，跳过重复启动")
    else:
        if not BACKEND_BIN.exists():
            go_bin = shutil.which("go", path=env["PATH"])
            if not go_bin:
                print("❌ 未找到后端可执行文件且未检测到 Go 编译器，请先安装 Go。")
                return 1
            print("⏳ 正在编译 Go 后端二进制...")
            subprocess.run(
                [go_bin, "build", "-o", str(BACKEND_BIN), "./cmd/server"],
                cwd=str(BACKEND_DIR),
                env=env,
                check=True,
            )
        data_dir = BACKEND_DIR / "data"
        db_file = data_dir / "beike_aigc.db"
        if not db_file.exists() and (data_dir / "novel.db").exists():
            db_file = data_dir / "novel.db"
        pid = launch_process(
            "backend",
            [
                str(BACKEND_BIN),
                "-addr",
                ":8080",
                "-db",
                str(db_file),
                "-static",
                "../dist",
            ],
            BACKEND_DIR,
            env,
        )
        print(f"▶ 已启动 Go 后端 (:8080, PID {pid})")

    # 2. 启动前端开发服（:5174）
    if web_alive():
        print(f"✔ 前端服务 (:{FRONTEND_PORT}) 已在运行，跳过重复启动")
    else:
        npx_bin = shutil.which("npx", path=env["PATH"])
        if not npx_bin:
            print("❌ 未找到 npx，请确认 Node.js 已正确安装。")
            return 1
        fe_env = env.copy()
        fe_env.update(
            {
                "PORT": str(FRONTEND_PORT),
                "HOST": "127.0.0.1",
                "UMI_ENV": "dev",
                "MOCK": "none",
            }
        )
        pid = launch_process("frontend", [npx_bin, "max", "dev"], ROOT, fe_env)
        print(f"▶ 已启动前端开发服 (:{FRONTEND_PORT}, PID {pid})")

    # 3. 轮询等待两端就绪（最长 35 秒）
    print("⏳ 正在等待前后端就绪...")
    for _ in range(70):
        if api_alive() and web_alive():
            print("")
            print("✅ 贝壳AIGC内容管理平台启动成功！")
            print(f"   访问地址：http://127.0.0.1:{FRONTEND_PORT}")
            print("   后端网关：http://127.0.0.1:8080")
            print(f"   运行日志：{RUNTIME}")
            return 0
        time.sleep(0.5)

    print("❌ 启动超时（35s 内未全部就绪），请检查日志：")
    print("--- backend.log ---")
    print(tail_log(backend_log))
    print("--- frontend.log ---")
    print(tail_log(frontend_log))
    return 1


if __name__ == "__main__":
    sys.exit(main())
