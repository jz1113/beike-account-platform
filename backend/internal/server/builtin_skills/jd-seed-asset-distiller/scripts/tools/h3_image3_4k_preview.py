#!/usr/bin/env python3
"""
MiniMax-H3-Image (Image 3.0) 4K 四宫格 + 单张对比生成与 HTML 评测页构建器
- 严格只读读取贝壳数据库 novel.db 的 jd_sku_pool，绝不修改或替换任何数据库与原资产库。
- 使用 /Volumes/H/种草图文资产库（v7.0 中文分层结构，兼容旧版 03_system_assets_pack）进行 Prompt 编排。
- 输出目录独立存放在 /Volumes/H/种草图文资产库/h3_image3_4k_preview/
"""
from __future__ import annotations

import argparse
import html
import json
import os
import shutil
import sqlite3
import sys
import tarfile
from pathlib import Path
from typing import Any

_BEIKE_ROOT = Path(os.environ.get("BEIKE_PROJECT_ROOT") or (Path.home() / "Downloads" / "贝壳AIGC内容管理平台")).expanduser()
BEIKE_DB = Path(os.environ.get("BEIKE_DB_PATH") or (_BEIKE_ROOT / "backend" / "data" / "novel.db")).expanduser()
BEIKE_UPLOADS = Path(os.environ.get("BEIKE_UPLOADS_DIR") or (_BEIKE_ROOT / "backend" / "data" / "uploads")).expanduser()
ASSET_PACK_DIR = Path(os.environ.get("JD_ASSET_PACK_ROOT") or "/Volumes/H/种草图文资产库").expanduser()
ORCH_DIR = Path(
    os.environ.get("JD_ORCH_SCRIPTS_DIR")
    or (Path.home() / ".gemini" / "config" / "skills" / "jd-graphic-prompt-orchestrator" / "scripts")
).expanduser()
PREVIEW_DIR = ASSET_PACK_DIR / "h3_image3_4k_preview"
STAGE_DEFAULT = Path(
    os.environ.get("H3_PREVIEW_STAGE_DIR")
    or (Path.home() / ".gemini" / "antigravity" / "scratch" / "h3_4k_job_stage")
).expanduser()


def _resolve_multiview_path(row_id: int, multiview_json_str: str) -> Path | None:
    try:
        mv = json.loads(multiview_json_str or "{}")
    except Exception:
        return None
    if mv.get("status") != "ready" or not mv.get("url"):
        return None
    url = str(mv["url"]).strip()
    fname = Path(url.split("?", 1)[0]).name
    cand = BEIKE_UPLOADS / "jd_sku_pool" / str(row_id) / fname
    if cand.is_file():
        return cand
    sku_dir = BEIKE_UPLOADS / "jd_sku_pool" / str(row_id)
    if sku_dir.is_dir():
        for p in sorted(sku_dir.glob("multiview_*")):
            if p.is_file():
                return p
    return None


def _select_skus(cats_order: tuple[str, ...], per_cat_limit: int) -> list[dict[str, Any]]:
    con = sqlite3.connect(f"file:{BEIKE_DB}?mode=ro", uri=True)
    con.row_factory = sqlite3.Row
    rows = con.execute(
        "SELECT id, sku_id, sku_name, cat_l3, brand, props_json, multiview_json FROM jd_sku_pool ORDER BY id ASC"
    ).fetchall()
    con.close()

    by_cat: dict[str, list[dict[str, Any]]] = {c: [] for c in cats_order}
    for r in rows:
        c3 = str(r["cat_l3"] or "").strip()
        if c3 not in by_cat:
            continue
        mv_p = _resolve_multiview_path(int(r["id"]), str(r["multiview_json"] or ""))
        if mv_p is None:
            continue
        try:
            props = json.loads(r["props_json"] or "{}")
            if not isinstance(props, dict):
                props = {}
        except Exception:
            props = {}
        by_cat[c3].append({
            "db_id": int(r["id"]),
            "sku_id": str(r["sku_id"] or r["id"]),
            "sku_name": str(r["sku_name"] or ""),
            "cat_l3": c3,
            "brand": str(r["brand"] or ""),
            "props": props,
            "multiview_path": str(mv_p),
        })

    selected: list[dict[str, Any]] = []
    max_take = max((len(v) for v in by_cat.values()), default=0) if per_cat_limit <= 0 else per_cat_limit
    for idx in range(max_take):
        for c3 in cats_order:
            if idx < len(by_cat[c3]):
                selected.append(by_cat[c3][idx])
    return selected


