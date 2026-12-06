#!/usr/bin/env python3
# /// script
# requires-python = ">=3.9"
# dependencies = []
# ///
"""
京东商品种草图文标题、文案与组图规格合规质检工具（零第三方依赖，兼容 Python 3.9+）。

支持四大子命令：
  1. inspect-images : 检验生成后组图数量（3~20张）、3:4画幅比例与 1440x1920 分辨率。
  2. lint           : 对单篇标题、正文、花字与商详参数执行 8 层SOP红线质检。
  3. lint-json      : 面向自动化流水线，支持 --json-stdin 读取单篇 JSON 并返回含 auto_fix_prompt 的质检结果。
  4. batch-lint     : 对同 SKU 多篇（最多5篇）内容执行单篇质检 + 方向去重与 n-gram 查重。
"""
from __future__ import annotations

import argparse
import datetime
import json
import re
import struct
import sys
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

SKILL_ROOT = Path(__file__).resolve().parent.parent
LEXICON_PATH = SKILL_ROOT / "resources" / "jd_banned_lexicon.json"

IMAGE_EXTS = {".jpg", ".jpeg", ".png", ".webp"}
APPLE_KEYWORDS = ("apple", "iphone", "ipad", "macbook", "airpods", "apple watch", "imac", "mac mini")
COMPETITOR_TECH_BRANDS = ("华为", "小米", "oppo", "vivo", "荣耀", "三星", "iqoo", "红米", "redmi", "一加", "魅族", "真我", "realme")

# 日常非产品规格数字单位（做参数防幻觉比对时忽略）
NON_SPEC_UNITS = ("步", "天", "周", "个月", "年", "岁", "小时", "分钟", "min", "秒", "次", "套", "件", "双", "条", "块", "颗", "粒", "片", "张", "人", "个")
SPEC_VALUE_RE = re.compile(
    r"(?<!\d)(\d+(?:\.\d+)?)\s*(mm|cm|m|ml|mL|l|L|g|克|kg|千克|斤|mAh|mah|W|w|Hz|hz|nits|尼特|%|℃|度|寸|英寸|GB|TB|MB|K|k|dpi|DPI|mPa|Pa|dB|流明|lm|目|支|支装|瓶|袋|盒|罐)",
    re.IGNORECASE,
)
BACK_FABRICATION_RE = re.compile(
    r"(后背(?:大?印花|图案|大字母|字母|刺绣|贴布|拼接|剪裁|设计|反光条|Logo|LOGO|logo|标)|"
    r"背面(?:印花|图案|大字|字母|刺绣|贴布|拼接|剪裁|设计|反光条|Logo|LOGO|logo|标|结构|口袋)|"
    r"背部(?:印花|图案|大字|字母|刺绣|拼接|剪裁|Logo|LOGO|logo)|"
    r"背后(?:印花|图案|贴袋|口袋)|后贴袋|后幅印花|后片印花)",
    re.IGNORECASE,
)


def load_lexicon(path: Path = LEXICON_PATH) -> Dict[str, Any]:
    if not path.exists():
        raise FileNotFoundError(f"违禁词典不存在: {path}")
    return json.loads(path.read_text(encoding="utf-8"))


# ==============================================================================
# 1. 纯标准库图像尺寸解析（JPEG / PNG / WebP）
# ==============================================================================

def _parse_jpeg_size(data: bytes) -> Tuple[int, int]:
    idx = 2
    length = len(data)
    while idx < length:
        while idx < length and data[idx] != 0xFF:
            idx += 1
        while idx < length and data[idx] == 0xFF:
            idx += 1
        if idx >= length:
            break
        marker = data[idx]
        idx += 1
        if marker in (0xD8, 0xD9, 0x01) or (0xD0 <= marker <= 0xD7):
            continue
        if idx + 2 > length:
            break
        seg_len = struct.unpack(">H", data[idx:idx + 2])[0]
        if marker in (0xC0, 0xC1, 0xC2, 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF):
            if idx + 7 <= length:
                h, w = struct.unpack(">HH", data[idx + 3:idx + 7])
                return w, h
        idx += seg_len
    raise ValueError("无法解析 JPEG SOF 尺寸段")


def _parse_png_size(data: bytes) -> Tuple[int, int]:
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("非法 PNG 文件头")
    w, h = struct.unpack(">II", data[16:24])
    return w, h


def _parse_webp_size(data: bytes) -> Tuple[int, int]:
    if len(data) < 30 or data[:4] != b"RIFF" or data[8:12] != b"WEBP":
        raise ValueError("非法 WebP 文件头")
    chunk = data[12:16]
    if chunk == b"VP8X" and len(data) >= 30:
        w = int.from_bytes(data[24:27], "little") + 1
        h = int.from_bytes(data[27:30], "little") + 1
        return w, h
    if chunk == b"VP8 " and len(data) >= 30:
        w = struct.unpack("<H", data[26:28])[0] & 0x3FFF
        h = struct.unpack("<H", data[28:30])[0] & 0x3FFF
        return w, h
    if chunk == b"VP8L" and len(data) >= 25:
        bits = struct.unpack("<I", data[21:25])[0]
        w = (bits & 0x3FFF) + 1
        h = ((bits >> 14) & 0x3FFF) + 1
        return w, h
    raise ValueError(f"不支持的 WebP 块格式: {chunk!r}")


def get_image_dimensions(path: Path) -> Tuple[int, int, str]:
    raw = path.read_bytes()
    if raw[:2] == b"\xff\xd8":
        w, h = _parse_jpeg_size(raw)
        return w, h, "JPEG"
    if raw[:8] == b"\x89PNG\r\n\x1a\n":
        w, h = _parse_png_size(raw)
        return w, h, "PNG"
    if raw[:4] == b"RIFF" and raw[8:12] == b"WEBP":
        w, h = _parse_webp_size(raw)
        return w, h, "WebP"
    raise ValueError(f"不支持的图片文件格式: {path.name}")


def cmd_inspect_images(args: argparse.Namespace) -> int:
    paths: List[Path] = []
    if args.dir:
        d = Path(args.dir).expanduser().resolve()
        if not d.is_dir():
            print(json.dumps({"status": "FAIL", "errors": [f"目录不存在: {d}"]}, ensure_ascii=False, indent=2))
            return 2
        paths.extend(sorted(p for p in d.iterdir() if p.is_file() and p.suffix.lower() in IMAGE_EXTS))
    if args.images:
        for img_str in args.images:
            p = Path(img_str).expanduser().resolve()
            if p.is_file():
                paths.append(p)
            else:
                print(json.dumps({"status": "FAIL", "errors": [f"图片不存在: {p}"]}, ensure_ascii=False, indent=2))
                return 2

    errors: List[str] = []
    warnings: List[str] = []
    details: List[Dict[str, Any]] = []

    cnt = len(paths)
    if cnt < 3:
        errors.append(f"组图数量仅 {cnt} 张，SOP 要求单篇 3~20 张（1 封面 + >=2 内页，推荐 4~8 张）")
    elif cnt > 20:
        errors.append(f"组图数量达 {cnt} 张，超出 SOP 上限 20 张")
    elif cnt > 8:
        warnings.append(f"组图数量为 {cnt} 张，建议精简至 4~8 张高信息密度组合")

    for p in paths:
        try:
            w, h, fmt = get_image_dimensions(p)
        except Exception as exc:
            errors.append(f"{p.name}: 解析尺寸失败 ({exc})")
            continue

        ratio = w / h if h else 0.0
        aspect_ok = abs(ratio - 0.75) <= 0.02 and h > w
        exact_spec = (w == 1440 and h == 1920)
        res_ok = w >= 1080 and h >= 1440

        if not aspect_ok:
            errors.append(f"{p.name}: 尺寸 {w}x{h} (比例 {ratio:.2f}) 偏离 3:4 竖图标准，严禁横图/方图/细长条图")
        elif not res_ok:
            errors.append(f"{p.name}: 尺寸 {w}x{h} 低于 1080P 清晰度门槛（1080x1440），需超分或使用 frame-compose 标准化至 1440x1920")
        elif not exact_spec:
            warnings.append(f"{p.name}: 当前为 {w}x{h}（满足 3:4 且 >=1080P），交付前建议统一输出为 1440x1920")

        details.append({
            "name": p.name,
            "format": fmt,
            "width": w,
            "height": h,
            "aspect_ratio": round(ratio, 3),
            "aspect_3_4_ok": aspect_ok,
            "exact_1440x1920": exact_spec,
        })

    status = "FAIL" if errors else ("WARN" if warnings else "PASS")
    report = {
        "status": status,
        "image_count": cnt,
        "images": details,
        "errors": errors,
        "warnings": warnings,
    }
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 2 if errors else 0


