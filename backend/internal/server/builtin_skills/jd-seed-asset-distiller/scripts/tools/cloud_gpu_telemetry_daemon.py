"""
云卡与异步批处理任务实时伴随采集守护进程 (cloud_gpu_telemetry_daemon.py)

功能：
1. 每 3.5 秒通过单次轻量 SSH 探针拉取 AutoDL RTX 5090 硬件指标（GPU 利用率、显存、温度、功耗）；
2. 自动追踪云端 /root/autodl-tmp/fast_distill 正在执行的模型部署（setup_remote_models.sh）或极速清洗任务（fast_distill_worker.py）的实时日志与文件产出进度；
3. 自动增量采集云端 /root/autodl-tmp/logs/api.log（过滤 GET /health 刷屏）与 :6006 /tasks/status 步进事件；
4. 兼容采集本机存量无原生上报的 distiller_tool.py / stress_test_6006.py 进程进度；
5. 当检测到云端存在 server.py.next 且远端无活跃直跑任务、本机无活跃任务、GPU 连续 3 次空闲（0%）时，安全热切换并重启 :6006 步进监控服务端。
"""

from __future__ import annotations

import argparse
import json
import os
import re
import signal
import subprocess
import sys
import time
from pathlib import Path
from typing import Any

_PARENT_SCRIPTS = Path(__file__).resolve().parents[1]
if str(_PARENT_SCRIPTS) not in sys.path:
    sys.path.insert(0, str(_PARENT_SCRIPTS))
from async_task_logger import load_telemetry_credentials, post_telemetry_payload

_BEIKE_ROOT = Path(
    os.environ.get("BEIKE_PROJECT_ROOT") or (Path.home() / "Downloads" / "贝壳AIGC内容管理平台")
).expanduser()
DEFAULT_PID_FILE = Path(
    os.environ.get("CLOUD_GPU_TELEMETRY_PID") or (_BEIKE_ROOT / ".runtime" / "cloud-gpu-telemetry.pid")
).expanduser()

