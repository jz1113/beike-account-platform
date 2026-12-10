#!/usr/bin/env python3
"""
摄影师构图重排与手机取景器导引渲染工具 (photographer-composition · v2.2.1)。

全纯本地 CPU 像素几何运算（额外算力费用 = 0）：
1. load_rgb_white_bg & compute_dhash & analyze_scene_geometry：
   - RGBA/LA/透明 P 模式白底合成防全黑报废；
   - 8x8 dHash 感知哈希去重（重复空镜轮转 4 组互异四象限 1.5x 局部变焦二创）；
   - 自动检测地面占比、下半区护栏边缘密度、左侧竖管杂边、斜向暗部电线割颈线。
2. purify_pose_wireframe & analyze_pose_geometry：
   - 分辨率比例自适应擦除，仅坐姿或检出水平框顶线时擦除垂直底座立柱，零误伤站姿双腿与器物盒体；
   - 统一输出 #121212 抗锯齿高对比净底重排线稿提升骨架控制力，并支持贴边幂等不二次缩小。
3. auto_plan_shots：
   - 全排列最优匹配空镜与线稿，覆写全焦段（0.7x / 1x / 1.2x / 1.5x / 2x / 3x），深街景坐姿严格缩至 47%。
4. render_viewfinder_guide：
   - 基于细腻原线稿渲染清透磨砂白 AR 轮廓；绘制 768×1336 二段式无顶黑栏取景框 + 三分线 + 苹果黄 #FFD60A 折角对焦框小太阳 + 底部变焦拨盘。
"""

from __future__ import annotations

import argparse
import itertools
import json
import math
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


def load_rgb_white_bg(img_path: Path) -> Image.Image:
    """安全加载图像为 RGB；若含透明通道（RGBA/LA/透明 P），先与纯白底合成防止黑线条变全黑。"""
    with Image.open(img_path) as raw:
        has_alpha = (
            "A" in raw.getbands()
            or raw.mode in ("RGBA", "LA")
            or (raw.mode == "P" and "transparency" in raw.info)
        )
        if has_alpha:
            rgba = raw.convert("RGBA")
            white = Image.new("RGBA", rgba.size, (255, 255, 255, 255))
            return Image.alpha_composite(white, rgba).convert("RGB")
        return raw.convert("RGB")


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
    im = load_rgb_white_bg(scene_path)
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


def purify_pose_wireframe(
    im: Image.Image,
    *,
    pose_kind: str = "",
    is_object: bool = False,
) -> tuple[Image.Image, list[str], dict[str, Any]]:
    """像素级净底：分辨率自适应剥离水平栏杆辅助线与坐姿几何方盒，保护站姿小腿与器物盒体零损伤。"""
    rgb = im.convert("RGB")
    arr = np.array(rgb)
    gray = np.array(rgb.convert("L"))
    h, w = gray.shape
    ink = gray < 215

    if is_object:
        white_mask = (arr[:, :, 0] > 238) & (arr[:, :, 1] > 238) & (arr[:, :, 2] > 238)
        arr[white_mask] = 255
        return Image.fromarray(arr), [], {
            "had_h_ruler": False,
            "had_v_ruler": False,
            "removed_px": 0,
        }

    h_erase = np.zeros_like(ink)
    v_erase = np.zeros_like(ink)
    min_h_len = max(48, int(round(w * 0.20)))
    min_v_len = max(50, int(round(h * 0.14)))

    # 水平辅助栏杆（右侧半区 y>=0.45h）或底座顶边（下半区 y>=0.56h 或超长 >=0.26w）才视作尺度/框线，避免误伤人物腰臀衣摆横线
    for y in range(int(h * 0.45), h):
        for s, e in _find_long_runs(ink[y], min_h_len):
            span = e - s
            if y >= int(h * 0.56) or e >= int(w * 0.72) or span >= int(round(w * 0.26)):
                h_erase[max(0, y - 2) : min(h, y + 3), s:e] = True
    had_h_ruler = int((ink & h_erase).sum()) > max(60, int(w * 0.12))

    # 仅在坐姿或同时检测到水平盒顶横线(had_h_ruler)时才擦除垂直立柱，保护站姿笔直双腿/裤管
    allow_v_erase = ("seated" in str(pose_kind or "").lower()) or had_h_ruler
    if allow_v_erase:
        for x in range(w):
            for s, e in _find_long_runs(ink[int(h * 0.48) :, x], min_v_len):
                ys0 = int(h * 0.48) + s
                ys1 = int(h * 0.48) + e
                v_erase[ys0:ys1, max(0, x - 2) : min(w, x + 3)] = True
    had_v_ruler = int((ink & v_erase).sum()) > max(80, int(h * 0.10))

    cleaned_props: list[str] = []
    if had_v_ruler:
        tilted_erase = _erase_tilted_straight_segments(
            ink & ~(h_erase | v_erase),
            int(h * 0.54),
            min_span=max(40, int(round(w * 0.09))),
        )
        total_erase = h_erase | v_erase | tilted_erase
        ink_after = _keep_human_components(ink & ~total_erase)
        cleaned_props.append("剥离几何方盒底座")
    elif had_h_ruler:
        ink_after = _keep_human_components(ink & ~h_erase)
        cleaned_props.append("剥离右侧辅助栏杆线")
    else:
        ink_after = ink

    removed_px = int((ink & ~ink_after).sum())
    if removed_px > 0:
        arr[~ink_after] = 255
    white_mask = (arr[:, :, 0] > 238) & (arr[:, :, 1] > 238) & (arr[:, :, 2] > 238)
    arr[white_mask] = 255

    return Image.fromarray(arr), cleaned_props, {
        "had_h_ruler": had_h_ruler,
        "had_v_ruler": had_v_ruler,
        "removed_px": removed_px,
    }