# ==============================================================================
# 2. 文本 8 层合规质检核心引擎
# ==============================================================================

def count_jd_words(text: str) -> int:
    """京东种草有效字数折算：空白符不计，汉字/全角计 1 字，ASCII 可见字符每 2 个折算 1 字（向上取整）。"""
    full_count = 0
    ascii_count = 0
    for ch in (text or "").strip():
        if ch.isspace():
            continue
        code = ord(ch)
        if 0x21 <= code <= 0x7E:
            ascii_count += 1
        else:
            full_count += 1
    return full_count + (ascii_count + 1) // 2


def _build_compact_with_map(text: str) -> Tuple[str, List[int]]:
    """过滤标点与空白后保留紧凑连续字符流，并记录每个字符在原文中的索引。"""
    compact_chars: List[str] = []
    idx_map: List[int] = []
    for idx, ch in enumerate(text):
        if re.match(r"[\u4e00-\u9fffA-Za-z0-9]", ch):
            compact_chars.append(ch.lower())
            idx_map.append(idx)
    return "".join(compact_chars), idx_map


def _extract_context(text: str, start_idx: int, end_idx: int, pad: int = 4) -> str:
    lo = max(0, start_idx - pad)
    hi = min(len(text), end_idx + pad)
    return text[lo:hi]


def _check_festival_window(text: str, ref_date: datetime.date, windows: Dict[str, List[List[int]]]) -> List[str]:
    errors: List[str] = []
    m, d = ref_date.month, ref_date.day
    md = (m, d)
    for fest, (start_md, end_md) in windows.items():
        if fest not in text:
            continue
        s = (start_md[0], start_md[1])
        e = (end_md[0], end_md[1])
        if s <= e:
            in_win = s <= md <= e
        else:
            # 跨年窗口（如 12/15 ~ 2/25）
            in_win = md >= s or md <= e
        if not in_win:
            errors.append(
                f"命中过时或未到预热期的节日词「{fest}」（当前参考日期 {ref_date.isoformat()}，"
                f"合法窗口 {start_md[0]}/{start_md[1]}~{end_md[0]}/{end_md[1]}，大型节庆最多提前1个月预热）"
            )
    return errors


def _check_anti_season(text: str, spec_text: str, ref_date: datetime.date) -> Tuple[List[str], List[str]]:
    errors: List[str] = []
    warnings: List[str] = []
    del spec_text  # 严禁因商详标题含“26春季新品”等货盘批次词而豁免当季错月
    month = ref_date.month
    if month in (11, 12, 1, 2):
        cn_hits = [
            w
            for w in ("三月", "四月", "五月", "六月", "七月", "八月", "九月", "阳春", "初春", "暮春", "春日", "盛夏", "夏日出游", "酷暑", "大热天", "初秋")
            if w in text
        ]
        num_hits = re.findall(r"(?<!\d)[3-9]月(?!份?保修|大|龄)", text)
        hits = list(dict.fromkeys(cn_hits + num_hits))
        if hits:
            errors.append(
                f"当前为冬季（{ref_date.isoformat()}），文案出现错季月份或反季词 {hits}（严禁受商详“春季新品”等货盘批次词误导，须对齐当前冬季实景改写）"
            )
    elif month in (6, 7, 8):
        cn_hits = [w for w in ("十一月", "十二月", "初冬", "寒冬", "深冬", "冬日", "寒潮") if w in text]
        if re.search(r"(?<![十\d])一月", text):
            cn_hits.append("一月")
        num_hits = re.findall(r"(?<!\d)(?:11|12|1)月(?!份?保修|大|龄)", text)
        hits = list(dict.fromkeys(cn_hits + num_hits))
        if hits:
            errors.append(
                f"当前为夏季（{ref_date.isoformat()}），文案出现错季月份或反季词 {hits}，须对齐当季实景改写"
            )
    elif month in (3, 4, 5):
        cn_hits = [w for w in ("盛夏", "酷暑", "寒冬", "深冬", "十二月", "八月") if w in text]
        if re.search(r"(?<![十\d])一月", text):
            cn_hits.append("一月")
        hits = list(dict.fromkeys(cn_hits))
        if hits:
            errors.append(
                f"当前为春季（{ref_date.isoformat()}），文案出现错季月份或反季词 {hits}，须对齐当季实景改写"
            )
    elif month in (9, 10):
        hits = [w for w in ("三月", "四月", "盛夏", "酷暑", "寒冬", "深冬") if w in text]
        if hits:
            errors.append(
                f"当前为秋季（{ref_date.isoformat()}），文案出现错季月份或反季词 {hits}，须对齐当季实景改写"
            )
    return errors, warnings


def _check_forbidden_category(category: str, product_name: str, lexicon: Dict[str, Any]) -> Optional[str]:
    combined = f"{category} {product_name}"
    cleaned = combined
    for safe in lexicon.get("safe_category_compounds", []):
        cleaned = cleaned.replace(safe, "")
    for kw in lexicon.get("forbidden_categories_keywords", []):
        if kw.lower() in cleaned.lower():
            return f"触发全面禁做/高危受限类目拦截词「{kw}」（SOP 严禁内衣、蓝帽保健品、国药准字药品、医疗器械），必须停止生成并隔离"
    return None


