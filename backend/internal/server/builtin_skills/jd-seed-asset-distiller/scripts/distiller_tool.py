#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.10"
# dependencies = [
#   "pillow>=10.0.0",
#   "numpy>=1.24.0",
# ]
# ///
"""
京东种草实拍数据清洗、全量动态资产提炼与 LoRA 炼丹工厂 (distiller_tool.py · v5.2)

核心架构 (v5.1 / v5.2 动态驱动双轨):
  - 轨道 A（系统视觉资产包 `03_system_assets_pack/`，软链 `system_assets_pack -> 03_system_assets_pack`）：
    由 `distill-dynamic` 全量 1:1 驱动产出 `pose_singles/`（无人图自动转 `POSE-OBJ-*` 静物构图，附 4 维动作语义）、
    `env_sheets/`（含 `dhash` 与 `green_foliage_ratio`）、`color_harmony/`、`cards/`（`prompt_only: true` 纯文本素人骨相档案）与 `asset_pack_manifest.json`（v5.0+）；
    可通过 `export-system-zip` 打包为 `jd_visual_assets_bundle.zip` 并通过 `push-to-system` 入库贝壳平台。
  - 轨道 B（独立二期 LoRA 炼丹包 `lora_alchemy_pack/`）：
    物理隔离于系统视觉资产，包含 `datasets/lora_ootd_dataset/`、`datasets/lora_stilllife_dataset/`、
    `configs/minimax_h3_ootd_lora.yaml`、`configs/minimax_h3_stilllife_lora.yaml`、`train_manifest.json`、
    `run_train.sh`、`README_训练与系统回流挂载指南.md`；可通过 `export-lora-tar` 打包为 `lora_alchemy_pack.tar.gz`。

核心子命令:
  calibrate-and-clean   先分析优质池定标尺，再扫描普通池淘金与归因
  prepare-lora          导出零文字无损 MiniMax H3 / Flux 独立炼丹包（轨道 B）
  export-system-zip     整理并打包轨道 A 为标准 jd_visual_assets_bundle.zip
  push-to-system        直传 zip 或 localDir 推送轨道 A 到贝壳系统 visual-assets/import-bundle
  export-lora-tar       整理并打包轨道 B 为可上传 GPU 服务器的 lora_alchemy_pack.tar.gz
  move-system-cats      按系统 jd_sku_pool 在产三级类目从优质/普通均衡物理移出并直接合并至单一类目目录
  merge-tiers           将已分档的 优质/普通 待清洗素材原地合并至单一类目目录，并按内容哈希迁移 .distill_cache
  distill-dynamic       v5.2 全量实拍素材动态清洗引擎（#181818 BJD 线稿与同质空镜）
  validate-dynamic      v5.1 校验动态清洗产出的 03_system_assets_pack/（兼容纯文本人设、4 维语义与空镜 dhash）
  reorganize-env-groups 对已产出的 env_sheets 执行同质子簇拆组与 >= 4 张净度重整
  audit-pack            并发对 03_system_assets_pack 执行「像素纯度 + VLM 语义复检」双层体检（支持 --purge-bad 清理）
"""

from __future__ import annotations

import argparse
import base64
import colorsys
import concurrent.futures
from datetime import datetime, timezone
import hashlib
import io
import json
import math
import mimetypes
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import threading
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

_PIL_RESAMPLE_NS = getattr(Image, "Resampling", Image)
PIL_LANCZOS = getattr(_PIL_RESAMPLE_NS, "LANCZOS", 1)
PIL_BILINEAR = getattr(_PIL_RESAMPLE_NS, "BILINEAR", 2)

SKILL_ROOT = Path(__file__).resolve().parent.parent
SCRIPTS_DIR = Path(__file__).resolve().parent
VISION_BIN = Path(os.environ.get("TMPDIR") or "/tmp") / "beike_vision_probe_bin"
VISION_SRC = SCRIPTS_DIR / "vision_probe.swift"
IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp"}

SCHEMA_VERSION = "5.4.0"
SYSTEM_PACK_DIRNAME = "03_system_assets_pack"
LEGACY_SYSTEM_PACK_DIRNAME = "system_assets_pack"
LORA_PACK_DIRNAME = "lora_alchemy_pack"
LEGACY_LORA_DIRNAME = "minimax_h3_lora_datasets"
DEFAULT_SYSTEM_ZIP_NAME = "jd_visual_assets_bundle.zip"
DEFAULT_LORA_TAR_NAME = "lora_alchemy_pack.tar.gz"

if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import gateway_client as mvt  # noqa: E402
import v4_common  # noqa: E402
import dynamic_distiller  # noqa: E402
import corpus_prescreener  # noqa: E402

DEFAULT_LOCAL_MINIMAX_URL = "http://127.0.0.1:16006"
WEARABLE_ACCESSORY_KEYWORDS = (
    "手套", "帽", "袜", "护膝", "护腕", "头巾", "围脖", "袖套", "发带", "眼镜", "墨镜",
    "冲锋衣", "羽绒", "棉服", "卫衣", "夹克", "风衣", "长裤", "跑鞋", "跑步鞋", "板鞋", "休闲鞋", "鞋", "服", "裤",
)
OBJECT_CATEGORY_KEYWORDS = (
    "照明", "头灯", "露营灯", "手电", "营地灯", "水杯", "保温杯", "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌",
    "相机", "耳机", "音箱", "平板", "电脑", "键盘", "电源", "手表", "器材", "厨具", "锅",
)


def detect_category_product_mode(cate3: str, title: str = "") -> str:
    """判定三级类目或商品对应的核心形态（object 器物 vs wearable 穿戴）。"""
    joined = f"{cate3} {title}"
    for kw in OBJECT_CATEGORY_KEYWORDS:
        if kw in joined:
            return "object"
    for kw in WEARABLE_ACCESSORY_KEYWORDS:
        if kw in joined:
            return "wearable"
    return "wearable"


_NEGATED_BACK_PATTERNS = (
    "非背对",
    "不是背对",
    "并非背对",
    "非背影",
    "不是背影",
    "非背面",
    "并非背面",
    "勿背对",
    "严禁背对",
    "避免背对",
    "不可背对",
    "不背对",
)
_BACK_POSE_KEYWORDS = (
    "背对镜头",
    "背对画面",
    "背对相机",
    "背对视角",
    "背向镜头",
    "背向画面",
    "人物背对",
    "完全背对",
    "背影",
    "背面视角",
    "背面拍摄",
    "后背朝向",
    "后背面对",
    "背身",
    "背对",
)


def detect_has_back_pose(
    head_direction: str = "",
    action_prompt_cn: str = "",
    meta: dict[str, Any] | None = None,
) -> bool:
    """依据头部朝向与中文动作描述判定该姿态是否背对镜头。"""
    hd = str(head_direction or (meta or {}).get("head_direction") or "").strip()
    ap = str(action_prompt_cn or (meta or {}).get("action_prompt_cn") or "").strip()
    ca = str((meta or {}).get("camera_angle") or "").strip()
    combined = f"{hd} {ca} {ap}"
    for neg in _NEGATED_BACK_PATTERNS:
        combined = combined.replace(neg, "")
    for kw in _BACK_POSE_KEYWORDS:
        if kw in combined:
            return True
    if "背面" in hd or "背面" in ca:
        return True
    return False


def _utc_now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _is_ignored_pack_file(path: Path) -> bool:
    name = path.name
    if name in (".DS_Store", "Thumbs.db", "__pycache__"):
        return True
    if any(part == "__pycache__" for part in path.parts):
        return True
    if name.endswith((".pyc", ".pyo", ".tmp")):
        return True
    return False