def _resolve_single_refs(sh: dict[str, Any], mv_path: Path) -> list[Path]:
    refs: list[Path] = [mv_path]
    roles = sh.get("ref_roles") or sh.get("refs") or []
    pose_p = Path(str(sh.get("pose_path") or "")) if sh.get("pose_path") else None
    env_p = Path(str(sh.get("env_path") or "")) if sh.get("env_path") else None
    if isinstance(roles, list) and len(roles) >= 2:
        for r_item in roles[1:]:
            rs = str(r_item)
            if ("动作" in rs or "线稿" in rs or "pose" in rs.lower()) and pose_p and pose_p.is_file():
                if pose_p not in refs:
                    refs.append(pose_p)
            elif ("空镜" in rs or "场景" in rs or "env" in rs.lower()) and env_p and env_p.is_file():
                if env_p not in refs:
                    refs.append(env_p)
    if len(refs) == 1:
        if pose_p and pose_p.is_file():
            refs.append(pose_p)
        if env_p and env_p.is_file():
            refs.append(env_p)
    return refs


def cmd_prepare(args: argparse.Namespace) -> None:
    sys.path.insert(0, str(ORCH_DIR))
    import prompt_orchestrator as po

    cats_order = tuple(x.strip() for x in args.cats.split(",") if x.strip())
    skus = _select_skus(cats_order, args.per_cat)
    stage_dir = STAGE_DEFAULT
    if stage_dir.exists():
        shutil.rmtree(stage_dir)
    stage_dir.mkdir(parents=True, exist_ok=True)
    PREVIEW_DIR.mkdir(parents=True, exist_ok=True)

    jobs: list[dict[str, Any]] = []
    for s_idx, sku in enumerate(skus, 1):
        mv_path = Path(sku["multiview_path"])
        slug = f"{s_idx:03d}_sku{sku['db_id']}_{sku['sku_id']}"
        local_work = PREVIEW_DIR / slug
        local_work.mkdir(parents=True, exist_ok=True)
        refs_stage = stage_dir / "refs" / slug
        refs_stage.mkdir(parents=True, exist_ok=True)

        mv_local = local_work / f"ref_multiview{mv_path.suffix.lower()}"
        shutil.copy2(mv_path, mv_local)
        shutil.copy2(mv_path, refs_stage / mv_local.name)

        base_payload = {
            "sku_id": sku["sku_id"],
            "sku_name": sku["sku_name"],
            "collected_title": sku["sku_name"],
            "brand": sku["brand"],
            "cat_l1": "运动户外",
            "cat_l2": "",
            "cat_l3": sku["cat_l3"],
            "props": sku["props"],
            "multiview_path": str(mv_path),
            "slot_index": 1,
            "env_mode": "multi_angle",
            "lighting_style": "jd_daylight",
            "use_visual_assets": True,
            "assets_index_path": str(ASSET_PACK_DIR),
            "compose_out_dir": str(local_work / "orch_work"),
        }
        (local_work / "orch_work").mkdir(parents=True, exist_ok=True)

        res_grid = po.orchestrate_payload({**base_payload, "mode": "grid"})
        (local_work / "plan_grid.json").write_text(json.dumps(res_grid, ensure_ascii=False, indent=2), encoding="utf-8")

        grid_refs_rel: list[str] = [f"refs/{slug}/{mv_local.name}"]
        if res_grid.get("composed_pose_2x2_path"):
            p2 = Path(res_grid["composed_pose_2x2_path"])
            if p2.is_file():
                dst = local_work / f"ref_grid_pose_2x2{p2.suffix.lower()}"
                shutil.copy2(p2, dst)
                shutil.copy2(p2, refs_stage / dst.name)
                grid_refs_rel.append(f"refs/{slug}/{dst.name}")
        if res_grid.get("env_sheet_path"):
            p3 = Path(res_grid["env_sheet_path"])
            if p3.is_file():
                dst = local_work / f"ref_grid_env_2x2{p3.suffix.lower()}"
                shutil.copy2(p3, dst)
                shutil.copy2(p3, refs_stage / dst.name)
                grid_refs_rel.append(f"refs/{slug}/{dst.name}")

        res_single = po.orchestrate_payload({**base_payload, "mode": "single"})
        (local_work / "plan_single.json").write_text(json.dumps(res_single, ensure_ascii=False, indent=2), encoding="utf-8")
        sh1 = (res_single.get("shots_plan") or [{}])[0]
        single_prompt = str(sh1.get("prompt") or "")
        single_ref_paths = _resolve_single_refs(sh1, mv_path)
        single_refs_rel: list[str] = []
        for r_i, rp in enumerate(single_ref_paths):
            if r_i == 0:
                single_refs_rel.append(f"refs/{slug}/{mv_local.name}")
            else:
                tag = "pose" if r_i == 1 else "env"
                dst = local_work / f"ref_single_s1_{tag}{rp.suffix.lower()}"
                shutil.copy2(rp, dst)
                shutil.copy2(rp, refs_stage / dst.name)
                single_refs_rel.append(f"refs/{slug}/{dst.name}")

        job_meta = {
            "slug": slug,
            "db_id": sku["db_id"],
            "sku_id": sku["sku_id"],
            "sku_name": sku["sku_name"],
            "cat_l3": sku["cat_l3"],
            "brand": sku["brand"],
            "grid_prompt": str(res_grid.get("grid_prompt") or ""),
            "grid_refs": grid_refs_rel,
            "single_prompt": single_prompt,
            "single_refs": single_refs_rel,
            "seed": 42 + sku["db_id"],
        }
        (local_work / "sku_meta.json").write_text(json.dumps(job_meta, ensure_ascii=False, indent=2), encoding="utf-8")
        jobs.append(job_meta)

    (stage_dir / "jobs.json").write_text(
        json.dumps({"jobs": jobs, "cutoff": args.cutoff or ""}, ensure_ascii=False, indent=2),
        encoding="utf-8",
    )
    (stage_dir / "run_h3_4k_remote.py").write_text(REMOTE_RUNNER_CODE, encoding="utf-8")

    tgz = STAGE_DEFAULT.parent / "h3_4k_job.tar.gz"
    with tarfile.open(tgz, "w:gz") as tf:
        for fp in sorted(stage_dir.rglob("*")):
            if fp.is_file():
                tf.add(fp, arcname=fp.relative_to(stage_dir).as_posix())
    print(f"H3_4K_PREPARED: skus={len(jobs)}, tarball={tgz}, size_MB={tgz.stat().st_size/1048576:.2f}")


