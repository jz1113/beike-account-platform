#!/usr/bin/env python3
"""
摄影师构图重排与手机取景器导引渲染工具 (photographer-composition · v2.1.0)。

全纯本地 CPU 像素几何运算（额外算力费用 = 0）：
1. compute_dhash & analyze_scene_geometry：
   - 8x8 dHash 感知哈希去重（重复空镜自动 1.5x 局部变焦二创）；
   - 自动检测地面占比、下半区护栏边缘密度、左侧竖管杂边、斜向暗部电线割颈线。
2. purify_pose_wireframe & analyze_pose_geometry：
   - 自动擦除几何方盒底座与右侧辅助栏杆尺规线，8-邻域连通分量护体去残渣；
   - 统一输出 #121212 加粗高对比重排线稿提升骨架控制力。
3. auto_plan_shots：
   - 全排列最优匹配空镜与线稿，按 1x -> 1.2x -> 1.5x -> 2x 规划焦段并自动应用四大反穿帮几何求解。
4. render_viewfinder_guide：
   - 绘制 Apple iOS 原生相机取景器 HUD（半透明顶栏 RAW 标 + 三分构图线 + 苹果黄 #FFD60A 折角对焦框小太阳 + 底部 .5 / 1× / 1.5 / 2 / 3 变焦拨盘与双环快门钮）。
"""

from __future__ import annotations

import argparse
import itertools
import json
import shutil
import subprocess
from collections import deque
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

_PIL_RESAMPLE_NS = getattr(Image, "Resampling", Image)
PIL_LANCZOS = getattr(_PIL_RESAMPLE_NS, "LANCZOS", 1)
PIL_BILINEAR = getattr(_PIL_RESAMPLE_NS, "BILINEAR", 2)

CANVAS_W = 768
CANVAS_H = 1024
SCENE_OUT_W = 1152
SCENE_OUT_H = 1536

FONT_CANDIDATES = [
    "/System/Library/Fonts/PingFang.ttc",
    "/System/Library/Fonts/STHeiti Medium.ttc",
    "/System/Library/Fonts/Hiragino Sans GB.ttc",
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Medium.ttc",
    "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
    "/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
    "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
    "/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
    "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
]

_CACHED_ZH_FONT_PATH: str | None = None


def _resolve_zh_font_path() -> str | None:
    """跨平台（macOS / Linux）探测支持简体中文的字体文件路径并缓存。"""
    global _CACHED_ZH_FONT_PATH
    if _CACHED_ZH_FONT_PATH is not None:
        return None if _CACHED_ZH_FONT_PATH == "__MISSING__" else _CACHED_ZH_FONT_PATH
    for fp in FONT_CANDIDATES:
        if Path(fp).is_file():
            _CACHED_ZH_FONT_PATH = fp
            return fp
    fc_match = shutil.which("fc-match")
    if fc_match:
        try:
            proc = subprocess.run(
                [fc_match, "-f", "%{file}", ":lang=zh"],
                capture_output=True,
                text=True,
                timeout=3,
                check=False,
            )
            matched = (proc.stdout or "").strip().splitlines()[0].strip() if proc.stdout else ""
            if matched and Path(matched).is_file():
                _CACHED_ZH_FONT_PATH = matched
                return matched
        except Exception:
            pass
    _CACHED_ZH_FONT_PATH = "__MISSING__"
    return None


def load_font(size: int) -> ImageFont.FreeTypeFont | ImageFont.ImageFont:
    """加载支持简体中文的系统字体（兼容 macOS 与主流 Linux 发行版）。"""
    fp = _resolve_zh_font_path()
    if fp:
        try:
            return ImageFont.truetype(fp, size=size)
        except OSError:
            pass
    return ImageFont.load_default()


def compute_dhash(im: Image.Image, hash_size: int = 8) -> int:
    """计算 8x8 64-bit 差值感知哈希。"""
    small = im.convert("L").resize((hash_size + 1, hash_size), PIL_BILINEAR)
    arr = np.asarray(small, dtype=np.int16)
    diff = arr[:, 1:] > arr[:, :-1]
    bits = 0
    for b in diff.flatten():
        bits = (bits << 1) | int(bool(b))
    return bits


def hamming_distance(a: int, b: int) -> int:
    """计算两个 64-bit 哈希的汉明距离。"""
    return bin(a ^ b).count("1")


def detect_cable_merger_y(gray_arr: np.ndarray) -> tuple[float | None, float]:
    """检测 y∈[0.15H, 0.60H] 内横穿画面的暗色电线/横梁割颈线，返回 (中点归一化y, 跨度占比)。"""
    h, w = gray_arr.shape
    if h < 64 or w < 64:
        return None, 0.0
    g = gray_arr.astype(np.float32)
    gy = np.abs(g[2:, :] - g[:-2, :])
    dark_edge = gy * (np.minimum(g[2:, :], g[:-2, :]) < 85.0)
    xs = np.arange(w)
    best_score = 0.0
    best_mid_y = 0.0
    y_start, y_end = int(h * 0.15), int(h * 0.60)
    for y0 in range(y_start, y_end, 3):
        for dy in range(-50, 51, 5):
            ys = np.clip((y0 + (dy * xs) / w).astype(int), 0, h - 3)
            sc = float((dark_edge[ys, xs] > 25.0).mean())
            if sc > best_score:
                best_score = sc
                best_mid_y = (y0 + dy * 0.5) / h
    if best_score >= 0.52:
        return round(best_mid_y, 3), round(best_score, 3)
    return None, round(best_score, 3)


