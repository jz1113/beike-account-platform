"""Local model storage shared by installers and Python inference entry points."""
from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import tempfile

ROOT = Path(__file__).resolve().parents[3]
HF_MODELS = (
    "depth-anything/Depth-Anything-V2-Small-hf",
    "depth-anything/Depth-Anything-V2-Large-hf",
    "nvidia/segformer-b0-finetuned-ade-512-512",
)
OCR_FILES = {
    "det_model_path": "ch_PP-OCRv4_det_infer.onnx",
    "cls_model_path": "ch_ppocr_mobile_v2.0_cls_infer.onnx",
    "rec_model_path": "ch_PP-OCRv4_rec_infer.onnx",
}


def models_directory() -> Path:
    configured = os.environ.get("BEIKE_MODELS_DIR", "").strip()
    return (ROOT / Path(configured).expanduser()).resolve() if configured else ROOT / "models"


def configure_model_cache() -> Path:
    """Call before importing torch/transformers; never use a global weight cache."""
    root = models_directory()
    home = root / "huggingface"
    for key, location in {
        "HF_HOME": home,
        "HF_HUB_CACHE": home / "hub",
        "HUGGINGFACE_HUB_CACHE": home / "hub",
        "TRANSFORMERS_CACHE": home / "hub",
        "HF_ASSETS_CACHE": home / "assets",
        "HF_XET_CACHE": home / "xet",
        "TORCH_HOME": root / "torch",
    }.items():
        os.environ[key] = str(location)
    return home / "hub"


def file_digest(file: Path) -> str:
    digest = hashlib.sha256()
    with file.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def copy_verified(source: Path, target: Path) -> None:
    """Never replace an existing different model, and never publish a partial file."""
    expected = file_digest(source)
    if target.exists():
        if file_digest(target) != expected:
            raise RuntimeError(f"模型文件冲突，已保留原文件：{target}")
        return
    target.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=target.parent, prefix=".import-", delete=False) as temporary:
        staged = Path(temporary.name)
    try:
        shutil.copyfile(source, staged)
        if file_digest(staged) != expected:
            raise RuntimeError(f"模型复制校验失败：{source}")
        # An exclusive destination also protects concurrent OCR initialisation.
        try:
            os.link(staged, target)
        except FileExistsError:
            if file_digest(target) != expected:
                raise RuntimeError(f"模型文件冲突，已保留原文件：{target}")
    finally:
        staged.unlink(missing_ok=True)


def import_huggingface_cache(source: Path) -> list[str]:
    """Copy only currently used repositories; preserve portable in-repo symlinks."""
    destination = models_directory() / "huggingface" / "hub"
    imported = []
    for model in HF_MODELS:
        name = "models--" + model.replace("/", "--")
        old = source / name
        new = destination / name
        if not old.is_dir() or old.resolve() == new.resolve():
            continue
        files = sorted(old.rglob("*"))
        for file in files:
            if file.is_symlink():
                # Do not follow links into other applications or private files.
                file.resolve(strict=True).relative_to(old.resolve())
                if Path(os.readlink(file)).is_absolute():
                    raise RuntimeError(f"模型缓存包含不可移植的绝对链接：{file}")
        for file in files:
            if file.is_file() and not file.is_symlink() and not file.name.endswith(".incomplete"):
                copy_verified(file, new / file.relative_to(old))
        for file in files:
            if not file.is_symlink():
                continue
            target = new / file.relative_to(old)
            target.parent.mkdir(parents=True, exist_ok=True)
            if target.exists() or target.is_symlink():
                if file_digest(file) != file_digest(target):
                    raise RuntimeError(f"模型文件冲突，已保留原文件：{target}")
            else:
                try:
                    target.symlink_to(os.readlink(file))
                except FileExistsError:
                    if file_digest(file) != file_digest(target):
                        raise
                except OSError:
                    # Windows may not grant symlink privileges.
                    copy_verified(file, target)
        imported.append(model)
    return imported


def prepare_ocr_models() -> dict[str, str]:
    directory = models_directory() / "ocr" / "rapidocr-1.4.4"
    paths = {key: directory / name for key, name in OCR_FILES.items()}
    if all(file.is_file() and file.stat().st_size > 0 for file in paths.values()):
        return {key: str(file) for key, file in paths.items()}
    package = importlib.util.find_spec("rapidocr_onnxruntime")
    if package is None or package.origin is None:
        raise ModuleNotFoundError("请先运行 pnpm setup:ocr 安装中文 OCR 环境")
    source = Path(package.origin).parent / "models"
    for key, target in paths.items():
        copy_verified(source / OCR_FILES[key], target)
    return {key: str(file) for key, file in paths.items()}


def model_status() -> dict[str, object]:
    root = models_directory()
    files = [file for file in root.rglob("*") if file.is_file() and not file.is_symlink()] if root.exists() else []
    return {
        "modelsDirectory": str(root),
        "files": len(files),
        "bytes": sum(file.stat().st_size for file in files),
        "huggingfaceModels": [model for model in HF_MODELS
                              if (root / "huggingface" / "hub" / ("models--" + model.replace("/", "--")) / "refs" / "main").is_file()],
        "ocrReady": all((root / "ocr" / "rapidocr-1.4.4" / name).is_file() for name in OCR_FILES.values()),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="管理贝壳本地模型目录，不删除旧缓存")
    parser.add_argument("--import-cache", action="store_true")
    parser.add_argument("--source", type=Path)
    parser.add_argument("--prepare-ocr", action="store_true")
    parser.add_argument("--status", action="store_true")
    args = parser.parse_args()
    if args.import_cache:
        home = Path(os.environ.get("HF_HOME") or Path.home() / ".cache" / "huggingface")
        source = args.source or Path(os.environ.get("HF_HUB_CACHE") or os.environ.get("HUGGINGFACE_HUB_CACHE")
                                     or os.environ.get("TRANSFORMERS_CACHE") or home / "hub")
        print(json.dumps({"imported": import_huggingface_cache(source.expanduser())}, ensure_ascii=False))
    if args.prepare_ocr:
        print(json.dumps({"ocrModels": prepare_ocr_models()}, ensure_ascii=False))
    if args.status:
        print(json.dumps(model_status(), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
