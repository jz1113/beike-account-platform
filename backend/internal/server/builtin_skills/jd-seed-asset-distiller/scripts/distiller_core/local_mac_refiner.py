#!/usr/bin/env python3
"""
本机 Mac Apple Silicon (M4 MPS + Apple Vision) 零 API 费离线视觉精修与质检引擎。

提供两大核心能力（全程本机免费运行，绝不消耗云端 GPU 或付费 API）：
1. refine_poses_local: 基于本地 SigLIP-SO400M + 剪影/几何特征重分类全量动作线稿为 7 池
   (人物全身 / 人物上半身 / 人物下半身 / 人物坐姿 / 手部特写 / 静物构图 / 地面构图)，
   精准拆分上半身（适配帽/衣/围巾）与下半身（适配裤/鞋），并纠偏误入 手部特写/ 的纯平铺静物；
2. audit_scenes_local: 基于 SigLIP-SO400M 语义缺陷打分 + OpenCV 羽化断层特征 + Apple Vision 人体残影探针，
   对 场景/ 全部空镜图做零成本全景质检，将存在人形贴纸洞/明显抠图接缝/人物残影的坏图安全隔离至 .quarantine_bad_scenes/，
   同步清理 规则/场景索引.json 并重算组内视角序号，保持 validate-dynamic 100% PASS。
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import shutil
import subprocess
import time
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any

from PIL import Image

from . import pack_ops, schema_and_recipes

DEFAULT_LOCAL_SIGLIP_MODEL = os.environ.get("LOCAL_SIGLIP_MODEL", "").strip()
DEFAULT_LOCAL_SIGLIP_DIR = Path.home() / ".cache" / "jd-seed-asset-distiller" / "siglip-so400m-patch14-384"
_MODELSCOPE_SIGLIP_BASE = "https://modelscope.cn/models/AI-ModelScope/siglip-so400m-patch14-384/resolve/master"
_MODELSCOPE_SIGLIP_FILES = (
    "config.json",
    "preprocessor_config.json",
    "special_tokens_map.json",
    "spiece.model",
    "tokenizer.json",
    "tokenizer_config.json",
    "model.safetensors",
)

# 校准后的动作线稿 10 组二元对比锚点（含双人并排、纯鞋无腿、服饰细节特写）
POSE_CONTRAST_PAIRS: tuple[tuple[str, str], ...] = (
    # 0 (empty_prod): 空衣物/产品 vs 有头身肢体的人物或BJD人台
    (
        "a line drawing of an empty folded garment, jacket, hat, bag, or shoe product by itself with no human wearing it",
        "a line drawing of a person or mannequin figure, body, head, torso, arms, or legs",
    ),
    # 1 (is_hand): 纯手部特写 vs 无人手单品
    (
        "close-up line drawing of human hands and fingers holding, gripping, or touching an object",
        "line drawing of clothing, jacket, shoes, or product alone with no human hands or fingers",
    ),
    # 2 (has_head): 含头脸颈肩 vs 无头肩
    (
        "line drawing showing a human mannequin head, face, neck, and shoulders",
        "line drawing with no head and no shoulders, only lower legs or shoes or object",
    ),
    # 3 (pure_legs): 纯下肢腿脚/鞋袜特写 vs 含头肩上身
    (
        "close-up line drawing of only lower body legs, knees, ankles, and feet or shoes without a head",
        "line drawing showing a head, shoulders, and upper torso of a person",
    ),
    # 4 (seated): 坐姿/蹲姿 vs 站姿
    (
        "line drawing of a person sitting, seated, crouching, or squatting with bent knees",
        "line drawing of a person standing straight upright",
    ),
    # 5 (full_feet): 从头到脚全身立姿 vs 腰臀截断半身上身
    (
        "full-body head-to-toe line drawing of a standing mannequin showing complete legs, ankles, and feet or shoes at the bottom",
        "half-body upper torso line drawing of a mannequin cropped at the waist or thighs with no feet and no shoes",
    ),
    # 6 (dual_mannequin): 双人/双假人并排线稿 vs 单人独立线稿
    (
        "line drawing of two mannequins or two people standing side by side together",
        "line drawing of a single person or one mannequin alone",
    ),
    # 7 (no_leg_shoe): 纯鞋无腿静物摆拍 vs 含人体小腿/脚踝穿着鞋
    (
        "line drawing of an empty pair of shoes, sneakers, or slippers alone by themselves with no human legs or ankles",
        "line drawing of human legs, calves, knees, and ankles wearing shoes or socks",
    ),
    # 8 (garment_detail): 服饰局部细节特写（领口/拉链/口袋/袖口/防水面料） vs 整件静物摆拍
    (
        "close-up detail line drawing of clothing collar, zipper, pocket, sleeve cuff, waterproof fabric, or hand touching jacket pocket",
        "full whole standalone object, bottle, lamp, shoe pair, or completely folded whole garment flatlay seen in full",
    ),
    # 9 (fig_present): 明显头肩躯干人像（含背包背影） vs 局部特写/独立单品
    (
        "line drawing of a person or mannequin figure with head, shoulders, torso, or backpack",
        "close-up macro detail of fabric pocket zipper or standalone shoe object without a full torso and head",
    ),
)

# 校准后的空镜 5 组二元对比锚点（前 4 组用于 10/10 瑕疵隔离 + 14/14 干净零误杀；第 5 组顺带纠偏室内外错放）
SCENE_CONTRAST_PAIRS: tuple[tuple[str, str], ...] = (
    # 0 (bad_ps): 人形贴纸洞 / P 图拼贴块
    (
        "a badly photoshopped photo with an obvious unnatural blurry human-shaped cutout hole or pasted patch in the middle",
        "a completely natural, authentic, unedited real-world photograph with consistent focus and seamless background",
    ),
    # 1 (seam): 明显羽化接缝 / 虚实断层
    (
        "an edited background with an awkward feathered seam, smeared ghost outline, or mismatched sharp patch over blurry scenery",
        "a clean real photograph with natural smooth optics, coherent textures, and no editing seams",
    ),
    # 2 (inpaint_art): AI 重绘畸变 / 涂抹人形残影
    (
        "an AI inpainting artifact with distorted, melted, smudged, or phantom human silhouette left in the scenery",
        "a crisp natural architectural or outdoor landscape photograph with zero artifacts",
    ),
    # 3 (has_person): 残留明显人物主体
    (
        "a photograph containing a visible person, human figure, body, or face",
        "a completely empty scene photograph with zero people and no human figures",
    ),
    # 4 (is_indoor): 室内环境 vs 户外环境（零额外成本纠偏室内试衣间误入室外/目录）
    (
        "an indoor interior photograph inside a room, store, fitting room, hallway, mall, gym, or studio with ceiling, indoor walls, mirrors, or indoor lighting",
        "an outdoor exterior photograph taken outside in open air with sky, trees, street, sidewalk, park, mountains, or building exterior",
    ),
)

_SWIFT_SCENE_PROBE_SRC = r"""
import Foundation
import Vision
import AppKit

