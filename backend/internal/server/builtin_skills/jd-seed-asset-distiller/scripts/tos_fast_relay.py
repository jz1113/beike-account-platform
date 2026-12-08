#!/usr/bin/env python3
"""
零第三方依赖的火山引擎 TOS (S3 V4 Virtual-Hosted) 预签名高速中转助手。

设计原则：
1. 云端 GPU 实例绝不持有任何 AK/SK 长期密钥——全部预签名 PUT / GET / DELETE URL 均由本机生成后一次性下发；
2. 遵循贝壳平台 `ResolveTOSEndpoints` 规范，支持 `TOS_ENDPOINT` / `TOS_BUCKET` / `TOS_ACCESS_KEY_ID` / `TOS_SECRET_ACCESS_KEY` / `TOS_REGION`（兼兼容 `S3_*`）；
3. 支持从指定 env 文件（`TOS_ENV_FILE` 或常见本地 `.env`）安全加载配置，严禁向 stdout/stderr 打印密钥；
4. `download_parallel_ranges` 支持 HTTP `206 Partial Content` 8 线程并发分段拉取大包（不满足 206 或 < 4MB 自动退回单流 GET）。
"""

from __future__ import annotations

import hashlib
import hmac
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


@dataclass(frozen=True)
class TosConfig:
    endpoint: str
    bucket: str
    access_key: str
    secret_key: str
    region: str
    service: str = "s3"


def _strip_quotes(val: str) -> str:
    s = str(val or "").strip()
    if len(s) >= 2 and ((s[0] == s[-1] == '"') or (s[0] == s[-1] == "'")):
        return s[1:-1].strip()
    return s


def _load_env_file_defaults(extra_paths: list[Path] | None = None) -> dict[str, str]:
    merged: dict[str, str] = {}
    candidates: list[Path] = []
    if extra_paths:
        candidates.extend(extra_paths)
    env_hint = os.environ.get("TOS_ENV_FILE", "").strip()
    if env_hint:
        candidates.append(Path(env_hint).expanduser())
    beike_root = Path(
        os.environ.get("BEIKE_PROJECT_ROOT") or (Path.home() / "Downloads" / "贝壳AIGC内容管理平台")
    ).expanduser()
    candidates.extend([
        Path.home() / ".gemini" / "config" / "ai-media.env",
        beike_root / ".env",
        beike_root / "backend" / ".env",
    ])
    for fp in candidates:
        if not fp.is_file():
            continue
        try:
            for line in fp.read_text(encoding="utf-8", errors="ignore").splitlines():
                raw = line.strip()
                if (not raw) or raw.startswith("#") or ("=" not in raw):
                    continue
                if raw.startswith("export "):
                    raw = raw[7:].strip()
                k, v = raw.split("=", 1)
                k = k.strip()
                v = _strip_quotes(v)
                if k and k not in merged and v:
                    merged[k] = v
        except Exception:
            continue
    return merged


def resolve_tos_endpoints(raw_endpoint: str, bucket: str, raw_region: str) -> tuple[str, str]:
    """
    归一化火山引擎 TOS S3 兼容接入点与 Region（与平台 `storage_tos.go:ResolveTOSEndpoints` 一致）。
    返回: (s3_endpoint, region)
    """
    region = (raw_region or "").strip()
    ep = (raw_endpoint or "").strip().rstrip("/")
    if not ep:
        reg = (region or "cn-beijing").lower()
        if reg == "auto":
            reg = "cn-beijing"
        return f"https://tos-s3-{reg}.volces.com", reg

    if "://" not in ep:
        ep = "https://" + ep
    parsed = urllib.parse.urlparse(ep)
    scheme = (parsed.scheme or "https").lower()
    host = (parsed.hostname or "").lower()
    b_low = (bucket or "").strip().lower()
    if b_low and host.startswith(b_low + "."):
        host = host[len(b_low) + 1 :]

    for root_suffix in (".volces.com", ".ivolces.com", ".bytepluses.com"):
        if host.endswith(root_suffix):
            prefix = host[: -len(root_suffix)]
            parsed_region = ""
            if prefix.startswith("tos-s3-"):
                parsed_region = prefix[len("tos-s3-") :]
            elif prefix.startswith("tos-"):
                parsed_region = prefix[len("tos-") :]
            if parsed_region:
                if (not region) or region.lower() == "auto":
                    region = parsed_region
                s3_host = f"tos-s3-{parsed_region}{root_suffix}"
                if parsed.port:
                    s3_host = f"{s3_host}:{parsed.port}"
                return f"{scheme}://{s3_host}", region.lower()

    if (not region) or region.lower() == "auto":
        region = "cn-beijing"
    return f"{scheme}://{parsed.netloc}", region


