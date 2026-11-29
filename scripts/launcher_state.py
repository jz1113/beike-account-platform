"""一体化启动器共用的进程记录与互斥锁。"""
import fcntl
import json
import os
import pathlib
import shutil
import subprocess
from contextlib import contextmanager

ROOT = pathlib.Path(__file__).resolve().parent.parent
RUNTIME = ROOT / ".runtime"
DIRECTORIES = {"backend": "backend", "creator": "creator", "yuntu": "creator", "frontend": "admin-web"}


@contextmanager
def launcher_lock():
    RUNTIME.mkdir(parents=True, exist_ok=True)
    with (RUNTIME / "launcher.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        yield


def process_field(pid, field):
    result = subprocess.run(["ps", "-p", str(pid), "-o", field + "="],
                            capture_output=True, text=True, check=False)
    return result.stdout.strip()


def record_process(name, pid):
    path = RUNTIME / f"{name}.pid"
    record = {"pid": pid, "started": process_field(pid, "lstart")}
    path.write_text(json.dumps(record), encoding="utf-8")


def process_matches(name, pid, started):
    if pid <= 1 or os.getpgid(pid) != pid:
        return False
    if started:
        return process_field(pid, "lstart") == started
    # 旧版只写 PID，需同时核对工作目录与命令。
    cwd = pathlib.Path(f"/proc/{pid}/cwd")
    if cwd.is_symlink():
        actual = cwd.resolve()
    elif shutil.which("lsof"):
        lines = subprocess.run(["lsof", "-a", "-p", str(pid), "-d", "cwd", "-Fn"],
                               capture_output=True, text=True, check=False).stdout.splitlines()
        actual = next((pathlib.Path(line[1:]) for line in lines if line.startswith("n")), None)
    else:
        return False
    command = process_field(pid, "command")
    markers = {"backend": ("novel-server",), "frontend": ("max dev",),
               "creator": ("dev:ui",), "yuntu": ("dev:ui",)}
    directories = {ROOT / DIRECTORIES[name]}
    if name == "yuntu":
        directories.add(ROOT / "yuntu")
    return actual in directories and any(marker in command for marker in markers[name])