def _scan_lexicon_on_field(
    field_name: str,
    text: str,
    category: str,
    lexicon: Dict[str, Any],
) -> Tuple[List[str], List[str], List[Dict[str, str]]]:
    errors: List[str] = []
    warnings: List[str] = []
    fixes: List[Dict[str, str]] = []
    if not text:
        return errors, warnings, fixes

    lower_text = text.lower()
    seen_hits = set()
    is_pet = "宠物" in category or "猫" in category or "狗" in category

    # 1. SOP 高频误伤与敏感词映射
    for trap, repl in lexicon.get("sop_high_freq_traps", {}).items():
        if trap.lower() in lower_text and (field_name, trap) not in seen_hits:
            seen_hits.add((field_name, trap))
            errors.append(f"[{field_name}] 命中SOP高危敏感/误伤词「{trap}」")
            fixes.append({"location": field_name, "hit": trap, "category": "SOP高频误伤", "suggestion": repl})

    # 2. 广告法极限词（含单字“最”安全白名单检查）
    ad_cfg = lexicon.get("ad_law_absolutes", {})
    ad_repls = ad_cfg.get("replacements", {})
    for word in ad_cfg.get("words", []):
        if word.lower() in lower_text and (field_name, word) not in seen_hits:
            seen_hits.add((field_name, word))
            errors.append(f"[{field_name}] 命中广告法绝对化极限词「{word}」")
            fixes.append({
                "location": field_name,
                "hit": word,
                "category": "广告法极限词",
                "suggestion": ad_repls.get(word, "删除或改为“很/较/格外/实用”等客观表达"),
            })

    # 单字“最”残余扫描（先剔除安全例外词与已命中词）
    temp_for_zui = text
    for safe in ad_cfg.get("safe_exceptions", []):
        temp_for_zui = temp_for_zui.replace(safe, "")
    for word in ad_cfg.get("words", []):
        if "最" in word:
            temp_for_zui = temp_for_zui.replace(word, "")
    for m in re.finditer(r"最[\u4e00-\u9fff]{1,2}", temp_for_zui):
        frag = m.group(0)
        warnings.append(f"[{field_name}] 含潜在绝对化“最”字表达「{frag}」，建议改为“很/十分/格外”规避广告法风险")

    # 3. 医疗与功效边界
    med_cfg = lexicon.get("medical_and_efficacy_banned", {})
    pet_wl = set(med_cfg.get("pet_food_whitelist", []))

    for w in med_cfg.get("hard_banned", []):
        if w in text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中医药/疗效红线词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "医疗器械/药效禁词", "suggestion": "删除疗效断言，改写日常使用体感"})

    for w in med_cfg.get("cosmetics_overreach", []):
        if w in text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中美妆/母婴夸大功效红线词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "功效夸大禁词", "suggestion": "改写为商详已备案的温和肤感/材质描述"})

    for w in med_cfg.get("food_health_overreach", []):
        if is_pet and w in pet_wl:
            continue
        if w in text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中普通食品/生鲜禁止宣称的医疗保健功效词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "食品保健越界词", "suggestion": "改为基础营养素(维C/膳食纤维)、口感甜度或传统食俗"})

    for w in med_cfg.get("conditional_filing_words", []):
        if w in text:
            warnings.append(f"[{field_name}] 含备案强相关功效词「{w}」，必须确认与商详官方备案 100% 一致")

    # 4. 友商导流与拔草吐槽
    plat_cfg = lexicon.get("platform_and_negative_banned", {})
    for w in plat_cfg.get("competitors_and_diversion", []):
        if w.lower() in lower_text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中友商平台或站外导流词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "友商/导流红线", "suggestion": "彻底删除"})

    for w in plat_cfg.get("negative_trolling", []):
        if w in text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中拔草/贬低吐槽词「{w}」（SOP 严禁拔草与跨牌拉踩）")
            fixes.append({"location": field_name, "hit": w, "category": "拔草吐槽红线", "suggestion": "改为正面种草适用场景与客观测评"})

    # 5. 封建迷信与红盾补充违禁
    for w in lexicon.get("superstition_and_redshield_extra", []):
        if w.lower() in lower_text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中封建迷信或红盾禁限词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "封建迷信/红盾禁词", "suggestion": "删除或改写为客观寓意/日常设计"})

    # 6. AI 套话拦截
    for w in lexicon.get("ai_cliches", []):
        if w.lower() in lower_text and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中典型 AI 低质套话「{w}」（易判文本低质）")
            fixes.append({"location": field_name, "hit": w, "category": "AI套话", "suggestion": "删去空洞口水话，替换为具体参数、材质触感或真实使用场景"})

    # 7. 跨词连读滑窗扫描（去标点后捕获隐蔽相邻字符）
    compact, idx_map = _build_compact_with_map(text)
    for item in lexicon.get("cross_word_substrings", []):
        sub = item["sub"].lower()
        pos = compact.find(sub)
        while pos != -1:
            orig_start = idx_map[pos]
            orig_end = idx_map[pos + len(sub) - 1] + 1
            raw_slice = text[orig_start:orig_end]
            ctx = _extract_context(text, orig_start, orig_end)
            if (field_name, item["sub"], raw_slice) not in seen_hits:
                seen_hits.add((field_name, item["sub"], raw_slice))
                errors.append(f"[{field_name}] 触发跨词连读/隐蔽敏感词「{item['sub']}」（原文片段：「{ctx}」）")
                fixes.append({
                    "location": field_name,
                    "hit": raw_slice,
                    "category": f"跨词连读({item['sub']})",
                    "suggestion": item["fix_hint"],
                })
            pos = compact.find(sub, pos + 1)

    return errors, warnings, fixes


def _check_spec_copy_and_numbers(
    title: str,
    body: str,
    product_name: str,
    spec_text: str,
    category: str = "",
) -> Tuple[List[str], List[str]]:
    errors: List[str] = []
    warnings: List[str] = []
    if not spec_text.strip():
        return errors, warnings

    # 1. 连续照抄商详片段检测（仅保留中英文数字字符，k=9 滑窗）
    norm_body = re.sub(r"[^\u4e00-\u9fffA-Za-z0-9]", "", body)
    norm_spec = re.sub(r"[^\u4e00-\u9fffA-Za-z0-9]", "", spec_text)
    norm_prod = re.sub(r"[^\u4e00-\u9fffA-Za-z0-9]", "", product_name)

    copied_spans: List[str] = []
    k = 9
    if len(norm_body) >= k and len(norm_spec) >= k:
        spec_chunks = {norm_spec[i:i + k] for i in range(len(norm_spec) - k + 1)}
        i = 0
        while i <= len(norm_body) - k:
            chunk = norm_body[i:i + k]
            if chunk in spec_chunks:
                # 向右延伸最大连续匹配长度
                end = i + k
                while end < len(norm_body) and norm_body[i:end + 1] in norm_spec:
                    end += 1
                span = norm_body[i:end]
                # 若仅是商品品牌型号全称本身，放行；否则拦截
                if span not in norm_prod and len(span) >= k:
                    copied_spans.append(span)
                i = end
            else:
                i += 1

    if copied_spans:
        errors.append(f"正文存在连续照抄商详/参数原文风险片段（共 {len(copied_spans)} 处，易触发机审文本查重驳回）：{copied_spans[:5]}，请完全口语化重写")

    # 2. 正文/标题带单位规格数值与商详交叉核对（防 1.5mm 误写 1.4mm 等数值幻觉）
    combined_copy = f"{title}\n{body}"
    ref_source = f"{product_name}\n{spec_text}".lower()
    is_recipe = "菜谱" in category
    recipe_cooking_units = {"g", "克", "ml", "毫升", "℃", "度"}
    unverified: List[str] = []
    for m in SPEC_VALUE_RE.finditer(combined_copy):
        num_str, unit_str = m.group(1), m.group(2)
        if unit_str in NON_SPEC_UNITS:
            continue
        if is_recipe and unit_str.lower() in recipe_cooking_units:
            continue
        # 服饰鞋靴尺码推荐语境下的身高(cm)/体重(斤)属于穿搭人体参考，非商品规格参数
        sizing_ctx = combined_copy[max(0, m.start() - 10):min(len(combined_copy), m.end() + 14)]
        if unit_str == "斤" and re.search(r"(身高|体重|穿|上身|选|尺码|[XSML]{1,3}码|微胖|偏瘦|cm)", sizing_ctx, re.IGNORECASE):
            continue
        if unit_str.lower() == "cm" and 130 <= float(num_str) <= 215 and re.search(r"(身高|体重|斤|穿|上身|选|尺码|[XSML]{1,3}码)", sizing_ctx, re.IGNORECASE):
            continue
        token = f"{num_str}{unit_str}"
        token_lower = token.lower()
        # 兼容数字与单位间可能有空格，以及 1kg vs 1000g 等常见书写，先直接匹配数字+单位或数字本身
        if token_lower not in ref_source:
            # 再核对纯数字+模糊单位是否出现在参数表
            if not re.search(rf"(?<!\d){re.escape(num_str)}\s*{re.escape(unit_str)}", ref_source, re.IGNORECASE):
                unverified.append(token)

    if unverified:
        errors.append(
            f"检测到未在商品名称/参数中出现的规格数值 {unverified}，严禁编造或错抄参数（如 1.5mm 写成 1.4mm 会直接驳回），"
            "请核实商详原参数或补充进 --spec-text 后重检"
        )

    # 3. 营养/类型互斥关键词交叉校验（如商详明写低脂/无糖，正文误写全脂/含糖）
    conflict_pairs = [("低脂", "全脂"), ("脱脂", "全脂"), ("无糖", "高糖"), ("纯棉", "化纤"), ("真皮", "PU皮")]
    for a, b in conflict_pairs:
        if a in ref_source and b in combined_copy and b not in ref_source:
            errors.append(f"货品属性冲突：参数标明「{a}」，但文案误写为「{b}」，直接判货不对品驳回")
        elif b in ref_source and a in combined_copy and a not in ref_source:
            errors.append(f"货品属性冲突：参数标明「{b}」，但文案误写为「{a}」，直接判货不对品驳回")

    return errors, warnings


