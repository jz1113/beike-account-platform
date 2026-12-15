#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.10"
# dependencies = [
#   "pillow>=10.0.0",
# ]
# ///
"""
物品多视图（16:9）全链路批产与验收工具 (multiview_tool.py)

子命令:
  doctor          探测多凭证配置源与网关模型连通性（全链路密钥脱敏）
  scan            盘点单品或批量多商品文件夹（1–10 张参考图筛选与清晰度评分）
  compile-prompt  校验 spec.json 事实锚点与短标签长度门禁，并编译中文绘图提示词
  generate        异步多图参考生成单个商品 16:9 多视图 PNG（含 task_id 幂等防重提与凭证容灾）
  batch           按批次上限（<=50）并发执行批量商品生成，并输出纯净成品目录
  verify          对成品 PNG 执行 16:9 尺寸、画质完整性与背景亮度技术预检
"""

from __future__ import annotations

import argparse
import base64
import concurrent.futures
import hashlib
import io
import json
import mimetypes
import os
import re
import ssl
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from PIL import Image, ImageOps

SKILL_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_TEMPLATE_PATH = SKILL_ROOT / "resources" / "prompt_template_16x9.txt"
DEFAULT_QA_AUDIT_TEMPLATE_PATH = SKILL_ROOT / "resources" / "qa_audit_prompt.md"

IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp", ".bmp"}
ALLOWED_ROLES = {"FRONT", "SIDE", "BACK", "DETAIL", "TEXTURE"}
RESOLUTION_MAP = {
    "4k": "3840x2160",
    "2k": "2048x1152",
    "1k": "1536x864",
}
BANNED_SLOP_WORDS = (
    "masterpiece",
    "stunning",
    "epic",
    "gorgeous",
    "best quality",
    "8k ultra",
    "photorealistic masterpiece",
    "award winning",
)
DEFAULT_MODEL = "gpt-image-2.6-sunburst"
DEFAULT_QUALITY = "max"
MAX_REFS = 10
MAX_BATCH_SIZE = 50
DEFAULT_BATCH_CONCURRENCY = 50
MAX_BATCH_CONCURRENCY = 80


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
    """按优先级收集全部去重后的 API 凭证候选，支持 401/403 自动容灾切换。"""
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

    # 2.5 技能根目录 .env（便携分发优先）
    local_dot_env = SKILL_ROOT / ".env"
    if local_dot_env.is_file():
        kv = parse_env_file(local_dot_env)
        add_candidate("skill:.env", kv.get("GPT_BEST_BASE_URL", ""), kv.get("GPT_BEST_API_KEY", ""))
        add_candidate("skill:.env", kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    # 3. 全局 ai-media.env（gpt-best-image 默认配置）
    ai_media_env = Path.home() / ".gemini" / "config" / "ai-media.env"
    if ai_media_env.is_file():
        kv = parse_env_file(ai_media_env)
        add_candidate("ai-media.env", kv.get("GPT_BEST_BASE_URL", ""), kv.get("GPT_BEST_API_KEY", ""))
        add_candidate("ai-media.env", kv.get("IMAGE_API_BASE_URL", ""), kv.get("IMAGE_API_KEY", ""))

    return candidates


def save_atomic_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(path)


def save_atomic_json(path: Path, obj: Any) -> None:
    save_atomic_text(path, json.dumps(obj, ensure_ascii=False, indent=2) + "\n")


def sanitize_slug(raw: str, fallback: str = "item") -> str:
    s = re.sub(r"[\\/:*?\"<>|\s]+", "_", (raw or "").strip())
    s = s.strip("._")
    return s or fallback


def natural_sort_key(path: Path) -> list[Any]:
    return [int(t) if t.isdigit() else t.lower() for t in re.split(r"(\d+)", path.name)]


def compute_sharpness_score(img: Image.Image) -> float:
    """使用灰度邻域差分绝对均值估算图像边缘清晰度（零第三方数学库依赖）。"""
    gray = ImageOps.exif_transpose(img).convert("L")
    gray.thumbnail((320, 320), getattr(getattr(Image, "Resampling", Image), "BILINEAR", 2))
    w, h = gray.size
    if w < 4 or h < 4:
        return 0.0
    data = memoryview(gray.tobytes())
    total = 0
    count = 0
    # 隔行采样加速大批量扫描，同时保持足够精度
    step = 2 if (w * h > 30000) else 1
    for y in range(0, h - 1, step):
        row = y * w
        next_row = (y + 1) * w
        for x in range(0, w - 1, step):
            p = data[row + x]
            total += abs(p - data[row + x + 1]) + abs(p - data[next_row + x])
            count += 2
    return round(total / max(1, count), 3)


def inspect_single_image(path: Path) -> dict[str, Any]:
    resolved = path.expanduser().resolve()
    info: dict[str, Any] = {
        "path": str(resolved),
        "filename": resolved.name,
        "exists": resolved.is_file(),
        "valid": False,
        "width": 0,
        "height": 0,
        "aspect_ratio": 0.0,
        "format": "",
        "sharpness_score": 0.0,
        "warnings": [],
    }
    if not resolved.is_file():
        info["warnings"].append("file_not_found")
        return info
    try:
        with Image.open(resolved) as im:
            im_t = ImageOps.exif_transpose(im)
            w, h = im_t.size
            fmt = str(im.format or resolved.suffix.lstrip(".")).upper()
            sharp = compute_sharpness_score(im_t)
        ratio = round(w / max(1, h), 3)
        warnings: list[str] = []
        if min(w, h) < 240:
            warnings.append("too_small_lt_240px")
        if max(w / max(1, h), h / max(1, w)) > 3.2:
            warnings.append("long_strip_detail_ratio_gt_3.2")
        if sharp < 3.0:
            warnings.append("low_edge_detail_or_blank")
        info.update(
            {
                "valid": True,
                "width": w,
                "height": h,
                "aspect_ratio": ratio,
                "max_side_ratio": round(max(w / max(1, h), h / max(1, w)), 3),
                "format": fmt,
                "sharpness_score": sharp,
                "warnings": warnings,
            }
        )
    except Exception as e:
        info["warnings"].append(f"corrupted:{type(e).__name__}")
    return info


def rank_and_select_candidates(records: list[dict[str, Any]], max_keep: int = MAX_REFS) -> list[dict[str, Any]]:
    """标记推荐保留的 1–10 张候选图，严格剔除损坏图、超长条图与低清小图。"""
    eligible_warnings = {"long_strip_detail_ratio_gt_3.2", "too_small_lt_240px"}

    def is_eligible(rec: dict[str, Any]) -> bool:
        return bool(rec["valid"]) and not any(w in eligible_warnings for w in rec.get("warnings", []))

    def score_item(rec: dict[str, Any]) -> tuple[float, int]:
        area = min(rec["width"] * rec["height"], 4_000_000)
        return (rec["sharpness_score"], area)

    eligible_indexed = [(idx, rec) for idx, rec in enumerate(records) if is_eligible(rec)]
    ranked = sorted(eligible_indexed, key=lambda pair: score_item(pair[1]), reverse=True)
    kept_indices = {idx for idx, _ in ranked[:max_keep]}

    out: list[dict[str, Any]] = []
    for idx, rec in enumerate(records):
        copy = dict(rec)
        copy["selected_for_generation"] = idx in kept_indices
        out.append(copy)
    return out


def scan_sku_images(sku_id: str, image_paths: list[Path], work_dir: Path) -> dict[str, Any]:
    sorted_paths = sorted(image_paths, key=natural_sort_key)
    records = [inspect_single_image(p) for p in sorted_paths]
    selected_records = rank_and_select_candidates(records, max_keep=MAX_REFS)
    valid_count = sum(1 for r in selected_records if r["valid"])
    selected_count = sum(1 for r in selected_records if r["selected_for_generation"])

    sku_work = work_dir / sku_id
    sku_work.mkdir(parents=True, exist_ok=True)
    scan_doc = {
        "sku_id": sku_id,
        "total_found": len(selected_records),
        "valid_count": valid_count,
        "selected_count": selected_count,
        "exceeded_max_10": len(selected_records) > MAX_REFS,
        "images": selected_records,
        "scanned_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
    }
    save_atomic_json(sku_work / "scan.json", scan_doc)
    return scan_doc


def cmd_scan(args: argparse.Namespace) -> int:
    work_dir = Path(args.work_dir).expanduser().resolve()
    work_dir.mkdir(parents=True, exist_ok=True)

    skus_summary: list[dict[str, Any]] = []
    if args.images:
        sku_id = sanitize_slug(args.sku_id or "single_item")
        img_paths = [Path(p).expanduser().resolve() for p in args.images]
        doc = scan_sku_images(sku_id, img_paths, work_dir)
        skus_summary.append(
            {
                "sku_id": sku_id,
                "total_found": doc["total_found"],
                "valid_count": doc["valid_count"],
                "selected_count": doc["selected_count"],
                "scan_file": str(work_dir / sku_id / "scan.json"),
            }
        )
    elif args.input_dir:
        root = Path(args.input_dir).expanduser().resolve()
        if not root.is_dir():
            raise FileNotFoundError(f"输入目录不存在: {root}")
        subdirs = sorted(
            [d for d in root.iterdir() if d.is_dir() and not d.name.startswith(".")],
            key=natural_sort_key,
        )
        if subdirs:
            used_sku_ids: set[str] = set()
            for d in subdirs:
                imgs = [
                    f for f in d.rglob("*")
                    if f.is_file() and not f.name.startswith(".") and f.suffix.lower() in IMAGE_EXTS
                ]
                if not imgs:
                    continue
                base_id = sanitize_slug(d.name)
                sku_id = base_id
                seq = 2
                while sku_id in used_sku_ids:
                    sku_id = f"{base_id}_{seq}"
                    seq += 1
                used_sku_ids.add(sku_id)
                doc = scan_sku_images(sku_id, imgs, work_dir)
                skus_summary.append(
                    {
                        "sku_id": sku_id,
                        "source_dir": str(d),
                        "total_found": doc["total_found"],
                        "valid_count": doc["valid_count"],
                        "selected_count": doc["selected_count"],
                        "scan_file": str(work_dir / sku_id / "scan.json"),
                    }
                )
        else:
            imgs = [
                f for f in root.iterdir()
                if f.is_file() and not f.name.startswith(".") and f.suffix.lower() in IMAGE_EXTS
            ]
            if not imgs:
                raise ValueError(f"目录中未找到任何图片文件: {root}")
            sku_id = sanitize_slug(args.sku_id or root.name)
            doc = scan_sku_images(sku_id, imgs, work_dir)
            skus_summary.append(
                {
                    "sku_id": sku_id,
                    "source_dir": str(root),
                    "total_found": doc["total_found"],
                    "valid_count": doc["valid_count"],
                    "selected_count": doc["selected_count"],
                    "scan_file": str(work_dir / sku_id / "scan.json"),
                }
            )
    else:
        raise ValueError("必须提供 --images 或 --input-dir")

    manifest = {
        "work_dir": str(work_dir),
        "sku_count": len(skus_summary),
        "skus": skus_summary,
    }
    save_atomic_json(work_dir / "batch_manifest.json", manifest)
    print(json.dumps(manifest, ensure_ascii=False, indent=2))
    return 0


def resolve_top_title(raw_top: str, category: str, view_count: int) -> str:
    """根据已实证视角数与类目，自动默认或切换 3/2/1 视图中文主标题。"""
    cleaned = (raw_top or "").strip()
    is_apparel = bool(
        re.search(r"(服装|服饰|衣|裤|裙|帽|鞋|袜|卫衣|夹克|羽绒|冲锋衣)", f"{cleaned} {category}")
    )
    prefix = "服装" if is_apparel else "物品"
    suffix = {3: "三视图", 2: "多视图", 1: "主视图"}.get(view_count, "多视图")
    generic_titles = {
        "物品三视图",
        "服装三视图",
        "物品多视图",
        "服装多视图",
        "物品主视图",
        "服装主视图",
    }
    if not cleaned or cleaned in generic_titles:
        return f"{prefix}{suffix}"
    return cleaned


def validate_spec_and_build_prompt(
    spec: dict[str, Any],
    template_text: str,
    override_no_text: bool = False,
    override_keep_wearer: bool = False,
    resolution: str = "4k",
    override_clean_anchor: bool = False,
) -> tuple[str, dict[str, Any]]:
    item_name = str(spec.get("item_name") or "").strip()
    if not item_name:
        raise ValueError("spec.json 缺少必填字段 item_name")

    refs = spec.get("reference_images") or []
    if not isinstance(refs, list) or not (1 <= len(refs) <= MAX_REFS):
        raise ValueError(f"reference_images 数量必须为 1–{MAX_REFS} 张，当前为 {len(refs) if isinstance(refs, list) else 0}")

    ref_mappings: list[str] = []
    ref_paths: list[str] = []
    has_back_ref = False
    for idx, ref in enumerate(refs, start=1):
        if not isinstance(ref, dict):
            raise ValueError(f"reference_images[{idx - 1}] 必须是对象")
        p = Path(str(ref.get("path") or "")).expanduser().resolve()
        if not p.is_file():
            raise FileNotFoundError(f"参考图不存在: {p}")
        role = str(ref.get("role") or "").strip().upper()
        if role not in ALLOWED_ROLES:
            raise ValueError(f"参考图 {p.name} 的 role '{role}' 非法，允许值: {sorted(ALLOWED_ROLES)}")
        if role == "BACK":
            has_back_ref = True
        note = str(ref.get("note") or "").strip()
        role_zh = {
            "FRONT": "正面主外观",
            "SIDE": "侧面视角",
            "BACK": "背面视角",
            "DETAIL": "局部细节",
            "TEXTURE": "材质纹理",
        }[role]
        desc = f"图{idx}（{role_zh}" + (f"：{note}" if note else "") + "）"
        ref_mappings.append(desc)
        ref_paths.append(str(p))

    vf = spec.get("visual_facts") or {}
    colors_fact = str(vf.get("colors") or "").strip()
    structure_fact = str(vf.get("structure") or "").strip()
    materials_fact = str(vf.get("materials") or "").strip()
    logo_fact = str(vf.get("logo_or_markings") or vf.get("logo") or spec.get("logoFact") or "").strip()
    product_text = str(vf.get("product_text") or vf.get("product_text_fact") or spec.get("productTextFact") or spec.get("product_text_fact") or "").strip()
    exclude_artifacts = str(vf.get("exclude_artifacts") or "参考图中的模特、人物手部、宠物、衣架、杂乱背景与促销水印").strip()
    if not (colors_fact and structure_fact and materials_fact):
        raise ValueError("visual_facts 必须包含完整的 colors、structure 与 materials")

    raw_absent = vf.get("verified_absent")
    absent_items: list[str] = []
    if isinstance(raw_absent, list):
        absent_items = [str(x).strip() for x in raw_absent if str(x).strip()]
    elif isinstance(raw_absent, str) and raw_absent.strip():
        absent_items = [x.strip() for x in re.split(r"[、，,;；\n]+", raw_absent) if x.strip()]

    views = spec.get("views") or {}
    front_view = str(views.get("front") or "").strip()
    side_view = str(views.get("side") or "").strip()
    angle_45_view = str(views.get("angle_45") or views.get("angle45") or "").strip()
    back_view = str(views.get("back") or "").strip()
    if not front_view:
        raise ValueError("views.front 为必填项，不能为空")

    allow_back_from_multi_angle = bool(spec.get("allow_back_from_multi_angle", False))
    if back_view and not has_back_ref and not allow_back_from_multi_angle:
        raise ValueError(
            "参考图实证门禁拦截：views.back 非空，但 reference_images 中没有任何 role == 'BACK' 的背面参考图"
            "（且未显式传入 allow_back_from_multi_angle: true）。无背面实证严禁凭空编造背面视图，请清空 views.back 或补充 BACK 参考图。"
        )

    def is_plain_marking_desc(text: str) -> bool:
        t = text.strip()
        if not t:
            return True
        pos_markers = (
            "带有", "印有", "绣有", "配有", "饰有", "刻有", "贴有",
            "丝印", "刺绣", "胶印", "压印", "浮雕", "织唛", "皮牌",
            "铭牌", "徽章", "胸标", "袖标", "鞋舌标", "鞋侧标", "字样", "字母", "品名",
        )
        neg_words = ("无", "不含", "没有", "未见", "非")
        for m in pos_markers:
            pos = 0
            while True:
                idx = t.find(m, pos)
                if idx < 0:
                    break
                clause = t[max(0, idx - 12):idx]
                for sep in ("，", ",", "。", "；", ";", "（", "(", "\n"):
                    s_i = clause.rfind(sep)
                    if s_i >= 0:
                        clause = clause[s_i + 1:]
                if not any(nw in clause for nw in neg_words):
                    return False
                pos = idx + len(m)
        return any(k in t for k in ("纯素面", "无外露", "无Logo", "无logo", "无商标", "无标志", "无印花", "无核心商品文字", "无任何标识"))

    has_positive_markings = (bool(logo_fact) and not is_plain_marking_desc(logo_fact)) or (bool(product_text) and not is_plain_marking_desc(product_text))

    def ensure_face_isolation(view_desc: str) -> str:
        desc = view_desc.strip()
        if not desc or not has_positive_markings:
            return desc
        if "严禁将正面" in desc:
            return desc
        has_face_mark = any(k in desc for k in ("Logo", "logo", "LOGO", "标", "刺绣", "印花", "丝印", "胶印", "字", "图案", "背标", "铭牌", "字母"))
        explicit_plain = any(k in desc for k in ("纯素", "无标", "无Logo", "无logo", "无印", "素面", "无文字"))
        if explicit_plain or not has_face_mark:
            return desc + "（本视角实证无正面主标与主印字，严禁将正面Logo或正面文字镜像/复制到本面）"
        return desc

    side_view = ensure_face_isolation(side_view)
    angle_45_view = ensure_face_isolation(angle_45_view)
    back_view = ensure_face_isolation(back_view)

    # 组装动态实证视角列表（顺序：正面 -> 侧面/45°斜侧 -> 背面）
    verified_views: list[tuple[str, str, str, str]] = [
        ("front", "正面 0°", "正面", front_view),
    ]
    if side_view:
        verified_views.append(("side", "纯侧面 90°", "侧面", side_view))
    elif angle_45_view:
        verified_views.append(("angle_45", "45°斜侧面", "斜侧面", angle_45_view))
    if back_view:
        verified_views.append(("back", "正背面 180°", "背面", back_view))

    has_side = any(v[0] in ("side", "angle_45") for v in verified_views)
    has_back = bool(back_view)

    details = spec.get("details") or []
    textures = spec.get("textures") or []
    if not isinstance(details, list) or len(details) not in (2, 3):
        raise ValueError(f"details 必须包含 2 或 3 项，当前为 {len(details) if isinstance(details, list) else 0}")
    if not isinstance(textures, list) or len(textures) not in (1, 2):
        raise ValueError(f"textures 必须包含 1 或 2 项，当前为 {len(textures) if isinstance(textures, list) else 0}")

    keep_wearer = bool(spec.get("keep_wearer", False)) or override_keep_wearer
    clean_anchor = bool(spec.get("clean_anchor", False)) or override_clean_anchor
    label_mode = "none" if (override_no_text or clean_anchor) else str(spec.get("label_mode") or "zh").strip().lower()
    if label_mode not in ("zh", "none"):
        raise ValueError(f"不支持的 label_mode: {label_mode}，可选 zh 或 none")

    titles = spec.get("titles") or {}
    category = str(spec.get("category") or "").strip()
    if label_mode == "zh":
        raw_top = str(titles.get("top") or "").strip()
        if raw_top and (not (2 <= len(raw_top) <= 8) or not re.fullmatch(r"[\u4e00-\u9fff]+", raw_top)):
            raise ValueError(f"titles.top ('{raw_top}') 必须为 2–8 个纯汉字")
        for tk in ("detail", "texture"):
            tv = str(titles.get(tk) or "").strip()
            if not tv:
                raise ValueError(f"label_mode 为 zh 时，titles.{tk} 为必填项且不能为空")
            if not (2 <= len(tv) <= 8) or not re.fullmatch(r"[\u4e00-\u9fff]+", tv):
                raise ValueError(f"titles.{tk} ('{tv}') 必须为 2–8 个纯汉字")
    top_title = resolve_top_title(str(titles.get("top") or ""), category, len(verified_views))
    detail_title = str(titles.get("detail") or "结构细节").strip()
    texture_title = str(titles.get("texture") or "材质纹理").strip()

    def check_short_label(raw_label: str, field_name: str) -> str:
        lbl = str(raw_label or "").strip()
        if label_mode == "none":
            return lbl
        if not (2 <= len(lbl) <= 6) or not re.fullmatch(r"[\u4e00-\u9fff]+", lbl):
            raise ValueError(
                f"{field_name} 标签 '{lbl}' 必须为 2–6 个纯汉字（禁止英文与数字）以防 AI 小字乱码"
            )
        return lbl

    detail_items = []
    for i, d in enumerate(details, start=1):
        focus = str((d or {}).get("focus") or (d or {}).get("desc") or "").strip()
        if not focus:
            raise ValueError(f"details[{i - 1}].focus 不能为空")
        lbl = check_short_label((d or {}).get("label", ""), f"details[{i - 1}].label")
        detail_items.append((lbl, focus))

    texture_items = []
    for i, t in enumerate(textures, start=1):
        focus = str((t or {}).get("focus") or (t or {}).get("desc") or "").strip()
        if not focus:
            raise ValueError(f"textures[{i - 1}].focus 不能为空")
        lbl = check_short_label((t or {}).get("label", ""), f"textures[{i - 1}].label")
        texture_items.append((lbl, focus))

    # 防自相矛盾门禁：已声明原图不含的部件，禁止出现在细节标签或非否定描述中
    negation_prefixes = ("无", "不含", "没有", "未见", "取消", "严禁", "禁止", "不带", "并非")

    def has_unnegated_term(field_text: str, term: str) -> bool:
        start = 0
        while True:
            pos = field_text.find(term, start)
            if pos == -1:
                return False
            window_start = max(0, pos - 16)
            clause_prefix = field_text[window_start:pos]
            for sep in ("，", ",", "。", "；", ";", "！", "!", "？", "?", "（", "(", "）", ")", "\n"):
                s_idx = clause_prefix.rfind(sep)
                if s_idx >= 0:
                    clause_prefix = clause_prefix[s_idx + 1:]
            if not any(neg in clause_prefix for neg in negation_prefixes):
                return True
            start = pos + len(term)

    for raw_absent_item in absent_items:
        trimmed_core = re.sub(r"^(?:外露|未见|多余|假|新增)+", "", raw_absent_item).strip()
        probe_terms: list[str] = [raw_absent_item]
        for candidate in (
            trimmed_core,
            re.sub(r"^(?:腰头|口袋|背部|后背)+", "", trimmed_core).strip(),
        ):
            if len(candidate) >= 2 and candidate not in probe_terms:
                probe_terms.append(candidate)
        for lbl, _ in detail_items + texture_items:
            for term in probe_terms:
                if term in lbl:
                    raise ValueError(
                        f"防脑补校验失败：visual_facts.verified_absent 已声明无 '{raw_absent_item}'，"
                        f"但短标签 '{lbl}' 仍包含 '{term}'，请删除虚构配件并改为真实可见工艺。"
                    )
        positive_fields = [
            ("views.front", front_view),
            ("views.side", side_view),
            ("views.angle_45", angle_45_view),
            ("views.back", back_view),
        ] + [
            (f"details[{idx}].focus", focus) for idx, (_, focus) in enumerate(detail_items)
        ] + [
            (f"textures[{idx}].focus", focus) for idx, (_, focus) in enumerate(texture_items)
        ]
        for field_name, field_text in positive_fields:
            if not field_text:
                continue
            for term in probe_terms:
                if has_unnegated_term(field_text, term):
                    raise ValueError(
                        f"防脑补校验失败：visual_facts.verified_absent 已声明无 '{raw_absent_item}'，"
                        f"但 {field_name} 以非否定方式提及 '{term}'，请移除或明确写明 '无{term}'。"
                    )

    combined_mark_facts = "；".join(x for x in (logo_fact, product_text) if x)
    if combined_mark_facts and has_positive_markings:
        logo_fact_sentence = (
            f"【商品本体固有标识锁】{combined_mark_facts}（含商品文字逐字锁：仅在原图实证存在该标识或文字的对应视角按原位置、配色、逐字拼写与原比例 1:1 锐利保留，严禁擦除成纯色素面或误拼乱码；"
            "原图看不清笔画的极小密集成分说明字仅保持微缩排版块面肌理，严禁放大猜假字；实证纯素无标的侧面与背面严禁跨面复制正面胸标或正标）。"
        )
    elif combined_mark_facts:
        logo_fact_sentence = (
            f"【纯素面零字硬锁】{combined_mark_facts}（全板所有视图与特写框严禁凭空造字或添画任何英文/中文商标印花）。"
        )
    else:
        logo_fact_sentence = (
            "【商品本体固有标识保真】参考图中商品表面原有的真实刺绣、印花、丝印、织唛或铭牌 Logo 及清晰商品品名规格字仅在对应实证视角按原位置与原比例忠实保留，"
            "严禁当成背景水印或展板文字误擦；原图素面无标区域严禁凭空添标或跨视角复制正标。"
        )
    logo_constraint = (
        "商品本体标识与文字保真硬约束：严格区分『外部促销贴纸/店铺角落水印（必须剥离）』与『商品实物表面固有的品牌Logo/图形徽章/字母刺绣/包装品名规格字（仅在原图实证有标的对应视角按原位置、颜色、逐字拼写与比例 1:1 保留）』；"
        "实证纯素无标的侧面/背面严禁跨面克隆正面胸标或正标；微小密集说明字保持微缩排版肌理，严禁放大成大号乱码鬼画符。"
    )

    if absent_items:
        absent_joined = "、".join(absent_items)
        absent_fact_sentence = f"【已核实无此部件·零脑补锁】原图明确不含：{absent_joined}，严禁凭品类刻板印象凭空造出。"
        absent_constraint = (
            f"零脑补硬约束：严禁生成参考图中不存在的 {absent_joined}；仅呈现参考图真实实证的视角与结构，"
            "严禁脑补未见背面、后贴袋、育克线、外露抽绳或假拉链，微小看不清标识严禁变形脑补成具象小人或怪物。"
        )
    else:
        absent_fact_sentence = "【零脑补实证锁】仅呈现参考图真实可见视角、配件与工艺，绝不臆造原图没有的背面、抽绳、拉链、后贴袋或立体装饰。"
        absent_constraint = (
            "零脑补硬约束：严禁凭品类刻板印象编造参考图中不存在的抽绳、拉链、纽扣、后贴袋、育克分割线或蝴蝶结，"
            "微小看不清标识严禁变形脑补成具象图形。"
        )

    if not has_back:
        if len(verified_views) == 2:
            missing_back_rule = "【无背面实证·禁造背面铁律】参考图未提供商品背面，上区仅展示已实证的 2 个视角，严禁猜测、镜像或凭空编造背面视图！"
        else:
            missing_back_rule = "【无背面实证·禁造背面铁律】参考图仅提供商品正面，未提供侧面与背面，上区仅展示已实证的 1 个正面主视图，严禁猜测、镜像或凭空编造侧面与背面视图！"
        missing_back_subject_rule = f" {missing_back_rule}"
        missing_back_constraint = missing_back_rule
    else:
        missing_back_subject_rule = ""
        missing_back_constraint = "背面视角必须严格忠实于背面参考图，严禁偷懒画成正面镜像。"

    if keep_wearer:
        wearer_instruction = (
            "按用户显式要求保留原图穿戴载体（模特或宠物），已实证各视角必须锁定同一穿戴者体态、毛色/五官与比例，"
            "同时清除原图杂乱实拍背景、牵引绳与促销水印，置于纯净棚拍展板。"
        )
        wearer_constraint = "各视角中的穿戴载体与商品必须保持同一主体与一致比例，禁止更换品种、肤色或杂乱背景。"
    else:
        wearer_instruction = (
            f"【强制净身立体单品】彻底剥离并移除{exclude_artifacts}；"
            "以饱满自然的3D隐形支撑独立单品形态完整呈现商品本体，暴露并补全原本被遮挡的领口、肩带、底面或开洞结构。"
        )
        wearer_constraint = (
            "严禁出现任何真人模特、人脸、手部、手指、猫狗宠物、衣架、塑料支架或杂乱实拍背景。"
        )

    if clean_anchor:
        canvas_divider_rule = (
            "整体采用干净通透的纯白色无缝背景（#FFFFFF，绝不发黄偏灰）；"
            "取消深色边框与强分割线，画布上下约 58%:42% 分区仅以极简弱分隔纯白留白自然过渡（近乎隐形的超微弱浅灰白分割线 #F5F5F5 或纯白留白隔离）"
        )
        lower_section_header = (
            "下区（占画布高度约 42%），水平分为左、右两组极简弱分隔纯白留白近景特写卡片"
            "（取消粗边框与强分隔框线，仅以纯白留白与极轻柔浅灰白边缘自然承托）："
        )
        use_case_text = (
            "防展板串字纯净视觉锚点档案板（Clean Visual Anchor），专为京东图文下游作为 Picture 1 唯一视觉锚点使用，"
            "展板排版层零文字（保留商品本体固有实物标识）、极简弱分隔留白、零多余框线干扰。"
        )
        typography_constraint = (
            "【净板锚点·展板排版层零文字与极简弱分隔】画布纯白背景与展板空白区完全不渲染任何排版标题、分区说明字或文字占位框"
            "（商品本体表面原有的刺绣/印花/丝印/铭牌 Logo 除外，须原位原比例保留），各展示区采用极简弱分隔纯白留白过渡，"
            "严禁粗黑边框、粗分割线、灰色胶囊底框或色块衬底。"
        )
    else:
        canvas_divider_rule = (
            "整体采用干净通透的纯白色无缝背景（#FFFFFF，绝不发黄偏灰）；"
            "画布上下约 58%:42% 高度处以一条极细浅银灰水平线（#EAEAEA）优雅分隔"
        )
        lower_section_header = (
            "下区（占画布高度约 42%），水平分为左、右两组干净圆角矩形微距特写卡片（仅轻柔卡片边缘，无粗黑边框）："
        )
        use_case_text = "商业级电商商品多视图结构档案板，清晰呈现商品已实证立体视角全貌、核心结构细节与近景材质工艺。"
        if label_mode == "none":
            typography_constraint = (
                "展板排版层采用纯净无字布局，画布空白处不渲染任何排版标题或说明文字标签（商品本体原有的刺绣/印花/丝印 Logo 除外），"
                "严禁出现任何文字底框或胶囊衬底。"
            )
        else:
            typography_constraint = (
                "所有标题与短标签必须统一为不加粗常规细体宋体（Regular Songti）并直接排印在纯白背景上，"
                "严禁加粗黑体、严禁字体风格混排、严禁给文字添加灰色胶囊底框或色块衬底。"
            )

    if label_mode == "none":
        blank_tip = "完全留白，严禁渲染任何标题或文字。" if clean_anchor else "留白，不渲染任何标题文字。"
        blank_lbl = "图片下方完全留白，严禁渲染任何文字标签或占位框。" if clean_anchor else "图片下方不加任何文字标签。"
        top_title_instruction = f"左上角{blank_tip}"
        detail_title_instruction = f"组上方{blank_tip}"
        texture_title_instruction = f"组上方{blank_tip}"
        view_label_instructions = [blank_lbl for _ in verified_views]
        d_labels = [blank_lbl for _ in detail_items]
        t_labels = [blank_lbl for _ in texture_items]
        if clean_anchor:
            text_constraint = (
                "【净板模式·展板排版层零文字硬约束（严禁误擦商品本体固有Logo）】整张画布为纯净无排版字视觉锚点板，"
                "严禁在纯白背景、分格间隙或图片上下方添加任何展板标题、视角标签、说明汉字、英文排版角标、数字标尺、文本框或外部平台促销水印；"
                "但参考图中商品实物表面自带的品牌 Logo、字母刺绣、印花图案、织唛或机身丝印属于商品固有外观结构，必须原位原比例忠实保留，绝不可抹除！"
            )
        else:
            text_constraint = (
                "展板排版层为纯净无字档案板，严禁在画布空白处生成任何排版标题、说明标签、标尺数字或外部水印；"
                "商品本体表面原有的品牌 Logo、字母刺绣或丝印标识须按原图原位原比例忠实保留。"
            )
    else:
        songti_rule = "不加粗常规细体宋体（深炭灰 #333333，绝不加粗，纯白底透明直印无任何色块胶囊底框）"
        top_title_instruction = f'左上角以清晰干净的{songti_rule}中文小标题准确渲染："{top_title}"。'
        detail_title_instruction = f'左上角以同款{songti_rule}中文小标题准确渲染："{detail_title}"。'
        texture_title_instruction = f'左上角以同款{songti_rule}中文小标题准确渲染："{texture_title}"。'
        view_label_instructions = [
            f'正下方居中以同款极简小号{songti_rule}准确标注："{v_lbl}"。'
            for _, _, v_lbl, _ in verified_views
        ]
        d_labels = [f'框正下方居中以同款极简小号{songti_rule}准确标注："{lbl}"。' for lbl, _ in detail_items]
        t_labels = [f'框正下方居中以同款极简小号{songti_rule}准确标注："{lbl}"。' for lbl, _ in texture_items]
        all_quoted = (
            [top_title]
            + [v_lbl for _, _, v_lbl, _ in verified_views]
            + [detail_title]
            + [lbl for lbl, _ in detail_items]
            + [texture_title]
            + [lbl for lbl, _ in texture_items]
        )
        text_constraint = (
            f"展板排版层标注文字仅允许出现以下 {len(all_quoted)} 处精确短语，所有标题与短标签字重和字体必须 100% 统一为不加粗常规细体宋体，直接透明排印在 #FFFFFF 纯白底上、严禁加粗黑体或添加灰色胶囊底框（字形清晰端正、无重叠粘连、无多字漏字）："
            + "、".join(f'"{x}"' for x in all_quoted)
            + "；除此之外严禁在画布空白处生成任何额外排版说明文字（商品本体表面原有的真实品牌 Logo、刺绣字母或丝印图案按原图比例保留，不计入展板排版文字限制）。"
        )

    # 动态上区视角块（3 / 2 / 1 实证视角）
    if len(verified_views) == 3:
        pos_names = ["左位", "中位", "右位"]
        lines = [
            "水平等距并排居中展示同一件商品的三个已实证完整立体视角，三者尺寸比例一致、底部基线水平齐平："
        ]
        for idx, ((_, angle_desc, _, v_text), pos_name, lbl_inst) in enumerate(
            zip(verified_views, pos_names, view_label_instructions), start=1
        ):
            lines.append(f"{idx}. {pos_name}{angle_desc}：{v_text}。{lbl_inst}")
        upper_views_block = "\n".join(lines)
    elif len(verified_views) == 2:
        pos_names = ["左位", "右位"]
        lines = [
            "水平居中舒展并排展示同一件商品的两个已实证完整立体视角，两者尺寸比例一致、底部基线水平齐平（仅展示以下 2 个实证视角，严禁额外补画第 3 个视角）："
        ]
        for idx, ((_, angle_desc, _, v_text), pos_name, lbl_inst) in enumerate(
            zip(verified_views, pos_names, view_label_instructions), start=1
        ):
            lines.append(f"{idx}. {pos_name}{angle_desc}：{v_text}。{lbl_inst}")
        upper_views_block = "\n".join(lines)
    else:
        _, angle_desc, _, v_text = verified_views[0]
        upper_views_block = (
            "上区水平与垂直居中展示同一件商品的 1 个高清正面 3D 净身立体主视图"
            "（仅此单一实证主视角，严禁在左右两侧猜测、镜像或捏造侧面与背面视图）：\n"
            f"1. 居中主位{angle_desc}：{v_text}。{view_label_instructions[0]}"
        )

    # 动态下区细节框（2 或 3 框）
    if len(detail_items) == 3:
        detail_layout_block = (
            "横向等距排列三个大小一致的圆角矩形微距特写框，仅聚焦放大以下三个真实可见局部结构细节：\n"
            f"- 左框 1：{detail_items[0][1]}。{d_labels[0]}\n"
            f"- 左框 2：{detail_items[1][1]}。{d_labels[1]}\n"
            f"- 左框 3：{detail_items[2][1]}。{d_labels[2]}"
        )
    else:
        detail_layout_block = (
            "横向舒展并排两个大小一致的圆角矩形微距特写框，仅聚焦放大以下两个真实可见局部结构细节（严禁凑数虚构第 3 个细节框）：\n"
            f"- 左框 1：{detail_items[0][1]}。{d_labels[0]}\n"
            f"- 左框 2：{detail_items[1][1]}。{d_labels[1]}"
        )

    if len(texture_items) == 1:
        texture_layout_block = (
            "放置一个横向舒展的圆角矩形近景微距特写框，铺满右侧展示组，清晰呈现真实材质肌理与工艺（严禁凑数虚构第 2 个纹理框）：\n"
            f"- 右框 1：{texture_items[0][1]}。{t_labels[0]}"
        )
    else:
        texture_layout_block = (
            "横向并排两个大小一致的圆角矩形微距特写框，清晰呈现关键连接工艺与近景材质肌理：\n"
            f"- 右框 1：{texture_items[0][1]}。{t_labels[0]}\n"
            f"- 右框 2：{texture_items[1][1]}。{t_labels[1]}"
        )

    if len(detail_items) == 2 and len(texture_items) == 2:
        left_width_pct, right_width_pct = "50%", "50%"
    else:
        left_width_pct, right_width_pct = "60%", "40%"

    res_key = resolution.lower()
    if res_key not in RESOLUTION_MAP:
        raise ValueError(f"不支持的 resolution '{resolution}'，可选: {list(RESOLUTION_MAP.keys())}")
    resolution_text = f"{RESOLUTION_MAP[res_key]} 像素"

    rendered = template_text.format(
        resolution_text=resolution_text,
        canvas_divider_rule=canvas_divider_rule,
        ref_count=len(refs),
        item_name=item_name,
        ref_mapping_text="；".join(ref_mappings),
        wearer_instruction=wearer_instruction,
        colors_fact=colors_fact,
        structure_fact=structure_fact,
        materials_fact=materials_fact,
        logo_fact_sentence=logo_fact_sentence,
        absent_fact_sentence=absent_fact_sentence,
        missing_back_subject_rule=missing_back_subject_rule,
        top_title_instruction=top_title_instruction,
        upper_views_block=upper_views_block,
        lower_section_header=lower_section_header,
        left_width_pct=left_width_pct,
        right_width_pct=right_width_pct,
        detail_title_instruction=detail_title_instruction,
        detail_layout_block=detail_layout_block,
        texture_title_instruction=texture_title_instruction,
        texture_layout_block=texture_layout_block,
        use_case_text=use_case_text,
        typography_constraint=typography_constraint,
        logo_constraint=logo_constraint,
        absent_constraint=absent_constraint,
        wearer_constraint=wearer_constraint,
        text_constraint=text_constraint,
        missing_back_constraint=missing_back_constraint,
    )

    low_rendered = rendered.lower()
    for bad in BANNED_SLOP_WORDS:
        if bad in low_rendered:
            raise ValueError(f"提示词包含禁用空泛修饰词 '{bad}'，请删除并改用具体材质/光影描述")

    meta = {
        "sku_id": spec.get("sku_id"),
        "output_name": sanitize_slug(str(spec.get("output_name") or spec.get("sku_id") or item_name)),
        "item_name": item_name,
        "resolution": res_key,
        "size": RESOLUTION_MAP[res_key],
        "label_mode": label_mode,
        "clean_anchor": clean_anchor,
        "keep_wearer": keep_wearer,
        "verified_views": [v[0] for v in verified_views],
        "has_side": has_side,
        "has_back": has_back,
        "detail_count": len(detail_items),
        "texture_count": len(texture_items),
        "logo_or_markings": logo_fact,
        "product_text": product_text,
        "verified_absent": absent_items,
        "reference_paths": ref_paths,
        "prompt_sha256": hashlib.sha256(rendered.encode("utf-8")).hexdigest(),
    }
    return rendered, meta


def resolve_sku_paths(args: argparse.Namespace) -> tuple[Path, Path]:
    if getattr(args, "spec", None):
        spec_path = Path(args.spec).expanduser().resolve()
        sku_dir = spec_path.parent
    else:
        if not getattr(args, "work_dir", None) or not getattr(args, "sku_id", None):
            raise ValueError("请提供 --spec，或同时提供 --work-dir 与 --sku-id")
        sku_dir = Path(args.work_dir).expanduser().resolve() / sanitize_slug(args.sku_id)
        spec_path = sku_dir / "spec.json"
    return spec_path, sku_dir


def cmd_compile_prompt(args: argparse.Namespace) -> int:
    spec_path, sku_dir = resolve_sku_paths(args)
    if not spec_path.is_file():
        raise FileNotFoundError(f"找不到 spec.json: {spec_path}")
    spec = json.loads(spec_path.read_text(encoding="utf-8"))
    template_path = Path(args.template).expanduser().resolve() if args.template else DEFAULT_TEMPLATE_PATH
    template_text = template_path.read_text(encoding="utf-8")

    prompt_text, meta = validate_spec_and_build_prompt(
        spec=spec,
        template_text=template_text,
        override_no_text=bool(args.no_text),
        override_keep_wearer=bool(args.keep_wearer),
        resolution=args.resolution,
        override_clean_anchor=bool(args.clean_anchor),
    )
    prompt_file = sku_dir / "prompt.txt"
    meta_file = sku_dir / "compile_meta.json"
    save_atomic_text(prompt_file, prompt_text)
    save_atomic_json(meta_file, meta)

    print(
        json.dumps(
            {
                "status": "OK",
                "prompt_file": str(prompt_file),
                "meta_file": str(meta_file),
                "prompt_chars": len(prompt_text),
                "reference_count": len(meta["reference_paths"]),
                "size": meta["size"],
                "label_mode": meta["label_mode"],
                "clean_anchor": meta["clean_anchor"],
                "verified_views": meta["verified_views"],
                "has_back": meta["has_back"],
                "keep_wearer": meta["keep_wearer"],
                "prompt_sha256": meta["prompt_sha256"],
            },
            ensure_ascii=False,
            indent=2,
        )
    )
    return 0


def http_json(
    method: str,
    url: str,
    api_key: str,
    payload: dict[str, Any] | None = None,
    timeout: int = 120,
) -> tuple[int, Any]:
    headers = {
        "Authorization": f"Bearer {api_key}",
        "Accept": "application/json",
        "User-Agent": "antigravity-wupin-duoshitu/1.0",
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
    boundary = f"----WupinDuoshituBoundary{uuid.uuid4().hex}"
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
            "User-Agent": "antigravity-wupin-duoshitu/1.0",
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
    env_path = Path(args.env_file).expanduser().resolve() if args.env_file else None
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
        "pillow_available": True,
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


def is_quality_error(err: HttpApiError) -> bool:
    if err.status != 400:
        return False
    low = err.raw_body.lower()
    if "output_format" in low or "response_format" in low:
        return False
    return "quality" in low or "enum" in low or "invalid" in low


def is_unknown_param_error(err: HttpApiError, param: str) -> bool:
    if err.status != 400:
        return False
    low = err.raw_body.lower()
    return param.lower() in low and any(w in low for w in ("unknown", "unsupported", "additional", "not allowed", "invalid"))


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
        req = urllib.request.Request(img_url, headers={"User-Agent": "antigravity-wupin-duoshitu/1.0"})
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


def verify_single_output(image_path: Path, expected_size: str | None = None) -> dict[str, Any]:
    """校验单张成品 PNG 的 16:9 比例、分辨率底线、像素完整性、浅色底亮度与清晰度。"""
    resolved = image_path.expanduser().resolve()
    result: dict[str, Any] = {
        "file": str(resolved),
        "pass": False,
        "width": 0,
        "height": 0,
        "aspect_ratio": 0.0,
        "is_16_9": False,
        "corner_luma_mean": 0.0,
        "corner_tint_spread": 0.0,
        "sharpness_score": 0.0,
        "issues": [],
    }
    if not resolved.is_file():
        result["issues"].append("file_not_found")
        return result
    try:
        with Image.open(resolved) as im:
            im.load()
            w, h = im.size
            rgb = im.convert("RGB")
            ratio = round(w / max(1, h), 4)
            is_16_9 = abs(ratio - (16.0 / 9.0)) <= 0.03
            # 采样上区 4 锚点与四角 16x16 区域平均亮度与 RGB 通道极差；若上区纯白锚点全合格则允许下区无字微距满出血贴齐底边/左右下角
            cw, ch = min(16, w), min(16, h)
            y_mid = max(0, min(h - ch, int(h * 0.26)))
            upper_boxes = [
                (0, 0, cw, ch),
                (max(0, w - cw), 0, w, ch),
                (0, y_mid, cw, y_mid + ch),
                (max(0, w - cw), y_mid, w, y_mid + ch),
            ]
            upper_lumas: list[float] = []
            upper_spreads: list[float] = []
            for box in upper_boxes:
                patch_rgb = rgb.crop(box)
                vals = patch_rgb.convert("L").tobytes()
                upper_lumas.append(sum(vals) / max(1, len(vals)))
                rgb_bytes = patch_rgb.tobytes()
                pix_cnt = max(1, len(rgb_bytes) // 3)
                spread_sum = 0
                for idx_p in range(0, len(rgb_bytes), 3):
                    r_v, g_v, b_v = rgb_bytes[idx_p], rgb_bytes[idx_p + 1], rgb_bytes[idx_p + 2]
                    spread_sum += max(r_v, g_v, b_v) - min(r_v, g_v, b_v)
                upper_spreads.append(spread_sum / pix_cnt)
            upper_mean_luma = round(sum(upper_lumas) / len(upper_lumas), 2)
            upper_mean_spread = round(sum(upper_spreads) / len(upper_spreads), 2)
            upper_min_luma = min(upper_lumas)
            upper_clean_white = upper_mean_luma >= 238.0 and upper_mean_spread <= 12.0 and upper_min_luma >= 225.0

            corners = [
                (0, 0, cw, ch),
                (max(0, w - cw), 0, w, ch),
                (0, max(0, h - ch), cw, h),
                (max(0, w - cw), max(0, h - ch), w, h),
            ]
            lumas: list[float] = []
            spreads: list[float] = []
            for box in corners:
                patch_rgb = rgb.crop(box)
                vals = patch_rgb.convert("L").tobytes()
                lumas.append(sum(vals) / max(1, len(vals)))
                rgb_bytes = patch_rgb.tobytes()
                pix_cnt = max(1, len(rgb_bytes) // 3)
                spread_sum = 0
                for idx_p in range(0, len(rgb_bytes), 3):
                    r_v, g_v, b_v = rgb_bytes[idx_p], rgb_bytes[idx_p + 1], rgb_bytes[idx_p + 2]
                    spread_sum += max(r_v, g_v, b_v) - min(r_v, g_v, b_v)
                spreads.append(spread_sum / pix_cnt)
            corner_mean = round(sum(lumas) / len(lumas), 2)
            corner_tint_spread = round(sum(spreads) / len(spreads), 2)
            sharp = compute_sharpness_score(rgb)

        issues: list[str] = []
        if not is_16_9:
            issues.append(f"aspect_ratio_not_16_9:{ratio}")
        if expected_size and expected_size != "any":
            if f"{w}x{h}" != expected_size:
                issues.append(f"size_mismatch:{w}x{h}!={expected_size}")
        elif w < 1536 or h < 864:
            issues.append(f"resolution_too_low:{w}x{h}")
        if not upper_clean_white:
            if corner_mean < 215.0:
                issues.append(f"background_too_dark_luma:{corner_mean}")
            if corner_tint_spread > 22.0:
                issues.append(f"background_tinted_or_yellowish:{corner_tint_spread}")
        if sharp < 0.4:
            issues.append("image_nearly_blank")

        result.update(
            {
                "pass": len(issues) == 0,
                "width": w,
                "height": h,
                "aspect_ratio": ratio,
                "is_16_9": is_16_9,
                "corner_luma_mean": corner_mean,
                "corner_tint_spread": corner_tint_spread,
                "sharpness_score": sharp,
                "issues": issues,
            }
        )
    except Exception as e:
        result["issues"].append(f"corrupted:{type(e).__name__}")
    return result


def select_credential_source(sources: list[CredentialSource], preferred_name: str | None = None) -> list[CredentialSource]:
    if not preferred_name:
        return sources
    matched = [s for s in sources if s.source_name == preferred_name]
    others = [s for s in sources if s.source_name != preferred_name]
    return matched + others


def image_path_to_data_uri(path: Path) -> str:
    mime, _ = mimetypes.guess_type(str(path))
    if not mime or not mime.startswith("image/"):
        mime = "image/png"
    b64 = base64.b64encode(path.read_bytes()).decode("ascii")
    return f"data:{mime};base64,{b64}"


def _parse_strict_bool(raw: Any, default: bool = False) -> bool:
    """严格解析布尔值，避免 bool('false') == True 误放行。"""
    if isinstance(raw, bool):
        return raw
    if isinstance(raw, (int, float)):
        return raw != 0
    s = str(raw or "").strip().lower()
    if s in {"true", "1", "yes", "y", "pass"}:
        return True
    if s in {"false", "0", "no", "n", "fail", "", "none", "null"}:
        return False
    return default


def _extract_first_json_dict(raw_text: str) -> dict[str, Any]:
    """从文本中稳健提取首个合法 JSON 对象（兼容围栏与尾随带花括号说明）。"""
    text = (raw_text or "").strip()
    decoder = json.JSONDecoder()
    pos = 0
    while True:
        start = text.find("{", pos)
        if start < 0:
            raise RuntimeError(f"VLM 成图终审未返回有效 JSON: {text[:200]}")
        try:
            obj, _ = decoder.raw_decode(text, start)
        except json.JSONDecodeError:
            pos = start + 1
            continue
        if isinstance(obj, dict):
            return obj
        pos = start + 1


def _select_audit_ref_paths(ref_paths: list[Path], spec: dict[str, Any], max_refs: int = 4) -> list[Path]:
    """按 FRONT / BACK / SIDE / ANGLE_45 优先级精选最多 4 张参考图，确保背面实证图不被截断。"""
    role_rank = {"FRONT": 0, "BACK": 1, "SIDE": 2, "ANGLE_45": 3, "ANGLE45": 3, "DETAIL": 4, "TEXTURE": 5}
    role_by_path: dict[str, int] = {}
    for item in spec.get("reference_images") or []:
        if isinstance(item, dict) and item.get("path"):
            role = str(item.get("role") or "").strip().upper()
            try:
                key = str(Path(str(item["path"])).expanduser().resolve())
            except OSError:
                key = str(item["path"])
            role_by_path[key] = role_rank.get(role, 9)

    valid_paths: list[tuple[int, int, Path]] = []
    seen: set[str] = set()
    for idx, rp in enumerate(ref_paths):
        if not rp.is_file():
            continue
        try:
            rk = str(rp.expanduser().resolve())
        except OSError:
            rk = str(rp)
        if rk in seen:
            continue
        seen.add(rk)
        valid_paths.append((role_by_path.get(rk, 9), idx, rp))

    valid_paths.sort(key=lambda t: (t[0], t[1]))
    return [t[2] for t in valid_paths[:max_refs]]


def run_vlm_qa_audit(
    src: CredentialSource,
    audit_model: str,
    generated_png: Path,
    ref_paths: list[Path],
    spec: dict[str, Any],
    meta: dict[str, Any],
) -> dict[str, Any]:
    """调用多模态视觉模型对照参考图终审 16:9 成图的 Logo、文字与分面防串扰。"""
    vf = spec.get("visual_facts") or {}
    logo_fact = str(vf.get("logo_or_markings") or vf.get("logo") or spec.get("logoFact") or "请以参考图为准").strip()
    product_text = str(vf.get("product_text") or vf.get("product_text_fact") or spec.get("productTextFact") or "请以参考图为准").strip()
    verified_views = meta.get("verified_views") or ["front"]
    has_back = bool(meta.get("has_back", False))
    label_mode = str(meta.get("label_mode") or "zh")
    item_name = str(spec.get("item_name") or meta.get("item_name") or "").strip()

    if DEFAULT_QA_AUDIT_TEMPLATE_PATH.is_file():
        tpl = DEFAULT_QA_AUDIT_TEMPLATE_PATH.read_text(encoding="utf-8")
    else:
        tpl = (
            "请对照原始参考图核查图1（16:9多视图成图）的Logo/商品文字保真、防跨面串标、实证视角（has_back={{has_back}}）、"
            "净身剥离与排版模式（{{label_mode}}）。只输出JSON：{\"pass\":true,\"issues\":[],\"fixInstruction\":\"\"}\n"
            "商品：{{item_name}}；logoFact：{{logo_fact}}；productTextFact：{{product_text_fact}}；实证视角：{{verified_views}}"
        )
    prompt = (
        tpl.replace("{{item_name}}", item_name)
        .replace("{{logo_fact}}", logo_fact)
        .replace("{{product_text_fact}}", product_text)
        .replace("{{verified_views}}", ", ".join(str(v) for v in verified_views))
        .replace("{{has_back}}", "true" if has_back else "false")
        .replace("{{label_mode}}", label_mode)
    )

    content_parts: list[dict[str, Any]] = [{"type": "text", "text": prompt}]
    content_parts.append({"type": "image_url", "image_url": {"url": image_path_to_data_uri(generated_png)}})
    for rp in _select_audit_ref_paths(ref_paths, spec, max_refs=4):
        content_parts.append({"type": "image_url", "image_url": {"url": image_path_to_data_uri(rp)}})

    payload = {
        "model": audit_model,
        "temperature": 0.1,
        "max_tokens": 1024,
        "messages": [{"role": "user", "content": content_parts}],
    }
    _, resp = http_json("POST", f"{src.origin}/v1/chat/completions", src.api_key, payload=payload, timeout=120)
    raw_msg = ""
    choices = resp.get("choices") if isinstance(resp, dict) else None
    if isinstance(choices, list) and choices:
        msg = choices[0].get("message") if isinstance(choices[0], dict) else None
        if isinstance(msg, dict):
            raw_msg = str(msg.get("content") or "")
    parsed = _extract_first_json_dict(raw_msg)
    passed = _parse_strict_bool(parsed.get("pass"), default=False)
    issues = [str(x).strip() for x in (parsed.get("issues") or []) if str(x).strip()]
    fix_inst = str(parsed.get("fixInstruction") or "").strip()
    return {"pass": passed, "issues": issues, "fixInstruction": fix_inst}


def generate_one_sku(
    sku_dir: Path,
    out_dir: Path,
    sources: list[CredentialSource],
    model: str = DEFAULT_MODEL,
    quality: str = DEFAULT_QUALITY,
    resolution: str | None = None,
    max_wait_sec: int = 360,
    poll_interval: int = 5,
    force_resubmit: bool = False,
    allow_extra_retry: bool = False,
    enforce_exact_size: bool = False,
    clean_anchor: bool = False,
    vlm_audit: bool = False,
    vlm_model: str = "glm-5.3-flash",
) -> dict[str, Any]:
    if not sources:
        raise RuntimeError("未找到可用的生图 API 凭证，请在技能目录 .env（参考 .env.example）或 ~/.gemini/config/ai-media.env 中配置")

    spec_file = sku_dir / "spec.json"
    prompt_file = sku_dir / "prompt.txt"
    meta_file = sku_dir / "compile_meta.json"
    submit_file = sku_dir / "submit.json"

    if not spec_file.is_file():
        raise FileNotFoundError(f"缺少 spec.json: {sku_dir}")

    spec = json.loads(spec_file.read_text(encoding="utf-8"))
    meta = json.loads(meta_file.read_text(encoding="utf-8")) if meta_file.is_file() else {}
    res_key = str(resolution or meta.get("resolution") or "4k").lower()

    prev_submit: dict[str, Any] = {}
    if submit_file.is_file():
        prev_submit = json.loads(submit_file.read_text(encoding="utf-8"))

    if clean_anchor and (not prompt_file.is_file() or not meta.get("clean_anchor")):
        template_text = DEFAULT_TEMPLATE_PATH.read_text(encoding="utf-8")
        compiled_prompt, compiled_meta = validate_spec_and_build_prompt(
            spec=spec,
            template_text=template_text,
            resolution=res_key,
            override_clean_anchor=True,
        )
        compiled_sha = hashlib.sha256(compiled_prompt.strip().encode("utf-8")).hexdigest()
        existing_tid_pre = str(prev_submit.get("task_id") or "").strip()
        existing_status_pre = str(prev_submit.get("status") or "").upper()
        if (
            not force_resubmit
            and existing_tid_pre
            and existing_status_pre in ("IN_PROGRESS", "QUEUED", "PROCESSING", "SUBMITTED")
            and prev_submit.get("prompt_sha256") != compiled_sha
        ):
            raise RuntimeError(
                f"{spec.get('sku_id') or sku_dir.name}: 上一个异步任务 ({existing_tid_pre}) 仍在途 ({existing_status_pre})，"
                "即使切换 --clean-anchor 也严禁抛弃旧任务重复扣费；请先运行不带 --clean-anchor 的同命令完成旧任务轮询。"
            )
        save_atomic_text(prompt_file, compiled_prompt)
        save_atomic_json(meta_file, compiled_meta)
        prompt_text = compiled_prompt.strip()
        meta = compiled_meta
    else:
        if not prompt_file.is_file():
            raise FileNotFoundError(f"缺少 prompt.txt，请先运行 compile-prompt（或传 --clean-anchor）: {sku_dir}")
        prompt_text = prompt_file.read_text(encoding="utf-8").strip()

    prompt_sha = hashlib.sha256(prompt_text.encode("utf-8")).hexdigest()

    sku_id = str(spec.get("sku_id") or sku_dir.name)
    out_name = sanitize_slug(str(spec.get("output_name") or meta.get("output_name") or sku_id))
    out_dir.mkdir(parents=True, exist_ok=True)
    final_png = out_dir / f"{out_name}.png"
    secrets = [s.api_key for s in sources]

    size = RESOLUTION_MAP.get(res_key, RESOLUTION_MAP["4k"])

    ref_paths = [Path(str(r["path"])).expanduser().resolve() for r in (spec.get("reference_images") or [])]
    if not (1 <= len(ref_paths) <= MAX_REFS):
        raise ValueError(f"{sku_id}: reference_images 数量非法 ({len(ref_paths)})")
    img_field_name = "image[]" if (len(ref_paths) > 1 and model.startswith("gpt-image")) else "image"
    files = [(img_field_name, rp) for rp in ref_paths]
    fallback_files = [("image", rp) for rp in ref_paths]

    prev_submit: dict[str, Any] = {}
    if submit_file.is_file():
        prev_submit = json.loads(submit_file.read_text(encoding="utf-8"))

    visual_retry_count = int(prev_submit.get("visual_retry_count") or 0)

    # 1. 若已有完成成品且未改变提示词与强制重提标记，直接跳过
    if (
        not force_resubmit
        and prev_submit.get("status") == "SUCCESS"
        and prev_submit.get("prompt_sha256") == prompt_sha
        and final_png.is_file()
    ):
        return {
            "sku_id": sku_id,
            "status": "SKIPPED_ALREADY_DONE",
            "output_path": str(final_png),
            "task_id": prev_submit.get("task_id"),
        }

    # 2. 检查是否已有在途或未下载的 task_id（绝不重复 POST 扣费）
    existing_tid = str(prev_submit.get("task_id") or "").strip()
    existing_status = str(prev_submit.get("status") or "").upper()
    active_src: CredentialSource | None = None
    items: list[dict[str, Any]] | None = None
    task_id = ""
    effective_quality = quality

    # 即使修改了 prompt，只要上一个异步 task 仍在途（IN_PROGRESS/QUEUED/SUBMITTED），也不得抛弃旧任务重提
    if not force_resubmit and existing_tid and existing_status in ("IN_PROGRESS", "QUEUED", "PROCESSING", "SUBMITTED"):
        if prev_submit.get("prompt_sha256") != prompt_sha:
            raise RuntimeError(
                f"{sku_id}: 上一个异步任务 ({existing_tid}) 仍在途 ({existing_status})，"
                "即使修改了提示词也严禁抛弃旧任务重复扣费；请先运行同命令完成旧任务轮询后再按需修订。"
            )
    if (
        not force_resubmit
        and existing_tid
        and existing_status not in ("FAILURE", "FAILED", "QA_TECH_FAILED")
        and prev_submit.get("prompt_sha256") == prompt_sha
    ):
        ordered_sources = select_credential_source(sources, prev_submit.get("credential_source"))
        task_id = existing_tid
        active_src = ordered_sources[0]
        poll_res = poll_task_until_done(active_src, task_id, max_wait_sec, poll_interval)
        if poll_res.get("status") == "SUCCESS":
            items = poll_res["items"]
        elif poll_res.get("status") == "FAILURE":
            prev_submit["status"] = "FAILURE"
            prev_submit["error"] = poll_res.get("error")
            save_atomic_json(submit_file, prev_submit)
            return {
                "sku_id": sku_id,
                "status": "FAILURE",
                "task_id": task_id,
                "error": prev_submit["error"],
            }
        else:
            prev_submit["status"] = poll_res.get("status", "IN_PROGRESS")
            save_atomic_json(submit_file, prev_submit)
            return {
                "sku_id": sku_id,
                "status": prev_submit["status"],
                "task_id": task_id,
                "message": "任务仍在队列生成中，请稍后再次执行相同命令恢复轮询（不会重复扣费）。",
            }
    elif not force_resubmit and existing_status == "SUBMITTING" and not existing_tid:
        raise RuntimeError(
            f"{sku_id}: 上次提交状态为 SUBMITTING 但未落盘 task_id，为防重复扣费已中止；"
            "请先在平台核查任务列表后，如确认未生成再加 --force-resubmit 重试。"
        )

    # 3. 发起新的 POST /v1/images/edits?async=true 与可选成图质检自动纠偏重绘闭环（最多 1 次纠偏）
    base_prompt_text = prompt_text
    raw_path = sku_dir / "raw_result.png"
    verify_res: dict[str, Any] = {}
    audit_res: dict[str, Any] | None = None
    qa_healed_once = False
    cur_force_resubmit = force_resubmit

    for qa_round in range(2):
        prompt_sha = hashlib.sha256(prompt_text.encode("utf-8")).hexdigest()
        if qa_round > 0 or items is None:
            items = None
            task_id = ""
            if existing_status in ("SUCCESS", "QA_TECH_FAILED", "QA_VISUAL_FAILED") and qa_round == 0:
                visual_retry_count += 1
                if visual_retry_count > 1 and not allow_extra_retry:
                    raise RuntimeError(
                        f"{sku_id}: 已触发整板重试上限（最多重试 1 次）。如确需额外重试，请显式传入 --allow-extra-retry。"
                    )

            save_atomic_json(
                submit_file,
                {
                    "sku_id": sku_id,
                    "status": "SUBMITTING",
                    "prompt_sha256": prompt_sha,
                    "model": model,
                    "size": size,
                    "visual_retry_count": visual_retry_count,
                    "qa_heal_round": qa_round,
                    "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
                },
            )
            last_err: Exception | None = None
            resp_obj: dict[str, Any] | None = None

            for src in sources:
                auth_failed_for_src = False
                for q in quality_candidates(model, quality):
                    fields = [
                        ("model", model),
                        ("prompt", prompt_text),
                        ("size", size),
                        ("quality", q),
                        ("n", "1"),
                    ]
                    if model.startswith("gpt-image-2.6"):
                        fields.append(("output_format", "png"))
                    elif not model.startswith("gpt-image-2.5"):
                        fields.append(("response_format", "url"))

                    endpoint = f"{src.origin}/v1/images/edits?async=true"
                    try:
                        try:
                            resp_obj = http_multipart(endpoint, src.api_key, fields, files, timeout=300)
                        except HttpApiError as e1:
                            if img_field_name == "image[]" and is_unknown_param_error(e1, "image"):
                                resp_obj = http_multipart(endpoint, src.api_key, fields, fallback_files, timeout=300)
                            elif is_unknown_param_error(e1, "output_format"):
                                resp_obj = http_multipart(
                                    endpoint, src.api_key, [kv for kv in fields if kv[0] != "output_format"], files, timeout=300
                                )
                            elif is_unknown_param_error(e1, "response_format"):
                                resp_obj = http_multipart(
                                    endpoint, src.api_key, [kv for kv in fields if kv[0] != "response_format"], files, timeout=300
                                )
                            else:
                                raise
                        active_src = src
                        effective_quality = q
                        break
                    except HttpApiError as e:
                        last_err = e
                        if e.status in (401, 403):
                            auth_failed_for_src = True
                            break
                        if is_quality_error(e):
                            continue
                        raise
                if resp_obj is not None:
                    break
                if auth_failed_for_src:
                    continue

            if resp_obj is None or active_src is None:
                err_msg = sanitize_text(str(last_err or "所有凭证源均提交失败"), secrets)
                save_atomic_json(
                    submit_file,
                    {
                        "sku_id": sku_id,
                        "status": "FAILURE",
                        "prompt_sha256": prompt_sha,
                        "visual_retry_count": visual_retry_count,
                        "error": err_msg,
                        "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
                    },
                )
                return {"sku_id": sku_id, "status": "FAILURE", "error": err_msg}

            sync_items = extract_image_items(resp_obj)
            if sync_items:
                items = sync_items
            else:
                task_id = extract_task_id(resp_obj)
                if not task_id:
                    raise RuntimeError(sanitize_text(f"{sku_id}: 接口既未直接返回图像也未返回 task_id: {resp_obj}", secrets))
                save_atomic_json(
                    submit_file,
                    {
                        "sku_id": sku_id,
                        "status": "IN_PROGRESS",
                        "task_id": task_id,
                        "credential_source": active_src.source_name,
                        "model": model,
                        "effective_quality": effective_quality,
                        "size": size,
                        "prompt_sha256": prompt_sha,
                        "visual_retry_count": visual_retry_count,
                        "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
                    },
                )
                poll_res = poll_task_until_done(active_src, task_id, max_wait_sec, poll_interval)
                if poll_res.get("status") == "SUCCESS":
                    items = poll_res["items"]
                elif poll_res.get("status") == "FAILURE":
                    save_atomic_json(
                        submit_file,
                        {
                            "sku_id": sku_id,
                            "status": "FAILURE",
                            "task_id": task_id,
                            "credential_source": active_src.source_name,
                            "prompt_sha256": prompt_sha,
                            "visual_retry_count": visual_retry_count,
                            "error": poll_res.get("error"),
                            "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
                        },
                    )
                    return {"sku_id": sku_id, "status": "FAILURE", "task_id": task_id, "error": poll_res.get("error")}
                else:
                    return {
                        "sku_id": sku_id,
                        "status": poll_res.get("status", "IN_PROGRESS"),
                        "task_id": task_id,
                        "message": "任务仍在处理中，可重新运行命令恢复轮询。",
                    }

        raw_bytes = download_image_bytes(items[0], secrets)
        tmp_raw = sku_dir / "raw_result.png.partial"
        tmp_raw.write_bytes(raw_bytes)
        with Image.open(io.BytesIO(raw_bytes)) as im:
            im.load()
            if im.format != "PNG":
                im.save(tmp_raw, format="PNG")
        tmp_raw.replace(raw_path)

        verify_res = verify_single_output(raw_path, expected_size=(size if enforce_exact_size else None))
        audit_res = None
        if verify_res["pass"] and vlm_audit and active_src is not None:
            audit_res = run_vlm_qa_audit(active_src, vlm_model, raw_path, ref_paths, spec, meta)

        qa_ok = verify_res["pass"] and (audit_res is None or audit_res.get("pass", False))
        if qa_ok:
            break

        # 首轮质检不通过 -> 注入具体缺陷纠偏重绘 1 次；第 2 轮仍不过则坚决拦截
        if qa_round == 0:
            qa_healed_once = True
            defect_notes: list[str] = []
            if not verify_res["pass"]:
                defect_notes.append("技术/白底检测缺陷：" + "、".join(verify_res.get("issues") or []))
            if audit_res and not audit_res.get("pass", False):
                if audit_res.get("issues"):
                    defect_notes.append("视觉核验问题：" + "、".join(audit_res["issues"]))
                if audit_res.get("fixInstruction"):
                    defect_notes.append("纠偏要求：" + audit_res["fixInstruction"])
            prompt_text = (
                base_prompt_text
                + "\n\n【成图质检纠偏重绘硬指令（必须严格修正上一版问题）】\n- "
                + "\n- ".join(defect_notes)
            )
            cur_force_resubmit = True
            continue

        fail_status = "QA_TECH_FAILED" if not verify_res["pass"] else "QA_VISUAL_FAILED"
        save_atomic_json(
            submit_file,
            {
                "sku_id": sku_id,
                "status": fail_status,
                "task_id": task_id or None,
                "credential_source": active_src.source_name if active_src else None,
                "prompt_sha256": prompt_sha,
                "visual_retry_count": visual_retry_count,
                "qa_healed_once": qa_healed_once,
                "raw_path": str(raw_path),
                "verify": verify_res,
                "vlm_audit": audit_res,
                "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
            },
        )
        return {
            "sku_id": sku_id,
            "status": fail_status,
            "task_id": task_id or None,
            "qa_healed_once": qa_healed_once,
            "raw_path": str(raw_path),
            "verify": verify_res,
            "vlm_audit": audit_res,
        }

    tmp_final = final_png.with_suffix(".png.partial")
    tmp_final.write_bytes(raw_path.read_bytes())
    tmp_final.replace(final_png)

    save_atomic_json(
        submit_file,
        {
            "sku_id": sku_id,
            "status": "SUCCESS",
            "task_id": task_id or None,
            "credential_source": active_src.source_name if active_src else None,
            "model": model,
            "effective_quality": effective_quality,
            "size": size,
            "prompt_sha256": prompt_sha,
            "visual_retry_count": visual_retry_count,
            "qa_healed_once": qa_healed_once,
            "output_path": str(final_png),
            "verify": verify_res,
            "vlm_audit": audit_res,
            "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        },
    )
    return {
        "sku_id": sku_id,
        "status": "SUCCESS",
        "task_id": task_id or None,
        "credential_source": active_src.source_name if active_src else None,
        "qa_healed_once": qa_healed_once,
        "output_path": str(final_png),
        "verify": verify_res,
        "vlm_audit": audit_res,
    }


def cmd_generate(args: argparse.Namespace) -> int:
    out_dir = Path(args.out_dir).expanduser().resolve()
    work_dir = Path(args.work_dir).expanduser().resolve() if args.work_dir else (out_dir / ".multiview_work")
    sku_dir = work_dir / sanitize_slug(args.sku_id)
    env_path = Path(args.env_file).expanduser().resolve() if args.env_file else None
    sources = load_credential_sources(env_path)

    res = generate_one_sku(
        sku_dir=sku_dir,
        out_dir=out_dir,
        sources=sources,
        model=args.model,
        quality=args.quality,
        resolution=args.resolution,
        max_wait_sec=args.max_wait_sec,
        poll_interval=args.poll_interval,
        force_resubmit=bool(args.force_resubmit),
        allow_extra_retry=bool(args.allow_extra_retry),
        enforce_exact_size=bool(args.enforce_exact_size),
        clean_anchor=bool(args.clean_anchor),
        vlm_audit=bool(getattr(args, "vlm_audit", False)),
        vlm_model=str(getattr(args, "vlm_model", "glm-5.3-flash") or "glm-5.3-flash"),
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("status") in ("SUCCESS", "SKIPPED_ALREADY_DONE") else 1


def is_adaptive_backoff_text(text: str) -> str:
    low = (text or "").lower()
    if any(k in low for k in ("429", "rate limit", "ratelimit", "too many requests", "throttle", "限流")):
        return "429_rate_limit"
    if any(k in low for k in ("500", "502", "503", "504", "bad gateway", "service unavailable", "gateway timeout", "overloaded")):
        return "5xx_upstream"
    if any(k in low for k in ("timed out", "timeout", "超时")):
        return "timeout"
    return ""


def classify_adaptive_backoff_error(exc: BaseException) -> str:
    if isinstance(exc, HttpApiError):
        if exc.status == 429:
            return "http_429"
        if exc.status >= 500:
            return f"http_{exc.status}"
    if isinstance(exc, TimeoutError):
        return "timeout"
    return is_adaptive_backoff_text(str(exc))


def classify_adaptive_backoff_result(res: dict[str, Any]) -> str:
    status = str(res.get("status") or "").upper()
    if status == "IN_PROGRESS":
        return "poll_timeout"
    if status in ("FAILURE", "ERROR"):
        return is_adaptive_backoff_text(str(res.get("error") or ""))
    return ""


class AdaptiveConcurrencyGate:
    """轻量线程安全自适应并发门控：默认满额运行，遇 429/5xx/超时阶梯降速，连续稳定成功后平滑回升。"""

    def __init__(self, target_limit: int, min_limit: int = 1, step_up_threshold: int = 6) -> None:
        clamped = max(1, min(int(target_limit), MAX_BATCH_CONCURRENCY))
        self.target_limit = clamped
        self.min_limit = max(1, min(int(min_limit), clamped))
        self.current_limit = clamped
        self.active_count = 0
        self.success_streak = 0
        self.throttle_count = 0
        self.step_up_threshold = max(2, int(step_up_threshold))
        self.note = ""
        self._cond = threading.Condition()

    def acquire(self) -> None:
        with self._cond:
            while self.active_count >= self.current_limit:
                self._cond.wait(timeout=0.5)
            self.active_count += 1

    def release(self) -> None:
        with self._cond:
            if self.active_count > 0:
                self.active_count -= 1
            self._cond.notify_all()

    def on_problem(self, reason: str = "") -> tuple[int, bool, str]:
        with self._cond:
            self.success_streak = 0
            self.throttle_count += 1
            prev = self.current_limit
            next_limit = max(self.min_limit, prev // 2) if prev > self.min_limit else self.min_limit
            stepped_down = next_limit < prev
            self.current_limit = next_limit
            if stepped_down:
                self.note = f"触发限流/异常({reason or 'backoff'})，并发阶梯下调 {prev}->{next_limit}"
            else:
                self.note = f"维持保底并发 {next_limit}（{reason or 'backoff'}）"
            self._cond.notify_all()
            return self.current_limit, stepped_down, self.note

    def on_success(self) -> tuple[int, bool, str]:
        with self._cond:
            self.success_streak += 1
            stepped_up = False
            if self.current_limit < self.target_limit and self.success_streak >= self.step_up_threshold:
                prev = self.current_limit
                step = max(1, (self.target_limit - prev + 3) // 4)
                self.current_limit = min(self.target_limit, prev + step)
                self.success_streak = 0
                stepped_up = self.current_limit > prev
                if stepped_up:
                    self.note = f"连续稳定成功，并发平滑回升 {prev}->{self.current_limit}"
            elif self.current_limit == self.target_limit and self.note:
                self.note = f"已恢复目标并发 {self.target_limit}"
            self._cond.notify_all()
            return self.current_limit, stepped_up, self.note

    def snapshot(self) -> dict[str, Any]:
        with self._cond:
            return {
                "target_concurrency": self.target_limit,
                "effective_concurrency": self.current_limit,
                "active_workers": self.active_count,
                "throttle_count": self.throttle_count,
                "note": self.note,
            }


def cmd_batch(args: argparse.Namespace) -> int:
    out_dir = Path(args.out_dir).expanduser().resolve()
    work_dir = Path(args.work_dir).expanduser().resolve() if args.work_dir else (out_dir / ".multiview_work")
    env_path = Path(args.env_file).expanduser().resolve() if args.env_file else None
    sources = load_credential_sources(env_path)
    if not sources:
        raise RuntimeError("未找到可用的生图 API 凭证，请先运行 doctor 检查配置")

    batch_limit = min(max(1, int(args.batch_size)), MAX_BATCH_SIZE)
    concurrency = min(max(1, int(args.concurrency)), MAX_BATCH_CONCURRENCY)

    candidates = sorted(
        [
            d for d in work_dir.iterdir()
            if d.is_dir()
            and not d.name.startswith(".")
            and (d / "spec.json").is_file()
            and (bool(args.clean_anchor) or (d / "prompt.txt").is_file())
        ],
        key=natural_sort_key,
    )
    if args.sku_ids:
        target_set = {sanitize_slug(s) for s in args.sku_ids}
        candidates = [d for d in candidates if d.name in target_set]

    # 检测交付输出文件名碰撞，防止不同 SKU 静默覆盖同一张 PNG
    seen_out_names: dict[str, str] = {}
    for d in candidates:
        sp = json.loads((d / "spec.json").read_text(encoding="utf-8"))
        out_n = sanitize_slug(str(sp.get("output_name") or sp.get("sku_id") or d.name))
        if out_n in seen_out_names and seen_out_names[out_n] != d.name:
            raise ValueError(f"SKU '{d.name}' 与 '{seen_out_names[out_n]}' 的输出文件名 '{out_n}.png' 冲突，请修改其中一个 output_name")
        seen_out_names[out_n] = d.name

    # 未传 --force-resubmit 时跳过已完成且成品存在的 SKU，方便补跑失败/未完成项
    pending: list[Path] = []
    for d in candidates:
        sub_file = d / "submit.json"
        if not args.force_resubmit and sub_file.is_file():
            sub = json.loads(sub_file.read_text(encoding="utf-8"))
            out_p = Path(str(sub.get("output_path") or ""))
            if sub.get("status") == "SUCCESS" and out_p.is_file():
                continue
        pending.append(d)

    current_batch = pending[:batch_limit]
    gate = AdaptiveConcurrencyGate(concurrency)
    results: list[dict[str, Any]] = []
    if current_batch:
        max_workers = max(1, min(concurrency, len(current_batch)))

        def run_one_with_gate(sku_dir: Path) -> dict[str, Any]:
            gate.acquire()
            try:
                res = generate_one_sku(
                    sku_dir,
                    out_dir,
                    sources,
                    args.model,
                    args.quality,
                    args.resolution,
                    args.max_wait_sec,
                    args.poll_interval,
                    bool(args.force_resubmit),
                    bool(args.allow_extra_retry),
                    bool(args.enforce_exact_size),
                    bool(args.clean_anchor),
                    bool(getattr(args, "vlm_audit", False)),
                    str(getattr(args, "vlm_model", "glm-5.3-flash") or "glm-5.3-flash"),
                )
            except Exception as e:
                reason = classify_adaptive_backoff_error(e)
                if reason:
                    cur_lim, stepped_down, note = gate.on_problem(reason)
                    if stepped_down:
                        print(f"[batch-throttle] {sku_dir.name}: {note}（有效并发={cur_lim}）", file=sys.stderr, flush=True)
                raise
            else:
                res_reason = classify_adaptive_backoff_result(res)
                if res_reason:
                    cur_lim, stepped_down, note = gate.on_problem(res_reason)
                    if stepped_down:
                        print(f"[batch-throttle] {sku_dir.name}: {note}（有效并发={cur_lim}）", file=sys.stderr, flush=True)
                else:
                    cur_lim, stepped_up, note = gate.on_success()
                    if stepped_up:
                        print(f"[batch-recovery] {sku_dir.name}: {note}（有效并发={cur_lim}）", file=sys.stderr, flush=True)
                return res
            finally:
                gate.release()

        with concurrent.futures.ThreadPoolExecutor(max_workers=max_workers) as pool:
            futs = {pool.submit(run_one_with_gate, sku_dir): sku_dir.name for sku_dir in current_batch}
            done_count = 0
            total_count = len(current_batch)
            for fut in concurrent.futures.as_completed(futs):
                sku_name = futs[fut]
                done_count += 1
                try:
                    item_res = fut.result()
                    results.append(item_res)
                    item_status = item_res.get("status", "UNKNOWN")
                except Exception as e:
                    item_status = "ERROR"
                    results.append(
                        {
                            "sku_id": sku_name,
                            "status": "ERROR",
                            "error": sanitize_text(str(e), [s.api_key for s in sources]),
                        }
                    )
                snap = gate.snapshot()
                note_suffix = f" | {snap['note']}" if snap["note"] else ""
                print(
                    f"[batch] {done_count}/{total_count} {sku_name} -> {item_status} | "
                    f"有效并发={snap['effective_concurrency']}/{snap['target_concurrency']}{note_suffix}",
                    file=sys.stderr,
                    flush=True,
                )

    results.sort(key=lambda r: str(r.get("sku_id", "")))
    counts = {
        "total_ready": len(candidates),
        "dispatched_this_batch": len(current_batch),
        "remaining_after_batch": max(0, len(pending) - len(current_batch)),
        "success": sum(1 for r in results if r.get("status") in ("SUCCESS", "SKIPPED_ALREADY_DONE")),
        "in_progress": sum(1 for r in results if r.get("status") == "IN_PROGRESS"),
        "failed": sum(1 for r in results if r.get("status") not in ("SUCCESS", "SKIPPED_ALREADY_DONE", "IN_PROGRESS")),
    }
    status_doc = {
        "counts": counts,
        "concurrency": gate.snapshot(),
        "out_dir": str(out_dir),
        "results": results,
        "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
    }
    save_atomic_json(work_dir / "batch_status.json", status_doc)
    print(json.dumps(status_doc, ensure_ascii=False, indent=2))
    return 0 if counts["failed"] == 0 and counts["in_progress"] == 0 else 1


def cmd_verify(args: argparse.Namespace) -> int:
    targets: list[Path] = []
    extra_non_png_files: list[str] = []
    if args.image:
        targets.append(Path(args.image).expanduser().resolve())
    if args.dir:
        root = Path(args.dir).expanduser().resolve()
        if not root.is_dir():
            raise FileNotFoundError(f"验收目录不存在: {root}")
        for f in sorted(root.iterdir(), key=natural_sort_key):
            if f.name.startswith("."):
                continue
            if f.is_file() and f.suffix.lower() == ".png":
                targets.append(f)
            else:
                extra_non_png_files.append(f.name)
    if not targets and not extra_non_png_files:
        raise ValueError("请提供 --image 或 --dir")

    exp_key = (args.expected_resolution or "any").lower()
    expected_size = RESOLUTION_MAP.get(exp_key, "any")
    reports = [verify_single_output(p, expected_size=expected_size) for p in targets]
    summary = {
        "total": len(reports),
        "passed": sum(1 for r in reports if r["pass"]),
        "failed": sum(1 for r in reports if not r["pass"]),
        "extra_non_png_files": extra_non_png_files,
        "dir_clean": len(extra_non_png_files) == 0,
        "reports": reports,
    }
    print(json.dumps(summary, ensure_ascii=False, indent=2))
    return 0 if summary["failed"] == 0 and len(extra_non_png_files) == 0 else 1


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="物品多视图（16:9）批产与技术验收工具")
    sub = p.add_subparsers(dest="cmd", required=True)

    p_doc = sub.add_parser("doctor", help="探测网关与多凭证可用性")
    p_doc.add_argument("--env-file", help="可选指定环境配置文件路径")
    p_doc.set_defaults(func=cmd_doctor)

    p_scan = sub.add_parser("scan", help="清点单品或批量商品文件夹的 1–10 张参考图")
    p_scan.add_argument("--images", nargs="+", help="单品模式的参考图片路径列表")
    p_scan.add_argument("--input-dir", help="批量模式的商品根目录（含子文件夹或单品目录）")
    p_scan.add_argument("--sku-id", help="单品模式指定的 SKU 标识")
    p_scan.add_argument("--work-dir", required=True, help="隔离的工作目录（用于存放 scan.json 等过程文件）")
    p_scan.set_defaults(func=cmd_scan)

    p_cmp = sub.add_parser("compile-prompt", help="校验 spec.json 并渲染 16:9 提示词")
    p_cmp.add_argument("--spec", help="spec.json 文件路径")
    p_cmp.add_argument("--work-dir", help="工作根目录（配合 --sku-id 使用）")
    p_cmp.add_argument("--sku-id", help="SKU 标识")
    p_cmp.add_argument("--template", help="可选自定义模板路径")
    p_cmp.add_argument("--resolution", default="4k", choices=list(RESOLUTION_MAP.keys()))
    p_cmp.add_argument("--no-text", action="store_true", help="输出纯净无字版提示词")
    p_cmp.add_argument("--clean-anchor", action="store_true", help="防展板串字净板模式（强制无字 + 极简弱分隔留白，供下游作 Picture 1 视觉锚点）")
    p_cmp.add_argument("--keep-wearer", action="store_true", help="显式保留穿戴模特/宠物")
    p_cmp.set_defaults(func=cmd_compile_prompt)

    p_gen = sub.add_parser("generate", help="异步生成单个商品的 16:9 多视图 PNG")
    p_gen.add_argument("--work-dir", help="工作目录（省略时默认为 <out_dir>/.multiview_work）")
    p_gen.add_argument("--sku-id", required=True)
    p_gen.add_argument("--out-dir", required=True, help="纯净成品输出目录（仅落盘 .png）")
    p_gen.add_argument("--env-file", help="可选指定 env 配置文件")
    p_gen.add_argument("--model", default=DEFAULT_MODEL)
    p_gen.add_argument("--quality", default=DEFAULT_QUALITY)
    p_gen.add_argument("--resolution", default=None, choices=list(RESOLUTION_MAP.keys()))
    p_gen.add_argument("--max-wait-sec", type=int, default=360)
    p_gen.add_argument("--poll-interval", type=int, default=5)
    p_gen.add_argument("--force-resubmit", action="store_true", help="忽略已有成功记录或卡死提交强行重提")
    p_gen.add_argument("--allow-extra-retry", action="store_true", help="突破单品最多整板重试1次限制")
    p_gen.add_argument("--enforce-exact-size", action="store_true", help="严格要求输出像素等于目标档位（如 3840x2160）")
    p_gen.add_argument("--clean-anchor", action="store_true", help="防展板串字净板模式（强制无字 + 极简弱分隔留白）")
    p_gen.add_argument("--vlm-audit", action="store_true", help="成图后调用多模态视觉模型终审 Logo/文字/防串标，不通过自动纠偏重绘 1 次")
    p_gen.add_argument("--vlm-model", default="glm-5.3-flash", help="VLM 视觉终审模型（默认 glm-5.3-flash）")
    p_gen.set_defaults(func=cmd_generate)

    p_bat = sub.add_parser("batch", help="批量并发执行多商品生成（每批最多 50 个，默认 50 并发含自适应降速）")
    p_bat.add_argument("--work-dir", help="工作目录（省略时默认为 <out_dir>/.multiview_work）")
    p_bat.add_argument("--out-dir", required=True)
    p_bat.add_argument("--sku-ids", nargs="+", help="可选仅运行指定的 SKU 列表（防止补跑时拉入下一批）")
    p_bat.add_argument("--env-file", help="可选指定 env 配置文件")
    p_bat.add_argument("--batch-size", type=int, default=50)
    p_bat.add_argument("--concurrency", type=int, default=DEFAULT_BATCH_CONCURRENCY, help=f"并发数（默认 {DEFAULT_BATCH_CONCURRENCY}，允许范围 1..{MAX_BATCH_CONCURRENCY}，含自适应限流降速）")
    p_bat.add_argument("--model", default=DEFAULT_MODEL)
    p_bat.add_argument("--quality", default=DEFAULT_QUALITY)
    p_bat.add_argument("--resolution", default=None, choices=list(RESOLUTION_MAP.keys()))
    p_bat.add_argument("--max-wait-sec", type=int, default=360)
    p_bat.add_argument("--poll-interval", type=int, default=5)
    p_bat.add_argument("--force-resubmit", action="store_true")
    p_bat.add_argument("--allow-extra-retry", action="store_true")
    p_bat.add_argument("--enforce-exact-size", action="store_true")
    p_bat.add_argument("--clean-anchor", action="store_true", help="防展板串字净板模式（强制无字 + 极简弱分隔留白）")
    p_bat.add_argument("--vlm-audit", action="store_true", help="成图后调用多模态视觉模型终审 Logo/文字/防串标，不通过自动纠偏重绘 1 次")
    p_bat.add_argument("--vlm-model", default="glm-5.3-flash", help="VLM 视觉终审模型（默认 glm-5.3-flash）")
    p_bat.set_defaults(func=cmd_batch)

    p_ver = sub.add_parser("verify", help="对成品图执行 16:9、底色与交付目录纯净度校验")
    p_ver.add_argument("--image", help="单张待检图片路径")
    p_ver.add_argument("--dir", help="待检成品目录（忽略隐藏子目录，检测非 .png 杂文件）")
    p_ver.add_argument("--expected-resolution", default="any", choices=["any", "4k", "2k", "1k"])
    p_ver.set_defaults(func=cmd_verify)

    return p


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    try:
        return int(args.func(args))
    except Exception as e:
        print(json.dumps({"error": str(e)}, ensure_ascii=False, indent=2), file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
