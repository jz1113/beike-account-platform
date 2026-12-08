#!/usr/bin/env python3
"""
Google Colab 无头流式资产清洗与回传编排器 (run_colab_streaming_batch.py)

完全对齐 `run_curated_2h_batch_pro6000.sh` 的工程契约，并针对 `google-colab-cli` 传输特点做了分卷断点优化：
1. 打包本机脚本、`规则/*.json`、配额缓存及精选原图（超过 28MB 自动切片 `.tar.part_*` 通过 `colab upload` 上传，避免单请求 JSON Base64 膨胀超时）；
2. 在 Colab 会话 `/content/curated_batch` 后台启动 `remote_worker.py` 按每 1 类目微批连续生成与 VLM 分析；
3. 本机每 15 秒执行一次短 `colab exec`（兼作 Jupyter Kernel 防休眠心跳 + 进度观察），一旦某个类目完成：
   - 立即通过 `colab download` 拉回单个类目微批产物包（大包自动远端切片下载合并）；
   - 原子合入 `/Volumes/H/种草图文资产库`，运行本机 Mac `colors` + `rules` + `validate-dynamic` 校验；
   - 确认 `status == "PASS"` 后清空远端该批临时包与原图释放空间；
   - 第一阶段 (`--auto-archive 1`) 验收通过后自动把已完成类目从 `在产类目/` 归档至 `已经清洗/`；
   - 第二阶段 (`--append-only 1 --auto-archive 0`) 严禁删改 `/Volumes/H/运动户外` 内任何原始文件。
"""

from __future__ import annotations

import argparse
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path
from typing import Iterable

try:
    from PIL import Image, ImageOps
except ImportError:  # pragma: no cover
    Image = None  # type: ignore
    ImageOps = None  # type: ignore


COLAB_BIN = os.environ.get("COLAB_BIN", str(Path.home() / ".local" / "bin" / "colab"))
UV_BIN = os.environ.get("UV_BIN", str(Path.home() / ".local" / "bin" / "uv"))
SKILL_SCRIPTS_DIR = Path(__file__).resolve().parent.parent
CHUNK_BYTES = 28 * 1024 * 1024  # 28 MiB 单片上限（适配 Jupyter Contents API Base64 PUT/GET）


def _run_colab(args: list[str], *, check: bool = True, capture: bool = True, input_text: str | None = None, timeout: int = 600) -> subprocess.CompletedProcess[str]:
    cmd = [COLAB_BIN, *args]
    res = subprocess.run(
        cmd,
        input=input_text,
        text=True,
        capture_output=capture,
        timeout=timeout,
    )
    if check and res.returncode != 0:
        raise RuntimeError(
            f"colab command failed (rc={res.returncode}): {' '.join(cmd)}\n"
            f"stdout={res.stdout}\nstderr={res.stderr}"
        )
    return res


def colab_exec_py(session: str, code: str, *, timeout: float = 120.0) -> str:
    res = _run_colab(
        ["exec", "-s", session, "--timeout", str(timeout)],
        input_text=code,
        timeout=max(120, int(timeout) + 60) if timeout > 0 else 1800,
    )
    return res.stdout


def colab_upload_chunked(session: str, local_file: Path, remote_path: str, label: str) -> None:
    size = local_file.stat().st_size
    remote_dir = str(Path(remote_path).parent)
    colab_exec_py(session, f"import pathlib; pathlib.Path({remote_dir!r}).mkdir(parents=True, exist_ok=True)")
    if size <= CHUNK_BYTES:
        t0 = time.time()
        _run_colab(["upload", "-s", session, str(local_file), remote_path], timeout=600)
        print(f"  [PUSH_OK] {label} ({size/1024**2:.1f} MiB) in {time.time()-t0:.1f}s", flush=True)
        return

    t0 = time.time()
    parts_remote: list[str] = []
    with local_file.open("rb") as f, tempfile.TemporaryDirectory(prefix="colab_up_") as tmpd:
        idx = 0
        while True:
            buf = f.read(CHUNK_BYTES)
            if not buf:
                break
            part_local = Path(tmpd) / f"part_{idx:03d}"
            part_local.write_bytes(buf)
            part_remote = f"{remote_path}.part_{idx:03d}"
            for attempt in range(3):
                try:
                    _run_colab(["upload", "-s", session, str(part_local), part_remote], timeout=600)
                    break
                except Exception:
                    if attempt == 2:
                        raise
                    time.sleep(3)
            parts_remote.append(part_remote)
            print(f"  [PUSH_PART] {label} part {idx+1} ({len(buf)/1024**2:.1f} MiB)", flush=True)
            idx += 1

    merge_py = f"""
import pathlib
dst = pathlib.Path({remote_path!r})
dst.parent.mkdir(parents=True, exist_ok=True)
parts = {parts_remote!r}
with dst.open("wb") as out:
    for p in parts:
        pp = pathlib.Path(p)
        out.write(pp.read_bytes())
        pp.unlink(missing_ok=True)
print(f"MERGED {{dst}} bytes={{dst.stat().st_size}}")
"""
    colab_exec_py(session, merge_py)
    print(f"  [PUSH_OK] {label} ({size/1024**2:.1f} MiB, {len(parts_remote)} parts) in {time.time()-t0:.1f}s", flush=True)