let args = Array(CommandLine.arguments.dropFirst())
var results: [[String: Any]] = []
for path in args {
    let url = URL(fileURLWithPath: path)
    var hasBody = false
    var maxConf: Float = 0.0
    var joints = 0
    if let img = NSImage(contentsOf: url),
       let cg = img.cgImage(forProposedRect: nil, context: nil, hints: nil) {
        let req = VNDetectHumanBodyPoseRequest()
        let handler = VNImageRequestHandler(cgImage: cg, options: [:])
        try? handler.perform([req])
        if let obs = req.results?.first {
            if let allPts = try? obs.recognizedPoints(.all) {
                for (_, pt) in allPts where pt.confidence >= 0.30 {
                    joints += 1
                    if pt.confidence > maxConf { maxConf = pt.confidence }
                }
            }
            if joints >= 5 && maxConf >= 0.45 {
                hasBody = true
            }
        }
    }
    results.append(["path": path, "has_body": hasBody, "joints": joints, "max_conf": Double(maxConf)])
}
if let data = try? JSONSerialization.data(withJSONObject: results, options: []),
   let txt = String(data: data, encoding: .utf8) {
    print(txt)
} else {
    print("[]")
}
"""


def _ensure_local_siglip_dir(target_dir: Path = DEFAULT_LOCAL_SIGLIP_DIR) -> Path:
    """国内 ModelScope CDN 直连预置/缓存 SigLIP-SO400M 至本地目录，断网/限速时秒级复用。"""
    target_dir.mkdir(parents=True, exist_ok=True)
    if (target_dir / "model.safetensors").is_file() and (target_dir / "config.json").is_file() and (target_dir / "model.safetensors").stat().st_size >= 3_500_000_000:
        return target_dir
    for fname in _MODELSCOPE_SIGLIP_FILES:
        dst = target_dir / fname
        if dst.is_file() and dst.stat().st_size > 0 and (fname != "model.safetensors" or dst.stat().st_size >= 3_500_000_000):
            continue
        tmp = target_dir / f".{fname}.part"
        url = f"{_MODELSCOPE_SIGLIP_BASE}/{fname}"
        subprocess.run(["curl", "-fL", "--retry", "3", "-C", "-", "-o", str(tmp), url], check=True)
        os.replace(tmp, dst)
    return target_dir


class LocalSiglipScorer:
    """本机 Mac Apple Silicon (MPS float16 / CPU) SigLIP 零样本批量打分器。"""

    def __init__(self, model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL) -> None:
        import torch
        from transformers import AutoModel, AutoProcessor

        self.torch = torch
        if hasattr(torch.backends, "mps") and torch.backends.mps.is_available():
            self.device = torch.device("mps")
            self.dtype = torch.float16
        else:
            self.device = torch.device("cpu")
            self.dtype = torch.float32
        resolved = str(_ensure_local_siglip_dir()) if (not model_id or not Path(model_id).exists()) else model_id
        self.model_id = resolved
        self.processor = AutoProcessor.from_pretrained(resolved, local_files_only=True)
        self.model = AutoModel.from_pretrained(resolved, dtype=self.dtype, local_files_only=True).to(self.device).eval()
        self._text_cache: dict[tuple[str, ...], Any] = {}

    def encode_texts(self, prompts: list[str] | tuple[str, ...]) -> Any:
        key = tuple(prompts)
        if key in self._text_cache:
            return self._text_cache[key]
        with self.torch.no_grad():
            inputs = self.processor(
                text=list(prompts),
                padding="max_length",
                truncation=True,
                return_tensors="pt",
            ).to(self.device)
            feats = self.model.get_text_features(**inputs)
            feats = feats / feats.norm(p=2, dim=-1, keepdim=True)
            self._text_cache[key] = feats
            return feats

    def encode_images(self, pil_imgs: list[Image.Image]) -> Any:
        with self.torch.no_grad():
            inputs = self.processor(images=pil_imgs, return_tensors="pt").to(self.device)
            if self.dtype == self.torch.float16 and "pixel_values" in inputs:
                inputs["pixel_values"] = inputs["pixel_values"].to(dtype=self.dtype)
            feats = self.model.get_image_features(**inputs)
            feats = feats.to(dtype=self.dtype)
            feats = feats / feats.norm(p=2, dim=-1, keepdim=True)
            return feats

    def score_contrastive_pairs(
        self,
        image_paths: list[Path],
        pairs: list[tuple[str, str]] | tuple[tuple[str, str], ...],
        *,
        batch_size: int = 32,
    ) -> list[list[float]]:
        """对每组 (pos, neg) 二元对比提示词计算差值分数 (sim_pos - sim_neg) * 100。"""
        flat_texts = [t for p in pairs for t in p]
        txt_feats = self.encode_texts(flat_texts)
        n_pairs = len(pairs)
        out: list[list[float]] = []
        for idx0 in range(0, len(image_paths), max(1, batch_size)):
            chunk = image_paths[idx0 : idx0 + max(1, batch_size)]
            pil_imgs: list[Image.Image] = []
            valid_idx: list[int] = []
            for i_c, p in enumerate(chunk):
                try:
                    with Image.open(p) as im:
                        pil_imgs.append(im.convert("RGB"))
                        valid_idx.append(i_c)
                except Exception:
                    pass
            chunk_scores: list[list[float]] = [[0.0] * n_pairs for _ in chunk]
            if pil_imgs:
                img_feats = self.encode_images(pil_imgs).to(txt_feats.dtype)
                sim = (img_feats @ txt_feats.T).float().cpu().numpy() * 100.0
                for row_i, orig_i in enumerate(valid_idx):
                    row = sim[row_i]
                    chunk_scores[orig_i] = [float(row[2 * k] - row[2 * k + 1]) for k in range(n_pairs)]
            out.extend(chunk_scores)
        return out

    def score_image_groups(
        self,
        image_paths: list[Path],
        group_prompts: dict[str, tuple[str, ...]],
        *,
        batch_size: int = 32,
        agg: str = "mean",
    ) -> list[dict[str, float]]:
        group_names = list(group_prompts.keys())
        flat_prompts: list[str] = []
        slices: list[tuple[str, int, int]] = []
        for g in group_names:
            ps = group_prompts[g]
            start = len(flat_prompts)
            flat_prompts.extend(ps)
            slices.append((g, start, len(flat_prompts)))
        txt_feats = self.encode_texts(flat_prompts)
        logit_scale = self.model.logit_scale.exp().item() if hasattr(self.model, "logit_scale") else 100.0
        logit_bias = self.model.logit_bias.item() if hasattr(self.model, "logit_bias") else -10.0

        out: list[dict[str, float]] = []
        for idx0 in range(0, len(image_paths), max(1, batch_size)):
            chunk = image_paths[idx0 : idx0 + max(1, batch_size)]
            pil_imgs: list[Image.Image] = []
            valid_idx: list[int] = []
            for i_c, p in enumerate(chunk):
                try:
                    with Image.open(p) as im:
                        pil_imgs.append(im.convert("RGB"))
                        valid_idx.append(i_c)
                except Exception:
                    pass
            chunk_scores: list[dict[str, float]] = [{g: 0.0 for g in group_names} for _ in chunk]
            if pil_imgs:
                img_feats = self.encode_images(pil_imgs)
                logits = (img_feats @ txt_feats.T) * logit_scale + logit_bias
                probs = self.torch.sigmoid(logits).float().cpu().numpy()
                for row_i, orig_i in enumerate(valid_idx):
                    row = probs[row_i]
                    res_d: dict[str, float] = {}
                    for g, st, ed in slices:
                        vals = row[st:ed]
                        res_d[g] = float(vals.max() if agg == "max" else vals.mean())
                    chunk_scores[orig_i] = res_d
            out.extend(chunk_scores)
        return out


def _ensure_scene_body_probe_bin() -> Path | None:
    """按需将场景人体残影 Swift 探针编译并缓存到 ~/.cache/jd-seed-asset-distiller/。"""
    try:
        if subprocess.run(["which", "swiftc"], capture_output=True).returncode != 0:
            return None
        cache_dir = Path.home() / ".cache" / "jd-seed-asset-distiller"
        cache_dir.mkdir(parents=True, exist_ok=True)
        h8 = hashlib.sha256(_SWIFT_SCENE_PROBE_SRC.encode("utf-8")).hexdigest()[:8]
        bin_p = cache_dir / f"scene_body_probe_{h8}_arm64"
        if bin_p.is_file() and os.access(bin_p, os.X_OK):
            return bin_p
        src_p = cache_dir / f"scene_body_probe_{h8}.swift"
        src_p.write_text(_SWIFT_SCENE_PROBE_SRC, encoding="utf-8")
        res = subprocess.run(["swiftc", "-O", str(src_p), "-o", str(bin_p)], capture_output=True, text=True)
        src_p.unlink(missing_ok=True)
        return bin_p if (res.returncode == 0 and bin_p.is_file()) else None
    except Exception:
        return None


def _run_scene_body_probe(bin_p: Path | None, image_paths: list[Path], chunk_size: int = 80) -> dict[str, dict[str, Any]]:
    out: dict[str, dict[str, Any]] = {}
    if bin_p is None or not image_paths:
        return out
    for i in range(0, len(image_paths), chunk_size):
        batch = image_paths[i : i + chunk_size]
        try:
            cp = subprocess.run(
                [str(bin_p), *[str(p) for p in batch]],
                capture_output=True,
                text=True,
                timeout=120,
            )
            if cp.returncode == 0 and cp.stdout.strip():
                arr = json.loads(cp.stdout.strip())
                if isinstance(arr, list):
                    for item in arr:
                        if isinstance(item, dict) and item.get("path"):
                            out[str(item["path"])] = item
        except Exception:
            pass
    return out


def _top12_ink_ratio(img_path: Path) -> float:
    """快速测量图像顶部 12% 区域线条占比（用于区分截断人体小腿与纯鞋无腿静物）。"""
    try:
        import numpy as np

        with Image.open(img_path) as im_raw:
            gray = im_raw.convert("L").resize((120, 160), Image.Resampling.BILINEAR if hasattr(Image, "Resampling") else Image.BILINEAR)
        arr = np.asarray(gray)
        return float((arr[: max(1, int(arr.shape[0] * 0.12)), :] < 220).mean())
    except Exception:
        return 0.05


def _is_dual_mannequin_wireframe(
    img_path: Path,
    *,
    empty_prod: float,
    dual_score: float,
    no_leg_shoe: float,
) -> tuple[bool, str]:
    """结合双峰分隔谷与 SigLIP 双人语义判定单图是否误含双人并排假人。"""
    if no_leg_shoe >= 0.8 or empty_prod >= 3.5:
        return False, ""
    try:
        import numpy as np
        from . import pose_distiller

        with Image.open(img_path) as im_raw:
            gray = im_raw.convert("L").resize((240, 320), Image.Resampling.BILINEAR if hasattr(Image, "Resampling") else Image.BILINEAR)
        arr = np.asarray(gray)
    except Exception:
        return False, ""

    is_split, split_c = pose_distiller._detect_dual_mannequin_split(arr)
    if is_split and dual_score >= 2.2:
        return True, f"pixel_split(c={split_c},dual={dual_score:+.2f})"

    if dual_score >= 2.8:
        h, w = arr.shape[:2]
        ink = arr < 215
        tot = int(ink.sum())
        if tot >= 180:
            xs = np.where(ink.any(axis=0))[0]
            span_w = (int(xs[-1] - xs[0]) / float(w)) if len(xs) >= 2 else 0.0
            if span_w >= 0.50:
                col_ratio = ink.mean(axis=0)
                x0, x1 = int(w * 0.35), int(w * 0.65)
                mid_slice = col_ratio[x0:x1]
                valley_idx = x0 + int(np.argmin(mid_slice))
                valley_val = float(mid_slice.min()) if len(mid_slice) else 1.0
                l_cnt = int(ink[:, :valley_idx].sum())
                r_cnt = int(ink[:, valley_idx:].sum())
                ly = np.where(ink[:, :valley_idx].any(axis=1))[0]
                ry = np.where(ink[:, valley_idx:].any(axis=1))[0]
                if (
                    valley_val <= 0.015
                    and l_cnt >= tot * 0.22
                    and r_cnt >= tot * 0.22
                    and len(ly) >= 2
                    and len(ry) >= 2
                    and (int(ly[-1] - ly[0]) >= h * 0.30)
                    and (int(ry[-1] - ry[0]) >= h * 0.30)
                ):
                    return True, f"siglip_valley(dual={dual_score:+.2f},val={valley_val:.4f},span={span_w:.2f})"
    return False, ""


def sync_pose_copy_and_cues(rec: dict[str, Any], eff_cat: str, *, is_shoe_pair: bool = False) -> bool:
    """按当前真实的动作分类与视野同步修正 title / action_prompt_cn 与冲突手部神态道具字段。"""
    title = str(rec.get("title") or "").strip()
    act = str(rec.get("action_prompt_cn") or "").strip()
    txt = f"{title} {act}"
    pid = str(rec.get("id") or rec.get("asset_uid") or title or "pose")
    h_val = int(hashlib.md5(f"{pid}:{eff_cat}".encode("utf-8")).hexdigest()[:8], 16)
    has_back = bool(rec.get("has_back_pose"))
    role_cn = schema_and_recipes._human_role_cn(str(rec.get("gender") or "female"), str(rec.get("age_group") or "young_adult"))

    needs_sync = False
    if eff_cat == "footwear_legs":
        if (
            not any(k in title for k in ("下肢", "鞋履", "裤腿", "步态"))
            or any(k in txt for k in ("上装", "局部细节", "半身", "全身", "坐姿", "头肩", "静物"))
            or str(rec.get("prop_tag") or "none") not in ("", "none")
            or bool(rec.get("hand_gesture"))
            or bool(rec.get("head_direction"))
            or bool(rec.get("expression_cue"))
        ):
            needs_sync = True
    elif eff_cat == "detail_closeup":
        if ("细节" not in title and "特写" not in title) or any(
            k in txt for k in ("男青年", "女青年", "男中年", "女中年", "青少年", "上装展示", "静物平铺", "局部细节特写", "全身", "单腿", "倚栏", "站立", "蹲", "跪", "实拍")
        ):
            needs_sync = True
    elif eff_cat == "still_layout":
        if (
            ("静物" not in title)
            or any(k in txt for k in ("青年", "中年", "青少年", "上装展示", "局部细节特写", "穿戴"))
            or (is_shoe_pair and "鞋" not in title)
        ):
            needs_sync = True
    elif eff_cat == "human_seated":
        if (not any(k in title for k in ("坐", "椅", "石阶"))) or any(
            k in txt for k in ("站姿", "站立", "上装展示", "局部细节", "下肢展示", "静物")
        ):
            needs_sync = True
    elif eff_cat == "human_full":
        if any(k in txt for k in ("半身", "局部细节", "七分身", "上装展示", "下肢展示", "坐姿", "静物")):
            needs_sync = True
    elif eff_cat == "human_upper":
        if any(k in txt for k in ("全身", "七分身", "局部细节", "坐姿", "下肢展示", "静物")):
            needs_sync = True

    if not needs_sync:
        return False

    if eff_cat == "footwear_legs":
        phrases = (
            ("低机位迈步抓拍", "人物下肢自然迈步向前，前后脚鞋底自然踩实路面，清晰展现鞋身侧前轮廓与裤脚垂坠衔接。"),
            ("斜前侧步态特写", "低角度捕捉下肢膝踝自然微屈与迈步韵律，双脚错位站稳地面，突出鞋楦造型与脚踝贴合比例。"),
            ("日常站立步履特写", "镜头聚焦膝下小腿至脚踝与双足，一侧微屈踩实、另一侧轻点过渡，鞋面折痕与鞋底纹理真实清晰。"),
            ("街拍前行鞋裤特写", "以贴地低视角跟随步行下肢，裤脚自然垂落于鞋舌鞋领上方，鞋身前掌微屈呈生活化行进动势。"),
        )
        ph, desc = phrases[h_val % len(phrases)]
        rec["title"] = f"{role_cn} · {ph} · 下肢鞋裤展示"
        rec["action_prompt_cn"] = desc
        rec["camera_pitch"] = "low_angle_up"
        rec["camera_height_mode"] = "ground_low"
        rec["gaze_mode"] = "focus_detail"
        rec["expression_vibe"] = "breezy_calm"
        rec["expression_cue"] = ""
        rec["head_direction"] = ""
        rec["hand_gesture"] = ""
        rec["prop_tag"] = "none"
        rec["prop_generic_desc"] = ""
        rec["accessory_tags"] = []
        rec["accessory_desc_cn"] = ""
        rec["candid_micro_expr_cn"] = ""
    elif eff_cat == "detail_closeup":
        phrases = (
            ("服饰细节展示 · 领口门襟工艺特写", "近距特写聚焦衣领立挺弧度与门襟拉链走线，手部自然轻触衣身细节，清晰展现面料织纹与辅料五金质感。"),
            ("服饰细节展示 · 口袋拉链功能近景", "近景构图锁定前襟口袋盖片与拉链滑扣细节，手指自然微屈轻按或整理口袋边缘，突出实用结构与车线工艺。"),
            ("服饰细节展示 · 袖口面料质感微距", "以特写景别呈现袖口调节袢、拼缝走线与防风防泼水面料肌理，手腕微抬形成自然受力褶皱。"),
            ("服饰细节展示 · 局部版型工艺特写", "聚焦单品局部领袖剪裁与Logo辅料区域，近距离展现布料立体厚实度与接缝工艺细节，构图干净利落。"),
        )
        t_new, desc = phrases[h_val % len(phrases)]
        rec["title"] = t_new
        rec["action_prompt_cn"] = desc
        if str(rec.get("gender") or "") not in ("male", "female"):
            rec["gender"] = "male" if ("男" in txt) else "female"
        if str(rec.get("age_group") or "") not in ("young_adult", "middle_aged", "youth"):
            rec["age_group"] = "young_adult"
        rec["camera_pitch"] = "eye_level"
        rec["camera_height_mode"] = "chest_eye"
        rec["pose_family"] = "touch_garment"
        rec["gaze_mode"] = "focus_detail"
        rec["expression_vibe"] = "breezy_calm"
        rec["expression_cue"] = ""
        rec["head_direction"] = ""
        rec["hand_gesture"] = "单手五指微屈轻触领口/口袋或门襟拉链"
        rec["prop_tag"] = "none"
        rec["prop_generic_desc"] = ""
        rec["accessory_tags"] = []
        rec["accessory_desc_cn"] = ""
        rec["candid_micro_expr_cn"] = "近距手部轻触衣物细节，指节自然舒展不僵硬"
    elif eff_cat == "still_layout":
        if is_shoe_pair or str(rec.get("pose_pool") or "").upper() == "STILL_PAIR":
            phrases = (
                ("静物鞋履摆拍 · 双鞋斜向陈列", "无人穿戴纯鞋履静物摆拍构图，双只鞋错落斜置贴合地面或台面，鞋面廓形与鞋底厚度比例清晰自然。"),
                ("静物鞋履摆拍 · 俯拍双鞋平铺", "近景高角平视双鞋并排/交叉静物陈列，无人体腿脚出镜，留足干净留白与贴底接触阴影。"),
            )
            rec["pose_pool"] = "STILL_PAIR"
        else:
            phrases = (
                ("静物平铺摆拍 · 单品轮廓陈列", "无人物纯单品台面平铺/立体摆拍构图，主品折叠或自然铺展占幅稳健，周边保留透气留白与柔和接触投影。"),
                ("静物平铺摆拍 · 台面质感特写", "桌面微倾视角完整呈现实物轮廓与表面纹理，结构边线清晰，无杂物抢镜。"),
            )
            rec["pose_pool"] = "STILL_ITEM"
        t_new, desc = phrases[h_val % len(phrases)]
        rec["title"] = t_new
        rec["action_prompt_cn"] = desc
        rec["gender"] = "none"
        rec["age_group"] = "all"
        rec["camera_pitch"] = "high_angle_down"
        rec["camera_height_mode"] = "desk_45"
        rec["expression_cue"] = ""
        rec["head_direction"] = ""
        rec["hand_gesture"] = ""
        rec["prop_tag"] = "none"
        rec["prop_generic_desc"] = ""
        rec["accessory_tags"] = []
        rec["accessory_desc_cn"] = ""
        rec["candid_micro_expr_cn"] = ""
    elif eff_cat == "human_seated":
        phrases = (
            ("松弛倚坐长椅姿态", "人物呈自然放松坐姿，肩背微斜舒展，双膝屈曲、双手自然搭于腿侧或轻靠支撑面，展现整套穿搭坐姿褶皱与比例。"),
            ("石阶随性落坐姿态", "人物日常落坐于户外台阶或矮凳，双脚稳稳踩实地面，手腕放松微屈落于膝前，体现轻松生活感。"),
            ("街拍休闲屈膝坐姿", "人物轻松半倚落坐，单腿微伸过渡重心，身姿舒展不拘谨，上下装与鞋履线条完整协调。"),
        )
        ph, desc = phrases[h_val % len(phrases)]
        rec["title"] = f"{role_cn} · {ph} · 全身坐姿展示"
        rec["action_prompt_cn"] = desc
        rec["camera_pitch"] = "eye_level"
        rec["camera_height_mode"] = "knee_crouch"
        if str(rec.get("pose_family") or "") in ("walk_stride", "step_climb"):
            rec["pose_family"] = "seated_chill"
    elif eff_cat == "human_full":
        if has_back:
            phrases = (
                ("背影松弛立姿", "人物背向镜头从头到脚全身站立，双肩平稳下沉，衣背轮廓与鞋履全身比例完整舒展。"),
                ("背身回眸漫步", "人物背身微侧步前行并轻转颈部望向旁侧景外，全身服饰版型与自然步态连贯舒展。"),
            )
        else:
            phrases = (
                ("全身自然从容站姿", "人物从头到脚完整全身站立，双肩放松不端肩，手部自然插兜或垂摆于体侧，清晰呈现上下装与鞋履整身穿搭比例。"),
                ("街拍迈步全身站姿", "人物以生活化日常步态自然迈步站立，重心稳健落于双足，衣摆与裤腿随步幅呈现自然动态褶皱。"),
                ("日常休闲舒展站姿", "全身直立微偏身姿，手肘微屈形成松弛日常感，头身比例匀称且鞋底踩实地面。"),
            )
        ph, desc = phrases[h_val % len(phrases)]
        rec["title"] = f"{role_cn} · {ph} · 全身穿搭展示"
        rec["action_prompt_cn"] = desc
        rec["camera_pitch"] = "eye_level"
        rec["camera_height_mode"] = "chest_eye"
    elif eff_cat == "human_upper":
        if has_back:
            phrases = (
                ("背影半身微侧", "人物背身半身中近景，微偏头颈展现帽领肩背贴合弧度与背幅剪裁细节。"),
                ("背身肩颈半身态", "半身背向镜头松弛站立，上衣后背拼缝、连帽帽型与手臂抬落弧线清晰自然。"),
            )
        else:
            phrases = (
                ("平视胸上半身姿态", "人物平视中近景半身展示，双肩松弛下沉，手部轻搭衣襟/口袋或自然垂落，专注突出上装领袖版型与肩颈贴合度。"),
                ("松弛半身日常抓拍", "胸上至腰胯半身构图，人物头部微偏望向景外，面颊眉眼松弛自然，完整呈现上衣门襟与面料垂坠感。"),
                ("近景上装互动半身态", "半身近景轻抬一侧手臂微整帽檐或衣领，手指微屈自然不僵硬，突出上装立体剪裁与功能细节。"),
            )
        ph, desc = phrases[h_val % len(phrases)]
        rec["title"] = f"{role_cn} · {ph} · 上装半身展示"
        rec["action_prompt_cn"] = desc
        rec["camera_pitch"] = "eye_level"
        rec["camera_height_mode"] = "chest_eye"

    pm = str(rec.get("product_mode") or "wearable")
    sc_now = str(rec.get("shot_scale") or "")
    pl_now = str(rec.get("placement") or "")
    rec["contact_physics_cn"] = schema_and_recipes.infer_contact_physics_cn(
        rec, product_mode=pm, pose_category=eff_cat, placement=pl_now, shot_scale=sc_now, requires_seating=bool(rec.get("requires_seating"))
    )
    rec["scale_anchor_cn"] = schema_and_recipes.infer_scale_anchor_cn(
        rec, product_mode=pm, pose_category=eff_cat, cat_l3=str(rec.get("cat_l3") or ""), shot_scale=sc_now
    )
    return True


def sync_scene_indoor_outdoor_copy(er: dict[str, Any], img_path: Path | None = None, *, fixed_lighting_tag: str = "") -> bool:
    """保证实景空镜的 lighting_tag / title / env_prompt_cn 与真实 indoor/outdoor 一致。"""
    space_env = str(er.get("space_env") or "").strip().lower()
    is_indoor = bool(er.get("is_indoor")) or space_env == "indoor"
    title = str(er.get("title") or "").strip()
    ltag = str(er.get("lighting_tag") or "").strip()
    env_cn = str(er.get("env_prompt_cn") or "").strip()
    mismatch_out = (not is_indoor) and (ltag == "indoor_window" or "室内" in title or "室内" in env_cn or "indoor" in str(er.get("space_type") or "").lower())
    mismatch_in = is_indoor and (ltag != "indoor_window" or "户外" in title or "室外" in title or "户外" in env_cn or "室外" in env_cn or "outdoor" in str(er.get("space_type") or "").lower())
    mismatch_fixed = bool(fixed_lighting_tag and ltag != fixed_lighting_tag)
    if not (mismatch_out or mismatch_in or mismatch_fixed or not title):
        return False

    from . import scene_distiller

    has_seating = bool(er.get("has_seating")) or any(k in f"{title} {env_cn}" for k in ("椅", "石阶", "木凳"))
    if is_indoor:
        new_ltag = "indoor_window"
        er["is_indoor"] = True
        er["space_env"] = "indoor"
        er["space_type"] = "indoor_home"
    else:
        new_ltag = fixed_lighting_tag if (fixed_lighting_tag and fixed_lighting_tag != "indoor_window") else "overcast_day"
        if (not fixed_lighting_tag) and img_path and img_path.is_file():
            try:
                prof = scene_distiller._analyze_clean_env_visual_profile(img_path, fallback_is_indoor=False)
                cand_tag = str(prof.get("lighting_tag") or "")
                if cand_tag and cand_tag != "indoor_window":
                    new_ltag = cand_tag
            except Exception:
                pass
        er["is_indoor"] = False
        er["space_env"] = "outdoor"
        er["space_type"] = "outdoor_street"

    new_title, new_env_cn = scene_distiller._build_clean_env_copy(
        int(er.get("view_index") or 1),
        int(er.get("total_views") or 1),
        new_ltag,
        is_indoor,
        has_seating,
        is_flatlay=(str(er.get("placement") or "").lower() in ("flatlay", "floor_stand")),
    )
    er["lighting_tag"] = new_ltag
    er["title"] = new_title
    er["env_prompt_cn"] = new_env_cn
    er["season_tag"] = "all_season" if is_indoor else str(er.get("season_tag") or "all_season")
    return True


def _pose_silhouette_signals(img_path: Path) -> dict[str, Any]:
    """轻量 OpenCV 轮廓形态辅判：辅助区分人物上下半身、全身与空物体线稿。"""
    try:
        import cv2
        import numpy as np

        gray = cv2.imread(str(img_path), cv2.IMREAD_GRAYSCALE)
        if gray is None:
            return {}
        ink = gray < 235
        mask = ink.astype(np.uint8) * 255
        ys, xs = np.where(mask > 0)
        if len(ys) < 20:
            return {"empty": True}
        h, w = gray.shape
        y0, y1 = float(ys.min()) / h, float(ys.max()) / h
        x0, x1 = float(xs.min()) / w, float(xs.max()) / w
        span_h = y1 - y0
        bot_ink = float(ink[int(h * 0.97) :, :].mean())
        # 检测下缘区域是否有明显左右双腿分立的双峰结构
        bot_band = mask[int(ys.max() - max(12, 0.18 * (ys.max() - ys.min()))) : int(ys.max()) + 1, :]
        col_sums = bot_band.sum(axis=0) > 0
        # 统计下缘中间空白带宽度
        bot_cols = np.where(col_sums)[0]
        dual_leg_gap = False
        if len(bot_cols) >= 4:
            span_cols = int(bot_cols[-1] - bot_cols[0])
            gap_zeros = int((~col_sums[bot_cols[0] : bot_cols[-1] + 1]).sum())
            dual_leg_gap = span_cols >= int(w * 0.08) and gap_zeros >= int(span_cols * 0.20)
        return {
            "empty": False,
            "y0": y0,
            "y1": y1,
            "span_h": span_h,
            "span_w": x1 - x0,
            "bot_ink": bot_ink,
            "dual_leg_gap": dual_leg_gap,
        }
    except Exception:
        return {}


def refine_poses_local(
    out_dir: Path,
    *,
    dry_run: bool = False,
    batch_size: int = 32,
    only_pose_categories: set[str] | None = None,
    skip_pack_validation: bool = False,
    model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL,
) -> dict[str, Any]:
    """
    使用本机 Apple M4 MPS SigLIP-SO400M + 剪影特征免费对动作库执行视觉重分类与目录优化：
      - 将原 人物半身/ + 下肢鞋履/ 细化升级为 人物上半身/ (适配帽子/衣服/围巾) 与 人物下半身/ (适配裤子/鞋子)
      - 纠正误入 人物半身/ 的全身、坐姿图，以及误入 手部特写/ 的纯平铺静物图
      - 支持 only_pose_categories 仅针对指定子集快速提纯，默认同卷 os.replace 无损重排并刷新索引
    """
    t0 = time.time()
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"refine_poses_local 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    pose_idx_p = pack_ops._pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    pose_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["pose_dir"])

    valid_records: list[tuple[int, dict[str, Any], Path]] = []
    for idx, rec in enumerate(poses):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, pose_id_map)
        if fp and fp.is_file():
            valid_records.append((idx, rec, fp))

    only_cats = {c.strip().lower() for c in (only_pose_categories or set()) if c and c.strip()}
    scan_records = (
        [x for x in valid_records if str(x[1].get("pose_category") or "human_full").strip().lower() in only_cats]
        if only_cats
        else valid_records
    )

    scorer = LocalSiglipScorer(model_id=model_id)
    scores_list = (
        scorer.score_contrastive_pairs(
            [x[2] for x in scan_records],
            POSE_CONTRAST_PAIRS,
            batch_size=batch_size,
        )
        if scan_records
        else []
    )
    score_by_idx = {idx: sc_vec for (idx, _rec, _fp), sc_vec in zip(scan_records, scores_list)}

    pcat_transition: Counter[str] = Counter()
    final_counts: Counter[str] = Counter()
    reclassified_samples: list[dict[str, Any]] = []
    dual_quarantined: list[dict[str, Any]] = []
    dual_idx_set: set[int] = set()
    target_bucket_for_idx: dict[int, tuple[str, Path, bool]] = {}
    rewritten_copy_cnt = 0

    for idx, rec, fp in valid_records:
        old_pcat = str(rec.get("pose_category") or "human_full").strip().lower()
        old_fp = str(rec.get("file_path") or "")
        is_shoe_pair = False
        if idx not in score_by_idx:
            eff_cat = old_pcat
        else:
            (
                empty_prod,
                is_hand,
                has_head,
                pure_legs,
                seated,
                full_feet,
                dual_score,
                no_leg_shoe,
                garment_detail,
                fig_present,
            ) = score_by_idx[idx]
            top12 = _top12_ink_ratio(fp) if (no_leg_shoe >= 0.5 or empty_prod >= 4.5 or pure_legs >= 2.5) else 0.05
            is_dual, dual_reason = _is_dual_mannequin_wireframe(
                fp,
                empty_prod=empty_prod,
                dual_score=dual_score,
                no_leg_shoe=no_leg_shoe,
            )
            if is_dual:
                dual_idx_set.add(idx)
                dual_quarantined.append({
                    "id": rec.get("id"),
                    "asset_uid": rec.get("asset_uid"),
                    "old_file_path": old_fp,
                    "old_cat": old_pcat,
                    "reason": dual_reason,
                })
                pcat_transition[f"{old_pcat}->quarantine_dual"] += 1
                continue

            # 严格 8 桶二元真值表（包含 纯鞋无腿->静物平铺 与 服饰工艺细节->细节展示）
            if empty_prod >= 4.5:
                if fig_present >= 11.0 and garment_detail < 5.0:
                    if seated >= 1.8:
                        eff_cat = "human_seated"
                    elif pure_legs >= 4.5 and has_head <= -3.0:
                        eff_cat = "footwear_legs"
                    elif full_feet >= -0.6:
                        eff_cat = "human_full"
                    else:
                        eff_cat = "human_upper"
                elif no_leg_shoe >= 2.5 and garment_detail < 2.0 and top12 < 0.005 and fig_present < 2.0 and has_head <= -3.0 and seated <= 0.5:
                    eff_cat = "still_layout"
                    is_shoe_pair = True
                elif is_hand >= 1.5 and garment_detail < 6.0:
                    eff_cat = "handheld_closeup"
                elif garment_detail >= 2.5:
                    eff_cat = "detail_closeup"
                elif old_pcat == "floor_layout":
                    eff_cat = "floor_layout"
                else:
                    eff_cat = "still_layout"
            elif no_leg_shoe >= 1.8 and top12 < 0.003 and garment_detail < 3.0 and empty_prod >= 2.0 and fig_present < 2.0 and has_head <= -3.0 and seated <= 0.5:
                eff_cat = "still_layout"
                is_shoe_pair = True
            elif is_hand >= 2.0 and has_head <= -3.0 and garment_detail < 8.0:
                eff_cat = "handheld_closeup"
            elif pure_legs >= 6.5 or (pure_legs >= 4.5 and has_head <= -5.0):
                eff_cat = "footwear_legs"
            elif (
                (garment_detail >= 9.5 and has_head <= -2.5 and full_feet <= -2.5 and pure_legs <= 2.0 and seated <= 1.0)
                or (empty_prod >= 2.0 and garment_detail >= 10.0 and fig_present < 10.0 and full_feet <= -4.5 and pure_legs <= 2.0)
            ):
                eff_cat = "detail_closeup"
            elif seated >= 1.8:
                eff_cat = "human_seated"
            else:
                if full_feet >= -0.6:
                    eff_cat = "human_full"
                elif full_feet <= -1.5:
                    eff_cat = "human_upper"
                else:
                    sil = _pose_silhouette_signals(fp)
                    eff_cat = (
                        "human_upper"
                        if (sil.get("y1", 0.0) >= 0.985 and sil.get("bot_ink", 0.0) >= 0.012)
                        else "human_full"
                    )
            if old_pcat != eff_cat and len(reclassified_samples) < 40:
                reclassified_samples.append({
                    "id": rec.get("id"),
                    "old_file_path": old_fp,
                    "old_cat": old_pcat,
                    "new_cat": eff_cat,
                    "is_shoe_pair": is_shoe_pair,
                    "scores": {
                        "empty_prod": round(empty_prod, 2),
                        "is_hand": round(is_hand, 2),
                        "has_head": round(has_head, 2),
                        "pure_legs": round(pure_legs, 2),
                        "seated": round(seated, 2),
                        "full_feet": round(full_feet, 2),
                        "dual": round(dual_score, 2),
                        "no_leg_shoe": round(no_leg_shoe, 2),
                        "detail": round(garment_detail, 2),
                        "fig": round(fig_present, 2),
                        "top12": round(top12, 4),
                    },
                })

        pcat_transition[f"{old_pcat}->{eff_cat}"] += 1
        target_bucket_for_idx[idx] = (eff_cat, fp, is_shoe_pair)

    def _compute_target_dir_and_apply_meta(
        rec: dict[str, Any],
        eff_cat: str,
        apply_meta: bool,
        is_shoe_pair: bool = False,
    ) -> tuple[str, str]:
        nonlocal rewritten_copy_cnt
        raw_c3 = str(rec.get("cat_l3") or rec.get("cate3") or "").strip()
        if eff_cat in schema_and_recipes.V7_POSE_SHARED_DIRS:
            dname, pref = schema_and_recipes.V7_POSE_SHARED_DIRS[eff_cat]
            sub_dir_rel, pref_tok = dname, pref
            if apply_meta:
                rec["product_mode"] = "wearable"
                rec["cat_l3"] = ""
                rec["strict_cat_only"] = False
                if str(rec.get("gender") or "") not in ("male", "female"):
                    t_blob = f"{rec.get('title') or ''} {rec.get('action_prompt_cn') or ''}"
                    rec["gender"] = "male" if ("男" in t_blob) else "female"
                if str(rec.get("age_group") or "") not in ("young_adult", "middle_aged", "youth"):
                    rec["age_group"] = "young_adult"
                if eff_cat == "human_upper":
                    rec["body_zone"] = "upper_body"
                    rec["slot"] = "HALF_BODY"
                    rec["shot_scale"] = "CHEST_HALF" if str(rec.get("shot_scale") or "").upper() != "HEAD_CLOSEUP" else "HEAD_CLOSEUP"
                    rec["placement"] = "wear_stand"
                    rec["requires_seating"] = False
                    rec["pose_pool"] = "WEAR_UPPER"
                elif eff_cat == "detail_closeup":
                    rec["body_zone"] = "upper_body"
                    rec["slot"] = "HALF_BODY"
                    rec["shot_scale"] = "MACRO_DETAIL"
                    rec["placement"] = "wear_stand"
                    rec["requires_seating"] = False
                    rec["pose_pool"] = "WEAR_UPPER"
                    rec["pose_family"] = "touch_garment"
                elif eff_cat == "footwear_legs":
                    rec["body_zone"] = "footwear"
                    rec["slot"] = "FULL_BODY"
                    rec["shot_scale"] = "LOW_ANGLE_SHOE"
                    rec["placement"] = "wear_stand"
                    rec["requires_seating"] = False
                    rec["pose_pool"] = "WEAR_FOOT"
                    rec["pose_family"] = "walk_stride"
                elif eff_cat == "human_seated":
                    rec["body_zone"] = "full_body"
                    rec["slot"] = "DYNAMIC_SEATED"
                    rec["shot_scale"] = "SEATED_FULL"
                    rec["placement"] = "wear_seat"
                    rec["requires_seating"] = True
                    rec["pose_pool"] = "WEAR_FULL"
                    if str(rec.get("pose_family") or "") in ("walk_stride", "step_climb"):
                        rec["pose_family"] = "seated_chill"
                else:
                    rec["body_zone"] = "full_body"
                    rec["slot"] = "FULL_BODY"
                    rec["shot_scale"] = "FULL_BODY"
                    rec["placement"] = "wear_stand"
                    rec["requires_seating"] = False
                    rec["pose_pool"] = "WEAR_FULL"
        else:
            eff_c3 = schema_and_recipes.UNIVERSAL_SHAPE_BUCKET_DIR if (
                (not raw_c3)
                or raw_c3 in ("通用形态桶", schema_and_recipes.UNIVERSAL_SHAPE_BUCKET_DIR)
                or bool(rec.get("is_shape_archetype"))
            ) else raw_c3
            dname_cat, pref_cat = schema_and_recipes.V7_POSE_CAT_DIRS.get(eff_cat, ("静物平铺", "静物"))
            sub_dir_rel, pref_tok = dname_cat, pref_cat
            if eff_cat == "handheld_closeup":
                if apply_meta:
                    rec["body_zone"] = "upper_body" if str(rec.get("product_mode") or "") == "wearable" else "object"
                    rec["shot_scale"] = "HAND_DETAIL" if rec["product_mode"] == "wearable" else "OBJ_HAND"
            elif eff_cat == "floor_layout":
                if apply_meta:
                    rec["product_mode"] = "object"
                    rec["body_zone"] = "object"
                    rec["placement"] = "floor_stand"
                    rec["shot_scale"] = "OBJ_HERO"
            else:
                if apply_meta:
                    rec["product_mode"] = "object"
                    rec["body_zone"] = "object"
                    rec["placement"] = "flatlay"
                    rec["slot"] = "DETAIL_POV"
                    rec["shot_scale"] = "OBJ_HERO"
                    rec["gender"] = "none"
                    rec["age_group"] = "all"
                    rec["pose_pool"] = "STILL_PAIR" if is_shoe_pair else "STILL_ITEM"
                    rec["pose_family"] = "stand_casual"
                    rec["requires_seating"] = False
            if apply_meta:
                rec["cat_l3"] = eff_c3
                rec["strict_cat_only"] = eff_c3 != schema_and_recipes.UNIVERSAL_SHAPE_BUCKET_DIR
        if apply_meta:
            rec["pose_category"] = eff_cat
            sc_c = str(rec.get("shot_scale") or "").upper()
            pf_c = str(rec.get("pose_family") or "").lower()
            if sc_c in ("MACRO_DETAIL", "HAND_DETAIL") and pf_c in ("walk_stride", "step_climb", "lean_rest"):
                rec["pose_family"] = "touch_garment"
            if sync_pose_copy_and_cues(rec, eff_cat, is_shoe_pair=is_shoe_pair):
                rewritten_copy_cnt += 1
        return sub_dir_rel, pref_tok

    if not dry_run:
        dirty_dirs: set[str] = set()
        if only_cats:
            for idx, rec, fp in valid_records:
                if idx in dual_idx_set or idx not in target_bucket_for_idx:
                    continue
                eff_cat, _, _ = target_bucket_for_idx[idx]
                old_pcat = str(rec.get("pose_category") or "human_full").strip().lower()
                cur_dir = fp.parent.relative_to(p_info["pose_dir"]).as_posix()
                tgt_dir, _ = _compute_target_dir_and_apply_meta(rec, eff_cat, False)
                if eff_cat != old_pcat or cur_dir != tgt_dir or old_pcat in only_cats:
                    dirty_dirs.add(cur_dir)
                    dirty_dirs.add(tgt_dir)

        is_minimal_pose_layout = (
            not any(
                (p_info["pose_dir"] / d).is_dir()
                for d in ("人物全身", "人物坐姿", "人物上半身", "人物下半身", "细节展示", "人物半身", "下肢鞋履", "手部特写", "静物平铺", "静物构图", "地面构图")
            )
            and any((p_info["pose_dir"] / d).is_dir() for d in ("人物", "静物"))
        )

        # 隔离双人并排假人线稿至独立目录，并写入追踪清单
        dual_moved = 0
        if dual_idx_set:
            q_dual_dir = out_resolved / ".quarantine_dual_mannequins"
            q_dual_dir.mkdir(parents=True, exist_ok=True)
            for d_idx in sorted(dual_idx_set):
                d_rec = poses[d_idx]
                d_fp = pack_ops._resolve_pack_item_png(pack_dir, d_rec, pose_id_map)
                if d_fp and d_fp.is_file():
                    os.replace(d_fp, q_dual_dir / f"{d_rec.get('id')}_{d_fp.name}")
                    dual_moved += 1
            (q_dual_dir / "quarantine_dual_mannequins_report.json").write_text(
                json.dumps({"count": len(dual_quarantined), "moved_files": dual_moved, "items": dual_quarantined}, ensure_ascii=False, indent=2),
                encoding="utf-8",
            )

        stage_dir = p_info["pose_dir"] / ".stage_refine_m4"
        stage_dir.mkdir(parents=True, exist_ok=True)
        staged_items: list[tuple[dict[str, Any], Path, str, str]] = []
        sub_counter: Counter[str] = Counter()
        kept_pose_recs: list[dict[str, Any]] = []

        try:
            for idx, rec, fp in valid_records:
                if idx in dual_idx_set or idx not in target_bucket_for_idx:
                    continue
                eff_cat, _, is_shoe_pair = target_bucket_for_idx[idx]
                kept_pose_recs.append(rec)
                cur_dir = fp.parent.relative_to(p_info["pose_dir"]).as_posix()
                if is_minimal_pose_layout:
                    _compute_target_dir_and_apply_meta(rec, eff_cat, True, is_shoe_pair=is_shoe_pair)
                    sub_dir_rel, pref_tok = schema_and_recipes.v73_pose_bucket_and_prefix(
                        eff_cat, str(rec.get("product_mode") or "")
                    )
                    ext = fp.suffix.lower() or ".jpg"
                    stg_fp = stage_dir / f"{idx:06d}{ext}"
                    os.replace(fp, stg_fp)
                    sub_counter[sub_dir_rel] += 1
                    new_stem = f"{pref_tok}{sub_counter[sub_dir_rel]}"
                    staged_items.append((rec, stg_fp, sub_dir_rel, f"{new_stem}{ext}"))
                    final_counts[sub_dir_rel] += 1
                    continue

                tgt_dir_peek, _ = _compute_target_dir_and_apply_meta(rec, eff_cat, False, is_shoe_pair=is_shoe_pair)
                if only_cats and cur_dir not in dirty_dirs and tgt_dir_peek not in dirty_dirs:
                    _compute_target_dir_and_apply_meta(rec, eff_cat, True, is_shoe_pair=is_shoe_pair)
                    final_counts[cur_dir] += 1
                    continue

                ext = fp.suffix.lower() or ".jpg"
                stg_fp = stage_dir / f"{idx:06d}{ext}"
                os.replace(fp, stg_fp)
                sub_dir_rel, pref_tok = _compute_target_dir_and_apply_meta(rec, eff_cat, True, is_shoe_pair=is_shoe_pair)
                sub_counter[sub_dir_rel] += 1
                new_stem = f"{pref_tok}{sub_counter[sub_dir_rel]}"
                staged_items.append((rec, stg_fp, sub_dir_rel, f"{new_stem}{ext}"))
                final_counts[sub_dir_rel] += 1

            for rec, stg_fp, sub_dir_rel, fname in staged_items:
                dst_fp = p_info["pose_dir"] / sub_dir_rel / fname
                dst_fp.parent.mkdir(parents=True, exist_ok=True)
                os.replace(stg_fp, dst_fp)
                rec["file_path"] = f"{p_info['pose_rel_prefix']}/{sub_dir_rel}/{fname}"

            if not is_minimal_pose_layout:
                for sub_d in sorted(p_info["pose_dir"].rglob("*"), reverse=True):
                    if sub_d.is_dir() and not sub_d.name.startswith(".") and not any(
                        x for x in sub_d.iterdir() if not x.name.startswith("._")
                    ):
                        shutil.rmtree(sub_d, ignore_errors=True)
        finally:
            if stage_dir.is_dir() and not any(stage_dir.iterdir()):
                shutil.rmtree(stage_dir, ignore_errors=True)

        tmp_p = pose_idx_p.with_suffix(".json.tmp")
        tmp_p.write_text(json.dumps(kept_pose_recs, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_p, pose_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        for idx, (eff_cat, _fp, _is_shoe) in target_bucket_for_idx.items():
            dname = schema_and_recipes.V7_POSE_SHARED_DIRS.get(eff_cat) or schema_and_recipes.V7_POSE_CAT_DIRS.get(eff_cat) or (eff_cat, eff_cat)
            final_counts[dname[0]] += 1
        validation = {"status": "DRY_RUN"}

    return {
        "status": "PASS" if (dry_run or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "device": str(scorer.device),
        "model_id": model_id,
        "dry_run": dry_run,
        "only_pose_categories": sorted(only_cats) if only_cats else [],
        "total_poses_scanned": len(scan_records),
        "total_poses_library": len(valid_records),
        "dual_mannequins_quarantined": len(dual_quarantined),
        "dual_quarantined_samples": dual_quarantined[:20],
        "rewritten_copy_count": rewritten_copy_cnt,
        "elapsed_sec": round(time.time() - t0, 2),
        "transitions": dict(pcat_transition),
        "final_pool_counts": dict(final_counts),
        "reclassified_samples": reclassified_samples[:30],
        "validation": validation,
    }


def _opencv_scene_seam_stats(img_path: Path) -> dict[str, float]:
    """OpenCV 羽化过渡环带与中心/四周锐度断层特征计算。"""
    import cv2
    import numpy as np

    im = cv2.imread(str(img_path))
    if im is None:
        return {"feather_pct": 0.0, "center_edge_blur_gap": 1.0}
    im = cv2.resize(im, (384, 512))
    gray = cv2.cvtColor(im, cv2.COLOR_BGR2GRAY)
    lap = np.abs(cv2.Laplacian(gray, cv2.CV_32F, ksize=3))
    h, w = gray.shape
    c_lap = float(lap[int(h * 0.25) :, int(w * 0.25) : int(w * 0.75)].mean())
    l_lap = float(lap[int(h * 0.25) :, : int(w * 0.18)].mean())
    r_lap = float(lap[int(h * 0.25) :, int(w * 0.82) :].mean())
    edge_lap = (l_lap + r_lap) / 2.0

    lab = cv2.cvtColor(im, cv2.COLOR_BGR2LAB).astype(np.float32)
    b_small = cv2.GaussianBlur(lab, (5, 5), 0)
    gx_big = np.linalg.norm(b_small[:, 16:] - b_small[:, :-16], axis=2)
    gx_tiny = np.linalg.norm(lab[:, 2:] - lab[:, :-2], axis=2)[:, 7:-7]
    feather_mask = (gx_big > 22.0) & (gx_tiny < 5.5)
    feather_pct = float(feather_mask.mean()) * 100.0
    gap = max(c_lap, edge_lap) / max(1.0, min(c_lap, edge_lap))
    return {"feather_pct": round(feather_pct, 2), "center_edge_blur_gap": round(gap, 2)}


def audit_scenes_local(
    out_dir: Path,
    *,
    apply_quarantine: bool = True,
    batch_size: int = 32,
    bad_margin: float = 1.0,
    min_group_views: int = 3,
    skip_pack_validation: bool = False,
    model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL,
) -> dict[str, Any]:
    """
    使用本机 Apple M4 MPS SigLIP-SO400M (5 组二元对比因子) + OpenCV 羽化接缝指标 + Apple Vision 人体残影探针，
    免费排查全量 场景/ 图像：隔离含人形挖洞/抠图接缝/人影残留的缺陷空镜，同时免费按组纠偏误入室外的室内场景。
    """
    t0 = time.time()
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"audit_scenes_local 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    env_idx_p = pack_ops._pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8"))
    env_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["env_dir"])

    valid_items: list[tuple[int, dict[str, Any], Path]] = []
    for idx, rec in enumerate(envs):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, env_id_map)
        if fp and fp.is_file():
            valid_items.append((idx, rec, fp))

    scorer = LocalSiglipScorer(model_id=model_id)
    sig_scores = scorer.score_contrastive_pairs(
        [x[2] for x in valid_items],
        list(SCENE_CONTRAST_PAIRS),
        batch_size=batch_size,
    )

    body_bin = _ensure_scene_body_probe_bin()
    body_map = _run_scene_body_probe(body_bin, [x[2] for x in valid_items])

    bad_records: list[dict[str, Any]] = []
    bad_idx_set: set[int] = set()
    bad_idx_meta: dict[int, tuple[str, float]] = {}
    indoor_score_by_idx: dict[int, float] = {}
    quarantine_reasons: Counter[str] = Counter()

    for (idx, rec, fp), sc_vec in zip(valid_items, sig_scores):
        bad_ps, seam, inpaint_art, has_person, is_indoor_sc = sc_vec
        indoor_score_by_idx[idx] = float(is_indoor_sc)
        defect_sum = float(bad_ps + seam + inpaint_art)
        b_res = body_map.get(str(fp)) or {}
        has_body = bool(b_res.get("has_body"))
        cv_stats = {"feather_pct": 0.0, "center_edge_blur_gap": 1.0}

        # 高置信缺陷判据（对比二元因子 + Apple Vision + 灰区羽化断层）：
        reason = ""
        if has_body:
            reason = f"vision_body_remnant(joints={b_res.get('joints')},conf={b_res.get('max_conf',0):.2f})"
        elif has_person >= 2.0:
            reason = f"siglip_person_remnant(person={has_person:+.2f},sum={defect_sum:+.2f})"
        elif defect_sum >= bad_margin:
            reason = (
                f"siglip_cutout_seam(sum={defect_sum:+.2f},bad={bad_ps:+.2f},seam={seam:+.2f},art={inpaint_art:+.2f})"
            )
        elif defect_sum >= (bad_margin - 4.0):
            cv_stats = _opencv_scene_seam_stats(fp)
            if cv_stats["feather_pct"] >= 6.5:
                reason = f"hybrid_feather_seam(feather={cv_stats['feather_pct']:.2f}%,sum={defect_sum:+.2f})"

        if reason:
            bad_idx_set.add(idx)
            bad_idx_meta[idx] = (reason, defect_sum)
            quarantine_reasons[reason.split("(")[0]] += 1
            bad_records.append({
                "id": rec.get("id"),
                "group_id": rec.get("group_id"),
                "file_path": rec.get("file_path"),
                "reason": reason,
                "defect_sum": round(defect_sum, 3),
                "has_person": round(has_person, 3),
                "factors": [round(bad_ps, 3), round(seam, 3), round(inpaint_art, 3)],
                "feather_pct": cv_stats["feather_pct"],
            })

    # 统计当前室内/室外最大编号（用于室内外纠偏时安全递增命名）
    max_in_num, max_out_num = 0, 0
    for er in envs:
        if not isinstance(er, dict):
            continue
        bname = Path(str(er.get("file_path") or "")).stem
        m_in = re.match(r"^室景(\d+)", bname)
        m_out = re.match(r"^外景(\d+)", bname)
        if m_in:
            max_in_num = max(max_in_num, int(m_in.group(1)))
        if m_out:
            max_out_num = max(max_out_num, int(m_out.group(1)))

    # 评估保留组的室内/室外按组纠偏方案
    kept_indices_by_gid: dict[str, list[int]] = defaultdict(list)
    for idx, rec, _fp in valid_items:
        if idx not in bad_idx_set:
            gid = str(rec.get("group_id") or rec.get("scene_group_id") or rec.get("id") or idx)
            kept_indices_by_gid[gid].append(idx)

    group_scope_fixes: list[tuple[str, list[int], str, float]] = []
    for gid, idxs in kept_indices_by_gid.items():
        mean_in = sum(indoor_score_by_idx.get(i, 0.0) for i in idxs) / max(1, len(idxs))
        sample_rec = envs[idxs[0]]
        cur_fp_rel = str(sample_rec.get("file_path") or "")
        cur_is_in = bool(sample_rec.get("is_indoor")) or ("/室内/" in cur_fp_rel) or (str(sample_rec.get("space_env") or "") == "indoor")
        if (not cur_is_in) and mean_in >= 3.5:
            group_scope_fixes.append((gid, idxs, "to_indoor", mean_in))
        elif cur_is_in and mean_in <= -14.0:
            group_scope_fixes.append((gid, idxs, "to_outdoor", mean_in))

    fixed_groups_cnt = len(group_scope_fixes)
    fixed_views_cnt = sum(len(x[1]) for x in group_scope_fixes)
    fixed_sample_logs: list[dict[str, Any]] = []

    quarantined_count = 0
    if apply_quarantine and (bad_idx_set or group_scope_fixes):
        q_dir = out_resolved / ".quarantine_bad_scenes"
        q_dir.mkdir(parents=True, exist_ok=True)
        rewash_items: list[dict[str, Any]] = []
        for idx in sorted(bad_idx_set):
            er_bad = envs[idx]
            fp = pack_ops._resolve_pack_item_png(pack_dir, er_bad, env_id_map)
            if fp and fp.is_file():
                dst_q = q_dir / f"{er_bad.get('id')}_{fp.name}"
                os.replace(fp, dst_q)
                quarantined_count += 1
            rec_reason, rec_dsum = bad_idx_meta[idx]
            rewash_items.append({
                "id": er_bad.get("id"),
                "group_id": er_bad.get("group_id"),
                "file_path": er_bad.get("file_path"),
                "source_rel": er_bad.get("source_rel"),
                "source_file": er_bad.get("source_file"),
                "reason": rec_reason,
                "defect_sum": round(rec_dsum, 3),
            })

        # 按组执行室内/室外文件迁移与索引字段对齐（极简分片仅原地更新索引元数据，不造分层子目录）
        is_hierarchical_scene_layout = any(
            (p_info["env_dir"] / d).is_dir() for d in ("人物空间", "桌面台面", "手持近景", "地面落地", "室内", "室外")
        )
        idx_to_path = {idx: fp for idx, _rec, fp in valid_items}
        for gid, idxs, direction, mean_in in group_scope_fixes:
            to_in = direction == "to_indoor"
            if to_in:
                max_in_num += 1
                num_id = max_in_num
                scope_zh, pref_zh, scope_en = "室内", "室景", "indoor"
            else:
                max_out_num += 1
                num_id = max_out_num
                scope_zh, pref_zh, scope_en = "室外", "外景", "outdoor"
            idxs_sorted = sorted(idxs, key=lambda i: int(envs[i].get("view_index") or 1))
            for vi_seq, i in enumerate(idxs_sorted, 1):
                er = envs[i]
                src_fp = idx_to_path.get(i)
                if is_hierarchical_scene_layout:
                    old_rel = str(er.get("file_path") or "")
                    parts = Path(old_rel).parts
                    car_candidates = {"人物空间", "桌面台面", "手持近景", "地面落地"}
                    slot_dir = next((pt for pt in parts if pt in car_candidates), "人物空间")
                    ext = src_fp.suffix.lower() if src_fp else (Path(old_rel).suffix.lower() or ".jpg")
                    new_name = f"{pref_zh}{num_id}-{vi_seq}{ext}"
                    new_rel = f"场景/{slot_dir}/{scope_zh}/{new_name}"
                    dst_fp = pack_dir / new_rel
                    if src_fp and src_fp.is_file():
                        dst_fp.parent.mkdir(parents=True, exist_ok=True)
                        os.replace(src_fp, dst_fp)
                    er["file_path"] = new_rel
                er["is_indoor"] = to_in
                er["space_env"] = scope_en
                if to_in:
                    er["space_type"] = "indoor_home"
                else:
                    er["space_type"] = "outdoor_street"
                tags = [str(t) for t in (er.get("scene_tags") or []) if t not in ("indoor", "outdoor")]
                er["scene_tags"] = [scope_en] + tags
                sync_scene_indoor_outdoor_copy(er, dst_fp if is_hierarchical_scene_layout else src_fp)
            if len(fixed_sample_logs) < 20:
                fixed_sample_logs.append({
                    "group_id": gid,
                    "direction": direction,
                    "mean_indoor_score": round(mean_in, 2),
                    "views": len(idxs_sorted),
                    "new_sample_path": envs[idxs_sorted[0]].get("file_path"),
                })

        kept_envs_pre = [rec for i, rec in enumerate(envs) if i not in bad_idx_set]
        by_g: dict[str, list[dict[str, Any]]] = defaultdict(list)
        for er in kept_envs_pre:
            gid = str(er.get("group_id") or er.get("scene_group_id") or "")
            by_g[gid].append(er)

        eff_min_gv = max(1, int(min_group_views or 3))
        small_group_records: list[dict[str, Any]] = []
        kept_envs: list[dict[str, Any]] = []
        small_q_dir = out_resolved / ".quarantine_small_scene_groups"
        small_q_moved = 0
        for gid, grp in by_g.items():
            grp.sort(key=lambda x: int(x.get("view_index") or 1))
            tv = len(grp)
            if tv < eff_min_gv:
                small_q_dir.mkdir(parents=True, exist_ok=True)
                for er in grp:
                    fp_rem = pack_ops._resolve_pack_item_png(pack_dir, er, env_id_map)
                    if fp_rem and fp_rem.is_file():
                        dst_sq = small_q_dir / f"{er.get('id')}_{fp_rem.name}"
                        os.replace(fp_rem, dst_sq)
                        small_q_moved += 1
                    small_group_records.append({
                        "id": er.get("id"),
                        "group_id": gid,
                        "file_path": er.get("file_path"),
                        "remaining_views_after_audit": tv,
                    })
                continue
            for vi, er in enumerate(grp, 1):
                er["view_index"] = vi
                er["total_views"] = tv
                er["env_variant"] = "multi_angle" if tv >= 3 else "single"
                kept_envs.append(er)

        if small_group_records:
            (small_q_dir / "audit_pruned_small_groups_report.json").write_text(
                json.dumps(
                    {
                        "min_group_views": eff_min_gv,
                        "pruned_views": len(small_group_records),
                        "moved_files": small_q_moved,
                        "items": small_group_records,
                    },
                    ensure_ascii=False,
                    indent=2,
                ),
                encoding="utf-8",
            )

        tmp_e = env_idx_p.with_suffix(".json.tmp")
        tmp_e.write_text(json.dumps(kept_envs, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_e, env_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)
        report_p = q_dir / "audit_scenes_report.json"
        report_p.write_text(
            json.dumps(
                {
                    "scanned": len(valid_items),
                    "quarantined": quarantined_count,
                    "pruned_small_group_views": len(small_group_records),
                    "min_group_views": eff_min_gv,
                    "reasons": dict(quarantine_reasons),
                    "indoor_outdoor_fixed_groups": fixed_groups_cnt,
                    "indoor_outdoor_fixed_views": fixed_views_cnt,
                    "bad_items": bad_records,
                },
                ensure_ascii=False,
                indent=2,
            ),
            encoding="utf-8",
        )
        rewash_p = q_dir / "quarantine_rewash_manifest.json"
        rewash_p.write_text(json.dumps(rewash_items, ensure_ascii=False, indent=2), encoding="utf-8")
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        validation = {"status": "DRY_RUN" if not apply_quarantine else "PASS"}

    return {
        "status": "PASS" if (not apply_quarantine or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "device": str(scorer.device),
        "model_id": model_id,
        "apply_quarantine": apply_quarantine,
        "min_group_views": max(1, int(min_group_views or 3)),
        "total_scenes_scanned": len(valid_items),
        "bad_detected": len(bad_records),
        "quarantined_moved": quarantined_count,
        "clean_remaining": len(valid_items) - len(bad_records),
        "indoor_outdoor_fixed_groups": fixed_groups_cnt,
        "indoor_outdoor_fixed_views": fixed_views_cnt,
        "indoor_outdoor_samples": fixed_sample_logs[:15],
        "reasons_summary": dict(quarantine_reasons),
        "elapsed_sec": round(time.time() - t0, 2),
        "sample_bad_items": bad_records[:20],
        "validation": validation,
    }


def prune_small_scene_groups(
    out_dir: Path,
    *,
    min_group_views: int = 3,
    apply_quarantine: bool = True,
    skip_pack_validation: bool = False,
) -> dict[str, Any]:
    """
    纯 CPU 毫秒级剔除 < min_group_views（默认 3，禁用 1/2 视角）的场景组：
      - 将不足视角的整组安全可逆隔离至 <out_dir>/.quarantine_small_scene_groups/<原相对路径>；
      - 重算保留组 view_index/total_views/env_variant 并原子写回 规则/场景索引.json 与 资产清单.json。
    """
    t0 = time.time()
    eff_min = max(1, int(min_group_views or 3))
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"prune_small_scene_groups 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    env_idx_p = pack_ops._pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    if not env_idx_p.is_file():
        raise FileNotFoundError(f"未找到场景索引文件: {env_idx_p}")
    envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8"))
    env_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["env_dir"])

    by_g: dict[str, list[tuple[dict[str, Any], Path | None]]] = defaultdict(list)
    for idx, rec in enumerate(envs):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, env_id_map)
        if fp is not None and fp.is_file() and fp.stat().st_size > 0:
            gid = str(rec.get("group_id") or rec.get("scene_group_id") or rec.get("id") or idx)
            by_g[gid].append((rec, fp))

    size_dist_before = dict(sorted(Counter(len(v) for v in by_g.values()).items()))
    kept_envs: list[dict[str, Any]] = []
    pruned_records: list[dict[str, Any]] = []
    pruned_groups = 0
    kept_groups = 0
    moved_files = 0
    q_dir = out_resolved / ".quarantine_small_scene_groups"

    for gid, grp in by_g.items():
        grp.sort(key=lambda x: (int(x[0].get("view_index") or 1), str(x[0].get("id") or "")))
        tv = len(grp)
        if tv < eff_min:
            pruned_groups += 1
            for rec, fp in grp:
                rel_p = str(rec.get("file_path") or (fp.relative_to(pack_dir).as_posix() if fp and fp.is_relative_to(pack_dir) else ""))
                if apply_quarantine and fp and fp.is_file():
                    dst = q_dir / (rel_p if rel_p else f"{rec.get('id')}_{fp.name}")
                    dst.parent.mkdir(parents=True, exist_ok=True)
                    os.replace(fp, dst)
                    moved_files += 1
                pruned_records.append({
                    "id": rec.get("id"),
                    "group_id": gid,
                    "views_in_group": tv,
                    "file_path": rel_p,
                })
            continue
        kept_groups += 1
        for vi, (rec, _fp) in enumerate(grp, 1):
            rec_new = dict(rec)
            rec_new["view_index"] = vi
            rec_new["total_views"] = tv
            rec_new["env_variant"] = "multi_angle" if tv >= 3 else "single"
            kept_envs.append(rec_new)

    size_dist_after = dict(
        sorted(Counter(Counter(str(x.get("group_id") or x.get("scene_group_id") or "") for x in kept_envs).values()).items())
    )

    if apply_quarantine:
        q_dir.mkdir(parents=True, exist_ok=True)
        tmp_e = env_idx_p.with_suffix(".json.tmp")
        tmp_e.write_text(json.dumps(kept_envs, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_e, env_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)
        (q_dir / "small_scene_groups_report.json").write_text(
            json.dumps(
                {
                    "min_group_views": eff_min,
                    "before_groups": len(by_g),
                    "before_envs": sum(len(v) for v in by_g.values()),
                    "before_size_dist": size_dist_before,
                    "pruned_groups": pruned_groups,
                    "pruned_envs": len(pruned_records),
                    "moved_files": moved_files,
                    "kept_groups": kept_groups,
                    "kept_envs": len(kept_envs),
                    "after_size_dist": size_dist_after,
                    "pruned_items": pruned_records,
                },
                ensure_ascii=False,
                indent=2,
            ),
            encoding="utf-8",
        )
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        validation = {"status": "DRY_RUN"}

    return {
        "status": "PASS" if (not apply_quarantine or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "apply_quarantine": apply_quarantine,
        "min_group_views": eff_min,
        "before_groups": len(by_g),
        "before_envs": sum(len(v) for v in by_g.values()),
        "before_size_dist": size_dist_before,
        "pruned_groups": pruned_groups,
        "pruned_envs": len(pruned_records),
        "moved_files": moved_files,
        "kept_groups": kept_groups,
        "kept_envs": len(kept_envs),
        "after_size_dist": size_dist_after,
        "elapsed_sec": round(time.time() - t0, 2),
        "validation": validation,
    }


def _compute_dhash_and_silhouette(img_path: Path) -> tuple[int, float | None, Image.Image | None]:
    """单次读取图片，同步生成 64 位 dHash、剪影主体高度占比 span_h 与 RGB PIL 图像。"""
    import numpy as np

    try:
        with Image.open(img_path) as im:
            rgb = im.convert("RGB")
            gray = rgb.convert("L")
            resamp = Image.Resampling.BILINEAR if hasattr(Image, "Resampling") else Image.BILINEAR
            small = np.asarray(gray.resize((9, 8), resamp), dtype=np.int16)
            diff = small[:, :-1] > small[:, 1:]
            h_int = 0
            for bit in diff.flatten():
                h_int = (h_int << 1) | int(bool(bit))
            g_arr = np.asarray(gray, dtype=np.uint8)
            ys = np.where((g_arr < 235).any(axis=1))[0]
            span_h = float(ys[-1] - ys[0]) / float(max(1, g_arr.shape[0])) if len(ys) >= 2 else None
            return h_int, span_h, rgb
    except Exception:
        return 0, None, None


def dedup_poses_local(
    out_dir: Path,
    *,
    dry_run: bool = False,
    batch_size: int = 48,
    sim_threshold: float = 0.972,
    only_pose_categories: set[str] | None = None,
    skip_pack_validation: bool = False,
    model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL,
) -> dict[str, Any]:
    """
    使用本机 Apple M4 MPS SigLIP-SO400M + SHA-256 + 64位 dHash + 剪影高度特征免费对动作库分桶去重：
      - 重复图安全隔离移入 <out_dir>/.quarantine_dup_poses/<原相对路径>，严禁直接删除；
      - 输出 dedup_poses_report.json 并更新 规则/动作索引.json、资产清单.json 及运行 validate_dynamic_pack。
    """
    import numpy as np

    t0 = time.time()
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"dedup_poses_local 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    pose_idx_p = pack_ops._pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    pose_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["pose_dir"])

    only_cats = {c.strip().lower() for c in (only_pose_categories or set()) if c and c.strip()}
    valid_items: list[tuple[int, dict[str, Any], Path, str]] = []
    for idx, rec in enumerate(poses):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, pose_id_map)
        if not fp or not fp.is_file():
            continue
        pcat = str(rec.get("pose_category") or "human_full").strip().lower()
        if only_cats and pcat not in only_cats:
            continue
        if pcat in schema_and_recipes.V7_POSE_CAT_DIRS:
            c3 = str(rec.get("cat_l3") or schema_and_recipes.UNIVERSAL_SHAPE_BUCKET_DIR).strip()
            bkey = f"{pcat}/{c3}"
        else:
            bkey = pcat
        valid_items.append((idx, rec, fp, bkey))

    scorer = LocalSiglipScorer(model_id=model_id)
    feat_shas: list[str] = [""] * len(valid_items)
    feat_dhash: list[int] = [0] * len(valid_items)
    feat_span_h: list[float | None] = [None] * len(valid_items)
    feat_vecs: list[np.ndarray | None] = [None] * len(valid_items)

    bs = max(1, int(batch_size or 48))
    for i0 in range(0, len(valid_items), bs):
        chunk = valid_items[i0 : i0 + bs]
        pil_batch: list[Image.Image] = []
        pil_pos: list[int] = []
        for off, (_, _, fp, _) in enumerate(chunk):
            pos = i0 + off
            try:
                feat_shas[pos] = hashlib.sha256(fp.read_bytes()).hexdigest()
            except Exception:
                feat_shas[pos] = ""
            dh, sh, rgb = _compute_dhash_and_silhouette(fp)
            feat_dhash[pos] = dh
            feat_span_h[pos] = sh
            if rgb is not None:
                pil_batch.append(rgb)
                pil_pos.append(pos)
        if pil_batch:
            emb = scorer.encode_images(pil_batch).float().cpu().numpy()
            emb = np.nan_to_num(emb, nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32, copy=False)
            norms = np.linalg.norm(emb, axis=-1, keepdims=True)
            emb = np.divide(emb, np.maximum(norms, 1e-8))
            for r_i, p_idx in enumerate(pil_pos):
                feat_vecs[p_idx] = emb[r_i]
        for rgb_im in pil_batch:
            rgb_im.close()

    buckets: dict[str, list[int]] = defaultdict(list)
    for pos, (_, _, _, bkey) in enumerate(valid_items):
        buckets[bkey].append(pos)

    dup_idx_set: set[int] = set()
    dup_records: list[dict[str, Any]] = []
    reason_counts: Counter[str] = Counter()
    pool_stats: dict[str, dict[str, int]] = {}
    dhash_siglip_floor = 0.94
    min_cand_sim = min(dhash_siglip_floor, float(sim_threshold))

    for bkey, pos_list in buckets.items():
        total_b = len(pos_list)
        kept_cnt = 0
        kept_pos: list[int] = []
        kept_dh: list[int] = []
        kept_sh: list[float | None] = []
        seen_sha: dict[str, int] = {}

        first_vec = next((feat_vecs[p] for p in pos_list if feat_vecs[p] is not None), None)
        vec_dim = int(first_vec.shape[0]) if first_vec is not None else 0
        kept_mat = np.zeros((total_b, vec_dim), dtype=np.float32) if vec_dim > 0 else None

        for pos in pos_list:
            idx, rec, fp, _ = valid_items[pos]
            sha = feat_shas[pos]
            dh = feat_dhash[pos]
            sh = feat_span_h[pos]
            vec = feat_vecs[pos]

            matched_pos: int | None = None
            reason = ""
            if sha and sha in seen_sha:
                matched_pos = seen_sha[sha]
                reason = "exact_sha256"
            elif vec is not None and kept_mat is not None and kept_cnt > 0:
                sims = kept_mat[:kept_cnt] @ vec
                cands = np.where(sims >= min_cand_sim)[0]
                if len(cands) > 0:
                    cands_sorted = cands[np.argsort(-sims[cands])]
                    for k_i in cands_sorted:
                        sim_v = float(sims[k_i])
                        hd = bin(dh ^ kept_dh[k_i]).count("1")
                        if hd <= 4 and sim_v >= dhash_siglip_floor:
                            matched_pos = kept_pos[k_i]
                            reason = f"dhash_siglip(hd={hd},sim={sim_v:.4f})"
                            break
                        if sim_v >= sim_threshold:
                            k_sh = kept_sh[k_i]
                            if sh is not None and k_sh is not None and abs(sh - k_sh) <= 0.05:
                                matched_pos = kept_pos[k_i]
                                reason = f"siglip_silhouette(sim={sim_v:.4f},dh={abs(sh - k_sh):.3f})"
                                break

            if matched_pos is not None:
                dup_idx_set.add(idx)
                m_idx, m_rec, m_fp, _ = valid_items[matched_pos]
                reason_counts[reason.split("(")[0]] += 1
                rel_fp = fp.relative_to(pack_dir).as_posix() if fp.is_relative_to(pack_dir) else str(rec.get("file_path") or fp.name)
                m_rel = m_fp.relative_to(pack_dir).as_posix() if m_fp.is_relative_to(pack_dir) else str(m_rec.get("file_path") or m_fp.name)
                dup_records.append({
                    "id": rec.get("id"),
                    "bucket": bkey,
                    "file_path": rel_fp,
                    "kept_id": m_rec.get("id"),
                    "kept_file_path": m_rel,
                    "reason": reason,
                })
            else:
                if sha:
                    seen_sha[sha] = pos
                kept_pos.append(pos)
                kept_dh.append(dh)
                kept_sh.append(sh)
                if kept_mat is not None and vec is not None:
                    kept_mat[kept_cnt] = vec
                kept_cnt += 1

        pool_stats[bkey] = {
            "total": total_b,
            "kept": kept_cnt,
            "removed": total_b - kept_cnt,
        }

    total_scanned = len(valid_items)
    removed_cnt = len(dup_records)
    kept_cnt_all = total_scanned - removed_cnt
    removed_ratio = round(removed_cnt / max(1, total_scanned), 4)

    moved_count = 0
    if (not dry_run) and dup_idx_set:
        q_dir = out_resolved / ".quarantine_dup_poses"
        q_dir.mkdir(parents=True, exist_ok=True)
        for pos, (idx, rec, fp, _) in enumerate(valid_items):
            if idx not in dup_idx_set:
                continue
            rel_path = fp.relative_to(pack_dir) if fp.is_relative_to(pack_dir) else Path(fp.name)
            dst_q = q_dir / rel_path
            dst_q.parent.mkdir(parents=True, exist_ok=True)
            if dst_q.exists():
                dst_q = q_dir / rel_path.parent / f"{rel_path.stem}_{idx}{rel_path.suffix}"
            os.replace(fp, dst_q)
            moved_count += 1

        kept_poses = [rec for i, rec in enumerate(poses) if i not in dup_idx_set]
        tmp_p = pose_idx_p.with_suffix(".json.tmp")
        tmp_p.write_text(json.dumps(kept_poses, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_p, pose_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)
        report_p = q_dir / "dedup_poses_report.json"
        report_p.write_text(
            json.dumps(
                {
                    "scanned": total_scanned,
                    "kept": kept_cnt_all,
                    "removed": removed_cnt,
                    "moved": moved_count,
                    "removed_ratio": removed_ratio,
                    "sim_threshold": sim_threshold,
                    "reasons": dict(reason_counts),
                    "by_pool": pool_stats,
                    "sample_pairs": dup_records[:30],
                    "removed_items": dup_records,
                },
                ensure_ascii=False,
                indent=2,
            ),
            encoding="utf-8",
        )
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        validation = {"status": "DRY_RUN" if dry_run else "PASS"}

    return {
        "status": "PASS" if (dry_run or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "device": str(scorer.device),
        "model_id": model_id,
        "dry_run": dry_run,
        "sim_threshold": sim_threshold,
        "total_poses_scanned": total_scanned,
        "kept_poses": kept_cnt_all,
        "removed_duplicates": removed_cnt,
        "moved_to_quarantine": moved_count,
        "removed_ratio": removed_ratio,
        "reasons_summary": dict(reason_counts),
        "by_pool": pool_stats,
        "sample_pairs": dup_records[:20],
        "elapsed_sec": round(time.time() - t0, 2),
        "validation": validation,
    }


POSE_AUDIT_CONTRAST_PAIRS: tuple[tuple[str, str], ...] = (
    # 0 (anatomy_broken): 解剖畸形 / 断肢 / 穿模 / 假肢残缺
    (
        "a broken surreal anatomically impossible line drawing where a leg grows out of a head or neck, severed floating limb, disembodied stump, or mangled body parts",
        "a clean anatomically normal fashion pose line drawing of a person, mannequin, hands, folded garment, or pair of shoes",
    ),
    # 1 (extreme_face): 倒置 / 纯大头人脸无服饰展示
    (
        "an upside-down portrait or extreme close-up of a giant human face and hair alone with almost no clothing visible",
        "a fashion outfit pose line drawing clearly showing jacket, shirt, pants, shoes, or product",
    ),
    # 2 (acrobatic_stunt): 悬浮 / 倒立 / 杂技失重怪异动作
    (
        "a bizarre acrobatic stunt line drawing of a person floating in midair, doing a handstand, upside down, extreme high kick, or impossible contortion",
        "an everyday natural standing, walking, sitting, or casual street style fashion pose or folded item",
    ),
    # 3 (wide_kick): 极度广角仰拍脚踹镜头 + 躯干畸变截断
    (
        "an extreme wide-angle foreshortened pose kicking a giant shoe directly at the camera while the torso or arm is cut off or distorted",
        "a balanced normal perspective fashion pose, natural shoe walking view, or standalone shoes",
    ),
    # 4 (dual_person): 双人 / 多人混杂兜底
    (
        "a line drawing of two people or two mannequins standing side by side together",
        "a line drawing of a single person, one mannequin, hands, or standalone shoes",
    ),
    # 5 (empty_scribble): 极少线条 / 残缺涂抹污渍
    (
        "an almost blank empty page with tiny scattered dots, broken smudges, or unreadable scribbles",
        "a clear complete fashion pose or product line drawing",
    ),
    # 6 (bg_no_subject): 空栏杆/街景背景无服饰主体
    (
        "line drawing of empty railings, fence, architecture, or background scenery with no fashion outfit and no main human subject",
        "a clear line drawing of a fashion mannequin, person wearing clothes, hands, or pair of shoes",
    ),
)


def _extract_pose_audit_cpu_features(
    item: tuple[int, str, Path],
) -> tuple[int, int, float, float, float, float, float, Image.Image | None]:
    """工作线程单次读取动作线稿并提取像素占比、边界留白、跨度与 384px 解码图。"""
    import io
    import numpy as np

    pos, _rel, fp = item
    try:
        raw = fp.read_bytes()
        with Image.open(io.BytesIO(raw)) as im_raw:
            im_raw.draft("RGB", (384, 384))
            rgb = im_raw.convert("RGB")
        gray = np.asarray(rgb.convert("L"), dtype=np.uint8)
        ink = gray < 235
        h, w = gray.shape
        ink_r = float(ink.mean())
        top12 = float(ink[: max(1, int(h * 0.12)), :].mean())
        bot12 = float(ink[min(h - 1, int(h * 0.88)) :, :].mean())
        ys, xs = np.where(ink)
        span_h = float(ys.max() - ys.min()) / max(1, h) if len(ys) >= 2 else 0.0
        span_w = float(xs.max() - xs.min()) / max(1, w) if len(xs) >= 2 else 0.0
        return pos, len(raw), ink_r, top12, bot12, span_h, span_w, rgb
    except Exception:
        return pos, 0, 0.0, 0.0, 0.0, 0.0, 0.0, None


def audit_poses_local(
    out_dir: Path,
    *,
    apply_quarantine: bool = True,
    batch_size: int = 64,
    anat_threshold: float = 1.5,
    face_threshold: float = 1.5,
    stunt_threshold: float = 4.2,
    kick_threshold: float = 5.5,
    dual_threshold: float = 3.0,
    scribble_threshold: float = 2.0,
    bg_threshold: float = 1.5,
    skip_pack_validation: bool = False,
    model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL,
) -> dict[str, Any]:
    """
    本机 Mac Apple M4 MPS SigLIP-SO400M + 线稿几何连通门禁 零费用动作质量审计：
      - 拦截并隔离严重人体解剖畸形/断肢穿模、倒置纯人脸大头、悬浮杂技怪异姿势、极度广角畸变踹鞋、双人混杂与残缺空白图；
      - 隔离文件安全可逆移入 <out_dir>/.quarantine_bad_poses/<原相对路径>，同步更新 规则/动作索引.json 与 资产清单.json；
      - 支持复用 .distill_cache/pose_audit_siglip_cache.npz 增量向量缓存实现二次调参秒级重审。
    """
    from concurrent.futures import ThreadPoolExecutor
    import numpy as np

    t0 = time.time()
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"audit_poses_local 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    pose_idx_p = pack_ops._pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    if not pose_idx_p.is_file():
        return {"status": "PASS", "apply_quarantine": apply_quarantine, "total_poses_scanned": 0, "bad_detected": 0}
    poses: list[dict[str, Any]] = json.loads(pose_idx_p.read_text(encoding="utf-8"))
    pose_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["pose_dir"])

    pack_dir_resolved = pack_dir.resolve()
    valid_items: list[tuple[int, dict[str, Any], Path, str]] = []
    for idx, rec in enumerate(poses):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, pose_id_map)
        if fp and fp.is_file() and fp.stat().st_size > 0:
            fp_resolved = fp.resolve()
            if fp_resolved.is_relative_to(pack_dir_resolved):
                rel_p = fp_resolved.relative_to(pack_dir_resolved).as_posix()
            else:
                raw_rel = str(rec.get("file_path") or "").strip()
                raw_path = Path(raw_rel) if raw_rel else None
                if raw_path is not None and not raw_path.is_absolute():
                    cand_resolved = (pack_dir_resolved / raw_path).resolve()
                    rel_p = cand_resolved.relative_to(pack_dir_resolved).as_posix() if cand_resolved.is_relative_to(pack_dir_resolved) else fp.name
                else:
                    rel_p = fp.name
            valid_items.append((idx, rec, fp, rel_p))

    n_total = len(valid_items)
    if n_total == 0:
        return {"status": "PASS", "apply_quarantine": apply_quarantine, "total_poses_scanned": 0, "bad_detected": 0}

    cache_dir = out_resolved / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    cache_npz = cache_dir / "pose_audit_siglip_cache.npz"
    cached_map: dict[str, tuple[int, np.ndarray, float, float, float, float, float]] = {}
    if cache_npz.is_file():
        try:
            with np.load(cache_npz, allow_pickle=False) as z:
                c_keys = z["keys"]
                c_sizes = z["sizes"]
                c_emb = z["emb"]
                c_ink = z["ink_ratio"]
                c_t12 = z["top12"]
                c_b12 = z["bot12"]
                c_sh = z["span_h"]
                c_sw = z["span_w"]
                for ik in range(len(c_keys)):
                    cached_map[str(c_keys[ik])] = (
                        int(c_sizes[ik]),
                        c_emb[ik].astype(np.float32, copy=False),
                        float(c_ink[ik]),
                        float(c_t12[ik]),
                        float(c_b12[ik]),
                        float(c_sh[ik]),
                        float(c_sw[ik]),
                    )
        except Exception:
            cached_map = {}

    scorer = LocalSiglipScorer(model_id=model_id)
    device_name = str(scorer.device)
    flat_audit_prompts = [t for pair in POSE_AUDIT_CONTRAST_PAIRS for t in pair]
    audit_txt = scorer.encode_texts(flat_audit_prompts).float().cpu().numpy()
    pose_cls_prompts = [t for pair in POSE_CONTRAST_PAIRS for t in pair]
    cls_txt = scorer.encode_texts(pose_cls_prompts).float().cpu().numpy()
    emb_dim = int(audit_txt.shape[1])

    emb_mat = np.zeros((n_total, emb_dim), dtype=np.float32)
    sizes = np.zeros((n_total,), dtype=np.int64)
    ink_r = np.zeros((n_total,), dtype=np.float32)
    top12_r = np.zeros((n_total,), dtype=np.float32)
    bot12_r = np.zeros((n_total,), dtype=np.float32)
    span_h_r = np.zeros((n_total,), dtype=np.float32)
    span_w_r = np.zeros((n_total,), dtype=np.float32)

    miss_indices: list[int] = []
    for pos, (_idx, _rec, fp, rel_p) in enumerate(valid_items):
        sz = fp.stat().st_size
        sizes[pos] = sz
        hit = cached_map.get(rel_p)
        if hit is not None and hit[0] == sz and hit[1].ndim == 1 and hit[1].shape[0] == emb_dim:
            emb_mat[pos] = hit[1]
            ink_r[pos] = hit[2]
            top12_r[pos] = hit[3]
            bot12_r[pos] = hit[4]
            span_h_r[pos] = hit[5]
            span_w_r[pos] = hit[6]
        else:
            miss_indices.append(pos)

    if miss_indices:
        bs = max(1, int(batch_size or 64))
        miss_jobs = [(pos, valid_items[pos][3], valid_items[pos][2]) for pos in miss_indices]
        with ThreadPoolExecutor(max_workers=8) as pool:
            for c0 in range(0, len(miss_jobs), bs):
                batch_pil: list[Image.Image] = []
                batch_pos: list[int] = []
                for pos, sz, ir, t12, b12, sh, sw, rgb in pool.map(_extract_pose_audit_cpu_features, miss_jobs[c0 : c0 + bs]):
                    sizes[pos] = sz
                    ink_r[pos] = ir
                    top12_r[pos] = t12
                    bot12_r[pos] = b12
                    span_h_r[pos] = sh
                    span_w_r[pos] = sw
                    if rgb is not None:
                        batch_pil.append(rgb)
                        batch_pos.append(pos)
                if batch_pil:
                    feats = scorer.encode_images(batch_pil).float().cpu().numpy()
                    feats = np.nan_to_num(feats, nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32, copy=False)
                    norms = np.linalg.norm(feats, axis=-1, keepdims=True)
                    feats = np.divide(feats, np.maximum(norms, 1e-8))
                    if feats.shape[1] != emb_mat.shape[1]:
                        raise ValueError(
                            f"SigLIP image/text embedding dim mismatch: image={feats.shape[1]} != text={emb_mat.shape[1]}"
                        )
                    for ri, pi in enumerate(batch_pos):
                        emb_mat[pi] = feats[ri]
                for im_p in batch_pil:
                    im_p.close()

        tmp_npz = cache_dir / "pose_audit_siglip_cache.tmp.npz"
        np.savez(
            tmp_npz,
            keys=np.array([x[3] for x in valid_items]),
            sizes=sizes,
            emb=emb_mat.astype(np.float16),
            ink_ratio=ink_r,
            top12=top12_r,
            bot12=bot12_r,
            span_h=span_h_r,
            span_w=span_w_r,
        )
        os.replace(tmp_npz, cache_npz)

    with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
        raw_audit = (emb_mat @ audit_txt.T) * 100.0
        raw_cls = (emb_mat @ cls_txt.T) * 100.0

    bad_idx_set: set[int] = set()
    bad_records: list[dict[str, Any]] = []
    reasons_summary: Counter[str] = Counter()

    for pos, (idx, rec, fp, rel_p) in enumerate(valid_items):
        anat = float(raw_audit[pos, 0] - raw_audit[pos, 1])
        face = float(raw_audit[pos, 2] - raw_audit[pos, 3])
        stunt = float(raw_audit[pos, 4] - raw_audit[pos, 5])
        kick = float(raw_audit[pos, 6] - raw_audit[pos, 7])
        dual = float(raw_audit[pos, 8] - raw_audit[pos, 9])
        scrib = float(raw_audit[pos, 10] - raw_audit[pos, 11])
        bg_only = float(raw_audit[pos, 12] - raw_audit[pos, 13])

        empty_prod = float(raw_cls[pos, 0] - raw_cls[pos, 1])
        dual_cls = float(raw_cls[pos, 12] - raw_cls[pos, 13])
        no_leg_shoe = float(raw_cls[pos, 14] - raw_cls[pos, 15])
        ir = float(ink_r[pos])
        sh = float(span_h_r[pos])

        reason = ""
        if ir < 0.002 or sh < 0.10:
            reason = "empty_blank_wireframe"
        elif scrib >= float(scribble_threshold) and ir < 0.012:
            reason = "broken_scribble_smudge"
        elif bg_only >= float(bg_threshold) and empty_prod < 3.0:
            reason = "bg_no_subject"
        elif face >= float(face_threshold):
            reason = "upside_down_or_extreme_face"
        elif empty_prod < 2.0 and (anat >= float(anat_threshold) or (anat >= 0.8 and (stunt >= 2.0 or kick >= 4.5))):
            reason = "anatomy_broken_or_mangled"
        elif empty_prod < 2.0 and kick >= float(kick_threshold) and (anat >= -1.8 or stunt >= 1.0):
            reason = "wide_kick_distorted"
        elif empty_prod < 2.0 and stunt >= float(stunt_threshold):
            reason = "extreme_acrobatic_stunt"
        elif dual >= float(dual_threshold) + 1.5:
            reason = "dual_person_wireframe"
        elif dual >= float(dual_threshold) or (dual_cls >= 2.8 and empty_prod < 2.0):
            is_d, _ = _is_dual_mannequin_wireframe(fp, empty_prod=empty_prod, dual_score=max(dual, dual_cls), no_leg_shoe=no_leg_shoe)
            if is_d:
                reason = "dual_person_wireframe"

        if reason:
            bad_idx_set.add(idx)
            reasons_summary[reason] += 1
            bad_records.append({
                "id": rec.get("id"),
                "asset_uid": rec.get("asset_uid"),
                "pose_category": rec.get("pose_category"),
                "file_path": rel_p,
                "reason": reason,
                "scores": {
                    "anat": round(anat, 2),
                    "face": round(face, 2),
                    "stunt": round(stunt, 2),
                    "kick": round(kick, 2),
                    "dual": round(dual, 2),
                    "scrib": round(scrib, 2),
                    "bg_only": round(bg_only, 2),
                    "empty_prod": round(empty_prod, 2),
                    "ink_ratio": round(ir, 4),
                    "span_h": round(sh, 3),
                },
            })

    moved_count = 0
    if apply_quarantine and bad_idx_set:
        q_dir = out_resolved / ".quarantine_bad_poses"
        q_dir.mkdir(parents=True, exist_ok=True)
        q_dir_resolved = q_dir.resolve()
        for _pos, (idx, _rec, fp, rel_p) in enumerate(valid_items):
            if idx not in bad_idx_set:
                continue
            if fp.is_file():
                dst_q = q_dir / rel_p
                try:
                    dst_q_resolved = dst_q.resolve()
                    is_safe = dst_q_resolved.is_relative_to(q_dir_resolved) and dst_q_resolved != q_dir_resolved
                except Exception:
                    is_safe = False
                if not is_safe:
                    dst_q = q_dir / fp.name
                dst_q.parent.mkdir(parents=True, exist_ok=True)
                if dst_q.exists():
                    dst_q = dst_q.parent / f"{dst_q.stem}_{idx}{dst_q.suffix}"
                os.replace(fp, dst_q)
                moved_count += 1
        kept_poses = [rec for i, rec in enumerate(poses) if i not in bad_idx_set]
        tmp_p = pose_idx_p.with_suffix(".json.tmp")
        tmp_p.write_text(json.dumps(kept_poses, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_p, pose_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)
        (q_dir / "audit_poses_report.json").write_text(
            json.dumps(
                {
                    "scanned": n_total,
                    "bad_detected": len(bad_records),
                    "moved": moved_count,
                    "reasons": dict(reasons_summary),
                    "bad_items": bad_records,
                },
                ensure_ascii=False,
                indent=2,
            ),
            encoding="utf-8",
        )
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        validation = {"status": "DRY_RUN" if not apply_quarantine else "PASS"}

    return {
        "status": "PASS" if (not apply_quarantine or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "device": device_name,
        "apply_quarantine": apply_quarantine,
        "total_poses_scanned": n_total,
        "bad_detected": len(bad_records),
        "quarantined_moved": moved_count,
        "clean_remaining": n_total - len(bad_records),
        "reasons_summary": dict(reasons_summary),
        "sample_bad_items": bad_records[:30],
        "elapsed_sec": round(time.time() - t0, 2),
        "validation": validation,
    }


def _plan_subgroup_sizes(n: int, min_v: int = 3, max_v: int = 4) -> list[int]:
    """将 >= 5 的同质视角数无损划分为仅含 3 与 4 视角的子组列表；5 张特例优选 4 张。"""
    if n < min_v:
        return []
    if n <= max_v:
        return [n]
    if n == 5:
        return [4]
    q, r = divmod(n, 4)
    if r == 0:
        return [4] * q
    if r == 3:
        return [4] * q + [3]
    if r == 2:
        return [4] * max(0, q - 1) + [3, 3]
    # r == 1 (如 9=3+3+3, 13=4+3+3+3)
    return [4] * max(0, q - 2) + [3, 3, 3]


def _extract_scene_opt_cpu_features(
    item: tuple[int, str, Path, bool],
) -> tuple[int, str, str, int, Any, dict[str, Any], Image.Image | None]:
    """工作线程单次读取图片并提取 MD5、64位 dHash、8x8 空间RGB向量、光影视觉特征与 384px 解码图。"""
    import io
    import numpy as np
    from . import scene_distiller

    pos, _rel_p, fp, fallback_in = item
    try:
        raw = fp.read_bytes()
        md5_hex = hashlib.md5(raw).hexdigest()
        with Image.open(io.BytesIO(raw)) as im_raw:
            im_raw.draft("RGB", (384, 384))
            rgb_full = im_raw.convert("RGB")
        resamp = Image.Resampling.BILINEAR if hasattr(Image, "Resampling") else Image.BILINEAR
        gray9 = rgb_full.convert("L").resize((9, 8), resamp)
        g_arr = np.asarray(gray9, dtype=np.int16)
        diff = g_arr[:, :-1] > g_arr[:, 1:]
        dh_int = 0
        for b in diff.flatten():
            dh_int = (dh_int << 1) | int(bool(b))
        dh_hex = f"{dh_int:016x}"

        # 8x8 空间色彩均值向量（去均值后 L2 归一化，精准捕捉同构图死角重拍）
        small8 = np.asarray(rgb_full.resize((8, 8), resamp), dtype=np.float32).reshape(-1)
        small8 = small8 - float(np.mean(small8))
        nrm = float(np.linalg.norm(small8))
        rgb_vec = (small8 / max(nrm, 1e-6)).astype(np.float32, copy=False)

        # 提取绿植/色温/亮度与 indoor/outdoor 视觉特征
        rgb96 = rgb_full.resize((96, 128), resamp)
        hsv_im = rgb96.convert("HSV")
        rgb_np = np.asarray(rgb96, dtype=np.float32)
        hsv_np = np.asarray(hsv_im, dtype=np.float32)
        h_deg = hsv_np[:, :, 0] * (360.0 / 255.0)
        sat = hsv_np[:, :, 1] / 255.0
        val = hsv_np[:, :, 2] / 255.0
        green_ratio = float(np.mean((h_deg >= 55.0) & (h_deg <= 168.0) & (sat >= 0.15) & (val >= 0.12)))
        sky_ratio = float(np.mean((h_deg[:48, :] >= 175.0) & (h_deg[:48, :] <= 250.0) & (sat[:48, :] >= 0.12) & (val[:48, :] >= 0.35)))
        neutral_wall = float(np.mean((sat < 0.12) & (val > 0.32)))
        luma = float(np.mean(val) * 255.0)
        upper_luma = float(np.mean(val[:48, :]) * 255.0)
        warmth = float(np.mean(rgb_np[:, :, 0] - rgb_np[:, :, 2]))
        if green_ratio < 0.03 and sky_ratio < 0.04 and neutral_wall >= 0.60:
            vis_in = True
        elif green_ratio < 0.02 and sky_ratio < 0.025 and neutral_wall >= 0.42 and upper_luma < 218.0:
            vis_in = True
        elif green_ratio >= 0.12 or sky_ratio >= 0.15:
            vis_in = False
        else:
            vis_in = bool(fallback_in)
        time_bucket = "night" if luma < 72.0 else "daylight"
        if time_bucket == "night":
            ltag = "night_trail"
        elif vis_in:
            ltag = "indoor_window"
        elif green_ratio >= 0.42:
            ltag = "forest_shade"
        elif warmth >= 12.0:
            ltag = "golden_side"
        elif luma >= 145.0:
            ltag = "morning_crisp"
        else:
            ltag = "overcast_day"
        _ = scene_distiller
        prof = {
            "green_ratio": round(green_ratio, 4),
            "is_indoor_px": vis_in,
            "time_bucket": time_bucket,
            "lighting_tag": ltag,
            "luma": round(luma, 2),
        }
        return pos, md5_hex, dh_hex, dh_int, rgb_vec, prof, rgb_full
    except Exception:
        return pos, "", "0" * 16, 0, np.zeros((192,), dtype=np.float32), {}, None


def optimize_scenes_local(
    out_dir: Path,
    *,
    dry_run: bool = False,
    batch_size: int = 48,
    intra_dup_sim: float = 0.960,
    style_split_sim: float = 0.75,
    cross_group_sim: float = 0.955,
    min_group_views: int = 3,
    max_group_views: int = 4,
    prefer_group_ids: set[str] | None = None,
    skip_pack_validation: bool = False,
    model_id: str = DEFAULT_LOCAL_SIGLIP_MODEL,
) -> dict[str, Any]:
    """
    使用本机 Apple M4 MPS SigLIP-SO400M + dHash + 空间RGB向量 免费对实景空镜组执行全量查重、异风格拆组与统一规范化：
      - Stage A：同组内剔除重复/高度近似机位视角（< 3 有效视角或整体单调同质组整组隔离）
      - Stage B：同组内多风格/跨室内外混串拆离，> 4 张大组按视觉凝聚力拆分为严格 3 或 4 张/组
      - Stage C：跨组查重，优先保留平台已使用组与 4 视角组，清除跨波次重复入库组
      - Stage D：未迁移原位视角保留原 ID/文件路径以实现火山 TOS 零重传；新拆子组赋予 env-XXXX 顺延编号与统一光影文案
    """
    from concurrent.futures import ThreadPoolExecutor
    import numpy as np
    from . import scene_distiller

    t0 = time.time()
    out_resolved, pack_dir, is_zh = pack_ops._resolve_pack_layout(out_dir, for_write=False)
    if not is_zh:
        raise ValueError(f"optimize_scenes_local 仅支持中文资产库结构: {out_dir}")
    p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
    env_idx_p = pack_ops._pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
    if not env_idx_p.is_file():
        raise FileNotFoundError(f"未找到场景索引文件: {env_idx_p}")
    envs: list[dict[str, Any]] = json.loads(env_idx_p.read_text(encoding="utf-8"))
    env_id_map = pack_ops._build_sidecar_id_to_png_map(p_info["env_dir"])

    valid_items: list[tuple[int, dict[str, Any], Path, str]] = []
    for idx, rec in enumerate(envs):
        if not isinstance(rec, dict):
            continue
        fp = pack_ops._resolve_pack_item_png(pack_dir, rec, env_id_map)
        if not fp or not fp.is_file() or fp.stat().st_size <= 0:
            continue
        rel_p = fp.relative_to(pack_dir).as_posix() if fp.is_relative_to(pack_dir) else str(rec.get("file_path") or fp.name)
        valid_items.append((idx, rec, fp, rel_p))

    n_total = len(valid_items)
    if n_total == 0:
        return {"status": "PASS", "dry_run": dry_run, "total_envs_scanned": 0, "kept_groups": 0, "kept_envs": 0}

    # 读取/复用增量特征缓存 (.distill_cache/scene_opt_siglip_cache.npz)
    cache_dir = out_resolved / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    cache_npz = cache_dir / "scene_opt_siglip_cache.npz"
    cached_map: dict[str, tuple[int, str, str, int, np.ndarray, np.ndarray, float, float, int, str, str]] = {}
    if cache_npz.is_file():
        try:
            with np.load(cache_npz, allow_pickle=False) as z:
                c_keys = z["keys"]
                c_sizes = z["sizes"]
                c_md5 = z["md5"]
                c_dhex = z["dhex"]
                c_dhint = z["dhint"]
                c_emb = z["emb"]
                c_rgb = z["rgb8"]
                c_inm = z["indoor_margin"]
                c_gr = z["green_ratio"]
                c_visin = z["vis_indoor"]
                c_tb = z["time_bucket"]
                c_lt = z["ltag"]
                for i_k in range(len(c_keys)):
                    cached_map[str(c_keys[i_k])] = (
                        int(c_sizes[i_k]),
                        str(c_md5[i_k]),
                        str(c_dhex[i_k]),
                        int(c_dhint[i_k]),
                        c_emb[i_k].astype(np.float32, copy=False),
                        c_rgb[i_k].astype(np.float32, copy=False),
                        float(c_inm[i_k]),
                        float(c_gr[i_k]),
                        int(c_visin[i_k]),
                        str(c_tb[i_k]),
                        str(c_lt[i_k]),
                    )
        except Exception:
            cached_map = {}

    md5_arr: list[str] = [""] * n_total
    dhex_arr: list[str] = ["0" * 16] * n_total
    dhint_arr: list[int] = [0] * n_total
    emb_mat = np.zeros((n_total, 1152), dtype=np.float32)
    rgb_mat = np.zeros((n_total, 192), dtype=np.float32)
    in_margin_arr = np.zeros((n_total,), dtype=np.float32)
    green_arr = np.zeros((n_total,), dtype=np.float32)
    vis_in_arr: list[bool] = [False] * n_total
    tb_arr: list[str] = ["daylight"] * n_total
    lt_arr: list[str] = ["overcast_day"] * n_total
    fsize_arr: list[int] = [0] * n_total

    miss_indices: list[int] = []
    for pos, (_idx, rec, fp, rel_p) in enumerate(valid_items):
        sz = fp.stat().st_size
        fsize_arr[pos] = sz
        hit = cached_map.get(rel_p)
        if hit is not None and hit[0] == sz and hit[4].shape[0] == 1152:
            md5_arr[pos] = hit[1]
            dhex_arr[pos] = hit[2]
            dhint_arr[pos] = hit[3]
            emb_mat[pos] = hit[4]
            rgb_mat[pos] = hit[5]
            in_margin_arr[pos] = hit[6]
            green_arr[pos] = hit[7]
            vis_in_arr[pos] = bool(hit[8])
            tb_arr[pos] = hit[9]
            lt_arr[pos] = hit[10]
        else:
            miss_indices.append(pos)

    device_name = "cache"
    if miss_indices:
        scorer = LocalSiglipScorer(model_id=model_id)
        device_name = str(scorer.device)
        in_txt_feats = scorer.encode_texts(list(SCENE_CONTRAST_PAIRS[4]))
        bs = max(1, int(batch_size or 48))
        miss_jobs = [
            (
                pos,
                valid_items[pos][3],
                valid_items[pos][2],
                bool(valid_items[pos][1].get("is_indoor")) or str(valid_items[pos][1].get("space_env") or "") == "indoor",
            )
            for pos in miss_indices
        ]
        with ThreadPoolExecutor(max_workers=8) as pool:
            for c0 in range(0, len(miss_jobs), bs):
                sub_jobs = miss_jobs[c0 : c0 + bs]
                pil_batch: list[Image.Image] = []
                pil_pos: list[int] = []
                for pos, md5_h, dh_hex, dh_int, rgb_v, prof, pil_im in pool.map(_extract_scene_opt_cpu_features, sub_jobs):
                    md5_arr[pos] = md5_h
                    dhex_arr[pos] = dh_hex
                    dhint_arr[pos] = dh_int
                    rgb_mat[pos] = rgb_v
                    green_arr[pos] = float(prof.get("green_ratio", 0.0))
                    vis_in_arr[pos] = bool(prof.get("is_indoor_px", False))
                    tb_arr[pos] = str(prof.get("time_bucket") or "daylight")
                    lt_arr[pos] = str(prof.get("lighting_tag") or "overcast_day")
                    if pil_im is not None:
                        pil_batch.append(pil_im)
                        pil_pos.append(pos)
                if pil_batch:
                    img_t = scorer.encode_images(pil_batch)
                    margins = ((img_t @ in_txt_feats.T) * 100.0).float().cpu().numpy()
                    emb_np = np.nan_to_num(img_t.float().cpu().numpy(), nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32, copy=False)
                    norms = np.linalg.norm(emb_np, axis=-1, keepdims=True)
                    emb_np = np.divide(emb_np, np.maximum(norms, 1e-8))
                    if emb_np.shape[1] != emb_mat.shape[1]:
                        emb_mat = np.zeros((n_total, emb_np.shape[1]), dtype=np.float32)
                    for r_i, p_i in enumerate(pil_pos):
                        emb_mat[p_i] = emb_np[r_i]
                        in_margin_arr[p_i] = float(margins[r_i, 0] - margins[r_i, 1])
                for im_p in pil_batch:
                    im_p.close()

        tmp_npz = cache_dir / "scene_opt_siglip_cache.tmp.npz"
        np.savez(
            tmp_npz,
            keys=np.array([x[3] for x in valid_items]),
            sizes=np.array(fsize_arr, dtype=np.int64),
            md5=np.array(md5_arr),
            dhex=np.array(dhex_arr),
            dhint=np.array(dhint_arr, dtype=np.uint64),
            emb=emb_mat.astype(np.float16),
            rgb8=rgb_mat.astype(np.float16),
            indoor_margin=in_margin_arr,
            green_ratio=green_arr,
            vis_indoor=np.array([1 if v else 0 for v in vis_in_arr], dtype=np.int8),
            time_bucket=np.array(tb_arr),
            ltag=np.array(lt_arr),
        )
        os.replace(tmp_npz, cache_npz)

    # 按组组织扫描顺序
    orig_groups: dict[str, list[int]] = defaultdict(list)
    for pos, (_idx, rec, _fp, _rel) in enumerate(valid_items):
        gid = str(rec.get("group_id") or rec.get("scene_group_id") or rec.get("id") or pos)
        orig_groups[gid].append(pos)
    for gid in orig_groups:
        orig_groups[gid].sort(key=lambda p: (int(valid_items[p][1].get("view_index") or 1), str(valid_items[p][1].get("id") or "")))

    eff_min_v = max(1, int(min_group_views or 3))
    eff_max_v = max(eff_min_v, int(max_group_views or 4))

    def _effective_is_indoor(p: int) -> bool:
        rec_p = valid_items[p][1]
        base_in = bool(rec_p.get("is_indoor")) or str(rec_p.get("space_env") or "").strip().lower() == "indoor"
        m = float(in_margin_arr[p])
        if m >= 6.0:
            return True
        if m <= -6.0:
            return False
        return base_in

    def _effective_carrier(p: int) -> str:
        rec_p = valid_items[p][1]
        c = str(rec_p.get("carrier_type") or "").strip().lower()
        if c:
            return c
        pl = str(rec_p.get("placement") or "").strip().lower()
        if pl == "flatlay":
            return "tabletop"
        if pl == "floor_stand":
            return "floor_surface"
        return "human_space"

    dropped_views: list[dict[str, Any]] = []
    candidate_groups: list[dict[str, Any]] = []
    reason_counts: Counter[str] = Counter()

    def _mark_dropped(pos_list: list[int], orig_gid: str, reason: str, extra: dict[str, Any] | None = None) -> None:
        reason_counts[reason] += len(pos_list)
        for p in pos_list:
            _idx, rec, _fp, rel_p = valid_items[p]
            item = {
                "pos": p,
                "id": rec.get("id"),
                "asset_uid": rec.get("asset_uid"),
                "orig_group_id": orig_gid,
                "file_path": rel_p,
                "reason": reason,
            }
            if extra:
                item.update(extra)
            dropped_views.append(item)

    def _select_diverse_k(cands: list[int], k: int) -> tuple[list[int], list[int]]:
        """贪心最远点采样：选出互斥差异度最大的 k 张。"""
        if len(cands) <= k:
            return list(cands), []
        sub_emb = emb_mat[cands]
        sim_m = sub_emb @ sub_emb.T
        n_c = len(cands)
        best_pair = (0, 1)
        best_s = 2.0
        for a in range(n_c):
            for b in range(a + 1, n_c):
                if float(sim_m[a, b]) < best_s:
                    best_s = float(sim_m[a, b])
                    best_pair = (a, b)
        chosen = [best_pair[0], best_pair[1]]
        chosen_set = set(chosen)
        while len(chosen) < k:
            best_nxt = -1
            best_max_s = 2.0
            for j in range(n_c):
                if j in chosen_set:
                    continue
                mx = max(float(sim_m[j, c]) for c in chosen)
                if mx < best_max_s:
                    best_max_s = mx
                    best_nxt = j
            if best_nxt < 0:
                break
            chosen.append(best_nxt)
            chosen_set.add(best_nxt)
        kept = [cands[i] for i in sorted(chosen)]
        rem = [cands[i] for i in range(n_c) if i not in chosen_set]
        return kept, rem

    def _partition_cohesive_subgroups(cands: list[int], sizes: list[int]) -> list[list[int]]:
        """将同质大于4张的视角集拆成指定大小 (3 或 4) 的连贯视觉子组。"""
        if len(sizes) <= 1:
            return [cands]
        pool = list(cands)
        out_groups: list[list[int]] = []
        for s_idx, s_len in enumerate(sizes):
            if s_idx == len(sizes) - 1 or len(pool) <= s_len:
                out_groups.append(list(pool))
                break
            mean_v = np.mean(emb_mat[pool], axis=0)
            mean_v = mean_v / max(float(np.linalg.norm(mean_v)), 1e-8)
            sims_to_mean = emb_mat[pool] @ mean_v
            seed_local = int(np.argmin(sims_to_mean))
            seed_pos = pool[seed_local]
            # 对其余成员按与种子相似度排序，选最连贯的一批
            pool_sims = emb_mat[pool] @ emb_mat[seed_pos]
            order = np.argsort(-pool_sims)
            take_pos = [pool[int(oi)] for oi in order[:s_len]]
            take_set = set(take_pos)
            # 维持组内原有 view 顺序
            out_groups.append([p for p in pool if p in take_set])
            pool = [p for p in pool if p not in take_set]
        return out_groups

    def _is_monotonous(cands: list[int]) -> tuple[bool, float, float]:
        if len(cands) < 2:
            return True, 1.0, 1.0
        sub_e = emb_mat[cands]
        sub_r = rgb_mat[cands]
        with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
            s_mat = sub_e @ sub_e.T
            r_mat = sub_r @ sub_r.T
        tri_i, tri_j = np.triu_indices(len(cands), k=1)
        med_s = float(np.median(s_mat[tri_i, tri_j]))
        med_r = float(np.median(r_mat[tri_i, tri_j]))
        # 所有视角实质是同一机位微移（如篮球架角/停车场线）
        if med_s >= 0.948 or (med_s >= 0.930 and med_r >= 0.85):
            return True, med_s, med_r
        return False, med_s, med_r

    # Stage A & Stage B（按校准阈值分段精准处理）
    def _is_intra_dup_pair(p: int, kp: int) -> tuple[bool, str]:
        if md5_arr[p] and md5_arr[p] == md5_arr[kp]:
            return True, "intra_exact_md5"
        hd = bin(int(dhint_arr[p]) ^ int(dhint_arr[kp])).count("1")
        with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
            s_val = float(np.dot(emb_mat[p], emb_mat[kp]))
            r_val = float(np.dot(rgb_mat[p], rgb_mat[kp]))
        if hd <= 6 and s_val >= 0.88:
            return True, f"intra_dhash_siglip(hd={hd},sim={s_val:.3f})"
        if hd <= 12 and s_val >= 0.935 and r_val >= 0.85:
            return True, f"intra_dhash_rgb(hd={hd},sim={s_val:.3f},rgb={r_val:.3f})"
        if s_val >= float(intra_dup_sim):
            return True, f"intra_siglip(sim={s_val:.3f})"
        if s_val >= 0.942 and r_val >= 0.80:
            return True, f"intra_siglip_rgb(sim={s_val:.3f},rgb={r_val:.3f})"
        if s_val >= 0.925 and r_val >= 0.94:
            return True, f"intra_spatial_rgb(sim={s_val:.3f},rgb={r_val:.3f})"
        return False, ""

    for orig_gid, pos_list in orig_groups.items():
        # Stage A: 组内近似重复视图淘汰
        kept_a: list[int] = []
        for p in pos_list:
            dup_of: int | None = None
            dup_why = ""
            for kp in kept_a:
                hit_dup, why = _is_intra_dup_pair(p, kp)
                if hit_dup:
                    dup_of = kp
                    dup_why = why
                    break
            if dup_of is not None:
                _mark_dropped([p], orig_gid, "intra_dup", {"detail": dup_why, "kept_ref_id": valid_items[dup_of][1].get("id")})
            else:
                kept_a.append(p)

        if len(kept_a) < eff_min_v:
            if kept_a:
                _mark_dropped(kept_a, orig_gid, "insufficient_distinct_views")
            continue

        # Stage B: 按组规模分级异风格拆离 + 严格 3 或 4 张/组切分
        style_clusters: list[tuple[tuple[str, bool], list[int]]] = []
        if len(kept_a) == 3:
            with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
                se3 = emb_mat[kept_a] @ emb_mat[kept_a].T
            min_s3 = float(np.min(se3[np.triu_indices(3, 1)]))
            if min_s3 < 0.45:
                _mark_dropped(kept_a, orig_gid, "unrelated_collage_3", {"min_sim": round(min_s3, 4)})
                continue
            med_in3 = float(np.median([in_margin_arr[p] for p in kept_a]))
            base_in3 = _effective_is_indoor(kept_a[0])
            eff_in3 = True if med_in3 >= 6.0 else (False if med_in3 <= -6.0 else base_in3)
            style_clusters.append(((_effective_carrier(kept_a[0]), eff_in3), list(kept_a)))
        elif len(kept_a) == 4:
            with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
                se4 = emb_mat[kept_a] @ emb_mat[kept_a].T
            trimmed_out: int | None = None
            for out_i in range(4):
                others = [k for k in range(4) if k != out_i]
                max_to_others = max(float(se4[out_i, o]) for o in others)
                other_min = min(float(se4[others[a], others[b]]) for a in range(3) for b in range(a + 1, 3))
                in_clash = abs(float(in_margin_arr[kept_a[out_i]]) - float(np.median([in_margin_arr[kept_a[o]] for o in others]))) >= 18.0
                if (max_to_others < 0.58 or (in_clash and max_to_others < 0.72)) and other_min >= 0.65:
                    trimmed_out = out_i
                    break
            if trimmed_out is not None:
                _mark_dropped([kept_a[trimmed_out]], orig_gid, "trim_4_outlier")
                kept_sub = [kept_a[k] for k in range(4) if k != trimmed_out]
            else:
                kept_sub = list(kept_a)
            med_in4 = float(np.median([in_margin_arr[p] for p in kept_sub]))
            base_in4 = _effective_is_indoor(kept_sub[0])
            eff_in4 = True if med_in4 >= 6.0 else (False if med_in4 <= -6.0 else base_in4)
            style_clusters.append(((_effective_carrier(kept_sub[0]), eff_in4), kept_sub))
        else:
            # len(kept_a) >= 5：先按载体分桶，再按凝聚层次聚类拆离异风格与跨室内外混拍
            car_buckets: dict[str, list[int]] = defaultdict(list)
            for p in kept_a:
                car_buckets[_effective_carrier(p)].append(p)
            for car_k, b_pos in car_buckets.items():
                clusters: list[list[int]] = [[p] for p in b_pos]
                while len(clusters) > 1:
                    best_pair: tuple[int, int] | None = None
                    best_avg_s = -1.0
                    for i in range(len(clusters)):
                        for j in range(i + 1, len(clusters)):
                            c_i, c_j = clusters[i], clusters[j]
                            in_i = float(np.median([in_margin_arr[x] for x in c_i])) >= 6.0
                            in_j = float(np.median([in_margin_arr[x] for x in c_j])) >= 6.0
                            if in_i != in_j:
                                continue
                            with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
                                sub_s = emb_mat[c_i] @ emb_mat[c_j].T
                            min_s = float(np.min(sub_s))
                            avg_s = float(np.mean(sub_s))
                            if min_s < 0.68 or avg_s < float(style_split_sim):
                                continue
                            gr_vals = [float(green_arr[x]) for x in c_i + c_j]
                            if (max(gr_vals) - min(gr_vals)) > 0.50 and avg_s < 0.82:
                                continue
                            if avg_s > best_avg_s:
                                best_avg_s = avg_s
                                best_pair = (i, j)
                    if best_pair is None:
                        break
                    ia, ib = best_pair
                    merged = sorted(clusters[ia] + clusters[ib], key=lambda x: b_pos.index(x))
                    clusters[ia] = merged
                    clusters.pop(ib)
                for cl in clusters:
                    med_in_c = float(np.median([in_margin_arr[x] for x in cl]))
                    base_in_c = _effective_is_indoor(cl[0])
                    eff_in_c = True if med_in_c >= 6.0 else (False if med_in_c <= -6.0 else base_in_c)
                    style_clusters.append(((car_k, eff_in_c), cl))

        # 优先把最大簇放在 sub_idx=0，便于保留原 group_id
        style_clusters.sort(key=lambda item: (-len(item[1]), item[1][0]))

        sub_idx_counter = 0
        for (car_b, in_b), cl_pos in style_clusters:
            if len(cl_pos) < eff_min_v:
                _mark_dropped(cl_pos, orig_gid, "style_outlier_lt3")
                continue
            if len(cl_pos) == 5 and eff_max_v == 4:
                kept4, rem1 = _select_diverse_k(cl_pos, 4)
                if rem1:
                    _mark_dropped(rem1, orig_gid, "trim_5_to_4")
                sub_lists = [kept4]
            elif len(cl_pos) > eff_max_v:
                sizes = _plan_subgroup_sizes(len(cl_pos), eff_min_v, eff_max_v)
                sub_lists = _partition_cohesive_subgroups(cl_pos, sizes)
            else:
                sub_lists = [list(cl_pos)]

            for sub_pos in sub_lists:
                if len(sub_pos) < eff_min_v:
                    _mark_dropped(sub_pos, orig_gid, "style_outlier_lt3")
                    continue
                mono, med_s, med_r = _is_monotonous(sub_pos)
                if mono:
                    _mark_dropped(sub_pos, orig_gid, "monotonous_group", {"med_sim": round(med_s, 4), "med_rgb": round(med_r, 4)})
                    continue
                candidate_groups.append({
                    "orig_gid": orig_gid,
                    "sub_idx": sub_idx_counter,
                    "carrier": car_b,
                    "is_indoor": in_b,
                    "pos_list": sub_pos,
                    "was_modified": (len(sub_pos) != len(pos_list)) or (sub_idx_counter > 0) or (len(style_clusters) > 1),
                })
                sub_idx_counter += 1

    # Stage C: 跨组重复空镜组淘汰（优先保留已使用组 & 4视角组 & 原序号靠前组）
    prefer_set = {g.strip() for g in (prefer_group_ids or set()) if g and g.strip()}

    def _gid_sort_key(cand: dict[str, Any]) -> tuple[int, int, int, str, int]:
        og = str(cand["orig_gid"])
        m_num = re.search(r"(\d+)$", og)
        g_num = int(m_num.group(1)) if m_num else 99999999
        return (
            0 if (og in prefer_set and cand["sub_idx"] == 0) else 1,
            -len(cand["pos_list"]),
            g_num,
            og,
            int(cand["sub_idx"]),
        )

    candidate_groups.sort(key=_gid_sort_key)

    kept_by_bucket: dict[tuple[str, bool], list[dict[str, Any]]] = defaultdict(list)
    surviving_groups: list[dict[str, Any]] = []

    for cand in candidate_groups:
        pos_list: list[int] = cand["pos_list"]
        bkey = (cand["carrier"], cand["is_indoor"])
        emb_b = emb_mat[pos_list]
        md5_b = [md5_arr[p] for p in pos_list]
        dh_b = [dhint_arr[p] for p in pos_list]

        dup_gid_hit: str | None = None
        dup_detail = ""
        # 先查同 bucket 已保留组
        cand_pools = kept_by_bucket[bkey]
        for ref in cand_pools:
            ref_md5 = ref["md5_set"]
            ref_dh = ref["dh_list"]
            ref_emb = ref["emb"]
            with np.errstate(divide="ignore", over="ignore", invalid="ignore"):
                sim_ab = emb_b @ ref_emb.T  # shape (len(B), len(A))
            max_b_to_a = sim_ab.max(axis=1)
            max_a_to_b = sim_ab.max(axis=0)

            match_views = 0
            for idx_v in range(len(pos_list)):
                if (md5_b[idx_v] and md5_b[idx_v] in ref_md5) or float(max_b_to_a[idx_v]) >= 0.960:
                    match_views += 1
                    continue
                if any(bin(int(dh_b[idx_v]) ^ int(rdh)).count("1") <= 6 for rdh in ref_dh):
                    match_views += 1
            mean_bi = 0.5 * (float(np.mean(max_b_to_a)) + float(np.mean(max_a_to_b)))
            if match_views >= 2 or mean_bi >= float(cross_group_sim):
                dup_gid_hit = ref["assigned_ref_label"]
                dup_detail = f"matches={match_views},bi_sim={mean_bi:.4f}"
                break

        if dup_gid_hit is not None:
            _mark_dropped(pos_list, cand["orig_gid"], "cross_group_dup", {"dup_of": dup_gid_hit, "detail": dup_detail})
            continue

        cand["md5_set"] = {m for m in md5_b if m}
        cand["dh_list"] = dh_b
        cand["emb"] = emb_b
        cand["assigned_ref_label"] = f"{cand['orig_gid']}#{cand['sub_idx']}"
        kept_by_bucket[bkey].append(cand)
        surviving_groups.append(cand)

    # 为防止原 orig_gid 第一组 (sub_idx=0) 被阶段 C 判重丢弃、但第二组 (sub_idx=1) 存活导致撞号，重新分配每 orig_gid 的主组标记
    used_primary_gids: set[str] = set()
    # 先稳定排序（原 group_id 在前，拆出子组在后）
    def _assign_sort_key(c: dict[str, Any]) -> tuple[int, int, str]:
        og = str(c["orig_gid"])
        m_num = re.search(r"(\d+)$", og)
        return (int(c["sub_idx"]), int(m_num.group(1)) if m_num else 99999999, og)

    surviving_groups.sort(key=_assign_sort_key)

    max_gid_num = 0
    for er in envs:
        m = re.search(r"^env-(\d+)$", str(er.get("group_id") or ""))
        if m:
            max_gid_num = max(max_gid_num, int(m.group(1)))
    max_in_num = 0
    max_out_num = 0
    for _, _, fp, _ in valid_items:
        m_in = re.match(r"^室景(\d+)", fp.stem)
        m_out = re.match(r"^外景(\d+)", fp.stem)
        if m_in:
            max_in_num = max(max_in_num, int(m_in.group(1)))
        if m_out:
            max_out_num = max(max_out_num, int(m_out.group(1)))

    before_size_dist = dict(sorted(Counter(len(v) for v in orig_groups.values()).items()))
    after_size_dist = dict(sorted(Counter(len(g["pos_list"]) for g in surviving_groups).items()))

    split_groups_preview: list[dict[str, Any]] = []
    # 统计拆出新组预览
    sub_count_by_orig = Counter(g["orig_gid"] for g in surviving_groups)
    for g in surviving_groups:
        if sub_count_by_orig[g["orig_gid"]] > 1 and len(split_groups_preview) < 30:
            split_groups_preview.append({
                "orig_gid": g["orig_gid"],
                "sub_idx": g["sub_idx"],
                "views": len(g["pos_list"]),
                "sample_files": [valid_items[p][3] for p in g["pos_list"]],
            })

    moved_quarantine = 0
    moved_split = 0
    new_groups_created = 0
    final_envs: list[dict[str, Any]] = []

    if not dry_run:
        q_dir = out_resolved / ".quarantine_dup_scenes"
        q_dir.mkdir(parents=True, exist_ok=True)
        # 1. 先把全部被淘汰的图移至 .quarantine_dup_scenes/<原相对路径>
        for d_item in dropped_views:
            p = int(d_item["pos"])
            fp = valid_items[p][2]
            if fp.is_file():
                rel = fp.relative_to(pack_dir) if fp.is_relative_to(pack_dir) else Path(fp.name)
                dst_q = q_dir / rel
                dst_q.parent.mkdir(parents=True, exist_ok=True)
                if dst_q.exists():
                    dst_q = q_dir / rel.parent / f"{rel.stem}_{p}{rel.suffix}"
                os.replace(fp, dst_q)
                moved_quarantine += 1

        # 2. 落盘所有保留组与新拆分子组
        is_hier = any((p_info["env_dir"] / d).is_dir() for d in ("人物空间", "桌面台面", "手持近景", "地面落地", "室内", "室外"))
        carrier_dir_map = {
            "human_space": "人物空间",
            "tabletop": "桌面台面",
            "handheld_bg": "手持近景",
            "floor_surface": "地面落地",
        }
        next_gid = max_gid_num
        next_in_fnum = max_in_num
        next_out_fnum = max_out_num
        used_disk_paths: set[str] = {
            valid_items[p][3]
            for g in surviving_groups
            if g["orig_gid"] not in used_primary_gids
            for p in g["pos_list"]
        }

        for g in surviving_groups:
            orig_gid = str(g["orig_gid"])
            is_primary = orig_gid not in used_primary_gids
            if is_primary:
                used_primary_gids.add(orig_gid)
                target_gid = orig_gid
            else:
                next_gid += 1
                new_groups_created += 1
                target_gid = f"env-{next_gid:04d}"

            pos_list: list[int] = g["pos_list"]
            tv = len(pos_list)
            grp_indoor = bool(g["is_indoor"])
            scope_zh = "室内" if grp_indoor else "室外"
            pref_zh = "室景" if grp_indoor else "外景"
            scope_en = "indoor" if grp_indoor else "outdoor"
            car_zh = carrier_dir_map.get(g["carrier"], "人物空间")

            # 为需要跨室内外迁移或新拆分子组提前一次性申请整组共享的无冲突图号
            need_move_any = is_hier and (
                (not is_primary)
                or any((bool(valid_items[p][1].get("is_indoor")) or str(valid_items[p][1].get("space_env") or "") == "indoor") != grp_indoor for p in pos_list)
            )
            fnum = 0
            if need_move_any:
                while True:
                    if grp_indoor:
                        next_in_fnum += 1
                        fnum = next_in_fnum
                    else:
                        next_out_fnum += 1
                        fnum = next_out_fnum
                    conflict = False
                    for vi_chk, p_chk in enumerate(pos_list, 1):
                        ext_chk = valid_items[p_chk][2].suffix.lower() or ".jpg"
                        c_rel = f"场景/{car_zh}/{scope_zh}/{pref_zh}{fnum}-{vi_chk}{ext_chk}"
                        if c_rel in used_disk_paths or (pack_dir / c_rel).exists():
                            conflict = True
                            break
                    if not conflict:
                        break

            # 计算整组统一的 lighting_tag、season_tag、has_seating
            grp_has_seating = any(
                bool(valid_items[p][1].get("has_seating"))
                or any(k in str(valid_items[p][1].get("title") or "") for k in ("椅", "石阶", "木凳"))
                for p in pos_list
            )
            mean_gr = float(np.mean([green_arr[p] for p in pos_list]))
            if grp_indoor:
                grp_ltag = "indoor_window"
                grp_season = "all_season"
            else:
                ltag_votes = Counter(
                    str(valid_items[p][1].get("lighting_tag") or lt_arr[p])
                    for p in pos_list
                    if str(valid_items[p][1].get("lighting_tag") or lt_arr[p]) not in ("", "indoor_window")
                )
                grp_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else lt_arr[pos_list[0]]
                if grp_ltag == "indoor_window" or not grp_ltag:
                    grp_ltag = "overcast_day"
                if mean_gr >= 0.25:
                    grp_season = "spring_summer"
                elif str(valid_items[pos_list[0]][1].get("season_tag") or "") in ("autumn_winter", "spring_summer", "all_season"):
                    grp_season = str(valid_items[pos_list[0]][1].get("season_tag"))
                else:
                    grp_season = "all_season"

            for vi, p in enumerate(pos_list, 1):
                rec_old = dict(valid_items[p][1])
                fp_cur = valid_items[p][2]
                cur_rel = fp_cur.relative_to(pack_dir).as_posix() if fp_cur.is_relative_to(pack_dir) else str(rec_old.get("file_path") or fp_cur.name)
                old_indoor = bool(rec_old.get("is_indoor")) or str(rec_old.get("space_env") or "") == "indoor"
                need_move = (not is_primary) or (is_hier and (old_indoor != grp_indoor))

                if need_move_any:
                    ext = fp_cur.suffix.lower() or ".jpg"
                    cand_rel = f"场景/{car_zh}/{scope_zh}/{pref_zh}{fnum}-{vi}{ext}"
                    dst_fp = pack_dir / cand_rel
                    dst_fp.parent.mkdir(parents=True, exist_ok=True)
                    os.replace(fp_cur, dst_fp)
                    used_disk_paths.add(cand_rel)
                    rec_old["file_path"] = cand_rel
                    moved_split += 1
                else:
                    rec_old["file_path"] = cur_rel

                if not is_primary:
                    new_id = f"{target_gid}-{vi:02d}"
                    rec_old["id"] = new_id
                    rec_old["asset_uid"] = f"env:{new_id}"
                rec_old["group_id"] = target_gid
                rec_old["scene_group_id"] = target_gid
                rec_old["view_index"] = vi
                rec_old["total_views"] = tv
                rec_old["env_variant"] = "multi_angle"
                rec_old["is_indoor"] = grp_indoor
                rec_old["space_env"] = scope_en
                rec_old["space_type"] = "indoor_home" if grp_indoor else "outdoor_street"
                rec_old["lighting_tag"] = grp_ltag
                rec_old["season_tag"] = grp_season
                rec_old["dhash"] = dhex_arr[p]
                rec_old["green_foliage_ratio"] = round(float(green_arr[p]), 4)
                tags = [str(t) for t in (rec_old.get("scene_tags") or []) if str(t) not in ("indoor", "outdoor")]
                rec_old["scene_tags"] = [scope_en] + (tags or ["daily_scene"])
                rec_old["has_seating"] = grp_has_seating

                # 若组发生变动/拆组/光影调整，则重建干净无“视角/实拍”字样的文案
                if g["was_modified"] or not is_primary or old_indoor != grp_indoor or str(valid_items[p][1].get("lighting_tag") or "") != grp_ltag:
                    new_t, new_desc = scene_distiller._build_clean_env_copy(
                        vi,
                        tv,
                        grp_ltag,
                        grp_indoor,
                        grp_has_seating,
                        is_flatlay=(str(rec_old.get("placement") or "").lower() in ("flatlay", "floor_stand")),
                    )
                    rec_old["title"] = new_t
                    rec_old["env_prompt_cn"] = new_desc

                final_envs.append(rec_old)

        # 清理 场景/ 下可能产生的空子目录（禁止留空目录）
        if p_info["env_dir"].is_dir():
            for d_sub in sorted(p_info["env_dir"].rglob("*"), key=lambda x: len(x.parts), reverse=True):
                if d_sub.is_dir():
                    try:
                        if not any(d_sub.iterdir()):
                            d_sub.rmdir()
                    except Exception:
                        pass

        tmp_e = env_idx_p.with_suffix(".json.tmp")
        tmp_e.write_text(json.dumps(final_envs, ensure_ascii=False, indent=2), encoding="utf-8")
        os.replace(tmp_e, env_idx_p)
        pack_ops.refresh_v4_manifest(out_resolved)

        clean_dropped = [{k: v for k, v in item.items() if k != "pos"} for item in dropped_views]
        (q_dir / "optimize_scenes_report.json").write_text(
            json.dumps(
                {
                    "scanned_groups": len(orig_groups),
                    "scanned_envs": n_total,
                    "kept_groups": len(surviving_groups),
                    "kept_envs": sum(len(g["pos_list"]) for g in surviving_groups),
                    "dropped_envs": len(clean_dropped),
                    "new_split_groups_created": new_groups_created,
                    "moved_to_quarantine": moved_quarantine,
                    "moved_split_files": moved_split,
                    "before_size_dist": before_size_dist,
                    "after_size_dist": after_size_dist,
                    "reasons_summary": dict(reason_counts),
                    "split_groups_sample": split_groups_preview,
                    "dropped_items": clean_dropped,
                },
                ensure_ascii=False,
                indent=2,
            ),
            encoding="utf-8",
        )
        validation = (
            {"status": "SKIPPED_SHARD_PRE_ANALYZE"}
            if skip_pack_validation
            else pack_ops.validate_dynamic_pack(out_resolved)
        )
    else:
        validation = {"status": "DRY_RUN"}

    return {
        "status": "PASS" if (dry_run or validation.get("status") in ("PASS", "SKIPPED_SHARD_PRE_ANALYZE")) else "FAIL",
        "device": device_name,
        "dry_run": dry_run,
        "thresholds": {
            "intra_dup_sim": intra_dup_sim,
            "style_split_sim": style_split_sim,
            "cross_group_sim": cross_group_sim,
            "min_group_views": eff_min_v,
            "max_group_views": eff_max_v,
        },
        "before_groups": len(orig_groups),
        "before_envs": n_total,
        "before_size_dist": before_size_dist,
        "kept_groups": len(surviving_groups),
        "kept_envs": sum(len(g["pos_list"]) for g in surviving_groups),
        "dropped_envs": len(dropped_views),
        "new_split_groups_created": new_groups_created,
        "moved_to_quarantine": moved_quarantine,
        "moved_split_files": moved_split,
        "after_size_dist": after_size_dist,
        "reasons_summary": dict(reason_counts),
        "split_groups_sample": split_groups_preview[:15],
        "dropped_sample": [{k: v for k, v in d.items() if k != "pos"} for d in dropped_views[:25]],
        "elapsed_sec": round(time.time() - t0, 2),
        "validation": validation,
    }