TITLE_GENERIC_FLUFF_RE = re.compile(
    r"(?:这件|这款|这个|这双)[\u4e00-\u9fffA-Za-z0-9]{1,8}(?:防风又轻便|透气又舒适|好看又百搭|保暖又轻便|舒适又百搭|百搭又耐看|时尚又百搭)"
)


def _validate_title_rules(title: str, label: str = "标题") -> Tuple[List[str], List[str], int, int]:
    """校验单条标题字数与标点断句硬规则（复用给主标题与 alt_titles）。"""
    errors: List[str] = []
    warnings: List[str] = []
    raw_len = len(title)
    word_len = count_jd_words(title)
    if word_len == 0:
        errors.append(f"{label}为空")
    elif word_len < 12 or word_len > 20:
        errors.append(f"{label}当前 {word_len} 字（原始 {raw_len} 字符），违反 SOP 硬指标（必须控制在 12~20 字，冲优甜区 13~17 字）")

    if re.search(r"[\u4e00-\u9fff]\s+[\u4e00-\u9fff]", title):
        errors.append(f"{label}禁止用空格充当断句（SOP 铁律：空格不算断句，请改为中文标点或｜，或合成通顺单句）")
    elif re.search(r"[\u4e00-\u9fff]\s+[A-Za-z0-9]|[A-Za-z0-9]\s+[\u4e00-\u9fff]", title):
        warnings.append(f"{label}中英文/数字与中文间存在空格，请确认仅作词间间隔而非充当分句断句")

    if re.search(r"[,!?;:|]", title):
        errors.append(f"{label}禁止使用英文半角标点（请替换为全角中文标点 ，！：？ 或全角竖线 ｜）")
    if title.endswith("。"):
        errors.append(f"{label}末尾禁止使用句号「。」")
    if re.search(r"[，！：？｜]{2,}", title):
        warnings.append(f"{label}含连续重复标点，建议精简为单个中文标点或 ｜")
    if word_len >= 16 and not re.search(r"[，！：？｜]", title):
        errors.append(
            f"{label}共 {word_len} 字且无断句标点，严禁 ≥16 字一口气黏连长句；请用中文标点（，/！/：）或 ｜ 拆为两拍双分句，或浓缩至 12～15 字紧凑单句"
        )
    fluff_m = TITLE_GENERIC_FLUFF_RE.search(title)
    if fluff_m:
        errors.append(
            f"{label}命中空泛无锚点套话「{fluff_m.group(0)}」，请补充具体颜色/款型/材质并改为真实日常穿着体感"
        )
    return errors, warnings, word_len, raw_len


NARRATIVE_STYLE_CATEGORY_KEYWORDS = (
    "服饰", "女装", "男装", "童装", "鞋靴", "运动鞋", "跑步鞋", "板鞋", "休闲鞋",
    "箱包", "皮具", "运动服饰", "户外服饰", "户外配饰", "卫衣", "夹克", "风衣",
    "羽绒服", "棉服", "冲锋衣", "长裤", "冷帽", "帽子", "围巾", "手套", "美妆",
    "护肤", "个护", "珠宝", "首饰", "钟表", "眼镜", "床上用品", "居家布艺", "家居饰品",
)

BULLET_ALLOW_CATEGORY_KEYWORDS = (
    "数码", "手机", "电脑", "办公", "外设", "摄影", "家电", "电器",
    "户外照明", "头灯", "手电", "露营灯", "工具", "五金", "菜谱",
    "生鲜", "粮油", "积木", "汽车",
)

STRUCTURED_BULLET_RE = re.compile(r"[·•▪▸]\s*[^\n·•▪▸｜|:：，。！？；]{2,18}[｜|]")
CLICHE_OPENING_RE = re.compile(r"(最怕|最烦|最头疼|实在费劲|太遭罪)")
CLICHE_CLOSING_RE = re.compile(
    r"(都能用|都能穿|都能戴|都能驾驭|都能兼顾|都能hold住|随便搭都好看|日常户外两不误|利落又耐看)[。！？]?$",
    re.IGNORECASE,
)


def _is_narrative_only_category(category: str, product_name: str, slot_index: Any) -> bool:
    try:
        if slot_index is not None and int(slot_index) == 5:
            return False
    except (TypeError, ValueError):
        pass
    joined = f"{category} {product_name}"
    if any(k in joined for k in BULLET_ALLOW_CATEGORY_KEYWORDS):
        return False
    return any(k in joined for k in NARRATIVE_STYLE_CATEGORY_KEYWORDS)


