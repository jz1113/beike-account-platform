#!/usr/bin/env python3
# /// script
# requires-python = ">=3.9"
# dependencies = []
# ///
"""
京东商品种草图文标题、文案与组图规格合规质检工具（零第三方依赖，兼容 Python 3.9+）。

支持四大子命令：
  1. inspect-images : 检验生成后组图数量（3~20张）、3:4画幅比例与 1440x1920 分辨率。
  2. lint           : 对单篇标题、正文、花字与商详参数执行 9 层SOP红线质检。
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
NON_SPEC_UNITS = ("步", "天", "周", "个月", "年", "岁", "小时", "分钟", "min", "秒", "次", "套", "件", "双", "条", "块", "颗", "粒", "片", "张", "人", "个", "瓶", "袋", "盒", "罐", "支")
SPEC_VALUE_RE = re.compile(
    r"(?<!\d)(\d+(?:\.\d+)?)\s*(mm|cm|m|ml|mL|l|L|g|克|kg|千克|斤|mAh|mah|W|w|Hz|hz|nits|尼特|%|℃|度|寸|英寸|GB|TB|MB|K|k|dpi|DPI|mPa|Pa|dB|流明|lm|目|支装)(?![A-Za-z])",
    re.IGNORECASE,
)
BACK_FABRICATION_RE = re.compile(
    r"(后背(?:大?印花|图案|大字母|字母|刺绣|贴布|拼接|剪裁|设计|反光条|Logo|LOGO|logo|标)|"
    r"背面(?:印花|图案|大字|字母|刺绣|贴布|拼接|剪裁|设计|反光条|Logo|LOGO|logo|标|结构|口袋)|"
    r"背部(?:印花|图案|大字|字母|刺绣|拼接|剪裁|Logo|LOGO|logo)|"
    r"背后(?:印花|图案|贴袋|口袋)|后贴袋|后幅印花|后片印花)",
    re.IGNORECASE,
)
SIDE_FABRICATION_RE = re.compile(
    r"(侧缝拼色条|侧边大贴袋|侧面大口袋|侧袖臂章|侧面反光条|侧腰拉链兜|裤侧大口袋|侧面拼接印花)",
    re.IGNORECASE,
)
PLAIN_LOGO_FABRICATION_RE = re.compile(
    r"((?:胸口|左胸|右胸|前胸|袖口|胸前|正面)[\u4e00-\u9fff]{0,4}?(?:刺绣标|字母标|文字标|反光标|小标|徽章|刺绣|Logo|logo|LOGO|大?字母|大?印花)|"
    r"(?:精致|立体|反光|刺绣|白色|黑色|红色|金色)(?:小标|胸标|刺绣标|字母标|Logo|logo|LOGO))"
)
NEGATION_PREFIX_RE = re.compile(r"(?:无|没|没有|不带|不含|零|未见|去掉)$")
_LEXICON_TERM_REGEX_CACHE: Dict[str, re.Pattern] = {}


def _contains_lexicon_term(lower_text: str, term: str) -> bool:
    """带 ASCII 字母/数字边界保护的词库命中检查，避免 'SM' 误杀 'Osmo/Smart/SML'、'vx' 误杀型号。"""
    t = (term or "").strip().lower()
    if not t:
        return False
    left_ascii = t[0].isascii() and t[0].isalnum()
    right_ascii = t[-1].isascii() and t[-1].isalnum()
    if not left_ascii and not right_ascii:
        return t in lower_text
    pat_obj = _LEXICON_TERM_REGEX_CACHE.get(t)
    if pat_obj is None:
        pat = re.escape(t)
        if left_ascii:
            pat = r"(?<![a-z0-9])" + pat
        if right_ascii:
            pat = pat + r"(?![a-z0-9])"
        pat_obj = re.compile(pat)
        _LEXICON_TERM_REGEX_CACHE[t] = pat_obj
    return bool(pat_obj.search(lower_text))


def _parse_ref_date(raw_val: Any) -> datetime.date:
    s = str(raw_val or "").strip()
    if s:
        cand = s.replace("/", "-")[:10]
        try:
            return datetime.date.fromisoformat(cand)
        except ValueError:
            pass
    return datetime.date.today()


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
            errors.append(f"{p.name}: 尺寸 {w}x{h} 低于 1080P 清晰度门槛（1080x1440），需超分或等比放大至 1440x1920")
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
    safe_compounds = sorted(lexicon.get("safe_category_compounds", []), key=len, reverse=True)
    cleaned_cat = category or ""
    cleaned_prod = product_name or ""
    for safe in safe_compounds:
        cleaned_cat = cleaned_cat.replace(safe, "")
        cleaned_prod = cleaned_prod.replace(safe, "")

    is_appliance_or_cleaning = any(
        k in f"{category} {product_name}"
        for k in ("家用电器", "洗衣机", "家庭清洁", "居家日用", "收纳", "洗护", "清洗剂", "洗衣液", "烘干机", "消毒机")
    ) and not any(k in (category or "") for k in ("服饰内衣", "内衣", "文胸", "内裤"))

    cleaned_combined = f"{cleaned_cat} {cleaned_prod}"
    for kw in lexicon.get("forbidden_categories_keywords", []):
        if is_appliance_or_cleaning and kw in ("内衣", "内裤") and kw.lower() not in cleaned_cat.lower():
            continue
        if _contains_lexicon_term(cleaned_combined.lower(), kw):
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
        if _contains_lexicon_term(lower_text, trap) and (field_name, trap) not in seen_hits:
            seen_hits.add((field_name, trap))
            errors.append(f"[{field_name}] 命中SOP高危敏感/误伤词「{trap}」")
            fixes.append({"location": field_name, "hit": trap, "category": "SOP高频误伤", "suggestion": repl})

    # 2. 广告法极限词（含单字“最”安全白名单检查）
    ad_cfg = lexicon.get("ad_law_absolutes", {})
    ad_repls = ad_cfg.get("replacements", {})
    for word in ad_cfg.get("words", []):
        if _contains_lexicon_term(lower_text, word) and (field_name, word) not in seen_hits:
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
        if is_pet and any(wl in w for wl in pet_wl):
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
        if _contains_lexicon_term(lower_text, w) and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中友商平台或站外导流词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "友商/导流红线", "suggestion": "彻底删除"})

    for w in plat_cfg.get("negative_trolling", []):
        if _contains_lexicon_term(lower_text, w) and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中拔草/贬低吐槽词「{w}」（SOP 严禁拔草与跨牌拉踩）")
            fixes.append({"location": field_name, "hit": w, "category": "拔草吐槽红线", "suggestion": "改为正面种草适用场景与客观测评"})

    # 5. 封建迷信与红盾补充违禁
    for w in lexicon.get("superstition_and_redshield_extra", []):
        if _contains_lexicon_term(lower_text, w) and (field_name, w) not in seen_hits:
            seen_hits.add((field_name, w))
            errors.append(f"[{field_name}] 命中封建迷信或红盾禁限词「{w}」")
            fixes.append({"location": field_name, "hit": w, "category": "封建迷信/红盾禁词", "suggestion": "删除或改写为客观寓意/日常设计"})

    # 6. AI 套话拦截
    for w in lexicon.get("ai_cliches", []):
        if _contains_lexicon_term(lower_text, w) and (field_name, w) not in seen_hits:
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


_UNIT_CANONICAL: Dict[str, Tuple[str, float]] = {
    "mg": ("weight", 0.001),
    "g": ("weight", 1.0),
    "克": ("weight", 1.0),
    "kg": ("weight", 1000.0),
    "千克": ("weight", 1000.0),
    "斤": ("weight", 500.0),
    "ml": ("volume", 1.0),
    "毫升": ("volume", 1.0),
    "l": ("volume", 1000.0),
    "升": ("volume", 1000.0),
    "mm": ("length", 1.0),
    "毫米": ("length", 1.0),
    "cm": ("length", 10.0),
    "厘米": ("length", 10.0),
    "m": ("length", 1000.0),
    "米": ("length", 1000.0),
    "寸": ("inch", 1.0),
    "英寸": ("inch", 1.0),
    "℃": ("temp", 1.0),
    "度": ("temp", 1.0),
    "摄氏度": ("temp", 1.0),
    "nits": ("nit", 1.0),
    "尼特": ("nit", 1.0),
    "lm": ("lumen", 1.0),
    "流明": ("lumen", 1.0),
    "w": ("watt", 1.0),
    "瓦": ("watt", 1.0),
    "mah": ("mah", 1.0),
    "hz": ("hz", 1.0),
}
_UNIT_ALIASES: Dict[str, Tuple[str, ...]] = {
    "g": ("g", "克"),
    "克": ("g", "克"),
    "kg": ("kg", "千克"),
    "千克": ("kg", "千克"),
    "ml": ("ml", "毫升"),
    "毫升": ("ml", "毫升"),
    "l": ("l", "升"),
    "升": ("l", "升"),
    "mm": ("mm", "毫米"),
    "毫米": ("mm", "毫米"),
    "cm": ("cm", "厘米"),
    "厘米": ("cm", "厘米"),
    "m": ("m", "米"),
    "米": ("m", "米"),
    "寸": ("寸", "英寸"),
    "英寸": ("寸", "英寸"),
    "℃": ("℃", "度", "摄氏度"),
    "度": ("℃", "度", "摄氏度"),
    "nits": ("nits", "尼特"),
    "尼特": ("nits", "尼特"),
    "lm": ("lm", "流明"),
    "流明": ("lm", "流明"),
    "w": ("w", "瓦"),
    "瓦": ("w", "瓦"),
}


def _collect_ref_dimension_values(ref_source: str) -> Dict[str, List[float]]:
    dims: Dict[str, List[float]] = {}
    for m in SPEC_VALUE_RE.finditer(ref_source):
        try:
            val = float(m.group(1))
        except ValueError:
            continue
        u = m.group(2).lower()
        info = _UNIT_CANONICAL.get(u)
        if info:
            dim, factor = info
            dims.setdefault(dim, []).append(val * factor)
    return dims


def _is_spec_token_verified(num_str: str, unit_str: str, ref_source: str, ref_dims: Dict[str, List[float]]) -> bool:
    u_lower = unit_str.lower()
    aliases = _UNIT_ALIASES.get(u_lower, (u_lower,))
    for alias in aliases:
        if re.search(rf"(?<!\d){re.escape(num_str)}(?:\.0+)?\s*{re.escape(alias)}(?![a-z])", ref_source, re.IGNORECASE):
            return True
    info = _UNIT_CANONICAL.get(u_lower)
    if info:
        dim, factor = info
        try:
            target = float(num_str) * factor
            for ref_val in ref_dims.get(dim, []):
                if abs(target - ref_val) <= max(1e-4, abs(target) * 1e-4):
                    return True
        except ValueError:
            pass
    return False


def _check_spec_copy_and_numbers(
    title: str,
    body: str,
    product_name: str,
    spec_text: str,
    category: str = "",
    extra_verified_text: str = "",
) -> Tuple[List[str], List[str]]:
    errors: List[str] = []
    warnings: List[str] = []
    if not spec_text.strip() and not extra_verified_text.strip():
        return errors, warnings

    # 1. 连续照抄商详片段检测（仅比对 spec_text，保留中英文数字字符，k=9 滑窗）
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
                end = i + k
                while end < len(norm_body) and norm_body[i:end + 1] in norm_spec:
                    end += 1
                span = norm_body[i:end]
                if span not in norm_prod and len(span) >= k:
                    copied_spans.append(span)
                i = end
            else:
                i += 1

    if copied_spans:
        errors.append(f"正文存在连续照抄商详/参数原文风险片段（共 {len(copied_spans)} 处，易触发机审文本查重驳回）：{copied_spans[:5]}，请完全口语化重写")

    # 2. 正文/标题带单位规格数值与商详/上游实物文字事实交叉核对（防 1.5mm 误写 1.4mm 等数值幻觉）
    combined_copy = f"{title}\n{body}"
    ref_source = f"{product_name}\n{spec_text}\n{extra_verified_text}".lower()
    ref_dims = _collect_ref_dimension_values(ref_source)
    is_recipe = "菜谱" in category
    recipe_cooking_units = {"g", "克", "ml", "毫升", "℃", "度"}
    unverified: List[str] = []
    for m in SPEC_VALUE_RE.finditer(combined_copy):
        num_str, unit_str = m.group(1), m.group(2)
        if unit_str in NON_SPEC_UNITS:
            continue
        if is_recipe and unit_str.lower() in recipe_cooking_units:
            continue
        ctx_win = combined_copy[max(0, m.start() - 12):min(len(combined_copy), m.end() + 14)]
        # 5G / 4G / 2.4G 网络信号语境豁免（避免与 5g 克重混同）
        if unit_str.lower() == "g" and num_str in ("2.4", "4", "5") and re.search(r"(网络|信号|手机|连接|频段|wifi|双模|通信|流量|网速|路由|基站)", ctx_win, re.IGNORECASE):
            continue
        # 环境气温语境豁免（如“降温到5度”“零下10℃”，但不豁免恒温/控温等设备参数）
        if unit_str in ("℃", "度") and re.search(r"(零下|气温|天气|降温|升温|室外|户外|室温|温差|体感|暖和|冷风)", ctx_win) and not re.search(r"(最高|最低|恒温|控温|沸点|烧水|热风|调温)", ctx_win):
            continue
        # 服饰鞋靴尺码推荐语境下的身高(cm)/体重(斤)属于穿搭人体参考，非商品规格参数
        if unit_str == "斤" and re.search(r"(身高|体重|穿|上身|选|尺码|[XSML]{1,3}码|微胖|偏瘦|cm)", ctx_win, re.IGNORECASE):
            continue
        if unit_str.lower() == "cm" and 130 <= float(num_str) <= 215 and re.search(r"(身高|体重|斤|穿|上身|选|尺码|[XSML]{1,3}码)", ctx_win, re.IGNORECASE):
            continue
        token = f"{num_str}{unit_str}"
        if token.lower() not in ref_source and not _is_spec_token_verified(num_str, unit_str, ref_source, ref_dims):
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


def _as_opt_bool(val: Any) -> Optional[bool]:
    if isinstance(val, bool):
        return val
    if isinstance(val, (int, float)):
        return val != 0
    s = str(val or "").strip().lower()
    if s in ("true", "1", "yes", "y"):
        return True
    if s in ("false", "0", "no", "n"):
        return False
    return None


def lint_single_post(payload: Dict[str, Any], lexicon: Dict[str, Any]) -> Dict[str, Any]:
    title = (payload.get("title") or "").strip()
    body = (payload.get("body") or "").strip()
    overlay = (payload.get("overlay") or "").strip()
    product_name = (payload.get("product_name") or "").strip()
    spec_text = (payload.get("spec_text") or "").strip()
    category = (payload.get("category") or "").strip()
    is_apple = (_as_opt_bool(payload.get("is_apple")) is True) or any(k in product_name.lower() for k in APPLE_KEYWORDS)

    ref_date = _parse_ref_date(payload.get("ref_date"))

    errors: List[str] = []
    warnings: List[str] = []
    fixes: List[Dict[str, str]] = []

    # 1. 禁做类目拦截
    cat_err = _check_forbidden_category(category, product_name, lexicon)
    if cat_err:
        errors.append(cat_err)

    biz_mode = str(payload.get("biz_mode") or "").strip()
    audio_mode = str(payload.get("audio_mode") or "").strip()
    remux_relaxed_length = _as_opt_bool(payload.get("remux_relaxed_length")) is True

    # 2. 标题硬规则校验（12~20 字；空格不算断句；禁半角标点与句尾句号）
    t_errs, t_warns, title_len, title_raw_len = _validate_title_rules(title, "标题")
    if remux_relaxed_length and title:
        # 5秒无口播重混手工改题时允许6~11字短标题降级为告警，仅拦截超20字或标点/空格违规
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
            errors.append(f"正文有效字数仅 {body_effective_len} 字，低于 SOP 下限 80 字（黄金甜区 125~180 字）")
        elif body_effective_len > 250:
            errors.append(f"正文有效字数达 {body_effective_len} 字，超出 SOP 上限 250 字，请精简冗余修饰")
        if not re.search(r"[，。！？、；：]", body):
            errors.append("正文未加标准中文标点符号（审核直接判低质）")
        elif re.search(r"[\u4e00-\u9fff]{40,}", body):
            warnings.append("正文存在连续 40 字以上未断句片段，易影响可读性与质检评分")

        # 图文模式排版规范告警：段间不得出现空行(\n\n)，自然段顶格无首行缩进
        raw_body = str(payload.get("raw_body") if payload.get("raw_body") is not None else (payload.get("body") or "")).strip("\r\n")
        if re.search(r"\n[ \t\u3000]*\n", raw_body):
            warnings.append("[正文排版] 检测到段落间存在空行（\\n\\n），SOP 要求自然段之间使用单换行 \\n 紧贴分段、严禁空行")
        if re.search(r"(?:^|\n)(?:\u3000+|[ \t]{2,})", raw_body):
            warnings.append("[正文排版] 检测到自然段首行缩进，SOP 要求所有自然段顶格对齐、严禁首行缩进")

    # 排除 12 位以上京东 SKU ID 后检测 11 位手机号
    body_no_sku = re.sub(r"\d{12,}", "", f"{title}\n{body}\n{overlay}")
    if re.search(r"(?<!\d)1[3-9]\d{9}(?!\d)", body_no_sku):
        errors.append("检测到疑似 11 位手机号码，严禁在种草图文留存任何个人联系方式")

    # 4. 9层违禁词与跨词连读扫描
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
    extra_verified = str(payload.get("extra_verified_text") or "").strip()
    sp_errs, sp_warns = _check_spec_copy_and_numbers(title, body, product_name, spec_text, category, extra_verified_text=extra_verified)
    errors.extend(sp_errs)
    warnings.extend(sp_warns)

    # 8. 按品类自适应正文结构 & 反八股开头结尾门禁
    if body_effective_len > 0:
        slot_index = payload.get("slot_index")
        if _is_narrative_only_category(category, product_name, slot_index):
            if len(STRUCTURED_BULLET_RE.findall(body)) >= 2:
                errors.append(
                    "[正文] 穿搭/配饰/美妆日常类目禁止使用「· 小标题｜」说明书式分点，请改用 2～3 个自然口语短段落（顶格无首行缩进、段间不空行），把画面穿搭与材质细节自然揉进句子"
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
    raw_body = str(body_val or "").strip("\r\n")
    body = str(body_val or "").strip()

    overlay_headline = str(raw.get("overlay_headline") or "").strip()
    raw_tags = raw.get("overlay_tags") if raw.get("overlay_tags") is not None else raw.get("overlay_badges")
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

    mv_meta = raw.get("multiview_meta") if isinstance(raw.get("multiview_meta"), dict) else {}
    extra_parts = [str(mv_meta.get(k) or "").strip() for k in ("logo_fact", "summary") if str(mv_meta.get(k) or "").strip()]

    return {
        "biz_mode": biz_mode,
        "audio_mode": audio_mode,
        "remux_relaxed_length": _as_opt_bool(raw.get("remux_relaxed_length")) is True,
        "title": str(raw.get("title") or "").strip(),
        "alt_titles": alt_titles,
        "body": body,
        "raw_body": raw_body,
        "overlay": overlay,
        "overlay_headline": overlay_headline,
        "overlay_tags": overlay_tags,
        "product_name": product_name,
        "spec_text": spec_text,
        "extra_verified_text": "\n".join(extra_parts),
        "category": category,
        "is_apple": _as_opt_bool(raw.get("is_apple")) is True,
        "ref_date": raw.get("ref_date"),
        "multiview_meta": mv_meta,
        "cropped_4_images": raw.get("cropped_4_images") if isinstance(raw.get("cropped_4_images"), list) else [],
        "slot_index": raw.get("slot_index"),
        "archetype": str(raw.get("archetype") or "").strip(),
        "sibling_posts": sibling_posts,
    }


def _check_missing_view_hallucinations(
    fields: List[Tuple[str, str]],
    multiview_meta: Dict[str, Any],
) -> Tuple[List[str], List[Dict[str, str]]]:
    """缺视角与纯素面禁写锁：拦截无背面编造背面、无侧面编造侧边专属结构、以及纯素面编造外露胸标/刺绣/印花 Logo。"""
    errors: List[str] = []
    fixes: List[Dict[str, str]] = []
    if not multiview_meta:
        return errors, fixes

    has_back = _as_opt_bool(multiview_meta.get("has_back")) if "has_back" in multiview_meta else None
    has_side = _as_opt_bool(multiview_meta.get("has_side")) if "has_side" in multiview_meta else None
    raw_views = multiview_meta.get("verified_views") or []
    views_norm = {
        ("angle_45" if str(v).strip().lower() == "angle45" else str(v).strip().lower())
        for v in raw_views
        if str(v).strip()
    }
    lack_side = (has_side is False) and bool(views_norm) and ("side" not in views_norm) and ("angle_45" not in views_norm)

    plain_locked = _as_opt_bool(multiview_meta.get("plain_surface_locked")) is True
    if not plain_locked and "has_visible_logo" in multiview_meta:
        has_logo = _as_opt_bool(multiview_meta.get("has_visible_logo"))
        logo_fact = str(multiview_meta.get("logo_fact") or "").strip()
        if has_logo is False and any(k in logo_fact for k in ("纯素面", "无外露", "无Logo", "无logo", "无标", "无印花")):
            plain_locked = True

    seen = set()
    for fname, text in fields:
        if not text:
            continue
        if has_back is False:
            for m in BACK_FABRICATION_RE.finditer(text):
                hit = m.group(0)
                if (fname, "back", hit) in seen:
                    continue
                seen.add((fname, "back", hit))
                errors.append(f"[{fname}] 违反「缺视角禁写锁」：当前商品无背面实证（has_back=false），严禁编造背面卖点「{hit}」")
                fixes.append({
                    "location": fname,
                    "hit": hit,
                    "category": "缺视角禁写锁",
                    "suggestion": "删除背面细节描写，改为围绕已实证的正面/侧面外观、面料触感与规格参数改写",
                })
        if lack_side:
            for m in SIDE_FABRICATION_RE.finditer(text):
                hit = m.group(0)
                if (fname, "side", hit) in seen:
                    continue
                seen.add((fname, "side", hit))
                errors.append(f"[{fname}] 违反「缺侧面视角禁写锁」：当前无侧面实证（has_side=false），严禁臆造侧面结构「{hit}」")
                fixes.append({
                    "location": fname,
                    "hit": hit,
                    "category": "缺侧面视角锁",
                    "suggestion": "删除未实证的侧面口袋/拼接描写，聚焦已出镜的正面细节与版型体感",
                })
        if plain_locked:
            for m in PLAIN_LOGO_FABRICATION_RE.finditer(text):
                prefix = text[max(0, m.start() - 8):m.start()]
                hit = m.group(0)
                if NEGATION_PREFIX_RE.search(prefix) or re.search(r"(?:无|没|没有|不带|不含|零|未见)", hit):
                    continue
                if (fname, "plain_logo", hit) in seen:
                    continue
                seen.add((fname, "plain_logo", hit))
                errors.append(f"[{fname}] 违反「纯素面无标硬锁」：上游已确认商品纯素面无外露标识，严禁编造「{hit}」")
                fixes.append({
                    "location": fname,
                    "hit": hit,
                    "category": "纯素面禁编Logo锁",
                    "suggestion": "删去虚构胸标/刺绣/印花描述，改为写版型剪裁、面料纹理与真实穿搭体感",
                })
    return errors, fixes


def _build_auto_fix_prompt(report: Dict[str, Any], norm: Dict[str, Any]) -> str:
    """当存在 ERROR 时生成可直接喂给文案模型自愈的中文指令（区分图文与 15s 短视频契约）；无错误时返回空串。"""
    errors = report.get("errors") or []
    if not errors:
        return ""

    biz_mode = str(norm.get("biz_mode") or "").strip()
    audio_mode = str(norm.get("audio_mode") or "").strip()
    is_video = biz_mode == "video_15s"

    if is_video:
        if audio_mode == "ambient_bgm":
            len_rule = (
                f"- 长度与模式现状（短视频纯环境音 mode=ambient_bgm）：标题当前 {report.get('title_length', 0)} 字（硬要求 12~20 字；12~15 字单句或 16~20 字必用中文标点/｜双分句，禁空泛套话与硬塞品牌）。"
            )
        else:
            len_rule = (
                f"- 长度与口播现状（短视频人声口播 mode=video_15s）：标题当前 {report.get('title_length', 0)} 字（硬要求 12~20 字；16~20 字必用中文标点/｜拆双分句）；"
                f"口播台词（voiceover_text）当前 {report.get('body_effective_length', 0)} 字（15 秒口播硬要求 40~68 字，推荐 52~62 字并含中文标点，严禁扩写为图文长段！）。"
            )
        header = "【京东 15s 短视频文案机检未通过，请严格按以下错误清单定向改写并保持纯 JSON 输出】"
        output_contract = (
            '- 输出要求：仅输出合法 JSON，严格保留短视频字段 {"title", "voiceover_segments", "voiceover_text", "overlay_badges"}，'
            "严禁扩写为 body_text 或添加任何 Markdown 说明与半角标点。"
        )
    else:
        header = "【京东种草文案机检未通过，请严格按以下错误清单定向改写并保持纯 JSON 输出】"
        len_rule = (
            f"- 字数与节奏现状：标题当前 {report.get('title_length', 0)} 字（硬要求 12~20 字；12~15 字单句或 16~20 字必用中文标点/｜双分句，禁空泛套话）；"
            f"正文当前 {report.get('body_effective_length', 0)} 字（硬要求 80~250 字，冲优甜区 125~180 字，自然段顶格无首行缩进且段间单换行不空行）。"
        )
        output_contract = (
            '- 输出要求：仅输出合法 JSON，保留字段 {"title", "alt_titles", "body_text", "overlay_headline", "overlay_tags"}，严禁使用 AI 套话与英文半角标点。'
        )

    lines: List[str] = [
        header,
        len_rule,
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

    mv_meta = norm.get("multiview_meta", {})
    if mv_meta.get("has_back") is False:
        lines.append("- 缺视角约束：当前 has_back=false，严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写。")
    if mv_meta.get("plain_surface_locked") is True or (mv_meta.get("has_visible_logo") is False and any(k in str(mv_meta.get("logo_fact") or "") for k in ("纯素面", "无外露", "无Logo", "无logo", "无标"))):
        lines.append("- 纯素面硬锁：上游已确认商品纯素面无外露标识，严禁编造胸标、刺绣或印花 Logo。")

    lines.append(output_contract)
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
                    "suggestion": "必须换用完全不同的开头词，改从【当季场景痛点 / 穿搭色彩反差 / 面料材质手感 / 真实穿着动作 / 身型尺码对照】切入起头",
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
    shared_meta: Dict[str, Any] = {
        "product_name": data.get("product_name", ""),
        "spec_text": data.get("spec_text", ""),
        "category": data.get("category", ""),
        "is_apple": data.get("is_apple", False),
        "ref_date": data.get("ref_date"),
    }
    for extra_k in ("sku_fact_anchor", "multiview_meta", "biz_mode", "audio_mode"):
        if data.get(extra_k) is not None:
            shared_meta[extra_k] = data.get(extra_k)

    batch_errors: List[str] = []
    batch_warnings: List[str] = []

    if len(posts) == 0:
        batch_errors.append("posts 数组为空")
    elif len(posts) > 5:
        batch_errors.append(f"同 SKU 提报共 {len(posts)} 篇，超出 SOP 红线上限（1 个 SKU 最多生成 5 篇内容）")

    item_reports: List[Dict[str, Any]] = []
    seen_dirs: Dict[str, int] = {}
    post_titles: List[str] = []
    post_bodies: List[str] = []

    for idx, p in enumerate(posts, start=1):
        merged = dict(shared_meta)
        merged.update({k: v for k, v in p.items() if v is not None})
        rep = lint_pipeline_json(merged, lexicon)
        rep["post_index"] = idx
        rep["direction"] = p.get("direction") or p.get("archetype") or ""
        item_reports.append(rep)
        post_titles.append(str(merged.get("title") or "").strip())
        post_bodies.append(str(merged.get("body_text") or merged.get("body") or merged.get("voiceover_text") or "").strip())

        d_name = str(rep["direction"]).strip()
        if d_name:
            if d_name in seen_dirs:
                batch_errors.append(f"第 {seen_dirs[d_name]} 篇与第 {idx} 篇创作方向重复（「{d_name}」），SOP 严禁同 SKU 方向雷同")
            seen_dirs[d_name] = idx

    # 两两标题前 5 字撞车、2-gram、正文首句 3-gram 与整篇正文 3-gram 相似度检查
    for i in range(len(posts)):
        for j in range(i + 1, len(posts)):
            ti, tj = post_titles[i], post_titles[j]
            bi, bj = post_bodies[i], post_bodies[j]
            ci, cj = _clean_alnum_zh(ti), _clean_alnum_zh(tj)
            if len(ci) >= 5 and len(cj) >= 5 and ci[:5] == cj[:5]:
                batch_errors.append(f"第 {i+1} 篇与第 {j+1} 篇标题前 5 字完全相同（「{ci[:5]}…」），同 SKU 严禁共用相同前缀")
            t_sim = _jaccard(_char_ngrams(ti, 2), _char_ngrams(tj, 2))
            if t_sim > 0.45:
                batch_errors.append(f"第 {i+1} 篇与第 {j+1} 篇标题 2-gram 相似度高达 {t_sim:.2f}（>0.45），角度过于接近")
            oi, oj = _extract_first_sentence(bi), _extract_first_sentence(bj)
            if oi and oj:
                o_sim = _jaccard(_char_ngrams(oi, 3), _char_ngrams(oj, 3))
                if o_sim > 0.50:
                    batch_errors.append(f"第 {i+1} 篇与第 {j+1} 篇正文首句 3-gram 相似度达 {o_sim:.2f}（>0.50），必须错开首句切入视角")
            b_sim = _jaccard(_char_ngrams(bi, 3), _char_ngrams(bj, 3))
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


def run_self_test() -> int:
    lexicon = load_lexicon()
    # 1. 合规带中文引号/标点标准图文（顶格无首行缩进）
    ok_rep = lint_pipeline_json({
        "title": "翻衣柜总抓这一件，黑三合一真省心",
        "alt_titles": ["周末爬山穿这件，黑三合一够利落", "降温总爱找这件黑软壳出门"],
        "body_text": "周末去郊野步道走了两圈，清晨刮风才发现随手抓这件黑外套出门是对的。上身挺利落，深灰长裤搭着也顺眼。\n领口拉高能护住脖子，前胸小口袋随手放门禁卡正好，哑光黑色在树影下也不沉闷。\n整件算这阵换着穿留用率挺高的一件外搭了。",
        "overlay_headline": "黑三合一日常穿感",
        "overlay_tags": ["防风利落", "秋冬日常搭"],
        "product_name": "户外男款三合一冲锋衣 黑色",
        "category": "运动户外/户外服饰/冲锋衣裤",
        "slot_index": 1,
        "ref_date": "2026-12-07",
        "multiview_meta": {"has_back": False, "has_side": True, "verified_views": ["front", "side"], "plain_surface_locked": True},
    }, lexicon)
    assert ok_rep["status"] == "PASS" and not any("缩进" in w for w in ok_rep["warnings"]), ok_rep

    # 2. 短英文词防误杀 & 单位换算（1kg vs 1000g, 5G网络）
    safe_rep = lint_pipeline_json({
        "title": "大疆云台手机支架，户外跟拍超稳当",
        "body_text": "午后带着手机云台跟拍走了一路，连着手机双模5G网络上传素材也很顺畅，全套不到1kg拎着出门轻松，一路拍下来手腕也没有明显负担。\n折叠放进随身包只占很小一块地方，卡扣拆装顺手，平时出门拍日常片段很够用。",
        "product_name": "DJI Osmo Smart 手机稳定器 1000g",
        "category": "3C数码/手机配件",
        "ref_date": "2026-12-07",
    }, lexicon)
    assert not safe_rep["errors"], safe_rep["errors"]

    # 3. 纯素面 + 缺背 + 缺侧拦截 + 首行缩进告警
    bad_rep = lint_pipeline_json({
        "title": "JEEP黑冲锋衣，冷风出门很稳",
        "body_text": "　　初冬降温到街口吹风，胸口白色小标配后背大字母印花，侧边大贴袋还能放1瓶水。",
        "multiview_meta": {"has_back": False, "has_side": False, "verified_views": ["front"], "plain_surface_locked": True},
        "ref_date": "2026-12-07",
    }, lexicon)
    err_joined = "\n".join(bad_rep["errors"])
    assert "纯素面" in err_joined and "has_back=false" in err_joined and "has_side=false" in err_joined, bad_rep["errors"]
    assert any("首行缩进" in w for w in bad_rep["warnings"]), bad_rep["warnings"]

    # 4. 家电内衣洗衣机不误杀，video_15s 自愈提示词不含 body_text 扩写指令，且校验 overlay_badges
    assert _check_forbidden_category("家用电器/洗衣机", "迷你内衣洗衣机", lexicon) is None
    vid_rep = lint_pipeline_json({
        "biz_mode": "video_15s",
        "audio_mode": "voiceover",
        "title": "降温街拍穿它很省心",
        "voiceover_text": "就二十个字太短了，没有到达下限。",
        "overlay_badges": ["全网第一好物"],
        "ref_date": "2026-12-07",
    }, lexicon)
    assert vid_rep["errors"] and "voiceover_text" in vid_rep["auto_fix_prompt"] and "80~250" not in vid_rep["auto_fix_prompt"], vid_rep["auto_fix_prompt"]
    assert any("花字" in e and "全网第一" in e for e in vid_rep["errors"]), vid_rep["errors"]

    # 5. 宠物食品商详合规营养表达（提升免疫力）不被食品医疗红线误杀
    pet_rep = lint_pipeline_json({
        "title": "挑食猫咪爱吃这袋，颗粒干爽不油腻",
        "body_text": "家里小猫换季总爱挑食，换了这款烘焙猫粮开袋就能闻到自然肉香，颗粒干爽不粘手，碗底也基本不留碎渣。\n连续喂了两周便便成型、异味也轻了不少，参考商详营养配方主打好消化与日常提升免疫力，家里两只毛孩子光盘挺稳当。",
        "product_name": "全价低温烘焙猫粮 1.5kg",
        "category": "宠物生活/宠物食品/猫粮",
        "ref_date": "2026-12-07",
    }, lexicon)
    assert not pet_rep["errors"], pet_rep["errors"]

    print(json.dumps({"selfTest": "passed", "cases": 5}, ensure_ascii=False))
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="京东商品种草图文标题/文案/组图合规质检工具")
    parser.add_argument("--self-test", action="store_true", help="运行内置核心规则自检")
    sub = parser.add_subparsers(dest="command", required=False)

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
    if args.self_test:
        sys.exit(run_self_test())
    if not getattr(args, "func", None):
        parser.print_help()
        sys.exit(2)
    rc = args.func(args)
    sys.exit(rc)


if __name__ == "__main__":
    main()
