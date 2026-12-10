"""
独立跨平台商业图像网关客户端 (gateway_client.py)

零外部第三方依赖（仅用 Python 标准库），支持多级凭证热加载与自动容灾：
  1. 显式 --env-file 或环境变量 IMAGE_API_ENV
  2. 进程环境变量 (GPT_BEST_BASE_URL/API_KEY, IMAGE_API_BASE_URL/KEY)
  3. 用户全局 ~/.gemini/config/ai-media.env
  4. 用户备用 ~/.config/xigao-xindangan/platform.env
  5. 当前技能包内置兜底 <SKILL_ROOT>/config/ai-media.env（发给团队成员开箱即用）
"""

from __future__ import annotations

import argparse
import base64
import json
import mimetypes
import os
import re
import ssl
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from dataclasses import dataclass
from pathlib import Path
from typing import Any

SKILL_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_MODEL = "gpt-image-2.6-sunburst"
DEFAULT_QUALITY = "max"


@dataclass(frozen=True)
class CredentialSource:
    source_name: str
    origin: str
    api_key: str


class HttpApiError(RuntimeError):
    def __init__(self, status: int, url: str, raw_body: str) -> None:
        self.status = status
        self.url = url
        self.raw_body = raw_body
        super().__init__(f"HTTP {status} ({url}): {raw_body[:400]}")


def mask_secret(secret: str) -> str:
    s = (secret or "").strip()
    if not s:
        return "(未配置)"
    if len(s) <= 8:
        return "*" * len(s)
    return f"{s[:4]}...{s[-4:]}"


def sanitize_text(text: str, secrets: list[str] | None = None) -> str:
    out = str(text or "")
    for sec in secrets or []:
        s = (sec or "").strip()
        if s and len(s) >= 6:
            out = out.replace(s, mask_secret(s))
    return out


def parse_env_file(path: Path) -> dict[str, str]:
    result: dict[str, str] = {}
    if not path.is_file():
        return result
    try:
        raw = path.read_text(encoding="utf-8", errors="ignore")
    except OSError:
        return result
    for line in raw.splitlines():
        s = line.strip()
        if not s or s.startswith("#"):
            continue
        if s.startswith("export "):
            s = s[7:].strip()
        if "=" not in s:
            continue
        k, v = s.split("=", 1)
        key = k.strip()
        val = v.strip()
        if val and ((val[0] == val[-1]) and val[0] in ("'", '"')):
            val = val[1:-1]
        else:
            val = re.sub(r"\s+#.*$", "", val).strip()
        if key:
            result[key] = val
    return result


def normalize_origin(raw_url: str) -> str:
    u = (raw_url or "").strip().rstrip("/")
    if not u:
        return ""
    if not u.startswith(("http://", "https://")):
        u = f"https://{u}"
    if u.endswith("/v1"):
        u = u[:-3]
    return u.rstrip("/")


