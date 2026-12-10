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
DIRECTORIES = {
    "backend": "backend",
    "creator": "creator",
    "yuntu": "creator",
    "frontend": "admin-web",
}
MARKERS = {
    "backend": ("novel-server",),
    "frontend": ("max dev", "utoopack"),
    "creator": ("dev:ui", "vite"),
    "yuntu": ("dev:ui", "vite"),
}
PORTS = {
    "creator": 5173,
    "frontend": 5174,
    "backend": 8080,
}


@contextmanager
def launcher_lock():
    RUNTIME.mkdir(parents=True, exist_ok=True)
    with (RUNTIME / "launcher.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        yield


def process_field(pid, field, locale="C"):
    env = os.environ.copy()
    env["LC_ALL"] = locale
    env["LANG"] = locale
    result = subprocess.run(
        ["ps", "-p", str(pid), "-o", field + "="],
        capture_output=True,
        text=True,
        check=False,
        env=env,
    )
    return result.stdout.strip()


def process_cwd(pid):
    cwd = pathlib.Path(f"/proc/{pid}/cwd")
    try:
        if cwd.is_symlink():
            return cwd.resolve()
    except OSError:
        return None
    lsof_bin = shutil.which("lsof")
    if not lsof_bin:
        return None
    lines = subprocess.run(
        [lsof_bin, "-a", "-p", str(pid), "-d", "cwd", "-Fn"],
        capture_output=True,
        text=True,
        check=False,
    ).stdout.splitlines()
    for line in lines:
        if line.startswith("n") and len(line) > 1:
            try:
                return pathlib.Path(line[1:]).resolve()
            except OSError:
                return None
    return None


def is_within_root(path, root=None):
    if path is None:
        return False
    base = (root or ROOT).resolve()
    try:
        path.resolve().relative_to(base)
        return True
    except ValueError:
        return False


def command_matches(name, pid):
    markers = MARKERS.get(name, ())
    if not markers:
        return False
    command = process_field(pid, "command")
    return any(marker in command for marker in markers)


def matches_cwd_and_command(name, pid):
    actual = process_cwd(pid)
    if actual is None:
        return False
    directories = {(ROOT / DIRECTORIES[name]).resolve()}
    if name == "yuntu":
        directories.add((ROOT / "yuntu").resolve())
    return actual in directories and command_matches(name, pid)


def record_process(name, pid):
    RUNTIME.mkdir(parents=True, exist_ok=True)
    path = RUNTIME / f"{name}.pid"
    record = {"pid": pid, "started": process_field(pid, "lstart")}
    path.write_text(json.dumps(record), encoding="utf-8")


def process_matches(name, pid, started):
    if pid <= 1:
        return False
    try:
        if os.getpgid(pid) != pid:
            return False
    except OSError:
        return False
    if started:
        if process_field(pid, "lstart") == started:
            return True
        if process_field(pid, "lstart", locale="zh_CN.UTF-8") == started:
            return True
        return False
    return matches_cwd_and_command(name, pid)


def repo_port_targets(name):
    """查找指定服务端口上归属于当前仓库的监听进程或进程组，返回 [(target_id, is_pgid), ...]。"""
    port = PORTS.get(name)
    lsof_bin = shutil.which("lsof")
    if not port or not lsof_bin:
        return []
    out = subprocess.run(
        [lsof_bin, "-nP", f"-tiTCP:{port}", "-sTCP:LISTEN"],
        capture_output=True,
        text=True,
        check=False,
    ).stdout.splitlines()
    targets = []
    seen = set()
    current_pgid = os.getpgrp()
    expected_dir = (ROOT / DIRECTORIES[name]).resolve()
    for raw in out:
        raw = raw.strip()
        if not raw.isdigit():
            continue
        lpid = int(raw)
        if lpid <= 1 or lpid == os.getpid():
            continue
        lcwd = process_cwd(lpid)
        if lcwd != expected_dir and not is_within_root(lcwd):
            continue
        if not command_matches(name, lpid):
            continue
        try:
            pgid = os.getpgid(lpid)
        except OSError:
            pgid = 0
        if (
            pgid > 1
            and pgid != current_pgid
            and (
                pgid == lpid
                or (is_within_root(process_cwd(pgid)) and command_matches(name, pgid))
            )
        ):
            item = (pgid, True)
        else:
            item = (lpid, False)
        if item not in seen:
            seen.add(item)
            targets.append(item)
    return targets