def load_tos_config(extra_env_files: list[Path] | None = None) -> TosConfig | None:
    file_env = _load_env_file_defaults(extra_env_files)

    def _pick(*keys: str) -> str:
        for k in keys:
            v = os.environ.get(k, "").strip()
            if v:
                return v
            fv = file_env.get(k, "").strip()
            if fv:
                return fv
        return ""

    bucket = _pick("TOS_BUCKET_NAME", "TOS_BUCKET", "S3_BUCKET_NAME", "S3_BUCKET", "R2_BUCKET_NAME")
    ak = _pick("TOS_ACCESS_KEY_ID", "TOS_ACCESS_KEY", "S3_ACCESS_KEY_ID", "R2_ACCESS_KEY_ID")
    sk = _pick("TOS_SECRET_ACCESS_KEY", "TOS_SECRET_KEY", "S3_SECRET_ACCESS_KEY", "R2_SECRET_ACCESS_KEY")
    raw_ep = _pick("TOS_ENDPOINT", "S3_ENDPOINT")
    raw_reg = _pick("TOS_REGION", "S3_REGION")
    if not (bucket and ak and sk and (raw_ep or raw_reg)):
        return None
    s3_ep, reg = resolve_tos_endpoints(raw_ep, bucket, raw_reg)
    svc = _pick("TOS_SIG_SERVICE") or "s3"
    return TosConfig(
        endpoint=s3_ep,
        bucket=bucket,
        access_key=ak,
        secret_key=sk,
        region=reg,
        service=svc,
    )


def is_tos_configured(extra_env_files: list[Path] | None = None) -> bool:
    return load_tos_config(extra_env_files) is not None


def _hmac_sha256(key: bytes, msg: str) -> bytes:
    return hmac.new(key, msg.encode("utf-8"), hashlib.sha256).digest()


def _sigv4_signing_key(secret_key: str, date_stamp: str, region: str, service: str) -> bytes:
    k_date = _hmac_sha256(("AWS4" + secret_key).encode("utf-8"), date_stamp)
    k_region = _hmac_sha256(k_date, region)
    k_service = _hmac_sha256(k_region, service)
    return _hmac_sha256(k_service, "aws4_request")


def presign_url(
    cfg: TosConfig,
    method: str,
    object_key: str,
    expires: int = 900,
    now_dt: datetime | None = None,
) -> str:
    """生成 Virtual-Hosted Style AWS SigV4 预签名 URL（UNSIGNED-PAYLOAD）。"""
    clean_key = "/".join(
        urllib.parse.quote(seg, safe="") for seg in str(object_key).lstrip("/").split("/") if seg
    )
    parsed = urllib.parse.urlparse(cfg.endpoint)
    scheme = (parsed.scheme or "https").lower()
    base_host = parsed.netloc
    vh_host = f"{cfg.bucket}.{base_host}" if not base_host.lower().startswith(cfg.bucket.lower() + ".") else base_host
    canonical_uri = f"/{clean_key}"

    now = now_dt.astimezone(timezone.utc) if now_dt else datetime.now(timezone.utc)
    amz_date = now.strftime("%Y%m%dT%H%M%SZ")
    date_stamp = now.strftime("%Y%m%d")
    credential_scope = f"{date_stamp}/{cfg.region}/{cfg.service}/aws4_request"

    query_params: list[tuple[str, str]] = [
        ("X-Amz-Algorithm", "AWS4-HMAC-SHA256"),
        ("X-Amz-Credential", f"{cfg.access_key}/{credential_scope}"),
        ("X-Amz-Date", amz_date),
        ("X-Amz-Expires", str(max(60, int(expires)))),
        ("X-Amz-SignedHeaders", "host"),
    ]
    query_params.sort(key=lambda kv: (kv[0], kv[1]))
    canonical_query = "&".join(
        f"{urllib.parse.quote(k, safe='~')}={urllib.parse.quote(v, safe='~')}"
        for k, v in query_params
    )
    canonical_headers = f"host:{vh_host}\n"
    canonical_request = "\n".join([
        method.upper(),
        canonical_uri,
        canonical_query,
        canonical_headers,
        "host",
        "UNSIGNED-PAYLOAD",
    ])
    string_to_sign = "\n".join([
        "AWS4-HMAC-SHA256",
        amz_date,
        credential_scope,
        hashlib.sha256(canonical_request.encode("utf-8")).hexdigest(),
    ])
    signing_key = _sigv4_signing_key(cfg.secret_key, date_stamp, cfg.region, cfg.service)
    signature = hmac.new(signing_key, string_to_sign.encode("utf-8"), hashlib.sha256).hexdigest()
    return f"{scheme}://{vh_host}{canonical_uri}?{canonical_query}&X-Amz-Signature={signature}"


