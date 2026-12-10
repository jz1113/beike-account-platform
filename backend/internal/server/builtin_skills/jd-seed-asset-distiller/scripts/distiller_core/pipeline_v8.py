"""v8.0 七步标准清洗流水线编排核心模块。

实现从本地免费备料到云端纯 GPU 生图、安全拉回收口、分片前置质检/VLM 与合库入库的闭环：
  Step 1: plan_batches       — 主库盘点 + 同质 >=3 视角源头预拆组 + 试洗/正式微批切波
  Step 2: cloud_preflight    — 30 秒起飞前 SSH 测速/防误报查残流/显存探测与代码热同步
  Step 4: cloud_pull_close   — 四合一拉回、零丢图与 <3 视角校验、清云停费、原图原子归档
  Step 5-7: local_finish     — 分片前置 5A 治理 -> 仅对存活图跑本机 MLX VLM -> 合库 -> 推贝壳
"""

from __future__ import annotations

import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from argparse import Namespace
from collections import Counter
from pathlib import Path
from typing import Any

import corpus_prescreener as cp
import v4_common
from . import local_mac_refiner, pack_ops, rules_and_cards, schema_and_recipes

DEFAULT_REMOTE_ROOT = "/root/autodl-tmp"
DEFAULT_REMOTE_BATCH_SUBDIR = "curated_batch"
DEFAULT_LOCAL_VLM_URL = "http://127.0.0.1:18777"
DEFAULT_TRACKER_URL = "http://127.0.0.1:18765"


def _inspect_library_baseline(library_dir: Path | None) -> dict[str, Any]:
    """只读盘点既有主资产库（动作、场景组、分桶分布），用于决策是否跳过穿戴动作。"""
    if library_dir is None:
        return {"exists": False, "pose_count": 0, "wearable_pose_count": 0, "object_pose_count": 0, "scene_group_count": 0, "env_count": 0}
    lib = Path(library_dir).expanduser().resolve()
    if not lib.is_dir():
        return {"exists": False, "path": str(lib), "pose_count": 0, "wearable_pose_count": 0, "object_pose_count": 0, "scene_group_count": 0, "env_count": 0}
    _, pack_dir, is_zh = pack_ops._resolve_pack_layout(lib, for_write=False)
    p_info = pack_ops._pack_paths(pack_dir, is_zh=is_zh)
    pose_idx = pack_ops._pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
    env_idx = pack_ops._pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])

    pose_cnt = 0
    wear_cnt = 0
    obj_cnt = 0
    if pose_idx.is_file():
        try:
            poses = json.loads(pose_idx.read_text(encoding="utf-8"))
            if isinstance(poses, list):
                pose_cnt = len(poses)
                obj_cnt = sum(1 for x in poses if isinstance(x, dict) and str(x.get("product_mode") or "") == "object")
                wear_cnt = pose_cnt - obj_cnt
        except Exception:
            pass
    env_cnt = 0
    group_cnt = 0
    if env_idx.is_file():
        try:
            envs = json.loads(env_idx.read_text(encoding="utf-8"))
            if isinstance(envs, list):
                env_cnt = len(envs)
                group_cnt = len({str(x.get("group_id") or x.get("scene_group_id") or "") for x in envs if isinstance(x, dict)})
        except Exception:
            pass
    return {
        "exists": True,
        "path": str(lib),
        "pose_count": pose_cnt,
        "wearable_pose_count": wear_cnt,
        "object_pose_count": obj_cnt,
        "env_count": env_cnt,
        "scene_group_count": group_cnt,
    }


