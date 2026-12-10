"""
v4.1 动态清洗公共工具（由旧 v3/v3.1/按需模块精简抽取）
"""

from __future__ import annotations

import glob
import io
import json
import mimetypes
import os
import re
import shutil
import sqlite3
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any
from PIL import Image, ImageDraw, ImageFont, ImageOps
import numpy as np


# --- extracted helper ---
def save_json_atomic(path: Path, obj: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f"{path.name}.tmp.{os.getpid()}.{threading.get_ident()}.{uuid.uuid4().hex[:6]}")
    try:
        tmp.write_text(json.dumps(obj, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


# --- extracted helper ---
def save_text_atomic(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f"{path.name}.tmp.{os.getpid()}.{threading.get_ident()}.{uuid.uuid4().hex[:6]}")
    try:
        tmp.write_text(text, encoding="utf-8")
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


# --- extracted helper ---
def get_pingfang_font(size: int = 24, bold: bool = False) -> ImageFont.ImageFont | ImageFont.FreeTypeFont:
    """优先加载 macOS 原生 PingFang SC 字体，回退至 STHeiti / Hiragino Sans GB。"""
    pf_paths = sorted(glob.glob("/System/Library/AssetsV2/*/*/AssetData/PingFang.ttc"))
    for fp in pf_paths:
        # PingFang.ttc: index 3=PingFang SC Regular, index 8/7/6=Semibold/Medium
        indices = (8, 7, 3, 0) if bold else (3, 0)
        for idx in indices:
            try:
                f = ImageFont.truetype(fp, size=size, index=idx)
                return f
            except Exception:
                continue
    for fp in (
        "/System/Library/Fonts/PingFang.ttc",
        "/System/Library/Fonts/STHeiti Medium.ttc",
        "/System/Library/Fonts/Hiragino Sans GB.ttc",
        "/System/Library/Fonts/Supplemental/Songti.ttc",
        "/Library/Fonts/Arial Unicode.ttf",
    ):
        if Path(fp).is_file():
            try:
                return ImageFont.truetype(fp, size=size)
            except Exception:
                continue
    return ImageFont.load_default()


# --- extracted helper ---
def post_multipart_bridge(
    url: str,
    fields: dict[str, str],
    files: list[tuple[str, Path]] | None = None,
    timeout: int = 300,
    max_retries: int = 4,
    max_upload_side: int = 0,
) -> bytes:
    parsed_host = (urllib.parse.urlparse(url).hostname or "").strip().lower()
    use_loopback_zero_copy = (
        os.environ.get("FAST_VISION_LOCAL_LOOPBACK", "").strip() == "1"
        and parsed_host in ("127.0.0.1", "localhost", "::1")
        and bool(files)
        and all(fp.is_file() for _, fp in (files or []))
    )

    def _build_request(send_files: bool) -> urllib.request.Request:
        boundary = uuid.uuid4().hex
        parts: list[bytes] = []
        eff_fields = dict(fields)
        if (not send_files) and files:
            resolved_paths = [str(fp.resolve()) for _, fp in files]
            eff_fields["local_image_path"] = resolved_paths[0]
            eff_fields["local_image_paths"] = json.dumps(resolved_paths, ensure_ascii=False)
        for k, v in eff_fields.items():
            parts.append(
                f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode("utf-8")
            )
        if send_files:
            for field_name, fp in files or []:
                data = fp.read_bytes()
                send_name = fp.name
                ext = fp.suffix.lower()
                ctype = "image/png" if ext == ".png" else ("image/jpeg" if ext in (".jpg", ".jpeg") else (mimetypes.guess_type(fp.name)[0] or "application/octet-stream"))
                # 超大原图 (>550KB) 在内存预缩略为高质量 JPEG，避免跨隧道上行卡顿
                if max_upload_side > 0 and len(data) > 550_000:
                    try:
                        with Image.open(io.BytesIO(data)) as im:
                            im = ImageOps.exif_transpose(im).convert("RGB")
                            if max(im.size) > max_upload_side:
                                im.thumbnail((max_upload_side, max_upload_side), Image.Resampling.LANCZOS)
                            buf = io.BytesIO()
                            im.save(buf, format="JPEG", quality=94, subsampling=0)
                            compressed = buf.getvalue()
                            if len(compressed) < len(data):
                                data = compressed
                                send_name = f"{fp.stem}.jpg"
                                ctype = "image/jpeg"
                    except Exception:
                        pass
                parts.append(
                    f'--{boundary}\r\nContent-Disposition: form-data; name="{field_name}"; filename="{send_name}"\r\nContent-Type: {ctype}\r\n\r\n'.encode("utf-8")
                    + data
                    + b"\r\n"
                )
        parts.append(f"--{boundary}--\r\n".encode("utf-8"))
        body = b"".join(parts)
        return urllib.request.Request(
            url,
            data=body,
            headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
            method="POST",
        )

    retries = max(1, int(max_retries))
    last_err: Exception | None = None
    send_files_mode = not use_loopback_zero_copy
    for attempt in range(retries):
        req = _build_request(send_files=send_files_mode)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                return resp.read()
        except urllib.error.HTTPError as e:
            last_err = e
            if e.code == 406:
                detail = ""
                try:
                    detail = e.read().decode("utf-8", errors="replace")[:300]
                except Exception:
                    detail = str(e)
                raise RuntimeError(f"UNRECOVERABLE_ASSET (HTTP 406): {detail}") from e
            # 若旧版远端不识别 local_image_path 并返回 400/422，无缝退回字节流上传
            if (not send_files_mode) and e.code in (400, 422):
                send_files_mode = True
                continue
            if e.code in (429, 500, 502, 503, 504) and attempt < retries - 1:
                time.sleep(3 * (attempt + 1))
                continue
            raise
        except Exception as e:
            last_err = e
            if attempt < retries - 1:
                time.sleep(3 * (attempt + 1))
                continue
            raise
    assert last_err is not None
    raise last_err


# --- extracted helper ---
def _shrink_pil_for_vlm(img: Image.Image, max_side: int = 640) -> bytes:
    im = img.convert("RGB")
    im.thumbnail((max_side, max_side), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    im.save(buf, format="JPEG", quality=85)
    return buf.getvalue()


# --- extracted helper ---
def _shrink_image_for_vlm(img_path: Path, max_side: int = 640) -> bytes:
    with Image.open(img_path) as im:
        return _shrink_pil_for_vlm(im, max_side=max_side)


# --- extracted helper ---
def _post_vlm_jpeg_bytes(
    bridge_url: str,
    jpg_bytes: bytes,
    filename: str,
    prompt: str,
    timeout: int = 120,
    max_tokens: int | None = None,
) -> dict[str, Any]:
    """将压缩后的 JPEG 字节发送至桥接 /vlm 并解析 JSON 结果。"""
    boundary = uuid.uuid4().hex
    parts = [
        f'--{boundary}\r\nContent-Disposition: form-data; name="prompt"\r\n\r\n{prompt}\r\n'.encode("utf-8"),
        f'--{boundary}\r\nContent-Disposition: form-data; name="image"; filename="{filename}"\r\nContent-Type: image/jpeg\r\n\r\n'.encode("utf-8")
        + jpg_bytes
        + b"\r\n",
    ]
    if max_tokens is not None and int(max_tokens) > 0:
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="max_tokens"\r\n\r\n{int(max_tokens)}\r\n'.encode("utf-8")
        )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    body = b"".join(parts)
    req = urllib.request.Request(
        f"{bridge_url.rstrip('/')}/vlm",
        data=body,
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        raw = json.loads(resp.read().decode("utf-8"))
    txt = str(raw.get("text") or "").strip()
    if "{" in txt and "}" in txt:
        try:
            return json.loads(txt[txt.find("{") : txt.rfind("}") + 1])
        except Exception:
            pass
    return {"raw": txt}


# --- extracted helper ---
def vlm_inspect_bytes(
    bridge_url: str,
    img_path: Path,
    prompt: str,
    timeout: int = 120,
    max_tokens: int | None = None,
) -> dict[str, Any]:
    """将本地图片文件压缩至 640px JPEG 后调用桥接 /vlm，提速并避免大包超时。"""
    jpg_bytes = _shrink_image_for_vlm(img_path, max_side=640)
    return _post_vlm_jpeg_bytes(bridge_url, jpg_bytes, f"{img_path.stem}.jpg", prompt, timeout=timeout, max_tokens=max_tokens)


# --- extracted helper ---
def vlm_inspect_image_bytes(
    bridge_url: str,
    raw_bytes: bytes,
    prompt: str,
    max_side: int = 640,
    timeout: int = 45,
    max_tokens: int | None = None,
) -> dict[str, Any]:
    """将内存图像字节压缩后调用桥接 /vlm 执行实时语义复检，无需落盘临时文件。"""
    with Image.open(io.BytesIO(raw_bytes)) as im:
        jpg_bytes = _shrink_pil_for_vlm(im, max_side=max_side)
    return _post_vlm_jpeg_bytes(bridge_url, jpg_bytes, "candidate.jpg", prompt, timeout=timeout, max_tokens=max_tokens)


# --- extracted helper ---
def _parse_vlm_json_text(txt: str) -> dict[str, Any]:
    raw_s = str(txt or "").strip()
    if "{" in raw_s and "}" in raw_s:
        try:
            return json.loads(raw_s[raw_s.find("{") : raw_s.rfind("}") + 1])
        except Exception:
            pass
    return {"raw": raw_s}


# --- extracted helper ---
def vlm_inspect_batch_image_bytes(
    bridge_url: str,
    items: list[tuple[bytes, str]],
    max_side: int = 896,
    timeout: int = 120,
    max_tokens: int | None = 256,
) -> list[dict[str, Any]]:
    """批量将一组 (raw_bytes, prompt) 缩略为 JPEG 后一次调用 /vlm_batch 并解析 JSON 列表，兼容自动回退单路 /vlm。"""
    if not items:
        return []
    boundary = uuid.uuid4().hex
    parts: list[bytes] = []
    prompts_list: list[str] = []
    for idx, (raw_bytes, prompt) in enumerate(items):
        with Image.open(io.BytesIO(raw_bytes)) as im:
            jpg_bytes = _shrink_pil_for_vlm(im, max_side=max_side)
        prompts_list.append(str(prompt or ""))
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="images"; filename="batch_{idx:03d}.jpg"\r\nContent-Type: image/jpeg\r\n\r\n'.encode("utf-8")
            + jpg_bytes
            + b"\r\n"
        )
    parts.append(
        f'--{boundary}\r\nContent-Disposition: form-data; name="prompts"\r\n\r\n{json.dumps(prompts_list, ensure_ascii=False)}\r\n'.encode("utf-8")
    )
    if max_tokens is not None and int(max_tokens) > 0:
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="max_tokens"\r\n\r\n{int(max_tokens)}\r\n'.encode("utf-8")
        )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    body = b"".join(parts)
    req = urllib.request.Request(
        f"{bridge_url.rstrip('/')}/vlm_batch",
        data=body,
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = json.loads(resp.read().decode("utf-8"))
        texts = raw.get("texts")
        if isinstance(texts, list) and len(texts) == len(items):
            return [_parse_vlm_json_text(str(t)) for t in texts]
    except urllib.error.HTTPError as exc:
        if exc.code not in (404, 405, 501):
            pass
    except Exception:
        pass

    # 若远端不支持 /vlm_batch（如旧版桥接），自动降级并发单路 /vlm
    def _fallback_one(pair: tuple[bytes, str]) -> dict[str, Any]:
        rb, p_str = pair
        try:
            return vlm_inspect_image_bytes(bridge_url, rb, p_str, max_side=max_side, timeout=min(timeout, 60), max_tokens=max_tokens)
        except Exception:
            return {}

    workers = max(1, min(8, len(items)))
    if workers == 1:
        return [_fallback_one(it) for it in items]
    with ThreadPoolExecutor(max_workers=workers) as pool:
        return list(pool.map(_fallback_one, items))


# --- extracted helper ---
COLOR_HARMONY_V3: dict[str, dict[str, Any]] = {
    "COLOR-DARK-TONE": {
        "asset_uid": "color:COLOR-DARK-TONE",
        "bucket": "dark_tone",
        "title": "深暗色主品配色方案（纯黑/藏青/炭灰）",
        "label": "深暗色主品（纯黑/藏青/炭灰）",
        "inner_layer_hex": "#F5F5F3",
        "inner_layer_desc": "纯棉洁白微露领口/下摆 1.5cm 破黑提亮",
        "secondary_garment_hex": "#E3DDD3",
        "secondary_garment_desc": "燕麦米杏或浅水泥灰无标直筒下装",
        "footwear_hex": "#D8D6D1",
        "footwear_desc": "灰白无标休闲鞋呼应透气感",
        "background_hex": "#D4D3CE",
        "background_desc": "浅灰水刷石墙面与明亮自然天光，严防暗部死黑",
        "zone_overrides": {
            "headwear": {
                "summary": "深色帽饰用浅暖米灰外套与浅石阶明亮背景反差衬托头部轮廓",
                "upper_garment_hex": "#E3DDD3",
                "upper_garment_desc": "燕麦米杏或浅砂灰无标基础卫衣/软壳，提亮肩颈防止头肩混黑",
                "inner_layer_hex": "#F5F5F3",
                "inner_layer_desc": "纯白基础圆领微露领边提亮肤色",
                "lower_garment_hex": "#5C6066",
                "lower_garment_desc": "中炭灰无标直筒长裤",
                "footwear_hex": "#D8D6D1",
                "footwear_desc": "浅灰白无标休闲运动鞋",
                "background_hex": "#D4D3CE",
                "background_desc": "浅灰水刷石或明亮户外天光背景，清晰勾勒深色帽檐轮廓",
            },
            "handwear": {
                "summary": "深色手套搭配浅暖灰/燕麦色袖口外套，突出五指缝线与掌心纹理",
                "upper_garment_hex": "#DCD7CD",
                "upper_garment_desc": "浅燕麦或暖灰无标袖口外套，与深色手套形成清晰腕口分界",
                "inner_layer_hex": "#F5F5F3",
                "inner_layer_desc": "浅白微露内搭",
                "lower_garment_hex": "#4E5359",
                "lower_garment_desc": "中灰无标户外长裤",
                "footwear_hex": "#D8D6D1",
                "footwear_desc": "浅灰白运动鞋",
                "background_hex": "#D4D3CE",
                "background_desc": "浅石阶或浅灰户外步道，衬托深色手套掌心细节",
            },
            "upper_body": {
                "summary": "深色上衣用洁白微露内搭破黑、浅燕麦直筒裤提亮下半身",
                "upper_garment_hex": "#2A2C30",
                "upper_garment_desc": "（主品上装位）保持原深色主品固有色",
                "inner_layer_hex": "#F5F5F3",
                "inner_layer_desc": "纯棉洁白微露领口/下摆 1.5cm 破黑提亮",
                "lower_garment_hex": "#E3DDD3",
                "lower_garment_desc": "燕麦米杏或浅水泥灰无标直筒长裤",
                "footwear_hex": "#D8D6D1",
                "footwear_desc": "灰白无标休闲鞋呼应透气感",
                "background_hex": "#D4D3CE",
                "background_desc": "浅灰水刷石墙面与明亮自然天光，严防暗部死黑",
            },
            "lower_body": {
                "summary": "深色长裤配浅灰白上衣与灰白跑鞋，强化腿部线条与裤脚垂坠感",
                "upper_garment_hex": "#E8E6E0",
                "upper_garment_desc": "浅米白或冷灰白无标基础短款夹克/卫衣，拉开腰线层次",
                "inner_layer_hex": "#F7F7F5",
                "inner_layer_desc": "纯白基础内搭",
                "lower_garment_hex": "#2A2C30",
                "lower_garment_desc": "（主品下装位）保持原深色裤装固有色",
                "footwear_hex": "#E5E4DF",
                "footwear_desc": "浅灰白无标低帮运动鞋清晰托起裤脚",
                "background_hex": "#D4D3CE",
                "background_desc": "浅灰水泥地面或浅石板跑道，确保深色裤管边缘锐利",
            },
            "footwear": {
                "summary": "深色鞋履配浅水泥灰长裤与洁白短袜/浅色路面，防止鞋面与地面融黑",
                "upper_garment_hex": "#DCDAD3",
                "upper_garment_desc": "浅灰或米白无标休闲上装",
                "inner_layer_hex": "#F5F5F3",
                "inner_layer_desc": "纯白基础圆领内搭",
                "lower_garment_hex": "#C8C6BF",
                "lower_garment_desc": "浅水泥灰或浅卡其九分直筒裤，露出一截纯白无标运动袜",
                "footwear_hex": "#2A2C30",
                "footwear_desc": "（主品鞋履位）保持原深色鞋面与中底细节",
                "background_hex": "#D8D7D2",
                "background_desc": "浅色石板/浅灰水泥路面，让深色鞋身与大底轮廓高度可辨",
            },
        },
    },
    "COLOR-LIGHT-WHITE": {
        "asset_uid": "color:COLOR-LIGHT-WHITE",
        "bucket": "light_white",
        "title": "浅亮/纯白色主品配色方案（奶白/冰川灰）",
        "label": "浅亮/纯白色主品（奶白/冰川灰）",
        "inner_layer_hex": "#3B4248",
        "inner_layer_desc": "深炭灰打底做层次过渡",
        "secondary_garment_hex": "#3B4958",
        "secondary_garment_desc": "复古深丹宁蓝或深咖灰无标垂坠长裤压重",
        "footwear_hex": "#2A2C2E",
        "footwear_desc": "深色稳重鞋履锚定视觉底盘",
        "background_hex": "#7D7F7C",
        "background_desc": "树影斑驳的中灰砖步道与深色绿植背景，衬托主品轮廓不发白",
        "zone_overrides": {
            "headwear": {
                "summary": "浅亮色帽饰搭配深炭灰上装与中深绿植砖墙背景，突出帽身织纹",
                "upper_garment_hex": "#3B4248",
                "upper_garment_desc": "深炭灰或深藏青无标基础外套，稳住头肩下方视觉重心",
                "inner_layer_hex": "#52585E",
                "inner_layer_desc": "中深灰打底衫",
                "lower_garment_hex": "#2E3640",
                "lower_garment_desc": "深丹宁蓝或深炭灰长裤",
                "footwear_hex": "#2A2C2E",
                "footwear_desc": "深炭黑无标运动鞋",
                "background_hex": "#6E7469",
                "background_desc": "林荫深绿植或中深灰砖墙背景，避免白帽过曝融进天空",
            },
            "handwear": {
                "summary": "浅色手套配深炭灰或深海军蓝袖口，鲜明衬托手套立体指型",
                "upper_garment_hex": "#353B42",
                "upper_garment_desc": "深炭灰/藏青无标袖口外套，与浅色手套形成高对比腕口",
                "inner_layer_hex": "#4B5259",
                "inner_layer_desc": "中炭灰基础打底",
                "lower_garment_hex": "#2E3640",
                "lower_garment_desc": "深灰户外长裤",
                "footwear_hex": "#2A2C2E",
                "footwear_desc": "深色徒步鞋",
                "background_hex": "#7D7F7C",
                "background_desc": "中深灰岩石或深色树干步道背景",
            },
            "upper_body": {
                "summary": "浅亮上衣以深炭灰打底+深丹宁长裤压重，中灰树影背景防止发白",
                "upper_garment_hex": "#EDEBE5",
                "upper_garment_desc": "（主品上装位）保持原浅亮白色主品固有色",
                "inner_layer_hex": "#3B4248",
                "inner_layer_desc": "深炭灰打底做层次过渡",
                "lower_garment_hex": "#3B4958",
                "lower_garment_desc": "复古深丹宁蓝或深咖灰无标垂坠长裤压重",
                "footwear_hex": "#2A2C2E",
                "footwear_desc": "深色稳重鞋履锚定视觉底盘",
                "background_hex": "#7D7F7C",
                "background_desc": "树影斑驳的中灰砖步道与深色绿植背景，衬托主品轮廓不发白",
            },
            "lower_body": {
                "summary": "浅亮色长裤配深炭灰上装与深黑鞋履，锚定上下轮廓边界",
                "upper_garment_hex": "#3B4248",
                "upper_garment_desc": "深炭灰或藏青无标基础夹克/卫衣",
                "inner_layer_hex": "#D8D6D0",
                "inner_layer_desc": "极简浅灰圆领打底",
                "lower_garment_hex": "#EDEBE5",
                "lower_garment_desc": "（主品下装位）保持原浅色长裤固有色",
                "footwear_hex": "#2A2C2E",
                "footwear_desc": "深黑炭灰无标运动鞋压住裤脚",
                "background_hex": "#7D7F7C",
                "background_desc": "中深灰柏油/青石地面，避免浅色裤脚融入地面",
            },
            "footwear": {
                "summary": "浅亮白鞋履配深炭灰垂坠裤管与中深色石板路面，突出鞋型与大底层次",
                "upper_garment_hex": "#4A5158",
                "upper_garment_desc": "中深灰基础素色上装",
                "inner_layer_hex": "#3B4248",
                "inner_layer_desc": "深炭灰内搭",
                "lower_garment_hex": "#343B44",
                "lower_garment_desc": "深炭灰或深水洗丹宁长裤，形成深浅鞋裤反差",
                "footwear_hex": "#EDEBE5",
                "footwear_desc": "（主品鞋履位）保持原浅白鞋面与净白质感",
                "background_hex": "#737572",
                "background_desc": "中深灰柏油跑道或湿润青石路面，让浅色鞋底轮廓清晰立现",
            },
        },
    },
    "COLOR-VIVID-ACCENT": {
        "asset_uid": "color:COLOR-VIVID-ACCENT",
        "bucket": "vivid_accent",
        "title": "高饱和亮色/多拼色主品配色方案",
        "label": "高饱和亮色/多拼色主品",
        "inner_layer_hex": "#FFFFFF",
        "inner_layer_desc": "无彩色纯白基础内搭（饱和度<8%）",
        "secondary_garment_hex": "#2B2D30",
        "secondary_garment_desc": "无彩色纯黑/炭灰/浅灰基础无标下装，锁死唯一视觉焦点",
        "footwear_hex": "#F0EFEA",
        "footwear_desc": "极简黑白灰鞋款不抢主品风头",
        "background_hex": "#CFCFC9",
        "background_desc": "低饱和极简水泥灰街景墙面",
        "zone_overrides": {
            "headwear": {
                "summary": "亮色帽饰搭配无彩色纯黑/炭灰上装与水泥灰墙面，全画幅锁死唯一色彩焦点",
                "upper_garment_hex": "#2B2D30",
                "upper_garment_desc": "无彩色纯黑或炭灰无标极简外套（饱和度<5%）",
                "inner_layer_hex": "#FFFFFF",
                "inner_layer_desc": "无彩色纯白圆领打底微露领口",
                "lower_garment_hex": "#46494E",
                "lower_garment_desc": "深灰无标直筒裤",
                "footwear_hex": "#F0EFEA",
                "footwear_desc": "极简灰白运动鞋",
                "background_hex": "#CFCFC9",
                "background_desc": "低饱和极简水泥灰建筑墙面与石阶",
            },
            "handwear": {
                "summary": "亮色/拼色手套搭配无彩色黑白灰袖口与水泥路面，不抢视觉焦点",
                "upper_garment_hex": "#2B2D30",
                "upper_garment_desc": "纯黑/深灰无标袖口外套，零其他亮色点缀",
                "inner_layer_hex": "#FFFFFF",
                "inner_layer_desc": "纯白基础内搭",
                "lower_garment_hex": "#3B3E42",
                "lower_garment_desc": "无彩色炭灰长裤",
                "footwear_hex": "#EAE9E4",
                "footwear_desc": "极简灰白鞋履",
                "background_hex": "#CFCFC9",
                "background_desc": "中性浅水泥灰户外环境",
            },
            "upper_body": {
                "summary": "亮色上衣配纯白内搭+纯黑/炭灰下装+极简黑白灰鞋与水泥背景",
                "upper_garment_hex": "#C84B31",
                "upper_garment_desc": "（主品上装位）保持原高饱和/拼色主品固有色",
                "inner_layer_hex": "#FFFFFF",
                "inner_layer_desc": "无彩色纯白基础内搭（饱和度<8%）",
                "lower_garment_hex": "#2B2D30",
                "lower_garment_desc": "无彩色纯黑/炭灰基础无标下装，锁死唯一视觉焦点",
                "footwear_hex": "#F0EFEA",
                "footwear_desc": "极简黑白灰鞋款不抢主品风头",
                "background_hex": "#CFCFC9",
                "background_desc": "低饱和极简水泥灰街景墙面",
            },
            "lower_body": {
                "summary": "亮色长裤配纯白/纯黑极简无彩色上衣与灰白鞋履，避免上下撞色杂乱",
                "upper_garment_hex": "#2B2D30",
                "upper_garment_desc": "无彩色炭黑或纯白极简无标卫衣/外套",
                "inner_layer_hex": "#FFFFFF",
                "inner_layer_desc": "纯白无标圆领T恤",
                "lower_garment_hex": "#C84B31",
                "lower_garment_desc": "（主品下装位）保持原亮色/拼色裤装固有色",
                "footwear_hex": "#F0EFEA",
                "footwear_desc": "极简灰白运动鞋收尾",
                "background_hex": "#CFCFC9",
                "background_desc": "低饱和水泥灰街景或跑道旁墙面",
            },
            "footwear": {
                "summary": "亮色/多拼色鞋履配无彩色纯黑或浅灰长裤，聚焦脚部配色设计",
                "upper_garment_hex": "#3A3D42",
                "upper_garment_desc": "炭灰极简素色上衣",
                "inner_layer_hex": "#FFFFFF",
                "inner_layer_desc": "纯白基础内搭",
                "lower_garment_hex": "#2B2D30",
                "lower_garment_desc": "无彩色纯黑或中灰直筒长裤，完全不抢鞋款视觉重心",
                "footwear_hex": "#C84B31",
                "footwear_desc": "（主品鞋履位）保持原亮色/拼色鞋款固有色",
                "background_hex": "#CFCFC9",
                "background_desc": "低饱和浅水泥灰地面，衬托鞋身饱满色彩",
            },
        },
    },
    "COLOR-EARTH-NEUTRAL": {
        "asset_uid": "color:COLOR-EARTH-NEUTRAL",
        "bucket": "earth_neutral",
        "title": "大地色系主品配色方案（卡其/军绿/浅咖）",
        "label": "大地色系（卡其/军绿/浅咖）",
        "inner_layer_hex": "#F7F5EE",
        "inner_layer_desc": "暖米白纯色基础打底",
        "secondary_garment_hex": "#454A4F",
        "secondary_garment_desc": "炭黑或深水洗丹宁无标阔腿裤",
        "footwear_hex": "#D5CEC2",
        "footwear_desc": "米灰复古运动鞋同色系呼应",
        "background_hex": "#C8C6BE",
        "background_desc": "干净户外浅石阶、暖阳街角或郊野砂石步道",
        "zone_overrides": {
            "headwear": {
                "summary": "大地色帽饰搭配暖米白打底与炭黑/深咖外套，融入暖阳山野/石阶氛围",
                "upper_garment_hex": "#454A4F",
                "upper_garment_desc": "炭灰或深水洗丹宁无标夹克，与卡其/军绿帽饰自然协调",
                "inner_layer_hex": "#F7F5EE",
                "inner_layer_desc": "暖米白基础打底",
                "lower_garment_hex": "#3A3E42",
                "lower_garment_desc": "炭黑直筒长裤",
                "footwear_hex": "#D5CEC2",
                "footwear_desc": "米灰复古运动鞋",
                "background_hex": "#C8C6BE",
                "background_desc": "户外浅石阶或暖阳砂石步道",
            },
            "handwear": {
                "summary": "大地色手套搭配暖米白/深军绿或炭灰袖口，呈现山系硬朗质感",
                "upper_garment_hex": "#454A4F",
                "upper_garment_desc": "深炭灰或浅米灰无标袖口外套",
                "inner_layer_hex": "#F7F5EE",
                "inner_layer_desc": "暖米白内搭",
                "lower_garment_hex": "#3B3E40",
                "lower_garment_desc": "炭灰户外裤",
                "footwear_hex": "#D5CEC2",
                "footwear_desc": "米灰复古鞋",
                "background_hex": "#C8C6BE",
                "background_desc": "郊野木栈道或浅岩路面",
            },
            "upper_body": {
                "summary": "大地色上衣配暖米白打底+炭黑阔腿裤+米灰复古鞋，整体温润有层次",
                "upper_garment_hex": "#8B7B65",
                "upper_garment_desc": "（主品上装位）保持原卡其/军绿/浅咖主品固有色",
                "inner_layer_hex": "#F7F5EE",
                "inner_layer_desc": "暖米白纯色基础打底",
                "lower_garment_hex": "#454A4F",
                "lower_garment_desc": "炭黑或深水洗丹宁无标阔腿裤",
                "footwear_hex": "#D5CEC2",
                "footwear_desc": "米灰复古运动鞋同色系呼应",
                "background_hex": "#C8C6BE",
                "background_desc": "干净户外浅石阶、暖阳街角或郊野砂石步道",
            },
            "lower_body": {
                "summary": "大地色长裤配暖米白上装与米灰运动鞋，体现山系松弛比例",
                "upper_garment_hex": "#F7F5EE",
                "upper_garment_desc": "暖米白或浅燕麦无标套头卫衣/防风夹克",
                "inner_layer_hex": "#EAE5D9",
                "inner_layer_desc": "暖米灰打底",
                "lower_garment_hex": "#8B7B65",
                "lower_garment_desc": "（主品下装位）保持原卡其/军绿长裤固有色",
                "footwear_hex": "#D5CEC2",
                "footwear_desc": "米灰或浅咖复古鞋呼应",
                "background_hex": "#C8C6BE",
                "background_desc": "浅石阶与公园林荫步道",
            },
            "footwear": {
                "summary": "大地色鞋履配炭灰/深水洗丹宁裤与暖米灰袜口，呼应山野碎石路面",
                "upper_garment_hex": "#F7F5EE",
                "upper_garment_desc": "暖米白无标休闲上装",
                "inner_layer_hex": "#EAE5D9",
                "inner_layer_desc": "米白打底",
                "lower_garment_hex": "#454A4F",
                "lower_garment_desc": "炭黑或深水洗丹宁长裤，与大地色鞋面形成经典反差",
                "footwear_hex": "#8B7B65",
                "footwear_desc": "（主品鞋履位）保持原卡其/军绿/棕咖鞋款固有色",
                "background_hex": "#C8C6BE",
                "background_desc": "浅灰色户外石板或公园微湿碎石步道",
            },
        },
    },
    "COLOR-COOL-OUTDOOR": {
        "asset_uid": "color:COLOR-COOL-OUTDOOR",
        "bucket": "cool_outdoor",
        "title": "冷调户外主品配色方案（雾霾蓝/鼠尾草绿）",
        "label": "冷调户外（雾霾蓝/鼠尾草绿）",
        "inner_layer_hex": "#F2F4F7",
        "inner_layer_desc": "冷白极简圆领打底",
        "secondary_garment_hex": "#2F353B",
        "secondary_garment_desc": "深冷灰无标机能裤或黑色直筒裤",
        "footwear_hex": "#BFC4CA",
        "footwear_desc": "冷银灰无标网面休闲鞋",
        "background_hex": "#B7BCC0",
        "background_desc": "冷调水泥城市天桥、微阴天滨江步道或山野岩石背景",
        "zone_overrides": {
            "headwear": {
                "summary": "冷调帽饰配深冷灰外套与冷白微露打底，展现清透机能户外感",
                "upper_garment_hex": "#2F353B",
                "upper_garment_desc": "深冷灰无标机能软壳或基础夹克",
                "inner_layer_hex": "#F2F4F7",
                "inner_layer_desc": "冷白极简圆领打底",
                "lower_garment_hex": "#3A4047",
                "lower_garment_desc": "冷灰直筒长裤",
                "footwear_hex": "#BFC4CA",
                "footwear_desc": "冷银灰网面休闲鞋",
                "background_hex": "#B7BCC0",
                "background_desc": "阴天水泥天桥或山野冷灰岩石背景",
            },
            "handwear": {
                "summary": "冷调手套配深冷灰/冷白袖口，凸显冷色调清冽层次",
                "upper_garment_hex": "#2F353B",
                "upper_garment_desc": "深冷灰无标袖口",
                "inner_layer_hex": "#F2F4F7",
                "inner_layer_desc": "冷白打底",
                "lower_garment_hex": "#363C42",
                "lower_garment_desc": "深冷灰机能长裤",
                "footwear_hex": "#BFC4CA",
                "footwear_desc": "冷银灰跑鞋",
                "background_hex": "#B7BCC0",
                "background_desc": "冷调滨江步道或山野碎石背景",
            },
            "upper_body": {
                "summary": "冷调上衣配冷白打底+深冷灰机能裤+冷银灰鞋履，保持清透户外感",
                "upper_garment_hex": "#5B7888",
                "upper_garment_desc": "（主品上装位）保持原雾霾蓝/鼠尾草绿主品固有色",
                "inner_layer_hex": "#F2F4F7",
                "inner_layer_desc": "冷白极简圆领打底",
                "lower_garment_hex": "#2F353B",
                "lower_garment_desc": "深冷灰无标机能裤或黑色直筒裤",
                "footwear_hex": "#BFC4CA",
                "footwear_desc": "冷银灰无标网面休闲鞋",
                "background_hex": "#B7BCC0",
                "background_desc": "冷调水泥城市天桥、微阴天滨江步道或山野岩石背景",
            },
            "lower_body": {
                "summary": "冷调长裤配冷白上装与冷银灰鞋履，保持轻盈冷峻协调感",
                "upper_garment_hex": "#F2F4F7",
                "upper_garment_desc": "冷白或浅冷灰极简连帽卫衣/夹克",
                "inner_layer_hex": "#E4E8EC",
                "inner_layer_desc": "冷灰打底",
                "lower_garment_hex": "#5B7888",
                "lower_garment_desc": "（主品下装位）保持原雾霾蓝/鼠尾草绿裤装固有色",
                "footwear_hex": "#BFC4CA",
                "footwear_desc": "冷银灰无标网面鞋",
                "background_hex": "#B7BCC0",
                "background_desc": "冷调水泥天桥或微阴天跑道",
            },
            "footwear": {
                "summary": "冷调鞋履配深冷灰机能长裤与冷灰岩石地面，突出网面质感",
                "upper_garment_hex": "#E6E9ED",
                "upper_garment_desc": "浅冷灰极简外套",
                "inner_layer_hex": "#F2F4F7",
                "inner_layer_desc": "冷白基础内搭",
                "lower_garment_hex": "#2F353B",
                "lower_garment_desc": "深冷灰无标机能长裤",
                "footwear_hex": "#5B7888",
                "footwear_desc": "（主品鞋履位）保持原雾霾蓝/鼠尾草绿鞋款固有色",
                "background_hex": "#B7BCC0",
                "background_desc": "冷调水泥路面或山野冷灰碎石",
            },
        },
    },
}


# --- extracted helper ---
def _classify_hex_bucket_v3(hex_color: str) -> str:
    h = hex_color.lstrip("#")
    r, g, b = int(h[0:2], 16) / 255.0, int(h[2:4], 16) / 255.0, int(h[4:6], 16) / 255.0
    mx, mn = max(r, g, b), min(r, g, b)
    luma = 0.299 * r + 0.587 * g + 0.114 * b
    sat = (mx - mn) / mx if mx > 1e-6 else 0.0
    if luma < 0.28:
        return "COLOR-DARK-TONE"
    if luma > 0.72 and sat < 0.22:
        return "COLOR-LIGHT-WHITE"
    if sat > 0.35:
        return "COLOR-VIVID-ACCENT"
    if b > r + 0.06 or g > r + 0.05:
        return "COLOR-COOL-OUTDOOR"
    return "COLOR-EARTH-NEUTRAL"


# --- extracted helper ---
def render_single_color_harmony_card(cid: str, rule: dict[str, Any], out_png: Path) -> None:
    """用 Pillow + PingFang SC 为单套配色法则绘制 1200x900 独立高清配色样张。"""
    W, H = 1200, 900
    img = Image.new("RGB", (W, H), (247, 247, 245))
    draw = ImageDraw.Draw(img)

    f_title = get_pingfang_font(34, bold=True)
    f_sub = get_pingfang_font(20, bold=False)
    f_h2 = get_pingfang_font(22, bold=True)
    f_body = get_pingfang_font(18, bold=False)
    f_small = get_pingfang_font(14, bold=False)
    f_mono = get_pingfang_font(17, bold=True)

    def _fit_text(text: str, font: Any, max_w: int) -> str:
        t = str(text or "")
        if draw.textlength(t, font=font) <= max_w:
            return t
        while len(t) > 1 and draw.textlength(t + "…", font=font) > max_w:
            t = t[:-1]
        return t + "…"

    # Header bar
    draw.rectangle((0, 0, W, 118), fill=(255, 255, 255))
    draw.line([(0, 118), (W, 118)], fill=(224, 226, 230), width=2)
    draw.text((44, 24), rule["title"], fill=(24, 26, 30), font=f_title)
    draw.text(
        (44, 74),
        f"UID: {rule['asset_uid']}   |   桶位: {rule['bucket']}   |   实拍命中样本: {rule.get('observed_sample_count', 0)} 张",
        fill=(96, 102, 112),
        font=f_sub,
    )

    # Top global swatch strip
    top_swatches = [
        ("主品基调", (rule["zone_overrides"]["upper_body"]["upper_garment_hex"]), "主体核心单品"),
        ("内搭破色", rule["inner_layer_hex"], rule["inner_layer_desc"]),
        ("陪衬下装", rule["secondary_garment_hex"], rule["secondary_garment_desc"]),
        ("鞋履锚点", rule["footwear_hex"], rule["footwear_desc"]),
        ("环境底色", rule["background_hex"], rule["background_desc"]),
    ]
    sx = 44
    sw = 212
    for lbl, hx, desc in top_swatches:
        draw.rounded_rectangle((sx, 142, sx + sw, 286), radius=14, fill=(255, 255, 255), outline=(224, 226, 230), width=2)
        draw.rounded_rectangle((sx + 12, 154, sx + sw - 12, 218), radius=10, fill=hx, outline=(195, 198, 204), width=1)
        draw.text((sx + 14, 226), _fit_text(f"{lbl}  {hx}", f_mono, sw - 28), fill=(28, 30, 34), font=f_mono)
        draw.text((sx + 14, 254), _fit_text(desc, f_small, sw - 28), fill=(100, 105, 114), font=f_small)
        sx += sw + 13

    # Zone overrides matrix (5 rows)
    draw.text((44, 312), "部位自适应陪衬色矩阵 (zone_overrides · 避免主品=上衣错误假设)", fill=(28, 30, 34), font=f_h2)
    zone_labels = [
        ("headwear", "头饰 headwear"),
        ("handwear", "手部 handwear"),
        ("upper_body", "上装 upper_body"),
        ("lower_body", "下装 lower_body"),
        ("footwear", "鞋履 footwear"),
    ]
    ry = 354
    for zkey, zlabel in zone_labels:
        zinfo = rule["zone_overrides"][zkey]
        draw.rounded_rectangle((44, ry, W - 44, ry + 94), radius=12, fill=(255, 255, 255), outline=(224, 226, 230), width=2)
        draw.rounded_rectangle((58, ry + 14, 234, ry + 50), radius=8, fill=(240, 242, 246))
        draw.text((70, ry + 20), zlabel, fill=(32, 38, 48), font=f_mono)

        # 4 mini chips: upper, inner, lower, foot, bg
        chips = [
            ("上装", zinfo["upper_garment_hex"]),
            ("内搭", zinfo["inner_layer_hex"]),
            ("下装", zinfo["lower_garment_hex"]),
            ("鞋履", zinfo["footwear_hex"]),
            ("背景", zinfo["background_hex"]),
        ]
        cx = 252
        for cname, chx in chips:
            draw.rounded_rectangle((cx, ry + 14, cx + 38, ry + 50), radius=6, fill=chx, outline=(180, 184, 190), width=1)
            draw.text((cx + 46, ry + 14), f"{cname}", fill=(95, 100, 110), font=f_body)
            draw.text((cx + 46, ry + 34), chx, fill=(30, 32, 38), font=f_mono)
            cx += 182
        draw.text((58, ry + 60), f"编排策略：{zinfo['summary']}", fill=(72, 78, 88), font=f_body)
        ry += 104

    out_png.parent.mkdir(parents=True, exist_ok=True)
    img.save(out_png, format="PNG", optimize=True, compress_level=9)


# --- extracted helper ---
CAMERA_RULES_V31: list[dict[str, Any]] = [
    {
        "id": "CAM-RULE-HEAD-CLOSEUP",
        "asset_uid": "camera:CAM-RULE-HEAD-CLOSEUP",
        "title": "头饰头肩近景 · 50mm 平视微仰",
        "body_zones": ["headwear"],
        "shot_scales": ["HEAD_CLOSEUP", "CHEST_HALF"],
        "focal_length": "50mm",
        "angle": "平视微仰 3°",
        "aperture": "f/2.8",
        "device": "50mm f/2.8 人像近景镜头感（iPhone 2x 人像原生光学透视）",
        "dof": "帽檐、帽顶织纹与面部轮廓锐利清晰，背景呈柔和渐进光学虚化但保留户外/街景空间辨识度",
        "composition_rule": "头部与帽饰居中略偏上留白 12%~15%，肩锁骨处自然裁切收边，突出帽型贴合度与额侧修饰感",
        "color_rule": "白平衡自然还原帽饰固有色，严防高饱和滤镜偏色",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-HAND-DETAIL",
        "asset_uid": "camera:CAM-RULE-HAND-DETAIL",
        "title": "手部近距实测 · 35mm 微俯握持视角",
        "body_zones": ["handwear"],
        "shot_scales": ["HAND_DETAIL", "CHEST_HALF", "MACRO_DETAIL"],
        "focal_length": "35mm",
        "angle": "平视或微俯 20°",
        "aperture": "f/3.5",
        "device": "35mm f/3.5 纪实近景抓拍镜头",
        "dof": "十指关节、掌心防滑硅胶纹理与袖口收紧处全焦锐利，背景保持柔和过渡不抢手部轮廓",
        "composition_rule": "双手置于画面视觉中心，完整保留指尖与腕口接缝，严禁双手插兜或被躯干遮挡",
        "color_rule": "精准还原手套面料与防滑涂层的真实亚光质感",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-UPPER-FULL",
        "asset_uid": "camera:CAM-RULE-UPPER-FULL",
        "title": "上装全身/七分街拍 · 28mm 深景深直拍",
        "body_zones": ["upper_body"],
        "shot_scales": ["FULL_BODY", "THREE_QUARTER"],
        "focal_length": "28mm",
        "angle": "齐胸平视至微仰 6°",
        "aperture": "f/4.0",
        "device": "iPhone 28mm 原生广角深景深直拍",
        "dof": "真实深景深（衣身立体剪裁、背景砖墙肌理与地面透视均清晰有层次，严禁假奶油虚化）",
        "composition_rule": "主体上下左右保留 10%~12% 呼吸留白，肩线与下摆落位完整展示，严禁切头或切袖",
        "color_rule": "关闭重胶片滤镜，忠实还原服装色块拼接与压胶线条",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-UPPER-CHEST",
        "asset_uid": "camera:CAM-RULE-UPPER-CHEST",
        "title": "上装胸上立领/坐姿 · 35mm 平视纪实",
        "body_zones": ["upper_body"],
        "shot_scales": ["CHEST_HALF", "SEATED_FULL"],
        "focal_length": "35mm",
        "angle": "平视 0°",
        "aperture": "f/3.2",
        "device": "35mm f/3.2 生活抓拍镜头",
        "dof": "立领防风结构、前襟拉链与面料褶皱立体分明，远景建筑与树木保留生活空间感",
        "composition_rule": "人物居画面中央略偏侧，突出立领高度、肩笼活动量与自然坐姿松弛感",
        "color_rule": "清透真实街拍色调，高光不过曝、暗部细节通透",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-LOWER-FULL",
        "asset_uid": "camera:CAM-RULE-LOWER-FULL",
        "title": "下装腿型延展 · 26mm 齐腰微仰广角",
        "body_zones": ["lower_body"],
        "shot_scales": ["FULL_BODY", "THREE_QUARTER", "SEATED_FULL"],
        "focal_length": "26mm",
        "angle": "齐腰微仰 8°",
        "aperture": "f/2.8",
        "device": "iPhone 26mm 微仰 8° 全身直拍",
        "dof": "真实深景深配合路面透视延展，大腿围度、膝部立体省道与裤脚垂坠感清晰利落",
        "composition_rule": "拉长下肢比例的同时严格保证头顶与鞋底不贴边截断，双手微离胯侧不遮裤线",
        "color_rule": "真实还原深色/大地色裤装纹理，避免黑色死黑糊成一片",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-FOOT-LOW",
        "asset_uid": "camera:CAM-RULE-FOOT-LOW",
        "title": "鞋履贴地低机位 · 24mm 广角微仰",
        "body_zones": ["footwear"],
        "shot_scales": ["LOW_ANGLE_SHOE", "SEATED_FULL", "FULL_BODY"],
        "focal_length": "24mm",
        "angle": "低机位贴地微仰 12°",
        "aperture": "f/4.0",
        "device": "iPhone 24mm 低机位贴地直拍",
        "dof": "鞋面透气网布、中底发泡厚度、鞋带孔眼与路面颗粒质感全焦清晰",
        "composition_rule": "低机位贴近地面，前后脚错位展现鞋头流线、侧身Logo与鞋底着地弧度，严禁截断鞋跟",
        "color_rule": "自然路面反光衬托鞋身立体层次，严防深色鞋与地面融黑",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-MACRO-CRAFT",
        "asset_uid": "camera:CAM-RULE-MACRO-CRAFT",
        "title": "硬核材质工艺微距 · 50mm 斜侧近拍",
        "body_zones": ["headwear", "handwear", "upper_body", "lower_body", "footwear"],
        "shot_scales": ["MACRO_DETAIL"],
        "focal_length": "50mm",
        "angle": "45° 斜侧微距近拍",
        "aperture": "f/4.5",
        "device": "50mm 微距实拍细节视角",
        "dof": "聚焦织物编织纹、防水压胶缝线、拉链齿牙、刺绣走边或大底防滑花纹，局部锐利度极高",
        "composition_rule": "无头局部特写紧框主体工艺细节，背景呈自然干净的光学渐隐",
        "color_rule": "准确还原纤维光泽、金属扣件反光与橡胶哑光质感",
        "prompt_only": True,
    },
    {
        "id": "CAM-RULE-OBJECT-STILL",
        "asset_uid": "camera:CAM-RULE-OBJECT-STILL",
        "title": "户外器物陈列实测 · 35mm 生活静物",
        "body_zones": ["object"],
        "shot_scales": ["FULL_BODY", "THREE_QUARTER", "MACRO_DETAIL", "DETAIL_POV"],
        "focal_length": "35mm",
        "angle": "俯拍 25° 或平视斜侧 35°",
        "aperture": "f/3.5",
        "device": "35mm 生活静物实拍镜头",
        "dof": "器物主体轮廓、按键/透镜/支架接口与桌面木纹或岩石肌理自然清晰过渡",
        "composition_rule": "零人物干扰，器物自然置于真实户外桌面、山岩或草地空镜中，比例尺真实可信",
        "color_rule": "忠实还原户外灯具光学光束与金属/塑料外壳固有色",
        "prompt_only": True,
    },
]


# --- extracted helper ---
LIGHTING_RULES_V31: list[dict[str, Any]] = [
    {
        "id": "LIGHT-OVERCAST-DAY",
        "asset_uid": "lighting:LIGHT-OVERCAST-DAY",
        "title": "日间阴天柔和漫射光 (5800K)",
        "lighting_tag": "overcast_day",
        "color_temp": "5800K",
        "light_direction": "穹顶均匀漫射天光，无生硬刺眼投影",
        "exposure_rule": "均匀包裹商品与人像面部，高光不溢出、深色暗部保留清晰缝线纹理",
        "color_rule": "关闭重滤镜，中性白平衡精准还原商品固有色",
        "prompt_only": True,
    },
    {
        "id": "LIGHT-MORNING-CRISP",
        "asset_uid": "lighting:LIGHT-MORNING-CRISP",
        "title": "上午清透顺侧日光 (5200K)",
        "lighting_tag": "morning_crisp",
        "color_temp": "5200K",
        "light_direction": "上午十点 45° 清透顺侧阳光",
        "exposure_rule": "织物褶皱立体分明、面料反光自然利落，地面呈现真实柔和建筑或树影投影",
        "color_rule": "清透真实日间白平衡，严防发黄或过青偏色",
        "prompt_only": True,
    },
    {
        "id": "LIGHT-GOLDEN-SIDE",
        "asset_uid": "lighting:LIGHT-GOLDEN-SIDE",
        "title": "下午四点侧逆暖阳 (4500K)",
        "lighting_tag": "golden_side",
        "color_temp": "4500K",
        "light_direction": "下午四点低角度侧逆暖金日光",
        "exposure_rule": "发丝与肩线带自然暖金轮廓光，正面阴影靠环境漫射光充分补亮不发黑",
        "color_rule": "服饰自身固有色保持准色不染黄，仅地面与轮廓光呈现暖意",
        "prompt_only": True,
    },
    {
        "id": "LIGHT-FOREST-SHADE",
        "asset_uid": "lighting:LIGHT-FOREST-SHADE",
        "title": "林荫漫射树影天光 (5500K)",
        "lighting_tag": "forest_shade",
        "color_temp": "5500K",
        "light_direction": "林间树冠过滤后的柔和斑驳天光",
        "exposure_rule": "岩石苔藓与户外服饰层次通透，避免人物脸部出现杂乱绿色斑块",
        "color_rule": "校准东亚皮肤通透自然肤色，剔除环境绿植偏色污染",
        "prompt_only": True,
    },
    {
        "id": "LIGHT-INDOOR-WINDOW",
        "asset_uid": "lighting:LIGHT-INDOOR-WINDOW",
        "title": "室内落地窗柔和自然光 (5400K)",
        "lighting_tag": "indoor_window",
        "color_temp": "5400K",
        "light_direction": "大落地窗白纱侧柔和自然天光",
        "exposure_rule": "木地板纹理与白墙明暗过渡柔和通透，室内阴影不发闷",
        "color_rule": "严格保持中性自然日光白平衡，严禁白炽灯发黄发暖",
        "prompt_only": True,
    },
    {
        "id": "LIGHT-NIGHT-TRAIL",
        "asset_uid": "lighting:LIGHT-NIGHT-TRAIL",
        "title": "傍晚蓝调与夜间微光 (4000K-6500K)",
        "lighting_tag": "night_trail",
        "color_temp": "冷蓝夜空环境辅以局部真实光源",
        "light_direction": "深蓝暮色天光 + 户外照明真实光学光束",
        "exposure_rule": "保留夜径深蓝氛围与碎石颗粒质感，不强行拉亮成白天",
        "color_rule": "控住暗部彩噪，光源光斑与地面反射真实自然",
        "prompt_only": True,
    },
]


# --- extracted helper ---
def call_5090_edit(
    h3_url: str,
    prompt: str,
    ref_paths: list[Path],
    width: int = 1536,
    height: int = 2048,
    seed: int = 42,
    timeout: int = 600,
    min_generation_area: int = 1024,
    max_retries: int = 4,
    extra_fields: dict[str, str] | None = None,
) -> bytes:
    """调用远端 GPU fast_vision_server 或兼容本地桥 /edit（multipart/form-data）。"""
    url = f"{h3_url.rstrip('/')}/edit"
    fields = {
        "prompt": prompt,
        "width": str(width),
        "height": str(height),
        "seed": str(seed),
        "lora": "none",
        "lora_scale": "0.6",
        "min_generation_area": str(min_generation_area),
    }
    if extra_fields:
        for k, v in extra_fields.items():
            if v is not None and str(v).strip():
                fields[str(k)] = str(v).strip()
    files = [("images", rp) for rp in ref_paths]
    return post_multipart_bridge(url, fields, files, timeout=timeout, max_retries=max_retries, max_upload_side=1536)


class DualEditPool:
    """5090/PRO6000 自建多实例（最少在途负载均衡）与 Comfly 网关桥协同调度池，带槽位限流、406 快败与容灾。"""

    def __init__(
        self,
        h3_url: str = "",
        co_url: str = "",
        h3_max_inflight: int = 7,
        co_max_inflight: int = 50,
        co_is_fast_vision: bool = False,
    ) -> None:
        raw_h3_list = [u.strip().rstrip("/") for u in str(h3_url or "").split(",") if u.strip()]
        raw_co = (co_url or "").strip().rstrip("/")
        if co_is_fast_vision and raw_co and raw_co not in raw_h3_list:
            raw_h3_list.append(raw_co)
            raw_co = ""
        self.h3_urls: list[str] = raw_h3_list
        self.h3_url = raw_h3_list[0] if raw_h3_list else ""
        self.co_url = raw_co
        self._h3_lock = threading.Lock()
        self._h3_endpoints: list[dict[str, Any]] = [
            {
                "url": u,
                "sem": threading.BoundedSemaphore(max(1, int(h3_max_inflight))),
                "inflight": 0,
            }
            for u in raw_h3_list
        ]
        self._h3_rr_cursor = 0
        self._co_sem = threading.BoundedSemaphore(max(1, int(co_max_inflight)))

    @staticmethod
    def _is_unrecoverable(exc: Exception) -> bool:
        msg = str(exc)
        return ("UNRECOVERABLE_ASSET" in msg) or ("HTTP 406" in msg) or ("HTTP Error 406" in msg)

    def _pick_h3_endpoint(self) -> dict[str, Any]:
        assert self._h3_endpoints
        with self._h3_lock:
            n = len(self._h3_endpoints)
            start = self._h3_rr_cursor % n
            self._h3_rr_cursor = (self._h3_rr_cursor + 1) % n
            ordered = [self._h3_endpoints[(start + i) % n] for i in range(n)]
            chosen = min(ordered, key=lambda ep: ep["inflight"])
            chosen["inflight"] += 1
            return chosen

    def _release_h3_endpoint(self, ep: dict[str, Any]) -> None:
        with self._h3_lock:
            ep["inflight"] = max(0, int(ep["inflight"]) - 1)

    def _call_h3(
        self,
        prompt: str,
        ref_paths: list[Path],
        width: int,
        height: int,
        seed: int,
        min_generation_area: int,
        max_retries: int = 2,
        extra_fields: dict[str, str] | None = None,
        target_url: str = "",
    ) -> tuple[bytes, str]:
        raw = call_5090_edit(
            target_url or self.h3_url,
            prompt,
            ref_paths,
            width=width,
            height=height,
            seed=seed,
            timeout=600,
            min_generation_area=min_generation_area,
            max_retries=max_retries,
            extra_fields=extra_fields,
        )
        return raw, "minimax-h3-5090(4k)"

    def _call_co(
        self,
        prompt: str,
        ref_paths: list[Path],
        width: int,
        height: int,
        seed: int,
        min_generation_area: int,
        bridge_mode: str,
        resolution: str,
        max_retries: int = 2,
    ) -> tuple[bytes, str]:
        extra: dict[str, str] = {
            "resolution": resolution or "2K",
            "aspect_ratio": "3:4",
        }
        if bridge_mode:
            extra["mode"] = bridge_mode
        with self._co_sem:
            raw = call_5090_edit(
                self.co_url,
                prompt,
                ref_paths,
                width=width,
                height=height,
                seed=seed,
                timeout=480,
                min_generation_area=min_generation_area,
                max_retries=max_retries,
                extra_fields=extra,
            )
        return raw, "comfly-gpt-image-2"

    def edit(
        self,
        prompt: str,
        ref_paths: list[Path],
        *,
        width: int = 1536,
        height: int = 2048,
        seed: int = 42,
        min_generation_area: int = 1024,
        bridge_mode: str = "",
        resolution: str = "2K",
        prefer_h3: bool = False,
        co_prompt: str = "",
        co_ref_paths: list[Path] | None = None,
        co_bridge_mode: str = "",
        extra_fields: dict[str, str] | None = None,
    ) -> tuple[bytes, str]:
        c_prompt = co_prompt or prompt
        c_refs = ref_paths if co_ref_paths is None else co_ref_paths
        c_mode = co_bridge_mode or bridge_mode
        h3_extra = dict(extra_fields or {})
        if bridge_mode and "mode" not in h3_extra:
            h3_extra["mode"] = bridge_mode
        h3_extra_arg = h3_extra or None
        if self._h3_endpoints and self.co_url:
            if prefer_h3:
                ep = self._pick_h3_endpoint()
                try:
                    with ep["sem"]:
                        return self._call_h3(
                            prompt, ref_paths, width, height, seed, min_generation_area,
                            max_retries=2, extra_fields=h3_extra_arg, target_url=ep["url"],
                        )
                except Exception as exc:
                    if self._is_unrecoverable(exc):
                        raise
                    return self._call_co(
                        c_prompt, c_refs, width, height, seed, min_generation_area, c_mode, resolution, max_retries=3
                    )
                finally:
                    self._release_h3_endpoint(ep)
            ep = self._pick_h3_endpoint()
            acquired = ep["sem"].acquire(blocking=False)
            if acquired:
                try:
                    return self._call_h3(
                        prompt, ref_paths, width, height, seed, min_generation_area,
                        max_retries=2, extra_fields=h3_extra_arg, target_url=ep["url"],
                    )
                except Exception as exc:
                    if self._is_unrecoverable(exc):
                        raise
                finally:
                    ep["sem"].release()
                    self._release_h3_endpoint(ep)
                return self._call_co(
                    c_prompt, c_refs, width, height, seed, min_generation_area, c_mode, resolution, max_retries=3
                )
            else:
                self._release_h3_endpoint(ep)
            try:
                return self._call_co(
                    c_prompt, c_refs, width, height, seed, min_generation_area, c_mode, resolution, max_retries=2
                )
            except Exception as exc:
                if self._is_unrecoverable(exc):
                    raise
                ep2 = self._pick_h3_endpoint()
                try:
                    with ep2["sem"]:
                        return self._call_h3(
                            prompt, ref_paths, width, height, seed, min_generation_area,
                            max_retries=2, extra_fields=h3_extra_arg, target_url=ep2["url"],
                        )
                finally:
                    self._release_h3_endpoint(ep2)
        if self._h3_endpoints:
            ep = self._pick_h3_endpoint()
            try:
                with ep["sem"]:
                    return self._call_h3(
                        prompt, ref_paths, width, height, seed, min_generation_area,
                        max_retries=(2 if len(self._h3_endpoints) > 1 else 3),
                        extra_fields=h3_extra_arg, target_url=ep["url"],
                    )
            except Exception as exc:
                if self._is_unrecoverable(exc) or len(self._h3_endpoints) <= 1:
                    raise
                ep_alt = next((x for x in self._h3_endpoints if x is not ep), ep)
                with self._h3_lock:
                    ep_alt["inflight"] += 1
                try:
                    with ep_alt["sem"]:
                        return self._call_h3(
                            prompt, ref_paths, width, height, seed, min_generation_area,
                            max_retries=2, extra_fields=h3_extra_arg, target_url=ep_alt["url"],
                        )
                finally:
                    self._release_h3_endpoint(ep_alt)
            finally:
                self._release_h3_endpoint(ep)
        if self.co_url:
            return self._call_co(
                c_prompt, c_refs, width, height, seed, min_generation_area, c_mode, resolution, max_retries=3
            )
        raise RuntimeError("未配置可用的图像编辑服务 (h3_url / co_edit_url 均为空)")


# --- extracted helper ---
def _normalize_3_4_canvas(raw_bytes: bytes, target_size: tuple[int, int] = (1536, 2048)) -> bytes:
    with Image.open(io.BytesIO(raw_bytes)) as im:
        im = im.convert("RGB")
        if im.size != target_size:
            im = im.resize(target_size, Image.Resampling.LANCZOS)
        buf = io.BytesIO()
        im.save(buf, format="PNG")
        return buf.getvalue()


def _normalize_3_4_env_jpeg(
    raw_bytes: bytes,
    target_size: tuple[int, int] = (1536, 2048),
    quality: int = 90,
    subsampling: int = 2,
    max_passthrough_bytes: int = 480_000,
) -> bytes:
    """将空镜归一为 3:4 无 EXIF 的紧凑高清 JPEG（默认 q=90 4:2:0）；若原字节已紧凑且合规才零重编码直通。"""
    with Image.open(io.BytesIO(raw_bytes)) as im:
        has_meta = any(im.info.get(k) for k in ("exif", "icc_profile", "comment"))
        if (
            im.format == "JPEG"
            and im.size == target_size
            and im.mode == "RGB"
            and not has_meta
            and (max_passthrough_bytes <= 0 or len(raw_bytes) <= max_passthrough_bytes)
        ):
            return raw_bytes
        rgb = im.convert("RGB")
        if rgb.size != target_size:
            rgb = rgb.resize(target_size, Image.Resampling.LANCZOS)
        buf = io.BytesIO()
        rgb.save(buf, format="JPEG", quality=int(quality), subsampling=int(subsampling), optimize=True)
        return buf.getvalue()


def _encode_wireframe_jpeg(im_or_l_arr: Any, quality: int = 95) -> bytes:
    """将灰度数组或 PIL 图像编码为无 EXIF、4:4:4 全色度、零蚊式噪点的纯净线稿 JPEG。"""
    if isinstance(im_or_l_arr, Image.Image):
        rgb = im_or_l_arr.convert("RGB")
    else:
        im_l = Image.fromarray(im_or_l_arr, mode="L")
        rgb = im_l.convert("RGB")
    buf = io.BytesIO()
    rgb.save(buf, format="JPEG", quality=int(quality), subsampling=0, optimize=True)
    return buf.getvalue()


# --- extracted helper ---
def _extract_top_hex_palette(img_path: Path, view_idx: int = 1) -> list[dict[str, Any]]:
    """从清洗后的空镜图像提取上/下区域主色调 HEX 供 env_index.json 配色索引使用（不写入图片像素）。"""
    def _avg_hex(im_crop: Image.Image) -> str:
        small = im_crop.resize((32, 32), Image.Resampling.BILINEAR)
        arr_px = np.asarray(small, dtype=np.uint32)
        r = int(arr_px[:, :, 0].mean())
        g = int(arr_px[:, :, 1].mean())
        b = int(arr_px[:, :, 2].mean())
        return f"#{r:02X}{g:02X}{b:02X}"

    with Image.open(img_path) as im:
        rgb = im.convert("RGB")
        w, h = rgb.size
        upper = _avg_hex(rgb.crop((0, 0, w, max(1, int(h * 0.4)))))
        lower = _avg_hex(rgb.crop((0, int(h * 0.6), w, h)))
    return [{"view": view_idx, "bg_upper": upper, "bg_lower": lower}]


def extract_env_features_single_pass(img_path: Path, view_idx: int = 1) -> tuple[list[dict[str, Any]], str, float]:
    """单次磁盘打开提取空镜上下主色 HEX、64 位感知指纹 dhash 与植被绿意占比。"""
    def _avg_hex(im_crop: Image.Image) -> str:
        small = im_crop.resize((32, 32), Image.Resampling.BILINEAR)
        arr_px = np.asarray(small, dtype=np.uint32)
        r = int(arr_px[:, :, 0].mean())
        g = int(arr_px[:, :, 1].mean())
        b = int(arr_px[:, :, 2].mean())
        return f"#{r:02X}{g:02X}{b:02X}"

    if not img_path or not img_path.is_file():
        return [{"view": view_idx, "bg_upper": "#CFCFC9", "bg_lower": "#8E8A84"}], "", 0.0
    with Image.open(img_path) as im:
        rgb = im.convert("RGB")
        w, h = rgb.size
        upper = _avg_hex(rgb.crop((0, 0, w, max(1, int(h * 0.4)))))
        lower = _avg_hex(rgb.crop((0, int(h * 0.6), w, h)))
        palettes = [{"view": view_idx, "bg_upper": upper, "bg_lower": lower}]

        gray_small = rgb.convert("L").resize((9, 8), Image.Resampling.BILINEAR)
        g_arr = np.asarray(gray_small, dtype=np.int16)
        diff = g_arr[:, 1:] > g_arr[:, :-1]
        bits = 0
        for b in diff.flatten():
            bits = (bits << 1) | int(bool(b))
        dhash_hex = f"{bits:016x}"

        rgb_small = rgb.resize((64, 64), Image.Resampling.BILINEAR)
        arr = np.asarray(rgb_small, dtype=np.float32)
        r_c, g_c, b_c = arr[:, :, 0], arr[:, :, 1], arr[:, :, 2]
        green_mask = (g_c > r_c * 1.15) & (g_c > b_c * 1.20) & (g_c > 55.0)
        green_ratio = round(float(green_mask.mean()), 4)
    return palettes, dhash_hex, green_ratio


# --- extracted helper ---
IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp"}


# --- extracted helper ---
SYSTEM_DIVERSITY_KWS = (
    "爸爸", "妈妈", "青少年", "大童", "少年",
    "室内", "夜", "山", "林", "公园", "街头", "跑道", "露营", "头灯", "手电",
)


# --- extracted helper ---
def natural_sort_key(text: Any) -> list[Any]:
    """自然数字排序键：保证 1, 2, ..., 9, 10 严格按数值升序，避免 10 排在 2 前面。"""
    parts = re.split(r"(\d+)", str(text or ""))
    out: list[Any] = []
    for part in parts:
        if not part:
            continue
        if part.isdigit():
            out.append((0, int(part), ""))
        else:
            out.append((1, 0, part.lower()))
    return out


# --- extracted helper ---
def tier_sort_rank(tier: str) -> tuple[int, list[Any]]:
    """档位排序优先级：优质 (0) -> 普通 (1) -> default/merged (2) -> 其余按自然序。"""
    t = str(tier or "").strip()
    if t == "优质":
        return (0, [])
    if t == "普通":
        return (1, [])
    if t in ("", "default", "merged"):
        return (2, [])
    return (3, natural_sort_key(t))


# --- extracted helper ---
def _rename_post_images_sequentially(post_dir: Path, prefix: str) -> list[tuple[str, str]]:
    """将帖子目录内所有非隐藏图片按自然数字序重命名为 <prefix>_01.<ext>..，返回 [(old_path, new_path), ...]。"""
    img_files = [
        fp
        for fp in sorted(post_dir.iterdir(), key=lambda p: natural_sort_key(p.name))
        if fp.is_file() and not fp.name.startswith(".") and fp.suffix.lower() in IMAGE_EXTS
    ]
    if not img_files:
        return []
    target_names = [f"{prefix}_{idx:02d}{fp.suffix.lower()}" for idx, fp in enumerate(img_files, 1)]
    if all(fp.name == tgt for fp, tgt in zip(img_files, target_names)):
        return [(str(fp.resolve()), str(fp.resolve())) for fp in img_files]

    staged: list[tuple[str, Path, Path]] = []
    for idx, fp in enumerate(img_files, 1):
        old_abs = str(fp.resolve())
        tmp_p = post_dir / f"__tmp_seq_{idx:04d}_{uuid.uuid4().hex[:6]}{fp.suffix.lower()}"
        fp.rename(tmp_p)
        staged.append((old_abs, tmp_p, post_dir / target_names[idx - 1]))

    mappings: list[tuple[str, str]] = []
    for old_abs, tmp_p, final_p in staged:
        tmp_p.rename(final_p)
        mappings.append((old_abs, str(final_p.resolve())))
    return mappings


# --- extracted helper ---
def _next_category_post_seq(cat_dir: Path, cat_fs: str) -> int:
    """获取单一类目目录下已存在 <cat_fs>_NNNN 目录的最大序号 + 1。"""
    max_seq = 0
    pat = re.compile(rf"^{re.escape(cat_fs)}_(\d+)$")
    if cat_dir.is_dir():
        for p in cat_dir.iterdir():
            if not p.is_dir() or p.name.startswith("."):
                continue
            m = pat.match(p.name)
            if m:
                max_seq = max(max_seq, int(m.group(1)))
    return max_seq + 1


# --- extracted helper ---
def merge_pool_tiers_by_category(
    pool_root: Path,
    tiers: tuple[str, ...] = ("优质", "普通"),
    force_large_pool: bool = False,
) -> dict[str, Any]:
    """
    将分档目录（如 优质/<cat_fs>/<post> 与 普通/<cat_fs>/<post>）按「类目 -> 优质优先于普通 -> 帖号自然数序」
    物理合并到单一类目目录：<pool_root>/<cat_fs>/<cat_fs>_<0001..NNNN>/，
    套内图片按自然数序重命名为 <cat_fs>_<NNNN>_<01..MM><ext>，并生成 merge_ledger.jsonl。
    """
    pool_root = pool_root.expanduser().resolve()
    if not pool_root.is_dir():
        raise FileNotFoundError(f"待合并素材目录不存在: {pool_root}")

    protected_raw = Path("/Volumes/H/运动户外").resolve()
    if pool_root == protected_raw or pool_root.name == "运动户外":
        raise PermissionError(f"安全门禁：禁止对原始采集母库执行原地合并重排: {pool_root}")

    # 收集待合并档位中的全部帖子，以及统计是否超出小规模待清洗池阈值
    tier_posts_by_cat: dict[str, list[tuple[str, Path]]] = {}
    detected_tier_dirs: list[Path] = []
    for tier in tiers:
        td = pool_root / tier
        if not td.is_dir():
            continue
        detected_tier_dirs.append(td)
        for cat_dir in sorted((d for d in td.iterdir() if d.is_dir() and not d.name.startswith(".")), key=lambda p: natural_sort_key(p.name)):
            cat_fs = cat_dir.name
            for pd in sorted((p for p in cat_dir.iterdir() if p.is_dir() and not p.name.startswith(".")), key=lambda p: natural_sort_key(p.name)):
                has_imgs = any(f.is_file() and not f.name.startswith(".") and f.suffix.lower() in IMAGE_EXTS for f in pd.iterdir())
                if not has_imgs:
                    continue
                tier_posts_by_cat.setdefault(cat_fs, []).append((tier, pd))

    total_tier_posts = sum(len(v) for v in tier_posts_by_cat.values())
    if total_tier_posts > 1000 and not force_large_pool:
        raise RuntimeError(
            f"安全门禁：检测到 {total_tier_posts} 套待合并帖子（>1000 套，疑似全量原始母库）。如确需合并请传 force_large_pool=True"
        )

    ledger_path = pool_root / "merge_ledger.jsonl"
    file_mappings: list[tuple[str, str]] = []
    ledger_records: list[dict[str, Any]] = []
    per_category: dict[str, dict[str, Any]] = {}
    merged_posts_count = 0
    merged_images_count = 0

    for cat_fs in sorted(tier_posts_by_cat.keys(), key=natural_sort_key):
        items = tier_posts_by_cat[cat_fs]
        items.sort(key=lambda pair: (tier_sort_rank(pair[0]), natural_sort_key(pair[1].name)))
        dest_cat_dir = pool_root / cat_fs
        dest_cat_dir.mkdir(parents=True, exist_ok=True)
        next_seq = _next_category_post_seq(dest_cat_dir, cat_fs)
        cat_posts = 0
        cat_imgs = 0
        tier_counts: Counter[str] = Counter()

        for tier, src_post_dir in items:
            old_dir_abs = src_post_dir.resolve()
            old_files = [
                fp.resolve()
                for fp in sorted(src_post_dir.iterdir(), key=lambda p: natural_sort_key(p.name))
                if fp.is_file() and not fp.name.startswith(".") and fp.suffix.lower() in IMAGE_EXTS
            ]
            if not old_files:
                continue
            merged_post_name = f"{cat_fs}_{next_seq:04d}"
            next_seq += 1
            dst_post_dir = (dest_cat_dir / merged_post_name).resolve()
            while dst_post_dir.exists():
                merged_post_name = f"{cat_fs}_{next_seq:04d}"
                next_seq += 1
                dst_post_dir = (dest_cat_dir / merged_post_name).resolve()

            # 先记录每个原文件在搬移到新目录后、重命名前的临时路径对应关系
            old_name_to_orig_abs = {fp.name: str(fp) for fp in old_files}
            shutil.move(str(src_post_dir), str(dst_post_dir))
            # 将目录内所有图片按自然序重命名为 <cat_fs>_<NNNN>_<01..MM><ext>
            moved_imgs = [
                fp
                for fp in sorted(dst_post_dir.iterdir(), key=lambda p: natural_sort_key(p.name))
                if fp.is_file() and not fp.name.startswith(".") and fp.suffix.lower() in IMAGE_EXTS
            ]
            staged: list[tuple[str, Path, Path]] = []
            for v_idx, fp in enumerate(moved_imgs, 1):
                orig_abs = old_name_to_orig_abs.get(fp.name, str(old_dir_abs / fp.name))
                final_name = f"{merged_post_name}_{v_idx:02d}{fp.suffix.lower()}"
                tmp_p = dst_post_dir / f"__tmp_merge_{v_idx:04d}_{uuid.uuid4().hex[:6]}{fp.suffix.lower()}"
                fp.rename(tmp_p)
                staged.append((orig_abs, tmp_p, dst_post_dir / final_name))
            for orig_abs, tmp_p, final_p in staged:
                tmp_p.rename(final_p)
                file_mappings.append((orig_abs, str(final_p.resolve())))

            img_cnt = len(staged)
            merged_posts_count += 1
            merged_images_count += img_cnt
            cat_posts += 1
            cat_imgs += img_cnt
            tier_counts[tier] += 1

            seq_num = int(merged_post_name.rsplit("_", 1)[-1])
            rec = {
                "seq": seq_num,
                "tier": tier,
                "cat_l3": cat_fs.replace("_", "/"),
                "cat_fs": cat_fs,
                "orig_post_name": src_post_dir.name,
                "merged_post_name": merged_post_name,
                "orig_rel_path": f"{tier}/{cat_fs}/{src_post_dir.name}",
                "merged_rel_path": f"{cat_fs}/{merged_post_name}",
                "image_count": img_cnt,
                "merged_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            }
            ledger_records.append(rec)

        per_category[cat_fs] = {
            "posts": cat_posts,
            "images": cat_imgs,
            "tiers": dict(tier_counts),
        }

    # 如果某个已有单一类目目录下存在未规范编号的图片文件，也保持幂等检查
    for cat_dir in sorted((d for d in pool_root.iterdir() if d.is_dir() and not d.name.startswith(".") and d.name not in tiers), key=lambda p: natural_sort_key(p.name)):
        if cat_dir.name not in per_category:
            p_dirs = [p for p in cat_dir.iterdir() if p.is_dir() and not p.name.startswith(".")]
            i_cnt = sum(
                len([f for f in p.iterdir() if f.is_file() and not f.name.startswith(".") and f.suffix.lower() in IMAGE_EXTS])
                for p in p_dirs
            )
            if p_dirs:
                per_category[cat_dir.name] = {"posts": len(p_dirs), "images": i_cnt, "tiers": {"already_merged": len(p_dirs)}}

    if ledger_records:
        with ledger_path.open("a", encoding="utf-8") as f:
            for rec in ledger_records:
                f.write(json.dumps(rec, ensure_ascii=False) + "\n")

    # 清理已搬空的 <tier>/<cat_fs> 与 <tier> 目录（仅清理空目录或仅含 .DS_Store 的目录）
    removed_tier_dirs: list[str] = []
    for td in detected_tier_dirs:
        for sub in list(td.iterdir()):
            if sub.is_dir():
                remaining = [x for x in sub.iterdir() if not x.name.startswith(".")]
                if not remaining:
                    for ds in sub.iterdir():
                        if ds.name.startswith("."):
                            ds.unlink(missing_ok=True)
                    sub.rmdir()
        remaining_td = [x for x in td.iterdir() if not x.name.startswith(".")]
        if not remaining_td:
            for ds in td.iterdir():
                if ds.name.startswith("."):
                    ds.unlink(missing_ok=True)
            td.rmdir()
            removed_tier_dirs.append(td.name)

    return {
        "pool_root": str(pool_root),
        "ledger_path": str(ledger_path),
        "merged_posts_now": merged_posts_count,
        "merged_images_now": merged_images_count,
        "removed_empty_tier_dirs": removed_tier_dirs,
        "categories": per_category,
        "file_mappings": file_mappings,
    }


# --- extracted helper ---
def _inspect_post_dir_clean_images(post_dir: Path) -> list[Path]:
    """只读检查帖子目录下合规 3:4 竖图，拒绝拼图与过小图（按自然数字序）。"""
    clean: list[Path] = []
    if not post_dir.is_dir():
        return clean
    for fp in sorted(post_dir.iterdir(), key=lambda p: natural_sort_key(p.name)):
        if not fp.is_file() or fp.suffix.lower() not in IMAGE_EXTS or fp.name.startswith("."):
            continue
        try:
            with Image.open(fp) as im:
                w, h = im.size
        except Exception:
            continue
        if h > w and min(w, h) >= 600 and 0.60 <= (w / max(h, 1)) <= 0.86:
            clean.append(fp)
    return clean


# --- extracted helper ---
def _allocate_water_filling_quotas(avail_counts: dict[str, int], target_total: int) -> dict[str, int]:
    """均衡注水法分配各可用类目配额，使类目间数量差 <= 1 且总和严格等于 min(target_total, sum(avail))。"""
    quotas = {c: 0 for c in avail_counts}
    remaining_target = min(max(0, target_total), sum(max(0, v) for v in avail_counts.values()))
    active = sorted(c for c, v in avail_counts.items() if v > 0)
    while remaining_target > 0 and active:
        progressed = False
        next_active: list[str] = []
        for cat in active:
            if remaining_target <= 0:
                if quotas[cat] < avail_counts[cat]:
                    next_active.append(cat)
                continue
            if quotas[cat] < avail_counts[cat]:
                quotas[cat] += 1
                remaining_target -= 1
                progressed = True
            if quotas[cat] < avail_counts[cat]:
                next_active.append(cat)
        if not progressed:
            break
        active = next_active
    return quotas


# --- extracted helper ---
def move_posts_by_system_categories(
    raw_root: Path,
    dest_root: Path,
    db_path: Path,
    per_tier_quota: int = 200,
    tiers: tuple[str, ...] = ("优质", "普通"),
    min_clean_images: int = 3,
) -> dict[str, Any]:
    """
    严格对齐系统 jd_sku_pool 的在产三级类目，从 raw_root 均衡物理移动每个 tier 各 per_tier_quota 套多图实拍帖至 dest_root。
    合并落盘至单一类目目录：<dest_root>/<cat_fs>/<cat_fs>_<0001..NNNN>/（优质优先于普通，自然数序命名），
    不跨类目混入，保持幂等与 move_ledger.jsonl 可逆台账。
    """
    raw_root = raw_root.expanduser().resolve()
    dest_root = dest_root.expanduser().resolve()
    db_path = Path(db_path).expanduser().resolve()
    if not raw_root.is_dir():
        raise FileNotFoundError(f"原始图库目录不存在: {raw_root}")
    if not db_path.is_file():
        raise FileNotFoundError(f"系统数据库不存在: {db_path}")

    conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    try:
        system_cats = [
            str(r[0]).strip()
            for r in conn.execute(
                "SELECT DISTINCT cat_l3 FROM jd_sku_pool WHERE TRIM(COALESCE(cat_l3, '')) != '' ORDER BY cat_l3"
            ).fetchall()
        ]
    finally:
        conn.close()
    if not system_cats:
        raise RuntimeError(f"未在 {db_path} 的 jd_sku_pool 中查询到任何三级类目")

    dest_root.mkdir(parents=True, exist_ok=True)
    ledger_path = dest_root / "move_ledger.jsonl"
    merge_ledger_path = dest_root / "merge_ledger.jsonl"

    existing_keys: set[str] = set()
    existing_counts: dict[tuple[str, str], int] = Counter()
    for lp in (ledger_path, merge_ledger_path):
        if not lp.is_file():
            continue
        for line in lp.read_text(encoding="utf-8").splitlines():
            if not line.strip():
                continue
            try:
                rec = json.loads(line)
            except Exception:
                continue
            t = str(rec.get("tier") or "")
            cf = str(rec.get("cat_fs") or "")
            pn = str(rec.get("orig_post_name") or rec.get("post_name") or "")
            merged_pn = str(rec.get("merged_post_name") or "")
            exists_ok = bool(
                (t and cf and pn and (dest_root / t / cf / pn).is_dir())
                or (cf and merged_pn and (dest_root / cf / merged_pn).is_dir())
            )
            if t and cf and pn and exists_ok:
                k = f"{t}/{cf}/{pn}"
                if k not in existing_keys:
                    existing_keys.add(k)
                    existing_counts[(t, cf)] += 1

    # 同时扫描 dest_root 已有分档目录防止脱离 ledger 重复计数
    for t in tiers:
        t_dir = dest_root / t
        if not t_dir.is_dir():
            continue
        for c_dir in t_dir.iterdir():
            if not c_dir.is_dir() or c_dir.name.startswith("."):
                continue
            for p_dir in c_dir.iterdir():
                if not p_dir.is_dir() or p_dir.name.startswith("."):
                    continue
                k = f"{t}/{c_dir.name}/{p_dir.name}"
                if k not in existing_keys:
                    existing_keys.add(k)
                    existing_counts[(t, c_dir.name)] += 1

    tier_summary: dict[str, Any] = {}
    total_moved_now = 0
    ordered_tiers = tuple(sorted(tiers, key=tier_sort_rank))

    for tier in ordered_tiers:
        candidates_by_cat: dict[str, list[tuple[tuple[int, int, int, int, list[Any]], Path, list[Path]]]] = {}
        avail_for_quota: dict[str, int] = {}
        cat_l3_map: dict[str, str] = {}

        for cat_l3 in system_cats:
            cat_fs = cat_l3.replace("/", "_")
            cat_l3_map[cat_fs] = cat_l3
            already_n = existing_counts.get((tier, cat_fs), 0)
            cat_dir = raw_root / tier / cat_fs
            cands: list[tuple[tuple[int, int, int, int, list[Any]], Path, list[Path]]] = []
            if cat_dir.is_dir():
                for pd in sorted(cat_dir.iterdir(), key=lambda p: natural_sort_key(p.name)):
                    if not pd.is_dir() or pd.name.startswith("."):
                        continue
                    if f"{tier}/{cat_fs}/{pd.name}" in existing_keys:
                        continue
                    imgs = _inspect_post_dir_clean_images(pd)
                    if len(imgs) < min_clean_images:
                        continue
                    kw_hits = sum(1 for k in SYSTEM_DIVERSITY_KWS if k in pd.name)
                    ideal_len = 1 if (4 <= len(imgs) <= 10) else 0
                    score_key = (kw_hits, ideal_len, len(imgs), int(bool(imgs)), natural_sort_key(pd.name))
                    cands.append((score_key, pd, imgs))
                cands.sort(key=lambda x: x[0], reverse=True)
            candidates_by_cat[cat_fs] = cands
            avail_for_quota[cat_fs] = already_n + len(cands)

        total_avail = sum(avail_for_quota.values())
        if total_avail < per_tier_quota:
            raise RuntimeError(
                f"[{tier}] 11 个系统类目合规帖子总数 ({total_avail}) 少于目标配额 ({per_tier_quota})"
            )

        target_quotas = _allocate_water_filling_quotas(avail_for_quota, per_tier_quota)
        moved_by_cat: dict[str, int] = {}
        moved_imgs_by_cat: dict[str, int] = {}

        for cat_l3 in system_cats:
            cat_fs = cat_l3.replace("/", "_")
            already_n = existing_counts.get((tier, cat_fs), 0)
            need_n = max(0, target_quotas[cat_fs] - already_n)
            picked = candidates_by_cat[cat_fs][:need_n]
            cat_img_cnt = 0

            # 统计历史分档目录与新单一合并目录下当前档位图片数
            unified_cat_dir = dest_root / cat_fs
            unified_cat_dir.mkdir(parents=True, exist_ok=True)
            next_seq = _next_category_post_seq(unified_cat_dir, cat_fs)

            existing_legacy_dir = dest_root / tier / cat_fs
            if existing_legacy_dir.is_dir():
                for ep in existing_legacy_dir.iterdir():
                    if ep.is_dir() and not ep.name.startswith("."):
                        cat_img_cnt += len(_inspect_post_dir_clean_images(ep))

            for lp in (ledger_path, merge_ledger_path):
                if not lp.is_file():
                    continue
                for line in lp.read_text(encoding="utf-8").splitlines():
                    if not line.strip():
                        continue
                    try:
                        rec = json.loads(line)
                    except Exception:
                        continue
                    if str(rec.get("tier") or "") == tier and str(rec.get("cat_fs") or "") == cat_fs:
                        mpn = str(rec.get("merged_post_name") or "")
                        if mpn and (unified_cat_dir / mpn).is_dir():
                            cat_img_cnt += len(_inspect_post_dir_clean_images(unified_cat_dir / mpn))

            for _, pd, imgs in picked:
                merged_post_name = f"{cat_fs}_{next_seq:04d}"
                next_seq += 1
                dst_dir = unified_cat_dir / merged_post_name
                while dst_dir.exists():
                    merged_post_name = f"{cat_fs}_{next_seq:04d}"
                    next_seq += 1
                    dst_dir = unified_cat_dir / merged_post_name
                shutil.move(str(pd), str(dst_dir))
                _rename_post_images_sequentially(dst_dir, merged_post_name)
                rec = {
                    "tier": tier,
                    "cat_l3": cat_l3,
                    "cat_fs": cat_fs,
                    "post_name": pd.name,
                    "orig_post_name": pd.name,
                    "merged_post_name": merged_post_name,
                    "source_path": str(pd),
                    "dest_path": str(dst_dir),
                    "clean_image_count": len(imgs),
                    "reason": f"system_cat_balanced_{per_tier_quota}_unified",
                    "moved_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                }
                with ledger_path.open("a", encoding="utf-8") as f:
                    f.write(json.dumps(rec, ensure_ascii=False) + "\n")
                existing_keys.add(f"{tier}/{cat_fs}/{pd.name}")
                existing_counts[(tier, cat_fs)] += 1
                total_moved_now += 1
                cat_img_cnt += len(imgs)

            moved_by_cat[cat_l3] = existing_counts.get((tier, cat_fs), 0)
            moved_imgs_by_cat[cat_l3] = cat_img_cnt

        tier_summary[tier] = {
            "total_posts": sum(moved_by_cat.values()),
            "total_clean_images": sum(moved_imgs_by_cat.values()),
            "per_category_posts": moved_by_cat,
            "per_category_clean_images": moved_imgs_by_cat,
        }

    # 生成可读汇总报告 move_summary.md
    md_lines = [
        "# 运动户外系统同品类素材物理移库报告",
        "",
        f"- **原始图库**：`{raw_root}`",
        f"- **目标文件夹**：`{dest_root}`",
        f"- **系统类目源**：`{db_path}`（`jd_sku_pool` 共 {len(system_cats)} 个三级类目）",
        f"- **准入标准**：每套至少 `{min_clean_images}` 张合规 3:4 竖图（`h > w`, `min>=600`, `0.60 <= w/h <= 0.86`）",
        f"- **本次新移入套数**：`{total_moved_now}` 套",
        f"- **累计已到位总套数**：`{sum(v['total_posts'] for v in tier_summary.values())}` 套（合计 `{sum(v['total_clean_images'] for v in tier_summary.values())}` 张合规 3:4 实拍图）",
        "",
        "## 各类目移库明细",
        "",
        "| 三级类目 (`cat_l3`) | 目录名 | 优质套数 | 优质图数 | 普通套数 | 普通图数 | 合计套数 |",
        "| :--- | :--- | ---: | ---: | ---: | ---: | ---: |",
    ]
    q_map = tier_summary.get("优质", {}).get("per_category_posts", {})
    q_img = tier_summary.get("优质", {}).get("per_category_clean_images", {})
    p_map = tier_summary.get("普通", {}).get("per_category_posts", {})
    p_img = tier_summary.get("普通", {}).get("per_category_clean_images", {})
    for cat_l3 in system_cats:
        cf = cat_l3.replace("/", "_")
        qc = q_map.get(cat_l3, 0)
        qi = q_img.get(cat_l3, 0)
        pc = p_map.get(cat_l3, 0)
        pi = p_img.get(cat_l3, 0)
        md_lines.append(f"| {cat_l3} | `{cf}` | {qc} | {qi} | {pc} | {pi} | {qc + pc} |")

    q_tot = tier_summary.get("优质", {}).get("total_posts", 0)
    q_itot = tier_summary.get("优质", {}).get("total_clean_images", 0)
    p_tot = tier_summary.get("普通", {}).get("total_posts", 0)
    p_itot = tier_summary.get("普通", {}).get("total_clean_images", 0)
    md_lines.append(f"| **合计** | — | **{q_tot}** | **{q_itot}** | **{p_tot}** | **{p_itot}** | **{q_tot + p_tot}** |")
    (dest_root / "move_summary.md").write_text("\n".join(md_lines) + "\n", encoding="utf-8")

    return {
        "dest_root": str(dest_root),
        "ledger_path": str(ledger_path),
        "summary_md": str(dest_root / "move_summary.md"),
        "system_categories": system_cats,
        "newly_moved_posts": total_moved_now,
        "tiers": tier_summary,
    }