def analyze_scene_geometry(scene_path: Path) -> dict[str, Any]:
    """自动测绘空镜几何特征：dHash、地面占比、下半区护栏密度、左侧杂边及割颈电线。"""
    im = Image.open(scene_path).convert("RGB")
    arr = np.asarray(im, dtype=np.float32)
    gray = np.asarray(im.convert("L"), dtype=np.float32)
    h, w = gray.shape

    dhash = compute_dhash(im)
    mean_luma = float(gray.mean())

    # 下半区垂直与斜向渐变强度（识别前景水泥护栏等结构纹理）
    gx = np.abs(gray[:, 1:] - gray[:, :-1])
    gy = np.abs(gray[1:, :] - gray[:-1, :])
    lower_gx = float((gx[int(h * 0.52) :, :] > 18).mean())
    upper_gx = float((gx[: int(h * 0.45), :] > 18).mean())

    # 底部 42% 区域的路面/地面均匀度与深街景透视判断
    bot_slice = gray[int(h * 0.58) :, :]
    top_slice = gray[: int(h * 0.35), :]
    # 绿色植被占比（识别林荫街景）
    r, g_ch, b = arr[:, :, 0], arr[:, :, 1], arr[:, :, 2]
    green_ratio = float(((g_ch > r + 8) & (g_ch > b + 6) & (g_ch > 45)).mean())
    bot_dark_ratio = float((bot_slice < 115).mean())

    # 检测最左侧 <10% 宽度内是否存在明亮白色竖直水管干扰
    left_strip = gray[int(h * 0.15) : int(h * 0.85), : max(8, int(w * 0.11))]
    left_bright_cols = (left_strip.mean(axis=0) > 195).mean()
    trim_left = left_bright_cols > 0.25

    cable_y, cable_score = detect_cable_merger_y(gray)

    # 判断是否为近景护栏主导场景（下部竖向镂空结构强，绿植少）
    railing_score = round(lower_gx * 1.4 + (0.12 if trim_left else 0.0) - green_ratio * 0.6, 4)
    # 判断是否为宽阔林荫深街景（绿植丰富且底部深色柏油占比较高）
    deep_street_score = round(green_ratio * 2.2 + bot_dark_ratio * 0.45 - lower_gx * 0.5, 4)
    # 判断是否为微俯坡道台面（中下部较亮水泥台面 + 后方平行斜栏杆）
    bright_cement_mid = float((gray[int(h * 0.55) : int(h * 0.88), :] > 135).mean())
    ramp_score = round(bright_cement_mid * 0.85 + upper_gx * 0.5 - green_ratio * 0.7, 4)

    # 测绘真实墙根/地面起始线 floor_y ∈ [0.52, 0.92]，防全身线稿悬空贴在墙面上
    gy_mean = gy.mean(axis=1)
    best_seam_y = int(h * 0.74)
    best_seam_sc = -1.0
    for yy in range(int(h * 0.52), int(h * 0.92)):
        above_std = float(gray[max(0, yy - 24) : yy, :].std())
        below_tex = float(gy_mean[yy : min(h - 1, yy + 20)].mean())
        seam_jump = float(gy_mean[max(0, yy - 2) : min(h - 1, yy + 3)].mean())
        sc_val = seam_jump * 1.4 + (below_tex - float(gy_mean[max(0, yy - 20) : yy].mean())) * 1.2 + (0.0 if above_std > 28 else 2.5)
        if sc_val > best_seam_sc:
            best_seam_sc = sc_val
            best_seam_y = yy
    c_bot = np.cumsum(gy_mean[::-1]) / max(1.0, float(gy_mean.sum()))
    y_energy = 1.0 - (float(np.searchsorted(c_bot, 0.32)) / float(h))
    floor_y = round(max(0.52, min(0.92, max(best_seam_y / float(h), y_energy * 0.92))), 3)

    return {
        "path": str(scene_path),
        "size": [w, h],
        "dhash": dhash,
        "mean_luma": round(mean_luma, 1),
        "green_ratio": round(green_ratio, 3),
        "lower_gx": round(lower_gx, 3),
        "trim_left": bool(trim_left),
        "floor_y": floor_y,
        "cable_merger_y": cable_y,
        "cable_score": cable_score,
        "railing_score": railing_score,
        "deep_street_score": deep_street_score,
        "ramp_score": ramp_score,
    }


def _find_long_runs(mask_1d: np.ndarray, min_len: int) -> list[tuple[int, int]]:
    """返回 1D 布尔数组中长度 >= min_len 的连续 True 区间。"""
    if int(mask_1d.sum()) < min_len:
        return []
    padded = np.concatenate(([False], mask_1d, [False]))
    starts = np.where(padded[1:] & ~padded[:-1])[0]
    ends = np.where(~padded[1:] & padded[:-1])[0]
    return [(int(s), int(e)) for s, e in zip(starts, ends) if int(e - s) >= min_len]


def _erase_tilted_straight_segments(
    ink: np.ndarray, y_min: int, min_span: int = 70, max_slope: float = 0.20
) -> np.ndarray:
    """擦除下半区与水平线夹角 <= max_slope 的连续直线段（如方盒斜底边），避免伤及弧形腿脚。"""
    h, w = ink.shape
    erased = np.zeros_like(ink)
    ys, xs = np.where(ink[y_min:, :])
    if len(xs) == 0:
        return erased
    # 沿 x 采样并检测局部斜率一致的长线段：按窄带滑动窗口投影
    for y0 in range(y_min, h - 2, 2):
        for dy in range(-18, 19, 2):
            if abs(dy) < 2:
                continue
            # 扫描 x 区间内的命中连续度
            x_coords = np.arange(w)
            y_coords = np.round(y0 + dy * (x_coords / max(1, w * 0.45))).astype(int)
            valid = (y_coords >= y_min) & (y_coords < h)
            line_hits = np.zeros(w, dtype=bool)
            for off in (-1, 0, 1):
                yy = np.clip(y_coords + off, 0, h - 1)
                line_hits |= valid & ink[yy, x_coords]
            for s, e in _find_long_runs(line_hits, min_span):
                slope = abs((y_coords[e - 1] - y_coords[s]) / max(1, e - s))
                if slope <= max_slope:
                    for x in range(s, e):
                        yc = y_coords[x]
                        erased[max(0, yc - 2) : min(h, yc + 3), x] = True
    return erased