def colab_download_chunked(session: str, remote_path: str, local_file: Path, label: str) -> None:
    local_file.parent.mkdir(parents=True, exist_ok=True)
    probe_out = colab_exec_py(
        session,
        f"""
import json, pathlib
p = pathlib.Path({remote_path!r})
print(json.dumps({{"exists": p.is_file(), "size": p.stat().st_size if p.is_file() else 0}}))
""",
    )
    info = json.loads(probe_out.strip().splitlines()[-1])
    if not info.get("exists"):
        raise FileNotFoundError(f"Remote file not found: {remote_path}")
    size = int(info["size"])
    t0 = time.time()
    if size <= CHUNK_BYTES:
        _run_colab(["download", "-s", session, remote_path, str(local_file)], timeout=600)
        print(f"  [PULL_OK] {label} ({size/1024**2:.1f} MiB) in {time.time()-t0:.1f}s", flush=True)
        return

    split_out = colab_exec_py(
        session,
        f"""
import json, pathlib
src = pathlib.Path({remote_path!r})
chunk = {CHUNK_BYTES}
parts = []
with src.open("rb") as f:
    idx = 0
    while True:
        buf = f.read(chunk)
        if not buf:
            break
        pp = pathlib.Path(f"{{src}}.dlpart_{{idx:03d}}")
        pp.write_bytes(buf)
        parts.append(str(pp))
        idx += 1
print(json.dumps(parts))
""",
    )
    parts_remote: list[str] = json.loads(split_out.strip().splitlines()[-1])
    with local_file.open("wb") as out, tempfile.TemporaryDirectory(prefix="colab_dl_") as tmpd:
        for i, pr in enumerate(parts_remote):
            pl = Path(tmpd) / f"dlpart_{i:03d}"
            for attempt in range(3):
                try:
                    _run_colab(["download", "-s", session, pr, str(pl)], timeout=600)
                    break
                except Exception:
                    if attempt == 2:
                        raise
                    time.sleep(3)
            out.write(pl.read_bytes())
    colab_exec_py(
        session,
        f"import pathlib\nfor p in {parts_remote!r}: pathlib.Path(p).unlink(missing_ok=True)",
    )
    print(f"  [PULL_OK] {label} ({size/1024**2:.1f} MiB, {len(parts_remote)} parts) in {time.time()-t0:.1f}s", flush=True)


def collect_target_categories(pool_core: Path, out_root: Path, categories_csv: str) -> list[str]:
    if categories_csv.strip():
        return [c.strip() for c in categories_csv.split(",") if c.strip()]
    import re
    cats: set[str] = set()
    mapped_tops: set[str] = set()
    jdir = pool_core / "_json"
    if jdir.is_dir():
        for jp in sorted(jdir.glob("*_parsed.json")):
            if jp.name.startswith("._"):
                continue
            try:
                jd = json.loads(jp.read_text(encoding="utf-8"))
                cdir = str(jd.get("category") or jp.stem.replace("_parsed", "")).strip()
                if not cdir or not (pool_core / cdir).is_dir():
                    continue
                mapped_tops.add(cdir)
                for it in (jd.get("items") or []):
                    fid = str(it.get("folder_id") or "").strip()
                    if not fid or not (pool_core / cdir / fid).is_dir():
                        continue
                    c3 = str(it.get("cate3") or it.get("cate2") or re.sub(r"^\d+_", "", cdir)).strip()
                    if c3:
                        cats.add(c3)
            except Exception:
                pass
    for d in sorted(pool_core.iterdir()):
        if not d.is_dir() or d.name.startswith(".") or d.name in ("已经清洗", "_json") or d.name in mapped_tops:
            continue
        cats.add(re.sub(r"^\d+_", "", d.name).strip() or d.name)
    return sorted(cats)


