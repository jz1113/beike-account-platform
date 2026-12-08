"""jd-seed-asset-distiller 核心领域子包。"""

from __future__ import annotations

from . import (
    corpus_scanner,
    lora_builder,
    pack_ops,
    pose_distiller,
    rules_and_cards,
    scene_distiller,
    schema_and_recipes,
    vision_and_cache,
)

MODULES = (
    schema_and_recipes,
    vision_and_cache,
    corpus_scanner,
    pose_distiller,
    scene_distiller,
    rules_and_cards,
    lora_builder,
    pack_ops,
)

__all__ = [m.__name__.rsplit(".", 1)[-1] for m in MODULES]
