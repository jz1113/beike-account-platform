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
from stop import stop_target

BACKEND_DIR = ROOT / "backend"
BACKEND_BIN = BACKEND_DIR / "bin" / "novel-server"
ADMIN_WEB_DIR = ROOT / "admin-web"
CREATOR_DIR = ROOT / "creator"
FRONTEND_PORT = 5174
CREATOR_PORT = 5173
UMI_JS_PATH = "/manage/umi.js"
MAX_LOG_BYTES = 20 * 1024 * 1024
KEEP_LOG_TAIL_BYTES = 1 * 1024 * 1024
POISONED_MODULE_MARKERS = (
    b"Cannot find module 'react'",
    b"Cannot find module 'react/jsx-dev-runtime'",
    b'Cannot find module "react"',
    b'Cannot find module "react/jsx-dev-runtime"',
)
FRONTEND_CACHE_DIRS = (
    ADMIN_WEB_DIR / ".runtime" / "umi-dev",
    ADMIN_WEB_DIR / ".runtime" / "utoo-workspace-cache",
    ADMIN_WEB_DIR / "node_modules" / ".cache" / "umi",
)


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


def has_poisoned_umi_dev_bundle() -> bool:
    umi_dev_dir = ADMIN_WEB_DIR / ".runtime" / "umi-dev"
    if not umi_dev_dir.is_dir():
        return False
    js_entries: list[tuple[float, pathlib.Path]] = []
    try:
        for js_path in umi_dev_dir.rglob("*.js"):
            try:
                js_entries.append((js_path.stat().st_mtime, js_path))
            except OSError:
                continue
    except OSError:
        return False
    if not js_entries:
        return False
    js_entries.sort(key=lambda item: item[0], reverse=True)
    newest_mtime = js_entries[0][0]
    candidates: list[pathlib.Path] = []
    for mtime, js_path in js_entries[:20]:
        if mtime >= newest_mtime - 5.0:
            candidates.append(js_path)
    umi_js = umi_dev_dir / "umi.js"
    if umi_js.is_file() and umi_js not in candidates:
        candidates.append(umi_js)
    for js_path in candidates:
        try:
            data = js_path.read_bytes()
        except OSError:
            continue
        if any(marker in data for marker in POISONED_MODULE_MARKERS):
            return True
    return False


def clean_frontend_caches() -> None:
    for cache_dir in FRONTEND_CACHE_DIRS:
        try:
            if cache_dir.is_symlink() or cache_dir.is_file():
                cache_dir.unlink()
            elif cache_dir.exists():
                shutil.rmtree(cache_dir)
        except OSError as exc:
            print(f"⚠ 清理前端缓存目录失败 ({cache_dir}): {exc}")


def web_alive() -> bool:
    if not frontend_alive(FRONTEND_PORT, "/manage/", "/manage/"):
        return False
    js_url = f"http://127.0.0.1:{FRONTEND_PORT}{UMI_JS_PATH}"
    try:
        with urllib.request.urlopen(js_url, timeout=2) as resp:
            if getattr(resp, "status", resp.getcode()) != 200:
                return False
            if resp.headers.get_content_type() == "text/html":
                return False
    except (urllib.error.URLError, OSError, ValueError):
        return False
    if has_poisoned_umi_dev_bundle():
        return False
    return True


def creator_alive() -> bool:
    return frontend_alive(CREATOR_PORT, "/", "/@vite/client")


def tail_log(path: pathlib.Path, lines: int = 20) -> str:
    if not path.exists():
        return "（暂无日志输出）"
    try:
        size = path.stat().st_size
        if size == 0:
            return "（日志为空）"
        offset = max(0, size - 65536)
        with path.open("rb") as f:
            f.seek(offset)
            raw = f.read(65536)
    except OSError:
        return "（日志读取失败）"
    content = raw.decode("utf-8", errors="replace").splitlines()
    if offset > 0 and len(content) > lines:
        content = content[1:]
    return "\n".join(content[-lines:]) if content else "（日志为空）"


def trim_log_if_oversized(log_path: pathlib.Path) -> None:
    try:
        if not log_path.exists():
            return
        size = log_path.stat().st_size
        if size <= MAX_LOG_BYTES:
            return
        with log_path.open("rb") as f:
            f.seek(max(0, size - KEEP_LOG_TAIL_BYTES))
            tail_bytes = f.read(KEEP_LOG_TAIL_BYTES)
        newline_idx = tail_bytes.find(b"\n")
        if 0 <= newline_idx < len(tail_bytes) - 1:
            tail_bytes = tail_bytes[newline_idx + 1 :]
        tmp_path = log_path.with_name(f"{log_path.name}.trim.tmp")
        tmp_path.write_bytes(tail_bytes)
        os.replace(tmp_path, log_path)
    except OSError:
        pass


def launch_process(name: str, cmd: list, cwd: pathlib.Path, env: dict) -> int:
    log_path = RUNTIME / f"{name}.log"
    trim_log_if_oversized(log_path)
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
        if not stop_target("backend", "统一后端"):
            print("❌ 无法安全终止残留的后端进程 (:8080)")
            return 1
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
        if not stop_target("frontend", "管理中心"):
            print(f"❌ 无法安全终止残留的管理中心前端进程 (:{FRONTEND_PORT})")
            return 1
        clean_frontend_caches()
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
        if not stop_target("creator", "创作门户"):
            print(f"❌ 无法安全终止残留的 AI 创作工作台前端进程 (:{CREATOR_PORT})")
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