def collect_input_rel_files(
    pool_root: Path,
    pool_core: Path,
    out_root: Path,
    target_cats: list[str],
    upload_all_raw: bool = False,
) -> tuple[list[str], Path | None]:
    curated_cache = next(
        (
            cp for cp in (
                out_root / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
                pool_core / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
                pool_root / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
            )
            if cp.is_file()
        ),
        None,
    )
    in_files: list[str] = []
    norm_targets = {c.replace("/", "_").strip() for c in target_cats} | set(target_cats)
    if (not upload_all_raw) and curated_cache is not None:
        try:
            cached_posts = json.loads(curated_cache.read_text(encoding="utf-8"))
            seen_rels: set[str] = set()
            for post in cached_posts if isinstance(cached_posts, list) else []:
                c3 = str(post.get("cate3") or post.get("cat_l3") or "").strip()
                c_fs = c3.replace("/", "_")
                if target_cats and (c3 not in norm_targets and c_fs not in norm_targets):
                    continue
                for im in post.get("images") or []:
                    orig_p = Path(str(im.get("path") or ""))
                    hit = None
                    for cand_p in (
                        orig_p,
                        pool_core / c_fs / orig_p.name,
                        pool_core / orig_p.parent.name / orig_p.name,
                    ):
                        if cand_p.is_file() and cand_p.is_relative_to(pool_core):
                            hit = cand_p
                            break
                    if hit is not None:
                        rel = hit.relative_to(pool_core).as_posix()
                        if rel not in seen_rels:
                            seen_rels.add(rel)
                            in_files.append(rel)
            if in_files:
                print(f"[INFO] 命中精选配额缓存 {curated_cache.name} -> 精准上传 {len(in_files)} 张原图", flush=True)
        except Exception as exc:
            print(f"[WARN] 读取精选缓存失败，回退目录全扫: {exc}", flush=True)
            in_files = []

    if not in_files:
        import re
        parsed_dir_map: dict[str, str] = {}
        jdir = pool_core / "_json"
        if jdir.is_dir():
            for jp in sorted(jdir.glob("*_parsed.json")):
                if jp.name.startswith("._"):
                    continue
                try:
                    jd = json.loads(jp.read_text(encoding="utf-8"))
                    cdir = str(jd.get("category") or jp.stem.replace("_parsed", "")).strip()
                    for it in (jd.get("items") or []):
                        fid = str(it.get("folder_id") or "").strip()
                        c3 = str(it.get("cate3") or it.get("cate2") or "").strip()
                        if cdir and fid and c3:
                            parsed_dir_map[f"{cdir}/{fid}"] = c3
                except Exception:
                    pass
        for d in sorted(pool_core.iterdir()):
            if not d.is_dir() or d.name.startswith(".") or d.name == "_json":
                continue
            clean_top = re.sub(r"^\d+_", "", d.name).strip() or d.name
            if target_cats and not parsed_dir_map and d.name not in norm_targets and clean_top not in norm_targets:
                continue
            for p in sorted(d.rglob("*")):
                if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store":
                    rel_p = p.relative_to(pool_core).as_posix()
                    if target_cats and parsed_dir_map:
                        parts = rel_p.split("/")
                        hit_c3 = parsed_dir_map.get(f"{parts[0]}/{parts[1]}") if len(parts) >= 2 else None
                        if hit_c3 and hit_c3 not in norm_targets and hit_c3.replace("/", "_") not in norm_targets:
                            continue
                    in_files.append(rel_p)
    return in_files, curated_cache


