"""模組四（E4 食物辨識與校正）評測套件與消融實驗單元測試。"""

from __future__ import annotations

import json
from decimal import Decimal
from pathlib import Path
from uuid import UUID

import numpy as np
import pytest

from dietai.adapters.db.memory import InMemoryCatalog
from dietai.adapters.llm import FakeVlmClient
from dietai.domain.recognition import VlmDetectedItem, VlmRequest, VlmResponse
from dietai.evaluation.manifest import SplitLockedError, read_manifest, write_image, write_manifest
from dietai.evaluation.recognition import (
    load_recognition_arms,
    parse_recognition_truth,
    read_recognition_run,
    recognition_report_markdown,
    run_recognition_ablation,
    summarize_recognition,
)
from dietai.recognition import CalibrationConfig, PortionCalibrator, PortionObservation

RICE_ID = UUID("00000000-0000-4000-9000-000000000001")
E4_CONFIGS = (
    Path(__file__).resolve().parents[3] / "research" / "experiments" / "e4_recognition" / "configs"
)


def test_parse_recognition_truth_and_load_e4_configs() -> None:
    truth = parse_recognition_truth(
        json.dumps(
            {
                "hint": "白飯",
                "items": [
                    {
                        "item_kind": "food",
                        "item_id": str(RICE_ID),
                        "name": "白飯",
                        "grams": "200",
                    }
                ],
            }
        )
    )
    assert truth.hint == "白飯"
    assert len(truth.items) == 1
    assert truth.items[0].grams == Decimal("200")

    arms = load_recognition_arms(E4_CONFIGS)
    names = [a.name for a in arms]
    assert {"r0_baseline", "r1_rag", "r2_rag_sc", "r3_full", "r4_full_crop_plate"} <= set(names)


def test_run_recognition_ablation_measures_calibration_and_hallucination(tmp_path: Path) -> None:
    """驗證消融執行可量化：自我一致性降低幻覺率、統計校正降低份量 MAE。"""
    img_path = tmp_path / "meal.jpg"
    write_image(img_path, np.full((120, 160, 3), 180, dtype=np.uint8))

    manifest_path = tmp_path / "manifest.csv"
    truth_json = json.dumps(
        {
            "hint": "白飯",
            "items": [
                {
                    "item_kind": "food",
                    "item_id": str(RICE_ID),
                    "name": "白飯",
                    "grams": "200",
                }
            ],
        },
        ensure_ascii=False,
    )
    write_manifest(
        manifest_path,
        [
            {
                "id": "m1",
                "image": "meal.jpg",
                "truth": truth_json,
                "split": "dev",
                "source_id": "s1",
            },
            {
                "id": "m_locked",
                "image": "meal.jpg",
                "truth": truth_json,
                "split": "test",
                "source_id": "s2",
            },
        ],
        tag_columns=("source_id",),
    )

    # 測試集鎖定：預設應排除 test 列
    manifest = read_manifest(manifest_path)
    assert len(manifest.items) == 1
    assert manifest.excluded_test == 1

    # splits/test 路徑下的 manifest 應直接拒絕
    locked_dir = tmp_path / "splits" / "test"
    locked_dir.mkdir(parents=True)
    locked_manifest = locked_dir / "manifest.csv"
    locked_manifest.write_text(manifest_path.read_text(encoding="utf-8"), encoding="utf-8")
    with pytest.raises(SplitLockedError):
        read_manifest(locked_manifest)

    # 模擬 VLM：單次取樣（temperature=0）會多報一個幻覺且固定估計 160g；
    # 多次取樣（temperature>0）僅第 1 次出現幻覺，多數決會濾除幻覺
    sc_calls = [0]

    def _handler(req: VlmRequest) -> VlmResponse:
        items = [
            VlmDetectedItem(
                name="白飯",
                estimated_grams=Decimal("160"),
                confidence=0.9,
                matched_candidate_index=0 if "[0]" in req.prompt else None,
            )
        ]
        if req.temperature == 0.0:
            items.append(
                VlmDetectedItem(name="幻覺龍蝦", estimated_grams=Decimal("100"), confidence=0.8)
            )
        else:
            sc_calls[0] += 1
            if sc_calls[0] % 3 == 1:
                items.append(
                    VlmDetectedItem(name="幻覺龍蝦", estimated_grams=Decimal("100"), confidence=0.8)
                )
        return VlmResponse(items=tuple(items), model="fake/e4", prompt_version=req.prompt_version)

    cal = PortionCalibrator.fit(
        [
            PortionObservation(
                predicted_grams=Decimal("160"),
                actual_grams=Decimal("200"),
                item_key=("food", RICE_ID),
            )
            for _ in range(3)
        ],
        CalibrationConfig(min_samples_item=3, shrinkage_k=0.0),
    )

    arms = load_recognition_arms(E4_CONFIGS, only=("r0_baseline", "r3_full"))
    out_dir = tmp_path / "run_out"
    summary = run_recognition_ablation(
        manifest,
        FakeVlmClient(handler=_handler, model_name="fake/e4"),
        InMemoryCatalog.sample(),
        arms,
        out_dir,
        calibrator=cal,
        seed=42,
        label="unit",
    )
    assert summary.errors == 0

    meta, rows = read_recognition_run(out_dir)
    assert meta["seed"] == 42
    assert meta["include_test"] is False
    by_arm = {s.arm: s for s in summarize_recognition(rows)}

    # baseline 有幻覺且未校正（|160-200| = 40g）
    assert by_arm["r0_baseline"].hallucination_rate == pytest.approx(0.5)
    assert by_arm["r0_baseline"].cal_portion_mae_g == pytest.approx(40.0)

    # r3_full 透過自我一致性濾掉幻覺、透過統計校正將 160g 校正為 200g（誤差降為 0）
    assert by_arm["r3_full"].hallucination_rate == pytest.approx(0.0)
    assert by_arm["r3_full"].micro_f1 == pytest.approx(1.0)
    assert by_arm["r3_full"].cal_portion_mae_g == pytest.approx(0.0)
    assert by_arm["r3_full"].energy_mae_kcal == pytest.approx(0.0)

    md = recognition_report_markdown(meta, rows)
    assert "# E4 食物辨識與校正消融報告" in md
    assert "`r3_full`" in md