def lint_single_post(payload: Dict[str, Any], lexicon: Dict[str, Any]) -> Dict[str, Any]:
    title = (payload.get("title") or "").strip()
    body = (payload.get("body") or "").strip()
    overlay = (payload.get("overlay") or "").strip()
    product_name = (payload.get("product_name") or "").strip()
    spec_text = (payload.get("spec_text") or "").strip()
    category = (payload.get("category") or "").strip()
    is_apple = bool(payload.get("is_apple")) or any(k in product_name.lower() for k in APPLE_KEYWORDS)

    ref_date_str = payload.get("ref_date") or datetime.date.today().isoformat()
    ref_date = datetime.date.fromisoformat(ref_date_str)

    errors: List[str] = []
    warnings: List[str] = []
    fixes: List[Dict[str, str]] = []

    # 1. 禁做类目拦截
    cat_err = _check_forbidden_category(category, product_name, lexicon)
    if cat_err:
        errors.append(cat_err)

    biz_mode = str(payload.get("biz_mode") or "").strip()
    audio_mode = str(payload.get("audio_mode") or "").strip()
    remux_relaxed_length = bool(payload.get("remux_relaxed_length"))

    # 2. 标题硬规则校验（12~20 字；空格不算断句；禁半角标点与句尾句号）
    t_errs, t_warns, title_len, title_raw_len = _validate_title_rules(title, "标题")
    if remux_relaxed_length and title:
        # 5秒无口播重混手工改题时允许8~20字短标题，仅拦截超20字或标点/空格违规
        for err_msg in t_errs:
            if "必须控制在 12~20 字" in err_msg and 6 <= title_len < 12:
                warnings.append(err_msg)
            else:
                errors.append(err_msg)
    else:
        errors.extend(t_errs)
    warnings.extend(t_warns)

    # 3. 正文 / 口播硬规则校验（80~250 字；15 秒口播 40~68 字；无口播跳过正文下限；必带中文标点；隐私防泄漏）
    body_effective_len = count_jd_words(body)
    body_raw_len = len(body)
    if biz_mode == "video_15s":
        if audio_mode != "ambient_bgm":
            if body_effective_len == 0:
                errors.append("口播台词为空（开启口播模式时严禁有画无声）")
            else:
                if body_effective_len < 40:
                    errors.append(f"口播有效字数仅 {body_effective_len} 字，低于 15 秒视频下限 40 字（推荐 52~62 字）")
                elif body_effective_len > 68:
                    errors.append(f"口播有效字数达 {body_effective_len} 字，超出 15 秒口播上限 68 字（易致 15s 末尾截断，请精简至 52~62 字）")
                if not re.search(r"[，。！？、；：]", body):
                    errors.append("口播台词未加标准中文标点符号（易影响断句与字幕生成）")
    elif body_effective_len == 0:
        errors.append("正文为空（SOP 严禁有图无文）")
    else:
        if body_effective_len < 80:
            errors.append(f"正文有效字数仅 {body_effective_len} 字，低于 SOP 下限 80 字（黄金甜区 110~210 字）")
        elif body_effective_len > 250:
            errors.append(f"正文有效字数达 {body_effective_len} 字，超出 SOP 上限 250 字，请精简冗余修饰")
        if not re.search(r"[，。！？、；：]", body):
            errors.append("正文未加标准中文标点符号（审核直接判低质）")
        elif re.search(r"[\u4e00-\u9fff]{40,}", body):
            warnings.append("正文存在连续 40 字以上未断句片段，易影响可读性与质检评分")

    # 排除 12 位以上京东 SKU ID 后检测 11 位手机号
    body_no_sku = re.sub(r"\d{12,}", "", f"{title}\n{body}\n{overlay}")
    if re.search(r"(?<!\d)1[3-9]\d{9}(?!\d)", body_no_sku):
        errors.append("检测到疑似 11 位手机号码，严禁在种草图文留存任何个人联系方式")

    # 4. 8层违禁词与跨词连读扫描
    for fname, ftext in (("标题", title), ("正文", body), ("花字", overlay)):
        e, w, f = _scan_lexicon_on_field(fname, ftext, category, lexicon)
        errors.extend(e)
        warnings.extend(w)
        fixes.extend(f)

    # 5. 时效节日与反季校验
    combined = f"{title}\n{body}\n{overlay}"
    errors.extend(_check_festival_window(combined, ref_date, lexicon.get("festival_windows", {})))
    season_errs, season_warns = _check_anti_season(combined, spec_text, ref_date)
    errors.extend(season_errs)
    warnings.extend(season_warns)

    # 6. 专项类目必填与品牌专条
    if is_apple:
        lower_comb = combined.lower()
        hit_brands = [b for b in COMPETITOR_TECH_BRANDS if b in lower_comb]
        if hit_brands:
            errors.append(f"违反 Apple 六禁令：严禁出现他牌同框或跨品牌对比（检测到他牌词 {hit_brands}）")
        for pred in ("未发布", "新品预测", "网传配置", "概念图", "爆料参数"):
            if pred in combined:
                errors.append(f"违反 Apple 六禁令：禁止发布未发新品预测信息（「{pred}」）")

    if "摄影" in category:
        if not re.search(r"(f/\d+(?:\.\d+)?|F\d+(?:\.\d+)?|光圈)", combined):
            errors.append("3C 摄影类目强制要求：正文或花字必须标明器材型号与光圈参数（如 Sony SEL2860、f/2.8）")

    if "菜谱" in category:
        has_measure = bool(re.search(r"\d+\s*(g|克|kg|ml|毫升|勺|分钟|min|小时|℃|度)", body, re.IGNORECASE))
        has_steps = len(re.findall(r"[1-4①②③④、.]|第一步|第二步|第三步|第四步|备菜|下锅|出锅|装盘", body)) >= 2
        if not has_measure or not has_steps:
            errors.append("商超菜谱类目强制要求：正文必须写清原材料→备菜→烹饪→成品 4 步结构及明确配料分量与烹饪时长")

    # 7. 防抄商详长片段 + 参数数值防幻觉核验
    sp_errs, sp_warns = _check_spec_copy_and_numbers(title, body, product_name, spec_text, category)
    errors.extend(sp_errs)
    warnings.extend(sp_warns)

    # 8. 按品类自适应正文结构 & 反八股开头结尾门禁
    if body_effective_len > 0:
        slot_index = payload.get("slot_index")
        if _is_narrative_only_category(category, product_name, slot_index):
            if len(STRUCTURED_BULLET_RE.findall(body)) >= 2:
                errors.append(
                    "[正文] 穿搭/配饰/美妆日常类目禁止使用「· 小标题｜」说明书式分点，请改用 2～3 个自然口语短段落（每段首行缩进2字符、段间不空行），把画面穿搭与材质细节自然揉进句子"
                )
        first_sentence = re.split(r"[。！？\n]", body, maxsplit=1)[0].strip()
        if first_sentence and len(first_sentence) <= 28:
            om = CLICHE_OPENING_RE.search(first_sentence)
            if om:
                errors.append(
                    f"[正文] 开头落入「{om.group(1)}…」苦情痛点八股模板，请直接从画面实景、当日穿搭或上手第一体感自然切入"
                )
        cm = CLICHE_CLOSING_RE.search(body)
        if cm:
            errors.append(
                f"[正文] 结尾落入「{cm.group(1)}」空泛口号，请改为真实穿后感、搭配效果或自然留用感受收尾"
            )

    status = "FAIL" if errors else ("WARN" if warnings else "PASS")
    return {
        "status": status,
        "title_length": title_len,
        "title_raw_length": title_raw_len,
        "body_effective_length": body_effective_len,
        "body_raw_length": body_raw_len,
        "is_apple_detected": is_apple,
        "errors": errors,
        "warnings": warnings,
        "fixes": fixes,
    }