def build_upload_tar(
    tar_path: Path,
    pool_core: Path,
    in_files: list[str],
    out_root: Path,
    curated_cache: Path | None,
    shrink_max_side: int = 2048,
) -> dict[str, int]:
    counts = {"scripts": 0, "rules": 0, "inputs": 0, "cache": 0}
    with tarfile.open(tar_path, "w") as tf:
        # 1) scripts/*.py + scripts/distiller_core/*.py
        for py in sorted(SKILL_SCRIPTS_DIR.glob("*.py")):
            tf.add(py, arcname=f"fast_distill/scripts/{py.name}", recursive=False)
            counts["scripts"] += 1
        core_dir = SKILL_SCRIPTS_DIR / "distiller_core"
        if core_dir.is_dir():
            for py in sorted(core_dir.glob("*.py")):
                tf.add(py, arcname=f"fast_distill/scripts/distiller_core/{py.name}", recursive=False)
                counts["scripts"] += 1

        # 2) out/规则/*.json + 资产清单.json
        for cand in [out_root / "资产清单.json", *(sorted((out_root / "规则").rglob("*")) if (out_root / "规则").is_dir() else [])]:
            if cand.is_file() and not cand.name.startswith("._") and cand.name != ".DS_Store":
                rel = cand.relative_to(out_root).as_posix()
                tf.add(cand, arcname=f"curated_batch/out/{rel}", recursive=False)
                counts["rules"] += 1

        # 3) 配额缓存与 _json 类目映射（原目录只读打包）
        if (pool_core / "_json").is_dir():
            for jp in sorted((pool_core / "_json").glob("*_parsed.json")):
                if jp.is_file() and not jp.name.startswith("._"):
                    tf.add(jp, arcname=f"curated_batch/input/_json/{jp.name}", recursive=False)
        if curated_cache is not None and curated_cache.is_file():
            tf.add(
                curated_cache,
                arcname="curated_batch/input/.distill_cache/v40_scanned_posts_curated_quota.json",
                recursive=False,
            )
            counts["cache"] += 1

        # 4) 原图（>650KB 时无损观感缩边至 2048px）
        for rel in in_files:
            fp = pool_core / rel
            if not fp.is_file():
                continue
            arc = f"curated_batch/input/{rel}"
            if shrink_max_side > 0 and Image is not None and fp.suffix.lower() in (".jpg", ".jpeg", ".png", ".webp") and fp.stat().st_size > 650_000:
                try:
                    raw = fp.read_bytes()
                    with Image.open(io.BytesIO(raw)) as im:
                        im = ImageOps.exif_transpose(im).convert("RGB")
                        if max(im.size) > shrink_max_side:
                            im.thumbnail((shrink_max_side, shrink_max_side), Image.Resampling.LANCZOS)
                        buf = io.BytesIO()
                        im.save(buf, format="JPEG", quality=93, subsampling=0)
                        data = buf.getvalue()
                        if len(data) < len(raw):
                            ti = tarfile.TarInfo(name=arc)
                            ti.size = len(data)
                            ti.mtime = int(fp.stat().st_mtime)
                            tf.addfile(ti, io.BytesIO(data))
                            counts["inputs"] += 1
                            continue
                except Exception:
                    pass
            tf.add(fp, arcname=arc, recursive=False)
            counts["inputs"] += 1
    return counts