def plan_batches(
    input_dir: Path,
    work_dir: Path,
    *,
    library_dir: Path | None = None,
    categories: list[str] | None = None,
    mode: str = "prod",
    batch_posts: int = 180,
    pilot_posts: int = 30,
    min_scene_views: int = 3,
    pose_dedup_angle: float = 12.0,
    scene_mode: str = "full",
    skip_poses: str = "auto",
    force_rescan: bool = False,
    db_path: Path | None = None,
) -> dict[str, Any]:
    """Step 1：本机免费盘点主库 + 同质 >=3 视角预筛 + 试洗/正式微批切波规划。"""
    t0 = time.monotonic()
    in_root = Path(input_dir).expanduser().resolve()
    out_root = Path(work_dir).expanduser().resolve()
    out_root.mkdir(parents=True, exist_ok=True)
    cache_dir = out_root / ".distill_cache"
    cache_dir.mkdir(parents=True, exist_ok=True)

    eff_mode = (mode or "prod").strip().lower()
    if eff_mode not in ("pilot", "prod"):
        raise ValueError(f"不支持的 mode: {mode}（可选 pilot/prod）")
    eff_min_views = max(1, int(min_scene_views or 3))
    eff_skip_poses_mode = (skip_poses or "auto").strip().lower()
    if eff_skip_poses_mode not in ("auto", "on", "off"):
        raise ValueError(f"不支持的 skip_poses: {skip_poses}（可选 auto/on/off）")

    lib_stats = _inspect_library_baseline(library_dir)

    queue_p = cache_dir / "v70_dedup_full_queue.json"
    scan_p = cache_dir / "v40_scanned_posts.json"
    need_prescreen = force_rescan or (not queue_p.is_file() and not scan_p.is_file())
    prescreen_res: dict[str, Any] = {}
    if need_prescreen:
        prescreen_res = cp.run_corpus_prescreen(
            input_dir=in_root,
            out_dir=out_root,
            categories=categories,
            db_path=db_path,
            min_env_views=eff_min_views,
            force_rescan=force_rescan,
            v70_deep_rescreen=(cache_dir / "prescreen_cats").is_dir(),
            pose_dedup_angle=pose_dedup_angle,
            scene_mode=scene_mode,
        )

    queue_posts: list[dict[str, Any]] = []
    if queue_p.is_file():
        queue_posts = json.loads(queue_p.read_text(encoding="utf-8"))
    elif scan_p.is_file():
        raw_posts = json.loads(scan_p.read_text(encoding="utf-8"))
        queue_posts, _ = cp.select_v70_dedup_full_queue(
            raw_posts,
            pose_dedup_angle=pose_dedup_angle,
            min_env_views=eff_min_views,
            out_cache_dir=cache_dir,
            exclude_input_dir=in_root,
            scene_mode=scene_mode,
        )
        v4_common.save_json_atomic(queue_p, queue_posts)
        v4_common.save_json_atomic(cache_dir / "v40_scanned_posts_curated_quota.json", queue_posts)

    if categories:
        norm_cats = {c.strip() for c in categories if c.strip()}
        queue_posts = [
            p for p in queue_posts
            if str(p.get("cate3") or "").strip() in norm_cats
            or str(p.get("cate3") or "").replace("/", "_").strip() in norm_cats
        ]

    # 对已加载队列再强制兜底过一次同质 >= eff_min_views 校验，确保绝对零伪多图混入
    filtered_posts: list[dict[str, Any]] = []
    for post in queue_posts:
        imgs = list(post.get("images") or [])
        if not imgs:
            continue
        p_copy = dict(post)
        env_candidates = [
            im for im in imgs
            if (not bool(im.get("_skip_env_view"))) and str(im.get("style_kind") or "") != "flatlay_still"
        ]
        if (not bool(p_copy.get("_skip_env"))) and env_candidates:
            homo_kept = cp._filter_homogeneous_prescreen_env_views(env_candidates, min_views=eff_min_views)
            homo_ids = {id(x) for x in homo_kept}
            has_flat = any(
                (not bool(im.get("_skip_env_view"))) and str(im.get("style_kind") or "") == "flatlay_still"
                for im in imgs
            )
            new_imgs: list[dict[str, Any]] = []
            for im in imgs:
                im2 = dict(im)
                if im in env_candidates and id(im) not in homo_ids:
                    im2["_skip_env_view"] = True
                if (not bool(im2.get("_skip_pose"))) or (not bool(im2.get("_skip_env_view"))):
                    new_imgs.append(im2)
            p_copy["images"] = new_imgs
            if (not homo_kept) and (not has_flat):
                p_copy["_skip_env"] = True
        else:
            p_copy["images"] = [
                dict(im) for im in imgs
                if (not bool(im.get("_skip_pose"))) or ((not bool(p_copy.get("_skip_env"))) and not bool(im.get("_skip_env_view")))
            ]
        # 仅保留至少有一轨需生图（或动作或场景）的帖子
        has_any_pose = any(not bool(im.get("_skip_pose")) for im in p_copy["images"])
        has_any_env = (not bool(p_copy.get("_skip_env"))) and any(not bool(im.get("_skip_env_view")) for im in p_copy["images"])
        if has_any_pose or has_any_env:
            filtered_posts.append(p_copy)

    all_wearable = bool(filtered_posts) and all(str(p.get("product_mode") or "wearable") == "wearable" for p in filtered_posts)
    if eff_skip_poses_mode == "on":
        eff_skip_poses = True
    elif eff_skip_poses_mode == "off":
        eff_skip_poses = False
    else:
        eff_skip_poses = all_wearable and int(lib_stats.get("wearable_pose_count") or 0) >= 2000

    if eff_skip_poses:
        runnable_posts: list[dict[str, Any]] = []
        for p in filtered_posts:
            if bool(p.get("_skip_env")):
                continue
            env_only_imgs = [dict(im, _skip_pose=True) for im in p["images"] if not bool(im.get("_skip_env_view"))]
            if env_only_imgs:
                p2 = dict(p)
                p2["images"] = env_only_imgs
                runnable_posts.append(p2)
    else:
        runnable_posts = filtered_posts

    wave_size = max(1, int(pilot_posts if eff_mode == "pilot" else batch_posts))
    target_posts = runnable_posts[:wave_size] if eff_mode == "pilot" else runnable_posts

    waves_dir = out_root / "waves"
    waves_dir.mkdir(parents=True, exist_ok=True)
    wave_summaries: list[dict[str, Any]] = []
    total_waves = max(1, (len(target_posts) + wave_size - 1) // wave_size) if target_posts else 0

    for w_idx in range(total_waves):
        chunk = target_posts[w_idx * wave_size : (w_idx + 1) * wave_size]
        w_num = w_idx + 1
        uids = [str(p.get("post_uid") or p.get("post_id") or "") for p in chunk if (p.get("post_uid") or p.get("post_id"))]
        pose_tasks = 0 if eff_skip_poses else sum(1 for p in chunk for im in p["images"] if not bool(im.get("_skip_pose")))
        scene_tasks = sum(1 for p in chunk if not bool(p.get("_skip_env")) for im in p["images"] if not bool(im.get("_skip_env_view")))
        total_tasks = pose_tasks + scene_tasks
        # 实测 1 张 5090 (Qwen-Image-2.1-Turbo 6步高画质模式) 约 ~10-13 张/分，5 卡约 ~45-55 张/分；空镜 4:4:4 q=94 约 0.95 MB/张
        est_min_1gpu = round(total_tasks / 11.5, 1)
        est_min_5gpu = round(total_tasks / 48.0, 1)
        est_cost_rmb = round((est_min_1gpu / 60.0) * 3.0, 2)
        est_pull_mb = round(pose_tasks * 0.11 + scene_tasks * 0.95, 1)

        uids_file = waves_dir / f"wave_{w_num:03d}_uids.json"
        posts_file = waves_dir / f"wave_{w_num:03d}_posts.json"
        v4_common.save_json_atomic(uids_file, uids)
        v4_common.save_json_atomic(posts_file, chunk)
        wave_summaries.append({
            "wave": w_num,
            "post_count": len(chunk),
            "pose_tasks": pose_tasks,
            "scene_tasks": scene_tasks,
            "total_gen_tasks": total_tasks,
            "est_1x5090_min": est_min_1gpu,
            "est_5x5090_min": est_min_5gpu,
            "est_cost_rmb": est_cost_rmb,
            "est_pull_mb": est_pull_mb,
            "uids_file": str(uids_file),
            "posts_file": str(posts_file),
        })

    plan_obj = {
        "pipeline_version": schema_and_recipes.PIPELINE_VERSION,
        "mode": eff_mode,
        "input_dir": str(in_root),
        "work_dir": str(out_root),
        "library_baseline": lib_stats,
        "min_scene_views": eff_min_views,
        "skip_poses_requested": eff_skip_poses_mode,
        "effective_skip_poses": eff_skip_poses,
        "total_runnable_posts": len(target_posts),
        "total_waves": len(wave_summaries),
        "total_pose_tasks": sum(w["pose_tasks"] for w in wave_summaries),
        "total_scene_tasks": sum(w["scene_tasks"] for w in wave_summaries),
        "waves": wave_summaries,
        "prescreen_summary": prescreen_res,
        "elapsed_sec": round(time.monotonic() - t0, 2),
    }
    plan_p = out_root / "batch_plan_v8.json"
    v4_common.save_json_atomic(plan_p, plan_obj)
    plan_obj["plan_file"] = str(plan_p)
    return plan_obj


def _ssh_base_args(timeout_sec: int = 8) -> list[str]:
    return [
        "ssh",
        "-o",
        "BatchMode=yes",
        "-o",
        f"ConnectTimeout={max(2, int(timeout_sec))}",
        "-o",
        "ServerAliveInterval=10",
        "-o",
        "ServerAliveCountMax=3",
    ]


def cloud_preflight(
    hosts: list[str],
    *,
    remote_root: str = DEFAULT_REMOTE_ROOT,
    min_bandwidth_mbps: float = 2.0,
    sync_scripts: bool = True,
    allow_slow_network: bool = False,
    ssh_timeout: int = 6,
) -> dict[str, Any]:
    """Step 2：30 秒起飞前云机全量体检（SSH 连通 + 带宽测速 + 零自匹配残流 + 显存模型 + 代码热同步）。"""
    t0 = time.monotonic()
    scripts_dir = Path(__file__).resolve().parents[1]
    core_dir = scripts_dir / "distiller_core"
    results: list[dict[str, Any]] = []
    all_ready = True

    for raw_host in hosts:
        host = str(raw_host or "").strip()
        if not host:
            continue
        item: dict[str, Any] = {"host": host, "reachable": False, "status": "OFFLINE", "warnings": [], "errors": []}
        try:
            probe = subprocess.run(
                _ssh_base_args(ssh_timeout) + [host, "echo OK"],
                capture_output=True,
                text=True,
                timeout=ssh_timeout + 4,
            )
            if probe.returncode != 0 or "OK" not in probe.stdout:
                item["errors"].append(f"SSH 不可达（云机可能已关机停费）: {(probe.stderr or probe.stdout).strip()[:180]}")
                results.append(item)
                all_ready = False
                continue
        except Exception as exc:
            item["errors"].append(f"SSH 超时或未开机: {exc}")
            results.append(item)
            all_ready = False
            continue

        item["reachable"] = True

        # 1) 下行带宽测速 (2 MB 样本)
        try:
            ts = time.monotonic()
            bw_proc = subprocess.run(
                _ssh_base_args(ssh_timeout) + ["-c", "aes128-gcm@openssh.com", host, "head -c 2097152 /dev/zero"],
                capture_output=True,
                timeout=15,
            )
            dt = max(0.01, time.monotonic() - ts)
            mbps = round((len(bw_proc.stdout) / (1024.0 * 1024.0)) / dt, 2)
            item["download_mbps"] = mbps
            if mbps < float(min_bandwidth_mbps):
                msg = f"当前拉回带宽仅 {mbps} MB/s (< {min_bandwidth_mbps} MB/s，疑似 365VPN 开全局代理)，请先切换智能模式或直连 seetacloud.com！"
                if allow_slow_network:
                    item["warnings"].append(msg)
                else:
                    item["errors"].append(msg)
        except Exception as exc:
            item["download_mbps"] = 0.0
            (item["warnings"] if allow_slow_network else item["errors"]).append(f"测速超时（疑似被代理卡死）: {exc}")

        # 2) 零自匹配残留进程与远端硬件/模型状态检测
        inspect_cmd = (
            f"echo '---PROCS---'; "
            f"ps -eo pid,args | grep -E '[d]istiller_tool\\.py|[r]un_remote_steps\\.sh|[u]vicorn .*fast_vision_server' | grep -vE 'pgrep|bash -c|grep -E' || true; "
            f"echo '---GPU---'; "
            f"if command -v nvidia-smi >/dev/null 2>&1; then nvidia-smi --query-gpu=name,memory.total,memory.used --format=csv,noheader,nounits || echo NO_GPU_MODE; else echo NO_GPU_MODE; fi; "
            f"echo '---MODELS---'; "
            f"if test -d {shlex.quote(remote_root + '/models')}; then du -sh {shlex.quote(remote_root + '/models')} 2>/dev/null || echo MODELS_OK; else echo MODELS_MISSING; fi; "
            f"echo '---DISK---'; "
            f"df -Pm {shlex.quote(remote_root)} | tail -n 1"
        )
        ins = subprocess.run(_ssh_base_args(ssh_timeout) + [host, inspect_cmd], capture_output=True, text=True, timeout=20)
        raw_ins = ins.stdout or ""
        sections: dict[str, str] = {}
        cur_k = ""
        for ln in raw_ins.splitlines():
            if ln.startswith("---") and ln.endswith("---"):
                cur_k = ln.strip("-")
                sections[cur_k] = ""
            elif cur_k:
                sections[cur_k] = (sections[cur_k] + "\n" + ln).strip()

        busy_txt = sections.get("PROCS", "").strip()
        item["busy_processes"] = [x for x in busy_txt.splitlines() if x.strip()]
        if item["busy_processes"]:
            item["warnings"].append(f"检测到远端存在运行中进程 ({len(item['busy_processes'])} 个)")

        gpu_lines = [x.strip() for x in sections.get("GPU", "").splitlines() if x.strip()]
        if not gpu_lines or any("NO_GPU_MODE" in g for g in gpu_lines):
            item["gpu_mode"] = "NO_GPU_MODE"
            item["recommended_engine"] = "no_gpu_pull_only"
        else:
            item["gpu_mode"] = f"{len(gpu_lines)}x_GPU"
            item["gpus"] = gpu_lines
            try:
                vram_mb = int(gpu_lines[0].split(",")[1].strip())
                item["recommended_engine"] = "Qwen-Image-2.1-Turbo_6step_1stream" if vram_mb < 48000 else "FLUX.2-klein-9B_multistream"
            except Exception:
                item["recommended_engine"] = "auto"

        models_txt = sections.get("MODELS", "")
        item["models_status"] = models_txt or "UNKNOWN"
        if "MODELS_MISSING" in models_txt:
            item["warnings"].append(f"远端未检测到 {remote_root}/models（新空机需先部署权重）")

        disk_parts = sections.get("DISK", "").split()
        avail_gb = round(int(disk_parts[3]) / 1024.0, 1) if len(disk_parts) >= 4 and disk_parts[3].isdigit() else None
        item["disk_avail_gb"] = avail_gb
        if avail_gb is not None and avail_gb < 15.0:
            item["warnings"].append(f"远端剩余空间仅 {avail_gb} GB (< 15 GB)")

        # 3) 自动热同步最新 v8.0 客户端脚本 + pro6000_server 服务端脚本与远端编译校验
        if sync_scripts:
            r_fast = f"{remote_root}/fast_distill"
            r_scripts = f"{r_fast}/scripts"
            r_core = f"{r_scripts}/distiller_core"
            srv_dir = scripts_dir / "pro6000_server"
            subprocess.run(_ssh_base_args(ssh_timeout) + [host, f"mkdir -p {shlex.quote(r_core)}"], capture_output=True, timeout=15)
            top_pys = sorted(str(p) for p in scripts_dir.glob("*.py") if p.is_file())
            core_pys = sorted(str(p) for p in core_dir.glob("*.py") if p.is_file())
            srv_files = [
                str(srv_dir / fn)
                for fn in ("fast_vision_server.py", "start_fast_vision_6006.sh", "setup_qwen_image21_pro6000.sh")
                if (srv_dir / fn).is_file()
            ]
            ssh_opt = " ".join(_ssh_base_args(ssh_timeout))
            r1 = subprocess.run(["rsync", "-az", "-e", ssh_opt, *top_pys, f"{host}:{r_scripts}/"], capture_output=True, text=True, timeout=45)
            r2 = subprocess.run(["rsync", "-az", "-e", ssh_opt, *core_pys, f"{host}:{r_core}/"], capture_output=True, text=True, timeout=45)
            r3_ok = True
            r3_err = ""
            if srv_files:
                r3 = subprocess.run(["rsync", "-az", "-e", ssh_opt, *srv_files, f"{host}:{r_fast}/"], capture_output=True, text=True, timeout=45)
                r3_ok = r3.returncode == 0
                r3_err = r3.stderr or ""
            if r1.returncode == 0 and r2.returncode == 0 and r3_ok:
                srv_compile_arg = f" {shlex.quote(r_fast)}/fast_vision_server.py" if (srv_dir / "fast_vision_server.py").is_file() else ""
                comp = subprocess.run(
                    _ssh_base_args(ssh_timeout) + [host, f"/root/miniconda3/bin/python3 -m py_compile {shlex.quote(r_scripts)}/*.py {shlex.quote(r_core)}/*.py{srv_compile_arg}"],
                    capture_output=True,
                    text=True,
                    timeout=30,
                )
                item["scripts_synced"] = comp.returncode == 0
                item["server_scripts_synced"] = bool(srv_files) and comp.returncode == 0
                if comp.returncode != 0:
                    item["errors"].append(f"远端 py_compile 失败: {(comp.stderr or comp.stdout)[:200]}")
            else:
                item["scripts_synced"] = False
                item["server_scripts_synced"] = False
                item["errors"].append(f"脚本 rsync 同步失败: {(r1.stderr or r2.stderr or r3_err)[:180]}")

        item["status"] = "READY" if not item["errors"] else "BLOCKED"
        if item["status"] != "READY":
            all_ready = False
        results.append(item)

    return {
        "pipeline_version": schema_and_recipes.PIPELINE_VERSION,
        "status": "READY" if all_ready else "ATTENTION_NEEDED",
        "hosts": results,
        "elapsed_sec": round(time.monotonic() - t0, 2),
    }


def _is_http_url(url: str) -> bool:
    parsed = urllib.parse.urlparse(str(url or "").strip())
    return parsed.scheme.lower() in ("http", "https") and bool(parsed.netloc)


def _notify_tracker_pause(tracker_url: str = DEFAULT_TRACKER_URL) -> bool:
    """优雅通知本地进度秒表看板停表（看板未启动时静默返回 False）。"""
    if not _is_http_url(tracker_url):
        return False
    try:
        req = urllib.request.Request(
            f"{tracker_url.rstrip('/')}/api/status",
            data=json.dumps({"state": "PAUSED"}).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=2.0):
            return True
    except Exception:
        return False


def _archive_washed_posts(raw_root: Path, rel_dirs: list[str], report_path: Path) -> dict[str, Any]:
    """将已洗原帖从 raw_root 原子移入 raw_root/清洗完_原图/，零碰未洗图与其他目录。"""
    archive_root = raw_root / schema_and_recipes.CLEANED_RAW_ARCHIVE_DIRNAME
    archive_root.mkdir(parents=True, exist_ok=True)
    moved = 0
    already_archived = 0
    missing_or_skipped = 0
    errors: list[str] = []

    for raw_rel in rel_dirs:
        rel = str(raw_rel or "").strip().strip("/")
        if not rel or rel.startswith(".") or ".." in Path(rel).parts:
            continue
        src = raw_root / rel
        dst = archive_root / rel
        if src.is_dir():
            if dst.exists():
                already_archived += 1
                continue
            dst.parent.mkdir(parents=True, exist_ok=True)
            try:
                shutil.move(str(src), str(dst))
                moved += 1
            except Exception as exc:
                errors.append(f"{rel}: {exc}")
        elif dst.is_dir():
            already_archived += 1
        else:
            missing_or_skipped += 1

    report = {
        "archived_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "total_in_manifest": len(rel_dirs),
        "moved_now": moved,
        "already_archived": already_archived,
        "missing_or_skipped": missing_or_skipped,
        "errors": errors,
    }
    v4_common.save_json_atomic(report_path, report)
    return report


def cloud_pull_close(
    host: str,
    shard_dir: Path,
    *,
    remote_root: str = DEFAULT_REMOTE_ROOT,
    remote_batch_dir: str = f"{DEFAULT_REMOTE_ROOT}/{DEFAULT_REMOTE_BATCH_SUBDIR}",
    min_scene_views: int = 3,
    raw_root: Path | None = None,
    washed_manifest: Path | None = None,
    keep_remote: bool = False,
    shutdown_remote: bool = False,
    ssh_timeout: int = 20,
) -> dict[str, Any]:
    """Step 4：安全拉回 -> 零丢图与 <3 视角门禁 -> 清云保模型 -> 归档已洗原图 -> 停表/可选关机。"""
    t0 = time.monotonic()
    dst_dir = Path(shard_dir).expanduser().resolve()
    for sub in ("场景", "动作", "规则", ".distill_cache"):
        (dst_dir / sub).mkdir(parents=True, exist_ok=True)

    ssh_cmd = " ".join(_ssh_base_args(ssh_timeout) + ["-c", "aes128-gcm@openssh.com"])
    out_remote = f"{remote_batch_dir.rstrip('/')}/out"

    # 1) 检查远端状态与零残留生图进程
    chk = subprocess.run(
        _ssh_base_args(ssh_timeout)
        + [
            host,
            f"test -d {shlex.quote(out_remote)} && echo EXISTS || echo MISSING; "
            f"ps -eo pid,args | grep -E '[d]istiller_tool\\.py|[r]un_remote_steps\\.sh|[u]vicorn .*fast_vision_server' | grep -vE 'pgrep|bash -c|grep -E' || true",
        ],
        capture_output=True,
        text=True,
        timeout=ssh_timeout + 10,
    )
    if chk.returncode != 0:
        raise RuntimeError(f"无法连接远端 {host}: {(chk.stderr or chk.stdout).strip()}")
    lines = [ln.strip() for ln in (chk.stdout or "").splitlines() if ln.strip()]
    if not lines or lines[0] == "MISSING":
        return {"status": "SKIPPED_NO_REMOTE_OUT", "host": host, "shard_dir": str(dst_dir)}
    if len(lines) > 1:
        raise RuntimeError(f"{host} 仍有云端生成进程在运行，拒绝拉回与清理: {lines[1:]}")

    # 2) rsync 断点全量拉回（场景 -> 规则 -> 动作 -> .distill_cache/*.json）
    for src_sub, dst_sub, extra_flags in [
        ("场景/", "场景/", ["--ignore-existing", "--delete"]),
        ("规则/", "规则/", []),
        ("动作/", "动作/", ["--ignore-existing"]),
        (".distill_cache/", ".distill_cache/", ["--ignore-existing", "--include=*.json", "--include=*.jsonl", "--exclude=*"]),
    ]:
        cmd = ["rsync", "-av", *extra_flags, "-e", ssh_cmd, f"{host}:{out_remote}/{src_sub}", f"{dst_dir}/{dst_sub}"]
        rp = subprocess.run(cmd, capture_output=True, text=True)
        if rp.returncode != 0 and src_sub != ".distill_cache/":
            raise RuntimeError(f"rsync 拉回 {src_sub} 失败: {(rp.stderr or rp.stdout)[-300:]}")

    # 3) 严格零丢图校验（本地非隐藏 .jpg >= 远端）
    cnt_proc = subprocess.run(
        _ssh_base_args(ssh_timeout)
        + [
            host,
            f"p=$(find {shlex.quote(out_remote)}/动作 -type f -name '*.jpg' ! -name '.*' 2>/dev/null | wc -l | tr -d ' '); "
            f"s=$(find {shlex.quote(out_remote)}/场景 -type f -name '*.jpg' ! -name '.*' 2>/dev/null | wc -l | tr -d ' '); "
            f"echo \"$p $s\"",
        ],
        capture_output=True,
        text=True,
        timeout=30,
    )
    r_parts = (cnt_proc.stdout or "0 0").strip().split()
    r_poses, r_scenes = int(r_parts[0]), int(r_parts[1])
    l_poses = sum(1 for p in (dst_dir / "动作").rglob("*.jpg") if p.is_file() and not p.name.startswith("."))
    l_scenes = sum(1 for p in (dst_dir / "场景").rglob("*.jpg") if p.is_file() and not p.name.startswith("."))
    if l_poses < r_poses or l_scenes < r_scenes:
        raise RuntimeError(f"[{host}] 拉回数量少于远端（动作 {l_poses}<{r_poses} 或 场景 {l_scenes}<{r_scenes}），严禁删云端！")

    for jname in ("场景索引.json", "动作索引.json", "资产清单.json"):
        jp = dst_dir / "规则" / jname
        if jp.is_file():
            json.loads(jp.read_text(encoding="utf-8"))

    # 4) 自动兜底隔离任何 < min_scene_views 的漏网残组
    eff_min_v = max(1, int(min_scene_views or 3))
    prune_res: dict[str, Any] = {}
    if (dst_dir / "规则" / "场景索引.json").is_file():
        prune_res = local_mac_refiner.prune_small_scene_groups(
            dst_dir, min_group_views=eff_min_v, apply_quarantine=True, skip_pack_validation=True,
        )

    # 5) 校验 100% 通过后安全清理云端批次目录与旧日志，严密保留 models/ 与 fast_distill/
    cloud_cleaned = False
    if not keep_remote:
        clean_cmd = (
            f"rm -rf {shlex.quote(remote_batch_dir)} {shlex.quote(remote_root + '/logs')}/*.log* && "
            f"test -d {shlex.quote(remote_root + '/models')} && test -d {shlex.quote(remote_root + '/fast_distill')}"
        )
        cl = subprocess.run(_ssh_base_args(ssh_timeout) + [host, clean_cmd], capture_output=True, text=True, timeout=30)
        if cl.returncode != 0:
            raise RuntimeError(f"云端清理后校验 models/fast_distill 失败: {(cl.stderr or cl.stdout)[:200]}")
        cloud_cleaned = True
        pull_stage = Path.home() / ".cache" / "jd-seed-asset-distiller" / "pull_stage"
        if pull_stage.exists():
            shutil.rmtree(pull_stage, ignore_errors=True)

    # 6) 归档本波已洗原图
    archive_res: dict[str, Any] = {}
    if raw_root is not None:
        raw_dir = Path(raw_root).expanduser().resolve()
        rel_dirs: list[str] = []
        if washed_manifest is not None and Path(washed_manifest).expanduser().is_file():
            m_obj = json.loads(Path(washed_manifest).expanduser().read_text(encoding="utf-8"))
            raw_list = m_obj.get("post_rel_dirs") if isinstance(m_obj, dict) else m_obj
            if isinstance(raw_list, list):
                rel_dirs = [str(x) for x in raw_list if str(x).strip()]
        else:
            def_m = dst_dir / ".distill_cache" / "deferred_vlm_manifest.json"
            if def_m.is_file():
                d_obj = json.loads(def_m.read_text(encoding="utf-8"))
                seen_rel: set[str] = set()
                for sec in ("poses", "scenes"):
                    for meta in (d_obj.get(sec) or {}).values():
                        src_img = str((meta or {}).get("src_img") or "").strip()
                        if not src_img:
                            continue
                        try:
                            p_dir = Path(src_img).resolve().parent
                            if p_dir.is_relative_to(raw_dir) and p_dir != raw_dir:
                                seen_rel.add(p_dir.relative_to(raw_dir).as_posix())
                        except Exception:
                            continue
                rel_dirs = sorted(seen_rel)
        if rel_dirs:
            archive_res = _archive_washed_posts(raw_dir, rel_dirs, dst_dir / "archive_raw_report.json")

    tracker_paused = _notify_tracker_pause()
    remote_shutdown_sent = False
    if shutdown_remote and cloud_cleaned:
        subprocess.run(
            _ssh_base_args(ssh_timeout) + [host, "nohup sh -c 'sleep 2; shutdown -h now || poweroff' >/dev/null 2>&1 &"],
            capture_output=True,
            timeout=10,
        )
        remote_shutdown_sent = True

    return {
        "pipeline_version": schema_and_recipes.PIPELINE_VERSION,
        "status": "PASS",
        "host": host,
        "shard_dir": str(dst_dir),
        "remote_counts": {"poses": r_poses, "scenes": r_scenes},
        "local_counts": {"poses": l_poses, "scenes": l_scenes},
        "prune_small_scene_res": prune_res,
        "cloud_cleaned": cloud_cleaned,
        "tracker_paused": tracker_paused,
        "remote_shutdown_sent": remote_shutdown_sent,
        "archive_report": archive_res,
        "elapsed_sec": round(time.monotonic() - t0, 2),
    }


def _prune_deferred_manifest_to_existing(shard_dir: Path) -> dict[str, int]:
    """5A 治理后裁剪 deferred_vlm_manifest.json，确保 5B 本地 VLM 仅扫存活精品图。"""
    _, pack_dir, _ = pack_ops._resolve_pack_layout(shard_dir, for_write=False)
    man_p = shard_dir / ".distill_cache" / "deferred_vlm_manifest.json"
    if not man_p.is_file():
        return {"poses_kept": 0, "poses_dropped": 0, "scenes_kept": 0, "scenes_dropped": 0}
    try:
        data = json.loads(man_p.read_text(encoding="utf-8"))
    except Exception:
        return {"poses_kept": 0, "poses_dropped": 0, "scenes_kept": 0, "scenes_dropped": 0}

    stats: dict[str, int] = {}
    for sec in ("poses", "scenes"):
        sec_map = data.get(sec)
        if not isinstance(sec_map, dict):
            stats[f"{sec}_kept"] = 0
            stats[f"{sec}_dropped"] = 0
            continue
        new_map: dict[str, Any] = {}
        dropped = 0
        for rel_k, val in sec_map.items():
            fp = pack_dir / str(rel_k).lstrip("./")
            if fp.is_file() and fp.stat().st_size > 0:
                new_map[rel_k] = val
            else:
                dropped += 1
        data[sec] = new_map
        stats[f"{sec}_kept"] = len(new_map)
        stats[f"{sec}_dropped"] = dropped

    v4_common.save_json_atomic(man_p, data)
    return stats


def _check_http_ok(url: str, timeout: float = 2.0) -> bool:
    if not _is_http_url(url):
        return False
    try:
        with urllib.request.urlopen(f"{url.rstrip('/')}/health", timeout=timeout) as resp:
            return 200 <= int(getattr(resp, "status", 200)) < 300
    except Exception:
        return False


def _maybe_start_local_vlm(vlm_url: str) -> subprocess.Popen[str] | None:
    """若本地 VLM 未运行且 Qwen3-VL-4B-4bit 环境完备，临时拉起并在完成后优雅释放内存。"""
    if _check_http_ok(vlm_url):
        return None
    venv_py = Path.home() / ".cache" / "jd-seed-asset-distiller" / "mlx-vlm-venv" / "bin" / "python"
    srv_py = Path(__file__).resolve().parents[1] / "local_mac_vlm_server.py"
    model_dir = Path.home() / ".cache" / "jd-seed-asset-distiller" / "Qwen3-VL-4B-Instruct-4bit"
    if not (venv_py.is_file() and srv_py.is_file() and model_dir.is_dir()):
        return None

    m_port = re.search(r":(\d+)(?:/|$)", vlm_url)
    port = m_port.group(1) if m_port else "18777"
    proc = subprocess.Popen(
        [str(venv_py), "-B", str(srv_py), "--host", "127.0.0.1", "--port", port],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        text=True,
    )
    deadline = time.monotonic() + 90.0
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            return None
        if _check_http_ok(vlm_url, timeout=1.5):
            return proc
        time.sleep(1.5)
    try:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait(timeout=5)
    except Exception:
        pass
    return None


def local_finish(
    shard_dirs: list[Path],
    *,
    input_dir: Path | None = None,
    target_dir: Path | None = None,
    raw_root: Path | None = None,
    washed_manifest: Path | None = None,
    min_group_views: int = 3,
    sim_threshold: float = 0.972,
    bad_margin: float = 1.0,
    vlm_url: str = DEFAULT_LOCAL_VLM_URL,
    auto_start_vlm: bool = True,
    skip_vlm: bool = False,
    cleanup_shard: bool = False,
    push_beike: bool = False,
    beike_server: str = "http://127.0.0.1:8080",
    fast_cpu_only: bool = False,
    dry_run: bool = False,
) -> dict[str, Any]:
    """Step 5~7：分片前置 5A 治理 -> 仅扫存活图跑本地 MLX VLM 5B -> 合库 Step 6 -> 推贝壳 Step 7。"""
    t0 = time.monotonic()
    eff_min_gv = max(1, int(min_group_views or 3))
    resolved_shards = [Path(s).expanduser().resolve() for s in shard_dirs]
    for sd in resolved_shards:
        if not sd.is_dir():
            raise FileNotFoundError(f"分片目录不存在: {sd}")

    shard_reports: list[dict[str, Any]] = []
    started_vlm_proc: subprocess.Popen[str] | None = None

    try:
        # Step 5A：先在每个分片内部跑轻量 MPS/CPU 治理（跳过未闭合资产包的全包 validate，只留存活精品图给 5B VLM）
        for sd in resolved_shards:
            _, pack_dir, _ = pack_ops._resolve_pack_layout(sd, for_write=False)
            p_info = pack_ops._pack_paths(pack_dir, is_zh=True)
            pose_idx = pack_ops._pick_existing_path(p_info["pose_index"], p_info["pose_index_legacy"])
            env_idx = pack_ops._pick_existing_path(p_info["env_index"], p_info["env_index_legacy"])
            has_poses = pose_idx.is_file() and bool(json.loads(pose_idx.read_text(encoding="utf-8") or "[]"))
            has_envs = env_idx.is_file() and bool(json.loads(env_idx.read_text(encoding="utf-8") or "[]"))

            s_rep: dict[str, Any] = {"shard_dir": str(sd)}
            if not fast_cpu_only:
                if has_poses:
                    s_rep["audit_poses"] = local_mac_refiner.audit_poses_local(
                        sd, apply_quarantine=(not dry_run), skip_pack_validation=True,
                    )
                    s_rep["refine_poses"] = local_mac_refiner.refine_poses_local(
                        sd, dry_run=dry_run, skip_pack_validation=True,
                    )
                    s_rep["dedup_poses"] = local_mac_refiner.dedup_poses_local(
                        sd, dry_run=dry_run, sim_threshold=sim_threshold, skip_pack_validation=True,
                    )
                if has_envs:
                    s_rep["audit_scenes"] = local_mac_refiner.audit_scenes_local(
                        sd,
                        apply_quarantine=(not dry_run),
                        bad_margin=bad_margin,
                        min_group_views=eff_min_gv,
                        skip_pack_validation=True,
                    )
            if has_envs:
                s_rep["prune_small_scenes"] = local_mac_refiner.prune_small_scene_groups(
                    sd,
                    min_group_views=eff_min_gv,
                    apply_quarantine=(not dry_run),
                    skip_pack_validation=True,
                )
            if not dry_run:
                s_rep["deferred_manifest_pruned"] = _prune_deferred_manifest_to_existing(sd)
            shard_reports.append(s_rep)

        # Step 5B：本地离线 MLX VLM 精标（仅扫 5A 后存活的精品图）
        if (not skip_vlm) and (not dry_run) and (not fast_cpu_only):
            eff_in_dir = Path(input_dir).expanduser().resolve() if input_dir is not None else (
                Path(raw_root).expanduser().resolve() if raw_root is not None else None
            )
            shards_with_def = [
                (sd, sr) for sd, sr in zip(resolved_shards, shard_reports)
                if (sd / ".distill_cache" / "deferred_vlm_manifest.json").is_file()
            ]
            if shards_with_def:
                if auto_start_vlm and (not _check_http_ok(vlm_url)):
                    started_vlm_proc = _maybe_start_local_vlm(vlm_url)
                vlm_alive = _check_http_ok(vlm_url)
                for sd, sr in shards_with_def:
                    if not vlm_alive:
                        sr["vlm_analyze"] = {"status": "SKIPPED_VLM_OFFLINE", "vlm_url": vlm_url}
                        continue
                    in_arg = eff_in_dir if eff_in_dir is not None else sd
                    sr["vlm_analyze"] = rules_and_cards.run_dynamic_distill(
                        input_dir=in_arg,
                        out_dir=sd,
                        vlm_bridge_url=vlm_url,
                        step="analyze",
                        dry_run=False,
                        scan_preset="curated",
                        min_scene_views=eff_min_gv,
                    )
                    if (sd / "规则" / "色卡矩阵.json").is_file() is False and eff_in_dir is not None:
                        rules_and_cards.run_dynamic_distill(
                            input_dir=in_arg,
                            out_dir=sd,
                            vlm_bridge_url=vlm_url,
                            step="colors",
                            dry_run=False,
                            scan_preset="curated",
                            min_scene_views=eff_min_gv,
                        )
    finally:
        if started_vlm_proc is not None:
            try:
                started_vlm_proc.terminate()
                started_vlm_proc.wait(timeout=10)
            except Exception:
                try:
                    started_vlm_proc.kill()
                except Exception:
                    pass

    # Optional: 若单独跑 local-finish 时未跑 Step 4 归档且传了 raw_root + washed_manifest
    archive_res: dict[str, Any] = {}
    if raw_root is not None and washed_manifest is not None and Path(washed_manifest).expanduser().is_file() and not dry_run:
        m_obj = json.loads(Path(washed_manifest).expanduser().read_text(encoding="utf-8"))
        rels = m_obj.get("post_rel_dirs") if isinstance(m_obj, dict) else m_obj
        if isinstance(rels, list) and rels:
            archive_res = _archive_washed_posts(
                Path(raw_root).expanduser().resolve(),
                [str(x) for x in rels if str(x).strip()],
                Path(raw_root).expanduser().resolve() / "清洗完_原图" / "archive_raw_report.json",
            )

    # Step 6：合并进种草主资产库并强校验 PASS
    merge_res: dict[str, Any] = {}
    if target_dir is not None and not dry_run:
        tgt = Path(target_dir).expanduser().resolve()
        merge_res = pack_ops.merge_dynamic_packs(
            target_dir=tgt,
            shard_dirs=resolved_shards,
            cleanup_shards=cleanup_shard,
            min_scene_views=eff_min_gv,
        )
        val = merge_res.get("validation") or {}
        if val.get("status") != "PASS":
            raise RuntimeError(f"合库后终验失败: {val.get('errors', [])[:5]}")

    # Step 7：推送贝壳 AIGC 生产平台
    push_res: dict[str, Any] = {}
    if push_beike and target_dir is not None and not dry_run:
        tgt = Path(target_dir).expanduser().resolve()
        ns = Namespace(
            out_dir=str(tgt),
            server=str(beike_server),
            mode="zip",
            zip_path=None,
            rebuild=True,
            token=None,
            username=None,
            password=None,
            login_path="/api/login/account",
            timeout=120,
            replace_all=True,
        )
        push_res = pack_ops.cmd_push_to_system(ns)

    return {
        "pipeline_version": schema_and_recipes.PIPELINE_VERSION,
        "status": "PASS",
        "shards": shard_reports,
        "archive_report": archive_res,
        "merge_result": merge_res,
        "push_result": push_res,
        "elapsed_sec": round(time.monotonic() - t0, 2),
    }