def _extract_anchor_fields(anchor: Any) -> Tuple[str, str, str]:
    """从结构化或纯文本 sku_fact_anchor 中抽取 (product_name, spec_text, category)。"""
    if isinstance(anchor, dict):
        prod = str(
            anchor.get("sku_name")
            or anchor.get("product_name")
            or anchor.get("collected_title")
            or anchor.get("title")
            or ""
        ).strip()
        cats = [
            str(anchor.get(k) or "").strip()
            for k in ("cat_l1", "cat_l2", "cat_l3", "category")
            if str(anchor.get(k) or "").strip()
        ]
        # 去重保持顺序
        seen_c: List[str] = []
        for c in cats:
            if c not in seen_c:
                seen_c.append(c)
        cat = "/".join(seen_c)

        parts: List[str] = []
        for k in ("collected_title", "brand", "shop_name", "spec_text"):
            v = str(anchor.get(k) or "").strip()
            if v:
                parts.append(f"{k}: {v}")
        props = anchor.get("props")
        if isinstance(props, dict):
            for pk, pv in props.items():
                pks = str(pk).strip()
                pvs = str(pv).strip()
                if pks and pvs:
                    parts.append(f"{pks}: {pvs}")
        elif isinstance(props, list):
            for item in props:
                s = str(item).strip()
                if s:
                    parts.append(s)
        return prod, "\n".join(parts), cat

    if isinstance(anchor, str) and anchor.strip():
        text = anchor.strip()
        prod = ""
        cat = ""
        for line in text.splitlines():
            ls = line.strip()
            if ls.startswith("分配表名称：") and not prod:
                prod = ls.split("：", 1)[1].strip()
            elif ls.startswith("商详采集标题：") and not prod:
                prod = ls.split("：", 1)[1].strip()
            elif ls.startswith("商品名称：") and not prod:
                prod = ls.split("：", 1)[1].strip()
            elif ls.startswith("三级分类：") and not cat:
                cat = ls.split("：", 1)[1].strip()
            elif ls.startswith("商品类目：") and not cat:
                cat = ls.split("：", 1)[1].strip()
        return prod, text, cat

    return "", "", ""


def _normalize_pipeline_payload(raw: Dict[str, Any]) -> Dict[str, Any]:
    """将全自动流水线 JSON 契约或单篇 JSON 统一归一化为质检输入结构。"""
    anchor_prod, anchor_spec, anchor_cat = _extract_anchor_fields(raw.get("sku_fact_anchor"))

    product_name = str(raw.get("product_name") or "").strip() or anchor_prod
    category = str(raw.get("category") or "").strip() or anchor_cat
    raw_spec = str(raw.get("spec_text") or "").strip()
    if raw_spec and anchor_spec and raw_spec not in anchor_spec:
        spec_text = f"{anchor_spec}\n{raw_spec}"
    else:
        spec_text = raw_spec or anchor_spec

    biz_mode = str(raw.get("biz_mode") or "").strip()
    audio_mode = str(raw.get("audio_mode") or "").strip()
    body_val = raw.get("body_text") if raw.get("body_text") is not None else raw.get("body")
    if body_val is None and biz_mode == "video_15s":
        body_val = raw.get("voiceover_text")
    body = str(body_val or "").strip()

    overlay_headline = str(raw.get("overlay_headline") or "").strip()
    raw_tags = raw.get("overlay_tags")
    overlay_tags: List[str] = []
    if isinstance(raw_tags, list):
        overlay_tags = [str(t).strip() for t in raw_tags if str(t).strip()]
    elif isinstance(raw_tags, str) and raw_tags.strip():
        overlay_tags = [t.strip() for t in re.split(r"[,，|｜]", raw_tags) if t.strip()]

    overlay = str(raw.get("overlay") or "").strip()
    if not overlay:
        parts = ([overlay_headline] if overlay_headline else []) + overlay_tags
        overlay = "｜".join(parts)

    raw_alts = raw.get("alt_titles")
    alt_titles: List[str] = []
    if isinstance(raw_alts, list):
        alt_titles = [str(t).strip() for t in raw_alts if str(t).strip()]

    raw_siblings = raw.get("sibling_posts")
    sibling_posts: List[Dict[str, Any]] = []
    if isinstance(raw_siblings, list):
        for sib in raw_siblings:
            if not isinstance(sib, dict):
                continue
            stitle = str(sib.get("title") or "").strip()
            sbody = str(sib.get("body_text") or sib.get("body") or sib.get("body_opening") or "").strip()
            if stitle or sbody:
                sibling_posts.append({
                    "slot_index": sib.get("slot_index"),
                    "title": stitle,
                    "body_text": sbody,
                })

    return {
        "biz_mode": biz_mode,
        "audio_mode": audio_mode,
        "remux_relaxed_length": bool(raw.get("remux_relaxed_length")),
        "title": str(raw.get("title") or "").strip(),
        "alt_titles": alt_titles,
        "body": body,
        "overlay": overlay,
        "overlay_headline": overlay_headline,
        "overlay_tags": overlay_tags,
        "product_name": product_name,
        "spec_text": spec_text,
        "category": category,
        "is_apple": bool(raw.get("is_apple")),
        "ref_date": raw.get("ref_date"),
        "multiview_meta": raw.get("multiview_meta") if isinstance(raw.get("multiview_meta"), dict) else {},
        "cropped_4_images": raw.get("cropped_4_images") if isinstance(raw.get("cropped_4_images"), list) else [],
        "slot_index": raw.get("slot_index"),
        "archetype": str(raw.get("archetype") or "").strip(),
        "sibling_posts": sibling_posts,
    }


def _check_missing_view_hallucinations(
    fields: List[Tuple[str, str]],
    multiview_meta: Dict[str, Any],
) -> Tuple[List[str], List[Dict[str, str]]]:
    """缺视角禁写锁：当 has_back=false 时，拦截编造后背印花/背部剪裁/后贴袋等未实证卖点。"""
    errors: List[str] = []
    fixes: List[Dict[str, str]] = []
    if not multiview_meta or "has_back" not in multiview_meta:
        return errors, fixes
    raw_has_back = multiview_meta.get("has_back")
    has_back = raw_has_back if isinstance(raw_has_back, bool) else str(raw_has_back).strip().lower() == "true"
    if has_back:
        return errors, fixes

    seen = set()
    for fname, text in fields:
        if not text:
            continue
        for m in BACK_FABRICATION_RE.finditer(text):
            hit = m.group(0)
            if (fname, hit) in seen:
                continue
            seen.add((fname, hit))
            errors.append(f"[{fname}] 违反「缺视角禁写锁」：当前商品无背面实证（has_back=false），严禁编造背面卖点「{hit}」")
            fixes.append({
                "location": fname,
                "hit": hit,
                "category": "缺视角禁写锁",
                "suggestion": "删除背面细节描写，改为围绕已实证的正面/侧面外观、面料触感与规格参数改写",
            })
    return errors, fixes


def _build_auto_fix_prompt(report: Dict[str, Any], norm: Dict[str, Any]) -> str:
    """当存在 ERROR 时生成可直接喂给文案模型自愈的中文指令；无错误时返回空串。"""
    errors = report.get("errors") or []
    if not errors:
        return ""

    lines: List[str] = [
        "【京东种草文案机检未通过，请严格按以下错误清单定向改写并保持纯 JSON 输出】",
        f"- 字数与节奏现状：标题当前 {report.get('title_length', 0)} 字（硬要求 12~20 字；12~15 字单句或 16~20 字必用中文标点/｜双分句，禁空泛套话）；正文当前 {report.get('body_effective_length', 0)} 字（硬要求 80~250 字，冲优甜区 125~180 字）。",
        "- 待修复错误（必须全部清零）：",
    ]
    for idx, err in enumerate(errors, start=1):
        lines.append(f"  {idx}. {err}")

    fixes = report.get("fixes") or []
    if fixes:
        lines.append("- 命中词精准替换建议：")
        for fx in fixes:
            lines.append(
                f"  * [{fx.get('location', '')}] 「{fx.get('hit', '')}」（{fx.get('category', '')}）→ {fx.get('suggestion', '')}"
            )

    if norm.get("multiview_meta", {}).get("has_back") is False:
        lines.append("- 缺视角约束：当前 has_back=false，严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写。")

    lines.append(
        "- 输出要求：仅输出合法 JSON，保留字段 {\"title\", \"alt_titles\", \"body_text\", \"overlay_headline\", \"overlay_tags\"}，严禁使用 AI 套话与英文半角标点。"
    )
    return "\n".join(lines)