REMOTE_WORKER_PY = r'''#!/usr/bin/env python3
import json
import os
import shutil
import subprocess
import sys
import tarfile
import time
from pathlib import Path

in_dir = Path(sys.argv[1])
out_dir = Path(sys.argv[2])
ready_root = Path(sys.argv[3])
cats = [c.strip() for c in sys.argv[4].split(",") if c.strip()]
batch_sz = max(1, int(sys.argv[5] or 1))
append_only = str(sys.argv[6]).strip() == "1"
batches = [cats[i : i + batch_sz] for i in range(0, len(cats), batch_sz)]
total_batches = len(batches)

env = dict(os.environ)
env["FAST_VISION_LOCAL_LOOPBACK"] = "1"
env["DISTILL_APPEND_ONLY"] = "1" if append_only else "0"
tool = "/content/fast_distill/scripts/distiller_tool.py"
exit_file = Path("/content/logs/curated_batch.exitcode")
exit_file.parent.mkdir(parents=True, exist_ok=True)
exit_file.unlink(missing_ok=True)


def snap_media(root: Path) -> dict[str, tuple[int, int]]:
    res: dict[str, tuple[int, int]] = {}
    for sub in ("动作", "场景", "色卡"):
        d = root / sub
        if not d.is_dir():
            continue
        for p in d.rglob("*"):
            if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store":
                st = p.stat()
                res[p.relative_to(root).as_posix()] = (st.st_mtime_ns, st.st_size)
    return res


rc = 0
try:
    for b_idx, b_cats in enumerate(batches, 1):
        cats_arg = ",".join(b_cats)
        t0 = time.time()
        pre = snap_media(out_dir)
        print(f"[BATCH {b_idx}/{total_batches}] START categories={cats_arg} at {time.strftime('%Y-%m-%dT%H:%M:%S')}", flush=True)

        gen_cmd = [
            sys.executable, tool, "distill-dynamic",
            "--input-dir", str(in_dir),
            "--out-dir", str(out_dir),
            "--categories", cats_arg,
            "--h3-url", "http://127.0.0.1:6006",
            "--vlm-url", "http://127.0.0.1:6006",
            "--h3-concurrency", "16",
            "--concurrency", "20",
            "--scan-preset", "curated",
            "--defer-vlm",
            "--step", "gen",
        ]
        if b_idx == 1:
            gen_cmd.insert(-2, "--repair-broken")
        subprocess.run(gen_cmd, env=env, check=True)

        analyze_cmd = [
            sys.executable, tool, "distill-dynamic",
            "--input-dir", str(in_dir),
            "--out-dir", str(out_dir),
            "--categories", cats_arg,
            "--h3-url", "http://127.0.0.1:6006",
            "--vlm-url", "http://127.0.0.1:6006",
            "--concurrency", "24",
            "--scan-preset", "curated",
            "--no-refresh-colors",
            "--step", "analyze",
        ]
        subprocess.run(analyze_cmd, env=env, check=True)

        indexed_rels: set[str] = set()
        for idx_rel in ("规则/动作索引.json", "规则/场景索引.json"):
            idx_p = out_dir / idx_rel
            if idx_p.is_file():
                try:
                    for row in json.loads(idx_p.read_text(encoding="utf-8")):
                        if isinstance(row, dict):
                            fp_rel = str(row.get("file_path") or "").strip().replace(chr(92), "/")
                            if fp_rel:
                                indexed_rels.add(fp_rel)
                except Exception:
                    pass
        cm_p = out_dir / "规则/色卡矩阵.json"
        if cm_p.is_file():
            try:
                cm_obj = json.loads(cm_p.read_text(encoding="utf-8"))
                if isinstance(cm_obj, dict):
                    for rv in cm_obj.values():
                        if isinstance(rv, dict):
                            fp_rel = str(rv.get("file_path") or "").strip().replace(chr(92), "/")
                            if fp_rel:
                                indexed_rels.add(fp_rel)
            except Exception:
                pass

        if indexed_rels:
            for media_sub in ("动作", "场景"):
                md = out_dir / media_sub
                if md.is_dir():
                    for fp_old in list(md.rglob("*")):
                        if fp_old.is_file() and not fp_old.name.startswith("._") and fp_old.name != ".DS_Store":
                            rel_old = fp_old.relative_to(out_dir).as_posix()
                            if rel_old not in indexed_rels:
                                fp_old.unlink(missing_ok=True)

        post = snap_media(out_dir)
        delta = sorted(
            rel for rel, sig in post.items()
            if pre.get(rel) != sig and ((not indexed_rels) or (rel in indexed_rels))
        )

        tar_tmp = ready_root / f"batch_{b_idx}.tar.tmp"
        tar_dst = ready_root / f"batch_{b_idx}.tar"
        meta_obj = {
            "batch_index": b_idx,
            "total_batches": total_batches,
            "categories": b_cats,
            "delta_files": delta,
            "delta_count": len(delta),
            "elapsed_sec": round(time.time() - t0, 1),
        }
        with tarfile.open(tar_tmp, "w") as tf:
            meta_bytes = json.dumps(meta_obj, ensure_ascii=False, indent=2).encode("utf-8")
            import io
            ti = tarfile.TarInfo(name="meta.json")
            ti.size = len(meta_bytes)
            ti.mtime = int(time.time())
            tf.addfile(ti, io.BytesIO(meta_bytes))

            rd = out_dir / "规则"
            if rd.is_dir():
                for rp in sorted(rd.rglob("*")):
                    if rp.is_file() and not rp.name.startswith("._"):
                        tf.add(rp, arcname=rp.relative_to(out_dir).as_posix(), recursive=False)
            mp = out_dir / "资产清单.json"
            if mp.is_file():
                tf.add(mp, arcname="资产清单.json", recursive=False)

            for rel in delta:
                src_p = out_dir / rel
                if src_p.is_file():
                    tf.add(src_p, arcname=f"files/{rel}", recursive=False)
                    if not append_only:
                        src_p.unlink(missing_ok=True)

        tar_tmp.replace(tar_dst)
        ready_flag = ready_root / f"batch_{b_idx}.ready"
        ready_tmp = ready_root / f"batch_{b_idx}.ready.tmp"
        ready_tmp.write_text(json.dumps(meta_obj, ensure_ascii=False) + "\n", encoding="utf-8")
        ready_tmp.replace(ready_flag)
        print(f"[BATCH {b_idx}/{total_batches}] READY categories={cats_arg} delta={len(delta)} elapsed={time.time()-t0:.1f}s", flush=True)
except BaseException as exc:
    import traceback
    traceback.print_exc()
    rc = 1
finally:
    for cache_dir in (out_dir / ".distill_cache",):
        if cache_dir.is_dir():
            for pat in ("v40_env_*.png", "v40_env_*.jpg", "v41_pose_*.png", "v41_pose_*.jpg", "v40_pose_*.png", "v40_pose_*.jpg"):
                for cp in cache_dir.glob(pat):
                    cp.unlink(missing_ok=True)
    exit_file.write_text(f"{rc}\n", encoding="utf-8")
'''


