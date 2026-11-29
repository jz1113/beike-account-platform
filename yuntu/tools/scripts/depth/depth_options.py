"""Validated options for the local depth CLI."""

from pathlib import Path
from typing import Literal, Optional

from pydantic import BaseModel, ConfigDict, model_validator


class DepthOptions(BaseModel):
    """Validate CLI values before opening media or loading models."""

    model_config = ConfigDict(extra="forbid", frozen=True, strict=True)

    input_dir: Optional[Path]
    output_dir: Optional[Path]
    input_image: Optional[Path]
    output_image: Optional[Path]
    style: Literal["mocap", "turbo", "raw"]
    colormap: Optional[Literal["gray", "turbo"]]
    device: str
    model: Optional[str]
    quality: Literal["fast", "standard", "high"]
    inference_size: int
    invert_depth: bool
    mode: Literal["auto", "stub"]
    check_env: bool

    @model_validator(mode="after")
    def validate_paths(self) -> "DepthOptions":
        """Require a complete image or directory pair."""
        if self.input_image is not None or self.output_image is not None:
            if self.input_image is None or self.output_image is None:
                raise ValueError("单图模式需要同时提供 --input-image 与 --output-image")
            if self.input_dir is not None or self.output_dir is not None:
                raise ValueError("--input-image 与 --input-dir 互斥")
        elif self.input_dir is None or self.output_dir is None:
            raise ValueError("需要 --input-dir 与 --output-dir，或 --input-image 与 --output-image")
        return self