REMOTE_PROBE_SCRIPT = r'''
import glob, json, os, subprocess, time, urllib.request

out = {
    "ts": time.time(),
    "gpu": {},
    "h3_status": None,
    "fast_distill": {},
    "api_log": {},
    "has_server_next": os.path.isfile("/root/autodl-tmp/api/server.py.next"),
}

# 1. nvidia-smi
try:
    raw = subprocess.check_output(
        ["nvidia-smi", "--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw", "--format=csv,noheader,nounits"],
        timeout=3, text=True
    ).strip().splitlines()[0]
    parts = [p.strip() for p in raw.split(",")]
    if len(parts) >= 6:
        def _f(v):
            try: return float(v)
            except Exception: return 0.0
        out["gpu"] = {
            "name": parts[0],
            "util_pct": _f(parts[1]),
            "mem_used_mib": _f(parts[2]),
            "mem_total_mib": _f(parts[3]),
            "temp_c": _f(parts[4]),
            "power_w": _f(parts[5]),
        }
except Exception as e:
    out["gpu_err"] = str(e)

# 2. localhost:6006 /tasks/status or /health (avoid /tasks/status 404 log spam while server.py.next is pending)
_eps = ("http://127.0.0.1:6006/health",) if out["has_server_next"] else ("http://127.0.0.1:6006/tasks/status", "http://127.0.0.1:6006/health")
for ep in _eps:
    try:
        with urllib.request.urlopen(ep, timeout=1.5) as resp:
            data = json.loads(resp.read().decode("utf-8"))
            data["_endpoint"] = ep
            out["h3_status"] = data
            break
    except Exception:
        pass

# 3. 活跃进程扫描（fast_distill_worker / setup_remote_models）
fd_procs = []
log_candidates = set(glob.glob("/root/autodl-tmp/fast_distill/*.log"))
try:
    ps_txt = subprocess.check_output(["ps", "-eo", "pid,args"], timeout=3, text=True)
    for line in ps_txt.splitlines():
        s = line.strip()
        if not s: continue
        if ("setup_remote_models.sh" in s or "fast_distill_worker.py" in s) and "grep" not in s:
            parts = s.split(None, 1)
            if len(parts) == 2 and parts[0].isdigit():
                pid = int(parts[0])
                cmd = parts[1]
                fd_procs.append({"pid": pid, "cmd": cmd})
                for fdn in ("1", "2"):
                    try:
                        target = os.readlink(f"/proc/{pid}/fd/{fdn}")
                        if target.endswith(".log") or "/logs/" in target or "/fast_distill/" in target:
                            if os.path.isfile(target):
                                log_candidates.add(target)
                    except Exception:
                        pass
except Exception:
    pass

# 4. 统计 fast_distill 目录与产出计数
fd_dir = "/root/autodl-tmp/fast_distill"
if os.path.isdir(fd_dir):
    pose_files = 0
    env_files = 0
    qa_files = 0
    try:
        p_dir = os.path.join(fd_dir, "out_poses")
        if os.path.isdir(p_dir):
            pose_files = sum(
                1 for e in os.scandir(p_dir)
                if (e.name.startswith("v40_pose_") or e.name.startswith("v41_pose_")) and e.name.endswith((".png", ".jpg"))
            )
    except Exception: pass
    try:
        e_dir = os.path.join(fd_dir, "out_envs_jpg")
        if os.path.isdir(e_dir):
            env_files = sum(1 for e in os.scandir(e_dir) if e.name.startswith("v40_env_") and e.name.endswith(".jpg"))
    except Exception: pass
    try:
        q_dir = os.path.join(fd_dir, "qa_samples")
        if os.path.isdir(q_dir):
            qa_files = sum(1 for e in os.scandir(q_dir) if e.name.startswith("qa_") and e.name.endswith(".jpg"))
    except Exception: pass

    manifest_counts = {}
    cnt_cache = "/tmp/.fast_distill_manifest_counts.json"
    man_path = os.path.join(fd_dir, "fast_jobs_manifest.json")
    try:
        if os.path.isfile(man_path):
            man_mtime = os.path.getmtime(man_path)
            use_cached = False
            if os.path.isfile(cnt_cache):
                cobj = json.loads(open(cnt_cache, "r", encoding="utf-8").read())
                if cobj.get("mtime") == man_mtime:
                    manifest_counts = cobj.get("counts", {})
                    use_cached = True
            if not use_cached:
                mobj = json.loads(open(man_path, "r", encoding="utf-8").read())
                manifest_counts = {
                    "poses_total": len(mobj.get("poses") or []),
                    "envs_total": len(mobj.get("envs") or []),
                }
                open(cnt_cache, "w", encoding="utf-8").write(json.dumps({"mtime": man_mtime, "counts": manifest_counts}))
    except Exception:
        pass

    out["fast_distill"] = {
        "procs": fd_procs,
        "pose_files": pose_files,
        "env_files": env_files,
        "qa_files": qa_files,
        "manifest": manifest_counts,
        "log_files": sorted(log_candidates),
    }

# 5. 读取增量日志（通过 env STATE_OFFSETS_JSON 传入偏移）
offsets = {}
try:
    offsets = json.loads(os.environ.get("STATE_OFFSETS_JSON", "{}"))
except Exception:
    offsets = {}

def read_tail_chunk(path, prev_off, max_bytes=32768):
    if not os.path.isfile(path):
        return 0, []
    sz = os.path.getsize(path)
    if prev_off is None:
        # 守护进程首次挂载：直接对齐文件末尾，不回放历史旧日志
        return sz, []
    if prev_off < 0 or prev_off > sz:
        # 日志文件被轮转或截断，从末尾最近窗口恢复
        start = max(0, sz - 8192)
    else:
        start = prev_off
    if sz <= start:
        return sz, []
    to_read = min(max_bytes, sz - start)
    if sz - start > max_bytes:
        start = sz - max_bytes
        to_read = max_bytes
    with open(path, "rb") as fh:
        fh.seek(start)
        raw = fh.read(to_read)
    lines = raw.decode("utf-8", errors="replace").splitlines()
    return start + len(raw), lines

api_log_path = "/root/autodl-tmp/logs/api.log"
new_api_off, api_lines = read_tail_chunk(api_log_path, offsets.get(api_log_path))
out["api_log"] = {"path": api_log_path, "offset": new_api_off, "lines": api_lines}

collect_fd_logs = bool(fd_procs) or os.environ.get("COLLECT_FD_LOGS") == "1"
fd_logs_delta = {}
for lp in sorted(log_candidates):
    if collect_fd_logs:
        no, lns = read_tail_chunk(lp, offsets.get(lp))
    else:
        no, lns = (os.path.getsize(lp) if os.path.isfile(lp) else 0), []
    fd_logs_delta[lp] = {"offset": no, "lines": lns}
out["fast_distill_logs"] = fd_logs_delta

print(json.dumps(out, ensure_ascii=False))
'''