def _probe_remote_size(url: str, timeout: int = 30) -> tuple[int, bool]:
    """探测对象总字节数与服务端是否支持 Range 206 分片下载。"""
    req = urllib.request.Request(url, method="GET", headers={"Range": "bytes=0-0"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        status = getattr(resp, "status", resp.getcode())
        resp.read()
        if status == 206:
            cr = resp.headers.get("Content-Range", "")
            m = re.search(r"/(\d+)$", cr.strip())
            if m:
                return int(m.group(1)), True
        cl = resp.headers.get("Content-Length", "")
        if cl and cl.isdigit():
            return int(cl), False
    return 0, False


def download_parallel_ranges(
    url: str,
    dst_file: Path,
    workers: int = 8,
    chunk_mb: int = 4,
    timeout: int = 120,
) -> int:
    """使用 HTTP Range 并发分段极速拉回对象；小文件（< 4MB）或不支持 206 时自动单流直下。"""
    dst_file.parent.mkdir(parents=True, exist_ok=True)
    tmp_file = dst_file.with_name(f"{dst_file.name}.part.{os.getpid()}")
    chunk_bytes = max(1, int(chunk_mb)) * 1024 * 1024
    total_size, supports_range = _probe_remote_size(url, timeout=min(30, timeout))

    if (not supports_range) or total_size <= chunk_bytes:
        req = urllib.request.Request(url, method="GET")
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            data = resp.read()
        tmp_file.write_bytes(data)
        tmp_file.replace(dst_file)
        return len(data)

    # 预分配固定长度文件后并发写入互不重叠的字节切片
    with open(tmp_file, "wb") as fh:
        fh.truncate(total_size)

    ranges: list[tuple[int, int]] = []
    pos = 0
    while pos < total_size:
        end = min(total_size - 1, pos + chunk_bytes - 1)
        ranges.append((pos, end))
        pos = end + 1

    def _fetch_slice(seg: tuple[int, int]) -> None:
        start, end = seg
        expected = end - start + 1
        last_err: Exception | None = None
        for attempt in range(3):
            try:
                req = urllib.request.Request(
                    url,
                    method="GET",
                    headers={"Range": f"bytes={start}-{end}"},
                )
                with urllib.request.urlopen(req, timeout=timeout) as resp:
                    status = getattr(resp, "status", resp.getcode())
                    if status not in (200, 206):
                        raise RuntimeError(f"unexpected HTTP {status} for Range {start}-{end}")
                    payload = resp.read()
                if status == 200 and start == 0 and len(payload) == total_size:
                    with open(tmp_file, "r+b") as wf:
                        wf.seek(0)
                        wf.write(payload)
                    return
                if len(payload) != expected:
                    raise RuntimeError(f"short read {len(payload)} != {expected} for {start}-{end}")
                with open(tmp_file, "r+b") as wf:
                    wf.seek(start)
                    wf.write(payload)
                return
            except Exception as exc:
                last_err = exc
                time.sleep(0.4 * (attempt + 1))
        assert last_err is not None
        raise last_err

    try:
        eff_workers = max(1, min(int(workers), len(ranges)))
        with ThreadPoolExecutor(max_workers=eff_workers) as pool:
            list(pool.map(_fetch_slice, ranges))
        tmp_file.replace(dst_file)
        return total_size
    except Exception:
        tmp_file.unlink(missing_ok=True)
        raise


def delete_object_quiet(url: str, timeout: int = 20) -> bool:
    """清理 TOS 临时中转对象，失败时不抛异常避免阻断主流程。"""
    try:
        req = urllib.request.Request(url, method="DELETE")
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            resp.read()
        return True
    except Exception:
        return False


def relay_probe_summary(extra_env_files: list[Path] | None = None) -> dict[str, Any]:
    cfg = load_tos_config(extra_env_files)
    if cfg is None:
        return {"configured": False}
    return {
        "configured": True,
        "endpoint": cfg.endpoint,
        "bucket": cfg.bucket,
        "region": cfg.region,
        "service": cfg.service,
    }
