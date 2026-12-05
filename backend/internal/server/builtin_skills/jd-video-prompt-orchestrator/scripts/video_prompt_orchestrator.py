#!/usr/bin/env python3
"""
京东种草视频 Prompt 编排引擎 (video_prompt_orchestrator.py · v1.0.0)
纯 Python 3.9+ 标准库实现，面向 9:16 竖版 14~15s MAGI-2 时间轴直出与 5 槽位全量防重。
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from datetime import datetime
from typing import Any, Dict, List, Tuple

VERSION = "1.0.0"

OBJECT_KEYWORDS = (
    "户外照明", "头灯", "露营灯", "手电", "营地灯", "照明", "探照灯", "强光灯",
    "水杯", "保温杯", "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "露营桌",
    "相机", "耳机", "音箱", "移动电源", "充电宝", "工具", "器材", "望远镜",
)
HEADWEAR_KEYWORDS = ("冷帽", "针织帽", "毛线帽", "渔夫帽", "棒球帽", "鸭舌帽", "遮阳帽", "护耳帽", "帽子", "围脖", "头巾")
HANDWEAR_KEYWORDS = ("手套", "袖套", "冰袖", "护腕")
UPPER_BODY_KEYWORDS = ("冲锋衣", "羽绒服", "棉服", "卫衣", "套头衫", "夹克", "风衣", "抓绒衣", "皮肤衣", "防晒衣", "马甲", "外套", "上衣", "衬衫", "T恤")
LOWER_BODY_KEYWORDS = ("运动长裤", "冲锋裤", "卫裤", "休闲裤", "速干裤", "工装裤", "阔腿裤", "束脚裤", "长裤", "短裤", "裤")
FOOTWEAR_KEYWORDS = ("跑步鞋", "跑鞋", "板鞋", "休闲鞋", "徒步鞋", "登山鞋", "越野鞋", "溯溪鞋", "运动鞋", "老爹鞋", "鞋")

SLOT_THEMES = {
    1: ("通勤痛点实测", "清晨城市出行或刚出门迎风时的真实抓穿切入"),
    2: ("户外微光场景", "傍晚或树荫自然光线下的质感对比与上身轮廓"),
    3: ("细节材质实拍", "近距离上手体验面料走线、回弹或核心结构"),
    4: ("动态实景抓拍", "公园步道或户外小径的自然行走与舒展动作"),
    5: ("日常百搭对照", "轻松生活场景下整体比例与搭配实用感收尾"),
}

ZONE_MOTION_PRIMITIVES: Dict[str, Dict[str, str]] = {
    "upper_body": {
        "hook": "主角站在实景微风中自然拉起立领或轻抖衣摆，中近景展示肩线廓形与利落垂感",
        "detail": "镜头平滑推近至前襟与胸口/袖口工艺处，手指轻抚面料纹理并轻拉门襟/袖口展示细腻回弹，短暂停留 0.8 秒看清真实质感",
        "outro": "镜头缓缓后拉至大半身自然前行或侧身轻迈步，衣摆随步伐自然起伏，末尾 1 秒动作平稳放缓收势",
        "sound": "清脆柔和的拉链/衣料微风轻拂声与轻微脚步声",
    },
    "lower_body": {
        "hook": "主角在台阶或平直路面自然迈步落脚，中景展现裤型垂顺线条（裤脚稳定位于画面中下部安全区、不贴底边）",
        "detail": "镜头推近至裤腰与膝部面料折痕，手掌轻按裤腿展示微弹抗皱恢复速度，短暂停留看清走线与版型",
        "outro": "切回舒适站姿微转 30 度展示立体裤管空间，末尾 1 秒重心落稳自然收势",
        "sound": "稳健的鞋底触地脚步声与自然户外微风声",
    },
    "footwear": {
        "hook": "主角单脚轻踩地面或抬脚踏上低矮石阶（鞋身稳定处于画面中下部 58%～74% 安全区），展现鞋底踩压瞬间的柔和形变与回弹",
        "detail": "镜头切近侧前 45 度微距，手指轻压鞋面弯折区并轻捏中底侧壁展示缓震弹性，停留 0.8 秒看清鞋面纹理与大底咬合细节",
        "outro": "主角沿着路面轻快迈出两步自然停步，鞋侧轮廓清晰利落，末尾 1 秒平稳定姿收势",
        "sound": "鞋底轻踩石板或步道的干净回弹脚步声",
    },
    "headwear": {
        "hook": "主角自然将帽檐/帽身整理戴正，头肩中近景展示贴合头型与修饰脸部线条的效果",
        "detail": "镜头推近至帽檐与针织/面料纹理，手指轻按帽身展示蓬松回弹与走线细节，停留 0.8 秒",
        "outro": "主角微偏头看向侧前方自然微笑，风轻拂发丝与帽身保持稳固贴合，末尾 1 秒柔和收势",
        "sound": "轻柔户外微风环境音",
    },
    "handwear": {
        "hook": "双手自然佩戴好手套/护具做轻握开合动作，中近景展现贴合关节的灵活度",
        "detail": "镜头推近掌心防滑纹与指尖细节，手指轻捏拉扣或户外随身物件展示防滑与触感，停留 0.8 秒",
        "outro": "双手自然松弛垂放或轻扶背包带，末尾 1 秒平稳收势",
        "sound": "轻柔面料摩擦声与户外微风声",
    },
    "object": {
        "hook": "真实素体手在桌面或户外实景中稳稳拿起商品主体（主体位于画面中部 32%～68% 黄金区），大拇指利落按下开关或旋开结构触发核心功能亮点",
        "detail": "镜头顺滑推近至产品核心接口、按键与表面材质微距，手指轻拨或切换档位展示清晰物理反馈与工艺质感，短暂停留 0.8 秒",
        "outro": "手部将商品稳妥放回桌面或保持自然握持展示 45 度立体侧面，末尾 1 秒动作平稳收势",
        "sound": "清脆真实的机械按键咔哒声与轻微桌面放置声",
    },
}


def _clean_text(v: Any) -> str:
    return re.sub(r"\s+", " ", str(v or "")).strip()


def infer_body_zone(anchor: Dict[str, Any]) -> str:
    cat_l3 = _clean_text(anchor.get("cat_l3"))
    cat_l2 = _clean_text(anchor.get("cat_l2"))
    name = _clean_text(anchor.get("sku_name") or anchor.get("collected_title") or anchor.get("product_name"))
    # 优先用具体商品名称判定真实部位（避免三级类目 "冲锋衣裤" 中的 "裤" 字误伤冲锋衣上衣）
    for text in (name, f"{cat_l3} {cat_l2}"):
        if not text:
            continue
        if any(k in text for k in OBJECT_KEYWORDS):
            return "object"
        if any(k in text for k in FOOTWEAR_KEYWORDS):
            return "footwear"
        if any(k in text for k in HEADWEAR_KEYWORDS):
            return "headwear"
        if any(k in text for k in HANDWEAR_KEYWORDS):
            return "handwear"
        if any(k in text for k in UPPER_BODY_KEYWORDS):
            return "upper_body"
        if any(k in text for k in LOWER_BODY_KEYWORDS):
            return "lower_body"
    return "object" if "装备" in cat_l2 or "工具" in cat_l2 else "upper_body"


def infer_target_gender(anchor: Dict[str, Any]) -> str:
    name = _clean_text(anchor.get("sku_name") or anchor.get("collected_title"))
    props = anchor.get("props")
    prop_text = json.dumps(props, ensure_ascii=False) if isinstance(props, (dict, list)) else _clean_text(props)
    joined = f"{name} {prop_text}"
    has_male = any(k in joined for k in ("男款", "男士", "男生", "男鞋", "男装", "男子", "男"))
    has_female = any(k in joined for k in ("女款", "女士", "女生", "女鞋", "女装", "女子", "女"))
    if has_male and not has_female:
        return "male"
    if has_female and not has_male:
        return "female"
    # 男女通用款按 sku_id 稳定决定，保证同品在槽位间可轮转
    sku_id = _clean_text(anchor.get("sku_id"))
    h = int(hashlib.md5(sku_id.encode("utf-8")).hexdigest()[:8], 16)
    return "female" if h % 2 == 0 else "male"


def _stable_pick(items: List[Dict[str, Any]], key: str) -> Dict[str, Any]:
    if not items:
        return {}
    h = int(hashlib.md5(key.encode("utf-8")).hexdigest()[:8], 16)
    return items[h % len(items)]


def _select_persona(snapshot: Dict[str, Any], gender: str, used_ids: List[str], sku_id: str, slot_index: int) -> Dict[str, Any]:
    personas = snapshot.get("personaCards") or snapshot.get("persona_cards") or []
    if not isinstance(personas, list):
        personas = []
    used_set = {str(x).strip() for x in used_ids if str(x).strip()}
    enabled = [p for p in personas if isinstance(p, dict) and p.get("enabled", True)]

    def match_gender(p: Dict[str, Any]) -> bool:
        pg = _clean_text(p.get("gender")).lower()
        if not pg:
            return True
        if gender == "male":
            return pg in ("male", "男", "m")
        return pg in ("female", "女", "f")

    pool = [p for p in enabled if match_gender(p) and _clean_text(p.get("assetUid") or p.get("asset_uid") or p.get("id")) not in used_set]
    if not pool:
        pool = [p for p in enabled if match_gender(p)]
    if not pool:
        pool = [p for p in enabled if _clean_text(p.get("assetUid") or p.get("asset_uid") or p.get("id")) not in used_set]
    if not pool:
        pool = enabled

    if pool:
        picked = _stable_pick(pool, f"{sku_id}:slot{slot_index}")
        return {
            "asset_uid": _clean_text(picked.get("assetUid") or picked.get("asset_uid") or picked.get("id")),
            "title": _clean_text(picked.get("title") or picked.get("name")),
            "gender": gender,
            "age_group": _clean_text(picked.get("ageGroup") or picked.get("age_group") or "youth"),
            "prompt_anchor": _clean_text(picked.get("promptAnchor") or picked.get("prompt_anchor") or picked.get("description") or picked.get("summary")),
        }

    # 兜底纯文本东亚素人骨相描述
    if gender == "male":
        return {
            "asset_uid": f"default-male-{(slot_index - 1) % 3 + 1}",
            "title": "东亚青年男素人",
            "gender": "male",
            "age_group": "youth",
            "prompt_anchor": "26岁普通东亚男青年，自然干净短发、微不对称真实素人骨相、原生无磨皮肤质，身形匀称松弛",
        }
    return {
        "asset_uid": f"default-female-{(slot_index - 1) % 3 + 1}",
        "title": "东亚青年女素人",
        "gender": "female",
        "age_group": "youth",
        "prompt_anchor": "25岁普通东亚女青年，自然齐肩黑发或低马尾、真实素人微不对称骨相、原生清透肤质，状态松弛日常",
    }


def _select_env_sheet(snapshot: Dict[str, Any], body_zone: str, used_groups: List[str], sku_id: str, slot_index: int, month: int) -> Dict[str, Any]:
    envs = snapshot.get("envSheets") or snapshot.get("env_sheets") or []
    if not isinstance(envs, list):
        envs = []
    used_set = {str(x).strip() for x in used_groups if str(x).strip()}
    enabled = [e for e in envs if isinstance(e, dict) and e.get("enabled", True)]

    def env_group(e: Dict[str, Any]) -> str:
        return _clean_text(e.get("sceneGroupId") or e.get("scene_group_id") or e.get("groupId") or e.get("assetUid") or e.get("asset_uid"))

    def is_winter_friendly(e: Dict[str, Any]) -> bool:
        if month not in (11, 12, 1, 2):
            return True
        gfr = e.get("greenFoliageRatio") or e.get("green_foliage_ratio") or 0
        try:
            return float(gfr) <= 0.42
        except (TypeError, ValueError):
            return True

    pool = [e for e in enabled if env_group(e) not in used_set and is_winter_friendly(e)]
    if not pool:
        pool = [e for e in enabled if env_group(e) not in used_set]
    if not pool:
        pool = enabled

    if pool:
        picked = _stable_pick(pool, f"{sku_id}:env:{slot_index}:{body_zone}")
        return {
            "asset_uid": _clean_text(picked.get("assetUid") or picked.get("asset_uid") or picked.get("id")),
            "scene_group_id": env_group(picked),
            "space_type": _clean_text(picked.get("spaceType") or picked.get("space_type") or "城市街景"),
            "title": _clean_text(picked.get("title") or picked.get("description") or "真实日常实景空镜"),
            "file_url": _clean_text(picked.get("fileUrl") or picked.get("file_url") or ""),
            "local_path": _clean_text(picked.get("localPath") or picked.get("local_path") or ""),
        }

    if body_zone == "object":
        return {
            "asset_uid": "",
            "scene_group_id": f"fallback-desk-{slot_index}",
            "space_type": "室内桌面",
            "title": "柔和自然窗光下的原木日常桌面，桌角点缀简约水杯与手账本等生活陪衬，留出主品居中空位",
            "file_url": "",
            "local_path": "",
        }
    return {
        "asset_uid": "",
        "scene_group_id": f"fallback-street-{slot_index}",
        "space_type": "城市街景",
        "title": "冬季午后柔和斜射日光下的干净城市街边石阶与灰调建筑外立面，背景微虚化",
        "file_url": "",
        "local_path": "",
    }


def _build_stage1_keyframe_prompt(
    anchor: Dict[str, Any],
    mv: Dict[str, Any],
    body_zone: str,
    persona: Dict[str, Any],
    env: Dict[str, Any],
    slot_index: int,
) -> str:
    prod_name = _clean_text(anchor.get("sku_name") or anchor.get("collected_title") or "目标商品")
    logo_fact = _clean_text(mv.get("logo_fact") or mv.get("logoFact") or "严格保持图1商品固有外观与原位标识，不新增不存在的图案")
    mv_summary = _clean_text(mv.get("summary") or "保持图1所示唯一款式、颜色与材质细节")
    has_back = bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False))
    theme_title, theme_desc = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])

    env_ref = "参考图2所示实景空间的真实光线、透视与色调" if (env.get("file_url") or env.get("local_path")) else f"真实自然实景：{env['title']}"
    if body_zone == "object":
        subject_line = (
            f"将图1纯白底多视图中的核心商品「{prod_name}」自然置入{env_ref}中，"
            "由真实自然比例的手部轻轻握持或稳妥摆放在桌面黄金视觉区。"
        )
    else:
        subject_line = (
            f"出镜人物采用真实中国街头素人设定：{persona['prompt_anchor']}，完整自然穿搭图1多视图中的主商品「{prod_name}」，"
            "并配齐协调日常下装/内搭与鞋履，人物以真实生活抓拍姿态处于" + env_ref + "中。"
        )

    back_rule = (
        "当前商品无背面实证（has_back=false），必须采用正面或前侧 30~45 度构图，严禁人物背对镜头。"
        if not has_back
        else "严格还原图1已核实的款式细节与固有 Logo 位置。"
    )
    return (
        f"【9:16 竖版手机实拍定妆首镜 · {theme_title}】"
        f"{subject_line}"
        f"商品视觉事实锁定：{mv_summary}；{logo_fact}；{back_rule}"
        f"场景氛围：{theme_desc}。iPhone 26mm 原生相机实拍质感，自然日光肤色、真实布料纹理与地面接触阴影。"
        "【竖版安全区构图铁律】整幅 9:16 画面的主体人物核心卖点或主商品必须稳居垂直 18%～76% 黄金视域内，画面最底部 22% 仅作自然地面或桌面景深延伸（避开电商左下角商品挂载卡遮挡）。"
        "【硬性禁止】严禁保留图1白底展板边框、分隔线或文字标签；严禁画面中出现任何文字、字幕、水印、价格牌；人物保持自然闭唇微笑或垂眸专注，严禁张嘴说话。"
    )


def _build_magi2_timeline_prompt(
    anchor: Dict[str, Any],
    mv: Dict[str, Any],
    body_zone: str,
    slot_index: int,
    audio_mode: str,
) -> str:
    prod_name = _clean_text(anchor.get("sku_name") or anchor.get("collected_title") or "目标商品")
    has_back = bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False))
    logo_fact = _clean_text(mv.get("logo_fact") or mv.get("logoFact") or "严格保持商品固有外观与原位标识")
    prim = ZONE_MOTION_PRIMITIVES.get(body_zone, ZONE_MOTION_PRIMITIVES["upper_body"])
    theme_title, _ = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])

    back_guard = (
        "【缺背禁转锁】全片镜头与人物朝向严格保持正面至 45 度斜侧范围内，严禁 180 度转身露背。"
        if not has_back
        else "保持图1所示商品各视角结构与配色绝对一致。"
    )
    mouth_guard = (
        "【画外音闭唇锁】全片采用后期画外音配音，出镜人物全程保持自然闭唇放松神态或微笑，严禁张嘴说话、严禁对口型。"
        if audio_mode == "voiceover"
        else "人物全程保持自然闭唇松弛状态，严禁张嘴说话。"
    )

    return (
        f"以图2的 9:16 实景构图与人物/环境为起始视觉锚点，严格锁定图1多视图中的主商品「{prod_name}」款式、颜色与材质细节（{logo_fact}），"
        f"生成 15 秒连续流畅的 1080P 竖版真实手机种草短视频（主题：{theme_title}）。\n"
        f"[0.0s-3.5s] 黄金前3秒动作钩子：{prim['hook']}，动作干脆自然、不拖沓。\n"
        f"[3.5s-10.0s] 核心卖点微距因果：{prim['detail']}，全程保留真实的物理惯性与触感反馈，绝不凭空编造图1未出现的部件或装饰。\n"
        f"[10.0s-15.0s] 实景自然收势：{prim['outro']}。\n"
        f"声音与硬约束：同期环境音保留{prim['sound']}，清晰自然无旁人说话杂音。{back_guard}{mouth_guard}"
        "严禁在画面内生成任何字幕、花字、角标、价格标签、水印或分格拼图线；服装拉链开合高度与随身道具状态在 0~15 秒内保持单一锁定不变；主商品与手部展示始终位于画面垂直 18%～76% 安全区，绝不贴底边被遮挡。"
    )


def orchestrate(payload: Dict[str, Any]) -> Dict[str, Any]:
    anchor = payload.get("sku_fact_anchor") if isinstance(payload.get("sku_fact_anchor"), dict) else {}
    mv = payload.get("multiview_meta") if isinstance(payload.get("multiview_meta"), dict) else {}
    history = payload.get("sku_history") if isinstance(payload.get("sku_history"), dict) else {}
    snapshot = payload.get("visual_assets_snapshot") if isinstance(payload.get("visual_assets_snapshot"), dict) else {}

    slot_index = int(payload.get("slot_index") or 1)
    if slot_index < 1 or slot_index > 5:
        slot_index = 1
    audio_mode = _clean_text(payload.get("audio_mode") or "voiceover").lower()
    if audio_mode not in ("voiceover", "ambient_bgm"):
        audio_mode = "voiceover"

    sku_id = _clean_text(anchor.get("sku_id") or payload.get("sku_id") or "sku")
    body_zone = infer_body_zone(anchor)
    gender = infer_target_gender(anchor)
    month = int(payload.get("month") or datetime.now().month)

    used_personas = history.get("used_persona_ids") or []
    used_envs = history.get("used_env_groups") or []

    persona = _select_persona(snapshot, gender, used_personas, sku_id, slot_index)
    env = _select_env_sheet(snapshot, body_zone, used_envs, sku_id, slot_index, month)

    stage1_prompt = _build_stage1_keyframe_prompt(anchor, mv, body_zone, persona, env, slot_index)
    timeline_prompt = _build_magi2_timeline_prompt(anchor, mv, body_zone, slot_index, audio_mode)
    theme_title, _ = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])

    return {
        "version": VERSION,
        "status": "OK",
        "slot_index": slot_index,
        "direction_tag": theme_title,
        "body_zone": body_zone,
        "target_gender": persona.get("gender") or gender,
        "target_age_group": persona.get("age_group") or "youth",
        "audio_mode": audio_mode,
        "selected_persona": persona,
        "selected_env": env,
        "stage1_keyframe_plan": {
            "aspect_ratio": "9:16",
            "resolution": "2K",
            "prompt": stage1_prompt,
        },
        "magi2_timeline_prompt": timeline_prompt,
        "duration_sec": 15,
        "aspect_ratio": "9:16",
        "resolution": "1080P",
        "enhance_prompt": False,
        "generate_audio": True,
    }


def check_timeline(payload: Dict[str, Any]) -> Dict[str, Any]:
    prompt = _clean_text(payload.get("magi2_timeline_prompt") or payload.get("prompt"))
    mv = payload.get("multiview_meta") if isinstance(payload.get("multiview_meta"), dict) else {}
    has_back = bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False))
    audio_mode = _clean_text(payload.get("audio_mode") or "voiceover").lower()

    errors: List[str] = []
    for seg in ("[0.0s-3.5s]", "[3.5s-10.0s]", "[10.0s-15.0s]"):
        if seg not in prompt:
            errors.append(f"缺少时间轴分段标记 {seg}")

    if not has_back:
        bad_back = re.search(r"(?:180度转身|转身展示后背|背对镜头展示背面|完整转背)", prompt)
        if bad_back:
            errors.append(f"has_back=false 时严禁出现转背动作词「{bad_back.group(0)}」")

    if audio_mode == "voiceover":
        bad_mouth = re.search(r"(?:对着镜头开口说话|张嘴念台词|口播对口型)", prompt)
        if bad_mouth:
            errors.append(f"画外音模式下严禁触发人物开口口型词「{bad_mouth.group(0)}」")

    if "严禁" not in prompt or "字幕" not in prompt:
        errors.append("缺少禁内生画面字幕约束")

    return {
        "status": "PASS" if not errors else "FAIL",
        "passed": len(errors) == 0,
        "errors": errors,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="京东种草视频 Prompt 编排引擎")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_orch = sub.add_parser("orchestrate")
    p_orch.add_argument("--json-stdin", action="store_true")

    p_chk = sub.add_parser("check-timeline")
    p_chk.add_argument("--json-stdin", action="store_true")

    args = parser.parse_args()
    raw = sys.stdin.read()
    try:
        payload = json.loads(raw) if raw.strip() else {}
    except Exception as exc:
        print(json.dumps({"status": "FAIL", "errors": [f"JSON 解析失败: {exc}"]}, ensure_ascii=False))
        sys.exit(2)

    if args.cmd == "orchestrate":
        res = orchestrate(payload)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        sys.exit(0)
    else:
        res = check_timeline(payload)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        sys.exit(0 if res["passed"] else 2)


if __name__ == "__main__":
    main()
