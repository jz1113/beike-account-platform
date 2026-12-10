"""
异步任务日志与遥测上报器 (async_task_logger.py)

零外部依赖，为本地清洗/批处理任务提供：
1. 实时原子落盘进度快照: <out_dir>/.distill_cache/progress.json
2. 实时追加结构化异步日志: <out_dir>/.distill_cache/async_task.jsonl
3. 非阻塞后台微批推送至贝壳平台 /api/open/v1/cloud-gpu/telemetry（超时 3s，异常静默隔离）
"""

from __future__ import annotations

import json
import os
import queue
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

_BEIKE_ROOT = Path(
    os.environ.get("BEIKE_PROJECT_ROOT") or (Path.home() / "Downloads" / "贝壳AIGC内容管理平台")
).expanduser()
DEFAULT_RUNTIME_TELEMETRY_JSON = Path(
    os.environ.get("BEIKE_TELEMETRY_JSON") or (_BEIKE_ROOT / ".runtime" / "telemetry.json")
).expanduser()
_LOCAL_PROGRESS_PLUGIN_DIR = Path.home() / ".gemini" / "config" / "plugins" / "batch-progress-tracker"
_DEFAULT_LOCAL_PROGRESS_URL = "http://127.0.0.1:18765"


def _resolve_local_progress_target(out_dir: Path) -> str:
    if os.environ.get("BATCH_PROGRESS_DISABLE", "").strip().lower() in ("1", "true", "yes"):
        return ""
    explicit = os.environ.get("BATCH_PROGRESS_URL", "").strip()
    if explicit:
        return explicit.rstrip("/")
    resolved = str(out_dir.expanduser().resolve())
    if resolved.startswith(("/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/")):
        return ""
    return _DEFAULT_LOCAL_PROGRESS_URL


def _post_local_json(url: str, payload: dict[str, Any], timeout: float = 5.0, retries: int = 2) -> bool:
    raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    attempts = max(1, int(retries))
    for i in range(attempts):
        try:
            req = urllib.request.Request(
                url,
                data=raw,
                headers={"Content-Type": "application/json"},
                method="POST",
            )
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                if 200 <= resp.status < 300:
                    return True
        except Exception:
            pass
        if i + 1 < attempts:
            time.sleep(0.3)
    return False


def _ensure_local_daemon_once(base_url: str) -> None:
    if not base_url:
        return
    try:
        with urllib.request.urlopen(f"{base_url}/health", timeout=1.5) as resp:
            if 200 <= resp.status < 300:
                return
    except Exception:
        pass
    daemon_py = _LOCAL_PROGRESS_PLUGIN_DIR / "daemon.py"
    if not daemon_py.is_file():
        return
    try:
        from urllib.parse import urlparse
        parsed = urlparse(base_url)
        if (parsed.hostname or "") not in ("127.0.0.1", "localhost"):
            return
        port = int(parsed.port or 18765)
        ddir = Path(os.environ.get("BATCH_PROGRESS_DATA_DIR") or (Path.home() / ".gemini/antigravity/scratch/batch-progress-tracker")).expanduser()
        ddir.mkdir(parents=True, exist_ok=True)
        with (ddir / f"daemon_{port}.log").open("a", encoding="utf-8") as log_fh:
            subprocess.Popen(
                [sys.executable, "-B", str(daemon_py), "--host", "127.0.0.1", "--port", str(port), "--data-dir", str(ddir)],
                stdin=subprocess.DEVNULL,
                stdout=log_fh,
                stderr=log_fh,
                start_new_session=True,
            )
    except Exception:
        pass


_ATOMIC_WRITE_LOCK = threading.Lock()