def _keep_human_components(ink: np.ndarray) -> np.ndarray:
    """用 8-邻域连通分量保留最大人体主骨架与头部区细节，剔除底部脱离主体的方盒残渣。"""
    h, w = ink.shape
    visited = np.zeros((h, w), dtype=bool)
    components: list[tuple[int, float, list[tuple[int, int]]]] = []
    neighbors = [(-1, -1), (-1, 0), (-1, 1), (0, -1), (0, 1), (1, -1), (1, 0), (1, 1)]

    ys_all, xs_all = np.where(ink)
    for sy, sx in zip(ys_all.tolist(), xs_all.tolist()):
        if visited[sy, sx]:
            continue
        q = deque([(sy, sx)])
        visited[sy, sx] = True
        pts: list[tuple[int, int]] = []
        y_sum = 0
        while q:
            cy, cx = q.popleft()
            pts.append((cy, cx))
            y_sum += cy
            for dy, dx in neighbors:
                ny, nx = cy + dy, cx + dx
                if 0 <= ny < h and 0 <= nx < w and not visited[ny, nx] and ink[ny, nx]:
                    visited[ny, nx] = True
                    q.append((ny, nx))
        components.append((len(pts), y_sum / max(1, len(pts)), pts))

    if not components:
        return ink
    components.sort(key=lambda item: item[0], reverse=True)
    main_area = components[0][0]
    keep = np.zeros_like(ink)
    for area, mean_y, pts in components:
        # 主骨架保留；上半区头部五官十字线保留；其余大连通块保留；仅清下半区面积 <650px 且孤立的碎块
        if area == main_area or mean_y < h * 0.45 or area >= 650:
            for py, px in pts:
                keep[py, px] = True
    return keep


def purify_pose_wireframe(im: Image.Image) -> tuple[Image.Image, list[str], dict[str, Any]]:
    """像素级净底：剥离水平栏杆辅助线、几何方盒立柱与孤立底边，保护人体主骨架完好。"""
    rgb = im.convert("RGB")
    arr = np.array(rgb)
    gray = np.array(rgb.convert("L"))
    h, w = gray.shape
    ink = gray < 215

    h_erase = np.zeros_like(ink)
    v_erase = np.zeros_like(ink)

    for y in range(int(h * 0.45), h):
        for s, e in _find_long_runs(ink[y], 68):
            h_erase[max(0, y - 2) : min(h, y + 3), s:e] = True

    for x in range(w):
        for s, e in _find_long_runs(ink[int(h * 0.48) :, x], 125):
            ys0 = int(h * 0.48) + s
            ys1 = int(h * 0.48) + e
            v_erase[ys0:ys1, max(0, x - 2) : min(w, x + 3)] = True

    had_h_ruler = int((ink & h_erase).sum()) > 120
    had_v_ruler = int((ink & v_erase).sum()) > 120

    cleaned_props: list[str] = []
    if had_v_ruler:
        tilted_erase = _erase_tilted_straight_segments(ink & ~(h_erase | v_erase), int(h * 0.54))
        total_erase = h_erase | v_erase | tilted_erase
        ink_after = _keep_human_components(ink & ~total_erase)
        cleaned_props.append("剥离几何方盒底座")
    elif had_h_ruler:
        ink_after = _keep_human_components(ink & ~h_erase)
        cleaned_props.append("剥离右侧辅助栏杆线")
    else:
        ink_after = ink

    # 同步检查原图右手下方可能出现的窄幅瓶状轮廓（仅作统计标记，由 Prompt 与连通规则兜底）
    removed_px = int((ink & ~ink_after).sum())
    if removed_px > 0:
        erase_mask = ~ink_after
        arr[erase_mask] = 255
    # 纯化近白背景噪点
    white_mask = (arr[:, :, 0] > 238) & (arr[:, :, 1] > 238) & (arr[:, :, 2] > 238)
    arr[white_mask] = 255

    return Image.fromarray(arr), cleaned_props, {
        "had_h_ruler": had_h_ruler,
        "had_v_ruler": had_v_ruler,
        "removed_px": removed_px,
    }