def run_uv_distill(args_list: list[str], *, capture: bool = False) -> subprocess.CompletedProcess[str]:
    cmd = [
        UV_BIN, "run", "--with", "pillow", "--with", "numpy",
        "python3", str(SKILL_SCRIPTS_DIR / "distiller_tool.py"),
        *args_list,
    ]
    res = subprocess.run(cmd, text=True, capture_output=capture, check=False)
    if res.returncode != 0:
        raise RuntimeError(f"distiller_tool failed: {' '.join(cmd)}\nstdout={res.stdout}\nstderr={res.stderr}")
    return res


def finalize_batch_tar(
    batch_tar: Path,
    out_root: Path,
    pool_root: Path,
    pool_core: Path,
    auto_archive: bool,
    session: str,
    remote_tar_path: str,
) -> dict:
    t0 = time.time()
    with tempfile.TemporaryDirectory(prefix="colab_extract_") as tmpd:
        ex_dir = Path(tmpd)
        with tarfile.open(batch_tar, "r") as tf:
            tf.extractall(ex_dir)
        meta = json.loads((ex_dir / "meta.json").read_text(encoding="utf-8"))

        # 先更新 规则/*，再将 files/* 原子移入 out_root
        rules_src = ex_dir / "规则"
        if rules_src.is_dir():
            for rp in rules_src.rglob("*"):
                if rp.is_file() and not rp.name.startswith("._"):
                    rel = rp.relative_to(ex_dir)
                    dst = out_root / rel
                    dst.parent.mkdir(parents=True, exist_ok=True)
                    shutil.move(str(rp), str(dst))
        manifest_src = ex_dir / "资产清单.json"
        if manifest_src.is_file():
            shutil.move(str(manifest_src), str(out_root / "资产清单.json"))

        files_root = ex_dir / "files"
        if files_root.is_dir():
            for fp in files_root.rglob("*"):
                if fp.is_file() and not fp.name.startswith("._"):
                    rel = fp.relative_to(files_root)
                    dst = out_root / rel
                    dst.parent.mkdir(parents=True, exist_ok=True)
                    shutil.move(str(fp), str(dst))

    b_idx = int(meta.get("batch_index") or 0)
    b_tot = int(meta.get("total_batches") or 0)
    b_cats = [str(c).strip() for c in (meta.get("categories") or []) if str(c).strip()]
    cats_arg = ",".join(b_cats)

    if cats_arg:
        for st in ("colors", "rules"):
            run_uv_distill([
                "distill-dynamic",
                "--input-dir", str(pool_core),
                "--out-dir", str(out_root),
                "--categories", cats_arg,
                "--scan-preset", "curated",
                "--step", st,
            ])

    val_proc = run_uv_distill(["validate-dynamic", "--out-dir", str(out_root)], capture=True)
    val_obj = json.loads(val_proc.stdout)
    status = val_obj.get("status", "FAIL")
    delta_count = int(meta.get("delta_count") or 0)
    print(
        f"[STREAM_SYNC_OK] [colab:{session}] 第 {b_idx}/{b_tot} 批 ({cats_arg}) "
        f"已增量回传本机 ({delta_count} 图) 并验收={status} ({time.time()-t0:.1f}s)",
        flush=True,
    )
    if status != "PASS":
        raise RuntimeError(f"validate-dynamic failed after batch {b_idx}: {val_obj.get('errors')}")

    # 清理远端本批快照与已完成类目原图
    rm_py = f"""
import pathlib, shutil
pathlib.Path({remote_tar_path!r}).unlink(missing_ok=True)
pathlib.Path({remote_tar_path.replace('.tar', '.ready')!r}).unlink(missing_ok=True)
for c in {b_cats!r}:
    d = pathlib.Path("/content/curated_batch/input") / c.replace("/", "_")
    if d.is_dir():
        shutil.rmtree(d, ignore_errors=True)
"""
    colab_exec_py(session, rm_py)

    if auto_archive and b_cats:
        cleaned_dir = pool_root / "已经清洗"
        cleaned_dir.mkdir(parents=True, exist_ok=True)
        for c in b_cats:
            c_fs = c.replace("/", "_")
            src_c = pool_core / c_fs
            dst_c = cleaned_dir / c_fs
            if src_c.is_dir() and not dst_c.exists():
                shutil.move(str(src_c), str(dst_c))
                print(f"  [AUTO_ARCHIVE] 已归档已清洗类目 -> {dst_c}", flush=True)
    return meta


