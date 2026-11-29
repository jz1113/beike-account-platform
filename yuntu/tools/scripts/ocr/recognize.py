"""Read original image bytes on stdin; emit local RapidOCR results as JSON."""

from __future__ import annotations

import contextlib
import io
import json
import sys
import warnings
from pathlib import Path
from typing import TYPE_CHECKING, Sequence, TypedDict

if TYPE_CHECKING:
    from rapidocr_onnxruntime import RapidOCR

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "common"))
from local_models import prepare_ocr_models

REVISION = "rapidocr-1.4.4-tiles-v1"
MAX_IMAGE_BYTES = 12 << 20
MAX_IMAGE_PIXELS = 40_000_000
MAX_LINES = 5_000
MAX_TEXT_LENGTH = 100_000
TILE_SIZE = 1400
TILE_OVERLAP = 120


class OCRLine(TypedDict):
    box: list[list[float]]
    text: str
    confidence: float


class OCRResult(TypedDict):
    engine: str
    width: int
    height: int
    lines: list[OCRLine]
    text: str


def create_engine() -> RapidOCR:
    """Load the bundled OCR models and return the configured engine."""
    from rapidocr_onnxruntime import RapidOCR
    return RapidOCR(intra_op_num_threads=2, inter_op_num_threads=1, **prepare_ocr_models())


def recognize(data: bytes) -> OCRResult:
    """Recognize text from the EXIF-corrected original image.

    Args:
        data: Encoded image bytes from stdin.

    Returns:
        Image dimensions and lines in their reading order.
    """
    import numpy as np
    from PIL import Image, ImageOps
    Image.MAX_IMAGE_PIXELS = MAX_IMAGE_PIXELS
    warnings.simplefilter("error", Image.DecompressionBombWarning)
    with Image.open(io.BytesIO(data)) as source:
        if source.width * source.height > MAX_IMAGE_PIXELS:
            raise ValueError("图片超过 4000 万像素，请裁剪后上传")
        image = ImageOps.exif_transpose(source).convert("RGB")
    width, height = image.size
    engine = create_engine()
    lines: list[OCRLine] = []
    # Ownership by box centre removes overlap duplicates without merging distinct lines.
    core, overlap = TILE_SIZE, TILE_OVERLAP
    for y in range(0, height, core):
        for x in range(0, width, core):
            left, top = max(0, x - overlap), max(0, y - overlap)
            right, bottom = min(width, x + core + overlap), min(height, y + core + overlap)
            tile = np.asarray(image.crop((left, top, right, bottom)))[:, :, ::-1].copy()
            result, _ = engine(tile)
            for box, text, confidence in result or []:
                box = [[round(float(p[0]) + left, 1), round(float(p[1]) + top, 1)] for p in box]
                cx, cy = sum(p[0] for p in box) / 4, sum(p[1] for p in box) / 4
                if not (x <= cx < min(width, x + core) and y <= cy < min(height, y + core)):
                    continue
                lines.append({"box": box, "text": str(text), "confidence": round(float(confidence), 4)})
                if len(lines) > MAX_LINES:
                    raise ValueError("图片文字过多，请拆分图片后识别")
    lines.sort(key=lambda line: (min(p[1] for p in line["box"]), min(p[0] for p in line["box"])))
    text = "\n".join(line["text"] for line in lines)
    if len(text) > MAX_TEXT_LENGTH:
        raise ValueError("图片文字过多，请拆分图片后识别")
    return {"engine": REVISION, "width": width, "height": height, "lines": lines, "text": text}


def main(args: Sequence[str]) -> int:
    """Run the CLI and write the result as a single JSON object.

    Args:
        args: CLI arguments without the program name.

    Returns:
        Zero for a valid response or one for a failed operation.
    """
    try:
        # Third-party diagnostics must never corrupt the JSON protocol on stdout.
        with contextlib.redirect_stdout(sys.stderr):
            if "--check-env" in args:
                create_engine()
                payload = {"ready": True, "engine": REVISION}
            else:
                raw = sys.stdin.buffer.read(MAX_IMAGE_BYTES + 1)
                if not raw or len(raw) > MAX_IMAGE_BYTES:
                    raise ValueError("原图为空或超过 12 MB")
                payload = recognize(raw)
        print(json.dumps(payload, ensure_ascii=False, allow_nan=False))
    except Exception as error:
        print(json.dumps({
            "event": "ocr.failed",
            "errorType": type(error).__name__,
            "message": str(error),
        }, ensure_ascii=False), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