def analyze_pose_geometry(pose_path: Path) -> dict[str, Any]:
    """分析原始线稿四边贴边状态与净底后的姿态类型。"""
    orig_im = Image.open(pose_path).convert("RGB")
    orig_gray = np.array(orig_im.convert("L"))
    h, w = orig_gray.shape
    oys, oxs = np.where(orig_gray < 210)
    if len(oxs) == 0:
        raise ValueError(f"线稿未检测到有效线条: {pose_path}")

    bleed_left = int(oxs.min()) <= 16
    bleed_right = int(oxs.max()) >= w - 17
    bleed_top = int(oys.min()) <= 16
    bleed_bottom = int(oys.max()) >= h - 17

    purified_im, cleaned_props, ruler_info = purify_pose_wireframe(orig_im)
    p_gray = np.array(purified_im.convert("L"))
    pys, pxs = np.where(p_gray < 210)
    bbox_w = (int(pxs.max()) - int(pxs.min())) / max(1, w)
    bbox_h = (int(pys.max()) - int(pys.min())) / max(1, h)
    aspect_wh = bbox_w / max(0.01, bbox_h)

    if bleed_bottom and (ruler_info["had_h_ruler"] or bleed_right):
        pose_kind = "rail_lean_half"
    elif bleed_left and bleed_bottom:
        pose_kind = "reach_interactive"
    elif not bleed_bottom and not bleed_left and not bleed_right:
        if ruler_info["had_v_ruler"]:
            pose_kind = "seated_compact"
        elif aspect_wh >= 0.56:
            pose_kind = "seated_diagonal"
        else:
            pose_kind = "standing_full"
    elif bleed_bottom:
        pose_kind = "chest_half"
    else:
        pose_kind = "standing_full"

    return {
        "path": str(pose_path),
        "pose_kind": pose_kind,
        "bleed_left": bleed_left,
        "bleed_right": bleed_right,
        "bleed_top": bleed_top,
        "bleed_bottom": bleed_bottom,
        "aspect_wh": round(aspect_wh, 3),
        "cleaned_props": cleaned_props,
        "ruler_info": ruler_info,
    }