REMOTE_HOTSWAP_CMD = (
    "cd /root/autodl-tmp/api && "
    "cp server.py.next server.py && rm -f server.py.next && "
    "pkill -f 'uvicorn server:app' || true; sleep 2; "
    "nohup /root/autodl-tmp/api/start_api.sh >> /root/autodl-tmp/logs/api.log 2>&1 < /dev/null &"
)


def detect_local_distill_procs() -> list[dict[str, Any]]:
    procs: list[dict[str, Any]] = []
    try:
        ps_txt = subprocess.check_output(["ps", "-ax", "-o", "pid=,command="], text=True, timeout=3)
    except Exception:
        return procs
    for line in ps_txt.splitlines():
        s = line.strip()
        if not s:
            continue
        if ("distiller_tool.py" in s or "stress_test_6006.py" in s) and "cloud_gpu_telemetry_daemon" not in s:
            m = re.match(r"^(\d+)\s+(.*)$", s)
            if m:
                procs.append({"pid": int(m.group(1)), "cmd": m.group(2)})
    return procs


def probe_legacy_local_distill_jobs(
    local_procs: list[dict[str, Any]],
    tracked_jobs: dict[int, dict[str, Any]],
) -> dict[int, dict[str, Any]]:
    """扫描本机无新版 progress.json 主动上报的存量清洗或压测进程，返回按 PID 索引的任务快照。"""
    now_s = time.time()
    now_ms = int(now_s * 1000)
    active: dict[int, dict[str, Any]] = {}
    for p in local_procs:
        pid = int(p.get("pid") or 0)
        if pid <= 0:
            continue
        cmd = str(p.get("cmd") or "")
        m = re.search(r"--out-dir(?:=|\s+)(\"[^\"]+\"|'[^']+'|\S+)", cmd)
        if not m:
            continue
        out_dir = Path(m.group(1).strip("\"'")).expanduser()
        cache_dir = out_dir / ".distill_cache"
        if not cache_dir.is_dir():
            continue
        prog_file = cache_dir / "progress.json"
        if prog_file.is_file() and (now_s - prog_file.stat().st_mtime) < 25.0:
            # 已有新版 AsyncTaskLogger 主动上报，无需重复兜底
            continue
        pose_done = sum(1 for p in cache_dir.iterdir() if (p.name.startswith("v40_pose_") or p.name.startswith("v41_pose_")) and p.suffix.lower() in (".png", ".jpg"))
        env_done = sum(1 for p in cache_dir.iterdir() if p.name.startswith("v40_env_") and p.suffix.lower() in (".png", ".jpg"))
        total_est = 0
        scan_cache = cache_dir / "v40_scanned_posts.json"
        if scan_cache.is_file():
            try:
                posts = json.loads(scan_cache.read_text(encoding="utf-8"))
                total_est = sum(len(x.get("images") or []) for x in posts)
            except Exception:
                total_est = 0
        prev = tracked_jobs.get(pid) or {}
        started_at = int(prev.get("startedAt") or now_ms)
        active[pid] = {
            "jobId": f"local-legacy-{pid}",
            "nodeId": "autodl-5090",
            "jobType": "stress_test" if "stress_test" in cmd else "distill",
            "title": f"{out_dir.name} · 存量后台任务 (PID {pid})",
            "stage": "legacy_cache_sync",
            "status": "RUNNING",
            "doneCount": pose_done + env_done,
            "totalCount": total_est,
            "cachedCount": pose_done + env_done,
            "gpuCount": 0,
            "failedCount": 0,
            "concurrency": 0,
            "ratePerMin": 0.0,
            "etaSec": 0,
            "startedAt": started_at,
            "updatedAt": now_ms,
        }
    return active


