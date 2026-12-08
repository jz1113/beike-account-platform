"""
全量实拍素材动态清洗引擎向后兼容门面入口 (dynamic_distiller.py · v7.2.0)

核心实现已按领域职责拆分至 `scripts/distiller_core/`：
  - `schema_and_recipes.py` : v7.2 目录契约、场景 8 池 / 动作 7 池分类、6 类子台面与 58 类目镜头配方
  - `vision_and_cache.py`   : Apple Vision 探针按需缓存编译、SHA-16 断点缓存、406 快败调度与延迟 VLM 清单
  - `corpus_scanner.py`     : 实拍语料扫描、拼图/锐度门禁与标尺筛选
  - `pose_distiller.py`     : 动作/手部/静物/地面线稿蒸馏、水密门禁与画风归一化
  - `scene_distiller.py`    : 实景空镜擦除蒸馏、纯度门禁与同质视角重编组
  - `rules_and_cards.py`    : 纯文本素人骨相、HSV 色卡渲染、机位/光影规则闭合与延迟微批精校
  - `lora_builder.py`       : 轨道 B 独立 LoRA 炼丹包构建与导出
  - `pack_ops.py`           : 清单刷新、强契约校验、双层体检、无损瘦身、Finder 安全同步与多卡合包
"""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any

SCRIPTS_DIR = Path(__file__).resolve().parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import distiller_core  # noqa: E402
from distiller_core import (  # noqa: E402
    corpus_scanner,
    lora_builder,
    pack_ops,
    pose_distiller,
    rules_and_cards,
    scene_distiller,
    schema_and_recipes,
    vision_and_cache,
)

for _mod in (
    schema_and_recipes,
    vision_and_cache,
    corpus_scanner,
    pose_distiller,
    scene_distiller,
    rules_and_cards,
    lora_builder,
    pack_ops,
):
    for _name, _obj in vars(_mod).items():
        if not _name.startswith("__"):
            globals()[_name] = _obj


def __getattr__(name: str) -> Any:
    if name == "VISION_BIN":
        return schema_and_recipes.get_vision_probe_bin_path()
    raise AttributeError(f"module {__name__!r} has no attribute {name!r}")