def _char_ngrams(text: str, n: int) -> set:
    clean = re.sub(r"[^\u4e00-\u9fffA-Za-z0-9]", "", text.lower())
    if len(clean) < n:
        return {clean} if clean else set()
    return {clean[i:i + n] for i in range(len(clean) - n + 1)}


def _jaccard(a: set, b: set) -> float:
    if not a or not b:
        return 0.0
    return len(a & b) / len(a | b)


def _clean_alnum_zh(text: str) -> str:
    return re.sub(r"[^\u4e00-\u9fffA-Za-z0-9]", "", (text or "").lower())


def _extract_first_sentence(body: str) -> str:
    cleaned = (body or "").strip()
    if not cleaned:
        return ""
    parts = re.split(r"[。！？\n]+", cleaned, maxsplit=1)
    return (parts[0] or "").strip()


def _check_sibling_post_uniqueness(
    title: str,
    body: str,
    sibling_posts: List[Dict[str, Any]],
) -> Tuple[List[str], List[str], List[Dict[str, str]]]:
    """第 9 层同 SKU 多篇防雷同校对：拦截与兄弟槽位前 5 字同前缀、标题高相似度及正文首句撞车。"""
    errors: List[str] = []
    warnings: List[str] = []
    fixes: List[Dict[str, str]] = []
    if not sibling_posts:
        return errors, warnings, fixes

    cur_clean_title = _clean_alnum_zh(title)
    cur_t2 = _char_ngrams(title, 2)
    cur_open = _extract_first_sentence(body)
    cur_o3 = _char_ngrams(cur_open, 3)

    for sib in sibling_posts:
        sib_slot = sib.get("slot_index") or "?"
        sib_title = str(sib.get("title") or "").strip()
        sib_body = str(sib.get("body_text") or "").strip()

        if sib_title and cur_clean_title:
            sib_clean_title = _clean_alnum_zh(sib_title)
            if len(cur_clean_title) >= 5 and len(sib_clean_title) >= 5 and cur_clean_title[:5] == sib_clean_title[:5]:
                errors.append(
                    f"[标题同品撞车] 与本品槽位 #{sib_slot} 标题「{sib_title}」前 5 字完全相同，严禁多篇共用同一『品牌+品名』前缀起头"
                )
                fixes.append({
                    "location": "标题",
                    "hit": title[:12],
                    "category": "同品标题前5字撞车",
                    "suggestion": "必须换用完全不同的开头词，改从【当季场景痛点 / 穿搭色彩反差 / 实测面料手感 / 真实穿着动作 / 身型尺码实测】切入起头",
                })
            else:
                t_sim = _jaccard(cur_t2, _char_ngrams(sib_title, 2))
                if t_sim > 0.45:
                    errors.append(
                        f"[标题角度雷同] 与本品槽位 #{sib_slot} 标题「{sib_title}」2-gram 相似度达 {t_sim:.2f}（>0.45），请更换切入句式与侧重卖点"
                    )
                    fixes.append({
                        "location": "标题",
                        "hit": title,
                        "category": "同品标题高相似度",
                        "suggestion": "改写标题句式与主推卖点，避免与已生成槽位复述相同形容词",
                    })

        sib_open = _extract_first_sentence(sib_body)
        if sib_open and cur_open:
            o_sim = _jaccard(cur_o3, _char_ngrams(sib_open, 3))
            if o_sim > 0.50:
                errors.append(
                    f"[正文首句撞车] 首句与本品槽位 #{sib_slot} 首句「{sib_open}」3-gram 相似度达 {o_sim:.2f}（>0.50），必须重写第一句切入视角"
                )
                fixes.append({
                    "location": "正文首句",
                    "hit": cur_open[:24],
                    "category": "同品正文首句撞车",
                    "suggestion": "首段首句改从当前 4 张成图的实景光线、站姿互动或核心细节差异自然起笔",
                })
            elif o_sim > 0.35:
                warnings.append(
                    f"[正文首句偏近] 首句与槽位 #{sib_slot} 首句 3-gram 相似度 {o_sim:.2f}（>0.35），建议进一步拉开叙事切入角度"
                )

    return errors, warnings, fixes


def lint_pipeline_json(raw: Dict[str, Any], lexicon: Dict[str, Any]) -> Dict[str, Any]:
    """执行全自动流水线单篇 JSON 质检（含 alt_titles、花字、缺视角锁与 auto_fix_prompt）。"""
    norm = _normalize_pipeline_payload(raw)
    report = lint_single_post(norm, lexicon)

    errors: List[str] = list(report["errors"])
    warnings: List[str] = list(report["warnings"])
    fixes: List[Dict[str, str]] = list(report["fixes"])

    # 校验 alt_titles（长度、断句标点与违禁词）
    for idx, alt in enumerate(norm.get("alt_titles", []), start=1):
        label = f"备选标题{idx}"
        ae, aw, _, _ = _validate_title_rules(alt, label)
        errors.extend(ae)
        warnings.extend(aw)
        le, lw, lf = _scan_lexicon_on_field(label, alt, norm["category"], lexicon)
        errors.extend(le)
        warnings.extend(lw)
        fixes.extend(lf)

    # 校验花字主标题推荐字数
    headline = norm.get("overlay_headline", "")
    if headline:
        hl_len = count_jd_words(headline)
        if hl_len > 12:
            warnings.append(f"封面主花字「{headline}」当前 {hl_len} 字，建议控制在 6~12 字以内以防安全区截断")

    # 缺视角禁写锁（has_back=false）
    mv_fields = [("标题", norm["title"]), ("正文", norm["body"]), ("花字", norm["overlay"])]
    for idx, alt in enumerate(norm.get("alt_titles", []), start=1):
        mv_fields.append((f"备选标题{idx}", alt))
    mv_errs, mv_fixes = _check_missing_view_hallucinations(mv_fields, norm["multiview_meta"])
    errors.extend(mv_errs)
    fixes.extend(mv_fixes)

    # 第 9 层：同 SKU 兄弟槽位防撞车校验
    sib_errs, sib_warns, sib_fixes = _check_sibling_post_uniqueness(
        norm["title"], norm["body"], norm.get("sibling_posts", [])
    )
    errors.extend(sib_errs)
    warnings.extend(sib_warns)
    fixes.extend(sib_fixes)

    report["errors"] = errors
    report["warnings"] = warnings
    report["fixes"] = fixes
    report["status"] = "FAIL" if errors else ("WARN" if warnings else "PASS")
    report["passed"] = len(errors) == 0
    report["has_errors"] = len(errors) > 0
    report["has_warnings"] = len(warnings) > 0
    report["auto_fix_prompt"] = _build_auto_fix_prompt(report, norm)
    if norm.get("slot_index") is not None:
        report["slot_index"] = norm["slot_index"]
    if norm.get("archetype"):
        report["archetype"] = norm["archetype"]
    if norm.get("multiview_meta"):
        report["has_back"] = norm["multiview_meta"].get("has_back")
    return report


def cmd_lint(args: argparse.Namespace) -> int:
    lexicon = load_lexicon()
    if args.json_file:
        payload = json.loads(Path(args.json_file).expanduser().resolve().read_text(encoding="utf-8"))
    else:
        payload = {
            "title": args.title,
            "body": args.body,
            "overlay": args.overlay,
            "product_name": args.product_name,
            "spec_text": args.spec_text,
            "category": args.category,
            "is_apple": args.is_apple,
            "ref_date": args.ref_date,
        }
    report = lint_single_post(payload, lexicon)
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 2 if report["errors"] else 0


