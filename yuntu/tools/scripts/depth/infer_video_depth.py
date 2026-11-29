#!/usr/bin/env python3
"""Parse and validate the local depth inference command."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path


def main() -> int:
    """Validate the CLI request and run a depth inference or environment probe.

    Returns:
        The process exit status. Progress and metadata use JSON records on stdout.
    """
    parser = argparse.ArgumentParser(description="Infer depth motion-capture frames")
    parser.add_argument("--input-dir", type=Path)
    parser.add_argument("--output-dir", type=Path)
    parser.add_argument("--input-image", type=Path)
    parser.add_argument("--output-image", type=Path)
    parser.add_argument("--style", choices=["mocap", "turbo", "raw"], default="mocap")
    parser.add_argument("--colormap", choices=["gray", "turbo"], default=None, help=argparse.SUPPRESS)
    parser.add_argument("--device", default="auto")
    parser.add_argument("--model", default=None, help="HuggingFace depth model id")
    parser.add_argument("--quality", choices=["fast", "standard", "high"], default="standard")
    parser.add_argument("--inference-size", type=int, default=0, help="0 = auto by quality/device")
    parser.add_argument("--invert-depth", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--mode", choices=["auto", "stub"], default="auto")
    parser.add_argument("--check-env", action="store_true")
    options = parser.parse_args()

    if options.check_env:
        from depth_runtime import check_env
        return check_env()

    try:
        from pydantic import ValidationError
        from depth_options import DepthOptions
    except ImportError:
        print("深度模型未就绪，请执行: pnpm setup:depth-model", file=sys.stderr)
        return 1
    try:
        args = DepthOptions.model_validate(vars(options))
    except ValidationError as error:
        problem = error.errors(include_input=False)[0]
        parser.error(str(problem.get("ctx", {}).get("error", problem["msg"])))

    from depth_inference import infer_frames, infer_single_image
    from depth_runtime import check_env, resolve_device, resolve_inference_size, resolve_quality_profile

    if args.mode != "stub":
        env_code = check_env()
        if env_code != 0:
            print("深度模型未就绪，请执行: pnpm setup:depth-model", file=sys.stderr)
            return env_code

    style = args.style
    if args.colormap == "turbo":
        style = "turbo"
    elif args.colormap == "gray":
        style = "mocap"

    profile_model, post_process, size_map = resolve_quality_profile(args.quality)
    model_id = args.model or profile_model
    resolved_device = "cpu" if args.mode == "stub" else resolve_device(args.device)
    inference_size = resolve_inference_size(
        args.quality,
        resolved_device,
        size_map,
        override=args.inference_size,
    )

    if args.input_image is not None and args.output_image is not None:
        infer_single_image(
            args.input_image,
            args.output_image,
            style,
            args.device,
            model_id,
            args.quality,
            inference_size,
            invert_depth=args.invert_depth,
            post_process=post_process,
        )
        return 0

    assert args.input_dir is not None and args.output_dir is not None
    infer_frames(
        args.input_dir,
        args.output_dir,
        style,
        args.device,
        args.mode,
        model_id,
        args.quality,
        inference_size,
        invert_depth=args.invert_depth,
        post_process=post_process,
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
