#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.10"
# dependencies = [
#   "pillow>=10.0.0",
#   "numpy>=1.24.0",
# ]
# ///
"""
京东种草实拍数据清洗、全量动态资产提炼与 LoRA 炼丹工厂 CLI 入口 (distiller_tool.py · v7.2.0)

核心架构 (v7.2.0 中文分层架构 + 双轨驱动，向下兼容 v7.1 / v7.0 / v6.x 与旧版 03_system_assets_pack/)：
  - 领域模块全部收敛于 `scripts/distiller_core/`，本文件仅保留清爽的参数解析、路由分发与 `--self-test` 冒烟门禁；
  - 对外全量重导出既往公开函数符号以保持向后兼容。
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import tempfile
from pathlib import Path
from typing import Any

from PIL import Image, ImageDraw

SCRIPTS_DIR = Path(__file__).resolve().parent
SKILL_ROOT = SCRIPTS_DIR.parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import corpus_prescreener  # noqa: E402
import dynamic_distiller  # noqa: E402
import gateway_client as mvt  # noqa: E402
import v4_common  # noqa: E402
from distiller_core import (  # noqa: E402
    corpus_scanner,
    local_mac_refiner,
    lora_builder,
    pack_ops,
    pipeline_v8,
    rules_and_cards,
    schema_and_recipes,
    vision_and_cache,
)

for _mod in (schema_and_recipes, vision_and_cache, corpus_scanner, lora_builder, pack_ops):
    for _name, _obj in vars(_mod).items():
        if not _name.startswith("__"):
            globals()[_name] = _obj

SCHEMA_VERSION = "7.3.0"
PIPELINE_VERSION = schema_and_recipes.PIPELINE_VERSION


def _default_raw_corpus_root() -> str:
    return os.environ.get("JD_RAW_CORPUS_ROOT") or "/Volumes/H/运动户外"


def _default_curated_pool_root() -> str:
    return os.environ.get("JD_CURATED_POOL_ROOT") or "/Volumes/H/运动户外_精品池/在产类目"


def _default_prescreen_out_root() -> str:
    return os.environ.get("JD_PRESCREEN_DIR") or "/Volumes/H/运动户外_全库预筛_25w"


def _default_staged_400_root() -> str:
    return os.environ.get("JD_STAGED_CORPUS_ROOT") or "/Volumes/H/运动户外_待清洗素材_400套"


def _default_asset_pack_root() -> str:
    return os.environ.get("JD_ASSET_PACK_ROOT") or "/Volumes/H/种草图文资产库"


def _run_self_test() -> dict[str, Any]:
    """零 GPU / 零外部网络离线冒烟自检：验证模块导入、dry-run 蒸馏、sync-pack 拖拽追踪及强契约门禁。"""
    with tempfile.TemporaryDirectory(prefix="jd_distiller_selftest_") as td:
        root = Path(td)
        in_dir = root / "in"
        out_dir = root / "out"
        cat_dir = in_dir / "冲锋衣裤"
        cat_dir.mkdir(parents=True, exist_ok=True)
        imgs: list[Path] = []
        posts: list[dict[str, Any]] = []
        im_records: list[dict[str, Any]] = []
        for idx in range(1, 5):
            ip = cat_dir / f"p101-{idx}.jpg"
            im = Image.new("RGB", (600, 800), (130, 165, 205))
            dr = ImageDraw.Draw(im)
            dr.rectangle((0, 420, 600, 800), fill=(76, 130, 72))
            dr.rectangle((220, 250, 380, 620), fill=(95, 90, 82))
            im.save(ip, format="JPEG", quality=92)
            imgs.append(ip)
            im_records.append({
                "path": str(ip),
                "index": idx,
                "width": 600,
                "height": 800,
                "ratio": 0.75,
                "sharpness": 900.0,
                "mean_luma": 124.0,
                "warmth": 2.0,
                "has_pose": True,
                "face_count": 1,
                "is_hand_near_face": False,
                "person_area_ratio": 0.22,
                "meaningful_text_count": 0,
                "joints": {
                    "head_joint": {"confidence": 0.9, "x": 0.5, "y": 0.25},
                    "neck_1_joint": {"confidence": 0.9, "x": 0.5, "y": 0.35},
                    "left_shoulder_1_joint": {"confidence": 0.85, "x": 0.62, "y": 0.37},
                    "right_shoulder_1_joint": {"confidence": 0.85, "x": 0.38, "y": 0.37},
                    "left_foot_joint": {"confidence": 0.8, "x": 0.56, "y": 0.84},
                    "right_foot_joint": {"confidence": 0.8, "x": 0.44, "y": 0.84},
                },
                "colors": {
                    "bg_upper": "#C8CCC6",
                    "bg_side": "#A6ACA5",
                    "upper_garment": "#2A2E34",
                    "lower_garment": "#2F353B",
                    "footwear": "#D8D6D1",
                    "center": "#2A2E34",
                    "bg_lower": "#8E8A84",
                },
                "slot": "FULL_BODY",
                "shot_scale": "FULL_BODY",
                "lighting_tag": "overcast_day",
                "is_indoor": False,
                "has_seating": False,
                "style_kind": "human_body",
                "scene_tags": ["outdoor", "daily_scene"],
            })
        posts.append({
            "post_id": "p101",
            "post_uid": "冲锋衣裤/在产类目/p101",
            "post_order": 1,
            "dir": str(cat_dir),
            "tier": "在产类目",
            "cate3": "冲锋衣裤",
            "product_mode": "wearable",
            "body_zone": "upper_body",
            "gender": "male",
            "age_group": "young_adult",
            "images": im_records,
        })
        in_cache = in_dir / ".distill_cache"
        in_cache.mkdir(parents=True, exist_ok=True)
        (in_cache / "v40_scanned_posts_curated_quota.json").write_text(
            json.dumps(posts, ensure_ascii=False, indent=2), encoding="utf-8"
        )
        for st in ("gen", "analyze", "colors", "rules"):
            rules_and_cards.run_dynamic_distill(
                input_dir=in_dir,
                out_dir=out_dir,
                categories=["冲锋衣裤"],
                step=st,
                dry_run=True,
                scan_preset="curated",
                concurrency=2,
            )
        sync_res = pack_ops.sync_pack_from_disk(out_dir)
        val = sync_res.get("validation") or pack_ops.validate_dynamic_pack(out_dir)
        assert val.get("status") == "PASS", f"self-test validate failed: {val}"
        assert (out_dir / "动作" / "人物").is_dir(), "v7.3 minimal must have 动作/人物/"
        assert (out_dir / "动作" / "静物").is_dir(), "v7.3 minimal must have 动作/静物/"
        assert (out_dir / "场景" / "场景1-1.jpg").is_file(), "v7.3 minimal must have 场景/场景1-1.jpg"
        pose_rows = json.loads((out_dir / "规则" / "动作索引.json").read_text(encoding="utf-8"))
        assert pose_rows and all(
            all(r.get(k) for k in ("style_vibe", "camera_height_mode", "contact_physics_cn", "scale_anchor_cn", "candid_micro_expr_cn"))
            for r in pose_rows
        ), "pose records missing realism fields"
        assert not (SCRIPTS_DIR / "vision_probe_bin").exists(), "vision_probe_bin must not exist in scripts/"

        # 验证 dedup_poses + scene_mode="full"：重复动作跳过、纯风景仅入场景且全部保留场景全量
        in2 = root / "in_dedup"
        out2 = root / "out_dedup"
        cat2 = in2 / "跑步鞋"
        cat2.mkdir(parents=True, exist_ok=True)
        joints_base = {
            "head_joint": {"confidence": 0.9, "x": 0.5, "y": 0.25},
            "neck_1_joint": {"confidence": 0.9, "x": 0.5, "y": 0.35},
            "left_shoulder_1_joint": {"confidence": 0.85, "x": 0.62, "y": 0.37},
            "right_shoulder_1_joint": {"confidence": 0.85, "x": 0.38, "y": 0.37},
            "left_upLeg_joint": {"confidence": 0.85, "x": 0.55, "y": 0.56},
            "right_upLeg_joint": {"confidence": 0.85, "x": 0.45, "y": 0.56},
            "left_leg_joint": {"confidence": 0.82, "x": 0.55, "y": 0.72},
            "right_leg_joint": {"confidence": 0.82, "x": 0.45, "y": 0.72},
            "left_foot_joint": {"confidence": 0.80, "x": 0.56, "y": 0.86},
            "right_foot_joint": {"confidence": 0.80, "x": 0.44, "y": 0.86},
        }
        dedup_imgs = []
        for idx in range(1, 4):
            ip2 = cat2 / f"p20{idx}-1.jpg"
            im2 = Image.new("RGB", (600, 800), (110 + idx * 10, 150, 185))
            dr2 = ImageDraw.Draw(im2)
            dr2.rectangle((0, 440, 600, 800), fill=(68, 120, 72))
            if idx < 3:
                dr2.rectangle((220, 240, 380, 640), fill=(90, 88, 82))
            im2.save(ip2, format="JPEG", quality=92)
            dedup_imgs.append(ip2)
        base_colors = {
            "bg_upper": "#C2C8C0", "bg_side": "#9EA69E", "upper_garment": "#2A2E34",
            "lower_garment": "#2F353B", "footwear": "#D8D6D1", "center": "#2A2E34", "bg_lower": "#88847E",
        }
        raw_posts2 = [
            {
                "post_id": "p201", "post_uid": "跑步鞋/在产类目/p201", "post_order": 1,
                "dir": str(cat2), "tier": "在产类目", "cate3": "跑步鞋",
                "product_mode": "wearable", "body_zone": "footwear", "gender": "male", "age_group": "young_adult",
                "images": [{
                    "path": str(dedup_imgs[0]), "index": 1, "width": 600, "height": 800, "ratio": 0.75,
                    "sharpness": 950.0, "mean_luma": 128.0, "warmth": 2.0, "has_pose": True, "face_count": 1,
                    "is_hand_near_face": False, "person_area_ratio": 0.25, "fg_area_ratio": 0.25,
                    "meaningful_text_count": 0, "joints": joints_base, "colors": base_colors,
                    "dhash": "aaaaaaaaaaaaaaaa", "slot": "FULL_BODY", "shot_scale": "FULL_BODY",
                    "lighting_tag": "overcast_day", "is_indoor": False, "has_seating": False,
                    "style_kind": "human_body", "scene_tags": ["outdoor", "park"],
                }],
            },
            {
                "post_id": "p202", "post_uid": "跑步鞋/在产类目/p202", "post_order": 2,
                "dir": str(cat2), "tier": "在产类目", "cate3": "跑步鞋",
                "product_mode": "wearable", "body_zone": "footwear", "gender": "female", "age_group": "young_adult",
                "images": [
                    {
                        "path": str(dedup_imgs[1]), "index": 1, "width": 600, "height": 800, "ratio": 0.75,
                        "sharpness": 820.0, "mean_luma": 130.0, "warmth": 2.0, "has_pose": True, "face_count": 1,
                        "is_hand_near_face": False, "person_area_ratio": 0.25, "fg_area_ratio": 0.25,
                        "meaningful_text_count": 0, "joints": joints_base, "colors": base_colors,
                        "dhash": "aaaaaaaaaaaaaaaa", "slot": "FULL_BODY", "shot_scale": "FULL_BODY",
                        "lighting_tag": "overcast_day", "is_indoor": False, "has_seating": False,
                        "style_kind": "human_body", "scene_tags": ["outdoor", "street"],
                    },
                    {
                        "path": str(dedup_imgs[2]), "index": 2, "width": 600, "height": 800, "ratio": 0.75,
                        "sharpness": 900.0, "mean_luma": 135.0, "warmth": 2.0, "has_pose": False, "face_count": 0,
                        "is_hand_near_face": False, "person_area_ratio": 0.0, "fg_area_ratio": 0.03,
                        "meaningful_text_count": 0, "joints": {}, "colors": base_colors,
                        "pose_waste_reason": "pure_scenery_no_subject",
                        "dhash": "5555555555555555", "slot": "DETAIL_POV", "shot_scale": "FULL_BODY",
                        "lighting_tag": "overcast_day", "is_indoor": False, "has_seating": False,
                        "style_kind": "human_body", "scene_tags": ["outdoor", "park"],
                    },
                ],
            },
        ]
        q_posts2, q_sum2 = corpus_prescreener.select_v70_dedup_full_queue(
            raw_posts2, pose_dedup_angle=12.0, min_env_views=1, baseline_cache_paths=[], scene_mode="full",
        )
        assert q_sum2["selected_pose_tasks"] == 1, f"expected 1 dedup pose, got {q_sum2}"
        assert q_sum2["selected_env_views"] == 3, f"expected 3 full scenes, got {q_sum2}"
        in2_cache = in2 / ".distill_cache"
        in2_cache.mkdir(parents=True, exist_ok=True)
        (in2_cache / "v70_dedup_full_queue.json").write_text(json.dumps(q_posts2, ensure_ascii=False), encoding="utf-8")
        for st in ("gen", "analyze", "colors", "rules"):
            rules_and_cards.run_dynamic_distill(
                input_dir=in2, out_dir=out2, categories=["跑步鞋"],
                step=st, dry_run=True, scan_preset="dedup_poses", concurrency=2, min_scene_views=1,
            )
        sync2 = pack_ops.sync_pack_from_disk(out2)
        val2 = sync2.get("validation") or pack_ops.validate_dynamic_pack(out2)
        assert val2.get("status") == "PASS", f"dedup_poses self-test validate failed: {val2}"
        assert int(val2.get("pose_count") or 0) == 1, f"expected 1 pose generated, got {val2}"
        assert int(val2.get("env_count") or 0) == 3, f"expected 3 scenes generated, got {val2}"

        # 验证 prune_small_scene_groups 默认 min_group_views=3 准确拦截 1/2 视角残组
        # 同时验证 v8.0 源头同质预拆组 + plan_batches + local_finish(分片前置质检 -> 合库 -> 自动清分片)
        mix_2_2 = [
            {"path": "/tmp/a1.jpg", "is_indoor": True, "mean_luma": 135.0, "lighting_tag": "indoor_window", "scene_tags": ["indoor"]},
            {"path": "/tmp/a2.jpg", "is_indoor": True, "mean_luma": 130.0, "lighting_tag": "indoor_window", "scene_tags": ["indoor"]},
            {"path": "/tmp/a3.jpg", "is_indoor": False, "mean_luma": 145.0, "lighting_tag": "overcast_day", "scene_tags": ["outdoor"]},
            {"path": "/tmp/a4.jpg", "is_indoor": False, "mean_luma": 148.0, "lighting_tag": "overcast_day", "scene_tags": ["outdoor"]},
        ]
        mix_3_1 = [
            {"path": "/tmp/b1.jpg", "is_indoor": False, "mean_luma": 145.0, "lighting_tag": "overcast_day", "scene_tags": ["outdoor"]},
            {"path": "/tmp/b2.jpg", "is_indoor": False, "mean_luma": 148.0, "lighting_tag": "overcast_day", "scene_tags": ["outdoor"]},
            {"path": "/tmp/b3.jpg", "is_indoor": False, "mean_luma": 142.0, "lighting_tag": "overcast_day", "scene_tags": ["outdoor"]},
            {"path": "/tmp/b4.jpg", "is_indoor": True, "mean_luma": 120.0, "lighting_tag": "indoor_window", "scene_tags": ["indoor"]},
        ]
        kept_22 = corpus_prescreener._filter_homogeneous_prescreen_env_views(mix_2_2, min_views=3)
        kept_31 = corpus_prescreener._filter_homogeneous_prescreen_env_views(mix_3_1, min_views=3)
        assert len(kept_22) == 0, f"expected 2+2 pseudo-multi-view dropped, got {kept_22}"
        assert len(kept_31) == 3 and all(not x["is_indoor"] for x in kept_31), f"expected 3 outdoor views kept, got {kept_31}"

        # 验证 plan_batches 试洗切波
        plan_work = root / "plan_work"
        plan_cache = plan_work / ".distill_cache"
        plan_cache.mkdir(parents=True, exist_ok=True)
        (plan_cache / "v70_dedup_full_queue.json").write_text(
            json.dumps(
                [
                    {
                        "post_uid": "冲锋衣裤/p_homo_ok",
                        "cate3": "冲锋衣裤",
                        "product_mode": "wearable",
                        "_skip_env": False,
                        "images": [dict(x, _skip_pose=True, _skip_env_view=False) for x in mix_3_1],
                    },
                    {
                        "post_uid": "冲锋衣裤/p_mixed_22",
                        "cate3": "冲锋衣裤",
                        "product_mode": "wearable",
                        "_skip_env": False,
                        "images": [dict(x, _skip_pose=True, _skip_env_view=False) for x in mix_2_2],
                    },
                ],
                ensure_ascii=False,
            ),
            encoding="utf-8",
        )
        plan_res = pipeline_v8.plan_batches(
            in_dir, plan_work, library_dir=out_dir, mode="pilot", pilot_posts=2, min_scene_views=3, skip_poses="auto",
        )
        assert plan_res["total_waves"] == 1 and plan_res["total_scene_tasks"] == 3, f"expected 1 wave / 3 homogeneous scene tasks, got {plan_res}"
        assert Path(plan_res["waves"][0]["uids_file"]).is_file(), "wave uids_file missing"

        # 验证 local_finish 分片前置质检(剔除<3视角残组) -> 无损合并入主库 -> 主库 PASS -> 清理临时分片
        fin_res = pipeline_v8.local_finish(
            [out2], target_dir=out_dir, skip_vlm=True, fast_cpu_only=True, cleanup_shard=True, min_group_views=3,
        )
        assert fin_res["status"] == "PASS", f"local_finish self-test failed: {fin_res}"
        assert fin_res["shards"][0]["prune_small_scenes"]["pruned_envs"] == 3, f"expected 3 small envs pruned in shard: {fin_res}"
        assert not out2.exists(), "cleanup_shard=True should remove merged temp shard"

        return {
            "status": "PASS",
            "pipeline_version": PIPELINE_VERSION,
            "schema_version": val.get("schema_version"),
            "pose_count": val.get("pose_count"),
            "env_count": val.get("env_count"),
            "color_harmony_count": val.get("color_harmony_count"),
            "dedup_poses_full_scene_verified": {"pose_count": val2.get("pose_count"), "env_count": val2.get("env_count")},
            "v8_homo_prescreen_verified": {"mix_2_2_kept": len(kept_22), "mix_3_1_kept": len(kept_31)},
            "v8_plan_batches_verified": {"total_waves": plan_res["total_waves"], "total_scene_tasks": plan_res["total_scene_tasks"]},
            "v8_local_finish_verified": {
                "pruned_small_envs_before_merge": fin_res["shards"][0]["prune_small_scenes"]["pruned_envs"],
                "merged_validation_status": fin_res["merge_result"]["validation"]["status"],
                "shard_cleaned": not out2.exists(),
            },
        }


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(
        description=f"京东种草实拍清洗与资产治理工具 v{PIPELINE_VERSION} (数据契约 v{SCHEMA_VERSION}) —— 7 步标准清洗流水线"
    )
    p.add_argument("--self-test", action="store_true", help="运行零成本离线全流程冒烟自检")
    sub = p.add_subparsers(dest="cmd", required=False)

    # ===== v8.0 标准 7 步主干子命令 =====
    sp_v8_1 = sub.add_parser("plan-batches", help="[v8 Step 1] 本机盘点主库 + 同质>=3视角预筛 + 试洗/正式微批切波规划")
    sp_v8_1.add_argument("--input-dir", required=True, help="待预筛实拍素材根目录")
    sp_v8_1.add_argument("--work-dir", required=True, help="波次计划与暂存工作目录")
    sp_v8_1.add_argument("--library-dir", default=_default_asset_pack_root(), help="既有主资产库路径（用于穿戴动作盘点）")
    sp_v8_1.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
    sp_v8_1.add_argument("--mode", choices=["pilot", "prod"], default="prod", help="pilot=试洗30帖单波；prod=正式按批切分")
    sp_v8_1.add_argument("--batch-posts", type=int, default=180, help="正式模式每波最大帖数（默认 180，产物体积<=350MB）")
    sp_v8_1.add_argument("--pilot-posts", type=int, default=30, help="试洗模式抽样帖数（默认 30）")
    sp_v8_1.add_argument("--min-scene-views", type=int, default=3, help="源头同质空镜最少视角数（默认 3，禁用 1/2 视角）")
    sp_v8_1.add_argument("--pose-dedup-angle", type=float, default=12.0, help="14 段骨骼夹角去重阈值（默认 12.0°）")
    sp_v8_1.add_argument("--scene-mode", choices=["full", "curated"], default="full", help="场景模式（默认 full 全量保留 >=3 同质空镜）")
    sp_v8_1.add_argument("--skip-poses", choices=["auto", "on", "off"], default="auto", help="动作生图策略：auto=主库穿戴>=2000时穿搭自动跳过")
    sp_v8_1.add_argument("--force-rescan", action="store_true", help="忽略既有预筛缓存强制重扫")
    sp_v8_1.add_argument(
        "--db-path",
        default=os.environ.get("BEIKE_DB_PATH") or str(schema_and_recipes._default_beike_root() / "backend" / "data" / "novel.db"),
        help="可选贝壳 SQLite 数据库路径",
    )

    sp_v8_2 = sub.add_parser("cloud-preflight", help="[v8 Step 2] 30 秒起飞前云机全量体检（SSH测速/残流防误报/显存模型/代码热同步）")
    sp_v8_2.add_argument("--host", required=True, help="SSH 主机别名（多机可用逗号分隔，如 autodl-bjb2,autodl-h3）")
    sp_v8_2.add_argument("--remote-root", default=pipeline_v8.DEFAULT_REMOTE_ROOT, help="云端根目录（默认 /root/autodl-tmp）")
    sp_v8_2.add_argument("--min-bandwidth-mbps", type=float, default=2.0, help="最低直连下行带宽 MB/s 门禁（默认 2.0）")
    sp_v8_2.add_argument("--no-sync-scripts", action="store_true", help="仅检查不自动 rsync 同步最新脚本")
    sp_v8_2.add_argument("--allow-slow-network", action="store_true", help="低速网络仅告警不阻塞（例如无卡模式检查）")
    sp_v8_2.add_argument("--ssh-timeout", type=int, default=6, help="SSH 探测超时秒数（默认 6）")

    sp_v8_4 = sub.add_parser("cloud-pull-close", help="[v8 Step 4] 安全拉回 -> 零丢图与<3视角门禁 -> 清云保模型 -> 归档已洗原图 -> 停表")
    sp_v8_4.add_argument("--host", required=True, help="SSH 主机别名")
    sp_v8_4.add_argument("--shard-dir", required=True, help="本机分片接收目录")
    sp_v8_4.add_argument("--remote-root", default=pipeline_v8.DEFAULT_REMOTE_ROOT, help="云端根目录（默认 /root/autodl-tmp）")
    sp_v8_4.add_argument("--remote-batch-dir", default=f"{pipeline_v8.DEFAULT_REMOTE_ROOT}/{pipeline_v8.DEFAULT_REMOTE_BATCH_SUBDIR}", help="云端当前批次目录")
    sp_v8_4.add_argument("--min-scene-views", type=int, default=3, help="场景最低视角要求（默认 3，发现漏网残组自动隔离）")
    sp_v8_4.add_argument("--raw-root", default=None, help="可选原图根目录（提供后自动将本波已洗帖移入 清洗完_原图/）")
    sp_v8_4.add_argument("--washed-manifest", default=None, help="可选已洗相对目录清单 JSON（如 washed_post_rel_dirs.json）")
    sp_v8_4.add_argument("--keep-remote", action="store_true", help="拉回校验后保留云端批次目录不删除")
    sp_v8_4.add_argument("--shutdown-remote", action="store_true", help="校验清理完成后向云端发送关机命令停表")
    sp_v8_4.add_argument("--ssh-timeout", type=int, default=20, help="SSH 操作超时秒数")

    sp_v8_5 = sub.add_parser("local-finish", help="[v8 Step 5~7] 分片前置质检 -> 仅扫存活图跑本机 MLX VLM -> 无损合库 -> 可选推贝壳")
    sp_v8_5.add_argument("--shard-dir", required=True, help="待收尾分片目录（多个分片用逗号分隔）")
    sp_v8_5.add_argument("--input-dir", default=None, help="可选原图根目录（供 5B VLM 精标与色卡回溯）")
    sp_v8_5.add_argument("--target-dir", default=_default_asset_pack_root(), help="目标种草主资产库路径（传空字符串可跳过合库仅整理分片）")
    sp_v8_5.add_argument("--raw-root", default=None, help="可选原图根目录（配合 --washed-manifest 补归档）")
    sp_v8_5.add_argument("--washed-manifest", default=None, help="可选已洗相对目录清单 JSON")
    sp_v8_5.add_argument("--min-group-views", type=int, default=3, help="场景组最少视角数（默认 3）")
    sp_v8_5.add_argument("--sim-threshold", type=float, default=0.972, help="动作二次去重 SigLIP 余弦阈值（默认 0.972）")
    sp_v8_5.add_argument("--bad-margin", type=float, default=1.0, help="审景 SigLIP 缺陷阈值（默认 1.0）")
    sp_v8_5.add_argument("--vlm-url", default=pipeline_v8.DEFAULT_LOCAL_VLM_URL, help="本地 MLX VLM 服务地址（默认 http://127.0.0.1:18777）")
    sp_v8_5.add_argument("--no-auto-start-vlm", action="store_true", help="VLM 未启动时不自动拉起 local_mac_vlm_server.py")
    sp_v8_5.add_argument("--skip-vlm", action="store_true", help="跳过 5B 本地 VLM 精标阶段，仅执行 5A 治理与合库")
    sp_v8_5.add_argument("--cleanup-shard", action="store_true", help="合库强校验 PASS 后自动删除临时分片目录")
    sp_v8_5.add_argument("--push-beike", action="store_true", help="合库 PASS 后立即推送刷新贝壳平台")
    sp_v8_5.add_argument("--beike-server", default=os.environ.get("BEIKE_SERVER_URL") or "http://127.0.0.1:8080", help="贝壳平台地址")
    sp_v8_5.add_argument("--fast-cpu-only", action="store_true", help="跳过 MPS SigLIP 重排/去重/审景，仅运行纯 CPU 残组剔除与合库")
    sp_v8_5.add_argument("--dry-run", action="store_true", help="仅评估统计，不改动文件与不合库")

    def add_common_clean_args(sp: argparse.ArgumentParser) -> None:
        sp.add_argument("--raw-root", default=_default_raw_corpus_root(), help="只读原始采集图库目录")
        sp.add_argument("--out-dir", required=True, help="新建独立资产输出目录（绝不可与 raw-root 相同）")
        sp.add_argument("--index-db", default=None, help="结算单 SQLite 索引库")
        sp.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
        sp.add_argument("--limit", type=int, default=0, help="试跑或分批处理总作品上限（0=不限）")
        sp.add_argument("--per-category-limit", type=int, default=0, help="每个三级类目独立抽样上限（0=不限）")

    sp1 = sub.add_parser("calibrate-and-clean", help="先优质定标尺，再普通淘金与归因")
    add_common_clean_args(sp1)

    sp3 = sub.add_parser("prepare-lora", help="导出零文字无 EXIF 的 MiniMax-H3/Flux 独立炼丹包（轨道 B，直连精品池/预筛缓存）")
    sp3.add_argument("--out-dir", required=True, help="炼丹包输出根目录（生成 <out-dir>/lora_alchemy_pack）")
    sp3.add_argument("--input-dir", default=None, help="源素材/精品池目录（默认读取 JD_CURATED_POOL_ROOT）")
    sp3.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
    sp3.add_argument("--arch", choices=["minimax_h3", "flux", "all"], default="minimax_h3", help="目标基础模型架构（默认 minimax_h3）")
    sp3.add_argument("--resolution", type=int, default=1024, help="训练主分辨率基准（默认 1024，开启 768/1024 3:4 分桶）")
    sp3.add_argument("--max-ootd", type=int, default=200, help="OOTD 人像穿搭训练样本上限（默认 200，0=不限）")
    sp3.add_argument("--max-stilllife", type=int, default=100, help="平铺与局部静物训练样本上限（默认 100，0=不限）")
    sp3.add_argument("--refetch-original", action="store_true", help="向后兼容占位参数")
    sp3.add_argument("--check-stilllife-vlm", dest="check_stilllife_vlm", action="store_true", default=False, help="可选启用在线 VLM 复核")
    sp3.add_argument("--no-check-stilllife-vlm", dest="check_stilllife_vlm", action="store_false", help="关闭静物 VLM 复核")
    sp3.add_argument("--minimax-url", default=None)

    sp5 = sub.add_parser("export-system-zip", help="整理并打包轨道 A 视觉资产包为 jd_visual_assets_bundle.zip")
    sp5.add_argument("--out-dir", required=True, help="资产库根目录")
    sp5.add_argument("--output", default=None, help="输出 zip 路径（默认 <out-dir>/jd_visual_assets_bundle.zip）")

    sp6 = sub.add_parser("push-to-system", help="推送轨道 A 视觉资产包到贝壳平台 /api/jd/graphic/visual-assets/import-bundle")
    sp6.add_argument("--out-dir", required=True, help="资产库根目录")
    sp6.add_argument("--server", default=os.environ.get("BEIKE_SERVER_URL") or "http://127.0.0.1:8080", help="贝壳平台服务基地址")
    sp6.add_argument("--mode", choices=["zip", "local"], default="zip", help="zip=上传打包 zip；local=发送 JSON localDir")
    sp6.add_argument("--zip-path", default=None, help="可选自定义 zip 文件路径（mode=zip 时使用）")
    sp6.add_argument("--rebuild", action="store_true", help="mode=zip 时强制重新整理并打包 zip")
    sp6.add_argument("--token", default=None, help="可选 Bearer Token（也可通过 BEIKE_API_TOKEN 环境变量提供）")
    sp6.add_argument("--username", default=None, help="可选登录用户名（也可通过 BEIKE_USERNAME 环境变量提供）")
    sp6.add_argument("--password", default=None, help="可选登录密码（也可通过 BEIKE_PASSWORD 环境变量提供）")
    sp6.add_argument("--login-path", default="/api/login/account", help="登录换取 Token 的接口路径")
    sp6.add_argument("--timeout", type=int, default=120, help="HTTP 请求超时时间（秒）")
    sp6.add_argument("--replace-all", action="store_true", help="导入前先清空旧版视觉资产记录与托管文件（zip 与 local 模式均生效）")

    sp7 = sub.add_parser("export-lora-tar", help="整理并打包轨道 B lora_alchemy_pack/ 为 lora_alchemy_pack.tar.gz")
    sp7.add_argument("--out-dir", required=True, help="资产库根目录")
    sp7.add_argument("--output", default=None, help="输出 tar.gz 路径（默认 <out-dir>/lora_alchemy_pack.tar.gz）")

    sp15 = sub.add_parser("move-system-cats", help="按系统 jd_sku_pool 在产三级类目，从优质/普通各均衡物理移出并直接合并至单一类目文件夹")
    sp15.add_argument("--raw-root", default=_default_raw_corpus_root(), help="原始采集根目录")
    sp15.add_argument("--dest-dir", default=_default_staged_400_root(), help="移库目标新文件夹")
    sp15.add_argument(
        "--db-path",
        default=os.environ.get("BEIKE_DB_PATH") or str(schema_and_recipes._default_beike_root() / "backend" / "data" / "novel.db"),
        help="系统 SQLite 数据库路径",
    )
    sp15.add_argument("--per-tier-quota", type=int, default=200, help="每个档位移出的目标套数")
    sp15.add_argument("--tiers", default="优质,普通", help="逗号分隔的移库档位")
    sp15.add_argument("--allow-mutate-input", action="store_true", help="显式解锁修改/搬移输入原目录（默认安全锁拦截）")

    sp15b = sub.add_parser("merge-tiers", help="将已分档的 优质/普通 待清洗素材合并至单一类目目录，并可选迁移已有蒸馏缓存")
    sp15b.add_argument("--input-dir", required=True, help="待合并素材目录")
    sp15b.add_argument("--tiers", default="优质,普通", help="逗号分隔的待合并档位目录名")
    sp15b.add_argument("--out-dir", default="", help="可选动态资产输出根目录；若提供则在合并前自动按内容哈希迁移 .distill_cache")
    sp15b.add_argument("--force-large-pool", action="store_true", help="允许合并超过 1000 套帖子的目录")
    sp15b.add_argument("--allow-mutate-input", action="store_true", help="显式解锁合并/搬移输入原目录（默认安全锁拦截）")

    sp16 = sub.add_parser("distill-dynamic", help="全量实拍素材动态清洗引擎：#181818 BJD 线稿与同质空镜（极简语义 JSON，无冗余 .txt）")
    sp16.add_argument("--input-dir", required=True, help="待清洗实拍素材目录")
    sp16.add_argument("--out-dir", required=True, help="视觉资产包输出根目录")
    sp16.add_argument("--curated-jsonl", default=None, help="可选已有 calibrate-and-clean 输出的 curated_pool.jsonl")
    sp16.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤，支持分批增量清洗")
    sp16.add_argument("--h3-url", default="http://127.0.0.1:6006", help="远程 PRO 6000 / Colab fast_vision 服务地址")
    sp16.add_argument("--co-edit-url", default="", help="可选商业图像编辑桥地址")
    sp16.add_argument("--h3-concurrency", type=int, default=7, help="单卡最大并发槽位数")
    sp16.add_argument("--co-concurrency", type=int, default=50, help="网关桥最大并发槽位数")
    sp16.add_argument("--vlm-url", default="http://127.0.0.1:6006", help="VLM 网关或常驻 Qwen3-VL 地址")
    sp16.add_argument("--max-poses", type=int, default=0, help="最大提取线稿数量（0=不限）")
    sp16.add_argument("--max-scene-posts", type=int, default=0, help="最大提取空镜帖数（0=不限）")
    sp16.add_argument("--max-personas", type=int, default=0, help="最大提炼纯文本人设数（0=不限）")
    sp16.add_argument("--max-color-clusters", type=int, default=0, help="最大动态色系簇数量（0=不限）")
    sp16.add_argument("--pose-dedup-threshold", type=float, default=0.0, help="动作姿态去重距离阈值（0=不去重）")
    sp16.add_argument("--concurrency", type=int, default=8, help="GPU 并发请求数")
    sp16.add_argument("--step", choices=["all", "scan", "gen", "analyze", "poses", "scenes", "personas", "colors", "rules", "validate"], default="all", help="执行阶段")
    sp16.add_argument("--scan-preset", choices=["auto", "full", "raw_all", "curated", "core", "dedup_poses"], default="auto", help="预筛扫描缓存档位（raw_all=全量零去重；dedup_poses=动作严格去重+场景全量）")
    sp16.add_argument("--dry-run", action="store_true", help="仅运行扫描、去重、聚类、契约校验与占位图生成（不调用 GPU）")
    sp16.add_argument("--keep-image-cache", action="store_true", help="step=all 验收通过后保留 .distill_cache 重复中间大图")
    sp16.add_argument("--repair-broken", action="store_true", help="保留完整成品并自动检测修复缺线动作/坏空镜")
    sp16.add_argument("--defer-vlm", action="store_true", help="先高速纯生图，再由 --step analyze 集中微批分析写 JSON")
    sp16.add_argument("--verify-scenes-vlm", dest="verify_scenes_vlm", action="store_true", default=True, help="分析阶段对已生成的空镜执行批量 VLM 复检")
    sp16.add_argument("--no-verify-scenes-vlm", dest="verify_scenes_vlm", action="store_false", help="显式关闭分析阶段的空镜批量 VLM 复检")
    sp16.add_argument("--no-refresh-colors", action="store_true", help="analyze 阶段跳过渲染色卡 PNG")
    sp16.add_argument("--dashed-thirds", action="store_true", help="可选：为输出动作/静物线稿叠加浅灰 (#DADADA) 1px 虚线三分构图线（默认关闭，保持纯白净底）")
    sp16.add_argument("--min-scene-views", type=int, default=3, help="合格空镜帖最少同质视角数（默认 3，严禁 1/2 视角）")

    sp16b = sub.add_parser("prescreen", help="本机 Apple Vision 零 GPU 多核断点预筛（支持三风格分流、纯景/废片清删与骨骼去重配额缓存）")
    sp16b.add_argument("--input-dir", required=True, help="待预筛实拍素材根目录")
    sp16b.add_argument("--out-dir", required=True, help="预筛报告与缓存输出目录")
    sp16b.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤，支持新类目增量预筛")
    sp16b.add_argument(
        "--db-path",
        default=os.environ.get("BEIKE_DB_PATH") or str(schema_and_recipes._default_beike_root() / "backend" / "data" / "novel.db"),
        help="可选贝壳 SQLite 数据库路径",
    )
    sp16b.add_argument("--dedup-threshold", type=float, default=0.18, help="骨骼姿态去重阈值")
    sp16b.add_argument("--max-poses-per-cat", type=int, default=40, help="curated 配额池每类目动作上限")
    sp16b.add_argument("--max-flatlays-per-cat", type=int, default=15, help="curated 配额池每类目平铺摆拍上限")
    sp16b.add_argument("--max-scene-posts-per-cat", type=int, default=15, help="curated 配额池每类目多视角空镜帖上限")
    sp16b.add_argument("--min-env-views", type=int, default=3, help="合格空镜帖最少视角数（默认 3，禁用 1/2 视角残帖）")
    sp16b.add_argument("--min-side", type=int, default=600, help="最短边像素下限")
    sp16b.add_argument("--io-workers", type=int, default=8, help="并发 I/O 与拼图检测线程数")
    sp16b.add_argument("--vision-workers", type=int, default=6, help="并发 Apple Vision 探针批处理进程数")
    sp16b.add_argument("--only-filtered-in-summary", action="store_true", help="汇总报告仅统计本次过滤类目")
    sp16b.add_argument("--force-rescan", action="store_true", help="忽略已有类目断点缓存并强制重扫")
    sp16b.add_argument("--delete-waste", action="store_true", help="物理永久删除被筛除的废片文件")
    sp16b.add_argument("--v70-deep-rescreen", action="store_true", help="启用本机增量深度重筛与跨库去重队列")
    sp16b.add_argument("--dry-run-delete", action="store_true", help="仅导出拟删废片预览清单与样本")
    sp16b.add_argument("--pose-dedup-angle", type=float, default=12.0, help="14 段骨骼夹角去重最小平均角度差阈值")
    sp16b.add_argument("--scene-mode", choices=["curated", "full"], default="curated", help="场景模式：curated=常规空镜去重，full=场景全量保留不筛掉实景/切头/大特写")
    sp16b.add_argument("--split-folders", action="store_true", help="筛选完成后自动在输出目录下梳理出「动作」与「场景」两个文件夹（自动补齐 v7.0 深度去重）")
    sp16b.add_argument("--allow-mutate-input", action="store_true", help="显式解锁与 --delete-waste 联用删废片（默认安全锁拦截）")

    sp16c = sub.add_parser("move-curated", help="将 prescreen 选出的精品配额原图移出至独立文件夹，并按在产类目/剩余类目拆分")
    sp16c.add_argument("--prescreen-dir", required=True, help="预筛结果目录")
    sp16c.add_argument("--dest-dir", required=True, help="精品池独立输出根目录")
    sp16c.add_argument(
        "--db-path",
        default=os.environ.get("BEIKE_DB_PATH") or str(schema_and_recipes._default_beike_root() / "backend" / "data" / "novel.db"),
        help="可选贝壳 SQLite 数据库路径",
    )
    sp16c.add_argument("--core-subdir", default="在产类目", help="在产核心类目子目录名")
    sp16c.add_argument("--rest-subdir", default="剩余类目", help="其余类目子目录名")
    sp16c.add_argument("--allow-mutate-input", action="store_true", help="显式解锁物理移动输入原目录（默认安全锁拦截）")

    sp17 = sub.add_parser("validate-dynamic", help="校验中文分层动态资产包（兼容 v7.2 / v7.1 / v6.x 与旧版 03_system_assets_pack/）")
    sp17.add_argument("--out-dir", default=None, help="资产库根目录")
    sp17.add_argument("--pack-dir", default=None, help="可选：直接指定资产包目录")

    sp18 = sub.add_parser("reorganize-env-groups", help="对已产出的 env_sheets 执行同质子簇拆组与 >= 3 视角净度重整")
    sp18.add_argument("--out-dir", required=True, help="资产库根目录")
    sp18.add_argument("--min-views", type=int, default=3, help="每组最少保留的同质视角数（默认 3，禁用 1/2 视角）")

    sp19 = sub.add_parser("audit-pack", help="并发执行像素纯度 + VLM 语义双层全景体检（支持 --purge-bad 一键清坏图与缓存）")
    sp19.add_argument("--out-dir", required=True, help="资产库根目录")
    sp19.add_argument("--categories", default=None, help="可选逗号分隔三级类目过滤")
    sp19.add_argument("--vlm-url", default="http://127.0.0.1:16008", help="本地 VLM 网关桥地址")
    sp19.add_argument("--concurrency", type=int, default=12, help="并发复检线程数")
    sp19.add_argument("--purge-bad", action="store_true", help="自动清理不合格资产文件、索引条目及对应缓存")

    sp20 = sub.add_parser("upgrade-pack", help="将历史 03_system_assets_pack 原地升级为零溯源极简 JSON 契约并清除冗余文件")
    sp20.add_argument("--out-dir", required=True, help="资产库根目录")

    sp21 = sub.add_parser("normalize-wireframes", help="对全部动作/平铺线稿执行统一 #181818 BJD 画风归一化、防断线与双人裁切修复")
    sp21.add_argument("--out-dir", required=True, help="资产库根目录")
    sp21.add_argument("--concurrency", type=int, default=8, help="并发归一化线程数")
    sp21.add_argument("--dashed-thirds", action="store_true", help="可选：在归一化线稿上叠加浅灰虚线三分构图线")

    sp22 = sub.add_parser("compact-pack", help="零画质损失减存储：线稿 4:4:4 q=95 JPG + 空镜 JPG + 清理 .distill_cache 图片副本")
    sp22.add_argument("--out-dir", required=True, help="资产库根目录")
    sp22.add_argument("--prune-cache", dest="prune_cache", action="store_true", default=True, help="清理 .distill_cache 重复图片副本")
    sp22.add_argument("--keep-cache", dest="prune_cache", action="store_false", help="保留 .distill_cache 图片副本")
    sp22.add_argument("--remove-zip", action="store_true", help="同时删除冗余 jd_visual_assets_bundle.zip")
    sp22.add_argument("--concurrency", type=int, default=8, help="并发压缩线程数")

    sp23 = sub.add_parser("restore-poses-jpg", help="从只读备份一对一恢复 pose_singles 精细线条并转存无 EXIF 4:4:4 JPG")
    sp23.add_argument("--out-dir", required=True, help="资产库根目录")
    sp23.add_argument(
        "--backup-pose-dir",
        default=os.environ.get("BEIKE_BACKUP_POSE_DIR")
        or str(schema_and_recipes._default_beike_root() / "backend" / "data" / "uploads" / "jd_visual_assets" / "pose_single"),
        help="可选只读备份目录",
    )
    sp23.add_argument("--quality", type=int, default=95, help="JPEG 编码质量")
    sp23.add_argument("--concurrency", type=int, default=8, help="并发处理线程数")

    sp24 = sub.add_parser("reorganize-pack", help="将历史资产包净化并迁移重组为 v7.2 场景 8 池与动作 7 池标准结构")
    sp24.add_argument("--src-dir", required=True, help="原资产库根目录")
    sp24.add_argument("--dst-dir", required=True, help="目标新资产库根目录")
    sp24.add_argument("--purge-env-after", default="", help="可选清理该时间之后（YYYY-MM-DD HH:MM:SS）生成的空镜文件")
    sp24.add_argument("--keep-unindexed", action="store_true", help="保留未入索引的孤儿图片")
    sp24.add_argument("--keep-catless-still", action="store_true", help="保留无 cat_l3 的旧静物线稿")

    sp25 = sub.add_parser("sync-pack", help="日常维护安全同步：支持 Finder 删图、跨子目录拖拽重算分类与新增图片自动纳管")
    sp25.add_argument("--out-dir", required=True, help="资产库根目录")
    sp25.add_argument("--purge-unindexed", action="store_true", help="显式清理未入索引的新增孤儿图片（默认 False，自动纳管不删图）")
    sp25.add_argument("--layout", choices=["auto", "hierarchical", "minimal"], default="auto", help="目录布局模式：auto 自动识别、hierarchical 保留动作7池×场景8池、minimal 极简双桶")

    sp26 = sub.add_parser("merge-packs", help="将多台云显卡并行的分片中文资产包无损顺延合并至主资产库（SHA-256 幂等去重）")
    sp26.add_argument("--target-dir", required=True, help="目标主资产库根目录")
    sp26.add_argument("--shard-dirs", required=True, help="逗号分隔的分片资产包路径列表")
    sp26.add_argument("--cleanup-shards", action="store_true", help="合并校验 PASS 后自动删除分片暂存目录")
    sp26.add_argument("--min-scene-views", type=int, default=3, help="合库最低允许的场景组视角数（默认 3，禁止合入 1/2 视角）")

    sp27 = sub.add_parser("refine-poses-local", help="本机 Mac M4 (SigLIP-SO400M + 剪影特征) 零费用细分动作池为上半身/下半身并纠偏错分静物")
    sp27.add_argument("--out-dir", required=True, help="资产库根目录")
    sp27.add_argument("--batch-size", type=int, default=32, help="本地 M4 MPS 推理批大小")
    sp27.add_argument("--only-cat", default="", help="仅重新评估指定 pose_category（逗号分隔，如 human_upper）")
    sp27.add_argument("--dry-run", action="store_true", help="仅评估统计，不移动文件")

    sp28 = sub.add_parser("audit-scenes-local", help="本机 Mac M4 (SigLIP + 羽化接缝 + Vision人体探针) 零费用排查并隔离坏场景至 .quarantine_bad_scenes/")
    sp28.add_argument("--out-dir", required=True, help="资产库根目录")
    sp28.add_argument("--batch-size", type=int, default=32, help="本地 M4 MPS 推理批大小")
    sp28.add_argument("--bad-margin", type=float, default=1.0, help="SigLIP 4因子缺陷和阈值（默认 1.0）")
    sp28.add_argument("--min-group-views", type=int, default=3, help="隔离坏图后单组至少保留视角数（默认 3，不足整组隔离）")
    sp28.add_argument("--dry-run", action="store_true", help="仅评估统计，不隔离文件")

    sp29 = sub.add_parser("dedup-poses-local", help="本机 Mac M4 (SHA-256 + dHash + SigLIP + 剪影) 零费用对动作库分桶去重并安全隔离至 .quarantine_dup_poses/")
    sp29.add_argument("--out-dir", required=True, help="资产库根目录")
    sp29.add_argument("--batch-size", type=int, default=48, help="本地 M4 MPS 推理批大小")
    sp29.add_argument("--sim-threshold", type=float, default=0.972, help="SigLIP 近似重复余弦阈值（默认 0.972）")
    sp29.add_argument("--only-cat", default="", help="仅对指定 pose_category 去重（逗号分隔）")
    sp29.add_argument("--dry-run", action="store_true", help="仅评估统计，不移动文件")

    sp30 = sub.add_parser("prune-small-scene-groups", help="纯 CPU 毫秒级安全隔离 1/2 视角小场景组至 .quarantine_small_scene_groups/")
    sp30.add_argument("--out-dir", required=True, help="资产库根目录")
    sp30.add_argument("--min-group-views", type=int, default=3, help="场景组最少保留视角数（默认 3）")
    sp30.add_argument("--dry-run", action="store_true", help="仅统计分布，不隔离文件")

    sp31 = sub.add_parser("optimize-scenes-local", help="本机 Mac M4 (SigLIP + dHash + 空间RGB) 零费用对实景空镜组查重、异风格拆组为严格3~4视角并隔离重复/退化组")
    sp31.add_argument("--out-dir", required=True, help="资产库根目录")
    sp31.add_argument("--batch-size", type=int, default=48, help="本地 M4 MPS 推理批大小")
    sp31.add_argument("--intra-dup-sim", type=float, default=0.960, help="组内近似重复视角 SigLIP 余弦阈值（默认 0.960）")
    sp31.add_argument("--style-split-sim", type=float, default=0.75, help="组内异风格拆分平均相似度下限（默认 0.75）")
    sp31.add_argument("--cross-group-sim", type=float, default=0.955, help="跨组重复判定双向最大视角均似度阈值（默认 0.955）")
    sp31.add_argument("--min-group-views", type=int, default=3, help="保留空镜组最少视角数（默认 3）")
    sp31.add_argument("--max-group-views", type=int, default=4, help="保留空镜组最多视角数（默认 4，>4 自动拆为 3~4 张/组）")
    sp31.add_argument("--prefer-groups", default="", help="优先保留的原 group_id（逗号分隔或文件路径），跨组查重时优先保留")
    sp31.add_argument("--dry-run", action="store_true", help="仅评估预览查重与拆组方案，不移动文件")

    sp32 = sub.add_parser("audit-poses-local", help="本机 Mac M4 (SigLIP + 线稿几何门禁) 零费用排查并隔离畸形/倒置大头/失重杂技/残缺动作至 .quarantine_bad_poses/")
    sp32.add_argument("--out-dir", required=True, help="资产库根目录")
    sp32.add_argument("--batch-size", type=int, default=64, help="本地 M4 MPS 推理批大小")
    sp32.add_argument("--dry-run", action="store_true", help="仅评估预览，不隔离文件")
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
    if getattr(args, "self_test", False):
        res = _run_self_test()
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("status") == "PASS" else 1
    if not getattr(args, "cmd", None):
        parser.print_help()
        return 2
    _normalize_engine_args(args)

    if args.cmd == "calibrate-and-clean":
        res = corpus_scanner.cmd_calibrate_and_clean(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "prepare-lora":
        res = lora_builder.cmd_prepare_lora(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "export-system-zip":
        res = pack_ops.cmd_export_system_zip(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "push-to-system":
        res = pack_ops.cmd_push_to_system(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "export-lora-tar":
        res = lora_builder.cmd_export_lora_tar(args)
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "move-system-cats":
        if not bool(getattr(args, "allow_mutate_input", False)):
            raise PermissionError("安全锁拦截：move-system-cats 会物理移动输入原目录；请改用只读 distill-dynamic 或显式传入 --allow-mutate-input")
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
        if not bool(getattr(args, "allow_mutate_input", False)):
            raise PermissionError("安全锁拦截：merge-tiers 会物理移动输入原目录；请改用只读 distill-dynamic 或显式传入 --allow-mutate-input")
        tiers_tuple = tuple(t.strip() for t in str(args.tiers).split(",") if t.strip())
        in_dir = Path(args.input_dir).expanduser().resolve()
        out_dir_opt = Path(args.out_dir).expanduser().resolve() if str(getattr(args, "out_dir", "") or "").strip() else None
        cache_mig: dict[str, Any] = {}
        if out_dir_opt is not None and (out_dir_opt / ".distill_cache").is_dir():
            cache_mig = vision_and_cache.migrate_distill_cache_to_content_sha(
                out_dir_opt / ".distill_cache",
                in_dir,
            )
        merge_res = v4_common.merge_pool_tiers_by_category(
            pool_root=in_dir,
            tiers=tiers_tuple,
            force_large_pool=bool(getattr(args, "force_large_pool", False)),
        )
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
            v70_deep_rescreen=bool(getattr(args, "v70_deep_rescreen", False)),
            dry_run_delete=bool(getattr(args, "dry_run_delete", False)),
            pose_dedup_angle=float(getattr(args, "pose_dedup_angle", 12.0)),
            allow_mutate_input=bool(getattr(args, "allow_mutate_input", False)),
            scene_mode=str(getattr(args, "scene_mode", "curated") or "curated"),
            split_folders=bool(getattr(args, "split_folders", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "move-curated":
        res = corpus_prescreener.move_curated_pool_split(
            prescreen_dir=Path(args.prescreen_dir),
            dest_dir=Path(args.dest_dir),
            db_path=Path(args.db_path) if getattr(args, "db_path", None) else None,
            core_subdir=str(getattr(args, "core_subdir", "在产类目") or "在产类目"),
            rest_subdir=str(getattr(args, "rest_subdir", "剩余类目") or "剩余类目"),
            allow_mutate_input=bool(getattr(args, "allow_mutate_input", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "distill-dynamic":
        cat_filter = (
            [c.strip() for c in str(args.categories).split(",") if c.strip()]
            if getattr(args, "categories", None)
            else None
        )
        res = rules_and_cards.run_dynamic_distill(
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
            dashed_thirds=bool(getattr(args, "dashed_thirds", False)),
            min_scene_views=int(getattr(args, "min_scene_views", 3) or 3),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "validate-dynamic":
        raw_target = getattr(args, "pack_dir", None) or getattr(args, "out_dir", None)
        if not raw_target:
            raise ValueError("必须提供 --out-dir 或 --pack-dir")
        res = pack_ops.validate_dynamic_pack(Path(raw_target).expanduser().resolve())
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res["status"] != "PASS":
            return 1
    elif args.cmd == "reorganize-env-groups":
        res = pack_ops.reorganize_existing_env_groups(
            Path(args.out_dir).expanduser().resolve(),
            min_group_views=int(getattr(args, "min_views", 3) or 3),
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
        res = pack_ops.audit_dynamic_pack(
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
        res = pack_ops.upgrade_pack_to_v5(Path(args.out_dir).expanduser().resolve())
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "normalize-wireframes":
        res = pack_ops.normalize_pack_wireframes(
            Path(args.out_dir).expanduser().resolve(),
            concurrency=int(getattr(args, "concurrency", 8) or 8),
            dashed_thirds=bool(getattr(args, "dashed_thirds", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "compact-pack":
        res = pack_ops.compact_dynamic_pack(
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
        res = pack_ops.restore_poses_from_backup_to_jpeg(
            Path(args.out_dir).expanduser().resolve(),
            backup_pose_dir=(Path(bk_raw) if bk_raw else None),
            quality=int(getattr(args, "quality", 95) or 95),
            concurrency=int(getattr(args, "concurrency", 8) or 8),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "reorganize-pack":
        res = pack_ops.reorganize_pack_v7(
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
        res = pack_ops.sync_pack_from_disk(
            Path(args.out_dir).expanduser().resolve(),
            purge_unindexed=bool(getattr(args, "purge_unindexed", False)),
            layout_mode=str(getattr(args, "layout", "auto") or "auto"),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "merge-packs":
        shards = [Path(s.strip()).expanduser().resolve() for s in str(args.shard_dirs).split(",") if s.strip()]
        res = pack_ops.merge_dynamic_packs(
            target_dir=Path(args.target_dir).expanduser().resolve(),
            shard_dirs=shards,
            cleanup_shards=bool(getattr(args, "cleanup_shards", False)),
            min_scene_views=int(getattr(args, "min_scene_views", 3) or 3),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if isinstance(res.get("validation"), dict) and res["validation"].get("status") != "PASS":
            return 1
    elif args.cmd == "refine-poses-local":
        only_raw = str(getattr(args, "only_cat", "") or "").strip()
        only_set = {x.strip().lower() for x in only_raw.split(",") if x.strip()} if only_raw else None
        res = local_mac_refiner.refine_poses_local(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            dry_run=bool(getattr(args, "dry_run", False)),
            batch_size=int(getattr(args, "batch_size", 32) or 32),
            only_pose_categories=only_set,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "audit-scenes-local":
        res = local_mac_refiner.audit_scenes_local(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            apply_quarantine=not bool(getattr(args, "dry_run", False)),
            batch_size=int(getattr(args, "batch_size", 32) or 32),
            bad_margin=1.0 if getattr(args, "bad_margin", None) is None else float(args.bad_margin),
            min_group_views=int(getattr(args, "min_group_views", 3) or 3),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "dedup-poses-local":
        only_raw = str(getattr(args, "only_cat", "") or "").strip()
        only_set = {x.strip().lower() for x in only_raw.split(",") if x.strip()} if only_raw else None
        res = local_mac_refiner.dedup_poses_local(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            dry_run=bool(getattr(args, "dry_run", False)),
            batch_size=int(getattr(args, "batch_size", 48) or 48),
            sim_threshold=0.972 if getattr(args, "sim_threshold", None) is None else float(args.sim_threshold),
            only_pose_categories=only_set,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "prune-small-scene-groups":
        res = local_mac_refiner.prune_small_scene_groups(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            min_group_views=int(getattr(args, "min_group_views", 3) or 3),
            apply_quarantine=not bool(getattr(args, "dry_run", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "optimize-scenes-local":
        pref_raw = str(getattr(args, "prefer_groups", "") or "").strip()
        pref_set: set[str] = set()
        if pref_raw:
            pref_path = Path(pref_raw).expanduser()
            if pref_path.is_file():
                txt = pref_path.read_text(encoding="utf-8")
                if txt.lstrip().startswith("["):
                    pref_set = {str(x).strip() for x in json.loads(txt) if str(x).strip()}
                else:
                    pref_set = {tok.strip() for tok in txt.replace(",", "\n").splitlines() if tok.strip()}
            else:
                pref_set = {tok.strip() for tok in pref_raw.split(",") if tok.strip()}
        res = local_mac_refiner.optimize_scenes_local(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            dry_run=bool(getattr(args, "dry_run", False)),
            batch_size=int(getattr(args, "batch_size", 48) or 48),
            intra_dup_sim=0.960 if getattr(args, "intra_dup_sim", None) is None else float(args.intra_dup_sim),
            style_split_sim=0.75 if getattr(args, "style_split_sim", None) is None else float(args.style_split_sim),
            cross_group_sim=0.955 if getattr(args, "cross_group_sim", None) is None else float(args.cross_group_sim),
            min_group_views=int(getattr(args, "min_group_views", 3) or 3),
            max_group_views=int(getattr(args, "max_group_views", 4) or 4),
            prefer_group_ids=pref_set or None,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "audit-poses-local":
        res = local_mac_refiner.audit_poses_local(
            out_dir=Path(args.out_dir).expanduser().resolve(),
            apply_quarantine=not bool(getattr(args, "dry_run", False)),
            batch_size=int(getattr(args, "batch_size", 64) or 64),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    elif args.cmd == "plan-batches":
        cat_filter = (
            [c.strip() for c in str(args.categories).split(",") if c.strip()]
            if getattr(args, "categories", None)
            else None
        )
        res = pipeline_v8.plan_batches(
            input_dir=Path(args.input_dir),
            work_dir=Path(args.work_dir),
            library_dir=Path(args.library_dir) if str(getattr(args, "library_dir", "") or "").strip() else None,
            categories=cat_filter,
            mode=str(getattr(args, "mode", "prod") or "prod"),
            batch_posts=int(getattr(args, "batch_posts", 180) or 180),
            pilot_posts=int(getattr(args, "pilot_posts", 30) or 30),
            min_scene_views=int(getattr(args, "min_scene_views", 3) or 3),
            pose_dedup_angle=float(getattr(args, "pose_dedup_angle", 12.0) or 12.0),
            scene_mode=str(getattr(args, "scene_mode", "full") or "full"),
            skip_poses=str(getattr(args, "skip_poses", "auto") or "auto"),
            force_rescan=bool(getattr(args, "force_rescan", False)),
            db_path=Path(args.db_path) if getattr(args, "db_path", None) else None,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
    elif args.cmd == "cloud-preflight":
        hosts = [h.strip() for h in str(args.host).split(",") if h.strip()]
        res = pipeline_v8.cloud_preflight(
            hosts=hosts,
            remote_root=str(getattr(args, "remote_root", pipeline_v8.DEFAULT_REMOTE_ROOT)),
            min_bandwidth_mbps=float(getattr(args, "min_bandwidth_mbps", 2.0) or 2.0),
            sync_scripts=not bool(getattr(args, "no_sync_scripts", False)),
            allow_slow_network=bool(getattr(args, "allow_slow_network", False)),
            ssh_timeout=int(getattr(args, "ssh_timeout", 6) or 6),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "READY":
            return 1
    elif args.cmd == "cloud-pull-close":
        res = pipeline_v8.cloud_pull_close(
            host=str(args.host).strip(),
            shard_dir=Path(args.shard_dir),
            remote_root=str(getattr(args, "remote_root", pipeline_v8.DEFAULT_REMOTE_ROOT)),
            remote_batch_dir=str(getattr(args, "remote_batch_dir", "")),
            min_scene_views=int(getattr(args, "min_scene_views", 3) or 3),
            raw_root=Path(args.raw_root) if getattr(args, "raw_root", None) else None,
            washed_manifest=Path(args.washed_manifest) if getattr(args, "washed_manifest", None) else None,
            keep_remote=bool(getattr(args, "keep_remote", False)),
            shutdown_remote=bool(getattr(args, "shutdown_remote", False)),
            ssh_timeout=int(getattr(args, "ssh_timeout", 20) or 20),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") not in ("PASS", "SKIPPED_NO_REMOTE_OUT"):
            return 1
    elif args.cmd == "local-finish":
        shards = [Path(s.strip()) for s in str(args.shard_dir).split(",") if s.strip()]
        tgt_raw = str(getattr(args, "target_dir", "") or "").strip()
        res = pipeline_v8.local_finish(
            shard_dirs=shards,
            input_dir=Path(args.input_dir) if getattr(args, "input_dir", None) else None,
            target_dir=Path(tgt_raw) if tgt_raw else None,
            raw_root=Path(args.raw_root) if getattr(args, "raw_root", None) else None,
            washed_manifest=Path(args.washed_manifest) if getattr(args, "washed_manifest", None) else None,
            min_group_views=int(getattr(args, "min_group_views", 3) or 3),
            sim_threshold=0.972 if getattr(args, "sim_threshold", None) is None else float(args.sim_threshold),
            bad_margin=1.0 if getattr(args, "bad_margin", None) is None else float(args.bad_margin),
            vlm_url=str(getattr(args, "vlm_url", pipeline_v8.DEFAULT_LOCAL_VLM_URL)),
            auto_start_vlm=not bool(getattr(args, "no_auto_start_vlm", False)),
            skip_vlm=bool(getattr(args, "skip_vlm", False)),
            cleanup_shard=bool(getattr(args, "cleanup_shard", False)),
            push_beike=bool(getattr(args, "push_beike", False)),
            beike_server=str(getattr(args, "beike_server", "http://127.0.0.1:8080")),
            fast_cpu_only=bool(getattr(args, "fast_cpu_only", False)),
            dry_run=bool(getattr(args, "dry_run", False)),
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        if res.get("status") != "PASS":
            return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