def save_atomic_json(path: Path, obj: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(obj, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(path)


def save_atomic_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def compute_laplacian_sharpness(img: Image.Image) -> float:
    """计算全局与中心55%区域有效锐度，避免浅景深大片虚化背景误杀清晰主体。"""
    rgb = img.convert("L")
    w, h = rgb.size
    scale = 480.0 / max(w, h, 1)
    if scale < 1.0:
        rgb = rgb.resize((max(32, int(w * scale)), max(32, int(h * scale))), PIL_BILINEAR)

    def _lap(gray: Image.Image) -> float:
        arr = np.asarray(gray, dtype=np.float32)
        if arr.shape[0] < 4 or arr.shape[1] < 4:
            return 0.0
        lap = -4.0 * arr[1:-1, 1:-1] + arr[:-2, 1:-1] + arr[2:, 1:-1] + arr[1:-1, :-2] + arr[1:-1, 2:]
        return float(np.var(lap))

    full_sharp = _lap(rgb)
    rw, rh = rgb.size
    center = rgb.crop((int(rw * 0.22), int(rh * 0.22), int(rw * 0.78), int(rh * 0.78)))
    center_sharp = _lap(center)
    return max(full_sharp, center_sharp * 0.92)


def detect_grid_collage(img: Image.Image) -> bool:
    """检测中线附近是否存在连续高白分隔拼图边框条。"""
    gray = np.asarray(img.convert("L").resize((240, 320)), dtype=np.float32)
    h, w = gray.shape
    mid_row = gray[h // 2 - 2 : h // 2 + 3, :]
    mid_col = gray[:, w // 2 - 2 : w // 2 + 3]
    row_white = float(np.mean(mid_row > 246))
    col_white = float(np.mean(mid_col > 246))
    return row_white > 0.92 or col_white > 0.92


def _ensure_vision_binary() -> Path:
    """跨机便携保障：若 Apple Vision 探针缺失或受压缩包隔离属性限制，自动重编译/放行。"""
    if VISION_BIN.is_file():
        try:
            subprocess.run(["chmod", "+x", str(VISION_BIN)], check=False)
            if sys.platform == "darwin":
                subprocess.run(["xattr", "-d", "com.apple.quarantine", str(VISION_BIN)], stderr=subprocess.DEVNULL, check=False)
            probe = subprocess.run([str(VISION_BIN)], input="", capture_output=True)
            # 无参数退出码通常为 0/1/2；若非 OSError 则二进制可直接运行
            if probe.returncode in (0, 1, 2):
                return VISION_BIN
        except OSError:
            pass
    if sys.platform == "darwin" and VISION_SRC.is_file():
        print("[INFO] 正在本地首次编译 Apple Vision 探针 vision_probe.swift...", flush=True)
        subprocess.check_call(["swiftc", "-O", str(VISION_SRC), "-o", str(VISION_BIN)])
        subprocess.run(["chmod", "+x", str(VISION_BIN)], check=False)
        return VISION_BIN
    raise FileNotFoundError(f"未找到或无法运行 Apple Vision 探针: {VISION_BIN}（当前平台: {sys.platform}）")


def run_vision_batch(image_paths: list[Path], batch_size: int = 32, accurate: bool = False) -> dict[str, dict[str, Any]]:
    vision_bin = _ensure_vision_binary()
    out: dict[str, dict[str, Any]] = {}
    for i in range(0, len(image_paths), batch_size):
        chunk = [str(p) for p in image_paths[i : i + batch_size]]
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as tf:
            json.dump(chunk, tf, ensure_ascii=False)
            tf_path = tf.name
        try:
            cmd = [str(vision_bin)]
            if accurate:
                cmd.append("--accurate")
            cmd.append(tf_path)
            raw = subprocess.check_output(cmd, text=True)
            for item in json.loads(raw):
                out[item["path"]] = item
        finally:
            try:
                os.unlink(tf_path)
            except OSError:
                pass
    return out


def resolve_minimax_urls(explicit_url: str | None) -> list[str]:
    """探测可用的自建 MiniMax-H3-Image HTTP 实例列表（支持逗号分隔多卡 URL）。"""
    candidates: list[str] = []
    if explicit_url and explicit_url.strip():
        candidates.extend([u.strip().rstrip("/") for u in explicit_url.split(",") if u.strip()])
    else:
        candidates.append(DEFAULT_LOCAL_MINIMAX_URL)
        env_url = os.environ.get("MINIMAX_H3_BASE_URL", "").strip()
        if env_url:
            candidates.extend([u.strip().rstrip("/") for u in env_url.split(",") if u.strip()])
        for env_p in (Path.home() / ".gemini" / "config" / "ai-media.env", SKILL_ROOT / "config" / "ai-media.env"):
            kv = mvt.parse_env_file(env_p)
            if kv.get("MINIMAX_H3_BASE_URL", "").strip():
                candidates.extend([u.strip().rstrip("/") for u in kv["MINIMAX_H3_BASE_URL"].split(",") if u.strip()])

    seen: set[str] = set()
    alive: list[str] = []
    for base in candidates:
        if not base or base in seen:
            continue
        seen.add(base)
        try:
            with urllib.request.urlopen(f"{base}/health", timeout=4) as r:
                data = json.loads(r.read().decode("utf-8"))
                if data.get("status") == "ok":
                    alive.append(base)
        except Exception:
            continue
    return alive


def resolve_minimax_url(explicit_url: str | None) -> str | None:
    """兼容单 URL 返回入口。"""
    urls = resolve_minimax_urls(explicit_url)
    return urls[0] if urls else None


def post_multipart_bytes(
    url: str,
    fields: dict[str, str],
    files: list[tuple[str, Path]],
    timeout: int = 240,
    headers: dict[str, str] | None = None,
) -> bytes:
    boundary = uuid.uuid4().hex
    parts: list[bytes] = []
    for k, v in fields.items():
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode("utf-8"))
    for field_name, fp in files:
        data = fp.read_bytes()
        ext = fp.suffix.lower()
        if ext == ".png":
            ctype = "image/png"
        elif ext in (".jpg", ".jpeg"):
            ctype = "image/jpeg"
        elif ext == ".zip":
            ctype = "application/zip"
        else:
            ctype = mimetypes.guess_type(fp.name)[0] or "application/octet-stream"
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="{field_name}"; filename="{fp.name}"\r\nContent-Type: {ctype}\r\n\r\n'.encode("utf-8")
            + data
            + b"\r\n"
        )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    body = b"".join(parts)
    req_headers = {"Content-Type": f"multipart/form-data; boundary={boundary}"}
    if headers:
        req_headers.update(headers)
    req = urllib.request.Request(url, data=body, headers=req_headers)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.read()


def collect_post_dirs(
    raw_root: Path,
    tier: str,
    categories: list[str] | None,
    limit: int | None,
    per_category_limit: dict[str, int] | int | None = None,
) -> list[dict[str, Any]]:
    tier_dir = raw_root / tier
    if not tier_dir.exists():
        return []

    results: list[dict[str, Any]] = []
    if categories:
        cate_dirs = [tier_dir / c.replace("/", "_").strip() for c in categories]
    else:
        cate_dirs = sorted([d for d in tier_dir.iterdir() if d.is_dir()])

    iterators = []
    cat_counts: dict[str, int] = defaultdict(int)
    for cd in cate_dirs:
        if not cd.exists():
            continue
        post_iter = (p for p in sorted(cd.iterdir()) if p.is_dir() and (p / "_fetch_meta.json").is_file())
        iterators.append((cd.name, post_iter))

    while iterators:
        next_round = []
        for cname, it in iterators:
            has_dict_cap = isinstance(per_category_limit, dict)
            cap = per_category_limit.get(cname, 0) if has_dict_cap else (per_category_limit or 0)
            if (has_dict_cap and cap <= 0) or (cap > 0 and cat_counts[cname] >= cap):
                continue
            try:
                pdir = next(it)
            except StopIteration:
                continue
            imgs = sorted(
                [p for p in pdir.iterdir() if p.is_file() and p.suffix.lower() in IMAGE_EXTS and not p.name.startswith(".")]
            )
            if len(imgs) >= 1:
                try:
                    meta = json.loads((pdir / "_fetch_meta.json").read_text(encoding="utf-8"))
                except Exception:
                    meta = {}
                results.append({
                    "tier": tier,
                    "cate3": meta.get("cate3") or cname,
                    "cate_dir": cname,
                    "dir": str(pdir),
                    "meta": meta,
                    "images": imgs,
                })
                cat_counts[cname] += 1
                if limit is not None and limit > 0 and len(results) >= limit:
                    return results
            if (not has_dict_cap and cap <= 0) or cat_counts[cname] < cap:
                next_round.append((cname, it))
        iterators = next_round
    return results


def load_index_db_lookup(index_db: Path | None) -> dict[str, dict[str, str]]:
    if not index_db or not index_db.is_file():
        return {}
    lookup: dict[str, dict[str, str]] = {}
    conn = sqlite3.connect(str(index_db))
    try:
        cur = conn.cursor()
        for title, ren_s, ji_s, bucket in cur.execute(
            "SELECT title, ren_status, ji_status, bucket FROM records WHERE cate1='运动户外'"
        ):
            t = (title or "").strip()
            if t and t not in lookup:
                lookup[t] = {"ren_status": ren_s, "ji_status": ji_s, "bucket": bucket}
    except Exception:
        pass
    finally:
        conn.close()
    return lookup


def inspect_images_metrics(posts: list[dict[str, Any]], accurate_ocr: bool = False) -> None:
    all_imgs: list[Path] = []
    for p in posts:
        all_imgs.extend(p["images"])
    if not all_imgs:
        return

    vision_map = run_vision_batch(all_imgs, accurate=accurate_ocr)
    for post in posts:
        analyzed = []
        for idx, img_p in enumerate(post["images"]):
            v = vision_map.get(str(img_p), {})
            if not v.get("ok"):
                continue
            try:
                with Image.open(img_p) as im:
                    w, h = im.size
                    ratio = w / max(h, 1)
                    sharp = compute_laplacian_sharpness(im)
                    is_collage = detect_grid_collage(im)
            except Exception:
                continue

            margins = v.get("margins") or {}
            top_m = float(margins.get("top", 1.0))
            bot_m = float(margins.get("bottom", 1.0))
            top_head_m = float(v.get("topHeadMargin", 1.0))
            luma = float(v.get("meanLuma", 0.0))
            has_pose = bool(v.get("hasBodyPose"))
            face_cnt = int(v.get("faceCount", 0))
            p_ratio = float(v.get("personAreaRatio", 0.0))
            foot_bottom_y = float(v.get("footBottomY", 0.0))
            is_hand_near_face = bool(v.get("isHandNearFace", False))

            m_text_cnt = int(v.get("meaningfulTextCount", v.get("textCount", 0)))
            m_text_ratio = float(v.get("meaningfulTextAreaRatio", v.get("textAreaRatio", 0.0)))

            reasons = []
            if not (0.66 <= ratio <= 0.84):
                reasons.append("non_3_4_ratio")
            if min(w, h) < 720:
                reasons.append("low_resolution")
            if luma < 45:
                reasons.append("too_dark_night")
            elif luma > 228:
                reasons.append("overexposed")

            # 上下留白分治：严卡顶部切头；底部仅在真正脚部越界截断时才淘汰，放行鞋尖贴底1%的优质全身照
            if has_pose:
                if top_m < 0.015 or (face_cnt > 0 and top_head_m < 0.015):
                    reasons.append("head_cropped")
                elif bot_m < 0.006 and (foot_bottom_y > 0.965 or (foot_bottom_y == 0.0 and p_ratio > 0.18)):
                    reasons.append("foot_cropped")

            if is_collage:
                reasons.append("multi_grid_collage")

            analyzed.append({
                "path": str(img_p),
                "index": idx + 1,
                "width": w,
                "height": h,
                "ratio": round(ratio, 3),
                "sharpness": round(sharp, 1),
                "mean_luma": round(luma, 1),
                "has_pose": has_pose,
                "is_hand_near_face": is_hand_near_face,
                "face_count": face_cnt,
                "person_area_ratio": round(p_ratio, 3),
                "torso_len": round(float(v.get("torsoLen", 0.25)), 4),
                "thigh_to_torso_ratio": round(float(v.get("thighToTorsoRatio", 1.0)), 4),
                "foot_bottom_y": round(foot_bottom_y, 4),
                "margins": margins,
                "person_mask_b64": v.get("personMaskB64") or "",
                "joints": v.get("joints") or {},
                "colors": v.get("colors") or {},
                "text_count": int(v.get("textCount", 0)),
                "meaningful_text_count": m_text_cnt,
                "text_area_ratio": round(float(v.get("textAreaRatio", 0.0)), 4),
                "meaningful_text_area_ratio": round(m_text_ratio, 4),
                "sample_texts": v.get("sampleTexts") or [],
                "meaningful_texts": v.get("meaningfulTexts") or [],
                "hard_fail_reasons": reasons,
            })
        post["analyzed_images"] = analyzed


def cmd_calibrate_and_clean(args: argparse.Namespace) -> dict[str, Any]:
    raw_root = Path(args.raw_root).expanduser().resolve()
    out_dir = Path(args.out_dir).expanduser().resolve()
    if raw_root == out_dir:
        raise ValueError("--out-dir 必须与 --raw-root 不同，禁止修改原始图库目录！")
    out_dir.mkdir(parents=True, exist_ok=True)

    categories = [c.strip() for c in args.categories.split(",") if c.strip()] if args.categories else None
    index_lookup = load_index_db_lookup(Path(args.index_db) if args.index_db else None)

    per_cat_limit = int(getattr(args, "per_category_limit", 0) or 0)
    total_limit = int(getattr(args, "limit", 0) or 0)
    if per_cat_limit > 0:
        q_posts = collect_post_dirs(
            raw_root, "优质", categories,
            total_limit if total_limit > 0 else None,
            per_category_limit=(per_cat_limit + 1) // 2,
        )
        q_by_dir = Counter(p["cate_dir"] for p in q_posts)
        all_dir_names: set[str] = set(q_by_dir.keys())
        if categories:
            for c in categories:
                all_dir_names.add(c.replace("/", "_").strip())
        elif (raw_root / "普通").exists():
            for cd in (raw_root / "普通").iterdir():
                if cd.is_dir():
                    all_dir_names.add(cd.name)
        p_per_cat = {dn: max(0, per_cat_limit - q_by_dir.get(dn, 0)) for dn in all_dir_names}
        rem_total = max(0, total_limit - len(q_posts)) if total_limit > 0 else None
        p_posts = collect_post_dirs(raw_root, "普通", categories, rem_total, per_category_limit=p_per_cat) if (rem_total is None or rem_total > 0) else []
    else:
        half_limit = max(1, total_limit // 2) if total_limit > 0 else None
        q_posts = collect_post_dirs(raw_root, "优质", categories, half_limit)
        p_posts = collect_post_dirs(raw_root, "普通", categories, max(0, total_limit - len(q_posts)) if total_limit > 0 else None)

    print(f"[Step 1/2] 正在先分析「优质」池样本: {len(q_posts)} 组...", flush=True)
    inspect_images_metrics(q_posts, accurate_ocr=False)

    q_sharps = []
    q_human_cnt = 0
    q_face_cnt = 0
    q_total_imgs = 0
    for post in q_posts:
        for im in post.get("analyzed_images", []):
            q_total_imgs += 1
            if not im["hard_fail_reasons"]:
                q_sharps.append(im["sharpness"])
            if im["has_pose"]:
                q_human_cnt += 1
            if im["face_count"] > 0:
                q_face_cnt += 1

    sharp_p25 = float(np.percentile(q_sharps, 25)) if q_sharps else 350.0
    sharp_threshold = max(220.0, min(650.0, round(sharp_p25 * 0.80, 1)))
    benchmark = {
        "quality_posts_scanned": len(q_posts),
        "quality_images_scanned": q_total_imgs,
        "sharpness_p25": round(sharp_p25, 1),
        "sharpness_gate": sharp_threshold,
        "luma_range": [45.0, 225.0],
        "ratio_range": [0.66, 0.84],
        "quality_human_ratio": round(q_human_cnt / max(q_total_imgs, 1), 3),
        "quality_face_ratio": round(q_face_cnt / max(q_total_imgs, 1), 3),
    }
    save_atomic_json(out_dir / "quality_benchmark.json", benchmark)

    print(f"[Step 2/2] 依据优质标尺 (综合锐度≥{sharp_threshold}) 淘洗「普通」池样本: {len(p_posts)} 组...", flush=True)
    inspect_images_metrics(p_posts, accurate_ocr=False)

    gap_counter: Counter[str] = Counter()
    curated_records: list[dict[str, Any]] = []

    for post in q_posts + p_posts:
        tier = post["tier"]
        meta = post["meta"]
        excel_title = (meta.get("excel_title") or meta.get("title") or Path(post["dir"]).name).strip()
        db_info = index_lookup.get(excel_title, {})

        good_imgs = []
        for im in post.get("analyzed_images", []):
            reasons = list(im["hard_fail_reasons"])
            # 对纯景物微距特写适当容忍浅景深虚化门槛 (0.65x)
            gate = sharp_threshold * (0.65 if not im["has_pose"] else 1.0)
            if im["sharpness"] < gate:
                reasons.append("blurry_below_quality_p25")
            im["final_reject_reasons"] = reasons
            if not reasons:
                good_imgs.append(im)
            elif tier == "普通":
                for r in reasons:
                    gap_counter[r] += 1

        if tier == "普通" and good_imgs:
            cover_im = post.get("analyzed_images", [{}])[0]
            if cover_im.get("final_reject_reasons"):
                gap_counter["cover_image_defective"] += 1
            elif len(good_imgs) < len(post.get("analyzed_images", [])):
                gap_counter["tail_garbage_dragged_post_down"] += 1
            elif not any(x["face_count"] > 0 for x in good_imgs):
                gap_counter["no_front_face_mid_fashion"] += 1
            elif db_info.get("ji_status") == "优质" and db_info.get("ren_status") == "通过":
                gap_counter["machine_good_human_copy_or_style_downgrade"] += 1
            else:
                gap_counter["text_or_unreviewed_conservative_pass"] += 1

        if good_imgs:
            curated_records.append({
                "post_id": Path(post["dir"]).name,
                "source_tier": tier,
                "cate3": post["cate3"],
                "dir": post["dir"],
                "excel_title": excel_title,
                "url": meta.get("url", ""),
                "db_audit": db_info,
                "total_images": len(post.get("analyzed_images", [])),
                "curated_images": good_imgs,
            })

    curated_path = out_dir / "curated_pool.jsonl"
    save_atomic_text(
        curated_path,
        "\n".join(json.dumps(r, ensure_ascii=False) for r in curated_records) + ("\n" if curated_records else ""),
    )

    summary_lines = [
        "# 实拍数据标尺校准与清洗对比报告",
        "",
        f"- **原始图库（只读）**：`{raw_root}`",
        f"- **资产输出目录**：`{out_dir}`",
        f"- **优质样本扫描**：`{len(q_posts)}` 组 / `{q_total_imgs}` 张图",
        f"- **优质标尺参数**：3:4 比例 `{benchmark['ratio_range']}` ｜ 综合锐度 P25 `{benchmark['sharpness_p25']}`（准入门槛 `{sharp_threshold}`）｜ 露脸图占比 `{benchmark['quality_face_ratio']*100:.1f}%`",
        f"- **普通样本对比扫描**：`{len(p_posts)}` 组",
        f"- **最终入池合格作品**：`{len(curated_records)}` 组（含 `{sum(len(r['curated_images']) for r in curated_records)}` 张高分可用单图）",
        "",
        "## 普通池未评优主要短板分布（归因统计）",
        "",
        "| 短板/原因代码 | 命中次数 | 解释 |",
        "| :--- | ---: | :--- |",
    ]
    reason_desc = {
        "cover_image_defective": "首图封面未达标（一票否决无法拿优质）",
        "tail_garbage_dragged_post_down": "组图尾部混入废图（如低清晰/截断/非3:4）连累整篇",
        "no_front_face_mid_fashion": "缺正面清晰露脸（时尚度卡在中档/中高保底）",
        "machine_good_human_copy_or_style_downgrade": "机审曾判优质，人审因文案或调性降为通过",
        "text_or_unreviewed_conservative_pass": "图片达标，仅因文案平淡或未进人审被归入普通",
        "head_cropped": "顶部切头或发顶留白不足 (<1.5%)",
        "foot_cropped": "底部截断脚踝/鞋底",
        "blurry_below_quality_p25": "综合锐度低于优质标尺门槛",
        "non_3_4_ratio": "非标准 3:4 竖图比例（如 9:16 截屏）",
        "too_dark_night": "夜间过暗或高噪点",
        "multi_grid_collage": "存在生硬拼图白线分隔",
    }
    for k, cnt in gap_counter.most_common():
        summary_lines.append(f"| `{k}` | {cnt} | {reason_desc.get(k, k)} |")

    per_cat_stats: dict[str, dict[str, int]] = {}
    for rec in curated_records:
        c3 = rec["cate3"]
        if c3 not in per_cat_stats:
            per_cat_stats[c3] = {"total_posts": 0, "优质": 0, "普通": 0, "curated_images": 0}
        per_cat_stats[c3]["total_posts"] += 1
        per_cat_stats[c3][rec["source_tier"]] = per_cat_stats[c3].get(rec["source_tier"], 0) + 1
        per_cat_stats[c3]["curated_images"] += len(rec.get("curated_images", []))
    if per_cat_stats:
        summary_lines.extend([
            "",
            "## 各类目均衡入池明细",
            "",
            "| 三级类目 | 入池作品总数 | 优质数 | 普通递补数 | 可用高分单图数 |",
            "| :--- | ---: | ---: | ---: | ---: |",
        ])
        for c3, st in sorted(per_cat_stats.items(), key=lambda x: x[1]["total_posts"], reverse=True):
            summary_lines.append(f"| {c3} | {st['total_posts']} | {st.get('优质', 0)} | {st.get('普通', 0)} | {st['curated_images']} |")

    save_atomic_text(out_dir / "cleaning_and_gap_report.md", "\n".join(summary_lines))
    return {"benchmark": benchmark, "curated_count": len(curated_records), "per_category_counts": per_cat_stats, "gaps": dict(gap_counter)}


def classify_pose_slot(im: dict[str, Any]) -> str:
    joints = im.get("joints") or {}
    if not im.get("has_pose") or len(joints) < 4:
        return "DETAIL_POV"
    has_foot = "left_foot_joint" in joints or "right_foot_joint" in joints
    has_knee = "left_leg_joint" in joints or "right_leg_joint" in joints
    has_hip = "left_upLeg_joint" in joints or "right_upLeg_joint" in joints or "root" in joints
    thigh_ratio = float(im.get("thigh_to_torso_ratio", 1.0))
    if has_foot and has_hip:
        if thigh_ratio < 0.52:
            return "DYNAMIC_SEATED"
        return "FULL_BODY"
    if has_knee and has_hip and not has_foot:
        if thigh_ratio < 0.52:
            return "DYNAMIC_SEATED"
        return "HALF_BODY"
    return "HALF_BODY"


def _vlm_prompt_text() -> str:
    return (
        "请分析这张电商实拍图的人体动作、性别体型、手部姿态、手持/交互道具与环境，严格只返回纯 JSON（勿用markdown代码块）：\n"
        '{"gender":"男或女或无","body_build":"体型如偏壮/匀称/纤细/无",'
        '"pose_slot":"FULL_BODY|HALF_BODY|DYNAMIC_SEATED|DETAIL_POV",'
        '"shot_scale":"全景全身|七分身|半身|脚部上脚特写|局部静物微距",'
        '"camera_angle":"平视|微仰8度|俯拍30度|90度正侧面等",'
        '"head_direction":"头部与视线朝向，如正对镜头/90度朝左/微侧右上方/无头入镜",'
        '"hand_gesture":"左右手具体五指姿态与扶握动作，无手入镜填无",'
        '"has_prop":true,'
        '"prop_generic_desc":"手部持有或身体支撑的交互道具(如网球拍/木质长椅/石阶/斜挎包/水杯/登山杖等，必须去品牌化通用名称；如无道具填无；如果是举手机对镜自拍也填无)",'
        '"scene_env":"真实环境描述，如城市户外石板广场/室内健身房/公园塑胶跑道/室内木地板",'
        '"is_indoor":false,'
        '"is_mirror_selfie_or_face_blocked":false,'
        '"has_brand_box_or_hangtag":false,'
        '"action_prompt_cn":"90-130字纯正向中文生图动作指令：精确描写景别、身体重心、头部视线、四肢关节弯曲、左右手五指姿态及与无标道具的真实交互动作；严禁包含原图背景地名、原衣服款式颜色或品牌名"}'
    )


def _sanitize_vlm_fields(parsed: dict[str, Any], im_meta: dict[str, Any]) -> dict[str, Any]:
    """清洗动作提示词中的背景残余与对镜自拍遮脸动作。"""
    import re as _re

    if im_meta.get("is_hand_near_face") or parsed.get("is_mirror_selfie_or_face_blocked"):
        parsed["is_mirror_selfie_or_face_blocked"] = True
        parsed["prop_generic_desc"] = "无"
        parsed["hand_gesture"] = "左手自然放下或身侧微摆，右手自然轻搭膝盖或垂放肩侧（严禁举手机遮脸）"
        act = str(parsed.get("action_prompt_cn", ""))
        act = _re.sub(r"[，,。]?[^，,。]*(?:握持|举着?|拿着?)(?:一部|黑色|白色)?手机[^，,。]*", "", act)
        act = _re.sub(r"[，,。]?[^，,。]*对镜自拍[^，,。]*", "", act)
        act = act.strip("，,。 ") + "，双手自然舒展无手机遮挡，面部轮廓完整无遮挡朝向镜头。"
        parsed["action_prompt_cn"] = act

    act = str(parsed.get("action_prompt_cn", ""))
    act = _re.sub(r"[。；;]?(?:背景为|场景为|周围是)[^。]*。?", "", act).strip()
    if act and not act.endswith("。"):
        act += "。"
    parsed["action_prompt_cn"] = act
    return parsed


def analyze_pose_vlm(
    img_path: Path,
    im_meta: dict[str, Any],
    fallback_slot: str,
    vlm_engine: str,
    minimax_url: str | None,
    gpt_sources: list[mvt.CredentialSource],
    cache_dir: Path,
) -> dict[str, Any]:
    sha = hashlib.sha1(str(img_path).encode("utf-8")).hexdigest()[:16]
    cache_p = cache_dir / f"vlm_{sha}.json"
    if cache_p.is_file():
        try:
            cached = json.loads(cache_p.read_text(encoding="utf-8"))
            cleaned = _sanitize_vlm_fields(cached, im_meta)
            if cleaned != cached:
                save_atomic_json(cache_p, cleaned)
            return cleaned
        except Exception:
            pass

    prompt = _vlm_prompt_text()
    parsed: dict[str, Any] | None = None

    def _parse_json_txt(txt: str) -> dict[str, Any] | None:
        t = txt.strip()
        if t.startswith("```"):
            t = t.split("\n", 1)[1].rsplit("```", 1)[0].strip()
        s_idx, e_idx = t.find("{"), t.rfind("}")
        if s_idx != -1 and e_idx > s_idx:
            return json.loads(t[s_idx : e_idx + 1])
        return None

    # 1. 若选择 gpt 或 auto且有可用源（高速 5s 视觉解析）
    if vlm_engine in ("gpt", "auto") and gpt_sources:
        with Image.open(img_path) as tmp:
            tmp = tmp.convert("RGB")
            tmp.thumbnail((768, 1024), PIL_LANCZOS)
            buf = io.BytesIO()
            tmp.save(buf, format="JPEG", quality=85)
            b64 = base64.b64encode(buf.getvalue()).decode("ascii")
        for src in gpt_sources:
            for model_id in ("gpt-4o", "gpt-5-mini", "gpt-4o-mini"):
                try:
                    payload = {
                        "model": model_id,
                        "messages": [{
                            "role": "user",
                            "content": [
                                {"type": "text", "text": prompt},
                                {"type": "image_url", "image_url": {"url": f"data:image/jpeg;base64,{b64}"}},
                            ],
                        }],
                        "temperature": 0.2,
                    }
                    req = urllib.request.Request(
                        f"{src.origin}/v1/chat/completions",
                        data=json.dumps(payload).encode("utf-8"),
                        headers={"Authorization": f"Bearer {src.api_key}", "Content-Type": "application/json"},
                    )
                    with urllib.request.urlopen(req, timeout=45) as resp:
                        res = json.loads(resp.read().decode("utf-8"))
                    parsed = _parse_json_txt(res["choices"][0]["message"]["content"])
                    if parsed:
                        break
                except Exception:
                    continue
            if parsed:
                break

    # 2. 若选择 minimax 或上述未命中，调用远程 /vlm (Qwen3-VL-32B)
    if not parsed and vlm_engine in ("minimax", "auto") and minimax_url:
        try:
            raw = post_multipart_bytes(
                f"{minimax_url}/vlm",
                {"prompt": prompt, "max_new_tokens": "480"},
                [("image", img_path)],
                timeout=150,
            )
            parsed = _parse_json_txt(json.loads(raw.decode("utf-8")).get("text", ""))
        except Exception:
            parsed = None

    # 3. 本地规则安全兜底
    if not parsed:
        has_p = bool(im_meta.get("has_pose"))
        is_mirror = bool(im_meta.get("is_hand_near_face"))
        parsed = {
            "gender": "无" if not has_p else "女",
            "body_build": "无" if not has_p else "匀称",
            "pose_slot": fallback_slot,
            "shot_scale": "局部静物微距" if fallback_slot == "DETAIL_POV" else ("坐姿中全景" if fallback_slot == "DYNAMIC_SEATED" else "全景全身"),
            "camera_angle": "平视",
            "head_direction": "无头入镜" if not has_p else "自然面向斜前方",
            "hand_gesture": "无" if not has_p else "双手自然放松垂放或轻扶衣摆",
            "has_prop": False,
            "prop_generic_desc": "无",
            "scene_env": "户外日常街景",
            "is_indoor": False,
            "is_mirror_selfie_or_face_blocked": is_mirror,
            "has_brand_box_or_hangtag": False,
            "action_prompt_cn": (
                "近景局部穿戴或静物特写视角，主体自然居中摆放或上脚踩地，保留真实材料肌理与自然透视。"
                if not has_p
                else "全身自然站立或迈步抓拍，身体重心舒展，头部微转向斜前方带松弛自然神态，双臂随身体重心自然放松，双手五指舒展自然。"
            ),
        }

    parsed = _sanitize_vlm_fields(parsed, im_meta)

    save_atomic_json(cache_p, parsed)
    return parsed


def _try_refetch_original(url: str, img_idx: int, dst_path: Path) -> bool:
    if not url:
        return False
    try:
        for cand_dir in (
            SKILL_ROOT.parent / "jd-seed-aigc-pipeline" / "scripts",
            Path.home() / ".gemini" / "config" / "skills" / "jd-seed-aigc-pipeline" / "scripts",
            Path.home() / ".agents" / "skills" / "jd-seed-aigc-pipeline" / "scripts",
        ):
            if cand_dir.is_dir() and str(cand_dir) not in sys.path:
                sys.path.insert(0, str(cand_dir))
        import jd_seed_tool as jdt
        res = jdt.fetch_dewu_public(url, timeout=12)
        imgs = ((res or {}).get("data") or {}).get("images") or []
        if 1 <= img_idx <= len(imgs):
            req = urllib.request.Request(imgs[img_idx - 1], headers={"User-Agent": "Mozilla/5.0"})
            with urllib.request.urlopen(req, timeout=15) as resp:
                raw = resp.read()
            if len(raw) > 20 * 1024:
                dst_path.write_bytes(raw)
                return True
    except Exception:
        pass
    return False


def _hex_to_natural_color_cn(hex_str: str) -> str:
    """将 #RRGGBB 色值转为自然中文色名，彻底避免扩散模型 LoRA txt 中混入十六进制字符噪音。"""
    s = str(hex_str or "").strip().lstrip("#")
    if len(s) != 6:
        return "纯色"
    try:
        r = int(s[0:2], 16) / 255.0
        g = int(s[2:4], 16) / 255.0
        b = int(s[4:6], 16) / 255.0
    except ValueError:
        return "纯色"
    h, l, sat = colorsys.rgb_to_hls(r, g, b)
    h_deg = h * 360.0
    if l < 0.16:
        return "纯黑色"
    if sat < 0.13:
        if l >= 0.86:
            return "纯白色"
        if l >= 0.68:
            return "浅燕麦灰"
        if l >= 0.44:
            return "水泥灰"
        return "深炭灰"
    if sat < 0.28:
        if 20 <= h_deg <= 58:
            return "米杏色" if l >= 0.65 else ("卡其色" if l >= 0.42 else "深咖棕")
        if 190 <= h_deg <= 250:
            return "雾霾蓝" if l >= 0.45 else "深藏青"
        if 75 <= h_deg <= 155:
            return "灰绿色" if l >= 0.45 else "暗橄榄绿"
    if h_deg < 15 or h_deg >= 340:
        return "砖红色" if l >= 0.40 else "酒红色"
    if h_deg < 38:
        return "焦糖棕" if l < 0.48 else "暖橙色"
    if h_deg < 66:
        return "卡其黄" if l < 0.55 else "浅鹅黄"
    if h_deg < 155:
        return "军绿色" if l < 0.44 else "自然草绿"
    if h_deg < 195:
        return "湖水蓝" if l >= 0.52 else "墨青色"
    if h_deg < 258:
        return "藏青色" if l < 0.36 else ("牛仔蓝" if l < 0.58 else "浅天蓝")
    if h_deg < 320:
        return "深紫色" if l < 0.45 else "浅芋紫"
    return "浅粉色"


def _infer_scene_desc_from_metrics(im: dict[str, Any], vlm_cache: dict[str, Any] | None) -> tuple[str, str]:
    if vlm_cache:
        s_env = str(vlm_cache.get("scene_env") or "日常真实实拍场景")
        s_scale = str(vlm_cache.get("shot_scale") or "全景实拍")
        return s_env, s_scale
    luma = float(im.get("mean_luma", 130.0))
    bg_u = (im.get("colors") or {}).get("bg_upper", "#999999").lstrip("#")
    try:
        r, g, b = int(bg_u[0:2], 16), int(bg_u[2:4], 16), int(bg_u[4:6], 16)
    except Exception:
        r, g, b = 150, 150, 150
    if b > r + 15 and luma > 125:
        s_env = "户外晴朗日间开阔街景或城市广场"
    elif g > r + 12:
        s_env = "户外公园绿道或林荫自然背景"
    elif luma < 115:
        s_env = "室内自然光生活角落或柔和窗光空间"
    else:
        s_env = "日常简洁室内或户外街角真实环境"
    sk = str(im.get("style_kind") or "")
    if sk == "flatlay_still":
        s_scale = "平铺俯拍商品静物陈列"
    elif sk == "human_closeup":
        s_scale = "人物局部上身特写实拍"
    else:
        s_scale = "全身或半身自然穿搭实拍" if im.get("has_pose") else "近景局部特写实拍"
    return s_env, s_scale


def _build_lora_yaml_text(
    name: str,
    dataset_dir: str,
    trigger: str,
    *,
    resolution: int = 1024,
    steps: int = 1000,
    arch: str = "minimax_h3_image",
) -> str:
    """生成对齐 ai-toolkit (minimax_h3_image / flux) 官方结构且支持 3:4 多分辨率分桶的训练配置 YAML。"""
    sample_prompt = (
        f"{trigger}，真实中国城市街头水泥步道，一名东亚青年穿着纯黑极简冲锋衣与浅灰直筒裤自然迈步全身抓拍，"
        "自然漫射日光与真实手机原生质感，画面四周留白完整无文字"
        if trigger == "real_seed_ootd"
        else f"{trigger}，户外石板地面与浅灰水泥墙角自然光实拍，极简户外单品近景俯拍平铺陈列，"
        "真实物料肌理与自然微距景深，画面干净无文字"
    )
    low_res = max(512, min(768, resolution - 256))
    save_every = max(200, min(400, (steps // 4 // 50) * 50 or 250))
    model_path = "/root/autodl-tmp/models/MiniMax-H3-Image" if arch == "minimax_h3_image" else "/root/autodl-tmp/models/FLUX.1-dev"
    sample_steps = 6 if arch == "minimax_h3_image" else 20
    guidance = 1.0 if arch == "minimax_h3_image" else 3.5
    return f"""job: extension
config:
  name: "{name}"
  process:
    - type: sd_trainer
      training_folder: "/root/autodl-tmp/loras"
      device: cuda:0
      trigger_word: "{trigger}"
      network:
        type: lora
        linear: 16
        linear_alpha: 16
      save:
        dtype: bf16
        save_every: {save_every}
        max_step_saves_to_keep: 4
        push_to_hub: false
      datasets:
        - folder_path: "{dataset_dir}"
          caption_ext: "txt"
          caption_dropout_rate: 0.05
          shuffle_tokens: false
          cache_latents_to_disk: true
          resolution: [{low_res}, {resolution}]
      train:
        batch_size: 1
        steps: {steps}
        gradient_accumulation: 1
        train_unet: true
        train_text_encoder: false
        gradient_checkpointing: true
        noise_scheduler: "flowmatch"
        optimizer: "adamw8bit"
        lr: 1.0e-4
        lr_scheduler: "cosine"
        dtype: bf16
      model:
        name_or_path: "{model_path}"
        arch: "{arch}"
        quantize: true
        quantize_te: true
        low_vram: false
      sample:
        sampler: "flowmatch"
        sample_every: {save_every}
        width: 1024
        height: 1360
        prompts:
          - "{sample_prompt}"
        neg: ""
        seed: 42
        walk_seed: true
        guidance_scale: {guidance}
        sample_steps: {sample_steps}
"""


def build_lora_configs_and_docs(
    lora_pack_dir: Path,
    ootd_cnt: int,
    still_cnt: int,
    rejected_ocr: int = 0,
    *,
    arch: str = "minimax_h3",
    resolution: int = 1024,
    category_stats: dict[str, Any] | None = None,
) -> dict[str, Any]:
    """生成独立二期 LoRA 炼丹包所需的 configs/*.yaml、train_manifest.json、run_train.sh 与指南。"""
    configs_dir = lora_pack_dir / "configs"
    configs_dir.mkdir(parents=True, exist_ok=True)
    remote_base = "/root/autodl-tmp/lora_alchemy_pack"

    ootd_steps = max(600, min(2400, max(1, ootd_cnt) * 12))
    still_steps = max(600, min(2400, max(1, still_cnt) * 12))

    if arch in ("minimax_h3", "all"):
        save_atomic_text(
            configs_dir / "minimax_h3_ootd_lora.yaml",
            _build_lora_yaml_text(
                "minimax_h3_ootd_lora",
                f"{remote_base}/datasets/lora_ootd_dataset",
                "real_seed_ootd",
                resolution=resolution,
                steps=ootd_steps,
                arch="minimax_h3_image",
            ),
        )
        save_atomic_text(
            configs_dir / "minimax_h3_stilllife_lora.yaml",
            _build_lora_yaml_text(
                "minimax_h3_stilllife_lora",
                f"{remote_base}/datasets/lora_stilllife_dataset",
                "real_seed_stilllife",
                resolution=resolution,
                steps=still_steps,
                arch="minimax_h3_image",
            ),
        )
    if arch in ("flux", "all"):
        save_atomic_text(
            configs_dir / "flux_dev_ootd_lora.yaml",
            _build_lora_yaml_text(
                "flux_dev_ootd_lora",
                f"{remote_base}/datasets/lora_ootd_dataset",
                "real_seed_ootd",
                resolution=resolution,
                steps=ootd_steps,
                arch="flux",
            ),
        )
        save_atomic_text(
            configs_dir / "flux_dev_stilllife_lora.yaml",
            _build_lora_yaml_text(
                "flux_dev_stilllife_lora",
                f"{remote_base}/datasets/lora_stilllife_dataset",
                "real_seed_stilllife",
                resolution=resolution,
                steps=still_steps,
                arch="flux",
            ),
        )

    manifest = {
        "schema_version": SCHEMA_VERSION,
        "pack_type": "lora_alchemy_pack",
        "generated_at": _utc_now_iso(),
        "target_architecture": ("flux" if arch == "flux" else "minimax_h3_image"),
        "supported_architectures": (["minimax_h3_image", "flux"] if arch == "all" else [arch]),
        "base_model_path_hint": "/root/autodl-tmp/models/MiniMax-H3-Image",
        "rejected_by_accurate_ocr": rejected_ocr,
        "category_distribution": category_stats or {},
        "datasets": {
            "ootd": {
                "role": "ootd",
                "trigger_word": "real_seed_ootd",
                "sample_count": ootd_cnt,
                "recommended_steps": ootd_steps,
                "dataset_rel_path": "datasets/lora_ootd_dataset",
                "config_rel_path": "configs/minimax_h3_ootd_lora.yaml" if arch != "flux" else "configs/flux_dev_ootd_lora.yaml",
                "recommended_scale": 0.6,
                "applicable_modes": ["wearable"],
            },
            "stilllife": {
                "role": "stilllife",
                "trigger_word": "real_seed_stilllife",
                "sample_count": still_cnt,
                "recommended_steps": still_steps,
                "dataset_rel_path": "datasets/lora_stilllife_dataset",
                "config_rel_path": "configs/minimax_h3_stilllife_lora.yaml" if arch != "flux" else "configs/flux_dev_stilllife_lora.yaml",
                "recommended_scale": 0.6,
                "applicable_modes": ["object", "detail_pov", "flatlay"],
            },
        },
        "system_routing_spec": {
            "isolation_rule": "严禁将 LoRA 训练集图片混入 system_assets_pack 或贝壳 jd_visual_assets 表",
            "gateway_param_source": "Skill 2 (jd-graphic-prompt-orchestrator) 输出 recommended_lora.{role,trigger_word,recommended_scale}",
            "target_service": "MINIMAX_H3 / aigateway",
        },
    }
    save_atomic_json(lora_pack_dir / "train_manifest.json", manifest)

    run_train_sh = """#!/usr/bin/env bash
set -euo pipefail

# 二期 MiniMax-H3-Image / Flux LoRA 一键启动脚本 (RTX PRO 6000 / ai-toolkit)
# 用法:
#   bash run_train.sh                         # 依次训练 ootd 与 stilllife
#   TARGET=ootd bash run_train.sh             # 仅训练 ootd 人像穿搭 LoRA
#   ARCH=flux bash run_train.sh               # 切换使用 Flux.1-dev 配置
#   STOP_VISION_6006=1 bash run_train.sh      # 自动释放占用显存的 :6006 常驻清洗服务

PACK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
AI_TOOLKIT_DIR="${AI_TOOLKIT_DIR:-/root/autodl-tmp/ai-toolkit}"
MODEL_DIR="${MINIMAX_MODEL_DIR:-/root/autodl-tmp/models/MiniMax-H3-Image}"
OUTPUT_LORA_DIR="${OUTPUT_LORA_DIR:-/root/autodl-tmp/loras}"
TARGET="${TARGET:-all}"
ARCH="${ARCH:-minimax_h3}"
STOP_VISION_6006="${STOP_VISION_6006:-0}"

if [[ ! -d "${AI_TOOLKIT_DIR}" ]]; then
  echo "[ERROR] 未找到 ai-toolkit 目录: ${AI_TOOLKIT_DIR}，请通过 AI_TOOLKIT_DIR=... 指定" >&2
  exit 1
fi
if [[ ! -d "${MODEL_DIR}" ]] && [[ "${ARCH}" == "minimax_h3" ]]; then
  echo "[WARN] 未检测到基础模型目录: ${MODEL_DIR}，请确认 YAML 中 model.name_or_path 可用" >&2
fi

if command -v nvidia-smi >/dev/null 2>&1; then
  FREE_MB="$(nvidia-smi --query-gpu=memory.free --format=csv,noheader,nounits | head -n 1 | tr -d ' ')"
  echo "[INFO] 检测到空闲显存: ${FREE_MB} MiB"
  if [[ -n "${FREE_MB}" ]] && (( FREE_MB < 48000 )); then
    if [[ "${STOP_VISION_6006}" == "1" ]]; then
      echo "[INFO] 正在停止 :6006 常驻清洗服务以释放显存..."
      pkill -f "fast_vision_server.py" || true
      sleep 3
    else
      echo "[WARN] 空闲显存 < 48GB（可能与 fast_vision_server :6006 并存冲突），建议加上 STOP_VISION_6006=1 运行" >&2
    fi
  fi
fi

mkdir -p "${OUTPUT_LORA_DIR}"
TMP_CFG_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_CFG_DIR}"' EXIT

run_one() {
  local role="$1"
  local cfg_name="$2"
  local ds_rel="$3"
  local src_cfg="${PACK_DIR}/configs/${cfg_name}"
  local ds_abs="${PACK_DIR}/${ds_rel}"
  local runtime_cfg="${TMP_CFG_DIR}/${cfg_name}"

  if [[ ! -f "${src_cfg}" ]]; then
    echo "[SKIP] 未找到配置文件 ${src_cfg}（可用 --arch all 重新生成）"
    return 0
  fi
  local img_count
  img_count=$(find "${ds_abs}" -maxdepth 1 -type f \\( -iname "*.jpg" -o -iname "*.jpeg" -o -iname "*.png" -o -iname "*.webp" \\) | wc -l | tr -d ' ')
  if [[ "${img_count}" -eq 0 ]]; then
    echo "[SKIP] ${role} 数据集为空 (${ds_abs})，跳过训练"
    return 0
  fi

  sed -e "s|/root/autodl-tmp/lora_alchemy_pack/${ds_rel}|${ds_abs}|g" \\
      -e "s|/root/autodl-tmp/loras|${OUTPUT_LORA_DIR}|g" \\
      -e "s|/root/autodl-tmp/models/MiniMax-H3-Image|${MODEL_DIR}|g" \\
      "${src_cfg}" > "${runtime_cfg}"

  echo "[INFO] 开始训练 ${role} LoRA (${img_count} 张样本): ${runtime_cfg}"
  (cd "${AI_TOOLKIT_DIR}" && python3 run.py "${runtime_cfg}")
}

CFG_PREFIX="minimax_h3"
if [[ "${ARCH}" == "flux" ]]; then
  CFG_PREFIX="flux_dev"
fi

case "${TARGET}" in
  ootd)
    run_one "ootd" "${CFG_PREFIX}_ootd_lora.yaml" "datasets/lora_ootd_dataset"
    ;;
  stilllife)
    run_one "stilllife" "${CFG_PREFIX}_stilllife_lora.yaml" "datasets/lora_stilllife_dataset"
    ;;
  all)
    run_one "ootd" "${CFG_PREFIX}_ootd_lora.yaml" "datasets/lora_ootd_dataset"
    run_one "stilllife" "${CFG_PREFIX}_stilllife_lora.yaml" "datasets/lora_stilllife_dataset"
    ;;
  *)
    echo "[ERROR] 未知 TARGET=${TARGET}，可选值: all | ootd | stilllife" >&2
    exit 1
    ;;
esac

echo "[DONE] LoRA 训练任务已完成，输出目录: ${OUTPUT_LORA_DIR}"
"""
    run_sh_path = lora_pack_dir / "run_train.sh"
    save_atomic_text(run_sh_path, run_train_sh)
    os.chmod(run_sh_path, 0o755)

    readme_md = f"""# 二期 MiniMax-H3-Image LoRA 炼丹与贝壳平台回流挂载指南 (v{SCHEMA_VERSION})

> **核心隔离原则**：本目录（`lora_alchemy_pack/`）仅用于 GPU 侧模型微调炼丹，全部图片均已剥离原图 EXIF 与来源文件名并采用自然中文解耦打标（零 `#HEX` 色号污染），**严禁混入 `03_system_assets_pack/`**。

## 一、目录清单

- `datasets/lora_ootd_dataset/`：真人穿搭 OOTD 零文字净图（当前 **{ootd_cnt}** 组，触发词 `real_seed_ootd`，推荐步数 `{ootd_steps}`）
- `datasets/lora_stilllife_dataset/`：平铺俯拍 + 上脚/近景质感静物零文字净图（当前 **{still_cnt}** 组，触发词 `real_seed_stilllife`，推荐步数 `{still_steps}`）
- `configs/minimax_h3_ootd_lora.yaml` & `configs/minimax_h3_stilllife_lora.yaml`：开启 `3:4` 多分辨率分桶与 Cosine 调度的 `ai-toolkit` 训练配置
- `train_manifest.json`：类目分布统计与系统回流路由元数据
- `run_train.sh`：自适应路径与显存预检的一键训练启动脚本

---

## 二、RTX PRO 6000 (`ai-toolkit`) 启动训练步骤

1. **在本地打包并上传至 GPU 服务器**：
   ```bash
   uv run --with pillow --with numpy python3 distiller_tool.py export-lora-tar --out-dir "<资产库目录>"
   scp "<资产库目录>/lora_alchemy_pack.tar.gz" root@<GPU_HOST>:/root/autodl-tmp/
   ```
2. **解压并运行一键训练脚本（若已起 `:6006` 常驻清洗服务建议先加 `STOP_VISION_6006=1`）**：
   ```bash
   cd /root/autodl-tmp && tar -xzvf lora_alchemy_pack.tar.gz && cd /root/autodl-tmp/lora_alchemy_pack
   STOP_VISION_6006=1 bash run_train.sh
   ```
"""
    save_atomic_text(lora_pack_dir / "README_训练与系统回流挂载指南.md", readme_md)
    return manifest


def _load_lora_candidate_records(
    out_dir: Path,
    input_dir: Path | None,
    categories: list[str] | None,
) -> list[dict[str, Any]]:
    """
    智能解析 LoRA 训练数据源：
    1) 优先向后兼容旧版 curated_pool.jsonl；
    2) 自动读取 input_dir/.distill_cache 或 out_dir/.distill_cache 中的 v40_scanned_posts*.json 并重定位路径；
    3) 若无预筛缓存且提供了 input_dir，直接运行 dynamic_distiller.scan_corpus_posts 即扫即用。
    """
    curated_path = out_dir / "curated_pool.jsonl"
    if curated_path.is_file():
        recs = [json.loads(l) for l in curated_path.read_text(encoding="utf-8").splitlines() if l.strip()]
        if categories:
            recs = [
                r for r in recs
                if dynamic_distiller._match_category_filter(
                    str(r.get("cate3") or ""),
                    dynamic_distiller._cat_fs_name(str(r.get("cate3") or "")),
                    categories,
                )
            ]
        return recs

    cand_dirs: list[Path] = []
    if input_dir is not None and input_dir.is_dir():
        cand_dirs.append(input_dir / ".distill_cache")
    cand_dirs.append(out_dir / ".distill_cache")

    posts: list[dict[str, Any]] | None = None
    for cdir in cand_dirs:
        if not cdir.is_dir():
            continue
        for fname in ("v40_scanned_posts_curated_quota.json", "v40_scanned_posts.json"):
            fp = cdir / fname
            if not fp.is_file():
                continue
            try:
                raw_posts = json.loads(fp.read_text(encoding="utf-8"))
                if not isinstance(raw_posts, list) or not raw_posts:
                    continue
                if categories:
                    raw_posts = [
                        p for p in raw_posts
                        if dynamic_distiller._match_category_filter(
                            str(p.get("cate3") or ""),
                            dynamic_distiller._cat_fs_name(str(p.get("cate3") or "")),
                            categories,
                        )
                    ]
                if not raw_posts:
                    continue
                # 路径自动重定位以兼容搬运目录
                fixed_posts: list[dict[str, Any]] = []
                for p_obj in raw_posts:
                    imgs = p_obj.get("images") or []
                    c_fs = dynamic_distiller._cat_fs_name(str(p_obj.get("cate3") or ""))
                    kept = []
                    for im in imgs:
                        orig_p = Path(str(im.get("path") or ""))
                        if orig_p.is_file():
                            kept.append(im)
                            continue
                        if input_dir is not None:
                            for cand_p in (
                                input_dir / orig_p.parent.name / orig_p.name,
                                input_dir / c_fs / orig_p.name,
                                input_dir / orig_p.name,
                            ):
                                if cand_p.is_file():
                                    ic = dict(im)
                                    ic["path"] = str(cand_p)
                                    kept.append(ic)
                                    break
                    if kept:
                        pc = dict(p_obj)
                        pc["images"] = kept
                        fixed_posts.append(pc)
                if fixed_posts:
                    posts = fixed_posts
                    break
            except Exception:
                continue
        if posts:
            break

    if posts is None:
        scan_root = input_dir if (input_dir is not None and input_dir.is_dir()) else out_dir
        posts = dynamic_distiller.scan_corpus_posts(scan_root, categories=categories)

    return [
        {
            "cate3": str(p.get("cate3") or "未分类"),
            "post_id": str(p.get("post_id") or ""),
            "product_mode": str(p.get("product_mode") or "wearable"),
            "gender": str(p.get("gender") or ""),
            "age_group": str(p.get("age_group") or "young_adult"),
            "curated_images": list(p.get("images") or []),
        }
        for p in (posts or [])
        if p.get("images")
    ]


def _save_clean_lora_3_4_jpg(src_p: Path, dst_jpg: Path, max_long_edge: int = 1360) -> None:
    """将原图按严格 3:4 中心裁切并无元数据重编码为纯净高画质 RGB JPG，彻底清除 EXIF/XMP/相机指纹。"""
    with Image.open(src_p) as im_raw:
        im = im_raw.convert("RGB")
        w, h = im.size
        target_ratio = 3.0 / 4.0
        cur_ratio = w / float(max(1, h))
        if abs(cur_ratio - target_ratio) > 0.03:
            if cur_ratio > target_ratio:
                nw = int(round(h * target_ratio))
                left = max(0, (w - nw) // 2)
                im = im.crop((left, 0, left + nw, h))
            else:
                nh = int(round(w / target_ratio))
                top = max(0, (h - nh) // 4)
                im = im.crop((0, top, w, min(h, top + nh)))
        cw, ch = im.size
        if max(cw, ch) > max_long_edge:
            scale = max_long_edge / float(max(cw, ch))
            im = im.resize((max(384, int(round(cw * scale))), max(512, int(round(ch * scale)))), PIL_LANCZOS)
        tmp = dst_jpg.with_suffix(".jpg.tmp")
        im.save(tmp, format="JPEG", quality=96, subsampling=0)
        tmp.replace(dst_jpg)


def cmd_prepare_lora(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    raw_in = getattr(args, "input_dir", None)
    input_dir = Path(raw_in).expanduser().resolve() if raw_in else None
    cat_filter = (
        [c.strip() for c in str(args.categories).split(",") if c.strip()]
        if getattr(args, "categories", None)
        else None
    )
    records = _load_lora_candidate_records(out_dir, input_dir, cat_filter)
    if not records:
        raise FileNotFoundError(
            f"未找到可用 LoRA 候选素材（请指定 --input-dir 如 /Volumes/H/运动户外_精品池/在产类目，或在 {out_dir} 下先执行预筛）"
        )

    cache_dir = out_dir / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    acc_cache_dir = cache_dir / "lora_ocr_cache"
    acc_cache_dir.mkdir(parents=True, exist_ok=True)

    # 构建候选清单并预先加载 Content-SHA 级 --accurate OCR 缓存，避免海量重复识别
    cand_items: list[tuple[dict[str, Any], dict[str, Any], Path]] = []
    need_ocr_paths: list[Path] = []
    acc_map: dict[str, dict[str, Any]] = {}
    for rec in records:
        for im in rec.get("curated_images", []):
            p_str = str(im.get("path") or "")
            p_obj = Path(p_str)
            if not p_str or not p_obj.is_file():
                continue
            csha = dynamic_distiller._get_file_content_sha16(p_obj)
            c_ocr = acc_cache_dir / f"acc_{csha}.json"
            if c_ocr.is_file():
                try:
                    acc_map[p_str] = json.loads(c_ocr.read_text(encoding="utf-8"))
                    cand_items.append((rec, im, p_obj))
                    continue
                except Exception:
                    pass
            need_ocr_paths.append(p_obj)
            cand_items.append((rec, im, p_obj))

    # 去重后仅对未命中缓存的样本执行高精度 --accurate Apple Vision OCR
    uniq_need = list(dict.fromkeys(need_ocr_paths))
    if uniq_need:
        fresh_acc = run_vision_batch(uniq_need, batch_size=32, accurate=True)
        for p_obj in uniq_need:
            av = fresh_acc.get(str(p_obj), {})
            if av:
                acc_map[str(p_obj)] = av
                csha = dynamic_distiller._get_file_content_sha16(p_obj)
                save_atomic_json(acc_cache_dir / f"acc_{csha}.json", av)

    # 先按 OOTD / Stilllife 分类分桶（类目内按清晰度/质量优先，类目间轮询确保均衡覆盖）
    ootd_by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]] = defaultdict(list)
    still_by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]] = defaultdict(list)
    rejected_ocr = 0
    seen_sha: set[str] = set()

    for rec, im, src_p in cand_items:
        p_str = str(src_p)
        av = acc_map.get(p_str, {})
        m_cnt = int(av.get("meaningfulTextCount", im.get("meaningful_text_count", 0)))
        m_area = float(av.get("meaningfulTextAreaRatio", im.get("meaningful_text_area_ratio", 0.0)))
        acc_txt_cnt = int(av.get("textCount", im.get("text_count", 0)))
        if m_cnt > 0 or m_area > 0.002 or acc_txt_cnt >= 2:
            rejected_ocr += 1
            continue
        csha = dynamic_distiller._get_file_content_sha16(src_p)
        if csha in seen_sha:
            continue
        seen_sha.add(csha)

        cate3 = str(rec.get("cate3") or "未分类").strip()
        sk = str(im.get("style_kind") or "")
        pmode = str(rec.get("product_mode") or "wearable").strip().lower()
        sharp = float(av.get("sharpness", im.get("sharpness", 0.0)))
        is_selfie_blocked = bool(im.get("is_hand_near_face"))

        if sk == "flatlay_still" or sk == "human_closeup" or pmode == "object":
            score = sharp * 0.01 + (40.0 if sk == "flatlay_still" else 25.0)
            still_by_cat[cate3].append((score, rec, im, src_p))
        elif (sk == "human_body" or bool(im.get("has_pose"))) and not is_selfie_blocked:
            has_face = int(im.get("face_count") or 0) > 0
            score = sharp * 0.01 + (80.0 if has_face else 20.0) + (30.0 if im.get("has_pose") else 0.0)
            ootd_by_cat[cate3].append((score, rec, im, src_p))

    def _round_robin_pick(by_cat: dict[str, list[tuple[float, dict[str, Any], dict[str, Any], Path]]], cap: int, back_cap_ratio: float = 1.0) -> list[tuple[dict[str, Any], dict[str, Any], Path]]:
        for c in by_cat:
            by_cat[c].sort(key=lambda x: x[0], reverse=True)
        cats = sorted(by_cat.keys())
        cursors = {c: 0 for c in cats}
        picked: list[tuple[dict[str, Any], dict[str, Any], Path]] = []
        back_cnt = 0
        max_back = max(1, int(cap * back_cap_ratio)) if (cap > 0 and back_cap_ratio < 1.0) else 10**9
        while True:
            added = False
            for c in cats:
                if cap > 0 and len(picked) >= cap:
                    break
                arr = by_cat[c]
                while cursors[c] < len(arr):
                    _, rec, im, sp = arr[cursors[c]]
                    cursors[c] += 1
                    is_no_face = int(im.get("face_count") or 0) == 0 and dynamic_distiller._detect_back_pose_from_im(im)
                    if is_no_face and back_cnt >= max_back:
                        continue
                    if is_no_face:
                        back_cnt += 1
                    picked.append((rec, im, sp))
                    added = True
                    break
            if not added or (cap > 0 and len(picked) >= cap):
                break
        return picked

    max_ootd = int(getattr(args, "max_ootd", 200) or 0)
    max_still = int(getattr(args, "max_stilllife", 100) or 0)
    picked_ootd = _round_robin_pick(ootd_by_cat, max_ootd, back_cap_ratio=0.15)
    picked_still = _round_robin_pick(still_by_cat, max_still, back_cap_ratio=1.0)

    lora_root = out_dir / LORA_PACK_DIRNAME
    ootd_dir = lora_root / "datasets" / "lora_ootd_dataset"
    still_dir = lora_root / "datasets" / "lora_stilllife_dataset"
    for d in (ootd_dir, still_dir):
        if d.is_dir():
            shutil.rmtree(d, ignore_errors=True)
        d.mkdir(parents=True, exist_ok=True)

    mm_u = resolve_minimax_url(getattr(args, "minimax_url", None))
    gpt_srcs = mvt.load_credential_sources() if getattr(args, "check_stilllife_vlm", False) else []
    still_vlm_on = bool(getattr(args, "check_stilllife_vlm", False) and (mm_u or gpt_srcs))

    ootd_cat_stats: Counter[str] = Counter()
    still_cat_stats: Counter[str] = Counter()
    ootd_cnt = 0
    still_cnt = 0

    for rec, im, src_p in picked_ootd:
        ootd_cnt += 1
        cate3 = str(rec.get("cate3") or "户外服饰").strip()
        ootd_cat_stats[cate3] += 1
        dst_img = ootd_dir / f"ootd_{ootd_cnt:04d}.jpg"
        _save_clean_lora_3_4_jpg(src_p, dst_img)

        colors = im.get("colors") or {}
        up_cn = _hex_to_natural_color_cn(str(colors.get("upper_garment") or ""))
        lo_cn = _hex_to_natural_color_cn(str(colors.get("lower_garment") or ""))
        bg_cn = _hex_to_natural_color_cn(str(colors.get("bg_upper") or "#D5D4CF"))
        s_env, _ = _infer_scene_desc_from_metrics(im, None)
        g_tok = str(rec.get("gender") or "female").strip().lower()
        role_cn = "东亚青年男性" if g_tok == "male" else "东亚青年女性"
        slot = classify_pose_slot(im)
        pose_cn = {
            "HALF_BODY": "胸上近景自然构图",
            "DYNAMIC_SEATED": "松弛落坐全身抓拍",
            "DETAIL_POV": "局部实穿细节近景",
        }.get(slot, "全身自然站立或迈步抓拍")
        caption = (
            f"real_seed_ootd，一位{role_cn}素人模特在{s_env}中展示{cate3}，采用{pose_cn}，"
            f"人物上身搭配{up_cn}单品、下装呈{lo_cn}，背景环境呈{bg_cn}质感，"
            "自然日光与原生手机直拍肤质衣褶细节，真实生活抓拍氛围，画面干净无文字。"
        )
        dst_img.with_suffix(".txt").write_text(caption, encoding="utf-8")

    for rec, im, src_p in picked_still:
        csha = dynamic_distiller._get_file_content_sha16(src_p)
        vlm_p = cache_dir / f"vlm_{csha}.json"
        vlm_cache = json.loads(vlm_p.read_text(encoding="utf-8")) if vlm_p.is_file() else None
        if vlm_cache is None and still_vlm_on:
            try:
                vlm_cache = analyze_pose_vlm(src_p, im, "DETAIL_POV", "auto", mm_u, gpt_srcs, cache_dir)
            except Exception:
                vlm_cache = None
        if bool((vlm_cache or {}).get("has_brand_box_or_hangtag")):
            continue

        still_cnt += 1
        cate3 = str(rec.get("cate3") or "户外单品").strip()
        still_cat_stats[cate3] += 1
        dst_img = still_dir / f"stilllife_{still_cnt:04d}.jpg"
        _save_clean_lora_3_4_jpg(src_p, dst_img)

        colors = im.get("colors") or {}
        bg_cn = _hex_to_natural_color_cn(str(colors.get("bg_upper") or "#D5D4CF"))
        s_env, s_scale = _infer_scene_desc_from_metrics(im, vlm_cache)
        caption = (
            f"real_seed_stilllife，{cate3}实物在{s_env}中的{s_scale}，"
            f"垫底平面呈{bg_cn}自然材质纹理，均匀漫射自然光线，"
            "原生手机微距对焦锐利与真实物料织物细节，画面干净无文字水印。"
        )
        dst_img.with_suffix(".txt").write_text(caption, encoding="utf-8")

    arch = str(getattr(args, "arch", "minimax_h3") or "minimax_h3")
    res_val = int(getattr(args, "resolution", 1024) or 1024)
    cat_summary = {"ootd": dict(ootd_cat_stats), "stilllife": dict(still_cat_stats)}
    manifest = build_lora_configs_and_docs(
        lora_root,
        ootd_cnt,
        still_cnt,
        rejected_ocr,
        arch=arch,
        resolution=res_val,
        category_stats=cat_summary,
    )
    return {
        "status": "ok",
        "schema_version": SCHEMA_VERSION,
        "ootd_samples": ootd_cnt,
        "stilllife_samples": still_cnt,
        "rejected_by_accurate_ocr": rejected_ocr,
        "category_distribution": cat_summary,
        "lora_root": str(lora_root),
        "lora_alchemy_pack": str(lora_root),
        "manifest": manifest,
    }


def _copy_tree_sync(src: Path, dst: Path, overwrite_newer: bool = True) -> int:
    """将 src 目录下的非忽略文件同步复制到 dst（绝不删除 dst 中仅在 dst 存在的文件）。"""
    if not src.is_dir() or src.resolve() == dst.resolve():
        return 0
    copied = 0
    for item in src.rglob("*"):
        if _is_ignored_pack_file(item):
            continue
        rel = item.relative_to(src)
        target = dst / rel
        if item.is_dir():
            target.mkdir(parents=True, exist_ok=True)
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        if not target.exists():
            shutil.copy2(item, target)
            copied += 1
        elif overwrite_newer and item.stat().st_mtime > target.stat().st_mtime + 0.5:
            shutil.copy2(item, target)
            copied += 1
    return copied


def _normalize_pose_dir(pose_dir: Path) -> tuple[list[dict[str, Any]], Counter[str]]:
    """补齐 pose_singles 下每条 .json 与 pose_index.json 的 has_back_pose、product_mode 与相对路径。"""
    if not pose_dir.is_dir():
        return [], Counter()

    merged: dict[str, dict[str, Any]] = {}
    idx_file = pose_dir / "pose_index.json"
    if idx_file.is_file():
        try:
            for item in json.loads(idx_file.read_text(encoding="utf-8")):
                if isinstance(item, dict) and item.get("pose_id"):
                    merged[str(item["pose_id"])] = dict(item)
        except Exception:
            pass

    for jp in sorted(pose_dir.rglob("*.json")):
        if jp.name == "pose_index.json" or _is_ignored_pack_file(jp):
            continue
        try:
            data = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict):
            continue
        pid = str(data.get("pose_id") or jp.stem)
        base = merged.get(pid, {})
        base.update(data)
        base["pose_id"] = pid
        if not base.get("slot") and jp.parent != pose_dir:
            base["slot"] = jp.parent.name
        merged[pid] = base

    normalized: list[dict[str, Any]] = []
    slot_counts: Counter[str] = Counter()
    for pid in sorted(merged.keys()):
        item = dict(merged[pid])
        slot = str(item.get("slot") or "FULL_BODY")
        item["slot"] = slot
        cate3 = str(item.get("cate3") or "")
        pm = str(item.get("product_mode") or "").strip()
        if pm not in ("wearable", "object"):
            pm = detect_category_product_mode(cate3, pid)
        item["product_mode"] = pm
        if not (isinstance(item.get("has_back_pose"), bool) and pid.startswith("POSE-")):
            item["has_back_pose"] = detect_has_back_pose(
                str(item.get("head_direction") or ""),
                str(item.get("action_prompt_cn") or ""),
                item,
            )

        slot_dir = pose_dir / slot
        png_path = slot_dir / f"{pid}.png"
        json_path = slot_dir / f"{pid}.json"
        txt_path = slot_dir / f"{pid}.txt"
        if not png_path.is_file() and item.get("wireframe_path"):
            cand_name = Path(str(item["wireframe_path"])).name
            if (slot_dir / cand_name).is_file():
                png_path = slot_dir / cand_name
                json_path = png_path.with_suffix(".json")
                txt_path = png_path.with_suffix(".txt")

        if png_path.is_file():
            item["file_path"] = f"pose_singles/{slot}/{png_path.name}"
            for rm_k in ("wireframe_path", "prompt_json_path", "prompt_txt_path", "relative_path", "image_path"):
                item.pop(rm_k, None)
            save_atomic_json(json_path, item)
            txt_path.unlink(missing_ok=True)
        normalized.append(item)
        slot_counts[slot] += 1

    save_atomic_json(idx_file, normalized)
    return normalized, slot_counts


def _normalize_env_dir(env_dir: Path) -> list[dict[str, Any]]:
    """补齐 env_sheets 下每条 .json 与 env_index.json 的 product_mode 与相对路径。"""
    if not env_dir.is_dir():
        return []

    merged: dict[str, dict[str, Any]] = {}
    idx_file = env_dir / "env_index.json"
    if idx_file.is_file():
        try:
            for item in json.loads(idx_file.read_text(encoding="utf-8")):
                if isinstance(item, dict):
                    key = str(item.get("post_id") or Path(str(item.get("path", ""))).stem.replace("env_", ""))
                    if key:
                        merged[key] = dict(item)
        except Exception:
            pass

    for jp in sorted(env_dir.glob("*.json")):
        if jp.name == "env_index.json" or _is_ignored_pack_file(jp):
            continue
        try:
            data = json.loads(jp.read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict):
            continue
        key = str(data.get("post_id") or jp.stem.replace("env_", ""))
        base = merged.get(key, {})
        base.update(data)
        base["post_id"] = key
        merged[key] = base

    normalized: list[dict[str, Any]] = []
    for key in sorted(merged.keys()):
        item = dict(merged[key])
        cate3 = str(item.get("cate3") or "")
        pm = str(item.get("product_mode") or "").strip()
        if pm not in ("wearable", "object"):
            pm = detect_category_product_mode(cate3, key)
        item["product_mode"] = pm

        if key.startswith("ENV-"):
            base_stem = key
        else:
            base_stem = f"env_{key}"
        png_path = next(
            (env_dir / f"{base_stem}{ext}" for ext in (".jpg", ".jpeg", ".png", ".webp") if (env_dir / f"{base_stem}{ext}").is_file()),
            env_dir / f"{base_stem}.png",
        )
        if not png_path.is_file() and item.get("path"):
            cand_name = Path(str(item["path"])).name
            if (env_dir / cand_name).is_file():
                png_path = env_dir / cand_name
        if png_path.is_file():
            item["file_path"] = f"env_sheets/{png_path.name}"
            for rm_k in ("path", "relative_path", "image_path"):
                item.pop(rm_k, None)
            save_atomic_json(png_path.with_suffix(".json"), item)
            png_path.with_suffix(".txt").unlink(missing_ok=True)
        normalized.append(item)

    save_atomic_json(idx_file, normalized)
    return normalized


def sync_system_assets_pack(out_dir: Path, prefer_root: bool = False) -> dict[str, Any]:
    """整理并同步轨道 A（优先兼容 v6.1.0 中文无类目直铺包，向下兼容 03_system_assets_pack/），补齐元数据与清单。"""
    out_dir = out_dir.expanduser().resolve()
    if dynamic_distiller._is_zh_pack_dir(out_dir):
        p_info = dynamic_distiller._pack_paths(out_dir, is_zh=True)
        mf_read = dynamic_distiller._pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
        if not os.access(out_dir, os.W_OK) and mf_read.is_file():
            manifest = json.loads(mf_read.read_text(encoding="utf-8"))
            return {
                "system_assets_pack": str(out_dir),
                "is_zh": True,
                "manifest": manifest,
            }
        manifest = dynamic_distiller.refresh_v4_manifest(out_dir)
        return {
            "system_assets_pack": str(out_dir),
            "is_zh": True,
            "manifest": manifest,
        }

    pack_dir = out_dir / SYSTEM_PACK_DIRNAME
    pack_dir.mkdir(parents=True, exist_ok=True)

    # 若已处于 v4.x 目录契约（存在 camera_rules.json），直接以 03_system_assets_pack 为唯一真源
    if (pack_dir / "cards" / "camera_rules.json").is_file() and not prefer_root:
        if not os.access(pack_dir, os.W_OK) and (pack_dir / "asset_pack_manifest.json").is_file():
            manifest = json.loads((pack_dir / "asset_pack_manifest.json").read_text(encoding="utf-8"))
            return {
                "system_assets_pack": str(pack_dir),
                "is_zh": False,
                "manifest": manifest,
            }
        sym = out_dir / LEGACY_SYSTEM_PACK_DIRNAME
        if not sym.exists() and not sym.is_symlink():
            try:
                sym.symlink_to(SYSTEM_PACK_DIRNAME)
            except Exception:
                pass
        manifest = dynamic_distiller.refresh_v4_manifest(out_dir)
        return {
            "system_assets_pack": str(pack_dir),
            "is_zh": False,
            "manifest": manifest,
        }

    for sub in ("pose_singles", "env_sheets", "color_harmony", "cards"):
        root_sub = out_dir / sub
        pack_sub = pack_dir / sub
        if prefer_root:
            if root_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
        else:
            if root_sub.is_dir() and not pack_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
            elif pack_sub.is_dir() and not root_sub.is_dir():
                _copy_tree_sync(pack_sub, root_sub, overwrite_newer=True)
            elif root_sub.is_dir() and pack_sub.is_dir():
                _copy_tree_sync(root_sub, pack_sub, overwrite_newer=True)
                _copy_tree_sync(pack_sub, root_sub, overwrite_newer=True)

    # 先规范化 pack_dir，再同步规范化根级目录以保持完全一致且路径各自正确
    poses, slot_counts = _normalize_pose_dir(pack_dir / "pose_singles")
    envs = _normalize_env_dir(pack_dir / "env_sheets")
    if (out_dir / "pose_singles").is_dir():
        _normalize_pose_dir(out_dir / "pose_singles")
    if (out_dir / "env_sheets").is_dir():
        _normalize_env_dir(out_dir / "env_sheets")

    # 同步 cards 内的 file_path 指向各自目录
    for base_d in (pack_dir, out_dir):
        per_p = base_d / "cards" / "persona_cards.json"
        if per_p.is_file():
            try:
                cards = json.loads(per_p.read_text(encoding="utf-8"))
                for c in cards:
                    if isinstance(c, dict) and c.get("image_path"):
                        c["file_path"] = str(base_d / c["image_path"])
                save_atomic_json(per_p, cards)
            except Exception:
                pass
        cam_p = base_d / "cards" / "camera_lighting_cards.json"
        if cam_p.is_file():
            try:
                cards = json.loads(cam_p.read_text(encoding="utf-8"))
                for c in cards:
                    if isinstance(c, dict) and c.get("image_path"):
                        c["file_path"] = str(base_d / c["image_path"])
                save_atomic_json(cam_p, cards)
            except Exception:
                pass
        ch_p = base_d / "color_harmony" / "color_harmony_matrix.json"
        if ch_p.is_file():
            try:
                mat = json.loads(ch_p.read_text(encoding="utf-8"))
                for cid, rule in mat.items():
                    if isinstance(rule, dict) and rule.get("relative_path"):
                        rule["image_path"] = str(base_d / rule["relative_path"])
                save_atomic_json(ch_p, mat)
            except Exception:
                pass

    harmony_path = pack_dir / "color_harmony" / "color_harmony_matrix.json"
    harmony_buckets = 0
    if harmony_path.is_file():
        try:
            harmony_buckets = len(json.loads(harmony_path.read_text(encoding="utf-8")))
        except Exception:
            harmony_buckets = 0

    persona_path = pack_dir / "cards" / "persona_cards.json"
    persona_cnt = 0
    if persona_path.is_file():
        try:
            persona_cnt = len(json.loads(persona_path.read_text(encoding="utf-8")))
        except Exception:
            persona_cnt = 0

    cam_path = pack_dir / "cards" / "camera_lighting_cards.json"
    cam_cnt = 0
    if cam_path.is_file():
        try:
            cam_cnt = len(json.loads(cam_path.read_text(encoding="utf-8")))
        except Exception:
            cam_cnt = 0

    categories = sorted({str(x.get("cate3") or "") for x in (poses + envs) if x.get("cate3")})
    pm_counts = Counter(str(x.get("product_mode") or "wearable") for x in poses)
    zone_counts = Counter(str(x.get("body_zone") or "unknown") for x in poses)
    back_pose_cnt = sum(1 for x in poses if bool(x.get("has_back_pose")))

    manifest = {
        "schema_version": SCHEMA_VERSION,
        "pack_type": SYSTEM_PACK_DIRNAME,
        "generated_at": _utc_now_iso(),
        "source_out_dir": str(out_dir),
        "stats": {
            "pose_count": len(poses),
            "pose_slots": dict(slot_counts),
            "pose_zones": dict(zone_counts),
            "back_pose_count": back_pose_cnt,
            "env_sheet_count": len(envs),
            "color_harmony_buckets": harmony_buckets,
            "persona_cards_count": persona_cnt,
            "camera_lighting_cards_count": cam_cnt,
            "categories": categories,
            "product_modes": dict(pm_counts),
        },
        "files": {
            "pose_index": "pose_singles/pose_index.json",
            "env_index": "env_sheets/env_index.json",
            "color_harmony_matrix": "color_harmony/color_harmony_matrix.json",
            "color_harmony_cards": [f"color_harmony/{k}.png" for k in v4_common.COLOR_HARMONY_V3.keys()],
            "persona_cards": "cards/persona_cards.json",
            "camera_lighting_cards": "cards/camera_lighting_cards.json",
        },
    }
    manifest_path = pack_dir / "asset_pack_manifest.json"
    save_atomic_json(manifest_path, manifest)

    return {
        "system_assets_pack": str(pack_dir),
        "manifest_path": str(manifest_path),
        "manifest": manifest,
    }


def _count_images_in_dir(d: Path) -> int:
    if not d.is_dir():
        return 0
    return sum(1 for p in d.iterdir() if p.is_file() and p.suffix.lower() in IMAGE_EXTS and not _is_ignored_pack_file(p))


def sync_lora_alchemy_pack(out_dir: Path) -> dict[str, Any]:
    """整理并同步轨道 B（lora_alchemy_pack/），兼容从旧 minimax_h3_lora_datasets 迁移。"""
    out_dir = out_dir.expanduser().resolve()
    lora_pack = out_dir / LORA_PACK_DIRNAME
    ootd_dst = lora_pack / "datasets" / "lora_ootd_dataset"
    still_dst = lora_pack / "datasets" / "lora_stilllife_dataset"
    ootd_dst.mkdir(parents=True, exist_ok=True)
    still_dst.mkdir(parents=True, exist_ok=True)

    legacy_root = out_dir / LEGACY_LORA_DIRNAME
    if legacy_root.is_dir():
        legacy_ootd = legacy_root / "lora_ootd_dataset"
        legacy_still = legacy_root / "lora_stilllife_dataset"
        if legacy_ootd.is_dir():
            _copy_tree_sync(legacy_ootd, ootd_dst, overwrite_newer=False)
        if legacy_still.is_dir():
            _copy_tree_sync(legacy_still, still_dst, overwrite_newer=False)

    ootd_cnt = _count_images_in_dir(ootd_dst)
    still_cnt = _count_images_in_dir(still_dst)

    manifest_p = lora_pack / "train_manifest.json"
    if manifest_p.is_file():
        try:
            old_m = json.loads(manifest_p.read_text(encoding="utf-8"))
            old_ds = old_m.get("datasets") or {}
            if (
                int((old_ds.get("ootd") or {}).get("sample_count", -1)) == ootd_cnt
                and int((old_ds.get("stilllife") or {}).get("sample_count", -1)) == still_cnt
            ):
                return {
                    "lora_alchemy_pack": str(lora_pack),
                    "ootd_samples": ootd_cnt,
                    "stilllife_samples": still_cnt,
                    "manifest_path": str(manifest_p),
                    "manifest": old_m,
                }
        except Exception:
            pass

    rejected_ocr = 0
    trial_sum_p = out_dir / "trial_summary.json"
    if trial_sum_p.is_file():
        try:
            ts = json.loads(trial_sum_p.read_text(encoding="utf-8"))
            rejected_ocr = int((ts.get("lora_prep") or {}).get("rejected_by_accurate_ocr", 0))
        except Exception:
            rejected_ocr = 0

    manifest = build_lora_configs_and_docs(lora_pack, ootd_cnt, still_cnt, rejected_ocr)
    return {
        "lora_alchemy_pack": str(lora_pack),
        "ootd_samples": ootd_cnt,
        "stilllife_samples": still_cnt,
        "manifest_path": str(lora_pack / "train_manifest.json"),
        "manifest": manifest,
    }


def cmd_export_system_zip(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    sync_res = sync_system_assets_pack(out_dir, prefer_root=False)
    pack_dir = Path(sync_res["system_assets_pack"])
    is_zh = bool(sync_res.get("is_zh"))
    zip_path = Path(args.output).expanduser().resolve() if getattr(args, "output", None) else (out_dir / DEFAULT_SYSTEM_ZIP_NAME)
    zip_path.parent.mkdir(parents=True, exist_ok=True)

    tmp_zip = zip_path.with_suffix(".zip.tmp")
    file_count = 0
    with zipfile.ZipFile(tmp_zip, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        if is_zh:
            zh_targets = [
                pack_dir / dynamic_distiller.ZH_POSE_DIRNAME,
                pack_dir / dynamic_distiller.ZH_ENV_DIRNAME,
                pack_dir / dynamic_distiller.ZH_COLOR_DIRNAME,
                pack_dir / dynamic_distiller.ZH_CARDS_DIRNAME,
            ]
            p_info = dynamic_distiller._pack_paths(pack_dir, is_zh=True)
            mf_p = dynamic_distiller._pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
            if mf_p.is_file() and mf_p.parent == pack_dir:
                zf.write(mf_p, arcname=dynamic_distiller.ZH_MANIFEST_FILE)
                file_count += 1
            for sub in zh_targets:
                if not sub.is_dir():
                    continue
                for item in sorted(sub.rglob("*")):
                    if item.is_dir() or _is_ignored_pack_file(item):
                        continue
                    arcname = item.relative_to(pack_dir)
                    zf.write(item, arcname=arcname.as_posix())
                    file_count += 1
        else:
            for item in sorted(pack_dir.rglob("*")):
                if item.is_dir() or _is_ignored_pack_file(item):
                    continue
                arcname = Path(SYSTEM_PACK_DIRNAME) / item.relative_to(pack_dir)
                zf.write(item, arcname=arcname.as_posix())
                file_count += 1
    tmp_zip.replace(zip_path)

    return {
        "status": "ok",
        "system_assets_pack": str(pack_dir),
        "zip_path": str(zip_path),
        "zip_size_bytes": zip_path.stat().st_size,
        "file_count": file_count,
        "stats": sync_res["manifest"]["stats"],
    }


def cmd_export_lora_tar(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    sync_res = sync_lora_alchemy_pack(out_dir)
    lora_pack = Path(sync_res["lora_alchemy_pack"])
    if sync_res["ootd_samples"] == 0 and sync_res["stilllife_samples"] == 0:
        raise RuntimeError(f"未在 {lora_pack} 或 {out_dir / LEGACY_LORA_DIRNAME} 找到 LoRA 训练样本，请先运行 prepare-lora")

    tar_path = Path(args.output).expanduser().resolve() if getattr(args, "output", None) else (out_dir / DEFAULT_LORA_TAR_NAME)
    tar_path.parent.mkdir(parents=True, exist_ok=True)

    tmp_tar = tar_path.with_suffix(".gz.tmp")
    file_count = 0
    with tarfile.open(tmp_tar, "w:gz") as tf:
        for item in sorted(lora_pack.rglob("*")):
            if _is_ignored_pack_file(item):
                continue
            if item.is_dir():
                continue
            arcname = Path(LORA_PACK_DIRNAME) / item.relative_to(lora_pack)
            tf.add(item, arcname=arcname.as_posix(), recursive=False)
            file_count += 1
    tmp_tar.replace(tar_path)

    return {
        "status": "ok",
        "lora_alchemy_pack": str(lora_pack),
        "tar_path": str(tar_path),
        "tar_size_bytes": tar_path.stat().st_size,
        "file_count": file_count,
        "ootd_samples": sync_res["ootd_samples"],
        "stilllife_samples": sync_res["stilllife_samples"],
    }


def _login_beike_system(
    server: str,
    username: str,
    password: str,
    login_path: str = "/api/login/account",
    timeout: int = 30,
) -> tuple[str | None, str | None]:
    """向贝壳平台发送登录请求换取 Bearer Token（严禁打印明文密码或 Token）。"""
    base = server.rstrip("/")
    candidate_paths = [login_path]
    for fallback in ("/api/login/account", "/api/auth/login/password"):
        if fallback not in candidate_paths:
            candidate_paths.append(fallback)

    payload = json.dumps({"username": username, "password": password}, ensure_ascii=False).encode("utf-8")
    last_err = ""
    for lp in candidate_paths:
        url = f"{base}{lp}"
        req = urllib.request.Request(
            url,
            data=payload,
            headers={"Content-Type": "application/json", "Accept": "application/json"},
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                raw = resp.read().decode("utf-8", errors="replace")
                cookie = resp.headers.get("Set-Cookie")
                data = json.loads(raw) if raw.strip() else {}
                tok = (
                    data.get("token")
                    or data.get("access_token")
                    or (data.get("data") or {}).get("token")
                    or (data.get("data") or {}).get("access_token")
                )
                if tok or cookie:
                    return (str(tok) if tok else None), cookie
        except urllib.error.HTTPError as e:
            last_err = f"HTTP {e.code} on {lp}"
            if e.code == 404:
                continue
            raise RuntimeError(f"贝壳平台登录失败 ({last_err})") from e
        except Exception as e:
            last_err = f"{type(e).__name__} on {lp}"
            continue
    raise RuntimeError(f"贝壳平台登录未能获取有效凭证 ({last_err or 'no token returned'})")


def cmd_push_to_system(args: argparse.Namespace) -> dict[str, Any]:
    out_dir = Path(args.out_dir).expanduser().resolve()
    if not out_dir.is_dir():
        raise FileNotFoundError(f"资产库目录不存在: {out_dir}")

    server = str(args.server).strip().rstrip("/")
    mode = str(getattr(args, "mode", "zip") or "zip").lower()
    timeout = int(getattr(args, "timeout", 120) or 120)

    token = getattr(args, "token", None) or os.environ.get("BEIKE_API_TOKEN", "").strip() or None
    cookie_header: str | None = None
    username = getattr(args, "username", None) or os.environ.get("BEIKE_USERNAME", "").strip() or None
    password = getattr(args, "password", None) or os.environ.get("BEIKE_PASSWORD", "").strip() or None

    if not token and username and password:
        login_path = getattr(args, "login_path", "/api/login/account") or "/api/login/account"
        token, cookie_header = _login_beike_system(server, username, password, login_path=login_path, timeout=min(timeout, 30))

    headers: dict[str, str] = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if cookie_header:
        headers["Cookie"] = cookie_header.split(";", 1)[0]

    endpoint = f"{server}/api/jd/graphic/visual-assets/import-bundle"
    if mode == "zip":
        zip_path = Path(args.zip_path).expanduser().resolve() if getattr(args, "zip_path", None) else (out_dir / DEFAULT_SYSTEM_ZIP_NAME)
        if getattr(args, "rebuild", False) or not zip_path.is_file():
            exp_ns = argparse.Namespace(out_dir=str(out_dir), output=str(zip_path))
            cmd_export_system_zip(exp_ns)
        try:
            raw_resp = post_multipart_bytes(endpoint, {}, [("file", zip_path)], timeout=timeout, headers=headers)
        except urllib.error.HTTPError as e:
            err_body = e.read().decode("utf-8", errors="replace")[:500]
            raise RuntimeError(f"推送资产包到贝壳平台失败: HTTP {e.code} - {err_body}") from e
        source_ref = str(zip_path)
    elif mode == "local":
        sync_system_assets_pack(out_dir, prefer_root=False)
        payload_obj: dict[str, Any] = {"localDir": str(out_dir)}
        if getattr(args, "replace_all", False):
            payload_obj["replaceAll"] = True
        body = json.dumps(payload_obj, ensure_ascii=False).encode("utf-8")
        req_headers = dict(headers)
        req_headers["Content-Type"] = "application/json"
        req = urllib.request.Request(endpoint, data=body, headers=req_headers, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                raw_resp = resp.read()
        except urllib.error.HTTPError as e:
            err_body = e.read().decode("utf-8", errors="replace")[:500]
            raise RuntimeError(f"推送本地目录到贝壳平台失败: HTTP {e.code} - {err_body}") from e
        source_ref = str(out_dir)
    else:
        raise ValueError(f"不支持的推送模式 mode={mode}，仅支持 zip 或 local")

    resp_text = raw_resp.decode("utf-8", errors="replace")
    try:
        parsed_resp = json.loads(resp_text) if resp_text.strip() else {}
    except Exception:
        parsed_resp = {"raw_text": resp_text[:500]}

    return {
        "status": "ok",
        "mode": mode,
        "endpoint": endpoint,
        "source": source_ref,
        "authenticated": bool(token or cookie_header),
        "response": parsed_resp,
    }


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description=f"京东种草实拍清洗、全量动态提炼与双轨资产炼丹工具 v{SCHEMA_VERSION}")
    sub = p.add_subparsers(dest="cmd", required=True)

    def add_common_clean_args(sp: argparse.ArgumentParser) -> None:
        sp.add_argument("--raw-root", default="/Volumes/H/运动户外", help="只读原始采集图库目录")
        sp.add_argument("--out-dir", required=True, help="新建独立资产输出目录（绝不可与 raw-root 相同）")
        sp.add_argument("--index-db", default=None, help="结算单 SQLite 索引库")
        sp.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
        sp.add_argument("--limit", type=int, default=0, help="试跑或分批处理总作品上限（0=不限）")
        sp.add_argument("--per-category-limit", type=int, default=0, help="每个三级类目独立抽样上限（如100=11类目共约1100条，0=不限）")

    sp1 = sub.add_parser("calibrate-and-clean", help="先优质定标尺，再普通淘金与归因")
    add_common_clean_args(sp1)

    sp3 = sub.add_parser("prepare-lora", help="v5.2 导出零文字无 EXIF 的 MiniMax-H3/Flux 独立炼丹包（轨道 B，直连精品池/预筛缓存）")
    sp3.add_argument("--out-dir", required=True, help="炼丹包输出根目录（生成 <out-dir>/lora_alchemy_pack）")
    sp3.add_argument("--input-dir", default=None, help="源素材/精品池目录（如 /Volumes/H/运动户外_精品池/在产类目）")
    sp3.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
    sp3.add_argument("--arch", choices=["minimax_h3", "flux", "all"], default="minimax_h3", help="目标基础模型架构（默认 minimax_h3）")
    sp3.add_argument("--resolution", type=int, default=1024, help="训练主分辨率基准（默认 1024，开启 768/1024 3:4 分桶）")
    sp3.add_argument("--max-ootd", type=int, default=200, help="OOTD 人像穿搭训练样本上限（默认 200，0=不限）")
    sp3.add_argument("--max-stilllife", type=int, default=100, help="平铺与局部静物训练样本上限（默认 100，0=不限）")
    sp3.add_argument("--refetch-original", action="store_true", help="向后兼容占位参数")
    sp3.add_argument("--check-stilllife-vlm", dest="check_stilllife_vlm", action="store_true", default=False, help="可选启用在线 VLM 复核（默认走零成本高精度 OCR）")
    sp3.add_argument("--no-check-stilllife-vlm", dest="check_stilllife_vlm", action="store_false", help="关闭静物 VLM 复核（仅用高精度 OCR 拦截）")
    sp3.add_argument("--minimax-url", default=None)

    sp5 = sub.add_parser("export-system-zip", help="整理并打包轨道A 03_system_assets_pack/ 为 jd_visual_assets_bundle.zip")
    sp5.add_argument("--out-dir", required=True, help="资产库根目录")
    sp5.add_argument("--output", default=None, help="输出 zip 路径（默认 <out-dir>/jd_visual_assets_bundle.zip）")

    sp6 = sub.add_parser("push-to-system", help="推送轨道A视觉资产包到贝壳平台 /api/jd/graphic/visual-assets/import-bundle")
    sp6.add_argument("--out-dir", required=True, help="资产库根目录")
    sp6.add_argument("--server", default="http://127.0.0.1:8080", help="贝壳平台服务基地址")
    sp6.add_argument("--mode", choices=["zip", "local"], default="zip", help="zip=上传打包zip(字段file); local=发送JSON localDir")
    sp6.add_argument("--zip-path", default=None, help="可选自定义 zip 文件路径（mode=zip 时使用）")
    sp6.add_argument("--rebuild", action="store_true", help="mode=zip 时强制重新整理并打包 zip")
    sp6.add_argument("--token", default=None, help="可选 Bearer Token（也可通过 BEIKE_API_TOKEN 环境变量提供）")
    sp6.add_argument("--username", default=None, help="可选登录用户名（也可通过 BEIKE_USERNAME 环境变量提供）")
    sp6.add_argument("--password", default=None, help="可选登录密码（也可通过 BEIKE_PASSWORD 环境变量提供）")
    sp6.add_argument("--login-path", default="/api/login/account", help="登录换取 Token 的接口路径")
    sp6.add_argument("--timeout", type=int, default=120, help="HTTP 请求超时时间（秒）")
    sp6.add_argument("--replace-all", action="store_true", help="导入前先清空旧版视觉资产记录与托管文件（mode=local 时生效）")

    sp7 = sub.add_parser("export-lora-tar", help="整理并打包轨道B lora_alchemy_pack/ 为 lora_alchemy_pack.tar.gz")
    sp7.add_argument("--out-dir", required=True, help="资产库根目录")
    sp7.add_argument("--output", default=None, help="输出 tar.gz 路径（默认 <out-dir>/lora_alchemy_pack.tar.gz）")

    sp15 = sub.add_parser("move-system-cats", help="按系统 jd_sku_pool 在产三级类目，从优质/普通各均衡物理移出并直接合并至单一类目文件夹")
    sp15.add_argument("--raw-root", default="/Volumes/H/运动户外", help="原始采集根目录")
    sp15.add_argument("--dest-dir", default="/Volumes/H/运动户外_待清洗素材_400套", help="移库目标新文件夹")
    sp15.add_argument("--db-path", default="/Users/huayuzulin/Downloads/贝壳AIGC内容管理平台/backend/data/novel.db", help="系统 SQLite 数据库路径")
    sp15.add_argument("--per-tier-quota", type=int, default=200, help="每个档位（如优质、普通）移出的目标套数")
    sp15.add_argument("--tiers", default="优质,普通", help="逗号分隔的移库档位")

    sp15b = sub.add_parser("merge-tiers", help="将已分档的 优质/普通 待清洗素材合并至单一类目目录，并可选迁移已有蒸馏缓存")
    sp15b.add_argument("--input-dir", required=True, help="待合并素材目录（如 /Volumes/H/运动户外_待清洗素材_400套）")
    sp15b.add_argument("--tiers", default="优质,普通", help="逗号分隔的待合并档位目录名（按优先级顺序）")
    sp15b.add_argument("--out-dir", default="", help="可选动态资产输出根目录；若提供则在合并前自动按内容哈希迁移 .distill_cache")
    sp15b.add_argument("--force-large-pool", action="store_true", help="允许合并超过 1000 套帖子的目录（默认拦截以防误操作母库）")

    sp16 = sub.add_parser("distill-dynamic", help="v5.2 全量实拍素材动态清洗引擎：#181818 BJD 线稿与同质空镜（极简语义 JSON，无冗余 .txt）")
    sp16.add_argument("--input-dir", required=True, help="待清洗实拍素材目录（如 /Volumes/H/运动户外_待清洗素材_400套）")
    sp16.add_argument("--out-dir", required=True, help="视觉资产包输出根目录")
    sp16.add_argument("--curated-jsonl", default=None, help="可选已有 calibrate-and-clean 输出的 curated_pool.jsonl")
    sp16.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤（如 冲锋衣裤），支持分批增量清洗")
    sp16.add_argument("--h3-url", default="http://127.0.0.1:6006", help="远程 PRO 6000 / 5090 fast_vision_pro6000 地址")
    sp16.add_argument("--co-edit-url", default="", help="可选本地/商业图像编辑桥地址，如 http://127.0.0.1:16008，与 5090 协同加速")
    sp16.add_argument("--h3-concurrency", type=int, default=7, help="5090/PRO6000 单卡最大并发槽位数")
    sp16.add_argument("--co-concurrency", type=int, default=50, help="Comfly 网关桥最大并发槽位数")
    sp16.add_argument("--vlm-url", default="http://127.0.0.1:6006", help="VLM 网关或 PRO 6000 常驻 Qwen3-VL 地址")
    sp16.add_argument("--max-poses", type=int, default=0, help="最大提取线稿数量，0 表示不限（每张合格图 1 张）")
    sp16.add_argument("--max-scene-posts", type=int, default=0, help="最大提取空镜帖数，0 表示不限（全部帖整套全视角）")
    sp16.add_argument("--max-personas", type=int, default=0, help="最大提炼纯文本人设数，0 表示不限")
    sp16.add_argument("--max-color-clusters", type=int, default=0, help="最大动态色系簇数量，0 表示不限")
    sp16.add_argument("--pose-dedup-threshold", type=float, default=0.0, help="动作姿态去重距离阈值，0 表示不去重（默认每张合格图 1 张线稿）")
    sp16.add_argument("--concurrency", type=int, default=8, help="GPU 并发请求数")
    sp16.add_argument("--step", choices=["all", "scan", "gen", "analyze", "poses", "scenes", "personas", "colors", "rules", "validate"], default="all", help="执行阶段（推荐两阶段加速：--step gen 先纯生图 ➔ --step analyze 集中微批 VLM 精校 JSON）")
    sp16.add_argument("--scan-preset", choices=["auto", "full", "curated", "core"], default="auto", help="预筛扫描缓存档位：auto/full(全量), curated(每类目Top配额), core(在产核心类目)")
    sp16.add_argument("--dry-run", action="store_true", help="仅运行扫描、去重、聚类、契约校验与占位图生成（不调用 GPU）")
    sp16.add_argument("--keep-image-cache", action="store_true", help="step=all 验收通过后保留 .distill_cache 重复中间大图（默认自动清理省空间，始终保留 JSON 缓存）")
    sp16.add_argument("--repair-broken", action="store_true", help="保留完整成品并自动检测缺线动作/坏空镜，调用 GPU 仅重绘修复不合格资产")
    sp16.add_argument("--defer-vlm", action="store_true", help="先高速纯生图（跳过生成期全部实时 VLM 调用消除锁争抢），再由 --step analyze（或 --step all --defer-vlm 自动串联）集中微批分析写 JSON")
    sp16.add_argument("--verify-scenes-vlm", dest="verify_scenes_vlm", action="store_true", default=True, help="配合 --step analyze 或 --defer-vlm：对已生成的空镜执行批量 VLM 语义复检并剔除残影坏图（默认开启）")
    sp16.add_argument("--no-verify-scenes-vlm", dest="verify_scenes_vlm", action="store_false", help="显式关闭分析阶段的空镜批量 VLM 复检")
    sp16.add_argument("--no-refresh-colors", action="store_true", help="analyze 阶段跳过渲染色卡 PNG（适用于云端 Linux 分片只出线稿/空镜/JSON，拉回 macOS 后统一渲染 PingFang SC 色卡）")

    sp16b = sub.add_parser("prescreen", help="v4.9 本机 Apple Vision 零 GPU 多核断点预筛（支持三风格分流、纯景/废片清删与骨骼去重配额缓存）")
    sp16b.add_argument("--input-dir", required=True, help="待预筛实拍素材根目录（如 /Volumes/H/运动户外/待清洗 或 400套）")
    sp16b.add_argument("--out-dir", required=True, help="预筛报告与缓存输出目录（如 /Volumes/H/运动户外_全库预筛_25w）")
    sp16b.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤，支持新类目增量预筛并自动合并断点缓存")
    sp16b.add_argument("--db-path", default="/Users/huayuzulin/Downloads/贝壳AIGC内容管理平台/backend/data/novel.db", help="可选贝壳 SQLite 数据库路径（自动优先在产核心类目，不存在时自动忽略）")
    sp16b.add_argument("--dedup-threshold", type=float, default=0.18, help="骨骼姿态去重阈值（默认 0.18，约保留高多样性不重样姿态）")
    sp16b.add_argument("--max-poses-per-cat", type=int, default=40, help="curated 配额池每类目保留的不重样动作上限（默认 40）")
    sp16b.add_argument("--max-flatlays-per-cat", type=int, default=15, help="curated 配额池每类目保留的去重平铺摆拍上限（默认 15）")
    sp16b.add_argument("--max-scene-posts-per-cat", type=int, default=15, help="curated 配额池每类目保留的多视角空镜帖上限（默认 15）")
    sp16b.add_argument("--min-env-views", type=int, default=4, help="合格空镜帖最少视角数（默认 4）")
    sp16b.add_argument("--min-side", type=int, default=600, help="最短边像素下限（默认 600）")
    sp16b.add_argument("--io-workers", type=int, default=8, help="并发 I/O 与拼图检测线程数（默认 8）")
    sp16b.add_argument("--vision-workers", type=int, default=6, help="并发 Apple Vision 探针批处理进程数（默认 6）")
    sp16b.add_argument("--only-filtered-in-summary", action="store_true", help="汇总报告仅统计本次 --categories 过滤类目，不并入历史已缓存其余类目")
    sp16b.add_argument("--force-rescan", action="store_true", help="忽略已有类目断点缓存并强制重扫")
    sp16b.add_argument("--delete-waste", action="store_true", help="物理永久删除被筛除的废片文件（含非3:4、拼图、海报参数表、白底、纯面料微距及无人无商品纯景图）")

    sp16c = sub.add_parser("move-curated", help="将 prescreen 选出的精品配额原图移出至独立文件夹，并按在产类目/剩余类目拆分")
    sp16c.add_argument("--prescreen-dir", required=True, help="预筛结果目录（如 /Volumes/H/运动户外_全库预筛_25w）")
    sp16c.add_argument("--dest-dir", required=True, help="精品池独立输出根目录（如 /Volumes/H/运动户外_精品池）")
    sp16c.add_argument("--db-path", default="/Users/huayuzulin/Downloads/贝壳AIGC内容管理平台/backend/data/novel.db", help="可选贝壳 SQLite 数据库路径")
    sp16c.add_argument("--core-subdir", default="在产类目", help="在产核心类目子目录名（默认 在产类目）")
    sp16c.add_argument("--rest-subdir", default="剩余类目", help="其余类目子目录名（默认 剩余类目）")

    sp17 = sub.add_parser("validate-dynamic", help="v5.1 校验动态清洗产出的 03_system_assets_pack/（兼容 prompt_only 纯文本人设、4 维动作语义、空镜 dhash/green_foliage_ratio 与零冗余 .txt 门禁）")
    sp17.add_argument("--out-dir", default=None, help="资产库根目录")
    sp17.add_argument("--pack-dir", default=None, help="可选：直接指定 03_system_assets_pack 目录")

    sp18 = sub.add_parser("reorganize-env-groups", help="对已产出的 env_sheets 执行同质子簇拆组与 >= 4 张净度重整")
    sp18.add_argument("--out-dir", required=True, help="资产库根目录")
    sp18.add_argument("--min-views", type=int, default=4, help="每组最少保留的同质视角数（默认 4）")

    sp19 = sub.add_parser("audit-pack", help="v5.1 并发执行像素纯度 + VLM 语义双层全景体检（支持 --purge-bad 一键清坏图与缓存）")
    sp19.add_argument("--out-dir", required=True, help="资产库根目录")
    sp19.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
    sp19.add_argument("--vlm-url", default="http://127.0.0.1:16008", help="本地 VLM 网关桥地址")
    sp19.add_argument("--concurrency", type=int, default=12, help="并发复检线程数")
    sp19.add_argument("--purge-bad", action="store_true", help="自动清理不合格资产文件、索引条目及对应缓存 PNG")

    sp20 = sub.add_parser("upgrade-pack", help="v5.0 将已有 03_system_assets_pack 原地升级为零溯源极简 JSON 契约并清除 PNG 元数据/备份目录")
    sp20.add_argument("--out-dir", required=True, help="资产库根目录（含 03_system_assets_pack）")

    sp21 = sub.add_parser("normalize-wireframes", help="v5.2 对 03_system_assets_pack 全部动作/平铺线稿执行统一 #181818 BJD 画风归一化、防断线与双人裁切修复")
    sp21.add_argument("--out-dir", required=True, help="资产库根目录（含 03_system_assets_pack）")
    sp21.add_argument("--concurrency", type=int, default=8, help="并发归一化线程数（默认 8）")

    sp22 = sub.add_parser("compact-pack", help="v5.4 零画质损失减存储：线稿 4:4:4 q=95 JPG + 空镜 4:4:4 q=96 JPG + 清理 .distill_cache 图片副本与旧 zip")
    sp22.add_argument("--out-dir", required=True, help="资产库根目录（含 03_system_assets_pack）")
    sp22.add_argument("--prune-cache", dest="prune_cache", action="store_true", default=True, help="清理 .distill_cache 重复图片副本（默认开启，完整保留 JSON）")
    sp22.add_argument("--keep-cache", dest="prune_cache", action="store_false", help="保留 .distill_cache 图片副本")
    sp22.add_argument("--remove-zip", action="store_true", help="同时删除冗余 jd_visual_assets_bundle.zip（使用 local 直推模式时无需保留）")
    sp22.add_argument("--concurrency", type=int, default=8, help="并发压缩线程数（默认 8）")

    sp23 = sub.add_parser("restore-poses-jpg", help="v5.4 从细腻原版只读备份一对一恢复 pose_singles 精细线条并全量转存无 EXIF 4:4:4 JPG")
    sp23.add_argument("--out-dir", required=True, help="资产库根目录（含 03_system_assets_pack）")
    sp23.add_argument("--backup-pose-dir", default="/Users/huayuzulin/Downloads/贝壳AIGC内容管理平台/backend/data/uploads/jd_visual_assets/pose_single", help="可选细腻原版只读备份目录")
    sp23.add_argument("--quality", type=int, default=95, help="JPEG 编码质量（默认 95，subsampling=0）")
    sp23.add_argument("--concurrency", type=int, default=8, help="并发处理线程数（默认 8）")

    sp24 = sub.add_parser("reorganize-pack", help="v7.0 将历史资产包净化并迁移重组为 场景/{室内,室外}/... 与 动作/{通用素体,手部特写,静物构图} 标准结构")
    sp24.add_argument("--src-dir", required=True, help="原资产库根目录")
    sp24.add_argument("--dst-dir", required=True, help="目标新资产库根目录（如 /Volumes/H/种草图文资产库）")
    sp24.add_argument("--purge-env-after", default="", help="可选清理该时间之后（YYYY-MM-DD HH:MM:SS）生成的空镜文件")
    sp24.add_argument("--keep-unindexed", action="store_true", help="保留未入索引的孤儿图片")
    sp24.add_argument("--keep-catless-still", action="store_true", help="保留无 cat_l3 的旧静物线稿")

    sp25 = sub.add_parser("sync-pack", help="v7.0 日常维护一键同步：在 Finder 删图或跨子目录拖拽后重整 规则/*.json 并校验")
    sp25.add_argument("--out-dir", required=True, help="资产库根目录（如 /Volumes/H/种草图文资产库）")

    sp26 = sub.add_parser("merge-packs", help="v6.3 将多台云显卡并行的分片中文资产包无损顺延合并至主资产库（SHA-256 幂等去重 + 本机 PingFang SC 色卡渲染）")
    sp26.add_argument("--target-dir", required=True, help="目标主资产库根目录（如 /Volumes/H/运动户外_精品资产库）")
    sp26.add_argument("--shard-dirs", required=True, help="逗号分隔的分片资产包路径列表")
    sp26.add_argument("--cleanup-shards", action="store_true", help="合并校验 PASS 后自动删除分片暂存目录")
    return p


def _normalize_engine_args(args: argparse.Namespace) -> None:
    base = getattr(args, "engine", None) or "minimax"
    if getattr(args, "pose_engine", None) is None:
        args.pose_engine = base
    if getattr(args, "env_engine", None) is None:
        args.env_engine = base
    base_res = getattr(args, "resolution", None) or "2k"
    if getattr(args, "pose_resolution", None) is None:
        args.pose_resolution = base_res
    if getattr(args, "env_resolution", None) is None:
        args.env_resolution = base_res


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    _normalize_engine_args(args)
    if args.cmd == "calibrate-and-clean":
        res = cmd_calibrate_and_clean(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "prepare-lora":
        res = cmd_prepare_lora(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "export-system-zip":
        res = cmd_export_system_zip(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "push-to-system":
        res = cmd_push_to_system(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "export-lora-tar":
        res = cmd_export_lora_tar(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "move-system-cats":
        tiers_tuple = tuple(t.strip() for t in str(args.tiers).split(",") if t.strip())
        res = v4_common.move_posts_by_system_categories(
            raw_root=Path(args.raw_root),
            dest_root=Path(args.dest_dir),
            db_path=Path(args.db_path),
            per_tier_quota=int(args.per_tier_quota),
            tiers=tiers_tuple,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "merge-tiers":
        tiers_tuple = tuple(t.strip() for t in str(args.tiers).split(",") if t.strip())
        in_dir = Path(args.input_dir).expanduser().resolve()
        out_dir_opt = Path(args.out_dir).expanduser().resolve() if str(getattr(args, "out_dir", "") or "").strip() else None
        cache_mig: dict[str, Any] = {}
        if out_dir_opt is not None and (out_dir_opt / ".distill_cache").is_dir():
            cache_mig = dynamic_distiller.migrate_distill_cache_to_content_sha(
                out_dir_opt / ".distill_cache",
                in_dir,
            )
        merge_res = v4_common.merge_pool_tiers_by_category(
            pool_root=in_dir,
            tiers=tiers_tuple,
            force_large_pool=bool(getattr(args, "force_large_pool", False)),
        )
        # 不把海量 file_mappings 打进终端，只保留条数
        file_map_cnt = len(merge_res.pop("file_mappings", []))
        merge_res["file_mappings_count"] = file_map_cnt
        if cache_mig:
            merge_res["cache_migration"] = cache_mig
        print(json.dumps(merge_res, ensure_ascii=False, indent=2))
    elif args.cmd == "prescreen":
        cat_filter = (
            [c.strip() for c in str(args.categories).split(",") if c.strip()]
            if getattr(args, "categories", None)
            else None
        )
        res = corpus_prescreener.run_corpus_prescreen(
            input_dir=Path(args.input_dir),
            out_dir=Path(args.out_dir),
            categories=cat_filter,
            db_path=Path(args.db_path) if getattr(args, "db_path", None) else None,
            dedup_threshold=float(args.dedup_threshold),
            max_poses_per_cat=int(args.max_poses_per_cat),
            max_flatlays_per_cat=int(getattr(args, "max_flatlays_per_cat", 15)),
            max_scene_posts_per_cat=int(args.max_scene_posts_per_cat),
            min_env_views=int(args.min_env_views),
            min_side=int(args.min_side),
            io_workers=int(args.io_workers),
            vision_workers=int(args.vision_workers),
            only_filtered_in_summary=bool(getattr(args, "only_filtered_in_summary", False)),
            force_rescan=bool(getattr(args, "force_rescan", False)),
            delete_waste=bool(getattr(args, "delete_waste", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "move-curated":
        res = corpus_prescreener.move_curated_pool_split(
            prescreen_dir=Path(args.prescreen_dir),
            dest_dir=Path(args.dest_dir),
            db_path=Path(args.db_path) if getattr(args, "db_path", None) else None,
            core_subdir=str(getattr(args, "core_subdir", "在产类目") or "在产类目"),
            rest_subdir=str(getattr(args, "rest_subdir", "剩余类目") or "剩余类目"),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "distill-dynamic":
        cat_filter = (
            [c.strip() for c in str(args.categories).split(",") if c.strip()]
            if getattr(args, "categories", None)
            else None
        )
        res = dynamic_distiller.run_dynamic_distill(
            input_dir=Path(args.input_dir),
            out_dir=Path(args.out_dir),
            curated_jsonl=Path(args.curated_jsonl) if args.curated_jsonl else None,
            categories=cat_filter,
            h3_url=args.h3_url,
            co_edit_url=str(getattr(args, "co_edit_url", "") or ""),
            h3_concurrency=int(getattr(args, "h3_concurrency", 7) or 7),
            co_concurrency=int(getattr(args, "co_concurrency", 50) or 50),
            vlm_bridge_url=args.vlm_url,
            max_poses=int(args.max_poses),
            max_scene_posts=int(args.max_scene_posts),
            max_personas=int(args.max_personas),
            max_color_clusters=int(args.max_color_clusters),
            pose_dedup_threshold=float(args.pose_dedup_threshold),
            concurrency=int(args.concurrency),
            step=args.step,
            dry_run=bool(args.dry_run),
            scan_preset=str(getattr(args, "scan_preset", "auto") or "auto"),
            keep_image_cache=bool(getattr(args, "keep_image_cache", False)),
            repair_broken=bool(getattr(args, "repair_broken", False)),
            defer_vlm=bool(getattr(args, "defer_vlm", False)),
            verify_scenes_vlm=bool(getattr(args, "verify_scenes_vlm", False)),
            skip_colors=bool(getattr(args, "no_refresh_colors", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "validate-dynamic":
        raw_target = getattr(args, "pack_dir", None) or getattr(args, "out_dir", None)
        if not raw_target:
            raise ValueError("必须提供 --out-dir 或 --pack-dir")
        res = dynamic_distiller.validate_dynamic_pack(Path(raw_target).expanduser().resolve())
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res["status"] != "PASS":
            return 1
    elif args.cmd == "reorganize-env-groups":
        res = dynamic_distiller.reorganize_existing_env_groups(
            Path(args.out_dir).expanduser().resolve(),
            min_group_views=int(getattr(args, "min_views", 4) or 4),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "audit-pack":
        cat_filter = (
            [c.strip() for c in str(args.categories).split(",") if c.strip()]
            if getattr(args, "categories", None)
            else None
        )
        res = dynamic_distiller.audit_dynamic_pack(
            Path(args.out_dir).expanduser().resolve(),
            vlm_url=str(getattr(args, "vlm_url", "http://127.0.0.1:16008") or ""),
            categories=cat_filter,
            concurrency=int(getattr(args, "concurrency", 12) or 12),
            purge_bad=bool(getattr(args, "purge_bad", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if (res.get("pose_failed", 0) > 0 or res.get("env_failed", 0) > 0) and not res.get("purged_bad"):
            return 1
    elif args.cmd == "upgrade-pack":
        res = dynamic_distiller.upgrade_pack_to_v5(Path(args.out_dir).expanduser().resolve())
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "normalize-wireframes":
        res = dynamic_distiller.normalize_pack_wireframes(
            Path(args.out_dir).expanduser().resolve(),
            concurrency=int(getattr(args, "concurrency", 8) or 8),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "compact-pack":
        res = dynamic_distiller.compact_dynamic_pack(
            Path(args.out_dir).expanduser().resolve(),
            prune_cache=bool(getattr(args, "prune_cache", True)),
            remove_bundle_zip=bool(getattr(args, "remove_zip", False)),
            concurrency=int(getattr(args, "concurrency", 8) or 8),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "restore-poses-jpg":
        bk_raw = str(getattr(args, "backup_pose_dir", "") or "").strip()
        res = dynamic_distiller.restore_poses_from_backup_to_jpeg(
            Path(args.out_dir).expanduser().resolve(),
            backup_pose_dir=(Path(bk_raw) if bk_raw else None),
            quality=int(getattr(args, "quality", 95) or 95),
            concurrency=int(getattr(args, "concurrency", 8) or 8),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "reorganize-pack":
        res = dynamic_distiller.reorganize_pack_v7(
            Path(args.src_dir).expanduser().resolve(),
            Path(args.dst_dir).expanduser().resolve(),
            purge_env_after_iso=str(getattr(args, "purge_env_after", "") or ""),
            purge_unindexed=not bool(getattr(args, "keep_unindexed", False)),
            purge_catless_still_poses=not bool(getattr(args, "keep_catless_still", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "sync-pack":
        res = dynamic_distiller.sync_pack_from_disk(Path(args.out_dir).expanduser().resolve())
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "merge-packs":
        shards = [Path(s.strip()).expanduser().resolve() for s in str(args.shard_dirs).split(",") if s.strip()]
        res = dynamic_distiller.merge_dynamic_packs(
            target_dir=Path(args.target_dir).expanduser().resolve(),
            shard_dirs=shards,
            cleanup_shards=bool(getattr(args, "cleanup_shards", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