def normalize_34_crop_box(
    norm_box: list[float], img_w: int, img_h: int
) -> tuple[int, int, int, int]:
    """将归一化 [x0, y0, x1, y1] 裁切框对齐到严格 3:4 像素区域。"""
    x0_n, y0_n, x1_n, y1_n = [float(v) for v in norm_box]
    x0 = max(0, min(img_w - 1, int(round(x0_n * img_w))))
    y0 = max(0, min(img_h - 1, int(round(y0_n * img_h))))
    x1 = max(x0 + 16, min(img_w, int(round(x1_n * img_w))))
    y1 = max(y0 + 16, min(img_h, int(round(y1_n * img_h))))

    cw = x1 - x0
    ch = y1 - y0
    target_ratio = 3.0 / 4.0
    cur_ratio = cw / max(1, ch)

    if abs(cur_ratio - target_ratio) > 0.01:
        if cur_ratio > target_ratio:
            new_cw = int(round(ch * target_ratio))
            cx = (x0 + x1) // 2
            x0 = max(0, min(img_w - new_cw, cx - new_cw // 2))
            x1 = x0 + new_cw
        else:
            new_ch = int(round(cw / target_ratio))
            cy = (y0 + y1) // 2
            y0 = max(0, min(img_h - new_ch, cy - new_ch // 2))
            y1 = y0 + new_ch
    return x0, y0, x1, y1


def zoom_crop_scene(
    scene_path: Path,
    norm_box: list[float],
    out_size: tuple[int, int] = (SCENE_OUT_W, SCENE_OUT_H),
) -> Image.Image:
    """对空镜进行光学变焦裁切并平滑缩放至 3:4 高清底板。"""
    im = Image.open(scene_path).convert("RGB")
    box = normalize_34_crop_box(norm_box, im.width, im.height)
    return im.crop(box).resize(out_size, PIL_LANCZOS)


def _apply_erase_rects(
    im: Image.Image, rects_norm: list[list[float]] | None
) -> Image.Image:
    """在缩放前按归一化矩形擦除局部干扰杂物（填充纯白）。"""
    if not rects_norm:
        return im
    out = im.copy()
    draw = ImageDraw.Draw(out)
    for rect in rects_norm:
        x0, y0, x1, y1 = rect
        draw.rectangle(
            [
                int(round(x0 * out.width)),
                int(round(y0 * out.height)),
                int(round(x1 * out.width)),
                int(round(y1 * out.height)),
            ],
            fill=(255, 255, 255),
        )
    return out


def recompose_pose_canvas(
    pose_path: Path,
    placement: dict[str, Any],
    canvas_size: tuple[int, int] = (CANVAS_W, CANVAS_H),
    purify: bool = True,
) -> tuple[Image.Image, dict[str, Any]]:
    """净底并按构图策略重排线稿到标准 3:4 白底画布，返回新图像与包围盒信息。"""
    cw, ch = canvas_size
    im = Image.open(pose_path).convert("RGB")
    cleaned_props: list[str] = []
    if purify:
        im, cleaned_props, _ = purify_pose_wireframe(im)
    im = _apply_erase_rects(im, placement.get("erase_rects_norm"))

    gray = np.array(im.convert("L"))
    ys, xs = np.where(gray < 210)
    if len(xs) == 0 or len(ys) == 0:
        raise ValueError(f"线稿未检测到有效线条: {pose_path}")

    xmin, ymin, xmax, ymax = int(xs.min()), int(ys.min()), int(xs.max()), int(ys.max())
    mode = str(placement.get("mode", "free_box")).strip()
    canvas = Image.new("RGB", (cw, ch), (255, 255, 255))

    if mode == "free_box":
        patch = im.crop((xmin, ymin, xmax + 1, ymax + 1))
        target_h = int(round(ch * float(placement.get("target_h_ratio", 0.52))))
        scale = target_h / max(1, patch.height)
        new_w = max(1, int(round(patch.width * scale)))
        new_h = max(1, int(round(patch.height * scale)))
        resized = patch.resize((new_w, new_h), PIL_LANCZOS)

        px = int(round(cw * float(placement.get("x_center_ratio", 0.5)) - new_w / 2.0))
        py = int(round(ch * float(placement.get("y_bottom_ratio", 0.85)) - new_h))
        px = max(0, min(cw - new_w, px))
        py = max(0, min(ch - new_h, py))
        canvas.paste(resized, (px, py))
        bbox = (px, py, px + new_w, py + new_h)

    elif mode == "bleed_left_bottom":
        patch = im.crop((0, ymin, xmax + 1, im.height))
        scale = float(placement.get("scale", 0.81))
        new_w = max(1, int(round(patch.width * scale)))
        new_h = max(1, int(round(patch.height * scale)))
        resized = patch.resize((new_w, new_h), PIL_LANCZOS)

        px = 0
        py = max(0, ch - new_h)
        canvas.paste(resized, (px, py))
        bbox = (px, py, min(cw, px + new_w), ch)

    elif mode == "bleed_right_bottom":
        # 若净底后右侧栏杆线已剥离，人像靠右三分贴底边；右三分留 14% 透气空间更自然
        right_margin_px = int(round(cw * float(placement.get("right_margin_ratio", 0.0))))
        patch = im.crop((xmin, ymin, xmax + 1 if right_margin_px > 0 else im.width, im.height))
        scale = float(placement.get("scale", 0.86))
        new_w = max(1, int(round(patch.width * scale)))
        new_h = max(1, int(round(patch.height * scale)))
        resized = patch.resize((new_w, new_h), PIL_LANCZOS)

        px = max(0, cw - new_w - right_margin_px)
        py = max(0, ch - new_h)
        canvas.paste(resized, (px, py))
        bbox = (px, py, min(cw, px + new_w), ch)

    else:
        raise ValueError(f"不支持的 placement.mode: {mode}")

    # 加粗并压黑为 #121212 净底高对比线稿，提升生图骨架控制稳定性
    pose_gray_raw = canvas.convert("L")
    pose_thick_arr = np.array(pose_gray_raw.filter(ImageFilter.MinFilter(3)))
    pose_bin = np.where(pose_thick_arr < 228, 18, 255).astype(np.uint8)
    clean_canvas = Image.fromarray(np.stack([pose_bin, pose_bin, pose_bin], axis=-1))

    return clean_canvas, {
        "mode": mode,
        "bbox": bbox,
        "headroom_ratio": round(bbox[1] / ch, 3),
        "height_ratio": round((bbox[3] - bbox[1]) / ch, 3),
        "cleaned_props": cleaned_props,
    }


def auto_plan_shots(scene_paths: list[Path], pose_paths: list[Path]) -> dict[str, Any]:
    """免手写 JSON 的全自动看图配对引擎：场景测绘 + 线稿净底分析 + 最优二分匹配 + 反穿帮求解。"""
    scenes = [analyze_scene_geometry(p) for p in scene_paths]
    poses = [analyze_pose_geometry(p) for p in pose_paths]

    # 1. dHash 去重标记（若两张空镜汉明距离 <= 6，第二张标记 is_duplicate 启用 1.5x 二创）
    for i in range(len(scenes)):
        scenes[i]["is_duplicate"] = False
        for j in range(i):
            if hamming_distance(scenes[i]["dhash"], scenes[j]["dhash"]) <= 6:
                scenes[i]["is_duplicate"] = True
                scenes[i]["dup_of"] = j
                break

    def pair_score(sc: dict[str, Any], ps: dict[str, Any]) -> float:
        pk = ps["pose_kind"]
        if sc["is_duplicate"]:
            return 10.0 if pk == "reach_interactive" else (3.0 if pk in ("chest_half", "seated_diagonal") else -2.0)
        if pk == "rail_lean_half":
            return sc["railing_score"] * 12.0 + (2.5 if sc["cable_merger_y"] else 0.0) - sc["deep_street_score"] * 4.0
        if pk == "reach_interactive":
            return sc["ramp_score"] * 4.0 - sc["deep_street_score"] * 3.0
        if pk == "seated_diagonal":
            return sc["ramp_score"] * 8.0 - sc["railing_score"] * 3.0
        if pk in ("seated_compact", "standing_full"):
            return sc["deep_street_score"] * 9.0 + sc["green_ratio"] * 4.0
        return sc["ramp_score"] * 3.0

    n = min(len(scenes), len(poses))
    best_perm = tuple(range(n))
    best_total = -1e9
    if n <= 6:
        for perm in itertools.permutations(range(len(poses)), n):
            tot = sum(pair_score(scenes[si], poses[pi]) for si, pi in enumerate(perm))
            if tot > best_total:
                best_total = tot
                best_perm = perm

    zoom_order = {"1x": 1, "1.2x": 2, "1.5x": 3, "2x": 4, "3x": 5, "0.5x": 0}
    raw_shots: list[dict[str, Any]] = []

    for si, pi in enumerate(best_perm):
        sc = scenes[si]
        ps = poses[pi]
        pk = ps["pose_kind"]
        guards: list[str] = []

        if sc["is_duplicate"]:
            zoom = "1.5x"
            focal = "35mm f/2.2"
            title = "暖墙斜栏杆破框互动"
            pitch = "平视近景 · 重复空镜1.5x二创"
            comp = "右三分站位 + 左臂破框前景"
            crop = [0.33, 0.18, 1.00, 0.85]
            placement = {"mode": "bleed_left_bottom", "scale": 0.81}
            lead_arrow = [0.34, 0.45, 0.04, 0.50]
            guards.append("重复空镜1.5x差异化裁切")
            if pk == "reach_interactive":
                guards.append("右手前景破框 · 左手空手无杂物")
        elif pk == "rail_lean_half":
            zoom = "2x"
            focal = "50mm f/2.0"
            title = "水泥护栏黄金人像半身"
            pitch = "平视微仰 · 护栏前景遮挡"
            comp = "右三分倚靠 + 左上迎光留白"
            if sc["cable_merger_y"] is not None:
                # 裁除左侧白竖管与底部黑柏油洞，并下移黑电线至背部安全区
                crop = [0.10 if sc["trim_left"] else 0.04, 0.00, 0.98, 0.88]
                placement = {"mode": "bleed_right_bottom", "scale": 0.87, "right_margin_ratio": 0.08}
                guards.append(f"避开y={sc['cable_merger_y']}电线割颈线")
                guards.append("上收下沿防镂空护栏黑洞悬空")
            else:
                crop = [0.08, 0.05, 0.97, 0.94]
                placement = {"mode": "bleed_right_bottom", "scale": 0.85, "right_margin_ratio": 0.08}
            if ps["cleaned_props"]:
                guards.extend(ps["cleaned_props"])
            lead_arrow = [0.60, 0.25, 0.36, 0.14]
        elif pk == "seated_diagonal":
            zoom = "1.2x"
            focal = "30mm f/2.8"
            title = "阳光坡道对角线坐姿"
            pitch = "微俯斜拍 · 裁杂边留安全台面"
            comp = "右三分落座 + 左下延伸显腿长"
            crop = [0.06, 0.12, 0.90, 0.96]
            placement = {"mode": "free_box", "target_h_ratio": 0.54, "x_center_ratio": 0.58, "y_bottom_ratio": 0.85}
            lead_arrow = [0.56, 0.60, 0.31, 0.84]
            guards.append("鞋底距底留15%水泥台面防踩空")
        else:
            zoom = "1x"
            focal = "26mm f/2.8"
            title = "林荫石阶全身环境"
            pitch = "平视微俯 · 锚定既有路沿"
            comp = "左三分坐姿 + 右侧弯道留白"
            crop = [0.0, 0.0, 1.0, 1.0]
            fy = float(sc.get("floor_y") or 0.74)
            y_bot = round(max(0.88, min(0.95, fy + 0.05)), 3)
            placement = {"mode": "free_box", "target_h_ratio": 0.64, "x_center_ratio": 0.34, "y_bottom_ratio": y_bot}
            lead_arrow = [0.35, 0.66, 0.65, y_bot]
            if ps["cleaned_props"]:
                guards.extend(ps["cleaned_props"])
            guards.append(f"物理接地y_bot={y_bot:.2f}>=floor_y({fy:.2f})禁悬空")

        raw_shots.append(
            {
                "zoom": zoom,
                "focal_eq": focal,
                "title": title,
                "camera_pitch": pitch,
                "composition_rule": comp,
                "scene_path": sc["path"],
                "scene_crop_norm": crop,
                "pose_path": ps["path"],
                "placement": placement,
                "lead_arrow": lead_arrow,
                "anti_defect_guards": guards,
                "purify": True,
            }
        )

    raw_shots.sort(key=lambda s: zoom_order.get(s["zoom"], 99))
    for idx, sh in enumerate(raw_shots, start=1):
        sh["shot_index"] = idx
    return {"shots": raw_shots, "auto_generated": True}


def _draw_arrow(
    draw: ImageDraw.ImageDraw,
    p0: tuple[int, int],
    p1: tuple[int, int],
    color: tuple[int, int, int, int],
    width: int = 4,
) -> None:
    """绘制带三角箭头的引导线。"""
    draw.line([p0, p1], fill=color, width=width)
    dx = p1[0] - p0[0]
    dy = p1[1] - p0[1]
    length = max(1.0, (dx * dx + dy * dy) ** 0.5)
    ux, uy = dx / length, dy / length
    px, py = -uy, ux
    head_len = 16
    head_w = 8
    tip = p1
    left = (int(p1[0] - ux * head_len + px * head_w), int(p1[1] - uy * head_len + py * head_w))
    right = (int(p1[0] - ux * head_len - px * head_w), int(p1[1] - uy * head_len - py * head_w))
    draw.polygon([tip, left, right], fill=color)


def render_viewfinder_guide(
    zoomed_scene: Image.Image,
    composed_pose: Image.Image,
    shot_meta: dict[str, Any],
    pose_info: dict[str, Any],
) -> Image.Image:
    """合成仿 Apple iOS 原生相机取景器 HUD 构图导引图。"""
    bg = zoomed_scene.resize((CANVAS_W, CANVAS_H), PIL_LANCZOS).convert("RGBA")
    ov = Image.new("RGBA", (CANVAS_W, CANVAS_H), (0, 0, 0, 0))
    dr = ImageDraw.Draw(ov)
    top_bar_h = 58
    bot_bar_h = 128

    # 1. 细腻半透明白色九宫格三分构图线
    for k in (1, 2):
        gx = int(round(CANVAS_W * k / 3.0))
        gy = int(round(CANVAS_H * k / 3.0))
        dr.line([(gx, top_bar_h), (gx, CANVAS_H - bot_bar_h)], fill=(255, 255, 255, 76), width=1)
        dr.line([(0, gy), (CANVAS_W, gy)], fill=(255, 255, 255, 76), width=1)

    # 2. 半透明柔和暗影垫底 + 柔白人物引导轮廓（淘汰刺眼青色方框与黄黑涂鸦）
    cg = np.array(composed_pose.convert("L"))
    ink_mask = (cg < 225).astype(np.uint8) * 255
    shadow_a = np.array(Image.fromarray(ink_mask).filter(ImageFilter.MaxFilter(3)), dtype=np.float32) * 0.24
    shadow_l = Image.new("RGBA", (CANVAS_W, CANVAS_H), (0, 0, 0, 0))
    shadow_l.putalpha(Image.fromarray(np.clip(shadow_a, 0, 255).astype(np.uint8)))
    bg = Image.alpha_composite(bg, shadow_l)

    guide_a = np.clip((228.0 - cg) * 1.4, 0, 155).astype(np.uint8)
    guide_layer = Image.new("RGBA", (CANVAS_W, CANVAS_H), (255, 255, 255, 0))
    guide_layer.putalpha(Image.fromarray(guide_a))
    bg = Image.alpha_composite(bg, guide_layer)

    # 3. iOS 经典苹果黄 #FFD60A 自动对焦框与小太阳曝光调光轴
    bx0, by0, bx1, by1 = pose_info["bbox"]
    fx = int(round((bx0 + bx1) / 2.0))
    fy = int(round(by0 + max(36, (by1 - by0) * 0.20)))
    fx = max(64, min(CANVAS_W - 84, fx))
    fy = max(top_bar_h + 52, min(CANVAS_H - bot_bar_h - 52, fy))
    fsz = 44
    ios_gold = (255, 214, 10, 240)
    dr.rectangle([fx - fsz, fy - fsz, fx + fsz, fy + fsz], outline=ios_gold, width=2)
    tick = 8
    dr.line([(fx, fy - fsz), (fx, fy - fsz + tick)], fill=ios_gold, width=2)
    dr.line([(fx, fy + fsz), (fx, fy + fsz - tick)], fill=ios_gold, width=2)
    dr.line([(fx - fsz, fy), (fx - fsz + tick, fy)], fill=ios_gold, width=2)
    dr.line([(fx + fsz, fy), (fx + fsz - tick, fy)], fill=ios_gold, width=2)
    sun_x, sun_y = fx + fsz + 14, fy
    dr.line([(sun_x, fy - fsz + 6), (sun_x, fy + fsz - 6)], fill=(255, 214, 10, 180), width=1)
    dr.ellipse([sun_x - 5, sun_y - 5, sun_x + 5, sun_y + 5], fill=ios_gold)

    # 4. 顶部半透明暗色系统栏：闪电图标 + RAW 金标 + 等效焦段光圈
    dr.rectangle([0, 0, CANVAS_W, top_bar_h], fill=(10, 10, 12, 168))
    f_zoom = load_font(16)
    f_xs = load_font(13)
    dr.ellipse([20, 15, 48, 43], outline=(255, 255, 255, 200), width=2)
    dr.polygon([(36, 20), (29, 30), (34, 30), (31, 38), (39, 28), (34, 28)], fill=(255, 255, 255, 225))
    dr.rounded_rectangle([62, 16, 112, 42], radius=6, fill=(255, 214, 10, 245))
    dr.text((71, 20), "RAW", font=f_xs, fill=(14, 14, 16, 255))
    focal_eq = str(shot_meta.get("focal_eq") or "26mm f/4.0")
    shot_idx = shot_meta.get("shot_index", 1)
    dr.text((CANVAS_W - 210, 19), f"#{shot_idx} · {focal_eq}", font=f_zoom, fill=(245, 245, 247, 235))

    # 5. 底部 iOS 取景控制坞：半透明黑底 + 胶囊变焦圈 (.5 1× 1.5 2 3) + 白色双环快门钮
    dr.rectangle([0, CANVAS_H - bot_bar_h, CANVAS_W, CANVAS_H], fill=(10, 10, 12, 184))
    z_raw = str(shot_meta.get("zoom", "1x")).lower().strip()
    if z_raw in ("0.5x", "0.7x"):
        active_slot = ".5"
    elif z_raw in ("1.2x", "1.5x"):
        active_slot = "1.5"
    elif z_raw in ("2x", "2.5x"):
        active_slot = "2"
    elif z_raw == "3x":
        active_slot = "3"
    else:
        active_slot = "1×"
    ios_zooms = [".5", "1×", "1.5", "2", "3"]
    dial_w, dial_h = 266, 40
    dial_x0 = (CANVAS_W - dial_w) // 2
    dial_y0 = CANVAS_H - bot_bar_h + 10
    dr.rounded_rectangle([dial_x0, dial_y0, dial_x0 + dial_w, dial_y0 + dial_h], radius=20, fill=(28, 28, 32, 200))
    btn_d = 32
    step_x = dial_w // len(ios_zooms)
    for zi, z_lbl in enumerate(ios_zooms):
        cx_z = dial_x0 + step_x * zi + step_x // 2
        cy_z = dial_y0 + dial_h // 2
        is_act = z_lbl == active_slot
        if is_act:
            dr.ellipse([cx_z - btn_d // 2, cy_z - btn_d // 2, cx_z + btn_d // 2, cy_z + btn_d // 2], fill=(58, 58, 62, 245))
            fg = (255, 214, 10, 255)
        else:
            fg = (235, 235, 240, 210)
        bb = dr.textbbox((0, 0), z_lbl, font=f_xs)
        tw, th = bb[2] - bb[0], bb[3] - bb[1]
        dr.text((cx_z - tw / 2, cy_z - th / 2 - 2), z_lbl, font=f_xs, fill=fg)

    # 居中双环白色快门按钮
    sh_x, sh_y = CANVAS_W // 2, CANVAS_H - 36
    dr.ellipse([sh_x - 28, sh_y - 28, sh_x + 28, sh_y + 28], outline=(255, 255, 255, 235), width=3)
    dr.ellipse([sh_x - 22, sh_y - 22, sh_x + 22, sh_y + 22], fill=(255, 255, 255, 240))

    return Image.alpha_composite(bg, ov).convert("RGB")


def make_grid_2x2(images: list[Image.Image], gap: int = 16, bg_color=(245, 246, 248)) -> Image.Image:
    """将 4 张等尺寸图像拼合为 2x2 总览图。"""
    w, h = images[0].size
    grid = Image.new("RGB", (w * 2 + gap * 3, h * 2 + gap * 3), bg_color)
    coords = [
        (gap, gap),
        (w + gap * 2, gap),
        (gap, h + gap * 2),
        (w + gap * 2, h + gap * 2),
    ]
    for im, (x, y) in zip(images[:4], coords):
        grid.paste(im.resize((w, h), PIL_LANCZOS), (x, y))
    return grid


def make_wireframe_compare(pairs: list[tuple[Image.Image, Image.Image, str]]) -> Image.Image:
    """生成原线稿 vs 净底重排后构图线稿的对比总览图。"""
    cell_w, cell_h = 384, 512
    pad = 16
    top_h = 44
    row_w = cell_w * 2 + pad * 3
    total_w = row_w * 2 + pad
    total_h = (cell_h + top_h + pad) * 2 + pad
    board = Image.new("RGB", (total_w, total_h), (240, 242, 246))
    draw = ImageDraw.Draw(board)
    font = load_font(19)

    for idx, (orig, comp, label) in enumerate(pairs[:4]):
        col = idx % 2
        row = idx // 2
        ox = pad + col * (row_w + pad)
        oy = pad + row * (cell_h + top_h + pad)
        draw.text((ox + 6, oy + 8), label, font=font, fill=(30, 35, 45))

        orig_r = orig.resize((cell_w, cell_h), PIL_LANCZOS)
        comp_r = comp.resize((cell_w, cell_h), PIL_LANCZOS)
        board.paste(orig_r, (ox, oy + top_h))
        board.paste(comp_r, (ox + cell_w + pad, oy + top_h))
        draw.rectangle([ox, oy + top_h, ox + cell_w - 1, oy + top_h + cell_h - 1], outline=(200, 205, 215), width=2)
        draw.rectangle([ox + cell_w + pad, oy + top_h, ox + cell_w * 2 + pad - 1, oy + top_h + cell_h - 1], outline=(37, 99, 235), width=3)

    return board


def main() -> None:
    parser = argparse.ArgumentParser(description="摄影师构图重排与取景导引渲染 (v2.0)")
    parser.add_argument("--spec", help="显式 plan.json 路径")
    parser.add_argument("--scenes", nargs="+", help="全自动模式：输入 4 张场景空镜路径")
    parser.add_argument("--poses", nargs="+", help="全自动模式：输入 4 张动作线稿路径")
    parser.add_argument("--out-dir", required=True, help="输出目录路径")
    args = parser.parse_args()

    out_dir = Path(args.out_dir).expanduser().resolve()
    out_dir.mkdir(parents=True, exist_ok=True)

    if args.scenes and args.poses:
        spec = auto_plan_shots(
            [Path(p).expanduser().resolve() for p in args.scenes],
            [Path(p).expanduser().resolve() for p in args.poses],
        )
        (out_dir / "auto_plan.json").write_text(
            json.dumps(spec, ensure_ascii=False, indent=2), encoding="utf-8"
        )
    elif args.spec:
        spec_path = Path(args.spec).expanduser().resolve()
        spec = json.loads(spec_path.read_text(encoding="utf-8"))
    else:
        raise ValueError("必须传入 --spec 或同时传入 --scenes 与 --poses")

    shots = spec.get("shots", [])
    if not shots:
        raise ValueError("shots 为空")

    viewfinders: list[Image.Image] = []
    compare_pairs: list[tuple[Image.Image, Image.Image, str]] = []
    manifest: list[dict[str, Any]] = []

    for shot in shots:
        idx = int(shot["shot_index"])
        scene_path = Path(shot["scene_path"]).expanduser().resolve()
        pose_path = Path(shot["pose_path"]).expanduser().resolve()

        zoomed_scene = zoom_crop_scene(scene_path, shot.get("scene_crop_norm", [0, 0, 1, 1]))
        composed_pose, pose_info = recompose_pose_canvas(
            pose_path,
            shot.get("placement", {}),
            purify=bool(shot.get("purify", True)),
        )
        vf_img = render_viewfinder_guide(zoomed_scene, composed_pose, shot, pose_info)

        z_scene_out = out_dir / f"shot_{idx:02d}_scene_zoomed.png"
        c_pose_out = out_dir / f"shot_{idx:02d}_pose_recomposed.png"
        vf_out = out_dir / f"shot_{idx:02d}_viewfinder.png"

        zoomed_scene.save(z_scene_out, format="PNG")
        composed_pose.save(c_pose_out, format="PNG")
        vf_img.save(vf_out, format="PNG")

        viewfinders.append(vf_img)
        orig_pose_im = Image.open(pose_path).convert("RGB")
        compare_pairs.append(
            (
                orig_pose_im,
                composed_pose,
                f"Shot {idx} ({shot.get('zoom', '')}): 原满屏线稿 -> 净底重排线稿",
            )
        )
        manifest.append(
            {
                "shot_index": idx,
                "title": shot.get("title"),
                "zoom": shot.get("zoom"),
                "focal_eq": shot.get("focal_eq"),
                "composition_rule": shot.get("composition_rule"),
                "anti_defect_guards": shot.get("anti_defect_guards") or [],
                "scene_zoomed": str(z_scene_out),
                "pose_recomposed": str(c_pose_out),
                "viewfinder": str(vf_out),
                "pose_info": pose_info,
            }
        )

    if len(viewfinders) >= 4:
        make_grid_2x2(viewfinders[:4]).save(out_dir / "overview_viewfinder_2x2.png", format="PNG")
        make_wireframe_compare(compare_pairs[:4]).save(
            out_dir / "overview_wireframes_before_after.png", format="PNG"
        )

    (out_dir / "layout_manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    print(f"OK: rendered {len(manifest)} shots into {out_dir}")


if __name__ == "__main__":
    main()