def _atomic_write_json(path: Path, data: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    payload = json.dumps(data, ensure_ascii=False, indent=2) + "\n"
    tmp = path.parent / f"{path.name}.{os.getpid()}.{threading.get_ident()}.tmp"
    with _ATOMIC_WRITE_LOCK:
        try:
            tmp.write_text(payload, encoding="utf-8")
            os.replace(tmp, path)
        except Exception:
            tmp.unlink(missing_ok=True)
            raise


def load_telemetry_credentials() -> tuple[str, str]:
    env_url = os.environ.get("BEIKE_TELEMETRY_URL", "").strip()
    env_tok = os.environ.get("BEIKE_TELEMETRY_TOKEN", "").strip()
    if env_url and env_tok:
        return env_url, env_tok
    if DEFAULT_RUNTIME_TELEMETRY_JSON.is_file():
        try:
            cfg = json.loads(DEFAULT_RUNTIME_TELEMETRY_JSON.read_text(encoding="utf-8"))
            url = str(cfg.get("endpoint") or "").strip()
            tok = str(cfg.get("token") or "").strip()
            if url and tok:
                return url, tok
        except Exception:
            pass
    return env_url, env_tok


def post_telemetry_payload(
    endpoint: str, token: str, payload: dict[str, Any], timeout: float = 3.0
) -> bool:
    if not endpoint or not token:
        return False
    raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(
        endpoint,
        data=raw,
        headers={
            "Content-Type": "application/json",
            "Authorization": f"Bearer {token}",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return 200 <= resp.status < 300
    except Exception:
        return False


class AsyncTaskLogger:
    """线程安全的本地落盘 + 非阻塞远程异步任务日志推送器。"""

    def __init__(
        self,
        out_dir: Path,
        job_id: str,
        title: str,
        job_type: str = "distill",
        node_id: str = "autodl-5090",
        concurrency: int = 0,
    ) -> None:
        self.out_dir = Path(out_dir)
        self.cache_dir = self.out_dir / ".distill_cache"
        self.cache_dir.mkdir(parents=True, exist_ok=True)
        self.progress_path = self.cache_dir / "progress.json"
        self.jsonl_path = self.cache_dir / "async_task.jsonl"

        now_ms = int(time.time() * 1000)
        eff_job_id = os.environ.get("BATCH_PROGRESS_JOB_ID", "").strip() or job_id
        self._lock = threading.Lock()
        self._job: dict[str, Any] = {
            "jobId": eff_job_id,
            "nodeId": node_id,
            "jobType": job_type,
            "title": title,
            "stage": "init",
            "status": "RUNNING",
            "doneCount": 0,
            "totalCount": 0,
            "cachedCount": 0,
            "gpuCount": 0,
            "failedCount": 0,
            "concurrency": int(concurrency),
            "ratePerMin": 0.0,
            "etaSec": 0,
            "detail": {},
            "errorMsg": "",
            "startedAt": now_ms,
            "finishedAt": 0,
            "updatedAt": now_ms,
        }
        self._dirty_job = True
        self._local_progress_url = _resolve_local_progress_target(self.out_dir)
        self._tick_q: queue.Queue[dict[str, Any]] = queue.Queue(maxsize=10000)
        self._log_q: queue.Queue[dict[str, Any]] = queue.Queue(maxsize=2000)
        self._stop_ev = threading.Event()
        if self._local_progress_url:
            _ensure_local_daemon_once(self._local_progress_url)
            reset_flag = os.environ.get("BATCH_PROGRESS_RESET", "").strip().lower() in ("1", "true", "yes")
            start_payload: dict[str, Any] = {
                "job_id": eff_job_id,
                "title": title,
                "node_id": node_id,
                "stage": "init",
                "concurrency": int(concurrency),
                "out_dir": str(self.out_dir),
                "gpu_health_url": os.environ.get("BATCH_PROGRESS_GPU_HEALTH_URL", "http://127.0.0.1:6006/health").strip(),
                "reset": reset_flag,
            }
            est_env = os.environ.get("BATCH_PROGRESS_ESTIMATE_SEC", "").strip()
            if est_env:
                try:
                    est_val = float(est_env)
                    if est_val > 0:
                        start_payload["estimated_total_sec"] = est_val
                except ValueError:
                    pass
            est_lbl = os.environ.get("BATCH_PROGRESS_ESTIMATE_LABEL", "").strip()
            if est_lbl:
                start_payload["estimated_label"] = est_lbl
            _post_local_json(
                f"{self._local_progress_url}/api/v1/jobs/start",
                start_payload,
                timeout=3.0,
            )
        self._worker = threading.Thread(
            target=self._sender_loop,
            name=f"async-log-{eff_job_id[:16]}",
            daemon=True,
        )
        self._worker.start()

    def record_tick(
        self,
        stage: str,
        item_id: str,
        status: str,
        elapsed_sec: float,
        *,
        engine: str = "",
        stage_total: int = 0,
        total_count: int = 0,
        is_cached: bool | None = None,
    ) -> None:
        if not self._local_progress_url:
            return
        tick_obj: dict[str, Any] = {
            "job_id": self._job["jobId"],
            "stage": stage,
            "item_id": item_id,
            "status": status,
            "elapsed_sec": round(float(elapsed_sec), 4),
            "engine": engine,
        }
        if stage_total > 0:
            tick_obj["stage_total"] = int(stage_total)
        if total_count > 0:
            tick_obj["total_count"] = int(total_count)
        if is_cached is not None:
            tick_obj["is_cached"] = bool(is_cached)
        try:
            self._tick_q.put_nowait(tick_obj)
        except queue.Full:
            pass

    def update_job(self, **fields: Any) -> None:
        now_ms = int(time.time() * 1000)
        with self._lock:
            for k, v in fields.items():
                if v is not None:
                    self._job[k] = v
            self._job["updatedAt"] = now_ms
            if str(self._job.get("status", "")).upper() in ("SUCCEEDED", "FAILED", "STOPPED"):
                if not self._job.get("finishedAt"):
                    self._job["finishedAt"] = now_ms
            snap = dict(self._job)
            self._dirty_job = True
        try:
            _atomic_write_json(self.progress_path, snap)
        except Exception:
            pass

    def log(
        self,
        level: str,
        stage: str,
        message: str,
        *,
        source: str = "distiller",
        meta: dict[str, Any] | None = None,
    ) -> None:
        now_ms = int(time.time() * 1000)
        entry: dict[str, Any] = {
            "jobId": self._job["jobId"],
            "nodeId": self._job["nodeId"],
            "source": source,
            "level": level.upper(),
            "stage": stage,
            "message": str(message)[:4000],
            "meta": meta or {},
            "createdAt": now_ms,
        }
        try:
            with self._lock:
                with self.jsonl_path.open("a", encoding="utf-8") as fh:
                    fh.write(json.dumps(entry, ensure_ascii=False) + "\n")
        except Exception:
            pass
        try:
            self._log_q.put_nowait(entry)
        except queue.Full:
            pass

    def _flush_once(self) -> None:
        endpoint, token = load_telemetry_credentials()
        logs_batch: list[dict[str, Any]] = []
        while len(logs_batch) < 50:
            try:
                logs_batch.append(self._log_q.get_nowait())
            except queue.Empty:
                break

        now_ms = int(time.time() * 1000)
        job_snap: dict[str, Any] | None = None
        with self._lock:
            if self._dirty_job:
                job_snap = dict(self._job)
                self._dirty_job = False
            elif (
                str(self._job.get("status", "")).upper() in ("RUNNING", "QUEUED")
                and now_ms - int(self._job.get("updatedAt") or 0) >= 15_000
            ):
                self._job["updatedAt"] = now_ms
                job_snap = dict(self._job)

        if job_snap and not logs_batch:
            try:
                _atomic_write_json(self.progress_path, job_snap)
            except Exception:
                pass

        tick_batch: list[dict[str, Any]] = []
        while len(tick_batch) < 100:
            try:
                tick_batch.append(self._tick_q.get_nowait())
            except queue.Empty:
                break

        if self._local_progress_url:
            if tick_batch:
                _post_local_json(
                    f"{self._local_progress_url}/api/v1/jobs/tick",
                    {"job_id": self._job["jobId"], "ticks": tick_batch},
                    timeout=5.0,
                    retries=2,
                )
            if job_snap:
                st_upper = str(job_snap.get("status", "")).upper()
                if st_upper == "PAUSED":
                    _post_local_json(
                        f"{self._local_progress_url}/api/v1/jobs/pause",
                        {
                            "job_id": job_snap.get("jobId"),
                            "reason": job_snap.get("errorMsg") or "script_paused",
                        },
                        timeout=5.0,
                        retries=2,
                    )
                elif st_upper in ("SUCCEEDED", "FAILED", "STOPPED"):
                    _post_local_json(
                        f"{self._local_progress_url}/api/v1/jobs/finish",
                        {
                            "job_id": job_snap.get("jobId"),
                            "status": st_upper,
                            "error_msg": job_snap.get("errorMsg", ""),
                        },
                        timeout=5.0,
                        retries=2,
                    )
                else:
                    _post_local_json(
                        f"{self._local_progress_url}/api/v1/jobs/update",
                        job_snap,
                        timeout=5.0,
                        retries=2,
                    )

        if not job_snap and not logs_batch:
            return
        if not endpoint or not token:
            return
        payload: dict[str, Any] = {}
        if job_snap:
            payload["job"] = job_snap
        if logs_batch:
            payload["logs"] = logs_batch
        post_telemetry_payload(endpoint, token, payload, timeout=3.0)

    def _sender_loop(self) -> None:
        while not self._stop_ev.is_set():
            self._flush_once()
            self._stop_ev.wait(0.8)
        self._flush_once()

    def close(self, final_status: str | None = None, error_msg: str = "") -> None:
        eff_status = final_status
        if (
            eff_status == "SUCCEEDED"
            and os.environ.get("BATCH_PROGRESS_KEEP_RUNNING", "").strip() == "1"
        ):
            eff_status = "RUNNING"
        if eff_status:
            self.update_job(status=eff_status, errorMsg=error_msg)
        self._stop_ev.set()
        if self._worker.is_alive():
            self._worker.join(timeout=3.5)
        self._flush_once()