REMOTE_RUNNER_CODE = r'''#!/usr/bin/env python3
"""云端 PRO 6000 本机回环调用 MiniMax-H3-Image (server.py :6006) 批量生产 4K 四宫格与单张."""
import io
import json
import mimetypes
import time
import urllib.request
import uuid
from datetime import datetime
from pathlib import Path
from PIL import Image

JOB_DIR = Path("/root/autodl-tmp/h3_4k_job")
OUT_ROOT = Path("/root/autodl-tmp/outputs/h3_image3_4k_preview")
API_URL = "http://127.0.0.1:6006/edit"


def _past_cutoff(cutoff_str: str) -> bool:
    if not cutoff_str or ":" not in cutoff_str:
        return False
    hh, mm = (int(x) for x in cutoff_str.split(":", 1))
    now = datetime.now()
    return (now.hour, now.minute) >= (hh, mm)


def _call_edit(prompt: str, ref_paths: list[Path], width: int, height: int, seed: int) -> tuple[bytes, str]:
    boundary = "----H3Boundary" + uuid.uuid4().hex
    parts: list[bytes] = []

    def add_field(k: str, v: str) -> None:
        parts.append(f"--{boundary}\r\nContent-Disposition: form-data; name=\"{k}\"\r\n\r\n{v}\r\n".encode("utf-8"))

    add_field("prompt", prompt)
    add_field("width", str(width))
    add_field("height", str(height))
    add_field("seed", str(seed))
    add_field("min_generation_area", "1024")

    for rp in ref_paths:
        ctype = mimetypes.guess_type(rp.name)[0] or "image/jpeg"
        parts.append(
            f"--{boundary}\r\nContent-Disposition: form-data; name=\"images\"; filename=\"{rp.name}\"\r\nContent-Type: {ctype}\r\n\r\n".encode("utf-8")
            + rp.read_bytes()
            + b"\r\n"
        )
    parts.append(f"--{boundary}--\r\n".encode("utf-8"))
    req = urllib.request.Request(
        API_URL,
        data=b"".join(parts),
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=360) as resp:
        return resp.read(), resp.headers.get("X-Inference-Time", "")


def _save_zero_exif_jpg(raw_bytes: bytes, dst: Path) -> tuple[int, int]:
    dst.parent.mkdir(parents=True, exist_ok=True)
    with Image.open(io.BytesIO(raw_bytes)) as im:
        rgb = im.convert("RGB")
        w, h = rgb.size
        buf = io.BytesIO()
        rgb.save(buf, format="JPEG", quality=95, subsampling=0, optimize=True)
        dst.write_bytes(buf.getvalue())
        return w, h


def _generate_4k_or_fallback(prompt: str, ref_paths: list[Path], seed: int, dst: Path) -> dict:
    t0 = time.time()
    last_err = ""
    for w, h in ((2496, 3328), (2304, 3072)):
        try:
            raw, inf_h = _call_edit(prompt, ref_paths, w, h, seed)
            rw, rh = _save_zero_exif_jpg(raw, dst)
            return {
                "ok": True,
                "file": dst.name,
                "width": rw,
                "height": rh,
                "bytes": dst.stat().st_size,
                "inference_header": inf_h,
                "wall_sec": round(time.time() - t0, 2),
            }
        except Exception as exc:
            last_err = str(exc)
            print(f"  [WARN] {dst.name} {w}x{h} failed: {last_err}", flush=True)
    return {"ok": False, "error": last_err, "wall_sec": round(time.time() - t0, 2)}


def main() -> None:
    OUT_ROOT.mkdir(parents=True, exist_ok=True)
    manifest = json.loads((JOB_DIR / "jobs.json").read_text(encoding="utf-8"))
    jobs = manifest["jobs"]
    cutoff = str(manifest.get("cutoff") or "")
    print(f"[H3_4K_START] total_queued_skus={len(jobs)} cutoff={cutoff or 'NONE'}", flush=True)
    done_cnt = 0
    for j in jobs:
        if _past_cutoff(cutoff):
            print(f"[H3_4K_CUTOFF] Reached {cutoff}, stopping after {done_cnt} SKUs.", flush=True)
            break
        slug = j["slug"]
        out_dir = OUT_ROOT / slug
        out_dir.mkdir(parents=True, exist_ok=True)
        meta_p = out_dir / "gen_meta.json"
        if meta_p.is_file():
            done_cnt += 1
            continue

        grid_refs = [JOB_DIR / r for r in j["grid_refs"] if (JOB_DIR / r).is_file()]
        single_refs = [JOB_DIR / r for r in j["single_refs"] if (JOB_DIR / r).is_file()]
        print(f"[SKU] {slug} ({j['cat_l3']}) generating 4K grid + single...", flush=True)

        grid_res = _generate_4k_or_fallback(j["grid_prompt"], grid_refs, int(j["seed"]), out_dir / "grid_4k.jpg")
        if _past_cutoff(cutoff):
            meta = {"slug": slug, "grid": grid_res, "single": {"ok": False, "skipped": "cutoff_after_grid"}}
            meta_p.write_text(json.dumps(meta, ensure_ascii=False, indent=2), encoding="utf-8")
            done_cnt += 1
            break
        single_res = _generate_4k_or_fallback(j["single_prompt"], single_refs, int(j["seed"]) + 100, out_dir / "single_s1_4k.jpg")
        meta = {"slug": slug, "grid": grid_res, "single": single_res}
        meta_p.write_text(json.dumps(meta, ensure_ascii=False, indent=2), encoding="utf-8")
        done_cnt += 1
        print(f"  [DONE] {slug}: grid={grid_res.get('width')}x{grid_res.get('height')} ({grid_res.get('wall_sec')}s), single={single_res.get('width')}x{single_res.get('height')} ({single_res.get('wall_sec')}s)", flush=True)

    print(f"[H3_4K_FINISHED] done_skus={done_cnt}", flush=True)


if __name__ == "__main__":
    main()
'''


