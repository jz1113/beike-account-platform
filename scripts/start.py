#!/usr/bin/env python3
"""
贝壳AIGC内容管理平台 - 一键启动守护脚本
检测前后端端口并拉起独立会话进程，等待服务就绪。
"""
import json
import os
import pathlib
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request

from launcher_state import ROOT, RUNTIME, launcher_lock, process_matches, record_process, repo_port_targets
BACKEND_DIR = ROOT / "backend"
BACKEND_BIN = BACKEND_DIR / "bin" / "novel-server"
ADMIN_WEB_DIR = ROOT / "admin-web"
CREATOR_DIR = ROOT / "creator"
FRONTEND_PORT = 5174
CREATOR_PORT = 5173


def build_env() -> dict:
    env = os.environ.copy()
    # 剔除沙箱注入的临时代理变量，避免本地拉起的前后端子进程走坏掉的 57777 代理访问国内 CDN
    for k in list(env.keys()):
        if k.upper() in {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"}:
            val = env[k].lower()
            if "127.0.0.1:57777" in val or "localhost:57777" in val:
                env.pop(k, None)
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
    try:
        with urllib.request.urlopen("http://127.0.0.1:8080/api/ready", timeout=2) as resp:
            response = json.load(resp)
            return isinstance(response, dict) and response.get("data", {}).get("status") == "ready"
    except (OSError, ValueError, AttributeError):
        return False


def frontend_alive(port: int, path: str, marker: str) -> bool:
    url = f"http://127.0.0.1:{port}{path}"
    try:
        request = urllib.request.Request(url, headers={"Accept": "text/html"})
        with urllib.request.urlopen(request, timeout=2) as resp:
            return resp.headers.get_content_type() == "text/html" and marker in resp.read(65536).decode("utf-8")
    except (OSError, ValueError):
        return False


def web_alive() -> bool:
    return frontend_alive(FRONTEND_PORT, "/manage/", "/manage/")


def creator_alive() -> bool:
    return frontend_alive(CREATOR_PORT, "/", "/@vite/client")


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
    record_process(name, proc.pid)
    return proc.pid


def sync_existing_pid(name: str) -> None:
    path = RUNTIME / f"{name}.pid"
    if path.exists():
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
            pid = record if type(record) is int else record["pid"]
            started = None if type(record) is int else record.get("started")
            if type(pid) is int and pid > 1 and process_matches(name, pid, started):
                return
        except (OSError, ValueError, KeyError, TypeError):
            pass
    for target_id, is_pgid in repo_port_targets(name):
        if is_pgid:
            try:
                if os.getpgid(target_id) == target_id:
                    record_process(name, target_id)
                    return
            except OSError:
                continue


def main() -> int:
    RUNTIME.mkdir(parents=True, exist_ok=True)
    env = build_env()

    backend_log = RUNTIME / "backend.log"
    frontend_log = RUNTIME / "frontend.log"

    if not (CREATOR_DIR / "go.mod").is_file():
        print("❌ 缺少 creator/go.mod，无法启动融合服务")
        return 1

    # 1. 启动双域融合 Go 后端（:8080）
    if api_alive():
        sync_existing_pid("backend")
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
        pid = launch_process(
            "backend",
            [
                str(BACKEND_BIN),
                "-addr",
                ":8080",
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
        sync_existing_pid("frontend")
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
    if creator_alive():
        sync_existing_pid("creator")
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
            print(f"   统一门户 / 创作空间：http://127.0.0.1:{CREATOR_PORT}/")
            print(f"   管理中心与业务工作台：http://127.0.0.1:{CREATOR_PORT}/manage/")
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
    if sys.argv[1:] == ["--status"]:
        sys.exit(0 if api_alive() and web_alive() and creator_alive() else 1)
    with launcher_lock():
        sys.exit(main())
