"""產生 E4 食物辨識消融用的合成測試資料集與 manifest.csv（不需真實照片或 API）。

python make_synthetic.py --out synthetic
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

import cv2
import numpy as np

from dietai.evaluation.manifest import write_image, write_manifest

HERE = Path(__file__).resolve().parent

_SAMPLES: tuple[tuple[str, str, list[dict[str, str]], tuple[int, int, int]], ...] = (
    (
        "meal_rice_01",
        "白飯",
        [
            {
                "item_kind": "food",
                "item_id": "00000000-0000-4000-9000-000000000001",
                "name": "白飯",
                "grams": "200",
            }
        ],
        (240, 240, 235),
    ),
    (
        "meal_chicken_02",
        "雞胸肉",
        [
            {
                "item_kind": "food",
                "item_id": "00000000-0000-4000-9000-000000000003",
                "name": "雞胸肉",
                "grams": "150",
            }
        ],
        (210, 225, 245),
    ),
    (
        "meal_combo_03",
        "",
        [
            {
                "item_kind": "food",
                "item_id": "00000000-0000-4000-9000-000000000001",
                "name": "白飯",
                "grams": "180",
            }
        ],
        (230, 235, 220),
    ),
)


def make_dataset(out_dir: Path) -> Path:
    """在 ``out_dir`` 建立合成餐盤圖與 ``manifest.csv``。"""
    img_dir = out_dir / "images"
    img_dir.mkdir(parents=True, exist_ok=True)
    rows: list[dict[str, str]] = []

    for idx, (sample_id, hint, items, plate_bgr) in enumerate(_SAMPLES):
        canvas = np.full((360, 480, 3), (60, 70, 80), dtype=np.uint8)
        cv2.circle(canvas, (240, 180), 110, plate_bgr, thickness=-1)
        cv2.circle(canvas, (240, 180), 110, (180, 180, 180), thickness=3)
        img_path = img_dir / f"{sample_id}.jpg"
        write_image(img_path, canvas)
        truth = json.dumps({"hint": hint or None, "items": items}, ensure_ascii=False)
        rows.append(
            {
                "id": sample_id,
                "image": f"images/{sample_id}.jpg",
                "truth": truth,
                "split": "dev",
                "source_id": f"src_{idx}",
                "has_hint": "yes" if hint else "no",
            }
        )

    manifest_path = out_dir / "manifest.csv"
    write_manifest(manifest_path, rows, tag_columns=("source_id", "has_hint"))
    return manifest_path


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")  # type: ignore[union-attr]
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out", type=Path, default=HERE / "synthetic", help="輸出資料夾")
    args = p.parse_args(argv)
    manifest_path = make_dataset(args.out)
    print(f"已產生合成資料集：{manifest_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