def cmd_render_html(_: argparse.Namespace) -> None:
    sys.path.insert(0, str(ORCH_DIR))
    import prompt_orchestrator as po

    cards: list[dict[str, Any]] = []
    for d in sorted(PREVIEW_DIR.iterdir()):
        if not d.is_dir() or not (d / "sku_meta.json").is_file():
            continue
        meta = json.loads((d / "sku_meta.json").read_text(encoding="utf-8"))
        gen_meta_p = d / "gen_meta.json"
        if not gen_meta_p.is_file():
            continue
        gen_meta = json.loads(gen_meta_p.read_text(encoding="utf-8"))

        grid_jpg = d / "grid_4k.jpg"
        split_rels: list[str] = []
        if grid_jpg.is_file():
            split_dir = d / "grid_splits"
            try:
                po._split_grid_2x2_pillow(grid_jpg, split_dir)
                for sp in sorted(split_dir.glob("*.*")):
                    if sp.suffix.lower() in (".jpg", ".jpeg", ".png"):
                        split_rels.append(f"{d.name}/{split_dir.name}/{sp.name}")
            except Exception as exc:
                print(f"[WARN] split-grid {d.name} failed: {exc}", flush=True)

        refs = []
        for rn, label in (
            ("ref_multiview", "商品多视图 (<Picture 1>)"),
            ("ref_grid_pose_2x2", "2×2 闭合线稿 (<Picture 2>)"),
            ("ref_grid_env_2x2", "2×2 实景空镜 (<Picture 3>)"),
            ("ref_single_s1_pose", "单图线稿 (<Picture 2>)"),
            ("ref_single_s1_env", "单图空镜 (<Picture 3>)"),
        ):
            for hit in sorted(d.glob(f"{rn}.*")):
                refs.append({"label": label, "src": f"{d.name}/{hit.name}"})
                break

        cards.append({
            "slug": d.name,
            "meta": meta,
            "gen": gen_meta,
            "grid_src": f"{d.name}/grid_4k.jpg" if grid_jpg.is_file() else "",
            "single_src": f"{d.name}/single_s1_4k.jpg" if (d / "single_s1_4k.jpg").is_file() else "",
            "split_srcs": split_rels,
            "refs": refs,
        })

    cats = sorted({c["meta"]["cat_l3"] for c in cards})
    total_grid = sum(1 for c in cards if c["grid_src"])
    total_single = sum(1 for c in cards if c["single_src"])
    wall_secs = [
        float(v)
        for c in cards
        for k in ("grid", "single")
        if isinstance(c["gen"].get(k), dict) and c["gen"][k].get("ok") and (v := c["gen"][k].get("wall_sec"))
    ]
    avg_sec = (sum(wall_secs) / len(wall_secs)) if wall_secs else 0.0

    cat_btns = [f'<button class="tab active" data-cat="ALL">全部类目 ({len(cards)})</button>']
    for ct in cats:
        cnt = sum(1 for c in cards if c["meta"]["cat_l3"] == ct)
        cat_btns.append(f'<button class="tab" data-cat="{html.escape(ct)}">{html.escape(ct)} ({cnt})</button>')

    cards_html_parts: list[str] = []
    for c in cards:
        m = c["meta"]
        g = c["gen"]
        g_info = g.get("grid") or {}
        s_info = g.get("single") or {}
        g_badge = f"{g_info.get('width','?')}×{g_info.get('height','?')} · {g_info.get('wall_sec','?')}s" if g_info.get("ok") else "未生成"
        s_badge = f"{s_info.get('width','?')}×{s_info.get('height','?')} · {s_info.get('wall_sec','?')}s" if s_info.get("ok") else "未生成"

        ref_imgs = "".join(
            f'<div class="ref-item"><img src="{html.escape(r["src"])}" loading="lazy" onclick="openLightbox(this.src)" /><span>{html.escape(r["label"])}</span></div>'
            for r in c["refs"]
        )
        splits_html = "".join(
            f'<img src="{html.escape(sp)}" loading="lazy" onclick="openLightbox(this.src)" title="切分格 {i+1}" />'
            for i, sp in enumerate(c["split_srcs"][:4])
        )
        grid_block = (
            f'<div class="pane"><h4>4K 四宫格直出 <span class="badge">{html.escape(g_badge)}</span></h4>'
            f'<img class="hero-img" src="{html.escape(c["grid_src"])}" loading="lazy" onclick="openLightbox(this.src)" />'
            + (f'<div class="splits-row">{splits_html}</div>' if splits_html else "")
            + "</div>"
            if c["grid_src"] else '<div class="pane muted">四宫格未生成</div>'
        )
        single_block = (
            f'<div class="pane"><h4>4K 单张直出 (Shot 1) <span class="badge">{html.escape(s_badge)}</span></h4>'
            f'<img class="hero-img" src="{html.escape(c["single_src"])}" loading="lazy" onclick="openLightbox(this.src)" />'
            "</div>"
            if c["single_src"] else '<div class="pane muted">单张未生成</div>'
        )
        cards_html_parts.append(f"""
        <section class="sku-card" data-cat="{html.escape(m['cat_l3'])}">
          <div class="sku-head">
            <div>
              <span class="cat-pill">{html.escape(m['cat_l3'])}</span>
              <span class="sku-id">SKU #{html.escape(str(m['sku_id']))}</span>
              <h3>{html.escape(m['sku_name'])}</h3>
            </div>
          </div>
          <div class="refs-strip">{ref_imgs}</div>
          <div class="compare-grid">{grid_block}{single_block}</div>
          <details class="prompt-box">
            <summary>查看编排 Prompt（四宫格 + 单张）</summary>
            <div class="prompt-cols">
              <div><strong>四宫格 Prompt：</strong><pre>{html.escape(m.get('grid_prompt',''))}</pre></div>
              <div><strong>单张 S1 Prompt：</strong><pre>{html.escape(m.get('single_prompt',''))}</pre></div>
            </div>
          </details>
        </section>""")

    page_html = f"""<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>MiniMax-H3-Image (Image 3.0) · 4K 四宫格与单张效果评测台</title>
<style>
  :root {{ --bg:#0d1016; --card:#161b24; --line:#262e3d; --text:#edf2f7; --muted:#94a3b8; --accent:#38bdf8; }}
  * {{ box-sizing:border-box; }}
  body {{ margin:0; font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Helvetica Neue",sans-serif; background:var(--bg); color:var(--text); }}
  header {{ padding:24px 32px; border-bottom:1px solid var(--line); background:linear-gradient(135deg,#111726,#0d1016); position:sticky; top:0; z-index:20; }}
  h1 {{ margin:0 0 8px; font-size:22px; }}
  .sub {{ color:var(--muted); font-size:13px; }}
  .stats {{ display:flex; gap:14px; flex-wrap:wrap; margin:16px 0; }}
  .stat {{ background:var(--card); border:1px solid var(--line); border-radius:10px; padding:10px 16px; min-width:140px; }}
  .stat b {{ display:block; font-size:20px; color:var(--accent); }}
  .stat span {{ font-size:12px; color:var(--muted); }}
  .tabs {{ display:flex; gap:8px; flex-wrap:wrap; }}
  .tab {{ background:#1e2533; color:var(--text); border:1px solid var(--line); border-radius:999px; padding:7px 15px; cursor:pointer; font-size:13px; }}
  .tab.active {{ background:var(--accent); color:#07131d; border-color:var(--accent); font-weight:600; }}
  main {{ max-width:1480px; margin:24px auto; padding:0 24px 60px; display:flex; flex-direction:column; gap:24px; }}
  .sku-card {{ background:var(--card); border:1px solid var(--line); border-radius:14px; padding:20px; }}
  .sku-head h3 {{ margin:8px 0 0; font-size:16px; line-height:1.4; }}
  .cat-pill {{ background:#17324a; color:#7dd3fc; padding:3px 10px; border-radius:999px; font-size:12px; font-weight:600; }}
  .sku-id {{ color:var(--muted); font-size:12px; margin-left:8px; }}
  .refs-strip {{ display:flex; gap:12px; flex-wrap:wrap; margin:14px 0; padding:12px; background:#0f131b; border-radius:10px; border:1px solid var(--line); }}
  .ref-item {{ width:128px; text-align:center; }}
  .ref-item img {{ width:128px; height:96px; object-fit:contain; background:#fff; border-radius:6px; cursor:zoom-in; }}
  .ref-item span {{ display:block; font-size:11px; color:var(--muted); margin-top:4px; }}
  .compare-grid {{ display:grid; grid-template-columns:1fr 1fr; gap:18px; }}
  @media(max-width:900px) {{ .compare-grid {{ grid-template-columns:1fr; }} }}
  .pane {{ background:#0f131b; border:1px solid var(--line); border-radius:10px; padding:14px; }}
  .pane h4 {{ margin:0 0 10px; font-size:14px; display:flex; justify-content:space-between; align-items:center; }}
  .badge {{ font-size:11px; color:#a7f3d0; background:#064e3b; padding:2px 8px; border-radius:999px; font-weight:500; }}
  .hero-img {{ width:100%; border-radius:8px; cursor:zoom-in; background:#000; }}
  .splits-row {{ display:grid; grid-template-columns:repeat(4,1fr); gap:8px; margin-top:10px; }}
  .splits-row img {{ width:100%; border-radius:6px; cursor:zoom-in; border:1px solid var(--line); }}
  .prompt-box {{ margin-top:14px; font-size:12px; color:var(--muted); }}
  .prompt-box summary {{ cursor:pointer; color:#cbd5e1; }}
  .prompt-cols {{ display:grid; grid-template-columns:1fr 1fr; gap:12px; margin-top:10px; }}
  .prompt-cols pre {{ white-space:pre-wrap; word-break:break-word; background:#0b0e14; padding:10px; border-radius:8px; border:1px solid var(--line); color:#cbd5e1; max-height:260px; overflow:auto; }}
  .lightbox {{ position:fixed; inset:0; background:rgba(0,0,0,.9); display:none; align-items:center; justify-content:center; z-index:99; padding:24px; }}
  .lightbox.open {{ display:flex; }}
  .lightbox img {{ max-width:95vw; max-height:94vh; border-radius:8px; box-shadow:0 20px 60px rgba(0,0,0,.6); }}
</style>
</head>
<body>
<header>
  <h1>MiniMax-H3-Image (Image 3.0) · 4K 四宫格与单张效果评测台</h1>
  <div class="sub">资产库来源：/Volumes/H/运动户外_精品资产库（独立隔离评测，未修改原资产库或贝壳程序数据） · 点击任意图片可 4K 原图放大</div>
  <div class="stats">
    <div class="stat"><b>{len(cards)}</b><span>已出图 SKU 数</span></div>
    <div class="stat"><b>{total_grid}</b><span>4K 四宫格图</span></div>
    <div class="stat"><b>{total_single}</b><span>4K 单张图</span></div>
    <div class="stat"><b>{avg_sec:.1f}s</b><span>单张平均生成耗时</span></div>
  </div>
  <div class="tabs">{''.join(cat_btns)}</div>
</header>
<main>{''.join(cards_html_parts)}</main>
<div id="lb" class="lightbox" onclick="this.classList.remove('open')"><img id="lb-img" src="" /></div>
<script>
function openLightbox(src) {{ document.getElementById('lb-img').src = src; document.getElementById('lb').classList.add('open'); }}
document.querySelectorAll('.tab').forEach(btn => {{
  btn.addEventListener('click', () => {{
    document.querySelectorAll('.tab').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    const cat = btn.dataset.cat;
    document.querySelectorAll('.sku-card').forEach(el => {{
      el.style.display = (cat === 'ALL' || el.dataset.cat === cat) ? 'block' : 'none';
    }});
  }});
}});
document.addEventListener('keydown', e => {{ if (e.key === 'Escape') document.getElementById('lb').classList.remove('open'); }});
</script>
</body>
</html>"""
    out_html = PREVIEW_DIR / "index.html"
    out_html.write_text(page_html, encoding="utf-8")
    print(f"HTML_RENDERED: path={out_html}, cards={len(cards)}, grid={total_grid}, single={total_single}")


def main() -> None:
    p = argparse.ArgumentParser(description="MiniMax-H3-Image (Image 3.0) 4K 四宫格与单张评测调度器")
    sub = p.add_subparsers(dest="cmd", required=True)
    sp1 = sub.add_parser("prepare")
    sp1.add_argument("--cats", default="冲锋衣裤,卫衣/套头衫,户外照明", help="逗号分隔的目标三级类目")
    sp1.add_argument("--per-cat", type=int, default=0, help="每个类目最多抽取的 SKU 数，0 表示全量")
    sp1.add_argument("--cutoff", default="", help="可选 HH:MM 硬停时间（如 23:28），留空则跑完")
    sub.add_parser("render-html")
    args = p.parse_args()
    if args.cmd == "prepare":
        cmd_prepare(args)
    else:
        cmd_render_html(args)


if __name__ == "__main__":
    main()