def analyze_pose_geometry(pose_path: Path, is_object: bool = False) -> dict[str, Any]:
    """分析原始线稿四边贴边状态与净底后的姿态类型。"""
    orig_im = load_rgb_white_bg(pose_path)
    orig_gray = np.array(orig_im.convert("L"))
    h, w = orig_gray.shape
    oys, oxs = np.where(orig_gray < 210)
    if len(oxs) == 0:
        raise ValueError(f"线稿未检测到有效线条: {pose_path}")

    bleed_left = int(oxs.min()) <= max(4, int(w * 0.02))
    bleed_right = int(oxs.max()) >= w - max(5, int(w * 0.02))
    bleed_top = int(oys.min()) <= max(4, int(h * 0.02))
    bleed_bottom = int(oys.max()) >= h - max(5, int(h * 0.02))

    purified_im, cleaned_props, ruler_info = purify_pose_wireframe(orig_im, is_object=is_object)
    p_gray = np.array(purified_im.convert("L"))
    pys, pxs = np.where(p_gray < 210)
    bbox_w = (int(pxs.max()) - int(pxs.min())) / max(1, w)
    bbox_h = (int(pys.max()) - int(pys.min())) / max(1, h)
    aspect_wh = bbox_w / max(0.01, bbox_h)

    if is_object:
        if bbox_h <= 0.38 and bbox_w <= 0.45:
            pose_kind = "object_macro"
        elif aspect_wh >= 1.15:
            pose_kind = "object_side45"
        else:
            pose_kind = "object_hero"
    elif bleed_bottom and (ruler_info["had_h_ruler"] or bleed_right):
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
    elif bleed_bottom and bbox_h <= 0.55:
        pose_kind = "chest_half"
    elif bleed_bottom:
        pose_kind = "chest_half"
    elif bbox_h <= 0.34:
        pose_kind = "macro_detail"
    elif bbox_h <= 0.48 and float(pys.min()) / max(1, h) >= 0.38:
        pose_kind = "low_angle_shoe"
    else:
        pose_kind = "standing_full"

    return {
        "path": str(pose_path),
        "pose_kind": pose_kind,
        "is_object": is_object,
        "bleed_left": bleed_left,
        "bleed_right": bleed_right,
        "bleed_top": bleed_top,
        "bleed_bottom": bleed_bottom,
        "bbox_h_ratio": round(bbox_h, 3),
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
    im = load_rgb_white_bg(scene_path)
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


def enhance_pose_wireframe_gray(
    pose_gray_raw: Image.Image, *, scale_hint: float = 1.0
) -> Image.Image:
    """通过零膨胀自适应抗锯齿 S 曲线将重排灰度线稿加深为 #121212 高清净底线稿（防关节粘连糊团与浅灰阴影黑斑）。"""
    arr = np.asarray(pose_gray_raw, dtype=np.float32)
    sc = max(0.25, min(2.0, float(scale_hint or 1.0)))
    black_floor = min(135.0, 96.0 + max(0.0, 0.78 - sc) * 115.0)
    white_cut = 210.0
    t = np.clip((arr - black_floor) / (white_cut - black_floor), 0.0, 1.0)
    s = t * t * (3.0 - 2.0 * t)
    enhanced = np.round(18.0 + (255.0 - 18.0) * s).astype(np.uint8)
    return Image.fromarray(np.stack([enhanced, enhanced, enhanced], axis=-1))


def recompose_pose_canvas(
    pose_path: Path,
    placement: dict[str, Any],
    canvas_size: tuple[int, int] = (CANVAS_W, CANVAS_H),
    purify: bool = True,
) -> tuple[Image.Image, dict[str, Any]]:
    """净底并按构图策略重排线稿到标准 3:4 白底画布（宽高双约束+贴边幂等），返回新图像与包围盒信息。"""
    cw, ch = canvas_size
    im = load_rgb_white_bg(pose_path)
    cleaned_props: list[str] = []
    pose_kind_hint = str(placement.get("pose_kind") or "")
    is_object_hint = bool(placement.get("is_object", False))
    if purify and not is_object_hint:
        im, cleaned_props, _ = purify_pose_wireframe(im, pose_kind=pose_kind_hint, is_object=is_object_hint)
    im = _apply_erase_rects(im, placement.get("erase_rects_norm"))

    gray = np.array(im.convert("L"))
    ys, xs = np.where(gray < 210)
    if len(xs) == 0 or len(ys) == 0:
        raise ValueError(f"线稿未检测到有效线条: {pose_path}")

    xmin, ymin, xmax, ymax = int(xs.min()), int(ys.min()), int(xs.max()), int(ys.max())
    src_h_ratio = (ymax - ymin + 1) / max(1, im.height)
    already_has_headroom = src_h_ratio <= 0.83
    mode = str(placement.get("mode", "free_box")).strip()
    canvas = Image.new("RGB", (cw, ch), (255, 255, 255))
    scale = 1.0

    if mode == "free_box":
        patch = im.crop((xmin, ymin, xmax + 1, ymax + 1))
        target_h = int(round(ch * float(placement.get("target_h_ratio", 0.52))))
        max_w = int(round(cw * float(placement.get("max_w_ratio", 0.88))))
        scale_h = target_h / max(1, patch.height)
        scale_w = max_w / max(1, patch.width)
        scale = min(scale_h, scale_w)
        new_w = max(1, min(cw, int(round(patch.width * scale))))
        new_h = max(1, min(ch, int(round(patch.height * scale))))
        resized = patch.resize((new_w, new_h), PIL_LANCZOS)

        px = int(round(cw * float(placement.get("x_center_ratio", 0.5)) - new_w / 2.0))
        py = int(round(ch * float(placement.get("y_bottom_ratio", 0.85)) - new_h))
        px = max(0, min(cw - new_w, px))
        py = max(0, min(ch - new_h, py))
        canvas.paste(resized, (px, py))
        bbox = (px, py, px + new_w, py + new_h)

    elif mode == "bleed_left_bottom":
        patch = im.crop((0, ymin, xmax + 1, im.height))
        if already_has_headroom and "scale" not in placement:
            scale = ch / max(1, im.height)
            patch = im.crop((0, 0, min(im.width, xmax + 1), im.height))
        elif already_has_headroom and not bool(placement.get("force_scale", False)):
            scale = min(1.0, float(placement.get("scale", 0.81)))
            if src_h_ratio <= float(placement.get("scale", 0.81)):
                scale = ch / max(1, im.height)
                patch = im.crop((0, 0, min(im.width, xmax + 1), im.height))
        else:
            scale = float(placement.get("scale", 0.81))
        new_w = max(1, min(cw, int(round(patch.width * scale))))
        new_h = max(1, min(ch, int(round(patch.height * scale))))
        resized = patch.resize((new_w, new_h), PIL_LANCZOS)

        px = 0
        py = max(0, ch - new_h)
        canvas.paste(resized, (px, py))
        bbox = (px, py, min(cw, px + new_w), ch)

    elif mode == "bleed_right_bottom":
        right_margin_px = int(round(cw * float(placement.get("right_margin_ratio", 0.0))))
        if already_has_headroom and not bool(placement.get("force_scale", False)) and src_h_ratio <= float(placement.get("scale", 0.86)):
            # 幂等保护：已重排且留白充足的线稿保持等比例防二次越缩越小
            patch = im.crop((xmin, 0, xmax + 1 if right_margin_px > 0 else im.width, im.height))
            scale = ch / max(1, im.height)
            new_w = max(1, min(cw, int(round(patch.width * scale))))
            new_h = ch
            resized = patch.resize((new_w, new_h), PIL_LANCZOS)
            px = int(round(xmin * (cw / max(1, im.width))))
            px = max(0, min(cw - new_w, px))
            py = 0
        else:
            patch = im.crop((xmin, ymin, xmax + 1 if right_margin_px > 0 else im.width, im.height))
            scale = float(placement.get("scale", 0.86))
            new_w = max(1, min(cw, int(round(patch.width * scale))))
            new_h = max(1, min(ch, int(round(patch.height * scale))))
            resized = patch.resize((new_w, new_h), PIL_LANCZOS)
            px = max(0, cw - new_w - right_margin_px)
            py = max(0, ch - new_h)
        canvas.paste(resized, (px, py))
        bbox = (px, py, min(cw, px + new_w), ch)

    else:
        raise ValueError(f"不支持的 placement.mode: {mode}")

    # 保留加深前的细腻灰阶副本供取景器 AR 轮廓使用；导出图采用零膨胀抗锯齿 S 曲线加深至 #121212
    pose_gray_raw = canvas.convert("L")
    clean_canvas = enhance_pose_wireframe_gray(pose_gray_raw, scale_hint=scale)

    return clean_canvas, {
        "mode": mode,
        "bbox": bbox,
        "headroom_ratio": round(bbox[1] / ch, 3),
        "height_ratio": round((bbox[3] - bbox[1]) / ch, 3),
        "cleaned_props": cleaned_props,
        "_pose_gray_raw": pose_gray_raw,
    }


def _dup_quadrant_crop(dup_ord: int) -> list[float]:
    quad_crops = (
        [0.30, 0.16, 0.98, 0.86],
        [0.02, 0.12, 0.72, 0.84],
        [0.14, 0.04, 0.86, 0.78],
        [0.16, 0.22, 0.90, 0.96],
    )
    return list(quad_crops[dup_ord % len(quad_crops)])


def auto_plan_shots(
    scene_paths: list[Path],
    pose_paths: list[Path],
    mode: str = "auto",
) -> dict[str, Any]:
    """免手写 JSON 的全自动看图配对引擎：场景测绘 + 线稿净底分析 + 全焦段二分匹配 + 反穿帮求解。"""
    is_object_mode = str(mode or "auto").strip().lower() == "object"
    scenes = [analyze_scene_geometry(p) for p in scene_paths]
    poses = [analyze_pose_geometry(p, is_object=is_object_mode) for p in pose_paths]

    # 1. dHash 去重标记（汉明距离 <= 8 视为近似空镜，分配互异四象限变焦序号）
    dup_seq = 0
    for i in range(len(scenes)):
        scenes[i]["is_duplicate"] = False
        scenes[i]["dup_ord"] = 0
        for j in range(i):
            if hamming_distance(scenes[i]["dhash"], scenes[j]["dhash"]) <= 8:
                scenes[i]["is_duplicate"] = True
                scenes[i]["dup_of"] = j
                scenes[i]["dup_ord"] = dup_seq
                dup_seq += 1
                break

    def pair_score(sc: dict[str, Any], ps: dict[str, Any]) -> float:
        pk = ps["pose_kind"]
        if pk.startswith("object_"):
            return sc["ramp_score"] * 4.0 + (2.0 if not sc["is_duplicate"] else 0.5)
        if sc["is_duplicate"]:
            return 10.0 if pk in ("reach_interactive", "chest_half", "macro_detail") else (3.0 if pk == "seated_diagonal" else 0.0)
        if pk == "rail_lean_half":
            return sc["railing_score"] * 12.0 + (2.5 if sc["cable_merger_y"] else 0.0) - sc["deep_street_score"] * 4.0
        if pk == "chest_half":
            return sc["railing_score"] * 7.0 + sc["ramp_score"] * 3.0
        if pk == "reach_interactive":
            return sc["ramp_score"] * 4.0 - sc["deep_street_score"] * 3.0
        if pk == "seated_diagonal":
            return sc["ramp_score"] * 8.0 - sc["railing_score"] * 3.0
        if pk == "low_angle_shoe":
            return sc["deep_street_score"] * 6.0 + sc["ramp_score"] * 5.0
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

    zoom_order = {"0.5x": 0, "0.7x": 1, "1x": 2, "1.2x": 3, "1.5x": 4, "2x": 5, "2.5x": 6, "3x": 7}
    raw_shots: list[dict[str, Any]] = []

    for si, pi in enumerate(best_perm):
        sc = scenes[si]
        ps = poses[pi]
        pk = ps["pose_kind"]
        guards: list[str] = []
        fy = float(sc.get("floor_y") or 0.74)

        def _make_placement_for_pose(kind: str, x_ctr: float = 0.56) -> tuple[dict[str, Any], list[float]]:
            if kind == "reach_interactive":
                return ({"mode": "bleed_left_bottom", "scale": 0.81, "pose_kind": kind}, [0.34, 0.45, 0.04, 0.50])
            if kind in ("rail_lean_half", "chest_half"):
                return ({"mode": "bleed_right_bottom", "scale": 0.84, "right_margin_ratio": 0.08, "pose_kind": kind}, [0.60, 0.25, 0.36, 0.14])
            if kind == "seated_diagonal":
                return ({"mode": "free_box", "target_h_ratio": 0.54, "x_center_ratio": 0.58, "y_bottom_ratio": 0.85, "pose_kind": kind}, [0.56, 0.60, 0.31, 0.84])
            y_bot = round(max(0.88, min(0.95, fy + 0.05)), 3)
            h_ratio = 0.47 if (kind == "seated_compact" and sc["deep_street_score"] >= 0.35) else (0.56 if kind == "seated_compact" else 0.52)
            return ({"mode": "free_box", "target_h_ratio": h_ratio, "x_center_ratio": x_ctr, "y_bottom_ratio": y_bot, "pose_kind": kind}, [x_ctr, 0.62, 0.50, y_bot])

        if pk.startswith("object_"):
            if pk == "object_macro":
                zoom, focal, title, pitch, comp = "3x", "75mm f/2.0", "器物工艺局部微距", "贴近局部微距压缩", "居中主体 + 柔和虚化"
                crop = [0.22, 0.20, 0.78, 0.76]
                placement = {"mode": "free_box", "target_h_ratio": 0.70, "x_center_ratio": 0.50, "y_bottom_ratio": 0.85, "is_object": True}
            elif pk == "object_side45":
                zoom, focal, title, pitch, comp = "1.5x", "35mm f/2.2", "器物45度立体静物", "平视微俯35mm自然透视", "右三分台面陈列 + 左留白"
                crop = [0.10, 0.10, 0.90, 0.90]
                placement = {"mode": "free_box", "target_h_ratio": 0.56, "x_center_ratio": 0.58, "y_bottom_ratio": 0.86, "is_object": True}
            else:
                zoom, focal, title, pitch, comp = "1.2x", "30mm f/2.4", "台面实物主视角", "微俯日常静物主摄", "三分摆拍 + 底部接触阴影"
                crop = [0.04, 0.06, 0.96, 0.94]
                placement = {"mode": "free_box", "target_h_ratio": 0.52, "x_center_ratio": 0.42, "y_bottom_ratio": 0.88, "is_object": True}
            lead_arrow = [0.50, 0.50, 0.50, 0.80]
            purify_flag = False
        elif sc["is_duplicate"]:
            zoom = "1.5x"
            focal = "35mm f/2.2"
            title = "重复空镜1.5x人文互动"
            pitch = "平视近景 · 重复空镜四象限二创"
            comp = "右三分站位 + 差异化背景视野"
            crop = _dup_quadrant_crop(int(sc.get("dup_ord") or 0))
            placement, lead_arrow = _make_placement_for_pose(pk, x_ctr=0.58 if si % 2 == 0 else 0.40)
            guards.append(f"重复空镜1.5x四象限#{int(sc.get('dup_ord') or 0) + 1}差异化裁切")
            if pk == "reach_interactive":
                guards.append("右手前景破框 · 左手空手无杂物")
            purify_flag = True
        elif pk == "low_angle_shoe":
            zoom = "0.7x"
            focal = "18mm f/2.8"
            title = "贴地低机位鞋履特写"
            pitch = "低机位微仰 · 突出鞋型与大底"
            comp = "下三分迈步 + 鞋底贴近地面8%~10%安全线"
            crop = [0.10, 0.24, 0.90, 0.98]
            placement = {"mode": "free_box", "target_h_ratio": 0.52, "x_center_ratio": 0.48, "y_bottom_ratio": 0.91, "pose_kind": pk}
            lead_arrow = [0.48, 0.65, 0.48, 0.91]
            guards.append("鞋履低机位禁脸部入角落防畸变")
            purify_flag = True
        elif pk in ("rail_lean_half", "chest_half"):
            zoom = "2x"
            focal = "50mm f/2.0"
            title = "水泥护栏黄金人像半身" if pk == "rail_lean_half" else "质感领口人像半身特写"
            pitch = "平视微仰 · 2x黄金人像压缩"
            comp = "三分半身倚靠 + 留足37%顶留白"
            if sc["cable_merger_y"] is not None:
                crop = [0.10 if sc["trim_left"] else 0.04, 0.00, 0.98, 0.88]
                placement = {"mode": "bleed_right_bottom", "scale": 0.85, "right_margin_ratio": 0.08, "pose_kind": pk}
                guards.append(f"避开y={sc['cable_merger_y']}电线割颈线")
                guards.append("上收下沿防镂空护栏黑洞悬空")
            else:
                crop = [0.14, 0.06, 0.86, 0.78]
                placement = {"mode": "bleed_right_bottom", "scale": 0.83, "right_margin_ratio": 0.08, "pose_kind": pk}
            if ps["cleaned_props"]:
                guards.extend(ps["cleaned_props"])
            lead_arrow = [0.60, 0.25, 0.36, 0.14]
            purify_flag = True
        elif pk == "macro_detail":
            zoom = "3x"
            focal = "75mm f/2.0"
            title = "无头局部工艺与面料微距"
            pitch = "贴近45度平拍 · 3x大光圈微距"
            comp = "局部居中特写 + 背景强烈虚化"
            crop = [0.22, 0.20, 0.78, 0.76]
            placement = {"mode": "free_box", "target_h_ratio": 0.72, "x_center_ratio": 0.50, "y_bottom_ratio": 0.86, "pose_kind": pk}
            lead_arrow = [0.50, 0.50, 0.50, 0.76]
            guards.append("无头局部微距严禁人物头脸入镜")
            purify_flag = True
        elif pk == "seated_diagonal":
            zoom = "1.2x"
            focal = "30mm f/2.8"
            title = "阳光坡道对角线坐姿"
            pitch = "微俯斜拍 · 裁杂边留安全台面"
            comp = "右三分落座 + 左下延伸显腿长"
            crop = [0.06, 0.12, 0.90, 0.96]
            placement = {"mode": "free_box", "target_h_ratio": 0.54, "x_center_ratio": 0.58, "y_bottom_ratio": 0.85, "pose_kind": pk}
            lead_arrow = [0.56, 0.60, 0.31, 0.84]
            guards.append("鞋底距底留15%水泥台面防踩空")
            purify_flag = True
        elif pk == "seated_compact":
            is_deep_street = sc["deep_street_score"] >= 0.35
            zoom = "1x"
            focal = "26mm f/2.8"
            title = "林荫街景中景坐姿"
            pitch = "平视微俯 · 缩回47%锚定既有路沿" if is_deep_street else "平视微俯 · 锚定既有台阶"
            comp = "左三分坐姿 + 右侧街道留白"
            crop = [0.0, 0.0, 1.0, 1.0]
            y_bot = round(max(0.88, min(0.94, fy + 0.05)), 3)
            h_ratio = 0.47 if is_deep_street else 0.56
            placement = {"mode": "free_box", "target_h_ratio": h_ratio, "x_center_ratio": 0.34, "y_bottom_ratio": y_bot, "pose_kind": pk}
            lead_arrow = [0.35, 0.66, 0.65, y_bot]
            if ps["cleaned_props"]:
                guards.extend(ps["cleaned_props"])
            if is_deep_street:
                guards.append("深街景坐姿缩回47%锚定既有中景路沿禁砌假花坛")
            guards.append(f"物理接地y_bot={y_bot:.2f}>=floor_y({fy:.2f})禁悬空")
            purify_flag = True
        else:
            # standing_full / reach_interactive 非重复场景默认分支
            zoom = "1x" if pk == "standing_full" else "1.5x"
            focal = "26mm f/4.0" if zoom == "1x" else "35mm f/2.2"
            title = "全身环境穿搭站姿" if pk == "standing_full" else "三分站立破框互动"
            pitch = "平视微仰 · 兼顾全身比例与环境纵深" if zoom == "1x" else "平视人文街拍"
            x_ctr = 0.36 if si % 2 == 0 else 0.62
            comp = f"{'左' if x_ctr < 0.5 else '右'}三分全身站姿 + 对侧留白露地面"
            crop = [0.0, 0.0, 1.0, 1.0]
            y_bot = round(max(0.89, min(0.95, fy + 0.05)), 3)
            placement, lead_arrow = _make_placement_for_pose(pk, x_ctr=x_ctr)
            if pk == "standing_full":
                placement["y_bottom_ratio"] = y_bot
                placement["target_h_ratio"] = 0.54
            if ps["cleaned_props"]:
                guards.extend(ps["cleaned_props"])
            guards.append(f"物理接地y_bot={y_bot:.2f}>=floor_y({fy:.2f})禁悬空")
            purify_flag = True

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
                "pose_kind": pk,
                "is_object": pk.startswith("object_"),
                "placement": placement,
                "lead_arrow": lead_arrow,
                "anti_defect_guards": guards,
                "purify": purify_flag,
            }
        )

    raw_shots.sort(key=lambda s: zoom_order.get(s["zoom"], 99))
    for idx, sh in enumerate(raw_shots, start=1):
        sh["shot_index"] = idx
    return {"shots": raw_shots, "auto_generated": True, "mode": mode}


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
    """合成二段式 Apple iOS 原生相机取景器 HUD 构图导引图 (768x1336，顶部零黑框 + 2x 超采样矢量抗锯齿)。"""
    w, h = 768, 1336
    vp_w, vp_h = CANVAS_W, CANVAS_H
    vp_y0 = 0
    vp_y1 = vp_y0 + vp_h

    canvas_rgba = Image.new("RGBA", (w, h), (0, 0, 0, 255))
    scene_vp = zoomed_scene.resize((vp_w, vp_h), PIL_LANCZOS).convert("RGBA")

    # 优先使用加粗前的细腻原线稿渲染清透磨砂白 AR 轮廓，消除厚重粗黑伪影
    raw_gray = pose_info.get("_pose_gray_raw")
    src_gray_im = raw_gray if isinstance(raw_gray, Image.Image) else composed_pose.convert("L")
    pg = np.asarray(src_gray_im.resize((vp_w, vp_h), PIL_BILINEAR), dtype=np.float32)
    ink_bin = (pg < 236.0).astype(np.uint8) * 255
    soft_shadow = np.asarray(
        Image.fromarray(ink_bin).filter(ImageFilter.GaussianBlur(radius=1.8)),
        dtype=np.float32,
    ) * 0.22
    shadow_l = Image.new("RGBA", (vp_w, vp_h), (0, 0, 0, 0))
    shadow_l.putalpha(Image.fromarray(np.clip(soft_shadow, 0, 56).astype(np.uint8)))
    scene_vp = Image.alpha_composite(scene_vp, shadow_l)

    guide_a = np.clip((238.0 - pg) * 0.78, 0, 182).astype(np.uint8)
    guide_layer = Image.new("RGBA", (vp_w, vp_h), (255, 255, 255, 0))
    guide_layer.putalpha(Image.fromarray(guide_a))
    scene_vp = Image.alpha_composite(scene_vp, guide_layer)
    canvas_rgba.paste(scene_vp, (0, vp_y0))

    S = 2
    ov2 = Image.new("RGBA", (w * S, h * S), (0, 0, 0, 0))
    dr = ImageDraw.Draw(ov2)
    has_zh = bool(_resolve_zh_font_path())

    def _font(pt: int) -> ImageFont.FreeTypeFont | ImageFont.ImageFont:
        return load_font(pt * S)

    def _draw_centered_text(cx: float, cy: float, txt: str, font_obj: Any, fill: tuple[int, int, int, int]) -> None:
        bx0, by0, bx1, by1 = dr.textbbox((0, 0), txt, font=font_obj)
        tw, th = bx1 - bx0, by1 - by0
        tx = int(round(cx * S - tw / 2.0 - bx0))
        ty = int(round(cy * S - th / 2.0 - by0))
        dr.text((tx, ty), txt, font=font_obj, fill=fill)

    # 九宫格三分线（柔白虚线）
    dash_px = max(4, 10 * S)
    gap_px = max(4, 8 * S)
    step_px = dash_px + gap_px
    grid_fill = (255, 255, 255, 96)
    for k in (1, 2):
        gx = int(round(vp_w * k / 3.0)) * S
        gy = int(round(vp_y0 + vp_h * k / 3.0)) * S
        y_cur = vp_y0 * S
        while y_cur < vp_y1 * S:
            y_end = min(y_cur + dash_px, vp_y1 * S)
            dr.line([(gx, y_cur), (gx, y_end)], fill=grid_fill, width=S)
            y_cur += step_px
        x_cur = 0
        while x_cur < vp_w * S:
            x_end = min(x_cur + dash_px, vp_w * S)
            dr.line([(x_cur, gy), (x_end, gy)], fill=grid_fill, width=S)
            x_cur += step_px

    # 可选动势引导箭头
    lead_arrow = shot_meta.get("lead_arrow")
    if bool(shot_meta.get("show_lead_arrow")) and isinstance(lead_arrow, (list, tuple)) and len(lead_arrow) == 4:
        ax0 = int(round(float(lead_arrow[0]) * vp_w)) * S
        ay0 = int(round(vp_y0 + float(lead_arrow[1]) * vp_h)) * S
        ax1 = int(round(float(lead_arrow[2]) * vp_w)) * S
        ay1 = int(round(vp_y0 + float(lead_arrow[3]) * vp_h)) * S
        _draw_arrow(dr, (ax0, ay0), (ax1, ay1), (255, 214, 10, 175), width=int(2.5 * S))

    # 苹果黄 #FFD60A 折角对焦框 + 右侧小太阳曝光图标
    bx0_p, by0_p, bx1_p, by1_p = pose_info.get("bbox") or (vp_w // 3, vp_h // 4, vp_w * 2 // 3, vp_h * 3 // 4)
    focus_cx = max(90, min(vp_w - 110, (int(bx0_p) + int(bx1_p)) // 2))
    focus_cy = max(vp_y0 + 90, min(vp_y1 - 90, vp_y0 + int(by0_p + (by1_p - by0_p) * 0.24)))
    f_half = 44
    fx_a, fy_a = (focus_cx - f_half) * S, (focus_cy - f_half) * S
    fx_b, fy_b = (focus_cx + f_half) * S, (focus_cy + f_half) * S
    focus_gold = (255, 214, 10, 240)
    f_sw = int(2.2 * S)
    dr.rectangle([fx_a, fy_a, fx_b, fy_b], outline=focus_gold, width=f_sw)
    tick_len = 8 * S
    mid_fx, mid_fy = focus_cx * S, focus_cy * S
    dr.line([(mid_fx, fy_a), (mid_fx, fy_a + tick_len)], fill=focus_gold, width=f_sw)
    dr.line([(mid_fx, fy_b), (mid_fx, fy_b - tick_len)], fill=focus_gold, width=f_sw)
    dr.line([(fx_a, mid_fy), (fx_a + tick_len, mid_fy)], fill=focus_gold, width=f_sw)
    dr.line([(fx_b, mid_fy), (fx_b - tick_len, mid_fy)], fill=focus_gold, width=f_sw)

    # 对焦框右侧小太阳与微调曝光滑轨
    sun_x = (focus_cx + f_half + 20) * S
    sun_y = mid_fy
    dr.line([(sun_x, fy_a + 6 * S), (sun_x, sun_y - 16 * S)], fill=(255, 214, 10, 150), width=int(1.4 * S))
    dr.line([(sun_x, sun_y + 16 * S), (sun_x, fy_b - 6 * S)], fill=(255, 214, 10, 150), width=int(1.4 * S))
    dr.ellipse([sun_x - 5 * S, sun_y - 5 * S, sun_x + 5 * S, sun_y + 5 * S], fill=focus_gold)
    for k in range(8):
        ang = (2.0 * math.pi * k) / 8.0
        rx0 = sun_x + math.cos(ang) * 7.5 * S
        ry0 = sun_y + math.sin(ang) * 7.5 * S
        rx1 = sun_x + math.cos(ang) * 11.5 * S
        ry1 = sun_y + math.sin(ang) * 11.5 * S
        dr.line([(rx0, ry0), (rx1, ry1)], fill=focus_gold, width=int(1.8 * S))

    ic_white = (244, 244, 248, 240)
    sw = int(2.6 * S)
    pill_cy = 944
    pill_bg = (30, 30, 34, 152)
    pill_gold = (232, 168, 56, 255)
    lc_x, lc_y, lc_r = 76 * S, pill_cy * S, 28 * S
    dr.ellipse([lc_x - lc_r, lc_y - lc_r, lc_x + lc_r, lc_y + lc_r], fill=pill_bg)
    dr.ellipse([lc_x - 12 * S, lc_y - 12 * S, lc_x + 12 * S, lc_y + 12 * S], outline=pill_gold, width=int(2.2 * S))
    dr.ellipse([lc_x - 5 * S, lc_y - 4 * S, lc_x - 2 * S, lc_y - 1 * S], fill=pill_gold)
    dr.ellipse([lc_x + 2 * S, lc_y - 4 * S, lc_x + 5 * S, lc_y - 1 * S], fill=pill_gold)
    dr.arc([lc_x - 7 * S, lc_y - 2 * S, lc_x + 7 * S, lc_y + 8 * S], start=15, end=165, fill=pill_gold, width=int(2.0 * S))

    z_raw = str(shot_meta.get("zoom") or shot_meta.get("zoom_factor") or "1x").lower().strip()
    if z_raw in ("0.5x", "0.7x"):
        act_idx, slot_nums = 0, ["0.7" if z_raw == "0.7x" else "0.5", "1", "1.5", "2", "3"]
    elif z_raw in ("1.2x", "1.5x"):
        act_idx, slot_nums = 2, ["0.5", "1", "1.2" if z_raw == "1.2x" else "1.5", "2", "3"]
    elif z_raw in ("2x", "2.5x"):
        act_idx, slot_nums = 3, ["0.5", "1", "1.5", "2.5" if z_raw == "2.5x" else "2", "3"]
    elif z_raw == "3x":
        act_idx, slot_nums = 4, ["0.5", "1", "1.5", "2", "3"]
    else:
        act_idx, slot_nums = 1, ["0.5", "1", "1.5", "2", "3"]

    cap_w, cap_h = 344 * S, 64 * S
    cap_x0 = (w * S - cap_w) // 2
    cap_y0 = pill_cy * S - cap_h // 2
    dr.rounded_rectangle([cap_x0, cap_y0, cap_x0 + cap_w, cap_y0 + cap_h], radius=cap_h // 2, fill=(28, 28, 32, 145))
    f_zoom = _font(19)
    step_px = cap_w / float(len(slot_nums))
    act_r = 26 * S
    for zi, num_s in enumerate(slot_nums):
        zcx = (cap_x0 + step_px * (zi + 0.5)) / float(S)
        is_act = zi == act_idx
        lbl = f"{num_s}x" if is_act else num_s
        if is_act:
            zx_s, zy_s = int(round(zcx * S)), int(round(pill_cy * S))
            dr.ellipse([zx_s - act_r, zy_s - act_r, zx_s + act_r, zy_s + act_r], fill=(20, 20, 22, 215))
            fg = pill_gold
        else:
            fg = (242, 242, 247, 235)
        _draw_centered_text(zcx, pill_cy, lbl, f_zoom, fg)

    rc_x = 692 * S
    rc_y_top = 846 * S
    rc_y_bot = pill_cy * S
    dr.ellipse([rc_x - lc_r, rc_y_top - lc_r, rc_x + lc_r, rc_y_top + lc_r], fill=pill_bg)
    dr.ellipse([rc_x - 11 * S, rc_y_top - 8 * S, rc_x + 11 * S, rc_y_top + 11 * S], outline=ic_white, width=int(2.2 * S))
    dr.polygon([(rc_x - 9 * S, rc_y_top - 5 * S), (rc_x - 11 * S, rc_y_top - 13 * S), (rc_x - 3 * S, rc_y_top - 8 * S)], fill=ic_white)
    dr.polygon([(rc_x + 9 * S, rc_y_top - 5 * S), (rc_x + 11 * S, rc_y_top - 13 * S), (rc_x + 3 * S, rc_y_top - 8 * S)], fill=ic_white)
    dr.ellipse([rc_x - 5 * S, rc_y_top - 2 * S, rc_x - 2 * S, rc_y_top + 1 * S], fill=ic_white)
    dr.ellipse([rc_x + 2 * S, rc_y_top - 2 * S, rc_x + 5 * S, rc_y_top + 1 * S], fill=ic_white)

    dr.ellipse([rc_x - lc_r, rc_y_bot - lc_r, rc_x + lc_r, rc_y_bot + lc_r], fill=pill_bg)
    dr.rounded_rectangle([rc_x - 13 * S, rc_y_bot - 10 * S, rc_x + 13 * S, rc_y_bot + 10 * S], radius=3 * S, outline=ic_white, width=int(2.2 * S))
    dr.line([(rc_x - 12 * S, rc_y_bot - 4 * S), (rc_x + 12 * S, rc_y_bot - 4 * S)], fill=ic_white, width=int(1.8 * S))
    dr.line([(rc_x - 12 * S, rc_y_bot + 4 * S), (rc_x + 12 * S, rc_y_bot + 4 * S)], fill=ic_white, width=int(1.8 * S))

    dr.line([(374 * S, 1053 * S), (384 * S, 1045 * S), (394 * S, 1053 * S)], fill=(110, 110, 116, 235), width=int(2.5 * S))
    modes = ["夜景", "人像", "拍照", "录像", "ARRI 电影"] if has_zh else ["NIGHT", "PORTRAIT", "PHOTO", "VIDEO", "CINE"]
    active_mode = ("人像" if has_zh else "PORTRAIT") if z_raw in ("2x", "2.5x") else ("拍照" if has_zh else "PHOTO")
    for mx, mlbl in zip([110, 232, 384, 530, 678], modes):
        m_color = (229, 168, 59, 255) if mlbl == active_mode else (235, 235, 240, 235)
        _draw_centered_text(mx, 1098, mlbl, _font(24), m_color)

    sh_cy = 1248
    th_cx, th_cy, th_r = 116, sh_cy, 42
    zw, zh = zoomed_scene.size
    side = min(zw, zh)
    sq = zoomed_scene.crop(((zw - side) // 2, (zh - side) // 2, (zw + side) // 2, (zh + side) // 2))
    d2 = th_r * 2 * S
    thumb_sq = sq.resize((d2, d2), PIL_LANCZOS).convert("RGBA")
    mask2 = Image.new("L", (d2, d2), 0)
    ImageDraw.Draw(mask2).ellipse([0, 0, d2 - 1, d2 - 1], fill=255)
    thumb_sq.putalpha(mask2)
    ov2.paste(thumb_sq, ((th_cx - th_r) * S, (th_cy - th_r) * S), thumb_sq)
    dr.ellipse([(th_cx - th_r) * S, (th_cy - th_r) * S, (th_cx + th_r) * S, (th_cy + th_r) * S], outline=(145, 145, 152, 135), width=int(2.0 * S))

    sh_cx = 384
    dr.ellipse([sh_cx * S - 68 * S, sh_cy * S - 68 * S, sh_cx * S + 68 * S, sh_cy * S + 68 * S], outline=(128, 128, 134, 225), width=int(3.2 * S))
    dr.ellipse([sh_cx * S - 58 * S, sh_cy * S - 58 * S, sh_cx * S + 58 * S, sh_cy * S + 58 * S], fill=(255, 255, 255, 255))

    fl_cx, fl_r, fl_cy = 652 * S, 42 * S, sh_cy * S
    dr.ellipse([fl_cx - fl_r, fl_cy - fl_r, fl_cx + fl_r, fl_cy + fl_r], fill=(28, 28, 30, 255))
    ar = 15 * S
    dr.arc([fl_cx - ar, fl_cy - ar, fl_cx + ar, fl_cy + ar], start=205, end=340, fill=ic_white, width=sw)
    dr.arc([fl_cx - ar, fl_cy - ar, fl_cx + ar, fl_cy + ar], start=25, end=160, fill=ic_white, width=sw)
    dr.polygon([(fl_cx + 15 * S, fl_cy - 5 * S), (fl_cx + 8 * S, fl_cy - 7 * S), (fl_cx + 14 * S, fl_cy - 12 * S)], fill=ic_white)
    dr.polygon([(fl_cx - 15 * S, fl_cy + 5 * S), (fl_cx - 8 * S, fl_cy + 7 * S), (fl_cx - 14 * S, fl_cy + 12 * S)], fill=ic_white)

    ov1x = ov2.resize((w, h), PIL_LANCZOS)
    return Image.alpha_composite(canvas_rgba, ov1x).convert("RGB")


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
    parser = argparse.ArgumentParser(description="摄影师构图重排与取景导引渲染 (v2.2.0)")
    parser.add_argument("--spec", help="显式 plan.json 路径")
    parser.add_argument("--scenes", nargs="+", help="全自动模式：输入空镜路径列表")
    parser.add_argument("--poses", nargs="+", help="全自动模式：输入动作线稿路径列表")
    parser.add_argument("--mode", default="auto", choices=["auto", "wearable", "object"], help="构图模式（auto / wearable / object）")
    parser.add_argument("--out-dir", required=True, help="输出目录路径")
    args = parser.parse_args()

    out_dir = Path(args.out_dir).expanduser().resolve()
    out_dir.mkdir(parents=True, exist_ok=True)

    if args.scenes and args.poses:
        spec = auto_plan_shots(
            [Path(p).expanduser().resolve() for p in args.scenes],
            [Path(p).expanduser().resolve() for p in args.poses],
            mode=args.mode,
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
        placement_arg = dict(shot.get("placement") or {})
        if shot.get("pose_kind") and "pose_kind" not in placement_arg:
            placement_arg["pose_kind"] = shot["pose_kind"]
        if shot.get("is_object") and "is_object" not in placement_arg:
            placement_arg["is_object"] = bool(shot["is_object"])

        composed_pose, pose_info = recompose_pose_canvas(
            pose_path,
            placement_arg,
            purify=bool(shot.get("purify", True)),
        )
        vf_img = render_viewfinder_guide(zoomed_scene, composed_pose, shot, pose_info)
        pose_info_serializable = {k: v for k, v in pose_info.items() if not str(k).startswith("_")}

        z_scene_out = out_dir / f"shot_{idx:02d}_scene_zoomed.png"
        c_pose_out = out_dir / f"shot_{idx:02d}_pose_recomposed.png"
        vf_out = out_dir / f"shot_{idx:02d}_viewfinder.png"

        zoomed_scene.save(z_scene_out, format="PNG")
        composed_pose.save(c_pose_out, format="PNG")
        vf_img.save(vf_out, format="PNG")

        viewfinders.append(vf_img)
        orig_pose_im = load_rgb_white_bg(pose_path)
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
                "pose_info": pose_info_serializable,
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
