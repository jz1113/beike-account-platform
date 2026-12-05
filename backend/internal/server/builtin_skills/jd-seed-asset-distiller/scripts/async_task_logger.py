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
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

DEFAULT_RUNTIME_TELEMETRY_JSON = Path(
    "/Users/huayuzulin/Downloads/贝壳AIGC内容管理平台/.runtime/telemetry.json"
)


def _atomic_write_json(path: Path, data: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    tmp.replace(path)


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
        self._lock = threading.Lock()
        self._job: dict[str, Any] = {
            "jobId": job_id,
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
        self._log_q: queue.Queue[dict[str, Any]] = queue.Queue(maxsize=2000)
        self._stop_ev = threading.Event()
        self._worker = threading.Thread(
            target=self._sender_loop,
            name=f"async-log-{job_id[:16]}",
            daemon=True,
        )
        self._worker.start()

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
            self._stop_ev.wait(1.5)
        self._flush_once()

    def close(self, final_status: str | None = None, error_msg: str = "") -> None:
        if final_status:
            self.update_job(status=final_status, errorMsg=error_msg)
        self._stop_ev.set()
        if self._worker.is_alive():
            self._worker.join(timeout=3.5)
        self._flush_once()