def main() -> None:
    ap = argparse.ArgumentParser(description="Google Colab 流式资产清洗与增量回传器")
    ap.add_argument("--session", "-s", default="jd-distill", help="Colab 会话名")
    ap.add_argument("--pool-root", required=True, help="语料池根目录（如 /Volumes/H/运动户外_精品池）")
    ap.add_argument("--pool-core", default="", help="在产目录（默认 <pool-root>/在产类目）")
    ap.add_argument("--out-dir", default="/Volumes/H/种草图文资产库", help="资产库输出目录")
    ap.add_argument("--categories", default="", help="逗号分隔类目白名单（默认扫描 pool-core 全部类目）")
    ap.add_argument("--batch-size-cats", type=int, default=1, help="每次微批处理的类目数")
    ap.add_argument("--append-only", type=int, choices=(0, 1), default=0, help="是否开启 DISTILL_APPEND_ONLY=1（普通池追加必须为 1）")
    ap.add_argument("--auto-archive", type=int, choices=(0, 1), default=0, help="拉回 PASS 后是否将类目移入 已经清洗/（仅精品池开启，普通池必须为 0）")
    ap.add_argument("--upload-all-raw", action="store_true", help="跳过精选缓存直接全目录上传")
    ap.add_argument("--shrink-max-side", type=int, default=2048, help="大图上传前无损观感缩边上限")
    ap.add_argument("--skip-push", action="store_true", help="跳过上传直接重启/继续轮询")
    ap.add_argument("--poll-interval", type=int, default=15, help="心跳与拉取轮询间隔秒数")
    ap.add_argument("--stage-dir", default="", help="本地临时 staging 目录")
    args = ap.parse_args()

    pool_root = Path(args.pool_root)
    if str(args.pool_core or "").strip():
        pool_core = Path(args.pool_core)
    elif (pool_root / "在产类目").is_dir():
        pool_core = pool_root / "在产类目"
    else:
        pool_core = pool_root
    out_root = Path(args.out_dir)
    if not pool_core.is_dir():
        raise FileNotFoundError(f"pool_core not found: {pool_core}")
    if args.auto_archive == 1 and "运动户外_精品池" not in str(pool_root):
        raise ValueError("安全保护：非精品池禁止开启 --auto-archive 1，严禁移动原始目录文件！")

    target_cats = collect_target_categories(pool_core, out_root, args.categories)
    if not target_cats:
        print(f"[SKIP] {pool_core} 无待清洗类目。", flush=True)
        return
    cats_csv = ",".join(target_cats)
    print(f"=== [Colab Streaming] session={args.session} cats({len(target_cats)})={cats_csv} append_only={args.append_only} auto_archive={args.auto_archive} ===", flush=True)

    stage_root = Path(args.stage_dir) if args.stage_dir else (out_root / ".distill_cache" / "colab_stage")
    stage_root.mkdir(parents=True, exist_ok=True)

    if not args.skip_push:
        print("=== [1/3] 打包并分卷上传脚本、规则索引与待洗原图至 Colab /content ===", flush=True)
        in_files, curated_cache = collect_input_rel_files(
            pool_root, pool_core, out_root, target_cats, upload_all_raw=args.upload_all_raw
        )
        if not in_files:
            raise RuntimeError(f"未在 {pool_core} 找到可上传原图")
        bundle_tar = stage_root / "colab_upload_bundle.tar"
        counts = build_upload_tar(
            bundle_tar,
            pool_core,
            in_files,
            out_root,
            curated_cache,
            shrink_max_side=args.shrink_max_side,
        )
        print(f"[PACK] {bundle_tar.name}: {counts}, size={bundle_tar.stat().st_size/1024**2:.1f} MiB", flush=True)
        colab_upload_chunked(args.session, bundle_tar, "/content/curated_batch/upload_bundle.tar", "upload_bundle")
        bundle_tar.unlink(missing_ok=True)

        unpack_py = f"""
import pathlib, shutil, tarfile
base = pathlib.Path("/content")
for p in ("/content/curated_batch/input", "/content/curated_batch/ready_batches"):
    shutil.rmtree(p, ignore_errors=True)
    pathlib.Path(p).mkdir(parents=True, exist_ok=True)
bundle = pathlib.Path("/content/curated_batch/upload_bundle.tar")
with tarfile.open(bundle, "r") as tf:
    tf.extractall(base)
bundle.unlink(missing_ok=True)
print("[UNPACK_OK] extracted upload_bundle.tar")
"""
        print(colab_exec_py(args.session, unpack_py).strip(), flush=True)

    print("=== [2/3] 启动 Colab 后台微批生成进程 ===", flush=True)
    worker_local = stage_root / "remote_worker.py"
    worker_local.write_text(REMOTE_WORKER_PY, encoding="utf-8")
    _run_colab(["upload", "-s", args.session, str(worker_local), "/content/curated_batch/remote_worker.py"], timeout=120)

    launch_py = f"""
import os, pathlib, signal, subprocess, sys
logs_dir = pathlib.Path("/content/logs")
logs_dir.mkdir(parents=True, exist_ok=True)
pid_file = logs_dir / "curated_worker.pid"
if pid_file.is_file():
    try:
        os.kill(int(pid_file.read_text().strip()), signal.SIGTERM)
    except Exception:
        pass
log_fp = (logs_dir / "curated_batch.log").open("wb")
env = dict(os.environ)
env["FAST_VISION_ROOT"] = "/content"
cmd = [
    sys.executable, "/content/curated_batch/remote_worker.py",
    "/content/curated_batch/input",
    "/content/curated_batch/out",
    "/content/curated_batch/ready_batches",
    {cats_csv!r},
    {str(args.batch_size_cats)!r},
    {str(args.append_only)!r},
]
p = subprocess.Popen(cmd, env=env, stdin=subprocess.DEVNULL, stdout=log_fp, stderr=subprocess.STDOUT, start_new_session=True, close_fds=True)
pid_file.write_text(f"{{p.pid}}\\n", encoding="utf-8")
print(f"[WORKER_STARTED] pid={{p.pid}}")
"""
    print(colab_exec_py(args.session, launch_py).strip(), flush=True)

    print("=== [3/3] 本机心跳监控 + 边生成边增量回传 ===", flush=True)
    pulled: set[str] = set()
    remote_ec: str | None = None
    last_log_line = ""
    while True:
        poll_py = """
import json, pathlib
rb = pathlib.Path("/content/curated_batch/ready_batches")
readies = sorted(p.name for p in rb.glob("batch_*.ready"))
ec_p = pathlib.Path("/content/logs/curated_batch.exitcode")
ec = ec_p.read_text().strip() if ec_p.is_file() else ""
log_p = pathlib.Path("/content/logs/curated_batch.log")
tail = ""
if log_p.is_file():
    lines = [ln.strip() for ln in log_p.read_text(encoding="utf-8", errors="ignore").splitlines() if ln.strip()]
    tail = lines[-1] if lines else ""
print(json.dumps({"readies": readies, "exitcode": ec, "tail": tail}, ensure_ascii=False))
"""
        poll_out = colab_exec_py(args.session, poll_py, timeout=45.0)
        status_obj = json.loads(poll_out.strip().splitlines()[-1])
        tail = str(status_obj.get("tail") or "")
        if tail and tail != last_log_line:
            print(f"[COLAB] {tail}", flush=True)
            last_log_line = tail

        readies = sorted(
            status_obj.get("readies") or [],
            key=lambda s: int(s.split("_")[1].split(".")[0]) if "_" in s else 999999,
        )
        for rf_name in readies:
            if rf_name in pulled:
                continue
            pulled.add(rf_name)
            tar_name = rf_name.replace(".ready", ".tar")
            remote_tar = f"/content/curated_batch/ready_batches/{tar_name}"
            local_tar = stage_root / tar_name
            colab_download_chunked(args.session, remote_tar, local_tar, tar_name)
            finalize_batch_tar(
                local_tar,
                out_root,
                pool_root,
                pool_core,
                auto_archive=(args.auto_archive == 1),
                session=args.session,
                remote_tar_path=remote_tar,
            )
            local_tar.unlink(missing_ok=True)

        ec = str(status_obj.get("exitcode") or "").strip()
        if ec:
            remote_ec = ec
            break
        time.sleep(max(5, args.poll_interval))

    if remote_ec != "0":
        tail_dump = colab_exec_py(
            args.session,
            "import pathlib\np=pathlib.Path('/content/logs/curated_batch.log')\nprint('\\n'.join(p.read_text(errors='ignore').splitlines()[-60:]) if p.is_file() else 'no log')",
        )
        raise SystemExit(f"[ERR] Colab 批跑异常退出 (exitcode={remote_ec}):\n{tail_dump}")

    print("=== 终验全库 validate-dynamic & 清理临时文件 ===", flush=True)
    for bad in list(out_root.rglob("._*")) + list(out_root.rglob(".DS_Store")):
        bad.unlink(missing_ok=True)
    val_final = run_uv_distill(["validate-dynamic", "--out-dir", str(out_root)], capture=True)
    print(val_final.stdout.strip(), flush=True)


if __name__ == "__main__":
    main()