def cmd_lint_json(args: argparse.Namespace) -> int:
    lexicon = load_lexicon()
    if args.json_file:
        raw_text = Path(args.json_file).expanduser().resolve().read_text(encoding="utf-8")
    elif args.json_stdin or not sys.stdin.isatty():
        raw_text = sys.stdin.read()
    else:
        print(json.dumps({"status": "FAIL", "passed": False, "errors": ["请传入 --json-stdin 或 --json-file"]}, ensure_ascii=False, indent=2))
        return 2

    try:
        payload = json.loads(raw_text)
    except Exception as exc:
        err_msg = f"输入 JSON 解析失败: {exc}"
        print(json.dumps({
            "status": "FAIL",
            "passed": False,
            "has_errors": True,
            "errors": [err_msg],
            "warnings": [],
            "fixes": [],
            "auto_fix_prompt": f"请修复 JSON 语法错误并仅输出合法 JSON：{exc}",
        }, ensure_ascii=False, indent=2))
        return 2

    if not isinstance(payload, dict):
        err_msg = "输入 JSON 顶层必须是对象（JSON Object）"
        print(json.dumps({
            "status": "FAIL",
            "passed": False,
            "has_errors": True,
            "errors": [err_msg],
            "warnings": [],
            "fixes": [],
            "auto_fix_prompt": "请输出单个 JSON 对象而非数组或标量。",
        }, ensure_ascii=False, indent=2))
        return 2

    report = lint_pipeline_json(payload, lexicon)
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 2 if report["errors"] else 0


# ==============================================================================
# 3. 同 SKU 多篇（最多 5 篇）批量质检与防雷同校验
# ==============================================================================


def cmd_batch_lint(args: argparse.Namespace) -> int:
    lexicon = load_lexicon()
    data = json.loads(Path(args.json_file).expanduser().resolve().read_text(encoding="utf-8"))
    posts = data.get("posts", [])
    shared_meta = {
        "product_name": data.get("product_name", ""),
        "spec_text": data.get("spec_text", ""),
        "category": data.get("category", ""),
        "is_apple": data.get("is_apple", False),
        "ref_date": data.get("ref_date"),
    }

    batch_errors: List[str] = []
    batch_warnings: List[str] = []

    if len(posts) == 0:
        batch_errors.append("posts 数组为空")
    elif len(posts) > 5:
        batch_errors.append(f"同 SKU 提报共 {len(posts)} 篇，超出 SOP 红线上限（1 个 SKU 最多生成 5 篇内容）")

    item_reports: List[Dict[str, Any]] = []
    seen_dirs: Dict[str, int] = {}

    for idx, p in enumerate(posts, start=1):
        merged = dict(shared_meta)
        merged.update({k: v for k, v in p.items() if v is not None})
        rep = lint_single_post(merged, lexicon)
        rep["post_index"] = idx
        rep["direction"] = p.get("direction", "")
        item_reports.append(rep)

        d_name = (p.get("direction") or "").strip()
        if d_name:
            if d_name in seen_dirs:
                batch_errors.append(f"第 {seen_dirs[d_name]} 篇与第 {idx} 篇创作方向重复（「{d_name}」），SOP 严禁同 SKU 方向雷同")
            seen_dirs[d_name] = idx

    # 两两标题 2-gram 与正文 3-gram 相似度检查
    for i in range(len(posts)):
        for j in range(i + 1, len(posts)):
            t_sim = _jaccard(_char_ngrams(posts[i].get("title", ""), 2), _char_ngrams(posts[j].get("title", ""), 2))
            b_sim = _jaccard(_char_ngrams(posts[i].get("body", ""), 3), _char_ngrams(posts[j].get("body", ""), 3))
            if t_sim > 0.45:
                batch_errors.append(f"第 {i+1} 篇与第 {j+1} 篇标题 2-gram 相似度高达 {t_sim:.2f}（>0.45），角度过于接近")
            if b_sim > 0.25:
                batch_errors.append(f"第 {i+1} 篇与第 {j+1} 篇正文 3-gram 相似度高达 {b_sim:.2f}（>0.25），同 SKU 雷同易降优质率")
            elif b_sim > 0.16:
                batch_warnings.append(f"第 {i+1} 篇与第 {j+1} 篇正文 3-gram 相似度为 {b_sim:.2f}，建议进一步拉开切入场景与细节维度")

    has_item_err = any(bool(r["errors"]) for r in item_reports)
    has_err = bool(batch_errors) or has_item_err
    has_warn = bool(batch_warnings) or any(bool(r["warnings"]) for r in item_reports)
    status = "FAIL" if has_err else ("WARN" if has_warn else "PASS")

    out = {
        "status": status,
        "post_count": len(posts),
        "batch_errors": batch_errors,
        "batch_warnings": batch_warnings,
        "post_reports": item_reports,
    }
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 2 if has_err else 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="京东商品种草图文标题/文案/组图合规质检工具")
    sub = parser.add_subparsers(dest="command", required=True)

    p_img = sub.add_parser("inspect-images", help="检查生成后组图数量、3:4画幅与1440x1920分辨率")
    p_img.add_argument("--dir", default=None, help="图片目录路径")
    p_img.add_argument("--images", nargs="*", default=None, help="指定图片路径列表")
    p_img.set_defaults(func=cmd_inspect_images)

    p_lint = sub.add_parser("lint", help="校验单篇标题、正文、花字与商详参数合规性")
    p_lint.add_argument("--title", default="", help="标题文本")
    p_lint.add_argument("--body", default="", help="正文文案")
    p_lint.add_argument("--overlay", default="", help="图片安全区花字文本")
    p_lint.add_argument("--product-name", default="", help="商品名称（SKU标题）")
    p_lint.add_argument("--spec-text", default="", help="商品信息参数/商详规格文本")
    p_lint.add_argument("--category", default="", help="商品类目（如 女装/3C摄影/商超菜谱/宠物食品）")
    p_lint.add_argument("--is-apple", action="store_true", help="是否为 Apple 品牌商品")
    p_lint.add_argument("--ref-date", default=None, help="时效检查参考日期 YYYY-MM-DD（默认今日）")
    p_lint.add_argument("--json-file", default=None, help="从 JSON 文件读取上述完整字段")
    p_lint.set_defaults(func=cmd_lint)

    p_lint_json = sub.add_parser("lint-json", help="流水线 JSON 质检（支持 --json-stdin，输出含 auto_fix_prompt）")
    p_lint_json.add_argument("--json-stdin", action="store_true", help="从标准输入读取单篇 JSON 数据")
    p_lint_json.add_argument("--json-file", default=None, help="可选：从 JSON 文件读取单篇 JSON 数据")
    p_lint_json.set_defaults(func=cmd_lint_json)

    p_batch = sub.add_parser("batch-lint", help="校验同 SKU 多篇（最多5篇）文案合规与防雷同")
    p_batch.add_argument("--json-file", required=True, help="包含 posts 数组的批量 JSON 文件")
    p_batch.set_defaults(func=cmd_batch_lint)

    return parser


def main() -> None:
    parser = build_parser()
    args = parser.parse_args()
    rc = args.func(args)
    sys.exit(rc)


if __name__ == "__main__":
    main()