def probe_remote_snapshot(
    ssh_host: str, offsets: dict[str, int], collect_fd_logs: bool = False
) -> dict[str, Any] | None:
    offsets_json = json.dumps(offsets, ensure_ascii=False)
    collect_flag = "1" if collect_fd_logs else "0"
    remote_cmd = (
        f"STATE_OFFSETS_JSON={json.dumps(offsets_json)} "
        f"COLLECT_FD_LOGS={collect_flag} "
        f"/root/miniconda3/bin/python - << 'PY'\n{REMOTE_PROBE_SCRIPT}\nPY"
    )
    try:
        res = subprocess.run(
            ["ssh", "-o", "ConnectTimeout=5", "-o", "BatchMode=yes", ssh_host, remote_cmd],
            capture_output=True,
            text=True,
            timeout=12,
        )
        if res.returncode != 0 or not res.stdout.strip():
            return None
        return json.loads(res.stdout.strip().splitlines()[-1])
    except Exception:
        return None


def classify_api_log_line(line: str) -> tuple[str, str] | None:
    s = line.strip()
    if not s:
        return None
    if ('"GET /health ' in s or '"GET /tasks/status ' in s) and (" 200" in s or " 404" in s):
        return None
    if "[BATCH_DONE]" in s:
        return "SUCCESS", "batch_done"
    if "[BATCH_START]" in s:
        return "INFO", "batch_start"
    if "ERROR" in s or "OOM" in s or "Traceback" in s or "Exception" in s:
        return "ERROR", "error"
    if "WARN" in s:
        return "WARN", "warn"
    if "POST /edit" in s or "POST /generate" in s:
        return "INFO", "http"
    return "INFO", "runtime"


def classify_fd_log_line(line: str) -> tuple[str, str] | None:
    s = line.strip()
    if not s:
        return None
    if "[ERROR]" in s or "Traceback" in s or "Exception" in s:
        return "ERROR", "fast_distill"
    if "WARN" in s or "fallback" in s.lower():
        return "WARN", "fast_distill"
    if "_OK" in s or "ALL_DONE" in s or "done=" in s:
        return "SUCCESS", "fast_distill"
    return "INFO", "fast_distill"