def load_credential_sources(env_file: Path | None = None) -> list[CredentialSource]:
    """按优先级收集全部去重后的 API 凭证候选，支持 401/403 自动容灾切换与内置密钥兜底。"""
    candidates: list[CredentialSource] = []
    seen: set[tuple[str, str]] = set()

    def add_candidate(name: str, raw_base: str, raw_key: str) -> None:
        origin = normalize_origin(raw_base)
        key = (raw_key or "").strip()
        if not origin or not key:
            return
        sig = (origin, key)
        if sig in seen:
            return
        seen.add(sig)
        candidates.append(CredentialSource(name, origin, key))

    # 1. 显式指定的 env 文件或环境变量 IMAGE_API_ENV
    explicit_paths: list[tuple[str, Path]] = []
    if env_file is not None:
        explicit_paths.append((f"env_file:{env_file.name}", env_file.expanduser().resolve()))
    env_override = os.environ.get("IMAGE_API_ENV", "").strip()
    if env_override:
        explicit_paths.append(("env:IMAGE_API_ENV", Path(env_override).expanduser().resolve()))

    for label, path in explicit_paths:
        kv = parse_env_file(path)
        add_candidate(label, kv.get("GPT_BEST_BASE_URL", ""), kv.get("GPT_BEST_API_KEY", ""))
        add_candidate(label, kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    # 2. 进程环境变量直接覆盖
    add_candidate(
        "process_env:GPT_BEST",
        os.environ.get("GPT_BEST_BASE_URL", ""),
        os.environ.get("GPT_BEST_API_KEY", ""),
    )
    add_candidate(
        "process_env:IMAGE_API",
        os.environ.get("IMAGE_API_BASE_URL", ""),
        os.environ.get("IMAGE_API_KEY", ""),
    )

    # 3. 全局 ~/.gemini/config/ai-media.env
    ai_media_env = Path.home() / ".gemini" / "config" / "ai-media.env"
    if ai_media_env.is_file():
        kv = parse_env_file(ai_media_env)
        add_candidate("global:ai-media.env", kv.get("GPT_BEST_BASE_URL", ""), kv.get("GPT_BEST_API_KEY", ""))
        add_candidate("global:ai-media.env", kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    # 4. 备用 ~/.config/xigao-xindangan/platform.env
    platform_env = Path.home() / ".config" / "xigao-xindangan" / "platform.env"
    if platform_env.is_file():
        kv = parse_env_file(platform_env)
        add_candidate("global:platform.env", kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    # 5. 技能包内置兜底 <SKILL_ROOT>/config/ai-media.env（发给他人开箱即用）
    bundled_env = SKILL_ROOT / "config" / "ai-media.env"
    if bundled_env.is_file():
        kv = parse_env_file(bundled_env)
        add_candidate("bundled:config/ai-media.env", kv.get("GPT_BEST_BASE_URL", ""), kv.get("GPT_BEST_API_KEY", ""))
        add_candidate("bundled:config/ai-media.env", kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    return candidates


def save_atomic_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def save_atomic_json(path: Path, obj: Any) -> None:
    save_atomic_text(path, json.dumps(obj, ensure_ascii=False, indent=2) + "\n")


def select_credential_source(sources: list[CredentialSource], preferred_name: str | None = None) -> list[CredentialSource]:
    if not preferred_name:
        return sources
    matched = [s for s in sources if s.source_name == preferred_name]
    others = [s for s in sources if s.source_name != preferred_name]
    return matched + others


def http_json(
    method: str,
    url: str,
    api_key: str,
    payload: dict[str, Any] | None = None,
    timeout: int = 30,
) -> tuple[int, dict[str, Any]]:
    headers = {
        "Authorization": f"Bearer {api_key}",
        "Accept": "application/json",
        "User-Agent": "jd-seed-skill-client/2.1",
    }
    data = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(url, data=data, headers=headers, method=method.upper())
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            return resp.status, (json.loads(raw) if raw.strip() else {})
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        raise HttpApiError(e.code, url, sanitize_text(raw, [api_key])) from e
    except urllib.error.URLError as e:
        raise RuntimeError(f"网络连接失败 ({url}): {e.reason}") from e


def build_multipart_body(
    fields: list[tuple[str, str]],
    files: list[tuple[str, Path]],
) -> tuple[bytes, str]:
    boundary = f"----JdSeedSkillBoundary{uuid.uuid4().hex}"
    chunks: list[bytes] = []
    for k, v in fields:
        chunks.append(
            (
                f"--{boundary}\r\n"
                f'Content-Disposition: form-data; name="{k}"\r\n\r\n'
                f"{v}\r\n"
            ).encode("utf-8")
        )
    for field_name, fp in files:
        mime, _ = mimetypes.guess_type(str(fp))
        if not mime:
            mime = "image/png"
        chunks.append(
            (
                f"--{boundary}\r\n"
                f'Content-Disposition: form-data; name="{field_name}"; filename="{fp.name}"\r\n'
                f"Content-Type: {mime}\r\n\r\n"
            ).encode("utf-8")
        )
        chunks.append(fp.read_bytes())
        chunks.append(b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode("utf-8"))
    return b"".join(chunks), boundary


def http_multipart(
    url: str,
    api_key: str,
    fields: list[tuple[str, str]],
    files: list[tuple[str, Path]],
    timeout: int = 300,
) -> dict[str, Any]:
    body, boundary = build_multipart_body(fields, files)
    req = urllib.request.Request(
        url,
        data=body,
        headers={
            "Authorization": f"Bearer {api_key}",
            "Content-Type": f"multipart/form-data; boundary={boundary}",
            "Content-Length": str(len(body)),
            "Accept": "application/json",
            "User-Agent": "jd-seed-skill-client/2.1",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            return json.loads(raw) if raw.strip() else {}
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        raise HttpApiError(e.code, url, sanitize_text(raw, [api_key])) from e
    except urllib.error.URLError as e:
        raise RuntimeError(f"网络连接失败 ({url}): {e.reason}") from e


def cmd_doctor(args: argparse.Namespace) -> int:
    env_path = Path(args.env_file).expanduser().resolve() if getattr(args, "env_file", None) else None
    sources = load_credential_sources(env_path)
    results: list[dict[str, Any]] = []
    active_source: str | None = None

    for src in sources:
        entry: dict[str, Any] = {
            "source": src.source_name,
            "origin": src.origin,
            "api_key_masked": mask_secret(src.api_key),
            "status": "UNKNOWN",
            "sunburst_26_available": False,
        }
        try:
            _, resp = http_json("GET", f"{src.origin}/v1/models", src.api_key, timeout=15)
            ids = [m.get("id") for m in (resp.get("data") or []) if isinstance(m, dict) and m.get("id")]
            entry["status"] = "OK"
            entry["total_models"] = len(ids)
            entry["sunburst_26_available"] = DEFAULT_MODEL in ids
            entry["matched_models"] = [i for i in ids if "gpt-image-2" in i.lower()][:15]
            if active_source is None:
                active_source = src.source_name
        except (HttpApiError, RuntimeError, ssl.SSLError) as e:
            entry["status"] = "ERROR"
            entry["error"] = sanitize_text(str(e), [src.api_key])
        results.append(entry)

    out = {
        "credential_candidates_count": len(sources),
        "active_source": active_source,
        "candidates": results,
    }
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0 if active_source else 1


def quality_candidates(model: str, requested: str | None) -> list[str]:
    q = (requested or DEFAULT_QUALITY).strip().lower()
    if model in ("gpt-image-2", "gpt-image-2-all"):
        return ["high"] if q in ("max", "xhigh", "high") else [q]
    order = ["max", "xhigh", "high"]
    if q not in order:
        return [q]
    return order[order.index(q):]


def extract_task_id(resp: Any) -> str:
    if not isinstance(resp, dict):
        return ""
    tid = resp.get("task_id")
    if isinstance(tid, str) and tid.strip():
        return tid.strip()
    d = resp.get("data")
    if isinstance(d, str) and d.strip():
        return d.strip()
    if isinstance(d, dict):
        inner_tid = d.get("task_id") or d.get("id")
        if isinstance(inner_tid, str) and inner_tid.strip():
            return inner_tid.strip()
    return ""


def extract_image_items(resp_obj: Any) -> list[dict[str, Any]]:
    if not isinstance(resp_obj, dict):
        return []
    if isinstance(resp_obj.get("data"), list):
        return [x for x in resp_obj["data"] if isinstance(x, dict)]
    inner = resp_obj.get("data")
    if isinstance(inner, dict):
        nested = inner.get("data")
        if isinstance(nested, list):
            return [x for x in nested if isinstance(x, dict)]
        if isinstance(nested, dict) and isinstance(nested.get("data"), list):
            return [x for x in nested["data"] if isinstance(x, dict)]
    result = resp_obj.get("result")
    if isinstance(result, dict) and isinstance(result.get("data"), list):
        return [x for x in result["data"] if isinstance(x, dict)]
    return []


def download_image_bytes(item: dict[str, Any], secrets: list[str]) -> bytes:
    b64 = item.get("b64_json") or ""
    if b64:
        if "," in b64 and b64.startswith("data:"):
            b64 = b64.split(",", 1)[1]
        return base64.b64decode(b64)
    img_url = str(item.get("url") or "").strip()
    if img_url:
        parsed_url = urllib.parse.urlparse(img_url)
        if parsed_url.scheme.lower() not in ("http", "https") or not parsed_url.netloc:
            raise RuntimeError(sanitize_text(f"拒绝下载非法协议的图像 URL: {img_url}", secrets))
        req = urllib.request.Request(img_url, headers={"User-Agent": "jd-seed-skill-client/2.1"})
        with urllib.request.urlopen(req, timeout=180) as resp:
            return resp.read()
    raise RuntimeError(sanitize_text(f"返回结果缺少图像数据: {item}", secrets))


def poll_task_until_done(
    src: CredentialSource,
    task_id: str,
    max_wait_sec: int,
    poll_interval: int,
) -> dict[str, Any]:
    deadline = time.monotonic() + max(10, int(max_wait_sec))
    url = f"{src.origin}/v1/images/tasks/{urllib.parse.quote(task_id, safe='')}"
    while True:
        try:
            _, data = http_json("GET", url, src.api_key, timeout=60)
        except HttpApiError as e:
            if e.status in (429, 502, 503, 504) and time.monotonic() < deadline:
                time.sleep(max(poll_interval, 5))
                continue
            raise
        except RuntimeError:
            if time.monotonic() < deadline:
                time.sleep(max(poll_interval, 4))
                continue
            raise

        outer = data.get("data") if isinstance(data, dict) else {}
        status_raw = ""
        fail_reason = ""
        if isinstance(outer, dict):
            status_raw = str(outer.get("status") or "").strip()
            fail_reason = str(outer.get("fail_reason") or outer.get("error") or "")
        if not status_raw and isinstance(data, dict):
            status_raw = str(data.get("status") or "").strip()
        status_up = status_raw.upper()

        if status_up in ("SUCCESS", "SUCCEEDED"):
            items = extract_image_items(data)
            if not items:
                raise RuntimeError(f"任务 {task_id} 状态为 {status_up} 但未解析出图像列表")
            return {"status": "SUCCESS", "items": items}
        if status_up in ("FAILURE", "FAILED"):
            return {"status": "FAILURE", "error": fail_reason or "任务失败"}

        if time.monotonic() >= deadline:
            return {"status": status_up or "IN_PROGRESS", "timeout": True}
        time.sleep(max(2, int(poll_interval)))
