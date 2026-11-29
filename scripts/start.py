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
ADMIN_WEB_DIR = ROOT / "admin-web"
CREATOR_DIR = ROOT / "creator"
FRONTEND_PORT = 5174
CREATOR_PORT = 5173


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
        f"http://127.0.0.1:{FRONTEND_PORT}/manage/",
        headers={"Accept": "text/html"},
    )
    try:
        with urllib.request.urlopen(req, timeout=2) as resp:
            return resp.status == 200
    except OSError:
        return False


def creator_alive() -> bool:
    if not CREATOR_DIR.exists():
        return True
    req = urllib.request.Request(
        f"http://127.0.0.1:{CREATOR_PORT}/",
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

    # 1. 启动双域融合 Go 后端（:8080）
    if api_alive():
        print("✔ 后端服务 (:8080) 已在运行，跳过重复启动")
    else:
        go_bin = shutil.which("go", path=env["PATH"])
        if go_bin:
            print("⏳ 正在编译双域融合 Go 后端二进制...")
            subprocess.run(
                [go_bin, "build", "-o", str(BACKEND_BIN), "./cmd/server"],
                cwd=str(BACKEND_DIR),
                env=env,
                check=True,
            )
        elif not BACKEND_BIN.exists():
            print("❌ 未找到后端可执行文件且未检测到 Go 编译器，请先安装 Go。")
            return 1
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
                "../admin-web/dist",
            ],
            BACKEND_DIR,
            env,
        )
        print(f"▶ 已启动双域融合 Go 后端 (:8080, PID {pid})")

    # 2. 启动管理中心与业务工作台前端开发服（:5174）
    npx_bin = shutil.which("npx", path=env["PATH"])
    if web_alive():
        print(f"✔ 管理中心前端 (:{FRONTEND_PORT}) 已在运行，跳过重复启动")
    else:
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
        pid = launch_process("frontend", [npx_bin, "max", "dev"], ADMIN_WEB_DIR, fe_env)
        print(f"▶ 已启动管理中心前端 (:{FRONTEND_PORT}, PID {pid})")

    # 3. 启动 AI 创作工作台前端开发服（:5173，经由 Vite 同源代理直连 :8080）
    creator_log = RUNTIME / "creator.log"
    if not CREATOR_DIR.exists():
        print("• 未检测到 creator 目录，跳过创作前端启动")
    elif creator_alive():
        print(f"✔ AI 创作工作台前端 (:{CREATOR_PORT}) 已在运行，跳过重复启动")
    else:
        if not npx_bin:
            print("❌ 未找到 npx，无法启动 AI 创作工作台前端。")
            return 1
        yt_env = env.copy()
        yt_env.update({"BEIKE_DEV_API_PORT": "8080"})
        pid = launch_process(
            "creator",
            [npx_bin, "--yes", "pnpm@10.13.1", "run", "dev:ui"],
            CREATOR_DIR,
            yt_env,
        )
        print(f"▶ 已启动 AI 创作工作台前端 (:{CREATOR_PORT}, PID {pid})")

    # 4. 轮询等待全栈就绪（最长 40 秒）
    print("⏳ 正在等待同源融合后端与双前端就绪...")
    for _ in range(80):
        if api_alive() and web_alive() and creator_alive():
            print("")
            print("✅ 贝壳AGI（同源一体化平台）启动成功！")
            if CREATOR_DIR.exists():
                print(f"   统一门户 / 创作空间：http://127.0.0.1:{CREATOR_PORT}/")
                print(f"   管理中心与业务工作台：http://127.0.0.1:{CREATOR_PORT}/manage/dashboard/workplace")
            else:
                print(f"   管理中心入口：http://127.0.0.1:{FRONTEND_PORT}/manage/dashboard/workplace")
            print("   统一后端网关：http://127.0.0.1:8080")
            print(f"   运行日志目录：{RUNTIME}")
            return 0
        time.sleep(0.5)

    print("❌ 启动超时（40s 内未全部就绪），请检查日志：")
    print("--- backend.log ---")
    print(tail_log(backend_log))
    print("--- frontend.log ---")
    print(tail_log(frontend_log))
    if CREATOR_DIR.exists():
        print("--- creator.log ---")
        print(tail_log(creator_log))
    return 1


if __name__ == "__main__":
    sys.exit(main())