def run_daemon(ssh_host: str, interval_sec: float, pid_file: Path) -> int:
    pid_file.parent.mkdir(parents=True, exist_ok=True)
    if pid_file.is_file():
        try:
            old_pid = int(pid_file.read_text(encoding="utf-8").strip())
            if old_pid > 1 and old_pid != os.getpid():
                os.kill(old_pid, 0)
                print(f"[INFO] 采集守护已在运行中 (pid={old_pid})，退出重复启动。", flush=True)
                return 0
        except Exception:
            pass
    pid_file.write_text(str(os.getpid()), encoding="utf-8")

    stopping = False

    def _on_sig(_signum: int, _frame: Any) -> None:
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, _on_sig)
    signal.signal(signal.SIGINT, _on_sig)

    offsets: dict[str, int] = {}
    last_h3_seq = 0
    h3_seq_initialized = False
    idle_zero_streak = 0
    fast_distill_started_at = 0
    last_fd_active = False
    last_fd_total_done = -1
    last_fd_rate_t = 0.0
    fd_rate_per_min = 0.0
    active_legacy_jobs: dict[int, dict[str, Any]] = {}

    print(f"[INFO] Cloud GPU telemetry daemon started (pid={os.getpid()}, ssh={ssh_host}, interval={interval_sec}s)", flush=True)

    try:
        while not stopping:
            t_loop = time.monotonic()
            endpoint, token = load_telemetry_credentials()
            local_procs = detect_local_distill_procs()
            snap = probe_remote_snapshot(ssh_host, offsets, collect_fd_logs=last_fd_active)
            now_ms = int(time.time() * 1000)

            logs_to_push: list[dict[str, Any]] = []
            node_payload: dict[str, Any] | None = None
            job_payload: dict[str, Any] | None = None
            extra_jobs_to_push: list[dict[str, Any]] = []

            if snap is not None:
                gpu = snap.get("gpu") or {}
                h3 = snap.get("h3_status") or {}
                fd = snap.get("fast_distill") or {}

                util_pct = float(gpu.get("util_pct") or 0.0)
                vram_used = float(gpu.get("mem_used_mib") or h3.get("current_vram_mib") or 0.0)
                vram_total = float(gpu.get("mem_total_mib") or h3.get("total_vram_mib") or 32607.0)
                peak_vram = max(float(h3.get("peak_vram_mib") or 0.0), float(h3.get("last_peak_vram_mib") or 0.0), vram_used)
                queued = int(h3.get("queued_jobs") or 0)
                active_batch = h3.get("active_batch")

                fd_procs = fd.get("procs") or []
                is_busy = bool(active_batch) or queued > 0 or util_pct > 5.0 or bool(fd_procs)
                node_status = "running" if is_busy else "idle"

                if not active_batch and fd_procs:
                    cmd_str = str(fd_procs[0].get("cmd") or "")
                    stage_name = "setup_models" if "setup_remote_models" in cmd_str else "fast_distill"
                    active_batch = {
                        "batchId": f"fd-{fd_procs[0].get('pid')}",
                        "kind": "remote_worker",
                        "batchSize": 1,
                        "canvas": "1536x2048",
                        "stage": "dit_denoise" if "fast_distill_worker" in cmd_str else "queue_wait",
                        "stepCurrent": 0,
                        "stepTotal": 0,
                        "elapsedSec": 0,
                        "etaSec": 0,
                        "activeLora": stage_name,
                    }

                node_payload = {
                    "nodeId": "autodl-5090",
                    "nodeName": "AutoDL RTX 5090 自建云卡",
                    "gpuName": str(gpu.get("name") or h3.get("gpu") or "NVIDIA GeForce RTX 5090"),
                    "endpoint": "http://127.0.0.1:6006",
                    "status": node_status,
                    "online": True,
                    "vramUsedMiB": vram_used,
                    "vramTotalMiB": vram_total,
                    "peakVramMiB": peak_vram,
                    "gpuUtilPct": util_pct,
                    "tempC": float(gpu.get("temp_c") or 0.0),
                    "powerW": float(gpu.get("power_w") or 0.0),
                    "queuedJobs": queued,
                    "activeBatch": active_batch,
                    "sourceMode": "push_telemetry",
                    "heartbeatAt": now_ms,
                    "updatedAt": now_ms,
                }

                # H3 /tasks/status 增量事件（首轮仅对齐 seq 水位，不回放旧历史事件）
                h3_events = h3.get("events") or []
                if not h3_seq_initialized:
                    recent_cutoff = time.time() - 15.0
                    for ev in h3_events:
                        seq = int(ev.get("seq") or 0)
                        if seq > last_h3_seq:
                            last_h3_seq = seq
                        if is_busy and float(ev.get("ts") or 0.0) >= recent_cutoff:
                            logs_to_push.append({
                                "jobId": "",
                                "nodeId": "autodl-5090",
                                "source": "cloud_gpu",
                                "level": str(ev.get("level") or "INFO"),
                                "stage": str(ev.get("stage") or "inference"),
                                "message": str(ev.get("message") or ""),
                                "createdAt": int(float(ev.get("ts") or time.time()) * 1000),
                            })
                    if h3:
                        h3_seq_initialized = True
                else:
                    for ev in h3_events:
                        seq = int(ev.get("seq") or 0)
                        if seq > last_h3_seq:
                            last_h3_seq = seq
                            logs_to_push.append({
                                "jobId": "",
                                "nodeId": "autodl-5090",
                                "source": "cloud_gpu",
                                "level": str(ev.get("level") or "INFO"),
                                "stage": str(ev.get("stage") or "inference"),
                                "message": str(ev.get("message") or ""),
                                "createdAt": int(float(ev.get("ts") or time.time()) * 1000),
                            })

                # api.log 增量行
                api_info = snap.get("api_log") or {}
                if api_info.get("path"):
                    offsets[api_info["path"]] = int(api_info.get("offset") or 0)
                    for ln in (api_info.get("lines") or []):
                        parsed = classify_api_log_line(ln)
                        if parsed:
                            lvl, stg = parsed
                            logs_to_push.append({
                                "jobId": "",
                                "nodeId": "autodl-5090",
                                "source": "cloud_gpu",
                                "level": lvl,
                                "stage": stg,
                                "message": ln.strip(),
                                "createdAt": now_ms,
                            })

                # fast_distill 云端直跑任务进度与增量日志
                fd_logs_delta = snap.get("fast_distill_logs") or {}
                for lp, lobj in fd_logs_delta.items():
                    offsets[lp] = int(lobj.get("offset") or 0)
                    for ln in (lobj.get("lines") or []):
                        parsed = classify_fd_log_line(ln)
                        if parsed:
                            lvl, stg = parsed
                            logs_to_push.append({
                                "jobId": "autodl-fast-distill",
                                "nodeId": "autodl-5090",
                                "source": "distiller",
                                "level": lvl,
                                "stage": stg,
                                "message": ln.strip(),
                                "createdAt": now_ms,
                            })

                manifest = fd.get("manifest") or {}
                poses_total = int(manifest.get("poses_total") or 0)
                envs_total = int(manifest.get("envs_total") or 0)
                pose_done = int(fd.get("pose_files") or 0)
                env_done = int(fd.get("env_files") or 0)
                qa_done = int(fd.get("qa_files") or 0)
                total_cnt = poses_total + envs_total
                done_cnt = pose_done + env_done

                # 仅在远端进程运行中或上一轮刚刚运行（收尾过渡）时才上报，避免空闲重推磁盘历史文件
                if fd_procs or last_fd_active:
                    if fd_procs and not fast_distill_started_at:
                        fast_distill_started_at = now_ms
                    if last_fd_total_done < 0:
                        last_fd_total_done = done_cnt
                        last_fd_rate_t = time.monotonic()
                    elif done_cnt > last_fd_total_done:
                        dt_min = max(1e-3, (time.monotonic() - last_fd_rate_t) / 60.0)
                        inst_rate = (done_cnt - last_fd_total_done) / dt_min
                        fd_rate_per_min = inst_rate if fd_rate_per_min == 0 else (fd_rate_per_min * 0.6 + inst_rate * 0.4)
                        last_fd_total_done = done_cnt
                        last_fd_rate_t = time.monotonic()

                    fd_stage = "idle"
                    if fd_procs:
                        cmd0 = str(fd_procs[0].get("cmd") or "")
                        if "setup_remote_models" in cmd0:
                            fd_stage = "models_setup"
                        elif "--mode qa" in cmd0:
                            fd_stage = f"qa_sample ({qa_done})"
                        elif "--mode poses" in cmd0:
                            fd_stage = f"poses ({pose_done}/{poses_total})"
                        elif "--mode envs" in cmd0:
                            fd_stage = f"envs ({env_done}/{envs_total})"
                        else:
                            fd_stage = f"all (pose {pose_done}/{poses_total}, env {env_done}/{envs_total})"
                    elif total_cnt > 0 and done_cnt >= total_cnt:
                        fd_stage = "completed"
                    else:
                        fd_stage = f"pose {pose_done}/{poses_total} · env {env_done}/{envs_total}"

                    fd_status = "RUNNING" if fd_procs else ("SUCCEEDED" if (total_cnt > 0 and done_cnt >= total_cnt) else "STOPPED")
                    eta_sec = 0
                    if fd_status == "RUNNING" and fd_rate_per_min > 0.1 and total_cnt > done_cnt:
                        eta_sec = int(((total_cnt - done_cnt) / fd_rate_per_min) * 60)

                    job_payload = {
                        "jobId": "autodl-fast-distill",
                        "nodeId": "autodl-5090",
                        "jobType": "fast_distill",
                        "title": "AutoDL 5090 云端极速清洗 (fast_distill)",
                        "stage": fd_stage,
                        "status": fd_status,
                        "doneCount": done_cnt,
                        "totalCount": total_cnt,
                        "cachedCount": 0,
                        "gpuCount": done_cnt,
                        "failedCount": 0,
                        "concurrency": 4,
                        "ratePerMin": round(fd_rate_per_min, 2) if fd_status == "RUNNING" else 0.0,
                        "etaSec": eta_sec,
                        "startedAt": fast_distill_started_at or now_ms,
                        "updatedAt": now_ms,
                    }
                    if fd_status != "RUNNING":
                        job_payload["finishedAt"] = now_ms
                        fast_distill_started_at = 0
                        last_fd_total_done = -1
                        fd_rate_per_min = 0.0
                    last_fd_active = bool(fd_procs)

                # 空闲热切换检查（绝不打断远端直跑或本机任务）
                if snap.get("has_server_next") and not fd_procs and not local_procs and queued == 0 and not h3.get("active_batch") and util_pct <= 1.0:
                    idle_zero_streak += 1
                    if idle_zero_streak >= 3:
                        print("[INFO] 检测到云卡完全空闲，开始平滑热切换 server.py.next -> :6006...", flush=True)
                        sw = subprocess.run(
                            ["ssh", "-o", "ConnectTimeout=8", "-o", "BatchMode=yes", ssh_host, REMOTE_HOTSWAP_CMD],
                            capture_output=True,
                            text=True,
                            timeout=25,
                        )
                        idle_zero_streak = 0
                        logs_to_push.append({
                            "jobId": "",
                            "nodeId": "autodl-5090",
                            "source": "system",
                            "level": "SUCCESS" if sw.returncode == 0 else "WARN",
                            "stage": "hotswap",
                            "message": "已完成云端 :6006 步进监控版平滑热切换" if sw.returncode == 0 else f"热切换异常: {sw.stderr[:200]}",
                            "createdAt": int(time.time() * 1000),
                        })
                else:
                    idle_zero_streak = 0

            # 追踪本机存量无原生上报进程，并在其退出时补发 STOPPED 收尾状态
            current_legacy = probe_legacy_local_distill_jobs(local_procs, active_legacy_jobs) if local_procs else {}
            for gone_pid in list(active_legacy_jobs.keys()):
                if gone_pid not in current_legacy:
                    stopped_job = dict(active_legacy_jobs.pop(gone_pid))
                    stopped_job["status"] = "STOPPED"
                    stopped_job["ratePerMin"] = 0.0
                    stopped_job["etaSec"] = 0
                    stopped_job["finishedAt"] = now_ms
                    stopped_job["updatedAt"] = now_ms
                    extra_jobs_to_push.append(stopped_job)
            for pid, ljob in current_legacy.items():
                active_legacy_jobs[pid] = ljob
                extra_jobs_to_push.append(ljob)

            if job_payload is None and extra_jobs_to_push:
                job_payload = extra_jobs_to_push.pop(0)

            # 推送遥测至贝壳平台
            if endpoint and token and (node_payload or job_payload or logs_to_push):
                payload: dict[str, Any] = {}
                if node_payload:
                    payload["node"] = node_payload
                if job_payload:
                    payload["job"] = job_payload
                if logs_to_push:
                    payload["logs"] = logs_to_push[-100:]
                post_telemetry_payload(endpoint, token, payload, timeout=4.0)

            if endpoint and token and extra_jobs_to_push:
                for extra_job in extra_jobs_to_push:
                    post_telemetry_payload(endpoint, token, {"job": extra_job}, timeout=4.0)

            spent = time.monotonic() - t_loop
            sleep_for = max(0.5, interval_sec - spent)
            time.sleep(sleep_for)
    finally:
        try:
            if pid_file.is_file() and int(pid_file.read_text(encoding="utf-8").strip() or "0") == os.getpid():
                pid_file.unlink(missing_ok=True)
        except Exception:
            pass
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description="云卡实时状态与异步日志伴随采集守护")
    ap.add_argument("--ssh-host", default="autodl-h3", help="SSH 主机别名")
    ap.add_argument("--interval", type=float, default=3.5, help="采样间隔秒数")
    ap.add_argument("--pid-file", default=str(DEFAULT_PID_FILE), help="守护进程 PID 文件")
    args = ap.parse_args()
    return run_daemon(args.ssh_host, args.interval, Path(args.pid_file))


if __name__ == "__main__":
    raise SystemExit(main())
